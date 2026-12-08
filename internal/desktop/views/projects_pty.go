package views

import (
	"os"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/kit/term"
	"vibevalley.dev/vibevalley/kit/termvt"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
)

// projectPTYHandle owns a real OS PTY terminal session backed by kit/term (kit/pty + kit/termvt)
// and adapts it directly to surfaces.TerminalBackend for GPU rendering.
type projectPTYHandle struct {
	mu           sync.Mutex
	session      *term.Session
	adapter      *surfaces.TermSessionAdapter
	surfaceState *surfaces.TerminalSurfaceState
	cwd          string
	title        string
	errMsg       string
	closed       bool
	onWake       func()
}

// SpawnProjectTerminal spawns a real interactive OS shell PTY in cwd via kit/term.Spawn.
// Every PTY output/cwd/title/exit event triggers onWake so the desktop UI refreshes live.
func SpawnProjectTerminal(cwd string, pal components.TerminalPalette, onWake func()) (*projectPTYHandle, error) {
	resolvedCWD := resolveTerminalCWD(cwd)
	shellBin := resolveLoginShell()
	surfState := surfaces.NewTerminalSurfaceState()
	surfState.ProjectRoot = resolvedCWD
	handle := &projectPTYHandle{
		surfaceState: surfState,
		cwd:          resolvedCWD,
		title:        shellDisplayTitle(shellBin),
		onWake:       onWake,
	}

	var args []string
	if strings.HasSuffix(shellBin, "zsh") || strings.HasSuffix(shellBin, "bash") {
		args = []string{"-i"}
	}

	sess, err := term.Spawn(term.SpawnOptions{
		Cwd:             resolvedCWD,
		Program:         shellBin,
		Args:            args,
		Size:            term.TermSize{Cols: 84, Rows: 24},
		ScrollbackLines: 2000,
		Theme:           surfaces.TermVTTheme(pal),
	}, func(ev term.TermEvent) {
		switch ev.Kind {
		case termvt.EventCwdChanged:
			if ev.Cwd != "" {
				handle.mu.Lock()
				handle.cwd = ev.Cwd
				handle.mu.Unlock()
			}
		case termvt.EventTitleChanged:
			if ev.Title != "" {
				handle.mu.Lock()
				handle.title = ev.Title
				handle.mu.Unlock()
			}
		}
		if onWake != nil {
			onWake()
		}
	})
	if err != nil {
		handle.errMsg = err.Error()
		return handle, err
	}

	handle.session = sess
	handle.adapter = surfaces.NewTermSessionAdapter(sess)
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

// Snapshot returns the current live VT terminal snapshot (or an error notice if spawn failed).
func (h *projectPTYHandle) Snapshot() surfaces.TerminalSnapshot {
	h.mu.Lock()
	adapter := h.adapter
	cwd := h.cwd
	title := h.title
	errMsg := h.errMsg
	h.mu.Unlock()

	if adapter != nil {
		snap := adapter.Snapshot()
		if snap.CWD == "" {
			snap.CWD = cwd
		}
		if snap.Title == "" {
			snap.Title = title
		}
		return snap
	}

	// Honest status when PTY could not be spawned (never fake shell prompts).
	cols, rows := 84, 24
	cells := make([]surfaces.TerminalCell, cols*rows)
	msg := "PTY unavailable"
	if errMsg != "" {
		msg = "PTY spawn failed: " + errMsg
	}
	for c, ch := range msg {
		if c >= cols {
			break
		}
		cells[c] = surfaces.TerminalCell{Text: string(ch)}
	}
	return surfaces.TerminalSnapshot{
		Cols:       cols,
		Rows:       rows,
		Cells:      cells,
		CursorShow: false,
		Title:      title,
		CWD:        cwd,
	}
}

// WriteInput forwards raw keyboard / VT bytes directly into the live OS PTY.
func (h *projectPTYHandle) WriteInput(data []byte) error {
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter == nil || len(data) == 0 {
		return nil
	}
	return adapter.WriteInput(data)
}

// SurfaceState returns this terminal tab's dedicated GPU surface state.
func (h *projectPTYHandle) SurfaceState() *surfaces.TerminalSurfaceState {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	if h.surfaceState == nil {
		h.surfaceState = surfaces.NewTerminalSurfaceState()
		h.surfaceState.ProjectRoot = h.cwd
	}
	st := h.surfaceState
	h.mu.Unlock()
	return st
}

// Resize posts a non-blocking PTY/VT resize event.
func (h *projectPTYHandle) Resize(cols, rows int) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter == nil || cols <= 0 || rows <= 0 {
		return nil
	}
	return adapter.Resize(cols, rows)
}

func (h *projectPTYHandle) SendKey(key termvt.KeyInput) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.SendKey(key)
	}
}

