package session

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

func planStatusToStep(status oarcore.SubagentPlanStatus) protocol.SubagentStepStatus {
	switch status {
	case oarcore.SubagentPlanInProgress:
		return protocol.SubagentStepStatusInProgress
	case oarcore.SubagentPlanCompleted:
		return protocol.SubagentStepStatusCompleted
	default:
		return protocol.SubagentStepStatusPending
	}
}

func wireSubagentStatus(status oarcore.SubagentStatus) protocol.SubagentStatus {
	switch status {
	case oarcore.SubagentPendingInit:
		return protocol.SubagentStatusPendingInit
	case oarcore.SubagentRunning:
		return protocol.SubagentStatusRunning
	case oarcore.SubagentCompleted:
		return protocol.SubagentStatusCompleted
	case oarcore.SubagentInterrupted:
		return protocol.SubagentStatusInterrupted
	case oarcore.SubagentErrored:
		return protocol.SubagentStatusErrored
	case oarcore.SubagentShutdown:
		return protocol.SubagentStatusShutdown
	default:
		return protocol.SubagentStatusNotFound
	}
}

// SubagentEventRelevant reports whether ev affects SessionSubagents state.
func SubagentEventRelevant(ev *oarcore.Event) bool {
	if ev == nil {
		return false
	}
	switch ev.Kind.Type {
	case oarcore.EventTurnStarted, oarcore.EventTurnFinished, oarcore.EventSessionEnded:
		return len(ev.AgentPath) == 0
	case oarcore.EventSubagentPlanUpdated,
		oarcore.EventSubagentMessage,
		oarcore.EventSubagentSpawned,
		oarcore.EventSubagentWait,
		oarcore.EventSubagentStatusChanged:
		return true
	case oarcore.EventToolCallStarted:
		return len(ev.AgentPath) > 0
	default:
		return false
	}
}

func cloneSubagents(s *protocol.SessionSubagents) protocol.SessionSubagents {
	out := protocol.SessionSubagents{
		Run:          s.Run,
		RootThreadId: s.RootThreadId,
		Threads:      make([]protocol.SubagentThread, len(s.Threads)),
		Waits:        make([]protocol.SubagentWait, len(s.Waits)),
	}
	if s.DisconnectedAt != nil {
		v := *s.DisconnectedAt
		out.DisconnectedAt = &v
	}
	for i, th := range s.Threads {
		out.Threads[i] = cloneSubagentThread(th)
	}
	for i, w := range s.Waits {
		cp := w
		cp.Targets = append([]string(nil), w.Targets...)
		out.Waits[i] = cp
	}
	return out
}

func cloneSubagentThread(th protocol.SubagentThread) protocol.SubagentThread {
	out := protocol.SubagentThread{
		ThreadId:  th.ThreadId,
		UpdatedAt: th.UpdatedAt,
	}
	if th.AgentName != nil {
		v := *th.AgentName
		out.AgentName = &v
	}
	if th.ParentThreadId != nil {
		v := *th.ParentThreadId
		out.ParentThreadId = &v
	}
	if th.TurnId != nil {
		v := *th.TurnId
		out.TurnId = &v
	}
	if th.Steps != nil {
		cp := append([]protocol.SubagentStep(nil), (*th.Steps)...)
		out.Steps = &cp
	}
	if th.Task != nil {
		v := *th.Task
		out.Task = &v
	}
	if th.Status != nil {
		v := *th.Status
		out.Status = &v
	}
	if th.LastActivity != nil {
		v := *th.LastActivity
		out.LastActivity = &v
	}
	if th.LastAction != nil {
		v := *th.LastAction
		out.LastAction = &v
	}
	return out
}

func ensureSubagentThread(summary *protocol.SessionSubagents, id string, at int64) *protocol.SubagentThread {
	for i := range summary.Threads {
		if summary.Threads[i].ThreadId == id {
			return &summary.Threads[i]
		}
	}
	summary.Threads = append(summary.Threads, protocol.SubagentThread{
		ThreadId:  id,
		UpdatedAt: at,
	})
	return &summary.Threads[len(summary.Threads)-1]
}

