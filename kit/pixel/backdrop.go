package pixel

import "math"

// PaintSkyBackdrop paints the atmospheric sky gradient, stars, Bayer-4x4 sun/moon halo,
// and upper cloud layer into pb.
func PaintSkyBackdrop(pb *GBuffer, tod TimeOfDay, mood *MoodConfig) {
	w := int32(pb.W)
	h := int32(pb.H)
	disc := mood.Disc
	bands := len(mood.Sky)
	if bands < 1 {
		return
	}

	pb.Brush = Brush{Z: 1.0, Mat: MatUnlit, ZTest: false}

	for y := int32(0); y < h; y++ {
		yf := float32(y) / float32(h)
		yPow := float32(math.Pow(float64(yf), 1.08))
		for x := int32(0); x < w; x++ {
			warp := (ValueNoise(float32(x)*0.015, float32(y)*0.025, 19) - 0.5) * 0.045
			t := clampF32(yPow+warp, 0.0, 0.999)
			band := int(t * float32(bands))
			gdx := float32(x-disc.X) / 56.0
			gdy := float32(y-disc.Y) / 46.0
			gd := gdx*gdx + gdy*gdy
			if gd < 1.0 {
				bayer := Bayer4x4[((int(y)&3)<<2)|(int(x)&3)]
				if gd < 0.55 || ((1.0-gd)/0.45) > bayer {
					if band+1 < bands {
						band++
					}
				}
			}
			if band >= bands {
				band = bands - 1
			}
			pb.Put(x, y, mood.Sky[band])
		}
	}

	if mood.Stars > 0.0 {
		starCols := [3]uint32{0xc8dcf6, 0xf4f8ff, 0xffe8b2}
		for y := int32(4); y < 132 && y < h; y++ {
			for x := int32(4); x < w-4; x++ {
				hval := Hash2(x, y, 51)
				if hval < 0.0020*mood.Stars {
					col := starCols[int(uint32(x)+uint32(y))%len(starCols)]
					if hval < 0.0006*mood.Stars {
						pb.Brush.Emis = 90
					} else {
						pb.Brush.Emis = 30
					}
					pb.Put(x, y, col)
				}
			}
		}
		pb.Brush.Emis = 0
	}

	cloudThresh := float32(0.56)
	if tod == TimeNight {
		cloudThresh = 0.64
	}
	paintCloudBand(pb, 16, 96, cloudThresh, mood.CloudTones, mood.CloudLightDir, 37, 0.96)

	discEmis := uint8(95)
	if tod == TimeNight {
		discEmis = 85
	}
	pb.Brush = Brush{Z: 0.95, Emis: discEmis, Mat: MatUnlit, ZTest: false}
	r2 := float32(disc.R * disc.R)
	for y := disc.Y - disc.R - 1; y <= disc.Y+disc.R+1; y++ {
		for x := disc.X - disc.R - 1; x <= disc.X+disc.R+1; x++ {
			rx := float32(x - disc.X)
			ry := float32(y - disc.Y)
			d2 := rx*rx + ry*ry
			if d2 > r2 {
				continue
			}
			if mood.CrescentMoon {
				cx := rx - float32(disc.R)*0.42
				cy := ry + float32(disc.R)*0.20
				if cx*cx+cy*cy < r2*0.72 {
					continue
				}
			}
			col := disc.Color
			if d2 < r2*0.55 {
				col = 0xfffef4
			}
			pb.Put(x, y, col)
		}
	}
	pb.Brush.Emis = 0
	pb.Brush.ZTest = true
}

// PaintCloudSea paints the floating cloud sea beneath the Jiangnan island.
func PaintCloudSea(pb *GBuffer, mood *MoodConfig) {
	paintCloudBand(pb, 174, 266, 0.56, mood.SeaTones, mood.CloudLightDir, 91, 0.84)
}

func paintCloudBand(pb *GBuffer, top, bottom int32, threshold float32, tones [4]uint32, lightDir float32, seed uint32, z float32) {
	w := int32(pb.W)
	span := float32(max(bottom-top, int32(1)))
	pb.Brush = Brush{Z: z, Mat: MatUnlit, ZTest: false}
	limitY := min(bottom, int32(pb.H))
	for y := top; y < limitY; y++ {
		vFrac := float32(y-top) / span
		vEnv := float32(math.Sin(float64(vFrac) * math.Pi))
		for x := int32(0); x < w; x++ {
			n1 := ValueNoise(float32(x)*0.012, float32(y)*0.075, seed)
			n2 := ValueNoise(float32(x)*0.028, float32(y)*0.14, seed+17) * 0.40
			density := (n1*0.74 + n2*0.46) * (0.48 + 0.52*vEnv)
			if density < threshold {
				continue
			}
			above := ValueNoise((float32(x)-lightDir*3.0)*0.012, (float32(y)-3.0)*0.075, seed)
			below := ValueNoise(float32(x)*0.012, (float32(y)+3.0)*0.075, seed)
			tier := 1
			switch {
			case density > threshold+0.14 && above < n1:
				tier = 3
			case density > threshold+0.08:
				tier = 2
			case below > n1+0.04:
				tier = 0
			}
			pb.Put(x, y, tones[tier])
		}
	}
	pb.Brush.ZTest = true
}
