package gui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"

	syllafmt "voiceweak/core"
	"voiceweak/internal/gui/md3"
	"voiceweak/internal/i18n"
)

type pageID int

const (
	pageStudio pageID = iota
	pageVoices
	pageDict
	pageAPI
	pageSettings
)

type voiceItem struct {
	Info       syllafmt.VoicebankInfo
	Avatar     *ui.Bitmap
	AccentSeed ui.Color
	HasSeed    bool
}

type synthTake struct {
	ID         int
	CreatedAt  time.Time
	Text       string
	VoiceName  string
	VoiceAlias string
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

// App holds all state for the pure-Go Material Design 3 voiceweak GUI.
type App struct {
	win  *mygo.Window
	cfg  *syllafmt.Config
	font string

	page        pageID
	railExpand  bool
	hasFFmpeg   bool
	dicResolved string
	dicOK       bool

	// Appearance & localization (persisted in config.json)
	langPref        i18n.Lang
	themeMode       md3.ThemeMode
	paletteStyle    md3.PaletteStyle
	manualSeed      ui.Color
	hueDeg          float64
	colorFromAvatar bool
	zoom            float64
	wavyBar         bool

	// Voicebanks
	voices      []voiceItem
	selectedVB  int
	voiceSearch string

	// Studio composer controls
	script        string
	speed         float64 // 50..200
	pitch         float64 // -300..300
	emotionVals   map[string]float64
	format        string
	enKatakana    bool
	ruKatakana    bool
	zhApprox      bool
	synthesizing  bool
	statusText    string
	statusIsError bool

	// Session takes & live audio player
	nextTakeID     int
	takes          []*synthTake
	activeTake     *synthTake
	player         *audio.Player
	volume         float64
	muted          bool
	prevVol        float64
	seekFrac       float64
	seeking        bool
	playing        bool
	userPaused     bool
	drainingUntil  time.Time
	lastPlayerPos  time.Duration
	lastPosMovedAt time.Time

	// Custom dictionary editor (user_dict.csv)
	dictRows   []dictRow
	newSurface string
	newReading string
	newAccent  string
	newPOS     string
	dictDirty  bool
	dictMsg    string

	// Embedded OpenAI-compatible HTTP server
	apiAddr    string
	apiKey     string
	apiDefFmt  string
	apiRunning bool
	apiMu      sync.Mutex
	apiSrv     *http.Server
	apiLn      net.Listener
	apiLogs    []string

	// One-shot toast message shown at bottom-right above player bar
	toastMsg   string
	toastUntil time.Time
}

// newApp initializes GUI state from cfg (if nil, loads defaults via LoadConfig).
func newApp(cfg *syllafmt.Config, font string) *App {
	if cfg == nil {
		var err error
		cfg, err = syllafmt.LoadConfig("")
		if err != nil {
			cfg = &syllafmt.Config{DefaultSpeed: 100}
		}
	}
	opts := cfg.SynthOptions()
	hasFF := syllafmt.HasFFmpeg()
	defFmt := cfg.DefaultFormat
	if defFmt == "" {
		defFmt = "wav"
	}
	if _, err := syllafmt.NormalizeAudioFormat(defFmt); err != nil {
		defFmt = "wav"
	}
	spd := float64(cfg.DefaultSpeed)
	if spd < 50 || spd > 200 {
		spd = 100
	}

	a := &App{
		cfg:             cfg,
		font:            font,
		page:            pageStudio,
		hasFFmpeg:       hasFF,
		langPref:        i18n.Normalize(cfg.Language),
		themeMode:       md3.ModeLight,
		paletteStyle:    md3.StyleExpressive,
		manualSeed:      ui.Hex("#D81B60"),
		colorFromAvatar: true,
		zoom:            1.0,
		wavyBar:         true,
		script:          "こんにちは、voiceweakです！",
		speed:           spd,
		pitch:           float64(cfg.DefaultPitch),
		emotionVals:     map[string]float64{},
		format:          defFmt,
		enKatakana:      opts.EnglishKatakana,
		ruKatakana:      opts.RussianKatakana,
		zhApprox:        opts.ZhApprox,
		volume:          0.90,
		prevVol:         0.90,
		newPOS:          "名詞",
		apiAddr:         "127.0.0.1:8080",
		apiDefFmt:       "wav",
	}
	if hasFF {
		a.apiDefFmt = "mp3"
	}
	if cfg.GUI != nil {
		switch md3.ThemeMode(cfg.GUI.ThemeMode) {
		case md3.ModeSystem, md3.ModeLight, md3.ModeDark:
			a.themeMode = md3.ThemeMode(cfg.GUI.ThemeMode)
		}
		switch md3.PaletteStyle(cfg.GUI.PaletteStyle) {
		case md3.StyleTonalSpot, md3.StyleVibrant, md3.StyleExpressive, md3.StyleNeutral, md3.StyleMonochrome:
			a.paletteStyle = md3.PaletteStyle(cfg.GUI.PaletteStyle)
		}
		if strings.HasPrefix(cfg.GUI.SeedColor, "#") && len(cfg.GUI.SeedColor) == 7 {
			a.manualSeed = ui.Hex(cfg.GUI.SeedColor)
		}
		if cfg.GUI.ColorFromAvatar != nil {
			a.colorFromAvatar = *cfg.GUI.ColorFromAvatar
		}
		if cfg.GUI.Zoom >= 0.8 && cfg.GUI.Zoom <= 1.5 {
			a.zoom = cfg.GUI.Zoom
		}
	}
	a.hueDeg = md3.HueOf(a.manualSeed)
	a.refreshVoices()
	a.loadUserDictRows()
	return a
}

func (a *App) tr() *i18n.Catalog {
	return i18n.Get(a.langPref)
}

func (a *App) activeSeed() ui.Color {
	if a.colorFromAvatar && a.selectedVB >= 0 && a.selectedVB < len(a.voices) {
		if v := a.voices[a.selectedVB]; v.HasSeed {
			return v.AccentSeed
		}
	}
	return a.manualSeed
}

func (a *App) activeScheme(systemDark bool) md3.Scheme {
	dark := systemDark
	switch a.themeMode {
	case md3.ModeLight:
		dark = false
	case md3.ModeDark:
		dark = true
	}
	return md3.BuildScheme(a.activeSeed(), a.paletteStyle, dark)
}

func (a *App) currentVoice() *voiceItem {
	if a.selectedVB >= 0 && a.selectedVB < len(a.voices) {
		return &a.voices[a.selectedVB]
	}
	return nil
}

func displayAlias(info syllafmt.VoicebankInfo) string {
	if len(info.Aliases) > 0 {
		return info.Aliases[0]
	}
	return info.Format
}

func (a *App) refreshVoices() {
	prevName := ""
	if v := a.currentVoice(); v != nil {
		prevName = v.Info.Name
	}
	a.dicResolved, _, a.dicOK = syllafmt.LocateDicDirWithConfig(a.cfg.DicDir, a.cfg.StorageDir)
	if a.dicResolved != "" {
		if abs, err := filepath.Abs(a.dicResolved); err == nil {
			a.dicResolved = abs
		}
	}
	infos := syllafmt.ListVoicebanksWithDic(a.cfg.VoicesDir, a.cfg.StorageDir, a.dicResolved)

	items := make([]voiceItem, 0, len(infos))
	for _, info := range infos {
		it := voiceItem{Info: info}
		if raw, err := syllafmt.LoadVoicebankAvatar(info); err == nil && len(raw) > 0 {
			if bmp, berr := ui.DecodeBitmapScaled(raw, 256); berr == nil {
				it.Avatar = bmp
			}
			if img, _, ierr := image.Decode(bytes.NewReader(raw)); ierr == nil {
				if seed, ok := md3.ExtractSeedFromImage(img); ok {
					it.AccentSeed = seed
					it.HasSeed = true
				}
			}
		}
		items = append(items, it)
	}
	a.voices = items

	target := prevName
	if target == "" {
		target = a.cfg.DefaultNarrator
	}
	a.selectedVB = 0
	for i, it := range a.voices {
		if target == "" {
			break
		}
		if strings.EqualFold(it.Info.Name, target) {
			a.selectedVB = i
			break
		}
		for _, al := range it.Info.Aliases {
			if strings.EqualFold(al, target) {
				a.selectedVB = i
				break
			}
		}
	}
	a.resetEmotionsForCurrent()
}

func (a *App) selectVoice(idx int) {
	if idx < 0 || idx >= len(a.voices) || idx == a.selectedVB {
		return
	}
	a.selectedVB = idx
	a.resetEmotionsForCurrent()
}

func (a *App) resetEmotionsForCurrent() {
	a.emotionVals = map[string]float64{}
	v := a.currentVoice()
	if v == nil {
		return
	}
	for _, ek := range v.Info.Emotions {
		if ek == "normal" || ek == "neutral" {
			continue
		}
		a.emotionVals[ek] = 0
	}
}

func (a *App) emotionExpr() string {
	v := a.currentVoice()
	if v == nil {
		return ""
	}
	var parts []string
	for _, ek := range v.Info.Emotions {
		if ek == "normal" || ek == "neutral" {
			continue
		}
		val := int(math.Round(a.emotionVals[ek]))
		if val > 0 {
			parts = append(parts, fmt.Sprintf("%s=%d", ek, val))
		}
	}
	return strings.Join(parts, ",")
}

func (a *App) showToast(msg string) {
	a.toastMsg = msg
	a.toastUntil = time.Now().Add(3 * time.Second)
}

func (a *App) runOnUI(fn func()) {
	if a.win != nil {
		a.win.Update(fn)
		return
	}
	fn()
}

func (a *App) synthesizeAsync(autoPlay bool) {
	if a.synthesizing {
		return
	}
	tr := a.tr()
	v := a.currentVoice()
	if v == nil {
		a.statusText = tr.ErrNoVB
		a.statusIsError = true
		return
	}
	text := strings.TrimSpace(a.script)
	if text == "" {
		a.statusText = tr.ErrEmptyText
		a.statusIsError = true
		return
	}
	if !a.dicOK {
		a.statusText = tr.ErrNoDic
		a.statusIsError = true
		return
	}

	a.synthesizing = true
	a.statusIsError = false
	a.statusText = fmt.Sprintf(tr.SynthWithFmt, v.Info.Name)

	opts := a.cfg.SynthOptions()
	opts.EnglishKatakana = a.enKatakana
	opts.RussianKatakana = a.ruKatakana
	opts.ZhApprox = a.zhApprox
	voiceName := v.Info.Name
	voiceAlias := displayAlias(v.Info)
	emo := a.emotionExpr()
	spd := int(math.Round(a.speed))
	pit := int(math.Round(a.pitch))
	fmtName := a.format

	go func() {
		t0 := time.Now()
		lv, err := syllafmt.LoadVoiceWithOptions(opts, voiceName)
		if err != nil {
			a.runOnUI(func() {
				a.synthesizing = false
				a.statusIsError = true
				a.statusText = err.Error()
			})
			return
		}
		pcm, sr, err := lv.SynthesizeWithOptions(text, emo, spd, pit, opts)
		elapsed := time.Since(t0)
		if err != nil {
			a.runOnUI(func() {
				a.synthesizing = false
				a.statusIsError = true
				a.statusText = err.Error()
			})
			return
		}
		peaks := computeWaveformPeaks(pcm, 56)
		snd := audio.NewSound(sr, 1, pcm)
		dur := time.Duration(float64(len(pcm)) / float64(sr) * float64(time.Second))

		a.runOnUI(func() {
			a.nextTakeID++
			tk := &synthTake{
				ID:         a.nextTakeID,
				CreatedAt:  time.Now(),
				Text:       text,
				VoiceName:  voiceName,
				VoiceAlias: voiceAlias,
				Emotion:    emo,
				Speed:      spd,
				Pitch:      pit,
				Format:     fmtName,
				SampleRate: sr,
				PCM:        pcm,
				Peaks:      peaks,
				Sound:      snd,
				Duration:   dur,
				Elapsed:    elapsed,
			}
			a.takes = append([]*synthTake{tk}, a.takes...)
			if len(a.takes) > 20 {
				a.takes = a.takes[:20]
			}
			a.synthesizing = false
			a.statusIsError = false
			a.statusText = fmt.Sprintf(a.tr().ReadyFmt, dur.Seconds(), elapsed.Round(time.Millisecond))
			a.loadTake(tk, autoPlay)
		})
	}()
}

func (a *App) loadTake(tk *synthTake, playNow bool) {
	if a.player != nil {
		a.player.Stop()
		a.player.Close()
		a.player = nil
	}
	a.activeTake = tk
	a.seekFrac = 0
	a.seeking = false
	a.playing = false
	a.userPaused = !playNow
	a.drainingUntil = time.Time{}
	a.lastPlayerPos = 0
	a.lastPosMovedAt = time.Now()
	if tk == nil || tk.Sound == nil {
		return
	}
	pl := tk.Sound.NewPlayer()
	vol := a.volume
	if a.muted {
		vol = 0
	}
	pl.SetVolume(vol)
	pl.OnEnd(func() {
		a.runOnUI(func() {
			if a.player != pl || a.userPaused {
				return
			}
			// Audio mixer fires OnEnd once the last frame is mixed ahead into the OS
			// buffer; keep polling briefly while the audible tail drains.
			rem := tk.Duration - pl.Position()
			if rem > 15*time.Millisecond && rem < 400*time.Millisecond {
				a.drainingUntil = time.Now().Add(rem + 40*time.Millisecond)
				return
			}
			a.drainingUntil = time.Time{}
			a.playing = false
			a.seekFrac = 0
			a.lastPlayerPos = 0
		})
	})
	a.player = pl
	if playNow {
		pl.Play()
		a.playing = true
		a.userPaused = false
		a.lastPosMovedAt = time.Now()
	}
}

func (a *App) togglePlay() {
	if a.activeTake == nil {
		a.synthesizeAsync(true)
		return
	}
	if a.player == nil {
		a.loadTake(a.activeTake, true)
		return
	}
	if a.player.Playing() || !a.drainingUntil.IsZero() {
		a.player.Pause()
		a.playing = false
		a.userPaused = true
		a.drainingUntil = time.Time{}
	} else {
		a.drainingUntil = time.Time{}
		a.userPaused = false
		if a.seekFrac >= 0.995 {
			a.player.Seek(0)
			a.seekFrac = 0
		}
		a.lastPlayerPos = a.player.Position()
		a.lastPosMovedAt = time.Now()
		a.player.Play()
		a.playing = true
	}
}

func (a *App) replayTake() {
	if a.activeTake == nil {
		return
	}
	if a.player == nil {
		a.loadTake(a.activeTake, true)
		return
	}
	a.drainingUntil = time.Time{}
	a.userPaused = false
	a.seekFrac = 0
	a.lastPlayerPos = 0
	a.lastPosMovedAt = time.Now()
	a.player.Seek(0)
	a.player.Play()
	a.playing = true
}

func (a *App) stopTake() {
	if a.player != nil {
		a.player.Stop()
	}
	a.playing = false
	a.userPaused = true
	a.drainingUntil = time.Time{}
	a.seekFrac = 0
	a.lastPlayerPos = 0
}

func (a *App) seekToFrac(frac float64) {
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	a.seekFrac = frac
	a.drainingUntil = time.Time{}
	if a.player != nil && a.activeTake != nil {
		pos := time.Duration(frac * float64(a.activeTake.Duration))
		a.player.Seek(pos)
		a.lastPlayerPos = pos
		a.lastPosMovedAt = time.Now()
	}
}

func (a *App) syncPlaybackState() {
	if a.player == nil || a.activeTake == nil {
		a.playing = false
		a.drainingUntil = time.Time{}
		return
	}
	now := time.Now()
	dur := a.activeTake.Duration
	isPlaying := a.player.Playing()

	if isPlaying {
		a.playing = true
		a.drainingUntil = time.Time{}
		if !a.seeking && dur > 0 {
			pos := a.player.Position()
			if pos != a.lastPlayerPos || a.lastPosMovedAt.IsZero() {
				a.lastPlayerPos = pos
				a.lastPosMovedAt = now
			} else if gap := now.Sub(a.lastPosMovedAt); gap > 0 {
				// Smoothly interpolate between audio device write callbacks (capped at 120ms)
				// so the handle glides smoothly without stuttering on buffered sinks.
				if gap > 120*time.Millisecond {
					gap = 120 * time.Millisecond
				}
				pos += gap
			}
			f := float64(pos) / float64(dur)
			if f < 0 {
				f = 0
			} else if f > 1 {
				f = 1
			}
			a.seekFrac = f
		}
		return
	}

	// Mixing finished while OS buffer is still playing out the final frames.
	if !a.userPaused && !a.drainingUntil.IsZero() {
		pos := a.player.Position()
		if pos != a.lastPlayerPos {
			a.lastPlayerPos = pos
			a.lastPosMovedAt = now
		} else if !a.lastPosMovedAt.IsZero() {
			pos += min(now.Sub(a.lastPosMovedAt), 250*time.Millisecond)
		}
		if now.Before(a.drainingUntil) && dur > 0 && pos < dur {
			a.playing = true
			if !a.seeking {
				a.seekFrac = min(max(float64(pos)/float64(dur), 0), 1)
			}
			return
		}
		a.drainingUntil = time.Time{}
		a.playing = false
		if !a.seeking {
			a.seekFrac = 0
		}
		a.lastPlayerPos = 0
		return
	}

	// Transition from playing -> ended before OnEnd callback landed.
	if a.playing && !a.userPaused {
		pos := a.player.Position()
		rem := dur - pos
		if dur > 0 && rem > 15*time.Millisecond && rem < 400*time.Millisecond {
			a.drainingUntil = now.Add(rem + 40*time.Millisecond)
			return
		}
		a.playing = false
		if !a.seeking {
			a.seekFrac = 0
		}
		a.lastPlayerPos = 0
		return
	}

	a.playing = false
}

func (a *App) applyVolume() {
	if a.player == nil {
		return
	}
	if a.muted {
		a.player.SetVolume(0)
	} else {
		a.player.SetVolume(a.volume)
	}
}

func (a *App) exportTake(tk *synthTake) {
	tr := a.tr()
	if tk == nil || len(tk.PCM) == 0 {
		a.showToast(tr.ErrNoTakeExport)
		return
	}
	fmtName := a.format
	if fmtName == "" {
		fmtName = "wav"
	}
	defName := fmt.Sprintf("voiceweak_%02d.%s", tk.ID, fmtName)
	defPath := defName
	if a.cfg.OutputDir != "" {
		defPath = filepath.Join(a.cfg.OutputDir, defName)
	}
	go func() {
		dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      a.win,
			Title:       tr.DlgExportTitle,
			DefaultPath: defPath,
			ButtonLabel: tr.Export,
			Filters: []mygo.FileFilter{
				{Name: strings.ToUpper(fmtName) + " Audio", Extensions: []string{fmtName}},
				{Name: "All Audio", Extensions: []string{"wav", "flac", "mp3", "opus", "ogg", "aac", "pcm"}},
			},
		})
		if err != nil || dst == "" {
			return
		}
		useFmt := fmtName
		if ext := filepath.Ext(dst); ext != "" {
			useFmt = syllafmt.FormatFromPath(dst)
		}
		data, _, encErr := syllafmt.EncodeAudio(tk.PCM, tk.SampleRate, useFmt)
		if encErr != nil {
			a.runOnUI(func() { a.showToast(fmt.Sprintf(a.tr().ExportFailedFmt, encErr.Error())) })
			return
		}
		if werr := os.WriteFile(dst, data, 0o644); werr != nil {
			a.runOnUI(func() { a.showToast(fmt.Sprintf(a.tr().WriteFailedFmt, werr.Error())) })
			return
		}
		a.runOnUI(func() {
			a.showToast(fmt.Sprintf(a.tr().SavedFileFmt, filepath.Base(dst), formatBytes(len(data))))
		})
	}()
}

