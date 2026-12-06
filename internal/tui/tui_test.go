package tui

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	syllafmt "voiceweak/core"
	"voiceweak/internal/i18n"
)

func TestTUINavigationI18nAndANSISnapshots(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)

	cfg := &syllafmt.Config{
		VoicesDir:    "../..",
		UserDic:      filepath.Join(t.TempDir(), "user_dict.csv"),
		DefaultSpeed: 100,
		Language:     "zh",
	}
	m := newModel(cfg)
	m.width = 122
	m.height = 34
	// Pick Kasane Teto first to showcase berry-rose palette.
	for i, v := range m.voices {
		if v.Name == "重音テト" {
			m.selectedVB = i
			m.resetEmotions()
			break
		}
	}
	if _, ok := m.emoVals["teto-sweet"]; ok {
		m.emoVals["teto-sweet"] = 65
		m.emoVals["teto-powerful"] = 25
	}
	m.dictRows = []dictRow{
		{Surface: "voiceweak", Reading: "ボイスウィーク", Accent: "4", POS: "名詞"},
		{Surface: "重音テト", Reading: "カサネテト", Accent: "LHHHH", POS: "名詞"},
		{Surface: "OpenAI", Reading: "オープンエーアイ", Accent: "0", POS: "名詞"},
	}

	peaks := make([]float32, 36)
	for i := range peaks {
		x := float64(i) / float64(len(peaks))
		peaks[i] = float32(math.Max(0.1, math.Sin(x*math.Pi)*(0.45+0.55*math.Abs(math.Sin(x*17)))))
	}
	tk1 := &synthTake{
		ID: 1, Text: "この番組はご覧のスポンサーの提供でお送りします。",
		VoiceName: "重音テト", Emotion: "teto-sweet=65",
		Speed: 100, Pitch: 0, Format: "flac", SampleRate: 48000,
		Peaks: peaks, Duration: 4200 * time.Millisecond,
	}
	tk2 := &synthTake{
		ID: 2, Text: "Hello world, this is voiceweak!",
		VoiceName: "邪神ちゃん", Emotion: "happy=80",
		Speed: 108, Pitch: 25, Format: "wav", SampleRate: 48000,
		Peaks: peaks, Duration: 2800 * time.Millisecond,
	}
	m.takes = []*synthTake{tk1, tk2}
	m.activeTake = tk1
	m.seekFrac = 0.44
	m.status = "就绪 · 4.20s 音频（耗时 1.12s）"

	outDir := os.Getenv("VOICEWEAK_TUI_SNAP_DIR")
	dump := func(name, content string) {
		if outDir == "" {
			return
		}
		_ = os.MkdirAll(outDir, 0o755)
		if err := os.WriteFile(filepath.Join(outDir, name), []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	// Verify Chinese Studio view.
	vZH := m.View()
	if !strings.Contains(vZH, "合成试听") || !strings.Contains(vZH, "甜美") {
		t.Fatalf("expected localized Chinese labels in Studio view")
	}
	dump("01_tui_studio_zh_teto.ansi", vZH)

	// Switch to 邪神ちゃん (emerald theme) + Japanese locale.
	for i, v := range m.voices {
		if v.Name == "邪神ちゃん" {
			m.selectedVB = i
			m.resetEmotions()
			m.emoVals["happy"] = 80
			m.emoVals["fun"] = 35
			break
		}
	}
	m.pane = paneExpr
	m.exprCursor = 4 // happy
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	m = nm.(model)
	if m.langPref != i18n.ZHT {
		t.Fatalf("expected ZHT after pressing L from ZH, got %q", m.langPref)
	}
	vZHT := m.View()
	if !strings.Contains(vZHT, "合成試聽") || !strings.Contains(vZHT, "開心") {
		t.Fatalf("expected localized Traditional Chinese labels in Studio view")
	}

	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	m = nm.(model)
	if m.langPref != i18n.JA {
		t.Fatalf("expected JA after pressing L from ZHT, got %q", m.langPref)
	}
	m.status = "完了 · 4.20秒（処理 1.12s）"
	vJA := m.View()
	if !strings.Contains(vJA, "合成・再生") || !strings.Contains(vJA, "うれしい") {
		t.Fatalf("expected localized Japanese labels in Studio view")
	}
	dump("02_tui_studio_ja_jashin.ansi", vJA)

	// Cycle to English -> Voices, Dict, API, Settings tabs.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'L'}})
	m = nm.(model)
	if m.langPref != i18n.EN {
		t.Fatalf("expected EN after pressing L from JA, got %q", m.langPref)
	}
	// Restore Teto rose for Dict/Settings snapshots.
	for i, v := range m.voices {
		if v.Name == "重音テト" {
			m.selectedVB = i
			m.resetEmotions()
			break
		}
	}
	m.langPref = i18n.ZH
	m.tab = tabVoices
	dump("03_tui_voices_zh.ansi", m.View())
	m.tab = tabDict
	dump("04_tui_dict_zh.ansi", m.View())
	m.tab = tabAPI
	dump("05_tui_api_zh.ansi", m.View())
	m.tab = tabSettings
	dump("06_tui_settings_zh.ansi", m.View())
	m.langPref = i18n.EN
	m.tab = tabStudio
	if !strings.Contains(m.View(), "Synthesize") {
		t.Fatalf("expected English Studio label")
	}

	// Verify zero leaked CSI private zone markers in scanned output.
	if strings.Contains(vZH, "z") && strings.Contains(vZH, "\x1b[1z") {
		t.Fatalf("leaked private zone marker in rendered output")
	}

	// --- Mouse click & drag tests ---
	m.langPref = i18n.ZH
	m.tab = tabStudio
	_ = m.View() // populate zones

	clickZone := func(key string) tea.Cmd {
		t.Helper()
		r, ok := m.zones.get(key)
		if !ok {
			t.Fatalf("zone %q not found", key)
		}
		cx := (r.x0 + r.x1) / 2
		cy := (r.y0 + r.y1) / 2
		nm, cmd := m.Update(tea.MouseMsg{X: cx, Y: cy, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		m = nm.(model)
		return cmd
	}

	// Click FLAC format chip.
	clickZone("fmt:flac")
	if m.format != "flac" {
		t.Fatalf("clicking fmt:flac got format=%q", m.format)
	}
	// Click & drag Speed slider to right edge (200%).
	sr, ok := m.zones.get("slider:0")
	if !ok {
		t.Fatalf("missing slider:0 zone")
	}
	nm, _ = m.Update(tea.MouseMsg{X: sr.x0, Y: sr.y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nm.(model)
	if m.speed != 50 {
		t.Fatalf("left-clicking slider:0 start got speed=%d, want 50", m.speed)
	}
	nm, _ = m.Update(tea.MouseMsg{X: sr.x1 - 1, Y: sr.y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m = nm.(model)
	if m.speed != 200 {
		t.Fatalf("dragging slider:0 end got speed=%d, want 200", m.speed)
	}
	nm, _ = m.Update(tea.MouseMsg{X: sr.x1 - 1, Y: sr.y0, Action: tea.MouseActionRelease})
	m = nm.(model)

	// Click waveform bar to seek near 75%.
	wr, ok := m.zones.get("player:wave")
	if !ok {
		t.Fatalf("missing player:wave zone")
	}
	seekX := wr.x0 + (wr.x1-wr.x0)*3/4
	nm, _ = m.Update(tea.MouseMsg{X: seekX, Y: wr.y0, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m = nm.(model)
	if m.seekFrac < 0.65 || m.seekFrac > 0.85 {
		t.Fatalf("waveform seek frac=%.2f out of expected range", m.seekFrac)
	}
	nm, _ = m.Update(tea.MouseMsg{Action: tea.MouseActionRelease})
	m = nm.(model)

	// Click script editor -> enters INSERT mode; click tab:4 -> exits INSERT & opens Settings.
	clickZone("studio:editor")
	if !m.editingText {
		t.Fatalf("clicking studio:editor should enter editingText mode")
	}
	clickZone("tab:4")
	if m.editingText || m.tab != tabSettings {
		t.Fatalf("clicking tab:4 got editing=%v tab=%v", m.editingText, m.tab)
	}

	// Click Traditional Chinese and Japanese language pills inside Settings.
	_ = m.View()
	clickZone("set:lang:2")
	if m.langPref != i18n.ZHT {
		t.Fatalf("clicking set:lang:2 got lang=%q, want zh-TW", m.langPref)
	}
	_ = m.View()
	clickZone("set:lang:3")
	if m.langPref != i18n.JA {
		t.Fatalf("clicking set:lang:3 got lang=%q, want ja", m.langPref)
	}
	prevRu := m.ruKatakana
	clickZone("set:tog:ru")
	if m.ruKatakana == prevRu {
		t.Fatalf("clicking set:tog:ru did not toggle ruKatakana")
	}
	prevZh := m.zhApprox
	clickZone("set:tog:zha")
	if m.zhApprox == prevZh {
		t.Fatalf("clicking set:tog:zha did not toggle zhApprox")
	}

	// --- Ctrl+C quit confirmation modal tests ---
	m.langPref = i18n.ZH
	m.dictDirty = true
	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = nm.(model)
	if !m.confirmQuit || cmd != nil {
		t.Fatalf("first Ctrl+C should open confirmQuit without quitting")
	}
	modalView := m.View()
	if !strings.Contains(modalView, "确认退出") || !strings.Contains(modalView, "user_dict.csv") {
		t.Fatalf("quit modal missing localized text or dirty warning")
	}
	dump("07_tui_quit_modal_zh.ansi", modalView)

	// Clicking Cancel dismisses modal without quitting.
	if cmd := clickZone("quit:cancel"); cmd != nil || m.confirmQuit {
		t.Fatalf("clicking quit:cancel should close modal without quitting")
	}

	// Pressing 'q' in normal mode opens the exact same quit confirmation modal.
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = nm.(model)
	if !m.confirmQuit || cmd != nil {
		t.Fatalf("first 'q' should open confirmQuit without quitting")
	}
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(model)
	if m.confirmQuit || cmd != nil {
		t.Fatalf("Esc should dismiss quit modal")
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = nm.(model)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	m = nm.(model)
	if cmd == nil {
		t.Fatalf("second 'q' should return tea.Quit cmd")
	}
	m.confirmQuit = false

	// Pressing Ctrl+C twice quits cleanly.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = nm.(model)
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	m = nm.(model)
	if cmd == nil {
		t.Fatalf("second Ctrl+C should return tea.Quit cmd")
	}
}

func assertNoUnsetBgCells(t *testing.T, label, frame string, wantW int) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	for y, ln := range lines {
		if w := lipgloss.Width(ln); w != wantW {
			t.Errorf("%s line %d: width=%d want %d", label, y, w, wantW)
		}
		hasBg := false
		col := 0
		for i := 0; i < len(ln); {
			if ln[i] == '\x1b' && i+1 < len(ln) && ln[i+1] == '[' {
				j := i + 2
				for j < len(ln) && ln[j] >= 0x20 && ln[j] <= 0x3F {
					j++
				}
				if j < len(ln) && ln[j] >= 0x40 && ln[j] <= 0x7E {
					if ln[j] == 'm' {
						hasBg = updateSGRBg(ln[i+2:j], hasBg)
					}
					i = j + 1
					continue
				}
			}
			if !hasBg {
				t.Fatalf("%s line %d col %d: visible byte %q emitted without explicit ANSI background", label, y, col, ln[i])
			}
			col++
			i++
		}
	}
}

func TestNoUnsetBackgroundLeak(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	cfg := &syllafmt.Config{
		VoicesDir:    "../..",
		UserDic:      filepath.Join(t.TempDir(), "user_dict.csv"),
		DefaultSpeed: 100,
		Language:     "en",
	}
	m := newModel(cfg)
	m.width = 110
	m.height = 32
	m.accentPref = "emerald"

	views := []struct {
		name  string
		setup func(*model)
	}{
		{"studio", func(m *model) { m.tab = tabStudio; m.editingText = false; m.confirmQuit = false }},
		{"studio-edit", func(m *model) { m.tab = tabStudio; m.editingText = true; m.scriptArea.Focus() }},
		{"voices", func(m *model) { m.tab = tabVoices; m.editingText = false; m.scriptArea.Blur() }},
		{"dict", func(m *model) { m.tab = tabDict; m.dictAdding = false }},
		{"dict-add", func(m *model) { m.tab = tabDict; m.dictAdding = true }},
		{"api", func(m *model) { m.tab = tabAPI; m.dictAdding = false }},
		{"settings", func(m *model) { m.tab = tabSettings }},
		{"quit-modal", func(m *model) { m.confirmQuit = true }},
	}
	dumpDir := os.Getenv("VOICEWEAK_TUI_BG_SNAP")
	for _, tc := range views {
		tc.setup(&m)
		out := m.View()
		assertNoUnsetBgCells(t, tc.name, out, m.width)
		if dumpDir != "" {
			_ = os.WriteFile(filepath.Join(dumpDir, tc.name+".ansi"), []byte(out), 0o644)
		}
	}
	// Also verify header gap and Voices alias sit on card bg (not outer bg or unset).
	m.confirmQuit = false
	m.tab = tabVoices
	vOut := m.View()
	wantCardBg := extractBgANSI(m.palette().card)
	if wantCardBg == "" || !strings.Contains(vOut, wantCardBg) {
		t.Fatalf("expected card TrueColor bg sequence %q in voices view", wantCardBg)
	}
	if strings.Contains(vOut, "Jashinchan") {
		idx := strings.Index(vOut, "Jashinchan")
		prefix := vOut[max(0, idx-48):idx]
		if !strings.Contains(prefix, wantCardBg) {
			t.Fatalf("alias Jashinchan did not receive card bg %q; prefix=%q", wantCardBg, prefix)
		}
	}
}

func TestSliderZoneMatchesActualColumn(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	cfg := &syllafmt.Config{
		VoicesDir:    "../..",
		UserDic:      filepath.Join(t.TempDir(), "user_dict.csv"),
		DefaultSpeed: 100,
		Language:     "zh",
	}
	m := newModel(cfg)
	m.width = 110
	m.height = 32
	m.tab = tabStudio
	_ = m.View()

	checkSlider := func(zoneID string) {
		t.Helper()
		r, ok := m.zones.get(zoneID)
		if !ok {
			t.Fatalf("missing zone %s", zoneID)
		}
		if r.x1 <= r.x0 || r.x1 > m.width {
			t.Fatalf("invalid zone %s rect: %+v (width=%d)", zoneID, r, m.width)
		}
		for x := r.x0; x < r.x1; x++ {
			act := tea.MouseActionMotion
			if x == r.x0 {
				act = tea.MouseActionPress
			}
			nm, _ := m.Update(tea.MouseMsg{X: x, Y: r.y0, Button: tea.MouseButtonLeft, Action: act})
			m = nm.(model)
			lines := strings.Split(m.View(), "\n")
			ln := lines[r.y0]
			thumbByte := strings.Index(ln, "┃")
			if thumbByte < 0 {
				t.Fatalf("%s x=%d: thumb ┃ not found on row %d", zoneID, x, r.y0)
			}
			actualCol := lipgloss.Width(ln[:thumbByte])
			if actualCol != x {
				t.Fatalf("%s drag x=%d: rendered thumb at col %d (zone=[%d,%d))", zoneID, x, actualCol, r.x0, r.x1)
			}
		}
		nm, _ := m.Update(tea.MouseMsg{Action: tea.MouseActionRelease})
		m = nm.(model)
	}
	checkSlider("slider:0")
	checkSlider("slider:1")
	if len(m.emoKeys) > 0 {
		checkSlider("slider:2")
	}
}

func TestPruneRecentTakesBudget(t *testing.T) {
	mk := func(id, samples int) *synthTake {
		return &synthTake{ID: id, PCM: make([]float32, samples)}
	}
	raw := []*synthTake{mk(4, 100), mk(3, 100), mk(2, 100), mk(1, 100)}
	got := pruneRecentTakes(raw, maxRecentTakes, 1000)
	if len(got) != 2 || got[0].ID != 4 || got[1].ID != 3 {
		t.Fatalf("RAM pruning got %d takes (want [4 3])", len(got))
	}
	if raw[2] != nil || raw[3] != nil {
		t.Fatalf("evicted tail slots must be nilled for GC")
	}
	huge := pruneRecentTakes([]*synthTake{mk(9, 1000), mk(8, 10)}, maxRecentTakes, 500)
	if len(huge) != 1 || huge[0].ID != 9 {
		t.Fatalf("newest oversized take must be retained, got %d", len(huge))
	}
}

func TestTUIAnimationsAdvanceAndSettle(t *testing.T) {
	p := palettes["rose-dark"]
	b0 := renderBusyBar(p, 12, 0)
	b3 := renderBusyBar(p, 12, 3)
	if b0 == b3 {
		t.Fatalf("expected busy shimmer bar to advance across ticks")
	}
	peaks := make([]float32, 24)
	for i := range peaks {
		peaks[i] = 0.45
	}
	wStaticA := renderWaveUnicode(p, peaks, 0.5, 20, false, 0)
	wStaticB := renderWaveUnicode(p, peaks, 0.5, 20, false, 5)
	if wStaticA != wStaticB {
		t.Fatalf("paused waveform should remain static across ticks")
	}
	wPlayA := renderWaveUnicode(p, peaks, 0.5, 20, true, 0)
	wPlayB := renderWaveUnicode(p, peaks, 0.5, 20, true, 3)
	if wPlayA == wPlayB {
		t.Fatalf("playing waveform should animate around playhead")
	}
	var m model
	m.busy = true
	m.flashTicks = 2
	nm, _ := m.Update(tickMsg{})
	m = nm.(model)
	if m.animTick != 1 || m.flashTicks != 1 {
		t.Fatalf("tickMsg state got animTick=%d flashTicks=%d (want 1, 1)", m.animTick, m.flashTicks)
	}
}
