package channels

import (
	"context"
	"errors"
	"fmt"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"math"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/x/date"
)

// Each channel owns a draft with its own canonical reactive text signal.
// pg.ChannelDraft always aliases the active channel's text signal with zero shadow copies.
type channelDraft struct {
	text              *myui.Signal[string]
	composerCaret     int
	pendingNoteCardID string
	pendingAttachment string
	pendingAttachID   string
	pendingAttachImg  myui.ImageSource
	pickedNames       []PickedChannelName
	replyingMsg       *protocol.ChatMessage
	statusNotice      string
	statusNoticeIsErr bool
	uploadGeneration  uint64
	uploading         bool
	retry             channelIntent
	sendKey           string
	sending           bool
	deliveryError     string
}

func newChannelDraft() *channelDraft {
	return &channelDraft{text: myui.NewSignal("")}
}

func (ex *channelComposerExtra) draftFor(activeID, targetID string) *channelDraft {
	if activeID == targetID {
		return ex.channelDraft
	}
	d := ex.draftByChannel[targetID]
	if d == nil {
		d = newChannelDraft()
		ex.draftByChannel[targetID] = d
	}
	return d
}

type channelIntent struct {
	wireText, noteID, attachmentID string
	reply                          int64
}

func (d *channelDraft) intent(text, note string) channelIntent {
	i := channelIntent{wireText: SpellOutChannelMentions(strings.TrimSpace(text), d.pickedNames), noteID: note, attachmentID: d.pendingAttachID}
	if d.replyingMsg != nil {
		i.reply = d.replyingMsg.Number
	}
	return i
}

// SendChannelMessage keeps the editable input until the server acknowledges
// this particular intent. A retry of a failed intent reuses only its own key.
func (pg *Page) SendChannelMessage(s *state.App, channelID, body, noteCardID string) {
	channelID = strings.TrimSpace(channelID)
	if s == nil || s.Bridge == nil || channelID == "" {
		return
	}
	ex := pg.getExtra()
	active := pg.SelectedChannel()
	text := strings.TrimSpace(body)
	if text == "/" && s.CurrentRoute() != state.RouteInbox {
		return
	}
	note := strings.TrimSpace(noteCardID)
	// Inbox replies have a separate editor. They must not borrow an open channel's context.
	fromComposer := active == channelID && s.CurrentRoute() != state.RouteInbox
	d := newChannelDraft()
	if fromComposer {
		d = ex.channelDraft
		if note == "" {
			note = d.pendingNoteCardID
		}
	}
	if d.uploading || d.sending || text == "" && note == "" && d.pendingAttachID == "" {
		return
	}
	intent := d.intent(text, note)
	if d.sendKey == "" || d.retry != intent {
		d.sendKey = kitcore.NewToken()
		d.retry = intent
	}
	key := d.sendKey
	d.sending = true
	d.deliveryError = ""
	d.statusNotice, d.statusNoticeIsErr = locales.ChannelsSending(), false
	req := protocol.SayRequest{Id: channelID, Text: intent.wireText, SendKey: &key}
	if intent.reply > 0 {
		req.ReplyTo = &intent.reply
	}
	if intent.attachmentID != "" {
		req.Attachments = &[]string{intent.attachmentID}
	}
	if note != "" {
		req.ViewContext = &protocol.NoteViewContext{NoteId: note, NoteType: protocol.NoteTypeDoc, Title: note}
	}
	pg.LocalMessages[channelID] = append(pg.LocalMessages[channelID], LocalChatMessage{ID: key, Author: locales.CommonYou(), Body: text, NoteCardID: note, Optimistic: true})
	if fromComposer && ex.scrollState != nil {
		ex.scrollState.ScrollTo(0, math.MaxFloat32)
	}
	bumpIntSignal(ex.timelineRev)
	pg.bump(s)
	s.CallOpVoid("channels-send-channel-message", 15*time.Second, protocol.OpChannelMessageSend, req, func(err error) {
		if err != nil {
			pg.LocalMessages[channelID] = slices.DeleteFunc(pg.LocalMessages[channelID], func(m LocalChatMessage) bool { return m.ID == key })
		}
		activeNow := ex.channelDraft == d
		d.sending = false
		if err != nil {
			d.statusNotice, d.statusNoticeIsErr = locales.MobileMessageFailed(), true
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				d.statusNotice = locales.ChannelsCheckDelivery()
			}
			d.deliveryError = d.statusNotice
		} else {
			d.statusNotice, d.statusNoticeIsErr = "", false
			d.acknowledge(body)
		}
		message := d.statusNotice
		ex.timelineCacheValid = false
		if err != nil && !activeNow {
			s.NotifyError(channelID+" · "+message, nil)
		}
		bumpIntSignal(ex.timelineRev)
		pg.bump(s)
	})
}

