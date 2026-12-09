package projects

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

// GitBranch describes a local or remote Git branch discovered in a repository.
type GitBranch struct {
	Name     string
	Current  bool
	Upstream string
	Remote   bool
}

// GitCommit describes one commit entry in the Git log.
type GitCommit struct {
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
	Worktrees   []WorktreeItem
	Changes     []GitChange
	Branches    []GitBranch
	CommitsList []GitCommit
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

var (
	gitCommitCountMu    sync.RWMutex
	gitCommitCountCache = make(map[string]cachedGitCommitCount, 32)
)

type cachedGitCommitCount struct {
	oid   string
	count int64
}

func cachedRevListCount(repoPath, headOID string) int64 {
	if headOID != "" && headOID != "(initial)" {
		gitCommitCountMu.RLock()
		if entry, ok := gitCommitCountCache[repoPath]; ok && entry.oid == headOID {
			gitCommitCountMu.RUnlock()
			return entry.count
		}
		gitCommitCountMu.RUnlock()
	}
	out, err := runGitCommand(repoPath, "rev-list", "--count", "HEAD")
	if err != nil {
		return 0
	}
	n, perr := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if perr != nil {
		return 0
	}
	if headOID != "" && headOID != "(initial)" {
		gitCommitCountMu.Lock()
		if len(gitCommitCountCache) >= 64 {
			clear(gitCommitCountCache)
		}
		gitCommitCountCache[repoPath] = cachedGitCommitCount{oid: headOID, count: n}
		gitCommitCountMu.Unlock()
	}
	return n
}

// inspectRealGitRepo queries the local Git repository on disk via minimal parallel git subprocesses.
// Uses a single `git status --porcelain=v2 --branch -unormal` call for worktree detection,
// branch name, ahead/behind, and working-tree changes, plus head-OID cached commit count.
func inspectRealGitRepo(repoPath string) projectGitSnapshot {
	if repoPath == "" {
		return projectGitSnapshot{}
	}
	info, err := os.Stat(repoPath)
	if err != nil || !info.IsDir() {
		return projectGitSnapshot{Error: "directory not found on disk"}
	}

	statusOut, err := runGitCommand(repoPath, "status", "--porcelain=v2", "--branch", "-unormal")
	if err != nil {
		return projectGitSnapshot{IsRepo: false}
	}

	snap := projectGitSnapshot{IsRepo: true}
	var headOID string
	snap.Branch, headOID, snap.Ahead, snap.Behind, snap.Changes = parseRealGitStatusV2(repoPath, statusOut)
	if snap.Branch == "" {
		snap.Branch = "main"
	}

	var wg sync.WaitGroup
	wg.Add(4)
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.Commits = cachedRevListCount(repoPath, headOID)
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.Branches = parseRealGitBranches(repoPath, snap.Branch)
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.CommitsList = parseRealGitCommits(repoPath, 40)
	}()
	go func() { //ward:allow bare-go
		defer wg.Done()
		snap.Worktrees = parseRealGitWorktrees(repoPath, snap.Branch, len(snap.Changes), snap.Ahead, snap.Behind)
	}()
	wg.Wait()
	return snap
}

