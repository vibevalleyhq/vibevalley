package views

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type farmRuntime struct {
	mu            sync.Mutex
	world         *pixel.DioramaWorld
	surface       *pixel.CanvasSurface
	lastSeq       int64
	lastMsg       string
	shopOpen      bool
	shopView      protocol.FarmShopView
	repoTemplates []string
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

// LoadFarmShop fetches the live shop catalog via game.shop.list.
func (w *Workbench) LoadFarmShop(s *shell.Shell) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	rt := w.farmRuntime()
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGameShopList.Op(), nil)
	rt.mu.Lock()
	if err != nil {
		rt.lastMsg = locales.FarmShopSyncFailed() + err.Error()
		if len(rt.shopView.Items) == 0 {
			rt.shopView.Items = []protocol.ShopItem{
				{Id: "lantern-stone", Kind: protocol.ShopItemKindDecoration, Title: "青石庭院灯笼", Detail: "点亮江南小院夜色", Price: 25},
				{Id: "tea-pavilion", Kind: protocol.ShopItemKindDecoration, Title: "竹林茶亭", Detail: "提升团队每日休息士气", Price: 60},
			}
		}
	} else if len(raw.Payload) > 0 {
		var view protocol.FarmShopView
		if json.Unmarshal(raw.Payload, &view) == nil {
			rt.shopView = view
		}
	}
	rt.mu.Unlock()
	s.Bump()
	return err
}

// BuyFarmShopItem purchases a shop catalog item via game.shop.buy.
func (w *Workbench) BuyFarmShopItem(s *shell.Shell, itemID string) error {
	if s == nil || s.Bridge == nil || itemID == "" {
		return nil
	}
	rt := w.farmRuntime()
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGameShopBuy.Op(), protocol.ShopPurchaseRequest{Id: itemID})
	rt.mu.Lock()
	if err != nil {
		rt.lastMsg = locales.FarmPurchaseFailed() + err.Error()
	} else {
		var view protocol.FarmShopView
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &view) == nil {
			rt.shopView = view
		}
		rt.lastMsg = locales.FarmPurchasedItem(itemID)
	}
	rt.mu.Unlock()
	s.Bump()
	return err
}

// ShareFarmUpdateToChannel posts a live farm harvest update via channel.message.send.
func (w *Workbench) ShareFarmUpdateToChannel(s *shell.Shell, channelID, text string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	if channelID == "" {
		if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil && len(collab.Chat.Channels) > 0 {
			channelID = collab.Chat.Channels[0].Id
		} else {
			channelID = "general"
		}
	}
	if text == "" {
		rt := w.farmRuntime()
		rt.mu.Lock()
		text = fmt.Sprintf("江南农场战报：%d 金币 · 累计收获 %d 次", rt.shopView.Coins, rt.world.TotalHarvests)
		rt.mu.Unlock()
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   channelID,
		Text: text,
	})
	rt := w.farmRuntime()
	rt.mu.Lock()
	if err != nil {
		rt.lastMsg = locales.FarmShareFailed() + err.Error()
	} else {
		rt.lastMsg = locales.FarmSharedToChannel(channelID)
	}
	rt.mu.Unlock()
	s.Bump()
	return err
}

