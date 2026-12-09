package views

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

type pastedSnippetItem struct {
	ID, Kind, Title, Preview, Content, URL string
	Lines                                  int
	Expanded                               bool
}

type clearedDraftSnapshot struct {
	SessionKey, Draft              string
	AttachIDs, AttachNames, Queued []string
	Snippets                       []pastedSnippetItem
}

type archivedSessionSnapshot struct {
	RepoID, SessionID, Runtime, CWD, Title string
	TabIndex                               int
	UI                                     *projectSessionUIState
	Events                                 []protocol.SessionEvent
}

type discardFileSnapshot struct {
	RepoID, Worktree, RelPath string
	Existed, Untracked        bool
	Content                   []byte
	Mode                      os.FileMode
}

type projectsUXState struct {
	SentMessageCount    int
	ShortcutHintOpen    bool
	ChangeGroupExpanded map[string]bool
	FileFocusPath       string
	FileFocusLine       int
	FileFocusUntil      time.Time
	FileFocusScroll     *myui.ScrollState
	LocalPromptHistory  map[string][]string
	ComposerInputRef    myui.Element
	EscStopArmedUntil   time.Time
	LastNonSlashDraft   string
	LastClearedDraft    *clearedDraftSnapshot
	LastArchivedSession *archivedSessionSnapshot
	DiscardUndoStack    []discardFileSnapshot
	PastedSnippets      map[string][]pastedSnippetItem
	NextSnippetSeq      int
}

// ── #001 & #002: Permission Mode & Thought Level Self-Explanatory Copy ──────

func chatPermissionTriggerTooltip(mode protocol.SessionPermissionMode, zh bool) string {
	_, label, hint := chatPermissionModeDisplay(mode, zh)
	if zh {
		return fmt.Sprintf("%s：%s（Shift+Tab 切换）", label, hint)
	}
	return fmt.Sprintf("%s: %s (Shift+Tab to switch)", label, hint)
}

func chatThoughtLevelMeta(effort string, zh bool) (label, shortDesc, fullTip string) {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "off":
		if zh {
			return "关", "直出", "关闭深度思考：最快响应，零推理耗时"
		}
		return "Off", "Direct", "Reasoning off: instant replies, lowest cost"
	case "minimal":
		if zh {
			return "极简", "最快", "极简推理：极速响应，极低消耗"
		}
		return "Min", "Fastest", "Minimal reasoning: fastest replies, lowest cost"
	case "low":
		if zh {
			return "低", "极速响应", "低强度：极速响应，适合轻量修改与问答"
		}
		return "Low", "Fast", "Low effort: fastest replies for quick edits"
	case "high":
		if zh {
			return "高", "深度推理", "高强度：深度多步推理，耗时与消耗较高"
		}
		return "High", "Deep", "High effort: deep multi-step reasoning, higher latency"
	case "xhigh", "max":
		if zh {
			return "极高", "极限推理", "极高强度：最深多步推理，耗时最高"
		}
		return "Max", "Deepest", "Max effort: deepest reasoning, highest latency"
	default:
		if zh {
			return "中", "默认均衡", "中强度：默认均衡，速度与质量兼顾"
		}
		return "Med", "Balanced", "Medium effort: balanced speed & quality (default)"
	}
}

func chatModelTriggerTooltip(modelLabel, effort string, zh bool) string {
	_, _, tip := chatThoughtLevelMeta(effort, zh)
	return modelLabel + " · " + tip
}

// ── #024: Progressive Disclosure Shortcut Hint ──────────────────────────────

func (st *projectsViewState) composerSentCount(opts ChatComposerOptions) int {
	st.mu.Lock()
	local := st.ux.SentMessageCount
	st.mu.Unlock()
	return max(local, opts.Telemetry.Turns)
}

func composerShortcutFullHint(zh bool) string {
	if zh {
		return "Enter 发送 · Shift+Enter 换行 · Shift+Tab 切模式 · Up/Down 历史 · / 聚焦 · Cmd+. 停止"
	}
	return "Enter send · Shift+Enter newline · Shift+Tab mode · Up/Down history · / focus · Cmd+. stop"
}

