package platform

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
func DefaultIslandSettings() protocol.HostIslandSettings {
	return protocol.HostIslandSettings{
		IslandEnabled:       true,
		IslandTriggerMode:   protocol.HostIslandTriggerModeActiveOrWaiting,
		IslandCompactStyle:  protocol.HostIslandCompactStyleAvatarsAndAction,
		IslandRedactDetails: false,
		IslandAgentPolicies: map[string]protocol.HostIslandAgentPolicy{},
	}
}

// IslandController unifies the macOS native apps/island Swift companion process and the
// full-parity cross-platform pure-Go mygo/ui + mygo/ui/shader Dynamic Island flyout.
type IslandController struct {
	mu          sync.RWMutex
	host        *Host
	helper      *IslandHelperProcess
	helperBin   string
	backend     IslandBackendKind
	settings    protocol.HostIslandSettings
	glance      protocol.HostIslandGlance
	hasGlance   bool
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
func NewIslandController(host *Host, onOpenIssue func(issueID string), onChange func()) *IslandController {
	return &IslandController{
		host:        host,
		backend:     IslandBackendMyGoFlyout,
		settings:    DefaultIslandSettings(),
		onOpenIssue: onOpenIssue,
		onChange:    onChange,
		maxRestarts: 3,
		baseBackoff: 200 * time.Millisecond,
	}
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
			return IslandBackendNativeMacHelper
		}
	}

	c.mu.Lock()
	c.backend = IslandBackendMyGoFlyout
	c.mu.Unlock()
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
func (c *IslandController) Settings() protocol.HostIslandSettings {
	c.mu.RLock()
	defer c.mu.RUnlock()
	cp := c.settings
	if len(c.settings.IslandAgentPolicies) > 0 {
		cp.IslandAgentPolicies = make(map[string]protocol.HostIslandAgentPolicy, len(c.settings.IslandAgentPolicies))
		maps.Copy(cp.IslandAgentPolicies, c.settings.IslandAgentPolicies)
	}
	return cp
}

// UpdateSettings applies a partial HostIslandPayload patch and returns the new HostIslandSettings.
func (c *IslandController) UpdateSettings(patch *protocol.HostIslandPayload) protocol.HostIslandSettings {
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
			next := make(map[string]protocol.HostIslandAgentPolicy, len(*patch.AgentPolicies))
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
			helper.Show(protocol.HostIslandGlance{
				CompactStyle: g.CompactStyle,
				TriggerMode:  protocol.HostIslandTriggerModeAlertsOnly,
				Rows:         []protocol.HostIslandGlanceRow{},
			})
		} else {
			helper.Show(g)
		}
	}
	c.notifyChange()
	return c.Settings()
}

func glancesEqual(a, b protocol.HostIslandGlance) bool {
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
func (c *IslandController) ApplyGlance(next protocol.HostIslandGlance) GlancePulse {
	c.mu.Lock()
	if next.CompactStyle == "" {
		next.CompactStyle = c.settings.IslandCompactStyle
	}
	if next.TriggerMode == "" {
		next.TriggerMode = c.settings.IslandTriggerMode
	}
	if next.Rows == nil {
		next.Rows = []protocol.HostIslandGlanceRow{}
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
			helper.Show(protocol.HostIslandGlance{
				CompactStyle: next.CompactStyle,
				TriggerMode:  protocol.HostIslandTriggerModeAlertsOnly,
				Rows:         []protocol.HostIslandGlanceRow{},
			})
		} else {
			helper.Show(next)
		}
	}
	return pulse
}

