package syllafmt

// prosody.go — pure-Go implementations of the neural prosody stack:
//   - PhoneEncoder (pe.dnni: _phenc1 / _mlfmt0 / _psv2 / _taffv0 / _taltv0)
//   - CharEmbedCache (components/charembeds/*/{key,data} float32 cache)
//   - LangModel (lm.dnni: _lmbrt1 = _lmce0 + _lmhw0 + _lmbrt0 6-layer Transformer)
//   - IntonationModel (im.dnni: _imprd1 = _mlien0 + 5x _imkrn0 ensemble)
//   - Acc2IntModel (acc2int.dnni: _ac2in1 residual accent-to-intonation network)
//
// All per-utterance features are computed strictly from .dnni model weights.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
)

// --- PhoneEncoder (pe.dnni: _phenc1) ---

// PhoneSet is a parsed _psv2 table containing phone names, categories, and
// mapping targets into the shared multiphone inventory.
type PhoneSet struct {
	Name       string
	Phones     []string
	Categories []string
	MultiMap   []string
	ByName     map[string]int
}

func parsePsv2(pay []byte) (*PhoneSet, error) {
	pos := 0
	readStr := func() (string, error) {
		if pos+4 > len(pay) {
			return "", fmt.Errorf("_psv2: truncated string len at %d", pos)
		}
		l := int(binary.LittleEndian.Uint32(pay[pos : pos+4]))
		pos += 4
		if l < 0 || pos+l > len(pay) {
			return "", fmt.Errorf("_psv2: truncated string (%d) at %d", l, pos)
		}
		s := string(pay[pos : pos+l])
		pos += l
		return s, nil
	}
	readList := func() ([]string, error) {
		if pos+4 > len(pay) {
			return nil, fmt.Errorf("_psv2: truncated list len at %d", pos)
		}
		n := int(binary.LittleEndian.Uint32(pay[pos : pos+4]))
		pos += 4
		out := make([]string, n)
		for i := 0; i < n; i++ {
			s, err := readStr()
			if err != nil {
				return nil, err
			}
			out[i] = s
		}
		return out, nil
	}
	nm, err := readStr()
	if err != nil {
		return nil, err
	}
	phs, err := readList()
	if err != nil {
		return nil, err
	}
	cats, err := readList()
	if err != nil {
		return nil, err
	}
	mm, err := readList()
	if err != nil {
		return nil, err
	}
	if len(cats) != len(phs) || len(mm) != len(phs) {
		return nil, fmt.Errorf("_psv2 %q: length mismatch (%d/%d/%d)", nm, len(phs), len(cats), len(mm))
	}
	idx := make(map[string]int, len(phs))
	for i, s := range phs {
		idx[s] = i
	}
	return &PhoneSet{Name: nm, Phones: phs, Categories: cats, MultiMap: mm, ByName: idx}, nil
}

func parseTaltv0(pay []byte) ([]string, error) {
	if len(pay) < 4 {
		return nil, fmt.Errorf("_taltv0: too short")
	}
	n := int(binary.LittleEndian.Uint32(pay[0:4]))
	pos := 4
	out := make([]string, n)
	for i := 0; i < n; i++ {
		if pos+4 > len(pay) {
			return nil, fmt.Errorf("_taltv0: truncated len")
		}
		l := int(binary.LittleEndian.Uint32(pay[pos : pos+4]))
		pos += 4
		if l < 0 || pos+l > len(pay) {
			return nil, fmt.Errorf("_taltv0: truncated str")
		}
		out[i] = string(pay[pos : pos+l])
		pos += l
	}
	return out, nil
}

// PhoneEncoder parses pe.dnni (_phenc1) to map language-specific phones (e.g.
// Japanese romaji phones), POS tags, and accent tags ('_', 'L', 'H') into
// multiphone IDs and 22-dim auxiliary vectors.
type PhoneEncoder struct {
	LangCodes   []string
	LangByCode  map[string]int
	LangSets    []*PhoneSet
	Multi       *PhoneSet
	POSTags     []string
	POSByName   map[string]int // 1-based index into aux22 (0=unused, 1..16=tags, 17=unk)
	AccentTags  []string       // ["_", "L", "H"]
	AccentStart int            // 18
	WordStartAt int            // 21
}

