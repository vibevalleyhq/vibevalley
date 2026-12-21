package board

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// StatusMark renders the compact vector status glyph for an issue status
// ("backlog" | "todo" | "in_progress" | "in_review" | "done" | "cancelled").
func StatusMark(status string, size float32, p design.Palette) myui.Element {
	return rich.IssueStatusMark(protocol.IssueStatus(status), size, p)
}
