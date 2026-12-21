package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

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
