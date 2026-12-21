package trajectory

import (
	"bytes"
	"encoding/json"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CommandOutputLines is the number of output lines a command preview keeps (the tail; earlier lines are counted in HiddenLines).
const CommandOutputLines = 400

const (
	writePreviewLines = 200
	fieldValueChars   = 240
	webExcerptChars   = 600
)

var pathLangByExt = map[string]string{
	"md": "markdown", "markdown": "markdown",
	"rs": "rust",
	"ts": "typescript", "tsx": "tsx",
	"js": "javascript", "mjs": "javascript", "cjs": "javascript", "jsx": "jsx",
	"json": "json", "toml": "toml",
	"yaml": "yaml", "yml": "yaml",
	"sh": "bash", "bash": "bash", "zsh": "bash",
	"py": "python", "css": "css", "html": "html", "xml": "xml",
	"sql": "sql", "swift": "swift", "go": "go",
}

// PreparedToolOutputCode is the prepared syntax-highlighted tool output payload returned by PrepareToolOutputCode.
type PreparedToolOutputCode struct {
	Code     string
	Language *string
	Meta     *string
}

// ---------------------------------------------------------------------------
// Typed JSON object helpers (zero map[string]any, deterministic sorted keys)
// ---------------------------------------------------------------------------

type jsonObject map[string]json.RawMessage

func parseJSONObject(raw string) (jsonObject, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") {
		return nil, false
	}
	var obj jsonObject
	if err := json.Unmarshal([]byte(trimmed), &obj); err != nil || obj == nil {
		return nil, false
	}
	return obj, true
}

func inputObject(input *string) (jsonObject, bool) {
	if input == nil {
		return nil, false
	}
	return parseJSONObject(*input)
}

func jsonStringValue(raw json.RawMessage) (string, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '"' {
		return "", false
	}
	var s string
	if err := json.Unmarshal(t, &s); err != nil {
		return "", false
	}
	return s, true
}

func jsonBoolValue(raw json.RawMessage) (bool, bool) {
	switch string(bytes.TrimSpace(raw)) {
	case "true":
		return true, true
	case "false":
		return false, true
	default:
		return false, false
	}
}

