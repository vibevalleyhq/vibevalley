package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func renderMessageAttachments(p design.Palette, props MessageBubbleProps) {
	if len(props.Attachments) == 0 {
		return
	}
	myui.Row().Style(style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
		for aIdx, att := range props.Attachments {
			idx, cur := aIdx, att
			if cur.Image != nil {
				imgSrc := cur.Image
				attIcon := "copy"
				if cur.Copied {
					attIcon = "check"
				}
				attBox := myui.Box().
					Label(fmt.Sprintf("chat-user-att-img-%d-%d", props.Seq, idx)).
					Tooltip(cur.Name).
					Style(style.Position(style.Relative), style.MinWidth(72), style.MinHeight(56), style.MaxWidth(220), style.MaxHeight(160), style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip)).
					Children(func() {
						imgEl := myui.Image(func() myui.ImageSource { return imgSrc }).Fit(myui.Contain).
							Style(style.MinWidth(72), style.MinHeight(56), style.MaxWidth(220), style.MaxHeight(160))
						if props.OnOpenAttachment != nil {
							imgEl.Style(style.Cursor(style.CursorPointer)).OnClick(func() {
								props.OnOpenAttachment(idx, cur)
							})
						}
						myui.Box().Style(style.Position(style.Absolute), style.Top(4), style.Right(4), style.ZIndex(5)).Children(func() {
							design.CompactIconButton(attIcon, locales.ChatCopy(), design.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-user-att-copy-%d-%d", props.Seq, idx)).
								OnClick(func() {
									if props.OnCopyAttachment != nil {
										props.OnCopyAttachment(idx, cur)
									}
								})
						})
					})
				if props.OnBindAttachImage != nil {
					props.OnBindAttachImage(attBox, cur)
				}
				continue
			}
			rowEl := myui.Row().
				Style(style.Height(24), style.Padding(0, 8, 0, 8), style.Gap(5), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					design.Icon("media", 12, p.Muted)
					myui.Text(TruncateRunes(cur.ID, 18)).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Muted), style.SingleLine(true))
				})
			if props.OnOpenAttachment != nil {
				rowEl.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).OnClick(func() {
					props.OnOpenAttachment(idx, cur)
				})
			}
		}
	})
}

func renderMessageInlineParts(p design.Palette, parts []DraftInlinePart, onOpenFile func(string)) {
	if len(parts) == 0 {
		return
	}
	myui.Row().Style(style.Wrap(true), style.Gap(4), style.Align(style.Center)).Children(func() {
		for _, part := range parts {
			pt := part
			if pt.Kind == "file" && onOpenFile != nil {
				target := pt.Label
				myui.ButtonBase().
					Style(style.Cursor(style.CursorPointer), style.Radius(6)).
					OnClick(func() { onOpenFile(target) }).
					Children(func() {
						InlinePartChip(p, pt, nil)
					})
			} else {
				InlinePartChip(p, pt, nil)
			}
		}
	})
}
