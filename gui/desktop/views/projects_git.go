package views

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const gitCmdTimeout = 3 * time.Second

type projectGitBranch struct {
	Name     string
	Current  bool
	Upstream string
	Remote   bool
}

type projectGitCommit struct {
	Hash      string
	ShortHash string
	Subject   string
	Author    string
	RelTime   string
}

type projectGitSnapshot struct {
	IsRepo      bool
	Branch      string
	Commits     int64
	Ahead       int
	Behind      int
	Worktrees   []projectWorktreeItem
	Changes     []projectGitChange
	Branches    []projectGitBranch
	CommitsList []projectGitCommit
	Error       string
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

	// Run independent read-only git metadata queries concurrently (VV-020).
	var wg sync.WaitGroup
	wg.Add(4)
	go func() { //ward:allow bare-go
		defer wg.Done()
		if out, err := runGitCommand(repoPath, "rev-list", "--count", "HEAD"); err == nil {
			if n, perr := strconv.ParseInt(strings.TrimSpace(out), 10, 64); perr == nil {
				snap.Commits = n
			}
		}
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		if out, err := runGitCommand(repoPath, "rev-list", "--left-right", "--count", "@{u}...HEAD"); err == nil {
			fields := strings.Fields(out)
			if len(fields) == 2 {
				snap.Behind, _ = strconv.Atoi(fields[0])
				snap.Ahead, _ = strconv.Atoi(fields[1])
			}
		}
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.Branches = parseRealGitBranches(repoPath, snap.Branch)
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.CommitsList = parseRealGitCommits(repoPath, 40)
	}()
	snap.Changes = parseRealGitStatus(repoPath)
	wg.Wait()
	snap.Worktrees = parseRealGitWorktrees(repoPath, snap.Branch, len(snap.Changes), snap.Ahead, snap.Behind)
	return snap
}

