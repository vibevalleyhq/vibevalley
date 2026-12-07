package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// CommandOutputLines is the number of output lines a command preview keeps (the tail; earlier lines are counted in HiddenLines).
const CommandOutputLines = 400

const (
	writePreviewLines = 200
	fieldValueChars   = 240
	webExcerptChars   = 600
)

var (
	exitCodeRe     = regexp.MustCompile(`^\s*Exit code:?\s*(-?\d+)\s*$`)
	backgroundIDRe = regexp.MustCompile(`(?i)running in (?:the )?background with ID:\s*([A-Za-z0-9_-]+)`)
)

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
	t := bytes.TrimSpace(raw)
	if bytes.Equal(t, []byte("true")) {
		return true, true
	}
	if bytes.Equal(t, []byte("false")) {
		return false, true
	}
	return false, false
}

func jsonInt64Value(raw json.RawMessage) (int64, bool) {
	t := bytes.TrimSpace(raw)
	if len(t) == 0 {
		return 0, false
	}
	// Match serde_json Value::as_i64 (exact integer token, no decimal point or exponent).
	if bytes.IndexAny(t, ".eE") >= 0 {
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
	if len(t) == 0 {
		return 0, false
	}
	c := t[0]
	if c != '-' && (c < '0' || c > '9') {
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

func jsonSortedKeys(obj jsonObject) []string {
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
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

func prettyJSONObject(obj jsonObject) (string, bool) {
	return encodeJSONNoEscape(obj, "  ")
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
			keys := jsonSortedKeys(obj)
			var b strings.Builder
			b.WriteByte('{')
			for i, k := range keys {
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
		var s string
		if err := json.Unmarshal(t, &s); err == nil {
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

func textField(obj jsonObject, keys []string) (string, bool) {
	for _, k := range keys {
		if raw, ok := obj[k]; ok {
			if s, isStr := jsonStringValue(raw); isStr {
				return s, true
			}
		}
	}
	return "", false
}

func nonEmptyPtr(s string, ok bool) *string {
	if !ok || strings.TrimSpace(s) == "" {
		return nil
	}
	v := s
	return &v
}

// rustLines splits s identically to Rust's str::lines() (drops trailing newline, handles \r\n and \n, empty -> nil).
func rustLines(s string) []string {
	if s == "" {
		return nil
	}
	if strings.HasSuffix(s, "\n") {
		s = s[:len(s)-1]
	}
	parts := strings.Split(s, "\n")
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

// ToolPreview computes the preview of a tool call named tool with JSON input, its output once it ran,
// and whether it succeeded. Returns nil for calls the chat shows as their plain headline.
func ToolPreview(tool *string, input *string, output *string, ok *bool) *protocol.ToolPreview {
	obj, valid := inputObject(input)
	if !valid {
		return nil
	}
	toolName := ""
	if tool != nil {
		toolName = *tool
	}
	kind, _ := textField(obj, []string{"kind"})
	switch toolName {
	case "Edit", "edit_file", "edit", "str_replace_based_edit_tool", "replace_file_content":
		if p := multiEditPreview(obj); p != nil {
			return p
		}
		return editPreview(obj)
	case "MultiEdit", "multi_replace_file_content":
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
func PermissionPreview(tool string, input *string) *protocol.ToolPreview {
	if preview := ToolPreview(&tool, input, nil, nil); preview != nil && preview.Kind != protocol.ToolPreviewKindWeb {
		return preview
	}
	obj, valid := inputObject(input)
	if !valid {
		return nil
	}
	kind, _ := textField(obj, []string{"kind"})
	kindIsRead := kind == "read"
	isReadTool := kindIsRead || tool == "Read" || tool == "read_file" || tool == "read" || tool == "view_file" ||
		tool == "NotebookRead" || tool == "LS" || tool == "Glob"
	if isReadTool {
		if path, hasPath := editPath(obj); hasPath {
			var line *int64
			for _, k := range []string{"StartLine", "start_line", "startLine", "line", "offset"} {
				if raw, exists := obj[k]; exists {
					if n, isInt := jsonInt64Value(raw); isInt && n > 0 {
						v := n
						line = &v
						break
					}
				}
			}
			return &protocol.ToolPreview{
				Kind: protocol.ToolPreviewKindRead,
				Read: &protocol.ToolPreviewRead{Path: path, Line: line},
			}
		}
	}
	fields := inputFields(obj)
	if len(fields) == 0 {
		return nil
	}
	return &protocol.ToolPreview{
		Kind:   protocol.ToolPreviewKindFields,
		Fields: &protocol.ToolPreviewFields{Fields: fields},
	}
}

func languageFromPath(raw *string) (string, bool) {
	if raw == nil || *raw == "" {
		return "", false
	}
	s := *raw
	cleaned := s
	for idx, r := range s {
		if unicode.IsSpace(r) || r == ':' || r == '?' || r == '#' {
			cleaned = s[:idx]
			break
		}
	}
	dot := strings.LastIndexByte(cleaned, '.')
	if dot < 0 || dot+1 >= len(cleaned) {
		return "", false
	}
	switch strings.ToLower(cleaned[dot+1:]) {
	case "md", "markdown":
		return "markdown", true
	case "rs":
		return "rust", true
	case "ts":
		return "typescript", true
	case "tsx":
		return "tsx", true
	case "js", "mjs", "cjs":
		return "javascript", true
	case "jsx":
		return "jsx", true
	case "json":
		return "json", true
	case "toml":
		return "toml", true
	case "yaml", "yml":
		return "yaml", true
	case "sh", "bash", "zsh":
		return "bash", true
	case "py":
		return "python", true
	case "css":
		return "css", true
	case "html":
		return "html", true
	case "xml":
		return "xml", true
	case "sql":
		return "sql", true
	case "swift":
		return "swift", true
	case "go":
		return "go", true
	default:
		return "", false
	}
}

// ParseCompactInputFields parses a compact JSON object (1..=6 flat scalar keys, strings <= 240 chars
// without newlines) into key/value display rows for tool call cards.
func ParseCompactInputFields(raw string) ([]protocol.ToolField, bool) {
	trimmed := strings.TrimSpace(raw)
	if !strings.HasPrefix(trimmed, "{") || !strings.HasSuffix(trimmed, "}") {
		return nil, false
	}
	obj, ok := parseJSONObject(trimmed)
	if !ok || len(obj) == 0 || len(obj) > 6 {
		return nil, false
	}
	keys := jsonSortedKeys(obj)
	fields := make([]protocol.ToolField, 0, len(keys))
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
		fields = append(fields, protocol.ToolField{Key: key, Value: rendered})
	}
	return fields, true
}

func isASCIIAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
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
	if !ok {
		return false
	}
	return isASCIIAllDigits(start) && isASCIIAllDigits(end) && isASCIIAllDigits(total)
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
	after := trimmed[digits+1:]
	after = strings.TrimPrefix(after, " ")
	return after, true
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
			m := firstTrim
			meta = &m
			bodyLines = lines[1:]
		}
	}
	numbered := len(bodyLines) > 0
	checkCount := len(bodyLines)
	if checkCount > 5 {
		checkCount = 5
	}
	for i := 0; i < checkCount; i++ {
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
	} else {
		hp := stripHeadlineVerb(headline)
		if l, ok := languageFromPath(&hp); ok {
			language = &l
		}
	}
	if language == nil && !numbered {
		check := strings.TrimSpace(code)
		if ((strings.HasPrefix(check, "{") && strings.HasSuffix(check, "}")) ||
			(strings.HasPrefix(check, "[") && strings.HasSuffix(check, "]"))) &&
			json.Valid([]byte(check)) {
			l := "json"
			language = &l
		}
	}
	if language == nil && !numbered && meta == nil {
		return nil
	}
	return &PreparedToolOutputCode{
		Code:     code,
		Language: language,
		Meta:     meta,
	}
}

func inputFields(obj jsonObject) []protocol.ToolField {
	keys := jsonSortedKeys(obj)
	fields := make([]protocol.ToolField, 0, len(keys))
	for _, key := range keys {
		val := bytes.TrimSpace(obj[key])
		if len(val) == 0 || jsonIsNull(val) {
			continue
		}
		var text string
		if s, isStr := jsonStringValue(val); isStr {
			text = s
		} else {
			text = compactJSONRaw(val)
		}
		if utf8.RuneCountInString(text) > fieldValueChars {
			text = takeRunes(text, fieldValueChars) + "…"
		}
		fields = append(fields, protocol.ToolField{Key: key, Value: text})
	}
	return fields
}

// ---------------------------------------------------------------------------
// Edits & pure-Go Myers line diff
// ---------------------------------------------------------------------------

type patchLine struct {
	mark byte
	text string
}

type diffHunk struct {
	oldStart int
	newStart int
	lines    []patchLine
}

func textLines(s string) []string {
	if s == "" {
		return nil
	}
	s = strings.TrimSuffix(s, "\n")
	return strings.Split(s, "\n")
}

type editOpTag uint8

const (
	editEqual editOpTag = iota
	editDelete
	editInsert
)

type editSpan struct {
	tag      editOpTag
	oldStart int
	oldEnd   int
	newStart int
	newEnd   int
}

// myersLineDiff computes a shortest edit script between oldLines and newLines using Myers' O(ND) algorithm,
// returning merged spans (Equal, Delete, Insert) with Deletes always ordered before Inserts in a change block.
func myersLineDiff(oldLines, newLines []string) []editSpan {
	n := len(oldLines)
	m := len(newLines)
	if n == 0 && m == 0 {
		return nil
	}
	if n == 0 {
		return []editSpan{{tag: editInsert, oldStart: 0, oldEnd: 0, newStart: 0, newEnd: m}}
	}
	if m == 0 {
		return []editSpan{{tag: editDelete, oldStart: 0, oldEnd: n, newStart: 0, newEnd: 0}}
	}

	// Trim common prefix and suffix to keep the Myers grid minimal.
	prefix := 0
	for prefix < n && prefix < m && oldLines[prefix] == newLines[prefix] {
		prefix++
	}
	if prefix == n && prefix == m {
		return []editSpan{{tag: editEqual, oldStart: 0, oldEnd: n, newStart: 0, newEnd: m}}
	}
	suffix := 0
	for suffix < n-prefix && suffix < m-prefix && oldLines[n-1-suffix] == newLines[m-1-suffix] {
		suffix++
	}

	midOld := oldLines[prefix : n-suffix]
	midNew := newLines[prefix : m-suffix]

	var midOps []editSpan
	if len(midOld) == 0 {
		midOps = []editSpan{{tag: editInsert, oldStart: prefix, oldEnd: prefix, newStart: prefix, newEnd: m - suffix}}
	} else if len(midNew) == 0 {
		midOps = []editSpan{{tag: editDelete, oldStart: prefix, oldEnd: n - suffix, newStart: prefix, newEnd: prefix}}
	} else {
		midOps = myersCore(midOld, midNew, prefix, prefix)
	}

	ops := make([]editSpan, 0, len(midOps)+2)
	if prefix > 0 {
		ops = append(ops, editSpan{tag: editEqual, oldStart: 0, oldEnd: prefix, newStart: 0, newEnd: prefix})
	}
	ops = append(ops, midOps...)
	if suffix > 0 {
		ops = append(ops, editSpan{tag: editEqual, oldStart: n - suffix, oldEnd: n, newStart: m - suffix, newEnd: m})
	}
	return normalizeEditSpans(ops)
}

func myersCore(a, b []string, oldOff, newOff int) []editSpan {
	n := len(a)
	m := len(b)
	maxD := n + m
	// Bound memory for pathological huge edits (> 4096 edits): fall back to full replace.
	const maxTrackedD = 4096
	if maxD > maxTrackedD {
		return []editSpan{
			{tag: editDelete, oldStart: oldOff, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff},
			{tag: editInsert, oldStart: oldOff + n, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff + m},
		}
	}

	offset := maxD
	v := make([]int, 2*maxD+1)
	trace := make([][]int, 0, min(maxD+1, 64))

	foundD := -1
	for d := 0; d <= maxD; d++ {
		snap := make([]int, 2*d+1)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[k-1+offset] < v[k+1+offset]) {
				x = v[k+1+offset] // insert (move down)
			} else {
				x = v[k-1+offset] + 1 // delete (move right)
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[k+offset] = x
			snap[k+d] = x
			if x >= n && y >= m {
				foundD = d
				break
			}
		}
		trace = append(trace, snap)
		if foundD >= 0 {
			break
		}
	}

	if foundD < 0 {
		return []editSpan{
			{tag: editDelete, oldStart: oldOff, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff},
			{tag: editInsert, oldStart: oldOff + n, oldEnd: oldOff + n, newStart: newOff, newEnd: newOff + m},
		}
	}

	// Backtrack from (n, m) to (0, 0).
	var rev []editSpan
	x, y := n, m
	for d := foundD; d > 0; d-- {
		prev := trace[d-1]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[k-1+(d-1)] < prev[k+1+(d-1)]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[prevK+(d-1)]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			rev = append(rev, editSpan{
				tag:      editEqual,
				oldStart: oldOff + x - 1,
				oldEnd:   oldOff + x,
				newStart: newOff + y - 1,
				newEnd:   newOff + y,
			})
			x--
			y--
		}
		if x > prevX {
			rev = append(rev, editSpan{
				tag:      editDelete,
				oldStart: oldOff + prevX,
				oldEnd:   oldOff + x,
				newStart: newOff + prevY,
				newEnd:   newOff + prevY,
			})
		} else {
			rev = append(rev, editSpan{
				tag:      editInsert,
				oldStart: oldOff + prevX,
				oldEnd:   oldOff + prevX,
				newStart: newOff + prevY,
				newEnd:   newOff + y,
			})
		}
		x, y = prevX, prevY
	}
	if x > 0 && y > 0 {
		rev = append(rev, editSpan{
			tag:      editEqual,
			oldStart: oldOff,
			oldEnd:   oldOff + x,
			newStart: newOff,
			newEnd:   newOff + y,
		})
	}
	slices.Reverse(rev)
	return rev
}

// normalizeEditSpans merges contiguous spans of the same tag and orders Deletes before Inserts
// within each non-Equal run (matching similar::TextDiff unified diff output).
func normalizeEditSpans(ops []editSpan) []editSpan {
	if len(ops) == 0 {
		return nil
	}
	var out []editSpan
	i := 0
	for i < len(ops) {
		if ops[i].tag == editEqual {
			startOld, endOld := ops[i].oldStart, ops[i].oldEnd
			startNew, endNew := ops[i].newStart, ops[i].newEnd
			for i+1 < len(ops) && ops[i+1].tag == editEqual {
				i++
				endOld = ops[i].oldEnd
				endNew = ops[i].newEnd
			}
			if endOld > startOld {
				out = append(out, editSpan{tag: editEqual, oldStart: startOld, oldEnd: endOld, newStart: startNew, newEnd: endNew})
			}
			i++
			continue
		}
		delStartOld, delEndOld := ops[i].oldStart, ops[i].oldEnd
		insStartNew, insEndNew := ops[i].newStart, ops[i].newEnd
		for i+1 < len(ops) && ops[i+1].tag != editEqual {
			i++
			if ops[i].oldEnd > delEndOld {
				delEndOld = ops[i].oldEnd
			}
			if ops[i].newEnd > insEndNew {
				insEndNew = ops[i].newEnd
			}
		}
		if delEndOld > delStartOld {
			out = append(out, editSpan{tag: editDelete, oldStart: delStartOld, oldEnd: delEndOld, newStart: insStartNew, newEnd: insStartNew})
		}
		if insEndNew > insStartNew {
			out = append(out, editSpan{tag: editInsert, oldStart: delEndOld, oldEnd: delEndOld, newStart: insStartNew, newEnd: insEndNew})
		}
		i++
	}
	return out
}

func groupEditSpans(ops []editSpan, radius int) [][]editSpan {
	if len(ops) == 0 {
		return nil
	}
	if len(ops) == 1 && ops[0].tag == editEqual {
		return nil
	}
	trimmed := slices.Clone(ops)
	if trimmed[0].tag == editEqual {
		length := trimmed[0].oldEnd - trimmed[0].oldStart
		if length > radius {
			shift := length - radius
			trimmed[0].oldStart += shift
			trimmed[0].newStart += shift
		}
	}
	lastIdx := len(trimmed) - 1
	if trimmed[lastIdx].tag == editEqual {
		length := trimmed[lastIdx].oldEnd - trimmed[lastIdx].oldStart
		if length > radius {
			trimmed[lastIdx].oldEnd = trimmed[lastIdx].oldStart + radius
			trimmed[lastIdx].newEnd = trimmed[lastIdx].newStart + radius
		}
	}

	var groups [][]editSpan
	var cur []editSpan
	for _, op := range trimmed {
		if op.tag == editEqual && (op.oldEnd-op.oldStart) > 2*radius {
			head := editSpan{
				tag:      editEqual,
				oldStart: op.oldStart,
				oldEnd:   op.oldStart + radius,
				newStart: op.newStart,
				newEnd:   op.newStart + radius,
			}
			cur = append(cur, head)
			groups = append(groups, cur)
			cur = []editSpan{{
				tag:      editEqual,
				oldStart: op.oldEnd - radius,
				oldEnd:   op.oldEnd,
				newStart: op.newEnd - radius,
				newEnd:   op.newEnd,
			}}
		} else {
			cur = append(cur, op)
		}
	}
	if len(cur) > 0 && !(len(cur) == 1 && cur[0].tag == editEqual) {
		groups = append(groups, cur)
	}
	return groups
}

// diffHunks produces the hunks turning old into new, numbered from oldBase / newBase (1-based).
func diffHunks(oldText, newText string, oldBase, newBase int) []diffHunk {
	oldLines := textLines(oldText)
	newLines := textLines(newText)
	ops := myersLineDiff(oldLines, newLines)
	groups := groupEditSpans(ops, 3)
	if len(groups) == 0 {
		return nil
	}
	hunks := make([]diffHunk, 0, len(groups))
	for _, group := range groups {
		if len(group) == 0 {
			continue
		}
		first := group[0]
		var lines []patchLine
		for _, op := range group {
			switch op.tag {
			case editEqual:
				for i := op.oldStart; i < op.oldEnd; i++ {
					lines = append(lines, patchLine{mark: ' ', text: oldLines[i]})
				}
			case editDelete:
				for i := op.oldStart; i < op.oldEnd; i++ {
					lines = append(lines, patchLine{mark: '-', text: oldLines[i]})
				}
			case editInsert:
				for i := op.newStart; i < op.newEnd; i++ {
					lines = append(lines, patchLine{mark: '+', text: newLines[i]})
				}
			}
		}
		hunks = append(hunks, diffHunk{
			oldStart: oldBase + first.oldStart,
			newStart: newBase + first.newStart,
			lines:    lines,
		})
	}
	return hunks
}

func renderPatch(path string, hunks []diffHunk, created bool) (patch string, added, removed, rows int64) {
	var out strings.Builder
	if created {
		out.WriteString("--- /dev/null\n")
	} else {
		out.WriteString("--- a/")
		out.WriteString(path)
		out.WriteByte('\n')
	}
	out.WriteString("+++ b/")
	out.WriteString(path)
	out.WriteByte('\n')
	for _, hunk := range hunks {
		oldLen := 0
		newLen := 0
		for _, l := range hunk.lines {
			if l.mark != '+' {
				oldLen++
			}
			if l.mark != '-' {
				newLen++
			}
		}
		oldStart := hunk.oldStart
		if oldLen == 0 && oldStart > 0 {
			oldStart--
		}
		newStart := hunk.newStart
		if newLen == 0 && newStart > 0 {
			newStart--
		}
		out.WriteString(fmt.Sprintf("@@ -%d,%d +%d,%d @@\n", oldStart, oldLen, newStart, newLen))
		for _, l := range hunk.lines {
			out.WriteByte(l.mark)
			out.WriteString(l.text)
			out.WriteByte('\n')
			switch l.mark {
			case '+':
				added++
			case '-':
				removed++
			}
		}
		maxLen := oldLen
		if newLen > maxLen {
			maxLen = newLen
		}
		rows += int64(maxLen) + 1
	}
	return out.String(), added, removed, rows
}

type editPairVal struct {
	old string
	new string
}

func editPreviewOf(path string, pairs []editPairVal) *protocol.ToolPreview {
	var hunks []diffHunk
	oldBase, newBase := 1, 1
	for _, pair := range pairs {
		edit := diffHunks(pair.old, pair.new, oldBase, newBase)
		oldBase += len(textLines(pair.old)) + 1
		newBase += len(textLines(pair.new)) + 1
		hunks = append(hunks, edit...)
	}
	if len(hunks) == 0 {
		return nil
	}
	patch, added, removed, rows := renderPatch(path, hunks, false)
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindEdit,
		Edit: &protocol.ToolPreviewEdit{
			Path:    path,
			Patch:   patch,
			Added:   added,
			Removed: removed,
			Rows:    rows,
			Created: false,
		},
	}
}

func editPair(obj jsonObject) (editPairVal, bool) {
	oldStr, ok := textField(obj, []string{"old_string", "old_str", "Target", "TargetContent", "old_text", "oldText"})
	if !ok {
		return editPairVal{}, false
	}
	newStr, _ := textField(obj, []string{"new_string", "new_str", "Replacement", "ReplacementContent", "new_text", "newText"})
	return editPairVal{old: oldStr, new: newStr}, true
}

func editPath(obj jsonObject) (string, bool) {
	p, ok := textField(obj, []string{
		"file_path",
		"path",
		"Path",
		"filePath",
		"TargetFile",
		"targetFile",
		"AbsolutePath",
		"absolutePath",
		"notebook_path",
	})
	if !ok || strings.TrimSpace(p) == "" {
		return "", false
	}
	return p, true
}

func editPreview(obj jsonObject) *protocol.ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	pair, ok := editPair(obj)
	if !ok {
		return nil
	}
	return editPreviewOf(path, []editPairVal{pair})
}

func multiEditPreview(obj jsonObject) *protocol.ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	var rawArr json.RawMessage
	for _, k := range []string{"edits", "Edits", "ReplacementChunks"} {
		if v, exists := obj[k]; exists {
			rawArr = v
			break
		}
	}
	arr, ok := jsonArrayValue(rawArr)
	if !ok {
		return nil
	}
	pairs := make([]editPairVal, 0, len(arr))
	for _, elem := range arr {
		sub, isObj := parseJSONObject(string(elem))
		if !isObj {
			continue
		}
		if pair, hasPair := editPair(sub); hasPair {
			pairs = append(pairs, pair)
		}
	}
	return editPreviewOf(path, pairs)
}

func addedFilePreview(path, content string, created bool) *protocol.ToolPreview {
	lines := textLines(content)
	total := int64(len(lines))
	shownCount := len(lines)
	if shownCount > writePreviewLines {
		shownCount = writePreviewLines
	}
	shown := make([]patchLine, shownCount)
	for i := 0; i < shownCount; i++ {
		shown[i] = patchLine{mark: '+', text: lines[i]}
	}
	hunk := diffHunk{
		oldStart: 1,
		newStart: 1,
		lines:    shown,
	}
	patch, _, removed, rows := renderPatch(path, []diffHunk{hunk}, true)
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindEdit,
		Edit: &protocol.ToolPreviewEdit{
			Path:    path,
			Patch:   patch,
			Added:   total,
			Removed: removed,
			Rows:    rows,
			Created: created,
		},
	}
}

