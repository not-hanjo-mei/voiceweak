package syllafmt

import (
	"math"
	"math/rand"
	"testing"
)

func TestAddMatMulSIMDParity(t *testing.T) {
	rng := rand.New(rand.NewSource(42))
	shapes := [][3]int{
		{1, 1, 1},
		{1, 3, 5},
		{2, 7, 9},
		{3, 8, 16},
		{4, 4, 4},
		{4, 15, 17},
		{5, 31, 33},
		{7, 64, 128},
		{8, 129, 257},
		{13, 256, 512},
	}

	for _, sh := range shapes {
		T, inp, out := sh[0], sh[1], sh[2]
		x := make([]float32, T*inp)
		for i := range x {
			x[i] = (rng.Float32()*2 - 1) * 1.5
		}
		initDst := make([]float32, T*out)
		for i := range initDst {
			initDst[i] = rng.Float32() - 0.5
		}

		// Fmt 32 (float32)
		w32 := make([]float32, out*inp)
		for i := range w32 {
			w32[i] = (rng.Float32()*2 - 1) * 0.5
		}
		got32 := append([]float32(nil), initDst...)
		want32 := append([]float32(nil), initDst...)
		addMatMulF32(got32, x, w32, 0, T, out, inp)
		addMatMulF32Generic(want32, x, w32, 0, T, out, inp)
		for i := range got32 {
			diff := math.Abs(float64(got32[i] - want32[i]))
			if diff > 1e-4 {
				t.Fatalf("F32 shape %v idx %d: got=%g want=%g diff=%g", sh, i, got32[i], want32[i], diff)
			}
		}

		// Fmt 16 (int16 vpmulhrsw — must be BIT-EXACT including saturation!)
		w16 := make([]int16, inp*out)
		for i := range w16 {
			w16[i] = int16(rng.Intn(65536) - 32768)
		}
		w16[0] = -32768
		scales := make([]float32, out)
		for i := range scales {
			scales[i] = 0.05 + rng.Float32()
		}
		got16 := append([]float32(nil), initDst...)
		want16 := append([]float32(nil), initDst...)
		addMatMulI16(got16, x, w16, scales, 14, 0, T, out, inp)
		addMatMulI16Kernel(want16, x, w16, scales, 14, 0, T, out, inp, false)
		for i := range got16 {
			if got16[i] != want16[i] {
				t.Fatalf("I16 shape %v idx %d: got=%g (%x) want=%g (%x)", sh, i, got16[i], math.Float32bits(got16[i]), want16[i], math.Float32bits(want16[i]))
			}
		}

		// Fmt 8 (int8)
		w8 := make([]int8, inp*out)
		for i := range w8 {
			w8[i] = int8(rng.Intn(256) - 128)
		}
		got8 := append([]float32(nil), initDst...)
		want8 := append([]float32(nil), initDst...)
		addMatMulI8(got8, x, w8, scales, 0, T, out, inp)
		addMatMulI8Kernel(want8, x, w8, scales, 0, T, out, inp, false)
		for i := range got8 {
			diff := math.Abs(float64(got8[i] - want8[i]))
			if diff > 5e-4 {
				t.Fatalf("I8 shape %v idx %d: got=%g want=%g diff=%g", sh, i, got8[i], want8[i], diff)
			}
		}
	}
}

func BenchmarkAddMatMulF32(b *testing.B) {
	const T, inp, out = 256, 256, 512
	q := &QMat{Fmt: 32, In: inp, Out: out, F32: make([]float32, out*inp)}
	x := make([]float32, T*inp)
	dst := make([]float32, T*out)
	for i := range x {
		x[i] = float32(i%17-8) * 0.1
	}
	for i := range q.F32 {
		q.F32[i] = float32(i%13-6) * 0.05
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		addMatMulF32(dst, x, q.F32, 0, T, out, inp)
	}
}

func BenchmarkAddMatMulI16(b *testing.B) {
	const T, inp, out = 256, 256, 512
	body := make([]int16, inp*out)
	scales := make([]float32, out)
	x := make([]float32, T*inp)
	dst := make([]float32, T*out)
	for i := range x {
		x[i] = float32(i%17-8) * 0.1
	}
	for i := range body {
		body[i] = int16((i*31)%65535 - 32767)
	}
	for i := range scales {
		scales[i] = 0.25
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		addMatMulI16(dst, x, body, scales, 14, 0, T, out, inp)
	}
}
