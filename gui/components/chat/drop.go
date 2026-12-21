package chat

import (
	"path/filepath"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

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
			PassThrough(true).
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
