package syllafmt

// nhv.go — pure-Go implementation of the Neural Homomorphic Vocoder
// (_nhvpl3: _vocfv1 + Rd CNN + filter cond CNN + Fant LF glottal source +
// complex-cepstrum overlap-add LTV filters + 8-band polyphase WaveNet noise
// modulator). Verified against reference captures to corr = 0.99999996 on
// the harmonic branch and median voiced TD corr >= 0.997 end-to-end.

import (
	"encoding/binary"
	"fmt"
	"math"
	"math/cmplx"
	"sort"
)

// NHVDefaultGain is the engine's -1.0 dB master output gain (10^(-1/20)).
const NHVDefaultGain = 0.8912509381337456

// NHV holds the parsed weights and configuration of a vocoder.dnni (_nhvpl3).
type NHV struct {
	NBands    int
	GainLF    float32 // exp(logGainLF)
	GainNoise float32 // exp(logGainNoise)
	FeatDim   int     // 72
	SampleRate int    // 48000
	HopSec    float32 // 0.005
	Hop       int     // 240

	FeatNorm *Cmpu0
	RdNet    *Modm0
	CondNet  *Modm0
	HarmLTV  *Modm0
	NoiseLTV *Modm0
	PPUS     [][]float32 // [NBands][65]
	PPDS     [][]float32 // [NBands][65]
	WaveNet  *Ncwnv0
	PostHead *Modm0
}

// ParseNHV loads a _nhvpl3 vocoder from raw vocoder.dnni bytes.
func ParseNHV(data []byte) (*NHV, error) {
	root, err := ParseDnniTree(data)
	if err != nil {
		return nil, err
	}
	if root.Tag != "_nhvpl3" || len(root.Children) < 9 || len(root.Payload) < 12 {
		return nil, fmt.Errorf("nhv: bad root %q (%d ch, %d B)", root.Tag, len(root.Children), len(root.Payload))
	}
	nBands := int(binary.LittleEndian.Uint32(root.Payload[0:4]))
	logGainLF := math.Float32frombits(binary.LittleEndian.Uint32(root.Payload[4:8]))
	logGainNoise := math.Float32frombits(binary.LittleEndian.Uint32(root.Payload[8:12]))

	vocf := root.Children[0]
	if vocf.Tag != "_vocfv1" || len(vocf.Payload) < 16 || len(vocf.Children) < 1 {
		return nil, fmt.Errorf("nhv: bad _vocfv1")
	}
	featDim := int(binary.LittleEndian.Uint32(vocf.Payload[0:4]))
	sr := int(binary.LittleEndian.Uint32(vocf.Payload[8:12]))
	hopSec := math.Float32frombits(binary.LittleEndian.Uint32(vocf.Payload[12:16]))
	hop := int(math.Round(float64(sr) * float64(hopSec)))

	featNorm, err := ParseCmpu0(vocf.Children[0])
	if err != nil {
		return nil, fmt.Errorf("nhv feat norm: %w", err)
	}
	rdNet, err := ParseModm0(root.Children[1])
	if err != nil {
		return nil, fmt.Errorf("nhv rd net: %w", err)
	}
	condNet, err := ParseModm0(root.Children[2])
	if err != nil {
		return nil, fmt.Errorf("nhv cond net: %w", err)
	}
	harmLTV, err := ParseModm0(root.Children[3].Children[0])
	if err != nil {
		return nil, fmt.Errorf("nhv harm ltv: %w", err)
	}
	noiseLTV, err := ParseModm0(root.Children[4].Children[0])
	if err != nil {
		return nil, fmt.Errorf("nhv noise ltv: %w", err)
	}
	ppus := make([][]float32, len(root.Children[5].Children))
	for i, c := range root.Children[5].Children {
		if ppus[i], err = ParsePrim1(c); err != nil {
			return nil, fmt.Errorf("nhv ppus[%d]: %w", i, err)
		}
	}
	ppds := make([][]float32, len(root.Children[6].Children))
	for i, c := range root.Children[6].Children {
		if ppds[i], err = ParsePrim1(c); err != nil {
			return nil, fmt.Errorf("nhv ppds[%d]: %w", i, err)
		}
	}
	wn, err := ParseNcwnv0(root.Children[7])
	if err != nil {
		return nil, fmt.Errorf("nhv wavenet: %w", err)
	}
	postHead, err := ParseModm0(root.Children[8])
	if err != nil {
		return nil, fmt.Errorf("nhv post head: %w", err)
	}
	return &NHV{
		NBands:     nBands,
		GainLF:     float32(math.Exp(float64(logGainLF))),
		GainNoise:  float32(math.Exp(float64(logGainNoise))),
		FeatDim:    featDim,
		SampleRate: sr,
		HopSec:     hopSec,
		Hop:        hop,
		FeatNorm:   featNorm,
		RdNet:      rdNet,
		CondNet:    condNet,
		HarmLTV:    harmLTV,
		NoiseLTV:   noiseLTV,
		PPUS:       ppus,
		PPDS:       ppds,
		WaveNet:    wn,
		PostHead:   postHead,
	}, nil
}

