package vfs

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"vibevalley.dev/vibevalley/pkg/core"
)

// WalkOptions configures parallel gitignore-aware directory traversal.
type WalkOptions struct {
	// MaxDepth limits traversal depth below root (0 = unlimited, 1 = direct children).
	MaxDepth int
	// MaxFileSize skips files larger than this size in bytes (0 = unlimited).
	MaxFileSize int64
	// SkipBinary skips files containing NUL bytes in their first 8 KiB.
	SkipBinary bool
	// IncludeIgnored disables .gitignore filtering when true (.git is still excluded).
	IncludeIgnored bool
	// IncludeDirs invokes the callback for directories in addition to files.
	IncludeDirs bool
	// ExcludeDirs lists directory basenames to prune during traversal.
	ExcludeDirs []string
	// Concurrency overrides the worker goroutine count (0 = min(NumCPU, 8)).
	Concurrency int
}

// WalkEntry describes a visited entry during Walk.
type WalkEntry struct {
	Path    string
	RelPath string // '/'-separated relative to root
	Name    string
	Kind    EntryKind
	Depth   int
	Size    int64
}

type walkTask struct {
	dir     string
	relRoot string // '/'-separated relative to root
	relBase string // '/'-separated relative to ignore baseAnchor
	depth   int
	stack   *ignoreStack
}

// Walk traverses root in parallel honoring .gitignore rules and excluding .git.
// The callback fn may be invoked concurrently from multiple goroutines; returning
// false stops traversal early.
func Walk(root string, opts WalkOptions, fn func(WalkEntry) bool) error {
	st, err := os.Stat(root)
	if err != nil {
		return ioErr(root, err)
	}
	if !st.IsDir() {
		return ioErr(root, "not a directory")
	}

	absRoot, err := filepath.Abs(root)
	if err != nil {
		absRoot = root
	}

	var initStack *ignoreStack
	baseAnchor := absRoot
	if !opts.IncludeIgnored {
		initStack, baseAnchor = buildInitialIgnoreStack(root, root)
	}
	initRelBase := ""
	if rel, err := filepath.Rel(baseAnchor, absRoot); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		initRelBase = filepath.ToSlash(rel)
	}

	excludeSet := make(map[string]struct{}, len(opts.ExcludeDirs))
	for _, d := range opts.ExcludeDirs {
		excludeSet[d] = struct{}{}
	}

	workers := opts.Concurrency
	if workers <= 0 {
		workers = min(max(runtime.NumCPU(), 1), 8)
	}

	w := &walker{
		opts:       opts,
		excludeSet: excludeSet,
		fn:         fn,
		queue:      []walkTask{{dir: root, relRoot: "", relBase: initRelBase, depth: 0, stack: initStack}},
	}
	w.cond = sync.NewCond(&w.mu)

	tasks := core.NewTaskGroup(context.Background())
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		tasks.Go("vfs-walk", func(context.Context) {
			defer wg.Done()
			w.runWorker()
		})
	}
	wg.Wait()
	return nil
}

type walker struct {
	opts       WalkOptions
	excludeSet map[string]struct{}
	fn         func(WalkEntry) bool
	mu         sync.Mutex
	cond       *sync.Cond
	queue      []walkTask
	active     int
	stopped    atomic.Bool
}

func (w *walker) push(task walkTask) {
	w.mu.Lock()
	w.queue = append(w.queue, task)
	w.cond.Signal()
	w.mu.Unlock()
}

func (w *walker) pop() (walkTask, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for {
		if w.stopped.Load() {
			return walkTask{}, false
		}
		if len(w.queue) > 0 {
			t := w.queue[len(w.queue)-1]
			w.queue = w.queue[:len(w.queue)-1]
			w.active++
			return t, true
		}
		if w.active == 0 {
			return walkTask{}, false
		}
		w.cond.Wait()
	}
}

func (w *walker) doneTask() {
	w.mu.Lock()
	w.active--
	if w.active == 0 && len(w.queue) == 0 {
		w.cond.Broadcast()
	}
	w.mu.Unlock()
}

func (w *walker) stop() {
	w.stopped.Store(true)
	w.mu.Lock()
	w.cond.Broadcast()
	w.mu.Unlock()
}

func (w *walker) runWorker() {
	for {
		task, ok := w.pop()
		if !ok {
			return
		}
		w.processDir(task)
	}
}

func (w *walker) processDir(task walkTask) {
	defer w.doneTask()
	if w.stopped.Load() {
		return
	}
	entries, err := os.ReadDir(task.dir)
	if err != nil {
		return
	}
	nextDepth := task.depth + 1
	for _, de := range entries {
		if w.stopped.Load() {
			return
		}
		if !w.processEntry(task, de, nextDepth) {
			return
		}
	}
}

