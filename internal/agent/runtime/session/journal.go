package session

import (
	"context"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
	oarcore "vibevalley.dev/vibevalley/kit/oar/core"
)

// LocalizeOarError maps a typed OAR ErrorCode into user-facing copy and remediation Missing target.
func LocalizeOarError(message string, code *oarcore.ErrorCode) (string, *protocol.Missing) {
	if code != nil && *code == oarcore.ErrorCodeMissingApiKey {
		fix := protocol.MissingDeepseekKey
		return "尚未配置模型 API Key，请先在设置中填写。", &fix
	}
	return message, nil
}

type draftKind uint8

const (
	draftNone draftKind = iota
	draftText
	draftTool
)

type journalDraft struct {
	kind      draftKind
	event     protocol.SessionEvent
	who       string
	units     int
	truncated bool
}

// Journal folds incremental SessionEvents for a single session, batching live
// pushes (300ms) and DB flushes (1.5s) while bounding in-memory events to KeepEvents.
type Journal struct {
	steps        []protocol.SessionEvent
	next         int64
	calls        map[string]int64
	Started      map[string]int64
	draft        journalDraft
	dirty        []int64
	dirtyStore   []int64
	EvictedDirty map[int64]protocol.SessionEvent
	pushing      *time.Time
	saving       *time.Time
	urgent       bool
	run          *string
	keep         int
}

// NewJournal initializes a Journal with existing events and a minimum next sequence number.
func NewJournal(initial []protocol.SessionEvent, minNext int64) *Journal {
	next := minNext
	if len(initial) > 0 && initial[len(initial)-1].Seq+1 > next {
		next = initial[len(initial)-1].Seq + 1
	}
	cp := make([]protocol.SessionEvent, len(initial))
	copy(cp, initial)
	return &Journal{
		steps:        cp,
		next:         next,
		calls:        make(map[string]int64),
		Started:      make(map[string]int64),
		EvictedDirty: make(map[int64]protocol.SessionEvent),
		keep:         KeepEvents,
	}
}

func (j *Journal) currentDraft() *protocol.SessionEvent {
	if j.draft.kind == draftNone {
		return nil
	}
	cp := j.draft.event
	return &cp
}

// Entries returns all retained events oldest-first, including any open streaming draft.
func (j *Journal) Entries() []protocol.SessionEvent {
	out := make([]protocol.SessionEvent, len(j.steps), len(j.steps)+1)
	copy(out, j.steps)
	if d := j.currentDraft(); d != nil {
		out = append(out, *d)
	}
	return out
}

func (j *Journal) markChanged(seq int64, now time.Time) {
	if !containsInt64(j.dirty, seq) {
		j.dirty = append(j.dirty, seq)
	}
	if !containsInt64(j.dirtyStore, seq) {
		j.dirtyStore = append(j.dirtyStore, seq)
	}
	if j.pushing == nil {
		t := now
		j.pushing = &t
	}
	if j.saving == nil {
		t := now
		j.saving = &t
	}
}

func (j *Journal) commitDraft() {
	if j.draft.kind == draftNone {
		return
	}
	ev := j.draft.event
	j.draft = journalDraft{}
	j.pushStep(ev)
}

func (j *Journal) pushStep(ev protocol.SessionEvent) {
	j.steps = append(j.steps, ev)
	for len(j.steps) > j.keep {
		evicted := j.steps[0]
		j.steps = j.steps[1:]
		if containsInt64(j.dirty, evicted.Seq) || containsInt64(j.dirtyStore, evicted.Seq) {
			j.EvictedDirty[evicted.Seq] = evicted
		}
	}
}

func (j *Journal) allocEvent(evType protocol.SessionEventType, text string, nowMs int64) protocol.SessionEvent {
	seq := j.next
	j.next++
	ev := protocol.NewSessionEvent(seq, 1, nowMs, evType, text)
	ev.Run = j.run
	return ev
}

func (j *Journal) findEvent(seq int64) *protocol.SessionEvent {
	for i := len(j.steps) - 1; i >= 0; i-- {
		if j.steps[i].Seq == seq {
			cp := j.steps[i]
			return &cp
		}
	}
	if j.draft.kind != draftNone && j.draft.event.Seq == seq {
		cp := j.draft.event
		return &cp
	}
	if ev, ok := j.EvictedDirty[seq]; ok {
		return &ev
	}
	return nil
}

