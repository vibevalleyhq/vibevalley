// Package views is Layer 4 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It implements every workbench view in pure Go on github.com/egoist/mygo@v1.0.0-beta.4, kit/ui,
// and lock-free StateFeed slices from internal/desktop/bridge.
package views

import (
	"context"
	"fmt"
	"math"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/bridge"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// RouteRenderer renders a full workbench route inside the Shell's main content pane.
type RouteRenderer func(w *Workbench, s *shell.Shell)

var (
	extRendererMu     sync.RWMutex
	notesRenderer     RouteRenderer
	mediaRenderer     RouteRenderer
	dashboardRenderer RouteRenderer
	projectsRenderer  RouteRenderer
	videoRenderer     RouteRenderer
	runtimesRenderer  RouteRenderer
	agentsRenderer    RouteRenderer
)

// RegisterNotesView registers the Notes / PageTree / CRDT BlockEditor / Base / Whiteboard route renderer.
func RegisterNotesView(fn RouteRenderer) {
	extRendererMu.Lock()
	notesRenderer = fn
	extRendererMu.Unlock()
}

// RegisterMediaView registers the Media Library route renderer.
func RegisterMediaView(fn RouteRenderer) {
	extRendererMu.Lock()
	mediaRenderer = fn
	extRendererMu.Unlock()
}

// RegisterDashboardView registers the Dashboard (/dashboard) route renderer.
func RegisterDashboardView(fn RouteRenderer) {
	extRendererMu.Lock()
	dashboardRenderer = fn
	extRendererMu.Unlock()
}

// RegisterProjectsView registers the Projects 2-pane workspace (/projects) route renderer.
func RegisterProjectsView(fn RouteRenderer) {
	extRendererMu.Lock()
	projectsRenderer = fn
	extRendererMu.Unlock()
}

// RegisterVideoView registers the Dolly Video Workbench (/video) route renderer.
func RegisterVideoView(fn RouteRenderer) {
	extRendererMu.Lock()
	videoRenderer = fn
	extRendererMu.Unlock()
}

// RegisterRuntimesView registers the Runtimes (/runtimes) route renderer.
func RegisterRuntimesView(fn RouteRenderer) {
	extRendererMu.Lock()
	runtimesRenderer = fn
	extRendererMu.Unlock()
}

// RegisterAgentsView registers the Agents / Teammates (/agents) route renderer.
func RegisterAgentsView(fn RouteRenderer) {
	extRendererMu.Lock()
	agentsRenderer = fn
	extRendererMu.Unlock()
}

// DragPhase models the explicit finite-state machine for Kanban card drag-and-drop.
type DragPhase uint8

const (
	DragIdle DragPhase = iota
	DragDragging
	DragDropTarget
)

// BoardDragState tracks active Kanban card dragging across status columns.
type BoardDragState struct {
	Phase       DragPhase
	IssueID     protocol.IssueId
	FromStatus  protocol.IssueStatus
	HoverStatus protocol.IssueStatus
}

// LocalChatMessage represents a pending or locally appended message in a channel timeline.
type LocalChatMessage struct {
	ID         string
	Author     string
	Body       string
	NoteCardID string
	Optimistic bool
}

// ProviderConfig holds desktop UI state for one of VibeValley's 13 supported AI providers.
type ProviderConfig struct {
	ID         string
	Name       string
	Family     string // "anthropic" | "openai" | "gemini"
	BaseURL    string
	Model      string
	Configured bool
	StatusText string
}

// Workbench owns view-layer UI state across all 9 routes without mutating server truth.
type Workbench struct {
	mu sync.RWMutex

	// Board & Issues
	BoardFilter     *myui.Signal[string]
	BoardMode       string // "kanban" | "list" | "schedule" | "calendar"
	BoardScope      string // "all" | "active" | "backlog" | "closed"
	BoardRepoFilter string
	BoardFilterOpen bool
	BoardHideClosed bool
	SelectedIssueID protocol.IssueId
	Drag            BoardDragState

	// Sessions, Trajectory & Code Review
	SelectedSessionID  string
	SessionTab         string // "trajectory" | "terminal" | "files" | "diff"
	SessionScope       string // "all" | "active"
	SessionSearch      *myui.Signal[string]
	SplitTermCWD       string
	SplitTermSessionID string
	SplitTerm          *projectPTYHandle
	ViewerState       *surfaces.ViewerSurfaceState
	ViewerFilePath    string
	ViewerContent     string
	ViewerOldContent  string
	splitDiffPath     string
	splitDiffOld      string
	splitDiffNew      string
	splitDiffLines    []widgets.DiffLine
	splitDiffComputed bool
	WorkspaceFiles    []widgets.TreeItemNode
	SelectedFileID    *myui.Signal[string]
	SplitMode         string // "terminal" | "viewer"

	// Channels & Orchestrator
	SelectedChannelID string
	ChannelSearch     *myui.Signal[string]
	ChannelFilter     string // "all" | "channel" | "direct"
	ChannelTab        string // "chat" | "issues" | "crons"
	ChannelDraft      *myui.Signal[string]
	LocalMessages     map[string][]LocalChatMessage
	NextLocalMsgSeq   int64

	// Inbox
	InboxFilter   string // "all" | "unread" | "mentions"
	InboxArchived map[string]bool

	// Pixelcore Jiangnan Farm
	FarmPaused       bool
	FarmAudioEnabled bool
	FarmSelectedPlot string

	// Settings, 13 Providers & Remote Pairing
	SettingsTab        string // "general" | "providers" | "remote" | "updates"
	RemoteURLInput     *myui.Signal[string]
	RemoteTokenInput   *myui.Signal[string]
	TailscaleEnabled   bool
	PairingCode        string
	ProviderConfigs    []ProviderConfig
	SelectedProviderID string

	// DevTools
	DevToolsTab string // "slices" | "layers" | "cache" | "vdp" | "optimistic"

	// Optional per-instance overrides for Notes & Media routes.
	NotesOverride RouteRenderer
	MediaOverride RouteRenderer

	// Per-Workbench view-state slots (VV-029: no global map[*Workbench]*... leaks).
	channelExtra   *channelComposerExtra
	projectsState  *projectsViewState
	mediaState     *mediaViewState
	notesState     *notesViewState
	videoState     *videoViewState
	boardExtra     *boardExtraState
	runtimesState  *runtimesViewState
	farmState      *farmRuntime
	dashboardState *dashboardViewState
	inboxRead      map[string]bool
	agentsState    *agentsViewState
	settingsExtra  *settingsExtraState
	devtoolsState  *devtoolsDiagState
	rpcTasks       *kitcore.TaskGroup
}

// RunRPCAsync executes a Bridge.Call on the Workbench's TaskGroup with an explicit timeout
// when running as a native app, and delivers the result back on the UI thread via s.Host.Update.
// In headless test mode (!platform.IsAppRunning()), it executes synchronously with the same timeout
// so deterministic UI tests observe immediate results without flaky sleeps.
func (w *Workbench) RunRPCAsync(
	s *shell.Shell,
	name string,
	timeout time.Duration,
	op string,
	req any,
	onDone func(bridge.CallReply, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !platform.IsAppRunning() || s.Host == nil || s.Host.MainWindow() == nil {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(reply, err)
		}
		return
	}
	w.mu.Lock()
	if w.rpcTasks == nil {
		w.rpcTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := w.rpcTasks
	w.mu.Unlock()

	tg.Go("rpc-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		reply, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.Host.Update(func() {
				onDone(reply, err)
			})
		}
	})
}

