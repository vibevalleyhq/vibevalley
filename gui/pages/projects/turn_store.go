package projects

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func (pg *Page) ensureTurnFactsMapLocked() {
	if pg.TurnFacts == nil {
		pg.TurnFacts = make(map[string]SessionTurnFacts)
	}
}

func (pg *Page) turnFactsLocked(key string) SessionTurnFacts {
	if pg == nil || key == "" || pg.TurnFacts == nil {
		return SessionTurnFacts{}
	}
	return pg.TurnFacts[key]
}

func (pg *Page) turnStateForKeyLocked(key string) SessionTurnState {
	return DeriveTurnState(pg.turnFactsLocked(key))
}

func (pg *Page) isSessionBusyLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	return pg.turnStateForKeyLocked("sess:" + sessionID).Phase.IsBusy()
}

func (pg *Page) busySessionMapLocked() map[string]bool {
	out := make(map[string]bool, len(pg.TurnFacts))
	for k, facts := range pg.TurnFacts {
		if sid, ok := strings.CutPrefix(k, "sess:"); ok && sid != "" && DeriveTurnState(facts).Phase.IsBusy() {
			out[sid] = true
		}
	}
	return out
}

func (pg *Page) queuedPromptsForKeyLocked(key string) []chat.QueuedPrompt {
	return cloneQueuedPromptSlice(pg.turnFactsLocked(key).Queue)
}

func (pg *Page) stepTurnLocked(key string, ev TurnEvent) []TurnEffect {
	if key == "" {
		return nil
	}
	pg.ensureTurnFactsMapLocked()
	next, effs := StepTurnMachine(pg.TurnFacts[key], ev)
	pg.TurnFacts[key] = next
	return effs
}

// SetActiveQueuedPromptsLocked replaces the active session's pending queue while pg.mu is held.
func (pg *Page) SetActiveQueuedPromptsLocked(items []chat.QueuedPrompt) {
	key := pg.ActiveSessionUIKey
	if key == "" {
		key = pg.activeSessionKeyLocked()
	}
	if key == "" {
		key = "active"
	}
	pg.ensureTurnFactsMapLocked()
	f := pg.TurnFacts[key]
	f.Queue = cloneQueuedPromptSlice(items)
	pg.TurnFacts[key] = f
}

func (pg *Page) migrateTurnFactsLocked(oldKey, newSessionID string) {
	if oldKey == "" || newSessionID == "" || strings.HasPrefix(oldKey, "sess:") || pg.TurnFacts == nil {
		return
	}
	oldFacts, ok := pg.TurnFacts[oldKey]
	if !ok {
		return
	}
	delete(pg.TurnFacts, oldKey)
	newKey := "sess:" + newSessionID
	cur, exists := pg.TurnFacts[newKey]
	if !exists {
		pg.TurnFacts[newKey] = oldFacts
		return
	}
	if len(oldFacts.Queue) > 0 {
		cur.Queue = append(cloneQueuedPromptSlice(oldFacts.Queue), cur.Queue...)
	}
	if cur.InFlight == InFlightNone && oldFacts.InFlight != InFlightNone {
		cur.InFlight = oldFacts.InFlight
		cur.InFlightPrompt = oldFacts.InFlightPrompt
		cur.InFlightOptID = oldFacts.InFlightOptID
	}
	pg.TurnFacts[newKey] = cur
}

func (pg *Page) readComposerAttachmentsForKeyLocked(targetKey string) (ids, names []string) {
	srcA, srcN := pg.PendingAttachments, pg.PendingAttachNames
	if pg.ActiveSessionUIKey != "" && targetKey != "" && pg.ActiveSessionUIKey != targetKey {
		if ui := pg.SessionUI[targetKey]; ui != nil {
			srcA, srcN = ui.PendingAttachments, ui.PendingAttachNames
		} else {
			srcA, srcN = nil, nil
		}
	}
	return append([]string(nil), srcA...), append([]string(nil), srcN...)
}