// acknowledge settles the originally submitted intent. Later edits belong to a new message.
func (d *channelDraft) acknowledge(body string) {
	intent := d.retry
	d.deliveryError = ""
	d.retry, d.sendKey = channelIntent{}, ""
	// Settle the pieces that were sent without discarding newer edits
	// or carrying an already-sent attachment into the next message.
	curText := ""
	if d.text != nil {
		curText = d.text.Peek()
	}
	current := d.intent(curText, d.pendingNoteCardID)
	if curText == body && current.wireText == intent.wireText {
		if d.text != nil {
			d.text.Set("")
		}
		d.pickedNames = nil
		d.composerCaret = 0
	}
	if current.noteID == intent.noteID {
		d.pendingNoteCardID = ""
	}
	if current.attachmentID == intent.attachmentID {
		d.pendingAttachment, d.pendingAttachID, d.pendingAttachImg = "", "", nil
	}
	if current.reply == intent.reply {
		d.replyingMsg = nil
	}
}

func (pg *Page) confirmDelivery(s *state.App, channelID string, delivered map[string]bool) {
	if len(delivered) == 0 {
		return
	}
	ex := pg.getExtra()
	selected := pg.SelectedChannel()
	d := ex.channelDraft
	if selected != channelID {
		d = ex.draftByChannel[channelID]
	}
	if d == nil || d.deliveryError == "" || !delivered[d.sendKey] {
		return
	}
	if d.statusNotice == d.deliveryError {
		d.statusNotice, d.statusNoticeIsErr = "", false
	}
	curText := ""
	if d.text != nil {
		curText = d.text.Peek()
	}
	d.acknowledge(curText)
	pg.bump(s)
}

const connectorBacklogAlertThreshold int64 = 100

// #019: open Share Card Studio for a channel message via HostPort.
func (pg *Page) openChannelMessageShareCard(s *state.App, msg MessageView) {
	ts := date.FormatDateTime(msg.At)
	src := "#" + msg.ChannelID
	if msg.ChannelID == "" {
		src = "Channels"
	}
	s.OpenShareCard(state.ShareCardRequest{
		Text:        strings.TrimSpace(msg.Text),
		SourceLabel: src,
		AuthorLabel: msg.Author,
		Timestamp:   ts,
	})
}

// #075: soft 3-row skeleton shown while initial channel.message.list is still loading.
func renderChannelTimelineSkeleton(p design.Palette) {
	rows := [3][3]float32{{96, 86, 62}, {124, 94, 48}, {84, 72, 54}}
	myui.Column().Label("channel-loading").Style(style.Width(style.Percent(100)), style.Gap(20), style.PaddingY(8)).Children(func() {
		for _, r := range rows {
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(12), style.Align(style.Start)).Children(func() {
				myui.Box().Style(style.Width(36), style.Height(36), style.NoShrink(true), style.Radius(18), style.Background(p.Hover))
				myui.Column().Style(style.Grow(1), style.Gap(8), style.PaddingTop(2)).Children(func() {
					myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						myui.Box().Style(style.Width(r[0]), style.Height(12), style.Radius(4), style.Background(p.Hover))
						myui.Box().Style(style.Width(42), style.Height(10), style.Radius(4), style.Background(p.Side))
					})
					myui.Box().Style(style.Width(style.Percent(r[1])), style.Height(13), style.Radius(4), style.Background(p.Side))
					myui.Box().Style(style.Width(style.Percent(r[2])), style.Height(13), style.Radius(4), style.Background(p.Side))
				})
			})
		}
	})
}

