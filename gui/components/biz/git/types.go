package git

import "strings"

// BranchItem is a strictly comparable Git branch entry.
type BranchItem struct {
	Name     string
	Current  bool
	Remote   bool
	Upstream string
}

// WorktreeItem is a strictly comparable Git worktree entry.
type WorktreeItem struct {
	Path   string
	Branch string
	Main   bool
}

// CommitItem is a strictly comparable Git commit summary entry.
type CommitItem struct {
	Hash      string
	ShortHash string
	Subject   string
	Author    string
	RelTime   string
}

// ChangeItem is a strictly comparable Git working-tree file change entry.
type ChangeItem struct {
	Path    string
	Status  string
	Staged  bool
	Added   int
	Removed int
}

// PartitionChanges splits changes into Staged, Unstaged, and Untracked slices.
func PartitionChanges(changes []ChangeItem) (staged, unstaged, untracked []ChangeItem) {
	for _, ch := range changes {
		switch {
		case ch.Staged:
			staged = append(staged, ch)
		case ch.Status == "?" || ch.Status == "??":
			untracked = append(untracked, ch)
		default:
			unstaged = append(unstaged, ch)
		}
	}
	return staged, unstaged, untracked
}

func sanitizeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "item"
	}
	return out
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen]) + "…"
}
