package syllafmt

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
)

// Sylapack builds a local v2 zero-key .sylapack archive container.
type Sylapack struct {
	PackID  uint64
	PackVer uint32
	Name    string
	TableA  []string
	TableB  []string
	entries []entry
	key     []byte // 32-byte actual stream key
}

type entry struct {
	name string
	data []byte
}

const (
	magic     = "SYLAPACK"
	machineID = 2
)

// NewSylapack creates a builder with a random all-zero stream key
// (the verified prototype default).
func NewSylapack(packID uint64, packVer uint32, name string) *Sylapack {
	return &Sylapack{
		PackID:  packID,
		PackVer: packVer,
		Name:    name,
		key:     make([]byte, 32),
	}
}

// Add appends a named payload entry.
func (s *Sylapack) Add(name string, data []byte) *Sylapack {
	s.entries = append(s.entries, entry{name: name, data: data})
	return s
}

func (s *Sylapack) keystream(offset, length int) []byte {
	var idb [8]byte
	binary.LittleEndian.PutUint64(idb[:], s.PackID)
	base := uint64(binary.LittleEndian.Uint32(idb[0:4]))
	nonce := make([]byte, 8)
	copy(nonce, idb[4:])
	binary.LittleEndian.PutUint32(nonce[4:], s.PackVer)
	return Keystream(s.key, base, nonce, offset, length)
}
// helper bound to the builder via closure-free recomputation is wasteful;
// xorInto XORs src into dst using the builder's keystream at offset.
func (s *Sylapack) xorInto(dst []byte, src []byte, offset int) {
	ks := s.keystream(offset, len(src))
	for i := range src {
		dst[i] = src[i] ^ ks[i]
	}
}
// FileName returns the storage file name for a pack (sha256 of pack name).
func FileName(packName string) string {
	sum := sha256.Sum256([]byte(packName))
	return hex.EncodeToString(sum[:])
}

// EntranceComponent returns the idc "entrance_component" value for a pack.
func EntranceComponent(packName string) string { return FileName(packName) }

// Build assembles the full container.
func (s *Sylapack) Build() []byte {
	const payloadOff = 0x170
	blob := make([]byte, 0, 4096)

	put := func(data []byte) int {
		off := payloadOff + len(blob)
		blob = append(blob, data...)
		return off
	}
	align4 := func() {
		for len(blob)%4 != 0 {
			blob = append(blob, 0)
		}
	}

	nameOff := put([]byte(s.Name))

	putTable := func(strings []string) int {
		align4()
		base := put(make([]byte, 4*len(strings)+2*len(strings)))
		var offs []int
		for _, str := range strings {
			offs = append(offs, put([]byte(str)))
		}
		rec := make([]byte, 0, 6*len(strings))
		for _, o := range offs {
			var b [4]byte
			binary.LittleEndian.PutUint32(b[:], uint32(o))
			rec = append(rec, b[:]...)
		}
		for _, str := range strings {
			l := len([]byte(str))
			rec = append(rec, byte(l), byte(l>>8))
		}
		copy(blob[base-payloadOff:], rec)
		return base
	}

	tableAOff := putTable(s.TableA)
	tableBOff := putTable(s.TableB)

	align4()
	entriesOff := put(make([]byte, 0x10*len(s.entries)))
	var entryNameOffs []int
	for _, e := range s.entries {
		entryNameOffs = append(entryNameOffs, put([]byte(e.name)))
	}
	var entryDataOffs []int
	for _, e := range s.entries {
		// DNN tensor buffers require aligned memory: the engine's entry
		// fetcher takes a caller-specified modulus per entry ("vocoder.dnni"
		// requests 0x80; runtime-verified elf 0xa5fd66, "memory is not
		// aligned"). 128 covers every observed modulus (1/2/4/16/128).
		for len(blob)%128 != 0 {
			blob = append(blob, 0)
		}
		entryDataOffs = append(entryDataOffs, put(e.data))
	}
	rec := make([]byte, 0x10)
	for i, e := range s.entries {
		rec = rec[:0]
		var b4 [4]byte
		binary.LittleEndian.PutUint32(b4[:], uint32(entryNameOffs[i]))
		rec = append(rec, b4[:]...)
		l := len([]byte(e.name))
		rec = append(rec, byte(l), byte(l>>8), 1, 0)
		binary.LittleEndian.PutUint32(b4[:], uint32(entryDataOffs[i]))
		rec = append(rec, b4[:]...)
		binary.LittleEndian.PutUint32(b4[:], uint32(len(e.data)))
		rec = append(rec, b4[:]...)
		copy(blob[entriesOff-payloadOff+0x10*i:], rec)
	}

	// header tail fields (plaintext, then encrypted into [0x120..0x140))
	var fields [0x20]byte
	binary.LittleEndian.PutUint32(fields[0x00:], 0) // checksum slot
	binary.LittleEndian.PutUint32(fields[0x04:], uint32(nameOff))
	binary.LittleEndian.PutUint32(fields[0x08:], uint32(tableAOff))
	binary.LittleEndian.PutUint32(fields[0x0c:], uint32(tableBOff))
	binary.LittleEndian.PutUint32(fields[0x10:], uint32(entriesOff))
	nameLen := len([]byte(s.Name))
	binary.LittleEndian.PutUint32(fields[0x14:],
		uint32(nameLen)|(uint32(len(s.TableA))<<16))
	binary.LittleEndian.PutUint32(fields[0x18:],
		uint32(len(s.TableB))|(uint32(len(s.entries))<<16))
	binary.LittleEndian.PutUint32(fields[0x1c:], payloadOff)

	hdr := make([]byte, 0x140)
	binary.LittleEndian.PutUint64(hdr[0x00:], uint64(binary.LittleEndian.Uint64([]byte(magic))))
	binary.LittleEndian.PutUint32(hdr[0x08:], 2)
	binary.LittleEndian.PutUint64(hdr[0x0c:], s.PackID)
	binary.LittleEndian.PutUint32(hdr[0x14:], s.PackVer)
	binary.LittleEndian.PutUint32(hdr[0x118:], 0x140)
	hdr[0x11c] = 1 // one key-slot record (local zero-key storage)

	drm := make([]byte, 0x30)
	binary.LittleEndian.PutUint32(drm[0:], machineID)
	copy(drm[0x10:], s.key)

	// encrypt header tail
	enc := make([]byte, 0x20)
	s.xorInto(enc, fields[:], 0x120)
	copy(hdr[0x120:], enc)

	// encrypt payload
	for len(blob)%2 != 0 { // engine needs even file size
		blob = append(blob, 0)
	}
	encPayload := make([]byte, len(blob))
	s.xorInto(encPayload, blob, payloadOff)

	out := make([]byte, 0, 0x140+0x30+len(blob))
	out = append(out, hdr...)
	out = append(out, drm...)
	out = append(out, encPayload...)
	return out
}
