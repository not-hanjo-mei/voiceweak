package syllafmt

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPureGoTTSBothVoicebanks(t *testing.T) {
	storage := ""
	dicDir, _, ok := LocateDicDir(storage)
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	_ = dicDir
	outDir := os.Getenv("VW_TTS_OUTDIR")

	// 1. Jashinchan (v1 quantized .dnni) via installed storage + English alias!
	jc, err := LoadVoice(storage, "Jashinchan")
	if err != nil {
		t.Fatalf("LoadVoice(Jashinchan): %v", err)
	}
	pcmDate, sr, err := jc.Synthesize("2026年12月6日、AIのテストです。", "", 100, 0)
	if err != nil {
		t.Fatalf("Jashinchan date: %v", err)
	}
	framesDate := len(pcmDate) / 240
	t.Logf("Jashinchan date: sr=%d samples=%d frames=%d (ref=926, diff=%+d)", sr, len(pcmDate), framesDate, framesDate-926)
	if framesDate < 800 || framesDate > 1050 {
		t.Fatalf("unexpected date frame count %d", framesDate)
	}
	if outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "tts_jc_date.wav"), WriteWavMono16(pcmDate, sr), 0o644)
	}

	// 2. Jashinchan emotion blend (happy=100) + speed/pitch flags.
	pcmHappy, sr, err := jc.Synthesize("やったー！すごく楽しいです！", "happy=100", 100, 0)
	if err != nil {
		t.Fatalf("Jashinchan happy: %v", err)
	}
	if len(pcmHappy) < 24000 {
		t.Fatalf("happy pcm too short: %d", len(pcmHappy))
	}
	if outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "tts_jc_happy.wav"), WriteWavMono16(pcmHappy, sr), 0o644)
	}

	pcmFast, sr, err := jc.Synthesize("こんにちは、みなさん。", "fun=60", 130, 150)
	if err != nil {
		t.Fatalf("Jashinchan fast/pitch: %v", err)
	}
	if len(pcmFast) < 12000 {
		t.Fatalf("fast pcm too short: %d", len(pcmFast))
	}
	if outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "tts_jc_fast.wav"), WriteWavMono16(pcmFast, sr), 0o644)
	}

	// 3. Kasane Teto (v2 float32 .dnni) via installed storage + English alias!
	teto, err := LoadVoice(storage, "Kasane Teto")
	if err != nil {
		t.Fatalf("LoadVoice(Kasane Teto): %v", err)
	}
	pcmTeto, sr, err := teto.Synthesize("こんにちは、みなさん。", "", 100, 0)
	if err != nil {
		t.Fatalf("Kasane Teto hello: %v", err)
	}
	framesTeto := len(pcmTeto) / 240
	t.Logf("Kasane Teto hello: sr=%d samples=%d frames=%d (ref=332, diff=%+d)", sr, len(pcmTeto), framesTeto, framesTeto-332)
	if framesTeto < 280 || framesTeto > 390 {
		t.Fatalf("unexpected Teto frame count %d (ref=332)", framesTeto)
	}
	if outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "tts_teto_hello.wav"), WriteWavMono16(pcmTeto, sr), 0o644)
	}

	pcmTetoIntro, sr, err := teto.Synthesize("重音テトです！よろしくね！", "teto-overactive=80", 100, 0)
	if err != nil {
		t.Fatalf("Kasane Teto intro: %v", err)
	}
	if outDir != "" {
		_ = os.WriteFile(filepath.Join(outDir, "tts_teto_intro.wav"), WriteWavMono16(pcmTetoIntro, sr), 0o644)
	}
}
