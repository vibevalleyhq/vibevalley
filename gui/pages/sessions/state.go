// Package sessions implements the desktop Sessions route (trajectory, terminal,
// file viewer, diff review) and the companion split-pane terminal/viewer host.
package sessions

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	myui "github.com/egoist/mygo/ui"
	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/protocol"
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
type Page struct {
	mu sync.RWMutex

	SelectedSessionID  string
	SessionTab         string // "trajectory" | "terminal" | "files" | "diff"
	SessionScope       string // "all" | "active" | "attention"
	SessionSort        string // "recent" | "duration" | "cost"
	SessionSearch      *myui.Signal[string]
	CollapsedProjects  map[string]bool
	ShowOlder          bool
	SplitTermCWD       string
	SplitTermSessionID string
	SplitTerm          *shell.PTYHandle
	ViewerState        *widgets.ViewerSurfaceState
	ViewerFilePath     string
	ViewerContent      string
	ViewerOldContent   string
	splitDiffPath      string
	splitDiffOld       string
	splitDiffNew       string
	splitDiffLines     []widgets.DiffLine
	splitDiffComputed  bool
	WorkspaceFiles     []widgets.TreeItemNode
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
	RunCodeResult     map[string]*protocol.SessionRunCodeResult
	RunCodeBusy       map[string]bool
	RerunBusy         map[string]bool
	TrajStates        map[string]*biztrajectory.ViewState

	// Modal dialog signals (owned by Page so dialogs stay mounted across s.Bump ticks).
	CodeModeOpen   *myui.Signal[bool]
	CodeModeScript *myui.Signal[string]
	RerunOpen      *myui.Signal[bool]
	RerunTarget    *myui.Signal[string]
	RerunNote      *myui.Signal[string]

	// Cross-page callback wired by Workbench.
	OnOpenMarkdownLink func(s *shell.Shell, url string)
}

// New constructs a Sessions page initialized with default workspace viewer state.
func New() *Page {
	return &Page{
		SessionTab:        "trajectory",
		SessionScope:      "all",
		SessionSort:       "recent",
		SessionSearch:     myui.NewSignal(""),
		CollapsedProjects: map[string]bool{},
		ViewerState:       widgets.NewViewerSurfaceState(widgets.ViewerDiff),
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
		RunCodeResult:     map[string]*protocol.SessionRunCodeResult{},
		RunCodeBusy:       map[string]bool{},
		RerunBusy:         map[string]bool{},
		TrajStates:        map[string]*biztrajectory.ViewState{},
		CodeModeOpen:      myui.NewSignal(false),
		CodeModeScript:    myui.NewSignal(""),
		RerunOpen:         myui.NewSignal(false),
		RerunTarget:       myui.NewSignal(""),
		RerunNote:         myui.NewSignal(""),
	}
}

func (pg *Page) viewStateFor(sid string) *biztrajectory.ViewState {
	pg.mu.Lock()
	defer pg.mu.Unlock()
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
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	return pg.SelectedSessionID
}

// SetSelectedSession updates the selected session ID.
func (pg *Page) SetSelectedSession(sessionID string) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	pg.SelectedSessionID = sessionID
	pg.mu.Unlock()
}

// OpenTerminal switches the split pane to terminal mode in cwd (resetting PTY if cwd/session changed).
func (pg *Page) OpenTerminal(s *shell.Shell, cwd string) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	pg.SplitMode = "terminal"
	needReset := (cwd != "" && cwd != pg.SplitTermCWD) || (pg.SelectedSessionID != "" && pg.SplitTermSessionID != pg.SelectedSessionID)
	if cwd != "" {
		pg.SplitTermCWD = cwd
	}
	var old *shell.PTYHandle
	if needReset && pg.SplitTerm != nil {
		old = pg.SplitTerm
		pg.SplitTerm, pg.SplitTermSessionID = nil, ""
	}
	pg.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.Bump()
	}
}

// OpenFileInViewer opens path (with optional preloaded content) in the split-pane file viewer.
func (pg *Page) OpenFileInViewer(s *shell.Shell, path, content string, loadedOK bool) {
	if pg == nil {
		return
	}
	pg.mu.Lock()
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
	pg.mu.Unlock()

	if loadedOK && viewerState != nil && viewerState.Mode != nil {
		ext := strings.ToLower(filepath.Ext(path))
		if ext == ".md" || ext == ".markdown" || ext == ".mdx" {
			viewerState.Mode.Set(widgets.ViewerMarkdown)
		} else {
			viewerState.Mode.Set(widgets.ViewerSource)
		}
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.Bump()
	}
}