func (a *App) installOVPKDialog() {
	title := a.tr().DlgInstallTitle
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.win,
			Title:    title,
			Multiple: true,
			Filters: []mygo.FileFilter{
				{Name: "OVPK Voicebank", Extensions: []string{"ovpk"}},
			},
		})
		if err != nil || len(paths) == 0 {
			return
		}
		var names []string
		for _, p := range paths {
			nm, _, ierr := syllafmt.InstallOVPKFile(p, a.cfg.VoicesDir)
			if ierr != nil {
				a.runOnUI(func() { a.showToast(fmt.Sprintf(a.tr().InstallFailedFmt, ierr.Error())) })
				return
			}
			names = append(names, nm)
		}
		a.runOnUI(func() {
			a.refreshVoices()
			a.showToast(fmt.Sprintf(a.tr().InstalledToast, strings.Join(names, ", ")))
		})
	}()
}

func (a *App) installDicDialog() {
	title := a.tr().DlgDicTitle
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:    a.win,
			Title:     title,
			Directory: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		copied, ierr := syllafmt.InstallDicFiles(paths[0], a.cfg.DicDir)
		if ierr != nil {
			a.runOnUI(func() { a.showToast(fmt.Sprintf(a.tr().ImportFailedFmt, ierr.Error())) })
			return
		}
		a.runOnUI(func() {
			a.refreshVoices()
			a.showToast(fmt.Sprintf(a.tr().ImportedDicFmt, len(copied)))
		})
	}()
}

