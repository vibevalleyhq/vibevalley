package blockeditor

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/pinyin"
)

// BlockItem is a pure, UI-agnostic document block model for L1 state tests.
type BlockItem struct {
	ID        string
	Kind      protocol.BlockKindType
	Text      string
	Checked   bool
	Collapsed bool
}

// SlashCommandGroup classifies commands in the grouped slash command palette.
type SlashCommandGroup string

const (
	SlashGroupBasic     SlashCommandGroup = "basic"
	SlashGroupLists     SlashCommandGroup = "lists"
	SlashGroupStructure SlashCommandGroup = "structure"
	SlashGroupVisual    SlashCommandGroup = "visual"
	SlashGroupEmbeds    SlashCommandGroup = "embeds"
	SlashGroupAI        SlashCommandGroup = "ai"
)

// SlashCommand describes one insertable or turn-into block command in the slash menu.
type SlashCommand struct {
	ID           string
	Label        string
	Subtitle     string
	Group        SlashCommandGroup
	Kind         protocol.BlockKindType
	HeadingLevel uint8
	Keywords     []string
	IsAI         bool
}

// EditorState holds pure block-list editing state decoupled from Notes RPC and CRDT IO.
type EditorState struct {
	Blocks        []BlockItem
	ActiveBlockID string
	SlashMenuOpen bool
	SlashQuery    string
}

// InsertAfter inserts item immediately after afterID (or appends if afterID is empty/missing).
func (e *EditorState) InsertAfter(afterID string, item BlockItem) {
	if afterID != "" {
		for i := range e.Blocks {
			if e.Blocks[i].ID == afterID {
				next := make([]BlockItem, 0, len(e.Blocks)+1)
				next = append(next, e.Blocks[:i+1]...)
				next = append(next, item)
				next = append(next, e.Blocks[i+1:]...)
				e.Blocks = next
				e.ActiveBlockID = item.ID
				return
			}
		}
	}
	e.Blocks = append(e.Blocks, item)
	e.ActiveBlockID = item.ID
}

// Delete removes blockID from Blocks.
func (e *EditorState) Delete(blockID string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks = append(e.Blocks[:i], e.Blocks[i+1:]...)
			if e.ActiveBlockID == blockID {
				if i > 0 {
					e.ActiveBlockID = e.Blocks[i-1].ID
				} else if len(e.Blocks) > 0 {
					e.ActiveBlockID = e.Blocks[0].ID
				} else {
					e.ActiveBlockID = ""
				}
			}
			return true
		}
	}
	return false
}

// Move shifts blockID up (delta < 0) or down (delta > 0) by one position.
func (e *EditorState) Move(blockID string, delta int) bool {
	if delta == 0 {
		return false
	}
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			target := i + delta
			if target < 0 || target >= len(e.Blocks) {
				return false
			}
			e.Blocks[i], e.Blocks[target] = e.Blocks[target], e.Blocks[i]
			return true
		}
	}
	return false
}

// UpdateText updates the text of blockID.
func (e *EditorState) UpdateText(blockID, text string) bool {
	for i := range e.Blocks {
		if e.Blocks[i].ID == blockID {
			e.Blocks[i].Text = text
			return true
		}
	}
	return false
}

// FilterSlashCommands filters commands case-insensitively with Pinyin fuzzy matching across
// ID, Label, Subtitle, Group, and Keywords.
func FilterSlashCommands(items []SlashCommand, query string) []SlashCommand {
	q := strings.TrimSpace(query)
	if q == "" {
		return items
	}
	matcher := pinyin.NewMatcher()
	out := make([]SlashCommand, 0, len(items))
	for _, it := range items {
		candidates := make([]string, 0, 4+len(it.Keywords))
		candidates = append(candidates, it.ID, it.Label, it.Subtitle, string(it.Kind))
		candidates = append(candidates, it.Keywords...)
		if matcher.MatchAny(candidates, q) {
			out = append(out, it)
		}
	}
	return out
}

// ---------------------------------------------------------------------------
// Pure tree, column, selection, and Markdown wrappers around internal/note
// ---------------------------------------------------------------------------

// IndentBlock indents blockID under its preceding list/toggle sibling.
func IndentBlock(blocks []protocol.DocBlock, blockID string) ([]protocol.DocBlock, bool) {
	return note.IndentBlock(blocks, blockID)
}

