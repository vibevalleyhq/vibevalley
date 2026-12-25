package note

import (
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SplitBlockAtSelection splits a text block at UTF-16 selection [selStart, selEnd].
func splitBlockAtSelectionImpl(blocks []protocol.DocBlock, blockID string, selStart, selEnd int, newID *string) (*BlocksWithFocus, bool) {
	nid := NextBlockID("b")
	if newID != nil && *newID != "" {
		nid = *newID
	}
	nextBlocks, focus := splitBlocksInList(blocks, blockID, selStart, selEnd, nid)
	if focus == nil {
		return nil, false
	}
	return &BlocksWithFocus{Blocks: nextBlocks, Focus: *focus}, true
}

func splitBlocksInList(blocks []protocol.DocBlock, blockID string, selStart, selEnd int, newID string) ([]protocol.DocBlock, *BlockFocus) {
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	var focus *BlockFocus
	for i := range blocks {
		b := &blocks[i]
		if focus == nil && b.ID == blockID {
			splittable := b.Kind.Type == protocol.BlockKindTypeProse ||
				b.Kind.Type == protocol.BlockKindTypeHeading ||
				b.Kind.Type == protocol.BlockKindTypeTodo ||
				b.Kind.Type == protocol.BlockKindTypeBulleted ||
				b.Kind.Type == protocol.BlockKindTypeNumbered
			if rawText, ok := textHolderText(b); splittable && ok {
				u16Len := utf16Len(rawText)
				s := min(selStart, selEnd)
				e := max(selStart, selEnd)
				if s < 0 {
					s = 0
				}
				if s > u16Len {
					s = u16Len
				}
				if e < 0 {
					e = 0
				}
				if e > u16Len {
					e = u16Len
				}
				sByte := UTF16ToByte(rawText, s)
				eByte := UTF16ToByte(rawText, e)
				before := rawText[:sByte]
				after := rawText[eByte:]

				if isListItem(b) && rawText == "" {
					var kids *[]protocol.DocBlock
					if b.Children != nil {
						cp := deepCloneDocBlocks(*b.Children)
						kids = &cp
					}
					out = append(out, protocol.DocBlock{
						ID:       b.ID,
						Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
						Children: kids,
					})
					focus = &BlockFocus{
						BlockID: b.ID,
						Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
					}
					continue
				}
				if b.Kind.Type == protocol.BlockKindTypeHeading && b.Kind.Heading != nil {
					level := b.Kind.Heading.Level
					if s == 0 && rawText != "" {
						out = append(out, protocol.DocBlock{
							ID:   b.ID,
							Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
						})
						moved := deepCloneDocBlock(*b)
						moved.ID = newID
						moved.Kind = protocol.BlockKind{
							Type:    protocol.BlockKindTypeHeading,
							Heading: &protocol.BlockHeading{Level: level, Text: after},
						}
						out = append(out, moved)
					} else {
						kept := deepCloneDocBlock(*b)
						kept.Kind = protocol.BlockKind{
							Type:    protocol.BlockKindTypeHeading,
							Heading: &protocol.BlockHeading{Level: level, Text: before},
						}
						out = append(out, kept)
						out = append(out, protocol.DocBlock{
							ID:   newID,
							Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: after}},
						})
					}
					focus = &BlockFocus{
						BlockID: newID,
						Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
					}
					continue
				}

				kept := deepCloneDocBlock(*b)
				setTextHolderText(&kept, before)
				out = append(out, kept)
				var nextKind protocol.BlockKind
				switch b.Kind.Type {
				case protocol.BlockKindTypeTodo:
					nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: after}}
				case protocol.BlockKindTypeBulleted:
					nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: after}}
				case protocol.BlockKindTypeNumbered:
					nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: after}}
				default:
					nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: after}}
				}
				out = append(out, protocol.DocBlock{
					ID:   newID,
					Kind: nextKind,
				})
				focus = &BlockFocus{
					BlockID: newID,
					Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
				}
				continue
			}
		}
		next := deepCloneDocBlock(*b)
		if focus == nil && next.Children != nil && len(*next.Children) > 0 {
			childOut, childFocus := splitBlocksInList(*next.Children, blockID, selStart, selEnd, newID)
			if childFocus != nil {
				focus = childFocus
				next.Children = &childOut
			}
		}
		out = append(out, next)
	}
	return out, focus
}

