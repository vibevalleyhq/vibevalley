package projects

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) ensureTurnFactsMapLocked() {
	if pg.TurnFacts == nil {
		pg.TurnFacts = make(map[SessionUIKey]SessionTurnFacts)
	}
}

func (pg *Page) turnFactsLocked(key SessionUIKey) SessionTurnFacts {
	if pg == nil || key.IsEmpty() || pg.TurnFacts == nil {
		return SessionTurnFacts{}
	}
	return pg.TurnFacts[key]
}

func (pg *Page) turnStateForKeyLocked(key SessionUIKey) sessionTurnState {
	return deriveTurnState(pg.turnFactsLocked(key))
}

func (pg *Page) isSessionBusyLocked(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	return pg.turnStateForKeyLocked(intSessionKey(sessionID)).Phase.IsBusy()
}

func (pg *Page) busySessionMapLocked() map[string]bool {
	out := make(map[string]bool, len(pg.TurnFacts))
	for k, facts := range pg.TurnFacts {
		if sid, ok := k.SessionID(); ok && deriveTurnState(facts).Phase.IsBusy() {
			out[sid] = true
		}
	}
	return out
}

func (pg *Page) queuedPromptsForKeyLocked(key SessionUIKey) []chat.QueuedPrompt {
	return cloneQueuedPromptSlice(pg.turnFactsLocked(key).Queue)
}

func (pg *Page) stepTurnLocked(key SessionUIKey, ev turnEvent) []turnEffect {
	if key.IsEmpty() {
		return nil
	}
	pg.ensureTurnFactsMapLocked()
	next, effs := stepTurnMachine(pg.TurnFacts[key], ev)
	pg.TurnFacts[key] = next
	return effs
}

// SetActiveQueuedPromptsLocked replaces the active session's pending queue while pg.mu is held.
func (pg *Page) SetActiveQueuedPromptsLocked(items []chat.QueuedPrompt) {
	key := pg.ActiveSessionUIKey
	if key.IsEmpty() {
		key = pg.activeSessionKeyLocked()
	}
	if key.IsEmpty() {
		key = defaultSessionKey()
	}
	pg.ensureTurnFactsMapLocked()
	f := pg.TurnFacts[key]
	f.Queue = cloneQueuedPromptSlice(items)
	pg.TurnFacts[key] = f
}