// NewWorkbench initializes a Workbench with defaults matching VibeValley's native desktop shell.
func NewWorkbench() *Workbench {
	w := &Workbench{
		BoardFilter:      myui.NewSignal(""),
		BoardMode:        "kanban",
		BoardScope:       "all",
		SessionTab:       "trajectory",
		SessionScope:     "all",
		SessionSearch:    myui.NewSignal(""),
		ViewerState:      surfaces.NewViewerSurfaceState(surfaces.ViewerDiff),
		ViewerFilePath:   "internal/desktop/shell/shell.go",
		ViewerOldContent: "func (s *Shell) RouteTitle() string {\n\treturn \"Board\"\n}\n",
		ViewerContent:    "func (s *Shell) RouteTitle() string {\n\treturn string(s.Route)\n}\n",
		WorkspaceFiles:   defaultWorkspaceTree(),
		SelectedFileID:   myui.NewSignal("internal/desktop/shell/shell.go"),
		SplitMode:        "terminal",
		ChannelSearch:    myui.NewSignal(""),
		ChannelFilter:    "all",
		ChannelTab:       "chat",
		ChannelDraft:     myui.NewSignal(""),
		LocalMessages:    make(map[string][]LocalChatMessage),
		InboxFilter:      "all",
		InboxArchived:    make(map[string]bool),
		FarmAudioEnabled: true,
		SettingsTab:      "general",
		RemoteURLInput:   myui.NewSignal("http://127.0.0.1:4193"),
		RemoteTokenInput: myui.NewSignal(""),
		PairingCode:      "VV-7429-LAN",
		ProviderConfigs:  defaultProviderConfigs(),
		DevToolsTab:      "slices",
	}
	if len(w.ProviderConfigs) > 0 {
		w.SelectedProviderID = w.ProviderConfigs[0].ID
	}
	return w
}

