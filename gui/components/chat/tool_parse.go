package chat

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

type toolEditPair struct {
	Target             string `json:"Target"`
	Replacement        string `json:"Replacement"`
	TargetContent      string `json:"TargetContent"`
	ReplacementContent string `json:"ReplacementContent"`
	OldString          string `json:"old_string"`
	NewString          string `json:"new_string"`
}

type toolInputPayload struct {
	Namespace          string         `json:"namespace"`
	Tool               string         `json:"tool"`
	Kind               string         `json:"kind"`
	Command            string         `json:"command"`
	CommandLine        string         `json:"CommandLine"`
	Cmd                string         `json:"cmd"`
	Cwd                string         `json:"cwd"`
	WorkDir            string         `json:"workdir"`
	WorkDirCap         string         `json:"WorkDir"`
	Path               string         `json:"path"`
	PathCap            string         `json:"Path"`
	FilePath           string         `json:"file_path"`
	FilePathCamel      string         `json:"filePath"`
	TargetFile         string         `json:"TargetFile"`
	AbsolutePath       string         `json:"AbsolutePath"`
	AbsolutePathSnake  string         `json:"absolute_path"`
	Directory          string         `json:"directory"`
	DirectoryPath      string         `json:"DirectoryPath"`
	SearchPath         string         `json:"SearchPath"`
	SearchDirectory    string         `json:"SearchDirectory"`
	StartLine          int            `json:"StartLine"`
	StartLineSnake     int            `json:"start_line"`
	Offset             int            `json:"offset"`
	EndLine            int            `json:"EndLine"`
	EndLineSnake       int            `json:"end_line"`
	Limit              int            `json:"limit"`
	Pattern            string         `json:"pattern"`
	PatternCap         string         `json:"Pattern"`
	Query              string         `json:"query"`
	QueryCap           string         `json:"Query"`
	Glob               string         `json:"glob"`
	Include            string         `json:"include"`
	URL                string         `json:"url"`
	URLCap             string         `json:"Url"`
	Domain             string         `json:"domain"`
	OldString          string         `json:"old_string"`
	NewString          string         `json:"new_string"`
	OldText            string         `json:"oldText"`
	NewText            string         `json:"newText"`
	Target             string         `json:"Target"`
	Replacement        string         `json:"Replacement"`
	TargetContent      string         `json:"TargetContent"`
	ReplacementContent string         `json:"ReplacementContent"`
	Content            string         `json:"content"`
	ContentCap         string         `json:"Content"`
	CodeContent        string         `json:"CodeContent"`
	Edits              []toolEditPair `json:"Edits"`
	EditsLower         []toolEditPair `json:"edits"`
	ReplacementChunks  []toolEditPair `json:"ReplacementChunks"`
	Description        string         `json:"description"`
	ToolSummary        string         `json:"toolSummary"`
	Agent              string         `json:"agent"`
	Subagent           string         `json:"subagent"`
	Role               string         `json:"Role"`
	RoleLower          string         `json:"role"`
	Model              string         `json:"Model"`
	ModelLower         string         `json:"model"`
	TypeName           string         `json:"TypeName"`
	Prompt             string         `json:"prompt"`
	PromptCap          string         `json:"Prompt"`
	Steps              []TodoItem     `json:"steps"`
	Todos              []TodoItem     `json:"todos"`
}

var (
	reExitCodeLine = regexp.MustCompile(`(?i)(?:exit\s+code|exited\s+with\s+code)\s*[:=]?\s*(-?\d+)`)
	reMarkdownLink = regexp.MustCompile(`\[([^\]]+)\]\((https?://[^)\s]+)\)`)
	reBareHTTPURL  = regexp.MustCompile(`https?://[^\s)\]>,"']+`)
	reGrepMatchRow = regexp.MustCompile(`^([^:\s][^:]*?):(\d+):(.*)$`)
	reSystemRemind = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>\s*`)
)

type toolPreviewCacheKey struct {
	seq         int64
	rev         int64
	tool        string
	inLen       int
	outLen      int
	okState     int8
	textLen     int
	hasAct      bool
	fingerprint uint64
}

var (
	toolPreviewCacheMu sync.Mutex
	toolPreviewCache   = make(map[toolPreviewCacheKey]ToolPreviewData)
)

// SplitPrefixedFileToolTitle parses ACP-style titles like `File foo/bar.go`, `Read foo.go`, `Edit foo.go`.
func SplitPrefixedFileToolTitle(title string) (op string, path string) {
	t := strings.TrimSpace(title)
	idx := strings.IndexByte(t, ' ')
	if idx <= 0 {
		return "", ""
	}
	head := strings.ToLower(strings.TrimSuffix(t[:idx], ":"))
	rest := strings.Trim(strings.TrimSpace(t[idx+1:]), "`\"'")
	if rest == "" || strings.ContainsAny(rest, "\n\r\t") {
		return "", ""
	}
	switch head {
	case "read", "view", "读", "读取":
		op = "read"
	case "write", "create", "写", "写入", "新建":
		op = "write"
	case "edit", "update", "modify", "patch", "改", "修改":
		op = "edit"
	case "delete", "remove", "unlink", "rm", "删", "删除":
		op = "delete"
	case "file":
		op = "file"
	default:
		return "", ""
	}
	if !looksLikeFilePath(rest) {
		return "", ""
	}
	return op, rest
}

