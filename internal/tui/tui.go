// Package tui implements voiceweak's Charm (bubbletea + bubbles + lipgloss)
// terminal interface with Material Design 3 inspired dynamic accent themes,
// multi-page navigation (Studio / Voices / Dict / API / Settings), live audio
// playback via mygo/audio, Unicode waveform visualization, and shared i18n.
package tui

import (
	"context"
	"fmt"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/egoist/mygo/audio"

	syllafmt "voiceweak/core"
	"voiceweak/internal/i18n"
)

type tabID int

const (
	tabStudio tabID = iota
	tabVoices
	tabDict
	tabAPI
	tabSettings
)

type studioPane int

const (
	paneVoices studioPane = iota
	paneScript
	paneExpr
	paneTakes
)

type tuiPalette struct {
	name       string
	bg         lipgloss.Color
	card       lipgloss.Color
	cardAlt    lipgloss.Color
	primary    lipgloss.Color
	onPrimary  lipgloss.Color
	primaryBg  lipgloss.Color
	secondary  lipgloss.Color
	secBg      lipgloss.Color
	tertiary   lipgloss.Color
	text       lipgloss.Color
	muted      lipgloss.Color
	border     lipgloss.Color
	borderAct  lipgloss.Color
	danger     lipgloss.Color
}

var accentKeys = []string{"auto", "rose", "emerald", "indigo", "amber", "teal"}

var palettes = map[string]tuiPalette{
	"rose": {
		name: "Rose", bg: "#171112", card: "#21191A", cardAlt: "#2B2123",
		primary: "#F49EA2", onPrimary: "#4A1519", primaryBg: "#5B252A",
		secondary: "#E6C1A6", secBg: "#422E21", tertiary: "#9FD6A8",
		text: "#F3E5E6", muted: "#B49C9E", border: "#443638", borderAct: "#F49EA2", danger: "#FFB4AB",
	},
	"emerald": {
		name: "Emerald", bg: "#111611", card: "#1A211A", cardAlt: "#222B22",
		primary: "#9AD97E", onPrimary: "#13380A", primaryBg: "#264F1B",
		secondary: "#9BD8C6", secBg: "#1F4238", tertiary: "#E6C87E",
		text: "#E4EDE3", muted: "#98AD98", border: "#334234", borderAct: "#9AD97E", danger: "#FFB4AB",
	},
	"indigo": {
		name: "Indigo", bg: "#121218", card: "#1B1B24", cardAlt: "#242430",
		primary: "#C2B5FF", onPrimary: "#281B64", primaryBg: "#3F3182",
		secondary: "#F0B6D0", secBg: "#49293A", tertiary: "#9CD8CC",
		text: "#E9E6F2", muted: "#A39EB5", border: "#393748", borderAct: "#C2B5FF", danger: "#FFB4AB",
	},
	"amber": {
		name: "Amber", bg: "#17140F", card: "#221D16", cardAlt: "#2C251C",
		primary: "#F5C26B", onPrimary: "#422A00", primaryBg: "#5D3E08",
		secondary: "#DFB8A0", secBg: "#432F23", tertiary: "#A8D69B",
		text: "#F2EAE0", muted: "#B3A492", border: "#453B2E", borderAct: "#F5C26B", danger: "#FFB4AB",
	},
	"teal": {
		name: "Teal", bg: "#0F1616", card: "#172122", cardAlt: "#1F2B2C",
		primary: "#7DDAD2", onPrimary: "#003734", primaryBg: "#144F4B",
		secondary: "#B3CCE8", secBg: "#25394E", tertiary: "#F0C48D",
		text: "#E1EDED", muted: "#92A8A8", border: "#2E4041", borderAct: "#7DDAD2", danger: "#FFB4AB",
	},
}

const (
	maxRecentTakes      = 16
	maxRecentTakesBytes = 128 << 20 // 128 MiB (~11.6 min at 48 kHz mono float32)
)

func takeMemBytes(tk *synthTake) int64 {
	if tk == nil {
		return 0
	}
	// audio.Sound aliases PCM samples without copying, so count PCM once.
	return int64(len(tk.PCM))*4 + int64(len(tk.Peaks))*4 + int64(len(tk.Text))
}

// pruneRecentTakes enforces both count and total RAM budgets on recent takes
// (ordered newest first), always keeping at least the newest entry and nil-ing
// evicted tail slots so PCM buffers are immediately eligible for GC.
func pruneRecentTakes(takes []*synthTake, maxCount int, maxBytes int64) []*synthTake {
	if len(takes) == 0 {
		return takes
	}
	if maxCount < 1 {
		maxCount = 1
	}
	var total int64
	keep := 0
	for i, tk := range takes {
		if i >= maxCount {
			break
		}
		sz := takeMemBytes(tk)
		if i > 0 && maxBytes > 0 && total+sz > maxBytes {
			break
		}
		total += sz
		keep = i + 1
	}
	for i := keep; i < len(takes); i++ {
		takes[i] = nil
	}
	return takes[:keep]
}

type synthTake struct {
	ID         int
	Text       string
	VoiceName  string
	Emotion    string
	Speed      int
	Pitch      int
	Format     string
	SampleRate int
	PCM        []float32
	Peaks      []float32
	Sound      *audio.Sound
	Duration   time.Duration
	Elapsed    time.Duration
}

type dictRow struct {
	Surface string
	Reading string
	Accent  string
	POS     string
}

type apiState struct {
	mu      sync.Mutex
	running bool
	srv     *http.Server
	logs    []string
}

func (s *apiState) appendLog(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	s.mu.Lock()
	s.logs = append([]string{time.Now().Format("15:04:05") + "  " + line}, s.logs...)
	if len(s.logs) > 30 {
		s.logs = s.logs[:30]
	}
	s.mu.Unlock()
}

func (s *apiState) snapshot() (bool, []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := append([]string(nil), s.logs...)
	return s.running, cp
}

type logWriterFunc func([]byte) (int, error)

func (f logWriterFunc) Write(p []byte) (int, error) { return f(p) }

type synthDoneMsg struct {
	take *synthTake
	err  error
}

type tickMsg time.Time

type model struct {
	cfg         *syllafmt.Config
	width       int
	height      int
	tab         tabID
	langPref    i18n.Lang
	accentPref  string
	hasFFmpeg   bool
	dicResolved string
	dicOK       bool

	// Voicebanks
	voices       []syllafmt.VoicebankInfo
	selectedVB   int
	voiceListIdx int

	// Studio
	pane        studioPane
	editingText bool
	editingOut  bool
	scriptArea  textarea.Model
	outInput    textinput.Model
	speed       int
	pitch       int
	emoKeys     []string
	emoVals     map[string]int
	exprCursor  int // 0=speed, 1=pitch, 2+=emoKeys[i-2]
	format      string
	enKatakana  bool
	ruKatakana  bool
	zhApprox    bool
	busy        bool
	spin        spinner.Model
	animTick    int
	flashTicks  int // brief highlight countdown after synthesis completes
	status      string
	statusErr   bool

	// Playback & history
	nextTakeID int
	takes      []*synthTake
	takeCursor int
	activeTake *synthTake
	player     *audio.Player
	volume     float64
	seekFrac   float64
	playing    bool

	// Dict editor
	dictRows   []dictRow
	dictCursor int
	dictAdding bool
	dictFocus  int
	dictInputs [4]textinput.Model
	dictDirty  bool
	dictMsg    string

	// Embedded OpenAI HTTP server
	apiAddr    string
	apiKey     string
	apiDefFmt  string
	apiEditing bool
	apiFocus   int
	apiInputs  [2]textinput.Model
	api        *apiState

	// Settings
	setCursor  int
	setDictIdx int // 0=EN, 1=RU, 2=ZH

	// Mouse hit zones & slider drag state
	zones        *zoneTracker
	draggingZone string

	// Exit confirmation modal (shared by q and Ctrl+C)
	confirmQuit bool
	quitFocus   int // 0 = Quit, 1 = Cancel
}

var formatsOrder = []string{"wav", "flac", "mp3", "opus", "aac"}

func newModel(cfg *syllafmt.Config) model {
	if cfg == nil {
		var err error
		cfg, err = syllafmt.LoadConfig("")
		if err != nil {
			cfg = &syllafmt.Config{DefaultSpeed: 100}
		}
	}
	opts := cfg.SynthOptions()
	hasFF := syllafmt.HasFFmpeg()
	fmtName := cfg.DefaultFormat
	if fmtName == "" {
		fmtName = "wav"
	}
	if _, err := syllafmt.NormalizeAudioFormat(fmtName); err != nil {
		fmtName = "wav"
	}
	spd := cfg.DefaultSpeed
	if spd < 50 || spd > 200 {
		spd = 100
	}

	ta := textarea.New()
	ta.SetValue("こんにちは、voiceweakです！")
	ta.ShowLineNumbers = false
	ta.Prompt = ""
	ta.CharLimit = 2000
	ta.SetWidth(54)
	ta.SetHeight(5)
	ta.Blur()

	oi := textinput.New()
	oi.SetValue("output." + fmtName)
	oi.CharLimit = 256
	oi.Width = 34

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot

	var di [4]textinput.Model
	for i := range di {
		di[i] = textinput.New()
		di[i].CharLimit = 120
		di[i].Width = 22
	}
	di[3].SetValue("名詞")

	var ai [2]textinput.Model
	ai[0] = textinput.New()
	ai[0].SetValue("127.0.0.1:8080")
	ai[0].Width = 32
	ai[1] = textinput.New()
	ai[1].Width = 32

	apiFmt := "wav"
	if hasFF {
		apiFmt = "mp3"
	}

	m := model{
		cfg:        cfg,
		width:      120,
		height:     36,
		tab:        tabStudio,
		langPref:   i18n.Normalize(cfg.Language),
		accentPref: "auto",
		hasFFmpeg:  hasFF,
		pane:       paneScript,
		scriptArea: ta,
		outInput:   oi,
		speed:      spd,
		pitch:      cfg.DefaultPitch,
		emoVals:    map[string]int{},
		format:     fmtName,
		enKatakana: opts.EnglishKatakana,
		ruKatakana: opts.RussianKatakana,
		zhApprox:   opts.ZhApprox,
		spin:       sp,
		volume:     0.9,
		dictInputs: di,
		apiAddr:    "127.0.0.1:8080",
		apiDefFmt:  apiFmt,
		apiInputs:  ai,
		api:        &apiState{},
		zones:      newZoneTracker(),
	}
	m.refreshVoices()
	m.loadDict()
	m.applyPlaceholders()
	return m
}

func (m *model) tr() *i18n.Catalog {
	return i18n.Get(m.langPref)
}

func (m *model) palette() tuiPalette {
	if m.accentPref != "" && m.accentPref != "auto" {
		if p, ok := palettes[m.accentPref]; ok {
			return p
		}
	}
	if v := m.currentVoice(); v != nil {
		// Deterministic accent palette derived from the voicebank name (FNV-1a).
		var h uint32 = 2166136261
		for i := 0; i < len(v.Name); i++ {
			h ^= uint32(v.Name[i])
			h *= 16777619
		}
		keys := []string{"rose", "emerald", "indigo", "amber", "teal"}
		return palettes[keys[int(h)%len(keys)]]
	}
	return palettes["rose"]
}

func (m *model) applyPlaceholders() {
	tr := m.tr()
	m.scriptArea.Placeholder = tr.ScriptPlace
	m.dictInputs[0].Placeholder = tr.PlaceSurface
	m.dictInputs[1].Placeholder = tr.PlaceReading
	m.dictInputs[2].Placeholder = tr.PlaceAccent
	m.dictInputs[3].Placeholder = tr.PlacePOS
	m.apiInputs[1].Placeholder = tr.BearerPlace
}

