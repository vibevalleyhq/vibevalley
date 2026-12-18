package note

import (
	"bytes"
	"encoding/json"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// FocusCaretKind classifies where the caret lands after a split/merge edit.
type FocusCaretKind string

const (
	FocusCaretStart  FocusCaretKind = "start"
	FocusCaretEnd    FocusCaretKind = "end"
	FocusCaretOffset FocusCaretKind = "offset"
)

// FocusCaret is the caret position target returned by block split/merge mutations.
type FocusCaret struct {
	Kind   FocusCaretKind
	Offset uint32
}

// BlockFocus identifies which block and caret position to focus after a tree edit.
type BlockFocus struct {
	BlockID string
	Caret   *FocusCaret
}

// BlocksWithFocus is the result of a tree mutation that produces both updated blocks and a focus target.
type BlocksWithFocus struct {
	Blocks []protocol.DocBlock
	Focus  BlockFocus
}

// FindRemoved is the result of FindAndRemoveBlock.
type FindRemoved struct {
	Blocks  []protocol.DocBlock
	Removed *protocol.DocBlock
}

// TocEntry is one Table-of-Contents entry extracted from doc headings.
type TocEntry struct {
	BlockID string
	Level   uint8
	Text    string
}

// DocStats holds aggregate block/word/slide counts for a doc.
type DocStats struct {
	BlockCount uint32
	WordCount  uint32
	SlideCount uint32
}

// SlashTrigger is the result of DetectSlashTrigger (UTF-16 TriggerIndex).
type SlashTrigger struct {
	Query        string
	TriggerIndex uint32
}

// ReplaceManyResult is the result of ReplaceBlockWithMany.
type ReplaceManyResult struct {
	Blocks       []protocol.DocBlock
	FocusBlockID *string
}

// SlideIndexEntry maps a PageBreak block ID to its 1-based slide index.
type SlideIndexEntry struct {
	BlockID    string
	SlideIndex uint32
}

// BlockDropTargetKind classifies drag-drop placement for a dragged doc block.
type BlockDropTargetKind string

const (
	BlockDropTargetBefore      BlockDropTargetKind = "before"
	BlockDropTargetAfter       BlockDropTargetKind = "after"
	BlockDropTargetColumnLeft  BlockDropTargetKind = "columnLeft"
	BlockDropTargetColumnRight BlockDropTargetKind = "columnRight"
	BlockDropTargetIntoColumn  BlockDropTargetKind = "intoColumn"
)

// BlockDropTarget is a drag-drop destination for a dragged doc block.
type BlockDropTarget struct {
	Kind     BlockDropTargetKind
	TargetID string
}

// TableCellNavTarget is the next focused cell computed for table keyboard navigation.
type TableCellNavTarget struct {
	Row    int32
	Col    int32
	AddRow bool
}

// InputRuleResult holds the result of MatchMarkdownInputRule.
// Either Block is non-nil (standard block replacement) or SpecialDefaultType is non-empty
// ("svgArtifact", "motionScene", "embed") when the caller should construct a default rich block.
type InputRuleResult struct {
	Block              *protocol.DocBlock
	SpecialDefaultType string
}

// ---------------------------------------------------------------------------
// Deep cloning helpers for protocol.DocBlock (all 30 BlockKind variants)
// ---------------------------------------------------------------------------

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneBoolPtr(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneUint8Ptr(p *uint8) *uint8 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneUint32Ptr(p *uint32) *uint32 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneInt64Ptr(p *int64) *int64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneJsNumberPtr(p *protocol.JsNumber) *protocol.JsNumber {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneMediaAnnotationsPtr(p *[]protocol.MediaAnnotation) *[]protocol.MediaAnnotation {
	if p == nil {
		return nil
	}
	out := make([]protocol.MediaAnnotation, len(*p))
	for i, a := range *p {
		cp := a
		if a.Kind != nil {
			k := *a.Kind
			cp.Kind = &k
		}
		if a.To != nil {
			pt := *a.To
			cp.To = &pt
		}
		if a.Side != nil {
			s := *a.Side
			cp.Side = &s
		}
		cp.Body = cloneStringPtr(a.Body)
		if a.IssueId != nil {
			id := *a.IssueId
			cp.IssueId = &id
		}
		cp.BaseRowId = cloneStringPtr(a.BaseRowId)
		cp.Author = cloneStringPtr(a.Author)
		cp.CreatedAt = cloneInt64Ptr(a.CreatedAt)
		cp.UpdatedAt = cloneInt64Ptr(a.UpdatedAt)
		out[i] = cp
	}
	return &out
}

func deepCloneBlockKind(k protocol.BlockKind) protocol.BlockKind {
	out := protocol.BlockKind{Type: k.Type}
	switch k.Type {
	case protocol.BlockKindTypeProse:
		if k.Prose != nil {
			cp := *k.Prose
			out.Prose = &cp
		}
	case protocol.BlockKindTypeHeading:
		if k.Heading != nil {
			cp := *k.Heading
			out.Heading = &cp
		}
	case protocol.BlockKindTypeBulleted:
		if k.Bulleted != nil {
			cp := *k.Bulleted
			out.Bulleted = &cp
		}
	case protocol.BlockKindTypeNumbered:
		if k.Numbered != nil {
			cp := *k.Numbered
			out.Numbered = &cp
		}
	case protocol.BlockKindTypeTodo:
		if k.Todo != nil {
			cp := *k.Todo
			out.Todo = &cp
		}
	case protocol.BlockKindTypeCallout:
		if k.Callout != nil {
			cp := *k.Callout
			cp.Title = cloneStringPtr(k.Callout.Title)
			out.Callout = &cp
		}
	case protocol.BlockKindTypeCode:
		if k.Code != nil {
			cp := *k.Code
			cp.Language = cloneStringPtr(k.Code.Language)
			out.Code = &cp
		}
	case protocol.BlockKindTypeKpi:
		if k.Kpi != nil {
			items := make([]protocol.DocKpiItem, len(k.Kpi.Items))
			for i, it := range k.Kpi.Items {
				cp := it
				cp.Delta = cloneStringPtr(it.Delta)
				if it.Tone != nil {
					t := *it.Tone
					cp.Tone = &t
				}
				items[i] = cp
			}
			out.Kpi = &protocol.BlockKpi{Items: items}
		}
	case protocol.BlockKindTypeChart:
		if k.Chart != nil {
			labels := append([]string(nil), k.Chart.Labels...)
			series := make([]protocol.DocChartSeries, len(k.Chart.Series))
			for i, s := range k.Chart.Series {
				series[i] = protocol.DocChartSeries{
					Name: s.Name,
					Data: append([]protocol.JsNumber(nil), s.Data...),
				}
			}
			out.Chart = &protocol.BlockChart{
				Title:  cloneStringPtr(k.Chart.Title),
				Kind:   k.Chart.Kind,
				Labels: labels,
				Series: series,
			}
		}
	case protocol.BlockKindTypeDiagram:
		if k.Diagram != nil {
			out.Diagram = &protocol.BlockDiagram{
				Title:  cloneStringPtr(k.Diagram.Title),
				Source: k.Diagram.Source,
			}
		}
	case protocol.BlockKindTypeCompare:
		if k.Compare != nil {
			out.Compare = &protocol.BlockCompare{
				Title:       cloneStringPtr(k.Compare.Title),
				BeforeLabel: k.Compare.BeforeLabel,
				AfterLabel:  k.Compare.AfterLabel,
				BeforeAsset: k.Compare.BeforeAsset,
				AfterAsset:  k.Compare.AfterAsset,
				Annotations: cloneMediaAnnotationsPtr(k.Compare.Annotations),
			}
		}
	case protocol.BlockKindTypeMedia:
		if k.Media != nil {
			out.Media = &protocol.BlockMedia{
				MediaKind:   k.Media.MediaKind,
				Src:         k.Media.Src,
				Caption:     cloneStringPtr(k.Media.Caption),
				Annotations: cloneMediaAnnotationsPtr(k.Media.Annotations),
			}
		}
	case protocol.BlockKindTypePreview:
		if k.Preview != nil {
			out.Preview = &protocol.BlockPreview{
				Entry:  k.Preview.Entry,
				Height: cloneUint32Ptr(k.Preview.Height),
				Title:  cloneStringPtr(k.Preview.Title),
			}
		}
	case protocol.BlockKindTypeBaseEmbed:
		if k.BaseEmbed != nil {
			out.BaseEmbed = &protocol.BlockBaseEmbed{
				NoteId:  k.BaseEmbed.NoteId,
				SheetId: cloneStringPtr(k.BaseEmbed.SheetId),
				ViewId:  cloneStringPtr(k.BaseEmbed.ViewId),
			}
		}
	case protocol.BlockKindTypeIssueCard:
		if k.IssueCard != nil {
			cp := *k.IssueCard
			out.IssueCard = &cp
		}
	case protocol.BlockKindTypeIssueList:
		if k.IssueList != nil {
			var st *protocol.IssueStatus
			if k.IssueList.Status != nil {
				v := *k.IssueList.Status
				st = &v
			}
			out.IssueList = &protocol.BlockIssueList{
				Repo:   cloneStringPtr(k.IssueList.Repo),
				Status: st,
				Tag:    cloneStringPtr(k.IssueList.Tag),
				Limit:  cloneUint32Ptr(k.IssueList.Limit),
			}
		}
	case protocol.BlockKindTypeColumns, protocol.BlockKindTypeDivider:
		// No payload.
	case protocol.BlockKindTypeColumn:
		if k.Column != nil {
			out.Column = &protocol.BlockColumn{
				WidthRatio: cloneJsNumberPtr(k.Column.WidthRatio),
			}
		}
	case protocol.BlockKindTypePageBreak:
		if k.PageBreak != nil {
			out.PageBreak = &protocol.BlockPageBreak{
				Title:        cloneStringPtr(k.PageBreak.Title),
				SpeakerNotes: cloneStringPtr(k.PageBreak.SpeakerNotes),
			}
		}
	case protocol.BlockKindTypeQuote:
		if k.Quote != nil {
			out.Quote = &protocol.BlockQuote{
				Text:        k.Quote.Text,
				Attribution: cloneStringPtr(k.Quote.Attribution),
			}
		}
	case protocol.BlockKindTypeToggle:
		if k.Toggle != nil {
			cp := *k.Toggle
			out.Toggle = &cp
		}
	case protocol.BlockKindTypeTable:
		if k.Table != nil {
			rows := make([][]string, len(k.Table.Rows))
			for i, r := range k.Table.Rows {
				rows[i] = append([]string(nil), r...)
			}
			var aligns *[]protocol.ColumnAlign
			if k.Table.Alignments != nil {
				cp := append([]protocol.ColumnAlign(nil), (*k.Table.Alignments)...)
				aligns = &cp
			}
			var widths *[]uint32
			if k.Table.ColumnWidths != nil {
				cp := append([]uint32(nil), (*k.Table.ColumnWidths)...)
				widths = &cp
			}
			var heights *[]uint32
			if k.Table.RowHeights != nil {
				cp := append([]uint32(nil), (*k.Table.RowHeights)...)
				heights = &cp
			}
			out.Table = &protocol.BlockTable{
				Headers:      append([]string(nil), k.Table.Headers...),
				Rows:         rows,
				Alignments:   aligns,
				ColumnWidths: widths,
				RowHeights:   heights,
			}
		}
	case protocol.BlockKindTypeBookmark:
		if k.Bookmark != nil {
			out.Bookmark = &protocol.BlockBookmark{
				Url:         k.Bookmark.Url,
				Title:       cloneStringPtr(k.Bookmark.Title),
				Description: cloneStringPtr(k.Bookmark.Description),
			}
		}
	case protocol.BlockKindTypeToc:
		if k.Toc != nil {
			out.Toc = &protocol.BlockToc{
				MaxLevel: cloneUint8Ptr(k.Toc.MaxLevel),
			}
		}
	case protocol.BlockKindTypeMath:
		if k.Math != nil {
			out.Math = &protocol.BlockMath{
				Expression: k.Math.Expression,
				Display:    cloneBoolPtr(k.Math.Display),
			}
		}
	case protocol.BlockKindTypeSvgArtifact:
		if k.SvgArtifact != nil {
			var steps *[]protocol.SvgArtifactStep
			if k.SvgArtifact.Steps != nil {
				cp := make([]protocol.SvgArtifactStep, len(*k.SvgArtifact.Steps))
				for i, st := range *k.SvgArtifact.Steps {
					var focus *[]string
					if st.FocusNodes != nil {
						fn := append([]string(nil), (*st.FocusNodes)...)
						focus = &fn
					}
					cp[i] = protocol.SvgArtifactStep{
						Step:       st.Step,
						Title:      st.Title,
						Summary:    cloneStringPtr(st.Summary),
						FocusNodes: focus,
					}
				}
				steps = &cp
			}
			var anns *[]protocol.SvgNodeAnnotation
			if k.SvgArtifact.Annotations != nil {
				cp := make([]protocol.SvgNodeAnnotation, len(*k.SvgArtifact.Annotations))
				for i, a := range *k.SvgArtifact.Annotations {
					cp[i] = protocol.SvgNodeAnnotation{
						NodeId:         a.NodeId,
						Title:          a.Title,
						Detail:         a.Detail,
						Badge:          cloneStringPtr(a.Badge),
						Link:           cloneStringPtr(a.Link),
						StatePatchJson: cloneStringPtr(a.StatePatchJson),
					}
				}
				anns = &cp
			}
			out.SvgArtifact = &protocol.BlockSvgArtifact{
				Title:       cloneStringPtr(k.SvgArtifact.Title),
				SvgMarkup:   k.SvgArtifact.SvgMarkup,
				Steps:       steps,
				Annotations: anns,
				WidgetSpec:  cloneStringPtr(k.SvgArtifact.WidgetSpec),
			}
		}
	case protocol.BlockKindTypeEmbed:
		if k.Embed != nil {
			var mode *protocol.EmbedDisplayMode
			if k.Embed.Mode != nil {
				v := *k.Embed.Mode
				mode = &v
			}
			var meta *protocol.EmbedMeta
			if k.Embed.Meta != nil {
				m := k.Embed.Meta
				meta = &protocol.EmbedMeta{
					Provider:     m.Provider,
					CanonicalUrl: m.CanonicalUrl,
					EmbedUrl:     cloneStringPtr(m.EmbedUrl),
					Title:        cloneStringPtr(m.Title),
					Description:  cloneStringPtr(m.Description),
					AuthorName:   cloneStringPtr(m.AuthorName),
					AuthorHandle: cloneStringPtr(m.AuthorHandle),
					AvatarUrl:    cloneStringPtr(m.AvatarUrl),
					SiteName:     cloneStringPtr(m.SiteName),
					ThumbnailUrl: cloneStringPtr(m.ThumbnailUrl),
					FaviconUrl:   cloneStringPtr(m.FaviconUrl),
					PublishedAt:  cloneStringPtr(m.PublishedAt),
					DurationSecs: cloneUint32Ptr(m.DurationSecs),
					StartSecs:    cloneUint32Ptr(m.StartSecs),
					PageNum:      cloneUint32Ptr(m.PageNum),
					Bvid:         cloneStringPtr(m.Bvid),
					StatsLabel:   cloneStringPtr(m.StatsLabel),
				}
			}
			out.Embed = &protocol.BlockEmbed{
				Url:     k.Embed.Url,
				Mode:    mode,
				Meta:    meta,
				Caption: cloneStringPtr(k.Embed.Caption),
			}
		}
	case protocol.BlockKindTypeMotionScene:
		if k.MotionScene != nil {
			out.MotionScene = &protocol.BlockMotionScene{
				Title:          cloneStringPtr(k.MotionScene.Title),
				Source:         k.MotionScene.Source,
				DurationSecs:   cloneJsNumberPtr(k.MotionScene.DurationSecs),
				PosterTimeSecs: cloneJsNumberPtr(k.MotionScene.PosterTimeSecs),
				Height:         cloneUint32Ptr(k.MotionScene.Height),
				Autoplay:       cloneBoolPtr(k.MotionScene.Autoplay),
				LoopPlayback:   cloneBoolPtr(k.MotionScene.LoopPlayback),
			}
		}
	case protocol.BlockKindTypeWidget:
		if k.Widget != nil {
			var props *map[string]json.RawMessage
			if k.Widget.Props != nil {
				m := make(map[string]json.RawMessage, len(*k.Widget.Props))
				for pk, pv := range *k.Widget.Props {
					m[pk] = append(json.RawMessage(nil), pv...)
				}
				props = &m
			}
			out.Widget = &protocol.BlockWidget{
				WidgetId: k.Widget.WidgetId,
				Title:    cloneStringPtr(k.Widget.Title),
				Source:   cloneStringPtr(k.Widget.Source),
				Props:    props,
				StateKey: cloneStringPtr(k.Widget.StateKey),
				Height:   cloneUint32Ptr(k.Widget.Height),
			}
		}
	}
	return out
}

func deepCloneDocBlock(b protocol.DocBlock) protocol.DocBlock {
	cp := protocol.DocBlock{
		ID:        b.ID,
		Kind:      deepCloneBlockKind(b.Kind),
		Collapsed: cloneBoolPtr(b.Collapsed),
	}
	if b.Children != nil {
		kids := deepCloneDocBlocks(*b.Children)
		cp.Children = &kids
	}
	return cp
}

func deepCloneDocBlocks(blocks []protocol.DocBlock) []protocol.DocBlock {
	out := make([]protocol.DocBlock, len(blocks))
	for i := range blocks {
		out[i] = deepCloneDocBlock(blocks[i])
	}
	return out
}

type indexedBlockLoc struct {
	block        *protocol.DocBlock
	parentID     *string
	afterBlockID *string
}

func indexBlocksForDiff(blocks []protocol.DocBlock) (map[string]indexedBlockLoc, []string) {
	m := make(map[string]indexedBlockLoc, len(blocks))
	var order []string
	var walk func(list []protocol.DocBlock, parentID *string)
	walk = func(list []protocol.DocBlock, parentID *string) {
		var prevID *string
		for i := range list {
			b := &list[i]
			m[b.ID] = indexedBlockLoc{
				block:        b,
				parentID:     cloneStringPtr(parentID),
				afterBlockID: cloneStringPtr(prevID),
			}
			order = append(order, b.ID)
			id := b.ID
			prevID = &id
			if b.Children != nil {
				walk(*b.Children, &id)
			}
		}
	}
	walk(blocks, nil)
	return m, order
}

func stripChildrenForCompare(block protocol.DocBlock) protocol.DocBlock {
	cp := deepCloneDocBlock(block)
	cp.Children = nil
	return cp
}

// WithPrimaryText returns a detached copy, preserving children and block metadata.
func WithPrimaryText(block protocol.DocBlock, text string) protocol.DocBlock {
	cp := deepCloneDocBlock(block)
	if slot := cp.Kind.PrimaryTextPtr(); slot != nil {
		*slot = text
	}
	return cp
}

func docBlocksEqualJSON(a, b protocol.DocBlock) bool {
	ab, errA := json.Marshal(a)
	bb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return bytes.Equal(ab, bb)
}

func optStringEqual(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func computeUnicodeTextDiff(blockID, prevText, nextText string) *protocol.DocMutationOp {
	if prevText == nextText {
		return nil
	}
	prevRunes := []rune(prevText)
	nextRunes := []rune(nextText)
	prefix := 0
	for prefix < len(prevRunes) && prefix < len(nextRunes) && prevRunes[prefix] == nextRunes[prefix] {
		prefix++
	}
	suffix := 0
	for suffix < len(prevRunes)-prefix &&
		suffix < len(nextRunes)-prefix &&
		prevRunes[len(prevRunes)-1-suffix] == nextRunes[len(nextRunes)-1-suffix] {
		suffix++
	}
	deleteCount := uint32(len(prevRunes) - prefix - suffix)
	insert := string(nextRunes[prefix : len(nextRunes)-suffix])
	return &protocol.DocMutationOp{
		Op: protocol.DocMutationOpTextDiff,
		TextDiff: &protocol.DocMutationTextDiff{
			BlockId:     blockID,
			Offset:      uint32(prefix),
			DeleteCount: deleteCount,
			Insert:      insert,
		},
	}
}

// ComputeDocMutationOps computes minimal DocMutationOps turning prevBlocks into nextBlocks.
func ComputeDocMutationOps(prevBlocks, nextBlocks []protocol.DocBlock) []protocol.DocMutationOp {
	prevMap, prevOrder := indexBlocksForDiff(prevBlocks)
	nextMap, nextOrder := indexBlocksForDiff(nextBlocks)
	ops := make([]protocol.DocMutationOp, 0)

	for _, prevID := range prevOrder {
		if _, exists := nextMap[prevID]; !exists {
			loc := prevMap[prevID]
			if loc.parentID == nil {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpDeleteBlock,
					DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: prevID},
				})
			} else if _, parentStillExists := nextMap[*loc.parentID]; parentStillExists {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpDeleteBlock,
					DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: prevID},
				})
			}
		}
	}

	for _, nextID := range nextOrder {
		nextLoc := nextMap[nextID]
		prevLoc, existed := prevMap[nextID]
		if !existed {
			if nextLoc.parentID != nil {
				if _, parentExisted := prevMap[*nextLoc.parentID]; !parentExisted {
					continue
				}
			}
			ops = append(ops, protocol.DocMutationOp{
				Op: protocol.DocMutationOpInsertBlock,
				InsertBlock: &protocol.DocMutationInsertBlock{
					Block:        deepCloneDocBlock(*nextLoc.block),
					ParentId:     cloneStringPtr(nextLoc.parentID),
					AfterBlockId: cloneStringPtr(nextLoc.afterBlockID),
				},
			})
			continue
		}

		if !optStringEqual(prevLoc.parentID, nextLoc.parentID) || !optStringEqual(prevLoc.afterBlockID, nextLoc.afterBlockID) {
			ops = append(ops, protocol.DocMutationOp{
				Op: protocol.DocMutationOpMoveBlock,
				MoveBlock: &protocol.DocMutationMoveBlock{
					BlockId:      nextID,
					ParentId:     cloneStringPtr(nextLoc.parentID),
					AfterBlockId: cloneStringPtr(nextLoc.afterBlockID),
				},
			})
		}

		prevStripped := stripChildrenForCompare(*prevLoc.block)
		nextStripped := stripChildrenForCompare(*nextLoc.block)
		if !docBlocksEqualJSON(prevStripped, nextStripped) {
			sameTag := prevLoc.block.Kind.Type == nextLoc.block.Kind.Type
			prevT, prevHasText := prevLoc.block.Kind.PrimaryText()
			nextT, nextHasText := nextLoc.block.Kind.PrimaryText()
			if sameTag && prevHasText && nextHasText &&
				docBlocksEqualJSON(
					stripChildrenForCompare(WithPrimaryText(*prevLoc.block, "")),
					stripChildrenForCompare(WithPrimaryText(*nextLoc.block, "")),
				) {
				if diff := computeUnicodeTextDiff(nextID, prevT, nextT); diff != nil {
					ops = append(ops, *diff)
				}
			} else {
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpUpdateBlock,
					UpdateBlock: &protocol.DocMutationUpdateBlock{Block: deepCloneDocBlock(*nextLoc.block)},
				})
			}
		}
	}

	return ops
}

