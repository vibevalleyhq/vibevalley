package workspace

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const defaultRepoWatchDebounce = 250 * time.Millisecond

// RepoWatchOptions configures a directory-scoped RepoWatchService.
type RepoWatchOptions[T any] struct {
	// Inspect computes a fresh snapshot for canonicalDir. Required.
	Inspect func(ctx context.Context, canonicalDir string) T
	// OnUpdate is invoked whenever a refresh finishes for canonicalDir.
	OnUpdate func(canonicalDir string, snap T)
	// Debounce coalesces rapid filesystem events before scheduling a refresh.
	// Defaults to 250ms when <= 0.
	Debounce time.Duration
	// SyncMode executes refreshes synchronously and skips fsnotify watching.
	// Used by headless UI tests where platform.IsAppRunning() is false.
	SyncMode bool
	// DisableWatch disables fsnotify even in async mode.
	DisableWatch bool
}

type repoWatchEntry[T any] struct {
	snap     T
	loaded   bool
	loading  bool
	dirty    bool
	debounce *time.Timer
}

// RepoWatchService owns workspace-scoped repository snapshots keyed by canonical
// directory (repo root or active worktree path). Focusing a workspace activates
// filesystem and Git metadata watching for that directory while sharing a single
// immutable snapshot across every session and UI tab pointing at the same directory.
type RepoWatchService[T any] struct {
	inspect      func(ctx context.Context, canonicalDir string) T
	onUpdate     func(canonicalDir string, snap T)
	debounce     time.Duration
	syncMode     bool
	disableWatch bool

	tasks *kitcore.TaskGroup

	mu          sync.Mutex
	closed      bool
	focusedDir  string
	entries     map[string]*repoWatchEntry[T]
	watcher     *fsnotify.Watcher
	watchedDirs []string
}

// NewRepoWatchService constructs a new workspace-scoped RepoWatchService.
func NewRepoWatchService[T any](opts RepoWatchOptions[T]) *RepoWatchService[T] {
	debounce := opts.Debounce
	if debounce <= 0 {
		debounce = defaultRepoWatchDebounce
	}
	svc := &RepoWatchService[T]{
		inspect:      opts.Inspect,
		onUpdate:     opts.OnUpdate,
		debounce:     debounce,
		syncMode:     opts.SyncMode,
		disableWatch: opts.DisableWatch,
		tasks:        kitcore.NewTaskGroup(context.Background()),
		entries:      make(map[string]*repoWatchEntry[T]),
	}
	if !opts.SyncMode && !opts.DisableWatch {
		if w, err := fsnotify.NewWatcher(); err == nil {
			svc.watcher = w
			svc.tasks.Go("workspace.repo-watch", func(ctx context.Context) {
				svc.watchLoop(ctx, w)
			})
		}
	}
	return svc
}

// CanonicalRepoDir normalizes a workspace directory path for service keying.
func CanonicalRepoDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	clean := filepath.Clean(trimmed)
	if abs, err := filepath.Abs(clean); err == nil && abs != "" {
		return abs
	}
	return clean
}

// FocusedDir returns the currently focused canonical workspace directory.
func (s *RepoWatchService[T]) FocusedDir() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.focusedDir
}

// Snapshot returns the latest cached snapshot for dir without triggering I/O.
func (s *RepoWatchService[T]) Snapshot(dir string) (T, bool) {
	var zero T
	if s == nil {
		return zero, false
	}
	key := CanonicalRepoDir(dir)
	if key == "" {
		return zero, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entry := s.entries[key]
	if entry == nil || !entry.loaded {
		return zero, false
	}
	return entry.snap, true
}

// Focus switches active watching to dir and ensures its snapshot is hydrated.
// If dir already has a cached snapshot, it is returned immediately with zero
// redundant inspection; otherwise a single-flight load is triggered.
func (s *RepoWatchService[T]) Focus(dir string) (T, bool) {
	var zero T
	if s == nil {
		return zero, false
	}
	key := CanonicalRepoDir(dir)

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return zero, false
	}
	prevFocused := s.focusedDir
	s.focusedDir = key
	if key == "" {
		if prevFocused != "" {
			s.retargetWatcherLocked("")
		}
		s.mu.Unlock()
		return zero, false
	}
	if prevFocused != key {
		s.retargetWatcherLocked(key)
	}
	entry := s.ensureEntryLocked(key)
	if entry.loaded {
		snap := entry.snap
		s.mu.Unlock()
		return snap, true
	}
	shouldStart := s.markStartRefreshLocked(entry)
	s.mu.Unlock()

	if shouldStart {
		s.runRefresh(key, entry)
	}
	return s.Snapshot(key)
}

// Invalidate marks dir dirty and schedules a single-flight refresh.
// Concurrent invalidations while a refresh is running coalesce into one trailing pass.
func (s *RepoWatchService[T]) Invalidate(dir string) {
	if s == nil {
		return
	}
	key := CanonicalRepoDir(dir)
	if key == "" {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	entry := s.ensureEntryLocked(key)
	if entry.debounce != nil {
		entry.debounce.Stop()
		entry.debounce = nil
	}
	shouldStart := s.markStartRefreshLocked(entry)
	s.mu.Unlock()

	if shouldStart {
		s.runRefresh(key, entry)
	}
}

// RefreshFocused triggers a single-flight refresh of the currently focused workspace, if any.
func (s *RepoWatchService[T]) RefreshFocused() {
	if dir := s.FocusedDir(); dir != "" {
		s.Invalidate(dir)
	}
}

// Evict removes any cached snapshot and pending timer for dir.
func (s *RepoWatchService[T]) Evict(dir string) {
	if s == nil {
		return
	}
	key := CanonicalRepoDir(dir)
	if key == "" {
		return
	}
	s.mu.Lock()
	if entry := s.entries[key]; entry != nil {
		if entry.debounce != nil {
			entry.debounce.Stop()
			entry.debounce = nil
		}
		delete(s.entries, key)
	}
	if s.focusedDir == key {
		s.focusedDir = ""
		s.retargetWatcherLocked("")
	}
	s.mu.Unlock()
}

// Close stops watching, cancels pending debounce timers, and waits for active refreshes.
func (s *RepoWatchService[T]) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	s.focusedDir = ""
	for _, entry := range s.entries {
		if entry.debounce != nil {
			entry.debounce.Stop()
			entry.debounce = nil
		}
	}
	w := s.watcher
	s.watcher = nil
	s.watchedDirs = nil
	s.mu.Unlock()

	if w != nil {
		_ = w.Close()
	}
	_ = s.tasks.Shutdown(2 * time.Second)
}