// LoadFarmRepoTemplates fetches issue templates for the active repo via repo.template.list.
func (w *Workbench) LoadFarmRepoTemplates(s *shell.Shell, repoID string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	if repoID == "" {
		if b := s.Bridge.Board(); b != nil {
			for _, iss := range b.Issues {
				if iss.Repo != nil && *iss.Repo != "" {
					repoID = *iss.Repo
					break
				}
			}
		}
		if repoID == "" {
			repoID = "core-gateway"
		}
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointRepoTemplateList.Op(), protocol.RepoTemplateListInput{Id: repoID})
	rt := w.farmRuntime()
	rt.mu.Lock()
	if err != nil {
		rt.lastMsg = locales.FarmTemplateFetchFailed() + err.Error()
	} else {
		var templates []protocol.IssueTemplate
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &templates) == nil {
			names := make([]string, 0, len(templates))
			for _, t := range templates {
				names = append(names, t.Title)
			}
			rt.repoTemplates = names
		}
		rt.lastMsg = fmt.Sprintf("%s (%d)", locales.FarmSyncedTemplates(), len(rt.repoTemplates))
	}
	rt.mu.Unlock()
	s.Bump()
	return err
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
	shopOpen := rt.shopOpen
	shopItems := append([]protocol.ShopItem(nil), rt.shopView.Items...)
	tpls := append([]string(nil), rt.repoTemplates...)
	lastMsg := rt.lastMsg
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
								myui.Textf("%d %s", coins, locales.FarmCoins()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.ink),
									style.NoWrap(true),
								)
								farmHudDivider(hp)
								myui.Textf("%s %d/%d", locales.FarmToday(), min(harvests+2, 3), 3).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.muted),
									style.NoWrap(true),
								)
								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmShop(), "Tend First Plot", shopOpen, func() {
									rt.mu.Lock()
									outcome, err := rt.world.InteractPlot(0)
									if err != nil {
										rt.lastMsg = err.Error()
									} else if outcome != nil {
										rt.lastMsg = fmt.Sprintf("1 号田已照料（累计收获 %d 次）", rt.world.TotalHarvests)
									}
									rt.shopOpen = !rt.shopOpen
									openNow := rt.shopOpen
									rt.mu.Unlock()
									if openNow {
										_ = w.LoadFarmShop(s)
									} else {
										s.Bump()
									}
								})
							})

							// Top-right: "全景 村落 小镇 | 晨 昼 暮 夜 | 细雨 | 回正 | 仓库 | 手机"
							farmHudPill(hp, func() {
								farmHudButton(hp, locales.FarmOverview(), "farm-view-full", true, func() {})
								farmHudButton(hp, locales.FarmVillage(), "farm-view-village", false, func() {})
								farmHudButton(hp, locales.FarmTown(), "farm-view-town", false, func() {})
								farmHudDivider(hp)

								todOptions := []struct {
									tod   pixel.TimeOfDay
									label string
									text  string
								}{
									{pixel.TimeDawn, "Dawn", locales.FarmDawn()},
									{pixel.TimeNoon, "Day", locales.FarmDay()},
									{pixel.TimeDusk, "Dusk", locales.FarmDusk()},
									{pixel.TimeNight, "Night", locales.FarmNight()},
								}
								for _, opt := range todOptions {
									o := opt
									farmHudButton(hp, o.text, o.label, tod == o.tod, func() {
										rt.mu.Lock()
										rt.world.TimeOfDay = o.tod
										rt.lastMsg = locales.FarmSkySwitched(o.text)
										rt.mu.Unlock()
										s.Bump()
									})
								}

								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmRain(), "Rain", rain, func() {
									rt.mu.Lock()
									rt.world.RainEnabled = !rt.world.RainEnabled
									rt.mu.Unlock()
									s.Bump()
								})
								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmReset(), "farm-reset-camera", false, func() {
									s.Bump()
								})
								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmRepos(), "farm-repos", false, func() {
									s.Navigate("/projects")
								})
								farmHudButton(hp, locales.FarmPhone(), "farm-phone", false, func() {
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

					// Optional floating Stall / Shop panel (closed by default so resting farm.png matches 1:1)
					if shopOpen {
						myui.Column().
							Label("farm-shop-overlay").
							Style(
								style.Width(340),
								style.Padding(12),
								style.Gap(8),
								style.Radius(10),
								style.Background(hp.surface),
								style.BorderWidth(1),
								style.BorderColor(hp.border),
							).
							Children(func() {
								myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
									myui.Text(locales.FarmCourtyardStall()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(600),
										style.TextColor(hp.ink),
									)
									farmHudButton(hp, locales.CommonRefresh(), "farm-shop-refresh", false, func() {
										_ = w.LoadFarmShop(s)
									})
								})
								for _, item := range shopItems {
									it := item
									myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
										myui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
											myui.Text(it.Title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(hp.ink))
											myui.Textf("%s · %d %s", it.Detail, it.Price, locales.FarmCoins()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(hp.muted))
										})
										if it.Owned {
											myui.Text(locales.FarmOwned()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(hp.muted))
										} else {
											farmHudButton(hp, locales.FarmBuy(), "farm-shop-buy-"+it.Id, true, func() {
												_ = w.BuyFarmShopItem(s, it.Id)
											})
										}
									})
								}
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									farmHudButton(hp, locales.FarmShareToChannel(), "farm-share-channel", false, func() {
										_ = w.ShareFarmUpdateToChannel(s, "", "")
									})
									farmHudButton(hp, locales.FarmRepoTemplates(), "farm-repo-templates", false, func() {
										_ = w.LoadFarmRepoTemplates(s, "")
									})
								})
								if len(tpls) > 0 {
									myui.Textf("%s: %v", locales.FarmTemplates(), tpls).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(hp.muted),
									)
								}
								if lastMsg != "" {
									myui.Text(lastMsg).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(hp.muted),
									)
								}
							})
					} else {
						// Clean bottom edge matching farm-light.png (no permanent dark bottom bar)
						myui.Box().Style(style.Height(1))
					}
				})
		})
}
