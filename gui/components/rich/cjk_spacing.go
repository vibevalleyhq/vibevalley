package rich

import (
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// BodyLetterSpacingPt returns subtle editorial tracking for CJK+Latin prose
// (inspired by WeChat / CLREQ readability). Headings and code spans keep 0.
func (s VvMarkdownSize) BodyLetterSpacingPt() float32 {
	switch s {
	case MarkdownSizeSm:
		return 0.2
	case MarkdownSizeDoc:
		return 0.35
	default:
		return 0.3
	}
}

// CJKGapPt returns the purely visual inter-script gap in points for fontSize.
func CJKGapPt(fontSize float32) float32 {
	return cjkGapPt(fontSize)
}

func cjkGapPt(fontSize float32) float32 {
	return max(float32(2.0), fontSize*0.18)
}

// CJKRun is one contiguous text segment emitted by SplitCJKAutospace.
type CJKRun = cjkRun

type cjkRun struct {
	Text     string
	PadStart bool
}

// SplitCJKAutospace splits prose at CJK<->Latin/digit boundaries without mutating underlying text.
func SplitCJKAutospace(text string, prev rune) ([]CJKRun, rune) {
	return splitCJKAutospace(text, prev)
}

// isCJKChar reports whether r is a CJK ideograph, Kana, or Hangul syllable.
// Fullwidth CJK punctuation is intentionally excluded because those glyphs already
// carry built-in half-em side bearings.
func isCJKChar(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0x3040 && r <= 0x30FF) ||
		(r >= 0x31F0 && r <= 0x31FF) ||
		(r >= 0xAC00 && r <= 0xD7AF) ||
		(r >= 0x20000 && r <= 0x2FA1F)
}

func isLatinWordRune(r rune) bool {
	return (r >= 'A' && r <= 'Z') ||
		(r >= 'a' && r <= 'z') ||
		(r >= '0' && r <= '9') ||
		(r >= 0x00C0 && r <= 0x024F)
}

func isLatinOpen(r rune) bool {
	return isLatinWordRune(r) || r == '$' || r == '€' || r == '£' || r == '¥'
}

func isLatinClose(r rune) bool {
	return isLatinWordRune(r) || r == '%' || r == '‰'
}

func needsCJKGap(prev, next rune) bool {
	if prev == 0 || next == 0 {
		return false
	}
	return (isCJKChar(prev) && isLatinOpen(next)) || (isLatinClose(prev) && isCJKChar(next))
}

// splitCJKAutospace splits prose at CJK<->Latin/digit boundaries so each run can
// receive purely visual PaddingStart without injecting Unicode spaces into the
// underlying text (preserving exact clipboard copy and search semantics).
func splitCJKAutospace(text string, prev rune) ([]cjkRun, rune) {
	if text == "" {
		return nil, prev
	}
	var runs []cjkRun
	segStart := 0
	segPad := false
	curPrev := prev
	for i := 0; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if r == '\n' || r == '\r' {
			curPrev = 0
			i += sz
			continue
		}
		if needsCJKGap(curPrev, r) {
			if i > segStart {
				runs = append(runs, cjkRun{Text: text[segStart:i], PadStart: segPad})
				segStart = i
				segPad = true
			} else {
				segPad = true
			}
		}
		curPrev = r
		i += sz
	}
	if len(runs) == 0 {
		return []cjkRun{{Text: text, PadStart: segPad}}, curPrev
	}
	if segStart < len(text) {
		runs = append(runs, cjkRun{Text: text[segStart:], PadStart: segPad})
	}
	return runs, curPrev
}

func emitAutospacedText(text string, st inlineStyle, p design.Palette, prevRune *rune) {
	if text == "" {
		return
	}
	gap := cjkGapPt(st.fontSize)
	if st.code {
		if prevRune != nil && isCJKChar(*prevRune) {
			myui.Box().Style(style.Width(gap), style.Height(1))
		}
		emitInlineText(text, st, p, 0)
		if prevRune != nil {
			*prevRune = 'a'
		}
		return
	}
	var prev rune
	if prevRune != nil {
		prev = *prevRune
	}
	runs, last := splitCJKAutospace(text, prev)
	if prevRune != nil {
		*prevRune = last
	}
	for _, run := range runs {
		var padStart float32
		if run.PadStart {
			padStart = gap
		}
		emitInlineText(run.Text, st, p, padStart)
	}
}

func emitInlineText(text string, st inlineStyle, p design.Palette, padStart float32) {
	attrs := []style.Attr{
		design.FontSans(),
		style.FontSize(st.fontSize),
		style.FontWeight(st.weight),
		style.TextColor(st.color),
	}
	if st.lineHeight > 0 {
		attrs = append(attrs, style.FixedLineHeight(st.lineHeight))
	}
	if st.letterSpacing != 0 && !st.code {
		attrs = append(attrs, style.LetterSpacing(st.letterSpacing))
	}
	if !st.code {
		attrs = append(attrs, style.FontFeatures("chws"))
	}
	if st.italic {
		attrs = append(attrs, style.Italic(true))
	}
	if st.strike {
		attrs = append(attrs, style.Strikethrough(true))
	}
	if st.code {
		px := float32(4.5)
		if st.isDoc {
			px = 5.5
		}
		attrs = append(attrs,
			design.FontMono(),
			style.FontSize(max(11, st.fontSize-1.5)),
			style.LetterSpacing(0),
			style.TextColor(p.Ink),
			style.Background(p.InlineCode),
			style.Radius(4),
			style.Padding(1, px, 1, px),
		)
	} else if padStart > 0 {
		attrs = append(attrs, style.Padding(0, 0, 0, padStart))
	}
	myui.Text(text).Style(attrs...)
}
