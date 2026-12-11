package projects

import (
	"context"
	"fmt"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) closeWorkspaceSessionRPC(s *shell.Shell, repo *RepoEntry, tabID workspace.TabID, sessionID string) {
	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: sessionID}); err != nil {
			s.NotifyError(locales.AgentsCloseWorkspace(), err)
			return
		}
	}
	var nextSID, nextRT, nextDraft, nextFile string
	switched := false
	pg.mu.Lock()
	if sessionID != "" && pg.SessionUI != nil {
		if closedUI := pg.SessionUI["sess:"+sessionID]; closedUI != nil {
			for _, rt := range closedUI.RightTerminals {
				pg.closePTYLocked(rt.TermID)
			}
		}
		delete(pg.SessionUI, "sess:"+sessionID)
	}
	if pg.StreamSessionID == sessionID && pg.StreamCancel != nil {
		pg.StreamCancel()
		pg.StreamCancel = nil
		pg.StreamSessionID = ""
	}
	if repo != nil {
		closed := repo.Layout.CloseTab(tabID)
		for _, ct := range closed {
			if ct.Kind.Kind == workspace.PaneTerminal && ct.Kind.TerminalID != "" {
				pg.closePTYLocked(ct.Kind.TerminalID)
			}
		}
		if len(repo.Layout.Sessions) == 0 {
			repo.Layout.OpenChatSession("", pg.defaultSessionUILocked("").ActiveRuntime, repo.Path, new("Antigravity"))
		}
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			nextSID = sw.SessionID()
			nextRT = sw.Chat.Kind.Runtime
		}
		targetKey := pg.sessionKeyForRepoSessionLocked(repo, nextSID)
		if pg.ActiveSessionUIKey == "sess:"+sessionID || pg.ActiveRepoID == repo.ID {
			nextDraft, nextFile = pg.restoreSessionUILocked(targetKey, nextRT)
			switched = true
		}
	}
	pg.mu.Unlock()
	if switched {
		pg.notifySelectSession(nextSID)
		pg.applyRestoredSessionSignals(nextDraft, nextFile)
	}
	pg.schedulePersistProjectsState(s)
	pg.bump(s)
}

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
	var attachments []string
	var attachNames []string
	if consumeComposer {
		srcA, srcN := pg.PendingAttachments, pg.PendingAttachNames
		if pg.ActiveSessionUIKey != "" && pg.ActiveSessionUIKey != targetKey {
			if ui := pg.SessionUI[targetKey]; ui != nil {
				srcA, srcN = ui.PendingAttachments, ui.PendingAttachNames
			} else {
				srcA, srcN = nil, nil
			}
		}
		attachments, attachNames = append([]string(nil), srcA...), append([]string(nil), srcN...)
	}
	if len(extraAttachments) > 0 {
		attachments = append(attachments, extraAttachments...)
	}
	if clean == "" && len(attachments) == 0 {
		pg.mu.Unlock()
		return
	}
	pg.mu.Unlock()

	if sid == "" {
		sid = pg.openWorkspaceSessionRPC(s, repo, "")
		pg.mu.Lock()
		targetKey = pg.sessionKeyForRepoSessionLocked(repo, sid)
		pg.mu.Unlock()
	}

	req := protocol.SessionSendInput{Id: sid, Text: clean, SendKey: new(fmt.Sprintf("send-%d", time.Now().UnixNano()))}
	if len(attachments) > 0 {
		req.Attachments = &attachments
	}
	var ctxFiles []protocol.SessionContextFile
	for _, part := range ExtractDraftParts(clean) {
		if part.Kind == "file" && strings.TrimSpace(part.Label) != "" {
			ctxFiles = append(ctxFiles, protocol.SessionContextFile{Path: strings.TrimSpace(part.Label)})
		}
	}
	if len(ctxFiles) > 0 {
		req.ContextFiles = &ctxFiles
	}
	clearComposerForTargetLocked := func() {
		pg.clearComposerForTargetLocked(repo, sid, targetKey)
	}
	sendOK := true
	stillActiveTarget := false
	optID := ""
	if s != nil && s.Bridge != nil {
		optID = pushOptimisticUserMessage(pg, sid, *req.SendKey, clean, attachments)
		pg.bump(s)
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
			sendOK = false
			markOptimisticUserMessageFailed(pg, sid, optID, err.Error())
			pg.mu.Lock()
			pg.SessionStatusNotice = err.Error()
			pg.SessionWorking[sid] = false
			pg.mu.Unlock()
		} else {
			pg.mu.Lock()
			pg.SessionWorking[sid] = true
			if consumeComposer {
				clearComposerForTargetLocked()
			}
			stillActiveTarget = pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey
			pg.mu.Unlock()
			pg.loadSessionEventsRPC(s, sid)
			pg.ensureStreamPoller(s, sid)
		}
	} else if consumeComposer {
		pg.mu.Lock()
		clearComposerForTargetLocked()
		stillActiveTarget = pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey
		pg.mu.Unlock()
	}
	_ = attachNames
	if sendOK && consumeComposer && stillActiveTarget {
		pg.ChatDraft.Set("")
		pg.schedulePersistProjectsState(s)
	}
	pg.bump(s)
}