// Bind wires this Workbench into a Shell's main view and split-pane hooks.
func (w *Workbench) Bind(s *shell.Shell) {
	if s == nil {
		return
	}
	s.ReactiveMainView = true
	s.RenderMainView = func(sh *shell.Shell) {
		w.RenderRoute(sh)
	}
	s.RenderSplitPane = func(sh *shell.Shell) {
		w.RenderSplitPane(sh)
	}
	s.OnOpenQuickSwitcher = func() {
		w.OpenQuickSwitcher(s, true)
	}
	s.OnOpenTerminal = func(cwd string) {
		w.mu.Lock()
		w.SplitMode = "terminal"
		needReset := (cwd != "" && cwd != w.SplitTermCWD) || (w.SelectedSessionID != "" && w.SplitTermSessionID != w.SelectedSessionID)
		if cwd != "" {
			w.SplitTermCWD = cwd
		}
		if needReset && w.SplitTerm != nil {
			w.SplitTerm.Close()
			w.SplitTerm = nil
			w.SplitTermSessionID = ""
		}
		w.mu.Unlock()
		s.SplitPaneOpen = true
		s.Bump()
	}
	s.OnOpenFile = func(path string, _ int) {
		w.mu.Lock()
		w.SplitMode = "viewer"
		if path != "" {
			w.ViewerFilePath = path
		}
		w.mu.Unlock()
		s.SplitPaneOpen = true
		s.Bump()
	}
}

func windowWidthOf(ctx *myui.Context) float32 {
	if ctx != nil {
		return ctx.Size().Get().Width
	}
	return 0
}

func trackSeqSig(sig *myui.Signal[int64]) {
	if sig != nil {
		_ = sig.Get()
	}
}

func trackShellRev(s *shell.Shell) {
	if s != nil {
		if s.Rev != nil {
			_ = s.Rev.Get()
		}
		if s.ChromeRev != nil {
			_ = s.ChromeRev.Get()
		}
	}
}

