package vfs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"vibevalley.dev/vibevalley/kit/core"
)

const (
	watchQuiet    = 80 * time.Millisecond
	watchMaxDelay = 400 * time.Millisecond
)

var gitStateFiles = []string{
	"index",
	"HEAD",
	"MERGE_HEAD",
	"CHERRY_PICK_HEAD",
	"REVERT_HEAD",
	"REBASE_HEAD",
	"BISECT_LOG",
	"FETCH_HEAD",
	"packed-refs",
}

func isGitState(relSlash string) bool {
	relSlash = strings.Trim(relSlash, "/")
	if relSlash == "" {
		return false
	}
	parts := strings.Split(relSlash, "/")
	if len(parts) == 1 {
		return slices.Contains(gitStateFiles, parts[0])
	}
	first := parts[0]
	last := parts[len(parts)-1]
	return first == "refs" && !strings.HasSuffix(last, ".lock") && parts[1] != "vibevalley"
}

// IsGitStatePath reports whether path lies inside a .git directory at a file
// whose modification alters git status or branch state.
func IsGitStatePath(path string) bool {
	slashed := filepath.ToSlash(filepath.Clean(path))
	parts := strings.Split(slashed, "/")
	at := -1
	for i, part := range slices.Backward(parts) {
		if part == ".git" {
			at = i
			break
		}
	}
	if at < 0 || at+1 >= len(parts) {
		return false
	}
	rest := parts[at+1:]
	if len(rest) >= 3 && rest[0] == "worktrees" {
		rest = rest[2:]
	}
	return isGitState(strings.Join(rest, "/"))
}

func linkedGitDir(root string) string {
	dotGit := filepath.Join(root, ".git")
	st, err := os.Stat(dotGit)
	if err != nil || st.IsDir() {
		return ""
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "gitdir:"); ok {
			target := strings.TrimSpace(rest)
			if !filepath.IsAbs(target) {
				target = filepath.Join(root, target)
			}
			if canon, err := canonicalPath(target); err == nil {
				return canon
			}
			return filepath.Clean(target)
		}
	}
	return ""
}

func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", err
	}
	return resolved, nil
}

type watchFilter struct {
	root         string // canonical root matching OS event paths
	givenRoot    string // root as supplied by caller
	linkedGitDir string
	ignore       *ignoreStack
	cargoDirs    map[string]bool
}

func newWatchFilter(canonicalRoot, givenRoot string) *watchFilter {
	lgd := linkedGitDir(canonicalRoot)
	return &watchFilter{
		root:         canonicalRoot,
		givenRoot:    givenRoot,
		linkedGitDir: lgd,
		ignore:       loadWatchIgnore(canonicalRoot, lgd),
		cargoDirs:    make(map[string]bool),
	}
}

func loadWatchIgnore(root, linkedGit string) *ignoreStack {
	var stack *ignoreStack
	gitDir := linkedGit
	if gitDir == "" {
		gitDir = filepath.Join(root, ".git")
	}
	if excl := parseGitignoreFile(filepath.Join(gitDir, "info", "exclude"), ""); len(excl) > 0 {
		stack = &ignoreStack{parent: stack, rules: excl}
	}
	if rules := parseGitignoreFile(filepath.Join(root, ".gitignore"), ""); len(rules) > 0 {
		stack = &ignoreStack{parent: stack, rules: rules}
	}
	return stack
}

func (f *watchFilter) isCargoTarget(dir string) bool {
	if known, ok := f.cargoDirs[dir]; ok {
		return known
	}
	st, err := os.Stat(filepath.Join(dir, "CACHEDIR.TAG"))
	tagged := err == nil && !st.IsDir()
	f.cargoDirs[dir] = tagged
	return tagged
}

func (f *watchFilter) accept(path string) (string, bool) {
	cleanPath := filepath.Clean(path)
	if f.linkedGitDir != "" {
		if rel, err := filepath.Rel(f.linkedGitDir, cleanPath); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
			if isGitState(filepath.ToSlash(rel)) {
				return cleanPath, true
			}
			return "", false
		}
	}

	rel, err := filepath.Rel(f.root, cleanPath)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return "", false
	}
	relSlash := filepath.ToSlash(rel)
	parts := strings.Split(relSlash, "/")
	if len(parts) == 0 {
		return "", false
	}
	if parts[0] == ".git" {
		if isGitState(strings.Join(parts[1:], "/")) {
			return filepath.Join(f.givenRoot, rel), true
		}
		return "", false
	}

	prefix := f.root
	for _, part := range parts {
		prefix = filepath.Join(prefix, part)
		if part == ".git" || part == "node_modules" || part == ".DS_Store" {
			return "", false
		}
		if strings.HasPrefix(part, "target") && f.isCargoTarget(prefix) {
			return "", false
		}
	}

	if relSlash == ".gitignore" {
		f.ignore = loadWatchIgnore(f.root, f.linkedGitDir)
	} else if f.ignore != nil {
		isDir := false
		if st, err := os.Stat(cleanPath); err == nil {
			isDir = st.IsDir()
		}
		if f.ignore.isIgnoredOrParent(relSlash, isDir) {
			return "", false
		}
	}

	return filepath.Join(f.givenRoot, rel), true
}

