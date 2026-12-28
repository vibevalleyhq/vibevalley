package core

import (
	"vibevalley.dev/vibevalley/internal/protocol"
)

// BoardKeepClosedIssues is the maximum number of closed top-level issues retained in projections.
const BoardKeepClosedIssues = KeepClosedIssues

// SharedProjectionContext holds derived issues and sessions reused across
// Board and Sessions projections within a single StateFeed flush batch.
type SharedProjectionContext struct {
	Sessions      []protocol.Session
	DerivedIssues []protocol.Issue
}

// PrepareSharedContext builds a SharedProjectionContext taking ownership of freshly-loaded
// rawIssues and rawSessions slices. It mutates rawIssues in place (retain + sort + derive
// statuses) to avoid redundant deep cloning during StateFeed flushes.
func PrepareSharedContext(rawIssues []protocol.Issue, rawSessions []protocol.Session) SharedProjectionContext {
	retainRecentClosedAndSort(&rawIssues)
	applyIssueStatuses(rawIssues, rawSessions)
	return SharedProjectionContext{
		Sessions:      rawSessions,
		DerivedIssues: rawIssues,
	}
}

// DeriveIssues retains recent closed issues, sorts by IssueOrder, and derives
// status, refining, stage, and moves from sessions without mutating the input slice.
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

// ProjectBoard projects BoardSlice taking ownership of shared.DerivedIssues
// without performing a second deep-clone pass over every issue.
func ProjectBoard(
	shared *SharedProjectionContext,
	channels []protocol.Channel,
	commits *protocol.CommitCount,
	repos []RepoHealthInput,
	evaluatedAt *int64,
	seq int64,
) protocol.BoardSlice {
	summary := BoardSummaryOf(shared.DerivedIssues, shared.Sessions, channels, evaluatedAt)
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

// ProjectSessionView projects a persisted protocol.Session into a SessionsSlice SessionView.
// It preserves raw wire PhaseText/ActionText tags, verbatim Telemetry, non-nil Bindings,
// and full multi-repository and ProjectId bindings directly from the session row.
func ProjectSessionView(s protocol.Session) protocol.SessionView {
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
		Phase:            pv,
		PhaseText:        string(pv.Tag),
		PendingAction:    s.PendingAction,
		PendingRequestId: s.PendingRequestId,
		FreeUser:         s.Controller == protocol.SessionControllerUser,
		Archived:         s.Archived,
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
			if id := s.Subject.Id; id != "" && v.ProjectId == nil {
				v.ProjectId = &id
			}
		case protocol.SessionSubjectKindOrchestrator:
			v.Orchestrator = true
		}
	}
	return v
}

// ProjectSessionViews projects a slice of persisted sessions in order for SessionsSlice.
func ProjectSessionViews(sessions []protocol.Session) []protocol.SessionView {
	views := make([]protocol.SessionView, len(sessions))
	for i, s := range sessions {
		views[i] = ProjectSessionView(s)
	}
	return views
}

// CronViewOf projects a protocol.Cron into an OpsSlice CronView with localized
// WhenText and NextText (falling back to nowMS when neither LastRun nor Created is set).
func CronViewOf(c protocol.Cron, nowMS int64) protocol.CronView {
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
		WhenText: WhenText(c.When, c.Tz),
		NextText: CronNextText(c, nowMS),
	}
}

// ProjectOpsMediaSummary computes the online OpsSlice active media summary in input order.
// It counts queued/generating/downloading file jobs and queued/authorized/uploading/generating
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
