package blockeditor

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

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

// RenderEditableOrRichText renders InlineEditor when blk is currently active for editing,
// or RenderInlineRichText in read state (clicking enters isomorphic edit mode at the clicked position).
func RenderEditableOrRichText(p design.Palette, ctx *DocContext, blk protocol.DocBlock, text string, st InlineTextStyle) {
	st = resolveInlineStyle(p, st)
	if ctx != nil && ctx.isEditing(blk.ID) {
		InlineEditor(p, ctx, blk, st)
		return
	}
	bid := blk.ID
	initial := text
	minH := float32(math.Ceil(float64(st.FontSize * st.LineHeight)))
	box := myui.Box().
		Key("block-read-"+bid).
		Label("block-read-"+bid).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(minH),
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
		startAtFn := func(id, initTxt string, caret int) {
			if ctx.OnStartEditAt != nil {
				ctx.OnStartEditAt(id, initTxt, caret)
			} else {
				startFn(id, initTxt)
			}
		}
		if ctx.ReadHitTargets != nil {
			var shiftFn func(string)
			if ctx.OnSelectBlock != nil {
				shiftFn = func(id string) { ctx.OnSelectBlock(id, true) }
			}
			ctx.ReadHitTargets.Register(ReadBlockHitTarget{
				BlockID:       bid,
				Text:          initial,
				FontSize:      st.FontSize,
				LineHeight:    st.LineHeight,
				Box:           box,
				OnStartEdit:   startFn,
				OnStartEditAt: startAtFn,
				OnShiftClick:  shiftFn,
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
		renderInlineRichTextForBlock(p, ctx, bid, text, st)
	})
}

// RenderInlineRichText renders read-state rich Markdown spans and interactive entity chips
// inside a native MyGo `myui.RichText` paragraph with editorial CJK-Latin autospacing,
// `"chws"` contextual fullwidth punctuation compression, and inline comment/peer highlights.
func RenderInlineRichText(p design.Palette, ctx *DocContext, text string, st InlineTextStyle) {
	renderInlineRichTextForBlock(p, ctx, "", text, st)
}

func renderInlineRichTextForBlock(p design.Palette, ctx *DocContext, blockID, text string, st InlineTextStyle) {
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
			style.LineHeight(st.LineHeight),
			style.FontWeight(style.Weight(st.FontWeight)),
			style.TextColor(p.Faint),
		)
		return
	}

	var dir *rich.IssueDirectory
	if ctx != nil && len(ctx.Issues) > 0 {
		dir = newRichIssueDirectory(ctx.Issues)
	}
	decos := ResolveBlockDecorations(p, ctx, blockID, text)
	spans := rich.ParseInlineSpans(text)

	rtAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Font(font),
		style.FontSize(st.FontSize),
		style.LineHeight(st.LineHeight),
		style.FontWeight(style.Weight(st.FontWeight)),
		style.TextColor(st.TextColor),
	}
	if !st.Monospace {
		rtAttrs = append(rtAttrs, style.FontFeatures("chws"))
		if st.LetterSpacing != 0 {
			rtAttrs = append(rtAttrs, style.LetterSpacing(st.LetterSpacing))
		}
	}
	if st.Italic {
		rtAttrs = append(rtAttrs, style.Italic(true))
	}
	if st.Strikethrough {
		rtAttrs = append(rtAttrs, style.Strikethrough(true))
	}

	myui.RichText(func() {
		var prevRune rune
		runeCursor := 0
		for _, sp := range spans {
			switch sp.Kind {
			case "hardBreak":
				myui.Text("\n")
				prevRune = 0
				runeCursor++
			case "math":
				renderInlineMathSpan(p, sp.Text, st, &prevRune)
				runeCursor += utf8.RuneCountInString(sp.Text) + 2
			case "image":
				lbl := sp.Text
				if lbl == "" {
					lbl = sp.URL
				}
				url := sp.URL
				renderEntityBadge(p, "🖼 "+lbl, p.Ink, func() {
					if ctx != nil && ctx.OnOpenURL != nil && url != "" {
						ctx.OnOpenURL(url)
					}
				})
				prevRune = 0
				runeCursor += utf8.RuneCountInString(sp.Text) + utf8.RuneCountInString(sp.URL) + 4
			case "ref":
				if sp.Target != nil {
					renderInlineRefChip(p, ctx, sp.Target, dir)
					rawLen := utf8.RuneCountInString(sp.Target.Raw)
					if rawLen == 0 {
						rawLen = utf8.RuneCountInString(sp.Target.Label)
					}
					runeCursor += rawLen
				}
				prevRune = 0
			case "text":
				renderInlineSpanText(p, ctx, sp, st, dir, decos, &runeCursor, &prevRune)
			}
		}
	}).Style(rtAttrs...)
}