func (m *model) currentVoice() *syllafmt.VoicebankInfo {
	if m.selectedVB >= 0 && m.selectedVB < len(m.voices) {
		return &m.voices[m.selectedVB]
	}
	return nil
}

func (m *model) refreshVoices() {
	prev := ""
	if v := m.currentVoice(); v != nil {
		prev = v.Name
	}
	m.dicResolved, _, m.dicOK = syllafmt.LocateDicDirWithConfig(m.cfg.DicDir, m.cfg.StorageDir)
	if m.dicResolved != "" {
		if abs, err := filepath.Abs(m.dicResolved); err == nil {
			m.dicResolved = abs
		}
	}
	m.voices = syllafmt.ListVoicebanksWithDic(m.cfg.VoicesDir, m.cfg.StorageDir, m.dicResolved)
	target := prev
	if target == "" {
		target = m.cfg.DefaultNarrator
	}
	m.selectedVB = 0
	for i, v := range m.voices {
		if target == "" {
			break
		}
		if strings.EqualFold(v.Name, target) {
			m.selectedVB = i
			break
		}
		for _, al := range v.Aliases {
			if strings.EqualFold(al, target) {
				m.selectedVB = i
				break
			}
		}
	}
	if m.voiceListIdx >= len(m.voices) {
		m.voiceListIdx = max(len(m.voices)-1, 0)
	}
	m.resetEmotions()
}

func (m *model) resetEmotions() {
	m.emoKeys = nil
	m.emoVals = map[string]int{}
	if v := m.currentVoice(); v != nil {
		for _, ek := range v.Emotions {
			if ek == "normal" || ek == "neutral" {
				continue
			}
			m.emoKeys = append(m.emoKeys, ek)
			m.emoVals[ek] = 0
		}
		sort.Strings(m.emoKeys)
	}
	if m.exprCursor >= 2+len(m.emoKeys) {
		m.exprCursor = 0
	}
}

func (m *model) emotionExpr() string {
	var parts []string
	for _, ek := range m.emoKeys {
		if v := m.emoVals[ek]; v > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", ek, v))
		}
	}
	return strings.Join(parts, ",")
}

func (m *model) loadDict() {
	m.dictRows = nil
	m.dictDirty = false
	if m.cfg.UserDic == "" {
		return
	}
	b, err := os.ReadFile(m.cfg.UserDic)
	if err != nil {
		if os.IsNotExist(err) {
			m.dictMsg = m.tr().DictNotSaved
		} else {
			m.dictMsg = err.Error()
		}
		return
	}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		ps := strings.Split(line, ",")
		if len(ps) < 2 {
			continue
		}
		r := dictRow{Surface: strings.TrimSpace(ps[0]), Reading: strings.TrimSpace(ps[1]), POS: "名詞"}
		if len(ps) >= 3 {
			r.Accent = strings.TrimSpace(ps[2])
		}
		if len(ps) >= 4 && strings.TrimSpace(ps[3]) != "" {
			r.POS = strings.TrimSpace(ps[3])
		}
		if r.Surface != "" && r.Reading != "" {
			m.dictRows = append(m.dictRows, r)
		}
	}
	if m.dictCursor >= len(m.dictRows) {
		m.dictCursor = max(len(m.dictRows)-1, 0)
	}
	m.dictMsg = fmt.Sprintf(m.tr().DictLoadedFmt, len(m.dictRows), m.cfg.UserDic)
}

func (m *model) saveDict() {
	if m.cfg.UserDic == "" {
		return
	}
	var b strings.Builder
	b.WriteString("# voiceweak custom user dictionary (UTF-8 CSV)\n")
	b.WriteString("# Format: surface,katakana_reading[,accent[,pos]]\n")
	for _, r := range m.dictRows {
		pos := r.POS
		if pos == "" {
			pos = "名詞"
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s\n", r.Surface, r.Reading, r.Accent, pos)
	}
	if err := os.MkdirAll(filepath.Dir(m.cfg.UserDic), 0o755); err != nil {
		m.dictMsg = err.Error()
		return
	}
	if err := os.WriteFile(m.cfg.UserDic, []byte(b.String()), 0o644); err != nil {
		m.dictMsg = err.Error()
		return
	}
	m.dictDirty = false
	m.dictMsg = fmt.Sprintf(m.tr().DictSavedFmt, len(m.dictRows))
	m.status = m.tr().DictSavedToast
	m.statusErr = false
}

func (m *model) saveConfig() {
	enK := m.enKatakana
	ruK := m.ruKatakana
	m.cfg.Language = string(m.langPref)
	m.cfg.DefaultFormat = m.format
	m.cfg.DefaultSpeed = m.speed
	m.cfg.DefaultPitch = m.pitch
	m.cfg.EnglishKatakana = &enK
	m.cfg.RussianKatakana = &ruK
	m.cfg.ZhApprox = m.zhApprox
	if v := m.currentVoice(); v != nil {
		m.cfg.DefaultNarrator = v.Name
	}
	dst := m.cfg.LoadedFrom
	if dst == "" {
		dst = syllafmt.DefaultConfigPath()
	}
	if err := syllafmt.SaveConfig(dst, m.cfg); err != nil {
		m.status = fmt.Sprintf(m.tr().ConfigSaveErrFmt, err.Error())
		m.statusErr = true
		return
	}
	m.cfg.LoadedFrom = dst
	m.status = fmt.Sprintf(m.tr().ConfigSavedFmt, filepath.Base(dst))
	m.statusErr = false
}

func (m *model) cycleFormat(cur string, dir int) string {
	idx := 0
	for i, f := range formatsOrder {
		if f == cur {
			idx = i
			break
		}
	}
	for step := 1; step <= len(formatsOrder); step++ {
		ni := (idx + dir*step + len(formatsOrder)*4) % len(formatsOrder)
		cand := formatsOrder[ni]
		if (cand == "opus" || cand == "aac") && !m.hasFFmpeg {
			continue
		}
		return cand
	}
	return "wav"
}

func (m *model) syncOutExt() {
	cur := strings.TrimSpace(m.outInput.Value())
	if cur == "" {
		m.outInput.SetValue("output." + m.format)
		return
	}
	ext := filepath.Ext(cur)
	if ext != "" {
		m.outInput.SetValue(strings.TrimSuffix(cur, ext) + "." + m.format)
	}
}

func (m *model) startSynth() tea.Cmd {
	tr := m.tr()
	if m.busy {
		return nil
	}
	v := m.currentVoice()
	if v == nil {
		m.status = tr.ErrNoVB
		m.statusErr = true
		return nil
	}
	text := strings.TrimSpace(m.scriptArea.Value())
	if text == "" {
		m.status = tr.ErrEmptyText
		m.statusErr = true
		return nil
	}
	if !m.dicOK {
		m.status = tr.ErrNoDic
		m.statusErr = true
		return nil
	}
	m.busy = true
	m.statusErr = false
	m.status = fmt.Sprintf(tr.SynthWithFmt, v.Name)

	opts := m.cfg.SynthOptions()
	opts.EnglishKatakana = m.enKatakana
	opts.RussianKatakana = m.ruKatakana
	opts.ZhApprox = m.zhApprox
	voiceName := v.Name
	emo := m.emotionExpr()
	spd := m.speed
	pit := m.pitch
	fmtName := m.format
	id := m.nextTakeID + 1
	m.nextTakeID = id

	return tea.Batch(m.spin.Tick, func() tea.Msg {
		t0 := time.Now()
		lv, err := syllafmt.LoadVoiceWithOptions(opts, voiceName)
		if err != nil {
			return synthDoneMsg{err: err}
		}
		pcm, sr, err := lv.SynthesizeWithOptions(text, emo, spd, pit, opts)
		if err != nil {
			return synthDoneMsg{err: err}
		}
		elapsed := time.Since(t0)
		dur := time.Duration(float64(len(pcm)) / float64(sr) * float64(time.Second))
		return synthDoneMsg{
			take: &synthTake{
				ID: id, Text: text, VoiceName: voiceName, Emotion: emo,
				Speed: spd, Pitch: pit, Format: fmtName, SampleRate: sr,
				PCM: pcm, Peaks: computePeaks(pcm, 30),
				Sound: audio.NewSound(sr, 1, pcm), Duration: dur, Elapsed: elapsed,
			},
		}
	})
}

func (m *model) playTake(tk *synthTake, autoPlay bool) {
	if m.player != nil {
		m.player.Stop()
		m.player.Close()
		m.player = nil
	}
	m.activeTake = tk
	m.seekFrac = 0
	m.playing = false
	if tk == nil || tk.Sound == nil {
		return
	}
	pl := tk.Sound.NewPlayer()
	pl.SetVolume(m.volume)
	m.player = pl
	if autoPlay {
		pl.Play()
		m.playing = true
	}
}

func (m *model) togglePlay() {
	if m.activeTake == nil {
		return
	}
	if m.player == nil {
		m.playTake(m.activeTake, true)
		return
	}
	if m.player.Playing() {
		m.player.Pause()
		m.playing = false
	} else {
		m.player.Play()
		m.playing = true
	}
}

func (m *model) stopPlayback() {
	if m.player != nil {
		m.player.Stop()
	}
	m.playing = false
	m.seekFrac = 0
}

func (m *model) exportTake(tk *synthTake) {
	tr := m.tr()
	if tk == nil || len(tk.PCM) == 0 {
		m.status = tr.ErrNoTakeExport
		m.statusErr = true
		return
	}
	outPath := strings.TrimSpace(m.outInput.Value())
	if outPath == "" {
		outPath = "output." + m.format
	}
	if m.cfg.OutputDir != "" && !filepath.IsAbs(outPath) && filepath.Dir(outPath) == "." {
		outPath = filepath.Join(m.cfg.OutputDir, outPath)
	}
	fmtName := m.format
	if ext := filepath.Ext(outPath); ext != "" {
		fmtName = syllafmt.FormatFromPath(outPath)
	}
	data, _, err := syllafmt.EncodeAudio(tk.PCM, tk.SampleRate, fmtName)
	if err != nil {
		m.status = fmt.Sprintf(tr.ExportFailedFmt, err.Error())
		m.statusErr = true
		return
	}
	if dir := filepath.Dir(outPath); dir != "" && dir != "." {
		_ = os.MkdirAll(dir, 0o755)
	}
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		m.status = fmt.Sprintf(tr.WriteFailedFmt, err.Error())
		m.statusErr = true
		return
	}
	m.status = fmt.Sprintf(tr.TUIExportedFmt, outPath, formatBytes(len(data)))
	m.statusErr = false
}

func (m *model) toggleAPIServer() {
	tr := m.tr()
	m.api.mu.Lock()
	if m.api.running {
		srv := m.api.srv
		m.api.running = false
		m.api.srv = nil
		m.api.mu.Unlock()
		if srv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			_ = srv.Shutdown(ctx)
			cancel()
		}
		m.api.appendLog("server stopped")
		m.status = tr.ServerStoppedT
		m.statusErr = false
		return
	}
	addr := strings.TrimSpace(m.apiAddr)
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		m.api.mu.Unlock()
		m.status = fmt.Sprintf(tr.ServerFailedFmt, err.Error())
		m.statusErr = true
		return
	}
	logger := log.New(logWriterFunc(func(p []byte) (int, error) {
		m.api.appendLog(string(p))
		return len(p), nil
	}), "", 0)
	h := syllafmt.NewOpenAIHandler(syllafmt.ServerConfig{
		Addr: addr, APIKey: strings.TrimSpace(m.apiKey),
		DefaultFormat: m.apiDefFmt, Config: m.cfg, Logger: logger,
	})
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second}
	m.api.srv = srv
	m.api.running = true
	m.api.mu.Unlock()

	m.api.appendLog("listening on http://" + ln.Addr().String())
	m.status = fmt.Sprintf(tr.ServerStarted, ln.Addr().String())
	m.statusErr = false
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			m.api.appendLog("error: " + err.Error())
		}
		m.api.mu.Lock()
		if m.api.srv == srv {
			m.api.running = false
			m.api.srv = nil
		}
		m.api.mu.Unlock()
	}()
}

