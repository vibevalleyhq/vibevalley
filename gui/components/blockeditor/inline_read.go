package blockeditor

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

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
