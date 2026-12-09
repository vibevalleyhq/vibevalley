package core

import (
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BoardKeepClosedIssues is the maximum number of closed top-level issues retained in projections.
const BoardKeepClosedIssues = KeepClosedIssues

// LiveSessionOverlay holds ephemeral in-memory overrides for a single live-updated session.
// Double pointers distinguish "absent / keep DB value" (nil) from "explicitly clear" (non-nil pointing to nil).
type LiveSessionOverlay struct {
	Phase           *protocol.Phase
	Channel         **string
	Brief           *string
	Spent           *protocol.Spent
	Subagents       **protocol.SessionSubagents
	ToolConnections *[]protocol.ToolConnection
	Telemetry       *protocol.SessionTelemetry
}

// LiveSnapshot combines ephemeral live overlays with DB snapshots during slice projection.
type LiveSnapshot struct {
	Sessions map[protocol.SessionId]LiveSessionOverlay
	Plays    map[protocol.SessionId]protocol.SessionPlay
	Effects  []protocol.GameEffect
}

// BoardInput holds the domain inputs needed to project BoardSlice.
type BoardInput struct {
	Issues      []protocol.Issue
	Sessions    []protocol.Session
	Channels    []protocol.Channel
	Commits     *protocol.CommitCount
	Repos       []RepoHealthInput
	EvaluatedAt *int64
}

// SessionInput holds the domain inputs needed to project SessionsSlice.
type SessionInput struct {
	Sessions []protocol.Session
	Issues   []protocol.Issue
	Machines []protocol.Machine
}

// CollabInput holds the domain inputs needed to project CollabSlice.
type CollabInput struct {
	Chat       *protocol.Chat
	Connectors []protocol.ConnectorStatus
}

// InboxInput holds the domain inputs needed to project InboxSlice.
type InboxInput struct {
	Issues            []protocol.Issue
	Sessions          []protocol.Session
	Crons             []protocol.Cron
	UserMentions      []protocol.UserMention
	RuntimeInboxItems []protocol.InboxItem
	Call              protocol.CallState
	CallReason        string
}

// DefaultInboxInput returns an InboxInput with CallStateIdle.
func DefaultInboxInput() InboxInput {
	return InboxInput{
		Call: protocol.CallStateIdle,
	}
}

// OpsInput holds the domain inputs needed to project OpsSlice.
type OpsInput struct {
	Crons []protocol.Cron
	Media *[]protocol.MediaJob
}

// FarmInput holds the domain inputs needed to project FarmFrame.
type FarmInput struct {
	Issues   []protocol.Issue
	Sessions []protocol.Session
	Progress *protocol.Progress
	Commits  *protocol.CommitCount
}

func overlaySession(session protocol.Session, overlay LiveSessionOverlay) protocol.Session {
	next := cloneSession(session)
	if overlay.Phase != nil {
		// Issue-bound sessions commit Working <-> Resting atomically with last_run and
		// issue.questions in SQLite; never let a newer Resting live overlay downgrade a
		// pre-commit Working DB row onto stale last_run metadata.
		wouldTearIssueFinish := session.Controller == protocol.SessionControllerIssueBoard &&
			session.Phase.IsWorking() && !overlay.Phase.IsWorking()
		if !wouldTearIssueFinish {
			next.Phase = clonePhase(*overlay.Phase)
		}
	}
	if overlay.Channel != nil {
		if *overlay.Channel != nil {
			next.AttachBinding(protocol.ContextRefChannel(**overlay.Channel))
		} else {
			filtered := make([]protocol.ContextRef, 0, len(next.Bindings))
			for _, b := range next.Bindings {
				if b.Kind != protocol.ContextRefKindChannel {
					filtered = append(filtered, b)
				}
			}
			next.Bindings = filtered
		}
	}
	if overlay.Brief != nil {
		next.Brief = *overlay.Brief
	}
	if overlay.Spent != nil {
		cp := *overlay.Spent
		next.Spent = &cp
	}
	if overlay.Subagents != nil {
		next.Subagents = cloneSessionSubagents(*overlay.Subagents)
	}
	if overlay.ToolConnections != nil {
		cp := make([]protocol.ToolConnection, len(*overlay.ToolConnections))
		copy(cp, *overlay.ToolConnections)
		next.ToolConnections = &cp
	}
	if overlay.Telemetry != nil {
		cp := *overlay.Telemetry
		next.Telemetry = &cp
	}
	return next
}

// OverlaySessions overlays ephemeral LiveSessionOverlay entries onto DB-backed sessions.
func OverlaySessions(sessions []protocol.Session, live map[protocol.SessionId]LiveSessionOverlay) []protocol.Session {
	out := make([]protocol.Session, len(sessions))
	if len(live) == 0 {
		for i := range sessions {
			out[i] = cloneSession(sessions[i])
		}
		return out
	}
	for i := range sessions {
		if ov, ok := live[sessions[i].Id]; ok {
			out[i] = overlaySession(sessions[i], ov)
		} else {
			out[i] = cloneSession(sessions[i])
		}
	}
	return out
}

// DeriveIssues retains recent closed issues, sorts by IssueOrder, and derives
// status, refining, stage, and moves from sessions.
func DeriveIssues(issues []protocol.Issue, sessions []protocol.Session) []protocol.Issue {
	out := make([]protocol.Issue, len(issues))
	for i := range issues {
		out[i] = cloneIssue(issues[i])
	}
	retainRecentClosedAndSort(&out)
	applyIssueStatuses(out, sessions)
	return out
}

// DeriveSingleIssue derives status, refining, stage, and moves for target
// using only its descendants subtree and relevant sessions.
func DeriveSingleIssue(target protocol.Issue, descendants []protocol.Issue, sessions []protocol.Session) protocol.Issue {
	subset := make([]protocol.Issue, 0, 1+len(descendants))
	subset = append(subset, cloneIssue(target))
	for i := range descendants {
		subset = append(subset, cloneIssue(descendants[i]))
	}
	applyIssueStatuses(subset, sessions)
	return subset[0]
}

// SharedProjectionContext holds overlaid sessions and derived issues reused across
// Board, Sessions, Inbox, and Farm projections within a single StateFeed flush batch.
type SharedProjectionContext struct {
	OverlaidSessions []protocol.Session
	DerivedIssues    []protocol.Issue
}

// PrepareSharedContext builds a SharedProjectionContext once for a flush batch.
func PrepareSharedContext(rawIssues []protocol.Issue, rawSessions []protocol.Session, live *LiveSnapshot) SharedProjectionContext {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	overlaid := OverlaySessions(rawSessions, liveSessions)
	derived := DeriveIssues(rawIssues, overlaid)
	return SharedProjectionContext{
		OverlaidSessions: overlaid,
		DerivedIssues:    derived,
	}
}

// ProjectBoardShared projects BoardSlice reusing a batch-shared SharedProjectionContext.
func ProjectBoardShared(
	shared *SharedProjectionContext,
	channels []protocol.Channel,
	commits *protocol.CommitCount,
	repos []RepoHealthInput,
	evaluatedAt *int64,
	seq int64,
) protocol.BoardSlice {
	summary := BoardSummaryOf(shared.DerivedIssues, shared.OverlaidSessions, channels, evaluatedAt)
	repoHealth := []protocol.RepoHealth{}
	if len(repos) > 0 {
		var evalMs int64
		if evaluatedAt != nil {
			evalMs = *evaluatedAt
		}
		repoHealth = AssessReposHealth(repos, shared.DerivedIssues, nil, evalMs)
	}
	issues := make([]protocol.Issue, len(shared.DerivedIssues))
	for i := range shared.DerivedIssues {
		issues[i] = cloneIssue(shared.DerivedIssues[i])
	}
	var commitsCp *protocol.CommitCount
	if commits != nil {
		cp := cloneCommitCount(*commits)
		commitsCp = &cp
	}
	return protocol.BoardSlice{
		Seq:          seq,
		Issues:       issues,
		BoardSummary: summary,
		Commits:      commitsCp,
		RepoHealth:   repoHealth,
	}
}

// ProjectSessionsShared projects SessionsSlice reusing a batch-shared SharedProjectionContext,
// applying DB-folded telemetry only where the live overlay did not override it.
func ProjectSessionsShared(
	shared *SharedProjectionContext,
	rawIssues []protocol.Issue,
	live *LiveSnapshot,
	telemetry map[string]protocol.SessionTelemetry,
	machines []protocol.Machine,
	seq int64,
) protocol.SessionsSlice {
	sIssues := sessionIssuesMap(rawIssues)
	issuesByNumber := make(map[int64]*protocol.Issue, len(rawIssues))
	for i := range rawIssues {
		issuesByNumber[rawIssues[i].Number] = &rawIssues[i]
	}
	views := make([]protocol.SessionView, len(shared.OverlaidSessions))
	for i := range shared.OverlaidSessions {
		h := shared.OverlaidSessions[i]
		iss := sIssues[h.Id]
		if iss == nil {
			iss = inferredUserSessionIssue(h, issuesByNumber)
		}
		liveHasTel := false
		if live != nil {
			if ov, ok := live.Sessions[h.Id]; ok && ov.Telemetry != nil {
				liveHasTel = true
			}
		}
		if !liveHasTel && telemetry != nil {
			if tel, ok := telemetry[h.Id]; ok {
				delete(telemetry, h.Id)
				withTel := cloneSession(h)
				cp := tel
				withTel.Telemetry = &cp
				views[i] = SessionViewOf(withTel, iss)
				continue
			}
		}
		views[i] = SessionViewOf(h, iss)
	}
	machCp := make([]protocol.Machine, len(machines))
	for i := range machines {
		machCp[i] = cloneMachine(machines[i])
	}
	return protocol.SessionsSlice{
		Seq:      seq,
		Sessions: views,
		Machines: machCp,
	}
}

// ProjectInboxShared projects InboxSlice reusing a batch-shared SharedProjectionContext.
func ProjectInboxShared(
	shared *SharedProjectionContext,
	crons []protocol.Cron,
	userMentions []protocol.UserMention,
	runtimeInboxItems []protocol.InboxItem,
	call protocol.CallState,
	callReason string,
	seq int64,
) protocol.InboxSlice {
	if call == "" {
		call = protocol.CallStateIdle
	}
	items := InboxItems(shared.DerivedIssues, shared.OverlaidSessions, crons, userMentions, runtimeInboxItems)
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      items,
		Call:       call,
		CallReason: callReason,
	}
}

