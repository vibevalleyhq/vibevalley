package island

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/internal/env"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

// IslandMode selects the Dynamic Island flyout presentation state.
type IslandMode uint8

const (
	IslandHidden IslandMode = iota
	IslandCompact
	IslandExpanded
)

// IslandBackendKind reports whether the Dynamic Island is driven by the native macOS
// apps/island Swift companion binary or the cross-platform pure-Go MyGo flyout.
type IslandBackendKind string

const (
	IslandBackendNativeMacHelper IslandBackendKind = "macos-swift-helper"
	IslandBackendMyGoFlyout      IslandBackendKind = "mygo-flyout"
)

// IslandSnapshot captures lightweight glance data displayed by RenderIslandView.
type IslandSnapshot struct {
	Mode          IslandMode
	ActiveAgents  int
	RunningTitle  string
	StatusSummary string
	VoiceActive   bool
	VoiceMuted    bool
	UnreadCount   int
	Dark          bool
}

// IslandActions handles user interactions on the lightweight RenderIslandView flyout.
type IslandActions struct {
	OnToggleExpand func()
	OnOpenMain     func()
	OnToggleMute   func()
	OnEndVoice     func()
}

// DefaultIslandSettings returns VibeValley's canonical HostIslandSettings defaults.
func DefaultIslandSettings() hostproto.HostIslandSettings {
	return hostproto.HostIslandSettings{
		IslandEnabled:       true,
		IslandTriggerMode:   hostproto.HostIslandTriggerModeActiveOrWaiting,
		IslandCompactStyle:  hostproto.HostIslandCompactStyleAvatarsAndAction,
		IslandRedactDetails: false,
		IslandAgentPolicies: map[string]hostproto.HostIslandAgentPolicy{},
	}
}

const maxCachedIslandTargets = 512

// IslandController unifies the macOS native apps/island Swift companion process and the
// full-parity cross-platform pure-Go mygo/ui + mygo/ui/shader Dynamic Island flyout.
type IslandController struct {
	mu          sync.RWMutex
	host        *platform.Host
	helper      *IslandHelperProcess
	helperBin   string
	backend     IslandBackendKind
	settings    hostproto.HostIslandSettings
	glance      hostproto.HostIslandGlance
	hasGlance   bool
	targets     map[string]IslandClickTarget
	targetOrder []string
	hover       HoverIntentState
	lastPulse   GlancePulse
	onOpenIssue func(issueID string)
	onChange    func()

	tasks               *kitcore.TaskGroup
	closed              bool
	consecutiveFailures int
	maxRestarts         int
	baseBackoff         time.Duration
	lastStartAt         time.Time
}

// NewIslandController constructs a Dynamic Island controller bound to host.
func NewIslandController(host *platform.Host, onOpenIssue func(issueID string), onChange func()) *IslandController {
	return &IslandController{
		host:        host,
		backend:     IslandBackendMyGoFlyout,
		settings:    DefaultIslandSettings(),
		targets:     make(map[string]IslandClickTarget),
		onOpenIssue: onOpenIssue,
		onChange:    onChange,
		maxRestarts: 3,
		baseBackoff: 200 * time.Millisecond,
	}
}

// RecordTargets merges newly projected row targets into the controller's bounded click-target cache
// so clicks on rows whose sessions complete right before mouse-up still route accurately.
func (c *IslandController) RecordTargets(next map[string]IslandClickTarget) {
	if c == nil || len(next) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.targets == nil {
		c.targets = make(map[string]IslandClickTarget, len(next))
	}
	for k, v := range next {
		if k == "" {
			continue
		}
		if _, exists := c.targets[k]; !exists {
			c.targetOrder = append(c.targetOrder, k)
		}
		c.targets[k] = v
	}
	if overflow := len(c.targetOrder) - maxCachedIslandTargets; overflow > 0 {
		for _, old := range c.targetOrder[:overflow] {
			delete(c.targets, old)
		}
		c.targetOrder = append([]string(nil), c.targetOrder[overflow:]...)
	}
}

