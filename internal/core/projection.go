package core

import (
	"slices"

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

// BoardSliceOf builds a BoardSlice from SpaceState at seq.
func BoardSliceOf(state *protocol.SpaceState, seq int64) protocol.BoardSlice {
	var channels []protocol.Channel
	if state.Chat != nil {
		channels = state.Chat.Channels
	}
	issues := make([]protocol.Issue, len(state.Issues))
	for i := range state.Issues {
		issues[i] = cloneIssue(state.Issues[i])
	}
	var commits *protocol.CommitCount
	if state.Commits != nil {
		cp := cloneCommitCount(*state.Commits)
		commits = &cp
	}
	return protocol.BoardSlice{
		Seq:          seq,
		Issues:       issues,
		BoardSummary: BoardSummaryOf(state.Issues, state.Sessions, channels, nil),
		Commits:      commits,
		RepoHealth:   []protocol.RepoHealth{},
	}
}

// SessionsSliceOf builds a SessionsSlice from SpaceState at seq.
func SessionsSliceOf(state *protocol.SpaceState, seq int64) protocol.SessionsSlice {
	sIssues := sessionIssuesMap(state.Issues)
	views := make([]protocol.SessionView, len(state.Sessions))
	for i := range state.Sessions {
		h := state.Sessions[i]
		views[i] = SessionViewOf(h, sIssues[h.Id])
	}
	machines := make([]protocol.Machine, len(state.Machines))
	for i := range state.Machines {
		machines[i] = cloneMachine(state.Machines[i])
	}
	return protocol.SessionsSlice{
		Seq:      seq,
		Sessions: views,
		Machines: machines,
	}
}

// CollabSliceOf builds a CollabSlice from SpaceState at seq.
func CollabSliceOf(state *protocol.SpaceState, seq int64) protocol.CollabSlice {
	var chat *protocol.Chat
	if state.Chat != nil {
		cp := cloneChat(*state.Chat)
		SortChannelsForSidebar(cp.Channels)
		chat = &cp
	}
	connectors := make([]protocol.ConnectorStatus, len(state.Connectors))
	copy(connectors, state.Connectors)
	return protocol.CollabSlice{
		Seq:            seq,
		ChannelSummary: ChannelSummaryOf(chat),
		Chat:           chat,
		Connectors:     connectors,
	}
}

// InboxSliceOf builds an InboxSlice from SpaceState at seq.
func InboxSliceOf(state *protocol.SpaceState, seq int64) protocol.InboxSlice {
	return protocol.InboxSlice{
		Seq:        seq,
		Items:      inboxOfState(state),
		Call:       state.Call,
		CallReason: state.CallReason,
	}
}

// OpsSliceOf builds an OpsSlice from SpaceState at seq.
func OpsSliceOf(state *protocol.SpaceState, seq int64) protocol.OpsSlice {
	crons := make([]protocol.CronView, len(state.Crons))
	for i := range state.Crons {
		crons[i] = CronViewOf(state.Crons[i])
	}
	var media *[]protocol.MediaJob
	var mediaSlice []protocol.MediaJob
	if state.Media != nil {
		cp := make([]protocol.MediaJob, len(*state.Media))
		copy(cp, *state.Media)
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

// FarmFrameOf builds a FarmFrame from SpaceState + effects at seq.
func FarmFrameOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.FarmFrame {
	var progress *protocol.Progress
	if state.Progress != nil {
		cp := game.CloneProgress(*state.Progress)
		progress = &cp
	}
	eff := make([]protocol.GameEffect, len(effects))
	copy(eff, effects)
	return protocol.FarmFrame{
		Seq:      seq,
		View:     game.ViewOfState(state),
		Progress: progress,
		Effects:  eff,
	}
}

// SliceBundleOf builds all 6 slices into a single SliceBundle at seq.
func SliceBundleOf(state *protocol.SpaceState, effects []protocol.GameEffect, seq int64) protocol.SliceBundle {
	return protocol.SliceBundle{
		Seq:      seq,
		Board:    BoardSliceOf(state, seq),
		Sessions: SessionsSliceOf(state, seq),
		Collab:   CollabSliceOf(state, seq),
		Inbox:    InboxSliceOf(state, seq),
		Ops:      OpsSliceOf(state, seq),
		Farm:     FarmFrameOf(state, effects, seq),
	}
}

func doingViewOf(d protocol.Doing) protocol.DoingView {
	return protocol.DoingView{
		Action:     d.Action,
		Label:      d.Label,
		ActionText: sharedActionText(string(d.Action)),
	}
}

// SessionViewOf constructs the frame-ready SessionView for a Session and its linked Issue.
func SessionViewOf(h protocol.Session, issue *protocol.Issue) protocol.SessionView {
	var conflict *protocol.Conflict
	if issue != nil {
		conflict = issue.Conflict
	}
	var pv protocol.PhaseView
	switch h.Phase.Tag {
	case protocol.PhaseKindWorking:
		if h.Phase.Working != nil {
			var retryCp *protocol.Retry
			if h.Phase.Working.Retry != nil {
				cp := *h.Phase.Working.Retry
				retryCp = &cp
			}
			pv = protocol.PhaseView{
				Tag: protocol.PhaseKindWorking,
				Working: &protocol.PhaseWorkingView{
					Since:      h.Phase.Working.Since,
					QuietSince: clonePtr(h.Phase.Working.QuietSince),
					Retry:      retryCp,
					Doing:      doingViewOf(h.Phase.Working.Doing),
				},
			}
		}
	case protocol.PhaseKindDone:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindDone, Done: &protocol.PhaseDone{}}
	case protocol.PhaseKindFailed:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindFailed, Failed: &protocol.PhaseFailed{}}
	case protocol.PhaseKindResting:
		pv = protocol.PhaseView{Tag: protocol.PhaseKindResting, Resting: &protocol.PhaseResting{}}
	case protocol.PhaseKindClosed:
		var closedCp *protocol.PhaseClosed
		if h.Phase.Closed != nil {
			cp := *h.Phase.Closed
			closedCp = &cp
		}
		pv = protocol.PhaseView{Tag: protocol.PhaseKindClosed, Closed: closedCp}
	}

	var issueId *protocol.IssueId
	if issue != nil {
		id := issue.Id
		issueId = &id
	} else if id, ok := h.IssueId(); ok {
		issueId = &id
	}
	var channelId *string
	if ch, ok := h.ChannelId(); ok {
		channelId = &ch
	}
	var repoName *string
	if r, ok := h.RepoName(); ok {
		repoName = &r
	}
	var toolConns *[]protocol.ToolConnection
	if h.ToolConnections != nil {
		cp := make([]protocol.ToolConnection, len(*h.ToolConnections))
		copy(cp, *h.ToolConnections)
		toolConns = &cp
	}
	bindings := make([]protocol.ContextRef, len(h.Bindings))
	copy(bindings, h.Bindings)

	var lastRun *protocol.LastRun
	if h.LastRun != nil {
		cp := cloneLastRun(*h.LastRun)
		lastRun = &cp
	}
	var spent *protocol.Spent
	if h.Spent != nil {
		cp := *h.Spent
		spent = &cp
	}

	return protocol.SessionView{
		Id:              h.Id,
		Controller:      h.Controller,
		Role:            clonePtr(h.Role),
		Subject:         clonePtr(h.Subject),
		Mode:            clonePtr(h.Mode),
		Name:            h.Name,
		Profile:         clonePtr(h.Profile),
		Runtime:         h.Runtime,
		Brief:           h.Brief,
		Cwd:             clonePtr(h.Cwd),
		Policy:          cloneExecutionPolicy(h.Policy),
		Bindings:        bindings,
		HiredAt:         h.HiredAt,
		Runs:            h.Runs,
		Phase:           pv,
		LastRun:         lastRun,
		Spent:           spent,
		Subagents:       cloneSessionSubagents(h.Subagents),
		ToolConnections: toolConns,
		Telemetry:       SettledSessionTelemetry(h),
		Machine:         clonePtr(h.Machine),
		PhaseText:       phaseWords(h, conflict),
		Issue:           issueId,
		Channel:         channelId,
		Repo:            repoName,
		Orchestrator:    h.IsOrchestrator(),
		FreeUser:        h.IsFreeUser(),
	}
}

// CronViewOf formats a Cron with its human-readable whenText and nextText.
func CronViewOf(c protocol.Cron) protocol.CronView {
	whenText := WhenText(c.When, c.Tz)
	nextText := NextText(c)
	return protocol.CronView{
		Id:       c.Id,
		Name:     c.Name,
		Text:     c.Text,
		Channel:  c.Channel,
		Agent:    clonePtr(c.Agent),
		Repo:     clonePtr(c.Repo),
		When:     cloneCronWhen(c.When),
		Tz:       c.Tz,
		Enabled:  c.Enabled,
		Created:  c.Created,
		LastRun:  clonePtr(c.LastRun),
		By:       c.By,
		Pending:  c.Pending,
		WhenText: whenText,
		NextText: nextText,
	}
}

func isActiveMediaPhase(phase protocol.MediaPhase) bool {
	switch phase {
	case protocol.MediaPhaseQueued, protocol.MediaPhaseGenerating, protocol.MediaPhaseDownloading:
		return true
	default:
		return false
	}
}

// MediaSummaryOf counts active file-producing media jobs (excluding understanding jobs).
func MediaSummaryOf(media []protocol.MediaJob) protocol.MediaSummary {
	activeIds := []string{}
	for _, job := range media {
		switch {
		case job.Image != nil:
			if isActiveMediaPhase(job.Image.Phase) {
				activeIds = append(activeIds, job.Image.Id)
			}
		case job.Speech != nil:
			if isActiveMediaPhase(job.Speech.Phase) {
				activeIds = append(activeIds, job.Speech.Id)
			}
		case job.Audio != nil:
			if isActiveMediaPhase(job.Audio.Phase) {
				activeIds = append(activeIds, job.Audio.Id)
			}
		case job.Understanding != nil:
			// Understanding jobs produce no file; excluded.
		}
	}
	return protocol.MediaSummary{
		ActiveCount: int64(len(activeIds)),
		ActiveIds:   activeIds,
	}
}

func BlockedIssues(issue protocol.Issue, issues []protocol.Issue) []protocol.IssueId {
	settled := make(map[string]bool)
	for _, t := range issues {
		if t.Status.IsClosed() {
			settled[t.Id] = true
		}
	}
	out := make([]protocol.IssueId, 0)
	for _, id := range issue.BlockedBy {
		if !settled[id] {
			out = append(out, id)
		}
	}
	return out
}

func issueMovesEqual(a, b []protocol.IssueMoveOption) bool {
	return slices.Equal(a, b)
}

func issueStageEqual(a, b protocol.IssueStage) bool {
	if a.State != b.State || !ptrEqual(a.Since, b.Since) {
		return false
	}
	if (a.Stuck == nil) != (b.Stuck == nil) || (a.Stuck != nil && *a.Stuck != *b.Stuck) {
		return false
	}
	if (a.Lead == nil) != (b.Lead == nil) || (a.Lead != nil && *a.Lead != *b.Lead) {
		return false
	}
	if (a.Prompt == nil) != (b.Prompt == nil) || (a.Prompt != nil && *a.Prompt != *b.Prompt) {
		return false
	}
	if len(a.Acts) != len(b.Acts) {
		return false
	}
	for i := range a.Acts {
		aa, ba := a.Acts[i], b.Acts[i]
		if aa.Does != ba.Does || aa.Act != ba.Act {
			return false
		}
		if (aa.Status == nil) != (ba.Status == nil) || (aa.Status != nil && *aa.Status != *ba.Status) {
			return false
		}
		if (aa.Words == nil) != (ba.Words == nil) || (aa.Words != nil && *aa.Words != *ba.Words) {
			return false
		}
	}
	return true
}

// SharedProjectionContext holds overlaid sessions and derived issues reused across
// Board and Sessions projections within a single StateFeed flush batch.
type SharedProjectionContext struct {
	OverlaidSessions []protocol.Session
	DerivedIssues    []protocol.Issue
}

// PrepareSharedContext builds a SharedProjectionContext once for a flush batch without mutating inputs.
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

// PrepareSharedContextOwned builds a SharedProjectionContext taking ownership of freshly-loaded
// rawIssues and rawSessions slices. It mutates rawIssues in place (retain + sort + derive statuses)
// and only clones sessions that have an active LiveSessionOverlay, avoiding 2x-3x redundant deep
// cloning across multi-slice StateFeed flushes.
func PrepareSharedContextOwned(rawIssues []protocol.Issue, rawSessions []protocol.Session, live *LiveSnapshot) SharedProjectionContext {
	var liveSessions map[protocol.SessionId]LiveSessionOverlay
	if live != nil {
		liveSessions = live.Sessions
	}
	sessions := rawSessions
	if len(liveSessions) > 0 {
		for i := range sessions {
			if ov, ok := liveSessions[sessions[i].Id]; ok {
				sessions[i] = overlaySession(sessions[i], ov)
			}
		}
	}
	retainRecentClosedAndSort(&rawIssues)
	applyIssueStatuses(rawIssues, sessions)
	return SharedProjectionContext{
		OverlaidSessions: sessions,
		DerivedIssues:    rawIssues,
	}
}

// ProjectBoardSharedOwned projects BoardSlice taking ownership of shared.DerivedIssues
// without performing a second deep-clone pass over every issue.
func ProjectBoardSharedOwned(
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
	issues := shared.DerivedIssues
	if issues == nil {
		issues = []protocol.Issue{}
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

// ProjectLiveSessionView projects a persisted protocol.Session into a SessionsSlice SessionView
// for the live StateFeed Projector.
//
// Unlike SessionViewOf (which derives Issue/Repo/Telemetry from an in-memory SpaceState reducer
// and localized phaseWords/sharedActionText for golden fixtures), ProjectLiveSessionView preserves
// raw wire PhaseText/ActionText tags, verbatim Telemetry, non-nil Bindings, and full multi-repository
// and ProjectId bindings directly from the session row.
func ProjectLiveSessionView(s protocol.Session) protocol.SessionView {
	pv := protocol.PhaseView{Tag: s.Phase.Tag}
	switch s.Phase.Tag {
	case protocol.PhaseKindWorking:
		if s.Phase.Working != nil {
			pv.Working = &protocol.PhaseWorkingView{
				Since:      s.Phase.Working.Since,
				QuietSince: s.Phase.Working.QuietSince,
				Retry:      s.Phase.Working.Retry,
				Doing: protocol.DoingView{
					Action:     s.Phase.Working.Doing.Action,
					Label:      s.Phase.Working.Doing.Label,
					ActionText: string(s.Phase.Working.Doing.Action),
				},
			}
		}
	case protocol.PhaseKindDone:
		pv.Done = &protocol.PhaseDone{}
	case protocol.PhaseKindFailed:
		pv.Failed = &protocol.PhaseFailed{}
	case protocol.PhaseKindClosed:
		pv.Closed = s.Phase.Closed
	default:
		pv.Tag = protocol.PhaseKindResting
		pv.Resting = &protocol.PhaseResting{}
	}
	v := protocol.SessionView{
		Id:              s.Id,
		Controller:      s.Controller,
		Role:            s.Role,
		Subject:         s.Subject,
		Mode:            s.Mode,
		Name:            s.Name,
		Profile:         s.Profile,
		Runtime:         s.Runtime,
		Brief:           s.Brief,
		Cwd:             s.Cwd,
		Policy:          s.Policy,
		Bindings:        protocol.NonNilSlice(s.Bindings),
		HiredAt:         s.HiredAt,
		Runs:            s.Runs,
		LastRun:         s.LastRun,
		Spent:           s.Spent,
		Subagents:       s.Subagents,
		ToolConnections: s.ToolConnections,
		Telemetry:       s.Telemetry,
		Machine:         s.Machine,
		Phase:           pv,
		PhaseText:       string(pv.Tag),
		FreeUser:        s.Controller == protocol.SessionControllerUser,
	}
	if pid, ok := s.ProjectId(); ok {
		v.ProjectId = &pid
	}
	if repos := s.Repositories(); len(repos) > 0 {
		v.Repositories = repos
		r0 := repos[0]
		v.Repo = &r0
	}
	if s.Subject != nil {
		switch s.Subject.Kind {
		case protocol.SessionSubjectKindIssue:
			id := s.Subject.Id
			v.Issue = &id
		case protocol.SessionSubjectKindChannel:
			id := s.Subject.Id
			v.Channel = &id
		case protocol.SessionSubjectKindWorkspace:
			if r := s.Subject.Repo; r != "" && v.Repo == nil {
				v.Repo = &r
			}
		case protocol.SessionSubjectKindProject:
			if id := s.Subject.Id; id != "" {
				v.ProjectId = &id
			}
		case protocol.SessionSubjectKindOrchestrator:
			v.Orchestrator = true
		}
	}
	return v
}

// ProjectLiveSessionViews projects a slice of persisted sessions in order for SessionsSlice.
func ProjectLiveSessionViews(sessions []protocol.Session) []protocol.SessionView {
	views := make([]protocol.SessionView, len(sessions))
	for i, s := range sessions {
		views[i] = ProjectLiveSessionView(s)
	}
	return views
}

// ProjectOpsMediaSummary computes the online OpsSlice active media summary in input order.
//
// Unlike MediaSummaryOf (used by SpaceState golden reducers, which excludes understanding jobs),
// ProjectOpsMediaSummary counts queued/generating/downloading file jobs AND queued/authorized/uploading/generating
// understanding jobs as active in-flight operations.
func ProjectOpsMediaSummary(jobs []protocol.MediaJob) protocol.MediaSummary {
	activeIDs := make([]string, 0)
	for _, j := range jobs {
		id, phase := liveMediaJobIDAndPhase(j)
		if isLiveOpsMediaPhaseActive(phase) {
			activeIDs = append(activeIDs, id)
		}
	}
	return protocol.MediaSummary{
		ActiveCount: int64(len(activeIDs)),
		ActiveIds:   activeIDs,
	}
}

func liveMediaJobIDAndPhase(j protocol.MediaJob) (id, phase string) {
	switch {
	case j.Image != nil:
		return j.Image.Id, string(j.Image.Phase)
	case j.Understanding != nil:
		return j.Understanding.Id, string(j.Understanding.Phase)
	case j.Speech != nil:
		return j.Speech.Id, string(j.Speech.Phase)
	case j.Audio != nil:
		return j.Audio.Id, string(j.Audio.Phase)
	default:
		return "", ""
	}
}

func isLiveOpsMediaPhaseActive(phase string) bool {
	switch phase {
	case string(protocol.MediaPhaseQueued),
		string(protocol.MediaPhaseGenerating),
		string(protocol.MediaPhaseDownloading),
		string(protocol.MediaUnderstandingPhaseAuthorized),
		string(protocol.MediaUnderstandingPhaseUploading):
		return true
	default:
		return false
	}
}