func writePreview(obj jsonObject) *protocol.ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	content, _ := textField(obj, []string{"content", "Content", "CodeContent"})
	appendFlag := false
	if raw, exists := obj["Append"]; exists {
		if b, isBool := jsonBoolValue(raw); isBool && b {
			appendFlag = true
		}
	}
	if kind, hasKind := textField(obj, []string{"kind"}); hasKind && kind == "append" {
		appendFlag = true
	}
	return addedFilePreview(path, content, !appendFlag)
}

func notebookPreview(obj jsonObject) *protocol.ToolPreview {
	path, ok := editPath(obj)
	if !ok {
		return nil
	}
	if mode, hasMode := textField(obj, []string{"edit_mode"}); hasMode && mode == "delete" {
		return nil
	}
	source, ok := textField(obj, []string{"new_source"})
	if !ok {
		return nil
	}
	return addedFilePreview(path, source, false)
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

func splitExitCode(output string) (*int64, string) {
	var code *int64
	lines := rustLines(output)
	kept := make([]string, 0, len(lines))
	for _, line := range lines {
		if code == nil {
			if m := exitCodeRe.FindStringSubmatch(line); len(m) == 2 {
				if parsed, err := strconv.ParseInt(m[1], 10, 64); err == nil {
					v := parsed
					code = &v
					continue
				}
			}
		}
		kept = append(kept, line)
	}
	return code, strings.Join(kept, "\n")
}

func commandPreview(obj jsonObject, output *string, ok *bool) *protocol.ToolPreview {
	var rawCmd json.RawMessage
	for _, k := range []string{"command", "CommandLine", "cmd"} {
		if v, exists := obj[k]; exists {
			rawCmd = v
			break
		}
	}
	if len(rawCmd) == 0 {
		return nil
	}
	var command string
	if s, isStr := jsonStringValue(rawCmd); isStr {
		command = s
	} else if arr, isArr := jsonArrayValue(rawCmd); isArr {
		parts := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, isStr := jsonStringValue(item); isStr {
				parts = append(parts, s)
			}
		}
		command = strings.Join(parts, " ")
	} else {
		return nil
	}

	background := false
	if rawBg, exists := obj["run_in_background"]; exists {
		if b, isBool := jsonBoolValue(rawBg); isBool {
			background = b
		}
	}
	rawOut := ""
	if output != nil {
		rawOut = *output
	}
	var shell *string
	if background {
		if m := backgroundIDRe.FindStringSubmatch(rawOut); len(m) == 2 {
			v := m[1]
			shell = &v
		}
	}
	cwd := nonEmptyPtr(textField(obj, []string{"cwd", "workdir", "Cwd", "WorkDir"}))
	desc := nonEmptyPtr(textField(obj, []string{"description", "toolSummary"}))
	return finishCommand(command, cwd, desc, background, shell, rawOut, ok)
}