// Due returns events modified since the last live push once PushAfter has elapsed (or immediately when all is true).
func (j *Journal) Due(all bool, now time.Time) []protocol.SessionEvent {
	if j.pushing == nil {
		return nil
	}
	if !all && !j.urgent && now.Sub(*j.pushing) < PushAfter {
		return nil
	}
	j.pushing = nil
	j.urgent = false
	seqs := j.dirty
	j.dirty = nil

	out := make([]protocol.SessionEvent, 0, len(seqs))
	for _, seq := range seqs {
		if ev := j.findEvent(seq); ev != nil {
			out = append(out, *ev)
		}
	}
	for seq := range j.EvictedDirty {
		if !containsInt64(j.dirtyStore, seq) {
			delete(j.EvictedDirty, seq)
		}
	}
	return out
}

// TakePendingSave collects events modified since the last DB flush.
func (j *Journal) TakePendingSave(onlyIfDue bool, now time.Time) []protocol.SessionEvent {
	if j.saving == nil {
		return nil
	}
	if onlyIfDue && now.Sub(*j.saving) < SaveAfter {
		return nil
	}
	j.saving = nil
	seqs := j.dirtyStore
	j.dirtyStore = nil

	out := make([]protocol.SessionEvent, 0, len(seqs))
	for _, seq := range seqs {
		if ev := j.findEvent(seq); ev != nil {
			out = append(out, *ev)
		}
	}
	for seq := range j.EvictedDirty {
		if !containsInt64(j.dirty, seq) {
			delete(j.EvictedDirty, seq)
		}
	}
	return out
}

// Apply folds a Step into the Journal.
func (j *Journal) Apply(step Step, now time.Time) {
	nowMs := now.UnixMilli()
	switch step.Kind {
	case StepRunStarted:
		j.commitDraft()
		r := step.Run
		j.run = &r
		ev := j.allocEvent(protocol.SessionEventTypeRunStart, step.Run, nowMs)
		j.pushStep(ev)
		j.urgent = true
		j.markChanged(ev.Seq, now)

	case StepRunEnded:
		j.commitDraft()
		ev := j.allocEvent(protocol.SessionEventTypeRunEnd, string(step.Outcome), nowMs)
		o := step.Outcome
		ev.Outcome = &o
		j.pushStep(ev)
		j.run = nil
		j.urgent = true
		j.markChanged(ev.Seq, now)

	case StepAsked:
		j.commitDraft()
		txt := step.Text
		units, trunc := 0, false
		var clipped string
		AppendCapped(&clipped, &units, &trunc, txt, AskedMax)
		ev := j.allocEvent(protocol.SessionEventTypeUserMessage, clipped, nowMs)
		if len(step.Attachments) > 0 {
			att := append([]string(nil), step.Attachments...)
			ev.Attachments = &att
		}
		ev.SendKey = step.SendKey
		j.pushStep(ev)
		j.urgent = true
		j.markChanged(ev.Seq, now)

	case StepToolStarted:
		j.commitDraft()
		key := strings.Join(step.From, "/") + "|" + step.Call
		ev := j.allocEvent(protocol.SessionEventTypeToolCall, step.Detail, nowMs)
		act := step.ToolAction
		name := step.ToolName
		ev.Action = &act
		ev.Tool = &name
		if step.Input != nil {
			in := *step.Input
			if len([]rune(in)) > InputMax {
				in = string([]rune(in)[:InputMax]) + "…"
			}
			ev.Input = &in
		}
		j.pushStep(ev)
		j.calls[key] = ev.Seq
		if len(j.Started) < MaxStartedCalls {
			j.Started[key] = ev.Seq
		}
		j.markChanged(ev.Seq, now)

	case StepAgent:
		if step.AgentEvent != nil {
			j.applyAgentEvent(step.AgentEvent, now, nowMs)
		}
	}
}

func (j *Journal) applyAgentEvent(ev *oarcore.Event, now time.Time, nowMs int64) {
	k := ev.Kind
	switch k.Type {
	case oarcore.EventTextDelta:
		j.appendTextDraft(protocol.SessionEventTypeAssistantMessage, strings.Join(ev.AgentPath, "/"), k.Text, now, nowMs)
	case oarcore.EventThinkingDelta:
		j.appendTextDraft(protocol.SessionEventTypeAssistantThinking, strings.Join(ev.AgentPath, "/"), k.Text, now, nowMs)
	case oarcore.EventToolCallStarted:
		j.commitDraft()
		key := strings.Join(ev.AgentPath, "/") + "|" + k.ID
		se := j.allocEvent(protocol.SessionEventTypeToolCall, k.Name, nowMs)
		name := k.Name
		se.Tool = &name
		if len(k.Input) > 0 {
			raw := string(k.Input)
			if len([]rune(raw)) > InputMax {
				raw = string([]rune(raw)[:InputMax]) + "…"
			}
			se.Input = &raw
		}
		j.pushStep(se)
		j.calls[key] = se.Seq
		j.markChanged(se.Seq, now)
	case oarcore.EventToolCallFinished:
		j.commitDraft()
		key := strings.Join(ev.AgentPath, "/") + "|" + k.ID
		outStr := ClipOutput(k.Output)
		se := j.allocEvent(protocol.SessionEventTypeToolResult, outStr, nowMs)
		okVal := k.OK
		se.Ok = &okVal
		if callSeq, ok := j.calls[key]; ok {
			se.Call = &callSeq
		}
		j.pushStep(se)
		j.markChanged(se.Seq, now)
	case oarcore.EventError:
		j.commitDraft()
		msg, fix := LocalizeOarError(k.Message, k.Code)
		se := j.allocEvent(protocol.SessionEventTypeRunError, msg, nowMs)
		se.Fix = fix
		j.pushStep(se)
		j.urgent = true
		j.markChanged(se.Seq, now)
	case oarcore.EventTurnFinished:
		j.commitDraft()
	}
}