// OutdentBlock lifts blockID out of its current parent container.
func OutdentBlock(blocks []protocol.DocBlock, blockID string) ([]protocol.DocBlock, bool) {
	return note.OutdentBlock(blocks, blockID)
}

// SplitListItem splits a list item block into two sibling items with focus target.
func SplitListItem(blocks []protocol.DocBlock, blockID, beforeText, afterText string, newID *string) (*note.BlocksWithFocus, bool) {
	return note.SplitListItem(blocks, blockID, beforeText, afterText, newID)
}

// WrapBlocksInColumns wraps targetID and draggedID side-by-side in a columns block.
func WrapBlocksInColumns(blocks []protocol.DocBlock, draggedID, targetID string, leftSide bool) []protocol.DocBlock {
	kind := note.BlockDropTargetColumnRight
	if leftSide {
		kind = note.BlockDropTargetColumnLeft
	}
	return note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     kind,
		TargetID: targetID,
	})
}

// MoveBlockIntoColumns moves draggedID into an existing column container block.
func MoveBlockIntoColumns(blocks []protocol.DocBlock, draggedID, columnBlockID string) []protocol.DocBlock {
	return note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     note.BlockDropTargetIntoColumn,
		TargetID: columnBlockID,
	})
}

// PruneEmptyColumnsContainers removes empty columns/column wrappers and unwraps single-column containers.
func PruneEmptyColumnsContainers(blocks []protocol.DocBlock) []protocol.DocBlock {
	return note.PruneEmptyColumnsContainers(blocks)
}

// ApplyDropEdge applies a 4-edge (or into-column) drag-drop operation and prunes empty columns.
func ApplyDropEdge(blocks []protocol.DocBlock, draggedID, targetID string, edge DropEdge) []protocol.DocBlock {
	if draggedID == "" || targetID == "" || draggedID == targetID {
		return blocks
	}
	var targetKind note.BlockDropTargetKind
	switch edge {
	case DropEdgeTop:
		targetKind = note.BlockDropTargetBefore
	case DropEdgeBottom:
		targetKind = note.BlockDropTargetAfter
	case DropEdgeLeft:
		targetKind = note.BlockDropTargetColumnLeft
	case DropEdgeRight:
		targetKind = note.BlockDropTargetColumnRight
	case DropEdgeInto:
		targetKind = note.BlockDropTargetIntoColumn
	default:
		return blocks
	}
	moved := note.MoveBlockToDropTarget(blocks, draggedID, note.BlockDropTarget{
		Kind:     targetKind,
		TargetID: targetID,
	})
	return note.PruneEmptyColumnsContainers(moved)
}

// TitleEchoBlockID returns the ID of the leading H1 block if it duplicates docTitle.
func TitleEchoBlockID(docTitle string, blocks []protocol.DocBlock) string {
	id := note.DocTitleEchoBlockID(docTitle, blocks)
	if id == nil {
		return ""
	}
	return *id
}

// BlocksToMarkdown serializes a slice of DocBlocks into Markdown.
func BlocksToMarkdown(blocks []protocol.DocBlock) string {
	doc := note.DocDocument{Version: 1, Blocks: blocks}
	return note.DocToMarkdown(&doc)
}

// TryApplyInputRule tests whether text triggers a Markdown input rule (e.g. "# ", "- ", "[] ", "> ", "```", "---").
func TryApplyInputRule(text, blockID string, onEnter bool) (note.InputRuleResult, bool) {
	return note.MatchMarkdownInputRule(text, blockID, onEnter)
}

// FlattenBlockIDs returns all block IDs in document pre-order.
func FlattenBlockIDs(blocks []protocol.DocBlock) []string {
	var out []string
	var walk func(list []protocol.DocBlock)
	walk = func(list []protocol.DocBlock) {
		for i := range list {
			out = append(out, list[i].ID)
			if list[i].Children != nil {
				walk(*list[i].Children)
			}
		}
	}
	walk(blocks)
	return out
}

// ToggleBlockSelection returns a new selection map with blockID toggled.
func ToggleBlockSelection(sel map[string]bool, blockID string) map[string]bool {
	next := make(map[string]bool, len(sel)+1)
	for k, v := range sel {
		if v {
			next[k] = true
		}
	}
	if next[blockID] {
		delete(next, blockID)
	} else if blockID != "" {
		next[blockID] = true
	}
	return next
}