func looksLikeFilePath(s string) bool {
	if strings.Contains(s, "/") || strings.Contains(s, "\\") {
		return !strings.Contains(s, "://") || strings.HasPrefix(s, "file://")
	}
	if dot := strings.LastIndexByte(s, '.'); dot > 0 && dot < len(s)-1 && !strings.ContainsAny(s, " ") {
		return true
	}
	switch strings.ToLower(s) {
	case "makefile", "dockerfile", "justfile", "license", "readme":
		return true
	}
	return false
}

// InferFileToolOpAndPath classifies file operations into `"read"` | `"write"` | `"edit"` | `"delete"` with a clean path.
func InferFileToolOpAndPath(toolName, actionText, rawKind, explicitPath, outText string) (op string, cleanPath string) {
	cleanPath = strings.TrimSpace(explicitPath)
	lowName := strings.ToLower(strings.TrimSpace(toolName))
	lowKind := strings.ToLower(strings.TrimSpace(rawKind))

	titleOp, titlePath := SplitPrefixedFileToolTitle(toolName)
	if titleOp == "" && actionText != "" {
		titleOp, titlePath = SplitPrefixedFileToolTitle(actionText)
	}
	if cleanPath == "" && titlePath != "" {
		cleanPath = titlePath
	}
	if cleanPath != "" {
		if _, stripped := SplitPrefixedFileToolTitle(cleanPath); stripped != "" {
			cleanPath = stripped
		}
	}

	switch lowKind {
	case "read":
		return "read", cleanPath
	case "write", "create":
		return "write", cleanPath
	case "delete", "remove":
		return "delete", cleanPath
	case "edit", "append", "move":
		if titleOp == "write" {
			return "write", cleanPath
		}
		if titleOp == "delete" {
			return "delete", cleanPath
		}
		return "edit", cleanPath
	}

	switch {
	case lowName == "delete" || lowName == "remove" || lowName == "unlink" ||
		strings.Contains(lowName, "delete_file") || strings.Contains(lowName, "remove_file") || titleOp == "delete":
		return "delete", cleanPath
	case lowName == "write" || strings.Contains(lowName, "write_file") || strings.Contains(lowName, "write_to_file") ||
		strings.Contains(lowName, "create_file") || titleOp == "write":
		return "write", cleanPath
	case lowName == "read" || strings.Contains(lowName, "read_file") || strings.Contains(lowName, "view_file") ||
		strings.Contains(lowName, "view_code") || titleOp == "read":
		return "read", cleanPath
	case lowName == "edit" || lowName == "multiedit" || lowName == "apply_patch" || lowName == "filechange" ||
		strings.Contains(lowName, "edit_file") || strings.Contains(lowName, "replace_file") ||
		strings.Contains(lowName, "patch") || titleOp == "edit":
		return "edit", cleanPath
	case titleOp == "file":
		lowOut := strings.ToLower(strings.TrimSpace(outText))
		switch {
		case strings.Contains(lowOut, "deleted") || strings.Contains(lowOut, "removed"):
			return "delete", cleanPath
		case strings.HasPrefix(lowOut, "created file") || strings.Contains(lowOut, "file created"):
			return "write", cleanPath
		case strings.HasPrefix(lowOut, "showing lines "):
			return "read", cleanPath
		default:
			return "edit", cleanPath
		}
	}
	return "", cleanPath
}

// DeduplicateToolHeadline strips redundant leading verb prefixes from a tool headline.
func DeduplicateToolHeadline(verb, headline string) string {
	v := strings.TrimSpace(verb)
	h := strings.TrimSpace(headline)
	if h == "" {
		return ""
	}
	if v != "" {
		if strings.EqualFold(v, h) {
			return ""
		}
		if len(h) > len(v)+1 && strings.EqualFold(h[:len(v)], v) && h[len(v)] == ' ' {
			return strings.TrimSpace(h[len(v)+1:])
		}
	}
	return h
}

func hashToolPayload(in ToolStepInput) uint64 {
	h := fnv.New64a()
	for _, s := range []string{in.Tool, in.Input, in.Output, in.Text, in.Action, in.ActionText} {
		_, _ = h.Write([]byte(s))
		_, _ = h.Write([]byte{0})
	}
	return h.Sum64()
}

