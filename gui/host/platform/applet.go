package platform

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/egoist/mygo"
)

// AppletSocketFilename is the Unix domain socket filename for out-of-process applet shims.
const AppletSocketFilename = "applet.sock"

// AppletSpec describes one installed light-applet that can be launched in an isolated
// sandboxed system WebView window via mygo.NewWindow (replacing Swift apps/shim).
type AppletSpec struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	URL    string `json:"url"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// RemoteLayer represents a hosted out-of-process compositing surface descriptor
// (matching apps/mac/src/platform/remote_layer_ffi.rs & hosted/applet/remote_layer.rs).
// In pure Go + MyGo, applets run in isolated native MyGo WebView windows and expose
// this structured RemoteLayer / CALayerHost-compatible context descriptor.
type RemoteLayer struct {
	ContextID uint32  `json:"contextId"`
	NoteID    string  `json:"noteId"`
	Width     float64 `json:"width"`
	Height    float64 `json:"height"`
	Scale     float64 `json:"scale"`
	Kind      string  `json:"kind"` // "mygo-webview" or "CALayerHost"
	Attached  bool    `json:"attached"`
}

// AppletMessage is one JSON-line frame exchanged over the AppletBridge Unix socket
// (mirroring apps/mac/src/hosted/applet/protocol.rs ShimToHost / HostToShim).
type AppletMessage struct {
	Type      string  `json:"type"`
	NoteID    string  `json:"noteId,omitempty"`
	Width     float64 `json:"width,omitempty"`
	Height    float64 `json:"height,omitempty"`
	Scale     float64 `json:"scale,omitempty"`
	ContextID uint32  `json:"contextId,omitempty"`
	X         float64 `json:"x,omitempty"`
	Y         float64 `json:"y,omitempty"`
	Key       string  `json:"key,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// AppletBridge hosts the local Unix domain socket JSON-lines protocol between
// VibeValley desktop and standalone note applet bundles.
type AppletBridge struct {
	socketPath string
	mu         sync.Mutex
	ln         net.Listener
	layers     map[string]RemoteLayer
	nextCtxID  uint32
	onMessage  func(AppletMessage) *AppletMessage
}

// NewAppletBridge creates a new AppletBridge bound to <home>/applet.sock.
func NewAppletBridge(homeDir string, onMessage func(AppletMessage) *AppletMessage) *AppletBridge {
	return &AppletBridge{
		socketPath: filepath.Join(homeDir, AppletSocketFilename),
		layers:     make(map[string]RemoteLayer),
		nextCtxID:  1,
		onMessage:  onMessage,
	}
}

// SocketPath returns the bridge Unix socket path.
func (b *AppletBridge) SocketPath() string { return b.socketPath }

// Start begins listening on the Unix socket and dispatching NDJSON AppletMessage frames.
func (b *AppletBridge) Start(ctx context.Context) error {
	if err := os.MkdirAll(filepath.Dir(b.socketPath), 0o700); err != nil {
		return err
	}
	_ = os.Remove(b.socketPath)
	ln, err := net.Listen("unix", b.socketPath)
	if err != nil {
		return fmt.Errorf("applet bridge listen: %w", err)
	}
	_ = os.Chmod(b.socketPath, 0o600)
	b.mu.Lock()
	b.ln = ln
	b.mu.Unlock()

	//ward:allow bare-go
	go func() {
		defer func() { _ = ln.Close() }()
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			//ward:allow bare-go
			go b.serveConn(ctx, conn)
		}
	}()
	return nil
}

func (b *AppletBridge) serveConn(_ context.Context, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	scanner := bufio.NewScanner(conn)
	scanner.Buffer(make([]byte, 0, 16*1024), 1<<20)
	enc := json.NewEncoder(conn)
	for scanner.Scan() {
		var msg AppletMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			_ = enc.Encode(AppletMessage{Type: "error", Error: err.Error()})
			continue
		}
		reply := b.HandleMessage(msg)
		if reply != nil {
			_ = enc.Encode(reply)
		}
	}
}

