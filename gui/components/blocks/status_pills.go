package blocks

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// IssueStatusMark paints VibeValley's vector circular status ring/pie indicator on the GPU.
func IssueStatusMark(status protocol.IssueStatus, size float32, p design.Palette) myui.Element {
	if size <= 0 {
		size = 14
	}
	return myui.Box().Style(
		style.Width(size),
		style.Height(size),
		style.NoShrink(true),
	).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx := r.X + r.W*0.5
		cy := r.Y + r.H*0.5
		rad := min(r.W, r.H)*0.5 - 1.2
		switch status {
		case protocol.IssueStatusBacklog:
			const segs = 8
			for i := range segs {
				a0 := float64(i)*2*math.Pi/segs - math.Pi/2
				a1 := a0 + (2*math.Pi/segs)*0.55
				var arc myui.Path
				arc.MoveTo(cx+rad*float32(math.Cos(a0)), cy+rad*float32(math.Sin(a0)))
				arc.LineTo(cx+rad*float32(math.Cos((a0+a1)*0.5)), cy+rad*float32(math.Sin((a0+a1)*0.5)))
				arc.LineTo(cx+rad*float32(math.Cos(a1)), cy+rad*float32(math.Sin(a1)))
				pt.StrokePath(&arc, 1.4, p.Muted)
			}
		case protocol.IssueStatusTodo:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Muted)
		case protocol.IssueStatusInProgress:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Water)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.5, p.Water)
		case protocol.IssueStatusInReview:
			var ring myui.Path
			ring.Circle(cx, cy, rad)
			pt.StrokePath(&ring, 1.5, p.Wheat)
			fillPieWedge(pt, cx, cy, rad-2.1, 0.75, p.Wheat)
		case protocol.IssueStatusDone:
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Leaf)
			u := rad * 0.48
			var check myui.Path
			check.MoveTo(cx-u, cy)
			check.LineTo(cx-u*0.25, cy+u*0.72)
			check.LineTo(cx+u, cy-u*0.62)
			pt.StrokePath(&check, 1.5, p.Page)
		default:
			var disc myui.Path
			disc.Circle(cx, cy, rad+0.4)
			pt.FillPath(&disc, p.Muted)
			u := rad * 0.42
			var x1 myui.Path
			x1.MoveTo(cx-u, cy-u)
			x1.LineTo(cx+u, cy+u)
			pt.StrokePath(&x1, 1.4, p.Page)
			var x2 myui.Path
			x2.MoveTo(cx+u, cy-u)
			x2.LineTo(cx-u, cy+u)
			pt.StrokePath(&x2, 1.4, p.Page)
		}
	})
}

func fillPieWedge(pt *myui.Painter, cx, cy, radius float32, frac float64, col style.Color) {
	if radius <= 0 || frac <= 0 {
		return
	}
	steps := max(10, int(frac*28))
	var wedge myui.Path
	wedge.MoveTo(cx, cy)
	start := -math.Pi / 2
	sweep := frac * 2 * math.Pi
	for i := 0; i <= steps; i++ {
		ang := start + sweep*float64(i)/float64(steps)
		wedge.LineTo(cx+radius*float32(math.Cos(ang)), cy+radius*float32(math.Sin(ang)))
	}
	wedge.Close()
	pt.FillPath(&wedge, col)
}

// IssueStatusLabel returns the localized display name for status.
func IssueStatusLabel(status protocol.IssueStatus) string {
	switch status {
	case protocol.IssueStatusBacklog:
		return locales.MobileStatusBacklog()
	case protocol.IssueStatusTodo:
		return locales.MobileStatusTodo()
	case protocol.IssueStatusInProgress:
		return locales.MobileStatusInProgress()
	case protocol.IssueStatusInReview:
		return locales.MobileStatusInReview()
	case protocol.IssueStatusDone:
		return locales.MobileStatusDone()
	case protocol.IssueStatusCanceled:
		return locales.MobileStatusCanceled()
	default:
		return string(status)
	}
}

// ConnectionBannerState describes the presentation state of ConnectionBanner.
type ConnectionBannerState uint8

const (
	ConnectionBannerReady ConnectionBannerState = iota
	ConnectionBannerConnecting
	ConnectionBannerFailed
)

// ConnectionBanner renders a compact Paper status strip when disconnected or reconnecting.
func ConnectionBanner(status ConnectionBannerState, errText string, onAction func(), actionLabel string, p design.Palette) {
	if status == ConnectionBannerReady {
		return
	}
	bg := p.WarnSoft
	fg := p.WarnInk
	label := locales.MobileConnectingWorkstation()
	if status == ConnectionBannerFailed {
		bg = p.BadSoft
		fg = p.Berry
		if errText != "" {
			label = errText
		}
	}
	myui.Row().
		Label("client-connection-banner").
		Style(
			style.Width(style.Fill),
			style.PaddingX(12),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Text(label, design.RoleMuted, p, style.TextColor(fg), style.Grow(1), style.SingleLine(true))
			if onAction != nil && actionLabel != "" {
				design.ActionButton(actionLabel, design.ButtonSecondary, p).
					Label("connection-banner-action").
					OnClick(onAction)
			}
		})
}

// ChatAuthorRole selects the same portrait in a conversation and its inbox notifications.
func ChatAuthorRole(m protocol.ChatMessage) string {
	low := strings.ToLower(m.Name + " " + m.From)
	if m.From == "user:self" || m.From == "user" || m.From == "owner" || m.Name == "你" || m.Name == "You" {
		return "owner"
	}
	if strings.HasPrefix(m.From, "user:") {
		return "member"
	}
	if strings.Contains(low, "orchestrator") || strings.Contains(low, "助手") || strings.Contains(low, "assistant") {
		return "orchestrator"
	}
	return "worker"
}

// InboxKindLabel is shared by the dashboard and both inboxes.
func InboxKindLabel(k protocol.InboxKind, fallback string) string {
	switch k {
	case protocol.InboxKindReview:
		return locales.SharedStatusInReview()
	case protocol.InboxKindMention:
		return locales.InboxMention()
	case protocol.InboxKindAsk, protocol.InboxKindCronAsk:
		return locales.MobileAwaitingReply()
	case protocol.InboxKindFix, protocol.InboxKindConflict:
		return locales.InboxFix()
	case protocol.InboxKindBudgetReached:
		return locales.InboxBudget()
	case protocol.InboxKindInterrupted:
		return locales.InboxInterrupted()
	}
	if fallback != "" {
		return fallback
	}
	return locales.InboxInbox()
}

func InboxKindTone(k protocol.InboxKind) design.TagTone {
	switch k {
	case protocol.InboxKindFix, protocol.InboxKindConflict, protocol.InboxKindBudgetReached:
		return design.TagToneBad
	case protocol.InboxKindAsk, protocol.InboxKindQuiet, protocol.InboxKindInterrupted, protocol.InboxKindCronAsk, protocol.InboxKindReview:
		return design.TagToneWait
	default:
		return design.TagToneNeutral
	}
}
