package channels

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// SetPendingChannelNoteCard attaches or clears a NoteCard embed on the channel composer.
func (pg *Page) SetPendingChannelNoteCard(s *state.App, noteID string) {
	ex := pg.getExtra()
	ex.pendingNoteCardID = strings.TrimSpace(noteID)
	if s != nil {
		pg.bump(s)
	}
}

func (pg *Page) setChannelNotice(s *state.App, err error, okMsg string) {
	ex := pg.getExtra()
	if err != nil {
		ex.statusNotice = locales.ChannelsError() + ": " + err.Error()
		ex.statusNoticeIsErr = true
	} else {
		ex.statusNotice = okMsg
		ex.statusNoticeIsErr = false
	}
	if s != nil {
		pg.bump(s)
	}
}

// CreateChannel dispatches channel.create to create a new collaboration channel.
func (pg *Page) CreateChannel(s *state.App, name, desc, repo string) error {
	return pg.CreateChannelWithMembers(s, name, desc, repo, nil)
}

// CreateChannelWithMembers creates a channel with optional agent members, or opens a
// direct channel when name is empty and exactly one agent is selected.
func (pg *Page) CreateChannelWithMembers(s *state.App, name, desc, repo string, memberAgentIDs []string) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	trimmedName := strings.TrimSpace(name)
	cleanAgents := make([]string, 0, len(memberAgentIDs))
	seen := make(map[string]bool, len(memberAgentIDs))
	for _, raw := range memberAgentIDs {
		id := strings.TrimSpace(strings.TrimPrefix(raw, "agent:"))
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		cleanAgents = append(cleanAgents, id)
	}
	ex := pg.getExtra()
	if trimmedName == "" {
		if len(cleanAgents) == 1 {
			ex.createOpenSig.Set(false)
			ex.createName.Set("")
			ex.createDesc.Set("")
			getChannelUX(ex).createMembers = nil
			pg.OpenDirectChannel(s, cleanAgents[0])
			return nil
		}
		return nil
	}
	req := protocol.ChannelRequest{Name: trimmedName}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	if len(cleanAgents) > 0 {
		members := make([]string, 0, len(cleanAgents))
		for _, id := range cleanAgents {
			members = append(members, protocol.ParticipantAgent(id).String())
		}
		req.Members = members
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpChannelCreate, req)
	if err == nil {
		ex.createOpenSig.Set(false)
		ex.createName.Set("")
		ex.createDesc.Set("")
		getChannelUX(ex).createMembers = nil
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCreated()+req.Name)
	return err
}