// BuildToolPreview classifies a tool-call step into a rich parameter-aware ToolPreviewData.
func BuildToolPreview(in ToolStepInput) ToolPreviewData {
	toolName := strings.TrimSpace(in.Tool)
	if toolName == "" {
		toolName = "tool"
	}
	rawInput := strings.TrimSpace(in.Input)
	outText := in.Output
	var okState int8 = -1
	if in.Ok != nil {
		if *in.Ok {
			okState = 1
		} else {
			okState = 0
		}
	}
	cacheKey := toolPreviewCacheKey{
		seq:         in.Seq,
		rev:         in.Revision,
		tool:        toolName,
		inLen:       len(rawInput),
		outLen:      len(outText),
		okState:     okState,
		textLen:     len(in.Text),
		hasAct:      in.Action != "",
		fingerprint: hashToolPayload(in),
	}
	if in.Seq > 0 {
		toolPreviewCacheMu.Lock()
		if cached, ok := toolPreviewCache[cacheKey]; ok {
			toolPreviewCacheMu.Unlock()
			return cached
		}
		toolPreviewCacheMu.Unlock()
	}

	low := strings.ToLower(toolName)
	var payload toolInputPayload
	if rawInput != "" {
		_ = json.Unmarshal([]byte(rawInput), &payload)
	}
	outLines := 0
	if strings.TrimSpace(outText) != "" {
		outLines = strings.Count(strings.TrimRight(outText, "\n"), "\n") + 1
	}
	failed := in.Ok != nil && !*in.Ok
	meta := in.Meta
	desc := firstNonEmpty(payload.ToolSummary, payload.Description)
	if meta != nil && meta.Summary != "" {
		desc = meta.Summary
	}
	pv := ToolPreviewData{
		Kind:        ToolPreviewOther,
		ToolName:    toolName,
		Title:       toolName,
		Description: desc,
		Output:      outText,
		OutputLines: outLines,
		Failed:      failed,
	}
	if in.ActionText != "" {
		pv.Title = in.ActionText
	}
	fp := firstNonEmpty(payload.FilePath, payload.FilePathCamel, payload.AbsolutePath, payload.AbsolutePathSnake, payload.Path, payload.PathCap, payload.TargetFile)
	fileOp, cleanFP := InferFileToolOpAndPath(toolName, in.ActionText, payload.Kind, fp, outText)
	if cleanFP != "" {
		fp = cleanFP
	}
	if meta != nil {
		if meta.FilePath != "" {
			fp = meta.FilePath
		}
		if meta.FileOp != "" {
			fileOp = string(meta.FileOp)
		}
	}
	cmd := firstNonEmpty(payload.Command, payload.CommandLine, payload.Cmd)
	cwd := firstNonEmpty(payload.Cwd, payload.WorkDir, payload.WorkDirCap)
	if meta != nil {
		if meta.Command != "" {
			cmd = meta.Command
		}
		if meta.Cwd != "" {
			cwd = meta.Cwd
		}
	}
	oldStr := firstNonEmpty(payload.OldString, payload.OldText, payload.Target, payload.TargetContent)
	newStr := firstNonEmpty(payload.NewString, payload.NewText, payload.Replacement, payload.ReplacementContent)
	writeContent := firstNonEmpty(payload.Content, payload.ContentCap, payload.CodeContent)
	edits := payload.Edits
	if len(edits) == 0 {
		edits = payload.EditsLower
	}
	if len(edits) == 0 {
		edits = payload.ReplacementChunks
	}
	rawTodos := payload.Steps
	if len(rawTodos) == 0 {
		rawTodos = payload.Todos
	}

	control := controlTool(low, &payload)
	switch {
	case control != "":
		pv.Kind = ToolPreviewControl
		pv.ToolName = control
		pv.Title, pv.Description = "", ""
	case isTodoToolCall(low, rawTodos):
		populateTodoPreview(&pv, toolName, rawTodos)
	case (meta != nil && meta.Kind == sessionmodel.ToolMetaSubagent) || in.ThreadID != "" || strings.Contains(low, "subagent") || low == "task" || low == "agent":
		populateSubagentPreview(&pv, &payload, meta)
	case (meta != nil && meta.Kind == sessionmodel.ToolMetaCommand) || in.Action == "run_command" || low == "bash" || low == "run_command" || low == "shell" || low == "exec" || strings.Contains(low, "command") || (cmd != "" && fileOp == ""):
		populateBashPreview(&pv, cmd, cwd, in.Text, outText, failed, meta)
	case fileOp == "write" || fileOp == "edit" || fileOp == "delete" || (in.Action == "edit_file" && fileOp != "read"):
		populateEditPreview(&pv, fp, fileOp, oldStr, newStr, writeContent, rawInput, edits, in.Ok == nil, meta)
	case fileOp == "read" || in.Action == "read_file":
		populateReadPreview(&pv, fp, &payload, meta)
	case (meta != nil && meta.Kind == sessionmodel.ToolMetaWeb) || in.Action == "web" || strings.Contains(low, "web") || strings.Contains(low, "fetch"):
		populateWebPreview(&pv, &payload, in.Text, outText, meta)
	case (meta != nil && meta.Kind == sessionmodel.ToolMetaSearch) || in.Action == "search" || low == "grep" || low == "glob" || low == "rg" || low == "ripgrep" || low == "list_dir" || strings.Contains(low, "search") || strings.Contains(low, "find"):
		populateSearchPreview(&pv, &payload, in.Text, outText, meta)
	case (meta != nil && meta.Kind == sessionmodel.ToolMetaMcp) || in.Action == "mcp" || strings.HasPrefix(low, "mcp_") || strings.Contains(low, "mcp"):
		populateMCPPreview(&pv, toolName, in.Server, rawInput)
	default:
		populateOtherPreview(&pv, toolName, rawInput)
	}

	if in.Seq > 0 {
		toolPreviewCacheMu.Lock()
		if len(toolPreviewCache) > 512 {
			clear(toolPreviewCache)
		}
		toolPreviewCache[cacheKey] = pv
		toolPreviewCacheMu.Unlock()
	}
	return pv
}

