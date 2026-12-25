package git

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const defaultTimeout = 3 * time.Second

func openRepo(dir string) Repo {
	return Repo{
		dir:     dir,
		timeout: defaultTimeout,
	}
}

// WithTimeout returns a copy of r configured with timeout d (defaults to 3s when d <= 0).
func (r Repo) WithTimeout(d time.Duration) Repo {
	if d <= 0 {
		d = defaultTimeout
	}
	r.timeout = d
	return r
}

func (r Repo) effectiveTimeout() time.Duration {
	if r.timeout <= 0 {
		return defaultTimeout
	}
	return r.timeout
}

func (r Repo) runBytesCtx(ctx context.Context, args ...string) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, r.effectiveTimeout())
	defer cancel()
	cmd := exec.CommandContext(runCtx, "git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return stdout.Bytes(), fmt.Errorf("%s", msg)
	}
	return stdout.Bytes(), nil
}

func (r Repo) runTextCtx(ctx context.Context, args ...string) (string, error) {
	out, err := r.runBytesCtx(ctx, args...)
	return string(out), err
}

func (r Repo) runText(args ...string) (string, error) {
	return r.runTextCtx(context.Background(), args...)
}

func (r Repo) runBytes(args ...string) ([]byte, error) {
	return r.runBytesCtx(context.Background(), args...)
}

// Status runs `git status --porcelain=v2 --branch -z` and parses the output.
func (r Repo) Status(ctx context.Context) (Status, error) {
	out, err := r.runBytesCtx(ctx, "status", "--porcelain=v2", "--branch", "-z")
	if err != nil {
		return Status{}, err
	}
	return parsePorcelainV2Z(out)
}

// StatusShort runs `git status --short`.
func (r Repo) StatusShort(ctx context.Context) (string, error) {
	return r.runTextCtx(ctx, "status", "--short")
}

// StatusPorcelain runs `git status --porcelain`.
func (r Repo) StatusPorcelain(ctx context.Context) (string, error) {
	return r.runTextCtx(ctx, "status", "--porcelain")
}

// TopLevel returns the repository root via `git rev-parse --show-toplevel`.
func (r Repo) TopLevel(ctx context.Context) (string, error) {
	out, err := r.runTextCtx(ctx, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// CurrentBranch returns the active branch name, or "" when detached or not a repo.
func (r Repo) CurrentBranch(ctx context.Context) string {
	out, err := r.runTextCtx(ctx, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	br := strings.TrimSpace(out)
	if br == "HEAD" {
		return ""
	}
	return br
}

// VerifyRef reports whether ref resolves cleanly in the repository.
func (r Repo) VerifyRef(ctx context.Context, ref string) bool {
	if strings.TrimSpace(ref) == "" {
		return false
	}
	_, err := r.runBytesCtx(ctx, "rev-parse", "--verify", ref)
	return err == nil
}

// BaseBranch returns "main" or "master" when present, or "" if neither exists.
func (r Repo) BaseBranch(ctx context.Context) string {
	for _, candidate := range []string{"main", "master"} {
		if r.VerifyRef(ctx, candidate) {
			return candidate
		}
	}
	return ""
}

// Inspect queries the local Git repository via bounded parallel subprocesses.
func (r Repo) Inspect() Snapshot {
	if r.dir == "" {
		return Snapshot{}
	}
	info, err := os.Stat(r.dir)
	if err != nil || !info.IsDir() {
		return Snapshot{Error: "directory not found on disk"}
	}
	statusBytes, err := r.runBytes("status", "--porcelain=v2", "--branch", "-z", "-unormal")
	if err != nil {
		return Snapshot{IsRepo: false}
	}
	parsed, err := parsePorcelainV2Z(statusBytes)
	if err != nil {
		return Snapshot{IsRepo: false}
	}
	snap := Snapshot{
		IsRepo:  true,
		Branch:  displayBranchName(parsed.Branch, parsed.Head),
		Ahead:   parsed.Ahead,
		Behind:  parsed.Behind,
		Changes: r.buildChanges(parsed.Entries),
	}
	var wg sync.WaitGroup
	wg.Go(func() { snap.Commits = r.revListCount() })
	wg.Go(func() { snap.Branches = r.parseBranches(snap.Branch) })
	wg.Go(func() { snap.CommitsList = r.Commits(40) })
	wg.Go(func() { snap.Worktrees = r.parseWorktrees(snap.Branch, len(snap.Changes), snap.Ahead, snap.Behind) })
	wg.Wait()
	return snap
}

func displayBranchName(branch, head string) string {
	if branch != "" {
		return branch
	}
	if head != "" {
		if len(head) >= 7 {
			return "detached@" + head[:7]
		}
		return "detached"
	}
	return "main"
}

func (r Repo) revListCount() int64 {
	out, err := r.runText("rev-list", "--count", "HEAD")
	if err != nil {
		return 0
	}
	n, err := strconv.ParseInt(strings.TrimSpace(out), 10, 64)
	if err != nil {
		return 0
	}
	return n
}

func (r Repo) parseWorktrees(fallbackBranch string, changed, ahead, behind int) []Worktree {
	out, err := r.runText("worktree", "list", "--porcelain")
	if err != nil || strings.TrimSpace(out) == "" {
		return []Worktree{defaultWorktree(r.dir, fallbackBranch, changed, ahead, behind)}
	}
	items := parseWorktreeRecords(out, fallbackBranch)
	if len(items) == 0 {
		return []Worktree{defaultWorktree(r.dir, fallbackBranch, changed, ahead, behind)}
	}
	attachWorktreeStats(items, r.dir, changed, ahead, behind)
	return items
}

func defaultWorktree(dir, branch string, changed, ahead, behind int) Worktree {
	return Worktree{
		Path: dir, ResolvedPath: filepath.Clean(dir), Branch: branch,
		Main: true, Changed: changed, Ahead: ahead, Behind: behind,
	}
}

func parseWorktreeRecords(out, fallbackBranch string) []Worktree {
	var items []Worktree
	var cur *Worktree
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
		if rest, ok := strings.CutPrefix(line, "worktree "); ok {
			flush()
			cur = &Worktree{Path: strings.TrimSpace(rest), Main: len(items) == 0}
			continue
		}
		if cur == nil {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "branch "); ok {
			cur.Branch = strings.TrimPrefix(strings.TrimSpace(rest), "refs/heads/")
		} else if line == "detached" && cur.Branch == "" {
			cur.Branch = "detached"
		}
	}
	flush()
	return items
}

func attachWorktreeStats(items []Worktree, repoDir string, changed, ahead, behind int) {
	cleanRepo := filepath.Clean(repoDir)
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
			items[i].Changed, items[i].Ahead, items[i].Behind = changed, ahead, behind
			matched = true
		}
	}
	if !matched && len(items) > 0 {
		items[0].Changed, items[0].Ahead, items[0].Behind = changed, ahead, behind
	}
}

