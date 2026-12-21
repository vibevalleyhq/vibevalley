package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// QueuedPrompt is one prompt waiting in a session's pending queue.
// When Paused is true (e.g. restored across app restart), it will not auto-drain until manually triggered.
type QueuedPrompt struct {
	SendKey     string   `json:"sendKey,omitempty"`
	ID          string   `json:"id,omitempty"`
	Text        string   `json:"text,omitempty"`
	Attachments []string `json:"attachments,omitempty"`
	AttachNames []string `json:"attachNames,omitempty"`
	Paused      bool     `json:"paused,omitempty"`
}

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
			displayName := cur.Name
			if displayName == "" {
				displayName = design.TruncateRunes(cur.ID, 18)
			} else {
				displayName = design.TruncateRunes(displayName, 30)
			}
			isDoc := cur.IsDocument || IsDocumentFilename(cur.Name)
			rowEl := myui.Row().
				Label(fmt.Sprintf("chat-user-att-file-%d-%d", props.Seq, idx)).
				Tooltip(cur.Name).
				Style(style.Height(26), style.Padding(0, 8, 0, 8), style.Gap(6), style.Align(style.Center), style.Radius(6), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
				Children(func() {
					if cur.Name != "" {
						design.FileIcon(cur.Name, false, false, 12.5, p)
					} else {
						design.Icon("media", 12, p.Muted)
					}
					myui.Text(displayName).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
					if isDoc {
						myui.Text(DocumentExtBadge(cur.Name, cur.Size)).Style(design.FontSans(), style.FontSize(9.5), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent), style.SingleLine(true))
					}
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
			if pt.Kind == "file" && !pt.IsDir && onOpenFile != nil {
				target := pt.Path
				if target == "" {
					target = pt.Label
				}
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
