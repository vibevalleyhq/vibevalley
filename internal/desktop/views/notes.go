package views

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/crdt"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
)

// notesTab identifies the active content pane tab inside /notes.
type notesTab string

const (
	notesTabEditor     notesTab = "editor"
	notesTabMarkdown   notesTab = "markdown"
	notesTabBase       notesTab = "base"
	notesTabWhiteboard notesTab = "whiteboard"
	notesTabChart      notesTab = "chart"
	notesTabDolly      notesTab = "dolly"
	notesTabLibrary    notesTab = "library"
	notesTabMedia      notesTab = "media"
)

// notePeerCursor represents one live collaborator presence on a note.
type notePeerCursor struct {
	ActorID    string
	Name       string
	Initials   string
	BlockIndex int
	Offset     int
	Color      style.Color
	Active     bool
}

// noteSuggestionItem represents a pending agent/user note_suggestion review banner.
type noteSuggestionItem struct {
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

// notesViewState holds per-Workbench Notes state privately so registry.go stays untouched.
type notesViewState struct {
	mu         sync.Mutex
	rev        *myui.Signal[uint64]
	chromeRev  *myui.Signal[uint64]
	docRev     *myui.Signal[uint64]
	overlayRev *myui.Signal[uint64]
	docScroll  *myui.ScrollState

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
	CoverWorld     *pixel.DioramaWorld
	CoverSurface   *pixel.CanvasSurface
	CoverPreset    string
	CoverCleared   bool
	CoverCustom    string

	// Server-synced metadata, version & real editable doc blocks
	tasks                             *kitcore.TaskGroup
	bootstrapped                      bool
	loading                           bool
	lastSubRoute                      string
	ServerSynced                      bool
	ActiveNote                        *protocol.Note
	ActiveVersion                     int64
	DocBlocks                         []protocol.DocBlock
	lastPersistedBlocks               []protocol.DocBlock
	LoadedCustomDoc                   bool
	EditingBlockID                    string
	EditDraft                         *myui.Signal[string]
	pendingCaret                      int
	saveSeq                           uint64
	lastSavedSeq                      uint64
	savingInFlight                    bool
	editDirty                         bool
	lastEditError                     string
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

	// Popovers & Drawers (all false by default to preserve 1440x900 visual parity)
	NewMenuOpen           bool
	MoreMenuOpen          bool
	CoverPickerOpen       bool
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

	// Collaborative CRDT document + BlockEditor
	CRDT          *crdt.Doc
	BlockKeys     []string
	Editor        *widgets.BlockEditorState
	Peers         []notePeerCursor
	Suggestions   []noteSuggestionItem
	LastAgentOrig string
	LastUndoCount int
	LastStatusMsg string
	LogicalClock  int64

	// Base 4-view state (notes_base.go)
	BaseDocs                 map[string]*note.BaseDocument
	BaseViewKind             protocol.BaseViewKind
	BaseSelectedID           *myui.Signal[string]
	BaseEditRowID            string
	BaseEditColID            string
	BaseEditDraft            *myui.Signal[string]
	BaseAddColOpen           bool
	BaseNewColName           *myui.Signal[string]
	BaseNewColKind           protocol.BaseColumnKind
	BaseNextRowSeq           int
	BaseNextColSeq           int
	BaseFilterQuery          *myui.Signal[string]
	BaseSortColID            string
	BaseSortDesc             bool
	BaseGroupByCol           string
	BaseRowPickerOpen        bool
	BaseRowPickerTargetRowID string
	BaseRowPickerTargetColID string

	// Embedded whiteboard state (notes_whiteboard.go)
	WBCtrl           *wb.WhiteboardController
	WBCamera         surfaces.CameraState
	WBGuidance       wb.CanvasGuidance
	WBFollowActive   bool
	WBTemplateOpen   bool
	WBInteracting    bool
	WBNextElementSeq int
	WBLastTemplate   protocol.WhiteboardMeetingTemplateId

	// Inline Chart & Dolly preview specs
	ChartSpec     chart.ChartSpec
	DollySpec     dolly.DollySceneSpec
	DollyTimeSecs float64
	DollyPlaying  bool

	// Notes Library Gallery ("全部最近") & Media-Note ("媒体记录") state
	LibraryCategory                                               string
	LibraryRepoFilter                                             string
	MediaSubTab                                                   string
	MediaVideoPlaying, MediaAudioPlaying                          bool
	MediaHideAnnotations, MediaUnresolvedOnly, MediaBoxSelectMode bool
	MediaSelectedPin                                              int
	ux                                                            *notesUXState
}

var notesStateMu sync.Mutex

// OpenNotesLibrary switches /notes into the 4-column "全部最近" Notes Library Gallery view.
func (w *Workbench) OpenNotesLibrary(s *shell.Shell) {
	st := notesStateFor(w)
	st.mu.Lock()
	st.ActiveTab = notesTabLibrary
	if st.LibraryCategory == "" {
		st.LibraryCategory = "all"
	}
	st.mu.Unlock()
	st.bump(s)
}

// OpenNotesMediaRecord selects the seeded Media-Note ("跨部门周会实录：网关压测与入职排期") and opens the Media-Note view.
func (w *Workbench) OpenNotesMediaRecord(s *shell.Shell) {
	st := notesStateFor(w)
	st.SelectedNoteID.Set("note-weekly-rec")
	st.mu.Lock()
	st.ActiveTab = notesTabMedia
	if st.MediaSubTab == "" {
		st.MediaSubTab = "records"
	}
	st.mu.Unlock()
	st.bump(s)
}

func notesStateFor(w *Workbench) *notesViewState {
	notesStateMu.Lock()
	defer notesStateMu.Unlock()
	if w != nil && w.notesState != nil {
		w.notesState.setWorkbench(w)
		return w.notesState
	}
	st := newDefaultNotesViewState()
	if w != nil {
		st.setWorkbench(w)
		w.notesState = st
	}
	return st
}

func newDefaultNotesViewState() *notesViewState {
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

	st := &notesViewState{
		rev:        myui.NewSignal(uint64(0)),
		chromeRev:  myui.NewSignal(uint64(0)),
		docRev:     myui.NewSignal(uint64(0)),
		overlayRev: myui.NewSignal(uint64(0)),
		docScroll:  myui.NewScrollState(),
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
			{ID: "note-motion", Title: "本周版本封板与行政采购周会纪要", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabDolly},
		},
		SelectedNoteID:     myui.NewSignal("note-arch"),
		SearchQuery:        myui.NewSignal(""),
		TreeCollapsed:      make(map[string]bool),
		ActiveTab:          notesTabEditor,
		ActiveOutline:      "sec-overview",
		TocExpanded:        false,
		ToggleExpanded:     false,
		CoverWorld:         newNotesCoverWorld(),
		CoverSurface:       pixel.NewCanvasSurface(),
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
		Peers: []notePeerCursor{
			{ActorID: "human-1", Name: "你", Initials: "你", BlockIndex: 0, Offset: 10, Color: style.RGB(0x4D, 0x7A, 0x2A), Active: true},
			{ActorID: "agent-codex", Name: "沈括", Initials: "沈", BlockIndex: 2, Offset: 12, Color: style.RGB(0xD9, 0x6B, 0x27), Active: true},
			{ActorID: "agent-reviewer", Name: "苏晴", Initials: "苏", BlockIndex: 1, Offset: 4, Color: style.RGB(0x2C, 0x6A, 0xA3), Active: true},
		},
		Suggestions: []noteSuggestionItem{
			{
				ID:          "sug-1",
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
		LastAgentOrig:    "agent:turn-42",
		LogicalClock:     1700000003000,
		BaseDocs:         defaultBaseDocuments(),
		BaseViewKind:     protocol.BaseViewKindTable,
		BaseSelectedID:   myui.NewSignal(""),
		BaseEditDraft:    myui.NewSignal(""),
		BaseNewColName:   myui.NewSignal(""),
		BaseNewColKind:   protocol.BaseColumnKindText,
		BaseNextRowSeq:   5,
		BaseNextColSeq:   1,
		BaseFilterQuery:  myui.NewSignal(""),
		WBCtrl:           newDefaultWhiteboardController(),
		WBCamera:         surfaces.DefaultCameraState(),
		WBNextElementSeq: 1,
		ChartSpec:        defaultNotesChartSpec(),
		DollySpec:        defaultNotesDollySpec(),
		DollyTimeSecs:    0.65,
		LibraryCategory:  "all",
		MediaSubTab:      "records",
		MediaSelectedPin: 1,
	}
	st.syncEditorFromCRDTLocked()
	return st
}

func (st *notesViewState) ensureSignalsInitialized() {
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
	st.mu.Unlock()
}

func bumpSignal(sig *myui.Signal[uint64]) {
	if sig != nil {
		sig.Set(sig.Get() + 1)
	}
}

func (st *notesViewState) bump(s *shell.Shell) {
	bumpSignal(st.rev)
	bumpSignal(st.chromeRev)
	bumpSignal(st.docRev)
	bumpSignal(st.overlayRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *notesViewState) bumpChrome(s *shell.Shell) {
	bumpSignal(st.chromeRev)
	bumpSignal(st.rev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *notesViewState) bumpDoc(s *shell.Shell) {
	bumpSignal(st.docRev)
	bumpSignal(st.chromeRev)
	bumpSignal(st.rev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *notesViewState) bumpOverlay(s *shell.Shell) {
	bumpSignal(st.overlayRev)
	if s != nil && s.Host != nil {
		s.Host.Invalidate()
	}
}

func (st *notesViewState) nextClockLocked() int64 {
	st.LogicalClock += 1000
	return st.LogicalClock
}

func (st *notesViewState) syncEditorFromCRDTLocked() {
	blocks := make([]widgets.EditorBlock, 0, len(st.BlockKeys))
	for idx, key := range st.BlockKeys {
		txt, ok := st.CRDT.TextGet(key)
		if !ok {
			continue
		}
		kind := widgets.BlockParagraph
		if idx == 0 {
			kind = widgets.BlockHeading1
		}
		blocks = append(blocks, widgets.EditorBlock{
			ID:   key,
			Kind: kind,
			Text: txt,
		})
	}
	if len(blocks) == 0 {
		blocks = []widgets.EditorBlock{{ID: "b0", Kind: widgets.BlockParagraph, Text: ""}}
	}
	st.Editor = widgets.NewBlockEditorState(blocks, nil)
}

func (st *notesViewState) applySuggestionLocked(id string, accept bool) bool {
	for i := range st.Suggestions {
		sug := &st.Suggestions[i]
		if sug.ID != id || sug.Status != "pending" {
			continue
		}
		if !accept {
			sug.Status = "rejected"
			st.LastStatusMsg = "已忽略建议 " + sug.ID
			return true
		}
		if sug.AnchorRange != nil {
			if _, err := st.CRDT.ApplyAnchoredReplacement(*sug.AnchorRange, sug.AfterText); err == nil {
				summary := "Accept " + sug.Summary
				_, _ = st.CRDT.Commit(crdt.CommitMeta{
					Author:  "human",
					Origin:  sug.Origin,
					Summary: &summary,
					At:      st.nextClockLocked(),
				})
				sug.Status = "accepted"
				st.LastAgentOrig = sug.Origin
				st.syncEditorFromCRDTLocked()
				st.LastStatusMsg = "已接受建议"
				return true
			}
		}
		current, _ := st.CRDT.TextGet(sug.BlockKey)
		updated := strings.Replace(current, sug.BeforeText, sug.AfterText, 1)
		if updated == current {
			updated = current + " " + sug.AfterText
		}
		_ = st.CRDT.TextUpdateDiff(sug.BlockKey, updated)
		summary := "Accept " + sug.Summary
		_, _ = st.CRDT.Commit(crdt.CommitMeta{
			Author:  "human",
			Origin:  sug.Origin,
			Summary: &summary,
			At:      st.nextClockLocked(),
		})
		sug.Status = "accepted"
		st.LastAgentOrig = sug.Origin
		st.syncEditorFromCRDTLocked()
		st.LastStatusMsg = "已接受建议"
		return true
	}
	return false
}

func (st *notesViewState) undoLastAgentOriginLocked() int {
	if st.LastAgentOrig == "" {
		return 0
	}
	summary := "Undo origin " + st.LastAgentOrig
	count, err := st.CRDT.UndoOrigin(st.LastAgentOrig, crdt.CommitMeta{
		Author:  "human",
		Origin:  "human:undo",
		Summary: &summary,
		At:      st.nextClockLocked(),
	})
	if err != nil {
		st.LastStatusMsg = "Undo failed: " + err.Error()
		return 0
	}
	st.LastUndoCount = count
	st.syncEditorFromCRDTLocked()
	st.LastStatusMsg = fmt.Sprintf("已回退 %d 条操作", count)
	return count
}

func (st *notesViewState) createNoteLocked(title string, ty protocol.NoteType) noteEntry {
	id := fmt.Sprintf("note-custom-%d", st.NextNoteSeq)
	st.NextNoteSeq++
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("未命名笔记 %d", st.NextNoteSeq)
	}
	tab := notesTabEditor
	icon := "notes"
	switch ty {
	case protocol.NoteTypeBase:
		tab = notesTabBase
		icon = "catalog"
	case protocol.NoteTypeCanvas:
		tab = notesTabWhiteboard
		icon = "idea"
	}
	entry := noteEntry{
		ID:       id,
		Title:    title,
		NoteType: ty,
		Icon:     icon,
		Default:  tab,
	}
	st.Entries = append(st.Entries, entry)
	st.ActiveTab = tab
	st.LastStatusMsg = "已创建 " + title
	return entry
}

func (st *notesViewState) currentMarkdownLocked() string {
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

func (st *notesViewState) selectedEntryLocked() noteEntry {
	sel := st.SelectedNoteID.Get()
	for _, e := range st.Entries {
		if e.ID == sel {
			return e
		}
	}
	if len(st.Entries) > 0 {
		return st.Entries[0]
	}
	return noteEntry{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor}
}

// --- Server RPC Wiring (18/18 Notes & Attachment Endpoints) ---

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
		ID:       string(n.ID),
		ParentID: parentID,
		Title:    n.Title,
		NoteType: n.NoteType,
		Icon:     icon,
		Default:  tab,
	}
}

func (st *notesViewState) callNoteRPC(s *shell.Shell, op string, req any) ([]byte, error) {
	if s == nil || s.Bridge == nil {
		return nil, fmt.Errorf("bridge unavailable")
	}
	reply, err := s.Bridge.Call(context.Background(), op, req)
	if err != nil {
		return nil, err
	}
	return reply.Payload, nil
}

func (st *notesViewState) ensureTasksLocked() *kitcore.TaskGroup {
	if st.tasks == nil {
		st.tasks = kitcore.NewTaskGroup(context.Background())
	}
	return st.tasks
}

func (st *notesViewState) wakeFromBackground(s *shell.Shell) {
	if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
		s.Host.Update(func() {
			st.bump(s)
		})
	}
}

func (st *notesViewState) scheduleNotesBootstrap(s *shell.Shell) {
	if s == nil || s.Bridge == nil || !platform.IsAppRunning() {
		return
	}
	sub := strings.TrimPrefix(strings.TrimSpace(s.SubRoute), "/")
	st.mu.Lock()
	if st.loading {
		st.mu.Unlock()
		return
	}
	if st.bootstrapped && (sub == "" || sub == st.lastSubRoute) {
		st.mu.Unlock()
		return
	}
	st.bootstrapped = true
	st.loading = true
	st.lastSubRoute = sub
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	tg.Go("notes-bootstrap", func(_ context.Context) {
		defer func() {
			st.mu.Lock()
			st.loading = false
			st.mu.Unlock()
		}()
		selected, ok := st.refreshNoteTreeFromServer(s, sub)
		if ok {
			st.fetchNoteDetailAndContent(s, selected)
			if s.Host != nil && s.Host.MainWindow() != nil {
				selID := selected.ID
				s.Host.Update(func() {
					st.SelectedNoteID.Set(selID)
					st.bump(s)
				})
				return
			}
		}
		st.wakeFromBackground(s)
	})
}

func (st *notesViewState) refreshNoteTreeFromServer(s *shell.Shell, subRouteID string) (noteEntry, bool) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{})
	if err != nil || len(raw) == 0 {
		return noteEntry{}, false
	}
	var notes []protocol.Note
	if json.Unmarshal(raw, &notes) != nil {
		return noteEntry{}, false
	}
	st.mu.Lock()
	favs := make(map[string]bool, len(st.Entries))
	for _, e := range st.Entries {
		if e.Favorite {
			favs[e.ID] = true
		}
	}
	entries := make([]noteEntry, 0, len(notes))
	for _, n := range notes {
		ent := noteEntryFromProtocol(n)
		ent.Favorite = favs[ent.ID]
		entries = append(entries, ent)
	}
	st.Entries = entries
	st.ServerSynced = true
	if len(entries) == 0 {
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
		st.LoadedCustomDoc = true
		st.mu.Unlock()
		return noteEntry{}, false
	}
	var chosen noteEntry
	found := false
	if subRouteID != "" {
		for _, e := range entries {
			if e.ID == subRouteID {
				chosen = e
				found = true
				break
			}
		}
	}
	if !found {
		for _, e := range entries {
			if e.ParentID == "" {
				chosen = e
				found = true
				break
			}
		}
	}
	if !found && len(entries) > 0 {
		chosen = entries[0]
		found = true
	}
	if found {
		st.ActiveTab = chosen.Default
		st.LoadedCustomDoc = chosen.NoteType == protocol.NoteTypeDoc
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
	}
	st.mu.Unlock()
	return chosen, found
}

