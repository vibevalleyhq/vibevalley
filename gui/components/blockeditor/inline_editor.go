package blockeditor

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

var (
	reInlineIssueWiki = regexp.MustCompile(`\[\[issue:(\d+)(?:\|([^\]\n]+))?\]\]`)
	emptyTagStyle     = style.Of()

	readHeightMu    sync.Mutex
	readHeightCache = make(map[string]float32)
)

func recordBlockReadHeight(bid string, h float32) {
	if bid == "" || h <= 0 {
		return
	}
	readHeightMu.Lock()
	if len(readHeightCache) > 256 {
		clear(readHeightCache)
	}
	readHeightCache[bid] = h
	readHeightMu.Unlock()
}

func takeBlockReadHeight(bid string) (float32, bool) {
	if bid == "" {
		return 0, false
	}
	readHeightMu.Lock()
	h, ok := readHeightCache[bid]
	delete(readHeightCache, bid)
	readHeightMu.Unlock()
	return h, ok && h > 0
}

const inlineBodyLineHeight float32 = 1.6

// InlineTextStyle configures typography for isomorphic read/edit inline blocks.
type InlineTextStyle struct {
	FontSize      float32
	FontWeight    int
	TextColor     style.Color
	Strikethrough bool
	Italic        bool
	Placeholder   string
	Monospace     bool
}

func defaultInlineStyle(p design.Palette) InlineTextStyle {
	return InlineTextStyle{
		FontSize:   14,
		FontWeight: design.FontWeightRegular,
		TextColor:  p.Ink,
	}
}

func resolveInlineStyle(p design.Palette, st InlineTextStyle) InlineTextStyle {
	if st.FontSize <= 0 {
		st.FontSize = 14
	}
	if st.FontWeight <= 0 {
		st.FontWeight = design.FontWeightRegular
	}
	if st.TextColor == (style.Color{}) {
		st.TextColor = p.Ink
	}
	return st
}

// DetectWikilinkTrigger detects an unclosed `[[query` trigger at the end of text.
func DetectWikilinkTrigger(text string) (query string, startIdx int, ok bool) {
	idx := strings.LastIndex(text, "[[")
	if idx < 0 {
		return "", 0, false
	}
	tail := text[idx+2:]
	if strings.Contains(tail, "]]") || strings.Contains(tail, "\n") {
		return "", 0, false
	}
	return tail, idx, true
}

// RenderEditableOrRichText renders InlineEditor when blk is currently active for editing,
// or RenderInlineRichText in read state (clicking enters isomorphic edit mode when not ReadOnly).
func RenderEditableOrRichText(p design.Palette, ctx *DocContext, blk protocol.DocBlock, text string, st InlineTextStyle) {
	st = resolveInlineStyle(p, st)
	if ctx != nil && ctx.isEditing(blk.ID) {
		InlineEditor(p, ctx, blk, st)
		return
	}
	bid := blk.ID
	initial := text
	minH := float32(math.Ceil(float64(st.FontSize * inlineBodyLineHeight)))
	box := myui.Box().
		Key("block-read-"+bid).
		Label("block-read-"+bid).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(minH),
			style.PaddingRight(1),
		)
	if ctx != nil && !ctx.ReadOnly {
		box = box.Style(style.Cursor(style.CursorText))
		startFn := func(id, initTxt string) {
			if ctx.OnStartEdit != nil {
				ctx.OnStartEdit(id, initTxt)
			} else if ctx.OnBlockClick != nil {
				ctx.OnBlockClick(id)
			}
		}
		if ctx.ReadHitTargets != nil {
			var shiftFn func(string)
			if ctx.OnSelectBlock != nil {
				shiftFn = func(id string) { ctx.OnSelectBlock(id, true) }
			}
			ctx.ReadHitTargets.Register(ReadBlockHitTarget{
				BlockID:      bid,
				Text:         initial,
				Box:          box,
				OnStartEdit:  startFn,
				OnShiftClick: shiftFn,
			})
		} else {
			box = box.OnClick(func() {
				if h := box.LayoutBounds().H; h > 0 {
					recordBlockReadHeight(bid, h)
				}
				startFn(bid, initial)
			})
		}
	}
	box.Children(func() {
		RenderInlineRichText(p, ctx, text, st)
	})
}