func (a *App) loadUserDictRows() {
	a.dictRows = nil
	a.dictDirty = false
	if a.cfg.UserDic == "" {
		return
	}
	b, err := os.ReadFile(a.cfg.UserDic)
	if err != nil {
		if os.IsNotExist(err) {
			a.dictMsg = a.tr().DictNotSaved
		} else {
			a.dictMsg = err.Error()
		}
		return
	}
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimSpace(strings.TrimPrefix(raw, "\ufeff"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) < 2 {
			continue
		}
		row := dictRow{
			Surface: strings.TrimSpace(parts[0]),
			Reading: strings.TrimSpace(parts[1]),
			POS:     "名詞",
		}
		if len(parts) >= 3 {
			row.Accent = strings.TrimSpace(parts[2])
		}
		if len(parts) >= 4 && strings.TrimSpace(parts[3]) != "" {
			row.POS = strings.TrimSpace(parts[3])
		}
		if row.Surface != "" && row.Reading != "" {
			a.dictRows = append(a.dictRows, row)
		}
	}
	a.dictMsg = fmt.Sprintf(a.tr().DictLoadedFmt, len(a.dictRows), a.cfg.UserDic)
}

func (a *App) saveUserDictRows() {
	if a.cfg.UserDic == "" {
		return
	}
	var b strings.Builder
	b.WriteString("# voiceweak custom user dictionary (UTF-8 CSV)\n")
	b.WriteString("# Format: surface,katakana_reading[,accent[,pos]]\n")
	for _, r := range a.dictRows {
		pos := r.POS
		if pos == "" {
			pos = "名詞"
		}
		fmt.Fprintf(&b, "%s,%s,%s,%s\n", r.Surface, r.Reading, r.Accent, pos)
	}
	if err := os.MkdirAll(filepath.Dir(a.cfg.UserDic), 0o755); err != nil {
		a.showToast(fmt.Sprintf(a.tr().WriteFailedFmt, err.Error()))
		return
	}
	if err := os.WriteFile(a.cfg.UserDic, []byte(b.String()), 0o644); err != nil {
		a.showToast(fmt.Sprintf(a.tr().WriteFailedFmt, err.Error()))
		return
	}
	a.dictDirty = false
	a.dictMsg = fmt.Sprintf(a.tr().DictSavedFmt, len(a.dictRows))
	a.showToast(a.tr().DictSavedToast)
}

