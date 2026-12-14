package channels

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
)

func trackChannelTimeline(s *shell.Shell, local *myui.Signal[int]) {
	if s != nil {
		shell.TrackSeqSig(s.CollabSeq)
	}
	if local != nil {
		_ = local.Get()
	}
}

func bumpIntSignal(sig *myui.Signal[int]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func bumpChannelUI(s *shell.Shell, ex *channelComposerExtra) {
	if ex != nil {
		bumpIntSignal(ex.hoverRev)
		bumpIntSignal(ex.timelineRev)
		s.BumpLocal(ex.pageRev)
		return
	}
	s.BumpLocal()
}

func isChannelZh(s *shell.Shell) bool {
	return s == nil || s.Locale != protocol.LocaleEn
}

func channelMark(size float32, active bool, p design.Palette) {
	bg, ink := style.Transparent, p.Faint
	if active {
		bg, ink = p.Accent.Alpha(0.12), p.Accent
	}
	myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(9),
		style.Background(bg), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
		myui.Text("#").Style(design.FontSans(), style.FontSize(size*0.62), style.FontWeight(design.FontWeightMedium),
			style.TextColor(ink), style.SingleLine(true))
	})
}

func greenUnreadPill(n int, p design.Palette) myui.Element {
	return myui.Box().Style(
		style.Height(18),
		style.MinWidth(18),
		style.PaddingX(5),
		style.NoShrink(true),
		style.Radius(9),
		style.Background(p.Accent),
		style.Align(style.Center),
		style.Justify(style.Center),
	).Children(func() {
		myui.Textf("%d", n).Style(
			design.FontSans(),
			style.FontSize(10.5),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.OnAccent),
			style.SingleLine(true),
		)
	})
}

func channelDisplayName(ch protocol.Channel) string {
	if ch.Title != "" {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	return ch.Id
}

func channelPreviewTime(ms int64) string {
	t := time.UnixMilli(ms).Local()
	now := time.Now()
	if t.Year() != now.Year() || t.YearDay() != now.YearDay() {
		return t.Format("01/02")
	}
	return t.Format("15:04")
}

func formatChannelClock(s *shell.Shell, ms int64) string {
	t := time.UnixMilli(ms).Local()
	if s != nil && s.LocaleCode() == "en" {
		return t.Format("03:04 PM")
	}
	prefix := "上午"
	hour := t.Hour()
	if hour >= 12 {
		prefix = "下午"
	}
	h12 := hour % 12
	if h12 == 0 {
		h12 = 12
	}
	return fmt.Sprintf("%s %d:%02d", prefix, h12, t.Minute())
}

func truncateDisplayCols(s string, maxCols int) string {
	if maxCols <= 2 {
		return s
	}
	cols := 0
	var b strings.Builder
	for _, r := range s {
		w := 1
		if r > 0x7f {
			w = 2
		}
		if cols+w > maxCols-1 {
			b.WriteRune('…')
			return b.String()
		}
		b.WriteRune(r)
		cols += w
	}
	return s
}

func extractSelectedText(el myui.Element) string {
	parts := el.SelectedTexts()
	if len(parts) == 0 {
		return ""
	}
	var out []string
	for _, part := range parts {
		rs := []rune(part.Text)
		start := max(0, min(part.Start, len(rs)))
		end := max(start, min(part.End, len(rs)))
		if end > start {
			out = append(out, string(rs[start:end]))
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
