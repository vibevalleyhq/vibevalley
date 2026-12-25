package git

import (
	"time"
)

// ChangeKind classifies a single file change in the Git index or worktree.
type ChangeKind string

const (
	Unmodified  ChangeKind = "unmodified"
	Modified    ChangeKind = "modified"
	Added       ChangeKind = "added"
	Deleted     ChangeKind = "deleted"
	Renamed     ChangeKind = "renamed"
	Copied      ChangeKind = "copied"
	TypeChanged ChangeKind = "type_changed"
	Conflicted  ChangeKind = "conflicted"
	Untracked   ChangeKind = "untracked"
	Ignored     ChangeKind = "ignored"
)

// StatusEntry describes one path entry parsed from `git status --porcelain=v2`.
type StatusEntry struct {
	Path     string     `json:"path"`
	OrigPath string     `json:"origPath,omitempty"`
	Index    ChangeKind `json:"index"`
	Worktree ChangeKind `json:"worktree"`
}

// Status is the parsed result of `git status --porcelain=v2 --branch -z`.
type Status struct {
	Head     string        `json:"head,omitempty"`
	Branch   string        `json:"branch,omitempty"`
	Upstream string        `json:"upstream,omitempty"`
	Ahead    int           `json:"ahead"`
	Behind   int           `json:"behind"`
	Entries  []StatusEntry `json:"entries"`
}

// Worktree describes a Git worktree discovered on disk for a repository.
type Worktree struct {
	Path         string
	ResolvedPath string
	Branch       string
	Main         bool
	Changed      int
	Ahead        int
	Behind       int
}

// Change describes one staged, unstaged, or untracked working-tree change.
type Change struct {
	Path    string
	Status  string // "M" | "A" | "D" | "R" | "C" | "T" | "U"
	Added   int
	Removed int
	Staged  bool
}

// Branch describes a local or remote Git branch discovered in a repository.
type Branch struct {
	Name     string
	Current  bool
	Upstream string
	Remote   bool
}

// Commit describes one commit entry in the Git log.
type Commit struct {
	Hash          string
	ShortHash     string
	Subject       string
	Author        string
	CommittedAtMs int64
}

// Snapshot holds the local Git status, branches, commits, and worktrees of a repository.
type Snapshot struct {
	IsRepo      bool
	Branch      string
	Commits     int64
	Ahead       int
	Behind      int
	Worktrees   []Worktree
	Changes     []Change
	Branches    []Branch
	CommitsList []Commit
	Error       string
}

// Repo provides bounded, context-aware Git operations scoped to a repository directory.
// All fields are unexported; construct via Open and override timeout via WithTimeout.
type Repo struct {
	dir     string
	timeout time.Duration
}

// Open returns a Repo handle rooted at dir with the default 3s subprocess timeout.
func Open(dir string) Repo {
	return openRepo(dir)
}

// ParsePorcelainV2Z parses NUL-delimited output from `git status --porcelain=v2 --branch -z`.
func ParsePorcelainV2Z(output []byte) (Status, error) {
	return parsePorcelainV2Z(output)
}