func renderInlineMathSpan(p design.Palette, expr string, base InlineTextStyle, prevRune *rune) {
	gap := rich.CJKGapPt(base.FontSize)
	var padLeft float32
	if prevRune != nil && *prevRune >= 0x4E00 && *prevRune <= 0x9FFF {
		padLeft = gap
	}
	myui.Text(formatLightMathSymbols(expr)).Style(
		design.FontMono(),
		style.FontSize(max(11.5, base.FontSize-1)),
		style.LetterSpacing(0),
		style.Italic(true),
		style.TextColor(p.Ink),
		style.Background(p.InlineCode),
		style.Padding(1, 5, 1, 5+padLeft),
		style.Radius(4),
	)
	if prevRune != nil {
		*prevRune = 'x'
	}
}

func formatLightMathSymbols(expr string) string {
	s := strings.TrimSpace(expr)
	for _, macro := range []string{`\text{`, `\mathrm{`, `\mathbf{`, `\mathit{`} {
		for {
			before, rest, ok := strings.Cut(s, macro)
			if !ok {
				break
			}
			inner, after, hasClose := strings.Cut(rest, "}")
			if !hasClose {
				break
			}
			s = before + inner + after
		}
	}
	subDigits := []rune("₀₁₂₃₄₅₆₇₈₉")
	supDigits := []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")
	replaceGroupDigits := func(src, prefix string, table []rune) string {
		for {
			before, rest, ok := strings.Cut(src, prefix+"{")
			if !ok {
				break
			}
			inner, after, hasClose := strings.Cut(rest, "}")
			if !hasClose || inner == "" {
				break
			}
			allDigits := true
			var b strings.Builder
			for _, ch := range inner {
				if ch >= '0' && ch <= '9' {
					b.WriteRune(table[ch-'0'])
				} else {
					allDigits = false
					break
				}
			}
			if !allDigits {
				break
			}
			src = before + b.String() + after
		}
		return src
	}
	s = replaceGroupDigits(s, "_", subDigits)
	s = replaceGroupDigits(s, "^", supDigits)
	r := strings.NewReplacer(
		`\alpha`, "α", `\beta`, "β", `\gamma`, "γ", `\delta`, "δ",
		`\lambda`, "λ", `\mu`, "μ", `\pi`, "π", `\sigma`, "σ", `\omega`, "ω",
		`\Delta`, "Δ", `\Sigma`, "Σ", `\Omega`, "Ω",
		`\times`, "×", `\cdot`, "·", `\pm`, "±", `\approx`, "≈",
		`\neq`, "≠", `\leq`, "≤", `\geq`, "≥", `\le`, "≤", `\ge`, "≥",
		`\to`, "→", `\rightarrow`, "→", `\Rightarrow`, "⇒", `\infty`, "∞",
	)
	return r.Replace(s)
}

func renderInlineRefChip(p design.Palette, ctx *DocContext, ref *rich.VvInlineRef, dir *rich.IssueDirectory) {
	switch ref.Kind {
	case "note":
		lbl := ref.Label
		if lbl == "" {
			lbl = ref.ID
		}
		renderNoteWikiChip(p, ctx, ref.ID, lbl)
	case "issue", "issueNumber":
		if num64, err := strconv.ParseUint(strings.TrimPrefix(ref.ID, "#"), 10, 32); err == nil {
			renderCompactIssueChip(p, ctx, uint32(num64), dir)
			return
		}
		renderEntityBadge(p, ref.Raw, p.Muted, nil)
	default:
		lbl := ref.Label
		if lbl == "" {
			lbl = ref.Raw
		}
		renderEntityBadge(p, lbl, p.Muted, nil)
	}
}