// ObserveSubagent folds a single OAR Event into SessionSubagents, returning a
// new snapshot when changed or nil when unchanged.
func ObserveSubagent(sess *protocol.Session, run, root string, ev *oarcore.Event) *protocol.SessionSubagents {
	if sess == nil || ev == nil {
		return nil
	}
	var at int64
	if ev.AtMs > math.MaxInt64 {
		at = math.MaxInt64
	} else {
		at = int64(ev.AtMs)
	}
	previous := sess.Subagents
	var summary protocol.SessionSubagents
	if previous != nil && previous.Run == run && previous.RootThreadId == root {
		summary = cloneSubagents(previous)
	} else {
		summary = protocol.SessionSubagents{
			Run:          run,
			RootThreadId: root,
			Threads:      []protocol.SubagentThread{},
			Waits:        []protocol.SubagentWait{},
		}
	}

	switch ev.Kind.Type {
	case oarcore.EventTurnStarted:
		if len(ev.AgentPath) != 0 {
			return nil
		}
	case oarcore.EventTurnFinished:
		if len(ev.AgentPath) != 0 {
			return nil
		}
		if ev.Kind.Reason == oarcore.StopError || ev.Kind.Reason == oarcore.StopAborted {
			if summary.DisconnectedAt == nil {
				v := at
				summary.DisconnectedAt = &v
			}
		}
		summary.Waits = summary.Waits[:0]
	case oarcore.EventSessionEnded:
		if summary.DisconnectedAt == nil {
			v := at
			summary.DisconnectedAt = &v
		}
	case oarcore.EventSubagentPlanUpdated:
		target := ensureSubagentThread(&summary, ev.Kind.ThreadID, at)
		tid := ev.Kind.TurnID
		target.TurnId = &tid
		steps := make([]protocol.SubagentStep, 0, len(ev.Kind.Steps))
		for _, s := range ev.Kind.Steps {
			steps = append(steps, protocol.SubagentStep{
				Step:   boundedSubagentText(s.Step),
				Status: planStatusToStep(s.Status),
			})
		}
		if target.Steps == nil || !reflect.DeepEqual(*target.Steps, steps) {
			cp := steps
			target.Steps = &cp
			target.UpdatedAt = at
		}
	case oarcore.EventSubagentSpawned:
		th := ensureSubagentThread(&summary, ev.Kind.ThreadID, at)
		if th.ParentThreadId == nil {
			p := ev.Kind.ParentThreadID
			th.ParentThreadId = &p
		}
		if ev.Kind.AgentName != nil && *ev.Kind.AgentName != "" {
			v := boundedSubagentText(*ev.Kind.AgentName)
			th.AgentName = &v
		}
		if ev.Kind.Task != nil && *ev.Kind.Task != "" {
			v := boundedSubagentText(*ev.Kind.Task)
			th.Task = &v
		}
	case oarcore.EventSubagentWait:
		kept := summary.Waits[:0]
		for _, w := range summary.Waits {
			if w.ThreadId != ev.Kind.ThreadID || w.CallId != ev.Kind.CallID {
				kept = append(kept, w)
			}
		}
		summary.Waits = kept
		if ev.Kind.Waiting {
			if ev.Kind.ThreadID != root {
				ensureSubagentThread(&summary, ev.Kind.ThreadID, at)
			}
			for _, target := range ev.Kind.Targets {
				if target != root {
					ensureSubagentThread(&summary, target, at)
				}
			}
			summary.Waits = append(summary.Waits, protocol.SubagentWait{
				ThreadId: ev.Kind.ThreadID,
				CallId:   ev.Kind.CallID,
				Targets:  append([]string(nil), ev.Kind.Targets...),
			})
		}
	case oarcore.EventSubagentMessage:
		th := ensureSubagentThread(&summary, ev.Kind.ThreadID, at)
		if th.TurnId != nil && *th.TurnId != ev.Kind.TurnID {
			return nil
		}
		tid := ev.Kind.TurnID
		th.TurnId = &tid
		text := boundedSubagentText(ev.Kind.Text)
		if th.LastActivity == nil || *th.LastActivity != text || th.LastAction != nil {
			th.LastActivity = &text
			th.LastAction = nil
			th.UpdatedAt = at
		}
	case oarcore.EventSubagentStatusChanged:
		th := ensureSubagentThread(&summary, ev.Kind.ThreadID, at)
		if ev.Kind.TurnIDOpt != nil && (th.TurnId == nil || *th.TurnId != *ev.Kind.TurnIDOpt) {
			tid := *ev.Kind.TurnIDOpt
			th.TurnId = &tid
			th.Steps = nil
			th.LastActivity = nil
			th.LastAction = nil
			th.UpdatedAt = at
		}
		st := wireSubagentStatus(ev.Kind.Status)
		var msg *string
		if ev.Kind.MessageOpt != nil && *ev.Kind.MessageOpt != "" {
			v := boundedSubagentText(*ev.Kind.MessageOpt)
			msg = &v
		}
		statusChanged := th.Status == nil || *th.Status != st
		msgChanged := msg != nil && (th.LastActivity == nil || *th.LastActivity != *msg)
		if statusChanged || msgChanged {
			th.UpdatedAt = at
			th.Status = &st
			if msg != nil {
				th.LastActivity = msg
				th.LastAction = nil
			}
		}
	case oarcore.EventToolCallStarted:
		if len(ev.AgentPath) == 0 {
			return nil
		}
		id := ev.AgentPath[len(ev.AgentPath)-1]
		cwd := ""
		if sess.Cwd != nil {
			cwd = *sess.Cwd
		}
		detail := subagentToolDetail(ev.Kind.Input, cwd)
		th := ensureSubagentThread(&summary, id, at)
		action := wireToolAction(oarcore.ClassifyToolAction(ev.Kind.Name, ev.Kind.Input))
		th.LastAction = &action
		if detail != "" {
			v := boundedSubagentText(detail)
			th.LastActivity = &v
		} else if action == protocol.ToolActionOther {
			v := boundedSubagentText(ev.Kind.Name)
			th.LastActivity = &v
		} else {
			th.LastActivity = nil
		}
		th.UpdatedAt = at
	default:
		return nil
	}

	if len(summary.Threads) == 0 && len(summary.Waits) == 0 {
		return nil
	}
	if previous != nil && reflect.DeepEqual(*previous, summary) {
		return nil
	}
	return &summary
}

