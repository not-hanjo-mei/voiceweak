package syllafmt

// tags.go — inline emotion, prosody, and pause tag parser for single-speaker
// multi-emotion synthesis (e.g. "こんにちは！[happy=80]嬉しい！[pause=300ms][sad=70]でも…[/]").
//
// Supported tags inside [...]:
//   - Any emotion name in the active voicebank's Stylebook (exact or without
//     the voicebank prefix, e.g. "sweet" -> "teto-sweet"), with optional "=0..100"
//     (or "=0..100%") mix percentage relative to normal/neutral (omitted defaults
//     to 100). Multiple emotions combine additively without normalization:
//     out = base + sum((entry_i - base) * (w_i / 100)).
//   - "normal" / "neutral" — explicit unblended base style (ignores utterance -e)
//   - "reset" — restore utterance baseline emotion, speed, and pitch
//   - "/" or "/<name>" — pop previous scoped state (falls back to baseline)
//   - "speed=50..200" — override speech speed percentage for following text
//   - "pitch=-300..300" — override pitch shift in cents (+50, -80, etc.)
//   - "pause=300ms" / "pause=0.5s" / "pause=300" — insert exact silence frames
//
// Any [...] containing an unrecognized token is left intact as literal text
// (so ordinary brackets like [1] or [注] pass through safely). Use \[ to escape.

import (
	"math"
	"strconv"
	"strings"
)

// tagState holds active style & prosody settings at a point in the utterance.
type tagState struct {
	style StyleEntry
	speed int
	pitch int
}

// textSpan is one contiguous run of plain text sharing a tagState, or a pause.
type textSpan struct {
	text    string
	state   tagState
	pauseMs int // >0 for explicit [pause=...] marker
}

// resolveStyleEntry finds a StyleEntry by exact case-insensitive name, or by
// prefix-stripped shorthand (e.g. "sweet" -> "teto-sweet").
func (s *Stylebook) resolveStyleEntry(name string) *StyleEntry {
	q := strings.ToLower(strings.TrimSpace(name))
	if q == "" {
		return nil
	}
	for i := range s.Entries {
		if strings.ToLower(s.Entries[i].Name) == q {
			return &s.Entries[i]
		}
	}
	// Shorthand: match suffix after first '-' (e.g. "teto-sweet" -> "sweet").
	var match *StyleEntry
	for i := range s.Entries {
		en := strings.ToLower(s.Entries[i].Name)
		if dash := strings.IndexByte(en, '-'); dash >= 0 && en[dash+1:] == q {
			if match != nil {
				return nil // ambiguous
			}
			match = &s.Entries[i]
		}
	}
	return match
}

func (s *Stylebook) neutralEntry() StyleEntry {
	if len(s.Entries) == 0 {
		return StyleEntry{}
	}
	for _, e := range s.Entries {
		if e.Name == "normal" || e.Name == "neutral" {
			return e
		}
	}
	return s.Entries[0]
}

func parsePauseMs(raw string) (int, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return 0, false
	}
	mult := 1.0
	switch {
	case strings.HasSuffix(v, "ms"):
		v = strings.TrimSpace(strings.TrimSuffix(v, "ms"))
	case strings.HasSuffix(v, "s"):
		v = strings.TrimSpace(strings.TrimSuffix(v, "s"))
		mult = 1000.0
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) || f <= 0 {
		return 0, false
	}
	ms := int(math.Round(f * mult))
	if ms < 10 {
		ms = 10
	} else if ms > 10000 {
		ms = 10000
	}
	return ms, true
}

type parsedTag struct {
	isPop       bool
	isReset     bool
	isNeutral   bool
	emoParts    []string
	hasSpeed    bool
	speed       int
	hasPitch    bool
	pitch       int
	pauseMs     int
	changesTone bool
}