// Synthesize converts T raw 72-dim acoustic feature frames (flat len T*72)
// into T*Hop float32 audio samples at SampleRate (48 kHz), prior to master gain.
// Layout per frame: [0]=VUV (voiced>=0.5), [1]=F0 (Hz), [2..71]=acoustic params.
func (v *NHV) Synthesize(rawFrames []float32, T int) (mix, harm, noise []float32) {
	if T <= 0 {
		return nil, nil, nil
	}
	D := v.FeatDim
	// 1. _vocfv1 normalization (log F0 at lane 1, then cmpu0 min-max to [-1,1]).
	vocf := make([]float32, T*D)
	for t := 0; t < T; t++ {
		src := rawFrames[t*D : (t+1)*D]
		dst := vocf[t*D : (t+1)*D]
		for j := 0; j < D; j++ {
			val := src[j]
			if j == 1 {
				if val < 1e-6 {
					val = 1e-6
				}
				val = float32(math.Log(float64(val)))
			}
			dst[j] = v.FeatNorm.NormalizeVal(j, val, true)
		}
	}

	// 2. Rd predictor CNN -> rd in [0.1, 3.0].
	rdLogit := v.RdNet.Forward(vocf, T)
	rd := make([]float32, T)
	for t := 0; t < T; t++ {
		sig := float32(1.0 / (1.0 + math.Exp(float64(-rdLogit[t]))))
		rd[t] = sig*2.9 + 0.1
	}

	// 3. Filter conditioning CNN (72 -> 512).
	cond := v.CondNet.Forward(vocf, T)

	// 4. LF glottal source waveform (a947c0 + b4be80 + b4c160 + adc230).
	lf := v.synthLF(rawFrames, rd, T)

	// 5. Harmonic complex-cepstrum LTV filter.
	harm = v.applyLTV(v.HarmLTV, cond, lf, T)

	// 6. 8-band polyphase analysis + WaveNet noise modulator + synthesis.
	subH := polyDownsample(lf, v.PPDS, v.NBands)
	U := len(subH) / v.NBands
	rng := newMinstdNormal(1)
	subN := make([]float32, U*v.NBands)
	wnIn := make([]float32, U*2*v.NBands)
	for u := 0; u < U; u++ {
		copy(wnIn[u*2*v.NBands:u*2*v.NBands+v.NBands], subH[u*v.NBands:(u+1)*v.NBands])
		for b := 0; b < v.NBands; b++ {
			nv := rng.next()
			subN[u*v.NBands+b] = nv
			wnIn[u*2*v.NBands+v.NBands+b] = nv
		}
	}
	subPerFrame := v.Hop / v.NBands // 30
	condUp := upsampleLinearCentered(vocf, T, D, subPerFrame)
	wnOut := v.WaveNet.Forward(wnIn, condUp, U)
	maskLogit := v.PostHead.Forward(wnOut, U)
	masked := make([]float32, U*v.NBands)
	for i := range masked {
		m := float32(1.0 / (1.0 + math.Exp(float64(-maskLogit[i]))))
		masked[i] = m * subN[i]
	}
	post := polyUpsample(masked, v.PPUS, v.NBands)

	// 7. Noise complex-cepstrum LTV filter.
	noise = v.applyLTV(v.NoiseLTV, cond, post, T)

	// 8. Mix harmonic + noise.
	mix = make([]float32, T*v.Hop)
	for i := range mix {
		mix[i] = harm[i] + noise[i]
	}
	return mix, harm, noise
}