func (pg *Page) stopSessionRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	pg.mu.Lock()
	pg.SessionWorking[sessionID] = false
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else {
		pg.SessionStatusNotice = locales.ProjectsStopRequested()
	}
	sameStream := pg.StreamSessionID == sessionID
	pg.mu.Unlock()
	if sameStream {
		pg.stopStreamPoller()
	}
	pg.bump(s)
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
		pg.mu.Unlock()
		if firstLoad {
			pg.wakeDomainsFromBackground(s, DomainFeed)
		}
		return false, false
	}
	ended = sessionEndedByEvents(page.Events)
	pg.mu.Lock()
	firstLoad := pg.markSessionEventsLoadedLocked(sessionID)
	wasWorking := pg.SessionWorking[sessionID]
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
	if changed && finalSig != "" {
		derived := updateSessionDerivedSnapshotTail(prevDerived, finalEvents, finalSig)
		pg.mu.Lock()
		if sessionEventsSignature(pg.SessionEvents[sessionID]) == finalSig {
			pg.storeSessionDerivedLocked(sessionID, derived)
		}
		pg.mu.Unlock()
	}
	reconcileOptimisticMessages(pg, sessionID, page.Events)
	if justSettled || (changed && !firstLoad) {
		pg.notifySessionEventsSettled(s, sessionID, page.Events, justSettled)
	}
	if nextQueued != "" && targetRepo != nil {
		pg.runBackgroundTask("chat-queue-drain-"+sessionID, func(context.Context) {
			pg.sendSessionPromptToSessionRPC(s, targetRepo, sessionID, nextQueued, nil, false)
		})
	}
	if changed || justSettled || firstLoad {
		mask := DomainFeed
		if ended && wasWorking {
			mask |= DomainNav
		}
		if nextQueued != "" {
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
	if interval <= 0 {
		interval = 200 * time.Millisecond
	}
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
		if hasPush && pg.StreamPollInterval <= 0 {
			pollInterval = 1500 * time.Millisecond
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
			if s.RouteSig != nil && s.RouteSig.Peek() != shell.RouteProjects {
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
					pg.SessionWorking[sessionID] = false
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
						pg.mu.Lock()
						pg.SessionWorking[sessionID] = false
						pg.mu.Unlock()
						_, _ = pg.fetchSessionEventsAndWake(s, sessionID)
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
	pg.mu.Unlock()
	pg.loadSessionEventsRPC(s, sessionID)
	pg.bumpDomains(s, DomainFeed|DomainComposer)
}

func (pg *Page) refreshRuntimesRPC(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	if runtimes, err := shell.CallRPC[[]protocol.RuntimeInfo](ctx, s, protocol.EndpointRuntimeRefresh, nil); err == nil {
		pg.mu.Lock()
		pg.Runtimes = runtimes
		prevRT := pg.ActiveRuntime
		if rtID, defModel := PickPreferredRuntime(runtimes, pg.ActiveRuntime, pg.UserPickedRuntime); rtID != "" {
			pg.ActiveRuntime = rtID
			if !pg.UserPickedRuntime && (pg.ActivePermissionMode == "" || pg.ActivePermissionMode == defaultPermissionModeForRuntime(prevRT)) {
				pg.ActivePermissionMode = defaultPermissionModeForRuntime(rtID)
			}
			if defModel != "" && !pg.UserPickedRuntime {
				pg.ActiveModel = defModel
			}
		}
		pg.SessionStatusNotice = fmt.Sprintf("%s (%d)", locales.ProjectsRefreshedRuntimes(), len(runtimes))
		pg.mu.Unlock()
	}
	pg.bump(s)
}
