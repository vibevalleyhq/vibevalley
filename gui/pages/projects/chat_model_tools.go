package projects

import (
	"math"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// HudEditedFileItem summarizes deduplicated file edits across the session.
type HudEditedFileItem = chat.HudEditedFileItem

// ExtractHudEditedFiles deduplicates and accumulates edited file stats across session tool calls.
func ExtractHudEditedFiles(steps []protocol.SessionEvent) []HudEditedFileItem {
	order := make([]string, 0)
	byPath := make(map[string]HudEditedFileItem)
	for _, ev := range steps {
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewEdit || pv.FilePath == "" {
			continue
		}
		prev, ok := byPath[pv.FilePath]
		if !ok {
			order = append(order, pv.FilePath)
			byPath[pv.FilePath] = HudEditedFileItem{Path: pv.FilePath, Added: pv.Added, Removed: pv.Removed}
		} else {
			prev.Added += pv.Added
			prev.Removed += pv.Removed
			byPath[pv.FilePath] = prev
		}
	}
	out := make([]HudEditedFileItem, 0, len(order))
	for _, p := range order {
		out = append(out, byPath[p])
	}
	return out
}

// HudIssueItem represents a bound or mentioned issue in FloatingTaskHud.
type HudIssueItem = chat.HudIssueItem

// ResolveHudIssues orders bound session issues before mentioned issue numbers.
func ResolveHudIssues(issues []protocol.Issue, sessionID string, mentionedNumbers []int64, limit int) []HudIssueItem {
	if limit <= 0 {
		limit = 4
	}
	byNumber := make(map[int64]protocol.Issue, len(issues))
	var bound []protocol.Issue
	for _, iss := range issues {
		byNumber[iss.Number] = iss
		if sessionID != "" && slices.Contains(iss.Sessions, sessionID) {
			bound = append(bound, iss)
		}
	}
	seen := make(map[string]bool)
	out := make([]HudIssueItem, 0, limit)
	push := func(iss protocol.Issue, isBound bool) {
		if seen[iss.Id] || len(out) >= limit {
			return
		}
		seen[iss.Id] = true
		openFindings := 0
		for _, f := range iss.Findings {
			if !f.Resolved {
				openFindings++
			}
		}
		out = append(out, HudIssueItem{
			ID:            iss.Id,
			Number:        iss.Number,
			Title:         iss.Title,
			Status:        string(iss.Status),
			IsBound:       isBound,
			OpenQuestions: len(iss.Questions),
			OpenFindings:  openFindings,
			HasPR:         iss.PullRequest != nil,
		})
	}
	for _, iss := range bound {
		push(iss, true)
	}
	for _, n := range mentionedNumbers {
		if iss, ok := byNumber[n]; ok {
			push(iss, false)
		}
	}
	return out
}

// TaskHudSummary holds glanceable aggregate counters for FloatingTaskHud.
type TaskHudSummary = chat.TaskHudSummary

// SummarizeTaskHud computes aggregate counters for FloatingTaskHud.
func SummarizeTaskHud(
	todos *ChatTodoChecklist,
	subagents []HudSubagentItem,
	swarm *SessionSwarmState,
	issues []HudIssueItem,
	editedFiles []HudEditedFileItem,
	pendingCount int,
	working bool,
) TaskHudSummary {
	var todoDone, todoTotal, todoPct int
	var todoActive, todoFailed bool
	if todos != nil {
		todoDone = todos.DoneCount
		todoTotal = todos.TotalCount
		if todoTotal > 0 {
			todoPct = min(100, int(math.Round(float64(todoDone)/float64(todoTotal)*100)))
		}
		todoActive = todos.InProgressCount > 0 || (working && todoDone < todoTotal)
		todoFailed = todos.FailedCount > 0
	}
	runningSub := 0
	for _, sub := range subagents {
		if sub.Status == "running" {
			runningSub++
		}
	}
	workingSwarm, totalSwarm := 0, 0
	if swarm != nil {
		totalSwarm = len(swarm.Members)
		for _, m := range swarm.Members {
			if m.State == SessionSwarmMemberStateWorking {
				workingSwarm++
			}
		}
	}
	hasContent := todoTotal > 0 || len(subagents) > 0 || totalSwarm > 0 || len(issues) > 0 || len(editedFiles) > 0 || pendingCount > 0
	hasActive := todoActive || runningSub > 0 || workingSwarm > 0 || pendingCount > 0
	return TaskHudSummary{
		HasContent:          hasContent,
		HasActiveWork:       hasActive,
		PendingCount:        pendingCount,
		RunningSubagents:    runningSub,
		TotalSubagents:      len(subagents),
		WorkingSwarmMembers: workingSwarm,
		TotalSwarmMembers:   totalSwarm,
		TodoDone:            todoDone,
		TodoTotal:           todoTotal,
		TodoPct:             todoPct,
		TodoActive:          todoActive,
		TodoFailed:          todoFailed,
	}
}

// ChatTelemetrySummary aggregates context usage, token breakdown, and cost.
type ChatTelemetrySummary = chat.TelemetrySummary

// ComputeChatTelemetry aggregates llm/usage token telemetry from session events.
func ComputeChatTelemetry(steps []protocol.SessionEvent, defaultWindow int64) ChatTelemetrySummary {
	if defaultWindow <= 0 {
		defaultWindow = 200_000
	}
	out := ChatTelemetrySummary{ContextWindow: defaultWindow}
	for _, ev := range steps {
		if ev.Type != protocol.SessionEventTypeLlmUsage || ev.Tokens == nil {
			continue
		}
		tok := ev.Tokens
		out.Turns++
		out.CachedRead += tok.CacheRead
		out.UncachedInput += tok.Input
		out.Output += tok.Output
		if tok.Reasoning != nil {
			out.Reasoning += *tok.Reasoning
		}
		if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
			out.ContextUsed = *tok.ContextUsed
		} else {
			out.ContextUsed = tok.Input + tok.CacheRead + tok.Output
		}
		if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
			out.ContextWindow = *tok.ContextWindow
		}
		if tok.CostMicros != nil {
			out.TotalCostMicro += *tok.CostMicros
			out.LastCostMicro = *tok.CostMicros
		}
	}
	if out.ContextWindow > 0 && out.ContextUsed > 0 {
		out.ContextPct = min(100, max(0, int(math.Round(float64(out.ContextUsed)/float64(out.ContextWindow)*100))))
	}
	if totalIn := out.CachedRead + out.UncachedInput; totalIn > 0 && out.CachedRead > 0 {
		out.CacheHitPct = min(100, max(0, int(math.Round(float64(out.CachedRead)/float64(totalIn)*100))))
	}
	return out
}

