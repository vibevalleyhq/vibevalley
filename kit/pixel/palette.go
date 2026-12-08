package pixel

import "math"

// Curated 5-step Jiangnan pixel-art material ramps (unlit mid-tone, dark -> light).
var (
	RampMeadow  = [5]uint32{0x21442c, 0x356b3a, 0x529047, 0x7cb458, 0xaed474}
	RampLeaf    = [5]uint32{0x163226, 0x26543b, 0x3d7d4e, 0x62a861, 0x94cf7a}
	RampBamboo  = [5]uint32{0x173a2b, 0x2a6642, 0x459254, 0x72bc68, 0xa8de84}
	RampBlossom = [5]uint32{0x5e293d, 0x9e4c64, 0xd47d92, 0xf2b0be, 0xffdce4}
	RampStone   = [5]uint32{0x313640, 0x555d6a, 0x7f8894, 0xaab1ba, 0xd4d8dc}
	RampCliff   = [5]uint32{0x1d1c22, 0x36343c, 0x545058, 0x787175, 0x9d9490}
	RampPath    = [5]uint32{0x4d3f30, 0x7b654b, 0xa88d6b, 0xcfb48e, 0xead6b6}
	RampSoil    = [5]uint32{0x26170e, 0x42291a, 0x613d26, 0x825537, 0xa4714d}
	RampSoilDry = [5]uint32{0x44311e, 0x705334, 0x9c774d, 0xc49d6b, 0xe4c493}
	RampPlaster = [5]uint32{0x5a554e, 0x8f887d, 0xc2bab0, 0xe2dcd0, 0xf6f2e8}
	RampSlate   = [5]uint32{0x181e2c, 0x2c374e, 0x475774, 0x6c809e, 0x98acc6}
	RampTimber  = [5]uint32{0x2c1a10, 0x54331e, 0x7f4f2f, 0xab7147, 0xd49a6b}
	RampWater   = [5]uint32{0x113242, 0x1e566b, 0x328094, 0x56adb8, 0x92dad8}
	RampCropG   = [5]uint32{0x1e4422, 0x387832, 0x5ea641, 0x8ecf54, 0xc4ea78}
	RampCropAu  = [5]uint32{0x543510, 0x8e611c, 0xc6902c, 0xecba44, 0xffe284}
	RampCrimson = [4]uint32{0x581820, 0x982d35, 0xd24c4a, 0xf28474}
	RampIron    = [4]uint32{0x1c212a, 0x374050, 0x5d6a80, 0x8b99b0}
	RampWarm    = [5]uint32{0x883f14, 0xd47626, 0xf8b448, 0xffe696, 0xfff9db}
	RampMistMt  = [5]uint32{0x2a394e, 0x435b73, 0x668398, 0x92aebc, 0xc4d8de}
)

// ChibiAccents are chibi teammate accent colors included in every mood palette.
var ChibiAccents = []uint32{
	0x2c4278, 0x4868ad, 0xb25138, 0xd97a5a, 0x25686d, 0x44969a, 0xc29332, 0xe6be5c,
	0xeeb996, 0xfad8bc, 0x18151d, 0x6fd38a, 0xf28749, 0xffe68a, 0xff5a48,
}

// Bayer4x4 contains 4x4 Bayer ordered dithering thresholds normalized to [0.0, 1.0).
var Bayer4x4 = [16]float32{
	0.0 / 16.0, 8.0 / 16.0, 2.0 / 16.0, 10.0 / 16.0,
	12.0 / 16.0, 4.0 / 16.0, 14.0 / 16.0, 6.0 / 16.0,
	3.0 / 16.0, 11.0 / 16.0, 1.0 / 16.0, 9.0 / 16.0,
	15.0 / 16.0, 7.0 / 16.0, 13.0 / 16.0, 5.0 / 16.0,
}

var (
	srgbByteToLinearLUT [256]float32
	linearToSRGBByteLUT [4096]uint8
	srgbToLutIdx        [256]int
)

func init() {
	for i := range 256 {
		srgbToLutIdx[i] = (i*(lutN-1) + 127) / 255
		v := float64(i) / 255.0
		if v <= 0.04045 {
			srgbByteToLinearLUT[i] = float32(v / 12.92)
		} else {
			srgbByteToLinearLUT[i] = float32(math.Pow((v+0.055)/1.055, 2.4))
		}
	}
	for i := range 4096 {
		v := float64(i) / 4095.0
		var s float64
		if v <= 0.0031308 {
			s = v * 12.92
		} else {
			s = 1.055*math.Pow(v, 1.0/2.4) - 0.055
		}
		if s < 0 {
			s = 0
		} else if s > 1 {
			s = 1
		}
		linearToSRGBByteLUT[i] = uint8(s*255.0 + 0.5)
	}
}

// SRGBByteToLinear converts an 8-bit sRGB channel to linear light using a static 256-entry LUT.
func SRGBByteToLinear(c uint8) float32 {
	return srgbByteToLinearLUT[c]
}

