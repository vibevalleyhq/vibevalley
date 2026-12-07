package pixel

import "math"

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
	hdr    [][3]float32
	bloomA [][3]float32
	bloomB [][3]float32
}

// NewLightScratch allocates reusable lighting scratch buffers.
func NewLightScratch() *LightScratch {
	return &LightScratch{
		hdr:    make([][3]float32, ArtLen),
		bloomA: make([][3]float32, bloomW*bloomH),
		bloomB: make([][3]float32, bloomW*bloomH),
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

	// Pass 1: Deferred lighting.
	for y := 0; y < h; y++ {
		row := y * w
		yf := float32(y)
		for x := 0; x < w; x++ {
			idx := row + x
			mat := gbuf.Mat[idx]
			albedo := HexToLinear(gbuf.Albedo[idx])
			emis := float32(gbuf.Emis[idx]) / 255.0

			if mat == MatUnlit {
				boost := 1.0 + emis*1.35
				ls.hdr[idx] = [3]float32{albedo[0] * boost, albedo[1] * boost, albedo[2] * boost}
				continue
			}

			ao := float32(gbuf.AO[idx]) / 255.0
			nx := gbuf.NX[idx]
			ny := gbuf.NY[idx]
			z := gbuf.Depth[idx]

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
					spec = float32(math.Pow(float64(ndotl), 6.0)) * 0.16
				case MatWater:
					spec = float32(math.Pow(float64(ndotl), 8.0)) * 0.26
				}
			}

			shadow := float32(1.0)
			if diff > 0.05 && z < 0.72 {
				xf := float32(x)
				for step := 2; step <= 14; step++ {
					dist := float32(step) * 1.4
					sx := int(xf + sdx*dist)
					sy := int(yf + sdy*dist)
					if sx < 0 || sy < 0 || sx >= w || sy >= h {
						break
					}
					sidx := sy*w + sx
					if gbuf.Occ[sidx] == OccCast && gbuf.Depth[sidx]+0.008 < z {
						shadow = 0.48
						break
					}
				}
			}

			upFactor := clampF32((-ny)*0.5+0.5, 0.0, 1.0)
			ambGain := (0.65 + 0.35*upFactor) * ao
			sunGain := mood.SunIntensity * (diff*shadow + spec)
			lr := mood.AmbientNear[0]*ambGain + mood.SunColor[0]*sunGain
			lg := mood.AmbientNear[1]*ambGain + mood.SunColor[1]*sunGain
			lb := mood.AmbientNear[2]*ambGain + mood.SunColor[2]*sunGain

			xf := float32(x)
			for i := range lights {
				l := &lights[i]
				dx := xf - l.X
				dy := yf - l.Y
				r2 := l.Radius * l.Radius
				d2 := dx*dx + dy*dy
				if d2 >= r2 {
					continue
				}
				dist := float32(math.Sqrt(float64(d2)))
				u := 1.0 - dist/l.Radius
				atten := u * u * (3.0 - 2.0*u) * l.Intensity
				facing := float32(1.0)
				if dist > 1.0 {
					dirDot := clampF32((-dx/dist)*nx+(-dy/dist)*ny, -0.3, 1.0)
					if dirDot < 0.0 {
						dirDot = 0.0
					}
					facing = 0.68 + 0.32*dirDot
				}
				gain := atten * facing
				lr += l.Color[0] * gain
				lg += l.Color[1] * gain
				lb += l.Color[2] * gain
			}

			r := min(albedo[0]*lr, mood.LitClamp) + albedo[0]*emis*1.95
			g := min(albedo[1]*lg, mood.LitClamp) + albedo[1]*emis*1.95
			b := min(albedo[2]*lb, mood.LitClamp) + albedo[2]*emis*1.95

			if x > 0 && y > 0 {
				topZ := gbuf.Depth[(y-1)*w+x]
				if topZ > 0.78 && z < 0.70 {
					r += mood.SunColor[0] * 0.08 * mood.SunIntensity
					g += mood.SunColor[1] * 0.08 * mood.SunIntensity
					b += mood.SunColor[2] * 0.08 * mood.SunIntensity
				}
			}

			ls.hdr[idx] = [3]float32{r, g, b}
		}
	}

	// Pass 2: Half-res separable emissive bloom.
	clear(ls.bloomA)
	for by := 0; by < bloomH; by++ {
		y0 := by * 2
		for bx := 0; bx < bloomW; bx++ {
			x0 := bx * 2
			var acc [3]float32
			for dy := 0; dy < 2; dy++ {
				row := (y0 + dy) * w
				for dx := 0; dx < 2; dx++ {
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

	for pass := 0; pass < 2; pass++ {
		for by := 0; by < bloomH; by++ {
			row := by * bloomW
			for bx := 0; bx < bloomW; bx++ {
				c0 := ls.bloomA[row+bx]
				sum := [3]float32{c0[0] * bloomKernel[0], c0[1] * bloomKernel[0], c0[2] * bloomKernel[0]}
				for k := 1; k < len(bloomKernel); k++ {
					wk := bloomKernel[k]
					xl := bx - k
					if xl < 0 {
						xl = 0
					}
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
		for by := 0; by < bloomH; by++ {
			row := by * bloomW
			for bx := 0; bx < bloomW; bx++ {
				c0 := ls.bloomB[row+bx]
				sum := [3]float32{c0[0] * bloomKernel[0], c0[1] * bloomKernel[0], c0[2] * bloomKernel[0]}
				for k := 1; k < len(bloomKernel); k++ {
					wk := bloomKernel[k]
					yt := by - k
					if yt < 0 {
						yt = 0
					}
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
	for y := 0; y < h; y++ {
		row := y * w
		brow := (y >> 1) * bloomW
		for x := 0; x < w; x++ {
			idx := row + x
			base := ls.hdr[idx]
			bl := ls.bloomA[brow+(x>>1)]
			outI := idx * 3
			if gbuf.Mat[idx] == MatUnlit {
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
			snapped := lut.Snap(sr, sg, sb, x, y)
			outArtRGB[outI] = snapped[0]
			outArtRGB[outI+1] = snapped[1]
			outArtRGB[outI+2] = snapped[2]
		}
	}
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
