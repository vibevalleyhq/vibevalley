package mesh

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// Face is a planar 3-vertex (triangle) or 4-vertex (quad) Low-Poly surface.
// Vertices are wound counter-clockwise when viewed from the front (outward normal).
type Face struct {
	V        [4]math3d.Vec3
	Count    uint8           // 3 (triangle) or 4 (quad)
	Normal   math3d.Vec3     // Precomputed unit outward normal in local space
	Color    math3d.ColorRGB // Flat-shaded base albedo
	Alpha    float32         // Opacity in (0, 1]; 0 defaults to 1.0
	Emissive float32         // Self-illumination in [0, 1] (unaffected by night darkness)
	TwoSided bool            // Disable backface culling (useful for leaves, water, canopies)
}

// Mesh is a collection of Low-Poly faces with a precomputed local-space AABB.
type Mesh struct {
	Name   string
	Faces  []Face
	Bounds math3d.AABB
}

// New creates an empty Mesh with the given name.
func New(name string) *Mesh {
	return &Mesh{
		Name:   name,
		Bounds: math3d.EmptyAABB(),
	}
}

// AddTri appends a counter-clockwise triangle with computed outward normal.
func (m *Mesh) AddTri(a, b, c math3d.Vec3, col math3d.ColorRGB) {
	m.AddTriEx(a, b, c, col, 1.0, 0.0, false)
}

// AddTriEx appends a triangle with explicit alpha, emissive, and two-sided flags.
func (m *Mesh) AddTriEx(a, b, c math3d.Vec3, col math3d.ColorRGB, alpha, emissive float32, twoSided bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Normalize()
	if alpha <= 0 {
		alpha = 1.0
	}
	m.Faces = append(m.Faces, Face{
		V:        [4]math3d.Vec3{a, b, c},
		Count:    3,
		Normal:   n,
		Color:    col,
		Alpha:    alpha,
		Emissive: emissive,
		TwoSided: twoSided,
	})
	m.Bounds.Expand(a)
	m.Bounds.Expand(b)
	m.Bounds.Expand(c)
}

// AddQuad appends a counter-clockwise planar quad with computed outward normal.
// Rendering planar quads directly avoids diagonal anti-aliasing seams and halves draw calls.
func (m *Mesh) AddQuad(a, b, c, d math3d.Vec3, col math3d.ColorRGB) {
	m.AddQuadEx(a, b, c, d, col, 1.0, 0.0, false)
}

// AddQuadEx appends a quad with explicit alpha, emissive, and two-sided flags.
func (m *Mesh) AddQuadEx(a, b, c, d math3d.Vec3, col math3d.ColorRGB, alpha, emissive float32, twoSided bool) {
	n := b.Sub(a).Cross(c.Sub(a)).Normalize()
	if alpha <= 0 {
		alpha = 1.0
	}
	m.Faces = append(m.Faces, Face{
		V:        [4]math3d.Vec3{a, b, c, d},
		Count:    4,
		Normal:   n,
		Color:    col,
		Alpha:    alpha,
		Emissive: emissive,
		TwoSided: twoSided,
	})
	m.Bounds.Expand(a)
	m.Bounds.Expand(b)
	m.Bounds.Expand(c)
	m.Bounds.Expand(d)
}

// Merge appends all faces from src transformed by tr into m.
func (m *Mesh) Merge(src *Mesh, tr math3d.Transform) {
	if src == nil || len(src.Faces) == 0 {
		return
	}
	for _, f := range src.Faces {
		out := f
		cnt := int(f.Count)
		if cnt < 3 {
			continue
		}
		for i := range cnt {
			out.V[i] = tr.Apply(f.V[i])
			m.Bounds.Expand(out.V[i])
		}
		out.Normal = out.V[1].Sub(out.V[0]).Cross(out.V[2].Sub(out.V[0])).Normalize()
		m.Faces = append(m.Faces, out)
	}
}

// Clone returns a deep copy of m.
func (m *Mesh) Clone() *Mesh {
	if m == nil {
		return nil
	}
	cp := &Mesh{
		Name:   m.Name,
		Faces:  make([]Face, len(m.Faces)),
		Bounds: m.Bounds,
	}
	copy(cp.Faces, m.Faces)
	return cp
}

// AddBox appends an axis-aligned 3D box spanning [x0..x1] x [y0..y1] x [z0..z1].
// Uses separate top/side colors for crisp Low-Poly readability.
func AddBox(m *Mesh, x0, y0, z0, x1, y1, z1 float32, topCol, sideCol math3d.ColorRGB) {
	AddBoxEx(m, x0, y0, z0, x1, y1, z1, topCol, sideCol, 1.0, 0.0)
}