// ApplyDocMutationOps applies a sequence of DocMutationOps to blocks.
func ApplyDocMutationOps(blocks []protocol.DocBlock, ops []protocol.DocMutationOp) []protocol.DocBlock {
	cur := deepCloneDocBlocks(blocks)
	for _, op := range ops {
		switch op.Op {
		case protocol.DocMutationOpInsertBlock:
			if op.InsertBlock == nil {
				continue
			}
			ins := op.InsertBlock
			cleaned := FindAndRemoveBlock(cur, ins.Block.ID).Blocks
			if ins.ParentId != nil {
				cur = ReplaceBlockByID(cleaned, *ins.ParentId, func(parent *protocol.DocBlock) protocol.DocBlock {
					updated := deepCloneDocBlock(*parent)
					var children []protocol.DocBlock
					if updated.Children != nil {
						children = append(children, *updated.Children...)
					}
					if ins.AfterBlockId != nil {
						pos := -1
						for i := range children {
							if children[i].ID == *ins.AfterBlockId {
								pos = i
								break
							}
						}
						if pos >= 0 {
							rebuilt := make([]protocol.DocBlock, 0, len(children)+1)
							rebuilt = append(rebuilt, children[:pos+1]...)
							rebuilt = append(rebuilt, deepCloneDocBlock(ins.Block))
							rebuilt = append(rebuilt, children[pos+1:]...)
							children = rebuilt
						} else {
							children = append(children, deepCloneDocBlock(ins.Block))
						}
					} else {
						rebuilt := make([]protocol.DocBlock, 0, len(children)+1)
						rebuilt = append(rebuilt, deepCloneDocBlock(ins.Block))
						rebuilt = append(rebuilt, children...)
						children = rebuilt
					}
					updated.Children = &children
					return updated
				})
			} else if ins.AfterBlockId != nil {
				cur = InsertBlockAfter(cleaned, ins.AfterBlockId, ins.Block)
			} else {
				prefixed := make([]protocol.DocBlock, 0, len(cleaned)+1)
				prefixed = append(prefixed, deepCloneDocBlock(ins.Block))
				prefixed = append(prefixed, cleaned...)
				cur = prefixed
			}

		case protocol.DocMutationOpUpdateBlock:
			if op.UpdateBlock == nil {
				continue
			}
			upd := op.UpdateBlock.Block
			cur = ReplaceBlockByID(cur, upd.ID, func(_ *protocol.DocBlock) protocol.DocBlock {
				return deepCloneDocBlock(upd)
			})

		case protocol.DocMutationOpMoveBlock:
			if op.MoveBlock == nil {
				continue
			}
			mv := op.MoveBlock
			removed := FindAndRemoveBlock(cur, mv.BlockId)
			if removed.Removed != nil {
				cur = ApplyDocMutationOps(removed.Blocks, []protocol.DocMutationOp{{
					Op: protocol.DocMutationOpInsertBlock,
					InsertBlock: &protocol.DocMutationInsertBlock{
						Block:        *removed.Removed,
						ParentId:     cloneStringPtr(mv.ParentId),
						AfterBlockId: cloneStringPtr(mv.AfterBlockId),
					},
				}})
			}

		case protocol.DocMutationOpDeleteBlock:
			if op.DeleteBlock == nil {
				continue
			}
			cur = DeleteBlockByID(cur, op.DeleteBlock.BlockId)

		case protocol.DocMutationOpTextDiff:
			if op.TextDiff == nil {
				continue
			}
			td := op.TextDiff
			cur = ReplaceBlockByID(cur, td.BlockId, func(b *protocol.DocBlock) protocol.DocBlock {
				curText, ok := b.Kind.PrimaryText()
				if !ok {
					return deepCloneDocBlock(*b)
				}
				runes := []rune(curText)
				start := min(int(td.Offset), len(runes))
				end := min(start+int(td.DeleteCount), len(runes))
				var sb strings.Builder
				sb.Grow(len(curText) + len(td.Insert))
				sb.WriteString(string(runes[:start]))
				sb.WriteString(td.Insert)
				sb.WriteString(string(runes[end:]))
				return WithPrimaryText(*b, sb.String())
			})
		}
	}
	return cur
}

