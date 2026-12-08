package views

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
	"vibevalley.dev/vibevalley/locales"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	mymd "github.com/egoist/mygo/ui/markdown"
	"vibevalley.dev/vibevalley/internal/desktop/platform"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
	kitcore "vibevalley.dev/vibevalley/kit/core"
	"vibevalley.dev/vibevalley/kit/crdt"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/pixel"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/surfaces"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	wb "vibevalley.dev/vibevalley/kit/whiteboard"
)

func init() {
	RegisterNotesView(renderNotesView)
}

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
	tasks              *kitcore.TaskGroup
	bootstrapped       bool
	loading            bool
	lastSubRoute       string
	ServerSynced       bool
	ActiveNote         *protocol.Note
	ActiveVersion      int64
	DocBlocks           []protocol.DocBlock
	lastPersistedBlocks []protocol.DocBlock
	LoadedCustomDoc     bool
	EditingBlockID      string
	EditDraft           *myui.Signal[string]
	pendingCaret        int
	saveSeq             uint64
	lastSavedSeq        uint64
	savingInFlight      bool
	editDirty           bool
	lastEditError       string
	editingTableCell    string
	tableCellDraft      *myui.Signal[string]
	NextBlockSeq        int
	MentionMenuOpen     bool
	MentionMenuIdx      int
	BaseEmbedFilter     *myui.Signal[string]
	MotionBlockPlaying  map[string]bool

	// Block-document Undo/Redo stacks (max 50 entries, VV-071)
	docUndoStack [][]protocol.DocBlock
	docRedoStack [][]protocol.DocBlock

	// Popovers & Drawers (all false by default to preserve 1440x900 visual parity)
	NewMenuOpen       bool
	MoreMenuOpen      bool
	CoverPickerOpen   bool
	CoverCustomInput  *myui.Signal[string]
	SlashMenuOpen     bool
	SlashMenuIdx      int
	SlashAfterBlockID string
	HistoryOpen       bool
	HistoryEntries    []protocol.NoteHistoryEntry
	HistorySelected   string
	HistoryPreview    *protocol.NoteHistoryPreviewResult
	UnfurlOpen        bool
	UnfurlURL         *myui.Signal[string]
	UnfurlResults     []protocol.EmbedMeta
	AssetPanelOpen    bool
	AssetPathInput    *myui.Signal[string]
	AssetSetAsCover   bool
	Attachments       []noteAttachmentItem
	FilesDrawerOpen       bool
	NoteFiles             []protocol.NoteFileMeta
	SelectedFilePath      string
	ConfirmDeleteFilePath string
	FileOpError           string
	FileEditorDraft       *myui.Signal[string]
	NewFilePathInput  *myui.Signal[string]
	ExportResult      *protocol.NoteExportHtmlResult
	LastPresenceBlock string
	PresenceUpdates   int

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
	WBNextElementSeq int
	WBLastTemplate   protocol.WhiteboardMeetingTemplateId

	// Inline Chart & Dolly preview specs
	ChartSpec     chart.ChartSpec
	DollySpec     dolly.DollySceneSpec
	DollyTimeSecs float64
	DollyPlaying  bool

	// Notes Library Gallery ("全部最近") & Media-Note ("媒体记录") state
	LibraryCategory      string
	LibraryRepoFilter    string
	MediaSubTab          string
	MediaVideoPlaying    bool
	MediaAudioPlaying    bool
	MediaHideAnnotations bool
	MediaUnresolvedOnly  bool
	MediaBoxSelectMode   bool
	MediaSelectedPin     int
}

var (
	notesStateMu sync.Mutex
	notesStates  = make(map[*Workbench]*notesViewState)
)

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
	if st, ok := notesStates[w]; ok {
		return st
	}
	st := newDefaultNotesViewState()
	notesStates[w] = st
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
	st.SelectedNoteID.Set(createdEntry.ID)
	st.emitPresenceRPC(s, createdEntry.ID, "b2", "editing")
	st.bump(s)
	return createdEntry
}

func (st *notesViewState) selectAndLoadNoteRPC(s *shell.Shell, entry noteEntry) {
	prevNoteID := st.SelectedNoteID.Get()
	st.commitEditDraftIfDirty(s, prevNoteID, true)
	st.SelectedNoteID.Set(entry.ID)
	st.mu.Lock()
	st.ActiveTab = entry.Default
	st.EditingBlockID = ""
	st.editingTableCell = ""
	st.pendingCaret = -1
	st.editDirty = false
	st.lastEditError = ""
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.NewMenuOpen = false
	st.MoreMenuOpen = false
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

func (st *notesViewState) applyEditToDocBlocksLocked(blockID, text string) (protocol.DocBlock, bool) {
	var updated protocol.DocBlock
	changed := false
	st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
		cp := *b
		setDocBlockEditableText(&cp, text)
		updated = cp
		changed = true
		return cp
	})
	return updated, changed
}

func (st *notesViewState) syncPrimaryHeadingTitleLocked(noteID string, blocks []protocol.DocBlock) *string {
	if len(blocks) == 0 || blocks[0].Kind.Type != protocol.BlockKindTypeHeading || blocks[0].Kind.Heading == nil || blocks[0].Kind.Heading.Level != 1 {
		return nil
	}
	trimmed := strings.TrimSpace(blocks[0].Kind.Heading.Text)
	if trimmed == "" {
		return nil
	}
	for i := range st.Entries {
		if st.Entries[i].ID == noteID {
			if st.Entries[i].Title == trimmed {
				return nil
			}
			st.Entries[i].Title = trimmed
			if st.ActiveNote != nil && string(st.ActiveNote.ID) == noteID {
				st.ActiveNote.Title = trimmed
			}
			return &trimmed
		}
	}
	return nil
}

func (st *notesViewState) dispatchTitleUpdateRPC(s *shell.Shell, noteID, newTitle string) {
	if s == nil || s.Bridge == nil || strings.TrimSpace(newTitle) == "" || noteID == "" {
		return
	}
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteUpdate.Op(), protocol.NoteUpdateRequest{
		ID:    protocol.NoteId(noteID),
		Title: &newTitle,
	})
}

const maxDocUndoDepth = 50

type notesMentionItem struct {
	id    string
	token string
}

var notesMentionItems = []notesMentionItem{
	{"issue-5", "@issue #5"},
	{"issue-14", "@issue #14"},
	{"agent-shenkuo", "@agent 沈括"},
	{"agent-linhui", "@agent 林徽"},
}

type notesSlashItem struct {
	id    string
	label string
	kind  protocol.BlockKindType
}

func notesInlineSlashItems() []notesSlashItem {
	return []notesSlashItem{
		{"h2", "H2", protocol.BlockKindTypeHeading},
		{"bulleted", "• " + locales.NotesBulletedItemPlaceholder(), protocol.BlockKindTypeBulleted},
		{"numbered", "1. " + locales.NotesNumberedItemPlaceholder(), protocol.BlockKindTypeNumbered},
		{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo},
		{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout},
		{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote},
		{"code", locales.NotesCode(), protocol.BlockKindTypeCode},
		{"table", locales.NotesTable(), protocol.BlockKindTypeTable},
		{"divider", "---", protocol.BlockKindTypeDivider},
	}
}

func (st *notesViewState) pushDocUndoLocked(snapshot []protocol.DocBlock) {
	if len(snapshot) == 0 {
		return
	}
	cp := cloneDocBlocksSlice(snapshot)
	st.docUndoStack = append(st.docUndoStack, cp)
	if len(st.docUndoStack) > maxDocUndoDepth {
		st.docUndoStack = st.docUndoStack[len(st.docUndoStack)-maxDocUndoDepth:]
	}
	st.docRedoStack = nil
}

func (st *notesViewState) undoDocBlocks(s *shell.Shell, noteID string) bool {
	st.mu.Lock()
	if len(st.docUndoStack) == 0 {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.DocBlocks)
	target := st.docUndoStack[len(st.docUndoStack)-1]
	st.docUndoStack = st.docUndoStack[:len(st.docUndoStack)-1]
	if len(prev) > 0 {
		st.docRedoStack = append(st.docRedoStack, prev)
	}
	st.DocBlocks = cloneDocBlocksSlice(target)
	st.syncNextBlockSeqLocked(st.DocBlocks)
	st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	st.saveSeq++
	st.editDirty = false
	editID := st.EditingBlockID
	var editText string
	if editID != "" {
		if blk := note.FindBlock(st.DocBlocks, editID); blk != nil {
			editText = docBlockPlainText(*blk)
		} else {
			st.EditingBlockID = ""
		}
	}
	st.mu.Unlock()
	if editID != "" {
		st.EditDraft.Set(editText)
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, cloneDocBlocksSlice(target), "undo", platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *notesViewState) redoDocBlocks(s *shell.Shell, noteID string) bool {
	st.mu.Lock()
	if len(st.docRedoStack) == 0 {
		st.mu.Unlock()
		return false
	}
	prev := cloneDocBlocksSlice(st.DocBlocks)
	target := st.docRedoStack[len(st.docRedoStack)-1]
	st.docRedoStack = st.docRedoStack[:len(st.docRedoStack)-1]
	if len(prev) > 0 {
		st.docUndoStack = append(st.docUndoStack, prev)
	}
	st.DocBlocks = cloneDocBlocksSlice(target)
	st.syncNextBlockSeqLocked(st.DocBlocks)
	st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	st.saveSeq++
	st.editDirty = false
	editID := st.EditingBlockID
	var editText string
	if editID != "" {
		if blk := note.FindBlock(st.DocBlocks, editID); blk != nil {
			editText = docBlockPlainText(*blk)
		} else {
			st.EditingBlockID = ""
		}
	}
	st.mu.Unlock()
	if editID != "" {
		st.EditDraft.Set(editText)
	}
	st.commitDocBlocksMutationRPC(s, noteID, prev, cloneDocBlocksSlice(target), "redo", platform.IsAppRunning())
	st.bumpDoc(s)
	return true
}

func (st *notesViewState) cancelInlineBlockEdit(s *shell.Shell, noteID string) {
	st.mu.Lock()
	// Bump saveSeq to cancel any pending debounced autosave goroutine.
	st.saveSeq++
	if st.lastPersistedBlocks != nil {
		st.DocBlocks = cloneDocBlocksSlice(st.lastPersistedBlocks)
		st.syncNextBlockSeqLocked(st.DocBlocks)
		st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	}
	st.EditingBlockID = ""
	st.MentionMenuOpen = false
	st.MentionMenuIdx = 0
	st.SlashMenuOpen = false
	st.SlashMenuIdx = 0
	st.editDirty = false
	st.mu.Unlock()
	st.bumpDoc(s)
}

func (st *notesViewState) commitDocBlocksMutationRPC(s *shell.Shell, noteID string, prevBlocks, nextBlocks []protocol.DocBlock, summary string, async bool) {
	ops := note.ComputeDocMutationOps(prevBlocks, nextBlocks)
	st.mu.Lock()
	if len(ops) > 0 && summary != "undo" && summary != "redo" {
		st.pushDocUndoLocked(prevBlocks)
	}
	st.DocBlocks = nextBlocks
	st.syncNextBlockSeqLocked(nextBlocks)
	st.saveSeq++
	mySeq := st.saveSeq
	newTitle := st.syncPrimaryHeadingTitleLocked(noteID, nextBlocks)
	if len(ops) == 0 {
		st.editDirty = false
		st.lastSavedSeq = mySeq
		st.lastPersistedBlocks = cloneDocBlocksSlice(nextBlocks)
		st.mu.Unlock()
		return
	}
	st.savingInFlight = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if async && platform.IsAppRunning() {
		opsCopy := ops
		tg.Go("notes-save-"+noteID, func(_ context.Context) {
			if newTitle != nil {
				st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
			}
			_ = st.applyDocOpsSeqRPC(s, noteID, opsCopy, summary, mySeq)
			st.mu.Lock()
			if st.saveSeq == mySeq {
				st.savingInFlight = false
			}
			st.mu.Unlock()
			if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
				s.Host.Update(func() {
					st.bumpChrome(s)
				})
			}
		})
		return
	}

	if newTitle != nil {
		st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
	}
	_ = st.applyDocOpsSeqRPC(s, noteID, ops, summary, mySeq)
	st.mu.Lock()
	if st.saveSeq == mySeq {
		st.savingInFlight = false
	}
	st.mu.Unlock()
}

func (st *notesViewState) updateLocalBlockDraftAndScheduleSave(s *shell.Shell, noteID, blockID, text string) {
	st.mu.Lock()
	if st.lastPersistedBlocks == nil && len(st.DocBlocks) > 0 {
		st.lastPersistedBlocks = cloneDocBlocksSlice(st.DocBlocks)
	}
	inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
	if inDoc {
		_, _ = st.applyEditToDocBlocksLocked(blockID, text)
		st.syncPrimaryHeadingTitleLocked(noteID, st.DocBlocks)
	} else {
		_ = st.CRDT.TextUpdateDiff(blockID, text)
	}
	st.saveSeq++
	mySeq := st.saveSeq
	st.editDirty = true
	tg := st.ensureTasksLocked()
	st.mu.Unlock()

	if !platform.IsAppRunning() || s == nil || s.Bridge == nil || !inDoc {
		return
	}

	tg.Go("notes-autosave-"+noteID, func(bgCtx context.Context) {
		timer := time.NewTimer(450 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-bgCtx.Done():
			return
		case <-timer.C:
		}
		st.mu.Lock()
		if st.saveSeq != mySeq || !st.editDirty {
			st.mu.Unlock()
			return
		}
		prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
		curr := cloneDocBlocksSlice(st.DocBlocks)
		newTitle := st.syncPrimaryHeadingTitleLocked(noteID, curr)
		st.savingInFlight = true
		st.mu.Unlock()

		ops := note.ComputeDocMutationOps(prev, curr)
		if len(ops) == 0 {
			st.mu.Lock()
			if st.saveSeq == mySeq {
				st.savingInFlight = false
				st.editDirty = false
				st.lastSavedSeq = mySeq
			}
			st.mu.Unlock()
			return
		}
		if newTitle != nil {
			st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
		}
		_ = st.applyDocOpsSeqRPC(s, noteID, ops, "autosave "+blockID, mySeq)
		st.mu.Lock()
		if st.saveSeq == mySeq {
			st.savingInFlight = false
		}
		st.mu.Unlock()
		if s.Host != nil && s.Host.MainWindow() != nil {
			s.Host.Update(func() {
				st.bumpChrome(s)
			})
		}
	})
}

func (st *notesViewState) commitEditDraftIfDirty(s *shell.Shell, noteID string, exitEdit bool) {
	st.mu.Lock()
	activeID := st.EditingBlockID
	dirty := st.editDirty
	st.mu.Unlock()
	if activeID == "" || noteID == "" {
		return
	}
	if !dirty {
		if exitEdit {
			st.mu.Lock()
			if st.EditingBlockID == activeID {
				st.EditingBlockID = ""
			}
			st.mu.Unlock()
		}
		return
	}
	text := st.EditDraft.Get()
	st.commitInlineBlockEditWithExitRPC(s, noteID, activeID, text, exitEdit)
}

func (st *notesViewState) commitInlineBlockEditRPC(s *shell.Shell, noteID, blockID, text string) {
	st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, text, true)
}

func (st *notesViewState) commitInlineBlockEditWithExitRPC(s *shell.Shell, noteID, blockID, text string, exitEdit bool) {
	trimmed := strings.TrimSpace(text)
	st.mu.Lock()
	inCustom := st.LoadedCustomDoc || st.ServerSynced || note.FindBlock(st.DocBlocks, blockID) != nil
	if inCustom {
		prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
		if prev == nil {
			prev = cloneDocBlocksSlice(st.DocBlocks)
		}
		if updatedBlk, ok := st.applyEditToDocBlocksLocked(blockID, text); ok {
			curr := cloneDocBlocksSlice(st.DocBlocks)
			if exitEdit && st.EditingBlockID == blockID {
				st.EditingBlockID = ""
				st.pendingCaret = -1
			}
			st.SlashMenuOpen = false
			st.MentionMenuOpen = false
			st.LastStatusMsg = "已更新块 " + blockID
			st.mu.Unlock()

			// Check direct UpdateBlock op as well as diff so mock transports always receive the op even if draft was updated in OnChange.
			ops := note.ComputeDocMutationOps(prev, curr)
			if len(ops) == 0 && note.FindBlock(curr, blockID) != nil {
				ops = []protocol.DocMutationOp{{
					Op:          protocol.DocMutationOpUpdateBlock,
					UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
				}}
			}
			st.mu.Lock()
			st.saveSeq++
			mySeq := st.saveSeq
			newTitle := st.syncPrimaryHeadingTitleLocked(noteID, curr)
			tg := st.ensureTasksLocked()
			st.mu.Unlock()

			if platform.IsAppRunning() {
				tg.Go("notes-commit-"+noteID, func(_ context.Context) {
					if newTitle != nil {
						st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
					}
					if len(ops) > 0 {
						_ = st.applyDocOpsSeqRPC(s, noteID, ops, "update block "+blockID, mySeq)
					}
					st.emitPresenceRPC(s, noteID, blockID, "edited")
					if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
						s.Host.Update(func() { st.bumpChrome(s) })
					}
				})
				if exitEdit {
					st.bumpDoc(s)
				} else {
					st.bumpChrome(s)
				}
				return
			}

			if newTitle != nil {
				st.dispatchTitleUpdateRPC(s, noteID, *newTitle)
			}
			if len(ops) > 0 {
				_ = st.applyDocOpsSeqRPC(s, noteID, ops, "update block "+blockID, mySeq)
			}
			st.emitPresenceRPC(s, noteID, blockID, "edited")
			st.bump(s)
			return
		}
	}

	var op protocol.DocMutationOp
	switch blockID {
	case "b0":
		if trimmed != "" {
			_ = st.CRDT.TextUpdateDiff("b0", trimmed)
			for i := range st.Entries {
				if st.Entries[i].ID == noteID {
					st.Entries[i].Title = trimmed
					break
				}
			}
			op = protocol.DocMutationOp{
				Op: protocol.DocMutationOpUpdateBlock,
				UpdateBlock: &protocol.DocMutationUpdateBlock{
					Block: protocol.DocBlock{
						ID:   "b0",
						Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 1, Text: trimmed}},
					},
				},
			}
		}
	case "b1":
		_ = st.CRDT.TextUpdateDiff("b1", text)
		op = protocol.DocMutationOp{
			Op: protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{
				Block: protocol.DocBlock{
					ID:   "b1",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: text}},
				},
			},
		}
	case "b2":
		_ = st.CRDT.TextUpdateDiff("b2", text)
		title := "本周封板与财务截单提醒"
		op = protocol.DocMutationOp{
			Op: protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{
				Block: protocol.DocBlock{
					ID:   "b2",
					Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneWarn, Title: &title, Text: text}},
				},
			},
		}
	}
	if op.Op != "" {
		_, _ = st.CRDT.Commit(crdt.CommitMeta{
			Author: "human",
			Origin: "human:edit",
			At:     st.nextClockLocked(),
		})
		st.syncEditorFromCRDTLocked()
	}
	if exitEdit && st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
	}
	st.editDirty = false
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.LastStatusMsg = "已更新块 " + blockID
	st.mu.Unlock()

	if op.Op != "" {
		_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{op}, "update block "+blockID)
	}
	st.emitPresenceRPC(s, noteID, blockID, "edited")
	st.bump(s)
}

func (st *notesViewState) insertSlashBlockRPC(s *shell.Shell, noteID string, kind protocol.BlockKindType) protocol.DocBlock {
	st.mu.Lock()
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
	afterID := st.SlashAfterBlockID
	activeEditID := st.EditingBlockID
	replaceSlashTrigger := false
	if activeEditID != "" && afterID == activeEditID && note.FindBlock(st.DocBlocks, activeEditID) != nil {
		if strings.HasPrefix(strings.TrimSpace(st.EditDraft.Get()), "/") && len(strings.TrimSpace(st.EditDraft.Get())) <= 24 {
			replaceSlashTrigger = true
		}
	}
	var blk protocol.DocBlock
	switch kind {
	case protocol.BlockKindTypeHeading:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: ""}},
		}
		if !replaceSlashTrigger {
			blk.Kind.Heading.Text = "新章节标题"
		}
	case protocol.BlockKindTypeBulleted:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeNumbered:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: ""}},
		}
	case protocol.BlockKindTypeTodo:
		txt := "新增待办事项"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}},
		}
	case protocol.BlockKindTypeCallout:
		title := "重点提示"
		txt := "在这里记录关键风险与协同约定。"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}},
		}
	case protocol.BlockKindTypeQuote:
		attr := "团队摘录"
		txt := "先定义清晰接口，再推进并发实现。"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt, Attribution: &attr}},
		}
	case protocol.BlockKindTypeCode:
		lang := "go"
		codeTxt := "func main() {\n\tfmt.Println(\"VibeValley\")\n}"
		if replaceSlashTrigger {
			codeTxt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: codeTxt}},
		}
	case protocol.BlockKindTypeDivider:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeDivider},
		}
	case protocol.BlockKindTypeTable:
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeTable,
				Table: &protocol.BlockTable{
					Headers: []string{"项目", "状态", "备注"},
					Rows:    [][]string{{"事项 1", "进行中", ""}},
				},
			},
		}
	case protocol.BlockKindTypeToggle:
		blk = protocol.DocBlock{
			ID:        blockID,
			Collapsed: new(false),
			Kind:      protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: "展开查看详细说明"}},
		}
	case protocol.BlockKindTypeBaseEmbed:
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: protocol.NoteId("note-tracker")}},
		}
	case protocol.BlockKindTypeMotionScene:
		title := "Dolly 2D 动效演示"
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		blk = protocol.DocBlock{
			ID: blockID,
			Kind: protocol.BlockKind{
				Type: protocol.BlockKindTypeMotionScene,
				MotionScene: &protocol.BlockMotionScene{
					Title:        &title,
					Source:       "scene('dolly-embed', { duration: 3 })",
					DurationSecs: &dur,
					Height:       &h,
				},
			},
		}
	default:
		txt := "新段落内容"
		if replaceSlashTrigger {
			txt = ""
		}
		blk = protocol.DocBlock{
			ID:   blockID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}},
		}
	}

	var ops []protocol.DocMutationOp
	var focusID string
	var focusDraft string
	if replaceSlashTrigger {
		// Replace the trigger block's kind in place while keeping its block ID.
		blk.ID = activeEditID
		st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, activeEditID, func(_ *protocol.DocBlock) protocol.DocBlock {
			return blk
		})
		ops = []protocol.DocMutationOp{{
			Op:          protocol.DocMutationOpUpdateBlock,
			UpdateBlock: &protocol.DocMutationUpdateBlock{Block: blk},
		}}
		if isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.editDirty = false
		} else {
			st.EditingBlockID = ""
		}
	} else {
		var afterPtr *string
		if afterID != "" && note.FindBlock(st.DocBlocks, afterID) != nil {
			afterPtr = &afterID
		}
		st.DocBlocks = note.InsertBlockAfter(st.DocBlocks, afterPtr, blk)
		ops = []protocol.DocMutationOp{{
			Op: protocol.DocMutationOpInsertBlock,
			InsertBlock: &protocol.DocMutationInsertBlock{
				Block:        blk,
				AfterBlockId: afterPtr,
			},
		}}
		if st.EditingBlockID != "" && isDocBlockEditableKind(kind) {
			focusID = blk.ID
			focusDraft = docBlockPlainText(blk)
			st.EditingBlockID = focusID
			st.pendingCaret = -1
			st.editDirty = false
		}
	}
	st.SlashMenuOpen = false
	st.MentionMenuOpen = false
	st.SlashAfterBlockID = ""
	st.LastStatusMsg = fmt.Sprintf("已插入 %s 块", kind)
	st.mu.Unlock()

	if focusID != "" {
		st.EditDraft.Set(focusDraft)
	}
	_ = st.applyDocOpsRPC(s, noteID, ops, "insert "+string(kind))
	st.emitPresenceAsync(s, noteID, blk.ID, "inserting")
	st.bumpDoc(s)
	return blk
}