// ParsePhoneEncoder parses pe.dnni (_phenc1) bytes (v1 or v2).
func ParsePhoneEncoder(data []byte) (*PhoneEncoder, error) {
	root, err := ParseDnniTreeKind(data, "pe")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_phenc1" || len(root.Children) < 2 {
		return nil, fmt.Errorf("pe: bad root %q (%d ch)", root.Tag, len(root.Children))
	}
	mlf := root.Children[0]
	if mlf.Tag != "_mlfmt0" || len(mlf.Children) != 2 || len(mlf.Payload) < 4 {
		return nil, fmt.Errorf("pe: bad _mlfmt0")
	}
	p := mlf.Payload
	nLang := int(binary.LittleEndian.Uint32(p[0:4]))
	off := 4
	if off+nLang*8 > len(p) {
		return nil, fmt.Errorf("pe: truncated _mlfmt0 header")
	}
	lens := make([]int, nLang)
	for i := 0; i < nLang; i++ {
		off += 4 // language ordinal
		lens[i] = int(binary.LittleEndian.Uint32(p[off : off+4]))
		off += 4
	}
	codes := make([]string, nLang)
	langMap := make(map[string]int, nLang)
	for i := 0; i < nLang; i++ {
		if off+lens[i] > len(p) {
			return nil, fmt.Errorf("pe: truncated lang code")
		}
		codes[i] = string(p[off : off+lens[i]])
		langMap[codes[i]] = i
		off += lens[i]
	}
	lch := mlf.Children[0].Children
	if len(lch) != nLang {
		return nil, fmt.Errorf("pe: lang set count %d != %d", len(lch), nLang)
	}
	sets := make([]*PhoneSet, nLang)
	for i, c := range lch {
		ps, err := parsePsv2(c.Payload)
		if err != nil {
			return nil, err
		}
		sets[i] = ps
	}
	multi, err := parsePsv2(mlf.Children[1].Payload)
	if err != nil {
		return nil, err
	}
	taff := root.Children[1]
	if taff.Tag != "_taffv0" || len(taff.Children) < 3 {
		return nil, fmt.Errorf("pe: bad _taffv0")
	}
	posTags, err := parseTaltv0(taff.Children[1].Payload)
	if err != nil {
		return nil, err
	}
	accTags, err := parseTaltv0(taff.Children[2].Payload)
	if err != nil {
		return nil, err
	}
	posMap := make(map[string]int, len(posTags))
	for i, s := range posTags {
		posMap[s] = i + 1 // 1-based; 0=pad, len+1=unk
	}
	accStart := len(posTags) + 2 // 18 for 16 POS tags
	return &PhoneEncoder{
		LangCodes:   codes,
		LangByCode:  langMap,
		LangSets:    sets,
		Multi:       multi,
		POSTags:     posTags,
		POSByName:   posMap,
		AccentTags:  accTags,
		AccentStart: accStart,
		WordStartAt: accStart + len(accTags),
	}, nil
}

// EncodeJaPhone converts a Japanese romaji phone string into its multiphone ID
// and reports whether it is a vowel/moraic-N (accent/pitch-bearing).
func (pe *PhoneEncoder) EncodeJaPhone(romaji string) (multiID int, isVowel bool, ok bool) {
	li, exists := pe.LangByCode["ja"]
	if !exists {
		return 0, false, false
	}
	ps := pe.LangSets[li]
	pi, exists := ps.ByName[romaji]
	if !exists {
		return 0, false, false
	}
	mp := ps.MultiMap[pi]
	mid, exists := pe.Multi.ByName[mp]
	if !exists {
		return 0, false, false
	}
	return mid, ps.Categories[pi] == "vowel", true
}

// BuildJaPhone constructs a PhoneFeat for one Japanese phone.
// accent is 0 ('_'), 1 ('L'), or 2 ('H').
func (pe *PhoneEncoder) BuildJaPhone(romaji, posTag string, accent int, wordStart bool) (PhoneFeat, error) {
	mid, isVowel, ok := pe.EncodeJaPhone(romaji)
	if !ok {
		return PhoneFeat{}, fmt.Errorf("pe: unknown Japanese phone %q", romaji)
	}
	pf := PhoneFeat{
		PhoneID:  mid,
		LangID:   pe.LangByCode["ja"],
		HasPitch: isVowel,
	}
	if pid, exists := pe.POSByName[posTag]; exists && pid < 22 {
		pf.Aux22[pid] = 1.0
	} else if pe.AccentStart-1 < 22 {
		// Fallback to OOV POS slot (17) if unknown; use 補助記号(1) for silence.
		if romaji == "sil" || romaji == "pau" || romaji == "br" {
			pf.Aux22[1] = 1.0
		} else {
			pf.Aux22[pe.AccentStart-1] = 1.0
		}
	}
	if !isVowel {
		accent = 0
	}
	if accent < 0 || accent >= len(pe.AccentTags) {
		accent = 0
	}
	if pe.AccentStart+accent < 22 {
		pf.Aux22[pe.AccentStart+accent] = 1.0
	}
	if wordStart && pe.WordStartAt < 22 {
		pf.Aux22[pe.WordStartAt] = 1.0
	}
	return pf, nil
}

// --- CharEmbedCache (components/charembeds/*/{key,data}) ---

