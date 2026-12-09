package views

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/gui/components/biz/chat"
	"vibevalley.dev/vibevalley/locales"
)

// MergeSessionToolResults merges separate persisted `tool/result` events back onto their matching
// `tool/call` events (populating Ok and Output without mutating the caller's slice) while preserving
// all events in order so duration, telemetry, and prompt helpers keep full fidelity.
func MergeSessionToolResults(events []protocol.SessionEvent) []protocol.SessionEvent {
	if len(events) == 0 {
		return events
	}
	var resultsByCall map[int64]protocol.SessionEvent
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolResult && ev.Call != nil && *ev.Call > 0 {
			if resultsByCall == nil {
				resultsByCall = make(map[int64]protocol.SessionEvent)
			}
			resultsByCall[*ev.Call] = ev
		}
	}
	if len(resultsByCall) == 0 {
		return events
	}
	out := make([]protocol.SessionEvent, len(events))
	copy(out, events)
	for i := range out {
		ev := &out[i]
		if ev.Type != protocol.SessionEventTypeToolCall || ev.Seq <= 0 {
			continue
		}
		res, ok := resultsByCall[ev.Seq]
		if !ok {
			continue
		}
		if ev.Ok == nil {
			if res.Ok != nil {
				v := *res.Ok
				ev.Ok = &v
			} else {
				v := true
				ev.Ok = &v
			}
		}
		if ev.Output == nil || *ev.Output == "" {
			if res.Output != nil && *res.Output != "" {
				v := *res.Output
				ev.Output = &v
			} else if res.Text != "" {
				v := res.Text
				ev.Output = &v
			}
		}
	}
	return out
}

func isRenderableChatFeedStep(ev protocol.SessionEvent) bool {
	switch ev.Type {
	case protocol.SessionEventTypeUserMessage,
		protocol.SessionEventTypeAssistantMessage,
		protocol.SessionEventTypeAssistantThinking,
		protocol.SessionEventTypeToolCall,
		protocol.SessionEventTypeContextCompacted,
		protocol.SessionEventTypeMemoryRecalled,
		protocol.SessionEventTypeRunError,
		protocol.SessionEventTypeHookNotice,
		protocol.SessionEventTypeLlmRetry,
		protocol.SessionEventTypePermissionResolved,
		protocol.SessionEventTypeInteractionResolved:
		return true
	case protocol.SessionEventTypeRunEnd:
		return ev.IsFailure()
	default:
		return false
	}
}

// BuildChatFeedEntries projects raw SessionEvents into stable chronological ChatFeedEntries:
//   - Merges separate tool/result rows onto their matching tool/call and skips non-renderable bookkeeping events.
//   - Nested child tool calls (`ev.Under != nil`) render inside their parent ToolCallRow tree.
//   - Every top-level renderable step (user message, thinking, tool call, assistant message, notice)
//     stays a stable 1-for-1 row without dynamic expand/merge grouping oscillation.
func BuildChatFeedEntries(events []protocol.SessionEvent) []ChatFeedEntry {
	normalized := MergeSessionToolResults(events)
	presentToolSeqs := make(map[int64]bool)
	for _, ev := range normalized {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Seq > 0 {
			presentToolSeqs[ev.Seq] = true
		}
	}
	out := make([]ChatFeedEntry, 0, len(normalized))
	for _, ev := range normalized {
		if !isRenderableChatFeedStep(ev) {
			continue
		}
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Under != nil && presentToolSeqs[*ev.Under] {
			continue
		}
		cp := ev
		out = append(out, ChatFeedEntry{Step: &cp})
	}
	return out
}

func (st *projectsViewState) markSessionEventsLoadedLocked(sessionID string) bool {
	if st.SessionEventsLoaded == nil {
		st.SessionEventsLoaded = make(map[string]bool)
	}
	firstLoad := !st.SessionEventsLoaded[sessionID]
	st.SessionEventsLoaded[sessionID] = true
	return firstLoad
}