// #080: rich empty state for Pins right drawer with guidance and quick back button.
func (pg *Page) renderChannelPinsEmptyState(s *state.App, p design.Palette) {
	zh := isChannelZh(s)
	hint := "在消息操作菜单中点击「置顶」，重要结论与关键链接会集中展示在这里。"
	backLbl := "返回消息流"
	if !zh {
		hint = "Pin important decisions or links from any message's More menu to keep them handy here."
		backLbl = "Back to timeline"
	}
	myui.Column().Label("channel-pins-empty").Style(
		style.Width(style.Percent(100)), style.Padding(16), style.Gap(8), style.Align(style.Center),
		style.Radius(10), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		myui.Box().Style(style.Width(32), style.Height(32), style.Radius(8), style.Background(p.Side), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
			design.Icon("pin", 15, p.Muted)
		})
		design.Text(locales.ChannelsNoPinnedMessages(), design.RoleHeading, p)
		design.Text(hint, design.RoleMuted, p, style.LineHeight(1.45))
		design.ActionButtonWithIcon("back", backLbl, design.ButtonSecondary, p).
			Label("channel-pins-back-btn").
			Style(style.Height(26), style.PaddingX(10)).
			OnClick(func() { pg.OpenChannelPanel(s, ChannelPanelNone, nil) })
	})
}

// #080: helpful discovery & no-results states for Search right drawer.
func (pg *Page) renderChannelSearchEmptyState(s *state.App, p design.Palette, ex *channelComposerExtra, query string, chanMsgs []protocol.ChatMessage) {
	zh := isChannelZh(s)
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		title := "检索频道消息"
		hint := "支持按关键词、发言人姓名、工单号（如 #12）或 @提及 快速过滤。"
		if !zh {
			title = "Search channel messages"
			hint = "Search by keyword, author name, issue ref (e.g. #12), or @mention."
		}
		var authors []string
		seen := make(map[string]bool)
		for _, m := range chanMsgs {
			n := strings.TrimSpace(m.Name)
			if n != "" && !seen[n] {
				seen[n] = true
				authors = append(authors, n)
				if len(authors) >= 3 {
					break
				}
			}
		}
		myui.Column().Label("channel-search-hints").Style(
			style.Width(style.Percent(100)), style.Padding(14), style.Gap(8),
			style.Radius(10), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				design.Icon("search", 13, p.Muted)
				design.Text(title, design.RoleHeading, p)
			})
			design.Text(hint, design.RoleMuted, p, style.LineHeight(1.45))
			if len(authors) > 0 {
				myui.Row().Style(style.Wrap(true), style.Gap(5)).Children(func() {
					for _, author := range authors {
						cur := author
						myui.ButtonBase().Label("search-hint-author-"+cur).Style(
							style.Height(22), style.PaddingX(8), style.Align(style.Center),
							style.Radius(99), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
							style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
						).OnClick(func() {
							ex.searchQuery.Set(cur)
							pg.bump(s)
						}).Children(func() {
							design.Text(cur, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						})
					}
				})
			}
		})
		return
	}

	title := fmt.Sprintf("未找到匹配「%s」的消息", trimmed)
	hint := "试试缩短关键词，或按发言人姓名、工单号（#N）重新检索。"
	clearLbl := "清空搜索"
	backLbl := "返回消息流"
	if !zh {
		title = fmt.Sprintf("No messages matching %q", trimmed)
		hint = "Try a shorter keyword, an author name, or an issue reference (#N)."
		clearLbl = "Clear search"
		backLbl = "Back to timeline"
	}
	myui.Column().Label("channel-search-empty").Style(
		style.Width(style.Percent(100)), style.Padding(16), style.Gap(8), style.Align(style.Center),
		style.Radius(10), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		design.Icon("search", 16, p.Faint)
		design.Text(title, design.RoleHeading, p)
		design.Text(hint, design.RoleMuted, p, style.LineHeight(1.45))
		myui.Row().Style(style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
			design.ActionButton(clearLbl, design.ButtonSecondary, p).Label("channel-search-clear-btn").
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					ex.searchResults = nil
					ex.searchQuery.Set("")
					pg.bump(s)
				})
			design.ActionButtonWithIcon("back", backLbl, design.ButtonGhost, p).Label("channel-search-back-btn").
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() { pg.OpenChannelPanel(s, ChannelPanelNone, nil) })
		})
	})
}