// CharEmbedCache stores precomputed float32 word embeddings matching _lmce0.
type CharEmbedCache struct {
	Dim   int
	Hash0 uint32
	Hash1 uint32
	Index map[string]int
	Data  []float32
}

// ParseCharEmbedCache loads key, data, and optional 16-byte desc files.
func ParseCharEmbedCache(descBytes, keyBytes, dataBytes []byte) (*CharEmbedCache, error) {
	dim := 256
	var h0, h1 uint32
	if len(descBytes) >= 16 {
		h0 = binary.LittleEndian.Uint32(descBytes[0:4])
		h1 = binary.LittleEndian.Uint32(descBytes[4:8])
		dim = int(binary.LittleEndian.Uint32(descBytes[12:16]))
	}
	parts := bytes.Split(keyBytes, []byte{0})
	keys := make([]string, 0, len(parts))
	for _, p := range parts {
		if len(p) > 0 {
			keys = append(keys, string(p))
		}
	}
	if len(dataBytes) < len(keys)*dim*4 {
		return nil, fmt.Errorf("charembeds: data too small (%d < %d)", len(dataBytes), len(keys)*dim*4)
	}
	idx := make(map[string]int, len(keys))
	for i, k := range keys {
		idx[k] = i
	}
	nf := len(keys) * dim
	data := make([]float32, nf)
	for i := 0; i < nf; i++ {
		data[i] = math.Float32frombits(binary.LittleEndian.Uint32(dataBytes[i*4:]))
	}
	return &CharEmbedCache{Dim: dim, Hash0: h0, Hash1: h1, Index: idx, Data: data}, nil
}

// Lookup copies the cached embedding for word into a newly returned slice.
func (c *CharEmbedCache) Lookup(word string) ([]float32, bool) {
	if c == nil {
		return nil, false
	}
	i, ok := c.Index[word]
	if !ok {
		return nil, false
	}
	out := make([]float32, c.Dim)
	copy(out, c.Data[i*c.Dim:(i+1)*c.Dim])
	return out, true
}

// --- Transformer layers (modl7, modl8, modl10) ---

// Modl8 is LayerNorm over the last dimension.
type Modl8 struct {
	Eps   float32
	Gamma []float32
	Beta  []float32
}

func ParseModl8(n *DnniNode) (*Modl8, error) {
	if n.Tag != "modl8" || len(n.Payload) < 4 || len(n.Children) != 2 {
		return nil, fmt.Errorf("modl8: bad node %q", n.Tag)
	}
	eps := math.Float32frombits(binary.LittleEndian.Uint32(n.Payload[0:4]))
	g, err := ParsePrim1(n.Children[0])
	if err != nil {
		return nil, err
	}
	b, err := ParsePrim1(n.Children[1])
	if err != nil {
		return nil, err
	}
	return &Modl8{Eps: eps, Gamma: g, Beta: b}, nil
}

func (l *Modl8) Forward(x []float32, T int) []float32 {
	D := len(l.Gamma)
	out := make([]float32, T*D)
	for t := 0; t < T; t++ {
		row := x[t*D : (t+1)*D]
		dst := out[t*D : (t+1)*D]
		var sum float64
		for j := 0; j < D; j++ {
			sum += float64(row[j])
		}
		mu := sum / float64(D)
		var vsum float64
		for j := 0; j < D; j++ {
			d := float64(row[j]) - mu
			vsum += d * d
		}
		inv := float32(1.0 / math.Sqrt(vsum/float64(D)+float64(l.Eps)))
		muf := float32(mu)
		for j := 0; j < D; j++ {
			dst[j] = (row[j]-muf)*inv*l.Gamma[j] + l.Beta[j]
		}
	}
	return out
}

// Modl7 is MultiheadAttention (Q, K, V, Out projections).
type Modl7 struct {
	Dim      int
	NumHeads int
	Q, K, V  *Modl0
	Out      *Modl0
}

func ParseModl7(n *DnniNode) (*Modl7, error) {
	if n.Tag != "modl7" || len(n.Payload) < 16 || len(n.Children) != 4 {
		return nil, fmt.Errorf("modl7: bad node %q", n.Tag)
	}
	dim := int(binary.LittleEndian.Uint32(n.Payload[0:4]))
	nh := int(binary.LittleEndian.Uint32(n.Payload[12:16]))
	var err error
	m := &Modl7{Dim: dim, NumHeads: nh}
	if m.Q, err = ParseModl0(n.Children[0]); err != nil {
		return nil, err
	}
	if m.K, err = ParseModl0(n.Children[1]); err != nil {
		return nil, err
	}
	if m.V, err = ParseModl0(n.Children[2]); err != nil {
		return nil, err
	}
	if m.Out, err = ParseModl0(n.Children[3]); err != nil {
		return nil, err
	}
	return m, nil
}