// ResolveTarget looks up the cached IslandClickTarget for id.
func (c *IslandController) ResolveTarget(id string) (IslandClickTarget, bool) {
	if c == nil || id == "" {
		return IslandClickTarget{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	t, ok := c.targets[id]
	return t, ok
}

// SetRestartPolicy configures the crash-respawn retry limit and initial exponential backoff.
func (c *IslandController) SetRestartPolicy(maxRestarts int, baseBackoff time.Duration) {
	c.mu.Lock()
	if maxRestarts > 0 {
		c.maxRestarts = maxRestarts
	}
	if baseBackoff > 0 {
		c.baseBackoff = baseBackoff
	}
	c.mu.Unlock()
}

// Start attempts to spawn the native macOS apps/island helper when available on darwin;
// otherwise activates the full-parity pure-Go MyGo flyout backend (always used on Windows & Linux).
func (c *IslandController) Start(ctx context.Context) IslandBackendKind {
	return c.StartWithBinary(ctx, DiscoverIslandHelperBinary())
}

// StartWithBinary spawns a specific island helper binary with crash-respawn supervision and
// automatic fallback to IslandBackendMyGoFlyout after repeated consecutive failures.
func (c *IslandController) StartWithBinary(ctx context.Context, bin string) IslandBackendKind {
	if ctx == nil {
		ctx = context.Background()
	}
	c.mu.Lock()
	if c.helper != nil {
		b := c.backend
		c.mu.Unlock()
		return b
	}
	c.closed = false
	c.helperBin = bin
	if c.tasks == nil {
		c.tasks = kitcore.NewTaskGroup(ctx)
	}
	c.mu.Unlock()

	if strings.TrimSpace(bin) != "" {
		if c.spawnHelper(ctx, bin) {
			c.syncHostFlyout()
			return IslandBackendNativeMacHelper
		}
	}

	c.mu.Lock()
	c.backend = IslandBackendMyGoFlyout
	c.mu.Unlock()
	c.syncHostFlyout()
	return IslandBackendMyGoFlyout
}

func (c *IslandController) spawnHelper(ctx context.Context, bin string) bool {
	c.mu.RLock()
	onOpen := c.handleOpenIssue
	c.mu.RUnlock()

	proc, err := StartIslandHelperProcessWithExit(ctx, bin, onOpen, func(exitErr error) {
		c.handleHelperExit(exitErr)
	})
	if err != nil {
		slog.Warn("island.helper.spawn_failed", "bin", bin, "err", err)
		return false
	}

	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		proc.Close()
		return false
	}
	c.helper = proc
	c.backend = IslandBackendNativeMacHelper
	c.lastStartAt = time.Now()
	g := c.glance
	enabled := c.settings.IslandEnabled
	c.mu.Unlock()

	if enabled {
		proc.Show(g)
	}
	return true
}

func (c *IslandController) handleHelperExit(_ error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.helper = nil
	if !c.lastStartAt.IsZero() && time.Since(c.lastStartAt) > 10*time.Second {
		c.consecutiveFailures = 0
	}
	c.consecutiveFailures++
	failures := c.consecutiveFailures
	maxRestarts := c.maxRestarts
	backoff := c.baseBackoff
	bin := c.helperBin
	tg := c.tasks
	if failures > maxRestarts || tg == nil || strings.TrimSpace(bin) == "" {
		c.backend = IslandBackendMyGoFlyout
		c.mu.Unlock()
		slog.Warn("island.helper.fallback_flyout", "consecutive_failures", failures)
		c.syncHostFlyout()
		c.notifyChange()
		return
	}
	delay := min(backoff<<(failures-1), 2*time.Second)
	c.mu.Unlock()

	tg.Go("island-helper-respawn", func(runCtx context.Context) {
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-runCtx.Done():
			return
		case <-timer.C:
		}
		if !c.spawnHelper(runCtx, bin) {
			c.handleHelperExit(nil)
		}
	})
}

// HelperPID returns the OS PID of the currently running native helper, or 0 if inactive.
func (c *IslandController) HelperPID() int {
	c.mu.RLock()
	h := c.helper
	c.mu.RUnlock()
	if h == nil {
		return 0
	}
	return h.PID()
}

