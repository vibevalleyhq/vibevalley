package island

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	hostproto "vibevalley.dev/vibevalley/internal/protocol/host"
	"vibevalley.dev/vibevalley/locales"
)

// ComputerFeedback is transient RPC feedback. Only InboxSlice can confirm a stop.
type ComputerFeedback uint8

const (
	ComputerIdle ComputerFeedback = iota
	ComputerStopping
	ComputerResetting
	ComputerChecking
	ComputerStopUnknown
	ComputerStateUnknown
)

const (
	ComputerStop    = "computer:stop"
	ComputerResume  = "computer:resume"
	ComputerDetails = "computer:details"
)

// ComputerControl shares a localized presentation between the main window,
// native island and MyGo flyout. Never display keys, coordinates or raw reasons.
func ComputerControl(inbox *protocol.InboxSlice, feedback ComputerFeedback, en bool) hostproto.HostIslandGlanceRow {
	msg := locales.In("zh-Hans")
	if en {
		msg = locales.In("en")
	}
	row := hostproto.HostIslandGlanceRow{
		Issue:          ComputerDetails,
		Tone:           "working",
		ActivityKind:   hostproto.HostIslandActivityKindWorking,
		Doing:          msg.ComputerControlScope(),
		ActivityDetail: msg.ComputerControlAllInputs(),
	}
	switch feedback {
	case ComputerStopping:
		row.Title = msg.ComputerControlStopping()
	case ComputerResetting:
		row.Title = msg.ComputerControlClearing()
	case ComputerChecking:
		row.Title = msg.ComputerControlChecking()
	case ComputerStopUnknown, ComputerStateUnknown:
		row.Title = msg.ComputerControlUnconfirmed()
		if feedback == ComputerStateUnknown {
			row.Title = msg.ComputerControlUnknown()
		}
		row.Doing = msg.ComputerControlUnknownShort()
		row.ActivityDetail = msg.ComputerControlRetryHint()
		row.Issue = ComputerStop
		row.CtaLabel = new(msg.ComputerControlRetry())
	default:
		if inbox == nil || inbox.ComputerTakeover == nil {
			return hostproto.HostIslandGlanceRow{}
		}
		switch ct := inbox.ComputerTakeover; {
		case ct.Tripped:
			row.Title = msg.ComputerControlStopped()
			row.Doing = msg.ComputerControlStoppedShort()
			row.Issue = ComputerResume
			row.ActivityDetail = msg.ComputerControlBlocked()
			row.CtaLabel = new(msg.ComputerControlClear())
		case ct.Active:
			row.Title = msg.ComputerControlRecent()
			row.Issue = ComputerStop
			row.CtaLabel = new(msg.ComputerControlStop())
		default:
			return hostproto.HostIslandGlanceRow{}
		}
	}
	return row
}

func isComputerControl(row hostproto.HostIslandGlanceRow) bool {
	return row.Issue == ComputerStop || row.Issue == ComputerResume || row.Issue == ComputerDetails
}

// Keep the two hit areas separate, including in compact mode. Expanding the
// island or viewing a row must never arm or clear the emergency stop.
func renderComputerControl(row hostproto.HostIslandGlanceRow, vm IslandViewModel, actions IslandGlanceActions, height float32, compact bool) {
	msg := locales.In("en")
	if IslandGlancePrefersChinese(vm.Glance) {
		msg = locales.In("zh-Hans")
	}
	open := func(id string) {
		if actions.OnOpenIssue != nil {
			actions.OnOpenIssue(id)
		}
	}
	myui.Row().Style(style.Height(height), style.Align(style.Center), style.PaddingX(8), style.Gap(8)).Children(func() {
		label := msg.ComputerControlDetails()
		if compact {
			label = row.Title
		}
		myui.ButtonBase().Label(label).Style(style.Grow(1), style.MinWidth(0), style.Height(height), style.Justify(style.Center), style.Direction(style.Vertical), style.Radius(6), style.Hover(style.Background(IslandCream.Alpha(0.08))), style.FocusVisible(style.Background(IslandCream.Alpha(0.14)))).OnClick(func() {
			if compact && actions.OnStripTap != nil {
				actions.OnStripTap()
				return
			}
			open(ComputerDetails)
		}).Children(func() {
			if compact {
				value := row.Doing
				if row.CtaLabel == nil && !vm.Open {
					value = row.Title
				}
				myui.Text(value).Style(design.FontSans(), style.FontSize(11), style.TextColor(IslandCream), style.SingleLine(true))
				return
			}
			myui.Text(row.Title).Style(design.FontSans(), style.FontSize(12), style.TextColor(IslandCream), style.SingleLine(true))
			myui.Text(row.ActivityDetail).Style(design.FontSans(), style.FontSize(11), style.TextColor(IslandDim), style.SingleLine(true))
		})
		if !compact || row.CtaLabel == nil {
			return
		}
		caption := *row.CtaLabel
		tone, ink := IslandBerry, style.RGB(255, 255, 255)
		if !vm.Open {
			caption = msg.ComputerControlStopShort()
		}
		if row.Issue == ComputerResume {
			tone, ink = IslandCream, IslandBarkDark
			if !vm.Open {
				caption = msg.ComputerControlClearShort()
			}
		}
		myui.ButtonBase().Label(*row.CtaLabel).Style(style.Height(24), style.NoShrink(true), style.Justify(style.Center), style.PaddingX(8), style.Radius(6), style.Background(tone), style.Hover(style.Opacity(0.9)), style.FocusVisible(style.BorderWidth(1), style.BorderColor(IslandCream))).OnClick(func() { open(row.Issue) }).Children(func() {
			myui.Text(caption).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightMedium), style.TextColor(ink), style.SingleLine(true))
		})
	})
}
