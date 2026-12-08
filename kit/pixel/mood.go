package pixel

// DiscSpec defines the sun or moon disc position, radius, and sRGB color.
type DiscSpec struct {
	X     int32
	Y     int32
	R     int32
	Color uint32
}

// MoodConfig holds atmospheric, lighting, and tone-mapping parameters for a TimeOfDay.
type MoodConfig struct {
	Sky             []uint32
	CloudTones      [4]uint32
	SeaTones        [4]uint32
	Haze            [3]float32
	SunAzimuthDeg   float32
	SunElevationDeg float32
	SunColor        [3]float32
	SunIntensity    float32
	AmbientNear     [3]float32
	AmbientFar      [3]float32
	GISky           [3]float32
	LampsOn         bool
	LampMul         float32
	Stars           float32
	Fireflies       float32
	Disc            DiscSpec
	LitClamp        float32
	Exposure        float32
	BloomIntensity  float32
	CloudLightDir   float32
	CrescentMoon    bool
}

// MoodForTime returns the curated atmospheric MoodConfig for tod.
func MoodForTime(tod TimeOfDay) MoodConfig {
	switch tod {
	case TimeDawn:
		return MoodConfig{
			Sky:             []uint32{0x333f63, 0x57638a, 0x8a819e, 0xc69998, 0xebb898, 0xfcdcb2, 0xfff0ce},
			CloudTones:      [4]uint32{0x6e6a88, 0xac8a8c, 0xe4b292, 0xffe6bc},
			SeaTones:        [4]uint32{0x6e6985, 0x9c828c, 0xd4a492, 0xf8d8b2},
			Haze:            HexToLinear(0xe6baa2),
			SunAzimuthDeg:   34.0,
			SunElevationDeg: 26.0,
			SunColor:        HexToLinear(0xffd09c),
			SunIntensity:    1.24,
			AmbientNear:     [3]float32{0.24, 0.21, 0.28},
			AmbientFar:      [3]float32{0.28, 0.25, 0.32},
			GISky:           [3]float32{0.20, 0.18, 0.24},
			LampsOn:         true,
			LampMul:         0.85,
			Stars:           0.14,
			Fireflies:       0.45,
			Disc:            DiscSpec{X: 66, Y: 36, R: 9, Color: 0xffe8b4},
			LitClamp:        0.98,
			Exposure:        1.04,
			BloomIntensity:  0.68,
			CloudLightDir:   -1.0,
			CrescentMoon:    false,
		}
	case TimeDusk:
		return MoodConfig{
			Sky:             []uint32{0x222242, 0x3e325c, 0x6b4266, 0xa8585e, 0xdc7b58, 0xf5ab6c, 0xfdd896},
			CloudTones:      [4]uint32{0x583654, 0x92505c, 0xda7e5c, 0xfac888},
			SeaTones:        [4]uint32{0x4c2d4b, 0x7b4456, 0xb8665a, 0xe8a472},
			Haze:            HexToLinear(0xc48272),
			SunAzimuthDeg:   162.0,
			SunElevationDeg: 18.0,
			SunColor:        HexToLinear(0xffa668),
			SunIntensity:    1.28,
			AmbientNear:     [3]float32{0.18, 0.15, 0.24},
			AmbientFar:      [3]float32{0.22, 0.18, 0.26},
			GISky:           [3]float32{0.16, 0.13, 0.20},
			LampsOn:         true,
			LampMul:         1.22,
			Stars:           0.32,
			Fireflies:       0.95,
			Disc:            DiscSpec{X: 414, Y: 48, R: 10, Color: 0xffcc7e},
			LitClamp:        0.92,
			Exposure:        1.06,
			BloomIntensity:  0.78,
			CloudLightDir:   1.0,
			CrescentMoon:    false,
		}
	case TimeNight:
		return MoodConfig{
			Sky:             []uint32{0x0a1020, 0x111c34, 0x1a2a4a, 0x243a60, 0x314e74, 0x41648a},
			CloudTones:      [4]uint32{0x1a2946, 0x263c5e, 0x38547a, 0x56769c},
			SeaTones:        [4]uint32{0x111c34, 0x1a2c4c, 0x243b62, 0x365582},
			Haze:            HexToLinear(0x243b5a),
			SunAzimuthDeg:   145.0,
			SunElevationDeg: 46.0,
			SunColor:        HexToLinear(0x8cb8ec),
			SunIntensity:    0.56,
			AmbientNear:     [3]float32{0.11, 0.14, 0.23},
			AmbientFar:      [3]float32{0.13, 0.17, 0.26},
			GISky:           [3]float32{0.09, 0.12, 0.20},
			LampsOn:         true,
			LampMul:         1.50,
			Stars:           1.0,
			Fireflies:       1.50,
			Disc:            DiscSpec{X: 406, Y: 34, R: 8, Color: 0xe8f2ff},
			LitClamp:        0.84,
			Exposure:        1.08,
			BloomIntensity:  0.95,
			CloudLightDir:   1.0,
			CrescentMoon:    true,
		}
	default: // TimeNoon
		return MoodConfig{
			Sky:             []uint32{0x588ec0, 0x76acd4, 0x98c6e2, 0xbcdced, 0xd8ebe9, 0xedf4ec, 0xf8f8ee},
			CloudTones:      [4]uint32{0xa6c7dc, 0xc9dfeb, 0xe8f1f0, 0xfafaf2},
			SeaTones:        [4]uint32{0x9bc0d6, 0xbad6e4, 0xdcebf0, 0xf6f8f0},
			Haze:            HexToLinear(0xcce2e8),
			SunAzimuthDeg:   132.0,
			SunElevationDeg: 42.0,
			SunColor:        HexToLinear(0xfff4d8),
			SunIntensity:    1.40,
			AmbientNear:     [3]float32{0.38, 0.39, 0.38},
			AmbientFar:      [3]float32{0.40, 0.42, 0.42},
			GISky:           [3]float32{0.24, 0.27, 0.30},
			LampsOn:         false,
			LampMul:         0.12,
			Stars:           0.0,
			Fireflies:       0.0,
			Disc:            DiscSpec{X: 418, Y: 30, R: 8, Color: 0xfffbe0},
			LitClamp:        1.08,
			Exposure:        1.03,
			BloomIntensity:  0.42,
			CloudLightDir:   1.0,
			CrescentMoon:    false,
		}
	}
}

// SunHex returns the canonical sRGB hex color of the sun/moon for tod.
func SunHex(tod TimeOfDay) uint32 {
	switch tod {
	case TimeDawn:
		return 0xffd09c
	case TimeDusk:
		return 0xffa668
	case TimeNight:
		return 0x8cb8ec
	default:
		return 0xfff4d8
	}
}

// BuildPaletteLut constructs the Oklab palette LUT for this mood.
func (m *MoodConfig) BuildPaletteLut(tod TimeOfDay) *PaletteLut {
	colors := BuildMoodPaletteColors(m, SunHex(tod))
	return BuildPaletteLut(colors)
}
