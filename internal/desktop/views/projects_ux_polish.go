package views

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/desktop/workspace"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/locales"
)

type pastedSnippetItem = chat.PastedSnippet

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

func chatPermissionTriggerTooltip(mode protocol.SessionPermissionMode, zh bool) string {
	return chat.PermissionTriggerTooltip(string(mode), zh)
}

func chatThoughtLevelMeta(effort string, zh bool) (label, shortDesc, fullTip string) {
	return chat.ThoughtLevelMeta(effort, zh)
}

func chatModelTriggerTooltip(modelLabel, effort string, zh bool) string {
	return chat.ModelTriggerTooltip(modelLabel, effort, zh)
}

func (st *projectsViewState) composerSentCount(opts ChatComposerOptions) int {
	st.mu.Lock()
	local := st.ux.SentMessageCount
	st.mu.Unlock()
	return max(local, opts.Telemetry.Turns)
}

func renderComposerShortcutHint(p components.Palette, s *shell.Shell, st *projectsViewState, opts ChatComposerOptions, zh bool) {
	st.mu.Lock()
	hintOpen := st.ux.ShortcutHintOpen
	st.mu.Unlock()
	chat.ShortcutHint(p, opts.Working, st.composerSentCount(opts), hintOpen, zh, func() {
		st.mu.Lock()
		st.ux.ShortcutHintOpen = !st.ux.ShortcutHintOpen
		st.mu.Unlock()
		st.bump(s)
	})
}

func rankMentionFilesGitFirst(treeFiles []MentionFileItem, openTabs []MentionTabHint, changes []projectGitChange, agents []protocol.Agent) ([]MentionFileItem, map[string]string) {
	gitChanges := make([]chat.GitChangeItem, 0, len(changes))
	for _, ch := range changes {
		gitChanges = append(gitChanges, chat.GitChangeItem{
			Path:    ch.Path,
			Status:  ch.Status,
			Added:   ch.Added,
			Removed: ch.Removed,
			Staged:  ch.Staged,
		})
	}
	agentNames := make([]string, 0, len(agents))
	for _, ag := range agents {
		name := strings.TrimSpace(ag.Name)
		if name == "" {
			name = ag.Id
		}
		agentNames = append(agentNames, name)
	}
	return chat.RankMentionFilesGitFirst(treeFiles, openTabs, gitChanges, agentNames)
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
	if kind, title, url, ok := chat.ParseGitHubPRIssueURL(pastedText); ok {
		st.mu.Lock()
		st.appendSnippetLocked(pastedSnippetItem{Kind: kind, Title: title, Preview: url, Content: url, URL: url, Lines: 1})
		st.mu.Unlock()
		st.bump(s)
		return true
	}
	if kind, lineCount, preview, ok := chat.ClassifyPastedCodeOrStack(pastedText); ok {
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
		SessionKey:  activeKey,
		Draft:       savedDraft,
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
			var cwd string
			st.mu.Lock()
			if sw := tRepo.Layout.ActiveSessionPtr(); sw != nil && sw.Chat.ID == tTab {
				cwd = sw.CWD()
			} else {
				for _, sw := range tRepo.Layout.Sessions {
					if sw.Chat.ID == tTab {
						cwd = sw.CWD()
						break
					}
				}
			}
			st.mu.Unlock()
			st.activateSession(s, tRepo, tTab, tSID, cwd, tRT, false)
		}).
		Children(func() {
			components.Icon("edit", 10, p.WarnInk)
			myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
		})
}
