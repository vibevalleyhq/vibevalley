package note

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
)

const (
	// AcceptanceSheet is the canonical sheet ID of an issue acceptance table.
	acceptanceSheet = "sheet1"

	accColStandard   = "c_standard"
	accColKind       = "c_kind"
	accColMethod     = "c_method"
	AccColResult     = "c_result"
	accColProof      = "c_proof"
	accColCompare    = "c_compare"
	accColMedia      = "c_media"
	accColModule     = "c_module"
	accColSeverity   = "c_severity"
	accColVerifier   = "c_verifier"
	accColVerifiedAt = "c_verified_at"
	accColToIssue    = "c_to_issue"
)

const (
	// BaseSchemaVersion is the current structure/base.json schema version.
	BaseSchemaVersion uint32 = 1
	// BaseFilePath is the canonical entry path for NoteTypeBase.
	BaseFilePath = "structure/base.json"

	// BaseTimelineDayMs is the number of milliseconds in one UTC day.
	baseTimelineDayMs int64 = 86_400_000

	baseTimelineFallbackStartMs int64 = 1_767_225_600_000 // 2026-01-01T00:00:00Z
)

// BaseDocument is the on-disk JSON shape of structure/base.json.
type BaseDocument struct {
	Version uint32               `json:"version"`
	Sheets  []protocol.BaseSheet `json:"sheets"`
}

// BaseValidationError is a structured field-level validation diagnostic returned when
// row cells violate column schema or constraints.
type BaseValidationError struct {
	ColumnID      string   `json:"columnId"`
	ColumnName    string   `json:"columnName"`
	Message       string   `json:"message"`
	AllowedValues []string `json:"allowedValues,omitempty"`
}

const (
	// DocSchemaVersion is the current structure/doc.json schema version.
	DocSchemaVersion uint32 = 1
	// DocFilePath is the canonical entry path for NoteTypeDoc.
	DocFilePath = "structure/doc.json"

	docTitleEchoLikeness      = 0.8
	defaultDocExcerptMaxChars = 220
	defaultDocOutlineMaxItems = 5
)

// DocDocument is the on-disk JSON shape of structure/doc.json.
type DocDocument struct {
	Version uint32              `json:"version"`
	Blocks  []protocol.DocBlock `json:"blocks"`
}

// ElementPatch records one element-level CRDT mutation on `elements/<id>`.
type ElementPatch struct {
	ID  string
	Raw json.RawMessage
}

// AllocatedFrame is the result of AllocateFrame.
type AllocatedFrame struct {
	FrameID string
	Bounds  canvas.Rect2
	Changed []ElementPatch
}

// CommentRecord is the domain-neutral representation of a stored inline comment or reply row.
type CommentRecord struct {
	ID          string
	NoteID      protocol.NoteId
	ParentID    *string
	BlockID     string
	Quote       string
	CursorStart *string
	CursorEnd   *string
	StartOffset uint32
	EndOffset   uint32
	AuthorID    string
	AuthorName  string
	AuthorKind  protocol.ActorRefKind
	Body        string
	Mentions    []protocol.ActorRef
	Status      protocol.NoteCommentStatus
	CreatedAt   int64
	UpdatedAt   int64
	ResolvedAt  *int64
	ResolvedBy  *string
}

// CommentAnchor holds the resolved persistent CRDT cursors, clamped offsets, and quote snippet.
type CommentAnchor struct {
	BlockID     string
	StartOffset uint32
	EndOffset   uint32
	CursorStart *string
	CursorEnd   *string
	Quote       string
}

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

// TocEntry is one Table-of-Contents entry extracted from doc headings.
type TocEntry struct {
	BlockID string
	Level   uint8
	Text    string
}