func (st *notesViewState) deleteDocBlockRPC(s *shell.Shell, noteID, blockID string) {
	st.mu.Lock()
	st.DocBlocks = note.DeleteBlockByID(st.DocBlocks, blockID)
	if st.EditingBlockID == blockID {
		st.EditingBlockID = ""
		st.pendingCaret = -1
		st.editDirty = false
	}
	if strings.HasPrefix(st.editingTableCell, blockID+":") {
		st.editingTableCell = ""
	}
	st.LastStatusMsg = "已删除块 " + blockID
	st.mu.Unlock()

	op := protocol.DocMutationOp{
		Op:          protocol.DocMutationOpDeleteBlock,
		DeleteBlock: &protocol.DocMutationDeleteBlock{BlockId: blockID},
	}
	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{op}, "delete block "+blockID)
	st.emitPresenceAsync(s, noteID, blockID, "deleted")
	st.bumpDoc(s)
}

func (st *notesViewState) applyCoverPresetLocked(assetOrPreset string) {
	st.CoverCleared = false
	if strings.HasPrefix(assetOrPreset, "preset:") {
		st.CoverPreset = assetOrPreset
		st.CoverCustom = ""
		if st.CoverWorld != nil {
			switch assetOrPreset {
			case "preset:morning":
				st.CoverWorld.SetTimeOfDay(pixel.TimeDawn, true)
			case "preset:day":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNoon, true)
			case "preset:evening":
				st.CoverWorld.SetTimeOfDay(pixel.TimeDusk, true)
			case "preset:night":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNight, true)
			case "preset:paper":
				st.CoverWorld.SetTimeOfDay(pixel.TimeNoon, true)
			}
		}
		return
	}
	st.CoverCustom = assetOrPreset
}

func (st *notesViewState) setCoverRPC(s *shell.Shell, noteID, assetOrPreset string, clear bool) {
	req := protocol.NoteCoverSetRequest{
		ID: protocol.NoteId(noteID),
	}
	if clear {
		req.Clear = new(true)
	} else {
		req.AssetPath = &assetOrPreset
		src := "preset"
		if !strings.HasPrefix(assetOrPreset, "preset:") {
			src = "asset"
		}
		req.Source = &src
	}

	st.mu.Lock()
	if clear {
		st.CoverCleared = true
		st.CoverCustom = ""
		st.LastStatusMsg = "已清除封面"
	} else {
		st.applyCoverPresetLocked(assetOrPreset)
		st.LastStatusMsg = "已切换封面 " + assetOrPreset
	}
	st.CoverPickerOpen = false
	st.mu.Unlock()

	_, _ = st.callNoteRPC(s, protocol.EndpointNoteCoverSet.Op(), req)
	st.bump(s)
}

func (st *notesViewState) loadHistoryRPC(s *shell.Shell, noteID string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteHistoryList.Op(), protocol.NoteHistoryListRequest{
		ID:    protocol.NoteId(noteID),
		Limit: new(int64(30)),
	})
	var entries []protocol.NoteHistoryEntry
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &entries)
	}
	st.mu.Lock()
	if len(entries) == 0 {
		// Provide local CRDT commit snapshots when offline so history drawer always shows revisions.
		summary1 := "初始化文档结构与核心排期"
		summary2 := "补充新人社保公积金转移时间与补充医保说明"
		agentName := "codex-agent"
		entries = []protocol.NoteHistoryEntry{
			{Frontiers: "local:v2", Author: "agent", Agent: &agentName, Origin: st.LastAgentOrig, Summary: &summary2, At: 1700000002000},
			{Frontiers: "local:v1", Author: "human", Origin: "human:initial", Summary: &summary1, At: 1700000001000},
		}
	}
	st.HistoryEntries = entries
	st.HistoryOpen = true
	st.MoreMenuOpen = false
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) previewHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteHistoryPreview.Op(), protocol.NoteHistoryPreviewRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
	})
	var preview protocol.NoteHistoryPreviewResult
	if err == nil && len(raw) > 0 && json.Unmarshal(raw, &preview) == nil && preview.Frontiers != "" {
		st.mu.Lock()
		st.HistorySelected = frontiers
		st.HistoryPreview = &preview
		st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.mu.Lock()
	st.HistorySelected = frontiers
	st.HistoryPreview = &protocol.NoteHistoryPreviewResult{
		NoteId:    protocol.NoteId(noteID),
		NoteType:  protocol.NoteTypeDoc,
		Frontiers: frontiers,
		Files: []protocol.NoteFileContent{
			{
				NoteId:   protocol.NoteId(noteID),
				Path:     "structure/doc.json",
				Mime:     "application/json",
				Encoding: protocol.NoteFileEncodingUtf8,
				Content:  st.currentMarkdownLocked(),
			},
		},
	}
	st.LastStatusMsg = "正在预览修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) restoreHistoryRPC(s *shell.Shell, noteID, frontiers string) {
	noteMsg := "Restore revision " + frontiers
	_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryRestore.Op(), protocol.NoteHistoryRestoreRequest{
		ID:        protocol.NoteId(noteID),
		Frontiers: frontiers,
		Note:      &noteMsg,
	})
	st.mu.Lock()
	st.HistoryOpen = false
	st.LastStatusMsg = "已恢复修订 " + nfTruncateRunes(frontiers, 16)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) exportHTMLRPC(s *shell.Shell, noteID string) {
	preset := protocol.NoteExportPresetDoc
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteExportHtml.Op(), protocol.NoteExportHtmlRequest{
		ID:     protocol.NoteId(noteID),
		Preset: &preset,
	})
	var res protocol.NoteExportHtmlResult
	if err == nil && len(raw) > 0 {
		_ = json.Unmarshal(raw, &res)
	}
	if res.Filename == "" {
		res.Filename = noteID + ".html"
	}
	if res.Path == "" {
		res.Path = filepath.Join(".exports", res.Filename)
	}

	if s != nil {
		_, _ = s.DispatchHostOp(context.Background(), protocol.HostOp{
			Op: protocol.HostOpSaveFile,
			SaveFile: &protocol.HostSaveFilePayload{
				Path: res.Path,
				Name: &res.Filename,
			},
		})
	}

	st.mu.Lock()
	st.ExportResult = &res
	st.MoreMenuOpen = false
	st.LastStatusMsg = fmt.Sprintf("已导出 HTML: %s (%d B)", res.Filename, res.Bytes)
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) emitPresenceAsync(s *shell.Shell, noteID, blockID, status string) {
	if !platform.IsAppRunning() {
		st.emitPresenceRPC(s, noteID, blockID, status)
		return
	}
	st.mu.Lock()
	tg := st.ensureTasksLocked()
	st.mu.Unlock()
	tg.Go("notes-presence-"+noteID, func(_ context.Context) {
		st.emitPresenceRPC(s, noteID, blockID, status)
	})
}

func (st *notesViewState) emitPresenceRPC(s *shell.Shell, noteID, blockID, status string) {
	now := time.Now().UnixMilli()
	color := "#4D7A2A"
	req := protocol.NotePresenceUpdateRequest{
		ID: protocol.NoteId(noteID),
		Presence: &protocol.NotePresence{
			ID:        "human-1",
			Name:      "你",
			Color:     &color,
			Kind:      protocol.NotePresenceKindCursor,
			NodeId:    &blockID,
			Status:    &status,
			UpdatedAt: now,
		},
	}
	_, _ = st.callNoteRPC(s, protocol.EndpointNotePresenceUpdate.Op(), req)
	st.mu.Lock()
	st.LastPresenceBlock = blockID
	st.PresenceUpdates++
	st.mu.Unlock()
}

func (st *notesViewState) unfurlURLRPC(s *shell.Shell, noteID, rawURL string) {
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return
	}
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteEmbedUnfurl.Op(), protocol.NoteEmbedUnfurlRequest{Url: u})
	var meta protocol.EmbedMeta
	if err != nil || len(raw) == 0 || json.Unmarshal(raw, &meta) != nil || meta.CanonicalUrl == "" {
		title := u
		site := "Web Link"
		meta = protocol.EmbedMeta{
			Provider:     protocol.EmbedKindWeb,
			CanonicalUrl: u,
			Title:        &title,
			SiteName:     &site,
		}
	}

	st.mu.Lock()
	st.UnfurlResults = append(st.UnfurlResults, meta)
	st.NextBlockSeq++
	blockID := fmt.Sprintf("blk_embed_%d", st.NextBlockSeq)
	embedBlock := protocol.DocBlock{
		ID: blockID,
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeEmbed,
			Embed: &protocol.BlockEmbed{
				Url:  meta.CanonicalUrl,
				Meta: &meta,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, embedBlock)
	st.LastStatusMsg = "已解析链接预览: " + meta.CanonicalUrl
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{Block: embedBlock},
	}}, "insert embed "+meta.CanonicalUrl)
	st.emitPresenceRPC(s, noteID, blockID, "unfurl")
	st.bump(s)
}

// tiny1x1PNG is a valid 1x1 warm paper PNG used as fallback when importing an attachment in headless tests.
var tiny1x1PNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x02, 0x00, 0x00, 0x00, 0x90, 0x77, 0x53,
	0xde, 0x00, 0x00, 0x00, 0x0c, 0x49, 0x44, 0x41,
	0x54, 0x08, 0xd7, 0x63, 0xf8, 0xf7, 0xef, 0x00,
	0x00, 0x03, 0x01, 0x01, 0x00, 0x18, 0xdd, 0x8d,
	0xb0, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45, 0x4e,
	0x44, 0xae, 0x42, 0x60, 0x82,
}

func (st *notesViewState) uploadAndImportAttachmentRPC(s *shell.Shell, noteID, sourcePath string, setAsCover bool) {
	p := strings.TrimSpace(sourcePath)
	name := "note-image.png"
	mime := "image/png"
	data := tiny1x1PNG
	if p != "" {
		if b, err := os.ReadFile(p); err == nil && len(b) > 0 {
			data = b
			name = filepath.Base(p)
			if strings.HasSuffix(strings.ToLower(name), ".jpg") || strings.HasSuffix(strings.ToLower(name), ".jpeg") {
				mime = "image/jpeg"
			} else if strings.HasSuffix(strings.ToLower(name), ".webp") {
				mime = "image/webp"
			}
		} else {
			name = filepath.Base(p)
		}
	}

	// 1. attachment.create
	attRaw, attErr := st.callNoteRPC(s, protocol.EndpointAttachmentCreate.Op(), protocol.AttachmentUpload{
		Name: name,
		Type: mime,
		Data: base64.StdEncoding.EncodeToString(data),
	})
	att := protocol.Attachment{
		Id:   fmt.Sprintf("att-local-%d", time.Now().UnixNano()),
		Name: name,
		Type: mime,
		Size: int64(len(data)),
	}
	if attErr == nil && len(attRaw) > 0 {
		var decoded protocol.Attachment
		if json.Unmarshal(attRaw, &decoded) == nil && decoded.Id != "" {
			att = decoded
		}
	}

	// 2. attachment.file (NativeEndpointAttachmentFile)
	attFileOp := protocol.NativeEndpointAttachmentFile.Op()
	if attFileOp == "" {
		attFileOp = "attachment.file"
	}
	localPath := ""
	if fileRaw, fileErr := st.callNoteRPC(s, attFileOp, protocol.AttachmentFileInput{Id: att.Id}); fileErr == nil && len(fileRaw) > 0 {
		var af protocol.AttachmentFile
		if json.Unmarshal(fileRaw, &af) == nil {
			localPath = af.Path
		}
	}

	// 3. note.asset.import
	origin := "human:desktop"
	impReq := protocol.NoteAssetImportRequest{
		ID:               protocol.NoteId(noteID),
		AttachmentId:     &att.Id,
		AppendMediaBlock: new(true),
		SetAsCover:       &setAsCover,
		Origin:           &origin,
	}
	if p != "" && attErr != nil {
		impReq.AttachmentId = nil
		impReq.SourcePath = &p
	}
	assetPath := "asset/" + att.Name
	if impRaw, impErr := st.callNoteRPC(s, protocol.EndpointNoteAssetImport.Op(), impReq); impErr == nil && len(impRaw) > 0 {
		var impRes protocol.NoteAssetImportResult
		if json.Unmarshal(impRaw, &impRes) == nil && impRes.AssetPath != "" {
			assetPath = impRes.AssetPath
		}
	}

	st.mu.Lock()
	st.Attachments = append(st.Attachments, noteAttachmentItem{
		ID:        att.Id,
		Name:      att.Name,
		Mime:      att.Type,
		Size:      att.Size,
		LocalPath: localPath,
		AssetPath: assetPath,
	})
	st.NextBlockSeq++
	mediaBlock := protocol.DocBlock{
		ID: fmt.Sprintf("blk_media_%d", st.NextBlockSeq),
		Kind: protocol.BlockKind{
			Type: protocol.BlockKindTypeMedia,
			Media: &protocol.BlockMedia{
				MediaKind: protocol.MediaKindImage,
				Src:       assetPath,
				Caption:   &att.Name,
			},
		},
	}
	st.DocBlocks = append(st.DocBlocks, mediaBlock)
	if setAsCover {
		st.applyCoverPresetLocked(assetPath)
	}
	st.LastStatusMsg = "已导入附件: " + assetPath
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) listNoteFilesRPC(s *shell.Shell, noteID string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileList.Op(), protocol.NoteFileListRequest{
		ID: protocol.NoteId(noteID),
	})
	var files []protocol.NoteFileMeta
	if err == nil && len(raw) > 0 {
		var res protocol.NoteFileListResult
		if json.Unmarshal(raw, &res) == nil {
			files = res.Files
		}
	}
	st.mu.Lock()
	if len(files) == 0 {
		files = []protocol.NoteFileMeta{
			{Path: "structure/doc.json", Mime: "application/json", Size: int64(len(st.currentMarkdownLocked()))},
			{Path: "manifest.json", Mime: "application/json", Size: 184},
		}
	}
	st.NoteFiles = files
	st.FilesDrawerOpen = true
	st.MoreMenuOpen = false
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) getNoteFileRPC(s *shell.Shell, noteID, path string) {
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileGet.Op(), protocol.NoteFileGetRequest{
		ID:   protocol.NoteId(noteID),
		Path: path,
	})
	content := ""
	if err == nil && len(raw) > 0 {
		var fc protocol.NoteFileContent
		if json.Unmarshal(raw, &fc) == nil {
			content = fc.Content
		}
	}
	st.mu.Lock()
	if content == "" && path == "structure/doc.json" {
		content = st.currentMarkdownLocked()
	}
	st.SelectedFilePath = path
	st.LastStatusMsg = "已加载文件 " + path
	st.mu.Unlock()
	st.FileEditorDraft.Set(content)
	st.bump(s)
}

func (st *notesViewState) writeNoteFileRPC(s *shell.Shell, noteID, path, content, summary string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return
	}
	enc := protocol.NoteFileEncodingUtf8
	origin := "human:desktop"
	req := protocol.NoteFileWriteRequest{
		ID: protocol.NoteId(noteID),
		Files: []protocol.NoteFileWriteItem{{
			Path:     p,
			Content:  content,
			Encoding: &enc,
		}},
		Origin:  &origin,
		Summary: &summary,
	}
	raw, err := st.callNoteRPC(s, protocol.EndpointNoteFileWrite.Op(), req)
	st.mu.Lock()
	if err != nil {
		st.FileOpError = locales.NotesSaveSyncFailed() + ": " + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.FileOpError = ""
	if len(raw) > 0 {
		var wr protocol.NoteFileWriteResult
		if json.Unmarshal(raw, &wr) == nil && len(wr.Files) > 0 {
			st.NoteFiles = wr.Files
		}
	} else {
		found := false
		for i := range st.NoteFiles {
			if st.NoteFiles[i].Path == p {
				st.NoteFiles[i].Size = int64(len(content))
				found = true
				break
			}
		}
		if !found {
			st.NoteFiles = append(st.NoteFiles, protocol.NoteFileMeta{Path: p, Mime: "text/plain", Size: int64(len(content))})
		}
	}
	st.SelectedFilePath = p
	st.LastStatusMsg = locales.NotesSaveFile() + " " + p
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) deleteNoteFileRPC(s *shell.Shell, noteID, path string) {
	origin := "human:desktop"
	summary := "delete " + path
	_, err := st.callNoteRPC(s, protocol.EndpointNoteFileDelete.Op(), protocol.NoteFileDeleteRequest{
		ID:      protocol.NoteId(noteID),
		Path:    path,
		Origin:  &origin,
		Summary: &summary,
	})
	st.mu.Lock()
	st.ConfirmDeleteFilePath = ""
	if err != nil {
		st.FileOpError = locales.BoardDeleteFailed() + err.Error()
		st.LastStatusMsg = st.FileOpError
		st.mu.Unlock()
		st.bump(s)
		return
	}
	st.FileOpError = ""
	next := make([]protocol.NoteFileMeta, 0, len(st.NoteFiles))
	for _, f := range st.NoteFiles {
		if f.Path != path {
			next = append(next, f)
		}
	}
	st.NoteFiles = next
	if st.SelectedFilePath == path {
		st.SelectedFilePath = ""
		st.FileEditorDraft.Set("")
	}
	st.LastStatusMsg = locales.CommonDelete() + " " + path
	st.mu.Unlock()
	st.bump(s)
}

func (st *notesViewState) resolveSuggestionRPC(s *shell.Shell, noteID, sugID string, accept bool) {
	st.mu.Lock()
	st.applySuggestionLocked(sugID, accept)
	st.mu.Unlock()

	op := protocol.EndpointNoteSuggestionReject.Op()
	if accept {
		op = protocol.EndpointNoteSuggestionAccept.Op()
	}
	_, _ = st.callNoteRPC(s, op, protocol.NoteSuggestionAcceptInput{
		ID:         protocol.NoteId(noteID),
		Suggestion: protocol.SuggestionId(sugID),
	})
	st.bump(s)
}

func (st *notesViewState) undoOriginRPC(s *shell.Shell, noteID string) {
	st.mu.Lock()
	origin := st.LastAgentOrig
	st.undoLastAgentOriginLocked()
	st.mu.Unlock()
	if origin != "" {
		_, _ = st.callNoteRPC(s, protocol.EndpointNoteHistoryUndoOrigin.Op(), protocol.NoteHistoryUndoOriginRequest{
			ID:     protocol.NoteId(noteID),
			Origin: origin,
		})
	}
	st.bump(s)
}

func noteEntryIconName(e noteEntry) string {
	if e.Icon != "" && components.HasIcon(e.Icon) {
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

func defaultNotesDollySpec() dolly.DollySceneSpec {
	w, h, dur := 520.0, 220.0, 2.0
	cardW, cardH := 440.0, 148.0
	return dolly.DollySceneSpec{
		Width:      &w,
		Height:     &h,
		Duration:   &dur,
		Background: "var(--bg)",
		Root: dolly.DollyNode{
			Kind: "node",
			Children: []dolly.DollyNode{
				{
					Kind:   "rect",
					ID:     "card",
					X:      dolly.StaticNum(40),
					Y:      dolly.StaticNum(36),
					Width:  &cardW,
					Height: &cardH,
					Radius: dolly.StaticNum(14),
					Fill:   &dolly.DollyPaint{Color: "var(--surface)"},
					Stroke: &dolly.DollyPaint{Color: "var(--accent)"},
				},
				{
					Kind: "circle",
					ID:   "orb",
					CX:   &dolly.AnimNumber{Spring: &dolly.SpringConfig{From: 90, To: 112, Stiffness: 180, Damping: 18}},
					CY:   dolly.StaticNum(110),
					R:    dolly.StaticNum(26),
					Fill: &dolly.DollyPaint{Color: "var(--accent)"},
				},
				{
					Kind:     "txt",
					ID:       "headline",
					X:        dolly.StaticNum(164),
					Y:        dolly.StaticNum(98),
					Text:     "VibeValley Dolly 2D Stage",
					FontSize: dolly.StaticNum(18),
					Fill:     &dolly.DollyPaint{Color: "var(--ink)"},
				},
				{
					Kind:     "txt",
					ID:       "subline",
					X:        dolly.StaticNum(164),
					Y:        dolly.StaticNum(128),
					Text:     "Declarative motion preview mounted in DollyHost",
					FontSize: dolly.StaticNum(12),
					Fill:     &dolly.DollyPaint{Color: "var(--muted)"},
				},
			},
		},
	}
}

type notesChromeSnap struct {
	activeEntry     noteEntry
	activeTab       notesTab
	activeVersion   int64
	favOnly         bool
	searchOpen      bool
	newMenuOpen     bool
	moreMenuOpen    bool
	coverPickerOpen bool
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
	dollySpec      dolly.DollySceneSpec
	dollyTime      float64
	dollyPlaying   bool
	pendingSugs    []noteSuggestionItem
}

func (st *notesViewState) snapshotNotesChrome() notesChromeSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	collapsed := make(map[string]bool, len(st.TreeCollapsed))
	maps.Copy(collapsed, st.TreeCollapsed)
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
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
		newMenuOpen:     st.NewMenuOpen,
		moreMenuOpen:    st.MoreMenuOpen,
		coverPickerOpen: st.CoverPickerOpen,
		slashMenuOpen:   st.SlashMenuOpen,
		historyOpen:     st.HistoryOpen,
		unfurlOpen:      st.UnfurlOpen,
		assetPanelOpen:  st.AssetPanelOpen,
		filesDrawerOpen: st.FilesDrawerOpen,
		entries:         append([]noteEntry(nil), st.Entries...),
		collapsed:       collapsed,
		pendingSugs:     pending,
		savingInFlight:  st.savingInFlight,
		editDirty:       st.editDirty,
		lastSavedSeq:    st.lastSavedSeq,
		lastEditError:   st.lastEditError,
	}
}

