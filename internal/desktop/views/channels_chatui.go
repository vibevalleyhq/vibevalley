package views

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/client/rich"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
)

// ChannelPanelKind identifies the active right-hand ChannelPanels drawer tab.
type ChannelPanelKind string

const (
	ChannelPanelNone   ChannelPanelKind = ""
	ChannelPanelThread ChannelPanelKind = "thread"
	ChannelPanelPins   ChannelPanelKind = "pins"
	ChannelPanelSearch ChannelPanelKind = "search"
	ChannelPanelInfo   ChannelPanelKind = "info"
)

// ChannelNameable represents an @mention or #reference autocomplete candidate matching mentions.ts.
type ChannelNameable struct {
	Token       string
	Name        string
	Note        string
	Shown       string
	IssueID     protocol.IssueId
	IssueStatus protocol.IssueStatus
	IsAgent     bool
}

// PickedChannelName pairs a human-readable draft label (@沈括) with its canonical server token (@agent:ext-arch).
type PickedChannelName struct {
	Shown string
	Token string
}

// ChannelTriggerMatch locates an active @ or # autocomplete token before the composer caret.
type ChannelTriggerMatch struct {
	Trigger byte // '@' or '#'
	Start   int
	Query   string
}

// ParseTypedChannelTrigger detects an active @mention or #issue autocomplete token before caret.
func ParseTypedChannelTrigger(text string, caret int) (ChannelTriggerMatch, bool) {
	if caret < 0 || caret > len(text) {
		caret = len(text)
	}
	prefix := text[:caret]
	for i := len(prefix) - 1; i >= 0; i-- {
		ch := prefix[i]
		if ch == ' ' || ch == '\n' || ch == '\t' {
			return ChannelTriggerMatch{}, false
		}
		if ch == '@' || ch == '#' {
			if i > 0 && prefix[i-1] != ' ' && prefix[i-1] != '\n' && prefix[i-1] != '\t' {
				return ChannelTriggerMatch{}, false
			}
			return ChannelTriggerMatch{
				Trigger: ch,
				Start:   i,
				Query:   prefix[i+1:],
			}, true
		}
	}
	return ChannelTriggerMatch{}, false
}

// FilterChannelNameables filters autocomplete candidates by token/name prefix or substring (max 6 rows matching mentions.ts).
func FilterChannelNameables(all []ChannelNameable, query string) []ChannelNameable {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]ChannelNameable, 0, 6)
	for _, item := range all {
		tok := strings.ToLower(strings.TrimLeft(item.Token, "@#"))
		name := strings.ToLower(item.Name)
		if q == "" || strings.Contains(tok, q) || strings.Contains(name, q) {
			out = append(out, item)
			if len(out) >= 6 {
				break
			}
		}
	}
	return out
}

// InsertChannelToken replaces text[start:caret] with token + trailing space matching mentions.ts:insertName.
func InsertChannelToken(text string, caret, start int, token string) (string, int) {
	if start < 0 {
		start = 0
	}
	if start > len(text) {
		start = len(text)
	}
	if caret < start {
		caret = start
	}
	if caret > len(text) {
		caret = len(text)
	}
	next := text[:start] + token + " " + text[caret:]
	return next, start + len(token) + 1
}

// SpellOutChannelMentions rewrites picked human labels (@沈括) to their canonical protocol tokens (@agent:ext-arch).
func SpellOutChannelMentions(text string, picked []PickedChannelName) string {
	out := text
	for _, pk := range picked {
		if pk.Shown == "" || pk.Token == "" || pk.Shown == pk.Token {
			continue
		}
		out = strings.ReplaceAll(out, pk.Shown, pk.Token)
	}
	return out
}

// BuildChannelMentionCandidates collects live @orchestrator, @everyone, active sessions, and known teammates.
func BuildChannelMentionCandidates(sessions []protocol.SessionView) []ChannelNameable {
	out := []ChannelNameable{
		{Token: "@orchestrator", Name: "全能主助手", Note: "频道主助手", Shown: "@全能主助手", IsAgent: true},
	}
	seen := map[string]bool{"orchestrator": true}
	for _, sess := range sessions {
		name := strings.TrimSpace(sess.Name)
		if name == "" {
			name = string(sess.Id)
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, ChannelNameable{
			Token:   "@" + string(sess.Id),
			Name:    name,
			Note:    sess.Runtime,
			Shown:   "@" + name,
			IsAgent: true,
		})
	}
	if len(sessions) > 1 {
		out = append(out, ChannelNameable{Token: "@everyone", Name: "所有人", Note: "通知频道内全部成员", Shown: "@everyone"})
	}
	return out
}

// BuildChannelHashRefCandidates collects #N issues for composer # autocomplete.
func BuildChannelHashRefCandidates(issues []protocol.Issue) []ChannelNameable {
	out := make([]ChannelNameable, 0, len(issues))
	for _, iss := range issues {
		out = append(out, ChannelNameable{
			Token:       fmt.Sprintf("#%d", iss.Number),
			Name:        iss.Title,
			Note:        string(iss.Status),
			IssueID:     iss.Id,
			IssueStatus: iss.Status,
		})
	}
	return out
}

// QuickReactions mirrors apps/mac/ui/features/channel/views/EmojiPicker.tsx:16.
var QuickReactions = []string{"👍", "❤️", "😂", "🎉", "👀", "✅", "🙏", "🤔"} //ward:allow ui-glyph emoji reaction picker

// EmojiGroup groups emojis by category inside EmojiPicker.
type EmojiGroup struct {
	ID    string
	Label string
	Items []string
}

func emojiGroupLabel(id string) string {
	switch id {
	case "faces":
		return locales.ChannelsEmojiGroupFaces()
	case "hands":
		return locales.ChannelsEmojiGroupHands()
	case "work":
		return locales.ChannelsEmojiGroupWork()
	case "celebrate":
		return locales.ChannelsEmojiGroupCelebrate()
	default:
		return id
	}
}

// ChannelEmojiGroups provides categorized emoji groups matching EmojiPicker.tsx.
var ChannelEmojiGroups = []EmojiGroup{
	{ID: "faces", Label: "faces", Items: []string{"😀", "😄", "😅", "😂", "🙂", "😉", "😊", "🥰", "🤔", "😎", "🥳", "🤯"}},
	{ID: "hands", Label: "hands", Items: []string{"👍", "👎", "👏", "🙌", "🤝", "🙏", "👌", "✌️", "💪", "🫡"}},
	{ID: "work", Label: "work", Items: []string{"🚀", "🔥", "⚡", "✨", "🐛", "🔧", "📌", "📝", "✅", "❌", "⚠️", "👀"}}, //ward:allow ui-glyph emoji reaction picker
	{ID: "celebrate", Label: "celebrate", Items: []string{"🎉", "🎊", "🏆", "🥇", "❤️", "💚", "🌟", "💡"}},
}

