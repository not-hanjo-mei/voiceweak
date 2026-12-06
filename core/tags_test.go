package syllafmt

import (
	"math"
	"os"
	"testing"
)

func makeTestStylebook() *Stylebook {
	mk := func(name string, v0 float32, bap0 float32, gain, pitOff, spd float32) StyleEntry {
		var e StyleEntry
		e.Name = name
		e.Vec32[0] = v0
		e.BapOffset[0] = bap0
		e.GainDB = gain
		e.PitchLogitOffset = pitOff
		e.OverallSpeed = spd
		return e
	}
	return &Stylebook{
		Entries: []StyleEntry{
			mk("normal", 0.0, 0.0, 0.0, 0.0, 1.0),
			mk("teto-sweet", 1.0, 0.1, 0.5, 0.2, 0.95),
			mk("teto-whisper", 2.0, 0.4, -2.0, -0.3, 0.9),
			mk("teto-powerful", 3.0, -0.1, 1.5, 0.4, 1.05),
			mk("teto-low-key", 4.0, 0.05, -0.5, -0.4, 0.92),
		},
	}
}

func TestResolveStyleEntryAndBlendShorthand(t *testing.T) {
	sb := makeTestStylebook()
	if got := sb.resolveStyleEntry("teto-sweet"); got == nil || got.Name != "teto-sweet" {
		t.Fatalf("exact match failed: %+v", got)
	}
	if got := sb.resolveStyleEntry("SWEET"); got == nil || got.Name != "teto-sweet" {
		t.Fatalf("case-insensitive shorthand failed: %+v", got)
	}
	if got := sb.resolveStyleEntry("low-key"); got == nil || got.Name != "teto-low-key" {
		t.Fatalf("hyphenated suffix shorthand failed: %+v", got)
	}
	if got := sb.resolveStyleEntry("unknown"); got != nil {
		t.Fatalf("expected nil for unknown style, got %+v", got)
	}
	// Ambiguous suffix returns nil.
	amb := &Stylebook{Entries: []StyleEntry{{Name: "a-happy"}, {Name: "b-happy"}}}
	if got := amb.resolveStyleEntry("happy"); got != nil {
		t.Fatalf("expected nil for ambiguous suffix, got %+v", got)
	}
	// BlendStyle supports shorthand too.
	st, err := sb.BlendStyle("sweet=50,whisper=50")
	if err != nil {
		t.Fatalf("BlendStyle shorthand: %v", err)
	}
	if math.Abs(float64(st.Vec32[0]-1.5)) > 1e-5 {
		t.Fatalf("expected blended Vec32[0]=1.5, got %v", st.Vec32[0])
	}
	// Weights support optional '%' suffix and stack additively relative to base (no normalization).
	st2, err := sb.BlendStyle("sweet=80%,whisper=80")
	if err != nil {
		t.Fatalf("BlendStyle additive: %v", err)
	}
	// Inline tag emotion also accepts '%' suffix.
	spPct, hasPct := parseInlineTags("[sweet=80%]テスト", sb, tagState{style: sb.neutralEntry(), speed: 100})
	if !hasPct || len(spPct) != 1 || math.Abs(float64(spPct[0].state.style.Vec32[0]-0.8)) > 1e-5 {
		t.Fatalf("expected [sweet=80%%] to parse as 0.8, got has=%v spans=%+v", hasPct, spPct)
	}
	// base=0, sweet=1, whisper=2 -> 0 + 0.8*1 + 0.8*2 = 2.4; speed: 1 + 0.8*(-0.05) + 0.8*(-0.1) = 0.88
	if math.Abs(float64(st2.Vec32[0]-2.4)) > 1e-5 {
		t.Fatalf("expected unnormalized Vec32[0]=2.4, got %v", st2.Vec32[0])
	}
	if math.Abs(float64(st2.OverallSpeed-0.88)) > 1e-5 {
		t.Fatalf("expected additive OverallSpeed=0.88, got %v", st2.OverallSpeed)
	}
}

