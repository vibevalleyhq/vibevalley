package notes

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
	"vibevalley.dev/vibevalley/pkg/chart"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
	"vibevalley.dev/vibevalley/pkg/motion"
)

// notesTab identifies the active content pane tab inside /notes.
type notesTab string

const (
	notesTabEditor     notesTab = "editor"
	notesTabMarkdown   notesTab = "markdown"
	notesTabBase       notesTab = "base"
	notesTabWhiteboard notesTab = "whiteboard"
	notesTabChart      notesTab = "chart"
	notesTabMotion     notesTab = "motion"
	notesTabLibrary    notesTab = "library"
	notesTabMedia      notesTab = "media"
)

// noteSuggestionItem represents a pending agent/user note_suggestion review banner.
type noteSuggestionItem struct {
	NoteID      string
	ID          string
	Origin      string
	Author      string
	Path        string
	BlockKey    string
	Summary     string
	BeforeText  string
	AfterText   string
	Status      string // "pending" | "accepted" | "rejected"
	AnchorRange *crdt.TextRangeAnchor
}

// noteEntry represents one item in the Notes workbench PageTree.
type noteEntry struct {
	Updated  int64
	Preview  *protocol.NotePreview
	Example  bool
	ID       string
	ParentID string
	Title    string
	NoteType protocol.NoteType
	Icon     string
	Favorite bool
	IsFolder bool
	Default  notesTab
}

type noteTaskItem struct {
	ID      string
	Text    string
	Checked bool
}

type noteOutlineItem struct {
	ID    string
	Title string
	Level int
}

type noteAttachmentItem struct {
	ID        string
	Name      string
	Mime      string
	Size      int64
	LocalPath string
	AssetPath string
}

type noteBacklinkKind string

const (
	noteBacklinkIssue   noteBacklinkKind = "issue"
	noteBacklinkSession noteBacklinkKind = "session"
	noteBacklinkNote    noteBacklinkKind = "note"
)

type noteBacklinkItem struct {
	Kind   noteBacklinkKind
	ID     string
	Number int64
	Title  string
	Status protocol.IssueStatus
}

type softDeletedNote struct {
	TrashID, PrevSel string
	Entry            noteEntry
	Index            int
	Children         []noteEntry
	PrevTab          notesTab
	Canceled         bool
}

type softDeletedNoteFile struct {
	TrashID, NoteID, Content string
	Meta                     protocol.NoteFileMeta
	Index                    int
	Canceled                 bool
}

type localImageHealth struct {
	ResolvedPath, Reason string
	Missing, Checked     bool
}

type notesUXState struct {
	OutlineHidden      bool
	ScrollByNoteID     map[string]float32
	SlashQuery         string
	RenamingNoteID     string
	RenameDraft        *myui.Signal[string]
	MovingNoteID       string
	PendingTrashNotes  map[string]*softDeletedNote
	PendingTrashFiles  map[string]*softDeletedNoteFile
	NextTrashSeq       int
	ImageHealthCache   map[string]localImageHealth
	LastRevealedPath   string
	BacklinksByNoteID  map[string][]noteBacklinkItem
	BacklinksRequested map[string]bool

	// BlockEditor integration state (multi-select, wikilink, lightbox, pins, drag, present, cover focal)
	SelectedBlockIDs  map[string]bool
	SelectionAnchorID string
	DraggingBlockID   string
	DropTargetID      string
	DropTargetEdge    bizblock.DropEdge
	WikilinkMenuOpen  bool
	WikilinkBlockID   string
	WikilinkQuery     string
	LightboxOpen      bool
	LightboxBlockID   string
	LightboxSrc       string
	LightboxCaption   string
	MediaPinsByBlock  map[string][]bizblock.MediaPin
	PresentMode       bool
	PresentSlideIdx   int
	CoverFocalY       float32

	// Inline comments, live selection presence & right review rail state
	BlockBounds        *bizblock.BlockBoundsRegistry
	RailTab            bizblock.CommentRailTab
	CommentsByNote     map[string][]protocol.NoteCommentThread
	RemotePresences    map[string][]protocol.NotePresence
	ServerSuggestions  map[string][]protocol.Suggestion
	ActiveCommentID    string
	ActiveSuggestionID string
	CommentDraft       *bizblock.PendingCommentDraft
	CommentDraftText   *myui.Signal[string]
	CommentReplyText   *myui.Signal[string]
	CaretOffsetByBlock map[string]int
	NextCommentSeq     int
	LastSelPresenceMs  int64
	LastSelBlockID     string
	LastSelStart       uint32
	LastSelEnd         uint32
}

