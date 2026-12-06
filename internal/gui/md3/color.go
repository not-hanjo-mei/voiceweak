// Package md3 provides a lightweight, original Material Design 3 Expressive
// color engine (OKLCH tonal palettes) and native widget primitives for mygo/ui.
package md3

import (
	"fmt"
	"image"
	"math"

	"github.com/egoist/mygo/ui"
)

// ThemeMode selects light, dark, or OS-following brightness.
type ThemeMode string

const (
	ModeSystem ThemeMode = "system"
	ModeLight  ThemeMode = "light"
	ModeDark   ThemeMode = "dark"
)

// PaletteStyle controls how boldly chroma and secondary/tertiary hues expand
// from a single seed color (following Material Design 3 scheme variants).
type PaletteStyle string

const (
	StyleTonalSpot  PaletteStyle = "tonal"
	StyleVibrant    PaletteStyle = "vibrant"
	StyleExpressive PaletteStyle = "expressive"
	StyleNeutral    PaletteStyle = "neutral"
	StyleMonochrome PaletteStyle = "monochrome"
)

// PaletteMeta describes a selectable palette style card in Appearance settings.
type PaletteMeta struct {
	Style    PaletteStyle
	Title    string
	Subtitle string
}

// AllPaletteStyles lists every palette style in presentation order.
var AllPaletteStyles = []PaletteMeta{
	{StyleTonalSpot, "Tonal spot", "Calm and balanced"},
	{StyleVibrant, "Vibrant", "Bold and tinted"},
	{StyleExpressive, "Expressive", "Accents drift playfully"},
	{StyleNeutral, "Neutral", "A trace of colour"},
	{StyleMonochrome, "Monochrome", "No colour at all"},
}

// PresetSwatches provides 12 expressive seed colors around the hue wheel.
var PresetSwatches = []string{
	"#6750A4", // Indigo
	"#4859D1", // Periwinkle
	"#1E68E6", // Cobalt
	"#0078C8", // Cerulean
	"#008577", // Teal
	"#2B8A3E", // Emerald
	"#6C9100", // Lime / Olive
	"#D18B00", // Amber
	"#DE5B00", // Tangerine
	"#D9382E", // Coral Red
	"#D81B60", // Berry Rose
	"#9C36B5", // Orchid Violet
}

// Scheme holds the semantic Material Design 3 color roles.
type Scheme struct {
	Dark bool

	Primary            ui.Color
	OnPrimary          ui.Color
	PrimaryContainer   ui.Color
	OnPrimaryContainer ui.Color

	Secondary            ui.Color
	OnSecondary          ui.Color
	SecondaryContainer   ui.Color
	OnSecondaryContainer ui.Color

	Tertiary            ui.Color
	OnTertiary          ui.Color
	TertiaryContainer   ui.Color
	OnTertiaryContainer ui.Color

	Error            ui.Color
	OnError          ui.Color
	ErrorContainer   ui.Color
	OnErrorContainer ui.Color

	Surface                 ui.Color
	SurfaceDim              ui.Color
	SurfaceBright           ui.Color
	SurfaceContainerLowest  ui.Color
	SurfaceContainerLow     ui.Color
	SurfaceContainer        ui.Color
	SurfaceContainerHigh    ui.Color
	SurfaceContainerHighest ui.Color

	OnSurface        ui.Color
	OnSurfaceVariant ui.Color
	Outline          ui.Color
	OutlineVariant   ui.Color

	InverseSurface   ui.Color
	InverseOnSurface ui.Color
	InversePrimary   ui.Color
	Shadow           ui.Color
	Scrim            ui.Color
}

// Tonal ramps are generated in OKLCH so lightness contrast stays perceptually
// uniform across hues without external color-science dependencies.
type oklch struct {
	L, C, H float64 // L in [0,1], C >= 0, H in degrees [0,360)
}

func srgbToLinear(u float64) float64 {
	if u <= 0.04045 {
		return u / 12.92
	}
	return math.Pow((u+0.055)/1.055, 2.4)
}

func linearToSRGB(u float64) float64 {
	if u <= 0 {
		return 0
	}
	if u >= 1 {
		return 1
	}
	if u <= 0.0031308 {
		return 12.92 * u
	}
	return 1.055*math.Pow(u, 1/2.4) - 0.055
}

func colorToOKLCH(c ui.Color) oklch {
	r := srgbToLinear(float64(c.R) / 255.0)
	g := srgbToLinear(float64(c.G) / 255.0)
	b := srgbToLinear(float64(c.B) / 255.0)

	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)

	L := 0.2104542553*l + 0.7936177850*m - 0.0040720468*s
	a := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	bv := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s

	C := math.Hypot(a, bv)
	H := math.Mod(math.Atan2(bv, a)*180.0/math.Pi+360.0, 360.0)
	return oklch{L: L, C: C, H: H}
}

