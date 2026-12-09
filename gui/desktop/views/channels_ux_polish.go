package views

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

const connectorBacklogAlertThreshold int64 = 100

func isChannelZh(s *shell.Shell) bool {
	return s == nil || s.Locale != protocol.LocaleEn
}

// #019: build ShareCardConfig for a channel message and open Share Card Studio.
func openChannelMessageShareCard(s *shell.Shell, msg channelMsgView) {
	ts := ""
	if msg.At > 0 {
		ts = time.UnixMilli(msg.At).Format("2006.01.02 15:04")
	}
	src := "#" + msg.ChannelID
	if msg.ChannelID == "" {
		src = "Channels"
	}
	openShareCardStudio(s, ShareCardConfig{
		Text:        strings.TrimSpace(msg.Text),
		SourceLabel: src,
		AuthorLabel: msg.Author,
		Timestamp:   ts,
	})
}

// #075: soft 3-row skeleton shown while initial channel.message.list is still loading.
func renderChannelTimelineSkeleton(p components.Palette) {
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
func (w *Workbench) renderChannelPinsEmptyState(s *shell.Shell, p components.Palette) {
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
			components.Icon("pin", 15, p.Muted)
		})
		myui.Text(locales.ChannelsNoPinnedMessages()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink))
		myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.LineHeight(1.45), style.TextColor(p.Muted))
		components.ActionButtonWithIcon("back", backLbl, components.ButtonSecondary, p).
			Label("channel-pins-back-btn").
			Style(style.Height(26), style.PaddingX(10)).
			OnClick(func() { w.OpenChannelPanel(s, ChannelPanelNone, nil) })
	})
}

// #080: helpful discovery & no-results states for Search right drawer.
func (w *Workbench) renderChannelSearchEmptyState(s *shell.Shell, p components.Palette, ex *channelComposerExtra, query string, chanMsgs []protocol.ChatMessage) {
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
				components.Icon("search", 13, p.Muted)
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink))
			})
			myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.LineHeight(1.45), style.TextColor(p.Muted))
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
							s.Bump()
						}).Children(func() {
							myui.Text(cur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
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
		components.Icon("search", 16, p.Faint)
		myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12.5), style.FontWeight(600), style.TextColor(p.Ink))
		myui.Text(hint).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.LineHeight(1.45), style.TextColor(p.Muted))
		myui.Row().Style(style.Gap(6), style.Wrap(true), style.Justify(style.Center)).Children(func() {
			components.ActionButton(clearLbl, components.ButtonSecondary, p).Label("channel-search-clear-btn").
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() {
					channelExtraMu.Lock()
					ex.searchResults = nil
					channelExtraMu.Unlock()
					ex.searchQuery.Set("")
					s.Bump()
				})
			components.ActionButtonWithIcon("back", backLbl, components.ButtonGhost, p).Label("channel-search-back-btn").
				Style(style.Height(26), style.PaddingX(10)).
				OnClick(func() { w.OpenChannelPanel(s, ChannelPanelNone, nil) })
		})
	})
}