// ProjectFarmShared projects FarmFrame reusing a batch-shared SharedProjectionContext.
func ProjectFarmShared(
	shared *SharedProjectionContext,
	live *LiveSnapshot,
	progress *protocol.Progress,
	commits *protocol.CommitCount,
	seq int64,
) protocol.FarmFrame {
	var plays *map[string]protocol.SessionPlay
	var effects []protocol.GameEffect
	if live != nil {
		if live.Plays != nil {
			p := live.Plays
			plays = &p
		}
		effects = make([]protocol.GameEffect, len(live.Effects))
		copy(effects, live.Effects)
	} else {
		effects = []protocol.GameEffect{}
	}
	view := game.FarmViewOf(shared.DerivedIssues, shared.OverlaidSessions, plays, commits, progress)
	var progCp *protocol.Progress
	if progress != nil {
		cp := game.CloneProgress(*progress)
		progCp = &cp
	}
	return protocol.FarmFrame{
		Seq:      seq,
		View:     view,
		Progress: progCp,
		Effects:  effects,
	}
}

// ProjectBoard projects BoardSlice directly from BoardInput + LiveSnapshot.
func ProjectBoard(input *BoardInput, live *LiveSnapshot, seq int64) protocol.BoardSlice {
	shared := PrepareSharedContext(input.Issues, input.Sessions, live)
	return ProjectBoardSharedOwned(&shared, input.Channels, input.Commits, input.Repos, input.EvaluatedAt, seq)
}