// Glance returns the latest HostIslandGlance and last transition pulse.
func (c *IslandController) Glance() (protocol.HostIslandGlance, GlancePulse) {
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
	c.notifyChange()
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

	if !enabled || (len(g.Rows) == 0 && g.TriggerMode != protocol.HostIslandTriggerModeAlways) {
		return myui.Element{}
	}
	return RenderIslandGlanceView(IslandViewModel{
		Glance:       g,
		Open:         open,
		StripHeight:  28,
		NowMs:        nowMs,
		AnimTimeSec:  animTimeSec,
		ReduceMotion: components.MotionDisabled(),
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
}

// BuildGlanceFromSlices projects live BoardSlice, SessionsSlice, InboxSlice, and voice state
// into a protocol.HostIslandGlance matching apps/mac/src/platform/island_glance.rs (sorting
// waiting/stuck rows before working rows and enforcing TriggerMode, RedactDetails, and AgentPolicies).
func BuildGlanceFromSlices(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings protocol.HostIslandSettings,
	isEnglish bool,
) protocol.HostIslandGlance {
	type entry struct {
		pinned bool
		row    protocol.HostIslandGlanceRow
	}
	var entries []entry
	seenIssues := make(map[string]bool)

	if board != nil {
		for _, iss := range board.Issues {
			tone, kind, needsHuman, ok := classifyIssueStage(iss.Stage.State)
			if !ok {
				continue
			}
			title := iss.Title
			doing := defaultDoingForKind(kind, isEnglish)
			if settings.IslandRedactDetails {
				title = fmt.Sprintf("Issue #%d", iss.Number)
			}
			var agentID, agentName *string
			if iss.AssignedAgent != nil && strings.TrimSpace(*iss.AssignedAgent) != "" {
				v := strings.TrimSpace(*iss.AssignedAgent)
				agentID = &v
				agentName = &v
			}
			row := protocol.HostIslandGlanceRow{
				Issue:            string(iss.Id),
				Number:           iss.Number,
				Title:            title,
				Doing:            doing,
				Tone:             tone,
				AgentId:          agentID,
				AgentName:        agentName,
				ActivityKind:     kind,
				ActivityDetail:   doing,
				SinceMs:          iss.Stage.Since,
				NeedsHuman:       needsHuman,
				ShowRuntimeBadge: true,
			}
			if keep, pinned := keepIslandRow(row, settings); keep {
				entries = append(entries, entry{pinned: pinned, row: row})
				seenIssues[string(iss.Id)] = true
			}
		}
	}

	if sessions != nil {
		for _, sess := range sessions.Sessions {
			if sess.Issue != nil && seenIssues[string(*sess.Issue)] {
				continue
			}
			tone, kind, needsHuman, ok := classifySessionPhase(sess.Phase.Tag)
			if !ok {
				continue
			}
			title := sess.Name
			if title == "" {
				title = string(sess.Id)
			}
			doing := sess.PhaseText
			if doing == "" {
				doing = defaultDoingForKind(kind, isEnglish)
			}
			if settings.IslandRedactDetails {
				title = "Active Session"
				doing = defaultDoingForKind(kind, isEnglish)
			}
			targetID := string(sess.Id)
			if sess.Issue != nil && *sess.Issue != "" {
				targetID = string(*sess.Issue)
			}
			name := sess.Name
			var agentID, agentName *string
			if sess.Profile != nil && *sess.Profile != "" {
				v := *sess.Profile
				agentID = &v
			}
			if name != "" {
				agentName = &name
			}
			row := protocol.HostIslandGlanceRow{
				Issue:            targetID,
				Title:            title,
				Doing:            doing,
				Tone:             tone,
				AgentId:          agentID,
				AgentName:        agentName,
				ActivityKind:     kind,
				ActivityDetail:   doing,
				NeedsHuman:       needsHuman,
				ShowRuntimeBadge: true,
			}
			if keep, pinned := keepIslandRow(row, settings); keep {
				entries = append(entries, entry{pinned: pinned, row: row})
			}
		}
	}

	if voiceActive || (inbox != nil && inbox.Call != "" && inbox.Call != protocol.CallStateIdle) {
		ring := "water"
		label := "Live Voice Call"
		if !isEnglish {
			label = "语音通话中"
		}
		row := protocol.HostIslandGlanceRow{
			Issue:            "voice:active",
			Title:            label,
			Doing:            label,
			Tone:             "waiting",
			ActivityKind:     protocol.HostIslandActivityKindAsking,
			ActivityDetail:   label,
			NeedsHuman:       true,
			RingTone:         &ring,
			ShowRuntimeBadge: false,
		}
		entries = append(entries, entry{pinned: true, row: row})
	}

	tonePriority := func(t string) int {
		switch t {
		case "waiting":
			return 0
		case "stuck":
			return 1
		default:
			return 2
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].pinned != entries[j].pinned {
			return entries[i].pinned
		}
		return tonePriority(entries[i].row.Tone) < tonePriority(entries[j].row.Tone)
	})

	rows := make([]protocol.HostIslandGlanceRow, 0, len(entries))
	working, waiting := 0, 0
	for _, e := range entries {
		rows = append(rows, e.row)
		if e.row.Tone == "working" {
			working++
		} else {
			waiting++
		}
	}

	strip := protocol.HostIslandGlanceStrip{
		Working: fmt.Sprintf("%d working", working),
		Waiting: fmt.Sprintf("%d waiting", waiting),
		Idle:    "Quiet courtyard",
	}
	if !isEnglish {
		strip = protocol.HostIslandGlanceStrip{
			Working: fmt.Sprintf("%d 在忙", working),
			Waiting: fmt.Sprintf("%d 待定", waiting),
			Idle:    "小院静悄悄",
		}
	}
	if working == 0 {
		strip.Working = ""
	}
	if waiting == 0 {
		strip.Waiting = ""
	}

	return protocol.HostIslandGlance{
		Working:      working,
		Waiting:      waiting,
		Strip:        strip,
		Rows:         rows,
		CompactStyle: settings.IslandCompactStyle,
		TriggerMode:  settings.IslandTriggerMode,
	}
}

func classifyIssueStage(stage protocol.IssueStageKind) (tone string, kind protocol.HostIslandActivityKind, needsHuman bool, include bool) {
	switch stage {
	case protocol.IssueStageKindWorking:
		return "working", protocol.HostIslandActivityKindWorking, false, true
	case protocol.IssueStageKindAsking:
		return "waiting", protocol.HostIslandActivityKindAsking, true, true
	case protocol.IssueStageKindStuck:
		return "stuck", protocol.HostIslandActivityKindError, true, true
	default:
		return "", "", false, false
	}
}

func classifySessionPhase(phase protocol.PhaseKind) (tone string, kind protocol.HostIslandActivityKind, needsHuman bool, include bool) {
	switch phase {
	case protocol.PhaseKindWorking:
		return "working", protocol.HostIslandActivityKindWorking, false, true
	case protocol.PhaseKindFailed:
		return "stuck", protocol.HostIslandActivityKindError, true, true
	default:
		return "", "", false, false
	}
}

func keepIslandRow(row protocol.HostIslandGlanceRow, settings protocol.HostIslandSettings) (keep bool, pinned bool) {
	if row.AgentId != nil && settings.IslandAgentPolicies != nil {
		if pol, ok := settings.IslandAgentPolicies[*row.AgentId]; ok {
			if pol.Visibility != nil {
				switch *pol.Visibility {
				case protocol.HostIslandAgentVisibilityMuted:
					return false, false
				case protocol.HostIslandAgentVisibilityAlertsOnly:
					if !row.NeedsHuman && row.Tone == "working" {
						return false, false
					}
				case protocol.HostIslandAgentVisibilityPinned:
					pinned = true
				}
			}
		}
	}
	if settings.IslandTriggerMode == protocol.HostIslandTriggerModeAlertsOnly && !pinned {
		if !row.NeedsHuman && row.Tone == "working" {
			return false, false
		}
	}
	return true, pinned
}

func defaultDoingForKind(kind protocol.HostIslandActivityKind, isEnglish bool) string {
	if isEnglish {
		switch kind {
		case protocol.HostIslandActivityKindEditing:
			return "Editing"
		case protocol.HostIslandActivityKindRunningCmd:
			return "Running command"
		case protocol.HostIslandActivityKindThinking:
			return "Thinking"
		case protocol.HostIslandActivityKindSearching:
			return "Searching"
		case protocol.HostIslandActivityKindAsking:
			return "Waiting on you"
		case protocol.HostIslandActivityKindError:
			return "Needs attention"
		default:
			return "Working"
		}
	}
	switch kind {
	case protocol.HostIslandActivityKindEditing:
		return "编辑中"
	case protocol.HostIslandActivityKindRunningCmd:
		return "执行命令"
	case protocol.HostIslandActivityKindThinking:
		return "思考中"
	case protocol.HostIslandActivityKindSearching:
		return "检索中"
	case protocol.HostIslandActivityKindAsking:
		return "等你确认"
	case protocol.HostIslandActivityKindError:
		return "需要介入"
	default:
		return "进行中"
	}
}

// OpenIslandFlyout creates a frameless, always-on-top native MyGo flyout window
// used on Windows/Linux and on macOS when VibeValleyIsland helper is not present.
func (h *Host) OpenIslandFlyout(render func()) *mygo.Window {
	h.mu.Lock()
	if h.islandWin != nil && !h.islandWin.IsDestroyed() {
		win := h.islandWin
		h.mu.Unlock()
		return win
	}
	tray := h.tray
	parent := h.mainWin
	h.mu.Unlock()

	if tray == nil && (parent == nil || parent.IsDestroyed()) {
		return nil
	}
	opts := mygo.FlyoutOptions{
		Width:   int(IslandOpenWidth),
		Height:  int(IslandRowHeight*3 + 64),
		Content: myui.View(render),
	}
	if tray != nil {
		opts.Tray = tray
	} else {
		opts.Parent = parent
	}
	win := mygo.NewFlyout(opts)
	h.mu.Lock()
	h.islandWin = win
	h.mu.Unlock()
	return win
}

// RenderIslandView renders the compact/expanded Dynamic Island flyout card natively via mygo/ui.
func RenderIslandView(snap IslandSnapshot, actions IslandActions) myui.Element {
	p := components.PaletteForMode(snap.Dark)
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
				components.StatusDot(8, dotColor)
				title := snap.RunningTitle
				if title == "" {
					title = "VibeValley"
				}
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(600),
					style.TextColor(pillInk),
					style.NoWrap(true),
				)
				if snap.UnreadCount > 0 {
					components.Tag(intStr(snap.UnreadCount), components.TagToneInfo, p)
				}
				components.IconButton("expand", "Expand island", false, p).OnClick(func() {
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
					components.StatusDot(8, IslandLeaf)
					myui.Text(snap.RunningTitle).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(pillInk),
					)
				})
				myui.Row().Style(style.Gap(4)).Children(func() {
					components.IconButton("open", "Open workbench", false, p).OnClick(func() {
						if actions.OnOpenMain != nil {
							actions.OnOpenMain()
						}
					})
					components.IconButton("collapse", "Collapse island", false, p).OnClick(func() {
						if actions.OnToggleExpand != nil {
							actions.OnToggleExpand()
						}
					})
				})
			})
			if snap.StatusSummary != "" {
				myui.Text(snap.StatusSummary).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(pillMuted),
				)
			}
			if snap.VoiceActive {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Tag("Live Voice", components.TagToneInfo, p)
					muteLabel := "Mute"
					if snap.VoiceMuted {
						muteLabel = "Unmute"
					}
					components.ActionButton(muteLabel, components.ButtonSecondary, p).OnClick(func() {
						if actions.OnToggleMute != nil {
							actions.OnToggleMute()
						}
					})
					components.ActionButton("End", components.ButtonDanger, p).OnClick(func() {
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