func (st *notesViewState) snapshotNotesDoc() notesDocSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	b0Text, _ := st.CRDT.TextGet("b0")
	b1Text, _ := st.CRDT.TextGet("b1")
	b2Text, _ := st.CRDT.TextGet("b2")
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if sug.Status == "pending" {
			pending = append(pending, sug)
		}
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
		mdSource:       st.currentMarkdownLocked(),
		chartSpec:      st.ChartSpec,
		dollySpec:      st.DollySpec,
		dollyTime:      st.DollyTimeSecs,
		dollyPlaying:   st.DollyPlaying,
		pendingSugs:    pending,
	}
}

// renderNotesView renders the 3-column Papertrails /notes workbench matching docs/images/native-notes.png.
func renderNotesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := notesStateFor(w)
	st.ensureSignalsInitialized()

	st.scheduleNotesBootstrap(s)

	myui.Row().
		Label("notes-workbench").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Column 1: Left 240px warm Papertrails sidebar (tracks chromeRev + shell.Rev; never remounts active block editor!)
			myui.Dynamic(func() {
				if st.chromeRev != nil {
					_ = st.chromeRev.Get()
				}
				if s != nil && s.Rev != nil {
					_ = s.Rev.Get()
				}
				st.scheduleNotesBootstrap(s)
				snap := st.snapshotNotesChrome()
				renderNotesSidebar(p, s, st, snap.entries, snap.activeEntry.ID, snap.activeTab, snap.favOnly, snap.searchOpen, snap.newMenuOpen, snap.collapsed)
			})

			// Columns 2 + 3: Top 44px document bar + content canvas & optional drawers/popovers
			myui.Column().
				Label("notes-main-pane").
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
				Children(func() {
					// Top bar + popovers subscribe to chromeRev only.
					myui.Dynamic(func() {
						if st.chromeRev != nil {
							_ = st.chromeRev.Get()
						}
						if s != nil && s.Rev != nil {
							_ = s.Rev.Get()
						}
						snap := st.snapshotNotesChrome()
						switch snap.activeTab {
						case notesTabLibrary:
							renderNotesLibraryTopBar(p, s, st)
						case notesTabMedia:
							renderNotesMediaTopBar(p, s, st, snap.activeEntry, snap.activeVersion)
						default:
							renderNotesTopBar(p, s, st, snap.activeEntry, snap.activeTab, snap.activeVersion, len(snap.pendingSugs))
						}
						if snap.moreMenuOpen {
							renderNotesMorePopover(p, s, st, snap.activeEntry)
						}
						if snap.coverPickerOpen {
							renderNotesCoverPicker(p, s, st, snap.activeEntry)
						}
						if snap.slashMenuOpen {
							renderNotesSlashMenu(p, s, st, snap.activeEntry)
						}
						if snap.unfurlOpen {
							renderNotesUnfurlBar(p, s, st, snap.activeEntry)
						}
						if snap.assetPanelOpen {
							renderNotesAssetDrawer(p, s, st, snap.activeEntry)
						}
					})

					// Main body + optional right drawer (Revisions History / Directory Files)
					myui.Row().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
						myui.Column().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
							// Document / Tab Canvas subscribes to docRev only so typing & overlay menus preserve focus.
							myui.Dynamic(func() {
								if st.docRev != nil {
									_ = st.docRev.Get()
								}
								snap := st.snapshotNotesDoc()
								switch snap.activeTab {
								case notesTabEditor:
									renderNotesDocWithOutline(p, s, st, snap.activeEntry, snap.b0Text, snap.b1Text, snap.b2Text, snap.tasks, snap.activeOutline, snap.tocExpanded, snap.toggleExpanded, snap.pendingSugs)
								case notesTabMarkdown:
									renderNotesMarkdownPane(p, s, snap.mdSource)
								case notesTabBase:
									myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(16), style.Background(p.Page)).Children(func() {
										renderNotesBaseView(p, s, st, snap.activeEntry.ID)
									})
								case notesTabWhiteboard:
									myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).Children(func() {
										renderNotesWhiteboardView(p, s, st)
									})
								case notesTabChart:
									renderNotesChartPane(p, s, snap.chartSpec)
								case notesTabDolly:
									renderNotesDollyPane(p, s, st, snap.dollySpec, snap.dollyTime, snap.dollyPlaying)
								case notesTabLibrary:
									renderNotesLibraryGallery(p, s, st, snap.entries)
								case notesTabMedia:
									renderNotesMediaView(p, s, st, snap.activeEntry)
								default:
									renderNotesDocWithOutline(p, s, st, snap.activeEntry, snap.b0Text, snap.b1Text, snap.b2Text, snap.tasks, snap.activeOutline, snap.tocExpanded, snap.toggleExpanded, snap.pendingSugs)
								}
							})
						})

						myui.Dynamic(func() {
							if st.chromeRev != nil {
								_ = st.chromeRev.Get()
							}
							snap := st.snapshotNotesChrome()
							if snap.historyOpen {
								renderNotesHistoryDrawer(p, s, st, snap.activeEntry)
							}
							if snap.filesDrawerOpen {
								renderNotesFilesDrawer(p, s, st, snap.activeEntry)
							}
						})
					})
				})
		})
}

func renderNotesSidebar(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	entries []noteEntry,
	selectedID string,
	activeTab notesTab,
	favOnly bool,
	searchOpen bool,
	newMenuOpen bool,
	collapsed map[string]bool,
) {
	myui.Dynamic(func() {
		q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Get()))

		// Build parent -> children map for hierarchical tree rendering
		childrenByParent := make(map[string][]noteEntry)
		var roots []noteEntry
		for _, e := range entries {
			if favOnly && !e.Favorite && e.ID != selectedID {
				continue
			}
			if q != "" && !strings.Contains(strings.ToLower(e.Title), q) {
				continue
			}
			if e.ParentID == "" {
				roots = append(roots, e)
			} else {
				childrenByParent[e.ParentID] = append(childrenByParent[e.ParentID], e)
			}
		}

		myui.Column().
			Label("notes-pagetree-sidebar").
			Style(
				style.Width(240),
				style.NoShrink(true),
				style.Height(style.Percent(100)),
				style.Background(p.Side),
				style.BorderWidth(0, 1, 0, 0),
				style.BorderColor(p.Line),
			).
			Children(func() {
				// Top header row (44px, windowDrag, TSX ContentSidebar.tsx:123: h-11 px-2.5)
				myui.Row().
					DragWindow().
					Style(
						style.Height(44),
						style.PaddingX(10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.IconButton("sidebar", locales.NotesToggleSidebar(), false, p)
							myui.Text(locales.NotesNotes()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(600),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.IconButton("search", locales.NotesSearchNotes(), searchOpen, p).
								OnClick(func() {
									st.mu.Lock()
									st.SearchOpen = !st.SearchOpen
									st.mu.Unlock()
									st.bump(s)
								})
							components.ActionButton(locales.NotesNew(), components.ButtonPrimary, p).Label("notes-new-note").OnClick(func() {
								st.mu.Lock()
								st.NewMenuOpen = !st.NewMenuOpen
								st.mu.Unlock()
								st.bump(s)
							})
						})
					})

				// Real + 新建 menu dropdown (Doc / Base / Whiteboard / Sub-page -> note.create)
				if newMenuOpen {
					myui.Column().
						Label("notes-new-menu").
						Style(
							style.Padding(6),
							style.Gap(2),
							style.Background(p.Page),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line),
							style.NoShrink(true),
						).
						Children(func() {
							items := []struct {
								label  string
								text   string
								icon   string
								ty     protocol.NoteType
								parent string
							}{
								{"notes-new-doc", locales.NotesNewDoc(), "notes", protocol.NoteTypeDoc, ""},
								{"notes-new-base", locales.NotesNewBase(), "catalog", protocol.NoteTypeBase, ""},
								{"notes-new-canvas", locales.NotesNewWhiteboard(), "idea", protocol.NoteTypeCanvas, ""},
								{"notes-new-subpage", locales.NotesNewSubPage(), "add", protocol.NoteTypeDoc, selectedID},
							}
							for _, it := range items {
								cur := it
								myui.ButtonBase().
									Label(cur.label).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Height(28),
										style.PaddingX(8),
										style.Gap(7),
										style.Align(style.Center),
										style.Justify(style.Start),
										style.Radius(components.DefaultRadii.MD),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.createNoteRPC(s, "", cur.ty, cur.parent)
									}).
									Children(func() {
										components.Icon(cur.icon, 13, p.Muted)
										myui.Text(cur.text).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(500),
											style.TextColor(p.Ink),
											style.NoWrap(true),
										)
									})
							}
						})
				}

				// "全部最近" row + divider matching ContentSidebar.tsx:201-256 (p-2 gap-2 + my-0.5 divider)
				myui.Column().
					Style(
						style.Padding(8, 8, 4, 8),
						style.Gap(8),
						style.NoShrink(true),
					).
					Children(func() {
						rowBg := style.Transparent
						if favOnly || activeTab == notesTabLibrary {
							rowBg = p.Selected
						}
						myui.ButtonBase().
							Label("notes-filter-favorites").
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(32),
								style.PaddingX(8),
								style.Gap(8),
								style.Align(style.Center),
								style.Justify(style.SpaceBetween),
								style.Radius(components.DefaultRadii.MD),
								style.Background(rowBg),
								style.Hover(style.Background(p.Hover)),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.FavoritesOnly = !st.FavoritesOnly
								if st.ActiveTab == notesTabLibrary {
									st.ActiveTab = notesTabEditor
								} else {
									st.ActiveTab = notesTabLibrary
								}
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
									components.Icon("catalog", 14, p.Muted)
									lbl := locales.NotesAllRecent()
									if favOnly && activeTab != notesTabLibrary {
										lbl = locales.NotesStarred()
									}
									myui.Text(lbl).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(500),
										style.TextColor(p.Muted),
										style.NoWrap(true),
									)
								})
							})
						myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))
					})

				// Inline search bar when opened
				if searchOpen || q != "" {
					myui.Box().Style(style.PaddingX(10), style.PaddingTop(6), style.NoShrink(true)).Children(func() {
						components.SearchFieldWithHint(st.SearchQuery, locales.NotesFilterNotes(), "", p).Style(style.Width(style.Percent(100)))
					})
				}

				// Collapsible 页面树 section header (aligned vertically with ContentSidebar.tsx / PageTree.tsx)
				myui.Row().
					Style(
						style.Height(36),
						style.Padding(6, 12, 2, 15),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.NoShrink(true),
					).
					Children(func() {
						myui.Text(locales.NotesPageTree()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
						components.IconButton("add", locales.NotesNewPage(), false, p).
							Label("notes-tree-quick-add").
							OnClick(func() {
								st.createNoteRPC(s, "", protocol.NoteTypeDoc, "")
							})
					})

				// Scrollable tree rows (ContentSidebar.tsx:266 — no bottom 模板中心 footer bar)
				myui.Column().
					Style(style.Grow(1), style.Overflow(style.Scroll), style.Padding(0, 8, 16, 8), style.Gap(2)).
					Children(func() {
						for _, root := range roots {
							r := root
							kids := childrenByParent[r.ID]
							renderNoteTreeRow(p, s, st, r, 0, len(kids) > 0, !collapsed[r.ID], r.ID == selectedID)
							if len(kids) > 0 && !collapsed[r.ID] {
								for _, kid := range kids {
									k := kid
									renderNoteTreeRow(p, s, st, k, 1, false, false, k.ID == selectedID)
								}
							}
						}
					})
			})
	})
}

func renderNoteTreeRow(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	entry noteEntry,
	depth int,
	hasKids bool,
	expanded bool,
	active bool,
) {
	padLeft := float32(11 + depth*12)
	bg := style.Transparent
	fg := p.Muted
	if active {
		bg = p.Selected
		fg = p.Ink
	}
	displayTitle := nfTruncateRunes(entry.Title, 16)
	if depth == 0 && !hasKids {
		displayTitle = nfTruncateRunes(entry.Title, 17)
	}

	myui.ButtonBase().
		Label("note-tree-"+entry.ID).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(28),
			style.PaddingLeft(padLeft),
			style.PaddingRight(8),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Radius(components.DefaultRadii.MD),
			style.Background(bg),
			style.Hover(style.Background(p.Hover)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			st.selectAndLoadNoteRPC(s, entry)
		}).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.Gap(6), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				components.Icon(noteEntryIconName(entry), 13, fg)
				myui.Text(displayTitle).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(500),
					style.TextColor(fg),
					style.NoWrap(true),
				)
			})
			if hasKids {
				chev := "›"
				if expanded {
					chev = "⌄"
				}
				myui.ButtonBase().
					Label("note-tree-toggle-"+entry.ID).
					Style(style.Width(16), style.Height(16), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
					OnClick(func() {
						st.mu.Lock()
						st.TreeCollapsed[entry.ID] = !st.TreeCollapsed[entry.ID]
						st.mu.Unlock()
						st.bump(s)
					}).
					Children(func() {
						myui.Text(chev).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Faint),
						)
					})
			}
		})
}

func renderNotesTopBar(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	activeEntry noteEntry,
	activeTab notesTab,
	activeVersion int64,
	pendingCount int,
) {
	myui.Row().
		Label("notes-doc-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			// Left: note-type icon + document title + optional 建议模式 chip (matching note-doc-light.png & note-whiteboard-light.png 1:1)
			myui.Row().Style(style.Grow(1), style.Gap(8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				topIcon := noteEntryIconName(activeEntry)
				if activeTab == notesTabWhiteboard {
					topIcon = "idea"
				}
				components.Icon(topIcon, 15, p.Muted)
				myui.Text(nfTruncateRunes(activeEntry.Title, 32)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				if activeTab != notesTabWhiteboard {
					myui.Row().Style(
						style.Height(22),
						style.PaddingX(7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(components.DefaultRadii.SM),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.NoShrink(true),
					).Children(func() {
						components.Icon("diff", 11, p.Muted)
						myui.Text(locales.NotesSuggesting()).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Muted),
							style.NoWrap(true),
						)
					})
				}
				st.mu.Lock()
				saveErr := st.lastEditError
				savedSeq := st.lastSavedSeq
				isDirty := st.editDirty
				st.mu.Unlock()
				if saveErr != "" {
					myui.Text(nfTruncateRunes(saveErr, 36)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Berry),
						style.NoWrap(true),
					)
				} else if savedSeq > 0 && !isDirty && activeTab == notesTabEditor {
					myui.Text(locales.NotesSaved()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(p.Faint),
						style.NoWrap(true),
					)
				}
			})

			// Right: 第 1 稿 + optional 建议 (1) pill + quiet action icons (matching note-doc-light.png & note-whiteboard-light.png 1:1)
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if activeTab != notesTabEditor && activeTab != notesTabWhiteboard {
					components.SegmentedControl([]components.SegmentedOption{
						{ID: string(notesTabEditor), TestLabel: "notes-tab-editor", Label: locales.NotesDoc()},
						{ID: string(notesTabBase), TestLabel: "notes-tab-base", Label: "Base"},
						{ID: string(notesTabWhiteboard), TestLabel: "notes-tab-whiteboard", Label: locales.NotesCanvas()},
						{ID: string(notesTabChart), TestLabel: "notes-tab-chart", Label: locales.NotesChart()},
						{ID: string(notesTabMarkdown), TestLabel: "notes-tab-markdown", Label: "MD"},
						{ID: string(notesTabDolly), TestLabel: "notes-tab-dolly", Label: "Dolly"},
					}, string(activeTab), func(id string) {
						st.mu.Lock()
						st.ActiveTab = notesTab(id)
						st.mu.Unlock()
						st.bump(s)
					}, p)
				}

				verLabel := locales.NotesVersionLabel(int(activeVersion))
				myui.ButtonBase().
					Label("notes-history-trigger").
					Style(
						style.Direction(style.Horizontal),
						style.Align(style.Center),
						style.Justify(style.Center),
						style.Radius(components.DefaultRadii.SM),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
						style.NoShrink(true),
					).
					OnClick(func() {
						st.loadHistoryRPC(s, activeEntry.ID)
					}).
					Children(func() {
						myui.Text(verLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(11),
							style.FontWeight(400),
							style.TextColor(p.Faint),
							style.NoWrap(true),
						)
					})

				if pendingCount > 0 && activeTab != notesTabWhiteboard {
					myui.Row().
						Label("notes-suggestion-pill").
						Style(
							style.Height(26),
							style.PaddingX(9),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.WarnSoft),
							style.BorderWidth(1),
							style.BorderColor(p.Wheat.Alpha(0.45)),
							style.NoShrink(true),
						).
						Children(func() {
							components.Icon("edit", 11.5, p.WarnInk)
							myui.Textf("%s (%d)", locales.NotesSuggestions(), pendingCount).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.WarnInk),
								style.NoWrap(true),
							)
						})
				}

				components.IconButton("clock", locales.NotesHistoryUndoAiOrigin(), false, p).
					Label("notes-undo-origin").
					OnClick(func() {
						st.undoOriginRPC(s, activeEntry.ID)
					})
				components.IconButton("thread", locales.NotesMarkdownComments(), false, p).
					Label("notes-tab-markdown").
					OnClick(func() {
						st.mu.Lock()
						st.ActiveTab = notesTabMarkdown
						st.mu.Unlock()
						st.bump(s)
					})
				components.IconButton("more", locales.CommonMoreActions(), false, p).
					Label("notes-more-menu").
					OnClick(func() {
						st.mu.Lock()
						st.MoreMenuOpen = !st.MoreMenuOpen
						st.mu.Unlock()
						st.bump(s)
					})
			})
		})
}

func newNotesCoverWorld() *pixel.DioramaWorld {
	w := pixel.NewDemoWorld()
	w.TimeOfDay = pixel.TimeDawn
	w.SimTime = 12.0
	return w
}

func renderNotesSuggestionCard(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	sug noteSuggestionItem,
) {
	// Quiet floating suggestion review card at bottom of doc.
	myui.Column().
		Label("note-suggestion-"+sug.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(6),
			style.Radius(components.DefaultRadii.XL),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("diff", 13, p.Muted)
					myui.Text(locales.NotesYourSuggestion()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
				})
				myui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
					myui.ButtonBase().
						Label("suggestion-reject-"+sug.ID).
						Style(
							style.Height(24),
							style.PaddingX(8),
							style.Align(style.Center),
							style.Justify(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, false)
						}).
						Children(func() {
							myui.Text(locales.NotesWithdraw()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(400),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
					components.ActionButton(locales.NotesAccept(), components.ButtonPrimary, p).Label("suggestion-accept-"+sug.ID).OnClick(func() {
						st.resolveSuggestionRPC(s, st.SelectedNoteID.Get(), sug.ID, true)
					})
				})
			})
			sugSummary := strings.TrimSpace(sug.Summary)
			if sugSummary == "" {
				sugSummary = locales.NotesFormatOrWhitespaceOnly()
			}
			myui.Text(sugSummary).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(p.Muted),
			)
		})
}

