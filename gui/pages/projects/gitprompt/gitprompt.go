package gitprompt

import (
	"fmt"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/git"
)

// CommitMessage derives a conventional commit summary from the changed files.
func CommitMessage(changes []git.Change) string {
	var target []git.Change
	for _, ch := range changes {
		if ch.Staged {
			target = append(target, ch)
		}
	}
	if len(target) == 0 {
		target = changes
	}
	if len(target) == 0 {
		return ""
	}
	allTests, allDocs, anyAdded := true, true, false
	added, removed := 0, 0
	names := make([]string, 0, min(3, len(target)))
	scope := ""
	for _, ch := range target {
		low := strings.ToLower(ch.Path)
		if !strings.Contains(low, "_test.") && !strings.Contains(low, ".test.") && !strings.Contains(low, "tests/") {
			allTests = false
		}
		if !strings.HasSuffix(low, ".md") && !strings.HasPrefix(low, "docs/") {
			allDocs = false
		}
		if ch.Status == "A" {
			anyAdded = true
		}
		added += ch.Added
		removed += ch.Removed
		if len(names) < 3 {
			names = append(names, filepath.Base(ch.Path))
		}
		dir := filepath.Base(filepath.Dir(filepath.ToSlash(ch.Path)))
		if scope == "" && dir != "." && dir != "/" {
			scope = dir
		}
	}
	kind := "fix"
	switch {
	case allTests:
		kind = "test"
	case allDocs:
		kind = "docs"
	case anyAdded:
		kind = "feat"
	}
	prefix := kind
	if scope != "" {
		prefix = fmt.Sprintf("%s(%s)", kind, scope)
	}
	summary := strings.Join(names, ", ")
	if len(target) > len(names) {
		summary += fmt.Sprintf(" (+%d files)", len(target)-len(names))
	}
	if added > 0 || removed > 0 {
		return fmt.Sprintf("%s: update %s (+%d/-%d)", prefix, summary, added, removed)
	}
	return fmt.Sprintf("%s: update %s", prefix, summary)
}

// DiffReviewPrompt builds the review prompt (header, file list, and diff body) for the workspace.
func DiffReviewPrompt(wt string, changes []git.Change) string {
	var b strings.Builder
	b.WriteString(locales.ProjectsGitDiffReviewHead())
	for _, ch := range changes[:min(20, len(changes))] {
		tag := "unstaged"
		if ch.Staged {
			tag = "staged"
		}
		fmt.Fprintf(&b, "- [%s %s] `%s` (+%d -%d)\n", ch.Status, tag, ch.Path, ch.Added, ch.Removed)
	}
	var diffParts []string
	if stagedOut, err := git.Open(wt).DiffText(true); err == nil && strings.TrimSpace(stagedOut) != "" {
		diffParts = append(diffParts, stagedOut)
	}
	if unstagedOut, err := git.Open(wt).DiffText(false); err == nil && strings.TrimSpace(unstagedOut) != "" {
		diffParts = append(diffParts, unstagedOut)
	}
	if combined := strings.TrimSpace(strings.Join(diffParts, "\n")); combined != "" {
		const maxDiff = 10 * 1024
		if len(combined) > maxDiff {
			combined = combined[:maxDiff] + "\n... (diff truncated)"
		}
		b.WriteString("\n```diff\n")
		b.WriteString(combined)
		b.WriteString("\n```")
	}
	return b.String()
}
