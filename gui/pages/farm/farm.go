// Package farm implements the desktop 3D Low-Poly Jiangnan Server-Room Farm page.
package farm

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/blocks"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// Page owns the 3D Low-Poly Farm world, GPU surface, shop drawer state, and HUD callbacks.
type Page struct {
	mu            sync.Mutex
	Paused        bool
	AudioEnabled  bool
	SelectedPlot  string
	OnOpenIssue   func(issueID protocol.IssueId)
	world         *engine.World
	surface       *engine.Surface
	lastSeq       int64
	lastMsg       string
	shopOpen      bool
	shopView      protocol.FarmShopView
	repoTemplates []string
}

// New constructs a Farm page initialized with the demo Jiangnan courtyard world and GPU surface.
func New() *Page {
	return &Page{
		AudioEnabled: true,
		world:        engine.NewDemoWorld(),
		surface:      engine.NewSurface(),
		lastMsg:      "江南小院晴好",
	}
}

// Close releases GPU surface resources owned by the Farm page.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if pg.surface != nil {
		pg.surface.Release()
	}
}

// LoadShop fetches the live shop catalog via game.shop.list.
func (pg *Page) LoadShop(s *shell.Shell) error {
	if pg == nil || s == nil || s.Bridge == nil {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGameShopList.Op(), nil)
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmShopSyncFailed() + err.Error()
		if len(pg.shopView.Items) == 0 {
			pg.shopView.Items = []protocol.ShopItem{
				{Id: "lantern-stone", Kind: protocol.ShopItemKindDecoration, Title: "青石庭院灯笼", Detail: "点亮江南小院夜色", Price: 25},
				{Id: "tea-pavilion", Kind: protocol.ShopItemKindDecoration, Title: "竹林茶亭", Detail: "提升团队每日休息士气", Price: 60},
			}
		}
	} else if len(raw.Payload) > 0 {
		var view protocol.FarmShopView
		if json.Unmarshal(raw.Payload, &view) == nil {
			pg.shopView = view
		}
	}
	pg.mu.Unlock()
	s.Bump()
	return err
}

// BuyShopItem purchases a shop catalog item via game.shop.buy.
func (pg *Page) BuyShopItem(s *shell.Shell, itemID string) error {
	if pg == nil || s == nil || s.Bridge == nil || itemID == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointGameShopBuy.Op(), protocol.ShopPurchaseRequest{Id: itemID})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmPurchaseFailed() + err.Error()
	} else {
		var view protocol.FarmShopView
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &view) == nil {
			pg.shopView = view
		}
		pg.lastMsg = locales.FarmPurchasedItem(itemID)
	}
	pg.mu.Unlock()
	s.Bump()
	return err
}

// ShareUpdateToChannel posts a live farm harvest update via channel.message.send.
func (pg *Page) ShareUpdateToChannel(s *shell.Shell, channelID, text string) error {
	if pg == nil || s == nil || s.Bridge == nil {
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
		pg.mu.Lock()
		text = fmt.Sprintf("江南农场战报：%d 金币 · 累计收获 %d 次", pg.shopView.Coins, pg.world.TotalHarvests)
		pg.mu.Unlock()
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{
		Id:   channelID,
		Text: text,
	})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmShareFailed() + err.Error()
	} else {
		pg.lastMsg = locales.FarmSharedToChannel(channelID)
	}
	pg.mu.Unlock()
	s.Bump()
	return err
}

// LoadRepoTemplates fetches issue templates for the active repo via repo.template.list.
func (pg *Page) LoadRepoTemplates(s *shell.Shell, repoID string) error {
	if pg == nil || s == nil || s.Bridge == nil {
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
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmTemplateFetchFailed() + err.Error()
	} else {
		var templates []protocol.IssueTemplate
		if len(raw.Payload) > 0 && json.Unmarshal(raw.Payload, &templates) == nil {
			names := make([]string, 0, len(templates))
			for _, t := range templates {
				names = append(names, t.Title)
			}
			pg.repoTemplates = names
		}
		pg.lastMsg = fmt.Sprintf("%s (%d)", locales.FarmSyncedTemplates(), len(pg.repoTemplates))
	}
	pg.mu.Unlock()
	s.Bump()
	return err
}