func renderInlineSpanText(
	p design.Palette,
	ctx *DocContext,
	sp rich.VvInlineSpan,
	base InlineTextStyle,
	dir *rich.IssueDirectory,
	decos []InlineDecorationSpan,
	runeCursor *int,
	prevRune *rune,
) {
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
		if ctx != nil && ctx.OnOpenURL != nil {
			if parsed, ok := rich.ResolveInlineCodeLocalFile(sp.Text, ctx.BaseDir); ok {
				rich.RenderFileLink(p, parsed, sp.Text, func(u string) { ctx.OnOpenURL(u) })
				*prevRune = 0
				*runeCursor += utf8.RuneCountInString(sp.Text) + 2
				return
			}
		}
		myui.Text(sp.Text).Style(
			design.FontMono(),
			style.FontSize(max(11, base.FontSize-1.5)),
			style.LetterSpacing(0),
			style.TextColor(p.Ink),
			style.Background(p.InlineCode),
			style.Padding(1, 5),
			style.Radius(4),
		)
		*prevRune = 'a'
		*runeCursor += utf8.RuneCountInString(sp.Text) + 2
		return
	}

	if href != "" {
		url := href
		if parsed, ok := rich.ParseMarkdownLocalFileURL(url); ok {
			rich.RenderFileLink(p, parsed, sp.Text, func(u string) {
				if ctx != nil && ctx.OnOpenURL != nil {
					ctx.OnOpenURL(u)
				}
			})
			*prevRune = 0
			*runeCursor += utf8.RuneCountInString(sp.Text)
			return
		}
		lnk := myui.Text(sp.Text).
			Style(
				style.TextColor(p.Link),
				style.Underline(true),
				style.DecorationColor(p.Link.Alpha(0.45)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
			).
			Tooltip(url)
		if ctx != nil && ctx.OnOpenURL != nil {
			lnk.OnClick(func() { ctx.OnOpenURL(url) })
		}
		*prevRune = 0
		*runeCursor += utf8.RuneCountInString(sp.Text)
		return
	}

	renderTextWithIssueWikilinks(p, ctx, sp.Text, base, bold, italic || base.Italic, strike || base.Strikethrough, dir, decos, runeCursor, prevRune)
}

func renderTextWithIssueWikilinks(
	p design.Palette,
	ctx *DocContext,
	text string,
	base InlineTextStyle,
	bold, italic, strike bool,
	dir *rich.IssueDirectory,
	decos []InlineDecorationSpan,
	runeCursor *int,
	prevRune *rune,
) {
	locs := reInlineIssueWiki.FindAllStringSubmatchIndex(text, -1)
	if len(locs) == 0 {
		renderEntitiesSegment(p, ctx, text, base, bold, italic, strike, dir, decos, runeCursor, prevRune)
		return
	}
	pos := 0
	for _, loc := range locs {
		if loc[0] > pos {
			renderEntitiesSegment(p, ctx, text[pos:loc[0]], base, bold, italic, strike, dir, decos, runeCursor, prevRune)
		}
		numStr := text[loc[2]:loc[3]]
		if num64, err := strconv.ParseUint(numStr, 10, 32); err == nil {
			renderCompactIssueChip(p, ctx, uint32(num64), dir)
		}
		*prevRune = 0
		*runeCursor += utf8.RuneCountInString(text[loc[0]:loc[1]])
		pos = loc[1]
	}
	if pos < len(text) {
		renderEntitiesSegment(p, ctx, text[pos:], base, bold, italic, strike, dir, decos, runeCursor, prevRune)
	}
}

func renderEntitiesSegment(
	p design.Palette,
	ctx *DocContext,
	segment string,
	base InlineTextStyle,
	bold, italic, strike bool,
	dir *rich.IssueDirectory,
	decos []InlineDecorationSpan,
	runeCursor *int,
	prevRune *rune,
) {
	tokens := rich.ScanInlineEntities(segment, true)
	for _, tok := range tokens {
		switch tok.Kind {
		case rich.InlineEntityIssue:
			renderCompactIssueChip(p, ctx, tok.IssueNumber, dir)
			*prevRune = 0
			*runeCursor += utf8.RuneCountInString(tok.Text)
		case rich.InlineEntityNote:
			renderNoteWikiChip(p, ctx, tok.NoteID, tok.NoteLabel)
			*prevRune = 0
			*runeCursor += utf8.RuneCountInString(tok.Text)
		case rich.InlineEntityMention:
			myui.Text("@"+tok.MentionName).Style(
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Accent),
				style.PaddingX(3),
				style.Radius(3),
			)
			*prevRune = 0
			*runeCursor += utf8.RuneCountInString(tok.Text)
		case rich.InlineEntityFileLink:
			if tok.FileURL != nil {
				rich.RenderFileLink(p, *tok.FileURL, "", func(u string) {
					if ctx != nil && ctx.OnOpenURL != nil {
						ctx.OnOpenURL(u)
					}
				})
			} else {
				url := tok.Text
				renderEntityBadge(p, tok.Text, p.Link, func() {
					if ctx != nil && ctx.OnOpenURL != nil {
						ctx.OnOpenURL(url)
					}
				})
			}
			*prevRune = 0
			*runeCursor += utf8.RuneCountInString(tok.Text)
		default:
			emitDecoratedAutospacedText(p, ctx, tok.Text, base, bold, italic, strike, decos, runeCursor, prevRune)
		}
	}
}