func (r Repo) parseBranches(currentBranch string) []Branch {
	out, err := r.runText("branch", "-a", "--format=%(HEAD)\t%(refname:short)\t%(upstream:short)\t%(refname)")
	if err != nil || strings.TrimSpace(out) == "" {
		if currentBranch == "" {
			return nil
		}
		return []Branch{{Name: currentBranch, Current: true}}
	}
	var outList []Branch
	seen := make(map[string]bool)
	for raw := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		br, ok := parseBranchLine(raw, seen)
		if ok {
			outList = append(outList, br)
		}
	}
	return outList
}

func parseBranchLine(raw string, seen map[string]bool) (Branch, bool) {
	parts := strings.Split(raw, "\t")
	if len(parts) < 2 {
		return Branch{}, false
	}
	head, name := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
	if name == "" || strings.HasSuffix(name, "/HEAD") || seen[name] {
		return Branch{}, false
	}
	upstream, fullRef := "", ""
	if len(parts) >= 3 {
		upstream = strings.TrimSpace(parts[2])
	}
	if len(parts) >= 4 {
		fullRef = strings.TrimSpace(parts[3])
	}
	seen[name] = true
	return Branch{
		Name: name, Current: head == "*", Upstream: upstream,
		Remote: strings.HasPrefix(fullRef, "refs/remotes/"),
	}, true
}

// Commits reads up to limit recent commits from the repository log.
func (r Repo) Commits(limit int) []Commit {
	if limit <= 0 {
		limit = 30
	}
	out, err := r.runText("log", "-n", strconv.Itoa(limit), "--format=%H\x1f%h\x1f%s\x1f%an\x1f%ct")
	if err != nil || strings.TrimSpace(out) == "" {
		return nil
	}
	var commits []Commit
	for raw := range strings.SplitSeq(strings.TrimRight(out, "\n"), "\n") {
		parts := strings.Split(raw, "\x1f")
		if len(parts) < 5 {
			continue
		}
		seconds, err := strconv.ParseInt(strings.TrimSpace(parts[4]), 10, 64)
		if err != nil {
			continue
		}
		commits = append(commits, Commit{
			Hash:          strings.TrimSpace(parts[0]),
			ShortHash:     strings.TrimSpace(parts[1]),
			Subject:       strings.TrimSpace(parts[2]),
			Author:        strings.TrimSpace(parts[3]),
			CommittedAtMs: time.Unix(seconds, 0).UnixMilli(),
		})
	}
	return commits
}

// FileDiff reads old and new contents from git index/HEAD and disk (capped at 64 KiB each).
func (r Repo) FileDiff(ch Change) (oldText, newText string) {
	if r.dir == "" || ch.Path == "" {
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
		return r.stagedFileDiff(ch, clip)
	}
	return r.unstagedFileDiff(ch, clip)
}

