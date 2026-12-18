package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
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

	var path string
	if w.Workspace.AllowOutside {
		path = w.Workspace.Resolve(strings.TrimSpace(args.Path))
		if parent := filepath.Dir(path); parent != "" && parent != "." {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return TypedToolOutput[WriteDetails]{}, pathIOError(parent, err)
			}
		}
		if err := os.WriteFile(path, []byte(args.Content), 0o644); err != nil {
			return TypedToolOutput[WriteDetails]{}, pathIOError(path, err)
		}
	} else {
		root, rel, displayPath, err := w.Workspace.openConfined(args.Path)
		if err != nil {
			return TypedToolOutput[WriteDetails]{}, err
		}
		defer func() { _ = root.Close() }()
		path = displayPath
		if parent := filepath.Dir(rel); parent != "" && parent != "." {
			if err := root.MkdirAll(parent, 0o755); err != nil {
				return TypedToolOutput[WriteDetails]{}, w.Workspace.rootIOError(filepath.Dir(path), args.Path, err)
			}
		}
		if err := root.WriteFile(rel, []byte(args.Content), 0o644); err != nil {
			return TypedToolOutput[WriteDetails]{}, w.Workspace.rootIOError(path, args.Path, err)
		}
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

const (
	defaultMaxGrepResults = 100
	maxGrepLineChars      = 500
	binaryProbeBytes      = 8192
)

// GrepArgs are the JSON parameters for the grep tool.
type GrepArgs struct {
	Pattern         string  `json:"pattern" desc:"Regular expression pattern to search for."`
	Path            *string `json:"path,omitempty" desc:"Directory or file path to search (defaults to workspace cwd)."`
	Glob            *string `json:"glob,omitempty" desc:"Optional glob filter for file paths (for example \"*.rs\" or \"src/**/*.ts\")."`
	CaseInsensitive *bool   `json:"case_insensitive,omitempty" desc:"When true, match case-insensitively."`
	MaxResults      *int    `json:"max_results,omitempty" desc:"Maximum number of matching lines to return (defaults to 100)."`
}

// GrepDetails carries structured metadata for a grep tool call.
type GrepDetails struct {
	Matches   int  `json:"matches"`
	Truncated bool `json:"truncated"`
}

// Grep searches file contents using regular expressions while respecting .gitignore rules.
type Grep struct {
	Workspace Workspace
}

// NewGrep constructs a Grep tool bound to ws.
func NewGrep(ws Workspace) *Grep {
	return &Grep{Workspace: ws}
}

func (g *Grep) Name() string {
	return "grep"
}

func (g *Grep) Description() string {
	return "Search file contents for a regex pattern, respecting .gitignore rules."
}

func (g *Grep) Replay() ReplayPolicy {
	return ReplaySafe
}

func (g *Grep) ExecuteTyped(ctx context.Context, args GrepArgs, tctx *ToolContext) (TypedToolOutput[GrepDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[GrepDetails]{}, NewToolCancelledError()
	}
	if args.Pattern == "" {
		return TypedToolOutput[GrepDetails]{}, NewToolInvalidInputError("pattern must not be empty")
	}

	maxResults := defaultMaxGrepResults
	if args.MaxResults != nil {
		if *args.MaxResults <= 0 {
			return TypedToolOutput[GrepDetails]{}, NewToolInvalidInputError("max_results must be at least 1")
		}
		maxResults = *args.MaxResults
	}

	expr := args.Pattern
	if args.CaseInsensitive != nil && *args.CaseInsensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return TypedToolOutput[GrepDetails]{}, NewToolInvalidInputError(fmt.Sprintf("invalid regex pattern: %v", err))
	}

	var glob *globMatcher
	if args.Glob != nil && strings.TrimSpace(*args.Glob) != "" {
		gm, gErr := compileGlobMatcher(*args.Glob)
		if gErr != nil {
			return TypedToolOutput[GrepDetails]{}, NewToolInvalidInputError(fmt.Sprintf("invalid glob: %v", gErr))
		}
		glob = gm
	}

	rawPath := "."
	if args.Path != nil {
		rawPath = *args.Path
	}

	var (
		osRoot   *os.Root
		walkBase string
		display  string
		info     os.FileInfo
	)
	if g.Workspace.AllowOutside {
		if args.Path != nil {
			display = g.Workspace.Resolve(strings.TrimSpace(*args.Path))
		} else {
			display = g.Workspace.Cwd
		}
		walkBase = display
		info, err = os.Stat(display)
		if err != nil {
			if os.IsNotExist(err) {
				return TypedToolOutput[GrepDetails]{}, NewToolNotFoundError(fmt.Sprintf("%s: not found", display))
			}
			return TypedToolOutput[GrepDetails]{}, pathIOError(display, err)
		}
	} else {
		var openErr error
		osRoot, walkBase, display, openErr = g.Workspace.openConfined(rawPath)
		if openErr != nil {
			return TypedToolOutput[GrepDetails]{}, openErr
		}
		defer func() { _ = osRoot.Close() }()
		info, err = osRoot.Stat(walkBase)
		if err != nil {
			if os.IsNotExist(err) {
				return TypedToolOutput[GrepDetails]{}, NewToolNotFoundError(fmt.Sprintf("%s: not found", display))
			}
			return TypedToolOutput[GrepDetails]{}, g.Workspace.rootIOError(display, rawPath, err)
		}
	}

	var lines []string
	hitLimit := false

	if !info.IsDir() {
		baseName := filepath.Base(display)
		grepSearchFile(osRoot, walkBase, baseName, re, glob, maxResults, &lines, &hitLimit)
	} else {
		walkErr := walkGitIgnored(ctx, tctx, osRoot, walkBase, func(filePath, relSlash string) bool {
			return !grepSearchFile(osRoot, filePath, relSlash, re, glob, maxResults, &lines, &hitLimit)
		})
		if walkErr != nil {
			return TypedToolOutput[GrepDetails]{}, walkErr
		}
	}

	if len(lines) == 0 {
		return TypedOKWith("no matches found", GrepDetails{
			Matches:   0,
			Truncated: false,
		}), nil
	}

	matchCount := len(lines)
	joined := strings.Join(lines, "\n")
	if hitLimit {
		joined += fmt.Sprintf("\n... (truncated at %d matches)", maxResults)
	}
	truncated := TruncateBytes(joined, DefaultMaxBytes)
	return TypedOKWith(truncated.Text, GrepDetails{
		Matches:   matchCount,
		Truncated: hitLimit || truncated.Truncated,
	}), nil
}

