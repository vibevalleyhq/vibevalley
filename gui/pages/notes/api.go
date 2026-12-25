package notes

import (
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/crdt"
	"vibevalley.dev/vibevalley/pkg/motion"
)

// DocSavePhase is the L2 mutually exclusive document persistence phase derived from DocSaveMachine L1 facts.
type DocSavePhase uint8

const (
	DocSaveClean DocSavePhase = iota
	DocSaveDirty
	DocSaveSaving
	DocSaveFailed
)

// DocSaveMachine holds the L1 monotonic revision and active-RPC facts for Notes document persistence.
// L2 flags (Dirty, Saving, Phase) are purely derived so concurrent edits or cancellations while an RPC
// is in flight can never leak a stuck "Saving..." state or prematurely clear newer unsaved edits.
type DocSaveMachine struct {
	LocalRev uint64
	CleanRev uint64
	SavedSeq uint64
	InFlight int
	LastErr  string
}

// Page owns all desktop Notes workbench UI state, async RPC tasks, and cross-page callbacks
// on the MyGo main thread with zero mutexes.
type Page struct {
	chromeRev   *myui.Signal[uint64]
	docRev      *myui.Signal[uint64]
	overlayRev  *myui.Signal[uint64]
	blockLayout *docBlockLayout
	blockRevs   map[string]*myui.Signal[uint64]
	docScroll   *myui.ScrollState

	// PageTree hierarchy & filtering
	Entries        []noteEntry
	SelectedNoteID *myui.Signal[string]
	SearchQuery    *myui.Signal[string]
	SearchOpen     bool
	FavoritesOnly  bool
	TreeCollapsed  map[string]bool
	ActiveTab      notesTab
	ActiveOutline  string
	TocExpanded    bool
	ToggleExpanded bool
	Tasks          []noteTaskItem
	NextNoteSeq    int
	CoverWorld     *engine.World
	CoverSurface   *engine.Surface
	CoverPreset    string
	CoverCleared   bool
	CoverCustom    string

	// Server-synced metadata, version & real editable doc blocks
	bootstrapped                      bool
	loading                           bool
	lastSubRoute                      string
	noteLoadID                        string
	ServerSynced                      bool
	ActiveNote                        *protocol.Note
	ActiveVersion                     int64
	DocBlocks                         []protocol.DocBlock
	lastPersistedBlocks               []protocol.DocBlock
	pendingWrite                      *docWrite
	LoadedCustomDoc                   bool
	EditingBlockID                    string
	EditDraft                         *myui.Signal[string]
	pendingCaret                      int
	docSave                           DocSaveMachine
	editingTableCell                  string
	tableCellDraft                    *myui.Signal[string]
	NextBlockSeq                      int
	MentionMenuOpen, BlockActionsOpen bool
	MentionMenuIdx                    int
	BaseEmbedFilter                   *myui.Signal[string]
	MotionBlockPlaying                map[string]bool

	// Block-document Undo/Redo stacks (max 50 entries, VV-071)
	docUndoStack [][]protocol.DocBlock
	docRedoStack [][]protocol.DocBlock

	// Single-source Track 1 Popover & Drawer signals (all false by default to preserve 1440x900 visual parity)
	newMenuSig            *myui.Signal[bool]
	moreMenuSig           *myui.Signal[bool]
	backlinksSig          *myui.Signal[bool]
	coverPickerSig        *myui.Signal[bool]
	baseSortOpen          *myui.Signal[bool]
	baseAddColSig         *myui.Signal[bool]
	wbTemplateSig         *myui.Signal[bool]
	CoverCustomInput      *myui.Signal[string]
	SlashMenuOpen         bool
	SlashMenuIdx          int
	SlashAfterBlockID     string
	HistoryOpen           bool
	HistoryEntries        []protocol.NoteHistoryEntry
	HistorySelected       string
	HistoryPreview        *protocol.NoteHistoryPreviewResult
	UnfurlOpen            bool
	UnfurlURL             *myui.Signal[string]
	UnfurlResults         []protocol.EmbedMeta
	AssetPanelOpen        bool
	assetAnchor           string
	AssetPathInput        *myui.Signal[string]
	AssetSetAsCover       bool
	Attachments           []noteAttachmentItem
	FilesDrawerOpen       bool
	NoteFiles             []protocol.NoteFileMeta
	SelectedFilePath      string
	ConfirmDeleteFilePath string
	FileOpError           string
	FileEditorDraft       *myui.Signal[string]
	NewFilePathInput      *myui.Signal[string]
	ExportResult          *protocol.NoteExportHtmlResult
	LastPresenceBlock     string
	PresenceUpdates       int

	// Collaborative CRDT document
	CRDT                     *crdt.Doc
	BlockKeys                []string
	notice                   noteNotice
	Suggestions              []noteSuggestionItem
	LastAgentOrig            string
	embedSource, embedTarget string
	LastUndoCount            int
	LastStatusMsg            string
	LogicalClock             int64

	// Base 4-view state
	BaseDocs         map[string]*note.BaseDocument
	BaseViewKind     protocol.BaseViewKind
	BaseSelectedID   *myui.Signal[string]
	BaseOptions      *myui.Signal[string]
	BaseError        *myui.Signal[string]
	baseFocusPending bool
	baseRevealRow    string
	BaseEditRowID    string
	BaseEditColID    string
	BaseEditDraft    *myui.Signal[string]
	BaseNewColName   *myui.Signal[string]
	BaseNewColKind   protocol.BaseColumnKind
	BaseFilterQuery  *myui.Signal[string]
	BaseSortColID    string
	BaseSortDesc     bool
	BaseGroupByCol   string

	// Embedded whiteboard state
	WBCtrl          *wb.WhiteboardController
	WBCamera        design.CameraState
	WBGuidance      wb.CanvasGuidance
	WBFollowActive  bool
	WBInteracting   bool
	wbHideMap       bool
	wbEdit          *wb.InlineEditTarget
	wbTitle, wbBody *myui.Signal[string]
	wbFocus         bool
	WBLastTemplate  protocol.WhiteboardMeetingTemplateId

	// Inline Chart & Motion preview specs
	ChartSpec      chart.ChartSpec
	MotionProject  *motion.Project
	MotionTimeSecs float64
	MotionPlaying  bool

	// Notes Library Gallery ("全部最近") & Media-Note ("媒体记录") state
	LibraryCategory                                               string
	MediaSubTab                                                   string
	recording                                                     meetingRecording
	MediaHideAnnotations, MediaUnresolvedOnly, MediaBoxSelectMode bool
	MediaSelectedPin                                              int
	ux                                                            *notesUXState
}

// New constructs a Notes workbench page initialized with seeded documents, CRDT, Base, and Whiteboard state.
func New() *Page {
	return newPage()
}