// FilterSlashCommandIndices filters slash command candidate field slices using matcher(field, loweredQuery),
// returning matching 0-based indices.
func FilterSlashCommandIndices(candidates [][]string, query string, matcher func(field, query string) bool) []uint32 {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		out := make([]uint32, len(candidates))
		for i := range candidates {
			out[i] = uint32(i)
		}
		return out
	}
	var out []uint32
	for i, fields := range candidates {
		for _, field := range fields {
			if field != "" && matcher(field, q) {
				out = append(out, uint32(i))
				break
			}
		}
	}
	return out
}

// MatchMarkdownInputRule matches Notion-style Markdown prefix shortcuts in a prose block.
// Returns (InputRuleResult, true) when matched. Either Block is set or SpecialDefaultType
// ("svgArtifact", "motionScene", "embed") is set when the caller should construct a rich block.
func MatchMarkdownInputRule(text, blockID string, onEnter bool) (InputRuleResult, bool) {
	makeBlock := func(kind protocol.BlockKind) (InputRuleResult, bool) {
		b := protocol.DocBlock{ID: blockID, Kind: kind}
		return InputRuleResult{Block: &b}, true
	}

	if rest, ok := stripPrefixSpace(text, "###"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 3, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "##"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "#"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: rest}})
	}
	if rest, ok := stripTodoChecked(text); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: true, Text: rest}})
	}
	if rest, ok := stripTodoUnchecked(text); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "-"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "*"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, "1."); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: rest}})
	}
	if rest, ok := stripPrefixSpace(text, ">"); ok {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: rest}})
	}
	if text == "---" || text == "***" {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeDivider})
	}
	if text == "$$" || text == "$$ " {
		return makeBlock(protocol.BlockKind{Type: protocol.BlockKindTypeMath, Math: &protocol.BlockMath{Expression: "", Display: new(true)}})
	}

	var fenceLang string
	hasFence := false
	if text == "```" {
		fenceLang = ""
		hasFence = true
	} else if onEnter {
		trimmed := strings.TrimSpace(text)
		if lang, ok := strings.CutPrefix(trimmed, "```"); ok && isFenceLang(lang) {
			fenceLang = lang
			hasFence = true
		}
	} else if rest, ok := strings.CutPrefix(text, "```"); ok {
		wsIdx := strings.IndexFunc(rest, unicode.IsSpace)
		if wsIdx >= 0 {
			lang := rest[:wsIdx]
			_, size := utf8.DecodeRuneInString(rest[wsIdx:])
			tail := rest[wsIdx+size:]
			if tail == "" && isFenceLang(lang) {
				fenceLang = lang
				hasFence = true
			}
		}
	}

	if hasFence {
		trimmedLang := strings.TrimSpace(fenceLang)
		lower := strings.ToLower(trimmedLang)
		switch lower {
		case "mermaid":
			return makeBlock(protocol.BlockKind{
				Type:    protocol.BlockKindTypeDiagram,
				Diagram: &protocol.BlockDiagram{Source: "flowchart LR\n  A --> B"},
			})
		case "svg-artifact", "svgartifact":
			return InputRuleResult{SpecialDefaultType: "svgArtifact"}, true
		case "motion":
			return InputRuleResult{SpecialDefaultType: "motionScene"}, true
		case "embed":
			return InputRuleResult{SpecialDefaultType: "embed"}, true
		default:
			lang := trimmedLang
			if lang == "" {
				lang = "plaintext"
			}
			return makeBlock(protocol.BlockKind{
				Type: protocol.BlockKindTypeCode,
				Code: &protocol.BlockCode{Language: &lang, Code: ""},
			})
		}
	}
	return InputRuleResult{}, false
}

