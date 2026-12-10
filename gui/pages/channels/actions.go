package channels

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// SetPendingChannelNoteCard attaches or clears a NoteCard embed on the channel composer.
func (pg *Page) SetPendingChannelNoteCard(s *shell.Shell, noteID string) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.pendingNoteCardID = strings.TrimSpace(noteID)
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// SendChannelMessage appends an optimistic LocalChatMessage and dispatches channel.message.send.
func (pg *Page) SendChannelMessage(s *shell.Shell, channelID, body, noteCardID string) {
	text := strings.TrimSpace(body)
	noteCard := strings.TrimSpace(noteCardID)
	ex := pg.getExtra()
	hasPendingAttach := false
	pg.extraMu.Lock()
	if ex.pendingAttachID != "" || ex.pendingAttachment != "" {
		hasPendingAttach = true
	}
	pg.extraMu.Unlock()
	if channelID == "" || (text == "" && noteCard == "" && !hasPendingAttach) {
		return
	}

	pg.mu.Lock()
	pg.NextLocalMsgSeq++
	seq := pg.NextLocalMsgSeq
	msgID := fmt.Sprintf("local-msg-%d", seq)
	author := "你"
	if s != nil && s.LocaleCode() == "en" {
		author = "You"
	}
	msg := LocalChatMessage{
		ID:         msgID,
		Author:     author,
		Body:       text,
		NoteCardID: noteCard,
		Optimistic: true,
	}
	if pg.LocalMessages == nil {
		pg.LocalMessages = make(map[string][]LocalChatMessage)
	}
	pg.LocalMessages[channelID] = append(pg.LocalMessages[channelID], msg)
	pg.mu.Unlock()

	if pg.ChannelDraft != nil {
		pg.ChannelDraft.Set("")
	}
	if ex.scrollState != nil {
		pg.extraMu.Lock()
		clearChannelScrollAnchorLocked(ex)
		pg.extraMu.Unlock()
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
		bumpIntSignal(ex.timelineRev)
	}
	var attachIDs []string
	var picked []PickedChannelName
	var replyToNum *int64
	pg.extraMu.Lock()
	if ex.pendingAttachID != "" {
		attachIDs = append(attachIDs, ex.pendingAttachID)
	}
	picked = append(picked, ex.pickedNames...)
	if ex.replyingMsg != nil && ex.replyingMsg.Number > 0 {
		num := ex.replyingMsg.Number
		replyToNum = &num
	}
	ex.pickedNames = nil
	ex.replyingMsg = nil
	ex.pendingNoteCardID = ""
	ex.pendingAttachment = ""
	ex.pendingAttachID = ""
	ex.pendingAttachImg = nil
	pg.extraMu.Unlock()

	if s != nil && s.Bridge != nil {
		reqKey := fmt.Sprintf("collab:send:%s:%d", channelID, seq)
		wireText := SpellOutChannelMentions(text, picked)
		req := protocol.SayRequest{
			Id:      channelID,
			Text:    wireText,
			SendKey: &reqKey,
			ReplyTo: replyToNum,
		}
		if len(attachIDs) > 0 {
			req.Attachments = &attachIDs
		}
		_, _ = s.Bridge.CallOptimistic(
			context.Background(),
			protocol.SliceKindCollab,
			reqKey,
			"Send message to #"+channelID,
			protocol.EndpointChannelMessageSend.Op(),
			req,
		)
	}
	if s != nil {
		s.Bump()
	}
}

func (pg *Page) setChannelNotice(s *shell.Shell, err error, okMsg string) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.ChannelsError() + ": " + err.Error()
		ex.statusNoticeIsErr = true
	} else {
		ex.statusNotice = okMsg
		ex.statusNoticeIsErr = false
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// CreateChannel dispatches channel.create to create a new collaboration channel.
func (pg *Page) CreateChannel(s *shell.Shell, name, desc, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(name) == "" {
		return nil
	}
	req := protocol.ChannelRequest{Name: strings.TrimSpace(name)}
	if d := strings.TrimSpace(desc); d != "" {
		req.Description = &d
	}
	if r := strings.TrimSpace(repo); r != "" {
		req.Repo = &r
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelCreate.Op(), req)
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil {
		ex.createOpen = false
		ex.createName.Set("")
		ex.createDesc.Set("")
	}
	pg.extraMu.Unlock()
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCreated()+req.Name)
	return err
}