func (m *Modl7) SelfAttention(x []float32, T int) []float32 {
	D := m.Dim
	nh := m.NumHeads
	dh := D / nh
	scale := float64(1.0 / math.Sqrt(float64(dh)))
	q := m.Q.Forward(x, T)
	k := m.K.Forward(x, T)
	v := m.V.Forward(x, T)
	ctx := make([]float32, T*D)
	scores := make([]float64, T)
	for h := 0; h < nh; h++ {
		off := h * dh
		for i := 0; i < T; i++ {
			qi := q[i*D+off : i*D+off+dh]
			maxS := math.Inf(-1)
			for j := 0; j < T; j++ {
				kj := k[j*D+off : j*D+off+dh]
				var dot float64
				for d := 0; d < dh; d++ {
					dot += float64(qi[d]) * float64(kj[d])
				}
				s := dot * scale
				scores[j] = s
				if s > maxS {
					maxS = s
				}
			}
			var wsum float64
			for j := 0; j < T; j++ {
				w := math.Exp(scores[j] - maxS)
				scores[j] = w
				wsum += w
			}
			invW := 1.0 / wsum
			dst := ctx[i*D+off : i*D+off+dh]
			for j := 0; j < T; j++ {
				w := float32(scores[j] * invW)
				vj := v[j*D+off : j*D+off+dh]
				for d := 0; d < dh; d++ {
					dst[d] += w * vj[d]
				}
			}
		}
	}
	return m.Out.Forward(ctx, T)
}

// Modl10 is a TransformerEncoderLayer supporting both post-LN (NormFirst=false)
// and pre-LN (NormFirst=true), matching engine 0xa831f0.
type Modl10 struct {
	NormFirst bool
	MHA       *Modl7
	FF1       *Modl0
	FF2       *Modl0
	LN1       *Modl8
	LN2       *Modl8
	ActKind   string
	ActAlpha  float32
}