// RenderInlineRichText renders read-state rich Markdown spans and interactive entity chips
// inside a native MyGo `myui.RichText` paragraph so words, CJK punctuation, inline code,
// and chips flow together with uniform line height (matching Rust `RichInlineRead.tsx`).
func RenderInlineRichText(p design.Palette, ctx *DocContext, text string, st InlineTextStyle) {
	st = resolveInlineStyle(p, st)
	font := design.DefaultTypography.Sans
	if st.Monospace {
		font = design.DefaultTypography.Mono
	}
	if strings.TrimSpace(text) == "" {
		ph := st.Placeholder
		if ph == "" {
			ph = locales.NotesEditParagraphOrType()
		}
		myui.Text(ph).Style(
			style.Font(font),
			style.FontSize(st.FontSize),
			style.LineHeight(inlineBodyLineHeight),
			style.FontWeight(st.FontWeight),
			style.TextColor(p.Faint),
		)
		return
	}

	var dir *rich.IssueDirectory
	if ctx != nil && len(ctx.Issues) > 0 {
		dir = newRichIssueDirectory(ctx.Issues)
	}

	spans := rich.ParseInlineSpans(text)
	rtAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Font(font),
		style.FontSize(st.FontSize),
		style.LineHeight(inlineBodyLineHeight),
		style.FontWeight(style.Weight(st.FontWeight)),
		style.TextColor(st.TextColor),
	}
	if st.Italic {
		rtAttrs = append(rtAttrs, style.Italic(true))
	}
	if st.Strikethrough {
		rtAttrs = append(rtAttrs, style.Strikethrough(true))
	}
	myui.RichText(func() {
		for _, sp := range spans {
			switch sp.Kind {
			case "hardBreak":
				myui.Text("\n")
			case "ref":
				if sp.Target != nil {
					renderInlineRefChip(p, ctx, sp.Target, dir)
				}
			case "text":
				renderInlineSpanText(p, ctx, sp, st, dir)
			}
		}
	}).Style(rtAttrs...)
}

func renderInlineRefChip(p design.Palette, ctx *DocContext, ref *rich.VvInlineRef, dir *rich.IssueDirectory) {
	switch ref.Kind {
	case "note":
		lbl := ref.Label
		if lbl == "" {
			lbl = ref.ID
		}
		renderNoteWikiChip(p, ctx, ref.ID, lbl)
	case "issue":
		if num64, err := strconv.ParseUint(strings.TrimPrefix(ref.ID, "#"), 10, 32); err == nil {
			renderCompactIssueChip(p, ctx, uint32(num64), dir)
			return
		}
		renderEntityBadge(p, ref.Raw, p.Muted, nil)
	default:
		renderEntityBadge(p, ref.Label, p.Muted, nil)
	}
}

func renderInlineSpanText(p design.Palette, ctx *DocContext, sp rich.VvInlineSpan, base InlineTextStyle, dir *rich.IssueDirectory) {
	var bold, italic, code, strike bool
	var href string
	for _, m := range sp.Marks {
		switch m.Kind {
		case "bold", "strong":
			bold = true
		case "italic", "em":
			italic = true
		case "code":
			code = true
		case "strike", "strikethrough":
			strike = true
		case "link":
			href = m.Href
		}
	}

	if code {
		// Restrained inline code run hugging glyphs cleanly inside myui.RichText.
		myui.Text(sp.Text).Style(
			design.FontMono(),
			style.FontSize(max(11, base.FontSize-1.5)),
			style.TextColor(p.CodeInk),
			style.Background(p.Side),
			style.Padding(1, 3),
			style.Radius(3),
		)
		return
	}

	if href != "" {
		url := href
		lnk := myui.Text(sp.Text).
			Style(
				style.TextColor(p.Accent),
				style.Underline(true),
				style.Cursor(style.CursorPointer),
			).
			Tooltip(url)
		if ctx != nil && ctx.OnOpenURL != nil {
			lnk.OnClick(func() { ctx.OnOpenURL(url) })
		}
		return
	}

	renderTextWithIssueWikilinks(p, ctx, sp.Text, base, bold, italic || base.Italic, strike || base.Strikethrough, dir)
}

