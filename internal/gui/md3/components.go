package md3

import (
	"math"
	"runtime"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	animFast   = 140 * time.Millisecond
	animMedium = 210 * time.Millisecond
)

var (
	springExpressive = ui.SpringOptions{Duration: 260 * time.Millisecond, Bounce: 0.22}
	springTactile    = ui.SpringOptions{Duration: 150 * time.Millisecond, Bounce: 0.14}
	animColor        = ui.Animation{Duration: 180 * time.Millisecond, Ease: ui.EaseOut}
)

var hueRamp = func() [25]ui.Color {
	var ramp [25]ui.Color
	for i := range ramp {
		ramp[i] = ColorFromHue(float64(i%24) * 15.0)
	}
	return ramp
}()

// NavRailItem draws a Material Design 3 navigation rail destination.
// When expanded is false, an icon pill sits above a compact label; when true,
// the icon and label share a wide horizontal pill row.
func NavRailItem(c *ui.Context, sc Scheme, key any, icon *ui.SVG, label string, active, expanded bool) bool {
	if expanded {
		btn := ui.ButtonBase(c.Key(key)).
			FillWidth().Height(46).PaddingX(14).Radius(23).
			Cursor(ui.CursorPointer).Label(label).FocusRing(false)
		bg := ui.Transparent
		fg := sc.OnSurfaceVariant
		if active {
			bg = sc.SecondaryContainer
			fg = sc.OnSecondaryContainer
		}
		if btn.Pressed() {
			bg = StateLayer(bg, sc.OnSurface, 0.12)
		} else if btn.Hovered() {
			if active {
				bg = StateLayer(bg, sc.OnSecondaryContainer, 0.08)
			} else {
				bg = sc.OnSurface.Alpha(0.06)
			}
		}
		btn.Background(bg).Children(func() {
			ui.Row(c).Fill().AlignItems(ui.Center).Gap(12).Children(func() {
				ui.Icon(c, icon).Size(20, 20).TextColor(fg)
				t := ui.Text(c, label).FontSize(13.5).TextColor(fg)
				if active {
					t.FontWeight(600)
				} else {
					t.FontWeight(500)
				}
			})
		})
		return btn.Clicked()
	}

	btn := ui.ButtonBase(c.Key(key)).
		FillWidth().PaddingY(4).Cursor(ui.CursorPointer).Label(label).FocusRing(false)
	pillW := btn.Spring("pillW", pickF(active, 56, 28), springExpressive)
	pillA := btn.Animate("pillA", pickF(active, 1, 0), animFast)
	hovered := btn.Hovered()
	pressed := btn.Pressed()
	targetFG := sc.OnSurfaceVariant
	if active {
		targetFG = sc.OnSecondaryContainer
	}
	fg := btn.AnimateColor("fg", targetFG, animColor)
	btn.Children(func() {
		ui.Column(c).FillWidth().AlignItems(ui.Center).Gap(4).Children(func() {
			ui.Box(c).Size(56, 32).Draw(func(p *ui.Painter, r ui.Rect) {
				if pillA > 0.01 {
					bg := sc.SecondaryContainer
					if active && pressed {
						bg = StateLayer(bg, sc.OnSecondaryContainer, 0.12)
					} else if active && hovered {
						bg = StateLayer(bg, sc.OnSecondaryContainer, 0.08)
					}
					w := min(max(pillW, 12), r.W)
					px := r.X + (r.W-w)/2
					p.Fill(ui.Rect{X: px, Y: r.Y, W: w, H: r.H}, bg.Alpha(pillA), r.H/2)
				}
				if !active && pressed {
					p.Fill(r, sc.OnSurface.Alpha(0.11), r.H/2)
				} else if !active && hovered {
					p.Fill(r, sc.OnSurface.Alpha(0.06), r.H/2)
				}
				ir := ui.Rect{X: r.X + (r.W-20)/2, Y: r.Y + (r.H-20)/2, W: 20, H: 20}
				p.Icon(icon, ir, fg)
			})
			t := ui.Text(c, label).FontSize(11).TextColor(pickC(active, sc.OnSurface, sc.OnSurfaceVariant))
			if active {
				t.FontWeight(600)
			} else {
				t.FontWeight(500)
			}
		})
	})
	return btn.Clicked()
}

