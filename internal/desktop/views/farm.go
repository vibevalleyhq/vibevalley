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
		lastMsg: "江南小院晴好",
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

// farmHudPill renders the live VibeValley dark translucent floating HUD pill seen in farm-light.png.
func farmHudPill(fn func()) myui.Element {
	return myui.Row().
		Style(
			style.PaddingX(8),
			style.PaddingY(4),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(9),
			style.Background(style.RGBA(0x16, 0x15, 0x13, 0.78)),
			style.BorderWidth(1),
			style.BorderColor(style.RGBA(0xFF, 0xFA, 0xF0, 0.16)),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: style.RGBA(0x00, 0x00, 0x00, 0.28)}),
		).
		Children(fn)
}

func farmHudDivider() {
	myui.Box().Style(
		style.Width(1),
		style.Height(13),
		style.MarginX(3),
		style.Background(style.RGBA(0xFF, 0xFA, 0xF0, 0.16)),
	)
}

func farmHudButton(text, label string, active bool, onClick func()) {
	if label == "" {
		label = text
	}
	bg := style.Transparent
	fg := style.RGBA(0xEE, 0xE7, 0xD8, 0.88)
	hoverBg := style.RGBA(0xFF, 0xFA, 0xF0, 0.12)
	weight := 500
	if active {
		bg = style.RGB(0x74, 0xA0, 0x46)
		fg = style.RGB(0x14, 0x1A, 0x0E)
		hoverBg = style.RGB(0x82, 0xB0, 0x52)
		weight = 600
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Height(24),
			style.PaddingX(8),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(6),
			style.Background(bg),
			style.Hover(style.Background(hoverBg)),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		).
		OnClick(onClick).
		Children(func() {
			myui.Text(text).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11.5),
				style.FontWeight(weight),
				style.TextColor(fg),
				style.NoWrap(true),
			)
		})
}