func shellPreview(obj jsonObject, output *string, ok *bool) *protocol.ToolPreview {
	shell := nonEmptyPtr(textField(obj, []string{"bash_id", "shell_id", "id"}))
	if shell == nil {
		return nil
	}
	rawOut := ""
	if output != nil {
		rawOut = *output
	}
	return finishCommand("", nil, nil, false, shell, rawOut, ok)
}

func finishCommand(command string, cwd, description *string, background bool, shell *string, raw string, ok *bool) *protocol.ToolPreview {
	stated, body := splitExitCode(raw)
	exitCode := stated
	if exitCode == nil && ok != nil && *ok && !background {
		zero := int64(0)
		exitCode = &zero
	}
	lines, hidden := TerminalLines(body, CommandOutputLines)
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindCommand,
		Command: &protocol.ToolPreviewCommand{
			Command:     command,
			Cwd:         cwd,
			Description: description,
			Background:  background,
			Shell:       shell,
			ExitCode:    exitCode,
			Output:      lines,
			HiddenLines: hidden,
		},
	}
}

// ---------------------------------------------------------------------------
// Subagents, Plans, Web, MCP
// ---------------------------------------------------------------------------

func subagentPreview(obj jsonObject) *protocol.ToolPreview {
	prompt, _ := textField(obj, []string{"prompt"})
	description := nonEmptyPtr(textField(obj, []string{"description"}))
	if prompt == "" && description == nil {
		return nil
	}
	agent := nonEmptyPtr(textField(obj, []string{"subagent_type", "agent"}))
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindSubagent,
		Subagent: &protocol.ToolPreviewSubagent{
			Description: description,
			Prompt:      prompt,
			Agent:       agent,
		},
	}
}