// AddBoxEx appends a 3D box with explicit alpha and emissive strength.
func AddBoxEx(m *Mesh, x0, y0, z0, x1, y1, z1 float32, topCol, sideCol math3d.ColorRGB, alpha, emissive float32) {
	// Top (+Y)
	m.AddQuadEx(
		math3d.V3(x0, y1, z0),
		math3d.V3(x0, y1, z1),
		math3d.V3(x1, y1, z1),
		math3d.V3(x1, y1, z0),
		topCol, alpha, emissive, false,
	)
	// Front-right (+X)
	m.AddQuadEx(
		math3d.V3(x1, y0, z0),
		math3d.V3(x1, y1, z0),
		math3d.V3(x1, y1, z1),
		math3d.V3(x1, y0, z1),
		sideCol, alpha, emissive, false,
	)
	// Front-left (+Z)
	m.AddQuadEx(
		math3d.V3(x0, y0, z1),
		math3d.V3(x1, y0, z1),
		math3d.V3(x1, y1, z1),
		math3d.V3(x0, y1, z1),
		sideCol, alpha, emissive, false,
	)
	// Back-left (-X)
	m.AddQuadEx(
		math3d.V3(x0, y0, z1),
		math3d.V3(x0, y1, z1),
		math3d.V3(x0, y1, z0),
		math3d.V3(x0, y0, z0),
		sideCol, alpha, emissive, false,
	)
	// Back-right (-Z)
	m.AddQuadEx(
		math3d.V3(x1, y0, z0),
		math3d.V3(x0, y0, z0),
		math3d.V3(x0, y1, z0),
		math3d.V3(x1, y1, z0),
		sideCol, alpha, emissive, false,
	)
}

// AddPyramid appends a 4-sided pyramid centered at (cx, baseY, cz) with base radius r and height h.
func AddPyramid(m *Mesh, cx, baseY, cz, rx, rz, h float32, col math3d.ColorRGB) {
	apex := math3d.V3(cx, baseY+h, cz)
	p0 := math3d.V3(cx-rx, baseY, cz-rz)
	p1 := math3d.V3(cx-rx, baseY, cz+rz)
	p2 := math3d.V3(cx+rx, baseY, cz+rz)
	p3 := math3d.V3(cx+rx, baseY, cz-rz)
	m.AddTri(p0, p1, apex, col)
	m.AddTri(p1, p2, apex, col)
	m.AddTri(p2, p3, apex, col)
	m.AddTri(p3, p0, apex, col)
}

// AddGableRoof appends a traditional Jiangnan pitched gable roof running along Z
// (ridge along X=midX, eaves at x0 and x1, spanning z0..z1, rising from eaveY to ridgeY).
func AddGableRoof(m *Mesh, x0, z0, x1, z1, eaveY, ridgeY float32, roofCol, gableCol math3d.ColorRGB) {
	midX := 0.5 * (x0 + x1)
	// Left slope (-X facing)
	m.AddQuad(
		math3d.V3(x0, eaveY, z0),
		math3d.V3(x0, eaveY, z1),
		math3d.V3(midX, ridgeY, z1),
		math3d.V3(midX, ridgeY, z0),
		roofCol,
	)
	// Right slope (+X facing)
	m.AddQuad(
		math3d.V3(midX, ridgeY, z0),
		math3d.V3(midX, ridgeY, z1),
		math3d.V3(x1, eaveY, z1),
		math3d.V3(x1, eaveY, z0),
		roofCol,
	)
	// Front gable (+Z facing)
	m.AddTri(
		math3d.V3(x0, eaveY, z1),
		math3d.V3(x1, eaveY, z1),
		math3d.V3(midX, ridgeY, z1),
		gableCol,
	)
	// Back gable (-Z facing)
	m.AddTri(
		math3d.V3(x1, eaveY, z0),
		math3d.V3(x0, eaveY, z0),
		math3d.V3(midX, ridgeY, z0),
		gableCol,
	)
}