func (a *App) saveConfigPrefs() {
	enK := a.enKatakana
	ruK := a.ruKatakana
	cfa := a.colorFromAvatar
	a.cfg.Language = string(a.langPref)
	a.cfg.DefaultFormat = a.format
	a.cfg.DefaultSpeed = int(math.Round(a.speed))
	a.cfg.DefaultPitch = int(math.Round(a.pitch))
	a.cfg.EnglishKatakana = &enK
	a.cfg.RussianKatakana = &ruK
	a.cfg.ZhApprox = a.zhApprox
	if v := a.currentVoice(); v != nil {
		a.cfg.DefaultNarrator = v.Info.Name
	}
	a.cfg.GUI = &syllafmt.GUIPrefs{
		ThemeMode:       string(a.themeMode),
		SeedColor:       md3.ToHex(a.manualSeed),
		PaletteStyle:    string(a.paletteStyle),
		ColorFromAvatar: &cfa,
		Zoom:            math.Round(a.zoom*100) / 100,
	}
	dst := a.cfg.LoadedFrom
	if dst == "" {
		dst = syllafmt.DefaultConfigPath()
	}
	if err := syllafmt.SaveConfig(dst, a.cfg); err != nil {
		a.showToast(fmt.Sprintf(a.tr().ConfigSaveErrFmt, err.Error()))
		return
	}
	a.cfg.LoadedFrom = dst
	a.showToast(fmt.Sprintf(a.tr().ConfigSavedFmt, filepath.Base(dst)))
}