// FilterChannelEmojis searches emojis by group label or emoji glyph.
func FilterChannelEmojis(query string) []string {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return QuickReactions
	}
	var out []string
	for _, g := range ChannelEmojiGroups {
		if strings.Contains(strings.ToLower(g.ID), q) || strings.Contains(strings.ToLower(g.Label), q) || strings.Contains(strings.ToLower(emojiGroupLabel(g.ID)), q) {
			out = append(out, g.Items...)
			continue
		}
		for _, em := range g.Items {
			if strings.Contains(em, q) {
				out = append(out, em)
			}
		}
	}
	return out
}

// ChannelReactionNextOn mirrors EmojiPicker.tsx:12 — toggles off if selfID already reacted, else on.
func ChannelReactionNextOn(reactions []protocol.Reaction, emoji, selfID string) bool {
	if selfID == "" {
		selfID = "user"
	}
	for _, rx := range reactions {
		if rx.Emoji != emoji {
			continue
		}
		if slices.Contains(rx.By, selfID) {
			return false
		}
	}
	return true
}

// QuickSwitchTarget represents a channel, thread, or DM jump candidate for QuickSwitcher (⌘J).
type QuickSwitchTarget struct {
	Kind    string // "channel" | "thread" | "direct" | "profile"
	ID      string
	Label   string
	Detail  string
	Unread  int64
	AgentID string
}

// FilterQuickSwitchTargets fuzzy-matches channels, threads, DMs, and local teammate profiles for QuickSwitcher (⌘J).
func FilterQuickSwitchTargets(channels []protocol.Channel, sessions []protocol.SessionView, query string) []QuickSwitchTarget {
	return FilterQuickSwitchTargetsRanked(channels, sessions, query, nil)
}

// FilterQuickSwitchTargetsRanked matches by substring or Hanyu Pinyin (initials & full)
// and sorts by Unread > Recently Visited > Alphabetical (#044).
func FilterQuickSwitchTargetsRanked(channels []protocol.Channel, sessions []protocol.SessionView, query string, recentIDs []string) []QuickSwitchTarget {
	q := strings.TrimSpace(query)
	qLow := strings.ToLower(q)
	recentRank := make(map[string]int, len(recentIDs))
	for i, id := range recentIDs {
		if _, ok := recentRank[id]; !ok {
			recentRank[id] = i
		}
	}
	matchAny := func(vals ...string) bool {
		if q == "" {
			return true
		}
		for _, v := range vals {
			if v != "" && (strings.Contains(strings.ToLower(v), qLow) || rich.MatchPinyin(v, q)) {
				return true
			}
		}
		return false
	}

	var out []QuickSwitchTarget
	seen := make(map[string]bool)
	for _, ch := range channels {
		if ch.Archived != nil {
			continue
		}
		name := channelDisplayName(ch)
		kind := "channel"
		if ch.Type == protocol.ChannelTypeDirect {
			kind = "direct"
		} else if ch.Type == protocol.ChannelTypeThread {
			kind = "thread"
		}
		if !matchAny(name, ch.Description, ch.Id) {
			continue
		}
		var unread int64
		if ch.Unread != nil {
			unread = *ch.Unread
		}
		out = append(out, QuickSwitchTarget{Kind: kind, ID: ch.Id, Label: name, Detail: ch.Description, Unread: unread})
		seen[strings.ToLower(name)] = true
	}

	for _, sess := range sessions {
		name := strings.TrimSpace(sess.Name)
		if name == "" {
			name = string(sess.Id)
		}
		if seen[strings.ToLower(name)] || !matchAny(name, sess.Runtime, string(sess.Id)) {
			continue
		}
		out = append(out, QuickSwitchTarget{Kind: "profile", ID: string(sess.Id), Label: name, Detail: sess.Runtime, AgentID: string(sess.Id)})
	}

	slices.SortStableFunc(out, func(a, b QuickSwitchTarget) int {
		aU, bU := a.Unread > 0, b.Unread > 0
		if aU != bU {
			if aU {
				return -1
			}
			return 1
		}
		if aU && bU && a.Unread != b.Unread {
			if a.Unread > b.Unread {
				return -1
			}
			return 1
		}
		aR, aHas := recentRank[a.ID]
		bR, bHas := recentRank[b.ID]
		if aHas != bHas {
			if aHas {
				return -1
			}
			return 1
		}
		if aHas && bHas && aR != bR {
			if aR < bR {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Label), strings.ToLower(b.Label))
	})
	return out
}

// ChannelPresenceEntry represents a live working/typing participant in the channel presence strip.
type ChannelPresenceEntry struct {
	Name   string
	Status string
	Active bool
}

// FilterSessionsForChannel returns only sessions bound to channelID.
func FilterSessionsForChannel(sessions []protocol.SessionView, channelID string) []protocol.SessionView {
	if channelID == "" {
		return nil
	}
	var out []protocol.SessionView
	for _, sess := range sessions {
		if cid, ok := sess.ChannelId(); ok && cid == channelID {
			out = append(out, sess)
		}
	}
	return out
}

// ActiveChannelPresences derives live typing/working indicators from active sessions (matching presence.tsx).
func ActiveChannelPresences(sessions []protocol.SessionView) []ChannelPresenceEntry {
	var out []ChannelPresenceEntry
	for _, sess := range sessions {
		if sess.Phase.Tag == protocol.PhaseKindWorking || sess.Phase.Tag == protocol.PhaseKindFailed {
			status := "正在输入 / 执行中..."
			if sess.Phase.Tag == protocol.PhaseKindFailed {
				status = "需要人工处理..."
			}
			out = append(out, ChannelPresenceEntry{
				Name:   sess.Name,
				Status: status,
				Active: sess.Phase.Tag == protocol.PhaseKindWorking,
			})
		}
	}
	return out
}

