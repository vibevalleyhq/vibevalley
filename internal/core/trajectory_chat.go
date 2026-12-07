package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func firstStringField(obj jsonObject, keys []string) (string, bool) {
	for _, key := range keys {
		if raw, exists := obj[key]; exists {
			if val, isStr := jsonStringValue(raw); isStr {
				if trimmed := strings.TrimSpace(val); trimmed != "" {
					return trimmed, true
				}
			}
		}
	}
	return "", false
}

func firstPositiveInt(obj jsonObject, keys []string) (int64, bool) {
	for _, key := range keys {
		if raw, exists := obj[key]; exists {
			if val, isNum := jsonFloat64Value(raw); isNum && val > 0.0 {
				return int64(math.Floor(val)), true
			}
		}
	}
	return 0, false
}

// ExtractToolTarget extracts target file path, optional line number, and edit-diff capability from a tool step.
func ExtractToolTarget(action *protocol.ToolAction, tool *string, input *string, text string) *protocol.ToolTarget {
	foundPath := ""
	hasPath := false
	var foundLine *int64
	inputKind := ""

	if obj, ok := inputObject(input); ok {
		if p, has := firstStringField(obj, toolInputPathKeys); has {
			foundPath = p
			hasPath = true
		}
		if l, has := firstPositiveInt(obj, toolInputLineKeys); has {
			v := l
			foundLine = &v
		}
		if k, has := firstStringField(obj, []string{"kind"}); has {
			inputKind = strings.ToLower(k)
		}
	}

	if !hasPath && action != nil && (*action == protocol.ToolActionReadFile || *action == protocol.ToolActionEditFile) {
		fields := strings.Fields(text)
		if len(fields) > 0 {
			token := fields[0]
			if strings.ContainsRune(token, '/') || strings.ContainsRune(token, '.') {
				rawPath, rawLine, hasColon := strings.Cut(token, ":")
				if rawPath != "" {
					foundPath = rawPath
					hasPath = true
				}
				if hasColon {
					if n, err := strconv.ParseFloat(rawLine, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0.0 {
						v := int64(math.Floor(n))
						foundLine = &v
					}
				}
			}
		}
	}

	if !hasPath {
		return nil
	}
	toolLower := ""
	if tool != nil {
		toolLower = strings.ToLower(*tool)
	}
	kindIsEdit := inputKind == "edit" || inputKind == "write" || inputKind == "append" || inputKind == "delete" || inputKind == "move"
	canDiff := (action != nil && *action == protocol.ToolActionEditFile) ||
		kindIsEdit ||
		strings.Contains(toolLower, "edit") ||
		strings.Contains(toolLower, "write") ||
		strings.Contains(toolLower, "replace") ||
		strings.Contains(toolLower, "patch")

	return &protocol.ToolTarget{
		Path:    foundPath,
		Line:    foundLine,
		CanDiff: canDiff,
	}
}

func normalizeTodoStatus(raw string, ok bool) (protocol.TodoStepStatus, bool) {
	if !ok {
		return "", false
	}
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "done", "completed", "complete":
		return protocol.TodoStepStatusDone, true
	case "in_progress", "in-progress", "working", "running":
		return protocol.TodoStepStatusInProgress, true
	case "pending", "todo", "not_started":
		return protocol.TodoStepStatusPending, true
	case "skipped", "cancelled", "canceled":
		return protocol.TodoStepStatusSkipped, true
	case "failed", "error":
		return protocol.TodoStepStatusFailed, true
	default:
		return "", false
	}
}