// AddChannelMember adds a user or agent participant to a channel.
func (pg *Page) AddChannelMember(s *state.App, channelID, participant string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(participant) == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMemberAdd, protocol.ChannelMemberRequest{
		Id:          strings.TrimSpace(channelID),
		Participant: strings.TrimSpace(participant),
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// RemoveChannelMember removes a user or agent participant from a channel.
func (pg *Page) RemoveChannelMember(s *state.App, channelID, participant string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(participant) == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMemberRemove, protocol.ChannelMemberRequest{
		Id:          strings.TrimSpace(channelID),
		Participant: strings.TrimSpace(participant),
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// UpdateChannel dispatches channel.update with updated channel metadata.
func (pg *Page) UpdateChannel(s *state.App, channelID, name, desc string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	req := protocol.ChannelUpdateInput{Id: channelID}
	if n := strings.TrimSpace(name); n != "" {
		req.Name = &n
	}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelUpdate, req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// PreviewDeleteChannel dispatches channel.previewDelete before permanent channel deletion.
func (pg *Page) PreviewDeleteChannel(s *state.App, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	prev, err := s.Bridge.Call(context.Background(), protocol.OpChannelPreviewDelete, protocol.ChannelDeleteInput{Id: channelID})
	ex := pg.getExtra()
	if err != nil {
		ex.previewDeleteInfo = locales.ChannelsPreviewDeleteFailed(err.Error())
	} else if len(prev.Does) > 0 {
		ex.previewDeleteInfo = locales.ChannelsConfirmDeleteIssue(channelID, strings.Join(prev.Does, " · "))
	} else {
		ex.previewDeleteInfo = locales.ChannelsConfirmDeleteChannel(channelID)
	}
	pg.bump(s)
	return err
}

// DeleteChannel dispatches channel.delete to permanently remove a channel.
func (pg *Page) DeleteChannel(s *state.App, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelDelete, protocol.ChannelDeleteInput{Id: channelID})
	ex := pg.getExtra()
	ex.previewDeleteInfo = ""
	pg.setChannelNotice(s, err, locales.ChannelsNoticeDeleted()+channelID)
	return err
}

// SetChannelArchived dispatches channel.archive.set to archive or restore a channel.
func (pg *Page) SetChannelArchived(s *state.App, channelID string, archived bool) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelArchiveSet, protocol.OnSet{Id: channelID, On: archived})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeArchiveUpdated())
	return err
}

// SwitchSelectedChannel switches the active channel while persisting per-channel drafts and resetting transient popovers.
func (pg *Page) SwitchSelectedChannel(s *state.App, nextID string) {
	pg.switchSelectedChannel(s, nextID)
}

func (pg *Page) switchSelectedChannel(s *state.App, nextID string) {
	prevID := pg.SelectedChannelID
	pg.SelectedChannelID = nextID
	s.RecordSelection(state.RouteChannels, nextID)
	if prevID == nextID {
		if s != nil {
			pg.bump(s)
		}
		return
	}
	ex := pg.getExtra()
	bumpIntSignal(ex.timelineRev)
	recordChannelVisit(ex, nextID)
	if prevID != "" {
		ex.draftByChannel[prevID] = ex.channelDraft
	}
	ex.channelDraft = ex.draftByChannel[nextID]
	if ex.channelDraft == nil {
		ex.channelDraft = newChannelDraft()
	}
	delete(ex.draftByChannel, nextID)
	pg.ChannelDraft = ex.channelDraft.text
	if ex.draftSwitchRev != nil {
		ex.draftSwitchRev.Set(ex.draftSwitchRev.Peek() + 1)
	}
	ex.autocompleteDismissed = ""
	ex.autocompleteIdx = 0
	ex.editingMsgID = ""
	ex.previewDeleteInfo = ""
	ex.threadRootMsg = nil
	ex.confirmDeleteMsgID = ""
	ex.confirmDeleteCronID = ""
	ex.rightPanelSig.Set(ChannelPanelNone)
	ex.searchQuery.Set("")
	ex.searchResults = nil
	ex.pinnedMessages = nil
	ex.statusNotice = ""
	ex.activeMsgID = ""
	ex.emojiPickerMsgID = ""
	if ex.emojiPickerSig != nil {
		ex.emojiPickerSig.Set(false)
	}
	ex.moreMenuMsgID = ""
	ex.quickReactMsgID = ""
	ex.editChName.Set("")
	ex.editChDesc.Set("")
	ex.editMsgDraft.Set("")
	if ex.channelVisibleLimit == nil {
		ex.channelVisibleLimit = make(map[string]int)
	}
	if ex.channelVisibleLimit[nextID] <= 0 {
		ex.channelVisibleLimit[nextID] = defaultChannelVisibleLimit
	}
	ex.timelineCacheValid = false
	pg.bump(s)
}

// OpenDirectChannel dispatches channel.direct.create for an agent or teammate.
func (pg *Page) OpenDirectChannel(s *state.App, agentID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	current := s.BeginTarget()
	s.CallOp("channels-open-direct-channel", 5*time.Second, protocol.OpChannelDirectCreate, protocol.ChannelDirectCreateInput{Agent: strings.TrimSpace(agentID)}, func(directID string, err error) {
		if !current() {
			return
		}
		directID = strings.TrimSpace(directID)
		if err != nil {
			s.NotifyError(locales.ChannelsError(), err)
			return
		}
		if directID == "" {
			s.NotifyInfo(locales.ChannelsError(), locales.ChannelsNoDirectChannel())
			return
		}
		pg.LocateChannel(s, directID)
		s.NavigateFrom(string(state.RouteChannels) + "/" + directID)
	})
}

// MarkChannelRead dispatches channel.markRead up to message number.
func (pg *Page) MarkChannelRead(s *state.App, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMarkRead, protocol.ChannelMarkReadInput{Id: channelID, Number: number})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMarkedRead())
	return err
}

// MarkChannelUnread dispatches channel.markUnread from message number.
func (pg *Page) MarkChannelUnread(s *state.App, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMarkUnread, protocol.ChannelMarkUnreadInput{Id: channelID, Number: number})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMarkedUnread())
	return err
}