// NavBarItem draws a Material Design 3 bottom navigation bar destination for
// compact/phone layouts, with an animated active indicator pill and optional dot badge.
func NavBarItem(c *ui.Context, sc Scheme, key any, icon *ui.SVG, label string, active, badge bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Grow(1).MinWidth(0).FillHeight().PaddingY(4).
		Cursor(ui.CursorPointer).Label(label).FocusRing(false)
	pillW := btn.Spring("pillW", pickF(active, 52, 24), springExpressive)
	pillA := btn.Animate("pillA", pickF(active, 1, 0), animFast)
	pressed := btn.Pressed()
	targetFG := sc.OnSurfaceVariant
	if active {
		targetFG = sc.OnSecondaryContainer
	}
	fg := btn.AnimateColor("fg", targetFG, animColor)
	btn.Children(func() {
		ui.Column(c).Fill().AlignItems(ui.Center).Justify(ui.Center).Gap(3).Children(func() {
			ui.Box(c).Size(52, 28).Draw(func(p *ui.Painter, r ui.Rect) {
				if pillA > 0.01 {
					bg := sc.SecondaryContainer
					if active && pressed {
						bg = StateLayer(bg, sc.OnSecondaryContainer, 0.12)
					}
					w := min(max(pillW, 12), r.W)
					px := r.X + (r.W-w)/2
					p.Fill(ui.Rect{X: px, Y: r.Y, W: w, H: r.H}, bg.Alpha(pillA), r.H/2)
				}
				if !active && pressed {
					p.Fill(r, sc.OnSurface.Alpha(0.11), r.H/2)
				}
				ir := ui.Rect{X: r.X + (r.W-20)/2, Y: r.Y + (r.H-20)/2, W: 20, H: 20}
				p.Icon(icon, ir, fg)
				if badge {
					p.Fill(ui.Rect{X: ir.X + ir.W - 2, Y: ir.Y - 1, W: 7, H: 7}, sc.Tertiary, 3.5)
				}
			})
			t := ui.Text(c, label).FontSize(10.5).MaxLines(1).Ellipsis("…").
				TextColor(pickC(active, sc.OnSurface, sc.OnSurfaceVariant))
			if active {
				t.FontWeight(700)
			} else {
				t.FontWeight(500)
			}
		})
	})
	return btn.Clicked()
}

// SegmentedPills renders an MD3 Expressive connected pill selector.
// The active segment morphs into a full capsule; unselected segments have soft
// small inner corners and rounded outer end-caps.
func SegmentedPills(c *ui.Context, sc Scheme, key any, labels []string, selected *int) bool {
	return segmentedPills(c, sc, key, labels, selected, false)
}

// SegmentedPillsCompact renders a full-width compact pill selector suited to narrow screens.
func SegmentedPillsCompact(c *ui.Context, sc Scheme, key any, labels []string, selected *int) bool {
	return segmentedPills(c, sc, key, labels, selected, true)
}

func segmentedPills(c *ui.Context, sc Scheme, key any, labels []string, selected *int, compact bool) bool {
	changed := false
	row := ui.Row(c.Key(key)).Gap(3).AlignItems(ui.Center)
	if compact {
		row.FillWidth()
	}
	row.Children(func() {
		n := len(labels)
		for i, lbl := range labels {
			active := *selected == i
			btn := ui.ButtonBase(c.Key(i)).
				Height(pickF(compact, 38, 36)).PaddingX(pickF(compact, 6, 16)).
				Cursor(ui.CursorPointer).Label(lbl).FocusRing(false)
			if compact {
				btn.Grow(1).MinWidth(0)
			}

			rL := float32(7)
			rR := float32(7)
			if i == 0 || active {
				rL = pickF(compact, 19, 18)
			}
			if i == n-1 || active {
				rR = pickF(compact, 19, 18)
			}
			bg := sc.SecondaryContainer
			fg := sc.OnSecondaryContainer
			if active {
				bg = sc.Secondary
				fg = sc.OnSecondary
			}
			if btn.Pressed() {
				bg = StateLayer(bg, fg, 0.14)
			} else if btn.Hovered() {
				bg = StateLayer(bg, fg, 0.08)
			}
			btn.Radius(rL, rR, rR, rL).Background(bg).Children(func() {
				ui.Row(c).FillHeight().Center().Children(func() {
					t := ui.Text(c, lbl).FontSize(pickF(compact, 12, 13)).TextColor(fg).MaxLines(1).Ellipsis("…")
					if active {
						t.FontWeight(600)
					} else {
						t.FontWeight(500)
					}
				})
			})
			if btn.Clicked() && !active {
				*selected = i
				changed = true
			}
		}
	})
	return changed
}

// ButtonVariant picks MD3 button emphasis.
type ButtonVariant uint8

const (
	BtnFilled ButtonVariant = iota
	BtnTonal
	BtnOutlined
	BtnText
	BtnDangerTonal
)

