// Package inbox implements the desktop Inbox triage page (filters, keyboard navigation,
// inline reply, voice call status bar, and optimistic archive with undo).
package inbox

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type inboxUndoBatch struct {
	Items    []protocol.InboxItem
	PrevRead map[string]bool
	Undone   bool
}

type inboxUXState struct {
	focusedID   string
	replyingID  string
	replyDraft  *myui.Signal[string]
	undoBatches map[int64]*inboxUndoBatch
	nextUndoID  int64
}

// Page owns UI state, archive/read maps, undo batches, and callbacks for `/inbox`.
type Page struct {
	mu                   sync.RWMutex
	Filter               string // "all" | "unread" | "mentions"
	Archived             map[string]bool
	readSet              map[string]bool
	nextOpSeq            int64
	ux                   *inboxUXState
	OnSelectIssue        func(id protocol.IssueId)
	OnSelectChannel      func(id string)
	OnSelectSession      func(id string)
	OnSendChannelMessage func(s *shell.Shell, channelID, text, noteCardID string)
	OnCommentIssue       func(s *shell.Shell, issueID protocol.IssueId, text string) error
}

// New constructs an Inbox page defaulted to the "all" filter.
func New() *Page {
	return &Page{
		Filter:   "all",
		Archived: make(map[string]bool),
		readSet:  make(map[string]bool),
		ux: &inboxUXState{
			replyDraft:  myui.NewSignal(""),
			undoBatches: make(map[int64]*inboxUndoBatch),
		},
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
		pg.ux = &inboxUXState{
			replyDraft:  myui.NewSignal(""),
			undoBatches: make(map[int64]*inboxUndoBatch),
		}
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

func uxText(s *shell.Shell, zh, en string) string {
	if s != nil && s.Locale == protocol.LocaleEn {
		return en
	}
	return zh
}

func trackSignals(s *shell.Shell) {
	s.TrackRev()
	if s != nil {
		shell.TrackSeqSig(s.InboxSeq)
		shell.TrackSeqSig(s.CollabSeq)
	}
}

type inboxBatchPayload struct {
	Ids []string `json:"ids"`
}

// MarkAllInboxRead marks all non-archived inbox items read locally and notifies Bridge.CallOptimistic.
func (pg *Page) MarkAllRead(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil {
		return
	}
	pg.mu.RLock()
	archived := make(map[string]bool, len(pg.Archived))
	maps.Copy(archived, pg.Archived)
	pg.mu.RUnlock()

	var ids []string
	pg.mu.Lock()
	readSet := pg.readSet
	if readSet == nil {
		readSet = make(map[string]bool)
		pg.readSet = readSet
	}
	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		readSet[item.Id] = true
		ids = append(ids, item.Id)
	}
	pg.mu.Unlock()

	if len(ids) > 0 {
		pg.mu.Lock()
		pg.nextOpSeq++
		seq := pg.nextOpSeq
		pg.mu.Unlock()
		_, _ = s.Bridge.CallOptimistic(
			context.Background(),
			protocol.SliceKindInbox,
			fmt.Sprintf("inbox:read-all:%d", seq),
			"Mark all inbox read",
			"inbox.markRead",
			inboxBatchPayload{Ids: ids},
		)
	}
	s.Bump()
}

// ArchiveAllInbox archives all visible inbox items optimistically with an Undo toast (#054, #063).
func (pg *Page) ArchiveAll(s *shell.Shell) {
	pg.archiveAllWithUndo(s)
}

func (pg *Page) navigateTarget(s *shell.Shell, item protocol.InboxItem) {
	pg.mu.Lock()
	pg.ensureMapsLocked()
	pg.readSet[item.Id] = true
	pg.mu.Unlock()

	switch item.Target.Kind {
	case protocol.InboxTargetKindIssue:
		if item.Target.Issue != nil {
			if pg.OnSelectIssue != nil {
				pg.OnSelectIssue(item.Target.Issue.Id)
			}
			s.Navigate("/board/" + item.Target.Issue.Id)
			return
		}
		s.Navigate("/board")
	case protocol.InboxTargetKindChat:
		if item.Target.Chat != nil {
			if pg.OnSelectChannel != nil {
				pg.OnSelectChannel(item.Target.Chat.Channel)
			}
			s.Navigate("/channels/" + item.Target.Chat.Channel)
			return
		}
		s.Navigate("/channels")
	case protocol.InboxTargetKindSession:
		if item.Target.Session != nil {
			if pg.OnSelectSession != nil {
				pg.OnSelectSession(item.Target.Session.Id)
			}
			s.Navigate("/sessions/" + item.Target.Session.Id)
			return
		}
		s.Navigate("/sessions")
	case protocol.InboxTargetKindRuntime:
		if item.Target.Runtime != nil && item.Target.Runtime.SessionId != nil && *item.Target.Runtime.SessionId != "" {
			if pg.OnSelectSession != nil {
				pg.OnSelectSession(*item.Target.Runtime.SessionId)
			}
			s.Navigate("/sessions/" + *item.Target.Runtime.SessionId)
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
	_, _, _, _, visible := pg.visibleItems(s)
	nextFocus := nextInboxFocusAfter(visible, item.Id)
	wasRead := pg.isItemRead(item.Id)

	pg.mu.Lock()
	if pg.Archived == nil {
		pg.Archived = make(map[string]bool)
	}
	pg.Archived[item.Id] = true
	pg.nextOpSeq++
	seq := pg.nextOpSeq
	pg.mu.Unlock()

	pg.mu.Lock()
	pg.ensureMapsLocked()
	pg.readSet[item.Id] = true
	pg.mu.Unlock()

	ux := pg.ux
	pg.mu.Lock()
	ux.focusedID = nextFocus
	if ux.replyingID == item.Id {
		ux.replyingID = ""
	}
	ux.nextUndoID++
	batchID := ux.nextUndoID
	ux.undoBatches[batchID] = &inboxUndoBatch{
		Items:    []protocol.InboxItem{item},
		PrevRead: map[string]bool{item.Id: wasRead},
	}
	pg.mu.Unlock()

	applyOptimisticInboxRemove(s, map[string]bool{item.Id: true})
	if s.Bridge != nil {
		_, err := s.Bridge.CallOptimistic(
			context.Background(), protocol.SliceKindInbox,
			fmt.Sprintf("inbox:archive:%s:%d", item.Id, seq), "Archive inbox item",
			"inbox.markRead", inboxBatchPayload{Ids: []string{item.Id}},
		)
		if err != nil {
			pg.restoreUndoBatch(s, batchID)
			s.NotifyError(uxText(s, "归档通知失败", "Failed to archive notification"), err)
			return
		}
	}
	title := item.Words.Title
	if title == "" {
		title = item.Text
	}
	s.NotifyUndo(uxText(s, "已归档 1 条通知", "Archived 1 notification"), title, "", 5*time.Second, func() {
		pg.restoreUndoBatch(s, batchID)
	})
	s.Bump()
}

// #054 / #063: Optimistically archive all inbox items with 6-second Undo toast restoring unread state.
func (pg *Page) archiveAllWithUndo(s *shell.Shell) {
	if s == nil || s.Bridge == nil {
		return
	}
	inbox := s.Bridge.Inbox()
	if inbox == nil || len(inbox.Items) == 0 {
		return
	}
	pg.mu.Lock()
	if pg.Archived == nil {
		pg.Archived = make(map[string]bool)
	}
	var snapItems []protocol.InboxItem
	var ids []string
	removeSet := make(map[string]bool)
	prevRead := make(map[string]bool)
	for _, item := range inbox.Items {
		if pg.Archived[item.Id] {
			continue
		}
		pg.Archived[item.Id] = true
		snapItems = append(snapItems, item)
		ids = append(ids, item.Id)
		removeSet[item.Id] = true
		prevRead[item.Id] = pg.readSet[item.Id]
	}
	pg.nextOpSeq++
	seq := pg.nextOpSeq
	pg.mu.Unlock()

	if len(ids) == 0 {
		return
	}
	pg.mu.Lock()
	pg.ensureMapsLocked()
	for _, id := range ids {
		pg.readSet[id] = true
	}
	pg.mu.Unlock()

	ux := pg.ux
	pg.mu.Lock()
	ux.focusedID = ""
	ux.replyingID = ""
	ux.nextUndoID++
	batchID := ux.nextUndoID
	ux.undoBatches[batchID] = &inboxUndoBatch{Items: snapItems, PrevRead: prevRead}
	pg.mu.Unlock()

	applyOptimisticInboxRemove(s, removeSet)
	_, err := s.Bridge.CallOptimistic(
		context.Background(), protocol.SliceKindInbox,
		fmt.Sprintf("inbox:archive-all:%d", seq), "Archive all inbox",
		"inbox.markRead", inboxBatchPayload{Ids: ids},
	)
	if err != nil {
		pg.restoreUndoBatch(s, batchID)
		s.NotifyError(uxText(s, "全部归档失败", "Archive all failed"), err)
		return
	}
	s.NotifyUndo(
		uxText(s, fmt.Sprintf("已归档 %d 条通知", len(ids)), fmt.Sprintf("Archived %d notifications", len(ids))),
		uxText(s, "点击撤销可恢复全部未读通知", "Click Undo to restore all notifications"),
		"", 6*time.Second,
		func() { pg.restoreUndoBatch(s, batchID) },
	)
	s.Bump()
}

func (pg *Page) restoreUndoBatch(s *shell.Shell, batchID int64) {
	ux := pg.ux
	pg.mu.Lock()
	batch, ok := ux.undoBatches[batchID]
	if !ok || batch == nil || batch.Undone {
		pg.mu.Unlock()
		return
	}
	batch.Undone = true
	items := slices.Clone(batch.Items)
	prevRead := make(map[string]bool, len(batch.PrevRead))
	maps.Copy(prevRead, batch.PrevRead)
	if len(items) > 0 {
		ux.focusedID = items[0].Id
	}
	pg.mu.Unlock()

	pg.mu.Lock()
	for _, it := range items {
		delete(pg.Archived, it.Id)
	}
	pg.mu.Unlock()

	pg.mu.Lock()
	pg.ensureMapsLocked()
	for id, wasRead := range prevRead {
		if wasRead {
			pg.readSet[id] = true
		} else {
			delete(pg.readSet, id)
		}
	}
	pg.mu.Unlock()

	applyOptimisticInboxRestore(s, items)
	if s != nil {
		s.Bump()
	}
}

// #042: Superhuman/Linear-style keyboard navigation for Inbox (J/K, E, Enter, U, R, Esc).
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
	_, _, _, _, visible := pg.visibleItems(s)

	if low == "escape" || low == "esc" {
		pg.mu.Lock()
		hadReply := ux.replyingID != ""
		ux.replyingID = ""
		if !hadReply {
			ux.focusedID = ""
		}
		pg.mu.Unlock()
		s.Bump()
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
		s.Bump()
		return true
	case "k", "arrowup":
		prevIdx := curIdx - 1
		if prevIdx < 0 {
			prevIdx = len(visible) - 1
		}
		pg.SetFocusedID(visible[prevIdx].Id)
		s.Bump()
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
	ux := pg.ux
	pg.mu.Lock()
	if ux.replyingID == itemID {
		ux.replyingID = ""
	} else {
		ux.replyingID = itemID
		ux.focusedID = itemID
		ux.replyDraft.Set("")
	}
	pg.mu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// #106: Post inline reply to originating channel/issue and mark inbox item read.
func (pg *Page) SendInlineReply(s *shell.Shell, item protocol.InboxItem, text string) bool {
	trimmed := strings.TrimSpace(text)
	if s == nil || trimmed == "" || !inboxCanInlineReply(item) {
		return false
	}
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil {
		if pg.OnSendChannelMessage != nil {
			pg.OnSendChannelMessage(s, item.Target.Chat.Channel, trimmed, "")
		}
	} else if item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil {
		if pg.OnCommentIssue != nil {
			_ = pg.OnCommentIssue(s, item.Target.Issue.Id, trimmed)
		}
	}
	pg.mu.Lock()
	pg.ensureMapsLocked()
	pg.readSet[item.Id] = true
	pg.mu.Unlock()
	if s.Bridge != nil {
		pg.mu.Lock()
		pg.nextOpSeq++
		seq := pg.nextOpSeq
		pg.mu.Unlock()
		_, _ = s.Bridge.CallOptimistic(
			context.Background(), protocol.SliceKindInbox,
			fmt.Sprintf("inbox:reply-read:%s:%d", item.Id, seq), "Mark inbox read after reply",
			"inbox.markRead", inboxBatchPayload{Ids: []string{item.Id}},
		)
	}
	ux := pg.ux
	pg.mu.Lock()
	ux.replyingID = ""
	ux.replyDraft.Set("")
	pg.mu.Unlock()
	s.NotifyInfo(uxText(s, "已发送快速回复并标为已读", "Reply sent and marked read"), trimmed)
	s.Bump()
	return true
}

func inboxKindLabel(s *shell.Shell, k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return locales.InboxReview()
	case protocol.InboxKindMention:
		return locales.InboxMention()
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return locales.CommonAsking()
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return locales.InboxFix()
	case protocol.InboxKindBudgetReached:
		return locales.InboxBudget()
	case protocol.InboxKindInterrupted:
		return locales.InboxInterrupted()
	default:
		if fallback != "" {
			return fallback
		}
		return string(k)
	}
}

func inboxKindTone(k protocol.InboxKind) components.TagTone {
	switch k {
	case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindBudgetReached:
		return components.TagToneBad
	case protocol.InboxKindAsk, protocol.InboxKindQuiet, protocol.InboxKindInterrupted, protocol.InboxKindCronAsk:
		return components.TagToneWait
	case protocol.InboxKindReview, protocol.InboxKindMention:
		return components.TagToneInfo
	default:
		return components.TagToneNeutral
	}
}

func (pg *Page) visibleItems(s *shell.Shell) (*protocol.InboxSlice, string, int, int, []protocol.InboxItem) {
	var inbox *protocol.InboxSlice
	if s != nil && s.Bridge != nil {
		inbox = s.Bridge.Inbox()
	}
	if inbox == nil {
		inbox = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	pg.mu.RLock()
	filter := pg.Filter
	archived := make(map[string]bool, len(pg.Archived))
	maps.Copy(archived, pg.Archived)
	pg.mu.RUnlock()
	if filter == "" {
		filter = "all"
	}
	unreadCount, mentionCount := 0, 0
	visible := make([]protocol.InboxItem, 0, len(inbox.Items))
	for _, item := range inbox.Items {
		if archived[item.Id] {
			continue
		}
		read := pg.isItemRead(item.Id)
		if !read {
			unreadCount++
		}
		isMention := item.Kind == protocol.InboxKindMention || item.Target.Kind == protocol.InboxTargetKindChat
		if isMention {
			mentionCount++
		}
		if (filter == "unread" && read) || (filter == "mentions" && !isMention) {
			continue
		}
		visible = append(visible, item)
	}
	return inbox, filter, unreadCount, mentionCount, visible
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

// #054: Optimistically remove archived items from Bridge.Inbox() so sidebar unread badge drops at once.
func applyOptimisticInboxRemove(s *shell.Shell, removeIDs map[string]bool) {
	if s == nil || s.Bridge == nil || len(removeIDs) == 0 {
		return
	}
	cur := s.Bridge.Inbox()
	if cur == nil || len(cur.Items) == 0 {
		return
	}
	next := *cur
	filtered := make([]protocol.InboxItem, 0, len(cur.Items))
	for _, it := range cur.Items {
		if !removeIDs[it.Id] {
			filtered = append(filtered, it)
		}
	}
	next.Items = filtered
	s.Bridge.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: next.Seq, Inbox: next})
}

func applyOptimisticInboxRestore(s *shell.Shell, items []protocol.InboxItem) {
	if s == nil || s.Bridge == nil || len(items) == 0 {
		return
	}
	cur := s.Bridge.Inbox()
	if cur == nil {
		cur = &protocol.InboxSlice{Call: protocol.CallStateIdle}
	}
	existing := make(map[string]bool, len(cur.Items))
	for _, it := range cur.Items {
		existing[it.Id] = true
	}
	next := *cur
	merged := make([]protocol.InboxItem, 0, len(cur.Items)+len(items))
	for _, it := range items {
		if !existing[it.Id] {
			merged = append(merged, it)
			existing[it.Id] = true
		}
	}
	merged = append(merged, cur.Items...)
	next.Items = merged
	s.Bridge.ApplyBundle(protocol.SliceMaskInbox, protocol.SliceBundle{Seq: next.Seq, Inbox: next})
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
	if s != nil {
		s.Bump()
	}
}

// #106: Inline quick reply eligibility for channel mentions & issue notifications.
func inboxCanInlineReply(item protocol.InboxItem) bool {
	if item.Target.Kind == protocol.InboxTargetKindChat && item.Target.Chat != nil && item.Target.Chat.Channel != "" {
		return true
	}
	return item.Target.Kind == protocol.InboxTargetKindIssue && item.Target.Issue != nil && item.Target.Issue.Id != ""
}
