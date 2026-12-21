package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"sync"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// splitPane owns the workbench's companion right-hand split pane (GPU Terminal or File/Diff Viewer).
type splitPane struct {
	mu sync.RWMutex

	mode          string // "terminal" | "viewer"
	termCWD       string
	term          *shell.PTYHandle
	viewerState   *widgets.ViewerSurfaceState
	filePath      string
	content       string
	oldContent    string
	diffPath      string
	diffOld       string
	diffNew       string
	diffLines     []widgets.DiffLine
	diffComputed  bool
}

func newSplitPane() *splitPane {
	return &splitPane{
		mode:        "terminal",
		viewerState: widgets.NewViewerSurfaceState(widgets.ViewerDiff),
	}
}

func (sp *splitPane) OpenTerminal(s *shell.Shell, cwd string) {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	sp.mode = "terminal"
	needReset := cwd != "" && cwd != sp.termCWD
	if cwd != "" {
		sp.termCWD = cwd
	}
	var old *shell.PTYHandle
	if needReset && sp.term != nil {
		old = sp.term
		sp.term = nil
	}
	sp.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
		s.MarkDirty()
	}
}

func (sp *splitPane) OpenFile(s *shell.Shell, path string) {
	if sp == nil {
		return
	}
	var loaded string
	var loadedOK bool
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			if len(data) > 64*1024 {
				loaded = string(data[:64*1024]) + "\n// ... truncated at 64 KiB ..."
			} else {
				loaded = string(data)
			}
			loadedOK = true
		}
	}
	sp.openFileInViewer(s, path, loaded, loadedOK)
}

func (sp *splitPane) openFileInViewer(s *shell.Shell, path, content string, loadedOK bool) {
	sp.mu.Lock()
	sp.mode = "viewer"
	if path != "" {
		sp.filePath = path
		if loadedOK {
			sp.content = content
			sp.oldContent = ""
			sp.diffComputed = false
		}
	}
	viewerState := sp.viewerState
	sp.mu.Unlock()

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

func (sp *splitPane) Close() {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	h := sp.term
	sp.term = nil
	sp.mu.Unlock()
	if h != nil {
		h.Close()
	}
}

func (sp *splitPane) ensureTerminal(s *shell.Shell, pal design.TerminalPalette) *shell.PTYHandle {
	sp.mu.Lock()
	h := sp.term
	cwd := sp.termCWD
	if h != nil {
		sp.mu.Unlock()
		h.SetTheme(pal)
		return h
	}
	sp.mu.Unlock()

	spawned, _ := shell.SpawnTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	sp.mu.Lock()
	if sp.term == nil {
		sp.term = spawned
		h = spawned
	} else {
		h = sp.term
		if spawned != nil {
			spawned.Close()
		}
	}
	sp.mu.Unlock()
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
			sp.openFileInViewer(s, res.RelPath, content, true)
			return true
		})
	}
	return h
}

func (sp *splitPane) Render(s *shell.Shell) {
	p := s.Env.Palette

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				_ = s.Rev.Get()
				sp.mu.RLock()
				mode := sp.mode
				sp.mu.RUnlock()
				design.Toolbar(p, func() {
					design.SegmentedControl([]design.SegmentedOption{
						{ID: "terminal", Label: locales.CommonTerminal(), TestLabel: "Terminal", Icon: "terminal"},
						{ID: "viewer", Label: locales.RegistryViewer(), TestLabel: "Viewer", Icon: "diff"},
					}, mode, func(next string) {
						sp.mu.Lock()
						sp.mode = next
						sp.mu.Unlock()
						s.MarkDirty()
					}, p)
				}, func() {
					design.IconButton("close", locales.RegistryCloseSplitPane(), false, p).OnClick(func() {
						s.SetSplitPaneOpen(false)
						s.MarkDirty()
					})
				})
			})

			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10)).Children(func() {
				myui.DynamicOn(func() bool {
					_ = s.Rev.Get()
					sp.mu.RLock()
					isTerm := sp.mode == "terminal"
					sp.mu.RUnlock()
					return isTerm
				}, func(isTerm bool) {
					if isTerm {
						sp.renderTerminal(s, p)
						return
					}
					myui.Dynamic(func() {
						_ = s.Rev.Get()
						sp.mu.Lock()
						filePath := sp.filePath
						content := sp.content
						oldContent := sp.oldContent
						var diffLines []widgets.DiffLine
						if sp.diffComputed && sp.diffPath == filePath && sp.diffOld == oldContent && sp.diffNew == content {
							diffLines = sp.diffLines
						} else {
							sp.mu.Unlock()
							computed := widgets.ComputeLineDiff(oldContent, content)
							sp.mu.Lock()
							sp.diffPath = filePath
							sp.diffOld = oldContent
							sp.diffNew = content
							sp.diffLines = computed
							sp.diffComputed = true
							diffLines = computed
						}
						viewerState := sp.viewerState
						sp.mu.Unlock()
						widgets.ViewerSurface(p, viewerState, widgets.ViewerSurfaceOptions{
							FilePath:    filePath,
							Language:    syntax.DetectCodeLanguage(filePath),
							Content:     content,
							OldContent:  oldContent,
							DiffLines:   diffLines,
							LayoutCache: s.Env.LayoutCache,
							Highlight:   syntax.ShikiHighlight,
							Width:       396,
						})
					})
				})
			})
		})
}

func (sp *splitPane) renderTerminal(s *shell.Shell, p design.Palette) {
	myui.DynamicOn(func() *shell.PTYHandle {
		_ = s.Rev.Get()
		h := sp.ensureTerminal(s, p.Terminal)
		if h == nil || h.Terminal() == nil {
			return nil
		}
		return h
	}, func(h *shell.PTYHandle) {
		if h != nil && h.Terminal() != nil {
			myui.Box().
				Style(
					style.Position(style.Relative),
					style.Grow(1),
					style.MinHeight(0),
					style.Width(style.Percent(100)),
					style.Radius(8),
					style.Background(p.Terminal.Background),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					h.BindViewFocus(myterm.View(h.Terminal()).Style(
						style.Grow(1),
						style.MinHeight(0),
						style.Width(style.Percent(100)),
						style.Height(style.Percent(100)),
					)).Focus()
					shell.RenderTerminalHoverPill(p, h)
				})
			return
		}
		myui.Dynamic(func() {
			_ = s.Rev.Get()
			cur := sp.ensureTerminal(s, p.Terminal)
			msg := locales.ProjectsStartingTerminal()
			if cur != nil && cur.ErrMsg() != "" {
				msg = cur.ErrMsg()
			}
			myui.Box().Label("Terminal").Style(
				style.Grow(1),
				style.MinHeight(0),
				style.Width(style.Percent(100)),
				style.Padding(12),
				style.Radius(8),
				style.Background(p.Terminal.Background),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				design.Text(msg, design.RoleCode, p, style.TextColor(p.Muted))
			})
		})
	})
}
