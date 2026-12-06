package syllafmt

// am.go — pure-Go implementation of the Acoustic Model (am.dnni:
// _ttscs1 = _ttsdf0 F0 predictor + _ttsdt0 timbre/spectrum predictor), plus
// shared layers Modl3 (GRU), Modl4 (Embedding), Modl6 (BiGRU), Mlien0
// (multilingual phone encoder), Didsv0 (sinusoidal-conditioned diffusion
// WaveNet), Stylebook (_stbkv1), and exact libstdc++ std::mt19937 Gaussian RNG.

import (
	"encoding/binary"
	"fmt"
	"math"
)

// Modl4 is an embedding lookup table storing a (Dim x Vocab) Prim0Mat where
// column idx (mat.Data[r*Vocab + idx]) is the embedding vector for token idx.
type Modl4 struct {
	Dim   int
	Vocab int
	Data  []float32 // layout [row*Vocab + col]
}

func ParseModl4(n *DnniNode) (*Modl4, error) {
	if n.Tag != "modl4" || len(n.Children) != 1 {
		return nil, fmt.Errorf("modl4: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	m, err := ParsePrim0(n.Children[0])
	if err != nil {
		return nil, err
	}
	return &Modl4{Dim: m.Rows, Vocab: m.Cols, Data: m.Data}, nil
}

// Lookup copies the Dim-wide embedding for token idx into dst.
func (e *Modl4) Lookup(dst []float32, idx int) {
	if idx < 0 {
		idx = 0
	} else if idx >= e.Vocab {
		idx = e.Vocab - 1
	}
	v := e.Vocab
	d := e.Data
	for r := 0; r < e.Dim; r++ {
		dst[r] = d[r*v+idx]
	}
}

// Modl3 is a PyTorch-convention unidirectional GRU (float32 weights).
// 12 children: Wir, bir, Wiz, biz, Win, bin, Whr, bhr, Whz, bhz, Whn, bhn.
type Modl3 struct {
	InDim  int
	HidDim int
	Wir, Wiz, Win *Prim0Mat
	Whr, Whz, Whn *Prim0Mat
	Bir, Biz, Bin []float32
	Bhr, Bhz, Bhn []float32
}

func ParseModl3(n *DnniNode) (*Modl3, error) {
	if n.Tag != "modl3" || len(n.Children) != 12 {
		return nil, fmt.Errorf("modl3: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	var err error
	g := &Modl3{}
	if g.Wir, err = ParsePrim0(n.Children[0]); err != nil {
		return nil, err
	}
	if g.Bir, err = ParsePrim1(n.Children[1]); err != nil {
		return nil, err
	}
	if g.Wiz, err = ParsePrim0(n.Children[2]); err != nil {
		return nil, err
	}
	if g.Biz, err = ParsePrim1(n.Children[3]); err != nil {
		return nil, err
	}
	if g.Win, err = ParsePrim0(n.Children[4]); err != nil {
		return nil, err
	}
	if g.Bin, err = ParsePrim1(n.Children[5]); err != nil {
		return nil, err
	}
	if g.Whr, err = ParsePrim0(n.Children[6]); err != nil {
		return nil, err
	}
	if g.Bhr, err = ParsePrim1(n.Children[7]); err != nil {
		return nil, err
	}
	if g.Whz, err = ParsePrim0(n.Children[8]); err != nil {
		return nil, err
	}
	if g.Bhz, err = ParsePrim1(n.Children[9]); err != nil {
		return nil, err
	}
	if g.Whn, err = ParsePrim0(n.Children[10]); err != nil {
		return nil, err
	}
	if g.Bhn, err = ParsePrim1(n.Children[11]); err != nil {
		return nil, err
	}
	g.HidDim = g.Wir.Rows
	g.InDim = g.Wir.Cols
	return g, nil
}

func matVecAddF32(dst []float32, m *Prim0Mat, x []float32) {
	rows, cols := m.Rows, m.Cols
	d := m.Data
	for r := 0; r < rows; r++ {
		row := d[r*cols : (r+1)*cols]
		var sum float32
		for c := 0; c < cols; c++ {
			sum += row[c] * x[c]
		}
		dst[r] += sum
	}
}

func (g *Modl3) Forward(x []float32, T int, reverse bool) []float32 {
	H := g.HidDim
	I := g.InDim
	h := make([]float32, H)
	rv := make([]float32, H)
	zv := make([]float32, H)
	nv := make([]float32, H)
	out := make([]float32, T*H)
	for step := 0; step < T; step++ {
		t := step
		if reverse {
			t = T - 1 - step
		}
		xt := x[t*I : (t+1)*I]
		for j := 0; j < H; j++ {
			rv[j] = g.Bir[j] + g.Bhr[j]
			zv[j] = g.Biz[j] + g.Bhz[j]
			nv[j] = g.Bhn[j]
		}
		matVecAddF32(rv, g.Wir, xt)
		matVecAddF32(rv, g.Whr, h)
		matVecAddF32(zv, g.Wiz, xt)
		matVecAddF32(zv, g.Whz, h)
		matVecAddF32(nv, g.Whn, h)
		for j := 0; j < H; j++ {
			r := float32(1.0 / (1.0 + math.Exp(float64(-rv[j]))))
			nv[j] = nv[j]*r + g.Bin[j]
		}
		matVecAddF32(nv, g.Win, xt)
		for j := 0; j < H; j++ {
			z := float32(1.0 / (1.0 + math.Exp(float64(-zv[j]))))
			n := float32(math.Tanh(float64(nv[j])))
			h[j] = z*h[j] + (1.0-z)*n
		}
		copy(out[t*H:(t+1)*H], h)
	}
	return out
}

// Modl6 is a bidirectional GRU concatenating [fwd, bwd] -> 2*HidDim.
type Modl6 struct {
	Fwd *Modl3
	Bwd *Modl3
}

func ParseModl6(n *DnniNode) (*Modl6, error) {
	if n.Tag != "modl6" || len(n.Children) != 2 {
		return nil, fmt.Errorf("modl6: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	fw, err := ParseModl3(n.Children[0])
	if err != nil {
		return nil, err
	}
	bw, err := ParseModl3(n.Children[1])
	if err != nil {
		return nil, err
	}
	return &Modl6{Fwd: fw, Bwd: bw}, nil
}

func (b *Modl6) Forward(x []float32, T int) []float32 {
	fw := b.Fwd.Forward(x, T, false)
	bw := b.Bwd.Forward(x, T, true)
	hf, hb := b.Fwd.HidDim, b.Bwd.HidDim
	out := make([]float32, T*(hf+hb))
	for t := 0; t < T; t++ {
		copy(out[t*(hf+hb):t*(hf+hb)+hf], fw[t*hf:(t+1)*hf])
		copy(out[t*(hf+hb)+hf:(t+1)*(hf+hb)], bw[t*hb:(t+1)*hb])
	}
	return out
}

// Modl0F32 supports modl0 nodes backed by either quantized prim4 or plain prim0.
type Modl0F32 struct {
	Q *Modl0
	F *Prim0Mat
	B []float32
}

func ParseModl0Any(n *DnniNode) (*Modl0F32, error) {
	if n.Tag != "modl0" || (len(n.Children) != 1 && len(n.Children) != 2) {
		return nil, fmt.Errorf("modl0: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	if n.Children[0].Tag == "prim4" {
		q, err := ParseModl0(n)
		if err != nil {
			return nil, err
		}
		return &Modl0F32{Q: q}, nil
	}
	f, err := ParsePrim0(n.Children[0])
	if err != nil {
		return nil, err
	}
	var b []float32
	if len(n.Children) == 2 {
		b, err = ParsePrim1(n.Children[1])
		if err != nil {
			return nil, err
		}
	}
	return &Modl0F32{F: f, B: b}, nil
}

func (m *Modl0F32) Forward(x []float32, T int) []float32 {
	if m.Q != nil {
		return m.Q.Forward(x, T)
	}
	out := m.F.Rows
	inp := m.F.Cols
	y := make([]float32, T*out)
	for t := 0; t < T; t++ {
		dst := y[t*out : (t+1)*out]
		if len(m.B) == out {
			copy(dst, m.B)
		}
		matVecAddF32(dst, m.F, x[t*inp:(t+1)*inp])
	}
	return y
}

// SeqLayerAny supports modm0 containing float32 modl0 (as in acc2int.dnni).
type Modm0Any struct {
	Layers []struct {
		Kind  string
		L0    *Modl0F32
		L1    *Modl1
		Alpha float32
	}
}

func ParseModm0Any(n *DnniNode) (*Modm0Any, error) {
	if n.Tag != "modm0" {
		return nil, fmt.Errorf("expected modm0, got %q", n.Tag)
	}
	m := &Modm0Any{}
	for _, c := range n.Children {
		var l struct {
			Kind  string
			L0    *Modl0F32
			L1    *Modl1
			Alpha float32
		}
		l.Kind = c.Tag
		switch c.Tag {
		case "modl0":
			var err error
			if l.L0, err = ParseModl0Any(c); err != nil {
				return nil, err
			}
		case "modl1":
			var err error
			if l.L1, err = ParseModl1(c); err != nil {
				return nil, err
			}
		case "moda0", "moda1", "moda2", "moda5", "moda7":
		case "moda3", "moda4":
			l.Alpha = math.Float32frombits(binary.LittleEndian.Uint32(c.Payload[0:4]))
		default:
			return nil, fmt.Errorf("modm0: unsupported %q", c.Tag)
		}
		m.Layers = append(m.Layers, l)
	}
	return m, nil
}

func (m *Modm0Any) Forward(x []float32, T int) []float32 {
	cur := x
	owned := false
	for _, l := range m.Layers {
		switch l.Kind {
		case "modl0":
			cur = l.L0.Forward(cur, T)
			owned = true
		case "modl1":
			cur = l.L1.Forward(cur, T)
			owned = true
		case "moda5":
		default:
			if !owned {
				cp := make([]float32, len(cur))
				copy(cp, cur)
				cur = cp
				owned = true
			}
			applyActInPlace(cur, l.Kind, l.Alpha)
		}
	}
	return cur
}

// PhoneFeat describes one phone slot entering _mlien0 across im/acc2int/am.
type PhoneFeat struct {
	PhoneID int
	LangID  int
	Aux22   [22]float32 // 18 POS one-hot + word/mora start + accent L/H + phrase start
	Pitch   float32     // normalized phone pitch from acc2int/im (in [0,1])
	HasPitch bool
	DurFrames int       // frame count (5ms/frame) from im
}

// Mlien0 is the shared multilingual phone encoder:
// concat(PhoneEmb(64), Aux22(22), LangEmb(8)) -> Modl0(94 -> 128).
type Mlien0 struct {
	AuxDim   int
	OutDim   int
	PhoneEmb *Modl4
	LangEmb  *Modl4
	Proj     *Modl0
}

func ParseMlien0(n *DnniNode) (*Mlien0, error) {
	if n.Tag != "_mlien0" || len(n.Children) != 3 || len(n.Payload) < 8 {
		return nil, fmt.Errorf("_mlien0: bad node")
	}
	pe, err := ParseModl4(n.Children[0])
	if err != nil {
		return nil, err
	}
	le, err := ParseModl4(n.Children[1])
	if err != nil {
		return nil, err
	}
	pr, err := ParseModl0(n.Children[2])
	if err != nil {
		return nil, err
	}
	return &Mlien0{
		AuxDim:   int(binary.LittleEndian.Uint32(n.Payload[0:4])),
		OutDim:   int(binary.LittleEndian.Uint32(n.Payload[4:8])),
		PhoneEmb: pe,
		LangEmb:  le,
		Proj:     pr,
	}, nil
}

// Forward encodes P phones into P*OutDim floats. When maskAccent is true,
// Aux22[19] and Aux22[20] are zeroed (matching _ttsdf0's _ttsfe0 call).
func (m *Mlien0) Forward(phones []PhoneFeat, maskAccent bool) []float32 {
	P := len(phones)
	inDim := m.PhoneEmb.Dim + m.AuxDim + m.LangEmb.Dim
	buf := make([]float32, P*inDim)
	for i, ph := range phones {
		row := buf[i*inDim : (i+1)*inDim]
		m.PhoneEmb.Lookup(row[:m.PhoneEmb.Dim], ph.PhoneID)
		copy(row[m.PhoneEmb.Dim:m.PhoneEmb.Dim+m.AuxDim], ph.Aux22[:m.AuxDim])
		if maskAccent && m.AuxDim > 20 {
			row[m.PhoneEmb.Dim+19] = 0
			row[m.PhoneEmb.Dim+20] = 0
		}
		m.LangEmb.Lookup(row[m.PhoneEmb.Dim+m.AuxDim:], ph.LangID)
	}
	return m.Proj.Forward(buf, P)
}

// RaisedCosBasis matches engine 0xb158a0 verbatim.
func RaisedCosBasis(dst []float32, x float32) {
	n := len(dst)
	fn := float32(n)
	for i := 0; i < n; i++ {
		c := float32(i-1) / fn
		ang := (x - c) * float32(2.0*math.Pi)
		dst[i] = float32(0.5*math.Cos(float64(ang)) + 0.5)
	}
}

// Didsv0 is the single-pass sinusoidal-conditioned WaveNet sampler (_didsv0).
type Didsv0 struct {
	Dim    int
	EmbDim int
	Scale  float32
	Coarse *Modl0
	WN     *Ncwnv0
	Head   *Modm0
}

func ParseDidsv0(n *DnniNode) (*Didsv0, error) {
	if n.Tag != "_didsv0" || len(n.Children) != 3 || len(n.Payload) < 12 {
		return nil, fmt.Errorf("_didsv0: bad node")
	}
	c, err := ParseModl0(n.Children[0])
	if err != nil {
		return nil, err
	}
	w, err := ParseNcwnv0(n.Children[1])
	if err != nil {
		return nil, err
	}
	h, err := ParseModm0(n.Children[2])
	if err != nil {
		return nil, err
	}
	return &Didsv0{
		Dim:    int(binary.LittleEndian.Uint32(n.Payload[0:4])),
		EmbDim: int(binary.LittleEndian.Uint32(n.Payload[4:8])),
		Scale:  math.Float32frombits(binary.LittleEndian.Uint32(n.Payload[8:12])),
		Coarse: c,
		WN:     w,
		Head:   h,
	}, nil
}

func sinCosEmbed(val float32, dim int, scale float32) []float32 {
	out := make([]float32, dim)
	half := dim / 2
	arg := val * scale
	for i := 0; i < half; i++ {
		denom := float32(math.Pow(10000.0, float64(float32(2*i)/float32(dim))))
		a := float64(arg / denom)
		out[i] = float32(math.Sin(a))
		out[half+i] = float32(math.Cos(a))
	}
	return out
}

func (d *Didsv0) Forward(cond256, prevCoarse, noise []float32, T int, t1, t2 float32) []float32 {
	cDim := len(cond256) / T
	coarse := d.Coarse.Forward(prevCoarse, T)
	e1 := sinCosEmbed(t1, d.EmbDim, d.Scale)
	e2 := sinCosEmbed(t2, d.EmbDim, d.Scale)
	fullDim := cDim + 2*d.EmbDim + d.Dim
	cf := make([]float32, T*fullDim)
	for t := 0; t < T; t++ {
		row := cf[t*fullDim : (t+1)*fullDim]
		copy(row[:cDim], cond256[t*cDim:(t+1)*cDim])
		copy(row[cDim:cDim+d.EmbDim], e1)
		copy(row[cDim+d.EmbDim:cDim+2*d.EmbDim], e2)
		copy(row[cDim+2*d.EmbDim:], noise[t*d.Dim:(t+1)*d.Dim])
	}
	w := d.WN.Forward(coarse, cf, T)
	return d.Head.Forward(w, T)
}

// StyleEntry holds one emotion entry from stylebook.dnni (_stbkv1).
type StyleEntry struct {
	Name             string
	Vec32            [32]float32
	BapOffset        [5]float32 // raw[32:37] (stylebook_bap_offset_start)
	GainDB           float32    // raw[37] (stylebook_volume_start), e.g. -1.0 dB
	PitchLogitOffset float32    // raw[38] (stylebook_int_offset_start), e.g. +0.08
	OverallSpeed     float32    // raw[39] (stylebook_overall_speed_start) if present
	Raw              []float32
}

// Stylebook holds parsed narrator emotions from stylebook.dnni (_stbkv1).
type Stylebook struct {
	Entries []StyleEntry
}

func ParseStylebook(data []byte) (*Stylebook, error) {
	root, err := ParseDnniTreeKind(data, "stylebook")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_stbkv1" || len(root.Children) < 1 || len(root.Payload) < 4 {
		return nil, fmt.Errorf("stylebook: bad root %q", root.Tag)
	}
	p := root.Payload
	cnt := int(binary.LittleEndian.Uint32(p[0:4]))
	pos := 4
	names := make([]string, cnt)
	for i := 0; i < cnt; i++ {
		if pos+4 > len(p) {
			return nil, fmt.Errorf("stylebook: truncated name len")
		}
		l := int(binary.LittleEndian.Uint32(p[pos : pos+4]))
		pos += 4
		if pos+l > len(p) {
			return nil, fmt.Errorf("stylebook: truncated name")
		}
		names[i] = string(p[pos : pos+l])
		pos += l
	}
	grp := root.Children[0].Children
	start := 0
	if len(grp) == cnt+1 && grp[0].Tag != "prim1" {
		start = 1 // v1 has leading cmpno before prim1[0..cnt-1]
	}
	sb := &Stylebook{Entries: make([]StyleEntry, 0, cnt)}
	for i := 0; i < cnt; i++ {
		if start+i >= len(grp) || grp[start+i].Tag != "prim1" {
			return nil, fmt.Errorf("stylebook: missing prim1 for %q", names[i])
		}
		v, err := ParsePrim1(grp[start+i])
		if err != nil || len(v) < 32 {
			return nil, fmt.Errorf("stylebook: bad prim1 for %q: %v", names[i], err)
		}
		e := StyleEntry{Name: names[i], Raw: v}
		copy(e.Vec32[:], v[:32])
		if len(v) >= 37 {
			copy(e.BapOffset[:], v[32:37])
		}
		if len(v) > 37 {
			e.GainDB = v[37]
		}
		if len(v) > 38 {
			e.PitchLogitOffset = v[38]
		}
		if len(v) > 39 {
			e.OverallSpeed = v[39]
		}
		sb.Entries = append(sb.Entries, e)
	}
	return sb, nil
}

func (s *Stylebook) Get(name string) (StyleEntry, bool) {
	if name == "" {
		name = "normal"
	}
	for _, e := range s.Entries {
		if e.Name == name {
			return e, true
		}
	}
	if len(s.Entries) > 0 {
		return s.Entries[0], false
	}
	return StyleEntry{}, false
}

// AcousticModel holds the parsed _ttscs1 (am.dnni) F0 + timbre networks.
type AcousticModel struct {
	// _ttsdf0 (F0)
	DFSpkEmb    *Modl4
	DFMlien     *Mlien0
	DFBiGRU     *Modl6
	DFPhoneConv *Modm0
	DFCoarseMLP *Modm0
	DFEncWN     *Ncwnv0
	DFDidsv     *Didsv0
	DFPitchBins int // 8

	// _ttsdt0 (Timbre)
	DTUseDCT    bool
	DTDCTInv    *Prim0Mat
	DTFeatNorm  *Cmpu0
	DTSpkEmb    *Modl4
	DTMlien     *Mlien0
	DTCoarseMLP *Modm0
	DTEncWN     *Ncwnv0
	DTDidsv     *Didsv0
	DTSpecWN    *Ncwnv0
	DTSpecHead  *Modm0
	DTAuxWN     *Ncwnv0
	DTAuxHead   *Modm0
}

// ParseAcousticModel loads a _ttscs1 acoustic model from raw am.dnni bytes (v1 or v2).
func ParseAcousticModel(data []byte) (*AcousticModel, error) {
	root, err := ParseDnniTreeKind(data, "am")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_ttscs1" || len(root.Children) != 2 {
		return nil, fmt.Errorf("am: bad root %q (%d ch)", root.Tag, len(root.Children))
	}
	df := root.Children[0]
	dt := root.Children[1]
	if df.Tag != "_ttsdf0" || len(df.Children) != 3 {
		return nil, fmt.Errorf("am: bad _ttsdf0 %q", df.Tag)
	}
	if dt.Tag != "_ttsdt0" || len(dt.Children) != 8 {
		return nil, fmt.Errorf("am: bad _ttsdt0 %q", dt.Tag)
	}
	am := &AcousticModel{}
	if am.DFSpkEmb, err = ParseModl4(df.Children[0]); err != nil {
		return nil, err
	}
	fe := df.Children[1]
	if len(fe.Payload) >= 12 {
		am.DFPitchBins = int(binary.LittleEndian.Uint32(fe.Payload[8:12]))
	} else {
		am.DFPitchBins = 8
	}
	if am.DFMlien, err = ParseMlien0(fe.Children[0]); err != nil {
		return nil, err
	}
	if am.DFBiGRU, err = ParseModl6(fe.Children[1]); err != nil {
		return nil, err
	}
	if am.DFPhoneConv, err = ParseModm0(fe.Children[2]); err != nil {
		return nil, err
	}
	if am.DFCoarseMLP, err = ParseModm0(fe.Children[3]); err != nil {
		return nil, err
	}
	if am.DFEncWN, err = ParseNcwnv0(fe.Children[4]); err != nil {
		return nil, err
	}
	if am.DFDidsv, err = ParseDidsv0(df.Children[2]); err != nil {
		return nil, err
	}

	teef := dt.Children[0]
	am.DTUseDCT = len(teef.Payload) > 0 && teef.Payload[0] != 0
	if am.DTDCTInv, err = ParsePrim0(teef.Children[1].Children[1]); err != nil {
		return nil, err
	}
	if am.DTFeatNorm, err = ParseCmpu0(teef.Children[2]); err != nil {
		return nil, err
	}
	if am.DTSpkEmb, err = ParseModl4(dt.Children[1]); err != nil {
		return nil, err
	}
	te := dt.Children[2]
	if am.DTMlien, err = ParseMlien0(te.Children[0]); err != nil {
		return nil, err
	}
	if am.DTCoarseMLP, err = ParseModm0(te.Children[1]); err != nil {
		return nil, err
	}
	if am.DTEncWN, err = ParseNcwnv0(te.Children[2]); err != nil {
		return nil, err
	}
	if am.DTDidsv, err = ParseDidsv0(dt.Children[3]); err != nil {
		return nil, err
	}
	if am.DTSpecWN, err = ParseNcwnv0(dt.Children[4]); err != nil {
		return nil, err
	}
	if am.DTSpecHead, err = ParseModm0(dt.Children[5]); err != nil {
		return nil, err
	}
	if am.DTAuxWN, err = ParseNcwnv0(dt.Children[6]); err != nil {
		return nil, err
	}
	if am.DTAuxHead, err = ParseModm0(dt.Children[7]); err != nil {
		return nil, err
	}
	return am, nil
}

// Predict computes raw T*72 vocoder frames (for NHV.Synthesize) from phone
// features with durations & pitch targets, speaker ID, and 32-dim style vector.
func (am *AcousticModel) Predict(phones []PhoneFeat, spkID int, style32 [32]float32, pitchShiftHzScale float32) (voc72 []float32, f0Norm []float32, T int) {
	return am.PredictWithBap(phones, spkID, style32, [5]float32{}, pitchShiftHzScale)
}

// PredictWithBap is like Predict and adds the stylebook's 5-band BAP offsets
// before clamping aperiodicities to [0, 1].
func (am *AcousticModel) PredictWithBap(phones []PhoneFeat, spkID int, style32 [32]float32, bapOff [5]float32, pitchShiftHzScale float32) (voc72 []float32, f0Norm []float32, T int) {
	return am.predictCore(phones, spkID, style32, bapOff, pitchShiftHzScale, nil, nil, nil, nil)
}

// PredictPerFrame runs am.dnni with per-phone DF styles and smoothly varying
// per-frame DT styles, 5-band BAP offsets, and F0 pitch scales (single-pass
// inline multi-emotion synthesis).
func (am *AcousticModel) PredictPerFrame(
	phones []PhoneFeat,
	spkID int,
	phoneStyles [][32]float32,
	frameStyles [][32]float32,
	frameBap [][5]float32,
	framePitchScale []float32,
) (voc72 []float32, f0Norm []float32, T int) {
	return am.predictCore(phones, spkID, [32]float32{}, [5]float32{}, 1.0, phoneStyles, frameStyles, frameBap, framePitchScale)
}

func (am *AcousticModel) predictCore(
	phones []PhoneFeat,
	spkID int,
	style32 [32]float32,
	bapOff [5]float32,
	pitchShiftHzScale float32,
	phoneStyles [][32]float32,
	frameStyles [][32]float32,
	frameBap [][5]float32,
	framePitchScale []float32,
) (voc72 []float32, f0Norm []float32, T int) {
	P := len(phones)
	for _, ph := range phones {
		T += ph.DurFrames
	}
	if P == 0 || T == 0 {
		return nil, nil, 0
	}

	// --- _ttsdf0: F0 contour prediction ---
	df128 := am.DFMlien.Forward(phones, true)
	bg512 := am.DFBiGRU.Forward(df128, P)
	pb := am.DFPitchBins
	sDim := 512 + pb + 32
	sRows := make([]float32, P*sDim)
	for i, ph := range phones {
		row := sRows[i*sDim : (i+1)*sDim]
		copy(row[:512], bg512[i*512:(i+1)*512])
		pv := float32(0.5)
		if ph.HasPitch {
			pv = ph.Pitch
		}
		RaisedCosBasis(row[512:512+pb], pv)
		if len(phoneStyles) == P {
			copy(row[512+pb:], phoneStyles[i][:])
		} else {
			copy(row[512+pb:], style32[:])
		}
	}
	fePh256 := am.DFPhoneConv.Forward(sRows, P)

	spkDF := make([]float32, 32)
	am.DFSpkEmb.Lookup(spkDF, spkID)
	feFr292 := make([]float32, T*292)
	posArr := make([]float32, T)
	phOfFrame := make([]int, T)
	fi := 0
	for i, ph := range phones {
		d := ph.DurFrames
		for k := 0; k < d; k++ {
			var pos float32
			if d > 1 {
				pos = float32(k) / float32(d-1)
			}
			posArr[fi] = pos
			phOfFrame[fi] = i
			row := feFr292[fi*292 : (fi+1)*292]
			copy(row[:256], fePh256[i*256:(i+1)*256])
			RaisedCosBasis(row[256:260], pos)
			copy(row[260:292], spkDF)
			fi++
		}
	}
	dfCoarse := am.DFCoarseMLP.Forward(feFr292, T)
	dfEnc := am.DFEncWN.Forward(feFr292, nil, T)
	rngDF := newMT19937Normal(5489)
	dfNoise := make([]float32, T)
	for t := 0; t < T; t++ {
		dfNoise[t] = rngDF.next() * 0.5
	}
	f0Norm = am.DFDidsv.Forward(dfEnc, dfCoarse, dfNoise, T, 0.6, 0.5)
	if len(framePitchScale) == T {
		for t := 0; t < T; t++ {
			sc := framePitchScale[t]
			if sc > 0 && sc != 1.0 {
				hz := am.DTFeatNorm.DenormalizeVal(1, f0Norm[t]) * sc
				f0Norm[t] = am.DTFeatNorm.NormalizeVal(1, hz, false)
			}
		}
	} else if pitchShiftHzScale > 0 && pitchShiftHzScale != 1.0 {
		for t := 0; t < T; t++ {
			hz := am.DTFeatNorm.DenormalizeVal(1, f0Norm[t]) * pitchShiftHzScale
			f0Norm[t] = am.DTFeatNorm.NormalizeVal(1, hz, false)
		}
	}

	// --- _ttsdt0: spectral envelope + VUV + Rd + 5-band aperiodicity ---
	dt128 := am.DTMlien.Forward(phones, false)
	spkDT := make([]float32, 32)
	am.DTSpkEmb.Lookup(spkDT, spkID)
	teFr200 := make([]float32, T*200)
	for t := 0; t < T; t++ {
		i := phOfFrame[t]
		row := teFr200[t*200 : (t+1)*200]
		copy(row[:128], dt128[i*128:(i+1)*128])
		RaisedCosBasis(row[128:132], posArr[t])
		RaisedCosBasis(row[132:136], f0Norm[t])
		copy(row[136:168], spkDT)
		if len(frameStyles) == T {
			copy(row[168:200], frameStyles[t][:])
		} else {
			copy(row[168:200], style32[:])
		}
	}
	dtCoarse := am.DTCoarseMLP.Forward(teFr200, T)
	dtEnc := am.DTEncWN.Forward(teFr200, nil, T)
	rngDT := newMT19937Normal(5489)
	dtNoise := make([]float32, T*2)
	for i := range dtNoise {
		dtNoise[i] = rngDT.next() * 0.75
	}
	d2 := am.DTDidsv.Forward(dtEnc, dtCoarse, dtNoise, T, 0.995, 1.0)
	spec64 := am.DTSpecHead.Forward(am.DTSpecWN.Forward(dtEnc, d2, T), T)
	aux7 := am.DTAuxHead.Forward(am.DTAuxWN.Forward(dtEnc, spec64, T), T)

	// Pack 72 lanes and _teefv0::decode (0xb132f0).
	voc72 = make([]float32, T*72)
	var dctTmp [64]float32
	for t := 0; t < T; t++ {
		a := aux7[t*7 : (t+1)*7]
		s := spec64[t*64 : (t+1)*64]
		dst := voc72[t*72 : (t+1)*72]
		dst[0] = a[0]
		dst[1] = f0Norm[t]
		dst[2] = a[1]
		copy(dst[3:67], s)
		copy(dst[67:72], a[2:7])
		for j := 0; j < 72; j++ {
			dst[j] = am.DTFeatNorm.DenormalizeVal(j, dst[j])
		}
		if dst[0] > 0.5 {
			dst[0] = 1.0
		} else {
			dst[0] = 0.0
		}
		dst[2] = clampF32(dst[2], 0.01, 3.0)
		bOff := bapOff
		if len(frameBap) == T {
			bOff = frameBap[t]
		}
		for j := 67; j < 72; j++ {
			dst[j] = clampF32(dst[j]+bOff[j-67], 0.0, 1.0)
		}
		if am.DTUseDCT {
			for k := range dctTmp {
				dctTmp[k] = 0
			}
			matVecAddF32(dctTmp[:], am.DTDCTInv, dst[3:67])
			copy(dst[3:67], dctTmp[:])
		}
	}
	return voc72, f0Norm, T
}

// mt19937Normal matches GNU libstdc++ std::mt19937 + std::normal_distribution<float>(0,1).
type mt19937Normal struct {
	mt    [624]uint32
	idx   int
	has   bool
	spare float32
}

func newMT19937Normal(seed uint32) *mt19937Normal {
	r := &mt19937Normal{idx: 624}
	r.mt[0] = seed
	for i := uint32(1); i < 624; i++ {
		prev := r.mt[i-1]
		r.mt[i] = 1812433253*(prev^(prev>>30)) + i
	}
	return r
}

func (r *mt19937Normal) nextU32() uint32 {
	if r.idx >= 624 {
		for k := 0; k < 624; k++ {
			y := (r.mt[k] & 0x80000000) | (r.mt[(k+1)%624] & 0x7fffffff)
			r.mt[k] = r.mt[(k+397)%624] ^ (y >> 1)
			if y&1 != 0 {
				r.mt[k] ^= 0x9908b0df
			}
		}
		r.idx = 0
	}
	y := r.mt[r.idx]
	r.idx++
	y ^= y >> 11
	y ^= (y << 7) & 0x9d2c5680
	y ^= (y << 15) & 0xefc60000
	y ^= y >> 18
	return y
}

func (r *mt19937Normal) uniform() float32 {
	u := float32(r.nextU32()) / float32(4294967296.0)
	if u >= 1.0 {
		u = math.Nextafter32(1.0, 0.0)
	}
	return u
}

func (r *mt19937Normal) next() float32 {
	if r.has {
		r.has = false
		return r.spare
	}
	for {
		x := 2.0*r.uniform() - 1.0
		y := 2.0*r.uniform() - 1.0
		s := x*x + y*y
		if s > 0 && s < 1.0 {
			f := float32(math.Sqrt(float64(-2.0 * float32(math.Log(float64(s))) / s)))
			r.spare = x * f
			r.has = true
			return y * f
		}
	}
}
