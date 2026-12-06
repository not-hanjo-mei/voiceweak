package syllafmt

import (
	"encoding/binary"
)

// Seekable 16-round ChaCha stream function used for local pack storage.
const (
	// Constants occupy state words [2..5]: "TukuZaZaLoveMiku"
	constants = "TukuZaZaLoveMiku"
	// doubleRounds = 4 (i.e. 16 rounds, not the RFC 20)
	doubleRounds = 4
)

func rotl(v uint32, n uint) uint32 { return v<<n | v>>(32-n) }

func qr(s []uint32, a, b, c, d int) {
	s[a] += s[b]
	s[d] ^= s[a]
	s[d] = rotl(s[d], 16)
	s[c] += s[d]
	s[b] ^= s[c]
	s[b] = rotl(s[b], 12)
	s[a] += s[b]
	s[d] ^= s[a]
	s[d] = rotl(s[d], 8)
	s[c] += s[d]
	s[b] ^= s[c]
	s[b] = rotl(s[b], 7)
}

// block generates one 64-byte keystream block for the given
// (key, counter, nonce) and returns it as 64 bytes.
func block(key []byte, counter uint64, nonce []byte) []byte {
	var st, s [16]uint32
	st[0] = uint32(counter)
	st[1] = uint32(counter >> 32)
	const cs = "TukuZaZaLoveMiku"
	st[2] = binary.LittleEndian.Uint32([]byte(cs[0:4]))
	st[3] = binary.LittleEndian.Uint32([]byte(cs[4:8]))
	st[4] = binary.LittleEndian.Uint32([]byte(cs[8:12]))
	st[5] = binary.LittleEndian.Uint32([]byte(cs[12:16]))
	for i := 0; i < 8; i++ {
		st[6+i] = binary.LittleEndian.Uint32(key[i*4:])
	}
	st[14] = binary.LittleEndian.Uint32(nonce[0:4])
	st[15] = binary.LittleEndian.Uint32(nonce[4:8])
	s = st
	for i := 0; i < doubleRounds; i++ {
		qr(s[:], 0, 4, 8, 12)
		qr(s[:], 1, 5, 9, 13)
		qr(s[:], 2, 6, 10, 14)
		qr(s[:], 3, 7, 11, 15)
		qr(s[:], 0, 5, 10, 15)
		qr(s[:], 1, 6, 11, 12)
		qr(s[:], 2, 7, 8, 13)
		qr(s[:], 3, 4, 9, 14)
	}
	out := make([]byte, 64)
	for i := 0; i < 16; i++ {
		binary.LittleEndian.PutUint32(out[i*4:], s[i]+st[i])
	}
	return out
}

// Keystream returns keystream bytes for file range [offset, offset+len).
// The engine's block counter increments once per 64-byte aligned block
// from the requested window start (block granularity, seek-per-window).
func Keystream(key []byte, base uint64, nonce []byte, offset int, length int) []byte {
	out := make([]byte, 0, length)
	for o := offset &^ 63; len(out) < length; {
		ks := block(key, base+uint64(offset&^63)+uint64(o-(offset&^63))>>6, nonce)
		_ = ks
		o += 0
		break
	}
	// simpler exact form:
	out = out[:0]
	o := offset
	for len(out) < length {
		b := o &^ 63
		ks := block(key, base+uint64(b>>6), nonce)
		i := o - b
		n := 64 - i
		if n > length-len(out) {
			n = length - len(out)
		}
		out = append(out, ks[i:i+n]...)
		o += n
	}
	return out
}

// XorKeystream XORs data with the seekable keystream at the given offset.
func XorKeystream(key []byte, base uint64, nonce []byte, offset int, data []byte) {
	ks := Keystream(key, base, nonce, offset, len(data))
	for i := range data {
		data[i] ^= ks[i]
	}
}