func (m *model) cleanup() {
	if m.player != nil {
		m.player.Stop()
		m.player.Close()
		m.player = nil
	}
	m.api.mu.Lock()
	srv := m.api.srv
	m.api.running = false
	m.api.srv = nil
	m.api.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
	}
}

func tickCmd(active bool) tea.Cmd {
	interval := 240 * time.Millisecond
	if active {
		interval = 80 * time.Millisecond
	}
	return tea.Tick(interval, func(t time.Time) tea.Msg { return tickMsg(t) })
}

func (m model) isAnimating() bool {
	return m.playing || m.busy || m.flashTicks > 0
}

func (m model) Init() tea.Cmd {
	return tickCmd(false)
}

func (m model) isTyping() bool {
	return m.editingText || m.editingOut || m.dictAdding || m.apiEditing
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case spinner.TickMsg:
		if m.busy {
			var cmd tea.Cmd
			m.spin, cmd = m.spin.Update(msg)
			return m, cmd
		}
		return m, nil

	case tickMsg:
		if m.player != nil && m.activeTake != nil && m.activeTake.Duration > 0 {
			m.playing = m.player.Playing()
			if m.playing {
				m.seekFrac = clampF(float64(m.player.Position())/float64(m.activeTake.Duration), 0, 1)
			} else if m.seekFrac > 0.98 {
				m.seekFrac = 0
			}
		} else {
			m.playing = false
		}
		if m.playing || m.busy {
			m.animTick++
		}
		if m.flashTicks > 0 {
			m.flashTicks--
		}
		return m, tickCmd(m.isAnimating())

	case synthDoneMsg:
		m.busy = false
		if msg.err != nil {
			m.status = msg.err.Error()
			m.statusErr = true
			return m, nil
		}
		tk := msg.take
		m.takes = pruneRecentTakes(append([]*synthTake{tk}, m.takes...), maxRecentTakes, maxRecentTakesBytes)
		m.takeCursor = 0
		m.flashTicks = 10
		m.statusErr = false
		m.status = fmt.Sprintf(m.tr().ReadyFmt, tk.Duration.Seconds(), tk.Elapsed.Round(time.Millisecond))
		m.playTake(tk, true)
		return m, nil

	case tea.MouseMsg:
		return m.handleMouse(msg)

	case tea.KeyMsg:
		k := msg.String()
		if m.confirmQuit {
			switch k {
			case "ctrl+c", "q", "Q", "y", "Y":
				m.cleanup()
				return m, tea.Quit
			case "esc", "n", "N":
				m.confirmQuit = false
				return m, nil
			case "left", "h", "right", "l", "tab", "shift+tab":
				m.quitFocus = 1 - m.quitFocus
				return m, nil
			case "enter", " ":
				if m.quitFocus == 0 {
					m.cleanup()
					return m, tea.Quit
				}
				m.confirmQuit = false
				return m, nil
			}
			return m, nil
		}
		if k == "ctrl+c" {
			m.requestQuit()
			return m, nil
		}
		if k == "ctrl+s" || k == "ctrl+r" {
			return m, m.startSynth()
		}

		// Handle active input modes first so text keys never hijack shortcuts.
		if m.editingText {
			if k == "esc" {
				m.editingText = false
				m.scriptArea.Blur()
				return m, nil
			}
			var cmd tea.Cmd
			m.scriptArea, cmd = m.scriptArea.Update(msg)
			return m, cmd
		}
		if m.editingOut {
			if k == "esc" || k == "enter" {
				m.editingOut = false
				m.outInput.Blur()
				return m, nil
			}
			var cmd tea.Cmd
			m.outInput, cmd = m.outInput.Update(msg)
			return m, cmd
		}
		if m.dictAdding {
			return m.updateDictAdd(msg)
		}
		if m.apiEditing {
			return m.updateAPIEdit(msg)
		}

		// Global normal-mode shortcuts.
		switch k {
		case "q":
			m.requestQuit()
			return m, nil
		case "1":
			m.tab = tabStudio
			return m, nil
		case "2":
			m.tab = tabVoices
			return m, nil
		case "3":
			m.tab = tabDict
			return m, nil
		case "4":
			m.tab = tabAPI
			return m, nil
		case "5":
			m.tab = tabSettings
			return m, nil
		case "L":
			m.langPref = i18n.Next(m.langPref)
			m.applyPlaceholders()
			m.dictMsg = ""
			return m, nil
		case "p":
			m.togglePlay()
			return m, nil
		case "x":
			m.stopPlayback()
			return m, nil
		case "+", "=":
			m.volume = clampF(m.volume+0.1, 0, 1)
			if m.player != nil {
				m.player.SetVolume(m.volume)
			}
			return m, nil
		case "-", "_":
			m.volume = clampF(m.volume-0.1, 0, 1)
			if m.player != nil {
				m.player.SetVolume(m.volume)
			}
			return m, nil
		}

		switch m.tab {
		case tabStudio:
			return m.updateStudio(k)
		case tabVoices:
			return m.updateVoices(k)
		case tabDict:
			return m.updateDict(k)
		case tabAPI:
			return m.updateAPI(k)
		case tabSettings:
			return m.updateSettings(k)
		}
	}
	return m, nil
}

func (m model) updateStudio(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "tab":
		m.pane = (m.pane + 1) % 4
	case "shift+tab":
		m.pane = (m.pane + 3) % 4
	case "i":
		m.pane = paneScript
		m.editingText = true
		return m, m.scriptArea.Focus()
	case "o":
		m.editingOut = true
		return m, m.outInput.Focus()
	case "e":
		tk := m.activeTake
		if m.pane == paneTakes && m.takeCursor >= 0 && m.takeCursor < len(m.takes) {
			tk = m.takes[m.takeCursor]
		}
		m.exportTake(tk)
	case "f":
		m.format = m.cycleFormat(m.format, 1)
		m.syncOutExt()
	case "r":
		m.speed = 100
		m.pitch = 0
		m.resetEmotions()
	default:
		switch m.pane {
		case paneVoices:
			switch k {
			case "left", "h", "up", "k":
				if m.selectedVB > 0 {
					m.selectedVB--
					m.resetEmotions()
				}
			case "right", "l", "down", "j":
				if m.selectedVB < len(m.voices)-1 {
					m.selectedVB++
					m.resetEmotions()
				}
			case "enter":
				m.pane = paneScript
			}
		case paneScript:
			if k == "enter" {
				m.editingText = true
				return m, m.scriptArea.Focus()
			}
		case paneExpr:
			total := 2 + len(m.emoKeys)
			switch k {
			case "up", "k":
				if m.exprCursor > 0 {
					m.exprCursor--
				}
			case "down", "j":
				if m.exprCursor < total-1 {
					m.exprCursor++
				}
			case "left", "h":
				m.adjustExpr(-1, false)
			case "right", "l":
				m.adjustExpr(1, false)
			case "H", "[":
				m.adjustExpr(-1, true)
			case "]":
				m.adjustExpr(1, true)
			case "0":
				if m.exprCursor == 0 {
					m.speed = 100
				} else if m.exprCursor == 1 {
					m.pitch = 0
				} else if idx := m.exprCursor - 2; idx < len(m.emoKeys) {
					m.emoVals[m.emoKeys[idx]] = 0
				}
			}
		case paneTakes:
			switch k {
			case "up", "k":
				if m.takeCursor > 0 {
					m.takeCursor--
				}
			case "down", "j":
				if m.takeCursor < len(m.takes)-1 {
					m.takeCursor++
				}
			case "enter":
				if m.takeCursor >= 0 && m.takeCursor < len(m.takes) {
					m.playTake(m.takes[m.takeCursor], true)
				}
			case "d":
				if m.takeCursor >= 0 && m.takeCursor < len(m.takes) {
					if m.activeTake == m.takes[m.takeCursor] {
						m.stopPlayback()
						m.activeTake = nil
					}
					m.takes = append(m.takes[:m.takeCursor], m.takes[m.takeCursor+1:]...)
					if m.takeCursor >= len(m.takes) {
						m.takeCursor = max(len(m.takes)-1, 0)
					}
				}
			}
		}
	}
	return m, nil
}

func (m *model) adjustExpr(dir int, big bool) {
	switch m.exprCursor {
	case 0:
		step := 5
		if big {
			step = 20
		}
		m.speed = clampI(m.speed+dir*step, 50, 200)
	case 1:
		step := 10
		if big {
			step = 50
		}
		m.pitch = clampI(m.pitch+dir*step, -300, 300)
	default:
		idx := m.exprCursor - 2
		if idx >= 0 && idx < len(m.emoKeys) {
			step := 5
			if big {
				step = 25
			}
			ek := m.emoKeys[idx]
			m.emoVals[ek] = clampI(m.emoVals[ek]+dir*step, 0, 100)
		}
	}
}

func (m model) updateVoices(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if m.voiceListIdx > 0 {
			m.voiceListIdx--
		}
	case "down", "j":
		if m.voiceListIdx < len(m.voices)-1 {
			m.voiceListIdx++
		}
	case "enter":
		if m.voiceListIdx >= 0 && m.voiceListIdx < len(m.voices) {
			m.selectedVB = m.voiceListIdx
			m.resetEmotions()
			m.tab = tabStudio
		}
	case "r":
		m.refreshVoices()
		m.status = fmt.Sprintf(m.tr().DiscoveredFmt, len(m.voices))
		m.statusErr = false
	}
	return m, nil
}

func (m model) updateDict(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		if m.dictCursor > 0 {
			m.dictCursor--
		}
	case "down", "j":
		if m.dictCursor < len(m.dictRows)-1 {
			m.dictCursor++
		}
	case "a":
		m.dictAdding = true
		m.dictFocus = 0
		m.dictInputs[0].SetValue("")
		m.dictInputs[1].SetValue("")
		m.dictInputs[2].SetValue("")
		m.dictInputs[3].SetValue("名詞")
		for i := range m.dictInputs {
			m.dictInputs[i].Blur()
		}
		return m, m.dictInputs[0].Focus()
	case "d":
		if m.dictCursor >= 0 && m.dictCursor < len(m.dictRows) {
			m.dictRows = append(m.dictRows[:m.dictCursor], m.dictRows[m.dictCursor+1:]...)
			m.dictDirty = true
			if m.dictCursor >= len(m.dictRows) {
				m.dictCursor = max(len(m.dictRows)-1, 0)
			}
		}
	case "w":
		m.saveDict()
	case "r":
		m.loadDict()
		m.status = m.tr().DictReloadToast
		m.statusErr = false
	}
	return m, nil
}

