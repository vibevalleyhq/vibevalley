// Package farm implements the desktop 3D Low-Poly Jiangnan Server-Room Farm page.
package farm

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	farmcomp "vibevalley.dev/vibevalley/gui/components/farm"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/engine/input"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Page partitions the 3D Low-Poly Farm page into Three Tracks:
//   - Track 1 (1-layer leaf `*myui.Signal[bool]`): ShopOpen overlay visibility.
//   - Track 2 (page-scoped `hudRev` via `Shell.BumpLocal`): shop catalog, repo templates, and sky/HUD notices.
//   - Track 3 (retained `stageEl` + `world`/`surface` under `mu`): 30Hz/6Hz 3D diorama never wrapped in Dynamic.
type Page struct {
	mu             sync.Mutex
	hudRev         *myui.Signal[uint64]
	ShopOpen       *myui.Signal[bool]
	Paused         bool
	AudioEnabled   bool
	selectedWorker string

	stageEl       myui.Element
	world         *engine.World
	surface       *engine.Surface
	lastFrame     *protocol.FarmFrame
	hover         string
	focus         engine.Plot
	focusIssueID  protocol.IssueId
	callout       myui.Rect
	lastMsg       string
	shopScroll    *myui.ScrollState
	shopView      protocol.FarmShopView
	shopBusy      bool
	repoTemplates []string
}

