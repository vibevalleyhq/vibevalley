package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

type channelComposerExtra struct {
	pendingNoteCardID   string
	pendingAttachment   string
	pendingAttachID     string
	pendingAttachImg    myui.ImageSource
	teammatesOpen       bool
	createOpen          bool
	createName          *myui.Signal[string]
	createDesc          *myui.Signal[string]
	optionsOpen         bool
	editChName          *myui.Signal[string]
	editChDesc          *myui.Signal[string]
	searchOpen          bool
	searchQuery         *myui.Signal[string]
	searchResults       []protocol.ChatMessage
	pinsOpen            bool
	pinnedMessages      []protocol.ChatMessage
	activeMsgID         protocol.MessageId
	editMsgDraft        *myui.Signal[string]
	previewDeleteInfo   string
	issueTitleDraft     *myui.Signal[string]
	crons               []protocol.Cron
	statusNotice        string
	statusNoticeIsErr   bool
	confirmDeleteMsgID  protocol.MessageId
	confirmDeleteCronID string

	// Deep Channel ChatUI state (ChannelPanels, EmojiPicker, QuickSwitcher, Thread, Mentions, Shiki wrap)
	rightPanel           ChannelPanelKind
	threadRootMsg        *protocol.ChatMessage
	threadReplyDraft     *myui.Signal[string]
	threadReplies        map[string][]LocalChatMessage
	emojiPickerOpen      bool
	emojiPickerMsgID     protocol.MessageId
	emojiSearchQuery     *myui.Signal[string]
	quickSwitcherOpen    bool
	quickSwitcherOpenSig *myui.Signal[bool]
	quickSwitchQuery     *myui.Signal[string]
	pickedNames          []PickedChannelName
	codeWrapMap          map[string]bool

	// Floating hover toolbar, inline edit, quote-reply & composer focus state (MessageParts.tsx / Composer.tsx)
	hoverRev, timelineRev  *myui.Signal[int]
	hoveredMsgID           protocol.MessageId
	editingMsgID           protocol.MessageId
	quickReactMsgID        protocol.MessageId
	moreMenuMsgID          protocol.MessageId
	replyingMsg            *protocol.ChatMessage
	composerFocused        bool
	composerFocusedSig     *myui.Signal[bool]
	scrollState            *myui.ScrollState
	lastScrollChannel      string
	lastScrollSig          string
	draftByChannel         map[string]string
	autocompleteIdx        int
	autocompleteDismissed  string
	composerCaret          int
	quickSwitchIdx         int
	timelineCacheKey       string
	timelineCacheSnap      channelTimelineSnapshot
	timelineCacheValid     bool
	timelineSortCount      int64
	channelMessages        map[string][]protocol.ChatMessage
	channelMessagesSeq     map[string]int64
	channelMessagesFetched map[string]bool
	channelMessagesLoading map[string]bool
	channelVisibleLimit    map[string]int
	ux                     *channelUXState
}

var channelExtraMu sync.Mutex

func getChannelExtra(w *Workbench) *channelComposerExtra {
	channelExtraMu.Lock()
	defer channelExtraMu.Unlock()
	if w != nil && w.channelExtra != nil {
		return w.channelExtra
	}
	ex := &channelComposerExtra{
		teammatesOpen:          true,
		createName:             myui.NewSignal(""),
		createDesc:             myui.NewSignal(""),
		editChName:             myui.NewSignal(""),
		editChDesc:             myui.NewSignal(""),
		searchQuery:            myui.NewSignal(""),
		editMsgDraft:           myui.NewSignal(""),
		issueTitleDraft:        myui.NewSignal(""),
		threadReplyDraft:       myui.NewSignal(""),
		threadReplies:          make(map[string][]LocalChatMessage),
		emojiSearchQuery:       myui.NewSignal(""),
		quickSwitcherOpenSig:   myui.NewSignal(false),
		quickSwitchQuery:       myui.NewSignal(""),
		codeWrapMap:            make(map[string]bool),
		hoverRev:               myui.NewSignal(0),
		timelineRev:            myui.NewSignal(0),
		composerFocusedSig:     myui.NewSignal(false),
		scrollState:            myui.NewScrollState(),
		draftByChannel:         make(map[string]string),
		channelMessages:        make(map[string][]protocol.ChatMessage),
		channelMessagesSeq:     make(map[string]int64),
		channelMessagesFetched: make(map[string]bool),
		channelMessagesLoading: make(map[string]bool),
		channelVisibleLimit:    make(map[string]int),
	}
	if w != nil {
		w.channelExtra = ex
	}
	return ex
}

// SetPendingChannelNoteCard attaches or clears a NoteCard embed on the channel composer.
func (w *Workbench) SetPendingChannelNoteCard(s *shell.Shell, noteID string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ex.pendingNoteCardID = strings.TrimSpace(noteID)
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// SendChannelMessage appends an optimistic LocalChatMessage and dispatches channel.message.send.
func (w *Workbench) SendChannelMessage(s *shell.Shell, channelID, body, noteCardID string) {
	text := strings.TrimSpace(body)
	noteCard := strings.TrimSpace(noteCardID)
	hasPendingAttach := false
	channelExtraMu.Lock()
	if ex := w.channelExtra; ex != nil && (ex.pendingAttachID != "" || ex.pendingAttachment != "") {
		hasPendingAttach = true
	}
	channelExtraMu.Unlock()
	if channelID == "" || (text == "" && noteCard == "" && !hasPendingAttach) {
		return
	}

	w.mu.Lock()
	w.NextLocalMsgSeq++
	seq := w.NextLocalMsgSeq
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
	if w.LocalMessages == nil {
		w.LocalMessages = make(map[string][]LocalChatMessage)
	}
	w.LocalMessages[channelID] = append(w.LocalMessages[channelID], msg)
	w.mu.Unlock()

	if w.ChannelDraft != nil {
		w.ChannelDraft.Set("")
	}
	if ex := getChannelExtra(w); ex.scrollState != nil {
		channelExtraMu.Lock()
		clearChannelScrollAnchorLocked(ex)
		channelExtraMu.Unlock()
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
		bumpIntSignal(ex.timelineRev)
	}
	var attachIDs []string
	var picked []PickedChannelName
	var replyToNum *int64
	channelExtraMu.Lock()
	if ex := w.channelExtra; ex != nil {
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
	}
	channelExtraMu.Unlock()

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

func (w *Workbench) setChannelNotice(s *shell.Shell, err error, okMsg string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err != nil {
		ex.statusNotice = locales.ChannelsError() + ": " + err.Error()
		ex.statusNoticeIsErr = true
	} else {
		ex.statusNotice = okMsg
		ex.statusNoticeIsErr = false
	}
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// CreateChannel dispatches channel.create to create a new collaboration channel.
func (w *Workbench) CreateChannel(s *shell.Shell, name, desc, repo string) error {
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
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err == nil {
		ex.createOpen = false
		ex.createName.Set("")
		ex.createDesc.Set("")
	}
	channelExtraMu.Unlock()
	w.setChannelNotice(s, err, locales.ChannelsNoticeCreated()+req.Name)
	return err
}

// UpdateChannel dispatches channel.update with updated channel metadata.
func (w *Workbench) UpdateChannel(s *shell.Shell, channelID, name, desc string) error {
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
	w.setChannelNotice(s, err, locales.ChannelsNoticeSettingsSaved())
	return err
}

// PreviewDeleteChannel dispatches channel.previewDelete before permanent channel deletion.
func (w *Workbench) PreviewDeleteChannel(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelPreviewDelete.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err != nil {
		ex.previewDeleteInfo = "预览失败: " + err.Error()
	} else {
		ex.previewDeleteInfo = fmt.Sprintf("确认删除 #%s (%dB 影响评估)", channelID, len(raw.Payload))
	}
	channelExtraMu.Unlock()
	s.Bump()
	return err
}

// DeleteChannel dispatches channel.delete to permanently remove a channel.
func (w *Workbench) DeleteChannel(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDelete.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ex.previewDeleteInfo = ""
	ex.optionsOpen = false
	channelExtraMu.Unlock()
	w.setChannelNotice(s, err, locales.ChannelsNoticeDeleted()+channelID)
	return err
}

// SetChannelArchived dispatches channel.archive.set to archive or restore a channel.
func (w *Workbench) SetChannelArchived(s *shell.Shell, channelID string, archived bool) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelArchiveSet.Op(), protocol.OnSet{Id: channelID, On: archived})
	w.setChannelNotice(s, err, locales.ChannelsNoticeArchiveUpdated())
	return err
}

func (w *Workbench) switchSelectedChannel(s *shell.Shell, nextID string) {
	w.mu.Lock()
	prevID := w.SelectedChannelID
	w.SelectedChannelID = nextID
	w.mu.Unlock()
	if prevID == nextID {
		if s != nil {
			s.Bump()
		}
		return
	}
	ex := getChannelExtra(w)
	bumpIntSignal(ex.timelineRev)
	channelExtraMu.Lock()
	recordChannelVisitLocked(ex, nextID)
	clearChannelScrollAnchorLocked(ex)
	if ex.draftByChannel == nil {
		ex.draftByChannel = make(map[string]string)
	}
	if w.ChannelDraft != nil && prevID != "" {
		ex.draftByChannel[prevID] = w.ChannelDraft.Peek()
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
	channelExtraMu.Unlock()
	if w.ChannelDraft != nil {
		w.ChannelDraft.Set(nextDraft)
	}
	if s != nil {
		s.Bump()
	}
}

// OpenDirectChannel dispatches channel.direct.create for an agent or teammate.
func (w *Workbench) OpenDirectChannel(s *shell.Shell, agentID string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(agentID) == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelDirectCreate.Op(), protocol.ChannelDirectCreateInput{Agent: strings.TrimSpace(agentID)})
	if err == nil && len(raw.Payload) > 0 {
		var directID string
		if json.Unmarshal(raw.Payload, &directID) == nil && directID != "" {
			w.switchSelectedChannel(s, directID)
		} else {
			var ch protocol.Channel
			if json.Unmarshal(raw.Payload, &ch) == nil && ch.Id != "" {
				w.switchSelectedChannel(s, ch.Id)
			}
		}
	}
	w.setChannelNotice(s, err, locales.ChannelsNoticeDirectOpened()+agentID)
	return err
}

// MarkChannelRead dispatches channel.markRead up to message number.
func (w *Workbench) MarkChannelRead(s *shell.Shell, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMarkRead.Op(), protocol.ChannelMarkReadInput{Id: channelID, Number: number})
	w.setChannelNotice(s, err, locales.ChannelsNoticeMarkedRead())
	return err
}

// MarkChannelUnread dispatches channel.markUnread from message number.
func (w *Workbench) MarkChannelUnread(s *shell.Shell, channelID string, number int64) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMarkUnread.Op(), protocol.ChannelMarkUnreadInput{Id: channelID, Number: number})
	w.setChannelNotice(s, err, locales.ChannelsNoticeMarkedUnread())
	return err
}