func (m model) updateDictAdd(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.dictAdding = false
		for i := range m.dictInputs {
			m.dictInputs[i].Blur()
		}
		return m, nil
	case "tab":
		m.dictInputs[m.dictFocus].Blur()
		m.dictFocus = (m.dictFocus + 1) % 4
		return m, m.dictInputs[m.dictFocus].Focus()
	case "shift+tab":
		m.dictInputs[m.dictFocus].Blur()
		m.dictFocus = (m.dictFocus + 3) % 4
		return m, m.dictInputs[m.dictFocus].Focus()
	case "enter":
		surf := strings.TrimSpace(m.dictInputs[0].Value())
		read := strings.TrimSpace(m.dictInputs[1].Value())
		if surf != "" && read != "" {
			pos := strings.TrimSpace(m.dictInputs[3].Value())
			if pos == "" {
				pos = "名詞"
			}
			m.dictRows = append(m.dictRows, dictRow{
				Surface: surf, Reading: read,
				Accent: strings.TrimSpace(m.dictInputs[2].Value()), POS: pos,
			})
			m.dictCursor = len(m.dictRows) - 1
			m.dictDirty = true
		}
		m.dictAdding = false
		for i := range m.dictInputs {
			m.dictInputs[i].Blur()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.dictInputs[m.dictFocus], cmd = m.dictInputs[m.dictFocus].Update(msg)
	return m, cmd
}

func (m model) updateAPI(k string) (tea.Model, tea.Cmd) {
	switch k {
	case " ", "enter":
		m.toggleAPIServer()
	case "f":
		m.apiDefFmt = m.cycleFormat(m.apiDefFmt, 1)
	case "e":
		m.apiEditing = true
		m.apiFocus = 0
		m.apiInputs[0].SetValue(m.apiAddr)
		m.apiInputs[1].SetValue(m.apiKey)
		m.apiInputs[1].Blur()
		return m, m.apiInputs[0].Focus()
	case "c":
		m.api.mu.Lock()
		m.api.logs = nil
		m.api.mu.Unlock()
	}
	return m, nil
}

func (m model) updateAPIEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "enter":
		m.apiAddr = strings.TrimSpace(m.apiInputs[0].Value())
		if m.apiAddr == "" {
			m.apiAddr = "127.0.0.1:8080"
		}
		m.apiKey = strings.TrimSpace(m.apiInputs[1].Value())
		m.apiEditing = false
		m.apiInputs[0].Blur()
		m.apiInputs[1].Blur()
		return m, nil
	case "tab", "shift+tab":
		m.apiInputs[m.apiFocus].Blur()
		m.apiFocus = 1 - m.apiFocus
		return m, m.apiInputs[m.apiFocus].Focus()
	}
	var cmd tea.Cmd
	m.apiInputs[m.apiFocus], cmd = m.apiInputs[m.apiFocus].Update(msg)
	return m, cmd
}

func (m model) updateSettings(k string) (tea.Model, tea.Cmd) {
	const numRows = 4
	switch k {
	case "up", "k":
		if m.setCursor > 0 {
			m.setCursor--
		}
	case "down", "j":
		if m.setCursor < numRows-1 {
			m.setCursor++
		}
	case "left", "h", "right", "l", "enter", " ":
		dir := 1
		if k == "left" || k == "h" {
			dir = -1
		}
		switch m.setCursor {
		case 0: // Language
			idx := 0
			for i, o := range i18n.AllOptions {
				if o == m.langPref {
					idx = i
					break
				}
			}
			m.langPref = i18n.AllOptions[(idx+dir+len(i18n.AllOptions))%len(i18n.AllOptions)]
			m.applyPlaceholders()
			m.dictMsg = ""
		case 1: // Accent theme
			idx := 0
			for i, ak := range accentKeys {
				if ak == m.accentPref {
					idx = i
					break
				}
			}
			m.accentPref = accentKeys[(idx+dir+len(accentKeys))%len(accentKeys)]
		case 2: // Default format
			m.format = m.cycleFormat(m.format, dir)
			m.syncOutExt()
		case 3: // Builtin dict chips (←/→ focus, Enter/Space toggle)
			if k == "left" || k == "h" || k == "right" || k == "l" {
				m.setDictIdx = (m.setDictIdx + dir + 3) % 3
			} else {
				switch m.setDictIdx {
				case 0:
					m.enKatakana = !m.enKatakana
				case 1:
					m.ruKatakana = !m.ruKatakana
				case 2:
					m.zhApprox = !m.zhApprox
				}
			}
		}
	case "w":
		m.saveConfig()
	}
	return m, nil
}

// --- Rendering ---

func (m model) View() string {
	w := m.width
	if w < 72 {
		w = 72
	}
	h := m.height
	if h < 22 {
		h = 22
	}
	p := m.palette()
	tr := m.tr()
	innerW := w - 2

	if m.confirmQuit {
		if m.zones != nil {
			m.zones.beginFrame()
		}
		out := renderCenteredOverlay(w, h, p.bg, m.renderQuitModal(p, tr, w))
		if m.zones != nil {
			out = m.zones.scan(out)
		}
		return fillUnsetBg(out, p.bg)
	}

	if m.zones != nil {
		m.zones.beginFrame()
	}
	header := m.renderHeader(p, tr, innerW)
	footer := m.renderFooter(p, tr, innerW)
	headerH := lipgloss.Height(header)
	footerH := lipgloss.Height(footer)
	bodyH := max(h-headerH-footerH-1, 10)

	var body string
	switch m.tab {
	case tabStudio:
		body = m.renderStudio(p, tr, innerW, bodyH)
	case tabVoices:
		body = m.renderVoices(p, tr, innerW, bodyH)
	case tabDict:
		body = m.renderDict(p, tr, innerW, bodyH)
	case tabAPI:
		body = m.renderAPI(p, tr, innerW, bodyH)
	case tabSettings:
		body = m.renderSettings(p, tr, innerW, bodyH)
	}

	bodyBox := lipgloss.NewStyle().Width(innerW).Height(bodyH).Background(p.bg).Render(fillUnsetBg(body, p.bg))
	frame := lipgloss.JoinVertical(lipgloss.Left, header, bodyBox, footer)
	out := lipgloss.NewStyle().
		Width(w).Height(h).
		Padding(0, 1).
		Background(p.bg).Foreground(p.text).
		Render(fillUnsetBg(frame, p.bg))
	if m.zones != nil {
		out = m.zones.scan(out)
	}
	return fillUnsetBg(out, p.bg)
}

func (m model) renderQuitModal(p tuiPalette, tr *i18n.Catalog, termW int) string {
	boxW := min(max(termW-24, 44), 56)
	title := lipgloss.NewStyle().Bold(true).Foreground(p.primary).Background(p.card).Render("◆ " + tr.TUIQuitTitle)
	desc := lipgloss.NewStyle().Foreground(p.text).Background(p.card).Render(tr.TUIQuitDesc)

	lines := []string{title, "", desc}
	var warns []string
	if running, _ := m.api.snapshot(); running {
		warns = append(warns, lipgloss.NewStyle().Foreground(p.danger).Background(p.card).Render(tr.TUIQuitWarnAPI))
	}
	if m.dictDirty {
		warns = append(warns, lipgloss.NewStyle().Foreground(p.secondary).Background(p.card).Render(tr.TUIQuitWarnDict))
	}
	if len(warns) > 0 {
		lines = append(lines, "")
		lines = append(lines, warns...)
	}

	okSt := lipgloss.NewStyle().Padding(0, 2).Foreground(p.danger).Background(p.cardAlt)
	if m.quitFocus == 0 {
		okSt = lipgloss.NewStyle().Padding(0, 2).Bold(true).Foreground(p.bg).Background(p.danger)
	}
	canSt := lipgloss.NewStyle().Padding(0, 2).Foreground(p.text).Background(p.cardAlt)
	if m.quitFocus == 1 {
		canSt = lipgloss.NewStyle().Padding(0, 2).Bold(true).Foreground(p.onPrimary).Background(p.primary)
	}
	btnCancel := m.mark("quit:cancel", canSt.Render(tr.TUIQuitCancelBtn))
	btnQuit := m.mark("quit:ok", okSt.Render(tr.TUIQuitConfirmBtn))
	sp := lipgloss.NewStyle().Background(p.card).Render("  ")
	btnRow := lipgloss.NewStyle().Width(boxW - 6).Align(lipgloss.Right).Background(p.card).Render(btnCancel + sp + btnQuit)
	lines = append(lines, "", btnRow)

	return m.mark("quit:box", fillUnsetBg(lipgloss.NewStyle().
		Width(boxW).
		Background(p.card).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.primary).
		BorderBackground(p.bg).
		Padding(1, 2).
		Render(fillUnsetBg(strings.Join(lines, "\n"), p.card)), p.card))
}

func (m model) mark(key, s string) string {
	if m.zones == nil {
		return s
	}
	return m.zones.mark(key, s)
}

func (m model) renderHeader(p tuiPalette, tr *i18n.Catalog, w int) string {
	brandGlyph := "◆"
	if m.busy {
		glyphs := []string{"◆", "◈", "◇", "◈"}
		brandGlyph = glyphs[m.animTick%len(glyphs)]
	}
	brand := lipgloss.NewStyle().
		Bold(true).Foreground(p.primary).Background(p.card).
		Padding(0, 1).Render(brandGlyph + " voiceweak")

	tabs := []struct {
		id    tabID
		key   string
		label string
	}{
		{tabStudio, "1", tr.NavStudio},
		{tabVoices, "2", tr.NavVoices},
		{tabDict, "3", tr.NavDict},
		{tabAPI, "4", tr.NavAPI},
		{tabSettings, "5", tr.NavSettings},
	}
	var tabParts []string
	for _, tb := range tabs {
		txt := fmt.Sprintf("%s %s", tb.key, tb.label)
		st := lipgloss.NewStyle().Padding(0, 1).Foreground(p.muted).Background(p.card)
		if m.tab == tb.id {
			st = lipgloss.NewStyle().Padding(0, 1).Bold(true).
				Foreground(p.onPrimary).Background(p.primary)
		}
		tabParts = append(tabParts, m.mark(fmt.Sprintf("tab:%d", tb.id), st.Render(txt)))
	}
	left := brand + "  " + strings.Join(tabParts, " ")

	var rightParts []string
	if running, _ := m.api.snapshot(); running {
		rightParts = append(rightParts, m.mark("hdr:api", lipgloss.NewStyle().
			Bold(true).Foreground(p.bg).Background(p.tertiary).
			Padding(0, 1).Render("● API")))
	}
	modeLbl := tr.TUINavMode
	modeBg := p.secBg
	modeFg := p.secondary
	if m.isTyping() {
		modeLbl = tr.TUIEditMode
		modeBg = p.primary
		modeFg = p.onPrimary
	}
	rightParts = append(rightParts, lipgloss.NewStyle().Bold(true).Foreground(modeFg).Background(modeBg).Padding(0, 1).Render(modeLbl))
	right := strings.Join(rightParts, " ")

	gap := max(w-4-lipgloss.Width(left)-lipgloss.Width(right), 1)
	line := left + strings.Repeat(" ", gap) + right
	return fillUnsetBg(lipgloss.NewStyle().
		Width(w - 2).
		Background(p.card).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.border).
		BorderBackground(p.bg).
		Padding(0, 1).
		Render(fillUnsetBg(line, p.card)), p.card)
}

func cardStyle(p tuiPalette, w int, focused bool) lipgloss.Style {
	bc := p.border
	if focused {
		bc = p.borderAct
	}
	return lipgloss.NewStyle().
		Width(max(w-2, 20)).
		Background(p.card).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(bc).
		BorderBackground(p.bg).
		Padding(0, 1)
}

func renderCard(p tuiPalette, w int, focused bool, content string) string {
	return fillUnsetBg(cardStyle(p, w, focused).Render(fillUnsetBg(content, p.card)), p.card)
}