// Button draws an MD3 pill button with optional leading icon.
func Button(c *ui.Context, sc Scheme, key any, label string, icon *ui.SVG, variant ButtonVariant, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Height(40).PaddingX(pickF(icon != nil, 16, 20)).
		Radius(20).Cursor(pickCursor(!disabled, ui.CursorPointer, ui.CursorDefault)).
		Label(label).Disabled(disabled).FocusRing(false)

	var bg, fg, border ui.Color
	var bw float32
	switch variant {
	case BtnFilled:
		bg, fg = sc.Primary, sc.OnPrimary
	case BtnTonal:
		bg, fg = sc.SecondaryContainer, sc.OnSecondaryContainer
	case BtnOutlined:
		bg, fg, border, bw = ui.Transparent, sc.Primary, sc.Outline, 1
	case BtnDangerTonal:
		bg, fg = sc.ErrorContainer, sc.OnErrorContainer
	default:
		bg, fg = ui.Transparent, sc.Primary
	}
	if disabled {
		if variant == BtnFilled || variant == BtnTonal || variant == BtnDangerTonal {
			bg = sc.OnSurface.Alpha(0.10)
		}
		fg = sc.OnSurface.Alpha(0.38)
		if bw > 0 {
			border = sc.OnSurface.Alpha(0.14)
		}
	} else if btn.Pressed() {
		bg = StateLayer(pickC(bg.A == 0, sc.Surface, bg), fg, 0.12)
	} else if btn.Hovered() {
		bg = StateLayer(pickC(bg.A == 0, sc.Surface, bg), fg, 0.08)
	}

	rad := btn.Spring("rad", pickF(btn.Pressed() && !disabled, 12, 20), springTactile)
	scale := btn.Spring("sc", pickF(btn.Pressed() && !disabled, 0.96, 1.0), springTactile)
	animBG := btn.AnimateColor("bg", bg, animColor)
	btn.Background(animBG).Radius(max(rad, 4)).TransformOrigin(0.5, 0.5).Scale(scale, scale)
	if bw > 0 {
		btn.Border(bw, border)
	}
	btn.Children(func() {
		ui.Row(c).FillHeight().AlignItems(ui.Center).Gap(8).Children(func() {
			if icon != nil {
				ui.Icon(c, icon).Size(17, 17).TextColor(fg)
			}
			ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(fg)
		})
	})
	return btn.Clicked()
}

// IconButton draws a circular or morphing-squircle icon-only MD3 button.
func IconButton(c *ui.Context, sc Scheme, key any, icon *ui.SVG, label string, size float32, variant ButtonVariant, active, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Size(size, size).
		Cursor(pickCursor(!disabled, ui.CursorPointer, ui.CursorDefault)).
		Label(label).Disabled(disabled).FocusRing(false)

	var bg, fg ui.Color
	var bw float32
	var border ui.Color
	switch variant {
	case BtnFilled:
		bg, fg = sc.Primary, sc.OnPrimary
	case BtnTonal:
		bg, fg = sc.SecondaryContainer, sc.OnSecondaryContainer
	case BtnOutlined:
		bg, fg, border, bw = ui.Transparent, sc.OnSurfaceVariant, sc.OutlineVariant, 1
	case BtnDangerTonal:
		bg, fg = sc.ErrorContainer, sc.OnErrorContainer
	default:
		bg = ui.Transparent
		fg = pickC(active, sc.Primary, sc.OnSurfaceVariant)
	}
	if active && variant == BtnTonal {
		bg, fg = sc.PrimaryContainer, sc.OnPrimaryContainer
	}
	if disabled {
		if variant == BtnFilled || variant == BtnTonal || variant == BtnDangerTonal {
			bg = sc.OnSurface.Alpha(0.10)
		}
		fg = sc.OnSurface.Alpha(0.38)
	} else if btn.Pressed() {
		bg = StateLayer(pickC(bg.A == 0, sc.SurfaceContainerHigh, bg), fg, 0.14)
	} else if btn.Hovered() {
		bg = StateLayer(pickC(bg.A == 0, sc.SurfaceContainerHigh, bg), fg, 0.08)
	}

	targetR := size / 2
	if active && variant == BtnFilled {
		targetR = size * 0.30 // Expressive circle -> squircle when playing
	}
	if btn.Pressed() && !disabled {
		targetR = size * 0.28
	}
	rad := btn.Spring("r", targetR, springTactile)
	scale := btn.Spring("sc", pickF(btn.Pressed() && !disabled, 0.92, 1.0), springTactile)
	animBG := btn.AnimateColor("bg", bg, animColor)
	iconSz := size * 0.48
	if iconSz < 16 {
		iconSz = 16
	}
	if iconSz > 24 {
		iconSz = 24
	}
	btn.Background(animBG).Radius(max(rad, 4)).TransformOrigin(0.5, 0.5).Scale(scale, scale)
	if bw > 0 {
		btn.Border(bw, border)
	}
	btn.Children(func() {
		ui.Box(c).Fill().Center().Children(func() {
			ui.Icon(c, icon).Size(iconSz, iconSz).TextColor(fg)
		})
	})
	return btn.Clicked()
}