func renderTextWithIssueWikilinks(
	p design.Palette,
	ctx *DocContext,
	text string,
	base InlineTextStyle,
	bold, italic, strike bool,
	dir *rich.IssueDirectory,
) {
	locs := reInlineIssueWiki.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		renderEntitiesSegment(p, ctx, text, base, bold, italic, strike, dir)
		return
	}
	pos := 0
	for _, loc := range locs {
		if loc[0] > pos {
			renderEntitiesSegment(p, ctx, text[pos:loc[0]], base, bold, italic, strike, dir)
		}
		numStr := text[loc[2]:loc[3]]
		if num64, err := strconv.ParseUint(numStr, 10, 32); err == nil {
			renderCompactIssueChip(p, ctx, uint32(num64), dir)
		}
		pos = loc[1]
	}
	if pos < len(text) {
		renderEntitiesSegment(p, ctx, text[pos:], base, bold, italic, strike, dir)
	}
}

func renderEntitiesSegment(
	p design.Palette,
	ctx *DocContext,
	segment string,
	base InlineTextStyle,
	bold, italic, strike bool,
	dir *rich.IssueDirectory,
) {
	tokens := rich.ScanInlineEntities(segment, true)
	for _, tok := range tokens {
		switch tok.Kind {
		case rich.InlineEntityIssue:
			renderCompactIssueChip(p, ctx, tok.IssueNumber, dir)
		case rich.InlineEntityNote:
			renderNoteWikiChip(p, ctx, tok.NoteID, tok.NoteLabel)
		case rich.InlineEntityMention:
			renderEntityBadge(p, "@"+tok.MentionName, p.InfoInk, nil)
		case rich.InlineEntityFileLink:
			url := tok.Text
			renderEntityBadge(p, tok.Text, p.Accent, func() {
				if ctx != nil && ctx.OnOpenURL != nil {
					ctx.OnOpenURL(url)
				}
			})
		default:
			var attrs []style.Attr
			if bold && base.FontWeight < design.FontWeightSemibold {
				attrs = append(attrs, style.FontWeight(design.FontWeightSemibold))
			}
			if italic {
				attrs = append(attrs, style.Italic(true))
			}
			if strike {
				attrs = append(attrs, style.Strikethrough(true))
			}
			t := myui.Text(tok.Text)
			if len(attrs) > 0 {
				t.Style(attrs...)
			}
		}
	}
}

// renderCompactIssueChip renders an issue ref strictly as its short `#N` pill (matching Rust
// `vvRefDisplay`), with a full-title tooltip so inline prose never breaks around long titles.
func renderCompactIssueChip(p design.Palette, ctx *DocContext, num uint32, dir *rich.IssueDirectory) {
	var onPress func(uint32)
	if ctx != nil {
		onPress = ctx.OnNavigateIssue
	}
	rich.RenderIssueChip(p, num, true, dir, onPress)
}

func renderNoteWikiChip(p design.Palette, ctx *DocContext, noteID, label string) {
	if label == "" {
		label = noteID
	}
	id := noteID
	myui.ButtonBase().
		Label("wikilink-note-"+id).
		Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.Gap(4),
			style.PaddingX(6),
			style.PaddingY(1),
			style.MarginX(2),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover), style.BorderColor(p.LineStrong)),
		).
		OnClick(func() {
			if ctx != nil && ctx.OnNavigateNote != nil {
				ctx.OnNavigateNote(id)
			}
		}).
		Children(func() {
			design.Icon("notes", 11, p.Muted)
			design.Text(label, design.RoleMuted, p, style.TextColor(p.Ink), style.SingleLine(true))
		})
}

func renderEntityBadge(p design.Palette, label string, col style.Color, onClick func()) {
	btn := myui.ButtonBase().
		Style(
			style.Direction(style.Horizontal),
			style.Align(style.Center),
			style.PaddingX(5),
			style.PaddingY(1),
			style.MarginX(2),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		)
	if onClick != nil {
		btn = btn.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).OnClick(onClick)
	}
	btn.Children(func() {
		design.Text(label, design.RoleMuted, p, style.TextColor(col), style.SingleLine(true))
	})
}

