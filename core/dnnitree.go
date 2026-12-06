package syllafmt

// dnnitree.go — exact recursive binary tree parser and shared neural-network
// layer primitives for .dnni neural network models (v1 plaintext tags;
// extensible to v2 hashed tags).
//
// Format (v1):
//   file := u32(0x7fca00ff) u32(1) node
//   node := u32(0x7fca40ff|0x7fca41ff) char[8](zero-padded tag)
//           u32(nChildren) u32(payloadLen) byte[payloadLen] node[nChildren]

import (
	"encoding/binary"
	"fmt"
	"math"
	"runtime"
	"sync"
)

const (
	dnniHeaderMarker = 0x7fca00ff
	dnniRec40        = 0x7fca40ff
	dnniRec41        = 0x7fca41ff
)

// DnniNode is a single node in a parsed .dnni model tree.
type DnniNode struct {
	Kind     byte
	Tag      string
	TagHash  [12]byte // populated for v2 files
	Payload  []byte
	Children []*DnniNode
}

// ParseDnniTree parses a complete v1 .dnni stream into its recursive tree,
// validating that the stream is consumed byte-for-byte.
func ParseDnniTree(data []byte) (*DnniNode, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("dnnitree: input too short (%d)", len(data))
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	ver := binary.LittleEndian.Uint32(data[4:8])
	if magic != dnniHeaderMarker {
		return nil, fmt.Errorf("dnnitree: bad magic %#x", magic)
	}
	if ver != 1 {
		return nil, fmt.Errorf("dnnitree: unsupported version %d", ver)
	}
	pos := 8
	var readNode func() (*DnniNode, error)
	readNode = func() (*DnniNode, error) {
		if pos+20 > len(data) {
			return nil, fmt.Errorf("dnnitree: truncated node header at %#x", pos)
		}
		mk := binary.LittleEndian.Uint32(data[pos : pos+4])
		if mk != dnniRec40 && mk != dnniRec41 {
			return nil, fmt.Errorf("dnnitree: bad marker %#x at %#x", mk, pos)
		}
		kind := byte((mk >> 8) & 0xff)
		pos += 4
		rawTag := data[pos : pos+8]
		pos += 8
		tagLen := 8
		for i, b := range rawTag {
			if b == 0 {
				tagLen = i
				break
			}
		}
		tag := string(rawTag[:tagLen])
		nChild := int(binary.LittleEndian.Uint32(data[pos : pos+4]))
		dataLen := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if nChild < 0 || dataLen < 0 || pos+dataLen > len(data) {
			return nil, fmt.Errorf("dnnitree: invalid payload len %d or children %d for %q at %#x", dataLen, nChild, tag, pos)
		}
		pay := data[pos : pos+dataLen]
		pos += dataLen
		ch := make([]*DnniNode, nChild)
		for i := 0; i < nChild; i++ {
			c, err := readNode()
			if err != nil {
				return nil, err
			}
			ch[i] = c
		}
		return &DnniNode{Kind: kind, Tag: tag, Payload: pay, Children: ch}, nil
	}
	root, err := readNode()
	if err != nil {
		return nil, err
	}
	if pos != len(data) {
		return nil, fmt.Errorf("dnnitree: trailing bytes (%d of %d consumed)", pos, len(data))
	}
	return root, nil
}

// Prim0Mat decodes a plain float32 matrix stored in a prim0 or prim2 node:
// u32 rows, u32 cols, rows*cols float32 values.
type Prim0Mat struct {
	Rows int
	Cols int
	Data []float32
}

func ParsePrim0(n *DnniNode) (*Prim0Mat, error) {
	if n.Tag != "prim0" && n.Tag != "prim2" {
		return nil, fmt.Errorf("expected prim0/prim2, got %q", n.Tag)
	}
	if len(n.Payload) < 8 {
		return nil, fmt.Errorf("%s payload too short (%d)", n.Tag, len(n.Payload))
	}
	rows := int(binary.LittleEndian.Uint32(n.Payload[0:4]))
	cols := int(binary.LittleEndian.Uint32(n.Payload[4:8]))
	need := 8 + rows*cols*4
	if len(n.Payload) != need {
		return nil, fmt.Errorf("%s size mismatch: got %d, want %d (%dx%d)", n.Tag, len(n.Payload), need, rows, cols)
	}
	out := make([]float32, rows*cols)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(n.Payload[8+i*4:]))
	}
	return &Prim0Mat{Rows: rows, Cols: cols, Data: out}, nil
}