// UpdateChannel dispatches channel.update with updated channel metadata.
func (pg *Page) UpdateChannel(s *shell.Shell, channelID, name, desc string) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelUpdate.Op(), req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// PreviewDeleteChannel dispatches channel.previewDelete before permanent channel deletion.
func (pg *Page) PreviewDeleteChannel(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelPreviewDelete.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err != nil {
		ex.previewDeleteInfo = "预览失败: " + err.Error()
	} else {
		ex.previewDeleteInfo = fmt.Sprintf("确认删除 #%s (%dB 影响评估)", channelID, len(raw.Payload))
	}
	pg.extraMu.Unlock()
	s.Bump()
	return err
}

// DeleteChannel dispatches channel.delete to permanently remove a channel.
func (pg *Page) DeleteChannel(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDelete.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.previewDeleteInfo = ""
	ex.optionsOpen = false
	pg.extraMu.Unlock()
	pg.setChannelNotice(s, err, locales.ChannelsNoticeDeleted()+channelID)
	return err
}

// SetChannelArchived dispatches channel.archive.set to archive or restore a channel.
func (pg *Page) SetChannelArchived(s *shell.Shell, channelID string, archived bool) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelArchiveSet.Op(), protocol.OnSet{Id: channelID, On: archived})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeArchiveUpdated())
	return err
}

// SwitchSelectedChannel switches the active channel while persisting per-channel drafts and resetting transient popovers.
func (pg *Page) SwitchSelectedChannel(s *shell.Shell, nextID string) {
	pg.switchSelectedChannel(s, nextID)
}

func (pg *Page) switchSelectedChannel(s *shell.Shell, nextID string) {
	pg.mu.Lock()
	prevID := pg.SelectedChannelID
	pg.SelectedChannelID = nextID
	pg.mu.Unlock()
	if prevID == nextID {
		if s != nil {
			s.Bump()
		}
		return
	}
	ex := pg.getExtra()
	bumpIntSignal(ex.timelineRev)
	pg.extraMu.Lock()
	recordChannelVisitLocked(ex, nextID)
	clearChannelScrollAnchorLocked(ex)
	if ex.draftByChannel == nil {
		ex.draftByChannel = make(map[string]string)
	}
	if pg.ChannelDraft != nil && prevID != "" {
		ex.draftByChannel[prevID] = pg.ChannelDraft.Peek()
	}
	nextDraft := ex.draftByChannel[nextID]
	ex.pendingNoteCardID = ""
	ex.pendingAttachment = ""
	ex.pendingAttachID = ""
	ex.pendingAttachImg = nil
	ex.pickedNames = nil
	ex.replyingMsg = nil
	ex.editingMsgID = ""
	ex.previewDeleteInfo = ""
	ex.threadRootMsg = nil
	ex.statusNotice = ""
	ex.statusNoticeIsErr = false
	ex.confirmDeleteMsgID = ""
	ex.confirmDeleteCronID = ""
	ex.optionsOpen = false
	ex.searchOpen = false
	ex.pinsOpen = false
	ex.emojiPickerOpen = false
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
	pg.extraMu.Unlock()
	if pg.ChannelDraft != nil {
		pg.ChannelDraft.Set(nextDraft)
	}
	if s != nil {
		s.Bump()
	}
}

// OpenDirectChannel dispatches channel.direct.create for an agent or teammate.
func (pg *Page) OpenDirectChannel(s *shell.Shell, agentID string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(agentID) == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDirectCreate.Op(), protocol.ChannelDirectCreateInput{Agent: strings.TrimSpace(agentID)})
	if err == nil && len(raw.Payload) > 0 {
		var directID string
		if json.Unmarshal(raw.Payload, &directID) == nil && directID != "" {
			pg.switchSelectedChannel(s, directID)
		} else {
			var ch protocol.Channel
			if json.Unmarshal(raw.Payload, &ch) == nil && ch.Id != "" {
				pg.switchSelectedChannel(s, ch.Id)
			}
		}
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeDirectOpened()+agentID)
	return err
}

// MarkChannelRead dispatches channel.markRead up to message number.
func (pg *Page) MarkChannelRead(s *shell.Shell, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMarkRead.Op(), protocol.ChannelMarkReadInput{Id: channelID, Number: number})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMarkedRead())
	return err
}

// MarkChannelUnread dispatches channel.markUnread from message number.
func (pg *Page) MarkChannelUnread(s *shell.Shell, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMarkUnread.Op(), protocol.ChannelMarkUnreadInput{Id: channelID, Number: number})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMarkedUnread())
	return err
}

// SetChannelNotify dispatches channel.notify.set with notification preference.
func (pg *Page) SetChannelNotify(s *shell.Shell, channelID string, notify protocol.Notify) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelNotifySet.Op(), protocol.NotifyRequest{Id: channelID, Notify: notify})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeNotifyLevel()+string(notify))
	return err
}