func TestParseInlineTags(t *testing.T) {
	sb := makeTestStylebook()
	base := tagState{style: sb.neutralEntry(), speed: 100, pitch: 0}

	// Plain text without tags or escapes -> hasTags=false.
	spans, has := parseInlineTags("こんにちは世界", sb, base)
	if has || len(spans) != 1 || spans[0].text != "こんにちは世界" {
		t.Fatalf("plain text mismatch: has=%v spans=%+v", has, spans)
	}

	// Unknown brackets stay literal (hasTags=false).
	spans, has = parseInlineTags("参考[1]と[注]と[]と[foo=50]です", sb, base)
	if has || len(spans) != 1 || spans[0].text != "参考[1]と[注]と[]と[foo=50]です" {
		t.Fatalf("unknown brackets should pass through: has=%v spans=%+v", has, spans)
	}

	// Escaped brackets become literal brackets.
	spans, has = parseInlineTags(`\[sweet]はタグじゃない\]`, sb, base)
	if !has || len(spans) != 1 || spans[0].text != "[sweet]はタグじゃない]" {
		t.Fatalf("escape mismatch: has=%v spans=%+v", has, spans)
	}

	// Scoped emotion, shorthand, blend, speed/pitch, pause, closing tag, reset.
	in := "前[sweet=80]甘[pause=350ms][whisper,speed=85%,pitch=-60ct]囁[/whisper]戻[powerful=50,low-key=50,pause:0.5s]混[reset]末[pause]"
	spans, has = parseInlineTags(in, sb, base)
	if !has {
		t.Fatal("expected hasTags=true")
	}
	// Expected spans:
	// 0: "前" (normal, 100, 0)
	// 1: "甘" (sweet=80 -> Vec32[0]=0.8, 100, 0)
	// 2: pause 350ms
	// 3: "囁" (whisper=100 -> Vec32[0]=2.0, 85, -60)
	// 4: "戻" (popped -> sweet=80, 100, 0)
	// 5: pause 500ms
	// 6: "混" (powerful=50+low-key=50 -> Vec32[0]=3.5, 100, 0)
	// 7: "末" (reset -> normal, 100, 0)
	// 8: pause 300ms (bare [pause])
	if len(spans) != 9 {
		t.Fatalf("expected 9 spans, got %d: %+v", len(spans), spans)
	}
	if spans[0].text != "前" || spans[0].state.style.Vec32[0] != 0 {
		t.Errorf("span 0 mismatch: %+v", spans[0])
	}
	if spans[1].text != "甘" || math.Abs(float64(spans[1].state.style.Vec32[0]-0.8)) > 1e-5 {
		t.Errorf("span 1 mismatch: %+v", spans[1])
	}
	if spans[2].pauseMs != 350 {
		t.Errorf("span 2 pause mismatch: %d", spans[2].pauseMs)
	}
	if spans[3].text != "囁" || math.Abs(float64(spans[3].state.style.Vec32[0]-2.0)) > 1e-5 ||
		spans[3].state.speed != 85 || spans[3].state.pitch != -60 {
		t.Errorf("span 3 mismatch: %+v", spans[3])
	}
	if spans[4].text != "戻" || math.Abs(float64(spans[4].state.style.Vec32[0]-0.8)) > 1e-5 ||
		spans[4].state.speed != 100 || spans[4].state.pitch != 0 {
		t.Errorf("span 4 pop mismatch: %+v", spans[4])
	}
	if spans[5].pauseMs != 500 {
		t.Errorf("span 5 pause mismatch: %d", spans[5].pauseMs)
	}
	if spans[6].text != "混" || math.Abs(float64(spans[6].state.style.Vec32[0]-3.5)) > 1e-5 {
		t.Errorf("span 6 blend mismatch: %+v", spans[6])
	}
	if spans[7].text != "末" || spans[7].state.style.Vec32[0] != 0 {
		t.Errorf("span 7 reset mismatch: %+v", spans[7])
	}
	if spans[8].pauseMs != 300 {
		t.Errorf("span 8 bare pause mismatch: %d", spans[8].pauseMs)
	}

	// [normal] overrides non-neutral baseline, while [reset] restores baseline.
	sweetBase := tagState{style: sb.Entries[1], speed: 120, pitch: 40}
	spans, has = parseInlineTags("[normal]中[reset]元", sb, sweetBase)
	if !has || len(spans) != 2 {
		t.Fatalf("normal/reset mismatch: %+v", spans)
	}
	if spans[0].state.style.Vec32[0] != 0 || spans[0].state.speed != 120 {
		t.Errorf("expected neutral style keeping speed 120, got %+v", spans[0].state)
	}
	if spans[1].state.style.Vec32[0] != 1.0 || spans[1].state.speed != 120 || spans[1].state.pitch != 40 {
		t.Errorf("expected baseline restored, got %+v", spans[1].state)
	}

	// Speed/pitch/pause clamping.
	spans, _ = parseInlineTags("[speed=999,pitch=-999,pause=99s]x", sb, base)
	if spans[0].pauseMs != 10000 || spans[1].state.speed != 200 || spans[1].state.pitch != -300 {
		t.Errorf("clamp mismatch: %+v", spans)
	}
}

