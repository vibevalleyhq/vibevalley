package views

import (
	"context"
	"encoding/json"

	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/kit/core"
)

func (st *projectsViewState) fetchSessionEventsDeltaAndWake(s *shell.Shell, sessionID string, afterSeq int64) {
	defer func() {
		if sessionID != "" {
			st.mu.Lock()
			delete(st.SessionEventsLoading, sessionID)
			st.mu.Unlock()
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
	st.mu.Lock()
	wasWorking := st.SessionWorking[sessionID]
	existing := st.SessionEvents[sessionID]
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
		st.SessionEvents[sessionID] = existing
		finalEvents = append([]protocol.SessionEvent(nil), existing...)
	}
	justSettled := ended && (wasWorking || added)
	var nextQueued string
	var targetRepo *projectRepoEntry
	if ended {
		st.SessionWorking[sessionID] = false
		sessKey := "sess:" + sessionID
		activeKey := st.ActiveSessionUIKey
		if activeKey == "" {
			activeKey = st.activeSessionKeyLocked()
		}
		if activeKey == sessKey && len(st.QueuedPrompts) > 0 {
			nextQueued = st.QueuedPrompts[0]
			st.QueuedPrompts = st.QueuedPrompts[1:]
			if ui := st.SessionUI[sessKey]; ui != nil {
				ui.QueuedPrompts = append([]string(nil), st.QueuedPrompts...)
			}
			targetRepo = st.repoForSessionLocked(sessionID)
		} else if ui := st.SessionUI[sessKey]; ui != nil && len(ui.QueuedPrompts) > 0 {
			nextQueued = ui.QueuedPrompts[0]
			ui.QueuedPrompts = ui.QueuedPrompts[1:]
			targetRepo = st.repoForSessionLocked(sessionID)
		}
	}
	st.mu.Unlock()
	if !added && !justSettled {
		return
	}
	if added {
		finalSig := sessionEventsSignature(finalEvents)
		derived := computeSessionDerivedSnapshot(finalEvents, finalSig)
		st.mu.Lock()
		if sessionEventsSignature(st.SessionEvents[sessionID]) == finalSig {
			st.storeSessionDerivedLocked(sessionID, derived)
		}
		st.mu.Unlock()
	}
	reconcileOptimisticMessages(st, sessionID, page.Events)
	st.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	if nextQueued != "" && targetRepo != nil {
		st.runBackgroundTask("chat-queue-drain-"+sessionID, func(context.Context) {
			st.sendSessionPromptToSessionRPC(s, targetRepo, sessionID, nextQueued, nil, false)
		})
	}
	mask := projDomainFeed
	if ended && wasWorking {
		mask |= projDomainNav
	}
	if nextQueued != "" {
		mask |= projDomainComposer
	}
	st.wakeDomainsFromBackground(s, mask)
}

func (st *projectsViewState) syncLiveSessionStreaming(s *shell.Shell, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		st.stopStreamPoller()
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

	st.mu.Lock()
	wasWorking := st.SessionWorking[sessionID]
	seqChanged := sessSlice.Seq != st.LastSessionsSeq
	if seqChanged {
		st.LastSessionsSeq = sessSlice.Seq
		if bridgeFound && !bridgeWorking {
			st.SessionWorking[sessionID] = false
		}
	}
	settledTurn := wasWorking && bridgeFound && !bridgeWorking
	alreadyLoaded := st.SessionEventsLoaded[sessionID]
	alreadyLoading := st.SessionEventsLoading[sessionID]
	needInitialLoad := !alreadyLoaded && !alreadyLoading
	var afterSeq int64
	if alreadyLoaded && len(st.SessionEvents[sessionID]) > 0 {
		afterSeq = st.SessionEvents[sessionID][len(st.SessionEvents[sessionID])-1].Seq
	}
	needDeltaSync := seqChanged && !needInitialLoad && !alreadyLoading && (bridgeWorking || wasWorking || settledTurn)
	if needInitialLoad || needDeltaSync {
		if st.SessionEventsLoading == nil {
			st.SessionEventsLoading = make(map[string]bool)
		}
		st.SessionEventsLoading[sessionID] = true
	}
	working := bridgeWorking || st.SessionWorking[sessionID]
	if st.StreamTasks == nil {
		st.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := st.StreamTasks
	st.mu.Unlock()

	if !platform.IsAppRunning() && needInitialLoad {
		st.loadSessionEventsRPC(s, sessionID)
		st.mu.Lock()
		delete(st.SessionEventsLoading, sessionID)
		st.mu.Unlock()
	} else if needInitialLoad {
		tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
			_, _ = st.fetchSessionEventsAndWake(s, sessionID)
		})
	} else if needDeltaSync {
		if afterSeq > 0 {
			tg.Go("projects-sse-delta-"+sessionID, func(_ context.Context) {
				st.fetchSessionEventsDeltaAndWake(s, sessionID, afterSeq)
			})
		} else {
			tg.Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
				_, _ = st.fetchSessionEventsAndWake(s, sessionID)
			})
		}
	}
	if settledTurn {
		st.notifySessionEventsSettled(s, sessionID, nil, true)
	}
	if working {
		st.ensureStreamPoller(s, sessionID)
	} else {
		st.stopStreamPoller()
	}
	return working
}
