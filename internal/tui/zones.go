package tui

import (
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
)

// zoneRect is an inclusive-start, exclusive-end terminal cell rectangle.
type zoneRect struct {
	id         string
	x0, y0     int
	x1, y1     int // x1 exclusive, y1 inclusive (last row)
}

func (z zoneRect) contains(x, y int) bool {
	return x >= z.x0 && x < z.x1 && y >= z.y0 && y <= z.y1
}

func (z zoneRect) fracX(x int) float64 {
	w := z.x1 - z.x0
	if w <= 1 {
		return 0
	}
	return clampF(float64(x-z.x0)/float64(w-1), 0, 1)
}

// zoneTracker records exact clickable terminal cell rectangles during View()
// using zero-width private CSI markers (\x1b[<num>z) that lipgloss ignores when
// measuring string width, then strips all markers before returning the frame.
type zoneTracker struct {
	mu      sync.RWMutex
	nextID  int
	idToKey map[int]string
	zones   map[string]zoneRect
	order   []string // innermost / last-opened first via hit()
}

func newZoneTracker() *zoneTracker {
	return &zoneTracker{
		idToKey: map[int]string{},
		zones:   map[string]zoneRect{},
	}
}

func (zt *zoneTracker) beginFrame() {
	zt.mu.Lock()
	zt.nextID = 1
	clear(zt.idToKey)
	zt.mu.Unlock()
}

// mark wraps a single-line string s with matched zero-width CSI private markers.
func (zt *zoneTracker) mark(key, s string) string {
	if zt == nil || key == "" || s == "" {
		return s
	}
	if strings.ContainsRune(s, '\n') {
		return zt.markLines(key, s)
	}
	zt.mu.Lock()
	id := zt.nextID
	zt.nextID++
	zt.idToKey[id] = key
	zt.mu.Unlock()
	tag := "\x1b[" + strconv.Itoa(id) + "z"
	return tag + s + tag
}

// markLines marks each line independently with the same zone key so multi-line
// boxes joined horizontally via lipgloss.JoinHorizontal keep exact bounds.
func (zt *zoneTracker) markLines(key, s string) string {
	lines := strings.Split(s, "\n")
	for i, ln := range lines {
		if ln == "" {
			continue
		}
		zt.mu.Lock()
		id := zt.nextID
		zt.nextID++
		zt.idToKey[id] = key
		zt.mu.Unlock()
		tag := "\x1b[" + strconv.Itoa(id) + "z"
		lines[i] = tag + ln + tag
	}
	return strings.Join(lines, "\n")
}

// scan strips every \x1b[<id>z marker from frame and stores cell bounding boxes.
func (zt *zoneTracker) scan(frame string) string {
	if zt == nil {
		return frame
	}
	zt.mu.Lock()
	defer zt.mu.Unlock()

	clear(zt.zones)
	zt.order = zt.order[:0]

	var out strings.Builder
	out.Grow(len(frame))

	open := map[int]bool{}
	x, y := 0, 0
	n := len(frame)

	for i := 0; i < n; {
		b := frame[i]
		if b == '\n' {
			out.WriteByte('\n')
			x = 0
			y++
			i++
			continue
		}
		if b == '\x1b' && i+1 < n && frame[i+1] == '[' {
			// Scan CSI sequence: \x1b[ [params 0x30-0x3F]* [interm 0x20-0x2F]* <final 0x40-0x7E>
			j := i + 2
			allDigits := true
			for j < n && frame[j] >= 0x20 && frame[j] <= 0x3F {
				if frame[j] < '0' || frame[j] > '9' {
					allDigits = false
				}
				j++
			}
			if j < n && frame[j] >= 0x40 && frame[j] <= 0x7E {
				final := frame[j]
				if final == 'z' && allDigits && j > i+2 {
					if id, err := strconv.Atoi(frame[i+2 : j]); err == nil {
						if key, ok := zt.idToKey[id]; ok {
							if !open[id] {
								open[id] = true
								if prev, exists := zt.zones[key]; exists {
									if x < prev.x0 {
										prev.x0 = x
									}
									if y < prev.y0 {
										prev.y0 = y
									}
									if y > prev.y1 {
										prev.y1 = y
									}
									zt.zones[key] = prev
								} else {
									zt.zones[key] = zoneRect{id: key, x0: x, y0: y, x1: x, y1: y}
									zt.order = append(zt.order, key)
								}
							} else {
								delete(open, id)
								r := zt.zones[key]
								if x > r.x1 {
									r.x1 = x
								}
								if y > r.y1 {
									r.y1 = y
								}
								zt.zones[key] = r
							}
							i = j + 1
							continue
						}
					}
				}
				out.WriteString(frame[i : j+1])
				i = j + 1
				continue
			}
		}
		cw := 1
		if b < 0x80 {
			out.WriteByte(b)
			if b < 0x20 || b == 0x7f {
				cw = 0
			}
			i++
		} else {
			_, sz := utf8.DecodeRuneInString(frame[i:])
			if sz <= 0 {
				sz = 1
			}
			seg := frame[i : i+sz]
			out.WriteString(seg)
			// Match lipgloss's own cell-width measurement (East-Asian ambiguous
			// box/slider glyphs like │ ─ ━ ┃ • ▁..█ are width 1 in terminals even
			// under LANG=zh_CN.UTF-8, whereas go-runewidth counts them as width 2).
			cw = lipgloss.Width(seg)
			if cw < 0 {
				cw = 0
			}
			i += sz
		}
		x += cw
		for id := range open {
			key := zt.idToKey[id]
			zr := zt.zones[key]
			if x-cw < zr.x0 {
				zr.x0 = x - cw
			}
			if x > zr.x1 {
				zr.x1 = x
			}
			if y > zr.y1 {
				zr.y1 = y
			}
			zt.zones[key] = zr
		}
	}
	return out.String()
}

