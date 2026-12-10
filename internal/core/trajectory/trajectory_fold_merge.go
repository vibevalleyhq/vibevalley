package trajectory

import (
	"maps"
	"slices"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DefaultStepLimit is the default maximum number of events retained when merging steps.
const DefaultStepLimit = 240

var (
	toolInputPathKeys = []string{
		"path", "Path", "file_path", "filePath",
		"TargetFile", "targetFile", "AbsolutePath", "absolutePath",
		"notebook_path", "file",
	}
	toolInputLineKeys = []string{
		"line", "start_line", "StartLine", "startLine", "lineNumber", "offset",
	}
	readSchemaRedundantKeys = []string{
		"path", "Path", "file_path", "filePath",
		"TargetFile", "targetFile", "AbsolutePath", "absolutePath",
		"notebook_path", "file",
		"StartLine", "EndLine", "start_line", "end_line", "startLine", "endLine",
		"line", "lineNumber", "offset", "limit", "kind",
	}
)

// SessionEvent variant-aware accessors.

func eventCall(e *protocol.SessionEvent) (int64, bool) {
	if e.Type == protocol.SessionEventTypeToolResult && e.Call != nil {
		return *e.Call, true
	}
	return 0, false
}

func eventCallPtr(e *protocol.SessionEvent) *int64 {
	if e.Type == protocol.SessionEventTypeToolResult {
		return e.Call
	}
	return nil
}

func eventAction(e *protocol.SessionEvent) *protocol.ToolAction {
	if e.Type == protocol.SessionEventTypeToolCall {
		return e.Action
	}
	return nil
}

func eventTool(e *protocol.SessionEvent) *string {
	switch e.Type {
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypePermissionRequest, protocol.SessionEventTypeHookNotice:
		return e.Tool
	default:
		return nil
	}
}

func eventInput(e *protocol.SessionEvent) *string {
	switch e.Type {
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypePermissionRequest:
		return e.Input
	default:
		return nil
	}
}

func eventOutput(e *protocol.SessionEvent) *string {
	switch e.Type {
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return e.Output
	default:
		return nil
	}
}

func eventOk(e *protocol.SessionEvent) *bool {
	switch e.Type {
	case protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult,
		protocol.SessionEventTypePermissionResolved, protocol.SessionEventTypeInteractionResolved,
		protocol.SessionEventTypeHookNotice:
		return e.Ok
	default:
		return nil
	}
}

func eventAttachments(e *protocol.SessionEvent) *[]string {
	switch e.Type {
	case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeToolCall, protocol.SessionEventTypeToolResult:
		return e.Attachments
	default:
		return nil
	}
}

func eventTokens(e *protocol.SessionEvent) *protocol.EventTokens {
	switch e.Type {
	case protocol.SessionEventTypeLlmUsage, protocol.SessionEventTypeContextCompacted:
		return e.Tokens
	default:
		return nil
	}
}

func cloneSessionEvent(e protocol.SessionEvent) protocol.SessionEvent {
	if e.Attachments != nil {
		e.Attachments = new(slices.Clone(*e.Attachments))
	}
	return e
}

func mergeToolCallWithResult(call, res protocol.SessionEvent) protocol.SessionEvent {
	merged := cloneSessionEvent(call)
	if merged.Type != protocol.SessionEventTypeToolCall {
		return merged
	}
	if out := eventOutput(&res); out != nil {
		merged.Output = new(*out)
	}
	if ok := eventOk(&res); ok != nil {
		merged.Ok = new(*ok)
	}
	if att := eventAttachments(&res); att != nil {
		merged.Attachments = new(slices.Clone(*att))
	}
	return merged
}

func isDefaultHidden(t protocol.SessionEventType) bool {
	return t == protocol.SessionEventTypeToolResult ||
		t == protocol.SessionEventTypeRunStart ||
		t == protocol.SessionEventTypeRunEnd
}

func isChatHidden(t protocol.SessionEventType) bool {
	switch t {
	case protocol.SessionEventTypeRunStart,
		protocol.SessionEventTypeToolResult,
		protocol.SessionEventTypePermissionRequest,
		protocol.SessionEventTypePermissionResolved,
		protocol.SessionEventTypeInteractionRequest,
		protocol.SessionEventTypeRunEnd:
		return true
	default:
		return false
	}
}

// MergeSteps merges incoming events into log by seq and revision, independent of
// arrival order, capping to limit when provided.
func MergeSteps(log []protocol.SessionEvent, incoming []protocol.SessionEvent, limit *int, replaceSameRevision bool) []protocol.SessionEvent {
	if len(incoming) == 0 {
		return log
	}
	if len(incoming) == 1 {
		s := cloneSessionEvent(incoming[0])
		if len(log) == 0 {
			return []protocol.SessionEvent{s}
		}
		last := &log[len(log)-1]
		if s.Seq > last.Seq {
			if limit != nil && len(log) >= *limit {
				drainN := min(len(log)-*limit+1, len(log))
				log = append([]protocol.SessionEvent(nil), log[drainN:]...)
			}
			return append(log, s)
		}
		if s.Seq == last.Seq {
			stale := s.Revision <= last.Revision
			if replaceSameRevision {
				stale = s.Revision < last.Revision
			}
			if !stale {
				*last = s
			}
			return log
		}
	}

	bySeq := make(map[int64]protocol.SessionEvent, len(log)+len(incoming))
	for _, s := range log {
		bySeq[s.Seq] = s
	}
	for _, s := range incoming {
		before, exists := bySeq[s.Seq]
		replace := !exists || (replaceSameRevision && s.Revision >= before.Revision) || (!replaceSameRevision && s.Revision > before.Revision)
		if replace {
			bySeq[s.Seq] = cloneSessionEvent(s)
		}
	}
	keys := slices.Sorted(maps.Keys(bySeq))
	all := make([]protocol.SessionEvent, len(keys))
	for i, k := range keys {
		all[i] = bySeq[k]
	}
	if limit != nil && len(all) > *limit {
		all = append([]protocol.SessionEvent(nil), all[len(all)-*limit:]...)
	}
	return all
}

func filterShownEvents(log []protocol.SessionEvent, hidden func(protocol.SessionEventType) bool) []protocol.SessionEvent {
	results := make(map[int64]*protocol.SessionEvent)
	for i := range log {
		if callSeq, ok := eventCall(&log[i]); ok {
			results[callSeq] = &log[i]
		}
	}
	out := make([]protocol.SessionEvent, 0, len(log))
	for i := range log {
		e := &log[i]
		if hidden(e.Type) {
			continue
		}
		if e.Type == protocol.SessionEventTypeToolCall {
			if res, ok := results[e.Seq]; ok {
				out = append(out, mergeToolCallWithResult(*e, *res))
				continue
			}
		}
		out = append(out, cloneSessionEvent(*e))
	}
	return out
}

// ShownEvents folds tool/result onto its matching tool/call (call == seq) and drops run/result wrappers.
func ShownEvents(log []protocol.SessionEvent) []protocol.SessionEvent {
	return filterShownEvents(log, isDefaultHidden)
}

// VisibleChatSteps folds tool/result onto its matching tool/call and drops non-chat lifecycle/prompt wrappers.
func VisibleChatSteps(steps []protocol.SessionEvent) []protocol.SessionEvent {
	return filterShownEvents(steps, isChatHidden)
}

func ptrEqual[T comparable](a, b *T) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

type optStrKey struct {
	valid bool
	val   string
}

func makeOptStrKey(p *string) optStrKey {
	if p == nil {
		return optStrKey{}
	}
	return optStrKey{valid: true, val: *p}
}

// RunsOf splits steps where run changes; the first top-level user/message becomes Asked.
func RunsOf(steps []protocol.SessionEvent) []protocol.TrajectoryRunView {
	views := make([]protocol.TrajectoryRunView, 0)
	for i := range steps {
		s := &steps[i]
		if len(views) == 0 || !ptrEqual(views[len(views)-1].Run, s.Run) {
			var runCopy *string
			if s.Run != nil {
				runCopy = new(*s.Run)
			}
			views = append(views, protocol.TrajectoryRunView{
				Run:   runCopy,
				Steps: []protocol.SessionEvent{},
			})
		}
		view := &views[len(views)-1]
		if view.Asked == nil && len(view.Steps) == 0 && s.Type == protocol.SessionEventTypeUserMessage && s.Under == nil {
			view.Asked = new(cloneSessionEvent(*s))
		} else {
			view.Steps = append(view.Steps, cloneSessionEvent(*s))
		}
	}
	return views
}

func allEventsOfRun(r *protocol.TrajectoryRunView) []*protocol.SessionEvent {
	n := len(r.Steps)
	if r.Asked != nil {
		n++
	}
	all := make([]*protocol.SessionEvent, 0, n)
	if r.Asked != nil {
		all = append(all, r.Asked)
	}
	for i := range r.Steps {
		all = append(all, &r.Steps[i])
	}
	return all
}
