// voiceweak — standalone pure-Go TTS (CLI, OpenAI-compatible API, TUI, GUI).
//
//	voiceweak say [-n <narrator>] -s <text|-> [-e <emotion>] [-o out.wav|-] [-f FORMAT]
//	          [--speed 50..200] [--pitch -300..300] [--tags] [--en-kata] [--ru-kata] [--zh-approx]
//	voiceweak voicebanks [--json] [-q]
//	voiceweak emotions -n <narrator> [--json]
//	voiceweak install <file.ovpk> [--voices DIR] [--legacy-sylapack]
//	voiceweak install-dic <dir> [--dic DIR]
//	voiceweak config [init] [--force] [--json]
//	voiceweak serve [--addr 127.0.0.1:8080] [--api-key KEY] [--default-format FORMAT] [--preload]
//	voiceweak tui
//	voiceweak gui
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"

	"voiceweak/internal/gui"
	"voiceweak/internal/tui"

	syllafmt "voiceweak/core"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "[voiceweak]", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `voiceweak — standalone pure-Go TTS

Usage:
  voiceweak say [flags]             Synthesize speech (alias: s)
  voiceweak voicebanks [flags]      List voicebanks, aliases, and emotions (aliases: ls, vb)
  voiceweak emotions -n <name>      List emotion keys for a voicebank (aliases: emo, e)
  voiceweak install <file.ovpk>     Copy .ovpk into voices_dir (alias: i; --legacy-sylapack)
  voiceweak install-dic <dir>       Import MeCab UniDic dictionary (SVDS or matrix.bin)
  voiceweak config [init]           Show config & paths, or generate config.json (alias: cfg)
  voiceweak serve [flags]           Start OpenAI-compatible HTTP API (alias: srv)
  voiceweak tui [flags]             Charm bubbletea TUI frontend (alias: t)
  voiceweak gui [flags]             Native Material Design 3 GUI (alias: g)

Common path flags (override config.json & env vars):
  --config PATH     Config file path (default: %s)
  --voices DIR      Directory containing .ovpk voicebanks ($VOICEWEAK_VOICES)
  --dic DIR         MeCab UniDic directory ($VOICEWEAK_DIC)
  --user-dic PATH   Plain-text UTF-8 user_dict.csv ($VOICEWEAK_USER_DIC)
  --storage DIR     Optional legacy .sylapack directory ($VOICEWEAK_STORAGE)

Portable mode:
  Place config.json, voices/, or dic/ next to the binary (or set $VOICEWEAK_HOME).
`, syllafmt.DefaultConfigPath())
}

// parseFlagsInterspersed allows flags before OR after positional arguments
// (fixing Go's standard flag.FlagSet quirk that stops at the first non-flag).
func parseFlagsInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	cur := args
	for len(cur) > 0 {
		if err := fs.Parse(cur); err != nil {
			return nil, err
		}
		rem := fs.Args()
		if len(rem) == 0 {
			break
		}
		if rem[0] == "--" {
			pos = append(pos, rem[1:]...)
			break
		}
		pos = append(pos, rem[0])
		cur = rem[1:]
	}
	return pos, nil
}

type pathFlags struct {
	configPath *string
	voicesDir  *string
	dicDir     *string
	userDic    *string
	storageDir *string
	lang       *string
}

func registerPathFlags(fs *flag.FlagSet) pathFlags {
	return pathFlags{
		configPath: fs.String("config", "", "path to config.json"),
		voicesDir:  fs.String("voices", "", "voicebank directory containing .ovpk files"),
		dicDir:     fs.String("dic", "", "MeCab UniDic dictionary directory"),
		userDic:    fs.String("user-dic", "", "custom user_dict.csv path"),
		storageDir: fs.String("storage", "", "optional legacy .sylapack storage directory"),
		lang:       fs.String("lang", "", "UI language for tui/gui: auto, zh, zh-TW, ja, en ($VOICEWEAK_LANG)"),
	}
}