func emitDecoratedAutospacedText(
	p design.Palette,
	ctx *DocContext,
	text string,
	base InlineTextStyle,
	bold, italic, strike bool,
	decos []InlineDecorationSpan,
	runeCursor *int,
	prevRune *rune,
) {
	if text == "" {
		return
	}
	gap := rich.CJKGapPt(base.FontSize)
	runs, last := rich.SplitCJKAutospace(text, *prevRune)
	*prevRune = last

	for _, run := range runs {
		runes := []rune(run.Text)
		if len(runes) == 0 {
			continue
		}
		if len(decos) == 0 {
			emitSingleReadTextRun(p, ctx, run.Text, base, bold, italic, strike, run.PadStart, gap, InlineDecorationSpan{}, false)
			*runeCursor += len(runes)
			continue
		}
		segStart := 0
		curDeco, curHas := DecorationAtRune(decos, *runeCursor)
		for i := 1; i < len(runes); i++ {
			nextDeco, nextHas := DecorationAtRune(decos, *runeCursor+i)
			if nextHas != curHas || (nextHas && (nextDeco.CommentID != curDeco.CommentID || nextDeco.Active != curDeco.Active || nextDeco.IsPeer != curDeco.IsPeer)) {
				emitSingleReadTextRun(p, ctx, string(runes[segStart:i]), base, bold, italic, strike, segStart == 0 && run.PadStart, gap, curDeco, curHas)
				segStart = i
				curDeco, curHas = nextDeco, nextHas
			}
		}
		emitSingleReadTextRun(p, ctx, string(runes[segStart:]), base, bold, italic, strike, segStart == 0 && run.PadStart, gap, curDeco, curHas)
		*runeCursor += len(runes)
	}
}

func emitSingleReadTextRun(
	p design.Palette,
	ctx *DocContext,
	txt string,
	base InlineTextStyle,
	bold, italic, strike, padStart bool,
	gap float32,
	deco InlineDecorationSpan,
	hasDeco bool,
) {
	var attrs []style.Attr
	if bold && base.FontWeight < design.FontWeightSemibold {
		attrs = append(attrs, style.FontWeight(design.FontWeightSemibold))
	}
	if italic {
		attrs = append(attrs, style.Italic(true))
	}
	if strike {
		attrs = append(attrs, style.Strikethrough(true), style.TextColor(p.Muted))
	}
	if padStart && !base.Monospace {
		attrs = append(attrs, style.Padding(0, 0, 0, gap))
	}
	if hasDeco {
		if deco.IsPeer {
			attrs = append(attrs, style.Background(deco.PeerColor.Alpha(0.22)), style.Underline(true))
		} else {
			bg := p.Wheat.Alpha(0.20)
			if deco.Active {
				bg = p.Wheat.Alpha(0.38)
			}
			attrs = append(attrs,
				style.Background(bg),
				style.Underline(true),
				style.DecorationColor(p.Wheat),
				style.Cursor(style.CursorPointer),
			)
		}
	}
	el := myui.Text(txt)
	if len(attrs) > 0 {
		el.Style(attrs...)
	}
	if hasDeco && deco.IsPeer && deco.PeerName != "" {
		el.Tooltip(deco.PeerName)
	}
	if hasDeco && !deco.IsPeer && deco.CommentID != "" && ctx != nil && ctx.OnSelectComment != nil {
		cid := deco.CommentID
		el.OnClick(func() { ctx.OnSelectComment(cid) })
	}
}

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
			style.PaddingX(5),
			style.PaddingY(1),
			style.MarginX(1),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.InlineCode),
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
			style.MarginX(1),
			style.Radius(design.DefaultRadii.SM),
			style.Background(p.InlineCode),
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