// BuildComposerPlaceholder builds the context-aware composer placeholder showing bound repo & responder.
func BuildComposerPlaceholder(s *state.App, tl TimelineSnapshot) string {
	return buildChannelComposerPlaceholder(s, tl)
}

// #090: dynamic context-aware composer placeholder showing bound repo & responder.
func buildChannelComposerPlaceholder(s *state.App, tl TimelineSnapshot) string {
	zh := isChannelZh(s)
	if tl.Unavailable && (tl.ActiveCh == nil || tl.ActiveCh.Type != protocol.ChannelTypeDirect) {
		return fmt.Sprintf("%s #%s: %s", locales.ChannelsMessage(), tl.DisplayName, locales.ChannelsOrchestratorUnavailableHumansOnly())
	}
	if tl.ActiveCh != nil && tl.ActiveCh.Type == protocol.ChannelTypeDirect {
		if zh {
			if tl.RepoName != "" {
				return fmt.Sprintf("给 %s 发消息，默认关联 %s", tl.DisplayName, tl.RepoName)
			}
			return fmt.Sprintf("给 %s 发消息", tl.DisplayName)
		}
		if tl.RepoName != "" {
			return fmt.Sprintf("Message %s (repo: %s)", tl.DisplayName, tl.RepoName)
		}
		return fmt.Sprintf("Message %s", tl.DisplayName)
	}

	responder := ""
	if members := channelAgentMemberIDs(tl.ActiveCh); len(members) == 1 {
		responder = "@" + strings.TrimPrefix(members[0], "@")
	}

	if zh {
		switch {
		case tl.RepoName != "" && responder != "":
			return fmt.Sprintf("在 #%s 提问，默认关联 %s · %s 会自动响应", tl.DisplayName, tl.RepoName, responder)
		case tl.RepoName != "":
			return fmt.Sprintf("在 #%s 提问，默认关联 %s", tl.DisplayName, tl.RepoName)
		case responder != "":
			return fmt.Sprintf("在 #%s 提问 · %s 会自动响应", tl.DisplayName, responder)
		default:
			return fmt.Sprintf("在 #%s 发消息，输入 @ 提及队友或 # 关联工单", tl.DisplayName)
		}
	}
	switch {
	case tl.RepoName != "" && responder != "":
		return fmt.Sprintf("Ask in #%s (repo: %s) · %s responds automatically", tl.DisplayName, tl.RepoName, responder)
	case tl.RepoName != "":
		return fmt.Sprintf("Ask in #%s (repo: %s)", tl.DisplayName, tl.RepoName)
	case responder != "":
		return fmt.Sprintf("Ask in #%s · %s responds automatically", tl.DisplayName, responder)
	default:
		return fmt.Sprintf("Message #%s — type @ to mention or # for issues", tl.DisplayName)
	}
}