func (m model) renderStudio(p tuiPalette, tr *i18n.Catalog, w, h int) string {
	leftW := int(float64(w) * 0.57)
	rightW := w - leftW - 1
	if w < 90 {
		leftW = w / 2
		rightW = w - leftW - 1
	}

	// --- LEFT COLUMN ---
	// 1) Voicebank strip
	vbHeader := m.sectionTitle(p, tr.TUIFocusVoices, "", leftW-4, m.pane == paneVoices)
	var vbPills []string
	if len(m.voices) == 0 {
		vbPills = append(vbPills, lipgloss.NewStyle().Foreground(p.muted).Render(tr.NoVBTitle))
	} else {
		for i, v := range m.voices {
			alias := ""
			if len(v.Aliases) > 0 {
				alias = " (" + v.Aliases[0] + ")"
			}
			lbl := "○ " + v.Name + alias
			st := lipgloss.NewStyle().Padding(0, 1).Foreground(p.text).Background(p.cardAlt)
			if i == m.selectedVB {
				lbl = "● " + v.Name + alias
				st = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.onPrimary).Background(p.primary)
			}
			vbPills = append(vbPills, m.mark(fmt.Sprintf("vb:%d", i), st.Render(lbl)))
		}
	}
	vbCard := renderCard(p, leftW, m.pane == paneVoices,
		vbHeader+"\n"+strings.Join(vbPills, "  "),
	)

	// 2) Script composer card (extra room with Frontend in Settings and merged footer)
	taH := max(h-lipgloss.Height(vbCard)-8, 6)
	if taH > 13 {
		taH = 13
	}
	ta := m.scriptArea
	ta.SetWidth(max(leftW-8, 16))
	ta.SetHeight(taH)
	ta.FocusedStyle.Base = lipgloss.NewStyle().Background(p.bg).Foreground(p.text)
	ta.FocusedStyle.Text = lipgloss.NewStyle().Background(p.bg).Foreground(p.text)
	ta.FocusedStyle.CursorLine = lipgloss.NewStyle().Background(p.card).Foreground(p.text)
	ta.FocusedStyle.Placeholder = lipgloss.NewStyle().Background(p.bg).Foreground(p.muted)
	ta.FocusedStyle.EndOfBuffer = lipgloss.NewStyle().Background(p.bg).Foreground(p.bg)
	ta.BlurredStyle.Base = lipgloss.NewStyle().Background(p.bg).Foreground(p.text)
	ta.BlurredStyle.Text = lipgloss.NewStyle().Background(p.bg).Foreground(p.text)
	ta.BlurredStyle.CursorLine = lipgloss.NewStyle().Background(p.bg).Foreground(p.text)
	ta.BlurredStyle.Placeholder = lipgloss.NewStyle().Background(p.bg).Foreground(p.muted)
	ta.BlurredStyle.EndOfBuffer = lipgloss.NewStyle().Background(p.bg).Foreground(p.bg)
	if m.editingText {
		ta.Focus()
	} else {
		ta.Blur()
	}
	charInfo := fmt.Sprintf(tr.CharsFmt, len([]rune(ta.Value())))
	if m.editingText {
		charInfo = lipgloss.NewStyle().Bold(true).Foreground(p.primary).Render(tr.TUIEditingBanner)
	}
	scHeader := m.sectionTitle(p, tr.TUIFocusScript, charInfo, leftW-4, m.pane == paneScript || m.editingText)
	editorBox := m.mark("studio:editor", fillUnsetBg(lipgloss.NewStyle().
		Width(max(leftW-6, 18)).
		Background(p.bg).Foreground(p.text).
		Padding(0, 1).
		Border(lipgloss.NormalBorder()).
		BorderForeground(pickColor(m.editingText, p.primary, p.border)).
		BorderBackground(p.card).
		Render(fillUnsetBg(ta.View(), p.bg)), p.bg))

	var fmtChips []string
	for _, f := range formatsOrder {
		dis := (f == "opus" || f == "aac") && !m.hasFFmpeg
		st := lipgloss.NewStyle().Padding(0, 1).Foreground(p.muted).Background(p.cardAlt)
		if m.format == f {
			st = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.onPrimary).Background(p.primary)
		} else if dis {
			st = st.Foreground(p.border)
		}
		fmtChips = append(fmtChips, m.mark("fmt:"+f, st.Render(strings.ToUpper(f))))
	}
	fmtLine := lipgloss.NewStyle().Foreground(p.muted).Background(p.card).Render(tr.Format+" [f]: ") + strings.Join(fmtChips, " ")

	outView := m.outInput.Value()
	if m.editingOut {
		outView = m.outInput.View()
	} else {
		outView = lipgloss.NewStyle().Foreground(p.text).Background(p.bg).Padding(0, 1).Render(outView)
	}
	outLine := lipgloss.NewStyle().Foreground(p.muted).Background(p.card).Render(tr.TUIOutputPath+" [o]: ") + m.mark("studio:out", outView)

	// Merged status + action buttons on one clean footer row.
	synthLbl := "✦ " + tr.Synthesize
	if m.busy {
		synthLbl = m.spin.View() + " " + tr.Synthesizing
	}
	btnSynth := m.mark("btn:synth", lipgloss.NewStyle().Bold(true).Foreground(p.onPrimary).Background(p.primary).Padding(0, 2).Render(synthLbl))
	btnExp := m.mark("btn:export", lipgloss.NewStyle().Bold(true).Foreground(p.secondary).Background(p.secBg).Padding(0, 1).Render("↓ "+tr.Export))
	btns := btnExp + " " + btnSynth
	stText := m.status
	stCol := p.muted
	if stText == "" {
		stText = tr.DefaultHint
	}
	if m.statusErr {
		stCol = p.danger
	}
	stMaxW := max(leftW-6-lipgloss.Width(btns)-2, 8)
	var stRendered string
	if m.busy {
		barW := clampI(min(stMaxW/3, 14), 6, 14)
		shimmer := renderBusyBar(p, barW, m.animTick)
		msgW := max(stMaxW-barW-1, 4)
		stRendered = shimmer + lipgloss.NewStyle().Background(p.card).Render(" ") +
			lipgloss.NewStyle().Foreground(p.primary).Background(p.card).Render(truncateWidth(stText, msgW))
	} else {
		if m.flashTicks > 0 && !m.statusErr {
			stCol = p.tertiary
		}
		stRendered = lipgloss.NewStyle().Foreground(stCol).Background(p.card).Render(truncateWidth(stText, stMaxW))
	}
	actGap := max(leftW-6-lipgloss.Width(stRendered)-lipgloss.Width(btns), 1)
	actLine := stRendered + lipgloss.NewStyle().Background(p.card).Render(strings.Repeat(" ", actGap)) + btns

	scriptCard := renderCard(p, leftW, m.pane == paneScript || m.editingText,
		strings.Join([]string{scHeader, editorBox, fmtLine, outLine, actLine}, "\n"),
	)
	leftCol := lipgloss.JoinVertical(lipgloss.Left, vbCard, scriptCard)

	// --- RIGHT COLUMN ---
	// 1) Expression & Emotion sliders (MD3 vertical-handle Unicode bars!)
	exprLines := []string{
		m.sectionTitle(p, tr.TUIFocusExpr, "", rightW-4, m.pane == paneExpr),
	}
	barW := max(rightW-24, 10)
	exprLines = append(exprLines,
		m.renderSliderRow(p, "slider:0", tr.Speed, fmt.Sprintf("%3d%%", m.speed), float64(m.speed-50)/150.0, barW, false, m.pane == paneExpr && m.exprCursor == 0),
		m.renderSliderRow(p, "slider:1", tr.Pitch, fmt.Sprintf("%+4d", m.pitch), float64(m.pitch+300)/600.0, barW, true, m.pane == paneExpr && m.exprCursor == 1),
	)
	if len(m.emoKeys) > 0 {
		exprLines = append(exprLines, lipgloss.NewStyle().Foreground(p.border).Background(p.card).Render(strings.Repeat("─", max(rightW-6, 8))))
		for i, ek := range m.emoKeys {
			val := m.emoVals[ek]
			sel := m.pane == paneExpr && m.exprCursor == 2+i
			exprLines = append(exprLines, m.renderSliderRow(p, fmt.Sprintf("slider:%d", 2+i), tr.EmotionName(ek), fmt.Sprintf("%3d ", val), float64(val)/100.0, barW, false, sel))
		}
	}
	resetBtn := m.mark("expr:reset", lipgloss.NewStyle().Foreground(p.primary).Background(p.cardAlt).Padding(0, 1).Render("[r] "+tr.Reset))
	exprLines = append(exprLines, lipgloss.NewStyle().Foreground(p.muted).Background(p.card).Render("←/→ ±5 · [/] ±20  ")+resetBtn)
	exprCard := renderCard(p, rightW, m.pane == paneExpr, strings.Join(exprLines, "\n"))

	// 2) Recent Takes card
	remH := max(h-lipgloss.Height(exprCard)-2, 4)
	maxRows := max(remH-2, 1)
	takeLines := []string{
		m.sectionTitle(p, tr.TUIFocusTakes, fmt.Sprintf("%d", len(m.takes)), rightW-4, m.pane == paneTakes),
	}
	if len(m.takes) == 0 {
		takeLines = append(takeLines, lipgloss.NewStyle().Foreground(p.muted).Render("  "+tr.ReadyToSynth+"…"))
	} else {
		for i, tk := range m.takes {
			if i >= maxRows {
				break
			}
			mark := "  "
			if m.activeTake != nil && m.activeTake.ID == tk.ID {
				if m.playing {
					eq := []string{"▂ ", "▅ ", "▇ ", "▄ "}
					mark = eq[(m.animTick+i)%len(eq)]
				} else {
					mark = "● "
				}
			}
			durStr := formatDur(tk.Duration)
			txtW := max(rightW-14-lipgloss.Width(durStr), 8)
			line := fmt.Sprintf("%s%s  %s", mark, padWidth(truncateWidth(tk.Text, txtW), txtW), durStr)
			st := lipgloss.NewStyle().Foreground(p.text).Background(p.card)
			if i == 0 && m.flashTicks > 0 && m.flashTicks%2 == 1 {
				st = lipgloss.NewStyle().Bold(true).Foreground(p.tertiary).Background(p.secBg)
			} else if m.pane == paneTakes && i == m.takeCursor {
				st = lipgloss.NewStyle().Bold(true).Foreground(p.secondary).Background(p.secBg)
			} else if m.activeTake != nil && m.activeTake.ID == tk.ID {
				st = lipgloss.NewStyle().Foreground(p.primary).Background(p.card)
			}
			takeLines = append(takeLines, m.mark(fmt.Sprintf("take:%d", i), st.Render(line)))
		}
	}
	takesCard := renderCard(p, rightW, m.pane == paneTakes, strings.Join(takeLines, "\n"))
	rightCol := lipgloss.JoinVertical(lipgloss.Left, exprCard, takesCard)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftCol, " ", rightCol)
}

func (m model) renderSliderRow(p tuiPalette, zoneKey, label, valStr string, frac float64, barW int, centerZero, selected bool) string {
	frac = clampF(frac, 0, 1)
	barW = max(barW, 8)
	pos := int(math.Round(frac * float64(barW-1)))
	center := barW / 2

	actSt := lipgloss.NewStyle().Foreground(p.primary).Background(p.card)
	inactSt := lipgloss.NewStyle().Foreground(p.border).Background(p.card)
	handleSt := lipgloss.NewStyle().Bold(true).Foreground(pickColor(selected, p.text, p.primary)).Background(p.card)

	var sb strings.Builder
	for i := 0; i < barW; i++ {
		if i == pos {
			sb.WriteString(handleSt.Render("┃"))
			continue
		}
		if centerZero {
			lo, hi := min(pos, center), max(pos, center)
			if i >= lo && i <= hi {
				sb.WriteString(actSt.Render("━"))
			} else {
				sb.WriteString(inactSt.Render("─"))
			}
		} else {
			if i < pos {
				sb.WriteString(actSt.Render("━"))
			} else if i == barW-1 {
				sb.WriteString(actSt.Render("•"))
			} else {
				sb.WriteString(inactSt.Render("─"))
			}
		}
	}
	sp := lipgloss.NewStyle().Background(p.card).Render(" ")
	lblW := 11
	prefix := sp
	lblSt := lipgloss.NewStyle().Foreground(p.text).Background(p.card)
	if selected {
		prefix = lipgloss.NewStyle().Bold(true).Foreground(p.primary).Background(p.card).Render("▸")
		lblSt = lipgloss.NewStyle().Bold(true).Foreground(p.primary).Background(p.card)
	}
	return prefix +
		lblSt.Render(padWidth(truncateWidth(label, lblW), lblW)) + sp +
		m.mark(zoneKey, sb.String()) + sp +
		lipgloss.NewStyle().Foreground(p.muted).Background(p.card).Render(valStr)
}