// #090: dynamic context-aware composer placeholder showing bound repo & responder.
func buildChannelComposerPlaceholder(s *shell.Shell, tl channelTimelineSnapshot) string {
	zh := isChannelZh(s)
	if tl.Unavailable {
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
	if tl.ActiveCh != nil && tl.ActiveCh.Orchestrator != nil && strings.TrimSpace(*tl.ActiveCh.Orchestrator) != "" {
		raw := strings.TrimSpace(*tl.ActiveCh.Orchestrator)
		if raw == "orchestrator" {
			if zh {
				responder = "@主助手"
			} else {
				responder = "@orchestrator"
			}
		} else {
			responder = "@" + strings.TrimPrefix(raw, "@")
		}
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

// #099: build issue/chat context from message + Thread replies + bound repo.
func buildChannelMessageContextMarkdown(ex *channelComposerExtra, msg channelMsgView) string {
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

	channelExtraMu.Lock()
	var replies []LocalChatMessage
	if msg.ID != "" {
		replies = append(replies, ex.threadReplies[string(msg.ID)]...)
	}
	if len(replies) == 0 && ex.threadRootMsg != nil && ex.threadRootMsg.Id == msg.ID {
		replies = append(replies, ex.threadReplies[string(ex.threadRootMsg.Id)]...)
	}
	channelExtraMu.Unlock()

	if len(replies) > 0 {
		b.WriteString("\n\n### Thread 讨论上下文\n")
		for _, rep := range replies {
			fmt.Fprintf(&b, "- %s: %s\n", rep.Author, strings.TrimSpace(rep.Body))
		}
	}
	return b.String()
}

func (w *Workbench) openPromoteChannelMessageIssue(s *shell.Shell, msg channelMsgView) {
	ex := getChannelExtra(w)
	firstLine := strings.TrimSpace(msg.Text)
	if nl := strings.IndexByte(firstLine, '\n'); nl >= 0 {
		firstLine = strings.TrimSpace(firstLine[:nl])
	}
	title := truncateDisplayCols(firstLine, 64)
	desc := buildChannelMessageContextMarkdown(ex, msg)

	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	ux.promoteIssueChannel = msg.ChannelID
	channelExtraMu.Unlock()
	ux.promoteIssueTitle.Set(title)
	ux.promoteIssueDesc.Set(desc)
	ux.promoteIssueRepo.Set(msg.Repo)
	ux.promoteIssueOpenSig.Set(true)
	if s != nil {
		s.Bump()
	}
}

// #099: create a linked issue carrying title, thread-context description, and bound repo.
func (w *Workbench) CreateChannelIssueWithDesc(s *shell.Shell, title, description, repo string) error {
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
		ex := getChannelExtra(w)
		channelExtraMu.Lock()
		ux := getChannelUXLocked(ex)
		channelExtraMu.Unlock()
		ux.promoteIssueOpenSig.Set(false)
		s.NotifyInfo(locales.ChannelsNoticeLinkedIssueCreated(), trimmedTitle)
	}
	w.setChannelNotice(s, err, locales.ChannelsNoticeLinkedIssueCreated())
	return err
}

// #099: editable modal card when promoting a channel message + Thread context to an Issue.
func (w *Workbench) renderChannelPromoteIssueDialog(s *shell.Shell, p components.Palette) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	channelExtraMu.Unlock()

	zh := isChannelZh(s)
	dlgTitle, titleLbl, descLbl, repoLbl, submitLbl := "转为工单（已带入上下文）", "工单标题", "上下文与描述", "关联仓库", "创建工单"
	if !zh {
		dlgTitle, titleLbl, descLbl, repoLbl, submitLbl = "Promote to Issue (with Context)", "Issue Title", "Context & Description", "Linked Repository", "Create Issue"
	}

	components.Dialog(ux.promoteIssueOpenSig, components.DialogOptions{
		ID:         "channel-promote-issue-dialog",
		Title:      dlgTitle,
		CloseLabel: locales.CommonClose(),
		Width:      480,
		OnClose: func() {
			ux.promoteIssueOpenSig.Set(false)
			if s != nil {
				s.Bump()
			}
		},
		Body: func() {
			myui.Column().Label("channel-promote-issue-card").Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					myui.Text(titleLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
					tIn := components.TextField(ux.promoteIssueTitle, titleLbl, p)
					tIn.Label("channel-promote-issue-title")
					tIn.Style(style.Width(style.Percent(100)), style.Height(30), style.FontSize(12.5))
				})
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					myui.Text(repoLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
					rIn := components.TextField(ux.promoteIssueRepo, "repo", p)
					rIn.Label("channel-promote-issue-repo")
					rIn.Style(style.Width(style.Percent(100)), style.Height(28), style.FontSize(12))
				})
				myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					myui.Text(descLbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Muted))
					myui.Box().Style(
						style.Width(style.Percent(100)), style.Padding(8), style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
					).Children(func() {
						dIn := myui.TextAreaBase(ux.promoteIssueDesc)
						dIn.Lines(4, 8)
						dIn.Label("channel-promote-issue-desc")
						dIn.Style(
							style.Width(style.Percent(100)), style.MinHeight(84), style.Padding(0),
							style.Background(style.Transparent), style.BorderWidth(0),
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink),
						)
					})
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End), style.Gap(8)).Children(func() {
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).Label("channel-promote-issue-cancel").OnClick(func() {
						ux.promoteIssueOpenSig.Set(false)
						if s != nil {
							s.Bump()
						}
					})
					components.ActionButton(submitLbl, components.ButtonPrimary, p).Label("channel-promote-issue-submit").OnClick(func() {
						_ = w.CreateChannelIssueWithDesc(s, ux.promoteIssueTitle.Peek(), ux.promoteIssueDesc.Peek(), ux.promoteIssueRepo.Peek())
					})
				})
			})
		},
	}, p)
}

