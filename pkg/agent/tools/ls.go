package tools

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
)

const defaultMaxLsEntries = 500

// LsArgs are the JSON parameters for the ls tool.
type LsArgs struct {
	Path       *string `json:"path,omitempty" desc:"Directory path to list (defaults to workspace cwd)."`
	MaxEntries *int    `json:"max_entries,omitempty" desc:"Maximum number of entries to return (defaults to 500)."`
}

// LsDetails carries structured metadata for an ls tool call.
type LsDetails struct {
	Path         string `json:"path"`
	TotalEntries int    `json:"totalEntries"`
	Truncated    bool   `json:"truncated"`
}

type lsEntryKind uint8

const (
	lsEntryDir lsEntryKind = iota
	lsEntryFile
	lsEntrySymlink
)

type lsEntryItem struct {
	name string
	kind lsEntryKind
	size int64
}

// Ls lists directory entries sorted with directories first and case-insensitive names.
type Ls struct {
	Workspace Workspace
}

// NewLs constructs an Ls tool bound to ws.
func NewLs(ws Workspace) *Ls {
	return &Ls{Workspace: ws}
}

func (l *Ls) Name() string {
	return "ls"
}

func (l *Ls) Description() string {
	return "List sorted directory entries with file/directory indicator and byte size."
}

func (l *Ls) Replay() ReplayPolicy {
	return ReplaySafe
}

func (l *Ls) ExecuteTyped(ctx context.Context, args LsArgs, tctx *ToolContext) (TypedToolOutput[LsDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[LsDetails]{}, NewToolCancelledError()
	}

	maxEntries := defaultMaxLsEntries
	if args.MaxEntries != nil {
		if *args.MaxEntries <= 0 {
			return TypedToolOutput[LsDetails]{}, NewToolInvalidInputError("max_entries must be at least 1")
		}
		maxEntries = *args.MaxEntries
	}

	rawPath := "."
	if args.Path != nil {
		rawPath = *args.Path
	}

	var (
		dir     string
		entries []os.DirEntry
		err     error
	)
	if l.Workspace.AllowOutside {
		if args.Path != nil {
			dir = l.Workspace.Resolve(strings.TrimSpace(*args.Path))
		} else {
			dir = l.Workspace.Cwd
		}
		entries, err = os.ReadDir(dir)
		if err != nil {
			return TypedToolOutput[LsDetails]{}, pathIOError(dir, err)
		}
	} else {
		root, rel, displayPath, openErr := l.Workspace.openConfined(rawPath)
		if openErr != nil {
			return TypedToolOutput[LsDetails]{}, openErr
		}
		defer func() { _ = root.Close() }()
		dir = displayPath
		f, openDirErr := root.Open(rel)
		if openDirErr != nil {
			return TypedToolOutput[LsDetails]{}, l.Workspace.rootIOError(dir, rawPath, openDirErr)
		}
		entries, err = f.ReadDir(-1)
		_ = f.Close()
		if err != nil {
			return TypedToolOutput[LsDetails]{}, l.Workspace.rootIOError(dir, rawPath, err)
		}
	}

	items := make([]lsEntryItem, 0, len(entries))
	for _, entry := range entries {
		mode := entry.Type()
		var kind lsEntryKind
		var size int64
		switch {
		case mode&os.ModeSymlink != 0:
			kind = lsEntrySymlink
		case mode.IsDir():
			kind = lsEntryDir
		default:
			kind = lsEntryFile
			if info, infoErr := entry.Info(); infoErr == nil {
				size = info.Size()
			}
		}
		items = append(items, lsEntryItem{
			name: entry.Name(),
			kind: kind,
			size: size,
		})
	}

	slices.SortFunc(items, func(a, b lsEntryItem) int {
		aNotDir := a.kind != lsEntryDir
		bNotDir := b.kind != lsEntryDir
		if aNotDir != bNotDir {
			if !aNotDir {
				return -1
			}
			return 1
		}
		al := strings.ToLower(a.name)
		bl := strings.ToLower(b.name)
		if al != bl {
			return strings.Compare(al, bl)
		}
		return strings.Compare(a.name, b.name)
	})

	totalEntries := len(items)
	if totalEntries == 0 {
		return TypedOKWith("(empty directory)", LsDetails{
			Path:         dir,
			TotalEntries: 0,
			Truncated:    false,
		}), nil
	}

	hitLimit := totalEntries > maxEntries
	shownCount := totalEntries
	if hitLimit {
		shownCount = maxEntries
	}
	lines := make([]string, 0, shownCount+1)
	for _, item := range items[:shownCount] {
		switch item.kind {
		case lsEntryDir:
			lines = append(lines, fmt.Sprintf("%s/ (dir)", item.name))
		case lsEntrySymlink:
			lines = append(lines, fmt.Sprintf("%s@ (symlink)", item.name))
		default:
			lines = append(lines, fmt.Sprintf("%s (%d bytes)", item.name, item.size))
		}
	}
	if hitLimit {
		lines = append(lines, fmt.Sprintf("... (showing %d of %d entries)", maxEntries, totalEntries))
	}

	truncated := TruncateBytes(strings.Join(lines, "\n"), DefaultMaxBytes)
	return TypedOKWith(truncated.Text, LsDetails{
		Path:         dir,
		TotalEntries: totalEntries,
		Truncated:    hitLimit || truncated.Truncated,
	}), nil
}