// LinearToSRGBByte converts a linear light channel to an 8-bit sRGB byte using a static 4096-entry LUT.
func LinearToSRGBByte(v float32) uint8 {
	if v <= 0.0 {
		return 0
	}
	if v >= 1.0 {
		return 255
	}
	return linearToSRGBByteLUT[int(v*4095.0+0.5)]
}

// HexToLinear unpacks 0xRRGGBB into linear RGB floats.
func HexToLinear(hex uint32) [3]float32 {
	return [3]float32{
		SRGBByteToLinear(uint8((hex >> 16) & 255)),
		SRGBByteToLinear(uint8((hex >> 8) & 255)),
		SRGBByteToLinear(uint8(hex & 255)),
	}
}

// LinearToHex packs linear RGB floats into 0xRRGGBB.
func LinearToHex(rgb [3]float32) uint32 {
	r := uint32(LinearToSRGBByte(rgb[0]))
	g := uint32(LinearToSRGBByte(rgb[1]))
	b := uint32(LinearToSRGBByte(rgb[2]))
	return (r << 16) | (g << 8) | b
}

// HexToSRGBBytes unpacks 0xRRGGBB into [r, g, b].
func HexToSRGBBytes(hex uint32) [3]uint8 {
	return [3]uint8{
		uint8((hex >> 16) & 255),
		uint8((hex >> 8) & 255),
		uint8(hex & 255),
	}
}

// LinearToOklab performs Björn Ottosson's Oklab transform from linear RGB.
func LinearToOklab(rgb [3]float32) [3]float32 {
	l := float32(math.Cbrt(math.Max(0.0, float64(0.41222146*rgb[0]+0.53633255*rgb[1]+0.051445995*rgb[2]))))
	m := float32(math.Cbrt(math.Max(0.0, float64(0.2119035*rgb[0]+0.6806995*rgb[1]+0.10739696*rgb[2]))))
	s := float32(math.Cbrt(math.Max(0.0, float64(0.08830246*rgb[0]+0.28171885*rgb[1]+0.6299787*rgb[2]))))
	return [3]float32{
		0.21045426*l + 0.7936178*m - 0.004072047*s,
		1.9779985*l - 2.4285922*m + 0.4505937*s,
		0.025904037*l + 0.78277177*m - 0.80867577*s,
	}
}

const (
	lutN            = 32
	maxDitherDistSq = 0.24 * 0.24
	chromaWeight    = 3.2
)

type ditherPartner struct {
	idx    uint8
	e      [3]float32
	eLenSq float32
}

// PaletteLut is a precomputed 32^3 Oklab palette-snap lookup table with ordered dither partners.
type PaletteLut struct {
	palette [][3]uint8
	cells   [][3]uint8
}

// BuildPaletteLut constructs a PaletteLut from up to 256 unique 0xRRGGBB colors.
func BuildPaletteLut(rawColors []uint32) *PaletteLut {
	unique := make([]uint32, 0, 256)
	seen := make(map[uint32]struct{}, 256)
	for _, c := range rawColors {
		c &= 0x00ffffff
		if _, ok := seen[c]; !ok && len(unique) < 256 {
			seen[c] = struct{}{}
			unique = append(unique, c)
		}
	}
	if len(unique) == 0 {
		unique = append(unique, 0x000000)
	}

	pLen := len(unique)
	palette := make([][3]uint8, pLen)
	palLab := make([][3]float32, pLen)
	for i, c := range unique {
		palette[i] = HexToSRGBBytes(c)
		palLab[i] = LinearToOklab(HexToLinear(c))
	}

	partners := make([][]ditherPartner, pLen)
	for i, a := range palLab {
		for j, b := range palLab {
			if i == j {
				continue
			}
			dl := b[0] - a[0]
			da := b[1] - a[1]
			db := b[2] - a[2]
			weightedSq := dl*dl + (da*da+db*db)*(chromaWeight*chromaWeight)
			if weightedSq <= maxDitherDistSq {
				eLenSq := dl*dl + da*da + db*db
				if eLenSq > 1e-6 {
					partners[i] = append(partners[i], ditherPartner{
						idx:    uint8(j),
						e:      [3]float32{dl, da, db},
						eLenSq: eLenSq,
					})
				}
			}
		}
	}

	cells := make([][3]uint8, lutN*lutN*lutN)
	stepScale := float32(255.0) / float32(lutN-1)
	for bi := range lutN {
		bLin := SRGBByteToLinear(uint8(math.Round(float64(float32(bi) * stepScale))))
		for gi := range lutN {
			gLin := SRGBByteToLinear(uint8(math.Round(float64(float32(gi) * stepScale))))
			for ri := range lutN {
				rLin := SRGBByteToLinear(uint8(math.Round(float64(float32(ri) * stepScale))))
				target := LinearToOklab([3]float32{rLin, gLin, bLin})

				bestIdx := 0
				bestD2 := float32(math.MaxFloat32)
				for i, pl := range palLab {
					dl := target[0] - pl[0]
					da := target[1] - pl[1]
					db := target[2] - pl[2]
					d2 := dl*dl + (da*da+db*db)*2.2
					if d2 < bestD2 {
						bestD2 = d2
						bestIdx = i
					}
				}

				a := palLab[bestIdx]
				diff := [3]float32{target[0] - a[0], target[1] - a[1], target[2] - a[2]}
				partnerIdx := uint8(bestIdx)
				var bestT float32
				bestProjD2 := bestD2
				for _, p := range partners[bestIdx] {
					t := clampF32((diff[0]*p.e[0]+diff[1]*p.e[1]+diff[2]*p.e[2])/p.eLenSq, 0.0, 0.5)
					if t < 0.06 {
						continue
					}
					rx := diff[0] - p.e[0]*t
					ry := diff[1] - p.e[1]*t
					rz := diff[2] - p.e[2]*t
					pd2 := rx*rx + (ry*ry+rz*rz)*2.2
					if pd2 < bestProjD2 {
						bestProjD2 = pd2
						partnerIdx = p.idx
						bestT = t
					}
				}

				blend := uint8(clampF32(float32(math.Round(float64(bestT*510.0))), 0.0, 255.0))
				cellIdx := (bi*lutN+gi)*lutN + ri
				cells[cellIdx] = [3]uint8{uint8(bestIdx), partnerIdx, blend}
			}
		}
	}

	return &PaletteLut{
		palette: palette,
		cells:   cells,
	}
}