// Render mounts the reactive Farm route view inside the desktop Shell.
func (pg *Page) Render(s *shell.Shell) {
	myui.Dynamic(func() {
		s.TrackRev()
		shell.TrackSeqSig(s.FarmSeq)
		pg.renderBody(s)
	})
}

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

func resolveFarmHudPalette(p components.Palette, tod engine.TimeOfDay) farmHudPalette {
	base := p
	if !base.Dark && tod == engine.TimeNight {
		base = components.DarkPalette
	}
	return farmHudPalette{
		surface:  base.Elevated.Alpha(0.90),
		border:   base.Line,
		divider:  base.Line,
		ink:      base.Ink,
		muted:    base.Muted,
		hover:    base.Hover,
		activeBg: base.Accent,
		activeFg: base.OnAccent,
	}
}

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
				style.SingleLine(true),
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
			style.SingleLine(true),
		)
	})
}

func (pg *Page) renderBody(s *shell.Shell) {
	p := s.Env.Palette
	frame := s.Bridge.Farm()

	pg.mu.Lock()
	paused := pg.Paused
	if s.DioramaClockMS != nil {
		pg.world.SimTime = float32(*s.DioramaClockMS) / 1000.0
	}
	if frame.Seq != pg.lastSeq {
		pg.lastSeq = frame.Seq
		blocks.SyncFarmFrame(frame, pg.world)
	}
	tod := pg.world.TimeOfDay
	camPreset := pg.world.CamPreset
	rain := pg.world.RainEnabled
	harvests := pg.world.TotalHarvests
	shopOpen := pg.shopOpen
	shopItems := append([]protocol.ShopItem(nil), pg.shopView.Items...)
	tpls := append([]string(nil), pg.repoTemplates...)
	lastMsg := pg.lastMsg
	openIssue := pg.OnOpenIssue
	pg.mu.Unlock()

	coins := int64(75)
	if frame.Progress != nil && frame.Progress.Coins > 0 {
		coins = frame.Progress.Coins
	}
	hp := resolveFarmHudPalette(p, tod)

	myui.Box().
		Label("farm-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		OnPointer(func(ev myui.PointerEvent) {
			if ev.Kind != myui.PointerPress || ev.Button != 0 {
				return
			}
			pg.mu.Lock()
			out := pg.surface.Click(ev.X, ev.Y, pg.world)
			if out.Summary != "" {
				pg.lastMsg = out.Summary
			}
			pg.mu.Unlock()
			if out.Kind != engine.InteractNone {
				s.Bump()
			}
		}).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			pg.mu.Lock()
			active := pg.world.HasActiveMotion()
			if !paused && !components.MotionDisabled() && s.DioramaClockMS == nil {
				dt := float32(1.0 / 30.0)
				if !active {
					dt = float32(1.0 / 6.0)
				}
				pg.world.Update(dt)
			}
			pg.surface.Draw(painter, bounds, pg.world)
			pg.mu.Unlock()
			if !paused && !components.MotionDisabled() && s.DioramaClockMS == nil {
				if active {
					painter.AnimationFrameRate(30)
				} else {
					painter.AnimationFrameRate(6)
				}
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
					myui.Row().
						DragWindow().
						Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(10)).
						Children(func() {
							farmHudPill(hp, func() {
								myui.Textf("%d %s", coins, locales.FarmCoins()).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.ink),
									style.SingleLine(true),
								)
								farmHudDivider(hp)
								myui.Textf("%s %d/%d", locales.FarmToday(), min(harvests+2, 3), 3).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(400),
									style.TextColor(hp.muted),
									style.SingleLine(true),
								)
								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmShop(), "Tend First Plot", shopOpen, func() {
									pg.mu.Lock()
									outcome, err := pg.world.InteractPlot(0)
									if err != nil {
										pg.lastMsg = err.Error()
									} else if outcome != nil {
										pg.lastMsg = fmt.Sprintf("1 号田已照料（累计收获 %d 次）", pg.world.TotalHarvests)
									}
									pg.shopOpen = !pg.shopOpen
									openNow := pg.shopOpen
									pg.mu.Unlock()
									if openNow {
										_ = pg.LoadShop(s)
									} else {
										s.Bump()
									}
								})
							})

							farmHudPill(hp, func() {
								farmHudButton(hp, locales.FarmOverview(), "farm-view-full", camPreset == engine.CameraOverview, func() {
									pg.mu.Lock()
									pg.world.SetCameraPreset(engine.CameraOverview)
									pg.mu.Unlock()
									s.Bump()
								})
								farmHudButton(hp, locales.FarmVillage(), "farm-view-village", camPreset == engine.CameraVillage, func() {
									pg.mu.Lock()
									pg.world.SetCameraPreset(engine.CameraVillage)
									pg.mu.Unlock()
									s.Bump()
								})
								farmHudButton(hp, locales.FarmTown(), "farm-view-town", camPreset == engine.CameraTown, func() {
									pg.mu.Lock()
									pg.world.SetCameraPreset(engine.CameraTown)
									pg.mu.Unlock()
									s.Bump()
								})
								farmHudDivider(hp)

								todOptions := []struct {
									tod   engine.TimeOfDay
									label string
									text  string
								}{
									{engine.TimeDawn, "Dawn", locales.FarmDawn()},
									{engine.TimeNoon, "Day", locales.FarmDay()},
									{engine.TimeDusk, "Dusk", locales.FarmDusk()},
									{engine.TimeNight, "Night", locales.FarmNight()},
								}
								for _, opt := range todOptions {
									o := opt
									farmHudButton(hp, o.text, o.label, tod == o.tod, func() {
										pg.mu.Lock()
										pg.world.SetTimeOfDay(o.tod)
										pg.lastMsg = locales.FarmSkySwitched(o.text)
										pg.mu.Unlock()
										s.Bump()
									})
								}

								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmRain(), "Rain", rain, func() {
									pg.mu.Lock()
									pg.world.ToggleRain()
									pg.mu.Unlock()
									s.Bump()
								})
								farmHudDivider(hp)
								farmHudButton(hp, locales.FarmReset(), "farm-reset-camera", false, func() {
									pg.mu.Lock()
									pg.world.ResetCamera()
									pg.mu.Unlock()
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

					myui.Column().
						Style(style.PaddingLeft(220), style.Gap(20), style.Align(style.Start)).
						Children(func() {
							farmIssueCalloutChip(hp, p.Water, "#13 控制台接入 429 退避...", func() {
								if openIssue != nil {
									openIssue("iss-13")
								}
								s.Navigate(string(shell.RouteBoard))
							})
							myui.Box().Style(style.PaddingLeft(64)).Children(func() {
								farmIssueCalloutChip(hp, p.Wheat, "#5 Refresh Token 防重放锁...", func() {
									if openIssue != nil {
										openIssue("iss-5")
									}
									s.Navigate(string(shell.RouteBoard))
								})
							})
						})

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
										_ = pg.LoadShop(s)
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
												_ = pg.BuyShopItem(s, it.Id)
											})
										}
									})
								}
								myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
									farmHudButton(hp, locales.FarmShareToChannel(), "farm-share-channel", false, func() {
										_ = pg.ShareUpdateToChannel(s, "", "")
									})
									farmHudButton(hp, locales.FarmRepoTemplates(), "farm-repo-templates", false, func() {
										_ = pg.LoadRepoTemplates(s, "")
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
						myui.Box().Style(style.Height(1))
					}
				})
		})
}