func renderComposerShortcutHint(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions, zh bool) {
	if opts.Working {
		return
	}
	if st.composerSentCount(opts) < 5 {
		myui.Text(locales.ChatEnterToSendShift()).Style(
			style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint), style.SingleLine(true),
		)
		return
	}
	st.mu.Lock()
	hintOpen := st.ux.ShortcutHintOpen
	st.mu.Unlock()
	if hintOpen {
		myui.Text(composerShortcutFullHint(zh)).Style(
			style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true),
		)
	}
	bg := style.Transparent
	if hintOpen {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label("chat-composer-shortcut-hint").
		Tooltip(composerShortcutFullHint(zh)).
		Style(style.Width(22), style.Height(22), style.Align(style.Center), style.Justify(style.Center), style.Radius(5), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			st.mu.Lock()
			st.ux.ShortcutHintOpen = !st.ux.ShortcutHintOpen
			st.mu.Unlock()
			st.bump(s)
		}).
		Children(func() { components.Icon("info", 11.5, p.Faint) })
}

// ── #085: Git-First @ File Mention Ranking ──────────────────────────────────

func rankMentionFilesGitFirst(treeFiles []MentionFileItem, openTabs []MentionTabHint, changes []projectGitChange, agents []protocol.Agent) ([]MentionFileItem, map[string]string) {
	gitStatusMap := make(map[string]string, len(changes))
	gitOrder := make([]string, 0, len(changes))
	for _, ch := range changes {
		norm := filepath.ToSlash(strings.TrimSpace(ch.Path))
		if norm == "" {
			continue
		}
		code := strings.ToUpper(strings.TrimSpace(ch.Status))
		if code == "" || code == "?" {
			code = "A"
		}
		if _, exists := gitStatusMap[norm]; !exists {
			gitStatusMap[norm] = code
			gitOrder = append(gitOrder, norm)
		} else if code == "M" {
			gitStatusMap[norm] = "M"
		}
	}
	seen := make(map[string]bool, len(treeFiles)+len(gitOrder))
	out := make([]MentionFileItem, 0, len(treeFiles)+len(gitOrder)+len(agents))
	for _, gf := range gitOrder {
		seen[gf] = true
		out = append(out, MentionFileItem{Path: gf, Name: filepath.Base(gf), Badge: MentionBadgeModified, Kind: "file"})
	}
	for _, item := range PrioritizeMentionFiles(treeFiles, openTabs, nil) {
		norm := filepath.ToSlash(strings.TrimSpace(item.Path))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, item)
	}
	for _, ag := range agents {
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = ag.Id
		}
		out = append(out, MentionFileItem{Path: name, Name: name, Badge: MentionBadgeAgent, Kind: "agent"})
	}
	return out, gitStatusMap
}

func renderMentionGitBadge(p components.Palette, code string) {
	fg, bg := p.WarnInk, p.WarnSoft
	switch code {
	case "A":
		fg, bg = p.Leaf, p.OkSoft
	case "D":
		fg, bg = p.Berry, p.BadSoft
	}
	myui.Box().
		Label("mention-git-badge-"+code).
		Style(style.Padding(1, 5, 1, 5), style.Radius(4), style.Background(bg), style.NoShrink(true)).
		Children(func() {
			myui.Text(code).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
		})
}

// ── #086: Smart Clipboard Paste Detection ───────────────────────────────────

var githubPRIssueURLRe = regexp.MustCompile(`^https?://github\.com/([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)/(pull|issues)/(\d+)(?:[/?#].*)?$`)

func parseGitHubPRIssueURL(raw string) (kind, title, url string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	m := githubPRIssueURLRe.FindStringSubmatch(trimmed)
	if len(m) != 5 {
		return "", "", "", false
	}
	if m[3] == "pull" {
		return "link", fmt.Sprintf("PR #%s · %s/%s", m[4], m[1], m[2]), trimmed, true
	}
	return "link", fmt.Sprintf("Issue #%s · %s/%s", m[4], m[1], m[2]), trimmed, true
}

