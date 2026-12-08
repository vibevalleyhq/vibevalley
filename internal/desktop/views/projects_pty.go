package views

import (
	"os"
	"strings"
	"sync"
	"time"

	myterm "github.com/egoist/mygo/plugins/terminal"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// projectPTYHandle owns a real OS PTY terminal session backed by MyGo's official
// Ghostty terminal plugin (github.com/egoist/mygo/plugins/terminal, purego + libghostty-vt).
type projectPTYHandle struct {
	mu           sync.Mutex
	term         *myterm.Terminal
	cwd          string
	title        string
	errMsg       string
	exited       bool
	closed       bool
	lastPalette  components.TerminalPalette
	hasPalette   bool
	searchOpen   bool
	searchQuery  *myui.Signal[string]
	searchStatus myterm.SearchStatus
	onOpenLink   func(string) bool
	onWake       func()
}

func papertrailsTerminalTheme(pal components.TerminalPalette) *myterm.Theme {
	return &myterm.Theme{
		Foreground: pal.Foreground,
		Background: pal.Background,
		Cursor:     pal.Cursor,
		Selection:  pal.Selection,
		Palette:    pal.ANSI,
	}
}

// SpawnProjectTerminal spawns a real interactive OS shell PTY in cwd via MyGo's official
// Ghostty terminal plugin (libghostty-vt). Title/exit/search changes invoke onWake;
// terminal cell output repaints natively on the GPU without rebuilding the surrounding view tree.
func SpawnProjectTerminal(cwd string, pal components.TerminalPalette, onWake func()) (*projectPTYHandle, error) {
	resolvedCWD := resolveTerminalCWD(cwd)
	shellBin := resolveLoginShell()
	th := papertrailsTerminalTheme(pal)
	handle := &projectPTYHandle{
		cwd:         resolvedCWD,
		title:       shellDisplayTitle(shellBin),
		lastPalette: pal,
		hasPalette:  true,
		searchQuery: myui.NewSignal(""),
		onWake:      onWake,
	}

	term, err := myterm.New(myterm.Options{
		Dir:              resolvedCWD,
		ShellIntegration: true,
		Font: myterm.Font{
			Family:     components.DefaultTypography.Mono,
			Size:       12.5,
			LineHeight: 1.35,
		},
		Theme:         th,
		DarkTheme:     th,
		Cursor:        myterm.CursorBar,
		Padding:       myterm.Padding{X: 10, Y: 8},
		PaddingColor:  myterm.PaddingExtend,
		ClipboardRead: myterm.ClipboardAsk,
		OpenLink: func(link string) bool {
			handle.mu.Lock()
			fn := handle.onOpenLink
			handle.mu.Unlock()
			if fn != nil {
				return fn(link)
			}
			return false
		},
		OnTitle: func(title string) {
			if title != "" {
				handle.mu.Lock()
				handle.title = title
				handle.mu.Unlock()
			}
		},
		OnExit: func(_ int) {
			handle.mu.Lock()
			handle.exited = true
			handle.mu.Unlock()
			if onWake != nil {
				onWake()
			}
		},
		OnSearch: func(st myterm.SearchStatus) {
			handle.mu.Lock()
			handle.searchStatus = st
			handle.mu.Unlock()
			if onWake != nil {
				onWake()
			}
		},
	})
	if err != nil {
		handle.errMsg = err.Error()
		return handle, err
	}

	handle.term = term
	return handle, nil
}

func resolveTerminalCWD(cwd string) string {
	clean := strings.TrimSpace(cwd)
	if clean != "" && !strings.HasPrefix(clean, "~") {
		if info, err := os.Stat(clean); err == nil && info.IsDir() {
			return clean
		}
	}
	if strings.HasPrefix(clean, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			expanded := home + clean[1:]
			if info, err := os.Stat(expanded); err == nil && info.IsDir() {
				return expanded
			}
		}
	}
	if wd, err := os.Getwd(); err == nil && wd != "" {
		return wd
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		return home
	}
	return "/"
}

func resolveLoginShell() string {
	if sh := strings.TrimSpace(os.Getenv("SHELL")); sh != "" {
		if _, err := os.Stat(sh); err == nil {
			return sh
		}
	}
	for _, cand := range []string{"/bin/zsh", "/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(cand); err == nil {
			return cand
		}
	}
	return "/bin/sh"
}

func shellDisplayTitle(shellBin string) string {
	parts := strings.Split(shellBin, "/")
	if len(parts) > 0 && parts[len(parts)-1] != "" {
		return parts[len(parts)-1]
	}
	return "sh"
}

// Terminal returns the underlying official MyGo Ghostty terminal instance.
func (h *projectPTYHandle) Terminal() *myterm.Terminal {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	return term
}