// SetChannelNotify dispatches channel.notify.set with notification preference.
func (w *Workbench) SetChannelNotify(s *shell.Shell, channelID string, notify protocol.Notify) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelNotifySet.Op(), protocol.NotifyRequest{Id: channelID, Notify: notify})
	w.setChannelNotice(s, err, locales.ChannelsNoticeNotifyLevel()+string(notify))
	return err
}

// UpdateChannelMessage optimistically edits a message and dispatches channel.message.update (#051).
func (w *Workbench) UpdateChannelMessage(s *shell.Shell, msgID protocol.MessageId, text string) error {
	return w.updateChannelMessageOptimistic(s, msgID, text)
}

// DeleteChannelMessage optimistically hides a message and dispatches channel.message.delete (#051).
func (w *Workbench) DeleteChannelMessage(s *shell.Shell, msgID protocol.MessageId) error {
	return w.deleteChannelMessageOptimistic(s, msgID)
}

// SearchChannelMessages dispatches channel.message.search for the active channel.
func (w *Workbench) SearchChannelMessages(s *shell.Shell, channelID, query string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(query) == "" {
		return nil
	}
	req := protocol.MessageSearch{Text: strings.TrimSpace(query)}
	if channelID != "" {
		req.Channel = &channelID
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelMessageSearch.Op(), req)
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err == nil && len(raw.Payload) > 0 {
		var hits []protocol.ChatMessage
		if json.Unmarshal(raw.Payload, &hits) == nil {
			ex.searchResults = hits
		}
	}
	channelExtraMu.Unlock()
	w.setChannelNotice(s, err, locales.ChannelsNoticeSearchDone())
	return err
}

// LoadChannelPins dispatches channel.pin.list for the active channel.
func (w *Workbench) LoadChannelPins(s *shell.Shell, channelID string) error {
	if s == nil || s.Bridge == nil || channelID == "" {
		return nil
	}
	raw, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelPinList.Op(), protocol.ChannelPinListInput{Id: channelID})
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err == nil && len(raw.Payload) > 0 {
		var pins []protocol.ChatMessage
		if json.Unmarshal(raw.Payload, &pins) == nil {
			ex.pinnedMessages = pins
		}
	}
	channelExtraMu.Unlock()
	w.setChannelNotice(s, err, locales.ChannelsNoticePinsRefreshed())
	return err
}

// SetMessagePinned optimistically updates pin state and dispatches channel.pin.set (#051).
func (w *Workbench) SetMessagePinned(s *shell.Shell, msgID protocol.MessageId, pinned bool) error {
	return w.setMessagePinnedOptimistic(s, msgID, pinned)
}

// ToggleMessageReaction optimistically toggles an emoji reaction and dispatches channel.reaction.set (#050).
func (w *Workbench) ToggleMessageReaction(s *shell.Shell, msgID protocol.MessageId, emoji string, on bool) error {
	return w.toggleMessageReactionOptimistic(s, msgID, emoji, on)
}

// CreateMessageThread dispatches channel.thread.create from a message.
func (w *Workbench) CreateMessageThread(s *shell.Shell, msgID protocol.MessageId) error {
	if s == nil || s.Bridge == nil || msgID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointChannelThreadCreate.Op(), protocol.ChannelThreadCreateInput{Id: msgID})
	w.setChannelNotice(s, err, locales.ChannelsNoticeThreadCreated())
	return err
}

// UploadChannelAttachment dispatches attachment.create from the channel composer via RunRPCAsync (VV-023).
func (w *Workbench) UploadChannelAttachment(s *shell.Shell, name, mimeType string, data []byte) error {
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
	w.RunRPCAsync(s, "channel-attachment-upload", 15*time.Second, protocol.EndpointAttachmentCreate.Op(), req, func(raw bridge.CallReply, err error) {
		retErr = err
		ex := getChannelExtra(w)
		channelExtraMu.Lock()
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
		channelExtraMu.Unlock()
		w.setChannelNotice(s, err, locales.ChannelsNoticeAttachmentReady()+name)
	})
	return retErr
}

// CreateChannelIssue dispatches issue.create scoped to the channel's repo.
func (w *Workbench) CreateChannelIssue(s *shell.Shell, title, repo string) error {
	if s == nil || s.Bridge == nil || strings.TrimSpace(title) == "" {
		return nil
	}
	req := protocol.IssueRequest{Title: strings.TrimSpace(title)}
	if repo != "" {
		req.Repo = &repo
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointIssueCreate.Op(), req)
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if err == nil {
		ex.issueTitleDraft.Set("")
	}
	channelExtraMu.Unlock()
	w.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// UpdateChannelCron dispatches cron.update to toggle a channel cron job.
func (w *Workbench) UpdateChannelCron(s *shell.Shell, cronID string, enabled bool) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointCronUpdate.Op(), protocol.CronUpdateInput{Id: cronID, Enabled: &enabled})
	w.setChannelNotice(s, err, locales.ChannelsNoticeCronUpdated())
	return err
}

// DeleteChannelCron dispatches cron.delete to remove a channel cron job.
func (w *Workbench) DeleteChannelCron(s *shell.Shell, cronID string) error {
	if s == nil || s.Bridge == nil || cronID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointCronDelete.Op(), protocol.CronDeleteInput{Id: cronID})
	w.setChannelNotice(s, err, locales.ChannelsNoticeCronDeleted())
	return err
}

// SaveMessageMemory dispatches memory.create to persist an important channel message.
func (w *Workbench) SaveMessageMemory(s *shell.Shell, agent, text, repo string) error {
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
	w.setChannelNotice(s, err, locales.ChannelsNoticeMemorySaved())
	return err
}

// SpeakChannelMessage dispatches media.speech.create to synthesize voice playback for a message.
func (w *Workbench) SpeakChannelMessage(s *shell.Shell, msgID, text string) error {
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
	w.setChannelNotice(s, err, locales.ChannelsNoticeSpeechQueued())
	return err
}

// StopChannelSession dispatches session.stop for an active session in the channel.
func (w *Workbench) StopChannelSession(s *shell.Shell, sessionID string) error {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return nil
	}
	_, err := s.Bridge.Call(context.Background(), protocol.EndpointSessionStop.Op(), protocol.SessionStopInput{Id: sessionID})
	w.setChannelNotice(s, err, locales.ChannelsNoticeSessionStopped()+sessionID)
	return err
}

type channelViewSnapshot struct {
	Collab                *protocol.CollabSlice
	Channels              []protocol.Channel
	Mentions              []protocol.UserMention
	MentionCountByChannel map[string]int
	ActiveID              string
	ActiveCh              *protocol.Channel
	ChFilter              string
	ChTab                 string
	Sessions              []protocol.SessionView
}

func (w *Workbench) snapshotChannelView(s *shell.Shell) channelViewSnapshot {
	collab := s.Bridge.Collab()
	if collab == nil {
		collab = &protocol.CollabSlice{}
	}
	var channels []protocol.Channel
	var mentions []protocol.UserMention
	if collab.Chat != nil {
		channels = collab.Chat.Channels
		mentions = collab.Chat.UserMentions
	}

	mentionCountByChannel := make(map[string]int, len(mentions))
	for _, m := range mentions {
		mentionCountByChannel[m.Channel]++
	}

	w.mu.RLock()
	activeID := w.SelectedChannelID
	chFilter := w.ChannelFilter
	chTab := w.ChannelTab
	w.mu.RUnlock()
	if chFilter == "" {
		chFilter = "all"
	}
	if chTab == "" {
		chTab = "chat"
	}

	if activeID == "" && len(channels) > 0 {
		for _, ch := range channels {
			if ch.Default {
				activeID = ch.Id
				break
			}
		}
		if activeID == "" {
			activeID = channels[0].Id
		}
		w.mu.Lock()
		w.SelectedChannelID = activeID
		w.mu.Unlock()
	}

	var activeCh *protocol.Channel
	for i := range channels {
		if channels[i].Id == activeID {
			activeCh = &channels[i]
			break
		}
	}

	var sessions []protocol.SessionView
	if ss := s.Bridge.Sessions(); ss != nil {
		sessions = ss.Sessions
	}

	return channelViewSnapshot{
		Collab:                collab,
		Channels:              channels,
		Mentions:              mentions,
		MentionCountByChannel: mentionCountByChannel,
		ActiveID:              activeID,
		ActiveCh:              activeCh,
		ChFilter:              chFilter,
		ChTab:                 chTab,
		Sessions:              sessions,
	}
}

func (w *Workbench) renderChannelsView(s *shell.Shell) {
	p := s.Env.Palette
	ex := getChannelExtra(w)

	// Exact 2-column Papertrails Chat layout matching live VDP chat-channel-light.png:
	// left 288px sidebar + right main timeline (+ optional right ChannelPanels drawer / QuickSwitcher / EmojiPicker).
	// Mounted once per visit so the composer TextArea and timeline ScrollView survive s.Bump() refreshes.
	myui.Box().
		Label("channels-view").
		Style(style.Grow(1), style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Height(style.Percent(100))).
				Children(func() {
					myui.Dynamic(func() {
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						snap := w.snapshotChannelView(s)
						w.renderChannelSidebar(s, p, snap.Channels, snap.Collab.ChannelSummary, snap.MentionCountByChannel, snap.ActiveID, snap.ChFilter)
					})
					w.renderChannelTimelinePane(s, p)
				})

			w.RenderQuickSwitcher(s, p, nil, nil)
			w.renderChannelPromoteIssueDialog(s, p)

			myui.DynamicOn(func() bool {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				channelExtraMu.Lock()
				open := ex.emojiPickerOpen
				channelExtraMu.Unlock()
				return open
			}, func(open bool) {
				if !open {
					return
				}
				w.RenderEmojiPicker(s, p)
			})
		})
}

