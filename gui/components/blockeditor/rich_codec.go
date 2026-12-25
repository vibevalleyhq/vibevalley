package blockeditor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui/richtext"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	vvRefTagNotePrefix  = "vvref:note:"
	vvRefTagIssuePrefix = "vvref:issue:"
)

func newRichIssueDirectory(issues []protocol.Issue) *rich.IssueDirectory {
	if len(issues) == 0 {
		return nil
	}
	entries := make([]rich.IssueEntry, len(issues))
	for i, iss := range issues {
		entries[i] = rich.IssueEntry{
			Number: iss.Number,
			Title:  iss.Title,
			Status: string(iss.Status),
		}
	}
	dir := rich.NewIssueDirectory()
	dir.Set(entries)
	return dir
}

// MarkdownToRichText converts a single block's inline Markdown (including `[[note:id|Label]]`
// and `[[issue:num|Label]]` entity refs) into a MyGo richtext.Text for isomorphic WYSIWYG editing.
func MarkdownToRichText(md string, issues []protocol.Issue) richtext.Text {
	if md == "" {
		return richtext.Text{}
	}
	dir := newRichIssueDirectory(issues)
	var paras []richtext.Paragraph
	var cur []richtext.Run

	flushPara := func() {
		paras = append(paras, richtext.Paragraph{Runs: cur})
		cur = nil
	}

	appendRun := func(text string, attr richtext.Attributes) {
		if text == "" {
			return
		}
		lines := strings.Split(text, "\n")
		for idx, line := range lines {
			if idx > 0 {
				flushPara()
			}
			if line != "" {
				cur = append(cur, richtext.Run{Text: line, Attributes: attr})
			}
		}
	}

	emitIssueRef := func(num uint32, rawLabel string) {
		display := fmt.Sprintf("#%d", num)
		tagPayload := fmt.Sprintf("%d", num)
		if rawLabel != "" {
			tagPayload += "|" + rawLabel
		}
		cur = append(cur, richtext.Run{
			Text:       display,
			Attributes: richtext.Attributes{Tag: vvRefTagIssuePrefix + tagPayload},
		})
	}

	emitNoteRef := func(id, label string) {
		display := label
		if display == "" {
			display = id
		}
		tagPayload := id
		if label != "" {
			tagPayload += "|" + label
		}
		cur = append(cur, richtext.Run{
			Text:       display,
			Attributes: richtext.Attributes{Tag: vvRefTagNotePrefix + tagPayload},
		})
	}

	_ = dir
	spans := rich.ParseInlineSpans(md)
	for _, sp := range spans {
		switch sp.Kind {
		case "hardBreak":
			flushPara()
		case "math":
			delim := "$"
			if sp.Display {
				delim = "$$"
			}
			appendRun(delim+sp.Text+delim, richtext.Attributes{})
		case "image":
			appendRun(fmt.Sprintf("![%s](%s)", sp.Text, sp.URL), richtext.Attributes{})
		case "ref":
			appendRichRefSpan(sp.Target, appendRun, emitNoteRef, emitIssueRef)
		case "text":
			appendRichTextSpan(sp, appendRun, emitNoteRef, emitIssueRef)
		}
	}
	flushPara()
	return richtext.TextOf(paras...)
}

func appendRichRefSpan(
	target *rich.VvInlineRef,
	appendRun func(string, richtext.Attributes),
	emitNoteRef func(id, label string),
	emitIssueRef func(num uint32, rawLabel string),
) {
	if target == nil {
		return
	}
	switch target.Kind {
	case "note":
		emitNoteRef(target.ID, target.Label)
	case "issue":
		if num64, err := strconv.ParseUint(strings.TrimPrefix(target.ID, "#"), 10, 32); err == nil {
			emitIssueRef(uint32(num64), target.Label)
		} else {
			appendRun(target.Raw, richtext.Attributes{})
		}
	case "issueNumber":
		// Explicit [[#42|Label]] wikilinks become issue ref tags; bare #42 stays editable plain text.
		trimmed := strings.TrimPrefix(target.ID, "#")
		if strings.HasPrefix(target.Raw, "[[") {
			if num64, err := strconv.ParseUint(trimmed, 10, 32); err == nil {
				lbl := target.Label
				if lbl == "#"+trimmed {
					lbl = ""
				}
				emitIssueRef(uint32(num64), lbl)
				return
			}
		}
		raw := target.Raw
		if raw == "" {
			raw = "#" + trimmed
		}
		appendRun(raw, richtext.Attributes{})
	default:
		raw := target.Raw
		if raw == "" {
			raw = target.Label
		}
		appendRun(raw, richtext.Attributes{})
	}
}

