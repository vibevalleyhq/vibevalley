// Package farm implements the desktop 3D Low-Poly Jiangnan Server-Room Farm page.
package farm

import (
	"context"
	"fmt"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/blocks"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Page partitions the 3D Low-Poly Farm page into Three Tracks:
//   - Track 1 (1-layer leaf `*myui.Signal[bool]`): ShopOpen overlay visibility.
//   - Track 2 (page-scoped `hudRev` via `Shell.BumpLocal`): shop catalog, repo templates, and sky/HUD notices.
//   - Track 3 (retained `stageEl` + `world`/`surface` under `mu`): 30Hz/6Hz 3D diorama never wrapped in Dynamic.
type Page struct {
	mu           sync.Mutex
	hudRev       *myui.Signal[uint64]
	ShopOpen     *myui.Signal[bool]
	Paused       bool
	AudioEnabled bool
	SelectedPlot string

	stageEl       myui.Element
	world         *engine.World
	surface       *engine.Surface
	lastSeq       int64
	focus         engine.Plot
	focusIssueID  protocol.IssueId
	callout       myui.Rect
	lastMsg       string
	shopView      protocol.FarmShopView
	repoTemplates []string
}

// New constructs a Farm page initialized with the demo Jiangnan courtyard world and GPU surface.
func New() *Page {
	return &Page{
		hudRev:       myui.NewSignal(uint64(0)),
		ShopOpen:     myui.NewSignal(false),
		AudioEnabled: true,
		world:        engine.NewDemoWorld(),
		surface:      engine.NewSurface(),
		lastMsg:      "江南小院晴好",
	}
}

func (pg *Page) ensureSignals() {
	pg.mu.Lock()
	if pg.hudRev == nil {
		pg.hudRev = myui.NewSignal(uint64(0))
	}
	if pg.ShopOpen == nil {
		pg.ShopOpen = myui.NewSignal(false)
	}
	pg.mu.Unlock()
}

func (pg *Page) repaintStage() {
	pg.mu.Lock()
	el := pg.stageEl
	pg.mu.Unlock()
	if el.Valid() {
		el.Repaint()
	}
}

func (pg *Page) bumpHUD(s *shell.Shell) {
	pg.ensureSignals()
	s.BumpLocal(pg.hudRev)
	pg.repaintStage()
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
	view, err := shell.CallRPC[protocol.FarmShopView](context.Background(), s, protocol.EndpointGameShopList, nil)
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmShopSyncFailed() + err.Error()
		if len(pg.shopView.Items) == 0 {
			pg.shopView.Items = []protocol.ShopItem{
				{Id: "lantern-stone", Kind: protocol.ShopItemKindDecoration, Title: "青石庭院灯笼", Detail: "点亮江南小院夜色", Price: 25},
				{Id: "tea-pavilion", Kind: protocol.ShopItemKindDecoration, Title: "竹林茶亭", Detail: "提升团队每日休息士气", Price: 60},
			}
		}
	} else {
		pg.shopView = view
	}
	pg.mu.Unlock()
	pg.bumpHUD(s)
	return err
}

// BuyShopItem purchases a shop catalog item via game.shop.buy.
func (pg *Page) BuyShopItem(s *shell.Shell, itemID string) error {
	if pg == nil || s == nil || s.Bridge == nil || itemID == "" {
		return nil
	}
	view, err := shell.CallRPC[protocol.FarmShopView](context.Background(), s, protocol.EndpointGameShopBuy, protocol.ShopPurchaseRequest{Id: itemID})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmPurchaseFailed() + err.Error()
	} else {
		if view.Coins != 0 || len(view.Items) > 0 {
			pg.shopView = view
		}
		pg.lastMsg = locales.FarmPurchasedItem(itemID)
	}
	pg.mu.Unlock()
	pg.bumpHUD(s)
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
	pg.bumpHUD(s)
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
	templates, err := shell.CallRPC[[]protocol.IssueTemplate](context.Background(), s, protocol.EndpointRepoTemplateList, protocol.RepoTemplateListInput{Id: repoID})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmTemplateFetchFailed() + err.Error()
	} else {
		if len(templates) > 0 {
			names := make([]string, 0, len(templates))
			for _, t := range templates {
				names = append(names, t.Title)
			}
			pg.repoTemplates = names
		}
		pg.lastMsg = fmt.Sprintf("%s (%d)", locales.FarmSyncedTemplates(), len(pg.repoTemplates))
	}
	pg.mu.Unlock()
	pg.bumpHUD(s)
	return err
}