func (w *Workbench) renderChannelSidebar(
	s *shell.Shell,
	p components.Palette,
	channels []protocol.Channel,
	summary protocol.ChannelSummary,
	mentionsByChannel map[string]int,
	activeID string,
	chFilter string,
) {
	myui.Dynamic(func() {
		query := ""
		if w.ChannelSearch != nil {
			query = strings.TrimSpace(strings.ToLower(w.ChannelSearch.Get()))
		}

		var visible []protocol.Channel
		var archived []protocol.Channel
		hasDirectOrch := false
		for _, ch := range channels {
			if ch.Archived != nil {
				archived = append(archived, ch)
				continue
			}
			if ch.Type == protocol.ChannelTypeDirect {
				hasDirectOrch = true
			}
			if chFilter == "channel" && ch.Type == protocol.ChannelTypeDirect {
				continue
			}
			if chFilter == "direct" && ch.Type != protocol.ChannelTypeDirect {
				continue
			}
			dispName := channelDisplayName(ch)
			name := strings.ToLower(dispName)
			if query != "" && !strings.Contains(name, query) && !strings.Contains(strings.ToLower(ch.Description), query) && !rich.MatchPinyin(dispName, query) {
				continue
			}
			visible = append(visible, ch)
		}

		unreadTotal := summary.UnreadTotal
		if unreadTotal == 0 {
			for _, ch := range channels {
				if ch.Unread != nil {
					unreadTotal += *ch.Unread
				}
			}
		}

		ex := getChannelExtra(w)
		channelExtraMu.Lock()
		teammatesOpen := ex.teammatesOpen
		channelExtraMu.Unlock()

		var sessions []protocol.SessionView
		if s.Bridge != nil && s.Bridge.Sessions() != nil {
			sessions = s.Bridge.Sessions().Sessions
		}

		myui.Column().
			Label("channel-sidebar").
			Style(
				style.Width(288),
				style.NoShrink(true),
				style.Height(style.Percent(100)),
				style.Background(p.Side),
				style.BorderWidth(0, 1, 0, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				// Sidebar 44px header (TSX ChannelSidebar.tsx:182: h-11 px-3.5 windowDrag)
				myui.Row().DragWindow().Style(
					style.Height(44),
					style.Width(style.Percent(100)),
					style.NoShrink(true),
					style.PaddingX(14),
					style.Gap(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).Children(func() {
					myui.Text(locales.ChannelsChannels()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						if unreadTotal > 0 {
							greenUnreadPill(int(unreadTotal), p)
						}
						components.IconButton("clock", locales.ChannelsRunsSessions(), false, p).OnClick(func() {
							s.Navigate(string(shell.RouteSessions))
						})
						components.IconButton("add", locales.ChannelsNewChannel(), false, p).Label("channel-new-toggle").OnClick(func() {
							channelExtraMu.Lock()
							ex.createOpen = !ex.createOpen
							channelExtraMu.Unlock()
							s.Bump()
						})
					})
				})

				channelExtraMu.Lock()
				createOpen := ex.createOpen
				channelExtraMu.Unlock()
				if createOpen {
					myui.Column().Label("channel-create-form").Style(
						style.Padding(8, 12, 8, 12),
						style.Gap(6),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).Children(func() {
						nIn := myui.TextInput(ex.createName)
						nIn.Placeholder(locales.ChannelsChannelName3())
						nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
						dIn := myui.TextInput(ex.createDesc)
						dIn.Placeholder(locales.ChannelsDescriptionOptional())
						dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
						myui.Row().Style(style.Gap(6)).Children(func() {
							components.ActionButton(locales.ChannelsCreate(), components.ButtonPrimary, p).Label("channel-create-submit").OnClick(func() {
								_ = w.CreateChannel(s, ex.createName.Get(), ex.createDesc.Get(), "")
							})
							components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).OnClick(func() {
								channelExtraMu.Lock()
								ex.createOpen = false
								channelExtraMu.Unlock()
								s.Bump()
							})
						})
					})
				}

				// Jump-to search input + Segmented tabs (TSX ChannelSidebar.tsx:252-287)
				myui.Column().Style(style.Padding(10, 12, 8, 12), style.Gap(8), style.NoShrink(true)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Gap(6), style.Align(style.Center)).Children(func() {
						myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
							components.SearchFieldWithHint(w.ChannelSearch, locales.ChannelsJumpTo(), shell.FormatShortcut("Cmd+J"), p)
						})
						myui.ButtonBase().Label("Search messages").Style(
							style.Width(28),
							style.Height(28),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).OnClick(func() {
							w.OpenQuickSwitcher(s, true)
						}).Children(func() {
							components.Icon("search", 14, p.Muted)
						})
					})

					components.SegmentedControlBlock([]components.SegmentedOption{
						{ID: "all", Label: locales.CommonAll()},
						{ID: "channel", Label: locales.ChannelsChannels()},
						{ID: "direct", Label: locales.ChannelsDirect()},
					}, chFilter, func(next string) {
						w.mu.Lock()
						w.ChannelFilter = next
						w.mu.Unlock()
						s.Bump()
					}, p)
				})

				// Scrollable channel & local teammates list
				components.ScrollContainer(p, func() {
					myui.Column().Style(style.Padding(2, 8, 12, 8), style.Gap(2), style.Width(style.Percent(100))).Children(func() {
						if len(visible) == 0 {
							myui.Text(locales.ChannelsNoMatchingChannels()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.TextColor(p.Faint),
								style.Padding(10),
							)
						}
						if len(visible) > 24 {
							listH := min(float32(len(visible))*36, 480)
							myui.Box().Style(style.Width(style.Percent(100)), style.Height(listH)).Children(func() {
								widgets.VirtualList(p, widgets.VirtualListOptions[protocol.Channel, string]{
									Items:     visible,
									Key:       func(it protocol.Channel) string { return it.Id },
									RowHeight: 36,
									RenderRow: func(it protocol.Channel, _ myui.ListRow) {
										w.renderChannelListItem(s, p, it, summary, mentionsByChannel[it.Id], it.Id == activeID)
									},
								})
							})
						} else {
							for _, ch := range visible {
								w.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}

						// Always surface the resident Orchestrator row when not explicitly in channel list.
						if !hasDirectOrch && chFilter != "channel" {
							w.renderOrchestratorSidebarRow(s, p, activeID == "orchestrator")
						}

						// Local Teammates section ("本地队友") matching live VDP chat-channel-light.png.
						if len(sessions) > 0 && chFilter != "channel" {
							myui.Box().Style(style.Height(8))
							myui.ButtonBase().Label("toggle-local-teammates").Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(26),
								style.PaddingX(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(components.DefaultRadii.SM),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).OnClick(func() {
								channelExtraMu.Lock()
								ex.teammatesOpen = !ex.teammatesOpen
								channelExtraMu.Unlock()
								bumpChannelUI(s, ex)
							}).Children(func() {
								myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
									chev := "choose"
									if !teammatesOpen {
										chev = "next"
									}
									components.Icon(chev, 10, p.Faint)
									myui.Text(locales.ChannelsLocalTeammates()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Muted),
									)
								})
								countPill(len(sessions), p)
							})

							if teammatesOpen {
								for _, sess := range sessions {
									sessCopy := sess
									w.renderTeammateRow(s, p, sessCopy)
								}
							}
						}

						if len(archived) > 0 {
							myui.Box().Style(style.Height(8))
							myui.Text(locales.ChannelsArchived()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10.5),
								style.FontWeight(500),
								style.TextColor(p.Faint),
								style.PaddingX(8),
								style.PaddingY(4),
							)
							for _, ch := range archived {
								w.renderChannelListItem(s, p, ch, summary, mentionsByChannel[ch.Id], ch.Id == activeID)
							}
						}
					})
				})
			})
	})
}

func (w *Workbench) renderChannelListItem(
	s *shell.Shell,
	p components.Palette,
	ch protocol.Channel,
	summary protocol.ChannelSummary,
	mentionCount int,
	selected bool,
) {
	chID := ch.Id
	display := channelDisplayName(ch)
	var unread int64
	if u, ok := summary.UnreadUnder[ch.Id]; ok {
		unread = u
	} else if ch.Unread != nil {
		unread = *ch.Unread
	} else if !selected && mentionCount > 0 && len(summary.UnreadUnder) == 0 {
		unread = int64(mentionCount)
	}
	if selected {
		unread = 0
	}

	preview := locales.ChannelsNoMessagesYet()
	timeLabel := ""
	if ch.Last != nil {
		if ch.Last.Name != "" && ch.Last.Text != "" {
			preview = ch.Last.Name + ": " + ch.Last.Text
		} else if ch.Last.Text != "" {
			preview = ch.Last.Text
		}
		if ch.Last.At > 0 {
			timeLabel = formatHHMM(ch.Last.At)
		}
	}

	bg := style.Transparent
	nameWeight := style.Weight(500)
	if selected {
		bg = p.Selected
	} else if unread > 0 {
		nameWeight = style.Weight(600)
	}

	myui.ButtonBase().
		Label("channel-item-"+ch.Id).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Padding(7, 8, 7, 6),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.switchSelectedChannel(s, chID)
		}).
		Children(func() {
			// Active 2x14px olive left accent bar (TSX ActiveBar)
			barCol := style.Transparent
			if selected {
				barCol = p.Accent
			}
			myui.Box().Style(style.Width(2), style.Height(14), style.NoShrink(true), style.Radius(999), style.Background(barCol))

			if ch.Type == protocol.ChannelTypeDirect {
				components.AgentAvatar(display, "orchestrator", 36, p)
			} else {
				channelAvatarTile(ch.Id, display, 36, p)
			}

			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
					components.EllipsisText(display,
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(nameWeight),
						style.TextColor(p.Ink),
					)
					if timeLabel != "" {
						myui.Text(timeLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6), style.Overflow(style.Clip)).Children(func() {
					components.EllipsisText(preview,
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(400),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
					if unread > 0 {
						greenUnreadPill(int(unread), p)
					}
				})
			})
		})
}

func (w *Workbench) renderOrchestratorSidebarRow(s *shell.Shell, p components.Palette, selected bool) {
	bg := style.Transparent
	if selected {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("channel-item-orchestrator").
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(50),
			style.Padding(6, 8, 6, 10),
			style.Gap(10),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.switchSelectedChannel(s, "orchestrator")
		}).
		Children(func() {
			components.AgentAvatar(locales.ChannelsOrchestrator(), "orchestrator", 32, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Text(locales.ChannelsOrchestrator()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				hasProvider := false
				w.mu.RLock()
				for _, cfg := range w.ProviderConfigs {
					if cfg.Configured {
						hasProvider = true
						break
					}
				}
				w.mu.RUnlock()
				if hasProvider {
					myui.Row().Style(style.Align(style.Center), style.Gap(5)).Children(func() {
						components.StatusDot(6, p.Leaf)
						myui.Text(locales.ChannelsListening()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				} else {
					myui.Text(locales.ChannelsUnavailable()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				}
			})
		})
}

func (w *Workbench) renderTeammateRow(s *shell.Shell, p components.Palette, sess protocol.SessionView) {
	name := sess.Name
	if name == "" {
		name = string(sess.Id)
	}
	sub := sess.Runtime
	if sub == "" {
		sub = "agent"
	}
	statusText := locales.ChannelsReady()
	dotCol := p.Leaf
	if sess.Phase.Tag == protocol.PhaseKindWorking {
		statusText = locales.CommonWorking()
		dotCol = p.Water
	} else if sess.Phase.Tag == protocol.PhaseKindFailed {
		statusText = locales.ChannelsError()
		dotCol = p.Berry
	}
	sessID := string(sess.Id)

	myui.ButtonBase().
		Label("teammate-"+sessID).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(42),
			style.Padding(4, 8, 4, 10),
			style.Gap(9),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			w.mu.Lock()
			w.SelectedSessionID = sessID
			w.mu.Unlock()
			s.Navigate(string(shell.RouteSessions))
		}).
		Children(func() {
			components.AgentAvatar(name, sub, 28, p)
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
				myui.Text(name).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12.5),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
					components.StatusDot(5, dotCol)
					myui.Text(sub+" · "+statusText).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Muted),
						style.SingleLine(true),
					)
				})
			})
		})
}

type channelTimelineSnapshot struct {
	Collab                *protocol.CollabSlice
	ActiveID              string
	ActiveCh              *protocol.Channel
	ChTab                 string
	DisplayName           string
	Desc                  string
	RepoName              string
	AboutLine             string
	HasConfiguredProvider bool
	Unavailable           bool
	MessagesFetched       bool
	MessagesLoading       bool
	PendingNote           string
	PendingAttach         string
	PendingAttachImg      myui.ImageSource
	ChanMsgs              []protocol.ChatMessage
	LocalMsgs             []LocalChatMessage
}