// ErrMsg returns the spawn error message when PTY creation failed.
func (h *projectPTYHandle) ErrMsg() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	msg := h.errMsg
	h.mu.Unlock()
	return msg
}

// WriteInput sends raw input bytes to the live PTY stdin.
func (h *projectPTYHandle) WriteInput(data []byte) error {
	if h == nil || len(data) == 0 {
		return nil
	}
	h.mu.Lock()
	term := h.term
	closed := h.closed
	h.mu.Unlock()
	if term == nil || closed {
		return nil
	}
	term.Send(data)
	return nil
}

// ClearScreen clears scrollback and the screen above the prompt via libghostty-vt.
func (h *projectPTYHandle) ClearScreen() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	term := h.term
	closed := h.closed
	h.mu.Unlock()
	if term == nil || closed {
		return false
	}
	return term.ClearScreen()
}

// Resize updates the PTY window dimensions in cells.
func (h *projectPTYHandle) Resize(cols, rows int) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	term := h.term
	closed := h.closed
	h.mu.Unlock()
	if term == nil || closed {
		return nil
	}
	term.Resize(cols, rows)
	return nil
}

// SetTheme syncs the Ghostty terminal palette to VibeValley's active light/dark theme.
func (h *projectPTYHandle) SetTheme(pal components.TerminalPalette) {
	if h == nil {
		return
	}
	h.mu.Lock()
	term := h.term
	changed := !h.hasPalette || h.lastPalette != pal
	if changed {
		h.lastPalette = pal
		h.hasPalette = true
	}
	h.mu.Unlock()
	if term != nil && changed {
		th := papertrailsTerminalTheme(pal)
		term.SetTheme(th, th)
	}
}

// SetOpenLink registers the Cmd+click file/link handler for this terminal.
func (h *projectPTYHandle) SetOpenLink(fn func(string) bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.onOpenLink = fn
	h.mu.Unlock()
}

// Search highlights matches in the terminal screen and scrollback using libghostty-vt.
func (h *projectPTYHandle) Search(query string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	if term != nil {
		term.Search(query)
	}
}

// SearchNext selects the next older search match in scrollback.
func (h *projectPTYHandle) SearchNext() {
	if h == nil {
		return
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	if term != nil {
		term.SearchNext()
	}
}

// SearchPrevious selects the previous newer search match.
func (h *projectPTYHandle) SearchPrevious() {
	if h == nil {
		return
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	if term != nil {
		term.SearchPrevious()
	}
}

// EndSearch clears active search highlights.
func (h *projectPTYHandle) EndSearch() {
	if h == nil {
		return
	}
	h.mu.Lock()
	term := h.term
	h.searchStatus = myterm.SearchStatus{}
	h.mu.Unlock()
	if term != nil {
		term.EndSearch()
	}
}

// SearchStatus returns the latest Ghostty search match counts.
func (h *projectPTYHandle) SearchStatus() myterm.SearchStatus {
	if h == nil {
		return myterm.SearchStatus{}
	}
	h.mu.Lock()
	st := h.searchStatus
	h.mu.Unlock()
	return st
}

// Size returns the terminal's current cell dimensions (cols, rows).
func (h *projectPTYHandle) Size() (int, int) {
	if h == nil {
		return 0, 0
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	if term == nil {
		return 0, 0
	}
	return term.Size()
}

// Text returns the terminal's screen and scrollback text (used by VDP inspection and tests).
func (h *projectPTYHandle) Text() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	if term == nil {
		return ""
	}
	return term.Text()
}

// IsAlive reports whether the backing OS PTY shell is running.
func (h *projectPTYHandle) IsAlive() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	alive := h.term != nil && !h.closed && !h.exited
	h.mu.Unlock()
	return alive
}

// CWD returns the latest working directory reported by the shell (OSC 7) or initial cwd.
func (h *projectPTYHandle) CWD() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	term := h.term
	cwd := h.cwd
	h.mu.Unlock()
	if term != nil {
		if dir := term.Dir(); dir != "" {
			return dir
		}
	}
	return cwd
}

// Title returns the latest terminal title (OSC 0/2) or shell name.
func (h *projectPTYHandle) Title() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	term := h.term
	title := h.title
	h.mu.Unlock()
	if term != nil {
		if t := term.Title(); t != "" {
			return t
		}
	}
	return title
}

// Close terminates the PTY child process and frees libghostty-vt resources.
func (h *projectPTYHandle) Close() {
	if h == nil {
		return
	}
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	term := h.term
	h.term = nil
	h.mu.Unlock()
	if term != nil {
		term.Close()
	}
}

