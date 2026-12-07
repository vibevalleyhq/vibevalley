package dsp

// Pure-Go unrolled vector primitives with scalar references for parity tests
// (matching v/audio/src/dsp/simd.rs with zero CGo).

func absF32(x float32) float32 {
	if x < 0 {
		return -x
	}
	return x
}

func maxF32(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}

func peakAbsF32Scalar(xs []float32) float32 {
	var peak float32
	for _, x := range xs {
		if a := absF32(x); a > peak {
			peak = a
		}
	}
	return peak
}

// PeakAbsF32 returns the maximum absolute value in xs (0 for empty slices).
func PeakAbsF32(xs []float32) float32 {
	n := len(xs)
	var p0, p1, p2, p3 float32
	i := 0
	for i+4 <= n {
		s := xs[i : i+4 : i+4]
		if a := absF32(s[0]); a > p0 {
			p0 = a
		}
		if a := absF32(s[1]); a > p1 {
			p1 = a
		}
		if a := absF32(s[2]); a > p2 {
			p2 = a
		}
		if a := absF32(s[3]); a > p3 {
			p3 = a
		}
		i += 4
	}
	peak := maxF32(maxF32(p0, p1), maxF32(p2, p3))
	for ; i < n; i++ {
		if a := absF32(xs[i]); a > peak {
			peak = a
		}
	}
	return peak
}

func peakAbsStereoF32Scalar(left, right []float32) float32 {
	n := min(len(left), len(right))
	var peak float32
	for i := 0; i < n; i++ {
		if a := absF32(left[i]); a > peak {
			peak = a
		}
		if b := absF32(right[i]); b > peak {
			peak = b
		}
	}
	return peak
}

// PeakAbsStereoF32 returns the maximum absolute sample across left and right channels.
func PeakAbsStereoF32(left, right []float32) float32 {
	n := min(len(left), len(right))
	var p0, p1, p2, p3 float32
	i := 0
	for i+4 <= n {
		ls := left[i : i+4 : i+4]
		rs := right[i : i+4 : i+4]
		if m := maxF32(absF32(ls[0]), absF32(rs[0])); m > p0 {
			p0 = m
		}
		if m := maxF32(absF32(ls[1]), absF32(rs[1])); m > p1 {
			p1 = m
		}
		if m := maxF32(absF32(ls[2]), absF32(rs[2])); m > p2 {
			p2 = m
		}
		if m := maxF32(absF32(ls[3]), absF32(rs[3])); m > p3 {
			p3 = m
		}
		i += 4
	}
	peak := maxF32(maxF32(p0, p1), maxF32(p2, p3))
	for ; i < n; i++ {
		if a := absF32(left[i]); a > peak {
			peak = a
		}
		if b := absF32(right[i]); b > peak {
			peak = b
		}
	}
	return peak
}

func addIntoF32Scalar(dst, src []float32) {
	n := min(len(dst), len(src))
	for i := 0; i < n; i++ {
		dst[i] += src[i]
	}
}

// AddIntoF32 accumulates src into dst element-wise over min(len(dst), len(src)).
func AddIntoF32(dst, src []float32) {
	n := min(len(dst), len(src))
	i := 0
	for i+4 <= n {
		d := dst[i : i+4 : i+4]
		s := src[i : i+4 : i+4]
		d[0] += s[0]
		d[1] += s[1]
		d[2] += s[2]
		d[3] += s[3]
		i += 4
	}
	for ; i < n; i++ {
		dst[i] += src[i]
	}
}

func mulAddIntoF32Scalar(dst, src []float32, gain float32) {
	n := min(len(dst), len(src))
	for i := 0; i < n; i++ {
		dst[i] += src[i] * gain
	}
}

// MulAddIntoF32 computes dst[i] += src[i] * gain over min(len(dst), len(src)).
func MulAddIntoF32(dst, src []float32, gain float32) {
	n := min(len(dst), len(src))
	i := 0
	for i+4 <= n {
		d := dst[i : i+4 : i+4]
		s := src[i : i+4 : i+4]
		d[0] += s[0] * gain
		d[1] += s[1] * gain
		d[2] += s[2] * gain
		d[3] += s[3] * gain
		i += 4
	}
	for ; i < n; i++ {
		dst[i] += src[i] * gain
	}
}

func addArraysIntoF32Scalar(dst, a, b []float32) {
	n := min(len(dst), min(len(a), len(b)))
	for i := 0; i < n; i++ {
		dst[i] = a[i] + b[i]
	}
}

// AddArraysIntoF32 computes dst[i] = a[i] + b[i] over min(len(dst), len(a), len(b)).
func AddArraysIntoF32(dst, a, b []float32) {
	n := min(len(dst), min(len(a), len(b)))
	i := 0
	for i+4 <= n {
		d := dst[i : i+4 : i+4]
		sa := a[i : i+4 : i+4]
		sb := b[i : i+4 : i+4]
		d[0] = sa[0] + sb[0]
		d[1] = sa[1] + sb[1]
		d[2] = sa[2] + sb[2]
		d[3] = sa[3] + sb[3]
		i += 4
	}
	for ; i < n; i++ {
		dst[i] = a[i] + b[i]
	}
}
