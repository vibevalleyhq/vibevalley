package projects

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) sendSessionPromptRPC(s *shell.Shell, repo *RepoEntry, text string) {
	pg.sendSessionPromptWithAttachmentsRPC(s, repo, text, nil, true)
}

func (pg *Page) sendSessionPromptWithAttachmentsRPC(s *shell.Shell, repo *RepoEntry, text string, extraAttachments []string, consumeComposer bool) {
	pg.sendSessionPromptToSessionRPC(s, repo, "", text, extraAttachments, consumeComposer)
}

func (pg *Page) sendSessionPromptToSessionRPC(s *shell.Shell, repo *RepoEntry, targetSID string, text string, extraAttachments []string, consumeComposer bool) {
	clean := strings.TrimSpace(text)
	if repo == nil {
		return
	}
	pg.mu.Lock()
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
		pg.mu.Unlock()
		return
	}
	effs := pg.stepTurnLocked(targetKey, TurnEvent{
		Kind: TurnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Text:        clean,
			Attachments: attachments,
			AttachNames: attachNames,
		},
	})
	pg.mu.Unlock()
	if !consumeComposer {
		filtered := effs[:0]
		for _, e := range effs {
			if e.Kind != TurnEffClearComposer {
				filtered = append(filtered, e)
			}
		}
		effs = filtered
	}
	pg.runTurnEffects(s, repo, sid, targetKey, effs, false)
}

func (pg *Page) stopSessionRPC(s *shell.Shell, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := SessionKey(sessionID)
	pg.mu.Lock()
	targetRepo := pg.repoForSessionLocked(sessionID)
	effs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvRequestStop})
	pg.mu.Unlock()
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