func planPreview(obj jsonObject, output *string, ok *bool) *protocol.ToolPreview {
	planPtr := nonEmptyPtr(textField(obj, []string{"plan"}))
	if planPtr == nil {
		return nil
	}
	outcome := protocol.PlanOutcomeWaiting
	var feedback *string
	if ok != nil {
		if *ok {
			outcome = protocol.PlanOutcomeApproved
		} else {
			outcome = protocol.PlanOutcomeKeptPlanning
			if output != nil {
				cleaned := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(*output), "Error:"))
				if cleaned != "" {
					feedback = &cleaned
				}
			}
		}
	}
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindPlan,
		Plan: &protocol.ToolPreviewPlan{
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
		v := strings.TrimRightFunc(takeRunes(t, chars), unicode.IsSpace) + "…"
		return &v
	}
	return &t
}

func webPreview(obj jsonObject, output *string, ok *bool, search bool) *protocol.ToolPreview {
	var urlPtr, queryPtr *string
	if search {
		queryPtr = nonEmptyPtr(textField(obj, []string{"query", "q", "search_term"}))
	} else {
		urlPtr = nonEmptyPtr(textField(obj, []string{"url", "Url", "uri"}))
	}
	if urlPtr == nil && queryPtr == nil {
		return nil
	}
	var excerpt *string
	if ok != nil && *ok && output != nil {
		excerpt = textExcerpt(*output, webExcerptChars)
	}
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindWeb,
		Web: &protocol.ToolPreviewWeb{
			Url:     urlPtr,
			Query:   queryPtr,
			Excerpt: excerpt,
		},
	}
}

