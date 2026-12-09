package blockeditor

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

var reInlineIssueWiki = regexp.MustCompile(`\[\[issue:(\d+)(?:\|([^\]\n]+))?\]\]`)

// InlineTextStyle configures typography for Option B read/edit inline blocks.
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
		FontWeight: 400,
		TextColor:  p.Ink,
	}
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
// or RenderInlineRichText in read state (clicking enters edit mode when not ReadOnly).
func RenderEditableOrRichText(p design.Palette, ctx *DocContext, blk protocol.DocBlock, text string, st InlineTextStyle) {
	if ctx != nil && ctx.isEditing(blk.ID) {
		InlineEditor(p, ctx, blk, st)
		return
	}
	bid := blk.ID
	initial := text
	box := myui.Box().
		Label("block-read-" + bid).
		Style(
			style.Width(style.Percent(100)),
			style.MinHeight(22),
		)
	if ctx != nil && !ctx.ReadOnly {
		box = box.Style(style.Cursor(style.CursorText)).OnClick(func() {
			if ctx.OnStartEdit != nil {
				ctx.OnStartEdit(bid, initial)
			} else if ctx.OnBlockClick != nil {
				ctx.OnBlockClick(bid)
			}
		})
	}
	box.Children(func() {
		RenderInlineRichText(p, ctx, text, st)
	})
}

// RenderInlineRichText renders Option B read-state rich Markdown spans and interactive entity chips
// (`[[note:id|Title]]`, `[[issue:num|Title]]`, `#num` via `rich.RenderIssueChip`, `@mention`, `file://`).
func RenderInlineRichText(p design.Palette, ctx *DocContext, text string, st InlineTextStyle) {
	if st.FontSize <= 0 {
		st.FontSize = 14
	}
	if st.TextColor == (style.Color{}) {
		st.TextColor = p.Ink
	}
	if strings.TrimSpace(text) == "" {
		ph := st.Placeholder
		if ph == "" {
			ph = locales.NotesEditParagraphOrType()
		}
		myui.Text(ph).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(st.FontSize),
			style.TextColor(p.Faint),
		)
		return
	}

	var dir *rich.IssueDirectory
	if ctx != nil && len(ctx.Issues) > 0 {
		dir = rich.NewIssueDirectory()
		dir.Set(ctx.Issues)
	}

	spans := rich.ParseInlineSpans(text)
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Wrap(true),
			style.Align(style.Center),
			style.Gap(2),
		).
		Children(func() {
			for _, sp := range spans {
				switch sp.Kind {
				case "hardBreak":
					myui.Box().Style(style.Width(style.Percent(100)), style.Height(4))
				case "ref":
					if sp.Target != nil {
						renderInlineRefChip(p, ctx, sp.Target, dir)
					}
				case "text":
					renderInlineSpanText(p, ctx, sp, st, dir)
				}
			}
		})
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
			var onPress func(uint32)
			if ctx != nil {
				onPress = ctx.OnNavigateIssue
			}
			rich.RenderIssueChip(p, uint32(num64), false, dir, onPress)
			return
		}
		renderEntityBadge(p, ref.Raw, p.Accent, nil)
	default:
		renderEntityBadge(p, ref.Label, p.InfoInk, nil)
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
		myui.Box().Style(
			style.PaddingX(5),
			style.PaddingY(1),
			style.Radius(4),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).Children(func() {
			myui.Text(sp.Text).Style(
				style.Font(design.DefaultTypography.Mono),
				style.FontSize(max(11, base.FontSize-1.5)),
				style.TextColor(p.CodeInk),
			)
		})
		return
	}

	if href != "" {
		url := href
		btn := myui.ButtonBase().
			Style(style.Cursor(style.CursorPointer)).
			Tooltip(url).
			OnClick(func() {
				if ctx != nil && ctx.OnOpenURL != nil {
					ctx.OnOpenURL(url)
				}
			})
		btn.Children(func() {
			myui.Text(sp.Text).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(base.FontSize),
				style.TextColor(p.Accent),
				style.Underline(true),
			)
		})
		return
	}

	// Scan for [[issue:num|Title]] first, then delegate remaining runs to rich.ScanInlineEntities.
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
			var onPress func(uint32)
			if ctx != nil {
				onPress = ctx.OnNavigateIssue
			}
			rich.RenderIssueChip(p, uint32(num64), false, dir, onPress)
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
			var onPress func(uint32)
			if ctx != nil {
				onPress = ctx.OnNavigateIssue
			}
			rich.RenderIssueChip(p, tok.IssueNumber, false, dir, onPress)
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
			font := design.DefaultTypography.Sans
			if base.Monospace {
				font = design.DefaultTypography.Mono
			}
			weight := base.FontWeight
			if bold && weight < 600 {
				weight = 600
			}
			t := myui.Text(tok.Text).Style(
				style.Font(font),
				style.FontSize(base.FontSize),
				style.FontWeight(weight),
				style.TextColor(base.TextColor),
			)
			if italic {
				t.Style(style.Italic(true))
			}
			if strike {
				t.Style(style.Strikethrough(true))
			}
		}
	}
}

