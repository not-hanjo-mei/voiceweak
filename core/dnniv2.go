package syllafmt

// dnniv2.go — structural schema reader for v2 .dnni model files (e.g.
// 20240712.dds.float voicebanks such as Kasane Teto). Every v2 node stores a
// plaintext 4-byte marker (0x7fca40ff|0x7fca41ff), a 12-byte hashed header, a
// plaintext 4-byte payload length, and a plaintext payload whose exact binary
// layout matches v1 (with float32 prim0 weights where v1 used quantized prim4).

import (
	"encoding/binary"
	"fmt"
)

type flatRec struct {
	kind byte
	hdr  [12]byte
	pay  []byte
}

func readFlatV2(data []byte) ([]flatRec, error) {
	pos := 8
	var out []flatRec
	for pos < len(data) {
		if pos+20 > len(data) {
			return nil, fmt.Errorf("dnniv2: truncated node header at %#x", pos)
		}
		mk := binary.LittleEndian.Uint32(data[pos : pos+4])
		if mk != dnniRec40 && mk != dnniRec41 {
			return nil, fmt.Errorf("dnniv2: bad marker %#x at %#x", mk, pos)
		}
		var hdr [12]byte
		copy(hdr[:], data[pos+4:pos+16])
		dl := int(binary.LittleEndian.Uint32(data[pos+16 : pos+20]))
		pos += 20
		if dl < 0 || pos+dl > len(data) {
			return nil, fmt.Errorf("dnniv2: invalid payload len %d at %#x", dl, pos)
		}
		out = append(out, flatRec{kind: byte((mk >> 8) & 0xff), hdr: hdr, pay: data[pos : pos+dl]})
		pos += dl
	}
	if pos != len(data) {
		return nil, fmt.Errorf("dnniv2: trailing bytes (%d != %d)", pos, len(data))
	}
	return out, nil
}

// ParseDnniTreeKind parses either a v1 (plaintext tag) or v2 (hashed header)
// .dnni stream into its typed *DnniNode tree. For v2 streams, kind identifies
// the expected top-level component: "stylebook", "pe", "lm", "im", "acc2int",
// or "am". Every v2 parse verifies exact consumption of all flat nodes.
func ParseDnniTreeKind(data []byte, kind string) (*DnniNode, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("dnnitree: input too short (%d)", len(data))
	}
	magic := binary.LittleEndian.Uint32(data[0:4])
	ver := binary.LittleEndian.Uint32(data[4:8])
	if magic != dnniHeaderMarker {
		return nil, fmt.Errorf("dnnitree: bad magic %#x", magic)
	}
	if ver == 1 {
		return ParseDnniTree(data)
	}
	if ver != 2 {
		return nil, fmt.Errorf("dnnitree: unsupported version %d", ver)
	}
	recs, err := readFlatV2(data)
	if err != nil {
		return nil, err
	}
	c := &v2Cursor{recs: recs}
	var root *DnniNode
	switch kind {
	case "stylebook":
		root, err = c.stylebook()
	case "pe":
		root, err = c.pe()
	case "lm":
		root, err = c.lm()
	case "acc2int":
		root, err = c.acc2int()
	case "im":
		root, err = c.im()
	case "am":
		root, err = c.am()
	default:
		return nil, fmt.Errorf("dnniv2: unsupported model kind %q", kind)
	}
	if err != nil {
		return nil, err
	}
	if c.pos != len(c.recs) {
		return nil, fmt.Errorf("dnniv2 %s: consumed %d of %d nodes", kind, c.pos, len(c.recs))
	}
	return root, nil
}

type v2Cursor struct {
	recs []flatRec
	pos  int
}

func (c *v2Cursor) take(tag string) (*DnniNode, error) {
	if c.pos >= len(c.recs) {
		return nil, fmt.Errorf("dnniv2: unexpected EOF expecting %q at %d", tag, c.pos)
	}
	r := c.recs[c.pos]
	c.pos++
	return &DnniNode{Kind: r.kind, Tag: tag, TagHash: r.hdr, Payload: r.pay}, nil
}

