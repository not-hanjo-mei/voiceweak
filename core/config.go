package syllafmt

// config.go — standalone paths, portable-mode detection, JSON config file,
// direct .ovpk installation, dic import, and fast voicebank/emotion listing
// without requiring a legacy external directory layout.

import (
	"archive/zip"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// GUIPrefs stores optional Material Design 3 appearance preferences for the GUI.
type GUIPrefs struct {
	ThemeMode       string  `json:"theme_mode,omitempty"`        // "system", "light", "dark"
	SeedColor       string  `json:"seed_color,omitempty"`        // hex e.g. "#D81B60"
	PaletteStyle    string  `json:"palette_style,omitempty"`     // "tonal", "vibrant", "expressive", "neutral", "monochrome"
	ColorFromAvatar *bool   `json:"color_from_avatar,omitempty"` // default true
	Zoom            float64 `json:"zoom,omitempty"`              // 0.8..1.5, default 1.0
}

// Config holds user-configurable defaults persisted in config.json.
type Config struct {
	VoicesDir        string    `json:"voices_dir,omitempty"`
	DicDir           string    `json:"dic_dir,omitempty"`
	UserDic          string    `json:"user_dic,omitempty"`
	StorageDir       string    `json:"storage_dir,omitempty"` // optional legacy .sylapack dir
	OutputDir        string    `json:"output_dir,omitempty"`
	DefaultNarrator  string    `json:"default_narrator,omitempty"`
	DefaultEmotion   string    `json:"default_emotion,omitempty"`
	DefaultFormat    string    `json:"default_format,omitempty"` // wav, flac, pcm, mp3, opus, ogg, aac
	DefaultSpeed     int       `json:"default_speed,omitempty"`
	DefaultPitch     int       `json:"default_pitch,omitempty"`
	EnglishKatakana *bool     `json:"english_katakana,omitempty"` // default true
	RussianKatakana *bool     `json:"russian_katakana,omitempty"` // default true
	InlineTags      *bool     `json:"inline_tags,omitempty"`      // default true
	ZhApprox        bool      `json:"zh_approx,omitempty"`        // default false
	Language         string    `json:"language,omitempty"`           // "auto", "zh", "ja", "en"
	GUI              *GUIPrefs `json:"gui,omitempty"`

	// LoadedFrom records the config file path used (empty if defaults only).
	LoadedFrom string `json:"-"`
	// Portable reports whether portable (exe-adjacent) layout was detected.
	Portable bool `json:"-"`
}

// SynthOptions controls optional frontend/text normalization behaviors.
type SynthOptions struct {
	VoicesDir        string
	DicDir           string
	UserDic          string // path to plain-text user_dict.csv (or MeCab .dic)
	StorageDir      string // optional legacy storage dir
	EnglishKatakana bool
	RussianKatakana bool
	InlineTags      bool
	ZhApprox        bool
}

// DefaultSynthOptions returns standard options (English/Russian->katakana & inline tags enabled).
func DefaultSynthOptions() SynthOptions {
	return SynthOptions{
		EnglishKatakana: true,
		RussianKatakana: true,
		InlineTags:      true,
		ZhApprox:        false,
	}
}

// SynthOptions builds SynthOptions from resolved Config fields.
func (c *Config) SynthOptions() SynthOptions {
	enK := true
	if c.EnglishKatakana != nil {
		enK = *c.EnglishKatakana
	}
	ruK := true
	if c.RussianKatakana != nil {
		ruK = *c.RussianKatakana
	}
	tags := true
	if c.InlineTags != nil {
		tags = *c.InlineTags
	}
	return SynthOptions{
		VoicesDir:       c.VoicesDir,
		DicDir:          c.DicDir,
		UserDic:         c.UserDic,
		StorageDir:      c.StorageDir,
		EnglishKatakana: enK,
		RussianKatakana: ruK,
		InlineTags:      tags,
		ZhApprox:        c.ZhApprox,
	}
}

func boolPtr(v bool) *bool { return &v }

func expandHome(p string) string {
	if p == "" {
		return ""
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			if len(p) == 1 {
				return h
			}
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func pathExists(p string) bool {
	if p == "" {
		return false
	}
	_, err := os.Stat(p)
	return err == nil
}

func dirExists(p string) bool {
	if p == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func defaultDirs() (cfgDir, dataDir string, portable bool) {
	if envHome := strings.TrimSpace(os.Getenv("VOICEWEAK_HOME")); envHome != "" {
		h := expandHome(envHome)
		return h, h, true
	}
	if exe, err := os.Executable(); err == nil {
		ed := filepath.Dir(exe)
		if pathExists(filepath.Join(ed, "config.json")) ||
			dirExists(filepath.Join(ed, "voices")) ||
			dirExists(filepath.Join(ed, "dic")) {
			return ed, ed, true
		}
	}
	uc, err := os.UserConfigDir()
	if err != nil || uc == "" {
		if h, herr := os.UserHomeDir(); herr == nil && h != "" {
			uc = filepath.Join(h, ".config")
		} else {
			uc = "."
		}
	}
	cfgDir = filepath.Join(uc, "voiceweak")
	switch runtime.GOOS {
	case "linux":
		xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
		if xdg == "" {
			if h, herr := os.UserHomeDir(); herr == nil && h != "" {
				xdg = filepath.Join(h, ".local", "share")
			} else {
				xdg = uc
			}
		}
		dataDir = filepath.Join(xdg, "voiceweak")
	default:
		// macOS (~/Library/Application Support/voiceweak) and Windows (%APPDATA%\voiceweak)
		dataDir = cfgDir
	}
	return cfgDir, dataDir, false
}

// DefaultConfigPath returns the path where config.json is read/written by default.
func DefaultConfigPath() string {
	if env := strings.TrimSpace(os.Getenv("VOICEWEAK_CONFIG")); env != "" {
		return expandHome(env)
	}
	cfgDir, _, _ := defaultDirs()
	return filepath.Join(cfgDir, "config.json")
}

// LoadConfig loads config.json (from explicitPath if set, else DefaultConfigPath),
// applies environment overrides (VOICEWEAK_VOICES, VOICEWEAK_DIC, VOICEWEAK_USER_DIC,
// VOICEWEAK_STORAGE), and fills in sensible standalone defaults (falling back to
// legacy storage layouts only when no standalone paths exist).
func LoadConfig(explicitPath string) (*Config, error) {
	cfgDir, dataDir, portable := defaultDirs()
	cfgPath := expandHome(strings.TrimSpace(explicitPath))
	if cfgPath == "" {
		cfgPath = DefaultConfigPath()
	}
	cfg := &Config{
		DefaultSpeed:    100,
		EnglishKatakana: boolPtr(true),
		RussianKatakana: boolPtr(true),
		InlineTags:      boolPtr(true),
		Portable:        portable,
	}
	if b, err := os.ReadFile(cfgPath); err == nil {
		if err := json.Unmarshal(b, cfg); err != nil {
			return nil, fmt.Errorf("parse config %s: %w", cfgPath, err)
		}
		cfg.LoadedFrom = cfgPath
	} else if explicitPath != "" {
		return nil, fmt.Errorf("read config %s: %w", cfgPath, err)
	}

	// Defaults when omitted in config.json.
	if cfg.VoicesDir == "" {
		cfg.VoicesDir = filepath.Join(dataDir, "voices")
	}
	if cfg.DicDir == "" {
		cfg.DicDir = filepath.Join(dataDir, "dic")
	}
	if cfg.UserDic == "" {
		cand := filepath.Join(cfgDir, "user_dict.csv")
		if pathExists(cand) {
			cfg.UserDic = cand
		} else {
			cfg.UserDic = filepath.Join(dataDir, "user_dict.csv")
		}
	}
	if cfg.DefaultSpeed <= 0 {
		cfg.DefaultSpeed = 100
	}

	// Environment variable overrides.
	if v := strings.TrimSpace(os.Getenv("VOICEWEAK_VOICES")); v != "" {
		cfg.VoicesDir = v
	}
	if v := strings.TrimSpace(os.Getenv("VOICEWEAK_DIC")); v != "" {
		cfg.DicDir = v
	}
	if v := strings.TrimSpace(os.Getenv("VOICEWEAK_USER_DIC")); v != "" {
		cfg.UserDic = v
	}
	if v := strings.TrimSpace(os.Getenv("VOICEWEAK_STORAGE")); v != "" {
		cfg.StorageDir = v
	}
	if v := strings.TrimSpace(os.Getenv("VOICEWEAK_LANG")); v != "" {
		cfg.Language = v
	}

	cfg.VoicesDir = expandHome(cfg.VoicesDir)
	cfg.DicDir = expandHome(cfg.DicDir)
	cfg.UserDic = expandHome(cfg.UserDic)
	cfg.StorageDir = expandHome(cfg.StorageDir)
	cfg.OutputDir = expandHome(cfg.OutputDir)
	return cfg, nil
}

// SaveConfig writes cfg as formatted JSON to path (creating parent directories).
func SaveConfig(path string, cfg *Config) error {
	path = expandHome(path)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return os.WriteFile(path, b, 0o644)
}

// StarterUserDictContent returns a commented starter user_dict.csv template.
const StarterUserDictContent = `# voiceweak custom user dictionary (UTF-8 CSV)
# Format: surface,reading[,accent[,pos]]
#   reading: katakana/hiragana, or "py:<mandarin pinyin>" (e.g. py:chong yin)
#   accent:  optional integer nucleus (0=heiban, 1=atamadaka, 2..=nakadaka/odaka)
#            or explicit L/H mora string (e.g. LHHHH, HLLL)
#   pos:     optional UniDic POS1 tag (default: 名詞)
# ASCII letters are matched case-insensitively with word boundaries.
# Tip: use inline {surface|reading} in text for one-off overrides
#      (e.g. {重音|カサネ}, {重音|chong yin}, {重音|zhong4yin1}).
#
# Examples:
# myterm,マイターム,0,名詞
# 银行,py:yin hang,0,名詞
voiceweak,ボイスウィーク,4,名詞
`

// InstallOVPKFile validates ovpkPath and copies it directly into voicesDir as
// <Name>.ovpk (no decryption or duplicate .sylapack expansion; .ovpk weights
// are already uncompressed STORE entries).
func InstallOVPKFile(ovpkPath, voicesDir string) (name, dstPath string, err error) {
	vb, err := OpenVoicebank(ovpkPath)
	if err != nil {
		return "", "", err
	}
	name = strings.TrimSpace(vb.JSON.Name)
	vb.Close()
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(ovpkPath), filepath.Ext(ovpkPath))
	}
	if err := os.MkdirAll(voicesDir, 0o755); err != nil {
		return "", "", err
	}
	dstPath = filepath.Join(voicesDir, name+".ovpk")
	absSrc, _ := filepath.Abs(ovpkPath)
	absDst, _ := filepath.Abs(dstPath)
	if absSrc == absDst {
		return name, dstPath, nil
	}
	if err := copyFileAtomic(ovpkPath, dstPath); err != nil {
		return "", "", err
	}
	return name, dstPath, nil
}

// InstallDicFiles copies either a mecab_minimal SVDS dictionary or a standard
// open-source MeCab UniDic directory from srcDir into dstDir, plus optional
// dic_ja.dic / lang_en.txt found in srcDir or ../usersettings/resources/.
func InstallDicFiles(srcDir, dstDir string) ([]string, error) {
	srcDir = expandHome(srcDir)
	dstDir = expandHome(dstDir)
	if fi, err := os.Stat(srcDir); err == nil && !fi.IsDir() && strings.HasSuffix(strings.ToLower(srcDir), ".zip") {
		return InstallDicZip(srcDir, dstDir)
	}
	// Allow passing a root dir containing a dic/ subdirectory.
	if !pathExists(filepath.Join(srcDir, "sys.dic")) && pathExists(filepath.Join(srcDir, "dic", "sys.dic")) {
		srcDir = filepath.Join(srcDir, "dic")
	}
	required := []string{"sys.dic", "unk.dic", "char.bin"}
	for _, f := range required {
		if !pathExists(filepath.Join(srcDir, f)) {
			return nil, fmt.Errorf("missing required dictionary file %s in %s", f, srcDir)
		}
	}
	hasSVDS := pathExists(filepath.Join(srcDir, "matrix.bin.400.usi")) &&
		pathExists(filepath.Join(srcDir, "matrix.bin.400.vhti"))
	hasPlain := pathExists(filepath.Join(srcDir, "matrix.bin"))
	if !hasSVDS && !hasPlain {
		return nil, fmt.Errorf("missing connection matrix in %s (need matrix.bin.400.usi/.vhti or matrix.bin)", srcDir)
	}
	toCopy := append([]string{}, required...)
	if hasSVDS {
		toCopy = append(toCopy, "matrix.bin.400.usi", "matrix.bin.400.vhti")
	}
	if hasPlain {
		toCopy = append(toCopy, "matrix.bin")
	}
	if pathExists(filepath.Join(srcDir, "dicrc")) {
		toCopy = append(toCopy, "dicrc")
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}
	var copied []string
	for _, f := range toCopy {
		if err := copyFileAtomic(filepath.Join(srcDir, f), filepath.Join(dstDir, f)); err != nil {
			return nil, err
		}
		copied = append(copied, f)
	}
	// Optional companion resources (dic_ja.dic, lang_en.txt).
	for _, opt := range []string{"dic_ja.dic", "lang_en.txt"} {
		for _, cand := range []string{
			filepath.Join(srcDir, opt),
			filepath.Join(filepath.Dir(srcDir), "usersettings", "resources", opt),
		} {
			if pathExists(cand) {
				if err := copyFileAtomic(cand, filepath.Join(dstDir, opt)); err != nil {
					return nil, err
				}
				copied = append(copied, opt)
				break
			}
		}
	}
	return copied, nil
}

var knownDicFiles = map[string]bool{
	"sys.dic":              true,
	"unk.dic":              true,
	"char.bin":             true,
	"matrix.bin.400.usi":   true,
	"matrix.bin.400.vhti":  true,
	"matrix.bin":           true,
	"dicrc":                true,
	"dic_ja.dic":           true,
	"lang_en.txt":          true,
}

func missingDicRequirements(dir string) []string {
	var missing []string
	for _, f := range []string{"sys.dic", "unk.dic", "char.bin"} {
		if !pathExists(filepath.Join(dir, f)) {
			missing = append(missing, f)
		}
	}
	hasSVDS := pathExists(filepath.Join(dir, "matrix.bin.400.usi")) &&
		pathExists(filepath.Join(dir, "matrix.bin.400.vhti"))
	if !hasSVDS && !pathExists(filepath.Join(dir, "matrix.bin")) {
		missing = append(missing, "matrix.bin(.400.usi/.vhti)")
	}
	return missing
}

// InstallDicZip extracts MeCab UniDic files from a .zip archive into dstDir.
// Recognized dictionary files may sit at the zip root or inside a subdirectory
// (such as dic/).
func InstallDicZip(zipPath, dstDir string) ([]string, error) {
	zipPath = expandHome(zipPath)
	dstDir = expandHome(dstDir)
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	defer zr.Close()

	// Pick each known dictionary file by basename, preferring shallower paths.
	picked := map[string]*zip.File{}
	pickedDepth := map[string]int{}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		clean := strings.TrimPrefix(strings.ReplaceAll(f.Name, "\\", "/"), "/")
		if strings.HasPrefix(clean, "__MACOSX/") || strings.Contains(clean, "/__MACOSX/") {
			continue
		}
		base := filepath.Base(clean)
		if !knownDicFiles[base] {
			continue
		}
		depth := strings.Count(clean, "/")
		if prev, ok := pickedDepth[base]; !ok || depth < prev {
			picked[base] = f
			pickedDepth[base] = depth
		}
	}
	for _, req := range []string{"sys.dic", "unk.dic", "char.bin"} {
		if picked[req] == nil {
			return nil, fmt.Errorf("missing required dictionary file %s in %s", req, filepath.Base(zipPath))
		}
	}
	hasSVDS := picked["matrix.bin.400.usi"] != nil && picked["matrix.bin.400.vhti"] != nil
	if !hasSVDS && picked["matrix.bin"] == nil {
		return nil, fmt.Errorf("missing connection matrix in %s (need matrix.bin.400.usi/.vhti or matrix.bin)", filepath.Base(zipPath))
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(picked))
	for nm := range picked {
		names = append(names, nm)
	}
	sort.Strings(names)
	const maxDicFileBytes = 1 << 30 // 1 GiB per file guard
	for _, nm := range names {
		rc, err := picked[nm].Open()
		if err != nil {
			return nil, fmt.Errorf("read %s from zip: %w", nm, err)
		}
		err = writeReaderAtomic(io.LimitReader(rc, maxDicFileBytes), filepath.Join(dstDir, nm))
		rc.Close()
		if err != nil {
			return nil, err
		}
	}
	return names, nil
}

// InstallDicFromFiles installs MeCab UniDic files from a user-selected list of
// file paths (such as mobile multi-file pickers). If a single .zip archive is
// passed, InstallDicZip is used. Recognized files are copied atomically into
// dstDir so partial picks can be completed incrementally; an error is returned
// if required files are still missing afterwards.
func InstallDicFromFiles(paths []string, dstDir string) ([]string, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("no files selected")
	}
	dstDir = expandHome(dstDir)
	for _, p := range paths {
		if strings.HasSuffix(strings.ToLower(strings.TrimSpace(p)), ".zip") {
			return InstallDicZip(p, dstDir)
		}
	}
	var srcs []string
	for _, p := range paths {
		p = expandHome(p)
		if knownDicFiles[filepath.Base(p)] {
			srcs = append(srcs, p)
		}
	}
	if len(srcs) == 0 {
		return nil, fmt.Errorf("no recognized dictionary files (pick a .zip or sys.dic, unk.dic, char.bin, matrix.bin*)")
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, err
	}
	var copied []string
	for _, p := range srcs {
		base := filepath.Base(p)
		if err := copyFileAtomic(p, filepath.Join(dstDir, base)); err != nil {
			return nil, err
		}
		copied = append(copied, base)
	}
	sort.Strings(copied)
	if missing := missingDicRequirements(dstDir); len(missing) > 0 {
		return copied, fmt.Errorf("copied %d file(s), still missing: %s", len(copied), strings.Join(missing, ", "))
	}
	return copied, nil
}

