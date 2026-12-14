package mesh

import (
	"sync"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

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
