package gui

import (
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	syllafmt "voiceweak/core"
	"voiceweak/internal/gui/md3"
)

func savePNG(t *testing.T, path string, tt *ui.Tester) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatalf("encode %s: %v", path, err)
	}
}

func TestMD3PaletteExtractionAndSchemes(t *testing.T) {
	seed := ui.Hex("#D81B60")
	for _, style := range md3.AllPaletteStyles {
		l := md3.BuildScheme(seed, style.Style, false)
		d := md3.BuildScheme(seed, style.Style, true)
		if l.Surface == d.Surface {
			t.Errorf("style %s: light and dark surface must differ", style.Style)
		}
		if l.Primary == l.OnPrimary || d.Primary == d.OnPrimary {
			t.Errorf("style %s: primary and onPrimary must differ", style.Style)
		}
	}
}

func TestPlaybackSchedulesViewRebuilds(t *testing.T) {
	cfg := &syllafmt.Config{DefaultSpeed: 100, Language: "en"}
	app := newApp(cfg, detectAndRegisterFont())
	snd := audio.NewSound(48000, 1, make([]float32, 48000*2))
	pl := snd.NewPlayer()
	defer pl.Close()
	app.activeTake = &synthTake{
		ID: 1, Text: "test", VoiceName: "test",
		SampleRate: 48000, Duration: 2 * time.Second,
		Sound: snd, Peaks: []float32{0.2, 0.8, 0.5, 0.3},
	}
	app.player = pl
	app.userPaused = true

	builds := 0
	wrapped := func(c *ui.Context) {
		builds++
		app.view(c)
	}
	tt := ui.NewTester(wrapped, 960, 620)
	tt.Advance(400 * time.Millisecond)
	base := builds

	// Simulate active playback drain window without opening host audio output.
	app.userPaused = false
	app.playing = true
	app.drainingUntil = time.Now().Add(time.Second)
	tt.Frame()
	tt.Advance(160 * time.Millisecond)
	if builds-base < 5 {
		t.Fatalf("expected periodic view rebuilds while playing (~40 Hz), got %d extra builds", builds-base)
	}

	app.stopTake()
	tt.Frame()
	tt.Advance(400 * time.Millisecond)
	afterStop := builds
	tt.Advance(200 * time.Millisecond)
	if builds != afterStop {
		t.Fatalf("expected 0 view rebuilds after stopping, got %d", builds-afterStop)
	}
}