// IsManagedOVPK reports whether path is an existing .ovpk regular file residing
// strictly inside voicesDir (refusing path traversal or external directories).
func IsManagedOVPK(path, voicesDir string) bool {
	if strings.TrimSpace(path) == "" || strings.TrimSpace(voicesDir) == "" {
		return false
	}
	if !strings.HasSuffix(strings.ToLower(path), ".ovpk") {
		return false
	}
	absFile, err := filepath.Abs(expandHome(path))
	if err != nil {
		return false
	}
	absDir, err := filepath.Abs(expandHome(voicesDir))
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(absDir, absFile)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	fi, err := os.Lstat(absFile)
	return err == nil && fi.Mode().IsRegular()
}

// RemoveOVPKFile deletes an installed .ovpk inside voicesDir and clears the
// in-memory voice cache. Returns an error if path is outside voicesDir.
func RemoveOVPKFile(path, voicesDir string) error {
	if !IsManagedOVPK(path, voicesDir) {
		return fmt.Errorf("refusing to delete %q outside voices_dir %q", path, voicesDir)
	}
	absFile, err := filepath.Abs(expandHome(path))
	if err != nil {
		return err
	}
	if err := os.Remove(absFile); err != nil {
		return err
	}
	ClearVoiceCache()
	return nil
}

