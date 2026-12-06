package syllafmt

import (
	"bytes"
	"encoding/binary"
	"testing"
)

// Reference consistency test for arbitrary offset keystream slices.
// The header-window keystream for pack_id=0x1234000100000000-style ids:
// base = low 32 bits of pack_id, nonce = pack_id bytes [4:8] + pack_ver.
func TestKeystreamVector(t *testing.T) {
	// zero key, pack_id low word 0x12340001? build as engine does:
	packID := uint64(0x12340001_00000000) // as stored at +0x0C little endian
	// base is the low u32 of the u64 LE pack_id:
	var idb [8]byte
	binary.LittleEndian.PutUint64(idb[:], packID)
	base := binary.LittleEndian.Uint32(idb[0:4])
	nonce := append(idb[4:8], []byte{103, 0, 0, 0}...) // pack_ver=103
	k := make([]byte, 32)
	got := Keystream(k, uint64(base), nonce, 0x120, 0x20)
	_ = got
	// cross-check consistency with per-block generation:
	b := 0x120 &^ 63
	want := block(k, uint64(base)+uint64(b>>6), nonce)[0x120-b:]
	if !bytes.Equal(got, want) {
		t.Fatalf("window mismatch: %x vs %x", got, want)
	}
}
