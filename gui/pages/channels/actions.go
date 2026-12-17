package channels

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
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
		pg.bump(s)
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
		pg.bump(s)
	}
}

// CreateChannel dispatches channel.create to create a new collaboration channel.
func (pg *Page) CreateChannel(s *shell.Shell, name, desc, repo string) error {
	return pg.CreateChannelWithMembers(s, name, desc, repo, nil)
}

// CreateChannelWithMembers creates a channel with optional agent members, or opens a
// direct channel when name is empty and exactly one agent is selected.
func (pg *Page) CreateChannelWithMembers(s *shell.Shell, name, desc, repo string, memberAgentIDs []string) error {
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
			pg.extraMu.Lock()
			getChannelUXLocked(ex).createMembers = nil
			pg.extraMu.Unlock()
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
			if strings.EqualFold(id, "orchestrator") {
				continue
			}
			members = append(members, protocol.ParticipantAgent(id).String())
		}
		req.Members = members
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelCreate.Op(), req)
	if err == nil {
		ex.createOpenSig.Set(false)
		ex.createName.Set("")
		ex.createDesc.Set("")
		pg.extraMu.Lock()
		getChannelUXLocked(ex).createMembers = nil
		pg.extraMu.Unlock()
	}
	pg.setChannelNotice(s, err, locales.ChannelsNoticeCreated()+req.Name)
	return err
}

