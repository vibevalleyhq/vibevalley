package note

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

func formatTableCell(raw string) string {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\n", "<br>")
	var out strings.Builder
	for i := 0; i < len(normalized); i++ {
		if normalized[i] == '|' {
			out.WriteString(`\|`)
		} else {
			out.WriteByte(normalized[i])
		}
	}
	return out.String()
}

func formatColumnWidthRatio(ratio protocol.JsNumber) string {
	v := float64(ratio)
	if math.Abs(v-math.Round(v)) < 1e-6 {
		return strconv.FormatInt(int64(math.Round(v)), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func indentLines(text string, pad int) string {
	prefix := strings.Repeat(" ", pad)
	lines := splitMarkdownLines(text)
	out := make([]string, len(lines))
	for i, l := range lines {
		if l == "" {
			out[i] = ""
		} else {
			out[i] = prefix + l
		}
	}
	return strings.Join(out, "\n")
}

func listItemMarkdown(block *protocol.DocBlock, ordinal uint32) string {
	var marker, text string
	switch block.Kind.Type {
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted == nil {
			return ""
		}
		marker = "- "
		text = block.Kind.Bulleted.Text
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered == nil {
			return ""
		}
		n := max(ordinal, 1)
		marker = fmt.Sprintf("%d. ", n)
		text = block.Kind.Numbered.Text
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo == nil {
			return ""
		}
		if block.Kind.Todo.Checked {
			marker = "- [x] "
		} else {
			marker = "- [ ] "
		}
		text = block.Kind.Todo.Text
	default:
		return ""
	}
	out := marker + text
	if block.Children != nil && len(*block.Children) > 0 {
		pad := 2
		if block.Kind.Type == protocol.BlockKindTypeNumbered {
			pad = len(marker)
		}
		out += "\n" + indentLines(BlocksToMarkdown(*block.Children), pad)
	}
	return out
}

type markdownPart struct {
	listItem bool
	text     string
}

type compareMarkdownJSONImage struct {
	URL   string `json:"url"`
	Label string `json:"label"`
}

type compareMarkdownJSONSpec struct {
	Title  *string                  `json:"title"`
	Before compareMarkdownJSONImage `json:"before"`
	After  compareMarkdownJSONImage `json:"after"`
}

func pushBlockMarkdown(block *protocol.DocBlock, ordinal uint32, out *[]markdownPart) {
	if isListItemKind(block.Kind) {
		*out = append(*out, markdownPart{
			listItem: true,
			text:     listItemMarkdown(block, ordinal),
		})
		return
	}
	var parts []string
	childrenInline := false
	pushBlockBodyMarkdown(block, &parts, &childrenInline)
	for _, p := range parts {
		*out = append(*out, markdownPart{listItem: false, text: p})
	}
	if !childrenInline && block.Children != nil && len(*block.Children) > 0 {
		children := *block.Children
		ordinals := BlockListOrdinals(children)
		for i := range children {
			pushBlockMarkdown(&children[i], ordinals[i], out)
		}
	}
}

func pushBlockBodyMarkdown(block *protocol.DocBlock, out *[]string, childrenInline *bool) {
	var children []protocol.DocBlock
	if block.Children != nil {
		children = *block.Children
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil && strings.TrimSpace(block.Kind.Prose.Text) != "" {
			*out = append(*out, block.Kind.Prose.Text)
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			lvl := min(max(int(block.Kind.Heading.Level), 1), 6)
			*out = append(*out, strings.Repeat("#", lvl)+" "+block.Kind.Heading.Text)
		}
	case protocol.BlockKindTypeBulleted, protocol.BlockKindTypeNumbered, protocol.BlockKindTypeTodo:
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			if block.Kind.Callout.Title != nil {
				*out = append(*out, fmt.Sprintf("> **%s**\n> %s", *block.Kind.Callout.Title, block.Kind.Callout.Text))
			} else {
				*out = append(*out, "> "+block.Kind.Callout.Text)
			}
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			lang := ""
			if block.Kind.Code.Language != nil {
				lang = *block.Kind.Code.Language
			}
			*out = append(*out, fmt.Sprintf("```%s\n%s\n```", lang, block.Kind.Code.Code))
		}
	case protocol.BlockKindTypeDivider, protocol.BlockKindTypePageBreak:
		*out = append(*out, "---")
	case protocol.BlockKindTypeBaseEmbed:
		if block.Kind.BaseEmbed != nil {
			*out = append(*out, fmt.Sprintf("![[note:%s]]", block.Kind.BaseEmbed.NoteId))
		}
	case protocol.BlockKindTypeIssueCard:
		if block.Kind.IssueCard != nil {
			*out = append(*out, fmt.Sprintf("![[issue:%s]]", block.Kind.IssueCard.IssueId))
		}
	case protocol.BlockKindTypeIssueList:
		label := "all"
		if block.Kind.IssueList != nil && block.Kind.IssueList.Repo != nil {
			label = *block.Kind.IssueList.Repo
		}
		*out = append(*out, fmt.Sprintf("<!-- issue-list:%s -->", label))
	case protocol.BlockKindTypeKpi:
		if block.Kind.Kpi != nil {
			lines := make([]string, 0, len(block.Kind.Kpi.Items))
			for _, it := range block.Kind.Kpi.Items {
				lines = append(lines, fmt.Sprintf("- **%s**: %s", it.Label, it.Value))
			}
			*out = append(*out, strings.Join(lines, "\n"))
		}
	case protocol.BlockKindTypeDiagram:
		if block.Kind.Diagram != nil {
			*out = append(*out, fmt.Sprintf("```mermaid\n%s\n```", block.Kind.Diagram.Source))
		}
	case protocol.BlockKindTypeChart:
		title := "chart"
		if block.Kind.Chart != nil && block.Kind.Chart.Title != nil {
			title = *block.Kind.Chart.Title
		}
		*out = append(*out, fmt.Sprintf("<!-- chart:%s -->", title))
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil {
			c := block.Kind.Compare
			if strings.TrimSpace(c.BeforeAsset) != "" || strings.TrimSpace(c.AfterAsset) != "" {
				spec := compareMarkdownJSONSpec{
					Title:  c.Title,
					Before: compareMarkdownJSONImage{URL: c.BeforeAsset, Label: c.BeforeLabel},
					After:  compareMarkdownJSONImage{URL: c.AfterAsset, Label: c.AfterLabel},
				}
				raw, _ := json.MarshalIndent(spec, "", "  ")
				*out = append(*out, fmt.Sprintf("```compare\n%s\n```", string(raw)))
			} else {
				title := "diff"
				if c.Title != nil {
					title = *c.Title
				}
				*out = append(*out, fmt.Sprintf("<!-- compare:%s (%s vs %s) -->", title, c.BeforeLabel, c.AfterLabel))
			}
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil {
			m := block.Kind.Media
			var md strings.Builder
			if m.MediaKind == protocol.MediaKindImage {
				capStr := ""
				if m.Caption != nil {
					capStr = *m.Caption
				}
				fmt.Fprintf(&md, "![%s](%s)", capStr, m.Src)
			} else {
				capStr := "media"
				if m.Caption != nil {
					capStr = *m.Caption
				}
				fmt.Fprintf(&md, "![%s (%s)](%s)", capStr, m.MediaKind, m.Src)
			}
			if m.Annotations != nil && len(*m.Annotations) > 0 {
				for _, ann := range *m.Annotations {
					fmt.Fprintf(&md, "\n- [#%d %s · %s] %s", ann.Number, ann.Severity, ann.Status, ann.Title)
				}
			}
			*out = append(*out, md.String())
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			title := "preview"
			if block.Kind.Preview.Title != nil {
				title = *block.Kind.Preview.Title
			}
			*out = append(*out, fmt.Sprintf("<!-- preview:%s (%s) -->", title, block.Kind.Preview.Entry))
		}
	case protocol.BlockKindTypeColumns:
		*childrenInline = true
		lines := []string{"::: columns"}
		for i := range children {
			col := &children[i]
			var ratio *protocol.JsNumber
			if col.Kind.Type == protocol.BlockKindTypeColumn && col.Kind.Column != nil {
				ratio = col.Kind.Column.WidthRatio
			}
			if ratio != nil {
				lines = append(lines, "::: column width="+formatColumnWidthRatio(*ratio))
			} else {
				lines = append(lines, "::: column")
			}
			var inner string
			if col.Kind.Type == protocol.BlockKindTypeColumn {
				if col.Children != nil {
					inner = BlocksToMarkdown(*col.Children)
				}
			} else {
				inner = BlocksToMarkdown([]protocol.DocBlock{*col})
			}
			if inner != "" {
				lines = append(lines, inner)
			}
			lines = append(lines, ":::")
		}
		lines = append(lines, ":::")
		*out = append(*out, strings.Join(lines, "\n"))
	case protocol.BlockKindTypeColumn:
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			qLines := splitMarkdownLines(block.Kind.Quote.Text)
			lines := make([]string, 0, len(qLines)+1)
			for _, l := range qLines {
				lines = append(lines, "> "+l)
			}
			if len(lines) == 0 {
				lines = append(lines, ">")
			}
			if block.Kind.Quote.Attribution != nil {
				if attr := strings.TrimSpace(*block.Kind.Quote.Attribution); attr != "" {
					lines = append(lines, "> — "+attr)
				}
			}
			*out = append(*out, strings.Join(lines, "\n"))
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			*childrenInline = true
			openTag := "<details open>"
			if block.Collapsed != nil && *block.Collapsed {
				openTag = "<details>"
			}
			body := BlocksToMarkdown(children)
			if body == "" {
				*out = append(*out, fmt.Sprintf("%s\n<summary>%s</summary>\n</details>", openTag, block.Kind.Toggle.Title))
			} else {
				*out = append(*out, fmt.Sprintf("%s\n<summary>%s</summary>\n\n%s\n</details>", openTag, block.Kind.Toggle.Title, body))
			}
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil && len(block.Kind.Table.Headers) > 0 {
			tbl := block.Kind.Table
			formatRow := func(row []string) string {
				cells := make([]string, len(tbl.Headers))
				for idx := range tbl.Headers {
					val := ""
					if idx < len(row) {
						val = row[idx]
					}
					cells[idx] = formatTableCell(val)
				}
				return "| " + strings.Join(cells, " | ") + " |"
			}
			tableLines := make([]string, 0, len(tbl.Rows)+2)
			tableLines = append(tableLines, formatRow(tbl.Headers))
			sep := make([]string, len(tbl.Headers))
			for idx := range tbl.Headers {
				s := "---"
				if tbl.Alignments != nil && idx < len(*tbl.Alignments) {
					switch (*tbl.Alignments)[idx] {
					case protocol.ColumnAlignLeft:
						s = ":---"
					case protocol.ColumnAlignCenter:
						s = ":---:"
					case protocol.ColumnAlignRight:
						s = "---:"
					}
				}
				sep[idx] = s
			}
			tableLines = append(tableLines, "| "+strings.Join(sep, " | ")+" |")
			for _, row := range tbl.Rows {
				tableLines = append(tableLines, formatRow(row))
			}
			*out = append(*out, strings.Join(tableLines, "\n"))
		}
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			bm := block.Kind.Bookmark
			label := bm.Url
			if bm.Title != nil && *bm.Title != "" {
				label = *bm.Title
			}
			if bm.Description != nil && *bm.Description != "" {
				*out = append(*out, fmt.Sprintf("[%s](%s) — %s", label, bm.Url, *bm.Description))
			} else {
				*out = append(*out, fmt.Sprintf("[%s](%s)", label, bm.Url))
			}
		}
	case protocol.BlockKindTypeToc:
		*out = append(*out, "<!-- toc -->")
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			display := true
			if block.Kind.Math.Display != nil {
				display = *block.Kind.Math.Display
			}
			if display {
				*out = append(*out, fmt.Sprintf("$$\n%s\n$$", block.Kind.Math.Expression))
			} else {
				*out = append(*out, fmt.Sprintf("$%s$", block.Kind.Math.Expression))
			}
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			sa := block.Kind.SvgArtifact
			if sa.Steps != nil || sa.Annotations != nil || sa.WidgetSpec != nil {
				raw, err := json.MarshalIndent(block, "", "  ")
				if err != nil {
					*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup))
				} else {
					*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", string(raw)))
				}
			} else if sa.Title != nil && strings.TrimSpace(*sa.Title) != "" {
				*out = append(*out, fmt.Sprintf("```svg-artifact %s\n%s\n```", strings.TrimSpace(*sa.Title), sa.SvgMarkup))
			} else {
				*out = append(*out, fmt.Sprintf("```svg-artifact\n%s\n```", sa.SvgMarkup))
			}
		}
	case protocol.BlockKindTypeEmbed:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```embed\n%s\n```", string(raw)))
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			ms := block.Kind.MotionScene
			if ms.Title != nil && strings.TrimSpace(*ms.Title) != "" {
				*out = append(*out, fmt.Sprintf("```dolly %s\n%s\n```", strings.TrimSpace(*ms.Title), ms.Source))
			} else {
				*out = append(*out, fmt.Sprintf("```dolly\n%s\n```", ms.Source))
			}
		}
	case protocol.BlockKindTypeWidget:
		raw, _ := json.MarshalIndent(block, "", "  ")
		*out = append(*out, fmt.Sprintf("```widget\n%s\n```", string(raw)))
	}
}

// BlocksToMarkdown renders structured DocBlocks into readable Markdown.
func blocksToMarkdownImpl(blocks []protocol.DocBlock) string {
	ordinals := BlockListOrdinals(blocks)
	var parts []markdownPart
	for i := range blocks {
		pushBlockMarkdown(&blocks[i], ordinals[i], &parts)
	}
	var out strings.Builder
	prevList := false
	for _, part := range parts {
		if part.text == "" {
			continue
		}
		if out.Len() > 0 {
			if prevList && part.listItem {
				out.WriteByte('\n')
			} else {
				out.WriteString("\n\n")
			}
		}
		out.WriteString(part.text)
		prevList = part.listItem
	}
	return out.String()
}