// RenderRoute dispatches the active shell.RouteID to its pure-Go mygo/ui view.
// RouteProjects, RouteChannels, RouteNotes, RouteBoard, and RouteVideo manage their own fine-grained reactive
// subtrees so composers, editors, search fields, and live Ghostty terminals stay mounted across slice ticks.
func (w *Workbench) RenderRoute(s *shell.Shell) {
	switch s.Route {
	case shell.RouteProjects:
		w.dispatchProjects(s)
		return
	case shell.RouteChannels:
		w.renderChannelsView(s)
		return
	case shell.RouteNotes:
		w.dispatchNotes(s)
		return
	case shell.RouteBoard:
		w.renderBoardView(s)
		return
	case shell.RouteVideo:
		w.dispatchVideo(s)
		return
	}
	route := s.Route
	myui.Dynamic(func() {
		trackShellRev(s)
		switch route {
		case shell.RouteDashboard:
			trackSeqSig(s.BoardSeq)
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.CollabSeq)
			trackSeqSig(s.InboxSeq)
			w.dispatchDashboard(s)
		case shell.RouteSessions:
			trackSeqSig(s.SessionsSeq)
			w.renderSessionsView(s)
		case shell.RouteInbox:
			trackSeqSig(s.InboxSeq)
			trackSeqSig(s.CollabSeq)
			w.renderInboxView(s)
		case shell.RouteMedia:
			trackSeqSig(s.OpsSeq)
			w.dispatchMedia(s)
		case shell.RouteFarm:
			trackSeqSig(s.FarmSeq)
			w.renderFarmView(s)
		case shell.RouteRuntimes:
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.OpsSeq)
			w.dispatchRuntimes(s)
		case shell.RouteAgents:
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.BoardSeq)
			w.dispatchAgents(s)
		case shell.RouteSettings:
			trackSeqSig(s.OpsSeq)
			if s.ConnSig != nil {
				_ = s.ConnSig.Get()
			}
			w.renderSettingsView(s)
		case shell.RouteDevTools:
			trackSeqSig(s.BoardSeq)
			trackSeqSig(s.SessionsSeq)
			trackSeqSig(s.CollabSeq)
			trackSeqSig(s.InboxSeq)
			trackSeqSig(s.OpsSeq)
			trackSeqSig(s.FarmSeq)
			w.renderDevToolsView(s)
		default:
			trackSeqSig(s.BoardSeq)
			w.renderBoardView(s)
		}
	})
}

func (w *Workbench) dispatchDashboard(s *shell.Shell) {
	extRendererMu.RLock()
	fn := dashboardRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	w.renderInboxView(s)
}

func (w *Workbench) dispatchProjects(s *shell.Shell) {
	extRendererMu.RLock()
	fn := projectsRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	w.renderSessionsView(s)
}

func (w *Workbench) dispatchVideo(s *shell.Shell) {
	extRendererMu.RLock()
	fn := videoRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	w.dispatchMedia(s)
}

func (w *Workbench) dispatchRuntimes(s *shell.Shell) {
	extRendererMu.RLock()
	fn := runtimesRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	w.renderSettingsView(s)
}

func (w *Workbench) dispatchAgents(s *shell.Shell) {
	extRendererMu.RLock()
	fn := agentsRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	w.renderSettingsView(s)
}

func (w *Workbench) dispatchNotes(s *shell.Shell) {
	if w.NotesOverride != nil {
		w.NotesOverride(w, s)
		return
	}
	extRendererMu.RLock()
	fn := notesRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	renderPlaceholderRoute(s, locales.RegistryNotesBase(), "notes", locales.RegistryLoadingCollaborativeNotesWorkspace())
}

func (w *Workbench) dispatchMedia(s *shell.Shell) {
	if w.MediaOverride != nil {
		w.MediaOverride(w, s)
		return
	}
	extRendererMu.RLock()
	fn := mediaRenderer
	extRendererMu.RUnlock()
	if fn != nil {
		fn(w, s)
		return
	}
	renderPlaceholderRoute(s, locales.RegistryMediaLibrary(), "media", locales.RegistryLoadingMediaLibrary())
}

