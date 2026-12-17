// Copyright (c) 2026 Kubai087 and the Kubai Icons contributors (MIT License)
// Copyright (c) 2026 yldm-tech (MIT License)
package layered

import (
	"image"
	"math"
)

func shadowOnto(dst, src *image.RGBA, c rgb, dy, sigma, op float64) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	alpha := make([]float32, w*h)
	off := int(math.Round(dy))
	for y := off; y < h; y++ {
		row := src.Pix[(y-off)*src.Stride:]
		a := alpha[y*w : (y+1)*w]
		for x := range a {
			a[x] = float32(row[x*4+3])
		}
	}
	gaussian(alpha, w, h, sigma)
	k := float32(op) / 255
	cr, cg, cb := float32(c[0]), float32(c[1]), float32(c[2])
	for y := range h {
		d := dst.Pix[y*dst.Stride:]
		for x := range w {
			i := x * 4
			sa := alpha[y*w+x] * k
			keep := 1 - sa
			d[i+0] = clamp8(cr*sa + float32(d[i+0])*keep)
			d[i+1] = clamp8(cg*sa + float32(d[i+1])*keep)
			d[i+2] = clamp8(cb*sa + float32(d[i+2])*keep)
			d[i+3] = clamp8(255*sa + float32(d[i+3])*keep)
		}
	}
}

func over(dst, src *image.RGBA) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	for y := range h {
		s := src.Pix[y*src.Stride : y*src.Stride+w*4]
		d := dst.Pix[y*dst.Stride:]
		for i := 0; i < len(s); i += 4 {
			sa := s[i+3]
			switch sa {
			case 0:
				continue
			case 255:
				copy(d[i:i+4], s[i:i+4])
				continue
			}
			keep := float32(255-sa) / 255
			d[i+0] = clamp8(float32(s[i+0]) + float32(d[i+0])*keep)
			d[i+1] = clamp8(float32(s[i+1]) + float32(d[i+1])*keep)
			d[i+2] = clamp8(float32(s[i+2]) + float32(d[i+2])*keep)
			d[i+3] = clamp8(float32(sa) + float32(d[i+3])*keep)
		}
	}
}

func clamp8(v float32) uint8 {
	switch {
	case v <= 0:
		return 0
	case v >= 255:
		return 255
	}
	return uint8(v + 0.5)
}

func gaussian(a []float32, w, h int, sigma float64) {
	if sigma <= 0.3 {
		return
	}
	tmp := make([]float32, len(a))
	for _, r := range boxRadii(sigma) {
		boxRows(a, tmp, w, h, r)
		boxCols(tmp, a, w, h, r)
	}
}

func boxRadii(sigma float64) [3]int {
	const n = 3
	ideal := math.Sqrt(12*sigma*sigma/n + 1)
	lo := int(math.Floor(ideal))
	if lo%2 == 0 {
		lo--
	}
	hi := lo + 2
	m := int(math.Round((12*sigma*sigma - n*float64(lo*lo) - 4*n*float64(lo) - 3*n) / (-4*float64(lo) - 4)))
	var r [3]int
	for i := range r {
		size := hi
		if i < m {
			size = lo
		}
		r[i] = (size - 1) / 2
	}
	return r
}

func boxRows(src, dst []float32, w, h, r int) {
	if r <= 0 {
		copy(dst, src)
		return
	}
	inv := 1 / float32(2*r+1)
	for y := range h {
		row, out := src[y*w:(y+1)*w], dst[y*w:(y+1)*w]
		var sum float32
		for x := 0; x <= r && x < w; x++ {
			sum += row[x]
		}
		for x := range w {
			out[x] = sum * inv
			if x+r+1 < w {
				sum += row[x+r+1]
			}
			if x-r >= 0 {
				sum -= row[x-r]
			}
		}
	}
}

func boxCols(src, dst []float32, w, h, r int) {
	if r <= 0 {
		copy(dst, src)
		return
	}
	inv := 1 / float32(2*r+1)
	for x := range w {
		var sum float32
		for y := 0; y <= r && y < h; y++ {
			sum += src[y*w+x]
		}
		for y := range h {
			dst[y*w+x] = sum * inv
			if y+r+1 < h {
				sum += src[(y+r+1)*w+x]
			}
			if y-r >= 0 {
				sum -= src[(y-r)*w+x]
			}
		}
	}
}
