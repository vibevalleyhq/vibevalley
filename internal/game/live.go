package game

import (
	"cmp"
	"slices"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// ProjectLiveFarm replaces only the scene on a fresh ledger snapshot. Both
// inputs are immutable StateFeed slices. A missing slice contributes no rows.
func ProjectLiveFarm(view *protocol.FarmView, board *protocol.BoardSlice, sessions *protocol.SessionsSlice) {
	var issues []protocol.Issue
	var roster []protocol.SessionView
	if board != nil {
		issues = board.Issues
	}
	if sessions != nil {
		roster = sessions.Sessions
	}
	open := make(map[protocol.IssueId]*protocol.Issue, len(issues))
	assigned := make(map[protocol.SessionId]protocol.IssueId)
	for i := range issues {
		issue := &issues[i]
		if issue.Id == "" || open[issue.Id] != nil || issue.Status.IsClosed() ||
			issue.Stage.State == protocol.IssueStageKindDone || issue.Stage.State == protocol.IssueStageKindCanceled {
			continue
		}
		open[issue.Id] = issue
		workers := issue.Sessions
		if len(workers) == 0 {
			workers = issue.WorkerSessions()
		}
		for _, id := range workers {
			if prior, seen := assigned[id]; seen && prior != issue.Id {
				assigned[id] = "" // ambiguous history cannot identify a current assignment
			} else {
				assigned[id] = issue.Id
			}
		}
	}
	view.OpenIssues = len(open)
	view.Workers = nil
	active := make(map[protocol.IssueId]bool)
	for i := range roster {
		s := &roster[i]
		id := assigned[s.Id]
		// An explicit subject wins over assignments, even if it just closed.
		if subject, ok := s.IssueId(); ok {
			id = subject
		} else if s.Issue != nil {
			id = *s.Issue
		}
		if open[id] == nil {
			id = ""
		}
		if worker, ok := liveWorker(s, id); ok {
			view.Workers = append(view.Workers, worker)
			active[worker.IssueId] = true
		}
	}
	view.Plots = livePlots(open, active)
	slices.SortFunc(view.Workers, func(a, b protocol.FarmWorker) int {
		_, aShown := view.Plots[a.IssueId]
		_, bShown := view.Plots[b.IssueId]
		if aShown != bShown {
			if aShown {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.SessionId, b.SessionId)
	})
}

func livePlots(open map[protocol.IssueId]*protocol.Issue, active map[protocol.IssueId]bool) map[string]protocol.PlotView {
	// A sessions-only update can precede the board stage change. Promote the
	// occupied plot without changing what the board reports for that issue.
	rank := func(issue *protocol.Issue) int {
		switch issue.Stage.State {
		case protocol.IssueStageKindAsking:
			return 0
		case protocol.IssueStageKindStuck:
			return 1
		case protocol.IssueStageKindWorking:
			return 2
		case protocol.IssueStageKindReviewing:
			return 3
		}
		if active[issue.Id] {
			return 2
		}
		if issue.Stage.State == protocol.IssueStageKindQueued {
			return 4
		}
		return 5
	}
	compare := func(a, b *protocol.Issue) int {
		return cmp.Or(
			cmp.Compare(rank(a), rank(b)),
			cmp.Compare(slices.Index(protocol.AllPriorities, a.Priority), slices.Index(protocol.AllPriorities, b.Priority)),
			cmp.Compare(b.Number, a.Number), cmp.Compare(a.Id, b.Id),
		)
	}
	var beds [MaxFarmStations]*protocol.Issue
	selected := beds[:0]
	for _, issue := range open {
		// Sort only the visible window, even for a large backlog.
		at, _ := slices.BinarySearchFunc(selected, issue, compare)
		if at == len(beds) {
			continue
		}
		selected = selected[:min(len(selected)+1, len(beds))]
		copy(selected[at+1:], selected[at:])
		selected[at] = issue
	}
	plots := make(map[string]protocol.PlotView, len(selected))
	for _, issue := range selected {
		crop := protocol.CropLeafy
		switch issue.Stage.State {
		case protocol.IssueStageKindDraft:
			crop = protocol.CropSeeded
		case protocol.IssueStageKindQueued:
			crop = protocol.CropSprout
		case protocol.IssueStageKindStuck:
			crop = protocol.CropWithered
		}
		plot := issuePlot(issue, crop, issue.Id, false)
		plot.Number, plot.Title, plot.Stage = issue.Number, issue.Title, issue.Stage.State
		plots[issue.Id] = plot
	}
	return plots
}

func liveWorker(s *protocol.SessionView, id protocol.IssueId) (protocol.FarmWorker, bool) {
	if s.Id == "" || s.Phase.Tag != protocol.PhaseKindWorking || s.Phase.Working == nil || s.IsReadonlyIssueHelper() {
		return protocol.FarmWorker{}, false
	}
	// Channel and user session names can include private titles or
	// prompts. Use the runtime only and never publish tool arguments.
	name := s.Runtime
	switch s.Controller {
	case protocol.SessionControllerIssueBoard:
		name = cmp.Or(s.Name, s.Runtime)
	case protocol.SessionControllerUser:
		if id == "" || s.Policy.PermissionMode == protocol.SessionPermissionModeReadOnly {
			return protocol.FarmWorker{}, false
		}
	case protocol.SessionControllerChannel:
		id = ""
	default:
		return protocol.FarmWorker{}, false
	}
	action := s.Phase.Working.Doing.Action
	if s.Phase.Working.QuietSince != nil || s.Phase.Working.Retry != nil {
		action = protocol.SessionActionWait
	}
	return protocol.FarmWorker{
		SessionId: s.Id, IssueId: id, Name: name, Action: cmp.Or(action, protocol.SessionActionNone),
	}, true
}