// BuildMessageContextMarkdown builds issue/chat context markdown from a message and its thread replies.
func (pg *Page) BuildMessageContextMarkdown(msg MessageView) string {
	return pg.buildChannelMessageContextMarkdown(msg)
}

// #099: build issue/chat context from message + Thread replies + bound repo.
func (pg *Page) buildChannelMessageContextMarkdown(msg MessageView) string {
	ex := pg.getExtra()
	var b strings.Builder
	ch := msg.ChannelID
	if ch == "" {
		ch = "general"
	}
	author := msg.Author
	if author == "" {
		author = "member"
	}
	fmt.Fprintf(&b, "来源频道: #%s · 发言人: %s\n\n%s", ch, author, strings.TrimSpace(msg.Text))

	var replies []LocalChatMessage
	if msg.ID != "" {
		replies = append(replies, ex.threadReplies[string(msg.ID)]...)
	}
	if len(replies) == 0 && ex.threadRootMsg != nil && ex.threadRootMsg.Id == msg.ID {
		replies = append(replies, ex.threadReplies[string(ex.threadRootMsg.Id)]...)
	}

	if len(replies) > 0 {
		b.WriteString("\n\n### Thread 讨论上下文\n")
		for _, rep := range replies {
			fmt.Fprintf(&b, "- %s: %s\n", rep.Author, strings.TrimSpace(rep.Body))
		}
	}
	return b.String()
}

func (pg *Page) openPromoteChannelMessageIssue(s *state.App, msg MessageView) {
	ex := pg.getExtra()
	firstLine := strings.TrimSpace(msg.Text)
	if nl := strings.IndexByte(firstLine, '\n'); nl >= 0 {
		firstLine = strings.TrimSpace(firstLine[:nl])
	}
	title := truncateDisplayCols(firstLine, 64)
	desc := pg.buildChannelMessageContextMarkdown(msg)

	ux := getChannelUX(ex)
	ux.promoteIssueChannel = msg.ChannelID
	ux.promoteIssueTitle.Set(title)
	ux.promoteIssueDesc.Set(desc)
	ux.promoteIssueRepo.Set(msg.Repo)
	ux.promoteIssueOpenSig.Set(true)
	if s != nil {
		pg.bump(s)
	}
}

// #099: editable modal card when promoting a channel message + Thread context to an Issue.
func (pg *Page) renderChannelPromoteIssueDialog(s *state.App, p design.Palette) {
	ux := getChannelUX(pg.getExtra())

	zh := isChannelZh(s)
	dlgTitle, titleLbl, descLbl, repoLbl, submitLbl := "转为工单（已带入上下文）", "工单标题", "上下文与描述", "关联仓库", "创建工单"
	if !zh {
		dlgTitle, titleLbl, descLbl, repoLbl, submitLbl = "Promote to Issue (with Context)", "Issue Title", "Context & Description", "Linked Repository", "Create Issue"
	}

	design.Dialog(ux.promoteIssueOpenSig, design.DialogOptions{
		ID:         "channel-promote-issue-dialog",
		Title:      dlgTitle,
		CloseLabel: locales.CommonClose(),
		Width:      480,
		OnClose: func() {
			ux.promoteIssueOpenSig.Set(false)
			if s != nil {
				pg.bump(s)
			}
		},
		Body: func() {
			myui.Column().Label("channel-promote-issue-card").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					design.Text(titleLbl, design.RoleMuted, p)
					tIn := design.TextField(ux.promoteIssueTitle, titleLbl, p)
					tIn.Label("channel-promote-issue-title")
					tIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12.5))
				})
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					design.Text(repoLbl, design.RoleMuted, p)
					rIn := design.TextField(ux.promoteIssueRepo, "repo", p)
					rIn.Label("channel-promote-issue-repo")
					rIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
				})
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					design.Text(descLbl, design.RoleMuted, p)
					myui.Box().Style(
						style.Width(style.Percent(100)), style.Padding(8), style.Radius(design.DefaultRadii.MD),
						style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
					).Children(func() {
						dIn := design.HeadlessTextArea(ux.promoteIssueDesc)
						dIn.Lines(4, 8)
						dIn.Label("channel-promote-issue-desc")
						dIn.Style(
							style.Width(style.Percent(100)), style.MinHeight(84), style.Padding(0),
							style.Background(style.Transparent), style.BorderWidth(0),
							design.FontSans(), style.FontSize(12), style.TextColor(p.Ink),
						)
					})
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8)).Children(func() {
					design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("channel-promote-issue-cancel").OnClick(func() {
						ux.promoteIssueOpenSig.Set(false)
						if s != nil {
							pg.bump(s)
						}
					})
					design.ActionButton(submitLbl, design.ButtonPrimary, p).Label("channel-promote-issue-submit").OnClick(func() {
						_ = pg.CreateChannelIssueWithDesc(s, ux.promoteIssueTitle.Peek(), ux.promoteIssueDesc.Peek(), ux.promoteIssueRepo.Peek())
					})
				})
			})
		},
	}, p)
}

