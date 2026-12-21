// Package inbox implements the desktop Inbox triage page (filters, keyboard navigation,
// inline reply, voice call status bar, and local archive with undo).
// All UI state lives on the MyGo main thread using Solid-2 Stores, Signals, and Memos
// with zero mutexes.
package inbox

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/state"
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

// Page owns local read, archive, and draft triage state scoped to `/inbox`
// on the MyGo main thread with zero mutexes and without mutating Bridge snapshots.
type Page struct {
	localRev *myui.Signal[uint64]
	Filter   *myui.Signal[string] // "all" | "unread" | "mentions"
	Archived map[string]bool
	readSet  map[string]bool
	ux       *inboxUXState
	tasks    *core.TaskGroup
}

func New() *Page {
	pg := &Page{
		localRev: myui.NewSignal(uint64(0)),
		Filter:   myui.NewSignal("all"),
		tasks:    core.NewTaskGroup(context.Background()),
	}
	pg.ensureMaps()
	return pg
}

// Close shuts down background RPC tasks owned by the Inbox page.
func (pg *Page) Close() {
	if pg == nil || pg.tasks == nil {
		return
	}
	_ = pg.tasks.Shutdown(time.Second)
}

func (pg *Page) ensureSignals() {
	if pg.localRev == nil {
		pg.localRev = myui.NewSignal(uint64(0))
	}
	if pg.Filter == nil {
		pg.Filter = myui.NewSignal("all")
	}
	pg.ensureMaps()
}

func (pg *Page) ensureTasks() *core.TaskGroup {
	if pg.tasks == nil {
		pg.tasks = core.NewTaskGroup(context.Background())
	}
	return pg.tasks
}

func (pg *Page) bumpLocal(s *state.App) {
	pg.ensureSignals()
	s.BumpLocal(pg.localRev)
}

func (pg *Page) bumpLocalAndBadge(s *state.App) {
	pg.ensureSignals()
	s.BumpLocal(pg.localRev)
	if s != nil {
		s.BumpChrome()
	}
}

