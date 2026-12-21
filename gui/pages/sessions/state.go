// Package sessions implements the desktop Sessions route (trajectory, terminal,
// file viewer, diff review) and the companion split-pane terminal/viewer host.
package sessions

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

type sessionEventsState struct {
	Events      []protocol.SessionEvent
	Projection  protocol.SessionTrajectoryProjection
	HasMore     bool
	OldestSeq   *int64
	Loaded      bool
	Loading     bool
	LoadingMore bool
}

type childTranscriptState struct {
	Steps   []protocol.SessionChildStep
	Loading bool
	Loaded  bool
	Err     string
}

// Page owns reactive UI state for the Sessions route and global split pane.
// All UI state lives on the MyGo main thread with zero mutexes.
type Page struct {
	tasks *kitcore.TaskGroup

	SelectedSessionID  string
	SessionTab         string // "trajectory" | "terminal" | "files" | "diff"
	SessionScope       string // "all" | "active" | "resting" | "attention"
	SessionSort        string // "recent" | "duration" | "cost"
	SessionSearch      *myui.Signal[string]
	CollapsedProjects  map[string]bool
	ShowOlder          bool
	SplitTermCWD       string
	SplitTermSessionID string
	SplitTerm          *workspace.PTYHandle
	ViewerState        *design.ViewerSurfaceState
	ViewerFilePath     string
	ViewerContent      string
	ViewerOldContent   string
	splitDiffPath      string
	splitDiffOld       string
	splitDiffNew       string
	splitDiffLines     []design.DiffLine
	splitDiffComputed  bool
	WorkspaceFiles     []design.TreeItemNode
	SelectedFileID     *myui.Signal[string]
	SplitMode          string // "terminal" | "viewer"

	// Trajectory & RPC state keyed by session ID (or "sid:threadID" for child transcripts).
	EventPages        map[string]*sessionEventsState
	Approvals         map[string][]protocol.SessionApproval
	ApprovalsLoaded   map[string]bool
	ApprovalsLoading  map[string]bool
	ResolvingApproval map[string]bool
	ChildTranscripts  map[string]*childTranscriptState
	SubagentOpened    map[string]bool
	CompactResult     map[string]*protocol.SessionCompactResult
	CompactBusy       map[string]bool
	StopBusy          map[string]bool
	EvalBusy          map[string]bool
	RerunBusy         map[string]bool
	TrajStates        map[string]*biztrajectory.ViewState

	// Modal dialog signals (owned by Page so dialogs stay mounted across s.Bump ticks).
	RerunOpen   *myui.Signal[bool]
	RerunTarget *myui.Signal[string]
	RerunNote   *myui.Signal[string]

	// Cross-page callback wired by Workbench.
	OnOpenMarkdownLink func(s *state.App, url string)
}

// New constructs a Sessions page initialized with default workspace viewer state.
func New() *Page {
	return &Page{
		tasks:             kitcore.NewTaskGroup(context.Background()),
		SessionTab:        "trajectory",
		SessionScope:      "all",
		SessionSort:       "recent",
		SessionSearch:     myui.NewSignal(""),
		CollapsedProjects: map[string]bool{},
		ViewerState:       design.NewViewerSurfaceState(design.ViewerDiff),
		ViewerFilePath:    "internal/desktop/shell/shell.go",
		ViewerOldContent:  "func (s *Shell) RouteTitle() string {\n\treturn \"Board\"\n}\n",
		ViewerContent:     "func (s *Shell) RouteTitle() string {\n\treturn string(s.Route)\n}\n",
		WorkspaceFiles:    defaultWorkspaceTree(),
		SelectedFileID:    myui.NewSignal("internal/desktop/shell/shell.go"),
		SplitMode:         "terminal",
		EventPages:        map[string]*sessionEventsState{},
		Approvals:         map[string][]protocol.SessionApproval{},
		ApprovalsLoaded:   map[string]bool{},
		ApprovalsLoading:  map[string]bool{},
		ResolvingApproval: map[string]bool{},
		ChildTranscripts:  map[string]*childTranscriptState{},
		SubagentOpened:    map[string]bool{},
		CompactResult:     map[string]*protocol.SessionCompactResult{},
		CompactBusy:       map[string]bool{},
		StopBusy:          map[string]bool{},
		EvalBusy:          map[string]bool{},
		RerunBusy:         map[string]bool{},
		TrajStates:        map[string]*biztrajectory.ViewState{},
		RerunOpen:         myui.NewSignal(false),
		RerunTarget:       myui.NewSignal(""),
		RerunNote:         myui.NewSignal(""),
	}
}