// ParsePrim1 decodes a plain float32 vector stored in a prim1 node:
// u32 count, count float32 values.
func ParsePrim1(n *DnniNode) ([]float32, error) {
	if n.Tag != "prim1" {
		return nil, fmt.Errorf("expected prim1, got %q", n.Tag)
	}
	if len(n.Payload) < 4 {
		return nil, fmt.Errorf("prim1 payload too short (%d)", len(n.Payload))
	}
	cnt := int(binary.LittleEndian.Uint32(n.Payload[0:4]))
	need := 4 + cnt*4
	if len(n.Payload) != need {
		return nil, fmt.Errorf("prim1 size mismatch: got %d, want %d (n=%d)", len(n.Payload), need, cnt)
	}
	out := make([]float32, cnt)
	for i := range out {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(n.Payload[4+i*4:]))
	}
	return out, nil
}

// QMat is a weight matrix parsed from either a quantized prim4 node (Fmt 8 or 16,
// In-major body[inIdx*Out + outIdx]) or a plain float32 prim0 node (Fmt 32,
// Out-major F32[outIdx*In + inIdx], used in v2 float voicebanks such as Kasane Teto).
type QMat struct {
	Fmt      uint32    // 8, 16, or 32 (float32 prim0)
	Shift    uint32    // k = 1 << Shift
	Out      int       // output channels
	In       int       // input channels
	RowScale []float32 // len Out (Fmt 8/16)
	I16      []int16   // len In*Out when Fmt==16
	I8       []int8    // len In*Out when Fmt==8
	F32      []float32 // len Out*In when Fmt==32
}

// ParseQMat parses either a quantized prim4 node or a plain float32 prim0/prim2 node.
func ParseQMat(n *DnniNode) (*QMat, error) {
	if n.Tag == "prim0" || n.Tag == "prim2" {
		m, err := ParsePrim0(n)
		if err != nil {
			return nil, err
		}
		return &QMat{Fmt: 32, Out: m.Rows, In: m.Cols, F32: m.Data}, nil
	}
	return ParsePrim4(n)
}

func ParsePrim4(n *DnniNode) (*QMat, error) {
	if n.Tag != "prim4" {
		return nil, fmt.Errorf("expected prim4, got %q", n.Tag)
	}
	p := n.Payload
	if len(p) < 24 {
		return nil, fmt.Errorf("prim4 too short (%d)", len(p))
	}
	fmtBits := binary.LittleEndian.Uint32(p[0:4])
	shift := binary.LittleEndian.Uint32(p[4:8])
	out := int(binary.LittleEndian.Uint32(p[12:16]))
	off := 16 + out*4
	if off+8 > len(p) {
		return nil, fmt.Errorf("prim4 truncated scales (out=%d, len=%d)", out, len(p))
	}
	scales := make([]float32, out)
	for i := 0; i < out; i++ {
		scales[i] = math.Float32frombits(binary.LittleEndian.Uint32(p[16+i*4:]))
	}
	out2 := int(binary.LittleEndian.Uint32(p[off : off+4]))
	inp := int(binary.LittleEndian.Uint32(p[off+4 : off+8]))
	off += 8
	if out2 != out {
		return nil, fmt.Errorf("prim4 out mismatch: %d vs %d", out, out2)
	}
	q := &QMat{Fmt: fmtBits, Shift: shift, Out: out, In: inp, RowScale: scales}
	switch fmtBits {
	case 16:
		if off+inp*out*2 != len(p) {
			return nil, fmt.Errorf("prim4 i16 size mismatch: got %d want %d", len(p), off+inp*out*2)
		}
		q.I16 = make([]int16, inp*out)
		for i := range q.I16 {
			q.I16[i] = int16(binary.LittleEndian.Uint16(p[off+i*2:]))
		}
	case 8:
		if off+inp*out != len(p) {
			return nil, fmt.Errorf("prim4 i8 size mismatch: got %d want %d", len(p), off+inp*out)
		}
		q.I8 = make([]int8, inp*out)
		for i := range q.I8 {
			q.I8[i] = int8(p[off+i])
		}
	default:
		return nil, fmt.Errorf("prim4 unsupported fmt %d", fmtBits)
	}
	return q, nil
}

