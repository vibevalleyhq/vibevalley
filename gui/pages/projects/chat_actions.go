package projects

import (
	"context"
	"fmt"
	myui "github.com/egoist/mygo/ui"
	"maps"
	"os"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) submitChatComposer(s *state.App, repo *RepoEntry, sessionID string) {
	draft := strings.TrimSpace(pg.ChatDraft.Get())
	if cmd, ok := extractDirectBashCommand(draft); ok {
		pg.runMachineBashRPC(s, repo, sessionID, cmd)
		return
	}
	if sq, ok := chat.SlashQuery(draft); ok && sq != "" {
		cmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			pg.executeSlashItem(s, repo, sessionID, matches[0])
			return
		}
	}
	ui := pg.activeUI()
	ui.HistoryIdx = 0
	ui.HistorySavedDraft = ""
	pg.HistoryRecalled = ""
	targetKey := pg.sessionKeyForRepoSessionLocked(repo, sessionID)
	attIDs, attNames := pg.readComposerAttachmentsForKeyLocked(targetKey)
	if draft == "" && len(attIDs) == 0 {
		return
	}
	effs := pg.stepTurnLocked(targetKey, turnEvent{
		Kind: turnEvSubmitPrompt,
		Prompt: chat.QueuedPrompt{
			Text:        draft,
			Attachments: attIDs,
			AttachNames: attNames,
		},
	})
	pg.jumpChatFeedToLatest()
	pg.runTurnEffects(s, repo, sessionID, targetKey, effs, false)
}

func (pg *Page) selectChatAgent(s *state.App, agentID, runtimeID string) {
	var activeSID string
	var prevTabRuntime string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			activeSID = sw.SessionID()
			prevTabRuntime = sw.Runtime
		}
	}
	ui := pg.activeUI()
	prevAgentID := ui.ActiveAgentID
	prevRuntime := ui.ActiveRuntime
	prevUserPicked := ui.UserPickedRuntime
	prevModel := ui.ActiveModel
	prevEffort := ui.ActiveEffort
	prevPerm := ui.ActivePermissionMode

	runtimeChanged := runtimeID != "" && !sameRuntimeID(prevRuntime, runtimeID)
	if runtimeChanged && activeSID != "" && pg.isSessionBusyLocked(activeSID) {
		return
	}

	ui.ActiveAgentID = agentID
	if runtimeID != "" {
		ui.ActiveRuntime = runtimeID
		ui.UserPickedRuntime = true
		if ui.ActivePermissionMode == "" || ui.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
			ui.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
		}

		var dm, defEffort string
		for _, rt := range pg.Runtimes {
			if sameRuntimeID(rt.Id, runtimeID) {
				dm = defaultModelForRuntimeInfo(rt)
				defEffort = defaultEffortForRuntimeModel(rt, dm)
				break
			}
		}
		if runtimeChanged || ui.ActiveModel == "" {
			ui.ActiveModel = dm
			ui.ActiveEffort = defEffort
		}
		if repo := pg.activeRepoLocked(); repo != nil {
			if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
				sw.Runtime = runtimeID
			}
		}
	}

	nextRuntime := ui.ActiveRuntime
	nextModel := ui.ActiveModel
	nextEffort := ui.ActiveEffort
	nextPerm := ui.ActivePermissionMode
	var lastSeq int64
	if activeSID != "" && len(pg.SessionEvents[activeSID]) > 0 {
		lastSeq = pg.SessionEvents[activeSID][len(pg.SessionEvents[activeSID])-1].Seq
	}

	if pg.ModelSearch != nil {
		pg.ModelSearch.Set("")
	}

	if runtimeChanged && activeSID != "" && s != nil && s.Bridge != nil {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		req := protocol.SessionSetConfigInput{
			Id:      activeSID,
			Runtime: &nextRuntime,
			Model:   &nextModel,
			Effort:  &nextEffort,
		}
		if nextPerm != "" {
			req.PermissionMode = &nextPerm
		}
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, req); err != nil {
			ui.ActiveAgentID = prevAgentID
			ui.ActiveRuntime = prevRuntime
			ui.UserPickedRuntime = prevUserPicked
			ui.ActiveModel = prevModel
			ui.ActiveEffort = prevEffort
			ui.ActivePermissionMode = prevPerm
			if repo := pg.activeRepoLocked(); repo != nil {
				if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sw.SessionID() == activeSID {
					sw.Runtime = prevTabRuntime
				}
			}
			s.NotifyError(locales.ChatAgent(), err)
			pg.bump(s)
			return
		}
		if lastSeq > 0 {
			pg.fetchSessionEventsDeltaAndWake(s, activeSID, lastSeq)
		}
	}

	if runtimeID != "" {
		pg.refreshModelPicker(s, runtimeID, false)
	}
	pg.bump(s)
}

