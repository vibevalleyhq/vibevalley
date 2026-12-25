package projects

import (
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
)

// A failed workspace open never creates a local session ID or a message.
func (pg *Page) restoreUnsent(s *state.App, key SessionUIKey, prompt chat.QueuedPrompt) {
	pg.stepTurnLocked(key, turnEvent{Kind: turnEvSendFailed, ErrText: locales.ProjectSessionNotOpened()})
	active := pg.activeSessionKeyLocked() == key
	ui := pg.activeUI()
	if active && pg.ChatDraft.Peek() == "" && len(ui.PendingAttachments) == 0 {
		ui.PendingAttachments = prompt.Attachments
		ui.PendingAttachNames = prompt.AttachNames
		pg.ChatDraft.Set(prompt.Text)
		pg.recordActiveDraftChanged(s, prompt.Text)
	} else {
		// Never overwrite a newer draft when focus changed while opening.
		facts := pg.TurnFacts[key]
		prompt.Paused = true
		facts.Queue = append([]chat.QueuedPrompt{prompt}, facts.Queue...)
		pg.TurnFacts[key] = facts
		pg.markProjectsPersistDirtyLocked()
	}
	pg.schedulePersistProjectsState(s)
	pg.bumpDomains(s, DomainComposer|DomainFeed)
}

// A failed read or truncated history cannot establish that delivery failed.
func (pg *Page) checkDelivery(s *state.App, sid, localID string) {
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

func (pg *Page) retryDelivery(s *state.App, repo *RepoEntry, m optimisticUserMsg) {
	if repo == nil || m.sessionID == "" || m.sendKey == "" {
		return
	}
	key := intSessionKey(m.sessionID)
	ux := chatUXFor(pg)
	found := false
	for i, cur := range ux.optimisticMsgs[m.sessionID] {
		if cur.localID == m.localID && cur.status == "failed" {
			ux.optimisticMsgs[m.sessionID][i].status = "retrying"
			found = true
			break
		}
	}
	if !found {
		return
	}
	removeOptimisticUserMessage(pg, m.sessionID, m.localID)
	effs := pg.stepTurnLocked(key, turnEvent{Kind: turnEvSubmitPrompt, Prompt: chat.QueuedPrompt{Text: m.text, Attachments: m.attachments, SendKey: m.sendKey}})
	for _, eff := range effs {
		if eff.Kind != turnEffClearComposer {
			pg.runTurnEffects(s, repo, m.sessionID, key, []turnEffect{eff}, false)
		}
	}
}