func mcpPreview(name string, obj jsonObject) *protocol.ToolPreview {
	rest, ok := strings.CutPrefix(name, "mcp__")
	if !ok {
		return nil
	}
	server, tool, ok := strings.Cut(rest, "__")
	if !ok || server == "" || tool == "" {
		return nil
	}
	return &protocol.ToolPreview{
		Kind: protocol.ToolPreviewKindMcp,
		Mcp: &protocol.ToolPreviewMcp{
			Server: server,
			Tool:   tool,
			Fields: inputFields(obj),
		},
	}
}

// ---------------------------------------------------------------------------
// Terminal text
// ---------------------------------------------------------------------------

type termStyle struct {
	hasColor bool
	color    protocol.TerminalColor
	bold     bool
	dim      bool
}

var baseTermColors = [8]protocol.TerminalColor{
	protocol.TerminalColorBlack,
	protocol.TerminalColorRed,
	protocol.TerminalColorGreen,
	protocol.TerminalColorYellow,
	protocol.TerminalColorBlue,
	protocol.TerminalColorMagenta,
	protocol.TerminalColorCyan,
	protocol.TerminalColorWhite,
}

var brightTermColors = [8]protocol.TerminalColor{
	protocol.TerminalColorBrightBlack,
	protocol.TerminalColorBrightRed,
	protocol.TerminalColorBrightGreen,
	protocol.TerminalColorBrightYellow,
	protocol.TerminalColorBrightBlue,
	protocol.TerminalColorBrightMagenta,
	protocol.TerminalColorBrightCyan,
	protocol.TerminalColorBrightWhite,
}

