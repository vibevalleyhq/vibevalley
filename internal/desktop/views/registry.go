// Package views is Layer 4 of VibeValley's native desktop client (platform <- bridge <- shell <- views).
// It implements every workbench view in pure Go on github.com/egoist/mygo@v1.0.0-beta.4, kit/ui,
// and lock-free StateFeed slices from internal/desktop/bridge.
package views

import (
	"fmt"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// RouteRenderer renders a full workbench route inside the Shell's main content pane.
type RouteRenderer func(w *Workbench, s *shell.Shell)

var (
	extRendererMu sync.RWMutex
	notesRenderer RouteRenderer
	mediaRenderer RouteRenderer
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
	BoardMode       string // "kanban" | "schedule"
	SelectedIssueID protocol.IssueId
	Drag            BoardDragState

	// Sessions, Trajectory & Code Review
	SelectedSessionID string
	SessionTab        string // "trajectory" | "terminal" | "files" | "diff"
	TerminalState     *surfaces.TerminalSurfaceState
	TermSnapshot      surfaces.TerminalSnapshot
	ViewerState       *surfaces.ViewerSurfaceState
	ViewerFilePath    string
	ViewerContent     string
	ViewerOldContent  string
	WorkspaceFiles    []widgets.TreeItemNode
	SelectedFileID    *myui.Signal[string]
	SplitMode         string // "terminal" | "viewer"

	// Channels & Orchestrator
	SelectedChannelID string
	ChannelDraft      *myui.Signal[string]
	LocalMessages     map[string][]LocalChatMessage
	NextLocalMsgSeq   int64

	// Inbox
	InboxFilter   string // "all" | "unread" | "mentions"
	InboxArchived map[string]bool

	// Pixelcore Jiangnan Farm
	FarmPixel        *surfaces.PixelHostState
	FarmShader       *shader.Shader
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
}

// NewWorkbench initializes a Workbench with defaults matching VibeValley's native desktop shell.
func NewWorkbench() *Workbench {
	w := &Workbench{
		BoardFilter:      myui.NewSignal(""),
		BoardMode:        "kanban",
		SessionTab:       "trajectory",
		TerminalState:    surfaces.NewTerminalSurfaceState(),
		TermSnapshot:     defaultTerminalSnapshot(),
		ViewerState:      surfaces.NewViewerSurfaceState(surfaces.ViewerDiff),
		ViewerFilePath:   "internal/desktop/shell/shell.go",
		ViewerOldContent: "func (s *Shell) RouteTitle() string {\n\treturn \"Board\"\n}\n",
		ViewerContent:    "func (s *Shell) RouteTitle() string {\n\treturn string(s.Route)\n}\n",
		WorkspaceFiles:   defaultWorkspaceTree(),
		SelectedFileID:   myui.NewSignal("internal/desktop/shell/shell.go"),
		SplitMode:        "terminal",
		ChannelDraft:     myui.NewSignal(""),
		LocalMessages:    make(map[string][]LocalChatMessage),
		InboxFilter:      "all",
		InboxArchived:    make(map[string]bool),
		FarmPixel:        surfaces.NewPixelHostState(320, 180),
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
	w.FarmShader = compileFarmPostShader()
	return w
}

// Bind wires this Workbench into a Shell's main view and split-pane hooks.
func (w *Workbench) Bind(s *shell.Shell) {
	if s == nil {
		return
	}
	s.RenderMainView = func(sh *shell.Shell) {
		w.RenderRoute(sh)
	}
	s.RenderSplitPane = func(sh *shell.Shell) {
		w.RenderSplitPane(sh)
	}
	s.OnOpenTerminal = func(cwd string) {
		w.mu.Lock()
		w.SplitMode = "terminal"
		if cwd != "" {
			w.TermSnapshot.CWD = cwd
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

// RenderRoute dispatches the active shell.RouteID to its pure-Go mygo/ui view.
func (w *Workbench) RenderRoute(s *shell.Shell) {
	switch s.Route {
	case shell.RouteBoard:
		w.renderBoardView(s)
	case shell.RouteSessions:
		w.renderSessionsView(s)
	case shell.RouteChannels:
		w.renderChannelsView(s)
	case shell.RouteInbox:
		w.renderInboxView(s)
	case shell.RouteNotes:
		w.dispatchNotes(s)
	case shell.RouteMedia:
		w.dispatchMedia(s)
	case shell.RouteFarm:
		w.renderFarmView(s)
	case shell.RouteSettings:
		w.renderSettingsView(s)
	case shell.RouteDevTools:
		w.renderDevToolsView(s)
	default:
		w.renderBoardView(s)
	}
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
	renderPlaceholderRoute(s, "Notes & Base", "notes", "Loading collaborative notes workspace...")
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
	renderPlaceholderRoute(s, "Media Library", "media", "Loading media library...")
}

// RenderSplitPane renders the right-hand split pane (GPU Terminal or File/Diff Viewer).
func (w *Workbench) RenderSplitPane(s *shell.Shell) {
	p := s.Env.Palette
	w.mu.RLock()
	mode := w.SplitMode
	filePath := w.ViewerFilePath
	content := w.ViewerContent
	oldContent := w.ViewerOldContent
	w.mu.RUnlock()

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Gap(8), style.Padding(8)).
		Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					termVar := components.ButtonSecondary
					viewVar := components.ButtonSecondary
					if mode == "terminal" {
						termVar = components.ButtonPrimary
					} else {
						viewVar = components.ButtonPrimary
					}
					components.ActionButton("Terminal", termVar, p).OnClick(func() {
						w.mu.Lock()
						w.SplitMode = "terminal"
						w.mu.Unlock()
						s.Bump()
					})
					components.ActionButton("Viewer", viewVar, p).OnClick(func() {
						w.mu.Lock()
						w.SplitMode = "viewer"
						w.mu.Unlock()
						s.Bump()
					})
				})
				components.IconButton("close", "Close Split Pane", false, p).OnClick(func() {
					s.SplitPaneOpen = false
					s.Bump()
				})
			})

			if mode == "terminal" {
				surfaces.TerminalSurface(p, w.TerminalState, &workbenchTermBackend{w: w, s: s})
			} else {
				surfaces.ViewerSurface(p, w.ViewerState, surfaces.ViewerSurfaceOptions{
					FilePath:    filePath,
					Language:    "go",
					Content:     content,
					OldContent:  oldContent,
					DiffLines:   widgets.ComputeLineDiff(oldContent, content),
					LayoutCache: s.Env.LayoutCache,
					Highlight:   widgets.ShikiHighlight,
					Width:       460,
				})
			}
		})
}

func renderPlaceholderRoute(s *shell.Shell, title, icon, subtitle string) {
	p := s.Env.Palette
	myui.Column().
		Label("placeholder-"+icon).
		Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8)).
		Children(func() {
			components.Icon(icon, 24, p.Muted)
			myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(16), style.FontWeight(600), style.TextColor(p.Ink))
			myui.Text(subtitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
		})
}

func viewHeader(p components.Palette, icon, title, subtitle string, right func()) {
	myui.Row().
		Style(
			style.Height(46),
			style.PaddingX(16),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				components.Icon(icon, 16, p.Accent)
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				if subtitle != "" {
					components.PillBadge(subtitle, p)
				}
			})
			if right != nil {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(right)
			}
		})
}

func formatCount(n int) string {
	return fmt.Sprintf("%d", n)
}
