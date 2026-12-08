package pixel

import (
	"math"
	"sync"
)

// PointLight describes a soft local 2D point light (lanterns, windows, beacons, harvest glow).
type PointLight struct {
	X         float32
	Y         float32
	Radius    float32
	Intensity float32
	Color     [3]float32
}

const (
	bloomW = ArtW / 2
	bloomH = ArtH / 2
)

// LightScratch holds reusable buffers for zero-allocation 60fps deferred lighting and bloom.
type LightScratch struct {
	hdr        [][3]float32
	lightAccum [][3]float32
	bloomA     [][3]float32
	bloomB     [][3]float32
}

// NewLightScratch allocates reusable lighting scratch buffers.
func NewLightScratch() *LightScratch {
	return &LightScratch{
		hdr:        make([][3]float32, ArtLen),
		lightAccum: make([][3]float32, ArtLen),
		bloomA:     make([][3]float32, bloomW*bloomH),
		bloomB:     make([][3]float32, bloomW*bloomH),
	}
}

var bloomKernel = [4]float32{0.26, 0.21, 0.11, 0.05}

// ShadeFrame evaluates full Pixelcore deferred 2D lighting, cast shadows, bloom, and Oklab palette snap.
func (ls *LightScratch) ShadeFrame(gbuf *GBuffer, mood *MoodConfig, lut *PaletteLut, lights []PointLight, outArtRGB []byte) []byte {
	w := gbuf.W
	h := gbuf.H
	needed := w * h * 3
	if cap(outArtRGB) < needed {
		outArtRGB = make([]byte, needed)
	} else {
		outArtRGB = outArtRGB[:needed]
	}

	az := float64(mood.SunAzimuthDeg) * math.Pi / 180.0
	el := float64(mood.SunElevationDeg) * math.Pi / 180.0
	lx := float32(math.Cos(az) * math.Cos(el))
	ly := float32(-math.Sin(el))

	marchDX := float32(math.Cos(az))
	marchDY := float32(-0.58 - 0.25*math.Sin(el))
	marchLen := float32(math.Sqrt(float64(marchDX*marchDX + marchDY*marchDY)))
	if marchLen < 1e-4 {
		marchLen = 1e-4
	}
	sdx := marchDX / marchLen
	sdy := marchDY / marchLen

	// Pass 0: Accumulate local point lights strictly within each light's clamped bounding box.
	hasLights := len(lights) > 0
	if hasLights {
		if len(ls.lightAccum) < w*h {
			ls.lightAccum = make([][3]float32, w*h)
		}
		clear(ls.lightAccum[:w*h])
		for i := range lights {
			l := &lights[i]
			if l.Radius <= 0 || l.Intensity <= 0 {
				continue
			}
			minX := max(int(math.Floor(float64(l.X-l.Radius))), 0)
			maxX := min(int(math.Ceil(float64(l.X+l.Radius))), w-1)
			minY := max(int(math.Floor(float64(l.Y-l.Radius))), 0)
			maxY := min(int(math.Ceil(float64(l.Y+l.Radius))), h-1)
			if minX > maxX || minY > maxY {
				continue
			}
			r2 := l.Radius * l.Radius
			invR := 1.0 / l.Radius
			for y := minY; y <= maxY; y++ {
				row := y * w
				dy := float32(y) - l.Y
				dy2 := dy * dy
				for x := minX; x <= maxX; x++ {
					idx := row + x
					if gbuf.Mat[idx] == MatUnlit {
						continue
					}
					dx := float32(x) - l.X
					d2 := dx*dx + dy2
					if d2 >= r2 {
						continue
					}
					dist := float32(math.Sqrt(float64(d2)))
					u := 1.0 - dist*invR
					atten := u * u * (3.0 - 2.0*u) * l.Intensity
					facing := float32(1.0)
					if dist > 1.0 {
						invD := 1.0 / dist
						dirDot := (-dx*invD)*gbuf.NX[idx] + (-dy*invD)*gbuf.NY[idx]
						if dirDot < 0.0 {
							dirDot = 0.0
						} else if dirDot > 1.0 {
							dirDot = 1.0
						}
						facing = 0.68 + 0.32*dirDot
					}
					gain := atten * facing
					acc := &ls.lightAccum[idx]
					acc[0] += l.Color[0] * gain
					acc[1] += l.Color[1] * gain
					acc[2] += l.Color[2] * gain
				}
			}
		}
	}

	// Pass 1: Deferred lighting (4 horizontal row bands in parallel, disjoint writes to hdrBuf).
	nPix := w * h
	matBuf := gbuf.Mat[:nPix]
	albedoBuf := gbuf.Albedo[:nPix]
	emisBuf := gbuf.Emis[:nPix]
	aoBuf := gbuf.AO[:nPix]
	nxBuf := gbuf.NX[:nPix]
	nyBuf := gbuf.NY[:nPix]
	depthBuf := gbuf.Depth[:nPix]
	occBuf := gbuf.Occ[:nPix]
	hdrBuf := ls.hdr[:nPix]
	sdxStep := sdx * 1.4
	sdyStep := sdy * 1.4
	const inv255 = float32(1.0 / 255.0)
	rimR := mood.SunColor[0] * 0.08 * mood.SunIntensity
	rimG := mood.SunColor[1] * 0.08 * mood.SunIntensity
	rimB := mood.SunColor[2] * 0.08 * mood.SunIntensity

	const bands = 4
	runBands := func(fn func(y0, y1 int)) {
		if h < bands*8 {
			fn(0, h)
			return
		}
		var wg sync.WaitGroup
		wg.Add(bands - 1)
		step := (h + bands - 1) / bands
		for b := 1; b < bands; b++ {
			y0 := b * step
			y1 := min(y0+step, h)
			go func(start, end int) { //ward:allow bare-go bounded WaitGroup row-band worker joined before ShadeFrame returns
				defer wg.Done()
				if start < end {
					fn(start, end)
				}
			}(y0, y1)
		}
		fn(0, min(step, h))
		wg.Wait()
	}

	runBands(func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w
			yf := float32(y)
			for x := range w {
				idx := row + x
				mat := matBuf[idx]
				hex := albedoBuf[idx]
				aR := srgbByteToLinearLUT[(hex>>16)&255]
				aG := srgbByteToLinearLUT[(hex>>8)&255]
				aB := srgbByteToLinearLUT[hex&255]
				emis := float32(emisBuf[idx]) * inv255

				if mat == MatUnlit {
					boost := 1.0 + emis*1.35
					hdrBuf[idx] = [3]float32{aR * boost, aG * boost, aB * boost}
					continue
				}

				ao := float32(aoBuf[idx]) * inv255
				nx := nxBuf[idx]
				ny := nyBuf[idx]
				z := depthBuf[idx]

				ndotl := clampF32(nx*lx+ny*ly, -1.0, 1.0)
				wrap := float32(0.28)
				switch mat {
				case MatFoliage:
					wrap = 0.42
				case MatWater:
					wrap = 0.35
				}
				diff := clampF32((ndotl+wrap)/(1.0+wrap), 0.0, 1.0)

				var spec float32
				if ndotl > 0.0 {
					switch mat {
					case MatRoof:
						n2 := ndotl * ndotl
						spec = n2 * n2 * n2 * 0.16
					case MatWater:
						n2 := ndotl * ndotl
						n4 := n2 * n2
						spec = n4 * n4 * 0.26
					}
				}

				shadow := float32(1.0)
				if diff > 0.05 && z < 0.72 {
					sxf := float32(x) + sdxStep*2.0
					syf := yf + sdyStep*2.0
					for step := 2; step <= 14; step++ {
						sx := int(sxf)
						sy := int(syf)
						if sx < 0 || sy < 0 || sx >= w || sy >= h {
							break
						}
						sidx := sy*w + sx
						if occBuf[sidx] == OccCast && depthBuf[sidx]+0.008 < z {
							shadow = 0.48
							break
						}
						sxf += sdxStep
						syf += sdyStep
					}
				}

				upFactor := clampF32((-ny)*0.5+0.5, 0.0, 1.0)
				ambGain := (0.65 + 0.35*upFactor) * ao
				sunGain := mood.SunIntensity * (diff*shadow + spec)
				lr := mood.AmbientNear[0]*ambGain + mood.SunColor[0]*sunGain
				lg := mood.AmbientNear[1]*ambGain + mood.SunColor[1]*sunGain
				lb := mood.AmbientNear[2]*ambGain + mood.SunColor[2]*sunGain
				if hasLights {
					acc := ls.lightAccum[idx]
					lr += acc[0]
					lg += acc[1]
					lb += acc[2]
				}

				r := min(aR*lr, mood.LitClamp) + aR*emis*1.95
				g := min(aG*lg, mood.LitClamp) + aG*emis*1.95
				b := min(aB*lb, mood.LitClamp) + aB*emis*1.95

				if x > 0 && y > 0 {
					if depthBuf[idx-w] > 0.78 && z < 0.70 {
						r += rimR
						g += rimG
						b += rimB
					}
				}

				hdrBuf[idx] = [3]float32{r, g, b}
			}
		}
	})

	// Pass 2: Half-res separable emissive bloom.
	clear(ls.bloomA)
	for by := range bloomH {
		y0 := by * 2
		for bx := range bloomW {
			x0 := bx * 2
			var acc [3]float32
			for dy := range 2 {
				row := (y0 + dy) * w
				for dx := range 2 {
					idx := row + x0 + dx
					e := float32(gbuf.Emis[idx]) / 255.0
					c := ls.hdr[idx]
					luma := c[0]*0.2126 + c[1]*0.7152 + c[2]*0.0722
					if e > 0.15 || luma > 0.88 {
						excess := luma - 0.88
						if excess < 0.0 {
							excess = 0.0
						}
						weight := min(e*1.35+excess, float32(2.0))
						acc[0] += c[0] * weight
						acc[1] += c[1] * weight
						acc[2] += c[2] * weight
					}
				}
			}
			ls.bloomA[by*bloomW+bx] = [3]float32{acc[0] * 0.25, acc[1] * 0.25, acc[2] * 0.25}
		}
	}

	for range 2 {
		for by := range bloomH {
			row := by * bloomW
			for bx := range bloomW {
				c0 := ls.bloomA[row+bx]
				sum := [3]float32{c0[0] * bloomKernel[0], c0[1] * bloomKernel[0], c0[2] * bloomKernel[0]}
				for k := 1; k < len(bloomKernel); k++ {
					wk := bloomKernel[k]
					xl := max(bx-k, 0)
					xr := bx + k
					if xr >= bloomW {
						xr = bloomW - 1
					}
					cl := ls.bloomA[row+xl]
					cr := ls.bloomA[row+xr]
					sum[0] += (cl[0] + cr[0]) * wk
					sum[1] += (cl[1] + cr[1]) * wk
					sum[2] += (cl[2] + cr[2]) * wk
				}
				ls.bloomB[row+bx] = sum
			}
		}
		for by := range bloomH {
			row := by * bloomW
			for bx := range bloomW {
				c0 := ls.bloomB[row+bx]
				sum := [3]float32{c0[0] * bloomKernel[0], c0[1] * bloomKernel[0], c0[2] * bloomKernel[0]}
				for k := 1; k < len(bloomKernel); k++ {
					wk := bloomKernel[k]
					yt := max(by-k, 0)
					yb := by + k
					if yb >= bloomH {
						yb = bloomH - 1
					}
					ct := ls.bloomB[yt*bloomW+bx]
					cb := ls.bloomB[yb*bloomW+bx]
					sum[0] += (ct[0] + cb[0]) * wk
					sum[1] += (ct[1] + cb[1]) * wk
					sum[2] += (ct[2] + cb[2]) * wk
				}
				ls.bloomA[row+bx] = sum
			}
		}
	}

	// Pass 3: Composite bloom + filmic shoulder + saturation + Oklab Bayer-4x4 palette snap.
	bloomGain := mood.BloomIntensity * 0.42
	runBands(func(y0, y1 int) {
		for y := y0; y < y1; y++ {
			row := y * w
			brow := (y >> 1) * bloomW
			for x := range w {
				idx := row + x
				base := hdrBuf[idx]
				bl := ls.bloomA[brow+(x>>1)]
				outI := idx * 3
				if matBuf[idx] == MatUnlit {
					halo := bloomGain * 0.18
					outArtRGB[outI] = LinearToSRGBByte(clampF32(base[0]+bl[0]*halo, 0.0, 1.0))
					outArtRGB[outI+1] = LinearToSRGBByte(clampF32(base[1]+bl[1]*halo, 0.0, 1.0))
					outArtRGB[outI+2] = LinearToSRGBByte(clampF32(base[2]+bl[2]*halo, 0.0, 1.0))
					continue
				}

				r := softShoulder((base[0] + bl[0]*bloomGain*0.85) * mood.Exposure)
				g := softShoulder((base[1] + bl[1]*bloomGain*0.85) * mood.Exposure)
				b := softShoulder((base[2] + bl[2]*bloomGain*0.85) * mood.Exposure)

				luma := r*0.2126 + g*0.7152 + b*0.0722
				const sat = 1.06
				r = clampF32(luma+(r-luma)*sat, 0.0, 1.0)
				g = clampF32(luma+(g-luma)*sat, 0.0, 1.0)
				b = clampF32(luma+(b-luma)*sat, 0.0, 1.0)

				sr := LinearToSRGBByte(r)
				sg := LinearToSRGBByte(g)
				sb := LinearToSRGBByte(b)
				if lut != nil {
					snapped := lut.Snap(sr, sg, sb, x, y)
					outArtRGB[outI] = snapped[0]
					outArtRGB[outI+1] = snapped[1]
					outArtRGB[outI+2] = snapped[2]
				} else {
					outArtRGB[outI] = sr
					outArtRGB[outI+1] = sg
					outArtRGB[outI+2] = sb
				}
			}
		}
	})
	return outArtRGB
}

func softShoulder(x float32) float32 {
	if x <= 0.72 {
		if x < 0.0 {
			return 0.0
		}
		return x
	}
	excess := x - 0.72
	return 0.72 + (excess/(1.0+excess*2.4))*0.28
}
