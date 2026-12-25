package projects

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) sendSessionPromptRPC(s *state.App, repo *RepoEntry, text string) {
	pg.sendSessionPromptWithAttachmentsRPC(s, repo, text, nil, true)
}

func (pg *Page) sendSessionPromptWithAttachmentsRPC(s *state.App, repo *RepoEntry, text string, extraAttachments []string, consumeComposer bool) {
	pg.sendSessionPromptToSessionRPC(s, repo, "", text, extraAttachments, consumeComposer)
}

func (pg *Page) sendSessionPromptToSessionRPC(s *state.App, repo *RepoEntry, targetSID string, text string, extraAttachments []string, consumeComposer bool) {
	clean := strings.TrimSpace(text)
	if repo == nil {
		return
	}
	sid := strings.TrimSpace(targetSID)
	if sid == "" {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sid)
	var attachments, attachNames []string
	if consumeComposer {
		attachments, attachNames = pg.readComposerAttachmentsForKeyLocked(targetKey)
	}
	if len(extraAttachments) > 0 {
		attachments = append(attachments, extraAttachments...)
	}
	if clean == "" && len(attachments) == 0 {
		return
	}
	effs := pg.stepTurnLocked(targetKey, turnEvent{
		Kind: turnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Text:        clean,
			Attachments: attachments,
			AttachNames: attachNames,
		},
	})
	if !consumeComposer {
		filtered := effs[:0]
		for _, e := range effs {
			if e.Kind != turnEffClearComposer {
				filtered = append(filtered, e)
			}
		}
		effs = filtered
	}
	pg.runTurnEffects(s, repo, sid, targetKey, effs, false)
}

func (pg *Page) stopSessionRPC(s *state.App, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := intSessionKey(sessionID)
	targetRepo := pg.repoForSessionLocked(sessionID)
	effs := pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvRequestStop})
	if len(effs) == 0 {
		pg.execStopSessionRPC(s, sessionID)
		return
	}
	pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, false)
}

func sessionEventsSignature(events []protocol.SessionEvent) string {
	if len(events) == 0 {
		return "0"
	}
	var h uint64 = 14695981039346656037
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	for _, ev := range events {
		mix(uint64(ev.Seq))
		mix(uint64(ev.Revision))
		mix(uint64(len(ev.Text)))
		if ev.Output != nil {
			mix(uint64(len(*ev.Output)))
		}
		if ev.Ok != nil {
			if *ev.Ok {
				mix(2)
			} else {
				mix(1)
			}
		} else {
			mix(3)
		}
	}
	last := events[len(events)-1]
	return fmt.Sprintf("%d:%d:%x:%s", len(events), last.Seq, h, last.Type)
}

func sessionEndedByEvents(events []protocol.SessionEvent) bool {
	if len(events) == 0 {
		return false
	}
	last := events[len(events)-1]
	return last.Type == protocol.SessionEventTypeRunEnd || last.Type == protocol.SessionEventTypeRunError
}

func (pg *Page) anchorSeqForSession(sessionID string) int64 {
	existing := pg.SessionEvents[sessionID]
	if len(existing) > 4 {
		if anchor := existing[len(existing)-4].Seq - 1; anchor > 0 {
			return anchor
		}
	}
	return 0
}

type polledEventBatch struct {
	hasPage      bool
	page         protocol.SessionEventPage
	usedAfterSeq bool
	ended        bool
	settled      bool
	failed       bool
}

func (pg *Page) drainPendingPolledEvents(s *state.App) {
	if pg == nil {
		return
	}
	pg.asyncBridge().pendingPolledEvents.Range(func(k, _ any) bool {
		sid, ok := k.(string)
		if !ok || sid == "" {
			return true
		}
		raw, loaded := pg.asyncBridge().pendingPolledEvents.LoadAndDelete(sid)
		if !loaded {
			return true
		}
		batch, ok := raw.(*polledEventBatch)
		if !ok || batch == nil {
			return true
		}
		pg.clearSessionEventsLoadingLocked(sid)
		if batch.hasPage {
			pg.applyFetchedSessionEventsOnMain(s, sid, batch.page, batch.usedAfterSeq, batch.ended)
		}
		if batch.failed {
			sessKey := intSessionKey(sid)
			f := pg.turnFactsLocked(sessKey)
			f.LiveActive = false
			f.EventWorking = false
			pg.ensureTurnFactsMapLocked()
			pg.TurnFacts[sessKey] = f
			pg.wakeDomainsFromBackground(s, DomainFeed|DomainNav)
		}
		if batch.settled {
			sessKey := intSessionKey(sid)
			tRepo := pg.repoForSessionLocked(sid)
			sEffs := pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
			pg.runTurnEffects(s, tRepo, sid, sessKey, sEffs, true)
		}
		return true
	})
}

