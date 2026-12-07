package core

import (
	"slices"
	"sort"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type chatWatchMerged uint8

const (
	chatWatchMergedStale chatWatchMerged = iota
	chatWatchMergedAppended
	chatWatchMergedReplaced
	chatWatchMergedReshaped
)

// ChatWatch holds one session.watch watcher's chat view, folded event by event so each new event
// costs only the tail it changes: the feed is regrouped from the item before the first changed step,
// and tool entries from that step on.
type ChatWatch struct {
	events        []protocol.SessionEvent
	limit         int
	defaultWindow int64
	results       map[int64]protocol.SessionEvent
	projection    protocol.ChatSessionProjection
	itemStarts    []int
}

// NewChatWatch initializes a ChatWatch over an initial ascending event log.
func NewChatWatch(events []protocol.SessionEvent, latestTokens *protocol.EventTokens, limit int, defaultWindow int64) *ChatWatch {
	evCopy := make([]protocol.SessionEvent, len(events))
	for i := range events {
		evCopy[i] = cloneSessionEvent(events[i])
	}
	w := &ChatWatch{
		events:        evCopy,
		limit:         limit,
		defaultWindow: defaultWindow,
		results:       make(map[int64]protocol.SessionEvent),
	}
	w.rebuild(latestTokens)
	return w
}

// Projection returns the current folded chat projection.
func (w *ChatWatch) Projection() *protocol.ChatSessionProjection {
	return &w.projection
}

// Events returns the kept events in ascending seq order.
func (w *ChatWatch) Events() []protocol.SessionEvent {
	return w.events
}

// Apply folds event into the watcher and returns the incremental splice delta.
// latestTokens is the session's snapshot tokens, which telemetry falls back on.
func (w *ChatWatch) Apply(event *protocol.SessionEvent, latestTokens *protocol.EventTokens) protocol.ChatProjectionDelta {
	heldBy := -1
	if at, ok := w.visibleIndex(event.Seq); ok && w.projection.VisibleSteps[at].Under != nil {
		roots := subagentRoots(w.projection.VisibleSteps)
		heldBy = w.itemHolding(roots, at)
	}

	merged := w.merge(event)
	dirty := -1
	switch merged {
	case chatWatchMergedStale:
		dirty = -1
	case chatWatchMergedReshaped:
		w.rebuild(latestTokens)
		dirty = 0
	case chatWatchMergedAppended, chatWatchMergedReplaced:
		dirty = w.restep(event)
	}

	visibleLen := len(w.projection.VisibleSteps)
	if dirty < 0 {
		dirty = visibleLen
	}
	feedFrom := w.refeed(dirty, heldBy)
	toolsFrom := w.retool(dirty)

	if merged == chatWatchMergedReshaped {
		w.projection.LatestTodos = LatestSessionTodos(w.projection.VisibleSteps)
	} else if event.Type == protocol.SessionEventTypeToolCall {
		if parsed := ParseTodoChecklist(event.Seq, event.Type, eventTool(event), eventInput(event)); parsed != nil {
			if w.projection.LatestTodos == nil || parsed.Seq >= w.projection.LatestTodos.Seq {
				w.projection.LatestTodos = parsed
			}
		} else if w.projection.LatestTodos != nil && w.projection.LatestTodos.Seq == event.Seq {
			w.projection.LatestTodos = LatestSessionTodos(w.projection.VisibleSteps)
		}
	}

	if merged == chatWatchMergedReshaped ||
		latestTokens != nil ||
		event.Type == protocol.SessionEventTypeLlmUsage ||
		event.Type == protocol.SessionEventTypeUserMessage ||
		event.Type == protocol.SessionEventTypeToolCall ||
		event.Type == protocol.SessionEventTypeContextCompacted {
		w.projection.Telemetry = ComputeTelemetry(w.events, latestTokens, w.defaultWindow)
	}

	visSlice := make([]protocol.SessionEvent, len(w.projection.VisibleSteps)-dirty)
	copy(visSlice, w.projection.VisibleSteps[dirty:])
	feedSlice := make([]protocol.ChatFeedItem, len(w.projection.FeedItems)-feedFrom)
	copy(feedSlice, w.projection.FeedItems[feedFrom:])
	toolsSlice := make([]protocol.ChatToolStepProjection, len(w.projection.ToolEntries)-toolsFrom)
	copy(toolsSlice, w.projection.ToolEntries[toolsFrom:])

	return protocol.ChatProjectionDelta{
		Visible: protocol.ChatStepSplice{
			From:  uint32(dirty),
			Steps: visSlice,
		},
		Feed: protocol.ChatFeedSplice{
			From:  uint32(feedFrom),
			Items: feedSlice,
		},
		Tools: protocol.ChatToolSplice{
			From:    uint32(toolsFrom),
			Entries: toolsSlice,
		},
		LatestTodos: w.projection.LatestTodos,
		Telemetry:   w.projection.Telemetry,
	}
}

func (w *ChatWatch) rebuild(latestTokens *protocol.EventTokens) {
	w.results = make(map[int64]protocol.SessionEvent)
	for i := range w.events {
		if callSeq, ok := eventCall(&w.events[i]); ok {
			w.results[callSeq] = cloneSessionEvent(w.events[i])
		}
	}
	w.projection = ProjectChatSession(w.events, latestTokens, w.defaultWindow)
	w.itemStarts = itemStartsOf(&w.projection)
}

func (w *ChatWatch) merge(event *protocol.SessionEvent) chatWatchMerged {
	ev := cloneSessionEvent(*event)
	if len(w.events) == 0 {
		w.events = append(w.events, ev)
		return chatWatchMergedAppended
	}
	last := &w.events[len(w.events)-1]
	if ev.Seq > last.Seq {
		w.events = append(w.events, ev)
		if w.limit > 0 && len(w.events) > w.limit {
			w.events = append([]protocol.SessionEvent(nil), w.events[len(w.events)-w.limit:]...)
			return chatWatchMergedReshaped
		}
		return chatWatchMergedAppended
	}
	at := sort.Search(len(w.events), func(i int) bool { return w.events[i].Seq >= ev.Seq })
	if at < len(w.events) && w.events[at].Seq == ev.Seq {
		if ev.Revision < w.events[at].Revision {
			return chatWatchMergedStale
		}
		if w.events[at].Type != ev.Type || !optInt64Equal(eventCallPtr(&w.events[at]), eventCallPtr(&ev)) {
			w.events[at] = ev
			return chatWatchMergedReshaped
		}
		w.events[at] = ev
		return chatWatchMergedReplaced
	}
	w.events = slices.Insert(w.events, at, ev)
	if w.limit > 0 && len(w.events) > w.limit {
		w.events = append([]protocol.SessionEvent(nil), w.events[len(w.events)-w.limit:]...)
	}
	return chatWatchMergedReshaped
}

func (w *ChatWatch) restep(event *protocol.SessionEvent) int {
	if callSeq, ok := eventCall(event); ok {
		if kept, exists := w.results[callSeq]; exists && kept.Seq > event.Seq {
			return -1
		}
		w.results[callSeq] = cloneSessionEvent(*event)
		at, found := w.visibleIndex(callSeq)
		if !found {
			return -1
		}
		step, ok := w.shown(callSeq)
		if !ok {
			return -1
		}
		w.projection.VisibleSteps[at] = step
		return at
	}
	if isChatHidden(event.Type) {
		return -1
	}
	step, ok := w.shown(event.Seq)
	if !ok {
		return -1
	}
	if at, found := w.visibleIndex(event.Seq); found {
		w.projection.VisibleSteps[at] = step
		return at
	}
	w.projection.VisibleSteps = append(w.projection.VisibleSteps, step)
	return len(w.projection.VisibleSteps) - 1
}

func (w *ChatWatch) shown(seq int64) (protocol.SessionEvent, bool) {
	at := sort.Search(len(w.events), func(i int) bool { return w.events[i].Seq >= seq })
	if at >= len(w.events) || w.events[at].Seq != seq {
		return protocol.SessionEvent{}, false
	}
	step := cloneSessionEvent(w.events[at])
	if step.Type == protocol.SessionEventTypeToolCall {
		if res, ok := w.results[seq]; ok {
			step = mergeToolCallWithResult(step, res)
		}
	}
	return step, true
}

func (w *ChatWatch) visibleIndex(seq int64) (int, bool) {
	steps := w.projection.VisibleSteps
	at := sort.Search(len(steps), func(i int) bool { return steps[i].Seq >= seq })
	if at < len(steps) && steps[at].Seq == seq {
		return at, true
	}
	return -1, false
}

func (w *ChatWatch) refeed(dirty int, heldBy int) int {
	steps := w.projection.VisibleSteps
	if dirty == len(steps) {
		return len(w.projection.FeedItems)
	}
	roots := subagentRoots(steps)
	item := 0
	if dirty > 0 {
		item = w.itemHolding(roots, dirty-1)
	}
	for idx := dirty; idx < len(steps); idx++ {
		if roots[idx] >= 0 {
			if h := w.itemHolding(roots, idx); h < item {
				item = h
			}
		}
	}
	if heldBy >= 0 && heldBy < item {
		item = heldBy
	}
	start := 0
	if item < len(w.itemStarts) {
		start = w.itemStarts[item]
	}
	items, starts := groupChatStepsFromWithRoots(steps, start, roots)
	w.projection.FeedItems = append(w.projection.FeedItems[:item], items...)
	w.itemStarts = append(w.itemStarts[:item], starts...)
	return item
}

func (w *ChatWatch) itemHolding(roots []int, idx int) int {
	at := idx
	if idx >= 0 && idx < len(roots) && roots[idx] >= 0 {
		at = roots[idx]
	}
	// partition_point(|&start| start <= at).saturating_sub(1)
	pp := sort.Search(len(w.itemStarts), func(i int) bool { return w.itemStarts[i] > at })
	if pp == 0 {
		return 0
	}
	return pp - 1
}

func (w *ChatWatch) retool(dirty int) int {
	steps := w.projection.VisibleSteps
	limit := dirty
	if limit > len(steps) {
		limit = len(steps)
	}
	from := 0
	for i := 0; i < limit; i++ {
		if steps[i].Type == protocol.SessionEventTypeToolCall {
			from++
		}
	}
	entries := make([]protocol.ChatToolStepProjection, 0)
	for i := limit; i < len(steps); i++ {
		if steps[i].Type == protocol.SessionEventTypeToolCall {
			entries = append(entries, chatToolEntry(&steps[i]))
		}
	}
	w.projection.ToolEntries = append(w.projection.ToolEntries[:from], entries...)
	return from
}

func itemStartsOf(projection *protocol.ChatSessionProjection) []int {
	_, starts := groupChatStepsFrom(projection.VisibleSteps, 0)
	return starts
}

// ApplyChatDelta applies a ChatProjectionDelta onto a client's ChatSessionProjection.
func ApplyChatDelta(projection *protocol.ChatSessionProjection, delta protocol.ChatProjectionDelta) {
	vFrom := int(delta.Visible.From)
	if vFrom > len(projection.VisibleSteps) {
		vFrom = len(projection.VisibleSteps)
	}
	projection.VisibleSteps = append(projection.VisibleSteps[:vFrom], delta.Visible.Steps...)

	fFrom := int(delta.Feed.From)
	if fFrom > len(projection.FeedItems) {
		fFrom = len(projection.FeedItems)
	}
	projection.FeedItems = append(projection.FeedItems[:fFrom], delta.Feed.Items...)

	tFrom := int(delta.Tools.From)
	if tFrom > len(projection.ToolEntries) {
		tFrom = len(projection.ToolEntries)
	}
	projection.ToolEntries = append(projection.ToolEntries[:tFrom], delta.Tools.Entries...)

	projection.LatestTodos = delta.LatestTodos
	projection.Telemetry = delta.Telemetry
}