// OpenQuickSwitcher opens or toggles the ⌘J QuickSwitcher modal on /channels.
func (w *Workbench) OpenQuickSwitcher(s *shell.Shell, open bool) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ex.quickSwitcherOpen = open
	if open {
		ex.quickSwitchQuery.Set("")
		ex.quickSwitchIdx = 0
	}
	channelExtraMu.Unlock()
	if ex.quickSwitcherOpenSig != nil {
		ex.quickSwitcherOpenSig.Set(open)
	}
	if s != nil && s.Env != nil && s.Env.Layers != nil {
		if open {
			if !s.Env.Layers.Contains("channel-quick-switcher-layer") {
				s.Env.Layers.Push(components.LayerEntry{
					ID:             "channel-quick-switcher-layer",
					Kind:           components.LayerPopover,
					CloseOnEscape:  true,
					CloseOnOutside: true,
					OnDismiss: func() {
						w.OpenQuickSwitcher(s, false)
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
func (w *Workbench) OpenChannelPanel(s *shell.Shell, kind ChannelPanelKind, threadRoot *protocol.ChatMessage) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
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
	channelExtraMu.Unlock()
	if ux.rightPanelOpenSig != nil {
		ux.rightPanelOpenSig.Set(openNow)
	}
	if s != nil {
		s.Bump()
	}
}

// OpenEmojiPicker opens the EmojiPicker popover anchored to a message (or composer when msgID == "").
func (w *Workbench) OpenEmojiPicker(s *shell.Shell, msgID protocol.MessageId) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if ex.emojiPickerOpen && ex.emojiPickerMsgID == msgID {
		ex.emojiPickerOpen = false
	} else {
		ex.emojiPickerOpen = true
		ex.emojiPickerMsgID = msgID
		ex.emojiSearchQuery.Set("")
	}
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

var channelInlineRefRe = regexp.MustCompile(`(#[0-9]+|@[a-zA-Z0-9_\-\p{Han}]+)`)

// renderChannelMessageInlineTokens renders inline code pills, clickable #N IssueChips, and @agent mention pills.
func (w *Workbench) renderChannelMessageInlineTokens(s *shell.Shell, p components.Palette, line string) {
	if strings.Contains(line, "`") || !channelInlineRefRe.MatchString(line) {
		renderChannelRichBody(s, p, "", line)
		return
	}

	// Highlight clickable #N IssueChips and @agent mention pills while keeping resting typography crisp.
	matches := channelInlineRefRe.FindAllStringIndex(line, -1)
	if len(matches) == 0 {
		renderChannelRichBody(s, p, "", line)
		return
	}
	board := s.Bridge.Board()
	myui.Row().Style(style.Align(style.Center), style.Wrap(true), style.Gap(3)).Children(func() {
		cursor := 0
		for _, loc := range matches {
			if loc[0] > cursor {
				seg := strings.TrimSpace(line[cursor:loc[0]])
				if seg != "" {
					myui.Text(seg).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(14),
						style.LineHeight(1.57),
						style.TextColor(p.Ink),
					).Selectable()
				}
			}
			tok := line[loc[0]:loc[1]]
			if rawNum, ok := strings.CutPrefix(tok, "#"); ok {
				num, _ := strconv.ParseInt(rawNum, 10, 64)
				var matchedID protocol.IssueId
				if board != nil {
					for _, iss := range board.Issues {
						if iss.Number == num {
							matchedID = iss.Id
							break
						}
					}
				}
				issueTarget := matchedID
				myui.ButtonBase().
					Label("channel-issue-chip-"+tok).
					Style(
						style.Direction(style.Horizontal),
						style.PaddingX(5),
						style.PaddingY(1),
						style.Align(style.Center),
						style.Radius(4),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if issueTarget != "" {
							w.mu.Lock()
							w.SelectedIssueID = issueTarget
							w.mu.Unlock()
						}
						s.Navigate(string(shell.RouteBoard))
					}).
					Children(func() {
						myui.Text(tok).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(p.Accent),
							style.SingleLine(true),
						)
					})
			} else {
				myui.Box().
					Style(
						style.PaddingX(5),
						style.PaddingY(1),
						style.Radius(4),
						style.Background(p.InfoSoft),
					).
					Children(func() {
						myui.Text(tok).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(500),
							style.TextColor(p.InfoInk),
							style.SingleLine(true),
						)
					})
			}
			cursor = loc[1]
		}
		if cursor < len(line) {
			tail := strings.TrimSpace(line[cursor:])
			if tail != "" {
				myui.Text(tail).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(14),
					style.LineHeight(1.57),
					style.TextColor(p.Ink),
				).Selectable()
			}
		}
	})
}

// RenderShikiCodeCard renders a kit/shiki syntax-highlighted fenced code block with wrap toggle and copy button.
func RenderShikiCodeCard(s *shell.Shell, p components.Palette, w *Workbench, blockKey, lang, code string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	wrapped := ex.codeWrapMap[blockKey]
	channelExtraMu.Unlock()

	codeLines := strings.Split(code, "\n")
	langLabel := lang
	if langLabel == "" {
		langLabel = "text"
	}
	shikiLines := widgets.ShikiHighlight(langLabel, code, p.Dark)

	myui.Column().
		Label("channel-shiki-code-"+blockKey).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().Style(
				style.Width(style.Percent(100)),
				style.Height(30),
				style.PaddingX(12),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Textf("%s · %d %s", langLabel, len(codeLines), locales.ChannelsLines()).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					wrapLbl := locales.ChannelsWrap()
					if wrapped {
						wrapLbl = locales.ChannelsWrapped()
					}
					myui.ButtonBase().Label("code-wrap-" + blockKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						channelExtraMu.Lock()
						ex.codeWrapMap[blockKey] = !ex.codeWrapMap[blockKey]
						channelExtraMu.Unlock()
						s.Bump()
					}).Children(func() {
						myui.Text(wrapLbl).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					})
					myui.ButtonBase().Label("code-copy-" + blockKey).Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						platform.ClipboardWrite(code)
						if s.Toasts != nil {
							s.Toasts.Push(time.Now(), locales.ChannelsCopiedCode(), fmt.Sprintf("%s (%d 行)", langLabel, len(codeLines)), components.TagToneOk, 1800*time.Millisecond)
						}
						s.Bump()
					}).Children(func() {
						components.Icon("copy", 12, p.Muted)
					})
				})
			})
			myui.Column().Style(style.Width(style.Percent(100)), style.Padding(10, 12, 10, 12), style.Gap(3)).Children(func() {
				if len(shikiLines) > 0 {
					for _, sl := range shikiLines {
						spans := make([]myui.Span, 0, len(sl.Tokens))
						for _, tok := range sl.Tokens {
							spans = append(spans, myui.Span{
								Text: tok.Text,
								Style: style.Of(
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(12.5),
									style.TextColor(tok.Color),
								),
							})
						}
						if len(spans) == 0 {
							myui.Box().Style(style.Height(14))
						} else {
							myui.RichText(func() { myui.Spans(spans) })
						}
					}
				} else {
					for _, cl := range codeLines {
						myui.Text(cl).Style(
							style.Font(components.DefaultTypography.Mono),
							style.FontSize(12.5),
							style.LineHeight(1.55),
							style.TextColor(p.Ink),
						)
					}
				}
			})
		})
}