func (pg *Page) fetchSessionEventsAndWake(s *state.App, sessionID string, anchorSeq int64, fromBG bool) (ended bool, callErr bool, nextAnchor int64) {
	nextAnchor = anchorSeq
	if s == nil || s.Bridge == nil || sessionID == "" {
		if !fromBG || (s != nil && s.IsLiveUI()) {
			pg.onMain(s, func() { pg.clearSessionEventsLoadingLocked(sessionID) })
		}
		return false, true, nextAnchor
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(500)
	req := protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	}
	usedAfterSeq := anchorSeq > 0
	if usedAfterSeq {
		a := anchorSeq
		req.AfterSeq = &a
	}
	page, err := s.Bridge.Call(ctx, protocol.OpSessionEventList, req)
	if err != nil {
		if !fromBG || s.IsLiveUI() {
			pg.onMain(s, func() { pg.clearSessionEventsLoadingLocked(sessionID) })
		}
		return false, true, nextAnchor
	}
	if len(page.Events) > 4 {
		if cand := page.Events[len(page.Events)-4].Seq - 1; cand > nextAnchor {
			nextAnchor = cand
		}
	}
	ended = len(page.Events) > 0 && sessionEndedByEvents(page.Events) && !crewHasRunningMembers(page.Crew)
	if fromBG && !s.IsLiveUI() {
		pg.asyncBridge().pendingPolledEvents.Store(sessionID, &polledEventBatch{
			hasPage:      true,
			page:         page,
			usedAfterSeq: usedAfterSeq,
			ended:        ended,
		})
		return ended, false, nextAnchor
	}
	pg.onMain(s, func() {
		pg.clearSessionEventsLoadingLocked(sessionID)
		pg.applyFetchedSessionEventsOnMain(s, sessionID, page, usedAfterSeq, ended)
	})
	return ended, false, nextAnchor
}

func (pg *Page) applyFetchedSessionEventsOnMain(
	s *state.App,
	sessionID string,
	page protocol.SessionEventPage,
	usedAfterSeq bool,
	ended bool,
) {
	if len(page.Events) == 0 {
		firstLoad := pg.markSessionEventsLoadedLocked(sessionID)
		crewChanged := pg.updateSessionCrewLocked(sessionID, page.Crew)
		if firstLoad || crewChanged {
			pg.wakeDomainsFromBackground(s, DomainFeed|DomainComposer)
		}
		return
	}
	firstLoad := pg.markSessionEventsLoadedLocked(sessionID)
	crewChanged := pg.updateSessionCrewLocked(sessionID, page.Crew)
	sessKey := intSessionKey(sessionID)
	wasWorking := pg.isSessionBusyLocked(sessionID)
	existing := pg.SessionEvents[sessionID]
	prevSig := sessionEventsSignature(existing)
	var candidateEvents []protocol.SessionEvent
	if usedAfterSeq && len(existing) > 0 {
		candidateEvents = mergeSessionEventsBySeq(existing, page.Events)
	} else if len(existing) > 0 && len(page.Events) > 0 && existing[0].Seq < page.Events[0].Seq {
		firstTail := page.Events[0].Seq
		prefix := make([]protocol.SessionEvent, 0, len(existing)+len(page.Events))
		for _, ev := range existing {
			if ev.Seq < firstTail {
				prefix = append(prefix, ev)
			}
		}
		candidateEvents = append(prefix, page.Events...)
	} else {
		candidateEvents = page.Events
	}
	nextSig := sessionEventsSignature(candidateEvents)
	changed := prevSig != nextSig
	if changed {
		prevDerived := pg.SessionDerived[sessionID]
		pg.SessionEvents[sessionID] = candidateEvents
		if !usedAfterSeq && (len(existing) == 0 || len(page.Events) == 0 || existing[0].Seq >= page.Events[0].Seq) {
			pg.SessionHasMore[sessionID] = page.HasMore
			if page.OldestSeq != nil && *page.OldestSeq > 0 {
				pg.SessionOldestSeq[sessionID] = *page.OldestSeq
			} else if len(page.Events) > 0 {
				pg.SessionOldestSeq[sessionID] = page.Events[0].Seq
			}
		}
		derived := updateSessionDerivedSnapshotTail(prevDerived, candidateEvents, nextSig)
		pg.storeSessionDerivedLocked(sessionID, derived)
		if !ended {
			curFacts := pg.turnFactsLocked(sessKey)
			_ = pg.stepTurnLocked(sessKey, turnEvent{
				Kind:        turnEvSyncServerFacts,
				EventWork:   derived.eventWorking,
				LiveActive:  curFacts.LiveActive,
				HasEvents:   len(candidateEvents) > 0,
				GatePending: curFacts.GatePending,
			})
		}
	}
	justSettled := ended && (wasWorking || (changed && !firstLoad))
	var settleEffs []turnEffect
	var targetRepo *RepoEntry
	if ended {
		targetRepo = pg.repoForSessionLocked(sessionID)
		settleEffs = pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
	}
	reconcileOptimisticMessages(pg, sessionID, page.Events)
	if justSettled || (changed && !firstLoad) {
		pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	}
	drainedQueue := false
	if len(settleEffs) > 0 {
		for _, e := range settleEffs {
			if e.Kind == turnEffSendRPC {
				drainedQueue = true
			}
		}
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, settleEffs, true)
	}
	if changed || crewChanged || justSettled || firstLoad {
		mask := DomainFeed
		if crewChanged {
			mask |= DomainComposer
		}
		if ended && wasWorking {
			mask |= DomainNav
		}
		if drainedQueue {
			mask |= DomainComposer
		}
		pg.wakeDomainsFromBackground(s, mask)
	}
}

