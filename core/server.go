package syllafmt

// server.go — OpenAI-compatible Text-to-Speech HTTP API server.
//
// Endpoints:
//   POST /v1/audio/speech   (also /audio/speech)  — synthesize speech audio
//   GET  /v1/models         (also /models)        — list TTS model IDs
//   GET  /v1/audio/voices   (also /v1/voices)     — list discovered voicebanks & emotions
//   GET  /health                                  — liveness & codec status

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ServerConfig configures the OpenAI-compatible HTTP TTS API server.
type ServerConfig struct {
	Addr          string // default "127.0.0.1:8080"
	APIKey        string // optional Bearer token (if empty, auth is disabled)
	DefaultFormat string // optional fallback response_format ("mp3" if ffmpeg exists else "wav")
	Preload       bool   // preload discovered voicebanks at startup
	Config        *Config
	Logger        *log.Logger
}

type openAISpeechRequest struct {
	Model          string   `json:"model"`
	Input          string   `json:"input"`
	Voice          string   `json:"voice"`
	ResponseFormat string   `json:"response_format"`
	Format         string   `json:"format"` // lenient alias
	Speed          *float64 `json:"speed"`
	Instructions   string   `json:"instructions"` // accepted/ignored for gpt-4o-mini-tts clients

	// Optional voiceweak extensions (ignored by strict OpenAI clients).
	Emotion    string `json:"emotion"`
	Pitch      *int   `json:"pitch"`
	EnKatakana *bool  `json:"en_katakana"`
	RuKatakana *bool  `json:"ru_katakana"`
	InlineTags *bool  `json:"inline_tags"`
	ZhApprox   *bool  `json:"zh_approx"`
}

// Standard OpenAI TTS voice IDs mapped gracefully onto installed voicebanks so
// unmodified OpenAI SDK clients work out of the box.
var openAIBuiltinVoiceIndex = map[string]int{
	"alloy":   0,
	"nova":    1,
	"shimmer": 0,
	"echo":    1,
	"fable":   0,
	"onyx":    1,
	"ash":     0,
	"ballad":  1,
	"coral":   0,
	"sage":    1,
	"verse":   0,
}

func writeOpenAIError(w http.ResponseWriter, status int, errType, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"message": msg,
			"type":    errType,
			"param":   nil,
			"code":    nil,
		},
	})
}

func resolveServerVoice(rawVoice string, cfg *Config, vbs []VoicebankInfo) string {
	v := strings.TrimSpace(rawVoice)
	if v == "" {
		if cfg.DefaultNarrator != "" {
			return cfg.DefaultNarrator
		}
		if len(vbs) > 0 {
			return vbs[0].Name
		}
		return ""
	}
	if slot, isOpenAI := openAIBuiltinVoiceIndex[strings.ToLower(v)]; isOpenAI {
		// If user configured default_narrator and asks for "alloy", prefer default.
		if strings.EqualFold(v, "alloy") && cfg.DefaultNarrator != "" {
			return cfg.DefaultNarrator
		}
		if len(vbs) > 0 {
			return vbs[slot%len(vbs)].Name
		}
		if cfg.DefaultNarrator != "" {
			return cfg.DefaultNarrator
		}
	}
	return v
}