// Chip renders a compact MD3 filter/selection chip.
func Chip(c *ui.Context, sc Scheme, key any, label string, selected, showCheck, disabled bool) bool {
	btn := ui.ButtonBase(c.Key(key)).
		Height(32).PaddingX(12).Radius(10).
		Cursor(pickCursor(!disabled, ui.CursorPointer, ui.CursorDefault)).
		Label(label).Disabled(disabled).FocusRing(false)

	bg := ui.Transparent
	fg := sc.OnSurfaceVariant
	border := sc.OutlineVariant
	bw := float32(1)
	if selected {
		bg = sc.SecondaryContainer
		fg = sc.OnSecondaryContainer
		bw = 0
	}
	if disabled {
		fg = sc.OnSurface.Alpha(0.35)
		border = sc.OnSurface.Alpha(0.12)
	} else if btn.Pressed() {
		bg = StateLayer(pickC(bg.A == 0, sc.Surface, bg), fg, 0.12)
	} else if btn.Hovered() {
		bg = StateLayer(pickC(bg.A == 0, sc.Surface, bg), fg, 0.08)
	}
	animBG := btn.AnimateColor("bg", bg, animColor)
	rad := btn.Spring("r", pickF(selected, 12, 9), springTactile)
	scale := btn.Spring("sc", pickF(btn.Pressed() && !disabled, 0.95, 1.0), springTactile)
	btn.Background(animBG).Radius(max(rad, 4)).TransformOrigin(0.5, 0.5).Scale(scale, scale)
	if bw > 0 {
		btn.Border(bw, border)
	}
	btn.Children(func() {
		ui.Row(c).FillHeight().AlignItems(ui.Center).Gap(5).Children(func() {
			if selected && showCheck {
				ui.Icon(c, IconCheck).Size(14, 14).TextColor(fg)
			}
			t := ui.Text(c, label).FontSize(12.5).TextColor(fg)
			if selected {
				t.FontWeight(600)
			} else {
				t.FontWeight(500)
			}
		})
	})
	return btn.Clicked()
}

// SliderOpts customizes the MD3 Expressive horizontal slider.
type SliderOpts struct {
	Label      string
	TrackH     float32 // default 5
	HitH       float32 // optional minimum touch-target height (default 22)
	CenterZero bool    // highlight span from 0 instead of left edge
	Hue        bool    // render continuous OKLCH hue strip
	Wavy       bool    // animate active track as a gentle sine wave when Waving
	Waving     bool
	Disabled   bool
	TouchSafe  bool  // yield vertical touch pans to parent Scroll (auto-on on Android/iOS)
	Pressed    *bool // optional output flag: true while pointer holds the slider
}

type touchSliderState struct {
	wasPressed bool
	scrubbing  bool
	startX     float32
	startY     float32
	lastX      float32
}

