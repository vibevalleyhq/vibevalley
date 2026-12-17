package chat

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"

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
				displayName = TruncateRunes(cur.ID, 18)
			} else {
				displayName = TruncateRunes(displayName, 30)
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

// IsImageFilename reports whether name has a supported image file extension.
func IsImageFilename(name string) bool {
	return reImageExt.MatchString(strings.TrimSpace(name))
}

// IsDocumentFilename reports whether name has a document extension handled as a dedicated document attachment.
func IsDocumentFilename(name string) bool {
	return reDocExt.MatchString(strings.TrimSpace(name))
}

// DocumentExtBadge returns a compact uppercase badge (e.g. "PDF · 1.2 MB" or "DOCX") for document attachments.
func DocumentExtBadge(name string, size int64) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(strings.TrimSpace(name)), "."))
	if ext == "" {
		ext = "DOC"
	} else if ext == "MARKDOWN" {
		ext = "MD"
	}
	if size > 0 {
		return ext + " · " + design.FormatHumanBytes(size)
	}
	return ext
}

func pathNeedsMentionQuote(p string) bool {
	for _, r := range p {
		if unicode.IsSpace(r) || r == '"' {
			return true
		}
		if strings.ContainsRune("（），。！？；：、【】「」《》", r) {
			return true
		}
	}
	return false
}

// FormatPathMention formats a file or directory path into an inline `@path` or `@"path with spaces"` token.
func FormatPathMention(rawPath string, isDir bool) string {
	p := filepath.ToSlash(strings.TrimSpace(rawPath))
	p = strings.ReplaceAll(p, "\r", "")
	p = strings.ReplaceAll(p, "\n", "")
	p = strings.ReplaceAll(p, `"`, "")
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "./") && len(p) > 2 {
		p = strings.TrimPrefix(p, "./")
	}
	if isDir && p != "/" && !strings.HasSuffix(p, "/") {
		p += "/"
	}
	if pathNeedsMentionQuote(p) {
		return `@"` + p + `"`
	}
	return "@" + p
}

// AppendPathMentions appends unique `@path` tokens to draft while preserving existing prose and cursor spacing.
func AppendPathMentions(draft string, tokens []string) string {
	if len(tokens) == 0 {
		return draft
	}
	existing := make(map[string]bool)
	for _, part := range ExtractDraftParts(draft) {
		if part.Kind == "file" {
			existing[part.Token] = true
			if part.Path != "" {
				existing["path:"+part.Path] = true
			}
		}
	}
	var added []string
	for _, tok := range tokens {
		tok = strings.TrimSpace(tok)
		if tok == "" || existing[tok] {
			continue
		}
		rawPath := strings.TrimPrefix(tok, "@")
		rawPath = strings.Trim(rawPath, `"`)
		if rawPath != "" && existing["path:"+rawPath] {
			continue
		}
		existing[tok] = true
		if rawPath != "" {
			existing["path:"+rawPath] = true
		}
		added = append(added, tok)
	}
	if len(added) == 0 {
		return draft
	}
	joined := strings.Join(added, " ")
	if strings.TrimSpace(draft) == "" {
		return joined + " "
	}
	if strings.HasSuffix(draft, " ") || strings.HasSuffix(draft, "\n") || strings.HasSuffix(draft, "\t") {
		return draft + joined + " "
	}
	return draft + " " + joined + " "
}