type logWriterFunc func([]byte) (int, error)

func (f logWriterFunc) Write(p []byte) (int, error) { return f(p) }

func (a *App) appendAPILog(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	ts := time.Now().Format("15:04:05")
	a.apiMu.Lock()
	a.apiLogs = append([]string{ts + "  " + line}, a.apiLogs...)
	if len(a.apiLogs) > 40 {
		a.apiLogs = a.apiLogs[:40]
	}
	a.apiMu.Unlock()
	if a.win != nil {
		a.win.Update(func() {})
	}
}

func (a *App) startAPIServer() {
	a.apiMu.Lock()
	if a.apiRunning {
		a.apiMu.Unlock()
		return
	}
	addr := strings.TrimSpace(a.apiAddr)
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		a.apiMu.Unlock()
		a.showToast(fmt.Sprintf(a.tr().ServerFailedFmt, err.Error()))
		return
	}
	logger := log.New(logWriterFunc(func(p []byte) (int, error) {
		a.appendAPILog(string(p))
		return len(p), nil
	}), "", 0)
	h := syllafmt.NewOpenAIHandler(syllafmt.ServerConfig{
		Addr:          addr,
		APIKey:        strings.TrimSpace(a.apiKey),
		DefaultFormat: a.apiDefFmt,
		Config:        a.cfg,
		Logger:        logger,
	})
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 15 * time.Second}
	a.apiLn = ln
	a.apiSrv = srv
	a.apiRunning = true
	a.apiMu.Unlock()

	a.appendAPILog("listening on http://" + ln.Addr().String() + " (POST /v1/audio/speech)")
	a.showToast(fmt.Sprintf(a.tr().ServerStarted, ln.Addr().String()))
	go func() {
		if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
			a.appendAPILog("error: " + err.Error())
		}
		a.runOnUI(func() {
			a.apiMu.Lock()
			if a.apiSrv == srv {
				a.apiRunning = false
				a.apiSrv = nil
				a.apiLn = nil
			}
			a.apiMu.Unlock()
		})
	}()
}