// MergeBlockBackward performs Backspace at the start of blockID following BackspaceAtStartRule.
func mergeBlockBackwardImpl(blocks []protocol.DocBlock, blockID string) (*BlocksWithFocus, bool) {
	nextBlocks, focus := mergeBackwardInList(blocks, blockID)
	if focus == nil {
		return nil, false
	}
	return &BlocksWithFocus{Blocks: nextBlocks, Focus: *focus}, true
}

func mergeBackwardInList(blocks []protocol.DocBlock, blockID string) ([]protocol.DocBlock, *BlockFocus) {
	idx := -1
	for i := range blocks {
		if blocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx >= 0 {
		return mergeBackwardAtIndex(blocks, idx)
	}

	var focus *BlockFocus
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		next := deepCloneDocBlock(blocks[i])
		if focus == nil && next.Children != nil && len(*next.Children) > 0 {
			childOut, childFocus := mergeBackwardInList(*next.Children, blockID)
			if childFocus != nil {
				focus = childFocus
				next.Children = &childOut
			}
		}
		out[i] = next
	}
	return out, focus
}

func mergeBackwardAtIndex(blocks []protocol.DocBlock, idx int) ([]protocol.DocBlock, *BlockFocus) {
	cur := &blocks[idx]
	var prev *protocol.DocBlock
	var prevTB *textBlock
	if idx > 0 {
		prev = &blocks[idx-1]
		tb := textBlockKind(prev)
		prevTB = &tb
	}
	curText, _ := textHolderText(cur)
	switch backspaceAtStartRule(textBlockKind(cur), prevTB, curText == "") {
	case backspaceBecomeParagraph:
		next := deepCloneDocBlocks(blocks)
		var kids *[]protocol.DocBlock
		if cur.Children != nil {
			cp := deepCloneDocBlocks(*cur.Children)
			kids = &cp
		}
		next[idx] = protocol.DocBlock{
			ID:       cur.ID,
			Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: curText}},
			Children: kids,
		}
		return next, &BlockFocus{
			BlockID: cur.ID,
			Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
		}
	case backspaceJoinPrevious:
		if prev == nil {
			break
		}
		prevText, ok := textHolderText(prev)
		if !ok {
			break
		}
		joinOffset := uint32(utf16Len(prevText))
		mergedPrev := deepCloneDocBlock(*prev)
		setTextHolderText(&mergedPrev, prevText+curText)
		if cur.Children != nil && len(*cur.Children) > 0 {
			var ch []protocol.DocBlock
			if mergedPrev.Children != nil {
				ch = append(ch, *mergedPrev.Children...)
			}
			ch = append(ch, deepCloneDocBlocks(*cur.Children)...)
			mergedPrev.Children = &ch
		}
		out := make([]protocol.DocBlock, 0, len(blocks)-1)
		out = append(out, deepCloneDocBlocks(blocks[:idx-1])...)
		out = append(out, mergedPrev)
		out = append(out, deepCloneDocBlocks(blocks[idx+1:])...)
		return out, &BlockFocus{
			BlockID: prev.ID,
			Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: joinOffset},
		}
	case backspaceRemoveEmpty:
		if prev == nil {
			break
		}
		out := make([]protocol.DocBlock, 0, len(blocks)-1)
		out = append(out, deepCloneDocBlocks(blocks[:idx])...)
		out = append(out, deepCloneDocBlocks(blocks[idx+1:])...)
		return out, &BlockFocus{
			BlockID: prev.ID,
			Caret:   &FocusCaret{Kind: FocusCaretEnd},
		}
	case backspaceNothing:
	}
	return deepCloneDocBlocks(blocks), nil
}

