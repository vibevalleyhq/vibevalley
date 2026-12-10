package trajectory

import (
	"fmt"
	"math"
	"strings"
	"unicode"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func normalizeTodoStatus(raw string) (TodoStepStatus, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "complete":
		return TodoStepStatusDone, true
	case "in_progress", "in-progress", "working", "running":
		return TodoStepStatusInProgress, true
	case "pending", "todo", "not_started":
		return TodoStepStatusPending, true
	case "skipped", "cancelled", "canceled":
		return TodoStepStatusSkipped, true
	case "failed", "error":
		return TodoStepStatusFailed, true
	default:
		return "", false
	}
}

// ParseTodoChecklist parses update_steps, TodoWrite, or update_plan payloads into a structured checklist.
func ParseTodoChecklist(seq int64, eventType protocol.SessionEventType, tool *string, input *string) *TodoChecklist {
	if eventType != protocol.SessionEventTypeToolCall || input == nil {
		return nil
	}
	raw := strings.TrimSpace(*input)
	if !strings.HasPrefix(raw, "{") {
		return nil
	}
	toolLower := ""
	if tool != nil {
		toolLower = strings.ToLower(*tool)
	}
	isTodoTool := strings.Contains(toolLower, "todo") || strings.Contains(toolLower, "plan") || strings.Contains(toolLower, "steps")
	if !strings.Contains(raw, `"steps"`) && !(isTodoTool && (strings.Contains(raw, `"todos"`) || strings.Contains(raw, `"plan"`))) {
		return nil
	}
	obj, ok := parseJSONObject(raw)
	if !ok {
		return nil
	}

	candidates, _ := obj.array("steps")
	if candidates == nil && isTodoTool {
		candidates, _ = obj.array("todos", "plan")
	}
	if len(candidates) == 0 {
		return nil
	}

	steps := make([]TodoStep, 0, len(candidates))
	for _, item := range candidates {
		m, isObj := parseJSONObject(string(item))
		if !isObj {
			continue
		}
		title, hasTitle := m.trimmedString("title", "content", "step", "label")
		if !hasTitle {
			continue
		}
		status := TodoStepStatusPending
		if s, ok := m.string("status"); ok {
			if norm, valid := normalizeTodoStatus(s); valid {
				status = norm
			}
		}
		steps = append(steps, TodoStep{Title: title, Status: status})
	}
	if len(steps) == 0 {
		return nil
	}

	var doneCount, inProgressCount, failedCount int64
	var firstInProgress, firstPending *TodoStep
	for i := range steps {
		switch steps[i].Status {
		case TodoStepStatusDone:
			doneCount++
		case TodoStepStatusInProgress:
			inProgressCount++
			if firstInProgress == nil {
				firstInProgress = new(steps[i])
			}
		case TodoStepStatusPending:
			if firstPending == nil {
				firstPending = new(steps[i])
			}
		case TodoStepStatusFailed:
			failedCount++
		}
	}
	activeStep := firstInProgress
	if activeStep == nil {
		activeStep = firstPending
	}

	return &TodoChecklist{
		Seq:             seq,
		Steps:           steps,
		DoneCount:       doneCount,
		InProgressCount: inProgressCount,
		FailedCount:     failedCount,
		TotalCount:      int64(len(steps)),
		ActiveStep:      activeStep,
	}
}

// LatestSessionTodos returns the latest todo checklist present in a transcript.
func LatestSessionTodos(steps []protocol.SessionEvent) *TodoChecklist {
	for i := len(steps) - 1; i >= 0; i-- {
		s := &steps[i]
		if parsed := ParseTodoChecklist(s.Seq, s.Type, eventTool(s), eventInput(s)); parsed != nil {
			return parsed
		}
	}
	return nil
}

// IsSubagentCall reports whether step is a subagent call (`Task`, newer `Agent`).
func IsSubagentCall(step *protocol.SessionEvent) bool {
	if step.Type != protocol.SessionEventTypeToolCall {
		return false
	}
	t := eventTool(step)
	return t != nil && (*t == "Task" || *t == "Agent")
}