func tryParseTagBody(body string, sb *Stylebook) (parsedTag, bool) {
	b := strings.TrimSpace(body)
	if b == "" {
		return parsedTag{}, false
	}
	// Closing tag: [/] or [/happy] or [/sweet]
	if strings.HasPrefix(b, "/") {
		rest := strings.TrimSpace(b[1:])
		if rest == "" || rest == "reset" || rest == "normal" || rest == "neutral" ||
			rest == "speed" || rest == "pitch" || (sb != nil && sb.resolveStyleEntry(rest) != nil) {
			return parsedTag{isPop: true}, true
		}
		return parsedTag{}, false
	}

	var pt parsedTag
	tokens := strings.Split(b, ",")
	for _, rawTok := range tokens {
		tok := strings.TrimSpace(rawTok)
		if tok == "" {
			return parsedTag{}, false
		}
		low := strings.ToLower(tok)
		if low == "reset" {
			pt.isReset = true
			pt.changesTone = true
			continue
		}
		if low == "normal" || low == "neutral" {
			pt.isNeutral = true
			pt.changesTone = true
			continue
		}
		key, val, hasEq := tok, "", false
		if eq := strings.IndexByte(tok, '='); eq >= 0 {
			key = strings.TrimSpace(tok[:eq])
			val = strings.TrimSpace(tok[eq+1:])
			hasEq = true
		} else if col := strings.IndexByte(tok, ':'); col >= 0 {
			key = strings.TrimSpace(tok[:col])
			val = strings.TrimSpace(tok[col+1:])
			hasEq = true
		}
		kLow := strings.ToLower(key)
		switch kLow {
		case "pause", "break", "sil":
			if !hasEq {
				pt.pauseMs = 300
				continue
			}
			ms, ok := parsePauseMs(val)
			if !ok {
				return parsedTag{}, false
			}
			pt.pauseMs += ms
			continue
		case "speed", "spd":
			if !hasEq {
				return parsedTag{}, false
			}
			v, err := strconv.ParseFloat(strings.TrimSuffix(val, "%"), 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return parsedTag{}, false
			}
			iv := int(math.Round(v))
			if iv < 50 {
				iv = 50
			} else if iv > 200 {
				iv = 200
			}
			pt.hasSpeed = true
			pt.speed = iv
			pt.changesTone = true
			continue
		case "pitch", "pit":
			if !hasEq {
				return parsedTag{}, false
			}
			val = strings.TrimSpace(strings.TrimSuffix(strings.ToLower(val), "ct"))
			v, err := strconv.ParseFloat(val, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				return parsedTag{}, false
			}
			iv := int(math.Round(v))
			if iv < -300 {
				iv = -300
			} else if iv > 300 {
				iv = 300
			}
			pt.hasPitch = true
			pt.pitch = iv
			pt.changesTone = true
			continue
		}
		// Must match a known emotion entry in Stylebook.
		if sb == nil {
			return parsedTag{}, false
		}
		ent := sb.resolveStyleEntry(key)
		if ent == nil {
			return parsedTag{}, false
		}
		if hasEq {
			w, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(val, "%")), 64)
			if err != nil || math.IsNaN(w) || math.IsInf(w, 0) {
				return parsedTag{}, false
			}
			if w < 0 {
				w = 0
			} else if w > 100 {
				w = 100
			}
			pt.emoParts = append(pt.emoParts, ent.Name+"="+strconv.FormatFloat(w, 'f', -1, 64))
		} else {
			pt.emoParts = append(pt.emoParts, ent.Name+"=100")
		}
		pt.changesTone = true
	}
	return pt, true
}

// parseInlineTags splits text into ordered textSpan chunks carrying resolved
// per-span StyleEntry, speed, pitch, and optional explicit pauses.
// hasTags is false when no valid tag or escape was encountered.
func parseInlineTags(text string, sb *Stylebook, base tagState) (spans []textSpan, hasTags bool) {
	if !strings.ContainsAny(text, "[\\") {
		return []textSpan{{text: text, state: base}}, false
	}
	cur := base
	var stack []tagState
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			spans = append(spans, textSpan{text: buf.String(), state: cur})
			buf.Reset()
		}
	}

	n := len(text)
	for i := 0; i < n; {
		// Escaped bracket: \[ or \]
		if text[i] == '\\' && i+1 < n && (text[i+1] == '[' || text[i+1] == ']') {
			buf.WriteByte(text[i+1])
			hasTags = true
			i += 2
			continue
		}
		if text[i] == '[' {
			closeIdx := strings.IndexByte(text[i+1:], ']')
			if closeIdx > 0 {
				body := text[i+1 : i+1+closeIdx]
				if !strings.ContainsAny(body, "[\n") {
					if pt, ok := tryParseTagBody(body, sb); ok {
						hasTags = true
						flush()
						if pt.pauseMs > 0 {
							spans = append(spans, textSpan{pauseMs: pt.pauseMs, state: cur})
						}
						switch {
						case pt.isPop:
							if len(stack) > 0 {
								cur = stack[len(stack)-1]
								stack = stack[:len(stack)-1]
							} else {
								cur = base
							}
						case pt.isReset:
							stack = nil
							cur = base
							if len(pt.emoParts) > 0 {
								if st, err := sb.BlendStyle(strings.Join(pt.emoParts, ",")); err == nil {
									cur.style = st
								}
							}
							if pt.hasSpeed {
								cur.speed = pt.speed
							}
							if pt.hasPitch {
								cur.pitch = pt.pitch
							}
						case pt.changesTone:
							stack = append(stack, cur)
							if pt.isNeutral && len(pt.emoParts) == 0 {
								cur.style = sb.neutralEntry()
							} else if len(pt.emoParts) > 0 {
								if st, err := sb.BlendStyle(strings.Join(pt.emoParts, ",")); err == nil {
									cur.style = st
								}
							}
							if pt.hasSpeed {
								cur.speed = pt.speed
							}
							if pt.hasPitch {
								cur.pitch = pt.pitch
							}
						}
						i += closeIdx + 2
						continue
					}
				}
			}
		}
		buf.WriteByte(text[i])
		i++
	}
	flush()
	if !hasTags {
		return []textSpan{{text: text, state: base}}, false
	}
	return spans, true
}