func classifyPastedCodeOrStack(raw string) (kind string, lineCount int, preview string, ok bool) {
	norm := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(norm, "\n")
	lineCount = len(lines)
	lower := strings.ToLower(norm)
	isStack := strings.Contains(norm, "goroutine ") ||
		strings.Contains(norm, "Traceback (most recent call last):") ||
		strings.Contains(lower, "panic:") ||
		(lineCount >= 5 && (strings.Contains(norm, "\tat ") || (strings.Contains(norm, ".go:") && strings.Contains(lower, "error"))))
	if !isStack && lineCount <= 30 {
		return "", lineCount, "", false
	}
	kind = "code"
	if isStack {
		kind = "stack"
	}
	var prevLines []string
	for _, l := range lines {
		if t := strings.TrimSpace(l); t != "" {
			prevLines = append(prevLines, t)
			if len(prevLines) == 3 {
				break
			}
		}
	}
	return kind, lineCount, strings.Join(prevLines, "\n"), true
}

func (st *projectsViewState) activeSnippetKeyLocked() string {
	if st.ActiveSessionUIKey != "" {
		return st.ActiveSessionUIKey
	}
	if key := st.activeSessionKeyLocked(); key != "" {
		return key
	}
	return "default"
}

func (st *projectsViewState) appendSnippetLocked(item pastedSnippetItem) {
	if st.ux.PastedSnippets == nil {
		st.ux.PastedSnippets = make(map[string][]pastedSnippetItem)
	}
	st.ux.NextSnippetSeq++
	item.ID = fmt.Sprintf("snip-%d", st.ux.NextSnippetSeq)
	key := st.activeSnippetKeyLocked()
	st.ux.PastedSnippets[key] = append(st.ux.PastedSnippets[key], item)
}

func (st *projectsViewState) handleSmartPaste(s *shell.Shell, pastedText string) bool {
	zh := s != nil && s.Locale == protocol.LocaleZh
	if kind, title, url, ok := parseGitHubPRIssueURL(pastedText); ok {
		st.mu.Lock()
		st.appendSnippetLocked(pastedSnippetItem{Kind: kind, Title: title, Preview: url, Content: url, URL: url, Lines: 1})
		st.mu.Unlock()
		st.bump(s)
		return true
	}
	if kind, lineCount, preview, ok := classifyPastedCodeOrStack(pastedText); ok {
		title := fmt.Sprintf("Code snippet · %d lines", lineCount)
		if kind == "stack" {
			title = fmt.Sprintf("Stack trace · %d lines", lineCount)
		}
		if zh {
			if kind == "stack" {
				title = fmt.Sprintf("报错堆栈 · %d 行", lineCount)
			} else {
				title = fmt.Sprintf("代码片段 · %d 行", lineCount)
			}
		}
		st.mu.Lock()
		st.appendSnippetLocked(pastedSnippetItem{Kind: kind, Title: title, Preview: preview, Content: pastedText, Lines: lineCount})
		st.mu.Unlock()
		st.bump(s)
		return true
	}
	return false
}

func (st *projectsViewState) activePastedSnippets() []pastedSnippetItem {
	st.mu.Lock()
	defer st.mu.Unlock()
	return append([]pastedSnippetItem(nil), st.ux.PastedSnippets[st.activeSnippetKeyLocked()]...)
}

