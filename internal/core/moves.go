package core

import "vibevalley.dev/vibevalley/internal/protocol"

type Move = protocol.IssueMove

type MoveRefusalKind string

const (
	MoveRefusalSame     MoveRefusalKind = "same"
	MoveRefusalDrafting MoveRefusalKind = "drafting"
)

type MoveRefusal struct {
	Why  MoveRefusalKind `json:"why"`
	Name string          `json:"name,omitempty"`
}

func (r MoveRefusal) Text() string {
	switch r.Why {
	case MoveRefusalSame:
		return T("server.issue.move.same")
	case MoveRefusalDrafting:
		return T("server.issue.move.drafting", PStr("name", r.Name))
	default:
		return string(r.Why)
	}
}

func (r MoveRefusal) Error() string { return r.Text() }

func StatusMove(issue *protocol.Issue, to protocol.IssueStatus) (Move, *MoveRefusal) {
	from := issue.Status
	if from == to {
		return "", &MoveRefusal{Why: MoveRefusalSame}
	}
	sent := issue.WasSent()
	if !sent {
		switch {
		case from == protocol.IssueStatusBacklog && to == protocol.IssueStatusTodo:
			if issue.Refining != nil {
				return "", &MoveRefusal{Why: MoveRefusalDrafting, Name: issue.Refining.Name}
			}
			return protocol.IssueMoveTrack, nil
		case from == protocol.IssueStatusTodo && to == protocol.IssueStatusBacklog:
			return protocol.IssueMoveUnqueue, nil
		case to == protocol.IssueStatusDone:
			return protocol.IssueMoveComplete, nil
		case to == protocol.IssueStatusCanceled:
			return protocol.IssueMoveDrop, nil
		case (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) && to == protocol.IssueStatusBacklog:
			return protocol.IssueMoveRevive, nil
		default:
			return protocol.IssueMoveTrack, nil
		}
	}
	switch {
	case from == protocol.IssueStatusBacklog && to == protocol.IssueStatusTodo:
		if issue.Refining != nil {
			return "", &MoveRefusal{Why: MoveRefusalDrafting, Name: issue.Refining.Name}
		}
		return protocol.IssueMoveTrack, nil
	case from == protocol.IssueStatusTodo && to == protocol.IssueStatusBacklog:
		return protocol.IssueMoveUnqueue, nil
	case (from == protocol.IssueStatusInProgress || from == protocol.IssueStatusInReview) && to == protocol.IssueStatusTodo:
		return protocol.IssueMoveRound, nil
	case (from == protocol.IssueStatusDone || from == protocol.IssueStatusCanceled) && to == protocol.IssueStatusTodo:
		return protocol.IssueMoveReopen, nil
	case to == protocol.IssueStatusDone:
		return protocol.IssueMoveComplete, nil
	case to == protocol.IssueStatusCanceled:
		return protocol.IssueMoveCancel, nil
	default:
		return protocol.IssueMoveTrack, nil
	}
}

func StatusMoves(issue *protocol.Issue) []protocol.IssueMoveOption {
	out := make([]protocol.IssueMoveOption, 0, len(protocol.AllIssueStatuses))
	for _, to := range protocol.AllIssueStatuses {
		if does, refusal := StatusMove(issue, to); refusal == nil {
			out = append(out, protocol.IssueMoveOption{To: to, Does: does})
		}
	}
	return out
}
