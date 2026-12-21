package desktop

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	myterm "github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/locales"
)

// splitPane owns the workbench's companion right-hand split pane (GPU Terminal or File/Diff Viewer).
type splitPane struct {
	mu sync.RWMutex

	modeSig      *myui.Signal[string] // "terminal" | "viewer"
	revSig       *myui.Signal[uint64]
	termCWD      string
	term         *workspace.PTYHandle
	termSpawning bool
	viewerState  *design.ViewerSurfaceState
	filePath     string
	content      string
	oldContent   string
	diffPath     string
	diffOld      string
	diffNew      string
	diffLines    []design.DiffLine
	diffComputed bool
}

func newSplitPane() *splitPane {
	return &splitPane{
		modeSig:     myui.NewSignal("terminal"),
		revSig:      myui.NewSignal[uint64](0),
		viewerState: design.NewViewerSurfaceState(design.ViewerDiff),
	}
}

func (sp *splitPane) bump(s *Shell) {
	if sp == nil {
		return
	}
	if sp.revSig != nil {
		sp.revSig.Update(func(v uint64) uint64 { return v + 1 })
	}
	if s != nil {
		s.Invalidate()
	}
}

func (sp *splitPane) OpenTerminal(s *Shell, cwd string) {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	needReset := cwd != "" && cwd != sp.termCWD
	if cwd != "" {
		sp.termCWD = cwd
	}
	var old *workspace.PTYHandle
	if needReset && sp.term != nil {
		old = sp.term
		sp.term = nil
	}
	sp.mu.Unlock()
	if old != nil {
		old.Close()
	}
	if sp.modeSig != nil && sp.modeSig.Peek() != "terminal" {
		sp.modeSig.Set("terminal")
	}
	if s != nil {
		s.SetSplitPaneOpen(true)
	}
	sp.bump(s)
}

func (sp *splitPane) OpenFile(s *Shell, path string) {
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

func (sp *splitPane) openFileInViewer(s *Shell, path, content string, loadedOK bool) {
	sp.mu.Lock()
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

	if sp.modeSig != nil && sp.modeSig.Peek() != "viewer" {
		sp.modeSig.Set("viewer")
	}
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
	}
	sp.bump(s)
}

func (sp *splitPane) Close() {
	if sp == nil {
		return
	}
	sp.mu.Lock()
	h := sp.term
	sp.term = nil
	sp.termSpawning = false
	sp.mu.Unlock()
	if h != nil {
		h.Close()
	}
}

func (sp *splitPane) bindTerminalOpenLink(s *Shell, h *workspace.PTYHandle, baseCWD string) {
	if h == nil {
		return
	}
	activeHandle := h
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
		sp.openFileInViewer(s, res.RelPath, content, true)
		return true
	})
}

func (sp *splitPane) ensureTerminal(s *Shell, pal design.TerminalPalette) *workspace.PTYHandle {
	sp.mu.Lock()
	h := sp.term
	cwd := sp.termCWD
	if h != nil {
		sp.mu.Unlock()
		h.SetTheme(pal)
		return h
	}
	if s != nil && s.IsLiveUI() {
		if sp.termSpawning {
			sp.mu.Unlock()
			return nil
		}
		sp.termSpawning = true
		sp.mu.Unlock()
		s.Tasks().Go("split-pane-pty", func(_ context.Context) {
			spawned, _ := workspace.SpawnTerminal(cwd, pal, func() {
				s.WakeFromBackground()
			})
			s.UpdateOnMain(func() {
				sp.mu.Lock()
				sp.termSpawning = false
				var drop *workspace.PTYHandle
				if sp.term == nil {
					sp.term = spawned
					h = spawned
				} else {
					drop = spawned
					h = sp.term
				}
				sp.mu.Unlock()
				if drop != nil {
					drop.Close()
				}
				sp.bindTerminalOpenLink(s, h, cwd)
				sp.bump(s)
			})
		})
		return nil
	}
	sp.mu.Unlock()

	spawned, _ := workspace.SpawnTerminal(cwd, pal, func() {
		if s != nil {
			s.WakeFromBackground()
		}
	})
	sp.mu.Lock()
	var drop *workspace.PTYHandle
	if sp.term == nil {
		sp.term = spawned
		h = spawned
	} else {
		drop = spawned
		h = sp.term
	}
	sp.mu.Unlock()
	if drop != nil {
		drop.Close()
	}
	sp.bindTerminalOpenLink(s, h, cwd)
	return h
}

func (sp *splitPane) Render(s *Shell) {
	p := s.Env.Palette

	myui.Column().
		Label("workbench-split-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Dynamic(func() {
				mode := sp.modeSig.Get()
				modeOpts := []design.SegmentedOption{
					{ID: "terminal", Label: locales.CommonTerminal(), TestLabel: "Terminal", Icon: "terminal"},
					{ID: "viewer", Label: locales.RegistryViewer(), TestLabel: "Viewer", Icon: "diff"},
				}
				modeSel := myui.NewSignal(max(0, slices.IndexFunc(modeOpts, func(o design.SegmentedOption) bool { return o.ID == mode })))
				design.Toolbar(p, func() {
					design.Segmented(modeSel, modeOpts, false, p).OnChange(func() {
						next := modeOpts[modeSel.Peek()].ID
						sp.modeSig.Set(next)
						sp.bump(s)
					})
				}, func() {
					design.IconButton("close", locales.RegistryCloseSplitPane(), false, p).OnClick(func() {
						s.SetSplitPaneOpen(false)
					})
				})
			})

			myui.Column().Style(style.Grow(1), style.MinHeight(0), style.Padding(10)).Children(func() {
				myui.DynamicOn(func() bool {
					return sp.modeSig.Get() == "terminal"
				}, func(isTerm bool) {
					if isTerm {
						sp.renderTerminal(s, p)
						return
					}
					myui.Dynamic(func() {
						_ = sp.revSig.Get()
						sp.mu.Lock()
						filePath := sp.filePath
						content := sp.content
						oldContent := sp.oldContent
						var diffLines []design.DiffLine
						if sp.diffComputed && sp.diffPath == filePath && sp.diffOld == oldContent && sp.diffNew == content {
							diffLines = sp.diffLines
						} else {
							sp.mu.Unlock()
							computed := design.ComputeLineDiff(oldContent, content)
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
						design.ViewerSurface(p, viewerState, design.ViewerSurfaceOptions{
							FilePath:    filePath,
							Language:    design.DetectCodeLanguage(filePath),
							Content:     content,
							OldContent:  oldContent,
							DiffLines:   diffLines,
							LayoutCache: s.Env.LayoutCache,
							Highlight:   design.ShikiHighlight,
							Width:       396,
						})
					})
				})
			})
		})
}

func (sp *splitPane) renderTerminal(s *Shell, p design.Palette) {
	myui.DynamicOn(func() *workspace.PTYHandle {
		_ = sp.revSig.Get()
		h := sp.ensureTerminal(s, p.Terminal)
		if h == nil || h.Terminal() == nil {
			return nil
		}
		return h
	}, func(h *workspace.PTYHandle) {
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
					workspace.RenderTerminalHoverPill(p, h)
				})
			return
		}
		myui.Dynamic(func() {
			_ = sp.revSig.Get()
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