// Page owns all desktop Notes workbench UI state, async RPC tasks, and cross-page callbacks.
type Page struct {
	mu             sync.Mutex
	rev            *myui.Signal[uint64]
	chromeRev      *myui.Signal[uint64]
	docRev         *myui.Signal[uint64]
	coverRev       *myui.Signal[uint64]
	outlineRev     *myui.Signal[uint64]
	overlayRev     *myui.Signal[uint64]
	blockOrderRev  *myui.Signal[uint64]
	lastBlockOrder []string
	blockLayout    *docBlockLayout
	blockRevs      map[string]*myui.Signal[uint64]
	docScroll      *myui.ScrollState

	// Cross-page callbacks wired by Workbench (never import sibling gui/pages/*).

	OnOpenShareCard          func(s *shell.Shell, title, text string)
	OnOpenMarkdownLink       func(s *shell.Shell, url string)
	OnOpenImageLightbox      func(s *shell.Shell, filePath, title string)
	OnDispatchToProjectAgent func(s *shell.Shell, prompt string)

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
	tasks                             *kitcore.TaskGroup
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
	WBCamera        widgets.CameraState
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
	doc := crdt.NewDoc()
	_ = doc.TextInsert("b0", 0, "研发与人事协同总纲：网关高可用与 Q4 入职")
	_ = doc.TextInsert("b1", 0, "本文汇总 core-gateway 双周高可用改造与 12 月首批新员工集中入职的跨团队排期；核心鉴权方案与入职协同单已在下方关联。")
	_, _ = doc.Commit(crdt.CommitMeta{
		Author: "human",
		Origin: "human:initial",
		At:     1700000001000,
	})

	agentName := "codex-agent"
	summary := "补充新人社保公积金转移时间与补充医保说明"
	_ = doc.TextInsert("b2", 0, "请研发同事在周四 20:00 前合并网关防重放 PR；全员 11 月差旅报销与异常考勤单据于 25 日 18:00 截单。")
	_, _ = doc.Commit(crdt.CommitMeta{
		Author:  "agent",
		Agent:   &agentName,
		Origin:  "agent:turn-42",
		Summary: &summary,
		At:      1700000002000,
	})

	anchor, anchorErr := doc.AnchorTextRange("b1", 0, len("本文汇总 core-gateway 双周高可用改造"))
	var anchorPtr *crdt.TextRangeAnchor
	if anchorErr == nil {
		anchorPtr = &anchor
	}

	st := &Page{
		rev:           myui.NewSignal(uint64(0)),
		chromeRev:     myui.NewSignal(uint64(0)),
		docRev:        myui.NewSignal(uint64(0)),
		coverRev:      myui.NewSignal(uint64(0)),
		outlineRev:    myui.NewSignal(uint64(0)),
		overlayRev:    myui.NewSignal(uint64(0)),
		blockOrderRev: myui.NewSignal(uint64(0)),
		blockRevs:     make(map[string]*myui.Signal[uint64]),
		docScroll:     myui.NewScrollState(),
		Entries: []noteEntry{
			{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Icon: "notes", Favorite: true, Default: notesTabEditor},
			{ID: "note-oauth", ParentID: "note-arch", Title: "OAuth2 令牌轮换与接口限流设计规范", NoteType: protocol.NoteTypeDoc, Icon: "notes", Favorite: true, Default: notesTabEditor},
			{ID: "note-onboard", ParentID: "note-arch", Title: "12 月新员工首周入职与开发环境指引", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-expense", ParentID: "note-arch", Title: "月度差旅报销、考勤折算与补贴细则", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-doc-regression", Title: "Doc 原语双主题回归样板", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-review", Title: "控制台审批台视觉标注评审", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-tracker", Title: "Q4 研发交付与人事行政重点台账", NoteType: protocol.NoteTypeBase, Icon: "catalog", Favorite: true, Default: notesTabBase},
			{ID: "note-recruit-base", Title: "2026 秋招候选人面试与 Offer 进度", NoteType: protocol.NoteTypeBase, Icon: "catalog", Default: notesTabBase},
			{ID: "note-accept", Title: "控制台审批台走查清单 Base", NoteType: protocol.NoteTypeBase, Icon: "catalog", Favorite: true, Default: notesTabBase},
			{ID: "note-canvas", Title: "网关高并发鉴权与主从容灾架构白板", NoteType: protocol.NoteTypeCanvas, Icon: "idea", Default: notesTabWhiteboard},
			{ID: "note-onboard-canvas", Title: "2026 秋招审批与 12 月新员工入职流", NoteType: protocol.NoteTypeCanvas, Icon: "idea", Default: notesTabWhiteboard},
			{ID: "note-weekly-rec", Title: "跨部门周会实录：网关压测与入职排期", NoteType: protocol.NoteTypeDoc, Icon: "video", Default: notesTabMedia},
			{ID: "note-metrics", Title: "2026 年度 360 绩效互评与效能图表", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabChart},
			{ID: "note-motion", Title: "本周版本封板与行政采购周会纪要", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabMotion},
		},
		SelectedNoteID:     myui.NewSignal("note-arch"),
		SearchQuery:        myui.NewSignal(""),
		TreeCollapsed:      make(map[string]bool),
		ActiveTab:          notesTabEditor,
		ActiveOutline:      "sec-overview",
		TocExpanded:        false,
		ToggleExpanded:     false,
		CoverWorld:         newNotesCoverWorld(),
		CoverSurface:       engine.NewSurface(),
		CoverPreset:        "preset:morning",
		ActiveVersion:      1,
		EditDraft:          myui.NewSignal(""),
		pendingCaret:       -1,
		tableCellDraft:     myui.NewSignal(""),
		BaseEmbedFilter:    myui.NewSignal(""),
		MotionBlockPlaying: make(map[string]bool),
		CoverCustomInput:   myui.NewSignal(""),
		UnfurlURL:          myui.NewSignal(""),
		AssetPathInput:     myui.NewSignal(""),
		FileEditorDraft:    myui.NewSignal(""),
		NewFilePathInput:   myui.NewSignal("structure/extra.md"),
		NextBlockSeq:       10,
		Tasks: []noteTaskItem{
			{ID: "t1", Text: "完成 14 位秋招终面评议与 9 份正式 Offer 签发归档", Checked: true},
			{ID: "t2", Text: "周五前联调 429 退避横幅并验收首批 6 位新人笔记本序列号", Checked: false},
		},
		NextNoteSeq: 1,
		CRDT:        doc,
		BlockKeys:   []string{"b0", "b1", "b2"},
		Suggestions: []noteSuggestionItem{
			{
				ID:          "sug-1",
				NoteID:      "note-arch",
				Origin:      "agent:suggestion-1",
				Author:      "user",
				Path:        "structure/doc.json",
				BlockKey:    "b1",
				Summary:     "补充新人社保公积金转移时间与补充医保说明",
				BeforeText:  "本文汇总 core-gateway 双周高可用改造",
				AfterText:   "本文汇总 core-gateway 双周高可用改造（含社保公积金与补充医保说明）",
				Status:      "pending",
				AnchorRange: anchorPtr,
			},
		},
		LastAgentOrig:  "agent:turn-42",
		LogicalClock:   1700000003000,
		BaseDocs:       defaultBaseDocuments(),
		BaseViewKind:   protocol.BaseViewKindTable,
		BaseSelectedID: myui.NewSignal(""),
		BaseError:      myui.NewSignal(""), BaseOptions: myui.NewSignal(""), BaseEditDraft: myui.NewSignal(""),
		BaseNewColName:  myui.NewSignal(""),
		BaseNewColKind:  protocol.BaseColumnKindText,
		BaseFilterQuery: myui.NewSignal(""),
		WBCtrl:          newDefaultWhiteboardController(),
		WBCamera:        widgets.DefaultCameraState(),

		ChartSpec:        defaultNotesChartSpec(),
		MotionProject:    defaultNotesMotionProject(),
		MotionTimeSecs:   0.65,
		LibraryCategory:  "all",
		MediaSubTab:      "records",
		MediaSelectedPin: 1,
	}
	for i := range st.Entries {
		st.Entries[i].Example = true
	}
	return st
}

