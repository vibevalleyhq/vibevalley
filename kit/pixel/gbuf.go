package pixel

import "math"

const (
	// ArtW is the canonical 16:9 art-pixel width of the isometric pixel courtyard.
	ArtW = 480
	// ArtH is the canonical 16:9 art-pixel height of the isometric pixel courtyard.
	ArtH = 270
	// ArtLen is the total art pixels per frame (480 * 270 = 129,600).
	ArtLen = ArtW * ArtH
	// OccCast marks a surface that casts directional shadows.
	OccCast uint8 = 1
)

// MaterialKind defines the light response class evaluated by deferred 2D lighting.
type MaterialKind uint8

const (
	MatMatte MaterialKind = iota
	MatRoof
	MatFoliage
	MatWater
	MatUnlit
)

// Brush holds the active painting parameters written into GBuffer.
type Brush struct {
	Z     float32
	NX    float32
	NY    float32
	Occ   uint8
	Emis  uint8
	Mat   MaterialKind
	ZTest bool
}

func defaultBrush() Brush {
	return Brush{
		Z:     0.5,
		NX:    0.0,
		NY:    -0.84,
		Occ:   0,
		Emis:  0,
		Mat:   MatMatte,
		ZTest: true,
	}
}

// GBuffer is a structure-of-arrays deferred 2D G-buffer at 480x270.
type GBuffer struct {
	W      int
	H      int
	Albedo []uint32
	Depth  []float32
	NX     []float32
	NY     []float32
	Occ    []uint8
	Emis   []uint8
	Mat    []MaterialKind
	AO     []uint8
	Brush  Brush
}

// NewGBuffer allocates a fresh GBuffer of dimensions w x h.
func NewGBuffer(w, h int) *GBuffer {
	n := w * h
	g := &GBuffer{
		W:      w,
		H:      h,
		Albedo: make([]uint32, n),
		Depth:  make([]float32, n),
		NX:     make([]float32, n),
		NY:     make([]float32, n),
		Occ:    make([]uint8, n),
		Emis:   make([]uint8, n),
		Mat:    make([]MaterialKind, n),
		AO:     make([]uint8, n),
		Brush:  defaultBrush(),
	}
	g.Clear()
	return g
}

// Clear resets every channel to sky defaults.
func (g *GBuffer) Clear() {
	clear(g.Albedo)
	for i := range g.Depth {
		g.Depth[i] = 1.0
	}
	clear(g.NX)
	clear(g.NY)
	clear(g.Occ)
	clear(g.Emis)
	for i := range g.Mat {
		g.Mat[i] = MatUnlit
	}
	for i := range g.AO {
		g.AO[i] = 255
	}
	g.Brush = defaultBrush()
}

// CopyFrom copies all channels from src into g.
func (g *GBuffer) CopyFrom(src *GBuffer) {
	copy(g.Albedo, src.Albedo)
	copy(g.Depth, src.Depth)
	copy(g.NX, src.NX)
	copy(g.NY, src.NY)
	copy(g.Occ, src.Occ)
	copy(g.Emis, src.Emis)
	copy(g.Mat, src.Mat)
	copy(g.AO, src.AO)
	g.Brush = src.Brush
}

// Put writes a single pixel using the active Brush with optional Z-test.
func (g *GBuffer) Put(x, y int32, color uint32) {
	if x < 0 || y < 0 {
		return
	}
	ux, uy := int(x), int(y)
	if ux >= g.W || uy >= g.H {
		return
	}
	idx := uy*g.W + ux
	if g.Brush.ZTest && g.Brush.Z > g.Depth[idx] {
		return
	}
	g.Albedo[idx] = color & 0x00ffffff
	g.Depth[idx] = g.Brush.Z
	g.NX[idx] = g.Brush.NX
	g.NY[idx] = g.Brush.NY
	g.Occ[idx] = g.Brush.Occ
	g.Emis[idx] = g.Brush.Emis
	g.Mat[idx] = g.Brush.Mat
}

// Rect fills a rectangle (x, y, w, h) using the active Brush.
func (g *GBuffer) Rect(x, y, w, h int32, color uint32) {
	for dy := int32(0); dy < h; dy++ {
		for dx := int32(0); dx < w; dx++ {
			g.Put(x+dx, y+dy, color)
		}
	}
}

// Hash2 is a deterministic 2D integer hash returning [0.0, 1.0).
func Hash2(x, y int32, seed uint32) float32 {
	h := uint32(x)*374761393 ^ uint32(y)*668265263 ^ seed*1442695041
	h = (h ^ (h >> 13)) * 1274126177
	h ^= h >> 16
	return float32(h&0x00ffffff) / 16777216.0
}

// ValueNoise computes smooth 2D value noise returning [0.0, 1.0].
func ValueNoise(x, y float32, seed uint32) float32 {
	xi := int32(math.Floor(float64(x)))
	yi := int32(math.Floor(float64(y)))
	fx := x - float32(xi)
	fy := y - float32(yi)
	u := fx * fx * (3.0 - 2.0*fx)
	v := fy * fy * (3.0 - 2.0*fy)
	a := Hash2(xi, yi, seed)
	b := Hash2(xi+1, yi, seed)
	c := Hash2(xi, yi+1, seed)
	d := Hash2(xi+1, yi+1, seed)
	top := a + (b-a)*u
	bot := c + (d-c)*u
	return top + (bot-top)*v
}

var aoOffsets = [8][2]int32{
	{-1, 0}, {1, 0}, {0, -1}, {0, 1},
	{-1, -1}, {1, -1}, {-2, -1}, {2, -1},
}

// BakeOcclusion bakes contact and crevice ambient occlusion into g.AO.
func BakeOcclusion(g *GBuffer, reach int32, contact, crevice float32) {
	w := int32(g.W)
	h := int32(g.H)
	out := make([]uint8, g.W*g.H)
	for i := range out {
		out[i] = 255
	}
	step := reach / 2
	if step < 1 {
		step = 1
	}
	for y := int32(0); y < h; y++ {
		row := int(y) * g.W
		for x := int32(0); x < w; x++ {
			idx := row + int(x)
			z := g.Depth[idx]
			if z >= 0.80 || g.Mat[idx] == MatUnlit {
				continue
			}
			nx0 := g.NX[idx]
			ny0 := g.NY[idx]
			var occSum, samples float32
			for _, off := range aoOffsets {
				sx := x + off[0]*step
				sy := y + off[1]*step
				if sx < 0 || sy < 0 || sx >= w || sy >= h {
					continue
				}
				nidx := int(sy)*g.W + int(sx)
				nz := g.Depth[nidx]
				samples += 1.0
				dz := z - nz
				if dz > 0.002 && dz < 0.06 {
					v := dz * 36.0
					if v > 1.0 {
						v = 1.0
					}
					occSum += v * contact
				} else if absF32(dz) < 0.004 {
					dot := nx0*g.NX[nidx] + ny0*g.NY[nidx]
					if dot < 0.45 {
						occSum += (0.45 - dot) * crevice
					}
				}
			}
			factor := float32(1.0)
			if samples > 0.0 {
				factor = clampF32(1.0-clampF32(occSum/samples, 0.0, 0.55), 0.45, 1.0)
			}
			out[idx] = uint8(math.Round(float64(factor * 255.0)))
		}
	}
	g.AO = out
}

func clampF32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func absF32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

func fractF32(v float32) float32 {
	return v - float32(math.Floor(float64(v)))
}

func roundI32(v float32) int32 {
	return int32(math.Round(float64(v)))
}