func parseRealGitWorktrees(repoPath, fallbackBranch string, changed, ahead, behind int) []WorktreeItem {
	out, err := runGitCommand(repoPath, "worktree", "list", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return []WorktreeItem{{
			Path:         repoPath,
			ResolvedPath: filepath.Clean(repoPath),
			Branch:       fallbackBranch,
			Main:         true,
			Changed:      changed,
			Ahead:        ahead,
			Behind:       behind,
		}}
	}

	var items []WorktreeItem
	var cur *WorktreeItem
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
			cur = &WorktreeItem{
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
		return []WorktreeItem{{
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

func parseRealGitStatusV2(repoPath, out string) (branch, headOID string, ahead, behind int, changes []GitChange) {
	var hasStaged, hasUnstaged bool
	type rawEntry struct {
		x, y byte
		path string
	}
	var entries []rawEntry
	for line := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case '#':
			if rest, ok := strings.CutPrefix(line, "# branch.oid "); ok {
				headOID = strings.TrimSpace(rest)
			} else if rest, ok := strings.CutPrefix(line, "# branch.head "); ok {
				h := strings.TrimSpace(rest)
				if h == "(detached)" {
					if len(headOID) >= 7 {
						branch = "detached@" + headOID[:7]
					} else {
						branch = "detached"
					}
				} else {
					branch = h
				}
			} else if rest, ok := strings.CutPrefix(line, "# branch.ab "); ok {
				fields := strings.Fields(rest)
				if len(fields) >= 2 {
					ahead, _ = strconv.Atoi(strings.TrimPrefix(fields[0], "+"))
					behind, _ = strconv.Atoi(strings.TrimPrefix(fields[1], "-"))
				}
			}
		case '?':
			if len(line) > 2 {
				p := strings.Trim(strings.TrimSpace(line[2:]), `"`)
				if p != "" {
					entries = append(entries, rawEntry{x: '?', y: '?', path: p})
				}
			}
		case '1':
			fields := strings.SplitN(line, " ", 9)
			if len(fields) == 9 && len(fields[1]) == 2 {
				x, y := fields[1][0], fields[1][1]
				p := strings.Trim(fields[8], `"`)
				if x != '.' {
					hasStaged = true
				}
				if y != '.' {
					hasUnstaged = true
				}
				entries = append(entries, rawEntry{x: x, y: y, path: p})
			}
		case '2':
			fields := strings.SplitN(line, " ", 10)
			if len(fields) == 10 && len(fields[1]) == 2 {
				x, y := fields[1][0], fields[1][1]
				p := fields[9]
				if tab := strings.IndexByte(p, '\t'); tab >= 0 {
					p = p[:tab]
				}
				p = strings.Trim(p, `"`)
				if x != '.' {
					hasStaged = true
				}
				if y != '.' {
					hasUnstaged = true
				}
				entries = append(entries, rawEntry{x: x, y: y, path: p})
			}
		case 'u':
			fields := strings.SplitN(line, " ", 11)
			if len(fields) == 11 {
				hasUnstaged = true
				entries = append(entries, rawEntry{x: 'U', y: 'U', path: strings.Trim(fields[10], `"`)})
			}
		}
	}
	if len(entries) == 0 {
		return branch, headOID, ahead, behind, nil
	}

	var unstagedStats, stagedStats map[string][2]int
	var wg sync.WaitGroup
	if hasUnstaged {
		wg.Add(1)
		go func() { //ward:allow bare-go
			defer wg.Done()
			unstagedStats = parseGitNumstat(repoPath, false)
		}()
	}
	if hasStaged {
		wg.Add(1)
		go func() { //ward:allow bare-go
			defer wg.Done()
			stagedStats = parseGitNumstat(repoPath, true)
		}()
	}
	wg.Wait()

	untrackedCounted := 0
	const maxUntrackedLineCountFiles = 32
	changes = make([]GitChange, 0, len(entries))
	for _, e := range entries {
		if e.x == '?' && e.y == '?' {
			added := 0
			if !strings.HasSuffix(e.path, "/") && untrackedCounted < maxUntrackedLineCountFiles {
				added = countFileLines(filepath.Join(repoPath, filepath.FromSlash(e.path)))
				untrackedCounted++
			}
			changes = append(changes, GitChange{
				Path:   e.path,
				Status: "A",
				Added:  added,
				Staged: false,
			})
			continue
		}
		if e.x != '.' && e.x != '?' {
			st := stagedStats[e.path]
			changes = append(changes, GitChange{
				Path:    e.path,
				Status:  string(e.x),
				Added:   st[0],
				Removed: st[1],
				Staged:  true,
			})
		}
		if e.y != '.' && e.y != '?' {
			st := unstagedStats[e.path]
			changes = append(changes, GitChange{
				Path:    e.path,
				Status:  string(e.y),
				Added:   st[0],
				Removed: st[1],
				Staged:  false,
			})
		}
	}
	return branch, headOID, ahead, behind, changes
}

func parseRealGitStatus(repoPath string) []GitChange {
	out, err := runGitCommand(repoPath, "status", "--porcelain=v2", "--branch", "-unormal")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	_, _, _, _, changes := parseRealGitStatusV2(repoPath, out)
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
func loadRealGitFileDiff(repoPath string, ch GitChange) (oldText, newText string) {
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

func parseRealGitBranches(repoPath, currentBranch string) []GitBranch {
	out, err := runGitCommand(repoPath, "branch", "-a", "--format=%(HEAD)\t%(refname:short)\t%(upstream:short)\t%(refname)")
	if err != nil || strings.TrimSpace(out) == "" {
		if currentBranch == "" {
			return nil
		}
		return []GitBranch{{Name: currentBranch, Current: true}}
	}
	var outList []GitBranch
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
		outList = append(outList, GitBranch{
			Name:     name,
			Current:  head == "*",
			Upstream: upstream,
			Remote:   strings.HasPrefix(fullRef, "refs/remotes/"),
		})
	}
	return outList
}

func parseRealGitCommits(repoPath string, limit int) []GitCommit {
	if limit <= 0 {
		limit = 30
	}
	out, err := runGitCommand(repoPath, "log", "-n", strconv.Itoa(limit), "--format=%H\x1f%h\x1f%s\x1f%an\x1f%cr")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	var commits []GitCommit
	for raw := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.Split(raw, "\x1f")
		if len(parts) < 5 {
			continue
		}
		commits = append(commits, GitCommit{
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
func computeGitTreeStatus(changes []GitChange) map[string]string {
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
