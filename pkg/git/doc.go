// Package git implements VibeValley's Ring-0 Git repository deep module:
// bounded-timeout subprocess execution, NUL-delimited porcelain v2 parsing,
// workspace snapshots, diffs, staging, branching, commits, and initialization.
//
// Concurrency: Repo is an immutable value holding only directory and timeout
// configuration; its methods are safe to call concurrently across goroutines.
// Every subprocess call runs with GIT_TERMINAL_PROMPT=0, LC_ALL=C, and a
// bounded timeout (default 3s) so callers never hang on interactive prompts.
package git
