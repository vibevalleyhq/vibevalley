package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ContextQuoteProps configures a quoted prose, code, or file-range reference strip.
type ContextQuoteProps struct {
	Text    string
	Source  string // e.g. "Assistant · #4" or "file.go:12-28"
	IsCode  bool
	Zh      bool
	OnClear func()
	OnClick func()
}

var (
	contextQuoteRowBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(7, 10, 7, 10),
		style.Gap(8),
		style.Align(style.Stretch),
		style.BorderWidth(0, 0, 1, 0),
	)
	contextQuoteAccentBar = style.Of(
		style.Width(3),
		style.Radius(2),
		style.NoShrink(true),
	)
	contextQuoteBodyCol = style.Of(
		style.Grow(1),
		style.MinWidth(0),
		style.Gap(2),
	)
	contextQuoteSourceRow = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(5),
		style.MinWidth(0),
	)
	contextQuoteSourceBadge = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.Padding(1, 6, 1, 6),
		style.Radius(4),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
	contextQuoteProseText = style.Of(
		style.Font(design.DefaultTypography.Sans),
		style.FontSize(12),
		style.LineHeight(1.4),
		style.MaxLines(2),
	)
	contextQuoteCodeText = style.Of(
		style.Font(design.DefaultTypography.Mono),
		style.FontSize(11),
		style.LineHeight(1.4),
		style.MaxLines(2),
	)

	// Shared hoisted styles for WelcomePrompts, MessageBubble, StreamingReply, and FollowUpList.
	welcomeRootStyle = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(44, 24, 44, 24),
		style.Gap(16),
		style.Align(style.Center),
		style.Justify(style.Center),
	)
	welcomeHeroBadge = style.Of(
		style.Width(40),
		style.Height(40),
		style.Radius(12),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.BorderWidth(1),
	)
	welcomeContextRow = style.Of(
		style.Direction(style.Horizontal),
		style.Wrap(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Gap(6),
	)
	welcomeChipBase = style.Of(
		style.Direction(style.Horizontal),
		style.Padding(3, 9, 3, 8),
		style.Gap(5),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
	)
	welcomeGridCol = style.Of(
		style.Width(style.Percent(100)),
		style.MaxWidth(560),
		style.Gap(8),
		style.Padding(4, 0, 0, 0),
	)
	welcomeGridRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Gap(8),
		style.Align(style.Stretch),
	)
	welcomeCardBase = style.Of(
		style.Direction(style.Horizontal),
		style.Grow(1),
		style.Basis(0),
		style.MinWidth(0),
		style.Padding(10, 12, 10, 12),
		style.Gap(10),
		style.Align(style.Start),
		style.Radius(10),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.92)),
	)
	welcomeCardIconBadge = style.Of(
		style.Width(26),
		style.Height(26),
		style.Radius(7),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
	)
	msgActionsChromeHidden = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(3),
		style.Opacity(0.01),
		style.GroupHover(style.Opacity(1)),
		style.FocusWithin(style.Opacity(1)),
	)
	msgActionsChromeVisible = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(3),
		style.Opacity(1),
	)
	followUpRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Wrap(true),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(6, 0, 2, 0),
	)
	followUpPillBase = style.Of(
		style.Direction(style.Horizontal),
		style.Height(28),
		style.Padding(0, 11, 0, 9),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.92)),
	)
)

// ContextQuote renders a quoted prose/code/file-range reference strip with a p.Accent left
// accent bar, source badge, 2-line preview, and dismiss button (chat-quote-clear).
func ContextQuote(p design.Palette, props ContextQuoteProps) myui.Element {
	preview := strings.TrimSpace(props.Text)
	if preview == "" {
		return myui.Element{}
	}
	source := strings.TrimSpace(props.Source)
	isCode := props.IsCode || looksLikeCodeOrFileSource(source)

	iconName := "reply"
	if isCode {
		iconName = "file"
	}

	return myui.Row().
		Label("chat-context-quote").
		BaseStyle(
			contextQuoteRowBase,
			style.Background(p.Side),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Box().Style(contextQuoteAccentBar, style.Background(p.Accent))

			body := myui.Column().BaseStyle(contextQuoteBodyCol)
			if props.OnClick != nil {
				body.Style(style.Cursor(style.CursorPointer)).OnClick(props.OnClick)
			}
			body.Children(func() {
				if source != "" {
					myui.Row().BaseStyle(contextQuoteSourceRow).Children(func() {
						myui.Row().
							Label("chat-quote-source").
							BaseStyle(
								contextQuoteSourceBadge,
								style.Background(p.Page),
								style.BorderColor(p.Line),
							).
							Children(func() {
								design.Icon(iconName, 10.5, p.Accent)
								myui.Text(TruncateRunes(source, 56)).Style(agentMonoAttrs, style.TextColor(p.Muted))
							})
					})
				}
				textStyle := contextQuoteProseText
				if isCode {
					textStyle = contextQuoteCodeText
				}
				myui.Text(preview).
					Label("chat-quote-text").
					Style(textStyle, style.TextColor(p.Ink))
			})

			if props.OnClear != nil {
				myui.Box().Style(style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
					design.CompactIconButton("close", pickLoc(props.Zh, "移除引用", "Remove quote"), design.CompactToneDefault, p).
						Label("chat-quote-clear").
						OnClick(props.OnClear)
				})
			}
		})
}