// ContinueMessageInProjects continues a channel discussion inside the Projects composer with pre-filled context.
func (pg *Page) ContinueMessageInProjects(s *state.App, msg MessageView) {
	pg.continueChannelMessageInProjects(s, msg)
}

// #099: continue channel discussion directly inside Projects composer with pre-filled context.
func (pg *Page) continueChannelMessageInProjects(s *state.App, msg MessageView) {
	if s == nil {
		return
	}
	prompt := pg.buildChannelMessageContextMarkdown(msg)
	q := url.Values{}
	q.Set("draft", prompt)
	if repo := strings.TrimSpace(msg.Repo); repo != "" {
		q.Set("repo", repo)
	}
	s.NavigateFrom("/projects?" + q.Encode())
}

// #103: detect external connectors whose undelivered outbox exceeds threshold (>100).
func findBackloggedConnectors(collab *protocol.CollabSlice, dismissed, cleared map[string]int64) []protocol.ConnectorStatus {
	if collab == nil || len(collab.Connectors) == 0 {
		return nil
	}
	var out []protocol.ConnectorStatus
	for _, cs := range collab.Connectors {
		if cs.Pending <= connectorBacklogAlertThreshold {
			continue
		}
		id := string(cs.Id)
		if cleared != nil && cleared[id] == cs.Pending {
			continue
		}
		if dismissed != nil && dismissed[id] >= cs.Pending {
			continue
		}
		out = append(out, cs)
	}
	slices.SortStableFunc(out, func(a, b protocol.ConnectorStatus) int {
		if a.Pending > b.Pending {
			return -1
		}
		if a.Pending < b.Pending {
			return 1
		}
		return strings.Compare(string(a.Id), string(b.Id))
	})
	return out
}

func formatIntWithCommas(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	return b.String()
}

func connectorDisplayLabel(s *state.App, id protocol.ConnectorID) string {
	zh := isChannelZh(s)
	switch strings.ToLower(string(id)) {
	case "weixin", "wechat":
		if zh {
			return "微信"
		}
		return "WeChat"
	case "feishu", "lark":
		if zh {
			return "飞书"
		}
		return "Feishu"
	case "qq":
		return "QQ"
	default:
		return string(id)
	}
}

