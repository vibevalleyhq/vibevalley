package core

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DetailKind distinguishes Issue and Note workbench detail routes.
type DetailKind string

const (
	DetailKindIssue DetailKind = "issue"
	DetailKindNote  DetailKind = "note"
)

// DetailMarkdown is a rendered Markdown detail document with title and badge.
type DetailMarkdown struct {
	Title    string
	Badge    *string
	Markdown string
}

// ParseDetailRoute parses a workbench detail route (`/issues/<id>` or `/notes/<id>`),
// stripping query parameters and hashes.
func ParseDetailRoute(route string) (DetailKind, string, bool) {
	trimmed := strings.TrimSpace(route)
	withoutQuery := trimmed
	if idx := strings.IndexByte(trimmed, '?'); idx >= 0 {
		withoutQuery = trimmed[:idx]
	}
	withoutQuery = strings.TrimRight(withoutQuery, "/")

	if rest, ok := strings.CutPrefix(withoutQuery, "/issues/"); ok {
		rest = strings.TrimLeft(strings.TrimSpace(rest), "#")
		id := rest
		if idx := strings.IndexByte(rest, '#'); idx >= 0 {
			id = rest[:idx]
		}
		id = strings.TrimRight(strings.TrimSpace(id), "/")
		if id != "" && !strings.Contains(id, "/") {
			return DetailKindIssue, id, true
		}
	}
	if rest, ok := strings.CutPrefix(withoutQuery, "/notes/"); ok {
		id := rest
		if idx := strings.IndexByte(rest, '#'); idx >= 0 {
			id = rest[:idx]
		}
		id = strings.TrimRight(strings.TrimSpace(id), "/")
		if id != "" && !strings.Contains(id, "/") {
			return DetailKindNote, id, true
		}
	}
	return "", "", false
}

// CanonicalDetailRoute normalizes a detail route to its canonical deduplication key
// (`/issues/<id>` or `/notes/<id>`).
func CanonicalDetailRoute(route string) (string, bool) {
	kind, id, ok := ParseDetailRoute(route)
	if !ok {
		return "", false
	}
	switch kind {
	case DetailKindIssue:
		return "/issues/" + id, true
	case DetailKindNote:
		return "/notes/" + id, true
	default:
		return "", false
	}
}

func issueStatusDebugName(s protocol.IssueStatus) string {
	switch s {
	case protocol.IssueStatusBacklog:
		return "Backlog"
	case protocol.IssueStatusTodo:
		return "Todo"
	case protocol.IssueStatusInProgress:
		return "InProgress"
	case protocol.IssueStatusInReview:
		return "InReview"
	case protocol.IssueStatusDone:
		return "Done"
	case protocol.IssueStatusCanceled:
		return "Canceled"
	default:
		return string(s)
	}
}

func priorityDebugName(p protocol.Priority) string {
	switch p {
	case protocol.PriorityUrgent:
		return "Urgent"
	case protocol.PriorityHigh:
		return "High"
	case protocol.PriorityMedium:
		return "Medium"
	case protocol.PriorityLow:
		return "Low"
	default:
		return string(p)
	}
}