// Backend returns which Dynamic Island runtime backend is currently active.
func (c *IslandController) Backend() IslandBackendKind {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.backend
}

// Settings returns the current HostIslandSettings snapshot.
func (c *IslandController) Settings() hostproto.HostIslandSettings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cp := c.settings
	if len(c.settings.IslandAgentPolicies) > 0 {
		cp.IslandAgentPolicies = make(map[string]hostproto.HostIslandAgentPolicy, len(c.settings.IslandAgentPolicies))
		maps.Copy(cp.IslandAgentPolicies, c.settings.IslandAgentPolicies)
	}
	return cp
}

// UpdateSettings applies a partial HostIslandPayload patch and returns the new HostIslandSettings.
func (c *IslandController) UpdateSettings(patch *hostproto.HostIslandPayload) hostproto.HostIslandSettings {
	c.mu.Lock()
	if patch != nil {
		if patch.Enabled != nil {
			c.settings.IslandEnabled = *patch.Enabled
		}
		if patch.TriggerMode != nil {
			c.settings.IslandTriggerMode = *patch.TriggerMode
		}
		if patch.CompactStyle != nil {
			c.settings.IslandCompactStyle = *patch.CompactStyle
		}
		if patch.RedactDetails != nil {
			c.settings.IslandRedactDetails = *patch.RedactDetails
		}
		if patch.AgentPolicies != nil {
			next := make(map[string]hostproto.HostIslandAgentPolicy, len(*patch.AgentPolicies))
			maps.Copy(next, *patch.AgentPolicies)
			c.settings.IslandAgentPolicies = next
		}
	}
	c.glance.CompactStyle = c.settings.IslandCompactStyle
	c.glance.TriggerMode = c.settings.IslandTriggerMode
	helper := c.helper
	enabled := c.settings.IslandEnabled
	g := c.glance
	c.mu.Unlock()

	if helper != nil {
		if !enabled {
			helper.Show(hostproto.HostIslandGlance{
				CompactStyle: g.CompactStyle,
				TriggerMode:  hostproto.HostIslandTriggerModeAlertsOnly,
				Rows:         []hostproto.HostIslandGlanceRow{},
			})
		} else {
			helper.Show(g)
		}
	}
	c.syncHostFlyout()
	c.notifyChange()
	return c.Settings()
}

func glancesEqual(a, b hostproto.HostIslandGlance) bool {
	if a.Working != b.Working || a.Waiting != b.Waiting ||
		a.Strip != b.Strip ||
		a.CompactStyle != b.CompactStyle || a.TriggerMode != b.TriggerMode ||
		len(a.Rows) != len(b.Rows) {
		return false
	}
	for i := range a.Rows {
		if a.Rows[i] != b.Rows[i] {
			return false
		}
	}
	return true
}

// ApplyGlance pushes a new HostIslandGlance, computes its GlancePulse diff, and forwards it to
// the active native macOS helper or MyGo flyout only when the glance actually changed.
func (c *IslandController) ApplyGlance(next hostproto.HostIslandGlance) GlancePulse {
	c.mu.Lock()
	if next.CompactStyle == "" {
		next.CompactStyle = c.settings.IslandCompactStyle
	}
	if next.TriggerMode == "" {
		next.TriggerMode = c.settings.IslandTriggerMode
	}
	if next.Rows == nil {
		next.Rows = []hostproto.HostIslandGlanceRow{}
	}
	pulse := DiffGlance(c.glance, next)
	if c.hasGlance && pulse.Kind == PulseNone && glancesEqual(c.glance, next) {
		c.lastPulse = pulse
		c.mu.Unlock()
		return pulse
	}
	c.glance = next
	c.hasGlance = true
	c.lastPulse = pulse
	helper := c.helper
	enabled := c.settings.IslandEnabled
	c.mu.Unlock()

	if helper != nil {
		if !enabled {
			helper.Show(hostproto.HostIslandGlance{
				CompactStyle: next.CompactStyle,
				TriggerMode:  hostproto.HostIslandTriggerModeAlertsOnly,
				Rows:         []hostproto.HostIslandGlanceRow{},
			})
		} else {
			helper.Show(next)
		}
	}
	c.syncHostFlyout()
	return pulse
}