func (w *Workbench) snapshotChannelTimeline(s *shell.Shell) channelTimelineSnapshot {
	var collabSeq int64
	if s != nil && s.Bridge != nil {
		collabSeq = s.Bridge.Collab().Seq
	}
	w.mu.RLock()
	selID := w.SelectedChannelID
	chTab := w.ChannelTab
	localLen := len(w.LocalMessages[selID])
	providers := w.ProviderConfigs
	w.mu.RUnlock()

	hasConfiguredProvider := false
	for _, pc := range providers {
		if pc.Configured {
			hasConfiguredProvider = true
			break
		}
	}

	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	optRev := ux.optimisticRev
	pendingNote := ex.pendingNoteCardID
	pendingAttach := ex.pendingAttachment
	pendingAttachImg := ex.pendingAttachImg
	storedLen := len(ex.channelMessages[selID])
	fetchedSel := ex.channelMessagesFetched[selID]
	loadingSel := ex.channelMessagesLoading[selID]
	cacheKey := fmt.Sprintf("%d|%s|%s|%d|%d|%d|%t|%t|%t|%s|%s|%t", collabSeq, selID, chTab, localLen, storedLen, optRev, hasConfiguredProvider, fetchedSel, loadingSel, pendingNote, pendingAttach, pendingAttachImg != nil)
	if ex.timelineCacheValid && ex.timelineCacheKey == cacheKey {
		cached := ex.timelineCacheSnap
		channelExtraMu.Unlock()
		return cached
	}
	channelExtraMu.Unlock()

	snap := w.snapshotChannelView(s)
	activeID := snap.ActiveID
	activeCh := snap.ActiveCh

	w.ensureChannelMessagesLoaded(s, activeID, activeCh, collabSeq)

	w.mu.RLock()
	localMsgs := append([]LocalChatMessage(nil), w.LocalMessages[activeID]...)
	w.mu.RUnlock()

	channelExtraMu.Lock()
	serverMsgs := append([]protocol.ChatMessage(nil), ex.channelMessages[activeID]...)
	fetchedNow := ex.channelMessagesFetched[activeID]
	loadingNow := ex.channelMessagesLoading[activeID]
	uxNow := getChannelUXLocked(ex)
	optRevNow := uxNow.optimisticRev
	var overlays map[protocol.MessageId]channelMsgOptimistic
	if len(uxNow.optimisticMsgs) > 0 {
		overlays = maps.Clone(uxNow.optimisticMsgs)
	}
	channelExtraMu.Unlock()

	displayName := "general"
	desc := ""
	var repoName string
	if activeCh != nil {
		displayName = channelDisplayName(*activeCh)
		desc = activeCh.Description
		if activeCh.Repo != nil && *activeCh.Repo != "" {
			repoName = *activeCh.Repo
		}
	} else if activeID != "" {
		displayName = activeID
	}
	aboutLine := desc
	if repoName != "" {
		repoHint := locales.ChannelsDefaultRepo() + repoName
		if aboutLine != "" {
			aboutLine += " · " + repoHint
		} else {
			aboutLine = repoHint
		}
	}

	// Collect messages for this channel from persisted channel.message.list + UserMentions (deduped & ordered).
	var mentionMsgs []protocol.ChatMessage
	for _, m := range snap.Mentions {
		if m.Channel == activeID {
			mentionMsgs = append(mentionMsgs, m.Message)
		}
	}
	chanMsgs := applyChannelMsgOptimisticOverlay(mergeChannelMessages(mentionMsgs, serverMsgs), overlays)

	unavailable := !hasConfiguredProvider && activeCh != nil && activeCh.Orchestrator != nil && *activeCh.Orchestrator != ""

	res := channelTimelineSnapshot{
		Collab:                snap.Collab,
		ActiveID:              activeID,
		ActiveCh:              activeCh,
		ChTab:                 snap.ChTab,
		DisplayName:           displayName,
		Desc:                  desc,
		RepoName:              repoName,
		AboutLine:             aboutLine,
		HasConfiguredProvider: hasConfiguredProvider,
		Unavailable:           unavailable,
		MessagesFetched:       fetchedNow,
		MessagesLoading:       loadingNow,
		PendingNote:           pendingNote,
		PendingAttach:         pendingAttach,
		PendingAttachImg:      pendingAttachImg,
		ChanMsgs:              chanMsgs,
		LocalMsgs:             localMsgs,
	}
	resolvedKey := fmt.Sprintf("%d|%s|%s|%d|%d|%d|%t|%t|%t|%s|%s|%t", collabSeq, activeID, chTab, len(localMsgs), len(serverMsgs), optRevNow, hasConfiguredProvider, fetchedNow, loadingNow, pendingNote, pendingAttach, pendingAttachImg != nil)
	channelExtraMu.Lock()
	ex.timelineSortCount++
	ex.timelineCacheKey = resolvedKey
	ex.timelineCacheSnap = res
	ex.timelineCacheValid = true
	channelExtraMu.Unlock()
	return res
}