func lfParamsFromRd(rd float32) (te, tp, ta, alpha, eps float64) {
	idx := sort.Search(256, func(i int) bool { return lfRdGrid[i] > rd })
	if idx >= 256 {
		return float64(lfHiTime[0]), float64(lfHiTime[1]), float64(lfHiTime[2]),
			math.Exp(float64(lfHiLogE[1])), math.Exp(float64(lfHiLogE[0]))
	}
	if idx == 0 {
		return float64(lfLoTime[0]), float64(lfLoTime[1]), float64(lfLoTime[2]),
			math.Exp(float64(lfLoLogE[1])), math.Exp(float64(lfLoLogE[0]))
	}
	lo, hi := idx-1, idx
	u := (rd - lfRdGrid[lo]) / (lfRdGrid[hi] - lfRdGrid[lo])
	lerp := func(k int) float64 {
		return float64(lfParamLUT[lo][k] + u*(lfParamLUT[hi][k]-lfParamLUT[lo][k]))
	}
	return lerp(0) * 0.005, lerp(1) * 0.005, lerp(2) * 0.005, math.Exp(lerp(4)), math.Exp(lerp(3))
}

func lfSpecOne(freq, te, tp, ta, alpha, eps, f0Ref float64) (amp, phase float64) {
	wg := math.Pi / tp
	s, c := math.Sin(wg*te), math.Cos(wg*te)
	e0 := -1.0 / (math.Exp(alpha*te) * s)
	taEps := ta * eps
	cb0 := eps * (1.0 - taEps)
	if freq < 0.1 {
		freq = 0.1
	}
	w := 2.0 * math.Pi * freq / f0Ref
	// Matches engine 0xb4c331 verbatim: real(denom1) = alpha^2 - w^2 - wg^2.
	denom1 := complex(alpha*alpha-w*w-wg*wg, -2.0*alpha*w)
	num1 := complex(wg, 0) + cmplx.Exp(complex(alpha*te, -w*te))*complex(alpha*s-wg*c, -w*s)
	p1 := (complex(e0, 0) / denom1) * num1
	denom2 := complex(-w*w*taEps, w*taEps*eps)
	var c5 complex128
	if cb0 < 1.0 {
		c5 = complex(0, -w*taEps)
	} else {
		ew := cmplx.Exp(complex(0, -w*(0.005-te)))
		c5 = complex(cb0-cb0*real(ew), -cb0*imag(ew)-w*taEps)
	}
	z := p1 + (cmplx.Exp(complex(0, -w*te))/denom2)*c5
	return cmplx.Abs(z), cmplx.Phase(z)
}