func initialEditorHeight(bid, text string, fontSize float32) float32 {
	lineH := float32(math.Ceil(float64(fontSize * inlineBodyLineHeight)))
	if h, ok := takeBlockReadHeight(bid); ok && h >= lineH {
		return float32(math.Ceil(float64(h)))
	}
	lines := strings.Count(text, "\n") + 1
	return max(lineH, float32(lines)*lineH)
}

// InlineEditor renders an isomorphic, borderless WYSIWYG block editor powered by MyGo's native
// `ui/richtext` engine (matching Rust `RichInlineField.tsx`): 0px box shift from read mode,
// selection-only floating format bar, live Markdown shortcuts, `/` SlashMenu, `[[` WikilinkMenu,
// Enter split/commit, Tab indent/outdent, Escape cancel, and blur auto-commit.
func InlineEditor(p design.Palette, ctx *DocContext, blk protocol.DocBlock, st InlineTextStyle) {
	if ctx == nil {
		return
	}
	st = resolveInlineStyle(p, st)
	draft := ctx.EditDraft
	if draft == nil {
		initial, _ := blk.Kind.PrimaryText()
		draft = myui.NewSignal(initial)
	}
	bid := blk.ID
	initialMD := draft.Peek()
	lastEditorMD := initialMD
	committed := false
	minH := float32(math.Ceil(float64(st.FontSize * inlineBodyLineHeight)))
	initText := MarkdownToRichText(initialMD, ctx.Issues)
	doc := richtext.NewDocument(initText)
	if ctx.InitialCaret != nil && *ctx.InitialCaret >= 0 {
		c := min(*ctx.InitialCaret, initText.Len())
		doc.SetSelection(c, c)
	}
	heightSig := myui.NewSignal(initialEditorHeight(bid, initialMD, st.FontSize))

	syncHeight := func() {
		if ch, ok := doc.ContentHeight(); ok && ch > 0 {
			next := max(minH, float32(math.Ceil(float64(ch))))
			if math.Abs(float64(next-heightSig.Peek())) > 0.5 {
				heightSig.Set(next)
			}
		}
	}

	currentMD := func() string {
		if ext := draft.Peek(); ext != lastEditorMD {
			lastEditorMD = ext
			doc.SetText(MarkdownToRichText(ext, ctx.Issues))
			return ext
		}
		return RichTextToMarkdown(doc.Text())
	}

	syncDraftFromDoc := func() string {
		md := RichTextToMarkdown(doc.Text())
		lastEditorMD = md
		draft.Set(md)
		if ctx.OnDraftChange != nil {
			ctx.OnDraftChange(bid, md)
		}
		return md
	}

	commitNow := func() {
		if committed {
			return
		}
		committed = true
		md := currentMD()
		if ctx.IsActiveEditing == nil || ctx.IsActiveEditing(bid) {
			lastEditorMD = md
			draft.Set(md)
		}
		if ctx.OnCommitEdit != nil {
			ctx.OnCommitEdit(bid, md)
		}
	}

	font := design.DefaultTypography.Sans
	if st.Monospace {
		font = design.DefaultTypography.Mono
	}
	ph := st.Placeholder
	if ph == "" {
		ph = locales.NotesEditParagraphOrType()
	}

	codeSizeRatio := max(11, st.FontSize-1.5) / st.FontSize
	editorTheme := &richtext.Theme{
		Text:           st.TextColor,
		Muted:          p.Faint,
		Link:           p.Accent,
		Caret:          p.Accent,
		Selection:      p.Selected,
		CodeFont:       design.DefaultTypography.Mono,
		CodeSize:       codeSizeRatio,
		Code:           p.CodeInk,
		CodeBackground: p.Side,
	}

	hasSelection := myui.NewMemo(func() bool {
		a, b := doc.Selection()
		return a != b
	})

	wrapper := myui.Column().
		Label("block-editor-"+bid).
		Style(
			style.Position(style.Relative),
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Padding(0),
		).
		OnFocusLeave(func() {
			if committed {
				return
			}
			if ctx.IsActiveEditing != nil && !ctx.IsActiveEditing(bid) {
				return
			}
			if ctx.OnBlurEdit != nil {
				ctx.OnBlurEdit(bid, currentMD())
				return
			}
			commitNow()
		})

	wrapper.Children(func() {
		// Selection-only floating format bar: completely hidden while typing with a collapsed caret,
		// and absolutely positioned above the block so selecting text causes 0px vertical shift.
		myui.Show(hasSelection.Get, func() {
			myui.Row().
				Label("block-format-bar-"+bid).
				KeepFocus().
				Style(
					style.Position(style.Absolute),
					style.Bottom(-34),
					style.Left(0),
					style.ZIndex(15),
					style.Padding(3, 6),
					style.Gap(2),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.MD),
					style.Background(p.Elevated),
					style.BorderWidth(1),
					style.BorderColor(p.LineStrong),
					style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
				).
				Children(func() {
					formatAction := func(id, lbl string, fn func()) {
						design.ActionButton(lbl, design.ButtonGhost, p).
							Label("fmt-"+id+"-"+bid).
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() {
								fn()
								syncDraftFromDoc()
							})
					}
					formatAction("bold", "B", doc.ToggleBold)
					formatAction("italic", "I", doc.ToggleItalic)
					formatAction("strike", "S", doc.ToggleStrikethrough)
					formatAction("code", "Code", doc.ToggleCode)
				})
		})

		ed := richtext.EditorBase(doc, richtext.EditorOptions{
			Label:       "block-textarea-" + bid,
			Placeholder: ph,
			Font:        font,
			FontSize:    st.FontSize,
			LineHeight:  inlineBodyLineHeight,
			NoScrollbar: true,
			NoMarkdown:  false,
			Theme:       editorTheme,
			Spans: func(_ int, _ richtext.ParagraphStyle, in []myui.Span) []myui.Span {
				out := make([]myui.Span, len(in))
				for i, sp := range in {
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
					if !st.Monospace && resolved.Font() == design.DefaultTypography.Mono {
						extra = append(extra, style.Padding(0, 3))
					}
					if len(extra) > 0 {
						sp.Style = style.Of(append([]style.Attr{sp.Style}, extra...)...)
					}
					out[i] = sp
				}
				return out
			},
			TagStyle: func(tag string) style.Attr {
				if strings.HasPrefix(tag, vvRefTagNotePrefix) || strings.HasPrefix(tag, vvRefTagIssuePrefix) {
					tagAttrs := []style.Attr{
						style.Background(p.Side),
						style.TextColor(p.Ink),
						style.Radius(design.DefaultRadii.SM),
					}
					return style.Of(tagAttrs...)
				}
				return emptyTagStyle
			},
			OnChange: func() {
				md := syncDraftFromDoc()
				syncHeight()
				if res, ok := TryApplyInputRule(md, bid, false); ok && res.Block != nil && ctx.OnUpdateBlock != nil {
					ctx.OnUpdateBlock(*res.Block)
					if pt, ok2 := res.Block.Kind.PrimaryText(); ok2 {
						lastEditorMD = pt
						draft.Set(pt)
						doc.SetText(MarkdownToRichText(pt, ctx.Issues))
					}
					return
				}
				if trig, ok := note.DetectSlashTrigger(md, nil); ok && ctx.OnOpenSlashMenu != nil {
					ctx.OnOpenSlashMenu(bid, trig.Query)
					return
				}
				if q, _, ok := DetectWikilinkTrigger(md); ok && ctx.OnOpenWikilinkMenu != nil {
					ctx.OnOpenWikilinkMenu(bid, q)
				}
			},
			OnKey: func(key myui.Key, mods myui.Modifiers) bool {
				if ctx.OnKeyIntercept != nil {
					a, b := doc.Selection()
					if ctx.OnKeyIntercept(bid, key, mods, a, b, currentMD()) {
						return true
					}
				}
				cmd := mods&(myui.Cmd|myui.Ctrl) != 0
				switch {
				case cmd && key == myui.KeyB:
					doc.ToggleBold()
					syncDraftFromDoc()
					return true
				case cmd && key == myui.KeyI:
					doc.ToggleItalic()
					syncDraftFromDoc()
					return true
				case cmd && key == myui.KeyE:
					doc.ToggleCode()
					syncDraftFromDoc()
					return true
				case key == myui.KeyTab && mods&myui.Shift != 0:
					if ctx.OnOutdentBlock != nil {
						ctx.OnOutdentBlock(bid)
						return true
					}
				case key == myui.KeyTab && mods == 0:
					if ctx.OnIndentBlock != nil {
						ctx.OnIndentBlock(bid)
						return true
					}
				case key == myui.KeyBackspace && mods == 0:
					a, b := doc.Selection()
					if a == 0 && b == 0 && ctx.OnMergeBackward != nil {
						md := currentMD()
						if ctx.OnMergeBackward(bid, md) {
							committed = true
							return true
						}
					}
				case key == myui.KeyEnter && mods == 0:
					md := currentMD()
					lastEditorMD = md
					draft.Set(md)
					if res, ok := TryApplyInputRule(md, bid, true); ok {
						if res.Block != nil && ctx.OnUpdateBlock != nil {
							ctx.OnUpdateBlock(*res.Block)
							return true
						}
						if res.SpecialDefaultType != "" && ctx.OnUpdateBlock != nil {
							b := DefaultBlockForKind(protocol.BlockKindType(res.SpecialDefaultType))
							b.ID = bid
							ctx.OnUpdateBlock(b)
							return true
						}
					}
					if ctx.OnSplitBlock != nil {
						_, caret := doc.Selection()
						tx := doc.Text()
						n := tx.Len()
						if caret < 0 {
							caret = 0
						}
						if caret > n {
							caret = n
						}
						beforeMD := RichTextToMarkdown(tx.Slice(0, caret))
						afterMD := RichTextToMarkdown(tx.Slice(caret, n))
						committed = true
						ctx.OnSplitBlock(bid, beforeMD, afterMD)
						return true
					}
					commitNow()
					return true
				case key == myui.KeyEscape:
					if ctx.OnCancelEdit != nil {
						committed = true
						ctx.OnCancelEdit(bid)
						return true
					}
				}
				return false
			},
		})
		ed.Key("block-textarea-"+bid).
			AutoFocus(myui.FocusOptions{PreventScroll: true}).
			Style(
				style.Grow(0),
				style.NoShrink(true),
				style.Width(style.Percent(100)),
				style.MinWidth(0),
				style.MinHeight(minH),
				style.Padding(0),
				style.Background(style.Transparent),
				style.BorderWidth(0),
				style.Dynamic(func() style.Attr {
					return style.Height(heightSig.Get())
				}),
			)
		if ctx.BuildContextMenu != nil {
			ctx.BuildContextMenu(ed, blk, initialMD)
		}
		myui.Watch(draft.Get, func(next, _ string) {
			if next != lastEditorMD {
				lastEditorMD = next
				doc.SetText(MarkdownToRichText(next, ctx.Issues))
				syncHeight()
			}
		})
		edSize := ed.Size()
		myui.Watch(edSize.Get, func(_, _ myui.Size) { syncHeight() })
		myui.Watch(doc.Version, func(_, _ uint64) { syncHeight() })
	})
}

func formatNumberedOrdinal(depth int, ordinal uint32) string {
	if ordinal == 0 {
		ordinal = 1
	}
	switch depth % 3 {
	case 1:
		return fmt.Sprintf("%c.", 'a'+rune((ordinal-1)%26))
	case 2:
		return toRomanLower(ordinal) + "."
	default:
		return fmt.Sprintf("%d.", ordinal)
	}
}

func toRomanLower(n uint32) string {
	vals := []uint32{1000, 900, 500, 400, 100, 90, 50, 40, 10, 9, 5, 4, 1}
	syms := []string{"m", "cm", "d", "cd", "c", "xc", "l", "xl", "x", "ix", "v", "iv", "i"}
	var b strings.Builder
	for i, v := range vals {
		for n >= v {
			b.WriteString(syms[i])
			n -= v
		}
	}
	return b.String()
}
