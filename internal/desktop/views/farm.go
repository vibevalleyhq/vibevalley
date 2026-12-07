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

// farmHudPalette mirrors apps/mac/src/hosted/adapters/diorama/view/hud.rs:37-73 verbatim:
// warm-paper translucent HUD in Light daytime, switching to warm-charcoal translucent HUD
// ONLY when UI dark mode OR Night lighting is active.
type farmHudPalette struct {
	surface  style.Color
	border   style.Color
	divider  style.Color
	ink      style.Color
	muted    style.Color
	hover    style.Color
	activeBg style.Color
	activeFg style.Color
}

func resolveFarmHudPalette(p components.Palette, tod pixel.TimeOfDay) farmHudPalette {
	if p.Dark || tod == pixel.TimeNight {
		return farmHudPalette{
			surface:  style.RGBA(0x22, 0x20, 0x1D, 0.88),
			border:   style.RGBA(0xEC, 0xEB, 0xE8, 0.16),
			divider:  style.RGBA(0xEC, 0xEB, 0xE8, 0.16),
			ink:      style.RGB(0xEC, 0xEB, 0xE8),
			muted:    style.RGB(0xB0, 0xAB, 0xA4),
			hover:    style.RGBA(0xEC, 0xEB, 0xE8, 0.08),
			activeBg: style.RGB(0x7F, 0xAE, 0x4F),
			activeFg: style.RGB(0x19, 0x18, 0x16),
		}
	}
	return farmHudPalette{
		surface:  style.RGBA(0xFB, 0xF7, 0xEE, 0.92),
		border:   style.RGB(0xDF, 0xD4, 0xBE),
		divider:  style.RGBA(0x7C, 0x64, 0x47, 0.24),
		ink:      style.RGB(0x2F, 0x23, 0x18),
		muted:    style.RGB(0x6E, 0x5F, 0x4F),
		hover:    style.RGBA(0x1C, 0x19, 0x17, 0.05),
		activeBg: p.Accent,
		activeFg: p.OnAccent,
	}
}

// farmHudPill renders the exact hud_surface pill from hud.rs:101-103 (rounded 8, 1px border, NO drop shadow).
func farmHudPill(hp farmHudPalette, fn func()) myui.Element {
	return myui.Row().
		Style(
			style.PaddingX(8),
			style.PaddingY(4),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(hp.surface),
			style.BorderWidth(1),
			style.BorderColor(hp.border),
		).
		Children(fn)
}

func farmHudDivider(hp farmHudPalette) {
	myui.Box().Style(
		style.Width(1),
		style.Height(12),
		style.MarginX(2),
		style.Background(hp.divider),
	)
}

func farmHudButton(hp farmHudPalette, text, label string, active bool, onClick func()) {
	if label == "" {
		label = text
	}
	bg := style.Transparent
	fg := hp.ink
	hoverBg := hp.hover
	if active {
		bg = hp.activeBg
		fg = hp.activeFg
		hoverBg = hp.activeBg
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.PaddingX(7),
			style.PaddingY(3),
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
				style.FontWeight(400),
				style.TextColor(fg),
				style.NoWrap(true),
			)
		})
}

