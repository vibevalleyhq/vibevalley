package blocks

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// FarmStage holds retained Pixelcore 2:1 Jiangnan isometric courtyard simulation state
// shared across Desktop and Mobile GPU surfaces.
type FarmStage struct {
	mu      sync.Mutex
	world   *pixel.DioramaWorld
	surface *pixel.CanvasSurface
	Paused  bool
}

// NewFarmStage initializes a retained Pixelcore Jiangnan courtyard world and GPU surface.
func NewFarmStage() *FarmStage {
	return &FarmStage{
		world:   pixel.NewDemoWorld(),
		surface: pixel.NewCanvasSurface(),
	}
}

// CycleTimeOfDay advances the courtyard lighting cycle (Noon -> Dusk -> Night -> Dawn).
func (f *FarmStage) CycleTimeOfDay() pixel.TimeOfDay {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch f.world.TimeOfDay {
	case pixel.TimeNoon:
		f.world.TimeOfDay = pixel.TimeDusk
	case pixel.TimeDusk:
		f.world.TimeOfDay = pixel.TimeNight
	case pixel.TimeNight:
		f.world.TimeOfDay = pixel.TimeDawn
	default:
		f.world.TimeOfDay = pixel.TimeNoon
	}
	return f.world.TimeOfDay
}

// ToggleRain toggles courtyard rain particle effects.
func (f *FarmStage) ToggleRain() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.world.RainEnabled = !f.world.RainEnabled
	return f.world.RainEnabled
}

// Render draws the full-bleed Pixelcore Jiangnan courtyard with compact Paper HUD pills.
func (f *FarmStage) Render(frame *protocol.FarmFrame, p components.Palette, onToggleWeather func(), onOpenShop func()) {
	coins := int64(0)
	level := int64(1)
	plotCount := 0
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
		Label("pixelcore-farm-canvas").
		Style(
			style.Grow(1),
			style.Width(style.Fill),
			style.Height(style.Fill),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			f.mu.Lock()
			if !f.Paused && !components.MotionDisabled() {
				f.world.SimTime += 1.0 / 30.0
			}
			f.surface.Draw(painter, bounds, f.world)
			f.mu.Unlock()
			if !f.Paused && !components.MotionDisabled() {
				painter.AnimationFrameRate(30)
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