func (w *Workbench) renderChannelTimelinePane(
	s *shell.Shell,
	p components.Palette,
) {
	ex := getChannelExtra(w)
	if ex.scrollState == nil {
		ex.scrollState = myui.NewScrollState()
	}
	const awayThresholdPx float32 = 48

	myui.Column().
		Label("channel-timeline-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0), style.Background(p.Page)).
		Children(func() {
			// Single clean 44px channel top header + inline management drawers react to s.Rev.
			myui.Dynamic(func() {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				tl := w.snapshotChannelTimeline(s)
				activeCh := tl.ActiveCh
				activeID := tl.ActiveID
				chTab := tl.ChTab
				displayName := tl.DisplayName
				aboutLine := tl.AboutLine
				chanMsgs := tl.ChanMsgs

				components.Toolbar(p, func() {
					if activeCh != nil && activeCh.Type == protocol.ChannelTypeDirect {
						components.AgentAvatar(displayName, "orchestrator", 22, p)
					} else {
						myui.Box().Style(
							style.Width(22),
							style.Height(22),
							style.NoShrink(true),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Wheat.Alpha(0.16)),
							style.Align(style.Center),
							style.Justify(style.Center),
						).Children(func() {
							myui.Text("#").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(p.WarnInk),
								style.SingleLine(true),
							)
						})
					}
					myui.Text(displayName).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					if aboutLine != "" {
						components.EllipsisText(aboutLine,
							style.Grow(1),
							style.MinWidth(0),
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(400),
							style.TextColor(p.Muted),
						)
					}
				}, func() {
					// Mode pills: 频道 / 工单 / 定时任务
					for _, tb := range []struct {
						id    string
						icon  string
						label string
					}{
						{"chat", "chat", locales.ChannelsChat()},
						{"issues", "issues", locales.ChannelsIssues()},
						{"crons", "clock", locales.ChannelsCrons()},
					} {
						tabID := tb.id
						active := chTab == tabID
						attrs := []style.Attr{
							style.Direction(style.Horizontal),
							style.Height(26),
							style.PaddingX(9),
							style.Gap(5),
							style.NoShrink(true),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Cursor(style.CursorPointer),
						}
						fg := p.Muted
						if active {
							fg = p.Ink
							attrs = append(attrs,
								style.Background(p.Selected),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							)
						} else {
							attrs = append(attrs, style.Hover(style.Background(p.Hover)))
						}
						myui.ButtonBase().Label("channel-tab-" + tabID).Style(attrs...).OnClick(func() {
							w.mu.Lock()
							w.ChannelTab = tabID
							w.mu.Unlock()
							s.Bump()
						}).Children(func() {
							components.Icon(tb.icon, 12.5, fg)
							myui.Text(tb.label).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(500),
								style.TextColor(fg),
								style.SingleLine(true),
							)
						})
					}

					components.IconButton("record", locales.ChannelsVoiceMode(), s.Voice.Snapshot().Active, p).OnClick(func() {
						if s.Voice.Snapshot().Active {
							s.Voice.StopCall()
						} else {
							s.Voice.StartCall("voice-" + activeID)
						}
						s.Bump()
					})
					components.IconButton("search", locales.ChannelsSearchChannel(), false, p).Label("channel-search-toggle").OnClick(func() {
						w.OpenChannelPanel(s, ChannelPanelSearch, nil)
					})
					components.IconButton("more", locales.ChannelsChannelOptions(), false, p).Label("channel-options-toggle").OnClick(func() {
						channelExtraMu.Lock()
						if activeCh != nil {
							ex.editChName.Set(channelDisplayName(*activeCh))
							ex.editChDesc.Set(activeCh.Description)
						}
						channelExtraMu.Unlock()
						w.OpenChannelPanel(s, ChannelPanelInfo, nil)
					})
				})
				w.renderChannelConnectorBacklogBanner(s, p, tl.Collab)

				channelExtraMu.Lock()
				searchOpen := ex.searchOpen
				optionsOpen := ex.optionsOpen
				pinsOpen := ex.pinsOpen
				searchHits := append([]protocol.ChatMessage(nil), ex.searchResults...)
				pinnedList := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
				previewDelInfo := ex.previewDeleteInfo
				statusNotice := ex.statusNotice
				channelExtraMu.Unlock()

				if searchOpen {
					myui.Row().Label("channel-search-bar").Style(
						style.Width(style.Percent(100)),
						style.Padding(8, 16, 8, 16),
						style.Gap(8),
						style.Align(style.Center),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).Children(func() {
						sIn := myui.TextInput(ex.searchQuery)
						sIn.Placeholder(locales.ChannelsSearchMessagesInChannel())
						sIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						components.ActionButton(locales.ChannelsSearch(), components.ButtonSecondary, p).Label("channel-search-submit").OnClick(func() {
							_ = w.SearchChannelMessages(s, activeID, ex.searchQuery.Get())
						})
						if len(searchHits) > 0 {
							myui.Textf("%d %s", len(searchHits), locales.ChannelsHits()).Style(
								style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
						}
					})
				}

				if optionsOpen {
					archived := activeCh != nil && activeCh.Archived != nil
					myui.Column().Label("channel-options-drawer").Style(
						style.Width(style.Percent(100)),
						style.Padding(10, 16, 10, 16),
						style.Gap(8),
						style.Background(p.Side),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).Children(func() {
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							nIn := myui.TextInput(ex.editChName)
							nIn.Placeholder(locales.ChannelsChannelName())
							nIn.Style(style.Width(180), style.Height(28), style.FontSize(12))
							dIn := myui.TextInput(ex.editChDesc)
							dIn.Placeholder(locales.ChannelsDescription())
							dIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
							components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("channel-update-save").OnClick(func() {
								_ = w.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
							})
						})
						myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
							components.ActionButton(locales.ChannelsMarkRead(), components.ButtonSecondary, p).Label("channel-mark-read").OnClick(func() {
								var lastNum int64
								if len(chanMsgs) > 0 {
									lastNum = chanMsgs[len(chanMsgs)-1].Number
								}
								_ = w.MarkChannelRead(s, activeID, lastNum)
							})
							components.ActionButton(locales.ChannelsMarkUnread(), components.ButtonSecondary, p).Label("channel-mark-unread").OnClick(func() {
								var firstNum int64 = 1
								if len(chanMsgs) > 0 {
									firstNum = chanMsgs[0].Number
								}
								_ = w.MarkChannelUnread(s, activeID, firstNum)
							})
							components.ActionButton(locales.ChannelsMentionsOnly(), components.ButtonSecondary, p).Label("channel-notify-mentions").OnClick(func() {
								_ = w.SetChannelNotify(s, activeID, protocol.NotifyMentions)
							})
							components.ActionButton(locales.ChannelsPins(), components.ButtonSecondary, p).Label("channel-pins-load").OnClick(func() {
								channelExtraMu.Lock()
								ex.pinsOpen = !ex.pinsOpen
								channelExtraMu.Unlock()
								_ = w.LoadChannelPins(s, activeID)
							})
							components.ActionButton(locales.ChannelsDirectDm(), components.ButtonSecondary, p).Label("channel-direct-create").OnClick(func() {
								_ = w.OpenDirectChannel(s, "orchestrator")
							})
							components.ActionButton(locales.ChannelsStopSession(), components.ButtonSecondary, p).Label("channel-session-stop").OnClick(func() {
								sessID := ""
								if sess := s.Bridge.Sessions(); sess != nil {
									chSessions := FilterSessionsForChannel(sess.Sessions, activeID)
									for _, sv := range chSessions {
										if sv.Phase.Tag == protocol.PhaseKindWorking {
											sessID = string(sv.Id)
											break
										}
									}
									if sessID == "" && len(chSessions) > 0 {
										sessID = string(chSessions[0].Id)
									}
								}
								if sessID == "" {
									return
								}
								_ = w.StopChannelSession(s, sessID)
							})
							archLbl := locales.ChannelsArchive()
							if archived {
								archLbl = locales.ChannelsUnarchive()
							}
							components.ActionButton(archLbl, components.ButtonGhost, p).Label("channel-archive-toggle").OnClick(func() {
								_ = w.SetChannelArchived(s, activeID, !archived)
							})
							components.ActionButton(locales.ChannelsPreviewDelete(), components.ButtonGhost, p).Label("channel-delete-preview").OnClick(func() {
								_ = w.PreviewDeleteChannel(s, activeID)
							})
							if previewDelInfo != "" {
								components.ActionButton(locales.ChannelsConfirmDelete(), components.ButtonDanger, p).Label("channel-delete-confirm").OnClick(func() {
									_ = w.DeleteChannel(s, activeID)
								})
							}
						})
						if pinsOpen {
							myui.Textf("%s: %d", locales.ChannelsPinnedMessages2(), len(pinnedList)).Style(
								style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Muted))
						}
						if previewDelInfo != "" {
							myui.Text(previewDelInfo).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
						}
						if statusNotice != "" {
							myui.Text(statusNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Accent))
						}
					})
				}
			})

			myui.DynamicOn(func() string {
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				w.mu.RLock()
				t := w.ChannelTab
				w.mu.RUnlock()
				if t == "" {
					return "chat"
				}
				return t
			}, func(chTab string) {
				if chTab == "issues" || chTab == "crons" {
					myui.Dynamic(func() {
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						tl := w.snapshotChannelTimeline(s)
						if chTab == "issues" {
							w.renderChannelIssuesTab(s, p, tl.RepoName)
						} else {
							w.renderChannelCronsTab(s, p, tl.DisplayName)
						}
					})
					return
				}

				// Main timeline + optional right ChannelPanels drawer (Thread / Pins / Search / Info — hidden at rest).
				myui.Row().Style(style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
					myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.MinWidth(0)).Children(func() {
						// Persistent ScrollView centered to max-w-3xl (768px) with bottom anchoring and auto-follow.
						myui.Box().Style(style.Position(style.Relative), style.Grow(1), style.Width(style.Percent(100)), style.MinHeight(0)).Children(func() {
							sv := components.ScrollContainer(p, func() {
								myui.Dynamic(func() {
									trackChannelTimeline(s, ex.timelineRev)
									tl := w.snapshotChannelTimeline(s)
									activeCh := tl.ActiveCh
									activeID := tl.ActiveID
									repoName := tl.RepoName
									chanMsgs := tl.ChanMsgs
									localMsgs := tl.LocalMsgs
									hasMsgs := len(chanMsgs) > 0 || (activeCh != nil && activeCh.Last != nil) || len(localMsgs) > 0

									lastTextLen := 0
									if len(localMsgs) > 0 {
										lastTextLen = len(localMsgs[len(localMsgs)-1].Body)
									} else if len(chanMsgs) > 0 {
										lastTextLen = len(chanMsgs[len(chanMsgs)-1].Text)
									}
									sig := fmt.Sprintf("%s|%d|%d|%d", activeID, len(chanMsgs), len(localMsgs), lastTextLen)
									channelExtraMu.Lock()
									chChanged := activeID != ex.lastScrollChannel
									sigChanged := sig != ex.lastScrollSig
									anchorActive := getChannelUXLocked(ex).scrollAnchorActive
									if chChanged {
										ex.lastScrollChannel = activeID
										clearChannelScrollAnchorLocked(ex)
										anchorActive = false
									}
									if sigChanged {
										ex.lastScrollSig = sig
									}
									panelOpenSig := getChannelUXLocked(ex).rightPanelOpenSig
									channelExtraMu.Unlock()

									if hasMsgs && (chChanged || sigChanged) && !anchorActive {
										// Read scroll position untracked so scrolling never rebuilds the message list.
										userAway := myui.Untrack(func() bool {
											if !chChanged && ex.scrollState.Scrolling() {
												return true
											}
											maxY := ex.scrollState.MaxY()
											curY := ex.scrollState.Y()
											return !chChanged && maxY > 16 && (maxY-curY) > 16
										})
										if !userAway {
											ex.scrollState.ScrollTo(0, math.MaxFloat32)
										}
									}

									myui.Column().
										Style(
											style.Width(style.Percent(100)),
											style.Align(style.Center),
											style.PaddingTop(24),
											style.PaddingBottom(20),
											style.PaddingX(func() float32 {
												if panelOpenSig != nil && panelOpenSig.Get() {
													return 4
												}
												return 16
											}),
										).
										Children(func() {
											myui.Column().
												Label("channel-messages").
												Style(style.Width(style.Percent(100)), style.MaxWidth(768), style.Gap(20)).
												Children(func() {
													startIdx := w.renderChannelLoadEarlierControl(s, p, ex, activeID, chanMsgs)
													for i := startIdx; i < len(chanMsgs); i++ {
														msg := chanMsgs[i]
														w.renderChannelMessageRow(s, p, channelMsgView{
															ID:        msg.Id,
															Number:    msg.Number,
															ChannelID: activeID,
															Repo:      repoName,
															Author:    msg.Name,
															Role:      messageRoleHint(msg),
															Text:      msg.Text,
															At:        msg.At,
															Pinned:    msg.Pinned != nil && *msg.Pinned > 0,
															Edited:    msg.Edited != nil && *msg.Edited > 0,
															ReplyTo:   msg.ReplyTo,
															Reactions: msg.Reactions,
															Note:      msg.Note,
														})
													}
													if len(chanMsgs) == 0 && activeCh != nil && activeCh.Last != nil {
														last := activeCh.Last
														w.renderChannelMessageRow(s, p, channelMsgView{
															Author: last.Name,
															Role:   messageRoleHint(protocol.ChatMessage{Name: last.Name}),
															Text:   last.Text,
															At:     last.At,
														})
													}
													for _, lm := range localMsgs {
														var nc *protocol.NoteCard
														if lm.NoteCardID != "" {
															nc = &protocol.NoteCard{
																ID:       lm.NoteCardID,
																Title:    lm.NoteCardID,
																NoteType: protocol.NoteTypeDoc,
																Version:  1,
															}
														}
														w.renderChannelMessageRow(s, p, channelMsgView{
															Author:     lm.Author,
															Role:       "owner",
															Text:       lm.Body,
															Note:       nc,
															Optimistic: lm.Optimistic,
														})
													}
													if !hasMsgs {
														if activeCh != nil && (!tl.MessagesFetched || tl.MessagesLoading) {
															renderChannelTimelineSkeleton(p)
														} else {
															components.EmptyCard(
																locales.ChannelsNoMessagesYet2(),
																locales.ChannelsSaySomethingOrMention(),
																"", "", nil, p,
															)
														}
													}
												})
										})
								})
							})
							sv.TrackScroll(ex.scrollState).Style(
								style.Width(style.Percent(100)),
								style.Height(style.Percent(100)),
								style.Grow(1),
								style.MinHeight(0),
							)
							attachChannelScrollAnchorEffect(ex)

							// Floating bottom-right jump-to-latest pill when scrolled up (zero rebuilds per scroll pixel).
							myui.Show(func() bool {
								maxY := ex.scrollState.MaxY()
								curY := ex.scrollState.Y()
								return maxY > awayThresholdPx && (maxY-curY) > awayThresholdPx
							}, func() {
								lbl := "Jump to latest"
								if s != nil && s.Locale == protocol.LocaleZh {
									lbl = "回到底部"
								}
								myui.Box().
									Style(
										style.Position(style.Absolute),
										style.Right(16),
										style.Bottom(12),
										style.ZIndex(15),
									).
									Children(func() {
										myui.ButtonBase().
											Label("channel-jump-latest").
											Style(
												style.Direction(style.Horizontal),
												style.Height(28),
												style.PaddingX(10),
												style.Gap(5),
												style.Align(style.Center),
												style.Radius(99),
												style.Background(p.Elevated),
												style.BorderWidth(1),
												style.BorderColor(p.LineStrong),
												style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												channelExtraMu.Lock()
												clearChannelScrollAnchorLocked(ex)
												channelExtraMu.Unlock()
												ex.scrollState.ScrollTo(0, math.MaxFloat32)
											}).
											Children(func() {
												myui.Text(lbl).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11.5),
													style.FontWeight(500),
													style.TextColor(p.Ink),
													style.SingleLine(true),
												)
												components.Icon("moveDown", 11, p.Muted)
											})
									})
							})
						})

						// Bottom Composer Area matching Composer.tsx (max-w-3xl, 2-row unified rounded-xl card on bg-page)
						// Persistent TextAreaBase survives draft edits & background s.Bump() refreshes.
						channelExtraMu.Lock()
						composerPanelSig := getChannelUXLocked(ex).rightPanelOpenSig
						channelExtraMu.Unlock()
						myui.Column().
							Label("channel-composer").
							Style(
								style.Width(style.Percent(100)),
								style.NoShrink(true),
								style.PaddingTop(10),
								style.PaddingBottom(14),
								style.PaddingX(func() float32 {
									if composerPanelSig != nil && composerPanelSig.Get() {
										return 6
									}
									return 16
								}),
								style.Align(style.Center),
								style.Background(p.Page),
								style.BorderWidth(1, 0, 0, 0),
								style.BorderColor(p.Line),
							).
							Children(func() {
								w.RenderComposerAutocomplete(s, p)
								myui.Dynamic(func() {
									if s != nil && s.Rev != nil {
										_ = s.Rev.Get()
									}
									w.mu.RLock()
									curChID := w.SelectedChannelID
									w.mu.RUnlock()
									if ss := s.Bridge.Sessions(); ss != nil {
										RenderChannelPresenceStrip(p, FilterSessionsForChannel(ss.Sessions, curChID))
									}
									w.RenderChannelReplyingBanner(s, p)
								})

								myui.Column().
									Label("channel-composer-card").
									Style(
										style.Width(style.Percent(100)),
										style.MaxWidth(768),
										style.Radius(components.DefaultRadii.LG),
										style.Background(p.Page),
										style.BorderWidth(1),
										style.BorderColor(func() style.Color {
											if ex.composerFocusedSig != nil && ex.composerFocusedSig.Get() {
												return p.Focus
											}
											return p.Line
										}),
										style.Overflow(style.Clip),
									).
									Children(func() {
										// Flush soft-rose readiness strip & Pending NoteCard/Attachment strip
										myui.Dynamic(func() {
											if s != nil && s.Rev != nil {
												_ = s.Rev.Get()
											}
											tl := w.snapshotChannelTimeline(s)
											if tl.Unavailable {
												myui.Row().
													Label("channel-readiness-alert").
													Style(
														style.Width(style.Percent(100)),
														style.Padding(4, 4, 4, 12),
														style.Gap(8),
														style.Align(style.Center),
														style.Justify(style.SpaceBetween),
														style.Background(p.BadSoft),
													).
													Children(func() {
														myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
															components.Icon("warn", 14, p.Berry)
															myui.Text(locales.ChannelsCanTReplyYet()).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(12),
																style.FontWeight(500),
																style.TextColor(p.Berry),
																style.SingleLine(true),
															)
														})
														myui.ButtonBase().Label(locales.ChannelsSettings()).Style(
															style.Height(24),
															style.PaddingX(8),
															style.NoShrink(true),
															style.Align(style.Center),
															style.Justify(style.Center),
															style.Radius(components.DefaultRadii.MD),
															style.Background(p.Page),
															style.BorderWidth(1),
															style.BorderColor(p.Line),
															style.Cursor(style.CursorPointer),
														).OnClick(func() {
															s.Navigate("/settings/providers")
														}).Children(func() {
															myui.Text(locales.ChannelsSettings()).Style(
																style.Font(components.DefaultTypography.Sans),
																style.FontSize(12),
																style.FontWeight(500),
																style.TextColor(p.Berry),
																style.SingleLine(true),
															)
														})
													})
											}

											if tl.PendingNote != "" || tl.PendingAttach != "" {
												myui.Row().Style(style.Padding(8, 12, 0, 12), style.Gap(6), style.Align(style.Center)).Children(func() {
													if tl.PendingNote != "" {
														softChip("NoteCard: "+tl.PendingNote, p.InfoSoft, p.Water.Alpha(0.25), p.InfoInk, "notes", p.InfoInk)
														components.IconButton("close", locales.ChannelsRemoveNotecard(), false, p).OnClick(func() {
															w.SetPendingChannelNoteCard(s, "")
														})
													}
													if tl.PendingAttach != "" {
														if tl.PendingAttachImg != nil {
															imgSrc := tl.PendingAttachImg
															myui.Box().
																Label("channel-att-thumb").
																Tooltip(tl.PendingAttach).
																Style(
																	style.Position(style.Relative),
																	style.Width(48),
																	style.Height(48),
																	style.Radius(8),
																	style.Background(p.Page),
																	style.BorderWidth(1),
																	style.BorderColor(p.Line),
																	style.Overflow(style.Clip),
																	style.NoShrink(true),
																).
																Children(func() {
																	myui.Image(func() myui.ImageSource { return imgSrc }).
																		Fit(myui.Cover).
																		Style(style.Width(48), style.Height(48))
																	myui.Box().
																		Style(style.Position(style.Absolute), style.Top(2), style.Right(2), style.ZIndex(5)).
																		Children(func() {
																			myui.ButtonBase().
																				Label("channel-remove-att").
																				Style(
																					style.Width(16),
																					style.Height(16),
																					style.Align(style.Center),
																					style.Justify(style.Center),
																					style.Radius(8),
																					style.Background(p.Elevated.Alpha(0.9)),
																					style.BorderWidth(1),
																					style.BorderColor(p.Line),
																					style.Cursor(style.CursorPointer),
																					style.Hover(style.Background(p.Hover)),
																				).
																				OnClick(func() {
																					channelExtraMu.Lock()
																					ex.pendingAttachment = ""
																					ex.pendingAttachID = ""
																					ex.pendingAttachImg = nil
																					channelExtraMu.Unlock()
																					s.Bump()
																				}).
																				Children(func() {
																					components.Icon("close", 9, p.Ink)
																				})
																		})
																})
														} else {
															softChip(tl.PendingAttach, p.Side, p.Line, p.Muted, "attach", p.Muted)
															components.IconButton("close", locales.CommonClose(), false, p).OnClick(func() {
																channelExtraMu.Lock()
																ex.pendingAttachment = ""
																ex.pendingAttachID = ""
																ex.pendingAttachImg = nil
																channelExtraMu.Unlock()
																s.Bump()
															})
														}
													}
												})
											}
										})

										// Row 1: Persistent borderless multi-line TextArea directly on bg-page
										sendCurrentChannelDraft := func() {
											if w.ChannelDraft == nil {
												return
											}
											tl := w.snapshotChannelTimeline(s)
											targetCh := tl.ActiveID
											if targetCh == "" {
												targetCh = "general"
											}
											channelExtraMu.Lock()
											noteCard := ex.pendingNoteCardID
											channelExtraMu.Unlock()
											w.SendChannelMessage(s, targetCh, w.ChannelDraft.Get(), noteCard)
										}

										myui.Box().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 4, 12)).Children(func() {
											inp := myui.TextAreaBase(w.ChannelDraft)
											inp.Lines(1, 6)
											inp.Label("channel-composer-input")
											inp.OnPaste(func(pastedText string) bool {
												imgs := platform.ClipboardReadPastedImages(pastedText)
												if len(imgs) == 0 {
													return false
												}
												for _, img := range imgs {
													_ = w.UploadChannelAttachment(s, img.Name, img.Mime, img.Data)
												}
												return true
											})
											inp.OnChange(func() {
												draft := w.ChannelDraft.Peek()
												_, caret := inp.TextSelection()
												if caret < 0 || caret > len(draft) {
													caret = len(draft)
												}
												tl := w.snapshotChannelTimeline(s)
												channelExtraMu.Lock()
												ex.composerCaret = caret
												if ex.draftByChannel == nil {
													ex.draftByChannel = make(map[string]string)
												}
												if tl.ActiveID != "" {
													ex.draftByChannel[tl.ActiveID] = draft
												}
												if ex.autocompleteDismissed != "" && ex.autocompleteDismissed != draft {
													ex.autocompleteDismissed = ""
												}
												channelExtraMu.Unlock()
											})
											inp.OnFocus(func(in bool) {
												channelExtraMu.Lock()
												ex.composerFocused = in
												channelExtraMu.Unlock()
												if ex.composerFocusedSig != nil {
													ex.composerFocusedSig.Set(in)
												}
											})
											inp.OnSubmit(func() {
												if inp.Composing() {
													return
												}
												sendCurrentChannelDraft()
											})
											inp.OnTextKey(func(ev myui.TextKey) bool {
												if inp.Composing() {
													return false
												}
												draft := w.ChannelDraft.Peek()
												startSel, endSel := inp.TextSelection()
												caret := endSel
												channelExtraMu.Lock()
												savedCaret := ex.composerCaret
												dismissed := ex.autocompleteDismissed
												acIdx := ex.autocompleteIdx
												channelExtraMu.Unlock()
												if startSel == 0 && endSel == 0 && len(draft) > 0 {
													if savedCaret > 0 && savedCaret <= len(draft) {
														caret = savedCaret
													} else {
														caret = len(draft)
													}
												}
												caret = max(0, min(caret, len(draft)))

												if dismissed != draft {
													if match, ok := ParseTypedChannelTrigger(draft, caret); ok {
														cands := w.channelAutocompleteCandidates(s, match)
														if len(cands) > 0 {
															switch ev.Key {
															case myui.KeyDown:
																channelExtraMu.Lock()
																ex.autocompleteIdx = (acIdx + 1) % len(cands)
																channelExtraMu.Unlock()
																s.Bump()
																return true
															case myui.KeyUp:
																channelExtraMu.Lock()
																ex.autocompleteIdx = (acIdx - 1 + len(cands)) % len(cands)
																channelExtraMu.Unlock()
																s.Bump()
																return true
															case myui.KeyTab, myui.KeyEnter:
																if ev.Mods == 0 {
																	chosen := cands[acIdx%len(cands)]
																	w.applyChannelAutocompleteCandidate(s, draft, caret, match.Start, chosen)
																	return true
																}
															case myui.KeyEscape:
																channelExtraMu.Lock()
																ex.autocompleteDismissed = draft
																channelExtraMu.Unlock()
																s.Bump()
																return true
															}
														}
													}
												}
												if ev.Key == myui.KeyEnter && ev.Mods == 0 {
													sendCurrentChannelDraft()
													return true
												}
												return false
											})
											inp.Style(
												style.Width(style.Percent(100)),
												style.MinHeight(36),
												style.Padding(0),
												style.Background(style.Transparent),
												style.BorderWidth(0),
												style.TextColor(p.Ink),
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13.5),
												style.LineHeight(1.45),
											)
											inp.Placeholder(func() string {
												if s != nil && s.Rev != nil {
													_ = s.Rev.Get()
												}
												return buildChannelComposerPlaceholder(s, w.snapshotChannelTimeline(s))
											})
										})

										// Row 2: Bottom 36px toolbar INSIDE the unified card (Composer.tsx:645-754)
										myui.Row().Style(style.Height(36), style.Width(style.Percent(100)), style.Padding(0, 8, 6, 8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
											// Left: @ mention + / command
											myui.Dynamic(func() {
												if s != nil && s.Rev != nil {
													_ = s.Rev.Get()
												}
												tl := w.snapshotChannelTimeline(s)
												myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
													if tl.ActiveCh == nil || tl.ActiveCh.Type != protocol.ChannelTypeDirect {
														components.IconButton("mention", locales.ChannelsMention(), false, p).Label("channel-composer-mention").OnClick(func() {
															if w.ChannelDraft != nil {
																cur := w.ChannelDraft.Get()
																if cur == "" || strings.HasSuffix(cur, " ") || strings.HasSuffix(cur, "\n") {
																	w.ChannelDraft.Set(cur + "@")
																} else {
																	w.ChannelDraft.Set(cur + " @")
																}
															}
															s.Bump()
														})
													}
													components.IconButton("command", locales.ChannelsSlashCommand(), false, p).Label("channel-composer-command").OnClick(func() {
														if w.ChannelDraft != nil {
															cur := w.ChannelDraft.Get()
															if !strings.HasPrefix(cur, "/") {
																w.ChannelDraft.Set("/" + cur)
															}
														}
														s.Bump()
													})
												})
											})

											// Right: Mic (record) + Paperclip (attach) + Compare/NoteCard (diff ±) + Smiley (react) + 28x28 Send/Stop
											myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
												myui.Dynamic(func() {
													if s != nil && s.Rev != nil {
														_ = s.Rev.Get()
													}
													tl := w.snapshotChannelTimeline(s)
													voiceActive := s.Voice.Snapshot().Active
													components.IconButton("record", locales.ChannelsVoiceDictation(), voiceActive, p).Label("channel-composer-dictate").OnClick(func() {
														if voiceActive {
															s.Voice.StopCall()
														} else {
															s.Voice.StartCall("dictate-" + tl.ActiveID)
														}
														s.Bump()
													})
													components.IconButton("attach", locales.ChannelsAttachFile(), tl.PendingAttach != "", p).Label("channel-attach-upload").OnClick(func() {
														if tl.PendingAttach == "" {
															if s.PickFilesAsync(locales.ChannelsAttachFile2(), false, func(paths []string) {
																if len(paths) == 0 {
																	return
																}
																if raw, err := os.ReadFile(paths[0]); err == nil {
																	mimeType := http.DetectContentType(raw)
																	_ = w.UploadChannelAttachment(s, filepath.Base(paths[0]), mimeType, raw)
																}
															}) {
																return
															}
															_ = w.UploadChannelAttachment(s, "channel-note.md", "text/markdown", []byte("# Channel Attachment\n"))
														} else {
															channelExtraMu.Lock()
															ex.pendingAttachment = ""
															ex.pendingAttachID = ""
															ex.pendingAttachImg = nil
															channelExtraMu.Unlock()
															s.Bump()
														}
													})
													components.IconButton("diff", locales.ChannelsAttachCompareNoteCard(), tl.PendingNote != "", p).Label("channel-composer-card").OnClick(func() {
														if tl.PendingNote == "" {
															w.SetPendingChannelNoteCard(s, "note-spec-1")
														} else {
															w.SetPendingChannelNoteCard(s, "")
														}
													})
													components.IconButton("react", locales.ChannelsEmoji(), false, p).Label("channel-composer-emoji").OnClick(func() {
														w.OpenEmojiPicker(s, "")
													})
												})

												myui.Dynamic(func() {
													if s != nil && s.Rev != nil {
														_ = s.Rev.Get()
													}
													tl := w.snapshotChannelTimeline(s)
													canSend := (w.ChannelDraft != nil && strings.TrimSpace(w.ChannelDraft.Get()) != "") || tl.PendingNote != "" || tl.PendingAttach != ""
													workingSessID := ""
													if !tl.Unavailable && tl.ActiveCh != nil && !canSend {
														if ss := s.Bridge.Sessions(); ss != nil {
															for _, sess := range FilterSessionsForChannel(ss.Sessions, tl.ActiveCh.Id) {
																if sess.Phase.Tag == protocol.PhaseKindWorking {
																	workingSessID = string(sess.Id)
																	break
																}
															}
														}
													}
													if workingSessID != "" {
														stopID := workingSessID
														myui.ButtonBase().
															Label("channel-composer-stop").
															Tooltip(locales.ChannelsStopReply()).
															Style(
																style.Width(28),
																style.Height(28),
																style.NoShrink(true),
																style.Align(style.Center),
																style.Justify(style.Center),
																style.Radius(components.DefaultRadii.MD),
																style.Background(p.Berry),
																style.BorderWidth(1),
																style.BorderColor(p.Berry),
																style.Cursor(style.CursorPointer),
															).
															OnClick(func() {
																_ = w.StopChannelSession(s, stopID)
															}).
															Children(func() {
																components.Icon("stop", 12, p.OnAccent)
															})
													} else {
														sendBg := p.Hover
														sendFg := p.Muted
														sendBorder := style.Transparent
														sendOpacity := float32(0.5)
														if canSend {
															sendBg = p.Accent
															sendFg = p.OnAccent
															sendBorder = p.Accent
															sendOpacity = 1.0
														}
														myui.ButtonBase().
															Label("Send").
															Tooltip(locales.ChannelsSend()).
															Style(
																style.Width(28),
																style.Height(28),
																style.NoShrink(true),
																style.Align(style.Center),
																style.Justify(style.Center),
																style.Radius(components.DefaultRadii.MD),
																style.Background(sendBg),
																style.BorderWidth(1),
																style.BorderColor(sendBorder),
																style.Opacity(sendOpacity),
																style.Cursor(style.CursorPointer),
															).
															OnClick(func() {
																sendCurrentChannelDraft()
															}).
															Children(func() {
																components.Icon("send", 14, sendFg)
															})
													}
												})
											})
										})
									})
							})
					})
					myui.Dynamic(func() {
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						tl := w.snapshotChannelTimeline(s)
						w.RenderChannelPanels(s, p, tl.ActiveCh, tl.ActiveID, tl.ChanMsgs)
					})
				})
			})
		})
}