// NewOpenAIHandler returns an http.Handler implementing the OpenAI TTS API.
func NewOpenAIHandler(sc ServerConfig) http.Handler {
	cfg := sc.Config
	if cfg == nil {
		var err error
		cfg, err = LoadConfig("")
		if err != nil {
			cfg = &Config{DefaultSpeed: 100}
		}
	}
	defaultFmt := strings.TrimSpace(sc.DefaultFormat)
	if defaultFmt == "" {
		defaultFmt = strings.TrimSpace(cfg.DefaultFormat)
	}
	if defaultFmt == "" {
		if HasFFmpeg() {
			defaultFmt = "mp3"
		} else {
			defaultFmt = "wav"
		}
	}
	if norm, err := NormalizeAudioFormat(defaultFmt); err == nil {
		defaultFmt = norm
	} else {
		defaultFmt = "wav"
	}

	mux := http.NewServeMux()
	checkAuth := func(w http.ResponseWriter, r *http.Request) bool {
		if sc.APIKey == "" {
			return true
		}
		auth := strings.TrimSpace(r.Header.Get("Authorization"))
		const prefix = "Bearer "
		if len(auth) <= len(prefix) || !strings.EqualFold(auth[:len(prefix)], prefix) {
			writeOpenAIError(w, http.StatusUnauthorized, "authentication_error", "Missing or invalid Authorization: Bearer token")
			return false
		}
		tok := strings.TrimSpace(auth[len(prefix):])
		if subtle.ConstantTimeCompare([]byte(tok), []byte(sc.APIKey)) != 1 {
			writeOpenAIError(w, http.StatusUnauthorized, "authentication_error", "Invalid API key")
			return false
		}
		return true
	}

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "Method not allowed")
			return
		}
		dicDir, _, dicOK := LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
		vbs := ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicDir)
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"status":          "ok",
			"dictionary_ok":   dicOK,
			"voicebank_count": len(vbs),
			"ffmpeg":          HasFFmpeg(),
			"default_format":  defaultFmt,
			"formats":         SupportedAudioFormats,
		})
	})

	handleModels := func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "Method not allowed")
			return
		}
		created := int64(1700000000)
		models := []string{"tts-1", "tts-1-hd", "gpt-4o-mini-tts", "voiceweak"}
		data := make([]map[string]any, 0, len(models))
		for _, id := range models {
			data = append(data, map[string]any{
				"id":       id,
				"object":   "model",
				"created":  created,
				"owned_by": "voiceweak",
			})
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object": "list",
			"data":   data,
		})
	}
	mux.HandleFunc("/v1/models", handleModels)
	mux.HandleFunc("/models", handleModels)

	handleVoices := func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodGet {
			writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "Method not allowed")
			return
		}
		dicDir, _, _ := LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
		vbs := ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicDir)
		aliasMap := map[string]string{}
		for oa := range openAIBuiltinVoiceIndex {
			if n := resolveServerVoice(oa, cfg, vbs); n != "" {
				aliasMap[oa] = n
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"object":         "list",
			"voices":         vbs,
			"openai_aliases": aliasMap,
			"default_format": defaultFmt,
			"formats":        SupportedAudioFormats,
		})
	}
	mux.HandleFunc("/v1/audio/voices", handleVoices)
	mux.HandleFunc("/v1/voices", handleVoices)

	handleSpeech := func(w http.ResponseWriter, r *http.Request) {
		if !checkAuth(w, r) {
			return
		}
		if r.Method != http.MethodPost {
			writeOpenAIError(w, http.StatusMethodNotAllowed, "invalid_request_error", "Use POST with a JSON body")
			return
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "Failed to read request body: "+err.Error())
			return
		}
		var req openAISpeechRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "Invalid JSON body: "+err.Error())
			return
		}
		if strings.TrimSpace(req.Input) == "" {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "Field 'input' is required and must be non-empty")
			return
		}
		reqFmt := strings.TrimSpace(req.ResponseFormat)
		if reqFmt == "" {
			reqFmt = strings.TrimSpace(req.Format)
		}
		if reqFmt == "" {
			reqFmt = defaultFmt
		}
		fmtName, err := NormalizeAudioFormat(reqFmt)
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}

		speed := cfg.DefaultSpeed
		if speed <= 0 {
			speed = 100
		}
		if req.Speed != nil {
			if math.IsNaN(*req.Speed) || math.IsInf(*req.Speed, 0) || *req.Speed <= 0 {
				writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "Field 'speed' must be a positive number (OpenAI range 0.25..4.0)")
				return
			}
			speed = int(math.Round(*req.Speed * 100.0))
			if speed < 50 {
				speed = 50
			} else if speed > 200 {
				speed = 200
			}
		}
		pitch := cfg.DefaultPitch
		if req.Pitch != nil {
			pitch = *req.Pitch
		}

		opts := cfg.SynthOptions()
		if req.EnKatakana != nil {
			opts.EnglishKatakana = *req.EnKatakana
		}
		if req.RuKatakana != nil {
			opts.RussianKatakana = *req.RuKatakana
		}
		if req.InlineTags != nil {
			opts.InlineTags = *req.InlineTags
		}
		if req.ZhApprox != nil {
			opts.ZhApprox = *req.ZhApprox
		}

		dicDir, _, _ := LocateDicDirWithConfig(cfg.DicDir, cfg.StorageDir)
		vbs := ListVoicebanksWithDic(cfg.VoicesDir, cfg.StorageDir, dicDir)
		narrator := resolveServerVoice(req.Voice, cfg, vbs)
		emotion := strings.TrimSpace(req.Emotion)
		if emotion == "" {
			emotion = cfg.DefaultEmotion
		}

		t0 := time.Now()
		lv, err := LoadVoiceWithOptions(opts, narrator)
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		pcm, sr, err := lv.SynthesizeWithOptions(req.Input, emotion, speed, pitch, opts)
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}
		encoded, contentType, err := EncodeAudio(pcm, sr, fmtName)
		if err != nil {
			writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
			return
		}

		if sc.Logger != nil {
			sc.Logger.Printf("speech voice=%q fmt=%s speed=%d pitch=%d emo=%q chars=%d bytes=%d dur=%.2fs elapsed=%s",
				lv.Name, fmtName, speed, pitch, emotion, len([]rune(req.Input)), len(encoded),
				float64(len(pcm))/float64(sr), time.Since(t0).Round(time.Millisecond))
		}

		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Length", strconv.Itoa(len(encoded)))
		w.Header().Set("Content-Disposition", fmt.Sprintf(`inline; filename="speech.%s"`, fmtName))
		w.Header().Set("X-Voiceweak-Voice", lv.Name)
		w.Header().Set("X-Voiceweak-Format", fmtName)
		w.Header().Set("X-Voiceweak-Sample-Rate", strconv.Itoa(sr))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(encoded)
	}
	mux.HandleFunc("/v1/audio/speech", handleSpeech)
	mux.HandleFunc("/audio/speech", handleSpeech)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