func termPalette(n uint16) (protocol.TerminalColor, bool) {
	if n <= 7 {
		return baseTermColors[n], true
	}
	if n <= 15 {
		return brightTermColors[n-8], true
	}
	return "", false
}

func applySGR(style *termStyle, params string) {
	var codes []uint16
	if params == "" {
		codes = []uint16{0}
	} else {
		start := 0
		for i := 0; i <= len(params); i++ {
			if i == len(params) || params[i] == ';' || params[i] == ':' {
				seg := params[start:i]
				if v, err := strconv.ParseUint(seg, 10, 16); err == nil {
					codes = append(codes, uint16(v))
				} else {
					codes = append(codes, 0)
				}
				start = i + 1
			}
		}
	}
	for i := 0; i < len(codes); i++ {
		c := codes[i]
		switch {
		case c == 0:
			*style = termStyle{}
		case c == 1:
			style.bold = true
		case c == 2:
			style.dim = true
		case c == 22:
			style.bold = false
			style.dim = false
		case c >= 30 && c <= 37:
			style.hasColor = true
			style.color = baseTermColors[c-30]
		case c >= 90 && c <= 97:
			style.hasColor = true
			style.color = brightTermColors[c-90]
		case c == 39:
			style.hasColor = false
			style.color = ""
		case c == 38:
			if i+1 < len(codes) {
				switch codes[i+1] {
				case 5:
					if i+2 < len(codes) {
						if col, ok := termPalette(codes[i+2]); ok {
							style.hasColor = true
							style.color = col
						} else {
							style.hasColor = false
							style.color = ""
						}
					} else {
						style.hasColor = false
						style.color = ""
					}
					i += 2
				case 2:
					style.hasColor = false
					style.color = ""
					i += 4
				}
			}
		case c == 48:
			if i+1 < len(codes) {
				switch codes[i+1] {
				case 5:
					i += 2
				case 2:
					i += 4
				}
			}
		}
	}
}