// selectChatModelRPC commits the model chosen from the picker. Browsing another
// provider/runtime is only a filter; when the chosen model lives in a different
// runtime this is the single point that switches runtime + model atomically.
func (pg *Page) selectChatModelRPC(s *state.App, sessionID, runtimeID, modelID string) {
	pg.selectChatModelRPCWithAgent(s, sessionID, "", runtimeID, modelID)
}

func (pg *Page) selectChatModelRPCWithAgent(s *state.App, sessionID, agentID, runtimeID, modelID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevRuntime, prevAgentID := ui.ActiveRuntime, ui.ActiveAgentID
	prevUserPicked := ui.UserPickedRuntime
	prevModel, prevEffort := ui.ActiveModel, ui.ActiveEffort
	prevPerm := ui.ActivePermissionMode

	runtimeChanged := runtimeID != "" && !sameRuntimeID(prevRuntime, runtimeID)
	if runtimeChanged && sessionID != "" && pg.isSessionBusyLocked(sessionID) {
		return
	}
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	pg.ModelPickerAgentID = ""
	pg.ModelPickerRuntime = ""

	var prevTabRuntime string
	if runtimeChanged {
		prevTabRuntime = pg.applySessionRuntimeLocked(ui, prevRuntime, runtimeID)
	}
	targetRuntime := runtimeID
	if targetRuntime == "" {
		targetRuntime = ui.ActiveRuntime
	}
	if trimmedAgent := strings.TrimSpace(agentID); trimmedAgent != "" {
		ui.ActiveAgentID = trimmedAgent
	} else if runtimeChanged || strings.TrimSpace(ui.ActiveAgentID) == "" {
		ui.ActiveAgentID = targetRuntime
	}
	currentEffort := prevEffort
	if runtimeChanged {
		currentEffort = ""
	}
	_, levels := runtimeModelsFor(pg.Runtimes, targetRuntime, modelID)
	nextEffort := modelEffort(pg.Runtimes, targetRuntime, modelID, currentEffort, levels)
	ui.ActiveEffort = nextEffort
	ui.ActiveModel = modelID

	if s != nil && s.Bridge != nil && sessionID != "" {
		req := protocol.SessionSetConfigInput{
			Id:    sessionID,
			Model: new(modelID),
		}
		if runtimeChanged {
			rt := targetRuntime
			req.Runtime = &rt
			req.Effort = new(nextEffort)
			if ui.ActivePermissionMode != prevPerm && ui.ActivePermissionMode != "" {
				pm := ui.ActivePermissionMode
				req.PermissionMode = &pm
			}
		} else if prevEffort != nextEffort {
			req.Effort = new(nextEffort)
		}
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, req); err != nil {
			ui.ActiveRuntime = prevRuntime
			ui.ActiveAgentID = prevAgentID
			ui.UserPickedRuntime = prevUserPicked
			ui.ActiveModel = prevModel
			ui.ActiveEffort = prevEffort
			ui.ActivePermissionMode = prevPerm
			if runtimeChanged {
				if repo := pg.activeRepoLocked(); repo != nil {
					if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
						sw.Runtime = prevTabRuntime
					}
				}
			}
			s.NotifyError(locales.CommonModel(), err)
			pg.bump(s)
			return
		}
	}
	if runtimeChanged && runtimeID != "" {
		pg.refreshModelPicker(s, runtimeID, false)
	}
	pg.bump(s)
}

// applySessionRuntimeLocked switches the session's runtime, resets the permission mode to the
// runtime default when it was still inherited, and mirrors the change onto the workspace tab.
func (pg *Page) applySessionRuntimeLocked(ui *SessionUIState, prevRuntime, runtimeID string) string {
	ui.ActiveRuntime = runtimeID
	ui.ActiveAgentID = runtimeID
	ui.UserPickedRuntime = true
	if ui.ActivePermissionMode == "" || ui.ActivePermissionMode == defaultPermissionModeForRuntime(prevRuntime) {
		ui.ActivePermissionMode = defaultPermissionModeForRuntime(runtimeID)
	}
	var prevTabRuntime string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			prevTabRuntime = sw.Runtime
			sw.Runtime = runtimeID
		}
	}
	return prevTabRuntime
}

