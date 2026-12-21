package oar

import (
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/pkg/oar/core"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

const maxSubagentRecordedSteps = 120

type subagentObserveState struct {
	model       string
	task        string
	attribution sessionmodel.AttributionTier
	depth       int
	startedAtMs uint64
	endedAtMs   uint64
	totalTokens int64
	lastOutcome TurnOutcomeKind
	lastSummary string
	steps       []core.ChildTranscriptStep
	nextStepIdx uint64
}

func resolveCrewRuntime(reg *Registry, rawID string) core.Runtime {
	trimmed := strings.TrimSpace(rawID)
	if trimmed == "" || reg == nil {
		return nil
	}
	if rt := reg.Get(trimmed); rt != nil {
		return rt
	}
	lower := strings.ToLower(strings.TrimPrefix(trimmed, "acp:"))
	switch lower {
	case "agy", "antigravity":
		lower = "antigravity"
	case "claude-code", "claudecode":
		lower = "claude"
	case "pi-agent", "pi-coding-agent":
		lower = "pi"
	case "deepseek", "deepseek-harness":
		lower = "dsh"
	case "mcode", "minimax":
		lower = "minimax-code"
	}
	if rt := reg.Get(lower); rt != nil {
		return rt
	}
	return reg.Get("acp:" + lower)
}

func (a *ManagedSubagent) appendStepLocked(kind, source string, content, thinking, errText *string, toolCalls []core.ChildToolCall, usage *core.Usage) {
	a.obs.nextStepIdx++
	var modelPtr *string
	if a.obs.model != "" {
		m := a.obs.model
		modelPtr = &m
	}
	step := core.ChildTranscriptStep{
		StepIndex: a.obs.nextStepIdx,
		Source:    source,
		Kind:      kind,
		Model:     modelPtr,
		Thinking:  thinking,
		Content:   content,
		Error:     errText,
		ToolCalls: toolCalls,
	}
	if step.ToolCalls == nil {
		step.ToolCalls = []core.ChildToolCall{}
	}
	if usage != nil {
		step.InputTokens = usage.InputTokens
		step.CacheReadTokens = usage.CacheReadTokens
		step.OutputTokens = usage.OutputTokens
	}
	a.obs.steps = append(a.obs.steps, step)
	if len(a.obs.steps) > maxSubagentRecordedSteps {
		a.obs.steps = slices.Clone(a.obs.steps[len(a.obs.steps)-maxSubagentRecordedSteps:])
	}
}

func (a *ManagedSubagent) recordPrompt(text string) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return
	}
	a.mu.Lock()
	if a.obs.task == "" {
		a.obs.task = trimmed
	}
	a.appendStepLocked("user", "user", &trimmed, nil, nil, nil, nil)
	a.mu.Unlock()
}

func (a *ManagedSubagent) recordToolCallStart(name string, rawInput []byte) {
	toolName := strings.TrimSpace(name)
	if toolName == "" {
		toolName = "tool"
	}
	var summaryPtr *string
	if s := strings.TrimSpace(string(rawInput)); s != "" && s != "null" && s != "{}" {
		if len(s) > 240 {
			s = s[:240] + "…"
		}
		summaryPtr = &s
	}
	a.mu.Lock()
	a.appendStepLocked("tool", "assistant", nil, nil, nil, []core.ChildToolCall{{
		Name:    toolName,
		Summary: summaryPtr,
	}}, nil)
	a.mu.Unlock()
	a.crew.notifyChange()
}

func (a *ManagedSubagent) recordTurnReportLocked(rep SubagentReport, thinking string) {
	now := rep.EndedAt
	if now == 0 {
		now = core.NowMs()
	}
	a.obs.endedAtMs = now
	a.obs.lastOutcome = rep.Outcome.Kind
	if rep.Usage.InputTokens != nil {
		a.obs.totalTokens += int64(*rep.Usage.InputTokens)
	}
	if rep.Usage.OutputTokens != nil {
		a.obs.totalTokens += int64(*rep.Usage.OutputTokens)
	}
	summary := strings.TrimSpace(rep.Text)
	if summary == "" && rep.Outcome.Reason != "" {
		summary = strings.TrimSpace(rep.Outcome.Reason)
	}
	if summary != "" {
		a.obs.lastSummary = summary
	}
	var contentPtr, thinkPtr, errPtr *string
	if s := strings.TrimSpace(rep.Text); s != "" {
		contentPtr = &s
	}
	if th := strings.TrimSpace(thinking); th != "" {
		thinkPtr = &th
	}
	if rep.Outcome.Kind == OutcomeFailed && strings.TrimSpace(rep.Outcome.Reason) != "" {
		r := strings.TrimSpace(rep.Outcome.Reason)
		errPtr = &r
	}
	if contentPtr != nil || thinkPtr != nil || errPtr != nil {
		a.appendStepLocked("assistant", "assistant", contentPtr, thinkPtr, errPtr, nil, &rep.Usage)
	}
}