type seenKind uint8

const (
	seenAppeared seenKind = iota
	seenChanged
)

type rawWatchEvent struct {
	path     string
	appeared bool
	rescan   bool
}

type pendingEntry struct {
	realPath string
	seen     seenKind
}

type pendingBatch struct {
	order  []string
	paths  map[string]pendingEntry
	rescan bool
}

func newPendingBatch() *pendingBatch {
	return &pendingBatch{
		paths: make(map[string]pendingEntry),
	}
}

func (p *pendingBatch) absorb(ev rawWatchEvent, filter *watchFilter) {
	if ev.rescan {
		p.rescan = true
	}
	if ev.path == "" {
		return
	}
	reported, ok := filter.accept(ev.path)
	if !ok {
		return
	}
	if _, exists := p.paths[reported]; !exists {
		seen := seenChanged
		if ev.appeared {
			seen = seenAppeared
		}
		p.order = append(p.order, reported)
		p.paths[reported] = pendingEntry{realPath: ev.path, seen: seen}
	}
}

func (p *pendingBatch) isEmpty() bool {
	return len(p.order) == 0 && !p.rescan
}

func (p *pendingBatch) intoBatch(filter *watchFilter) []FsChange {
	batch := make([]FsChange, 0, len(p.order)+1)
	if p.rescan {
		batch = append(batch, FsChange{
			Path: filter.givenRoot,
			Kind: ChangeModified,
		})
	}
	for _, reported := range p.order {
		entry, ok := p.paths[reported]
		if !ok {
			continue
		}
		_, err := os.Lstat(entry.realPath)
		kind := ChangeModified
		switch {
		case err != nil:
			kind = ChangeRemoved
		case entry.seen == seenAppeared:
			kind = ChangeCreated
		default:
			kind = ChangeModified
		}
		batch = append(batch, FsChange{Path: reported, Kind: kind})
	}
	return batch
}

// Watcher watches a directory tree and delivers debounced, coalesced batches
// of FsChange events on a background goroutine. Call Close to stop watching.
type Watcher struct {
	backend   watchBackend
	stopped   atomic.Bool
	closeOnce sync.Once
	doneCh    chan struct{}
}

type watchBackend interface {
	close() error
}

// NewWatcher starts watching root (recursively) and invokes onChange for each
// debounced batch of accepted filesystem changes.
func NewWatcher(root string, onChange func([]FsChange)) (*Watcher, error) {
	canonical, err := canonicalPath(root)
	if err != nil {
		return nil, ioErr(root, err)
	}
	st, err := os.Stat(canonical)
	if err != nil {
		return nil, ioErr(root, err)
	}
	if !st.IsDir() {
		return nil, ioErr(root, "not a directory")
	}

	filter := newWatchFilter(canonical, root)
	rawCh := make(chan rawWatchEvent, 4096)

	backend, err := startPlatformWatch(canonical, filter.linkedGitDir, rawCh)
	if err != nil {
		return nil, err
	}

	w := &Watcher{
		backend: backend,
		doneCh:  make(chan struct{}),
	}

	tasks := core.NewTaskGroup(context.Background())
	tasks.Go("vfs-watch-debounce", func(context.Context) {
		w.debounceLoop(rawCh, filter, onChange)
	})
	return w, nil
}

// Close stops watching and waits for background delivery to cease.
func (w *Watcher) Close() error {
	if w == nil {
		return nil
	}
	var err error
	w.closeOnce.Do(func() {
		w.stopped.Store(true)
		if w.backend != nil {
			err = w.backend.close()
		}
		<-w.doneCh
	})
	return err
}

func (w *Watcher) debounceLoop(rawCh <-chan rawWatchEvent, filter *watchFilter, onChange func([]FsChange)) {
	defer close(w.doneCh)
	for first := range rawCh {
		if w.stopped.Load() {
			return
		}
		pending := newPendingBatch()
		pending.absorb(first, filter)
		started := time.Now()
		closed := false

		for !pending.isEmpty() {
			left := watchMaxDelay - time.Since(started)
			if left <= 0 {
				break
			}
			wait := min(watchQuiet, left)
			timer := time.NewTimer(wait)
			select {
			case ev, ok := <-rawCh:
				timer.Stop()
				if !ok {
					closed = true
					goto deliver
				}
				pending.absorb(ev, filter)
			case <-timer.C:
				goto deliver
			}
		}

	deliver:
		if closed || w.stopped.Load() {
			return
		}
		if !pending.isEmpty() {
			batch := pending.intoBatch(filter)
			if len(batch) > 0 && onChange != nil && !w.stopped.Load() {
				onChange(batch)
			}
		}
	}
}