// Glance returns the latest HostIslandGlance and last transition pulse.
func (c *IslandController) Glance() (hostproto.HostIslandGlance, GlancePulse) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.glance, c.lastPulse
}

// UpdatePointer drives the hover-intent dwell & drag-guard state machine for the MyGo flyout.
func (c *IslandController) UpdatePointer(inside, dragging bool, now time.Time) bool {
	c.mu.Lock()
	canOpen := IslandOpenLines(c.glance) > 0
	changed := c.hover.UpdatePointer(inside, dragging, canOpen, now)
	c.mu.Unlock()
	if changed {
		c.syncHostFlyout()
		c.notifyChange()
	}
	return changed
}

// ToggleOpen toggles the expanded state of the MyGo flyout from a strip tap.
func (c *IslandController) ToggleOpen() {
	c.mu.Lock()
	canOpen := IslandOpenLines(c.glance) > 0
	c.hover.ToggleFromStripTap(canOpen)
	c.mu.Unlock()
	c.syncHostFlyout()
	c.notifyChange()
}

// ShouldShowMyGoFlyout reports whether the pure-Go fallback flyout window should currently be visible.
func (c *IslandController) ShouldShowMyGoFlyout() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.closed || c.backend != IslandBackendMyGoFlyout || !c.settings.IslandEnabled {
		return false
	}
	return len(c.glance.Rows) > 0 || c.glance.TriggerMode == hostproto.HostIslandTriggerModeAlways
}

func (c *IslandController) syncHostFlyout() {
	if c == nil || c.host == nil {
		return
	}
	c.host.SyncIslandFlyout(c.ShouldShowMyGoFlyout())
}

// IsOpen reports whether the pure-Go Dynamic Island flyout is currently expanded.
func (c *IslandController) IsOpen() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.hover.Open
}

// RenderMyGoFlyout builds the reactive pure-Go Dynamic Island view for the MyGo flyout window.
func (c *IslandController) RenderMyGoFlyout(nowMs int64, animTimeSec float64) myui.Element {
	c.mu.RLock()
	enabled := c.settings.IslandEnabled
	g := c.glance
	open := c.hover.Open
	pulse := c.lastPulse
	c.mu.RUnlock()

	if !enabled || (len(g.Rows) == 0 && g.TriggerMode != hostproto.HostIslandTriggerModeAlways) {
		return myui.Element{}
	}
	return RenderIslandGlanceView(IslandViewModel{
		Glance:       g,
		Open:         open,
		StripHeight:  28,
		NowMs:        nowMs,
		AnimTimeSec:  animTimeSec,
		ReduceMotion: design.MotionDisabled(),
		Pulse:        pulse,
	}, IslandGlanceActions{
		OnStripTap:  c.ToggleOpen,
		OnOpenIssue: c.handleOpenIssue,
	})
}

func (c *IslandController) handleOpenIssue(issueID string) {
	c.mu.Lock()
	c.hover.DismissFromAction()
	cb := c.onOpenIssue
	c.mu.Unlock()
	c.syncHostFlyout()
	c.notifyChange()
	if cb != nil {
		cb(issueID)
	}
}

func (c *IslandController) notifyChange() {
	c.mu.RLock()
	fn := c.onChange
	c.mu.RUnlock()
	if fn != nil {
		fn()
	}
}

// Close shuts down any native apps/island helper process cleanly via EOF.
func (c *IslandController) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.closed = true
	helper := c.helper
	c.helper = nil
	tg := c.tasks
	c.tasks = nil
	c.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(2 * time.Second)
	}
	if helper != nil {
		helper.Close()
	}
	c.syncHostFlyout()
}

