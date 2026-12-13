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

// Page owns the 3D Low-Poly Farm world, GPU surface, shop drawer state, and HUD callbacks.
type Page struct {
	mu           sync.Mutex
	Paused       bool
	AudioEnabled bool
	SelectedPlot string

	world         *engine.World
	surface       *engine.Surface
	lastSeq       int64
	callout       myui.Rect
	lastMsg       string
	shopOpen      bool
	shopScroll    *myui.ScrollState
	shopView      protocol.FarmShopView
	repoTemplates []string
}

// New constructs a Farm page initialized with the demo Jiangnan courtyard world and GPU surface.
func New() *Page {
	return &Page{
		AudioEnabled: true,
		world:        engine.NewDemoWorld(),
		shopScroll:   myui.NewScrollState(),
		surface:      engine.NewValleySurface(),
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
	view, err := shell.CallRPC[protocol.FarmShopView](context.Background(), s, protocol.EndpointGameShopList, nil)
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmShopSyncFailed() + err.Error()
	} else {
		pg.shopView = view
		pg.lastMsg = ""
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
	view, err := shell.CallRPC[protocol.FarmShopView](context.Background(), s, protocol.EndpointGameShopBuy, protocol.ShopPurchaseRequest{Id: itemID})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmPurchaseFailed() + err.Error()
	} else {
		if view.Coins != 0 || len(view.Items) > 0 {
			pg.shopView = view
		}
		name := itemID
		for _, item := range pg.shopView.Items {
			if item.Id == itemID {
				name = item.Title
				break
			}
		}
		pg.lastMsg = locales.FarmPurchasedItem(name)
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
	templates, err := shell.CallRPC[[]protocol.IssueTemplate](context.Background(), s, protocol.EndpointRepoTemplateList, protocol.RepoTemplateListInput{Id: repoID})
	pg.mu.Lock()
	if err != nil {
		pg.lastMsg = locales.FarmTemplateFetchFailed() + err.Error()
	} else {
		pg.repoTemplates = make([]string, 0, len(templates))
		for _, t := range templates {
			pg.repoTemplates = append(pg.repoTemplates, t.Title)
		}
		pg.lastMsg = fmt.Sprintf("%s (%d)", locales.FarmSyncedTemplates(), len(pg.repoTemplates))
	}
	pg.mu.Unlock()
	s.Bump()
	return err
}

// Render mounts the reactive Farm route view inside the desktop Shell.
func (pg *Page) Render(s *shell.Shell) {
	stage := myui.Box().Label("pixelcore-stage").Style(
		style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)),
	)
	size := stage.Size()
	// Use the farm pane's width, including when a split pane shares the window.
	layout := myui.NewMemo(func() hudLayout {
		w := size.Get().Width
		switch {
		case w > 0 && w < 670:
			return hudCompact
		case w > 0 && w < 1200:
			return hudTwoRows
		default:
			return hudWide
		}
	})
	stage.Children(func() {
		myui.Dynamic(func() {
			s.TrackSlices(protocol.SliceMaskFarm | protocol.SliceMaskBoard)
			pg.renderBody(s, layout.Get())
		})
	})
}