func oklchInGamut(L, C, H float64) (r, g, b float64, ok bool) {
	hr := H * math.Pi / 180.0
	a := C * math.Cos(hr)
	bv := C * math.Sin(hr)

	l := L + 0.3963377774*a + 0.2158037573*bv
	m := L - 0.1055613458*a - 0.0638541728*bv
	s := L - 0.0894841775*a - 1.2914855480*bv

	l3 := l * l * l
	m3 := m * m * m
	s3 := s * s * s

	r = +4.0767416621*l3 - 3.3077115913*m3 + 0.2309699292*s3
	g = -1.2684380046*l3 + 2.6097574011*m3 - 0.3413193965*s3
	b = -0.0041960863*l3 - 0.7034186147*m3 + 1.7076147010*s3
	const eps = 1e-4
	ok = r >= -eps && r <= 1+eps && g >= -eps && g <= 1+eps && b >= -eps && b <= 1+eps
	return r, g, b, ok
}

// toneColor converts (hue deg, desired chroma, MD3 tone 0..100) into an
// sRGB color using binary-search chroma clamping so hue & lightness hold true.
func toneColor(hue, chroma, tone float64) ui.Color {
	if tone <= 0 {
		return ui.RGB(0, 0, 0)
	}
	if tone >= 100 {
		return ui.RGB(255, 255, 255)
	}
	// Smooth perceptual mapping from MD3 tone (0..100) to OKLab lightness.
	t := tone / 100.0
	L := math.Pow(t, 0.86)
	hue = math.Mod(hue+3600.0, 360.0)
	// Taper chroma smoothly near pure black/white.
	edge := math.Min(1.0, math.Min(L/0.22, (1.0-L)/0.14))
	cTarget := chroma * math.Max(0, edge)
	r, g, b, ok := oklchInGamut(L, cTarget, hue)
	if !ok {
		lo, hi := 0.0, cTarget
		for i := 0; i < 12; i++ {
			mid := 0.5 * (lo + hi)
			if _, _, _, in := oklchInGamut(L, mid, hue); in {
				lo = mid
			} else {
				hi = mid
			}
		}
		r, g, b, _ = oklchInGamut(L, lo, hue)
	}
	toByte := func(v float64) uint8 {
		q := math.Round(linearToSRGB(v) * 255.0)
		if q < 0 {
			return 0
		}
		if q > 255 {
			return 255
		}
		return uint8(q)
	}
	return ui.RGB(toByte(r), toByte(g), toByte(b))
}

// ColorFromHue returns a vivid mid-tone seed color for a hue in [0, 360).
func ColorFromHue(hue float64) ui.Color {
	return toneColor(hue, 0.18, 52)
}

// HueOf returns the OKLCH hue in [0, 360) of c.
func HueOf(c ui.Color) float64 {
	return colorToOKLCH(c).H
}