func (st *projectsViewState) loadSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil {
		return
	}
	if len(reply.Payload) == 0 {
		st.mu.Lock()
		st.markSessionEventsLoadedLocked(sessionID)
		st.mu.Unlock()
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	st.mu.Lock()
	st.markSessionEventsLoadedLocked(sessionID)
	if len(page.Events) > 0 {
		st.SessionEvents[sessionID] = page.Events
		st.SessionHasMore[sessionID] = page.HasMore
		if page.OldestSeq != nil && *page.OldestSeq > 0 {
			st.SessionOldestSeq[sessionID] = *page.OldestSeq
		} else {
			st.SessionOldestSeq[sessionID] = page.Events[0].Seq
		}
	}
	st.mu.Unlock()
	reconcileOptimisticMessages(st, sessionID, page.Events)
}

func (st *projectsViewState) loadEarlierSessionEventsRPC(s *shell.Shell, sessionID string) {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	st.mu.Lock()
	oldest := st.SessionOldestSeq[sessionID]
	if oldest <= 0 {
		if existing := st.SessionEvents[sessionID]; len(existing) > 0 {
			oldest = existing[0].Seq
		}
	}
	st.mu.Unlock()
	if oldest <= 1 {
		return
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(200)
	reply, err := s.Bridge.Call(ctx, protocol.EndpointSessionEventList.Op(), protocol.SessionEventListInput{
		Id:        sessionID,
		BeforeSeq: &oldest,
		Limit:     &limit,
	})
	if err != nil || len(reply.Payload) == 0 {
		return
	}
	var page protocol.SessionEventPage
	if json.Unmarshal(reply.Payload, &page) != nil {
		return
	}
	st.mu.Lock()
	if len(page.Events) > 0 {
		existing := st.SessionEvents[sessionID]
		seen := make(map[int64]bool, len(page.Events)+len(existing))
		merged := make([]protocol.SessionEvent, 0, len(page.Events)+len(existing))
		for _, ev := range page.Events {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		for _, ev := range existing {
			if !seen[ev.Seq] {
				seen[ev.Seq] = true
				merged = append(merged, ev)
			}
		}
		st.SessionEvents[sessionID] = merged
		st.SessionOldestSeq[sessionID] = merged[0].Seq
	}
	st.SessionHasMore[sessionID] = page.HasMore
	if page.OldestSeq != nil && *page.OldestSeq > 0 {
		st.SessionOldestSeq[sessionID] = *page.OldestSeq
	}
	st.mu.Unlock()
	st.bump(s)
}

// InjectProjectsChatStateForTest seeds session events and swarm state into a headless test Workbench.
func InjectProjectsChatStateForTest(
	w *Workbench,
	s *shell.Shell,
	sessionID string,
	events []protocol.SessionEvent,
	swarm *protocol.SessionSwarmState,
	slashCmds []protocol.SessionSlashCommand,
) {
	st := projectsStateFor(w)
	st.mu.Lock()
	if repo := st.activeRepoLocked(); repo != nil {
		repo.Layout.EnsureSession(repo.Path)
		if sw := repo.Layout.ActiveSessionPtr(); sw != nil && sessionID != "" {
			sw.Chat.Kind.SessionID = sessionID
		}
	}
	if sessionID != "" && events != nil {
		st.SessionEvents[sessionID] = append([]protocol.SessionEvent(nil), events...)
		st.markSessionEventsLoadedLocked(sessionID)
	}
	if swarm != nil {
		st.SessionSwarms[sessionID] = swarm
	}
	if slashCmds != nil {
		st.SlashCommands = append([]protocol.SessionSlashCommand(nil), slashCmds...)
	}
	st.mu.Unlock()
	st.bump(s)
}

func chatPickLoc(zh bool, cn, en string) string {
	if zh {
		return cn
	}
	return en
}

// FormatToolNaturalSummary formats a single-line verb (`读`/`写`/`改`/`删`) + target path/summary for collapsed tool rows.
func FormatToolNaturalSummary(ev protocol.SessionEvent, pv ToolPreviewData, zh bool) (string, string) {
	actText := ""
	if ev.ActionText != nil {
		actText = *ev.ActionText
	}
	return chat.FormatToolNaturalSummary(actText, pv, zh)
}

// FormatThinkingDuration formats reasoning duration with decimal seconds for settled pills.
func FormatThinkingDuration(ms int64, zh bool) string {
	return chat.FormatThinkingDuration(ms, zh)
}

// PrepareSafeDisplayText safely wraps unbroken tokens >72 runes and optionally folds plain text over maxLines.
func PrepareSafeDisplayText(raw string, maxLines int, expanded bool) (string, int, bool) {
	return chat.PrepareSafeDisplayText(raw, maxLines, expanded)
}

// DetectedCodeBlock represents a fenced code block inside an assistant message.
type DetectedCodeBlock = chat.DetectedCodeBlock

// ExtractAssistantCodeBlocks scans Markdown fenced code blocks for shell/diff/file-path actions.
func ExtractAssistantCodeBlocks(md string) []DetectedCodeBlock {
	return chat.ExtractCodeBlocks(md)
}

// OutputFileLocation is a clickable file:line reference parsed from test/compiler output.
type OutputFileLocation = chat.OutputFileLocation

// ExtractOutputFileLocations extracts deduplicated `path/to/file.ext:line` references from tool output.
func ExtractOutputFileLocations(output string, limit int) []OutputFileLocation {
	return chat.ExtractOutputFileLocations(output, limit)
}

// NextStepSuggestion is a lightweight follow-up intent pill shown after a settled assistant turn.
type NextStepSuggestion = chat.NextStepSuggestion

// SuggestNextStepActions derives 1-2 contextual next-step pills from the trailing assistant turn.
func SuggestNextStepActions(entries []ChatFeedEntry, lastAssistant protocol.SessionEvent, repo *projectRepoEntry, zh bool) []NextStepSuggestion {
	edited, failed, startIdx := false, false, 0
	for i, e := range slices.Backward(entries) {
		if e.Step != nil && e.Step.Type == protocol.SessionEventTypeUserMessage {
			startIdx = i + 1
			break
		}
	}
	for i := startIdx; i < len(entries); i++ {
		if stp := entries[i].Step; stp != nil && stp.Type == protocol.SessionEventTypeToolCall {
			pv := BuildToolPreview(*stp)
			edited = edited || pv.Kind == ToolPreviewEdit
			failed = failed || pv.Failed
		}
	}
	if edited {
		return []NextStepSuggestion{
			{ID: "run-tests", Icon: "check", Label: chatPickLoc(zh, "运行测试并验证", "Run tests & verify"), Action: "send", Prompt: chatPickLoc(zh, "请运行相关测试并验证本次改动", "Run the relevant tests and verify these changes")},
			{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看 Git Diff", "Inspect Git Diff"), Action: "diff"},
		}
	}
	if failed {
		return []NextStepSuggestion{
			{ID: "fix-failure", Icon: "bug", Label: chatPickLoc(zh, "继续排查并修复", "Investigate & fix"), Action: "send", Prompt: chatPickLoc(zh, "请继续分析上述失败原因并完成修复", "Investigate the failure above and apply a fix")},
			{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看变更", "View Changes"), Action: "diff"},
		}
	}
	txt := lastAssistant.Text
	low := strings.ToLower(txt)
	if (strings.Contains(txt, "方案") || strings.Contains(txt, "步骤") || strings.Contains(low, "plan") || strings.Contains(low, "steps")) && strings.Contains(txt, "1.") && strings.Contains(txt, "2.") {
		return []NextStepSuggestion{
			{ID: "implement-plan", Icon: "play", Label: chatPickLoc(zh, "按方案开始实现", "Implement this plan"), Action: "send", Prompt: chatPickLoc(zh, "请按上述方案开始实现并运行测试验证", "Implement the plan above and verify with tests")},
			{ID: "check-risks", Icon: "warn", Label: chatPickLoc(zh, "检查边界风险", "Check edge cases"), Action: "draft", Prompt: chatPickLoc(zh, "请补充检查这个方案的边界条件和潜在风险", "Review edge cases and potential risks in this plan")},
		}
	}
	if repo != nil && len(repo.Changes) > 0 {
		return []NextStepSuggestion{{ID: "view-diff", Icon: "diff", Label: chatPickLoc(zh, "查看当前 Git Diff", "View Git Diff"), Action: "diff"}}
	}
	return nil
}

// ContextStarterCard is one context-aware empty-conversation starter card.
type ContextStarterCard = chat.StarterCard

// BuildContextStarterPrompts generates 3 workspace-aware starter intent cards.
func BuildContextStarterPrompts(repo *projectRepoEntry, issues []protocol.Issue, zh bool) []ContextStarterCard {
	var cards []ContextStarterCard
	if repo != nil && len(repo.Changes) > 0 {
		top := filepath.Base(repo.Changes[0].Path)
		cards = append(cards, ContextStarterCard{
			Icon:   "diff",
			Title:  chatPickLoc(zh, fmt.Sprintf("审查 %d 个改动（%s）", len(repo.Changes), projectsTruncateRunes(top, 18)), fmt.Sprintf("Review %d changes (%s)", len(repo.Changes), projectsTruncateRunes(top, 18))),
			Prompt: chatPickLoc(zh, fmt.Sprintf("请审查当前工作区 %d 个未提交改动（重点看 @%s），指出潜在风险并运行相关测试。", len(repo.Changes), repo.Changes[0].Path), fmt.Sprintf("Review the %d uncommitted changes (starting with @%s) and flag any risks.", len(repo.Changes), repo.Changes[0].Path)),
		})
	}
	for _, iss := range issues {
		if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
			continue
		}
		cards = append(cards, ContextStarterCard{
			Icon:   "issues",
			Title:  chatPickLoc(zh, fmt.Sprintf("推进 #%d %s", iss.Number, projectsTruncateRunes(iss.Title, 18)), fmt.Sprintf("Work on #%d %s", iss.Number, projectsTruncateRunes(iss.Title, 18))),
			Prompt: chatPickLoc(zh, fmt.Sprintf("请结合当前仓库代码分析工单 #%d（%s），给出实现方案并开工。", iss.Number, iss.Title), fmt.Sprintf("Analyze issue #%d (%s) against the codebase and propose a plan.", iss.Number, iss.Title)),
		})
		break
	}
	if repo != nil && len(repo.CommitsList) > 0 && strings.TrimSpace(repo.CommitsList[0].Subject) != "" {
		subj := strings.TrimSpace(repo.CommitsList[0].Subject)
		cards = append(cards, ContextStarterCard{
			Icon:   "branch",
			Title:  chatPickLoc(zh, "跟进提交："+projectsTruncateRunes(subj, 18), "Follow up: "+projectsTruncateRunes(subj, 18)),
			Prompt: chatPickLoc(zh, fmt.Sprintf("基于最近提交「%s」，检查是否还有遗漏的测试、文档或边界问题。", subj), fmt.Sprintf("Check the latest commit (%q) for missing tests or edge cases.", subj)),
		})
	}
	for _, fb := range []ContextStarterCard{
		{Icon: "repos", Title: locales.ChatSummarizeThisRepositoryS(), Prompt: locales.ChatSummarizeThisRepositoryS()},
		{Icon: "diff", Title: locales.ChatReviewUncommittedGitChanges(), Prompt: locales.ChatReviewUncommittedGitChanges()},
		{Icon: "check", Title: locales.ChatRunTheTestSuite(), Prompt: locales.ChatRunTheTestSuite()},
	} {
		if len(cards) >= 3 {
			break
		}
		cards = append(cards, fb)
	}
	return cards[:min(3, len(cards))]
}
