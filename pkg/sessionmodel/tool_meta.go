package sessionmodel

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// ToolMetaKind classifies the normalized domain operation of a tool call.
type ToolMetaKind string

const (
	ToolMetaCommand  ToolMetaKind = "command"
	ToolMetaFile     ToolMetaKind = "file"
	ToolMetaSearch   ToolMetaKind = "search"
	ToolMetaWeb      ToolMetaKind = "web"
	ToolMetaMcp      ToolMetaKind = "mcp"
	ToolMetaSubagent ToolMetaKind = "subagent"
	ToolMetaTodo     ToolMetaKind = "todo"
	ToolMetaOther    ToolMetaKind = "other"
)

func ParseToolMetaKind(s string) (ToolMetaKind, bool) {
	switch ToolMetaKind(strings.TrimSpace(s)) {
	case ToolMetaCommand, ToolMetaFile, ToolMetaSearch, ToolMetaWeb, ToolMetaMcp, ToolMetaSubagent, ToolMetaTodo, ToolMetaOther:
		return ToolMetaKind(strings.TrimSpace(s)), true
	default:
		return "", false
	}
}

func (k *ToolMetaKind) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseToolMetaKind(raw)
	if !ok {
		return fmt.Errorf("invalid ToolMetaKind %q", raw)
	}
	*k = v
	return nil
}

// FileOpKind discriminates workspace file operations.
type FileOpKind string

const (
	FileOpRead   FileOpKind = "read"
	FileOpWrite  FileOpKind = "write"
	FileOpEdit   FileOpKind = "edit"
	FileOpDelete FileOpKind = "delete"
)

func ParseFileOpKind(s string) (FileOpKind, bool) {
	switch FileOpKind(strings.TrimSpace(s)) {
	case FileOpRead, FileOpWrite, FileOpEdit, FileOpDelete:
		return FileOpKind(strings.TrimSpace(s)), true
	case "":
		return "", true
	default:
		return "", false
	}
}

func (k *FileOpKind) UnmarshalJSON(data []byte) error {
	var raw string
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v, ok := ParseFileOpKind(raw)
	if !ok {
		return fmt.Errorf("invalid FileOpKind %q", raw)
	}
	*k = v
	return nil
}

// ToolMeta captures normalized, strongly-typed metadata extracted once at the runtime entry boundary
// so downstream persistence, trajectory folding, and ChatUI never rely on fragile prose guessing.
type ToolMeta struct {
	Kind          ToolMetaKind `json:"kind"`
	Summary       string       `json:"summary,omitempty"`
	FileOp        FileOpKind   `json:"fileOp,omitempty"`
	FilePath      string       `json:"filePath,omitempty"`
	StartLine     *int         `json:"startLine,omitempty"`
	EndLine       *int         `json:"endLine,omitempty"`
	Additions     *int         `json:"additions,omitempty"`
	Deletions     *int         `json:"deletions,omitempty"`
	Command       string       `json:"command,omitempty"`
	Cwd           string       `json:"cwd,omitempty"`
	ExitCode      *int         `json:"exitCode,omitempty"`
	Query         string       `json:"query,omitempty"`
	Directory     string       `json:"directory,omitempty"`
	URL           string       `json:"url,omitempty"`
	Domain        string       `json:"domain,omitempty"`
	Namespace     string       `json:"namespace,omitempty"`
	McpTool       string       `json:"mcpTool,omitempty"`
	SubagentRole  string       `json:"subagentRole,omitempty"`
	SubagentModel string       `json:"subagentModel,omitempty"`
}

var (
	reMetaExitCode    = regexp.MustCompile(`(?i)(?:exit\s+code|exited\s+with\s+code)\s*[:=]?\s*(-?\d+)`)
	reMetaShowingLine = regexp.MustCompile(`(?i)^showing lines\s+(\d+)\s*[-–]\s*(\d+)`)
	reMetaEditDelta   = regexp.MustCompile(`\(\+(\d+)/-(\d+)\s+lines?\)`)
)

