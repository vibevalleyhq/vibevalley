package tools

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// ReadArgs are the JSON parameters for the read tool.
type ReadArgs struct {
	Path   string `json:"path" desc:"Path to the file to read, relative to the workspace or absolute."`
	Offset *int   `json:"offset,omitempty" desc:"First line to read (1-based, defaults to 1)."`
	Limit  *int   `json:"limit,omitempty" desc:"Maximum number of lines to return (defaults to 2000)."`
}

// ReadDetails carries structured metadata for a read tool call.
type ReadDetails struct {
	Path       string `json:"path"`
	TotalLines int    `json:"totalLines"`
	TotalBytes int    `json:"totalBytes"`
	StartLine  int    `json:"startLine"`
	EndLine    int    `json:"endLine"`
	Truncated  bool   `json:"truncated"`
}

// ReadFile reads text files inside a Workspace with line numbers and byte caps.
type ReadFile struct {
	Workspace Workspace
}

// NewReadFile constructs a ReadFile tool bound to ws.
func NewReadFile(ws Workspace) *ReadFile {
	return &ReadFile{Workspace: ws}
}

func (r *ReadFile) Name() string {
	return "read"
}

func (r *ReadFile) Description() string {
	return "Read a text file with line numbers. Reports total lines and provides an offset hint if truncated."
}

func (r *ReadFile) Replay() ReplayPolicy {
	return ReplaySafe
}

func (r *ReadFile) ExecuteTyped(ctx context.Context, args ReadArgs, tctx *ToolContext) (TypedToolOutput[ReadDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[ReadDetails]{}, NewToolCancelledError()
	}
	if strings.TrimSpace(args.Path) == "" {
		return TypedToolOutput[ReadDetails]{}, NewToolInvalidInputError("invalid arguments for `read`: path is required")
	}

	var (
		path string
		raw  []byte
		err  error
	)
	if r.Workspace.AllowOutside {
		path = r.Workspace.Resolve(strings.TrimSpace(args.Path))
		raw, err = os.ReadFile(path)
		if err != nil {
			return TypedToolOutput[ReadDetails]{}, pathIOError(path, err)
		}
	} else {
		root, rel, displayPath, openErr := r.Workspace.openConfined(args.Path)
		if openErr != nil {
			return TypedToolOutput[ReadDetails]{}, openErr
		}
		defer func() { _ = root.Close() }()
		path = displayPath
		raw, err = root.ReadFile(rel)
		if err != nil {
			return TypedToolOutput[ReadDetails]{}, r.Workspace.rootIOError(path, args.Path, err)
		}
	}
	text := string(raw)
	totalBytes := len(text)
	lines := SplitLines(text)
	totalLines := len(lines)

	if totalLines == 0 {
		return TypedOKWith("(empty file, 0 lines)", ReadDetails{
			Path:       path,
			TotalLines: 0,
			TotalBytes: totalBytes,
			StartLine:  0,
			EndLine:    0,
			Truncated:  false,
		}), nil
	}

	offset := 1
	if args.Offset != nil && *args.Offset > 1 {
		offset = *args.Offset
	}
	if offset > totalLines {
		return TypedToolOutput[ReadDetails]{}, NewToolInvalidInputError(
			fmt.Sprintf("offset %d is beyond end of file (%d lines total)", offset, totalLines),
		)
	}

	limit := DefaultMaxLines
	if args.Limit != nil {
		if *args.Limit <= 0 {
			return TypedToolOutput[ReadDetails]{}, NewToolInvalidInputError("limit must be at least 1")
		}
		limit = *args.Limit
	}

	var body strings.Builder
	endLine := offset - 1
	byteTruncated := false

	maxIdx := min(offset-1+limit, totalLines)

	for idx := offset - 1; idx < maxIdx; idx++ {
		lineNo := idx + 1
		formatted := fmt.Sprintf("%6d\t%s\n", lineNo, lines[idx])
		if body.Len() > 0 && body.Len()+len(formatted) > DefaultMaxBytes {
			byteTruncated = true
			break
		}
		if body.Len() == 0 && len(formatted) > DefaultMaxBytes {
			cut := FloorCharBoundary(formatted, DefaultMaxBytes)
			body.WriteString(formatted[:cut])
			if !strings.HasSuffix(body.String(), "\n") {
				body.WriteByte('\n')
			}
			endLine = lineNo
			byteTruncated = true
			break
		}
		body.WriteString(formatted)
		endLine = lineNo
	}

	hasMore := endLine < totalLines
	truncated := hasMore || byteTruncated
	var footer string
	if hasMore {
		next := endLine + 1
		if byteTruncated {
			footer = fmt.Sprintf(
				"... (showing lines %d..%d of %d, capped at %d bytes; pass offset=%d to continue)",
				offset, endLine, totalLines, DefaultMaxBytes, next,
			)
		} else {
			footer = fmt.Sprintf(
				"... (showing lines %d..%d of %d; pass offset=%d to continue)",
				offset, endLine, totalLines, next,
			)
		}
	} else if byteTruncated {
		footer = fmt.Sprintf(
			"... (showing lines %d..%d of %d, capped at %d bytes)",
			offset, endLine, totalLines, DefaultMaxBytes,
		)
	} else {
		footer = fmt.Sprintf("(showing lines %d..%d of %d)", offset, endLine, totalLines)
	}

	return TypedOKWith(body.String()+footer, ReadDetails{
		Path:       path,
		TotalLines: totalLines,
		TotalBytes: totalBytes,
		StartLine:  offset,
		EndLine:    endLine,
		Truncated:  truncated,
	}), nil
}