// Render mounts the retained 3D Farm stage once and scopes reactive updates strictly to the HUD overlay.
func (pg *Page) Render(s *shell.Shell) {
	pg.ensureSignals()
	myui.Effect(func() {
		shell.TrackSeqSig(s.FarmSeq)
		shell.TrackSeqSig(s.BoardSeq)
		pg.repaintStage()
	})
	pg.renderBody(s)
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

func resolveFarmHudPalette(p design.Palette, tod engine.TimeOfDay) farmHudPalette {
	base := p
	if !base.Dark && tod == engine.TimeNight {
		base = design.DarkPalette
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
				design.FontSans(),
				style.FontSize(11.5),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg),
				style.SingleLine(true),
			)
		})
}

func farmIssueCalloutChip(hp farmHudPalette, dotColor style.Color, label string, onClick func()) {
	btn := myui.ButtonBase().
		Label(label).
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
		design.StatusDot(6, dotColor)
		myui.Text(label).Style(
			design.FontSans(),
			style.FontSize(11.5),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(hp.ink),
			style.SingleLine(true),
		)
	})
}

// Only a plot present in both live slices may open an issue. The sample
// courtyard still gets a selectable marker when no live plots are available.
func waitingPlot(plots []engine.Plot, frame *protocol.FarmFrame, board *protocol.BoardSlice) (engine.Plot, protocol.IssueId) {
	for _, plot := range plots {
		if plot.Stage != engine.StageWaiting {
			continue
		}
		if len(frame.View.Plots) == 0 {
			return plot, ""
		}
		if _, live := frame.View.Plots[plot.IssueID]; !live || plot.IssueID == "" || board == nil {
			continue
		}
		for i := range board.Issues {
			issue := &board.Issues[i]
			if issue.Id == plot.IssueID {
				plot.Title = fmt.Sprintf("#%d %s", issue.Number, issue.Title)
				return plot, issue.Id
			}
		}
	}
	return engine.Plot{}, ""
}

var plotCalloutStyle = style.Of(design.FontSans(), style.FontSize(12), style.SingleLine(true))

// Keep the label attached to its bed at every camera preset. The page owns
// the workbench route, while the engine only supplies the projected point.
func plotCallout(p *myui.Painter, b myui.Rect, anchor myui.Point, hp farmHudPalette, dot style.Color, label string) myui.Rect {
	if !b.Contains(anchor) {
		return myui.Rect{}
	}
	l := p.ShapeText(label, plotCalloutStyle, 180)
	if l == nil {
		return myui.Rect{}
	}
	box := myui.Rect{X: anchor.X + 32, Y: anchor.Y - 16, W: l.Width + 28, H: l.Height + 12}
	end := box.X
	if box.X+box.W > b.X+b.W-8 {
		box.X = anchor.X - 32 - box.W
		end = box.X + box.W
	}
	if box.X < b.X || box.Y < b.Y+46 || box.Y+box.H > b.Y+b.H {
		return myui.Rect{}
	}
	p.Line(anchor.X, anchor.Y, end, box.Y+box.H/2, 1.5, hp.muted)
	p.Fill(myui.Rect{X: anchor.X - 3, Y: anchor.Y - 3, W: 6, H: 6}, dot, 3)
	p.Fill(box, hp.surface, 8)
	p.Border(box, hp.border, 1, 8)
	p.Text(l, box.X+14, box.Y+6, hp.ink)
	// Match the element-local coordinates delivered by OnPointer.
	box.X -= b.X
	box.Y -= b.Y
	return box
}

func farmProgressLabels(progress *protocol.Progress) (string, string) {
	if progress == nil {
		return "—", "—"
	}
	daily := "—"
	if progress.Daily != nil {
		done := 0
		for _, task := range progress.Daily.Tasks {
			if task.Completed {
				done++
			}
		}
		daily = fmt.Sprintf("%d/%d", done, len(progress.Daily.Tasks))
	}
	return fmt.Sprint(progress.Coins), daily
}