func (pg *Page) fetchSessionEventsAndWake(s *shell.Shell, sessionID string) (ended bool, callErr bool) {
	defer func() {
		if sessionID != "" {
			pg.mu.Lock()
			delete(pg.SessionEventsLoading, sessionID)
			pg.mu.Unlock()
		}
	}()
	if s == nil || s.Bridge == nil || sessionID == "" {
		return false, true
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(500)
	req := protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	}
	pg.mu.Lock()
	existingBefore := pg.SessionEvents[sessionID]
	var usedAfterSeq bool
	if len(existingBefore) > 4 {
		anchorSeq := existingBefore[len(existingBefore)-4].Seq - 1
		if anchorSeq > 0 {
			req.AfterSeq = &anchorSeq
			usedAfterSeq = true
		}
	}
	pg.mu.Unlock()
	page, _, err := bridge.CallTyped[protocol.SessionEventPage](ctx, s.Bridge, protocol.EndpointSessionEventList.Op(), req)
	if err != nil {
		return false, true
	}
	if len(page.Events) == 0 {
		pg.mu.Lock()
		firstLoad := pg.markSessionEventsLoadedLocked(sessionID)
		crewChanged := pg.updateSessionCrewLocked(sessionID, page.Crew)
		crewActive := crewHasRunningMembers(page.Crew)
		pg.mu.Unlock()
		if firstLoad || crewChanged {
			pg.wakeDomainsFromBackground(s, DomainFeed|DomainComposer)
		}
		return !crewActive && false, false
	}
	ended = sessionEndedByEvents(page.Events) && !crewHasRunningMembers(page.Crew)
	pg.mu.Lock()
	firstLoad := pg.markSessionEventsLoadedLocked(sessionID)
	crewChanged := pg.updateSessionCrewLocked(sessionID, page.Crew)
	sessKey := SessionKey(sessionID)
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
	var finalEvents []protocol.SessionEvent
	var finalSig string
	var prevDerived *sessionDerivedSnapshot
	if changed {
		prevDerived = pg.SessionDerived[sessionID]
		pg.SessionEvents[sessionID] = candidateEvents
		if !usedAfterSeq && (len(existing) == 0 || len(page.Events) == 0 || existing[0].Seq >= page.Events[0].Seq) {
			pg.SessionHasMore[sessionID] = page.HasMore
			if page.OldestSeq != nil && *page.OldestSeq > 0 {
				pg.SessionOldestSeq[sessionID] = *page.OldestSeq
			} else if len(page.Events) > 0 {
				pg.SessionOldestSeq[sessionID] = page.Events[0].Seq
			}
		}
		finalEvents = append([]protocol.SessionEvent(nil), candidateEvents...)
		finalSig = nextSig
	}
	justSettled := ended && (wasWorking || (changed && !firstLoad))
	var settleEffs []TurnEffect
	var targetRepo *RepoEntry
	if ended {
		targetRepo = pg.repoForSessionLocked(sessionID)
		settleEffs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
	}
	pg.mu.Unlock()
	if changed && finalSig != "" {
		derived := updateSessionDerivedSnapshotTail(prevDerived, finalEvents, finalSig)
		pg.mu.Lock()
		if sessionEventsSignature(pg.SessionEvents[sessionID]) == finalSig {
			pg.storeSessionDerivedLocked(sessionID, derived)
			if !ended {
				curFacts := pg.turnFactsLocked(sessKey)
				_ = pg.stepTurnLocked(sessKey, TurnEvent{
					Kind:        TurnEvSyncServerFacts,
					EventWork:   derived.eventWorking,
					LiveActive:  curFacts.LiveActive,
					HasEvents:   len(finalEvents) > 0,
					GatePending: curFacts.GatePending,
				})
			}
		}
		pg.mu.Unlock()
	}
	reconcileOptimisticMessages(pg, sessionID, page.Events)
	if justSettled || (changed && !firstLoad) {
		pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	}
	drainedQueue := false
	if len(settleEffs) > 0 {
		for _, e := range settleEffs {
			if e.Kind == TurnEffSendRPC {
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
	return ended, false
}

func (pg *Page) ensureStreamPoller(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	pg.mu.Lock()
	if pg.StreamSessionID == sessionID && pg.StreamCancel != nil {
		pg.mu.Unlock()
		return
	}
	if pg.StreamCancel != nil {
		pg.StreamCancel()
		pg.StreamCancel = nil
	}
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	interval := pg.StreamPollInterval
	pollCtx, cancel := context.WithCancel(context.Background())
	pg.StreamSessionID = sessionID
	pg.StreamCancel = cancel
	tg := pg.StreamTasks
	pg.mu.Unlock()

	startSeq := s.Bridge.Sessions().Seq
	wakeCh, unsubWake, hasPush := s.Bridge.SubscribeSessionEvents(sessionID)
	tg.Go("projects-stream-poll-"+sessionID, func(ctx context.Context) {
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
		defer func() {
			pg.mu.Lock()
			if pg.StreamSessionID == sessionID {
				pg.StreamSessionID = ""
				pg.StreamCancel = nil
			}
			pg.mu.Unlock()
		}()
		consecutiveErrors := 0
		runPoll := func() bool {
			if route := s.CurrentRoute(); route != "" && route != shell.RouteProjects {
				return false
			}
			ended, callErr := pg.fetchSessionEventsAndWake(s, sessionID)
			if ended {
				return true
			}
			if callErr {
				consecutiveErrors++
				if consecutiveErrors >= 5 {
					pg.mu.Lock()
					sessKey := SessionKey(sessionID)
					f := pg.turnFactsLocked(sessKey)
					f.LiveActive = false
					f.EventWorking = false
					pg.ensureTurnFactsMapLocked()
					pg.TurnFacts[sessKey] = f
					pg.mu.Unlock()
					pg.wakeDomainsFromBackground(s, DomainFeed|DomainNav)
					return true
				}
				return false
			}
			consecutiveErrors = 0
			// Stop polling cleanly once Bridge delivers a fresh snapshot reporting Resting/Closed.
			sessSlice := s.Bridge.Sessions()
			if sessSlice.Seq != startSeq {
				for _, sv := range sessSlice.Sessions {
					if sv.Id == sessionID && sv.Phase.Tag != protocol.PhaseKindWorking {
						_, _ = pg.fetchSessionEventsAndWake(s, sessionID)
						sessKey := SessionKey(sessionID)
						pg.mu.Lock()
						tRepo := pg.repoForSessionLocked(sessionID)
						sEffs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
						pg.mu.Unlock()
						pg.runTurnEffects(s, tRepo, sessionID, sessKey, sEffs, true)
						return true
					}
				}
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

func (pg *Page) stopStreamPoller() {
	pg.mu.Lock()
	cancel := pg.StreamCancel
	pg.StreamCancel = nil
	pg.StreamSessionID = ""
	pg.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (pg *Page) compactSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	res, err := shell.CallRPC[protocol.SessionCompactResult](ctx, s, protocol.EndpointSessionCompact, protocol.SessionCompactInput{Id: sessionID})
	pg.mu.Lock()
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
	pg.mu.Unlock()
	if err != nil {
		s.NotifyError(locales.ChatCompactNow(), err)
	}
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bumpDomains(s, DomainFeed|DomainComposer)
}

func (pg *Page) refreshRuntimesRPC(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.mu.Lock()
	activeRT := strings.TrimSpace(pg.ActiveRuntime)
	pg.mu.Unlock()

	s.RunAsync("projects-refresh-runtimes", func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var refreshedActive *protocol.RuntimeInfo
		if activeRT != "" {
			if s.Store != nil && s.Store.Catalog != nil {
				if info, err := s.Store.Catalog.RefreshRuntime(ctx, activeRT); err == nil {
					refreshedActive = &info
				}
			} else if info, err := shell.CallRPC[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: activeRT}); err == nil {
				refreshedActive = &info
			}
		}
		var runtimes []protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			runtimes, err = s.Store.Catalog.RefreshRuntimes(ctx)
		} else {
			runtimes, err = shell.CallRPC[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeList, nil)
		}
		if err != nil {
			return
		}
		if refreshedActive != nil {
			for i := range runtimes {
				if sameRuntimeID(runtimes[i].Id, refreshedActive.Id) {
					runtimes[i] = *refreshedActive
				}
			}
			if s.Store != nil && s.Store.Catalog != nil {
				s.Store.Catalog.UpsertRuntime(*refreshedActive)
			}
		}
		pg.mu.Lock()
		pg.Runtimes = runtimes
		prevRT := pg.ActiveRuntime
		if rtID, defModel := PickPreferredRuntime(runtimes, pg.ActiveRuntime, pg.UserPickedRuntime); rtID != "" {
			pg.ActiveRuntime = rtID
			if !pg.UserPickedRuntime && (pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRT)) {
				pg.ActivePermissionMode = defaultPermissionModeForRuntime(rtID)
			}
			if defModel != "" && (!pg.UserPickedRuntime || pg.ActiveModel == "" || !RuntimeHasModel(runtimes, rtID, pg.ActiveModel)) {
				pg.ActiveModel = defModel
			}
		}
		pg.SessionStatusNotice = fmt.Sprintf("%s (%d)", locales.ProjectsRefreshedRuntimes(), len(runtimes))
		pg.mu.Unlock()
		s.UpdateOnMain(func() {
			pg.bumpDomains(s, DomainComposer|DomainFeed)
		})
	})
}

func (pg *Page) refreshActiveRuntimeQuotaRPC(s *shell.Shell, runtimeID string) {
	rtID := strings.TrimSpace(runtimeID)
	if s == nil || s.Bridge == nil || rtID == "" {
		return
	}
	s.RunAsync("projects-refresh-quota-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var info protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			info, err = s.Store.Catalog.RefreshRuntime(ctx, rtID)
		} else {
			info, err = shell.CallRPC[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
		}
		if err != nil || info.Id == "" {
			return
		}
		pg.mu.Lock()
		replaced := false
		for i := range pg.Runtimes {
			if sameRuntimeID(pg.Runtimes[i].Id, info.Id) {
				pg.Runtimes[i] = info
				replaced = true
				break
			}
		}
		if !replaced {
			pg.Runtimes = append(pg.Runtimes, info)
		}
		pg.mu.Unlock()
		s.UpdateOnMain(func() {
			pg.bumpDomains(s, DomainComposer)
		})
	})
}