func renderPastedSnippetChips(p components.Palette, s *shell.Shell, st *projectsViewState) {
	snips := st.activePastedSnippets()
	if len(snips) == 0 {
		return
	}
	myui.Column().
		Label("chat-pasted-snippets").
		Style(style.NoShrink(true), style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Gap(5), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
				for idx, item := range snips {
					i, cur := idx, item
					icon, iconCol := "file", p.Accent
					if cur.Kind == "stack" {
						icon, iconCol = "bug", p.Berry
					} else if cur.Kind == "link" {
						icon, iconCol = "link", p.Water
					}
					myui.Row().
						Style(style.Height(24), style.Padding(0, 5, 0, 7), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-pasted-snippet-%d", i)).
								Tooltip(projectsTruncateRunes(cur.Preview, 140)).
								Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
								OnClick(func() {
									st.mu.Lock()
									key := st.activeSnippetKeyLocked()
									if list := st.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
										list[i].Expanded = !list[i].Expanded
										st.ux.PastedSnippets[key] = list
									}
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									components.Icon(icon, 11.5, iconCol)
									myui.Text(cur.Title).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
								})
							myui.ButtonBase().
								Label(fmt.Sprintf("chat-remove-snippet-%d", i)).
								Style(style.Cursor(style.CursorPointer), style.Padding(2), style.Radius(3), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									st.mu.Lock()
									key := st.activeSnippetKeyLocked()
									if list := st.ux.PastedSnippets[key]; i >= 0 && i < len(list) {
										st.ux.PastedSnippets[key] = append(list[:i], list[i+1:]...)
									}
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() { components.Icon("close", 9.5, p.Muted) })
						})
				}
			})
			for idx, item := range snips {
				if !item.Expanded {
					continue
				}
				myui.Box().
					Label(fmt.Sprintf("chat-pasted-snippet-preview-%d", idx)).
					Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						myui.Text(projectsTruncateRunes(item.Content, 360)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted))
					})
			}
		})
}

// ── #038, #039, #065, #096: History, Focus, Double-Esc, Clear Undo, Drafts ──

func (st *projectsViewState) recordLocalPromptHistoryLocked(repo *projectRepoEntry, sid, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return
	}
	key := sessionDraftKey(repo, sid)
	if st.ux.LocalPromptHistory == nil {
		st.ux.LocalPromptHistory = make(map[string][]string)
	}
	list := st.ux.LocalPromptHistory[key]
	if len(list) == 0 || list[len(list)-1] != clean {
		list = append(list, clean)
		if len(list) > 50 {
			list = list[len(list)-50:]
		}
		st.ux.LocalPromptHistory[key] = list
	}
}

func (st *projectsViewState) collectSessionPromptHistoryLocked(repo *projectRepoEntry, sid string) []string {
	var out []string
	for _, sev := range st.SessionEvents[sid] {
		if sev.Type == protocol.SessionEventTypeUserMessage && strings.TrimSpace(sev.Text) != "" {
			out = append(out, sev.Text)
		}
	}
	for _, item := range st.ux.LocalPromptHistory[sessionDraftKey(repo, sid)] {
		if len(out) == 0 || out[len(out)-1] != item {
			out = append(out, item)
		}
	}
	return out
}

func (st *projectsViewState) handleComposerHistoryKey(inp *myui.TextAreaElement, ev myui.TextKey, draft string, opts ChatComposerOptions) bool {
	if (ev.Key != myui.KeyUp && ev.Key != myui.KeyDown) || ev.Mods != 0 {
		return false
	}
	_, caret := inp.TextSelection()
	caret = max(0, min(caret, len(draft)))
	onFirstLine := !strings.Contains(draft[:caret], "\n")
	onLastLine := !strings.Contains(draft[caret:], "\n")

	st.mu.Lock()
	histActive := st.HistoryIdx > 0 && draft == st.HistoryRecalled
	if st.HistoryIdx > 0 && draft != st.HistoryRecalled {
		st.HistoryIdx, st.HistoryRecalled = 0, ""
	}
	userMsgs := st.collectSessionPromptHistoryLocked(opts.Repo, opts.SessionID)
	if len(userMsgs) == 0 || (strings.TrimSpace(draft) != "" && !histActive) {
		st.mu.Unlock()
		return false
	}
	var val string
	changed := false
	if ev.Key == myui.KeyUp && (onFirstLine || histActive) {
		if st.HistoryIdx == 0 {
			st.HistorySavedDraft = draft
		}
		if st.HistoryIdx < len(userMsgs) {
			st.HistoryIdx++
			val = userMsgs[len(userMsgs)-st.HistoryIdx]
			st.HistoryRecalled, changed = val, true
		}
	} else if ev.Key == myui.KeyDown && st.HistoryIdx > 0 && (onLastLine || histActive) {
		st.HistoryIdx--
		if st.HistoryIdx == 0 {
			val, st.HistorySavedDraft, st.HistoryRecalled = st.HistorySavedDraft, "", ""
		} else {
			val = userMsgs[len(userMsgs)-st.HistoryIdx]
			st.HistoryRecalled = val
		}
		changed = true
	}
	if changed {
		if st.DraftBySessionID == nil {
			st.DraftBySessionID = make(map[string]string)
		}
		st.DraftBySessionID[sessionDraftKey(opts.Repo, opts.SessionID)] = val
		st.mu.Unlock()
		st.ChatDraft.Set(val)
		return true
	}
	st.mu.Unlock()
	return false
}