// InlineDecorationSpan represents a character range [Start, End) (in Unicode runes)
// highlighted by either an inline NoteCommentThread or a remote collaborator's live selection.
type InlineDecorationSpan struct {
	Start     int
	End       int
	CommentID string
	Active    bool
	IsPeer    bool
	PeerColor style.Color
	PeerName  string
}

func parseHexColorFallback(hexStr string, fallback style.Color) style.Color {
	s := strings.TrimPrefix(strings.TrimSpace(hexStr), "#")
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return style.RGB(uint8((v>>16)&0xff), uint8((v>>8)&0xff), uint8(v&0xff))
}

// ResolveBlockDecorations resolves open inline comment highlights and remote collaborator
// selection/caret highlights against plainText (in Unicode rune offsets).
func ResolveBlockDecorations(p design.Palette, ctx *DocContext, blockID, plainText string) []InlineDecorationSpan {
	if ctx == nil || blockID == "" || plainText == "" {
		return nil
	}
	totalRunes := utf8.RuneCountInString(plainText)
	if totalRunes == 0 {
		return nil
	}
	var out []InlineDecorationSpan

	for _, th := range ctx.openCommentsFor(blockID) {
		s, e := int(th.StartOffset), int(th.EndOffset)
		if (e <= s || e > totalRunes) && strings.TrimSpace(th.Quote) != "" {
			if idx := strings.Index(plainText, th.Quote); idx >= 0 {
				s = utf8.RuneCountInString(plainText[:idx])
				e = s + utf8.RuneCountInString(th.Quote)
			}
		}
		s = min(max(s, 0), totalRunes)
		e = min(max(e, s), totalRunes)
		if e > s {
			out = append(out, InlineDecorationSpan{
				Start:     s,
				End:       e,
				CommentID: string(th.ID),
				Active:    ctx.ActiveCommentID != "" && ctx.ActiveCommentID == string(th.ID),
			})
		}
	}

	for idx, pr := range ctx.presencesFor(blockID) {
		if pr.Offset == nil {
			continue
		}
		s := min(max(int(*pr.Offset), 0), totalRunes)
		e := s
		if pr.EndOffset != nil && int(*pr.EndOffset) > s {
			e = min(int(*pr.EndOffset), totalRunes)
		} else if s < totalRunes {
			e = s + 1
		}
		if e > s {
			col := parseHexColorFallback(pr.ColorHex, p.PeerPalette[idx%len(p.PeerPalette)])
			out = append(out, InlineDecorationSpan{
				Start:     s,
				End:       e,
				IsPeer:    true,
				PeerColor: col,
				PeerName:  pr.Name,
			})
		}
	}
	return out
}

// DecorationAtRune returns the highest-priority decoration covering runeOffset.
func DecorationAtRune(decos []InlineDecorationSpan, runeOffset int) (InlineDecorationSpan, bool) {
	var best InlineDecorationSpan
	found := false
	for _, d := range decos {
		if runeOffset >= d.Start && runeOffset < d.End {
			if !found || d.Active || (d.IsPeer && !best.Active) {
				best = d
				found = true
			}
		}
	}
	return best, found
}

// DecorateEditorSpans splits and styles richtext editor ui.Spans so active inline comments
// and remote collaborator selections remain visibly highlighted while editing in place.
func DecorateEditorSpans(p design.Palette, in []myui.Span, decos []InlineDecorationSpan) []myui.Span {
	if len(decos) == 0 || len(in) == 0 {
		return in
	}
	var out []myui.Span
	runePos := 0
	for _, sp := range in {
		runes := []rune(sp.Text)
		if len(runes) == 0 {
			out = append(out, sp)
			continue
		}
		segStart := 0
		curDeco, curHas := DecorationAtRune(decos, runePos)
		for i := 1; i < len(runes); i++ {
			nextDeco, nextHas := DecorationAtRune(decos, runePos+i)
			if nextHas != curHas || (nextHas && (nextDeco.CommentID != curDeco.CommentID || nextDeco.Active != curDeco.Active || nextDeco.IsPeer != curDeco.IsPeer || nextDeco.PeerName != curDeco.PeerName)) {
				out = append(out, applyDecoToEditorSpan(p, sp, string(runes[segStart:i]), curDeco, curHas))
				segStart = i
				curDeco, curHas = nextDeco, nextHas
			}
		}
		out = append(out, applyDecoToEditorSpan(p, sp, string(runes[segStart:]), curDeco, curHas))
		runePos += len(runes)
	}
	return out
}

