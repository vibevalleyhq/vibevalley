package projects

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/syntax"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) sendSessionPrompt(s *shell.Shell, repo *RepoEntry, text string) {
	pg.sendSessionPromptToSession(s, repo, "", text, nil, true)
}

func (pg *Page) sendSessionPromptToSession(s *shell.Shell, repo *RepoEntry, targetSID string, text string, extraAttachments []string, consumeComposer bool) {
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

func (pg *Page) stopSession(s *shell.Shell, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := SessionKey(sessionID)
	pg.mu.Lock()
	targetRepo := pg.repoForSessionLocked(sessionID)
	effs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvRequestStop})
	pg.mu.Unlock()
	if len(effs) == 0 {
		pg.execStopSession(s, sessionID)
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
	for _, ev := range slices.Backward(events) {
		switch ev.Type {
		case protocol.SessionEventTypeRunEnd, protocol.SessionEventTypeRunError:
			return true
		case protocol.SessionEventTypeRunStart, protocol.SessionEventTypeUserMessage:
			return false
		}
	}
	return false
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
	ctx, cancel := serverCallTimeout()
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

func (pg *Page) settleSessionAndDrain(s *shell.Shell, sessionID string, fromBackground bool) (drainedQueue, stillActive bool) {
	sessKey := SessionKey(sessionID)
	pg.mu.Lock()
	targetRepo := pg.repoForSessionLocked(sessionID)
	effs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
	stillActive = pg.isSessionBusyLocked(sessionID) || pg.hasArmedQueueLocked(sessionID)
	pg.mu.Unlock()
	for _, e := range effs {
		if e.Kind == TurnEffSendRPC {
			drainedQueue = true
		}
	}
	if len(effs) > 0 {
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, fromBackground)
	}
	return drainedQueue, stillActive
}