func TestMD3GUINavigationAndSnapshots(t *testing.T) {
	cfg := &syllafmt.Config{
		VoicesDir:    "../..",
		UserDic:      filepath.Join(t.TempDir(), "user_dict.csv"),
		DefaultSpeed: 100,
		Language:     "en",
	}
	app := newApp(cfg, detectAndRegisterFont())
	app.dictRows = []dictRow{
		{Surface: "voiceweak", Reading: "ボイスウィーク", Accent: "4", POS: "名詞"},
		{Surface: "重音テト", Reading: "カサネテト", Accent: "LHHHH", POS: "名詞"},
		{Surface: "OpenAI", Reading: "オープンエーアイ", Accent: "0", POS: "名詞"},
	}

	peaks := make([]float32, 56)
	for i := range peaks {
		x := float64(i) / float64(len(peaks))
		env := math.Sin(x*math.Pi) * (0.45 + 0.55*math.Abs(math.Sin(x*19.0)))
		peaks[i] = float32(math.Max(0.08, math.Min(1.0, env)))
	}
	vName := "重音テト"
	vAlias := "Kasane Teto"
	if len(app.voices) > 0 {
		for i, v := range app.voices {
			if v.Info.Name == "重音テト" {
				app.selectVoice(i)
				break
			}
		}
		vName = app.currentVoice().Info.Name
		vAlias = displayAlias(app.currentVoice().Info)
	}
	tk1 := &synthTake{
		ID: 1, Text: "この番組はご覧のスポンサーの提供でお送りします。",
		VoiceName: vName, VoiceAlias: vAlias, Emotion: "teto-sweet=65",
		Speed: 100, Pitch: 0, Format: "flac", SampleRate: 48000,
		Peaks: peaks, Duration: 4200 * time.Millisecond,
	}
	tk2 := &synthTake{
		ID: 2, Text: "Hello world, this is voiceweak!",
		VoiceName: "邪神ちゃん", VoiceAlias: "Jashinchan", Emotion: "happy=80",
		Speed: 108, Pitch: 25, Format: "wav", SampleRate: 48000,
		Peaks: peaks, Duration: 2800 * time.Millisecond,
	}
	app.takes = []*synthTake{tk1, tk2}
	app.activeTake = tk1
	app.seekFrac = 0.42
	app.statusText = "Ready · 4.20s audio in 1.12s"
	if _, ok := app.emotionVals["teto-sweet"]; ok {
		app.emotionVals["teto-sweet"] = 65
		app.emotionVals["teto-powerful"] = 25
	}

	tt := ui.NewTester(app.view, 1180, 760)
	tt.Advance(400 * time.Millisecond)

	if !tt.HasText("Voicebanks") || !tt.HasText("Synthesize") {
		t.Fatalf("studio view missing expected labels; got %q", tt.Texts())
	}

	snapDir := os.Getenv("VOICEWEAK_GUI_SNAP_DIR")
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "01_studio_light_teto.png"), tt)
		app.wavyBar = false
		app.themeMode = md3.ModeDark
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "02_studio_dark_teto.png"), tt)

		app.themeMode = md3.ModeLight
		app.wavyBar = true
		for i, v := range app.voices {
			if v.Info.Name == "邪神ちゃん" {
				app.selectVoice(i)
				if _, ok := app.emotionVals["happy"]; ok {
					app.emotionVals["happy"] = 80
					app.emotionVals["fun"] = 35
				}
				break
			}
		}
		tt.Frame()
		tt.Advance(400 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "03_studio_light_jashin.png"), tt)

		for i, v := range app.voices {
			if v.Info.Name == "重音テト" {
				app.selectVoice(i)
				break
			}
		}
		tt.Frame()
	}

	if err := tt.Click("Voices"); err != nil {
		t.Fatalf("click Voices: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("Standalone Voicebank & Dictionary Library") {
		t.Fatalf("Voices page not shown")
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "04_voices_light.png"), tt)
	}

	if err := tt.Click("Dict"); err != nil {
		t.Fatalf("click Dict: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("Custom Pronunciation Dictionary") {
		t.Fatalf("Dict page not shown")
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "05_dict_light.png"), tt)
	}

	if err := tt.Click("API"); err != nil {
		t.Fatalf("click API: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("OpenAI API") {
		t.Fatalf("API page not shown")
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "06_api_light.png"), tt)
	}

	if err := tt.Click("Settings"); err != nil {
		t.Fatalf("click Settings: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	if !tt.HasText("Appearance") || !tt.HasText("Expressive") {
		t.Fatalf("Settings page not shown")
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "07_settings_light.png"), tt)
	}

	if err := tt.Click("Dark"); err != nil {
		t.Fatalf("click Dark segment: %v", err)
	}
	tt.Advance(300 * time.Millisecond)
	if app.themeMode != md3.ModeDark {
		t.Fatalf("expected ModeDark, got %v", app.themeMode)
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "08_settings_dark.png"), tt)
		if err := tt.Click("简体中文"); err != nil {
			t.Fatalf("click 简体中文: %v", err)
		}
		app.themeMode = md3.ModeLight
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "09_settings_zh.png"), tt)
		app.page = pageStudio
		app.statusText = "就绪 · 4.20s 音频（耗时 1.12s）"
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "10_studio_zh.png"), tt)

		app.page = pageSettings
		tt.Frame()
		if err := tt.Click("日本語"); err != nil {
			t.Fatalf("click 日本語: %v", err)
		}
		app.page = pageStudio
		app.statusText = "完了 · 4.20秒（処理 1.12s）"
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "11_studio_ja.png"), tt)
	}
}