// ProjectSessions projects SessionsSlice directly from SessionInput + LiveSnapshot.
func ProjectSessions(input *SessionInput, live *LiveSnapshot, seq int64) protocol.SessionsSlice {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	sessions := OverlaySessions(input.Sessions, liveSessions)
	sIssues := sessionIssuesMap(input.Issues)
	issuesByNumber := make(map[int64]*protocol.Issue, len(input.Issues))
	for i := range input.Issues {
		issuesByNumber[input.Issues[i].Number] = &input.Issues[i]
	}
	views := make([]protocol.SessionView, len(sessions))
	for i := range sessions {
		h := sessions[i]
		iss := sIssues[h.Id]
		if iss == nil {
			iss = inferredUserSessionIssue(h, issuesByNumber)
		}
		views[i] = SessionViewOf(h, iss)
	}
	machCp := make([]protocol.Machine, len(input.Machines))
	for i := range input.Machines {
		machCp[i] = cloneMachine(input.Machines[i])
	}
	return protocol.SessionsSlice{
		Seq:      seq,
		Sessions: views,
		Machines: machCp,
	}
}

// ProjectCollab projects CollabSlice directly from CollabInput.
func ProjectCollab(input *CollabInput, seq int64) protocol.CollabSlice {
	var chat *protocol.Chat
	if input.Chat != nil {
		channels := make([]protocol.Channel, len(input.Chat.Channels))
		copy(channels, input.Chat.Channels)
		channels = trimChannelSlice(channels)
		SortChannelsForSidebar(channels)
		mentions := make([]protocol.UserMention, len(input.Chat.UserMentions))
		copy(mentions, input.Chat.UserMentions)
		chat = &protocol.Chat{
			Channels:     channels,
			UserMentions: mentions,
		}
	}
	connectors := make([]protocol.ConnectorStatus, len(input.Connectors))
	copy(connectors, input.Connectors)
	return protocol.CollabSlice{
		Seq:            seq,
		Chat:           chat,
		ChannelSummary: ChannelSummaryOf(chat),
		Connectors:     connectors,
	}
}