func isIntermediateStep(step *protocol.SessionEvent) bool {
	return (step.Type == protocol.SessionEventTypeToolCall || step.Type == protocol.SessionEventTypeMemoryRecalled) && !IsSubagentCall(step)
}

// subagentRoots returns for each step the index of the outermost subagent call it runs under,
// or -1 if none.
func subagentRoots(steps []protocol.SessionEvent) []int {
	indexOf := make(map[int64]int)
	for i := range steps {
		if IsSubagentCall(&steps[i]) {
			indexOf[steps[i].Seq] = i
		}
	}
	roots := make([]int, len(steps))
	for i := range steps {
		root := -1
		if steps[i].Under != nil {
			if parent, ok := indexOf[*steps[i].Under]; ok {
				if parent < i && roots[parent] >= 0 {
					root = roots[parent]
				} else {
					root = parent
				}
			}
		}
		roots[i] = root
	}
	return roots
}

func extractCommandText(step *protocol.SessionEvent) (string, bool) {
	act := eventAction(step)
	if step.Type != protocol.SessionEventTypeToolCall || act == nil || *act != protocol.ToolActionRunCommand {
		return "", false
	}
	if obj, ok := inputObject(eventInput(step)); ok {
		if cmd, has := obj.trimmedString("command", "CommandLine", "cmd"); has {
			return strings.TrimSpace(collapseWhitespace(cmd)), true
		}
	}
	collapsed := strings.TrimSpace(collapseWhitespace(step.Text))
	if rest, ok := strings.CutPrefix(collapsed, "$"); ok {
		collapsed = strings.TrimLeftFunc(rest, unicode.IsSpace)
	}
	return collapsed, collapsed != ""
}

func summarizeActivity(run []ActivityStep, endTime int64) ActivitySummary {
	var (
		thinkingCount  int64
		readCount      int64
		searchCount    int64
		editCount      int64
		commandCount   int64
		otherToolCount int64
		runningCount   int64
		failedCount    int64
	)
	editedOrder := make([]string, 0)
	editedByPath := make(map[string]ActivityEditedFile)
	var latestRunningCmd, latestAnyCmd *ActivityCommandPreview

	for i := range run {
		step := &run[i].Step
		if step.Type == protocol.SessionEventTypeAssistantThinking {
			thinkingCount++
			continue
		}
		if step.Type != protocol.SessionEventTypeToolCall {
			continue
		}
		okVal := eventOk(step)
		if okVal == nil {
			runningCount++
		} else if !*okVal {
			failedCount++
		}

		act := eventAction(step)
		if act != nil {
			switch *act {
			case protocol.ToolActionReadFile:
				readCount++
			case protocol.ToolActionSearch, protocol.ToolActionWeb:
				searchCount++
			case protocol.ToolActionEditFile:
				editCount++
			case protocol.ToolActionRunCommand:
				commandCount++
				if cmd, ok := extractCommandText(step); ok {
					preview := ActivityCommandPreview{
						Seq:     step.Seq,
						Command: cmd,
						Running: okVal == nil,
						Failed:  okVal != nil && !*okVal,
					}
					if preview.Running {
						latestRunningCmd = new(preview)
					}
					latestAnyCmd = new(preview)
				}
			default:
				otherToolCount++
			}
		} else {
			otherToolCount++
		}

		if target := ExtractToolTarget(act, eventTool(step), eventInput(step), step.Text); target != nil && target.CanDiff {
			if existing, exists := editedByPath[target.Path]; exists {
				if target.Line != nil {
					existing.Line = new(*target.Line)
					editedByPath[target.Path] = existing
				}
			} else {
				editedOrder = append(editedOrder, target.Path)
				var lineCopy *int64
				if target.Line != nil {
					lineCopy = new(*target.Line)
				}
				editedByPath[target.Path] = ActivityEditedFile{
					Path:    target.Path,
					Line:    lineCopy,
					CanDiff: true,
				}
			}
		}
	}

	startedAt := endTime
	var durationMs int64
	if len(run) > 0 {
		startedAt = run[0].Step.Time
		durationMs = max(endTime-startedAt, 0)
	}
	editedFiles := make([]ActivityEditedFile, 0, len(editedOrder))
	for _, p := range editedOrder {
		if ef, exists := editedByPath[p]; exists {
			editedFiles = append(editedFiles, ef)
		}
	}
	latestCmd := latestRunningCmd
	if latestCmd == nil {
		latestCmd = latestAnyCmd
	}

	return ActivitySummary{
		TotalSteps:     int64(len(run)),
		ThinkingCount:  thinkingCount,
		ReadCount:      readCount,
		SearchCount:    searchCount,
		EditCount:      editCount,
		CommandCount:   commandCount,
		OtherToolCount: otherToolCount,
		TotalTools:     readCount + searchCount + editCount + commandCount + otherToolCount,
		RunningCount:   runningCount,
		FailedCount:    failedCount,
		StartedAt:      startedAt,
		DurationMs:     durationMs,
		EditedFiles:    editedFiles,
		LatestCommand:  latestCmd,
	}
}