// Close shuts down background RPC tasks and releases GPU cover surfaces owned by the Notes page.
func (st *Page) Close() {
	if st == nil {
		return
	}
	st.mu.Lock()
	tg := st.tasks
	st.tasks = nil
	if st.CoverSurface != nil {
		st.CoverSurface.Release()
		st.CoverSurface = nil
	}
	if st.recording.player != nil {
		st.recording.player.Close()
		st.recording = meetingRecording{}
	}
	if st.MotionProject != nil {
		st.MotionProject.Close()
		st.MotionProject = nil
	}
	st.mu.Unlock()
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

// OpenLibrary switches /notes into the 4-column "全部最近" Notes Library Gallery view.
func (st *Page) OpenLibrary(s *shell.Shell) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.ActiveTab = notesTabLibrary
	st.LibraryCategory = "all"
	st.FavoritesOnly = false
	st.mu.Unlock()
	st.markViewDirty(s)
}

// OpenMediaRecord selects the seeded Media-Note ("跨部门周会实录：网关压测与入职排期") and opens the Media-Note view.
func (st *Page) OpenMediaRecord(s *shell.Shell) {
	if st == nil {
		return
	}
	st.SelectedNoteID.Set("note-weekly-rec")
	st.mu.Lock()
	st.ActiveTab = notesTabMedia
	if st.MediaSubTab == "" {
		st.MediaSubTab = "records"
	}
	st.mu.Unlock()
	st.markViewDirty(s)
}