func (pg *Page) migrateTurnFactsLocked(oldKey SessionUIKey, newSessionID string) {
	if oldKey.IsEmpty() || newSessionID == "" || oldKey.IsSession() || pg.TurnFacts == nil {
		return
	}
	oldFacts, ok := pg.TurnFacts[oldKey]
	if !ok {
		return
	}
	delete(pg.TurnFacts, oldKey)
	newKey := intSessionKey(newSessionID)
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

func (pg *Page) readComposerAttachmentsForKeyLocked(targetKey SessionUIKey) (ids, names []string) {
	var ui *SessionUIState
	if !targetKey.IsEmpty() && targetKey != pg.ActiveSessionUIKey {
		ui = pg.SessionUI[targetKey]
	} else {
		ui = pg.activeUI()
	}
	if ui == nil {
		return nil, nil
	}
	return append([]string(nil), ui.PendingAttachments...), append([]string(nil), ui.PendingAttachNames...)
}

func (pg *Page) runTurnEffects(
	s *state.App,
	repo *RepoEntry,
	sessionID string,
	targetKey SessionUIKey,
	effs []turnEffect,
	asyncSend bool,
) {
	for _, eff := range effs {
		switch eff.Kind {
		case turnEffClearComposer:
			pg.clearComposerForTargetLocked(repo, sessionID, targetKey)
			stillActive := pg.ActiveSessionUIKey.IsEmpty() || pg.ActiveSessionUIKey == targetKey
			if stillActive && pg.ChatDraft != nil {
				pg.ChatDraft.Set("")
			}
			pg.schedulePersistProjectsState(s)
			pg.bumpDomains(s, DomainComposer)

		case turnEffPersistQueue:
			pg.markProjectsPersistDirtyLocked()
			pg.schedulePersistProjectsState(s)
			pg.bumpDomains(s, DomainComposer)

		case turnEffEnsurePoller:
			if sessionID != "" {
				pg.loadSessionEventsRPC(s, sessionID)
				pg.ensureStreamPoller(s, sessionID)
			}

		case turnEffDropOptimistic:
			if sessionID != "" && eff.OptID != "" {
				removeOptimisticUserMessage(pg, sessionID, eff.OptID)
				if asyncSend {
					pg.wakeDomainsFromBackground(s, DomainFeed)
				} else {
					pg.bumpDomains(s, DomainFeed)
				}
			}

		case turnEffFailOptimistic:
			if sessionID != "" && eff.OptID != "" {
				markOptimisticUserMessageFailed(pg, sessionID, eff.OptID, eff.ErrText)
			}
			pg.SessionStatusNotice = eff.ErrText
			if asyncSend {
				pg.wakeDomainsFromBackground(s, DomainFeed|DomainNav)
			} else {
				pg.bumpDomains(s, DomainFeed|DomainNav)
			}

		case turnEffStopRPC:
			if sessionID != "" {
				pg.execStopSessionRPC(s, sessionID)
			}

		case turnEffSendRPC:
			prompt := eff.Prompt
			if asyncSend && sessionID != "" && s != nil && s.IsLiveUI() {
				pg.execSendPromptAsync(s, repo, sessionID, targetKey, prompt)
			} else {
				pg.execSendPromptRPC(s, repo, sessionID, targetKey, prompt)
			}
		}
	}
}

func buildSessionSendInput(sid, clean, sendKey string, attachments []string) protocol.SessionSendInput {
	req := protocol.SessionSendInput{Id: sid, Text: clean, SendKey: &sendKey, InteractiveUI: true}
	if len(attachments) > 0 {
		atts := append([]string(nil), attachments...)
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
	return req
}

func (pg *Page) execSendPromptAsync(
	s *state.App,
	repo *RepoEntry,
	sid string,
	targetKey SessionUIKey,
	prompt chat.QueuedPrompt,
) {
	clean := strings.TrimSpace(prompt.Text)
	if repo == nil || (clean == "" && len(prompt.Attachments) == 0) || s == nil || s.Bridge == nil {
		pg.execSendPromptRPC(s, repo, sid, targetKey, prompt)
		return
	}
	if targetKey.IsEmpty() {
		targetKey = intSessionKey(sid)
	}
	sendKey := prompt.SendKey
	if sendKey == "" {
		sendKey = "send-" + rand.Text()
	}
	req := buildSessionSendInput(sid, clean, sendKey, prompt.Attachments)
	optID := pushOptimisticUserMessage(pg, sid, sendKey, clean, prompt.Attachments)
	_ = pg.stepTurnLocked(targetKey, turnEvent{Kind: turnEvBindOptimisticID, OptID: optID})
	pg.bump(s)

	s.Tasks().Go("chat-queue-drain-"+sid, func(context.Context) {
		ctx, cancel := rpcTimeoutCtx()
		_, err := s.Bridge.Call(ctx, protocol.OpSessionSend, req)
		cancel()
		pg.onMain(s, func() {
			pg.finishSendPromptOnMain(s, repo, sid, targetKey, optID, err)
		})
	})
}

func (pg *Page) finishSendPromptOnMain(
	s *state.App,
	repo *RepoEntry,
	sid string,
	targetKey SessionUIKey,
	optID string,
	err error,
) {
	if err != nil {
		reason := err.Error()
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || s.Disconnected() {
			reason = locales.ProjectUnconfirmed()
		}
		failEffs := pg.stepTurnLocked(targetKey, turnEvent{Kind: turnEvSendFailed, ErrText: reason})
		pg.runTurnEffects(s, repo, sid, targetKey, failEffs, false)
		if reason == locales.ProjectUnconfirmed() {
			pg.checkDelivery(s, sid, optID)
		}
		pg.bump(s)
		return
	}
	unarchivedOnSend := false
	if pg.viewingArchivedSessionID == sid {
		pg.viewingArchivedSessionID = ""
		unarchivedOnSend = true
	}
	if pg.optimisticArchived != nil && pg.optimisticArchived[sid] {
		pg.optimisticArchived[sid] = false
		unarchivedOnSend = true
	}
	okEffs := pg.stepTurnLocked(targetKey, turnEvent{Kind: turnEvSendSucceeded})
	if unarchivedOnSend {
		pg.bumpDomains(s, DomainNav)
	}
	pg.runTurnEffects(s, repo, sid, targetKey, okEffs, false)
	pg.bump(s)
}

func (pg *Page) execSendPromptRPC(
	s *state.App,
	repo *RepoEntry,
	targetSID string,
	targetKey SessionUIKey,
	prompt chat.QueuedPrompt,
) {
	clean := strings.TrimSpace(prompt.Text)
	if repo == nil || (clean == "" && len(prompt.Attachments) == 0) {
		if !targetKey.IsEmpty() {
			f := pg.TurnFacts[targetKey]
			if f.InFlight == InFlightSending {
				f.InFlight = InFlightNone
				f.InFlightPrompt = nil
				f.InFlightOptID = ""
				pg.TurnFacts[targetKey] = f
			}
		}
		return
	}

	sid := strings.TrimSpace(targetSID)
	if sid == "" {
		sid = pg.openWorkspaceSessionRPC(s, repo, targetKey)
		if sid == "" {
			pg.restoreUnsent(s, targetKey, prompt)
			return
		}
		targetKey = intSessionKey(sid)
	}
	if targetKey.IsEmpty() && sid != "" {
		targetKey = intSessionKey(sid)
	}

	if s == nil || s.Bridge == nil {
		// Offline unit-test mode without live Bridge: clear InFlightSending cleanly.
		f := pg.TurnFacts[targetKey]
		f.InFlight = InFlightNone
		f.InFlightPrompt = nil
		f.InFlightOptID = ""
		pg.TurnFacts[targetKey] = f
		pg.bump(s)
		return
	}

	sendKey := prompt.SendKey
	if sendKey == "" {
		sendKey = "send-" + rand.Text()
	}
	req := buildSessionSendInput(sid, clean, sendKey, prompt.Attachments)

	optID := pushOptimisticUserMessage(pg, sid, sendKey, clean, prompt.Attachments)
	_ = pg.stepTurnLocked(targetKey, turnEvent{Kind: turnEvBindOptimisticID, OptID: optID})
	pg.bump(s)

	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	_, err := s.Bridge.Call(ctx, protocol.OpSessionSend, req)
	pg.finishSendPromptOnMain(s, repo, sid, targetKey, optID, err)
}

func (pg *Page) execStopSessionRPC(s *state.App, sessionID string) {
	if sessionID == "" {
		return
	}
	sessKey := intSessionKey(sessionID)
	if s == nil || s.Bridge == nil {
		targetRepo := pg.repoForSessionLocked(sessionID)
		effs := pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
		pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, false)
		pg.bump(s)
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	err := s.Bridge.CallVoid(ctx, protocol.OpSessionStop, protocol.SessionStopInput{Id: sessionID})
	var effs []turnEffect
	var targetRepo *RepoEntry
	var hasRemainingQueue bool
	if err != nil {
		pg.SessionStatusNotice = err.Error()
		effs = pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvStopFailed})
	} else {
		pg.SessionStatusNotice = locales.ProjectsStopRequested()
		targetRepo = pg.repoForSessionLocked(sessionID)
		effs = pg.stepTurnLocked(sessKey, turnEvent{Kind: turnEvTurnSettled})
		hasRemainingQueue = pg.turnStateForKeyLocked(sessKey).Phase.IsBusy()
	}
	if pg.StreamSessionID == sessionID && !hasRemainingQueue {
		pg.stopStreamPoller()
	}
	pg.runTurnEffects(s, targetRepo, sessionID, sessKey, effs, true)
	pg.bump(s)
}
