package sessions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/state"
	coretraj "vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	defaultRecentRuns int64 = 5
	defaultRPCTimeout       = 15 * time.Second
)

func (pg *Page) ensureSessionLoaded(s *state.App, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	evSt := pg.EventPages[sid]
	needEvents := evSt == nil || evSt.Status.CanAutoFetch()
	needApprovals := pg.ApprovalsStatus[sid].CanAutoFetch()

	if needEvents {
		pg.loadSessionEventsRPC(s, sid, false)
	}
	if needApprovals {
		pg.loadSessionApprovalsRPC(s, sid)
	}
}

func (pg *Page) loadSessionEventsRPC(s *state.App, sid string, older bool) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	var beforeSeq *int64
	st := pg.EventPages[sid]
	if st == nil {
		st = &sessionEventsState{}
		pg.EventPages[sid] = st
	}
	if older {
		if st.Status.Busy() || !st.HasMore || st.OldestSeq == nil {
			return
		}
		if !st.Status.BeginLoad() {
			return
		}
		v := *st.OldestSeq
		beforeSeq = &v
	} else {
		if !st.Status.BeginLoad() {
			return
		}
	}

	recent := defaultRecentRuns
	req := protocol.SessionEventListInput{
		Id:         sid,
		BeforeSeq:  beforeSeq,
		RecentRuns: &recent,
	}
	pg.callRPC(s, "events-"+sid, defaultRPCTimeout, protocol.OpSessionEventList, req, func(page protocol.SessionEventPage, err error) {
		cur := pg.EventPages[sid]
		if cur == nil {
			cur = &sessionEventsState{}
			pg.EventPages[sid] = cur
		}
		if err == nil {
			merged := page.Events
			if older && len(cur.Events) > 0 {
				merged = mergeSessionEvents(page.Events, cur.Events)
			}
			cur.Events = merged
			cur.HasMore = page.HasMore
			cur.OldestSeq = page.OldestSeq
			if cur.OldestSeq == nil && len(merged) > 0 {
				oldest := merged[0].Seq
				cur.OldestSeq = &oldest
			}
			cur.Projection = coretraj.ProjectTrajectory(merged, time.Now().UnixMilli())
			cur.Status.Succeed("")
		} else {
			cur.Status.Fail(err.Error())
		}
		s.Bump()
	})
}

func mergeSessionEvents(older, newer []protocol.SessionEvent) []protocol.SessionEvent {
	seen := make(map[int64]struct{}, len(older)+len(newer))
	out := make([]protocol.SessionEvent, 0, len(older)+len(newer))
	for _, ev := range older {
		if _, ok := seen[ev.Seq]; ok {
			continue
		}
		seen[ev.Seq] = struct{}{}
		out = append(out, ev)
	}
	for _, ev := range newer {
		if _, ok := seen[ev.Seq]; ok {
			continue
		}
		seen[ev.Seq] = struct{}{}
		out = append(out, ev)
	}
	slices.SortFunc(out, func(a, b protocol.SessionEvent) int {
		if a.Seq < b.Seq {
			return -1
		}
		if a.Seq > b.Seq {
			return 1
		}
		return 0
	})
	return out
}

func (pg *Page) loadSessionApprovalsRPC(s *state.App, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if pg.ApprovalsStatus == nil {
		pg.ApprovalsStatus = map[string]state.AsyncStatus{}
	}
	st := pg.ApprovalsStatus[sid]
	if !st.BeginLoad() {
		return
	}
	pg.ApprovalsStatus[sid] = st

	idCopy := sid
	req := protocol.SessionApprovalListInput{Id: &idCopy}
	pg.callRPC(s, "approvals-"+sid, defaultRPCTimeout, protocol.OpSessionApprovalList, req, func(list []protocol.SessionApproval, err error) {
		if pg.ApprovalsStatus == nil {
			pg.ApprovalsStatus = map[string]state.AsyncStatus{}
		}
		cur := pg.ApprovalsStatus[sid]
		if err == nil {
			pg.Approvals[sid] = list
			cur.Succeed("")
		} else {
			cur.Fail(err.Error())
		}
		pg.ApprovalsStatus[sid] = cur
		s.Bump()
	})
}