// RenderIslandView renders the compact/expanded Dynamic Island flyout card natively via mygo/ui.
func RenderIslandView(snap IslandSnapshot, actions IslandActions) myui.Element {
	p := design.PaletteForMode(snap.Dark)
	if snap.Mode == IslandHidden {
		return myui.Element{}
	}

	pillBg := style.RGB(18, 17, 15)
	pillInk := IslandCream
	pillMuted := IslandDim

	if snap.Mode == IslandCompact {
		return myui.Row().
			Label("dynamic-island-compact").
			Style(
				style.Height(40),
				style.PaddingX(14),
				style.Gap(10),
				style.Align(style.Center),
				style.Radius(20),
				style.Background(pillBg),
				style.BorderWidth(1),
				style.BorderColor(style.RGBA(255, 255, 255, 0.14)),
				style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: style.RGBA(0, 0, 0, 0.45)}),
			).
			Children(func() {
				dotColor := IslandLeaf
				if snap.VoiceActive {
					dotColor = IslandWater
				} else if snap.ActiveAgents == 0 {
					dotColor = p.Idle
				}
				design.StatusDot(8, dotColor)
				title := snap.RunningTitle
				if title == "" {
					title = "VibeValley"
				}
				myui.Text(title).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(pillInk),
					style.NoWrap(true),
				)
				if snap.UnreadCount > 0 {
					design.Tag(intStr(snap.UnreadCount), design.TagToneInfo, p)
				}
				design.IconButton("expand", "Expand island", false, p).OnClick(func() {
					if actions.OnToggleExpand != nil {
						actions.OnToggleExpand()
					}
				})
			})
	}

	return myui.Column().
		Label("dynamic-island-expanded").
		Style(
			style.Width(320),
			style.Padding(14),
			style.Gap(10),
			style.Radius(18),
			style.Background(pillBg),
			style.BorderWidth(1),
			style.BorderColor(style.RGBA(255, 255, 255, 0.16)),
			style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Color: style.RGBA(0, 0, 0, 0.55)}),
		).
		Children(func() {
			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.StatusDot(8, IslandLeaf)
					myui.Text(snap.RunningTitle).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(pillInk),
					)
				})
				myui.Row().Style(style.Gap(4)).Children(func() {
					design.IconButton("open", "Open workbench", false, p).OnClick(func() {
						if actions.OnOpenMain != nil {
							actions.OnOpenMain()
						}
					})
					design.IconButton("collapse", "Collapse island", false, p).OnClick(func() {
						if actions.OnToggleExpand != nil {
							actions.OnToggleExpand()
						}
					})
				})
			})
			if snap.StatusSummary != "" {
				myui.Text(snap.StatusSummary).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(pillMuted),
				)
			}
			if snap.VoiceActive {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					design.Tag("Live Voice", design.TagToneInfo, p)
					muteLabel := "Mute"
					if snap.VoiceMuted {
						muteLabel = "Unmute"
					}
					design.ActionButton(muteLabel, design.ButtonSecondary, p).OnClick(func() {
						if actions.OnToggleMute != nil {
							actions.OnToggleMute()
						}
					})
					design.ActionButton("End", design.ButtonDanger, p).OnClick(func() {
						if actions.OnEndVoice != nil {
							actions.OnEndVoice()
						}
					})
				})
			}
		})
}

