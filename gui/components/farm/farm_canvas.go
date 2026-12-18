package farm

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// FarmStage holds retained 3D Low-Poly Jiangnan isometric courtyard simulation state
// shared across Desktop and Mobile GPU surfaces via gui/engine.
type FarmStage struct {
	mu        sync.Mutex
	world     *engine.World
	surface   *engine.Surface
	lastFrame *protocol.FarmFrame
	Paused    bool
}

// SyncFarmFrame reconciles two immutable rosters into local presentation state.
// Plot order, outfits and animation progress are owned by the scene.
func SyncFarmFrame(frame *protocol.FarmFrame, w *engine.World) {
	if w == nil {
		return
	}
	var view protocol.FarmView
	if frame != nil {
		view = frame.View
	}
	keys := slices.SortedFunc(maps.Keys(view.Plots), func(a, b string) int {
		return cmp.Or(cmp.Compare(view.Plots[a].Number, view.Plots[b].Number), cmp.Compare(a, b))
	})
	// Keep existing occupants in place. Fill holes before compacting the
	// last row as the yard shrinks back toward its six starter beds.
	slots := make(map[string]int, len(keys))
	used := make([]bool, max(6, len(keys)))
	for i, old := range w.Plots {
		if i >= len(used) {
			break
		}
		if _, ok := view.Plots[old.IssueID]; old.IssueID != "" && ok {
			slots[old.IssueID], used[i] = i, true
		}
	}
	scene := engine.SnapshotSync{
		Plots:       make([]engine.PlotSync, 0, len(used)),
		Helpers:     make([]engine.HelperSync, 0, len(view.Workers)),
		Decorations: make([]engine.DecorationSync, 0, len(view.Decorations)),
	}
	for _, id := range keys {
		if id == "" {
			continue
		}
		slot, ok := slots[id]
		if !ok {
			slot = slices.Index(used, false)
			used[slot], slots[id] = true, slot
		}
		pv := view.Plots[id]
		species := [...]engine.CropSpecies{engine.SpeciesGo, engine.SpeciesPython, engine.SpeciesJS, engine.SpeciesRust, engine.SpeciesCPP}
		title := fmt.Sprintf("#%d %s", pv.Number, pv.Title)
		scene.Plots = append(scene.Plots, engine.PlotSync{
			Index: slot, IssueID: id, Stage: mapCropToPlotStage(pv.Crop), Title: title, Species: species[uint64(pv.Number)%uint64(len(species))],
		})
	}
	for _, worker := range view.Workers {
		if worker.SessionId == "" {
			continue
		}
		home, ok := slots[worker.IssueId]
		if !ok {
			home = -1
		}
		scene.Helpers = append(scene.Helpers, engine.HelperSync{
			ID: worker.SessionId, Name: worker.Name, HomePlot: home,
			State: workerState(worker.Action, home), Activity: game.SharedActionText(string(worker.Action)),
		})
	}
	for _, dec := range view.Decorations {
		scene.Decorations = append(scene.Decorations, engine.DecorationSync{
			ID: dec.Id, Asset: dec.Asset, X: float32(dec.X), Z: float32(dec.Z),
			Yaw: float32(dec.YawDeg) * (math.Pi / 180.0), Scale: float32(dec.Scale),
		})
	}
	w.ApplySync(&scene)
}

// No issue association means no watering. A channel worker can still
// visit the workshop, read in the study, or wait by the bridge.
func workerState(action protocol.SessionAction, home int) engine.HelperState {
	switch action {
	case protocol.SessionActionReadFile, protocol.SessionActionSearch, protocol.SessionActionWeb, protocol.SessionActionThinking:
		return engine.HelperStateReading
	case protocol.SessionActionWait:
		return engine.HelperStateResting
	case protocol.SessionActionNone:
		return engine.HelperStateIdle
	case protocol.SessionActionEditFile:
		if home >= 0 {
			return engine.HelperStateWorking
		}
	}
	return engine.HelperStateTesting
}