func (m model) renderVoices(p tuiPalette, tr *i18n.Catalog, w, _ int) string {
	dicTxt := tr.DicMissingLong
	dicCol := p.danger
	if m.dicOK {
		dicTxt = fmt.Sprintf(tr.DicOKFmt, m.dicResolved)
		dicCol = p.tertiary
	}
	topCard := renderCard(p, w, false,
		lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.LibraryTitle)+"\n"+
			lipgloss.NewStyle().Foreground(dicCol).Render(dicTxt),
	)

	var rows []string
	if len(m.voices) == 0 {
		rows = append(rows, lipgloss.NewStyle().Foreground(p.muted).Render("\n  "+tr.NoVBTitle+"\n  "+tr.NoVBDesc+"\n"))
	} else {
		for i, v := range m.voices {
			active := i == m.selectedVB
			focused := i == m.voiceListIdx
			alias := "-"
			if len(v.Aliases) > 0 {
				alias = strings.Join(v.Aliases, ", ")
			}
			var emos []string
			for _, ek := range v.Emotions {
				if ek == "normal" || ek == "neutral" {
					continue
				}
				emos = append(emos, tr.EmotionName(ek))
			}
			badge := lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.secondary).Background(p.secBg).Render(strings.ToUpper(v.Format))
			actBadge := ""
			if active {
				actBadge = " " + lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.onPrimary).Background(p.primary).Render(tr.Active)
			}
			title := lipgloss.NewStyle().Bold(true).Foreground(pickColor(focused, p.primary, p.text)).
				Render(pickStr(focused, "▸ ", "  ")+v.Name) + "  " +
				lipgloss.NewStyle().Foreground(p.muted).Render(alias) + "  " + badge + actBadge
			meta := lipgloss.NewStyle().Foreground(p.muted).Render(
				fmt.Sprintf("  %s: %s\n  %s: %s", tr.EmotionsLabel, strings.Join(emos, " · "), tr.PathLabel, v.Path),
			)
			box := m.mark(fmt.Sprintf("vcard:%d", i), renderCard(p, w, focused, title+"\n"+meta))
			rows = append(rows, box)
		}
	}
	parts := append([]string{topCard}, rows...)
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m model) renderDict(p tuiPalette, tr *i18n.Catalog, w, h int) string {
	msg := m.dictMsg
	if msg == "" {
		msg = tr.DictNotSaved
	}
	btnAdd := m.mark("dict:add", lipgloss.NewStyle().Bold(true).Foreground(p.onPrimary).Background(p.primary).Padding(0, 1).Render("+ "+tr.Add+" [a]"))
	btnDel := m.mark("dict:del", lipgloss.NewStyle().Foreground(p.danger).Background(p.cardAlt).Padding(0, 1).Render(tr.DeleteEntry+" [d]"))
	btnReload := m.mark("dict:reload", lipgloss.NewStyle().Foreground(p.text).Background(p.cardAlt).Padding(0, 1).Render(tr.Reload+" [r]"))
	saveBg, saveFg := p.secBg, p.secondary
	if m.dictDirty {
		saveBg, saveFg = p.primary, p.onPrimary
	}
	btnSave := m.mark("dict:save", lipgloss.NewStyle().Bold(true).Foreground(saveFg).Background(saveBg).Padding(0, 1).Render(tr.SaveCSV+" [w]"))
	dActions := btnAdd + " " + btnDel + " " + btnReload + " " + btnSave
	dTitle := lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.DictTitle)
	dGap := max(w-6-lipgloss.Width(dTitle)-lipgloss.Width(dActions), 2)
	top := renderCard(p, w, false,
		dTitle+strings.Repeat(" ", dGap)+dActions+"\n"+
			lipgloss.NewStyle().Foreground(p.muted).Render(msg)+"\n"+
			lipgloss.NewStyle().Foreground(p.muted).Render(tr.DictHelp),
	)

	parts := []string{top}
	if m.dictAdding {
		labels := []string{tr.ColSurface, tr.ColReading, tr.ColAccent, tr.ColPOS}
		var fields []string
		for i := range m.dictInputs {
			st := lipgloss.NewStyle().Foreground(pickColor(m.dictFocus == i, p.primary, p.muted))
			fields = append(fields, m.mark(fmt.Sprintf("dict:in:%d", i), st.Render(labels[i]+": ")+m.dictInputs[i].View()))
		}
		addCard := renderCard(p, w, true,
			lipgloss.NewStyle().Bold(true).Foreground(p.primary).Render("+ "+tr.AddEntry)+"\n"+
				strings.Join(fields, "\n"),
		)
		parts = append(parts, addCard)
	}

	cw1, cw2, cw3, cw4 := 24, 28, 12, 12
	hdr := lipgloss.NewStyle().Bold(true).Foreground(p.muted).Render(
		fmt.Sprintf("  %s %s %s %s", padWidth(tr.ColSurface, cw1), padWidth(tr.ColReading, cw2), padWidth(tr.ColAccent, cw3), padWidth(tr.ColPOS, cw4)),
	)
	lines := []string{hdr, lipgloss.NewStyle().Foreground(p.border).Render(strings.Repeat("─", max(w-6, 12)))}
	if len(m.dictRows) == 0 {
		lines = append(lines, lipgloss.NewStyle().Foreground(p.muted).Render("\n  "+tr.DictEmpty+"\n"))
	} else {
		maxR := max(h-12, 4)
		for i, r := range m.dictRows {
			if i >= maxR {
				break
			}
			acc := r.Accent
			if acc == "" {
				acc = tr.AutoAccent
			}
			rowStr := fmt.Sprintf("%s%s %s %s %s",
				pickStr(i == m.dictCursor, "▸ ", "  "),
				padWidth(truncateWidth(r.Surface, cw1), cw1),
				padWidth(truncateWidth(r.Reading, cw2), cw2),
				padWidth(truncateWidth(acc, cw3), cw3),
				padWidth(truncateWidth(r.POS, cw4), cw4),
			)
			st := lipgloss.NewStyle().Foreground(p.text)
			if i == m.dictCursor && !m.dictAdding {
				st = lipgloss.NewStyle().Bold(true).Foreground(p.secondary).Background(p.secBg)
			}
			lines = append(lines, m.mark(fmt.Sprintf("dict:row:%d", i), st.Render(rowStr)))
		}
	}
	parts = append(parts, renderCard(p, w, !m.dictAdding, strings.Join(lines, "\n")))
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}

func (m model) renderAPI(p tuiPalette, tr *i18n.Catalog, w, h int) string {
	running, logs := m.api.snapshot()
	stTitle := "○ " + tr.ServerStopped
	stSub := tr.ServerStoppedSub
	btnLbl := "▶ " + tr.StartServer + " [Space]"
	btnBg, btnFg := p.primary, p.onPrimary
	if running {
		stTitle = lipgloss.NewStyle().Foreground(p.tertiary).Render("● ") + fmt.Sprintf(tr.ServerRunningFmt, m.apiAddr)
		stSub = tr.ServerRunningSub
		btnLbl = "■ " + tr.StopServer + " [Space]"
		btnBg, btnFg = p.danger, p.bg
	}
	btn := m.mark("api:toggle", lipgloss.NewStyle().Bold(true).Foreground(btnFg).Background(btnBg).Padding(0, 2).Render(btnLbl))
	gap := max(w-6-lipgloss.Width(stTitle)-lipgloss.Width(btn), 2)
	hero := renderCard(p, w, running,
		lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(stTitle)+strings.Repeat(" ", gap)+btn+"\n"+
			lipgloss.NewStyle().Foreground(p.muted).Render(stSub),
	)

	addrDisp := m.apiAddr
	keyDisp := m.apiKey
	if keyDisp == "" {
		keyDisp = "(" + tr.BearerPlace + ")"
	}
	if m.apiEditing {
		addrDisp = m.apiInputs[0].View()
		keyDisp = m.apiInputs[1].View()
	}
	cfgCard := renderCard(p, w, m.apiEditing, strings.Join([]string{
		lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.ServerSettings),
		m.mark("api:edit:0", fmt.Sprintf("%s:  %s", padWidth(tr.ListenAddr, 22), addrDisp)),
		m.mark("api:edit:1", fmt.Sprintf("%s:  %s", padWidth(tr.BearerKey, 22), keyDisp)),
		fmt.Sprintf("%s:  %s  %s", padWidth(tr.DefaultRespFmt, 22),
			m.mark("api:fmt", lipgloss.NewStyle().Bold(true).Foreground(p.onPrimary).Background(p.primary).Padding(0, 1).Render(strings.ToUpper(m.apiDefFmt))),
			lipgloss.NewStyle().Foreground(p.muted).Render("[f]")),
	}, "\n"))

	sampleVoice := "alloy"
	if v := m.currentVoice(); v != nil {
		if len(v.Aliases) > 0 {
			sampleVoice = v.Aliases[0]
		} else if v.Name != "" {
			sampleVoice = v.Name
		}
	}
	sampleVoiceJSON := strings.ReplaceAll(strconv.Quote(sampleVoice), "'", `'\''`)
	curlCmd := fmt.Sprintf(`curl -s http://%s/v1/audio/speech -H "Content-Type: application/json" -d '{"model":"tts-1","voice":%s,"input":"こんにちは、voiceweak！","response_format":"%s"}' -o speech.%s`,
		m.apiAddr, sampleVoiceJSON, m.apiDefFmt, m.apiDefFmt)
	exCard := renderCard(p, w, false,
		lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.QuickExample)+"\n"+
			lipgloss.NewStyle().Foreground(p.secondary).Render(wrapText(curlCmd, max(w-6, 30))),
	)

	logLines := []string{lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.RequestLog)}
	if len(logs) == 0 {
		logLines = append(logLines, lipgloss.NewStyle().Foreground(p.muted).Render(tr.NoRequests))
	} else {
		maxL := max(h-18, 3)
		for i, ln := range logs {
			if i >= maxL {
				break
			}
			logLines = append(logLines, lipgloss.NewStyle().Foreground(p.muted).Render(truncateWidth(ln, max(w-6, 20))))
		}
	}
	logCard := renderCard(p, w, false, strings.Join(logLines, "\n"))
	return lipgloss.JoinVertical(lipgloss.Left, hero, cfgCard, exCard, logCard)
}