func (pg *Page) syncLiveSlicesLocked(s *shell.Shell, shopOpen bool) (*protocol.FarmFrame, *protocol.BoardSlice) {
	var frame *protocol.FarmFrame
	var board *protocol.BoardSlice
	if s != nil && s.Bridge != nil {
		frame = s.Bridge.Farm()
		board = s.Bridge.Board()
	}
	if frame == nil {
		frame = &protocol.FarmFrame{}
	}
	if s != nil && s.DioramaClockMS != nil {
		pg.world.SimTime = float32(*s.DioramaClockMS) / 1000.0
	}
	if frame.Seq != pg.lastSeq {
		pg.lastSeq = frame.Seq
		blocks.SyncFarmFrame(frame, pg.world)
	}
	pg.focus = engine.Plot{}
	pg.focusIssueID = ""
	if !shopOpen {
		pg.focus, pg.focusIssueID = waitingPlot(pg.world.Plots, frame, board)
	}
	return frame, board
}

func (pg *Page) renderBody(s *shell.Shell) {
	myui.Box().
		Label("farm-view").
		Ref(&pg.stageEl).
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(s.Env.Palette.Page),
			style.Overflow(style.Clip),
		).
		OnPointer(func(ev myui.PointerEvent) {
			if ev.Kind != myui.PointerPress || ev.Button != 0 {
				return
			}
			pg.mu.Lock()
			focus := pg.focus
			issueID := pg.focusIssueID
			if focus.Title != "" && pg.callout.Contains(myui.Point{X: ev.X, Y: ev.Y}) {
				pg.world.SelectedPlot = focus.Index
				pg.mu.Unlock()
				if issueID != "" {
					s.OpenTarget(shell.RouteBoard, issueID)
				} else {
					pg.bumpHUD(s)
				}
				return
			}
			out := pg.surface.Click(ev.X, ev.Y, pg.world)
			if out.Summary != "" {
				pg.lastMsg = out.Summary
			}
			pg.mu.Unlock()
			if out.Kind != engine.InteractNone {
				pg.bumpHUD(s)
			}
		}).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			shopOpen := pg.ShopOpen.Peek()
			p := s.Env.Palette
			pg.mu.Lock()
			paused := pg.Paused
			pg.syncLiveSlicesLocked(s, shopOpen)
			tod := pg.world.TimeOfDay
			focus := pg.focus
			active := pg.world.HasActiveMotion()
			if !paused && !design.MotionDisabled() && s.DioramaClockMS == nil {
				dt := float32(1.0 / 30.0)
				if !active {
					dt = float32(1.0 / 6.0)
				}
				pg.world.Update(dt)
			}
			pg.surface.Draw(painter, bounds, pg.world)
			hp := resolveFarmHudPalette(p, tod)
			pg.callout = myui.Rect{}
			if focus.Title != "" {
				pg.callout = plotCallout(painter, bounds, pg.surface.PlotAnchor(focus), hp, p.Wheat, focus.Title)
			}
			pg.mu.Unlock()
			if !paused && !design.MotionDisabled() && s.DioramaClockMS == nil {
				if active {
					painter.AnimationFrameRate(30)
				} else {
					painter.AnimationFrameRate(6)
				}
			}
		}).
		Children(func() {
			myui.Dynamic(func() {
				s.TrackSlices(protocol.SliceMaskFarm | protocol.SliceMaskBoard)
				shell.TrackLocal(pg.hudRev)
				shopOpen := pg.ShopOpen.Get()
				p := s.Env.Palette

				pg.mu.Lock()
				frame, board := pg.syncLiveSlicesLocked(s, shopOpen)
				tod := pg.world.TimeOfDay
				camPreset := pg.world.CamPreset
				rain := pg.world.RainEnabled
				shopItems := append([]protocol.ShopItem(nil), pg.shopView.Items...)
				tpls := append([]string(nil), pg.repoTemplates...)
				lastMsg := pg.lastMsg
				issueID := pg.focusIssueID
				pg.mu.Unlock()

				coins, daily := farmProgressLabels(frame.Progress)
				hp := resolveFarmHudPalette(p, tod)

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
									myui.Textf("%s %s", coins, locales.FarmCoins()).Style(
										design.FontSans(),
										style.FontSize(11.5),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(hp.ink),
										style.SingleLine(true),
									)
									farmHudDivider(hp)
									myui.Textf("%s %s", locales.FarmToday(), daily).Style(
										design.FontSans(),
										style.FontSize(11.5),
										style.FontWeight(design.FontWeightRegular),
										style.TextColor(hp.muted),
										style.SingleLine(true),
									)
									farmHudDivider(hp)
									farmHudButton(hp, locales.FarmShop(), locales.FarmShop(), shopOpen, func() {
										openNow := !pg.ShopOpen.Peek()
										pg.ShopOpen.Set(openNow)
										if openNow {
											_ = pg.LoadShop(s)
										} else {
											pg.repaintStage()
										}
									})
								})

								farmHudPill(hp, func() {
									farmHudButton(hp, locales.FarmOverview(), "farm-view-full", camPreset == engine.CameraOverview, func() {
										pg.mu.Lock()
										pg.world.SetCameraPreset(engine.CameraOverview)
										pg.mu.Unlock()
										pg.bumpHUD(s)
									})
									farmHudButton(hp, locales.FarmVillage(), "farm-view-village", camPreset == engine.CameraVillage, func() {
										pg.mu.Lock()
										pg.world.SetCameraPreset(engine.CameraVillage)
										pg.mu.Unlock()
										pg.bumpHUD(s)
									})
									farmHudButton(hp, locales.FarmTown(), "farm-view-town", camPreset == engine.CameraTown, func() {
										pg.mu.Lock()
										pg.world.SetCameraPreset(engine.CameraTown)
										pg.mu.Unlock()
										pg.bumpHUD(s)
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
											pg.bumpHUD(s)
										})
									}

									farmHudDivider(hp)
									farmHudButton(hp, locales.FarmRain(), "Rain", rain, func() {
										pg.mu.Lock()
										pg.world.ToggleRain()
										pg.mu.Unlock()
										pg.bumpHUD(s)
									})
									farmHudDivider(hp)
									farmHudButton(hp, locales.FarmReset(), "farm-reset-camera", false, func() {
										pg.mu.Lock()
										pg.world.ResetCamera()
										pg.mu.Unlock()
										pg.bumpHUD(s)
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
										design.Text(locales.FarmCourtyardStall(), design.RoleHeading, p, style.TextColor(hp.ink))
										farmHudButton(hp, locales.CommonRefresh(), "farm-shop-refresh", false, func() {
											_ = pg.LoadShop(s)
										})
									})
									for _, item := range shopItems {
										it := item
										myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
											myui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
												design.Text(it.Title, design.RoleMuted, p, style.TextColor(hp.ink))
												myui.Textf("%s · %d %s", it.Detail, it.Price, locales.FarmCoins()).Style(design.FontSans(), style.FontSize(11), style.TextColor(hp.muted))
											})
											if it.Owned {
												design.Text(locales.FarmOwned(), design.RoleCaption, p, style.TextColor(hp.muted))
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
											design.FontSans(),
											style.FontSize(11),
											style.TextColor(hp.muted),
										)
									}
									if lastMsg != "" {
										design.Text(lastMsg, design.RoleCaption, p, style.TextColor(hp.muted))
									}
								})
						} else if board != nil {
							myui.Column().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
								shown := 0
								if issueID != "" {
									shown++
								}
								for i := range board.Issues {
									issue := &board.Issues[i]
									if issue.Id == "" || issue.Id == issueID {
										continue
									}
									var color style.Color
									switch issue.Stage.State {
									case protocol.IssueStageKindWorking:
										color = p.Water
									case protocol.IssueStageKindReviewing, protocol.IssueStageKindAsking:
										color = p.Wheat
									case protocol.IssueStageKindStuck:
										color = p.Berry
									default:
										continue
									}
									title := []rune(issue.Title)
									if len(title) > 24 {
										title = append(title[:23], '…')
									}
									farmIssueCalloutChip(hp, color, fmt.Sprintf("#%d %s", issue.Number, string(title)), func() {
										s.OpenTarget(shell.RouteBoard, issue.Id)
									})
									shown++
									if shown == 2 {
										break
									}
								}
							})
						}
					})
			})
		})
}