func mapCropToPlotStage(c protocol.Crop) engine.PlotStage {
	switch c {
	case protocol.CropSeeded:
		return engine.StageSeeding
	case protocol.CropSprout:
		return engine.StageSprout
	case protocol.CropLeafy:
		return engine.StageGrowing
	case protocol.CropFlowering, protocol.CropWheat, protocol.CropCarrot:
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
		world:   engine.NewWorld(),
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
func (f *FarmStage) Render(frame *protocol.FarmFrame, p design.Palette, onChangeTime, onOpenShop, onShowPlots func()) {
	coins := int64(0)
	level := int64(1)
	plotCount := 0
	f.mu.Lock()
	tod := f.world.TimeOfDay
	if frame != f.lastFrame {
		f.lastFrame = frame
		SyncFarmFrame(frame, f.world)
	}
	f.mu.Unlock()
	if frame != nil {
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
			if out := f.surface.Click(ev.X, ev.Y, f.world); out.Kind == engine.InteractPlot {
				bed := f.world.Plots[out.Index]
				f.world.ShowFloatingTag(bed.X, 1.3, bed.Z, bed.Title)
			}
			f.mu.Unlock()
		}).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			f.mu.Lock()
			f.surface.DrawLive(painter, bounds, f.world, !f.Paused && !design.MotionDisabled())
			f.mu.Unlock()
		}).
		Children(func() {
			myui.Row().
				Label("farm-hud-bar").
				Style(
					style.Width(style.Fill),
					style.Padding(12),
					style.Wrap(true),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
				).
				Children(func() {
					plotLabel := locales.MobileFarmPlotCount(strconv.Itoa(plotCount))
					myui.ButtonBase().Label(plotLabel).Disabled(plotCount == 0).OnClick(onShowPlots).Style(
						style.Direction(style.Vertical), style.PaddingX(10), style.PaddingY(6), style.MinHeight(48), style.Gap(2), style.Align(style.Start), style.Justify(style.Center),
						style.Background(p.Elevated), style.Radius(10), style.BorderWidth(1), style.BorderColor(p.Line),
					).Children(func() {
						design.Text(fmt.Sprintf("%s · %d %s", locales.MobileFarmLevel(strconv.FormatInt(level, 10)), coins, locales.FarmCoins()), design.RoleHeading, p)
						myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
							design.Icon("farm", 14, p.Leaf)
							design.Text(plotLabel, design.RoleHeading, p)
							if plotCount > 0 {
								design.Icon("choose", 12, p.Muted)
							}
						})
					})
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						if onChangeTime != nil {
							icon, period := "themeLight", locales.MobileFarmNoon()
							switch tod {
							case engine.TimeDawn:
								period = locales.MobileFarmDawn()
							case engine.TimeDusk:
								icon, period = "themeDark", locales.MobileFarmDusk()
							case engine.TimeNight:
								icon, period = "themeDark", locales.MobileFarmNight()
							}
							design.ActionButtonWithIcon(icon, period, design.ButtonSecondary, p).
								Key("farm-weather-toggle").Label(locales.MobileFarmChangeTime()).
								Style(style.Height(48), style.Background(p.Elevated), style.BorderColor(p.Line), style.Hover(style.Background(p.Hover.Over(p.Elevated)))).
								OnClick(onChangeTime)
						}
						if onOpenShop != nil {
							design.ActionButton(locales.FarmShop(), design.ButtonSecondary, p).Key("farm-open-shop").Label(locales.FarmShop()).Style(style.Height(48)).OnClick(onOpenShop)
						}
					})
				})
		})
}

// FarmPlotStatus labels the same projected issue state in both courtyards.
func FarmPlotStatus(stage protocol.IssueStageKind) string {
	switch stage {
	case protocol.IssueStageKindAsking:
		return locales.SharedStageAsking()
	case protocol.IssueStageKindReviewing:
		return locales.SharedStatusInReview()
	case protocol.IssueStageKindWorking:
		return locales.SharedStatusInProgress()
	case protocol.IssueStageKindQueued:
		return locales.SharedStatusTodo()
	case protocol.IssueStageKindStuck:
		return locales.BoardStuck()
	case protocol.IssueStageKindDone:
		return locales.SharedStatusDone()
	case protocol.IssueStageKindCanceled:
		return locales.SharedStatusCanceled()
	default:
		return locales.SharedStatusBacklog()
	}
}