func applyDecoToEditorSpan(p design.Palette, base myui.Span, subText string, d InlineDecorationSpan, has bool) myui.Span {
	cp := base
	cp.Text = subText
	if !has {
		return cp
	}
	bg := p.Wheat.Alpha(0.18)
	if d.IsPeer {
		bg = d.PeerColor.Alpha(0.22)
	} else if d.Active {
		bg = p.Wheat.Alpha(0.36)
	}
	attrs := []style.Attr{cp.Style, style.Background(bg), style.Underline(true)}
	cp.Style = style.Of(attrs...)
	return cp
}

// InlineDiffOp enumerates context, removed, or added segments in an inline prose diff.
type InlineDiffOp uint8

const (
	InlineDiffEqual InlineDiffOp = iota
	InlineDiffRemove
	InlineDiffInsert
)

// InlineDiffPart is one contiguous equal, removed, or inserted word/CJK run.
type InlineDiffPart struct {
	Op   InlineDiffOp
	Text string
}

func tokenizeInlineDiff(s string) []string {
	if s == "" {
		return nil
	}
	var tokens []string
	var word strings.Builder
	flushWord := func() {
		if word.Len() > 0 {
			tokens = append(tokens, word.String())
			word.Reset()
		}
	}
	for _, r := range s {
		if (r >= 0x4E00 && r <= 0x9FFF) || (r >= 0x3400 && r <= 0x4DBF) || unicode.IsSpace(r) || unicode.IsPunct(r) {
			flushWord()
			tokens = append(tokens, string(r))
		} else {
			word.WriteRune(r)
		}
	}
	flushWord()
	return tokens
}

// ComputeInlineWordDiff computes a compact word- and CJK-aware inline diff between before and after.
func ComputeInlineWordDiff(before, after string) []InlineDiffPart {
	if before == after {
		if before == "" {
			return nil
		}
		return []InlineDiffPart{{Op: InlineDiffEqual, Text: before}}
	}
	a := tokenizeInlineDiff(before)
	b := tokenizeInlineDiff(after)
	head := 0
	for head < len(a) && head < len(b) && a[head] == b[head] {
		head++
	}
	tail := 0
	for tail < len(a)-head && tail < len(b)-head && a[len(a)-1-tail] == b[len(b)-1-tail] {
		tail++
	}

	var parts []InlineDiffPart
	appendPart := func(op InlineDiffOp, txt string) {
		if txt == "" {
			return
		}
		if n := len(parts); n > 0 && parts[n-1].Op == op {
			parts[n-1].Text += txt
			return
		}
		parts = append(parts, InlineDiffPart{Op: op, Text: txt})
	}
	for i := 0; i < head; i++ {
		appendPart(InlineDiffEqual, a[i])
	}

	midA := a[head : len(a)-tail]
	midB := b[head : len(b)-tail]
	if len(midA)*len(midB) <= 40_000 {
		m, n := len(midA), len(midB)
		dp := make([][]int, m+1)
		for i := range dp {
			dp[i] = make([]int, n+1)
		}
		for i := m - 1; i >= 0; i-- {
			for j := n - 1; j >= 0; j-- {
				if midA[i] == midB[j] {
					dp[i][j] = dp[i+1][j+1] + 1
				} else {
					dp[i][j] = max(dp[i+1][j], dp[i][j+1])
				}
			}
		}
		i, j := 0, 0
		for i < m && j < n {
			if midA[i] == midB[j] {
				appendPart(InlineDiffEqual, midA[i])
				i++
				j++
			} else if dp[i+1][j] >= dp[i][j+1] {
				appendPart(InlineDiffRemove, midA[i])
				i++
			} else {
				appendPart(InlineDiffInsert, midB[j])
				j++
			}
		}
		for ; i < m; i++ {
			appendPart(InlineDiffRemove, midA[i])
		}
		for ; j < n; j++ {
			appendPart(InlineDiffInsert, midB[j])
		}
	} else {
		appendPart(InlineDiffRemove, strings.Join(midA, ""))
		appendPart(InlineDiffInsert, strings.Join(midB, ""))
	}

	for k := len(a) - tail; k < len(a); k++ {
		appendPart(InlineDiffEqual, a[k])
	}
	return parts
}

