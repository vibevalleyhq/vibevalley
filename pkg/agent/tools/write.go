package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// WriteArgs are the JSON parameters for the write tool.
type WriteArgs struct {
	Path    string `json:"path" desc:"Path to the file to create or overwrite, relative to the workspace or absolute."`
	Content string `json:"content" desc:"Full file content to write."`
}

// WriteDetails carries structured metadata for a write tool call.
type WriteDetails struct {
	Path         string `json:"path"`
	BytesWritten int    `json:"bytesWritten"`
}

// WriteFile creates or overwrites files inside a Workspace, creating parent directories automatically.
type WriteFile struct {
	Workspace Workspace
}

// NewWriteFile constructs a WriteFile tool bound to ws.
func NewWriteFile(ws Workspace) *WriteFile {
	return &WriteFile{Workspace: ws}
}

func (w *WriteFile) Name() string {
	return "write"
}

func (w *WriteFile) Description() string {
	return "Create or overwrite a file with the given content, creating parent directories automatically."
}

func (w *WriteFile) Replay() ReplayPolicy {
	return ReplayUnsafe
}

func (w *WriteFile) ExecuteTyped(ctx context.Context, args WriteArgs, tctx *ToolContext) (TypedToolOutput[WriteDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[WriteDetails]{}, NewToolCancelledError()
	}
	if strings.TrimSpace(args.Path) == "" {
		return TypedToolOutput[WriteDetails]{}, NewToolInvalidInputError("invalid arguments for `write`: path is required")
	}

	path, err := w.Workspace.ResolveConfined(args.Path)
	if err != nil {
		return TypedToolOutput[WriteDetails]{}, err
	}
	if parent := filepath.Dir(path); parent != "" && parent != "." {
		if err := os.MkdirAll(parent, 0o755); err != nil {
			return TypedToolOutput[WriteDetails]{}, pathIOError(parent, err)
		}
	}
	if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
		return TypedToolOutput[WriteDetails]{}, pathIOError(path, err)
	}
	bytesWritten := len(args.Content)
	return TypedOKWith(
		fmt.Sprintf("wrote %d bytes to %s", bytesWritten, path),
		WriteDetails{
			Path:         path,
			BytesWritten: bytesWritten,
		},
	), nil
}
