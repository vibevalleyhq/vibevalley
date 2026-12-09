// Package sessions implements the desktop Sessions route (trajectory, terminal,
// file viewer, diff review) and the companion split-pane terminal/viewer host.
package sessions

import (
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// Page owns reactive UI state for the Sessions route and global split pane.
type Page struct {
	mu sync.RWMutex

	SelectedSessionID  string
	SessionTab         string // "trajectory" | "terminal" | "files" | "diff"
	SessionScope       string // "all" | "active"
	SessionSearch      *myui.Signal[string]
	SplitTermCWD       string
	SplitTermSessionID string
	SplitTerm          *shell.PTYHandle
	ViewerState        *surfaces.ViewerSurfaceState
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

	// Cross-page callback wired by Workbench.
	OnOpenMarkdownLink func(s *shell.Shell, url string)
}

// New constructs a Sessions page initialized with default workspace viewer state.
func New() *Page {
	return &Page{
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
	}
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
			viewerState.Mode.Set(surfaces.ViewerMarkdown)
		} else {
			viewerState.Mode.Set(surfaces.ViewerSource)
		}
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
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

func (pg *Page) ensureSplitTerminal(s *shell.Shell, pal components.TerminalPalette) *shell.PTYHandle {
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
