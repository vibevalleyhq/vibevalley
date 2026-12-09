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