// smoothFrameStyles applies a short symmetric raised-cosine transition across
// adjacent non-silence frames when frame style changes mid-speech, eliminating
// abrupt timbre/loudness discontinuities without smearing across pauses.
func smoothFrameStyles(
	styles [][32]float32,
	baps [][5]float32,
	pitchScale []float32,
	gainLin []float32,
	isSil []bool,
	halfWin int,
) {
	T := len(styles)
	if T <= 1 || halfWin <= 0 {
		return
	}
	// Precompute raised-cosine kernel weights over [-halfWin .. +halfWin].
	kw := make([]float32, 2*halfWin+1)
	for d := -halfWin; d <= halfWin; d++ {
		u := float64(d) / float64(halfWin+1)
		kw[d+halfWin] = float32(0.5 * (1.0 + math.Cos(math.Pi*u)))
	}
	origS := make([][32]float32, T)
	origB := make([][5]float32, T)
	origP := make([]float32, T)
	origG := make([]float32, T)
	copy(origS, styles)
	copy(origB, baps)
	copy(origP, pitchScale)
	copy(origG, gainLin)

	for t := 0; t < T; t++ {
		if isSil[t] {
			continue
		}
		// Fast check: skip frames far from any style boundary.
		lo := t - halfWin
		if lo < 0 {
			lo = 0
		}
		hi := t + halfWin
		if hi >= T {
			hi = T - 1
		}
		same := true
		for k := t - 1; k >= lo && !isSil[k]; k-- {
			if origS[k] != origS[t] || origB[k] != origB[t] || origP[k] != origP[t] || origG[k] != origG[t] {
				same = false
				break
			}
		}
		if same {
			for k := t + 1; k <= hi && !isSil[k]; k++ {
				if origS[k] != origS[t] || origB[k] != origB[t] || origP[k] != origP[t] || origG[k] != origG[t] {
					same = false
					break
				}
			}
		}
		if same {
			continue
		}
		var wSum float32
		var sAcc [32]float32
		var bAcc [5]float32
		var pAcc, gAcc float32
		// Expand left & right stopping at silence boundaries so styles don't leak across pauses.
		for k := t; k >= lo && !isSil[k]; k-- {
			w := kw[k-t+halfWin]
			wSum += w
			for j := 0; j < 32; j++ {
				sAcc[j] += origS[k][j] * w
			}
			for j := 0; j < 5; j++ {
				bAcc[j] += origB[k][j] * w
			}
			pAcc += origP[k] * w
			gAcc += origG[k] * w
		}
		for k := t + 1; k <= hi && !isSil[k]; k++ {
			w := kw[k-t+halfWin]
			wSum += w
			for j := 0; j < 32; j++ {
				sAcc[j] += origS[k][j] * w
			}
			for j := 0; j < 5; j++ {
				bAcc[j] += origB[k][j] * w
			}
			pAcc += origP[k] * w
			gAcc += origG[k] * w
		}
		if wSum > 0 {
			inv := 1.0 / wSum
			for j := 0; j < 32; j++ {
				styles[t][j] = sAcc[j] * inv
			}
			for j := 0; j < 5; j++ {
				baps[t][j] = bAcc[j] * inv
			}
			pitchScale[t] = pAcc * inv
			gainLin[t] = gAcc * inv
		}
	}
}
