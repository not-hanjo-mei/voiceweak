package syllafmt

// frontend.go — pure-Go Japanese text frontend supporting
// mecab_minimal (DIC_VERSION 102 Darts double-array trie + SVDS rank-400
// connection matrix + char.bin/unk.dic + optional user dic_ja.dic),
// UniDic 2.2 accent-phrase sandhi (aType/aConType/aModType), and
// katakana-to-japanese-romaji-phones G2P feeding PhoneEncoder (pe.dnni).

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

// --- Exact SVDS rank-400 connection matrix (engine 0xa0e07e..0xa0e28a) ---

type svdsMatrix struct {
	dim  int
	rank int
	raw  []byte // row i starts at 4 + i*(4 + rank*2): f32 scale, then rank*int16
}

func loadSVDSMatrix(path string) (*svdsMatrix, error) {
	m := &svdsMatrix{}
	b, err := readFileReadOnly(path, m)
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, fmt.Errorf("svds %s: too short", path)
	}
	dim := int(binary.LittleEndian.Uint16(b[0:2]))
	rank := int(binary.LittleEndian.Uint16(b[2:4]))
	want := 4 + dim*(4+rank*2)
	if len(b) != want {
		return nil, fmt.Errorf("svds %s: size %d != %d (dim=%d rank=%d)", path, len(b), want, dim, rank)
	}
	m.dim = dim
	m.rank = rank
	m.raw = b
	return m, nil
}

// svdsCost matches engine 0xa0e07e..0xa0e28a verbatim:
// rcAttr indexes vhti (dim=15626), lcAttr indexes usi (dim=15388).
func svdsCost(usi, vhti *svdsMatrix, rc, lc int) int {
	if rc < 0 || rc >= vhti.dim || lc < 0 || lc >= usi.dim {
		return 0
	}
	rank := usi.rank
	stride := 4 + rank*2
	uOff := 4 + lc*stride
	vOff := 4 + rc*stride
	su := math.Float32frombits(binary.LittleEndian.Uint32(usi.raw[uOff:]))
	sv := math.Float32frombits(binary.LittleEndian.Uint32(vhti.raw[vOff:]))
	ub := usi.raw[uOff+4 : uOff+4+rank*2]
	vb := vhti.raw[vOff+4 : vOff+4+rank*2]
	var dot int64
	for k := 0; k < rank; k++ {
		uk := int16(binary.LittleEndian.Uint16(ub[k*2:]))
		vk := int16(binary.LittleEndian.Uint16(vb[k*2:]))
		dot += int64(uk) * int64(vk)
	}
	val := float64(su * (sv * float32(dot)))
	return int(math.Round(val))
}

// --- Standard uncompressed MeCab matrix.bin ---

type plainMatrix struct {
	lsize int
	rsize int
	raw   []byte // 4-byte header (u16 lsize, u16 rsize) + lsize*rsize*int16
}

func loadPlainMatrix(path string) (*plainMatrix, error) {
	pm := &plainMatrix{}
	b, err := readFileReadOnly(path, pm)
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, fmt.Errorf("matrix.bin %s: too short", path)
	}
	lsize := int(binary.LittleEndian.Uint16(b[0:2]))
	rsize := int(binary.LittleEndian.Uint16(b[2:4]))
	want := 4 + lsize*rsize*2
	if len(b) != want {
		return nil, fmt.Errorf("matrix.bin %s: size %d != %d (lsize=%d rsize=%d)", path, len(b), want, lsize, rsize)
	}
	pm.lsize = lsize
	pm.rsize = rsize
	pm.raw = b
	return pm, nil
}

// cost matches stock MeCab Connector::cost (matrix_[rcAttr + lsize_ * lcAttr]).
func (pm *plainMatrix) cost(rc, lc int) int {
	if rc < 0 || rc >= pm.lsize || lc < 0 || lc >= pm.rsize {
		return 0
	}
	off := 4 + (rc+pm.lsize*lc)*2
	return int(int16(binary.LittleEndian.Uint16(pm.raw[off:])))
}

// --- Exact Darts (base i32, check u32) dictionary lookup ---

const dicMagicIDAlt uint32 = 0xef717a03

type dartsDic struct {
	raw     []byte
	daOff   int
	daUnits int
	tokOff  int
	featOff int
}

func loadDartsDic(path string) (*dartsDic, error) {
	d := &dartsDic{}
	b, err := readFileReadOnly(path, d)
	if err != nil {
		return nil, err
	}
	if len(b) < 72 {
		return nil, fmt.Errorf("dic %s: too short", path)
	}
	magic := binary.LittleEndian.Uint32(b[0:4])
	if magic^DicMagicID != uint32(len(b)) && magic^dicMagicIDAlt != uint32(len(b)) {
		return nil, fmt.Errorf("dic %s: magic mismatch", path)
	}
	ver := binary.LittleEndian.Uint32(b[4:8])
	if ver != 102 {
		return nil, fmt.Errorf("dic %s: unsupported version %d", path, ver)
	}
	dsize := int(binary.LittleEndian.Uint32(b[24:28]))
	tsize := int(binary.LittleEndian.Uint32(b[28:32]))
	fsize := int(binary.LittleEndian.Uint32(b[32:36]))
	if 72+dsize+tsize+fsize != len(b) {
		return nil, fmt.Errorf("dic %s: bad section sizes", path)
	}
	d.raw = b
	d.daOff = 72
	d.daUnits = dsize / 8
	d.tokOff = 72 + dsize
	d.featOff = 72 + dsize + tsize
	return d, nil
}

func (d *dartsDic) base(i int) int32 {
	return int32(binary.LittleEndian.Uint32(d.raw[d.daOff+i*8:]))
}

func (d *dartsDic) check(i int) uint32 {
	return binary.LittleEndian.Uint32(d.raw[d.daOff+i*8+4:])
}

type rawDicMatch struct {
	end  int
	lc   uint16
	rc   uint16
	cost int16
	dic  *dartsDic
	foff uint32
}

func (d *dartsDic) commonPrefixSearch(bs []byte, start int, dst []rawDicMatch) []rawDicMatch {
	if d == nil || d.daUnits == 0 {
		return dst
	}
	b := d.base(0)
	for i := start; i < len(bs); i++ {
		p := int(b) + int(bs[i]) + 1
		if p < 0 || p >= d.daUnits || d.check(p) != uint32(b) {
			break
		}
		b = d.base(p)
		bi := int(b)
		if bi >= 0 && bi < d.daUnits && d.check(bi) == uint32(b) {
			n := d.base(bi)
			if n < 0 {
				val := uint32(-n - 1)
				tidx := int(val >> 8)
				tcnt := int(val & 0xff)
				for k := 0; k < tcnt; k++ {
					off := d.tokOff + (tidx+k)*16
					dst = append(dst, rawDicMatch{
						end:  i + 1,
						lc:   binary.LittleEndian.Uint16(d.raw[off:]),
						rc:   binary.LittleEndian.Uint16(d.raw[off+2:]),
						cost: int16(binary.LittleEndian.Uint16(d.raw[off+6:])),
						dic:  d,
						foff: binary.LittleEndian.Uint32(d.raw[off+8:]),
					})
				}
			}
		}
	}
	return dst
}

func (d *dartsDic) exactSearch(key string) (tidx, tcnt int, ok bool) {
	if d == nil || d.daUnits == 0 {
		return 0, 0, false
	}
	bs := []byte(key)
	b := d.base(0)
	for _, c := range bs {
		p := int(b) + int(c) + 1
		if p < 0 || p >= d.daUnits || d.check(p) != uint32(b) {
			return 0, 0, false
		}
		b = d.base(p)
	}
	bi := int(b)
	if bi >= 0 && bi < d.daUnits && d.check(bi) == uint32(b) {
		n := d.base(bi)
		if n < 0 {
			val := uint32(-n - 1)
			return int(val >> 8), int(val & 0xff), true
		}
	}
	return 0, 0, false
}