// AddCylinder appends a faceted vertical cylinder (Low-Poly prism) with `sides` faces.
func AddCylinder(m *Mesh, cx, y0, cz, rBottom, rTop, h float32, sides int, topCol, sideCol math3d.ColorRGB) {
	if sides < 3 {
		sides = 6
	}
	y1 := y0 + h
	step := 2.0 * math.Pi / float64(sides)
	topCenter := math3d.V3(cx, y1, cz)
	for i := 0; i < sides; i++ {
		a0 := float64(i) * step
		a1 := float64(i+1) * step
		c0, s0 := float32(math.Cos(a0)), float32(math.Sin(a0))
		c1, s1 := float32(math.Cos(a1)), float32(math.Sin(a1))

		b0 := math3d.V3(cx+c0*rBottom, y0, cz+s0*rBottom)
		b1 := math3d.V3(cx+c1*rBottom, y0, cz+s1*rBottom)
		t0 := math3d.V3(cx+c0*rTop, y1, cz+s0*rTop)
		t1 := math3d.V3(cx+c1*rTop, y1, cz+s1*rTop)

		m.AddQuad(b0, t0, t1, b1, sideCol)
		if rTop > 1e-4 {
			m.AddTri(topCenter, t1, t0, topCol)
		}
	}
}

// AddOctahedron appends a crisp Low-Poly diamond/foliage cluster centered at (cx, cy, cz).
func AddOctahedron(m *Mesh, cx, cy, cz, rx, ry, rz float32, col math3d.ColorRGB) {
	top := math3d.V3(cx, cy+ry, cz)
	bot := math3d.V3(cx, cy-ry, cz)
	p0 := math3d.V3(cx+rx, cy, cz)
	p1 := math3d.V3(cx, cy, cz+rz)
	p2 := math3d.V3(cx-rx, cy, cz)
	p3 := math3d.V3(cx, cy, cz-rz)

	// Upper 4 faces
	m.AddTri(p0, top, p1, col)
	m.AddTri(p1, top, p2, col)
	m.AddTri(p2, top, p3, col)
	m.AddTri(p3, top, p0, col)
	// Lower 4 faces
	m.AddTri(p1, bot, p0, col)
	m.AddTri(p2, bot, p1, col)
	m.AddTri(p3, bot, p2, col)
	m.AddTri(p0, bot, p3, col)
}

// DefaultOBJPalette maps common Low-Poly material names to Jiangnan palette colors.
var DefaultOBJPalette = map[string]math3d.ColorRGB{
	"default":   math3d.HexRGB(0xD8D2C5),
	"stone":     math3d.HexRGB(0xB8B5AC),
	"wall":      math3d.HexRGB(0xF2EFE6),
	"roof":      math3d.HexRGB(0x454B57),
	"wood":      math3d.HexRGB(0x8C5E3C),
	"soil":      math3d.HexRGB(0x70533C),
	"soil_dry":  math3d.HexRGB(0xB9995A),
	"grass":     math3d.HexRGB(0x7DA36B),
	"leaf":      math3d.HexRGB(0x5F9657),
	"gold":      math3d.HexRGB(0xE8B949),
	"water":     math3d.HexRGB(0x5CA4B0),
	"rack":      math3d.HexRGB(0x363D4A),
	"led_cyan":  math3d.HexRGB(0x58D6E8),
	"led_green": math3d.HexRGB(0x63D67B),
	"led_amber": math3d.HexRGB(0xF5B94C),
	"led_red":   math3d.HexRGB(0xE05A4F),
}