// RenderEmojiPicker renders the interactive EmojiPicker popover (quick reactions + search + categorized groups).
func (w *Workbench) RenderEmojiPicker(s *shell.Shell, p components.Palette) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	targetMsgID := ex.emojiPickerMsgID
	channelExtraMu.Unlock()

	myui.Column().
		Label("channel-emoji-picker").
		Style(
			style.Position(style.Absolute),
			style.Right(24),
			style.Bottom(104),
			style.Width(312),
			style.Padding(12),
			style.Gap(8),
			style.Radius(12),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.ChannelsEmojiPicker()).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				components.IconButton("close", locales.ChannelsCloseEmojipicker(), false, p).Label("emoji-picker-close").OnClick(func() {
					channelExtraMu.Lock()
					ex.emojiPickerOpen = false
					channelExtraMu.Unlock()
					s.Bump()
				})
			})
			inp := myui.TextInput(ex.emojiSearchQuery)
			inp.Placeholder(locales.ChannelsSearchEmojiGroups())
			inp.Style(style.Width(style.Percent(100)), style.Height(26), style.FontSize(12))
			inp.Label("emoji-picker-search")

			// Category quick-filter tabs so all 42 emojis are discoverable without typing
			myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
				allLabel := "Quick"
				if s != nil && s.Locale == protocol.LocaleZh {
					allLabel = "常用"
				}
				myui.ButtonBase().Label("emoji-cat-quick").Style(
					style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(components.DefaultRadii.SM),
					style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
				).OnClick(func() { ex.emojiSearchQuery.Set("") }).Children(func() {
					myui.Text(allLabel).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
				})
				for _, grp := range ChannelEmojiGroups {
					g := grp
					myui.ButtonBase().Label("emoji-cat-"+g.ID).Style(
						style.Height(20), style.PaddingX(6), style.Align(style.Center), style.Radius(components.DefaultRadii.SM),
						style.Background(p.Side), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
					).OnClick(func() { ex.emojiSearchQuery.Set(g.ID) }).Children(func() {
						myui.Text(emojiGroupLabel(g.ID)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
					})
				}
			})

			myui.Dynamic(func() {
				pickedEmojis := FilterChannelEmojis(ex.emojiSearchQuery.Get())
				myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					for idx, em := range pickedEmojis {
						emoji := em
						myui.ButtonBase().
							Label(fmt.Sprintf("emoji-pick-%d", idx)).
							Style(
								style.Width(30),
								style.Height(30),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Radius(6),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								channelExtraMu.Lock()
								ex.emojiPickerOpen = false
								channelExtraMu.Unlock()
								if targetMsgID != "" {
									_ = w.ToggleMessageReaction(s, targetMsgID, emoji, true)
								} else if w.ChannelDraft != nil {
									w.ChannelDraft.Set(w.ChannelDraft.Get() + emoji)
									s.Bump()
								}
							}).
							Children(func() {
								myui.Text(emoji).Style(style.FontSize(16))
							})
					}
				})
			})
		})
}

// RenderQuickSwitcher renders the ⌘J QuickSwitcher fuzzy channel/thread/DM jump modal.
func (w *Workbench) RenderQuickSwitcher(s *shell.Shell, p components.Palette, channels []protocol.Channel, sessions []protocol.SessionView) {
	ex := getChannelExtra(w)
	resolveTargets := func() ([]protocol.Channel, []protocol.SessionView) {
		if channels != nil || sessions != nil {
			return channels, sessions
		}
		snap := w.snapshotChannelView(s)
		return snap.Channels, snap.Sessions
	}

	pickTarget := func(cur QuickSwitchTarget) {
		w.OpenQuickSwitcher(s, false)
		if cur.Kind == "profile" {
			_ = w.OpenDirectChannel(s, cur.AgentID)
		} else {
			w.switchSelectedChannel(s, cur.ID)
		}
	}
	recentIDs := func() []string {
		channelExtraMu.Lock()
		defer channelExtraMu.Unlock()
		return append([]string(nil), getChannelUXLocked(ex).recentChannels...)
	}

	components.Dialog(ex.quickSwitcherOpenSig, components.DialogOptions{
		ID:         "channel-quick-switcher",
		Title:      locales.ChannelsQuickSwitcherJ(),
		CloseLabel: locales.CommonClose(),
		Width:      440,
		OnClose: func() {
			w.OpenQuickSwitcher(s, false)
		},
		Body: func() {
			myui.Column().
				Label("channel-quick-switcher").
				Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).
				Children(func() {
					inp := myui.TextInput(ex.quickSwitchQuery)
					inp.Placeholder(locales.ChannelsTypeAChannelThread())
					inp.AutoFocus()
					inp.OnTextKey(func(ev myui.TextKey) bool {
						chs, sess := resolveTargets()
						targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Peek(), recentIDs())
						limit := min(len(targets), 10)
						switch ev.Key {
						case myui.KeyEscape:
							w.OpenQuickSwitcher(s, false)
							return true
						case myui.KeyDown:
							if limit > 0 {
								channelExtraMu.Lock()
								ex.quickSwitchIdx = (ex.quickSwitchIdx + 1) % limit
								channelExtraMu.Unlock()
								s.Bump()
							}
							return true
						case myui.KeyUp:
							if limit > 0 {
								channelExtraMu.Lock()
								ex.quickSwitchIdx = (ex.quickSwitchIdx - 1 + limit) % limit
								channelExtraMu.Unlock()
								s.Bump()
							}
							return true
						case myui.KeyEnter:
							if limit > 0 {
								channelExtraMu.Lock()
								idx := ex.quickSwitchIdx % limit
								ex.quickSwitchIdx = 0
								channelExtraMu.Unlock()
								pickTarget(targets[idx])
								return true
							}
						}
						return false
					})
					inp.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(components.DefaultTypography.SizeSM.Size))
					inp.Label("switcher-input")

					myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.MaxHeight(260), style.Overflow(style.Scroll)).Children(func() {
						myui.Dynamic(func() {
							if s != nil && s.Rev != nil {
								_ = s.Rev.Get()
							}
							chs, sess := resolveTargets()
							recents := recentIDs()
							targets := FilterQuickSwitchTargetsRanked(chs, sess, ex.quickSwitchQuery.Get(), recents)
							if len(targets) == 0 {
								myui.Text(locales.ChannelsNoMatchingChannelsOr()).Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.SizeXS.Size), style.TextColor(p.Faint))
								return
							}
							recentSet := make(map[string]bool, len(recents))
							for _, id := range recents {
								recentSet[id] = true
							}
							recentBadge := "最近"
							if !isChannelZh(s) {
								recentBadge = "Recent"
							}
							limit := min(len(targets), 10)
							channelExtraMu.Lock()
							activeIdx := ex.quickSwitchIdx % limit
							channelExtraMu.Unlock()
							for i := range limit {
								cur := targets[i]
								prefix := "#"
								if cur.Kind == "direct" || cur.Kind == "profile" {
									prefix = "@"
								}
								rowBg := style.Transparent
								if i == activeIdx {
									rowBg = p.Selected
								}
								myui.ButtonBase().
									Label("switcher-item-"+cur.Kind+"-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.MinWidth(0),
										style.Padding(7, 10, 7, 10),
										style.Gap(8),
										style.Align(style.Center),
										style.Justify(style.SpaceBetween),
										style.Radius(components.DefaultRadii.SM),
										style.Background(rowBg),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										pickTarget(cur)
									}).
									Children(func() {
										myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
											myui.Text(prefix+cur.Label).Style(
												style.NoShrink(true),
												style.Font(components.DefaultTypography.Sans), style.FontSize(components.DefaultTypography.SizeSM.Size), style.FontWeight(500), style.TextColor(p.Ink))
											if cur.Detail != "" {
												components.EllipsisText(cur.Detail,
													style.Grow(1), style.MinWidth(0),
													style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
											}
										})
										if cur.Unread > 0 {
											greenUnreadPill(int(cur.Unread), p)
										} else if recentSet[cur.ID] {
											components.Tag(recentBadge, components.TagToneNeutral, p)
										}
									})
							}
						})
					})
				})
		},
	}, p)
}

