package blockeditor

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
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

const (
	inlineBodyLineHeight    float32 = 1.6
	inlineBodyLetterSpacing float32 = 0
)

// InlineTextStyle configures typography for isomorphic read/edit inline blocks.
type InlineTextStyle struct {
	FontSize      float32
	LineHeight    float32
	LetterSpacing float32
	FontWeight    int
	TextColor     style.Color
	Strikethrough bool
	Italic        bool
	Placeholder   string
	Monospace     bool
}

func defaultInlineStyle(p design.Palette) InlineTextStyle {
	return InlineTextStyle{
		FontSize:      15,
		LineHeight:    inlineBodyLineHeight,
		LetterSpacing: inlineBodyLetterSpacing,
		FontWeight:    design.FontWeightRegular,
		TextColor:     p.Ink,
	}
}

func resolveInlineStyle(p design.Palette, st InlineTextStyle) InlineTextStyle {
	if st.FontSize <= 0 {
		st.FontSize = 15
	}
	if st.LineHeight <= 0 {
		st.LineHeight = inlineBodyLineHeight
	}
	if st.FontWeight <= 0 {
		st.FontWeight = design.FontWeightRegular
	}
	if st.LetterSpacing == 0 && !st.Monospace && st.FontWeight < design.FontWeightSemibold && st.FontSize <= 15 {
		st.LetterSpacing = inlineBodyLetterSpacing
	}
	if st.TextColor == (style.Color{}) {
		st.TextColor = p.Ink
	}
	return st
}

func initialEditorHeight(bid, text string, st InlineTextStyle) float32 {
	lineH := float32(math.Ceil(float64(st.FontSize * st.LineHeight)))
	if h, ok := takeBlockReadHeight(bid); ok && h >= lineH {
		return float32(math.Ceil(float64(h)))
	}
	hardLines := strings.Count(text, "\n") + 1
	// Estimate soft-wrapped lines across ~42 CJK/Latin columns so keyboard navigation into
	// long paragraphs avoids 1-line height collapse on the initial frame.
	softEst := max(1, (utf8.RuneCountInString(text)+41)/42)
	lines := max(hardLines, softEst)
	return max(lineH, float32(lines)*lineH)
}

