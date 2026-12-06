// Package i18n provides shared, compile-time-checked UI localization
// (Simplified Chinese, Traditional Chinese, Japanese, English) for both
// voiceweak's TUI and GUI.
package i18n

import (
	"os"
	"strings"
)

// Lang is a configured language preference ("auto", "zh", "zh-TW", "ja", "en").
type Lang string

const (
	Auto Lang = "auto"
	ZH   Lang = "zh"
	ZHT  Lang = "zh-TW"
	JA   Lang = "ja"
	EN   Lang = "en"
)

// AllOptions lists selectable language preferences in UI order.
var AllOptions = []Lang{Auto, ZH, ZHT, JA, EN}

func isTraditionalChineseTag(s string) bool {
	// Accept BCP-47, POSIX, and common short aliases (e.g. zh-TW, zh_HK.UTF-8,
	// zh-MO, zh-Hant, zh-Hant-TW, zh-cht, zht).
	if s == "zht" || s == "zh-tw" || s == "zh_tw" || s == "cht" {
		return true
	}
	if !strings.HasPrefix(s, "zh") {
		return false
	}
	norm := strings.ReplaceAll(s, "_", "-")
	if dot := strings.IndexByte(norm, '.'); dot >= 0 {
		norm = norm[:dot]
	}
	if at := strings.IndexByte(norm, '@'); at >= 0 {
		norm = norm[:at]
	}
	for _, sub := range strings.Split(norm, "-")[1:] {
		switch sub {
		case "hant", "tw", "hk", "mo", "cht":
			return true
		}
	}
	return false
}

// Normalize coerces raw locale strings (e.g. "zh_CN.UTF-8", "zh-Hant-TW",
// "zh_HK", "ja-JP", "en") into a supported Lang preference (defaulting to Auto
// when empty or unknown).
func Normalize(raw string) Lang {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case s == "", s == "auto", s == "system":
		return Auto
	case isTraditionalChineseTag(s):
		return ZHT
	case strings.HasPrefix(s, "zh"):
		return ZH
	case strings.HasPrefix(s, "ja"), strings.HasPrefix(s, "jp"):
		return JA
	case strings.HasPrefix(s, "en"):
		return EN
	default:
		return Auto
	}
}

// DetectSystem inspects standard locale environment variables to select
// ZH, ZHT, JA, or EN.
func DetectSystem() Lang {
	for _, key := range []string{"VOICEWEAK_LANG", "LC_ALL", "LC_MESSAGES", "LANG", "LANGUAGE"} {
		v := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
		if v == "" || v == "c" || v == "posix" {
			continue
		}
		// LANGUAGE can be colon-separated ("zh_TW:zh_HK:en_US").
		for _, part := range strings.Split(v, ":") {
			part = strings.TrimSpace(part)
			if part == "" || part == "c" || part == "posix" {
				continue
			}
			if l := Normalize(part); l != Auto {
				return l
			}
		}
	}
	return EN
}

// Resolve resolves Auto into a concrete language (ZH, ZHT, JA, or EN).
func Resolve(pref Lang) Lang {
	switch pref {
	case ZH, ZHT, JA, EN:
		return pref
	default:
		return DetectSystem()
	}
}

// Next cycles through Auto -> ZH -> ZHT -> JA -> EN -> Auto (handy for TUI hotkey).
func Next(pref Lang) Lang {
	switch pref {
	case Auto:
		return ZH
	case ZH:
		return ZHT
	case ZHT:
		return JA
	case JA:
		return EN
	default:
		return Auto
	}
}

// Catalog holds every localized UI string across GUI and TUI.
type Catalog struct {
	Code Lang

	// Navigation & page titles
	NavStudio   string
	NavVoices   string
	NavDict     string
	NavAPI      string
	NavSettings string

	TitleVoices   string
	TitleDict     string
	TitleAPI      string
	TitleSettings string
	GreetLate     string
	GreetMorning  string
	GreetDay      string
	GreetEvening  string

	// Nav / header chrome
	ExpandNav    string
	CollapseNav  string
	APILive      string
	SwitchToDark string
	SwitchToLite string
	ActiveVB     string

	// Studio
	Voicebanks      string
	DicMissingShort string
	NoVBTitle       string
	NoVBDesc        string
	InstallOVPK     string
	AddOVPK         string
	MoodsFmt        string // "%s · %d moods"
	Script          string
	CharsFmt        string // "%d chars"
	ClearText       string
	ScriptPlace     string
	Samples         string
	PresetGreet     string
	PresetSponsor   string
	PresetZhApprox  string
	BuiltinDict     string
	OptEnDict       string
	OptRuDict       string
	OptZhDict       string
	Format          string
	DefaultHint     string
	Export          string
	Synthesize      string
	Synthesizing    string
	Expression      string
	Reset           string
	Speed           string
	Pitch           string
	Emotions        string
	Neutral         string
	RecentTakes     string
	ClearAll        string
	Clear           string
	ReadyFmt        string // "Ready · %.2fs audio in %s"
	SynthWithFmt    string // "Synthesizing with %s…"
	ErrNoVB         string
	ErrEmptyText    string
	ErrNoDic        string
	ErrNoTakeExport string
	SavedFileFmt    string // "Saved %s (%s)"
	ExportFailedFmt string // "Export failed: %s"
	WriteFailedFmt  string // "Write failed: %s"

	// Player bar
	ReadyToSynth  string
	NoVoicebank   string
	Replay        string
	Play          string
	Pause         string
	Stop          string
	Seek          string
	Volume        string
	MuteUnmute    string
	ToggleWave    string
	ExportAudio   string
	ShareAudio    string
	RemoveTake    string
	PlayingStatus string
	PausedStatus  string

	// Voices page
	LibraryTitle     string
	DicMissingLong    string
	DicMissingMobile  string
	DicOKFmt          string // "Dictionary OK · %s"
	ImportDic         string
	ImportDicMobile   string
	DlgDicMobileTitle string
	Refresh          string
	DiscoveredFmt    string // "Discovered %d voicebank(s)"
	InstalledToast   string // "Installed %s"
	InstallFailedFmt string // "Install failed: %s"
	ImportedDicFmt    string // "Imported %d dictionary files"
	ImportFailedFmt   string // "Import failed: %s"
	DeleteVoice       string
	ConfirmDelVBFmt   string // "Delete voicebank \"%s\" (%s) from voices_dir?"
	DeletedVBFmt      string // "Deleted %s"
	DeleteDic         string
	ConfirmDelDicFmt  string // "Delete %d dictionary files (%s) from %s?"
	DeletedDicFmt     string // "Deleted %d dictionary files"
	DeleteConfig      string
	ConfirmDelCfgFmt  string // "Delete saved config file %s and revert to defaults?"
	DeletedCfgToast   string
	DeleteFailedFmt   string // "Delete failed: %s"
	DeleteBtn         string
	CancelBtn         string
	Active            string
	DirectOVPKTitle  string
	DirectOVPKDesc   string
	PathLabel        string
	FormatLabel      string
	EmotionsLabel    string

	// Dictionary page
	DictTitle       string
	DictNotSaved    string
	DictLoadedFmt   string // "Loaded %d custom entries from %s"
	DictSavedFmt    string // "Saved %d entries · active immediately"
	DictSavedToast  string
	DictReloadToast string
	Reload          string
	SaveCSV         string
	AddEntry        string
	Add             string
	DeleteEntry     string
	PlaceSurface    string
	PlaceReading    string
	PlaceAccent     string
	PlacePOS        string
	DictHelp        string
	ColSurface      string
	ColReading      string
	ColAccent       string
	ColPOS          string
	AutoAccent      string
	DictEmpty       string

	// API page
	ServerStopped   string
	ServerStoppedSub string
	ServerRunningFmt string // "Running at http://%s"
	ServerRunningSub string
	StartServer     string
	StopServer      string
	ServerStarted   string // "API server started on %s"
	ServerStoppedT  string
	ServerFailedFmt string // "Server failed: %s"
	ServerSettings  string
	ListenAddr      string
	BearerKey       string
	BearerPlace     string
	DefaultRespFmt  string
	QuickExample    string
	CopyCurl        string
	CopiedCurl      string
	RequestLog      string
	NoRequests      string

	// Settings page
	Appearance       string
	Language         string
	LanguageDesc     string
	LangAuto         string
	Theme            string
	ThemeDesc        string
	ThemeSystem      string
	ThemeLight       string
	ThemeDark        string
	Colour           string
	ColourDesc       string
	AutoFromAvatar   string
	Hue              string
	Palette          string
	PaletteDesc      string
	PalTonalTitle    string
	PalTonalSub      string
	PalVibrantTitle  string
	PalVibrantSub    string
	PalExpressTitle  string
	PalExpressSub    string
	PalNeutralTitle  string
	PalNeutralSub    string
	PalMonoTitle     string
	PalMonoSub       string
	AvatarColorTitle string
	AvatarColorDesc  string
	WavyTitle        string
	WavyDesc         string
	ScaleTitle       string
	PathsTitle       string
	SaveConfig       string
	ConfigSavedFmt   string // "Saved %s"
	ConfigSaveErrFmt string // "Config save error: %s"
	ConfigFile       string
	NotSavedYet      string
	VoicesDir        string
	Dictionary       string
	MissingTag       string
	UserDict         string
	FFmpeg           string
	FFmpegMissing    string
	FFmpegOK         string
	AccentTheme      string
	AccentAuto       string

	// Dialog titles
	DlgExportTitle  string
	DlgInstallTitle string
	DlgDicTitle     string

	// TUI-specific labels & hints
	TUIEditMode       string
	TUINavMode        string
	TUIOutputPath     string
	TUIHintStudioNav  string
	TUIHintStudioEdit string
	TUIHintVoices     string
	TUIHintDictNav    string
	TUIHintDictAdd    string
	TUIHintAPI        string
	TUIHintSettings   string
	TUIFocusScript    string
	TUIFocusVoices    string
	TUIFocusExpr      string
	TUIFocusTakes     string
	TUICancel         string
	TUIConfirm        string
	TUIExportedFmt    string // "Exported %s (%s)"
	TUIEditingBanner  string
	TUIQuitTitle      string
	TUIQuitDesc       string
	TUIQuitWarnAPI    string
	TUIQuitWarnDict   string
	TUIQuitConfirmBtn string
	TUIQuitCancelBtn  string

	emotionMap map[string]string
}