// UpdateChannelMessage optimistically edits a message and dispatches channel.message.update (#051).
func (pg *Page) UpdateChannelMessage(s *shell.Shell, msgID protocol.MessageId, text string) error {
	return pg.updateChannelMessageOptimistic(s, msgID, text)
}

// DeleteChannelMessage optimistically hides a message and dispatches channel.message.delete (#051).
func (pg *Page) DeleteChannelMessage(s *shell.Shell, msgID protocol.MessageId) error {
	return pg.deleteChannelMessageOptimistic(s, msgID)
}

// SearchChannelMessages dispatches channel.message.search for the active channel.
func (pg *Page) SearchChannelMessages(s *shell.Shell, channelID, query string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(query) == "" {
		return nil
	}
	req := protocol.MessageSearch{Text: strings.TrimSpace(query)}
	if channelID != "" {
		req.Channel = &channelID
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMessageSearch.Op(), req)
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil && len(raw.Payload) > 0 {
		var hits []protocol.ChatMessage
		if json.Unmarshal(raw.Payload, &hits) == nil {
			ex.searchResults = hits
		}
	}
	pg.extraMu.Unlock()
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSearchDone())
	return err
}

// LoadChannelPins dispatches channel.pin.list for the active channel.
func (pg *Page) LoadChannelPins(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelPinList.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil && len(raw.Payload) > 0 {
		var pins []protocol.ChatMessage
		if json.Unmarshal(raw.Payload, &pins) == nil {
			ex.pinnedMessages = pins
		}
	}
	pg.extraMu.Unlock()
	pg.setChannelNotice(s, err, locales.ChannelsNoticePinsRefreshed())
	return err
}

// SetMessagePinned optimistically updates pin state and dispatches channel.pin.set (#051).
func (pg *Page) SetMessagePinned(s *shell.Shell, msgID protocol.MessageId, pinned bool) error {
	return pg.setMessagePinnedOptimistic(s, msgID, pinned)
}

// ToggleMessageReaction optimistically toggles an emoji reaction and dispatches channel.reaction.set (#050).
func (pg *Page) ToggleMessageReaction(s *shell.Shell, msgID protocol.MessageId, emoji string, on bool) error {
	return pg.toggleMessageReactionOptimistic(s, msgID, emoji, on)
}

// CreateMessageThread dispatches channel.thread.create from a message.
func (pg *Page) CreateMessageThread(s *shell.Shell, msgID protocol.MessageId) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelThreadCreate.Op(), protocol.ChannelThreadCreateInput{Id: msgID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeThreadCreated())
	return err
}

// UploadChannelAttachment dispatches attachment.create from the channel composer via s.RunRPCAsync (VV-023).
func (pg *Page) UploadChannelAttachment(s *shell.Shell, name, mimeType string, data []byte) error {
	if s == nil || s.Bridge == nil {
		return nil
	}
	var retErr error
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
	s.RunRPCAsync("channel-attachment-upload", 15*time.Second, protocol.EndpointAttachmentCreate.Op(), req, func(raw bridge.CallReply, err error) {
		retErr = err
		ex := pg.getExtra()
		pg.extraMu.Lock()
		ex.pendingAttachment = name
		ex.pendingAttachImg = thumb
		if err == nil && len(raw.Payload) > 0 {
			var up struct {
				Id string `json:"id"`
			}
			if json.Unmarshal(raw.Payload, &up) == nil && up.Id != "" {
				ex.pendingAttachID = up.Id
			}
		}
		pg.extraMu.Unlock()
		pg.setChannelNotice(s, err, locales.ChannelsNoticeAttachmentReady()+name)
	})
	return retErr
}

// CreateChannelIssue dispatches issue.create scoped to the channel's repo.
func (pg *Page) CreateChannelIssue(s *shell.Shell, title, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(title) == "" {
		return nil
	}
	req := protocol.IssueRequest{Title: strings.TrimSpace(title)}
	if repo != "" {
		req.Repo = &repo
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil {
		ex.issueTitleDraft.Set("")
	}
	pg.extraMu.Unlock()
	pg.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// CreateChannelIssueWithDesc creates a linked issue carrying title, thread-context description, and bound repo (#099).
func (pg *Page) CreateChannelIssueWithDesc(s *shell.Shell, title, description, repo string) error {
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
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	if err == nil {
		ex := pg.getExtra()
		pg.extraMu.Lock()
		ux := getChannelUXLocked(ex)
		pg.extraMu.Unlock()
		ux.promoteIssueOpenSig.Set(false)
		s.NotifyInfo(locales.ChannelsNoticeLinkedIssueCreated(), trimmedTitle)
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// UpdateChannelCron dispatches cron.update to toggle a channel cron job.
func (pg *Page) UpdateChannelCron(s *shell.Shell, cronID string, enabled bool) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointCronUpdate.Op(), protocol.CronUpdateInput{Id: cronID, Enabled: &enabled})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCronUpdated())
	return err
}

// DeleteChannelCron dispatches cron.delete to remove a channel cron job.
func (pg *Page) DeleteChannelCron(s *shell.Shell, cronID string) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointCronDelete.Op(), protocol.CronDeleteInput{Id: cronID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCronDeleted())
	return err
}