// Slider renders an MD3 Expressive slider with a crisp vertical pill handle,
// flanking track gap, rounded active/inactive capsules, and trailing stop dot.
// On touch platforms (or when opts.TouchSafe is set), it uses pointer tracking
// without ui.SliderBase's unconditional draggable flag so vertical drags inside
// a ui.Scroll yield cleanly to page scrolling without jumping the slider value.
func Slider(c *ui.Context, sc Scheme, key any, value *float64, lo, hi float64, opts SliderOpts) bool {
	trackH := opts.TrackH
	if trackH <= 0 {
		trackH = 5
	}
	handleH := max(trackH+14, 18)
	if opts.Hue {
		handleH = max(trackH+12, 24)
	}
	const padX float32 = 6

	minH := max(handleH+4, 22)
	if opts.HitH > minH {
		minH = opts.HitH
	}
	touchSafe := opts.TouchSafe || runtime.GOOS == "android" || runtime.GOOS == "ios"

	var (
		sl      ui.Element
		pressed bool
		changed bool
	)
	if touchSafe {
		sl = ui.Box(c.Key(key)).
			Height(minH).PaddingX(padX).Grow(1).MinWidth(48).
			Cursor(pickCursor(!opts.Disabled, ui.CursorPointer, ui.CursorDefault)).
			Disabled(opts.Disabled).Focusable().FocusRing(false).
			Role(ui.RoleSlider).Range(lo, hi, *value)
		if opts.Label != "" {
			sl.Label(opts.Label)
		}
		clicked := sl.Clicked()
		rawPressed := sl.Pressed()
		px, py, _ := sl.PointerPosition()
		st := ui.Local(sl, "touch-sl", func() touchSliderState { return touchSliderState{} })
		bounds := sl.Bounds()
		setFromX := func(x float32) bool {
			x0, x1 := padX, bounds.W-padX
			if x1 <= x0+1 || hi <= lo {
				return false
			}
			f := min(max((x-x0)/(x1-x0), 0), 1)
			next := lo + float64(f)*(hi-lo)
			if next != *value {
				*value = next
				return true
			}
			return false
		}
		if opts.Disabled {
			st.wasPressed = false
			st.scrubbing = false
		} else if rawPressed {
			if !st.wasPressed {
				st.wasPressed = true
				st.scrubbing = false
				st.startX, st.startY = px, py
				st.lastX = px
			} else {
				st.lastX = px
				if !st.scrubbing {
					dx := px - st.startX
					if dx < 0 {
						dx = -dx
					}
					dy := py - st.startY
					if dy < 0 {
						dy = -dy
					}
					if dx >= 6 && dx >= dy {
						st.scrubbing = true
					}
				}
				if st.scrubbing {
					changed = setFromX(px)
				}
			}
		} else if st.wasPressed {
			// Commit only on genuine tap (not when vertical scroll canceled press).
			if !st.scrubbing && clicked {
				changed = setFromX(st.lastX)
			}
			st.wasPressed = false
			st.scrubbing = false
		} else if clicked {
			changed = setFromX(px)
		}
		pressed = st.scrubbing
	} else {
		sl = ui.SliderBase(c.Key(key), value, lo, hi).
			Height(minH).PaddingX(padX).Grow(1).MinWidth(48).
			Cursor(pickCursor(!opts.Disabled, ui.CursorPointer, ui.CursorDefault)).
			Disabled(opts.Disabled).FocusRing(false)
		if opts.Label != "" {
			sl.Label(opts.Label)
		}
		pressed = sl.Pressed()
		changed = sl.Changed()
	}

	frac := float32(0)
	if hi > lo {
		frac = float32((*value - lo) / (hi - lo))
	}
	frac = min(max(frac, 0), 1)
	if opts.Pressed != nil {
		*opts.Pressed = pressed
	}
	hovered := sl.Hovered()
	focused := sl.FocusVisible()
	hw := sl.Spring("hw", pickF(pressed, 2.5, 4.0), springTactile)
	hh := sl.Spring("hh", pickF(pressed, handleH+3, handleH), springTactile)
	waveAmp := float32(0)
	if opts.Wavy {
		waveAmp = sl.Animate("wa", pickF(opts.Waving, 2.3, 0), animMedium)
	}
	reduceMotion := c.Preferences().ReduceMotion

	activeCol := sc.Primary
	inactiveCol := sc.SecondaryContainer
	handleCol := sc.Primary
	if opts.Disabled {
		activeCol = sc.OnSurface.Alpha(0.32)
		inactiveCol = sc.OnSurface.Alpha(0.12)
		handleCol = sc.OnSurface.Alpha(0.38)
	} else if hovered && !pressed {
		handleCol = StateLayer(handleCol, sc.OnPrimary, 0.12)
	}

	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		x0 := r.X + padX
		x1 := r.X + r.W - padX
		if x1 <= x0+4 {
			return
		}
		cy := r.Y + r.H/2
		hx := x0 + (x1-x0)*frac
		gap := pickF(pressed, 4.5, 6.0)
		rad := trackH / 2

		if opts.Hue {
			bar := ui.Rect{X: x0, Y: cy - trackH/2, W: x1 - x0, H: trackH}
			p.Clip(bar, rad, func() {
				segW := bar.W / 24.0
				for i := 0; i < 24; i++ {
					p.FillGradient(
						ui.Rect{X: bar.X + segW*float32(i), Y: bar.Y, W: segW + 1, H: bar.H},
						ui.LinearGradient{From: hueRamp[i], To: hueRamp[i+1], Angle: 90, Oklab: true},
						0,
					)
				}
			})
			p.Fill(ui.Rect{X: hx - 3.5, Y: cy - handleH/2, W: 7, H: handleH}, sc.Surface, 3.5)
			p.Fill(ui.Rect{X: hx - 1.75, Y: cy - handleH/2 + 2, W: 3.5, H: handleH - 4}, sc.OnSurface, 1.75)
			return
		}

		// Centered-zero slider (ideal for pitch -300..+300 cents).
		if opts.CenterZero && lo < 0 && hi > 0 {
			zx := x0 + (x1-x0)*float32(-lo/(hi-lo))
			// Left inactive segment
			if leftEnd := hx - gap - hw/2; leftEnd > x0+1 {
				p.Fill(ui.Rect{X: x0, Y: cy - trackH/2, W: leftEnd - x0, H: trackH}, inactiveCol, rad)
			}
			// Right inactive segment
			if rightStart := hx + gap + hw/2; x1 > rightStart+1 {
				p.Fill(ui.Rect{X: rightStart, Y: cy - trackH/2, W: x1 - rightStart, H: trackH}, inactiveCol, rad)
			}
			// Active span between center tick and handle gap
			if hx > zx+gap+hw/2 {
				p.Fill(ui.Rect{X: zx, Y: cy - trackH/2, W: (hx - gap - hw/2) - zx, H: trackH}, activeCol, rad)
			} else if hx < zx-gap-hw/2 {
				st := hx + gap + hw/2
				p.Fill(ui.Rect{X: st, Y: cy - trackH/2, W: zx - st, H: trackH}, activeCol, rad)
			}
			// Subtle center tick dot
			if math.Abs(float64(hx-zx)) > float64(gap+hw) {
				p.Fill(ui.Rect{X: zx - 2, Y: cy - 2, W: 4, H: 4}, activeCol, 2)
			}
		} else {
			// Active track (left of handle)
			if opts.Wavy && opts.Waving && !reduceMotion {
				p.AnimationFrameRate(30)
			}
			if end := hx - gap - hw/2; end > x0+1 {
				if waveAmp < 0.08 {
					p.Fill(ui.Rect{X: x0, Y: cy - trackH/2, W: end - x0, H: trackH}, activeCol, rad)
				} else {
					var phase float32
					if opts.Waving && !reduceMotion {
						ms := p.Now().UnixMilli() % 1800
						phase = -float32(ms) / 1800.0 * 28.0
					}
					var pts [][2]float32
					for x := x0; ; x += 2.0 {
						if x > end {
							x = end
						}
						fadeIn := min((x-x0)/10.0, 1)
						fadeOut := min((end-x)/8.0, 1)
						y := cy + waveAmp*fadeIn*fadeOut*float32(math.Sin(2*math.Pi*float64(x-x0-phase)/28.0))
						pts = append(pts, [2]float32{x, y})
						if x >= end {
							break
						}
					}
					p.StrokePolyline(pts, max(trackH-1, 3), activeCol)
				}
			}
			// Inactive track (right of handle) + MD3 trailing stop dot
			if start := hx + gap + hw/2; x1 > start+1 {
				p.Fill(ui.Rect{X: start, Y: cy - trackH/2, W: x1 - start, H: trackH}, inactiveCol, rad)
				if x1-start > 14 {
					p.Fill(ui.Rect{X: x1 - 5.5, Y: cy - 2, W: 4, H: 4}, activeCol, 2)
				}
			}
		}

		// Vertical pill handle bar
		p.Fill(ui.Rect{X: hx - hw/2, Y: cy - hh/2, W: hw, H: hh}, handleCol, hw/2)
		if focused {
			p.Stroke(ui.Rect{X: hx - hw/2 - 3, Y: cy - hh/2 - 3, W: hw + 6, H: hh + 6}, sc.Secondary, 5, 2)
		}
	})
	return changed
}