type rawToolArgsEnvelope struct {
	Namespace         string `json:"namespace"`
	Tool              string `json:"tool"`
	Kind              string `json:"kind"`
	Command           string `json:"command"`
	CommandLine       string `json:"CommandLine"`
	Cmd               string `json:"cmd"`
	Cwd               string `json:"cwd"`
	WorkDir           string `json:"workdir"`
	WorkDirCap        string `json:"WorkDir"`
	Path              string `json:"path"`
	PathCap           string `json:"Path"`
	FilePath          string `json:"file_path"`
	FilePathCamel     string `json:"filePath"`
	TargetFile        string `json:"TargetFile"`
	AbsolutePath      string `json:"AbsolutePath"`
	AbsolutePathSnake string `json:"absolute_path"`
	Directory         string `json:"directory"`
	DirectoryPath     string `json:"DirectoryPath"`
	SearchPath        string `json:"SearchPath"`
	SearchDirectory   string `json:"SearchDirectory"`
	StartLine         int    `json:"StartLine"`
	StartLineSnake    int    `json:"start_line"`
	Offset            int    `json:"offset"`
	EndLine           int    `json:"EndLine"`
	EndLineSnake      int    `json:"end_line"`
	Limit             int    `json:"limit"`
	Pattern           string `json:"pattern"`
	PatternCap        string `json:"Pattern"`
	Query             string `json:"query"`
	QueryCap          string `json:"Query"`
	Glob              string `json:"glob"`
	Include           string `json:"include"`
	URL               string `json:"url"`
	URLCap            string `json:"Url"`
	Domain            string `json:"domain"`
	Description       string `json:"description"`
	ToolSummary       string `json:"toolSummary"`
	Agent             string `json:"agent"`
	Subagent          string `json:"subagent"`
	Role              string `json:"Role"`
	RoleLower         string `json:"role"`
	Model             string `json:"Model"`
	ModelLower        string `json:"model"`
	TypeName          string `json:"TypeName"`
	OldString         string `json:"old_string"`
	NewString         string `json:"new_string"`
	OldStringCap      string `json:"OldString"`
	NewStringCap      string `json:"NewString"`
	OldText           string `json:"oldText"`
	NewText           string `json:"newText"`
	Target            string `json:"Target"`
	Replacement       string `json:"Replacement"`
	Content           string `json:"content"`
	ContentCap        string `json:"Content"`
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func splitPrefixedFileTitle(title string) (FileOpKind, string) {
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
	var op FileOpKind
	switch head {
	case "read", "view":
		op = FileOpRead
	case "write", "create":
		op = FileOpWrite
	case "edit", "update", "modify", "patch":
		op = FileOpEdit
	case "delete", "remove", "unlink", "rm":
		op = FileOpDelete
	case "file":
		op = FileOpEdit
	default:
		return "", ""
	}
	return op, rest
}

// ExtractToolMeta decodes raw tool arguments and output once at the boundary into a strongly-typed ToolMeta.
func ExtractToolMeta(toolName, action, actionText, rawInput, rawOutput string, ok *bool) *ToolMeta {
	name := strings.TrimSpace(toolName)
	low := strings.ToLower(name)
	var env rawToolArgsEnvelope
	if trimmed := strings.TrimSpace(rawInput); strings.HasPrefix(trimmed, "{") {
		_ = json.Unmarshal([]byte(trimmed), &env)
	} else if trimmed != "" && !strings.HasPrefix(trimmed, "[") && (action == "read_file" || action == "edit_file") {
		env.Path = trimmed
	}

	meta := &ToolMeta{
		Kind:    ToolMetaOther,
		Summary: firstNonEmptyStr(env.ToolSummary, env.Description),
	}

	fp := firstNonEmptyStr(env.FilePath, env.FilePathCamel, env.AbsolutePath, env.AbsolutePathSnake, env.Path, env.PathCap, env.TargetFile)
	titleOp, titlePath := splitPrefixedFileTitle(name)
	if titleOp == "" && actionText != "" {
		titleOp, titlePath = splitPrefixedFileTitle(actionText)
	}
	if fp == "" && titlePath != "" {
		fp = titlePath
	}

	cmd := firstNonEmptyStr(env.Command, env.CommandLine, env.Cmd)
	cwd := firstNonEmptyStr(env.Cwd, env.WorkDir, env.WorkDirCap)
	query := firstNonEmptyStr(env.Pattern, env.PatternCap, env.Query, env.QueryCap, env.Glob, env.Include)
	dir := firstNonEmptyStr(env.SearchPath, env.SearchDirectory, env.Directory, env.DirectoryPath)
	rawURL := firstNonEmptyStr(env.URL, env.URLCap)

	var fileOp FileOpKind
	switch strings.ToLower(strings.TrimSpace(env.Kind)) {
	case "read":
		fileOp = FileOpRead
	case "write", "create":
		fileOp = FileOpWrite
	case "delete", "remove":
		fileOp = FileOpDelete
	case "edit", "append", "move":
		fileOp = FileOpEdit
	}
	if fileOp == "" {
		switch {
		case strings.Contains(low, "delete") || strings.Contains(low, "remove") || titleOp == FileOpDelete:
			fileOp = FileOpDelete
		case low == "write" || strings.Contains(low, "write_file") || strings.Contains(low, "create_file") || titleOp == FileOpWrite:
			fileOp = FileOpWrite
		case low == "read" || action == "read_file" || strings.Contains(low, "read_file") || strings.Contains(low, "view_file") || titleOp == FileOpRead:
			fileOp = FileOpRead
		case low == "edit" || low == "multiedit" || low == "apply_patch" || action == "edit_file" || strings.Contains(low, "edit_file") || strings.Contains(low, "patch") || titleOp == FileOpEdit:
			fileOp = FileOpEdit
		}
	}

	switch {
	case strings.Contains(low, "update_steps") || strings.Contains(low, "todowrite"):
		meta.Kind = ToolMetaTodo

	case strings.Contains(low, "subagent") || low == "task" || low == "agent":
		meta.Kind = ToolMetaSubagent
		meta.SubagentRole = firstNonEmptyStr(env.Role, env.RoleLower, env.Agent, env.Subagent, env.TypeName)
		meta.SubagentModel = firstNonEmptyStr(env.Model, env.ModelLower)

	case action == "mcp" || strings.HasPrefix(low, "mcp_") || low == "vv_call_tool" || low == "vv_list_tools" || env.Namespace != "":
		meta.Kind = ToolMetaMcp
		meta.Namespace = strings.TrimSpace(env.Namespace)
		meta.McpTool = firstNonEmptyStr(env.Tool, name)

	case action == "run_command" || low == "bash" || low == "run_command" || low == "shell" || low == "exec" || (cmd != "" && fileOp == ""):
		meta.Kind = ToolMetaCommand
		meta.Command = cmd
		meta.Cwd = cwd
		if m := reMetaExitCode.FindStringSubmatch(rawOutput); len(m) == 2 {
			if code, err := strconv.Atoi(m[1]); err == nil {
				meta.ExitCode = &code
			}
		} else if ok != nil {
			code := 0
			if !*ok {
				code = 1
			}
			meta.ExitCode = &code
		}

	case fileOp != "" || fp != "":
		meta.Kind = ToolMetaFile
		if fileOp == "" {
			fileOp = FileOpRead
		}
		meta.FileOp = fileOp
		meta.FilePath = fp
		start := max(env.StartLine, max(env.StartLineSnake, env.Offset))
		end := max(env.EndLine, env.EndLineSnake)
		if end == 0 && start > 0 && env.Limit > 0 {
			end = start + env.Limit - 1
		}
		if start == 0 && end == 0 {
			if m := reMetaShowingLine.FindStringSubmatch(strings.TrimSpace(rawOutput)); len(m) == 3 {
				sVal, _ := strconv.Atoi(m[1])
				eVal, _ := strconv.Atoi(m[2])
				start, end = sVal, eVal
			}
		}
		if start > 0 {
			meta.StartLine = &start
		}
		if end > 0 {
			meta.EndLine = &end
		}
		oldText := firstNonEmptyStr(env.OldString, env.OldStringCap, env.OldText, env.Target)
		newText := firstNonEmptyStr(env.NewString, env.NewStringCap, env.NewText, env.Replacement, env.Content, env.ContentCap)
		if m := reMetaEditDelta.FindStringSubmatch(rawOutput); len(m) == 3 {
			add, _ := strconv.Atoi(m[1])
			del, _ := strconv.Atoi(m[2])
			meta.Additions = &add
			meta.Deletions = &del
		} else if (fileOp == FileOpEdit || fileOp == FileOpWrite) && (oldText != "" || newText != "") {
			add := countNonEmptyLines(newText)
			del := countNonEmptyLines(oldText)
			meta.Additions = &add
			meta.Deletions = &del
		}

	case action == "web" || rawURL != "" || strings.Contains(low, "web") || strings.Contains(low, "search_web"):
		meta.Kind = ToolMetaWeb
		meta.URL = rawURL
		meta.Domain = strings.TrimSpace(env.Domain)
		meta.Query = query

	case action == "search" || query != "" || strings.Contains(low, "grep") || strings.Contains(low, "glob") || strings.Contains(low, "find"):
		meta.Kind = ToolMetaSearch
		meta.Query = query
		meta.Directory = dir
	}

	return meta
}

func countNonEmptyLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(s, "\n"), "\n") + 1
}

