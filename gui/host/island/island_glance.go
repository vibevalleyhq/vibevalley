package island

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
)

// IslandTargetKind discriminates what a Dynamic Island row click should open.
type IslandTargetKind uint8

const (
	IslandTargetIssue IslandTargetKind = iota
	IslandTargetInbox
	IslandTargetWorkspaceSession
	IslandTargetChannel
	IslandTargetOrchestrator
	IslandTargetSessionRun
	IslandTargetComputerDetails
)

// IslandClickTarget describes the resolved navigation destination for a Dynamic Island row ID.
type IslandClickTarget struct {
	Kind      IslandTargetKind
	IssueID   string
	SessionID string
	ChannelID string
	AgentID   string
	Repo      string
	Cwd       string
	Runtime   string
}

// ClickTargetForSession resolves the canonical click target for a session shown in the Dynamic Island.
func ClickTargetForSession(sess protocol.SessionView) IslandClickTarget {
	if sess.Issue != nil {
		if issID := strings.TrimSpace(string(*sess.Issue)); issID != "" {
			return IslandClickTarget{Kind: IslandTargetIssue, IssueID: issID}
		}
	}
	cwd := ""
	if sess.Cwd != nil {
		cwd = strings.TrimSpace(*sess.Cwd)
	}
	repo := ""
	if sess.Repo != nil {
		repo = strings.TrimSpace(*sess.Repo)
	}
	channel := ""
	if sess.Channel != nil {
		channel = strings.TrimSpace(*sess.Channel)
	}
	if (cwd != "" || repo != "") && (sess.FreeUser || (!sess.Orchestrator && channel == "")) {
		return IslandClickTarget{
			Kind:      IslandTargetWorkspaceSession,
			SessionID: string(sess.Id),
			Repo:      repo,
			Cwd:       cwd,
			Runtime:   strings.TrimSpace(sess.Runtime),
		}
	}
	if channel != "" {
		return IslandClickTarget{
			Kind:      IslandTargetChannel,
			ChannelID: channel,
			SessionID: string(sess.Id),
		}
	}
	if sess.Orchestrator {
		agentID := "orchestrator"
		if sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "" {
			agentID = strings.TrimSpace(*sess.Profile)
		}
		return IslandClickTarget{
			Kind:      IslandTargetOrchestrator,
			AgentID:   agentID,
			SessionID: string(sess.Id),
		}
	}
	return IslandClickTarget{
		Kind:      IslandTargetSessionRun,
		SessionID: string(sess.Id),
	}
}

// BuildGlanceFromSlices projects live BoardSlice, SessionsSlice, InboxSlice, and voice state
// into a hostproto.HostIslandGlance matching apps/mac/src/platform/island_glance.rs (sorting
// waiting/stuck rows before working rows and enforcing TriggerMode, RedactDetails, and AgentPolicies).
func BuildGlanceFromSlices(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
) hostproto.HostIslandGlance {
	glance, _ := BuildGlanceAndTargetsFromSlices(board, sessions, inbox, voiceActive, settings, isEnglish, ComputerIdle)
	return glance
}

type glanceEntry struct {
	pinned bool
	row    hostproto.HostIslandGlanceRow
}

// BuildGlanceAndTargetsFromSlices projects live slices into both a HostIslandGlance and a map
// of row ID -> IslandClickTarget for accurate click routing across issues, workspace sessions,
// channel sessions, orchestrator chats, and inbox overflow/voice items.
func BuildGlanceAndTargetsFromSlices(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
	feedback ComputerFeedback,
) (hostproto.HostIslandGlance, map[string]IslandClickTarget) {
	targets := map[string]IslandClickTarget{
		"inbox":        {Kind: IslandTargetInbox},
		"voice:active": {Kind: IslandTargetInbox},
	}

	entries, seenIssues := collectIssueGlanceEntries(board, settings, isEnglish, targets)
	entries = append(entries, collectSessionGlanceEntries(sessions, seenIssues, settings, isEnglish, targets)...)
	if voiceEntry, ok := buildVoiceGlanceEntry(inbox, voiceActive, settings, isEnglish); ok {
		entries = append(entries, voiceEntry)
	}
	sortGlanceEntries(entries)

	// Reserve the first visible row independently of pinned alerts and counters.
	rows := make([]hostproto.HostIslandGlanceRow, 0, len(entries)+1)
	if control := ComputerControl(inbox, feedback, isEnglish); control.Issue != "" {
		rows = append(rows, control)
		targets[ComputerDetails] = IslandClickTarget{Kind: IslandTargetComputerDetails}
	}
	working, waiting := 0, 0
	for _, e := range entries {
		rows = append(rows, e.row)
		if e.row.Tone == "working" {
			working++
		} else {
			waiting++
		}
	}

	return hostproto.HostIslandGlance{
		Working:      working,
		Waiting:      waiting,
		Strip:        buildGlanceStrip(working, waiting, isEnglish),
		Rows:         rows,
		CompactStyle: settings.IslandCompactStyle,
		TriggerMode:  settings.IslandTriggerMode,
	}, targets
}