// #103 + #082: render connector backlog alert (>100 pending) and 1-step AI provider onboarding banner.
func (pg *Page) renderChannelConnectorBacklogBanner(s *state.App, p design.Palette, collab *protocol.CollabSlice) {
	ex := pg.getExtra()
	ux := getChannelUX(ex)
	backlogged := findBackloggedConnectors(collab, ux.dismissedBacklog, ux.clearedBacklog)
	if len(backlogged) == 0 {
		return
	}

	zh := isChannelZh(s)
	var totalPending int64
	for _, cs := range backlogged {
		totalPending += cs.Pending
	}
	primary := backlogged[0]
	targetID := string(primary.Id)
	if len(backlogged) > 1 {
		targetID = "all"
	}

	var headline string
	if len(backlogged) == 1 {
		name := connectorDisplayLabel(s, primary.Id)
		if zh {
			headline = fmt.Sprintf("%s渠道有 %s 条未投递消息", name, formatIntWithCommas(primary.Pending))
		} else {
			headline = fmt.Sprintf("%s connector has %s undelivered messages", name, formatIntWithCommas(primary.Pending))
		}
	} else {
		if zh {
			headline = fmt.Sprintf("%d 个外部渠道累计 %s 条未投递消息", len(backlogged), formatIntWithCommas(totalPending))
		} else {
			headline = fmt.Sprintf("%d connectors have %s undelivered messages", len(backlogged), formatIntWithCommas(totalPending))
		}
	}

	clearLbl, autoLbl, dismissTip := "清理未投递队列", "开启自动清理", "稍后提醒"
	if !zh {
		clearLbl, autoLbl, dismissTip = "Clear Queue", "Enable Auto-Clean", "Dismiss"
	}

	myui.Row().Label("channel-connector-backlog-banner").Style(
		style.Width(style.Percent(100)), style.Padding(7, 14, 7, 14), style.Gap(10),
		style.Align(style.Center), style.Justify(style.SpaceBetween),
		style.Background(p.WarnSoft), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Wheat.Alpha(0.38)),
		style.NoShrink(true),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(8), style.Align(style.Center)).Children(func() {
			design.Icon("warn", 14, p.WarnInk)
			design.Ellipsis(headline, design.RoleMuted, p, style.TextColor(p.WarnInk), style.Grow(1), style.MinWidth(0))
		})
		myui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			design.ActionButtonWithIcon("delete", clearLbl, design.ButtonSecondary, p).
				Label("channel-backlog-clear-btn").Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					s.RequestClearOutbox(targetID, func(result protocol.ConnectorOutboxClearResult) {
						if result.Pending != 0 {
							return
						}
						u := getChannelUX(ex)
						for _, cs := range backlogged {
							u.clearedBacklog[string(cs.Id)] = cs.Pending
						}
						pg.bump(s)
					})
				})
			design.ActionButtonWithIcon("check", autoLbl, design.ButtonPrimary, p).
				Label("channel-backlog-autoclean-btn").Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					u := getChannelUX(ex)
					for _, cs := range backlogged {
						u.dismissedBacklog[string(cs.Id)] = cs.Pending
					}
					cfg := protocol.ConnectorOutboxSettings{AutoDropExcess: true, MaxPending: 50, MaxAgeHours: 24}
					s.CallOp("channels-connector-outbox-settings-save", 5*time.Second, protocol.OpSettingUpdate, protocol.SettingsUpdate{ConnectorOutbox: &cfg}, nil)
					if zh {
						s.NotifyInfo("已开启自动清理", "超过上限的未投递消息将自动丢弃")
					} else {
						s.NotifyInfo("Auto-clean enabled", "Excess undelivered messages will be dropped automatically")
					}
					pg.bump(s)
				})
			design.IconButton("close", dismissTip, false, p).Label("channel-backlog-dismiss-btn").OnClick(func() {
				u := getChannelUX(ex)
				for _, cs := range backlogged {
					u.dismissedBacklog[string(cs.Id)] = cs.Pending
				}
				pg.bump(s)
			})
		})
	})
}