// FormatChatTokens formats token counts compactly (e.g. `12.4k`, `1.2M`).
func FormatChatTokens(n int64) string { return chat.FormatTokens(n) }

// FormatChatUSD formats microdollars (1e-6 USD) into `$0.0123`.
func FormatChatUSD(micros int64) string { return chat.FormatUSD(micros) }

// FormatChatDuration formats milliseconds into a calm integer-second duration.
func FormatChatDuration(ms int64) string { return chat.FormatDuration(ms) }

// FormatChatDurationLocale formats milliseconds into localized integer-second duration text.
func FormatChatDurationLocale(ms int64, zh bool) string { return chat.FormatDurationLocale(ms, zh) }

// BoardToken is a parsed inline token inside a SwarmPanel board message.
type BoardToken = chat.BoardToken

// ParseBoardTokens tokenizes `@mentions`, `#seq`, and `[done]`/`[stall]` status pills in swarm messages.
func ParseBoardTokens(text string) []BoardToken { return chat.ParseBoardTokens(text) }

// ToolPreviewKind classifies tool call cards.
type ToolPreviewKind = chat.ToolPreviewKind

const (
	ToolPreviewBash     = chat.ToolPreviewBash
	ToolPreviewRead     = chat.ToolPreviewRead
	ToolPreviewEdit     = chat.ToolPreviewEdit
	ToolPreviewSearch   = chat.ToolPreviewSearch
	ToolPreviewWeb      = chat.ToolPreviewWeb
	ToolPreviewMCP      = chat.ToolPreviewMCP
	ToolPreviewSubagent = chat.ToolPreviewSubagent
	ToolPreviewTodo     = chat.ToolPreviewTodo
	ToolPreviewOther    = chat.ToolPreviewOther
)

// SearchMatchLine is one parsed match line inside a grouped search result.
type SearchMatchLine = chat.SearchMatchLine

// SearchMatchGroup groups search matches by file path.
type SearchMatchGroup = chat.SearchMatchGroup

// WebSourceItem represents a parsed web source card.
type WebSourceItem = chat.WebSourceItem

// ToolParamKV is one structured key/value parameter extracted from JSON tool input.
type ToolParamKV = chat.ToolParamKV

// ToolPreviewData is the structured card model for a tool call.
type ToolPreviewData = chat.ToolPreviewData

// StripANSI removes terminal ANSI color/cursor escape sequences.
func StripANSI(s string) string { return chat.StripANSI(s) }

// MiddleTruncatePath preserves the leading root segment and full filename when shortening long paths.
func MiddleTruncatePath(path string, maxRunes int) string {
	return chat.MiddleTruncatePath(path, maxRunes)
}

// FormatByteSize formats a byte count compactly (`512 B`, `3.2 KB`, `1.4 MB`).
func FormatByteSize(n int) string { return chat.FormatByteSize(n) }