// HandleMessage processes one AppletMessage (attach/resize/detach) and updates RemoteLayer state.
func (b *AppletBridge) HandleMessage(msg AppletMessage) *AppletMessage {
	switch msg.Type {
	case "attach":
		b.mu.Lock()
		ctxID := b.nextCtxID
		b.nextCtxID++
		layer := RemoteLayer{
			ContextID: ctxID,
			NoteID:    msg.NoteID,
			Width:     msg.Width,
			Height:    msg.Height,
			Scale:     max(msg.Scale, 1),
			Kind:      "CALayerHost",
			Attached:  true,
		}
		b.layers[msg.NoteID] = layer
		b.mu.Unlock()
		return &AppletMessage{Type: "attached", NoteID: msg.NoteID, ContextID: ctxID}
	case "resize":
		b.mu.Lock()
		if layer, ok := b.layers[msg.NoteID]; ok {
			layer.Width = msg.Width
			layer.Height = msg.Height
			if msg.Scale > 0 {
				layer.Scale = msg.Scale
			}
			b.layers[msg.NoteID] = layer
		}
		b.mu.Unlock()
		return &AppletMessage{Type: "resized", NoteID: msg.NoteID}
	case "detach":
		b.mu.Lock()
		delete(b.layers, msg.NoteID)
		b.mu.Unlock()
		return &AppletMessage{Type: "detached", NoteID: msg.NoteID}
	}
	if b.onMessage != nil {
		return b.onMessage(msg)
	}
	return &AppletMessage{Type: "ack", NoteID: msg.NoteID}
}

// RemoteLayers returns all currently attached RemoteLayer descriptors.
func (b *AppletBridge) RemoteLayers() []RemoteLayer {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]RemoteLayer, 0, len(b.layers))
	for _, l := range b.layers {
		out = append(out, l)
	}
	return out
}

// Close shuts down the AppletBridge listener and removes the socket file.
func (b *AppletBridge) Close() error {
	b.mu.Lock()
	ln := b.ln
	b.ln = nil
	b.mu.Unlock()
	var err error
	if ln != nil {
		err = ln.Close()
	}
	_ = os.Remove(b.socketPath)
	return err
}

// AppletRegistry manages installed light-applets, their optional sandboxed WebView windows,
// and attached RemoteLayer compositing descriptors.
type AppletRegistry struct {
	mu      sync.Mutex
	applets map[string]AppletSpec
	windows map[string]*mygo.Window
	layers  map[string]RemoteLayer
}

// NewAppletRegistry creates an empty AppletRegistry.
func NewAppletRegistry() *AppletRegistry {
	return &AppletRegistry{
		applets: make(map[string]AppletSpec),
		windows: make(map[string]*mygo.Window),
		layers:  make(map[string]RemoteLayer),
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

// Uninstall removes an applet, detaches any RemoteLayer, and closes its open window if any.
func (r *AppletRegistry) Uninstall(id string) bool {
	r.mu.Lock()
	_, ok := r.applets[id]
	delete(r.applets, id)
	delete(r.layers, id)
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
	slices.SortFunc(out, func(a, b AppletSpec) int { return cmp.Compare(a.ID, b.ID) })
	return out
}

// AttachRemoteLayer binds a RemoteLayer / CALayerHost descriptor to an applet ID.
func (r *AppletRegistry) AttachRemoteLayer(layer RemoteLayer) {
	if layer.NoteID == "" {
		return
	}
	r.mu.Lock()
	r.layers[layer.NoteID] = layer
	r.mu.Unlock()
}

// RemoteLayers returns all attached RemoteLayer descriptors sorted by NoteID.
func (r *AppletRegistry) RemoteLayers() []RemoteLayer {
	r.mu.Lock()
	out := make([]RemoteLayer, 0, len(r.layers))
	for _, l := range r.layers {
		out = append(out, l)
	}
	r.mu.Unlock()
	slices.SortFunc(out, func(a, b RemoteLayer) int { return cmp.Compare(a.NoteID, b.NoteID) })
	return out
}

// Open launches an installed applet inside an isolated sandboxed system WebView window.
func (r *AppletRegistry) Open(id string) (*mygo.Window, error) {
	return r.OpenApplet(id)
}

// OpenApplet launches an installed applet inside an isolated sandboxed system WebView window.
func (r *AppletRegistry) OpenApplet(id string) (*mygo.Window, error) {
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
		delete(r.layers, id)
		r.mu.Unlock()
	})
	r.mu.Lock()
	r.windows[id] = win
	r.layers[id] = RemoteLayer{
		ContextID: uint32(win.ID()),
		NoteID:    id,
		Width:     float64(spec.Width),
		Height:    float64(spec.Height),
		Scale:     1,
		Kind:      "mygo-webview",
		Attached:  true,
	}
	r.mu.Unlock()
	return win, nil
}