func grepSearchFile(
	osRoot *os.Root,
	filePath string,
	displaySlash string,
	re *regexp.Regexp,
	glob *globMatcher,
	maxResults int,
	out *[]string,
	hitLimit *bool,
) bool {
	if glob != nil && !glob.match(displaySlash) {
		return false
	}
	raw, err := readFileMaybeRoot(osRoot, filePath)
	if err != nil {
		return false
	}
	probeLen := min(len(raw), binaryProbeBytes)
	if bytes.IndexByte(raw[:probeLen], 0) >= 0 {
		return false
	}

	text := strings.ToValidUTF8(string(raw), "\uFFFD")
	for idx, line := range SplitLines(text) {
		if re.MatchString(line) {
			if len(*out) >= maxResults {
				*hitLimit = true
				return true
			}
			snippet := clipGrepLine(line)
			*out = append(*out, fmt.Sprintf("%s:%d: %s", displaySlash, idx+1, snippet))
		}
	}
	return false
}

func clipGrepLine(line string) string {
	trimmed := strings.TrimRight(line, "\r")
	runes := []rune(trimmed)
	if len(runes) <= maxGrepLineChars {
		return trimmed
	}
	return string(runes[:maxGrepLineChars]) + "…"
}

const defaultMaxFindResults = 500

// FindArgs are the JSON parameters for the find tool.
type FindArgs struct {
	Pattern    string  `json:"pattern" desc:"Glob pattern to match file paths against (for example \"*.rs\" or \"src/**/*.ts\")."`
	Path       *string `json:"path,omitempty" desc:"Directory to search (defaults to workspace cwd)."`
	MaxResults *int    `json:"max_results,omitempty" desc:"Maximum number of file paths to return (defaults to 500)."`
}

// FindDetails carries structured metadata for a find tool call.
type FindDetails struct {
	Count     int  `json:"count"`
	Truncated bool `json:"truncated"`
}

// Find searches for files matching a glob pattern while respecting .gitignore rules.
type Find struct {
	Workspace Workspace
}

// NewFind constructs a Find tool bound to ws.
func NewFind(ws Workspace) *Find {
	return &Find{Workspace: ws}
}

func (f *Find) Name() string {
	return "find"
}

func (f *Find) Description() string {
	return "Find files matching a glob pattern, respecting .gitignore rules."
}

func (f *Find) Replay() ReplayPolicy {
	return ReplaySafe
}