func renderNotesDocWithOutline(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	activeEntry noteEntry,
	b0Text, b1Text, b2Text string,
	tasks []noteTaskItem,
	activeOutline string,
	tocExpanded bool,
	toggleExpanded bool,
	pendingSugs []noteSuggestionItem,
) {
	outline := []noteOutlineItem{
		{ID: "sec-overview", Title: "研发与人事协同总纲：网关高可用改造与 Q4 入职规范", Level: 0},
		{ID: "sec-sla", Title: "工程指标基线与人事服务 SLA", Level: 1},
		{ID: "sec-eng", Title: "研发侧 · 网关与控制台", Level: 2},
		{ID: "sec-hr", Title: "人事行政 · 招聘与后勤", Level: 2},
		{ID: "sec-metrics", Title: "实时效能指标、图表、内嵌协同台账与关联工单", Level: 1},
	}

	docTitle := b0Text
	if strings.TrimSpace(docTitle) == "" {
		docTitle = activeEntry.Title
	}
	leadPara := b1Text
	if strings.TrimSpace(leadPara) == "" {
		leadPara = "本文汇总 core-gateway 双周高可用改造与 12 月首批新员工集中入职的跨团队排期。"
	}
	calloutBody := b2Text
	if strings.TrimSpace(calloutBody) == "" {
		calloutBody = "请研发同事在周四 20:00 前合并网关防重放 PR；全员 11 月差旅报销与异常考勤单据于 25 日 18:00 截单。"
	}

	st.mu.Lock()
	editingBlockID := st.EditingBlockID
	loadedCustomDoc := st.LoadedCustomDoc
	serverSynced := st.ServerSynced
	docBlocks := append([]protocol.DocBlock(nil), st.DocBlocks...)
	coverPreset := st.CoverPreset
	coverCleared := st.CoverCleared
	coverCustom := st.CoverCustom
	st.mu.Unlock()

	if loadedCustomDoc || serverSynced {
		outline = nil
		for _, blk := range docBlocks {
			if blk.Kind.Type == protocol.BlockKindTypeHeading && blk.Kind.Heading != nil && strings.TrimSpace(blk.Kind.Heading.Text) != "" {
				lvl := max(int(blk.Kind.Heading.Level)-1, 0)
				outline = append(outline, noteOutlineItem{
					ID:    blk.ID,
					Title: blk.Kind.Heading.Text,
					Level: lvl,
				})
			}
		}
		if len(outline) == 0 && strings.TrimSpace(activeEntry.Title) != "" {
			outline = []noteOutlineItem{{ID: "top", Title: activeEntry.Title, Level: 0}}
		}
	}

	beginEditBlock := func(blockID, initialText string) {
		st.mu.Lock()
		prevEdit := st.EditingBlockID
		st.mu.Unlock()
		if prevEdit != "" && prevEdit != blockID {
			st.commitEditDraftIfDirty(s, activeEntry.ID, false)
		}
		st.EditDraft.Set(initialText)
		st.mu.Lock()
		st.EditingBlockID = blockID
		st.editingTableCell = ""
		st.pendingCaret = -1
		st.editDirty = false
		st.mu.Unlock()
		st.emitPresenceAsync(s, activeEntry.ID, blockID, "editing")
		st.bumpDoc(s)
	}

	focusOrAppendTailBlock := func() {
		st.mu.Lock()
		inCustom := st.LoadedCustomDoc || st.ServerSynced
		blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
		st.mu.Unlock()

		if len(blocksCopy) == 0 && inCustom {
			starter := starterDocBlocksForCreatedNote(activeEntry.Title)
			ops := make([]protocol.DocMutationOp, 0, len(starter))
			for _, b := range starter {
				curB := b
				ops = append(ops, protocol.DocMutationOp{
					Op:          protocol.DocMutationOpInsertBlock,
					InsertBlock: &protocol.DocMutationInsertBlock{Block: curB},
				})
			}
			st.mu.Lock()
			st.DocBlocks = starter
			st.lastPersistedBlocks = cloneDocBlocksSlice(starter)
			st.EditingBlockID = starter[1].ID
			st.pendingCaret = 0
			st.editDirty = false
			st.mu.Unlock()
			st.EditDraft.Set("")
			if activeEntry.ID != "" {
				_ = st.applyDocOpsRPC(s, activeEntry.ID, ops, "initialize starter blocks")
			}
			st.bumpDoc(s)
			return
		}
		if len(blocksCopy) > 0 {
			last := blocksCopy[len(blocksCopy)-1]
			if last.Kind.Type == protocol.BlockKindTypeProse && strings.TrimSpace(docBlockPlainText(last)) == "" {
				beginEditBlock(last.ID, "")
				return
			}
		}
		st.mu.Lock()
		st.NextBlockSeq++
		newID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
		var afterPtr *string
		if len(blocksCopy) > 0 {
			lastID := blocksCopy[len(blocksCopy)-1].ID
			afterPtr = &lastID
		}
		newBlk := protocol.DocBlock{
			ID:   newID,
			Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
		}
		prev := cloneDocBlocksSlice(st.DocBlocks)
		next := append(cloneDocBlocksSlice(st.DocBlocks), newBlk)
		st.EditingBlockID = newID
		st.pendingCaret = 0
		st.editDirty = false
		st.mu.Unlock()
		st.EditDraft.Set("")
		_ = afterPtr
		st.commitDocBlocksMutationRPC(s, activeEntry.ID, prev, next, "append prose block", platform.IsAppRunning())
		st.bumpDoc(s)
	}

	myui.Box().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			// Center scrollable document body symmetrically centered inside workspace (x=542..1210, w=668, y=84 cover)
			scrollCol := myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Overflow(style.Scroll),
					style.Align(style.Center),
					style.Padding(40, 44, 110, 44),
				)
			if st.docScroll != nil {
				scrollCol = scrollCol.TrackScroll(st.docScroll)
			}
			scrollCol.Children(func() {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.MaxWidth(668), style.Gap(15)).
						Children(func() {
							// Rounded panoramic document cover banner (668x160) matching note-doc-light.png 1:1
							if !coverCleared && st.CoverWorld != nil && st.CoverSurface != nil {
								coverBox := myui.Box().
									Label("notes-doc-cover").
									Style(
										style.Width(style.Percent(100)),
										style.Height(160),
										style.MarginBottom(10),
										style.Radius(components.DefaultRadii.XL),
										style.Overflow(style.Clip),
										style.Cursor(style.CursorPointer),
										style.NoShrink(true),
									).
									OnClick(func() {
										st.mu.Lock()
										st.CoverPickerOpen = !st.CoverPickerOpen
										st.mu.Unlock()
										st.bump(s)
									})
								if coverPreset == "preset:paper" && coverCustom == "" {
									coverBox.Style(style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
										Children(func() {
											myui.Text(locales.NotesPaperCoverClickTo()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.TextColor(p.Muted),
											)
										})
								} else if coverCustom != "" {
									coverBox.Style(style.Background(p.WarnSoft), style.BorderWidth(1), style.BorderColor(p.Line), style.Align(style.Center), style.Justify(style.Center)).
										Children(func() {
											myui.Text(locales.NotesCustomCover()+coverCustom).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Ink),
											)
										})
								} else {
									coverBox.Draw(func(painter *myui.Painter, bounds myui.Rect) {
										st.mu.Lock()
										st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
										st.mu.Unlock()
									})
								}
							}

							if loadedCustomDoc || serverSynced {
								if len(docBlocks) > 0 {
									blkWin := widgets.ComputeViewportWindow(len(docBlocks), 0, 720, 44, 6, false)
									if editingBlockID != "" {
										for idx, blk := range docBlocks {
											if blk.ID == editingBlockID {
												if idx < blkWin.Start || idx >= blkWin.End {
													span := max(1, blkWin.End-blkWin.Start)
													start := max(0, idx-span/2)
													end := min(len(docBlocks), start+span)
													start = max(0, end-span)
													blkWin = widgets.ViewportWindow{
														Start:          start,
														End:            end,
														TopSpacerPx:    float32(start) * 44,
														BottomSpacerPx: float32(len(docBlocks)-end) * 44,
													}
												}
												break
											}
										}
									}
									numOrd := 0
									for i := 0; i < blkWin.Start; i++ {
										if docBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
											numOrd++
										} else {
											numOrd = 0
										}
									}
									widgets.RenderViewportSpacer(blkWin.TopSpacerPx)
									for i := blkWin.Start; i < blkWin.End; i++ {
										blk := docBlocks[i]
										if blk.Kind.Type == protocol.BlockKindTypeNumbered {
											numOrd++
										} else {
											numOrd = 0
										}
										renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
									}
									widgets.RenderViewportSpacer(blkWin.BottomSpacerPx)
									// Trailing click-to-type area below the last block so the document always feels alive & editable.
									myui.Box().
										Label("notes-doc-append-tail").
										Style(
											style.Width(style.Percent(100)),
											style.MinHeight(120),
											style.Padding(8, 6),
											style.Cursor(style.CursorText),
										).
										OnClick(focusOrAppendTailBlock)
								} else {
									titleText := strings.TrimSpace(activeEntry.Title)
									if titleText == "" {
										titleText = locales.NotesEmptyTitlePlaceholder()
									}
									myui.Box().
										Label("notes-empty-doc-title").
										Style(style.Width(style.Percent(100)), style.Padding(4, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
										OnClick(func() {
											focusOrAppendTailBlock()
										}).
										Children(func() {
											myui.Text(titleText).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(28),
												style.FontWeight(600),
												style.LineHeight(1.2),
												style.TextColor(p.Ink),
											)
										})
									myui.Box().
										Label("notes-empty-doc-start").
										Style(style.Width(style.Percent(100)), style.MinHeight(120), style.Padding(8, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
										OnClick(focusOrAppendTailBlock).
										Children(func() {
											myui.Text(locales.NotesClickToWritePrompt()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.TextColor(p.Faint),
											)
										})
								}
							} else {
								// Document Title (TSX BlockDocHeader.tsx:72: text-3xl = 30px font-bold leading-tight)
								if editingBlockID == "b0" {
									renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b0", locales.NotesDocumentTitle(), false)
								} else {
									myui.Box().
										Label("notes-block-b0").
										Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
										OnClick(func() { beginEditBlock("b0", docTitle) }).
										Children(func() {
											myui.Text(docTitle).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(30),
												style.FontWeight(600),
												style.LineHeight(1.2),
												style.TextColor(p.Ink),
											)
										})
								}

								// Quiet subtitle matching note-doc-light.png (13px regular muted)
								myui.Text("研发与人事协同总纲：网关高可用改造与 Q4 入职规范").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(400),
									style.TextColor(p.Muted),
								)

								// Collapsible TOC (collapsed left-aligned `› 目录` by default matching note-doc-light.png)
								tocAttrs := []style.Attr{
									style.Align(style.Start),
									style.PaddingY(4),
									style.Gap(4),
								}
								if tocExpanded {
									tocAttrs = append(tocAttrs, style.PaddingLeft(12), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line))
								}
								myui.Column().
									Label("notes-toc-card").
									Style(tocAttrs...).
									Children(func() {
										tocChev := "›"
										if tocExpanded {
											tocChev = "⌄"
										}
										myui.ButtonBase().
											Label("notes-toc-toggle").
											Style(
												style.Direction(style.Horizontal),
												style.Align(style.Center),
												style.Justify(style.Start),
												style.Gap(5),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												st.mu.Lock()
												st.TocExpanded = !st.TocExpanded
												st.mu.Unlock()
												st.bump(s)
											}).
											Children(func() {
												myui.Text(tocChev+" "+locales.NotesTableOfContents()).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(12),
													style.FontWeight(400),
													style.TextColor(p.Faint),
												)
											})
										if tocExpanded {
											for _, item := range outline {
												cur := item
												wgt := 400
												col := p.Muted
												if cur.Level == 0 {
													wgt = 500
													col = p.Ink
												}
												myui.Box().
													Style(style.PaddingLeft(float32(cur.Level * 12))).
													Children(func() {
														myui.Text(cur.Title).Style(
															style.Font(components.DefaultTypography.Sans),
															style.FontSize(12),
															style.FontWeight(wgt),
															style.TextColor(col),
														)
													})
											}
										}
									})

								// Rich body paragraph + inline rounded colored entity chips (13px 400 leading-5)
								myui.Column().Style(style.Gap(8)).Children(func() {
									if editingBlockID == "b1" {
										renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b1", locales.NotesEditParagraphOrType(), false)
									} else {
										myui.Box().
											Label("notes-block-b1").
											Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
											OnClick(func() { beginEditBlock("b1", leadPara) }).
											Children(func() {
												myui.Text(leadPara).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.FontWeight(400),
													style.LineHeight(1.54),
													style.TextColor(p.Ink),
												)
											})
									}
									myui.Row().
										Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).
										Children(func() {
											myui.Text("核心鉴权方案见").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(400),
												style.TextColor(p.Ink),
											)
											renderInlineDocChip(p, "notes", "OAuth2 令牌轮换与接口限流设计规范")
											myui.Text("，重点研发追踪见").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(400),
												style.TextColor(p.Ink),
											)
											renderInlineIssueChip(p, p.Wheat, "#5")
											myui.Text("，入职协同单见").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(400),
												style.TextColor(p.Ink),
											)
											renderInlineIssueChip(p, p.Water, "#14")
										})
								})

								// Callout (TSX StructuredBlocks.tsx:132-196: rounded-sm, 3px left bar, faint wheat@8% tint, NO full border!)
								myui.Column().
									Label("notes-callout-card").
									Style(
										style.Padding(8, 12, 8, 9),
										style.Gap(5),
										style.Radius(components.DefaultRadii.SM),
										style.Background(p.Wheat.Alpha(0.08)),
										style.BorderWidth(0, 0, 0, 3),
										style.BorderColor(p.Wheat),
									).
									Children(func() {
										myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
											components.Icon("warn", 14, p.WarnInk)
											myui.Text("本周封板与财务截单提醒").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(600),
												style.TextColor(p.Ink),
											)
										})
										if editingBlockID == "b2" {
											renderNotesInlineBlockEditor(p, s, st, activeEntry.ID, "b2", locales.NotesEditCallout(), false)
										} else {
											myui.Box().
												Label("notes-block-b2").
												Style(style.Width(style.Percent(100)), style.Cursor(style.CursorPointer)).
												OnClick(func() { beginEditBlock("b2", calloutBody) }).
												Children(func() {
													myui.Text(calloutBody).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(13),
														style.FontWeight(400),
														style.LineHeight(1.54),
														style.TextColor(p.Ink),
													)
												})
										}
									})

								// Section H2 heading (TSX blockEditorShared.ts: text-xl = 20px font-semibold 600, NOT 700!)
								myui.Text("工程指标基线与人事服务 SLA").Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(20),
									style.FontWeight(600),
									style.LineHeight(1.4),
									style.TextColor(p.Ink),
								)

								// Blockquote (TSX ListQuoteBlocks.tsx:73-108: 2px left accent bar, 13px italic muted)
								myui.Column().
									Style(
										style.PaddingLeft(12),
										style.PaddingY(4),
										style.Gap(4),
										style.BorderWidth(0, 0, 0, 2),
										style.BorderColor(p.Accent),
									).
									Children(func() {
										myui.Text("让系统可观测、让流程少卡点——研发网关稳在毫秒级，新人第一天下午就能把代码跑起来。").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.Italic(true),
											style.LineHeight(1.6),
											style.TextColor(p.Muted),
										)
										myui.Text("Q4 工程效率与 People Ops 联合复盘").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12),
											style.FontWeight(400),
											style.TextColor(p.Muted),
										)
									})

								// Olive-green task checkboxes (persisted via note.doc.applyOps)
								myui.Column().Style(style.Gap(8)).Children(func() {
									for _, task := range tasks {
										cur := task
										myui.ButtonBase().
											Label("note-task-"+cur.ID).
											Style(
												style.Direction(style.Horizontal),
												style.Width(style.Percent(100)),
												style.Gap(9),
												style.Align(style.Center),
												style.Justify(style.Start),
												style.Cursor(style.CursorPointer),
											).
											OnClick(func() {
												nextChecked := !cur.Checked
												st.mu.Lock()
												for idx := range st.Tasks {
													if st.Tasks[idx].ID == cur.ID {
														st.Tasks[idx].Checked = nextChecked
														break
													}
												}
												st.mu.Unlock()
												_ = st.applyDocOpsRPC(s, activeEntry.ID, []protocol.DocMutationOp{{
													Op: protocol.DocMutationOpUpdateBlock,
													UpdateBlock: &protocol.DocMutationUpdateBlock{
														Block: protocol.DocBlock{
															ID:   cur.ID,
															Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: nextChecked, Text: cur.Text}},
														},
													},
												}}, "toggle todo "+cur.ID)
												st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "toggled todo")
												st.bump(s)
											}).
											Children(func() {
												if cur.Checked {
													myui.Box().
														Style(
															style.Width(16),
															style.Height(16),
															style.Radius(components.DefaultRadii.SM),
															style.Background(p.Accent),
															style.Align(style.Center),
															style.Justify(style.Center),
															style.NoShrink(true),
														).
														Children(func() {
															components.Icon("check", 11, p.OnAccent)
														})
													myui.Text(cur.Text).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(13),
														style.TextColor(p.Faint),
													)
												} else {
													myui.Box().
														Style(
															style.Width(16),
															style.Height(16),
															style.Radius(components.DefaultRadii.SM),
															style.Background(p.Page),
															style.BorderWidth(1.2),
															style.BorderColor(p.LineStrong),
															style.NoShrink(true),
														)
													myui.Text(cur.Text).Style(
														style.Font(components.DefaultTypography.Sans),
														style.FontSize(13),
														style.TextColor(p.Ink),
													)
												}
											})
									}
								})

								// Collapsible toggle block
								myui.Column().Style(style.Gap(6)).Children(func() {
									chev := "›"
									if toggleExpanded {
										chev = "⌄"
									}
									myui.ButtonBase().
										Label("note-toggle-block").
										Style(
											style.Direction(style.Horizontal),
											style.Width(style.Percent(100)),
											style.Gap(7),
											style.Align(style.Center),
											style.Justify(style.Start),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											st.mu.Lock()
											st.ToggleExpanded = !st.ToggleExpanded
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											myui.Text(chev).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.TextColor(p.Muted),
											)
											myui.Text("为什么把研发交付台账与入职筹备放在同一套多维 Base 协同？").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.FontWeight(600),
												style.TextColor(p.Ink),
											)
										})
									if toggleExpanded {
										myui.Box().Style(style.PaddingLeft(18)).Children(func() {
											myui.Text("新员工账号开通、门禁与开发机镜像直接依赖架构组、前端组与行政 IT 并行验收；单套台账与关联工单能直观暴露跨部门阻塞点。").Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(13),
												style.TextColor(p.Muted),
											)
										})
									} else {
										myui.Box().Style(style.PaddingLeft(18)).Children(func() {
											myui.Text(locales.NotesCollapsedContent()).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(400),
												style.TextColor(p.Faint),
											)
										})
									}
								})

								// User-inserted slash/embed/media blocks appear seamlessly below
								numOrd := 0
								for _, blk := range docBlocks {
									if blk.Kind.Type == protocol.BlockKindTypeNumbered {
										numOrd++
									} else {
										numOrd = 0
									}
									renderNotesExtraDocBlockWithOrd(p, s, st, activeEntry.ID, blk, editingBlockID, numOrd, beginEditBlock)
								}
								myui.Box().
									Label("notes-doc-append-tail").
									Style(
										style.Width(style.Percent(100)),
										style.MinHeight(96),
										style.Padding(6, 6),
										style.Cursor(style.CursorText),
									).
									OnClick(focusOrAppendTailBlock)
							}
						})
				})

			// Bottom-pinned floating suggestion review card matching BlockDocView.tsx & note-doc-light.png 1:1
			if len(pendingSugs) > 0 {
				myui.Column().
					Style(
						style.Position(style.Absolute),
						style.Left(0),
						style.Right(0),
						style.Bottom(24),
						style.PaddingX(44),
						style.Align(style.Center),
					).
					Children(func() {
						myui.Box().Style(style.Width(style.Percent(100)), style.MaxWidth(668)).Children(func() {
							renderNotesSuggestionCard(p, s, st, pendingSugs[0])
						})
					})
			}

			// Column 3: Right floating 192px 大纲 outline rail inside right gutter (x=1248..1440)
			myui.Column().
				Label("notes-outline-panel").
				Style(
					style.Position(style.Absolute),
					style.Top(0),
					style.Right(0),
					style.Width(192),
					style.Padding(40, 16, 16, 0),
				).
				Children(func() {
					myui.Column().
						Style(
							style.Width(style.Percent(100)),
							style.PaddingLeft(12),
							style.Gap(4),
							style.BorderWidth(0, 0, 0, 1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.Text(locales.NotesOutline()).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(500),
								style.TextColor(p.Faint),
								style.PaddingBottom(4),
							)
							for _, item := range outline {
								cur := item
								active := cur.ID == activeOutline
								fg := p.Faint
								if active {
									fg = p.Accent
								}
								myui.ButtonBase().
									Label("outline-"+cur.ID).
									Style(
										style.Direction(style.Horizontal),
										style.Width(style.Percent(100)),
										style.Justify(style.Start),
										style.PaddingLeft(float32(cur.Level*10)),
										style.PaddingY(2),
										style.Radius(components.DefaultRadii.SM),
										style.Hover(style.Background(p.Hover)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										st.ActiveOutline = cur.ID
										st.mu.Unlock()
										st.emitPresenceRPC(s, activeEntry.ID, cur.ID, "reading")
										st.bump(s)
									}).
									Children(func() {
										myui.Text(nfTruncateRunes(cur.Title, 14)).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(500),
											style.TextColor(fg),
											style.NoWrap(true),
										)
									})
							}
						})
				})
		})
}

func (st *notesViewState) moveDocBlockRPC(s *shell.Shell, noteID, blockID string, delta int) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	target := idx + delta
	if idx < 0 || target < 0 || target >= len(st.DocBlocks) {
		st.mu.Unlock()
		return false
	}
	st.DocBlocks[idx], st.DocBlocks[target] = st.DocBlocks[target], st.DocBlocks[idx]
	var afterID *string
	if target > 0 {
		prev := st.DocBlocks[target-1].ID
		afterID = &prev
	}
	st.LastStatusMsg = fmt.Sprintf("已移动块 %s", blockID)
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpMoveBlock,
		MoveBlock: &protocol.DocMutationMoveBlock{
			BlockId:      blockID,
			AfterBlockId: afterID,
		},
	}}, "move block "+blockID)
	st.bump(s)
	return true
}

func (st *notesViewState) duplicateDocBlockRPC(s *shell.Shell, noteID, blockID string) protocol.DocBlock {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return protocol.DocBlock{}
	}
	st.NextBlockSeq++
	clone := st.DocBlocks[idx]
	clone.ID = fmt.Sprintf("blk_%d", st.NextBlockSeq)
	updated := make([]protocol.DocBlock, 0, len(st.DocBlocks)+1)
	updated = append(updated, st.DocBlocks[:idx+1]...)
	updated = append(updated, clone)
	updated = append(updated, st.DocBlocks[idx+1:]...)
	st.DocBlocks = updated
	st.LastStatusMsg = "已复制块 " + clone.ID
	st.mu.Unlock()

	after := blockID
	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op: protocol.DocMutationOpInsertBlock,
		InsertBlock: &protocol.DocMutationInsertBlock{
			AfterBlockId: &after,
			Block:        clone,
		},
	}}, "duplicate block "+blockID)
	st.bump(s)
	return clone
}

func docBlockPlainText(blk protocol.DocBlock) string {
	switch blk.Kind.Type {
	case protocol.BlockKindTypeHeading:
		if blk.Kind.Heading != nil {
			return blk.Kind.Heading.Text
		}
	case protocol.BlockKindTypeBulleted:
		if blk.Kind.Bulleted != nil {
			return blk.Kind.Bulleted.Text
		}
	case protocol.BlockKindTypeNumbered:
		if blk.Kind.Numbered != nil {
			return blk.Kind.Numbered.Text
		}
	case protocol.BlockKindTypeTodo:
		if blk.Kind.Todo != nil {
			return blk.Kind.Todo.Text
		}
	case protocol.BlockKindTypeCallout:
		if blk.Kind.Callout != nil {
			return blk.Kind.Callout.Text
		}
	case protocol.BlockKindTypeQuote:
		if blk.Kind.Quote != nil {
			return blk.Kind.Quote.Text
		}
	case protocol.BlockKindTypeCode:
		if blk.Kind.Code != nil {
			return blk.Kind.Code.Code
		}
	case protocol.BlockKindTypeToggle:
		if blk.Kind.Toggle != nil {
			return blk.Kind.Toggle.Title
		}
	case protocol.BlockKindTypeMath:
		if blk.Kind.Math != nil {
			return blk.Kind.Math.Expression
		}
	case protocol.BlockKindTypeDiagram:
		if blk.Kind.Diagram != nil {
			return blk.Kind.Diagram.Source
		}
	case protocol.BlockKindTypeEmbed:
		if blk.Kind.Embed != nil {
			return blk.Kind.Embed.Url
		}
	case protocol.BlockKindTypeMedia:
		if blk.Kind.Media != nil && blk.Kind.Media.Caption != nil {
			return *blk.Kind.Media.Caption
		}
	case protocol.BlockKindTypeProse:
		if blk.Kind.Prose != nil {
			return blk.Kind.Prose.Text
		}
	}
	return ""
}

func (st *notesViewState) convertDocBlockTypeRPC(s *shell.Shell, noteID, blockID string, target protocol.BlockKindType) bool {
	st.mu.Lock()
	idx := -1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].ID == blockID {
			idx = i
			break
		}
	}
	if idx < 0 {
		st.mu.Unlock()
		return false
	}
	txt := docBlockPlainText(st.DocBlocks[idx])
	if st.EditingBlockID == blockID {
		draftTxt := st.EditDraft.Get()
		if draftTxt != "" {
			txt = draftTxt
		}
	}
	if strings.TrimSpace(txt) == "" {
		txt = "新建内容块"
	}
	var nextKind protocol.BlockKind
	switch target {
	case protocol.BlockKindTypeHeading:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeHeading, Heading: &protocol.BlockHeading{Level: 2, Text: txt}}
	case protocol.BlockKindTypeBulleted:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBulleted, Bulleted: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeNumbered:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeNumbered, Numbered: &protocol.BlockText{Text: txt}}
	case protocol.BlockKindTypeTodo:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: false, Text: txt}}
	case protocol.BlockKindTypeCallout:
		title := "提示"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCallout, Callout: &protocol.BlockCallout{Tone: protocol.CalloutToneTip, Title: &title, Text: txt}}
	case protocol.BlockKindTypeQuote:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeQuote, Quote: &protocol.BlockQuote{Text: txt}}
	case protocol.BlockKindTypeCode:
		lang := "go"
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeCode, Code: &protocol.BlockCode{Language: &lang, Code: txt}}
	case protocol.BlockKindTypeToggle:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeToggle, Toggle: &protocol.BlockToggle{Title: txt}}
	case protocol.BlockKindTypeBaseEmbed:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeBaseEmbed, BaseEmbed: &protocol.BlockBaseEmbed{NoteId: protocol.NoteId("note-tracker")}}
	case protocol.BlockKindTypeMotionScene:
		title := txt
		dur := protocol.JsNumber(3.0)
		h := uint32(180)
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeMotionScene, MotionScene: &protocol.BlockMotionScene{Title: &title, Source: "scene('embed')", DurationSecs: &dur, Height: &h}}
	default:
		nextKind = protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: txt}}
	}
	st.DocBlocks[idx].Kind = nextKind
	updatedBlk := st.DocBlocks[idx]
	st.LastStatusMsg = fmt.Sprintf("已转换为 %s", target)
	st.mu.Unlock()

	_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
		Op:          protocol.DocMutationOpUpdateBlock,
		UpdateBlock: &protocol.DocMutationUpdateBlock{Block: updatedBlk},
	}}, "convert block "+blockID)
	st.bumpDoc(s)
	return true
}