// SelectBlockRange returns a selection map covering every block between anchorID and targetID inclusive.
func SelectBlockRange(blocks []protocol.DocBlock, anchorID, targetID string) map[string]bool {
	ids := FlattenBlockIDs(blocks)
	a := slices.Index(ids, anchorID)
	b := slices.Index(ids, targetID)
	if a < 0 && b < 0 {
		return map[string]bool{}
	}
	if a < 0 {
		return map[string]bool{targetID: true}
	}
	if b < 0 {
		return map[string]bool{anchorID: true}
	}
	if a > b {
		a, b = b, a
	}
	out := make(map[string]bool, b-a+1)
	for i := a; i <= b; i++ {
		out[ids[i]] = true
	}
	return out
}

// SelectAllBlockIDs returns a selection map containing every block ID in the tree.
func SelectAllBlockIDs(blocks []protocol.DocBlock) map[string]bool {
	ids := FlattenBlockIDs(blocks)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// CollectSelectedBlocks extracts top-level selected blocks in document order for batch operations.
func CollectSelectedBlocks(blocks []protocol.DocBlock, sel map[string]bool) []protocol.DocBlock {
	if len(sel) == 0 {
		return nil
	}
	var out []protocol.DocBlock
	var walk func(list []protocol.DocBlock)
	walk = func(list []protocol.DocBlock) {
		for i := range list {
			if sel[list[i].ID] {
				out = append(out, list[i])
				continue
			}
			if list[i].Children != nil {
				walk(*list[i].Children)
			}
		}
	}
	walk(blocks)
	return out
}

// TableSortState holds active sort column & direction for a table block.
type TableSortState struct {
	Column     int
	Descending bool
}

// NextTableSortState cycles sort state on column header click: unsorted -> asc -> desc -> unsorted.
func NextTableSortState(cur TableSortState, col int) TableSortState {
	if cur.Column != col {
		return TableSortState{Column: col, Descending: false}
	}
	if !cur.Descending {
		return TableSortState{Column: col, Descending: true}
	}
	return TableSortState{Column: -1, Descending: false}
}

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

// DocMutationCallbacks groups block CRUD and tree mutation callbacks for DocContext.
type DocMutationCallbacks struct {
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
}

// DocEditCallbacks groups inline editing lifecycle and block selection callbacks for DocContext.
type DocEditCallbacks struct {
	OnStartEdit         func(blockID, initialText string)
	OnStartEditAt       func(blockID, initialText string, caretOffset int)
	OnDraftChange       func(blockID, markdown string)
	OnSelectionChange   func(blockID string, startOffset, endOffset uint32)
	OnKeyIntercept      func(blockID string, key myui.Key, mods myui.Modifiers, selStart, selEnd int, currentText string) bool
	OnBlurEdit          func(blockID, text string)
	OnCommitEdit        func(blockID, text string)
	OnCancelEdit        func(blockID string)
	OnBlockClick        func(blockID string)
	OnTableMutate       func(blockID, op string, a, b int32, text *string)
	OnSelectBlock       func(blockID string, shiftHeld bool)
	OnToggleSelectBlock func(blockID string)
	OnSelectAll         func()
	OnClearSelection    func()
}

// DocReviewCallbacks groups inline comments and suggestion review callbacks for DocContext.
type DocReviewCallbacks struct {
	OnAddComment       func(blockID string, startOffset, endOffset uint32, quote string)
	OnSelectComment    func(commentID string)
	OnAcceptSuggestion func(suggestionID string)
	OnRejectSuggestion func(suggestionID string)
}

// DocActionCallbacks groups menu, navigation, media lightbox, AI image, and clipboard callbacks for DocContext.
type DocActionCallbacks struct {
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

	DocMutationCallbacks
	DocEditCallbacks
	DocReviewCallbacks
	DocActionCallbacks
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

// BlockBoundsRegistry tracks mounted block frame elements by logical block ID so
// outline rails, TOC blocks, comment cards, and block-anchored slash/wikilink menus
// can locate exact laid-out coordinates without DOM polling.
type BlockBoundsRegistry struct {
	mu       sync.Mutex
	elements map[string]myui.Element
}

// NewBlockBoundsRegistry constructs an empty BlockBoundsRegistry.
func NewBlockBoundsRegistry() *BlockBoundsRegistry {
	return &BlockBoundsRegistry{elements: make(map[string]myui.Element, 32)}
}

// Register records a block frame element for blockID.
func (r *BlockBoundsRegistry) Register(blockID string, el myui.Element) {
	if r == nil || blockID == "" || !el.Valid() {
		return
	}
	r.mu.Lock()
	if r.elements == nil {
		r.elements = make(map[string]myui.Element, 32)
	}
	r.elements[blockID] = el
	r.mu.Unlock()
}

// Bounds returns the current laid-out Rect for blockID in window coordinates.
func (r *BlockBoundsRegistry) Bounds(blockID string) (myui.Rect, bool) {
	if r == nil || blockID == "" {
		return myui.Rect{}, false
	}
	r.mu.Lock()
	el, ok := r.elements[blockID]
	r.mu.Unlock()
	if !ok || !el.Valid() {
		return myui.Rect{}, false
	}
	b := el.LayoutBounds()
	if b.W <= 0 && b.H <= 0 {
		return myui.Rect{}, false
	}
	return b, true
}

// ReadBlockHitTarget stores a mounted read-state block box for click-to-edit hit-testing
// inside a Selectable blockeditor-tree container (without setting flagClickable on the box).
type ReadBlockHitTarget struct {
	BlockID       string
	Text          string
	FontSize      float32
	LineHeight    float32
	Box           myui.Element
	OnStartEdit   func(blockID, initialText string)
	OnStartEditAt func(blockID, initialText string, caretOffset int)
	OnShiftClick  func(blockID string)
}

// EstimateClickedCaretOffset computes a proportional Unicode rune caret offset from a
// pointer click (wx, wy) inside a read-state block's LayoutBounds.
func EstimateClickedCaretOffset(text string, b myui.Rect, fontSize, lineHeight, wx, wy float32) int {
	totalRunes := utf8.RuneCountInString(text)
	if totalRunes == 0 || b.W <= 0 || b.H <= 0 {
		return 0
	}
	if fontSize <= 0 {
		fontSize = 14.5
	}
	if lineHeight <= 0 {
		lineHeight = inlineBodyLineHeight
	}
	lineHPx := max(float32(16), fontSize*lineHeight)
	visualLines := max(1, int(math.Round(float64(b.H/lineHPx))))
	lineIdx := max(0, int(math.Floor(float64((wy-b.Y)/lineHPx))))
	if lineIdx >= visualLines {
		return totalRunes
	}
	relX := min(max((wx-b.X)/b.W, 0), 1)
	frac := (float32(lineIdx) + relX) / float32(visualLines)
	est := int(math.Round(float64(frac * float32(totalRunes))))
	return min(max(est, 0), totalRunes)
}

// ReadBlockHitRegistry holds mounted read-state block boxes for one blockeditor-tree.
type ReadBlockHitRegistry struct {
	mu      sync.Mutex
	targets map[string]ReadBlockHitTarget
}

// NewReadBlockHitRegistry constructs an empty hit-test registry for a blockeditor-tree.
func NewReadBlockHitRegistry() *ReadBlockHitRegistry {
	return &ReadBlockHitRegistry{targets: make(map[string]ReadBlockHitTarget, 32)}
}

// Register records a mounted read-state block box.
func (r *ReadBlockHitRegistry) Register(t ReadBlockHitTarget) {
	if r == nil || t.BlockID == "" {
		return
	}
	r.mu.Lock()
	if r.targets == nil {
		r.targets = make(map[string]ReadBlockHitTarget, 32)
	}
	r.targets[t.BlockID] = t
	r.mu.Unlock()
}

// HitTest locates the read-state block box containing window point (wx, wy).
func (r *ReadBlockHitRegistry) HitTest(wx, wy float32) (ReadBlockHitTarget, bool) {
	if r == nil {
		return ReadBlockHitTarget{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var best ReadBlockHitTarget
	var bestArea float32
	found := false
	for _, t := range r.targets {
		b := t.Box.LayoutBounds()
		if b.W <= 0 || b.H <= 0 {
			continue
		}
		if wx >= b.X && wx <= b.X+b.W && wy >= b.Y && wy <= b.Y+b.H {
			area := b.W * b.H
			if !found || area < bestArea {
				best = t
				bestArea = area
				found = true
			}
		}
	}
	return best, found
}

// AttachSelectableTree enables cross-block text selection on root while routing
// clean non-drag single clicks on read-state blocks to their edit handler.
func AttachSelectableTree(root myui.Element, reg *ReadBlockHitRegistry, readOnly bool) myui.Element {
	root = root.Selectable()
	if readOnly || reg == nil {
		return root
	}
	var pressed bool
	var dragging bool
	var pressX, pressY float32
	return root.OnPointer(func(ev myui.PointerEvent) {
		switch ev.Kind {
		case myui.PointerPress:
			if ev.Button == 0 && ev.Mods&myui.Shift != 0 {
				pressed = false
				dragging = true
				if hit, ok := reg.HitTest(ev.Window.X, ev.Window.Y); ok && hit.OnShiftClick != nil {
					hit.OnShiftClick(hit.BlockID)
				}
				return
			}
			if ev.Button == 0 && ev.Clicks <= 1 {
				pressed = true
				dragging = false
				pressX, pressY = ev.X, ev.Y
			} else {
				pressed = false
				dragging = true
			}
		case myui.PointerMove:
			if pressed && !dragging {
				dx, dy := ev.X-pressX, ev.Y-pressY
				if dx < 0 {
					dx = -dx
				}
				if dy < 0 {
					dy = -dy
				}
				if dx > 4 || dy > 4 {
					dragging = true
				}
			}
		case myui.PointerRelease:
			wasClick := pressed && !dragging && ev.Button == 0
			pressed = false
			dragging = false
			if !wasClick {
				return
			}
			if hit, ok := reg.HitTest(ev.Window.X, ev.Window.Y); ok && (hit.OnStartEditAt != nil || hit.OnStartEdit != nil) {
				b := hit.Box.LayoutBounds()
				if b.H > 0 {
					recordBlockReadHeight(hit.BlockID, b.H)
				}
				caret := EstimateClickedCaretOffset(hit.Text, b, hit.FontSize, hit.LineHeight, ev.Window.X, ev.Window.Y)
				if hit.OnStartEditAt != nil {
					hit.OnStartEditAt(hit.BlockID, hit.Text, caret)
				} else if hit.OnStartEdit != nil {
					hit.OnStartEdit(hit.BlockID, hit.Text)
				}
			}
		case myui.PointerCancel:
			pressed = false
			dragging = false
		}
	})
}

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

type richTextBuilder struct {
	paras []richtext.Paragraph
	cur   []richtext.Run
}

func flushRichTextPara(b *richTextBuilder) {
	b.paras = append(b.paras, richtext.Paragraph{Runs: b.cur})
	b.cur = nil
}

func appendRichTextRun(b *richTextBuilder, text string, attr richtext.Attributes) {
	if text == "" {
		return
	}
	for idx, line := range strings.Split(text, "\n") {
		if idx > 0 {
			flushRichTextPara(b)
		}
		if line != "" {
			b.cur = append(b.cur, richtext.Run{Text: line, Attributes: attr})
		}
	}
}

func emitRichTextIssueRef(b *richTextBuilder, num uint32, rawLabel string) {
	display := fmt.Sprintf("#%d", num)
	tagPayload := fmt.Sprintf("%d", num)
	if rawLabel != "" {
		tagPayload += "|" + rawLabel
	}
	b.cur = append(b.cur, richtext.Run{
		Text:       display,
		Attributes: richtext.Attributes{Tag: vvRefTagIssuePrefix + tagPayload},
	})
}

func emitRichTextNoteRef(b *richTextBuilder, id, label string) {
	display := label
	if display == "" {
		display = id
	}
	tagPayload := id
	if label != "" {
		tagPayload += "|" + label
	}
	b.cur = append(b.cur, richtext.Run{
		Text:       display,
		Attributes: richtext.Attributes{Tag: vvRefTagNotePrefix + tagPayload},
	})
}

// MarkdownToRichText converts a single block's inline Markdown (including `[[note:id|Label]]`
// and `[[issue:num|Label]]` entity refs) into a MyGo richtext.Text for isomorphic WYSIWYG editing.
func MarkdownToRichText(md string, issues []protocol.Issue) richtext.Text {
	if md == "" {
		return richtext.Text{}
	}
	_ = newRichIssueDirectory(issues)
	var b richTextBuilder
	for _, sp := range rich.ParseInlineSpans(md) {
		appendMarkdownInlineSpan(&b, sp)
	}
	flushRichTextPara(&b)
	return richtext.TextOf(b.paras...)
}

func appendMarkdownInlineSpan(b *richTextBuilder, sp rich.VvInlineSpan) {
	switch sp.Kind {
	case "hardBreak":
		flushRichTextPara(b)
	case "math":
		delim := "$"
		if sp.Display {
			delim = "$$"
		}
		appendRichTextRun(b, delim+sp.Text+delim, richtext.Attributes{})
	case "image":
		appendRichTextRun(b, fmt.Sprintf("![%s](%s)", sp.Text, sp.URL), richtext.Attributes{})
	case "ref":
		appendMarkdownRefSpan(b, sp.Target)
	case "text":
		appendMarkdownTextSpan(b, sp)
	}
}

func appendMarkdownRefSpan(b *richTextBuilder, target *rich.VvInlineRef) {
	if target == nil {
		return
	}
	switch target.Kind {
	case "note":
		emitRichTextNoteRef(b, target.ID, target.Label)
	case "issue":
		if num64, err := strconv.ParseUint(strings.TrimPrefix(target.ID, "#"), 10, 32); err == nil {
			emitRichTextIssueRef(b, uint32(num64), target.Label)
			return
		}
		appendRichTextRun(b, target.Raw, richtext.Attributes{})
	case "issueNumber":
		appendMarkdownIssueNumberRef(b, target)
	default:
		raw := target.Raw
		if raw == "" {
			raw = target.Label
		}
		appendRichTextRun(b, raw, richtext.Attributes{})
	}
}

func appendMarkdownIssueNumberRef(b *richTextBuilder, target *rich.VvInlineRef) {
	// Explicit [[#42|Label]] wikilinks become issue ref tags; bare #42 stays editable plain text.
	trimmedID := strings.TrimPrefix(target.ID, "#")
	if strings.HasPrefix(target.Raw, "[[") {
		if num64, err := strconv.ParseUint(trimmedID, 10, 32); err == nil {
			lbl := target.Label
			if lbl == "#"+trimmedID {
				lbl = ""
			}
			emitRichTextIssueRef(b, uint32(num64), lbl)
			return
		}
	}
	raw := target.Raw
	if raw == "" {
		raw = "#" + trimmedID
	}
	appendRichTextRun(b, raw, richtext.Attributes{})
}

func appendMarkdownTextSpan(b *richTextBuilder, sp rich.VvInlineSpan) {
	attr := richTextAttrsFromMarks(sp.Marks)
	if attr.Code || attr.Link != "" {
		appendRichTextRun(b, sp.Text, attr)
		return
	}
	appendRun := func(text string, a richtext.Attributes) { appendRichTextRun(b, text, a) }
	emitNoteRef := func(id, lbl string) { emitRichTextNoteRef(b, id, lbl) }
	emitIssueRef := func(num uint32, lbl string) { emitRichTextIssueRef(b, num, lbl) }

	// Split out [[issue:N|Label]] and [[note:id|Label]] tokens inside plain text runs.
	pos := 0
	for _, loc := range reInlineIssueWiki.FindAllStringSubmatchIndex(sp.Text, -1) {
		if loc[0] > pos {
			appendRichEntities(sp.Text[pos:loc[0]], attr, appendRun, emitNoteRef, emitIssueRef)
		}
		appendMatchedIssueWiki(b, sp.Text, loc, attr)
		pos = loc[1]
	}
	if pos < len(sp.Text) {
		appendRichEntities(sp.Text[pos:], attr, appendRun, emitNoteRef, emitIssueRef)
	}
}

func appendMatchedIssueWiki(b *richTextBuilder, text string, loc []int, attr richtext.Attributes) {
	numStr := text[loc[2]:loc[3]]
	lbl := ""
	if loc[4] >= 0 && loc[5] >= 0 {
		lbl = text[loc[4]:loc[5]]
	}
	if num64, err := strconv.ParseUint(numStr, 10, 32); err == nil {
		emitRichTextIssueRef(b, uint32(num64), lbl)
		return
	}
	appendRichTextRun(b, text[loc[0]:loc[1]], attr)
}

func richTextAttrsFromMarks(marks []rich.VvInlineMark) richtext.Attributes {
	var attr richtext.Attributes
	for _, m := range marks {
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
	return attr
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
