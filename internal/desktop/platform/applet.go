package platform

import (
	"errors"
	"sort"
	"sync"

	"github.com/egoist/mygo"
)

// AppletSpec describes one installed light-applet that can be launched in an isolated
// sandboxed system WebView window via mygo.NewWindow (replacing Swift apps/shim).
type AppletSpec struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// AppletRegistry manages installed light-applets and their optional sandboxed windows.
type AppletRegistry struct {
	mu      sync.Mutex
	applets map[string]AppletSpec
	windows map[string]*mygo.Window
}

// NewAppletRegistry creates an empty AppletRegistry.
func NewAppletRegistry() *AppletRegistry {
	return &AppletRegistry{
		applets: make(map[string]AppletSpec),
		windows: make(map[string]*mygo.Window),
	}
}

// Install registers or updates an applet spec.
func (r *AppletRegistry) Install(spec AppletSpec) error {
	if spec.ID == "" || spec.URL == "" {
		return errors.New("applet: id and url are required")
	}
	if spec.Name == "" {
		spec.Name = spec.ID
	}
	if spec.Width <= 0 {
		spec.Width = 960
	}
	if spec.Height <= 0 {
		spec.Height = 680
	}
	r.mu.Lock()
	r.applets[spec.ID] = spec
	r.mu.Unlock()
	return nil
}

// Uninstall removes an applet and closes its open window if any.
func (r *AppletRegistry) Uninstall(id string) bool {
	r.mu.Lock()
	_, ok := r.applets[id]
	delete(r.applets, id)
	win := r.windows[id]
	delete(r.windows, id)
	r.mu.Unlock()
	if win != nil && !win.IsDestroyed() {
		win.Close()
	}
	return ok
}

// List returns all installed applets sorted by ID.
func (r *AppletRegistry) List() []AppletSpec {
	r.mu.Lock()
	out := make([]AppletSpec, 0, len(r.applets))
	for _, spec := range r.applets {
		out = append(out, spec)
	}
	r.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Open launches an installed applet inside an isolated sandboxed system WebView window.
func (r *AppletRegistry) Open(id string) (*mygo.Window, error) {
	r.mu.Lock()
	spec, ok := r.applets[id]
	if !ok {
		r.mu.Unlock()
		return nil, errors.New("applet: not installed")
	}
	if existing := r.windows[id]; existing != nil && !existing.IsDestroyed() {
		r.mu.Unlock()
		existing.Focus()
		return existing, nil
	}
	r.mu.Unlock()

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:  spec.Name,
		URL:    spec.URL,
		Width:  spec.Width,
		Height: spec.Height,
	})
	win.OnClosed(func() {
		r.mu.Lock()
		delete(r.windows, id)
		r.mu.Unlock()
	})
	r.mu.Lock()
	r.windows[id] = win
	r.mu.Unlock()
	return win, nil
}
