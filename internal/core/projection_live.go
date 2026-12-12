package core

import (
	"vibevalley.dev/vibevalley/internal/protocol"
)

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