func collectIssueGlanceEntries(
	board *protocol.BoardSlice,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
	targets map[string]IslandClickTarget,
) ([]glanceEntry, map[string]bool) {
	seenIssues := make(map[string]bool)
	if board == nil {
		return nil, seenIssues
	}
	var entries []glanceEntry
	for _, iss := range board.Issues {
		issID := string(iss.Id)
		if issID != "" {
			targets[issID] = IslandClickTarget{Kind: IslandTargetIssue, IssueID: issID}
		}
		row, ok := buildIssueGlanceRow(iss, issID, settings, isEnglish)
		if !ok {
			continue
		}
		if keep, pinned := keepIslandRow(row, settings); keep {
			entries = append(entries, glanceEntry{pinned: pinned, row: row})
			seenIssues[issID] = true
		}
	}
	return entries, seenIssues
}

func buildIssueGlanceRow(
	iss protocol.Issue,
	issID string,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
) (hostproto.HostIslandGlanceRow, bool) {
	tone, kind, needsHuman, ok := classifyIssueStage(iss.Stage.State)
	if !ok {
		return hostproto.HostIslandGlanceRow{}, false
	}
	title := iss.Title
	doing := defaultDoingForKind(kind, isEnglish)
	if settings.IslandRedactDetails {
		title = fmt.Sprintf("Issue #%d", iss.Number)
	}
	var agentID, agentName *string
	if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindAgent {
		if v := strings.TrimSpace(iss.Owner.Id); v != "" {
			agentID = &v
			agentName = &v
		}
	}
	return hostproto.HostIslandGlanceRow{
		Issue:            issID,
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
	}, true
}

func collectSessionGlanceEntries(
	sessions *protocol.SessionsSlice,
	seenIssues map[string]bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
	targets map[string]IslandClickTarget,
) []glanceEntry {
	if sessions == nil {
		return nil
	}
	var entries []glanceEntry
	for _, sess := range sessions.Sessions {
		target := ClickTargetForSession(sess)
		if sid := string(sess.Id); sid != "" {
			targets[sid] = target
		}
		if sess.Issue != nil && seenIssues[string(*sess.Issue)] {
			continue
		}
		row, targetID, ok := buildSessionGlanceRow(sess, settings, isEnglish)
		if !ok {
			continue
		}
		if targetID != "" {
			targets[targetID] = target
		}
		if keep, pinned := keepIslandRow(row, settings); keep {
			entries = append(entries, glanceEntry{pinned: pinned, row: row})
		}
	}
	return entries
}