func (pg *Page) ensureTasks() *kitcore.TaskGroup {
	if pg.tasks == nil {
		pg.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return pg.tasks
}

// callRPC executes a compile-time typed protocol.Descriptor[Req, Resp] over s.Bridge.
// In live app mode it runs off-thread on pg.tasks and delivers onDone on the UI thread via
// s.UpdateOnMain; in headless test mode it executes synchronously for deterministic frames.
func (pg *Page) callRPC[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if pg == nil || s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = defaultRPCTimeout
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	pg.ensureTasks().Go("sessions-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

// callRPCVoid executes a compile-time typed void protocol.Descriptor[Req, protocol.NoOutput].
func (pg *Page) callRPCVoid[Req any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	pg.callRPC(s, name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}

func (pg *Page) viewStateFor(sid string) *biztrajectory.ViewState {
	if pg.TrajStates == nil {
		pg.TrajStates = map[string]*biztrajectory.ViewState{}
	}
	if st, ok := pg.TrajStates[sid]; ok && st != nil {
		return st
	}
	st := biztrajectory.NewViewState()
	pg.TrajStates[sid] = st
	return st
}

// SelectedSession returns the currently selected session ID.
func (pg *Page) SelectedSession() string {
	if pg == nil {
		return ""
	}
	return pg.SelectedSessionID
}

// SetSelectedSession updates the selected session ID.
func (pg *Page) SetSelectedSession(sessionID string) {
	if pg == nil {
		return
	}
	pg.SelectedSessionID = sessionID
}

// OpenTerminal switches the split pane to terminal mode in cwd (resetting PTY if cwd/session changed).
func (pg *Page) OpenTerminal(s *state.App, cwd string) {
	if pg == nil {
		return
	}
	pg.SplitMode = "terminal"
	needReset := (cwd != "" && cwd != pg.SplitTermCWD) || (pg.SelectedSessionID != "" && pg.SplitTermSessionID != pg.SelectedSessionID)
	if cwd != "" {
		pg.SplitTermCWD = cwd
	}
	var old *workspace.PTYHandle
	if needReset && pg.SplitTerm != nil {
		old = pg.SplitTerm
		pg.SplitTerm, pg.SplitTermSessionID = nil, ""
	}
	if old != nil {
		old.Close()
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.Bump()
	}
}

// OpenFileInViewer opens path (with optional preloaded content) in the split-pane file viewer.
func (pg *Page) OpenFileInViewer(s *state.App, path, content string, loadedOK bool) {
	if pg == nil {
		return
	}
	pg.SplitMode = "viewer"
	if path != "" {
		pg.ViewerFilePath = path
		if loadedOK {
			pg.ViewerContent = content
			pg.ViewerOldContent = ""
			pg.splitDiffComputed = false
		}
	}
	viewerState := pg.ViewerState

	if loadedOK && viewerState != nil && viewerState.Mode != nil {
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".md" || ext == ".markdown" || ext == ".mdx" {
			viewerState.Mode.Set(design.ViewerMarkdown)
		} else {
			viewerState.Mode.Set(design.ViewerSource)
		}
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.Bump()
	}
}

// openFileFromTrajectory loads a clicked file target into the Files/Diff tab (or split viewer).
func (pg *Page) openFileFromTrajectory(s *state.App, path string, asDiff bool) {
	if pg == nil || strings.TrimSpace(path) == "" {
		return
	}
	content := sampleFileSource(path)
	if raw, err := os.ReadFile(path); err == nil {
		content = string(raw)
	}
	pg.ViewerFilePath = path
	pg.ViewerContent = content
	pg.splitDiffComputed = false
	if asDiff {
		pg.SessionTab = "diff"
	} else {
		pg.SessionTab = "files"
	}
	viewerState := pg.ViewerState
	if pg.SelectedFileID != nil {
		pg.SelectedFileID.Set(path)
	}
	if viewerState != nil && viewerState.Mode != nil {
		if asDiff {
			viewerState.Mode.Set(design.ViewerDiff)
		} else {
			viewerState.Mode.Set(design.ViewerSource)
		}
	}
	if s != nil {
		s.Bump()
	}
}

// Close terminates the live split-pane PTY handle and cancels background RPC tasks.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	splitTerm := pg.SplitTerm
	pg.SplitTerm = nil
	pg.SplitTermSessionID = ""
	if splitTerm != nil {
		splitTerm.Close()
	}
	if pg.tasks != nil {
		_ = pg.tasks.Shutdown(time.Second)
	}
}

func (pg *Page) ensureSplitTerminal(s *state.App, pal design.TerminalPalette) *workspace.PTYHandle {
	h := pg.SplitTerm
	cwd := pg.SplitTermCWD
	selID := pg.SelectedSessionID
	if selID == "" && s != nil {
		if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
			selID = subID
		}
	}
	if h != nil && (selID == "" || pg.SplitTermSessionID == "" || pg.SplitTermSessionID == selID) {
		h.SetTheme(pal)
		return h
	}
	var old *workspace.PTYHandle
	if h != nil {
		old = h
		pg.SplitTerm = nil
		pg.SplitTermSessionID = ""
	}
	if old != nil {
		old.Close()
	}

	spawned, _ := workspace.SpawnTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	pg.SplitTerm = spawned
	pg.SplitTermSessionID = selID
	h = spawned
	if h != nil {
		activeHandle := h
		baseCWD := cwd
		activeHandle.SetOpenLink(func(link string) bool {
			res, ok := workspace.ResolveTerminalFileLink(link, activeHandle.CWD(), baseCWD)
			if !ok {
				return false
			}
			if res.IsDir {
				_ = platform.RevealInFileManager(res.AbsPath)
				return true
			}
			raw, err := os.ReadFile(res.AbsPath)
			if err != nil {
				_ = platform.RevealInFileManager(res.AbsPath)
				return true
			}
			content := string(raw)
			if len(raw) > 64*1024 {
				content = string(raw[:64*1024]) + "\n// ... truncated at 64 KiB ..."
			}
			if s != nil {
				s.UpdateOnMain(func() {
					pg.OpenFileInViewer(s, res.RelPath, content, true)
				})
			} else {
				pg.OpenFileInViewer(nil, res.RelPath, content, true)
			}
			return true
		})
	}
	return h
}

func defaultWorkspaceTree() []design.TreeItemNode {
	return []design.TreeItemNode{
		{
			ID: "internal/desktop", Label: "internal/desktop", Icon: "folder",
			Children: []design.TreeItemNode{
				{ID: "internal/desktop/platform/platform.go", Label: "platform.go", Icon: "file"},
				{ID: "internal/desktop/bridge/bridge.go", Label: "bridge.go", Icon: "file"},
				{ID: "internal/desktop/shell/shell.go", Label: "shell.go", Icon: "file"},
				{ID: "internal/desktop/vdp/vdp.go", Label: "vdp.go", Icon: "file"},
			},
		},
		{
			ID: "cmd/vibevalley", Label: "cmd/vibevalley", Icon: "folder",
			Children: []design.TreeItemNode{
				{ID: "cmd/vibevalley/main.go", Label: "main.go", Icon: "file"},
			},
		},
	}
}

func sampleFileSource(path string) string {
	return fmt.Sprintf("// File: %s\npackage desktop\n\n// Pure-Go native MyGo desktop workbench.\nfunc Ready() bool {\n\treturn true\n}\n", path)
}

func (pg *Page) OpenTrajectory(sess protocol.SessionView) {
	pg.setActiveSession(sess)
	pg.SessionTab = "trajectory"
}