func (st *notesViewState) refreshNoteTreeRPC(s *shell.Shell) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteList.Op(), protocol.NoteListRequest{})
	if err != nil || len(raw) == 0 {
		return
	}
	var notes []protocol.Note
	if json.Unmarshal(raw, &notes) != nil || len(notes) == 0 {
		return
	}
	st.mu.Lock()
	existing := make(map[string]int, len(st.Entries))
	for i, e := range st.Entries {
		existing[e.ID] = i
	}
	for _, n := range notes {
		ent := noteEntryFromProtocol(n)
		if idx, ok := existing[ent.ID]; ok {
			ent.Favorite = st.Entries[idx].Favorite
			st.Entries[idx] = ent
		} else {
			existing[ent.ID] = len(st.Entries)
			st.Entries = append(st.Entries, ent)
		}
	}
	st.mu.Unlock()
}

func cloneDocBlocksSlice(blocks []protocol.DocBlock) []protocol.DocBlock {
	if len(blocks) == 0 {
		return nil
	}
	raw, err := json.Marshal(blocks)
	if err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	var out []protocol.DocBlock
	if err := json.Unmarshal(raw, &out); err != nil {
		cp := make([]protocol.DocBlock, len(blocks))
		copy(cp, blocks)
		return cp
	}
	return out
}

