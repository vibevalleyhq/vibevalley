package blockeditor

import (
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

type inlineEditorSession struct {
	p            design.Palette
	ctx          *DocContext
	bid          string
	st           InlineTextStyle
	draft        *myui.Signal[string]
	doc          *richtext.Document
	heightSig    *myui.Signal[float32]
	minH         float32
	initialMD    string
	lastEditorMD string
	committed    bool
}

func newInlineEditorSession(
	p design.Palette,
	ctx *DocContext,
	blk protocol.DocBlock,
	st InlineTextStyle,
) *inlineEditorSession {
	st = resolveInlineStyle(p, st)
	draft := ctx.EditDraft
	if draft == nil {
		initial, _ := blk.Kind.PrimaryText()
		draft = myui.NewSignal(initial)
	}
	bid := blk.ID
	initialMD := draft.Peek()
	minH := float32(math.Ceil(float64(st.FontSize * st.LineHeight)))
	initText := MarkdownToRichText(initialMD, ctx.Issues)
	doc := richtext.NewDocument(initText)
	if ctx.InitialCaret != nil && *ctx.InitialCaret >= 0 {
		c := min(*ctx.InitialCaret, initText.Len())
		doc.SetSelection(c, c)
	}
	return &inlineEditorSession{
		p:            p,
		ctx:          ctx,
		bid:          bid,
		st:           st,
		draft:        draft,
		doc:          doc,
		heightSig:    myui.NewSignal(initialEditorHeight(bid, initialMD, st)),
		minH:         minH,
		initialMD:    initialMD,
		lastEditorMD: initialMD,
	}
}

func syncInlineEditorHeight(s *inlineEditorSession) {
	ch, ok := s.doc.ContentHeight()
	if !ok || ch <= 0 {
		return
	}
	next := max(s.minH, float32(math.Ceil(float64(ch))))
	if math.Abs(float64(next-s.heightSig.Peek())) > 0.5 {
		s.heightSig.Set(next)
	}
}

func currentInlineEditorMD(s *inlineEditorSession) string {
	if ext := s.draft.Peek(); ext != s.lastEditorMD {
		s.lastEditorMD = ext
		s.doc.SetText(MarkdownToRichText(ext, s.ctx.Issues))
		return ext
	}
	return RichTextToMarkdown(s.doc.Text())
}

func syncInlineEditorDraft(s *inlineEditorSession) string {
	md := RichTextToMarkdown(s.doc.Text())
	s.lastEditorMD = md
	s.draft.Set(md)
	if s.ctx.OnDraftChange != nil {
		s.ctx.OnDraftChange(s.bid, md)
	}
	return md
}

func commitInlineEditor(s *inlineEditorSession) {
	if s.committed {
		return
	}
	s.committed = true
	md := currentInlineEditorMD(s)
	if s.ctx.IsActiveEditing == nil || s.ctx.IsActiveEditing(s.bid) {
		s.lastEditorMD = md
		s.draft.Set(md)
	}
	if s.ctx.OnCommitEdit != nil {
		s.ctx.OnCommitEdit(s.bid, md)
	}
}

func handleInlineEditorFocusLeave(s *inlineEditorSession) {
	if s.committed {
		return
	}
	if s.ctx.IsActiveEditing != nil && !s.ctx.IsActiveEditing(s.bid) {
		return
	}
	if s.ctx.OnBlurEdit != nil {
		s.ctx.OnBlurEdit(s.bid, currentInlineEditorMD(s))
		return
	}
	commitInlineEditor(s)
}

func emitInlineEditorSelectedComment(s *inlineEditorSession) {
	if s.ctx.OnAddComment == nil {
		return
	}
	a, b := s.doc.Selection()
	if a == b {
		return
	}
	if a > b {
		a, b = b, a
	}
	tx := s.doc.Text()
	n := tx.Len()
	start, end := min(max(a, 0), n), min(max(b, 0), n)
	if end <= start {
		return
	}
	quote := strings.TrimSpace(tx.Slice(start, end).String())
	s.doc.SetSelection(end, end)
	s.ctx.OnAddComment(s.bid, uint32(start), uint32(end), quote)
}

func buildInlineEditorTheme(p design.Palette, st InlineTextStyle) *richtext.Theme {
	return &richtext.Theme{
		Text:           st.TextColor,
		Muted:          p.Faint,
		Link:           p.Link,
		Caret:          p.Accent,
		Selection:      p.Accent.Alpha(0.23),
		CodeFont:       design.DefaultTypography.Mono,
		CodeSize:       max(11, st.FontSize-1.5) / st.FontSize,
		Code:           p.Ink,
		CodeBackground: p.InlineCode,
	}
}

func renderInlineEditorFormatBar(s *inlineEditorSession, wrapper myui.Element) {
	myui.AttachTo(wrapper, myui.Placement{Side: myui.SideTop, Align: style.Start, Offset: 4}, func(_ myui.Element) {
		myui.Row().
			Label("block-format-bar-"+s.bid).
			KeepFocus().
			Style(
				style.ZIndex(15),
				style.Padding(4),
				style.Gap(2),
				style.Align(style.Center),
				style.Radius(design.DefaultRadii.LG),
				style.Background(s.p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(s.p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: s.p.Float}),
			).
			Children(func() {
				renderInlineFormatAction(s, "bold", "B", s.doc.ToggleBold)
				renderInlineFormatAction(s, "italic", "I", s.doc.ToggleItalic)
				renderInlineFormatAction(s, "strike", "S", s.doc.ToggleStrikethrough)
				renderInlineFormatAction(s, "code", "Code", s.doc.ToggleCode)
				if s.ctx.OnAddComment != nil {
					design.PillDivider(s.p)
					design.ActionButtonWithIcon("chat", locales.NotesComments(), design.ButtonGhost, s.p).
						Label("fmt-comment-"+s.bid).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { emitInlineEditorSelectedComment(s) })
				}
			})
	})
}