func (m model) renderSettings(p tuiPalette, tr *i18n.Catalog, w, _ int) string {
	seg := func(prefix string, opts []string, active int) string {
		var ps []string
		for i, o := range opts {
			st := lipgloss.NewStyle().Padding(0, 1).Foreground(p.muted).Background(p.cardAlt)
			if i == active {
				st = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.onPrimary).Background(p.primary)
			}
			ps = append(ps, m.mark(fmt.Sprintf("%s:%d", prefix, i), st.Render(o)))
		}
		return strings.Join(ps, " ")
	}
	langIdx := 0
	for i, o := range i18n.AllOptions {
		if o == m.langPref {
			langIdx = i
			break
		}
	}
	accLabels := []string{tr.AccentAuto, "Rose", "Emerald", "Indigo", "Amber", "Teal"}
	accIdx := 0
	for i, ak := range accentKeys {
		if ak == m.accentPref {
			accIdx = i
			break
		}
	}
	fmtLabels := make([]string, len(formatsOrder))
	fmtIdx := 0
	for i, f := range formatsOrder {
		fmtLabels[i] = strings.ToUpper(f)
		if f == m.format {
			fmtIdx = i
		}
	}
	dictChip := func(idx int, label string, on bool) string {
		focused := m.setCursor == 3 && m.setDictIdx == idx
		txt := label
		st := lipgloss.NewStyle().Padding(0, 1).Foreground(p.muted).Background(p.cardAlt)
		if on {
			txt = "✓ " + label
			st = lipgloss.NewStyle().Padding(0, 1).Bold(true).Foreground(p.onPrimary).Background(p.primary)
		}
		if focused {
			st = st.Underline(true)
		}
		return st.Render(txt)
	}
	dictRow := strings.Join([]string{
		m.mark("set:tog:en", dictChip(0, tr.OptEnDict, m.enKatakana)),
		m.mark("set:tog:ru", dictChip(1, tr.OptRuDict, m.ruKatakana)),
		m.mark("set:tog:zha", dictChip(2, tr.OptZhDict, m.zhApprox)),
	}, " ")

	items := []struct {
		label string
		ctrl  string
	}{
		{tr.Language, seg("set:lang", tr.LangButtonLabels(), langIdx)},
		{tr.AccentTheme, seg("set:acc", accLabels, accIdx)},
		{tr.Format, seg("set:fmt", fmtLabels, fmtIdx)},
		{tr.BuiltinDict, dictRow},
	}
	var lines []string
	lines = append(lines, lipgloss.NewStyle().Bold(true).Foreground(p.text).Render("✦ "+tr.Appearance)+"   "+
		m.mark("set:save", lipgloss.NewStyle().Bold(true).Foreground(p.onPrimary).Background(p.primary).Padding(0, 1).Render("[w] "+tr.SaveConfig)))
	lines = append(lines, "")
	for i, it := range items {
		pref := "  "
		lblSt := lipgloss.NewStyle().Foreground(p.text)
		if i == m.setCursor {
			pref = lipgloss.NewStyle().Bold(true).Foreground(p.primary).Render("▸ ")
			lblSt = lipgloss.NewStyle().Bold(true).Foreground(p.primary)
		}
		lines = append(lines, fmt.Sprintf("%s%s  %s", pref, lblSt.Render(padWidth(it.label, 18)), it.ctrl))
	}
	topCard := renderCard(p, w, true, strings.Join(lines, "\n"))

	cfgPath := m.cfg.LoadedFrom
	if cfgPath == "" {
		cfgPath = syllafmt.DefaultConfigPath() + " " + tr.NotSavedYet
	}
	infoLine := func(k, v string) string {
		return lipgloss.NewStyle().Foreground(p.muted).Render(padWidth(k, 14)) + "  " +
			lipgloss.NewStyle().Foreground(p.text).Render(truncateWidth(v, max(w-22, 20)))
	}
	pathsCard := renderCard(p, w, false, strings.Join([]string{
		lipgloss.NewStyle().Bold(true).Foreground(p.text).Render(tr.PathsTitle),
		infoLine(tr.ConfigFile, cfgPath),
		infoLine(tr.VoicesDir, m.cfg.VoicesDir),
		infoLine(tr.Dictionary, pickStr(m.dicOK, m.dicResolved, m.cfg.DicDir+" "+tr.MissingTag)),
		infoLine(tr.UserDict, m.cfg.UserDic),
		infoLine(tr.FFmpeg, pickStr(m.hasFFmpeg, tr.FFmpegOK, tr.FFmpegMissing)),
	}, "\n"))
	return lipgloss.JoinVertical(lipgloss.Left, topCard, pathsCard)
}

func (m model) renderFooter(p tuiPalette, tr *i18n.Catalog, w int) string {
	// Floating-style player strip
	playBadge := m.mark("player:play", lipgloss.NewStyle().Bold(true).Foreground(p.onPrimary).Background(p.primary).Padding(0, 1).
		Render(pickStr(m.playing, "❚❚", "▶")))

	var title, timeStr, wave string
	if m.activeTake != nil {
		tk := m.activeTake
		sub := tk.VoiceName
		if tk.Emotion != "" {
			sub += " · " + tk.Emotion
		}
		title = lipgloss.NewStyle().Bold(true).Foreground(p.text).Background(p.cardAlt).Render(truncateWidth(tk.Text, 24)) +
			lipgloss.NewStyle().Background(p.cardAlt).Render("  ") +
			lipgloss.NewStyle().Foreground(p.muted).Background(p.cardAlt).Render(truncateWidth(sub, 18))
		pos := time.Duration(m.seekFrac * float64(tk.Duration))
		timeStr = fmt.Sprintf("%s / %s", formatDur(pos), formatDur(tk.Duration))
		wave = m.mark("player:wave", renderWaveUnicode(p, tk.Peaks, m.seekFrac, max(min(w-lipgloss.Width(title)-36, 36), 12), m.playing, m.animTick))
	} else {
		vn := tr.NoVoicebank
		if v := m.currentVoice(); v != nil {
			vn = v.Name
		}
		title = lipgloss.NewStyle().Foreground(p.muted).Background(p.cardAlt).Render(tr.ReadyToSynth + " · " + vn)
		timeStr = "0:00 / 0:00"
		wave = lipgloss.NewStyle().Foreground(p.border).Background(p.cardAlt).Render(strings.Repeat("─", max(min(w-58, 30), 10)))
	}
	volStr := m.mark("player:vol", lipgloss.NewStyle().Foreground(p.muted).Background(p.cardAlt).Render(fmt.Sprintf("♪ %d%%", int(math.Round(m.volume*100)))))
	sp := lipgloss.NewStyle().Background(p.cardAlt).Render(" ")
	left := playBadge + sp + title
	right := wave + sp + sp + lipgloss.NewStyle().Foreground(p.muted).Background(p.cardAlt).Render(timeStr) + sp + sp + volStr
	gap := max(w-4-lipgloss.Width(left)-lipgloss.Width(right), 1)
	playerBar := fillUnsetBg(lipgloss.NewStyle().
		Width(w - 2).
		Background(p.cardAlt).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(p.border).
		BorderBackground(p.bg).
		Padding(0, 1).
		Render(fillUnsetBg(left+strings.Repeat(" ", gap)+right, p.cardAlt)), p.cardAlt)

	hint := tr.TUIHintStudioNav
	switch {
	case m.editingText || m.editingOut || m.apiEditing:
		hint = tr.TUIHintStudioEdit
	case m.dictAdding:
		hint = tr.TUIHintDictAdd
	case m.tab == tabVoices:
		hint = tr.TUIHintVoices
	case m.tab == tabDict:
		hint = tr.TUIHintDictNav
	case m.tab == tabAPI:
		hint = tr.TUIHintAPI
	case m.tab == tabSettings:
		hint = tr.TUIHintSettings
	}
	hintLine := lipgloss.NewStyle().Width(w).Foreground(p.muted).Background(p.bg).Padding(0, 1).Render(truncateWidth(hint, max(w-2, 20)))
	return lipgloss.JoinVertical(lipgloss.Left, playerBar, hintLine)
}

func (m model) sectionTitle(p tuiPalette, title, right string, avail int, focused bool) string {
	tl := lipgloss.NewStyle().Bold(true).Foreground(pickColor(focused, p.primary, p.text)).Render(title)
	rt := lipgloss.NewStyle().Foreground(p.muted).Render(right)
	gap := max(avail-2-lipgloss.Width(tl)-lipgloss.Width(rt), 1)
	return tl + strings.Repeat(" ", gap) + rt
}

func renderBusyBar(p tuiPalette, width, tick int) string {
	width = max(width, 4)
	pillW := max(width/3, 2)
	span := width + pillW
	pos := (tick % span) - pillW
	act := lipgloss.NewStyle().Bold(true).Foreground(p.primary).Background(p.card)
	trail := lipgloss.NewStyle().Foreground(p.tertiary).Background(p.card)
	dim := lipgloss.NewStyle().Foreground(p.border).Background(p.card)
	var b strings.Builder
	for i := 0; i < width; i++ {
		switch {
		case i >= pos && i < pos+pillW:
			b.WriteString(act.Render("━"))
		case i == pos-1 || i == pos+pillW:
			b.WriteString(trail.Render("─"))
		default:
			b.WriteString(dim.Render("─"))
		}
	}
	return b.String()
}

func renderWaveUnicode(p tuiPalette, peaks []float32, frac float64, width int, playing bool, tick int) string {
	blocks := []rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	frac = clampF(frac, 0, 1)
	ph := int(math.Round(frac * float64(max(width-1, 1))))
	actSt := lipgloss.NewStyle().Foreground(p.primary).Background(p.cardAlt)
	dimSt := lipgloss.NewStyle().Foreground(p.border).Background(p.cardAlt)
	headSt := lipgloss.NewStyle().Bold(true).Foreground(p.text).Background(p.cardAlt)

	var b strings.Builder
	for i := 0; i < width; i++ {
		if i == ph {
			b.WriteString(headSt.Render("┃"))
			continue
		}
		pk := float32(0.18)
		if len(peaks) > 0 {
			pi := i * len(peaks) / width
			pk = peaks[pi]
		}
		if playing {
			// Gentle localized breathing motion around the active playhead.
			dist := math.Abs(float64(i - ph))
			if dist < 6 {
				env := (1.0 - dist/6.0) * 0.28
				pk = float32(clampF(float64(pk)+env*math.Sin(float64(tick)*0.85+float64(i)*0.75), 0.08, 1.0))
			}
		}
		bi := clampI(int(math.Round(float64(pk)*float64(len(blocks)-1))), 0, len(blocks)-1)
		ch := string(blocks[bi])
		if i < ph {
			b.WriteString(actSt.Render(ch))
		} else {
			b.WriteString(dimSt.Render(ch))
		}
	}
	return b.String()
}

// --- Helpers ---

func computePeaks(pcm []float32, bars int) []float32 {
	if bars <= 0 || len(pcm) == 0 {
		return nil
	}
	out := make([]float32, bars)
	var gm float32
	for i := 0; i < bars; i++ {
		s := i * len(pcm) / bars
		e := max((i+1)*len(pcm)/bars, s+1)
		if e > len(pcm) {
			e = len(pcm)
		}
		var pk float32
		for j := s; j < e; j++ {
			v := pcm[j]
			if v < 0 {
				v = -v
			}
			if v > pk {
				pk = v
			}
		}
		out[i] = pk
		if pk > gm {
			gm = pk
		}
	}
	if gm > 1e-4 {
		for i := range out {
			out[i] = float32(math.Pow(float64(out[i]/gm), 0.72))
		}
	}
	return out
}

