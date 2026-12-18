package note

import (
	"fmt"
	"strings"
	"sync/atomic"
	"unicode/utf16"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// SplitBlockAtSelection splits a text block at UTF-16 selection [selStart, selEnd].
func SplitBlockAtSelection(blocks []protocol.DocBlock, blockID string, selStart, selEnd int, newID *string) (*BlocksWithFocus, bool) {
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

				if IsListItem(b) && rawText == "" {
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
func MergeBlockBackward(blocks []protocol.DocBlock, blockID string) (*BlocksWithFocus, bool) {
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
		cur := &blocks[idx]
		var prev *protocol.DocBlock
		var prevTB *TextBlock
		if idx > 0 {
			prev = &blocks[idx-1]
			tb := textBlockKind(prev)
			prevTB = &tb
		}
		curText, _ := textHolderText(cur)
		switch BackspaceAtStartRule(textBlockKind(cur), prevTB, curText == "") {
		case BackspaceBecomeParagraph:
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
		case BackspaceJoinPrevious:
			if prev != nil {
				if prevText, ok := textHolderText(prev); ok {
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
				}
			}
		case BackspaceRemoveEmpty:
			if prev != nil {
				out := make([]protocol.DocBlock, 0, len(blocks)-1)
				out = append(out, deepCloneDocBlocks(blocks[:idx])...)
				out = append(out, deepCloneDocBlocks(blocks[idx+1:])...)
				return out, &BlockFocus{
					BlockID: prev.ID,
					Caret:   &FocusCaret{Kind: FocusCaretEnd},
				}
			}
		case BackspaceNothing:
		}
		return deepCloneDocBlocks(blocks), nil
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

// ReplaceBlockWithMany replaces targetID with one or more blocks while preserving optional beforeText / afterText.
func ReplaceBlockWithMany(blocks []protocol.DocBlock, targetID string, inserted []protocol.DocBlock, beforeText, afterText string) ReplaceManyResult {
	if len(inserted) == 0 {
		id := targetID
		return ReplaceManyResult{
			Blocks:       deepCloneDocBlocks(blocks),
			FocusBlockID: &id,
		}
	}
	var focusBlockID *string
	list, _ := replaceManyWalk(blocks, targetID, inserted, beforeText, afterText, &focusBlockID)
	return ReplaceManyResult{Blocks: list, FocusBlockID: focusBlockID}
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
func ExtractTocEntries(blocks []protocol.DocBlock, maxLevel uint8) []TocEntry {
	clamped := maxLevel
	if clamped < 1 {
		clamped = 1
	} else if clamped > 6 {
		clamped = 6
	}
	var out []TocEntry
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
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
func ComputeDocStats(blocks []protocol.DocBlock) DocStats {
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
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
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
	return DocStats{
		BlockCount: blockCount,
		WordCount:  wordCount,
		SlideCount: pageBreaks + 1,
	}
}

// ComputeSlideIndices returns each PageBreak block ID with its 1-based slide index (starting at 2).
func ComputeSlideIndices(blocks []protocol.DocBlock) []SlideIndexEntry {
	var out []SlideIndexEntry
	var slide uint32 = 1
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
		if b.Kind.Type == protocol.BlockKindTypePageBreak {
			slide++
			out = append(out, SlideIndexEntry{BlockID: b.ID, SlideIndex: slide})
		}
	})
	return out
}

// NeighborBlockID returns the pre-order previous (prev=true) or next (prev=false) block ID relative to currentID.
func NeighborBlockID(blocks []protocol.DocBlock, currentID string, prev bool) (string, bool) {
	var flat []string
	VisitBlocks(blocks, func(b *protocol.DocBlock) {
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
func ExtractBlockText(block *protocol.DocBlock) string {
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
func TurnBlockInto(block *protocol.DocBlock, targetType string, headingLevel *uint8) (protocol.DocBlock, bool) {
	if block == nil {
		return protocol.DocBlock{}, false
	}
	text := ExtractBlockText(block)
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

var nextBlockSeq atomic.Uint64

// NextBlockID generates a unique process-local block ID with the given prefix.
func NextBlockID(prefix string) string {
	n := nextBlockSeq.Add(1)
	return fmt.Sprintf("%s_%d", prefix, n)
}

// UTF16ToByte converts a UTF-16 code-unit offset (clamped to s) into a valid UTF-8 byte boundary.
func UTF16ToByte(s string, utf16Offset int) int {
	if utf16Offset <= 0 {
		return 0
	}
	acc := 0
	for byteIdx, r := range s {
		if acc >= utf16Offset {
			return byteIdx
		}
		acc += utf16.RuneLen(r)
	}
	return len(s)
}

// ByteToUTF16 converts a UTF-8 byte index in s into its UTF-16 code-unit offset.
func ByteToUTF16(s string, byteIdx int) int {
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(s) {
		byteIdx = len(s)
	}
	// Back up to rune boundary if byteIdx lands mid-rune.
	for byteIdx > 0 && byteIdx < len(s) && !utf8.RuneStart(s[byteIdx]) {
		byteIdx--
	}
	acc := 0
	for _, r := range s[:byteIdx] {
		acc += utf16.RuneLen(r)
	}
	return acc
}

// MakeColumn constructs a Column DocBlock with widthRatio 1.0 and either the provided children
// or a single empty Prose block.
func MakeColumn(id *string, children []protocol.DocBlock) protocol.DocBlock {
	var childBlocks []protocol.DocBlock
	if len(children) > 0 {
		childBlocks = deepCloneDocBlocks(children)
	} else {
		childBlocks = []protocol.DocBlock{{
			ID: NextBlockID("b"),
			Kind: protocol.BlockKind{
				Type:  protocol.BlockKindTypeProse,
				Prose: &protocol.BlockText{Text: ""},
			},
		}}
	}
	colID := NextBlockID("col")
	if id != nil && *id != "" {
		colID = *id
	}
	ratio := protocol.JsNumber(1.0)
	return protocol.DocBlock{
		ID: colID,
		Kind: protocol.BlockKind{
			Type:   protocol.BlockKindTypeColumn,
			Column: &protocol.BlockColumn{WidthRatio: &ratio},
		},
		Children: &childBlocks,
	}
}

// IsListItem reports whether block is a bulleted, numbered, or todo list item.
func IsListItem(block *protocol.DocBlock) bool {
	if block == nil {
		return false
	}
	return isListItemKind(block.Kind)
}

func canHoldIndentedChild(block *protocol.DocBlock) bool {
	if block == nil {
		return false
	}
	return block.Kind.Type != protocol.BlockKindTypeColumns && block.Kind.Type != protocol.BlockKindTypeColumn
}

func textBlockKind(block *protocol.DocBlock) TextBlock {
	if block == nil {
		return TextBlockOther
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		return TextBlockProse
	case protocol.BlockKindTypeHeading:
		return TextBlockHeading
	case protocol.BlockKindTypeTodo:
		return TextBlockTodo
	case protocol.BlockKindTypeQuote:
		return TextBlockQuote
	case protocol.BlockKindTypeBulleted:
		return TextBlockBulleted
	case protocol.BlockKindTypeNumbered:
		return TextBlockNumbered
	default:
		return TextBlockOther
	}
}

func textHolderText(block *protocol.DocBlock) (string, bool) {
	if block == nil {
		return "", false
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			return block.Kind.Prose.Text, true
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			return block.Kind.Heading.Text, true
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			return block.Kind.Todo.Text, true
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			return block.Kind.Quote.Text, true
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			return block.Kind.Bulleted.Text, true
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			return block.Kind.Numbered.Text, true
		}
	}
	return "", false
}

func setTextHolderText(block *protocol.DocBlock, newText string) {
	if block == nil {
		return
	}
	switch block.Kind.Type {
	case protocol.BlockKindTypeProse:
		if block.Kind.Prose != nil {
			block.Kind.Prose.Text = newText
		}
	case protocol.BlockKindTypeHeading:
		if block.Kind.Heading != nil {
			block.Kind.Heading.Text = newText
		}
	case protocol.BlockKindTypeTodo:
		if block.Kind.Todo != nil {
			block.Kind.Todo.Text = newText
		}
	case protocol.BlockKindTypeQuote:
		if block.Kind.Quote != nil {
			block.Kind.Quote.Text = newText
		}
	case protocol.BlockKindTypeBulleted:
		if block.Kind.Bulleted != nil {
			block.Kind.Bulleted.Text = newText
		}
	case protocol.BlockKindTypeNumbered:
		if block.Kind.Numbered != nil {
			block.Kind.Numbered.Text = newText
		}
	}
}

// CloneBlockWithFreshIDs deep-clones a block tree assigning fresh unique IDs to every node.
func CloneBlockWithFreshIDs(block protocol.DocBlock) protocol.DocBlock {
	cloned := deepCloneDocBlock(block)
	cloned.ID = NextBlockID("b")
	if block.Children != nil {
		kids := make([]protocol.DocBlock, len(*block.Children))
		for i, ch := range *block.Children {
			kids[i] = CloneBlockWithFreshIDs(ch)
		}
		cloned.Children = &kids
	}
	return cloned
}

// InsertBlockAfter inserts newBlock immediately after afterID (or appends at root if nil/not found).
func InsertBlockAfter(blocks []protocol.DocBlock, afterID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	if afterID == nil {
		out := deepCloneDocBlocks(blocks)
		return append(out, deepCloneDocBlock(newBlock))
	}
	out, inserted := insertBlockAfterRec(blocks, *afterID, newBlock)
	if !inserted {
		out = append(out, deepCloneDocBlock(newBlock))
	}
	return out
}

func insertBlockAfterRec(blocks []protocol.DocBlock, afterID string, newBlock protocol.DocBlock) ([]protocol.DocBlock, bool) {
	inserted := false
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for _, b := range blocks {
		next := deepCloneDocBlock(b)
		if !inserted && b.Children != nil && len(*b.Children) > 0 {
			childOut, childInserted := insertBlockAfterRec(*b.Children, afterID, newBlock)
			if childInserted {
				inserted = true
				next.Children = &childOut
			}
		}
		out = append(out, next)
		if !inserted && b.ID == afterID {
			out = append(out, deepCloneDocBlock(newBlock))
			inserted = true
		}
	}
	return out, inserted
}

// InsertBlockBefore inserts newBlock immediately before beforeID (or prepends at root if nil/not found).
func InsertBlockBefore(blocks []protocol.DocBlock, beforeID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	if beforeID == nil {
		out := make([]protocol.DocBlock, 0, len(blocks)+1)
		out = append(out, deepCloneDocBlock(newBlock))
		out = append(out, deepCloneDocBlocks(blocks)...)
		return out
	}
	out, inserted := insertBlockBeforeRec(blocks, *beforeID, newBlock)
	if inserted {
		return out
	}
	prefixed := make([]protocol.DocBlock, 0, len(out)+1)
	prefixed = append(prefixed, deepCloneDocBlock(newBlock))
	prefixed = append(prefixed, out...)
	return prefixed
}

func insertBlockBeforeRec(blocks []protocol.DocBlock, beforeID string, newBlock protocol.DocBlock) ([]protocol.DocBlock, bool) {
	inserted := false
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for _, b := range blocks {
		if !inserted && b.ID == beforeID {
			out = append(out, deepCloneDocBlock(newBlock))
			inserted = true
		}
		next := deepCloneDocBlock(b)
		if !inserted && b.Children != nil && len(*b.Children) > 0 {
			childOut, childInserted := insertBlockBeforeRec(*b.Children, beforeID, newBlock)
			if childInserted {
				inserted = true
				next.Children = &childOut
			}
		}
		out = append(out, next)
	}
	return out, inserted
}

// FindBlock searches a block tree by ID and returns a pointer to the matching DocBlock.
func FindBlock(blocks []protocol.DocBlock, id string) *protocol.DocBlock {
	for i := range blocks {
		if blocks[i].ID == id {
			return &blocks[i]
		}
		if blocks[i].Children != nil {
			if found := FindBlock(*blocks[i].Children, id); found != nil {
				return found
			}
		}
	}
	return nil
}

// FindParent searches a block tree for id and returns its immediate parent block (or nil at root / not found).
func FindParent(blocks []protocol.DocBlock, id string, parent *protocol.DocBlock) *protocol.DocBlock {
	for i := range blocks {
		if blocks[i].ID == id {
			return parent
		}
		if blocks[i].Children != nil {
			if found := FindParent(*blocks[i].Children, id, &blocks[i]); found != nil {
				return found
			}
		}
	}
	return nil
}

// ReplaceBlockByID replaces the block matching id via updater across the tree.
func ReplaceBlockByID(blocks []protocol.DocBlock, id string, updater func(*protocol.DocBlock) protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		if blocks[i].ID == id {
			out[i] = updater(&blocks[i])
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := ReplaceBlockByID(*next.Children, id, updater)
			next.Children = &kids
		}
		out[i] = next
	}
	return out
}

// DeleteBlockByID removes the block matching id from the tree.
func DeleteBlockByID(blocks []protocol.DocBlock, id string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		if blocks[i].ID == id {
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := DeleteBlockByID(*next.Children, id)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// MoveBlockByID swaps the block matching id one position up or down within its sibling list.
func MoveBlockByID(blocks []protocol.DocBlock, id string, up bool) []protocol.DocBlock {
	for idx := range blocks {
		if blocks[idx].ID == id {
			var target int
			if up {
				if idx == 0 {
					return deepCloneDocBlocks(blocks)
				}
				target = idx - 1
			} else {
				if idx+1 >= len(blocks) {
					return deepCloneDocBlocks(blocks)
				}
				target = idx + 1
			}
			next := deepCloneDocBlocks(blocks)
			next[idx], next[target] = next[target], next[idx]
			return next
		}
	}
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := MoveBlockByID(*next.Children, id, up)
			next.Children = &kids
		}
		out[i] = next
	}
	return out
}

// DuplicateBlockByID inserts a deep clone (with fresh IDs) immediately after the block matching id.
func DuplicateBlockByID(blocks []protocol.DocBlock, id string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks)+1)
	for i := range blocks {
		if blocks[i].ID == id {
			out = append(out, deepCloneDocBlock(blocks[i]))
			out = append(out, CloneBlockWithFreshIDs(blocks[i]))
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if next.Children != nil {
			kids := DuplicateBlockByID(*next.Children, id)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// FindAndRemoveBlock removes targetID from the tree and returns both the remaining tree and the removed block.
func FindAndRemoveBlock(blocks []protocol.DocBlock, targetID string) FindRemoved {
	var removed *protocol.DocBlock
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		if blocks[i].ID == targetID {
			cp := deepCloneDocBlock(blocks[i])
			removed = &cp
			continue
		}
		next := deepCloneDocBlock(blocks[i])
		if removed == nil && next.Children != nil {
			childRes := FindAndRemoveBlock(*next.Children, targetID)
			if childRes.Removed != nil {
				removed = childRes.Removed
				kids := childRes.Blocks
				next.Children = &kids
			}
		}
		out = append(out, next)
	}
	return FindRemoved{Blocks: out, Removed: removed}
}

// PruneEmptyColumnsContainers removes any Columns container whose Column children are all empty.
func PruneEmptyColumnsContainers(blocks []protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.Kind.Type == protocol.BlockKindTypeColumns {
			allEmpty := true
			if b.Children != nil {
				for _, c := range *b.Children {
					if c.Kind.Type == protocol.BlockKindTypeColumn {
						if c.Children != nil && len(*c.Children) > 0 {
							allEmpty = false
							break
						}
					}
				}
			}
			if allEmpty {
				continue
			}
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := PruneEmptyColumnsContainers(*next.Children)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// IndentBlock (Tab): id becomes the last child of the sibling right before it (expanding it if folded).
func IndentBlock(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	parent := FindParent(blocks, id, nil)
	siblings := blocks
	if parent != nil && parent.Children != nil {
		siblings = *parent.Children
	}
	idx := -1
	for i := range siblings {
		if siblings[i].ID == id {
			idx = i
			break
		}
	}
	if idx <= 0 {
		return nil, false
	}
	prev := &siblings[idx-1]
	moved := deepCloneDocBlock(siblings[idx])
	if moved.Kind.Type == protocol.BlockKindTypeColumn || !canHoldIndentedChild(prev) {
		return nil, false
	}
	prevID := prev.ID
	without := DeleteBlockByID(blocks, id)
	updated := ReplaceBlockByID(without, prevID, func(p *protocol.DocBlock) protocol.DocBlock {
		next := deepCloneDocBlock(*p)
		next.Collapsed = nil
		var ch []protocol.DocBlock
		if next.Children != nil {
			ch = append(ch, *next.Children...)
		}
		ch = append(ch, deepCloneDocBlock(moved))
		next.Children = &ch
		return next
	})
	return updated, true
}

// OutdentBlock (Shift-Tab): id leaves its parent and lands immediately after it.
func OutdentBlock(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	parent := FindParent(blocks, id, nil)
	if parent == nil {
		return nil, false
	}
	if parent.Kind.Type == protocol.BlockKindTypeColumn || parent.Kind.Type == protocol.BlockKindTypeColumns {
		return nil, false
	}
	parentID := parent.ID
	found := FindBlock(blocks, id)
	if found == nil {
		return nil, false
	}
	moved := deepCloneDocBlock(*found)
	without := DeleteBlockByID(blocks, id)
	return InsertBlockAfter(without, &parentID, moved), true
}

// SplitListItem handles Enter in a list item (bulleted, numbered, todo).
func SplitListItem(blocks []protocol.DocBlock, id, beforeText, afterText string, newID *string) (*BlocksWithFocus, bool) {
	found := FindBlock(blocks, id)
	if found == nil || !IsListItem(found) {
		return nil, false
	}
	item := deepCloneDocBlock(*found)
	parent := FindParent(blocks, id, nil)
	action := ListItemEnter(beforeText == "" && afterText == "", parent != nil && IsListItem(parent))
	if action == ListEnterOutdent {
		if outdented, ok := OutdentBlock(blocks, id); ok {
			return &BlocksWithFocus{
				Blocks: outdented,
				Focus: BlockFocus{
					BlockID: id,
					Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
				},
			}, true
		}
	}
	if action != ListEnterSplit {
		prose := protocol.DocBlock{
			ID:       id,
			Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
			Children: item.Children,
		}
		return &BlocksWithFocus{
			Blocks: ReplaceBlockByID(blocks, id, func(_ *protocol.DocBlock) protocol.DocBlock {
				return deepCloneDocBlock(prose)
			}),
			Focus: BlockFocus{
				BlockID: id,
				Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
			},
		}, true
	}
	kept := ReplaceBlockByID(blocks, id, func(b *protocol.DocBlock) protocol.DocBlock {
		updated := deepCloneDocBlock(*b)
		if IsListItem(&updated) {
			setTextHolderText(&updated, beforeText)
		}
		return updated
	})
	nextID := NextBlockID("b")
	if newID != nil && *newID != "" {
		nextID = *newID
	}
	var nextKind protocol.BlockKind
	switch item.Kind.Type {
	case protocol.BlockKindTypeTodo:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: afterText}}
	case protocol.BlockKindTypeNumbered:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: afterText}}
	default:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: afterText}}
	}
	next := protocol.DocBlock{
		ID:   nextID,
		Kind: nextKind,
	}
	return &BlocksWithFocus{
		Blocks: InsertBlockAfter(kept, &id, next),
		Focus: BlockFocus{
			BlockID: nextID,
			Caret:   &FocusCaret{Kind: FocusCaretOffset, Offset: 0},
		},
	}, true
}

// TextBlock classifies the text blocks that Enter and Backspace edit rules act on.
type TextBlock string

const (
	TextBlockProse    TextBlock = "prose"
	TextBlockHeading  TextBlock = "heading"
	TextBlockTodo     TextBlock = "todo"
	TextBlockQuote    TextBlock = "quote"
	TextBlockBulleted TextBlock = "bulleted"
	TextBlockNumbered TextBlock = "numbered"
	TextBlockOther    TextBlock = "other"
)

// AllTextBlocks lists every TextBlock variant in canonical order.
var AllTextBlocks = []TextBlock{
	TextBlockProse,
	TextBlockHeading,
	TextBlockTodo,
	TextBlockQuote,
	TextBlockBulleted,
	TextBlockNumbered,
	TextBlockOther,
}

func (b TextBlock) holdsText() bool {
	return b != TextBlockOther
}

// ListEnter describes what pressing Enter inside a list item does.
type ListEnter string

const (
	ListEnterSplit     ListEnter = "split"
	ListEnterOutdent   ListEnter = "outdent"
	ListEnterLeaveList ListEnter = "leaveList"
)

// ListItemEnter returns the action for Enter in a list item whose text before
// and after the caret is empty (both sides blank) or non-empty.
func ListItemEnter(empty bool, nestedInListItem bool) ListEnter {
	if !empty {
		return ListEnterSplit
	}
	if nestedInListItem {
		return ListEnterOutdent
	}
	return ListEnterLeaveList
}

// BackspaceAtStart describes what pressing Backspace at the start of a block does.
type BackspaceAtStart string

const (
	BackspaceBecomeParagraph BackspaceAtStart = "becomeParagraph"
	BackspaceJoinPrevious    BackspaceAtStart = "joinPrevious"
	BackspaceRemoveEmpty     BackspaceAtStart = "removeEmpty"
	BackspaceNothing         BackspaceAtStart = "nothing"
)

// BackspaceAtStartRule computes the Backspace action at the start of block,
// given its optional previous sibling and whether block is empty.
func BackspaceAtStartRule(block TextBlock, previous *TextBlock, empty bool) BackspaceAtStart {
	if block == TextBlockOther {
		return BackspaceNothing
	}
	if block == TextBlockProse {
		if previous == nil {
			return BackspaceNothing
		}
		if previous.holdsText() {
			return BackspaceJoinPrevious
		}
		if empty {
			return BackspaceRemoveEmpty
		}
		return BackspaceNothing
	}
	return BackspaceBecomeParagraph
}