func (pg *Page) selectChatEffortRPC(s *state.App, sessionID, effort string) {
	if pg.ModelMenuSig != nil {
		pg.ModelMenuSig.Set(false)
	}
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevEffort := ui.ActiveEffort
	ui.ActiveEffort = effort

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(effort),
		}); err != nil {
			ui.ActiveEffort = prevEffort
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) selectPermissionModeRPC(s *state.App, sessionID string, mode protocol.SessionPermissionMode) {
	if pg.ModeMenuSig != nil {
		pg.ModeMenuSig.Set(false)
	}
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevMode := ui.ActivePermissionMode
	ui.ActivePermissionMode = mode

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:             sessionID,
			PermissionMode: new(mode),
		}); err != nil {
			ui.ActivePermissionMode = prevMode
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) toggleUserQuestionsRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	prevOff := ui.DisableUserQuestions
	nextOff := !prevOff
	ui.DisableUserQuestions = nextOff

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		nextOn := !nextOff
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:            sessionID,
			UserQuestions: &nextOn,
		}); err != nil {
			ui.DisableUserQuestions = prevOff
			s.NotifyError(locales.ChannelsError(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func (pg *Page) forwardAssistantMessageRPC(s *state.App, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" || s == nil || s.Bridge == nil {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	err := s.Bridge.CallVoid(ctx, protocol.OpChannelMessageSend, protocol.SayRequest{
		Id:   "general",
		Text: clean,
	})
	if err != nil {
		pg.SessionStatusNotice = err.Error()
	} else {
		pg.SessionStatusNotice = locales.ChatForwardedToGeneral()
	}
	pg.bump(s)
}

func (pg *Page) cycleChatModelRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	modelOpts, _ := runtimeModelsFor(pg.Runtimes, ui.ActiveRuntime, ui.ActiveModel)
	models := make([]string, 0, len(modelOpts))
	for _, m := range modelOpts {
		if m.ID != "" {
			models = append(models, m.ID)
		}
	}
	if len(models) == 0 {
		return
	}
	next := models[0]
	for i, m := range models {
		if m == ui.ActiveModel {
			next = models[(i+1)%len(models)]
			break
		}
	}
	pg.selectChatModelRPC(s, sessionID, ui.ActiveRuntime, next)
}

func (pg *Page) cycleChatEffortRPC(s *state.App, sessionID string) {
	ui := pg.sessionUIOrActiveLocked(sessionID)
	_, levels := runtimeModelsFor(pg.Runtimes, ui.ActiveRuntime, ui.ActiveModel)
	if len(levels) == 0 {
		return
	}
	next := levels[0]
	for i, lv := range levels {
		if lv == ui.ActiveEffort {
			next = levels[(i+1)%len(levels)]
			break
		}
	}
	prevEffort := ui.ActiveEffort
	ui.ActiveEffort = next
	pg.SessionStatusNotice = fmt.Sprintf("%s: %s", locales.ChatThoughtLevel(), next)

	if s != nil && s.Bridge != nil && sessionID != "" {
		ctx, cancel := rpcTimeoutCtx()
		defer cancel()
		if _, err := s.Bridge.Call(ctx, protocol.OpSessionSetConfig, protocol.SessionSetConfigInput{
			Id:     sessionID,
			Effort: new(next),
		}); err != nil {
			ui.ActiveEffort = prevEffort
			pg.SessionStatusNotice = ""
			s.NotifyError(locales.ChatThoughtLevel(), err)
			pg.bump(s)
			return
		}
	}
	pg.bump(s)
}

func isDictationActive(s *state.App) bool {
	return s != nil && s.DictationState().Active()
}

func (pg *Page) toggleVoiceDictate(s *state.App) {
	if s == nil {
		return
	}
	_, sid := pg.activeSessionTarget()
	owner := "projects:draft"
	if sid != "" {
		owner = "projects:" + sid
	}
	s.ToggleDictation(owner, func(text string) { pg.insertDictatedText(s, sid, text) })
	pg.bumpDomains(s, DomainComposer)
}

