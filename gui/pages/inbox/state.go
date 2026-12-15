// Package inbox implements the desktop Inbox triage page (filters, keyboard navigation,
// inline reply, voice call status bar, and local archive with undo).
package inbox

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

type inlineReply struct {
	draft                      *myui.Signal[string]
	sending                    bool
	problem                    string
	sendKey, destination, text string
}

type inboxUXState struct {
	focusedID  string
	replyingID string
	replies    map[string]*inlineReply
}

// Page owns local read, archive, and draft triage state scoped to `/inbox` without mutating Bridge snapshots.
type Page struct {
	mu       sync.RWMutex
	localRev *myui.Signal[uint64]
	Filter   *myui.Signal[string] // "all" | "unread" | "mentions"
	Archived map[string]bool
	readSet  map[string]bool
	ux       *inboxUXState
}

func New() *Page {
	pg := &Page{
		localRev: myui.NewSignal(uint64(0)),
		Filter:   myui.NewSignal("all"),
	}
	pg.ensureMapsLocked()
	return pg
}

func (pg *Page) ensureSignals() {
	pg.mu.Lock()
	if pg.localRev == nil {
		pg.localRev = myui.NewSignal(uint64(0))
	}
	if pg.Filter == nil {
		pg.Filter = myui.NewSignal("all")
	}
	pg.ensureMapsLocked()
	pg.mu.Unlock()
}

func (pg *Page) bumpLocal(s *shell.Shell) {
	pg.ensureSignals()
	s.BumpLocal(pg.localRev)
}

func (pg *Page) bumpLocalAndBadge(s *shell.Shell) {
	pg.ensureSignals()
	s.BumpLocal(pg.localRev)
	if s != nil {
		s.BumpChrome()
	}
}

func (pg *Page) ensureMapsLocked() {
	if pg.Archived == nil {
		pg.Archived = make(map[string]bool)
	}
	if pg.readSet == nil {
		pg.readSet = make(map[string]bool)
	}
	if pg.ux == nil {
		pg.ux = &inboxUXState{replies: make(map[string]*inlineReply)}
	}
}