// Snap snaps an sRGB triple to the palette using world-anchored 4x4 Bayer dithering.
func (l *PaletteLut) Snap(r, g, b uint8, x, y int) [3]uint8 {
	ri := srgbToLutIdx[r]
	gi := srgbToLutIdx[g]
	bi := srgbToLutIdx[b]
	cell := l.cells[(bi*lutN+gi)*lutN+ri]
	blend := cell[2]
	idx := int(cell[0])
	if blend > 18 {
		threshold := Bayer4x4[((y&3)<<2)|(x&3)]
		if float32(blend) > threshold*510.0 {
			idx = int(cell[1])
		}
	}
	return l.palette[idx]
}

// BuildMoodPaletteColors mixes base colors against directional key and warm lamp colors
// to construct palette-safe lit tones for a MoodConfig.
func BuildMoodPaletteColors(mood *MoodConfig, sunColor uint32) []uint32 {
	colors := make([]uint32, 0, 256)
	slices := [][]uint32{
		mood.Sky,
		mood.CloudTones[:],
		mood.SeaTones[:],
		RampMistMt[:],
		RampMeadow[:],
		RampLeaf[:],
		RampBamboo[:],
		RampBlossom[:],
		RampStone[:],
		RampCliff[:],
		RampPath[:],
		RampSoil[:],
		RampSoilDry[:],
		RampPlaster[:],
		RampSlate[:],
		RampTimber[:],
		RampWater[:],
		RampCropG[:],
		RampCropAu[:],
		RampCrimson[:],
		RampIron[:],
		RampWarm[:],
		ChibiAccents,
	}
	for _, sl := range slices {
		colors = append(colors, sl...)
	}

	sunLin := HexToLinear(sunColor)
	lampLin := HexToLinear(0xffbc68)
	lampMul := float32(0.45)
	if mood.LampsOn {
		lampMul = 1.55
	}
	litBases := [][]uint32{
		RampPlaster[1:4],
		RampSlate[1:4],
		RampTimber[1:4],
		RampStone[1:4],
		RampMeadow[1:4],
		RampPath[1:4],
		RampSoil[1:4],
	}

	for _, baseSlice := range litBases {
		for _, hex := range baseSlice {
			b := HexToLinear(hex)
			for step := range 3 {
				f := float32(step+1) / 3.0
				sunLit := [3]float32{
					min(b[0]*(mood.AmbientNear[0]+sunLin[0]*mood.SunIntensity*1.15*f), mood.LitClamp),
					min(b[1]*(mood.AmbientNear[1]+sunLin[1]*mood.SunIntensity*1.15*f), mood.LitClamp),
					min(b[2]*(mood.AmbientNear[2]+sunLin[2]*mood.SunIntensity*1.15*f), mood.LitClamp),
				}
				colors = append(colors, LinearToHex(sunLit))
				if mood.LampsOn && step < 2 {
					lf := float32(step+1) / 2.0
					lampLit := [3]float32{
						min(b[0]*(mood.AmbientNear[0]+lampLin[0]*lampMul*lf), mood.LitClamp),
						min(b[1]*(mood.AmbientNear[1]+lampLin[1]*lampMul*lf), mood.LitClamp),
						min(b[2]*(mood.AmbientNear[2]+lampLin[2]*lampMul*lf), mood.LitClamp),
					}
					colors = append(colors, LinearToHex(lampLit))
				}
			}
		}
	}
	return colors
}
