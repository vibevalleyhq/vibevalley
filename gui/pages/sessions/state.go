// Package sessions implements the desktop Runs/Sessions trajectory route
// and the companion split-pane terminal/viewer host.
package sessions

import (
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
	SessionScope       string // "all" | "active" | "resting" | "attention"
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
	OnOpenMarkdownLink func(s *shell.Shell, url string)
}

// New constructs a Sessions page initialized with default workspace viewer state.
func New() *Page {
	return &Page{
		SessionScope:      "all",
		SessionSort:       "recent",
		SessionSearch:     myui.NewSignal(""),
		CollapsedProjects: map[string]bool{},
		ViewerState:       widgets.NewViewerSurfaceState(widgets.ViewerDiff),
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
		s.MarkDirty()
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
		s.MarkDirty()
	}
}

// openFileFromTrajectory loads a clicked file target into the split-pane file/diff viewer.
func (pg *Page) openFileFromTrajectory(s *shell.Shell, path string, asDiff bool) {
	if pg == nil || strings.TrimSpace(path) == "" {
		return
	}
	content := ""
	if raw, err := os.ReadFile(path); err == nil {
		content = string(raw)
	}
	pg.mu.Lock()
	pg.SplitMode = "viewer"
	pg.ViewerFilePath = path
	pg.ViewerContent = content
	pg.splitDiffComputed = false
	viewerState := pg.ViewerState
	pg.mu.Unlock()
	if viewerState != nil && viewerState.Mode != nil {
		if asDiff {
			viewerState.Mode.Set(widgets.ViewerDiff)
		} else {
			viewerState.Mode.Set(widgets.ViewerSource)
		}
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.MarkDirty()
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

func (pg *Page) OpenTrajectory(sess protocol.SessionView) {
	pg.setActiveSession(sess)
}