func ParseModl10(n *DnniNode) (*Modl10, error) {
	if n.Tag != "modl10" || len(n.Children) != 6 {
		return nil, fmt.Errorf("modl10: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	var err error
	l := &Modl10{NormFirst: len(n.Payload) > 0 && n.Payload[0] != 0}
	if l.MHA, err = ParseModl7(n.Children[0]); err != nil {
		return nil, err
	}
	if l.FF1, err = ParseModl0(n.Children[1]); err != nil {
		return nil, err
	}
	if l.FF2, err = ParseModl0(n.Children[2]); err != nil {
		return nil, err
	}
	if l.LN1, err = ParseModl8(n.Children[3]); err != nil {
		return nil, err
	}
	if l.LN2, err = ParseModl8(n.Children[4]); err != nil {
		return nil, err
	}
	act := n.Children[5]
	l.ActKind = act.Tag
	if (act.Tag == "moda3" || act.Tag == "moda4") && len(act.Payload) >= 4 {
		l.ActAlpha = math.Float32frombits(binary.LittleEndian.Uint32(act.Payload[0:4]))
	}
	return l, nil
}

func (l *Modl10) Forward(x []float32, T int) []float32 {
	if l.NormFirst {
		xn := l.LN1.Forward(x, T)
		a := l.MHA.SelfAttention(xn, T)
		for i := range a {
			a[i] += x[i]
		}
		an := l.LN2.Forward(a, T)
		f := l.FF1.Forward(an, T)
		applyActInPlace(f, l.ActKind, l.ActAlpha)
		f2 := l.FF2.Forward(f, T)
		for i := range f2 {
			f2[i] += a[i]
		}
		return f2
	}
	a := l.MHA.SelfAttention(x, T)
	for i := range a {
		a[i] += x[i]
	}
	h := l.LN1.Forward(a, T)
	f := l.FF1.Forward(h, T)
	applyActInPlace(f, l.ActKind, l.ActAlpha)
	f2 := l.FF2.Forward(f, T)
	for i := range f2 {
		f2[i] += h[i]
	}
	return l.LN2.Forward(f2, T)
}

// --- LangModel (lm.dnni: _lmbrt1) ---

// Special LM token kinds matching _lmce0 (0xa87f60).
const (
	LMTokWord  = -1
	LMTokUnk   = 0 // <UNK>
	LMTokStart = 1 // <START>
	LMTokEnd   = 2 // <END>
)

// LMToken is either a UTF-8 word (Special == LMTokWord) or a special token.
type LMToken struct {
	Word    string
	Special int // LMTokWord, LMTokUnk, LMTokStart, or LMTokEnd
}

// LangModel implements _lmbrt1 = _lmce0 (char-CNN + highway) + _lmbrt0 (6-layer Transformer).
type LangModel struct {
	Hash0     uint32
	Hash1     uint32
	OutDim    int
	CharVocab map[rune]int
	CharEmb   *Modl4
	Convs     []*Modl1
	HWTrans   *Modm0 // transform (ReLU)
	HWGate    *Modm0 // carry gate (Sigmoid)
	Proj      *Modl0
	Layers    []*Modl10
	Cache     *CharEmbedCache // optional float32 word cache
}

// ParseLangModel parses lm.dnni (_lmbrt1) bytes (v1 or v2).
func ParseLangModel(data []byte) (*LangModel, error) {
	root, err := ParseDnniTreeKind(data, "lm")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_lmbrt1" || len(root.Children) != 2 {
		return nil, fmt.Errorf("lm: bad root %q (%d ch)", root.Tag, len(root.Children))
	}
	ce := root.Children[0]
	if ce.Tag != "_lmce0" || len(ce.Children) != 4 || len(ce.Payload) < 16 {
		return nil, fmt.Errorf("lm: bad _lmce0")
	}
	h0 := binary.LittleEndian.Uint32(ce.Payload[0:4])
	h1 := binary.LittleEndian.Uint32(ce.Payload[4:8])
	nv := int(binary.LittleEndian.Uint32(ce.Payload[8:12]))
	od := int(binary.LittleEndian.Uint32(ce.Payload[12:16]))
	if len(ce.Payload) < 16+nv*4 {
		return nil, fmt.Errorf("lm: truncated char vocab")
	}
	cvoc := make(map[rune]int, nv)
	for i := 0; i < nv; i++ {
		cp := rune(binary.LittleEndian.Uint32(ce.Payload[16+i*4:]))
		cvoc[cp] = i
	}
	cemb, err := ParseModl4(ce.Children[0])
	if err != nil {
		return nil, err
	}
	cch := ce.Children[1].Children
	convs := make([]*Modl1, len(cch))
	for i, c := range cch {
		if convs[i], err = ParseModl1(c); err != nil {
			return nil, err
		}
	}
	hw := ce.Children[2]
	if hw.Tag != "_lmhw0" || len(hw.Children) != 2 {
		return nil, fmt.Errorf("lm: bad _lmhw0")
	}
	hwt, err := ParseModm0(hw.Children[0])
	if err != nil {
		return nil, err
	}
	hwg, err := ParseModm0(hw.Children[1])
	if err != nil {
		return nil, err
	}
	proj, err := ParseModl0(ce.Children[3])
	if err != nil {
		return nil, err
	}
	brt := root.Children[1]
	if brt.Tag != "_lmbrt0" || len(brt.Children) != 1 {
		return nil, fmt.Errorf("lm: bad _lmbrt0")
	}
	lch := brt.Children[0].Children
	layers := make([]*Modl10, len(lch))
	for i, c := range lch {
		if layers[i], err = ParseModl10(c); err != nil {
			return nil, err
		}
	}
	return &LangModel{
		Hash0:     h0,
		Hash1:     h1,
		OutDim:    od,
		CharVocab: cvoc,
		CharEmb:   cemb,
		Convs:     convs,
		HWTrans:   hwt,
		HWGate:    hwg,
		Proj:      proj,
		Layers:    layers,
	}, nil
}

// AttachCache binds a CharEmbedCache if its hash matches _lmce0.
func (lm *LangModel) AttachCache(c *CharEmbedCache) {
	if c != nil && (c.Hash0 == 0 && c.Hash1 == 0 || (c.Hash0 == lm.Hash0 && c.Hash1 == lm.Hash1)) {
		lm.Cache = c
	}
}

// EncodeCharToken computes the 256-dim uncontextualized embedding for one token.
func (lm *LangModel) EncodeCharToken(tok LMToken, useCache bool) []float32 {
	if tok.Special == LMTokWord && useCache && lm.Cache != nil {
		if v, ok := lm.Cache.Lookup(tok.Word); ok {
			return v
		}
	}
	cDim := lm.CharEmb.Dim
	var seq []float32
	var L int
	if tok.Special != LMTokWord {
		// <UNK>(0): len 5+7=12 all zeros; <START>(1): len 7+7=14; <END>(2): len 5+7=12.
		if tok.Special == LMTokStart {
			L = 7 + 7
		} else {
			L = 5 + 7
		}
		seq = make([]float32, L*cDim)
		if tok.Special == LMTokStart || tok.Special == LMTokEnd {
			lm.CharEmb.Lookup(seq[:cDim], tok.Special)
		}
	} else {
		runes := []rune(tok.Word)
		L = len(runes) + 9 // BOW + runes + EOW + 7 trailing zero pads
		seq = make([]float32, L*cDim)
		lm.CharEmb.Lookup(seq[:cDim], 1)
		for i, r := range runes {
			if idx, ok := lm.CharVocab[r]; ok {
				lm.CharEmb.Lookup(seq[(1+i)*cDim:(2+i)*cDim], idx+4)
			}
		}
		lm.CharEmb.Lookup(seq[(1+len(runes))*cDim:(2+len(runes))*cDim], 2)
	}
	totW := 0
	for _, c := range lm.Convs {
		totW += c.OutDim()
	}
	pooled := make([]float32, totW)
	off := 0
	for _, c := range lm.Convs {
		w := c.OutDim()
		y, outLen := c.ForwardValid(seq, L)
		for j := 0; j < w; j++ {
			mx := y[j]
			for t := 1; t < outLen; t++ {
				if v := y[t*w+j]; v > mx {
					mx = v
				}
			}
			pooled[off+j] = float32(math.Tanh(float64(mx)))
		}
		off += w
	}
	h := lm.HWTrans.Forward(pooled, 1)
	g := lm.HWGate.Forward(pooled, 1)
	hw := make([]float32, totW)
	for i := 0; i < totW; i++ {
		hw[i] = g[i]*h[i] + (1.0-g[i])*pooled[i]
	}
	return lm.Proj.Forward(hw, 1)
}

// Forward runs _lmce0 + sinusoidal PE + 6-layer _lmbrt0 over tokens, returning
// len(tokens) * OutDim contextualized floats.
func (lm *LangModel) Forward(tokens []LMToken) []float32 {
	T := len(tokens)
	D := lm.OutDim
	if T == 0 {
		return nil
	}
	x := make([]float32, T*D)
	for t, tok := range tokens {
		emb := lm.EncodeCharToken(tok, true)
		copy(x[t*D:(t+1)*D], emb)
	}
	// Sinusoidal positional encoding (matching _lmbrt0 0xb41378).
	half := D / 2
	for pos := 0; pos < T; pos++ {
		row := x[pos*D : (pos+1)*D]
		for i := 0; i < half; i++ {
			denom := float32(math.Pow(10000.0, float64(float32(2*i)/float32(D))))
			ang := float64(float32(pos) / denom)
			row[i] += float32(math.Sin(ang))
			row[half+i] += float32(math.Cos(ang))
		}
	}
	for _, lay := range lm.Layers {
		x = lay.Forward(x, T)
	}
	return x
}

// --- IntonationModel (im.dnni: _imprd1) ---

type imKernel struct {
	Conv  *Modm0
	BiGRU *Modl6
	AccHd *Modm0 // 512 -> 128 -> 3 (no bias on last modl0)
	PitHd *Modm0 // 576 -> 128 -> 1 (tanh + sigmoid)
	DurHd *Modm0 // 576 -> 128 -> 1 (tanh + sigmoid)
}

// IntonationModel implements _imprd1 (accent, phone pitch, phone duration ensemble).
type IntonationModel struct {
	Mlien   *Mlien0
	SpkEmb  *Modl4
	DurNorm *Cmpu0
	Kernels []*imKernel
}

// ParseIntonationModel parses im.dnni (_imprd1) bytes (v1 or v2).
func ParseIntonationModel(data []byte) (*IntonationModel, error) {
	root, err := ParseDnniTreeKind(data, "im")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_imprd1" || len(root.Children) != 4 {
		return nil, fmt.Errorf("im: bad root %q (%d ch)", root.Tag, len(root.Children))
	}
	ml, err := ParseMlien0(root.Children[0])
	if err != nil {
		return nil, err
	}
	spk, err := ParseModl4(root.Children[1])
	if err != nil {
		return nil, err
	}
	dn, err := ParseCmpu0(root.Children[2])
	if err != nil {
		return nil, err
	}
	kch := root.Children[3].Children
	ks := make([]*imKernel, len(kch))
	for i, kn := range kch {
		if kn.Tag != "_imkrn0" || len(kn.Children) != 5 {
			return nil, fmt.Errorf("im: bad _imkrn0[%d]", i)
		}
		k := &imKernel{}
		if k.Conv, err = ParseModm0(kn.Children[0]); err != nil {
			return nil, err
		}
		if k.BiGRU, err = ParseModl6(kn.Children[1]); err != nil {
			return nil, err
		}
		if k.AccHd, err = ParseModm0(kn.Children[2]); err != nil {
			return nil, err
		}
		if k.PitHd, err = ParseModm0(kn.Children[3]); err != nil {
			return nil, err
		}
		if k.DurHd, err = ParseModm0(kn.Children[4]); err != nil {
			return nil, err
		}
		ks[i] = k
	}
	return &IntonationModel{Mlien: ml, SpkEmb: spk, DurNorm: dn, Kernels: ks}, nil
}