// ReplaceBlockWithMany replaces targetID with one or more blocks while preserving optional beforeText / afterText.
func replaceBlockWithMany(blocks []protocol.DocBlock, targetID string, inserted []protocol.DocBlock, beforeText, afterText string) replaceManyResult {
	if len(inserted) == 0 {
		id := targetID
		return replaceManyResult{
			Blocks:       deepCloneDocBlocks(blocks),
			FocusBlockID: &id,
		}
	}
	var focusBlockID *string
	list, _ := replaceManyWalk(blocks, targetID, inserted, beforeText, afterText, &focusBlockID)
	return replaceManyResult{Blocks: list, FocusBlockID: focusBlockID}
}

func replaceManyWalk(list []protocol.DocBlock, targetID string, inserted []protocol.DocBlock, beforeText, afterText string, focusBlockID **string) ([]protocol.DocBlock, bool) {
	out := make([]protocol.DocBlock, 0, len(list)+len(inserted))
	done := false
	for i := range list {
		b := &list[i]
		if !done && b.ID == targetID {
			rep := make([]protocol.DocBlock, 0, len(inserted)+2)
			if beforeText != "" {
				var kind protocol.BlockKind
				if b.Kind.Type == protocol.BlockKindTypeHeading && b.Kind.Heading != nil {
					kind = protocol.BlockKind{
						Type:    protocol.BlockKindTypeHeading,
						Heading: &protocol.BlockHeading{Level: b.Kind.Heading.Level, Text: beforeText},
					}
				} else {
					kind = protocol.BlockKind{
						Type:  protocol.BlockKindTypeProse,
						Prose: &protocol.BlockText{Text: beforeText},
					}
				}
				rep = append(rep, protocol.DocBlock{ID: b.ID, Kind: kind})
				rep = append(rep, deepCloneDocBlocks(inserted)...)
			} else {
				first := deepCloneDocBlock(inserted[0])
				first.ID = b.ID
				rep = append(rep, first)
				rep = append(rep, deepCloneDocBlocks(inserted[1:])...)
			}
			if afterText != "" {
				tailID := NextBlockID("b")
				rep = append(rep, protocol.DocBlock{
					ID:   tailID,
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: afterText}},
				})
				*focusBlockID = &tailID
			} else if len(rep) > 0 {
				lastID := rep[len(rep)-1].ID
				*focusBlockID = &lastID
			}
			out = append(out, rep...)
			done = true
			continue
		}
		next := deepCloneDocBlock(*b)
		if !done && next.Children != nil {
			childList, childDone := replaceManyWalk(*next.Children, targetID, inserted, beforeText, afterText, focusBlockID)
			if childDone {
				done = true
				next.Children = &childList
			}
		}
		out = append(out, next)
	}
	return out, done
}

// ExtractTocEntries extracts heading TOC entries up to maxLevel (clamped to 1..6).
func extractTocEntriesImpl(blocks []protocol.DocBlock, maxLevel uint8) []TocEntry {
	clamped := maxLevel
	if clamped < 1 {
		clamped = 1
	} else if clamped > 6 {
		clamped = 6
	}
	var out []TocEntry
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		if b.Kind.Type == protocol.BlockKindTypeHeading && b.Kind.Heading != nil && b.Kind.Heading.Level <= clamped {
			if trimmed := strings.TrimSpace(b.Kind.Heading.Text); trimmed != "" {
				out = append(out, TocEntry{
					BlockID: b.ID,
					Level:   b.Kind.Heading.Level,
					Text:    trimmed,
				})
			}
		}
	})
	return out
}

