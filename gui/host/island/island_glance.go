package island

import (
	"cmp"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/assets"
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
	return buildGlanceWithAssets(board, sessions, inbox, voiceActive, settings, locale, feedback, nil, newAssetStore(""))
}

func buildGlanceWithAssets(
	board *protocol.BoardSlice,
	sessions *protocol.SessionsSlice,
	inbox *protocol.InboxSlice,
	voiceActive bool,
	settings hostproto.HostIslandSettings,
	locale string,
	feedback ComputerFeedback,
	agents map[string]protocol.Agent,
	store *assetStore,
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
			linked := findSessionForIssue(issID, sessions)
			row, ok := buildIssueGlanceRow(iss, linked, settings, msg, agents, store)
			if !ok {
				continue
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
			row, targetID, ok := buildSessionGlanceRow(sess, settings, msg, agents, store)
			if !ok {
				continue
			}
			if targetID != "" {
				targets[targetID] = target
			}
			if keep, pinned := keepIslandRow(row, settings); keep {
				entries = append(entries, entry{pinned: pinned, row: row})
			}
		}
	}

	if voiceActive || (inbox != nil && inbox.Call != "" && inbox.Call != protocol.CallStateIdle) {
		entries = append(entries, entry{pinned: true, row: buildVoiceGlanceRow(inbox, settings, msg, agents, store)})
	}

	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.pinned != b.pinned {
			if a.pinned {
				return -1
			}
			return 1
		}
		return cmp.Compare(islandTonePriority(a.row.Tone), islandTonePriority(b.row.Tone))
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

func islandTonePriority(t string) int {
	switch t {
	case "waiting":
		return 0
	case "stuck":
		return 1
	default:
		return 2
	}
}