// AddMatMul accumulates x[0:T, 0:In] @ W into dst[0:T, 0:Out] using the
// engine's exact vpmulhrsw int16 quantization arithmetic (for Fmt==16) or
// dequantized float32 (for Fmt==8; updated once verified against lm/acc2int).
func (q *QMat) AddMatMul(dst, x []float32, T int) {
	if T <= 0 {
		return
	}
	work := func(t0, t1 int) {
		out := q.Out
		inp := q.In
		switch q.Fmt {
		case 32:
			addMatMulF32(dst, x, q.F32, t0, t1, out, inp)
		case 16:
			addMatMulI16(dst, x, q.I16, q.RowScale, q.Shift, t0, t1, out, inp)
		default:
			addMatMulI8(dst, x, q.I8, q.RowScale, t0, t1, out, inp)
		}
	}

	nWorkers := runtime.GOMAXPROCS(0)
	if nWorkers <= 1 || T*q.In*q.Out < 1<<18 || T < 8 {
		work(0, T)
		return
	}
	if nWorkers > T {
		nWorkers = T
	}
	var wg sync.WaitGroup
	wg.Add(nWorkers)
	for w := 0; w < nWorkers; w++ {
		t0 := w * T / nWorkers
		t1 := (w + 1) * T / nWorkers
		go func(a, b int) {
			defer wg.Done()
			work(a, b)
		}(t0, t1)
	}
	wg.Wait()
}

// Modl0 is a quantized linear layer (y = x @ W + b).
type Modl0 struct {
	W *QMat
	B []float32
}