// #062: render pending undo-delete notice rows inside Crons tab so users can undo or flush immediately.
func (pg *Page) renderPendingCronUndoStrip(s *state.App, p design.Palette, ex *channelComposerExtra, channelID string) {
	ux := getChannelUX(ex)
	var pending []protocol.CronView
	for _, tok := range ux.pendingDeleteCrons {
		if !tok.cancelled && tok.cron.Channel == channelID {
			pending = append(pending, tok.cron)
		}
	}
	if len(pending) == 0 {
		return
	}
	slices.SortStableFunc(pending, func(a, b protocol.CronView) int {
		return strings.Compare(a.Id, b.Id)
	})
	zh := isChannelZh(s)
	undoLbl, confirmNowLbl := "撤销", "立即删除"
	if !zh {
		undoLbl, confirmNowLbl = "Undo", "Delete now"
	}
	for _, cr := range pending {
		cur := cr
		msg := fmt.Sprintf("已移除定时任务「%s」，5 秒后永久删除", cur.Name)
		if !zh {
			msg = fmt.Sprintf("Removed %q — permanently deleting in 5s", cur.Name)
		}
		myui.Row().Label("cron-pending-undo-"+cur.Id).Style(
			style.Width(style.Percent(100)), style.Padding(8, 12, 8, 12), style.Gap(8),
			style.Align(style.Center), style.Radius(8), style.Background(p.Side),
			style.BorderWidth(1), style.BorderColor(p.Line),
		).Children(func() {
			design.Icon("undo", 13, p.Muted)
			design.Text(msg, design.RoleMuted, p, style.Grow(1))
			design.ActionButton(undoLbl, design.ButtonSecondary, p).Label("cron-delete-undo-" + cur.Id).OnClick(func() {
				pg.undoPendingCronDelete(s, cur.Id)
			})
			design.ActionButton(confirmNowLbl, design.ButtonDanger, p).Label("cron-delete-confirm-" + cur.Id).OnClick(func() {
				pg.commitPendingCronDelete(s, cur.Id)
			})
		})
	}
}

// #062: single-click cron soft-delete with 5-second Undo Toast preserving full Cron params.
func (pg *Page) softDeleteChannelCron(s *state.App, cur protocol.CronView) {
	if cur.Id == "" {
		return
	}
	ex := pg.getExtra()
	ux := getChannelUX(ex)
	if old, ok := ux.pendingDeleteCrons[cur.Id]; ok && old.cancel != nil {
		old.cancelled = true
		old.cancel()
	}
	token := &pendingUndoCron{cron: cur}
	ux.pendingDeleteCrons[cur.Id] = token
	ex.confirmDeleteCronID = ""
	if s != nil {
		pg.bump(s)
	}

	if c := myui.Current(); c != nil {
		token.cancel = c.After(channelUndoDeleteDelay, func() { pg.commitPendingCronDelete(s, cur.Id) })
	} else {
		pg.commitPendingCronDelete(s, cur.Id)
		return
	}

	title, undoLabel := "已删除定时任务", "撤销"
	if !isChannelZh(s) {
		title, undoLabel = "Scheduled task deleted", "Undo"
	}
	s.NotifyUndo(title, cur.Name, undoLabel, channelUndoDeleteDelay, func() {
		pg.undoPendingCronDelete(s, cur.Id)
	})
}

func (pg *Page) undoPendingCronDelete(s *state.App, cronID string) {
	ux := getChannelUX(pg.getExtra())
	token, ok := ux.pendingDeleteCrons[cronID]
	if !ok || token.cancelled {
		return
	}
	token.cancelled = true
	cancelFn := token.cancel
	delete(ux.pendingDeleteCrons, cronID)
	if cancelFn != nil {
		cancelFn()
	}
	if s != nil {
		pg.bump(s)
	}
}

func (pg *Page) commitPendingCronDelete(s *state.App, cronID string) {
	ux := getChannelUX(pg.getExtra())
	token, ok := ux.pendingDeleteCrons[cronID]
	if !ok || token.cancelled {
		return
	}
	token.cancelled = true
	cancelFn := token.cancel
	delete(ux.pendingDeleteCrons, cronID)
	if cancelFn != nil {
		cancelFn()
	}
	_ = pg.DeleteChannelCron(s, cronID)
}
