package shell

import (
	"os"
	"strings"
	"sync"

	myterm "github.com/egoist/mygo/plugins/terminal"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// PTYHandle owns a real OS PTY terminal session backed by MyGo's official
// Ghostty terminal plugin (github.com/egoist/mygo/plugins/terminal, purego + libghostty-vt).
type PTYHandle struct {
	mu           sync.Mutex
	term         *myterm.Terminal
	cwd          string
	title        string
	errMsg       string
	exited       bool
	closed       bool
	lastPalette  design.TerminalPalette
	hasPalette   bool
	searchOpen   bool
	searchQuery  *myui.Signal[string]
	searchStatus myterm.SearchStatus
	hoveredLink  *myui.Signal[TerminalHoverLink]
	onOpenLink   func(string) bool
	onWake       func()
}

func papertrailsTerminalTheme(pal design.TerminalPalette) *myterm.Theme {
	return &myterm.Theme{
		Foreground: pal.Foreground,
		Background: pal.Background,
		Cursor:     pal.Cursor,
		Selection:  pal.Selection,
		Palette:    pal.ANSI,
	}
}

// SpawnTerminal spawns a real interactive OS shell PTY in cwd via MyGo's official
// Ghostty terminal plugin (libghostty-vt). Title/exit/search changes invoke onWake;
// terminal cell output repaints natively on the GPU without rebuilding the surrounding view tree.
func SpawnTerminal(cwd string, pal design.TerminalPalette, onWake func()) (*PTYHandle, error) {
	resolvedCWD := ResolveTerminalCWD(cwd)
	shellBin := ResolveLoginShell()
	th := papertrailsTerminalTheme(pal)
	handle := &PTYHandle{
		cwd:         resolvedCWD,
		title:       ShellDisplayTitle(shellBin),
		lastPalette: pal,
		hasPalette:  true,
		searchQuery: myui.NewSignal(""),
		hoveredLink: myui.NewSignal(TerminalHoverLink{}),
		onWake:      onWake,
	}

	term, err := myterm.New(myterm.Options{
		Dir:              resolvedCWD,
		ShellIntegration: true,
		Font: myterm.Font{
			Family:     design.DefaultTypography.TerminalMono,
			Size:       13,
			LineHeight: 1.45,
			Thicken:    true,
		},
		Theme:           th,
		DarkTheme:       th,
		MinimumContrast: 3.0,
		Cursor:          myterm.CursorBar,
		Padding:         myterm.Padding{X: 14, Y: 10},
		PaddingColor:    myterm.PaddingExtend,
		ClipboardRead:   myterm.ClipboardAsk,
		OnHoverLink: func(link string, path bool, _ myui.Rect) {
			next := TerminalHoverLink{Link: link, Path: path}
			if handle.hoveredLink.Peek() != next {
				handle.hoveredLink.Set(next)
			}
		},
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

// ResolveTerminalCWD resolves a valid working directory for a newly spawned PTY.
func ResolveTerminalCWD(cwd string) string {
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

// ResolveLoginShell locates the user's configured login shell binary.
func ResolveLoginShell() string {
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

// ShellDisplayTitle returns the short display name of a shell binary path.
func ShellDisplayTitle(shellBin string) string {
	parts := strings.Split(shellBin, "/")
	if len(parts) > 0 && parts[len(parts)-1] != "" {
		return parts[len(parts)-1]
	}
	return "sh"
}

// Terminal returns the underlying official MyGo Ghostty terminal instance.
func (h *PTYHandle) Terminal() *myterm.Terminal {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	term := h.term
	h.mu.Unlock()
	return term
}

// ErrMsg returns the spawn error message when PTY creation failed.
func (h *PTYHandle) ErrMsg() string {
	if h == nil {
		return ""
	}
	h.mu.Lock()
	msg := h.errMsg
	h.mu.Unlock()
	return msg
}

// WriteInput sends raw input bytes to the live PTY stdin.
func (h *PTYHandle) WriteInput(data []byte) error {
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
func (h *PTYHandle) ClearScreen() bool {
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
func (h *PTYHandle) Resize(cols, rows int) error {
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
func (h *PTYHandle) SetTheme(pal design.TerminalPalette) {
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
func (h *PTYHandle) SetOpenLink(fn func(string) bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.onOpenLink = fn
	h.mu.Unlock()
}

// HoveredLink returns the reactive signal tracking the currently Cmd/Ctrl-hovered link.
func (h *PTYHandle) HoveredLink() *myui.Signal[TerminalHoverLink] {
	if h == nil {
		return nil
	}
	return h.hoveredLink
}

// SearchOpen reports whether the terminal search bar is currently visible.
func (h *PTYHandle) SearchOpen() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	open := h.searchOpen
	h.mu.Unlock()
	return open
}

// SetSearchOpen sets the terminal search bar visibility.
func (h *PTYHandle) SetSearchOpen(open bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	h.searchOpen = open
	h.mu.Unlock()
}

// ToggleSearchOpen flips the terminal search bar visibility and returns the new state.
func (h *PTYHandle) ToggleSearchOpen() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	h.searchOpen = !h.searchOpen
	open := h.searchOpen
	h.mu.Unlock()
	return open
}

// SearchQuery returns the reactive search query signal for this terminal.
func (h *PTYHandle) SearchQuery() *myui.Signal[string] {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	sig := h.searchQuery
	h.mu.Unlock()
	return sig
}

// Search highlights matches in the terminal screen and scrollback using libghostty-vt.
func (h *PTYHandle) Search(query string) {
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
func (h *PTYHandle) SearchNext() {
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
func (h *PTYHandle) SearchPrevious() {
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
func (h *PTYHandle) EndSearch() {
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
func (h *PTYHandle) SearchStatus() myterm.SearchStatus {
	if h == nil {
		return myterm.SearchStatus{}
	}
	h.mu.Lock()
	st := h.searchStatus
	h.mu.Unlock()
	return st
}

// Size returns the terminal's current cell dimensions (cols, rows).
func (h *PTYHandle) Size() (int, int) {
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
func (h *PTYHandle) Text() string {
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
func (h *PTYHandle) IsAlive() bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	alive := h.term != nil && !h.closed && !h.exited
	h.mu.Unlock()
	return alive
}

// CWD returns the latest working directory reported by the shell (OSC 7) or initial cwd.
func (h *PTYHandle) CWD() string {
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
func (h *PTYHandle) Title() string {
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
func (h *PTYHandle) Close() {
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