func ParseModl0(n *DnniNode) (*Modl0, error) {
	if n.Tag != "modl0" || (len(n.Children) != 1 && len(n.Children) != 2) {
		return nil, fmt.Errorf("modl0: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	w, err := ParseQMat(n.Children[0])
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
	return &Modl0{W: w, B: b}, nil
}

func (m *Modl0) Forward(x []float32, T int) []float32 {
	out := m.W.Out
	y := make([]float32, T*out)
	if len(m.B) == out {
		for t := 0; t < T; t++ {
			copy(y[t*out:(t+1)*out], m.B)
		}
	}
	m.W.AddMatMul(y, x, T)
	return y
}

// Modl1 is a 1D convolution storing one QMat per kernel tap plus bias.
type Modl1 struct {
	Kernel   int
	Stride   int
	Pad      int
	Dilation int
	Groups   int
	Taps     []*QMat
	Bias     []float32
}

func ParseModl1(n *DnniNode) (*Modl1, error) {
	if n.Tag != "modl1" || len(n.Payload) < 20 {
		return nil, fmt.Errorf("modl1: bad node %q (pay=%d)", n.Tag, len(n.Payload))
	}
	k := int(binary.LittleEndian.Uint32(n.Payload[0:4]))
	s := int(binary.LittleEndian.Uint32(n.Payload[4:8]))
	p := int(binary.LittleEndian.Uint32(n.Payload[8:12]))
	d := int(binary.LittleEndian.Uint32(n.Payload[12:16]))
	g := int(binary.LittleEndian.Uint32(n.Payload[16:20]))
	if len(n.Children) != k+1 {
		return nil, fmt.Errorf("modl1: expected %d children, got %d", k+1, len(n.Children))
	}
	if s != 1 || g != 1 {
		return nil, fmt.Errorf("modl1: unsupported stride=%d groups=%d", s, g)
	}
	taps := make([]*QMat, k)
	for i := 0; i < k; i++ {
		w, err := ParseQMat(n.Children[i])
		if err != nil {
			return nil, err
		}
		taps[i] = w
	}
	b, err := ParsePrim1(n.Children[k])
	if err != nil {
		return nil, err
	}
	return &Modl1{Kernel: k, Stride: s, Pad: p, Dilation: d, Groups: g, Taps: taps, Bias: b}, nil
}

func (m *Modl1) InDim() int  { return m.Taps[0].In }
func (m *Modl1) OutDim() int { return len(m.Bias) }

func (m *Modl1) Forward(x []float32, T int) []float32 {
	out := len(m.Bias)
	y := make([]float32, T*out)
	for t := 0; t < T; t++ {
		copy(y[t*out:(t+1)*out], m.Bias)
	}
	m.AddForward(y, x, T)
	return y
}

// ForwardValid runs unpadded (pad==0) valid 1D convolution returning length
// outLen = T - (Kernel-1)*Dilation (matches PyTorch padding=0 in _lmce0).
func (m *Modl1) ForwardValid(x []float32, T int) ([]float32, int) {
	outLen := T - (m.Kernel-1)*m.Dilation
	if outLen <= 0 {
		return nil, 0
	}
	inp := m.Taps[0].In
	out := len(m.Bias)
	y := make([]float32, outLen*out)
	for t := 0; t < outLen; t++ {
		copy(y[t*out:(t+1)*out], m.Bias)
	}
	for tap := 0; tap < m.Kernel; tap++ {
		off := tap * m.Dilation
		m.Taps[tap].AddMatMul(y, x[off*inp:(off+outLen)*inp], outLen)
	}
	return y, outLen
}

// AddForward adds the conv1d output (WITHOUT bias) to y.
func (m *Modl1) AddForward(y, x []float32, T int) {
	inp := m.Taps[0].In
	out := len(m.Bias)
	for tap := 0; tap < m.Kernel; tap++ {
		off := tap*m.Dilation - m.Pad
		w := m.Taps[tap]
		if off == 0 {
			w.AddMatMul(y, x, T)
		} else if off < 0 {
			d := -off
			if d < T {
				w.AddMatMul(y[d*out:], x[:(T-d)*inp], T-d)
			}
		} else {
			d := off
			if d < T {
				w.AddMatMul(y[:(T-d)*out], x[d*inp:], T-d)
			}
		}
	}
}

// SeqLayer is one element of a modm0 sequential container.
type SeqLayer struct {
	Kind  string
	L0    *Modl0
	L1    *Modl1
	Alpha float32
}

// Modm0 is a sequential stack of modl0/modl1/moda* layers.
type Modm0 struct {
	Layers []SeqLayer
}

func ParseModm0(n *DnniNode) (*Modm0, error) {
	if n.Tag != "modm0" {
		return nil, fmt.Errorf("expected modm0, got %q", n.Tag)
	}
	out := &Modm0{Layers: make([]SeqLayer, 0, len(n.Children))}
	for _, c := range n.Children {
		switch c.Tag {
		case "modl0":
			l, err := ParseModl0(c)
			if err != nil {
				return nil, err
			}
			out.Layers = append(out.Layers, SeqLayer{Kind: "modl0", L0: l})
		case "modl1":
			l, err := ParseModl1(c)
			if err != nil {
				return nil, err
			}
			out.Layers = append(out.Layers, SeqLayer{Kind: "modl1", L1: l})
		case "moda0", "moda1", "moda2", "moda5", "moda7":
			out.Layers = append(out.Layers, SeqLayer{Kind: c.Tag})
		case "moda3", "moda4":
			if len(c.Payload) < 4 {
				return nil, fmt.Errorf("%s missing alpha", c.Tag)
			}
			a := math.Float32frombits(binary.LittleEndian.Uint32(c.Payload[0:4]))
			out.Layers = append(out.Layers, SeqLayer{Kind: c.Tag, Alpha: a})
		default:
			return nil, fmt.Errorf("modm0: unsupported child %q", c.Tag)
		}
	}
	return out, nil
}

func applyActInPlace(x []float32, kind string, alpha float32) {
	switch kind {
	case "moda0": // ReLU
		for i, v := range x {
			if v < 0 {
				x[i] = 0
			}
		}
	case "moda1": // Tanh
		for i, v := range x {
			x[i] = float32(math.Tanh(float64(v)))
		}
	case "moda2": // Sigmoid
		for i, v := range x {
			x[i] = float32(1.0 / (1.0 + math.Exp(float64(-v))))
		}
	case "moda3": // LeakyReLU
		for i, v := range x {
			if v < 0 {
				x[i] = v * alpha
			}
		}
	case "moda4": // ELU
		for i, v := range x {
			if v < 0 {
				x[i] = alpha * float32(math.Exp(float64(v))-1.0)
			}
		}
	case "moda5": // Identity
	case "moda7": // SiLU
		for i, v := range x {
			x[i] = v / float32(1.0+math.Exp(float64(-v)))
		}
	}
}

func (m *Modm0) Forward(x []float32, T int) []float32 {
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

// Cmpu0 is the min-max linear feature normalizer/denormalizer.
type Cmpu0 struct {
	Min   []float32 // nil when cmpno
	Max   []float32 // nil when cmpno
	OutLo float32
	OutHi float32
}

func ParseCmpu0(n *DnniNode) (*Cmpu0, error) {
	if n.Tag != "cmpu0" || len(n.Children) != 3 {
		return nil, fmt.Errorf("cmpu0: bad node %q (%d ch)", n.Tag, len(n.Children))
	}
	c := &Cmpu0{}
	if n.Children[0].Tag == "prim1" {
		v, err := ParsePrim1(n.Children[0])
		if err != nil {
			return nil, err
		}
		c.Min = v
	}
	if n.Children[1].Tag == "prim1" {
		v, err := ParsePrim1(n.Children[1])
		if err != nil {
			return nil, err
		}
		c.Max = v
	}
	rng, err := ParsePrim1(n.Children[2])
	if err != nil || len(rng) != 2 {
		return nil, fmt.Errorf("cmpu0: bad range child (%v, len=%d)", err, len(rng))
	}
	c.OutLo, c.OutHi = rng[0], rng[1]
	return c, nil
}

// Normalize matches engine 0xb0d530 verbatim (note clip clamps t to [-1, 1]).
func (c *Cmpu0) NormalizeVal(i int, x float32, clip bool) float32 {
	t := (x - c.Min[i]) / (c.Max[i] - c.Min[i] + 1e-5)
	if clip {
		if t > 1.0 {
			t = 1.0
		} else if t < -1.0 {
			t = -1.0
		}
	}
	return c.OutLo + (c.OutHi-c.OutLo)*t
}

// DenormalizeVal matches engine 0xb0d5d0 verbatim.
func (c *Cmpu0) DenormalizeVal(i int, y float32) float32 {
	return c.Min[i] + (c.Max[i]-c.Min[i])*(y-c.OutLo)/(c.OutHi-c.OutLo)
}

// Gnc1v0 is a gated dilated 1D conv unit: tanh(a) * sigmoid(b).
type Gnc1v0 struct {
	InDim   int
	HidDim  int
	CondDim int
	ConvX   *Modl1
	ConvC   *Modl1 // nil when unconditioned
}

func ParseGnc1v0(n *DnniNode) (*Gnc1v0, error) {
	if n.Tag != "_gnc1v0" || len(n.Payload) < 12 || len(n.Children) < 1 {
		return nil, fmt.Errorf("_gnc1v0: bad node")
	}
	g := &Gnc1v0{
		InDim:   int(binary.LittleEndian.Uint32(n.Payload[0:4])),
		HidDim:  int(binary.LittleEndian.Uint32(n.Payload[4:8])),
		CondDim: int(binary.LittleEndian.Uint32(n.Payload[8:12])),
	}
	var err error
	g.ConvX, err = ParseModl1(n.Children[0])
	if err != nil {
		return nil, err
	}
	if len(n.Children) >= 2 && n.Children[1].Tag == "modl1" {
		g.ConvC, err = ParseModl1(n.Children[1])
		if err != nil {
			return nil, err
		}
	}
	return g, nil
}

func (g *Gnc1v0) Forward(x, cond []float32, T int) []float32 {
	h := g.HidDim
	z := make([]float32, T*2*h)
	out := make([]float32, T*h)
	g.forwardInto(out, z, x, cond, T)
	return out
}

// forwardInto computes gated tanh(a)*sigmoid(b) reusing caller-owned z (len >= T*2*h)
// and dst (len >= T*h) buffers to avoid per-layer WaveNet allocations.
func (g *Gnc1v0) forwardInto(dst, z, x, cond []float32, T int) {
	h := g.HidDim
	dim2 := 2 * h
	bx := g.ConvX.Bias
	if g.ConvC != nil && cond != nil {
		bc := g.ConvC.Bias
		// Pre-combine ConvX.Bias + ConvC.Bias into z[0:dim2], then tile across T.
		for j := 0; j < dim2; j++ {
			z[j] = bx[j] + bc[j]
		}
		for t := 1; t < T; t++ {
			copy(z[t*dim2:(t+1)*dim2], z[:dim2])
		}
		g.ConvX.AddForward(z, x, T)
		g.ConvC.AddForward(z, cond, T)
	} else {
		for t := 0; t < T; t++ {
			copy(z[t*dim2:(t+1)*dim2], bx)
		}
		g.ConvX.AddForward(z, x, T)
	}

	actRange := func(t0, t1 int) {
		for t := t0; t < t1; t++ {
			zr := z[t*dim2 : (t+1)*dim2]
			or := dst[t*h : (t+1)*h]
			for j := 0; j < h; j++ {
				th := float32(math.Tanh(float64(zr[j])))
				sg := float32(1.0 / (1.0 + math.Exp(float64(-zr[h+j]))))
				or[j] = th * sg
			}
		}
	}
	nWorkers := runtime.GOMAXPROCS(0)
	if nWorkers <= 1 || T*h < 16384 || T < 8 {
		actRange(0, T)
		return
	}
	if nWorkers > T {
		nWorkers = T
	}
	var wg sync.WaitGroup
	wg.Add(nWorkers)
	for w := 0; w < nWorkers; w++ {
		t0 := w * T / nWorkers
		t1 := (w + 1) * T / nWorkers
		go func(a, b int) {
			defer wg.Done()
			actRange(a, b)
		}(t0, t1)
	}
	wg.Wait()
}

// Ncwnv0 is the Non-Causal WaveNet stack shared by vocoder.dnni and am.dnni.
type Ncwnv0 struct {
	InDim    int
	HidDim   int
	CondDim  int
	Blocks   []*Gnc1v0
	SkipProj []*Modl1 // child 1: Hid -> Hid
	InProj   []*Modl1 // child 2: In_l -> Hid
	CondSkip *Modl1   // child 3: Cond -> Hid (nil if CondDim == 0 / cmpno)
}

func ParseNcwnv0(n *DnniNode) (*Ncwnv0, error) {
	if n.Tag != "_ncwnv0" || len(n.Payload) < 12 || len(n.Children) < 3 {
		return nil, fmt.Errorf("_ncwnv0: bad node")
	}
	w := &Ncwnv0{
		InDim:   int(binary.LittleEndian.Uint32(n.Payload[0:4])),
		HidDim:  int(binary.LittleEndian.Uint32(n.Payload[4:8])),
		CondDim: int(binary.LittleEndian.Uint32(n.Payload[8:12])),
	}
	gchs := n.Children[0].Children
	schs := n.Children[1].Children
	ichs := n.Children[2].Children
	if len(gchs) != len(schs) || len(gchs) != len(ichs) {
		return nil, fmt.Errorf("_ncwnv0: mismatched layer counts %d/%d/%d", len(gchs), len(schs), len(ichs))
	}
	w.Blocks = make([]*Gnc1v0, len(gchs))
	w.SkipProj = make([]*Modl1, len(gchs))
	w.InProj = make([]*Modl1, len(gchs))
	var err error
	for i := range gchs {
		if w.Blocks[i], err = ParseGnc1v0(gchs[i]); err != nil {
			return nil, err
		}
		if w.SkipProj[i], err = ParseModl1(schs[i]); err != nil {
			return nil, err
		}
		if w.InProj[i], err = ParseModl1(ichs[i]); err != nil {
			return nil, err
		}
	}
	if len(n.Children) >= 4 && n.Children[3].Tag == "modl1" {
		if w.CondSkip, err = ParseModl1(n.Children[3]); err != nil {
			return nil, err
		}
	}
	return w, nil
}

func (w *Ncwnv0) Forward(x, cond []float32, T int) []float32 {
	hid := w.HidDim
	var skip []float32
	if w.CondSkip != nil && cond != nil {
		skip = w.CondSkip.Forward(cond, T)
	} else {
		skip = make([]float32, T*hid)
	}
	if len(w.Blocks) == 0 || T <= 0 {
		return skip
	}
	// Preallocate reusable scratch buffers across all WaveNet layers so long
	// vocoder sequences allocate O(1) times instead of O(layers).
	zBuf := make([]float32, T*2*hid)
	gBuf := make([]float32, T*hid)
	var hA, hB []float32
	if len(w.Blocks) > 1 {
		hA = make([]float32, T*hid)
	}
	if len(w.Blocks) > 2 {
		hB = make([]float32, T*hid)
	}
	curH := x
	for i := range w.Blocks {
		w.Blocks[i].forwardInto(gBuf, zBuf, curH, cond, T)
		// Accumulate SkipProj[i](gBuf) directly into skip without allocating.
		sp := w.SkipProj[i]
		sb := sp.Bias
		for t := 0; t < T; t++ {
			sr := skip[t*hid : (t+1)*hid]
			for j := 0; j < hid; j++ {
				sr[j] += sb[j]
			}
		}
		sp.AddForward(skip, gBuf, T)
		if i+1 < len(w.Blocks) {
			nextH := hA
			if i%2 == 1 {
				nextH = hB
			}
			ip := w.InProj[i]
			ib := ip.Bias
			for t := 0; t < T; t++ {
				copy(nextH[t*hid:(t+1)*hid], ib)
			}
			ip.AddForward(nextH, curH, T)
			for k := 0; k < T*hid; k++ {
				nextH[k] += gBuf[k]
			}
			curH = nextH
		}
	}
	return skip
}