// hit returns the innermost marked zone containing terminal cell (x, y).
func (zt *zoneTracker) hit(x, y int) (zoneRect, bool) {
	if zt == nil {
		return zoneRect{}, false
	}
	zt.mu.RLock()
	defer zt.mu.RUnlock()
	for i := len(zt.order) - 1; i >= 0; i-- {
		r := zt.zones[zt.order[i]]
		if r.contains(x, y) {
			return r, true
		}
	}
	return zoneRect{}, false
}

func (zt *zoneTracker) get(key string) (zoneRect, bool) {
	if zt == nil {
		return zoneRect{}, false
	}
	zt.mu.RLock()
	defer zt.mu.RUnlock()
	r, ok := zt.zones[key]
	return r, ok
}

// renderCenteredOverlay places a styled modal box centered over the terminal area.
func renderCenteredOverlay(w, h int, bg lipgloss.Color, modal string) string {
	return lipgloss.Place(
		w, h,
		lipgloss.Center, lipgloss.Center,
		modal,
		lipgloss.WithWhitespaceBackground(bg),
		lipgloss.WithWhitespaceChars(" "),
	)
}

// extractBgANSI asks lipgloss for the exact SGR background sequence matching the
// active color profile (TrueColor, ANSI256, ANSI, or "" when color is disabled).
func extractBgANSI(bg lipgloss.Color) string {
	if bg == "" {
		return ""
	}
	sample := lipgloss.NewStyle().Background(bg).Render("X")
	idx := strings.IndexByte(sample, 'X')
	if idx <= 0 {
		return ""
	}
	return sample[:idx]
}

// updateSGRBg tracks whether an ANSI SGR sequence (\x1b[<params>m) leaves an
// explicit background color active. Properly skips 38/48 extended color params
// so RGB values like 0 or 49 are never mistaken for reset/default-background.
func updateSGRBg(params string, hasBg bool) bool {
	if params == "" {
		return false
	}
	parts := strings.Split(params, ";")
	for i := 0; i < len(parts); i++ {
		tok := parts[i]
		if tok == "" || tok == "0" || tok == "49" {
			hasBg = false
			continue
		}
		if strings.HasPrefix(tok, "48:") {
			hasBg = true
			continue
		}
		if strings.HasPrefix(tok, "38:") {
			continue
		}
		code, err := strconv.Atoi(tok)
		if err != nil {
			continue
		}
		switch {
		case code == 0 || code == 49:
			hasBg = false
		case (code >= 40 && code <= 47) || (code >= 100 && code <= 107):
			hasBg = true
		case code == 48:
			if i+1 < len(parts) {
				switch parts[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
			hasBg = true
		case code == 38:
			if i+1 < len(parts) {
				switch parts[i+1] {
				case "5":
					i += 2
				case "2":
					i += 4
				}
			}
		}
	}
	return hasBg
}

// fillUnsetBg injects the enclosing ANSI background sequence before any visible
// rune (including spaces emitted after nested \x1b[0m resets or lipgloss
// JoinVertical/JoinHorizontal padding) that lacks an explicit background color.
// Existing inner backgrounds (badges, pills, nested boxes) and private CSI zone
// markers (\x1b[<id>z) are preserved untouched.
func fillUnsetBg(s string, bg lipgloss.Color) string {
	bgSeq := extractBgANSI(bg)
	if bgSeq == "" || s == "" {
		return s
	}
	var out strings.Builder
	out.Grow(len(s) + 64)
	hasBg := false
	n := len(s)
	for i := 0; i < n; {
		b := s[i]
		if b == '\n' {
			if hasBg {
				out.WriteString("\x1b[0m")
				hasBg = false
			}
			out.WriteByte('\n')
			i++
			continue
		}
		if b == '\x1b' && i+1 < n && s[i+1] == '[' {
			j := i + 2
			for j < n && s[j] >= 0x20 && s[j] <= 0x3F {
				j++
			}
			if j < n && s[j] >= 0x40 && s[j] <= 0x7E {
				if s[j] == 'm' {
					hasBg = updateSGRBg(s[i+2:j], hasBg)
				}
				out.WriteString(s[i : j+1])
				i = j + 1
				continue
			}
		}
		if !hasBg {
			out.WriteString(bgSeq)
			hasBg = true
		}
		_, sz := utf8.DecodeRuneInString(s[i:])
		if sz <= 0 {
			sz = 1
		}
		out.WriteString(s[i : i+sz])
		i += sz
	}
	if hasBg {
		out.WriteString("\x1b[0m")
	}
	return out.String()
}