func (f *Find) ExecuteTyped(ctx context.Context, args FindArgs, tctx *ToolContext) (TypedToolOutput[FindDetails], error) {
	if isCancelled(ctx, tctx) {
		return TypedToolOutput[FindDetails]{}, NewToolCancelledError()
	}
	if strings.TrimSpace(args.Pattern) == "" {
		return TypedToolOutput[FindDetails]{}, NewToolInvalidInputError("pattern must not be empty")
	}

	maxResults := defaultMaxFindResults
	if args.MaxResults != nil {
		if *args.MaxResults <= 0 {
			return TypedToolOutput[FindDetails]{}, NewToolInvalidInputError("max_results must be at least 1")
		}
		maxResults = *args.MaxResults
	}

	matcher, err := compileGlobMatcher(args.Pattern)
	if err != nil {
		return TypedToolOutput[FindDetails]{}, NewToolInvalidInputError(fmt.Sprintf("invalid glob pattern: %v", err))
	}

	rawPath := "."
	if args.Path != nil {
		rawPath = *args.Path
	}

	var (
		osRoot   *os.Root
		walkBase string
		display  string
		info     os.FileInfo
	)
	if f.Workspace.AllowOutside {
		if args.Path != nil {
			display = f.Workspace.Resolve(strings.TrimSpace(*args.Path))
		} else {
			display = f.Workspace.Cwd
		}
		walkBase = display
		info, err = os.Stat(display)
		if err != nil {
			if os.IsNotExist(err) {
				return TypedToolOutput[FindDetails]{}, NewToolNotFoundError(fmt.Sprintf("%s: not found", display))
			}
			return TypedToolOutput[FindDetails]{}, pathIOError(display, err)
		}
	} else {
		var openErr error
		osRoot, walkBase, display, openErr = f.Workspace.openConfined(rawPath)
		if openErr != nil {
			return TypedToolOutput[FindDetails]{}, openErr
		}
		defer func() { _ = osRoot.Close() }()
		info, err = osRoot.Stat(walkBase)
		if err != nil {
			if os.IsNotExist(err) {
				return TypedToolOutput[FindDetails]{}, NewToolNotFoundError(fmt.Sprintf("%s: not found", display))
			}
			return TypedToolOutput[FindDetails]{}, f.Workspace.rootIOError(display, rawPath, err)
		}
	}
	if !info.IsDir() {
		return TypedToolOutput[FindDetails]{}, NewToolInvalidInputError(fmt.Sprintf("%s: not a directory", display))
	}

	var found []string
	hitLimit := false

	walkErr := walkGitIgnored(ctx, tctx, osRoot, walkBase, func(_, relSlash string) bool {
		if matcher.match(relSlash) {
			if len(found) >= maxResults {
				hitLimit = true
				return false
			}
			found = append(found, relSlash)
		}
		return true
	})
	if walkErr != nil {
		return TypedToolOutput[FindDetails]{}, walkErr
	}

	if len(found) == 0 {
		return TypedOKWith("no matching files found", FindDetails{
			Count:     0,
			Truncated: false,
		}), nil
	}

	count := len(found)
	joined := strings.Join(found, "\n")
	if hitLimit {
		joined += fmt.Sprintf("\n... (truncated at %d files)", maxResults)
	}
	truncated := TruncateBytes(joined, DefaultMaxBytes)
	return TypedOKWith(truncated.Text, FindDetails{
		Count:     count,
		Truncated: hitLimit || truncated.Truncated,
	}), nil
}

// globMatcher matches slash-separated relative paths against a glob pattern supporting *, ?, **, [...], and {...}.
type globMatcher struct {
	re         *regexp.Regexp
	matchBase  bool
	baseRegexp *regexp.Regexp
}

func (g *globMatcher) match(relSlash string) bool {
	if g == nil {
		return true
	}
	if g.re.MatchString(relSlash) {
		return true
	}
	if g.matchBase && g.baseRegexp != nil {
		base := relSlash
		if _, after, ok := strings.CutLast(relSlash, "/"); ok {
			base = after
		}
		return g.baseRegexp.MatchString(base)
	}
	return false
}

func compileGlobMatcher(pattern string) (*globMatcher, error) {
	norm := filepath.ToSlash(strings.TrimSpace(pattern))
	if norm == "" {
		return nil, fmt.Errorf("empty pattern")
	}
	// Trim leading "./" so "./src/*.go" matches "src/a.go".
	norm = strings.TrimPrefix(norm, "./")

	expr, err := globToRegexp(norm, false)
	if err != nil {
		return nil, err
	}
	re, err := regexp.Compile("^" + expr + "$")
	if err != nil {
		return nil, err
	}

	hasSlash := strings.Contains(norm, "/")
	if !hasSlash {
		baseExpr, err := globToRegexp(norm, true)
		if err != nil {
			return nil, err
		}
		baseRe, err := regexp.Compile("^" + baseExpr + "$")
		if err != nil {
			return nil, err
		}
		return &globMatcher{re: re, matchBase: true, baseRegexp: baseRe}, nil
	}
	return &globMatcher{re: re}, nil
}

