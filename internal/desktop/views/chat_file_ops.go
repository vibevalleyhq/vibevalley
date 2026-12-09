package views

import (
	"strings"

	"vibevalley.dev/vibevalley/kit/oar/core"
)

type toolInputPayload struct {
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
	Steps              []ChatTodoItem `json:"steps"`
	Todos              []ChatTodoItem `json:"todos"`
}

// inferFileToolOpAndPath inspects toolName, actionText, JSON `kind`, explicit file path,
// and tool output to classify file operations cleanly into `"read"` | `"write"` | `"edit"` | `"delete"`
// along with a prefix-stripped file path.
func inferFileToolOpAndPath(toolName, actionText, rawKind, explicitPath, outText string) (op string, cleanPath string) {
	cleanPath = strings.TrimSpace(explicitPath)
	lowName := strings.ToLower(strings.TrimSpace(toolName))
	lowKind := strings.ToLower(strings.TrimSpace(rawKind))

	titleOp, titlePath := core.SplitPrefixedFileToolTitle(toolName)
	if titleOp == "" && actionText != "" {
		titleOp, titlePath = core.SplitPrefixedFileToolTitle(actionText)
	}
	if cleanPath == "" && titlePath != "" {
		cleanPath = titlePath
	}
	if cleanPath != "" {
		if _, stripped := core.SplitPrefixedFileToolTitle(cleanPath); stripped != "" {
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

func deduplicateToolHeadline(verb, headline string) string {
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