// ComputeDocStats computes block, word, and slide counts for a doc block tree.
func computeDocStats(blocks []protocol.DocBlock) docStats {
	var blockCount, wordCount, pageBreaks uint32
	wc := func(s string) uint32 {
		return uint32(len(strings.Fields(s)))
	}
	optWC := func(s *string) uint32 {
		if s == nil {
			return 0
		}
		return wc(*s)
	}
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		blockCount++
		switch b.Kind.Type {
		case protocol.BlockKindTypeProse:
			if b.Kind.Prose != nil {
				wordCount += wc(b.Kind.Prose.Text)
			}
		case protocol.BlockKindTypeHeading:
			if b.Kind.Heading != nil {
				wordCount += wc(b.Kind.Heading.Text)
			}
		case protocol.BlockKindTypeBulleted:
			if b.Kind.Bulleted != nil {
				wordCount += wc(b.Kind.Bulleted.Text)
			}
		case protocol.BlockKindTypeNumbered:
			if b.Kind.Numbered != nil {
				wordCount += wc(b.Kind.Numbered.Text)
			}
		case protocol.BlockKindTypeTodo:
			if b.Kind.Todo != nil {
				wordCount += wc(b.Kind.Todo.Text)
			}
		case protocol.BlockKindTypeQuote:
			if b.Kind.Quote != nil {
				wordCount += wc(b.Kind.Quote.Text) + optWC(b.Kind.Quote.Attribution)
			}
		case protocol.BlockKindTypeToggle:
			if b.Kind.Toggle != nil {
				wordCount += wc(b.Kind.Toggle.Title)
			}
		case protocol.BlockKindTypeCallout:
			if b.Kind.Callout != nil {
				wordCount += optWC(b.Kind.Callout.Title) + wc(b.Kind.Callout.Text)
			}
		case protocol.BlockKindTypeCode:
			if b.Kind.Code != nil {
				wordCount += wc(b.Kind.Code.Code)
			}
		case protocol.BlockKindTypeTable:
			if b.Kind.Table != nil {
				for _, h := range b.Kind.Table.Headers {
					wordCount += wc(h)
				}
				for _, row := range b.Kind.Table.Rows {
					for _, cell := range row {
						wordCount += wc(cell)
					}
				}
			}
		case protocol.BlockKindTypeBookmark:
			if b.Kind.Bookmark != nil {
				wordCount += optWC(b.Kind.Bookmark.Title) + optWC(b.Kind.Bookmark.Description)
			}
		case protocol.BlockKindTypeMath:
			if b.Kind.Math != nil {
				wordCount += wc(b.Kind.Math.Expression)
			}
		case protocol.BlockKindTypeSvgArtifact:
			if b.Kind.SvgArtifact != nil {
				wordCount += optWC(b.Kind.SvgArtifact.Title)
			}
		case protocol.BlockKindTypeMotionScene:
			if b.Kind.MotionScene != nil {
				wordCount += optWC(b.Kind.MotionScene.Title)
			}
		case protocol.BlockKindTypeWidget:
			if b.Kind.Widget != nil {
				wordCount += optWC(b.Kind.Widget.Title)
			}
		case protocol.BlockKindTypeEmbed:
			if b.Kind.Embed != nil {
				if b.Kind.Embed.Meta != nil {
					wordCount += optWC(b.Kind.Embed.Meta.Title) + optWC(b.Kind.Embed.Meta.Description)
				}
				wordCount += optWC(b.Kind.Embed.Caption)
			}
		case protocol.BlockKindTypePageBreak:
			pageBreaks++
		}
	})
	return docStats{
		BlockCount: blockCount,
		WordCount:  wordCount,
		SlideCount: pageBreaks + 1,
	}
}

// ComputeSlideIndices returns each PageBreak block ID with its 1-based slide index (starting at 2).
func computeSlideIndicesImpl(blocks []protocol.DocBlock) []SlideIndexEntry {
	var out []SlideIndexEntry
	var slide uint32 = 1
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		if b.Kind.Type == protocol.BlockKindTypePageBreak {
			slide++
			out = append(out, SlideIndexEntry{BlockID: b.ID, SlideIndex: slide})
		}
	})
	return out
}

