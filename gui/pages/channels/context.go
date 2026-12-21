package channels

import (
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// Only quote messages already available to the viewer. Older replies can
// acquire a preview when the previous page of history arrives.
func replyPreviews(messages []protocol.ChatMessage) map[int64]string {
	needed := make(map[int64]string)
	for _, msg := range messages {
		if msg.ReplyTo != nil {
			needed[*msg.ReplyTo] = ""
		}
	}
	for _, msg := range messages {
		if _, ok := needed[msg.Number]; !ok {
			continue
		}
		text := strings.TrimSpace(msg.Text)
		if text == "" && msg.Note != nil {
			text = msg.Note.Title
		}
		if text != "" {
			if msg.Name != "" {
				text = msg.Name + " · " + text
			}
			needed[msg.Number] = strings.Join(strings.Fields(text), " ")
		}
	}
	return needed
}

func dayHeading(now time.Time, at, before int64) string {
	if at <= 0 {
		return ""
	}
	t := time.UnixMilli(at).In(now.Location())
	same := func(other time.Time) bool {
		return t.Year() == other.Year() && t.YearDay() == other.YearDay()
	}
	switch {
	case before > 0 && same(time.UnixMilli(before).In(now.Location())):
		return ""
	case same(now):
		return locales.BoardToday()
	case same(now.AddDate(0, 0, -1)):
		return locales.BoardYesterday()
	default:
		return t.Format("2006/01/02")
	}
}

func renderMessageDivider(label string, unread bool, p design.Palette) {
	ink, line := p.Muted, p.Line
	if unread {
		ink, line = p.Accent, p.Accent.Alpha(0.3)
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(10), style.Padding(5, 8)).Children(func() {
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(line))
		design.Text(label, design.RoleCaption, p, style.TextColor(ink), style.FontWeight(design.FontWeightMedium))
		myui.Box().Style(style.Grow(1), style.Height(1), style.Background(line))
	})
}
