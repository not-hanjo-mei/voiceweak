//go:build (!amd64 && !arm64) || purego

package syllafmt

func addMatMulF32(dst, x, body []float32, t0, t1, out, inp int) {
	addMatMulF32Generic(dst, x, body, t0, t1, out, inp)
}

func accVPMULHRSW4SIMD(a0, a1, a2, a3 []int32, row []int16, x0, x1, x2, x3 int32) {
	accVPMULHRSW4Scalar(a0, a1, a2, a3, row, x0, x1, x2, x3)
}

func accVPMULHRSW1SIMD(acc []int32, row []int16, xq int32) {
	accVPMULHRSW1Scalar(acc, row, xq)
}

func accI8F32SIMD(tmp []float32, row []int8, xv float32) {
	accI8F32Scalar(tmp, row, xv)
}

func addMatMulI16(dst, x []float32, body []int16, scales []float32, shift uint32, t0, t1, out, inp int) {
	addMatMulI16Kernel(dst, x, body, scales, shift, t0, t1, out, inp, false)
}

func addMatMulI8(dst, x []float32, body []int8, scales []float32, t0, t1, out, inp int) {
	addMatMulI8Kernel(dst, x, body, scales, t0, t1, out, inp, false)
}