func appendRichTextSpan(
	sp rich.VvInlineSpan,
	appendRun func(string, richtext.Attributes),
	emitNoteRef func(id, label string),
	emitIssueRef func(num uint32, rawLabel string),
) {
	var attr richtext.Attributes
	for _, m := range sp.Marks {
		switch m.Kind {
		case "bold", "strong":
			attr.Weight = 600
		case "italic", "em":
			attr.Italic = true
		case "code":
			attr.Code = true
		case "strike", "strikethrough":
			attr.Strikethrough = true
		case "link":
			attr.Link = m.Href
		}
	}
	if attr.Code || attr.Link != "" {
		appendRun(sp.Text, attr)
		return
	}
	// Split out [[issue:N|Label]] and [[note:id|Label]] tokens inside plain text runs.
	locs := reInlineIssueWiki.FindAllStringSubmatchIndex(sp.Text, -1)
	pos := 0
	for _, loc := range locs {
		if loc[0] > pos {
			appendRichEntities(sp.Text[pos:loc[0]], attr, appendRun, emitNoteRef, emitIssueRef)
		}
		numStr := sp.Text[loc[2]:loc[3]]
		lbl := ""
		if loc[4] >= 0 && loc[5] >= 0 {
			lbl = sp.Text[loc[4]:loc[5]]
		}
		if num64, err := strconv.ParseUint(numStr, 10, 32); err == nil {
			emitIssueRef(uint32(num64), lbl)
		} else {
			appendRun(sp.Text[loc[0]:loc[1]], attr)
		}
		pos = loc[1]
	}
	if pos < len(sp.Text) {
		appendRichEntities(sp.Text[pos:], attr, appendRun, emitNoteRef, emitIssueRef)
	}
}

func appendRichEntities(
	seg string,
	attr richtext.Attributes,
	appendRun func(string, richtext.Attributes),
	emitNoteRef func(id, label string),
	emitIssueRef func(num uint32, label string),
) {
	tokens := rich.ScanInlineEntities(seg, false)
	for _, tok := range tokens {
		switch tok.Kind {
		case rich.InlineEntityNote:
			emitNoteRef(tok.NoteID, tok.NoteLabel)
		case rich.InlineEntityIssue:
			// Bare #N stays plain text so editing #42 doesn't trap the user in a tag run.
			appendRun(tok.Text, attr)
		default:
			appendRun(tok.Text, attr)
		}
	}
}

// RichTextToMarkdown serializes a single block's richtext.Text back to canonical inline Markdown,
// round-tripping `[[note:id|Label]]` and `[[issue:num|Label]]` tags without escaping them.
func RichTextToMarkdown(tx richtext.Text) string {
	var b strings.Builder
	firstPara := true
	for _, para := range tx.Paragraphs() {
		if !firstPara {
			b.WriteByte('\n')
		}
		firstPara = false
		for _, run := range para.Runs {
			if run.Text == "" {
				continue
			}
			if payload, ok := strings.CutPrefix(run.Attributes.Tag, vvRefTagNotePrefix); ok {
				id, lbl, hasLbl := strings.Cut(payload, "|")
				if hasLbl && lbl != "" {
					fmt.Fprintf(&b, "[[note:%s|%s]]", id, lbl)
				} else {
					fmt.Fprintf(&b, "[[note:%s]]", id)
				}
				continue
			}
			if payload, ok := strings.CutPrefix(run.Attributes.Tag, vvRefTagIssuePrefix); ok {
				num, lbl, hasLbl := strings.Cut(payload, "|")
				if hasLbl && lbl != "" {
					fmt.Fprintf(&b, "[[issue:%s|%s]]", num, lbl)
				} else {
					fmt.Fprintf(&b, "[[issue:%s]]", num)
				}
				continue
			}
			b.WriteString(formatInlineRunMarkdown(run.Text, run.Attributes))
		}
	}
	return b.String()
}

func formatInlineRunMarkdown(text string, attr richtext.Attributes) string {
	out := text
	if attr.Code {
		fence := "`"
		for strings.Contains(out, fence) {
			fence += "`"
		}
		if strings.HasPrefix(out, "`") || strings.HasSuffix(out, "`") {
			out = fence + " " + out + " " + fence
		} else {
			out = fence + out + fence
		}
	}
	if attr.Bold() {
		out = "**" + out + "**"
	}
	if attr.Italic {
		out = "_" + out + "_"
	}
	if attr.Strikethrough {
		out = "~~" + out + "~~"
	}
	if attr.Link != "" {
		out = "[" + out + "](" + attr.Link + ")"
	}
	return out
}