func (c *v2Cursor) takeWeight() (*DnniNode, error) {
	if c.pos >= len(c.recs) {
		return nil, fmt.Errorf("dnniv2: unexpected EOF expecting weight at %d", c.pos)
	}
	r := c.recs[c.pos]
	c.pos++
	tag := "prim4"
	if len(r.pay) >= 8 {
		rows := uint64(binary.LittleEndian.Uint32(r.pay[0:4]))
		cols := uint64(binary.LittleEndian.Uint32(r.pay[4:8]))
		if 8+rows*cols*4 == uint64(len(r.pay)) {
			tag = "prim0"
		}
	}
	return &DnniNode{Kind: r.kind, Tag: tag, TagHash: r.hdr, Payload: r.pay}, nil
}

func (c *v2Cursor) modl4() (*DnniNode, error) {
	n, err := c.take("modl4")
	if err != nil {
		return nil, err
	}
	w, err := c.take("prim0")
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{w}
	return n, nil
}

func (c *v2Cursor) modl0(hasBias bool) (*DnniNode, error) {
	n, err := c.take("modl0")
	if err != nil {
		return nil, err
	}
	w, err := c.takeWeight()
	if err != nil {
		return nil, err
	}
	if hasBias {
		b, err := c.take("prim1")
		if err != nil {
			return nil, err
		}
		n.Children = []*DnniNode{w, b}
	} else {
		n.Children = []*DnniNode{w}
	}
	return n, nil
}

func (c *v2Cursor) modl1() (*DnniNode, error) {
	n, err := c.take("modl1")
	if err != nil {
		return nil, err
	}
	if len(n.Payload) < 20 {
		return nil, fmt.Errorf("dnniv2: modl1 payload too short (%d)", len(n.Payload))
	}
	k := int(binary.LittleEndian.Uint32(n.Payload[0:4]))
	n.Children = make([]*DnniNode, k+1)
	for i := 0; i < k; i++ {
		w, err := c.takeWeight()
		if err != nil {
			return nil, err
		}
		n.Children[i] = w
	}
	b, err := c.take("prim1")
	if err != nil {
		return nil, err
	}
	n.Children[k] = b
	return n, nil
}