// BindPathDropTarget attaches both external OS file/folder drop (OnFileDrop) and in-app workspace
// file/folder drag-drop (OnDrop[design.PathDrag]) onto el, tracking active hover in overSig.
func BindPathDropTarget(el myui.Element, overSig *myui.Signal[bool], onDropPaths func([]string)) myui.Element {
	if onDropPaths == nil {
		return el
	}
	var fileOver, itemOver bool
	syncOver := func() {
		if overSig != nil {
			overSig.Set(fileOver || itemOver)
		}
	}
	el.OnFileDragOver(func(over bool) {
		fileOver = over
		syncOver()
	}).OnFileDrop(func(files []string) {
		fileOver = false
		syncOver()
		if len(files) > 0 {
			onDropPaths(files)
		}
	}).OnDragOver(func(_ design.PathDrag, over bool) {
		itemOver = over
		syncOver()
	}).OnDrop(func(d design.PathDrag, _ myui.Point) {
		itemOver = false
		syncOver()
		if p := strings.TrimSpace(d.Path); p != "" {
			if d.IsDir && p != "/" && !strings.HasSuffix(p, "/") && !strings.HasSuffix(p, `\`) {
				p += "/"
			}
			onDropPaths([]string{p})
		}
	})
	return el
}

// SessionDropOverlay renders a calm translucent drop cue across the ChatUI feed viewport when files/folders hover over it.
func SessionDropOverlay(p design.Palette, visible func() bool, zh bool) {
	if visible == nil {
		return
	}
	myui.Show(visible, func() {
		title := design.PickLocale(zh, "松手添加到当前对话", "Drop files or folders into chat")
		sub := design.PickLocale(
			zh,
			"图片与文档自动转为附件 · 文件夹、代码与大文件引用路径",
			"Images & documents attach · Folders, code & large files link by path",
		)
		myui.Box().
			Label("chat-session-drop-overlay").
			Style(
				style.Position(style.Absolute),
				style.Top(8),
				style.Right(12),
				style.Bottom(8),
				style.Left(12),
				style.ZIndex(40),
				style.Radius(14),
				style.Background(p.Page.Alpha(0.88)),
				style.BorderWidth(1.5),
				style.BorderColor(p.Accent),
				style.Align(style.Center),
				style.Justify(style.Center),
			).
			Children(func() {
				myui.Column().
					Style(
						style.Padding(18, 24, 18, 24),
						style.Gap(6),
						style.Align(style.Center),
						style.Radius(12),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Raise}),
					).
					Children(func() {
						design.Icon("attach", 20, p.Accent)
						design.Text(title, design.RoleHeading, p, style.TextColor(p.Ink))
						design.Text(sub, design.RoleCaption, p, style.TextColor(p.Muted))
					})
			})
	})
}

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
		agentBodyAttrs,
		style.LineHeight(1.4),
		style.MaxLines(2),
	)
	contextQuoteCodeText = style.Of(
		agentMonoAttrs,
		style.SingleLine(false),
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
	welcomeGrid = style.Of(
		style.Direction(style.Horizontal),
		style.Wrap(true),
		style.Width(style.Percent(100)),
		style.MaxWidth(560),
		style.Gap(8),
		style.Padding(4, 0, 0, 0),
		style.Align(style.Stretch),
	)
	welcomeCardBase = style.Of(
		style.Direction(style.Horizontal),
		style.Grow(1),
		style.Basis(240),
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
	msgActionsChromeQuiet = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(3),
		style.Opacity(0.42),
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

	iconName := "quote"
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
					design.CompactIconButton("close", design.PickLocale(props.Zh, "移除引用", "Remove quote"), design.CompactToneDefault, p).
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
					myui.Text(preview).Style(agentBodyAttrs, style.TextColor(p.Muted), style.MaxLines(3)).TooltipTruncated()
				}
			})
		})
}

func renderContextChip(p design.Palette, icon, text string, mono bool) {
	base := agentCaptionAttrs
	if mono {
		base = agentMonoAttrs
	}
	myui.Row().
		BaseStyle(welcomeChipBase, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			design.Icon(icon, 11, p.Muted)
			myui.Text(text).Style(base, style.TextColor(p.Muted))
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
					design.ActionButtonWithIcon("terminal", design.PickLocale(props.Zh, "在终端运行", "Run in Terminal"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-run-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(func() { props.OnRunShellCode(b.Code) })
				}
				if isDiff && props.OnCompareDiff != nil {
					design.ActionButtonWithIcon("diff", design.PickLocale(props.Zh, "应用 / 对比变更", "Compare / Diff"), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-diff-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(props.OnCompareDiff)
				}
				if b.FilePathHint != "" && props.OnOpenFile != nil {
					fp := b.FilePathHint
					design.ActionButtonWithIcon("file", design.PickLocale(props.Zh, "打开 ", "Open ")+filepath.Base(fp), design.ButtonSecondary, p).
						Label(fmt.Sprintf("chat-code-open-%d-%d", props.Seq, b.Index)).
						Style(style.Height(24), style.PaddingX(8), style.Radius(design.DefaultRadii.Full)).
						OnClick(func() { props.OnOpenFile(fp) })
				}
			}
		})
}
