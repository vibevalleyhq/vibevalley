package projects

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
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
		if ev.ToolMeta == nil || (ev.ToolMeta.ExitCode == nil && ev.Output != nil) {
			toolName, act, actText, inStr, outStr := "", "", "", "", ""
			if ev.Tool != nil {
				toolName = *ev.Tool
			}
			if ev.Action != nil {
				act = string(*ev.Action)
			}
			if ev.ActionText != nil {
				actText = *ev.ActionText
			}
			if ev.Input != nil {
				inStr = *ev.Input
			}
			if ev.Output != nil {
				outStr = *ev.Output
			}
			ev.ToolMeta = sessionmodel.ExtractToolMeta(toolName, act, actText, inStr, outStr, ev.Ok)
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
	case protocol.SessionEventTypeSubagentReport:
		return ev.SubagentReport != nil
	case protocol.SessionEventTypeSubagentActivity:
		return ev.SubagentActivity != nil
	case protocol.SessionEventTypeRunEnd:
		return ev.IsFailure()
	default:
		return false
	}
}

// BuildChatFeedEntries projects raw SessionEvents into stable chronological ChatFeedEntries:
//   - Merges separate tool/result rows onto their matching tool/call and skips non-renderable bookkeeping events.
//   - Suppresses a redundant failed `run/end` row when the same turn already emitted `run/error`.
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
	turnHasError := false
	for _, ev := range normalized {
		switch ev.Type {
		case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeSubagentReport, protocol.SessionEventTypeRunStart:
			turnHasError = false
		case protocol.SessionEventTypeRunError:
			turnHasError = true
		case protocol.SessionEventTypeRunEnd:
			suppress := ev.IsFailure() && turnHasError
			turnHasError = false
			if suppress {
				continue
			}
		}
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

func (pg *Page) markSessionEventsLoadedLocked(sessionID string) bool {
	if pg.SessionEventsStatus == nil {
		pg.SessionEventsStatus = make(map[string]state.AsyncStatus)
	}
	st := pg.SessionEventsStatus[sessionID]
	firstLoad := !st.Loaded
	st.Succeed("")
	pg.SessionEventsStatus[sessionID] = st
	return firstLoad
}

func (pg *Page) beginSessionEventsLoadingLocked(sessionID string) bool {
	if pg.SessionEventsStatus == nil {
		pg.SessionEventsStatus = make(map[string]state.AsyncStatus)
	}
	st := pg.SessionEventsStatus[sessionID]
	if !st.BeginLoad() {
		return false
	}
	pg.SessionEventsStatus[sessionID] = st
	return true
}

func (pg *Page) clearSessionEventsLoadingLocked(sessionID string) {
	if pg.SessionEventsStatus == nil {
		return
	}
	st := pg.SessionEventsStatus[sessionID]
	if !st.Busy() {
		return
	}
	if st.Loaded {
		st.Phase = state.AsyncReady
	} else {
		st.Phase = state.AsyncIdle
	}
	pg.SessionEventsStatus[sessionID] = st
}

func (pg *Page) loadSessionEventsRPC(s *state.App, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return false
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(500)
	page, err := s.Bridge.Call(ctx, protocol.OpSessionEventList, protocol.SessionEventListInput{
		Id:    sessionID,
		Limit: &limit,
	})
	if err != nil {
		return false
	}
	pg.markSessionEventsLoadedLocked(sessionID)
	if len(page.Events) > 0 {
		pg.SessionEvents[sessionID] = page.Events
		pg.SessionHasMore[sessionID] = page.HasMore
		if page.OldestSeq != nil && *page.OldestSeq > 0 {
			pg.SessionOldestSeq[sessionID] = *page.OldestSeq
		} else {
			pg.SessionOldestSeq[sessionID] = page.Events[0].Seq
		}
	}
	reconcileOptimisticMessages(pg, sessionID, page.Events)
	return !page.HasMore
}

func (pg *Page) isSessionLoadingEarlier(sessionID string) bool {
	if pg == nil || sessionID == "" {
		return false
	}
	return pg.SessionLoadingEarlier[sessionID]
}

func (pg *Page) oldestSeqForSession(sessionID string) int64 {
	oldest := pg.SessionOldestSeq[sessionID]
	if oldest <= 0 {
		if existing := pg.SessionEvents[sessionID]; len(existing) > 0 {
			oldest = existing[0].Seq
		}
	}
	return oldest
}

func (pg *Page) applyEarlierSessionEventsOnMain(sessionID string, page protocol.SessionEventPage) {
	existing := pg.SessionEvents[sessionID]
	prevLen := len(existing)
	if len(page.Events) > 0 {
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
		pg.SessionEvents[sessionID] = merged
		pg.SessionOldestSeq[sessionID] = merged[0].Seq
	}
	// Guard against runaway auto-load loops if server reports HasMore with 0 new events.
	if len(page.Events) == 0 || len(pg.SessionEvents[sessionID]) <= prevLen {
		pg.SessionHasMore[sessionID] = false
	} else {
		pg.SessionHasMore[sessionID] = page.HasMore
	}
	if page.OldestSeq != nil && *page.OldestSeq > 0 {
		pg.SessionOldestSeq[sessionID] = *page.OldestSeq
	}
}

func (pg *Page) loadEarlierSessionEventsAsync(s *state.App, sessionID string) {
	if pg == nil || s == nil || s.Bridge == nil || sessionID == "" {
		return
	}
	if pg.SessionLoadingEarlier == nil {
		pg.SessionLoadingEarlier = make(map[string]bool)
	}
	if pg.SessionLoadingEarlier[sessionID] || !pg.SessionHasMore[sessionID] {
		return
	}
	oldest := pg.oldestSeqForSession(sessionID)
	if oldest <= 1 {
		pg.SessionHasMore[sessionID] = false
		pg.bumpDomains(s, DomainFeed|DomainRightHub)
		return
	}
	pg.SessionLoadingEarlier[sessionID] = true
	pg.bumpDomains(s, DomainFeed)

	run := func(context.Context) {
		ctx, cancel := rpcTimeoutCtx()
		limit := int64(500)
		o := oldest
		page, err := s.Bridge.Call(ctx, protocol.OpSessionEventList, protocol.SessionEventListInput{
			Id:        sessionID,
			BeforeSeq: &o,
			Limit:     &limit,
		})
		cancel()
		pg.onMain(s, func() {
			delete(pg.SessionLoadingEarlier, sessionID)
			if err == nil {
				pg.applyEarlierSessionEventsOnMain(sessionID, page)
			}
			pg.bumpDomains(s, DomainFeed|DomainRightHub)
		})
	}
	if !platform.IsAppRunning() || !s.HasLiveWindow() {
		run(context.Background())
		return
	}
	pg.runBackgroundTask("chat-load-earlier-"+sessionID, run)
}

func (pg *Page) loadEarlierSessionEventsRPC(s *state.App, sessionID string) {
	if pg.fetchEarlierSessionEventsLocked(s, sessionID) {
		pg.bump(s)
	}
}

func (pg *Page) fetchEarlierSessionEventsLocked(s *state.App, sessionID string) bool {
	if s == nil || s.Bridge == nil || sessionID == "" {
		return false
	}
	oldest := pg.oldestSeqForSession(sessionID)
	if oldest <= 1 {
		pg.SessionHasMore[sessionID] = false
		return true
	}
	ctx, cancel := rpcTimeoutCtx()
	defer cancel()
	limit := int64(500)
	page, err := s.Bridge.Call(ctx, protocol.OpSessionEventList, protocol.SessionEventListInput{
		Id:        sessionID,
		BeforeSeq: &oldest,
		Limit:     &limit,
	})
	if err != nil {
		return false
	}
	pg.applyEarlierSessionEventsOnMain(sessionID, page)
	return true
}

// FormatToolNaturalSummary formats a single-line verb (`读`/`写`/`改`/`删`) + target path/summary for collapsed tool rows.
func FormatToolNaturalSummary(ev protocol.SessionEvent, pv chat.ToolPreviewData, zh bool) (string, string) {
	actText := ""
	if ev.ActionText != nil {
		actText = *ev.ActionText
	}
	return chat.FormatToolNaturalSummary(actText, pv, zh)
}

// SuggestNextStepActions derives 1-2 contextual next-step pills from the trailing assistant turn.
func SuggestNextStepActions(entries []ChatFeedEntry, lastAssistant protocol.SessionEvent, repo *RepoEntry, zh bool) []chat.NextStepSuggestion {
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
		return []chat.NextStepSuggestion{
			{ID: "run-tests", Icon: "check", Label: design.PickLocale(zh, "运行测试并验证", "Run tests & verify"), Action: "send", Prompt: design.PickLocale(zh, "请运行相关测试并验证本次改动", "Run the relevant tests and verify these changes")},
			{ID: "view-diff", Icon: "diff", Label: design.PickLocale(zh, "查看 Git Diff", "Inspect Git Diff"), Action: "diff"},
		}
	}
	if failed {
		return []chat.NextStepSuggestion{
			{ID: "fix-failure", Icon: "bug", Label: design.PickLocale(zh, "继续排查并修复", "Investigate & fix"), Action: "send", Prompt: design.PickLocale(zh, "请继续分析上述失败原因并完成修复", "Investigate the failure above and apply a fix")},
			{ID: "view-diff", Icon: "diff", Label: design.PickLocale(zh, "查看变更", "View Changes"), Action: "diff"},
		}
	}
	txt := lastAssistant.Text
	low := strings.ToLower(txt)
	if (strings.Contains(txt, "方案") || strings.Contains(txt, "步骤") || strings.Contains(low, "plan") || strings.Contains(low, "steps")) && strings.Contains(txt, "1.") && strings.Contains(txt, "2.") {
		return []chat.NextStepSuggestion{
			{ID: "implement-plan", Icon: "play", Label: design.PickLocale(zh, "按方案开始实现", "Implement this plan"), Action: "send", Prompt: design.PickLocale(zh, "请按上述方案开始实现并运行测试验证", "Implement the plan above and verify with tests")},
			{ID: "check-risks", Icon: "warn", Label: design.PickLocale(zh, "检查边界风险", "Check edge cases"), Action: "draft", Prompt: design.PickLocale(zh, "请补充检查这个方案的边界条件和潜在风险", "Review edge cases and potential risks in this plan")},
		}
	}
	if repo != nil && len(repo.Changes) > 0 {
		return []chat.NextStepSuggestion{{ID: "view-diff", Icon: "diff", Label: design.PickLocale(zh, "查看当前 Git Diff", "View Git Diff"), Action: "diff"}}
	}
	return nil
}