func (pg *Page) runTurnEffects(
	s *shell.Shell,
	repo *RepoEntry,
	sessionID string,
	targetKey string,
	effs []TurnEffect,
	asyncSend bool,
) {
	for _, eff := range effs {
		switch eff.Kind {
		case TurnEffClearComposer:
			pg.mu.Lock()
			pg.clearComposerForTargetLocked(repo, sessionID, targetKey)
			stillActive := pg.ActiveSessionUIKey == "" || pg.ActiveSessionUIKey == targetKey
			pg.mu.Unlock()
			if stillActive && pg.ChatDraft != nil {
				pg.ChatDraft.Set("")
			}
			pg.schedulePersistProjectsState(s)
			pg.bumpDomains(s, DomainComposer)

		case TurnEffPersistQueue:
			pg.mu.Lock()
			pg.markProjectsPersistDirtyLocked()
			pg.mu.Unlock()
			pg.schedulePersistProjectsState(s)
			pg.bumpDomains(s, DomainComposer)

		case TurnEffEnsurePoller:
			if sessionID != "" {
				pg.loadSessionEventsRPC(s, sessionID)
				pg.ensureStreamPoller(s, sessionID)
			}

		case TurnEffDropOptimistic:
			if sessionID != "" && eff.OptID != "" {
				removeOptimisticUserMessage(pg, sessionID, eff.OptID)
				pg.bumpDomains(s, DomainFeed)
			}

		case TurnEffFailOptimistic:
			if sessionID != "" && eff.OptID != "" {
				markOptimisticUserMessageFailed(pg, sessionID, eff.OptID, eff.ErrText)
			}
			pg.mu.Lock()
			pg.SessionStatusNotice = eff.ErrText
			pg.mu.Unlock()
			pg.bumpDomains(s, DomainFeed|DomainNav)

		case TurnEffStopRPC:
			if sessionID != "" {
				pg.execStopSessionRPC(s, sessionID)
			}

		case TurnEffSendRPC:
			prompt := eff.Prompt
			if asyncSend && sessionID != "" {
				targetRepo := repo
				sid := sessionID
				tKey := targetKey
				pg.runBackgroundTask("chat-queue-drain-"+sid, func(context.Context) {
					pg.execSendPromptRPC(s, targetRepo, sid, tKey, prompt)
				})
			} else {
				pg.execSendPromptRPC(s, repo, sessionID, targetKey, prompt)
			}
		}
	}
}