// SetChannelNotify dispatches channel.notify.set with notification preference.
func (pg *Page) SetChannelNotify(s *state.App, channelID string, notify protocol.Notify) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelNotifySet, protocol.NotifyRequest{Id: channelID, Notify: notify})
	level := locales.ChannelsAll()
	switch notify {
	case protocol.NotifyMentions:
		level = locales.ChannelsMentions()
	case protocol.NotifyNone:
		level = locales.CommonMute()
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeNotifyLevel()+level)
	return err
}

// UpdateChannelMessage optimistically edits a message and dispatches channel.message.update (#051).
func (pg *Page) UpdateChannelMessage(s *state.App, msgID protocol.MessageId, text string) error {
	return pg.updateChannelMessageOptimistic(s, msgID, text)
}

// DeleteChannelMessage optimistically hides a message and dispatches channel.message.delete (#051).
func (pg *Page) DeleteChannelMessage(s *state.App, msgID protocol.MessageId) error {
	return pg.deleteChannelMessageOptimistic(s, msgID)
}

// SearchChannelMessages dispatches channel.message.search for the active channel.
func (pg *Page) SearchChannelMessages(s *state.App, channelID, query string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(query) == "" {
		return nil
	}
	req := protocol.MessageSearch{Text: strings.TrimSpace(query)}
	if channelID != "" {
		req.Channel = &channelID
	}
	hits, err := s.Bridge.Call(context.Background(), protocol.OpChannelMessageSearch, req)
	ex := pg.getExtra()
	if err == nil {
		msgs := make([]protocol.ChatMessage, 0, len(hits))
		for _, h := range hits {
			msgs = append(msgs, h.Message)
		}
		ex.searchResults = msgs
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSearchDone())
	return err
}

// LoadChannelPins dispatches channel.pin.list for the active channel.
func (pg *Page) LoadChannelPins(s *state.App, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	pins, err := s.Bridge.Call(context.Background(), protocol.OpChannelPinList, protocol.ChannelPinListInput{Id: channelID})
	ex := pg.getExtra()
	if err == nil {
		ex.pinnedMessages = pins
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticePinsRefreshed())
	return err
}

// SetMessagePinned optimistically updates pin state and dispatches channel.pin.set (#051).
func (pg *Page) SetMessagePinned(s *state.App, msgID protocol.MessageId, pinned bool) error {
	return pg.setMessagePinnedOptimistic(s, msgID, pinned)
}

// ToggleMessageReaction optimistically toggles an emoji reaction and dispatches channel.reaction.set (#050).
func (pg *Page) ToggleMessageReaction(s *state.App, msgID protocol.MessageId, emoji string, on bool) error {
	return pg.toggleMessageReactionOptimistic(s, msgID, emoji, on)
}

// CreateMessageThread dispatches channel.thread.create from a message.
func (pg *Page) CreateMessageThread(s *state.App, msgID protocol.MessageId) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpChannelThreadCreate, protocol.ChannelThreadCreateInput{Id: msgID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeThreadCreated())
	return err
}

// UploadChannelAttachment dispatches attachment.create from the channel composer via s.CallOp (VV-023).
func (pg *Page) UploadChannelAttachment(s *state.App, name, mimeType string, data []byte) error {
	return pg.uploadChannelAttachmentFor(s, pg.SelectedChannel(), name, mimeType, data)
}

func (pg *Page) uploadChannelAttachmentFor(s *state.App, channelID, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	if channelID == "" {
		channelID = pg.snapshotChannelView(s).ActiveID
	}
	if channelID == "" {
		return errors.New(locales.MobileNoChannel())
	}
	ex := pg.getExtra()
	activeID := pg.SelectedChannel()
	d := ex.draftFor(activeID, channelID)
	d.uploadGeneration++
	generation := d.uploadGeneration
	d.uploading = true
	d.statusNotice, d.statusNoticeIsErr = locales.MobileLoading(), false
	pg.bump(s)
	var thumb myui.ImageSource
	if strings.HasPrefix(strings.ToLower(mimeType), "image/") && len(data) > 0 {
		if decoded, decErr := myui.DecodeImage(data); decErr == nil {
			thumb = decoded
		}
	}
	req := protocol.AttachmentUpload{
		Name: name,
		Type: mimeType,
		Data: base64.StdEncoding.EncodeToString(data),
	}
	var uploadErr error
	s.CallOp("channels-attachment-upload", 15*time.Second, protocol.OpAttachmentCreate, req, func(up protocol.Attachment, err error) {
		if generation != d.uploadGeneration {
			return
		}
		d.uploading = false
		if err == nil && strings.TrimSpace(up.Id) == "" {
			err = errors.New(locales.MobileActionFailed())
		}
		uploadErr = err
		if err == nil {
			d.pendingAttachment, d.pendingAttachImg, d.pendingAttachID = name, thumb, up.Id
			d.statusNotice, d.statusNoticeIsErr = locales.ChannelsNoticeAttachmentReady()+name, false
		} else {
			d.statusNotice, d.statusNoticeIsErr = locales.MobileActionFailed(), true
		}
		active := ex.channelDraft == d
		if active {
			ex.timelineCacheValid = false
			pg.bump(s)
		}
	})
	return uploadErr
}