// DicDirStats counts recognized MeCab dictionary files (including partial
// imports) inside dicDir and sums their total size in bytes.
func DicDirStats(dicDir string) (count int, totalBytes int64) {
	dir := expandHome(strings.TrimSpace(dicDir))
	if dir == "" {
		return 0, 0
	}
	for name := range knownDicFiles {
		if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && !fi.IsDir() {
			count++
			totalBytes += fi.Size()
		}
	}
	return count, totalBytes
}

// RemoveDicFiles removes only recognized MeCab dictionary files (and leftover
// .tmp staging files for them) from dicDir, removes dicDir if now empty, and
// clears both frontend and voice caches.
func RemoveDicFiles(dicDir string) (int, error) {
	dir := expandHome(strings.TrimSpace(dicDir))
	if dir == "" {
		return 0, fmt.Errorf("empty dictionary directory")
	}
	removed := 0
	for name := range knownDicFiles {
		p := filepath.Join(dir, name)
		if err := os.Remove(p); err == nil {
			removed++
		} else if !os.IsNotExist(err) {
			return removed, err
		}
		_ = os.Remove(p + ".tmp")
	}
	_ = os.Remove(dir) // only succeeds if empty
	ClearVoiceCache()
	ClearFrontendCache()
	return removed, nil
}

