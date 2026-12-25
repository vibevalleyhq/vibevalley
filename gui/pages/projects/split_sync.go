package projects

import (
	"context"

	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func (pg *Page) fetchSessionEventsDeltaAndWake(s *state.App, sessionID string, afterSeq int64) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		pg.onMain(s, func() { pg.clearSessionEventsLoadingLocked(sessionID) })
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	page, err := s.Bridge.Call(ctx, protocol.OpSessionEventList, protocol.SessionEventListInput{
		Id:       sessionID,
		AfterSeq: &afterSeq,
		Limit:    &limit,
	})
	if err != nil || len(page.Events) == 0 {
		pg.onMain(s, func() { pg.clearSessionEventsLoadingLocked(sessionID) })
		return
	}
	ended := sessionEndedByEvents(page.Events)
	pg.onMain(s, func() {
		pg.clearSessionEventsLoadingLocked(sessionID)
		sessKey := intSessionKey(sessionID)
		wasWorking := pg.isSessionBusyLocked(sessionID)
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
		if added {
			pg.SessionEvents[sessionID] = existing
			finalSig := sessionEventsSignature(existing)
			derived := computeSessionDerivedSnapshot(existing, finalSig)
			pg.storeSessionDerivedLocked(sessionID, derived)
			if !ended {
				curFacts := pg.turnFactsLocked(sessKey)
				_ = pg.stepTurnLocked(sessKey, turnEvent{
					Kind:        turnEvSyncServerFacts,
					EventWork:   derived.eventWorking,
					LiveActive:  curFacts.LiveActive,
					HasEvents:   len(existing) > 0,
					GatePending: curFacts.GatePending,
				})
			}
		}
		justSettled := ended && (wasWorking || added)
		var settleEffs []turnEffect
		var targetRepo *RepoEntry
		if ended {
			targetRepo = pg.repoForSessionLocked(sessionID)
			settleEffs = pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
		}
		if !added && !justSettled && len(settleEffs) == 0 {
			return
		}
		reconcileOptimisticMessages(pg, sessionID, page.Events)
		pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
		drainedQueue := false
		if len(settleEffs) > 0 {
			for _, e := range settleEffs {
				if e.Kind == turnEffSendRPC {
					drainedQueue = true
				}
			}
			pg.runTurnEffects(s, targetRepo, sessionID, sessKey, settleEffs, true)
		}
		mask := DomainFeed
		if ended && wasWorking {
			mask |= DomainNav
		}
		if drainedQueue {
			mask |= DomainComposer
		}
		pg.wakeDomainsFromBackground(s, mask)
	})
}

func (pg *Page) syncLiveSessionStreaming(s *state.App, sessionID string) bool {
	pg.drainPendingPolledEvents(s)
	if s == nil || s.Bridge == nil || sessionID == "" {
		pg.stopStreamPoller()
		return false
	}
	sessSlice := sessionsSliceOf(s)
	var bridgeWorking, bridgeFound bool
	for _, sv := range sessSlice.Sessions {
		if sv.Id == sessionID {
			bridgeFound = true
			bridgeWorking = sv.Phase.Tag == protocol.PhaseKindWorking
			break
		}
	}
	pg.asyncBridge().pollerSessionState.Store(&polledSessionPhase{
		sessionID: sessionID,
		seq:       sessSlice.Seq,
		found:     bridgeFound,
		working:   bridgeWorking,
	})

	sessKey := intSessionKey(sessionID)
	wasWorking := pg.isSessionBusyLocked(sessionID)
	seqChanged := sessSlice.Seq != pg.LastSessionsSeq
	var settleEffs []turnEffect
	var targetRepo *RepoEntry
	if seqChanged {
		pg.LastSessionsSeq = sessSlice.Seq
		if bridgeFound && !bridgeWorking && wasWorking {
			targetRepo = pg.repoForSessionLocked(sessionID)
			settleEffs = pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
		}
	}
	if bridgeFound && bridgeWorking {
		curFacts := pg.turnFactsLocked(sessKey)
		_ = pg.stepTurnLocked(sessKey, turnEvent{
			Kind:        turnEvSyncServerFacts,
			EventWork:   curFacts.EventWorking,
			LiveActive:  true,
			HasEvents:   curFacts.HasEvents || len(pg.SessionEvents[sessionID]) > 0,
			GatePending: curFacts.GatePending,
		})
	}
	settledTurn := wasWorking && bridgeFound && !bridgeWorking
	evStatus := pg.SessionEventsStatus[sessionID]
	alreadyLoaded := evStatus.Loaded
	alreadyLoading := evStatus.Busy()
	needInitialLoad := evStatus.CanAutoFetch()
	var afterSeq int64
	if alreadyLoaded && len(pg.SessionEvents[sessionID]) > 0 {
		afterSeq = pg.SessionEvents[sessionID][len(pg.SessionEvents[sessionID])-1].Seq
	}
	anchorSeq := pg.anchorSeqForSession(sessionID)
	needDeltaSync := seqChanged && !needInitialLoad && !alreadyLoading && (bridgeWorking || wasWorking || settledTurn)
	if needInitialLoad || needDeltaSync {
		pg.beginSessionEventsLoadingLocked(sessionID)
	}
	working := bridgeWorking || pg.isSessionBusyLocked(sessionID)
	if len(settleEffs) > 0 {
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, settleEffs, true)
	}

	liveAsync := s.IsLiveUI()
	if !liveAsync && needInitialLoad {
		pg.loadSessionEventsRPC(s, sessionID)
		pg.clearSessionEventsLoadingLocked(sessionID)
	} else if !liveAsync && needDeltaSync {
		if afterSeq > 0 {
			pg.fetchSessionEventsDeltaAndWake(s, sessionID, afterSeq)
		} else {
			_, _, _ = pg.fetchSessionEventsAndWake(s, sessionID, anchorSeq, false)
		}
	} else if needInitialLoad {
		s.Tasks().Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
			_, _, _ = pg.fetchSessionEventsAndWake(s, sessionID, anchorSeq, true)
		})
	} else if needDeltaSync {
		if afterSeq > 0 {
			s.Tasks().Go("projects-sse-delta-"+sessionID, func(_ context.Context) {
				pg.fetchSessionEventsDeltaAndWake(s, sessionID, afterSeq)
			})
		} else {
			s.Tasks().Go("projects-sse-sync-"+sessionID, func(_ context.Context) {
				_, _, _ = pg.fetchSessionEventsAndWake(s, sessionID, anchorSeq, true)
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