func isInlineSpace(r rune) bool {
	return unicode.IsSpace(r) && r != '\n' && r != '\r'
}

func stripPrefixSpace(text, prefix string) (string, bool) {
	after, ok := strings.CutPrefix(text, prefix)
	if !ok || after == "" {
		return "", false
	}
	first, size := utf8.DecodeRuneInString(after)
	if !isInlineSpace(first) {
		return "", false
	}
	rest := after[size:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func stripTodoChecked(text string) (string, bool) {
	after, ok := strings.CutPrefix(text, "-")
	if !ok || after == "" {
		return "", false
	}
	first, size := utf8.DecodeRuneInString(after)
	if !isInlineSpace(first) {
		return "", false
	}
	rem := after[size:]
	var afterBox string
	if r, ok := strings.CutPrefix(rem, "[x]"); ok {
		afterBox = r
	} else if r, ok := strings.CutPrefix(rem, "[X]"); ok {
		afterBox = r
	} else {
		return "", false
	}
	if afterBox == "" {
		return "", false
	}
	sp, spSize := utf8.DecodeRuneInString(afterBox)
	if !isInlineSpace(sp) {
		return "", false
	}
	rest := afterBox[spSize:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func stripTodoUnchecked(text string) (string, bool) {
	rem := text
	if after, ok := strings.CutPrefix(text, "-"); ok {
		if after == "" {
			return "", false
		}
		first, size := utf8.DecodeRuneInString(after)
		if !isInlineSpace(first) {
			return "", false
		}
		rem = after[size:]
	}
	var afterBox string
	if r, ok := strings.CutPrefix(rem, "[]"); ok {
		afterBox = r
	} else if r, ok := strings.CutPrefix(rem, "["); ok {
		if r == "" {
			return "", false
		}
		sp, spSize := utf8.DecodeRuneInString(r)
		if !isInlineSpace(sp) {
			return "", false
		}
		tail, ok := strings.CutPrefix(r[spSize:], "]")
		if !ok {
			return "", false
		}
		afterBox = tail
	} else {
		return "", false
	}
	if afterBox == "" {
		return "", false
	}
	sp, spSize := utf8.DecodeRuneInString(afterBox)
	if !isInlineSpace(sp) {
		return "", false
	}
	rest := afterBox[spSize:]
	if strings.ContainsAny(rest, "\n\r") {
		return "", false
	}
	return rest, true
}

func isFenceLang(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !isASCIIAlnum(c) && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// DetectSlashTrigger detects an active `/query` slash trigger before UTF-16 caretOffset (or end of text when nil).
func DetectSlashTrigger(text string, caretOffset *int) (SlashTrigger, bool) {
	head := text
	if caretOffset != nil {
		head = text[:UTF16ToByte(text, *caretOffset)]
	}
	slashByte := strings.LastIndexByte(head, '/')
	if slashByte < 0 {
		return SlashTrigger{}, false
	}
	afterSlash := head[slashByte+1:]
	for _, r := range afterSlash {
		if unicode.IsSpace(r) || r == '/' {
			return SlashTrigger{}, false
		}
	}
	if slashByte > 0 {
		prevRune, _ := utf8.DecodeLastRuneInString(head[:slashByte])
		if !unicode.IsSpace(prevRune) {
			return SlashTrigger{}, false
		}
	}
	return SlashTrigger{
		Query:        afterSlash,
		TriggerIndex: uint32(ByteToUTF16(text, slashByte)),
	}, true
}

// StripSlashTrigger removes the `/query` trigger spanning UTF-16 [triggerIndex, endIndex) from text.
func StripSlashTrigger(text string, triggerIndex int, endIndex *int) string {
	startByte := UTF16ToByte(text, triggerIndex)
	before := text[:startByte]
	u16Len := utf16Len(text)
	if endIndex == nil || *endIndex >= u16Len {
		return strings.TrimRightFunc(before, unicode.IsSpace)
	}
	endU16 := max(*endIndex, triggerIndex)
	endByte := UTF16ToByte(text, endU16)
	after := text[endByte:]
	if after == "" {
		return strings.TrimRightFunc(before, unicode.IsSpace)
	}
	if strings.HasSuffix(before, " ") && strings.HasPrefix(after, " ") {
		return before[:len(before)-1] + after
	}
	return strings.TrimSpace(before + after)
}

func columnsOf(block *protocol.DocBlock) []protocol.DocBlock {
	if block == nil || block.Children == nil {
		return nil
	}
	var cols []protocol.DocBlock
	for _, c := range *block.Children {
		if c.Kind.Type == protocol.BlockKindTypeColumn {
			cols = append(cols, deepCloneDocBlock(c))
		}
	}
	return cols
}

func withColumns(block *protocol.DocBlock, cols []protocol.DocBlock) protocol.DocBlock {
	next := deepCloneDocBlock(*block)
	cp := deepCloneDocBlocks(cols)
	next.Children = &cp
	return next
}

func setColumnRatio(column protocol.DocBlock, ratio *float64) protocol.DocBlock {
	next := deepCloneDocBlock(column)
	if next.Kind.Type == protocol.BlockKindTypeColumn {
		if next.Kind.Column == nil {
			next.Kind.Column = &protocol.BlockColumn{}
		}
		if ratio != nil {
			v := protocol.JsNumber(*ratio)
			next.Kind.Column.WidthRatio = &v
		} else {
			next.Kind.Column.WidthRatio = nil
		}
	}
	return next
}

// SetColumnsCount adjusts a Columns container to have between 2 and 4 columns, merging overflow
// children into the last retained column when shrinking.
func SetColumnsCount(block *protocol.DocBlock, count int) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	target := count
	if target < 2 {
		target = 2
	} else if target > 4 {
		target = 4
	}
	cols := columnsOf(block)
	for len(cols) < target {
		cols = append(cols, MakeColumn(nil, nil))
	}
	if len(cols) > target {
		trimmed := deepCloneDocBlocks(cols[:target])
		var overflow []protocol.DocBlock
		for _, c := range cols[target:] {
			if c.Children != nil {
				overflow = append(overflow, deepCloneDocBlocks(*c.Children)...)
			}
		}
		if len(overflow) > 0 && len(trimmed) > 0 {
			last := &trimmed[len(trimmed)-1]
			var ch []protocol.DocBlock
			if last.Children != nil {
				ch = append(ch, *last.Children...)
			}
			ch = append(ch, overflow...)
			last.Children = &ch
		}
		return withColumns(block, trimmed)
	}
	return withColumns(block, cols)
}

// InsertColumnAt inserts a new Column into block at index (no-op when already at 4 columns).
func InsertColumnAt(block *protocol.DocBlock, index int) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	if len(cols) >= 4 {
		return deepCloneDocBlock(*block)
	}
	pos := index
	if pos < 0 {
		pos = 0
	} else if pos > len(cols) {
		pos = len(cols)
	}
	nextCols := make([]protocol.DocBlock, 0, len(cols)+1)
	nextCols = append(nextCols, cols[:pos]...)
	nextCols = append(nextCols, MakeColumn(nil, nil))
	nextCols = append(nextCols, cols[pos:]...)
	return withColumns(block, nextCols)
}

// RemoveColumnAt removes colIndex from columnsBlockID; dissolves the Columns container when <= 2 columns remain.
func RemoveColumnAt(blocks []protocol.DocBlock, columnsBlockID string, colIndex int) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.ID == columnsBlockID && b.Kind.Type == protocol.BlockKindTypeColumns {
			cols := columnsOf(b)
			if colIndex < 0 || colIndex >= len(cols) {
				out = append(out, deepCloneDocBlock(*b))
				continue
			}
			if len(cols) <= 2 {
				for _, c := range cols {
					if c.Children != nil {
						out = append(out, deepCloneDocBlocks(*c.Children)...)
					}
				}
				continue
			}
			var removed []protocol.DocBlock
			if cols[colIndex].Children != nil {
				removed = deepCloneDocBlocks(*cols[colIndex].Children)
			}
			nextCols := make([]protocol.DocBlock, 0, len(cols)-1)
			for idx, c := range cols {
				if idx != colIndex {
					nextCols = append(nextCols, c)
				}
			}
			mergeIdx := colIndex
			if mergeIdx >= len(nextCols) {
				mergeIdx = len(nextCols) - 1
			}
			if len(removed) > 0 && mergeIdx >= 0 && mergeIdx < len(nextCols) {
				target := &nextCols[mergeIdx]
				var ch []protocol.DocBlock
				if target.Children != nil {
					ch = append(ch, *target.Children...)
				}
				ch = append(ch, removed...)
				target.Children = &ch
			}
			out = append(out, withColumns(b, nextCols))
			continue
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := RemoveColumnAt(*next.Children, columnsBlockID, colIndex)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

// SetColumnsRatioPreset assigns explicit width ratios from ratios (defaulting to 1.0) across columns.
func SetColumnsRatioPreset(block *protocol.DocBlock, ratios []float64) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		r := 1.0
		if i < len(ratios) {
			r = ratios[i]
		}
		nextCols[i] = setColumnRatio(c, &r)
	}
	return withColumns(block, nextCols)
}

// ResetColumnsRatio clears explicit widthRatio overrides on every column in block.
func ResetColumnsRatio(block *protocol.DocBlock) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		nextCols[i] = setColumnRatio(c, nil)
	}
	return withColumns(block, nextCols)
}

