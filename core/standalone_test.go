package syllafmt

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestConfigLoadSaveAndEnv(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("VOICEWEAK_HOME", tmp)
	t.Setenv("VOICEWEAK_CONFIG", "")
	t.Setenv("VOICEWEAK_VOICES", "")
	t.Setenv("VOICEWEAK_DIC", "")
	t.Setenv("VOICEWEAK_USER_DIC", "")
	t.Setenv("VOICEWEAK_STORAGE", "")

	cfg, err := LoadConfig("")
	if err != nil {
		t.Fatalf("LoadConfig default: %v", err)
	}
	if !cfg.Portable {
		t.Fatalf("expected Portable=true when VOICEWEAK_HOME is set")
	}
	if cfg.VoicesDir != filepath.Join(tmp, "voices") {
		t.Fatalf("VoicesDir=%q want %q", cfg.VoicesDir, filepath.Join(tmp, "voices"))
	}
	if opts := cfg.SynthOptions(); !opts.EnglishKatakana || opts.ZhApprox {
		t.Fatalf("unexpected default SynthOptions: %+v", opts)
	}

	cfg.DefaultNarrator = "Jashinchan"
	cfg.DefaultFormat = "flac"
	cfg.DefaultSpeed = 115
	cfgPath := filepath.Join(tmp, "config.json")
	if err := SaveConfig(cfgPath, cfg); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}
	t.Setenv("VOICEWEAK_VOICES", filepath.Join(tmp, "custom_voices"))
	cfg2, err := LoadConfig(cfgPath)
	if err != nil {
		t.Fatalf("LoadConfig saved: %v", err)
	}
	if cfg2.DefaultNarrator != "Jashinchan" || cfg2.DefaultFormat != "flac" || cfg2.DefaultSpeed != 115 {
		t.Fatalf("round-trip mismatch: %+v", cfg2)
	}
	if cfg2.VoicesDir != filepath.Join(tmp, "custom_voices") {
		t.Fatalf("env override failed: VoicesDir=%q", cfg2.VoicesDir)
	}
}

func TestUserDictCSVAndEnZhHelpers(t *testing.T) {
	ud := ParseUserDictCSV(`
# comment
go,ゴーラング,1,名詞
MyApp,マイアプリ,LHHHH
テスト語,テストゴ,2
`)
	// ASCII word-boundary check: "go" matches standalone, NOT inside "good".
	if _, _, ok := ud.matchAt("good morning", 0); ok {
		t.Fatalf("ASCII entry 'go' must not match inside 'good'")
	}
	if e, n, ok := ud.matchAt("Use Go now", 4); !ok || n != 2 || e.Pron != "ゴーラング" {
		t.Fatalf("expected 'Go' match, got ok=%v n=%d e=%+v", ok, n, e)
	}
	if e, _, ok := ud.matchAt("myapp", 0); !ok || e.Pron != "マイアプリ" || e.Accent != "LHHHH" {
		t.Fatalf("case-insensitive match failed: ok=%v e=%+v", ok, e)
	}
	// Built-in fallback entries remain present:
	// - 重音テト / 重音Teto match in both JP and ZH modes (ASCII case-insensitive).
	// - Bare 重音 matches in JP mode, and is skipped in ZH mode so Mandarin 重音 -> zhong yin.
	if e, _, ok := ud.matchAt("重音テト", 0); !ok || e.Pron != "カサネテト" {
		t.Fatalf("expected builtin 重音テト->カサネテト, got ok=%v e=%+v", ok, e)
	}
	if e, _, ok := ud.matchAtMode("重音teto", 0, true); !ok || e.Pron != "カサネテト" {
		t.Fatalf("expected builtin 重音teto->カサネテト in ZH mode, got ok=%v e=%+v", ok, e)
	}
	if _, _, ok := ud.matchAtMode("重音Tetorisu", 0, true); ok {
		t.Fatalf("mixed entry 重音Teto must honor trailing ASCII word boundary")
	}
	if e, _, ok := ud.matchAt("重音さん", 0); !ok || e.Pron != "カサネ" {
		t.Fatalf("expected builtin 重音->カサネ in JP mode, got ok=%v e=%+v", ok, e)
	}
	if _, _, ok := ud.matchAtMode("重音", 0, true); ok {
		t.Fatalf("bare builtin 重音 must be skipped in ZH mode")
	}

	cases := map[string]string{
		"voiceweak": "ボイスウィーク",
		"VoiceWeak": "ボイスウィーク",
		"AI":        "エーアイ",
		"CLI":       "シーエルアイ",
		"OK":        "オーケー",
		"Hello":     "ハロー",
		"world":     "ワールド",
	}
	for in, want := range cases {
		if got := englishWordToKatakana(in); got != want {
			t.Errorf("englishWordToKatakana(%q) = %q, want %q", in, got, want)
		}
	}

	// Verify hanziToKatakana covers every Han char in sample Chinese phrase (incl. less common / traditional).
	for _, r := range "你好世界欢迎使用启用解决繁體測試" {
		if k, ok := hanziToKatakana(r); !ok || k == "" {
			t.Errorf("hanziToKatakana missing %c", r)
		}
	}
}