// RenderSplitPane renders the right-hand split pane (GPU Terminal or File/Diff Viewer).
// Uses DynamicOn for the terminal mode so the interactive Ghostty terminal view stays
// mounted across unrelated s.Bump() ticks.
func (w *Workbench) RenderSplitPane(s *shell.Shell) {
	p := s.Env.Palette

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				_ = s.Rev.Get()
				w.mu.RLock()
				mode := w.SplitMode
				w.mu.RUnlock()
				components.Toolbar(p, func() {
					segmentedTabs([]labeledSegment{
						{ID: "terminal", Display: locales.CommonTerminal(), TestLabel: "Terminal", Icon: "terminal"},
						{ID: "viewer", Display: locales.RegistryViewer(), TestLabel: "Viewer", Icon: "diff"},
					}, mode, false, func(next string) {
						w.mu.Lock()
						w.SplitMode = next
						w.mu.Unlock()
						s.Bump()
					}, p)
				}, func() {
					components.IconButton("close", locales.RegistryCloseSplitPane(), false, p).OnClick(func() {
						s.SplitPaneOpen = false
						s.Bump()
					})
				})
			})

			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10)).Children(func() {
				myui.DynamicOn(func() bool {
					_ = s.Rev.Get()
					w.mu.RLock()
					isTerm := w.SplitMode == "terminal"
					w.mu.RUnlock()
					return isTerm
				}, func(isTerm bool) {
					if isTerm {
						w.renderSplitTerminalView(s, p)
						return
					}
					myui.Dynamic(func() {
						_ = s.Rev.Get()
						w.mu.Lock()
						filePath := w.ViewerFilePath
						content := w.ViewerContent
						oldContent := w.ViewerOldContent
						var diffLines []widgets.DiffLine
						if w.splitDiffComputed && w.splitDiffPath == filePath && w.splitDiffOld == oldContent && w.splitDiffNew == content {
							diffLines = w.splitDiffLines
						} else {
							w.mu.Unlock()
							computed := widgets.ComputeLineDiff(oldContent, content)
							w.mu.Lock()
							w.splitDiffPath = filePath
							w.splitDiffOld = oldContent
							w.splitDiffNew = content
							w.splitDiffLines = computed
							w.splitDiffComputed = true
							diffLines = computed
						}
						w.mu.Unlock()
						surfaces.ViewerSurface(p, w.ViewerState, surfaces.ViewerSurfaceOptions{
							FilePath:    filePath,
							Language:    "go",
							Content:     content,
							OldContent:  oldContent,
							DiffLines:   diffLines,
							LayoutCache: s.Env.LayoutCache,
							Highlight:   widgets.ShikiHighlight,
							Width:       396,
						})
					})
				})
			})
		})
}

func renderPlaceholderRoute(s *shell.Shell, title, icon, subtitle string) {
	p := s.Env.Palette
	myui.Column().
		Label("placeholder-"+icon).
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Background(p.Page)).
		Children(func() {
			components.Icon(icon, 24, p.Muted)
			myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(16), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Text(subtitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
		})
}

// viewHeader renders a single Papertrails 44px toolbar shared across auxiliary workbench routes.
func viewHeader(p components.Palette, icon, title, subtitle string, right func()) {
	components.Toolbar(p, func() {
		if icon != "" {
			components.Icon(icon, 14, p.Muted)
		}
		myui.Text(title).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(13),
			style.FontWeight(600),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
		if subtitle != "" {
			components.PillBadge(subtitle, p)
		}
	}, right)
}

func formatCount(n int) string {
	return fmt.Sprintf("%d", n)
}

// labeledSegment pairs a localized visible label with a stable accessibility/test label
// so Papertrails Chinese UI and automated English label lookups both resolve cleanly.
type labeledSegment struct {
	ID        string
	Display   string
	TestLabel string
	Icon      string
	Count     int
}