// globToRegexp translates a glob pattern into a Go regular expression body (unanchored).
// When singleSegment is true, '*' matches [^/]*; otherwise '*' matches [^/]* while '**' crosses '/'.
func globToRegexp(pattern string, singleSegment bool) (string, error) {
	var b strings.Builder
	n := len(pattern)
	i := 0
	for i < n {
		ch := pattern[i]
		switch ch {
		case '*':
			if !singleSegment && i+1 < n && pattern[i+1] == '*' {
				// Consume consecutive '*'
				j := i + 2
				for j < n && pattern[j] == '*' {
					j++
				}
				if j < n && pattern[j] == '/' {
					// "**/": zero or more path segments.
					b.WriteString("(?:.*/)?")
					i = j + 1
				} else {
					b.WriteString(".*")
					i = j
				}
			} else {
				b.WriteString("[^/]*")
				i++
			}
		case '?':
			b.WriteString("[^/]")
			i++
		case '[':
			closeIdx := findClosingBracket(pattern, i+1)
			if closeIdx < 0 {
				return "", fmt.Errorf("unclosed character class '[' in %q", pattern)
			}
			inner := pattern[i+1 : closeIdx]
			if len(inner) == 0 {
				return "", fmt.Errorf("empty character class '[]' in %q", pattern)
			}
			b.WriteByte('[')
			if inner[0] == '!' || inner[0] == '^' {
				b.WriteByte('^')
				inner = inner[1:]
			}
			b.WriteString(inner)
			b.WriteByte(']')
			i = closeIdx + 1
		case '{':
			closeIdx := findClosingBrace(pattern, i+1)
			if closeIdx < 0 {
				return "", fmt.Errorf("unclosed brace '{' in %q", pattern)
			}
			alts := splitTopLevelCommas(pattern[i+1 : closeIdx])
			b.WriteString("(?:")
			for idx, alt := range alts {
				if idx > 0 {
					b.WriteByte('|')
				}
				sub, err := globToRegexp(alt, singleSegment)
				if err != nil {
					return "", err
				}
				b.WriteString(sub)
			}
			b.WriteByte(')')
			i = closeIdx + 1
		case '\\':
			if i+1 >= n {
				b.WriteString(`\\`)
				i++
			} else {
				b.WriteString(regexp.QuoteMeta(string(pattern[i+1])))
				i += 2
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(ch)))
			i++
		}
	}
	return b.String(), nil
}

func findClosingBracket(s string, start int) int {
	i := start
	if i < len(s) && (s[i] == '!' || s[i] == '^') {
		i++
	}
	if i < len(s) && s[i] == ']' {
		i++
	}
	for i < len(s) {
		if s[i] == '\\' {
			i += 2
			continue
		}
		if s[i] == ']' {
			return i
		}
		i++
	}
	return -1
}

func findClosingBrace(s string, start int) int {
	depth := 1
	for i := start; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func splitTopLevelCommas(s string) []string {
	var parts []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		switch s[i] {
		case '{':
			depth++
		case '}':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, s[start:i])
				start = i + 1
			}
		}
	}
	parts = append(parts, s[start:])
	return parts
}

