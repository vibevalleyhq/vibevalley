package projects

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/host/workspace"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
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
	UI                                     *SessionUIState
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

func (pg *Page) composerSentCount(opts ChatComposerOptions) int {
	pg.mu.Lock()
	local := pg.ux.SentMessageCount
	pg.mu.Unlock()
	return max(local, opts.Telemetry.Turns)
}

func renderComposerShortcutHint(p components.Palette, s *shell.Shell, pg *Page, opts ChatComposerOptions, zh bool) {
	pg.mu.Lock()
	hintOpen := pg.ux.ShortcutHintOpen
	pg.mu.Unlock()
	chat.ShortcutHint(p, opts.Working, pg.composerSentCount(opts), hintOpen, zh, func() {
		pg.mu.Lock()
		pg.ux.ShortcutHintOpen = !pg.ux.ShortcutHintOpen
		pg.mu.Unlock()
		pg.bump(s)
	})
}

func rankMentionFilesGitFirst(treeFiles []MentionFileItem, openTabs []MentionTabHint, changes []GitChange, agents []protocol.Agent) ([]MentionFileItem, map[string]string) {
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

func (pg *Page) activeSnippetKeyLocked() string {
	if pg.ActiveSessionUIKey != "" {
		return pg.ActiveSessionUIKey
	}
	if key := pg.activeSessionKeyLocked(); key != "" {
		return key
	}
	return "default"
}

func (pg *Page) appendSnippetLocked(item pastedSnippetItem) {
	if pg.ux.PastedSnippets == nil {
		pg.ux.PastedSnippets = make(map[string][]pastedSnippetItem)
	}
	pg.ux.NextSnippetSeq++
	item.ID = fmt.Sprintf("snip-%d", pg.ux.NextSnippetSeq)
	key := pg.activeSnippetKeyLocked()
	pg.ux.PastedSnippets[key] = append(pg.ux.PastedSnippets[key], item)
}

func (pg *Page) handleSmartPaste(s *shell.Shell, pastedText string) bool {
	zh := s != nil && s.Locale == protocol.LocaleZh
	if kind, title, url, ok := chat.ParseGitHubPRIssueURL(pastedText); ok {
		pg.mu.Lock()
		pg.appendSnippetLocked(pastedSnippetItem{Kind: kind, Title: title, Preview: url, Content: url, URL: url, Lines: 1})
		pg.mu.Unlock()
		pg.bump(s)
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
		pg.mu.Lock()
		pg.appendSnippetLocked(pastedSnippetItem{Kind: kind, Title: title, Preview: preview, Content: pastedText, Lines: lineCount})
		pg.mu.Unlock()
		pg.bump(s)
		return true
	}
	return false
}

func (pg *Page) activePastedSnippets() []pastedSnippetItem {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return append([]pastedSnippetItem(nil), pg.ux.PastedSnippets[pg.activeSnippetKeyLocked()]...)
}

func (pg *Page) recordLocalPromptHistoryLocked(repo *RepoEntry, sid, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return
	}
	key := sessionDraftKey(repo, sid)
	if pg.ux.LocalPromptHistory == nil {
		pg.ux.LocalPromptHistory = make(map[string][]string)
	}
	list := pg.ux.LocalPromptHistory[key]
	if len(list) == 0 || list[len(list)-1] != clean {
		list = append(list, clean)
		if len(list) > 50 {
			list = list[len(list)-50:]
		}
		pg.ux.LocalPromptHistory[key] = list
	}
}

func (pg *Page) collectSessionPromptHistoryLocked(repo *RepoEntry, sid string) []string {
	var out []string
	for _, sev := range pg.SessionEvents[sid] {
		if sev.Type == protocol.SessionEventTypeUserMessage && strings.TrimSpace(sev.Text) != "" {
			out = append(out, sev.Text)
		}
	}
	for _, item := range pg.ux.LocalPromptHistory[sessionDraftKey(repo, sid)] {
		if len(out) == 0 || out[len(out)-1] != item {
			out = append(out, item)
		}
	}
	return out
}