// BumpDoc triggers a document-scoped reactive refresh without bumping Shell.Rev or Shell.ChromeRev.
func (st *Page) BumpDoc(s *shell.Shell) {
	if st == nil {
		return
	}
	st.bumpDoc(s)
}

func (st *Page) dismissNoteDrawersLocked() {
	st.FilesDrawerOpen = false
	st.HistoryOpen = false
	st.ConfirmDeleteFilePath = ""
}

// OpenFilesDrawer seeds and opens the note files drawer (used by integration tests and external callers).
func (st *Page) OpenFilesDrawer(files []protocol.NoteFileMeta, selectedPath, draft string) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.HistoryOpen = false
	st.FilesDrawerOpen = true
	st.NoteFiles = append([]protocol.NoteFileMeta(nil), files...)
	st.SelectedFilePath = selectedPath
	st.FileOpError = ""
	st.mu.Unlock()
	if st.FileEditorDraft != nil {
		st.FileEditorDraft.Set(draft)
	}
}

// FilesDrawerSnapshot returns a thread-safe summary of the note files drawer state.
func (st *Page) FilesDrawerSnapshot() (fileCount int, selectedPath, opErr, draft string) {
	if st == nil {
		return 0, "", "", ""
	}
	st.mu.Lock()
	fileCount = len(st.NoteFiles)
	selectedPath = st.SelectedFilePath
	opErr = st.FileOpError
	st.mu.Unlock()
	if st.FileEditorDraft != nil {
		draft = st.FileEditorDraft.Get()
	}
	return fileCount, selectedPath, opErr, draft
}

func (st *Page) ensureSignalsInitialized() {
	st.mu.Lock()
	if st.rev == nil {
		st.rev = myui.NewSignal(uint64(0))
	}
	if st.chromeRev == nil {
		st.chromeRev = myui.NewSignal(uint64(0))
	}
	if st.docRev == nil {
		st.docRev = myui.NewSignal(uint64(0))
	}
	if st.overlayRev == nil {
		st.overlayRev = myui.NewSignal(uint64(0))
	}
	if st.docScroll == nil {
		st.docScroll = myui.NewScrollState()
	}
	if st.tableCellDraft == nil {
		st.tableCellDraft = myui.NewSignal("")
	}
	if st.newMenuSig == nil {
		st.newMenuSig = myui.NewSignal(false)
	}
	if st.moreMenuSig == nil {
		st.moreMenuSig = myui.NewSignal(false)
	}
	if st.backlinksSig == nil {
		st.backlinksSig = myui.NewSignal(false)
	}
	if st.coverPickerSig == nil {
		st.coverPickerSig = myui.NewSignal(false)
	}
	if st.baseSortOpen == nil {
		st.baseSortOpen = myui.NewSignal(false)
	}
	if st.baseAddColSig == nil {
		st.baseAddColSig = myui.NewSignal(false)
	}
	if st.wbTemplateSig == nil {
		st.wbTemplateSig = myui.NewSignal(false)
	}
	st.mu.Unlock()
}