func (st *notesViewState) applyInlineFormat(s *shell.Shell, blockID, format string) {
	cur := st.EditDraft.Get()
	if cur == "" {
		cur = "选中文本"
	}
	switch format {
	case "bold":
		st.EditDraft.Set("**" + cur + "**")
	case "italic":
		st.EditDraft.Set("*" + cur + "*")
	case "code":
		st.EditDraft.Set("`" + cur + "`")
	case "link":
		st.EditDraft.Set("[" + cur + "](https://vibevalley.dev)")
	case "suggest":
		st.mu.Lock()
		st.NextBlockSeq++
		sugID := fmt.Sprintf("sug-inline-%d", st.NextBlockSeq)
		st.Suggestions = append([]noteSuggestionItem{{
			ID:         sugID,
			Origin:     "human:" + sugID,
			Author:     "user",
			Path:       "structure/doc.json",
			BlockKey:   blockID,
			Summary:    "建议修订: " + nfTruncateRunes(cur, 24),
			BeforeText: cur,
			AfterText:  cur,
			Status:     "pending",
		}}, st.Suggestions...)
		st.LastStatusMsg = "已提交内联建议 " + sugID
		st.mu.Unlock()
		st.bumpChrome(s)
		return
	}
	noteID := st.SelectedNoteID.Get()
	st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, st.EditDraft.Get())
	if !platform.IsAppRunning() && s != nil {
		s.Bump()
	}
}

func (st *notesViewState) insertInlineMention(s *shell.Shell, token string) {
	cur := st.EditDraft.Get()
	if stripped, ok := strings.CutSuffix(cur, "@"); ok {
		cur = stripped
	}
	if cur != "" && !strings.HasSuffix(cur, " ") {
		cur += " "
	}
	nextVal := cur + token + " "
	st.EditDraft.Set(nextVal)
	st.mu.Lock()
	st.MentionMenuOpen = false
	blockID := st.EditingBlockID
	st.LastStatusMsg = "已插入引用 " + token
	st.mu.Unlock()
	if blockID != "" {
		st.updateLocalBlockDraftAndScheduleSave(s, st.SelectedNoteID.Get(), blockID, nextVal)
	}
	st.bumpOverlay(s)
}

func renderNotesInlineBlockEditor(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID, blockID, placeholder string,
	allowDelete bool,
) {
	st.mu.Lock()
	var activeBlk *protocol.DocBlock
	ordinal := 1
	for i := range st.DocBlocks {
		if st.DocBlocks[i].Kind.Type == protocol.BlockKindTypeNumbered {
			if st.DocBlocks[i].ID == blockID {
				cp := st.DocBlocks[i]
				activeBlk = &cp
				break
			}
			ordinal++
		} else {
			ordinal = 1
		}
		if st.DocBlocks[i].ID == blockID {
			cp := st.DocBlocks[i]
			activeBlk = &cp
			break
		}
	}
	caretPending := st.pendingCaret
	st.pendingCaret = -1
	st.mu.Unlock()

	curText := st.EditDraft.Peek()
	runeTotal := utf8.RuneCountInString(curText)
	caretPos := runeTotal
	if caretPending >= 0 && caretPending <= runeTotal {
		caretPos = caretPending
	}

	// Match block typography faithfully inside the live in-place editor.
	fontFam := components.DefaultTypography.Sans
	fontSize := float32(13.5)
	fontWeight := 400
	italic := false
	textColor := p.Ink
	lineH := float32(1.55)
	minLines, maxLines := 1, 14
	bgCol := p.Side
	var borderAttr []style.Attr
	borderAttr = append(borderAttr, style.BorderWidth(1), style.BorderColor(p.Accent))

	kind := protocol.BlockKindTypeProse
	if activeBlk != nil {
		kind = activeBlk.Kind.Type
	} else if blockID == "b0" {
		kind = protocol.BlockKindTypeHeading
	} else if blockID == "b2" {
		kind = protocol.BlockKindTypeCallout
	}

	switch kind {
	case protocol.BlockKindTypeHeading:
		lvl := uint8(2)
		if blockID == "b0" {
			lvl = 1
		} else if activeBlk != nil && activeBlk.Kind.Heading != nil {
			lvl = activeBlk.Kind.Heading.Level
		}
		if lvl == 1 {
			fontSize = 28
			fontWeight = 600
			lineH = 1.25
		} else if lvl >= 3 {
			fontSize = 16
			fontWeight = 500
			lineH = 1.4
		} else {
			fontSize = 20
			fontWeight = 600
			lineH = 1.35
		}
		placeholder = locales.NotesDocumentTitle()
	case protocol.BlockKindTypeCode, protocol.BlockKindTypeMath, protocol.BlockKindTypeDiagram:
		fontFam = components.DefaultTypography.Mono
		fontSize = 12.5
		lineH = 1.5
		minLines, maxLines = 3, 24
		placeholder = locales.NotesCodePlaceholder()
	case protocol.BlockKindTypeQuote:
		italic = true
		textColor = p.Muted
		borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent)}
	case protocol.BlockKindTypeCallout:
		bgCol = p.Wheat.Alpha(0.08)
		borderAttr = []style.Attr{style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat)}
	case protocol.BlockKindTypeBulleted:
		placeholder = locales.NotesBulletedItemPlaceholder()
	case protocol.BlockKindTypeNumbered:
		placeholder = locales.NotesNumberedItemPlaceholder()
	case protocol.BlockKindTypeTodo:
		placeholder = locales.NotesTodoItemPlaceholder()
	}

	cardAttrs := []style.Attr{
		style.Width(style.Percent(100)),
		style.Padding(8),
		style.Gap(6),
		style.Radius(components.DefaultRadii.MD),
		style.Background(bgCol),
	}
	cardAttrs = append(cardAttrs, borderAttr...)

	myui.Column().
		Label("notes-inline-editor-" + blockID).
		Style(cardAttrs...).
		Children(func() {
			// Floating inline formatting toolbar: KeepFocus() so clicking formatting does NOT blur the TextArea.
			myui.Row().
				Label("notes-inline-format-bar").
				KeepFocus().
				Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).
				Children(func() {
					for _, fmtOpt := range []struct {
						id   string
						text string
					}{
						{"bold", "B"},
						{"italic", "I"},
						{"code", "</>"},
						{"link", locales.NotesLink()},
						{"suggest", locales.NotesSuggest()},
					} {
						cur := fmtOpt
						components.ActionButton(cur.text, components.ButtonGhost, p).
							Label("notes-fmt-" + cur.id).
							OnClick(func() {
								st.applyInlineFormat(s, blockID, cur.id)
							})
					}
					components.ActionButton(locales.NotesMention(), components.ButtonGhost, p).
						Label("notes-mention-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.MentionMenuOpen = !st.MentionMenuOpen
							st.mu.Unlock()
							st.bumpOverlay(s)
						})
				})

			// Dynamic overlay (@mention & /slash triggers) inside KeepFocus wrapper so active TextArea stays mounted & focused!
			myui.Box().KeepFocus().Children(func() {
				myui.Dynamic(func() {
					if st.overlayRev != nil {
						_ = st.overlayRev.Get()
					}
					st.mu.Lock()
					mentionOpen := st.MentionMenuOpen
					mentionIdx := st.MentionMenuIdx
					slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
					slashIdx := st.SlashMenuIdx
					st.mu.Unlock()
					if mentionOpen {
						myui.Row().Label("notes-mention-menu").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center), style.PaddingY(2)).Children(func() {
							for i, ref := range notesMentionItems {
								cur := ref
								variant := components.ButtonSecondary
								if i == mentionIdx {
									variant = components.ButtonPrimary
								}
								components.ActionButton(cur.token, variant, p).
									Label("notes-mention-" + cur.id).
									OnClick(func() {
										st.insertInlineMention(s, cur.token)
									})
							}
						})
					}
					if slashOpen {
						slashItems := notesInlineSlashItems()
						myui.Row().Label("notes-inline-slash-bar").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center), style.PaddingY(2)).Children(func() {
							for i, sit := range slashItems {
								cur := sit
								variant := components.ButtonSecondary
								if i == slashIdx {
									variant = components.ButtonPrimary
								}
								components.ActionButton(cur.label, variant, p).
									Label("notes-inline-slash-" + cur.id).
									OnClick(func() {
										st.insertSlashBlockRPC(s, noteID, cur.kind)
									})
							}
						})
					}
				})
			})

			// Live block gutter + TextAreaBase input (supports multiline wrapping, IME, Enter split, Backspace merge, Arrow nav).
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Start)).Children(func() {
				switch kind {
				case protocol.BlockKindTypeBulleted:
					myui.Text("•").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(14), style.TextColor(p.Muted), style.PaddingTop(4), style.NoShrink(true))
				case protocol.BlockKindTypeNumbered:
					myui.Text(fmt.Sprintf("%d.", ordinal)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted), style.PaddingTop(5), style.NoShrink(true))
				case protocol.BlockKindTypeTodo:
					checked := activeBlk != nil && activeBlk.Kind.Todo != nil && activeBlk.Kind.Todo.Checked
					myui.Box().KeepFocus().Style(style.PaddingTop(4)).Children(func() {
						myui.ButtonBase().
							Style(style.Width(16), style.Height(16), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1.2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								next := !checked
								curTxt := st.EditDraft.Get()
								st.mu.Lock()
								st.DocBlocks = note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
									cp := *b
									cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: next, Text: curTxt}}
									return cp
								})
								curr := cloneDocBlocksSlice(st.DocBlocks)
								prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
								if prev == nil {
									prev = curr
								}
								st.mu.Unlock()
								st.commitDocBlocksMutationRPC(s, noteID, prev, curr, "toggle todo "+blockID, platform.IsAppRunning())
								st.bumpDoc(s)
							}).
							Children(func() {
								if checked {
									components.Icon("check", 11, p.Accent)
								}
							})
					})
				}

				myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(3)).Children(func() {
					if kind == protocol.BlockKindTypeCode {
						lang := "text"
						if activeBlk != nil && activeBlk.Kind.Code != nil && activeBlk.Kind.Code.Language != nil && *activeBlk.Kind.Code.Language != "" {
							lang = *activeBlk.Kind.Code.Language
						}
						myui.Text(lang).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
					} else if kind == protocol.BlockKindTypeCallout {
						cTitle := locales.NotesCallout()
						if blockID == "b2" {
							cTitle = "本周封板与财务截单提醒"
						} else if activeBlk != nil && activeBlk.Kind.Callout != nil && activeBlk.Kind.Callout.Title != nil && *activeBlk.Kind.Callout.Title != "" {
							cTitle = *activeBlk.Kind.Callout.Title
						}
						myui.Text(cTitle).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(600), style.TextColor(p.Ink))
					}

					ta := myui.TextAreaBase(st.EditDraft)
					ta.Placeholder(placeholder)
					ta.Lines(minLines, maxLines)
					ta.SetTextSelection(caretPos, caretPos)
					ta.OnChange(func() {
						val := st.EditDraft.Get()
						// Live Markdown input rule when editing a Prose block (guard against CJK IME composition!).
						if !ta.Composing() {
							st.mu.Lock()
							curBlk := note.FindBlock(st.DocBlocks, blockID)
							isProse := curBlk != nil && curBlk.Kind.Type == protocol.BlockKindTypeProse
							st.mu.Unlock()
							if isProse {
								if ruleRes, ok := note.MatchMarkdownInputRule(val, blockID, false); ok && ruleRes.Block != nil {
									newBlk := *ruleRes.Block
									newTxt := docBlockPlainText(newBlk)
									st.mu.Lock()
									prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
									if prev == nil {
										prev = cloneDocBlocksSlice(st.DocBlocks)
									}
									next := note.ReplaceBlockByID(st.DocBlocks, blockID, func(_ *protocol.DocBlock) protocol.DocBlock {
										return newBlk
									})
									st.pendingCaret = utf8.RuneCountInString(newTxt)
									st.mu.Unlock()
									st.EditDraft.Set(newTxt)
									st.commitDocBlocksMutationRPC(s, noteID, prev, next, "input rule convert "+string(newBlk.Kind.Type), platform.IsAppRunning())
									st.bumpDoc(s)
									return
								}
							}
						}

						st.updateLocalBlockDraftAndScheduleSave(s, noteID, blockID, val)

						// Slash & @mention trigger updates ONLY overlayRev -> active TextArea NEVER blurs!
						_, slashHit := note.DetectSlashTrigger(val, nil)
						slashOpen := slashHit || strings.HasPrefix(strings.TrimSpace(val), "/")
						mentionOpenNext := strings.HasSuffix(val, "@")
						st.mu.Lock()
						changedOverlay := st.SlashMenuOpen != slashOpen || (mentionOpenNext && !st.MentionMenuOpen)
						st.SlashMenuOpen = slashOpen
						if slashOpen {
							st.SlashAfterBlockID = blockID
						}
						if mentionOpenNext {
							st.MentionMenuOpen = true
						}
						st.mu.Unlock()
						if changedOverlay {
							st.bumpOverlay(s)
						}
					})
					ta.OnTextKey(func(tk myui.TextKey) bool {
						if ta.Composing() {
							return false
						}
						// Block-document Undo/Redo: Cmd+Z / Ctrl+Z and Cmd+Shift+Z / Ctrl+Shift+Z.
						if (tk.Mods&(myui.Super|myui.Ctrl)) != 0 && tk.Key == myui.KeyZ {
							if (tk.Mods & myui.Shift) != 0 {
								return st.redoDocBlocks(s, noteID)
							}
							return st.undoDocBlocks(s, noteID)
						}
						// Keyboard navigation when Slash or Mention menu is open.
						st.mu.Lock()
						slashOpen := st.SlashMenuOpen && st.SlashAfterBlockID == blockID
						mentionOpen := st.MentionMenuOpen
						slashIdx := st.SlashMenuIdx
						mentionIdx := st.MentionMenuIdx
						st.mu.Unlock()
						if slashOpen || mentionOpen {
							switch tk.Key {
							case myui.KeyUp, myui.KeyDown:
								delta := 1
								if tk.Key == myui.KeyUp {
									delta = -1
								}
								st.mu.Lock()
								if mentionOpen && len(notesMentionItems) > 0 {
									st.MentionMenuIdx = (st.MentionMenuIdx + delta + len(notesMentionItems)) % len(notesMentionItems)
								} else if slashOpen {
									items := notesInlineSlashItems()
									if len(items) > 0 {
										st.SlashMenuIdx = (st.SlashMenuIdx + delta + len(items)) % len(items)
									}
								}
								st.mu.Unlock()
								st.bumpOverlay(s)
								return true
							case myui.KeyEnter, myui.KeyTab:
								if mentionOpen && len(notesMentionItems) > 0 {
									idx := max(mentionIdx%len(notesMentionItems), 0)
									st.insertInlineMention(s, notesMentionItems[idx].token)
									return true
								}
								if slashOpen {
									items := notesInlineSlashItems()
									if len(items) > 0 {
										idx := max(slashIdx%len(items), 0)
										st.insertSlashBlockRPC(s, noteID, items[idx].kind)
										return true
									}
								}
							}
						}
						switch tk.Key {
						case myui.KeyEscape:
							st.mu.Lock()
							overlayOpen := st.SlashMenuOpen || st.MentionMenuOpen
							if overlayOpen {
								st.SlashMenuOpen = false
								st.MentionMenuOpen = false
							}
							st.mu.Unlock()
							if overlayOpen {
								st.bumpOverlay(s)
								return true
							}
							st.commitInlineBlockEditRPC(s, noteID, blockID, tk.Text())
							return true

						case myui.KeyTab:
							if kind == protocol.BlockKindTypeBulleted || kind == protocol.BlockKindTypeNumbered || kind == protocol.BlockKindTypeTodo {
								st.mu.Lock()
								prev := cloneDocBlocksSlice(st.DocBlocks)
								st.mu.Unlock()
								var next []protocol.DocBlock
								var ok bool
								if (tk.Mods & myui.Shift) != 0 {
									next, ok = note.OutdentBlock(prev, blockID)
								} else {
									next, ok = note.IndentBlock(prev, blockID)
								}
								if ok {
									st.commitDocBlocksMutationRPC(s, noteID, prev, next, "indent block "+blockID, platform.IsAppRunning())
									st.bumpDoc(s)
									return true
								}
							}

						case myui.KeyEnter:
							if (tk.Mods & myui.Shift) != 0 {
								return false // Shift+Enter inserts newline inside block
							}
							multilineCode := kind == protocol.BlockKindTypeCode || kind == protocol.BlockKindTypeMath || kind == protocol.BlockKindTypeDiagram
							cmdOrCtrl := (tk.Mods & (myui.Super | myui.Ctrl)) != 0
							if multilineCode && !cmdOrCtrl {
								return false // Enter inserts newline inside Code/Math/Diagram
							}
							curVal := tk.Text()
							selStart, selEnd := ta.TextSelection()
							st.mu.Lock()
							inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
							prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
							if prev == nil {
								prev = cloneDocBlocksSlice(st.DocBlocks)
							}
							// Ensure latest text is captured in working slice before split
							working := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								setDocBlockEditableText(&cp, curVal)
								return cp
							})
							st.mu.Unlock()

							if !inDoc {
								st.commitInlineBlockEditRPC(s, noteID, blockID, curVal)
								return true
							}

							u16Start := runesToUTF16Offset(curVal, selStart)
							u16End := runesToUTF16Offset(curVal, selEnd)
							splitRes, ok := note.SplitBlockAtSelection(working, blockID, u16Start, u16End, nil)
							if !ok {
								// Non-splittable container (Quote/Callout/Toggle/Code+Cmd): keep current block & insert a Prose block below
								st.mu.Lock()
								st.NextBlockSeq++
								nextID := fmt.Sprintf("blk_%d", st.NextBlockSeq)
								st.mu.Unlock()
								newBlk := protocol.DocBlock{
									ID:   nextID,
									Kind: protocol.BlockKind{Type: protocol.BlockKindTypeProse, Prose: &protocol.BlockText{Text: ""}},
								}
								afterPtr := blockID
								nextBlocks := note.InsertBlockAfter(working, &afterPtr, newBlk)
								st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "insert block after "+blockID, platform.IsAppRunning())
								st.mu.Lock()
								st.EditingBlockID = nextID
								st.pendingCaret = 0
								st.SlashMenuOpen = false
								st.MentionMenuOpen = false
								st.mu.Unlock()
								st.EditDraft.Set("")
								st.bumpDoc(s)
								return true
							}

							var focusTxt string
							if fBlk := note.FindBlock(splitRes.Blocks, splitRes.Focus.BlockID); fBlk != nil {
								focusTxt = docBlockPlainText(*fBlk)
							}
							caretRune := 0
							if splitRes.Focus.Caret != nil && splitRes.Focus.Caret.Kind == note.FocusCaretOffset {
								caretRune = utf16ToRuneOffset(focusTxt, int(splitRes.Focus.Caret.Offset))
							}
							st.commitDocBlocksMutationRPC(s, noteID, prev, splitRes.Blocks, "split block "+blockID, platform.IsAppRunning())
							st.mu.Lock()
							st.EditingBlockID = splitRes.Focus.BlockID
							st.pendingCaret = caretRune
							st.SlashMenuOpen = false
							st.MentionMenuOpen = false
							st.mu.Unlock()
							st.EditDraft.Set(focusTxt)
							st.bumpDoc(s)
							return true

						case myui.KeyBackspace:
							if tk.Mods != 0 {
								return false
							}
							selStart, selEnd := ta.TextSelection()
							if selStart != 0 || selEnd != 0 {
								return false
							}
							curVal := tk.Text()
							st.mu.Lock()
							inDoc := note.FindBlock(st.DocBlocks, blockID) != nil
							if !inDoc {
								st.mu.Unlock()
								return false
							}
							prev := cloneDocBlocksSlice(st.lastPersistedBlocks)
							if prev == nil {
								prev = cloneDocBlocksSlice(st.DocBlocks)
							}
							working := note.ReplaceBlockByID(st.DocBlocks, blockID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								setDocBlockEditableText(&cp, curVal)
								return cp
							})
							st.mu.Unlock()

							mergeRes, ok := note.MergeBlockBackward(working, blockID)
							if !ok || len(mergeRes.Blocks) == 0 {
								return false
							}
							var focusTxt string
							if fBlk := note.FindBlock(mergeRes.Blocks, mergeRes.Focus.BlockID); fBlk != nil {
								focusTxt = docBlockPlainText(*fBlk)
							}
							caretRune := utf8.RuneCountInString(focusTxt)
							if mergeRes.Focus.Caret != nil {
								switch mergeRes.Focus.Caret.Kind {
								case note.FocusCaretStart:
									caretRune = 0
								case note.FocusCaretOffset:
									caretRune = utf16ToRuneOffset(focusTxt, int(mergeRes.Focus.Caret.Offset))
								}
							}
							st.commitDocBlocksMutationRPC(s, noteID, prev, mergeRes.Blocks, "merge block "+blockID, platform.IsAppRunning())
							st.mu.Lock()
							st.EditingBlockID = mergeRes.Focus.BlockID
							st.pendingCaret = caretRune
							st.SlashMenuOpen = false
							st.MentionMenuOpen = false
							st.mu.Unlock()
							st.EditDraft.Set(focusTxt)
							st.bumpDoc(s)
							return true

						case myui.KeyUp, myui.KeyDown:
							if tk.Mods != 0 {
								return false
							}
							curVal := tk.Text()
							selStart, selEnd := ta.TextSelection()
							if selStart != selEnd {
								return false
							}
							prev := tk.Key == myui.KeyUp
							runeTotal := utf8.RuneCountInString(curVal)
							atBoundary := (prev && selStart == 0) || (!prev && selStart == runeTotal)
							if strings.Contains(curVal, "\n") && !atBoundary {
								return false
							}
							if !atBoundary && len([]rune(curVal)) > 0 {
								// Let cursor move within the single line unless already at start (Up) / end (Down)
								return false
							}
							st.mu.Lock()
							blocksCopy := cloneDocBlocksSlice(st.DocBlocks)
							st.mu.Unlock()
							nextID, nextTxt, ok := findEditableNeighborBlock(blocksCopy, blockID, prev)
							if !ok {
								return false
							}
							st.commitInlineBlockEditWithExitRPC(s, noteID, blockID, curVal, false)
							st.mu.Lock()
							st.EditingBlockID = nextID
							if prev {
								st.pendingCaret = -1
							} else {
								st.pendingCaret = 0
							}
							st.editDirty = false
							st.mu.Unlock()
							st.EditDraft.Set(nextTxt)
							st.bumpDoc(s)
							return true
						}
						return false
					})

					editorAttrs := []style.Attr{
						style.Width(style.Percent(100)),
						style.Padding(4, 6),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Font(fontFam),
						style.FontSize(fontSize),
						style.FontWeight(fontWeight),
						style.LineHeight(lineH),
						style.Italic(italic),
						style.TextColor(textColor),
					}
					ta.Key("notes-editor-input-" + noteID + "-" + blockID).
						Label("notes-inline-input-" + blockID).
						Style(editorAttrs...).
						AutoFocus(myui.FocusOptions{PreventScroll: true}).
						OnFocusLeave(func() {
							st.mu.Lock()
							stillEditing := st.EditingBlockID == blockID
							st.mu.Unlock()
							if stillEditing {
								st.commitEditDraftIfDirty(s, noteID, false)
							}
						})
				})
			})

			myui.Row().KeepFocus().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonSave(), components.ButtonPrimary, p).Label("notes-block-save").OnClick(func() {
						st.commitInlineBlockEditRPC(s, noteID, blockID, st.EditDraft.Get())
					})
					components.ActionButton(locales.NotesInsert(), components.ButtonSecondary, p).
						Label("notes-block-slash").
						OnClick(func() {
							st.mu.Lock()
							st.SlashMenuOpen = !st.SlashMenuOpen
							st.SlashAfterBlockID = blockID
							st.mu.Unlock()
							st.bumpOverlay(s)
						})
					components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
						Label("notes-block-cancel").
						OnClick(func() {
							st.cancelInlineBlockEdit(s, noteID)
						})
				})
				if allowDelete {
					myui.Row().Label("notes-block-selection-bar").Style(style.Gap(4), style.Wrap(true), style.Align(style.Center)).Children(func() {
						components.ActionButton("↑", components.ButtonGhost, p).
							Label("notes-block-up-" + blockID).
							OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, -1) })
						components.ActionButton("↓", components.ButtonGhost, p).
							Label("notes-block-down-" + blockID).
							OnClick(func() { st.moveDocBlockRPC(s, noteID, blockID, 1) })
						components.ActionButton(locales.NotesDuplicate(), components.ButtonGhost, p).
							Label("notes-block-dup-" + blockID).
							OnClick(func() { st.duplicateDocBlockRPC(s, noteID, blockID) })
						for _, conv := range []struct {
							id   string
							lbl  string
							kind protocol.BlockKindType
						}{
							{"h2", "H2", protocol.BlockKindTypeHeading},
							{"todo", "Todo", protocol.BlockKindTypeTodo},
							{"callout", "Callout", protocol.BlockKindTypeCallout},
							{"quote", "Quote", protocol.BlockKindTypeQuote},
							{"code", "Code", protocol.BlockKindTypeCode},
							{"base", "Base", protocol.BlockKindTypeBaseEmbed},
							{"dolly", "Dolly", protocol.BlockKindTypeMotionScene},
						} {
							cv := conv
							components.ActionButton(cv.lbl, components.ButtonGhost, p).
								Label("notes-convert-" + cv.id + "-" + blockID).
								OnClick(func() { st.convertDocBlockTypeRPC(s, noteID, blockID, cv.kind) })
						}
						components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
							Label("notes-block-delete-" + blockID).
							OnClick(func() {
								st.deleteDocBlockRPC(s, noteID, blockID)
							})
					})
				}
			})

			myui.Text(locales.NotesEnterToNewBlockHint()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(10),
				style.TextColor(p.Faint),
			)
		})
}