// ToHex formats c as #RRGGBB.
func ToHex(c ui.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// PreviewDots returns the 3 accent dots shown inside palette-style cards.
func PreviewDots(seed ui.Color, style PaletteStyle) [3]ui.Color {
	sc := BuildScheme(seed, style, false)
	return [3]ui.Color{sc.Primary, sc.Secondary, sc.Tertiary}
}

// BuildScheme computes a full Material Design 3 Scheme from seed, style, and dark flag.
func BuildScheme(seed ui.Color, style PaletteStyle, dark bool) Scheme {
	if seed.A == 0 {
		seed = ui.Hex("#D81B60")
	}
	base := colorToOKLCH(seed)
	h := base.H

	var pH, sH, tH, nH, nvH float64
	var pC, sC, tC, nC, nvC float64

	switch style {
	case StyleVibrant:
		pH, pC = h, 0.19
		sH, sC = h+18, 0.085
		tH, tC = h+52, 0.105
		nH, nC = h, 0.022
		nvH, nvC = h, 0.036
	case StyleExpressive:
		pH, pC = h, 0.155
		sH, sC = h+38, 0.068
		tH, tC = h+125, 0.10
		nH, nC = h+10, 0.017
		nvH, nvC = h+10, 0.028
	case StyleNeutral:
		pH, pC = h, 0.042
		sH, sC = h, 0.026
		tH, tC = h+25, 0.038
		nH, nC = h, 0.007
		nvH, nvC = h, 0.012
	case StyleMonochrome:
		pH, pC = h, 0
		sH, sC = h, 0
		tH, tC = h, 0
		nH, nC = h, 0
		nvH, nvC = h, 0
	default: // StyleTonalSpot
		pH, pC = h, 0.135
		sH, sC = h, 0.048
		tH, tC = h+60, 0.078
		nH, nC = h, 0.013
		nvH, nvC = h, 0.022
	}

	const errH, errC = 25.0, 0.17

	if !dark {
		return Scheme{
			Dark: false,

			Primary:            toneColor(pH, pC, 42),
			OnPrimary:          toneColor(pH, pC*0.2, 100),
			PrimaryContainer:   toneColor(pH, pC*0.55, 90),
			OnPrimaryContainer: toneColor(pH, pC*0.8, 16),

			Secondary:            toneColor(sH, sC, 40),
			OnSecondary:          toneColor(sH, sC*0.2, 100),
			SecondaryContainer:   toneColor(sH, sC*0.95, 90),
			OnSecondaryContainer: toneColor(sH, sC*0.9, 17),

			Tertiary:            toneColor(tH, tC, 42),
			OnTertiary:          toneColor(tH, tC*0.2, 100),
			TertiaryContainer:   toneColor(tH, tC*0.55, 90),
			OnTertiaryContainer: toneColor(tH, tC*0.8, 16),

			Error:            toneColor(errH, errC, 42),
			OnError:          ui.RGB(255, 255, 255),
			ErrorContainer:   toneColor(errH, errC*0.5, 91),
			OnErrorContainer: toneColor(errH, errC*0.8, 18),

			Surface:                 toneColor(nH, nC*0.85, 98.5),
			SurfaceDim:              toneColor(nH, nC*1.15, 89),
			SurfaceBright:           toneColor(nH, nC*0.5, 99.5),
			SurfaceContainerLowest:  toneColor(nH, nC*0.3, 100),
			SurfaceContainerLow:     toneColor(nH, nC*1.0, 95.8),
			SurfaceContainer:        toneColor(nH, nC*1.1, 93.6),
			SurfaceContainerHigh:    toneColor(nH, nC*1.2, 91.2),
			SurfaceContainerHighest: toneColor(nH, nC*1.25, 88.5),

			OnSurface:        toneColor(nH, nC*0.7, 13),
			OnSurfaceVariant: toneColor(nvH, nvC*0.9, 34),
			Outline:          toneColor(nvH, nvC*0.9, 50),
			OutlineVariant:   toneColor(nvH, nvC*0.75, 81),

			InverseSurface:   toneColor(nH, nC*0.8, 20),
			InverseOnSurface: toneColor(nH, nC*0.5, 95),
			InversePrimary:   toneColor(pH, pC*0.85, 80),
			Shadow:           ui.RGBA(20, 12, 16, 0.14),
			Scrim:            ui.RGBA(0, 0, 0, 0.35),
		}
	}

	return Scheme{
		Dark: true,

		Primary:            toneColor(pH, pC*0.82, 79),
		OnPrimary:          toneColor(pH, pC*0.75, 19),
		PrimaryContainer:   toneColor(pH, pC*0.82, 31),
		OnPrimaryContainer: toneColor(pH, pC*0.5, 92),

		Secondary:            toneColor(sH, sC*0.95, 78),
		OnSecondary:          toneColor(sH, sC*0.85, 19),
		SecondaryContainer:   toneColor(sH, sC*0.95, 30),
		OnSecondaryContainer: toneColor(sH, sC*0.55, 91),

		Tertiary:            toneColor(tH, tC*0.82, 79),
		OnTertiary:          toneColor(tH, tC*0.75, 19),
		TertiaryContainer:   toneColor(tH, tC*0.75, 30),
		OnTertiaryContainer: toneColor(tH, tC*0.5, 92),

		Error:            toneColor(errH, errC*0.75, 78),
		OnError:          toneColor(errH, errC*0.75, 20),
		ErrorContainer:   toneColor(errH, errC*0.8, 30),
		OnErrorContainer: toneColor(errH, errC*0.45, 92),

		Surface:                 toneColor(nH, nC*1.15, 10.5),
		SurfaceDim:              toneColor(nH, nC*1.1, 8.0),
		SurfaceBright:           toneColor(nH, nC*1.2, 23.0),
		SurfaceContainerLowest:  toneColor(nH, nC*1.0, 7.0),
		SurfaceContainerLow:     toneColor(nH, nC*1.2, 13.0),
		SurfaceContainer:        toneColor(nH, nC*1.25, 16.0),
		SurfaceContainerHigh:    toneColor(nH, nC*1.3, 19.5),
		SurfaceContainerHighest: toneColor(nH, nC*1.35, 23.5),

		OnSurface:        toneColor(nH, nC*0.45, 91),
		OnSurfaceVariant: toneColor(nvH, nvC*0.75, 75),
		Outline:          toneColor(nvH, nvC*0.65, 55),
		OutlineVariant:   toneColor(nvH, nvC*0.85, 29),

		InverseSurface:   toneColor(nH, nC*0.45, 90),
		InverseOnSurface: toneColor(nH, nC*0.6, 18),
		InversePrimary:   toneColor(pH, pC, 42),
		Shadow:           ui.RGBA(0, 0, 0, 0.45),
		Scrim:            ui.RGBA(0, 0, 0, 0.55),
	}
}

// StateLayer blends an MD3 interaction overlay (hover/focus/press) onto base.
func StateLayer(base, overlay ui.Color, alpha float32) ui.Color {
	return base.Mix(overlay, alpha)
}

// ApplyTheme installs sc onto c's active mygo/ui Theme so built-in inputs,
// scrollbars, focus rings, and selections harmonize with the MD3 palette.
func ApplyTheme(c *ui.Context, sc Scheme, font string) {
	u := *c.Theme()
	u.Dark = sc.Dark
	u.Background = sc.Surface
	u.Surface = sc.SurfaceContainerHigh
	u.SurfaceHover = StateLayer(sc.SurfaceContainerHigh, sc.OnSurface, 0.08)
	u.SurfacePressed = StateLayer(sc.SurfaceContainerHigh, sc.OnSurface, 0.12)
	u.Border = sc.OutlineVariant
	u.Text = sc.OnSurface
	u.TextMuted = sc.OnSurfaceVariant
	u.Accent = sc.Primary
	u.AccentHover = StateLayer(sc.Primary, sc.OnPrimary, 0.08)
	u.AccentPressed = StateLayer(sc.Primary, sc.OnPrimary, 0.14)
	u.AccentText = sc.OnPrimary
	u.InactiveAccent = sc.Primary
	u.Danger = sc.Error
	u.Selection = sc.Primary.Alpha(0.28)
	u.Focus = sc.Primary
	u.Inverse = sc.InverseSurface
	u.InverseText = sc.InverseOnSurface
	u.Scrollbar = sc.Outline.Alpha(0.45)
	u.ScrollbarWidth = 5
	u.Radius = 14
	u.FontSize = 14
	if font != "" {
		u.Font = font
	}
	c.SetTheme(&u)
}

// ExtractSeedFromImage picks a vibrant, representative accent color from a
// voicebank avatar portrait using OKLCH hue-bucket scoring.
func ExtractSeedFromImage(img image.Image) (ui.Color, bool) {
	if img == nil {
		return ui.Color{}, false
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return ui.Color{}, false
	}
	stepX := max(w/48, 1)
	stepY := max(h/48, 1)

	const nBuckets = 36
	var score [nBuckets]float64
	var sumC [nBuckets]float64
	var sumSin [nBuckets]float64
	var sumCos [nBuckets]float64
	var weightSum [nBuckets]float64

	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r16, g16, b16, a16 := img.At(x, y).RGBA()
			if a16 < 0x8000 {
				continue
			}
			col := ui.RGB(uint8(r16>>8), uint8(g16>>8), uint8(b16>>8))
			ok := colorToOKLCH(col)
			// Skip near-neutral whites/grays/blacks.
			if ok.C < 0.045 || ok.L < 0.14 || ok.L > 0.94 {
				continue
			}
			// Favor mid-lightness saturated character hair/outfit accents.
			wt := math.Pow(ok.C, 1.55) * (1.0 - math.Abs(ok.L-0.58)*0.65)
			// Slightly down-weight pale peach skin tones so hair/theme colors win.
			if ok.H >= 42 && ok.H <= 76 && ok.L > 0.72 && ok.C < 0.10 {
				wt *= 0.25
			}
			bi := int(math.Floor(ok.H/10.0)) % nBuckets
			if bi < 0 {
				bi += nBuckets
			}
			score[bi] += wt
			rad := ok.H * math.Pi / 180.0
			sumSin[bi] += math.Sin(rad) * wt
			sumCos[bi] += math.Cos(rad) * wt
			sumC[bi] += ok.C * wt
			weightSum[bi] += wt
		}
	}

	best := -1
	bestScore := 0.0
	for i := 0; i < nBuckets; i++ {
		// Smooth across neighbor buckets for stable hue selection.
		s := score[i] + 0.4*(score[(i+nBuckets-1)%nBuckets]+score[(i+1)%nBuckets])
		if s > bestScore {
			bestScore = s
			best = i
		}
	}
	if best < 0 || weightSum[best] == 0 {
		return ui.Color{}, false
	}
	hue := math.Mod(math.Atan2(sumSin[best], sumCos[best])*180.0/math.Pi+360.0, 360.0)
	ch := math.Max(0.14, math.Min(0.20, sumC[best]/weightSum[best]*1.15))
	return toneColor(hue, ch, 50), true
}