func (st *Page) uxLocked() *notesUXState {
	if st.ux == nil {
		st.ux = &notesUXState{
			CoverFocalY:        0.5,
			ScrollByNoteID:     make(map[string]float32),
			RenameDraft:        myui.NewSignal(""),
			PendingTrashNotes:  make(map[string]*softDeletedNote),
			PendingTrashFiles:  make(map[string]*softDeletedNoteFile),
			ImageHealthCache:   make(map[string]localImageHealth),
			BacklinksByNoteID:  make(map[string][]noteBacklinkItem),
			BacklinksRequested: make(map[string]bool),
		}
	}
	if st.ux.RenameDraft == nil {
		st.ux.RenameDraft = myui.NewSignal("")
	}
	if st.ux.BlockBounds == nil {
		st.ux.BlockBounds = bizblock.NewBlockBoundsRegistry()
	}
	if st.ux.CommentsByNote == nil {
		st.ux.CommentsByNote = make(map[string][]protocol.NoteCommentThread)
	}
	if st.ux.RemotePresences == nil {
		st.ux.RemotePresences = make(map[string][]protocol.NotePresence)
	}
	if st.ux.ServerSuggestions == nil {
		st.ux.ServerSuggestions = make(map[string][]protocol.Suggestion)
	}
	if st.ux.CommentDraftText == nil {
		st.ux.CommentDraftText = myui.NewSignal("")
	}
	if st.ux.CommentReplyText == nil {
		st.ux.CommentReplyText = myui.NewSignal("")
	}
	if st.ux.CaretOffsetByBlock == nil {
		st.ux.CaretOffsetByBlock = make(map[string]int)
	}
	return st.ux
}

func (st *Page) nextClockLocked() int64 {
	st.LogicalClock += 1000
	return st.LogicalClock
}

func notesIsEn(s *shell.Shell) bool { return s != nil && s.Locale == protocol.LocaleEn }

func nfTruncateRunes(s string, maxRunes int) string {
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(rs[:maxRunes-1]) + "…"
}

func formatCount(n int) string { return fmt.Sprintf("%d", n) }

// extractSelectedText reads the currently highlighted text inside a Selectable container.

func shareMenuLabel(s *shell.Shell) string {
	if notesIsEn(s) {
		return "Create VibeValley Share Card…"
	}
	return "生成 VibeValley 分享卡片…"
}

func bumpSignal(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Peek() + 1)
	}
}

func (st *Page) blockRevSignal(blockID string) *myui.Signal[uint64] {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.blockRevs == nil {
		st.blockRevs = make(map[string]*myui.Signal[uint64])
	}
	sig, ok := st.blockRevs[blockID]
	if !ok {
		sig = myui.NewSignal(uint64(0))
		st.blockRevs[blockID] = sig
	}
	return sig
}

func findTopLevelBlockID(blocks []protocol.DocBlock, targetID string) string {
	if targetID == "" {
		return ""
	}
	for i := range blocks {
		if blocks[i].ID == targetID {
			return targetID
		}
		if blocks[i].Children != nil && note.FindBlock(*blocks[i].Children, targetID) != nil {
			return blocks[i].ID
		}
	}
	return targetID
}

func (st *Page) syncBlockOrder() {
	if st.blockOrderRev == nil {
		return
	}
	st.mu.Lock()
	st.blockLayout = nil
	ids := make([]string, len(st.DocBlocks))
	for i := range st.DocBlocks {
		ids[i] = st.DocBlocks[i].ID
	}
	changed := !slices.Equal(st.lastBlockOrder, ids)
	if changed {
		st.lastBlockOrder = ids
	}
	st.mu.Unlock()
	if changed {
		bumpSignal(st.blockOrderRev)
	}
}