func (pg *Page) resolveSessionApprovalRPC(s *state.App, sid string, appr protocol.SessionApproval, approved bool) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	key := sid + ":" + appr.ToolCallId
	if pg.ResolvingApproval[key] {
		return
	}
	pg.ResolvingApproval[key] = true
	s.Bump()

	req := protocol.SessionApprovalResolveInput{
		Id:         sid,
		TaskId:     appr.TaskId,
		ToolCallId: appr.ToolCallId,
		Approved:   approved,
	}
	pg.callRPCVoid(s, "approval-resolve-"+appr.ToolCallId, defaultRPCTimeout, protocol.OpSessionApprovalResolve, req, func(err error) {
		delete(pg.ResolvingApproval, key)
		if err == nil {
			cur := pg.Approvals[sid]
			next := make([]protocol.SessionApproval, 0, len(cur))
			for _, item := range cur {
				if item.ToolCallId != appr.ToolCallId {
					next = append(next, item)
				}
			}
			pg.Approvals[sid] = next
		}
		if err != nil {
			s.NotifyError("Approval failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) stopSessionRPC(s *state.App, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if pg.StopBusy[sid] {
		return
	}
	pg.StopBusy[sid] = true
	s.Bump()

	pg.callRPCVoid(s, "stop-"+sid, defaultRPCTimeout, protocol.OpSessionStop, protocol.SessionStopInput{Id: sid}, func(err error) {
		delete(pg.StopBusy, sid)
		if err != nil {
			s.NotifyError("Stop session failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) compactSessionRPC(s *state.App, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if pg.CompactBusy[sid] {
		return
	}
	pg.CompactBusy[sid] = true
	s.Bump()

	pg.callRPC(s, "compact-"+sid, 30*time.Second, protocol.OpSessionCompact, protocol.SessionCompactInput{Id: sid}, func(res protocol.SessionCompactResult, err error) {
		delete(pg.CompactBusy, sid)
		if err == nil {
			r := res
			pg.CompactResult[sid] = &r
		}
		if err != nil {
			s.NotifyError("Compact context failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) rerunSessionRPC(s *state.App, sid string, target biztrajectory.RerunTarget, label, note string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if pg.RerunBusy[sid] {
		return
	}
	pg.RerunBusy[sid] = true
	s.Bump()

	text := strings.TrimSpace(note)
	if text == "" {
		if label != "" {
			text = fmt.Sprintf("Rerun with %s (%s:%s)", label, target.Kind, target.ID)
		} else {
			text = fmt.Sprintf("Rerun (%s:%s)", target.Kind, target.ID)
		}
	}
	req := protocol.SessionSendInput{
		Id:   sid,
		Text: text,
	}
	pg.callRPC(s, "rerun-"+sid, defaultRPCTimeout, protocol.OpSessionSend, req, func(_ protocol.Session, err error) {
		delete(pg.RerunBusy, sid)
		if err != nil {
			s.NotifyError("Rerun failed", err)
		} else if pg.RerunOpen != nil {
			pg.RerunOpen.Set(false)
			if pg.RerunNote != nil {
				pg.RerunNote.Set("")
			}
		}
		s.Bump()
	})
}

func (pg *Page) markWrongSessionRPC(s *state.App, sid string, req protocol.SessionEvalRequest) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if req.Id == nil || *req.Id == "" {
		idCopy := sid
		req.Id = &idCopy
	}
	if pg.EvalBusy[sid] {
		return
	}
	pg.EvalBusy[sid] = true
	s.Bump()

	pg.callRPC(s, "eval-"+sid, defaultRPCTimeout, protocol.OpSessionEvalCreate, req, func(_ protocol.SessionEval, err error) {
		delete(pg.EvalBusy, sid)
		if err != nil {
			s.NotifyError("Save eval failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) loadChildTranscriptRPC(s *state.App, sid, threadID string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" || threadID == "" {
		return
	}
	key := sid + ":" + threadID
	if pg.ChildTranscripts == nil {
		pg.ChildTranscripts = map[string]*childTranscriptState{}
	}
	st := pg.ChildTranscripts[key]
	if st != nil && st.Status.Phase != state.AsyncIdle {
		return
	}
	st = &childTranscriptState{}
	st.Status.BeginLoad()
	pg.ChildTranscripts[key] = st
	s.Bump()

	req := protocol.SessionChildTranscriptInput{
		Id:             sid,
		ConversationId: threadID,
	}
	pg.callRPC(s, "child-"+threadID, defaultRPCTimeout, protocol.OpSessionChildTranscript, req, func(tr protocol.SessionChildTranscript, err error) {
		cur := pg.ChildTranscripts[key]
		if cur == nil {
			cur = &childTranscriptState{}
			pg.ChildTranscripts[key] = cur
		}
		if err != nil {
			cur.Status.Fail(err.Error())
		} else {
			cur.Steps = tr.Steps
			cur.Status.Succeed("")
		}
		s.Bump()
	})
}

func childStepsToEvents(steps []protocol.SessionChildStep) []protocol.SessionEvent {
	out := make([]protocol.SessionEvent, 0, len(steps))
	baseTime := time.Now().UnixMilli()
	for i, st := range steps {
		seq := st.StepIndex
		if seq <= 0 {
			seq = int64(i + 1)
		}
		ev := protocol.SessionEvent{
			Seq:  seq,
			Time: baseTime + int64(i*100),
		}
		switch {
		case st.Error != nil && strings.TrimSpace(*st.Error) != "":
			ev.Type = protocol.SessionEventTypeRunError
			ev.Text = *st.Error
		case len(st.ToolCalls) > 0:
			ev.Type = protocol.SessionEventTypeToolCall
			name := st.ToolCalls[0].Name
			ev.Tool = &name
			ev.Input = st.ToolCalls[0].Args
			okVal := true
			ev.Ok = &okVal
			if st.Content != nil {
				ev.Output = st.Content
			}
		case st.Thinking != nil && strings.TrimSpace(*st.Thinking) != "":
			ev.Type = protocol.SessionEventTypeAssistantThinking
			ev.Text = *st.Thinking
		case st.Source == "user":
			ev.Type = protocol.SessionEventTypeUserMessage
			if st.Content != nil {
				ev.Text = *st.Content
			}
		default:
			ev.Type = protocol.SessionEventTypeAssistantMessage
			if st.Content != nil {
				ev.Text = *st.Content
			} else {
				ev.Text = string(st.Kind)
			}
		}
		if st.InputTokens != nil || st.OutputTokens != nil {
			tok := &protocol.EventTokens{}
			if st.InputTokens != nil {
				tok.Input = *st.InputTokens
			}
			if st.CacheReadTokens != nil {
				tok.CacheRead = *st.CacheReadTokens
			}
			if st.OutputTokens != nil {
				tok.Output = *st.OutputTokens
			}
			ev.Tokens = tok
		}
		out = append(out, ev)
	}
	return out
}
