package md3

import (
	"math"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestTouchSafeSliderYieldsToVerticalScroll(t *testing.T) {
	sc := BuildScheme(ColorFromHue(340), PaletteStyle(""), true)
	val := 50.0
	changes := 0

	view := func(c *ui.Context) {
		ui.Scroll(c).Fill().Children(func() {
			ui.Column(c).FillWidth().Padding(16).Gap(16).Children(func() {
				ui.Text(c, "TopAnchor").Height(40)
				ui.Row(c).FillWidth().Children(func() {
					if Slider(c, sc, "sl-test", &val, 0, 100, SliderOpts{
						Label:     "SpeedSlider",
						HitH:      36,
						TouchSafe: true,
					}) {
						changes++
					}
				})
				ui.Text(c, "MidAnchor").Height(40)
				ui.Box(c).Height(900).FillWidth()
			})
		})
	}

	tt := ui.NewTester(view, 360, 400)
	midBefore, ok := tt.Find("MidAnchor")
	if !ok {
		t.Fatal("MidAnchor not found")
	}
	slRect, ok := tt.Find("SpeedSlider")
	if !ok {
		t.Fatal("SpeedSlider not found")
	}

	// 1. Vertical finger swipe starting directly on the slider must scroll the
	//    enclosing Scroll container without changing the slider value.
	cx := slRect.X + slRect.W*0.75
	cy := slRect.Y + slRect.H/2
	tt.FingerDown(cx, cy)
	tt.FingerMove(cx, cy-16)
	tt.FingerMove(cx, cy-90)
	tt.FingerUp(cx, cy-90)

	midAfter, ok := tt.Find("MidAnchor")
	if !ok || midAfter.Y >= midBefore.Y-50 {
		t.Fatalf("expected vertical scroll over TouchSafe slider: ok=%v MidAnchor Y %v -> %v", ok, midBefore.Y, midAfter.Y)
	}
	if val != 50.0 || changes != 0 {
		t.Fatalf("vertical scroll mutated slider: val=%v changes=%d (want 50, 0)", val, changes)
	}

	// Scroll back up to top so the slider is visible again.
	tt.FingerDown(20, 120)
	tt.FingerMove(20, 260)
	tt.FingerUp(20, 260)

	slRect, _ = tt.Find("SpeedSlider")
	cy = slRect.Y + slRect.H/2
	midPreScrub, _ := tt.Find("MidAnchor")

	// 2. Horizontal finger drag must scrub the slider without scrolling vertically.
	xStart := slRect.X + slRect.W*0.50
	xEnd := slRect.X + slRect.W*0.80
	tt.FingerDown(xStart, cy)
	tt.FingerMove(xStart+14, cy)
	tt.FingerMove(xEnd, cy)
	tt.FingerUp(xEnd, cy)

	if val < 72 || val > 88 {
		t.Fatalf("horizontal drag did not scrub slider cleanly: val=%v (want ~80)", val)
	}
	midPostScrub, _ := tt.Find("MidAnchor")
	if math.Abs(float64(midPostScrub.Y-midPreScrub.Y)) > 2 {
		t.Fatalf("horizontal drag unexpectedly scrolled page: %v -> %v", midPreScrub.Y, midPostScrub.Y)
	}

	// 3. Direct finger tap (no drag) jumps to the tapped value on release.
	xTap := slRect.X + slRect.W*0.25
	tt.FingerDown(xTap, cy)
	tt.FingerUp(xTap, cy)
	if val < 18 || val > 32 {
		t.Fatalf("tap did not move slider: val=%v (want ~25)", val)
	}
}

func TestIndeterminateBarAndSwitchSpringRender(t *testing.T) {
	sc := BuildScheme(ColorFromHue(340), PaletteStyle(""), true)
	on := false
	busy := true
	tt := ui.NewTester(func(c *ui.Context) {
		ui.Column(c).FillWidth().Padding(12).Gap(10).Children(func() {
			Switch(c, sc, "sw", &on, "Toggle")
			if busy {
				IndeterminateBar(c, sc, "bar")
			}
		})
	}, 260, 120)
	tt.Click("Toggle")
	if !on {
		t.Fatal("expected Switch click to toggle state on")
	}
	tt.Frame()
	busy = false
	tt.Frame()
}