func (pg *Page) ensureStreamPoller(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	pg.mu.Lock()
	if pg.StreamPollers == nil {
		pg.StreamPollers = make(map[string]*sessionPollerEntry)
	}
	if existing := pg.StreamPollers[sessionID]; existing != nil && existing.cancel != nil {
		pg.mu.Unlock()
		return
	}
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	interval := pg.StreamPollInterval
	pollCtx, cancel := context.WithCancel(context.Background())
	pg.StreamPollerGen++
	myGen := pg.StreamPollerGen
	pg.StreamPollers[sessionID] = &sessionPollerEntry{gen: myGen, cancel: cancel}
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
			if cur := pg.StreamPollers[sessionID]; cur != nil && cur.gen == myGen {
				delete(pg.StreamPollers, sessionID)
			}
			pg.mu.Unlock()
		}()
		consecutiveErrors := 0
		runPoll := func() bool {
			pg.mu.Lock()
			armedQueue := pg.hasArmedQueueLocked(sessionID)
			pg.mu.Unlock()
			if route := s.CurrentRoute(); route != "" && route != shell.RouteProjects && !armedQueue {
				return false
			}
			ended, callErr := pg.fetchSessionEventsAndWake(s, sessionID)
			if ended {
				// If draining a queued prompt just started the next turn (or an armed item
				// is still queued), keep polling instead of exiting and racing ensureStreamPoller!
				pg.mu.Lock()
				stillActive := pg.isSessionBusyLocked(sessionID) || pg.hasArmedQueueLocked(sessionID)
				pg.mu.Unlock()
				if stillActive {
					startSeq = s.Bridge.Sessions().Seq
					return false
				}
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
			// Stop polling cleanly once Bridge reports Resting/Closed (or drain any armed queued prompt).
			sessSlice := s.Bridge.Sessions()
			pg.mu.Lock()
			armedNow := pg.hasArmedQueueLocked(sessionID)
			pg.mu.Unlock()
			if sessSlice.Seq != startSeq || armedNow {
				for _, sv := range sessSlice.Sessions {
					if sv.Id == sessionID && sv.Phase.Tag != protocol.PhaseKindWorking {
						_, _ = pg.fetchSessionEventsAndWake(s, sessionID)
						_, stillActive := pg.settleSessionAndDrain(s, sessionID, true)
						if stillActive {
							startSeq = sessSlice.Seq
							return false
						}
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

func (pg *Page) stopStreamPollerFor(sessionID string) {
	if sessionID == "" {
		return
	}
	pg.mu.Lock()
	var cancel context.CancelFunc
	if cur := pg.StreamPollers[sessionID]; cur != nil {
		cancel = cur.cancel
		delete(pg.StreamPollers, sessionID)
	}
	pg.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (pg *Page) stopStreamPoller() {
	pg.mu.Lock()
	var cancels []context.CancelFunc
	for id, cur := range pg.StreamPollers {
		if cur != nil && cur.cancel != nil {
			cancels = append(cancels, cur.cancel)
		}
		delete(pg.StreamPollers, id)
	}
	pg.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (pg *Page) compactSession(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := serverCallTimeout()
	defer cancel()
	res, err := shell.CallServer[protocol.SessionCompactResult](ctx, s, protocol.EndpointSessionCompact, protocol.SessionCompactInput{Id: sessionID})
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
	pg.loadSessionEvents(s, sessionID)
	pg.bumpDomains(s, DomainFeed|DomainComposer)
}

func (pg *Page) refreshActiveRuntimeQuota(s *shell.Shell, runtimeID string) {
	rtID := strings.TrimSpace(runtimeID)
	if s == nil || s.Bridge == nil || rtID == "" {
		return
	}
	s.RunBackground("projects-refresh-quota-"+rtID, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, 35*time.Second)
		defer cancel()

		var info protocol.RuntimeInfo
		var err error
		if s.Store != nil && s.Store.Catalog != nil {
			info, err = s.Store.Catalog.RefreshRuntime(ctx, rtID)
		} else {
			info, err = shell.CallServer[protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, protocol.RuntimeRefreshInput{Id: rtID})
		}
		if err != nil || info.Id == "" {
			return
		}
		pg.mu.Lock()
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
		pg.mu.Unlock()
		s.UpdateOnMain(func() {
			pg.bumpDomains(s, DomainComposer)
		})
	})
}

// A failed workspace open never creates a local session ID or a message.
func (pg *Page) restoreUnsent(s *shell.Shell, key SessionUIKey, prompt chat.QueuedPrompt) {
	pg.mu.Lock()
	pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSendFailed, ErrText: locales.ProjectSessionNotOpened()})
	active := pg.activeSessionKeyLocked() == key
	if active && pg.ChatDraft.Peek() == "" && len(pg.PendingAttachments) == 0 {
		pg.PendingAttachments = prompt.Attachments
		pg.PendingAttachNames = prompt.AttachNames
		pg.mu.Unlock()
		pg.ChatDraft.Set(prompt.Text)
		pg.recordActiveDraftChanged(s, prompt.Text)
	} else {
		// Never overwrite a newer draft when focus changed while opening.
		facts := pg.TurnFacts[key]
		prompt.Paused = true
		facts.Queue = append([]chat.QueuedPrompt{prompt}, facts.Queue...)
		pg.TurnFacts[key] = facts
		pg.markProjectsPersistDirtyLocked()
		pg.mu.Unlock()
	}
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainComposer|DomainFeed)
}

// A failed read or truncated history cannot establish that delivery failed.
func (pg *Page) checkDelivery(s *shell.Shell, sid, localID string) {
	complete := pg.loadSessionEvents(s, sid)
	if complete {
		for _, m := range optimisticMessagesSnapshot(pg, sid) {
			if m.localID == localID && m.status == "unconfirmed" {
				markOptimisticUserMessageFailed(pg, sid, localID, locales.ProjectNotDelivered())
			}
		}
	}
	pg.bumpDomains(s, DomainFeed)
}

func (pg *Page) retryDelivery(s *shell.Shell, repo *RepoEntry, m optimisticUserMsg) {
	if repo == nil || m.sessionID == "" || m.sendKey == "" {
		return
	}
	key := SessionKey(m.sessionID)
	ux := chatUXFor(pg)
	ux.mu.Lock()
	found := false
	for i, cur := range ux.optimisticMsgs[m.sessionID] {
		if cur.localID == m.localID && cur.status == "failed" {
			ux.optimisticMsgs[m.sessionID][i].status = "retrying"
			found = true
			break
		}
	}
	ux.mu.Unlock()
	if !found {
		return
	}
	removeOptimisticUserMessage(pg, m.sessionID, m.localID)
	pg.mu.Lock()
	effs := pg.stepTurnLocked(key, TurnEvent{Kind: TurnEvSubmitPrompt, Prompt: chat.QueuedPrompt{Text: m.text, Attachments: m.attachments, SendKey: m.sendKey}})
	pg.mu.Unlock()
	for _, eff := range effs {
		if eff.Kind != TurnEffClearComposer {
			pg.runTurnEffects(s, repo, m.sessionID, key, []TurnEffect{eff}, false)
		}
	}
}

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
	ctx, cancel := serverCallTimeout()
	defer cancel()
	limit := int64(200)
	page, err := shell.CallServer[protocol.SessionEventPage](ctx, s, protocol.EndpointSessionEventList, protocol.SessionEventListInput{
		Id:       sessionID,
		AfterSeq: &afterSeq,
		Limit:    &limit,
	})
	if err != nil || len(page.Events) == 0 {
		return
	}
	ended := sessionEndedByEvents(page.Events)
	pg.mu.Lock()
	sessKey := SessionKey(sessionID)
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
	var finalEvents []protocol.SessionEvent
	if added {
		pg.SessionEvents[sessionID] = existing
		finalEvents = append([]protocol.SessionEvent(nil), existing...)
	}
	justSettled := ended && (wasWorking || added)
	var settleEffs []TurnEffect
	var targetRepo *RepoEntry
	if ended {
		targetRepo = pg.repoForSessionLocked(sessionID)
		settleEffs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
	}
	pg.mu.Unlock()
	if !added && !justSettled && len(settleEffs) == 0 {
		return
	}
	if added {
		finalSig := sessionEventsSignature(finalEvents)
		derived := computeSessionDerivedSnapshot(finalEvents, finalSig)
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
	pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	drainedQueue := false
	if len(settleEffs) > 0 {
		for _, e := range settleEffs {
			if e.Kind == TurnEffSendRPC {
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
}

func (pg *Page) syncLiveSessionStreaming(s *shell.Shell, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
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
	sessKey := SessionKey(sessionID)
	wasWorking := pg.isSessionBusyLocked(sessionID)
	seqChanged := sessSlice.Seq != pg.LastSessionsSeq
	var settleEffs []TurnEffect
	var targetRepo *RepoEntry
	if seqChanged {
		pg.LastSessionsSeq = sessSlice.Seq
	}
	armedQueue := pg.hasArmedQueueLocked(sessionID)
	if bridgeFound && !bridgeWorking && ((seqChanged && wasWorking) || (armedQueue && !wasWorking)) {
		targetRepo = pg.repoForSessionLocked(sessionID)
		settleEffs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
	}
	if bridgeFound && bridgeWorking {
		curFacts := pg.turnFactsLocked(sessKey)
		_ = pg.stepTurnLocked(sessKey, TurnEvent{
			Kind:        TurnEvSyncServerFacts,
			EventWork:   curFacts.EventWorking,
			LiveActive:  true,
			HasEvents:   curFacts.HasEvents || len(pg.SessionEvents[sessionID]) > 0,
			GatePending: curFacts.GatePending,
		})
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
	working := bridgeWorking || pg.isSessionBusyLocked(sessionID)
	keepPolling := working || pg.hasArmedQueueLocked(sessionID)
	if pg.StreamTasks == nil {
		pg.StreamTasks = kitcore.NewTaskGroup(context.Background())
	}
	tg := pg.StreamTasks
	pg.mu.Unlock()
	if len(settleEffs) > 0 {
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, settleEffs, true)
	}

	if !platform.IsAppRunning() && needInitialLoad {
		pg.loadSessionEvents(s, sessionID)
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
	if keepPolling {
		pg.ensureStreamPoller(s, sessionID)
	} else {
		pg.stopStreamPollerFor(sessionID)
	}
	return working
}

func (pg *Page) openDiffInRightHub(s *shell.Shell, repo *RepoEntry, fp string) {
	if repo == nil || fp == "" {
		return
	}
	pg.mu.Lock()
	repo.Layout.EnsureSession(repo.Path)
	pg.RightPaneOpen = true
	pg.ActiveRightTab = RightTabChanges
	pg.SelectedDiffPath = fp
	staged := false
	var matched *GitChange
	for i := range repo.Changes {
		if repo.Changes[i].Path == fp {
			cp := repo.Changes[i]
			matched = &cp
			staged = cp.Staged
			break
		}
	}
	pg.SelectedDiffStaged = staged
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	pg.markProjectsPersistDirtyLocked()
	pg.mu.Unlock()

	ch := GitChange{Path: fp, Status: "M", Staged: staged}
	if matched != nil {
		ch = *matched
	}
	if !platform.IsAppRunning() {
		pg.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		pg.bumpDomains(s, DomainRightHub)
		return
	}
	pg.runBackgroundTask("projects-open-diff-"+fp, func(context.Context) {
		pg.applyPendingDiffLoad(&pendingDiffLoad{repoID: repo.ID, wt: wt, change: ch})
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
	pg.bumpDomains(s, DomainRightHub)
}

func (pg *Page) hydrateRestoredSessionFilesAsync(s *shell.Shell, repo *RepoEntry) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	selFile := pg.SelectedFilePath
	needFile := selFile != "" && !IsImageFilePath(selFile) && pg.SelectedFileContent == "" && pg.SelectedFileError == ""
	var pendingDiff *pendingDiffLoad
	if pg.SelectedDiffPath != "" && pg.DiffOldText == "" && pg.DiffNewText == "" {
		pendingDiff = &pendingDiffLoad{
			repoID: repo.ID,
			wt:     wt,
			change: GitChange{Path: pg.SelectedDiffPath, Status: "M", Staged: pg.SelectedDiffStaged},
		}
	}
	pg.mu.Unlock()
	if !needFile && pendingDiff == nil {
		return
	}
	load := func() {
		if needFile {
			content, ferr := readRealRepoFile(wt, selFile)
			var errMsg string
			if ferr != nil {
				errMsg = ferr.Error()
			}
			lang := syntax.DetectCodeLanguage(selFile)
			pg.mu.Lock()
			if pg.ActiveRepoID == repo.ID && pg.SelectedFilePath == selFile {
				pg.SelectedFileContent = content
				pg.SelectedFileError = errMsg
				pg.SelectedFileLang = lang
				for i := range pg.OpenFiles {
					if pg.OpenFiles[i].Path == selFile && pg.OpenFiles[i].Content == "" {
						pg.OpenFiles[i].Content = content
						pg.OpenFiles[i].ErrMsg = errMsg
						pg.OpenFiles[i].Lang = lang
					}
				}
			}
			pg.mu.Unlock()
		}
		pg.applyPendingDiffLoad(pendingDiff)
	}
	if !platform.IsAppRunning() {
		load()
		return
	}
	pg.runBackgroundTask("projects-hydrate-session-files", func(context.Context) {
		load()
		pg.wakeDomainsFromBackground(s, DomainRightHub)
	})
}

// ── Coalesced & Settled-State Git/Disk Refresh ───────────────────────────────

func (pg *Page) scheduleRepoDiskRefresh(s *shell.Shell, repo *RepoEntry) {
	if repo == nil {
		return
	}
	pg.mu.Lock()
	targetDir := repoTargetDirLocked(repo)
	if targetDir == "" {
		repo.GitLoaded = true
		repo.TreeLoaded = true
		pg.mu.Unlock()
		return
	}
	svc := pg.ensureRepoServiceLocked(s)
	pg.mu.Unlock()
	svc.Invalidate(targetDir)
}

// notifySessionEventsSettled triggers a Git/diff refresh only when file mutations have
// stabilized (no in-flight Edit/Bash tool call with Ok == nil, or the turn ended),
// avoiding mid-write diff flicker while ensuring settled changes always appear.
func (pg *Page) notifySessionEventsSettled(s *shell.Shell, sessionID string, events []protocol.SessionEvent, ended bool) {
	if sessionID == "" {
		return
	}
	hasInFlightMutation := false
	var maxCompletedMutationSeq int64
	for _, ev := range events {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewEdit && pv.Kind != ToolPreviewBash {
			continue
		}
		if ev.Ok == nil && !ended {
			hasInFlightMutation = true
		} else if ev.Seq > maxCompletedMutationSeq {
			maxCompletedMutationSeq = ev.Seq
		}
	}

	pg.mu.Lock()
	repo := pg.repoForSessionLocked(sessionID)
	if repo == nil || (repo.Path == "" && repo.ActiveWorktree == "") {
		pg.mu.Unlock()
		return
	}
	if ended {
		if maxCompletedMutationSeq > repo.LastSettledEditSeq {
			repo.LastSettledEditSeq = maxCompletedMutationSeq
		}
		pg.mu.Unlock()
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	if hasInFlightMutation || maxCompletedMutationSeq <= repo.LastSettledEditSeq {
		pg.mu.Unlock()
		return
	}
	repo.LastSettledEditSeq = maxCompletedMutationSeq
	expectedSeq := maxCompletedMutationSeq
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()

	if !platform.IsAppRunning() {
		pg.scheduleRepoDiskRefresh(s, repo)
		return
	}
	tg.Go("projects-settled-diff-"+sessionID, func(ctx context.Context) {
		timer := time.NewTimer(260 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		pg.mu.Lock()
		evs := pg.SessionEvents[sessionID]
		stillStable := true
		for _, ev := range evs {
			if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil && ev.Seq > expectedSeq {
				pv := BuildToolPreview(ev)
				if pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewBash {
					stillStable = false
					break
				}
			}
		}
		pg.mu.Unlock()
		if stillStable {
			pg.scheduleRepoDiskRefresh(s, repo)
		}
	})
}

type projectSessionPaneSnapshot struct {
	Notice          string
	SwarmOpen       bool
	ActiveSessionID string
	Swarm           *SessionSwarmState
	Crew            *protocol.SessionCrewSnapshot
	FeedOpts        ChatFeedOptions
	ComposerOpts    ChatComposerOptions
}

func (pg *Page) snapshotSessionPane(s *shell.Shell) projectSessionPaneSnapshot {
	curFeedRev := uint64(0)
	curComposerRev := uint64(0)
	if pg.domains != nil {
		if pg.domains.FeedRev != nil {
			curFeedRev = pg.domains.FeedRev.Peek()
		}
		if pg.domains.ComposerRev != nil {
			curComposerRev = pg.domains.ComposerRev.Peek()
		}
	}
	shellRev := uint64(0)
	if s != nil && s.Rev != nil {
		shellRev = s.Rev.Peek()
	}
	pg.mu.Lock()
	repo := pg.activeRepoLocked()
	var activeSessionID string
	var tabRuntime string
	if repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSessionID = sw.SessionID()
			tabRuntime = sw.Runtime
		}
	}
	paneKey := pg.sessionKeyForRepoSessionLocked(repo, activeSessionID)
	var restoredDraft, restoredFile string
	shouldApplyRestored := false
	if !paneKey.IsEmpty() && pg.ActiveSessionUIKey != paneKey {
		if pg.ActiveSessionUIKey.IsEmpty() && pg.SessionUI[paneKey] == nil {
			pg.ActiveSessionUIKey = paneKey
			curDraft := ""
			if pg.ChatDraft != nil {
				curDraft = pg.ChatDraft.Peek()
			}
			pg.saveActiveSessionUILocked(curDraft)
		} else {
			if !pg.ActiveSessionUIKey.IsEmpty() && pg.ChatDraft != nil {
				pg.saveActiveSessionUILocked(pg.ChatDraft.Peek())
			}
			restoredDraft, restoredFile = pg.restoreSessionUILocked(paneKey, tabRuntime)
			shouldApplyRestored = true
		}
	}
	if shouldApplyRestored {
		pg.mu.Unlock()
		if platform.IsAppRunning() && s != nil && s.Host != nil && s.Host.MainWindow() != nil {
			d, f := restoredDraft, restoredFile
			pg.restoreOnUI(s, paneKey, func() {
				pg.applyRestoredSessionSignals(d, f)
			})
		} else {
			pg.applyRestoredSessionSignals(restoredDraft, restoredFile)
		}
		pg.mu.Lock()
	}
	if pg.cachedPaneHas && pg.cachedPaneFeedRev == curFeedRev && pg.cachedPaneComposerRev == curComposerRev && pg.cachedShellRev == shellRev && pg.cachedPaneSessionID == activeSessionID && pg.cachedPaneKey == paneKey {
		cached := pg.cachedPaneSnap
		pg.mu.Unlock()
		return cached
	}

	var ui *SessionUIState
	useAltUI := !paneKey.IsEmpty() && !pg.ActiveSessionUIKey.IsEmpty() && paneKey != pg.ActiveSessionUIKey
	if useAltUI {
		ui = pg.SessionUI[paneKey]
	}
	activeRuntime := tabRuntime
	uiRuntime := pg.ActiveRuntime
	uiUserPicked := pg.UserPickedRuntime
	activeAgentID := pg.ActiveAgentID
	activeModel := pg.ActiveModel
	activeEffort := pg.ActiveEffort
	permMode := pg.ActivePermissionMode
	userQuestionsOff := pg.DisableUserQuestions
	pendingAttIDs := append([]string(nil), pg.PendingAttachments...)
	pendingAttNames := append([]string(nil), pg.PendingAttachNames...)
	expanded := cloneBoolMap(pg.ChatExpandedKeys)
	activeChildID := pg.ActiveChildConvID
	editingSeq := pg.EditingSeq
	editingPreview := pg.EditingPreview
	queueKey := paneKey
	if queueKey.IsEmpty() {
		queueKey = pg.ActiveSessionUIKey
	}
	queuedPrompts := pg.queuedPromptsForKeyLocked(queueKey)
	copiedKeys := cloneBoolMap(pg.CopiedKeys)
	openFileHints := make([]MentionTabHint, 0, len(pg.OpenFiles))
	if useAltUI {
		if ui != nil {
			uiRuntime = ui.ActiveRuntime
			uiUserPicked = ui.UserPickedRuntime
			activeAgentID = ui.ActiveAgentID
			activeModel = ui.ActiveModel
			activeEffort = ui.ActiveEffort
			permMode = ui.ActivePermissionMode
			userQuestionsOff = ui.DisableUserQuestions
			pendingAttIDs = append([]string(nil), ui.PendingAttachments...)
			pendingAttNames = append([]string(nil), ui.PendingAttachNames...)
			expanded = cloneBoolMap(ui.ChatExpandedKeys)
			activeChildID = ui.ActiveChildConvID
			editingSeq = ui.EditingSeq
			editingPreview = ui.EditingPreview
			copiedKeys = cloneBoolMap(ui.CopiedKeys)
			openFileHints = make([]MentionTabHint, 0, len(ui.OpenFiles))
			for _, f := range ui.OpenFiles {
				openFileHints = append(openFileHints, MentionTabHint{
					Title:  f.Path,
					Active: f.Path == ui.ActiveOpenFile,
					Kind:   "file",
				})
			}
		} else {
			def := pg.defaultSessionUILocked(tabRuntime)
			uiRuntime = def.ActiveRuntime
			uiUserPicked = false
			activeAgentID = ""
			activeModel = def.ActiveModel
			activeEffort = def.ActiveEffort
			permMode = def.ActivePermissionMode
			pendingAttIDs = nil
			pendingAttNames = nil
			expanded = map[string]bool{}
			activeChildID = ""
			editingSeq = 0
			editingPreview = ""
			queuedPrompts = nil
			copiedKeys = map[string]bool{}
		}
	} else {
		for _, f := range pg.OpenFiles {
			openFileHints = append(openFileHints, MentionTabHint{
				Title:  f.Path,
				Active: f.Path == pg.ActiveOpenFile,
				Kind:   "file",
			})
		}
	}
	if activeRuntime == "" {
		if uiUserPicked && uiRuntime != "" {
			activeRuntime = uiRuntime
		} else {
			activeRuntime, _ = PickPreferredRuntime(pg.Runtimes, uiRuntime, uiUserPicked)
		}
	} else if uiUserPicked && uiRuntime != "" && !useAltUI {
		activeRuntime = uiRuntime
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[activeSessionID]...)
	notice := pg.SessionStatusNotice
	runtimes := append([]protocol.RuntimeInfo(nil), pg.Runtimes...)
	probe := pg.modelProbes[activeRuntime]
	agents := append([]protocol.Agent(nil), pg.Agents...)
	slashCmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
	issues := append([]protocol.Issue(nil), pg.RepoIssues...)
	if len(issues) == 0 && s != nil && s.Bridge != nil {
		issues = append(issues, s.Bridge.Board().Issues...)
	}
	notes := append([]protocol.Note(nil), pg.RepoNotes...)
	resolved := make(map[string]bool, len(pg.ResolvedRequests))
	maps.Copy(resolved, pg.ResolvedRequests)
	childSteps := append([]protocol.SessionChildStep(nil), pg.SessionChildSteps[activeChildID]...)
	swarm := pg.SessionSwarms[activeSessionID]
	crew := cloneSessionCrewSnapshot(pg.SessionCrews[activeSessionID])
	swarmOpen := pg.SwarmOpen
	telemetryOpen := pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek()
	quotaOpen := pg.QuotaOpenSig != nil && pg.QuotaOpenSig.Peek()
	modelMenuOpen := pg.ModelMenuSig != nil && pg.ModelMenuSig.Peek()
	modeMenuOpen := pg.ModeMenuSig != nil && pg.ModeMenuSig.Peek()
	composerFocused := pg.ComposerFocusedSig != nil && pg.ComposerFocusedSig.Peek()
	taskHudOpen := pg.TaskHudOpen
	taskHudPinned := pg.TaskHudPinned
	followTail := pg.ChatFollowTail
	voiceRec := pg.VoiceRecording
	verboseProcess := pg.VerboseProcess
	autocompleteIdx := pg.AutocompleteIdx
	autocompleteDismissed := pg.AutocompleteDismissed
	hasMore := pg.SessionHasMore[activeSessionID]
	loadingEarlier := pg.SessionLoadingEarlier[activeSessionID]
	eventsLoaded := pg.SessionEventsLoaded[activeSessionID] || len(events) > 0
	pg.mu.Unlock()

	liveWorking := pg.syncLiveSessionStreaming(s, activeSessionID)
	if !eventsLoaded && activeSessionID != "" {
		pg.mu.Lock()
		if pg.SessionEventsLoaded[activeSessionID] || len(pg.SessionEvents[activeSessionID]) > 0 {
			events = append([]protocol.SessionEvent(nil), pg.SessionEvents[activeSessionID]...)
			hasMore = pg.SessionHasMore[activeSessionID]
			eventsLoaded = true
		}
		pg.mu.Unlock()
	}
	derived := pg.sessionDerivedForEvents(activeSessionID, events)
	mergedEvents := derived.mergedEvents
	deniedSeqs := derived.deniedSeqs
	turnDurations := derived.turnDurations
	lastTurnMs := derived.lastTurnMs
	telemetry := derived.telemetry

	resolved = CollectResolvedRequestIDs(mergedEvents, resolved)
	pendingPrompts, _ := CollectPendingPrompts(mergedEvents, resolved)
	pendingPromptCount := len(pendingPrompts)
	eventWorking := derived.eventWorking
	// Sync L1 server facts into single-source TurnMachine and read canonical L2 TurnPhase.
	pg.mu.Lock()
	syncKey := queueKey
	if activeSessionID != "" {
		syncKey = SessionKey(activeSessionID)
	}
	canDrain := activeSessionID != "" && eventsLoaded && !eventWorking && !liveWorking && pendingPromptCount == 0
	syncEffs := pg.stepTurnLocked(syncKey, TurnEvent{
		Kind:        TurnEvSyncServerFacts,
		EventWork:   eventWorking,
		LiveActive:  liveWorking,
		HasEvents:   len(mergedEvents) > 0 || pg.turnFactsLocked(syncKey).HasEvents,
		GatePending: pendingPromptCount > 0,
		CanDrain:    canDrain,
	})
	turnState := pg.turnStateForKeyLocked(syncKey)
	if !syncKey.IsEmpty() && syncKey != queueKey {
		queuedPrompts = pg.queuedPromptsForKeyLocked(syncKey)
	}
	pg.mu.Unlock()
	if len(syncEffs) > 0 {
		pg.runTurnEffects(s, repo, activeSessionID, syncKey, syncEffs, true)
		pg.mu.Lock()
		turnState = pg.turnStateForKeyLocked(syncKey)
		queuedPrompts = pg.queuedPromptsForKeyLocked(syncKey)
		pg.mu.Unlock()
	}
	working := turnState.Phase.IsBusy()

	todos := derived.todos
	subagents := mergeCrewIntoHudSubagents(ExtractHudSubagents(mergedEvents, working), crew)
	editedFiles := derived.editedFiles
	mentionedIssues := ExtractMentionedIssueNumbers(mergedEvents, pg.ChatDraft.Peek(), 4)
	hudIssues := ResolveHudIssues(issues, activeSessionID, mentionedIssues, 4)
	hudSummary := SummarizeTaskHud(todos, subagents, swarm, hudIssues, editedFiles, pendingPromptCount, working)

	composerOpts := ChatComposerOptions{
		SessionID:        activeSessionID,
		Repo:             repo,
		ActiveRuntime:    activeRuntime,
		ActiveAgentID:    activeAgentID,
		ActiveModel:      activeModel,
		ActiveEffort:     activeEffort,
		PermissionMode:   permMode,
		UserQuestionsOff: userQuestionsOff,
		Runtimes:         runtimes, ModelsLoading: probe.loading, ModelsFailed: probe.failed,
		Agents:                agents,
		SlashCommands:         slashCmds,
		Issues:                issues,
		Notes:                 notes,
		PendingAttachIDs:      pendingAttIDs,
		PendingAttachName:     pendingAttNames,
		Telemetry:             telemetry,
		LastTurnMs:            lastTurnMs,
		TelemetryOpen:         telemetryOpen,
		QuotaOpen:             quotaOpen,
		ModelMenuOpen:         modelMenuOpen,
		ModeMenuOpen:          modeMenuOpen,
		ComposerFocused:       composerFocused,
		TaskHudOpen:           taskHudOpen,
		TaskHudPinned:         taskHudPinned,
		SwarmOpen:             swarmOpen,
		VoiceRecording:        voiceRec,
		Working:               working,
		Todos:                 todos,
		Subagents:             subagents,
		Swarm:                 swarm,
		HudIssues:             hudIssues,
		EditedFiles:           editedFiles,
		HudSummary:            hudSummary,
		OpenFileTabs:          openFileHints,
		EditingSeq:            editingSeq,
		EditingPreview:        editingPreview,
		VerboseProcess:        verboseProcess,
		AutocompleteIdx:       autocompleteIdx,
		AutocompleteDismissed: autocompleteDismissed,
		QueuedPrompts:         queuedPrompts,
	}

	feedOpts := ChatFeedOptions{
		SessionID:         activeSessionID,
		Repo:              repo,
		ActiveRuntime:     activeRuntime,
		Events:            mergedEvents,
		FeedEntries:       derived.feedEntries,
		EventsLoaded:      eventsLoaded,
		ResolvedRequests:  resolved,
		ExpandedKeys:      expanded,
		CopiedKeys:        copiedKeys,
		DeniedToolSeqs:    deniedSeqs,
		ToolChildren:      derived.toolChildren,
		TurnDurations:     turnDurations,
		StepDurations:     derived.stepDurations,
		ActiveChildConvID: activeChildID,
		ChildSteps:        childSteps,
		FollowTail:        followTail,
		Working:           working,
		HasTaskHud:        hudSummary.HasContent,
		VerboseProcess:    verboseProcess,
		HasMore:           hasMore,
		LoadingEarlier:    loadingEarlier,
	}

	out := projectSessionPaneSnapshot{
		Notice:          notice,
		SwarmOpen:       swarmOpen,
		ActiveSessionID: activeSessionID,
		Swarm:           swarm,
		Crew:            crew,
		FeedOpts:        feedOpts,
		ComposerOpts:    composerOpts,
	}
	pg.mu.Lock()
	pg.cachedPaneHas = true
	pg.cachedPaneFeedRev = curFeedRev
	pg.cachedPaneComposerRev = curComposerRev
	pg.cachedShellRev = shellRev
	pg.cachedPaneSessionID = activeSessionID
	pg.cachedPaneKey = paneKey
	pg.cachedPaneSnap = out
	pg.mu.Unlock()
	return out
}

func (pg *Page) snapshotChatFeedOptions(s *shell.Shell) ChatFeedOptions {
	return pg.snapshotSessionPane(s).FeedOpts
}

func (pg *Page) snapshotComposerOptions(s *shell.Shell) ChatComposerOptions {
	return pg.snapshotSessionPane(s).ComposerOpts
}