func (pf pathFlags) load() (*syllafmt.Config, error) {
	cfg, err := syllafmt.LoadConfig(*pf.configPath)
	if err != nil {
		return nil, err
	}
	if *pf.voicesDir != "" {
		cfg.VoicesDir = *pf.voicesDir
	}
	if *pf.dicDir != "" {
		cfg.DicDir = *pf.dicDir
	}
	if *pf.userDic != "" {
		cfg.UserDic = *pf.userDic
	}
	if *pf.storageDir != "" {
		cfg.StorageDir = *pf.storageDir
	}
	if *pf.lang != "" {
		cfg.Language = *pf.lang
	}
	return cfg, nil
}

func printVoicebanks(cfg *syllafmt.Config, asJSON, quiet bool) error {
	dicDir, _, _ := syllafmt.LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
	vbs := syllafmt.ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicDir)
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(vbs)
	}
	if len(vbs) == 0 {
		fmt.Fprintf(os.Stderr, "No voicebanks found (voices_dir=%s). Install one with: voiceweak install <file.ovpk>\n", cfg.VoicesDir)
		return nil
	}
	if quiet {
		for _, v := range vbs {
			fmt.Println(v.Name)
		}
		return nil
	}
	tw := tabwriter.NewWriter(os.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "NAME\tALIASES\tFORMAT\tEMOTIONS")
	for _, v := range vbs {
		aliases := strings.Join(v.Aliases, ", ")
		if aliases == "" {
			aliases = "-"
		}
		emos := strings.Join(v.Emotions, ",")
		if emos == "" {
			emos = "-"
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", v.Name, aliases, v.Format, emos)
	}
	return tw.Flush()
}

func printEmotions(cfg *syllafmt.Config, narrator string, asJSON bool) error {
	if strings.TrimSpace(narrator) == "" {
		narrator = cfg.DefaultNarrator
	}
	dicDir, _, _ := syllafmt.LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
	vbs := syllafmt.ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicDir)
	var matched *syllafmt.VoicebankInfo
	q := strings.ToLower(strings.TrimSpace(narrator))
	for i := range vbs {
		v := &vbs[i]
		if q == "" || strings.EqualFold(v.Name, narrator) {
			matched = v
			break
		}
		for _, al := range v.Aliases {
			if strings.ToLower(al) == q {
				matched = v
				break
			}
		}
		if matched != nil {
			break
		}
		base := strings.TrimSuffix(filepath.Base(v.Path), filepath.Ext(v.Path))
		if strings.EqualFold(base, narrator) {
			matched = v
			break
		}
	}
	if matched == nil {
		// Fall back to loading voice metadata (handles direct .ovpk paths or extra aliases).
		lv, err := syllafmt.LoadVoiceWithOptions(cfg.SynthOptions(), narrator)
		if err != nil {
			return err
		}
		emos := make([]string, 0, len(lv.Styles.Entries))
		for _, e := range lv.Styles.Entries {
			emos = append(emos, e.Name)
		}
		matched = &syllafmt.VoicebankInfo{Name: lv.Name, Emotions: emos}
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"name":     matched.Name,
			"emotions": matched.Emotions,
		})
	}
	for _, e := range matched.Emotions {
		fmt.Println(e)
	}
	return nil
}

func run(argv []string) error {
	if len(argv) == 0 {
		if runtime.GOOS == "android" {
			return gui.Run("")
		}
		usage()
		return nil
	}
	switch argv[0] {
	case "-h", "--help", "help":
		usage()
		return nil
	case "voicebanks", "ls", "vb", "list", "narrators":
		return runVoicebanks(argv[1:])
	case "emotions", "emo", "e":
		return runEmotions(argv[1:])
	case "install", "i":
		return runInstall(argv[1:])
	case "install-dic":
		return runInstallDic(argv[1:])
	case "config", "cfg":
		return runConfig(argv[1:])
	case "say", "s":
		return runSay(argv[1:])
	case "serve", "srv":
		return runServe(argv[1:])
	case "tui", "t":
		fs := flag.NewFlagSet("tui", flag.ContinueOnError)
		pf := registerPathFlags(fs)
		if _, err := parseFlagsInterspersed(fs, argv[1:]); err != nil {
			return err
		}
		cfg, err := pf.load()
		if err != nil {
			return err
		}
		return tui.RunWithConfig(cfg)
	case "gui", "g":
		fs := flag.NewFlagSet("gui", flag.ContinueOnError)
		pf := registerPathFlags(fs)
		if _, err := parseFlagsInterspersed(fs, argv[1:]); err != nil {
			return err
		}
		cfg, err := pf.load()
		if err != nil {
			return err
		}
		return gui.RunWithConfig(cfg)
	default:
		usage()
		return fmt.Errorf("unknown command %q", argv[0])
	}
}

