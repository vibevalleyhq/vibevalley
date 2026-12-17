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
	channelMarkWithHover(size, active, p, nil)
}

func channelMarkWithHover(size float32, active bool, p design.Palette, hg *design.HoverGroup) {
	bg, ink := style.Transparent, p.Faint
	if active {
		bg, ink = p.Hover, p.Ink
	}
	iconSz := max(size*0.54, 12)
	box := myui.Box().Style(style.Width(size), style.Height(size), style.NoShrink(true), style.Radius(9),
		style.Background(bg), style.Align(style.Center), style.Justify(style.Center))
	if hg == nil {
		hg = design.NewHoverGroup()
		box = hg.Attach(box)
	}
	box.Children(func() {
		hg.Icon("hash", iconSz, ink)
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
	return channelDisplayNameWithAgents(ch, nil)
}

func channelDisplayNameWithAgents(ch protocol.Channel, agents []protocol.Agent) string {
	if ch.Title != "" && !looksLikeRawUUID(ch.Title) && (ch.Type != protocol.ChannelTypeDirect || ch.Title != ch.Id) {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" && !looksLikeRawUUID(*ch.Name) && (ch.Type != protocol.ChannelTypeDirect || *ch.Name != ch.Id) {
		return *ch.Name
	}
	if ch.Type == protocol.ChannelTypeDirect {
		lookup := func(raw *string) string {
			if raw == nil {
				return ""
			}
			id := strings.TrimSpace(*raw)
			id = strings.TrimPrefix(id, "agent:")
			id = strings.TrimPrefix(id, "user:")
			if id == "" {
				return ""
			}
			for _, ag := range agents {
				if strings.EqualFold(ag.Id, id) && strings.TrimSpace(ag.Name) != "" {
					return strings.TrimSpace(ag.Name)
				}
			}
			if !looksLikeRawUUID(id) {
				return id
			}
			return ""
		}
		if name := lookup(ch.Peer); name != "" {
			return name
		}
		if rest, ok := strings.CutPrefix(ch.Id, "dm_u_"); ok {
			if _, agID, ok := strings.Cut(rest, "__a_"); ok && strings.TrimSpace(agID) != "" {
				p := strings.TrimSpace(agID)
				if name := lookup(&p); name != "" {
					return name
				}
			}
		} else if agID, ok := strings.CutPrefix(ch.Id, "dm_"); ok && strings.TrimSpace(agID) != "" {
			p := strings.TrimSpace(agID)
			if name := lookup(&p); name != "" {
				return name
			}
		}
	}
	if ch.Title != "" {
		return ch.Title
	}
	if ch.Name != nil && *ch.Name != "" {
		return *ch.Name
	}
	return ch.Id
}

func channelSortTime(ch protocol.Channel) int64 {
	if ch.Last != nil && ch.Last.At > 0 {
		return ch.Last.At
	}
	return ch.At
}

func looksLikeRawUUID(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) != 36 {
		return false
	}
	for i, r := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if r != '-' {
				return false
			}
			continue
		}
		isHex := (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')
		if !isHex {
			return false
		}
	}
	return true
}

func isOrphanRawUUIDDirect(ch protocol.Channel, displayName, activeID string) bool {
	if ch.Type != protocol.ChannelTypeDirect || ch.Id == activeID {
		return false
	}
	if ch.Last != nil || (ch.Unread != nil && *ch.Unread > 0) {
		return false
	}
	return looksLikeRawUUID(displayName)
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

func extractSelectedText(el myui.Element) string { return shell.ExtractSelectedText(el) }