func (c *v2Cursor) modl3() (*DnniNode, error) {
	n, err := c.take("modl3")
	if err != nil {
		return nil, err
	}
	n.Children = make([]*DnniNode, 12)
	for i := 0; i < 6; i++ {
		if n.Children[2*i], err = c.take("prim0"); err != nil {
			return nil, err
		}
		if n.Children[2*i+1], err = c.take("prim1"); err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (c *v2Cursor) modl6() (*DnniNode, error) {
	n, err := c.take("modl6")
	if err != nil {
		return nil, err
	}
	fw, err := c.modl3()
	if err != nil {
		return nil, err
	}
	bw, err := c.modl3()
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{fw, bw}
	return n, nil
}

func (c *v2Cursor) modl8() (*DnniNode, error) {
	n, err := c.take("modl8")
	if err != nil {
		return nil, err
	}
	g, err := c.take("prim1")
	if err != nil {
		return nil, err
	}
	b, err := c.take("prim1")
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{g, b}
	return n, nil
}

func (c *v2Cursor) modm0(spec ...string) (*DnniNode, error) {
	n, err := c.take("modm0")
	if err != nil {
		return nil, err
	}
	n.Children = make([]*DnniNode, len(spec))
	for i, s := range spec {
		switch s {
		case "modl0":
			n.Children[i], err = c.modl0(true)
		case "modl0_nb":
			n.Children[i], err = c.modl0(false)
		case "modl1":
			n.Children[i], err = c.modl1()
		default:
			n.Children[i], err = c.take(s)
		}
		if err != nil {
			return nil, err
		}
	}
	return n, nil
}

func (c *v2Cursor) mlien0() (*DnniNode, error) {
	n, err := c.take("_mlien0")
	if err != nil {
		return nil, err
	}
	pe, err := c.modl4()
	if err != nil {
		return nil, err
	}
	le, err := c.modl4()
	if err != nil {
		return nil, err
	}
	pr, err := c.modl0(true)
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{pe, le, pr}
	return n, nil
}

func (c *v2Cursor) cmpu0(emptyMinMax bool) (*DnniNode, error) {
	n, err := c.take("cmpu0")
	if err != nil {
		return nil, err
	}
	t := "prim1"
	if emptyMinMax {
		t = "cmpno"
	}
	c0, err := c.take(t)
	if err != nil {
		return nil, err
	}
	c1, err := c.take(t)
	if err != nil {
		return nil, err
	}
	c2, err := c.take("prim1")
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{c0, c1, c2}
	return n, nil
}

func (c *v2Cursor) taffv0() (*DnniNode, error) {
	n, err := c.take("_taffv0")
	if err != nil {
		return nil, err
	}
	u, err := c.cmpu0(true)
	if err != nil {
		return nil, err
	}
	t1, err := c.take("_taltv0")
	if err != nil {
		return nil, err
	}
	t2, err := c.take("_taltv0")
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{u, t1, t2}
	return n, nil
}

func (c *v2Cursor) teefv0() (*DnniNode, error) {
	n, err := c.take("_teefv0")
	if err != nil {
		return nil, err
	}
	tf, err := c.taffv0()
	if err != nil {
		return nil, err
	}
	dct, err := c.take("_dctov0")
	if err != nil {
		return nil, err
	}
	d0, err := c.take("prim2")
	if err != nil {
		return nil, err
	}
	d1, err := c.take("prim2")
	if err != nil {
		return nil, err
	}
	dct.Children = []*DnniNode{d0, d1}
	u1, err := c.cmpu0(false)
	if err != nil {
		return nil, err
	}
	u2, err := c.cmpu0(false)
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{tf, dct, u1, u2}
	return n, nil
}

func (c *v2Cursor) ncwnv0(nBlocks int, conditioned bool) (*DnniNode, error) {
	n, err := c.take("_ncwnv0")
	if err != nil {
		return nil, err
	}
	gGrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	gGrp.Children = make([]*DnniNode, nBlocks)
	for i := 0; i < nBlocks; i++ {
		g, err := c.take("_gnc1v0")
		if err != nil {
			return nil, err
		}
		cx, err := c.modl1()
		if err != nil {
			return nil, err
		}
		if conditioned {
			cc, err := c.modl1()
			if err != nil {
				return nil, err
			}
			g.Children = []*DnniNode{cx, cc}
		} else {
			g.Children = []*DnniNode{cx}
		}
		gGrp.Children[i] = g
	}
	sGrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	sGrp.Children = make([]*DnniNode, nBlocks)
	for i := 0; i < nBlocks; i++ {
		if sGrp.Children[i], err = c.modl1(); err != nil {
			return nil, err
		}
	}
	iGrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	iGrp.Children = make([]*DnniNode, nBlocks)
	for i := 0; i < nBlocks; i++ {
		if iGrp.Children[i], err = c.modl1(); err != nil {
			return nil, err
		}
	}
	if conditioned {
		cs, err := c.modl1()
		if err != nil {
			return nil, err
		}
		n.Children = []*DnniNode{gGrp, sGrp, iGrp, cs}
	} else {
		n.Children = []*DnniNode{gGrp, sGrp, iGrp}
	}
	return n, nil
}

func (c *v2Cursor) didsv0(nBlocks int) (*DnniNode, error) {
	n, err := c.take("_didsv0")
	if err != nil {
		return nil, err
	}
	co, err := c.modl0(true)
	if err != nil {
		return nil, err
	}
	wn, err := c.ncwnv0(nBlocks, true)
	if err != nil {
		return nil, err
	}
	hd, err := c.modm0("moda7", "modl0")
	if err != nil {
		return nil, err
	}
	n.Children = []*DnniNode{co, wn, hd}
	return n, nil
}

func (c *v2Cursor) stylebook() (*DnniNode, error) {
	root, err := c.take("_stbkv1")
	if err != nil {
		return nil, err
	}
	if len(root.Payload) < 4 {
		return nil, fmt.Errorf("dnniv2 stylebook: short payload")
	}
	cnt := int(binary.LittleEndian.Uint32(root.Payload[0:4]))
	grp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	rem := len(c.recs) - c.pos
	if rem == cnt+1 {
		no, err := c.take("cmpno")
		if err != nil {
			return nil, err
		}
		grp.Children = append(grp.Children, no)
	}
	for i := 0; i < cnt; i++ {
		p, err := c.take("prim1")
		if err != nil {
			return nil, err
		}
		grp.Children = append(grp.Children, p)
	}
	root.Children = []*DnniNode{grp}
	return root, nil
}

func (c *v2Cursor) pe() (*DnniNode, error) {
	root, err := c.take("_phenc1")
	if err != nil {
		return nil, err
	}
	mlf, err := c.take("_mlfmt0")
	if err != nil {
		return nil, err
	}
	if len(mlf.Payload) < 4 {
		return nil, fmt.Errorf("dnniv2 pe: short _mlfmt0 payload")
	}
	nLang := int(binary.LittleEndian.Uint32(mlf.Payload[0:4]))
	grp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	grp.Children = make([]*DnniNode, nLang)
	for i := 0; i < nLang; i++ {
		if grp.Children[i], err = c.take("_psv2"); err != nil {
			return nil, err
		}
	}
	multi, err := c.take("_psv2")
	if err != nil {
		return nil, err
	}
	mlf.Children = []*DnniNode{grp, multi}
	tf, err := c.taffv0()
	if err != nil {
		return nil, err
	}
	root.Children = []*DnniNode{mlf, tf}
	return root, nil
}

func (c *v2Cursor) lm() (*DnniNode, error) {
	root, err := c.take("_lmbrt1")
	if err != nil {
		return nil, err
	}
	ce, err := c.take("_lmce0")
	if err != nil {
		return nil, err
	}
	cemb, err := c.modl4()
	if err != nil {
		return nil, err
	}
	cgrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	cgrp.Children = make([]*DnniNode, 7)
	for i := 0; i < 7; i++ {
		if cgrp.Children[i], err = c.modl1(); err != nil {
			return nil, err
		}
	}
	hw, err := c.take("_lmhw0")
	if err != nil {
		return nil, err
	}
	hwt, err := c.modm0("modl0", "moda0")
	if err != nil {
		return nil, err
	}
	hwg, err := c.modm0("modl0", "moda2")
	if err != nil {
		return nil, err
	}
	hw.Children = []*DnniNode{hwt, hwg}
	proj, err := c.modl0(true)
	if err != nil {
		return nil, err
	}
	ce.Children = []*DnniNode{cemb, cgrp, hw, proj}

	brt, err := c.take("_lmbrt0")
	if err != nil {
		return nil, err
	}
	lgrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	// Each modl10 has 27 flat nodes; support any positive layer count cleanly.
	for c.pos < len(c.recs) {
		lay, err := c.take("modl10")
		if err != nil {
			return nil, err
		}
		mha, err := c.take("modl7")
		if err != nil {
			return nil, err
		}
		mha.Children = make([]*DnniNode, 4)
		for j := 0; j < 4; j++ {
			if mha.Children[j], err = c.modl0(true); err != nil {
				return nil, err
			}
		}
		ff1, err := c.modl0(true)
		if err != nil {
			return nil, err
		}
		ff2, err := c.modl0(true)
		if err != nil {
			return nil, err
		}
		ln1, err := c.modl8()
		if err != nil {
			return nil, err
		}
		ln2, err := c.modl8()
		if err != nil {
			return nil, err
		}
		act, err := c.take("moda0")
		if err != nil {
			return nil, err
		}
		lay.Children = []*DnniNode{mha, ff1, ff2, ln1, ln2, act}
		lgrp.Children = append(lgrp.Children, lay)
	}
	brt.Children = []*DnniNode{lgrp}
	root.Children = []*DnniNode{ce, brt}
	return root, nil
}

func (c *v2Cursor) acc2int() (*DnniNode, error) {
	root, err := c.take("_ac2in1")
	if err != nil {
		return nil, err
	}
	ml, err := c.mlien0()
	if err != nil {
		return nil, err
	}
	spk, err := c.modl4()
	if err != nil {
		return nil, err
	}
	acc, err := c.modl4()
	if err != nil {
		return nil, err
	}
	conv, err := c.modm0("modl1", "moda3", "modl1", "moda3", "modl1", "moda3", "modl1", "moda3")
	if err != nil {
		return nil, err
	}
	bg, err := c.modl6()
	if err != nil {
		return nil, err
	}
	hd, err := c.modm0("modl0", "moda1", "modl0", "moda2")
	if err != nil {
		return nil, err
	}
	root.Children = []*DnniNode{ml, spk, acc, conv, bg, hd}
	return root, nil
}

func (c *v2Cursor) im() (*DnniNode, error) {
	root, err := c.take("_imprd1")
	if err != nil {
		return nil, err
	}
	ml, err := c.mlien0()
	if err != nil {
		return nil, err
	}
	spk, err := c.modl4()
	if err != nil {
		return nil, err
	}
	dn, err := c.cmpu0(false)
	if err != nil {
		return nil, err
	}
	kgrp, err := c.take("cmpg1")
	if err != nil {
		return nil, err
	}
	for c.pos < len(c.recs) {
		k, err := c.take("_imkrn0")
		if err != nil {
			return nil, err
		}
		cv, err := c.modm0("modl1", "moda3", "modl1", "moda3", "modl1", "moda3", "modl1")
		if err != nil {
			return nil, err
		}
		bg, err := c.modl6()
		if err != nil {
			return nil, err
		}
		ah, err := c.modm0("modl0", "moda0", "modl0_nb")
		if err != nil {
			return nil, err
		}
		ph, err := c.modm0("modl0", "moda1", "modl0", "moda2")
		if err != nil {
			return nil, err
		}
		dh, err := c.modm0("modl0", "moda1", "modl0", "moda2")
		if err != nil {
			return nil, err
		}
		k.Children = []*DnniNode{cv, bg, ah, ph, dh}
		kgrp.Children = append(kgrp.Children, k)
	}
	root.Children = []*DnniNode{ml, spk, dn, kgrp}
	return root, nil
}

func (c *v2Cursor) am() (*DnniNode, error) {
	root, err := c.take("_ttscs1")
	if err != nil {
		return nil, err
	}
	df, err := c.take("_ttsdf0")
	if err != nil {
		return nil, err
	}
	dfSpk, err := c.modl4()
	if err != nil {
		return nil, err
	}
	fe, err := c.take("_ttsfe0")
	if err != nil {
		return nil, err
	}
	feMl, err := c.mlien0()
	if err != nil {
		return nil, err
	}
	feBg, err := c.modl6()
	if err != nil {
		return nil, err
	}
	fePc, err := c.modm0("moda5", "modl1", "moda7", "modl1", "moda5")
	if err != nil {
		return nil, err
	}
	feCm, err := c.modm0("modl0", "moda7", "modl0", "moda7")
	if err != nil {
		return nil, err
	}
	feWn, err := c.ncwnv0(4, false)
	if err != nil {
		return nil, err
	}
	feTeef, err := c.teefv0()
	if err != nil {
		return nil, err
	}
	fe.Children = []*DnniNode{feMl, feBg, fePc, feCm, feWn, feTeef}
	dfDs, err := c.didsv0(15)
	if err != nil {
		return nil, err
	}
	df.Children = []*DnniNode{dfSpk, fe, dfDs}

	dt, err := c.take("_ttsdt0")
	if err != nil {
		return nil, err
	}
	dtTeef, err := c.teefv0()
	if err != nil {
		return nil, err
	}
	dtSpk, err := c.modl4()
	if err != nil {
		return nil, err
	}
	te, err := c.take("_ttste0")
	if err != nil {
		return nil, err
	}
	teMl, err := c.mlien0()
	if err != nil {
		return nil, err
	}
	teCm, err := c.modm0("modl0", "moda7", "modl0", "moda7")
	if err != nil {
		return nil, err
	}
	teWn, err := c.ncwnv0(4, false)
	if err != nil {
		return nil, err
	}
	te.Children = []*DnniNode{teMl, teCm, teWn}
	dtDs, err := c.didsv0(16)
	if err != nil {
		return nil, err
	}
	spWn, err := c.ncwnv0(9, true)
	if err != nil {
		return nil, err
	}
	spHd, err := c.modm0("moda7", "modl0", "moda2")
	if err != nil {
		return nil, err
	}
	axWn, err := c.ncwnv0(4, true)
	if err != nil {
		return nil, err
	}
	axHd, err := c.modm0("moda7", "modl0", "moda2")
	if err != nil {
		return nil, err
	}
	dt.Children = []*DnniNode{dtTeef, dtSpk, te, dtDs, spWn, spHd, axWn, axHd}
	root.Children = []*DnniNode{df, dt}
	return root, nil
}
