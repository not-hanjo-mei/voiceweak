// Package syllafmt — mecab.go: reader for the engine's "mecab_minimal"
// dictionaries (mecab_minimal format, DIC_VERSION 102).
//
// There is NO cipher: the stock MeCab magic is replaced by a size checksum,
//   magic = filesize ^ 0xef718f77          (verified: sys.dic, unk.dic)
// and the rest of the file is standard structure:
//
//	header (72 bytes): magic, version=102, type(0 sys/1 usr/2 unk),
//	  lexsize, lsize, rsize, dsize, tsize(=16·lexsize), fsize, dummy, charset[32]
//	u32 da_units[dsize/4]   double-array trie (darts), unit[0] == 1
//	Token[lexsize]          16 bytes: attr_left u16 @0, attr_right u16 @2,
//	                        flag u16 @4 (=1), wcost u16 @6, feature u32 @8, pad u32
//	features blob           NUL-separated UTF-8 strings, feature = byte offset
//
// Connection costs are SVD-compressed (dicrc: mattype=svds, svdpostfix=400):
//	  matrix.bin.400.usi  (RIGHT id space,  rsize ids): u16 dim, u16 rank(?),
//	  then per id: rank×i16 factors + 4-byte tail;  filesize == 4 + dim*804
//	  matrix.bin.400.vhti (LEFT id space, lsize ids) — same layout.
package syllafmt

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// DicMagicID is the fork's dictionary magic constant.
const DicMagicID = 0xef718f77

// DicToken is one lexicon entry.
type DicToken struct {
	AttrLeft  uint16 // left context id (left-id.def key)
	AttrRight uint16 // right context id (right-id.def key)
	Flag      uint16 // always 1 observed
	WCost     uint16 // word cost
	Feature   uint32 // byte offset into the features blob
}

// Dic is a parsed .dic file.
type Dic struct {
	Version  uint32
	Type     uint32 // 0 sys, 1 usr, 2 unk
	LexSize  uint32
	LSize    uint32 // left-id space (vhti rows)
	RSize    uint32 // right-id space (usi rows)
	Charset  string
	DA       []byte  // raw double-array units, u32 LE each
	Tokens   []DicToken
	Features []byte // NUL-separated feature strings
}

// OpenDic parses a mecab_minimal dictionary (sys.dic / unk.dic).
func OpenDic(data []byte) (*Dic, error) {
	if len(data) < 72 {
		return nil, errors.New("dic: too short")
	}
	magic := binary.LittleEndian.Uint32(data)
	if magic^DicMagicID != uint32(len(data)) {
		return nil, fmt.Errorf("dic: magic mismatch: %08x^%08x=%d != size %d",
			magic, DicMagicID, magic^DicMagicID, len(data))
	}
	d := &Dic{}
	d.Version = binary.LittleEndian.Uint32(data[4:])
	if d.Version != 102 {
		return nil, fmt.Errorf("dic: version %d != 102", d.Version)
	}
	d.Type = binary.LittleEndian.Uint32(data[8:])
	d.LexSize = binary.LittleEndian.Uint32(data[12:])
	d.LSize = binary.LittleEndian.Uint32(data[16:])
	d.RSize = binary.LittleEndian.Uint32(data[20:])
	dsize := int(binary.LittleEndian.Uint32(data[24:]))
	tsize := int(binary.LittleEndian.Uint32(data[28:]))
	fsize := int(binary.LittleEndian.Uint32(data[32:]))
	d.Charset = string(data[40:72][:indexZero(data[40:72])])
	if 72+dsize+tsize+fsize != len(data) {
		return nil, fmt.Errorf("dic: section sizes %d+%d+%d+%d != %d",
			72, dsize, tsize, fsize, len(data))
	}
	d.DA = data[72 : 72+dsize]
	tok := data[72+dsize : 72+dsize+tsize]
	d.Tokens = make([]DicToken, d.LexSize)
	for i := range d.Tokens {
		b := tok[i*16:]
		d.Tokens[i] = DicToken{
			AttrLeft:  binary.LittleEndian.Uint16(b),
			AttrRight: binary.LittleEndian.Uint16(b[2:]),
			Flag:      binary.LittleEndian.Uint16(b[4:]),
			WCost:     binary.LittleEndian.Uint16(b[6:]),
			Feature:   binary.LittleEndian.Uint32(b[8:]),
		}
	}
	d.Features = data[72+dsize+tsize:]
	return d, nil
}