// UpdateColumnWidthRatios updates positive finite ratios (rounded to 2 decimal places) on block's columns.
func UpdateColumnWidthRatios(block *protocol.DocBlock, ratios []float64) protocol.DocBlock {
	if block == nil {
		return protocol.DocBlock{}
	}
	cols := columnsOf(block)
	nextCols := make([]protocol.DocBlock, len(cols))
	for i, c := range cols {
		if i < len(ratios) && !math.IsNaN(ratios[i]) && !math.IsInf(ratios[i], 0) && ratios[i] > 0 {
			r := math.Round(ratios[i]*100.0) / 100.0
			nextCols[i] = setColumnRatio(c, &r)
		} else {
			nextCols[i] = c
		}
	}
	return withColumns(block, nextCols)
}

// UnstackColumnsByID dissolves a Columns block into its flattened children in place.
func UnstackColumnsByID(blocks []protocol.DocBlock, columnsBlockID string) []protocol.DocBlock {
	out := make([]protocol.DocBlock, 0, len(blocks))
	for i := range blocks {
		b := &blocks[i]
		if b.ID == columnsBlockID && b.Kind.Type == protocol.BlockKindTypeColumns {
			for _, c := range columnsOf(b) {
				if c.Children != nil {
					out = append(out, deepCloneDocBlocks(*c.Children)...)
				}
			}
			continue
		}
		next := deepCloneDocBlock(*b)
		if next.Children != nil {
			kids := UnstackColumnsByID(*next.Children, columnsBlockID)
			next.Children = &kids
		}
		out = append(out, next)
	}
	return out
}