// ParseOBJ parses a Wavefront .obj stream into a flat-shaded Low-Poly Mesh.
// Supports `v x y z`, `usemtl name`, and `f` faces with 3, 4, or N vertices
// (convex N-gons with N > 4 are fan-triangulated; quads are kept planar).
// If palette is nil, DefaultOBJPalette is used.
func ParseOBJ(name string, r io.Reader, palette map[string]math3d.ColorRGB) (*Mesh, error) {
	if palette == nil {
		palette = DefaultOBJPalette
	}
	m := New(name)
	var verts []math3d.Vec3
	curColor := palette["default"]
	if curColor == (math3d.ColorRGB{}) {
		curColor = math3d.HexRGB(0xD8D2C5)
	}
	curEmissive := float32(0.0)

	scanner := bufio.NewScanner(r)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 {
			continue
		}
		switch fields[0] {
		case "v":
			if len(fields) < 4 {
				return nil, fmt.Errorf("obj %s:%d: vertex requires 3 coords", name, lineNo)
			}
			x, err1 := strconv.ParseFloat(fields[1], 32)
			y, err2 := strconv.ParseFloat(fields[2], 32)
			z, err3 := strconv.ParseFloat(fields[3], 32)
			if err1 != nil || err2 != nil || err3 != nil {
				return nil, fmt.Errorf("obj %s:%d: invalid vertex float", name, lineNo)
			}
			verts = append(verts, math3d.V3(float32(x), float32(y), float32(z)))

		case "usemtl":
			if len(fields) >= 2 {
				mat := strings.ToLower(fields[1])
				if c, ok := palette[mat]; ok {
					curColor = c
				}
				if strings.HasPrefix(mat, "led_") || strings.Contains(mat, "glow") {
					curEmissive = 0.85
				} else {
					curEmissive = 0.0
				}
			}

		case "f":
			if len(fields) < 4 {
				continue
			}
			idx := make([]int, 0, len(fields)-1)
			for _, tok := range fields[1:] {
				vStr, _, _ := strings.Cut(tok, "/")
				raw, err := strconv.Atoi(vStr)
				if err != nil {
					return nil, fmt.Errorf("obj %s:%d: invalid face index %q", name, lineNo, tok)
				}
				var vi int
				if raw > 0 {
					vi = raw - 1
				} else {
					vi = len(verts) + raw
				}
				if vi < 0 || vi >= len(verts) {
					return nil, fmt.Errorf("obj %s:%d: vertex index %d out of range [0,%d)", name, lineNo, vi, len(verts))
				}
				idx = append(idx, vi)
			}
			switch len(idx) {
			case 3:
				m.AddTriEx(verts[idx[0]], verts[idx[1]], verts[idx[2]], curColor, 1.0, curEmissive, false)
			case 4:
				m.AddQuadEx(verts[idx[0]], verts[idx[1]], verts[idx[2]], verts[idx[3]], curColor, 1.0, curEmissive, false)
			default:
				// Fan triangulate N-gons.
				for i := 1; i+1 < len(idx); i++ {
					m.AddTriEx(verts[idx[0]], verts[idx[i]], verts[idx[i+1]], curColor, 1.0, curEmissive, false)
				}
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("obj %s: scan error: %w", name, err)
	}
	return m, nil
}

// LoadOBJFile loads a Wavefront .obj file from disk into a Mesh.
func LoadOBJFile(path string, palette map[string]math3d.ColorRGB) (*Mesh, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return ParseOBJ(path, f, palette)
}

// Library caches procedural Low-Poly meshes for the Jiangnan Cyber Server-Room courtyard
// so frames never re-allocate static geometry.
type Library struct {
	mu sync.RWMutex

	StudyBuilding           *Mesh
	WorkshopBuilding        *Mesh
	ArchBridge, BridgeRails *Mesh
	Well, ProduceCart       *Mesh
	Parcel, Book            *Mesh
	Terminal                *Mesh
	WateringCan             *Mesh
	Teacup                  *Mesh
	BeanTrellis             *Mesh
	PlotServerBase          *Mesh
	PlotSoilHealthy         *Mesh
	PlotSoilDry             *Mesh
	PlotSoilBroken          *Mesh
	Decorations             map[string]*Mesh
	Crops                   map[string]*Mesh
	helpers                 map[helperPartKey]*HelperMeshParts
}

type helperPartKey struct {
	coat   math3d.ColorRGB
	accent math3d.ColorRGB
	hair   math3d.ColorRGB
	hasHat bool
}

// HelperMeshParts holds immutable rigid meshes in the helper's bind pose.
type HelperMeshParts struct {
	Body, Head, Eyes        *Mesh
	Sleeve, Cuff, Leg, Boot *Mesh
}

// HelperParts returns cached reusable mesh parts for a chibi helper color scheme.
func (l *Library) HelperParts(coat, accent, hair math3d.ColorRGB, hasHat bool) *HelperMeshParts {
	key := helperPartKey{coat: coat, accent: accent, hair: hair, hasHat: hasHat}
	l.mu.RLock()
	if p, ok := l.helpers[key]; ok {
		l.mu.RUnlock()
		return p
	}
	l.mu.RUnlock()

	parts := buildHelperParts(key)
	l.mu.Lock()
	if l.helpers == nil {
		l.helpers = make(map[helperPartKey]*HelperMeshParts)
	}
	l.helpers[key] = parts
	l.mu.Unlock()
	return parts
}

var (
	defaultLibOnce sync.Once
	defaultLib     *Library
)

// DefaultLibrary returns the singleton cached Low-Poly Jiangnan asset kit.
func DefaultLibrary() *Library {
	defaultLibOnce.Do(func() {
		defaultLib = buildDefaultLibrary()
	})
	return defaultLib
}

func buildDefaultLibrary() *Library {
	lib := &Library{
		StudyBuilding:    BuildMatouStudy(),
		WorkshopBuilding: BuildTimberWorkshop(),
		ArchBridge:       BuildStoneArchBridge(),
		BridgeRails:      buildBridgeRails(),
		Well:             BuildWell(),
		ProduceCart:      BuildProduceCart(),
		Parcel:           buildParcel(),
		Book:             buildBook(),
		Terminal:         buildTerminal(),
		WateringCan:      buildWateringCan(),
		Teacup:           buildTeacup(),
		BeanTrellis:      BuildBeanTrellis(),
		PlotServerBase:   BuildPlotServerBase(),
		PlotSoilHealthy:  BuildPlotSoil(math3d.HexRGB(0x70533C)),
		PlotSoilDry:      BuildPlotSoil(math3d.HexRGB(0xB8985C)),
		PlotSoilBroken:   BuildPlotSoil(math3d.HexRGB(0x453C38)),
		Decorations:      make(map[string]*Mesh),
		Crops:            make(map[string]*Mesh),
		helpers:          make(map[helperPartKey]*HelperMeshParts),
	}

	// Courtyard decorations
	lib.Decorations["lantern"] = BuildStoneLantern()
	lib.Decorations["bench"] = buildBench()
	lib.Decorations["lantern-stone"] = lib.Decorations["lantern"]
	lib.Decorations["p_lantern"] = lib.Decorations["lantern"]
	lib.Decorations["bamboo"] = BuildBambooGrove()
	lib.Decorations["p_bamboo"] = lib.Decorations["bamboo"]
	lib.Decorations["willow"] = BuildWeepingWillow()
	lib.Decorations["p_willow"] = lib.Decorations["willow"]
	lib.Decorations["pavilion"] = BuildTeaPavilion()
	lib.Decorations["tea-pavilion"] = lib.Decorations["pavilion"]
	lib.Decorations["flower"] = BuildFlowerBush()
	lib.Decorations["p_flower_bush"] = lib.Decorations["flower"]
	lib.Decorations["rockery"] = BuildRockery()
	lib.Decorations["p_terrace_hill"] = lib.Decorations["rockery"]
	lib.Decorations["boat"] = BuildWupengBoat()
	lib.Decorations["p_boat"] = lib.Decorations["boat"]

	// Multi-stage & multi-language crops
	for _, stage := range []string{"seeding", "sprout", "growing", "flowering", "waiting", "weedy", "broken", "harvested"} {
		for _, species := range []string{"go", "python", "js", "rust", "cpp"} {
			lib.Crops[stage+":"+species] = BuildCropMesh(stage, species)
		}
	}
	return lib
}

// Decoration returns a cached decoration mesh, falling back to Stone Lantern.
func (l *Library) Decoration(asset string) *Mesh {
	l.mu.RLock()
	m := l.Decorations[asset]
	l.mu.RUnlock()
	if m != nil {
		return m
	}
	return l.Decorations["lantern"]
}

// Crop returns a cached Low-Poly crop mesh for (stage, species).
func (l *Library) Crop(stage, species string) *Mesh {
	if species == "" {
		species = "go"
	}
	l.mu.RLock()
	m := l.Crops[stage+":"+species]
	l.mu.RUnlock()
	if m != nil {
		return m
	}
	return l.Crops["growing:go"]
}

// BuildTeaPavilion builds a compact octagonal-feel Jiangnan tea pavilion (竹林茶亭).
func BuildTeaPavilion() *Mesh {
	m := New("tea_pavilion")
	stone := math3d.HexRGB(0xCCC7BC)
	wood := math3d.HexRGB(0x8A5B3A)
	roof := math3d.HexRGB(0x454D5A)
	AddBox(m, -0.75, 0, -0.75, 0.75, 0.16, 0.75, stone, stone.Mul(0.85))
	for _, sx := range []float32{-0.58, 0.58} {
		for _, sz := range []float32{-0.58, 0.58} {
			AddBox(m, sx-0.06, 0.16, sz-0.06, sx+0.06, 1.18, sz+0.06, wood, wood.Mul(0.85))
		}
	}
	AddPyramid(m, 0, 1.15, 0, 0.92, 0.92, 0.55, roof)
	return m
}

// BuildFlowerBush builds a blooming Low-Poly peony/osmanthus shrub.
func BuildFlowerBush() *Mesh {
	m := New("flower_bush")
	bush := math3d.HexRGB(0x5A9252)
	petal := math3d.HexRGB(0xEC8296)
	AddOctahedron(m, 0, 0.30, 0, 0.38, 0.30, 0.38, bush)
	for _, off := range [][3]float32{{-0.16, 0.46, 0.12}, {0.18, 0.42, -0.10}, {0.0, 0.54, -0.15}} {
		AddBox(m, off[0]-0.07, off[1]-0.06, off[2]-0.07, off[0]+0.07, off[1]+0.06, off[2]+0.07, petal, petal)
	}
	return m
}
