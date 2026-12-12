package blockeditor

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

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
