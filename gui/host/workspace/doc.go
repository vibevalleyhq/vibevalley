// Package workspace owns desktop workspace host capabilities:
//   - Session-centric project Layout persistence via internal/store/client (SQLite state.db)
//   - Directory-scoped RepoWatchService with fsnotify debouncing and single-flight snapshots
//   - Local Git repository inspection, diffing, staging, branching, and commits
//   - Interactive OS PTY terminal handles (mygo/plugins/terminal) and terminal file-link resolution
//
// Concurrency: Store, RepoWatchService, and PTYHandle synchronize internal state via mutexes
// and are safe across background worker goroutines and the MyGo UI main thread.
// Callers own Close() lifecycle on Store, RepoWatchService, and PTYHandle instances.
package workspace