// CreateChannelIssue dispatches issue.create scoped to the channel's repo.
func (pg *Page) CreateChannelIssue(s *state.App, title, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(title) == "" {
		return nil
	}
	req := protocol.IssueRequest{Title: strings.TrimSpace(title)}
	if repo != "" {
		req.Repo = &repo
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueCreate, req)
	ex := pg.getExtra()
	if err == nil {
		ex.issueTitleDraft.Set("")
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// CreateChannelIssueWithDesc creates a linked issue carrying title, thread-context description, and bound repo (#099).
func (pg *Page) CreateChannelIssueWithDesc(s *state.App, title, description, repo string) error {
	trimmedTitle := strings.TrimSpace(title)
	if s == nil || s.Bridge == nil || trimmedTitle == "" {
		return nil
	}
	req := protocol.IssueRequest{Title: trimmedTitle}
	if d := strings.TrimSpace(description); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpIssueCreate, req)
	if err == nil {
		ux := getChannelUX(pg.getExtra())
		ux.promoteIssueOpenSig.Set(false)
		s.NotifyInfo(locales.ChannelsNoticeLinkedIssueCreated(), trimmedTitle)
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// UpdateChannelCron dispatches cron.update to toggle a channel cron job.
func (pg *Page) UpdateChannelCron(s *state.App, cronID string, enabled bool) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpCronUpdate, protocol.CronUpdateInput{Id: cronID, Enabled: &enabled})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCronUpdated())
	return err
}

// DeleteChannelCron dispatches cron.delete to remove a channel cron job.
func (pg *Page) DeleteChannelCron(s *state.App, cronID string) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpCronDelete, protocol.CronDeleteInput{Id: cronID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCronDeleted())
	return err
}