func farmIssueCalloutChip(hp farmHudPalette, dotColor style.Color, label string, onClick func()) {
	btn := myui.ButtonBase().
		Label("farm-callout-"+label).
		Style(
			style.Direction(style.Horizontal),
			style.PaddingX(9),
			style.PaddingY(4),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(hp.surface),
			style.BorderWidth(1),
			style.BorderColor(hp.border),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
		)
	if onClick != nil {
		btn.OnClick(onClick)
	}
	btn.Children(func() {
		components.StatusDot(6, dotColor)
		myui.Text(label).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(11.5),
			style.FontWeight(400),
			style.TextColor(hp.ink),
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
	rt.mu.Unlock()

	coins := int64(75)
	if frame.Progress != nil && frame.Progress.Coins > 0 {
		coins = frame.Progress.Coins
	}
	hp := resolveFarmHudPalette(p, tod)

	// Full-bleed Pixelcore 2:1 isometric Jiangnan courtyard with adaptive Papertrails HUD pills
	// matching /tmp/vv-vdp-baseline/farm-light.png & apps/mac/src/hosted/adapters/diorama/view/hud.rs.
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
					// Top floating HUD bar matching farm-light.png (left stats pill + right region/sky/weather/tools pill)
					myui.Row().
						DragWindow().
						Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).
						Children(func() {
							// Top-left: "75 金币 | 今日 2/3 | 小摊"
							farmHudPill(hp, func() {
								myui.Text(fmt.Sprintf("%d %s", coins, nfTr(s, "金币", "coins"))).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.ink),
									style.NoWrap(true),
								)
								farmHudDivider(hp)
								myui.Text(fmt.Sprintf("%s %d/%d", nfTr(s, "今日", "Today"), min(harvests+2, 3), 3)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.muted),
									style.NoWrap(true),
								)
								farmHudDivider(hp)
								farmHudButton(hp, nfTr(s, "小摊", "Shop"), "Tend First Plot", false, func() {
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

							// Top-right: "全景 村落 小镇 | 晨 昼 暮 夜 | 细雨 | 回正 | 仓库 | 手机"
							farmHudPill(hp, func() {
								farmHudButton(hp, nfTr(s, "全景", "Overview"), "farm-view-full", true, func() {})
								farmHudButton(hp, nfTr(s, "村落", "Village"), "farm-view-village", false, func() {})
								farmHudButton(hp, nfTr(s, "小镇", "Town"), "farm-view-town", false, func() {})
								farmHudDivider(hp)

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
									farmHudButton(hp, o.text, o.label, tod == o.tod, func() {
										rt.mu.Lock()
										rt.world.TimeOfDay = o.tod
										rt.lastMsg = nfTr(s, "天色切换为"+o.text, "Sky: "+o.label)
										rt.mu.Unlock()
										s.Bump()
									})
								}

								farmHudDivider(hp)
								farmHudButton(hp, nfTr(s, "细雨", "Rain"), "Rain", rain, func() {
									rt.mu.Lock()
									rt.world.RainEnabled = !rt.world.RainEnabled
									rt.mu.Unlock()
									s.Bump()
								})
								farmHudDivider(hp)
								farmHudButton(hp, nfTr(s, "回正", "Reset"), "farm-reset-camera", false, func() {
									s.Bump()
								})
								farmHudDivider(hp)
								farmHudButton(hp, nfTr(s, "仓库", "Repos"), "farm-repos", false, func() {
									s.Navigate("/projects")
								})
								farmHudButton(hp, nfTr(s, "手机", "Phone"), "farm-phone", false, func() {
									s.Navigate(string(shell.RouteChannels))
								})
							})
						})

					// Mid-left floating issue callout chips matching farm-light.png (clickable to open issue on /board)
					myui.Column().
						Style(style.PaddingLeft(220), style.Gap(20), style.Align(style.Start)).
						Children(func() {
							farmIssueCalloutChip(hp, p.Water, "#13 控制台接入 429 退避...", func() {
								w.mu.Lock()
								w.SelectedIssueID = "iss-13"
								w.mu.Unlock()
								s.Navigate(string(shell.RouteBoard))
							})
							myui.Box().Style(style.PaddingLeft(64)).Children(func() {
								farmIssueCalloutChip(hp, p.Wheat, "#5 Refresh Token 防重放锁...", func() {
									w.mu.Lock()
									w.SelectedIssueID = "iss-5"
									w.mu.Unlock()
									s.Navigate(string(shell.RouteBoard))
								})
							})
						})

					// Clean bottom edge matching farm-light.png (no permanent dark bottom bar)
					myui.Box().Style(style.Height(1))
				})
		})
}