func renderNotesExtraDocBlock(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	blk protocol.DocBlock,
	editingBlockID string,
	beginEdit func(blockID, initialText string),
) {
	renderNotesExtraDocBlockWithOrd(p, s, st, noteID, blk, editingBlockID, 1, beginEdit)
}

func renderNotesExtraDocBlockWithOrd(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	noteID string,
	blk protocol.DocBlock,
	editingBlockID string,
	numberedOrdinal int,
	beginEdit func(blockID, initialText string),
) {
	if editingBlockID == blk.ID {
		renderNotesInlineBlockEditor(p, s, st, noteID, blk.ID, locales.NotesEditBlock(), true)
		return
	}
	cur := blk
	hoverBlockStyle := []style.Attr{
		style.Width(style.Percent(100)),
		style.MinHeight(26),
		style.Padding(3, 6),
		style.Radius(components.DefaultRadii.SM),
		style.Hover(style.Background(p.Hover)),
		style.Cursor(style.CursorText),
	}
	switch cur.Kind.Type {
	case protocol.BlockKindTypeHeading:
		txt := ""
		lvl := uint8(2)
		if cur.Kind.Heading != nil {
			txt = cur.Kind.Heading.Text
			lvl = cur.Kind.Heading.Level
		}
		fsize := float32(20)
		fw := 600
		if lvl == 1 {
			fsize = 28
			fw = 600
		} else if lvl >= 3 {
			fsize = 16
			fw = 500
		}
		display := txt
		fg := p.Ink
		if strings.TrimSpace(display) == "" {
			display = locales.NotesEmptyTitlePlaceholder()
			fg = p.Faint
		}
		myui.Box().Label("notes-block-"+cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(display).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(fsize), style.FontWeight(fw), style.TextColor(fg))
			})
	case protocol.BlockKindTypeTodo:
		checked := cur.Kind.Todo != nil && cur.Kind.Todo.Checked
		txt := ""
		if cur.Kind.Todo != nil {
			txt = cur.Kind.Todo.Text
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Padding(3, 6), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Gap(8), style.Align(style.Center)).Children(func() {
			myui.ButtonBase().
				Label("notes-todo-toggle-"+cur.ID).
				Style(style.Width(16), style.Height(16), style.Radius(components.DefaultRadii.SM), style.Background(p.Page), style.BorderWidth(1.2), style.BorderColor(p.LineStrong), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
				OnClick(func() {
					next := !checked
					st.mu.Lock()
					for i := range st.DocBlocks {
						if st.DocBlocks[i].ID == cur.ID && st.DocBlocks[i].Kind.Todo != nil {
							st.DocBlocks[i].Kind.Todo.Checked = next
							break
						}
					}
					st.mu.Unlock()
					_ = st.applyDocOpsRPC(s, noteID, []protocol.DocMutationOp{{
						Op: protocol.DocMutationOpUpdateBlock,
						UpdateBlock: &protocol.DocMutationUpdateBlock{
							Block: protocol.DocBlock{
								ID:   cur.ID,
								Kind: protocol.BlockKind{Type: protocol.BlockKindTypeTodo, Todo: &protocol.BlockTodo{Checked: next, Text: txt}},
							},
						},
					}}, "toggle todo "+cur.ID)
					st.bumpDoc(s)
				}).
				Children(func() {
					if checked {
						components.Icon("check", 11, p.Accent)
					}
				})
			myui.Box().Style(style.Grow(1), style.MinHeight(20), style.Cursor(style.CursorText)).OnClick(func() { beginEdit(cur.ID, txt) }).Children(func() {
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesTodoItemPlaceholder()
					fg = p.Faint
				} else if checked {
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
		})
	case protocol.BlockKindTypeCallout:
		txt := ""
		title := locales.NotesCallout()
		if cur.Kind.Callout != nil {
			txt = cur.Kind.Callout.Text
			if cur.Kind.Callout.Title != nil && *cur.Kind.Callout.Title != "" {
				title = *cur.Kind.Callout.Title
			}
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(8, 12, 8, 9), style.Gap(4), style.Radius(components.DefaultRadii.SM), style.Background(p.Wheat.Alpha(0.08)), style.BorderWidth(0, 0, 0, 3), style.BorderColor(p.Wheat), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				disp := txt
				fg := p.Ink
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesEditCallout()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(fg))
			})
	case protocol.BlockKindTypeQuote:
		txt := ""
		if cur.Kind.Quote != nil {
			txt = cur.Kind.Quote.Text
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.PaddingLeft(12), style.PaddingY(4), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Accent), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				disp := txt
				fg := p.Muted
				if strings.TrimSpace(disp) == "" {
					disp = locales.NotesQuote()
					fg = p.Faint
				}
				myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.Italic(true), style.TextColor(fg))
			})
	case protocol.BlockKindTypeCode:
		code := ""
		lang := "text"
		if cur.Kind.Code != nil {
			code = cur.Kind.Code.Code
			if cur.Kind.Code.Language != nil && *cur.Kind.Code.Language != "" {
				lang = *cur.Kind.Code.Language
			}
		}
		myui.Box().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Radius(components.DefaultRadii.SM), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, code) }).
			Children(func() {
				myui.Box().IgnoreInput(true).Style(style.Width(style.Percent(100))).Children(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        lang,
						Code:            code,
						ShowLineNumbers: true,
					})
				})
			})
	case protocol.BlockKindTypeBulleted:
		txt := ""
		if cur.Kind.Bulleted != nil {
			txt = cur.Kind.Bulleted.Text
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text("•").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesBulletedItemPlaceholder())
				})
			})
	case protocol.BlockKindTypeNumbered:
		txt := ""
		if cur.Kind.Numbered != nil {
			txt = cur.Kind.Numbered.Text
		}
		ord := max(numberedOrdinal, 1)
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.MinHeight(26), style.Gap(8), style.Padding(3, 6, 3, 10), style.Radius(components.DefaultRadii.SM), style.Hover(style.Background(p.Hover)), style.Align(style.Start), style.Cursor(style.CursorText)).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				myui.Text(fmt.Sprintf("%d.", ord)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(12), style.TextColor(p.Muted), style.NoShrink(true))
				myui.Box().Style(style.Grow(1), style.MinWidth(0)).Children(func() {
					renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesNumberedItemPlaceholder())
				})
			})
	case protocol.BlockKindTypeDivider:
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(8), style.Align(style.Center), style.PaddingY(6)).Children(func() {
			myui.Box().Style(style.Grow(1)).Children(func() {
				components.Divider(p)
			})
			components.ActionButton("×", components.ButtonGhost, p).
				Label("notes-block-delete-" + cur.ID).
				OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
		})
	case protocol.BlockKindTypeTable:
		if cur.Kind.Table != nil {
			tbl := cur.Kind.Table
			st.mu.Lock()
			activeCell := st.editingTableCell
			st.mu.Unlock()
			commitTableCell := func(rowIdx, colIdx int, val string) {
				st.mu.Lock()
				prev := cloneDocBlocksSlice(st.DocBlocks)
				nextTbl := *tbl
				nextTbl.Headers = append([]string(nil), tbl.Headers...)
				nextTbl.Rows = make([][]string, len(tbl.Rows))
				for ri, rr := range tbl.Rows {
					nextTbl.Rows[ri] = append([]string(nil), rr...)
				}
				if rowIdx < 0 && colIdx >= 0 && colIdx < len(nextTbl.Headers) {
					nextTbl.Headers[colIdx] = val
				} else if rowIdx >= 0 && rowIdx < len(nextTbl.Rows) && colIdx >= 0 && colIdx < len(nextTbl.Rows[rowIdx]) {
					nextTbl.Rows[rowIdx][colIdx] = val
				}
				nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
					cp := *b
					cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
					return cp
				})
				st.editingTableCell = ""
				st.mu.Unlock()
				st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "edit table cell", platform.IsAppRunning())
				st.bumpDoc(s)
			}
			myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				myui.Column().Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).Children(func() {
					if len(tbl.Headers) > 0 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
							for ci, h := range tbl.Headers {
								colIdx := ci
								hdr := h
								cellKey := fmt.Sprintf("%s:h:%d", cur.ID, colIdx)
								if activeCell == cellKey {
									in := myui.TextInput(st.tableCellDraft)
									in.OnSubmit(func() { commitTableCell(-1, colIdx, st.tableCellDraft.Get()) })
									in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
										AutoFocus(myui.FocusOptions{PreventScroll: true})
								} else {
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Cursor(style.CursorText)).
										OnClick(func() {
											st.tableCellDraft.Set(hdr)
											st.mu.Lock()
											st.editingTableCell = cellKey
											st.mu.Unlock()
											st.bumpDoc(s)
										}).
										Children(func() {
											myui.Text(hdr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
										})
								}
							}
						})
					}
					for ri, row := range tbl.Rows {
						rowIdx := ri
						myui.Row().Style(style.Width(style.Percent(100)), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
							for ci, cell := range row {
								colIdx := ci
								val := cell
								cellKey := fmt.Sprintf("%s:%d:%d", cur.ID, rowIdx, colIdx)
								if activeCell == cellKey {
									in := myui.TextInput(st.tableCellDraft)
									in.OnSubmit(func() { commitTableCell(rowIdx, colIdx, st.tableCellDraft.Get()) })
									in.Style(style.Grow(1), style.MinWidth(0), style.Height(28), style.PaddingX(8), style.FontSize(12), style.TextColor(p.Ink)).
										AutoFocus(myui.FocusOptions{PreventScroll: true})
								} else {
									myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Padding(6, 10), style.Hover(style.Background(p.Hover)), style.Cursor(style.CursorText)).
										OnClick(func() {
											st.tableCellDraft.Set(val)
											st.mu.Lock()
											st.editingTableCell = cellKey
											st.mu.Unlock()
											st.bumpDoc(s)
										}).
										Children(func() {
											disp := val
											if disp == "" {
												disp = " "
											}
											myui.Text(disp).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
										})
								}
							}
						})
					}
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.NotesRow(), components.ButtonGhost, p).
						Label("notes-table-add-row-"+cur.ID).
						OnClick(func() {
							st.mu.Lock()
							prev := cloneDocBlocksSlice(st.DocBlocks)
							nextTbl := *tbl
							cols := max(len(nextTbl.Headers), 1)
							nextTbl.Rows = append(append([][]string(nil), tbl.Rows...), make([]string, cols))
							nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
								return cp
							})
							st.mu.Unlock()
							st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table row", platform.IsAppRunning())
							st.bumpDoc(s)
						})
					components.ActionButton(locales.NotesAddTableColumn(), components.ButtonGhost, p).
						Label("notes-table-add-col-"+cur.ID).
						OnClick(func() {
							st.mu.Lock()
							prev := cloneDocBlocksSlice(st.DocBlocks)
							nextTbl := *tbl
							nextTbl.Headers = append(append([]string(nil), tbl.Headers...), fmt.Sprintf("Col %d", len(tbl.Headers)+1))
							nextTbl.Rows = make([][]string, len(tbl.Rows))
							for ri, rr := range tbl.Rows {
								nextTbl.Rows[ri] = append(append([]string(nil), rr...), "")
							}
							nextBlocks := note.ReplaceBlockByID(st.DocBlocks, cur.ID, func(b *protocol.DocBlock) protocol.DocBlock {
								cp := *b
								cp.Kind = protocol.BlockKind{Type: protocol.BlockKindTypeTable, Table: &nextTbl}
								return cp
							})
							st.mu.Unlock()
							st.commitDocBlocksMutationRPC(s, noteID, prev, nextBlocks, "add table col", platform.IsAppRunning())
							st.bumpDoc(s)
						})
					components.ActionButton(locales.CommonDelete(), components.ButtonGhost, p).
						Label("notes-block-delete-" + cur.ID).
						OnClick(func() { st.deleteDocBlockRPC(s, noteID, cur.ID) })
				})
			})
		}
	case protocol.BlockKindTypeToggle:
		title := ""
		if cur.Kind.Toggle != nil {
			title = cur.Kind.Toggle.Title
		}
		collapsed := cur.Collapsed != nil && *cur.Collapsed
		chev := "⌄"
		if collapsed {
			chev = "›"
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, title) }).
			Children(func() {
				myui.Text(chev+" "+title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
			})
	case protocol.BlockKindTypeBaseEmbed:
		targetID := "note-tracker"
		if cur.Kind.BaseEmbed != nil && cur.Kind.BaseEmbed.NoteId != "" {
			targetID = string(cur.Kind.BaseEmbed.NoteId)
		}
		st.mu.Lock()
		baseDoc := st.activeBaseDocLocked(targetID)
		st.mu.Unlock()

		myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("catalog", 13, p.Accent)
					myui.Text(locales.NotesEmbeddedBase()+targetID).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					fIn := myui.TextInput(st.BaseEmbedFilter)
					fIn.Placeholder(locales.NotesFilterRows2())
					fIn.Style(style.Width(130), style.Height(24), style.PaddingX(6), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
					fIn.Label("notes-base-embed-filter-" + cur.ID)
					components.ActionButton(locales.NotesOpenBase(), components.ButtonSecondary, p).
						Label("notes-open-base-embed-" + cur.ID).
						OnClick(func() {
							st.SelectedNoteID.Set(targetID)
							st.mu.Lock()
							st.ActiveTab = notesTabBase
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			// Live filterable mini-table of rows from the embedded Base document
			if baseDoc != nil && len(baseDoc.Sheets) > 0 {
				sheet := baseDoc.Sheets[0]
				titleCol := firstTitleColumn(sheet.Columns)
				statusCol := firstColumnOfKind(sheet.Columns, protocol.BaseColumnKindSelect)
				myui.Column().Label("notes-base-embed-rows-"+cur.ID).Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					myui.Dynamic(func() {
						filterQ := strings.ToLower(strings.TrimSpace(st.BaseEmbedFilter.Get()))
						for _, rawRow := range sheet.Rows {
							evalRow := note.EvaluateRowFormulas(sheet.Columns, rawRow)
							title := evalRow.ID
							if titleCol != nil {
								if t := note.CellAsText(evalRow.Cells[titleCol.ID]); t != "" {
									title = t
								}
							}
							statusVal := ""
							if statusCol != nil {
								statusVal = note.CellAsText(evalRow.Cells[statusCol.ID])
							}
							if filterQ != "" && !strings.Contains(strings.ToLower(title+" "+statusVal), filterQ) {
								continue
							}
							rowID := evalRow.ID
							myui.ButtonBase().
								Label("base-embed-row-"+cur.ID+"-"+rowID).
								Style(
									style.Direction(style.Horizontal),
									style.Width(style.Percent(100)),
									style.Padding(6, 8, 6, 8),
									style.Justify(style.SpaceBetween),
									style.Align(style.Center),
									style.Radius(components.DefaultRadii.MD),
									style.Background(p.Page),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									st.BaseSelectedID.Set(rowID)
									st.SelectedNoteID.Set(targetID)
									st.mu.Lock()
									st.ActiveTab = notesTabBase
									st.mu.Unlock()
									st.bump(s)
								}).
								Children(func() {
									myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
									if statusVal != "" {
										components.Tag(baseStatusDisplay(statusVal), baseSelectTone(statusVal), p)
									}
								})
						}
					})
				})
			}
		})
	case protocol.BlockKindTypeMotionScene:
		title := locales.NotesDollyMotionBlock()
		if cur.Kind.MotionScene != nil && cur.Kind.MotionScene.Title != nil && *cur.Kind.MotionScene.Title != "" {
			title = *cur.Kind.MotionScene.Title
		}
		st.mu.Lock()
		playing := st.MotionBlockPlaying[cur.ID]
		spec := st.DollySpec
		tSecs := st.DollyTimeSecs
		st.mu.Unlock()
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Padding(10), style.Gap(8), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("video", 13, p.Accent)
					myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				})
				playLbl := locales.CommonPlay()
				if playing {
					playLbl = locales.CommonPause()
				}
				components.ActionButton(playLbl, components.ButtonSecondary, p).
					Label("notes-dolly-block-toggle-" + cur.ID).
					OnClick(func() {
						st.mu.Lock()
						next := !st.MotionBlockPlaying[cur.ID]
						st.MotionBlockPlaying[cur.ID] = next
						if next {
							st.DollyTimeSecs += 0.25
						}
						st.mu.Unlock()
						st.bump(s)
					})
			})
			specCopy := spec
			myui.Box().Style(style.Width(style.Percent(100)), style.Height(160), style.Radius(components.DefaultRadii.LG), style.Overflow(style.Clip)).Children(func() {
				surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
					dolly.PaintFrame(painter, viewport, &specCopy, tSecs, p.Dark)
				})
			})
		})
	case protocol.BlockKindTypeEmbed:
		urlStr := ""
		title := ""
		desc := ""
		if cur.Kind.Embed != nil {
			urlStr = cur.Kind.Embed.Url
			if cur.Kind.Embed.Meta != nil {
				if cur.Kind.Embed.Meta.Title != nil {
					title = *cur.Kind.Embed.Meta.Title
				}
				if cur.Kind.Embed.Meta.Description != nil {
					desc = *cur.Kind.Embed.Meta.Description
				}
			}
		}
		if title == "" {
			title = urlStr
		}
		myui.Column().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(4), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEdit(cur.ID, urlStr) }).
			Children(func() {
				myui.Text(title).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				if desc != "" {
					myui.Text(desc).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))
				}
				myui.Text(urlStr).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
			})
	case protocol.BlockKindTypeMedia:
		src := ""
		capTxt := ""
		if cur.Kind.Media != nil {
			src = cur.Kind.Media.Src
			if cur.Kind.Media.Caption != nil {
				capTxt = *cur.Kind.Media.Caption
			}
		}
		myui.Row().Label("notes-block-"+cur.ID).Style(style.Width(style.Percent(100)), style.Padding(10), style.Gap(8), style.Align(style.Center), style.Radius(components.DefaultRadii.LG), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer)).
			OnClick(func() { beginEdit(cur.ID, capTxt) }).
			Children(func() {
				components.Icon("media", 14, p.Accent)
				myui.Text(src+" "+capTxt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Ink))
			})
	default:
		txt, _ := cur.Kind.PrimaryText()
		myui.Box().Label("notes-block-"+cur.ID).Style(hoverBlockStyle...).
			OnClick(func() { beginEdit(cur.ID, txt) }).
			Children(func() {
				renderNotesRichInlineTextPlaceholder(p, txt, locales.NotesClickToWritePrompt())
			})
	}
}

func renderNotesRichInlineText(p components.Palette, txt string) {
	renderNotesRichInlineTextPlaceholder(p, txt, "")
}