type termLineBuilder struct {
	spans []protocol.TerminalSpan
}

func (lb *termLineBuilder) push(text string, style termStyle) {
	if text == "" {
		return
	}
	if n := len(lb.spans); n > 0 {
		last := &lb.spans[n-1]
		sameColor := (!style.hasColor && last.Color == nil) || (style.hasColor && last.Color != nil && *last.Color == style.color)
		if sameColor && last.Bold == style.bold && last.Dim == style.dim {
			last.Text += text
			return
		}
	}
	var col *protocol.TerminalColor
	if style.hasColor {
		c := style.color
		col = &c
	}
	lb.spans = append(lb.spans, protocol.TerminalSpan{
		Text:  text,
		Color: col,
		Bold:  style.bold,
		Dim:   style.dim,
	})
}

// TerminalLines parses raw command output into styled lines: SGR colours and weights are read,
// other escape sequences dropped, and a bare \r starts its line over (progress bars).
// Keeps the last keep lines and returns how many earlier ones were hidden.
func TerminalLines(raw string, keep int) ([]protocol.TerminalLine, int64) {
	lines := make([]protocol.TerminalLine, 0)
	var line termLineBuilder
	var style termStyle
	var text strings.Builder
	runes := []rune(raw)
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		switch {
		case c == '\x1b':
			line.push(text.String(), style)
			text.Reset()
			if i+1 < len(runes) {
				i++
				next := runes[i]
				if next == '[' {
					var params strings.Builder
					var fin rune
					for i+1 < len(runes) {
						i++
						p := runes[i]
						if p >= 0x40 && p <= 0x7e {
							fin = p
							break
						}
						params.WriteRune(p)
					}
					if fin == 'm' {
						applySGR(&style, params.String())
					}
				} else if next == ']' {
					for i+1 < len(runes) {
						i++
						p := runes[i]
						if p == '\x07' {
							break
						}
						if p == '\x1b' && i+1 < len(runes) && runes[i+1] == '\\' {
							i++
							break
						}
					}
				}
			}
		case c == '\n':
			line.push(text.String(), style)
			text.Reset()
			spans := line.spans
			if spans == nil {
				spans = []protocol.TerminalSpan{}
			}
			lines = append(lines, protocol.TerminalLine{Spans: spans})
			line.spans = nil
		case c == '\r':
			if !(i+1 < len(runes) && runes[i+1] == '\n') {
				text.Reset()
				line.spans = nil
			}
		case c == '\t':
			text.WriteString("    ")
		case unicode.IsControl(c):
			// drop other control characters
		default:
			text.WriteRune(c)
		}
	}
	line.push(text.String(), style)
	if len(line.spans) > 0 {
		lines = append(lines, protocol.TerminalLine{Spans: line.spans})
	}
	for len(lines) > 0 {
		last := lines[len(lines)-1]
		allBlank := true
		for _, sp := range last.Spans {
			if strings.TrimSpace(sp.Text) != "" {
				allBlank = false
				break
			}
		}
		if !allBlank {
			break
		}
		lines = lines[:len(lines)-1]
	}
	paintPlainDiff(lines)
	hidden := 0
	if len(lines) > keep {
		hidden = len(lines) - keep
	}
	kept := make([]protocol.TerminalLine, len(lines)-hidden)
	copy(kept, lines[hidden:])
	return kept, int64(hidden)
}

