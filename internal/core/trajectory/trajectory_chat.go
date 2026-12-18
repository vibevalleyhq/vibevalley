package trajectory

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

// ExtractToolTarget extracts target file path, optional line number, and edit-diff capability from a tool step.
func ExtractToolTarget(action *protocol.ToolAction, tool *string, input *string, text string) *protocol.ToolTarget {
	foundPath := ""
	hasPath := false
	var foundLine *int64
	inputKind := ""

	if obj, ok := inputObject(input); ok {
		if p, has := obj.trimmedString(toolInputPathKeys...); has {
			foundPath = p
			hasPath = true
		}
		if l, has := obj.posFloorInt(toolInputLineKeys...); has {
			foundLine = &l
		}
		if k, has := obj.trimmedString("kind"); has {
			inputKind = strings.ToLower(k)
		}
	}

	if !hasPath && action != nil && (*action == protocol.ToolActionReadFile || *action == protocol.ToolActionEditFile) {
		if fields := strings.Fields(text); len(fields) > 0 {
			token := fields[0]
			if strings.ContainsRune(token, '/') || strings.ContainsRune(token, '.') {
				rawPath, rawLine, hasColon := strings.Cut(token, ":")
				if rawPath != "" {
					foundPath = rawPath
					hasPath = true
				}
				if hasColon {
					if n, err := strconv.ParseFloat(rawLine, 64); err == nil && !math.IsNaN(n) && !math.IsInf(n, 0) && n > 0 {
						foundLine = new(int64(math.Floor(n)))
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

func displayToolPath(path string) string {
	if !strings.HasPrefix(path, "/") {
		return path
	}
	var parts []string
	for p := range strings.SplitSeq(path, "/") {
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
func FormatToolDetails(step *protocol.SessionEvent) ToolDetails {
	inp := eventInput(step)
	raw := ""
	if inp != nil {
		raw = strings.TrimSpace(*inp)
	}
	obj, hasObj := parseJSONObject(raw)
	act := eventAction(step)
	tool := eventTool(step)
	target := ExtractToolTarget(act, tool, inp, step.Text)

	outputLines := countToolOutputLines(eventOutput(step))
	formattedInput := formatToolInputRaw(raw, obj, hasObj)

	if headline, inputOverride, ok := formatSpecialToolDetails(step, act, tool, inp, target, obj, hasObj, formattedInput); ok {
		return ToolDetails{Headline: headline, FormattedInput: inputOverride, OutputLines: outputLines}
	}
	return ToolDetails{
		Headline:       defaultToolHeadline(target, step.Text, tool),
		FormattedInput: formattedInput,
		OutputLines:    outputLines,
	}
}

func countToolOutputLines(out *string) int64 {
	if out == nil || *out == "" {
		return 0
	}
	return int64(strings.Count(*out, "\n") + 1)
}

func formatToolInputRaw(raw string, obj jsonObject, hasObj bool) string {
	if hasObj {
		if pretty, ok := obj.pretty(); ok {
			return pretty
		}
	}
	return raw
}

func defaultToolHeadline(target *protocol.ToolTarget, text string, tool *string) string {
	switch {
	case target != nil:
		return displayToolPath(target.Path)
	case text != "":
		return text
	case tool != nil:
		return *tool
	default:
		return ""
	}
}

func formatSpecialToolDetails(
	step *protocol.SessionEvent,
	act *protocol.ToolAction,
	tool *string,
	inp *string,
	target *protocol.ToolTarget,
	obj jsonObject,
	hasObj bool,
	formattedInput string,
) (string, string, bool) {
	if IsSubagentCall(step) && hasObj {
		if desc, ok := obj.trimmedString("description"); ok {
			return desc, formattedInput, true
		}
	}
	if headline, ok := formatShellControlHeadline(tool, obj, hasObj); ok {
		return headline, formattedInput, true
	}
	if todo := ParseTodoChecklist(step.Seq, step.Type, tool, inp); todo != nil {
		return formatTodoChecklistHeadline(todo), formattedInput, true
	}
	if act == nil {
		return "", "", false
	}
	return formatActionToolDetails(*act, target, obj, hasObj, formattedInput)
}

func formatShellControlHeadline(tool *string, obj jsonObject, hasObj bool) (string, bool) {
	if tool == nil || !hasObj {
		return "", false
	}
	switch *tool {
	case "BashOutput", "KillShell", "KillBash":
		return obj.trimmedString("bash_id", "shell_id")
	default:
		return "", false
	}
}

func formatTodoChecklistHeadline(todo *TodoChecklist) string {
	if todo.ActiveStep != nil {
		return fmt.Sprintf("%d/%d · %s", todo.DoneCount, todo.TotalCount, todo.ActiveStep.Title)
	}
	return fmt.Sprintf("%d/%d", todo.DoneCount, todo.TotalCount)
}

func formatActionToolDetails(
	act protocol.ToolAction,
	target *protocol.ToolTarget,
	obj jsonObject,
	hasObj bool,
	formattedInput string,
) (string, string, bool) {
	switch act {
	case protocol.ToolActionRunCommand:
		return formatRunCommandDetails(obj, hasObj)
	case protocol.ToolActionSearch:
		if h, ok := formatSearchHeadline(obj, hasObj); ok {
			return h, formattedInput, true
		}
	case protocol.ToolActionReadFile, protocol.ToolActionEditFile:
		if target != nil {
			h, fi := formatFileActionDetails(act, target, obj, hasObj, formattedInput)
			return h, fi, true
		}
	case protocol.ToolActionWeb:
		if hasObj {
			if webTarget, ok := obj.trimmedString("url", "Url", "query", "Query"); ok {
				return webTarget, formattedInput, true
			}
		}
	}
	return "", "", false
}

func formatRunCommandDetails(obj jsonObject, hasObj bool) (string, string, bool) {
	if !hasObj {
		return "", "", false
	}
	cmd, ok := obj.trimmedString("command", "CommandLine", "cmd")
	if !ok {
		return "", "", false
	}
	headline := "$ " + cmd
	if cwd, hasCwd := obj.trimmedString("cwd", "Cwd", "workdir", "WorkDir"); hasCwd {
		return headline, fmt.Sprintf("$ %s\ncwd: %s", cmd, cwd), true
	}
	return headline, headline, true
}

func formatSearchHeadline(obj jsonObject, hasObj bool) (string, bool) {
	if !hasObj {
		return "", false
	}
	query, ok := obj.trimmedString("query", "Query", "pattern", "Pattern")
	if !ok {
		return "", false
	}
	if inPath, hasPath := obj.trimmedString("path", "Path", "SearchPath", "SearchDirectory", "directory", "dir", "Directory"); hasPath {
		return fmt.Sprintf("%s in %s", query, displayToolPath(inPath)), true
	}
	return query, true
}

func formatFileActionDetails(
	act protocol.ToolAction,
	target *protocol.ToolTarget,
	obj jsonObject,
	hasObj bool,
	formattedInput string,
) (string, string) {
	startLine, endLine := resolveFileLineRange(target, obj, hasObj)
	headline := formatFileRangeHeadline(displayToolPath(target.Path), startLine, endLine)
	if act == protocol.ToolActionReadFile && hasObj {
		formattedInput = formatReadExtraInput(obj)
	}
	return headline, formattedInput
}

func resolveFileLineRange(target *protocol.ToolTarget, obj jsonObject, hasObj bool) (startLine, endLine *int64) {
	if target.Line != nil {
		startLine = new(*target.Line)
	} else if hasObj {
		if l, ok := obj.posFloorInt(toolInputLineKeys...); ok {
			startLine = &l
		}
	}
	if !hasObj {
		return startLine, nil
	}
	if e, ok := obj.posFloorInt("EndLine", "end_line", "endLine"); ok {
		return startLine, &e
	}
	if limitVal, ok := obj.posFloorInt("limit"); ok {
		start := int64(1)
		if startLine != nil {
			start = *startLine
		}
		limMinus := max(limitVal-1, 0)
		if start > math.MaxInt64-limMinus {
			return startLine, new(int64(math.MaxInt64))
		}
		return startLine, new(start + limMinus)
	}
	return startLine, nil
}

func formatFileRangeHeadline(shown string, startLine, endLine *int64) string {
	switch {
	case startLine != nil && endLine != nil && *endLine > *startLine:
		return fmt.Sprintf("%s:%d-%d", shown, *startLine, *endLine)
	case startLine != nil:
		return fmt.Sprintf("%s:%d", shown, *startLine)
	case endLine != nil:
		return fmt.Sprintf("%s:1-%d", shown, *endLine)
	default:
		return shown
	}
}

func formatReadExtraInput(obj jsonObject) string {
	extra := make(jsonObject)
	for k, v := range obj {
		if !slices.Contains(readSchemaRedundantKeys, k) {
			extra[k] = v
		}
	}
	if len(extra) == 0 {
		return ""
	}
	if pretty, ok := extra.pretty(); ok {
		return pretty
	}
	return ""
}

func truncateSingleLine(raw string, maxChars int) string {
	trimmed := strings.TrimSpace(collapseWhitespace(raw))
	if utf8.RuneCountInString(trimmed) <= maxChars {
		return trimmed
	}
	return strings.TrimRightFunc(takeRunes(trimmed, max(maxChars-1, 0)), unicode.IsSpace) + "…"
}

func isOpaqueBraceNoise(s string) bool {
	switch strings.TrimSpace(s) {
	case "", "{", "}", "{}", "[]", "{...}", "{...", "{…}", "{…":
		return true
	default:
		return false
	}
}

func firstMeaningfulLine(raw string) (string, bool) {
	for _, l := range splitLines(raw) {
		if c := strings.TrimSpace(collapseWhitespace(l)); c != "" && !isOpaqueBraceNoise(c) {
			return c, true
		}
	}
	return "", false
}

func cleanErrorOutputLine(raw string) (string, bool) {
	lines := splitLines(stripAnsiSGR(raw))
	candidates := make([]string, 0, len(lines))
	for _, l := range lines {
		untagged := strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(l), "<tool_use_error>"), "</tool_use_error>")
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
		if kind, ok := obj.string("kind"); ok {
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
		trimmed := strings.TrimPrefix(raw, "mcp__")
		if trimmed == raw {
			trimmed = strings.TrimPrefix(raw, "mcp_")
		}
		normalized := strings.ReplaceAll(trimmed, "__", ".")
		if utf8.RuneCountInString(normalized) <= 24 {
			return normalized
		}
		if _, after, ok := strings.CutLast(normalized, "."); ok {
			return truncateSingleLine(after, 24)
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
				if strings.HasPrefix(rendered, "/") {
					rendered = displayToolPath(rendered)
				}
				parts = append(parts, rendered)
				if len(parts) >= 2 {
					break
				}
			}
		}
	}
	if len(parts) == 0 {
		for _, k := range obj.sortedKeys() {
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
	switch {
	case bytesLen < 1024:
		return fmt.Sprintf("%d B", bytesLen)
	case bytesLen < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(bytesLen)/1024.0)
	default:
		return fmt.Sprintf("%.1f MB", float64(bytesLen)/(1024.0*1024.0))
	}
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
	count := uint64(1)
	if end >= start {
		count = end - start + 1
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
	output := ""
	if out := eventOutput(step); out != nil {
		output = strings.TrimSpace(*out)
	}
	if !*okPtr {
		if first, found := cleanErrorOutputLine(output); found {
			return new(truncateSingleLine(first, 96))
		}
		return new("failed")
	}

	if preview := BuildToolPreview(eventTool(step), eventInput(step), eventOutput(step), okPtr); preview != nil {
		if summary := summarizeToolPreview(preview); summary != nil {
			return summary
		}
	}

	switch toolName {
	case "read":
		return summarizeReadToolOutput(output)
	case "grep":
		return summarizeGrepToolOutput(output)
	case "glob", "ls":
		return summarizeFileListToolOutput(output)
	case "edit", "write":
		if first, found := firstMeaningfulLine(output); found {
			return new(truncateSingleLine(first, 80))
		}
		return new("updated")
	default:
		return summarizeDefaultToolOutput(output)
	}
}

func summarizeToolPreview(preview *ToolPreview) *string {
	switch preview.Kind {
	case ToolPreviewKindEdit:
		return summarizeEditPreview(preview.Edit)
	case ToolPreviewKindCommand:
		return summarizeCommandPreview(preview.Command)
	default:
		return nil
	}
}

func summarizeEditPreview(e *ToolPreviewEdit) *string {
	if e.Created && e.Removed == 0 {
		if e.Added == 1 {
			return new("created · 1 line")
		}
		return new(fmt.Sprintf("created · %d lines", e.Added))
	}
	if e.Added > 0 || e.Removed > 0 {
		return new(fmt.Sprintf("+%d -%d", e.Added, e.Removed))
	}
	return new("updated")
}

func summarizeCommandPreview(c *ToolPreviewCommand) *string {
	totalLines := len(c.Output) + int(max(c.HiddenLines, 0))
	flatLines := collectNonEmptyCommandLines(c.Output)
	if testLine, ok := findTestSummaryLine(flatLines); ok {
		return new(truncateSingleLine(testLine, 88))
	}
	if totalLines == 1 && len(flatLines) > 0 {
		return new(truncateSingleLine(flatLines[0], 88))
	}
	if c.ExitCode != nil {
		return formatCommandExitSummary(*c.ExitCode, totalLines)
	}
	if totalLines > 0 {
		return new(fmt.Sprintf("%d lines", totalLines))
	}
	return new("exit 0")
}

func collectNonEmptyCommandLines(output []TerminalLine) []string {
	flatLines := make([]string, 0, len(output))
	for _, l := range output {
		if flat := strings.TrimSpace(collapseWhitespace(termLinePlainText(l))); flat != "" {
			flatLines = append(flatLines, flat)
		}
	}
	return flatLines
}

func findTestSummaryLine(flatLines []string) (string, bool) {
	for _, l := range slices.Backward(flatLines) {
		if isTestResultSummaryLine(l) {
			return l, true
		}
	}
	return "", false
}

func isTestResultSummaryLine(l string) bool {
	return strings.Contains(l, "test result:") ||
		strings.HasPrefix(l, "PASS ") ||
		strings.Contains(l, " passed, ") ||
		strings.Contains(l, " passed;") ||
		strings.Contains(l, "0 failed")
}

func formatCommandExitSummary(code int64, totalLines int) *string {
	if code == 0 && totalLines > 0 {
		return new(fmt.Sprintf("%d lines", totalLines))
	}
	if totalLines > 0 {
		return new(fmt.Sprintf("exit %d · %d lines", code, totalLines))
	}
	return new(fmt.Sprintf("exit %d", code))
}

func summarizeReadToolOutput(output string) *string {
	if output == "" {
		return new("empty")
	}
	lines := splitLines(output)
	if len(lines) > 0 {
		if summary, ok := parseShowingLinesSummary(strings.TrimSpace(lines[0])); ok {
			return &summary
		}
	}
	if len(lines) == 1 {
		return new("1 line")
	}
	return new(fmt.Sprintf("%d lines", len(lines)))
}

func summarizeGrepToolOutput(output string) *string {
	lines := collectGrepResultLines(output)
	if len(lines) == 0 || isEmptyGrepMessage(lines) {
		return new("0 matches")
	}
	fileCount, allBarePaths := classifyGrepLines(lines)
	matchWord := pluralizeWord(len(lines), "match", "matches")
	if fileCount > 0 {
		fileWord := pluralizeWord(fileCount, "file", "files")
		return new(fmt.Sprintf("%d %s · %d %s", len(lines), matchWord, fileCount, fileWord))
	}
	if allBarePaths {
		if len(lines) == 1 {
			return new(truncateSingleLine(displayToolPath(lines[0]), 80))
		}
		return new(fmt.Sprintf("%d files", len(lines)))
	}
	return new(fmt.Sprintf("%d %s", len(lines), matchWord))
}

func collectGrepResultLines(output string) []string {
	rawLines := splitLines(stripAnsiSGR(output))
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" && t != "--" {
			lines = append(lines, t)
		}
	}
	return lines
}

func isEmptyGrepMessage(lines []string) bool {
	if len(lines) != 1 {
		return false
	}
	low := strings.ToLower(lines[0])
	return strings.Contains(low, "no matches") ||
		strings.Contains(low, "no files found") ||
		strings.Contains(low, "0 matches")
}

func classifyGrepLines(lines []string) (fileCount int, allBarePaths bool) {
	files := make(map[string]struct{})
	allBarePaths = true
	for _, line := range lines {
		if path, ok := extractGrepFilePath(line); ok {
			files[path] = struct{}{}
			allBarePaths = false
		} else if !looksLikeBarePath(line) {
			allBarePaths = false
		}
	}
	return len(files), allBarePaths
}

func extractGrepFilePath(line string) (string, bool) {
	path, rest, hasColon := strings.Cut(line, ":")
	if !hasColon || path == "" || len(rest) == 0 || rest[0] < '0' || rest[0] > '9' {
		return "", false
	}
	if !strings.ContainsRune(path, '/') && !strings.ContainsRune(path, '.') {
		return "", false
	}
	return path, true
}

func looksLikeBarePath(line string) bool {
	return !strings.ContainsRune(line, ' ') && (strings.ContainsRune(line, '/') || strings.ContainsRune(line, '.'))
}

func pluralizeWord(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

func summarizeFileListToolOutput(output string) *string {
	rawLines := splitLines(output)
	lines := make([]string, 0, len(rawLines))
	for _, l := range rawLines {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	switch len(lines) {
	case 0:
		return new("0 files")
	case 1:
		return new(truncateSingleLine(displayToolPath(lines[0]), 80))
	default:
		return new(fmt.Sprintf("%d files", len(lines)))
	}
}

func summarizeDefaultToolOutput(output string) *string {
	if output == "" {
		return new("ok")
	}
	if summary, ok := summarizeJSONToolOutput(output); ok {
		return summary
	}
	if first, found := firstMeaningfulLine(stripAnsiSGR(output)); found {
		return new(truncateSingleLine(first, 88))
	}
	return new("ok")
}

func summarizeJSONToolOutput(output string) (*string, bool) {
	isObj := strings.HasPrefix(output, "{") && strings.HasSuffix(output, "}")
	isArr := strings.HasPrefix(output, "[") && strings.HasSuffix(output, "]")
	if !isObj && !isArr {
		return nil, false
	}
	rawBytes := []byte(output)
	if !json.Valid(rawBytes) {
		return nil, false
	}
	if isArr {
		if arr, ok := jsonArrayValue(rawBytes); ok {
			return new(fmt.Sprintf("%d items", len(arr))), true
		}
		return new("ok"), true
	}
	return summarizeJSONObjectOutput(output), true
}

func summarizeJSONObjectOutput(output string) *string {
	obj, isObj := parseJSONObject(output)
	if !isObj {
		return new("ok")
	}
	if errMsg, has := obj.trimmedString("error", "message"); has {
		return new(truncateSingleLine(errMsg, 88))
	}
	for _, key := range []string{"items", "issues", "results", "files", "hits", "sessions"} {
		if arr, isArr := obj.array(key); isArr {
			return new(fmt.Sprintf("%d %s", len(arr), key))
		}
	}
	return new("ok · " + formatByteSize(len(output)))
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
		if pat, ok := obj.trimmedString("pattern", "Pattern", "glob", "DirectoryPath", "SearchDirectory", "path", "Path"); ok {
			if dir, hasDir := obj.trimmedString("SearchDirectory", "path", "Path", "directory", "DirectoryPath"); hasDir && dir != pat {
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
		argSummary = new(truncateSingleLine(arg, 140))
	}
	resultSummary = summarizeToolResult(name, step)
	return &name, argSummary, resultSummary
}