func syncNextBlockSeqRec(seq *int, blocks []protocol.DocBlock) {
	for _, b := range blocks {
		for _, pfx := range []string{"blk_", "b"} {
			if rest, ok := strings.CutPrefix(b.ID, pfx); ok {
				if n, err := strconv.Atoi(rest); err == nil && n >= *seq {
					*seq = n + 1
				}
			}
		}
		if b.Children != nil && len(*b.Children) > 0 {
			syncNextBlockSeqRec(seq, *b.Children)
		}
	}
}

func (st *notesViewState) syncNextBlockSeqLocked(blocks []protocol.DocBlock) {
	syncNextBlockSeqRec(&st.NextBlockSeq, blocks)
}

func starterDocBlocksForCreatedNote(title string) []protocol.DocBlock {
	clean := strings.TrimSpace(title)
	if clean == "" {
		clean = locales.NotesEmptyTitlePlaceholder()
	}
	return []protocol.DocBlock{
		{
			ID:   "b1",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: clean}},
		},
		{
			ID:   "b2",
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		},
	}
}

func (st *notesViewState) createNoteRPC(s *shell.Shell, title string, ty protocol.NoteType, parentID string) noteEntry {
	prevNoteID := st.SelectedNoteID.Peek()
	st.mu.Lock()
	if strings.TrimSpace(title) == "" {
		switch ty {
		case protocol.NoteTypeBase:
			title = fmt.Sprintf("新建多维表 %d", st.NextNoteSeq)
		case protocol.NoteTypeCanvas:
			title = fmt.Sprintf("新建白板 %d", st.NextNoteSeq)
		default:
			if parentID != "" {
				title = fmt.Sprintf("新建子页面 %d", st.NextNoteSeq)
			} else {
				title = fmt.Sprintf("未命名笔记 %d", st.NextNoteSeq)
			}
		}
	}
	st.NewMenuOpen = false
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	req := protocol.NoteRequest{
		Title:    title,
		NoteType: ty,
		InTree:   new(true),
	}
	if parentID != "" {
		pid := protocol.NoteId(parentID)
		req.ParentId = &pid
	}

	raw, err := st.callNoteRPC(s, protocol.EndpointNoteCreate.Op(), req)
	var createdEntry noteEntry
	if err == nil && len(raw) > 0 {
		var created protocol.Note
		if json.Unmarshal(raw, &created) == nil && created.ID != "" {
			createdEntry = noteEntryFromProtocol(created)
			starterBlocks := starterDocBlocksForCreatedNote(created.Title)
			if ty == protocol.NoteTypeDoc {
				if dvRaw, dvErr := st.callNoteRPC(s, protocol.EndpointNoteDocView.Op(), protocol.NoteDocViewRequest{ID: created.ID}); dvErr == nil && len(dvRaw) > 0 {
					var dv protocol.DocView
					if json.Unmarshal(dvRaw, &dv) == nil && len(dv.Blocks) > 0 {
						starterBlocks = dv.Blocks
					}
				}
			}

			editID := "b2"
			editText := ""
			if len(starterBlocks) > 1 {
				editID = starterBlocks[1].ID
				editText = docBlockPlainText(starterBlocks[1])
			} else if len(starterBlocks) == 1 {
				editID = starterBlocks[0].ID
				editText = docBlockPlainText(starterBlocks[0])
			}

			st.mu.Lock()
			found := false
			for i := range st.Entries {
				if st.Entries[i].ID == createdEntry.ID {
					st.Entries[i] = createdEntry
					found = true
					break
				}
			}
			if !found {
				st.Entries = append(st.Entries, createdEntry)
			}
			st.NextNoteSeq++
			st.ActiveNote = &created
			st.ActiveVersion = max(created.Version, 1)
			st.ActiveTab = createdEntry.Default
			st.LoadedCustomDoc = ty == protocol.NoteTypeDoc
			st.ServerSynced = true
			if ty == protocol.NoteTypeDoc {
				st.DocBlocks = starterBlocks
				st.lastPersistedBlocks = cloneDocBlocksSlice(starterBlocks)
				st.syncNextBlockSeqLocked(starterBlocks)
				st.EditingBlockID = editID
				st.pendingCaret = 0
				st.editDirty = false
			} else {
				st.DocBlocks = nil
				st.lastPersistedBlocks = nil
				st.EditingBlockID = ""
			}
			st.lastEditError = ""
			st.LastStatusMsg = "已创建 " + createdEntry.Title
			st.mu.Unlock()

			if ty == protocol.NoteTypeDoc {
				st.EditDraft.Set(editText)
			} else if ty == protocol.NoteTypeBase || ty == protocol.NoteTypeCanvas {
				st.fetchNoteDetailAndContent(s, createdEntry)
			}
			st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
			st.SelectedNoteID.Set(createdEntry.ID)
			if platform.IsAppRunning() {
				tg.Go("notes-post-create-"+createdEntry.ID, func(_ context.Context) {
					st.refreshNoteTreeRPC(s)
					st.emitPresenceRPC(s, createdEntry.ID, editID, "creating")
					st.wakeFromBackground(s)
				})
				st.bumpDoc(s)
			} else {
				st.refreshNoteTreeRPC(s)
				st.emitPresenceRPC(s, createdEntry.ID, editID, "creating")
				st.bump(s)
			}
			return createdEntry
		}
	}

	// Offline / standalone fallback keeps UI responsive.
	st.mu.Lock()
	createdEntry = st.createNoteLocked(title, ty)
	if parentID != "" {
		createdEntry.ParentID = parentID
		st.Entries[len(st.Entries)-1].ParentID = parentID
	}
	st.ActiveVersion = 1
	st.LoadedCustomDoc = ty == protocol.NoteTypeDoc
	st.DocBlocks = starterDocBlocksForCreatedNote(createdEntry.Title)
	st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	st.EditingBlockID = "b2"
	st.pendingCaret = 0
	st.editDirty = false
	st.mu.Unlock()
	st.EditDraft.Set("")
	st.saveAndRestoreNoteScroll(prevNoteID, createdEntry.ID)
	st.SelectedNoteID.Set(createdEntry.ID)
	st.emitPresenceRPC(s, createdEntry.ID, "b2", "editing")
	st.bump(s)
	return createdEntry
}

