package views

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const gitCmdTimeout = 3 * time.Second

type projectGitSnapshot struct {
	IsRepo    bool
	Branch    string
	Commits   int64
	Ahead     int
	Behind    int
	Worktrees []projectWorktreeItem
	Changes   []projectGitChange
	Error     string
}

func runGitCommand(repoPath string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = repoPath
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.String(), fmt.Errorf("%s", msg)
	}
	return stdout.String(), nil
}

// inspectRealGitRepo queries the local Git repository on disk via real git subprocesses.
func inspectRealGitRepo(repoPath string) projectGitSnapshot {
	if repoPath == "" {
		return projectGitSnapshot{}
	}
	info, err := os.Stat(repoPath)
	if err != nil || !info.IsDir() {
		return projectGitSnapshot{Error: "directory not found on disk"}
	}

	inside, err := runGitCommand(repoPath, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(inside) != "true" {
		return projectGitSnapshot{IsRepo: false}
	}

	snap := projectGitSnapshot{IsRepo: true}

	if out, err := runGitCommand(repoPath, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		snap.Branch = strings.TrimSpace(out)
	}
	if snap.Branch == "" || snap.Branch == "HEAD" {
		if sha, err := runGitCommand(repoPath, "rev-parse", "--short", "HEAD"); err == nil && strings.TrimSpace(sha) != "" {
			snap.Branch = "detached@" + strings.TrimSpace(sha)
		} else {
			snap.Branch = "main"
		}
	}

	if out, err := runGitCommand(repoPath, "rev-list", "--count", "HEAD"); err == nil {
		if n, perr := strconv.ParseInt(strings.TrimSpace(out), 10, 64); perr == nil {
			snap.Commits = n
		}
	}

	if out, err := runGitCommand(repoPath, "rev-list", "--left-right", "--count", "@{u}...HEAD"); err == nil {
		fields := strings.Fields(out)
		if len(fields) == 2 {
			snap.Behind, _ = strconv.Atoi(fields[0])
			snap.Ahead, _ = strconv.Atoi(fields[1])
		}
	}

	snap.Changes = parseRealGitStatus(repoPath)
	snap.Worktrees = parseRealGitWorktrees(repoPath, snap.Branch, len(snap.Changes), snap.Ahead, snap.Behind)
	return snap
}

func parseRealGitWorktrees(repoPath, fallbackBranch string, changed, ahead, behind int) []projectWorktreeItem {
	out, err := runGitCommand(repoPath, "worktree", "list", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return []projectWorktreeItem{{
			Path:    repoPath,
			Branch:  fallbackBranch,
			Main:    true,
			Changed: changed,
			Ahead:   ahead,
			Behind:  behind,
		}}
	}

	var items []projectWorktreeItem
	var cur *projectWorktreeItem
	flush := func() {
		if cur != nil && cur.Path != "" {
			if cur.Branch == "" {
				cur.Branch = fallbackBranch
			}
			items = append(items, *cur)
		}
		cur = nil
	}

	for rawLine := range strings.SplitSeq(out, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		switch {
		case strings.HasPrefix(line, "worktree "):
			flush()
			p := strings.TrimSpace(strings.TrimPrefix(line, "worktree "))
			cur = &projectWorktreeItem{
				Path: p,
				Main: len(items) == 0,
			}
		case strings.HasPrefix(line, "branch ") && cur != nil:
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			cur.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "detached" && cur != nil && cur.Branch == "":
			cur.Branch = "detached"
		}
	}
	flush()

	if len(items) == 0 {
		return []projectWorktreeItem{{
			Path:    repoPath,
			Branch:  fallbackBranch,
			Main:    true,
			Changed: changed,
			Ahead:   ahead,
			Behind:  behind,
		}}
	}

	cleanRepo := filepath.Clean(repoPath)
	for i := range items {
		if filepath.Clean(items[i].Path) == cleanRepo {
			items[i].Changed = changed
			items[i].Ahead = ahead
			items[i].Behind = behind
		}
	}
	return items
}

func parseRealGitStatus(repoPath string) []projectGitChange {
	out, err := runGitCommand(repoPath, "status", "--porcelain=v1", "-uall")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}

	unstagedStats := parseGitNumstat(repoPath, false)
	stagedStats := parseGitNumstat(repoPath, true)

	var changes []projectGitChange
	for line := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		if len(line) < 4 {
			continue
		}
		x := line[0]
		y := line[1]
		path := strings.TrimSpace(line[3:])
		if idx := strings.Index(path, " -> "); idx >= 0 {
			path = strings.TrimSpace(path[idx+4:])
		}
		path = strings.Trim(path, `"`)
		if path == "" {
			continue
		}

		// Untracked file
		if x == '?' && y == '?' {
			added := countFileLines(filepath.Join(repoPath, filepath.FromSlash(path)))
			changes = append(changes, projectGitChange{
				Path:   path,
				Status: "A",
				Added:  added,
				Staged: false,
			})
			continue
		}

		// Staged entry
		if x != ' ' && x != '?' {
			st := stagedStats[path]
			changes = append(changes, projectGitChange{
				Path:    path,
				Status:  string(x),
				Added:   st[0],
				Removed: st[1],
				Staged:  true,
			})
		}

		// Unstaged entry
		if y != ' ' && y != '?' {
			st := unstagedStats[path]
			changes = append(changes, projectGitChange{
				Path:    path,
				Status:  string(y),
				Added:   st[0],
				Removed: st[1],
				Staged:  false,
			})
		}
	}
	return changes
}