// SlashTrigger is the result of DetectSlashTrigger (UTF-16 TriggerIndex).
type SlashTrigger struct {
	Query        string
	TriggerIndex uint32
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

// InputRuleResult holds the result of MatchMarkdownInputRule.
// Either Block is non-nil (standard block replacement) or SpecialDefaultType is non-empty
// ("svgArtifact", "motionScene", "embed") when the caller should construct a default rich block.
type InputRuleResult struct {
	Block              *protocol.DocBlock
	SpecialDefaultType string
}

// DocHTMLInput configures self-contained standalone HTML export for a Block Doc.
type DocHTMLInput struct {
	Title               string
	Blocks              []protocol.DocBlock
	Assets              map[string]string
	CoverDataURI        *string
	CoverFocalY         *float64
	Preset              protocol.NoteExportPreset
	IncludeSpeakerNotes bool
	Print               bool
	// DiagramRenderer optionally renders Mermaid diagram source into standalone SVG.
	// When nil, diagram blocks render cleanly as syntax-highlighted mermaid code blocks.
	DiagramRenderer func(source string) (string, error)
	// MotionPosterRenderer optionally renders a Dolly 2D motion scene at posterTimeSecs into standalone SVG.
	// When nil, motionScene blocks render a clean summary box.
	MotionPosterRenderer func(source string, atSecs float64) (string, error)
}

// Host is the narrow dependency-inversion port decoupling Service from SQLite,
// media jobs, attachments, and server state slices.
type Host interface {
	Now() int64
	Clock() core.Clock
	Tasks() *core.TaskGroup
	Fetcher() UnfurlFetcher

	GetNote(ctx context.Context, id protocol.NoteId) (*Row, error)
	ListNotes(ctx context.Context, filter ListFilter) ([]Row, error)
	ListVersions(ctx context.Context, noteID protocol.NoteId) ([]VersionRow, error)
	VersionsByNoteIDs(ctx context.Context, noteIDs []protocol.NoteId) (map[protocol.NoteId][]VersionRow, error)
	GetVersion(ctx context.Context, noteID protocol.NoteId, version int64) (*VersionRow, error)
	DeleteNote(ctx context.Context, id protocol.NoteId) error

	CollabSnapshot(ctx context.Context, noteID protocol.NoteId) ([]byte, bool, error)
	UpsertCollabSnapshot(ctx context.Context, noteID protocol.NoteId, snapshot []byte, at int64) error

	StoredSuggestions(ctx context.Context, noteID protocol.NoteId, limit int64) ([]StoredSuggestion, error)
	StoredSuggestion(ctx context.Context, suggestionID string) (*StoredSuggestion, error)
	AddSuggestion(ctx context.Context, sug StoredSuggestion) error
	ResolveSuggestion(ctx context.Context, id string, status protocol.SuggestionStatus, at int64, resolvedBy string) error

	CreateNote(ctx context.Context, commit CreateCommit) error
	CommitNoteEdit(ctx context.Context, commit CommitInput) (bool, error)
	AddNoteVersion(ctx context.Context, ver NewVersion) error
	UpdateNoteMeta(ctx context.Context, update MetaUpdate) error

	ResolveIssueRef(ctx context.Context, issueRef string) (string, bool, error)
	IsAcceptanceNoteDispatched(ctx context.Context, noteID protocol.NoteId) (bool, error)
}

const (
	// ManifestFile is the canonical manifest filename at the root of a note directory.
	ManifestFile = "manifest.json"
	// StructureDir holds structured content files (Markdown, JSON, HTML, CSS, JS, Mermaid).
	structureDir = "structure"
	// AssetDir holds media and binary/raw assets referenced via `asset/<name>`.
	intAssetDir = "asset"

	// StructureFileMaxBytes is the maximum byte size for a single file inside `structure/`.
	structureFileMaxBytes = 2 * 1024 * 1024
	// AssetFileMaxBytes is the maximum byte size for a single file inside `asset/`.
	assetFileMaxBytes = 32 * 1024 * 1024
	// FileMaxCount is the maximum file count within one note directory.
	fileMaxCount = 500
	// PathMaxLen is the maximum UTF-16 code-unit length for a relative note path.
	pathMaxLen = 240
)

// DefaultPresenceTTLMS is the default presence inactivity TTL in milliseconds (30 seconds).
const DefaultPresenceTTLMS int64 = 30_000

// NoteUserOrigin is the canonical origin/author string for local human edits.
const NoteUserOrigin = "user"

// Maker identifies the creator or editor of a note mutation.
type Maker struct {
	From string
	By   string
	Run  *string
}

// PresenceNotification pairs a note ID with its emitted NotePresenceEvent.
type PresenceNotification struct {
	NoteID protocol.NoteId
	Event  protocol.NotePresenceEvent
}

// Service owns directory-backed notes, collaborative CRDT editing state, live presence,
// human-touch suggestions, Doc/Base/Canvas mutations, acceptance locking, and URL unfurling.
type Service struct {
	host    Host
	Storage *Storage
	Embed   *Unfurler

	presenceEvents *eventBroadcaster[PresenceNotification]

	presenceMu    sync.Mutex
	presenceRooms map[protocol.NoteId]*presenceHub

	writeBatcher *originWriteBatcher
	collabCache  *collabRoomCache
	docLocks     *core.KeyLock[protocol.NoteId]
}

// InitDirectoryResult holds the initial file metadata and raw contents created for a note.
type InitDirectoryResult struct {
	Metas []protocol.NoteFileMeta
	Raw   map[string][]byte
}

// Storage manages atomic directory-backed note storage (`<home>/note/<id>/`)
// and immutable version snapshots (`<home>/note_snapshot/<id>/<storage_id>/`).
// Dot-prefixed derived cache files (`.preview.json`, `.cover.json`, `.cover-*`) are
// strictly excluded from note file listings, manifest.files, snapshots, and CRDT trees.
type Storage struct {
	liveRoot     string
	snapshotRoot string
	clock        core.Clock

	mu            sync.Mutex
	previewCache  *cache.LRU[string, previewCacheEntry]
	coverCache    *cache.LRU[string, coverCacheEntry]
	fileHashCache *cache.LRU[fileHashKey, string]
}

// CoverMutation is the result of a directory-aware cover mutation (set or clear).
type CoverMutation struct {
	Cover            *protocol.NoteCover
	WrittenFiles     []protocol.NoteFileMeta
	DeletedFiles     []string
	TouchedDirectory bool
}

// Row is the SQL persistence projection for a note record.
type Row struct {
	ID                protocol.NoteId
	Title             string
	NoteType          protocol.NoteType
	ParentID          *protocol.NoteId
	SortOrder         int64
	InTree            bool
	Preview           *protocol.NotePreview
	ByID              string
	ByName            string
	Version           int64
	Seq               int64
	HumanTouchedPaths []string
	CreatedAt         int64
	UpdatedAt         int64
}

// NewNote holds creation fields for a new note row.
type NewNote struct {
	ID        protocol.NoteId
	Title     string
	NoteType  protocol.NoteType
	ParentID  *protocol.NoteId
	SortOrder int64
	InTree    bool
	Preview   *protocol.NotePreview
	ByID      string
	ByName    string
	Version   int64
	CreatedAt int64
}

// NewVersion holds fields for an immutable version snapshot record.
type NewVersion struct {
	NoteID    protocol.NoteId
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// VersionRow is a persisted version snapshot record.
type VersionRow struct {
	Version   int64
	StorageID string
	Size      int64
	Note      *string
	ByID      string
	ByName    string
	CreatedAt int64
}

// StoredSuggestion wraps a wire Suggestion with its commit origin metadata.
type StoredSuggestion struct {
	Wire   protocol.Suggestion
	Origin *string
}

// ListFilterKind discriminates ListFilter variants.
type ListFilterKind int

const (
	NoteListFilterAll ListFilterKind = iota
	NoteListFilterInChannel
	NoteListFilterForIssue
	NoteListFilterChildren
)

// ListFilter selects a filtered note list from Host.
type ListFilter struct {
	Kind     ListFilterKind
	NoteType *protocol.NoteType
	Limit    int64
	Channel  string
	IssueID  string
	ParentID *protocol.NoteId
}

// CreateCommit is the atomic creation payload across note, version, collab, and links.
type CreateCommit struct {
	Note        NewNote
	Version     NewVersion
	DocSnapshot []byte
	IssueID     *string
	ChannelID   *string
	Actor       string
	Frontiers   *string
	Paths       []string
	ParsedLinks []protocol.NoteLinkRef
	SyncPreview *protocol.NotePreview
	At          int64
}

// CommitInput is the atomic edit commit payload across note, note_collab, note_change,
// note_suggestion, entity_link, and linked issue acceptance progress.
type CommitInput struct {
	NoteID             protocol.NoteId
	NoteType           protocol.NoteType
	NewSeq             int64
	NewTitle           *string
	DocSnapshot        []byte
	Actor              string
	RecordHumanTouched bool
	Frontiers          *string
	WrittenPaths       []string
	DeletedPaths       []string
	ParsedLinks        []protocol.NoteLinkRef
	HasParsedLinks     bool
	Preview            *protocol.NotePreview
	Acceptance         *protocol.AcceptanceProgress
	AcceptedSuggestion *AcceptedSuggestionRef
	At                 int64
}

// AcceptedSuggestionRef identifies a suggestion resolved as part of an atomic note commit.
type AcceptedSuggestionRef struct {
	SuggestionID string
	ResolvedBy   string
}

// MetaUpdate is the atomic metadata update payload for renaming, tree ordering, in_tree, and explicit issue link.
type MetaUpdate struct {
	NoteID           protocol.NoteId
	NewTitle         *string
	InTree           *bool
	HasTreeOrder     bool
	ParentID         *protocol.NoteId
	SortOrder        int64
	HasExplicitIssue bool
	ExplicitIssueID  *string
	At               int64
}

// UnfurlFetcher executes outbound HTTP GET requests for Unfurler (injectable for tests).
type UnfurlFetcher interface {
	Do(req *http.Request) (*http.Response, error)
}

// Unfurler is an SSRF-guarded, bounded-TTL metadata unfurler for external links in Block Doc notes.
type Unfurler struct {
	mu      sync.Mutex
	clock   core.Clock
	cache   *cache.LRU[string, unfurlCacheEntry]
	fetcher UnfurlFetcher
	enabled bool
}

// AcceptanceBaseDocument creates a fresh acceptance table with one pending standard row per non-empty line in standards.
func AcceptanceBaseDocument(
	preset protocol.AcceptancePreset,
	standards []string,
	spawnIssueRepo *string,
	now int64,
) BaseDocument {
	return acceptanceBaseDocumentImpl(preset, standards, spawnIssueRepo, now)
}

// IsAcceptanceTable reports whether a BaseDocument is an acceptance table.
func IsAcceptanceTable(doc *BaseDocument) bool {
	return isAcceptanceTableImpl(doc)
}

// AcceptanceProgress computes the tally of acceptance rows by verdict.
func AcceptanceProgress(doc *BaseDocument) protocol.AcceptanceProgress {
	return acceptanceProgressImpl(doc)
}

// ApplyAcceptanceMutation applies one add_finding, check_row, or attach_compare mutation onto doc.
func ApplyAcceptanceMutation(doc *BaseDocument, req protocol.IssueAcceptanceRecordInput, now int64) (string, error) {
	return applyAcceptanceMutationImpl(doc, req, now)
}

// ParseBaseDocument parses structure/base.json into a BaseDocument.
func ParseBaseDocument(raw string) (BaseDocument, error) {
	return parseBaseDocumentImpl(raw)
}

// SerializeBaseDocument serializes a BaseDocument to pretty-printed JSON with a trailing newline.
func SerializeBaseDocument(doc *BaseDocument) (string, error) {
	return serializeBaseDocumentImpl(doc)
}

// CellAsText formats any BaseCellValue into a compact display string for previews, sorting, and prompt substitution.
func CellAsText(cell protocol.BaseCellValue) string {
	return cellAsTextImpl(cell)
}

// TextCell constructs a BaseCellValue with tag "text".
func TextCell(v string) protocol.BaseCellValue {
	return textCellImpl(v)
}

// NumberCell constructs a BaseCellValue with tag "number".
func NumberCell(v float64) protocol.BaseCellValue {
	return numberCellImpl(v)
}

// EvaluateRowFormulas evaluates all BaseColumnKindFormula columns in columns against row
// without panicking, populating computed cells on a cloned BaseRow.
func EvaluateRowFormulas(columns []protocol.BaseColumn, row protocol.BaseRow) protocol.BaseRow {
	return evaluateRowFormulasImpl(columns, row)
}

// ProjectBaseViewDoc projects an already-parsed BaseDocument into a BaseViewSnapshot.
func ProjectBaseViewDoc(
	noteID protocol.NoteId,
	doc *BaseDocument,
	req protocol.BaseViewRequest,
) (protocol.BaseViewSnapshot, error) {
	return projectBaseViewDocImpl(noteID, doc, req)
}

// ValidateRowCells validates a complete or merged row cells map against sheet.Columns constraints
// and uniqueness across existingRows. Returns nil when valid.
func ValidateRowCells(
	sheet *protocol.BaseSheet,
	rowID *string,
	cells map[string]protocol.BaseCellValue,
	existingRows []protocol.BaseRow,
) []BaseValidationError {
	return validateRowCellsImpl(sheet, rowID, cells, existingRows)
}

// ParseDocDocument decodes structure/doc.json UTF-8 JSON into a DocDocument.
func ParseDocDocument(raw string) (DocDocument, error) {
	return parseDocDocumentImpl(raw)
}

// DocFromMarkdown converts Markdown text into a DocDocument.
func DocFromMarkdown(md string) DocDocument {
	return docFromMarkdownImpl(md)
}

// DocToMarkdown renders a DocDocument into readable Markdown.
func DocToMarkdown(doc *DocDocument) string {
	return docToMarkdownImpl(doc)
}

// BlockListOrdinals computes ListOrdinals for one sibling slice of DocBlocks.
func BlockListOrdinals(siblings []protocol.DocBlock) []uint32 {
	return blockListOrdinalsImpl(siblings)
}

// CanvasRectToWire converts a canvas.Rect2 to a protocol.CanvasRect.
func CanvasRectToWire(r canvas.Rect2) protocol.CanvasRect {
	return canvasRectToWireImpl(r)
}

// AllocateFrame allocates a guaranteed non-overlapping Frame container on doc.
func AllocateFrame(doc *canvas.BoardDoc, req protocol.NoteCanvasAllocateFrameRequest, generatedID string) (AllocatedFrame, error) {
	return allocateFrameImpl(doc, req, generatedID)
}

// ParseCommentMentions extracts @handle mentions from comment markdown prose.
func ParseCommentMentions(body string) []protocol.ActorRef {
	return parseCommentMentionsImpl(body)
}

// BlocksToMarkdown renders structured DocBlocks into readable Markdown.
func BlocksToMarkdown(blocks []protocol.DocBlock) string {
	return blocksToMarkdownImpl(blocks)
}

// InsertColumnAt inserts a new Column into block at index (no-op when already at 4 columns).
func InsertColumnAt(block *protocol.DocBlock, index int) protocol.DocBlock {
	return insertColumnAtImpl(block, index)
}

// MoveBlockToDropTarget moves draggedID onto target, synthesizing 2-column layouts on ColumnLeft/ColumnRight
// and preventing nested Columns containers.
func MoveBlockToDropTarget(blocks []protocol.DocBlock, draggedID string, target BlockDropTarget) []protocol.DocBlock {
	return moveBlockToDropTargetImpl(blocks, draggedID, target)
}

// SplitBlockAtSelection splits a text block at UTF-16 selection [selStart, selEnd].
func SplitBlockAtSelection(blocks []protocol.DocBlock, blockID string, selStart, selEnd int, newID *string) (*BlocksWithFocus, bool) {
	return splitBlockAtSelectionImpl(blocks, blockID, selStart, selEnd, newID)
}

// MergeBlockBackward performs Backspace at the start of blockID following BackspaceAtStartRule.
func MergeBlockBackward(blocks []protocol.DocBlock, blockID string) (*BlocksWithFocus, bool) {
	return mergeBlockBackwardImpl(blocks, blockID)
}

// ExtractTocEntries extracts heading TOC entries up to maxLevel (clamped to 1..6).
func ExtractTocEntries(blocks []protocol.DocBlock, maxLevel uint8) []TocEntry {
	return extractTocEntriesImpl(blocks, maxLevel)
}

// ComputeSlideIndices returns each PageBreak block ID with its 1-based slide index (starting at 2).
func ComputeSlideIndices(blocks []protocol.DocBlock) []SlideIndexEntry {
	return computeSlideIndicesImpl(blocks)
}

// NeighborBlockID returns the pre-order previous (prev=true) or next (prev=false) block ID relative to currentID.
func NeighborBlockID(blocks []protocol.DocBlock, currentID string, prev bool) (string, bool) {
	return neighborBlockIDImpl(blocks, currentID, prev)
}

// TurnBlockInto converts block into targetType (prose, heading, bulleted, numbered, todo, quote,
// toggle, callout, code, math, diagram). Returns (_, false) for types that should construct a fresh default block.
func TurnBlockInto(block *protocol.DocBlock, targetType string, headingLevel *uint8) (protocol.DocBlock, bool) {
	return turnBlockIntoImpl(block, targetType, headingLevel)
}

// MatchMarkdownInputRule matches Notion-style Markdown prefix shortcuts in a prose block.
// Returns (InputRuleResult, true) when matched. Either Block is set or SpecialDefaultType
// ("svgArtifact", "motionScene", "embed") is set when the caller should construct a rich block.
func MatchMarkdownInputRule(text, blockID string, onEnter bool) (InputRuleResult, bool) {
	return matchMarkdownInputRuleImpl(text, blockID, onEnter)
}

// DetectSlashTrigger detects an active `/query` slash trigger before UTF-16 caretOffset (or end of text when nil).
func DetectSlashTrigger(text string, caretOffset *int) (SlashTrigger, bool) {
	return detectSlashTriggerImpl(text, caretOffset)
}

// WithPrimaryText returns a detached copy, preserving children and block metadata.
func WithPrimaryText(block protocol.DocBlock, text string) protocol.DocBlock {
	return withPrimaryTextImpl(block, text)
}

// ComputeDocMutationOps computes minimal DocMutationOps turning prevBlocks into nextBlocks.
func ComputeDocMutationOps(prevBlocks, nextBlocks []protocol.DocBlock) []protocol.DocMutationOp {
	return computeDocMutationOpsImpl(prevBlocks, nextBlocks)
}

// ApplyDocMutationOps applies a sequence of DocMutationOps to blocks.
func ApplyDocMutationOps(blocks []protocol.DocBlock, ops []protocol.DocMutationOp) []protocol.DocBlock {
	return applyDocMutationOpsImpl(blocks, ops)
}

// TableContentWeights computes proportional content weights per table column, clamped to [4, 40].
func TableContentWeights(headers []string, rows [][]string) []uint32 {
	return tableContentWeightsImpl(headers, rows)
}

// IsNumericTableColumn returns true when at least one cell is non-empty and every non-empty
// body cell in col parses as a sortable number.
func IsNumericTableColumn(rows [][]string, col int) bool {
	return isNumericTableColumnImpl(rows, col)
}

// EffectiveTableAlignment resolves column alignment, right-aligning numeric columns by default.
func EffectiveTableAlignment(align *protocol.ColumnAlign, numeric bool) protocol.ColumnAlign {
	return effectiveTableAlignmentImpl(align, numeric)
}

// ComputeTableColumnWidths computes integer pixel column widths for a table within containerWidth.
func ComputeTableColumnWidths(
	colCount int,
	explicitWidths []float64,
	containerWidth float64,
	minColWidth, defaultColWidth int32,
	contentWeights []float64,
) []int32 {
	return computeTableColumnWidthsImpl(colCount, explicitWidths, containerWidth, minColWidth, defaultColWidth, contentWeights)
}

// ResolveTableRowOrder computes displayed-to-source row index mapping for a sorted table column.
func ResolveTableRowOrder(rows [][]string, colCount int, sortCol *int, descending bool) []uint32 {
	return resolveTableRowOrderImpl(rows, colCount, sortCol, descending)
}

// MutateTableBlock performs pure structural mutations on a Table DocBlock dispatched by op tag
// ("addRow", "insertRowAt", "moveRow", "removeRow", "addColumn", "insertColumnAt", "moveColumn",
// "removeColumn", "updateHeader", "updateCell", "cycleAlignment").
func MutateTableBlock(block *protocol.DocBlock, op string, a, b int32, text *string) protocol.DocBlock {
	return mutateTableBlockImpl(block, op, a, b, text)
}

// NextBlockID generates a unique process-local block ID with the given prefix.
func NextBlockID(prefix string) string {
	return nextBlockIDImpl(prefix)
}

// UTF16ToByte converts a UTF-16 code-unit offset (clamped to s) into a valid UTF-8 byte boundary.
func UTF16ToByte(s string, utf16Offset int) int {
	return uTF16ToByteImpl(s, utf16Offset)
}

// ByteToUTF16 converts a UTF-8 byte index in s into its UTF-16 code-unit offset.
func ByteToUTF16(s string, byteIdx int) int {
	return byteToUTF16Impl(s, byteIdx)
}

// MakeColumn constructs a Column DocBlock with widthRatio 1.0 and either the provided children
// or a single empty Prose block.
func MakeColumn(id *string, children []protocol.DocBlock) protocol.DocBlock {
	return makeColumnImpl(id, children)
}

// CloneBlockWithFreshIDs deep-clones a block tree assigning fresh unique IDs to every node.
func CloneBlockWithFreshIDs(block protocol.DocBlock) protocol.DocBlock {
	return cloneBlockWithFreshIDsImpl(block)
}

// InsertBlockAfter inserts newBlock immediately after afterID (or appends at root if nil/not found).
func InsertBlockAfter(blocks []protocol.DocBlock, afterID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	return insertBlockAfterImpl(blocks, afterID, newBlock)
}

// InsertBlockBefore inserts newBlock immediately before beforeID (or prepends at root if nil/not found).
func InsertBlockBefore(blocks []protocol.DocBlock, beforeID *string, newBlock protocol.DocBlock) []protocol.DocBlock {
	return insertBlockBeforeImpl(blocks, beforeID, newBlock)
}

// FindBlock searches a block tree by ID and returns a pointer to the matching DocBlock.
func FindBlock(blocks []protocol.DocBlock, id string) *protocol.DocBlock {
	return findBlockImpl(blocks, id)
}

// ReplaceBlockByID replaces the block matching id via updater across the tree.
func ReplaceBlockByID(blocks []protocol.DocBlock, id string, updater func(*protocol.DocBlock) protocol.DocBlock) []protocol.DocBlock {
	return replaceBlockByIDImpl(blocks, id, updater)
}

// DeleteBlockByID removes the block matching id from the tree.
func DeleteBlockByID(blocks []protocol.DocBlock, id string) []protocol.DocBlock {
	return deleteBlockByIDImpl(blocks, id)
}

// MoveBlockByID swaps the block matching id one position up or down within its sibling list.
func MoveBlockByID(blocks []protocol.DocBlock, id string, up bool) []protocol.DocBlock {
	return moveBlockByIDImpl(blocks, id, up)
}

// PruneEmptyColumnsContainers removes any Columns container whose Column children are all empty.
func PruneEmptyColumnsContainers(blocks []protocol.DocBlock) []protocol.DocBlock {
	return pruneEmptyColumnsContainersImpl(blocks)
}

// IndentBlock (Tab): id becomes the last child of the sibling right before it (expanding it if folded).
func IndentBlock(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	return indentBlockImpl(blocks, id)
}

// OutdentBlock (Shift-Tab): id leaves its parent and lands immediately after it.
func OutdentBlock(blocks []protocol.DocBlock, id string) ([]protocol.DocBlock, bool) {
	return outdentBlockImpl(blocks, id)
}

// SplitListItem handles Enter in a list item (bulleted, numbered, todo).
func SplitListItem(blocks []protocol.DocBlock, id, beforeText, afterText string, newID *string) (*BlocksWithFocus, bool) {
	return splitListItemImpl(blocks, id, beforeText, afterText, newID)
}

// DocTitleEchoBlockID returns the first block's ID when it is an H1 that repeats title
// (LCS likeness >= 0.8 after stripping inline links and punctuation).
func DocTitleEchoBlockID(title string, blocks []protocol.DocBlock) *string {
	return docTitleEchoBlockIDImpl(title, blocks)
}

// AsAPIError converts any error from internal/note into a *protocol.ApiError.
func AsAPIError(err error) *protocol.ApiError {
	return asApiErrorImpl(err)
}

// RenderDocHTML renders a Block Doc as one self-contained, print-ready HTML page.
func RenderDocHTML(input DocHTMLInput) string {
	return renderDocHTMLImpl(input)
}

// LoadNoteAssets reads all image assets under <noteDir>/asset/ and the optional coverPath as data URIs.
func LoadNoteAssets(noteDir string, coverPath string) (map[string]string, *string) {
	return loadNoteAssetsImpl(noteDir, coverPath)
}

// ExportHTMLFilename returns the canonical export filename `<sanitized_id>_<preset>.html`.
func ExportHTMLFilename(noteID protocol.NoteId, preset protocol.NoteExportPreset) string {
	return exportHTMLFilenameImpl(noteID, preset)
}

// ExportHTMLURL returns the canonical API URL for a note HTML export.
func ExportHTMLURL(noteID protocol.NoteId, preset protocol.NoteExportPreset) string {
	return exportHTMLURLImpl(noteID, preset)
}

// WriteExportHTMLAtomic atomically writes rendered HTML to targetPath (creating parent dirs as needed).
func WriteExportHTMLAtomic(targetPath string, content string) (protocol.NoteExportHtmlResult, error) {
	return writeExportHTMLAtomicImpl(targetPath, content)
}

// IsUserActor reports whether actor represents a human user (rather than an AI agent).
func IsUserActor(actor string) bool {
	return isUserActorImpl(actor)
}

// CommitMetaForMaker constructs crdt.CommitMeta from a Maker identity.
func CommitMetaForMaker(maker Maker, summary *string, at int64) crdt.CommitMeta {
	return commitMetaForMakerImpl(maker, summary, at)
}

// OpenNoteManager creates a Service using default CollabCacheConfig.
func OpenNoteManager(host Host, storage *Storage) *Service {
	return openNoteManagerImpl(host, storage)
}

// MarkdownEntryContent builds the initial entry file content for a note seeded from Markdown.
func MarkdownEntryContent(noteType protocol.NoteType, title, markdown string) string {
	return markdownEntryContentImpl(noteType, title, markdown)
}

// OpenNoteStorage opens or initializes a Storage rooted under homeDir.
func OpenNoteStorage(homeDir string, clock core.Clock) *Storage {
	return openNoteStorageImpl(homeDir, clock)
}

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	return sHA256HexImpl(data)
}

// ValidateImageBytes validates image magic bytes and decodes dimensions (PNG, JPEG, WebP, optional GIF).
func ValidateImageBytes(data []byte, allowGIF bool) (mime string, ext string, width uint32, height uint32, err error) {
	return validateImageBytesImpl(data, allowGIF)
}