func (pg *Page) handleComposerHistoryKey(inp *myui.TextAreaElement, ev myui.TextKey, draft string, opts ChatComposerOptions) bool {
	if (ev.Key != myui.KeyUp && ev.Key != myui.KeyDown) || ev.Mods != 0 {
		return false
	}
	_, caret := inp.TextSelection()
	caret = max(0, min(caret, len(draft)))
	onFirstLine := !strings.Contains(draft[:caret], "\n")
	onLastLine := !strings.Contains(draft[caret:], "\n")

	pg.mu.Lock()
	histActive := pg.HistoryIdx > 0 && draft == pg.HistoryRecalled
	if pg.HistoryIdx > 0 && draft != pg.HistoryRecalled {
		pg.HistoryIdx, pg.HistoryRecalled = 0, ""
	}
	userMsgs := pg.collectSessionPromptHistoryLocked(opts.Repo, opts.SessionID)
	if len(userMsgs) == 0 || (strings.TrimSpace(draft) != "" && !histActive) {
		pg.mu.Unlock()
		return false
	}
	var val string
	changed := false
	if ev.Key == myui.KeyUp && (onFirstLine || histActive) {
		if pg.HistoryIdx == 0 {
			pg.HistorySavedDraft = draft
		}
		if pg.HistoryIdx < len(userMsgs) {
			pg.HistoryIdx++
			val = userMsgs[len(userMsgs)-pg.HistoryIdx]
			pg.HistoryRecalled, changed = val, true
		}
	} else if ev.Key == myui.KeyDown && pg.HistoryIdx > 0 && (onLastLine || histActive) {
		pg.HistoryIdx--
		if pg.HistoryIdx == 0 {
			val, pg.HistorySavedDraft, pg.HistoryRecalled = pg.HistorySavedDraft, "", ""
		} else {
			val = userMsgs[len(userMsgs)-pg.HistoryIdx]
			pg.HistoryRecalled = val
		}
		changed = true
	}
	if changed {
		if pg.DraftBySessionID == nil {
			pg.DraftBySessionID = make(map[string]string)
		}
		pg.DraftBySessionID[sessionDraftKey(opts.Repo, opts.SessionID)] = val
		pg.mu.Unlock()
		pg.ChatDraft.Set(val)
		return true
	}
	pg.mu.Unlock()
	return false
}

func (pg *Page) focusComposerInput() {
	pg.mu.Lock()
	el := pg.ux.ComposerInputRef
	pg.mu.Unlock()
	if el.Valid() {
		el.Focus()
	}
}

func (pg *Page) isComposerFocused() bool {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return pg.ComposerFocused
}

func (pg *Page) isEscStopArmed() bool {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return !pg.ux.EscStopArmedUntil.IsZero() && time.Now().Before(pg.ux.EscStopArmedUntil)
}

func (pg *Page) handleComposerEscapeStop(s *shell.Shell) bool {
	opts := pg.snapshotComposerOptions(s)
	if !opts.Working || opts.SessionID == "" {
		return false
	}
	now := time.Now()
	pg.mu.Lock()
	if !pg.ux.EscStopArmedUntil.IsZero() && now.Before(pg.ux.EscStopArmedUntil) {
		pg.ux.EscStopArmedUntil = time.Time{}
		pg.mu.Unlock()
		pg.stopSessionRPC(s, opts.SessionID)
		return true
	}
	pg.ux.EscStopArmedUntil = now.Add(1500 * time.Millisecond)
	tg := pg.ensureTasksLocked()
	pg.mu.Unlock()
	pg.bump(s)
	if platform.IsAppRunning() {
		tg.Go("esc-stop-disarm", func(ctx context.Context) {
			timer := time.NewTimer(1600 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				pg.mu.Lock()
				expired := !pg.ux.EscStopArmedUntil.IsZero() && !time.Now().Before(pg.ux.EscStopArmedUntil)
				if expired {
					pg.ux.EscStopArmedUntil = time.Time{}
				}
				pg.mu.Unlock()
				if expired {
					pg.wakeFromBackground(s)
				}
			}
		})
	}
	return true
}