func (st *notesViewState) selectAndLoadNoteRPC(s *shell.Shell, entry noteEntry) {
	prevNoteID := st.SelectedNoteID.Get()
	st.commitEditDraftIfDirty(s, prevNoteID, true)
	st.saveAndRestoreNoteScroll(prevNoteID, entry.ID)
	st.SelectedNoteID.Set(entry.ID)
	st.scheduleNoteBacklinksLoad(s, entry.ID)
	st.mu.Lock()
	st.ActiveTab = entry.Default
	st.EditingBlockID, st.editingTableCell, st.pendingCaret = "", "", -1
	st.editDirty, st.lastEditError = false, ""
	st.SlashMenuOpen, st.MentionMenuOpen, st.NewMenuOpen, st.MoreMenuOpen = false, false, false, false
	st.HistoryPreview = nil
	st.LastStatusMsg = "已打开 " + entry.Title
	if entry.ID == "note-arch" && !st.ServerSynced {
		st.LoadedCustomDoc = false
	} else if st.ServerSynced && entry.NoteType == protocol.NoteTypeDoc {
		st.LoadedCustomDoc = true
		st.DocBlocks = nil
		st.lastPersistedBlocks = nil
	}
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if platform.IsAppRunning() {
		st.bump(s)
		tg.Go("notes-load-"+entry.ID, func(_ context.Context) {
			st.fetchNoteDetailAndContent(s, entry)
			st.emitPresenceRPC(s, entry.ID, "b1", "viewing")
			st.wakeFromBackground(s)
		})
		return
	}

	st.fetchNoteDetailAndContent(s, entry)
	st.emitPresenceRPC(s, entry.ID, "b1", "viewing")
	st.bump(s)
}