// GroupChatSteps groups consecutive intermediate steps into an Activity cluster: a run of 2+, or a lone tool call.
func GroupChatSteps(steps []protocol.SessionEvent) []ChatFeedItem {
	items, _ := groupChatStepsFrom(steps, 0)
	return items
}

func groupChatStepsFrom(steps []protocol.SessionEvent, start int) ([]ChatFeedItem, []int) {
	return groupChatStepsFromWithRoots(steps, start, subagentRoots(steps))
}

func groupChatStepsFromWithRoots(steps []protocol.SessionEvent, start int, roots []int) ([]ChatFeedItem, []int) {
	items := make([]ChatFeedItem, 0)
	starts := make([]int, 0)
	var buffer []ActivityStep
	bufferStart := start

	flush := func() {
		if len(buffer) == 0 {
			return
		}
		first := buffer[0]
		last := buffer[len(buffer)-1]
		endIdx := bufferStart + len(buffer) - 1
		trailing := endIdx+1 == len(steps)
		starts = append(starts, bufferStart)
		if len(buffer) == 1 && first.Step.Type != protocol.SessionEventTypeToolCall {
			items = append(items, ChatFeedItem{
				Kind: ChatFeedItemKindStep,
				Step: &ChatFeedItemStep{
					Key:        fmt.Sprintf("s:%d", first.Step.Seq),
					Step:       first.Step,
					DurationMs: first.DurationMs,
					Trailing:   trailing,
				},
			})
			buffer = nil
			return
		}
		endTime := last.Step.Time
		if endIdx+1 < len(steps) {
			endTime = steps[endIdx+1].Time
		}
		moved := buffer
		buffer = nil
		items = append(items, ChatFeedItem{
			Kind: ChatFeedItemKindActivity,
			Activity: &ChatFeedItemActivity{
				Key:      fmt.Sprintf("g:%d", moved[0].Step.Seq),
				Steps:    moved,
				Summary:  summarizeActivity(moved, endTime),
				Trailing: trailing,
			},
		})
	}

	for i := start; i < len(steps); i++ {
		if roots[i] >= 0 {
			continue
		}
		step := &steps[i]
		var durationMs *int64
		if i+1 < len(steps) {
			durationMs = new(max(steps[i+1].Time-step.Time, 0))
		}
		switch {
		case IsSubagentCall(step):
			flush()
			starts = append(starts, i)
			items = append(items, subagentItem(steps, roots, i))
		case isIntermediateStep(step):
			if len(buffer) == 0 {
				bufferStart = i
			}
			buffer = append(buffer, ActivityStep{
				Step:       cloneSessionEvent(*step),
				DurationMs: durationMs,
			})
		default:
			flush()
			starts = append(starts, i)
			items = append(items, ChatFeedItem{
				Kind: ChatFeedItemKindStep,
				Step: &ChatFeedItemStep{
					Key:        fmt.Sprintf("s:%d", step.Seq),
					Step:       cloneSessionEvent(*step),
					DurationMs: durationMs,
					Trailing:   i+1 == len(steps),
				},
			})
		}
	}
	flush()
	return items, starts
}