func (r Repo) stagedFileDiff(ch Change, clip func(string) string) (oldText, newText string) {
	if ch.Status != "A" {
		if out, err := r.runText("show", "HEAD:"+ch.Path); err == nil {
			oldText = clip(out)
		}
	}
	if ch.Status != "D" {
		if out, err := r.runText("show", ":"+ch.Path); err == nil {
			newText = clip(out)
		}
	}
	return oldText, newText
}

func (r Repo) unstagedFileDiff(ch Change, clip func(string) string) (oldText, newText string) {
	if ch.Status != "A" {
		if out, err := r.runText("show", ":"+ch.Path); err == nil {
			oldText = clip(out)
		} else if out, err := r.runText("show", "HEAD:"+ch.Path); err == nil {
			oldText = clip(out)
		}
	}
	if ch.Status != "D" {
		if data, err := os.ReadFile(filepath.Join(r.dir, filepath.FromSlash(ch.Path))); err == nil {
			newText = clip(string(data))
		}
	}
	return oldText, newText
}

// CommitDiff returns the stat and patch output for hash (capped at 48 KiB).
func (r Repo) CommitDiff(hash string) string {
	if r.dir == "" || hash == "" {
		return ""
	}
	out, err := r.runText("show", "--stat", "--patch", "--no-color", hash)
	if err != nil {
		return err.Error()
	}
	const maxBytes = 48 * 1024
	if len(out) > maxBytes {
		return out[:maxBytes] + "\n// ... truncated ..."
	}
	return out
}

// DiffText returns plain-text staged or unstaged diff output.
func (r Repo) DiffText(staged bool) (string, error) {
	if staged {
		return r.runText("diff", "--cached", "--no-color")
	}
	return r.runText("diff", "--no-color")
}

// DiffNumstatRaw returns raw `git diff --numstat [ref]` output.
func (r Repo) DiffNumstatRaw(ctx context.Context, ref string) (string, error) {
	if ref == "" {
		return r.runTextCtx(ctx, "diff", "--numstat")
	}
	return r.runTextCtx(ctx, "diff", "--numstat", ref)
}

// DiffPatch returns unified diff output with contextLines around hunks for ref.
func (r Repo) DiffPatch(ctx context.Context, ref string, contextLines int) (string, error) {
	return r.runTextCtx(ctx, "diff", fmt.Sprintf("-U%d", contextLines), ref)
}

// DiffTotals sums added and removed lines against HEAD (falling back to working-tree diff on unborn HEAD).
func (r Repo) DiffTotals(ctx context.Context) (added, removed uint64, ok bool) {
	info, err := os.Stat(r.dir)
	if err != nil || !info.IsDir() {
		return 0, 0, false
	}
	out, err := r.runTextCtx(ctx, "diff", "--numstat", "HEAD")
	if err != nil {
		out, err = r.runTextCtx(ctx, "diff", "--numstat")
		if err != nil {
			return 0, 0, false
		}
	}
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		if a, err := strconv.ParseUint(fields[0], 10, 64); err == nil {
			added += a
		}
		if d, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
			removed += d
		}
	}
	return added, removed, true
}

// Stage stages a single relative path.
func (r Repo) Stage(relPath string) error {
	_, err := r.runText("add", "--", relPath)
	return err
}

// Unstage unstages a single relative path (falling back to `git rm --cached` on unborn HEAD).
func (r Repo) Unstage(relPath string) error {
	if _, err := r.runText("reset", "HEAD", "--", relPath); err != nil {
		_, err2 := r.runText("rm", "--cached", "--", relPath)
		return err2
	}
	return nil
}

// StageAll stages all working-tree changes.
func (r Repo) StageAll() error {
	_, err := r.runText("add", "-A")
	return err
}

// CommitStaged creates a commit from the staged index using message.
func (r Repo) CommitStaged(message string) (string, error) {
	return r.runText("commit", "-m", message)
}

// Checkout switches to an existing branch.
func (r Repo) Checkout(branch string) error {
	_, err := r.runText("checkout", branch)
	return err
}

// CreateBranch creates and checks out a new branch.
func (r Repo) CreateBranch(name string) error {
	_, err := r.runText("checkout", "-b", name)
	return err
}

// DiscardFile restores a tracked file to the index via `git checkout -- <relPath>`.
func (r Repo) DiscardFile(relPath string) error {
	_, err := r.runText("checkout", "--", relPath)
	return err
}

// Init initializes a new Git repository in r.dir.
func (r Repo) Init(ctx context.Context) error {
	_, err := r.runTextCtx(ctx, "init")
	return err
}

// InitBranch initializes a new Git repository with initial branch name.
func (r Repo) InitBranch(ctx context.Context, branch string) error {
	_, err := r.runTextCtx(ctx, "init", "-b", branch)
	return err
}