func isTodoToolCall(low string, rawTodos []TodoItem) bool {
	if len(rawTodos) > 0 && (strings.Contains(low, "update_steps") || strings.Contains(low, "todo") || strings.Contains(low, "plan")) {
		return true
	}
	return strings.Contains(low, "update_steps") || strings.Contains(low, "todowrite") || strings.Contains(low, "todo_write") || strings.Contains(low, "plan_mode") || strings.Contains(low, "create_plan") || low == "plan" || low == "todo"
}

func populateTodoPreview(pv *ToolPreviewData, toolName string, rawTodos []TodoItem) {
	pv.Kind = ToolPreviewTodo
	pv.TodoItems = append([]TodoItem(nil), rawTodos...)
	pv.TodoTotal = len(rawTodos)
	for _, it := range rawTodos {
		switch strings.ToLower(strings.TrimSpace(it.Status)) {
		case "done", "completed":
			pv.TodoDone++
		case "in_progress", "working", "running":
			if pv.TodoActiveTitle == "" {
				pv.TodoActiveTitle = it.Title
			}
		}
	}
	switch {
	case pv.TodoActiveTitle != "":
		pv.Title = pv.TodoActiveTitle
	case pv.Description != "":
		pv.Title = pv.Description
	case len(rawTodos) == 0 && strings.EqualFold(pv.Title, toolName):
		pv.Title = ""
	}
}

func populateSubagentPreview(pv *ToolPreviewData, payload *toolInputPayload, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewSubagent
	pv.SubagentRole = firstNonEmpty(payload.Role, payload.RoleLower, payload.Agent, payload.Subagent, payload.TypeName)
	pv.SubagentModel = firstNonEmpty(payload.Model, payload.ModelLower)
	if meta != nil {
		if meta.SubagentRole != "" {
			pv.SubagentRole = meta.SubagentRole
		}
		if meta.SubagentModel != "" {
			pv.SubagentModel = meta.SubagentModel
		}
	}
	pv.SubagentPrompt = firstNonEmpty(payload.Prompt, payload.PromptCap)
	if payload.Description != "" {
		pv.Title = payload.Description
	} else if pv.SubagentRole != "" {
		pv.Title = pv.SubagentRole
	}
	pv.Subtitle = pv.SubagentRole
}

func populateBashPreview(pv *ToolPreviewData, cmd, cwd, fallbackText, outText string, failed bool, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewBash
	pv.Command = firstNonEmpty(cmd, fallbackText)
	pv.Cwd = cwd
	if meta != nil && meta.ExitCode != nil {
		code := *meta.ExitCode
		pv.ExitCode = &code
	} else {
		pv.ExitCode = parseExitCodeFromOutput(outText, failed)
	}
	if pv.Description != "" {
		pv.Title = pv.Description
	} else {
		pv.Title = TruncateRunes(pv.Command, 64)
	}
}

