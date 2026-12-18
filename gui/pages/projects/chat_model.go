package projects

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

var reIssueMentionRef = regexp.MustCompile(`(?:^|[\s(\x{FF08}[\x{3010}\x{300C}\x{300E}"'` + "`" + `,:;\x{FF0C}\x{3002}\x{3001}/#])#(\d{1,6})(?:$|[\s)\x{FF09}\]\x{3011}\x{300D}\x{300F}"'` + "`" + `,:;\x{FF0C}\x{3002}\x{3001}.!?\x{FF01}\x{FF1F}/])`)

// SlashAction is a built-in client-handled `/` command in ChatComposer.
type SlashAction = chat.SlashAction

const (
	SlashActionCompact = chat.SlashActionCompact
	SlashActionClear   = chat.SlashActionClear
	SlashActionModel   = chat.SlashActionModel
	SlashActionPlan    = chat.SlashActionPlan
	SlashActionStop    = chat.SlashActionStop
	SlashActionEffort  = chat.SlashActionEffort
	SlashActionReview  = chat.SlashActionReview
)

// SlashItem describes one command in SlashMenu.
type SlashItem = chat.SlashItem

func slashCommandInputs(commands []SessionSlashCommand) []chat.SlashCommandInput {
	if len(commands) == 0 {
		return nil
	}
	out := make([]chat.SlashCommandInput, 0, len(commands))
	for _, c := range commands {
		desc, hint := "", ""
		if c.Description != nil {
			desc = *c.Description
		}
		if c.ArgumentHint != nil {
			hint = *c.ArgumentHint
		}
		out = append(out, chat.SlashCommandInput{
			Name:         c.Name,
			Description:  desc,
			ArgumentHint: hint,
		})
	}
	return out
}

// SlashItems lists built-in chat commands first, deduplicating matching session commands.
func SlashItems(commands []SessionSlashCommand, query string) []SlashItem {
	return chat.SlashItems(slashCommandInputs(commands), query)
}

// MentionFileItem represents a workspace file or agent selectable via `@`.
type MentionFileItem = chat.MentionFileItem

// MentionTabHint carries open workspace tab info for `@` mention prioritization.
type MentionTabHint = chat.MentionTabHint

// HashRefItem represents an `#issue` or `[[note:...]]` reference selectable via `#`.
type HashRefItem = chat.HashRefItem

// BuildHashRefItems builds canonical `#N` issue and `[[note:id|title]]` note reference items.
func BuildHashRefItems(issues []protocol.Issue, notes []protocol.Note) []HashRefItem {
	out := make([]HashRefItem, 0, len(issues)+len(notes))
	for _, iss := range issues {
		out = append(out, HashRefItem{
			Key:      "issue:" + iss.Id,
			Kind:     "issue",
			Token:    fmt.Sprintf("#%d", iss.Number),
			Title:    iss.Title,
			Subtitle: string(iss.Status),
		})
	}
	for _, n := range notes {
		title := strings.TrimSpace(n.Title)
		if title == "" {
			title = n.ID
		}
		out = append(out, HashRefItem{
			Key:      "note:" + n.ID,
			Kind:     "note",
			Token:    fmt.Sprintf("[[note:%s|%s]]", n.ID, title),
			Title:    title,
			Subtitle: string(n.NoteType),
		})
	}
	return out
}

// PartitionBatchPermissions separates safe non-destructive permissions from risky or plan approvals.
func PartitionBatchPermissions(reqs []protocol.SessionPermissionRequest) (safe, risky []protocol.SessionPermissionRequest) {
	for _, r := range reqs {
		input := ""
		if r.Input != nil {
			input = *r.Input
		}
		hasPlan := r.Plan != nil && strings.TrimSpace(*r.Plan) != ""
		if hasPlan || strings.EqualFold(r.Tool, "ExitPlanMode") || chat.ClassifyPermissionRisk(r.Tool, r.Summary, input) == "high" {
			risky = append(risky, r)
		} else {
			safe = append(safe, r)
		}
	}
	return safe, risky
}

// CollectResolvedRequestIDs reconciles locally-resolved request IDs with persisted
// permission/resolved and interaction/resolved events in the session history.
func CollectResolvedRequestIDs(events []protocol.SessionEvent, local map[string]bool) map[string]bool {
	out := make(map[string]bool, len(local)+4)
	for id, ok := range local {
		if ok && id != "" {
			out[id] = true
		}
	}
	for _, ev := range events {
		switch ev.Type {
		case protocol.SessionEventTypePermissionResolved:
			if ev.Permission != nil && ev.Permission.RequestId != "" {
				out[ev.Permission.RequestId] = true
			}
			if ev.Input != nil && strings.TrimSpace(*ev.Input) != "" {
				out[strings.TrimSpace(*ev.Input)] = true
			}
		case protocol.SessionEventTypeInteractionResolved:
			if ev.InteractionResolution != nil && ev.InteractionResolution.RequestId != "" {
				out[ev.InteractionResolution.RequestId] = true
			}
			if strings.TrimSpace(ev.Text) != "" {
				out[strings.TrimSpace(ev.Text)] = true
			}
		}
	}
	return out
}