func (st *projectsViewState) focusComposerInput() {
	st.mu.Lock()
	el := st.ux.ComposerInputRef
	st.mu.Unlock()
	if el.Valid() {
		el.Focus()
	}
}

func (st *projectsViewState) isComposerFocused() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.ComposerFocused
}

func (st *projectsViewState) isEscStopArmed() bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	return !st.ux.EscStopArmedUntil.IsZero() && time.Now().Before(st.ux.EscStopArmedUntil)
}

func (st *projectsViewState) stopActiveTurnIfWorking(s *shell.Shell) bool {
	opts := st.snapshotComposerOptions(s)
	if !opts.Working || opts.SessionID == "" {
		return false
	}
	st.mu.Lock()
	st.ux.EscStopArmedUntil = time.Time{}
	st.mu.Unlock()
	st.stopSessionRPC(s, opts.SessionID)
	return true
}

func (st *projectsViewState) handleComposerEscapeStop(s *shell.Shell) bool {
	opts := st.snapshotComposerOptions(s)
	if !opts.Working || opts.SessionID == "" {
		return false
	}
	now := time.Now()
	st.mu.Lock()
	if !st.ux.EscStopArmedUntil.IsZero() && now.Before(st.ux.EscStopArmedUntil) {
		st.ux.EscStopArmedUntil = time.Time{}
		st.mu.Unlock()
		st.stopSessionRPC(s, opts.SessionID)
		return true
	}
	st.ux.EscStopArmedUntil = now.Add(1500 * time.Millisecond)
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	st.bump(s)
	if platform.IsAppRunning() {
		tg.Go("esc-stop-disarm", func(ctx context.Context) {
			timer := time.NewTimer(1600 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				st.mu.Lock()
				expired := !st.ux.EscStopArmedUntil.IsZero() && !time.Now().Before(st.ux.EscStopArmedUntil)
				if expired {
					st.ux.EscStopArmedUntil = time.Time{}
				}
				st.mu.Unlock()
				if expired {
					st.wakeFromBackground(s)
				}
			}
		})
	}
	return true
}

func (st *projectsViewState) cyclePermissionModeUX(s *shell.Shell) {
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModePlan,
		protocol.SessionPermissionModeReadOnly,
	}
	opts := st.snapshotComposerOptions(s)
	nextIdx := 0
	for i, m := range modes {
		if m == opts.PermissionMode {
			nextIdx = (i + 1) % len(modes)
			break
		}
	}
	st.selectPermissionModeRPC(s, opts.SessionID, modes[nextIdx])
}

func (st *projectsViewState) submitComposerWithUX(s *shell.Shell, repo *projectRepoEntry, sessionID string) {
	rawDraft := strings.TrimSpace(st.ChatDraft.Peek())
	if sq, ok := SlashQuery(rawDraft); ok && sq != "" {
		st.mu.Lock()
		cmds := append([]protocol.SessionSlashCommand(nil), st.SlashCommands...)
		st.mu.Unlock()
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			st.executeSlashItemWithUX(s, repo, sessionID, matches[0])
			return
		}
	}
	st.mu.Lock()
	key := st.activeSnippetKeyLocked()
	snips := append([]pastedSnippetItem(nil), st.ux.PastedSnippets[key]...)
	if len(snips) > 0 {
		delete(st.ux.PastedSnippets, key)
	}
	st.mu.Unlock()

	if len(snips) > 0 {
		var b strings.Builder
		if rawDraft != "" {
			b.WriteString(rawDraft)
			b.WriteString("\n\n")
		}
		for _, sn := range snips {
			if sn.Kind == "link" {
				fmt.Fprintf(&b, "[%s](%s)\n", sn.Title, sn.URL)
			} else {
				fmt.Fprintf(&b, "```text\n%s\n```\n", strings.TrimRight(sn.Content, "\n"))
			}
		}
		st.ChatDraft.Set(strings.TrimSpace(b.String()))
	}

	if finalDraft := strings.TrimSpace(st.ChatDraft.Peek()); finalDraft != "" {
		st.mu.Lock()
		st.recordLocalPromptHistoryLocked(repo, sessionID, finalDraft)
		st.ux.SentMessageCount++
		st.ux.LastNonSlashDraft = ""
		st.mu.Unlock()
	}
	st.submitChatComposer(s, repo, sessionID)
}