func populateEditPreview(pv *ToolPreviewData, fp, fileOp, oldStr, newStr, writeContent, rawInput string, edits []toolEditPair, streaming bool, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewEdit
	pv.FilePath = fp
	pv.Language = inferCodeLangFromPath(fp)
	if fp != "" {
		pv.Title = fp
	}
	if streaming {
		pv.StreamingBytes = max(len(writeContent), max(len(newStr), len(rawInput)))
	}
	switch {
	case fileOp == "delete":
		pv.IsDelete = true
		if oldStr != "" {
			pv.Removed = strings.Count(strings.TrimRight(oldStr, "\n"), "\n") + 1
		}
	case len(edits) > 0:
		var allLines []widgets.DiffLine
		for idx, ed := range edits {
			o := firstNonEmpty(ed.OldString, ed.Target, ed.TargetContent)
			n := firstNonEmpty(ed.NewString, ed.Replacement, ed.ReplacementContent)
			if idx > 0 {
				allLines = append(allLines, widgets.DiffLine{Kind: widgets.DiffHunkHeader, Text: fmt.Sprintf("── #%d ──", idx+1)})
			}
			hunk := widgets.ComputeLineDiff(o, n)
			for _, dl := range hunk {
				if dl.Kind == widgets.DiffAdded {
					pv.Added++
				} else if dl.Kind == widgets.DiffRemoved {
					pv.Removed++
				}
			}
			allLines = append(allLines, hunk...)
		}
		pv.DiffLines = allLines
		if len(edits) == 1 {
			pv.OldText = firstNonEmpty(edits[0].OldString, edits[0].Target, edits[0].TargetContent)
			pv.NewText = firstNonEmpty(edits[0].NewString, edits[0].Replacement, edits[0].ReplacementContent)
		}
	case oldStr != "" || newStr != "":
		pv.OldText = oldStr
		pv.NewText = newStr
		pv.DiffLines = widgets.ComputeLineDiff(oldStr, newStr)
		for _, dl := range pv.DiffLines {
			if dl.Kind == widgets.DiffAdded {
				pv.Added++
			} else if dl.Kind == widgets.DiffRemoved {
				pv.Removed++
			}
		}
	case writeContent != "" || fileOp == "write":
		pv.IsWrite = true
		pv.WriteContent = writeContent
		pv.NewText = writeContent
		if writeContent != "" {
			pv.Added = strings.Count(strings.TrimRight(writeContent, "\n"), "\n") + 1
		}
	}
	if meta != nil && pv.Added == 0 && pv.Removed == 0 {
		if meta.Additions != nil && *meta.Additions > 0 {
			pv.Added = *meta.Additions
		}
		if meta.Deletions != nil && *meta.Deletions > 0 {
			pv.Removed = *meta.Deletions
		}
	}
}

func populateReadPreview(pv *ToolPreviewData, fp string, payload *toolInputPayload, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewRead
	pv.FilePath = fp
	pv.Language = inferCodeLangFromPath(fp)
	if fp != "" {
		pv.Title = fp
	}
	startLine := firstPositive(payload.StartLine, payload.StartLineSnake, payload.Offset)
	endLine := firstPositive(payload.EndLine, payload.EndLineSnake)
	if endLine == 0 && payload.Limit > 0 {
		base := max(1, startLine)
		endLine = base + payload.Limit - 1
	}
	if meta != nil {
		if meta.StartLine != nil && *meta.StartLine > 0 {
			startLine = *meta.StartLine
		}
		if meta.EndLine != nil && *meta.EndLine > 0 {
			endLine = *meta.EndLine
		}
	}
	pv.StartLine = startLine
	pv.EndLine = endLine
	switch {
	case startLine > 0 && endLine > startLine:
		pv.LineRange = fmt.Sprintf("L%d–%d", startLine, endLine)
	case startLine > 0:
		pv.LineRange = fmt.Sprintf("L%d", startLine)
	case endLine > 0:
		pv.LineRange = fmt.Sprintf("L1–%d", endLine)
	}
}

func populateWebPreview(pv *ToolPreviewData, payload *toolInputPayload, fallbackText, outText string, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewWeb
	pv.WebURL = firstNonEmpty(payload.URL, payload.URLCap)
	pv.WebDomain = firstNonEmpty(payload.Domain, extractURLDomain(pv.WebURL))
	if meta != nil {
		if meta.URL != "" {
			pv.WebURL = meta.URL
		}
		if meta.Domain != "" {
			pv.WebDomain = meta.Domain
		}
	}
	pv.Subtitle = firstNonEmpty(payload.Query, payload.QueryCap, pv.WebURL, fallbackText)
	if meta != nil && meta.Query != "" {
		pv.Subtitle = meta.Query
	}
	if pv.Subtitle != "" {
		pv.Title = pv.Subtitle
	}
	pv.WebSources = parseWebSourcesFromOutput(outText, pv.WebURL)
}

func populateSearchPreview(pv *ToolPreviewData, payload *toolInputPayload, fallbackText, outText string, meta *sessionmodel.ToolMeta) {
	pv.Kind = ToolPreviewSearch
	pv.Subtitle = firstNonEmpty(payload.Pattern, payload.PatternCap, payload.Query, payload.QueryCap, fallbackText)
	pv.SearchDir = firstNonEmpty(payload.SearchPath, payload.SearchDirectory, payload.Directory, payload.DirectoryPath, payload.Path, payload.PathCap)
	if meta != nil {
		if meta.Query != "" {
			pv.Subtitle = meta.Query
		}
		if meta.Directory != "" {
			pv.SearchDir = meta.Directory
		}
	}
	pv.SearchGlob = firstNonEmpty(payload.Glob, payload.Include)
	if pv.Subtitle != "" {
		pv.Title = pv.Subtitle
	}
	pv.SearchGroups, pv.SearchMatchCount = parseSearchMatchGroups(outText, 12, 4)
}