func intStr(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// IslandHelperBinaryName is the native macOS Swift Dynamic Island companion binary name.
const IslandHelperBinaryName = "VibeValleyIsland"

// DiscoverIslandHelperBinary resolves the native macOS apps/island binary matching
// apps/mac/src/platform/island.rs 1:1 (respecting VIBEVALLEY_NO_ISLAND and VIBEVALLEY_ISLAND).
// Returns "" on non-darwin platforms or when the companion binary is not present.
func DiscoverIslandHelperBinary() string {
	if env.VarFlag("VIBEVALLEY_NO_ISLAND") {
		return ""
	}
	if runtime.GOOS != "darwin" {
		return ""
	}
	var candidates []string
	if envBin, ok := env.VarTrimmed("VIBEVALLEY_ISLAND"); ok {
		candidates = append(candidates, envBin)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), IslandHelperBinaryName))
	}
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "apps", "island", ".build", "release", IslandHelperBinaryName),
			filepath.Join(wd, "apps", "island", ".build", "debug", IslandHelperBinaryName),
		)
	}
	for _, p := range candidates {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

type islandGlanceEnvelope struct {
	Glance hostproto.HostIslandGlance `json:"glance"`
}

type islandOpenEnvelope struct {
	Open string `json:"open"`
}

// EncodeIslandGlanceLine encodes a single JSON-line payload {"glance": ...} for apps/island stdin.
func EncodeIslandGlanceLine(g hostproto.HostIslandGlance) ([]byte, error) {
	return json.Marshal(islandGlanceEnvelope{Glance: g})
}

// ParseIslandOpenLine decodes and validates one {"open": "<issue>"} line from apps/island stdout,
// matching apps/mac/src/platform/island.rs opened_issue() character-for-character.
func ParseIslandOpenLine(line string) (string, bool) {
	var env islandOpenEnvelope
	if err := json.Unmarshal([]byte(strings.TrimSpace(line)), &env); err != nil {
		return "", false
	}
	open := env.Open
	if len(open) == 0 || len(open) > 256 || strings.Contains(open, "..") {
		return "", false
	}
	for i := 0; i < len(open); i++ {
		c := open[i]
		ok := (c >= 'a' && c <= 'z') ||
			(c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == ':' || c == '.'
		if !ok {
			return "", false
		}
	}
	return open, true
}

const islandHelperCloseGrace = 300 * time.Millisecond

// IslandHelperProcess drives a native macOS VibeValleyIsland helper process (or injected test pipes)
// over its JSON-lines stdin/stdout protocol using coalesced latest-frame delivery, stderr logging,
// cmd.Wait() reaping, and a 300ms clean-EOF teardown grace window before SIGKILL.
type IslandHelperProcess struct {
	mu         sync.Mutex
	cmd        *exec.Cmd
	stdin      io.WriteCloser
	latest     string
	lastSent   string
	lastGlance hostproto.HostIslandGlance
	hasFrame   bool
	notify     chan struct{}
	exited     chan struct{}
	onExit     func(error)
	tasks      *kitcore.TaskGroup
	cancel     context.CancelFunc
	closed     bool
	closeOnce  sync.Once
}

// StartIslandHelperProcess spawns the companion binary at binaryPath and wires stdout clicks to onOpen.
func StartIslandHelperProcess(ctx context.Context, binaryPath string, onOpen func(issueID string)) (*IslandHelperProcess, error) {
	return StartIslandHelperProcessWithExit(ctx, binaryPath, onOpen, nil)
}

// StartIslandHelperProcessWithExit spawns the companion binary at binaryPath, captures stderr,
// reaps the child via cmd.Wait(), and invokes onExit if the child exits unexpectedly.
func StartIslandHelperProcessWithExit(ctx context.Context, binaryPath string, onOpen func(issueID string), onExit func(error)) (*IslandHelperProcess, error) {
	if strings.TrimSpace(binaryPath) == "" {
		return nil, errors.New("island helper: empty binary path")
	}
	cmd := exec.Command(binaryPath)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		_ = stderr.Close()
		return nil, err
	}
	proc := NewIslandHelperFromPipes(ctx, stdin, stdout, onOpen)
	proc.mu.Lock()
	proc.cmd = cmd
	proc.onExit = onExit
	proc.mu.Unlock()

	proc.tasks.Go("island-stderr-reader", func(c context.Context) {
		proc.readStderrLoop(c, stderr)
	})
	proc.tasks.Go("island-process-wait", func(_ context.Context) {
		waitErr := cmd.Wait()
		close(proc.exited)
		proc.mu.Lock()
		wasClosed := proc.closed
		exitCb := proc.onExit
		proc.mu.Unlock()
		if !wasClosed {
			slog.Warn("island.helper.exited", "pid", cmd.Process.Pid, "err", waitErr)
			if exitCb != nil {
				exitCb(waitErr)
			}
		}
	})
	return proc, nil
}

// NewIslandHelperFromPipes constructs an IslandHelperProcess over arbitrary stdin/stdout pipes
// (used both by StartIslandHelperProcess and deterministic unit tests).
func NewIslandHelperFromPipes(ctx context.Context, stdin io.WriteCloser, stdout io.ReadCloser, onOpen func(issueID string)) *IslandHelperProcess {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	tg := kitcore.NewTaskGroup(runCtx)

	p := &IslandHelperProcess{
		stdin:  stdin,
		notify: make(chan struct{}, 1),
		exited: make(chan struct{}),
		tasks:  tg,
		cancel: cancel,
	}

	tg.Go("island-stdin-writer", func(c context.Context) {
		p.writeLoop(c)
	})
	tg.Go("island-stdout-reader", func(c context.Context) {
		p.readLoop(c, stdout, onOpen)
	})
	return p
}

// PID returns the OS process ID of the spawned helper, or 0 for pipe-only test helpers.
func (p *IslandHelperProcess) PID() int {
	if p == nil {
		return 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Exited returns a channel closed once cmd.Wait() has reaped the spawned child process.
func (p *IslandHelperProcess) Exited() <-chan struct{} {
	if p == nil {
		ch := make(chan struct{})
		close(ch)
		return ch
	}
	return p.exited
}

func (p *IslandHelperProcess) readStderrLoop(ctx context.Context, stderr io.ReadCloser) {
	if stderr == nil {
		return
	}
	defer func() { _ = stderr.Close() }()
	scanner := bufio.NewScanner(stderr)
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			slog.Warn("island.helper.stderr", "line", line)
		}
	}
}

// Show encodes glance and queues it for coalesced delivery (skipping identical frames before json.Marshal).
func (p *IslandHelperProcess) Show(g hostproto.HostIslandGlance) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.closed || (p.hasFrame && glancesEqual(p.lastGlance, g)) {
		p.mu.Unlock()
		return
	}
	p.mu.Unlock()

	raw, err := EncodeIslandGlanceLine(g)
	if err != nil {
		return
	}
	frame := string(raw)

	p.mu.Lock()
	if p.closed || (p.hasFrame && p.latest == frame) {
		p.mu.Unlock()
		return
	}
	p.latest = frame
	p.lastGlance = g
	if len(g.Rows) > 0 {
		rows := make([]hostproto.HostIslandGlanceRow, len(g.Rows))
		copy(rows, g.Rows)
		p.lastGlance.Rows = rows
	}
	p.hasFrame = true
	p.mu.Unlock()

	select {
	case p.notify <- struct{}{}:
	default:
	}
}

