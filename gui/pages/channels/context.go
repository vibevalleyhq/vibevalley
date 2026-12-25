package channels

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"strings"
	"time"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/x/date"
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

func dayHeading(now time.Time, at, before int64, zh bool) string {
	if at <= 0 {
		return ""
	}
	if before > 0 && date.SameLocalDayIn(at, before, now.Location()) {
		return ""
	}
	return date.FormatDayHeadingIn(at, now.UnixMilli(), date.Locale(zh), now.Location())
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

func trackChannelTimeline(s *state.App, local *myui.Signal[int]) {
	if s != nil && s.Store != nil && s.Store.Collab != nil {
		_ = s.Store.Collab.Get()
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

func bumpChannelUI(s *state.App, ex *channelComposerExtra) {
	if ex != nil {
		bumpIntSignal(ex.hoverRev)
		bumpIntSignal(ex.timelineRev)
		s.BumpLocal(ex.pageRev)
		return
	}
	s.BumpLocal()
}

func isChannelZh(s *state.App) bool {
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
	return channelDisplayNameWithAgents(ch, nil)
}

func channelDisplayNameWithAgents(ch protocol.Channel, agents []protocol.Agent) string {
	if ch.Type == protocol.ChannelTypeDirect && (strings.EqualFold(ch.Id, "dm_orchestrator") || strings.HasSuffix(strings.ToLower(ch.Id), "__a_orchestrator")) {
		return locales.ChannelsOrchestrator()
	}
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
			if id == "" {
				return ""
			}
			for _, ag := range agents {
				if ag.Id == id && strings.TrimSpace(ag.Name) != "" {
					return strings.TrimSpace(ag.Name)
				}
			}
			if strings.EqualFold(id, "orchestrator") {
				return locales.ChannelsOrchestrator()
			}
			if !looksLikeRawUUID(id) {
				return id
			}
			return ""
		}
		if name := lookup(ch.Peer); name != "" {
			return name
		}
		if strings.EqualFold(ch.Id, "dm_orchestrator") {
			return locales.ChannelsOrchestrator()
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

func isOrchestratorDirectChannel(ch protocol.Channel) bool {
	if ch.Type != protocol.ChannelTypeDirect {
		return false
	}
	if strings.EqualFold(ch.Id, "dm_orchestrator") || strings.HasSuffix(strings.ToLower(ch.Id), "__a_orchestrator") {
		return true
	}
	match := func(raw *string) bool {
		if raw == nil {
			return false
		}
		id := strings.TrimPrefix(strings.TrimSpace(*raw), "agent:")
		return strings.EqualFold(id, "orchestrator")
	}
	return match(ch.Peer)
}

func channelAgentMemberIDs(ch *protocol.Channel) []string {
	if ch == nil {
		return nil
	}
	var out []string
	seen := make(map[string]bool)
	add := func(raw string) {
		id := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), "agent:"))
		if id == "" || strings.EqualFold(id, "orchestrator") || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	if ch.Members != nil {
		for _, m := range *ch.Members {
			if strings.HasPrefix(strings.TrimSpace(m), "agent:") {
				add(m)
			}
		}
	}
	if len(out) == 0 && ch.Type == protocol.ChannelTypeDirect && ch.Peer != nil && strings.HasPrefix(strings.TrimSpace(*ch.Peer), "agent:") {
		add(*ch.Peer)
	}
	return out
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

func channelPreviewTime(ms int64, zh bool) string {
	nowMs := time.Now().UnixMilli()
	if date.SameLocalDay(ms, nowMs) {
		return date.FormatClock(ms, date.Locale(zh))
	}
	return date.FormatDayHeading(ms, nowMs, date.Locale(zh))
}

func formatChannelClock(s *state.App, ms int64) string {
	return date.FormatClock(ms, date.Locale(isChannelZh(s)))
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

func extractSelectedText(el myui.Element) string { return state.ExtractSelectedText(el) }