func TestSmoothFrameStylesRespectsSilence(t *testing.T) {
	// 20 frames: 0..9 style=0, 10..19 style=1 (contiguous speech -> smooth ramp).
	T := 20
	s := make([][32]float32, T)
	b := make([][5]float32, T)
	p := make([]float32, T)
	g := make([]float32, T)
	sil := make([]bool, T)
	for i := 0; i < T; i++ {
		if i < 10 {
			p[i], g[i] = 1.0, 1.0
		} else {
			s[i][0], b[i][0], p[i], g[i] = 1.0, 0.5, 1.2, 0.8
		}
	}
	smoothFrameStyles(s, b, p, g, sil, 4)
	if s[0][0] != 0 || s[19][0] != 1.0 {
		t.Fatalf("far frames modified: s[0]=%v s[19]=%v", s[0][0], s[19][0])
	}
	if !(s[9][0] > 0.1 && s[9][0] < 0.5 && s[10][0] > 0.5 && s[10][0] < 0.9) {
		t.Fatalf("expected monotonic mid-speech ramp, got s[9]=%v s[10]=%v", s[9][0], s[10][0])
	}
	if !(b[9][0] > 0.05 && b[10][0] < 0.45) {
		t.Fatalf("expected smooth bap ramp, got b[9]=%v b[10]=%v", b[9][0], b[10][0])
	}

	// Now put silence at frame 10: 0..9 style=0, 10=sil, 11..19 style=1 (NO bleed!).
	s2 := make([][32]float32, T)
	b2 := make([][5]float32, T)
	p2 := make([]float32, T)
	g2 := make([]float32, T)
	sil2 := make([]bool, T)
	sil2[10] = true
	for i := 0; i < T; i++ {
		if i <= 10 {
			p2[i], g2[i] = 1.0, 1.0
		} else {
			s2[i][0], b2[i][0], p2[i], g2[i] = 1.0, 0.5, 1.2, 0.8
		}
	}
	smoothFrameStyles(s2, b2, p2, g2, sil2, 4)
	if s2[9][0] != 0 || s2[11][0] != 1.0 || p2[9] != 1.0 || p2[11] != 1.2 {
		t.Fatalf("style leaked across silence boundary: s[9]=%v s[11]=%v p[9]=%v p[11]=%v",
			s2[9][0], s2[11][0], p2[9], p2[11])
	}
}

func TestBuildNormalizedSpanMapDigits(t *testing.T) {
	// Span 0: "今年は", Span 1: "2026年"
	raw := "今年は2026年"
	rawSpan := make([]int, len(raw))
	split := len("今年は")
	for i := split; i < len(raw); i++ {
		rawSpan[i] = 1
	}
	norm, nSpan := buildNormalizedSpanMap(raw, rawSpan, nil)
	want := "今年は二千二十六年"
	if norm != want {
		t.Fatalf("norm=%q want %q", norm, want)
	}
	if len(nSpan) != len(norm) {
		t.Fatalf("len(nSpan)=%d != len(norm)=%d", len(nSpan), len(norm))
	}
	for i := 0; i < split; i++ {
		if nSpan[i] != 0 {
			t.Fatalf("byte %d expected span 0, got %d", i, nSpan[i])
		}
	}
	for i := split; i < len(norm); i++ {
		if nSpan[i] != 1 {
			t.Fatalf("byte %d expected span 1, got %d", i, nSpan[i])
		}
	}
}