func (pg *Page) execSendPromptRPC(
	s *shell.Shell,
	repo *RepoEntry,
	targetSID string,
	targetKey string,
	prompt chat.QueuedPrompt,
) {
	clean := strings.TrimSpace(prompt.Text)
	if repo == nil || (clean == "" && len(prompt.Attachments) == 0) {
		if targetKey != "" {
			pg.mu.Lock()
			f := pg.TurnFacts[targetKey]
			if f.InFlight == InFlightSending {
				f.InFlight = InFlightNone
				f.InFlightPrompt = nil
				f.InFlightOptID = ""
				pg.TurnFacts[targetKey] = f
			}
			pg.mu.Unlock()
		}
		return
	}

	sid := strings.TrimSpace(targetSID)
	if sid != "" {
		sid, targetKey = pg.rebindSessionForRuntimeMismatch(s, repo, sid, targetKey)
	}
	if sid == "" {
		sid = pg.openWorkspaceSessionRPC(s, repo, targetKey)
		if sid == "" {
			pg.restoreUnsent(s, targetKey, prompt)
			return
		}
		targetKey = "sess:" + sid
	}
	if targetKey == "" && sid != "" {
		targetKey = "sess:" + sid
	}

	if s == nil || s.Bridge == nil {
		// Offline unit-test mode without live Bridge: clear InFlightSending cleanly.
		pg.mu.Lock()
		f := pg.TurnFacts[targetKey]
		f.InFlight = InFlightNone
		f.InFlightPrompt = nil
		f.InFlightOptID = ""
		pg.TurnFacts[targetKey] = f
		pg.mu.Unlock()
		pg.bump(s)
		return
	}

	sendKey := prompt.SendKey
	if sendKey == "" {
		sendKey = "send-" + rand.Text()
	}
	req := protocol.SessionSendInput{Id: sid, Text: clean, SendKey: &sendKey}
	if len(prompt.Attachments) > 0 {
		atts := append([]string(nil), prompt.Attachments...)
		req.Attachments = &atts
	}
	var ctxFiles []protocol.SessionContextFile
	for _, part := range chat.ExtractDraftParts(clean) {
		if part.Kind == "file" && strings.TrimSpace(part.Label) != "" {
			ctxFiles = append(ctxFiles, protocol.SessionContextFile{Path: strings.TrimSpace(part.Label)})
		}
	}
	if len(ctxFiles) > 0 {
		req.ContextFiles = &ctxFiles
	}

	optID := pushOptimisticUserMessage(pg, sid, sendKey, clean, prompt.Attachments)
	pg.mu.Lock()
	_ = pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvBindOptimisticID, OptID: optID})
	pg.mu.Unlock()
	pg.bump(s)

	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	if _, err := s.Bridge.Call(ctx, protocol.EndpointSessionSend.Op(), req); err != nil {
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || s.Disconnected() {
			reason = locales.ProjectUnconfirmed()
		}
		pg.mu.Lock()
		failEffs := pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvSendFailed, ErrText: reason})
		pg.mu.Unlock()
		pg.runTurnEffects(s, repo, sid, targetKey, failEffs, false)
		if reason == locales.ProjectUnconfirmed() {
			pg.checkDelivery(s, sid, optID)
		}
		pg.bump(s)
		return
	}

	pg.mu.Lock()
	okEffs := pg.stepTurnLocked(targetKey, TurnEvent{Kind: TurnEvSendSucceeded})
	pg.mu.Unlock()
	pg.runTurnEffects(s, repo, sid, targetKey, okEffs, false)
	pg.bump(s)
}

func (pg *Page) execStopSessionRPC(s *shell.Shell, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := "sess:" + sessionID
	if s == nil || s.Bridge == nil {
		pg.mu.Lock()
		targetRepo := pg.repoForSessionLocked(sessionID)
		effs := pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
		pg.mu.Unlock()
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, false)
		pg.bump(s)
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	pg.mu.Lock()
	var effs []TurnEffect
	var targetRepo *RepoEntry
	var hasRemainingQueue bool
	if err != nil {
		pg.SessionStatusNotice = err.Error()
		effs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvStopFailed})
	} else {
		pg.SessionStatusNotice = locales.ProjectsStopRequested()
		targetRepo = pg.repoForSessionLocked(sessionID)
		effs = pg.stepTurnLocked(sessKey, TurnEvent{Kind: TurnEvTurnSettled})
		hasRemainingQueue = pg.turnStateForKeyLocked(sessKey).Phase.IsBusy()
	}
	sameStream := pg.StreamSessionID == sessionID && !hasRemainingQueue
	pg.mu.Unlock()
	if sameStream {
		pg.stopStreamPoller()
	}
	pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, true)
	pg.bump(s)
}