// PendingChatPrompt is one unresolved plan, permission, or ask-user interaction card queued in FIFO order.
type PendingChatPrompt struct {
	RequestID    string
	Permission   *protocol.SessionPermissionRequest
	Interaction  *protocol.SessionInteractionRequest
	FallbackText string
}

// IsPlan reports whether this pending prompt is an ExitPlanMode / plan-review proposal.
func (p PendingChatPrompt) IsPlan() bool {
	return p.Permission != nil && p.Permission.Plan != nil && strings.TrimSpace(*p.Permission.Plan) != ""
}

// CollectPendingPrompts partitions unresolved plan, permission, and interaction events in FIFO order.
func CollectPendingPrompts(events []protocol.SessionEvent, resolved map[string]bool) (prompts []PendingChatPrompt, nonPlanPerms []protocol.SessionPermissionRequest) {
	seen := make(map[string]bool)
	for _, ev := range events {
		if ev.Type == protocol.SessionEventTypePermissionRequest && ev.Permission != nil {
			req := *ev.Permission
			if req.RequestId == "" || resolved[req.RequestId] || seen[req.RequestId] {
				continue
			}
			seen[req.RequestId] = true
			prompts = append(prompts, PendingChatPrompt{
				RequestID:    req.RequestId,
				Permission:   &req,
				FallbackText: ev.Text,
			})
			if req.Plan == nil || strings.TrimSpace(*req.Plan) == "" {
				nonPlanPerms = append(nonPlanPerms, req)
			}
		} else if ev.Type == protocol.SessionEventTypeInteractionRequest && ev.Interaction != nil {
			req := *ev.Interaction
			if req.RequestId == "" || resolved[req.RequestId] || seen[req.RequestId] {
				continue
			}
			seen[req.RequestId] = true
			prompts = append(prompts, PendingChatPrompt{
				RequestID:   req.RequestId,
				Interaction: &req,
			})
		}
	}
	return prompts, nonPlanPerms
}

// ComputeDeniedToolSeqs identifies tool calls that failed due to user permission denial.
func ComputeDeniedToolSeqs(steps []protocol.SessionEvent) map[int64]bool {
	denied := make(map[int64]bool)
	deniedTools := make(map[string]bool)
	for _, step := range steps {
		if step.Type == protocol.SessionEventTypePermissionResolved && step.Ok != nil && !*step.Ok {
			if step.Permission != nil && step.Permission.Tool != "" {
				deniedTools[step.Permission.Tool] = true
			}
		} else if step.Type == protocol.SessionEventTypeToolCall && step.Ok != nil && !*step.Ok {
			toolName := ""
			if step.Tool != nil {
				toolName = *step.Tool
			}
			out := step.Text
			if step.Output != nil && *step.Output != "" {
				out = *step.Output
			}
			low := strings.ToLower(out)
			if deniedTools[toolName] {
				denied[step.Seq] = true
				delete(deniedTools, toolName)
			} else if strings.Contains(low, "permission denied") || strings.Contains(low, "user denied") || strings.Contains(low, "denied by user") {
				denied[step.Seq] = true
			}
		}
	}
	return denied
}

// ComputeTurnDurations computes elapsed milliseconds from each user/message or run/start to llm/usage or run/end.
func ComputeTurnDurations(steps []protocol.SessionEvent) map[int64]int64 {
	durations := make(map[int64]int64)
	hasStart := false
	var turnStart int64
	for _, step := range steps {
		if step.Type == protocol.SessionEventTypeUserMessage || (step.Type == protocol.SessionEventTypeRunStart && !hasStart) {
			turnStart = step.Time
			hasStart = true
		} else if (step.Type == protocol.SessionEventTypeLlmUsage || step.Type == protocol.SessionEventTypeRunEnd) && hasStart {
			durations[step.Seq] = max(int64(0), step.Time-turnStart)
			if step.Type == protocol.SessionEventTypeRunEnd {
				hasStart = false
			}
		}
	}
	return durations
}