func (pg *Page) cancelVoiceDictate(s *state.App) {
	if s != nil {
		s.CancelDictation()
	}
	pg.bumpDomains(s, DomainComposer)
}

// insertDictatedText routes finalized speech text through the native text editor
// so the entire dictated utterance is a single Cmd+Z undo step.
func (pg *Page) insertDictatedText(s *state.App, sid, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if _, activeSID := pg.activeSessionTarget(); sid != "" && activeSID != sid {
		return
	}
	if input, draft := pg.ux.ComposerInputRef, pg.ChatDraft.Peek(); input != nil && input.Valid() {
		start, end := input.TextSelection()
		prefix := ""
		if start > 0 {
			runes := []rune(draft)
			if start <= len(runes) && runes[start-1] <= 127 && runes[start-1] != ' ' && runes[start-1] != '\n' && []rune(text)[0] <= 127 {
				prefix = " "
			}
		}
		input.ReplaceText(start, end, prefix+text)
		input.Focus()
	} else if strings.TrimSpace(draft) == "" {
		pg.ChatDraft.Set(text)
		pg.recordActiveDraftChanged(s, text)
	} else {
		pg.ChatDraft.Set(draft + " " + text)
		pg.recordActiveDraftChanged(s, pg.ChatDraft.Peek())
	}
	pg.bumpDomains(s, DomainComposer)
}

// SnapshotChatUI returns a snapshot of `/projects` Agent ChatUI state.
func (pg *Page) SnapshotChatUI() ChatSnapshot {
	if pg == nil {
		return ChatSnapshot{}
	}
	pg.drainPendingPolledEvents(nil)
	var sid string
	if repo := pg.activeRepoLocked(); repo != nil {
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
			sid = sw.SessionID()
		}
	}
	ui := pg.activeUI()
	exp := make(map[string]bool, len(ui.ChatExpandedKeys))
	maps.Copy(exp, ui.ChatExpandedKeys)
	return ChatSnapshot{
		ActiveSessionID: sid,
		ActiveRuntime:   ui.ActiveRuntime,
		ActiveModel:     ui.ActiveModel,
		ActiveEffort:    ui.ActiveEffort,
		PermissionMode:  ui.ActivePermissionMode,
		Draft:           pg.ChatDraft.Get(),
		EventCount:      len(pg.SessionEvents[sid]),
		AttachCount:     len(ui.PendingAttachments),
		AttachIDs:       append([]string(nil), ui.PendingAttachments...),
		TelemetryOpen:   pg.TelemetryOpenSig != nil && pg.TelemetryOpenSig.Peek(),
		TaskHudOpen:     ui.TaskHudOpen,
		SwarmOpen:       ui.SwarmOpen,
		SwarmTab:        ui.SwarmTab,
		SwarmMember:     ui.SwarmSelectedMember,
		VoiceRecording:  pg.lastDictationActive,
		StatusNotice:    pg.SessionStatusNotice,
		ExpandedKeys:    exp,
		ResolvedCount:   len(pg.ResolvedRequests),
	}
}

type clearedDraftSnapshot struct {
	SessionKey             SessionUIKey
	Draft                  string
	AttachIDs, AttachNames []string
	Queued                 []chat.QueuedPrompt
	Snippets               []chat.PastedSnippet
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
	CompactedSessionID  string
	ChangeGroupExpanded map[string]bool
	FileFocusPath       string
	FileFocusLine       int
	RightHubScrolls     map[string]*myui.ScrollState
	LocalPromptHistory  map[repoSessionKey][]string
	ComposerInputRef    *myui.TextAreaElement
	EscStopArmedUntil   time.Time
	LastNonSlashDraft   string
	LastClearedDraft    *clearedDraftSnapshot
	LastArchivedSession *archivedSessionSnapshot
	DiscardUndoStack    []discardFileSnapshot
	PastedSnippets      map[SessionUIKey][]chat.PastedSnippet
	NextSnippetSeq      int
}

func chatPermissionTriggerTooltip(mode protocol.SessionPermissionMode) string {
	return chat.PermissionTriggerTooltip(string(mode))
}

func chatThoughtLevelMeta(effort string) (label, shortDesc, fullTip string) {
	return chat.ThoughtLevelMeta(effort)
}

