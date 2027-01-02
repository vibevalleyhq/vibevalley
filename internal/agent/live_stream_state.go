package agent

import (
	"slices"
	"sync"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// liveStreamRegistry holds in-flight assistant thinking/text streaming events in memory
// so high-frequency token deltas are visible immediately via SessionEventList and push-wake
// notifications without amplifying SQLite WAL writes every 150ms. Durable SQLite writes
// happen on block/tool/permission/turn boundaries and periodic safety checkpoints.
type liveStreamRegistry struct {
	mu       sync.RWMutex
	sessions map[string]*liveSessionStream
}

type liveSessionStream struct {
	thinking *protocol.SessionEvent
	text     *protocol.SessionEvent
}

func (a *Service) updateLiveStreamEvent(sessionID string, ev protocol.SessionEvent) {
	if a == nil || sessionID == "" {
		return
	}
	cp := ev
	a.liveStreams.mu.Lock()
	if a.liveStreams.sessions == nil {
		a.liveStreams.sessions = make(map[string]*liveSessionStream)
	}
	entry := a.liveStreams.sessions[sessionID]
	if entry == nil {
		entry = &liveSessionStream{}
		a.liveStreams.sessions[sessionID] = entry
	}
	switch ev.Type {
	case protocol.SessionEventTypeAssistantThinking:
		entry.thinking = &cp
	case protocol.SessionEventTypeAssistantMessage:
		entry.text = &cp
	}
	a.liveStreams.mu.Unlock()

	a.notifySessionEvent(sessionID)
}

func (a *Service) clearLiveStream(sessionID string) {
	if a == nil || sessionID == "" {
		return
	}
	a.liveStreams.mu.Lock()
	delete(a.liveStreams.sessions, sessionID)
	a.liveStreams.mu.Unlock()
}

func (a *Service) notifySessionEvent(sessionID string) {
	if a == nil || a.notifySessionEvFn == nil || sessionID == "" {
		return
	}
	a.notifySessionEvFn(sessionID)
}

func mergeLiveStreamEntry(out []protocol.SessionEvent, ev protocol.SessionEvent) ([]protocol.SessionEvent, bool) {
	for j := len(out) - 1; j >= 0; j-- {
		if out[j].Seq == ev.Seq {
			if out[j].Type == ev.Type && ev.Revision >= out[j].Revision {
				out[j] = ev
				return out, true
			}
			return out, false
		}
		if out[j].Seq < ev.Seq {
			break
		}
	}
	return append(out, ev), true
}

func (a *Service) overlayLiveStreamEvents(req protocol.SessionEventListInput, persisted []protocol.SessionEvent, limit int) []protocol.SessionEvent {
	if a == nil || req.BeforeSeq != nil {
		return persisted
	}
	a.liveStreams.mu.RLock()
	entry := a.liveStreams.sessions[req.Id]
	if entry == nil || (entry.thinking == nil && entry.text == nil) {
		a.liveStreams.mu.RUnlock()
		return persisted
	}
	var live [2]protocol.SessionEvent
	n := 0
	if entry.thinking != nil {
		live[n] = *entry.thinking
		n++
	}
	if entry.text != nil {
		live[n] = *entry.text
		n++
	}
	a.liveStreams.mu.RUnlock()

	runFilter := ""
	if req.Run != nil {
		runFilter = *req.Run
	}
	provisionalSeq := int64(0)
	if len(persisted) > 0 && persisted[len(persisted)-1].Seq >= 0 {
		provisionalSeq = persisted[len(persisted)-1].Seq
	}

	out := append([]protocol.SessionEvent(nil), persisted...)
	changed := false
	for i := range n {
		ev := live[i]
		if runFilter != "" && (ev.Run == nil || *ev.Run != runFilter) {
			continue
		}
		if ev.Seq < 0 {
			provisionalSeq++
			ev.Seq = provisionalSeq
		}
		if req.AfterSeq != nil && ev.Seq <= *req.AfterSeq {
			continue
		}
		var updated bool
		out, updated = mergeLiveStreamEntry(out, ev)
		changed = changed || updated
	}
	if !changed {
		return persisted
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
	if req.AfterSeq == nil && limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out
}