func isDescendantBlock(container *protocol.DocBlock, targetID string) bool {
	if container == nil || container.Children == nil {
		return false
	}
	return FindBlock(*container.Children, targetID) != nil
}

// MoveBlockToDropTarget moves draggedID onto target, synthesizing 2-column layouts on ColumnLeft/ColumnRight
// and preventing nested Columns containers.
func MoveBlockToDropTarget(blocks []protocol.DocBlock, draggedID string, target BlockDropTarget) []protocol.DocBlock {
	draggedRef := FindBlock(blocks, draggedID)
	if draggedRef == nil {
		return deepCloneDocBlocks(blocks)
	}
	dragged := deepCloneDocBlock(*draggedRef)

	switch target.Kind {
	case BlockDropTargetBefore, BlockDropTargetAfter:
		if draggedID == target.TargetID || isDescendantBlock(&dragged, target.TargetID) {
			return deepCloneDocBlocks(blocks)
		}
		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		var inserted []protocol.DocBlock
		if target.Kind == BlockDropTargetBefore {
			inserted = InsertBlockBefore(res.Blocks, &target.TargetID, *res.Removed)
		} else {
			inserted = InsertBlockAfter(res.Blocks, &target.TargetID, *res.Removed)
		}
		return PruneEmptyColumnsContainers(inserted)

	case BlockDropTargetIntoColumn:
		if dragged.Kind.Type == protocol.BlockKindTypeColumns || dragged.Kind.Type == protocol.BlockKindTypeColumn {
			return deepCloneDocBlocks(blocks)
		}
		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		moved := *res.Removed
		updated := ReplaceBlockByID(res.Blocks, target.TargetID, func(col *protocol.DocBlock) protocol.DocBlock {
			if col.Kind.Type != protocol.BlockKindTypeColumn {
				return deepCloneDocBlock(*col)
			}
			next := deepCloneDocBlock(*col)
			var ch []protocol.DocBlock
			if next.Children != nil {
				ch = append(ch, *next.Children...)
			}
			ch = append(ch, deepCloneDocBlock(moved))
			next.Children = &ch
			return next
		})
		return PruneEmptyColumnsContainers(updated)

	case BlockDropTargetColumnLeft, BlockDropTargetColumnRight:
		if dragged.Kind.Type == protocol.BlockKindTypeColumns || dragged.Kind.Type == protocol.BlockKindTypeColumn || draggedID == target.TargetID {
			return deepCloneDocBlocks(blocks)
		}
		targetBlock := FindBlock(blocks, target.TargetID)
		if targetBlock == nil || targetBlock.Kind.Type == protocol.BlockKindTypeColumns || targetBlock.Kind.Type == protocol.BlockKindTypeColumn {
			return deepCloneDocBlocks(blocks)
		}
		isLeft := target.Kind == BlockDropTargetColumnLeft
		hostCol := FindParent(blocks, target.TargetID, nil)
		if hostCol != nil && hostCol.Kind.Type != protocol.BlockKindTypeColumn {
			hostCol = nil
		}
		var hostCols *protocol.DocBlock
		if hostCol != nil {
			p := FindParent(blocks, hostCol.ID, nil)
			if p != nil && p.Kind.Type == protocol.BlockKindTypeColumns {
				hostCols = p
			}
		}
		if hostCol != nil && hostCols != nil {
			cols := columnsOf(hostCols)
			if len(cols) >= 4 {
				return deepCloneDocBlocks(blocks)
			}
			targetColIdx := 0
			for idx, c := range cols {
				if c.ID == hostCol.ID {
					targetColIdx = idx
					break
				}
			}
			insertColIdx := targetColIdx + 1
			if isLeft {
				insertColIdx = targetColIdx
			}
			colsID := hostCols.ID
			res := FindAndRemoveBlock(blocks, draggedID)
			if res.Removed == nil {
				return deepCloneDocBlocks(blocks)
			}
			moved := *res.Removed
			updated := ReplaceBlockByID(res.Blocks, colsID, func(cb *protocol.DocBlock) protocol.DocBlock {
				if cb.Kind.Type != protocol.BlockKindTypeColumns {
					return deepCloneDocBlock(*cb)
				}
				nextCols := columnsOf(cb)
				pos := min(insertColIdx, len(nextCols))
				colID := NextBlockID("col")
				newCol := MakeColumn(&colID, []protocol.DocBlock{deepCloneDocBlock(moved)})
				rebuilt := make([]protocol.DocBlock, 0, len(nextCols)+1)
				rebuilt = append(rebuilt, nextCols[:pos]...)
				rebuilt = append(rebuilt, newCol)
				rebuilt = append(rebuilt, nextCols[pos:]...)
				return withColumns(cb, rebuilt)
			})
			return PruneEmptyColumnsContainers(updated)
		}

		res := FindAndRemoveBlock(blocks, draggedID)
		if res.Removed == nil {
			return deepCloneDocBlocks(blocks)
		}
		moved := *res.Removed
		synthesized := ReplaceBlockByID(res.Blocks, target.TargetID, func(tb *protocol.DocBlock) protocol.DocBlock {
			var left, right protocol.DocBlock
			if isLeft {
				left, right = deepCloneDocBlock(moved), deepCloneDocBlock(*tb)
			} else {
				left, right = deepCloneDocBlock(*tb), deepCloneDocBlock(moved)
			}
			leftColID := NextBlockID("col")
			rightColID := NextBlockID("col")
			cols := []protocol.DocBlock{
				MakeColumn(&leftColID, []protocol.DocBlock{left}),
				MakeColumn(&rightColID, []protocol.DocBlock{right}),
			}
			return protocol.DocBlock{
				ID:       NextBlockID("cols"),
				Kind:     protocol.BlockKind{Type: protocol.BlockKindTypeColumns},
				Children: &cols,
			}
		})
		return PruneEmptyColumnsContainers(synthesized)
	}
	return deepCloneDocBlocks(blocks)
}