func renderNoteWikiChip(p design.Palette, ctx *DocContext, noteID, label string) {
	if label == "" {
		label = noteID
	}
	id := noteID
	myui.ButtonBase().
		Label("wikilink-note-" + id).
		Style(
			style.PaddingX(6),
			style.PaddingY(1),
			style.Radius(4),
			style.Background(p.InfoSoft),
			style.BorderWidth(1),
			style.BorderColor(p.Accent),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if ctx != nil && ctx.OnNavigateNote != nil {
				ctx.OnNavigateNote(id)
			}
		}).
		Children(func() {
			myui.Text(label).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Accent),
			)
		})
}

func renderEntityBadge(p design.Palette, label string, col style.Color, onClick func()) {
	btn := myui.ButtonBase().
		Style(
			style.PaddingX(5),
			style.PaddingY(1),
			style.Radius(4),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		)
	if onClick != nil {
		btn = btn.Style(style.Cursor(style.CursorPointer)).OnClick(onClick)
	}
	btn.Children(func() {
		myui.Text(label).Style(
			style.Font(design.DefaultTypography.Sans),
			style.FontSize(12),
			style.FontWeight(500),
			style.TextColor(col),
		)
	})
}

// InlineEditor renders the Option B edit-state Markdown TextAreaBase with quick format toolbar,
// Cmd+B/I/E/K formatting shortcuts, Tab/Shift+Tab indent/outdent, Enter split,
// Markdown input rules, `/` SlashMenu trigger, and `[[` WikilinkMenu trigger.
func InlineEditor(p design.Palette, ctx *DocContext, blk protocol.DocBlock, st InlineTextStyle) {
	if ctx == nil {
		return
	}
	draft := ctx.EditDraft
	if draft == nil {
		initial, _ := blk.Kind.PrimaryText()
		draft = myui.NewSignal(initial)
	}
	if st.FontSize <= 0 {
		st.FontSize = 14
	}
	bid := blk.ID

	wrapSelection := func(prefix, suffix string) {
		cur := draft.Peek()
		draft.Set(cur + prefix + suffix)
	}

	myui.Column().
		Label("block-editor-" + bid).
		Style(
			style.Width(style.Percent(100)),
			style.Gap(4),
			style.Padding(6),
			style.Radius(6),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Accent),
		).
		Children(func() {
			// Quick format toolbar: B, I, Code, Link, [[, /, Done
			myui.Row().
				Label("block-format-bar-" + bid).
				Style(
					style.Gap(4),
					style.Align(style.Center),
					style.Wrap(true),
				).
				Children(func() {
					formatButtons := []struct {
						id, lbl, pre, suf string
					}{
						{"bold", "B", "**", "**"},
						{"italic", "I", "_", "_"},
						{"code", "Code", "`", "`"},
						{"link", "Link", "[", "](https://)"},
					}
					for _, fb := range formatButtons {
						cur := fb
						components.ActionButton(cur.lbl, components.ButtonGhost, p).
							Label("fmt-" + cur.id + "-" + bid).
							Style(style.Height(22), style.PaddingX(6)).
							OnClick(func() { wrapSelection(cur.pre, cur.suf) })
					}
					components.ActionButton("[[", components.ButtonGhost, p).
						Label("fmt-wiki-" + bid).
						Style(style.Height(22), style.PaddingX(6)).
						OnClick(func() {
							draft.Set(draft.Peek() + "[[")
							if ctx.OnOpenWikilinkMenu != nil {
								ctx.OnOpenWikilinkMenu(bid, "")
							}
						})
					components.ActionButton("/", components.ButtonGhost, p).
						Label("fmt-slash-" + bid).
						Style(style.Height(22), style.PaddingX(6)).
						OnClick(func() {
							if ctx.OnOpenSlashMenu != nil {
								ctx.OnOpenSlashMenu(bid, "")
							}
						})
					components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).
						Label("fmt-commit-" + bid).
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(func() {
							if ctx.OnCommitEdit != nil {
								ctx.OnCommitEdit(bid, draft.Peek())
							}
						})
				})

			font := design.DefaultTypography.Sans
			if st.Monospace {
				font = design.DefaultTypography.Mono
			}
			ph := st.Placeholder
			if ph == "" {
				ph = locales.NotesEditParagraphOrType()
			}
			inp := myui.TextAreaBase(draft)
			inp.Label("block-textarea-" + bid)
			inp.Lines(1, 10)
			inp.Placeholder(ph)
			inp.Style(
				style.Width(style.Percent(100)),
				style.Font(font),
				style.FontSize(st.FontSize),
				style.FontWeight(st.FontWeight),
				style.TextColor(p.Ink),
			)
			inp.OnChange(func() {
				val := draft.Peek()
				// Markdown input rules (e.g. "# ", "- ", "[] ", "> ")
				if res, ok := TryApplyInputRule(val, bid, false); ok && res.Block != nil && ctx.OnUpdateBlock != nil {
					ctx.OnUpdateBlock(*res.Block)
					if pt, ok2 := res.Block.Kind.PrimaryText(); ok2 {
						draft.Set(pt)
					}
					return
				}
				// `/` SlashMenu trigger
				if trig, ok := note.DetectSlashTrigger(val, nil); ok && ctx.OnOpenSlashMenu != nil {
					ctx.OnOpenSlashMenu(bid, trig.Query)
					return
				}
				// `[[` WikilinkMenu trigger
				if q, _, ok := DetectWikilinkTrigger(val); ok && ctx.OnOpenWikilinkMenu != nil {
					ctx.OnOpenWikilinkMenu(bid, q)
				}
			})
			inp.OnKey(func(k myui.KeyEvent) bool {
				cmd := k.Mods&(myui.Cmd|myui.Ctrl) != 0
				switch {
				case cmd && k.Key == myui.KeyB:
					wrapSelection("**", "**")
					return true
				case cmd && k.Key == myui.KeyI:
					wrapSelection("_", "_")
					return true
				case cmd && k.Key == myui.KeyE:
					wrapSelection("`", "`")
					return true
				case cmd && k.Key == myui.KeyK:
					wrapSelection("[", "](https://)")
					return true
				case k.Key == myui.KeyTab && k.Mods&myui.Shift != 0:
					if ctx.OnOutdentBlock != nil {
						ctx.OnOutdentBlock(bid)
						return true
					}
				case k.Key == myui.KeyTab && k.Mods == 0:
					if ctx.OnIndentBlock != nil {
						ctx.OnIndentBlock(bid)
						return true
					}
				case k.Key == myui.KeyEnter && k.Mods == 0:
					val := draft.Peek()
					if res, ok := TryApplyInputRule(val, bid, true); ok {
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
						ctx.OnSplitBlock(bid, val, "")
						return true
					}
					if ctx.OnCommitEdit != nil {
						ctx.OnCommitEdit(bid, val)
						return true
					}
				case k.Key == myui.KeyEscape:
					if ctx.OnCancelEdit != nil {
						ctx.OnCancelEdit(bid)
						return true
					}
				}
				return false
			})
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