func (v *NHV) synthLF(rawFrames, rd []float32, T int) []float32 {
	hop := v.Hop
	winLen := 2 * hop
	fs := float64(v.SampleRate)
	hopSec := float64(v.HopSec)
	hann := make([]float64, winLen)
	for i := 0; i < winLen; i++ {
		hann[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(winLen))) * float64(v.GainLF)
	}
	ola := make([]float64, winLen)
	out := make([]float32, T*hop)
	re := make([]float64, winLen+1)
	im := make([]float64, winLen+1)
	phaseAcc := 0.0

	for i := 0; i < T; i++ {
		vuv := rawFrames[i*v.FeatDim] >= 0.5
		f0 := float64(rawFrames[i*v.FeatDim+1])
		phaseAcc += float64(float32(hopSec) * float32(f0))
		phaseMod := math.Mod(phaseAcc, 1.0)
		copy(ola[:hop], ola[hop:])
		for j := hop; j < winLen; j++ {
			ola[j] = 0
		}
		if vuv && f0 > 0 {
			H := int(0.5 * fs / f0)
			if H > winLen {
				H = winLen
			}
			if H > 0 {
				te, tp, ta, alpha, eps := lfParamsFromRd(rd[i])
				const f0Ref = 100.0 * 0.005
				a200, _ := lfSpecOne(200.0, te, tp, ta, alpha, eps, f0Ref)
				scale := (fs * 0.1) / (a200 * float64(H) * f0)
				var ph1 float64
				baseShift := (phaseMod - hopSec*f0) * 2.0 * math.Pi
				for h := 1; h <= H; h++ {
					a, ph := lfSpecOne(float64(h)*100.0, te, tp, ta, alpha, eps, f0Ref)
					if h == 1 {
						ph1 = ph
					}
					th := (-ph1)*float64(h) + ph + baseShift*float64(h)
					am := a * scale
					re[h] = am * math.Cos(th)
					im[h] = am * math.Sin(th)
				}
				// Exact sum_{h=1..H} (re[h]*cos(w*h*t) - im[h]*sin(w*h*t)) via recurrence.
				w0 := 2.0 * math.Pi * f0 / fs
				for h := 1; h <= H; h++ {
					wh := w0 * float64(h)
					cw, sw := math.Cos(wh), math.Sin(wh)
					cr, ci := re[h], im[h]
					for t := 0; t < winLen; t++ {
						ola[t] += cr * hann[t]
						nr := cr*cw - ci*sw
						ni := cr*sw + ci*cw
						cr, ci = nr, ni
					}
				}
			}
		}
		if i > 0 {
			dst := out[(i-1)*hop : i*hop]
			for j := 0; j < hop; j++ {
				dst[j] = float32(ola[j])
			}
		}
	}
	dst := out[(T-1)*hop : T*hop]
	for j := 0; j < hop; j++ {
		dst[j] = float32(ola[hop+j])
	}
	return out
}

func (v *NHV) applyLTV(net *Modm0, cond, sig []float32, T int) []float32 {
	raw := net.Forward(cond, T)
	M := len(raw) / T
	half := M / 2
	hop := v.Hop
	winLen := 2 * hop
	nFFT := 1
	for nFFT < 2*(winLen-1) {
		nFFT <<= 1
	}
	// Matches engine b4ca94: 2 << ceil(log2(2*hop - 1)) = 1024 for hop=240.
	pad := (nFFT - winLen) / 2
	win := make([]float64, winLen)
	for i := 0; i < winLen; i++ {
		win[i] = 0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(winLen)))
	}
	fade := make([]float64, nFFT)
	for i := range fade {
		fade[i] = 1.0
	}
	for i := 0; i < 16; i++ {
		fade[i] = float64(i+1) / 16.0
		fade[nFFT-16+i] = 1.0 - float64(i+1)/16.0
	}

	outTotal := make([]float64, T*hop+nFFT)
	cep := make([]complex128, nFFT)
	blk := make([]complex128, nFFT)
	for i := 0; i < T; i++ {
		row := raw[i*M : (i+1)*M]
		for k := range cep {
			cep[k] = 0
		}
		for k := 0; k <= half; k++ {
			cep[k] = complex(float64(row[k])*10.0/float64(k+1), 0)
		}
		for j := 0; j < half-1; j++ {
			ebp := half - j
			cep[nFFT+1-ebp] = complex(float64(row[half+1+j])*10.0/float64(ebp), 0)
		}
		fftInPlace(cep, false)
		for k := 0; k < nFFT; k++ {
			cep[k] = cmplx.Exp(cep[k])
		}
		for k := range blk {
			blk[k] = 0
		}
		for j := 0; j < winLen; j++ {
			si := (i-1)*hop + j
			if si >= 0 && si < len(sig) {
				blk[pad+j] = complex(float64(sig[si])*win[j], 0)
			}
		}
		fftInPlace(blk, false)
		for k := 0; k < nFFT; k++ {
			blk[k] *= cep[k]
		}
		fftInPlace(blk, true)
		base := i * hop
		for j := 0; j < nFFT; j++ {
			outTotal[base+j] += real(blk[j]) * fade[j]
		}
	}
	out := make([]float32, T*hop)
	off := pad + hop
	for i := range out {
		out[i] = float32(outTotal[off+i])
	}
	return out
}