// ToolCategory is the canonical runtime-agnostic classification for a tool call name.
type ToolCategory string

const (
	ToolCategoryPlan      ToolCategory = "plan"
	ToolCategoryAsk       ToolCategory = "ask"
	ToolCategorySubagent  ToolCategory = "subagent"
	ToolCategoryWebSearch ToolCategory = "web_search"
	ToolCategoryWebFetch  ToolCategory = "web_fetch"
	ToolCategoryListDir   ToolCategory = "list_dir"
	ToolCategorySearch    ToolCategory = "search"
	ToolCategoryDelete    ToolCategory = "delete"
	ToolCategoryWrite     ToolCategory = "write"
	ToolCategoryEdit      ToolCategory = "edit"
	ToolCategoryRead      ToolCategory = "read"
	ToolCategoryCommand   ToolCategory = "command"
	ToolCategoryMCP       ToolCategory = "mcp"
	ToolCategoryOther     ToolCategory = "other"
)

// ClassifyToolName maps a raw runtime tool name (Claude/Codex/Antigravity/Kimi/OpenCode/Vivian)
// to a canonical ToolCategory so trajectory previews and chat UI icons never drift.
func ClassifyToolName(toolName string) ToolCategory {
	low := strings.ToLower(strings.TrimSpace(toolName))
	switch {
	case low == "":
		return ToolCategoryOther
	case strings.Contains(low, "plan") || strings.Contains(low, "todo") || strings.Contains(low, "update_steps"):
		return ToolCategoryPlan
	case strings.Contains(low, "subagent") || strings.Contains(low, "swarm") || low == "task" || low == "agent":
		return ToolCategorySubagent
	case low == "ask" || strings.HasPrefix(low, "ask_") || strings.HasSuffix(low, "_ask") || strings.Contains(low, "question") || strings.Contains(low, "interact"):
		return ToolCategoryAsk
	case low == "websearch" || low == "web_search" || low == "search_web":
		return ToolCategoryWebSearch
	case strings.HasPrefix(low, "browser_") || strings.Contains(low, "web") || strings.Contains(low, "fetch") || strings.Contains(low, "url"):
		return ToolCategoryWebFetch
	case strings.Contains(low, "list_dir") || low == "ls" || strings.Contains(low, "directory") || strings.Contains(low, "folder"):
		return ToolCategoryListDir
	case strings.Contains(low, "search") || strings.Contains(low, "grep") || strings.Contains(low, "glob") || strings.Contains(low, "find") || low == "rg":
		return ToolCategorySearch
	case strings.Contains(low, "delete") || strings.Contains(low, "remove") || strings.Contains(low, "unlink") || low == "rm":
		return ToolCategoryDelete
	case strings.Contains(low, "write_file") || strings.Contains(low, "write_to_file") || strings.Contains(low, "create_file") || low == "write":
		return ToolCategoryWrite
	case strings.Contains(low, "edit") || strings.Contains(low, "replace") || strings.Contains(low, "patch"):
		return ToolCategoryEdit
	case strings.Contains(low, "read") || strings.Contains(low, "view_file") || strings.Contains(low, "view_code") || low == "cat":
		return ToolCategoryRead
	case strings.HasPrefix(low, "mcp_") || strings.Contains(low, "mcp"):
		return ToolCategoryMCP
	case low == "bash" || low == "shell" || low == "exec" || low == "execute" || strings.Contains(low, "command") || strings.Contains(low, "terminal") || strings.HasPrefix(low, "run_"):
		return ToolCategoryCommand
	default:
		return ToolCategoryOther
	}
}