func (pg *Page) cyclePermissionModeUX(s *shell.Shell) {
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModePlan,
		protocol.SessionPermissionModeReadOnly,
	}
	opts := pg.snapshotComposerOptions(s)
	nextIdx := 0
	for i, m := range modes {
		if m == opts.PermissionMode {
			nextIdx = (i + 1) % len(modes)
			break
		}
	}
	pg.selectPermissionModeRPC(s, opts.SessionID, modes[nextIdx])
}

func (pg *Page) submitComposerWithUX(s *shell.Shell, repo *RepoEntry, sessionID string) {
	rawDraft := strings.TrimSpace(pg.ChatDraft.Peek())
	if sq, ok := SlashQuery(rawDraft); ok && sq != "" {
		pg.mu.Lock()
		cmds := append([]protocol.SessionSlashCommand(nil), pg.SlashCommands...)
		pg.mu.Unlock()
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			pg.executeSlashItemWithUX(s, repo, sessionID, matches[0])
			return
		}
	}
	pg.mu.Lock()
	key := pg.activeSnippetKeyLocked()
	snips := append([]pastedSnippetItem(nil), pg.ux.PastedSnippets[key]...)
	if len(snips) > 0 {
		delete(pg.ux.PastedSnippets, key)
	}
	pg.mu.Unlock()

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
		pg.ChatDraft.Set(strings.TrimSpace(b.String()))
	}

	if finalDraft := strings.TrimSpace(pg.ChatDraft.Peek()); finalDraft != "" {
		pg.mu.Lock()
		pg.recordLocalPromptHistoryLocked(repo, sessionID, finalDraft)
		pg.ux.SentMessageCount++
		pg.ux.LastNonSlashDraft = ""
		pg.mu.Unlock()
	}
	pg.submitChatComposer(s, repo, sessionID)
}

func (pg *Page) executeSlashItemWithUX(s *shell.Shell, repo *RepoEntry, sessionID string, item SlashItem) {
	if item.Action == SlashActionClear {
		pg.clearDraftWithUndo(s, repo)
		return
	}
	pg.executeSlashItem(s, repo, sessionID, item)
}

func (pg *Page) clearDraftWithUndo(s *shell.Shell, _ *RepoEntry) {
	curDraft := pg.ChatDraft.Peek()
	pg.mu.Lock()
	savedDraft := curDraft
	if strings.HasPrefix(strings.TrimSpace(savedDraft), "/") && pg.ux.LastNonSlashDraft != "" {
		savedDraft = pg.ux.LastNonSlashDraft
	}
	activeKey := pg.activeSnippetKeyLocked()
	snap := clearedDraftSnapshot{
		SessionKey:  activeKey,
		Draft:       savedDraft,
		AttachIDs:   append([]string(nil), pg.PendingAttachments...),
		AttachNames: append([]string(nil), pg.PendingAttachNames...),
		Queued:      append([]string(nil), pg.QueuedPrompts...),
		Snippets:    append([]pastedSnippetItem(nil), pg.ux.PastedSnippets[activeKey]...),
	}
	hasContent := strings.TrimSpace(snap.Draft) != "" || len(snap.AttachIDs) > 0 || len(snap.Queued) > 0 || len(snap.Snippets) > 0
	if hasContent {
		pg.ux.LastClearedDraft = &snap
	}
	pg.PendingAttachments, pg.PendingAttachNames, pg.QueuedPrompts = nil, nil, nil
	pg.EditingSeq, pg.EditingPreview, pg.ux.LastNonSlashDraft = 0, "", ""
	delete(pg.ux.PastedSnippets, activeKey)
	if pg.DraftBySessionID != nil {
		if r := pg.activeRepoLocked(); r != nil {
			var sid string
			if sw := r.Layout.ActiveSessionPtr(); sw != nil {
				sid = sw.SessionID()
			}
			delete(pg.DraftBySessionID, sessionDraftKey(r, sid))
		}
	}
	if ui := pg.SessionUI[activeKey]; ui != nil {
		ui.Draft, ui.PendingAttachments, ui.PendingAttachNames, ui.QueuedPrompts = "", nil, nil, nil
		ui.EditingSeq, ui.EditingPreview = 0, ""
	}
	pg.SessionStatusNotice = locales.ChatClearedDraft()
	pg.mu.Unlock()

	pg.ChatDraft.Set("")
	if hasContent && s != nil {
		title := "Draft cleared"
		if s.Locale == protocol.LocaleZh {
			title = "已清空草稿"
		}
		body := projectsTruncateRunes(strings.ReplaceAll(strings.TrimSpace(snap.Draft), "\n", " "), 42)
		captured := snap
		s.NotifyUndo(title, body, "", 5*time.Second, func() { pg.restoreClearedDraft(s, captured) })
	}
	pg.bump(s)
}