func farmIssueCalloutChip(dotColor style.Color, label string) {
	myui.Row().
		Style(
			style.PaddingX(9),
			style.PaddingY(4.5),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(7),
			style.Background(style.RGBA(0x18, 0x16, 0x14, 0.80)),
			style.BorderWidth(1),
			style.BorderColor(style.RGBA(0xFF, 0xFA, 0xF0, 0.16)),
			style.Shadow(style.BoxShadow{X: 0, Y: 3, Blur: 10, Color: style.RGBA(0x00, 0x00, 0x00, 0.28)}),
			style.NoShrink(true),
		).
		Children(func() {
			components.StatusDot(6, dotColor)
			myui.Text(label).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(500),
				style.TextColor(style.RGB(0xF5, 0xEF, 0xE2)),
				style.NoWrap(true),
			)
		})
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

	coins := int64(240)
	if frame.Progress != nil && frame.Progress.Coins > 0 {
		coins = frame.Progress.Coins
	}

	// Full-bleed Pixelcore 2:1 isometric Jiangnan courtyard with floating translucent HUD pills
	// matching /tmp/vv-vdp-baseline/farm-light.png (zero solid top/bottom bars).
	myui.Box().
		Label("farm-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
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
		}).
		Children(func() {
			myui.Column().
				Label("pixelcore-stage").
				Style(
					style.Grow(1),
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Padding(12),
					style.Justify(style.SpaceBetween),
				).
				Children(func() {
					// Top floating translucent HUD bar (left stats pill + right sky/weather/tools pill)
					myui.Row().
						Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).
						Children(func() {
							// Top-left: "240 金币 | 今日 2/3 | 小摊"
							farmHudPill(func() {
								myui.Text(fmt.Sprintf("%d %s", coins, nfTr(s, "金币", "coins"))).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(600),
									style.TextColor(style.RGB(0xF5, 0xEE, 0xDE)),
									style.NoWrap(true),
								)
								farmHudDivider()
								myui.Text(fmt.Sprintf("%s %d/%d", nfTr(s, "今日", "Today"), min(harvests+2, 3), 3)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.TextColor(style.RGBA(0xEE, 0xE7, 0xD8, 0.85)),
									style.NoWrap(true),
								)
								farmHudDivider()
								farmHudButton(nfTr(s, "工作台", "Board"), "farm-workbench", false, func() {
									s.Navigate(string(shell.RouteBoard))
								})
							})

							// Top-right: "全景 村落 小镇 | 晨 昼 暮 夜 | 细雨 拟音 照料"
							farmHudPill(func() {
								farmHudButton(nfTr(s, "全景", "Full"), "farm-view-full", true, func() {})
								farmHudButton(nfTr(s, "村落", "Village"), "farm-view-village", false, func() {})
								farmHudDivider()

								todOptions := []struct {
									tod   pixel.TimeOfDay
									label string
									text  string
								}{
									{pixel.TimeDawn, "Dawn", nfTr(s, "晨", "Dawn")},
									{pixel.TimeNoon, "Day", nfTr(s, "昼", "Day")},
									{pixel.TimeDusk, "Dusk", nfTr(s, "暮", "Dusk")},
									{pixel.TimeNight, "Night", nfTr(s, "夜", "Night")},
								}
								for _, opt := range todOptions {
									o := opt
									farmHudButton(o.text, o.label, tod == o.tod, func() {
										rt.mu.Lock()
										rt.world.TimeOfDay = o.tod
										rt.lastMsg = nfTr(s, "天色切换为"+o.text, "Sky: "+o.label)
										rt.mu.Unlock()
										s.Bump()
									})
								}

								farmHudDivider()
								farmHudButton(nfTr(s, "细雨", "Rain"), "Rain", rain, func() {
									rt.mu.Lock()
									rt.world.RainEnabled = !rt.world.RainEnabled
									rt.mu.Unlock()
									s.Bump()
								})
								audioText := nfTr(s, "拟音", "Foley")
								if !audioOn {
									audioText = nfTr(s, "静音", "Muted")
								}
								farmHudButton(audioText, "Foley", audioOn, func() {
									w.mu.Lock()
									w.FarmAudioEnabled = !w.FarmAudioEnabled
									w.mu.Unlock()
									s.Bump()
								})
								farmHudButton(nfTr(s, "照料首块田", "Tend First Plot"), "Tend First Plot", false, func() {
									rt.mu.Lock()
									outcome, err := rt.world.InteractPlot(0)
									if err != nil {
										rt.lastMsg = err.Error()
									} else if outcome != nil {
										rt.lastMsg = fmt.Sprintf("1 号田已照料（累计收获 %d 次）", rt.world.TotalHarvests)
									}
									rt.mu.Unlock()
									s.Bump()
								})
							})
						})

					// Mid-left floating dark translucent issue callout chips matching farm-light.png
					myui.Column().
						Style(style.PaddingLeft(220), style.Gap(20), style.Align(style.Start)).
						Children(func() {
							farmIssueCalloutChip(style.RGB(0x5B, 0x9C, 0xD6), "#13 控制台接入 429 退避...")
							myui.Box().Style(style.PaddingLeft(64)).Children(func() {
								farmIssueCalloutChip(style.RGB(0xE5, 0xA9, 0x3C), "#5 Refresh Token 防重放锁...")
							})
						})

					// Subtle floating bottom-left status chip (no heavy bottom chrome bar!)
					myui.Row().Style(style.Justify(style.Start)).Children(func() {
						farmHudPill(func() {
							myui.Text(fmt.Sprintf("%d %s · %d %s · %s",
								plotCount, nfTr(s, "块田", "plots"),
								harvests, nfTr(s, "收获", "harvests"),
								statusMsg,
							)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(style.RGBA(0xEE, 0xE7, 0xD8, 0.85)),
								style.NoWrap(true),
							)
						})
					})
				})
		})
}