type gitignoreRule struct {
	baseRel  string // slash-separated directory where the .gitignore lives ("" for walk root)
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

func (r gitignoreRule) matches(relSlash string, isDir bool) bool {
	if r.dirOnly && !isDir {
		return false
	}
	target := relSlash
	if r.baseRel != "" {
		prefix := r.baseRel + "/"
		if !strings.HasPrefix(target, prefix) {
			return false
		}
		target = strings.TrimPrefix(target, prefix)
	}
	if r.anchored {
		return r.re.MatchString(target)
	}
	if r.re.MatchString(target) {
		return true
	}
	base := target
	if idx := strings.LastIndexByte(target, '/'); idx >= 0 {
		base = target[idx+1:]
	}
	return r.re.MatchString(base)
}

func readFileMaybeRoot(osRoot *os.Root, path string) ([]byte, error) {
	if osRoot != nil {
		return osRoot.ReadFile(path)
	}
	return os.ReadFile(path)
}

func readDirMaybeRoot(osRoot *os.Root, dir string) ([]os.DirEntry, error) {
	if osRoot != nil {
		f, err := osRoot.Open(dir)
		if err != nil {
			return nil, err
		}
		defer func() { _ = f.Close() }()
		return f.ReadDir(-1)
	}
	return os.ReadDir(dir)
}

func parseGitignoreFile(osRoot *os.Root, path, baseRel string) []gitignoreRule {
	raw, err := readFileMaybeRoot(osRoot, path)
	if err != nil {
		return nil
	}
	var rules []gitignoreRule
	for _, rawLine := range SplitLines(string(raw)) {
		line := strings.TrimRight(rawLine, " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\#`) || strings.HasPrefix(line, `\!`) {
			line = line[1:]
		}
		if line == "" {
			continue
		}
		dirOnly := false
		if strings.HasSuffix(line, "/") {
			dirOnly = true
			line = strings.TrimSuffix(line, "/")
		}
		if line == "" {
			continue
		}
		anchored := false
		if strings.HasPrefix(line, "/") {
			anchored = true
			line = strings.TrimPrefix(line, "/")
		} else if strings.Contains(line, "/") {
			anchored = true
		}

		expr, err := globToRegexp(line, !anchored)
		if err != nil {
			continue
		}
		re, err := regexp.Compile("^" + expr + "$")
		if err != nil {
			continue
		}
		rules = append(rules, gitignoreRule{
			baseRel:  baseRel,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			re:       re,
		})
	}
	return rules
}

func isIgnoredByRules(rules []gitignoreRule, relSlash string, isDir bool) bool {
	ignored := false
	for _, r := range rules {
		if r.matches(relSlash, isDir) {
			ignored = !r.negated
		}
	}
	return ignored
}

// walkGitIgnored traverses baseDir lexicographically, skipping .git and respecting .gitignore files
// (even without an initialized .git directory) without following symlinks.
// When osRoot is non-nil, baseDir and visited filePath values are relative to osRoot.
// Calling visit(filePath, relSlash) for each regular file; returning false stops the walk early.
func walkGitIgnored(ctx context.Context, tctx *ToolContext, osRoot *os.Root, baseDir string, visit func(filePath, relSlash string) bool) error {
	var initialRules []gitignoreRule
	// Load .git/info/exclude if present at root.
	initialRules = append(initialRules, parseGitignoreFile(osRoot, filepath.Join(baseDir, ".git", "info", "exclude"), "")...)
	_, err := walkDirRec(ctx, tctx, osRoot, baseDir, "", initialRules, visit)
	return err
}

func walkDirRec(
	ctx context.Context,
	tctx *ToolContext,
	osRoot *os.Root,
	dirPath string,
	relDir string,
	parentRules []gitignoreRule,
	visit func(filePath, relSlash string) bool,
) (bool, error) {
	if isCancelled(ctx, tctx) {
		return false, NewToolCancelledError()
	}

	rules := parentRules
	if local := parseGitignoreFile(osRoot, filepath.Join(dirPath, ".gitignore"), relDir); len(local) > 0 {
		combined := make([]gitignoreRule, 0, len(parentRules)+len(local))
		combined = append(combined, parentRules...)
		combined = append(combined, local...)
		rules = combined
	}

	entries, err := readDirMaybeRoot(osRoot, dirPath)
	if err != nil {
		// Unreadable subdirectories are skipped cleanly, matching ignore::WalkBuilder.
		return true, nil
	}
	slices.SortFunc(entries, func(a, b os.DirEntry) int {
		return strings.Compare(a.Name(), b.Name())
	})

	for _, entry := range entries {
		if isCancelled(ctx, tctx) {
			return false, NewToolCancelledError()
		}
		name := entry.Name()
		if name == ".git" {
			continue
		}
		mode := entry.Type()
		if mode&os.ModeSymlink != 0 {
			continue
		}
		isDir := mode.IsDir()
		relSlash := name
		if relDir != "" {
			relSlash = relDir + "/" + name
		}
		if isIgnoredByRules(rules, relSlash, isDir) {
			continue
		}
		childPath := filepath.Join(dirPath, name)
		if isDir {
			cont, walkErr := walkDirRec(ctx, tctx, osRoot, childPath, relSlash, rules, visit)
			if walkErr != nil || !cont {
				return false, walkErr
			}
			continue
		}
		if mode.IsRegular() {
			if !visit(childPath, relSlash) {
				return false, nil
			}
		}
	}
	return true, nil
}