func populateMCPPreview(pv *ToolPreviewData, toolName, server, rawInput string) {
	pv.Kind = ToolPreviewMCP
	if server != "" {
		pv.Subtitle = server
	}
	pv.Params = parseStructuredToolParams(rawInput)
	if pv.Title == toolName && len(pv.Params) > 0 && !pv.Params[0].Long {
		pv.Title = fmt.Sprintf("%s=%s", pv.Params[0].Key, TruncateRunes(pv.Params[0].Value, 40))
	}
}

func populateOtherPreview(pv *ToolPreviewData, toolName, rawInput string) {
	pv.Params = parseStructuredToolParams(rawInput)
	if pv.Title == toolName && len(pv.Params) > 0 && !pv.Params[0].Long {
		pv.Title = fmt.Sprintf("%s: %s", pv.Params[0].Key, TruncateRunes(pv.Params[0].Value, 48))
	}
}

// ToolOperationVerb returns the short verb for a tool call (`读`/`改`/`写`/`删`/`搜`/`联网`/`计划`).
func ToolOperationVerb(actionText string, pv ToolPreviewData, zh bool) string {
	switch pv.Kind {
	case ToolPreviewControl:
		return controlSummary(pv.ToolName, zh)
	case ToolPreviewBash:
		if pv.Description != "" {
			return design.PickLocale(zh, "执行", "Run")
		}
		return ""
	case ToolPreviewRead:
		return design.PickLocale(zh, "读", "Read")
	case ToolPreviewEdit:
		if pv.IsDelete {
			return design.PickLocale(zh, "删", "Delete")
		}
		if pv.IsWrite || (pv.OldText == "" && pv.NewText != "" && len(pv.DiffLines) == 0) {
			return design.PickLocale(zh, "写", "Write")
		}
		return design.PickLocale(zh, "改", "Edit")
	case ToolPreviewSearch:
		return design.PickLocale(zh, "搜", "Search")
	case ToolPreviewWeb:
		return design.PickLocale(zh, "联网", "Web")
	case ToolPreviewTodo:
		return design.PickLocale(zh, "计划", "Plan")
	case ToolPreviewMCP:
		if pv.Subtitle != "" {
			return pv.Subtitle + " · " + pv.ToolName
		}
		return pv.ToolName
	case ToolPreviewSubagent:
		return design.PickLocale(zh, "子代理", "Subagent")
	default:
		if actionText != "" {
			return actionText
		}
		return pv.ToolName
	}
}

// FormatToolNaturalSummary formats a single-line verb + target path/summary for collapsed tool rows.
func FormatToolNaturalSummary(actionText string, pv ToolPreviewData, zh bool) (string, string) {
	verb := ToolOperationVerb(actionText, pv, zh)
	switch pv.Kind {
	case ToolPreviewRead, ToolPreviewEdit:
		base := pv.Title
		if pv.FilePath != "" {
			base = MiddleTruncatePath(pv.FilePath, 56)
		}
		return verb, DeduplicateToolHeadline(verb, base)
	case ToolPreviewSearch:
		head := TruncateRunes(pv.Title, 44)
		if pv.SearchDir != "" {
			head = fmt.Sprintf("%s (%s)", head, filepath.Base(pv.SearchDir))
		}
		return design.PickLocale(zh, "搜索", "Search"), head
	case ToolPreviewBash:
		if pv.Description != "" {
			return verb, DeduplicateToolHeadline(verb, TruncateRunes(pv.Description, 60))
		}
		cmd := strings.TrimSpace(pv.Command)
		low := strings.ToLower(cmd)
		if strings.HasPrefix(low, "go test") || strings.HasPrefix(low, "pytest") || strings.HasPrefix(low, "npm test") || strings.HasPrefix(low, "just check") {
			return design.PickLocale(zh, "运行测试", "Test"), TruncateRunes(cmd, 56)
		}
		if strings.HasPrefix(low, "git ") {
			return design.PickLocale(zh, "执行 Git", "Git"), TruncateRunes(cmd, 56)
		}
		return "", "$ " + TruncateRunes(cmd, 64)
	case ToolPreviewMCP, ToolPreviewOther:
		head := pv.Title
		if strings.HasPrefix(strings.TrimSpace(head), "{") {
			if len(pv.Params) > 0 {
				head = fmt.Sprintf("%s=%s", pv.Params[0].Key, TruncateRunes(pv.Params[0].Value, 36))
			} else {
				head = pv.ToolName
			}
		}
		return verb, DeduplicateToolHeadline(verb, TruncateRunes(head, 56))
	default:
		return verb, DeduplicateToolHeadline(verb, TruncateRunes(pv.Title, 64))
	}
}

