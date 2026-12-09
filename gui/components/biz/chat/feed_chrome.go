package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// TurnNavigator renders the right-edge minimalist turn jump strip for multi-turn conversations.
func TurnNavigator(p components.Palette, turns []TurnAnchor, totalEntries int, hasTaskHud bool, onSelect func(TurnAnchor, float32)) {
	if len(turns) < 2 {
		return
	}
	denom := max(1, totalEntries)
	topOffset := float32(16)
	if hasTaskHud {
		topOffset = 58
	}
	myui.Column().
		Label("chat-turn-navigator").
		Style(
			style.Position(style.Absolute),
			style.Right(10),
			style.Top(topOffset),
			style.ZIndex(12),
			style.Gap(4),
			style.Padding(5, 4, 5, 4),
			style.Radius(8),
			style.Background(p.Elevated.Alpha(0.88)),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			shown := turns
			if len(shown) > 12 {
				shown = shown[len(shown)-12:]
			}
			for _, turn := range shown {
				t := turn
				ratio := float32(t.EntryIndex) / float32(denom)
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-turn-nav-%d", t.Index)).
					Tooltip(fmt.Sprintf("#%d · %s", t.Index, t.Preview)).
					Style(style.Width(20), style.Height(14), style.Align(style.Center), style.Justify(style.Center), style.Radius(4), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						if onSelect != nil {
							onSelect(t, ratio)
						}
					}).
					Children(func() {
						myui.Box().Style(style.Width(10), style.Height(2.5), style.Radius(1.5), style.Background(p.Muted))
					})
			}
		})
}

// JumpToLatestPill renders the floating bottom-right "Jump to latest" pill when shouldShow returns true.
func JumpToLatestPill(p components.Palette, shouldShow func() bool, zh bool, onJump func()) {
	if shouldShow == nil {
		return
	}
	myui.Show(shouldShow, func() {
		lbl := pickLoc(zh, "回到底部", "Jump to latest")
		myui.Box().
			Style(style.Position(style.Absolute), style.Right(16), style.Bottom(12), style.ZIndex(15)).
			Children(func() {
				myui.ButtonBase().
					Label("chat-jump-latest").
					Style(
						style.Direction(style.Horizontal),
						style.Height(28),
						style.PaddingX(10),
						style.Gap(5),
						style.Align(style.Center),
						style.Radius(99),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
						style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						if onJump != nil {
							onJump()
						}
					}).
					Children(func() {
						myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
						components.Icon("moveDown", 11, p.Muted)
					})
			})
	})
}

// SelectionToolbar renders the floating text-selection intent bar (Quote / Share Card / Copy / Close).
func SelectionToolbar(p components.Palette, selectedText string, zh bool, onQuote, onShare, onCopy, onClose func()) {
	if selectedText == "" {
		return
	}
	myui.Box().
		Style(style.Position(style.Absolute), style.Top(10), style.Left(0), style.Right(0), style.Align(style.Center), style.ZIndex(22)).
		Children(func() {
			myui.Row().
				Label("chat-selection-toolbar").
				Style(
					style.Align(style.Center),
					style.Gap(4),
					style.Padding(4, 6, 4, 6),
					style.Radius(10),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 6, Blur: 18, Color: p.Float}),
				).
				Children(func() {
					if onQuote != nil {
						components.ActionButtonWithIcon("reply", pickLoc(zh, "引用追问", "Quote"), components.ButtonSecondary, p).
							Label("chat-selection-quote").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onQuote)
					}
					if onShare != nil {
						components.ActionButtonWithIcon("wbCard", pickLoc(zh, "生成分享卡片", "Share Card"), components.ButtonSecondary, p).
							Label("chat-selection-share").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onShare)
					}
					if onCopy != nil {
						components.ActionButtonWithIcon("copy", pickLoc(zh, "复制", "Copy"), components.ButtonGhost, p).
							Label("chat-selection-copy").
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(onCopy)
					}
					if onClose != nil {
						components.CompactIconButton("close", locales.CommonClose(), components.CompactToneDefault, p).
							Label("chat-selection-close").
							OnClick(onClose)
					}
				})
		})
}

// ContextTelemetryBanner renders the >=80% context-window amber warning strip with one-click /compact.
func ContextTelemetryBanner(p components.Palette, tel TelemetrySummary, zh bool, canCompact bool, onCompact func()) {
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	if pct < 80 {
		return
	}
	myui.Row().
		Label("chat-context-telemetry-strip").
		Style(style.Width(style.Percent(100)), style.Padding(3, 14, 3, 14), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.MaxWidth(800),
					style.Padding(4, 10, 4, 10),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(8),
					style.Background(p.WarnSoft),
					style.BorderWidth(1),
					style.BorderColor(p.Wheat),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						components.Icon("warn", 11.5, p.WarnInk)
						summary := pickLoc(zh, fmt.Sprintf("上下文已达 %d%%，建议 /compact 压缩", pct), fmt.Sprintf("Context %d%% — /compact recommended", pct))
						myui.Text(summary).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.WarnInk), style.SingleLine(true))
					})
					if canCompact && onCompact != nil {
						components.ActionButtonWithIcon("collapse", pickLoc(zh, "压缩上下文", "Compact now"), components.ButtonSecondary, p).
							Label("chat-context-compact-now").
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(onCompact)
					}
				})
		})
}

// ContextPctPill renders the top-bar context usage percentage pill.
func ContextPctPill(p components.Palette, tel TelemetrySummary, zh bool, onToggle func()) {
	if tel.ContextUsed <= 0 && tel.Turns <= 0 {
		return
	}
	pct := min(100, max(0, tel.ContextPct))
	high := pct >= 80
	bg, border, fg := p.Page, p.Line, p.Muted
	if high {
		bg, border, fg = p.WarnSoft, p.Wheat, p.WarnInk
	}
	tip := fmt.Sprintf("%s / %s", FormatTokens(tel.ContextUsed), FormatTokens(tel.ContextWindow))
	if high {
		tip = pickLoc(zh, fmt.Sprintf("上下文 %d%%（%s），建议 /compact 压缩", pct, tip), fmt.Sprintf("Context %d%% (%s) — /compact recommended", pct, tip))
	}
	myui.ButtonBase().
		Label("chat-context-pct-pill").
		Tooltip(tip).
		Style(style.Direction(style.Horizontal), style.Height(22), style.PaddingX(7), style.Gap(4), style.Align(style.Center), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer), style.NoShrink(true), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if onToggle != nil {
				onToggle()
			}
		}).
		Children(func() {
			if high {
				components.Icon("warn", 11, fg)
			}
			myui.Textf("%d%%", pct).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(fg), style.SingleLine(true))
		})
}