// New constructs a Farm page initialized with an empty courtyard and GPU surface.
func New() *Page {
	return &Page{
		hudRev:       myui.NewSignal(uint64(0)),
		ShopOpen:     myui.NewSignal(false),
		AudioEnabled: true,
		world:        engine.NewWorld(),
		shopScroll:   myui.NewScrollState(),
		surface:      engine.NewValleySurface(),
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
	if pg.shopScroll == nil {
		pg.shopScroll = myui.NewScrollState()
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

// Only one shop action owns the catalog and notice at a time. A late
// refresh cannot undo a purchase, and repeated clicks cannot spend twice.
// The shell dispatches the result back onto the UI thread.
func runShopAction[T any](pg *Page, s *shell.Shell, ep protocol.EndpointId, req any, apply func(T, error) string) bool {
	if pg == nil || s == nil || s.Bridge == nil {
		return false
	}
	pg.mu.Lock()
	if pg.shopBusy {
		pg.mu.Unlock()
		return false
	}
	pg.shopBusy = true
	pg.lastMsg = ""
	pg.mu.Unlock()
	s.BumpLocal(pg.hudRev)

	shell.RequestServer(s, ep.Op(), 10*time.Second, ep, req, func(reply T, err error) {
		pg.mu.Lock()
		pg.shopBusy = false
		pg.lastMsg = apply(reply, err)
		pg.mu.Unlock()
		s.BumpLocal(pg.hudRev)
	})
	return true
}

// LoadShop starts a catalog refresh if the shop is free.
func (pg *Page) LoadShop(s *shell.Shell) bool {
	return runShopAction(pg, s, protocol.EndpointGameShopList, nil, func(view protocol.FarmShopView, err error) string {
		if err != nil {
			return locales.FarmShopSyncFailed() + err.Error()
		}
		pg.shopView = view
		return ""
	})
}

// BuyShopItem reports whether a purchase request was started.
func (pg *Page) BuyShopItem(s *shell.Shell, itemID string) bool {
	if itemID == "" {
		return false
	}
	req := protocol.ShopPurchaseRequest{Id: itemID}
	return runShopAction(pg, s, protocol.EndpointGameShopBuy, req, func(view protocol.FarmShopView, err error) string {
		if err != nil {
			return locales.FarmPurchaseFailed() + err.Error()
		}
		pg.shopView = view
		for _, item := range view.Items {
			if item.Id == itemID {
				return locales.FarmPurchasedItem(item.Title)
			}
		}
		return locales.FarmPurchasedItem(itemID)
	})
}

// ShareUpdateToChannel sends exactly the text and destination confirmed in the preview.
func (pg *Page) ShareUpdateToChannel(s *shell.Shell, req protocol.SayRequest, done func(error)) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(req.Id) == "" || strings.TrimSpace(req.Text) == "" || req.SendKey == nil || *req.SendKey == "" {
		done(errors.New("missing channel, report or send key"))
		return
	}
	shell.RequestServer(s, "farm-share", 10*time.Second, protocol.EndpointChannelMessageSend, req, func(_ struct{}, err error) {
		done(err)
		if err == nil {
			pg.mu.Lock()
			pg.lastMsg = locales.FarmSharedToChannel(req.Id)
			pg.mu.Unlock()
			s.BumpLocal(pg.hudRev)
		}
	})
}

// LoadRepoTemplates requests the templates grouped by the repository service.
func (pg *Page) LoadRepoTemplates(s *shell.Shell, repoID string) bool {
	if pg == nil || s == nil || s.Bridge == nil {
		return false
	}
	if strings.TrimSpace(repoID) == "" {
		pg.mu.Lock()
		pg.repoTemplates = nil
		pg.lastMsg = locales.FarmAttachRepo()
		pg.mu.Unlock()
		s.BumpLocal(pg.hudRev)
		return false
	}
	req := protocol.RepoTemplateListInput{Id: repoID}
	return runShopAction(pg, s, protocol.EndpointRepoTemplateList, req, func(templates protocol.RepoTemplates, err error) string {
		if err != nil {
			return locales.FarmTemplateFetchFailed() + err.Error()
		}
		pg.repoTemplates = nil
		for _, kind := range templates.Kinds {
			for _, t := range kind.Templates {
				pg.repoTemplates = append(pg.repoTemplates, t.Title)
			}
		}
		return fmt.Sprintf("%s (%d)", locales.FarmSyncedTemplates(), len(pg.repoTemplates))
	})
}

// Render mounts the retained 3D Farm stage once and scopes reactive updates strictly to the HUD overlay.
func (pg *Page) Render(s *shell.Shell) {
	pg.ensureSignals()
	myui.Effect(func() {
		shell.TrackSeqSig(s.FarmSeq)
		shell.TrackSeqSig(s.BoardSeq)
		_ = pg.ShopOpen.Get()
		pg.repaintStage()
	})
	pg.renderBody(s)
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
			style.BorderColor(plotOutline(hp)),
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

// farmFocus chooses a single visible marker. Hovering a bed takes priority
// over the default attention order. Only board-backed IDs can open a detail.
func farmFocus(plots []engine.Plot, frame *protocol.FarmFrame, board *protocol.BoardSlice, hover string) (engine.Plot, protocol.IssueId) {
	if board == nil || frame == nil || len(frame.View.Plots) == 0 {
		return engine.Plot{}, ""
	}
	var best engine.Plot
	rank := 9
	for _, plot := range plots {
		pv, ok := frame.View.Plots[plot.IssueID]
		if !ok || plot.IssueID == "" {
			continue
		}
		r := 6
		switch pv.Stage {
		case protocol.IssueStageKindAsking:
			r = 1
		case protocol.IssueStageKindStuck:
			r = 2
		case protocol.IssueStageKindReviewing:
			r = 3
		case protocol.IssueStageKindWorking:
			r = 4
		case protocol.IssueStageKindQueued:
			r = 5
		}
		if plot.IssueID == hover {
			r = 0
		}
		if r < rank {
			best, rank = plot, r
		}
	}
	if best.IssueID != "" && liveIssue(board, best.IssueID) {
		return best, best.IssueID
	}
	return engine.Plot{}, ""
}

func liveIssue(board *protocol.BoardSlice, id protocol.IssueId) bool {
	if board != nil && id != "" {
		for i := range board.Issues {
			if issue := &board.Issues[i]; issue.Id == id {
				return !issue.Status.IsClosed()
			}
		}
	}
	return false
}

func plotOutline(p design.Palette) style.Color {
	if p.Dark {
		return p.Ink.Alpha(.8)
	}
	return p.LineStrong
}

var plotCalloutStyle = style.Of(design.FontSans(), style.FontSize(13), style.FontWeight(design.FontWeightMedium), style.SingleLine(true))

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
	p.Line(anchor.X, anchor.Y, end, box.Y+box.H/2, 2, hp.Ink)
	p.Fill(myui.Rect{X: anchor.X - 5, Y: anchor.Y - 5, W: 10, H: 10}, hp.Elevated, 5)
	p.Fill(myui.Rect{X: anchor.X - 3, Y: anchor.Y - 3, W: 6, H: 6}, dot, 3)
	p.Fill(box, hp.Elevated, 8)
	p.Border(box, plotOutline(hp), 1.5, 8)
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
	return strconv.FormatInt(progress.Coins, 10), daily
}

func (pg *Page) syncLiveSlicesLocked(s *shell.Shell, shopOpen bool) (*protocol.FarmFrame, *protocol.BoardSlice) {
	var frame *protocol.FarmFrame
	var board *protocol.BoardSlice
	if s != nil && s.Bridge != nil {
		frame = s.Bridge.Farm()
		board = s.Bridge.Board()
	}
	if s != nil && s.DioramaClockMS != nil {
		pg.world.SimTime = float32(*s.DioramaClockMS) / 1000.0
	}
	if frame != pg.lastFrame {
		pg.lastFrame = frame
		farmcomp.SyncFarmFrame(frame, pg.world)
	}
	if frame == nil {
		frame = &protocol.FarmFrame{}
	}
	pg.focus = engine.Plot{}
	pg.focusIssueID = ""
	if !shopOpen {
		target := pg.hover
		if i := pg.world.SelectedPlot; target == "" && i >= 0 && i < len(pg.world.Plots) {
			target = pg.world.Plots[i].IssueID
		}
		pg.focus, pg.focusIssueID = farmFocus(pg.world.Plots, frame, board, target)
	}
	return frame, board
}

func (pg *Page) renderBody(s *shell.Shell) {
	cursor := myui.NewSignal(style.CursorDefault)
	hint := myui.NewSignal("")
	stage := myui.Box().Group().
		Label("farm-view").
		Ref(&pg.stageEl).
		Style(
			style.Grow(1),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(s.Env.Palette.Page),
			style.Cursor(cursor),
			style.Overflow(style.Clip),
		).
		OnPointerMove(func(x, y float32) {
			prompt, actionable := "", false
			if !pg.ShopOpen.Peek() {
				pg.mu.Lock()
				previous := pg.hover
				prompt, actionable = pg.describeHit(s, x, y)
				moved := previous != pg.hover
				pg.mu.Unlock()
				if moved {
					pg.repaintStage()
				}
			}
			hint.Set(prompt)
			if actionable {
				cursor.Set(style.CursorPointer)
			} else {
				cursor.Set(style.CursorDefault)
			}
		}).
		OnPointer(func(ev myui.PointerEvent) {
			if pg.ShopOpen.Peek() || ev.Kind != myui.PointerPress || ev.Button != 0 {
				return
			}
			pg.mu.Lock()
			focus := pg.focus
			issueID := pg.focusIssueID
			camPreset := pg.world.CamPreset
			if focus.Title != "" && pg.callout.Contains(myui.Point{X: ev.X, Y: ev.Y}) {
				pg.world.SelectedPlot = focus.Index
				pg.mu.Unlock()
				if s.Bridge != nil && liveIssue(s.Bridge.Board(), issueID) {
					s.OpenTarget(shell.RouteBoard, issueID)
				}
				return
			}
			if district, hit := pg.surface.DistrictAt(ev.X, ev.Y, pg.world); hit && district != camPreset {
				pg.world.SetCameraPreset(district)
				pg.mu.Unlock()
				pg.bumpHUD(s)
				return
			}
			out := pg.surface.Click(ev.X, ev.Y, pg.world)
			if out.Kind == engine.InteractHelper {
				pg.selectedWorker = out.ID
			}
			pg.mu.Unlock()
			if out.Kind == engine.InteractPlot && s.Bridge != nil && liveIssue(s.Bridge.Board(), out.ID) {
				s.OpenTarget(shell.RouteBoard, out.ID)
				return
			}
			if out.Kind != engine.InteractNone {
				pg.bumpHUD(s)
			}
		}).
		Draw(func(painter *myui.Painter, bounds myui.Rect) {
			shopOpen := pg.ShopOpen.Peek()
			p := s.Env.Palette
			pg.mu.Lock()
			paused := pg.Paused
			frame, _ := pg.syncLiveSlicesLocked(s, shopOpen)
			tod := pg.world.TimeOfDay
			focus := pg.focus
			pg.surface.DrawLive(painter, bounds, pg.world, !paused && !design.MotionDisabled() && s.DioramaClockMS == nil)
			hp := p
			if tod == engine.TimeNight {
				hp = design.DarkPalette
			}
			pg.callout = myui.Rect{}
			if focus.Title != "" {
				pv := frame.View.Plots[focus.IssueID]
				text := farmIssueLabel(pv)
				pg.callout = plotCallout(painter, bounds, pg.surface.PlotAnchor(focus), hp, farmColor(pv.Stage, hp), text)
			}
			pg.mu.Unlock()
		})
	size, window := stage.Size(), myui.Current().Size()
	// An element reports its measured size after layout. Estimate the first frame
	// from the shell so the HUD stays unclipped and clickable on navigation.
	layout := myui.NewMemo(func() hudLayout {
		w := size.Get().Width
		if w == 0 {
			w = window.Get().Width
			if s != nil && s.SidebarSig != nil && s.SidebarSig.Get() {
				w -= shell.ResponsiveLayoutForWidth(w).RailWidth
			}
			if s != nil && s.SplitSig != nil && s.SplitSig.Get() {
				ratio := float32(0.5)
				if s.SplitRatioSig != nil && s.SplitRatioSig.Get() > 0 {
					ratio = s.SplitRatioSig.Get()
				}
				w *= ratio
			}
		}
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
		preview := shell.ShareToChannel(s.Env.Palette, locales.FarmShareToChannel(), func() []protocol.Channel {
			if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
				return collab.Chat.Channels
			}
			return nil
		}, func(req protocol.SayRequest, done func(error)) { pg.ShareUpdateToChannel(s, req, done) })
		chooseRepo := pg.templatePicker(s, s.Env.Palette)
		myui.Dynamic(func() {
			s.TrackSlices(protocol.SliceMaskFarm | protocol.SliceMaskBoard)
			shell.TrackLocal(pg.hudRev)
			shopOpen := pg.ShopOpen.Get()
			curLayout := layout.Get()
			p := s.Env.Palette

			pg.mu.Lock()
			frame, board := pg.syncLiveSlicesLocked(s, shopOpen)
			tod := pg.world.TimeOfDay
			camPreset := pg.world.CamPreset
			rain := pg.world.RainEnabled
			shopItems := append([]protocol.ShopItem(nil), pg.shopView.Items...)
			tpls := append([]string(nil), pg.repoTemplates...)
			lastMsg, busy := pg.lastMsg, pg.shopBusy
			selectedWorker, focusID := pg.selectedWorker, pg.focusIssueID
			pg.mu.Unlock()

			coins, daily := farmProgressLabels(frame.Progress)
			hp := p
			if tod == engine.TimeNight {
				hp = design.DarkPalette
			}

			myui.Column().
				Label("pixelcore-stage").
				Style(
					style.Width(style.Percent(100)), style.Height(style.Percent(100)),
					style.Padding(16), style.Gap(10),
				).Children(func() {
				camera := func() { pg.cameraControls(s, hp, camPreset, curLayout) }
				myui.Row().DragWindow().Style(
					style.Width(style.Percent(100)), style.NoShrink(true),
					style.Align(style.Center), style.Justify(style.SpaceBetween),
				).Children(func() {
					hudSide(style.Start, func() { pg.wallet(s, hp, coins, daily, shopOpen, curLayout) })
					if curLayout == hudWide {
						camera()
					}
					hudSide(style.End, func() { pg.weather(s, hp, tod, rain, curLayout) })
				})
				if shopOpen {
					// Reserve the space above the scene tools without stretching a short catalog.
					myui.Column().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
						pg.shop(s, hp, shopItems, tpls, lastMsg, busy, preview, chooseRepo)
					})
				} else {
					myui.Box().Style(style.Grow(1))
					pg.sceneReadout(s, hp, frame, board, focusID, selectedWorker, camPreset, hint)
				}
				myui.Row().Style(
					style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center),
				).Children(func() {
					if curLayout != hudWide {
						camera()
					}
					myui.Box().Style(style.Grow(1))
					hudTools(s, hp, curLayout)
				})
			})
		})
	})
}