func jsonInt64Value(raw json.RawMessage) (int64, bool) {
	t := bytes.TrimSpace(raw)
	// Match serde_json Value::as_i64 (exact integer token, no decimal point or exponent).
	if len(t) == 0 || bytes.IndexAny(t, ".eE") >= 0 {
		return 0, false
	}
	v, err := strconv.ParseInt(string(t), 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func jsonFloat64Value(raw json.RawMessage) (float64, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || (t[0] != '-' && (t[0] < '0' || t[0] > '9')) {
		return 0, false
	}
	v, err := strconv.ParseFloat(string(t), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

func jsonArrayValue(raw json.RawMessage) ([]json.RawMessage, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 || t[0] != '[' {
		return nil, false
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(t, &arr); err != nil || arr == nil {
		return nil, false
	}
	return arr, true
}

func jsonIsNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func (o jsonObject) sortedKeys() []string {
	return slices.Sorted(maps.Keys(o))
}

func (o jsonObject) string(keys ...string) (string, bool) {
	for _, k := range keys {
		if raw, ok := o[k]; ok {
			if s, isStr := jsonStringValue(raw); isStr {
				return s, true
			}
		}
	}
	return "", false
}

func (o jsonObject) trimmedString(keys ...string) (string, bool) {
	for _, k := range keys {
		if raw, ok := o[k]; ok {
			if s, isStr := jsonStringValue(raw); isStr {
				if trimmed := strings.TrimSpace(s); trimmed != "" {
					return trimmed, true
				}
			}
		}
	}
	return "", false
}

func (o jsonObject) nonEmptyPtr(keys ...string) *string {
	s, ok := o.string(keys...)
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}
	return &s
}

func (o jsonObject) bool(key string) bool {
	raw, ok := o[key]
	if !ok {
		return false
	}
	b, ok := jsonBoolValue(raw)
	return ok && b
}

func (o jsonObject) posInt64(keys ...string) (int64, bool) {
	for _, k := range keys {
		if raw, ok := o[k]; ok {
			if n, isInt := jsonInt64Value(raw); isInt && n > 0 {
				return n, true
			}
		}
	}
	return 0, false
}

func (o jsonObject) posFloorInt(keys ...string) (int64, bool) {
	for _, k := range keys {
		if raw, ok := o[k]; ok {
			if v, isNum := jsonFloat64Value(raw); isNum && v > 0 {
				return int64(math.Floor(v)), true
			}
		}
	}
	return 0, false
}

func (o jsonObject) array(keys ...string) ([]json.RawMessage, bool) {
	for _, k := range keys {
		if raw, ok := o[k]; ok {
			if arr, isArr := jsonArrayValue(raw); isArr {
				return arr, true
			}
		}
	}
	return nil, false
}

func (o jsonObject) pretty() (string, bool) {
	return encodeJSONNoEscape(o, "  ")
}

func encodeJSONNoEscape(v any, indent string) (string, bool) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if indent != "" {
		enc.SetIndent("", indent)
	}
	if err := enc.Encode(v); err != nil {
		return "", false
	}
	return strings.TrimSuffix(buf.String(), "\n"), true
}

// compactJSONRaw returns a serde_json-compatible compact JSON serialization with sorted object keys
// and no HTML escaping.
func compactJSONRaw(raw json.RawMessage) string {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return ""
	}
	switch t[0] {
	case '{':
		var obj jsonObject
		if err := json.Unmarshal(t, &obj); err == nil && obj != nil {
			var b strings.Builder
			b.WriteByte('{')
			for i, k := range obj.sortedKeys() {
				if i > 0 {
					b.WriteByte(',')
				}
				ks, _ := encodeJSONNoEscape(k, "")
				b.WriteString(ks)
				b.WriteByte(':')
				b.WriteString(compactJSONRaw(obj[k]))
			}
			b.WriteByte('}')
			return b.String()
		}
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(t, &arr); err == nil && arr != nil {
			var b strings.Builder
			b.WriteByte('[')
			for i, item := range arr {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(compactJSONRaw(item))
			}
			b.WriteByte(']')
			return b.String()
		}
	case '"':
		if s, ok := jsonStringValue(t); ok {
			if out, ok := encodeJSONNoEscape(s, ""); ok {
				return out
			}
		}
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, t); err == nil {
		return buf.String()
	}
	return string(t)
}

// splitLines splits s into lines, dropping a single trailing newline and trimming \r (empty -> nil).
func splitLines(s string) []string {
	if s == "" {
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i, p := range parts {
		parts[i] = strings.TrimSuffix(p, "\r")
	}
	return parts
}

func takeRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	count := 0
	for idx := range s {
		if count == n {
			return s[:idx]
		}
		count++
	}
	return s
}

// BuildToolPreview computes the preview of a tool call named tool with JSON input, its output once it ran,
// and whether it succeeded. Returns nil for calls the chat shows as their plain headline.
func BuildToolPreview(tool *string, input *string, output *string, ok *bool) *ToolPreview {
	obj, valid := inputObject(input)
	if !valid {
		return nil
	}
	toolName := ""
	if tool != nil {
		toolName = *tool
	}
	kind, _ := obj.string("kind")
	switch toolName {
	case "Edit", "edit_file", "edit", "str_replace_based_edit_tool", "replace_file_content",
		"MultiEdit", "multi_replace_file_content":
		if p := multiEditPreview(obj); p != nil {
			return p
		}
		return editPreview(obj)
	case "Write", "write_file", "write", "write_to_file", "create_file":
		return writePreview(obj)
	case "NotebookEdit":
		return notebookPreview(obj)
	case "Bash", "bash", "shell", "exec_command", "run_terminal_cmd", "run_command", "RunCommand", "execute":
		return commandPreview(obj, output, ok)
	case "BashOutput", "KillShell", "KillBash":
		return shellPreview(obj, output, ok)
	case "Task", "Agent":
		return subagentPreview(obj)
	case "ExitPlanMode":
		return planPreview(obj, output, ok)
	case "WebFetch", "web_fetch", "fetch", "read_url_content":
		return webPreview(obj, output, ok, false)
	case "WebSearch", "web_search", "webSearch", "search_web":
		return webPreview(obj, output, ok, true)
	default:
		switch kind {
		case "edit":
			if p := multiEditPreview(obj); p != nil {
				return p
			}
			return editPreview(obj)
		case "write", "append":
			return writePreview(obj)
		case "execute":
			return commandPreview(obj, output, ok)
		default:
			return mcpPreview(toolName, obj)
		}
	}
}

// PermissionPreview describes what a permission request for tool with input asks to do:
// a command line, patch, path, or input key/value lines; never raw JSON.
func PermissionPreview(tool string, input *string) *ToolPreview {
	if preview := BuildToolPreview(&tool, input, nil, nil); preview != nil && preview.Kind != ToolPreviewKindWeb {
		return preview
	}
	obj, valid := inputObject(input)
	if !valid {
		return nil
	}
	kind, _ := obj.string("kind")
	isReadTool := kind == "read" || tool == "Read" || tool == "read_file" || tool == "read" ||
		tool == "view_file" || tool == "NotebookRead" || tool == "LS" || tool == "Glob"
	if isReadTool {
		if path, hasPath := editPath(obj); hasPath {
			var line *int64
			if n, hasLine := obj.posInt64("StartLine", "start_line", "startLine", "line", "offset"); hasLine {
				line = &n
			}
			return &ToolPreview{
				Kind: ToolPreviewKindRead,
				Read: &ToolPreviewRead{Path: path, Line: line},
			}
		}
	}
	fields := inputFields(obj)
	if len(fields) == 0 {
		return nil
	}
	return &ToolPreview{
		Kind:   ToolPreviewKindFields,
		Fields: &ToolPreviewFields{Fields: fields},
	}
}

func languageFromPath(raw *string) (string, bool) {
	if raw == nil || *raw == "" {
		return "", false
	}
	cleaned := *raw
	for idx, r := range cleaned {
		if unicode.IsSpace(r) || r == ':' || r == '?' || r == '#' {
			cleaned = cleaned[:idx]
			break
		}
	}
	dot := strings.LastIndexByte(cleaned, '.')
	if dot < 0 || dot+1 >= len(cleaned) {
		return "", false
	}
	lang, ok := pathLangByExt[strings.ToLower(cleaned[dot+1:])]
	return lang, ok
}

// ParseCompactInputFields parses a compact JSON object (1..=6 flat scalar keys, strings <= 240 chars
// without newlines) into key/value display rows for tool call cards.
func ParseCompactInputFields(raw string) ([]ToolField, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil, false
	}
	obj, ok := parseJSONObject(trimmed)
	if !ok || len(obj) == 0 || len(obj) > 6 {
		return nil, false
	}
	keys := obj.sortedKeys()
	fields := make([]ToolField, 0, len(keys))
	for _, key := range keys {
		val := bytes.TrimSpace(obj[key])
		if len(val) == 0 {
			return nil, false
		}
		var rendered string
		switch {
		case bytes.Equal(val, []byte("null")):
			rendered = "null"
		case val[0] == '"':
			s, isStr := jsonStringValue(val)
			if !isStr || strings.ContainsRune(s, '\n') || utf8.RuneCountInString(s) > fieldValueChars {
				return nil, false
			}
			rendered = s
		case val[0] == '{' || val[0] == '[':
			return nil, false
		case bytes.Equal(val, []byte("true")):
			rendered = "true"
		case bytes.Equal(val, []byte("false")):
			rendered = "false"
		default:
			if _, isNum := jsonFloat64Value(val); !isNum {
				return nil, false
			}
			rendered = string(val)
		}
		fields = append(fields, ToolField{Key: key, Value: rendered})
	}
	return fields, true
}

func isASCIIAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func isShowingLinesHeader(line string) bool {
	rest, ok := strings.CutPrefix(line, "Showing lines ")
	if !ok {
		return false
	}
	rng, total, ok := strings.Cut(rest, " of ")
	if !ok {
		return false
	}
	start, end, ok := strings.Cut(rng, "-")
	return ok && isASCIIAllDigits(start) && isASCIIAllDigits(end) && isASCIIAllDigits(total)
}

func stripLineNumberPrefix(line string) (string, bool) {
	trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
	digits := 0
	for digits < len(trimmed) && trimmed[digits] >= '0' && trimmed[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits >= len(trimmed) || trimmed[digits] != ':' {
		return "", false
	}
	return strings.TrimPrefix(trimmed[digits+1:], " "), true
}

func stripHeadlineVerb(headline string) string {
	for _, prefix := range []string{"file ", "read ", "edit ", "write "} {
		if len(headline) > len(prefix) && strings.EqualFold(headline[:len(prefix)], prefix) {
			return strings.TrimLeftFunc(headline[len(prefix):], unicode.IsSpace)
		}
	}
	return headline
}

// PrepareToolOutputCode prepares tool output text for syntax-highlighted rendering: strips
// `Showing lines X-Y of Z` headers, strips line-number prefixes when the first 5 lines are numbered,
// and infers language from targetPath, headline, or valid JSON payload.
func PrepareToolOutputCode(raw, headline string, targetPath *string) *PreparedToolOutputCode {
	trimmed := strings.TrimRightFunc(raw, unicode.IsSpace)
	if trimmed == "" {
		return nil
	}
	lines := strings.Split(trimmed, "\n")
	var meta *string
	bodyLines := lines
	if len(lines) > 0 {
		if firstTrim := strings.TrimSpace(lines[0]); isShowingLinesHeader(firstTrim) {
			meta = &firstTrim
			bodyLines = lines[1:]
		}
	}
	numbered := len(bodyLines) > 0
	for i := range min(len(bodyLines), 5) {
		if _, ok := stripLineNumberPrefix(bodyLines[i]); !ok {
			numbered = false
			break
		}
	}
	var code string
	if numbered {
		stripped := make([]string, len(bodyLines))
		for i, line := range bodyLines {
			if s, ok := stripLineNumberPrefix(line); ok {
				stripped[i] = s
			} else {
				stripped[i] = line
			}
		}
		code = strings.Join(stripped, "\n")
	} else {
		code = strings.Join(bodyLines, "\n")
	}

	var language *string
	if l, ok := languageFromPath(targetPath); ok {
		language = &l
	} else if hp := stripHeadlineVerb(headline); true {
		if l, ok := languageFromPath(&hp); ok {
			language = &l
		}
	}
	if language == nil && !numbered {
		check := strings.TrimSpace(code)
		if ((strings.HasPrefix(check, "{") && strings.HasSuffix(check, "}")) ||
			(strings.HasPrefix(check, "[") && strings.HasSuffix(check, "]"))) &&
			json.Valid([]byte(check)) {
			language = new("json")
		}
	}
	if language == nil && !numbered && meta == nil {
		return nil
	}
	return &PreparedToolOutputCode{Code: code, Language: language, Meta: meta}
}

func inputFields(obj jsonObject) []ToolField {
	keys := obj.sortedKeys()
	fields := make([]ToolField, 0, len(keys))
	for _, key := range keys {
		val := bytes.TrimSpace(obj[key])
		if len(val) == 0 || jsonIsNull(val) {
			continue
		}
		text, isStr := jsonStringValue(val)
		if !isStr {
			text = compactJSONRaw(val)
		}
		if utf8.RuneCountInString(text) > fieldValueChars {
			text = takeRunes(text, fieldValueChars) + "…"
		}
		fields = append(fields, ToolField{Key: key, Value: text})
	}
	return fields
}

// ---------------------------------------------------------------------------
// Subagents, Plans, Web, MCP
// ---------------------------------------------------------------------------

func subagentPreview(obj jsonObject) *ToolPreview {
	prompt, _ := obj.string("prompt")
	description := obj.nonEmptyPtr("description")
	if prompt == "" && description == nil {
		return nil
	}
	return &ToolPreview{
		Kind: ToolPreviewKindSubagent,
		Subagent: &ToolPreviewSubagent{
			Description: description,
			Prompt:      prompt,
			Agent:       obj.nonEmptyPtr("subagent_type", "agent"),
		},
	}
}

func planPreview(obj jsonObject, output *string, ok *bool) *ToolPreview {
	planPtr := obj.nonEmptyPtr("plan")
	if planPtr == nil {
		return nil
	}
	outcome := PlanOutcomeWaiting
	var feedback *string
	if ok != nil {
		if *ok {
			outcome = PlanOutcomeApproved
		} else {
			outcome = PlanOutcomeKeptPlanning
			if output != nil {
				if cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*output), "Error:")); cleaned != "" {
					feedback = &cleaned
				}
			}
		}
	}
	return &ToolPreview{
		Kind: ToolPreviewKindPlan,
		Plan: &ToolPreviewPlan{
			Plan:     *planPtr,
			Outcome:  outcome,
			Feedback: feedback,
		},
	}
}