// NeighborBlockID returns the pre-order previous (prev=true) or next (prev=false) block ID relative to currentID.
func neighborBlockIDImpl(blocks []protocol.DocBlock, currentID string, prev bool) (string, bool) {
	var flat []string
	visitBlocks(blocks, func(b *protocol.DocBlock) {
		flat = append(flat, b.ID)
	})
	idx := -1
	for i, id := range flat {
		if id == currentID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return "", false
	}
	if prev {
		if idx == 0 {
			return "", false
		}
		return flat[idx-1], true
	}
	if idx+1 >= len(flat) {
		return "", false
	}
	return flat[idx+1], true
}

// ExtractBlockText returns the primary textual representation of any DocBlock.
func extractBlockText(block *protocol.DocBlock) string {
	if block == nil {
		return ""
	}
	optStr := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			return block.Kind.Prose.Text
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			return block.Kind.Heading.Text
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			return block.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			return block.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			return block.Kind.Todo.Text
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			return block.Kind.Quote.Text
		}
	case protocol.BlockKindTypeCallout:
		if block.Kind.Callout != nil {
			return block.Kind.Callout.Text
		}
	case protocol.BlockKindTypeToggle:
		if block.Kind.Toggle != nil {
			return block.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeCode:
		if block.Kind.Code != nil {
			return block.Kind.Code.Code
		}
	case protocol.BlockKindTypeMath:
		if block.Kind.Math != nil {
			return block.Kind.Math.Expression
		}
	case protocol.BlockKindTypeSvgArtifact:
		if block.Kind.SvgArtifact != nil {
			return optStr(block.Kind.SvgArtifact.Title)
		}
	case protocol.BlockKindTypePageBreak:
		if block.Kind.PageBreak != nil {
			return optStr(block.Kind.PageBreak.Title)
		}
	case protocol.BlockKindTypeChart:
		if block.Kind.Chart != nil {
			return optStr(block.Kind.Chart.Title)
		}
	case protocol.BlockKindTypeCompare:
		if block.Kind.Compare != nil {
			return optStr(block.Kind.Compare.Title)
		}
	case protocol.BlockKindTypePreview:
		if block.Kind.Preview != nil {
			return optStr(block.Kind.Preview.Title)
		}
	case protocol.BlockKindTypeEmbed:
		if block.Kind.Embed != nil {
			if block.Kind.Embed.Meta != nil && block.Kind.Embed.Meta.Title != nil && *block.Kind.Embed.Meta.Title != "" {
				return *block.Kind.Embed.Meta.Title
			}
			return block.Kind.Embed.Url
		}
	case protocol.BlockKindTypeMotionScene:
		if block.Kind.MotionScene != nil {
			if block.Kind.MotionScene.Title != nil {
				return *block.Kind.MotionScene.Title
			}
			return block.Kind.MotionScene.Source
		}
	case protocol.BlockKindTypeWidget:
		if block.Kind.Widget != nil {
			if block.Kind.Widget.Title != nil {
				return *block.Kind.Widget.Title
			}
			return block.Kind.Widget.WidgetId
		}
	case protocol.BlockKindTypeDiagram:
		if block.Kind.Diagram != nil {
			return block.Kind.Diagram.Source
		}
	case protocol.BlockKindTypeBookmark:
		if block.Kind.Bookmark != nil {
			if block.Kind.Bookmark.Title != nil && *block.Kind.Bookmark.Title != "" {
				return *block.Kind.Bookmark.Title
			}
			return block.Kind.Bookmark.Url
		}
	case protocol.BlockKindTypeTable:
		if block.Kind.Table != nil {
			return strings.Join(block.Kind.Table.Headers, " | ")
		}
	case protocol.BlockKindTypeKpi:
		if block.Kind.Kpi != nil {
			parts := make([]string, len(block.Kind.Kpi.Items))
			for i, it := range block.Kind.Kpi.Items {
				parts[i] = fmt.Sprintf("%s: %s", it.Label, it.Value)
			}
			return strings.Join(parts, ", ")
		}
	case protocol.BlockKindTypeMedia:
		if block.Kind.Media != nil {
			return optStr(block.Kind.Media.Caption)
		}
	}
	return ""
}