// Switch renders an MD3 Expressive pill toggle with a checkmark inside the active thumb.
func Switch(c *ui.Context, sc Scheme, key any, on *bool, label string) bool {
	sw := ui.SwitchBase(c.Key(key), on).
		Size(52, 32).Cursor(ui.CursorPointer).Label(label).FocusRing(false)

	t := sw.Spring("on", pickF(*on, 1, 0), ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0.24})
	tc := min(max(t, 0), 1)
	hovered := sw.Hovered()
	pressed := sw.Pressed()
	pressBoost := sw.Animate("pb", pickF(pressed, 3, 0), animFast)

	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		trackCol := sc.SurfaceContainerHighest.Mix(sc.Primary, tc)
		if hovered || pressed {
			trackCol = StateLayer(trackCol, pickC(*on, sc.OnPrimary, sc.OnSurface), pickF(pressed, 0.12, 0.06))
		}
		p.Fill(r, trackCol, r.H/2)
		if tc < 0.99 {
			p.Stroke(r, sc.Outline.Alpha(1-tc), r.H/2, 1.75)
		}

		thumbD := 16 + 8*tc + pressBoost
		cx := r.X + 16 + (r.W-32)*t
		cy := r.Y + r.H/2
		thumbCol := sc.Outline.Mix(sc.OnPrimary, tc)
		p.Fill(ui.Rect{X: cx - thumbD/2, Y: cy - thumbD/2, W: thumbD, H: thumbD}, thumbCol, thumbD/2)

		if tc > 0.45 {
			ir := ui.Rect{X: cx - 7, Y: cy - 7, W: 14, H: 14}
			p.Icon(IconCheck, ir, sc.Primary.Alpha((tc-0.45)/0.55))
		}
	})
	return sw.Changed()
}