func (w *walker) processEntry(task walkTask, de os.DirEntry, nextDepth int) bool {
	name := de.Name()
	if name == ".git" {
		return true
	}
	kind := entryKindOf(de.Type())
	isDir := kind == EntryDir
	if isDir {
		if _, excluded := w.excludeSet[name]; excluded {
			return true
		}
	}
	relRoot := name
	if task.relRoot != "" {
		relRoot = task.relRoot + "/" + name
	}
	relBase := name
	if task.relBase != "" {
		relBase = task.relBase + "/" + name
	}
	if !w.opts.IncludeIgnored && task.stack != nil && task.stack.isIgnored(relBase, isDir) {
		return true
	}
	fullPath := filepath.Join(task.dir, name)
	if isDir {
		return w.processSubdir(task, fullPath, relRoot, relBase, name, nextDepth)
	}
	var fileSize int64
	if w.opts.MaxFileSize > 0 {
		if info, err := de.Info(); err == nil {
			fileSize = info.Size()
			if fileSize > w.opts.MaxFileSize {
				return true
			}
		}
	}
	if w.opts.SkipBinary && kind == EntryFile && isBinaryFile(fullPath) {
		return true
	}
	if !w.fn(WalkEntry{
		Path:    fullPath,
		RelPath: relRoot,
		Name:    name,
		Kind:    kind,
		Depth:   nextDepth,
		Size:    fileSize,
	}) {
		w.stop()
		return false
	}
	return true
}

func (w *walker) processSubdir(task walkTask, fullPath, relRoot, relBase, name string, nextDepth int) bool {
	if w.opts.IncludeDirs && !w.fn(WalkEntry{
		Path:    fullPath,
		RelPath: relRoot,
		Name:    name,
		Kind:    EntryDir,
		Depth:   nextDepth,
	}) {
		w.stop()
		return false
	}
	if w.opts.MaxDepth != 0 && nextDepth >= w.opts.MaxDepth {
		return true
	}
	childStack := task.stack
	if !w.opts.IncludeIgnored {
		if rules := parseGitignoreFile(filepath.Join(fullPath, ".gitignore"), relBase); len(rules) > 0 {
			childStack = &ignoreStack{parent: task.stack, rules: rules}
		}
	}
	w.push(walkTask{
		dir:     fullPath,
		relRoot: relRoot,
		relBase: relBase,
		depth:   nextDepth,
		stack:   childStack,
	})
	return true
}

const sniffBytes = 8192

func entryKindOf(ft os.FileMode) EntryKind {
	switch {
	case ft.IsDir():
		return EntryDir
	case ft&os.ModeSymlink != 0:
		return EntrySymlink
	default:
		return EntryFile
	}
}

func isBinaryFile(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var buf [sniffBytes]byte
	n, _ := io.ReadFull(f, buf[:])
	return bytes.IndexByte(buf[:n], 0) >= 0
}

// ListDir returns the sorted direct children of dir (relative to root or absolute),
// honoring .gitignore hierarchy and never returning .git.
func ListDir(root, dir string, showIgnored bool) ([]Entry, error) {
	targetDir := dir
	if targetDir == "" {
		targetDir = root
	} else if !filepath.IsAbs(targetDir) {
		targetDir = filepath.Join(root, targetDir)
	}

	dirEntries, err := os.ReadDir(targetDir)
	if err != nil {
		return nil, ioErr(targetDir, err)
	}

	stack, baseAnchor := buildInitialIgnoreStack(root, targetDir)
	absTarget, err := filepath.Abs(targetDir)
	if err != nil {
		absTarget = targetDir
	}
	relTarget := ""
	if rel, err := filepath.Rel(baseAnchor, absTarget); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		relTarget = filepath.ToSlash(rel)
	}

	inherited := false
	if stack != nil && relTarget != "" {
		inherited = stack.isIgnoredOrParent(relTarget, true)
	}

	entries := make([]Entry, 0, len(dirEntries))
	for _, de := range dirEntries {
		name := de.Name()
		if name == ".git" {
			continue
		}
		kind := entryKindOf(de.Type())

		relChild := name
		if relTarget != "" {
			relChild = relTarget + "/" + name
		}
		ignored := inherited || (stack != nil && stack.isIgnored(relChild, kind == EntryDir))
		if ignored && !showIgnored {
			continue
		}
		entries = append(entries, Entry{
			Path:    filepath.Join(targetDir, name),
			Name:    name,
			Kind:    kind,
			Ignored: ignored,
			Hidden:  strings.HasPrefix(name, "."),
		})
	}

	slices.SortFunc(entries, func(a, b Entry) int {
		aIsDir := a.Kind == EntryDir
		bIsDir := b.Kind == EntryDir
		if aIsDir != bIsDir {
			if aIsDir {
				return -1
			}
			return 1
		}
		if c := cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return cmp.Compare(a.Name, b.Name)
	})
	return entries, nil
}
