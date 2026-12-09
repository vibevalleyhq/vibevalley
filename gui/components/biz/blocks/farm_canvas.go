package blocks

import (
	"fmt"
	"math"
	"slices"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// FarmStage holds retained 3D Low-Poly Jiangnan isometric courtyard simulation state
// shared across Desktop and Mobile GPU surfaces via gui/engine.
type FarmStage struct {
	mu      sync.Mutex
	world   *engine.World
	surface *engine.Surface
	lastSeq int64
	Paused  bool
}

// SyncFarmFrame projects live protocol.FarmFrame plots and decorations onto an engine.World.
func SyncFarmFrame(frame *protocol.FarmFrame, w *engine.World) {
	if frame == nil || w == nil {
		return
	}
	sync := &engine.SnapshotSync{}
	if len(frame.View.Plots) > 0 {
		keys := make([]string, 0, len(frame.View.Plots))
		for k := range frame.View.Plots {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		speciesCycle := []engine.CropSpecies{
			engine.SpeciesGo, engine.SpeciesPython, engine.SpeciesJS, engine.SpeciesRust, engine.SpeciesCPP,
		}
		for i, k := range keys {
			pv := frame.View.Plots[k]
			title := k
			if pv.Badge != nil && pv.Badge.Text != "" {
				title = pv.Badge.Text
			}
			sync.Plots = append(sync.Plots, engine.PlotSync{
				Index:   i,
				IssueID: k,
				Stage:   mapCropToPlotStage(pv.Crop),
				Species: speciesCycle[i%len(speciesCycle)],
				Title:   title,
			})
		}
	}
	for _, dec := range frame.View.Decorations {
		sync.Decorations = append(sync.Decorations, engine.DecorationSync{
			ID:    dec.Id,
			Asset: dec.Asset,
			X:     float32(dec.X),
			Z:     float32(dec.Z),
			Yaw:   float32(dec.YawDeg) * (math.Pi / 180.0),
			Scale: float32(dec.Scale),
		})
	}
	if len(sync.Plots) > 0 || len(sync.Decorations) > 0 {
		w.ApplySync(sync)
	}
}

func mapCropToPlotStage(c protocol.Crop) engine.PlotStage {
	switch c {
	case protocol.CropSeeded:
		return engine.StageSeeding
	case protocol.CropSprout, protocol.CropLeafy, protocol.CropCarrot:
		return engine.StageGrowing
	case protocol.CropFlowering, protocol.CropWheat:
		return engine.StageFlowering
	case protocol.CropDry:
		return engine.StageWaiting
	case protocol.CropWeeds:
		return engine.StageWeedy
	case protocol.CropWithered:
		return engine.StageBroken
	case protocol.CropHarvested:
		return engine.StageHarvested
	case protocol.CropLocked:
		return engine.StageLocked
	default:
		return engine.StageEmpty
	}
}

// NewFarmStage initializes a retained 3D Low-Poly Jiangnan courtyard world and GPU surface.
func NewFarmStage() *FarmStage {
	return &FarmStage{
		world:   engine.NewDemoWorld(),
		surface: engine.NewSurface(),
	}
}

// CycleTimeOfDay advances the courtyard lighting cycle (Noon -> Dusk -> Night -> Dawn).
func (f *FarmStage) CycleTimeOfDay() engine.TimeOfDay {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.world.CycleTimeOfDay()
}

// ToggleRain toggles courtyard rain particle effects.
func (f *FarmStage) ToggleRain() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.world.ToggleRain()
}

// Render draws the full-bleed Pixelcore Jiangnan courtyard with compact Paper HUD pills.
func (f *FarmStage) Render(frame *protocol.FarmFrame, p components.Palette, onToggleWeather func(), onOpenShop func()) {
	coins := int64(0)
	level := int64(1)
	plotCount := 0
	if frame != nil {
		f.mu.Lock()
		if frame.Seq != f.lastSeq {
			f.lastSeq = frame.Seq
			SyncFarmFrame(frame, f.world)
		}
		f.mu.Unlock()
		if frame.Progress != nil {
			coins = frame.Progress.Coins
		}
		if frame.View.Level.Level > 0 {
			level = frame.View.Level.Level
		}
		plotCount = len(frame.View.Plots)
	}

	myui.Box().
		Label("engine-farm-canvas").
		Style(
			style.Grow(1),
			style.Width(style.Fill),
			style.Height(style.Fill),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		OnPointer(func(ev myui.PointerEvent) {
			if ev.Kind != myui.PointerPress || ev.Button != 0 {
				return
			}
			f.mu.Lock()
			f.surface.Click(ev.X, ev.Y, f.world)
			f.mu.Unlock()
		}).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			f.mu.Lock()
			active := f.world.HasActiveMotion()
			if !f.Paused && !components.MotionDisabled() {
				dt := float32(1.0 / 30.0)
				if !active {
					dt = float32(1.0 / 6.0)
				}
				f.world.Update(dt)
			}
			f.surface.Draw(painter, bounds, f.world)
			f.mu.Unlock()
			if !f.Paused && !components.MotionDisabled() {
				if active {
					painter.AnimationFrameRate(30)
				} else {
					painter.AnimationFrameRate(6)
				}
			}
		}).
		Children(func() {
			myui.Row().
				Label("farm-hud-bar").
				Style(
					style.Width(style.Fill),
					style.Padding(12),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
				).
				Children(func() {
					myui.Row().
						Style(
							style.PaddingX(10),
							style.PaddingY(6),
							style.Gap(8),
							style.Align(style.Center),
							style.Radius(10),
							style.Background(p.Elevated.Alpha(0.92)),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							components.Icon("farm", 14, p.Leaf)
							myui.Text(fmt.Sprintf("Lv.%d · %d · %d", level, coins, plotCount)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.SingleLine(true),
							)
						})

					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						if onToggleWeather != nil {
							components.IconButton("refresh", locales.CommonRefresh(), false, p).
								Label("farm-weather-toggle").
								OnClick(onToggleWeather)
						}
						if onOpenShop != nil {
							components.ActionButton(locales.FarmShop(), components.ButtonSecondary, p).
								Label("farm-open-shop").
								OnClick(onOpenShop)
						}
					})
				})
		})
}