// ServeOpenAI starts a blocking HTTP server serving the OpenAI-compatible TTS API.
func ServeOpenAI(sc ServerConfig) error {
	if strings.TrimSpace(sc.Addr) == "" {
		sc.Addr = "127.0.0.1:8080"
	}
	if sc.Config == nil {
		cfg, err := LoadConfig("")
		if err != nil {
			return err
		}
		sc.Config = cfg
	}
	if sc.Logger == nil {
		sc.Logger = log.Default()
	}
	dicDir, _, dicOK := LocateDicDirWithConfig(sc.Config.DicDir, sc.Config.StorageDir)
	vbs := ListVoicebanksWithDic(sc.Config.VoicesDir, sc.Config.StorageDir, dicDir)
	if sc.Preload && dicOK {
		opts := sc.Config.SynthOptions()
		for _, vb := range vbs {
			t0 := time.Now()
			if _, err := LoadVoiceWithOptions(opts, vb.Name); err != nil {
				sc.Logger.Printf("preload %s failed: %v", vb.Name, err)
			} else {
				sc.Logger.Printf("preloaded %s in %s", vb.Name, time.Since(t0).Round(time.Millisecond))
			}
		}
	}
	defFmt := sc.DefaultFormat
	if defFmt == "" {
		defFmt = sc.Config.DefaultFormat
	}
	if defFmt == "" {
		if HasFFmpeg() {
			defFmt = "mp3"
		} else {
			defFmt = "wav"
		}
	}
	sc.Logger.Printf("voiceweak OpenAI-compatible TTS listening on http://%s (voicebanks=%d, dic_ok=%v, default_format=%s, ffmpeg=%v, auth=%v)",
		sc.Addr, len(vbs), dicOK, defFmt, HasFFmpeg(), sc.APIKey != "")
	srv := &http.Server{
		Addr:              sc.Addr,
		Handler:           NewOpenAIHandler(sc),
		ReadHeaderTimeout: 15 * time.Second,
	}
	return srv.ListenAndServe()
}