func (s *RepoWatchService[T]) ensureEntryLocked(key string) *repoWatchEntry[T] {
	entry := s.entries[key]
	if entry == nil {
		entry = &repoWatchEntry[T]{}
		s.entries[key] = entry
	}
	return entry
}

func (s *RepoWatchService[T]) markStartRefreshLocked(entry *repoWatchEntry[T]) bool {
	if s.inspect == nil {
		return false
	}
	if entry.loading {
		entry.dirty = true
		return false
	}
	entry.loading = true
	entry.dirty = false
	return true
}

func (s *RepoWatchService[T]) runRefresh(key string, entry *repoWatchEntry[T]) {
	execLoop := func(ctx context.Context) {
		for {
			if ctx.Err() != nil {
				s.mu.Lock()
				entry.loading = false
				entry.dirty = false
				s.mu.Unlock()
				return
			}
			snap := s.inspect(ctx, key)
			s.mu.Lock()
			if s.closed {
				entry.loading = false
				entry.dirty = false
				s.mu.Unlock()
				return
			}
			entry.snap = snap
			entry.loaded = true
			again := entry.dirty
			if !again {
				entry.loading = false
			} else {
				entry.dirty = false
			}
			cb := s.onUpdate
			s.mu.Unlock()

			if cb != nil {
				cb(key, snap)
			}
			if !again {
				return
			}
		}
	}

	if s.syncMode {
		execLoop(context.Background())
		return
	}
	s.tasks.Go("workspace.repo-refresh", execLoop)
}

func (s *RepoWatchService[T]) scheduleDebouncedRefreshLocked(key string) {
	if s.closed || key == "" || key != s.focusedDir {
		return
	}
	entry := s.ensureEntryLocked(key)
	if entry.debounce != nil {
		entry.debounce.Reset(s.debounce)
		return
	}
	entry.debounce = time.AfterFunc(s.debounce, func() {
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return
		}
		if cur := s.entries[key]; cur != nil {
			cur.debounce = nil
		}
		stillFocused := s.focusedDir == key
		s.mu.Unlock()
		if stillFocused {
			s.Invalidate(key)
		}
	})
}

func (s *RepoWatchService[T]) retargetWatcherLocked(dir string) {
	if s.watcher == nil {
		return
	}
	for _, old := range s.watchedDirs {
		_ = s.watcher.Remove(old)
	}
	s.watchedDirs = nil
	if dir == "" {
		return
	}
	for _, target := range resolveRepoWatchDirs(dir) {
		if err := s.watcher.Add(target); err == nil {
			s.watchedDirs = append(s.watchedDirs, target)
		}
	}
}

func (s *RepoWatchService[T]) watchLoop(ctx context.Context, w *fsnotify.Watcher) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-w.Events:
			if !ok {
				return
			}
			if shouldIgnoreWatchEvent(ev) {
				continue
			}
			s.mu.Lock()
			focused := s.focusedDir
			if focused != "" {
				s.scheduleDebouncedRefreshLocked(focused)
			}
			s.mu.Unlock()
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
		}
	}
}

func shouldIgnoreWatchEvent(ev fsnotify.Event) bool {
	if ev.Op == fsnotify.Chmod {
		return true
	}
	base := filepath.Base(ev.Name)
	if base == ".DS_Store" || base == "COMMIT_EDITMSG" || strings.HasSuffix(base, ".lock") {
		return true
	}
	slashed := filepath.ToSlash(ev.Name)
	if strings.Contains(slashed, "/.git/objects") || strings.Contains(slashed, "/.git/logs") {
		return true
	}
	return false
}

// resolveRepoWatchDirs returns the workspace root and its Git metadata directories
// (handling both standard `.git/` directories and worktree `.git` gitdir files).
func resolveRepoWatchDirs(dir string) []string {
	var dirs []string
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		dirs = append(dirs, dir)
	} else {
		return nil
	}
	gitEntry := filepath.Join(dir, ".git")
	st, err := os.Stat(gitEntry)
	if err != nil {
		return dirs
	}
	gitDir := ""
	if st.IsDir() {
		gitDir = gitEntry
	} else {
		raw, rErr := os.ReadFile(gitEntry)
		if rErr == nil {
			line := strings.TrimSpace(string(raw))
			if target, ok := strings.CutPrefix(line, "gitdir:"); ok {
				target = strings.TrimSpace(target)
				if !filepath.IsAbs(target) {
					target = filepath.Join(dir, target)
				}
				gitDir = filepath.Clean(target)
			}
		}
	}
	if gitDir != "" {
		if gst, gErr := os.Stat(gitDir); gErr == nil && gst.IsDir() {
			dirs = append(dirs, gitDir)
			refsHeads := filepath.Join(gitDir, "refs", "heads")
			if rst, rErr := os.Stat(refsHeads); rErr == nil && rst.IsDir() {
				dirs = append(dirs, refsHeads)
			}
		}
	}
	return dirs
}
