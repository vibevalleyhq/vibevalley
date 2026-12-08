//go:build !darwin

package vfs

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"

	"vibevalley.dev/vibevalley/kit/core"
)

type fsnotifyBackend struct {
	watcher   *fsnotify.Watcher
	rawCh     chan rawWatchEvent
	closeOnce sync.Once
	doneCh    chan struct{}
}

func startPlatformWatch(canonicalRoot, linkedGit string, rawCh chan rawWatchEvent) (watchBackend, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, watchErr(err)
	}

	if err := addRecursiveDirs(w, canonicalRoot); err != nil {
		_ = w.Close()
		return nil, watchErr(err)
	}

	// Watch .git root and .git/refs for git state notifications.
	dotGit := filepath.Join(canonicalRoot, ".git")
	if st, err := os.Stat(dotGit); err == nil && st.IsDir() {
		_ = w.Add(dotGit)
		refsDir := filepath.Join(dotGit, "refs")
		if rst, err := os.Stat(refsDir); err == nil && rst.IsDir() {
			_ = addGitRefsDirs(w, refsDir)
		}
	}

	if linkedGit != "" {
		_ = w.Add(linkedGit)
	}

	b := &fsnotifyBackend{
		watcher: w,
		rawCh:   rawCh,
		doneCh:  make(chan struct{}),
	}
	tasks := core.NewTaskGroup(context.Background())
	tasks.Go("vfs-fsnotify-pump", func(context.Context) {
		b.pump()
	})
	return b, nil
}

func addRecursiveDirs(w *fsnotify.Watcher, root string) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != root {
			name := d.Name()
			if name == ".git" || name == "node_modules" {
				return filepath.SkipDir
			}
			if strings.HasPrefix(name, "target") {
				if st, serr := os.Stat(filepath.Join(path, "CACHEDIR.TAG")); serr == nil && !st.IsDir() {
					return filepath.SkipDir
				}
			}
		}
		return w.Add(path)
	})
}

func addGitRefsDirs(w *fsnotify.Watcher, refsDir string) error {
	return filepath.WalkDir(refsDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if d.Name() == "vibevalley" {
			return filepath.SkipDir
		}
		_ = w.Add(path)
		return nil
	})
}

func (b *fsnotifyBackend) pump() {
	defer close(b.doneCh)
	defer close(b.rawCh)
	for {
		select {
		case ev, ok := <-b.watcher.Events:
			if !ok {
				return
			}
			// Auto-watch newly created subdirectories so recursive watching stays live.
			if ev.Op&(fsnotify.Create|fsnotify.Rename) != 0 {
				if st, err := os.Stat(ev.Name); err == nil && st.IsDir() {
					base := filepath.Base(ev.Name)
					if base != ".git" && base != "node_modules" {
						_ = addRecursiveDirs(b.watcher, ev.Name)
					}
				}
			}
			appeared := ev.Op&(fsnotify.Create|fsnotify.Rename) != 0
			b.rawCh <- rawWatchEvent{
				path:     ev.Name,
				appeared: appeared,
			}
		case _, ok := <-b.watcher.Errors:
			if !ok {
				return
			}
			b.rawCh <- rawWatchEvent{rescan: true}
		}
	}
}

func (b *fsnotifyBackend) close() error {
	var err error
	b.closeOnce.Do(func() {
		err = b.watcher.Close()
		<-b.doneCh
	})
	return err
}
