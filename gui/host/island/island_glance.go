package island

import (
	"fmt"
	"sort"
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
	IslandTargetComputerStop
	IslandTargetComputerResume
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
	glance, _ := BuildGlanceAndTargetsFromSlices(board, sessions, inbox, voiceActive, settings, isEnglish)
	return glance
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
) (hostproto.HostIslandGlance, map[string]IslandClickTarget) {
	type entry struct {
		pinned bool
		row    hostproto.HostIslandGlanceRow
	}
	var entries []entry
	seenIssues := make(map[string]bool)
	targets := map[string]IslandClickTarget{
		"inbox":        {Kind: IslandTargetInbox},
		"voice:active": {Kind: IslandTargetInbox},
	}

	if board != nil {
		for _, iss := range board.Issues {
			issID := string(iss.Id)
			if issID != "" {
				targets[issID] = IslandClickTarget{Kind: IslandTargetIssue, IssueID: issID}
			}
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
			row := hostproto.HostIslandGlanceRow{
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
			}
			if keep, pinned := keepIslandRow(row, settings); keep {
				entries = append(entries, entry{pinned: pinned, row: row})
				seenIssues[issID] = true
			}
		}
	}

	if sessions != nil {
		for _, sess := range sessions.Sessions {
			target := ClickTargetForSession(sess)
			if sid := string(sess.Id); sid != "" {
				targets[sid] = target
			}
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
			if targetID != "" {
				targets[targetID] = target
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
			row := hostproto.HostIslandGlanceRow{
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

	if inbox != nil && inbox.ComputerTakeover != nil {
		ct := inbox.ComputerTakeover
		if ct.Tripped {
			ring := "fire"
			title := "Desktop Control Halted"
			detail := "Emergency stop active · Click to resume"
			if ct.Reason != "" {
				detail = ct.Reason + " · Click to resume"
			}
			cta := "Resume"
			if !isEnglish {
				title = "桌面操控已急停"
				detail = "急停生效中 · 点击解除"
				if ct.Reason != "" {
					detail = ct.Reason + " · 点击解除"
				}
				cta = "解除"
			}
			targets["computer:resume"] = IslandClickTarget{Kind: IslandTargetComputerResume}
			entries = append(entries, entry{
				pinned: true,
				row: hostproto.HostIslandGlanceRow{
					Issue:            "computer:resume",
					Title:            title,
					Doing:            detail,
					Tone:             "waiting",
					ActivityKind:     hostproto.HostIslandActivityKindAsking,
					ActivityDetail:   detail,
					NeedsHuman:       true,
					RingTone:         &ring,
					ShowRuntimeBadge: false,
					CtaLabel:         &cta,
				},
			})
		} else if ct.Active {
			ring := "fire"
			title := "Desktop Takeover"
			detail := "Agent controlling desktop · Click to stop"
			if ct.Summary != "" {
				detail = ct.Summary + " · Click to stop"
			}
			cta := "Stop"
			if !isEnglish {
				title = "Agent 操控桌面中"
				detail = "点击立即急停"
				if ct.Summary != "" {
					detail = ct.Summary + " · 点击急停"
				}
				cta = "急停"
			}
			targets["computer:stop"] = IslandClickTarget{Kind: IslandTargetComputerStop}
			entries = append(entries, entry{
				pinned: true,
				row: hostproto.HostIslandGlanceRow{
					Issue:            "computer:stop",
					Title:            title,
					Doing:            detail,
					Tone:             "stuck",
					ActivityKind:     hostproto.HostIslandActivityKindWorking,
					ActivityDetail:   detail,
					NeedsHuman:       true,
					RingTone:         &ring,
					ShowRuntimeBadge: false,
					CtaLabel:         &cta,
				},
			})
		}
	}

	if voiceActive || (inbox != nil && inbox.Call != "" && inbox.Call != protocol.CallStateIdle) {
		ring := "water"
		label := "Live Voice Call"
		if !isEnglish {
			label = "语音通话中"
		}
		row := hostproto.HostIslandGlanceRow{
			Issue:            "voice:active",
			Title:            label,
			Doing:            label,
			Tone:             "waiting",
			ActivityKind:     hostproto.HostIslandActivityKindAsking,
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

	rows := make([]hostproto.HostIslandGlanceRow, 0, len(entries))
	working, waiting := 0, 0
	for _, e := range entries {
		rows = append(rows, e.row)
		if e.row.Tone == "working" {
			working++
		} else {
			waiting++
		}
	}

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

	return hostproto.HostIslandGlance{
		Working:      working,
		Waiting:      waiting,
		Strip:        strip,
		Rows:         rows,
		CompactStyle: settings.IslandCompactStyle,
		TriggerMode:  settings.IslandTriggerMode,
	}, targets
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