// InlineEditor renders an isomorphic, borderless WYSIWYG block editor powered by MyGo's native
// `ui/richtext` engine: 0px box shift from read mode, selection-only floating format + inline
// comment bar, live Markdown shortcuts, `/` SlashMenu, `[[` WikilinkMenu, inline comment & peer
// selection highlights, Enter split/commit, Tab indent/outdent, Escape cancel, and blur auto-commit.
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
	minH := float32(math.Ceil(float64(st.FontSize * st.LineHeight)))
	initText := MarkdownToRichText(initialMD, ctx.Issues)
	doc := richtext.NewDocument(initText)
	if ctx.InitialCaret != nil && *ctx.InitialCaret >= 0 {
		c := min(*ctx.InitialCaret, initText.Len())
		doc.SetSelection(c, c)
	}
	heightSig := myui.NewSignal(initialEditorHeight(bid, initialMD, st))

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
		Link:           p.Link,
		Caret:          p.Accent,
		Selection:      p.Accent.Alpha(0.23),
		CodeFont:       design.DefaultTypography.Mono,
		CodeSize:       codeSizeRatio,
		Code:           p.Ink,
		CodeBackground: p.InlineCode,
	}

	hasSelection := myui.NewMemo(func() bool {
		a, b := doc.Selection()
		return a != b
	})

	emitSelectedComment := func() {
		if ctx.OnAddComment == nil {
			return
		}
		a, b := doc.Selection()
		if a == b {
			return
		}
		if a > b {
			a, b = b, a
		}
		tx := doc.Text()
		n := tx.Len()
		s, e := min(max(a, 0), n), min(max(b, 0), n)
		if e <= s {
			return
		}
		quote := strings.TrimSpace(tx.Slice(s, e).String())
		doc.SetSelection(e, e)
		ctx.OnAddComment(bid, uint32(s), uint32(e), quote)
	}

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
		// Selection must not move the text under the pointer.
		myui.Show(hasSelection.Get, func() {
			myui.AttachTo(wrapper, myui.Placement{Side: myui.SideTop, Align: style.Start, Offset: 4}, func(_ myui.Element) {
				myui.Row().
					Label("block-format-bar-"+bid).
					KeepFocus().
					Style(

						style.ZIndex(15),
						style.Padding(4),
						style.Gap(2),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.LG),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 14, Color: p.Float}),
					).
					Children(func() {
						formatAction := func(id, lbl string, fn func()) {
							design.ActionButton(lbl, design.ButtonGhost, p).
								Label("fmt-"+id+"-"+bid).
								Style(style.Height(24), style.PaddingX(6)).
								OnClick(func() {
									fn()
									syncDraftFromDoc()
								})
						}

						formatAction("bold", "B", doc.ToggleBold)
						formatAction("italic", "I", doc.ToggleItalic)
						formatAction("strike", "S", doc.ToggleStrikethrough)
						formatAction("code", "Code", doc.ToggleCode)
						if ctx.OnAddComment != nil {
							design.PillDivider(p)
							design.ActionButtonWithIcon("chat", locales.NotesComments(), design.ButtonGhost, p).
								Label("fmt-comment-"+bid).
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(emitSelectedComment)
						}
					})
			})

		})
		ed := richtext.EditorBase(doc, richtext.EditorOptions{
			Label:       "block-textarea-" + bid,
			Placeholder: ph,
			Font:        font,
			FontSize:    st.FontSize,
			LineHeight:  st.LineHeight,
			NoScrollbar: true,
			NoMarkdown:  false,
			Theme:       editorTheme,
			Spans: func(_ int, _ richtext.ParagraphStyle, in []myui.Span) []myui.Span {
				var plainBuilder strings.Builder
				for _, s := range in {
					plainBuilder.WriteString(s.Text)
				}
				decos := ResolveBlockDecorations(p, ctx, bid, plainBuilder.String())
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
					isCode := !st.Monospace && resolved.Font() == design.DefaultTypography.Mono
					if isCode {
						extra = append(extra, style.Padding(1, 5), style.LetterSpacing(0))
					} else if !st.Monospace {
						extra = append(extra, style.FontFeatures("chws"))
						if st.LetterSpacing != 0 {
							extra = append(extra, style.LetterSpacing(st.LetterSpacing))
						}
					}
					if len(extra) > 0 {
						sp.Style = style.Of(append([]style.Attr{sp.Style}, extra...)...)
					}
					out[i] = sp
				}
				return DecorateEditorSpans(p, out, decos)
			},
			TagStyle: func(tag string) style.Attr {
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
				_, caret := doc.Selection()
				if q, _, _, ok := DetectWikilinkTriggerAtCaret(doc.Text().String(), caret); ok && ctx.OnOpenWikilinkMenu != nil {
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
				alt := mods&myui.Alt != 0
				switch {
				case cmd && alt && key == myui.KeyM:
					emitSelectedComment()
					return true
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
						start, caret := doc.Selection()
						if start > caret {
							start, caret = caret, start
						}
						tx := doc.Text()
						n := tx.Len()
						caret = min(max(caret, 0), n)
						beforeMD := RichTextToMarkdown(tx.Slice(0, min(max(start, 0), n)))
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
		if ctx.OnSelectionChange != nil {
			myui.Watch(func() [2]int {
				a, b := doc.Selection()
				return [2]int{a, b}
			}, func(sel, prev [2]int) {
				if sel == prev {
					return
				}
				a, b := sel[0], sel[1]
				if a > b {
					a, b = b, a
				}
				ctx.OnSelectionChange(bid, uint32(max(0, a)), uint32(max(0, b)))
			})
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