type channelMsgView struct {
	ID         protocol.MessageId
	Number     int64
	ChannelID  string
	Repo       string
	Author     string
	Role       string
	Text       string
	At         int64
	Pinned     bool
	Edited     bool
	ReplyTo    *int64
	Reactions  []protocol.Reaction
	Note       *protocol.NoteCard
	Optimistic bool
}

func (w *Workbench) renderChannelMessageRow(s *shell.Shell, p components.Palette, msg channelMsgView) {
	author := msg.Author
	if author == "" {
		author = locales.ChannelsMember()
	}
	timeText := ""
	if msg.At > 0 {
		timeText = formatChannelClock(s, msg.At)
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	selected := msg.ID != "" && ex.activeMsgID == msg.ID
	editing := msg.ID != "" && ex.editingMsgID == msg.ID
	menuOpen := msg.ID != "" && (ex.quickReactMsgID == msg.ID || ex.moreMenuMsgID == msg.ID || ex.confirmDeleteMsgID == msg.ID)
	channelExtraMu.Unlock()

	rowBg := style.Transparent
	if selected {
		rowBg = p.Hover
	}

	rowEl := myui.Box().
		Label("channel-msg-row-"+string(msg.ID)).
		Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.Padding(6, 8, 6, 8),
			style.Radius(components.DefaultRadii.MD),
			style.Background(rowBg),
			style.Hover(style.Background(p.Hover)),
		).
		OnHover(func(in bool) {
			if msg.ID == "" {
				return
			}
			channelExtraMu.Lock()
			pinnedOpen := ex.activeMsgID == msg.ID || ex.quickReactMsgID == msg.ID || ex.moreMenuMsgID == msg.ID || ex.confirmDeleteMsgID == msg.ID
			wasHovered := ex.hoveredMsgID == msg.ID
			if in {
				ex.hoveredMsgID = msg.ID
			} else if wasHovered {
				ex.hoveredMsgID = ""
			}
			nowHovered := ex.hoveredMsgID == msg.ID
			channelExtraMu.Unlock()
			if !pinnedOpen && wasHovered != nowHovered && ex.hoverRev != nil {
				ex.hoverRev.Set(ex.hoverRev.Get() + 1)
			}
		}).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Start)).
				Children(func() {
					components.AgentAvatar(author, msg.Role, 36, p)

					myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(4)).Children(func() {
						// Header row: Author (13px 600) + Time (12px 400 muted) + Pinned + Optimistic (click header to toggle floating message toolbar)
						myui.ButtonBase().
							Label("channel-msg-header-"+string(msg.ID)).
							Style(style.Direction(style.Horizontal), style.Gap(8), style.Align(style.Center), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if msg.ID == "" {
									return
								}
								channelExtraMu.Lock()
								if ex.activeMsgID == msg.ID {
									ex.activeMsgID = ""
									ex.quickReactMsgID = ""
									ex.moreMenuMsgID = ""
									ex.confirmDeleteMsgID = ""
								} else {
									ex.activeMsgID = msg.ID
									ex.editMsgDraft.Set(msg.Text)
								}
								channelExtraMu.Unlock()
								bumpChannelUI(s, ex)
							}).
							Children(func() {
								myui.Text(author).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(600),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if timeText != "" {
									myui.Text(timeText).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								}
								if msg.Pinned {
									myui.Text(locales.ChannelsPinned()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if msg.Edited {
									edLbl := "(edited)"
									if s != nil && s.Locale == protocol.LocaleZh {
										edLbl = "(已编辑)"
									}
									myui.Text(edLbl).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.FontWeight(400),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
								if msg.ReplyTo != nil && *msg.ReplyTo > 0 {
									myui.Row().Style(style.Align(style.Center), style.Gap(3), style.NoShrink(true)).Children(func() {
										components.Icon("reply", 11, p.Faint)
										myui.Textf("#%d", *msg.ReplyTo).Style(
											style.Font(components.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
								}
								if msg.Optimistic {
									components.Tag(locales.ChannelsSending(), components.TagToneWait, p)
								}
							})

						// Inline EditBox when editing, else rich message body
						if editing {
							w.RenderChannelEditBox(s, p, msg)
						} else if strings.TrimSpace(msg.Text) != "" {
							renderChannelRichBody(s, p, "chan-msg:"+string(msg.ID), msg.Text)
						}

						// Crisp Papertrails NoteCard embed matching chat-channel-light.png
						if msg.Note != nil && msg.Note.ID != "" {
							w.renderChannelNoteCard(s, p, msg.Note)
						}

						// Reactions & automated 👀 handed receipts matching MessageParts.tsx:363-435
						if len(msg.Reactions) > 0 {
							part := PartitionChannelReactions(msg.Reactions)
							if len(part.HandedBy) > 0 {
								myui.Row().Label("message-handed-status").Style(style.Gap(4), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
									components.Icon("check", 11, p.Faint)
									myui.Textf("%s %s", strings.Join(part.HandedBy, "、"), locales.ChannelsReceived()).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(11),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								})
							}
							if len(part.Emojis) > 0 {
								myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
									for _, rx := range part.Emojis {
										curRx := rx
										count := len(curRx.By)
										if count == 0 {
											count = 1
										}
										mine := slices.Contains(curRx.By, "user")
										pillBg := p.Page
										pillBorder := p.Line
										if mine {
											pillBg = p.Selected
											pillBorder = p.Accent
										}
										myui.ButtonBase().
											Label("channel-reaction-"+string(msg.ID)+"-"+curRx.Emoji).
											Style(
												style.Direction(style.Horizontal),
												style.NoShrink(true),
												style.PaddingX(8),
												style.PaddingY(2),
												style.Gap(4),
												style.Align(style.Center),
												style.Radius(999),
												style.Background(pillBg),
												style.BorderWidth(1),
												style.BorderColor(pillBorder),
												style.Cursor(style.CursorPointer),
												style.Hover(style.Background(p.Hover)),
											).
											OnClick(func() {
												nextOn := ChannelReactionNextOn(msg.Reactions, curRx.Emoji, "user")
												_ = w.ToggleMessageReaction(s, msg.ID, curRx.Emoji, nextOn)
											}).
											Children(func() {
												myui.Textf("%s %d", curRx.Emoji, count).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(12),
													style.FontWeight(400),
													style.TextColor(p.Ink),
													style.SingleLine(true),
												)
											})
									}
								})
							}
						}
					})
				})

			// Floating Hover Message Action Pill anchored top-right (scoped Dynamic on hoverRev so hovering never rebuilds composer/sidebar)
			if msg.ID != "" {
				myui.Dynamic(func() {
					if ex.hoverRev != nil {
						_ = ex.hoverRev.Get()
					}
					channelExtraMu.Lock()
					hovered := ex.hoveredMsgID == msg.ID
					channelExtraMu.Unlock()
					if hovered || selected || menuOpen {
						w.RenderFloatingMessageToolbar(s, p, msg)
					}
				})
			}
		})
	attachChannelMessageShare(rowEl, s, msg)
}

