package blockeditor

import (
	"fmt"
	"strings"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// DefaultMaxDepth caps recursive block tree rendering when DocContext.MaxDepth <= 0.
const DefaultMaxDepth = 8

// LinkCandidate is one selectable note or entity candidate for the [[ wikilink picker.
type LinkCandidate struct {
	ID       string
	Title    string
	Subtitle string
	Kind     string // "note" | "issue"
	Number   uint32
}

// BlockPresence describes a human or agent collaborator currently focused on a block.
type BlockPresence struct {
	BlockID   string
	ActorID   string
	Name      string
	IsAgent   bool
	ColorHex  string
	Offset    *uint32
	EndOffset *uint32
}

// MediaPin is a normalized (0..1, 0..1) visual review pin attached to a media/compare block.
type MediaPin struct {
	ID       string
	Number   uint32
	X        float64
	Y        float64
	Title    string
	Comment  string
	Author   string
	Resolved bool
}

// DropEdge identifies which edge of a target block receives a dragged block.
type DropEdge string

const (
	DropEdgeTop    DropEdge = "top"
	DropEdgeBottom DropEdge = "bottom"
	DropEdgeLeft   DropEdge = "left"
	DropEdgeRight  DropEdge = "right"
	DropEdgeInto   DropEdge = "into"
)

// DocContext carries pure Props + Callbacks for the entire Block Editor tree.
// Zero dependency on pages, shell, state, host, RPC, or CRDT IO.
type DocContext struct {
	// Scoped to a single block. Its body supplies actions for the gutter popover.
	actions            func(closeMenu func())
	markerWidth        float32
	NoteID             string
	DocTitle           string
	BaseDir            string
	Blocks             []protocol.DocBlock
	ReadOnly           bool
	Compact            bool
	Embedded           bool
	KeepTitleBlock     bool
	MaxDepth           int
	EditingBlockID     string
	EditDraft          *myui.Signal[string]
	InitialCaret       *int
	IsActiveEditing    func(blockID string) bool
	SelectedBlockIDs   map[string]bool
	DraggingBlockID    string
	DropTargetID       string
	DropTargetEdge     DropEdge
	Notes              []LinkCandidate
	Issues             []protocol.Issue
	Presences          []BlockPresence
	Comments           []protocol.NoteCommentThread
	ActiveCommentID    string
	Suggestions        []protocol.Suggestion
	ActiveSuggestionID string
	MediaPins          map[string][]MediaPin
	RenderAfterBlock   func(blockID string)
	RenderBaseEmbed    func(noteID, blockID string) bool
	RenderCustomMedia  func(block protocol.DocBlock) bool
	ResolveMediaPath   func(src string) string
	BuildContextMenu   func(el myui.Element, block protocol.DocBlock, plainText string)
	ReadHitTargets     *ReadBlockHitRegistry
	BlockBounds        *BlockBoundsRegistry

	// Block CRUD & tree mutation callbacks.
	OnUpdateBlock       func(block protocol.DocBlock)
	OnInsertBlockAfter  func(afterBlockID string, block protocol.DocBlock)
	OnInsertBlockBefore func(beforeBlockID string, block protocol.DocBlock)
	OnDeleteBlock       func(blockID string)
	OnDeleteBlocks      func(blockIDs []string)
	OnDuplicateBlock    func(blockID string)
	OnMoveBlock         func(blockID string, up bool)
	OnTurnInto          func(blockID string, targetKind protocol.BlockKindType, headingLevel uint8)
	OnIndentBlock       func(blockID string)
	OnOutdentBlock      func(blockID string)
	OnSplitBlock        func(blockID, beforeText, afterText string)
	OnMergeBackward     func(blockID, currentText string) bool
	OnDropBlock         func(draggedID, targetID string, edge DropEdge)

	// Inline editing lifecycle callbacks.
	OnStartEdit       func(blockID, initialText string)
	OnStartEditAt     func(blockID, initialText string, caretOffset int)
	OnDraftChange     func(blockID, markdown string)
	OnSelectionChange func(blockID string, startOffset, endOffset uint32)
	OnKeyIntercept    func(blockID string, key myui.Key, mods myui.Modifiers, selStart, selEnd int, currentText string) bool
	OnBlurEdit        func(blockID, text string)
	OnCommitEdit      func(blockID, text string)
	OnCancelEdit      func(blockID string)
	OnBlockClick      func(blockID string)
	OnTableMutate     func(blockID, op string, a, b int32, text *string)

	// Inline comments & suggestion review callbacks.
	OnAddComment       func(blockID string, startOffset, endOffset uint32, quote string)
	OnSelectComment    func(commentID string)
	OnAcceptSuggestion func(suggestionID string)
	OnRejectSuggestion func(suggestionID string)

	// Selection callbacks.
	OnSelectBlock       func(blockID string, shiftHeld bool)
	OnToggleSelectBlock func(blockID string)
	OnSelectAll         func()
	OnClearSelection    func()

	// Menus, navigation, media lightbox, AI image & clipboard callbacks.
	OnInsertMenu       func(blockID string)
	OnOpenSlashMenu    func(blockID, query string)
	OnOpenWikilinkMenu func(blockID, query string)
	OnNavigateNote     func(noteID string)
	OnNavigateIssue    func(issueNumber uint32)
	OnNavigateBlock    func(blockID string)
	OnOpenURL          func(url string)
	OnOpenLightbox     func(blockID, src, caption string)
	OnAddMediaPin      func(blockID string, x, y float64, comment string)
	OnGenerateAIImage  func(blockID, prompt string)
	OnCopyMarkdown     func(markdown string)
	OnCopyText         func(text string)
	OnSendBlockToAgent func(blockID string)
	OnShareBlockCard   func(blockID string)
}

func (c *DocContext) effectiveMaxDepth() int {
	if c == nil || c.MaxDepth <= 0 {
		return DefaultMaxDepth
	}
	return c.MaxDepth
}

func (c *DocContext) isSelected(blockID string) bool {
	if c == nil || len(c.SelectedBlockIDs) == 0 {
		return false
	}
	return c.SelectedBlockIDs[blockID]
}

func (c *DocContext) isEditing(blockID string) bool {
	return c != nil && !c.ReadOnly && blockID != "" && c.EditingBlockID == blockID
}

func (c *DocContext) presencesFor(blockID string) []BlockPresence {
	if c == nil || len(c.Presences) == 0 {
		return nil
	}
	var out []BlockPresence
	for _, pr := range c.Presences {
		if pr.BlockID == blockID {
			out = append(out, pr)
		}
	}
	return out
}

func (c *DocContext) openCommentsFor(blockID string) []protocol.NoteCommentThread {
	if c == nil || len(c.Comments) == 0 || blockID == "" {
		return nil
	}
	var out []protocol.NoteCommentThread
	for _, th := range c.Comments {
		if th.BlockId == blockID && th.Status == protocol.NoteCommentStatusOpen && !th.Orphaned {
			out = append(out, th)
		}
	}
	return out
}

func (c *DocContext) openSuggestionsFor(blockID string) []protocol.Suggestion {
	if c == nil || len(c.Suggestions) == 0 || blockID == "" {
		return nil
	}
	var out []protocol.Suggestion
	for _, sg := range c.Suggestions {
		if sg.Status != protocol.SuggestionStatusOpen {
			continue
		}
		target := ""
		if sg.Change.Target != nil {
			target = strings.TrimSpace(*sg.Change.Target)
		}
		if target == blockID || strings.HasSuffix(sg.Path, "/"+blockID) || sg.Path == blockID {
			out = append(out, sg)
		}
	}
	return out
}

func (c *DocContext) pinsFor(blockID string, embedded *[]protocol.MediaAnnotation) []MediaPin {
	var out []MediaPin
	if c != nil && len(c.MediaPins) > 0 {
		out = append(out, c.MediaPins[blockID]...)
	}
	if len(out) == 0 && embedded != nil {
		for _, a := range *embedded {
			comment := ""
			if a.Body != nil {
				comment = *a.Body
			}
			author := ""
			if a.Author != nil {
				author = *a.Author
			}
			out = append(out, MediaPin{
				ID:       a.ID,
				Number:   a.Number,
				X:        float64(a.Rect.X),
				Y:        float64(a.Rect.Y),
				Title:    a.Title,
				Comment:  comment,
				Author:   author,
				Resolved: a.Status == protocol.MediaAnnotationStatusResolved,
			})
		}
	}
	return out
}

func (c *DocContext) findIssueByID(id protocol.IssueId) (*protocol.Issue, bool) {
	if c == nil {
		return nil, false
	}
	for i := range c.Issues {
		if c.Issues[i].Id == id {
			return &c.Issues[i], true
		}
	}
	return nil, false
}

func (c *DocContext) findIssueByNumber(num uint32) (*protocol.Issue, bool) {
	if c == nil {
		return nil, false
	}
	for i := range c.Issues {
		if uint32(c.Issues[i].Number) == num {
			return &c.Issues[i], true
		}
	}
	return nil, false
}

func (c *DocContext) resolveSrc(src string) string {
	if c != nil && c.ResolveMediaPath != nil {
		if resolved := strings.TrimSpace(c.ResolveMediaPath(src)); resolved != "" {
			return resolved
		}
	}
	return src
}

// DefaultBlockForKind constructs a valid initialized protocol.DocBlock for any of the 30 BlockKindTypes.
func DefaultBlockForKind(kind protocol.BlockKindType) protocol.DocBlock {
	id := note.NextBlockID("blk")
	switch kind {
	case protocol.BlockKindTypeProse:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Prose: &protocol.BlockText{}}}
	case protocol.BlockKindTypeHeading:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Heading: &protocol.BlockHeading{Level: 2}}}
	case protocol.BlockKindTypeBulleted:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Bulleted: &protocol.BlockText{}}}
	case protocol.BlockKindTypeNumbered:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Numbered: &protocol.BlockText{}}}
	case protocol.BlockKindTypeTodo:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Todo: &protocol.BlockTodo{}}}
	case protocol.BlockKindTypeCallout:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneInfo}}}
	case protocol.BlockKindTypeQuote:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Quote: &protocol.BlockQuote{}}}
	case protocol.BlockKindTypeCode:
		lang := "go"
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Code: &protocol.BlockCode{Language: &lang}}}
	case protocol.BlockKindTypeDivider:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind}}
	case protocol.BlockKindTypeToggle:
		children := []protocol.DocBlock{DefaultBlockForKind(protocol.BlockKindTypeProse)}
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Toggle: &protocol.BlockToggle{Title: "Toggle"}}, Children: &children}
	case protocol.BlockKindTypeColumns:
		c1 := note.MakeColumn(nil, []protocol.DocBlock{DefaultBlockForKind(protocol.BlockKindTypeProse)})
		c2 := note.MakeColumn(nil, []protocol.DocBlock{DefaultBlockForKind(protocol.BlockKindTypeProse)})
		cols := []protocol.DocBlock{c1, c2}
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind}, Children: &cols}
	case protocol.BlockKindTypeColumn:
		return note.MakeColumn(&id, []protocol.DocBlock{DefaultBlockForKind(protocol.BlockKindTypeProse)})
	case protocol.BlockKindTypeTable:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Table: &protocol.BlockTable{
			Headers: []string{"Column 1", "Column 2"},
			Rows:    [][]string{{"", ""}},
		}}}
	case protocol.BlockKindTypeBookmark:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Bookmark: &protocol.BlockBookmark{Url: "https://"}}}
	case protocol.BlockKindTypeToc:
		maxLv := uint8(3)
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Toc: &protocol.BlockToc{MaxLevel: &maxLv}}}
	case protocol.BlockKindTypePageBreak:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, PageBreak: &protocol.BlockPageBreak{}}}
	case protocol.BlockKindTypeChart:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Chart: &protocol.BlockChart{
			Kind:   protocol.ChartKindBar,
			Labels: []string{"Q1", "Q2", "Q3"},
			Series: []protocol.DocChartSeries{{Name: "Series A", Data: []protocol.JsNumber{12, 24, 18}}},
		}}}
	case protocol.BlockKindTypeDiagram:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Diagram: &protocol.BlockDiagram{
			Source: "flowchart LR\n  A[Start] --> B[End]",
		}}}
	case protocol.BlockKindTypeMath:
		display := true
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Math: &protocol.BlockMath{
			Expression: `E = mc^2`,
			Display:    &display,
		}}}
	case protocol.BlockKindTypeKpi:
		okTone := protocol.KpiToneOk
		delta := "+12%"
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Kpi: &protocol.BlockKpi{
			Items: []protocol.DocKpiItem{{Label: "Metric", Value: "42", Delta: &delta, Tone: &okTone}},
		}}}
	case protocol.BlockKindTypeCompare:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Compare: &protocol.BlockCompare{
			BeforeLabel: "Before",
			AfterLabel:  "After",
		}}}
	case protocol.BlockKindTypeSvgArtifact:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, SvgArtifact: &protocol.BlockSvgArtifact{
			SvgMarkup: `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 120 60"><rect x="4" y="4" width="112" height="52" rx="8" fill="#4f46e5"/></svg>`,
		}}}
	case protocol.BlockKindTypeMotionScene:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, MotionScene: &protocol.BlockMotionScene{
			Source: `{"fps":30,"duration":2,"width":320,"height":180}`,
		}}}
	case protocol.BlockKindTypeWidget:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Widget: &protocol.BlockWidget{
			WidgetId: fmt.Sprintf("w-%s", id),
		}}}
	case protocol.BlockKindTypePreview:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Preview: &protocol.BlockPreview{Entry: "index.html"}}}
	case protocol.BlockKindTypeEmbed:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Embed: &protocol.BlockEmbed{Url: "https://"}}}
	case protocol.BlockKindTypeMedia:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, Media: &protocol.BlockMedia{MediaKind: protocol.MediaKindImage}}}
	case protocol.BlockKindTypeBaseEmbed:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, BaseEmbed: &protocol.BlockBaseEmbed{}}}
	case protocol.BlockKindTypeIssueCard:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, IssueCard: &protocol.BlockIssueCard{}}}
	case protocol.BlockKindTypeIssueList:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: kind, IssueList: &protocol.BlockIssueList{}}}
	default:
		return protocol.DocBlock{ID: id, Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{}}}
	}
}
