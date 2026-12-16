package projects

import (
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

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
	complete := pg.loadSessionEventsRPC(s, sid)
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