func (pg *Page) ensureStreamPoller(s *state.App, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ab := pg.asyncBridge()
	if pg.StreamSessionID == sessionID && pg.StreamCancel != nil && ab.streamEnded != nil && !ab.streamEnded.Load() {
		return
	}
	if pg.StreamCancel != nil {
		pg.StreamCancel()
		pg.StreamCancel = nil
	}
	interval := pg.StreamPollInterval
	pollCtx, cancel := context.WithCancel(context.Background())
	endedFlag := new(atomic.Bool)
	pg.StreamSessionID = sessionID
	pg.StreamCancel = cancel
	ab.streamEnded = endedFlag
	anchorSeq := pg.anchorSeqForSession(sessionID)

	startSeq := sessionsSliceOf(s).Seq
	wakeCh, unsubWake, hasPush := s.Bridge.SubscribeSessionEvents(sessionID)
	s.Tasks().Go("projects-stream-poll-"+sessionID, func(ctx context.Context) {
		defer endedFlag.Store(true)
		if unsubWake != nil {
			defer unsubWake()
		}
		pollInterval := interval
		if pollInterval <= 0 {
			pollInterval = 200 * time.Millisecond
			if hasPush {
				pollInterval = 1500 * time.Millisecond
			}
		}
		ticker := time.NewTicker(pollInterval)
		defer ticker.Stop()
		var coalesceTimer *time.Timer
		var coalesceCh <-chan time.Time
		stopCoalesce := func() {
			if coalesceTimer != nil {
				coalesceTimer.Stop()
				coalesceTimer = nil
				coalesceCh = nil
			}
		}
		defer stopCoalesce()
		consecutiveErrors := 0
		runPoll := func() bool {
			if route := s.CurrentRoute(); route != "" && route != state.RouteProjects {
				return false
			}
			var ended, callErr bool
			ended, callErr, anchorSeq = pg.fetchSessionEventsAndWake(s, sessionID, anchorSeq, true)
			if ended {
				return true
			}
			if callErr {
				consecutiveErrors++
				if consecutiveErrors >= 5 {
					if !s.IsLiveUI() {
						pg.asyncBridge().pendingPolledEvents.Store(sessionID, &polledEventBatch{failed: true})
					} else {
						pg.onMain(s, func() {
							sessKey := intSessionKey(sessionID)
							f := pg.turnFactsLocked(sessKey)
							f.LiveActive = false
							f.EventWorking = false
							pg.ensureTurnFactsMapLocked()
							pg.TurnFacts[sessKey] = f
							pg.bumpDomains(s, DomainFeed|DomainNav)
						})
					}
					return true
				}
				return false
			}
			consecutiveErrors = 0
			// Stop polling cleanly once Store delivers a fresh snapshot reporting Resting/Closed.
			if pg.isPolledSessionSettled(ctx, pollCtx, s, sessionID, startSeq) {
				_, _, anchorSeq = pg.fetchSessionEventsAndWake(s, sessionID, anchorSeq, true)
				if !s.IsLiveUI() {
					if raw, ok := pg.asyncBridge().pendingPolledEvents.Load(sessionID); ok {
						if prev, ok := raw.(*polledEventBatch); ok && prev != nil {
							cp := *prev
							cp.settled = true
							pg.asyncBridge().pendingPolledEvents.Store(sessionID, &cp)
						}
					} else {
						pg.asyncBridge().pendingPolledEvents.Store(sessionID, &polledEventBatch{settled: true})
					}
				} else {
					pg.onMain(s, func() {
						sessKey := intSessionKey(sessionID)
						tRepo := pg.repoForSessionLocked(sessionID)
						sEffs := pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
						pg.runTurnEffects(s, tRepo, sessionID, sessKey, sEffs, true)
					})
				}
				return true
			}
			return false
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-pollCtx.Done():
				return
			case _, open := <-wakeCh:
				if !open {
					wakeCh = nil
					continue
				}
				if coalesceTimer == nil {
					coalesceTimer = time.NewTimer(32 * time.Millisecond)
					coalesceCh = coalesceTimer.C
				}
			case <-coalesceCh:
				coalesceTimer = nil
				coalesceCh = nil
				if runPoll() {
					return
				}
			case <-ticker.C:
				stopCoalesce()
				if runPoll() {
					return
				}
			}
		}
	})
}