func (w *Workbench) renderChannelNoteCard(s *shell.Shell, p components.Palette, note *protocol.NoteCard) {
	nid := note.ID
	title := note.Title
	if title == "" {
		title = nid
	}
	ver := note.Version
	if ver <= 0 {
		ver = 1
	}
	typeLabel := locales.ChannelsDoc()
	switch note.NoteType {
	case protocol.NoteTypeBase:
		typeLabel = "Base"
	case protocol.NoteTypeCanvas:
		typeLabel = locales.ChannelsWhiteboard()
	case protocol.NoteTypeMedia:
		typeLabel = locales.ChannelsMedia()
	}

	// TSX NoteCard.tsx:79-93: max-w-md (448), rounded-lg (8), px-3 py-2.5 gap-3, border-line bg-page
	myui.ButtonBase().
		Label("NoteCard "+nid).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.MaxWidth(448),
			style.Padding(10, 12, 10, 12),
			style.Gap(12),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			s.Navigate("/notes/" + nid)
		}).
		Children(func() {
			myui.Box().Style(
				style.Width(36),
				style.Height(36),
				style.NoShrink(true),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Side),
				style.Align(style.Center),
				style.Justify(style.Center),
			).Children(func() {
				components.Icon("notes", 18, p.Muted)
			})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(title).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					myui.Box().Style(
						style.NoShrink(true),
						style.Radius(components.DefaultRadii.XS),
						style.Background(p.Hover),
						style.PaddingX(6),
						style.PaddingY(1),
					).Children(func() {
						myui.Text(typeLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
				})
				myui.Textf("%s %d %s", locales.ChannelsV(), ver, locales.ChannelsLabel()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(400),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			})
			components.Icon("next", 12, p.Faint)
		})
}