func optStr(s string) *string {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func findSessionForIssue(issueID string, sessions *protocol.SessionsSlice) *protocol.SessionView {
	if issueID == "" || sessions == nil {
		return nil
	}
	for i := range sessions.Sessions {
		sess := &sessions.Sessions[i]
		if sess.Issue != nil && string(*sess.Issue) == issueID {
			return sess
		}
	}
	return nil
}

func lookupIslandAgent(agents map[string]protocol.Agent, id string) (protocol.Agent, bool) {
	if len(agents) == 0 {
		return protocol.Agent{}, false
	}
	key := islandAgentKey(id)
	if key == "" {
		return protocol.Agent{}, false
	}
	ag, ok := agents[key]
	return ag, ok
}

func resolveBotAvatarStem(ag protocol.Agent, runtime string) string {
	if avatar := strings.TrimSpace(ag.Avatar); avatar != "" {
		return assets.ResolveAvatarStem(ag.Name, avatar)
	}
	if ag.Role == protocol.AgentRoleOrchestrator {
		return "avatar-orchestrator"
	}
	return assets.ResolveAvatarStem(ag.Name, strings.TrimSpace(strings.Join([]string{ag.Id, ag.Code, runtime}, " ")))
}

func applyIslandAgentPolicy(row *hostproto.HostIslandGlanceRow, settings hostproto.HostIslandSettings) {
	if row.AgentId == nil || settings.IslandAgentPolicies == nil {
		return
	}
	pol, ok := settings.IslandAgentPolicies[*row.AgentId]
	if !ok {
		return
	}
	if pol.RingTone != nil && strings.TrimSpace(*pol.RingTone) != "" {
		rt := strings.TrimSpace(*pol.RingTone)
		row.RingTone = &rt
	}
	if pol.ShowRuntimeBadge != nil {
		row.ShowRuntimeBadge = *pol.ShowRuntimeBadge
	}
}

func runtimeDisplayName(runtime string) string {
	raw := strings.TrimSpace(runtime)
	low := strings.ToLower(raw)
	switch {
	case low == "agy" || strings.Contains(low, "antigravity"):
		return "Antigravity"
	case strings.Contains(low, "claude"):
		return "Claude"
	case strings.Contains(low, "codex"):
		return "Codex"
	case strings.Contains(low, "vivian"):
		return "Vivian"
	case strings.Contains(low, "opencode"):
		return "OpenCode"
	case strings.Contains(low, "kimi"):
		return "Kimi"
	case strings.Contains(low, "grok"):
		return "Grok"
	case low == "dsh" || strings.Contains(low, "deepseek"):
		return "DeepSeek"
	case low == "pi":
		return "Pi"
	default:
		return raw
	}
}

func trimAgentTitlePrefix(title, agentName, brief string) string {
	trimmedTitle := strings.TrimSpace(title)
	trimmedAgent := strings.TrimSpace(agentName)
	if trimmedAgent != "" {
		if rest, ok := strings.CutPrefix(trimmedTitle, trimmedAgent+" · "); ok && strings.TrimSpace(rest) != "" {
			trimmedTitle = strings.TrimSpace(rest)
		}
	}
	if (trimmedTitle == "" || trimmedTitle == trimmedAgent) && strings.TrimSpace(brief) != "" {
		return strings.TrimSpace(brief)
	}
	return trimmedTitle
}

func sessionActivityOf(
	sess protocol.SessionView,
	kind hostproto.HostIslandActivityKind,
	tone string,
	needsHuman bool,
	redact bool,
) (string, hostproto.HostIslandActivityKind, bool, string) {
	if sess.PendingAction != nil || (sess.Phase.Working != nil && sess.Phase.Working.Doing.Action == protocol.SessionActionWait) {
		return "waiting", hostproto.HostIslandActivityKindAsking, true, defaultDoingForKind(hostproto.HostIslandActivityKindAsking)
	}
	doing := strings.TrimSpace(sess.PhaseText)
	if sess.Phase.Working != nil {
		switch sess.Phase.Working.Doing.Action {
		case protocol.SessionActionEditFile:
			kind = hostproto.HostIslandActivityKindEditing
		case protocol.SessionActionRunCommand:
			kind = hostproto.HostIslandActivityKindRunningCmd
		case protocol.SessionActionThinking:
			kind = hostproto.HostIslandActivityKindThinking
		case protocol.SessionActionSearch, protocol.SessionActionWeb, protocol.SessionActionReadFile:
			kind = hostproto.HostIslandActivityKindSearching
		}
		if !redact && (doing == "" || doing == string(protocol.PhaseKindWorking)) {
			if lbl := strings.TrimSpace(sess.Phase.Working.Doing.Label); lbl != "" {
				doing = lbl
			}
		}
	}
	if doing == "" || redact {
		doing = defaultDoingForKind(kind)
	}
	return tone, kind, needsHuman, doing
}

func issueAgentID(iss protocol.Issue, linked *protocol.SessionView) string {
	if linked != nil && linked.Profile != nil && strings.TrimSpace(*linked.Profile) != "" {
		return strings.TrimSpace(*linked.Profile)
	}
	if iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindBot && strings.TrimSpace(iss.Owner.Id) != "" {
		return strings.TrimSpace(iss.Owner.Id)
	}
	for _, a := range iss.Assignments {
		if a.EndedAt == nil && strings.TrimSpace(a.Agent) != "" {
			return strings.TrimSpace(a.Agent)
		}
	}
	return ""
}

func buildIssueGlanceRow(
	iss protocol.Issue,
	linked *protocol.SessionView,
	settings hostproto.HostIslandSettings,
	msg locales.Messages,
	agents map[string]protocol.Agent,
	store *assetStore,
) (hostproto.HostIslandGlanceRow, bool) {
	tone, kind, needsHuman, ok := classifyIssueStage(iss.Stage.State)
	if !ok {
		return hostproto.HostIslandGlanceRow{}, false
	}
	title := iss.Title
	doing := defaultDoingForKind(kind)
	if settings.IslandRedactDetails {
		title = msg.IslandIssueNumber(int(iss.Number))
	}

	agentID := issueAgentID(iss, linked)
	ag, hasAgent := lookupIslandAgent(agents, agentID)
	name := ""
	code := ""
	if hasAgent && strings.TrimSpace(ag.Name) != "" {
		name = strings.TrimSpace(ag.Name)
	} else if agentID != "" {
		name = agentID
	}
	if hasAgent && strings.TrimSpace(ag.Code) != "" && strings.TrimSpace(ag.Code) != name {
		code = strings.TrimSpace(ag.Code)
	}

	runtime := ""
	if linked != nil && strings.TrimSpace(linked.Runtime) != "" {
		runtime = strings.TrimSpace(linked.Runtime)
	} else if hasAgent {
		runtime = strings.TrimSpace(ag.Runtime)
	}

	avatarStem := ""
	switch {
	case hasAgent:
		avatarStem = resolveBotAvatarStem(ag, runtime)
	case agentID != "":
		avatarStem = assets.ResolveAvatarStem(agentID, strings.TrimSpace(agentID+" "+runtime))
	case iss.Owner != nil && iss.Owner.Kind == protocol.ActorRefKindUser:
		avatarStem = "owner"
	case runtime != "":
		avatarStem = assets.ResolveAvatarStem("", runtime)
	}

	sinceMs := iss.Stage.Since
	if linked != nil && linked.Phase.Working != nil && linked.Phase.Working.Since > 0 {
		s := linked.Phase.Working.Since
		sinceMs = &s
	}

	row := hostproto.HostIslandGlanceRow{
		Issue:            string(iss.Id),
		Number:           iss.Number,
		Title:            title,
		Doing:            doing,
		Tone:             tone,
		AgentId:          optStr(agentID),
		AgentName:        optStr(name),
		AgentCode:        optStr(code),
		AvatarPath:       optStr(store.AvatarPath(avatarStem)),
		RuntimeIconPath:  optStr(store.EngineIconPath(runtime)),
		ActivityKind:     kind,
		ActivityDetail:   doing,
		SinceMs:          sinceMs,
		NeedsHuman:       needsHuman,
		ShowRuntimeBadge: true,
	}
	applyIslandAgentPolicy(&row, settings)
	return row, true
}

func buildSessionGlanceRow(
	sess protocol.SessionView,
	settings hostproto.HostIslandSettings,
	msg locales.Messages,
	agents map[string]protocol.Agent,
	store *assetStore,
) (hostproto.HostIslandGlanceRow, string, bool) {
	tone, kind, needsHuman, ok := classifySessionPhase(sess.Phase.Tag)
	if !ok {
		return hostproto.HostIslandGlanceRow{}, "", false
	}
	tone, kind, needsHuman, doing := sessionActivityOf(sess, kind, tone, needsHuman, settings.IslandRedactDetails)

	title := sess.Name
	if title == "" {
		title = string(sess.Id)
	}
	targetID := string(sess.Id)
	if sess.Issue != nil && *sess.Issue != "" {
		targetID = string(*sess.Issue)
	}

	agentID := ""
	switch {
	case sess.Profile != nil && strings.TrimSpace(*sess.Profile) != "":
		agentID = strings.TrimSpace(*sess.Profile)
	case sess.Subject != nil && sess.Subject.Kind == protocol.SessionSubjectKindOrchestrator && strings.TrimSpace(sess.Subject.AgentId) != "":
		agentID = strings.TrimSpace(sess.Subject.AgentId)
	case sess.Orchestrator:
		agentID = "orchestrator"
	}

	runtime := strings.TrimSpace(sess.Runtime)
	ag, hasAgent := lookupIslandAgent(agents, agentID)
	name := ""
	code := ""
	avatarStem := ""
	if agentID != "" {
		name = agentID
		if hasAgent && strings.TrimSpace(ag.Name) != "" {
			name = strings.TrimSpace(ag.Name)
		}
		if hasAgent && strings.TrimSpace(ag.Code) != "" && strings.TrimSpace(ag.Code) != name {
			code = strings.TrimSpace(ag.Code)
		}
		if runtime == "" && hasAgent {
			runtime = strings.TrimSpace(ag.Runtime)
		}
		if hasAgent {
			avatarStem = resolveBotAvatarStem(ag, runtime)
		} else {
			avatarStem = assets.ResolveAvatarStem(agentID, strings.TrimSpace(agentID+" "+runtime))
		}
		title = trimAgentTitlePrefix(title, name, sess.Brief)
	} else {
		name = runtimeDisplayName(runtime)
		avatarStem = assets.ResolveAvatarStem("", runtime)
	}

	if settings.IslandRedactDetails {
		title = msg.IslandActiveSession()
		doing = defaultDoingForKind(kind)
	}

	var sinceMs *int64
	if sess.Phase.Working != nil && sess.Phase.Working.Since > 0 {
		s := sess.Phase.Working.Since
		sinceMs = &s
	}

	row := hostproto.HostIslandGlanceRow{
		Issue:            targetID,
		Title:            title,
		Doing:            doing,
		Tone:             tone,
		AgentId:          optStr(agentID),
		AgentName:        optStr(name),
		AgentCode:        optStr(code),
		AvatarPath:       optStr(store.AvatarPath(avatarStem)),
		RuntimeIconPath:  optStr(store.EngineIconPath(runtime)),
		ActivityKind:     kind,
		ActivityDetail:   doing,
		SinceMs:          sinceMs,
		NeedsHuman:       needsHuman,
		ShowRuntimeBadge: true,
	}
	applyIslandAgentPolicy(&row, settings)
	return row, targetID, true
}

func buildVoiceGlanceRow(
	inbox *protocol.InboxSlice,
	settings hostproto.HostIslandSettings,
	msg locales.Messages,
	agents map[string]protocol.Agent,
	store *assetStore,
) hostproto.HostIslandGlanceRow {
	ring := "water"
	label := msg.IslandVoiceCallLive()
	doing := label
	actKind := hostproto.HostIslandActivityKindAsking
	agentID := ""
	if inbox != nil && inbox.VoiceCall != nil {
		agentID = strings.TrimSpace(inbox.VoiceCall.AgentId)
		if !settings.IslandRedactDetails {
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
	}
	avatarStem := "avatar-orchestrator"
	if agentID != "" {
		if ag, ok := lookupIslandAgent(agents, agentID); ok {
			avatarStem = resolveBotAvatarStem(ag, ag.Runtime)
		} else {
			avatarStem = assets.ResolveAvatarStem(agentID, agentID)
		}
	}
	return hostproto.HostIslandGlanceRow{
		Issue:            "voice:active",
		Title:            label,
		Doing:            doing,
		Tone:             "waiting",
		AvatarPath:       optStr(store.AvatarPath(avatarStem)),
		ActivityKind:     actKind,
		ActivityDetail:   doing,
		NeedsHuman:       true,
		RingTone:         &ring,
		ShowRuntimeBadge: false,
	}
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