func textExcerpt(text string, chars int) *string {
	t := strings.TrimSpace(text)
	if t == "" {
		return nil
	}
	if utf8.RuneCountInString(t) > chars {
		return new(strings.TrimRightFunc(takeRunes(t, chars), unicode.IsSpace) + "…")
	}
	return &t
}

func webPreview(obj jsonObject, output *string, ok *bool, search bool) *ToolPreview {
	var urlPtr, queryPtr *string
	if search {
		queryPtr = obj.nonEmptyPtr("query", "q", "search_term")
	} else {
		urlPtr = obj.nonEmptyPtr("url", "Url", "uri")
	}
	if urlPtr == nil && queryPtr == nil {
		return nil
	}
	var excerpt *string
	if ok != nil && *ok && output != nil {
		excerpt = textExcerpt(*output, webExcerptChars)
	}
	return &ToolPreview{
		Kind: ToolPreviewKindWeb,
		Web: &ToolPreviewWeb{
			Url:     urlPtr,
			Query:   queryPtr,
			Excerpt: excerpt,
		},
	}
}

func mcpPreview(name string, obj jsonObject) *ToolPreview {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return nil
	}
	server, tool, ok := strings.Cut(rest, "__")
	if !ok || server == "" || tool == "" {
		return nil
	}
	return &ToolPreview{
		Kind: ToolPreviewKindMcp,
		Mcp: &ToolPreviewMcp{
			Server: server,
			Tool:   tool,
			Fields: inputFields(obj),
		},
	}
}