// ArchivedSnapshot returns a thread-safe copy of archived inbox item IDs.
func (pg *Page) ArchivedSnapshot() map[string]bool {
	if pg == nil {
		return nil
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	out := make(map[string]bool, len(pg.Archived))
	maps.Copy(out, pg.Archived)
	return out
}

// IsItemRead reports whether an inbox item has been marked read locally.
func (pg *Page) IsItemRead(id string) bool {
	return pg.isItemRead(id)
}

func (pg *Page) isItemRead(id string) bool {
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	return pg.readSet[id]
}

func uxText(s *shell.Shell, zh, en string) string { return s.Text(zh, en) }

// Batch actions use the same filtered snapshot and count the toolbar displays.
func (pg *Page) markRead(s *shell.Shell, items []protocol.InboxItem) {
	pg.mu.Lock()
	pg.ensureMapsLocked()
	var changed []string
	for _, item := range items {
		if item.Id != "" && !pg.Archived[item.Id] && !pg.readSet[item.Id] {
			pg.readSet[item.Id] = true
			changed = append(changed, item.Id)
		}
	}
	pg.mu.Unlock()
	if len(changed) == 0 {
		return
	}
	title := fmt.Sprintf(uxText(s, "已将 %d 条通知标为已读", "Marked %d notifications as read"), len(changed))
	s.NotifyUndo(title, "", "", 6*time.Second, func() {
		pg.mu.Lock()
		for _, id := range changed {
			if !pg.Archived[id] {
				delete(pg.readSet, id)
			}
		}
		pg.mu.Unlock()
		pg.bumpLocalAndBadge(s)
	})
	pg.bumpLocalAndBadge(s)
}

func (pg *Page) MarkAllRead(s *shell.Shell) {
	if s != nil && s.Bridge != nil {
		pg.markRead(s, pg.queue(s).items)
	}
}

func (pg *Page) navigateTarget(s *shell.Shell, item protocol.InboxItem) {
	pg.mu.Lock()
	pg.ensureMapsLocked()
	pg.readSet[item.Id] = true
	pg.mu.Unlock()

	switch item.Target.Kind {
	case protocol.InboxTargetKindIssue:
		if item.Target.Issue != nil {
			s.OpenTarget(shell.RouteBoard, item.Target.Issue.Id)
			return
		}
		s.Navigate("/board")
	case protocol.InboxTargetKindChat:
		if item.Target.Chat != nil {
			s.OpenTarget(shell.RouteChannels, item.Target.Chat.Channel)
			return
		}
		s.Navigate("/channels")
	case protocol.InboxTargetKindSession:
		if item.Target.Session != nil {
			s.OpenTarget(shell.RouteSessions, item.Target.Session.Id)
			return
		}
		s.Navigate("/sessions")
	case protocol.InboxTargetKindRuntime:
		if item.Target.Runtime != nil && item.Target.Runtime.SessionId != nil && *item.Target.Runtime.SessionId != "" {
			s.OpenTarget(shell.RouteSessions, *item.Target.Runtime.SessionId)
			return
		}
		s.Navigate("/sessions")
	default:
		s.Navigate("/board")
	}
}

func (pg *Page) ArchiveItem(s *shell.Shell, item protocol.InboxItem) {
	if s == nil || item.Id == "" {
		return
	}
	visible := pg.queue(s).items
	pg.archive(s, []protocol.InboxItem{item}, nextInboxFocusAfter(visible, item.Id), false)
}

func (pg *Page) ArchiveAll(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.archive(s, pg.queue(s).items, "", true)
}

// Undo restores only the local flags. A later server update must never be
// overwritten by an older notification captured in the undo toast.
func (pg *Page) archive(s *shell.Shell, items []protocol.InboxItem, nextFocus string, all bool) {
	pg.mu.Lock()
	pg.ensureMapsLocked()
	prevRead := make(map[string]bool)
	firstID, detail := "", ""
	for _, item := range items {
		if item.Id == "" || pg.Archived[item.Id] {
			continue
		}
		if firstID == "" {
			firstID = item.Id
			detail = item.Words.Title
			if detail == "" {
				detail = item.Text
			}
		}
		prevRead[item.Id] = pg.readSet[item.Id]
		pg.Archived[item.Id] = true
		pg.readSet[item.Id] = true
		if pg.ux.replyingID == item.Id {
			pg.ux.replyingID = ""
		}
	}
	if len(prevRead) == 0 {
		pg.mu.Unlock()
		return
	}
	pg.ux.focusedID = nextFocus
	pg.mu.Unlock()

	timeout := 5 * time.Second
	title := uxText(s, "已归档 1 条通知", "Archived 1 notification")
	if all {
		timeout = 6 * time.Second
		title = uxText(s, fmt.Sprintf("已归档 %d 条通知", len(prevRead)), fmt.Sprintf("Archived %d notifications", len(prevRead)))
		detail = uxText(s, "撤销可恢复本次归档的通知", "Undo to restore these notifications")
	}
	s.NotifyUndo(title, detail, "", timeout, func() {
		pg.mu.Lock()
		for id, read := range prevRead {
			delete(pg.Archived, id)
			if read {
				pg.readSet[id] = true
			} else {
				delete(pg.readSet, id)
			}
		}
		pg.ux.focusedID = firstID
		pg.mu.Unlock()
		pg.bumpLocalAndBadge(s)
	})
	pg.bumpLocalAndBadge(s)
}

func mapInboxKeyEvent(ev myui.KeyEvent) string {
	if ev.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return ""
	}
	switch ev.Key {
	case myui.KeyDown, myui.KeyJ:
		return "j"
	case myui.KeyUp, myui.KeyK:
		return "k"
	case myui.KeyE:
		return "e"
	case myui.KeyEnter:
		return "Enter"
	case myui.KeyU:
		return "u"
	case myui.KeyR:
		return "r"
	case myui.KeyEscape:
		return "Escape"
	}
	return ""
}