func subagentItem(steps []protocol.SessionEvent, roots []int, at int) ChatFeedItem {
	task := &steps[at]
	members := make([]int, 0)
	for j := at + 1; j < len(steps); j++ {
		if roots[j] == at {
			members = append(members, j)
		}
	}
	last := at
	if len(members) > 0 {
		last = members[len(members)-1]
	}
	var after *int64
	endTime := steps[last].Time
	if last+1 < len(steps) {
		endTime = steps[last+1].Time
		after = new(endTime)
	}
	children := make([]ActivityStep, len(members))
	for idx, j := range members {
		var dur *int64
		if j+1 < len(steps) {
			dur = new(max(steps[j+1].Time-steps[j].Time, 0))
		}
		children[idx] = ActivityStep{
			Step:       cloneSessionEvent(steps[j]),
			DurationMs: dur,
		}
	}
	var taskDur *int64
	if after != nil {
		taskDur = new(max(*after-task.Time, 0))
	}
	return ChatFeedItem{
		Kind: ChatFeedItemKindSubagent,
		Subagent: &ChatFeedItemSubagent{
			Key:        fmt.Sprintf("t:%d", task.Seq),
			Task:       cloneSessionEvent(*task),
			DurationMs: taskDur,
			Steps:      children,
			Summary:    summarizeActivity(children, endTime),
			Trailing:   last+1 == len(steps),
		},
	}
}

// ComputeTelemetry aggregates token usage, context fill, turns, and tool counts across session steps.
func ComputeTelemetry(steps []protocol.SessionEvent, latestTokens *protocol.EventTokens, defaultWindow int64) ChatTelemetry {
	var (
		cachedRead         int64
		totalInput         int64
		output             int64
		reasoning          int64
		contextUsed        int64
		contextWindow      = defaultWindow
		turns              int64
		toolCount          int64
		hasData            bool
		costMicros         int64
		lastTurnCostMicros *int64
	)

	fold := func(tok *protocol.EventTokens) {
		if tok.CacheRead > 0 {
			cachedRead += tok.CacheRead
		}
		stepTotalIn := max(tok.CacheRead, tok.Input)
		totalInput += stepTotalIn
		if tok.Output > 0 {
			output += tok.Output
		}
		if tok.Reasoning != nil && *tok.Reasoning > 0 {
			reasoning += *tok.Reasoning
		}
		if tok.ContextUsed != nil && *tok.ContextUsed > 0 {
			contextUsed = *tok.ContextUsed
		} else {
			contextUsed = stepTotalIn
		}
		if tok.ContextWindow != nil && *tok.ContextWindow > 0 {
			contextWindow = *tok.ContextWindow
		}
	}

	for i := range steps {
		step := &steps[i]
		if step.Type == protocol.SessionEventTypeUserMessage && step.Under == nil {
			turns++
		}
		if step.Type == protocol.SessionEventTypeToolCall {
			toolCount++
		}
		if tok := eventTokens(step); tok != nil {
			hasData = true
			fold(tok)
			if tok.CostMicros != nil && *tok.CostMicros >= 0 {
				cost := *tok.CostMicros
				costMicros += cost
				lastTurnCostMicros = new(cost)
			}
		}
	}

	if !hasData {
		if latestTokens != nil {
			hasData = true
			fold(latestTokens)
		}
	} else if latestTokens != nil {
		if latestTokens.ContextUsed != nil && *latestTokens.ContextUsed > 0 {
			contextUsed = *latestTokens.ContextUsed
		}
		if latestTokens.ContextWindow != nil && *latestTokens.ContextWindow > 0 {
			contextWindow = *latestTokens.ContextWindow
		}
	}

	effectiveWindow := max(contextWindow, 1)
	contextPct := min(int64(math.Round((float64(contextUsed)/float64(effectiveWindow))*100.0)), 100)
	var cacheHitPct int64
	if totalInput > 0 {
		cacheHitPct = min(int64(math.Round((float64(cachedRead)/float64(totalInput))*100.0)), 100)
	}

	return ChatTelemetry{
		CachedRead:         cachedRead,
		UncachedInput:      max(totalInput-cachedRead, 0),
		TotalInput:         totalInput,
		Output:             output,
		Reasoning:          reasoning,
		ContextUsed:        contextUsed,
		ContextWindow:      effectiveWindow,
		ContextPct:         contextPct,
		CacheHitPct:        cacheHitPct,
		Turns:              turns,
		ToolCount:          toolCount,
		HasData:            hasData,
		CostMicros:         costMicros,
		LastTurnCostMicros: lastTurnCostMicros,
	}
}