// Predict runs the 5-model _imprd1 ensemble over phones aligned to LM token indices.
// wordIdx[i] indexes into lmOut (stride lmDim). Returns predicted accent classes
// (0='_', 1='L', 2='H'), mean normalized phone pitch in [0,1], rounded integer
// frame durations (>=1), and unrounded frame durations.
// Predict runs im.dnni with a single utterance-wide style32 vector.
func (im *IntonationModel) Predict(
	phones []PhoneFeat,
	lmOut []float32,
	lmDim int,
	wordIdx []int,
	spkID int,
	style32 [32]float32,
) (predAcc []int, pitch []float32, durFrames []int, durRaw []float32) {
	return im.PredictPerPhone(phones, lmOut, lmDim, wordIdx, spkID, style32, nil)
}

// PredictPerPhone runs im.dnni with optional per-phone 32-dim style vectors
// (falling back to fallbackStyle when len(styles) != len(phones)).
func (im *IntonationModel) PredictPerPhone(
	phones []PhoneFeat,
	lmOut []float32,
	lmDim int,
	wordIdx []int,
	spkID int,
	fallbackStyle [32]float32,
	styles [][32]float32,
) (predAcc []int, pitch []float32, durFrames []int, durRaw []float32) {
	P := len(phones)
	if P == 0 {
		return nil, nil, nil, nil
	}
	m128 := im.Mlien.Forward(phones, false)
	mDim := im.Mlien.OutDim
	inDim := mDim + lmDim
	inp := make([]float32, P*inDim)
	for i := 0; i < P; i++ {
		w := wordIdx[i]
		row := inp[i*inDim : (i+1)*inDim]
		copy(row[:mDim], m128[i*mDim:(i+1)*mDim])
		copy(row[mDim:], lmOut[w*lmDim:(w+1)*lmDim])
	}
	spk32 := make([]float32, im.SpkEmb.Dim)
	im.SpkEmb.Lookup(spk32, spkID)

	accSum := make([]float32, P*3)
	pSum := make([]float32, P)
	dSum := make([]float32, P)
	for _, k := range im.Kernels {
		h := k.Conv.Forward(inp, P)
		bg := k.BiGRU.Forward(h, P)
		ac := k.AccHd.Forward(bg, P)
		for i := range accSum {
			accSum[i] += ac[i]
		}
		bDim := 2 * k.BiGRU.Fwd.HidDim
		hdInDim := bDim + len(spk32) + 32
		hdIn := make([]float32, P*hdInDim)
		for i := 0; i < P; i++ {
			row := hdIn[i*hdInDim : (i+1)*hdInDim]
			copy(row[:bDim], bg[i*bDim:(i+1)*bDim])
			copy(row[bDim:bDim+len(spk32)], spk32)
			if len(styles) == P {
				copy(row[bDim+len(spk32):], styles[i][:])
			} else {
				copy(row[bDim+len(spk32):], fallbackStyle[:])
			}
		}
		pp := k.PitHd.Forward(hdIn, P)
		dd := k.DurHd.Forward(hdIn, P)
		for i := 0; i < P; i++ {
			pSum[i] += pp[i]
			dSum[i] += dd[i]
		}
	}

	nf := float32(len(im.Kernels))
	predAcc = make([]int, P)
	pitch = make([]float32, P)
	durFrames = make([]int, P)
	durRaw = make([]float32, P)
	for i := 0; i < P; i++ {
		if phones[i].Aux22[18] >= 0.5 || !phones[i].HasPitch {
			predAcc[i] = 0
		} else {
			best := 0
			bv := accSum[i*3]
			if accSum[i*3+1] > bv {
				best = 1
				bv = accSum[i*3+1]
			}
			if accSum[i*3+2] > bv {
				best = 2
			}
			predAcc[i] = best
		}
		pitch[i] = pSum[i] / nf
		logD := im.DurNorm.DenormalizeVal(0, dSum[i]/nf)
		raw := float32(math.Exp(float64(logD))) - 0.1
		durRaw[i] = raw
		rf := int(math.Round(float64(raw)))
		if rf < 1 {
			rf = 1
		}
		durFrames[i] = rf
	}
	return predAcc, pitch, durFrames, durRaw
}

