package projects

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) fetchSessionEventsDeltaAndWake(s *shell.Shell, sessionID string, afterSeq int64) {
	defer func() {
		if sessionID != "" {
			pg.mu.Lock()
			delete(pg.SessionEventsLoading, sessionID)
			pg.mu.Unlock()
		}
	}()
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:       sessionID,
		AfterSeq: &afterSeq,
		Limit:    &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil || len(page.Events) == 0 {
		return
	}
	ended := sessionEndedByEvents(page.Events)
	pg.mu.Lock()
	wasWorking := pg.SessionWorking[sessionID]
	existing := pg.SessionEvents[sessionID]
	var lastSeq int64
	if len(existing) > 0 {
		lastSeq = existing[len(existing)-1].Seq
	}
	added := false
	for _, ev := range page.Events {
		if ev.Seq > lastSeq {
			existing = append(existing, ev)
			lastSeq = ev.Seq
			added = true
		}
	}
	var finalEvents []protocol.SessionEvent
	if added {
		pg.SessionEvents[sessionID] = existing
		finalEvents = append([]protocol.SessionEvent(nil), existing...)
	}
	justSettled := ended && (wasWorking || added)
	var nextQueued string
	var targetRepo *RepoEntry
	if ended {
		pg.SessionWorking[sessionID] = false
		sessKey := "sess:" + sessionID
		activeKey := pg.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = pg.activeSessionKeyLocked()
		}
		if activeKey == sessKey && len(pg.QueuedPrompts) > 0 {
			nextQueued = pg.QueuedPrompts[0]
			pg.QueuedPrompts = pg.QueuedPrompts[1:]
			if ui := pg.SessionUI[sessKey]; ui != nil {
				ui.QueuedPrompts = append([]string(nil), pg.QueuedPrompts...)
			}
			targetRepo = pg.repoForSessionLocked(sessionID)
		} else if ui := pg.SessionUI[sessKey]; ui != nil && len(ui.QueuedPrompts) > 0 {
			nextQueued = ui.QueuedPrompts[0]
			ui.QueuedPrompts = ui.QueuedPrompts[1:]
			targetRepo = pg.repoForSessionLocked(sessionID)
		}
	}
	pg.mu.Unlock()
	if !added && !justSettled {
		return
	}
	if added {
		finalSig := sessionEventsSignature(finalEvents)
		derived := computeSessionDerivedSnapshot(finalEvents, finalSig)
		pg.mu.Lock()
		if sessionEventsSignature(pg.SessionEvents[sessionID]) == finalSig {
			pg.storeSessionDerivedLocked(sessionID, derived)
		}
		pg.mu.Unlock()
	}
	reconcileOptimisticMessages(pg, sessionID, page.Events)
	pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	if nextQueued != "" && targetRepo != nil {
		pg.runBackgroundTask("chat-queue-drain-"+sessionID, func(context.Context) {
			pg.sendSessionPromptToSessionRPC(s, targetRepo, sessionID, nextQueued, nil, false)
		})
	}
	mask := DomainFeed
	if ended && wasWorking {
		mask |= DomainNav
	}
	if nextQueued != "" {
		mask |= DomainComposer
	}
	pg.wakeDomainsFromBackground(s, mask)
}

func (pg *Page) syncLiveSessionStreaming(s *shell.Shell, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		pg.stopStreamPoller()
		return false
	}
	sessSlice := s.Bridge.Sessions()
	var bridgeWorking, bridgeFound bool
	for _, sv := range sessSlice.Sessions {
		if sv.Id == sessionID {
			bridgeFound = true
			bridgeWorking = sv.Phase.Tag == protocol.PhaseKindWorking
			break
		}
	}

	pg.mu.Lock()
	wasWorking := pg.SessionWorking[sessionID]
	seqChanged := sessSlice.Seq != pg.LastSessionsSeq
	if seqChanged {
		pg.LastSessionsSeq = sessSlice.Seq
		if bridgeFound && !bridgeWorking {
			pg.SessionWorking[sessionID] = false
		}
	}
	settledTurn := wasWorking && bridgeFound && !bridgeWorking
	alreadyLoaded := pg.SessionEventsLoaded[sessionID]
	alreadyLoading := pg.SessionEventsLoading[sessionID]
	needInitialLoad := !alreadyLoaded && !alreadyLoading
	var afterSeq int64
	if alreadyLoaded && len(pg.SessionEvents[sessionID]) > 0 {
		afterSeq = pg.SessionEvents[sessionID][len(pg.SessionEvents[sessionID])-1].Seq
	}
	needDeltaSync := seqChanged && !needInitialLoad && !alreadyLoading && (bridgeWorking || wasWorking || settledTurn)
	if needInitialLoad || needDeltaSync {
		if pg.SessionEventsLoading == nil {
			pg.SessionEventsLoading = make(map[string]bool)
		}
		pg.SessionEventsLoading[sessionID] = true
	}
	working := bridgeWorking || pg.SessionWorking[sessionID]
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := pg.StreamTasks
	pg.mu.Unlock()

	if !platform.IsAppRunning() && needInitialLoad {
		pg.loadSessionEventsRPC(s, sessionID)
		pg.mu.Lock()
		delete(pg.SessionEventsLoading, sessionID)
		pg.mu.Unlock()
	} else if needInitialLoad {
		tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
			_, _ = pg.fetchSessionEventsAndWake(s, sessionID)
		})
	} else if needDeltaSync {
		if afterSeq > 0 {
			tg.Go("projects-sse-delta-"+sessionID, func(_ context.Context) {
				pg.fetchSessionEventsDeltaAndWake(s, sessionID, afterSeq)
			})
		} else {
			tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
				_, _ = pg.fetchSessionEventsAndWake(s, sessionID)
			})
		}
	}
	if settledTurn {
		pg.notifySessionEventsSettled(s, sessionID, nil, true)
	}
	if working {
		pg.ensureStreamPoller(s, sessionID)
	} else {
		pg.stopStreamPoller()
	}
	return working
}