// ComputeStepDurations computes elapsed milliseconds for each thinking/tool step using the next event timestamp in the same turn.
func ComputeStepDurations(steps []protocol.SessionEvent) map[int64]int64 {
	durations := make(map[int64]int64)
	for i, step := range steps {
		if (step.Type != protocol.SessionEventTypeAssistantThinking && step.Type != protocol.SessionEventTypeToolCall) || step.Time <= 0 {
			continue
		}
		for j := i + 1; j < len(steps); j++ {
			next := steps[j]
			if next.Type == protocol.SessionEventTypeUserMessage {
				break
			}
			if next.Time >= step.Time {
				durations[step.Seq] = next.Time - step.Time
				break
			}
		}
	}
	return durations
}

// ExtractMentionedIssueNumbers extracts unique `#N` issue numbers newest-first from draft and conversation steps.
func ExtractMentionedIssueNumbers(steps []protocol.SessionEvent, draft string, limit int) []int64 {
	if limit <= 0 {
		limit = 4
	}
	seen := make(map[int64]bool)
	out := make([]int64, 0, limit)
	scan := func(text string) {
		if text == "" || len(out) >= limit {
			return
		}
		for _, m := range reIssueMentionRef.FindAllStringSubmatch(text, -1) {
			if len(m) != 2 {
				continue
			}
			n, err := strconv.ParseInt(m[1], 10, 64)
			if err != nil || n <= 0 || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
			if len(out) >= limit {
				return
			}
		}
	}
	scan(draft)
	for i := len(steps) - 1; i >= 0 && len(out) < limit; i-- {
		s := steps[i]
		switch s.Type {
		case protocol.SessionEventTypeUserMessage, protocol.SessionEventTypeAssistantMessage:
			scan(s.Text)
		case protocol.SessionEventTypeToolCall:
			if s.Tool != nil && strings.Contains(strings.ToLower(*s.Tool), "issue") {
				if s.Input != nil {
					scan(*s.Input)
				}
				if s.Output != nil {
					scan(*s.Output)
				}
			}
		}
	}
	return out
}

// ChatTodoItem represents one step in the live FloatingTaskHud checklist.
type ChatTodoItem = chat.TodoItem

// ChatTodoChecklist holds the latest extracted checklist from `update_steps` / `TodoWrite` tool calls.
type ChatTodoChecklist = chat.TodoChecklist

// ExtractChatTodos extracts the latest task checklist from `update_steps` or `TodoWrite` tool calls.
func ExtractChatTodos(steps []protocol.SessionEvent) *ChatTodoChecklist {
	var latest *ChatTodoChecklist
	var lastUserSeq int64 = -1
	for _, ev := range steps {
		if ev.Type == protocol.SessionEventTypeUserMessage && ev.Seq > lastUserSeq {
			lastUserSeq = ev.Seq
		}
		if ev.Type != protocol.SessionEventTypeToolCall || ev.Tool == nil || ev.Input == nil {
			continue
		}
		tool := strings.ToLower(*ev.Tool)
		if !strings.Contains(tool, "update_steps") && !strings.Contains(tool, "todo") {
			continue
		}
		var payload struct {
			Steps []ChatTodoItem `json:"steps"`
			Todos []ChatTodoItem `json:"todos"`
		}
		if json.Unmarshal([]byte(*ev.Input), &payload) != nil {
			continue
		}
		raw := payload.Steps
		if len(raw) == 0 {
			raw = payload.Todos
		}
		if len(raw) == 0 {
			continue
		}
		chk := &ChatTodoChecklist{
			Seq:        ev.Seq,
			Steps:      append([]ChatTodoItem(nil), raw...),
			TotalCount: len(raw),
		}
		for i := range chk.Steps {
			switch chk.Steps[i].Status {
			case "done", "completed":
				chk.DoneCount++
			case "in_progress":
				chk.InProgressCount++
				if chk.ActiveStep == nil {
					cp := chk.Steps[i]
					chk.ActiveStep = &cp
				}
			case "failed":
				chk.FailedCount++
			}
		}
		latest = chk
	}
	if latest != nil && lastUserSeq > latest.Seq {
		return nil
	}
	return latest
}

// HudSubagentItem is a compact subagent status row in FloatingTaskHud.
type HudSubagentItem = chat.HudSubagentItem