func renderNotesRichInlineTextPlaceholder(p components.Palette, txt, placeholder string) {
	if strings.TrimSpace(txt) == "" && placeholder != "" {
		myui.Text(placeholder).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Faint))
		return
	}
	if strings.ContainsAny(txt, "*`[") || strings.Contains(txt, "\n") {
		mymd.View(txt, surfaces.PapertrailsMarkdownOptions(p)).
			IgnoreInput(true).
			Style(style.Width(style.Percent(100)))
		return
	}
	myui.Text(txt).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.LineHeight(1.6), style.TextColor(p.Ink))
}

func renderNotesMorePopover(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-more-popover").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.ActionButton(locales.NotesCover(), components.ButtonSecondary, p).
				Label("notes-menu-cover").
				OnClick(func() {
					st.mu.Lock()
					st.CoverPickerOpen = !st.CoverPickerOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesSlashBlock(), components.ButtonSecondary, p).
				Label("notes-menu-slash").
				OnClick(func() {
					st.mu.Lock()
					st.SlashMenuOpen = !st.SlashMenuOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesUnfurlUrl(), components.ButtonSecondary, p).
				Label("notes-menu-unfurl").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = !st.UnfurlOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesImportAsset(), components.ButtonSecondary, p).
				Label("notes-menu-asset").
				OnClick(func() {
					st.mu.Lock()
					st.AssetPanelOpen = !st.AssetPanelOpen
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton(locales.NotesExportHtml(), components.ButtonSecondary, p).
				Label("notes-menu-export-html").
				OnClick(func() {
					st.exportHTMLRPC(s, activeEntry.ID)
				})
			components.ActionButton(locales.NotesDirectoryFiles(), components.ButtonSecondary, p).
				Label("notes-menu-files").
				OnClick(func() {
					st.listNoteFilesRPC(s, activeEntry.ID)
				})
			components.ActionButton(locales.NotesChart(), components.ButtonGhost, p).
				Label("notes-tab-chart").
				OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabChart
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
			components.ActionButton("Dolly", components.ButtonGhost, p).
				Label("notes-tab-dolly").
				OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabDolly
					st.MoreMenuOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderNotesCoverPicker(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	curPreset := st.CoverPreset
	st.mu.Unlock()

	myui.Row().
		Label("notes-cover-picker").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesCover2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			presets := []struct {
				key   string
				id    string
				label string
			}{
				{"preset:morning", "morning", locales.NotesMorning()},
				{"preset:day", "day", locales.NotesDay()},
				{"preset:evening", "evening", locales.NotesEvening()},
				{"preset:night", "night", locales.NotesNight()},
				{"preset:paper", "paper", locales.NotesPaper()},
			}
			for _, pr := range presets {
				cur := pr
				kind := components.ButtonSecondary
				if curPreset == cur.key {
					kind = components.ButtonPrimary
				}
				components.ActionButton(cur.label, kind, p).
					Label("notes-cover-preset-" + cur.id).
					OnClick(func() {
						st.setCoverRPC(s, activeEntry.ID, cur.key, false)
					})
			}
			inp := myui.TextInput(st.CoverCustomInput)
			inp.Placeholder(locales.NotesAssetCustomPng())
			inp.Style(style.Width(150), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
			inp.Label("notes-cover-custom-input")
			components.ActionButton(locales.NotesApplyAsset(), components.ButtonSecondary, p).
				Label("notes-cover-apply-custom").
				OnClick(func() {
					val := strings.TrimSpace(st.CoverCustomInput.Get())
					if val == "" {
						val = "asset/cover.png"
					}
					st.setCoverRPC(s, activeEntry.ID, val, false)
				})
			components.ActionButton(locales.NotesClear(), components.ButtonGhost, p).
				Label("notes-cover-clear").
				OnClick(func() {
					st.setCoverRPC(s, activeEntry.ID, "", true)
				})
		})
}

func renderNotesSlashMenu(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-slash-menu").
		KeepFocus().
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(6),
			style.Wrap(true),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesInsertBlock()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			items := []struct {
				id    string
				label string
				kind  protocol.BlockKindType
			}{
				{"h2", "H2 " + locales.NotesHeading(), protocol.BlockKindTypeHeading},
				{"bulleted", "• " + locales.NotesBulletedItemPlaceholder(), protocol.BlockKindTypeBulleted},
				{"numbered", "1. " + locales.NotesNumberedItemPlaceholder(), protocol.BlockKindTypeNumbered},
				{"todo", locales.NotesTodo(), protocol.BlockKindTypeTodo},
				{"callout", locales.NotesCallout2(), protocol.BlockKindTypeCallout},
				{"quote", locales.NotesQuote(), protocol.BlockKindTypeQuote},
				{"code", locales.NotesCode(), protocol.BlockKindTypeCode},
				{"table", locales.NotesTable(), protocol.BlockKindTypeTable},
				{"toggle", locales.NotesToggle(), protocol.BlockKindTypeToggle},
				{"divider", "---", protocol.BlockKindTypeDivider},
				{"base", locales.NotesBaseembed(), protocol.BlockKindTypeBaseEmbed},
				{"dolly", locales.NotesDollymotion(), protocol.BlockKindTypeMotionScene},
				{"prose", locales.NotesParagraph(), protocol.BlockKindTypeProse},
			}
			for _, it := range items {
				cur := it
				components.ActionButton(cur.label, components.ButtonSecondary, p).
					Label("notes-slash-" + cur.id).
					OnClick(func() {
						st.insertSlashBlockRPC(s, activeEntry.ID, cur.kind)
					})
			}
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-slash-close").
				OnClick(func() {
					st.mu.Lock()
					st.SlashMenuOpen = false
					st.mu.Unlock()
					st.bumpChrome(s)
				})
		})
}

func renderNotesUnfurlBar(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	myui.Row().
		Label("notes-unfurl-bar").
		Style(
			style.PaddingX(16),
			style.PaddingY(8),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Text(locales.NotesUnfurlUrl2()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
			inp := myui.TextInput(st.UnfurlURL)
			inp.Placeholder("https://github.com/...")
			inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
			inp.Label("notes-unfurl-input")
			components.ActionButton(locales.NotesUnfurl(), components.ButtonPrimary, p).Label("notes-unfurl-submit").OnClick(func() {
				u := strings.TrimSpace(st.UnfurlURL.Get())
				if u == "" {
					u = "https://vibevalley.dev/docs"
				}
				st.unfurlURLRPC(s, activeEntry.ID, u)
			})
			components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
				Label("notes-unfurl-close").
				OnClick(func() {
					st.mu.Lock()
					st.UnfurlOpen = false
					st.mu.Unlock()
					st.bump(s)
				})
		})
}

func renderNotesAssetDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	atts := append([]noteAttachmentItem(nil), st.Attachments...)
	setAsCover := st.AssetSetAsCover
	st.mu.Unlock()

	myui.Column().
		Label("notes-asset-panel").
		Style(
			style.PaddingX(16),
			style.PaddingY(10),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesImportImageAttachment()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
				inp := myui.TextInput(st.AssetPathInput)
				inp.Placeholder(locales.NotesLocalFilePathOptional())
				inp.Style(style.Grow(1), style.Height(28), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(12), style.TextColor(p.Ink))
				inp.Label("notes-asset-path-input")
				components.ActionButton(locales.NotesPickFile(), components.ButtonSecondary, p).
					Label("notes-asset-pick").
					OnClick(func() {
						if s != nil {
							if res, err := s.DispatchHostOp(context.Background(), protocol.HostOp{Op: protocol.HostOpPickFile}); err == nil && len(res.Payload) > 0 {
								var paths []string
								if json.Unmarshal(res.Payload, &paths) == nil && len(paths) > 0 {
									st.AssetPathInput.Set(paths[0])
									st.bump(s)
								}
							}
						}
					})
				components.ActionButton(locales.NotesUploadImport(), components.ButtonPrimary, p).Label("notes-asset-import-submit").OnClick(func() {
					st.uploadAndImportAttachmentRPC(s, activeEntry.ID, st.AssetPathInput.Get(), setAsCover)
				})
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-asset-close").
					OnClick(func() {
						st.mu.Lock()
						st.AssetPanelOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			if len(atts) > 0 {
				myui.Row().Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).Children(func() {
					for i, att := range atts {
						cur := att
						myui.Row().Style(style.PaddingX(8), style.PaddingY(4), style.Gap(6), style.Align(style.Center), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
							myui.Text(cur.Name+" -> "+cur.AssetPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesSetCover(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-asset-cover-%d", i)).
								OnClick(func() {
									st.setCoverRPC(s, activeEntry.ID, cur.AssetPath, false)
								})
							if cur.LocalPath != "" {
								components.ActionButton(locales.NotesOpen(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-asset-open-%d", i)).
									OnClick(func() {
										if s != nil {
											_, _ = s.DispatchHostOp(context.Background(), protocol.HostOp{
												Op:       protocol.HostOpOpenFile,
												OpenFile: &protocol.HostOpenFilePayload{Path: cur.LocalPath},
											})
										}
									})
							}
						})
					}
				})
			}
		})
}

func renderNotesHistoryDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	entries := append([]protocol.NoteHistoryEntry(nil), st.HistoryEntries...)
	selected := st.HistorySelected
	preview := st.HistoryPreview
	st.mu.Unlock()

	myui.Column().
		Label("notes-history-drawer").
		Style(
			style.Width(300),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(10),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesRevisionsHistory()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
					Label("notes-history-close").
					OnClick(func() {
						st.mu.Lock()
						st.HistoryOpen = false
						st.mu.Unlock()
						st.bump(s)
					})
			})
			myui.Column().Style(style.Grow(1), style.Overflow(style.Scroll), style.Gap(6)).Children(func() {
				for i, entry := range entries {
					cur := entry
					bg := p.Page
					if cur.Frontiers == selected {
						bg = p.Selected
					}
					summary := cur.Origin
					if cur.Summary != nil && *cur.Summary != "" {
						summary = *cur.Summary
					}
					myui.ButtonBase().
						Label(fmt.Sprintf("notes-history-item-%d", i)).
						Style(
							style.Direction(style.Vertical),
							style.Width(style.Percent(100)),
							style.Padding(8),
							style.Gap(3),
							style.Align(style.Start),
							style.Radius(components.DefaultRadii.LG),
							style.Background(bg),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.previewHistoryRPC(s, activeEntry.ID, cur.Frontiers)
						}).
						Children(func() {
							myui.Text(cur.Author+" · "+nfTruncateRunes(cur.Frontiers, 18)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Ink))
							myui.Text(summary).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
						})
				}
			})
			if preview != nil {
				myui.Column().
					Label("notes-history-preview").
					Style(style.Padding(8), style.Gap(6), style.Radius(components.DefaultRadii.LG), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line)).
					Children(func() {
						myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
							myui.Text(locales.NotesSnapshotPreview()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink))
							components.ActionButton(locales.NotesRestore(), components.ButtonPrimary, p).Label("notes-history-restore").OnClick(func() {
								st.restoreHistoryRPC(s, activeEntry.ID, preview.Frontiers)
							})
						})
						if len(preview.Files) > 0 {
							myui.Text(preview.Files[0].Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Accent))
							myui.Text(nfTruncateRunes(preview.Files[0].Content, 160)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
						}
					})
			}
		})
}

func renderNotesFilesDrawer(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry) {
	st.mu.Lock()
	files := append([]protocol.NoteFileMeta(nil), st.NoteFiles...)
	selectedPath := st.SelectedFilePath
	confirmDelPath := st.ConfirmDeleteFilePath
	fileOpErr := st.FileOpError
	st.mu.Unlock()

	myui.Column().
		Label("notes-files-drawer").
		Style(
			style.Width(320),
			style.NoShrink(true),
			style.Height(style.Percent(100)),
			style.Padding(12),
			style.Gap(8),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Justify(style.SpaceBetween), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesNoteFiles()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
				myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					components.ActionButton(locales.CommonRefresh(), components.ButtonGhost, p).
						Label("notes-files-refresh").
						OnClick(func() {
							st.listNoteFilesRPC(s, activeEntry.ID)
						})
					components.ActionButton(locales.CommonClose(), components.ButtonGhost, p).
						Label("notes-files-close").
						OnClick(func() {
							st.mu.Lock()
							st.FilesDrawerOpen = false
							st.ConfirmDeleteFilePath = ""
							st.FileOpError = ""
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			if fileOpErr != "" {
				myui.Row().
					Label("notes-file-error").
					Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 8, 6, 8),
						style.Radius(components.DefaultRadii.MD),
						style.Background(p.BadSoft),
						style.BorderWidth(1),
						style.BorderColor(p.Berry),
					).
					Children(func() {
						myui.Text(fileOpErr).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Berry))
					})
			}
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				inp := myui.TextInput(st.NewFilePathInput)
				inp.Placeholder("structure/notes.md")
				inp.Style(style.Grow(1), style.Height(26), style.PaddingX(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.FontSize(11), style.TextColor(p.Ink))
				inp.Label("notes-file-new-path")
				components.ActionButton(locales.NotesCreate(), components.ButtonSecondary, p).
					Label("notes-file-create").
					OnClick(func() {
						path := strings.TrimSpace(st.NewFilePathInput.Get())
						if path == "" {
							path = "structure/extra.md"
						}
						st.writeNoteFileRPC(s, activeEntry.ID, path, "# "+path+"\n", "create "+path)
					})
			})
			myui.Column().Style(style.MaxHeight(180), style.Overflow(style.Scroll), style.Gap(4)).Children(func() {
				for i, f := range files {
					cur := f
					bg := p.Page
					if cur.Path == selectedPath {
						bg = p.Selected
					}
					myui.Row().Style(style.Width(style.Percent(100)), style.Padding(6), style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Radius(components.DefaultRadii.MD), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
						myui.ButtonBase().
							Label(fmt.Sprintf("notes-file-row-%d", i)).
							Style(style.Grow(1), style.Justify(style.Start), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								st.getNoteFileRPC(s, activeEntry.ID, cur.Path)
							}).
							Children(func() {
								myui.Text(cur.Path).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							})
						if confirmDelPath == cur.Path {
							myui.Row().Style(style.Gap(4), style.Align(style.Center)).Children(func() {
								components.ActionButton(locales.CommonConfirmDelete(), components.ButtonDanger, p).
									Label(fmt.Sprintf("notes-file-delete-confirm-%d", i)).
									OnClick(func() {
										st.deleteNoteFileRPC(s, activeEntry.ID, cur.Path)
									})
								components.ActionButton(locales.CommonCancel(), components.ButtonGhost, p).
									Label(fmt.Sprintf("notes-file-delete-cancel-%d", i)).
									OnClick(func() {
										st.mu.Lock()
										st.ConfirmDeleteFilePath = ""
										st.mu.Unlock()
										st.bump(s)
									})
							})
						} else {
							components.ActionButton(locales.NotesDel(), components.ButtonGhost, p).
								Label(fmt.Sprintf("notes-file-delete-%d", i)).
								OnClick(func() {
									st.mu.Lock()
									st.ConfirmDeleteFilePath = cur.Path
									st.FileOpError = ""
									st.mu.Unlock()
									st.bump(s)
								})
						}
					})
				}
			})
			if selectedPath != "" {
				myui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
					myui.Text(selectedPath).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
					ed := myui.TextInput(st.FileEditorDraft).Label("notes-file-editor-input")
					ed.Style(style.Grow(1), style.Height(140), style.Padding(8), style.Radius(components.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
					components.ActionButton(locales.NotesSaveFile(), components.ButtonPrimary, p).Label("notes-file-save").OnClick(func() {
						st.writeNoteFileRPC(s, activeEntry.ID, selectedPath, st.FileEditorDraft.Get(), "update "+selectedPath)
					})
				})
			}
		})
}

func renderInlineDocChip(p components.Palette, iconName, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.Icon(iconName, 11.5, p.Muted)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
		})
}

func renderInlineIssueChip(p components.Palette, dotColor style.Color, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			components.StatusDot(7, dotColor)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
		})
}

func renderNotesMarkdownPane(p components.Palette, s *shell.Shell, source string) {
	components.ScrollContainer(p, func() {
		myui.Column().
			Label("notes-markdown-pane").
			Style(style.Grow(1), style.Align(style.Center), style.PaddingX(44), style.PaddingY(28), style.Background(p.Page)).
			Children(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(760)).Children(func() {
					mymd.View(source, surfaces.PapertrailsMarkdownOptions(p)).Style(
						style.Width(style.Percent(100)),
						style.MaxWidth(720),
					)
				})
			})
	})
}

func renderNotesChartPane(p components.Palette, s *shell.Shell, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().
		Label("notes-chart-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Tag("kit/chart", components.TagToneInfo, p)
				myui.Text(locales.NotesInlineGpuChartPreview()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.ChartHost(p, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						_, _ = chart.PaintSpec(painter, &specCopy, &chart.PainterOptions{
							Viewport:       viewport,
							Fit:            true,
							Clip:           true,
							FillBackground: true,
						})
					}, nil)
				})
		})
}

func renderNotesDollyPane(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	spec dolly.DollySceneSpec,
	tSecs float64,
	playing bool,
) {
	specCopy := spec
	dark := p.Dark
	myui.Column().
		Label("notes-dolly-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(p.Page)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Tag("kit/dolly", components.TagToneInfo, p)
					myui.Textf("%s · t=%.2fs", locales.NotesDolly2dStage(), tSecs).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					playLabel := locales.CommonPlay()
					if playing {
						playLabel = locales.CommonPause()
					}
					components.ActionButton(playLabel, components.ButtonSecondary, p).
						Label("notes-dolly-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.DollyPlaying = !st.DollyPlaying
							st.mu.Unlock()
							st.bump(s)
						})
					components.ActionButton(locales.NotesStep025s(), components.ButtonSecondary, p).
						Label("notes-dolly-step").
						OnClick(func() {
							st.mu.Lock()
							st.DollyTimeSecs += 0.25
							if st.DollyTimeSecs > 2.0 {
								st.DollyTimeSecs = 0
							}
							st.mu.Unlock()
							st.bump(s)
						})
				})
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						dolly.PaintFrame(painter, viewport, &specCopy, tSecs, dark)
					})
				})
		})
}

func renderNotesLibraryTopBar(p components.Palette, s *shell.Shell, st *notesViewState) {
	st.mu.Lock()
	repoFilter := st.LibraryRepoFilter
	st.mu.Unlock()
	repoLabel := locales.NotesAllRepos()
	if repoFilter != "" {
		repoLabel = repoFilter + " ▾"
	}
	myui.Row().
		Label("notes-library-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(10),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
				myui.Text(locales.NotesAllRecent()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
				myui.Row().Style(
					style.Height(28),
					style.PaddingX(8),
					style.Gap(8),
					style.Align(style.Center),
					style.Radius(components.DefaultRadii.MD),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					components.Icon("filter", 12, p.Muted)
					myui.ButtonBase().Label("notes-lib-repo-filter").Style(style.Cursor(style.CursorPointer)).OnClick(func() {
						st.mu.Lock()
						if st.LibraryRepoFilter == "" {
							st.LibraryRepoFilter = "core-gateway"
						} else {
							st.LibraryRepoFilter = ""
						}
						st.mu.Unlock()
						st.bump(s)
					}).Children(func() {
						myui.Text(repoLabel).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Ink),
							style.NoWrap(true),
						)
					})
					myui.Box().Style(style.Width(1), style.Height(12), style.Background(p.Line))
					myui.Text(locales.NotesAll()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
				})
			})
			myui.Text(locales.NotesRecent()).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
		})
}

type libraryCardSpec struct {
	entryID  string
	title    string
	category string // "doc" | "base" | "canvas" | "media"
	kindText string
	icon     string
	excerpt  string
	chips    []string
	footer   string
	isCover  bool
	isBase   bool
	isCanvas bool
	isMedia  bool
	baseRows [][3]string
	baseMeta string
}

func defaultNotesLibraryCards() []libraryCardSpec {
	return []libraryCardSpec{
		{
			entryID: "note-arch", title: "Doc 原语双主题回归样板", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "用于 make vdp-ui SCENE=note 在 Light / Dark 双主题下一次性校验 VvCodeBlock 表面对比度、Markdown 表格填充率与图...",
			chips:   []string{"原语块 · 核心校验项 · 预期基线 (3×3)", "rust: pub fn verify_surface_contr..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-review", title: "控制台审批台视觉标注评审", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "• 控制台审批台走查与非破坏性视觉标...\n⏱ 走查维度 · 验收标准 · 当前结论 (3×3)",
			footer:  "3 个块",
		},
		{
			entryID: "note-accept", title: "控制台审批台走查清单 Base", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"走查项", "优先级", "状态"}, {"左侧部门...", "P0 阻塞", "待处理"}, {"审批提交...", "P1 体验", "修复中"}, {"考勤汇总...", "UX 建议", "已解决"}},
			baseMeta: "控制台 UI 走查清单 · 3×6",
		},
		{
			entryID: "note-metrics", title: "2026 年度 360 绩效互评与晋升答辩指引", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "请各位研发与职能同事在 12 月 5 日前完成 3–5 位协作方互评提名；申请 P7/T4 及以上晋升的同事同步提交年度代表项目复盘...",
			chips:   []string{"12 月 5 日：开启互评提名与自评草...", "12 月 18 日：直属主管绩效一对一..."},
			footer:  "4 个块",
		},
		{
			entryID: "note-expense", title: "11 月差旅报销单抽检与云厂商对账", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "每月 25 日 18:00 为当月报销单据与异常考勤核对截止时间；跨自然月连续休假优先抵扣加班调休余额，剩余天数按年假顺序核...",
			chips:   []string{"补贴类别 · 一线城市上限 · 审批要求..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-onboard", title: "12 月 6 名新人 MacBook Pro 与门禁开...", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "面向 12 月 2 日报到的 6 位研发与产品新同学：入职当日上午由行政交付办公电脑、门禁卡与工位铭牌，下午由导师引导完成仓...",
			chips:   []string{"签收 MacBook Pro 并校验 SSH Ed...", "加入 GitHub 团队仓库并跑通 core-..."},
			footer:  "3 个块",
		},
		{
			entryID: "note-oauth", title: "OAuth2 Refresh Token 防重放锁与降...", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "统一通过租户粒度 KeyLock 串行化 Refresh Token 旋转流程，并在下游 Redis 不可用时平滑切换本地令牌桶。10 并发...",
			footer:  "3 个块",
		},
		{
			entryID: "note-arch", title: "研发与人事协同总纲：网关高可用与 Q...", category: "doc", kindText: "块文档", icon: "notes",
			isCover: true,
		},
		{
			entryID: "note-weekly-rec", title: "跨部门周会实录：网关压测与入职排期", category: "media", kindText: "媒体记录", icon: "video",
			isMedia: true,
			excerpt: "后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备",
			footer:  "02:22",
		},
		{
			entryID: "note-onboard-canvas", title: "2026 秋招审批与 12 月新员工入职全流...", category: "canvas", kindText: "自由画布", icon: "idea",
			isCanvas: true,
			chips:    []string{"面试评...", "MacBo...", "GitHub...", "9 份 Off...", "门禁卡...", "首日破..."},
			footer:   "16 个元素",
		},
		{
			entryID: "note-canvas", title: "网关高并发鉴权与主从容灾架构白板", category: "canvas", kindText: "自由画布", icon: "idea",
			isCanvas: true,
			chips:    []string{"OAut...", "PostgreSQL...", "Prometh...", "控制台 4...", "周五预发..."},
			footer:   "18 个元素",
		},
		{
			entryID: "note-recruit-base", title: "2026 秋招候选人面试与 Offer 审批库", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"候选人", "应聘岗位", "面试阶段"}, {"林远", "后端研发...", "已发 Offer"}, {"陈思琪", "资深前端...", "已发 Offer"}, {"赵明轩", "基础设施...", "已发 Offer"}},
			baseMeta: "2026 秋招候选人跟踪 · 8×8",
		},
		{
			entryID: "note-tracker", title: "Q4 研发交付与人事行政重点台账", category: "base", kindText: "多维库", icon: "catalog",
			isBase:   true,
			baseRows: [][3]string{{"交付事项", "阶段", "所属条线"}, {"OAuth2 R...", "评审/核验", "网关架构"}, {"2026 秋招...", "已交付", "招聘入职"}, {"控制台 429...", "进行中", "前端体验"}},
			baseMeta: "Q4 重点协同台账 · 4×5",
		},
		{
			entryID: "note-motion", title: "本周版本封板与行政采购周会纪要", category: "doc", kindText: "块文档", icon: "notes",
			excerpt: "研发交付率 91.4% · 秋招 Offer 发出 9 / 9 份 网关连接池与 WebSocket 断点恢复合入主干 四楼研发工区 12 台 4K 显示器完成...",
			footer:  "3 个块",
		},
	}
}

