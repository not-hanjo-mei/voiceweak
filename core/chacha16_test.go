package syllafmt

import (
	"bytes"
	"testing"
)

// TestChaCha16MatchesEngine verifies block determinism and 64-byte seek alignment.
func TestChaCha16MatchesEngine(t *testing.T) {
	k := make([]byte, 32)
	nonce := make([]byte, 8)
	ks1 := Keystream(k, 0x01003412, nonce, 0x120, 32)
	ks2 := Keystream(k, 0x01003412, nonce, 0x120, 32)
	if !bytes.Equal(ks1, ks2) {
		t.Fatal("keystream not deterministic")
	}
	// same window reached from an earlier offset in the same block set
	ks3 := Keystream(k, 0x01003412, nonce, 0x100, 0x40)
	if !bytes.Equal(ks1, ks3[0x20:]) {
		t.Fatal("seek alignment broken")
	}
}