func (pg *Page) restoreClearedDraft(s *shell.Shell, snap clearedDraftSnapshot) {
	pg.mu.Lock()
	pg.PendingAttachments = append([]string(nil), snap.AttachIDs...)
	pg.PendingAttachNames = append([]string(nil), snap.AttachNames...)
	pg.QueuedPrompts = append([]string(nil), snap.Queued...)
	if len(snap.Snippets) > 0 {
		if pg.ux.PastedSnippets == nil {
			pg.ux.PastedSnippets = make(map[string][]pastedSnippetItem)
		}
		pg.ux.PastedSnippets[snap.SessionKey] = append([]pastedSnippetItem(nil), snap.Snippets...)
	}
	if ui := pg.SessionUI[snap.SessionKey]; ui != nil {
		ui.Draft = snap.Draft
		ui.PendingAttachments = append([]string(nil), snap.AttachIDs...)
		ui.PendingAttachNames = append([]string(nil), snap.AttachNames...)
		ui.QueuedPrompts = append([]string(nil), snap.Queued...)
	}
	pg.SessionStatusNotice = ""
	pg.mu.Unlock()
	if pg.ChatDraft != nil {
		pg.ChatDraft.Set(snap.Draft)
	}
	pg.bump(s)
}

func (pg *Page) sessionHasUnsentDraft(repo *RepoEntry, sid string, tabID workspace.TabID) bool {
	if repo == nil {
		return false
	}
	pg.mu.Lock()
	defer pg.mu.Unlock()
	if strings.TrimSpace(pg.DraftBySessionID[sessionDraftKey(repo, sid)]) != "" {
		return true
	}
	key := "sess:" + sid
	if sid == "" && tabID != 0 {
		key = fmt.Sprintf("repo:%s:tab:%d", repo.ID, tabID)
	}
	if ui := pg.SessionUI[key]; ui != nil && strings.TrimSpace(ui.Draft) != "" {
		return true
	}
	return len(pg.ux.PastedSnippets[key]) > 0
}

func (pg *Page) renderOtherDraftsPill(p components.Palette, s *shell.Shell, activeRepo *RepoEntry, activeSID string, zh bool) {
	pg.mu.Lock()
	activeKey := sessionDraftKey(activeRepo, activeSID)
	count := 0
	var tRepo *RepoEntry
	var tTab workspace.TabID
	var tSID, tRT string
	for _, r := range pg.Repos {
		for _, sw := range r.Layout.Sessions {
			sid := sw.SessionID()
			dk := sessionDraftKey(r, sid)
			if dk == activeKey {
				continue
			}
			has := strings.TrimSpace(pg.DraftBySessionID[dk]) != ""
			if !has {
				uiKey := "sess:" + sid
				if sid == "" && sw.Chat.ID != 0 {
					uiKey = fmt.Sprintf("repo:%s:tab:%d", r.ID, sw.Chat.ID)
				}
				if ui := pg.SessionUI[uiKey]; ui != nil && strings.TrimSpace(ui.Draft) != "" {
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
	pg.mu.Unlock()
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
			pg.mu.Lock()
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
			pg.mu.Unlock()
			pg.activateSession(s, tRepo, tTab, tSID, cwd, tRT, false)
		}).
		Children(func() {
			components.Icon("edit", 10, p.WarnInk)
			myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
		})
}
