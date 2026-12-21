// Package notes implements the desktop Notes workbench page (PageTree, block doc editor,
// CRDT collaborative suggestions, Base 4-views, embedded Whiteboard, Chart/Motion previews,
// Notes Library gallery, Media-Note records, backlinks, and file/history drawers).
// All UI state lives on the MyGo main thread using Solid-2 Stores and Signals with zero mutexes.
package notes

import (
	"context"
	"fmt"
	"time"

	myui "github.com/egoist/mygo/ui"
	bizblock "vibevalley.dev/vibevalley/gui/components/blockeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
	"vibevalley.dev/vibevalley/pkg/crdt"
	"vibevalley.dev/vibevalley/pkg/motion"

	wb "vibevalley.dev/vibevalley/pkg/canvas"
)

var opAttachmentFile = protocol.Define[protocol.AttachmentFileInput, protocol.AttachmentFile](
	0,
	protocol.NativeEndpointAttachmentFile.Spec(),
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

// Page owns all desktop Notes workbench UI state, async RPC tasks, and cross-page callbacks
// on the MyGo main thread with zero mutexes.
type Page struct {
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

	OnOpenShareCard     func(s *state.App, title, text string)
	OnOpenMarkdownLink  func(s *state.App, url string)
	OnOpenImageLightbox func(s *state.App, filePath, title string)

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
		WBCamera:        design.DefaultCameraState(),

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
	if tg != nil {
		_ = tg.Shutdown(time.Second)
	}
}

func (st *Page) runOnMain(s *state.App, fn func()) {
	if fn == nil {
		return
	}
	if s != nil {
		s.UpdateOnMain(fn)
		return
	}
	fn()
}

func (st *Page) callRPC[Req, Resp any](
	s *state.App,
	name string,
	timeout time.Duration,
	op protocol.Descriptor[Req, Resp],
	req Req,
	onDone func(Resp, error),
) {
	if s == nil || s.Bridge == nil {
		return
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if !s.IsAppRunning() || !s.HasLiveWindow() {
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			onDone(resp, err)
		}
		return
	}
	st.ensureTasksLocked().Go("notes-"+name, func(parentCtx context.Context) {
		ctx, cancel := context.WithTimeout(parentCtx, timeout)
		resp, err := s.Bridge.Call(ctx, op, req)
		cancel()
		if onDone != nil {
			s.UpdateOnMain(func() {
				onDone(resp, err)
			})
		}
	})
}

func currentBoardSlice(s *state.App) *protocol.BoardSlice {
	if s == nil {
		return nil
	}
	var out *protocol.BoardSlice
	if s.Store != nil && s.Store.Board != nil {
		cp := s.Store.Board.Peek()
		out = &cp
	}
	if s.Bridge != nil {
		if live := s.Bridge.Board(); live != nil && (out == nil || live.Seq > out.Seq || (len(out.Issues) == 0 && len(live.Issues) > 0)) {
			return live
		}
	}
	return out
}

func currentSessionsSlice(s *state.App) *protocol.SessionsSlice {
	if s == nil {
		return nil
	}
	var out *protocol.SessionsSlice
	if s.Store != nil && s.Store.Sessions != nil {
		cp := s.Store.Sessions.Peek()
		out = &cp
	}
	if s.Bridge != nil {
		if live := s.Bridge.Sessions(); live != nil && (out == nil || live.Seq > out.Seq || (len(out.Sessions) == 0 && len(live.Sessions) > 0)) {
			return live
		}
	}
	return out
}

// OpenLibrary switches /notes into the 4-column "全部最近" Notes Library Gallery view.
func (st *Page) OpenLibrary(s *state.App) {
	if st == nil {
		return
	}
	st.ActiveTab = notesTabLibrary
	st.LibraryCategory = "all"
	st.FavoritesOnly = false
	st.bump(s)
}

// OpenMediaRecord selects the seeded Media-Note ("跨部门周会实录：网关压测与入职排期") and opens the Media-Note view.
func (st *Page) OpenMediaRecord(s *state.App) {
	if st == nil {
		return
	}
	st.SelectedNoteID.Set("note-weekly-rec")
	st.ActiveTab = notesTabMedia
	if st.MediaSubTab == "" {
		st.MediaSubTab = "records"
	}
	st.bump(s)
}

// BumpDoc triggers a document-scoped reactive refresh without bumping Shell.Rev or Shell.ChromeRev.
func (st *Page) BumpDoc(s *state.App) {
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
	st.HistoryOpen = false
	st.FilesDrawerOpen = true
	st.NoteFiles = append([]protocol.NoteFileMeta(nil), files...)
	st.SelectedFilePath = selectedPath
	st.FileOpError = ""
	if st.FileEditorDraft != nil {
		st.FileEditorDraft.Set(draft)
	}
}

// FilesDrawerSnapshot returns a summary of the note files drawer state.
func (st *Page) FilesDrawerSnapshot() (fileCount int, selectedPath, opErr, draft string) {
	if st == nil {
		return 0, "", "", ""
	}
	fileCount = len(st.NoteFiles)
	selectedPath = st.SelectedFilePath
	opErr = st.FileOpError
	if st.FileEditorDraft != nil {
		draft = st.FileEditorDraft.Get()
	}
	return fileCount, selectedPath, opErr, draft
}

func (st *Page) ensureSignalsInitialized() {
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

func notesIsEn(s *state.App) bool { return s != nil && s.Locale == protocol.LocaleEn }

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
func extractSelectedText(el myui.Element) string { return state.ExtractSelectedText(el) }

func shareMenuLabel(s *state.App) string {
	if notesIsEn(s) {
		return "Create VibeValley Share Card…"
	}
	return "生成 VibeValley 分享卡片…"
}