func renderInlineFormatAction(s *inlineEditorSession, id, lbl string, fn func()) {
	design.ActionButton(lbl, design.ButtonGhost, s.p).
		Label("fmt-"+id+"-"+s.bid).
		Style(style.Height(24), style.PaddingX(6)).
		OnClick(func() {
			fn()
			syncInlineEditorDraft(s)
		})
}

func decorateInlineEditorSpans(s *inlineEditorSession, in []myui.Span) []myui.Span {
	var plainBuilder strings.Builder
	for _, sp := range in {
		plainBuilder.WriteString(sp.Text)
	}
	decos := ResolveBlockDecorations(s.p, s.ctx, s.bid, plainBuilder.String())
	out := make([]myui.Span, len(in))
	for i, sp := range in {
		out[i] = applyInlineEditorSpanStyle(sp, s.st)
	}
	return DecorateEditorSpans(s.p, out, decos)
}

func applyInlineEditorSpanStyle(sp myui.Span, st InlineTextStyle) myui.Span {
	resolved := style.Resolve(sp.Style)
	var extra []style.Attr
	if st.FontWeight > design.FontWeightRegular && int(resolved.FontWeight()) < st.FontWeight {
		extra = append(extra, style.FontWeight(style.Weight(st.FontWeight)))
	}
	if st.Italic && !resolved.Italic() {
		extra = append(extra, style.Italic(true))
	}
	if st.Strikethrough && !resolved.Strikethrough() {
		extra = append(extra, style.Strikethrough(true))
	}
	extra = appendInlineEditorFontAttrs(extra, st, resolved)
	if len(extra) > 0 {
		sp.Style = style.Of(append([]style.Attr{sp.Style}, extra...)...)
	}
	return sp
}

func appendInlineEditorFontAttrs(extra []style.Attr, st InlineTextStyle, resolved style.Resolved) []style.Attr {
	if st.Monospace {
		return extra
	}
	if resolved.Font() == design.DefaultTypography.Mono {
		return append(extra, style.Padding(1, 5), style.LetterSpacing(0))
	}
	extra = append(extra, style.FontFeatures("chws"))
	if st.LetterSpacing != 0 {
		extra = append(extra, style.LetterSpacing(st.LetterSpacing))
	}
	return extra
}

func resolveInlineEditorTagStyle(p design.Palette, tag string) style.Attr {
	if strings.HasPrefix(tag, vvRefTagNotePrefix) || strings.HasPrefix(tag, vvRefTagIssuePrefix) {
		attrs := []style.Attr{
			style.Background(p.InlineCode),
			style.TextColor(p.Ink),
			style.Padding(1, 5),
			style.Radius(design.DefaultRadii.SM),
		}
		return style.Of(attrs...)
	}
	return emptyTagStyle
}

func handleInlineEditorChange(s *inlineEditorSession) {
	md := syncInlineEditorDraft(s)
	syncInlineEditorHeight(s)
	if res, ok := TryApplyInputRule(md, s.bid, false); ok && res.Block != nil && s.ctx.OnUpdateBlock != nil {
		s.ctx.OnUpdateBlock(*res.Block)
		if pt, ok2 := res.Block.Kind.PrimaryText(); ok2 {
			s.lastEditorMD = pt
			s.draft.Set(pt)
			s.doc.SetText(MarkdownToRichText(pt, s.ctx.Issues))
		}
		return
	}
	if trig, ok := note.DetectSlashTrigger(md, nil); ok && s.ctx.OnOpenSlashMenu != nil {
		s.ctx.OnOpenSlashMenu(s.bid, trig.Query)
		return
	}
	_, caret := s.doc.Selection()
	if q, _, _, ok := DetectWikilinkTriggerAtCaret(s.doc.Text().String(), caret); ok && s.ctx.OnOpenWikilinkMenu != nil {
		s.ctx.OnOpenWikilinkMenu(s.bid, q)
	}
}