// ParseBoardTokens splits swarm message text into plain text, @mention, #seq, and [done]/[stall] tokens.
func ParseBoardTokens(text string) []BoardTextToken {
	locs := boardTokenRe.FindAllStringIndex(text, -1)
	tokens := make([]BoardTextToken, 0, len(locs)*2+1)
	cursor := 0
	for _, loc := range locs {
		if loc[0] > cursor {
			tokens = append(tokens, BoardTextToken{Kind: BoardTextTokenKindText, Value: text[cursor:loc[0]]})
		}
		hit := text[loc[0]:loc[1]]
		kind := BoardTextTokenKindTag
		if strings.HasPrefix(hit, "@") {
			kind = BoardTextTokenKindMention
		} else if strings.HasPrefix(hit, "#") {
			kind = BoardTextTokenKindSeq
		}
		tokens = append(tokens, BoardTextToken{Kind: kind, Value: hit})
		cursor = loc[1]
	}
	if cursor < len(text) {
		tokens = append(tokens, BoardTextToken{Kind: BoardTextTokenKindText, Value: text[cursor:]})
	}
	if len(tokens) == 0 {
		tokens = append(tokens, BoardTextToken{Kind: BoardTextTokenKindText, Value: text})
	}
	return tokens
}

func chatToolEntry(s *protocol.SessionEvent) ChatToolStepProjection {
	return ChatToolStepProjection{
		Seq:     s.Seq,
		Target:  ExtractToolTarget(eventAction(s), eventTool(s), eventInput(s), s.Text),
		Details: FormatToolDetails(s),
		Todo:    ParseTodoChecklist(s.Seq, s.Type, eventTool(s), eventInput(s)),
		Preview: BuildToolPreview(eventTool(s), eventInput(s), eventOutput(s), eventOk(s)),
	}
}

// ProjectChatSession computes the complete workspace chat projection from event history and optional snapshot tokens.
func ProjectChatSession(events []protocol.SessionEvent, latestTokens *protocol.EventTokens, defaultWindow int64) ChatSessionProjection {
	visibleSteps := VisibleChatSteps(events)
	toolEntries := make([]ChatToolStepProjection, 0)
	for i := range visibleSteps {
		if visibleSteps[i].Type == protocol.SessionEventTypeToolCall {
			toolEntries = append(toolEntries, chatToolEntry(&visibleSteps[i]))
		}
	}
	return ChatSessionProjection{
		VisibleSteps: visibleSteps,
		FeedItems:    GroupChatSteps(visibleSteps),
		LatestTodos:  LatestSessionTodos(visibleSteps),
		Telemetry:    ComputeTelemetry(events, latestTokens, defaultWindow),
		ToolEntries:  toolEntries,
	}
}