func chatModelTriggerTooltip(modelLabel, effort string) string {
	return chat.ModelTriggerTooltip(modelLabel, effort)
}

func (pg *Page) composerSentCount(opts chatComposerOptions) int {
	local := pg.ux.SentMessageCount
	return max(local, opts.Telemetry.Turns)
}

func renderComposerShortcutHint(p design.Palette, s *state.App, pg *Page, opts chatComposerOptions) {
	hintOpen := pg.ux.ShortcutHintOpen
	chat.ShortcutHint(p, opts.Working, pg.composerSentCount(opts), hintOpen, nil, func() {
		pg.ux.ShortcutHintOpen = !pg.ux.ShortcutHintOpen
		pg.bump(s)
	})
}

func rankMentionFilesGitFirst(treeFiles []chat.MentionFileItem, openTabs []chat.MentionTabHint, changes []GitChange, agents []protocol.Agent) ([]chat.MentionFileItem, map[string]string) {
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

func (pg *Page) activeSnippetKeyLocked() SessionUIKey {
	if !pg.ActiveSessionUIKey.IsEmpty() {
		return pg.ActiveSessionUIKey
	}
	if key := pg.activeSessionKeyLocked(); !key.IsEmpty() {
		return key
	}
	return defaultSessionKey()
}

func (pg *Page) appendSnippetLocked(item chat.PastedSnippet) {
	if pg.ux.PastedSnippets == nil {
		pg.ux.PastedSnippets = make(map[SessionUIKey][]chat.PastedSnippet)
	}
	pg.ux.NextSnippetSeq++
	item.ID = fmt.Sprintf("snip-%d", pg.ux.NextSnippetSeq)
	key := pg.activeSnippetKeyLocked()
	pg.ux.PastedSnippets[key] = append(pg.ux.PastedSnippets[key], item)
}

func (pg *Page) handleSmartPaste(s *state.App, pastedText string) bool {
	if kind, title, url, ok := chat.ParseGitHubPRIssueURL(pastedText); ok {
		pg.appendSnippetLocked(chat.PastedSnippet{Kind: kind, Title: title, Preview: url, Content: url, URL: url, Lines: 1})
		pg.bump(s)
		return true
	}
	if kind, lineCount, preview, ok := chat.ClassifyPastedCodeOrStack(pastedText); ok {
		title := locales.ProjectsPasteCodeSnippet(lineCount)
		if kind == "stack" {
			title = locales.ProjectsPasteStackTrace(lineCount)
		}
		pg.appendSnippetLocked(chat.PastedSnippet{Kind: kind, Title: title, Preview: preview, Content: pastedText, Lines: lineCount})
		pg.bump(s)
		return true
	}
	return false
}

func (pg *Page) activePastedSnippets() []chat.PastedSnippet {
	return append([]chat.PastedSnippet(nil), pg.ux.PastedSnippets[pg.activeSnippetKeyLocked()]...)
}

func (pg *Page) recordLocalPromptHistoryLocked(repo *RepoEntry, sid, text string) {
	clean := strings.TrimSpace(text)
	if clean == "" {
		return
	}
	key := sessionDraftKey(repo, sid)
	if pg.ux.LocalPromptHistory == nil {
		pg.ux.LocalPromptHistory = make(map[repoSessionKey][]string)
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

func (pg *Page) handleComposerHistoryKey(inp *myui.TextAreaElement, ev myui.TextKey, draft string, opts chatComposerOptions) bool {
	if (ev.Key != myui.KeyUp && ev.Key != myui.KeyDown) || ev.Mods != 0 {
		return false
	}
	_, caret := inp.TextSelection()
	caret = max(0, min(caret, len(draft)))
	onFirstLine := !strings.Contains(draft[:caret], "\n")
	onLastLine := !strings.Contains(draft[caret:], "\n")

	ui := pg.activeUI()
	histActive := ui.HistoryIdx > 0 && draft == pg.HistoryRecalled
	if ui.HistoryIdx > 0 && draft != pg.HistoryRecalled {
		ui.HistoryIdx, pg.HistoryRecalled = 0, ""
	}
	userMsgs := pg.collectSessionPromptHistoryLocked(opts.Repo, opts.SessionID)
	if len(userMsgs) == 0 || (strings.TrimSpace(draft) != "" && !histActive) {
		return false
	}
	var val string
	changed := false
	if ev.Key == myui.KeyUp && (onFirstLine || histActive) {
		if ui.HistoryIdx == 0 {
			ui.HistorySavedDraft = draft
		}
		if ui.HistoryIdx < len(userMsgs) {
			ui.HistoryIdx++
			val = userMsgs[len(userMsgs)-ui.HistoryIdx]
			pg.HistoryRecalled, changed = val, true
		}
	} else if ev.Key == myui.KeyDown && ui.HistoryIdx > 0 && (onLastLine || histActive) {
		ui.HistoryIdx--
		if ui.HistoryIdx == 0 {
			val, ui.HistorySavedDraft, pg.HistoryRecalled = ui.HistorySavedDraft, "", ""
		} else {
			val = userMsgs[len(userMsgs)-ui.HistoryIdx]
			pg.HistoryRecalled = val
		}
		changed = true
	}
	if changed {
		ui.Draft = val
		pg.ChatDraft.Set(val)
		return true
	}
	return false
}

func (pg *Page) focusComposerInput() {
	el := pg.ux.ComposerInputRef
	if el != nil && el.Valid() {
		el.Focus()
	}
}

func (pg *Page) isComposerFocused() bool {
	if pg == nil || pg.ComposerFocusedSig == nil {
		return false
	}
	return pg.ComposerFocusedSig.Peek()
}

func (pg *Page) isEscStopArmed() bool {
	return !pg.ux.EscStopArmedUntil.IsZero() && time.Now().Before(pg.ux.EscStopArmedUntil)
}

func (pg *Page) handleComposerEscapeStop(s *state.App) bool {
	opts := pg.snapshotComposerOptions(s)
	if !opts.Working || opts.SessionID == "" {
		return false
	}
	now := time.Now()
	if !pg.ux.EscStopArmedUntil.IsZero() && now.Before(pg.ux.EscStopArmedUntil) {
		pg.ux.EscStopArmedUntil = time.Time{}
		pg.stopSessionRPC(s, opts.SessionID)
		return true
	}
	pg.ux.EscStopArmedUntil = now.Add(1500 * time.Millisecond)
	pg.bump(s)
	if s != nil && s.IsLiveUI() {
		s.Tasks().Go("esc-stop-disarm", func(ctx context.Context) {
			timer := time.NewTimer(1600 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
			case <-timer.C:
				pg.onMain(s, func() {
					expired := !pg.ux.EscStopArmedUntil.IsZero() && !time.Now().Before(pg.ux.EscStopArmedUntil)
					if expired {
						pg.ux.EscStopArmedUntil = time.Time{}
						pg.bump(s)
					}
				})
			}
		})
	}
	return true
}

func (pg *Page) cyclePermissionModeUX(s *state.App) {
	modes := []protocol.SessionPermissionMode{
		protocol.SessionPermissionModeBypass,
		protocol.SessionPermissionModeAcceptEdits,
		protocol.SessionPermissionModeAsk,
		protocol.SessionPermissionModePlan,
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

func (pg *Page) submitComposerWithUX(s *state.App, repo *RepoEntry, sessionID string) {
	rawDraft := strings.TrimSpace(pg.ChatDraft.Peek())
	if sq, ok := chat.SlashQuery(rawDraft); ok && sq != "" {
		cmds := append([]SessionSlashCommand(nil), pg.SlashCommands...)
		matches := SlashItems(cmds, sq)
		if len(matches) > 0 && strings.EqualFold(matches[0].Name, sq) && matches[0].Action != "" {
			pg.executeSlashItemWithUX(s, repo, sessionID, matches[0])
			return
		}
	}
	if pg.trySubmitCrewSteer(s, sessionID, rawDraft) {
		return
	}
	key := pg.activeSnippetKeyLocked()
	snips := append([]chat.PastedSnippet(nil), pg.ux.PastedSnippets[key]...)
	if len(snips) > 0 {
		delete(pg.ux.PastedSnippets, key)
	}

	quoteText, quoteSource := consumeComposerQuote(pg, sessionID)
	if quoteText != "" {
		quoted := "> " + strings.ReplaceAll(quoteText, "\n", "\n> ")
		if quoteSource != "" {
			quoted = fmt.Sprintf("> [%s]\n%s", quoteSource, quoted)
		}
		if rawDraft != "" {
			rawDraft = quoted + "\n\n" + rawDraft
		} else {
			rawDraft = quoted
		}
		pg.ChatDraft.Set(rawDraft)
	}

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
		pg.recordLocalPromptHistoryLocked(repo, sessionID, finalDraft)
		pg.ux.SentMessageCount++
		pg.ux.LastNonSlashDraft = ""
	}
	pg.submitChatComposer(s, repo, sessionID)
}

func (pg *Page) executeSlashItemWithUX(s *state.App, repo *RepoEntry, sessionID string, item chat.SlashItem) {
	if item.Action == slashActionClear {
		pg.clearDraftWithUndo(s, repo)
		return
	}
	pg.executeSlashItem(s, repo, sessionID, item)
}

func (pg *Page) clearDraftWithUndo(s *state.App, _ *RepoEntry) {
	curDraft := pg.ChatDraft.Peek()
	savedDraft := curDraft
	if strings.HasPrefix(strings.TrimSpace(savedDraft), "/") && pg.ux.LastNonSlashDraft != "" {
		savedDraft = pg.ux.LastNonSlashDraft
	}
	activeKey := pg.activeSnippetKeyLocked()
	ui := pg.activeUI()
	snap := clearedDraftSnapshot{
		SessionKey:  activeKey,
		Draft:       savedDraft,
		AttachIDs:   append([]string(nil), ui.PendingAttachments...),
		AttachNames: append([]string(nil), ui.PendingAttachNames...),
		Queued:      pg.queuedPromptsForKeyLocked(activeKey),
		Snippets:    append([]chat.PastedSnippet(nil), pg.ux.PastedSnippets[activeKey]...),
	}
	hasContent := strings.TrimSpace(snap.Draft) != "" || len(snap.AttachIDs) > 0 || len(snap.Queued) > 0 || len(snap.Snippets) > 0
	if hasContent {
		pg.ux.LastClearedDraft = &snap
	}
	_ = pg.stepTurnLocked(activeKey, turnEvent{Kind: turnEvClearQueue})
	pg.ux.LastNonSlashDraft = ""
	delete(pg.ux.PastedSnippets, activeKey)
	ui.Draft, ui.PendingAttachments, ui.PendingAttachNames = "", nil, nil
	ui.EditingSeq, ui.EditingPreview = 0, ""
	pg.SessionStatusNotice = locales.ChatClearedDraft()
	clearComposerQuote(pg)

	pg.ChatDraft.Set("")
	if hasContent && s != nil {
		title := locales.SettingsDraftCleared()
		body := design.TruncateRunes(strings.ReplaceAll(strings.TrimSpace(snap.Draft), "\n", " "), 42)
		captured := snap
		s.NotifyUndo(title, body, "", 5*time.Second, func() { pg.restoreClearedDraft(s, captured) })
	}
	pg.bump(s)
}

func (pg *Page) restoreClearedDraft(s *state.App, snap clearedDraftSnapshot) {
	var ui *SessionUIState
	if !snap.SessionKey.IsEmpty() && pg.SessionUI != nil && pg.SessionUI[snap.SessionKey] != nil {
		ui = pg.SessionUI[snap.SessionKey]
	} else {
		ui = pg.activeUI()
	}
	ui.Draft = snap.Draft
	ui.PendingAttachments = append([]string(nil), snap.AttachIDs...)
	ui.PendingAttachNames = append([]string(nil), snap.AttachNames...)
	if !snap.SessionKey.IsEmpty() {
		pg.ensureTurnFactsMapLocked()
		f := pg.TurnFacts[snap.SessionKey]
		f.Queue = cloneQueuedPromptSlice(snap.Queued)
		pg.TurnFacts[snap.SessionKey] = f
	}
	if len(snap.Snippets) > 0 {
		if pg.ux.PastedSnippets == nil {
			pg.ux.PastedSnippets = make(map[SessionUIKey][]chat.PastedSnippet)
		}
		pg.ux.PastedSnippets[snap.SessionKey] = append([]chat.PastedSnippet(nil), snap.Snippets...)
	}
	pg.SessionStatusNotice = ""
	if pg.ChatDraft != nil {
		pg.ChatDraft.Set(snap.Draft)
	}
	pg.bump(s)
}