// ExtractHudSubagents projects subagent tool calls from session events (newest first).
func ExtractHudSubagents(steps []protocol.SessionEvent, working bool) []HudSubagentItem {
	childCount := make(map[int64]int)
	for _, ev := range steps {
		if ev.Under != nil {
			childCount[*ev.Under]++
		}
	}
	var out []HudSubagentItem
	seenConv := make(map[string]bool)
	for _, ev := range slices.Backward(steps) {
		if ev.Type == protocol.SessionEventTypeSubagentActivity && ev.SubagentActivity != nil {
			act := ev.SubagentActivity
			if act.ThreadID == "" || seenConv[act.ThreadID] {
				continue
			}
			seenConv[act.ThreadID] = true
			status := "done"
			switch act.Phase {
			case sessionmodel.SubagentPhaseSpawned, sessionmodel.SubagentPhaseRunning,
				sessionmodel.SubagentPhaseWaiting, sessionmodel.SubagentPhaseResumed:
				if working {
					status = "running"
				}
			case sessionmodel.SubagentPhaseFailed:
				status = "failed"
			}
			title := strings.TrimSpace(act.AgentName)
			if title == "" {
				title = act.ThreadID
			}
			if d := strings.TrimSpace(act.Detail); d != "" && d != title {
				title += " · " + d
			}
			out = append(out, HudSubagentItem{
				Seq:            ev.Seq,
				Title:          title,
				Agent:          act.AgentName,
				ConversationID: act.ThreadID,
				Status:         status,
				StartedAt:      ev.Time,
			})
			continue
		}
		if ev.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		pv := BuildToolPreview(ev)
		if pv.Kind != ToolPreviewSubagent {
			continue
		}
		convID := ""
		if ev.ThreadId != nil {
			convID = *ev.ThreadId
		}
		if convID != "" && seenConv[convID] {
			continue
		}
		if convID != "" {
			seenConv[convID] = true
		}
		status := "done"
		if ev.Ok != nil && !*ev.Ok {
			status = "failed"
		} else if ev.Ok == nil && working {
			status = "running"
		}
		title := pv.Title
		if title == "" {
			title = "Subagent"
		}
		out = append(out, HudSubagentItem{
			Seq:            ev.Seq,
			Title:          title,
			Agent:          pv.Subtitle,
			ConversationID: convID,
			StepCount:      childCount[ev.Seq],
			Status:         status,
			StartedAt:      ev.Time,
		})
	}
	return out
}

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

// ToolPreviewData is the structured card model for a tool call.
type ToolPreviewData = chat.ToolPreviewData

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
		Meta:     ev.ToolMeta,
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
			Preview:    design.TruncateRunes(preview, 44),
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
		dur := chat.FormatDurationLocale(elapsed, zh)
		if ev.Type == protocol.SessionEventTypeToolCall && ev.Ok == nil {
			pv := BuildToolPreview(ev)
			verb := ToolOperationVerb(ev, pv, zh)
			head := pv.Title
			if pv.Kind == ToolPreviewBash && pv.Description == "" && pv.Command != "" {
				head = pv.Command
			}
			head = design.TruncateRunes(strings.TrimSpace(head), 40)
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

// IsDSHRuntime returns true for any DeepSeek Harness runtime alias ("dsh", "deepseek", "deepseek-harness").
func IsDSHRuntime(id string) bool {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "dsh", "acp:dsh", "deepseek", "acp:deepseek", "deepseek-harness", "acp:deepseek-harness":
		return true
	default:
		return false
	}
}

// IsCodexRuntime returns true for the Codex runtime ID.
func IsCodexRuntime(id string) bool {
	return strings.EqualFold(strings.TrimSpace(id), "codex")
}

func sameRuntimeID(a, b string) bool {
	return strings.EqualFold(a, b) ||
		(IsAntigravityRuntime(a) && IsAntigravityRuntime(b)) ||
		(IsPiRuntime(a) && IsPiRuntime(b)) ||
		(IsDSHRuntime(a) && IsDSHRuntime(b))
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
	if IsDSHRuntime(id) {
		return "DeepSeek Harness"
	}
	if IsCodexRuntime(id) {
		return "Codex"
	}
	if strings.EqualFold(id, "claude") {
		return "Claude"
	}
	return id
}

// defaultPermissionModeForRuntime returns the default ChatUI permission mode for a runtime.
// Aligned with OAR: all runtimes run YOLO (bypass) by default; interactive questions use userQuestions: "host".
func defaultPermissionModeForRuntime(_ string) protocol.SessionPermissionMode {
	return protocol.SessionPermissionModeBypass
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

func defaultEffortForRuntimeModel(rt protocol.RuntimeInfo, modelID string) string {
	if rt.Models == nil {
		return ""
	}
	for _, m := range *rt.Models {
		if m.Id == modelID && m.DefaultEffort != nil && strings.TrimSpace(*m.DefaultEffort) != "" {
			return strings.TrimSpace(*m.DefaultEffort)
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