func TestMD3GUIMobileLayoutAndSnapshots(t *testing.T) {
	cfg := &syllafmt.Config{
		VoicesDir:    "../..",
		UserDic:      filepath.Join(t.TempDir(), "user_dict.csv"),
		DefaultSpeed: 100,
		Language:     "zh",
	}
	app := newApp(cfg, detectAndRegisterFont())
	app.dictRows = []dictRow{
		{Surface: "voiceweak", Reading: "ボイスウィーク", Accent: "4", POS: "名詞"},
		{Surface: "重音テト", Reading: "カサネテト", Accent: "LHHHH", POS: "名詞"},
	}
	peaks := make([]float32, 48)
	for i := range peaks {
		x := float64(i) / float64(len(peaks))
		peaks[i] = float32(math.Max(0.1, math.Min(1.0, math.Sin(x*math.Pi)*(0.45+0.55*math.Abs(math.Sin(x*17.0))))))
	}
	vName := "重音テト"
	if v := app.currentVoice(); v != nil {
		vName = v.Info.Name
	}
	tk1 := &synthTake{
		ID: 1, Text: "[sweet=80]こんにちは、voiceweak！",
		VoiceName: vName, Emotion: "teto-sweet=80",
		Speed: 100, Pitch: 0, Format: "wav", SampleRate: 48000,
		Peaks: peaks, Duration: 3400 * time.Millisecond,
	}
	app.takes = []*synthTake{tk1}
	app.activeTake = tk1
	app.seekFrac = 0.38
	app.statusText = "就绪 · 3.40s 音频"
	app.themeMode = md3.ModeDark

	tt := ui.NewTester(app.view, 390, 844)
	tt.Advance(350 * time.Millisecond)

	if !tt.HasText("合成") {
		t.Fatalf("mobile studio view missing expected label; got %q", tt.Texts())
	}

	snapDir := os.Getenv("VOICEWEAK_MOBILE_SNAP_DIR")
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "01_mobile_studio_dark_zh.png"), tt)
		app.themeMode = md3.ModeLight
		tt.Frame()
		tt.Advance(250 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "02_mobile_studio_light_zh.png"), tt)
		app.themeMode = md3.ModeDark
		tt.Frame()
	}

	// Switch to English so bottom-nav labels ("Voices", "Dict", "API", "Settings")
	// are distinct from in-page section headers during tt.Click testing.
	app.langPref = "en"
	tt.Frame()
	for _, tc := range []struct {
		tab, expect, snap string
	}{
		{"Voices", "Standalone Voicebank & Dictionary Library", "03_mobile_voices_dark.png"},
		{"Dict", "Custom Pronunciation Dictionary", "04_mobile_dict_dark.png"},
		{"API", "OpenAI API", "05_mobile_api_dark.png"},
		{"Settings", "Appearance", "06_mobile_settings_dark.png"},
	} {
		if err := tt.Click(tc.tab); err != nil {
			t.Fatalf("click bottom nav %q: %v", tc.tab, err)
		}
		tt.Advance(250 * time.Millisecond)
		if !tt.HasText(tc.expect) {
			t.Fatalf("tab %q did not show %q; texts=%q", tc.tab, tc.expect, tt.Texts())
		}
		if snapDir != "" {
			savePNG(t, filepath.Join(snapDir, tc.snap), tt)
		}
	}

	// Also verify Chinese bottom-nav tabs render cleanly on narrow 360dp phone width.
	app.langPref = "zh"
	app.page = pageDict
	ttNarrow := ui.NewTester(app.view, 360, 780)
	ttNarrow.Advance(250 * time.Millisecond)
	if !ttNarrow.HasText("自定义发音词典") {
		t.Fatalf("360dp dict missing expected header")
	}
	if snapDir != "" {
		savePNG(t, filepath.Join(snapDir, "07_mobile_360_dict_zh.png"), ttNarrow)
		app.page = pageSettings
		ttNarrow.Frame()
		ttNarrow.Advance(250 * time.Millisecond)
		savePNG(t, filepath.Join(snapDir, "08_mobile_360_settings_zh.png"), ttNarrow)
	}
}

func TestPruneRecentTakesBudget(t *testing.T) {
	mk := func(id, samples int) *synthTake {
		return &synthTake{ID: id, PCM: make([]float32, samples)}
	}
	// Each take holds 100 float32 samples (400 bytes); budget 1000 bytes keeps newest 2.
	raw := []*synthTake{mk(4, 100), mk(3, 100), mk(2, 100), mk(1, 100)}
	got := pruneRecentTakes(raw, 10, 1000)
	if len(got) != 2 || got[0].ID != 4 || got[1].ID != 3 {
		t.Fatalf("RAM pruning got %d takes (want [4 3])", len(got))
	}
	if raw[2] != nil || raw[3] != nil {
		t.Fatalf("evicted tail slots must be nilled for GC")
	}

	// Count cap still applies when total bytes are within budget.
	gotCount := pruneRecentTakes([]*synthTake{mk(3, 10), mk(2, 10), mk(1, 10)}, 2, 1<<20)
	if len(gotCount) != 2 || gotCount[0].ID != 3 || gotCount[1].ID != 2 {
		t.Fatalf("count pruning got %d takes (want [3 2])", len(gotCount))
	}

	// A single take exceeding maxBytes is still retained as the newest entry.
	huge := pruneRecentTakes([]*synthTake{mk(9, 1000), mk(8, 10)}, 10, 500)
	if len(huge) != 1 || huge[0].ID != 9 {
		t.Fatalf("newest oversized take must be retained, got %d", len(huge))
	}
}
