package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// GitChange classifies a single file change in index or worktree.
type GitChange string

const (
	GitUnmodified  GitChange = "unmodified"
	GitModified    GitChange = "modified"
	GitAdded       GitChange = "added"
	GitDeleted     GitChange = "deleted"
	GitRenamed     GitChange = "renamed"
	GitCopied      GitChange = "copied"
	GitTypeChanged GitChange = "type_changed"
	GitConflicted  GitChange = "conflicted"
	GitUntracked   GitChange = "untracked"
	GitIgnored     GitChange = "ignored"
)

// GitStatusEntry describes one path entry from git status --porcelain=v2.
type GitStatusEntry struct {
	Path     string    `json:"path"`
	OrigPath string    `json:"origPath,omitempty"`
	Index    GitChange `json:"index"`
	Worktree GitChange `json:"worktree"`
}

// GitStatus is the parsed output of `git status --porcelain=v2 --branch -z`.
type GitStatus struct {
	Head     string           `json:"head,omitempty"`
	Branch   string           `json:"branch,omitempty"`
	Upstream string           `json:"upstream,omitempty"`
	Ahead    int              `json:"ahead"`
	Behind   int              `json:"behind"`
	Entries  []GitStatusEntry `json:"entries"`
}

// IsClean reports whether there are no tracked or untracked entries.
func (s GitStatus) IsClean() bool {
	return len(s.Entries) == 0
}

func parseGitChange(code byte) GitChange {
	switch code {
	case 'M':
		return GitModified
	case 'A':
		return GitAdded
	case 'D':
		return GitDeleted
	case 'R':
		return GitRenamed
	case 'C':
		return GitCopied
	case 'T':
		return GitTypeChanged
	case 'U':
		return GitConflicted
	default:
		return GitUnmodified
	}
}

func nthSpaceField(record []byte, fields int) (string, error) {
	parts := bytes.SplitN(record, []byte{' '}, fields)
	if len(parts) < fields {
		return "", fmt.Errorf("malformed git status record: %q", string(record))
	}
	return string(parts[fields-1]), nil
}

// ParsePorcelainV2Z parses the NUL-delimited output of `git status --porcelain=v2 --branch -z`.
func ParsePorcelainV2Z(output []byte) (GitStatus, error) {
	var st GitStatus
	records := bytes.Split(output, []byte{0})
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if len(rec) == 0 {
			continue
		}
		switch rec[0] {
		case '#':
			parts := strings.SplitN(string(rec), " ", 3)
			if len(parts) < 3 {
				continue
			}
			key, val := parts[1], parts[2]
			switch key {
			case "branch.oid":
				if val != "(initial)" {
					st.Head = val
				}
			case "branch.head":
				if val != "(detached)" {
					st.Branch = val
				}
			case "branch.upstream":
				st.Upstream = val
			case "branch.ab":
				for p := range strings.SplitSeq(val, " ") {
					if after, ok := strings.CutPrefix(p, "+"); ok {
						if n, err := strconv.Atoi(after); err == nil {
							st.Ahead = n
						}
					} else if after, ok := strings.CutPrefix(p, "-"); ok {
						if n, err := strconv.Atoi(after); err == nil {
							st.Behind = n
						}
					}
				}
			}
		case '1':
			if len(rec) < 5 || rec[1] != ' ' || rec[4] != ' ' {
				return st, fmt.Errorf("malformed git status 1-record: %q", string(rec))
			}
			p, err := nthSpaceField(rec, 9)
			if err != nil {
				return st, err
			}
			st.Entries = append(st.Entries, GitStatusEntry{
				Path:     p,
				Index:    parseGitChange(rec[2]),
				Worktree: parseGitChange(rec[3]),
			})
		case '2':
			if len(rec) < 5 || rec[1] != ' ' || rec[4] != ' ' {
				return st, fmt.Errorf("malformed git status 2-record: %q", string(rec))
			}
			p, err := nthSpaceField(rec, 10)
			if err != nil {
				return st, err
			}
			if i+1 >= len(records) {
				return st, errors.New("rename record without origin path")
			}
			i++
			orig := string(records[i])
			st.Entries = append(st.Entries, GitStatusEntry{
				Path:     p,
				OrigPath: orig,
				Index:    parseGitChange(rec[2]),
				Worktree: parseGitChange(rec[3]),
			})
		case 'u':
			p, err := nthSpaceField(rec, 11)
			if err != nil {
				return st, err
			}
			st.Entries = append(st.Entries, GitStatusEntry{
				Path:     p,
				Index:    GitConflicted,
				Worktree: GitConflicted,
			})
		case '?', '!':
			path := ""
			if len(rec) >= 2 {
				path = string(rec[2:])
			}
			wt := GitUntracked
			if rec[0] == '!' {
				wt = GitIgnored
			}
			st.Entries = append(st.Entries, GitStatusEntry{
				Path:     path,
				Index:    GitUnmodified,
				Worktree: wt,
			})
		}
	}
	return st, nil
}

// GitRepo provides bounded, context-aware Git subprocess helpers scoped to a repository directory.
type GitRepo struct {
	Dir     string
	Timeout time.Duration
}

// NewGitRepo returns a GitRepo helper rooted at dir with a default 30s timeout.
func NewGitRepo(dir string) GitRepo {
	return GitRepo{
		Dir:     dir,
		Timeout: 30 * time.Second,
	}
}

func (g GitRepo) cmd(args ...string) *CommandBuilder {
	t := g.Timeout
	if t <= 0 {
		t = 30 * time.Second
	}
	return Command("git", args...).
		Dir(g.Dir).
		Env("GIT_TERMINAL_PROMPT", "0").
		Timeout(t)
}

// Status runs `git status --porcelain=v2 --branch -z` and parses the result.
func (g GitRepo) Status(ctx context.Context) (GitStatus, error) {
	out, err := g.cmd("status", "--porcelain=v2", "--branch", "-z").Run(ctx)
	if err != nil {
		return GitStatus{}, err
	}
	return ParsePorcelainV2Z(out.Stdout)
}

// StatusShort runs `git status --short`.
func (g GitRepo) StatusShort(ctx context.Context) (string, error) {
	return g.cmd("status", "--short").Stdout(ctx)
}

// TopLevel returns the repository root directory via `git rev-parse --show-toplevel`.
func (g GitRepo) TopLevel(ctx context.Context) (string, error) {
	out, err := g.cmd("rev-parse", "--show-toplevel").Stdout(ctx)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

// HeadOID returns the current HEAD commit SHA, or empty string on an unborn branch.
func (g GitRepo) HeadOID(ctx context.Context) (string, error) {
	out, err := g.cmd("rev-parse", "--verify", "HEAD").Output(ctx)
	if err != nil {
		return "", err
	}
	if !out.Success() {
		return "", nil
	}
	return strings.TrimSpace(out.StdoutString()), nil
}

// CurrentBranch returns the active branch name, or empty string if detached.
func (g GitRepo) CurrentBranch(ctx context.Context) (string, error) {
	out, err := g.cmd("symbolic-ref", "--short", "-q", "HEAD").Output(ctx)
	if err != nil {
		return "", err
	}
	if !out.Success() {
		return "", nil
	}
	return strings.TrimSpace(out.StdoutString()), nil
}

// Diff returns unified diff output (staged when cached is true).
func (g GitRepo) Diff(ctx context.Context, cached bool, paths ...string) (string, error) {
	args := []string{"diff"}
	if cached {
		args = append(args, "--cached")
	}
	if len(paths) > 0 {
		args = append(args, "--")
		args = append(args, paths...)
	}
	return g.cmd(args...).Stdout(ctx)
}
