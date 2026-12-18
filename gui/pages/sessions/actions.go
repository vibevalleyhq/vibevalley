package sessions

import (
	"fmt"
	"slices"
	"strings"
	"time"

	biztrajectory "vibevalley.dev/vibevalley/gui/components/trajectory"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	coretraj "vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	defaultRecentRuns int64 = 5
	defaultRPCTimeout       = 15 * time.Second
)

func (pg *Page) ensureSessionLoaded(s *shell.Shell, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	pg.mu.Lock()
	evSt := pg.EventPages[sid]
	needEvents := evSt == nil || (!evSt.Loaded && !evSt.Loading)
	needApprovals := !pg.ApprovalsLoaded[sid] && !pg.ApprovalsLoading[sid]
	pg.mu.Unlock()

	if needEvents {
		pg.loadSessionEvents(s, sid, false)
	}
	if needApprovals {
		pg.loadSessionApprovals(s, sid)
	}
}

func (pg *Page) loadSessionEvents(s *shell.Shell, sid string, older bool) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	var beforeSeq *int64
	pg.mu.Lock()
	st := pg.EventPages[sid]
	if st == nil {
		st = &sessionEventsState{}
		pg.EventPages[sid] = st
	}
	if older {
		if st.LoadingMore || !st.HasMore || st.OldestSeq == nil {
			pg.mu.Unlock()
			return
		}
		st.LoadingMore = true
		v := *st.OldestSeq
		beforeSeq = &v
	} else {
		if st.Loading {
			pg.mu.Unlock()
			return
		}
		st.Loading = true
	}
	pg.mu.Unlock()

	recent := defaultRecentRuns
	req := protocol.SessionEventListInput{
		Id:         sid,
		BeforeSeq:  beforeSeq,
		RecentRuns: &recent,
	}
	shell.RequestServer(s, "session-events-"+sid, defaultRPCTimeout, protocol.EndpointSessionEventList, req, func(page protocol.SessionEventPage, err error) {
		pg.mu.Lock()
		cur := pg.EventPages[sid]
		if cur == nil {
			cur = &sessionEventsState{}
			pg.EventPages[sid] = cur
		}
		if older {
			cur.LoadingMore = false
		} else {
			cur.Loading = false
			cur.Loaded = true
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
		}
		pg.mu.Unlock()
		s.MarkDirty()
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

func (pg *Page) loadSessionApprovals(s *shell.Shell, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	pg.mu.Lock()
	if pg.ApprovalsLoading[sid] {
		pg.mu.Unlock()
		return
	}
	pg.ApprovalsLoading[sid] = true
	pg.mu.Unlock()

	idCopy := sid
	req := protocol.SessionApprovalListInput{Id: &idCopy}
	shell.RequestServer(s, "session-approvals-"+sid, defaultRPCTimeout, protocol.EndpointSessionApprovalList, req, func(list []protocol.SessionApproval, err error) {
		pg.mu.Lock()
		pg.ApprovalsLoading[sid] = false
		pg.ApprovalsLoaded[sid] = true
		if err == nil {
			pg.Approvals[sid] = list
		}
		pg.mu.Unlock()
		s.MarkDirty()
	})
}

func (pg *Page) runGuardedSessionOp(
	s *shell.Shell,
	busy map[string]bool,
	busyKey, taskName, op string,
	req any,
	errTitle string,
	onSuccessLocked func(),
	onSuccessUI func(),
) {
	if pg == nil || s == nil || s.Bridge == nil || busyKey == "" {
		return
	}
	pg.mu.Lock()
	if busy[busyKey] {
		pg.mu.Unlock()
		return
	}
	busy[busyKey] = true
	pg.mu.Unlock()
	s.MarkDirty()

	s.RunServerAction(taskName, defaultRPCTimeout, op, req, func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(busy, busyKey)
		if err == nil && onSuccessLocked != nil {
			onSuccessLocked()
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError(errTitle, err)
		} else if onSuccessUI != nil {
			onSuccessUI()
		}
		s.MarkDirty()
	})
}

func (pg *Page) resolveSessionApproval(s *shell.Shell, sid string, appr protocol.SessionApproval, approved bool) {
	if sid == "" {
		return
	}
	key := sid + ":" + appr.ToolCallId
	req := protocol.SessionApprovalResolveInput{
		Id:         sid,
		TaskId:     appr.TaskId,
		ToolCallId: appr.ToolCallId,
		Approved:   approved,
	}
	pg.runGuardedSessionOp(s, pg.ResolvingApproval, key, "session-approval-resolve-"+appr.ToolCallId,
		protocol.EndpointSessionApprovalResolve.Op(), req, "Approval failed",
		func() {
			cur := pg.Approvals[sid]
			next := make([]protocol.SessionApproval, 0, len(cur))
			for _, item := range cur {
				if item.ToolCallId != appr.ToolCallId {
					next = append(next, item)
				}
			}
			pg.Approvals[sid] = next
		}, nil)
}

func (pg *Page) stopSession(s *shell.Shell, sid string) {
	pg.runGuardedSessionOp(s, pg.StopBusy, sid, "session-stop-"+sid,
		protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sid},
		"Stop session failed", nil, nil)
}