func buildSessionGlanceRow(
	sess protocol.SessionView,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
) (hostproto.HostIslandGlanceRow, string, bool) {
	tone, kind, needsHuman, ok := classifySessionPhase(sess.Phase.Tag)
	if !ok {
		return hostproto.HostIslandGlanceRow{}, "", false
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
	var agentID, agentName *string
	if sess.Profile != nil && *sess.Profile != "" {
		v := *sess.Profile
		agentID = &v
	}
	if sess.Name != "" {
		name := sess.Name
		agentName = &name
	}
	return hostproto.HostIslandGlanceRow{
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
	}, targetID, true
}

func buildVoiceGlanceEntry(
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	isEnglish bool,
) (glanceEntry, bool) {
	if !voiceActive && (inbox == nil || inbox.Call == "" || inbox.Call == protocol.CallStateIdle) {
		return glanceEntry{}, false
	}
	ring := "water"
	label := localizedIslandText(isEnglish, "Live Voice Call", "语音通话中")
	doing := label
	actKind := hostproto.HostIslandActivityKindAsking
	if inbox != nil && inbox.VoiceCall != nil && !settings.IslandRedactDetails {
		doing, actKind = describeVoiceCallActivity(inbox.VoiceCall, isEnglish)
	}
	return glanceEntry{
		pinned: true,
		row: hostproto.HostIslandGlanceRow{
			Issue:            "voice:active",
			Title:            label,
			Doing:            doing,
			Tone:             "waiting",
			ActivityKind:     actKind,
			ActivityDetail:   doing,
			NeedsHuman:       true,
			RingTone:         &ring,
			ShowRuntimeBadge: false,
		},
	}, true
}

func describeVoiceCallActivity(vc *protocol.VoiceCallStatus, isEnglish bool) (string, hostproto.HostIslandActivityKind) {
	switch {
	case vc.State == protocol.CallStateConnecting:
		return localizedIslandText(isEnglish, "Connecting…", "正在接通…"), hostproto.HostIslandActivityKindAsking
	case vc.ActiveTask != "":
		prefix := localizedIslandText(isEnglish, "Running: ", "执行中：")
		return prefix + vc.ActiveTask, hostproto.HostIslandActivityKindWorking
	case vc.Muted:
		return localizedIslandText(isEnglish, "Muted", "已静音"), hostproto.HostIslandActivityKindAsking
	case vc.TurnPhase == "user_speaking":
		return localizedIslandText(isEnglish, "Listening to you…", "你在说话…"), hostproto.HostIslandActivityKindAsking
	case vc.TurnPhase == "speaking":
		return localizedIslandText(isEnglish, "Speaking…", "回复中…"), hostproto.HostIslandActivityKindAsking
	case vc.TurnPhase == "thinking":
		return localizedIslandText(isEnglish, "Thinking…", "思考中…"), hostproto.HostIslandActivityKindThinking
	default:
		return localizedIslandText(isEnglish, "Listening", "监听中"), hostproto.HostIslandActivityKindAsking
	}
}

func localizedIslandText(isEnglish bool, en, zh string) string {
	if isEnglish {
		return en
	}
	return zh
}

func sortGlanceEntries(entries []glanceEntry) {
	slices.SortStableFunc(entries, func(a, b glanceEntry) int {
		if a.pinned != b.pinned {
			if a.pinned {
				return -1
			}
			return 1
		}
		return cmp.Compare(glanceTonePriority(a.row.Tone), glanceTonePriority(b.row.Tone))
	})
}

func glanceTonePriority(tone string) int {
	switch tone {
	case "waiting":
		return 0
	case "stuck":
		return 1
	default:
		return 2
	}
}

func buildGlanceStrip(working, waiting int, isEnglish bool) hostproto.HostIslandGlanceStrip {
	strip := hostproto.HostIslandGlanceStrip{
		Working: fmt.Sprintf("%d working", working),
		Waiting: fmt.Sprintf("%d waiting", waiting),
		Idle:    "Quiet courtyard",
	}
	if !isEnglish {
		strip = hostproto.HostIslandGlanceStrip{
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
	return strip
}

func classifyIssueStage(stage protocol.IssueStageKind) (tone string, kind hostproto.HostIslandActivityKind, needsHuman bool, include bool) {
	switch stage {
	case protocol.IssueStageKindWorking:
		return "working", hostproto.HostIslandActivityKindWorking, false, true
	case protocol.IssueStageKindAsking:
		return "waiting", hostproto.HostIslandActivityKindAsking, true, true
	case protocol.IssueStageKindStuck:
		return "stuck", hostproto.HostIslandActivityKindError, true, true
	default:
		return "", "", false, false
	}
}

func classifySessionPhase(phase protocol.PhaseKind) (tone string, kind hostproto.HostIslandActivityKind, needsHuman bool, include bool) {
	switch phase {
	case protocol.PhaseKindWorking:
		return "working", hostproto.HostIslandActivityKindWorking, false, true
	case protocol.PhaseKindFailed:
		return "stuck", hostproto.HostIslandActivityKindError, true, true
	default:
		return "", "", false, false
	}
}

func keepIslandRow(row hostproto.HostIslandGlanceRow, settings hostproto.HostIslandSettings) (keep bool, pinned bool) {
	if row.AgentId != nil && settings.IslandAgentPolicies != nil {
		if pol, ok := settings.IslandAgentPolicies[*row.AgentId]; ok {
			if pol.Visibility != nil {
				switch *pol.Visibility {
				case hostproto.HostIslandAgentVisibilityMuted:
					return false, false
				case hostproto.HostIslandAgentVisibilityAlertsOnly:
					if !row.NeedsHuman && row.Tone == "working" {
						return false, false
					}
				case hostproto.HostIslandAgentVisibilityPinned:
					pinned = true
				}
			}
		}
	}
	if settings.IslandTriggerMode == hostproto.HostIslandTriggerModeAlertsOnly && !pinned {
		if !row.NeedsHuman && row.Tone == "working" {
			return false, false
		}
	}
	return true, pinned
}

func defaultDoingForKind(kind hostproto.HostIslandActivityKind, isEnglish bool) string {
	if isEnglish {
		switch kind {
		case hostproto.HostIslandActivityKindEditing:
			return "Editing"
		case hostproto.HostIslandActivityKindRunningCmd:
			return "Running command"
		case hostproto.HostIslandActivityKindThinking:
			return "Thinking"
		case hostproto.HostIslandActivityKindSearching:
			return "Searching"
		case hostproto.HostIslandActivityKindAsking:
			return "Waiting on you"
		case hostproto.HostIslandActivityKindError:
			return "Needs attention"
		default:
			return "Working"
		}
	}
	switch kind {
	case hostproto.HostIslandActivityKindEditing:
		return "编辑中"
	case hostproto.HostIslandActivityKindRunningCmd:
		return "执行命令"
	case hostproto.HostIslandActivityKindThinking:
		return "思考中"
	case hostproto.HostIslandActivityKindSearching:
		return "检索中"
	case hostproto.HostIslandActivityKindAsking:
		return "等你确认"
	case hostproto.HostIslandActivityKindError:
		return "需要介入"
	default:
		return "进行中"
	}
}