func (h *projectPTYHandle) Paste(text string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.Paste(text)
	}
}

func (h *projectPTYHandle) SendMouse(mouse termvt.MouseInput) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.SendMouse(mouse)
	}
}

func (h *projectPTYHandle) ScrollLines(delta int) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.ScrollLines(delta)
	}
}

func (h *projectPTYHandle) ScrollToBottom() {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.ScrollToBottom()
	}
}

func (h *projectPTYHandle) SelectionStart(at termvt.Point, mode termvt.SelectionMode) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.SelectionStart(at, mode)
	}
}

func (h *projectPTYHandle) SelectionExtend(at termvt.Point) {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.SelectionExtend(at)
	}
}

func (h *projectPTYHandle) SelectionClear() {
	if h == nil {
		return
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter != nil {
		adapter.SelectionClear()
	}
}

func (h *projectPTYHandle) SelectionText() (string, bool) {
	if h == nil {
		return "", false
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter == nil {
		return "", false
	}
	return adapter.SelectionText()
}

func (h *projectPTYHandle) LinkAt(at termvt.Point, projectRoot string) *termvt.LinkMatch {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	adapter := h.adapter
	h.mu.Unlock()
	if adapter == nil {
		return nil
	}
	return adapter.LinkAt(at, projectRoot)
}

// SetTheme updates the live VT palette on theme switches.
func (h *projectPTYHandle) SetTheme(pal components.TerminalPalette) {
	if h == nil {
		return
	}
	h.mu.Lock()
	sess := h.session
	h.mu.Unlock()
	if sess != nil {
		sess.SetTheme(surfaces.TermVTTheme(pal))
	}
}

// IsAlive reports whether the underlying OS shell process is running.
func (h *projectPTYHandle) IsAlive() bool {
	h.mu.Lock()
	sess := h.session
	h.mu.Unlock()
	return sess != nil && sess.IsAlive()
}

// CWD returns the terminal's current working directory.
func (h *projectPTYHandle) CWD() string {
	h.mu.Lock()
	sess := h.session
	fallback := h.cwd
	h.mu.Unlock()
	if sess != nil {
		if cur, ok := sess.Cwd(); ok && cur != "" {
			return cur
		}
	}
	return fallback
}

// Close gracefully shuts down the OS PTY process and frees its file descriptors.
func (h *projectPTYHandle) Close() {
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return
	}
	h.closed = true
	sess := h.session
	h.session = nil
	h.adapter = nil
	h.mu.Unlock()

	if sess != nil {
		sess.ShutdownAndWait(400 * time.Millisecond)
	}
}

// TerminalSnapshotText extracts plain visible text lines from a TerminalSnapshot (used by tests & copy).
func TerminalSnapshotText(snap surfaces.TerminalSnapshot) string {
	if snap.Cols <= 0 || snap.Rows <= 0 || len(snap.Cells) < snap.Cols*snap.Rows {
		return ""
	}
	var out strings.Builder
	for r := 0; r < snap.Rows; r++ {
		var line strings.Builder
		base := r * snap.Cols
		for c := 0; c < snap.Cols; c++ {
			cell := snap.Cells[base+c]
			if cell.Attrs&surfaces.TermAttrWideSpacer != 0 {
				continue
			}
			if cell.Text == "" {
				line.WriteByte(' ')
			} else {
				line.WriteString(cell.Text)
			}
		}
		trimmed := strings.TrimRight(line.String(), " ")
		if trimmed != "" {
			if out.Len() > 0 {
				out.WriteByte('\n')
			}
			out.WriteString(trimmed)
		}
	}
	return out.String()
}

// ActiveTerminalGrid returns the live PTY grid dimensions and text for the workbench's active
// `/projects` companion terminal (for VDP `shell.getTerminalGrid` inspection).
func (w *Workbench) ActiveTerminalGrid() (cols, rows int, text string, ok bool) {
	if w == nil {
		return 0, 0, "", false
	}
	handle := activeProjectPTYHandle(projectsStateFor(w))
	if handle == nil {
		return 0, 0, "", false
	}
	snap := handle.Snapshot()
	return snap.Cols, snap.Rows, TerminalSnapshotText(snap), true
}

// SendActiveTerminalInput writes raw bytes to the workbench's active `/projects` companion PTY
// (for VDP `shell.sendTerminalInput` automation).
func (w *Workbench) SendActiveTerminalInput(data []byte) error {
	if w == nil || len(data) == 0 {
		return nil
	}
	handle := activeProjectPTYHandle(projectsStateFor(w))
	if handle == nil {
		return os.ErrNotExist
	}
	return handle.WriteInput(data)
}

func activeProjectPTYHandle(st *projectsViewState) *projectPTYHandle {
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