// CleanReadOutput strips common line-number prefixes and header notices from read_file outputs.
func CleanReadOutput(raw string, startLine int) (string, int) {
	return chat.CleanReadOutput(raw, startLine)
}

// ShouldRenderPreviewFailureOutput reports whether failed rich preview cards should also render raw output.
func ShouldRenderPreviewFailureOutput(failed, hasRichPreview bool, rawOutput string) bool {
	return chat.ShouldRenderPreviewFailureOutput(failed, hasRichPreview, rawOutput)
}

// BuildToolCallChildren groups nested child tool calls (`ev.Under != nil`) by their parent Seq.
func BuildToolCallChildren(events []protocol.SessionEvent) map[int64][]protocol.SessionEvent {
	out := make(map[int64][]protocol.SessionEvent)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Under != nil && *ev.Under > 0 {
			out[*ev.Under] = append(out[*ev.Under], ev)
		}
	}
	return out
}

func sessionEventToToolStepInput(ev protocol.SessionEvent) chat.ToolStepInput {
	in := chat.ToolStepInput{
		Seq:      ev.Seq,
		Revision: ev.Revision,
		Text:     ev.Text,
		Ok:       ev.Ok,
	}
	if ev.Tool != nil {
		in.Tool = *ev.Tool
	}
	if ev.Input != nil {
		in.Input = *ev.Input
	}
	if ev.Output != nil {
		in.Output = *ev.Output
	}
	if ev.Action != nil {
		in.Action = string(*ev.Action)
	}
	if ev.ActionText != nil {
		in.ActionText = *ev.ActionText
	}
	if ev.ThreadId != nil {
		in.ThreadID = *ev.ThreadId
	}
	if ev.Connection != nil {
		in.Server = ev.Connection.Server
	}
	return in
}

// BuildToolPreview classifies a `tool/call` SessionEvent into a parameter-aware ToolPreviewData.
func BuildToolPreview(ev protocol.SessionEvent) ToolPreviewData {
	return chat.BuildToolPreview(sessionEventToToolStepInput(ev))
}

// ToolOperationVerb returns the short Chinese/English verb for a tool call (`读`/`改`/`写`/`删`/`搜`/`网`/`计划`).
func ToolOperationVerb(ev protocol.SessionEvent, pv ToolPreviewData, zh bool) string {
	actText := ""
	if ev.ActionText != nil {
		actText = *ev.ActionText
	}
	return chat.ToolOperationVerb(actText, pv, zh)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// ChatFeedEntry represents one chronological step in ChatFeed.
type ChatFeedEntry struct {
	Step *protocol.SessionEvent
}

// ChatTurnAnchor represents one user prompt turn for the right-edge TurnNavigator.
type ChatTurnAnchor = chat.TurnAnchor

// ExtractChatTurns collects user-message anchors across feed entries for TurnNavigator.
func ExtractChatTurns(entries []ChatFeedEntry) []ChatTurnAnchor {
	var out []ChatTurnAnchor
	for idx, entry := range entries {
		if entry.Step == nil || entry.Step.Type != protocol.SessionEventTypeUserMessage {
			continue
		}
		preview := strings.ReplaceAll(strings.TrimSpace(entry.Step.Text), "\n", " ")
		if preview == "" {
			preview = "Attachment"
		}
		out = append(out, ChatTurnAnchor{
			Index:      len(out) + 1,
			Seq:        entry.Step.Seq,
			Preview:    projectsTruncateRunes(preview, 44),
			Time:       entry.Step.Time,
			EntryIndex: idx,
		})
	}
	return out
}

// SummarizeActiveWork produces a live status label describing the currently executing tool call or thinking step.
func SummarizeActiveWork(events []protocol.SessionEvent, zh bool, nowMs int64) string {
	for _, ev := range slices.Backward(events) {
		if ev.Type == protocol.SessionEventTypeUserMessage || ev.Type == protocol.SessionEventTypeRunEnd || ev.Type == protocol.SessionEventTypeRunError {
			break
		}
		var elapsed int64
		if ev.Time > 0 && nowMs > ev.Time {
			elapsed = nowMs - ev.Time
		}
		dur := FormatChatDurationLocale(elapsed, zh)
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil {
			pv := BuildToolPreview(ev)
			verb := ToolOperationVerb(ev, pv, zh)
			head := pv.Title
			if pv.Kind == ToolPreviewBash && pv.Description == "" && pv.Command != "" {
				head = pv.Command
			}
			head = projectsTruncateRunes(strings.TrimSpace(head), 40)
			body := strings.TrimSpace(verb + " " + head)
			if body == "" {
				body = pv.ToolName
			}
			line := body
			if zh {
				line = "正在" + body
			}
			if dur != "" {
				return line + " · " + dur
			}
			return line + "..."
		}
		if ev.Type == protocol.SessionEventTypeAssistantThinking {
			if zh {
				if dur != "" {
					return "正在深度思考 · " + dur
				}
				return "正在深度思考..."
			}
			if dur != "" {
				return "Thinking · " + dur
			}
			return "Thinking..."
		}
	}
	return ""
}

// IsAntigravityRuntime returns true for any Antigravity runtime alias ("antigravity", "agy", "acp:antigravity").
func IsAntigravityRuntime(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "antigravity", "agy", "acp:antigravity":
		return true
	default:
		return false
	}
}