// ReadBackSubagents reconciles observed child threads against runtime snapshots
// without overwriting terminal states with stale running snapshots.
func ReadBackSubagents(
	ctx context.Context,
	summary *protocol.SessionSubagents,
	read func(ctx context.Context, threadID string, turnID *string) (oarcore.SubagentSnapshot, error),
	confirmedAt func() int64,
) bool {
	if summary == nil || read == nil {
		return false
	}
	changed := false
	for i := range summary.Threads {
		th := &summary.Threads[i]
		snap, err := read(ctx, th.ThreadId, th.TurnId)
		if err != nil {
			var ae *oarcore.AgentError
			if errors.As(err, &ae) && (ae.Kind == oarcore.ErrUnsupported || ae.Kind == oarcore.ErrIo) {
				break
			}
			continue
		}
		before := cloneSubagentThread(*th)
		if snap.ParentThreadID != nil {
			p := *snap.ParentThreadID
			th.ParentThreadId = &p
		}
		if snap.AgentName != nil {
			n := boundedSubagentText(*snap.AgentName)
			th.AgentName = &n
		}
		if th.TurnId != nil && snap.Status != nil {
			st := wireSubagentStatus(*snap.Status)
			if isFinalSubagentStatus(st) || th.Status == nil || !isFinalSubagentStatus(*th.Status) {
				th.Status = &st
				if snap.Message != nil {
					m := boundedSubagentText(*snap.Message)
					th.LastActivity = &m
					th.LastAction = nil
				}
			}
		}
		if !reflect.DeepEqual(*th, before) {
			th.UpdatedAt = confirmedAt()
			changed = true
		}
	}
	return changed
}

func isFinalSubagentStatus(status protocol.SubagentStatus) bool {
	return status != protocol.SubagentStatusPendingInit && status != protocol.SubagentStatusRunning
}

func boundedSubagentText(text string) string {
	runes := []rune(text)
	if len(runes) <= 512 {
		return text
	}
	return string(runes[:512])
}

func wireToolAction(action oarcore.ToolAction) protocol.ToolAction {
	switch action {
	case oarcore.ToolActionReadFile:
		return protocol.ToolActionReadFile
	case oarcore.ToolActionEditFile:
		return protocol.ToolActionEditFile
	case oarcore.ToolActionRunCommand:
		return protocol.ToolActionRunCommand
	case oarcore.ToolActionSearch:
		return protocol.ToolActionSearch
	case oarcore.ToolActionWeb:
		return protocol.ToolActionWeb
	case oarcore.ToolActionWait:
		return protocol.ToolActionWait
	default:
		return protocol.ToolActionOther
	}
}

func subagentToolDetail(input json.RawMessage, cwd string) string {
	if len(input) == 0 {
		return ""
	}
	var fields struct {
		FilePath    string `json:"file_path"`
		Path        string `json:"path"`
		Command     string `json:"command"`
		Cmd         string `json:"cmd"`
		Pattern     string `json:"pattern"`
		Query       string `json:"query"`
		URL         string `json:"url"`
		Description string `json:"description"`
	}
	if err := json.Unmarshal(input, &fields); err != nil {
		return ""
	}
	for _, candidate := range []string{
		fields.FilePath,
		fields.Path,
		fields.Command,
		fields.Cmd,
		fields.Pattern,
		fields.Query,
		fields.URL,
		fields.Description,
	} {
		if s := strings.TrimSpace(candidate); s != "" {
			if cwd != "" && strings.HasPrefix(s, cwd+"/") {
				return strings.TrimPrefix(s, cwd+"/")
			}
			return s
		}
	}
	return ""
}