// CleanReadOutput strips common line-number prefixes and header notices from read_file outputs.
func CleanReadOutput(raw string, startLine int) (code string, effectiveStart int) {
	effectiveStart = max(1, startLine)
	cleaned := reSystemRemind.ReplaceAllString(raw, "")
	trimmed := strings.TrimRight(cleaned, "\n")
	if trimmed == "" {
		return "", effectiveStart
	}
	lines := strings.Split(trimmed, "\n")
	startIdx := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "Showing lines ") {
		startIdx = 1
	}
	out := make([]string, 0, len(lines)-startIdx)
	firstParsed := false
	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		trimmedLeft := strings.TrimLeft(line, " ")
		digits := 0
		for digits < len(trimmedLeft) && trimmedLeft[digits] >= '0' && trimmedLeft[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits < len(trimmedLeft) {
			rest := trimmedLeft[digits:]
			var stripped string
			matched := false
			if after, ok := strings.CutPrefix(rest, ": "); ok {
				stripped, matched = after, true
			} else if rest == ":" {
				stripped, matched = "", true
			} else if after, ok := strings.CutPrefix(rest, "→"); ok {
				stripped, matched = after, true
			}
			if matched {
				if !firstParsed {
					if n, err := strconv.Atoi(trimmedLeft[:digits]); err == nil && n > 0 {
						effectiveStart = n
					}
					firstParsed = true
				}
				out = append(out, stripped)
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), effectiveStart
}

// ShouldRenderPreviewFailureOutput reports whether a failed rich tool preview should surface raw error output.
func ShouldRenderPreviewFailureOutput(failed, hasRichPreview bool, rawOutput string) bool {
	return failed && hasRichPreview && strings.TrimSpace(rawOutput) != ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstPositive(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func parseExitCodeFromOutput(output string, failed bool) *int {
	if m := reExitCodeLine.FindStringSubmatch(output); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil {
			if failed && code == 0 {
				c := 1
				return &c
			}
			return &code
		}
	}
	if failed {
		c := 1
		return &c
	}
	return nil
}

func inferCodeLangFromPath(fp string) string {
	switch strings.ToLower(filepath.Base(fp)) {
	case "dockerfile":
		return "dockerfile"
	case "makefile", "gnumakefile":
		return "makefile"
	case "justfile":
		return "bash"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fp), "."))
	switch ext {
	case "rs":
		return "rust"
	case "ts", "mts", "cts":
		return "typescript"
	case "js", "mjs", "cjs":
		return "javascript"
	case "py":
		return "python"
	case "sh", "zsh":
		return "bash"
	case "yml":
		return "yaml"
	case "md":
		return "markdown"
	case "scss", "less":
		return "css"
	case "htm", "xml", "svg", "vue", "svelte":
		return "html"
	case "h":
		return "c"
	case "cc", "cxx", "hpp", "hh":
		return "cpp"
	case "kt", "kts":
		return "kotlin"
	case "rb":
		return "ruby"
	case "gql":
		return "graphql"
	case "tf":
		return "hcl"
	case "patch":
		return "diff"
	case "env", "conf":
		return "ini"
	default:
		return ext
	}
}