func (pg *Page) isPolledSessionSettled(ctx, pollCtx context.Context, s *state.App, sessionID string, startSeq int64) bool {
	if s == nil || sessionID == "" {
		return false
	}
	if s.IsLiveUI() {
		settledCh := make(chan bool, 1)
		s.UpdateOnMain(func() {
			sl := sessionsSliceOf(s)
			if sl.Seq == startSeq {
				settledCh <- false
				return
			}
			for _, sv := range sl.Sessions {
				if sv.Id == sessionID {
					settledCh <- sv.Phase.Tag != protocol.PhaseKindWorking
					return
				}
			}
			settledCh <- false
		})
		select {
		case settled := <-settledCh:
			return settled
		case <-ctx.Done():
			return false
		case <-pollCtx.Done():
			return false
		}
	}
	if snap := pg.asyncBridge().pollerSessionState.Load(); snap != nil && snap.sessionID == sessionID && snap.seq != startSeq {
		return snap.found && !snap.working
	}
	return false
}

func (pg *Page) stopStreamPoller() {
	cancel := pg.StreamCancel
	pg.StreamCancel = nil
	pg.StreamSessionID = ""
	pg.asyncBridge().streamEnded = nil
	if cancel != nil {
		cancel()
	}
}

func (pg *Page) compactSessionRPC(s *state.App, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	res, err := s.Bridge.Call(ctx, protocol.OpSessionCompact, protocol.SessionCompactInput{Id: sessionID})
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else if res.Summary != nil && *res.Summary != "" {
		pg.SessionStatusNotice = *res.Summary
	} else {
		pg.SessionStatusNotice = locales.ProjectsSessionContextCompacted()
	}
	pg.ux.CompactedSessionID = ""
	if err == nil {
		pg.ux.CompactedSessionID = sessionID
	}
	if err != nil {
		s.NotifyError(locales.ChatCompactNow(), err)
	}
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bumpDomains(s, DomainFeed|DomainComposer)
}

func (pg *Page) refreshActiveRuntimeQuotaRPC(s *state.App, runtimeID string) {
	rtID := strings.TrimSpace(runtimeID)
	if s == nil || s.Bridge == nil || rtID == "" {
		return
	}
	if pg.refreshingRuntimes == nil {
		pg.refreshingRuntimes = make(map[string]bool)
	}
	pg.refreshingRuntimes[rtID] = true
	pg.bumpDomains(s, DomainComposer)
	s.RunAsync("projects-refresh-quota-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()
		info, err := s.Bridge.Call(ctx, protocol.OpRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
		s.UpdateOnMain(func() {
			delete(pg.refreshingRuntimes, rtID)
			if err == nil && info.Id != "" {
				replaced := false
				for i := range pg.Runtimes {
					if sameRuntimeID(pg.Runtimes[i].Id, info.Id) {
						pg.Runtimes[i] = mergeRuntimeObservation(pg.Runtimes[i], info)
						replaced = true
						break
					}
				}
				if !replaced {
					pg.Runtimes = append(pg.Runtimes, info)
				}
			}
			pg.bumpDomains(s, DomainComposer)
		})
	})
}