func hasNoRepository(repo *RepoEntry) bool {
	return repo == nil || (repo.IsLogical && repo.Path == "" && len(repo.Repositories) == 0)
}

// BuildContextStarterPrompts generates 3 workspace-aware starter intent cards.
func BuildContextStarterPrompts(repo *RepoEntry, issues []protocol.Issue, zh bool) []chat.StarterCard {
	if hasNoRepository(repo) {
		return []chat.StarterCard{
			{Icon: "issues", Title: locales.ProjectsOrganizeRequirements(), Prompt: locales.ProjectsOrganizeRequirementsPrompt()},
			{Icon: "check", Title: locales.ProjectsPlanWork(), Prompt: locales.ProjectsPlanWorkPrompt()},
			{Icon: "chat", Title: locales.ProjectsListQuestions(), Prompt: locales.ProjectsListQuestionsPrompt()},
		}
	}
	var cards []chat.StarterCard
	if repo != nil && len(repo.Changes) > 0 {
		top := filepath.Base(repo.Changes[0].Path)
		cards = append(cards, chat.StarterCard{
			Icon:   "diff",
			Title:  design.PickLocale(zh, fmt.Sprintf("审查 %d 个改动（%s）", len(repo.Changes), top), fmt.Sprintf("Review %d changes (%s)", len(repo.Changes), top)),
			Prompt: design.PickLocale(zh, fmt.Sprintf("请审查当前工作区 %d 个未提交改动（重点看 @%s），指出潜在风险并运行相关测试。", len(repo.Changes), repo.Changes[0].Path), fmt.Sprintf("Review the %d uncommitted changes (starting with @%s) and flag any risks.", len(repo.Changes), repo.Changes[0].Path)),
		})
	}
	for _, iss := range issues {
		if iss.Repo == nil || *iss.Repo != repo.Name && *iss.Repo != repo.Path {
			continue
		}
		if iss.Status == protocol.IssueStatusDone || iss.Status == protocol.IssueStatusCanceled {
			continue
		}
		cards = append(cards, chat.StarterCard{
			Icon:   "issues",
			Title:  design.PickLocale(zh, fmt.Sprintf("推进 #%d %s", iss.Number, iss.Title), fmt.Sprintf("Work on #%d %s", iss.Number, iss.Title)),
			Prompt: design.PickLocale(zh, fmt.Sprintf("请结合当前仓库代码分析工单 #%d（%s），给出实现方案并开工。", iss.Number, iss.Title), fmt.Sprintf("Analyze issue #%d (%s) against the codebase and propose a plan.", iss.Number, iss.Title)),
		})
		break
	}
	if repo != nil && len(repo.CommitsList) > 0 && strings.TrimSpace(repo.CommitsList[0].Subject) != "" {
		subj := strings.TrimSpace(repo.CommitsList[0].Subject)
		cards = append(cards, chat.StarterCard{
			Icon:   "branch",
			Title:  design.PickLocale(zh, "跟进提交："+subj, "Follow up: "+subj),
			Prompt: design.PickLocale(zh, fmt.Sprintf("基于最近提交「%s」，检查是否还有遗漏的测试、文档或边界问题。", subj), fmt.Sprintf("Check the latest commit (%q) for missing tests or edge cases.", subj)),
		})
	}
	for _, fb := range []chat.StarterCard{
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