// #099: continue channel discussion directly inside Projects composer with pre-filled context.
func (w *Workbench) continueChannelMessageInProjects(s *shell.Shell, msg channelMsgView) {
	if s == nil {
		return
	}
	ex := getChannelExtra(w)
	prompt := buildChannelMessageContextMarkdown(ex, msg)
	if st := projectsStateFor(w); st != nil {
		if st.ChatDraft != nil {
			st.ChatDraft.Set(prompt)
		}
		if msg.Repo != "" {
			st.mu.Lock()
			for _, repo := range st.Repos {
				if repo != nil && strings.EqualFold(repo.Name, msg.Repo) {
					st.ActiveRepoID = repo.ID
					break
				}
			}
			st.mu.Unlock()
		}
	}
	s.Navigate(string(shell.RouteProjects))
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

func connectorDisplayLabel(s *shell.Shell, id protocol.ConnectorID) string {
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
func (w *Workbench) renderChannelConnectorBacklogBanner(s *shell.Shell, p components.Palette, collab *protocol.CollabSlice) {
	if w != nil && w.Settings != nil && !w.Settings.HasConfiguredAIProvider(s) {
		myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8, 14, 0, 14), style.NoShrink(true)).Children(func() {
			w.Settings.RenderNoProviderOnboardingBanner(s, p)
		})
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	backlogged := findBackloggedConnectors(collab, ux.dismissedBacklog, ux.clearedBacklog)
	channelExtraMu.Unlock()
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
			components.Icon("warn", 14, p.WarnInk)
			components.EllipsisText(headline, style.Grow(1), style.MinWidth(0),
				style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.WarnInk))
		})
		myui.Row().Style(style.NoShrink(true), style.Gap(6), style.Align(style.Center)).Children(func() {
			components.ActionButtonWithIcon("delete", clearLbl, components.ButtonSecondary, p).
				Label("channel-backlog-clear-btn").Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					channelExtraMu.Lock()
					ux := getChannelUXLocked(ex)
					for _, cs := range backlogged {
						ux.clearedBacklog[string(cs.Id)] = cs.Pending
					}
					channelExtraMu.Unlock()
					_, _ = w.Settings.ConnectorClearOutbox(s, targetID, 0)
					if zh {
						s.NotifyInfo("已清理未投递队列", headline)
					} else {
						s.NotifyInfo("Cleared undelivered queue", headline)
					}
					s.Bump()
				})
			components.ActionButtonWithIcon("check", autoLbl, components.ButtonPrimary, p).
				Label("channel-backlog-autoclean-btn").Style(style.Height(24), style.PaddingX(8)).
				OnClick(func() {
					channelExtraMu.Lock()
					ux := getChannelUXLocked(ex)
					for _, cs := range backlogged {
						ux.dismissedBacklog[string(cs.Id)] = cs.Pending
					}
					channelExtraMu.Unlock()
					_ = w.Settings.UpdateConnectorOutboxSettings(s, protocol.ConnectorOutboxSettings{
						AutoDropExcess: true, MaxPending: 50, MaxAgeHours: 24,
					})
					if zh {
						s.NotifyInfo("已开启自动清理", "超过上限的未投递消息将自动丢弃")
					} else {
						s.NotifyInfo("Auto-clean enabled", "Excess undelivered messages will be dropped automatically")
					}
					s.Bump()
				})
			components.IconButton("close", dismissTip, false, p).Label("channel-backlog-dismiss-btn").OnClick(func() {
				channelExtraMu.Lock()
				ux := getChannelUXLocked(ex)
				for _, cs := range backlogged {
					ux.dismissedBacklog[string(cs.Id)] = cs.Pending
				}
				channelExtraMu.Unlock()
				s.Bump()
			})
		})
	})
}