func parseRealGitWorktrees(repoPath, fallbackBranch string, changed, ahead, behind int) []projectWorktreeItem {
	out, err := runGitCommand(repoPath, "worktree", "list", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return []projectWorktreeItem{{
			Path:         repoPath,
			ResolvedPath: filepath.Clean(repoPath),
			Branch:       fallbackBranch,
			Main:         true,
			Changed:      changed,
			Ahead:        ahead,
			Behind:       behind,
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
			Path:         repoPath,
			ResolvedPath: filepath.Clean(repoPath),
			Branch:       fallbackBranch,
			Main:         true,
			Changed:      changed,
			Ahead:        ahead,
			Behind:       behind,
		}}
	}

	cleanRepo := filepath.Clean(repoPath)
	resolvedRepo, _ := filepath.EvalSymlinks(cleanRepo)
	matched := false
	for i := range items {
		cleanItem := filepath.Clean(items[i].Path)
		resolvedItem, _ := filepath.EvalSymlinks(cleanItem)
		if resolvedItem != "" {
			items[i].ResolvedPath = filepath.Clean(resolvedItem)
		} else {
			items[i].ResolvedPath = cleanItem
		}
		if cleanItem == cleanRepo || (resolvedRepo != "" && resolvedItem == resolvedRepo) {
			items[i].Changed = changed
			items[i].Ahead = ahead
			items[i].Behind = behind
			matched = true
		}
	}
	if !matched && len(items) > 0 {
		items[0].Changed = changed
		items[0].Ahead = ahead
		items[0].Behind = behind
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

const maxUntrackedLineCountBytes = 1 << 20 // 1 MiB cap (VV-020)

func countFileLines(fullPath string) int {
	info, err := os.Stat(fullPath)
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > maxUntrackedLineCountBytes {
		return 0
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return 0
	}
	defer func() { _ = f.Close() }()

	buf := make([]byte, 32*1024)
	lines := 0
	checkedBinary := false
	hasData := false
	for {
		n, rerr := f.Read(buf)
		if n > 0 {
			chunk := buf[:n]
			if !checkedBinary {
				checkedBinary = true
				probe := chunk
				if len(probe) > 8192 {
					probe = probe[:8192]
				}
				if bytes.IndexByte(probe, 0) >= 0 {
					return 0
				}
			}
			hasData = true
			lines += bytes.Count(chunk, []byte{'\n'})
		}
		if rerr != nil {
			if errors.Is(rerr, io.EOF) {
				break
			}
			return 0
		}
	}
	if !hasData {
		return 0
	}
	return lines + 1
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
	if relPath == "" {
		return "", fmt.Errorf("no file selected")
	}
	full := filepath.FromSlash(relPath)
	if !filepath.IsAbs(full) {
		if repoRoot == "" {
			return "", fmt.Errorf("no file selected")
		}
		full = filepath.Join(repoRoot, full)
	} else {
		full = filepath.Clean(full)
	}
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

func parseRealGitBranches(repoPath, currentBranch string) []projectGitBranch {
	out, err := runGitCommand(repoPath, "branch", "-a", "--format=%(HEAD)\t%(refname:short)\t%(upstream:short)\t%(refname)")
	if err != nil || strings.TrimSpace(out) == "" {
		if currentBranch == "" {
			return nil
		}
		return []projectGitBranch{{Name: currentBranch, Current: true}}
	}
	var outList []projectGitBranch
	seen := make(map[string]bool)
	for raw := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.Split(raw, "\t")
		if len(parts) < 2 {
			continue
		}
		head := strings.TrimSpace(parts[0])
		name := strings.TrimSpace(parts[1])
		upstream := ""
		if len(parts) >= 3 {
			upstream = strings.TrimSpace(parts[2])
		}
		fullRef := ""
		if len(parts) >= 4 {
			fullRef = strings.TrimSpace(parts[3])
		}
		if name == "" || strings.HasSuffix(name, "/HEAD") || seen[name] {
			continue
		}
		seen[name] = true
		outList = append(outList, projectGitBranch{
			Name:     name,
			Current:  head == "*",
			Upstream: upstream,
			Remote:   strings.HasPrefix(fullRef, "refs/remotes/"),
		})
	}
	return outList
}

func parseRealGitCommits(repoPath string, limit int) []projectGitCommit {
	if limit <= 0 {
		limit = 30
	}
	out, err := runGitCommand(repoPath, "log", "-n", strconv.Itoa(limit), "--format=%H\x1f%h\x1f%s\x1f%an\x1f%cr")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	var commits []projectGitCommit
	for raw := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.Split(raw, "\x1f")
		if len(parts) < 5 {
			continue
		}
		commits = append(commits, projectGitCommit{
			Hash:      strings.TrimSpace(parts[0]),
			ShortHash: strings.TrimSpace(parts[1]),
			Subject:   strings.TrimSpace(parts[2]),
			Author:    strings.TrimSpace(parts[3]),
			RelTime:   strings.TrimSpace(parts[4]),
		})
	}
	return commits
}

func loadRealGitCommitDiff(repoPath, hash string) string {
	if repoPath == "" || hash == "" {
		return ""
	}
	out, err := runGitCommand(repoPath, "show", "--stat", "--patch", "--no-color", hash)
	if err != nil {
		return err.Error()
	}
	const maxBytes = 48 * 1024
	if len(out) > maxBytes {
		return out[:maxBytes] + "\n// ... truncated ..."
	}
	return out
}

func gitCheckoutBranch(repoPath, branch string) error {
	_, err := runGitCommand(repoPath, "checkout", branch)
	return err
}

func gitCreateBranch(repoPath, name string) error {
	_, err := runGitCommand(repoPath, "checkout", "-b", name)
	return err
}

// computeGitTreeStatus maps each changed file path and every ancestor directory
// to "M" (modified/deleted — warm amber) or "A" (untracked/added — leaf green).
func computeGitTreeStatus(changes []projectGitChange) map[string]string {
	if len(changes) == 0 {
		return nil
	}
	status := make(map[string]string, len(changes)*3)
	mark := func(key, st string) {
		if key == "" || key == "." {
			return
		}
		// Modified/deleted ("M") takes precedence over added ("A") on ancestor folders.
		if prev, ok := status[key]; ok && prev == "M" {
			return
		}
		status[key] = st
	}
	for _, ch := range changes {
		rel := filepath.ToSlash(filepath.Clean(ch.Path))
		if rel == "" || rel == "." {
			continue
		}
		code := "M"
		if ch.Status == "A" {
			code = "A"
		}
		mark(rel, code)
		dir := filepath.ToSlash(filepath.Dir(rel))
		for dir != "" && dir != "." && dir != "/" {
			mark(dir, code)
			next := filepath.ToSlash(filepath.Dir(dir))
			if next == dir {
				break
			}
			dir = next
		}
	}
	return status
}