func (st *Page) bumpAllMountedBlocks() {
	st.mu.Lock()
	sigs := make([]*myui.Signal[uint64], 0, len(st.blockRevs))
	for _, sig := range st.blockRevs {
		sigs = append(sigs, sig)
	}
	st.mu.Unlock()
	for _, sig := range sigs {
		bumpSignal(sig)
	}
}

func (st *Page) markViewDirty(s *shell.Shell) {
	st.ensureSignalsInitialized()
	st.syncBlockOrder()
	st.bumpAllMountedBlocks()
	s.BumpLocal(st.rev, st.chromeRev, st.docRev, st.coverRev, st.outlineRev, st.overlayRev)
}

func (st *Page) bumpChrome(s *shell.Shell) {
	st.ensureSignalsInitialized()
	s.BumpLocal(st.chromeRev, st.rev)
}

func (st *Page) bumpDoc(s *shell.Shell) {
	st.ensureSignalsInitialized()
	st.syncBlockOrder()
	st.bumpAllMountedBlocks()
	s.BumpLocal(st.docRev, st.outlineRev, st.overlayRev)
}

// bumpBlock refreshes only the specified block(s) without rebuilding the scroll
// container, 3D cover banner, outline rail, overlays, or sidebar/topbar chrome.
func (st *Page) bumpBlock(s *shell.Shell, blockIDs ...string) {
	st.syncBlockOrder()
	st.mu.Lock()
	seen := make(map[string]struct{}, len(blockIDs))
	sigs := make([]*myui.Signal[uint64], 0, len(blockIDs))
	if st.blockRevs == nil {
		st.blockRevs = make(map[string]*myui.Signal[uint64])
	}
	for _, rawID := range blockIDs {
		if rawID == "" {
			continue
		}
		topID := findTopLevelBlockID(st.DocBlocks, rawID)
		if _, dup := seen[topID]; dup {
			continue
		}
		seen[topID] = struct{}{}
		sig, ok := st.blockRevs[topID]
		if !ok {
			sig = myui.NewSignal(uint64(0))
			st.blockRevs[topID] = sig
		}
		sigs = append(sigs, sig)
	}
	st.mu.Unlock()
	for _, sig := range sigs {
		bumpSignal(sig)
	}
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *Page) bumpOverlay(s *shell.Shell) {
	bumpSignal(st.overlayRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

type noteNotice struct {
	noteID, message string
	retry           func()
}

func (st *Page) showNotice(s *shell.Shell, noteID, message string, retry func()) {
	st.mu.Lock()
	st.notice = noteNotice{noteID, message, retry}
	st.LastStatusMsg = message
	st.mu.Unlock()
	st.bumpChrome(s)
}

func (st *Page) renderNotice(p design.Palette, s *shell.Shell, noteID string) {
	st.mu.Lock()
	n := st.notice
	st.mu.Unlock()
	if n.noteID != noteID || n.message == "" {
		return
	}
	myui.Row().Label("notes-notice").Style(style.Position(style.Absolute), style.Bottom(12), style.Left(16), style.Right(16), style.ZIndex(28), style.Radius(design.DefaultRadii.MD), style.BorderWidth(1), style.BorderColor(p.Line), style.Background(p.Elevated), style.Padding(6, 12), style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		design.Text(n.message, design.RoleBody, p, style.Grow(1), style.MinWidth(0))
		if n.retry != nil {
			design.ActionButton(locales.ChatRetry(), design.ButtonSecondary, p).Label("notes-notice-retry").OnClick(n.retry)
		}
		design.IconButton("close", locales.CommonClose(), false, p).Label("notes-notice-close").OnClick(func() { st.showNotice(s, noteID, "", nil) })
	})
}

func newNotesCoverWorld() *engine.World {
	w := engine.NewDemoWorld()
	w.TimeOfDay = engine.TimeDawn
	w.SimTime = 12.0
	return w
}

func noteEntryIconName(e noteEntry) string {
	if e.Icon != "" && design.HasIcon(e.Icon) {
		return e.Icon
	}
	switch e.NoteType {
	case protocol.NoteTypeBase:
		return "catalog"
	case protocol.NoteTypeCanvas:
		return "idea"
	default:
		return "notes"
	}
}

func noteEntryFromProtocol(n protocol.Note) noteEntry {
	tab := notesTabEditor
	icon := "notes"
	switch n.NoteType {
	case protocol.NoteTypeBase:
		tab = notesTabBase
		icon = "catalog"
	case protocol.NoteTypeCanvas:
		tab = notesTabWhiteboard
		icon = "idea"
	case protocol.NoteTypeMedia:
		icon = "video"
	}
	parentID := ""
	if n.ParentId != nil {
		parentID = string(*n.ParentId)
	}
	return noteEntry{
		ID:      string(n.ID),
		Updated: max(n.At, n.Updated), Preview: n.Preview,
		ParentID: parentID,
		Title:    n.Title,
		NoteType: n.NoteType,
		Icon:     icon,
		Default:  tab,
	}
}

func (st *Page) selectedEntryLocked() noteEntry {
	sel := st.SelectedNoteID.Get()
	for _, e := range st.Entries {
		if e.ID == sel {
			return e
		}
	}
	if len(st.Entries) > 0 {
		return st.Entries[0]
	}
	if st.ServerSynced {
		return noteEntry{Default: notesTabEditor}
	}
	return noteEntry{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor}
}

func (st *Page) currentMarkdownLocked() string {
	if st.LoadedCustomDoc || st.ServerSynced {
		return note.BlocksToMarkdown(st.DocBlocks)
	}
	var b strings.Builder
	for idx, key := range st.BlockKeys {
		txt, ok := st.CRDT.TextGet(key)
		if !ok || strings.TrimSpace(txt) == "" {
			continue
		}
		if idx == 0 {
			b.WriteString("# ")
			b.WriteString(txt)
			b.WriteString("\n\n")
		} else {
			b.WriteString(txt)
			b.WriteString("\n\n")
		}
	}
	b.WriteString("## 工程指标基线与人事服务 SLA\n\n")
	b.WriteString("> 让系统可观测、让流程少卡点——研发网关稳在毫秒级，新人第一天下午就能把代码跑起来。\n\n")
	b.WriteString("- [x] 完成 14 位秋招终面评议与 9 份正式 Offer 签发归档\n")
	b.WriteString("- [ ] 周五前联调 429 退避横幅并验收首批 6 位新人笔记本序列号\n")
	return b.String()
}

type notesChromeSnap struct {
	activeEntry     noteEntry
	activeTab       notesTab
	activeVersion   int64
	favOnly         bool
	searchOpen      bool
	slashMenuOpen   bool
	historyOpen     bool
	unfurlOpen      bool
	assetPanelOpen  bool
	filesDrawerOpen bool
	entries         []noteEntry
	collapsed       map[string]bool
	pendingSugs     []noteSuggestionItem
	savingInFlight  bool
	editDirty       bool
	lastSavedSeq    uint64
	lastEditError   string
}

type notesDocSnap struct {
	activeEntry    noteEntry
	activeTab      notesTab
	entries        []noteEntry
	tasks          []noteTaskItem
	activeOutline  string
	tocExpanded    bool
	toggleExpanded bool
	b0Text         string
	b1Text         string
	b2Text         string
	mdSource       string
	chartSpec      chart.ChartSpec
	motionProject  *motion.Project
	motionTime     float64
	motionPlaying  bool
	pendingSugs    []noteSuggestionItem
}

func (st *Page) snapshotNotesChrome() notesChromeSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	collapsed := make(map[string]bool, len(st.TreeCollapsed))
	maps.Copy(collapsed, st.TreeCollapsed)
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if sug.NoteID != st.SelectedNoteID.Peek() || st.ServerSynced && sug.ID == "sug-1" {
			continue
		}
		if sug.Status == "pending" {
			pending = append(pending, sug)
		}
	}
	return notesChromeSnap{
		activeEntry:     st.selectedEntryLocked(),
		activeTab:       st.ActiveTab,
		activeVersion:   max(st.ActiveVersion, 1),
		favOnly:         st.FavoritesOnly,
		searchOpen:      st.SearchOpen,
		slashMenuOpen:   st.SlashMenuOpen,
		historyOpen:     st.HistoryOpen,
		unfurlOpen:      st.UnfurlOpen,
		assetPanelOpen:  st.AssetPanelOpen,
		filesDrawerOpen: st.FilesDrawerOpen,
		entries:         append([]noteEntry(nil), st.Entries...),
		collapsed:       collapsed,
		pendingSugs:     pending,
		savingInFlight:  st.docSave.Saving(),
		editDirty:       st.docSave.Dirty(),
		lastSavedSeq:    st.docSave.SavedSeq,
		lastEditError:   st.docSave.LastErr,
	}
}