// openFileFromTrajectory loads a clicked file target into the Files/Diff tab (or split viewer).
func (pg *Page) openFileFromTrajectory(s *shell.Shell, path string, asDiff bool) {
	if pg == nil || strings.TrimSpace(path) == "" {
		return
	}
	content := sampleFileSource(path)
	if raw, err := os.ReadFile(path); err == nil {
		content = string(raw)
	}
	pg.mu.Lock()
	pg.ViewerFilePath = path
	pg.ViewerContent = content
	pg.splitDiffComputed = false
	if asDiff {
		pg.SessionTab = "diff"
	} else {
		pg.SessionTab = "files"
	}
	viewerState := pg.ViewerState
	pg.mu.Unlock()
	if pg.SelectedFileID != nil {
		pg.SelectedFileID.Set(path)
	}
	if viewerState != nil && viewerState.Mode != nil {
		if asDiff {
			viewerState.Mode.Set(widgets.ViewerDiff)
		} else {
			viewerState.Mode.Set(widgets.ViewerSource)
		}
	}
	if s != nil {
		s.Bump()
	}
}

// Close terminates the live split-pane PTY handle if active.
func (pg *Page) Close() {
	if pg == nil {
		return
	}
	pg.mu.Lock()
	splitTerm := pg.SplitTerm
	pg.SplitTerm = nil
	pg.SplitTermSessionID = ""
	pg.mu.Unlock()
	if splitTerm != nil {
		splitTerm.Close()
	}
}

func (pg *Page) ensureSplitTerminal(s *shell.Shell, pal design.TerminalPalette) *shell.PTYHandle {
	pg.mu.Lock()
	h := pg.SplitTerm
	cwd := pg.SplitTermCWD
	selID := pg.SelectedSessionID
	if selID == "" && s != nil {
		if subID := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/"); subID != "" {
			selID = subID
		}
	}
	if h != nil && (selID == "" || pg.SplitTermSessionID == "" || pg.SplitTermSessionID == selID) {
		pg.mu.Unlock()
		h.SetTheme(pal)
		return h
	}
	var old *shell.PTYHandle
	if h != nil {
		old = h
		pg.SplitTerm = nil
		pg.SplitTermSessionID = ""
	}
	pg.mu.Unlock()
	if old != nil {
		old.Close()
	}

	spawned, _ := shell.SpawnTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	pg.mu.Lock()
	if pg.SplitTerm == nil {
		pg.SplitTerm = spawned
		pg.SplitTermSessionID = selID
		h = spawned
	} else {
		h = pg.SplitTerm
		if spawned != nil {
			spawned.Close()
		}
	}
	pg.mu.Unlock()
	if h != nil {
		activeHandle := h
		baseCWD := cwd
		activeHandle.SetOpenLink(func(link string) bool {
			res, ok := shell.ResolveTerminalFileLink(link, activeHandle.CWD(), baseCWD)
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
			pg.OpenFileInViewer(s, res.RelPath, content, true)
			return true
		})
	}
	return h
}

func defaultWorkspaceTree() []widgets.TreeItemNode {
	return []widgets.TreeItemNode{
		{
			ID: "internal/desktop", Label: "internal/desktop", Icon: "folder",
			Children: []widgets.TreeItemNode{
				{ID: "internal/desktop/platform/platform.go", Label: "platform.go", Icon: "file"},
				{ID: "internal/desktop/bridge/bridge.go", Label: "bridge.go", Icon: "file"},
				{ID: "internal/desktop/shell/shell.go", Label: "shell.go", Icon: "file"},
				{ID: "internal/desktop/vdp/vdp.go", Label: "vdp.go", Icon: "file"},
			},
		},
		{
			ID: "cmd/vibevalley", Label: "cmd/vibevalley", Icon: "folder",
			Children: []widgets.TreeItemNode{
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
	pg.mu.Lock()
	pg.SessionTab = "trajectory"
	pg.mu.Unlock()
}