// FormatIssueMarkdown renders an Issue into a Markdown detail document with title and status badge.
func FormatIssueMarkdown(issue protocol.Issue) DetailMarkdown {
	title := fmt.Sprintf("#%d %s", issue.Number, issue.Title)
	statusStr := issueStatusDebugName(issue.Status)
	badge := statusStr
	var md strings.Builder
	fmt.Fprintf(&md, "# #%d %s\n\n", issue.Number, issue.Title)
	meta := []string{
		fmt.Sprintf("Status: `%s`", statusStr),
		fmt.Sprintf("Priority: `%s`", priorityDebugName(issue.Priority)),
	}
	if issue.Repo != nil && *issue.Repo != "" {
		meta = append(meta, fmt.Sprintf("Repo: `%s`", *issue.Repo))
	}
	if issue.AssignedAgent != nil && *issue.AssignedAgent != "" {
		meta = append(meta, fmt.Sprintf("Assignee: `%s`", *issue.AssignedAgent))
	}
	md.WriteString(strings.Join(meta, " · "))
	md.WriteString("\n\n---\n\n")
	if desc := strings.TrimSpace(issue.Description); desc != "" {
		md.WriteString(desc)
		md.WriteByte('\n')
	} else {
		md.WriteString("_No description._\n")
	}
	if len(issue.Questions) > 0 {
		md.WriteString("\n## Questions\n\n")
		for _, q := range issue.Questions {
			fmt.Fprintf(&md, "- %s\n", q.Question)
		}
	}
	if len(issue.Findings) > 0 {
		md.WriteString("\n## Findings\n\n")
		for _, f := range issue.Findings {
			fmt.Fprintf(&md, "- %s\n", f.Text)
		}
	}
	return DetailMarkdown{
		Title:    title,
		Badge:    &badge,
		Markdown: md.String(),
	}
}

// FormatNoteMarkdown renders a Note into a Markdown detail document.
// For NoteTypeDoc, callers pass the already-projected doc body in docBody; for other
// note types, falls back to note.Preview.
func FormatNoteMarkdown(note protocol.Note, fallbackID string, docBody *string) DetailMarkdown {
	var badge string
	switch note.NoteType {
	case protocol.NoteTypeDoc:
		badge = "Doc"
	case protocol.NoteTypeBase:
		badge = "Base"
	case protocol.NoteTypeCanvas:
		badge = "Canvas"
	case protocol.NoteTypeMedia:
		badge = "Media"
	default:
		badge = string(note.NoteType)
	}

	var body string
	if note.NoteType == protocol.NoteTypeDoc {
		if docBody != nil {
			body = *docBody
		}
	} else {
		body = "Open in Hub for full interactive view.\n"
		if note.Preview != nil {
			switch note.Preview.Tag {
			case protocol.NotePreviewTagDoc:
				if note.Preview.Doc != nil {
					if ex := strings.TrimSpace(note.Preview.Doc.Excerpt); ex != "" {
						body = ex + "\n"
					}
				}
			case protocol.NotePreviewTagBase:
				if note.Preview.Base != nil && len(note.Preview.Base.Columns) > 0 {
					cols := note.Preview.Base.Columns
					seps := make([]string, len(cols))
					for i := range seps {
						seps[i] = "---"
					}
					var table strings.Builder
					fmt.Fprintf(&table, "| %s |\n| %s |\n", strings.Join(cols, " | "), strings.Join(seps, " | "))
					limit := len(note.Preview.Base.Rows)
					if limit > 20 {
						limit = 20
					}
					for _, row := range note.Preview.Base.Rows[:limit] {
						cells := make([]string, len(cols))
						for i := range cols {
							if i < len(row) {
								cells[i] = strings.ReplaceAll(row[i], "|", `\|`)
							}
						}
						fmt.Fprintf(&table, "| %s |\n", strings.Join(cells, " | "))
					}
					if int(note.Preview.Base.TotalRows) > len(note.Preview.Base.Rows) {
						fmt.Fprintf(&table, "\n_%d total rows. Open in Hub to edit._\n", note.Preview.Base.TotalRows)
					}
					body = table.String()
				}
			}
		}
	}

	title := note.Title
	if strings.TrimSpace(title) == "" {
		title = fallbackID
	}
	var markdown string
	if trimmed := strings.TrimSpace(body); trimmed == "" {
		markdown = fmt.Sprintf("# %s\n\n_Empty note._\n", title)
	} else {
		markdown = fmt.Sprintf("# %s\n\n%s\n", title, trimmed)
	}
	return DetailMarkdown{
		Title:    title,
		Badge:    &badge,
		Markdown: markdown,
	}
}