func parseGitNumstat(repoPath string, staged bool) map[string][2]int {
	args := []string{"diff", "--numstat"}
	if staged {
		args = []string{"diff", "--cached", "--numstat"}
	}
	out, err := runGitCommand(repoPath, args...)
	if err != nil {
		return nil
	}
	res := make(map[string][2]int)
	for line := range strings.SplitSeq(out, "\n") {
		parts := strings.Split(line, "\t")
		if len(parts) < 3 {
			continue
		}
		a, _ := strconv.Atoi(parts[0])
		d, _ := strconv.Atoi(parts[1])
		res[parts[2]] = [2]int{a, d}
	}
	return res
}

func countFileLines(fullPath string) int {
	data, err := os.ReadFile(fullPath)
	if err != nil || len(data) == 0 {
		return 0
	}
	return bytes.Count(data, []byte{'\n'}) + 1
}

// loadRealGitFileDiff reads real old and new contents from git index/HEAD and disk for DiffView.
func loadRealGitFileDiff(repoPath string, ch projectGitChange) (oldText, newText string) {
	if repoPath == "" || ch.Path == "" {
		return "", ""
	}
	const maxBytes = 64 * 1024
	clip := func(s string) string {
		if len(s) > maxBytes {
			return s[:maxBytes] + "\n// ... truncated ..."
		}
		return s
	}

	if ch.Staged {
		if ch.Status != "A" {
			if out, err := runGitCommand(repoPath, "show", "HEAD:"+ch.Path); err == nil {
				oldText = clip(out)
			}
		}
		if ch.Status != "D" {
			if out, err := runGitCommand(repoPath, "show", ":"+ch.Path); err == nil {
				newText = clip(out)
			}
		}
		return oldText, newText
	}

	if ch.Status != "A" {
		if out, err := runGitCommand(repoPath, "show", ":"+ch.Path); err == nil {
			oldText = clip(out)
		} else if out, err := runGitCommand(repoPath, "show", "HEAD:"+ch.Path); err == nil {
			oldText = clip(out)
		}
	}
	if ch.Status != "D" {
		if data, err := os.ReadFile(filepath.Join(repoPath, filepath.FromSlash(ch.Path))); err == nil {
			newText = clip(string(data))
		}
	}
	return oldText, newText
}

func gitStageFile(repoPath, relPath string) error {
	_, err := runGitCommand(repoPath, "add", "--", relPath)
	return err
}

func gitUnstageFile(repoPath, relPath string) error {
	if _, err := runGitCommand(repoPath, "reset", "HEAD", "--", relPath); err != nil {
		// Initial commit without HEAD: fallback to git rm --cached
		_, err2 := runGitCommand(repoPath, "rm", "--cached", "--", relPath)
		return err2
	}
	return nil
}

func gitStageAll(repoPath string) error {
	_, err := runGitCommand(repoPath, "add", "-A")
	return err
}

func gitCommitStaged(repoPath, message string) (string, error) {
	return runGitCommand(repoPath, "commit", "-m", message)
}

func readRealRepoFile(repoRoot, relPath string) (string, error) {
	if repoRoot == "" || relPath == "" {
		return "", fmt.Errorf("no file selected")
	}
	full := filepath.Join(repoRoot, filepath.FromSlash(relPath))
	info, err := os.Stat(full)
	if err != nil {
		return "", err
	}
	if info.IsDir() {
		return "", fmt.Errorf("%s is a directory", relPath)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", err
	}
	if len(data) > 64*1024 {
		return string(data[:64*1024]) + "\n// ... truncated at 64 KiB ...", nil
	}
	return string(data), nil
}