func handleInlineEditorKey(s *inlineEditorSession, key myui.Key, mods myui.Modifiers) bool {
	if s.ctx.OnKeyIntercept != nil {
		a, b := s.doc.Selection()
		if s.ctx.OnKeyIntercept(s.bid, key, mods, a, b, currentInlineEditorMD(s)) {
			return true
		}
	}
	if handleInlineEditorShortcut(s, key, mods) {
		return true
	}
	return handleInlineEditorNavKey(s, key, mods)
}

func handleInlineEditorShortcut(s *inlineEditorSession, key myui.Key, mods myui.Modifiers) bool {
	if mods&(myui.Cmd|myui.Ctrl) == 0 {
		return false
	}
	switch {
	case mods&myui.Alt != 0 && key == myui.KeyM:
		emitInlineEditorSelectedComment(s)
		return true
	case key == myui.KeyB:
		s.doc.ToggleBold()
		syncInlineEditorDraft(s)
		return true
	case key == myui.KeyI:
		s.doc.ToggleItalic()
		syncInlineEditorDraft(s)
		return true
	case key == myui.KeyE:
		s.doc.ToggleCode()
		syncInlineEditorDraft(s)
		return true
	default:
		return false
	}
}

func handleInlineEditorNavKey(s *inlineEditorSession, key myui.Key, mods myui.Modifiers) bool {
	switch {
	case key == myui.KeyTab && mods&myui.Shift != 0:
		if s.ctx.OnOutdentBlock != nil {
			s.ctx.OnOutdentBlock(s.bid)
			return true
		}
	case key == myui.KeyTab && mods == 0:
		if s.ctx.OnIndentBlock != nil {
			s.ctx.OnIndentBlock(s.bid)
			return true
		}
	case key == myui.KeyBackspace && mods == 0:
		return handleInlineEditorBackspace(s)
	case key == myui.KeyEnter && mods == 0:
		return handleInlineEditorEnter(s)
	case key == myui.KeyEscape:
		if s.ctx.OnCancelEdit != nil {
			s.committed = true
			s.ctx.OnCancelEdit(s.bid)
			return true
		}
	}
	return false
}

func handleInlineEditorBackspace(s *inlineEditorSession) bool {
	a, b := s.doc.Selection()
	if a != 0 || b != 0 || s.ctx.OnMergeBackward == nil {
		return false
	}
	if s.ctx.OnMergeBackward(s.bid, currentInlineEditorMD(s)) {
		s.committed = true
		return true
	}
	return false
}

func handleInlineEditorEnter(s *inlineEditorSession) bool {
	md := currentInlineEditorMD(s)
	s.lastEditorMD = md
	s.draft.Set(md)
	if applyInlineEditorEnterRule(s, md) {
		return true
	}
	if s.ctx.OnSplitBlock != nil {
		splitInlineEditorAtSelection(s)
		return true
	}
	commitInlineEditor(s)
	return true
}

func applyInlineEditorEnterRule(s *inlineEditorSession, md string) bool {
	res, ok := TryApplyInputRule(md, s.bid, true)
	if !ok || s.ctx.OnUpdateBlock == nil {
		return false
	}
	if res.Block != nil {
		s.ctx.OnUpdateBlock(*res.Block)
		return true
	}
	if res.SpecialDefaultType != "" {
		b := DefaultBlockForKind(protocol.BlockKindType(res.SpecialDefaultType))
		b.ID = s.bid
		s.ctx.OnUpdateBlock(b)
		return true
	}
	return false
}

func splitInlineEditorAtSelection(s *inlineEditorSession) {
	start, caret := s.doc.Selection()
	if start > caret {
		start, caret = caret, start
	}
	tx := s.doc.Text()
	n := tx.Len()
	caret = min(max(caret, 0), n)
	beforeMD := RichTextToMarkdown(tx.Slice(0, min(max(start, 0), n)))
	afterMD := RichTextToMarkdown(tx.Slice(caret, n))
	s.committed = true
	s.ctx.OnSplitBlock(s.bid, beforeMD, afterMD)
}

func bindInlineEditorWatchers(s *inlineEditorSession, ed myui.Element) {
	if s.ctx.OnSelectionChange != nil {
		myui.Watch(func() [2]int {
			a, b := s.doc.Selection()
			return [2]int{a, b}
		}, func(sel, prev [2]int) {
			if sel == prev {
				return
			}
			a, b := sel[0], sel[1]
			if a > b {
				a, b = b, a
			}
			s.ctx.OnSelectionChange(s.bid, uint32(max(0, a)), uint32(max(0, b)))
		})
	}
	myui.Watch(s.draft.Get, func(next, _ string) {
		if next != s.lastEditorMD {
			s.lastEditorMD = next
			s.doc.SetText(MarkdownToRichText(next, s.ctx.Issues))
			syncInlineEditorHeight(s)
		}
	})
	edSize := ed.Size()
	myui.Watch(edSize.Get, func(_, _ myui.Size) { syncInlineEditorHeight(s) })
	myui.Watch(s.doc.Version, func(_, _ uint64) { syncInlineEditorHeight(s) })
}