// describeHit mirrors the click priority: floating issue, camera target, then courtyard object.
// The caller holds pg.mu so picking and the hover label refer to one frame.
func (pg *Page) describeHit(s *shell.Shell, x, y float32) (string, bool) {
	if pg.lastFrame != nil && pg.focusIssueID != "" && pg.callout.Contains(myui.Point{X: x, Y: y}) {
		if pv, ok := pg.lastFrame.View.Plots[pg.focusIssueID]; ok {
			return locales.FarmOpenIssue(strconv.FormatInt(pv.Number, 10)), true
		}
	}
	pg.hover = ""
	if district, hit := pg.surface.DistrictAt(x, y, pg.world); hit {
		label := cameraTitle(district)
		if district == pg.world.CamPreset {
			return locales.FarmScenicView(label), false
		}
		return locales.FarmSwitchView(label), true
	}
	hit := pg.surface.HitAt(x, y, pg.world)
	switch hit.Kind {
	case input.TargetPlot:
		if pg.lastFrame != nil && liveIssue(s.Bridge.Board(), hit.ID) {
			if pv, ok := pg.lastFrame.View.Plots[hit.ID]; ok {
				pg.hover = hit.ID
				return locales.FarmOpenIssue(strconv.FormatInt(pv.Number, 10)), true
			}
		}
	case input.TargetBuilding:
		return locales.FarmFocusBuilding() + " · " + hit.Label, true
	case input.TargetHelper:
		return locales.FarmFocusHelper() + " · " + hit.Label, true
	}
	return "", false
}