func segmentedTabs(options []labeledSegment, activeID string, block bool, onChange func(id string), p components.Palette) myui.Element {
	segOpts := make([]components.SegmentedOption, len(options))
	for i, opt := range options {
		lbl := opt.Display
		if opt.Count > 0 {
			lbl = fmt.Sprintf("%s %d", opt.Display, opt.Count)
		}
		segOpts[i] = components.SegmentedOption{
			ID:        opt.ID,
			Label:     lbl,
			TestLabel: opt.TestLabel,
			Icon:      opt.Icon,
		}
	}
	if block {
		return components.SegmentedControlBlock(segOpts, activeID, onChange, p)
	}
	return components.SegmentedControl(segOpts, activeID, onChange, p)
}

// statusMark paints VibeValley's Linear-inspired circular status ring/pie glyph
// matching apps/mac/ui/features/issue/views/Marks.tsx 1:1.
func statusMark(status protocol.IssueStatus, size float32, p components.Palette) myui.Element {
	if size <= 0 {
		size = 14
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H)*0.5 - 1.2
		switch status {
		case protocol.IssueStatusBacklog:
			// Dashed circle (8 warm muted arcs).
			const segs = 8
			for i := range segs {
				a0 := float64(i)*2*math.Pi/segs - math.Pi/2
				a1 := a0 + (2*math.Pi/segs)*0.55
				var arc myui.Path
				arc.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
				arc.LineTo(cx+rad*float32(math.Cos((a0+a1)*0.5)), cy+rad*float32(math.Sin((a0+a1)*0.5)))
				arc.LineTo(cx+rad*float32(math.Cos(a1)), cy+rad*float32(math.Sin(a1)))
				pt.StrokePath(&arc, 1.4, p.Muted)
			}
		case protocol.IssueStatusTodo:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Muted)
		case protocol.IssueStatusInProgress:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Water)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.5, p.Water)
		case protocol.IssueStatusInReview:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Wheat)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.75, p.Wheat)
		case protocol.IssueStatusDone:
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Leaf)
			u := rad * 0.48
			var check myui.Path
			check.MoveTo(cx-u, cy)
			check.LineTo(cx-u*0.25, cy+u*0.72)
			check.LineTo(cx+u, cy-u*0.62)
			pt.StrokePath(&check, 1.5, p.Page)
		default:
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Muted)
			u := rad * 0.42
			var x1 myui.Path
			x1.MoveTo(cx-u, cy-u)
			x1.LineTo(cx+u, cy+u)
			pt.StrokePath(&x1, 1.4, p.Page)
			var x2 myui.Path
			x2.MoveTo(cx+u, cy-u)
			x2.LineTo(cx-u, cy+u)
			pt.StrokePath(&x2, 1.4, p.Page)
		}
	})
}

func fillPieWedge(pt *myui.Painter, cx, cy, radius float32, frac float64, col style.Color) {
	if radius <= 0 || frac <= 0 {
		return
	}
	steps := max(10, int(frac*28))
	var wedge myui.Path
	wedge.MoveTo(cx, cy)
	start := -math.Pi / 2
	sweep := frac * 2 * math.Pi
	for i := 0; i <= steps; i++ {
		ang := start + sweep*float64(i)/float64(steps)
		wedge.LineTo(cx+radius*float32(math.Cos(ang)), cy+radius*float32(math.Sin(ang)))
	}
	wedge.Close()
	pt.FillPath(&wedge, col)
}

func softChip(text string, bg, border, fg style.Color, iconName string, iconColor style.Color) myui.Element {
	attrs := []style.Attr{
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(3),
		style.Radius(components.DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(1),
	}
	if border.A > 0 {
		attrs = append(attrs, style.BorderWidth(1), style.BorderColor(border))
	}
	return myui.Row().Style(attrs...).Children(func() {
		if iconName != "" {
			components.Icon(iconName, 10, iconColor)
		}
		myui.Text(text).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(11),
			style.FontWeight(400),
			style.TextColor(fg),
			style.NoWrap(true),
		)
	})
}

func countPill(n int, p components.Palette) myui.Element {
	return components.CountPill(fmt.Sprintf("%d", n), false, p)
}