func extractURLDomain(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func parseWebSourcesFromOutput(output, fallbackURL string) []WebSourceItem {
	seen := make(map[string]bool)
	var out []WebSourceItem
	add := func(title, rawURL, snippet string) {
		rawURL = strings.TrimRight(strings.TrimSpace(rawURL), ".,;:")
		if rawURL == "" || seen[rawURL] {
			return
		}
		dom := extractURLDomain(rawURL)
		if dom == "" {
			return
		}
		seen[rawURL] = true
		title = strings.TrimSpace(title)
		if title == "" {
			title = dom
		}
		out = append(out, WebSourceItem{
			Title:   TruncateRunes(title, 72),
			URL:     rawURL,
			Domain:  dom,
			Snippet: TruncateRunes(strings.TrimSpace(snippet), 140),
		})
	}
	trimmed := strings.TrimSpace(output)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		type webRes struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
			Summary string `json:"summary"`
		}
		var env struct {
			Results []webRes `json:"results"`
			Sources []webRes `json:"sources"`
			Items   []webRes `json:"items"`
		}
		if json.Unmarshal([]byte(trimmed), &env) == nil {
			for _, list := range [][]webRes{env.Results, env.Sources, env.Items} {
				for _, r := range list {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		} else {
			var arr []webRes
			if json.Unmarshal([]byte(trimmed), &arr) == nil {
				for _, r := range arr {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		}
	}
	if len(out) == 0 {
		for _, m := range reMarkdownLink.FindAllStringSubmatch(output, 16) {
			if len(m) == 3 {
				add(m[1], m[2], "")
			}
		}
	}
	if len(out) == 0 {
		for _, raw := range reBareHTTPURL.FindAllString(output, 16) {
			add("", raw, "")
		}
	}
	if len(out) == 0 && fallbackURL != "" {
		add("", fallbackURL, "")
	}
	return out
}

func parseSearchMatchGroups(output string, maxFiles, maxLinesPerFile int) ([]SearchMatchGroup, int) {
	if strings.TrimSpace(output) == "" {
		return nil, 0
	}
	var order []string
	byFile := make(map[string]*SearchMatchGroup)
	total := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := reGrepMatchRow.FindStringSubmatch(line); len(m) == 4 {
			fp := strings.TrimSpace(m[1])
			ln, _ := strconv.Atoi(m[2])
			txt := strings.TrimSpace(m[3])
			total++
			grp, ok := byFile[fp]
			if !ok {
				if len(order) >= maxFiles {
					continue
				}
				order = append(order, fp)
				grp = &SearchMatchGroup{FilePath: fp}
				byFile[fp] = grp
			}
			if len(grp.Matches) < maxLinesPerFile {
				grp.Matches = append(grp.Matches, SearchMatchLine{Line: ln, Text: txt})
			}
			continue
		}
		cand := strings.TrimSpace(line)
		if !strings.ContainsAny(cand, " \t") && (strings.Contains(cand, "/") || strings.Contains(cand, ".")) {
			total++
			if _, ok := byFile[cand]; !ok && len(order) < maxFiles {
				order = append(order, cand)
				byFile[cand] = &SearchMatchGroup{FilePath: cand}
			}
		}
	}
	out := make([]SearchMatchGroup, 0, len(order))
	for _, fp := range order {
		out = append(out, *byFile[fp])
	}
	return out, total
}

func parseStructuredToolParams(rawJSON string) []ToolParamKV {
	trimmed := strings.TrimSpace(rawJSON)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &obj) != nil || len(obj) == 0 {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]ToolParamKV, 0, len(keys))
	for _, k := range keys {
		raw := strings.TrimSpace(string(obj[k]))
		if raw == "" || raw == "null" || raw == `""` || raw == "[]" || raw == "{}" {
			continue
		}
		val := raw
		var s string
		if json.Unmarshal(obj[k], &s) == nil {
			val = strings.TrimSpace(s)
			if val == "" {
				continue
			}
		}
		isURL := strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://")
		isPath := !isURL && !strings.ContainsAny(val, "\n\t ") && (strings.Contains(val, "/") || strings.HasSuffix(val, ".go") || strings.HasSuffix(val, ".md") || strings.HasSuffix(val, ".ts") || strings.HasSuffix(val, ".json"))
		isLong := strings.Contains(val, "\n") || len([]rune(val)) > 72
		out = append(out, ToolParamKV{Key: k, Value: val, IsPath: isPath, IsURL: isURL, Long: isLong})
	}
	return out
}

// The same operation can arrive as a direct tool, Vivian call or namespaced
// MCP call. Never turn gateway arguments or free-form action text into labels.
func controlTool(name string, payload *toolInputPayload) string {
	if name == "vv_call_tool" || strings.HasSuffix(name, "__vv_call_tool") {
		if payload.Namespace != "computer" && payload.Namespace != "browser" {
			return ""
		}
		name = payload.Tool
		if !strings.HasPrefix(name, payload.Namespace+"_") {
			return ""
		}
	}
	if _, ok := controlActions[name]; ok {
		return name
	}
	return ""
}

var controlActions = map[string]struct{ zh, en string }{
	"computer_permissions": {"检查权限", "Check permissions"},
	"computer_displays":    {"读取显示器", "Read displays"},
	"computer_windows":     {"读取窗口", "Read windows"},
	"computer_ax_snapshot": {"检查控件", "Inspect controls"},
	"computer_screenshot":  {"截取屏幕", "Capture screen"},
	"computer_click":       {"点击", "Click"},
	"computer_move":        {"移动指针", "Move pointer"},
	"computer_scroll":      {"滚动", "Scroll"},
	"computer_type":        {"输入文字", "Type text"},
	"computer_key":         {"按键", "Press key"},
	"computer_kill_switch": {"桌面急停开关", "Emergency stop control"},
	"browser_navigate":     {"打开网页", "Navigate"},
	"browser_snapshot":     {"检查页面", "Inspect page"},
	"browser_click":        {"点击", "Click"},
	"browser_type":         {"输入文字", "Type text"},
	"browser_select":       {"选择选项", "Select option"},
	"browser_scroll":       {"滚动", "Scroll"},
	"browser_press":        {"按键", "Press key"},
	"browser_screenshot":   {"网页截图", "Capture page"},
	"browser_tabs":         {"查看标签页", "List tabs"},
	"browser_tab_open":     {"新建标签页", "Open tab"},
	"browser_tab_switch":   {"切换标签页", "Switch tab"},
	"browser_tab_close":    {"关闭标签页", "Close tab"},
	"browser_console":      {"查看控制台", "Read console"},
	"browser_network":      {"查看网络请求", "Read network requests"},
	"browser_wait":         {"等待页面", "Wait for page"},
}

func controlSummary(name string, zh bool) string {
	scope := design.PickLocale(zh, "桌面", "Desktop")
	if strings.HasPrefix(name, "browser_") {
		scope = design.PickLocale(zh, "浏览器", "Browser")
	}
	action := controlActions[name]
	return scope + " · " + design.PickLocale(zh, action.zh, action.en)
}