// RenderChannelPanels renders the toggleable Right Drawer (Thread / Pins / Search / Channel Info & Settings).
func (w *Workbench) RenderChannelPanels(
	s *shell.Shell,
	p components.Palette,
	activeCh *protocol.Channel,
	activeID string,
	chanMsgs []protocol.ChatMessage,
) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	kind := ex.rightPanel
	threadRoot := ex.threadRootMsg
	threadKey := activeID
	if threadRoot != nil && threadRoot.Id != "" {
		threadKey = string(threadRoot.Id)
	}
	threadReplies := append([]LocalChatMessage(nil), ex.threadReplies[threadKey]...)
	searchHits := append([]protocol.ChatMessage(nil), ex.searchResults...)
	pinnedList := append([]protocol.ChatMessage(nil), ex.pinnedMessages...)
	previewDelInfo := ex.previewDeleteInfo
	statusNotice := ex.statusNotice
	channelExtraMu.Unlock()

	if kind == ChannelPanelNone {
		return
	}

	title := locales.ChannelsChannelInfo()
	switch kind {
	case ChannelPanelThread:
		title = locales.ChannelsThreadReplies()
	case ChannelPanelPins:
		title = locales.ChannelsPinnedMessages()
	case ChannelPanelSearch:
		title = locales.ChannelsSearchMessages()
	}

	myui.Column().
		Label("channel-right-panel-"+string(kind)).
		Style(
			style.Width(320),
			style.MinWidth(280),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Drawer 44px header + panel switcher pills
			myui.Row().Style(
				style.Height(44),
				style.PaddingX(14),
				style.Align(style.Center),
				style.Justify(style.SpaceBetween),
				style.BorderWidth(0, 0, 1, 0),
				style.BorderColor(p.Line),
				style.NoShrink(true),
			).Children(func() {
				myui.Text(title).Style(
					style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				components.IconButton("close", locales.ChannelsClosePanel(), false, p).Label("channel-panel-close").OnClick(func() {
					w.OpenChannelPanel(s, ChannelPanelNone, nil)
				})
			})

			myui.Column().Style(style.Grow(1), style.Padding(12), style.Gap(10), style.Overflow(style.Scroll)).Children(func() {
				switch kind {
				case ChannelPanelThread:
					if threadRoot != nil {
						myui.Column().Style(style.Padding(10), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(threadRoot.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(threadRoot.Text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.LineHeight(1.45), style.TextColor(p.Ink))
						})
					}
					for _, rep := range threadReplies {
						myui.Column().Style(style.Padding(8), style.Gap(2), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(rep.Author).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
							myui.Text(rep.Body).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.TextColor(p.Ink))
						})
					}
					sendThreadReply := func() {
						body := strings.TrimSpace(ex.threadReplyDraft.Get())
						if body == "" {
							return
						}
						channelExtraMu.Lock()
						ex.threadReplies[threadKey] = append(ex.threadReplies[threadKey], LocalChatMessage{Author: locales.CommonYou(), Body: body})
						ex.threadReplyDraft.Set("")
						channelExtraMu.Unlock()
						if threadRoot != nil {
							_ = w.CreateMessageThread(s, threadRoot.Id)
							w.SendChannelMessage(s, string(threadRoot.Id), body, "")
						} else {
							w.SendChannelMessage(s, activeID, body, "")
						}
					}
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						tIn := components.TextField(ex.threadReplyDraft, locales.ChannelsReplyInThread2(), p)
						tIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						tIn.Label("channel-thread-reply-input")
						tIn.OnSubmit(sendThreadReply)
						components.ActionButton(locales.ChannelsReply(), components.ButtonPrimary, p).Label("channel-thread-reply-send").OnClick(sendThreadReply)
					})

				case ChannelPanelPins:
					components.ActionButton(locales.ChannelsRefreshPins(), components.ButtonSecondary, p).Label("channel-pins-refresh").OnClick(func() {
						_ = w.LoadChannelPins(s, activeID)
					})
					shownPins := pinnedList
					if len(shownPins) == 0 {
						for _, m := range chanMsgs {
							if m.Pinned != nil && *m.Pinned > 0 {
								shownPins = append(shownPins, m)
							}
						}
					}
					if len(shownPins) == 0 {
						w.renderChannelPinsEmptyState(s, p)
					}
					for _, pm := range shownPins {
						cur := pm
						myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(10), style.Gap(6), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
								myui.Text(cur.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
								components.ActionButton(locales.ChannelsUnpin(), components.ButtonGhost, p).Label("panel-unpin-" + string(cur.Id)).OnClick(func() {
									_ = w.SetMessagePinned(s, cur.Id, false)
								})
							})
							components.EllipsisText(cur.Text, style.Width(style.Percent(100)), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
						})
					}

				case ChannelPanelSearch:
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						sIn := myui.TextInput(ex.searchQuery)
						sIn.Placeholder(locales.ChannelsSearchMessages2())
						sIn.Style(style.Grow(1), style.Height(28), style.FontSize(12))
						sIn.Label("channel-search-panel-input")
						sIn.OnSubmit(func() { _ = w.SearchChannelMessages(s, activeID, ex.searchQuery.Get()) })
						components.ActionButton(locales.ChannelsSearch(), components.ButtonPrimary, p).Label("channel-search-panel-submit").OnClick(func() {
							_ = w.SearchChannelMessages(s, activeID, ex.searchQuery.Get())
						})
					})
					myui.Dynamic(func() {
						rawQ := ex.searchQuery.Get()
						hits := searchHits
						if len(hits) == 0 {
							q := strings.ToLower(strings.TrimSpace(rawQ))
							if q != "" {
								for _, m := range chanMsgs {
									if strings.Contains(strings.ToLower(m.Text), q) || strings.Contains(strings.ToLower(m.Name), q) {
										hits = append(hits, m)
									}
								}
							}
						}
						if len(hits) == 0 {
							w.renderChannelSearchEmptyState(s, p, ex, rawQ, chanMsgs)
							return
						}
						for _, hit := range hits {
							cur := hit
							myui.ButtonBase().
								Label("search-jump-"+string(cur.Id)).
								Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.MinWidth(0), style.Padding(8), style.Gap(4), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
								OnClick(func() {
									channelExtraMu.Lock()
									ex.activeMsgID = cur.Id
									ex.editMsgDraft.Set(cur.Text)
									channelExtraMu.Unlock()
									s.Bump()
								}).
								Children(func() {
									myui.Text(cur.Name).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
									components.EllipsisText(cur.Text, style.Width(style.Percent(100)), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
								})
						}
					})

				default: // ChannelPanelInfo
					archived := activeCh != nil && activeCh.Archived != nil
					nIn := myui.TextInput(ex.editChName)
					nIn.Placeholder(locales.ChannelsChannelName2())
					nIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					dIn := myui.TextInput(ex.editChDesc)
					dIn.Placeholder(locales.ChannelsDescription())
					dIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
					components.ActionButton(locales.ChannelsSaveSettings(), components.ButtonPrimary, p).Label("channel-panel-save").OnClick(func() {
						_ = w.UpdateChannel(s, activeID, ex.editChName.Get(), ex.editChDesc.Get())
					})
					myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						components.ActionButton(locales.ChannelsAll(), components.ButtonSecondary, p).Label("panel-notify-all").OnClick(func() {
							_ = w.SetChannelNotify(s, activeID, protocol.NotifyAll)
						})
						components.ActionButton(locales.ChannelsMentions(), components.ButtonSecondary, p).Label("panel-notify-mentions").OnClick(func() {
							_ = w.SetChannelNotify(s, activeID, protocol.NotifyMentions)
						})
						components.ActionButton(locales.CommonMute(), components.ButtonSecondary, p).Label("panel-notify-none").OnClick(func() {
							_ = w.SetChannelNotify(s, activeID, protocol.NotifyNone)
						})
					})
					myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
						archLbl := locales.ChannelsArchive2()
						if archived {
							archLbl = locales.ChannelsUnarchive()
						}
						components.ActionButton(archLbl, components.ButtonGhost, p).Label("panel-archive-toggle").OnClick(func() {
							_ = w.SetChannelArchived(s, activeID, !archived)
						})
						components.ActionButton(locales.ChannelsPreviewDelete(), components.ButtonGhost, p).Label("panel-delete-preview").OnClick(func() {
							_ = w.PreviewDeleteChannel(s, activeID)
						})
						if previewDelInfo != "" {
							components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).Label("panel-delete-confirm").OnClick(func() {
								_ = w.DeleteChannel(s, activeID)
							})
						}
					})
					if previewDelInfo != "" {
						myui.Text(previewDelInfo).Style(style.FontSize(11.5), style.TextColor(p.Berry))
					}
				}
				if statusNotice != "" {
					myui.Text(statusNotice).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.TextColor(p.Accent))
				}
			})
		})
}