// Get returns the concrete Catalog for pref (resolving Auto against system locale).
func Get(pref Lang) *Catalog {
	switch Resolve(pref) {
	case ZH:
		return &catZH
	case ZHT:
		return &catZHT
	case JA:
		return &catJA
	default:
		return &catEN
	}
}

// EmotionName returns a localized human-readable label for a voicebank emotion key.
// Prefixed voicebank keys (e.g. "<voice>-sweet", "<voice>-low-key") strip the
// segment before the first '-' generically when the suffix is a known emotion.
func (c *Catalog) EmotionName(key string) string {
	low := strings.ToLower(strings.TrimSpace(key))
	if v, ok := c.emotionMap[low]; ok {
		return v
	}
	if dash := strings.IndexByte(low, '-'); dash > 0 {
		if v, ok := c.emotionMap[low[dash+1:]]; ok {
			return v
		}
	}
	s := strings.ReplaceAll(low, "-", " ")
	if s == "" {
		return key
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// LangButtonLabels returns the 5 selector labels [Auto, 简体中文, 繁體中文, 日本語, English].
func (c *Catalog) LangButtonLabels() []string {
	return []string{c.LangAuto, "简体中文", "繁體中文", "日本語", "English"}
}

// PaletteText returns localized (title, subtitle) for an MD3 palette style key.
func (c *Catalog) PaletteText(style string) (string, string) {
	switch style {
	case "vibrant":
		return c.PalVibrantTitle, c.PalVibrantSub
	case "expressive":
		return c.PalExpressTitle, c.PalExpressSub
	case "neutral":
		return c.PalNeutralTitle, c.PalNeutralSub
	case "monochrome":
		return c.PalMonoTitle, c.PalMonoSub
	default:
		return c.PalTonalTitle, c.PalTonalSub
	}
}

var catEN = Catalog{
	Code: EN,

	NavStudio:   "Studio",
	NavVoices:   "Voices",
	NavDict:     "Dict",
	NavAPI:      "API",
	NavSettings: "Settings",

	TitleVoices:   "Voices",
	TitleDict:     "Dictionary",
	TitleAPI:      "OpenAI API",
	TitleSettings: "Settings",
	GreetLate:     "Up late?",
	GreetMorning:  "Good morning",
	GreetDay:      "Studio",
	GreetEvening:  "Good evening",

	ExpandNav:    "Expand navigation",
	CollapseNav:  "Collapse navigation",
	APILive:      "API live",
	SwitchToDark: "Switch to dark theme",
	SwitchToLite: "Switch to light theme",
	ActiveVB:     "Active voicebank",

	Voicebanks:      "Voicebanks",
	DicMissingShort: "MeCab dic missing — import in Voices",
	NoVBTitle:       "No voicebanks discovered yet",
	NoVBDesc:        "Install a plaintext .ovpk voicebank to start synthesizing offline.",
	InstallOVPK:     "Install .ovpk",
	AddOVPK:         "Add .ovpk",
	MoodsFmt:        "%s · %d moods",
	Script:          "Script",
	CharsFmt:        "%d chars",
	ClearText:       "Clear text",
	ScriptPlace:     "Enter text… e.g. [happy=80]Hello![/][pause=300ms][sad=70]…",
	Samples:         "Samples",
	PresetGreet:     "Greeting",
	PresetSponsor:   "Sponsor",
	PresetZhApprox:  "ZH approx",
	BuiltinDict:     "Builtin dict",
	OptEnDict:       "EN dict",
	OptRuDict:       "RU dict",
	OptZhDict:       "ZH dict",
	Format:          "Format",
	DefaultHint:     "Ctrl+Enter to synthesize",
	Export:          "Export",
	Synthesize:      "Synthesize",
	Synthesizing:    "Synthesizing…",
	Expression:      "Expression",
	Reset:           "Reset",
	Speed:           "Speed",
	Pitch:           "Pitch",
	Emotions:        "Emotions",
	Neutral:         "neutral",
	RecentTakes:     "Recent takes",
	ClearAll:        "Clear all",
	Clear:           "Clear",
	ReadyFmt:        "Ready · %.2fs audio in %s",
	SynthWithFmt:    "Synthesizing with %s…",
	ErrNoVB:         "No voicebank installed — open Voices to import a .ovpk file.",
	ErrEmptyText:    "Enter text to synthesize.",
	ErrNoDic:        "MeCab dictionary missing — open Voices to import dic/.",
	ErrNoTakeExport: "Nothing to export yet — synthesize a line first.",
	SavedFileFmt:    "Saved %s (%s)",
	ExportFailedFmt: "Export failed: %s",
	WriteFailedFmt:  "Write failed: %s",

	ReadyToSynth:  "Ready to synthesize",
	NoVoicebank:   "No voicebank",
	Replay:        "Replay",
	Play:          "Play",
	Pause:         "Pause",
	Stop:          "Stop",
	Seek:          "Seek",
	Volume:        "Volume",
	MuteUnmute:    "Mute or unmute",
	ToggleWave:    "Toggle waveform or wavy bar",
	ExportAudio:   "Export audio",
	ShareAudio:    "Share audio",
	RemoveTake:    "Remove take",
	PlayingStatus: "Playing",
	PausedStatus:  "Stopped",

	LibraryTitle:     "Standalone Voicebank & Dictionary Library",
	DicMissingLong:    "Missing — import a MeCab UniDic folder",
	DicMissingMobile:  "Missing — pick dic.zip or select dictionary files",
	DicOKFmt:          "Dictionary OK · %s",
	ImportDic:         "Import dic/",
	ImportDicMobile:   "Import dic (.zip)",
	DlgDicMobileTitle: "Select dic.zip or MeCab dictionary files",
	Refresh:          "Refresh",
	DiscoveredFmt:    "Discovered %d voicebank(s)",
	InstalledToast:   "Installed %s",
	InstallFailedFmt: "Install failed: %s",
	ImportedDicFmt:   "Imported %d dictionary files",
	ImportFailedFmt:  "Import failed: %s",
	DeleteVoice:      "Delete voicebank",
	ConfirmDelVBFmt:  "Delete voicebank %q (%s)? This removes the .ovpk file from storage.",
	DeletedVBFmt:     "Deleted %s",
	DeleteDic:        "Delete dictionary",
	ConfirmDelDicFmt: "Delete %d dictionary file(s) (%s) from %s?",
	DeletedDicFmt:    "Deleted %d dictionary file(s)",
	DeleteConfig:     "Delete config.json",
	ConfirmDelCfgFmt: "Delete saved config %s? Current defaults will be used on next launch.",
	DeletedCfgToast:  "Deleted config.json",
	DeleteFailedFmt:  "Delete failed: %s",
	DeleteBtn:        "Delete",
	CancelBtn:        "Cancel",
	Active:           "Active",
	DirectOVPKTitle:  "Direct .ovpk storage",
	DirectOVPKDesc:   ".ovpk archives store neural weights uncompressed (ZIP STORE). Installing copies the archive directly into voices_dir with no decompression penalty and half the disk footprint.",
	PathLabel:        "Path",
	FormatLabel:      "Format",
	EmotionsLabel:    "Emotions",

	DictTitle:       "Custom Pronunciation Dictionary",
	DictNotSaved:    "Not saved yet — add an entry and click Save to create user_dict.csv.",
	DictLoadedFmt:   "Loaded %d custom entries from %s",
	DictSavedFmt:    "Saved %d entries · active immediately",
	DictSavedToast:  "Saved user_dict.csv",
	DictReloadToast: "Reloaded user_dict.csv",
	Reload:          "Reload",
	SaveCSV:         "Save CSV",
	AddEntry:        "Add entry",
	Add:             "Add",
	DeleteEntry:     "Delete entry",
	PlaceSurface:    "Surface (e.g. voiceweak)",
	PlaceReading:    "Katakana or py:pinyin",
	PlaceAccent:     "Accent (0 / 4 / LHHHH)",
	PlacePOS:        "POS (名詞)",
	DictHelp:        "Longest match wins; ASCII ignores case on word boundaries. Reading accepts kana or py:pinyin (e.g. py:chong yin). Inline: {word|reading}.",
	ColSurface:      "SURFACE",
	ColReading:      "READING",
	ColAccent:       "ACCENT",
	ColPOS:          "POS",
	AutoAccent:      "auto",
	DictEmpty:       "No custom rows yet. Add a word above or run `voiceweak config init`.",

	ServerStopped:    "Server stopped",
	ServerStoppedSub: "OpenAI SDK compatible · POST /v1/audio/speech",
	ServerRunningFmt: "Running at http://%s",
	ServerRunningSub: "Endpoints: /v1/audio/speech · /v1/audio/voices · /v1/models · /health",
	StartServer:      "Start server",
	StopServer:       "Stop server",
	ServerStarted:    "API server started on %s",
	ServerStoppedT:   "API server stopped",
	ServerFailedFmt:  "Server failed: %s",
	ServerSettings:   "Server settings",
	ListenAddr:       "Listen address",
	BearerKey:        "Bearer API key (optional)",
	BearerPlace:      "Leave empty to disable auth",
	DefaultRespFmt:   "Default response_format",
	QuickExample:     "Quick example",
	CopyCurl:         "Copy curl",
	CopiedCurl:       "Copied curl command",
	RequestLog:       "Request log",
	NoRequests:       "No requests yet — start the server and send a POST to /v1/audio/speech.",

	Appearance:       "Appearance",
	Language:         "Language",
	LanguageDesc:     "Interface language shared across GUI and TUI.",
	LangAuto:         "Auto",
	Theme:            "Theme",
	ThemeDesc:        "Follow the desktop, or stay light or dark.",
	ThemeSystem:      "System",
	ThemeLight:       "Light",
	ThemeDark:        "Dark",
	Colour:           "Colour",
	ColourDesc:       "Every surface and accent in the app grows from this seed.",
	AutoFromAvatar:   "Auto from avatar",
	Hue:              "Hue",
	Palette:          "Palette",
	PaletteDesc:      "How boldly the colour is used across containers and accents.",
	PalTonalTitle:    "Tonal spot",
	PalTonalSub:      "Calm and balanced",
	PalVibrantTitle:  "Vibrant",
	PalVibrantSub:    "Bold and tinted",
	PalExpressTitle:  "Expressive",
	PalExpressSub:    "Accents drift playfully",
	PalNeutralTitle:  "Neutral",
	PalNeutralSub:    "A trace of colour",
	PalMonoTitle:     "Monochrome",
	PalMonoSub:       "No colour at all",
	AvatarColorTitle: "Colour from voicebank avatar",
	AvatarColorDesc:  "Automatically tint the MD3 palette using the active character portrait.",
	WavyTitle:        "Wavy progress mode",
	WavyDesc:         "Show an animated MD3 Expressive wavy scrubber (off = peak waveform).",
	ScaleTitle:       "Interface scale",
	PathsTitle:       "Paths & Config",
	SaveConfig:       "Save config.json",
	ConfigSavedFmt:   "Saved %s",
	ConfigSaveErrFmt: "Config save error: %s",
	ConfigFile:       "Config file",
	NotSavedYet:      "(not saved yet)",
	VoicesDir:        "Voices dir",
	Dictionary:       "Dictionary",
	MissingTag:       "(missing)",
	UserDict:         "User dict",
	FFmpeg:           "FFmpeg",
	FFmpegMissing:    "Not found (built-in: WAV, FLAC, PCM)",
	FFmpegOK:         "Available (WAV, FLAC, PCM + MP3, OPUS, OGG, AAC)",
	AccentTheme:      "Accent theme",
	AccentAuto:       "Auto (by voice)",

	DlgExportTitle:  "Export synthesized audio",
	DlgInstallTitle: "Install voicebank (.ovpk)",
	DlgDicTitle:     "Select MeCab UniDic folder",

	TUIEditMode:       "INSERT",
	TUINavMode:        "NORMAL",
	TUIOutputPath:     "Output",
	TUIHintStudioNav:  "i edit · Ctrl+S synth · e export · p play · q quit",
	TUIHintStudioEdit: "Esc done · Ctrl+S synth · Ctrl+C quit",
	TUIHintVoices:     "↑/↓ select · Enter use · r refresh · q quit",
	TUIHintDictNav:    "a add · d delete · w save · q quit",
	TUIHintDictAdd:    "Tab next · Enter add · Esc cancel",
	TUIHintAPI:        "Space start/stop · e edit · f format · q quit",
	TUIHintSettings:   "↑/↓ row · ←/→ change · w save · q quit",
	TUIFocusScript:    "Script",
	TUIFocusVoices:    "Voicebanks",
	TUIFocusExpr:      "Expression",
	TUIFocusTakes:     "Recent takes",
	TUICancel:         "Cancel",
	TUIConfirm:        "Confirm",
	TUIExportedFmt:    "Exported %s (%s)",
	TUIEditingBanner:  "Editing — press Esc to finish",
	TUIQuitTitle:      "Quit voiceweak?",
	TUIQuitDesc:       "Press Enter, Y, Q, or Ctrl+C to exit, or Esc / N to stay.",
	TUIQuitWarnAPI:    "• The local OpenAI API server is running and will stop.",
	TUIQuitWarnDict:   "• user_dict.csv has unsaved changes.",
	TUIQuitConfirmBtn: "Quit (Y)",
	TUIQuitCancelBtn:  "Cancel (Esc)",

	emotionMap: map[string]string{
		"normal":     "Normal",
		"neutral":    "Neutral",
		"happy":      "Happy",
		"angry":      "Angry",
		"enraged":    "Enraged",
		"fun":        "Fun",
		"sad":        "Sad",
		"sweet":      "Sweet",
		"powerful":   "Powerful",
		"whisper":    "Whisper",
		"overactive": "Overactive",
		"low-key":    "Low key",
	},
}

var catZH = Catalog{
	Code: ZH,

	NavStudio:   "合成",
	NavVoices:   "声库",
	NavDict:     "词典",
	NavAPI:      "接口",
	NavSettings: "设置",

	TitleVoices:   "声库管理",
	TitleDict:     "自定义词典",
	TitleAPI:      "OpenAI 接口",
	TitleSettings: "设置",
	GreetLate:     "夜深了",
	GreetMorning:  "早上好",
	GreetDay:      "语音合成",
	GreetEvening:  "晚上好",

	ExpandNav:    "展开导航栏",
	CollapseNav:  "收起导航栏",
	APILive:      "API 运行中",
	SwitchToDark: "切换深色主题",
	SwitchToLite: "切换浅色主题",
	ActiveVB:     "当前声库",

	Voicebanks:      "声库",
	DicMissingShort: "缺少 MeCab 词典 — 请前往「声库」导入",
	NoVBTitle:       "尚未发现任何声库",
	NoVBDesc:        "导入明文 .ovpk 声库包即可开始离线纯 Go 语音合成。",
	InstallOVPK:     "安装 .ovpk",
	AddOVPK:         "添加 .ovpk",
	MoodsFmt:        "%s · %d 种情绪",
	Script:          "文本",
	CharsFmt:        "%d 字",
	ClearText:       "清空文本",
	ScriptPlace:     "输入要合成的文本… 支持标签，如 [happy=80]你好[/][pause=300ms]",
	Samples:         "样例",
	PresetGreet:     "问候",
	PresetSponsor:   "赞助商",
	PresetZhApprox:  "中文近似",
	BuiltinDict:     "内置词典",
	OptEnDict:       "EN 词典",
	OptRuDict:       "RU 词典",
	OptZhDict:       "ZH 词典",
	Format:          "格式",
	DefaultHint:     "Ctrl+Enter 合成",
	Export:          "导出",
	Synthesize:      "合成试听",
	Synthesizing:    "合成中…",
	Expression:      "表现力",
	Reset:           "重置",
	Speed:           "语速",
	Pitch:           "音高",
	Emotions:        "情绪混合",
	Neutral:         "默认",
	RecentTakes:     "最近合成",
	ClearAll:        "清空全部",
	Clear:           "清空",
	ReadyFmt:        "就绪 · %.2fs 音频（耗时 %s）",
	SynthWithFmt:    "正在用 %s 合成…",
	ErrNoVB:         "未安装声库 — 请前往「声库」导入 .ovpk 文件。",
	ErrEmptyText:    "请先输入要合成的文本。",
	ErrNoDic:        "缺少 MeCab 词典 — 请前往「声库」导入 dic/ 目录。",
	ErrNoTakeExport: "暂无可导出的音频 — 请先合成一句。",
	SavedFileFmt:    "已保存 %s（%s）",
	ExportFailedFmt: "导出失败：%s",
	WriteFailedFmt:  "写入失败：%s",

	ReadyToSynth:  "准备就绪",
	NoVoicebank:   "无声库",
	Replay:        "重播",
	Play:          "播放",
	Pause:         "暂停",
	Stop:          "停止",
	Seek:          "拖动进度",
	Volume:        "音量",
	MuteUnmute:    "静音 / 取消静音",
	ToggleWave:    "切换波形图 / 波浪条",
	ExportAudio:   "导出音频",
	ShareAudio:    "分享音频",
	RemoveTake:    "删除记录",
	PlayingStatus: "播放中",
	PausedStatus:  "已停止",

	LibraryTitle:     "独立声库与分词词典库",
	DicMissingLong:    "未找到词典 — 请导入 MeCab UniDic 词典目录",
	DicMissingMobile:  "未找到词典 — 请选择 dic.zip 或多选词典文件",
	DicOKFmt:          "词典就绪 · %s",
	ImportDic:         "导入 dic/",
	ImportDicMobile:   "导入词典 (.zip)",
	DlgDicMobileTitle: "选择 dic.zip 或 MeCab 词典文件",
	Refresh:          "刷新",
	DiscoveredFmt:    "已发现 %d 个声库",
	InstalledToast:   "已安装 %s",
	InstallFailedFmt: "安装失败：%s",
	ImportedDicFmt:   "已导入 %d 个词典文件",
	ImportFailedFmt:  "导入失败：%s",
	DeleteVoice:      "删除声库",
	ConfirmDelVBFmt:  "确定删除声库 %q（%s）？将从存储目录移除该 .ovpk 文件。",
	DeletedVBFmt:     "已删除 %s",
	DeleteDic:        "删除词典",
	ConfirmDelDicFmt: "确定删除 %[3]s 中的 %[1]d 个词典文件（%[2]s）？",
	DeletedDicFmt:    "已删除 %d 个词典文件",
	DeleteConfig:     "删除 config.json",
	ConfirmDelCfgFmt: "确定删除配置文件 %s？下次启动将恢复默认设置。",
	DeletedCfgToast:  "已删除 config.json",
	DeleteFailedFmt:  "删除失败：%s",
	DeleteBtn:        "删除",
	CancelBtn:        "取消",
	Active:           "当前",
	DirectOVPKTitle:  "直读 .ovpk 存储",
	DirectOVPKDesc:   ".ovpk 内的神经网络权重本身采用无压缩 ZIP STORE 存放。安装时会直接复制到 voices_dir，无解压开销且节省一半磁盘空间。",
	PathLabel:        "路径",
	FormatLabel:      "格式",
	EmotionsLabel:    "情绪",

	DictTitle:       "自定义发音词典",
	DictNotSaved:    "尚未保存 — 添加词条后点击保存即可生成 user_dict.csv。",
	DictLoadedFmt:   "已从 %[2]s 加载 %[1]d 条自定义词条",
	DictSavedFmt:    "已保存 %d 条词条 · 即时生效",
	DictSavedToast:  "已保存 user_dict.csv",
	DictReloadToast: "已重载 user_dict.csv",
	Reload:          "重载",
	SaveCSV:         "保存 CSV",
	AddEntry:        "添加词条",
	Add:             "添加",
	DeleteEntry:     "删除词条",
	PlaceSurface:    "原词（如 voiceweak）",
	PlaceReading:    "片假名 或 py:拼音",
	PlaceAccent:     "重音（0 / 4 / LHHHH）",
	PlacePOS:        "词性（名詞）",
	DictHelp:        "按最长词条优先匹配；英文部分不区分大小写并校验词边界。读音支持假名或 py:拼音（如 py:chong yin）；行内临时注音：{词|读音}。",
	ColSurface:      "原词",
	ColReading:      "读音",
	ColAccent:       "重音",
	ColPOS:          "词性",
	AutoAccent:      "自动",
	DictEmpty:       "暂无自定义词条。可在上方添加，或运行 `voiceweak config init` 生成模板。",

	ServerStopped:    "服务已停止",
	ServerStoppedSub: "兼容 OpenAI SDK · POST /v1/audio/speech",
	ServerRunningFmt: "运行于 http://%s",
	ServerRunningSub: "端点：/v1/audio/speech · /v1/audio/voices · /v1/models · /health",
	StartServer:      "启动服务",
	StopServer:       "停止服务",
	ServerStarted:    "API 服务已启动：%s",
	ServerStoppedT:   "API 服务已停止",
	ServerFailedFmt:  "启动失败：%s",
	ServerSettings:   "服务配置",
	ListenAddr:       "监听地址",
	BearerKey:        "Bearer API Key（可选）",
	BearerPlace:      "留空则不启用鉴权",
	DefaultRespFmt:   "默认 response_format",
	QuickExample:     "调用示例",
	CopyCurl:         "复制 curl",
	CopiedCurl:       "已复制 curl 命令",
	RequestLog:       "请求日志",
	NoRequests:       "暂无请求 — 启动服务后向 /v1/audio/speech 发送 POST 即可。",

	Appearance:       "外观",
	Language:         "界面语言",
	LanguageDesc:     "GUI 与 TUI 共用此语言设置。",
	LangAuto:         "自动",
	Theme:            "主题模式",
	ThemeDesc:        "跟随系统，或固定为浅色 / 深色。",
	ThemeSystem:      "跟随系统",
	ThemeLight:       "浅色",
	ThemeDark:        "深色",
	Colour:           "主题色",
	ColourDesc:       "界面中所有背景层级与强调色均由此种子色生成。",
	AutoFromAvatar:   "跟随声库头像",
	Hue:              "色相",
	Palette:          "调色风格",
	PaletteDesc:      "控制容器背景与辅助色的鲜艳程度。",
	PalTonalTitle:    "柔和协调",
	PalTonalSub:      "平衡耐看",
	PalVibrantTitle:  "鲜明饱满",
	PalVibrantSub:    "高饱和染色",
	PalExpressTitle:  "灵动表现",
	PalExpressSub:    "辅色富有跳脱感",
	PalNeutralTitle:  "中性淡雅",
	PalNeutralSub:    "仅保留微弱色调",
	PalMonoTitle:     "纯粹黑白",
	PalMonoSub:       "无彩色灰阶",
	AvatarColorTitle: "跟随声库头像取色",
	AvatarColorDesc:  "切换角色时自动从立绘头像提取 Material 3 配色。",
	WavyTitle:        "波浪进度条模式",
	WavyDesc:         "播放时显示 MD3 动态波浪条（关闭则显示真实峰值波形）。",
	ScaleTitle:       "界面缩放",
	PathsTitle:       "路径与配置",
	SaveConfig:       "保存 config.json",
	ConfigSavedFmt:   "已保存 %s",
	ConfigSaveErrFmt: "保存配置失败：%s",
	ConfigFile:       "配置文件",
	NotSavedYet:      "（尚未保存）",
	VoicesDir:        "声库目录",
	Dictionary:       "分词词典",
	MissingTag:       "（缺失）",
	UserDict:         "用户词典",
	FFmpeg:           "FFmpeg",
	FFmpegMissing:    "未检测到（内置纯 Go：WAV、FLAC、PCM）",
	FFmpegOK:         "可用（内置 WAV/FLAC/PCM + MP3/OPUS/OGG/AAC）",
	AccentTheme:      "强调色方案",
	AccentAuto:       "自动（随声库）",

	DlgExportTitle:  "导出合成音频",
	DlgInstallTitle: "安装声库（.ovpk）",
	DlgDicTitle:     "选择 MeCab UniDic 词典目录",

	TUIEditMode:       "编辑",
	TUINavMode:        "浏览",
	TUIOutputPath:     "输出路径",
	TUIHintStudioNav:  "i 编辑 · Ctrl+S 合成 · e 导出 · p 播放 · q 退出",
	TUIHintStudioEdit: "Esc 完成 · Ctrl+S 合成 · Ctrl+C 退出",
	TUIHintVoices:     "↑/↓ 选择 · Enter 使用 · r 刷新 · q 退出",
	TUIHintDictNav:    "a 新增 · d 删除 · w 保存 · q 退出",
	TUIHintDictAdd:    "Tab 下一栏 · Enter 添加 · Esc 取消",
	TUIHintAPI:        "Space 启停 · e 编辑 · f 格式 · q 退出",
	TUIHintSettings:   "↑/↓ 选择 · ←/→ 切换 · w 保存 · q 退出",
	TUIFocusScript:    "文本编辑",
	TUIFocusVoices:    "声库选择",
	TUIFocusExpr:      "表现力与情绪",
	TUIFocusTakes:     "最近合成",
	TUICancel:         "取消",
	TUIConfirm:        "确认",
	TUIExportedFmt:    "已导出 %s（%s）",
	TUIEditingBanner:  "正在编辑 — 按 Esc 完成",
	TUIQuitTitle:      "确认退出 voiceweak？",
	TUIQuitDesc:       "按 Enter、Y、Q 或 Ctrl+C 退出，按 Esc / N 取消。",
	TUIQuitWarnAPI:    "• 本地 OpenAI API 服务正在运行，退出后将会停止。",
	TUIQuitWarnDict:   "• user_dict.csv 存在尚未保存的修改。",
	TUIQuitConfirmBtn: "退出 (Y)",
	TUIQuitCancelBtn:  "取消 (Esc)",

	emotionMap: map[string]string{
		"normal":     "标准",
		"neutral":    "标准",
		"happy":      "开心",
		"angry":      "生气",
		"enraged":    "暴怒",
		"fun":        "愉快",
		"sad":        "悲伤",
		"sweet":      "甜美",
		"powerful":   "有力",
		"whisper":    "耳语",
		"overactive": "元气",
		"low-key":    "低沉",
	},
}

var catZHT = Catalog{
	Code: ZHT,

	NavStudio:   "合成",
	NavVoices:   "聲庫",
	NavDict:     "詞典",
	NavAPI:      "API",
	NavSettings: "設定",

	TitleVoices:   "聲庫管理",
	TitleDict:     "自訂詞典",
	TitleAPI:      "OpenAI API",
	TitleSettings: "設定",
	GreetLate:     "夜深了",
	GreetMorning:  "早安",
	GreetDay:      "語音合成",
	GreetEvening:  "晚安",

	ExpandNav:    "展開導覽列",
	CollapseNav:  "收合導覽列",
	APILive:      "API 執行中",
	SwitchToDark: "切換深色主題",
	SwitchToLite: "切換淺色主題",
	ActiveVB:     "目前聲庫",

	Voicebanks:      "聲庫",
	DicMissingShort: "缺少 MeCab 詞典 — 請前往「聲庫」匯入",
	NoVBTitle:       "尚未找到任何聲庫",
	NoVBDesc:        "匯入明文 .ovpk 聲庫檔即可開始離線純 Go 語音合成。",
	InstallOVPK:     "安裝 .ovpk",
	AddOVPK:         "新增 .ovpk",
	MoodsFmt:        "%s · %d 種情緒",
	Script:          "文字",
	CharsFmt:        "%d 字",
	ClearText:       "清空文字",
	ScriptPlace:     "輸入要合成的文字… 支援標籤，如 [happy=80]你好[/][pause=300ms]",
	Samples:         "範例",
	PresetGreet:     "問候",
	PresetSponsor:   "贊助商",
	PresetZhApprox:  "中文近似",
	BuiltinDict:     "內建詞典",
	OptEnDict:       "EN 詞典",
	OptRuDict:       "RU 詞典",
	OptZhDict:       "ZH 詞典",
	Format:          "格式",
	DefaultHint:     "Ctrl+Enter 合成",
	Export:          "匯出",
	Synthesize:      "合成試聽",
	Synthesizing:    "合成中…",
	Expression:      "表現力",
	Reset:           "重設",
	Speed:           "語速",
	Pitch:           "音高",
	Emotions:        "情緒混合",
	Neutral:         "預設",
	RecentTakes:     "最近合成",
	ClearAll:        "清空全部",
	Clear:           "清空",
	ReadyFmt:        "就緒 · %.2fs 音訊（耗時 %s）",
	SynthWithFmt:    "正在使用 %s 合成…",
	ErrNoVB:         "未安裝聲庫 — 請前往「聲庫」匯入 .ovpk 檔案。",
	ErrEmptyText:    "請先輸入要合成的文字。",
	ErrNoDic:        "缺少 MeCab 詞典 — 請前往「聲庫」匯入 dic/ 目錄。",
	ErrNoTakeExport: "尚無可匯出的音訊 — 請先合成一句。",
	SavedFileFmt:    "已儲存 %s（%s）",
	ExportFailedFmt: "匯出失敗：%s",
	WriteFailedFmt:  "寫入失敗：%s",

	ReadyToSynth:  "準備就緒",
	NoVoicebank:   "無聲庫",
	Replay:        "重播",
	Play:          "播放",
	Pause:         "暫停",
	Stop:          "停止",
	Seek:          "拖曳進度",
	Volume:        "音量",
	MuteUnmute:    "靜音 / 取消靜音",
	ToggleWave:    "切換波形圖 / 波浪條",
	ExportAudio:   "匯出音訊",
	ShareAudio:    "分享音訊",
	RemoveTake:    "刪除紀錄",
	PlayingStatus: "播放中",
	PausedStatus:  "已停止",

	LibraryTitle:      "獨立聲庫與分詞詞典庫",
	DicMissingLong:    "找不到詞典 — 請匯入 MeCab UniDic 詞典目錄",
	DicMissingMobile:  "找不到詞典 — 請選擇 dic.zip 或多選詞典檔案",
	DicOKFmt:          "詞典就緒 · %s",
	ImportDic:         "匯入 dic/",
	ImportDicMobile:   "匯入詞典 (.zip)",
	DlgDicMobileTitle: "選擇 dic.zip 或 MeCab 詞典檔案",
	Refresh:           "重新整理",
	DiscoveredFmt:     "已找到 %d 個聲庫",
	InstalledToast:    "已安裝 %s",
	InstallFailedFmt:  "安裝失敗：%s",
	ImportedDicFmt:    "已匯入 %d 個詞典檔案",
	ImportFailedFmt:   "匯入失敗：%s",
	DeleteVoice:       "刪除聲庫",
	ConfirmDelVBFmt:   "確定要刪除聲庫 %q（%s）嗎？將會從儲存目錄移除該 .ovpk 檔案。",
	DeletedVBFmt:      "已刪除 %s",
	DeleteDic:         "刪除詞典",
	ConfirmDelDicFmt:  "確定要刪除 %[3]s 中的 %[1]d 個詞典檔案（%[2]s）嗎？",
	DeletedDicFmt:     "已刪除 %d 個詞典檔案",
	DeleteConfig:      "刪除 config.json",
	ConfirmDelCfgFmt:  "確定要刪除設定檔 %s 嗎？下次啟動時將恢復預設設定。",
	DeletedCfgToast:   "已刪除 config.json",
	DeleteFailedFmt:   "刪除失敗：%s",
	DeleteBtn:         "刪除",
	CancelBtn:         "取消",
	Active:            "使用中",
	DirectOVPKTitle:   "直讀 .ovpk 儲存",
	DirectOVPKDesc:    ".ovpk 內的類神經網路權重本身以無壓縮 ZIP STORE 存放。安裝時會直接複製到 voices_dir，無解壓縮負擔並可節省一半磁碟空間。",
	PathLabel:         "路徑",
	FormatLabel:       "格式",
	EmotionsLabel:     "情緒",

	DictTitle:       "自訂發音詞典",
	DictNotSaved:    "尚未儲存 — 新增詞條後點擊儲存即可產生 user_dict.csv。",
	DictLoadedFmt:   "已從 %[2]s 載入 %[1]d 筆自訂詞條",
	DictSavedFmt:    "已儲存 %d 筆詞條 · 即時生效",
	DictSavedToast:  "已儲存 user_dict.csv",
	DictReloadToast: "已重新載入 user_dict.csv",
	Reload:          "重新載入",
	SaveCSV:         "儲存 CSV",
	AddEntry:        "新增詞條",
	Add:             "新增",
	DeleteEntry:     "刪除詞條",
	PlaceSurface:    "原詞（如 voiceweak）",
	PlaceReading:    "片假名 或 py:拼音",
	PlaceAccent:     "重音（0 / 4 / LHHHH）",
	PlacePOS:        "詞性（名詞）",
	DictHelp:        "依最長詞條優先比對；英文部分不分大小寫並檢查詞邊界。讀音支援假名或 py:拼音（如 py:chong yin）；行內臨時注音：{詞|讀音}。",
	ColSurface:      "原詞",
	ColReading:      "讀音",
	ColAccent:       "重音",
	ColPOS:          "詞性",
	AutoAccent:      "自動",
	DictEmpty:       "尚無自訂詞條。可在上方新增，或執行 `voiceweak config init` 產生範本。",

	ServerStopped:    "服務已停止",
	ServerStoppedSub: "相容 OpenAI SDK · POST /v1/audio/speech",
	ServerRunningFmt: "執行於 http://%s",
	ServerRunningSub: "端點：/v1/audio/speech · /v1/audio/voices · /v1/models · /health",
	StartServer:      "啟動服務",
	StopServer:       "停止服務",
	ServerStarted:    "API 服務已啟動：%s",
	ServerStoppedT:   "API 服務已停止",
	ServerFailedFmt:  "啟動失敗：%s",
	ServerSettings:   "服務設定",
	ListenAddr:       "監聽位址",
	BearerKey:        "Bearer API Key（選填）",
	BearerPlace:      "留空則不啟用驗證",
	DefaultRespFmt:   "預設 response_format",
	QuickExample:     "呼叫範例",
	CopyCurl:         "複製 curl",
	CopiedCurl:       "已複製 curl 指令",
	RequestLog:       "請求紀錄",
	NoRequests:       "尚無請求 — 啟動服務後向 /v1/audio/speech 發送 POST 即可。",

	Appearance:       "外觀",
	Language:         "介面語言",
	LanguageDesc:     "GUI 與 TUI 共用此語言設定。",
	LangAuto:         "自動",
	Theme:            "主題模式",
	ThemeDesc:        "跟隨系統，或固定為淺色 / 深色。",
	ThemeSystem:      "跟隨系統",
	ThemeLight:       "淺色",
	ThemeDark:        "深色",
	Colour:           "主題色",
	ColourDesc:       "介面中所有背景層級與強調色皆由此種子色產生。",
	AutoFromAvatar:   "跟隨聲庫頭像",
	Hue:              "色相",
	Palette:          "調色風格",
	PaletteDesc:      "控制容器背景與輔助色的鮮豔程度。",
	PalTonalTitle:    "柔和協調",
	PalTonalSub:      "平衡耐看",
	PalVibrantTitle:  "鮮明飽滿",
	PalVibrantSub:    "高飽和染色",
	PalExpressTitle:  "靈動表現",
	PalExpressSub:    "輔色富有趣味變化",
	PalNeutralTitle:  "中性淡雅",
	PalNeutralSub:    "僅保留微弱色調",
	PalMonoTitle:     "純粹黑白",
	PalMonoSub:       "無彩色灰階",
	AvatarColorTitle: "跟隨聲庫頭像取色",
	AvatarColorDesc:  "切換角色時自動從立繪頭像擷取 Material 3 配色。",
	WavyTitle:        "波浪進度條模式",
	WavyDesc:         "播放時顯示 MD3 動態波浪條（關閉則顯示真實峰值波形）。",
	ScaleTitle:       "介面縮放",
	PathsTitle:       "路徑與設定",
	SaveConfig:       "儲存 config.json",
	ConfigSavedFmt:   "已儲存 %s",
	ConfigSaveErrFmt: "儲存設定失敗：%s",
	ConfigFile:       "設定檔",
	NotSavedYet:      "（尚未儲存）",
	VoicesDir:        "聲庫目錄",
	Dictionary:       "分詞詞典",
	MissingTag:       "（缺少）",
	UserDict:         "使用者詞典",
	FFmpeg:           "FFmpeg",
	FFmpegMissing:    "未偵測到（內建純 Go：WAV、FLAC、PCM、MP3）",
	FFmpegOK:         "可用（內建 WAV/FLAC/PCM/MP3 + OPUS/OGG/AAC）",
	AccentTheme:      "強調色方案",
	AccentAuto:       "自動（隨聲庫）",

	DlgExportTitle:  "匯出合成音訊",
	DlgInstallTitle: "安裝聲庫（.ovpk）",
	DlgDicTitle:     "選擇 MeCab UniDic 詞典目錄",

	TUIEditMode:       "編輯",
	TUINavMode:        "瀏覽",
	TUIOutputPath:     "輸出路徑",
	TUIHintStudioNav:  "i 編輯 · Ctrl+S 合成 · e 匯出 · p 播放 · q 離開",
	TUIHintStudioEdit: "Esc 完成 · Ctrl+S 合成 · Ctrl+C 離開",
	TUIHintVoices:     "↑/↓ 選擇 · Enter 使用 · r 重整 · q 離開",
	TUIHintDictNav:    "a 新增 · d 刪除 · w 儲存 · q 離開",
	TUIHintDictAdd:    "Tab 下一欄 · Enter 新增 · Esc 取消",
	TUIHintAPI:        "Space 啟停 · e 編輯 · f 格式 · q 離開",
	TUIHintSettings:   "↑/↓ 選擇 · ←/→ 切換 · w 儲存 · q 離開",
	TUIFocusScript:    "文字編輯",
	TUIFocusVoices:    "聲庫選擇",
	TUIFocusExpr:      "表現力與情緒",
	TUIFocusTakes:     "最近合成",
	TUICancel:         "取消",
	TUIConfirm:        "確認",
	TUIExportedFmt:    "已匯出 %s（%s）",
	TUIEditingBanner:  "正在編輯 — 按 Esc 完成",
	TUIQuitTitle:      "確定要離開 voiceweak 嗎？",
	TUIQuitDesc:       "按 Enter、Y、Q 或 Ctrl+C 離開，按 Esc / N 取消。",
	TUIQuitWarnAPI:    "• 本機 OpenAI API 服務正在執行，離開後將會停止。",
	TUIQuitWarnDict:   "• user_dict.csv 尚有未儲存的變更。",
	TUIQuitConfirmBtn: "離開 (Y)",
	TUIQuitCancelBtn:  "取消 (Esc)",

	emotionMap: map[string]string{
		"normal":     "標準",
		"neutral":    "標準",
		"happy":      "開心",
		"angry":      "生氣",
		"enraged":    "暴怒",
		"fun":        "愉快",
		"sad":        "悲傷",
		"sweet":      "甜美",
		"powerful":   "有力",
		"whisper":    "耳語",
		"overactive": "元氣",
		"low-key":    "低沉",
	},
}

var catJA = Catalog{
	Code: JA,

	NavStudio:   "スタジオ",
	NavVoices:   "話者",
	NavDict:     "辞書",
	NavAPI:      "API",
	NavSettings: "設定",

	TitleVoices:   "ボイスバンク",
	TitleDict:     "ユーザー辞書",
	TitleAPI:      "OpenAI API",
	TitleSettings: "設定",
	GreetLate:     "こんばんは",
	GreetMorning:  "おはようございます",
	GreetDay:      "スタジオ",
	GreetEvening:  "こんばんは",

	ExpandNav:    "ナビを展開",
	CollapseNav:  "ナビを折りたたむ",
	APILive:      "API 稼働中",
	SwitchToDark: "ダークテーマに切替",
	SwitchToLite: "ライトテーマに切替",
	ActiveVB:     "選択中の話者",

	Voicebanks:      "話者",
	DicMissingShort: "MeCab 辞書なし — 「話者」から導入してください",
	NoVBTitle:       "ボイスバンクが見つかりません",
	NoVBDesc:        "平文の .ovpk を導入するとオフラインで音声合成できます。",
	InstallOVPK:     ".ovpk を導入",
	AddOVPK:         ".ovpk 追加",
	MoodsFmt:        "%s · 感情 %d 種",
	Script:          "セリフ",
	CharsFmt:        "%d 文字",
	ClearText:       "クリア",
	ScriptPlace:     "テキストを入力… 例: [happy=80]こんにちは！[/][pause=300ms]",
	Samples:         "例文",
	PresetGreet:     "挨拶",
	PresetSponsor:   "番組提供",
	PresetZhApprox:  "中国語近似",
	BuiltinDict:     "内蔵辞書",
	OptEnDict:       "EN 辞書",
	OptRuDict:       "RU 辞書",
	OptZhDict:       "ZH 辞書",
	Format:          "形式",
	DefaultHint:     "Ctrl+Enter で合成",
	Export:          "書き出し",
	Synthesize:      "合成・再生",
	Synthesizing:    "合成中…",
	Expression:      "表現",
	Reset:           "リセット",
	Speed:           "話速",
	Pitch:           "ピッチ",
	Emotions:        "感情ブレンド",
	Neutral:         "標準",
	RecentTakes:     "最近のテイク",
	ClearAll:        "すべて削除",
	Clear:           "クリア",
	ReadyFmt:        "完了 · %.2f秒（処理 %s）",
	SynthWithFmt:    "%s で合成中…",
	ErrNoVB:         "話者が未導入です。「話者」から .ovpk を追加してください。",
	ErrEmptyText:    "テキストを入力してください。",
	ErrNoDic:        "MeCab 辞書がありません。「話者」から dic/ を導入してください。",
	ErrNoTakeExport: "書き出す音声がありません。先に合成してください。",
	SavedFileFmt:    "%s を保存しました（%s）",
	ExportFailedFmt: "書き出し失敗: %s",
	WriteFailedFmt:  "保存失敗: %s",

	ReadyToSynth:  "合成待機中",
	NoVoicebank:   "話者なし",
	Replay:        "最初から再生",
	Play:          "再生",
	Pause:         "一時停止",
	Stop:          "停止",
	Seek:          "シーク",
	Volume:        "音量",
	MuteUnmute:    "ミュート切替",
	ToggleWave:    "波形 / ウェーブ切替",
	ExportAudio:   "音声を保存",
	ShareAudio:    "音声を共有",
	RemoveTake:    "削除",
	PlayingStatus: "再生中",
	PausedStatus:  "停止中",

	LibraryTitle:     "ボイスバンク・辞書ライブラリ",
	DicMissingLong:    "未導入 — MeCab UniDic フォルダを導入してください",
	DicMissingMobile:  "未導入 — dic.zip または辞書ファイルを選択してください",
	DicOKFmt:          "辞書 OK · %s",
	ImportDic:         "dic/ を導入",
	ImportDicMobile:   "辞書を導入 (.zip)",
	DlgDicMobileTitle: "dic.zip または MeCab 辞書ファイルを選択",
	Refresh:          "更新",
	DiscoveredFmt:    "%d 件の話者を検出",
	InstalledToast:   "%s を導入しました",
	InstallFailedFmt: "導入失敗: %s",
	ImportedDicFmt:   "辞書ファイル %d 件を導入しました",
	ImportFailedFmt:  "導入失敗: %s",
	DeleteVoice:      "ボイスバンクを削除",
	ConfirmDelVBFmt:  "ボイスバンク %q（%s）を削除しますか？.ovpk ファイルがストレージから削除されます。",
	DeletedVBFmt:     "%s を削除しました",
	DeleteDic:        "辞書を削除",
	ConfirmDelDicFmt: "%[3]s の辞書ファイル %[1]d 件（%[2]s）を削除しますか？",
	DeletedDicFmt:    "辞書ファイル %d 件を削除しました",
	DeleteConfig:     "config.json を削除",
	ConfirmDelCfgFmt: "保存済みの設定ファイル %s を削除しますか？次回起動時に初期設定へ戻ります。",
	DeletedCfgToast:  "config.json を削除しました",
	DeleteFailedFmt:  "削除失敗: %s",
	DeleteBtn:        "削除",
	CancelBtn:        "キャンセル",
	Active:           "使用中",
	DirectOVPKTitle:  ".ovpk 直接読み込み",
	DirectOVPKDesc:   ".ovpk 内の重みファイルは無圧縮（ZIP STORE）です。展開せず voices_dir へそのままコピーするため、解凍負荷がなく容量も約半分に抑えられます。",
	PathLabel:        "パス",
	FormatLabel:      "形式",
	EmotionsLabel:    "感情",

	DictTitle:       "カスタム発音辞書",
	DictNotSaved:    "未保存 — 項目を追加して保存すると user_dict.csv を作成します。",
	DictLoadedFmt:   "%[2]s から %[1]d 件を読み込みました",
	DictSavedFmt:    "%d 件を保存しました · 即時反映",
	DictSavedToast:  "user_dict.csv を保存しました",
	DictReloadToast: "user_dict.csv を再読込しました",
	Reload:          "再読込",
	SaveCSV:         "CSV 保存",
	AddEntry:        "項目を追加",
	Add:             "追加",
	DeleteEntry:     "削除",
	PlaceSurface:    "表記（例: voiceweak）",
	PlaceReading:    "カタカナ / py:ピンイン",
	PlaceAccent:     "アクセント（0 / 4 / LHHHH）",
	PlacePOS:        "品詞（名詞）",
	DictHelp:        "最長一致で適用。英字は大文字小文字を区別せず単語境界で一致。読みは仮名または py:ピンイン対応。文中指定: {語|読み}。",
	ColSurface:      "表記",
	ColReading:      "読み",
	ColAccent:       "アクセント",
	ColPOS:          "品詞",
	AutoAccent:      "自動",
	DictEmpty:       "登録はまだありません。上から追加するか `voiceweak config init` を実行してください。",

	ServerStopped:    "サーバー停止中",
	ServerStoppedSub: "OpenAI SDK 互換 · POST /v1/audio/speech",
	ServerRunningFmt: "稼働中: http://%s",
	ServerRunningSub: "エンドポイント: /v1/audio/speech · /v1/audio/voices · /v1/models · /health",
	StartServer:      "起動",
	StopServer:       "停止",
	ServerStarted:    "API サーバーを起動しました: %s",
	ServerStoppedT:   "API サーバーを停止しました",
	ServerFailedFmt:  "起動失敗: %s",
	ServerSettings:   "サーバー設定",
	ListenAddr:       "待受アドレス",
	BearerKey:        "Bearer API キー（任意）",
	BearerPlace:      "空欄で認証なし",
	DefaultRespFmt:   "既定の response_format",
	QuickExample:     "呼び出し例",
	CopyCurl:         "curl をコピー",
	CopiedCurl:       "curl コマンドをコピーしました",
	RequestLog:       "リクエストログ",
	NoRequests:       "リクエストはまだありません。起動後に /v1/audio/speech へ POST してください。",

	Appearance:       "外観",
	Language:         "表示言語",
	LanguageDesc:     "GUI と TUI で共通の言語設定です。",
	LangAuto:         "自動",
	Theme:            "テーマ",
	ThemeDesc:        "システム設定に従うか、ライト／ダークを固定します。",
	ThemeSystem:      "システム",
	ThemeLight:       "ライト",
	ThemeDark:        "ダーク",
	Colour:           "カラー",
	ColourDesc:       "すべての背景とアクセントはこのシード色から生成されます。",
	AutoFromAvatar:   "アバター連動",
	Hue:              "色相",
	Palette:          "パレット",
	PaletteDesc:      "コンテナとアクセントの色味の強さを選びます。",
	PalTonalTitle:    "Tonal spot",
	PalTonalSub:      "落ち着いたバランス",
	PalVibrantTitle:  "Vibrant",
	PalVibrantSub:    "鮮やかでくっきり",
	PalExpressTitle:  "Expressive",
	PalExpressSub:    "遊び心ある配色",
	PalNeutralTitle:  "Neutral",
	PalNeutralSub:    "ほのかな色味",
	PalMonoTitle:     "Monochrome",
	PalMonoSub:       "モノトーン",
	AvatarColorTitle: "話者アバターから配色",
	AvatarColorDesc:  "選択中のキャラクター画像から Material 3 配色を自動抽出します。",
	WavyTitle:        "ウェーブ再生バー",
	WavyDesc:         "再生中に波打つ MD3 バーを表示（オフで波形ピーク表示）。",
	ScaleTitle:       "表示倍率",
	PathsTitle:       "パスと設定",
	SaveConfig:       "config.json を保存",
	ConfigSavedFmt:   "%s を保存しました",
	ConfigSaveErrFmt: "設定の保存に失敗: %s",
	ConfigFile:       "設定ファイル",
	NotSavedYet:      "（未保存）",
	VoicesDir:        "話者フォルダ",
	Dictionary:       "MeCab 辞書",
	MissingTag:       "（未検出）",
	UserDict:         "ユーザー辞書",
	FFmpeg:           "FFmpeg",
	FFmpegMissing:    "未検出（内蔵: WAV, FLAC, PCM）",
	FFmpegOK:         "利用可能（WAV/FLAC/PCM + MP3/OPUS/OGG/AAC）",
	AccentTheme:      "アクセント色",
	AccentAuto:       "自動（話者連動）",

	DlgExportTitle:  "音声ファイルを書き出す",
	DlgInstallTitle: "ボイスバンク（.ovpk）を導入",
	DlgDicTitle:     "MeCab UniDic フォルダを選択",

	TUIEditMode:       "入力",
	TUINavMode:        "操作",
	TUIOutputPath:     "保存先",
	TUIHintStudioNav:  "i 入力 · Ctrl+S 合成 · e 保存 · p 再生 · q 終了",
	TUIHintStudioEdit: "Esc 確定 · Ctrl+S 合成 · Ctrl+C 終了",
	TUIHintVoices:     "↑/↓ 選択 · Enter 決定 · r 更新 · q 終了",
	TUIHintDictNav:    "a 追加 · d 削除 · w 保存 · q 終了",
	TUIHintDictAdd:    "Tab 次へ · Enter 追加 · Esc 取消",
	TUIHintAPI:        "Space 起動/停止 · e 編集 · f 形式 · q 終了",
	TUIHintSettings:   "↑/↓ 選択 · ←/→ 変更 · w 保存 · q 終了",
	TUIFocusScript:    "セリフ",
	TUIFocusVoices:    "話者",
	TUIFocusExpr:      "表現・感情",
	TUIFocusTakes:     "最近のテイク",
	TUICancel:         "キャンセル",
	TUIConfirm:        "確定",
	TUIExportedFmt:    "%s を書き出しました（%s）",
	TUIEditingBanner:  "編集中 — Esc で確定",
	TUIQuitTitle:      "voiceweak を終了しますか？",
	TUIQuitDesc:       "Enter・Y・Q・Ctrl+C で終了、Esc・N でキャンセルします。",
	TUIQuitWarnAPI:    "• ローカル OpenAI API サーバーは終了時に停止します。",
	TUIQuitWarnDict:   "• user_dict.csv に未保存の変更があります。",
	TUIQuitConfirmBtn: "終了 (Y)",
	TUIQuitCancelBtn:  "キャンセル (Esc)",

	emotionMap: map[string]string{
		"normal":     "標準",
		"neutral":    "標準",
		"happy":      "うれしい",
		"angry":      "怒り",
		"enraged":    "激怒",
		"fun":        "楽しい",
		"sad":        "悲しみ",
		"sweet":      "甘い",
		"powerful":   "パワフル",
		"whisper":    "ささやき",
		"overactive": "ハイテンション",
		"low-key":    "ローテンション",
	},
}
