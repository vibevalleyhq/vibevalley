package core

import (
	"encoding/json"
	"strings"
)

// ClassifyToolAction mirrors Rust's `tool_action(name, input)` and recognizes
// ACP title-prefixed file operations (`File <path>`, `Read <path>`, `Edit <path>`,
// `Write <path>`, `Delete <path>`).
func ClassifyToolAction(name string, input json.RawMessage) ToolAction {
	if len(input) > 0 {
		var probe struct {
			Kind string `json:"kind"`
			Tool string `json:"tool"`
		}
		if json.Unmarshal(input, &probe) == nil {
			switch strings.ToLower(strings.TrimSpace(probe.Kind)) {
			case "execute":
				return ToolActionRunCommand
			case "read":
				return ToolActionReadFile
			case "edit", "write", "create", "append", "delete", "remove", "move":
				return ToolActionEditFile
			case "search":
				return ToolActionSearch
			case "fetch":
				return ToolActionWeb
			}
			if name == "collabAgentToolCall" && probe.Tool == "wait" {
				return ToolActionWait
			}
		}
	}
	trimmed := strings.TrimSpace(name)
	switch trimmed {
	case "Bash", "BashOutput", "shell", "exec_command", "local_shell", "commandExecution",
		"execute", "run_command", "command_status", "send_command_input":
		return ToolActionRunCommand
	case "Read", "NotebookRead", "read_file", "read", "view_file", "view_file_outline", "view_code_item":
		return ToolActionReadFile
	case "Edit", "Write", "MultiEdit", "NotebookEdit", "apply_patch", "fileChange", "edit",
		"edit_file", "write", "write_file", "create_file", "delete", "delete_file", "remove_file",
		"Delete", "Remove", "unlink", "move", "write_to_file",
		"replace_file_content", "multi_replace_file_content":
		return ToolActionEditFile
	case "Grep", "Glob", "LS", "search", "grep_search", "find_by_name", "list_dir":
		return ToolActionSearch
	case "WebFetch", "WebSearch", "web_search", "webSearch", "fetch", "read_url_content", "search_web":
		return ToolActionWeb
	case "mcpToolCall":
		return ToolActionMcp
	}
	if strings.HasPrefix(trimmed, "mcp__") || strings.HasPrefix(trimmed, "mcp:") {
		return ToolActionMcp
	}
	if op, path := SplitPrefixedFileToolTitle(trimmed); path != "" {
		if op == "read" {
			return ToolActionReadFile
		}
		return ToolActionEditFile
	}
	return ToolActionOther
}

// SplitPrefixedFileToolTitle parses ACP-style titles like `File foo/bar.go`,
// `Read foo.go`, `Write foo.go`, `Edit foo.go`, `Delete foo.go` into
// canonical op (`"read"` | `"write"` | `"edit"` | `"delete"` | `"file"`) and clean path.
func SplitPrefixedFileToolTitle(title string) (op string, path string) {
	t := strings.TrimSpace(title)
	idx := strings.IndexByte(t, ' ')
	if idx <= 0 {
		return "", ""
	}
	head := strings.ToLower(strings.TrimSuffix(t[:idx], ":"))
	rest := strings.TrimSpace(t[idx+1:])
	rest = strings.Trim(rest, "`\"'")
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
	// Require path-like shape (slash, dot extension, or known root filename) so natural sentences aren't misclassified.
	if !looksLikeToolFilePath(rest) {
		return "", ""
	}
	return op, rest
}

func looksLikeToolFilePath(s string) bool {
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