func (st *notesViewState) fetchNoteDetailAndContent(s *shell.Shell, entry noteEntry) {
	noteID := protocol.NoteId(entry.ID)
	// 1. note.get
	if raw, err := st.callNoteRPC(s, protocol.EndpointNoteGet.Op(), protocol.NoteGetInput{ID: noteID}); err == nil && len(raw) > 0 {
		var loaded protocol.Note
		if json.Unmarshal(raw, &loaded) == nil && loaded.ID != "" {
			st.mu.Lock()
			st.ActiveNote = &loaded
			st.ActiveVersion = max(loaded.Version, 1)
			for i := range st.Entries {
				if st.Entries[i].ID == entry.ID {
					st.Entries[i].Title = loaded.Title
					break
				}
			}
			if loaded.Cover != nil && loaded.Cover.AssetPath != nil {
				st.applyCoverPresetLocked(*loaded.Cover.AssetPath)
			}
			st.mu.Unlock()
		}
	}

	// 2. note.content.get
	if raw, err := st.callNoteRPC(s, protocol.EndpointNoteContentGet.Op(), protocol.NoteReadRequest{ID: noteID}); err == nil && len(raw) > 0 {
		var content protocol.NoteContent
		if json.Unmarshal(raw, &content) == nil && strings.TrimSpace(content.Content) != "" {
			st.mu.Lock()
			if content.Version > 0 {
				st.ActiveVersion = content.Version
			}
			switch entry.NoteType {
			case protocol.NoteTypeBase:
				if parsed, perr := note.ParseBaseDocument(content.Content); perr == nil && len(parsed.Sheets) > 0 {
					docCopy := parsed
					st.BaseDocs[entry.ID] = &docCopy
				}
			case protocol.NoteTypeCanvas:
				if board, perr := wb.ParseBoardJSON(content.Content); perr == nil {
					st.WBCtrl = wb.NewWhiteboardController(board)
				}
			default:
				parsed, perr := note.ParseDocDocument(content.Content)
				if perr != nil {
					parsed = note.DocFromMarkdown(content.Content)
				}
				st.DocBlocks = parsed.Blocks
				st.lastPersistedBlocks = cloneDocBlocksSlice(parsed.Blocks)
				st.syncNextBlockSeqLocked(parsed.Blocks)
				st.LoadedCustomDoc = true
				if len(parsed.Blocks) > 0 {
					if first, ok := parsed.Blocks[0].Kind.PrimaryText(); ok && strings.TrimSpace(first) != "" {
						_ = st.CRDT.TextUpdateDiff("b0", first)
					}
				}
				st.syncEditorFromCRDTLocked()
			}
			st.mu.Unlock()
		}
	}
}