func (a *App) stopAPIServer() {
	a.apiMu.Lock()
	srv := a.apiSrv
	a.apiRunning = false
	a.apiSrv = nil
	a.apiLn = nil
	a.apiMu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = srv.Shutdown(ctx)
		cancel()
		a.appendAPILog("server stopped")
		a.showToast(a.tr().ServerStoppedT)
	}
}

func (a *App) shutdown() {
	a.stopAPIServer()
	if a.player != nil {
		a.player.Stop()
		a.player.Close()
		a.player = nil
	}
}

func (a *App) avatarForVoice(name string) *ui.Bitmap {
	for i := range a.voices {
		if a.voices[i].Info.Name == name {
			return a.voices[i].Avatar
		}
	}
	return nil
}

func computeWaveformPeaks(pcm []float32, bars int) []float32 {
	if bars <= 0 || len(pcm) == 0 {
		return nil
	}
	out := make([]float32, bars)
	var globalMax float32
	for i := 0; i < bars; i++ {
		s := i * len(pcm) / bars
		e := (i + 1) * len(pcm) / bars
		if e <= s {
			e = min(s+1, len(pcm))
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
		if pk > globalMax {
			globalMax = pk
		}
	}
	if globalMax > 1e-4 {
		for i := range out {
			out[i] = float32(math.Pow(float64(out[i]/globalMax), 0.72))
		}
	}
	return out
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

func greetingTitle(tr *i18n.Catalog) string {
	h := time.Now().Hour()
	switch {
	case h < 5:
		return tr.GreetLate
	case h < 12:
		return tr.GreetMorning
	case h < 18:
		return tr.GreetDay
	default:
		return tr.GreetEvening
	}
}

func sortedEmotionKeys(emotions []string) []string {
	var out []string
	for _, ek := range emotions {
		if ek == "normal" || ek == "neutral" {
			continue
		}
		out = append(out, ek)
	}
	sort.Strings(out)
	return out
}

func truncateRunes(s string, maxR int) string {
	rs := []rune(strings.ReplaceAll(s, "\n", " "))
	if len(rs) <= maxR {
		return string(rs)
	}
	return string(rs[:maxR-1]) + "…"
}
