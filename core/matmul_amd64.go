//go:build amd64 && !purego

package syllafmt

import "golang.org/x/sys/cpu"

var useAVX2FMA = cpu.X86.HasAVX2 && cpu.X86.HasFMA

//go:noescape
func addMatMulF32Tile4AVX2(dst, x, w *float32, out, inp int)

//go:noescape
func addMatMulF32Tile1AVX2(dst, x, w *float32, out, inp int)

//go:noescape
func accVPMULHRSW4AVX2(a0, a1, a2, a3 *int32, row *int16, x0, x1, x2, x3 int32, n int)

//go:noescape
func accVPMULHRSW1AVX2(acc *int32, row *int16, xq int32, n int)

//go:noescape
func accI8F32AVX2(tmp *float32, row *int8, xv float32, n int)

func addMatMulF32(dst, x, body []float32, t0, t1, out, inp int) {
	if !useAVX2FMA || out <= 0 || inp <= 0 || t0 >= t1 {
		addMatMulF32Generic(dst, x, body, t0, t1, out, inp)
		return
	}
	wPtr := &body[0]
	t := t0
	for ; t+4 <= t1; t += 4 {
		addMatMulF32Tile4AVX2(&dst[t*out], &x[t*inp], wPtr, out, inp)
	}
	for ; t < t1; t++ {
		addMatMulF32Tile1AVX2(&dst[t*out], &x[t*inp], wPtr, out, inp)
	}
}

func accVPMULHRSW4SIMD(a0, a1, a2, a3 []int32, row []int16, x0, x1, x2, x3 int32) {
	n := len(row)
	vecN := n &^ 15
	if vecN > 0 {
		accVPMULHRSW4AVX2(&a0[0], &a1[0], &a2[0], &a3[0], &row[0], x0, x1, x2, x3, vecN)
	}
	if vecN < n {
		accVPMULHRSW4Scalar(a0[vecN:], a1[vecN:], a2[vecN:], a3[vecN:], row[vecN:], x0, x1, x2, x3)
	}
}

func accVPMULHRSW1SIMD(acc []int32, row []int16, xq int32) {
	n := len(row)
	vecN := n &^ 15
	if vecN > 0 {
		accVPMULHRSW1AVX2(&acc[0], &row[0], xq, vecN)
	}
	if vecN < n {
		accVPMULHRSW1Scalar(acc[vecN:], row[vecN:], xq)
	}
}

func accI8F32SIMD(tmp []float32, row []int8, xv float32) {
	n := len(row)
	vecN := n &^ 15
	if vecN > 0 {
		accI8F32AVX2(&tmp[0], &row[0], xv, vecN)
	}
	if vecN < n {
		accI8F32Scalar(tmp[vecN:], row[vecN:], xv)
	}
}

func addMatMulI16(dst, x []float32, body []int16, scales []float32, shift uint32, t0, t1, out, inp int) {
	addMatMulI16Kernel(dst, x, body, scales, shift, t0, t1, out, inp, useAVX2FMA && out >= 16)
}

func addMatMulI8(dst, x []float32, body []int8, scales []float32, t0, t1, out, inp int) {
	addMatMulI8Kernel(dst, x, body, scales, t0, t1, out, inp, useAVX2FMA && out >= 16)
}