func TestPlainMatrixAndCSVSchemas(t *testing.T) {
	// Stock MeCab matrix.bin: u16 lsize=3, u16 rsize=2, cost(rc, lc) = mat[rc + lsize*lc].
	tmp := t.TempDir()
	lsize, rsize := 3, 2
	buf := make([]byte, 4+lsize*rsize*2)
	binary.LittleEndian.PutUint16(buf[0:2], uint16(lsize))
	binary.LittleEndian.PutUint16(buf[2:4], uint16(rsize))
	set := func(rc, lc int, v int16) {
		binary.LittleEndian.PutUint16(buf[4+(rc+lsize*lc)*2:], uint16(v))
	}
	set(0, 0, -123)
	set(2, 1, 4567)
	set(1, 0, -99)
	mp := filepath.Join(tmp, "matrix.bin")
	if err := os.WriteFile(mp, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	pm, err := loadPlainMatrix(mp)
	if err != nil {
		t.Fatal(err)
	}
	if pm.cost(0, 0) != -123 || pm.cost(2, 1) != 4567 || pm.cost(1, 0) != -99 {
		t.Fatalf("unexpected matrix costs: (0,0)=%d (2,1)=%d (1,0)=%d", pm.cost(0, 0), pm.cost(2, 1), pm.cost(1, 0))
	}
	if pm.cost(99, 0) != 0 || pm.cost(-1, 0) != 0 {
		t.Fatalf("out-of-bounds matrix cost should be 0")
	}

	// 7-col mecab_minimal
	var m1 Morpheme
	populateMorphemeFeatures([]string{"名詞", "普通名詞", "バングミ", "0", "C2", "*", "*"}, &m1)
	if m1.Pron != "バングミ" || m1.AType != "0" || m1.AConType != "C2" {
		t.Fatalf("7-col parse failed: %+v", m1)
	}
	// 17-col unidic-lite
	u17 := make([]string, 17)
	u17[0], u17[6], u17[9] = "名詞", "バングミ", "バングミ"
	var m2 Morpheme
	populateMorphemeFeatures(u17, &m2)
	if m2.Pron != "バングミ" {
		t.Fatalf("17-col parse failed: %+v", m2)
	}
	// 29-col full UniDic
	u29 := make([]string, 29)
	u29[0], u29[9], u29[23], u29[24], u29[25] = "名詞", "ニホン", "2", "C1", "M1"
	var m3 Morpheme
	populateMorphemeFeatures(u29, &m3)
	if m3.Pron != "ニホン" || m3.AType != "2" || m3.AConType != "C1" || m3.AModType != "M1" {
		t.Fatalf("29-col parse failed: %+v", m3)
	}
	// 9-col IPADIC
	var m4 Morpheme
	populateMorphemeFeatures([]string{"名詞", "一般", "*", "*", "*", "*", "番組", "バングミ", "バングミ"}, &m4)
	if m4.Pron != "バングミ" {
		t.Fatalf("9-col IPADIC parse failed: %+v", m4)
	}
}

func TestAudioEncodeFormatsRoundTrip(t *testing.T) {
	const sr = 48000
	// Mix silence (CONSTANT subframe), smooth sine (FIXED LPC), and tail block (<4096).
	pcm := make([]float32, 4096+5000+137)
	for i := 4096; i < 4096+5000; i++ {
		ph := 2 * math.Pi * 440.0 * float64(i) / sr
		pcm[i] = float32(0.5*math.Sin(ph) + 0.15*math.Sin(3*ph))
	}
	for i := 4096 + 5000; i < len(pcm); i++ {
		pcm[i] = float32(math.Sin(float64(i)*1.7) * 0.9)
	}

	wavData, wavCT, err := EncodeAudio(pcm, sr, "wav")
	if err != nil || wavCT != "audio/wav" || !bytes.HasPrefix(wavData, []byte("RIFF")) {
		t.Fatalf("wav encode failed: ct=%q len=%d err=%v", wavCT, len(wavData), err)
	}
	rawData, rawCT, err := EncodeAudio(pcm, sr, "pcm")
	if err != nil || rawCT != "audio/pcm" || len(rawData) != len(pcm)*2 {
		t.Fatalf("pcm encode failed: ct=%q len=%d err=%v", rawCT, len(rawData), err)
	}
	flacData, flacCT, err := EncodeAudio(pcm, sr, "flac")
	if err != nil || flacCT != "audio/flac" || !bytes.HasPrefix(flacData, []byte("fLaC")) {
		t.Fatalf("flac encode failed: ct=%q len=%d err=%v", flacCT, len(flacData), err)
	}
	if len(flacData) >= len(rawData) {
		t.Fatalf("expected FLAC compression (%d >= raw %d)", len(flacData), len(rawData))
	}
	// Edge case: tiny 7-sample FLAC (< 16 samples).
	tinyFlac, _, err := EncodeAudio(pcm[4100:4107], sr, "flac")
	if err != nil || !bytes.HasPrefix(tinyFlac, []byte("fLaC")) {
		t.Fatalf("tiny flac failed: %v", err)
	}

	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		// Verify lossless bit-for-bit FLAC decode matches raw PCM bytes verbatim!
		dec := exec.Command(ff, "-hide_banner", "-loglevel", "error", "-f", "flac", "-i", "pipe:0", "-f", "s16le", "-acodec", "pcm_s16le", "pipe:1")
		dec.Stdin = bytes.NewReader(flacData)
		var out, errBuf bytes.Buffer
		dec.Stdout = &out
		dec.Stderr = &errBuf
		if err := dec.Run(); err != nil {
			t.Fatalf("ffmpeg flac decode failed: %v (%s)", err, errBuf.String())
		}
		if !bytes.Equal(out.Bytes(), rawData) {
			t.Fatalf("FLAC round-trip mismatch: decoded %d bytes vs raw %d bytes", out.Len(), len(rawData))
		}
		t.Logf("FLAC lossless bit-exact verified: %d bytes (%.1f%% of raw %d bytes)",
			len(flacData), 100*float64(len(flacData))/float64(len(rawData)), len(rawData))

		// Verify lossy ffmpeg-backed formats.
		for _, f := range []string{"mp3", "opus", "aac"} {
			enc, ct, err := EncodeAudio(pcm, sr, f)
			if err != nil || len(enc) < 128 {
				t.Fatalf("format %s encode failed: ct=%q len=%d err=%v", f, ct, len(enc), err)
			}
			t.Logf("format %s ok: ct=%s len=%d bytes", f, ct, len(enc))
		}
	}
}