// WaveformScrubber renders an interactive peak-bar waveform seek control styled
// with MD3 Expressive color roles and a vertical pill playhead bar.
func WaveformScrubber(c *ui.Context, sc Scheme, key any, progress *float64, peaks []float32, playing bool, disabled bool, pressedOut ...*bool) bool {
	sl := ui.SliderBase(c.Key(key), progress, 0, 1).
		Height(24).PaddingX(4).Grow(1).MinWidth(60).
		Cursor(pickCursor(!disabled, ui.CursorPointer, ui.CursorDefault)).
		Label("Playback waveform").Disabled(disabled).FocusRing(false)

	frac := float32(min(max(*progress, 0), 1))
	pressed := sl.Pressed()
	if len(pressedOut) > 0 && pressedOut[0] != nil {
		*pressedOut[0] = pressed
	}
	hw := sl.Animate("hw", pickF(pressed, 2.5, 3.5), animFast)

	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		x0 := r.X + 4
		w := r.W - 8
		if w <= 10 {
			return
		}
		cy := r.Y + r.H/2
		px := x0 + w*frac

		if len(peaks) == 0 {
			p.Fill(ui.Rect{X: x0, Y: cy - 2, W: w, H: 4}, sc.SurfaceContainerHighest, 2)
			return
		}
		n := len(peaks)
		step := w / float32(n)
		barW := max(step*0.58, 2.0)
		maxH := r.H - 6
		for i, pk := range peaks {
			bx := x0 + (float32(i)+0.5)*step
			if math.Abs(float64(bx-px)) < 4.5 && !disabled {
				continue // crisp MD3 gap around playhead
			}
			bh := max(4.0, pk*maxH)
			col := sc.SecondaryContainer
			if bx < px {
				col = sc.Primary
			}
			if disabled {
				col = sc.OnSurface.Alpha(0.14)
			}
			p.Fill(ui.Rect{X: bx - barW/2, Y: cy - bh/2, W: barW, H: bh}, col, barW/2)
		}
		if !disabled {
			phH := r.H - 2
			p.Fill(ui.Rect{X: px - hw/2, Y: cy - phH/2, W: hw, H: phH}, sc.Primary, hw/2)
			if playing {
				p.AnimationFrameRate(30)
			}
		}
	})
	return sl.Changed()
}

// SwatchButton draws an MD3 Expressive color swatch that morphs from a circle
// to a crisp white-ringed rounded square with a checkmark when selected.
func SwatchButton(c *ui.Context, sc Scheme, key any, hex string, selected bool) bool {
	col := ui.Hex(hex)
	btn := ui.ButtonBase(c.Key(key)).
		Size(42, 42).Cursor(ui.CursorPointer).Label("Seed colour " + hex).FocusRing(false)
	rad := btn.Animate("r", pickF(selected, 12, 21), animMedium)
	hovered := btn.Hovered()
	btn.Draw(func(p *ui.Painter, r ui.Rect) {
		if selected {
			p.Fill(r, col, rad)
			p.Stroke(ui.Rect{X: r.X - 2, Y: r.Y - 2, W: r.W + 4, H: r.H + 4}, sc.Surface, rad+2, 2.5)
			p.Stroke(ui.Rect{X: r.X - 3, Y: r.Y - 3, W: r.W + 6, H: r.H + 6}, sc.OutlineVariant, rad+3, 1)
			ir := ui.Rect{X: r.X + (r.W-20)/2, Y: r.Y + (r.H-20)/2, W: 20, H: 20}
			p.Icon(IconCheck, ir, ui.RGB(255, 255, 255))
			return
		}
		ins := pickF(hovered, 0, 1.5)
		p.Fill(ui.Rect{X: r.X + ins, Y: r.Y + ins, W: r.W - ins*2, H: r.H - ins*2}, col, rad)
	})
	return btn.Clicked()
}

