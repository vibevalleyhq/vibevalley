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

type walkRunner struct {
	opts       WalkOptions
	excludeSet map[string]struct{}
	fn         func(WalkEntry) bool

	mu      sync.Mutex
	cond    *sync.Cond
	queue   []walkTask
	active  int
	stopped atomic.Bool
}

func newWalkRunner(root string, opts WalkOptions, fn func(WalkEntry) bool) *walkRunner {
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

	r := &walkRunner{
		opts:       opts,
		excludeSet: excludeSet,
		fn:         fn,
		queue:      []walkTask{{dir: root, relRoot: "", relBase: initRelBase, depth: 0, stack: initStack}},
	}
	r.cond = sync.NewCond(&r.mu)
	return r
}

func (r *walkRunner) push(task walkTask) {
	r.mu.Lock()
	r.queue = append(r.queue, task)
	r.cond.Signal()
	r.mu.Unlock()
}

func (r *walkRunner) pop() (walkTask, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for {
		if r.stopped.Load() {
			return walkTask{}, false
		}
		if len(r.queue) > 0 {
			t := r.queue[len(r.queue)-1]
			r.queue = r.queue[:len(r.queue)-1]
			r.active++
			return t, true
		}
		if r.active == 0 {
			return walkTask{}, false
		}
		r.cond.Wait()
	}
}

func (r *walkRunner) doneTask() {
	r.mu.Lock()
	r.active--
	if r.active == 0 && len(r.queue) == 0 {
		r.cond.Broadcast()
	}
	r.mu.Unlock()
}

func (r *walkRunner) stop() {
	r.stopped.Store(true)
	r.mu.Lock()
	r.cond.Broadcast()
	r.mu.Unlock()
}

func (r *walkRunner) runWorker() {
	for {
		task, ok := r.pop()
		if !ok {
			return
		}
		r.processDir(task)
	}
}

func (r *walkRunner) processDir(task walkTask) {
	defer r.doneTask()
	if r.stopped.Load() {
		return
	}
	entries, err := os.ReadDir(task.dir)
	if err != nil {
		return
	}
	nextDepth := task.depth + 1
	for _, de := range entries {
		if r.stopped.Load() {
			return
		}
		if !r.processEntry(task, de, nextDepth) {
			return
		}
	}
}

func (r *walkRunner) processEntry(task walkTask, de os.DirEntry, nextDepth int) bool {
	name := de.Name()
	if name == ".git" {
		return true
	}
	kind := entryKindOf(de.Type())
	isDir := kind == EntryDir
	if isDir {
		if _, excluded := r.excludeSet[name]; excluded {
			return true
		}
	}

	relRoot := joinWalkRel(task.relRoot, name)
	relBase := joinWalkRel(task.relBase, name)
	if !r.opts.IncludeIgnored && task.stack != nil && task.stack.isIgnored(relBase, isDir) {
		return true
	}

	fullPath := filepath.Join(task.dir, name)
	if isDir {
		return r.processDirEntry(task, fullPath, relRoot, relBase, name, nextDepth)
	}
	return r.processFileEntry(de, fullPath, relRoot, name, kind, nextDepth)
}

func (r *walkRunner) processDirEntry(task walkTask, fullPath, relRoot, relBase, name string, nextDepth int) bool {
	if r.opts.IncludeDirs {
		entry := WalkEntry{Path: fullPath, RelPath: relRoot, Name: name, Kind: EntryDir, Depth: nextDepth}
		if !r.fn(entry) {
			r.stop()
			return false
		}
	}
	if r.opts.MaxDepth == 0 || nextDepth < r.opts.MaxDepth {
		childStack := r.childIgnoreStack(task.stack, fullPath, relBase)
		r.push(walkTask{dir: fullPath, relRoot: relRoot, relBase: relBase, depth: nextDepth, stack: childStack})
	}
	return true
}

func (r *walkRunner) childIgnoreStack(parent *ignoreStack, fullPath, relBase string) *ignoreStack {
	if r.opts.IncludeIgnored {
		return parent
	}
	if rules := parseGitignoreFile(filepath.Join(fullPath, ".gitignore"), relBase); len(rules) > 0 {
		return &ignoreStack{parent: parent, rules: rules}
	}
	return parent
}

func (r *walkRunner) processFileEntry(de os.DirEntry, fullPath, relRoot, name string, kind EntryKind, nextDepth int) bool {
	var fileSize int64
	if r.opts.MaxFileSize > 0 {
		if info, err := de.Info(); err == nil {
			fileSize = info.Size()
			if fileSize > r.opts.MaxFileSize {
				return true
			}
		}
	}
	if r.opts.SkipBinary && kind == EntryFile && isBinaryFile(fullPath) {
		return true
	}
	entry := WalkEntry{Path: fullPath, RelPath: relRoot, Name: name, Kind: kind, Depth: nextDepth, Size: fileSize}
	if !r.fn(entry) {
		r.stop()
		return false
	}
	return true
}

func joinWalkRel(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "/" + name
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

	runner := newWalkRunner(root, opts, fn)
	workers := opts.Concurrency
	if workers <= 0 {
		workers = min(max(runtime.NumCPU(), 1), 8)
	}

	tasks := core.NewTaskGroup(context.Background())
	var wg sync.WaitGroup
	wg.Add(workers)
	for range workers {
		tasks.Go("vfs-walk", func(context.Context) {
			defer wg.Done()
			runner.runWorker()
		})
	}
	wg.Wait()
	return nil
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