func TestInstallOVPKAndOpenAIServer(t *testing.T) {
	ovpk := filepath.Join("..", "邪神ちゃん.ovpk")
	if !pathExists(ovpk) {
		t.Skip("邪神ちゃん.ovpk not present in repo root")
	}
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}

	tmp := t.TempDir()
	voicesDir := filepath.Join(tmp, "voices")
	name, dst, err := InstallOVPKFile(ovpk, voicesDir)
	if err != nil {
		t.Fatalf("InstallOVPKFile: %v", err)
	}
	if name != "邪神ちゃん" || !pathExists(dst) {
		t.Fatalf("unexpected install result: name=%q dst=%q", name, dst)
	}

	vbs := ListVoicebanksWithDic(voicesDir, "", dicDir)
	found := false
	for _, v := range vbs {
		if v.Name == "邪神ちゃん" && v.Format == "ovpk" && len(v.Emotions) > 0 {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("installed voicebank not discovered properly: %+v", vbs)
	}

	cfg := &Config{
		VoicesDir:       voicesDir,
		DicDir:          dicDir,
		DefaultNarrator: "邪神ちゃん",
		DefaultSpeed:    100,
		EnglishKatakana: boolPtr(true),
	}
	srv := httptest.NewServer(NewOpenAIHandler(ServerConfig{
		APIKey:        "test-secret",
		DefaultFormat: "wav",
		Config:        cfg,
	}))
	defer srv.Close()

	// Unauthenticated /health succeeds.
	resp, err := http.Get(srv.URL + "/health")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /health: status=%v err=%v", resp, err)
	}
	resp.Body.Close()

	// Unauthenticated /v1/models returns 401.
	resp, err = http.Get(srv.URL + "/v1/models")
	if err != nil || resp.StatusCode != 401 {
		t.Fatalf("expected 401 without Bearer key, got %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// Authenticated /v1/audio/voices lists Jashinchan.
	req, _ := http.NewRequest("GET", srv.URL+"/v1/audio/voices", nil)
	req.Header.Set("Authorization", "Bearer test-secret")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("GET /v1/audio/voices failed: %v %v", resp.StatusCode, err)
	}
	var voicesResp struct {
		Voices []VoicebankInfo `json:"voices"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&voicesResp)
	resp.Body.Close()
	if len(voicesResp.Voices) == 0 {
		t.Fatalf("expected voices in /v1/audio/voices")
	}

	// Empty input -> 400 JSON OpenAI error.
	req, _ = http.NewRequest("POST", srv.URL+"/v1/audio/speech", strings.NewReader(`{"model":"tts-1","voice":"alloy","input":""}`))
	req.Header.Set("Authorization", "Bearer test-secret")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 on empty input, got %v err=%v", resp.StatusCode, err)
	}
	resp.Body.Close()

	// Real synthesis via OpenAI voice alias "alloy" + FLAC format + speed 1.1.
	payload := `{"model":"tts-1","voice":"alloy","input":"voiceweak","response_format":"flac","speed":1.1}`
	req, _ = http.NewRequest("POST", srv.URL+"/v1/audio/speech", strings.NewReader(payload))
	req.Header.Set("Authorization", "Bearer test-secret")
	req.Header.Set("Content-Type", "application/json")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST /v1/audio/speech: %v", err)
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body.String())
	}
	if ct := resp.Header.Get("Content-Type"); ct != "audio/flac" {
		t.Fatalf("Content-Type=%q want audio/flac", ct)
	}
	if !bytes.HasPrefix(body.Bytes(), []byte("fLaC")) || body.Len() < 4096 {
		t.Fatalf("unexpected FLAC response body len=%d", body.Len())
	}
	t.Logf("OpenAI API /v1/audio/speech flac ok: %d bytes, voice=%s", body.Len(), resp.Header.Get("X-Voiceweak-Voice"))
}

func TestInstallDicZipAndFromFiles(t *testing.T) {
	tmp := t.TempDir()
	zipPath := filepath.Join(tmp, "unidic.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entries := map[string]string{
		"__MACOSX/._sys.dic":         "junk",
		"dic/sys.dic":                "SYS",
		"dic/unk.dic":                "UNK",
		"dic/char.bin":               "CHAR",
		"dic/matrix.bin.400.usi":     "USI",
		"dic/matrix.bin.400.vhti":    "VHTI",
		"dic/dicrc":                  "DICRC",
		"dic/ignored_readme.txt":     "ignore",
	}
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	dstZip := filepath.Join(tmp, "out_zip")
	copied, err := InstallDicFiles(zipPath, dstZip)
	if err != nil {
		t.Fatalf("InstallDicFiles(zip): %v", err)
	}
	if len(copied) != 6 {
		t.Fatalf("copied=%v, want 6 files", copied)
	}
	if !isValidDicDir(dstZip) {
		t.Fatalf("extracted zip dir is not valid dic dir")
	}
	if pathExists(filepath.Join(dstZip, "ignored_readme.txt")) {
		t.Fatalf("unexpected non-dic file extracted")
	}

	// Incremental multi-file import (simulates mobile document picker).
	srcDir := filepath.Join(tmp, "picked")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, nm := range []string{"sys.dic", "unk.dic", "char.bin", "matrix.bin"} {
		if err := os.WriteFile(filepath.Join(srcDir, nm), []byte(nm), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dstMulti := filepath.Join(tmp, "out_multi")
	part, err := InstallDicFromFiles([]string{
		filepath.Join(srcDir, "sys.dic"),
		filepath.Join(srcDir, "unk.dic"),
	}, dstMulti)
	if err == nil || len(part) != 2 {
		t.Fatalf("expected partial error with 2 copied, got copied=%v err=%v", part, err)
	}
	part2, err := InstallDicFromFiles([]string{
		filepath.Join(srcDir, "char.bin"),
		filepath.Join(srcDir, "matrix.bin"),
	}, dstMulti)
	if err != nil || len(part2) != 2 {
		t.Fatalf("expected second pick to complete dict, got copied=%v err=%v", part2, err)
	}
	if !isValidDicDir(dstMulti) {
		t.Fatalf("multi-file dst is not valid dic dir")
	}
	cnt, sz := DicDirStats(dstMulti)
	if cnt != 4 || sz == 0 {
		t.Fatalf("DicDirStats=%d/%d, want 4/>0", cnt, sz)
	}
	// Unrelated file inside dstMulti must NOT be removed by RemoveDicFiles.
	keep := filepath.Join(dstMulti, "keep.txt")
	if err := os.WriteFile(keep, []byte("ok"), 0o644); err != nil {
		t.Fatal(err)
	}
	removed, err := RemoveDicFiles(dstMulti)
	if err != nil || removed != 4 {
		t.Fatalf("RemoveDicFiles=%d err=%v, want 4 nil", removed, err)
	}
	if !pathExists(keep) || isValidDicDir(dstMulti) {
		t.Fatalf("RemoveDicFiles either removed keep.txt or left dic valid")
	}

	// Safe OVPK removal refuses paths outside voicesDir.
	voicesDir := filepath.Join(tmp, "voices")
	outside := filepath.Join(tmp, "external.ovpk")
	inside := filepath.Join(voicesDir, "demo.ovpk")
	_ = os.MkdirAll(voicesDir, 0o755)
	_ = os.WriteFile(outside, []byte("x"), 0o644)
	_ = os.WriteFile(inside, []byte("y"), 0o644)
	if IsManagedOVPK(outside, voicesDir) {
		t.Fatalf("outside .ovpk should not be managed")
	}
	if err := RemoveOVPKFile(outside, voicesDir); err == nil || !pathExists(outside) {
		t.Fatalf("expected RemoveOVPKFile to refuse outside path, err=%v", err)
	}
	if err := RemoveOVPKFile(inside, voicesDir); err != nil || pathExists(inside) {
		t.Fatalf("RemoveOVPKFile(inside) failed: err=%v", err)
	}
}

func TestRegisterAudioEncoderHook(t *testing.T) {
	defer RegisterAudioEncoder([]string{"aac", "opus"}, nil)
	if HasCustomAudioEncoder("aac") {
		t.Fatalf("unexpected pre-registered custom encoder")
	}
	RegisterAudioEncoder([]string{"aac", "opus"}, func(pcm []byte, sr int, fmtName string) ([]byte, error) {
		if sr != 48000 || len(pcm) != 4 {
			t.Errorf("unexpected args sr=%d len=%d", sr, len(pcm))
		}
		return []byte("MOCK-" + fmtName), nil
	})
	if !HasCustomAudioEncoder("aac") || !CanEncodeFormat("opus") {
		t.Fatalf("expected custom encoders to report available")
	}
	if !HasFFmpeg() {
		out, ct, err := EncodeAudio([]float32{0.0, 0.5}, 48000, "aac")
		if err != nil || string(out) != "MOCK-aac" || ct != "audio/aac" {
			t.Fatalf("EncodeAudio custom: out=%q ct=%q err=%v", out, ct, err)
		}
	}
}

func TestWriteMP3Mono16RoundTrip(t *testing.T) {
	// Non-multiple of 1152 samples (0.52s @ 48 kHz sine tone @ 440 Hz).
	const sr = 48000
	n := 25000
	pcm := make([]float32, n)
	for i := range pcm {
		pcm[i] = 0.5 * float32(math.Sin(2*math.Pi*440*float64(i)/sr))
	}
	mp3Bytes, err := writeMP3Mono16(pcm, sr)
	if err != nil {
		t.Fatalf("writeMP3Mono16: %v", err)
	}
	// MPEG-1 Layer III frame sync: 0xFF 0xFB (or 0xFA with CRC).
	if len(mp3Bytes) < 4000 || mp3Bytes[0] != 0xFF || (mp3Bytes[1]&0xE0) != 0xE0 {
		t.Fatalf("invalid MP3 header len=%d head=%x", len(mp3Bytes), mp3Bytes[:min(4, len(mp3Bytes))])
	}
	if !CanEncodeFormat("mp3") {
		t.Fatalf("CanEncodeFormat(mp3) must be true even without ffmpeg")
	}
	if ff, err := exec.LookPath("ffmpeg"); err == nil {
		cmd := exec.Command(ff, "-v", "error", "-f", "mp3", "-i", "pipe:0", "-f", "s16le", "-ac", "1", "-ar", "48000", "pipe:1")
		cmd.Stdin = bytes.NewReader(mp3Bytes)
		decoded, derr := cmd.Output()
		if derr != nil {
			t.Fatalf("ffmpeg failed to decode pure-Go MP3: %v", derr)
		}
		gotSamples := len(decoded) / 2
		if gotSamples < n {
			t.Fatalf("decoded MP3 too short: got %d samples, want >= %d", gotSamples, n)
		}
		var sumSq float64
		for i := 2000; i < n-2000; i++ {
			v := float64(int16(binary.LittleEndian.Uint16(decoded[i*2:]))) / 32768.0
			sumSq += v * v
		}
		rms := math.Sqrt(sumSq / float64(n-4000))
		if rms < 0.28 || rms > 0.42 {
			t.Fatalf("decoded MP3 440Hz sine RMS=%.4f (expected ~0.353)", rms)
		}
	}
}

func TestLoadLangDisplayAliasesDynamic(t *testing.T) {
	// Without lang_en.txt, no hardcoded voicebank aliases are returned.
	emptyDir := t.TempDir()
	lookup, rev := loadLangDisplayAliases("", emptyDir)
	if len(lookup) != 0 || len(rev) != 0 {
		t.Fatalf("expected empty aliases without lang_en.txt, got lookup=%v rev=%v", lookup, rev)
	}

	// Synthetic lang_en.txt maps arbitrary voicebank names preserving display case
	// and folding spaces/hyphens for flexible query lookup.
	langFile := filepath.Join(emptyDir, "lang_en.txt")
	content := "\"テスト話者\"=\"Sample Speaker\"\n\"sn_テスト話者\"=\"Sample Speaker\"\n\"別話者\"=\"Alt-Voice\"\n"
	if err := os.WriteFile(langFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	lookup, rev = loadLangDisplayAliases("", emptyDir)
	for _, q := range []string{"Sample Speaker", "sample speaker", "samplespeaker", "sample-speaker"} {
		if got := normalizeNarratorQuery(q, lookup); got != "テスト話者" {
			t.Errorf("normalizeNarratorQuery(%q) = %q, want テスト話者", q, got)
		}
	}
	if got := normalizeNarratorQuery("altvoice", lookup); got != "別話者" {
		t.Errorf("normalizeNarratorQuery(altvoice) = %q, want 別話者", got)
	}
	if got := rev["テスト話者"]; len(got) != 1 || got[0] != "Sample Speaker" {
		t.Errorf("rev[テスト話者] = %v, want [Sample Speaker]", got)
	}

	// Generic extraction of ASCII speaker slug from .ovpk pack_names.entrance.
	slugCases := map[string]string{
		"20230217.dds.f32/Speaker/028-jashinchan/v103": "Jashinchan",
		"20240712.dds.float/Speaker/050-teto/v100":     "Teto",
		"prefix/Speaker/012-sample_voice/v100":         "Sample Voice",
		"prefix/speaker/demo-speaker/v1":               "Demo Speaker",
		"prefix/Speaker/099/v100":                      "",
		"prefix/tts/MultiSpeaker":                      "",
		"":                                             "",
	}
	for in, want := range slugCases {
		if got := parseEntranceSpeakerSlug(in); got != want {
			t.Errorf("parseEntranceSpeakerSlug(%q) = %q, want %q", in, got, want)
		}
	}
	merged := mergeAliases([]string{"Sample Full"}, []string{"sample-full", "Short"})
	if len(merged) != 2 || merged[0] != "Sample Full" || merged[1] != "Short" {
		t.Errorf("mergeAliases = %v, want [Sample Full Short]", merged)
	}
	if _, err := os.Stat("../邪神ちゃん.ovpk"); err == nil {
		if got := findOVPK("..", "", "jashinchan"); !strings.HasSuffix(got, "邪神ちゃん.ovpk") {
			t.Errorf("findOVPK by entrance slug 'jashinchan' = %q", got)
		}
	}
	if _, err := os.Stat("../重音テト.ovpk"); err == nil {
		if got := findOVPK("..", "", "teto"); !strings.HasSuffix(got, "重音テト.ovpk") {
			t.Errorf("findOVPK by entrance slug 'teto' = %q", got)
		}
	}
}