func (w *Workbench) channelAutocompleteCandidates(s *shell.Shell, match ChannelTriggerMatch) []ChannelNameable {
	if match.Trigger == '@' {
		var sessions []protocol.SessionView
		if s != nil && s.Bridge != nil {
			if ss := s.Bridge.Sessions(); ss != nil {
				sessions = ss.Sessions
			}
		}
		return FilterChannelNameables(BuildChannelMentionCandidates(sessions), match.Query)
	}
	var issues []protocol.Issue
	if s != nil && s.Bridge != nil {
		if b := s.Bridge.Board(); b != nil {
			issues = b.Issues
		}
	}
	return FilterChannelNameables(BuildChannelHashRefCandidates(issues), match.Query)
}

func (w *Workbench) applyChannelAutocompleteCandidate(s *shell.Shell, draft string, caret, matchStart int, cur ChannelNameable) {
	insertTok := cur.Token
	if cur.Shown != "" {
		insertTok = cur.Shown
	}
	nextText, nextCaret := InsertChannelToken(draft, caret, matchStart, insertTok)
	if w.ChannelDraft != nil {
		w.ChannelDraft.Set(nextText)
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ex.autocompleteIdx = 0
	ex.autocompleteDismissed = ""
	ex.composerCaret = nextCaret
	if cur.Shown != "" && cur.Shown != cur.Token {
		ex.pickedNames = append(ex.pickedNames, PickedChannelName{Shown: cur.Shown, Token: cur.Token})
	}
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// RenderComposerAutocomplete renders @mention or #issue autocomplete menu above the channel composer when triggered.
func (w *Workbench) RenderComposerAutocomplete(s *shell.Shell, p components.Palette) {
	if w.ChannelDraft == nil {
		return
	}
	ex := getChannelExtra(w)
	myui.Dynamic(func() {
		if s != nil && s.Rev != nil {
			_ = s.Rev.Get()
		}
		draft := w.ChannelDraft.Get()
		channelExtraMu.Lock()
		savedCaret := ex.composerCaret
		dismissed := ex.autocompleteDismissed
		acIdx := ex.autocompleteIdx
		channelExtraMu.Unlock()
		if dismissed != "" && dismissed == draft {
			return
		}
		caret := len(draft)
		if savedCaret > 0 && savedCaret <= len(draft) {
			caret = savedCaret
		}
		match, ok := ParseTypedChannelTrigger(draft, caret)
		if !ok {
			return
		}
		cands := w.channelAutocompleteCandidates(s, match)
		if len(cands) == 0 {
			return
		}
		activeIdx := acIdx % len(cands)

		myui.Column().
			Label("channel-composer-autocomplete").
			Style(
				style.Width(style.Percent(100)),
				style.MaxWidth(768),
				style.Padding(6),
				style.Gap(2),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
			).
			Children(func() {
				for i, cand := range cands {
					cur := cand
					insertTok := cur.Token
					if cur.Shown != "" {
						insertTok = cur.Shown
					}
					rowBg := style.Transparent
					if i == activeIdx {
						rowBg = p.Selected
					}
					myui.ButtonBase().
						Label(fmt.Sprintf("composer-ac-%d", i)).
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Padding(5, 8, 5, 8),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(components.DefaultRadii.SM),
							style.Background(rowBg),
							style.Hover(style.Background(p.Hover)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							w.applyChannelAutocompleteCandidate(s, draft, caret, match.Start, cur)
						}).
						Children(func() {
							myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
								myui.Text(insertTok).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								components.EllipsisText(cur.Name, style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
							})
							if cur.Note != "" {
								myui.Text(cur.Note).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
							}
						})
				}
			})
	})
}

// RenderChannelPresenceStrip renders the live typing / agent-working presence bar above the composer.
func RenderChannelPresenceStrip(p components.Palette, sessions []protocol.SessionView) {
	presences := ActiveChannelPresences(sessions)
	if len(presences) == 0 {
		return
	}
	myui.Row().
		Label("channel-presence-strip").
		Style(style.Width(style.Percent(100)), style.MaxWidth(768), style.PaddingBottom(4), style.Gap(8), style.Align(style.Center)).
		Children(func() {
			for _, pr := range presences {
				dot := p.Leaf
				if !pr.Active {
					dot = p.Wheat
				}
				components.StatusDot(6, dot)
				myui.Text(pr.Name+" "+pr.Status).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
			}
		})
}