// --- Acc2IntModel (acc2int.dnni: _ac2in1) ---

// Acc2IntModel implements _ac2in1 for residual accent-to-intonation adjustment.
type Acc2IntModel struct {
	Mlien  *Mlien0
	SpkEmb *Modl4
	AccEmb *Modl4 // 32 x 3 (0=_, 1=L, 2=H)
	Conv   *Modm0
	BiGRU  *Modl6
	Head   *Modm0Any // float32 prim0 dense layers
}

// ParseAcc2IntModel parses acc2int.dnni (_ac2in1) bytes (v1 or v2).
func ParseAcc2IntModel(data []byte) (*Acc2IntModel, error) {
	root, err := ParseDnniTreeKind(data, "acc2int")
	if err != nil {
		return nil, err
	}
	if root.Tag != "_ac2in1" || len(root.Children) != 6 {
		return nil, fmt.Errorf("acc2int: bad root %q (%d ch)", root.Tag, len(root.Children))
	}
	a := &Acc2IntModel{}
	if a.Mlien, err = ParseMlien0(root.Children[0]); err != nil {
		return nil, err
	}
	if a.SpkEmb, err = ParseModl4(root.Children[1]); err != nil {
		return nil, err
	}
	if a.AccEmb, err = ParseModl4(root.Children[2]); err != nil {
		return nil, err
	}
	if a.Conv, err = ParseModm0(root.Children[3]); err != nil {
		return nil, err
	}
	if a.BiGRU, err = ParseModl6(root.Children[4]); err != nil {
		return nil, err
	}
	if a.Head, err = ParseModm0Any(root.Children[5]); err != nil {
		return nil, err
	}
	return a, nil
}