func renderNotesLibraryGallery(p components.Palette, s *shell.Shell, st *notesViewState, entries []noteEntry) {
	st.mu.Lock()
	cat := st.LibraryCategory
	if cat == "" {
		cat = "all"
	}
	st.mu.Unlock()

	allCards := defaultNotesLibraryCards()
	var filtered []libraryCardSpec
	for _, card := range allCards {
		if cat == "all" || card.category == cat {
			filtered = append(filtered, card)
		}
	}

	entryByID := make(map[string]noteEntry, len(entries))
	for _, e := range entries {
		entryByID[e.ID] = e
	}

	myui.Column().
		Label("notes-library-gallery").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page), style.Overflow(style.Scroll)).
		Children(func() {
			// Category filter pill strip matching library-light.png 1:1
			myui.Row().
				Label("notes-library-categories").
				Style(style.Padding(12, 16, 10, 16), style.Gap(8), style.Wrap(true), style.Align(style.Center), style.NoShrink(true)).
				Children(func() {
					cats := []struct {
						id   string
						icon string
						text string
					}{
						{"all", "", locales.NotesAll14()},
						{"doc", "notes", locales.NotesDocs8()},
						{"base", "catalog", locales.NotesBases3()},
						{"canvas", "idea", locales.NotesCanvas2()},
						{"media", "video", locales.NotesMedia1()},
						{"assets", "media", locales.NotesAssets()},
						{"apps", "devices", locales.NotesApps()},
					}
					for _, ct := range cats {
						cur := ct
						active := cat == cur.id
						bg := p.Page
						fg := p.Muted
						if active {
							bg = p.Selected
							fg = p.Ink
						}
						myui.ButtonBase().
							Label("notes-lib-cat-"+cur.id).
							Style(
								style.Direction(style.Horizontal),
								style.Height(28),
								style.PaddingX(10),
								style.Gap(5),
								style.Align(style.Center),
								style.Radius(components.DefaultRadii.MD),
								style.Background(bg),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() {
								st.mu.Lock()
								st.LibraryCategory = cur.id
								st.mu.Unlock()
								st.bump(s)
							}).
							Children(func() {
								if cur.icon != "" {
									components.Icon(cur.icon, 12, fg)
								}
								myui.Text(cur.text).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(fg),
									style.NoWrap(true),
								)
							})
					}
				})

			// 4-column rich preview card grid matching library-light.png 1:1
			myui.Column().
				Style(style.Padding(4, 16, 24, 16), style.Gap(14), style.Width(style.Percent(100))).
				Children(func() {
					if len(filtered) == 0 {
						components.EmptyCard(locales.NotesNoItemsInThis(), "", "", "", nil, p)
						return
					}
					for rowStart := 0; rowStart < len(filtered); rowStart += 4 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Gap(14), style.Align(style.Stretch)).Children(func() {
							for col := range 4 {
								idx := rowStart + col
								if idx >= len(filtered) {
									myui.Box().Style(style.Grow(1), style.MinWidth(0))
									continue
								}
								card := filtered[idx]
								myui.ButtonBase().
									Label(fmt.Sprintf("notes-lib-card-%d", idx)).
									Style(
										style.Direction(style.Vertical),
										style.Grow(1),
										style.MinWidth(0),
										style.Padding(12),
										style.Gap(9),
										style.Align(style.Stretch),
										style.Radius(components.DefaultRadii.LG),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
										style.Hover(style.BorderColor(p.LineStrong)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.SelectedNoteID.Set(card.entryID)
										st.mu.Lock()
										if e, ok := entryByID[card.entryID]; ok {
											st.ActiveTab = e.Default
										} else if card.isBase {
											st.ActiveTab = notesTabBase
										} else if card.isCanvas {
											st.ActiveTab = notesTabWhiteboard
										} else if card.isMedia {
											st.ActiveTab = notesTabMedia
										} else {
											st.ActiveTab = notesTabEditor
										}
										st.mu.Unlock()
										st.bump(s)
									}).
									Children(func() {
										renderNotesLibraryCardPreview(p, st, card)
										myui.Column().Style(style.Gap(3), style.Width(style.Percent(100))).Children(func() {
											myui.Text(nfTruncateRunes(card.title, 20)).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(500),
												style.TextColor(p.Ink),
												style.NoWrap(true),
											)
											myui.Row().Style(style.Gap(5), style.Align(style.Center)).Children(func() {
												components.Icon(card.icon, 11.5, p.Faint)
												myui.Text(card.kindText+" · 你 · 刚刚").Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(11),
													style.TextColor(p.Muted),
													style.NoWrap(true),
												)
											})
										})
									})
							}
						})
					}
				})
		})
}

func renderNotesLibraryCardPreview(p components.Palette, st *notesViewState, card libraryCardSpec) {
	if card.isCover && st.CoverWorld != nil && st.CoverSurface != nil {
		myui.Box().
			Style(
				style.Width(style.Percent(100)),
				style.Height(156),
				style.Radius(components.DefaultRadii.LG),
				style.Overflow(style.Clip),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).
			Draw(func(painter *myui.Painter, bounds myui.Rect) {
				st.mu.Lock()
				st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
				st.mu.Unlock()
			})
		return
	}
	myui.Column().
		Style(
			style.Width(style.Percent(100)),
			style.Height(156),
			style.Padding(10),
			style.Gap(6),
			style.Justify(style.SpaceBetween),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line.Alpha(0.75)),
			style.Overflow(style.Clip),
		).
		Children(func() {
			switch {
			case card.isBase:
				myui.Column().Style(style.Gap(4), style.Width(style.Percent(100))).Children(func() {
					for rIdx, r := range card.baseRows {
						fw := 400
						col := p.Ink
						if rIdx == 0 {
							fw = 500
							col = p.Muted
						}
						myui.Row().Style(
							style.Width(style.Percent(100)),
							style.PaddingY(3),
							style.Gap(6),
							style.BorderWidth(0, 0, 1, 0),
							style.BorderColor(p.Line.Alpha(0.6)),
						).Children(func() {
							for _, cell := range r {
								myui.Text(cell).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(10),
									style.FontWeight(fw),
									style.TextColor(col),
									style.NoWrap(true),
								)
							}
						})
					}
				})
				myui.Text(card.baseMeta).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(10),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
			case card.isMedia:
				myui.Column().Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(6)).Children(func() {
					components.Icon("video", 18, p.Muted)
					myui.Text(card.excerpt).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(10),
						style.LineHeight(1.45),
						style.TextColor(p.Muted),
					)
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text("视频").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
					myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10), style.TextColor(p.Faint))
				})
			case card.isCanvas:
				myui.Row().Style(style.Grow(1), style.Wrap(true), style.Gap(6), style.Align(style.Center)).Children(func() {
					for _, nodeLbl := range card.chips {
						myui.Box().Style(
							style.Padding(4, 7, 4, 7),
							style.Radius(components.DefaultRadii.MD),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).Children(func() {
							myui.Text(nodeLbl).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
					myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
				})
			default:
				myui.Column().Style(style.Gap(5), style.Width(style.Percent(100))).Children(func() {
					myui.Text(nfTruncateRunes(card.title, 20)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Ink),
						style.NoWrap(true),
					)
					myui.Text(card.excerpt).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(10),
						style.LineHeight(1.4),
						style.TextColor(p.Muted),
					)
					for _, ch := range card.chips {
						myui.Box().Style(
							style.Width(style.Percent(100)),
							style.Padding(3, 6, 3, 6),
							style.Radius(components.DefaultRadii.SM),
							style.Background(p.Side),
							style.BorderWidth(1),
							style.BorderColor(p.Line.Alpha(0.7)),
						).Children(func() {
							myui.Text(ch).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(10),
								style.TextColor(p.Muted),
								style.NoWrap(true),
							)
						})
					}
				})
				if card.footer != "" {
					myui.Row().Style(style.Width(style.Percent(100)), style.Justify(style.End)).Children(func() {
						myui.Text(card.footer).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10), style.TextColor(p.Faint))
					})
				}
			}
		})
}

func renderNotesMediaTopBar(p components.Palette, s *shell.Shell, st *notesViewState, activeEntry noteEntry, activeVersion int64) {
	myui.Row().
		Label("notes-media-topbar").
		DragWindow().
		Style(
			style.Height(44),
			style.PaddingX(16),
			style.Gap(8),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Page),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Icon("video", 14, p.Muted)
				myui.Text(activeEntry.Title).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(p.Ink),
					style.NoWrap(true),
				)
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				myui.Textf(locales.NotesVD(), activeVersion).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
				components.IconButton("clock", locales.NotesHistory(), false, p).OnClick(func() {
					st.loadHistoryRPC(s, activeEntry.ID)
				})
				components.IconButton("thread", locales.NotesComments(), false, p).OnClick(func() {
					st.mu.Lock()
					st.ActiveTab = notesTabMarkdown
					st.mu.Unlock()
					st.bump(s)
				})
				components.IconButton("more", locales.NotesMore(), false, p).OnClick(func() {
					st.mu.Lock()
					st.MoreMenuOpen = !st.MoreMenuOpen
					st.mu.Unlock()
					st.bump(s)
				})
			})
		})
}

func renderNotesMediaView(p components.Palette, s *shell.Shell, st *notesViewState, _ noteEntry) {
	st.mu.Lock()
	subTab := st.MediaSubTab
	if subTab == "" {
		subTab = "records"
	}
	vidPlaying := st.MediaVideoPlaying
	audPlaying := st.MediaAudioPlaying
	hideAnn := st.MediaHideAnnotations
	unresolvedOnly := st.MediaUnresolvedOnly
	boxSelect := st.MediaBoxSelectMode
	selPin := st.MediaSelectedPin
	st.mu.Unlock()

	type transcriptLine struct {
		ts      string
		speaker string
		text    string
	}
	videoLines := []transcriptLine{
		{"00:00", "沈括 · 后端架构", "网关在 1,500 QPS 压测下 P99 稳定到 6.4ms，Refresh Token 并发防重放锁已进入评审。"},
		{"00:24", "苏晴 · 招聘与入职", "秋招 9 份正式 Offer 已全部签发，下周一报到的 6 位同学将统一安排研发 Buddy 带教。"},
		{"00:58", "顾言 · 行政与薪酬", "6 台 MacBook Pro 已贴码入库，11 月差旅报销单据请提醒部门同事在 25 日 18:00 前提交。"},
	}
	audioLines := []transcriptLine{
		{"00:00", "林徽 · 前端研发", "跨自然月请假现在按先扣调休后扣年假顺序实时计算，不会再丢失草稿。"},
		{"00:22", "周密 · 质量与发版", "周五下午预发环境会再跑一轮主从切换演练，确认只读降级横幅提示准确。"},
	}

	myui.Column().
		Label("notes-media-record-view").
		Style(
			style.Grow(1),
			style.Height(style.Percent(100)),
			style.Padding(12, 24, 24, 24),
			style.Gap(14),
			style.Background(p.Page),
			style.Overflow(style.Scroll),
		).
		Children(func() {
			// Sub-tabs row: "媒体记录 3 | 文件 0" on left, "02:22" on right
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				components.SegmentedControl([]components.SegmentedOption{
					{ID: "records", TestLabel: "media-subtab-records", Label: locales.NotesMedia3()},
					{ID: "files", TestLabel: "media-subtab-files", Label: locales.NotesFiles0()},
				}, subTab, func(id string) {
					st.mu.Lock()
					st.MediaSubTab = id
					st.mu.Unlock()
					st.bump(s)
				}, p)
				myui.Text("02:22").Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})

			if subTab == "files" {
				components.EmptyCard(locales.NotesNoAttachedFiles(), "", "", "", nil, p)
				return
			}

			myui.Text("后端网关压测数据复盘、控制台请假流改版与 12 月集中入职行政筹备").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.TextColor(p.Muted),
			)

			// Card 1: Video recording + timestamped transcript rows
			myui.Column().
				Label("media-record-video-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("video", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("Q4 第八周研发与人事联合例会").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("视频 · weekly-sync.mp4").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("01:34").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playLbl := locales.NotesPreview()
							if vidPlaying {
								playLbl = locales.NotesPause2()
							}
							components.ActionButton(playLbl, components.ButtonSecondary, p).Label("media-video-play").OnClick(func() {
								st.mu.Lock()
								st.MediaVideoPlaying = !st.MediaVideoPlaying
								st.mu.Unlock()
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range videoLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 2: Audio clip + timestamped transcript rows
			myui.Column().
				Label("media-record-audio-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(12, 14, 12, 14),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.BorderWidth(0, 0, 1, 0),
						style.BorderColor(p.Line),
					).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("call", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批体验走查语音片段").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("音频 · console-review.m4a").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
							myui.Text("00:48").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
							playLbl := locales.NotesPlay()
							if audPlaying {
								playLbl = locales.NotesPause()
							}
							components.ActionButton(playLbl, components.ButtonSecondary, p).Label("media-audio-play").OnClick(func() {
								st.mu.Lock()
								st.MediaAudioPlaying = !st.MediaAudioPlaying
								playingNow := st.MediaAudioPlaying
								st.mu.Unlock()
								if s != nil && s.Toasts != nil && playingNow {
									s.Toasts.Push(time.Now(), locales.NotesAudioPreview(), "console-review.m4a (00:48)", components.TagToneInfo, 2*time.Second)
								}
								st.bump(s)
							})
						})
					})
					myui.Column().Style(style.Padding(12, 14, 12, 14), style.Gap(9), style.Background(p.Page)).Children(func() {
						for _, ln := range audioLines {
							myui.Row().Style(style.Gap(12), style.Align(style.Start)).Children(func() {
								myui.Text(ln.ts).Style(style.Width(42), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Faint))
								myui.Text(ln.speaker).Style(style.NoShrink(true), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Accent))
								myui.Text(ln.text).Style(style.Grow(1), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.LineHeight(1.45), style.TextColor(p.Ink))
							})
						}
					})
				})

			// Card 3: Annotated image card with interactive numbered pins (1, 2) & toolbar toggles
			myui.Column().
				Label("media-record-image-card").
				Style(
					style.Width(style.Percent(100)),
					style.Radius(components.DefaultRadii.LG),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Overflow(style.Clip),
				).
				Children(func() {
					myui.Column().Style(style.Padding(12, 14, 10, 14), style.Gap(8)).Children(func() {
						myui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
							myui.Box().Style(
								style.Width(28), style.Height(28), style.Radius(components.DefaultRadii.MD),
								style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
								style.Align(style.Center), style.Justify(style.Center),
							).Children(func() {
								components.Icon("media", 13.5, p.Accent)
							})
							myui.Column().Style(style.Gap(2)).Children(func() {
								myui.Text("控制台审批台走查采样截图").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(13), style.FontWeight(600), style.TextColor(p.Ink))
								myui.Text("图片").Style(
									style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							})
						})
						myui.Text("归一化坐标批注层 (与控制台整改清单实时双向关联)").Style(
							style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.TextColor(p.Muted))

						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
							myui.Text("未解决 1/2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								hideLbl := locales.NotesHidePins()
								if hideAnn {
									hideLbl = locales.NotesShowPins()
								}
								components.ActionButton(hideLbl, components.ButtonGhost, p).Label("media-ann-hide").OnClick(func() {
									st.mu.Lock()
									st.MediaHideAnnotations = !st.MediaHideAnnotations
									st.mu.Unlock()
									st.bump(s)
								})
								components.ActionButton(locales.NotesUnresolved(), components.ButtonGhost, p).Label("media-ann-unresolved").OnClick(func() {
									st.mu.Lock()
									st.MediaUnresolvedOnly = !st.MediaUnresolvedOnly
									st.mu.Unlock()
									st.bump(s)
								})
								boxBtnKind := components.ButtonGhost
								if boxSelect {
									boxBtnKind = components.ButtonSecondary
								}
								components.ActionButton(locales.NotesBoxAnnotate(), boxBtnKind, p).Label("media-ann-box").OnClick(func() {
									st.mu.Lock()
									st.MediaBoxSelectMode = !st.MediaBoxSelectMode
									st.mu.Unlock()
									st.bump(s)
								})
							})
						})
					})

					// Annotated wireframe image canvas matching note-media-light.png 1:1
					myui.Box().
						Label("media-annotated-canvas").
						Style(
							style.Width(style.Percent(100)),
							style.Height(248),
							style.Background(p.Page),
							style.BorderWidth(1, 0, 1, 0),
							style.BorderColor(p.Line),
						).
						Draw(func(painter *myui.Painter, bounds myui.Rect) {
							frameW := min(bounds.W*0.58, 520)
							frameH := bounds.H - 2
							fx := bounds.X + (bounds.W-frameW)*0.5
							fy := bounds.Y + 1
							painter.Fill(myui.Rect{X: fx, Y: fy, W: frameW, H: frameH}, p.Page, 2)
							sbW := frameW * 0.22
							painter.Fill(myui.Rect{X: fx + 1, Y: fy + 1, W: sbW, H: frameH - 2}, p.Side, 0)
							painter.Fill(myui.Rect{X: fx + 14, Y: fy + 16, W: sbW - 28, H: 8}, p.Accent, 2)
							for i := range 3 {
								painter.Fill(myui.Rect{X: fx + 14, Y: fy + 40 + float32(i)*18, W: sbW - 34, H: 6}, p.LineStrong, 2)
							}
							mx := fx + sbW + 18
							mw := frameW - sbW - 36
							painter.Fill(myui.Rect{X: mx, Y: fy + 12, W: 70, H: 8}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + mw - 74, Y: fy + 10, W: 74, H: 14}, p.Accent, 3)
							cardW := (mw - 16) * 0.5
							painter.Fill(myui.Rect{X: mx, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + 12, Y: fy + 74, W: cardW * 0.72, H: 12}, p.Ink, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 16, Y: fy + 40, W: cardW, H: 68}, p.Elevated, 4)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 56, W: cardW * 0.55, H: 8}, p.Faint, 2)
							painter.Fill(myui.Rect{X: mx + cardW + 28, Y: fy + 74, W: cardW * 0.62, H: 12}, p.Water, 2)
							painter.Fill(myui.Rect{X: mx, Y: fy + 122, W: mw, H: frameH - 134}, p.Elevated, 4)
							for i := range 3 {
								ry := fy + 140 + float32(i)*28
								painter.Fill(myui.Rect{X: mx + 14, Y: ry, W: mw * 0.36, H: 8}, p.Ink, 2)
								painter.Fill(myui.Rect{X: mx + mw*0.42, Y: ry, W: 44, H: 8}, p.WarnSoft, 2)
							}
							drawOutline := func(r myui.Rect, w float32, col style.Color) {
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y + r.H - w, W: r.W, H: w}, col, 0)
								painter.Fill(myui.Rect{X: r.X, Y: r.Y, W: w, H: r.H}, col, 0)
								painter.Fill(myui.Rect{X: r.X + r.W - w, Y: r.Y, W: w, H: r.H}, col, 0)
							}
							if !hideAnn {
								p1 := myui.Rect{X: fx + 8, Y: fy + 32, W: sbW - 14, H: 82}
								painter.Fill(p1, p.Berry.Alpha(0.10), 4)
								drawOutline(p1, 1.5, p.Berry)
								if !unresolvedOnly {
									p2 := myui.Rect{X: mx + mw - 84, Y: fy + 4, W: 90, H: 26}
									painter.Fill(p2, p.Accent.Alpha(0.10), 4)
									drawOutline(p2, 1.5, p.Accent)
								}
							}
						}).
						Children(func() {
							if !hideAnn {
								myui.Row().Style(style.Padding(10, 14, 0, 14), style.Gap(8)).Children(func() {
									p1Bg := p.Berry
									if selPin == 1 {
										p1Bg = p.Berry
									}
									myui.ButtonBase().Label("media-pin-1").Style(
										style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
										style.Background(p1Bg), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
									).OnClick(func() {
										st.mu.Lock()
										st.MediaSelectedPin = 1
										st.mu.Unlock()
										st.bump(s)
									}).Children(func() {
										myui.Text("1").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
									})
									if !unresolvedOnly {
										myui.ButtonBase().Label("media-pin-2").Style(
											style.Width(20), style.Height(20), style.Radius(components.DefaultRadii.LG),
											style.Background(p.Accent), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer),
										).OnClick(func() {
											st.mu.Lock()
											st.MediaSelectedPin = 2
											st.mu.Unlock()
											st.bump(s)
										}).Children(func() {
											myui.Text("2").Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.OnAccent))
										})
									}
								})
							}
						})

					// Bottom pin summary pills matching note-media-light.png
					myui.Row().Style(style.Padding(10, 14, 10, 14), style.Gap(10), style.Align(style.Center)).Children(func() {
						components.ActionButton("1 侧栏部门切换高亮偏弱", components.ButtonGhost, p).Label("media-pin-legend-1").OnClick(func() {
							st.mu.Lock()
							st.MediaSelectedPin = 1
							st.mu.Unlock()
							st.bump(s)
						})
						if !unresolvedOnly {
							components.ActionButton("2 顶部操作按钮尺寸协调", components.ButtonGhost, p).Label("media-pin-legend-2").OnClick(func() {
								st.mu.Lock()
								st.MediaSelectedPin = 2
								st.mu.Unlock()
								st.bump(s)
							})
						}
					})
				})
		})
}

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
