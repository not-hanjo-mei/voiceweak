package syllafmt

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSayProducesAudio verifies pure-Go Say / SayGo end-to-end without exec-ing
// any external native executable. Skips silently when dictionary/voicebank
// assets are absent (e.g. CI without models).
func TestSayProducesAudio(t *testing.T) {
	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	if _, err := os.Stat(ovpk); err != nil {
		t.Skip("voicebank not present")
	}
	if _, _, ok := LocateDicDir(""); !ok {
		t.Skip("MeCab dictionary not present")
	}
	// Fresh install into a temp storage directory (tests zero-key pack roundtrip).
	vb, err := OpenVoicebank(ovpk)
	if err != nil {
		t.Fatalf("open voicebank: %v", err)
	}
	defer vb.Close()
	tmp := filepath.Join(t.TempDir(), "storage")
	if err := vb.Install(tmp); err != nil {
		t.Fatalf("install: %v", err)
	}
	out := filepath.Join(t.TempDir(), "test.wav")
	if err := Say(tmp, vb.JSON.Name, "こんにちは", "", out, 100, 0); err != nil {
		t.Fatalf("Say: %v", err)
	}
	fi, err := os.Stat(out)
	if err != nil || fi.Size() < 10000 {
		t.Fatalf("no real wav: %v %v", fi, err)
	}
}