// SaveMessageMemory dispatches memory.create to persist an important channel message.
// AddChannelMemberWithPolicy adds a bot participant or updates its reply_policy in channelID.
func (pg *Page) AddChannelMemberWithPolicy(s *state.App, channelID, participant string, policy protocol.ChannelReplyPolicy) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(participant) == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpChannelMemberAdd, protocol.ChannelMemberRequest{
		Id:          channelID,
		Participant: participant,
		ReplyPolicy: &policy,
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

func (pg *Page) resolveMemoryBotID(s *state.App, msg MessageView) string {
	if msg.Agent != "" && !strings.EqualFold(msg.Agent, "orchestrator") {
		return strings.TrimPrefix(strings.TrimPrefix(msg.Agent, "agent:"), "bot:")
	}
	if col := collabSlicePeek(s); col != nil && col.Chat != nil {
		for _, ch := range col.Chat.Channels {
			if ch.Id == msg.ChannelID {
				if members := channelAgentMemberIDs(&ch); len(members) > 0 {
					return members[0]
				}
			}
		}
	}
	for _, ag := range pg.availableChannelAgents(pg.getExtra()) {
		if ag.Id != "" {
			return ag.Id
		}
	}
	return ""
}

// SaveMessageMemory saves a channel message into a real Bot's SQLite memory.
func (pg *Page) SaveMessageMemory(s *state.App, agent, text, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	botID := strings.TrimSpace(agent)
	if botID == "" || strings.EqualFold(botID, "orchestrator") {
		return nil
	}
	req := protocol.MemoryCreateInput{Agent: botID, Text: strings.TrimSpace(text)}
	if repo != "" {
		req.Repo = &repo
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpMemoryCreate, req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMemorySaved())
	return err
}

// SpeakChannelMessage dispatches media.speech.create to synthesize voice playback for a message.
func (pg *Page) SpeakChannelMessage(s *state.App, msgID, text string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	if msgID == "" {
		msgID = "speech-channel"
	}
	conn := "moss"
	rev := int64(1)
	if ps, err := s.Bridge.Call(context.Background(), protocol.OpProviderGet, protocol.NoInput{}); err == nil {
		if ps.Revision > 0 {
			rev = ps.Revision
		}
		if ps.Speech != nil && strings.TrimSpace(ps.Speech.Provider) != "" {
			conn = strings.TrimSpace(ps.Speech.Provider)
		} else {
			for _, item := range ps.Providers {
				if item.Kind == protocol.ProviderKindMoss && item.Enabled {
					conn = item.Id
					break
				}
			}
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.OpMediaSpeechCreate, protocol.MediaSpeechRequest{
		Id:         msgID,
		Text:       strings.TrimSpace(text),
		Voice:      "6c3152b1-1d4f-4e49-ade3-09f447712fec",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: conn,
		Revision:   rev,
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSpeechQueued())
	return err
}

// StopChannelSession dispatches session.stop for an active session in the channel.
func (pg *Page) StopChannelSession(s *state.App, sessionID string) error {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return nil
	}
	err := s.Bridge.CallVoid(context.Background(), protocol.OpSessionStop, protocol.SessionStopInput{Id: sessionID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSessionStopped()+sessionID)
	return err
}

// OpenQuickSwitcher opens or toggles the ⌘J QuickSwitcher modal on /channels.
func (pg *Page) OpenQuickSwitcher(s *state.App, open bool) {
	ex := pg.getExtra()
	if open {
		ex.quickSwitchQuery.Set("")
	}
	if ex.quickSwitcherOpenSig != nil {
		ex.quickSwitcherOpenSig.Set(open)
	}
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		if open {
			if !s.Env.Layers.Contains("channel-quick-switcher-layer") {
				s.Env.Layers.Push(design.LayerEntry{
					ID:             "channel-quick-switcher-layer",
					Kind:           design.LayerModal,
					TrapFocus:      true,
					CloseOnEscape:  true,
					CloseOnOutside: true,
					OnDismiss: func() {
						pg.OpenQuickSwitcher(s, false)
					},
				})
			}
		} else {
			s.Env.Layers.Remove("channel-quick-switcher-layer")
		}
	}
}

// OpenChannelPanel opens or switches the right-hand ChannelPanels drawer (Thread / Pins / Search / Info).
func (pg *Page) OpenChannelPanel(s *state.App, kind ChannelPanelKind, threadRoot *protocol.ChatMessage) {
	ex := pg.getExtra()
	ex.statusNotice, ex.statusNoticeIsErr = "", false
	next := kind
	if ex.rightPanelSig.Peek() == kind && threadRoot == nil {
		next = ChannelPanelNone
	}
	ex.rightPanelSig.Set(next)
	if threadRoot != nil {
		cp := *threadRoot
		ex.threadRootMsg = &cp
	}
	if next != ChannelPanelNone {
		pg.SetTab("chat")
	}
	pg.bump(s)
}

// OpenEmojiPicker opens the EmojiPicker popover anchored to the composer emoji trigger (or message target).
func (pg *Page) OpenEmojiPicker(s *state.App, msgID protocol.MessageId) {
	ex := pg.getExtra()
	sig := ex.emojiPickerSig
	wasOpen := sig != nil && sig.Peek()
	var next bool
	if wasOpen && ex.emojiPickerMsgID == msgID {
		next = false
	} else {
		next = true
		ex.emojiPickerMsgID = msgID
		ex.emojiSearchQuery.Set("")
	}
	if sig != nil {
		sig.Set(next)
	}
	if s != nil {
		pg.bump(s)
	}
}

// SetChannelReplyingMessage attaches or clears a quote-reply target above the channel composer.
func (pg *Page) SetChannelReplyingMessage(s *state.App, msg *protocol.ChatMessage) {
	ex := pg.getExtra()
	active := pg.SelectedChannel()
	if msg == nil {
		ex.replyingMsg = nil
	} else {
		cp := *msg
		d := ex.channelDraft
		if msg.Channel != "" {
			d = ex.draftFor(active, msg.Channel)
		}
		d.replyingMsg = &cp
	}
	if s != nil {
		pg.bump(s)
	}
}

// LocateChannel switches drafts through the same path as a sidebar selection.
func (pg *Page) LocateChannel(s *state.App, id string) {
	pg.SetTab("chat")
	pg.switchSelectedChannel(s, id)
}
