package sessions

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	biztrajectory "vibevalley.dev/vibevalley/gui/components/biz/trajectory"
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
		pg.loadSessionEventsRPC(s, sid, false)
	}
	if needApprovals {
		pg.loadSessionApprovalsRPC(s, sid)
	}
}

func (pg *Page) loadSessionEventsRPC(s *shell.Shell, sid string, older bool) {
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
	s.RunRPCAsync("session-events-"+sid, defaultRPCTimeout, protocol.EndpointSessionEventList.Op(), req, func(reply bridge.CallReply, err error) {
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
		if err == nil && len(reply.Payload) > 0 {
			var page protocol.SessionEventPage
			if uErr := json.Unmarshal(reply.Payload, &page); uErr == nil {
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
		}
		pg.mu.Unlock()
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

func (pg *Page) loadSessionApprovalsRPC(s *shell.Shell, sid string) {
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
	s.RunRPCAsync("session-approvals-"+sid, defaultRPCTimeout, protocol.EndpointSessionApprovalList.Op(), req, func(reply bridge.CallReply, err error) {
		pg.mu.Lock()
		pg.ApprovalsLoading[sid] = false
		pg.ApprovalsLoaded[sid] = true
		if err == nil && len(reply.Payload) > 0 {
			var list []protocol.SessionApproval
			if uErr := json.Unmarshal(reply.Payload, &list); uErr == nil {
				pg.Approvals[sid] = list
			}
		}
		pg.mu.Unlock()
		s.Bump()
	})
}

func (pg *Page) resolveSessionApprovalRPC(s *shell.Shell, sid string, appr protocol.SessionApproval, approved bool) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	key := sid + ":" + appr.ToolCallId
	pg.mu.Lock()
	if pg.ResolvingApproval[key] {
		pg.mu.Unlock()
		return
	}
	pg.ResolvingApproval[key] = true
	pg.mu.Unlock()
	s.Bump()

	req := protocol.SessionApprovalResolveInput{
		Id:         sid,
		TaskId:     appr.TaskId,
		ToolCallId: appr.ToolCallId,
		Approved:   approved,
	}
	s.RunRPCAsync("session-approval-resolve-"+appr.ToolCallId, defaultRPCTimeout, protocol.EndpointSessionApprovalResolve.Op(), req, func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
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
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Approval failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) stopSessionRPC(s *shell.Shell, sid string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	pg.mu.Lock()
	if pg.StopBusy[sid] {
		pg.mu.Unlock()
		return
	}
	pg.StopBusy[sid] = true
	pg.mu.Unlock()
	s.Bump()

	s.RunRPCAsync("session-stop-"+sid, defaultRPCTimeout, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sid}, func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(pg.StopBusy, sid)
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Stop session failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) compactSessionRPC(s *shell.Shell, sid string) {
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
	s.Bump()

	s.RunRPCAsync("session-compact-"+sid, 30*time.Second, protocol.EndpointSessionCompact.Op(), protocol.SessionCompactInput{Id: sid}, func(reply bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(pg.CompactBusy, sid)
		if err == nil && len(reply.Payload) > 0 {
			var res protocol.SessionCompactResult
			if uErr := json.Unmarshal(reply.Payload, &res); uErr == nil {
				pg.CompactResult[sid] = &res
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Compact context failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) runCodeSessionRPC(s *shell.Shell, sid, script string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" || strings.TrimSpace(script) == "" {
		return
	}
	pg.mu.Lock()
	if pg.RunCodeBusy[sid] {
		pg.mu.Unlock()
		return
	}
	pg.RunCodeBusy[sid] = true
	pg.mu.Unlock()
	s.Bump()

	req := protocol.SessionRunCodeInput{Id: sid, Script: script}
	s.RunRPCAsync("session-run-code-"+sid, 30*time.Second, protocol.EndpointSessionRunCode.Op(), req, func(reply bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(pg.RunCodeBusy, sid)
		if err == nil && len(reply.Payload) > 0 {
			var res protocol.SessionRunCodeResult
			if uErr := json.Unmarshal(reply.Payload, &res); uErr == nil {
				pg.RunCodeResult[sid] = &res
			}
		}
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Run code failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) rerunSessionRPC(s *shell.Shell, sid string, target biztrajectory.RerunTarget, label, note string) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	pg.mu.Lock()
	if pg.RerunBusy[sid] {
		pg.mu.Unlock()
		return
	}
	pg.RerunBusy[sid] = true
	pg.mu.Unlock()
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
	s.RunRPCAsync("session-rerun-"+sid, defaultRPCTimeout, protocol.EndpointSessionSend.Op(), req, func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(pg.RerunBusy, sid)
		pg.mu.Unlock()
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

func (pg *Page) markWrongSessionRPC(s *shell.Shell, sid string, req protocol.SessionEvalRequest) {
	if pg == nil || s == nil || s.Bridge == nil || sid == "" {
		return
	}
	if req.Id == nil || *req.Id == "" {
		idCopy := sid
		req.Id = &idCopy
	}
	pg.mu.Lock()
	if pg.EvalBusy[sid] {
		pg.mu.Unlock()
		return
	}
	pg.EvalBusy[sid] = true
	pg.mu.Unlock()
	s.Bump()

	s.RunRPCAsync("session-eval-"+sid, defaultRPCTimeout, protocol.EndpointSessionEvalCreate.Op(), req, func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
		delete(pg.EvalBusy, sid)
		pg.mu.Unlock()
		if err != nil {
			s.NotifyError("Save eval failed", err)
		}
		s.Bump()
	})
}

func (pg *Page) loadChildTranscriptRPC(s *shell.Shell, sid, threadID string) {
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
	s.Bump()

	req := protocol.SessionChildTranscriptInput{
		Id:             sid,
		ConversationId: threadID,
	}
	s.RunRPCAsync("session-child-"+threadID, defaultRPCTimeout, protocol.EndpointSessionChildTranscript.Op(), req, func(reply bridge.CallReply, err error) {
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
		} else if len(reply.Payload) > 0 {
			var tr protocol.SessionChildTranscript
			if uErr := json.Unmarshal(reply.Payload, &tr); uErr == nil {
				cur.Steps = tr.Steps
				cur.Err = ""
			}
		}
		pg.mu.Unlock()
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
				ev.Text = st.Kind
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
