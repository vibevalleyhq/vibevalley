package tools

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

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