func (st *Page) snapshotNotesDoc() notesDocSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	b0Text, _ := st.CRDT.TextGet("b0")
	b1Text, _ := st.CRDT.TextGet("b1")
	b2Text, _ := st.CRDT.TextGet("b2")
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if sug.NoteID != st.SelectedNoteID.Peek() || st.ServerSynced && sug.ID == "sug-1" {
			continue
		}
		if sug.Status == "pending" {
			pending = append(pending, sug)
		}
	}
	md := ""
	if st.ActiveTab == notesTabMarkdown {
		md = st.currentMarkdownLocked()
	}
	return notesDocSnap{
		activeEntry:    st.selectedEntryLocked(),
		activeTab:      st.ActiveTab,
		entries:        append([]noteEntry(nil), st.Entries...),
		tasks:          append([]noteTaskItem(nil), st.Tasks...),
		activeOutline:  st.ActiveOutline,
		tocExpanded:    st.TocExpanded,
		toggleExpanded: st.ToggleExpanded,
		b0Text:         b0Text,
		b1Text:         b1Text,
		b2Text:         b2Text,
		mdSource:       md,
		chartSpec:      st.ChartSpec,
		motionProject:  st.MotionProject,
		motionTime:     st.MotionTimeSecs,
		motionPlaying:  st.MotionPlaying,
		pendingSugs:    pending,
	}
}

