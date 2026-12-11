package motion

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

// Watcher monitors a motion project directory for .ts/.tsx edits and triggers
// debounced hot-reloads without interrupting Studio playback.
type Watcher struct {
	fw      *fsnotify.Watcher
	tasks   *kitcore.TaskGroup
	closeMu sync.Mutex
	closed  bool
}

// WatchProject watches dir (and scenes/ if present) and invokes onReload with the freshly
// compiled *Project (or compile error) whenever a .ts/.tsx/.js/.jsx file changes.
func WatchProject(dir string, onReload func(proj *Project, err error)) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	_ = fw.Add(dir)
	for _, sub := range []string{"scenes", "components", "nodes", "src"} {
		p := filepath.Join(dir, sub)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			_ = fw.Add(p)
		}
	}

	tg := kitcore.NewTaskGroup(context.Background())
	w := &Watcher{fw: fw, tasks: tg}
	tg.Go("motion-watch", func(ctx context.Context) {
		var timer *time.Timer
		var timerC <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				if timer != nil {
					timer.Stop()
				}
				return
			case ev, ok := <-fw.Events:
				if !ok {
					return
				}
				ext := strings.ToLower(filepath.Ext(ev.Name))
				if ext != ".tsx" && ext != ".ts" && ext != ".jsx" && ext != ".js" {
					continue
				}
				if timer != nil {
					timer.Stop()
				}
				timer = time.NewTimer(45 * time.Millisecond)
				timerC = timer.C
			case <-timerC:
				timerC = nil
				proj, rErr := OpenProjectContext(ctx, dir)
				if ctx.Err() == nil && onReload != nil {
					onReload(proj, rErr)
				}
			case _, ok := <-fw.Errors:
				if !ok {
					return
				}
			}
		}
	})
	return w, nil
}

// Close stops watching and releases the fsnotify descriptor.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.closeMu.Lock()
	if w.closed {
		w.closeMu.Unlock()
		return
	}
	w.closed = true
	w.closeMu.Unlock()
	_ = w.tasks.Shutdown(time.Second)
	_ = w.fw.Close()
}
