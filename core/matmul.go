package syllafmt

import "math"

// Generic register-tiled pure-Go fallbacks for QMat.AddMatMul (used on
// architectures without AVX2/FMA or NEON, and for odd edge tails).

func addMatMulF32Generic(dst, x, body []float32, t0, t1, out, inp int) {
	t := t0
	for ; t+4 <= t1; t += 4 {
		x0 := x[(t+0)*inp : (t+1)*inp]
		x1 := x[(t+1)*inp : (t+2)*inp]
		x2 := x[(t+2)*inp : (t+3)*inp]
		x3 := x[(t+3)*inp : (t+4)*inp]
		d0 := dst[(t+0)*out : (t+1)*out]
		d1 := dst[(t+1)*out : (t+2)*out]
		d2 := dst[(t+2)*out : (t+3)*out]
		d3 := dst[(t+3)*out : (t+4)*out]
		for j := 0; j < out; j++ {
			row := body[j*inp : (j+1)*inp]
			var s0, s1, s2, s3 float32
			c := 0
			for ; c+4 <= inp; c += 4 {
				w0, w1, w2, w3 := row[c], row[c+1], row[c+2], row[c+3]
				s0 += w0*x0[c] + w1*x0[c+1] + w2*x0[c+2] + w3*x0[c+3]
				s1 += w0*x1[c] + w1*x1[c+1] + w2*x1[c+2] + w3*x1[c+3]
				s2 += w0*x2[c] + w1*x2[c+1] + w2*x2[c+2] + w3*x2[c+3]
				s3 += w0*x3[c] + w1*x3[c+1] + w2*x3[c+2] + w3*x3[c+3]
			}
			for ; c < inp; c++ {
				w := row[c]
				s0 += w * x0[c]
				s1 += w * x1[c]
				s2 += w * x2[c]
				s3 += w * x3[c]
			}
			d0[j] += s0
			d1[j] += s1
			d2[j] += s2
			d3[j] += s3
		}
	}
	for ; t < t1; t++ {
		xr := x[t*inp : (t+1)*inp]
		dr := dst[t*out : (t+1)*out]
		for j := 0; j < out; j++ {
			row := body[j*inp : (j+1)*inp]
			var s0, s1, s2, s3 float32
			c := 0
			for ; c+4 <= inp; c += 4 {
				s0 += row[c] * xr[c]
				s1 += row[c+1] * xr[c+1]
				s2 += row[c+2] * xr[c+2]
				s3 += row[c+3] * xr[c+3]
			}
			sum := (s0 + s1) + (s2 + s3)
			for ; c < inp; c++ {
				sum += row[c] * xr[c]
			}
			dr[j] += sum
		}
	}
}

func quantizeI16(v float32) int32 {
	if v >= 32767.0 {
		return 32767
	}
	if v <= -32768.0 {
		return -32768
	}
	return int32(math.RoundToEven(float64(v)))
}

func vpmulhrswScalar(a, b int32) int32 {
	if a == -32768 && b == -32768 {
		return 32767
	}
	return (a*b + 0x4000) >> 15
}

func accVPMULHRSW1Scalar(acc []int32, row []int16, xq int32) {
	for j, r := range row {
		acc[j] += vpmulhrswScalar(xq, int32(r))
	}
}

func accVPMULHRSW4Scalar(a0, a1, a2, a3 []int32, row []int16, x0, x1, x2, x3 int32) {
	for j, r := range row {
		rv := int32(r)
		a0[j] += vpmulhrswScalar(x0, rv)
		a1[j] += vpmulhrswScalar(x1, rv)
		a2[j] += vpmulhrswScalar(x2, rv)
		a3[j] += vpmulhrswScalar(x3, rv)
	}
}

func accI8F32Scalar(tmp []float32, row []int8, xv float32) {
	for j, r := range row {
		tmp[j] += xv * float32(r)
	}
}

func addMatMulI16Kernel(
	dst, x []float32, body []int16, scales []float32,
	shift uint32, t0, t1, out, inp int,
	useSIMD bool,
) {
	k := float32(int32(1) << shift)
	invK := 1.0 / k
	var stackAcc [4 * 1024]int32
	var accAll []int32
	if out <= 1024 {
		accAll = stackAcc[:4*out]
	} else {
		accAll = make([]int32, 4*out)
	}
	a0 := accAll[0:out]
	a1 := accAll[out : 2*out]
	a2 := accAll[2*out : 3*out]
	a3 := accAll[3*out : 4*out]

	t := t0
	for ; t+4 <= t1; t += 4 {
		clear(accAll)
		x0r := x[(t+0)*inp : (t+1)*inp]
		x1r := x[(t+1)*inp : (t+2)*inp]
		x2r := x[(t+2)*inp : (t+3)*inp]
		x3r := x[(t+3)*inp : (t+4)*inp]
		for c := 0; c < inp; c++ {
			q0 := quantizeI16(x0r[c] * k)
			q1 := quantizeI16(x1r[c] * k)
			q2 := quantizeI16(x2r[c] * k)
			q3 := quantizeI16(x3r[c] * k)
			if (q0 | q1 | q2 | q3) == 0 {
				continue
			}
			row := body[c*out : (c+1)*out]
			if useSIMD {
				accVPMULHRSW4SIMD(a0, a1, a2, a3, row, q0, q1, q2, q3)
			} else {
				accVPMULHRSW4Scalar(a0, a1, a2, a3, row, q0, q1, q2, q3)
			}
		}
		d0 := dst[(t+0)*out : (t+1)*out]
		d1 := dst[(t+1)*out : (t+2)*out]
		d2 := dst[(t+2)*out : (t+3)*out]
		d3 := dst[(t+3)*out : (t+4)*out]
		for j := 0; j < out; j++ {
			sc := scales[j] * invK
			d0[j] += float32(a0[j]) * sc
			d1[j] += float32(a1[j]) * sc
			d2[j] += float32(a2[j]) * sc
			d3[j] += float32(a3[j]) * sc
		}
	}
	for ; t < t1; t++ {
		clear(a0)
		xr := x[t*inp : (t+1)*inp]
		for c := 0; c < inp; c++ {
			xq := quantizeI16(xr[c] * k)
			if xq == 0 {
				continue
			}
			row := body[c*out : (c+1)*out]
			if useSIMD {
				accVPMULHRSW1SIMD(a0, row, xq)
			} else {
				accVPMULHRSW1Scalar(a0, row, xq)
			}
		}
		dr := dst[t*out : (t+1)*out]
		for j := 0; j < out; j++ {
			dr[j] += float32(a0[j]) * (scales[j] * invK)
		}
	}
}

func addMatMulI8Kernel(
	dst, x []float32, body []int8, scales []float32,
	t0, t1, out, inp int,
	useSIMD bool,
) {
	const inv128 = float32(1.0 / 128.0)
	var stackTmp [1024]float32
	var tmp []float32
	if out <= 1024 {
		tmp = stackTmp[:out]
	} else {
		tmp = make([]float32, out)
	}
	for t := t0; t < t1; t++ {
		clear(tmp)
		xr := x[t*inp : (t+1)*inp]
		for c := 0; c < inp; c++ {
			xv := xr[c]
			if xv == 0 {
				continue
			}
			row := body[c*out : (c+1)*out]
			if useSIMD {
				accI8F32SIMD(tmp, row, xv)
			} else {
				accI8F32Scalar(tmp, row, xv)
			}
		}
		dr := dst[t*out : (t+1)*out]
		for j := 0; j < out; j++ {
			dr[j] += tmp[j] * (scales[j] * inv128)
		}
	}
}
