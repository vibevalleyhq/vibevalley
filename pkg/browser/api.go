package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"sync"
	"sync/atomic"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
	kitnet "vibevalley.dev/vibevalley/pkg/net"
)

var (
	// ErrDisallowedScheme is returned when navigating to a non-http(s) URL (e.g. file://, javascript:).
	ErrDisallowedScheme = errors.New("browser: only http and https URLs are permitted")
	// ErrBlockedHostPort is returned when navigating to VibeValley's own loopback port or a forbidden private IP.
	ErrBlockedHostPort = errors.New("browser: target host or port is blocked by navigation policy")
	// ErrEvaluateDisabled is returned when browser_evaluate is called without explicit Policy.AllowEvaluate.
	ErrEvaluateDisabled = errors.New("browser: arbitrary JavaScript evaluation is disabled by policy")
	// ErrStaleSnapshot is returned when an action references an outdated snapshotId after navigation.
	ErrStaleSnapshot = errors.New("browser: stale snapshotId; call browser_snapshot to refresh element refs")
	// ErrUnknownRef is returned when an action references an element ref not present in the active snapshot.
	ErrUnknownRef = errors.New("browser: element ref not found in active snapshot")
)

// Policy enforces URL navigation boundaries, SSRF protection, and self-loopback isolation.
type Policy struct {
	BlockedLoopbackPorts func() []int
	AllowedLocalPorts    []int
	AllowLocalDev        bool
	AllowEvaluate        bool
	SkipDNSResolution    bool
}

// Options configures a Browser Use Engine.
type Options struct {
	CDPURL     string
	BinaryPath string
	ProfileDir string
	Headless   bool
	Policy     Policy
}

// TabInfo describes one open browser page target.
type TabInfo struct {
	TargetID string `json:"targetId"`
	Title    string `json:"title"`
	URL      string `json:"url"`
	Attached bool   `json:"attached"`
}

// ConsoleEntry records one browser console or runtime exception entry.
type ConsoleEntry struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// NetworkEntry records one failed HTTP response (>= 400) or network transport failure.
type NetworkEntry struct {
	URL       string `json:"url"`
	Status    int    `json:"status,omitempty"`
	ErrorText string `json:"errorText,omitempty"`
}

// NavigateResult summarizes the outcome of Engine.Navigate.
type NavigateResult struct {
	URL        string `json:"url"`
	FrameID    string `json:"frameId,omitempty"`
	SnapshotID string `json:"snapshotId"`
}

// ScreenshotResult summarizes a captured viewport screenshot.
type ScreenshotResult struct {
	Format     string `json:"format"`
	ByteLength int    `json:"byteLength"`
	SavedPath  string `json:"savedPath,omitempty"`
	Base64     string `json:"base64,omitempty"`
}

// Engine manages a pure-Go CDP browser session, AX-tree short-ref snapshots,
// snapshot epoch validation, console ring buffering, and navigation policy checks.
type Engine struct {
	opts Options

	mu        sync.Mutex
	conn      *CDPConn
	launched  *LaunchedBrowser
	targetID  string
	sessionID string
	frameID   string
	epoch     uint64
	refs      map[string]int64
	lastURL   string
	lastTitle string
	console   []ConsoleEntry
	network   []NetworkEntry
}

// AXValue represents a CDP Accessibility.AXValue object.
type AXValue struct {
	Type  string          `json:"type"`
	Value json.RawMessage `json:"value,omitempty"`
}

// AXProperty represents one named property on a CDP AXNode.
type AXProperty struct {
	Name  string   `json:"name"`
	Value *AXValue `json:"value,omitempty"`
}

// RawAXNode matches one node returned by CDP Accessibility.getFullAXTree.
type RawAXNode struct {
	NodeID           string       `json:"nodeId"`
	Ignored          bool         `json:"ignored"`
	Role             *AXValue     `json:"role,omitempty"`
	Name             *AXValue     `json:"name,omitempty"`
	Value            *AXValue     `json:"value,omitempty"`
	Description      *AXValue     `json:"description,omitempty"`
	BackendDOMNodeID int64        `json:"backendDOMNodeId,omitempty"`
	ChildIDs         []string     `json:"childIds,omitempty"`
	Properties       []AXProperty `json:"properties,omitempty"`
}

// Snapshot holds a distilled AX-tree view of the current page with short actionable
// element references ([e1], [e2], ...) bound to SnapshotID.
type Snapshot struct {
	SnapshotID string           `json:"snapshotId"`
	URL        string           `json:"url"`
	Title      string           `json:"title"`
	Text       string           `json:"text"`
	Refs       map[string]int64 `json:"-"`
	RefCount   int              `json:"refCount"`
}

// EventHandler receives asynchronous CDP domain events from a CDPConn.
type EventHandler func(sessionID, method string, params json.RawMessage)

// CDPConn multiplexes Chrome DevTools Protocol JSON-RPC calls and events over one WebSocket.
type CDPConn struct {
	ws      *kitnet.WSConn
	tasks   *kitcore.TaskGroup
	readCtx context.Context
	cancel  context.CancelFunc
	onEvent EventHandler

	nextID    atomic.Int64
	mu        sync.Mutex
	pending   map[int64]chan cdpReply
	closedErr error
	closeOnce sync.Once
}

// LaunchOptions configures launching a local isolated Chromium-family browser process.
type LaunchOptions struct {
	BinaryPath string
	ProfileDir string
	Headless   bool
}

// LaunchedBrowser holds a running local Chromium subprocess and its discovered CDP WebSocket URL.
type LaunchedBrowser struct {
	WSURL string
	cmd   *exec.Cmd
	tasks *kitcore.TaskGroup
	once  sync.Once
}

// NewEngine constructs a lazy Browser Use Engine with sensible headless defaults.
func NewEngine(opts Options) *Engine {
	return newEngine(opts)
}

// DistillAXTree converts a flat CDP Accessibility.getFullAXTree node slice into a Snapshot.
func DistillAXTree(snapshotID, pageURL, title string, nodes []RawAXNode, maxNodes int) Snapshot {
	return distillAXTree(snapshotID, pageURL, title, nodes, maxNodes)
}

// DialCDP connects to a CDP WebSocket endpoint (ws://... or http://127.0.0.1:<port>).
func DialCDP(ctx context.Context, endpoint string, onEvent EventHandler) (*CDPConn, error) {
	return dialCDP(ctx, endpoint, onEvent)
}

// FindBrowserBinary locates an installed Chromium-family browser executable on the host.
func FindBrowserBinary() (string, error) {
	return findBrowserBinary()
}

// LaunchChromium spawns an isolated Chromium subprocess and waits for its DevTools WebSocket URL.
func LaunchChromium(ctx context.Context, opts LaunchOptions) (*LaunchedBrowser, error) {
	return launchChromium(ctx, opts)
}