// ProjectInbox projects InboxSlice directly from InboxInput + LiveSnapshot.
func ProjectInbox(input *InboxInput, live *LiveSnapshot, seq int64) protocol.InboxSlice {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	sessions := OverlaySessions(input.Sessions, liveSessions)
	issues := DeriveIssues(input.Issues, sessions)
	items := InboxItems(issues, sessions, input.Crons, input.UserMentions, input.RuntimeInboxItems)
	call := input.Call
	if call == "" {
		call = protocol.CallStateIdle
	}
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      items,
		Call:       call,
		CallReason: input.CallReason,
	}
}

// ProjectOps projects OpsSlice directly from OpsInput.
func ProjectOps(input *OpsInput, seq int64) protocol.OpsSlice {
	crons := make([]protocol.CronView, len(input.Crons))
	for i := range input.Crons {
		crons[i] = CronViewOf(input.Crons[i])
	}
	var media *[]protocol.MediaJob
	var mediaSlice []protocol.MediaJob
	if input.Media != nil {
		cp := make([]protocol.MediaJob, len(*input.Media))
		copy(cp, *input.Media)
		media = &cp
		mediaSlice = cp
	}
	return protocol.OpsSlice{
		Seq:          seq,
		Crons:        crons,
		Media:        media,
		MediaSummary: MediaSummaryOf(mediaSlice),
	}
}

// ProjectFarm projects FarmFrame directly from FarmInput + LiveSnapshot.
func ProjectFarm(input *FarmInput, live *LiveSnapshot, seq int64) protocol.FarmFrame {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	var plays *map[string]protocol.SessionPlay
	var effects []protocol.GameEffect
	if live != nil {
		liveSessions = live.Sessions
		if live.Plays != nil {
			p := live.Plays
			plays = &p
		}
		effects = make([]protocol.GameEffect, len(live.Effects))
		copy(effects, live.Effects)
	} else {
		effects = []protocol.GameEffect{}
	}
	sessions := OverlaySessions(input.Sessions, liveSessions)
	issues := DeriveIssues(input.Issues, sessions)
	view := game.FarmViewOf(issues, sessions, plays, input.Commits, input.Progress)
	var progCp *protocol.Progress
	if input.Progress != nil {
		cp := game.CloneProgress(*input.Progress)
		progCp = &cp
	}
	return protocol.FarmFrame{
		Seq:      seq,
		View:     view,
		Progress: progCp,
		Effects:  effects,
	}
}

// EmptySliceBundle projects an empty protocol.SliceBundle at seq.
func EmptySliceBundle(seq int64) protocol.SliceBundle {
	live := &LiveSnapshot{}
	inboxIn := DefaultInboxInput()
	return protocol.SliceBundle{
		Seq:      seq,
		Board:    ProjectBoard(&BoardInput{}, live, seq),
		Sessions: ProjectSessions(&SessionInput{}, live, seq),
		Collab:   ProjectCollab(&CollabInput{}, seq),
		Inbox:    ProjectInbox(&inboxIn, live, seq),
		Ops:      ProjectOps(&OpsInput{}, seq),
		Farm:     ProjectFarm(&FarmInput{}, live, seq),
	}
}