func (st *projectsViewState) executeSlashItemWithUX(s *shell.Shell, repo *projectRepoEntry, sessionID string, item SlashItem) {
	if item.Action == SlashActionClear {
		st.clearDraftWithUndo(s, repo)
		return
	}
	st.executeSlashItem(s, repo, sessionID, item)
}

func (st *projectsViewState) clearDraftWithUndo(s *shell.Shell, _ *projectRepoEntry) {
	curDraft := st.ChatDraft.Peek()
	st.mu.Lock()
	savedDraft := curDraft
	if strings.HasPrefix(strings.TrimSpace(savedDraft), "/") && st.ux.LastNonSlashDraft != "" {
		savedDraft = st.ux.LastNonSlashDraft
	}
	activeKey := st.activeSnippetKeyLocked()
	snap := clearedDraftSnapshot{
		SessionKey: activeKey, Draft: savedDraft,
		AttachIDs:   append([]string(nil), st.PendingAttachments...),
		AttachNames: append([]string(nil), st.PendingAttachNames...),
		Queued:      append([]string(nil), st.QueuedPrompts...),
		Snippets:    append([]pastedSnippetItem(nil), st.ux.PastedSnippets[activeKey]...),
	}
	hasContent := strings.TrimSpace(snap.Draft) != "" || len(snap.AttachIDs) > 0 || len(snap.Queued) > 0 || len(snap.Snippets) > 0
	if hasContent {
		st.ux.LastClearedDraft = &snap
	}
	st.PendingAttachments, st.PendingAttachNames, st.QueuedPrompts = nil, nil, nil
	st.EditingSeq, st.EditingPreview, st.ux.LastNonSlashDraft = 0, "", ""
	delete(st.ux.PastedSnippets, activeKey)
	if st.DraftBySessionID != nil {
		if r := st.activeRepoLocked(); r != nil {
			var sid string
			if sw := r.Layout.ActiveSessionPtr(); sw != nil {
				sid = sw.SessionID()
			}
			delete(st.DraftBySessionID, sessionDraftKey(r, sid))
		}
	}
	if ui := st.SessionUI[activeKey]; ui != nil {
		ui.Draft, ui.PendingAttachments, ui.PendingAttachNames, ui.QueuedPrompts = "", nil, nil, nil
		ui.EditingSeq, ui.EditingPreview = 0, ""
	}
	st.SessionStatusNotice = locales.ChatClearedDraft()
	st.mu.Unlock()

	st.ChatDraft.Set("")
	if hasContent && s != nil {
		title := "Draft cleared"
		if s.Locale == protocol.LocaleZh {
			title = "已清空草稿"
		}
		body := projectsTruncateRunes(strings.ReplaceAll(strings.TrimSpace(snap.Draft), "\n", " "), 42)
		captured := snap
		s.NotifyUndo(title, body, "", 5*time.Second, func() { st.restoreClearedDraft(s, captured) })
	}
	st.bump(s)
}