// Feature returns token t's feature string (fields comma-separated:
// pos1,pos2,pron,aType,aConType,aModType,lid per dicrc).
func (d *Dic) Feature(t DicToken) string {
	off := int(t.Feature)
	end := off
	max := len(d.Features)
	for end < max && d.Features[end] != 0 {
		end++
	}
	return string(d.Features[off:end])
}

// SVDElement reads one factor of the SVD connection matrix
// (matrix.bin.400.usi / .vhti). Layout: u16 dim, u16 rank slot, then
// dim blocks of rank×i16 + 4B tail. rank is stored as the first data row's
// stride — we infer it from the file size: (size-4-dim*4) / (dim*2).
type SVDMat struct {
	Dim   int
	Rank  int
	Tails []uint32  // per-id 4-byte tail (observed 0 for usi, nonzero vhti)
	i16   []byte    // dim*rank*2 bytes
}

// OpenSVDMat parses matrix.bin.400.*.
func OpenSVDMat(data []byte) (*SVDMat, error) {
	if len(data) < 4 {
		return nil, errors.New("svm: too short")
	}
	dim := int(binary.LittleEndian.Uint16(data))
	// rank inferred: rest = dim*(rank*2 + 4)
	rest := len(data) - 4 - dim*4
	if rest <= 0 || rest%(dim*2) != 0 {
		return nil, fmt.Errorf("svm: cannot infer rank from size %d dim %d", len(data), dim)
	}
	rank := rest / (dim * 2)
	m := &SVDMat{Dim: dim, Rank: rank}
	m.i16 = data[4 : 4+dim*rank*2]
	m.Tails = make([]uint32, dim)
	base := 4 + dim*rank*2
	for i := 0; i < dim; i++ {
		m.Tails[i] = binary.LittleEndian.Uint32(data[base+i*4:])
	}
	return m, nil
}

// At returns the dot-product factor (id, k).
func (m *SVDMat) At(id, k int) int16 {
	return int16(binary.LittleEndian.Uint16(m.i16[(id*m.Rank+k)*2:]))
}

func indexZero(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return len(b)
}

// DicCost computes the connection cost between right-context rid and
// left-context lid via the two SVD factors (rank-400 dot product).
// Exact scaling semantics unknown (expected to combine with wcost during
// lattice search; calibrate against engine outputs).
func DicCost(usi, vhti *SVDMat, rid, lid int) int32 {
	rank := usi.Rank
	var acc int64
	u := usi.i16[(rid*rank)*2:]
	v := vhti.i16[(lid*rank)*2:]
	for k := 0; k < rank; k++ {
		acc += int64(int16(binary.LittleEndian.Uint16(u[k*2:]))) *
			int64(int16(binary.LittleEndian.Uint16(v[k*2:])))
	}
	return int32(acc >> 15) // scaling guess: calibrate
}

// FeatureFields splits a feature string into its 7 fields
// (dicrc: f[0] pos1, f[1] pos2, f[2] pron, f[3] aType, f[4] aConType,
// f[5] aModType, f[6] lid).
func FeatureFields(f string) []string {
	out := make([]string, 0, 7)
	cur := ""
	for _, r := range f {
		if r == ',' {
			out = append(out, cur)
			cur = ""
		} else {
			cur += string(r)
		}
	}
	out = append(out, cur)
	return out
}

// Pron returns f[2] (the katakana reading) of the feature.
func Pron(f string) string {
	fs := FeatureFields(f)
	if len(fs) > 2 {
		return fs[2]
	}
	return ""
}

// DAWalk performs one step of the dictionary's darts double-array trie:
// node transitions as next = unit[node] + byte, check semantics pending the
// variant detail (see engine/DIC.md). unit[0] == 1 is the root base
// (verified on unk.dic: +0xE3→228 U=0x32, +0xE4→229 U=0x2a, +0xE9→234
// U=0x76 — the live first-byte transfer table).
func (d *Dic) DAWalk(node int, c byte) (int, bool) {
	if node < 0 || (node+1)*4 > len(d.DA) {
		return 0, false
	}
	u := int(leU32Dic(d.DA[node*4:]))
	next := u + int(c)
	if next < 0 || (next+1)*4 > len(d.DA) {
		return 0, false
	}
	return next, true // check validation pending the variant pin
}

func leU32Dic(b []byte) uint32 {
	return uint32(b[0]) | uint32(b[1])<<8 | uint32(b[2])<<16 | uint32(b[3])<<24
}

// U returns the raw u32 at trie node index i.
func (d *Dic) U(i int) uint32 {
	if i < 0 || (i+1)*4 > len(d.DA) {
		return 0
	}
	return leU32Dic(d.DA[i*4:])
}
