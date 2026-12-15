package projects

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/gui/components/chat"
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