func (j *Journal) appendTextDraft(evType protocol.SessionEventType, who, delta string, now time.Time, nowMs int64) {
	if delta == "" {
		return
	}
	if j.draft.kind != draftText || j.draft.event.Type != evType || j.draft.who != who {
		j.commitDraft()
		ev := j.allocEvent(evType, "", nowMs)
		j.draft = journalDraft{
			kind:  draftText,
			event: ev,
			who:   who,
		}
	}
	if AppendCapped(&j.draft.event.Text, &j.draft.units, &j.draft.truncated, delta, TextMax) {
		j.draft.event.Revision++
		j.markChanged(j.draft.event.Seq, now)
	}
}

func containsInt64(s []int64, target int64) bool {
	for _, v := range s {
		if v == target {
			return true
		}
	}
	return false
}

// Trajectory coordinates in-memory Journals across sessions and flushes events to RuntimeHost.
type Trajectory struct {
	host     RuntimeHost
	mu       sync.Mutex
	journals map[string]*Journal
}

// OpenTrajectory creates a Trajectory backed by host.
func OpenTrajectory(host RuntimeHost) *Trajectory {
	return &Trajectory{
		host:     host,
		journals: make(map[string]*Journal),
	}
}

func (t *Trajectory) getOrCreate(ctx context.Context, sessionID string) *Journal {
	t.mu.Lock()
	if j, ok := t.journals[sessionID]; ok {
		t.mu.Unlock()
		return j
	}
	t.mu.Unlock()

	var minNext int64
	if maxSeq, err := t.host.SessionMaxEventSeq(ctx, sessionID); err == nil && maxSeq != nil {
		minNext = *maxSeq + 1
	}
	j := NewJournal(nil, minNext)
	t.mu.Lock()
	if existing, ok := t.journals[sessionID]; ok {
		t.mu.Unlock()
		return existing
	}
	t.journals[sessionID] = j
	t.mu.Unlock()
	return j
}

// Step records a step for sessionID, pushes any due live events, and persists due DB batches.
func (t *Trajectory) Step(ctx context.Context, sessionID string, step Step) {
	j := t.getOrCreate(ctx, sessionID)
	now := time.UnixMilli(t.host.Now())

	t.mu.Lock()
	j.Apply(step, now)
	due := j.Due(false, now)
	toSave := j.TakePendingSave(true, now)
	t.mu.Unlock()

	at := t.host.Now()
	for _, ev := range due {
		t.host.LivePublishSessionEvent(at, sessionID, ev)
	}
	if len(toSave) > 0 {
		writes := make([]SessionEventWrite, len(toSave))
		for i, ev := range toSave {
			writes[i] = SessionEventWrite{SessionID: sessionID, Event: ev}
		}
		_ = t.host.SessionUpsertEventsBatch(ctx, writes)
	}
}

// FlushAll pushes and persists all pending events across all open journals.
func (t *Trajectory) FlushAll(ctx context.Context) {
	now := time.UnixMilli(t.host.Now())
	var writes []SessionEventWrite

	t.mu.Lock()
	for sid, j := range t.journals {
		j.commitDraft()
		for _, ev := range j.Due(true, now) {
			t.host.LivePublishSessionEvent(t.host.Now(), sid, ev)
		}
		for _, ev := range j.TakePendingSave(false, now) {
			writes = append(writes, SessionEventWrite{SessionID: sid, Event: ev})
		}
	}
	t.mu.Unlock()

	if len(writes) > 0 {
		_ = t.host.SessionUpsertEventsBatch(ctx, writes)
	}
}

// Close flushes all open journals cleanly.
func (t *Trajectory) Close(ctx context.Context) {
	t.FlushAll(ctx)
}
