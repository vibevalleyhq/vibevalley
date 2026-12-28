package island

import (
	"strings"

	"cmp"
	"slices"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

// ClickTargetForSession resolves the canonical click target for a session shown in the Dynamic Island.
func clickTargetForSessionImpl(sess protocol.SessionView) ClickTarget {
	if sess.Issue != nil {
		if issID := strings.TrimSpace(string(*sess.Issue)); issID != "" {
			return ClickTarget{Kind: IslandTargetIssue, IssueID: issID}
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
		return ClickTarget{
			Kind:      IslandTargetWorkspaceSession,
			SessionID: string(sess.Id),
			Repo:      repo,
			Cwd:       cwd,
			Runtime:   strings.TrimSpace(sess.Runtime),
		}
	}
	if channel != "" {
		return ClickTarget{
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
		return ClickTarget{
			Kind:      IslandTargetOrchestrator,
			AgentID:   agentID,
			SessionID: string(sess.Id),
		}
	}
	return ClickTarget{
		Kind:      IslandTargetSessionRun,
		SessionID: string(sess.Id),
	}
}

// BuildGlanceFromSlices projects live BoardSlice, SessionsSlice, InboxSlice, and voice state
// into a hostproto.HostIslandGlance matching apps/mac/src/platform/island_glance.rs (sorting
// waiting/stuck rows before working rows and enforcing TriggerMode, RedactDetails, and AgentPolicies).
func buildGlanceFromSlicesImpl(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	locale string,
) hostproto.HostIslandGlance {
	glance, _ := BuildGlanceAndTargetsFromSlices(board, sessions, inbox, voiceActive, settings, locale, ComputerIdle)
	return glance
}

// BuildGlanceAndTargetsFromSlices projects live slices into both a HostIslandGlance and a map
// of row ID -> ClickTarget for accurate click routing across issues, workspace sessions,
// channel sessions, orchestrator chats, and inbox overflow/voice items.
func buildGlanceAndTargetsFromSlicesImpl(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	locale string,
	feedback ComputerFeedback,
) (hostproto.HostIslandGlance, map[string]ClickTarget) {
	msg := locales.In(locale)
	type entry struct {
		pinned bool
		row    hostproto.HostIslandGlanceRow
	}
	var entries []entry
	seenIssues := make(map[string]bool)
	targets := map[string]ClickTarget{
		"inbox":        {Kind: IslandTargetInbox},
		"voice:active": {Kind: IslandTargetInbox},
	}

	if board != nil {
		for _, iss := range board.Issues {
			issID := string(iss.Id)
			if issID != "" {
				targets[issID] = ClickTarget{Kind: IslandTargetIssue, IssueID: issID}
			}
			tone, kind, needsHuman, ok := classifyIssueStage(iss.Stage.State)
			if !ok {
				continue
			}
			title := iss.Title
			doing := defaultDoingForKind(kind)
			if settings.IslandRedactDetails {
				title = msg.IslandIssueNumber(int(iss.Number))
			}
			var agentID, agentName *string
			if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindBot && strings.TrimSpace(iss.Owner.Id) != "" {
				v := strings.TrimSpace(iss.Owner.Id)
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
			if sess.PendingAction != nil || (sess.Phase.Working != nil && sess.Phase.Working.Doing.Action == protocol.SessionActionWait) {
				tone = "waiting"
				kind = hostproto.HostIslandActivityKindAsking
				needsHuman = true
			}
			title := sess.Name
			if title == "" {
				title = string(sess.Id)
			}
			doing := sess.PhaseText
			if doing == "" {
				doing = defaultDoingForKind(kind)
			}
			if settings.IslandRedactDetails {
				title = msg.IslandActiveSession()
				doing = defaultDoingForKind(kind)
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
			if row.AgentId != nil && settings.IslandAgentPolicies != nil {
				if pol, ok := settings.IslandAgentPolicies[*row.AgentId]; ok {
					if pol.RingTone != nil && strings.TrimSpace(*pol.RingTone) != "" {
						rt := strings.TrimSpace(*pol.RingTone)
						row.RingTone = &rt
					}
					if pol.ShowRuntimeBadge != nil {
						row.ShowRuntimeBadge = *pol.ShowRuntimeBadge
					}
				}
			}
			if keep, pinned := keepIslandRow(row, settings); keep {
				entries = append(entries, entry{pinned: pinned, row: row})
			}
		}
	}

	if voiceActive || (inbox != nil && inbox.Call != "" && inbox.Call != protocol.CallStateIdle) {
		ring := "water"
		label := msg.IslandVoiceCallLive()
		doing := label
		actKind := hostproto.HostIslandActivityKindAsking
		if inbox != nil && inbox.VoiceCall != nil && !settings.IslandRedactDetails {
			vc := inbox.VoiceCall
			switch {
			case vc.State == protocol.CallStateConnecting:
				doing = msg.VoicePhaseConnecting()
			case vc.ActiveTask != "":
				actKind = hostproto.HostIslandActivityKindWorking
				doing = msg.VoicePhaseRunning(vc.ActiveTask)
			case vc.Muted:
				doing = msg.VoicePhaseMuted()
			case vc.TurnPhase == "user_speaking":
				doing = msg.IslandVoiceListeningToYou()
			case vc.TurnPhase == "speaking":
				doing = msg.VoicePhaseSpeaking()
			case vc.TurnPhase == "thinking":
				actKind = hostproto.HostIslandActivityKindThinking
				doing = msg.VoicePhaseThinking()
			default:
				doing = msg.VoicePhaseListening()
			}
		}
		row := hostproto.HostIslandGlanceRow{
			Issue:            "voice:active",
			Title:            label,
			Doing:            doing,
			Tone:             "waiting",
			ActivityKind:     actKind,
			ActivityDetail:   doing,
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
	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.pinned != b.pinned {
			if a.pinned {
				return -1
			}
			return 1
		}
		return cmp.Compare(tonePriority(a.row.Tone), tonePriority(b.row.Tone))
	})

	// Reserve the first visible row independently of pinned alerts and counters.
	rows := make([]hostproto.HostIslandGlanceRow, 0, len(entries)+1)
	if control := ComputerControl(inbox, feedback, locale); control.Issue != "" {
		rows = append(rows, control)
		targets[ComputerDetails] = ClickTarget{Kind: IslandTargetComputerDetails}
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

	strip := hostproto.HostIslandGlanceStrip{
		Working: msg.IslandStripWorking(working),
		Waiting: msg.IslandStripWaiting(waiting),
		Idle:    msg.IslandStripIdle(),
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
		Locale:       locale,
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

func defaultDoingForKind(kind hostproto.HostIslandActivityKind) string {
	switch kind {
	case hostproto.HostIslandActivityKindEditing:
		return locales.IslandDoingEditing()
	case hostproto.HostIslandActivityKindRunningCmd:
		return locales.IslandDoingRunningCmd()
	case hostproto.HostIslandActivityKindThinking:
		return locales.IslandDoingThinking()
	case hostproto.HostIslandActivityKindSearching:
		return locales.IslandDoingSearching()
	case hostproto.HostIslandActivityKindAsking:
		return locales.IslandDoingAsking()
	case hostproto.HostIslandActivityKindError:
		return locales.IslandDoingError()
	default:
		return locales.IslandDoingDefault()
	}
}