// fftInPlace computes an iterative radix-2 Cooley-Tukey FFT on power-of-two buf.
func fftInPlace(buf []complex128, inverse bool) {
	n := len(buf)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			buf[i], buf[j] = buf[j], buf[i]
		}
	}
	sign := -2.0 * math.Pi
	if inverse {
		sign = 2.0 * math.Pi
	}
	for size := 2; size <= n; size <<= 1 {
		half := size >> 1
		ang := sign / float64(size)
		wStep := complex(math.Cos(ang), math.Sin(ang))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := 0; k < half; k++ {
				u := buf[start+k]
				v := buf[start+k+half] * w
				buf[start+k] = u + v
				buf[start+k+half] = u - v
				w *= wStep
			}
		}
	}
	if inverse {
		inv := 1.0 / float64(n)
		for i := range buf {
			buf[i] *= complex(inv, 0)
		}
	}
}

func polyDownsample(x []float32, filters [][]float32, nBands int) []float32 {
	K := len(filters[0])
	half := K / 2
	U := len(x) / nBands
	out := make([]float32, U*nBands)
	for u := 0; u < U; u++ {
		base := u*nBands - half
		for b := 0; b < nBands; b++ {
			h := filters[b]
			var sum float32
			for j := 0; j < K; j++ {
				si := base + j
				if si >= 0 && si < len(x) {
					sum += x[si] * h[j]
				}
			}
			out[u*nBands+b] = sum
		}
	}
	return out
}

func polyUpsample(y []float32, filters [][]float32, nBands int) []float32 {
	K := len(filters[0])
	half := K / 2
	U := len(y) / nBands
	buf := make([]float32, U*nBands+K-1)
	for u := 0; u < U; u++ {
		base := u * nBands
		for b := 0; b < nBands; b++ {
			v := y[u*nBands+b]
			g := filters[b]
			for j := 0; j < K; j++ {
				buf[base+j] += v * g[j]
			}
		}
	}
	out := make([]float32, U*nBands)
	copy(out, buf[half:half+U*nBands])
	return out
}

// upsampleLinearCentered matches a9bc30: factor-way half-pixel centered linear
// interpolation across T frames of width D.
func upsampleLinearCentered(x []float32, T, D, factor int) []float32 {
	U := T * factor
	out := make([]float32, U*D)
	half := factor / 2
	off := float32(0.0)
	if factor%2 == 0 {
		off = 0.5
	}
	invF := float32(1.0) / float32(factor)
	for u := 0; u < U; u++ {
		dst := out[u*D : (u+1)*D]
		pos := float32(u-half) + off
		if pos <= 0 {
			copy(dst, x[:D])
			continue
		}
		f := pos * invF
		i0 := int(f)
		if i0 >= T-1 {
			copy(dst, x[(T-1)*D:T*D])
			continue
		}
		a := f - float32(i0)
		b := 1.0 - a
		r0 := x[i0*D : (i0+1)*D]
		r1 := x[(i0+1)*D : (i0+2)*D]
		for j := 0; j < D; j++ {
			dst[j] = r0[j]*b + r1[j]*a
		}
	}
	return out
}

// minstdNormal matches libstdc++ std::minstd_rand + Marsaglia polar N(0,1).
type minstdNormal struct {
	state uint64
	has   bool
	spare float32
}

func newMinstdNormal(seed uint32) *minstdNormal {
	if seed == 0 {
		seed = 1
	}
	return &minstdNormal{state: uint64(seed)}
}

func (r *minstdNormal) uniform() float32 {
	r.state = (r.state * 48271) % 2147483647
	u := float32(r.state-1) / 2147483646.0
	if u >= 1.0 {
		u = math.Nextafter32(1.0, 0.0)
	}
	return u
}

func (r *minstdNormal) next() float32 {
	if r.has {
		r.has = false
		return r.spare
	}
	for {
		x := 2.0*r.uniform() - 1.0
		y := 2.0*r.uniform() - 1.0
		s := x*x + y*y
		if s > 0 && s < 1.0 {
			f := float32(math.Sqrt(float64(-2.0 * float32(math.Log(float64(s))) / s)))
			r.spare = x * f
			r.has = true
			return y * f
		}
	}
}