func looksLikeCodeOrFileSource(source string) bool {
	if source == "" {
		return false
	}
	if strings.Contains(source, "/") || strings.Contains(source, ".go") ||
		strings.Contains(source, ".ts") || strings.Contains(source, ".py") ||
		strings.Contains(source, ".rs") || strings.Contains(source, ".md") {
		return true
	}
	return strings.Contains(source, ":") && !strings.Contains(source, " · ")
}

func renderStarterPromptCard(p design.Palette, idx int, card StarterCard, onPick func(string)) {
	icon := card.Icon
	if icon == "" {
		icon = "chat"
	}
	preview := strings.TrimSpace(card.Prompt)
	myui.ButtonBase().
		Label(fmt.Sprintf("chat-empty-example-%d", idx)).
		BaseStyle(
			welcomeCardBase,
			style.Background(p.Elevated),
			style.BorderColor(p.Line),
			style.Hover(style.BorderColor(p.LineStrong), style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).
		OnClick(func() {
			if onPick != nil {
				onPick(card.Prompt)
			}
		}).
		Children(func() {
			myui.Box().
				BaseStyle(welcomeCardIconBadge, style.Background(p.Side)).
				Children(func() {
					design.Icon(icon, 13, p.Accent)
				})
			myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
				design.Ellipsis(card.Title, design.RoleMuted, p, style.TextColor(p.Ink), style.FontWeight(design.FontWeightMedium))
				if preview != "" && preview != card.Title {
					myui.Text(TruncateRunes(preview, 84)).Style(agentBodyAttrs, style.TextColor(p.Muted), style.MaxLines(2))
				}
			})
		})
}

func renderContextChip(p design.Palette, icon, text string, mono bool) {
	fam := design.DefaultTypography.Sans
	if mono {
		fam = design.DefaultTypography.Mono
	}
	myui.Row().
		BaseStyle(welcomeChipBase, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon(icon, 11, p.Muted)
			myui.Text(text).Style(style.Font(fam), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
		})
}

func renderCodeBlockActions(p design.Palette, props StreamingReplyProps) {
	if !props.HasWorkspace {
		return
	}
	blocks := ExtractCodeBlocks(props.Text)
	if len(blocks) == 0 {
		return
	}
	myui.Row().
		Label(fmt.Sprintf("chat-code-actions-%d", props.Seq)).
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(6), style.Padding(2, 0, 2, 0)).
		Children(func() {
			for _, blk := range blocks {
				b := blk
				isShell := b.Lang == "bash" || b.Lang == "sh" || b.Lang == "zsh" || b.Lang == "shell"
				isDiff := b.Lang == "diff" || b.Lang == "patch"
				if isShell && props.OnRunShellCode != nil {
					design.ActionButtonWithIcon("terminal", pickLoc(props.Zh, "在终端运行", "Run in Terminal"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-run-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(func() { props.OnRunShellCode(b.Code) })
				}
				if isDiff && props.OnCompareDiff != nil {
					design.ActionButtonWithIcon("diff", pickLoc(props.Zh, "应用 / 对比变更", "Compare / Diff"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-diff-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(props.OnCompareDiff)
				}
				if b.FilePathHint != "" && props.OnOpenFile != nil {
					fp := b.FilePathHint
					design.ActionButtonWithIcon("file", pickLoc(props.Zh, "打开 ", "Open ")+filepath.Base(fp), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-open-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(func() { props.OnOpenFile(fp) })
				}
			}
		})
}
