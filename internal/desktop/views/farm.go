package views

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type farmRuntime struct {
	mu      sync.Mutex
	world   *pixel.DioramaWorld
	surface *pixel.CanvasSurface
	lastSeq int64
	lastMsg string
}

var (
	farmStateMu sync.Mutex
	farmStates  = make(map[*Workbench]*farmRuntime)
)

func (w *Workbench) farmRuntime() *farmRuntime {
	farmStateMu.Lock()
	defer farmStateMu.Unlock()
	if rt, ok := farmStates[w]; ok {
		return rt
	}
	rt := &farmRuntime{
		world:   pixel.NewDemoWorld(),
		surface: pixel.NewCanvasSurface(),
		lastMsg: "Jiangnan courtyard ready",
	}
	farmStates[w] = rt
	return rt
}

func compileFarmPostShader() *shader.Shader {
	cs, err := pixel.Shaders()
	if err != nil || cs == nil {
		return nil
	}
	return cs.PixelStage
}

func (w *Workbench) renderFarmView(s *shell.Shell) {
	p := s.Env.Palette
	frame := s.Bridge.Farm()
	rt := w.farmRuntime()

	w.mu.RLock()
	paused := w.FarmPaused
	audioOn := w.FarmAudioEnabled
	w.mu.RUnlock()

	rt.mu.Lock()
	if s.DioramaClockMS != nil {
		rt.world.SimTime = float32(*s.DioramaClockMS) / 1000.0
	}
	if frame.Seq != rt.lastSeq {
		rt.lastSeq = frame.Seq
	}
	tod := rt.world.TimeOfDay
	rain := rt.world.RainEnabled
	harvests := rt.world.TotalHarvests
	plotCount := len(rt.world.Plots)
	statusMsg := rt.lastMsg
	rt.mu.Unlock()

	coins := int64(0)
	streak := int64(0)
	if frame.Progress != nil {
		coins = frame.Progress.Coins
		streak = frame.Progress.Streak
	}

	myui.Column().
		Label("farm-view").
		Style(style.Grow(1), style.Height(style.Percent(100))).
		Children(func() {
			viewHeader(p, "farm", "Jiangnan Pixel Courtyard", fmt.Sprintf("Lv.%d · %d coins · %d streak", frame.View.Level.Level, coins, streak), func() {
				todOptions := []struct {
					tod   pixel.TimeOfDay
					label string
				}{
					{pixel.TimeOfDay("dawn"), "Dawn"},
					{pixel.TimeOfDay("day"), "Day"},
					{pixel.TimeOfDay("dusk"), "Dusk"},
					{pixel.TimeOfDay("night"), "Night"},
				}
				for _, opt := range todOptions {
					o := opt
					v := components.ButtonSecondary
					if tod == o.tod {
						v = components.ButtonPrimary
					}
					components.ActionButton(o.label, v, p).OnClick(func() {
						rt.mu.Lock()
						rt.world.TimeOfDay = o.tod
						rt.lastMsg = "Switched courtyard sky to " + o.label
						rt.mu.Unlock()
						s.Bump()
					})
				}

				rainVar := components.ButtonSecondary
				if rain {
					rainVar = components.ButtonPrimary
				}
				components.ActionButton("Rain", rainVar, p).OnClick(func() {
					rt.mu.Lock()
					rt.world.RainEnabled = !rt.world.RainEnabled
					rt.mu.Unlock()
					s.Bump()
				})

				audioLabel := "Foley On"
				audioVar := components.ButtonPrimary
				if !audioOn {
					audioLabel = "Foley Muted"
					audioVar = components.ButtonSecondary
				}
				components.ActionButton(audioLabel, audioVar, p).OnClick(func() {
					w.mu.Lock()
					w.FarmAudioEnabled = !w.FarmAudioEnabled
					w.mu.Unlock()
					s.Bump()
				})

				pauseLabel := "Pause"
				if paused {
					pauseLabel = "Resume"
				}
				components.ActionButton(pauseLabel, components.ButtonGhost, p).OnClick(func() {
					w.mu.Lock()
					w.FarmPaused = !w.FarmPaused
					w.mu.Unlock()
					s.Bump()
				})
			})

			// Direct GPU Pixelcore courtyard canvas + shader stage
			myui.Box().
				Label("pixelcore-stage").
				Style(
					style.Grow(1),
					style.Background(p.Page),
					style.Overflow(style.Clip),
				).
				Draw(func(painter *myui.Painter, bounds myui.Rect) {
					rt.mu.Lock()
					if !paused && !components.MotionDisabled() && s.DioramaClockMS == nil {
						rt.world.SimTime += 1.0 / 30.0
					}
					rt.surface.Draw(painter, bounds, rt.world)
					rt.mu.Unlock()
					if !paused && !components.MotionDisabled() && s.DioramaClockMS == nil {
						painter.AnimationFrameRate(30)
					}
				})

			// Interactive plot action strip + status bar
			myui.Row().
				Style(
					style.Height(42),
					style.PaddingX(14),
					style.Gap(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						components.PillBadge(fmt.Sprintf("%d plots", plotCount), p)
						components.PillBadge(fmt.Sprintf("%d harvests", harvests), p)
						myui.Text(statusMsg).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.TextColor(p.Muted),
						)
					})
					components.ActionButton("Tend First Plot", components.ButtonPrimary, p).OnClick(func() {
						rt.mu.Lock()
						outcome, err := rt.world.InteractPlot(0)
						if err != nil {
							rt.lastMsg = err.Error()
						} else if outcome != nil {
							rt.lastMsg = fmt.Sprintf("Plot #1 tended (harvests: %d)", rt.world.TotalHarvests)
						}
						rt.mu.Unlock()
						s.Bump()
					})
				})
		})
}