// ParseTodoChecklist parses update_steps, TodoWrite, or update_plan payloads into a structured checklist.
func ParseTodoChecklist(seq int64, eventType protocol.SessionEventType, tool *string, input *string) *protocol.TodoChecklist {
	if eventType != protocol.SessionEventTypeToolCall || input == nil {
		return nil
	}
	raw := strings.TrimSpace(*input)
	if raw == "" || !strings.HasPrefix(raw, "{") {
		return nil
	}
	toolLower := ""
	if tool != nil {
		toolLower = strings.ToLower(*tool)
	}
	isTodoTool := strings.Contains(toolLower, "todo") || strings.Contains(toolLower, "plan") || strings.Contains(toolLower, "steps")
	mayContainChecklist := strings.Contains(raw, `"steps"`) || (isTodoTool && (strings.Contains(raw, `"todos"`) || strings.Contains(raw, `"plan"`)))
	if !mayContainChecklist {
		return nil
	}
	obj, ok := parseJSONObject(raw)
	if !ok {
		return nil
	}

	var candidates []json.RawMessage
	if v, exists := obj["steps"]; exists {
		if arr, isArr := jsonArrayValue(v); isArr {
			candidates = arr
		}
	}
	if candidates == nil && isTodoTool {
		if v, exists := obj["todos"]; exists {
			if arr, isArr := jsonArrayValue(v); isArr {
				candidates = arr
			}
		}
	}
	if candidates == nil && isTodoTool {
		if v, exists := obj["plan"]; exists {
			if arr, isArr := jsonArrayValue(v); isArr {
				candidates = arr
			}
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	steps := make([]protocol.TodoStep, 0, len(candidates))
	for _, item := range candidates {
		m, isObj := parseJSONObject(string(item))
		if !isObj {
			continue
		}
		title, hasTitle := firstStringField(m, []string{"title", "content", "step", "label"})
		if !hasTitle {
			continue
		}
		status := protocol.TodoStepStatusPending
		if rawStatus, exists := m["status"]; exists {
			if s, isStr := jsonStringValue(rawStatus); isStr {
				if norm, valid := normalizeTodoStatus(s, true); valid {
					status = norm
				}
			}
		}
		steps = append(steps, protocol.TodoStep{Title: title, Status: status})
	}
	if len(steps) == 0 {
		return nil
	}

	var doneCount, inProgressCount, failedCount int64
	for _, s := range steps {
		switch s.Status {
		case protocol.TodoStepStatusDone:
			doneCount++
		case protocol.TodoStepStatusInProgress:
			inProgressCount++
		case protocol.TodoStepStatusFailed:
			failedCount++
		}
	}
	var activeStep *protocol.TodoStep
	for i := range steps {
		if steps[i].Status == protocol.TodoStepStatusInProgress {
			cp := steps[i]
			activeStep = &cp
			break
		}
	}
	if activeStep == nil {
		for i := range steps {
			if steps[i].Status == protocol.TodoStepStatusPending {
				cp := steps[i]
				activeStep = &cp
				break
			}
		}
	}

	return &protocol.TodoChecklist{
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
func LatestSessionTodos(steps []protocol.SessionEvent) *protocol.TodoChecklist {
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
				if parent < len(roots) && parent < i && roots[parent] >= 0 {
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
		if cmd, has := firstStringField(obj, []string{"command", "CommandLine", "cmd"}); has {
			return strings.TrimSpace(collapseWhitespace(cmd)), true
		}
	}
	collapsed := strings.TrimSpace(collapseWhitespace(step.Text))
	fallback := collapsed
	if rest, ok := strings.CutPrefix(collapsed, "$"); ok {
		fallback = strings.TrimLeftFunc(rest, unicode.IsSpace)
	}
	if fallback == "" {
		return "", false
	}
	return fallback, true
}

func summarizeActivity(run []protocol.ActivityStep, endTime int64) protocol.ActivitySummary {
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
	editedByPath := make(map[string]protocol.ActivityEditedFile)
	var latestRunningCmd *protocol.ActivityCommandPreview
	var latestAnyCmd *protocol.ActivityCommandPreview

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
					preview := protocol.ActivityCommandPreview{
						Seq:     step.Seq,
						Command: cmd,
						Running: okVal == nil,
						Failed:  okVal != nil && !*okVal,
					}
					if preview.Running {
						cp := preview
						latestRunningCmd = &cp
					}
					cp := preview
					latestAnyCmd = &cp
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
					v := *target.Line
					existing.Line = &v
					editedByPath[target.Path] = existing
				}
			} else {
				editedOrder = append(editedOrder, target.Path)
				var lineCopy *int64
				if target.Line != nil {
					v := *target.Line
					lineCopy = &v
				}
				editedByPath[target.Path] = protocol.ActivityEditedFile{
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
		if d := endTime - startedAt; d > 0 {
			durationMs = d
		}
	}
	editedFiles := make([]protocol.ActivityEditedFile, 0, len(editedOrder))
	for _, p := range editedOrder {
		if ef, exists := editedByPath[p]; exists {
			editedFiles = append(editedFiles, ef)
		}
	}
	latestCmd := latestRunningCmd
	if latestCmd == nil {
		latestCmd = latestAnyCmd
	}

	return protocol.ActivitySummary{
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
func GroupChatSteps(steps []protocol.SessionEvent) []protocol.ChatFeedItem {
	items, _ := groupChatStepsFrom(steps, 0)
	return items
}

func groupChatStepsFrom(steps []protocol.SessionEvent, start int) ([]protocol.ChatFeedItem, []int) {
	roots := subagentRoots(steps)
	return groupChatStepsFromWithRoots(steps, start, roots)
}

func groupChatStepsFromWithRoots(steps []protocol.SessionEvent, start int, roots []int) ([]protocol.ChatFeedItem, []int) {
	items := make([]protocol.ChatFeedItem, 0)
	starts := make([]int, 0)
	var buffer []protocol.ActivityStep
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
			items = append(items, protocol.ChatFeedItem{
				Kind: protocol.ChatFeedItemKindStep,
				Step: &protocol.ChatFeedItemStep{
					Key:        fmt.Sprintf("s:%d", first.Step.Seq),
					Step:       first.Step,
					DurationMs: first.DurationMs,
					Trailing:   trailing,
				},
			})
			buffer = nil
		} else {
			endTime := last.Step.Time
			if endIdx+1 < len(steps) {
				endTime = steps[endIdx+1].Time
			}
			moved := buffer
			buffer = nil
			firstSeq := moved[0].Step.Seq
			summary := summarizeActivity(moved, endTime)
			items = append(items, protocol.ChatFeedItem{
				Kind: protocol.ChatFeedItemKindActivity,
				Activity: &protocol.ChatFeedItemActivity{
					Key:      fmt.Sprintf("g:%d", firstSeq),
					Steps:    moved,
					Summary:  summary,
					Trailing: trailing,
				},
			})
		}
	}

	for i := start; i < len(steps); i++ {
		if roots[i] >= 0 {
			continue
		}
		step := &steps[i]
		var durationMs *int64
		if i+1 < len(steps) {
			d := steps[i+1].Time - step.Time
			if d < 0 {
				d = 0
			}
			durationMs = &d
		}
		if IsSubagentCall(step) {
			flush()
			starts = append(starts, i)
			items = append(items, subagentItem(steps, roots, i))
		} else if isIntermediateStep(step) {
			if len(buffer) == 0 {
				bufferStart = i
			}
			buffer = append(buffer, protocol.ActivityStep{
				Step:       cloneSessionEvent(*step),
				DurationMs: durationMs,
			})
		} else {
			flush()
			starts = append(starts, i)
			items = append(items, protocol.ChatFeedItem{
				Kind: protocol.ChatFeedItemKindStep,
				Step: &protocol.ChatFeedItemStep{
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

func subagentItem(steps []protocol.SessionEvent, roots []int, at int) protocol.ChatFeedItem {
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
		t := steps[last+1].Time
		after = &t
		endTime = t
	}
	children := make([]protocol.ActivityStep, len(members))
	for idx, j := range members {
		var dur *int64
		if j+1 < len(steps) {
			d := steps[j+1].Time - steps[j].Time
			if d < 0 {
				d = 0
			}
			dur = &d
		}
		children[idx] = protocol.ActivityStep{
			Step:       cloneSessionEvent(steps[j]),
			DurationMs: dur,
		}
	}
	summary := summarizeActivity(children, endTime)
	var taskDur *int64
	if after != nil {
		d := *after - task.Time
		if d < 0 {
			d = 0
		}
		taskDur = &d
	}
	return protocol.ChatFeedItem{
		Kind: protocol.ChatFeedItemKindSubagent,
		Subagent: &protocol.ChatFeedItemSubagent{
			Key:        fmt.Sprintf("t:%d", task.Seq),
			Task:       cloneSessionEvent(*task),
			DurationMs: taskDur,
			Steps:      children,
			Summary:    summary,
			Trailing:   last+1 == len(steps),
		},
	}
}

func displayToolPath(path string) string {
	if !strings.HasPrefix(path, "/") {
		return path
	}
	rawParts := strings.Split(path, "/")
	parts := make([]string, 0, len(rawParts))
	for _, p := range rawParts {
		if p != "" {
			parts = append(parts, p)
		}
	}
	if len(parts) <= 4 {
		return path
	}
	return strings.Join(parts[len(parts)-3:], "/")
}

// FormatToolDetails extracts scannable headline, formatted input, and output line count for a tool step.
func FormatToolDetails(step *protocol.SessionEvent) protocol.ToolDetails {
	inp := eventInput(step)
	raw := ""
	if inp != nil {
		raw = strings.TrimSpace(*inp)
	}
	obj, hasObj := parseJSONObject(raw)
	act := eventAction(step)
	tool := eventTool(step)
	target := ExtractToolTarget(act, tool, inp, step.Text)

	output := ""
	if out := eventOutput(step); out != nil {
		output = *out
	}
	var outputLines int64
	if output != "" {
		outputLines = int64(strings.Count(output, "\n") + 1)
	}

	formattedInput := raw
	if hasObj {
		if pretty, ok := prettyJSONObject(obj); ok {
			formattedInput = pretty
		}
	}

	var headline string
	if target != nil {
		headline = displayToolPath(target.Path)
	} else if step.Text != "" {
		headline = step.Text
	} else if tool != nil {
		headline = *tool
	}

	toolName := ""
	if tool != nil {
		toolName = *tool
	}
	if IsSubagentCall(step) && hasObj {
		if desc, ok := firstStringField(obj, []string{"description"}); ok {
			headline = desc
			return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
		}
	}
	if (toolName == "BashOutput" || toolName == "KillShell" || toolName == "KillBash") && hasObj {
		if shell, ok := firstStringField(obj, []string{"bash_id", "shell_id"}); ok {
			headline = shell
			return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
		}
	}
	if todo := ParseTodoChecklist(step.Seq, step.Type, tool, inp); todo != nil {
		if todo.ActiveStep != nil {
			headline = fmt.Sprintf("%d/%d · %s", todo.DoneCount, todo.TotalCount, todo.ActiveStep.Title)
		} else {
			headline = fmt.Sprintf("%d/%d", todo.DoneCount, todo.TotalCount)
		}
		return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
	}
	if act != nil && *act == protocol.ToolActionRunCommand && hasObj {
		if cmd, ok := firstStringField(obj, []string{"command", "CommandLine", "cmd"}); ok {
			headline = "$ " + cmd
			if cwd, hasCwd := firstStringField(obj, []string{"cwd", "Cwd", "workdir", "WorkDir"}); hasCwd {
				formattedInput = fmt.Sprintf("$ %s\ncwd: %s", cmd, cwd)
			} else {
				formattedInput = "$ " + cmd
			}
			return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
		}
	}
	if act != nil && *act == protocol.ToolActionSearch && hasObj {
		if query, ok := firstStringField(obj, []string{"query", "Query", "pattern", "Pattern"}); ok {
			if inPath, hasPath := firstStringField(obj, []string{"path", "Path", "SearchPath", "SearchDirectory", "directory", "dir", "Directory"}); hasPath {
				headline = fmt.Sprintf("%s in %s", query, displayToolPath(inPath))
			} else {
				headline = query
			}
			return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
		}
	}
	if act != nil && (*act == protocol.ToolActionReadFile || *act == protocol.ToolActionEditFile) && target != nil {
		var startLine *int64
		if target.Line != nil {
			v := *target.Line
			startLine = &v
		} else if hasObj {
			if l, ok := firstPositiveInt(obj, toolInputLineKeys); ok {
				startLine = &l
			}
		}
		var endLine *int64
		if hasObj {
			if e, ok := firstPositiveInt(obj, []string{"EndLine", "end_line", "endLine"}); ok {
				endLine = &e
			} else if limitVal, ok := firstPositiveInt(obj, []string{"limit"}); ok {
				start := int64(1)
				if startLine != nil {
					start = *startLine
				}
				limMinus := limitVal - 1
				if limMinus < 0 {
					limMinus = 0
				}
				if start > math.MaxInt64-limMinus {
					e := int64(math.MaxInt64)
					endLine = &e
				} else {
					e := start + limMinus
					endLine = &e
				}
			}
		}
		shown := displayToolPath(target.Path)
		switch {
		case startLine != nil && endLine != nil && *endLine > *startLine:
			headline = fmt.Sprintf("%s:%d-%d", shown, *startLine, *endLine)
		case startLine != nil:
			headline = fmt.Sprintf("%s:%d", shown, *startLine)
		case endLine != nil:
			headline = fmt.Sprintf("%s:1-%d", shown, *endLine)
		default:
			headline = shown
		}
		if *act == protocol.ToolActionReadFile && hasObj {
			extra := make(jsonObject)
			for k, v := range obj {
				if !slices.Contains(readSchemaRedundantKeys, k) {
					extra[k] = v
				}
			}
			if len(extra) == 0 {
				formattedInput = ""
			} else if pretty, ok := prettyJSONObject(extra); ok {
				formattedInput = pretty
			} else {
				formattedInput = ""
			}
		}
		return protocol.ToolDetails{Headline: headline, FormattedInput: formattedInput, OutputLines: outputLines}
	}
	if act != nil && *act == protocol.ToolActionWeb && hasObj {
		if webTarget, ok := firstStringField(obj, []string{"url", "Url", "query", "Query"}); ok {
			headline = webTarget
		}
	}

	return protocol.ToolDetails{
		Headline:       headline,
		FormattedInput: formattedInput,
		OutputLines:    outputLines,
	}
}

func truncateSingleLine(raw string, maxChars int) string {
	trimmed := strings.TrimSpace(collapseWhitespace(raw))
	if utf8.RuneCountInString(trimmed) <= maxChars {
		return trimmed
	}
	keep := maxChars - 1
	if keep < 0 {
		keep = 0
	}
	return strings.TrimRightFunc(takeRunes(trimmed, keep), unicode.IsSpace) + "…"
}

func isOpaqueBraceNoise(s string) bool {
	t := strings.TrimSpace(s)
	return t == "" || t == "{" || t == "}" || t == "{}" || t == "[]" || t == "{...}" || t == "{..." || t == "{…}" || t == "{…"
}

func firstMeaningfulLine(raw string) (string, bool) {
	for _, l := range rustLines(raw) {
		c := strings.TrimSpace(collapseWhitespace(l))
		if c != "" && !isOpaqueBraceNoise(c) {
			return c, true
		}
	}
	return "", false
}

func stripAnsiSGR(raw string) string {
	if !strings.ContainsRune(raw, '\x1b') {
		return raw
	}
	var out strings.Builder
	out.Grow(len(raw))
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '\x1b' && i+1 < len(runes) && runes[i+1] == '[' {
			i++
			for i+1 < len(runes) {
				i++
				if runes[i] >= '@' && runes[i] <= '~' {
					break
				}
			}
			continue
		}
		out.WriteRune(runes[i])
	}
	return out.String()
}

func cleanErrorOutputLine(raw string) (string, bool) {
	stripped := stripAnsiSGR(raw)
	lines := rustLines(stripped)
	candidates := make([]string, 0, len(lines))
	for _, l := range lines {
		trimmed := strings.TrimSpace(l)
		untagged := strings.TrimSuffix(strings.TrimPrefix(trimmed, "<tool_use_error>"), "</tool_use_error>")
		cleaned := strings.TrimSpace(collapseWhitespace(untagged))
		if cleaned == "" || isOpaqueBraceNoise(cleaned) ||
			strings.HasPrefix(cleaned, "Exit code") ||
			strings.HasPrefix(cleaned, "Compiling ") ||
			strings.HasPrefix(cleaned, "Finished ") {
			continue
		}
		candidates = append(candidates, cleaned)
	}
	for _, l := range candidates {
		low := strings.ToLower(l)
		if strings.Contains(low, "error") ||
			strings.Contains(low, "failed") ||
			strings.Contains(low, "panic") ||
			strings.Contains(low, "exception") ||
			strings.Contains(low, "denied") ||
			strings.Contains(low, "not found") {
			return l, true
		}
	}
	if len(candidates) > 0 {
		return candidates[0], true
	}
	return "", false
}

func canonicalToolName(step *protocol.SessionEvent, obj jsonObject, hasObj bool) string {
	raw := ""
	if t := eventTool(step); t != nil {
		raw = strings.TrimSpace(*t)
	}
	if (raw == "" || strings.EqualFold(raw, "file")) && hasObj {
		if kind, ok := textField(obj, []string{"kind"}); ok {
			switch strings.ToLower(kind) {
			case "read", "edit", "write", "delete", "move", "glob":
				return strings.ToLower(kind)
			case "append":
				return "write"
			case "search":
				return "grep"
			case "list":
				return "ls"
			}
		}
	}
	switch raw {
	case "Read", "read_file", "ReadFile", "read", "view_file", "NotebookRead":
		return "read"
	case "Edit", "edit_file", "EditFile", "edit", "MultiEdit", "str_replace_based_edit_tool",
		"replace_file_content", "multi_replace_file_content", "apply_patch", "ApplyPatch", "patch_file", "NotebookEdit":
		return "edit"
	case "Write", "write_file", "WriteFile", "write", "write_to_file", "create_file":
		return "write"
	case "Bash", "bash", "shell", "shell_command", "local_shell", "terminal", "exec_command",
		"run_terminal_cmd", "run_command", "RunCommand", "execute":
		return "bash"
	case "Grep", "grep", "grep_search", "GrepSearch", "ripgrep", "search_files":
		return "grep"
	case "Glob", "glob", "find_by_name", "FindByName", "find_files":
		return "glob"
	case "LS", "ls", "list_dir", "ListDir", "list_directory":
		return "ls"
	case "WebSearch", "web_search", "webSearch", "search_web":
		return "web"
	case "WebFetch", "web_fetch", "fetch", "read_url_content":
		return "fetch"
	case "Task", "Agent":
		return "task"
	case "TodoWrite", "update_steps", "update_plan":
		return "plan"
	case "BashOutput", "KillShell", "KillBash", "command_status", "send_command_input":
		return "shell"
	}
	if strings.HasPrefix(raw, "mcp__") || strings.HasPrefix(raw, "mcp_") {
		trimmed := raw
		if rest, ok := strings.CutPrefix(raw, "mcp__"); ok {
			trimmed = rest
		} else if rest, ok := strings.CutPrefix(raw, "mcp_"); ok {
			trimmed = rest
		}
		normalized := strings.ReplaceAll(trimmed, "__", ".")
		if utf8.RuneCountInString(normalized) <= 24 {
			return normalized
		}
		if idx := strings.LastIndexByte(normalized, '.'); idx >= 0 {
			return truncateSingleLine(normalized[idx+1:], 24)
		}
		return truncateSingleLine(normalized, 24)
	}
	if raw != "" && !strings.EqualFold(raw, "tool") {
		return raw
	}
	if act := eventAction(step); act != nil {
		switch *act {
		case protocol.ToolActionReadFile:
			return "read"
		case protocol.ToolActionEditFile:
			return "edit"
		case protocol.ToolActionRunCommand:
			return "bash"
		case protocol.ToolActionSearch:
			return "grep"
		case protocol.ToolActionWeb:
			return "web"
		case protocol.ToolActionMcp:
			return "mcp"
		case protocol.ToolActionWait:
			return "wait"
		}
	}
	return "tool"
}

func compactScalar(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return "", false
	}
	switch {
	case t[0] == '"':
		s, ok := jsonStringValue(t)
		if !ok {
			return "", false
		}
		trimmed := strings.TrimSpace(collapseWhitespace(s))
		if trimmed == "" || isOpaqueBraceNoise(trimmed) {
			return "", false
		}
		return truncateSingleLine(trimmed, 64), true
	case bytes.Equal(t, []byte("true")):
		return "true", true
	case bytes.Equal(t, []byte("false")):
		return "false", true
	default:
		if _, ok := jsonFloat64Value(t); ok {
			return string(t), true
		}
		return "", false
	}
}

func compactJSONArgHint(obj jsonObject) (string, bool) {
	priorityKeys := []string{
		"path", "Path", "file_path", "filePath", "TargetFile", "AbsolutePath",
		"command", "CommandLine", "cmd", "pattern", "Pattern", "query", "Query",
		"target", "id", "title", "url", "description",
	}
	parts := make([]string, 0, 2)
	for _, key := range priorityKeys {
		if val, exists := obj[key]; exists {
			if rendered, ok := compactScalar(val); ok {
				compact := rendered
				if strings.HasPrefix(rendered, "/") {
					compact = displayToolPath(rendered)
				}
				parts = append(parts, compact)
				if len(parts) >= 2 {
					break
				}
			}
		}
	}
	if len(parts) == 0 {
		for _, k := range jsonSortedKeys(obj) {
			if k == "toolSummary" || k == "kind" {
				continue
			}
			if rendered, ok := compactScalar(obj[k]); ok {
				parts = append(parts, k+"="+rendered)
				if len(parts) >= 2 {
					break
				}
			}
		}
	}
	if len(parts) == 0 {
		return "", false
	}
	return truncateSingleLine(strings.Join(parts, " · "), 120), true
}

func formatByteSize(bytesLen int) string {
	if bytesLen < 1024 {
		return fmt.Sprintf("%d B", bytesLen)
	}
	if bytesLen < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytesLen)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(bytesLen)/(1024.0*1024.0))
}

func parseShowingLinesSummary(firstLine string) (string, bool) {
	rest, ok := strings.CutPrefix(firstLine, "Showing lines ")
	if !ok {
		return "", false
	}
	rng, totalStr, ok := strings.Cut(rest, " of ")
	if !ok {
		return "", false
	}
	startStr, endStr, ok := strings.Cut(rng, "-")
	if !ok {
		return "", false
	}
	start, err1 := strconv.ParseUint(startStr, 10, 64)
	end, err2 := strconv.ParseUint(endStr, 10, 64)
	total, err3 := strconv.ParseUint(totalStr, 10, 64)
	if err1 != nil || err2 != nil || err3 != nil {
		return "", false
	}
	var count uint64
	if end >= start {
		count = end - start + 1
	} else {
		count = 1
	}
	if start == 1 && end >= total {
		return fmt.Sprintf("%d lines", total), true
	}
	return fmt.Sprintf("%d lines (of %d)", count, total), true
}

func summarizeToolResult(toolName string, step *protocol.SessionEvent) *string {
	okPtr := eventOk(step)
	if okPtr == nil {
		return nil
	}
	ok := *okPtr
	output := ""
	if out := eventOutput(step); out != nil {
		output = strings.TrimSpace(*out)
	}

	strPtr := func(s string) *string { return &s }

	if !ok {
		if first, found := cleanErrorOutputLine(output); found {
			return strPtr(truncateSingleLine(first, 96))
		}
		return strPtr("failed")
	}

	if preview := ToolPreview(eventTool(step), eventInput(step), eventOutput(step), okPtr); preview != nil {
		switch preview.Kind {
		case protocol.ToolPreviewKindEdit:
			e := preview.Edit
			if e.Created && e.Removed == 0 {
				if e.Added == 1 {
					return strPtr("created · 1 line")
				}
				return strPtr(fmt.Sprintf("created · %d lines", e.Added))
			}
			if e.Added > 0 || e.Removed > 0 {
				return strPtr(fmt.Sprintf("+%d -%d", e.Added, e.Removed))
			}
			return strPtr("updated")
		case protocol.ToolPreviewKindCommand:
			c := preview.Command
			hidden := c.HiddenLines
			if hidden < 0 {
				hidden = 0
			}
			totalLines := len(c.Output) + int(hidden)
			flatLines := make([]string, 0, len(c.Output))
			for _, l := range c.Output {
				flat := strings.TrimSpace(collapseWhitespace(termLinePlainText(l)))
				if flat != "" {
					flatLines = append(flatLines, flat)
				}
			}
			for i := len(flatLines) - 1; i >= 0; i-- {
				l := flatLines[i]
				if strings.Contains(l, "test result:") ||
					strings.HasPrefix(l, "PASS ") ||
					strings.Contains(l, " passed, ") ||
					strings.Contains(l, " passed;") ||
					strings.Contains(l, "0 failed") {
					return strPtr(truncateSingleLine(l, 88))
				}
			}
			if totalLines == 1 && len(flatLines) > 0 {
				return strPtr(truncateSingleLine(flatLines[0], 88))
			}
			if c.ExitCode != nil {
				code := *c.ExitCode
				if code == 0 && totalLines > 0 {
					return strPtr(fmt.Sprintf("%d lines", totalLines))
				}
				if totalLines > 0 {
					return strPtr(fmt.Sprintf("exit %d · %d lines", code, totalLines))
				}
				return strPtr(fmt.Sprintf("exit %d", code))
			}
			if totalLines > 0 {
				return strPtr(fmt.Sprintf("%d lines", totalLines))
			}
			return strPtr("exit 0")
		}
	}

	switch toolName {
	case "read":
		if output == "" {
			return strPtr("empty")
		}
		lines := rustLines(output)
		if len(lines) > 0 {
			if summary, ok := parseShowingLinesSummary(strings.TrimSpace(lines[0])); ok {
				return strPtr(summary)
			}
		}
		if len(lines) == 1 {
			return strPtr("1 line")
		}
		return strPtr(fmt.Sprintf("%d lines", len(lines)))
	case "grep":
		clean := stripAnsiSGR(output)
		rawLines := rustLines(clean)
		lines := make([]string, 0, len(rawLines))
		for _, l := range rawLines {
			t := strings.TrimSpace(l)
			if t != "" && t != "--" {
				lines = append(lines, t)
			}
		}
		if len(lines) == 0 {
			return strPtr("0 matches")
		}
		if len(lines) == 1 {
			low := strings.ToLower(lines[0])
			if strings.Contains(low, "no matches") || strings.Contains(low, "no files found") || strings.Contains(low, "0 matches") {
				return strPtr("0 matches")
			}
		}
		files := make(map[string]struct{})
		allBarePaths := true
		for _, line := range lines {
			path, rest, hasColon := strings.Cut(line, ":")
			if hasColon && path != "" && (strings.ContainsRune(path, '/') || strings.ContainsRune(path, '.')) && len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
				files[path] = struct{}{}
				allBarePaths = false
			} else if strings.ContainsRune(line, ' ') || !(strings.ContainsRune(line, '/') || strings.ContainsRune(line, '.')) {
				allBarePaths = false
			}
		}
		if len(files) > 0 {
			matchWord := "matches"
			if len(lines) == 1 {
				matchWord = "match"
			}
			fileWord := "files"
			if len(files) == 1 {
				fileWord = "file"
			}
			return strPtr(fmt.Sprintf("%d %s · %d %s", len(lines), matchWord, len(files), fileWord))
		}
		if allBarePaths {
			if len(lines) == 1 {
				return strPtr(truncateSingleLine(displayToolPath(lines[0]), 80))
			}
			return strPtr(fmt.Sprintf("%d files", len(lines)))
		}
		matchWord := "matches"
		if len(lines) == 1 {
			matchWord = "match"
		}
		return strPtr(fmt.Sprintf("%d %s", len(lines), matchWord))
	case "glob", "ls":
		rawLines := rustLines(output)
		lines := make([]string, 0, len(rawLines))
		for _, l := range rawLines {
			if t := strings.TrimSpace(l); t != "" {
				lines = append(lines, t)
			}
		}
		if len(lines) == 0 {
			return strPtr("0 files")
		}
		if len(lines) == 1 {
			return strPtr(truncateSingleLine(displayToolPath(lines[0]), 80))
		}
		return strPtr(fmt.Sprintf("%d files", len(lines)))
	case "edit", "write":
		if first, found := firstMeaningfulLine(output); found {
			return strPtr(truncateSingleLine(first, 80))
		}
		return strPtr("updated")
	default:
		if output == "" {
			return strPtr("ok")
		}
		if (strings.HasPrefix(output, "{") && strings.HasSuffix(output, "}")) ||
			(strings.HasPrefix(output, "[") && strings.HasSuffix(output, "]")) {
			rawBytes := []byte(output)
			if json.Valid(rawBytes) {
				if output[0] == '[' {
					if arr, isArr := jsonArrayValue(rawBytes); isArr {
						return strPtr(fmt.Sprintf("%d items", len(arr)))
					}
				} else if obj, isObj := parseJSONObject(output); isObj {
					if errMsg, has := firstStringField(obj, []string{"error", "message"}); has {
						return strPtr(truncateSingleLine(errMsg, 88))
					}
					for _, key := range []string{"items", "issues", "results", "files", "hits", "sessions"} {
						if val, exists := obj[key]; exists {
							if arr, isArr := jsonArrayValue(val); isArr {
								return strPtr(fmt.Sprintf("%d %s", len(arr), key))
							}
						}
					}
					return strPtr("ok · " + formatByteSize(len(output)))
				}
				return strPtr("ok")
			}
		}
		if first, found := firstMeaningfulLine(stripAnsiSGR(output)); found {
			return strPtr(truncateSingleLine(first, 88))
		}
		return strPtr("ok")
	}
}

// SummarizeToolStep projects high-signal (toolName, argSummary, resultSummary) for a tool/call step.
// Non-tool steps return (nil, nil, nil).
func SummarizeToolStep(step *protocol.SessionEvent) (toolName, argSummary, resultSummary *string) {
	if step.Type != protocol.SessionEventTypeToolCall {
		return nil, nil, nil
	}
	raw := ""
	if inp := eventInput(step); inp != nil {
		raw = strings.TrimSpace(*inp)
	}
	obj, hasObj := parseJSONObject(raw)
	name := canonicalToolName(step, obj, hasObj)
	details := FormatToolDetails(step)

	arg := strings.TrimSpace(details.Headline)
	if name == "bash" {
		if stripped, ok := strings.CutPrefix(arg, "$ "); ok {
			arg = strings.TrimSpace(stripped)
		}
	}
	for _, prefix := range []string{"File ", "file ", "Read ", "read ", "Edit ", "edit ", "Write ", "write "} {
		if rest, ok := strings.CutPrefix(arg, prefix); ok {
			arg = strings.TrimSpace(rest)
			break
		}
	}
	if (name == "glob" || name == "ls") && hasObj {
		if pat, ok := firstStringField(obj, []string{"pattern", "Pattern", "glob", "DirectoryPath", "SearchDirectory", "path", "Path"}); ok {
			if dir, hasDir := firstStringField(obj, []string{"SearchDirectory", "path", "Path", "directory", "DirectoryPath"}); hasDir && dir != pat {
				arg = fmt.Sprintf("%s in %s", pat, displayToolPath(dir))
			} else {
				arg = displayToolPath(pat)
			}
		}
	}
	rawTool := ""
	if t := eventTool(step); t != nil {
		rawTool = *t
	}
	if isOpaqueBraceNoise(arg) || strings.EqualFold(arg, name) || strings.EqualFold(arg, rawTool) {
		if hasObj {
			if hint, ok := compactJSONArgHint(obj); ok {
				arg = hint
			} else {
				arg = ""
			}
		} else {
			arg = ""
		}
	}
	if arg != "" && !isOpaqueBraceNoise(arg) {
		v := truncateSingleLine(arg, 140)
		argSummary = &v
	}
	resultSummary = summarizeToolResult(name, step)
	return &name, argSummary, resultSummary
}

// ComputeTelemetry aggregates token usage, context fill, turns, and tool counts across session steps.
func ComputeTelemetry(steps []protocol.SessionEvent, latestTokens *protocol.EventTokens, defaultWindow int64) protocol.ChatTelemetry {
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
		stepTotalIn := tok.Input
		if tok.CacheRead > stepTotalIn {
			stepTotalIn = tok.CacheRead
		}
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
				c := cost
				lastTurnCostMicros = &c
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

	uncachedInput := totalInput - cachedRead
	if uncachedInput < 0 {
		uncachedInput = 0
	}
	effectiveWindow := contextWindow
	if effectiveWindow < 1 {
		effectiveWindow = 1
	}
	contextPct := int64(math.Round((float64(contextUsed) / float64(effectiveWindow)) * 100.0))
	if contextPct > 100 {
		contextPct = 100
	}
	var cacheHitPct int64
	if totalInput > 0 {
		cacheHitPct = int64(math.Round((float64(cachedRead) / float64(totalInput)) * 100.0))
		if cacheHitPct > 100 {
			cacheHitPct = 100
		}
	}

	return protocol.ChatTelemetry{
		CachedRead:         cachedRead,
		UncachedInput:      uncachedInput,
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
func ParseBoardTokens(text string) []protocol.BoardTextToken {
	locs := boardTokenRe.FindAllStringIndex(text, -1)
	tokens := make([]protocol.BoardTextToken, 0, len(locs)*2+1)
	cursor := 0
	for _, loc := range locs {
		if loc[0] > cursor {
			tokens = append(tokens, protocol.BoardTextToken{
				Kind:  protocol.BoardTextTokenKindText,
				Value: text[cursor:loc[0]],
			})
		}
		hit := text[loc[0]:loc[1]]
		kind := protocol.BoardTextTokenKindTag
		if strings.HasPrefix(hit, "@") {
			kind = protocol.BoardTextTokenKindMention
		} else if strings.HasPrefix(hit, "#") {
			kind = protocol.BoardTextTokenKindSeq
		}
		tokens = append(tokens, protocol.BoardTextToken{Kind: kind, Value: hit})
		cursor = loc[1]
	}
	if cursor < len(text) {
		tokens = append(tokens, protocol.BoardTextToken{
			Kind:  protocol.BoardTextTokenKindText,
			Value: text[cursor:],
		})
	}
	if len(tokens) == 0 {
		tokens = append(tokens, protocol.BoardTextToken{
			Kind:  protocol.BoardTextTokenKindText,
			Value: text,
		})
	}
	return tokens
}

func chatToolEntry(s *protocol.SessionEvent) protocol.ChatToolStepProjection {
	return protocol.ChatToolStepProjection{
		Seq:     s.Seq,
		Target:  ExtractToolTarget(eventAction(s), eventTool(s), eventInput(s), s.Text),
		Details: FormatToolDetails(s),
		Todo:    ParseTodoChecklist(s.Seq, s.Type, eventTool(s), eventInput(s)),
		Preview: ToolPreview(eventTool(s), eventInput(s), eventOutput(s), eventOk(s)),
	}
}

// ProjectChatSession computes the complete workspace chat projection from event history and optional snapshot tokens.
func ProjectChatSession(events []protocol.SessionEvent, latestTokens *protocol.EventTokens, defaultWindow int64) protocol.ChatSessionProjection {
	visibleSteps := VisibleChatSteps(events)
	feedItems := GroupChatSteps(visibleSteps)
	latestTodos := LatestSessionTodos(visibleSteps)
	telemetry := ComputeTelemetry(events, latestTokens, defaultWindow)
	toolEntries := make([]protocol.ChatToolStepProjection, 0)
	for i := range visibleSteps {
		if visibleSteps[i].Type == protocol.SessionEventTypeToolCall {
			toolEntries = append(toolEntries, chatToolEntry(&visibleSteps[i]))
		}
	}
	return protocol.ChatSessionProjection{
		VisibleSteps: visibleSteps,
		FeedItems:    feedItems,
		LatestTodos:  latestTodos,
		Telemetry:    telemetry,
		ToolEntries:  toolEntries,
	}
}