// HandleInboxKeyInput processes Inbox triage shortcuts (J/K move, E archive, Enter open, U unread, R reply, Esc close).
func (pg *Page) HandleKeyInput(s *shell.Shell, key string) bool {
	if s == nil {
		return false
	}
	low := strings.ToLower(strings.TrimSpace(key))
	ux := pg.ux
	visible := pg.queue(s).items

	if low == "escape" || low == "esc" {
		pg.mu.Lock()
		hadReply := ux.replyingID != ""
		ux.replyingID = ""
		if !hadReply {
			ux.focusedID = ""
		}
		pg.mu.Unlock()
		pg.bumpLocal(s)
		return true
	}
	if len(visible) == 0 {
		return false
	}
	pg.mu.Lock()
	curID := ux.focusedID
	pg.mu.Unlock()
	curIdx := -1
	for i, it := range visible {
		if it.Id == curID {
			curIdx = i
			break
		}
	}
	switch low {
	case "j", "arrowdown":
		nextIdx := curIdx + 1
		if nextIdx >= len(visible) {
			nextIdx = 0
		}
		pg.SetFocusedID(visible[nextIdx].Id)
		pg.bumpLocal(s)
		return true
	case "k", "arrowup":
		prevIdx := curIdx - 1
		if prevIdx < 0 {
			prevIdx = len(visible) - 1
		}
		pg.SetFocusedID(visible[prevIdx].Id)
		pg.bumpLocal(s)
		return true
	case "e":
		if curIdx < 0 {
			curIdx = 0
		}
		pg.ArchiveItem(s, visible[curIdx])
		return true
	case "enter":
		if curIdx < 0 {
			curIdx = 0
		}
		item := visible[curIdx]
		pg.SetFocusedID(nextInboxFocusAfter(visible, item.Id))
		pg.navigateTarget(s, item)
		return true
	case "u":
		if curIdx < 0 {
			curIdx = 0
		}
		pg.ToggleItemUnread(s, visible[curIdx].Id)
		return true
	case "r":
		if curIdx < 0 {
			curIdx = 0
		}
		if inboxCanInlineReply(visible[curIdx]) {
			pg.ToggleInlineReply(s, visible[curIdx].Id)
			return true
		}
	}
	return false
}

func (pg *Page) ToggleInlineReply(s *shell.Shell, itemID string) {
	pg.mu.Lock()
	pg.ensureMapsLocked()
	ux := pg.ux
	if ux.replyingID == itemID {
		ux.replyingID = ""
	} else {
		ux.replyingID, ux.focusedID = itemID, itemID
		if ux.replies[itemID] == nil {
			ux.replies[itemID] = &inlineReply{draft: myui.NewSignal("")}
		}
	}
	pg.mu.Unlock()
	pg.bumpLocal(s)
}