// #062: render pending undo-delete notice rows inside Crons tab so users can undo or flush immediately.
func (w *Workbench) renderPendingCronUndoStrip(s *shell.Shell, p components.Palette, ex *channelComposerExtra) {
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	var pending []protocol.Cron
	for _, tok := range ux.pendingDeleteCrons {
		if !tok.cancelled {
			pending = append(pending, tok.cron)
		}
	}
	channelExtraMu.Unlock()
	if len(pending) == 0 {
		return
	}
	slices.SortStableFunc(pending, func(a, b protocol.Cron) int {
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
			components.Icon("undo", 13, p.Muted)
			myui.Text(msg).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
			components.ActionButton(undoLbl, components.ButtonSecondary, p).Label("cron-delete-undo-" + cur.Id).OnClick(func() {
				w.undoPendingCronDelete(s, cur.Id)
			})
			components.ActionButton(confirmNowLbl, components.ButtonDanger, p).Label("cron-delete-confirm-" + cur.Id).OnClick(func() {
				w.commitPendingCronDelete(s, cur.Id)
			})
		})
	}
}

// #062: single-click cron soft-delete with 5-second Undo Toast preserving full Cron params.
func (w *Workbench) softDeleteChannelCron(s *shell.Shell, cur protocol.Cron) {
	if cur.Id == "" {
		return
	}
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	if old, ok := ux.pendingDeleteCrons[cur.Id]; ok && old.cancel != nil {
		old.cancelled = true
		old.cancel()
	}
	idx, fromSlice := -1, false
	for i, item := range ex.crons {
		if item.Id == cur.Id {
			idx, fromSlice = i, true
			ex.crons = append(ex.crons[:i], ex.crons[i+1:]...)
			break
		}
	}
	token := &pendingUndoCron{cron: cur, index: idx, fromSlice: fromSlice}
	ux.pendingDeleteCrons[cur.Id] = token
	ex.confirmDeleteCronID = ""
	channelExtraMu.Unlock()
	if s != nil {
		s.Bump()
	}

	if c := myui.Current(); c != nil {
		token.cancel = c.After(channelUndoDeleteDelay, func() { w.commitPendingCronDelete(s, cur.Id) })
	} else {
		w.commitPendingCronDelete(s, cur.Id)
		return
	}

	title, undoLabel := "已删除定时任务", "撤销"
	if !isChannelZh(s) {
		title, undoLabel = "Scheduled task deleted", "Undo"
	}
	s.NotifyUndo(title, cur.Name, undoLabel, channelUndoDeleteDelay, func() {
		w.undoPendingCronDelete(s, cur.Id)
	})
}

func (w *Workbench) undoPendingCronDelete(s *shell.Shell, cronID string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	token, ok := ux.pendingDeleteCrons[cronID]
	if !ok || token.cancelled {
		channelExtraMu.Unlock()
		return
	}
	token.cancelled = true
	cancelFn := token.cancel
	delete(ux.pendingDeleteCrons, cronID)
	restoreCronLocked(ex, token)
	channelExtraMu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
	if s != nil {
		s.Bump()
	}
}

func (w *Workbench) commitPendingCronDelete(s *shell.Shell, cronID string) {
	ex := getChannelExtra(w)
	channelExtraMu.Lock()
	ux := getChannelUXLocked(ex)
	token, ok := ux.pendingDeleteCrons[cronID]
	if !ok || token.cancelled {
		channelExtraMu.Unlock()
		return
	}
	token.cancelled = true
	cancelFn := token.cancel
	delete(ux.pendingDeleteCrons, cronID)
	channelExtraMu.Unlock()
	if cancelFn != nil {
		cancelFn()
	}
	if err := w.DeleteChannelCron(s, cronID); err != nil {
		channelExtraMu.Lock()
		restoreCronLocked(ex, token)
		channelExtraMu.Unlock()
		if s != nil {
			s.Bump()
		}
	}
}

func restoreCronLocked(ex *channelComposerExtra, token *pendingUndoCron) {
	if token == nil || !token.fromSlice {
		return
	}
	for _, existing := range ex.crons {
		if existing.Id == token.cron.Id {
			return
		}
	}
	idx := token.index
	if idx < 0 || idx > len(ex.crons) {
		ex.crons = append(ex.crons, token.cron)
		return
	}
	ex.crons = append(ex.crons, protocol.Cron{})
	copy(ex.crons[idx+1:], ex.crons[idx:])
	ex.crons[idx] = token.cron
}