// TurnBlockInto converts block into targetType (prose, heading, bulleted, numbered, todo, quote,
// toggle, callout, code, math, diagram). Returns (_, false) for types that should construct a fresh default block.
func turnBlockIntoImpl(block *protocol.DocBlock, targetType string, headingLevel *uint8) (protocol.DocBlock, bool) {
	if block == nil {
		return protocol.DocBlock{}, false
	}
	text := extractBlockText(block)
	var children *[]protocol.DocBlock
	if block.Children != nil && len(*block.Children) > 0 {
		cp := deepCloneDocBlocks(*block.Children)
		children = &cp
	}
	singleLine := func() string {
		return strings.ReplaceAll(text, "\n", " ")
	}
	id := block.ID

	var kind protocol.BlockKind
	switch targetType {
	case "prose":
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: text}}
	case "heading":
		var lvl uint8 = 1
		if headingLevel != nil {
			lvl = *headingLevel
		} else if block.Kind.Type == protocol.BlockKindTypeHeading && block.Kind.Heading != nil {
			lvl = block.Kind.Heading.Level
		}
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: lvl, Text: singleLine()}}
	case "bulleted":
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: singleLine()}}
	case "numbered":
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: singleLine()}}
	case "todo":
		checked := block.Kind.Type == protocol.BlockKindTypeTodo && block.Kind.Todo != nil && block.Kind.Todo.Checked
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: checked, Text: singleLine()}}
	case "quote":
		var attr *string
		if block.Kind.Type == protocol.BlockKindTypeQuote && block.Kind.Quote != nil {
			attr = cloneStringPtr(block.Kind.Quote.Attribution)
		}
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: text, Attribution: attr}}
	case "toggle":
		if block.Kind.Type == protocol.BlockKindTypeToggle {
			return deepCloneDocBlock(*block), true
		}
		lines := strings.Split(text, "\n")
		first := strings.TrimSuffix(lines[0], "\r")
		var rest []string
		for _, l := range lines[1:] {
			rest = append(rest, strings.TrimSuffix(l, "\r"))
		}
		body := strings.Join(rest, "\n")
		var mergedChildren []protocol.DocBlock
		if body != "" {
			mergedChildren = append(mergedChildren, protocol.DocBlock{
				ID:   NextBlockID("b"),
				Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: body}},
			})
		}
		if children != nil {
			mergedChildren = append(mergedChildren, *children...)
		}
		if mergedChildren == nil {
			mergedChildren = []protocol.DocBlock{}
		}
		collapsed := false
		if block.Collapsed != nil {
			collapsed = *block.Collapsed
		}
		return protocol.DocBlock{
			ID:        id,
			Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: first}},
			Collapsed: &collapsed,
			Children:  &mergedChildren,
		}, true
	case "callout":
		tone := protocol.CalloutToneInfo
		if block.Kind.Type == protocol.BlockKindTypeCallout && block.Kind.Callout != nil {
			tone = block.Kind.Callout.Tone
		}
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: tone, Text: text}}
	case "code":
		lang := "plaintext"
		if block.Kind.Type == protocol.BlockKindTypeCode && block.Kind.Code != nil && block.Kind.Code.Language != nil {
			lang = *block.Kind.Code.Language
		}
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: text}}
	case "math":
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeMath, Math: &protocol.BlockMath{Expression: text, Display: new(true)}}
	case "diagram":
		src := text
		if src == "" {
			src = "flowchart LR\n  A --> B"
		}
		kind = protocol.BlockKind{Type: protocol.BlockKindTypeDiagram, Diagram: &protocol.BlockDiagram{Source: src}}
	default:
		return protocol.DocBlock{}, false
	}

	return protocol.DocBlock{
		ID:       id,
		Kind:     kind,
		Children: children,
	}, true
}