func (pg *Page) compactSession(s *shell.Shell, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	pg.mu.Lock()
	if pg.CompactBusy[sid] {
		pg.mu.Unlock()
		return
	}
	pg.CompactBusy[sid] = true
	pg.mu.Unlock()
	s.MarkDirty()

	shell.RequestServer(s, "session-compact-"+sid, 30*time.Second, protocol.EndpointSessionCompact, protocol.SessionCompactInput{Id: sid}, func(res protocol.SessionCompactResult, err error) {
		pg.mu.Lock()
		delete(pg.CompactBusy, sid)
		if err == nil {
			r := res
			pg.CompactResult[sid] = &r
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Compact context failed", err)
		}
		s.MarkDirty()
	})
}

func (pg *Page) rerunSession(s *shell.Shell, sid string, target biztrajectory.RerunTarget, label, note string) {
	text := strings.TrimSpace(note)
	if text == "" {
		if label != "" {
			text = fmt.Sprintf("Rerun with %s (%s:%s)", label, target.Kind, target.ID)
		} else {
			text = fmt.Sprintf("Rerun (%s:%s)", target.Kind, target.ID)
		}
	}
	pg.runGuardedSessionOp(s, pg.RerunBusy, sid, "session-rerun-"+sid,
		protocol.EndpointSessionSend.Op(), protocol.SessionSendInput{Id: sid, Text: text},
		"Rerun failed", nil, func() {
			if pg.RerunOpen != nil {
				pg.RerunOpen.Set(false)
				if pg.RerunNote != nil {
					pg.RerunNote.Set("")
				}
			}
		})
}

func (pg *Page) markWrongSession(s *shell.Shell, sid string, req protocol.SessionEvalRequest) {
	if req.Id == nil || *req.Id == "" {
		idCopy := sid
		req.Id = &idCopy
	}
	pg.runGuardedSessionOp(s, pg.EvalBusy, sid, "session-eval-"+sid,
		protocol.EndpointSessionEvalCreate.Op(), req, "Save eval failed", nil, nil)
}

func (pg *Page) loadChildTranscript(s *shell.Shell, sid, threadID string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" || threadID == "" {
		return
	}
	key := sid + ":" + threadID
	pg.mu.Lock()
	st := pg.ChildTranscripts[key]
	if st != nil && (st.Loading || st.Loaded) {
		pg.mu.Unlock()
		return
	}
	st = &childTranscriptState{Loading: true}
	pg.ChildTranscripts[key] = st
	pg.mu.Unlock()
	s.MarkDirty()

	req := protocol.SessionChildTranscriptInput{
		Id:             sid,
		ConversationId: threadID,
	}
	shell.RequestServer(s, "session-child-"+threadID, defaultRPCTimeout, protocol.EndpointSessionChildTranscript, req, func(tr protocol.SessionChildTranscript, err error) {
		pg.mu.Lock()
		cur := pg.ChildTranscripts[key]
		if cur == nil {
			cur = &childTranscriptState{}
			pg.ChildTranscripts[key] = cur
		}
		cur.Loading = false
		cur.Loaded = true
		if err != nil {
			cur.Err = err.Error()
		} else {
			cur.Steps = tr.Steps
			cur.Err = ""
		}
		pg.mu.Unlock()
		s.MarkDirty()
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