func (st *projectsViewState) restoreClearedDraft(s *shell.Shell, snap clearedDraftSnapshot) {
	st.mu.Lock()
	st.PendingAttachments = append([]string(nil), snap.AttachIDs...)
	st.PendingAttachNames = append([]string(nil), snap.AttachNames...)
	st.QueuedPrompts = append([]string(nil), snap.Queued...)
	if len(snap.Snippets) > 0 {
		if st.ux.PastedSnippets == nil {
			st.ux.PastedSnippets = make(map[string][]pastedSnippetItem)
		}
		st.ux.PastedSnippets[snap.SessionKey] = append([]pastedSnippetItem(nil), snap.Snippets...)
	}
	if ui := st.SessionUI[snap.SessionKey]; ui != nil {
		ui.Draft = snap.Draft
		ui.PendingAttachments = append([]string(nil), snap.AttachIDs...)
		ui.PendingAttachNames = append([]string(nil), snap.AttachNames...)
		ui.QueuedPrompts = append([]string(nil), snap.Queued...)
	}
	st.SessionStatusNotice = ""
	st.mu.Unlock()
	if st.ChatDraft != nil {
		st.ChatDraft.Set(snap.Draft)
	}
	st.bump(s)
}

func (st *projectsViewState) sessionHasUnsentDraft(repo *projectRepoEntry, sid string, tabID workspace.TabID) bool {
	if repo == nil {
		return false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if strings.TrimSpace(st.DraftBySessionID[sessionDraftKey(repo, sid)]) != "" {
		return true
	}
	key := "sess:" + sid
	if sid == "" && tabID != 0 {
		key = fmt.Sprintf("repo:%s:tab:%d", repo.ID, tabID)
	}
	if ui := st.SessionUI[key]; ui != nil && strings.TrimSpace(ui.Draft) != "" {
		return true
	}
	return len(st.ux.PastedSnippets[key]) > 0
}

func renderSessionDraftBadge(p components.Palette, zh bool) {
	lbl := "Draft"
	if zh {
		lbl = "草稿"
	}
	myui.Box().
		Label("sidebar-session-draft-badge").
		Style(style.Padding(1, 5, 1, 5), style.Radius(4), style.Background(p.WarnSoft), style.NoShrink(true)).
		Children(func() {
			myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(9.5), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
		})
}

func (st *projectsViewState) renderOtherDraftsPill(p components.Palette, s *shell.Shell, activeRepo *projectRepoEntry, activeSID string, zh bool) {
	st.mu.Lock()
	activeKey := sessionDraftKey(activeRepo, activeSID)
	count := 0
	var tRepo *projectRepoEntry
	var tTab workspace.TabID
	var tSID, tRT string
	for _, r := range st.Repos {
		for _, sw := range r.Layout.Sessions {
			sid := sw.SessionID()
			dk := sessionDraftKey(r, sid)
			if dk == activeKey {
				continue
			}
			has := strings.TrimSpace(st.DraftBySessionID[dk]) != ""
			if !has {
				uiKey := "sess:" + sid
				if sid == "" && sw.Chat.ID != 0 {
					uiKey = fmt.Sprintf("repo:%s:tab:%d", r.ID, sw.Chat.ID)
				}
				if ui := st.SessionUI[uiKey]; ui != nil && strings.TrimSpace(ui.Draft) != "" {
					has = true
				}
			}
			if has {
				count++
				if tRepo == nil {
					tRepo, tTab, tSID, tRT = r, sw.Chat.ID, sid, sw.Chat.Kind.Runtime
				}
			}
		}
	}
	st.mu.Unlock()
	if count == 0 || tRepo == nil {
		return
	}
	lbl := fmt.Sprintf("%d draft", count)
	if count > 1 {
		lbl = fmt.Sprintf("%d drafts", count)
	}
	if zh {
		lbl = fmt.Sprintf("%d 份草稿", count)
	}
	myui.ButtonBase().
		Label("chat-other-drafts-badge").
		Style(style.Direction(style.Horizontal), style.Height(20), style.PaddingX(6), style.Gap(4), style.Align(style.Center), style.Radius(5), style.Background(p.WarnSoft), style.Cursor(style.CursorPointer)).
		OnClick(func() {
			st.mu.Lock()
			st.ActiveRepoID = tRepo.ID
			tRepo.Layout.Activate(tTab)
			st.mu.Unlock()
			st.switchActiveSessionWithDraft(s, tRepo, tSID, tRT)
			st.bump(s)
		}).
		Children(func() {
			components.Icon("edit", 10, p.WarnInk)
			myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
		})
}