func writeReaderAtomic(r io.Reader, dst string) error {
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, r); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

func copyFileAtomic(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	return writeReaderAtomic(in, dst)
}

// VoicebankInfo summarizes one discovered voicebank without loading NN weights.
type VoicebankInfo struct {
	Name      string   `json:"name"`
	Aliases   []string `json:"aliases,omitempty"`
	Format    string   `json:"format"` // "ovpk" or "storage"
	Path      string   `json:"path"`
	Emotions  []string `json:"emotions,omitempty"`
	Languages []string `json:"languages,omitempty"`
}

// parseEntranceSpeakerSlug extracts a human-readable ASCII speaker alias from
// an .ovpk pack_names.entrance path such as:
//
//	"20230217.dds.f32/Speaker/028-jashinchan/v103" -> "Jashinchan"
//	"20240712.dds.float/Speaker/050-teto/v100"     -> "Teto"
//	"prefix/Speaker/012-sample_voice/v100"         -> "Sample Voice"
//
// Returns "" when no ASCII speaker slug is present.
func parseEntranceSpeakerSlug(entrance string) string {
	parts := strings.Split(strings.TrimSpace(entrance), "/")
	raw := ""
	for i := 0; i+1 < len(parts); i++ {
		if strings.EqualFold(parts[i], "speaker") {
			raw = strings.TrimSpace(parts[i+1])
			break
		}
	}
	if raw == "" {
		return ""
	}
	// Strip leading numeric speaker ID prefix (e.g. "028-").
	j := 0
	for j < len(raw) && raw[j] >= '0' && raw[j] <= '9' {
		j++
	}
	if j > 0 && j < len(raw) && (raw[j] == '-' || raw[j] == '_') {
		raw = raw[j+1:]
	}
	if raw == "" {
		return ""
	}
	hasLetter := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') {
			hasLetter = true
		} else if !((c >= '0' && c <= '9') || c == '-' || c == '_' || c == ' ') {
			return ""
		}
	}
	if !hasLetter {
		return ""
	}
	words := strings.FieldsFunc(raw, func(r rune) bool {
		return r == '-' || r == '_' || r == ' '
	})
	for i, w := range words {
		if w == "" {
			continue
		}
		if w[0] >= 'a' && w[0] <= 'z' {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func mergeAliases(primary, secondary []string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(list []string) {
		for _, a := range list {
			a = strings.TrimSpace(a)
			if a == "" {
				continue
			}
			k := foldAliasKey(a)
			if k == "" || seen[k] {
				continue
			}
			seen[k] = true
			out = append(out, a)
		}
	}
	add(primary)
	add(secondary)
	return out
}

func inspectOVPKInfo(path string) (VoicebankInfo, error) {
	vb, err := OpenVoicebank(path)
	if err != nil {
		return VoicebankInfo{}, err
	}
	defer vb.Close()
	info := VoicebankInfo{
		Name:      vb.JSON.Name,
		Format:    "ovpk",
		Path:      path,
		Languages: vb.JSON.Languages,
	}
	if info.Name == "" {
		info.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	if slug := parseEntranceSpeakerSlug(vb.JSON.PackNames.Entrance); slug != "" && foldAliasKey(slug) != foldAliasKey(info.Name) {
		info.Aliases = []string{slug}
	}
	// Extract emotion keys from embedded pub/rc/idc.json (fast) or stylebook.dnni.
	if idcB64 := vb.JSON.Entrance.Files["pub/rc/idc.json"]; idcB64 != "" {
		if raw, err := base64.StdEncoding.DecodeString(idcB64); err == nil {
			info.Emotions = parseIDCEmotions(raw)
		}
	}
	if len(info.Emotions) == 0 {
		if sbB64 := vb.JSON.Entrance.Files["stylebook.dnni"]; sbB64 != "" {
			if raw, err := base64.StdEncoding.DecodeString(sbB64); err == nil {
				if sb, err := ParseStylebook(raw); err == nil {
					for _, e := range sb.Entries {
						info.Emotions = append(info.Emotions, e.Name)
					}
				}
			}
		}
	}
	return info, nil
}

func parseIDCEmotions(raw []byte) []string {
	var idc struct {
		Emotions []struct {
			EngineKey string `json:"engine_key"`
		} `json:"emotion_list"`
	}
	if json.Unmarshal(raw, &idc) != nil {
		return nil
	}
	out := make([]string, 0, len(idc.Emotions))
	for _, e := range idc.Emotions {
		if e.EngineKey != "" {
			out = append(out, e.EngineKey)
		}
	}
	return out
}

// ListVoicebanks discovers available voicebanks across voicesDir (*.ovpk),
// exe/cwd (*.ovpk), and optional legacy storageDir (*.idc), deduplicated by
// canonical narrator name (preferring direct .ovpk over legacy storage).
func ListVoicebanks(voicesDir, storageDir string) []VoicebankInfo {
	return ListVoicebanksWithDic(voicesDir, storageDir, "")
}

// ListVoicebanksWithDic is like ListVoicebanks and also loads optional English
// aliases from <dicDir>/lang_en.txt (no voicebank names are hardcoded).
func ListVoicebanksWithDic(voicesDir, storageDir, dicDir string) []VoicebankInfo {
	_, revAlias := loadLangDisplayAliases(storageDir, dicDir)
	for k := range revAlias {
		sort.Strings(revAlias[k])
	}

	byName := map[string]VoicebankInfo{}
	var ovpkDirs []string
	if voicesDir != "" {
		ovpkDirs = append(ovpkDirs, expandHome(voicesDir))
	}
	if env := strings.TrimSpace(os.Getenv("VOICEWEAK_VOICES")); env != "" {
		ovpkDirs = append(ovpkDirs, expandHome(env))
	}
	if res := strings.TrimSpace(os.Getenv("MYGO_RESOURCES")); res != "" {
		ovpkDirs = append(ovpkDirs, filepath.Join(res, "voices"), res)
	}
	if exe, err := os.Executable(); err == nil {
		ed := filepath.Dir(exe)
		ovpkDirs = append(ovpkDirs, filepath.Join(ed, "voices"), ed)
	}
	ovpkDirs = append(ovpkDirs, "voices", ".")
	seenDir := map[string]bool{}
	for _, d := range ovpkDirs {
		abs, err := filepath.Abs(d)
		if err != nil || seenDir[abs] {
			continue
		}
		seenDir[abs] = true
		ents, err := os.ReadDir(abs)
		if err != nil {
			continue
		}
		for _, e := range ents {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".ovpk") {
				continue
			}
			full := filepath.Join(abs, e.Name())
			info, err := inspectOVPKInfo(full)
			if err != nil {
				continue
			}
			if _, exists := byName[info.Name]; !exists {
				info.Aliases = mergeAliases(revAlias[info.Name], info.Aliases)
				byName[info.Name] = info
			}
		}
	}

	// Legacy storage/*.idc fallback.
	if storageDir != "" {
		sd := expandHome(storageDir)
		if ents, err := os.ReadDir(sd); err == nil {
			for _, e := range ents {
				if e.IsDir() || !strings.HasSuffix(e.Name(), ".idc") {
					continue
				}
				full := filepath.Join(sd, e.Name())
				raw, err := os.ReadFile(full)
				if err != nil {
					continue
				}
				var idc struct {
					NarratorID string   `json:"narrator_id"`
					Langs      []string `json:"supported_language_list"`
				}
				_ = json.Unmarshal(raw, &idc)
				nm := idc.NarratorID
				if nm == "" {
					nm = strings.TrimSuffix(e.Name(), ".idc")
				}
				if _, exists := byName[nm]; !exists {
					byName[nm] = VoicebankInfo{
						Name:      nm,
						Aliases:   revAlias[nm],
						Format:    "storage",
						Path:      full,
						Emotions:  parseIDCEmotions(raw),
						Languages: idc.Langs,
					}
				}
			}
		}
	}

	out := make([]VoicebankInfo, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// LoadVoicebankAvatar reads the embedded character portrait (pub/rc/avatar.jpg)
// from an .ovpk voicebank or legacy zero-key storage pack without loading any
// neural-network weights. Returns (nil, nil) if the voicebank carries no avatar.
func LoadVoicebankAvatar(info VoicebankInfo) ([]byte, error) {
	if info.Path == "" {
		return nil, nil
	}
	if info.Format == "ovpk" || strings.HasSuffix(strings.ToLower(info.Path), ".ovpk") {
		vb, err := OpenVoicebank(info.Path)
		if err != nil {
			return nil, err
		}
		defer vb.Close()
		b64 := vb.JSON.Entrance.Files["pub/rc/avatar.jpg"]
		if b64 == "" {
			return nil, nil
		}
		return base64.StdEncoding.DecodeString(b64)
	}
	if strings.HasSuffix(strings.ToLower(info.Path), ".idc") {
		raw, err := os.ReadFile(info.Path)
		if err != nil {
			return nil, err
		}
		var idc struct {
			Entrance string `json:"entrance_component"`
		}
		if err := json.Unmarshal(raw, &idc); err != nil || idc.Entrance == "" {
			return nil, err
		}
		packPath := filepath.Join(filepath.Dir(info.Path), idc.Entrance+".sylapack")
		m, _, err := readVoiceweakZeroKeyPack(packPath)
		if err != nil {
			return nil, err
		}
		return m["pub/rc/avatar.jpg"], nil
	}
	return nil, nil
}