// ChannelReactionPartition separates automated agent/session 👀 acks from human emoji reactions (MessageParts.tsx:363).
type ChannelReactionPartition struct {
	HandedBy []string
	Emojis   []protocol.Reaction
}

func isChannelHumanParticipant(id string) bool {
	low := strings.ToLower(strings.TrimSpace(id))
	return low == "user" || low == "human" || low == "owner" || low == "local" || low == "you" || low == "你"
}

// PartitionChannelReactions splits automated agent 👀 receipts into HandedBy while preserving human reactions.
func PartitionChannelReactions(reactions []protocol.Reaction) ChannelReactionPartition {
	var out ChannelReactionPartition
	for _, r := range reactions {
		if r.Emoji == "👀" {
			var humans []string
			for _, by := range r.By {
				if isChannelHumanParticipant(by) {
					humans = append(humans, by)
				} else {
					out.HandedBy = append(out.HandedBy, by)
				}
			}
			if len(humans) > 0 {
				out.Emojis = append(out.Emojis, protocol.Reaction{Emoji: r.Emoji, By: humans})
			}
			continue
		}
		if len(r.By) > 0 {
			out.Emojis = append(out.Emojis, r)
		}
	}
	return out
}

// SetChannelReplyingMessage attaches or clears a quote-reply target above the channel composer.
func (w *Workbench) SetChannelReplyingMessage(s *shell.Shell, msg *protocol.ChatMessage) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	if msg == nil {
		ex.replyingMsg = nil
	} else {
		cp := *msg
		ex.replyingMsg = &cp
	}
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}
}

// RenderChannelReplyingBanner renders the quote-reply strip above the composer card matching Composer.tsx:471-491.
func (w *Workbench) RenderChannelReplyingBanner(s *shell.Shell, p components.Palette) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	rep := ex.replyingMsg
	channelExtraMu.Unlock()
	if rep == nil {
		return
	}
	who := rep.Name
	if who == "" {
		who = locales.ChannelsMember()
	}
	myui.Row().
		Label("channel-replying-banner").
		Style(
			style.Width(style.Percent(100)),
			style.MaxWidth(768),
			style.MinWidth(0),
			style.MarginBottom(6),
			style.Padding(5, 8, 5, 10),
			style.Gap(8),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			components.Icon("reply", 12, p.Muted)
			components.EllipsisText(fmt.Sprintf("%s %s：%s", locales.ChannelsReplyingTo(), who, rep.Text),
				style.Grow(1),
				style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)
			myui.ButtonBase().
				Label("channel-cancel-reply").
				Tooltip(locales.ChannelsCancelReply()).
				Style(
					style.Width(20),
					style.Height(20),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(4),
					style.Hover(style.Background(p.Hover)),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() {
					w.SetChannelReplyingMessage(s, nil)
				}).
				Children(func() {
					components.Icon("close", 11, p.Muted)
				})
		})
}

// RenderChannelEditBox renders the inline message editor matching MessageParts.tsx:708-782.
func (w *Workbench) RenderChannelEditBox(s *shell.Shell, p components.Palette, msg channelMsgView) {
	ex := getChannelExtra(w)
	myui.Column().
		Label("channel-msg-edit-box-"+string(msg.ID)).
		Style(style.Width(style.Percent(100)), style.Gap(6), style.PaddingTop(2)).
		Children(func() {
			saveEdit := func() {
				_ = w.UpdateChannelMessage(s, msg.ID, ex.editMsgDraft.Get())
				channelExtraMu.Lock()
				ex.editingMsgID = ""
				channelExtraMu.Unlock()
				bumpChannelUI(s, ex)
			}
			cancelEdit := func() {
				channelExtraMu.Lock()
				ex.editingMsgID = ""
				channelExtraMu.Unlock()
				bumpChannelUI(s, ex)
			}
			myui.Box().Style(
				style.Width(style.Percent(100)),
				style.Padding(6, 10, 6, 10),
				style.Radius(components.DefaultRadii.MD),
				style.Background(p.Page),
				style.BorderWidth(1),
				style.BorderColor(p.Focus),
			).Children(func() {
				eIn := myui.TextInputBase(ex.editMsgDraft)
				eIn.OnSubmit(saveEdit)
				eIn.OnKey(func(ev myui.KeyEvent) bool {
					if ev.Key == myui.KeyEscape {
						cancelEdit()
						return true
					}
					return false
				})
				eIn.Style(
					style.Width(style.Percent(100)),
					style.Height(26),
					style.Padding(0),
					style.Background(style.Transparent),
					style.BorderWidth(0),
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13.5),
					style.TextColor(p.Ink),
				)
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Text(locales.ChannelsEnterToSaveEsc()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
					style.SingleLine(true),
				)
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("msg-edit-cancel-" + string(msg.ID)).OnClick(cancelEdit)
					components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("msg-edit-save-" + string(msg.ID)).OnClick(saveEdit)
				})
			})
		})
}

func floatingToolbarIconBtn(label, tooltip, icon string, iconSize float32, color, hoverColor style.Color, onClick func()) {
	myui.ButtonBase().
		Label(label).
		Tooltip(tooltip).
		Style(
			style.Width(28),
			style.Height(28),
			style.NoShrink(true),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(5),
			style.Hover(style.Background(hoverColor)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			components.Icon(icon, iconSize, color)
		})
}