func (d *dartsDic) featureAt(foff uint32) string {
	s := d.featOff + int(foff)
	e := s
	for e < len(d.raw) && d.raw[e] != 0 {
		e++
	}
	return string(d.raw[s:e])
}

// --- Standard MeCab char.bin ---

type charProp struct {
	names []string
	info  []uint32 // 0xffff entries
}

type charInfo struct {
	typeMask    uint32 // bits 0..17
	defaultType uint8  // bits 18..25
	length      uint8  // bits 26..29
	group       bool   // bit 30
	invoke      bool   // bit 31
}

func loadCharProp(path string) (*charProp, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(b) < 4 {
		return nil, fmt.Errorf("char.bin: too short")
	}
	csize := int(binary.LittleEndian.Uint32(b[0:4]))
	want := 4 + csize*32 + 0xffff*4
	if len(b) != want {
		return nil, fmt.Errorf("char.bin: size %d != %d", len(b), want)
	}
	names := make([]string, csize)
	for i := 0; i < csize; i++ {
		s := b[4+i*32 : 4+(i+1)*32]
		names[i] = string(s[:indexZero(s)])
	}
	info := make([]uint32, 0xffff)
	base := 4 + csize*32
	for i := range info {
		info[i] = binary.LittleEndian.Uint32(b[base+i*4:])
	}
	return &charProp{names: names, info: info}, nil
}

func (cp *charProp) get(r rune) charInfo {
	var raw uint32
	if r >= 0 && int(r) < len(cp.info) {
		raw = cp.info[r]
	} else if len(cp.info) > 0 {
		raw = cp.info[0]
	}
	return charInfo{
		typeMask:    raw & 0x3ffff,
		defaultType: uint8((raw >> 18) & 0xff),
		length:      uint8((raw >> 26) & 0xf),
		group:       (raw>>30)&1 != 0,
		invoke:      (raw>>31)&1 != 0,
	}
}

// --- Morpheme & JapaneseFrontend ---

// Morpheme is one MeCab token emitted by JapaneseFrontend.Tokenize.
type Morpheme struct {
	Surface      string
	POS1         string
	POS2         string
	Pron         string
	AType        string
	AConType     string
	AModType     string
	IsUnk        bool
	FromUserDict bool
}

// JapaneseFrontend holds the loaded MeCab dictionary (either compact
// mecab_minimal SVDS rank-400 format or standard open-source MeCab matrix.bin).
type JapaneseFrontend struct {
	sys   *dartsDic
	usr   *dartsDic // optional binary dic_ja.dic
	unk   *dartsDic
	cp    *charProp
	usi   *svdsMatrix
	vhti  *svdsMatrix
	plain *plainMatrix
	unkM  map[uint8][2]int // defaultType -> (tidx, tcnt) in unk.dic
}

func (fe *JapaneseFrontend) connCost(rc, lc int) int {
	if fe.plain != nil {
		return fe.plain.cost(rc, lc)
	}
	return svdsCost(fe.usi, fe.vhti, rc, lc)
}

var (
	feCacheMu sync.Mutex
	feCache   = map[string]*JapaneseFrontend{}
)

// ClearFrontendCache drops cached MeCab frontend instances (e.g. after removing
// or replacing the dictionary on disk).
func ClearFrontendCache() {
	feCacheMu.Lock()
	clear(feCache)
	feCacheMu.Unlock()
}

// LoadJapaneseFrontend loads a MeCab dictionary directory supporting both
// mecab_minimal (matrix.bin.400.usi/.vhti) and standard open-source UniDic /
// unidic-lite / IPADIC (matrix.bin), plus optional binary user dic_ja.dic.
func LoadJapaneseFrontend(dicDir, userDicPath string) (*JapaneseFrontend, error) {
	key := dicDir + "|" + userDicPath
	feCacheMu.Lock()
	if cached, ok := feCache[key]; ok {
		feCacheMu.Unlock()
		return cached, nil
	}
	feCacheMu.Unlock()

	sys, err := loadDartsDic(filepath.Join(dicDir, "sys.dic"))
	if err != nil {
		return nil, err
	}
	unk, err := loadDartsDic(filepath.Join(dicDir, "unk.dic"))
	if err != nil {
		return nil, err
	}
	cp, err := loadCharProp(filepath.Join(dicDir, "char.bin"))
	if err != nil {
		return nil, err
	}
	var usi, vhti *svdsMatrix
	var plain *plainMatrix
	usiPath := filepath.Join(dicDir, "matrix.bin.400.usi")
	vhtiPath := filepath.Join(dicDir, "matrix.bin.400.vhti")
	plainPath := filepath.Join(dicDir, "matrix.bin")
	if pathExists(usiPath) && pathExists(vhtiPath) {
		usi, err = loadSVDSMatrix(usiPath)
		if err != nil {
			return nil, err
		}
		vhti, err = loadSVDSMatrix(vhtiPath)
		if err != nil {
			return nil, err
		}
	} else if pathExists(plainPath) {
		plain, err = loadPlainMatrix(plainPath)
		if err != nil {
			return nil, err
		}
	} else {
		return nil, fmt.Errorf("dic %s: missing connection matrix (need matrix.bin.400.usi/.vhti or matrix.bin)", dicDir)
	}
	var usr *dartsDic
	if userDicPath != "" && strings.HasSuffix(strings.ToLower(userDicPath), ".dic") {
		if pathExists(userDicPath) {
			usr, _ = loadDartsDic(userDicPath)
		}
	}
	unkM := make(map[uint8][2]int, len(cp.names))
	for i, nm := range cp.names {
		if ti, tc, ok := unk.exactSearch(nm); ok {
			unkM[uint8(i)] = [2]int{ti, tc}
		}
	}
	fe := &JapaneseFrontend{
		sys:   sys,
		usr:   usr,
		unk:   unk,
		cp:    cp,
		usi:   usi,
		vhti:  vhti,
		plain: plain,
		unkM:  unkM,
	}
	feCacheMu.Lock()
	feCache[key] = fe
	feCacheMu.Unlock()
	return fe, nil
}

func isValidDicDir(d string) bool {
	if d == "" {
		return false
	}
	if !pathExists(filepath.Join(d, "sys.dic")) ||
		!pathExists(filepath.Join(d, "unk.dic")) ||
		!pathExists(filepath.Join(d, "char.bin")) {
		return false
	}
	hasSVDS := pathExists(filepath.Join(d, "matrix.bin.400.usi")) &&
		pathExists(filepath.Join(d, "matrix.bin.400.vhti"))
	return hasSVDS || pathExists(filepath.Join(d, "matrix.bin"))
}

// LocateDicDirWithConfig locates a valid MeCab dictionary directory in priority
// order: explicitDic > $VOICEWEAK_DIC > standalone default data/dic (portable
// or OS standard) > exe/cwd dic/ > ../dic > storage/dic.
func LocateDicDirWithConfig(explicitDic, storageDir string) (dicDir, userDic string, ok bool) {
	_, dataDir, _ := defaultDirs()
	var cands []string
	if explicitDic != "" {
		cands = append(cands, expandHome(explicitDic))
	}
	if env := strings.TrimSpace(os.Getenv("VOICEWEAK_DIC")); env != "" {
		cands = append(cands, expandHome(env))
	}
	cands = append(cands, filepath.Join(dataDir, "dic"))
	if res := strings.TrimSpace(os.Getenv("MYGO_RESOURCES")); res != "" {
		cands = append(cands, filepath.Join(res, "dic"))
	}
	if exe, err := os.Executable(); err == nil {
		ed := filepath.Dir(exe)
		cands = append(cands, filepath.Join(ed, "dic"))
	}
	cands = append(cands, "dic", filepath.Join("..", "dic"))
	if storageDir != "" {
		sd := expandHome(storageDir)
		us := filepath.Dir(sd)
		cands = append(cands, filepath.Join(sd, "dic"), filepath.Join(filepath.Dir(us), "dic"))
	}
	for _, c := range cands {
		if isValidDicDir(c) {
			dicDir = c
			break
		}
	}
	if dicDir == "" {
		return "", "", false
	}
	uCands := []string{
		filepath.Join(dicDir, "dic_ja.dic"),
	}
	if storageDir != "" {
		uCands = append(uCands, filepath.Join(filepath.Dir(expandHome(storageDir)), "resources", "dic_ja.dic"))
	}
	for _, uc := range uCands {
		if pathExists(uc) {
			userDic = uc
			break
		}
	}
	return dicDir, userDic, true
}