func farmIssueCalloutChip(hp design.Palette, dotColor style.Color, label string, onClick func()) {
	btn := myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.PaddingX(9),
			style.PaddingY(4),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(8),
			style.Background(hp.Elevated),
			style.BorderWidth(1),
			style.BorderColor(hp.Line),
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
			style.TextColor(hp.Ink),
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
func plotCallout(p *myui.Painter, b myui.Rect, anchor myui.Point, hp design.Palette, dot style.Color, label string) myui.Rect {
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
	if box.X < b.X || box.Y < b.Y+60 || box.Y+box.H > b.Y+b.H {
		return myui.Rect{}
	}
	p.Line(anchor.X, anchor.Y, end, box.Y+box.H/2, 1.5, hp.Muted)
	p.Fill(myui.Rect{X: anchor.X - 3, Y: anchor.Y - 3, W: 6, H: 6}, dot, 3)
	p.Fill(box, hp.Elevated, 8)
	p.Border(box, hp.Line, 1, 8)
	p.Text(l, box.X+14, box.Y+6, hp.Ink)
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

func (pg *Page) renderBody(s *shell.Shell, layout hudLayout) {
	p := s.Env.Palette
	frame := s.Bridge.Farm()
	board := s.Bridge.Board()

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
	shopOpen := pg.shopOpen
	shopItems := append([]protocol.ShopItem(nil), pg.shopView.Items...)
	tpls := append([]string(nil), pg.repoTemplates...)
	lastMsg := pg.lastMsg
	var focus engine.Plot
	var issueID protocol.IssueId
	if !shopOpen {
		focus, issueID = waitingPlot(pg.world.Plots, frame, board)
	}
	pg.mu.Unlock()

	coins, daily := farmProgressLabels(frame.Progress)
	hp := p
	if tod == engine.TimeNight {
		hp = design.DarkPalette
	}

	cursor := myui.NewSignal(style.CursorDefault)
	myui.Box().
		Label("farm-view").
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
			style.Cursor(cursor),
			style.Overflow(style.Clip),
		).
		OnPointerMove(func(x, y float32) {
			if shopOpen {
				return
			}
			pg.mu.Lock()
			onCallout := focus.Title != "" && pg.callout.Contains(myui.Point{X: x, Y: y})
			district, hit := pg.surface.DistrictAt(x, y, pg.world)
			pg.mu.Unlock()
			if onCallout || (hit && district != camPreset) {
				cursor.Set(style.CursorPointer)
			} else {
				cursor.Set(style.CursorDefault)
			}
		}).
		OnPointer(func(ev myui.PointerEvent) {
			if shopOpen || ev.Kind != myui.PointerPress || ev.Button != 0 {
				return
			}
			pg.mu.Lock()
			if focus.Title != "" && pg.callout.Contains(myui.Point{X: ev.X, Y: ev.Y}) {
				pg.world.SelectedPlot = focus.Index
				pg.mu.Unlock()
				if issueID != "" {
					s.OpenTarget(shell.RouteBoard, issueID)
				} else {
					s.Bump()
				}
				return
			}
			if district, hit := pg.surface.DistrictAt(ev.X, ev.Y, pg.world); hit && district != camPreset {
				pg.world.SetCameraPreset(district)
				pg.mu.Unlock()
				s.Bump()
				return
			}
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
			if !paused && !design.MotionDisabled() && s.DioramaClockMS == nil {
				dt := float32(1.0 / 30.0)
				if !active {
					dt = float32(1.0 / 6.0)
				}
				pg.world.Update(dt)
			}
			pg.surface.Draw(painter, bounds, pg.world)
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
			myui.Column().Style(
				style.Width(style.Percent(100)), style.Height(style.Percent(100)),
				style.Padding(16), style.Gap(10),
			).Children(func() {
				camera := func() { pg.cameraControls(s, hp, camPreset, layout) }
				myui.Row().DragWindow().Style(
					style.Width(style.Percent(100)), style.NoShrink(true),
					style.Align(style.Center), style.Justify(style.SpaceBetween),
				).Children(func() {
					hudSide(style.Start, func() { pg.wallet(s, hp, coins, daily, shopOpen, layout) })
					if layout == hudWide {
						camera()
					}
					hudSide(style.End, func() { pg.weather(s, hp, tod, rain, layout) })
				})
				if shopOpen {
					pg.shop(s, hp, shopItems, tpls, lastMsg)
				} else {
					myui.Box().Style(style.Grow(1))
					if board != nil {
						myui.Column().Style(style.Gap(8), style.Align(style.Start)).Children(func() {
							// Reserve one of the two issue slots for the projected live marker.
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
				}
				myui.Row().Style(
					style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center),
				).Children(func() {
					if layout != hudWide {
						camera()
					}
					myui.Box().Style(style.Grow(1))
					hudTools(s, hp, layout)
				})
			})
		})
}