func runVoicebanks(args []string) error {
	fs := flag.NewFlagSet("voicebanks", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	asJSON := fs.Bool("json", false, "output JSON")
	quiet := fs.Bool("q", false, "print canonical names only")
	if _, err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	return printVoicebanks(cfg, *asJSON, *quiet)
}

func runEmotions(args []string) error {
	fs := flag.NewFlagSet("emotions", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	narrator := fs.String("n", "", "narrator name or .ovpk path")
	asJSON := fs.Bool("json", false, "output JSON")
	pos, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	if *narrator == "" && len(pos) > 0 {
		*narrator = pos[0]
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	return printEmotions(cfg, *narrator, *asJSON)
}

func runInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	legacy := fs.Bool("legacy-sylapack", false, "convert to legacy zero-key .sylapack files in storage_dir")
	pos, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: voiceweak install <file.ovpk> [--voices DIR] [--legacy-sylapack]")
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	if *legacy {
		if cfg.StorageDir == "" {
			cfg.StorageDir = filepath.Join(filepath.Dir(cfg.VoicesDir), "storage")
		}
		vb, err := syllafmt.OpenVoicebank(pos[0])
		if err != nil {
			return err
		}
		defer vb.Close()
		if err := vb.Install(cfg.StorageDir); err != nil {
			return err
		}
		fmt.Printf("installed %s (legacy sylapack) -> %s\n", vb.JSON.Name, cfg.StorageDir)
		return nil
	}
	name, dst, err := syllafmt.InstallOVPKFile(pos[0], cfg.VoicesDir)
	if err != nil {
		return err
	}
	fmt.Printf("installed %s -> %s\n", name, dst)
	return nil
}

func runInstallDic(args []string) error {
	fs := flag.NewFlagSet("install-dic", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	pos, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		return fmt.Errorf("usage: voiceweak install-dic <dic-dir> [--dic DIR]")
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	copied, err := syllafmt.InstallDicFiles(pos[0], cfg.DicDir)
	if err != nil {
		return err
	}
	fmt.Printf("installed dictionary -> %s (%s)\n", cfg.DicDir, strings.Join(copied, ", "))
	return nil
}

func runConfig(args []string) error {
	fs := flag.NewFlagSet("config", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	force := fs.Bool("force", false, "overwrite existing config.json when running 'config init'")
	asJSON := fs.Bool("json", false, "output JSON")
	pos, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	if len(pos) > 0 && pos[0] == "init" {
		target := *pf.configPath
		if target == "" {
			target = syllafmt.DefaultConfigPath()
		}
		if _, err := os.Stat(target); err == nil && !*force {
			return fmt.Errorf("%s already exists (pass --force to overwrite)", target)
		}
		if err := syllafmt.SaveConfig(target, cfg); err != nil {
			return err
		}
		fmt.Printf("wrote %s\n", target)
		if cfg.UserDic != "" {
			if _, err := os.Stat(cfg.UserDic); os.IsNotExist(err) {
				if err := os.MkdirAll(filepath.Dir(cfg.UserDic), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(cfg.UserDic, []byte(syllafmt.StarterUserDictContent), 0o644); err != nil {
					return err
				}
				fmt.Printf("wrote %s\n", cfg.UserDic)
			}
		}
		return nil
	}
	dicResolved, binDic, dicOK := syllafmt.LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
	vbs := syllafmt.ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicResolved)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{
			"config_path":     syllafmt.DefaultConfigPath(),
			"loaded_from":     cfg.LoadedFrom,
			"portable":        cfg.Portable,
			"config":          cfg,
			"dic_resolved":    dicResolved,
			"dic_ok":          dicOK,
			"binary_user_dic": binDic,
			"voicebank_count": len(vbs),
			"ffmpeg":          syllafmt.HasFFmpeg(),
			"formats":         syllafmt.SupportedAudioFormats,
		})
	}
	status := func(p string) string {
		if p == "" {
			return "(unset)"
		}
		if _, err := os.Stat(p); err == nil {
			return p + " [OK]"
		}
		return p + " [missing]"
	}
	loaded := cfg.LoadedFrom
	if loaded == "" {
		loaded = "(defaults; run `voiceweak config init` to save)"
	}
	mode := "standard"
	if cfg.Portable {
		mode = "portable"
	}
	opts := cfg.SynthOptions()
	fmt.Printf("mode:              %s\n", mode)
	fmt.Printf("config_file:       %s\n", loaded)
	fmt.Printf("default_config:    %s\n", syllafmt.DefaultConfigPath())
	fmt.Printf("voices_dir:        %s (%d voicebank(s) discovered)\n", status(cfg.VoicesDir), len(vbs))
	if dicOK {
		fmt.Printf("dic_dir:           %s (resolved: %s [OK])\n", cfg.DicDir, dicResolved)
	} else {
		fmt.Printf("dic_dir:           %s\n", status(cfg.DicDir))
	}
	fmt.Printf("user_dic:          %s\n", status(cfg.UserDic))
	if cfg.StorageDir != "" {
		fmt.Printf("storage_dir:       %s (legacy fallback)\n", status(cfg.StorageDir))
	}
	if cfg.OutputDir != "" {
		fmt.Printf("output_dir:        %s\n", cfg.OutputDir)
	}
	if cfg.DefaultNarrator != "" {
		fmt.Printf("default_narrator:  %s\n", cfg.DefaultNarrator)
	}
	if cfg.DefaultFormat != "" {
		fmt.Printf("default_format:    %s\n", cfg.DefaultFormat)
	}
	fmt.Printf("english_katakana:  %v\n", opts.EnglishKatakana)
	fmt.Printf("russian_katakana:  %v\n", opts.RussianKatakana)
	fmt.Printf("inline_tags:       %v\n", opts.InlineTags)
	fmt.Printf("zh_approx:         %v\n", opts.ZhApprox)
	fmt.Printf("ffmpeg:            %v (built-in: wav, flac, pcm, mp3; via ffmpeg: opus, ogg, aac)\n", syllafmt.HasFFmpeg())
	return nil
}

func runSay(args []string) error {
	fs := flag.NewFlagSet("say", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	narrator := fs.String("n", "", "narrator name, alias, or .ovpk path")
	text := fs.String("s", "", "text to synthesize (use '-' to read stdin)")
	out := fs.String("o", "", "output file path (use '-' for stdout; default output.<format>)")
	format := fs.String("f", "", "output audio format: wav, flac, pcm, mp3, opus, ogg, aac")
	formatLong := fs.String("format", "", "alias for -f")
	speed := fs.Int("speed", -1, "speech speed (50..200, default from config or 100)")
	pitch := fs.Int("pitch", -9999, "pitch shift in cents (-300..300, default from config or 0)")
	emotion := fs.String("e", "", "emotion expression, e.g. happy=50 or angry=40,sad=60")
	inlineTags := fs.Bool("tags", true, "parse inline [emotion/speed/pitch/pause] tags")
	enKata := fs.Bool("en-kata", true, "convert English words to approximate katakana")
	ruKata := fs.Bool("ru-kata", true, "convert Russian words to approximate katakana")
	zhApprox := fs.Bool("zh-approx", false, "read Chinese text via approximate Mandarin katakana")
	listVB := fs.Bool("list-voicebanks", false, "list available voicebanks and exit")
	listNar := fs.Bool("list-narrators", false, "alias for --list-voicebanks")
	listEmo := fs.Bool("list-emotions", false, "list emotions for -n narrator and exit")
	asJSON := fs.Bool("json", false, "output JSON when used with --list-voicebanks/--list-emotions")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: voiceweak say [flags] [text]")
		fmt.Fprintln(os.Stderr)
		fs.PrintDefaults()
		fmt.Fprintln(os.Stderr, `
Inline tags (enabled by default; disable with --tags=false):
  [happy] / [happy=80] / [happy=80%]   Emotion mix percentage (0..100, applied as-is)
  [sweet=80,whisper=80]                Mix multiple emotions (independent 0..100 each)
  [happy=60,speed=115,pitch=+40]       Combine multiple parameters with commas ('=' or ':')
  [pause=300ms] / [pause=0.5s]         Insert clean silence (bare [pause] = 300ms; max 10s)
  [/] or [/happy]                      Pop previous tag scope
  [normal] / [neutral]                 Switch to neutral base style (ignores -e)
  [reset]                              Restore utterance baseline (-e, --speed, --pitch)
  \[tag\]                              Escape literal brackets (unknown [...] passes through)
  Use 'voiceweak emotions -n <name>' to list emotion keys (prefix before '-' may be omitted).`)
	}

	pos, err := parseFlagsInterspersed(fs, args)
	if err != nil {
		return err
	}
	// Track which flags were explicitly set so config.json defaults are respected.
	setFlags := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { setFlags[f.Name] = true })

	cfg, err := pf.load()
	if err != nil {
		return err
	}
	if *listVB || *listNar {
		return printVoicebanks(cfg, *asJSON, false)
	}
	if *listEmo {
		return printEmotions(cfg, *narrator, *asJSON)
	}

	txt := *text
	if txt == "" && len(pos) > 0 {
		txt = strings.Join(pos, " ")
	}
	if txt == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return fmt.Errorf("read stdin: %w", err)
		}
		txt = strings.TrimSpace(string(b))
	}
	if strings.TrimSpace(txt) == "" {
		return fmt.Errorf("please specify text via -s <text> (or -s - for stdin)")
	}

	nar := *narrator
	if nar == "" {
		nar = cfg.DefaultNarrator
	}
	emo := *emotion
	if !setFlags["e"] && emo == "" {
		emo = cfg.DefaultEmotion
	}
	spd := cfg.DefaultSpeed
	if setFlags["speed"] {
		spd = *speed
	}
	if spd <= 0 {
		spd = 100
	}
	pit := cfg.DefaultPitch
	if setFlags["pitch"] {
		pit = *pitch
	}

	opts := cfg.SynthOptions()
	if setFlags["tags"] {
		opts.InlineTags = *inlineTags
	}
	if setFlags["en-kata"] {
		opts.EnglishKatakana = *enKata
	}
	if setFlags["ru-kata"] {
		opts.RussianKatakana = *ruKata
	}
	if setFlags["zh-approx"] {
		opts.ZhApprox = *zhApprox
	}

	fmtName := strings.TrimSpace(*format)
	if fmtName == "" {
		fmtName = strings.TrimSpace(*formatLong)
	}
	outPath := strings.TrimSpace(*out)
	if outPath == "" {
		if fmtName == "" {
			fmtName = cfg.DefaultFormat
		}
		if fmtName == "" {
			fmtName = "wav"
		}
		norm, err := syllafmt.NormalizeAudioFormat(fmtName)
		if err != nil {
			return err
		}
		fmtName = norm
		outPath = "output." + fmtName
	} else if outPath != "-" && fmtName == "" {
		if filepath.Ext(outPath) != "" {
			fmtName = syllafmt.FormatFromPath(outPath)
		} else if cfg.DefaultFormat != "" {
			fmtName = cfg.DefaultFormat
		} else {
			fmtName = "wav"
		}
	}
	if outPath != "-" && cfg.OutputDir != "" && !filepath.IsAbs(outPath) && filepath.Dir(outPath) == "." {
		outPath = filepath.Join(cfg.OutputDir, outPath)
	}
	if err := syllafmt.SayWithOptions(opts, nar, txt, emo, outPath, fmtName, spd, pit); err != nil {
		return err
	}
	if outPath != "-" {
		fmt.Printf("wrote %s\n", outPath)
	}
	return nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	pf := registerPathFlags(fs)
	addr := fs.String("addr", "127.0.0.1:8080", "listen address (host:port)")
	apiKey := fs.String("api-key", os.Getenv("VOICEWEAK_API_KEY"), "optional Bearer API key ($VOICEWEAK_API_KEY)")
	defFmt := fs.String("default-format", "", "default response_format when omitted (mp3 if ffmpeg present, else wav)")
	preload := fs.Bool("preload", false, "preload discovered voicebanks into memory on startup")
	if _, err := parseFlagsInterspersed(fs, args); err != nil {
		return err
	}
	cfg, err := pf.load()
	if err != nil {
		return err
	}
	return syllafmt.ServeOpenAI(syllafmt.ServerConfig{
		Addr:          *addr,
		APIKey:        *apiKey,
		DefaultFormat: *defFmt,
		Preload:       *preload,
		Config:        cfg,
	})
}