// LocateDicDir finds a MeCab dictionary directory relative to standalone defaults,
// storageDir, or a legacy dic/ sibling directory.
func LocateDicDir(storageDir string) (dicDir, userDic string, ok bool) {
	return LocateDicDirWithConfig("", storageDir)
}

func splitCSVFields(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '"' {
			if inQuote && i+1 < len(s) && s[i+1] == '"' {
				cur.WriteByte('"')
				i++
			} else {
				inQuote = !inQuote
			}
		} else if c == ',' && !inQuote {
			out = append(out, cur.String())
			cur.Reset()
		} else {
			cur.WriteByte(c)
		}
	}
	out = append(out, cur.String())
	return out
}

// Tokenize runs exact MeCab Viterbi segmentation with SVDS rank-400 connection costs.
func (fe *JapaneseFrontend) Tokenize(text string) []Morpheme {
	bs := []byte(text)
	n := len(bs)
	if n == 0 {
		return nil
	}
	type vnode struct {
		cost  int64
		rc    uint16
		start int
		end   int
		dic   *dartsDic
		foff  uint32
		isUnk bool
		prev  *vnode
	}
	endNodes := make([][]*vnode, n+1)
	endNodes[0] = []*vnode{{cost: 0, rc: 0}}

	var matches []rawDicMatch
	for i := 0; i < n; i++ {
		if len(endNodes[i]) == 0 {
			continue
		}
		matches = matches[:0]
		if fe.usr != nil {
			matches = fe.usr.commonPrefixSearch(bs, i, matches)
		}
		matches = fe.sys.commonPrefixSearch(bs, i, matches)
		r0, sz0 := utf8.DecodeRune(bs[i:])
		if sz0 == 0 {
			sz0 = 1
		}
		ci0 := fe.cp.get(r0)
		addUnk := func(end int) {
			tt, ok := fe.unkM[ci0.defaultType]
			if !ok {
				tt = fe.unkM[0]
			}
			for k := 0; k < tt[1]; k++ {
				off := fe.unk.tokOff + (tt[0]+k)*16
				lc := binary.LittleEndian.Uint16(fe.unk.raw[off:])
				rc := binary.LittleEndian.Uint16(fe.unk.raw[off+2:])
				wc := int16(binary.LittleEndian.Uint16(fe.unk.raw[off+6:]))
				fo := binary.LittleEndian.Uint32(fe.unk.raw[off+8:])
				bestC := int64(math.MaxInt64 / 2)
				var bestP *vnode
				for _, pn := range endNodes[i] {
					c := pn.cost + int64(fe.connCost(int(pn.rc), int(lc))) + int64(wc)
					if c < bestC {
						bestC = c
						bestP = pn
					}
				}
				endNodes[end] = append(endNodes[end], &vnode{
					cost: bestC, rc: rc, start: i, end: end,
					dic: fe.unk, foff: fo, isUnk: true, prev: bestP,
				})
			}
		}
		for _, m := range matches {
			bestC := int64(math.MaxInt64 / 2)
			var bestP *vnode
			for _, pn := range endNodes[i] {
				c := pn.cost + int64(fe.connCost(int(pn.rc), int(m.lc))) + int64(m.cost)
				if c < bestC {
					bestC = c
					bestP = pn
				}
			}
			endNodes[m.end] = append(endNodes[m.end], &vnode{
				cost: bestC, rc: m.rc, start: i, end: m.end,
				dic: m.dic, foff: m.foff, prev: bestP,
			})
		}
		if len(matches) == 0 || ci0.invoke {
			typeBit := uint32(1) << ci0.defaultType
			groupEnd := i + sz0
			if ci0.group {
				for groupEnd < n {
					rn, sz := utf8.DecodeRune(bs[groupEnd:])
					if fe.cp.get(rn).typeMask&typeBit == 0 {
						break
					}
					groupEnd += sz
				}
				addUnk(groupEnd)
			}
			if ci0.length > 0 {
				p := i
				for l := uint8(1); l <= ci0.length && p < n; l++ {
					rn, sz := utf8.DecodeRune(bs[p:])
					if l > 1 && fe.cp.get(rn).typeMask&typeBit == 0 {
						break
					}
					p += sz
					if !ci0.group || p != groupEnd {
						addUnk(p)
					}
				}
			}
			if !ci0.group && ci0.length == 0 {
				addUnk(i + sz0)
			}
		}
	}

	// Select best path to EOS (lc=0).
	var best *vnode
	bestC := int64(math.MaxInt64 / 2)
	for _, pn := range endNodes[n] {
		c := pn.cost + int64(fe.connCost(int(pn.rc), 0))
		if c < bestC {
			bestC = c
			best = pn
		}
	}
	var rev []Morpheme
	for cur := best; cur != nil && cur.prev != nil; cur = cur.prev {
		surf := string(bs[cur.start:cur.end])
		feat := cur.dic.featureAt(cur.foff)
		fs := splitCSVFields(feat)
		get := func(idx int) string {
			if idx < len(fs) && fs[idx] != "*" {
				return fs[idx]
			}
			return ""
		}
		m := Morpheme{
			Surface: surf,
			POS1:    get(0),
			POS2:    get(1),
			IsUnk:   cur.isUnk,
		}
		if !cur.isUnk {
			populateMorphemeFeatures(fs, &m)
		} else {
			m.Pron = fallbackPron(surf)
		}
		rev = append(rev, m)
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

// populateMorphemeFeatures maps CSV feature columns across supported schemas:
//   - 7 cols (compact mecab_minimal): pos1,pos2,pron,aType,aConType,aModType,...
//   - >=26 cols (full UniDic 2.1/2.2/2.3/3.1): pron=9 (fallback lForm=6), aType=23, aConType=24, aModType=25
//   - 17..25 cols (unidic-lite / trimmed UniDic): pron=9 (fallback lForm=6), optional accent cols
//   - 8..16 cols (IPADIC / NAIST-jdic): pron=8 (fallback reading=7)
func populateMorphemeFeatures(fs []string, m *Morpheme) {
	get := func(idx int) string {
		if idx < len(fs) && fs[idx] != "*" {
			return fs[idx]
		}
		return ""
	}
	switch {
	case len(fs) <= 7:
		m.Pron = get(2)
		m.AType = get(3)
		m.AConType = get(4)
		m.AModType = get(5)
	case len(fs) >= 26:
		m.Pron = get(9)
		if m.Pron == "" {
			m.Pron = get(6)
		}
		m.AType = get(23)
		m.AConType = get(24)
		m.AModType = get(25)
	case len(fs) >= 17:
		m.Pron = get(9)
		if m.Pron == "" {
			m.Pron = get(6)
		}
		if len(fs) >= 24 {
			m.AType = get(23)
		}
		if len(fs) >= 25 {
			m.AConType = get(24)
		}
	default:
		// Standard 9-column IPADIC / NAIST-jdic.
		m.Pron = get(8)
		if m.Pron == "" {
			m.Pron = get(7)
		}
	}
}

// --- Fallback reading for unknown words (hiragana, katakana, digits, ASCII) ---

func hiraToKata(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= 'ぁ' && r <= 'ゖ' {
			b.WriteRune(r + ('ァ' - 'ぁ'))
		} else if r == '゛' || r == '゜' {
			b.WriteRune(r)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var asciiLetterKata = map[rune]string{
	'A': "エー", 'B': "ビー", 'C': "シー", 'D': "ディー", 'E': "イー",
	'F': "エフ", 'G': "ジー", 'H': "エイチ", 'I': "アイ", 'J': "ジェー",
	'K': "ケー", 'L': "エル", 'M': "エム", 'N': "エヌ", 'O': "オー",
	'P': "ピー", 'Q': "キュー", 'R': "アール", 'S': "エス", 'T': "ティー",
	'U': "ユー", 'V': "ブイ", 'W': "ダブリュー", 'X': "エックス", 'Y': "ワイ", 'Z': "ゼット",
}

func digitsToKata(s string) string {
	// Normalize fullwidth digits to ASCII first.
	var ascii strings.Builder
	for _, r := range s {
		if r >= '０' && r <= '９' {
			ascii.WriteRune('0' + (r - '０'))
		} else if r >= '0' && r <= '9' {
			ascii.WriteRune(r)
		}
	}
	ds := ascii.String()
	if ds == "" {
		return ""
	}
	if len(ds) > 1 && ds[0] == '0' {
		// Read digit-by-digit when leading zero (e.g. phone/code).
		dig := []string{"ゼロ", "イチ", "ニー", "サン", "ヨン", "ゴー", "ロク", "ナナ", "ハチ", "キュー"}
		var b strings.Builder
		for i := 0; i < len(ds); i++ {
			b.WriteString(dig[ds[i]-'0'])
		}
		return b.String()
	}
	v, err := strconv.ParseInt(ds, 10, 64)
	if err != nil || v > 999999999999 {
		dig := []string{"ゼロ", "イチ", "ニー", "サン", "ヨン", "ゴー", "ロク", "ナナ", "ハチ", "キュー"}
		var b strings.Builder
		for i := 0; i < len(ds); i++ {
			b.WriteString(dig[ds[i]-'0'])
		}
		return b.String()
	}
	if v == 0 {
		return "ゼロ"
	}
	read4 := func(x int64) string {
		var b strings.Builder
		th := x / 1000
		x %= 1000
		hu := x / 100
		x %= 100
		te := x / 10
		on := x % 10
		switch th {
		case 1:
			b.WriteString("セン")
		case 3:
			b.WriteString("サンゼン")
		case 8:
			b.WriteString("ハッセン")
		case 2, 4, 5, 6, 7, 9:
			b.WriteString([]string{"", "", "ニ", "", "ヨン", "ゴ", "ロク", "ナナ", "", "キュー"}[th] + "セン")
		}
		switch hu {
		case 1:
			b.WriteString("ヒャク")
		case 3:
			b.WriteString("サンビャク")
		case 6:
			b.WriteString("ロッピャク")
		case 8:
			b.WriteString("ハッピャク")
		case 2, 4, 5, 7, 9:
			b.WriteString([]string{"", "", "ニ", "", "ヨン", "ゴ", "", "ナナ", "", "キュー"}[hu] + "ヒャク")
		}
		switch te {
		case 1:
			b.WriteString("ジュー")
		case 2, 3, 4, 5, 6, 7, 8, 9:
			b.WriteString([]string{"", "", "ニ", "サン", "ヨン", "ゴ", "ロク", "ナナ", "ハチ", "キュー"}[te] + "ジュー")
		}
		if on > 0 {
			b.WriteString([]string{"", "イチ", "ニ", "サン", "ヨン", "ゴ", "ロク", "ナナ", "ハチ", "キュー"}[on])
		}
		return b.String()
	}
	var b strings.Builder
	if oku := v / 100000000; oku > 0 {
		b.WriteString(read4(oku) + "オク")
		v %= 100000000
	}
	if man := v / 10000; man > 0 {
		b.WriteString(read4(man) + "マン")
		v %= 10000
	}
	if v > 0 {
		b.WriteString(read4(v))
	}
	return b.String()
}

func fallbackPron(surf string) string {
	// Pure digits?
	allDigit := true
	for _, r := range surf {
		if !((r >= '0' && r <= '9') || (r >= '０' && r <= '９')) {
			allDigit = false
			break
		}
	}
	if allDigit && len(surf) > 0 {
		return digitsToKata(surf)
	}
	var b strings.Builder
	for _, r := range hiraToKata(surf) {
		switch {
		case (r >= 'ァ' && r <= 'ヶ') || r == 'ー' || r == 'ヴ':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteString(asciiLetterKata[r])
		case r >= 'a' && r <= 'z':
			b.WriteString(asciiLetterKata[r-'a'+'A'])
		case r >= 'Ａ' && r <= 'Ｚ':
			b.WriteString(asciiLetterKata['A'+(r-'Ａ')])
		case r >= 'ａ' && r <= 'ｚ':
			b.WriteString(asciiLetterKata['A'+(r-'ａ')])
		case r >= '0' && r <= '9':
			b.WriteString(digitsToKata(string(r)))
		case r >= '０' && r <= '９':
			b.WriteString(digitsToKata(string(r)))
		}
	}
	return b.String()
}

// --- Exact katakana -> mora (japanese-romaji-phones) table (from ELF 0xbc1e00..0xbc2300) ---

type moraPhones struct {
	phones    []string // 1 or 2 phones from japanese-romaji-phones
	hasAccent bool     // true for vowels & moraic N; false for cl
}

var kataDigraph = map[string][]string{
	"イェ": {"y", "e"}, "ウォ": {"w", "o"}, "ウァ": {"w", "a"}, "ウィ": {"w", "i"}, "ウェ": {"w", "e"},
	"ウャ": {"w", "a"}, "ウュ": {"w", "u"},
	"キャ": {"ky", "a"}, "キィ": {"ky", "i"}, "キュ": {"ky", "u"}, "キェ": {"ky", "e"}, "キョ": {"ky", "o"},
	"クァ": {"kw", "a"}, "クィ": {"kw", "i"}, "クェ": {"kw", "e"}, "クォ": {"kw", "o"},
	"シャ": {"sh", "a"}, "シィ": {"sh", "i"}, "シュ": {"sh", "u"}, "シェ": {"sh", "e"}, "ショ": {"sh", "o"},
	"スァ": {"s", "a"}, "スィ": {"s", "i"}, "スェ": {"s", "e"}, "スォ": {"s", "o"}, "スャ": {"sh", "a"},
	"チャ": {"ch", "a"}, "チィ": {"ch", "i"}, "チュ": {"ch", "u"}, "チェ": {"ch", "e"}, "チョ": {"ch", "o"},
	"ツァ": {"ts", "a"}, "ツィ": {"ts", "i"}, "ツェ": {"ts", "e"}, "ツォ": {"ts", "o"}, "ツュ": {"ts", "u"},
	"ティ": {"ty", "i"}, "テャ": {"ty", "a"}, "テュ": {"ty", "u"}, "テェ": {"ty", "e"}, "テョ": {"ty", "o"},
	"トゥ": {"t", "u"}, "トァ": {"t", "a"}, "トォ": {"t", "o"},
	"ニャ": {"ny", "a"}, "ニィ": {"ny", "i"}, "ニュ": {"ny", "u"}, "ニェ": {"ny", "e"}, "ニョ": {"ny", "o"},
	"ヌァ": {"n", "a"}, "ヌィ": {"n", "i"}, "ヌォ": {"n", "o"},
	"ヒャ": {"hy", "a"}, "ヒィ": {"hy", "i"}, "ヒュ": {"hy", "u"}, "ヒェ": {"hy", "e"}, "ヒョ": {"hy", "o"},
	"ファ": {"f", "a"}, "フィ": {"f", "i"}, "フェ": {"f", "e"}, "フォ": {"f", "o"}, "フュ": {"hy", "u"}, "フョ": {"hy", "o"},
	"ホァ": {"h", "a"}, "ホゥ": {"h", "u"},
	"ミャ": {"my", "a"}, "ミィ": {"my", "i"}, "ミュ": {"my", "u"}, "ミェ": {"my", "e"}, "ミョ": {"my", "o"},
	"ムェ": {"m", "e"}, "ムォ": {"m", "o"},
	"リャ": {"ry", "a"}, "リィ": {"ry", "i"}, "リュ": {"ry", "u"}, "リェ": {"ry", "e"}, "リョ": {"ry", "o"},
	"ラァ": {"r", "a"}, "ルァ": {"r", "a"}, "ルェ": {"r", "e"}, "レィ": {"r", "i"}, "ロゥ": {"r", "u"},
	"ギャ": {"gy", "a"}, "ギィ": {"gy", "i"}, "ギュ": {"gy", "u"}, "ギェ": {"gy", "e"}, "ギョ": {"gy", "o"},
	"グァ": {"gw", "a"}, "グィ": {"gw", "i"}, "グェ": {"gw", "e"}, "グォ": {"gw", "o"},
	"ジャ": {"j", "a"}, "ジィ": {"j", "i"}, "ジュ": {"j", "u"}, "ジェ": {"j", "e"}, "ジョ": {"j", "o"},
	"ヂャ": {"j", "a"}, "ヂィ": {"j", "i"}, "ヂュ": {"j", "u"}, "ヂェ": {"j", "e"}, "ヂョ": {"j", "o"}, "ヂォ": {"j", "o"},
	"ズィ": {"z", "i"},
	"ディ": {"dy", "i"}, "デャ": {"dy", "a"}, "デュ": {"dy", "u"}, "デェ": {"dy", "e"}, "デョ": {"dy", "o"},
	"ドゥ": {"d", "u"}, "デゥ": {"d", "u"},
	"ビャ": {"by", "a"}, "ビィ": {"by", "i"}, "ビュ": {"by", "u"}, "ビェ": {"by", "e"}, "ビョ": {"by", "o"},
	"ブィ": {"b", "i"}, "ブェ": {"b", "e"}, "ボゥ": {"b", "u"},
	"ピャ": {"py", "a"}, "ピィ": {"py", "i"}, "ピュ": {"py", "u"}, "ピェ": {"py", "e"}, "ピョ": {"py", "o"},
	"パァ": {"p", "a"}, "プァ": {"p", "a"},
	"ヴァ": {"v", "a"}, "ヴィ": {"v", "i"}, "ヴゥ": {"v", "u"}, "ヴェ": {"v", "e"}, "ヴォ": {"v", "o"},
	"ヴャ": {"by", "a"}, "ヴュ": {"by", "u"}, "ヴョ": {"by", "o"},
	"カ゚": {"g", "a"}, "キ゚": {"g", "i"}, "ク゚": {"g", "u"}, "ケ゚": {"g", "e"}, "コ゚": {"g", "o"},
}

var kataMono = map[rune][]string{
	'ア': {"a"}, 'イ': {"i"}, 'ウ': {"u"}, 'エ': {"e"}, 'オ': {"o"},
	'ァ': {"a"}, 'ィ': {"i"}, 'ゥ': {"u"}, 'ェ': {"e"}, 'ォ': {"o"},
	'カ': {"k", "a"}, 'キ': {"k", "i"}, 'ク': {"k", "u"}, 'ケ': {"k", "e"}, 'コ': {"k", "o"},
	'ヵ': {"k", "a"}, 'ヶ': {"k", "e"},
	'サ': {"s", "a"}, 'シ': {"sh", "i"}, 'ス': {"s", "u"}, 'セ': {"s", "e"}, 'ソ': {"s", "o"},
	'タ': {"t", "a"}, 'チ': {"ch", "i"}, 'ツ': {"ts", "u"}, 'テ': {"t", "e"}, 'ト': {"t", "o"},
	'ナ': {"n", "a"}, 'ニ': {"n", "i"}, 'ヌ': {"n", "u"}, 'ネ': {"n", "e"}, 'ノ': {"n", "o"},
	'ハ': {"h", "a"}, 'ヒ': {"h", "i"}, 'フ': {"f", "u"}, 'ヘ': {"h", "e"}, 'ホ': {"h", "o"},
	'マ': {"m", "a"}, 'ミ': {"m", "i"}, 'ム': {"m", "u"}, 'メ': {"m", "e"}, 'モ': {"m", "o"},
	'ヤ': {"y", "a"}, 'ユ': {"y", "u"}, 'ヨ': {"y", "o"},
	'ャ': {"y", "a"}, 'ュ': {"y", "u"}, 'ョ': {"y", "o"},
	'ラ': {"r", "a"}, 'リ': {"r", "i"}, 'ル': {"r", "u"}, 'レ': {"r", "e"}, 'ロ': {"r", "o"},
	'ワ': {"w", "a"}, 'ヮ': {"w", "a"}, 'ヰ': {"i"}, 'ヱ': {"e"}, 'ヲ': {"o"},
	'ガ': {"g", "a"}, 'ギ': {"g", "i"}, 'グ': {"g", "u"}, 'ゲ': {"g", "e"}, 'ゴ': {"g", "o"},
	'ザ': {"z", "a"}, 'ジ': {"j", "i"}, 'ズ': {"z", "u"}, 'ゼ': {"z", "e"}, 'ゾ': {"z", "o"},
	'ダ': {"d", "a"}, 'ヂ': {"j", "i"}, 'ヅ': {"z", "u"}, 'デ': {"d", "e"}, 'ド': {"d", "o"},
	'バ': {"b", "a"}, 'ビ': {"b", "i"}, 'ブ': {"b", "u"}, 'ベ': {"b", "e"}, 'ボ': {"b", "o"},
	'パ': {"p", "a"}, 'ピ': {"p", "i"}, 'プ': {"p", "u"}, 'ペ': {"p", "e"}, 'ポ': {"p", "o"},
	'ヴ': {"v", "u"},
}

// katakanaToMoras expands a katakana pronunciation string into moras in
// the japanese-romaji-phones vocabulary.
func katakanaToMoras(kata string, prevVowel string) ([]moraPhones, string) {
	rs := []rune(hiraToKata(kata))
	var out []moraPhones
	lv := prevVowel
	for i := 0; i < len(rs); {
		r := rs[i]
		if r == 'ー' {
			v := lv
			if v == "" {
				v = "o"
			}
			out = append(out, moraPhones{phones: []string{v}, hasAccent: true})
			i++
			continue
		}
		if r == 'ッ' {
			out = append(out, moraPhones{phones: []string{"cl"}, hasAccent: false})
			i++
			continue
		}
		if r == 'ン' {
			out = append(out, moraPhones{phones: []string{"N"}, hasAccent: true})
			i++
			continue
		}
		// Trigraph check: ヴィェ
		if i+2 < len(rs) && string(rs[i:i+3]) == "ヴィェ" {
			out = append(out, moraPhones{phones: []string{"v", "e"}, hasAccent: true})
			lv = "e"
			i += 3
			continue
		}
		if i+1 < len(rs) {
			if ps, ok := kataDigraph[string(rs[i:i+2])]; ok {
				out = append(out, moraPhones{phones: ps, hasAccent: true})
				lv = ps[len(ps)-1]
				i += 2
				continue
			}
		}
		if ps, ok := kataMono[r]; ok {
			out = append(out, moraPhones{phones: ps, hasAccent: true})
			lv = ps[len(ps)-1]
			i++
			continue
		}
		i++
	}
	return out, lv
}

// --- UniDic 2.2 accent phrase grouping and accent sandhi ---

func isPausePunct(m Morpheme) bool {
	if m.POS1 == "補助記号" && (m.POS2 == "読点" || m.POS2 == "句点") {
		return true
	}
	switch m.Surface {
	case "、", "。", "！", "？", "!", "?", ",", ".", "，", "．", "…", "‥", "\n", "；", ";", "：", ":":
		return true
	}
	return false
}

func isSilentPunct(m Morpheme) bool {
	if m.POS1 == "補助記号" || m.POS1 == "空白" || m.POS1 == "記号" {
		return m.Pron == ""
	}
	return false
}

// parseExplicitLH handles user-dic accents like "LHHHH@0" or "HLLLHHH".
func parseExplicitLH(aType string, nMora int) ([]int, bool) {
	if aType == "" || (aType[0] != 'L' && aType[0] != 'H') {
		return nil, false
	}
	base := aType
	if idx := strings.IndexByte(base, '@'); idx >= 0 {
		base = base[:idx]
	}
	if len(base) == 0 {
		return nil, false
	}
	out := make([]int, nMora)
	for i := 0; i < nMora; i++ {
		c := base[len(base)-1]
		if i < len(base) {
			c = base[i]
		}
		if c == 'H' {
			out[i] = 2
		} else {
			out[i] = 1
		}
	}
	return out, true
}

func parseFirstAType(aType string) (int, bool) {
	if aType == "" || aType == "*" {
		return 0, false
	}
	part := aType
	if idx := strings.IndexByte(part, ','); idx >= 0 {
		part = part[:idx]
	}
	v, err := strconv.Atoi(strings.TrimSpace(part))
	if err != nil {
		return 0, false
	}
	return v, true
}

func lookupFCRule(aConType, prevPOS1 string) string {
	if aConType == "" || aConType == "*" {
		return ""
	}
	parts := strings.Split(aConType, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if idx := strings.IndexByte(p, '%'); idx >= 0 {
			if p[:idx] == prevPOS1 {
				return p[idx+1:]
			}
		} else if len(parts) == 1 {
			return p
		}
	}
	return ""
}

func applyATypeMod(a, m int, aModType string) int {
	if aModType == "" || aModType == "*" {
		return a
	}
	for _, p := range strings.Split(aModType, ",") {
		p = strings.TrimSpace(p)
		if len(p) < 2 || p[0] != 'M' {
			continue
		}
		at := strings.IndexByte(p, '@')
		if at < 0 {
			continue
		}
		code := p[:at]
		k, err := strconv.Atoi(p[at+1:])
		if err != nil {
			continue
		}
		switch code {
		case "M1":
			if a > 0 {
				a = m - k
			}
		case "M2":
			if a == 0 {
				a = m - k
			}
		case "M4":
			if a > 0 {
				a += k
			}
		}
		if a < 0 {
			a = 0
		}
	}
	return a
}

// shouldChainAccentPhrase decides whether morpheme cur joins prev's accent phrase
// following standard UniDic / OpenJTalk phrase-boundary rules.
func shouldChainAccentPhrase(prev, cur Morpheme) bool {
	if prev.POS1 == "接頭辞" {
		return true
	}
	switch cur.POS1 {
	case "助詞", "助動詞", "接尾辞":
		return true
	case "動詞", "形容詞":
		if cur.POS2 == "非自立可能" && (prev.POS1 == "動詞" || prev.POS1 == "形容詞" || (prev.POS1 == "助詞" && prev.POS2 == "接続助詞")) {
			return true
		}
	case "名詞":
		if cur.POS2 == "数詞" && prev.POS1 == "名詞" && prev.POS2 == "数詞" {
			return true
		}
		if prev.POS1 == "名詞" && cur.POS1 == "名詞" && cur.AConType != "" && strings.HasPrefix(cur.AConType, "C") {
			// Only chain compound nouns when prev is not a single-mora unrelated noun or suffix
			if cur.POS2 == "普通名詞" && prev.POS2 == "普通名詞" && len([]rune(prev.Surface)) <= 2 && len([]rune(cur.Surface)) <= 2 {
				return true
			}
		}
	}
	return false
}

// combineAccent applies UniDic C/F/P sandhi rules to combine (a1, m1) + (a2, m2).
func combineAccent(a1, m1 int, prev Morpheme, a2, m2 int, hasA2 bool, cur Morpheme) int {
	if prev.POS1 == "接頭辞" {
		rule := prev.AConType
		switch {
		case strings.HasPrefix(rule, "P14"):
			if hasA2 && a2 > 0 {
				return m1 + a2
			}
			return a1
		case strings.HasPrefix(rule, "P13"):
			return a1
		case strings.HasPrefix(rule, "P1"):
			if !hasA2 || a2 == 0 || a2 == m2 {
				return 0
			}
			return m1 + a2
		case strings.HasPrefix(rule, "P2"), strings.HasPrefix(rule, "P4"):
			if !hasA2 || a2 == 0 || a2 == m2 {
				return m1 + 1
			}
			return m1 + a2
		case strings.HasPrefix(rule, "P6"):
			return 0
		default:
			if hasA2 && a2 > 0 {
				return m1 + a2
			}
			return 0
		}
	}
	rule := lookupFCRule(cur.AConType, prev.POS1)
	if rule == "" && cur.POS1 == "助動詞" {
		rule = lookupFCRule(cur.AConType, "動詞")
	}
	if strings.HasPrefix(rule, "F") {
		code := rule
		k1, k2 := 0, 0
		if at := strings.IndexByte(rule, '@'); at >= 0 {
			code = rule[:at]
			ks := strings.Split(rule[at+1:], ",")
			k1, _ = strconv.Atoi(ks[0])
			if len(ks) > 1 {
				k2, _ = strconv.Atoi(ks[1])
			}
		}
		var res int
		switch code {
		case "F1":
			res = a1
		case "F2":
			if a1 == 0 {
				res = m1 + k1
			} else {
				res = a1
			}
		case "F3":
			if a1 == 0 {
				res = 0
			} else {
				res = m1 + k1
			}
		case "F4":
			res = m1 + k1
		case "F5":
			res = 0
		case "F6":
			if a1 == 0 {
				res = m1 + k1
			} else {
				res = m1 + k2
			}
		default:
			res = a1
		}
		if res < 0 {
			res = 0
		}
		return res
	}
	// Compound noun / suffix rules C1..C5
	switch {
	case strings.HasPrefix(rule, "C1"):
		if hasA2 && a2 > 0 {
			return m1 + a2
		}
		return m1 + 1
	case strings.HasPrefix(rule, "C2"):
		return m1 + 1
	case strings.HasPrefix(rule, "C3"):
		return m1
	case strings.HasPrefix(rule, "C4"):
		return 0
	case strings.HasPrefix(rule, "C5"):
		return a1
	}
	if cur.POS1 == "助詞" || cur.POS1 == "助動詞" || cur.POS1 == "接尾辞" {
		return a1
	}
	if hasA2 && a2 > 0 {
		return m1 + a2
	}
	return a1
}

// accentNucleusToLH converts accent nucleus a (0=heiban, 1=atamadaka, >=2=nakadaka/odaka)
// over nMora moras into per-mora codes (1='L', 2='H').
func accentNucleusToLH(a, nMora int) []int {
	out := make([]int, nMora)
	if nMora == 0 {
		return out
	}
	if nMora == 1 {
		if a == 1 {
			out[0] = 2
		} else {
			out[0] = 1
		}
		return out
	}
	if a == 0 {
		out[0] = 1
		for i := 1; i < nMora; i++ {
			out[i] = 2
		}
		return out
	}
	if a == 1 {
		out[0] = 2
		for i := 1; i < nMora; i++ {
			out[i] = 1
		}
		return out
	}
	out[0] = 1
	for i := 1; i < nMora; i++ {
		if i < a {
			out[i] = 2
		} else {
			out[i] = 1
		}
	}
	return out
}

// AnalyzedUtterance holds the exact inputs needed by LangModel, IntonationModel,
// Acc2IntModel, and AcousticModel.
type AnalyzedUtterance struct {
	Morphemes   []Morpheme
	Tokens      []LMToken
	Phones      []PhoneFeat
	WordIdx     []int
	DictAcc     []int  // 0='_', 1='L', 2='H'
	ExplicitAcc []bool // true when user dictionary supplied explicit L/H accent
}

func isASCIIDigitRune(r rune) (byte, bool) {
	if r >= '0' && r <= '9' {
		return byte(r), true
	}
	if r >= '０' && r <= '９' {
		return byte('0' + (r - '０')), true
	}
	return 0, false
}

func intToKanji(ds string) string {
	return intToKanjiMode(ds, false)
}

func intToKanjiMode(ds string, zhZero bool) string {
	zeroWord := "ゼロ"
	kdig := []string{"〇", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
	if zhZero {
		zeroWord = "零"
		kdig[0] = "零"
	}
	if len(ds) > 1 && ds[0] == '0' {
		var b strings.Builder
		for i := 0; i < len(ds); i++ {
			if ds[i] == '0' {
				b.WriteString(zeroWord)
			} else {
				b.WriteString(kdig[ds[i]-'0'])
			}
		}
		return b.String()
	}
	v, err := strconv.ParseInt(ds, 10, 64)
	if err != nil || v > 999999999999 {
		var b strings.Builder
		for i := 0; i < len(ds); i++ {
			b.WriteString(kdig[ds[i]-'0'])
		}
		return b.String()
	}
	if v == 0 {
		return zeroWord
	}
	read4 := func(x int64) string {
		var b strings.Builder
		units := [4]struct {
			div int64
			sym string
		}{{1000, "千"}, {100, "百"}, {10, "十"}, {1, ""}}
		for _, u := range units {
			q := x / u.div
			x %= u.div
			if q == 0 {
				continue
			}
			if q > 1 || u.div == 1 {
				b.WriteString(kdig[q])
			}
			b.WriteString(u.sym)
		}
		return b.String()
	}
	var b strings.Builder
	if oku := v / 100000000; oku > 0 {
		b.WriteString(read4(oku) + "億")
		v %= 100000000
	}
	if man := v / 10000; man > 0 {
		b.WriteString(read4(man) + "万")
		v %= 10000
	}
	if v > 0 {
		b.WriteString(read4(v))
	}
	return b.String()
}

// normalizeJapaneseNumbers converts Arabic numeral runs (including fullwidth
// digits, comma separators like 1,000, and decimals like 3.14) into kanji
// numerals so UniDic natively handles Japanese counters and dates
// (e.g. 2026年12月6日 -> 二千二十六年十二月六日 -> ニセンニジューロクネン ジューニガツ ムイカ).
func normalizeJapaneseNumbers(s string) string {
	return normalizeJapaneseNumbersMode(s, false)
}

func normalizeJapaneseNumbersMode(s string, zhZero bool) string {
	rs := []rune(s)
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(rs); {
		if d0, ok := isASCIIDigitRune(rs[i]); ok {
			var intPart []byte
			intPart = append(intPart, d0)
			j := i + 1
			for j < len(rs) {
				if dj, ok := isASCIIDigitRune(rs[j]); ok {
					intPart = append(intPart, dj)
					j++
					continue
				}
				// Thousands comma: ,ddd
				if (rs[j] == ',' || rs[j] == '，') && j+3 < len(rs) {
					_, ok1 := isASCIIDigitRune(rs[j+1])
					_, ok2 := isASCIIDigitRune(rs[j+2])
					_, ok3 := isASCIIDigitRune(rs[j+3])
					if ok1 && ok2 && ok3 {
						j++
						continue
					}
				}
				break
			}
			b.WriteString(intToKanjiMode(string(intPart), zhZero))
			// Optional decimal point followed by digits
			if j+1 < len(rs) && (rs[j] == '.' || rs[j] == '．') {
				if _, ok := isASCIIDigitRune(rs[j+1]); ok {
					b.WriteString("点")
					j++
					kdig := []string{"ゼロ", "一", "二", "三", "四", "五", "六", "七", "八", "九"}
					if zhZero {
						kdig[0] = "零"
					}
					for j < len(rs) {
						if dj, ok := isASCIIDigitRune(rs[j]); ok {
							b.WriteString(kdig[dj-'0'])
							j++
						} else {
							break
						}
					}
				}
			}
			i = j
			continue
		}
		b.WriteRune(rs[i])
		i++
	}
	return b.String()
}

func isPureASCIILetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !isASCIILetterRune(r) {
			return false
		}
	}
	return true
}

func (fe *JapaneseFrontend) tokenizeChunkWithOptions(chunk string, opts SynthOptions) []Morpheme {
	if chunk == "" {
		return nil
	}
	chunk = normalizeJapaneseNumbersMode(chunk, opts.ZhApprox)
	if opts.ZhApprox {
		return fe.tokenizeChineseApprox(chunk, opts)
	}
	return fe.tokenizeForeignAware(chunk, opts.EnglishKatakana, opts.RussianKatakana)
}

func (fe *JapaneseFrontend) tokenizeForeignAware(text string, enKata, ruKata bool) []Morpheme {
	morphs := fe.Tokenize(text)
	if (!enKata && !ruKata) || len(morphs) == 0 {
		return morphs
	}
	out := make([]Morpheme, 0, len(morphs))
	for i := 0; i < len(morphs); {
		if enKata && !morphs[i].FromUserDict && isPureASCIILetters(morphs[i].Surface) {
			j := i + 1
			var sb strings.Builder
			sb.WriteString(morphs[i].Surface)
			for j < len(morphs) && !morphs[j].FromUserDict && isPureASCIILetters(morphs[j].Surface) {
				sb.WriteString(morphs[j].Surface)
				j++
			}
			word := sb.String()
			pron := ""
			low := strings.ToLower(normalizeFullwidthASCII(word))
			if k, ok := commonEnKata[low]; ok {
				pron = k
			} else if j == i+1 && !morphs[i].IsUnk && morphs[i].Pron != "" &&
				!isAllUpperASCII(normalizeFullwidthASCII(word)) &&
				morphs[i].Pron != asciiSpell(normalizeFullwidthASCII(word)) {
				// Preserve genuine UniDic ASCII readings such as cm -> センチメートル.
				pron = morphs[i].Pron
			} else {
				pron = englishWordToKatakana(word)
			}
			out = append(out, Morpheme{
				Surface: word,
				POS1:    "名詞",
				POS2:    "普通名詞",
				Pron:    pron,
			})
			i = j
			continue
		}
		if ruKata && !morphs[i].FromUserDict && isRussianWordMorph(morphs[i].Surface) {
			j := i + 1
			var sb strings.Builder
			sb.WriteString(morphs[i].Surface)
			for j < len(morphs) && !morphs[j].FromUserDict &&
				(isRussianWordMorph(morphs[j].Surface) || isCombiningAcuteOnly(morphs[j].Surface)) {
				sb.WriteString(morphs[j].Surface)
				j++
			}
			word := sb.String()
			out = append(out, Morpheme{
				Surface: word,
				POS1:    "名詞",
				POS2:    "普通名詞",
				Pron:    russianWordToKatakana(word),
			})
			i = j
			continue
		}
		out = append(out, morphs[i])
		i++
	}
	return out
}

// Analyze tokenizes Japanese text using strict MeCab defaults (no EN/ZH rewriting
// or CSV user dictionary), preserving deterministic reference parity.
func (fe *JapaneseFrontend) Analyze(text string, pe *PhoneEncoder) (*AnalyzedUtterance, error) {
	return fe.AnalyzeWithOptions(text, pe, nil, SynthOptions{})
}

// AnalyzeWithOptions tokenizes text with optional custom user_dict.csv,
// Simplified Chinese -> Japanese kanji normalization, English -> katakana G2P,
// and approximate Mandarin -> katakana readings (--zh-approx).
func (fe *JapaneseFrontend) AnalyzeWithOptions(text string, pe *PhoneEncoder, ud *UserDict, opts SynthOptions) (*AnalyzedUtterance, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("frontend: empty text")
	}
	var morphs []Morpheme
	hasRubyOrEsc := strings.ContainsAny(text, "{}\\")
	if hasRubyOrEsc || (ud != nil && len(ud.Entries) > 0) {
		segStart := 0
		for pos := 0; pos < len(text); {
			if hasRubyOrEsc && text[pos] == '\\' && pos+1 < len(text) && (text[pos+1] == '{' || text[pos+1] == '}') {
				if pos > segStart {
					morphs = append(morphs, fe.tokenizeChunkWithOptions(text[segStart:pos], opts)...)
				}
				morphs = append(morphs, fe.tokenizeChunkWithOptions(text[pos+1:pos+2], opts)...)
				pos += 2
				segStart = pos
				continue
			}
			if hasRubyOrEsc && text[pos] == '{' {
				if m, mlen, ok := matchInlineRuby(text, pos); ok {
					if pos > segStart {
						morphs = append(morphs, fe.tokenizeChunkWithOptions(text[segStart:pos], opts)...)
					}
					morphs = append(morphs, m)
					pos += mlen
					segStart = pos
					continue
				}
			}
			if e, mlen, ok := ud.matchAtMode(text, pos, opts.ZhApprox); ok {
				if pos > segStart {
					morphs = append(morphs, fe.tokenizeChunkWithOptions(text[segStart:pos], opts)...)
				}
				morphs = append(morphs, Morpheme{
					Surface:      text[pos : pos+mlen],
					POS1:         e.POS1,
					POS2:         "普通名詞",
					Pron:         e.Pron,
					AType:        e.Accent,
					FromUserDict: true,
				})
				pos += mlen
				segStart = pos
				continue
			}
			_, sz := utf8.DecodeRuneInString(text[pos:])
			if sz <= 0 {
				sz = 1
			}
			pos += sz
		}
		if segStart < len(text) {
			morphs = append(morphs, fe.tokenizeChunkWithOptions(text[segStart:], opts)...)
		}
	} else {
		morphs = fe.tokenizeChunkWithOptions(text, opts)
	}

	type wordUnit struct {
		morph    Morpheme
		isPause  bool
		moras    []moraPhones
		explicit []int // non-nil when user dic specified L/H (or integer accent) explicitly
	}
	var units []wordUnit
	prevVowel := ""
	for _, m := range morphs {
		if isPausePunct(m) {
			if m.Surface == "\n" && len(units) > 0 && units[len(units)-1].isPause {
				continue
			}
			units = append(units, wordUnit{morph: m, isPause: true})
			prevVowel = ""
			continue
		}
		if isSilentPunct(m) {
			continue
		}
		pron := m.Pron
		if pron == "" {
			pron = fallbackPron(m.Surface)
		}
		if pron == "" {
			continue
		}
		ms, lv := katakanaToMoras(pron, prevVowel)
		if len(ms) == 0 {
			continue
		}
		prevVowel = lv
		exp, _ := parseExplicitLH(m.AType, len(ms))
		if exp == nil && m.FromUserDict && m.AType != "" {
			if a, ok := parseFirstAType(m.AType); ok {
				exp = accentNucleusToLH(a, len(ms))
			}
		}
		units = append(units, wordUnit{morph: m, moras: ms, explicit: exp})
	}
	if len(units) == 0 {
		return nil, fmt.Errorf("frontend: no pronounceable tokens in %q", text)
	}

	// Compute per-unit per-mora L/H accents via UniDic accent phrase sandhi.
	unitLH := make([][]int, len(units))
	for i := 0; i < len(units); {
		u := units[i]
		if u.isPause {
			i++
			continue
		}
		if u.explicit != nil {
			unitLH[i] = u.explicit
			i++
			continue
		}
		// Grow accent phrase [i .. j).
		j := i + 1
		for j < len(units) && !units[j].isPause && units[j].explicit == nil &&
			shouldChainAccentPhrase(units[j-1].morph, units[j].morph) {
			j++
		}
		a, _ := parseFirstAType(units[i].morph.AType)
		mTot := len(units[i].moras)
		a = applyATypeMod(a, mTot, units[i].morph.AModType)
		for k := i + 1; k < j; k++ {
			ak, hasAk := parseFirstAType(units[k].morph.AType)
			mk := len(units[k].moras)
			if hasAk {
				ak = applyATypeMod(ak, mk, units[k].morph.AModType)
			}
			a = combineAccent(a, mTot, units[k-1].morph, ak, mk, hasAk, units[k].morph)
			mTot += mk
		}
		// Japanese standard: cl/N/ー cannot bear an accent drop cleanly only when shifted,
		// keep a directly as UniDic gives (matches こんにちは=5 -> LHHHH, みなさん=2 -> LHLL).
		phraseLH := accentNucleusToLH(a, mTot)
		off := 0
		for k := i; k < j; k++ {
			ml := len(units[k].moras)
			unitLH[k] = phraseLH[off : off+ml]
			off += ml
		}
		i = j
	}

	// Assemble <START> sil + word units + <END> sil.
	res := &AnalyzedUtterance{Morphemes: morphs}
	appendSil := func(spec int) error {
		wi := len(res.Tokens)
		res.Tokens = append(res.Tokens, LMToken{Special: spec})
		pf, err := pe.BuildJaPhone("sil", "補助記号", 0, true)
		if err != nil {
			return err
		}
		res.Phones = append(res.Phones, pf)
		res.WordIdx = append(res.WordIdx, wi)
		res.DictAcc = append(res.DictAcc, 0)
		res.ExplicitAcc = append(res.ExplicitAcc, false)
		return nil
	}
	if err := appendSil(LMTokStart); err != nil {
		return nil, err
	}
	for ui, u := range units {
		wi := len(res.Tokens)
		res.Tokens = append(res.Tokens, LMToken{Word: u.morph.Surface, Special: LMTokWord})
		if u.isPause {
			pf, err := pe.BuildJaPhone("pau", "補助記号", 0, true)
			if err != nil {
				return nil, err
			}
			res.Phones = append(res.Phones, pf)
			res.WordIdx = append(res.WordIdx, wi)
			res.DictAcc = append(res.DictAcc, 0)
			res.ExplicitAcc = append(res.ExplicitAcc, false)
			continue
		}
		first := true
		for mi, mp := range u.moras {
			lh := 1
			if mi < len(unitLH[ui]) {
				lh = unitLH[ui][mi]
			}
			for _, ph := range mp.phones {
				acc := 0
				if mp.hasAccent && (ph == "a" || ph == "i" || ph == "u" || ph == "e" || ph == "o" || ph == "N") {
					acc = lh
				}
				pf, err := pe.BuildJaPhone(ph, u.morph.POS1, acc, first)
				if err != nil {
					return nil, err
				}
				first = false
				res.Phones = append(res.Phones, pf)
				res.WordIdx = append(res.WordIdx, wi)
				res.DictAcc = append(res.DictAcc, acc)
				res.ExplicitAcc = append(res.ExplicitAcc, u.explicit != nil && acc != 0)
			}
		}
	}
	if err := appendSil(LMTokEnd); err != nil {
		return nil, err
	}
	return res, nil
}