// IsPiRuntime returns true for any Pi runtime alias ("pi", "pi-agent", "pi-coding-agent").
func IsPiRuntime(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "pi", "pi-agent", "pi-coding-agent":
		return true
	default:
		return false
	}
}

func sameRuntimeID(a, b string) bool {
	return strings.EqualFold(a, b) ||
		(IsAntigravityRuntime(a) && IsAntigravityRuntime(b)) ||
		(IsPiRuntime(a) && IsPiRuntime(b))
}

// RuntimeDisplayName returns the human-friendly label for a runtime ID.
func RuntimeDisplayName(runtimes []protocol.RuntimeInfo, id string) string {
	for _, rt := range runtimes {
		if sameRuntimeID(rt.Id, id) {
			if strings.TrimSpace(rt.Preset.Label) != "" {
				return rt.Preset.Label
			}
			return rt.Id
		}
	}
	if IsAntigravityRuntime(id) || id == "" {
		return "Antigravity"
	}
	if IsPiRuntime(id) {
		return "Pi"
	}
	if strings.EqualFold(id, "claude") {
		return "Claude"
	}
	return id
}

// defaultPermissionModeForRuntime returns the default ChatUI permission mode for a runtime.
// Antigravity (agy) defaults to Auto (bypass); other runtimes default to Ask.
func defaultPermissionModeForRuntime(runtimeID string) protocol.SessionPermissionMode {
	if IsAntigravityRuntime(runtimeID) {
		return protocol.SessionPermissionModeBypass
	}
	return protocol.SessionPermissionModeAsk
}

func defaultModelForRuntimeInfo(rt protocol.RuntimeInfo) string {
	if strings.TrimSpace(rt.Settings.DefaultModel) != "" {
		return strings.TrimSpace(rt.Settings.DefaultModel)
	}
	if rt.Models != nil && len(*rt.Models) > 0 {
		for _, m := range *rt.Models {
			if m.IsDefault && m.Id != "" {
				return m.Id
			}
		}
		if (*rt.Models)[0].Id != "" {
			return (*rt.Models)[0].Id
		}
	}
	return ""
}

// PickPreferredRuntime selects the active runtime for /projects ChatPane.
// Harness priority order: #1 Antigravity -> #2 Pi -> other available runtimes.
func PickPreferredRuntime(runtimes []protocol.RuntimeInfo, current string, userPicked bool) (runtimeID, defaultModel string) {
	if userPicked && strings.TrimSpace(current) != "" {
		for _, rt := range runtimes {
			if sameRuntimeID(rt.Id, current) {
				return rt.Id, defaultModelForRuntimeInfo(rt)
			}
		}
		return current, ""
	}
	for _, rt := range runtimes {
		if IsAntigravityRuntime(rt.Id) && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	for _, rt := range runtimes {
		if IsPiRuntime(rt.Id) && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	for _, rt := range runtimes {
		if rt.Id != "" && rt.Installation.Status == protocol.InstallationStatusAvailable && rt.Settings.Enabled {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	for _, rt := range runtimes {
		if IsAntigravityRuntime(rt.Id) {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	for _, rt := range runtimes {
		if IsPiRuntime(rt.Id) {
			return rt.Id, defaultModelForRuntimeInfo(rt)
		}
	}
	if strings.TrimSpace(current) != "" {
		return current, ""
	}
	if len(runtimes) > 0 && runtimes[0].Id != "" {
		return runtimes[0].Id, defaultModelForRuntimeInfo(runtimes[0])
	}
	return "antigravity", ""
}

// RuntimesHaveLiveModels reports whether at least one available runtime has probed models.
func RuntimesHaveLiveModels(runtimes []protocol.RuntimeInfo) bool {
	for _, rt := range runtimes {
		if rt.Models != nil && len(*rt.Models) > 0 {
			return true
		}
	}
	return false
}

// RuntimeHasModel reports whether modelID exists in the probed model list for runtimeID.
func RuntimeHasModel(runtimes []protocol.RuntimeInfo, runtimeID, modelID string) bool {
	if strings.TrimSpace(modelID) == "" {
		return false
	}
	for _, rt := range runtimes {
		if sameRuntimeID(rt.Id, runtimeID) {
			if rt.Models == nil {
				return false
			}
			for _, m := range *rt.Models {
				if m.Id == modelID {
					return true
				}
			}
			return false
		}
	}
	return false
}