// RenderBlockSuggestionInlineDiff renders an inline red/green character-level diff preview
// for an open `note_suggestion` targeting a block, with one-click Accept / Reject controls.
func RenderBlockSuggestionInlineDiff(p design.Palette, ctx *DocContext, currentText string, sg protocol.Suggestion) {
	afterText := currentText
	if sg.Change.Delete != nil && *sg.Change.Delete {
		afterText = ""
	} else if sg.Change.Content != nil {
		afterText = *sg.Change.Content
	}
	parts := ComputeInlineWordDiff(currentText, afterText)
	isActive := ctx != nil && ctx.ActiveSuggestionID == string(sg.ID)
	borderCol := p.Wheat.Alpha(0.45)
	if isActive {
		borderCol = p.Accent
	}

	myui.Column().
		Label("block-inline-diff-"+string(sg.ID)).
		Style(
			style.Width(style.Percent(100)),
			style.MarginTop(4),
			style.Padding(8, 10),
			style.Gap(6),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1, 1, 1, 3),
			style.BorderColor(borderCol),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
						design.Icon("diff", 12, p.WarnInk)
						summary := sg.Author
						if sg.Change.Summary != nil && strings.TrimSpace(*sg.Change.Summary) != "" {
							summary += " · " + strings.TrimSpace(*sg.Change.Summary)
						}
						design.Ellipsis(summary, design.RoleCaption, p, style.TextColor(p.Muted), style.MinWidth(0))
					})
					if ctx != nil && !ctx.ReadOnly {
						myui.Row().Style(style.Gap(4), style.NoShrink(true)).Children(func() {
							if ctx.OnAcceptSuggestion != nil {
								sid := string(sg.ID)
								design.ActionButton(locales.NotesAccept(), design.ButtonPrimary, p).
									Label("inline-sug-accept-"+sid).
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { ctx.OnAcceptSuggestion(sid) })
							}
							if ctx.OnRejectSuggestion != nil {
								sid := string(sg.ID)
								design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).
									Label("inline-sug-reject-"+sid).
									Style(style.Height(22), style.PaddingX(8)).
									OnClick(func() { ctx.OnRejectSuggestion(sid) })
							}
						})
					}
				})

			myui.RichText(func() {
				for _, pt := range parts {
					switch pt.Op {
					case InlineDiffRemove:
						myui.Text(pt.Text).Style(
							style.Background(p.RemovedBg),
							style.TextColor(p.Berry),
							style.Strikethrough(true),
							style.PaddingX(1),
							style.Radius(2),
						)
					case InlineDiffInsert:
						myui.Text(pt.Text).Style(
							style.Background(p.AddedBg),
							style.TextColor(p.OkInk),
							style.FontWeight(design.FontWeightMedium),
							style.PaddingX(1),
							style.Radius(2),
						)
					default:
						myui.Text(pt.Text)
					}
				}
			}).Style(
				style.Width(style.Percent(100)),
				design.FontSans(),
				style.FontSize(13.5),
				style.LineHeight(1.6),
				style.TextColor(p.Ink),
			)
		})
}

// DetectWikilinkTrigger detects an unclosed `[[query` trigger at the end of text.
func DetectWikilinkTrigger(text string) (query string, startIdx int, ok bool) {
	q, s, _, found := DetectWikilinkTriggerAtCaret(text, utf8.RuneCountInString(text))
	return q, s, found
}

// DetectWikilinkTriggerAtCaret detects an unclosed `[[query` immediately preceding caretRune,
// returning byte offsets [startByte, endByte) so inserting a selected wikilink mid-sentence
// preserves all trailing text after the caret.
func DetectWikilinkTriggerAtCaret(text string, caretRune int) (query string, startByte, endByte int, ok bool) {
	if text == "" {
		return "", 0, 0, false
	}
	if caretRune < 0 {
		caretRune = utf8.RuneCountInString(text)
	}
	bytePos := 0
	rCount := 0
	for bytePos < len(text) && rCount < caretRune {
		_, sz := utf8.DecodeRuneInString(text[bytePos:])
		bytePos += sz
		rCount++
	}
	prefix := text[:bytePos]
	idx := strings.LastIndex(prefix, "[[")
	if idx < 0 {
		return "", 0, 0, false
	}
	tail := prefix[idx+2:]
	if strings.Contains(tail, "]]") || strings.Contains(tail, "\n") {
		return "", 0, 0, false
	}
	return tail, idx, bytePos, true
}