func (st *notesViewState) applyDocOpsRPC(s *shell.Shell, noteID string, ops []protocol.DocMutationOp, summary string) error {
	return st.applyDocOpsSeqRPC(s, noteID, ops, summary, 0)
}

func (st *notesViewState) applyDocOpsSeqRPC(s *shell.Shell, noteID string, ops []protocol.DocMutationOp, summary string, seq uint64) error {
	if len(ops) == 0 {
		return nil
	}
	origin := "human:desktop"
	req := protocol.NoteDocApplyOpsRequest{
		ID:      protocol.NoteId(noteID),
		Ops:     ops,
		Origin:  &origin,
		Summary: &summary,
	}
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteDocApplyOps.Op(), req)
	st.mu.Lock()
	if err != nil {
		st.lastEditError = locales.NotesSaveSyncFailed() + err.Error()
		st.mu.Unlock()
		return err
	}
	st.lastEditError = ""
	if seq == 0 || st.saveSeq == seq {
		st.editDirty = false
		st.lastSavedSeq = st.saveSeq
		st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	}
	if len(raw) > 0 {
		var dv protocol.DocView
		if json.Unmarshal(raw, &dv) == nil && len(dv.Blocks) > 0 {
			if seq == 0 || st.saveSeq == seq {
				st.DocBlocks = dv.Blocks
				st.lastPersistedBlocks = cloneDocBlocksSlice(dv.Blocks)
				st.syncNextBlockSeqLocked(dv.Blocks)
			}
			st.LastStatusMsg = "已保存变更"
		}
	}
	st.mu.Unlock()
	return nil
}