// RenderFloatingMessageToolbar renders the progressive-disclosure hover pill (#019):
// 4 primary icons (React, Thread, Share Card, More) with Pin/Edit/Quote/Promote/Delete tucked in More (#061/#099).
func (w *Workbench) RenderFloatingMessageToolbar(s *shell.Shell, p components.Palette, msg channelMsgView) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	quickReactOpen := ex.quickReactMsgID == msg.ID
	moreOpen := ex.moreMenuMsgID == msg.ID
	channelExtraMu.Unlock()

	zh := isChannelZh(s)
	shareTip, toChatLabel := "分享卡片", "转到项目对话"
	if !zh {
		shareTip, toChatLabel = "Share card", "Continue in Projects"
	}
	pinLabel := locales.ChannelsPinMessage()
	if msg.Pinned {
		pinLabel = locales.ChannelsUnpin()
	}

	myui.Column().Label("channel-msg-actions-"+string(msg.ID)).Style(
		style.Position(style.Absolute), style.Top(-12), style.Right(8), style.ZIndex(20), style.Align(style.End), style.Gap(4),
	).Children(func() {
		myui.Row().Label("message-tools-"+string(msg.ID)).Style(
			style.Align(style.Center), style.Gap(2), style.Padding(2), style.Radius(8),
			style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
		).Children(func() {
			if quickReactOpen {
				myui.Row().Style(style.Align(style.Center), style.Gap(2), style.PaddingRight(4), style.BorderWidth(0, 1, 0, 0), style.BorderColor(p.Line)).Children(func() {
					for i, em := range QuickReactions[:6] {
						glyph := em
						myui.ButtonBase().Label(fmt.Sprintf("quick-react-%s-%d", msg.ID, i)).Tooltip(glyph).Style(
							style.Width(26), style.Height(26), style.Align(style.Center), style.Justify(style.Center),
							style.Radius(5), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorPointer),
						).OnClick(func() {
							on := ChannelReactionNextOn(msg.Reactions, glyph, "user")
							_ = w.ToggleMessageReaction(s, msg.ID, glyph, on)
							channelExtraMu.Lock()
							ex.quickReactMsgID = ""
							channelExtraMu.Unlock()
							bumpChannelUI(s, ex)
						}).Children(func() {
							myui.Text(glyph).Style(style.FontSize(13.5))
						})
					}
					floatingToolbarIconBtn("quick-react-more-"+string(msg.ID), locales.ChannelsMoreEmojis(), "add", 13, p.Muted, p.Hover, func() {
						channelExtraMu.Lock()
						ex.quickReactMsgID = ""
						channelExtraMu.Unlock()
						w.OpenEmojiPicker(s, msg.ID)
					})
				})
			}

			reactCol := p.Ink
			if quickReactOpen {
				reactCol = p.Accent
			}
			floatingToolbarIconBtn("msg-react-"+string(msg.ID), locales.ChannelsReact(), "react", 15, reactCol, p.Hover, func() {
				channelExtraMu.Lock()
				if ex.quickReactMsgID == msg.ID {
					ex.quickReactMsgID = ""
				} else {
					ex.quickReactMsgID = msg.ID
					ex.moreMenuMsgID = ""
				}
				channelExtraMu.Unlock()
				bumpChannelUI(s, ex)
			})
			floatingToolbarIconBtn("msg-thread-"+string(msg.ID), locales.ChannelsReplyInThread(), "thread", 15, p.Ink, p.Hover, func() {
				_ = w.CreateMessageThread(s, msg.ID)
				root := protocol.ChatMessage{Id: msg.ID, Channel: msg.ChannelID, Name: msg.Author, Text: msg.Text, At: msg.At}
				w.OpenChannelPanel(s, ChannelPanelThread, &root)
			})
			floatingToolbarIconBtn("msg-share-"+string(msg.ID), shareTip, "upload", 14, p.Ink, p.Hover, func() {
				openChannelMessageShareCard(s, msg)
			})
			moreCol := p.Ink
			if moreOpen {
				moreCol = p.Accent
			}
			floatingToolbarIconBtn("msg-more-"+string(msg.ID), locales.CommonMoreActions(), "more", 15, moreCol, p.Hover, func() {
				channelExtraMu.Lock()
				if ex.moreMenuMsgID == msg.ID {
					ex.moreMenuMsgID = ""
				} else {
					ex.moreMenuMsgID = msg.ID
					ex.quickReactMsgID = ""
				}
				channelExtraMu.Unlock()
				bumpChannelUI(s, ex)
			})
		})

		if moreOpen {
			type moreItem struct {
				label, icon, text string
				danger            bool
				fn                func()
			}
			items := []moreItem{
				{"msg-reply-" + string(msg.ID), "reply", locales.ChannelsQuoteReply(), false, func() {
					w.SetChannelReplyingMessage(s, &protocol.ChatMessage{Id: msg.ID, Number: msg.Number, Channel: msg.ChannelID, Name: msg.Author, Text: msg.Text, At: msg.At})
				}},
				{"msg-pin-" + string(msg.ID), "pin", pinLabel, false, func() { _ = w.SetMessagePinned(s, msg.ID, !msg.Pinned) }},
				{"msg-edit-" + string(msg.ID), "edit", locales.ChannelsEditMessage(), false, func() {
					channelExtraMu.Lock()
					ex.editingMsgID = msg.ID
					ex.editMsgDraft.Set(msg.Text)
					ex.moreMenuMsgID = ""
					ex.quickReactMsgID = ""
					channelExtraMu.Unlock()
					bumpChannelUI(s, ex)
				}},
				{"msg-to-issue-" + string(msg.ID), "issues", locales.ChannelsPromoteToIssue(), false, func() { w.openPromoteChannelMessageIssue(s, msg) }},
				{"msg-to-chat-" + string(msg.ID), "chat", toChatLabel, false, func() { w.continueChannelMessageInProjects(s, msg) }},
				{"msg-speak-" + string(msg.ID), "record", locales.ChannelsReadAloud(), false, func() { _ = w.SpeakChannelMessage(s, string(msg.ID), msg.Text) }},
				{"msg-memory-" + string(msg.ID), "memory", locales.ChannelsSaveToMemory(), false, func() { _ = w.SaveMessageMemory(s, msg.Author, msg.Text, msg.Repo) }},
				{"msg-copy-" + string(msg.ID), "copy", locales.ChannelsCopyText(), false, func() { platform.ClipboardWrite(msg.Text) }},
				{"msg-unread-" + string(msg.ID), "show", locales.ChannelsMarkUnreadHere(), false, func() {
					_ = w.MarkChannelUnread(s, msg.ChannelID, max(msg.Number, 1))
				}},
				{"msg-delete-" + string(msg.ID), "delete", locales.ChannelsDeleteMessage(), true, func() { w.softDeleteChannelMessage(s, msg) }},
			}
			myui.Column().Label("msg-more-menu-"+string(msg.ID)).Style(
				style.Width(188), style.Padding(4), style.Gap(1), style.Radius(8),
				style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
			).Children(func() {
				for _, it := range items {
					cur := it
					if cur.danger {
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.MarginY(3), style.Background(p.Line))
					}
					fg, ic, hoverBg := p.Ink, p.Muted, p.Hover
					if cur.danger {
						fg, ic, hoverBg = p.Berry, p.Berry, p.BadSoft
					}
					myui.ButtonBase().Label(cur.label).Style(
						style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28),
						style.PaddingX(8), style.Gap(8), style.Align(style.Center), style.Radius(5),
						style.Hover(style.Background(hoverBg)), style.Cursor(style.CursorPointer),
					).OnClick(func() {
						channelExtraMu.Lock()
						ex.moreMenuMsgID = ""
						channelExtraMu.Unlock()
						cur.fn()
						bumpChannelUI(s, ex)
					}).Children(func() {
						components.Icon(cur.icon, 13.5, ic)
						myui.Text(cur.text).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(fg), style.SingleLine(true))
					})
				}
			})
		}
	})
}
