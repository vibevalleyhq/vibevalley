package mesh

import (
	"math"
	"sync"

	"vibevalley.dev/vibevalley/gui/engine/math3d"
)

// Library caches procedural Low-Poly meshes for the Jiangnan Cyber Server-Room courtyard
// so frames never re-allocate static geometry.
type Library struct {
	mu sync.RWMutex

	StudyBuilding    *Mesh
	WorkshopBuilding *Mesh
	ArchBridge       *Mesh
	PlotServerBase   *Mesh
	PlotSoilHealthy  *Mesh
	PlotSoilDry      *Mesh
	PlotSoilBroken   *Mesh
	Decorations map[string]*Mesh
	Crops       map[string]*Mesh
	helpers     map[helperPartKey]*HelperMeshParts
}

type helperPartKey struct {
	coat   math3d.ColorRGB
	accent math3d.ColorRGB
	hair   math3d.ColorRGB
	hasHat bool
}

// HelperMeshParts holds cached static torso/head and swing-paired limb meshes so
// frames animate chibi helpers via transforms with 0 heap allocations.
type HelperMeshParts struct {
	Body     *Mesh
	LimbPos  *Mesh // left leg + right arm (+swing Z)
	LimbNeg  *Mesh // right leg + left arm (-swing Z)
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

	pants := math3d.HexRGB(0x283040)
	skin := math3d.HexRGB(0xF2C29E)
	hatCol := math3d.HexRGB(0xD8B46C)

	body := New("helper_body")
	AddBox(body, -0.18, 0.26, -0.12, 0.18, 0.66, 0.12, coat, coat.Mul(0.88))
	AddBox(body, -0.19, 0.56, -0.13, 0.19, 0.65, 0.13, accent, accent)
	AddBox(body, -0.17, 0.66, -0.16, 0.17, 1.00, 0.16, skin, skin.Mul(0.95))
	AddBox(body, -0.18, 0.90, -0.18, 0.18, 1.04, 0.14, hair, hair)
	if hasHat {
		AddPyramid(body, 0, 1.02, 0, 0.34, 0.34, 0.22, hatCol)
	}

	limbPos := New("helper_limb_pos")
	AddBox(limbPos, -0.14, 0.0, -0.07, -0.02, 0.28, 0.07, pants, pants)
	AddBox(limbPos, 0.18, 0.34, -0.06, 0.26, 0.62, 0.06, coat, coat.Mul(0.85))

	limbNeg := New("helper_limb_neg")
	AddBox(limbNeg, 0.02, 0.0, -0.07, 0.14, 0.28, 0.07, pants, pants)
	AddBox(limbNeg, -0.26, 0.34, -0.06, -0.18, 0.62, 0.06, coat, coat.Mul(0.85))

	parts := &HelperMeshParts{Body: body, LimbPos: limbPos, LimbNeg: limbNeg}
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
	for _, stage := range []string{"seeding", "growing", "flowering", "waiting", "weedy", "broken", "harvested"} {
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

// BuildMatouStudy builds the Jiangnan Matou-Wall Server Study (马头墙机房书屋)
// with white plaster walls, stepped horse-head gables, dark tile roof, warm glowing windows,
// and an interior-veranda 3D server rack with blinking cyan/emerald LEDs.
// Footprint centered around local (0, 0, 0), approx 3.4 x 2.6.
func BuildMatouStudy() *Mesh {
	m := New("matou_study")
	stone := math3d.HexRGB(0xB6B2A8)
	wall := math3d.HexRGB(0xF3F0E8)
	wallShade := math3d.HexRGB(0xE5E0D5)
	roof := math3d.HexRGB(0x424956)
	roofCap := math3d.HexRGB(0x323843)
	wood := math3d.HexRGB(0x8A5D3B)
	windowGlow := math3d.HexRGB(0xF6C76B)
	rack := math3d.HexRGB(0x2F3643)
	ledCyan := math3d.HexRGB(0x52D6EB)
	ledGreen := math3d.HexRGB(0x5FE081)

	// Bluestone plinth
	AddBox(m, -1.75, 0.0, -1.35, 1.75, 0.22, 1.35, stone, math3d.HexRGB(0x9A968E))
	// Main whitewashed body
	AddBox(m, -1.45, 0.22, -1.05, 1.45, 1.75, 0.95, wall, wallShade)
	// Pitched Jiangnan tile roof
	AddGableRoof(m, -1.62, -1.18, 1.62, 1.08, 1.72, 2.52, roof, wall)
	// Ridge beam
	AddBox(m, -0.08, 2.48, -1.20, 0.08, 2.60, 1.10, roofCap, roofCap)

	// Stepped Matou-wall (马头墙) firewalls on front (+Z) and back (-Z) gables
	for _, zPos := range []float32{0.96, -1.08} {
		z0, z1 := zPos, zPos+0.12
		// Lower wing steps
		AddBox(m, -1.56, 0.22, z0, -0.95, 2.08, z1, wall, wallShade)
		AddBox(m, -1.62, 2.08, z0-0.03, -0.92, 2.18, z1+0.03, roofCap, roofCap)
		AddBox(m, 0.95, 0.22, z0, 1.56, 2.08, z1, wall, wallShade)
		AddBox(m, 0.92, 2.08, z0-0.03, 1.62, 2.18, z1+0.03, roofCap, roofCap)
		// Mid steps
		AddBox(m, -0.98, 1.70, z0, -0.40, 2.42, z1, wall, wallShade)
		AddBox(m, -1.02, 2.42, z0-0.03, -0.36, 2.52, z1+0.03, roofCap, roofCap)
		AddBox(m, 0.40, 1.70, z0, 0.98, 2.42, z1, wall, wallShade)
		AddBox(m, 0.36, 2.42, z0-0.03, 1.02, 2.52, z1+0.03, roofCap, roofCap)
		// Crown step
		AddBox(m, -0.44, 2.15, z0, 0.44, 2.75, z1, wall, wallShade)
		AddBox(m, -0.48, 2.75, z0-0.03, 0.48, 2.86, z1+0.03, roofCap, roofCap)
	}

	// Timber doorway on +Z facade + warm lattice windows
	AddBox(m, -0.42, 0.22, 0.96, 0.42, 1.25, 1.06, wood, math3d.HexRGB(0x6E482D))
	AddBoxEx(m, -0.30, 0.32, 1.05, 0.30, 1.12, 1.10, windowGlow, windowGlow, 1.0, 0.72)
	// Side window on +X facing canal
	AddBox(m, 1.44, 0.78, -0.45, 1.51, 1.38, 0.45, wood, wood)
	AddBoxEx(m, 1.48, 0.85, -0.36, 1.54, 1.31, 0.36, windowGlow, windowGlow, 1.0, 0.78)

	// Veranda 3D Server Cabinet standing beside the Study entrance (+X corner)
	AddBox(m, 1.52, 0.22, 0.55, 2.02, 1.38, 1.05, rack, math3d.HexRGB(0x232833))
	AddBoxEx(m, 1.58, 1.18, 1.04, 1.74, 1.26, 1.08, ledCyan, ledCyan, 1.0, 0.95)
	AddBoxEx(m, 1.78, 1.18, 1.04, 1.94, 1.26, 1.08, ledGreen, ledGreen, 1.0, 0.95)
	AddBoxEx(m, 1.58, 0.94, 1.04, 1.94, 1.00, 1.08, ledCyan, ledCyan, 1.0, 0.85)
	AddBoxEx(m, 1.58, 0.72, 1.04, 1.82, 0.78, 1.08, ledGreen, ledGreen, 1.0, 0.85)

	return m
}

// BuildTimberWorkshop builds the Jiangnan Timber Coding Workshop (木构工坊)
// with open timber columns, sloped tile roof, coding desk with glowing dual monitors,
// and a mini server tower.
func BuildTimberWorkshop() *Mesh {
	m := New("timber_workshop")
	stone := math3d.HexRGB(0xB6B2A8)
	wood := math3d.HexRGB(0x8D5E3C)
	woodDark := math3d.HexRGB(0x684329)
	wall := math3d.HexRGB(0xEFECE3)
	roof := math3d.HexRGB(0x47505E)
	desk := math3d.HexRGB(0xB88B58)
	screen := math3d.HexRGB(0x63D4EA)
	rack := math3d.HexRGB(0x313845)
	ledAmber := math3d.HexRGB(0xF5B94C)

	// Foundation
	AddBox(m, -1.65, 0.0, -1.30, 1.65, 0.20, 1.30, stone, math3d.HexRGB(0x98948B))
	// Rear enclosed workshop wall + side screen
	AddBox(m, -1.40, 0.20, -1.05, 1.40, 1.65, -0.35, wall, math3d.HexRGB(0xDFDAD0))
	// Front timber veranda columns
	for _, cx := range []float32{-1.32, 0.0, 1.32} {
		AddBox(m, cx-0.09, 0.20, 0.90, cx+0.09, 1.68, 1.08, wood, woodDark)
	}
	// Side beams
	AddBox(m, -1.40, 1.56, -1.05, 1.40, 1.72, 1.08, wood, woodDark)
	// Pitched roof
	AddGableRoof(m, -1.62, -1.20, 1.62, 1.24, 1.68, 2.45, roof, wood)
	// Radio / telemetry antenna mast on roof corner
	AddCylinder(m, 1.15, 1.85, -0.75, 0.04, 0.025, 1.20, 6, rack, rack)
	AddBoxEx(m, 1.08, 2.98, -0.82, 1.22, 3.12, -0.68, ledAmber, ledAmber, 1.0, 0.95)

	// Coding workbench inside the open veranda
	AddBox(m, -0.95, 0.20, 0.05, 0.55, 0.72, 0.65, desk, woodDark)
	// Dual glowing code monitors
	AddBox(m, -0.78, 0.72, 0.16, -0.22, 1.12, 0.24, rack, rack)
	AddBoxEx(m, -0.74, 0.76, 0.23, -0.26, 1.08, 0.27, screen, screen, 1.0, 0.90)
	AddBox(m, -0.12, 0.72, 0.16, 0.42, 1.12, 0.24, rack, rack)
	AddBoxEx(m, -0.08, 0.76, 0.23, 0.38, 1.08, 0.27, math3d.HexRGB(0x7AE59A), math3d.HexRGB(0x7AE59A), 1.0, 0.90)

	// Mini server tower beside desk
	AddBox(m, 0.78, 0.20, 0.08, 1.18, 1.12, 0.58, rack, math3d.HexRGB(0x252A36))
	AddBoxEx(m, 0.85, 0.92, 0.57, 1.11, 0.98, 0.60, screen, screen, 1.0, 0.92)
	AddBoxEx(m, 0.85, 0.76, 0.57, 1.05, 0.82, 0.60, ledAmber, ledAmber, 1.0, 0.92)

	return m
}

// BuildStoneArchBridge builds a stepped Jiangnan Stone Arch Bridge (石拱桥)
// spanning along the X axis across the central water-cooling canal (width 3.2, depth 2.1).
func BuildStoneArchBridge() *Mesh {
	m := New("stone_arch_bridge")
	topStone := math3d.HexRGB(0xDDD9CE)
	sideStone := math3d.HexRGB(0xABA79E)
	railStone := math3d.HexRGB(0xCFCBC0)
	railSide := math3d.HexRGB(0x9C988F)

	// 7 stepped arch segments spanning X from -1.75 to +1.75
	const segs = 7
	xStart := float32(-1.75)
	segW := float32(3.50) / float32(segs)
	for i := range segs {
		x0 := xStart + float32(i)*segW
		x1 := x0 + segW
		mid := 0.5 * (x0 + x1)
		norm := mid / 1.75 // [-1, 1]
		archH := float32(0.58) * (1.0 - norm*norm)
		deckTop := 0.24 + archH
		deckBot := deckTop - 0.24
		if i == 0 || i == segs-1 {
			deckBot = -0.15 // abutments enter canal banks
		}
		// Bridge deck segment
		AddBox(m, x0, deckBot, -0.92, x1, deckTop, 0.92, topStone, sideStone)
		// Front & back stone parapets
		AddBox(m, x0, deckTop, -0.96, x1, deckTop+0.28, -0.80, railStone, railSide)
		AddBox(m, x0, deckTop, 0.80, x1, deckTop+0.28, 0.96, railStone, railSide)
		// Carved bollards at ends and crown
		if i == 0 || i == segs/2 || i == segs-1 {
			bx := mid
			for _, bz := range []float32{-0.88, 0.88} {
				AddBox(m, bx-0.09, deckTop+0.28, bz-0.09, bx+0.09, deckTop+0.44, bz+0.09, topStone, railSide)
			}
		}
	}
	return m
}

// BuildPlotServerBase builds a 1.8 x 1.8 cyber-farm plot frame with timber curb
// and a corner mini server-telemetry post.
func BuildPlotServerBase() *Mesh {
	m := New("plot_server_base")
	curbTop := math3d.HexRGB(0x9B7047)
	curbSide := math3d.HexRGB(0x755131)
	rack := math3d.HexRGB(0x363E4D)
	led := math3d.HexRGB(0x52D6EB)

	// Outer raised bed frame
	AddBox(m, -0.88, 0.0, -0.88, 0.88, 0.16, 0.88, curbTop, curbSide)
	// Corner telemetry post (back-left)
	AddBox(m, -0.86, 0.16, -0.86, -0.68, 0.56, -0.68, rack, math3d.HexRGB(0x272D38))
	AddBoxEx(m, -0.84, 0.44, -0.69, -0.70, 0.50, -0.66, led, led, 1.0, 0.9)
	return m
}

// BuildPlotSoil builds the inner soil slab for a farm plot in the given color.
func BuildPlotSoil(col math3d.ColorRGB) *Mesh {
	m := New("plot_soil")
	AddBox(m, -0.74, 0.12, -0.74, 0.74, 0.21, 0.74, col, col.Mul(0.82))
	return m
}

// BuildCropMesh creates a Low-Poly crop mesh reflecting both lifecycle stage and language species.
func BuildCropMesh(stage, species string) *Mesh {
	m := New("crop_" + stage + "_" + species)

	leafCol := math3d.HexRGB(0x5CA156)
	accentCol := math3d.HexRGB(0xF0C24D)
	switch species {
	case "python":
		leafCol = math3d.HexRGB(0x479678)
		accentCol = math3d.HexRGB(0xF2CA52)
	case "js":
		leafCol = math3d.HexRGB(0x75A848)
		accentCol = math3d.HexRGB(0xF7D754)
	case "rust":
		leafCol = math3d.HexRGB(0x5C8F59)
		accentCol = math3d.HexRGB(0xDC7440)
	case "cpp":
		leafCol = math3d.HexRGB(0x4E8E9E)
		accentCol = math3d.HexRGB(0x78C8E8)
	default: // go
		leafCol = math3d.HexRGB(0x58A164)
		accentCol = math3d.HexRGB(0x5BD2E6)
	}

	switch stage {
	case "seeding":
		mound := math3d.HexRGB(0x614631)
		sprout := math3d.HexRGB(0x88C864)
		for _, off := range [][2]float32{{-0.32, -0.24}, {0.26, -0.18}, {-0.08, 0.28}} {
			AddPyramid(m, off[0], 0.20, off[1], 0.16, 0.16, 0.10, mound)
			AddBox(m, off[0]-0.03, 0.28, off[1]-0.03, off[0]+0.03, 0.44, off[1]+0.03, sprout, sprout)
			AddOctahedron(m, off[0]+0.06, 0.45, off[1], 0.09, 0.05, 0.06, sprout)
		}

	case "growing":
		stem := math3d.HexRGB(0x4E8248)
		for i, off := range [][2]float32{{-0.34, -0.28}, {0.30, -0.22}, {-0.26, 0.28}, {0.32, 0.26}} {
			h := float32(0.55) + float32(i%2)*0.14
			AddCylinder(m, off[0], 0.20, off[1], 0.05, 0.035, h, 5, stem, stem)
			AddOctahedron(m, off[0], 0.20+h, off[1], 0.22, 0.18, 0.22, leafCol)
			if i == 0 || i == 3 {
				AddOctahedron(m, off[0]+0.10, 0.26+h, off[1]+0.06, 0.10, 0.10, 0.10, accentCol)
			}
		}

	case "flowering":
		stem := math3d.HexRGB(0x4E8248)
		blossom := math3d.HexRGB(0xF6C752)
		for _, off := range [][2]float32{{-0.35, -0.30}, {0.34, -0.28}, {-0.30, 0.30}, {0.32, 0.30}, {0.0, 0.0}} {
			AddCylinder(m, off[0], 0.20, off[1], 0.05, 0.04, 0.72, 5, stem, stem)
			AddOctahedron(m, off[0], 0.68, off[1], 0.22, 0.16, 0.22, leafCol)
			AddBoxEx(m, off[0]-0.11, 0.86, off[1]-0.11, off[0]+0.11, 1.06, off[1]+0.11, blossom, accentCol, 1.0, 0.45)
		}

	case "waiting":
		// Blocked / dry drooping ochre stalks + amber alert crystal
		dry := math3d.HexRGB(0xC9A557)
		alert := math3d.HexRGB(0xF0A43E)
		for _, off := range [][2]float32{{-0.32, -0.20}, {0.28, 0.22}, {-0.15, 0.30}} {
			AddBox(m, off[0]-0.04, 0.20, off[1]-0.04, off[0]+0.04, 0.56, off[1]+0.04, dry, dry.Mul(0.85))
			AddOctahedron(m, off[0]+0.08, 0.52, off[1], 0.14, 0.09, 0.14, dry)
		}
		AddOctahedron(m, 0, 0.92, 0, 0.12, 0.20, 0.12, alert)

	case "weedy":
		// Changes requested: spiky dark olive weeds
		weed := math3d.HexRGB(0x5A6E3E)
		for _, off := range [][2]float32{{-0.40, -0.32}, {0.36, -0.25}, {0.0, 0.05}, {-0.32, 0.34}, {0.34, 0.34}} {
			AddPyramid(m, off[0], 0.20, off[1], 0.18, 0.18, 0.46, weed)
		}

	case "broken":
		// Failed: charred dark stalks + crimson Low-Poly bug beetles
		charred := math3d.HexRGB(0x3B3432)
		bug := math3d.HexRGB(0xD94E45)
		for _, off := range [][2]float32{{-0.28, -0.22}, {0.26, 0.20}} {
			AddBox(m, off[0]-0.04, 0.20, off[1]-0.04, off[0]+0.04, 0.50, off[1]+0.04, charred, charred)
		}
		// Two glowing red bug beetles
		for _, off := range [][2]float32{{-0.12, 0.28}, {0.30, -0.24}} {
			AddBoxEx(m, off[0]-0.11, 0.22, off[1]-0.08, off[0]+0.11, 0.34, off[1]+0.08, bug, bug.Mul(0.8), 1.0, 0.55)
		}

	case "harvested":
		// Tied golden sheaves ready for reward
		gold := math3d.HexRGB(0xEBB94B)
		tie := math3d.HexRGB(0xC2563A)
		for _, off := range [][2]float32{{-0.28, 0.0}, {0.28, 0.0}} {
			AddCylinder(m, off[0], 0.20, off[1], 0.20, 0.14, 0.58, 6, gold, gold.Mul(0.92))
			AddBox(m, off[0]-0.18, 0.42, off[1]-0.18, off[0]+0.18, 0.49, off[1]+0.18, tie, tie)
		}
	}
	return m
}

// BuildHelperMesh builds a charming Low-Poly chibi agent figure with coat, head, hair,
// optional bamboo hat, and subtle stride offset.
func BuildHelperMesh(coat, accent, hair math3d.ColorRGB, hasHat bool, stridePhase float32) *Mesh {
	m := New("helper_chibi")
	pants := math3d.HexRGB(0x283040)
	skin := math3d.HexRGB(0xF2C29E)
	hatCol := math3d.HexRGB(0xD8B46C)

	swing := float32(math.Sin(float64(stridePhase))) * 0.08
	// Legs
	AddBox(m, -0.14, 0.0, -0.07+swing, -0.02, 0.28, 0.07+swing, pants, pants)
	AddBox(m, 0.02, 0.0, -0.07-swing, 0.14, 0.28, 0.07-swing, pants, pants)
	// Coat torso
	AddBox(m, -0.18, 0.26, -0.12, 0.18, 0.66, 0.12, coat, coat.Mul(0.88))
	// Scarf / sash accent
	AddBox(m, -0.19, 0.56, -0.13, 0.19, 0.65, 0.13, accent, accent)
	// Arms
	AddBox(m, -0.26, 0.34, -0.06-swing, -0.18, 0.62, 0.06-swing, coat, coat.Mul(0.85))
	AddBox(m, 0.18, 0.34, -0.06+swing, 0.26, 0.62, 0.06+swing, coat, coat.Mul(0.85))
	// Chibi head
	AddBox(m, -0.17, 0.66, -0.16, 0.17, 1.00, 0.16, skin, skin.Mul(0.95))
	// Hair cap
	AddBox(m, -0.18, 0.90, -0.18, 0.18, 1.04, 0.14, hair, hair)
	if hasHat {
		// Conical Jiangnan bamboo hat (斗笠)
		AddPyramid(m, 0, 1.02, 0, 0.34, 0.34, 0.22, hatCol)
	}
	return m
}

// BuildStoneLantern builds a Jiangnan stone courtyard lantern with warm glowing core.
func BuildStoneLantern() *Mesh {
	m := New("stone_lantern")
	stone := math3d.HexRGB(0xB9B5AC)
	dark := math3d.HexRGB(0x8D8981)
	glow := math3d.HexRGB(0xF8CE6E)
	AddBox(m, -0.22, 0.0, -0.22, 0.22, 0.14, 0.22, stone, dark)
	AddBox(m, -0.09, 0.14, -0.09, 0.09, 0.68, 0.09, stone, dark)
	AddBox(m, -0.20, 0.68, -0.20, 0.20, 0.78, 0.20, stone, dark)
	AddBoxEx(m, -0.13, 0.78, -0.13, 0.13, 1.02, 0.13, glow, glow, 1.0, 0.92)
	AddPyramid(m, 0, 1.02, 0, 0.28, 0.28, 0.22, dark)
	return m
}

// BuildBambooGrove builds a cluster of 4 faceted emerald bamboo stalks with leaf tufts.
func BuildBambooGrove() *Mesh {
	m := New("bamboo_grove")
	stalk := math3d.HexRGB(0x5E9653)
	leaf := math3d.HexRGB(0x76B363)
	stalks := [][3]float32{
		{-0.22, -0.18, 1.55},
		{0.18, -0.22, 1.85},
		{-0.06, 0.20, 1.35},
		{0.26, 0.16, 1.65},
	}
	for _, s := range stalks {
		AddCylinder(m, s[0], 0, s[1], 0.06, 0.05, s[2], 5, stalk, stalk)
		AddOctahedron(m, s[0], s[2], s[1], 0.24, 0.16, 0.24, leaf)
	}
	return m
}

// BuildWeepingWillow builds a Jiangnan waterside weeping willow tree.
func BuildWeepingWillow() *Mesh {
	m := New("weeping_willow")
	trunk := math3d.HexRGB(0x6D4D36)
	canopy := math3d.HexRGB(0x6DA35F)
	drape := math3d.HexRGB(0x82B76E)
	AddCylinder(m, 0, 0, 0, 0.16, 0.11, 1.25, 6, trunk, trunk)
	AddOctahedron(m, 0, 1.48, 0, 0.72, 0.52, 0.72, canopy)
	for _, off := range [][2]float32{{-0.45, 0.15}, {0.45, -0.10}, {0.10, 0.45}, {-0.15, -0.42}} {
		AddBox(m, off[0]-0.08, 0.65, off[1]-0.08, off[0]+0.08, 1.35, off[1]+0.08, drape, drape)
	}
	return m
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

// BuildRockery builds a Taihu scholar's garden stone rockery (太湖石假山).
func BuildRockery() *Mesh {
	m := New("rockery")
	rock := math3d.HexRGB(0x9FA3A6)
	rockHi := math3d.HexRGB(0xB8BCBF)
	AddOctahedron(m, 0, 0.42, 0, 0.45, 0.46, 0.38, rock)
	AddOctahedron(m, 0.22, 0.72, -0.06, 0.26, 0.34, 0.24, rockHi)
	AddOctahedron(m, -0.26, 0.26, 0.18, 0.24, 0.24, 0.22, rock)
	return m
}

// BuildWupengBoat builds a dark-canopy Jiangnan Wupeng wooden canal boat (乌篷船).
func BuildWupengBoat() *Mesh {
	m := New("wupeng_boat")
	hull := math3d.HexRGB(0x7D5436)
	canopy := math3d.HexRGB(0x373E49)
	lantern := math3d.HexRGB(0xF6C462)
	AddBox(m, -0.28, 0.0, -0.78, 0.28, 0.18, 0.78, hull, hull.Mul(0.85))
	AddGableRoof(m, -0.26, -0.35, 0.26, 0.35, 0.18, 0.52, canopy, canopy)
	AddBoxEx(m, -0.07, 0.24, 0.56, 0.07, 0.38, 0.70, lantern, lantern, 1.0, 0.85)
	return m
}