// Predict computes normalized phone pitch in [0,1] for the given accent codes
// (0='_', 1='L', 2='H'), matching engine 0xac4c20.
func (a *Acc2IntModel) Predict(phones []PhoneFeat, accents []int, spkID int, style32 [32]float32) []float32 {
	return a.PredictPerPhone(phones, accents, spkID, style32, nil)
}

// PredictPerPhone runs acc2int.dnni with optional per-phone style32 vectors.
func (a *Acc2IntModel) PredictPerPhone(phones []PhoneFeat, accents []int, spkID int, fallbackStyle [32]float32, styles [][32]float32) []float32 {
	P := len(phones)
	if P == 0 {
		return nil
	}
	m128 := a.Mlien.Forward(phones, true)
	cv := a.Conv.Forward(m128, P)
	cDim := len(cv) / P
	aDim := a.AccEmb.Dim
	bgInDim := cDim + aDim
	bgIn := make([]float32, P*bgInDim)
	for i := 0; i < P; i++ {
		row := bgIn[i*bgInDim : (i+1)*bgInDim]
		copy(row[:cDim], cv[i*cDim:(i+1)*cDim])
		if accents[i] == 1 || accents[i] == 2 {
			a.AccEmb.Lookup(row[cDim:], accents[i])
		}
	}
	bg := a.BiGRU.Forward(bgIn, P)
	bDim := len(bg) / P
	spk32 := make([]float32, a.SpkEmb.Dim)
	a.SpkEmb.Lookup(spk32, spkID)
	hdInDim := bDim + len(spk32) + 32
	hdIn := make([]float32, P*hdInDim)
	for i := 0; i < P; i++ {
		row := hdIn[i*hdInDim : (i+1)*hdInDim]
		copy(row[:bDim], bg[i*bDim:(i+1)*bDim])
		copy(row[bDim:bDim+len(spk32)], spk32)
		if len(styles) == P {
			copy(row[bDim+len(spk32):], styles[i][:])
		} else {
			copy(row[bDim+len(spk32):], fallbackStyle[:])
		}
	}
	return a.Head.Forward(hdIn, P)
}

func safeLogit(p float32) float32 {
	pf := float64(p)
	denom := 1.0 - pf
	if denom < 1e-100 {
		denom = 1e-100
	}
	q := pf / denom
	if q < 1e-100 {
		q = 1e-100
	}
	return float32(math.Log(q))
}

func safeSigmoid(x float32) float32 {
	return float32(1.0 / (1.0 + math.Exp(float64(-x))))
}

// ApplyPitchResidual computes sigmoid(logit(pTarget) + (logit(imPitch) - logit(pBase)) + styleOffset),
// matching engine 0xa5bdf0..0xa5bf36 and 0xa4cfd0..0xa4d025 verbatim.
func ApplyPitchResidual(imPitch, pBase, pTarget []float32, stylePitchLogitOffset float32) []float32 {
	out := make([]float32, len(imPitch))
	for i := range imPitch {
		var l float32
		if len(pBase) == len(imPitch) && len(pTarget) == len(imPitch) {
			l = safeLogit(pTarget[i]) + (safeLogit(imPitch[i]) - safeLogit(pBase[i]))
		} else {
			l = safeLogit(imPitch[i])
		}
		out[i] = safeSigmoid(l + stylePitchLogitOffset)
	}
	return out
}

// ApplyPitchResidualPerPhone is like ApplyPitchResidual with a per-phone style
// pitch logit offset (used for inline multi-emotion synthesis).
func ApplyPitchResidualPerPhone(imPitch, pBase, pTarget, logitOffsets []float32) []float32 {
	out := make([]float32, len(imPitch))
	for i := range imPitch {
		var l float32
		if len(pBase) == len(imPitch) && len(pTarget) == len(imPitch) {
			l = safeLogit(pTarget[i]) + (safeLogit(imPitch[i]) - safeLogit(pBase[i]))
		} else {
			l = safeLogit(imPitch[i])
		}
		var off float32
		if i < len(logitOffsets) {
			off = logitOffsets[i]
		}
		out[i] = safeSigmoid(l + off)
	}
	return out
}