func termLinePlainText(l protocol.TerminalLine) string {
	var b strings.Builder
	for _, s := range l.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

func paintPlainDiff(lines []protocol.TerminalLine) {
	for _, l := range lines {
		for _, s := range l.Spans {
			if s.Color != nil {
				return
			}
		}
	}
	start := -1
	for i, l := range lines {
		t := termLinePlainText(l)
		if strings.HasPrefix(t, "diff --git ") || strings.HasPrefix(t, "@@ ") {
			start = i
			break
		}
	}
	if start < 0 {
		return
	}
	for i := start; i < len(lines); i++ {
		t := termLinePlainText(lines[i])
		var col *protocol.TerminalColor
		bold := false
		switch {
		case strings.HasPrefix(t, "diff --git ") || strings.HasPrefix(t, "index ") || strings.HasPrefix(t, "--- ") || strings.HasPrefix(t, "+++ "):
			bold = true
		case strings.HasPrefix(t, "@@"):
			c := protocol.TerminalColorCyan
			col = &c
		case strings.HasPrefix(t, "+"):
			c := protocol.TerminalColorGreen
			col = &c
		case strings.HasPrefix(t, "-"):
			c := protocol.TerminalColorRed
			col = &c
		default:
			continue
		}
		lines[i].Spans = []protocol.TerminalSpan{{
			Text:  t,
			Color: col,
			Bold:  bold,
			Dim:   false,
		}}
	}
}