func renderChannelRichBody(s *shell.Shell, p components.Palette, cacheKey, text string) {
	rich.VvMarkdown(p, rich.VvMarkdownProps{
		Source:       text,
		Size:         rich.MarkdownSizeBase,
		Mentions:     true,
		AllowGenUI:   true,
		AllowWidget:  true,
		Selectable:   true,
		Width:        720,
		StreamEngine: rich.CachedStreamEngine(cacheKey, true, true),
		Highlight:    widgets.ShikiHighlight,
		OnCodeCopy: func(code string) {
			platform.ClipboardWrite(code)
		},
		OnImageCopy: func(raw []byte) {
			_ = platform.ClipboardWriteImage(raw)
		},
		OnImageShare: func(raw []byte, alt string) {
			openMarkdownImageShare(s, raw, alt, "Channels", "")
		},
		OnLinkPress: func(linkEv rich.VvLinkPressEvent) {
			if strings.HasPrefix(linkEv.URL, "http://") || strings.HasPrefix(linkEv.URL, "https://") {
				if c := myui.Current(); c != nil {
					c.OpenURL(linkEv.URL)
				}
			}
		},
		OnIssuePress: func(_ rich.VvIssuePressEvent) {
			if s != nil {
				s.Navigate(string(shell.RouteBoard))
			}
		},
		OnNotePress: func(_ rich.VvNotePressEvent) {
			if s != nil {
				s.Navigate(string(shell.RouteNotes))
			}
		},
	})
}

func (w *Workbench) renderChannelIssuesTab(s *shell.Shell, p components.Palette, repoName string) {
	board := s.Bridge.Board()
	var issues []protocol.Issue
	if board != nil {
		for _, iss := range board.Issues {
			if repoName == "" || (iss.Repo != nil && *iss.Repo == repoName) {
				issues = append(issues, iss)
			}
		}
	}
	ex := getChannelExtra(w)
	myui.Column().Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		myui.Row().Label("channel-issue-quick-create").Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			tIn := myui.TextInput(ex.issueTitleDraft)
			tIn.Placeholder(locales.ChannelsQuickCreateLinkedIssue())
			tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
			components.ActionButton(locales.ChannelsCreateIssue(), components.ButtonPrimary, p).Label("channel-issue-create").OnClick(func() {
				_ = w.CreateChannelIssue(s, ex.issueTitleDraft.Get(), repoName)
			})
		})
		if len(issues) == 0 {
			components.EmptyCard(locales.ChannelsNoLinkedIssuesIn(), "", "", "", nil, p)
			return
		}
		for _, iss := range issues {
			issID := iss.Id
			myui.ButtonBase().Label("ch-iss-"+issID).Style(
				style.Direction(style.Horizontal),
				style.Width(style.Percent(100)),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(8),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.ShellBorder),
				style.Cursor(style.CursorPointer),
			).OnClick(func() {
				w.mu.Lock()
				w.SelectedIssueID = issID
				w.mu.Unlock()
				s.Navigate(string(shell.RouteBoard))
			}).Children(func() {
				statusMark(normalizeBoardStatus(iss.Status), 14, p)
				myui.Textf("#%d %s", iss.Number, iss.Title).Style(
					style.Grow(1),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
				)
				components.Tag(issueStatusLabel(s, iss.Status), statusTone(iss.Status), p)
			})
		}
	})
}

func (w *Workbench) renderChannelCronsTab(s *shell.Shell, p components.Palette, channelName string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	crons := append([]protocol.Cron(nil), ex.crons...)
	pendingCount := len(getChannelUXLocked(ex).pendingDeleteCrons)
	notice := ex.statusNotice
	noticeIsErr := ex.statusNoticeIsErr
	channelExtraMu.Unlock()
	if len(crons) == 0 && pendingCount == 0 {
		crons = []protocol.Cron{
			{Id: "cron-digest-" + channelName, Name: locales.ChannelsDailyEngineeringDigest(), Channel: channelName, Enabled: true},
		}
	}
	myui.Column().Label("channel-crons-tab").Style(style.Grow(1), style.Padding(20), style.Gap(10)).Children(func() {
		w.renderPendingCronUndoStrip(s, p, ex)
		if notice != "" && noticeIsErr {
			myui.Row().
				Label("channel-cron-error").
				Style(
					style.Width(style.Percent(100)),
					style.Padding(6, 10, 6, 10),
					style.Radius(6),
					style.Background(p.BadSoft),
					style.BorderWidth(1),
					style.BorderColor(p.Berry),
				).
				Children(func() {
					myui.Text(notice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Berry))
				})
		}
		for _, cr := range crons {
			cur := cr
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Padding(10, 12, 10, 12),
				style.Gap(8),
				style.Align(style.Center),
				style.Radius(8),
				style.Background(p.Card),
				style.BorderWidth(1),
				style.BorderColor(p.ShellBorder),
			).Children(func() {
				myui.Text(cur.Name).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(500), style.TextColor(p.Ink))
				toggleLbl := locales.CommonPause()
				if !cur.Enabled {
					toggleLbl = locales.ChannelsEnable()
				}
				components.ActionButton(toggleLbl, components.ButtonSecondary, p).Label("cron-toggle-" + cur.Id).OnClick(func() {
					_ = w.UpdateChannelCron(s, cur.Id, !cur.Enabled)
				})
				components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).Label("cron-delete-" + cur.Id).OnClick(func() {
					w.softDeleteChannelCron(s, cur)
				})
			})
		}
	})
}

func channelAvatarTile(seed, display string, size float32, p components.Palette) myui.Element {
	// Exact TSX ChannelSidebar.tsx:42-59 deterministic tone hash.
	key := seed
	if key == "" {
		key = display
	}
	var h uint32
	for _, r := range key {
		h = h*31 + uint32(r)
	}
	type tonePair struct {
		base style.Color
		ink  style.Color
	}
	tones := []tonePair{
		{p.Accent, p.Accent},
		{p.Water, p.Water},
		{p.Leaf, p.OkInk},
		{p.Wheat, p.WarnInk},
		{p.Berry, p.Berry},
	}
	tp := tones[h%uint32(len(tones))]
	glyph := "#"
	trimmed := strings.TrimSpace(strings.TrimPrefix(display, "#"))
	if size >= 32 && trimmed != "" {
		rs := []rune(trimmed)
		glyph = "#" + strings.ToUpper(string(rs[0]))
	}
	fontSize := float32(12)
	if size < 32 {
		fontSize = 13
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
		style.Radius(components.DefaultRadii.MD),
		style.Background(tp.base.Alpha(0.16)),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Text(glyph).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(fontSize),
			style.FontWeight(600),
			style.TextColor(tp.ink),
			style.SingleLine(true),
		)
	})
}

func greenUnreadPill(n int, p components.Palette) myui.Element {
	return myui.Box().Style(
		style.Height(18),
		style.MinWidth(18),
		style.PaddingX(5),
		style.NoShrink(true),
		style.Radius(9),
		style.Background(p.Accent),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Textf("%d", n).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(10.5),
			style.FontWeight(500),
			style.TextColor(p.OnAccent),
			style.SingleLine(true),
		)
	})
}

func channelDisplayName(ch protocol.Channel) string {
	if ch.Title != "" {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	return ch.Id
}

func messageRoleHint(m protocol.ChatMessage) string {
	low := strings.ToLower(m.Name + " " + m.From)
	if strings.Contains(low, "user") || strings.Contains(low, "owner") || m.Name == "你" || m.Name == "You" {
		return "owner"
	}
	if strings.Contains(low, "orchestrator") || strings.Contains(low, "助手") || strings.Contains(low, "assistant") {
		return "orchestrator"
	}
	return "worker"
}

func formatHHMM(ms int64) string {
	return time.UnixMilli(ms).Local().Format("15:04")
}

func formatChannelClock(s *shell.Shell, ms int64) string {
	t := time.UnixMilli(ms).Local()
	if s.LocaleCode() == "en" {
		return t.Format("03:04 PM")
	}
	prefix := "上午"
	hour := t.Hour()
	if hour >= 12 {
		prefix = "下午"
	}
	h12 := hour % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%s %d:%02d", prefix, h12, t.Minute())
}

func truncateDisplayCols(s string, maxCols int) string {
	if maxCols <= 2 {
		return s
	}
	cols := 0
	var b strings.Builder
	for _, r := range s {
		w := 1
		if r > 0x7f {
			w = 2
		}
		if cols+w > maxCols-1 {
			b.WriteRune('…')
			return b.String()
		}
		b.WriteRune(r)
		cols += w
	}
	return s
}