// SaveMessageMemory dispatches memory.create to persist an important channel message.
func (pg *Page) SaveMessageMemory(s *shell.Shell, agent, text, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	if agent == "" {
		agent = "orchestrator"
	}
	req := protocol.MemoryCreateInput{Agent: agent, Text: strings.TrimSpace(text)}
	if repo != "" {
		req.Repo = &repo
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointMemoryCreate.Op(), req)
	pg.setChannelNotice(s, err, locales.ChannelsNoticeMemorySaved())
	return err
}

// SpeakChannelMessage dispatches media.speech.create to synthesize voice playback for a message.
func (pg *Page) SpeakChannelMessage(s *shell.Shell, msgID, text string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	if msgID == "" {
		msgID = "speech-channel"
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointMediaSpeechCreate.Op(), protocol.MediaSpeechRequest{
		Id:         msgID,
		Text:       strings.TrimSpace(text),
		Voice:      "alloy",
		Format:     protocol.MediaAudioFormatMp3,
		Connection: "default",
		Revision:   1,
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSpeechQueued())
	return err
}

// StopChannelSession dispatches session.stop for an active session in the channel.
func (pg *Page) StopChannelSession(s *shell.Shell, sessionID string) error {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSessionStopped()+sessionID)
	return err
}

// OpenQuickSwitcher opens or toggles the ⌘J QuickSwitcher modal on /channels.
func (pg *Page) OpenQuickSwitcher(s *shell.Shell, open bool) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.quickSwitcherOpen = open
	if open {
		ex.quickSwitchQuery.Set("")
		ex.quickSwitchIdx = 0
	}
	pg.extraMu.Unlock()
	if ex.quickSwitcherOpenSig != nil {
		ex.quickSwitcherOpenSig.Set(open)
	}
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		if open {
			if !s.Env.Layers.Contains("channel-quick-switcher-layer") {
				s.Env.Layers.Push(design.LayerEntry{
					ID:             "channel-quick-switcher-layer",
					Kind:           design.LayerPopover,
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
	if s != nil {
		s.Bump()
	}
}

// OpenChannelPanel opens or switches the right-hand ChannelPanels drawer (Thread / Pins / Search / Info).
func (pg *Page) OpenChannelPanel(s *shell.Shell, kind ChannelPanelKind, threadRoot *protocol.ChatMessage) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if ex.rightPanel == kind && threadRoot == nil {
		ex.rightPanel = ChannelPanelNone
	} else {
		ex.rightPanel = kind
	}
	if threadRoot != nil {
		cp := *threadRoot
		ex.threadRootMsg = &cp
	}
	ux := getChannelUXLocked(ex)
	openNow := ex.rightPanel != ChannelPanelNone
	pg.extraMu.Unlock()
	if ux.rightPanelOpenSig != nil {
		ux.rightPanelOpenSig.Set(openNow)
	}
	if s != nil {
		s.Bump()
	}
}

// OpenEmojiPicker opens the EmojiPicker popover anchored to the composer emoji trigger (or message target).
func (pg *Page) OpenEmojiPicker(s *shell.Shell, msgID protocol.MessageId) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if ex.emojiPickerOpen && ex.emojiPickerMsgID == msgID {
		ex.emojiPickerOpen = false
	} else {
		ex.emojiPickerOpen = true
		ex.emojiPickerMsgID = msgID
		ex.emojiSearchQuery.Set("")
	}
	next := ex.emojiPickerOpen
	sig := ex.emojiPickerSig
	pg.extraMu.Unlock()
	if sig != nil {
		sig.Set(next)
	}
	if s != nil {
		s.Bump()
	}
}

// SetChannelReplyingMessage attaches or clears a quote-reply target above the channel composer.
func (pg *Page) SetChannelReplyingMessage(s *shell.Shell, msg *protocol.ChatMessage) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if msg == nil {
		ex.replyingMsg = nil
	} else {
		cp := *msg
		ex.replyingMsg = &cp
	}
	pg.extraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}