func (p *IslandHelperProcess) writeLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.notify:
			for {
				p.mu.Lock()
				if p.closed || !p.hasFrame || p.latest == p.lastSent {
					p.mu.Unlock()
					break
				}
				frame := p.latest
				p.lastSent = frame
				stdin := p.stdin
				p.mu.Unlock()

				if stdin == nil {
					return
				}
				if _, err := io.WriteString(stdin, frame+"\n"); err != nil {
					return
				}
			}
		}
	}
}

func (p *IslandHelperProcess) readLoop(ctx context.Context, stdout io.ReadCloser, onOpen func(issueID string)) {
	if stdout == nil {
		return
	}
	defer func() { _ = stdout.Close() }()
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 0, 4096), 64*1024)
	for scanner.Scan() {
		if ctx.Err() != nil {
			return
		}
		if issueID, ok := ParseIslandOpenLine(scanner.Text()); ok && onOpen != nil {
			onOpen(issueID)
		}
	}
}

// Close closes stdin (giving apps/island a 300ms EOF grace window before SIGKILL),
// waits for cmd.Wait() reaping, and drains background reader/writer tasks.
func (p *IslandHelperProcess) Close() {
	if p == nil {
		return
	}
	p.closeOnce.Do(func() {
		p.mu.Lock()
		p.closed = true
		stdin := p.stdin
		p.stdin = nil
		cmd := p.cmd
		p.mu.Unlock()

		if stdin != nil {
			_ = stdin.Close()
		}
		if cmd != nil && cmd.Process != nil {
			timer := time.NewTimer(islandHelperCloseGrace)
			select {
			case <-p.exited:
				timer.Stop()
			case <-timer.C:
				_ = cmd.Process.Kill()
				<-p.exited
			}
		}
		p.cancel()
		_ = p.tasks.Shutdown(2 * time.Second)
	})
}