func setDocBlockEditableText(blk *protocol.DocBlock, text string) {
	if blk == nil {
		return
	}
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blk.Kind.Heading != nil && blk.Kind.Heading.Level > 0 {
			lvl = blk.Kind.Heading.Level
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeHeading,
			Heading: &protocol.BlockHeading{Level: lvl, Text: text},
		}
	case protocol.BlockKindTypeBulleted:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeBulleted,
			Bulleted: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeNumbered:
		blk.Kind = protocol.BlockKind{
			Type:     protocol.BlockKindTypeNumbered,
			Numbered: &protocol.BlockText{Text: text},
		}
	case protocol.BlockKindTypeTodo:
		checked := blk.Kind.Todo != nil && blk.Kind.Todo.Checked
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeTodo,
			Todo: &protocol.BlockTodo{Checked: checked, Text: text},
		}
	case protocol.BlockKindTypeCallout:
		tone := protocol.CalloutToneTip
		var title *string
		if blk.Kind.Callout != nil {
			if blk.Kind.Callout.Tone != "" {
				tone = blk.Kind.Callout.Tone
			}
			title = blk.Kind.Callout.Title
		}
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeCallout,
			Callout: &protocol.BlockCallout{Tone: tone, Title: title, Text: text},
		}
	case protocol.BlockKindTypeQuote:
		var attr *string
		if blk.Kind.Quote != nil {
			attr = blk.Kind.Quote.Attribution
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeQuote,
			Quote: &protocol.BlockQuote{Text: text, Attribution: attr},
		}
	case protocol.BlockKindTypeCode:
		var lang *string
		if blk.Kind.Code != nil {
			lang = blk.Kind.Code.Language
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeCode,
			Code: &protocol.BlockCode{Language: lang, Code: text},
		}
	case protocol.BlockKindTypeToggle:
		blk.Kind = protocol.BlockKind{
			Type:   protocol.BlockKindTypeToggle,
			Toggle: &protocol.BlockToggle{Title: text},
		}
	case protocol.BlockKindTypeMath:
		var disp *bool
		if blk.Kind.Math != nil {
			disp = blk.Kind.Math.Display
		}
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMath,
			Math: &protocol.BlockMath{Expression: text, Display: disp},
		}
	case protocol.BlockKindTypeDiagram:
		blk.Kind = protocol.BlockKind{
			Type:    protocol.BlockKindTypeDiagram,
			Diagram: &protocol.BlockDiagram{Source: text},
		}
	case protocol.BlockKindTypeEmbed:
		var meta *protocol.EmbedMeta
		if blk.Kind.Embed != nil {
			meta = blk.Kind.Embed.Meta
		}
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{Url: strings.TrimSpace(text), Meta: meta},
		}
	case protocol.BlockKindTypeMedia:
		mk := protocol.MediaKindImage
		src := ""
		var anns *[]protocol.MediaAnnotation
		if blk.Kind.Media != nil {
			mk = blk.Kind.Media.MediaKind
			src = blk.Kind.Media.Src
			anns = blk.Kind.Media.Annotations
		}
		capCopy := text
		blk.Kind = protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind:   mk,
				Src:         src,
				Caption:     &capCopy,
				Annotations: anns,
			},
		}
	default:
		blk.Kind = protocol.BlockKind{
			Type:  protocol.BlockKindTypeProse,
			Prose: &protocol.BlockText{Text: text},
		}
	}
}