func defaultNotesChartSpec() chart.ChartSpec {
	title := "网关压测与协同流水线 P50 / P99 耗时 (ms)"
	subtitle := "core-gateway · 1,500 QPS 稳态基线"
	w, h := 620.0, 280.0
	cr := 4.0
	c1, c2 := "#4D7A2A", "#D96B27"
	return chart.ChartSpec{
		Title:    &title,
		Subtitle: &subtitle,
		Width:    &w,
		Height:   &h,
		Legend:   chart.LegendTop,
		Kind: chart.ChartKind{
			Type: chart.ChartTypeBar,
			Bar: &chart.BarSpec{
				Categories: []string{"鉴权", "限流", "刷新锁", "文档同步", "入职流"},
				Series: []chart.BarSeries{
					{
						Name:  "P50",
						Data:  []*float64{new(1.8), new(2.4), new(3.1), new(2.0), new(1.5)},
						Color: &c1,
					},
					{
						Name:  "P99",
						Data:  []*float64{new(4.2), new(5.6), new(6.4), new(4.8), new(3.4)},
						Color: &c2,
					},
				},
				ShowValues:   true,
				CornerRadius: &cr,
			},
		},
	}
}

const defaultNotesMotionTSX = `import { defineMotion, scene, Box, Text, ref } from "vv:motion"

const preview = scene("preview", { duration: 2.0 }, ({ tl }) => {
  const orb = ref()
  tl.to(orb, { y: -14, opacity: 1 }, { dur: 1 })
    .to(orb, { y: 14, opacity: 0.56 }, { dur: 1 })
  return (
  <Box id="card" dir="row" w={440} h={148} pad={24} gap={18} radius={14} fill="#FFFFFF" stroke="#4D7A2A" lineWidth={2} align="center">
    <Box id="orb" ref={orb} y={14} opacity={0.56} w={52} h={52} radius={26} fill="#4D7A2A" />
    <Box dir="col" w={322} gap={6}>
      <Text id="headline" size={18} color="#1E201E">VibeValley Motion Stage</Text>
      <Text id="subline" w={268} h={36} wrap={true} size={12} color="#646964">Declarative TSX motion preview mounted in MotionHost</Text>
    </Box>
  </Box>
  )
})

export default defineMotion({
  title: "Notes Motion Preview",
  width: 520,
  height: 220,
  fps: 60,
  background: "#F9F7F2",
  scenes: [preview],
})
`

func defaultNotesMotionProject() *motion.Project {
	proj, err := motion.CompileProjectSource(context.Background(), "", "notes-preview.tsx", defaultNotesMotionTSX)
	if err != nil {
		return nil
	}
	return proj
}