func (a *ManagedSubagent) memberSnapshot() sessionmodel.CrewMemberItem {
	a.mu.Lock()
	defer a.mu.Unlock()
	status := sessionmodel.CrewStatusRunning
	switch a.state {
	case SubagentStateRunning:
		status = sessionmodel.CrewStatusRunning
	case SubagentStateIdle:
		switch a.obs.lastOutcome {
		case OutcomeFailed:
			status = sessionmodel.CrewStatusFailed
		case OutcomeAborted:
			status = sessionmodel.CrewStatusStopped
		default:
			status = sessionmodel.CrewStatusDone
		}
	case SubagentStateClosed:
		switch a.obs.lastOutcome {
		case OutcomeFailed:
			status = sessionmodel.CrewStatusFailed
		case OutcomeCompleted:
			status = sessionmodel.CrewStatusDone
		default:
			status = sessionmodel.CrewStatusStopped
		}
	}
	var durMs int64
	if a.obs.startedAtMs > 0 {
		end := a.obs.endedAtMs
		if a.state == SubagentStateRunning || end < a.obs.startedAtMs {
			end = core.NowMs()
		}
		if end >= a.obs.startedAtMs {
			durMs = int64(end - a.obs.startedAtMs)
		}
	}
	displayName := a.name
	if displayName == "" {
		displayName = a.id
	}
	summary := a.obs.lastSummary
	if summary == "" {
		summary = a.obs.task
	}
	childSID := ""
	if a.session != nil {
		childSID = a.session.ID()
	}
	return sessionmodel.CrewMemberItem{
		ID:          a.id,
		SessionID:   childSID,
		Name:        displayName,
		Role:        a.obs.task,
		Runtime:     a.runtimeID,
		Model:       a.obs.model,
		Attribution: a.obs.attribution,
		Status:      status,
		Depth:       a.obs.depth,
		Tokens:      a.obs.totalTokens,
		DurationMs:  durMs,
		Summary:     summary,
	}
}

func (a *ManagedSubagent) transcriptSnapshot(limit int) []core.ChildTranscriptStep {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.obs.steps) == 0 {
		return nil
	}
	steps := a.obs.steps
	if limit > 0 && len(steps) > limit {
		steps = steps[len(steps)-limit:]
	}
	return slices.Clone(steps)
}

// MaxRunning returns the configured maximum number of concurrently active subagent turns.
func (c *Crew) MaxRunning() int { return c.maxRunning }

// OnChange registers a non-consuming listener notified whenever Crew membership, status, or turn output changes.
func (c *Crew) OnChange(handler func()) func() {
	if handler == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextChangeID++
	id := c.nextChangeID
	if c.changeHandlers == nil {
		c.changeHandlers = make(map[uint64]func())
	}
	c.changeHandlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.changeHandlers, id)
		c.mu.Unlock()
	}
}

// OnUnreadReport registers a non-consuming listener notified whenever a finished report lands in c.unread.
func (c *Crew) OnUnreadReport(handler func()) func() {
	if handler == nil {
		return func() {}
	}
	c.mu.Lock()
	c.nextUnreadID++
	id := c.nextUnreadID
	if c.unreadHandlers == nil {
		c.unreadHandlers = make(map[uint64]func())
	}
	c.unreadHandlers[id] = handler
	c.mu.Unlock()
	return func() {
		c.mu.Lock()
		delete(c.unreadHandlers, id)
		c.mu.Unlock()
	}
}

func (c *Crew) notifyChange() {
	c.mu.Lock()
	if len(c.changeHandlers) == 0 {
		c.mu.Unlock()
		return
	}
	fns := make([]func(), 0, len(c.changeHandlers))
	for _, fn := range c.changeHandlers {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

func (c *Crew) notifyUnread() {
	c.mu.Lock()
	if len(c.unreadHandlers) == 0 {
		c.mu.Unlock()
		return
	}
	fns := make([]func(), 0, len(c.unreadHandlers))
	for _, fn := range c.unreadHandlers {
		fns = append(fns, fn)
	}
	c.mu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// MembersSnapshot returns live CrewMemberItem views in spawn order for UI projection.
func (c *Crew) MembersSnapshot() []sessionmodel.CrewMemberItem {
	c.mu.Lock()
	agents := make([]*ManagedSubagent, 0, len(c.order))
	for _, id := range c.order {
		if a, ok := c.agents[id]; ok {
			agents = append(agents, a)
		}
	}
	c.mu.Unlock()
	out := make([]sessionmodel.CrewMemberItem, len(agents))
	for i, a := range agents {
		out[i] = a.memberSnapshot()
	}
	return out
}

// ChildTranscript returns recorded child transcript steps for a Crew subagent matched by member ID or native session ID.
func (c *Crew) ChildTranscript(idOrSessionID string, limit int) []core.ChildTranscriptStep {
	needle := strings.TrimSpace(idOrSessionID)
	if needle == "" {
		return nil
	}
	c.mu.Lock()
	var target *ManagedSubagent
	if a, ok := c.agents[needle]; ok {
		target = a
	} else {
		for _, id := range c.order {
			if a := c.agents[id]; a != nil && a.session.ID() == needle {
				target = a
				break
			}
		}
	}
	c.mu.Unlock()
	if target == nil {
		return nil
	}
	if steps := target.transcriptSnapshot(limit); len(steps) > 0 {
		return steps
	}
	return target.session.ReadChildTranscript(needle, limit)
}