// Close closes all live PTY sessions, releases transient pixel buffers, and cancels all
// background TaskGroups owned by the Workbench (VV-029).
func (w *Workbench) Close() {
	if w == nil {
		return
	}
	w.mu.Lock()
	splitTerm := w.SplitTerm
	w.SplitTerm = nil
	rpcTG := w.rpcTasks
	w.rpcTasks = nil
	projSt := w.projectsState
	notesSt := w.notesState
	videoSt := w.videoState
	boardEx := w.boardExtra
	agentsSt := w.agentsState
	runtimesSt := w.runtimesState
	settingsEx := w.settingsExtra
	farmSt := w.farmState
	dashSt := w.dashboardState
	w.mu.Unlock()

	if splitTerm != nil {
		splitTerm.Close()
	}
	if rpcTG != nil {
		_ = rpcTG.Shutdown(time.Second)
	}
	if projSt != nil {
		projSt.mu.Lock()
		streamTG := projSt.StreamTasks
		projSt.StreamTasks = nil
		if projSt.StreamCancel != nil {
			projSt.StreamCancel()
			projSt.StreamCancel = nil
		}
		for id, h := range projSt.PTYs {
			if h != nil {
				h.Close()
			}
			delete(projSt.PTYs, id)
		}
		projSt.mu.Unlock()
		if streamTG != nil {
			_ = streamTG.Shutdown(time.Second)
		}
	}
	if notesSt != nil {
		notesSt.mu.Lock()
		tg := notesSt.tasks
		notesSt.tasks = nil
		if notesSt.CoverSurface != nil && notesSt.CoverSurface.Renderer != nil {
			notesSt.CoverSurface.Renderer.ReleaseTransientTargets()
		}
		notesSt.mu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if videoSt != nil {
		videoSt.mu.Lock()
		videoSt.cancelExportLocked()
		tg := videoSt.exportTasks
		videoSt.exportTasks = nil
		videoSt.mu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if boardEx != nil {
		boardExtraMu.Lock()
		tg := boardEx.tasks
		boardEx.tasks = nil
		boardExtraMu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if agentsSt != nil {
		agentsStateMu.Lock()
		tg := agentsSt.tasks
		agentsSt.tasks = nil
		agentsStateMu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if runtimesSt != nil {
		runtimesStateMu.Lock()
		tg := runtimesSt.tasks
		runtimesSt.tasks = nil
		runtimesStateMu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if settingsEx != nil {
		settingsExtraMu.Lock()
		tg := settingsEx.tasks
		settingsEx.tasks = nil
		settingsExtraMu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if dashSt != nil {
		dashboardStateMu.Lock()
		tg := dashSt.tasks
		dashSt.tasks = nil
		dashboardStateMu.Unlock()
		if tg != nil {
			_ = tg.Shutdown(time.Second)
		}
	}
	if farmSt != nil {
		farmSt.mu.Lock()
		if farmSt.surface != nil && farmSt.surface.Renderer != nil {
			farmSt.surface.Renderer.ReleaseTransientTargets()
		}
		farmSt.mu.Unlock()
	}
}

// ActiveTerminalGrid returns the live PTY grid dimensions and text for the workbench's active
// `/projects` companion terminal (for VDP `shell.getTerminalGrid` inspection).
func (w *Workbench) ActiveTerminalGrid() (cols, rows int, text string, ok bool) {
	if w == nil {
		return 0, 0, "", false
	}
	h := activeProjectPTYHandle(projectsStateFor(w))
	if h == nil {
		return 0, 0, "", false
	}
	cols, rows = h.Size()
	return cols, rows, h.Text(), cols > 0 && rows > 0
}

// SendActiveTerminalInput writes raw bytes to the workbench's active `/projects` companion PTY
// (for VDP `shell.sendTerminalInput` automation).
func (w *Workbench) SendActiveTerminalInput(data []byte) error {
	if w == nil || len(data) == 0 {
		return nil
	}
	h := activeProjectPTYHandle(projectsStateFor(w))
	if h == nil {
		return os.ErrNotExist
	}
	return h.WriteInput(data)
}

func activeProjectPTYHandle(st *projectsViewState) *projectPTYHandle {
	if st == nil {
		return nil
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.ActiveRightTermID != "" {
		if h := st.PTYs[st.ActiveRightTermID]; h != nil {
			return h
		}
	}
	for _, rt := range st.RightTerminals {
		if h := st.PTYs[rt.TermID]; h != nil && h.IsAlive() {
			return h
		}
	}
	if repo := st.activeRepoLocked(); repo != nil {
		if sess := repo.Layout.ActiveSessionPtr(); sess != nil {
			if tab := sess.ActiveCompanionTab(); tab != nil && tab.Kind.TerminalID != "" {
				if h := st.PTYs[tab.Kind.TerminalID]; h != nil {
					return h
				}
			}
		}
	}
	for _, h := range st.PTYs {
		if h != nil && h.IsAlive() {
			return h
		}
	}
	return nil
}