// rebindSessionForRuntimeMismatch checks at Send time whether the user selected a different
// runtime than sid's server-bound runtime. Unused empty tabs are replaced in-place; tabs
// with existing history remain intact on their original runtime while a fresh tab opens for the new runtime.
func (pg *Page) rebindSessionForRuntimeMismatch(s *shell.Shell, repo *RepoEntry, sid, targetKey string) (string, string) {
	if repo == nil || strings.TrimSpace(sid) == "" {
		return sid, targetKey
	}
	pg.mu.Lock()
	desiredRT := strings.TrimSpace(pg.ActiveRuntime)
	if targetKey != "" && pg.SessionUI[targetKey] != nil && strings.TrimSpace(pg.SessionUI[targetKey].ActiveRuntime) != "" {
		desiredRT = strings.TrimSpace(pg.SessionUI[targetKey].ActiveRuntime)
	}
	var (
		boundRT  string
		foundTab bool
	)
	for _, sw := range repo.Layout.Sessions {
		if sw.SessionID() == sid {
			boundRT = strings.TrimSpace(sw.Runtime)
			foundTab = true
			break
		}
	}
	if !foundTab || desiredRT == "" || boundRT == "" || sameRuntimeID(boundRT, desiredRT) {
		pg.mu.Unlock()
		return sid, targetKey
	}

	pg.ensureSessionUIMapLocked()
	pg.ensureTurnFactsMapLocked()

	desiredModel := pg.ActiveModel
	desiredEffort := pg.ActiveEffort
	desiredPerm := pg.ActivePermissionMode
	questionsOff := pg.DisableUserQuestions
	desiredAgent := pg.ActiveAgentID
	if srcUI := pg.SessionUI[targetKey]; srcUI != nil {
		if srcUI.ActiveModel != "" || desiredModel == "" {
			desiredModel = srcUI.ActiveModel
		}
		if srcUI.ActiveEffort != "" {
			desiredEffort = srcUI.ActiveEffort
		}
		questionsOff = srcUI.DisableUserQuestions
		if srcUI.ActivePermissionMode != "" {
			desiredPerm = srcUI.ActivePermissionMode
		}
		if srcUI.ActiveAgentID != "" {
			desiredAgent = srcUI.ActiveAgentID
		}
	}

	inFlightFacts := pg.TurnFacts[targetKey]
	oldEmpty := len(pg.SessionEvents[sid]) == 0
	var closeUnusedSID string
	var tg *kitcore.TaskGroup

	if oldEmpty {
		repo.Layout.CloseSession(sid)
		delete(pg.SessionUI, "sess:"+sid)
		delete(pg.TurnFacts, targetKey)
		closeUnusedSID = sid
		if s != nil && s.Bridge != nil {
			tg = pg.ensureTasksLocked()
		}
	} else {
		if oldUI := pg.SessionUI["sess:"+sid]; oldUI != nil {
			oldUI.ActiveRuntime = boundRT
		}
		cleared := inFlightFacts
		cleared.InFlight = InFlightNone
		cleared.InFlightPrompt = nil
		cleared.InFlightOptID = ""
		pg.TurnFacts[targetKey] = cleared
	}

	wt := repo.ActiveWorktree
	if wt == "" {
		wt = repo.Path
	}
	tCopy := RuntimeDisplayName(pg.Runtimes, desiredRT)
	repo.Layout.OpenChatSession("", desiredRT, wt, &tCopy)
	newPendingKey := pg.sessionKeyForRepoSessionLocked(repo, "")
	pg.ActiveSessionUIKey = newPendingKey

	ui := pg.defaultSessionUILocked(desiredRT)
	ui.ActiveRuntime = desiredRT
	ui.UserPickedRuntime = true
	ui.ActiveAgentID = desiredAgent
	ui.DisableUserQuestions = questionsOff
	ui.ActiveModel = desiredModel
	if desiredEffort != "" {
		ui.ActiveEffort = desiredEffort
	}
	if desiredPerm != "" {
		ui.ActivePermissionMode = desiredPerm
	}
	pg.SessionUI[newPendingKey] = ui
	pg.TurnFacts[newPendingKey] = SessionTurnFacts{
		InFlight:       inFlightFacts.InFlight,
		InFlightPrompt: inFlightFacts.InFlightPrompt,
		InFlightOptID:  inFlightFacts.InFlightOptID,
		Queue:          append([]chat.QueuedPrompt(nil), inFlightFacts.Queue...),
	}
	pg.mu.Unlock()

	pg.notifySelectSession("")
	if closeUnusedSID != "" && tg != nil && s != nil && s.Bridge != nil {
		oldID := closeUnusedSID
		tg.Go("close-unused-rt-switch-"+oldID, func(_ context.Context) {
			rpcCtx, cancel := rpcTimeoutCtx()
			defer cancel()
			_, _ = s.Bridge.Call(rpcCtx, protocol.EndpointSessionCloseWorkspace.Op(), protocol.SessionCloseWorkspaceInput{Id: oldID})
		})
	}
	return "", newPendingKey
}
