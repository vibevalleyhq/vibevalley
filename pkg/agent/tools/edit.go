package tools

import (
	"context"
	"fmt"
	"os"
	"strings"
)

// EditArgs are the JSON parameters for the edit tool.
type EditArgs struct {
	Path       string `json:"path" desc:"Path to the file to edit, relative to the workspace or absolute."`
	OldText    string `json:"old_text" desc:"Exact text to find in the file."`
	NewText    string `json:"new_text" desc:"Replacement text."`
	ReplaceAll *bool  `json:"replace_all,omitempty" desc:"Replace every match when true; otherwise require a unique match."`
}

// EditDetails carries structured metadata for an edit tool call.
type EditDetails struct {
	Path         string `json:"path"`
	Replacements int    `json:"replacements"`
}

// EditFile performs exact text replacement inside a Workspace file.
type EditFile struct {
	Workspace Workspace
}

// NewEditFile constructs an EditFile tool bound to ws.
func NewEditFile(ws Workspace) *EditFile {
	return &EditFile{Workspace: ws}
}

func (e *EditFile) Name() string {
	return "edit"
}

func (e *EditFile) Description() string {
	return "Replace old_text with new_text in a file. Requires a unique match unless replace_all is true."
}

func (e *EditFile) Replay() ReplayPolicy {
	return ReplayUnsafe
}

func (e *EditFile) ExecuteTyped(ctx context.Context, args EditArgs, tctx *ToolContext) (TypedToolOutput[EditDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[EditDetails]{}, NewToolCancelledError()
	}
	if strings.TrimSpace(args.Path) == "" {
		return TypedToolOutput[EditDetails]{}, NewToolInvalidInputError("invalid arguments for `edit`: path is required")
	}
	if args.OldText == "" {
		return TypedToolOutput[EditDetails]{}, NewToolInvalidInputError("old_text must not be empty")
	}

	var (
		root *os.Root
		rel  string
		path string
		raw  []byte
		err  error
	)
	if e.Workspace.AllowOutside {
		path = e.Workspace.Resolve(strings.TrimSpace(args.Path))
		raw, err = os.ReadFile(path)
		if err != nil {
			return TypedToolOutput[EditDetails]{}, pathIOError(path, err)
		}
	} else {
		root, rel, path, err = e.Workspace.openConfined(args.Path)
		if err != nil {
			return TypedToolOutput[EditDetails]{}, err
		}
		defer func() { _ = root.Close() }()
		raw, err = root.ReadFile(rel)
		if err != nil {
			return TypedToolOutput[EditDetails]{}, e.Workspace.rootIOError(path, args.Path, err)
		}
	}
	text := string(raw)
	matches := strings.Count(text, args.OldText)

	var next string
	var replacements int
	switch {
	case matches == 0:
		return TypedToolOutput[EditDetails]{}, NewToolNotFoundError("old_text was not found")
	case matches == 1:
		next = strings.Replace(text, args.OldText, args.NewText, 1)
		replacements = 1
	case args.ReplaceAll != nil && *args.ReplaceAll:
		next = strings.ReplaceAll(text, args.OldText, args.NewText)
		replacements = matches
	default:
		return TypedToolOutput[EditDetails]{}, NewToolInvalidInputError(
			fmt.Sprintf("old_text occurs %d times; include more context or pass replace_all=true", matches),
		)
	}

	if root != nil {
		if err := root.WriteFile(rel, []byte(next), 0o644); err != nil {
			return TypedToolOutput[EditDetails]{}, e.Workspace.rootIOError(path, args.Path, err)
		}
	} else if err := os.WriteFile(path, []byte(next), 0o644); err != nil {
		return TypedToolOutput[EditDetails]{}, pathIOError(path, err)
	}
	return TypedOKWith(
		fmt.Sprintf("edited %s (%d replacement(s))", path, replacements),
		EditDetails{
			Path:         path,
			Replacements: replacements,
		},
	), nil
}
