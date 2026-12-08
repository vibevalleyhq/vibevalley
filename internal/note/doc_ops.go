package note

import (
	"encoding/json"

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