func truncateWidth(s string, maxW int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if maxW <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxW {
		return s
	}
	var b strings.Builder
	w := 0
	for _, r := range s {
		rw := lipgloss.Width(string(r))
		if w+rw+1 > maxW {
			b.WriteRune('…')
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String()
}

func padWidth(s string, target int) string {
	w := lipgloss.Width(s)
	if w >= target {
		return s
	}
	return s + strings.Repeat(" ", target-w)
}

func wrapText(s string, maxW int) string {
	if maxW <= 4 || len(s) <= maxW {
		return s
	}
	var lines []string
	for len(s) > maxW {
		cut := maxW
		if sp := strings.LastIndexByte(s[:maxW], ' '); sp > maxW/2 {
			cut = sp
		}
		lines = append(lines, strings.TrimSpace(s[:cut]))
		s = strings.TrimSpace(s[cut:])
	}
	if s != "" {
		lines = append(lines, s)
	}
	return strings.Join(lines, "\n")
}

func formatDur(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	tot := int(math.Round(d.Seconds()))
	return fmt.Sprintf("%d:%02d", tot/60, tot%60)
}

func formatBytes(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

func clampI(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func clampF(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func pickColor(cond bool, a, b lipgloss.Color) lipgloss.Color {
	if cond {
		return a
	}
	return b
}

func pickStr(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}

// Run starts the Charm TUI with an optional legacy storage override.
func Run(storage string) error {
	cfg, err := syllafmt.LoadConfig("")
	if err != nil {
		return err
	}
	if storage != "" {
		cfg.StorageDir = storage
	}
	return RunWithConfig(cfg)
}

// RunWithConfig starts the Charm bubbletea TUI with the resolved Config.
func RunWithConfig(cfg *syllafmt.Config) error {
	m := newModel(cfg)
	p := tea.NewProgram(m, tea.WithAltScreen(), tea.WithMouseCellMotion())
	finalModel, err := p.Run()
	if fm, ok := finalModel.(model); ok {
		fm.cleanup()
	}
	return err
}

func (m *model) requestQuit() {
	m.confirmQuit = true
	m.quitFocus = 0
}

func (m *model) blurAllInputs() {
	m.editingText = false
	m.scriptArea.Blur()
	m.editingOut = false
	m.outInput.Blur()
	m.apiEditing = false
	m.apiInputs[0].Blur()
	m.apiInputs[1].Blur()
}

func (m *model) applySliderFrac(idx int, frac float64) {
	frac = clampF(frac, 0, 1)
	m.pane = paneExpr
	m.exprCursor = idx
	switch idx {
	case 0: // Speed 50..200 (1% granularity so thumb tracks every column smoothly)
		v := 50 + int(math.Round(frac*150.0))
		m.speed = clampI(v, 50, 200)
	case 1: // Pitch -300..+300
		v := -300 + int(math.Round(frac*600.0))
		m.pitch = clampI(v, -300, 300)
	default:
		ei := idx - 2
		if ei >= 0 && ei < len(m.emoKeys) {
			v := int(math.Round(frac * 100.0))
			m.emoVals[m.emoKeys[ei]] = clampI(v, 0, 100)
		}
	}
}

func (m model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.zones == nil {
		return m, nil
	}

	// Quit confirmation modal captures all mouse events.
	if m.confirmQuit {
		if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
			z, ok := m.zones.hit(msg.X, msg.Y)
			if !ok {
				m.confirmQuit = false
				return m, nil
			}
			switch z.id {
			case "quit:ok":
				m.cleanup()
				return m, tea.Quit
			case "quit:cancel":
				m.confirmQuit = false
				return m, nil
			}
		}
		return m, nil
	}

	if msg.Action == tea.MouseActionRelease {
		m.draggingZone = ""
		return m, nil
	}

	// Active slider or waveform drag.
	if msg.Action == tea.MouseActionMotion && m.draggingZone != "" {
		if r, ok := m.zones.get(m.draggingZone); ok {
			if strings.HasPrefix(m.draggingZone, "slider:") {
				if idx, err := strconv.Atoi(strings.TrimPrefix(m.draggingZone, "slider:")); err == nil {
					m.applySliderFrac(idx, r.fracX(msg.X))
				}
			} else if m.draggingZone == "player:wave" && m.activeTake != nil {
				m.seekFrac = r.fracX(msg.X)
				if m.player != nil {
					m.player.Seek(time.Duration(m.seekFrac * float64(m.activeTake.Duration)))
				}
			}
		}
		return m, nil
	}

	// Scroll wheel nudges sliders, volume, and lists.
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		dir := 1
		if msg.Button == tea.MouseButtonWheelDown {
			dir = -1
		}
		if z, ok := m.zones.hit(msg.X, msg.Y); ok {
			switch {
			case strings.HasPrefix(z.id, "slider:"):
				if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "slider:")); err == nil {
					m.pane = paneExpr
					m.exprCursor = idx
					m.adjustExpr(dir, false)
					return m, nil
				}
			case z.id == "player:vol":
				m.volume = clampF(m.volume+float64(dir)*0.1, 0, 1)
				if m.player != nil {
					m.player.SetVolume(m.volume)
				}
				return m, nil
			}
		}
		switch m.tab {
		case tabVoices:
			m.voiceListIdx = clampI(m.voiceListIdx-dir, 0, max(len(m.voices)-1, 0))
		case tabDict:
			m.dictCursor = clampI(m.dictCursor-dir, 0, max(len(m.dictRows)-1, 0))
		case tabStudio:
			if len(m.takes) > 0 && m.pane == paneTakes {
				m.takeCursor = clampI(m.takeCursor-dir, 0, len(m.takes)-1)
			}
		}
		return m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return m, nil
	}

	z, ok := m.zones.hit(msg.X, msg.Y)
	if !ok {
		if m.editingText || m.editingOut || m.apiEditing {
			m.blurAllInputs()
		}
		return m, nil
	}

	// Clicking outside an input exits input mode cleanly (except when focusing that input).
	if z.id != "studio:editor" && z.id != "studio:out" && !strings.HasPrefix(z.id, "api:edit:") && !strings.HasPrefix(z.id, "dict:in:") {
		if m.apiEditing {
			m.apiAddr = strings.TrimSpace(m.apiInputs[0].Value())
			if m.apiAddr == "" {
				m.apiAddr = "127.0.0.1:8080"
			}
			m.apiKey = strings.TrimSpace(m.apiInputs[1].Value())
		}
		m.blurAllInputs()
	}

	switch {
	case strings.HasPrefix(z.id, "tab:"):
		if ti, err := strconv.Atoi(strings.TrimPrefix(z.id, "tab:")); err == nil {
			m.tab = tabID(ti)
		}
	case z.id == "hdr:api":
		m.tab = tabAPI

	// Studio controls
	case strings.HasPrefix(z.id, "vb:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "vb:")); err == nil && idx >= 0 && idx < len(m.voices) {
			m.pane = paneVoices
			if m.selectedVB != idx {
				m.selectedVB = idx
				m.resetEmotions()
			}
		}
	case z.id == "studio:editor":
		m.blurAllInputs()
		m.pane = paneScript
		m.editingText = true
		return m, m.scriptArea.Focus()
	case z.id == "studio:out":
		m.blurAllInputs()
		m.editingOut = true
		return m, m.outInput.Focus()
	case strings.HasPrefix(z.id, "fmt:"):
		f := strings.TrimPrefix(z.id, "fmt:")
		if !((f == "opus" || f == "aac") && !m.hasFFmpeg) {
			m.format = f
			m.syncOutExt()
		}
	case z.id == "btn:synth":
		return m, m.startSynth()
	case z.id == "btn:export":
		m.exportTake(m.activeTake)
	case strings.HasPrefix(z.id, "slider:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "slider:")); err == nil {
			m.draggingZone = z.id
			m.applySliderFrac(idx, z.fracX(msg.X))
		}
	case z.id == "expr:reset":
		m.speed = 100
		m.pitch = 0
		m.resetEmotions()
	case strings.HasPrefix(z.id, "take:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "take:")); err == nil && idx >= 0 && idx < len(m.takes) {
			m.pane = paneTakes
			m.takeCursor = idx
			m.playTake(m.takes[idx], true)
		}

	// Voices page cards
	case strings.HasPrefix(z.id, "vcard:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "vcard:")); err == nil && idx >= 0 && idx < len(m.voices) {
			already := m.selectedVB == idx && m.voiceListIdx == idx
			m.voiceListIdx = idx
			m.selectedVB = idx
			m.resetEmotions()
			if already {
				m.tab = tabStudio
			}
		}

	// Dict page controls
	case z.id == "dict:add":
		return m.updateDict("a")
	case z.id == "dict:del":
		return m.updateDict("d")
	case z.id == "dict:reload":
		return m.updateDict("r")
	case z.id == "dict:save":
		m.saveDict()
	case strings.HasPrefix(z.id, "dict:row:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "dict:row:")); err == nil && idx >= 0 && idx < len(m.dictRows) {
			m.dictCursor = idx
		}
	case strings.HasPrefix(z.id, "dict:in:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "dict:in:")); err == nil && idx >= 0 && idx < 4 {
			m.dictInputs[m.dictFocus].Blur()
			m.dictFocus = idx
			return m, m.dictInputs[idx].Focus()
		}

	// API page controls
	case z.id == "api:toggle":
		m.toggleAPIServer()
	case z.id == "api:fmt":
		m.apiDefFmt = m.cycleFormat(m.apiDefFmt, 1)
	case strings.HasPrefix(z.id, "api:edit:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "api:edit:")); err == nil && (idx == 0 || idx == 1) {
			if !m.apiEditing {
				m.apiInputs[0].SetValue(m.apiAddr)
				m.apiInputs[1].SetValue(m.apiKey)
			}
			m.apiEditing = true
			m.apiInputs[1-idx].Blur()
			m.apiFocus = idx
			return m, m.apiInputs[idx].Focus()
		}

	// Settings page controls
	case strings.HasPrefix(z.id, "set:lang:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "set:lang:")); err == nil && idx >= 0 && idx < len(i18n.AllOptions) {
			m.setCursor = 0
			m.langPref = i18n.AllOptions[idx]
			m.applyPlaceholders()
			m.dictMsg = ""
		}
	case strings.HasPrefix(z.id, "set:acc:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "set:acc:")); err == nil && idx >= 0 && idx < len(accentKeys) {
			m.setCursor = 1
			m.accentPref = accentKeys[idx]
		}
	case strings.HasPrefix(z.id, "set:fmt:"):
		if idx, err := strconv.Atoi(strings.TrimPrefix(z.id, "set:fmt:")); err == nil && idx >= 0 && idx < len(formatsOrder) {
			f := formatsOrder[idx]
			if !((f == "opus" || f == "aac") && !m.hasFFmpeg) {
				m.setCursor = 2
				m.format = f
				m.syncOutExt()
			}
		}
	case z.id == "set:tog:en":
		m.setCursor = 3
		m.setDictIdx = 0
		m.enKatakana = !m.enKatakana
	case z.id == "set:tog:ru":
		m.setCursor = 3
		m.setDictIdx = 1
		m.ruKatakana = !m.ruKatakana
	case z.id == "set:tog:zha":
		m.setCursor = 3
		m.setDictIdx = 2
		m.zhApprox = !m.zhApprox
	case z.id == "set:save":
		m.saveConfig()

	// Bottom player bar
	case z.id == "player:play":
		if m.activeTake != nil {
			m.togglePlay()
		} else {
			return m, m.startSynth()
		}
	case z.id == "player:wave":
		if m.activeTake != nil {
			m.draggingZone = "player:wave"
			m.seekFrac = z.fracX(msg.X)
			if m.player != nil {
				m.player.Seek(time.Duration(m.seekFrac * float64(m.activeTake.Duration)))
			}
		}
	case z.id == "player:vol":
		// Click cycles 100% -> 50% -> 0% -> 90% (wheel adjusts fine ±10%).
		if m.volume > 0.05 {
			m.volume = 0
		} else {
			m.volume = 0.9
		}
		if m.player != nil {
			m.player.SetVolume(m.volume)
		}
	}
	return m, nil
}