// SendInlineReply submits only this notification's text. A retry after an
// ambiguous timeout must use the same key until the text or target changes.
func (pg *Page) SendInlineReply(s *shell.Shell, item protocol.InboxItem, text string) bool {
	trimmed := strings.TrimSpace(text)
	if s == nil || s.Bridge == nil || item.Id == "" || trimmed == "" || !inboxCanInlineReply(item) {
		return false
	}
	chat := item.Target.Kind == protocol.InboxTargetKindChat
	var destination string
	if chat {
		destination = "channel:" + item.Target.Chat.Channel
	} else {
		destination = "issue:" + item.Target.Issue.Id
	}
	pg.mu.Lock()
	ux := pg.ux
	reply := ux.replies[item.Id]
	if ux.replyingID != item.Id || reply == nil || reply.sending || pg.Archived[item.Id] {
		pg.mu.Unlock()
		return false
	}
	if reply.text != trimmed || reply.destination != destination {
		reply.text, reply.destination, reply.sendKey = trimmed, destination, core.PrefixedID("inbox")
	}
	key := reply.sendKey
	reply.sending, reply.problem = true, ""
	pg.mu.Unlock()
	reply.draft.Set(text)
	pg.bumpLocal(s)
	done := func(_ bridge.CallReply, err error) {
		pg.mu.Lock()
		reply.sending = false
		active := ux.replyingID == item.Id
		if err != nil {
			reply.problem = uxText(s, "未确认发送成功，可重试。", "Delivery unconfirmed. Try again.") + " " + err.Error()
		} else {
			pg.readSet[item.Id] = true
			delete(ux.replies, item.Id)
			if active {
				ux.replyingID = ""
			}
		}
		pg.mu.Unlock()
		if err == nil {
			s.NotifyInfo(uxText(s, "回复已发送", "Reply sent"), "")
		} else if !active {
			s.NotifyError(uxText(s, "回复发送失败，已保留草稿", "Reply failed. Draft saved."), err)
		}
		pg.bumpLocalAndBadge(s)
	}
	if chat {
		s.RunRPCAsync("inbox-reply", 10*time.Second, protocol.EndpointChannelMessageSend.Op(), protocol.SayRequest{Id: item.Target.Chat.Channel, Text: trimmed, SendKey: &key}, done)
	} else {
		s.RunRPCAsync("inbox-comment", 10*time.Second, protocol.EndpointIssueCommentCreate.Op(), protocol.IssueCommentCreateInput{Id: item.Target.Issue.Id, Text: trimmed, SendKey: &key}, done)
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	return reply.problem == ""
}

type inboxQueue struct {
	inbox                           *protocol.InboxSlice
	filter                          string
	unread, mentions, visibleUnread int
	items                           []protocol.InboxItem
}

func (pg *Page) queue(s *shell.Shell) *inboxQueue {
	var inbox *protocol.InboxSlice
	if s != nil && s.Bridge != nil {
		inbox = s.Bridge.Inbox()
	}
	if inbox == nil {
		inbox = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	pg.ensureSignals()
	filter := pg.Filter.Peek()
	if filter == "" {
		filter = "all"
	}
	pg.mu.RLock()
	defer pg.mu.RUnlock()
	q := &inboxQueue{inbox: inbox, filter: filter, items: make([]protocol.InboxItem, 0, len(inbox.Items))}
	for _, item := range inbox.Items {
		if pg.Archived[item.Id] {
			continue
		}
		read := pg.readSet[item.Id]
		if !read {
			q.unread++
		}
		isMention := item.Kind == protocol.InboxKindMention || item.Target.Kind == protocol.InboxTargetKindChat
		if isMention {
			q.mentions++
		}
		if (q.filter == "unread" && read) || (q.filter == "mentions" && !isMention) {
			continue
		}
		if !read {
			q.visibleUnread++
		}
		q.items = append(q.items, item)
	}
	return q
}

// #034: Compute the next focus target before removing an item so J/K triage never loses focus.
func nextInboxFocusAfter(visible []protocol.InboxItem, removedID string) string {
	idx := -1
	for i, it := range visible {
		if it.Id == removedID {
			idx = i
			break
		}
	}
	if idx < 0 {
		if len(visible) > 0 {
			return visible[0].Id
		}
		return ""
	}
	if idx+1 < len(visible) {
		return visible[idx+1].Id
	}
	if idx-1 >= 0 {
		return visible[idx-1].Id
	}
	return ""
}

func (pg *Page) FocusedID() string {
	ux := pg.ux
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return ux.focusedID
}

func (pg *Page) SetFocusedID(id string) {
	ux := pg.ux
	pg.mu.Lock()
	ux.focusedID = id
	pg.mu.Unlock()
}

// ToggleInboxItemUnread flips an inbox item's read/unread state (key 'U').
func (pg *Page) ToggleItemUnread(s *shell.Shell, id string) {
	if id == "" {
		return
	}
	pg.mu.Lock()
	pg.ensureMapsLocked()
	if pg.readSet[id] {
		delete(pg.readSet, id)
	} else {
		pg.readSet[id] = true
	}
	pg.mu.Unlock()
	pg.bumpLocalAndBadge(s)
}

// #106: Inline quick reply eligibility for channel mentions & issue notifications.
func inboxCanInlineReply(item protocol.InboxItem) bool {
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil && item.Target.Chat.Channel != "" {
		return true
	}
	return item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil && item.Target.Issue.Id != ""
}