func (pg *Page) ensureMaps() {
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

func (pg *Page) callAsync[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	pg.ensureTasks().Go("inbox-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

func (pg *Page) callAsyncVoid[Req any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, protocol.NoOutput],
	req Req,
	onDone func(error),
) {
	pg.callAsync(s, name, timeout, op, req, func(_ protocol.NoOutput, err error) {
		if onDone != nil {
			onDone(err)
		}
	})
}

func inboxSliceGet(s *state.App) *protocol.InboxSlice {
	if s == nil {
		return &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	if s.Store != nil && s.Store.Inbox != nil {
		snap := s.Store.Inbox.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Inbox(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if in := s.Bridge.Inbox(); in != nil {
			return in
		}
	}
	return &protocol.InboxSlice{Call: protocol.CallStateIdle}
}

func inboxSlicePeek(s *state.App) *protocol.InboxSlice {
	if s == nil {
		return &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	if s.Store != nil && s.Store.Inbox != nil {
		snap := s.Store.Inbox.Peek()
		if s.Bridge != nil {
			if fresh := s.Bridge.Inbox(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		if in := s.Bridge.Inbox(); in != nil {
			return in
		}
	}
	return &protocol.InboxSlice{Call: protocol.CallStateIdle}
}

func collabSliceGet(s *state.App) *protocol.CollabSlice {
	if s == nil {
		return nil
	}
	if s.Store != nil && s.Store.Collab != nil {
		snap := s.Store.Collab.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Collab(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		return s.Bridge.Collab()
	}
	return nil
}

func boardSliceGet(s *state.App) *protocol.BoardSlice {
	if s == nil {
		return nil
	}
	if s.Store != nil && s.Store.Board != nil {
		snap := s.Store.Board.Get()
		if s.Bridge != nil {
			if fresh := s.Bridge.Board(); fresh != nil && fresh.Seq >= snap.Seq {
				return fresh
			}
		}
		return &snap
	}
	if s.Bridge != nil {
		return s.Bridge.Board()
	}
	return nil
}

// ArchivedSnapshot returns a copy of archived inbox item IDs.
func (pg *Page) ArchivedSnapshot() map[string]bool {
	if pg == nil {
		return nil
	}
	out := make(map[string]bool, len(pg.Archived))
	maps.Copy(out, pg.Archived)
	return out
}

// IsItemRead reports whether an inbox item has been marked read locally.
func (pg *Page) IsItemRead(id string) bool {
	return pg.isItemRead(id)
}

func (pg *Page) isItemRead(id string) bool {
	return pg.readSet[id]
}

func uxText(s *state.App, zh, en string) string { return s.Text(zh, en) }

// Batch actions use the same filtered snapshot and count the toolbar displays.
func (pg *Page) markRead(s *state.App, items []protocol.InboxItem) {
	pg.ensureMaps()
	var changed []string
	for _, item := range items {
		if item.Id != "" && !pg.Archived[item.Id] && !pg.readSet[item.Id] {
			pg.readSet[item.Id] = true
			changed = append(changed, item.Id)
		}
	}
	if len(changed) == 0 {
		return
	}
	title := fmt.Sprintf(uxText(s, "已将 %d 条通知标为已读", "Marked %d notifications as read"), len(changed))
	s.NotifyUndo(title, "", "", 6*time.Second, func() {
		for _, id := range changed {
			if !pg.Archived[id] {
				delete(pg.readSet, id)
			}
		}
		pg.bumpLocalAndBadge(s)
	})
	pg.bumpLocalAndBadge(s)
}

func (pg *Page) MarkAllRead(s *state.App) {
	if s != nil && s.Bridge != nil {
		pg.markRead(s, pg.queue(s).items)
	}
}

func (pg *Page) navigateTarget(s *state.App, item protocol.InboxItem) {
	pg.ensureMaps()
	pg.readSet[item.Id] = true

	switch item.Target.Kind {
	case protocol.InboxTargetKindIssue:
		if item.Target.Issue != nil {
			s.OpenTarget(state.RouteBoard, item.Target.Issue.Id)
			return
		}
		s.Navigate("/board")
	case protocol.InboxTargetKindChat:
		if item.Target.Chat != nil {
			s.OpenTarget(state.RouteChannels, item.Target.Chat.Channel)
			return
		}
		s.Navigate("/channels")
	case protocol.InboxTargetKindSession:
		if item.Target.Session != nil {
			s.OpenTarget(state.RouteSessions, item.Target.Session.Id)
			return
		}
		s.Navigate("/sessions")
	case protocol.InboxTargetKindRuntime:
		if item.Target.Runtime != nil && item.Target.Runtime.SessionId != nil && *item.Target.Runtime.SessionId != "" {
			s.OpenTarget(state.RouteSessions, *item.Target.Runtime.SessionId)
			return
		}
		s.Navigate("/sessions")
	default:
		s.Navigate("/board")
	}
}

func (pg *Page) ArchiveItem(s *state.App, item protocol.InboxItem) {
	if s == nil || item.Id == "" {
		return
	}
	visible := pg.queue(s).items
	pg.archive(s, []protocol.InboxItem{item}, nextInboxFocusAfter(visible, item.Id), false)
}

func (pg *Page) ArchiveAll(s *state.App) {
	if s == nil || s.Bridge == nil {
		return
	}
	pg.archive(s, pg.queue(s).items, "", true)
}

// Undo restores only the local flags. A later server update must never be
// overwritten by an older notification captured in the undo toast.
func (pg *Page) archive(s *state.App, items []protocol.InboxItem, nextFocus string, all bool) {
	pg.ensureMaps()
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
		return
	}
	pg.ux.focusedID = nextFocus

	timeout := 5 * time.Second
	title := uxText(s, "已归档 1 条通知", "Archived 1 notification")
	if all {
		timeout = 6 * time.Second
		title = uxText(s, fmt.Sprintf("已归档 %d 条通知", len(prevRead)), fmt.Sprintf("Archived %d notifications", len(prevRead)))
		detail = uxText(s, "撤销可恢复本次归档的通知", "Undo to restore these notifications")
	}
	s.NotifyUndo(title, detail, "", timeout, func() {
		for id, read := range prevRead {
			delete(pg.Archived, id)
			if read {
				pg.readSet[id] = true
			} else {
				delete(pg.readSet, id)
			}
		}
		pg.ux.focusedID = firstID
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

// HandleKeyInput processes Inbox triage shortcuts (J/K move, E archive, Enter open, U unread, R reply, Esc close).
func (pg *Page) HandleKeyInput(s *state.App, key string) bool {
	if s == nil {
		return false
	}
	pg.ensureMaps()
	low := strings.ToLower(strings.TrimSpace(key))
	ux := pg.ux
	visible := pg.queue(s).items

	if low == "escape" || low == "esc" {
		hadReply := ux.replyingID != ""
		ux.replyingID = ""
		if !hadReply {
			ux.focusedID = ""
		}
		pg.bumpLocal(s)
		return true
	}
	if len(visible) == 0 {
		return false
	}
	curID := ux.focusedID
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

func (pg *Page) ToggleInlineReply(s *state.App, itemID string) {
	pg.ensureMaps()
	ux := pg.ux
	if ux.replyingID == itemID {
		ux.replyingID = ""
	} else {
		ux.replyingID, ux.focusedID = itemID, itemID
		if ux.replies[itemID] == nil {
			ux.replies[itemID] = &inlineReply{draft: myui.NewSignal("")}
		}
	}
	pg.bumpLocal(s)
}

// SendInlineReply submits only this notification's text. A retry after an
// ambiguous timeout must use the same key until the text or target changes.
func (pg *Page) SendInlineReply(s *state.App, item protocol.InboxItem, text string) bool {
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
	pg.ensureMaps()
	ux := pg.ux
	reply := ux.replies[item.Id]
	if ux.replyingID != item.Id || reply == nil || reply.sending || pg.Archived[item.Id] {
		return false
	}
	if reply.text != trimmed || reply.destination != destination {
		reply.text, reply.destination, reply.sendKey = trimmed, destination, core.PrefixedID("inbox")
	}
	key := reply.sendKey
	reply.sending, reply.problem = true, ""
	reply.draft.Set(text)
	pg.bumpLocal(s)
	done := func(err error) {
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
		if err == nil {
			s.NotifyInfo(uxText(s, "回复已发送", "Reply sent"), "")
		} else if !active {
			s.NotifyError(uxText(s, "回复发送失败，已保留草稿", "Reply failed. Draft saved."), err)
		}
		pg.bumpLocalAndBadge(s)
	}
	if chat {
		pg.callAsyncVoid(s, "reply", 10*time.Second, protocol.OpChannelMessageSend, protocol.SayRequest{
			Id:      item.Target.Chat.Channel,
			Text:    trimmed,
			SendKey: &key,
		}, done)
	} else {
		pg.callAsync(s, "comment", 10*time.Second, protocol.OpIssueCommentCreate, protocol.IssueCommentCreateInput{
			Id:      item.Target.Issue.Id,
			Text:    trimmed,
			SendKey: &key,
		}, func(_ protocol.Applied, err error) {
			done(err)
		})
	}
	return reply.problem == ""
}

type inboxQueue struct {
	inbox                           *protocol.InboxSlice
	filter                          string
	unread, mentions, visibleUnread int
	items                           []protocol.InboxItem
}

func (pg *Page) queue(s *state.App) *inboxQueue {
	pg.ensureSignals()
	return pg.queueFrom(inboxSlicePeek(s), pg.Filter.Peek())
}

func (pg *Page) queueFrom(inbox *protocol.InboxSlice, filter string) *inboxQueue {
	if inbox == nil {
		inbox = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	pg.ensureMaps()
	if filter == "" {
		filter = "all"
	}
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
	pg.ensureMaps()
	return pg.ux.focusedID
}

func (pg *Page) SetFocusedID(id string) {
	pg.ensureMaps()
	pg.ux.focusedID = id
}

// ToggleItemUnread flips an inbox item's read/unread state (key 'U').
func (pg *Page) ToggleItemUnread(s *state.App, id string) {
	if id == "" {
		return
	}
	pg.ensureMaps()
	if pg.readSet[id] {
		delete(pg.readSet, id)
	} else {
		pg.readSet[id] = true
	}
	pg.bumpLocalAndBadge(s)
}

// #106: Inline quick reply eligibility for channel mentions & issue notifications.
func inboxCanInlineReply(item protocol.InboxItem) bool {
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil && item.Target.Chat.Channel != "" {
		return true
	}
	return item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil && item.Target.Issue.Id != ""
}