// PaletteCard renders one selectable MD3 palette style card with 3 tonal dots.
func PaletteCard(c *ui.Context, sc Scheme, seed ui.Color, meta PaletteMeta, selected bool) bool {
	return PaletteCardWidth(c, sc, seed, meta, selected, 148)
}

// PaletteCardWidth renders one selectable MD3 palette style card with an explicit width.
func PaletteCardWidth(c *ui.Context, sc Scheme, seed ui.Color, meta PaletteMeta, selected bool, width float32) bool {
	dots := PreviewDots(seed, meta.Style)
	previewSc := BuildScheme(seed, meta.Style, sc.Dark)
	cardBg := previewSc.PrimaryContainer.Mix(sc.SurfaceContainerLow, pickF(sc.Dark, 0.52, 0.40))

	btn := ui.ButtonBase(c.Key(meta.Style)).
		Width(width).MinHeight(102).Padding(13).Radius(18).
		Background(cardBg).Cursor(ui.CursorPointer).
		Label(meta.Title).FocusRing(false)
	if selected {
		btn.Border(2, sc.Primary)
	} else if btn.Hovered() {
		btn.Border(1, sc.Outline)
	}
	btn.Children(func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			ui.Row(c).FillWidth().AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Gap(6).Children(func() {
					for i, dc := range dots {
						ui.Box(c.Key(i)).Size(18, 18).Radius(9).Background(dc)
					}
				})
				if selected {
					ui.Icon(c, IconCheck).Size(16, 16).TextColor(sc.OnSurface)
				}
			})
			ui.Column(c).Gap(2).Children(func() {
				ui.Text(c, meta.Title).FontSize(13).FontWeight(600).TextColor(sc.OnSurface)
				ui.Text(c, meta.Subtitle).FontSize(11).TextColor(sc.OnSurfaceVariant).LineHeight(1.3)
			})
		})
	})
	return btn.Clicked()
}

// IndeterminateBar draws a slim MD3 Expressive indeterminate linear progress
// bar. It schedules GPU repaint ticks at 30 fps only while rendered and active
// (respecting ReduceMotion).
func IndeterminateBar(c *ui.Context, sc Scheme, key any) {
	reduceMotion := c.Preferences().ReduceMotion
	ui.Box(c.Key(key)).FillWidth().Height(4).
		Transition(ui.ElementTransition{
			Duration:     180 * time.Millisecond,
			ExitDuration: 140 * time.Millisecond,
			Enter:        &ui.Motion{Opacity: 0, Collapse: true},
			Exit:         &ui.Motion{Opacity: 0, Collapse: true},
		}).
		Draw(func(p *ui.Painter, r ui.Rect) {
			if r.W <= 4 {
				return
			}
			rad := r.H / 2
			p.Fill(r, sc.SecondaryContainer, rad)
			if reduceMotion {
				p.Fill(ui.Rect{X: r.X, Y: r.Y, W: r.W * 0.45, H: r.H}, sc.Primary, rad)
				return
			}
			p.AnimationFrameRate(30)
			phase := float32(p.Now().UnixMilli()%1400) / 1400.0
			p.Clip(r, rad, func() {
				// Primary wide capsule sweeping across with ease-in-out timing.
				u1 := min(phase/0.75, 1)
				e1 := u1 * u1 * (3 - 2*u1)
				w1 := r.W * (0.22 + 0.30*float32(math.Sin(math.Pi*float64(u1))))
				x1 := r.X - w1 + (r.W+w1)*e1
				p.Fill(ui.Rect{X: x1, Y: r.Y, W: w1, H: r.H}, sc.Primary, rad)

				// Trailing shorter capsule starting midway through the cycle.
				if phase > 0.42 {
					u2 := min((phase-0.42)/0.58, 1)
					e2 := 1 - (1-u2)*(1-u2)
					w2 := r.W * (0.14 + 0.16*float32(math.Sin(math.Pi*float64(u2))))
					x2 := r.X - w2 + (r.W+w2)*e2
					p.Fill(ui.Rect{X: x2, Y: r.Y, W: w2, H: r.H}, sc.Tertiary, rad)
				}
			})
		})
}

func pickF(cond bool, a, b float32) float32 {
	if cond {
		return a
	}
	return b
}

func pickC(cond bool, a, b ui.Color) ui.Color {
	if cond {
		return a
	}
	return b
}

func pickCursor(cond bool, a, b ui.Cursor) ui.Cursor {
	if cond {
		return a
	}
	return b
}