// AddChannelMember adds a user or agent participant to a channel.
func (pg *Page) AddChannelMember(s *shell.Shell, channelID, participant string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(participant) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMemberAdd.Op(), protocol.ChannelMemberRequest{
		Id:          strings.TrimSpace(channelID),
		Participant: strings.TrimSpace(participant),
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// RemoveChannelMember removes a user or agent participant from a channel.
func (pg *Page) RemoveChannelMember(s *shell.Shell, channelID, participant string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(channelID) == "" || strings.TrimSpace(participant) == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMemberRemove.Op(), protocol.ChannelMemberRequest{
		Id:          strings.TrimSpace(channelID),
		Participant: strings.TrimSpace(participant),
	})
	pg.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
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
	pg.bump(s)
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
	s.RecordSelection(shell.RouteChannels, nextID)
	if prevID == nextID {
		if s != nil {
			pg.bump(s)
		}
		return
	}
	ex := pg.getExtra()
	bumpIntSignal(ex.timelineRev)
	pg.extraMu.Lock()
	recordChannelVisitLocked(ex, nextID)
	clearChannelScrollAnchorLocked(ex)
	if prevID != "" {
		if pg.ChannelDraft != nil {
			ex.text = pg.ChannelDraft.Peek()
		}
		ex.draftByChannel[prevID] = ex.channelDraft
	}
	ex.channelDraft = ex.draftByChannel[nextID]
	if ex.channelDraft == nil {
		ex.channelDraft = &channelDraft{}
	}
	delete(ex.draftByChannel, nextID)
	nextDraft := ex.text
	ex.autocompleteDismissed = ""
	ex.autocompleteIdx = 0
	ex.editingMsgID = ""
	ex.previewDeleteInfo = ""
	ex.threadRootMsg = nil
	ex.confirmDeleteMsgID = ""
	ex.confirmDeleteCronID = ""
	ex.rightPanel = ChannelPanelNone
	ux := getChannelUXLocked(ex)
	ux.rightPanelOpenSig.Set(false)
	if ux.bindPopoverSig != nil {
		ux.bindPopoverSig.Set(false)
	}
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
	pg.extraMu.Unlock()
	if pg.ChannelDraft != nil {
		pg.ChannelDraft.Set(nextDraft)
	}
	if s != nil {
		pg.bump(s)
	}
}

// OpenDirectChannel dispatches channel.direct.create for an agent or teammate.
func (pg *Page) OpenDirectChannel(s *shell.Shell, agentID string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(agentID) == "" {
		return
	}
	current := s.BeginTarget()
	shell.CallRPCAsync(s, "open-direct-channel", 5*time.Second, protocol.EndpointChannelDirectCreate, protocol.ChannelDirectCreateInput{Agent: strings.TrimSpace(agentID)}, func(directID string, err error) {
		if !current() {
			return
		}
		directID = strings.TrimSpace(directID)
		if err != nil {
			s.NotifyError(locales.ChannelsError(), err)
			return
		}
		if directID == "" {
			s.NotifyInfo(locales.ChannelsError(), uxSwitchLabel(s, "未收到私聊标识，请刷新后重试。", "No direct channel returned. Refresh and try again."))
			return
		}
		pg.LocateChannel(s, directID)
		s.NavigateFrom(string(shell.RouteChannels) + "/" + directID)
	})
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
	hits, err := shell.CallRPC[[]protocol.ChatMessage](context.Background(), s, protocol.EndpointChannelMessageSearch, req)
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil {
		ex.searchResults = hits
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
	pins, err := shell.CallRPC[[]protocol.ChatMessage](context.Background(), s, protocol.EndpointChannelPinList, protocol.ChannelPinListInput{Id: channelID})
	ex := pg.getExtra()
	pg.extraMu.Lock()
	if err == nil {
		ex.pinnedMessages = pins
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
	return pg.uploadChannelAttachmentFor(s, pg.SelectedChannel(), name, mimeType, data)
}

func (pg *Page) uploadChannelAttachmentFor(s *shell.Shell, channelID, name, mimeType string, data []byte) error {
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
	pg.extraMu.Lock()
	d := ex.draftFor(activeID, channelID)
	d.uploadGeneration++
	generation := d.uploadGeneration
	d.uploading = true
	d.statusNotice, d.statusNoticeIsErr = locales.MobileLoading(), false
	pg.extraMu.Unlock()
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
	type uploadResp struct {
		Id string `json:"id"`
	}
	var uploadErr error
	shell.CallRPCAsync(s, "channel-attachment-upload", 15*time.Second, protocol.EndpointAttachmentCreate, req, func(up uploadResp, err error) {
		pg.extraMu.Lock()
		if generation != d.uploadGeneration {
			pg.extraMu.Unlock()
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
		}
		pg.extraMu.Unlock()
		if active {
			pg.bump(s)
		}
	})
	return uploadErr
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
	agent = strings.TrimSpace(agent)
	if agent == "" {
		if ags := pg.availableChannelAgents(pg.getExtra()); len(ags) > 0 {
			agent = ags[0].Id
		} else {
			agent = "default"
		}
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
	conn := "moss"
	rev := int64(1)
	if ps, err := shell.CallRPC[protocol.ProviderStatus](context.Background(), s, protocol.EndpointProviderGet, nil); err == nil {
		if ps.Revision > 0 {
			rev = ps.Revision
		}
		if ps.Speech != nil && strings.TrimSpace(ps.Speech.Connection) != "" {
			conn = strings.TrimSpace(ps.Speech.Connection)
		} else {
			for _, c := range ps.Connections {
				if c.Adapter == protocol.ProviderConnectionAdapterMoss && c.Enabled {
					conn = c.Id
					break
				}
			}
		}
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointMediaSpeechCreate.Op(), protocol.MediaSpeechRequest{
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
func (pg *Page) OpenChannelPanel(s *shell.Shell, kind ChannelPanelKind, threadRoot *protocol.ChatMessage) {
	ex := pg.getExtra()
	pg.extraMu.Lock()
	ex.statusNotice, ex.statusNoticeIsErr = "", false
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
	if openNow {
		pg.SetTab("chat")
	}
	if ux.rightPanelOpenSig != nil {
		ux.rightPanelOpenSig.Set(openNow)
	}
	if s != nil {
		pg.bump(s)
	}
}

// OpenEmojiPicker opens the EmojiPicker popover anchored to the composer emoji trigger (or message target).
func (pg *Page) OpenEmojiPicker(s *shell.Shell, msgID protocol.MessageId) {
	ex := pg.getExtra()
	sig := ex.emojiPickerSig
	wasOpen := sig != nil && sig.Peek()
	pg.extraMu.Lock()
	var next bool
	if wasOpen && ex.emojiPickerMsgID == msgID {
		next = false
	} else {
		next = true
		ex.emojiPickerMsgID = msgID
		ex.emojiSearchQuery.Set("")
	}
	pg.extraMu.Unlock()
	if sig != nil {
		sig.Set(next)
	}
	if s != nil {
		pg.bump(s)
	}
}

// SetChannelReplyingMessage attaches or clears a quote-reply target above the channel composer.
func (pg *Page) SetChannelReplyingMessage(s *shell.Shell, msg *protocol.ChatMessage) {
	ex := pg.getExtra()
	active := pg.SelectedChannel()
	pg.extraMu.Lock()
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
	pg.extraMu.Unlock()
	if s != nil {
		pg.bump(s)
	}
}

// LocateChannel switches drafts through the same path as a sidebar selection.
func (pg *Page) LocateChannel(s *shell.Shell, id string) {
	pg.SetTab("chat")
	pg.switchSelectedChannel(s, id)
}