func isDocBlockEditableKind(kind protocol.BlockKindType) bool {
	switch kind {
	case protocol.BlockKindTypeProse,
		protocol.BlockKindTypeHeading,
		protocol.BlockKindTypeBulleted,
		protocol.BlockKindTypeNumbered,
		protocol.BlockKindTypeTodo,
		protocol.BlockKindTypeCallout,
		protocol.BlockKindTypeQuote,
		protocol.BlockKindTypeCode,
		protocol.BlockKindTypeToggle,
		protocol.BlockKindTypeMath,
		protocol.BlockKindTypeDiagram,
		protocol.BlockKindTypeEmbed,
		protocol.BlockKindTypeMedia:
		return true
	default:
		return false
	}
}

func findEditableNeighborBlock(blocks []protocol.DocBlock, currentID string, prev bool) (string, string, bool) {
	candID := currentID
	for range len(blocks) + 2 {
		nextID, ok := note.NeighborBlockID(blocks, candID, prev)
		if !ok || nextID == "" || nextID == candID {
			return "", "", false
		}
		blk := note.FindBlock(blocks, nextID)
		if blk != nil && isDocBlockEditableKind(blk.Kind.Type) {
			return blk.ID, docBlockPlainText(*blk), true
		}
		candID = nextID
	}
	return "", "", false
}

func runesToUTF16Offset(text string, runePos int) int {
	if runePos <= 0 {
		return 0
	}
	byteIdx := 0
	count := 0
	for byteIdx < len(text) && count < runePos {
		_, size := utf8.DecodeRuneInString(text[byteIdx:])
		byteIdx += size
		count++
	}
	return note.ByteToUTF16(text, byteIdx)
}

func utf16ToRuneOffset(text string, u16Offset int) int {
	byteIdx := note.UTF16ToByte(text, u16Offset)
	if byteIdx <= 0 {
		return 0
	}
	if byteIdx > len(text) {
		byteIdx = len(text)
	}
	return utf8.RuneCountInString(text[:byteIdx])
}