func TestSynthesizeInlineTagsEndToEnd(t *testing.T) {
	dicDir, _, ok := LocateDicDir("")
	if !ok {
		t.Skip("MeCab dictionary not present")
	}
	opts := DefaultSynthOptions()
	opts.VoicesDir = ".."
	opts.DicDir = dicDir
	if !opts.InlineTags {
		t.Fatal("DefaultSynthOptions should enable InlineTags by default")
	}

	// Verify pause duration increase and valid PCM on first local .ovpk (v1 quantized).
	if _, err := os.Stat("../邪神ちゃん.ovpk"); err == nil {
		jc, err := LoadVoiceWithOptions(opts, "邪神ちゃん")
		if err != nil {
			t.Fatalf("LoadVoice 邪神ちゃん: %v", err)
		}
		basePCM, sr, err := jc.SynthesizeWithOptions("こんにちは！元気ですの！", "", 100, 0, opts)
		if err != nil {
			t.Fatalf("plain synth: %v", err)
		}
		pausePCM, sr2, err := jc.SynthesizeWithOptions("こんにちは！[pause=500ms]元気ですの！", "", 100, 0, opts)
		if err != nil {
			t.Fatalf("pause synth: %v", err)
		}
		if sr != 48000 || sr2 != 48000 {
			t.Fatalf("unexpected sample rates: %d %d", sr, sr2)
		}
		diffMs := float64(len(pausePCM)-len(basePCM)) / float64(sr) * 1000.0
		if math.Abs(diffMs-500.0) > 15.0 {
			t.Fatalf("expected ~500ms extra duration from [pause=500ms], got %.1fms (base=%d pause=%d)",
				diffMs, len(basePCM), len(pausePCM))
		}
		taggedPCM, _, err := jc.SynthesizeWithOptions(
			"[happy=90]嬉しいですの！[pause=250ms][angry=90,speed=115]ちょっと！[sad=80,speed=88]ひどいですの…",
			"", 100, 0, opts,
		)
		if err != nil {
			t.Fatalf("tagged jc synth: %v", err)
		}
		assertValidPCM(t, "jc tagged", taggedPCM)

		// Verify InlineTags=false disables parsing (matches legacy path cleanly).
		noTagOpts := opts
		noTagOpts.InlineTags = false
		rawPCM, _, err := jc.SynthesizeWithOptions("こんにちは[happy=90]ですの", "", 100, 0, noTagOpts)
		if err != nil {
			t.Fatalf("InlineTags=false synth: %v", err)
		}
		assertValidPCM(t, "jc raw", rawPCM)
		if len(rawPCM) == 0 {
			t.Fatal("empty rawPCM")
		}
	}

	// Verify prefix-stripped shorthand & mid-sentence scope on v2 float .ovpk.
	if _, err := os.Stat("../重音テト.ovpk"); err == nil {
		teto, err := LoadVoiceWithOptions(opts, "重音テト")
		if err != nil {
			t.Fatalf("LoadVoice 重音テト: %v", err)
		}
		pcm, _, err := teto.SynthesizeWithOptions(
			"本当は[whisper=90]すごく寂しかった[/]んだよね。[pause=200ms][sweet=85]ありがとう！",
			"", 100, 0, opts,
		)
		if err != nil {
			t.Fatalf("tagged teto synth: %v", err)
		}
		assertValidPCM(t, "teto tagged", pcm)
	}
}

func assertValidPCM(t *testing.T, label string, pcm []float32) {
	t.Helper()
	if len(pcm) < 4800 {
		t.Fatalf("%s: suspiciously short PCM (%d samples)", label, len(pcm))
	}
	var peak float64
	for i, s := range pcm {
		if math.IsNaN(float64(s)) || math.IsInf(float64(s), 0) {
			t.Fatalf("%s: non-finite sample at %d: %v", label, i, s)
		}
		a := math.Abs(float64(s))
		if a > 1.0001 {
			t.Fatalf("%s: sample out of [-1,1] at %d: %v", label, i, s)
		}
		if a > peak {
			peak = a
		}
	}
	if peak < 0.01 {
		t.Fatalf("%s: PCM appears silent (peak=%.5f)", label, peak)
	}
}
