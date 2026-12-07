package views

import (
	"fmt"
	"maps"
	"strings"
	"sync"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/desktop/shell"
	"vibevalley.dev/vibevalley/internal/note"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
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

// nfPalette resolves Papertrails Warm Light (and Warm Dark) surface tokens shared by
// Notes, Base, Whiteboard, Media, Farm, Settings, and DevTools views.
type nfPalette struct {
	canvasBg     style.Color
	warmPageBg   style.Color
	sidebarBg    style.Color
	wellBg       style.Color
	tocBg        style.Color
	trackBg      style.Color
	activeRow    style.Color
	hoverRow     style.Color
	border       style.Color
	borderStrong style.Color
	ink          style.Color
	muted        style.Color
	faint        style.Color
	accent       style.Color
	accentHover  style.Color
	onAccent     style.Color
	sugBg        style.Color
	sugBorder    style.Color
	sugInk       style.Color
	calloutBg    style.Color
	calloutEdge  style.Color
	calloutInk   style.Color
	chipBg       style.Color
	chipBorder   style.Color
	quoteBar     style.Color
	cardShadow   style.BoxShadow
}

func nfColors(p components.Palette) nfPalette {
	return nfPalette{
		canvasBg:     p.Page,
		warmPageBg:   p.Page,
		sidebarBg:    p.Side,
		wellBg:       p.Side,
		tocBg:        p.Side,
		trackBg:      p.Side,
		activeRow:    p.Selected,
		hoverRow:     p.Hover,
		border:       p.Line,
		borderStrong: p.LineStrong,
		ink:          p.Ink,
		muted:        p.Muted,
		faint:        p.Faint,
		accent:       p.Accent,
		accentHover:  p.AccentHover,
		onAccent:     p.OnAccent,
		sugBg:        p.WarnSoft,
		sugBorder:    p.Line,
		sugInk:       p.WarnInk,
		calloutBg:    p.Wheat.Alpha(0.08),
		calloutEdge:  p.Wheat,
		calloutInk:   p.WarnInk,
		chipBg:       p.Side,
		chipBorder:   p.Line,
		quoteBar:     p.Accent,
		cardShadow:   style.BoxShadow{X: 0, Y: 1, Blur: 2, Color: p.Raise},
	}
}

func nfIsEn(s *shell.Shell) bool {
	return s != nil && s.Locale == protocol.LocaleEn
}

func nfTr(s *shell.Shell, zh, en string) string {
	if nfIsEn(s) {
		return en
	}
	return zh
}

// nfSegOption describes one item inside a Papertrails warm segmented control.
type nfSegOption struct {
	ID    string
	Label string // accessibility / test click label (falls back to Text)
	Text  string
}

func nfSegmentedControl(c nfPalette, activeID string, opts []nfSegOption, onSelect func(id string)) {
	myui.Row().
		Style(
			style.Padding(2),
			style.Gap(2),
			style.Align(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(c.trackBg),
			style.BorderWidth(1),
			style.BorderColor(c.border),
			style.NoShrink(true),
		).
		Children(func() {
			for _, opt := range opts {
				cur := opt
				active := cur.ID == activeID
				lbl := cur.Label
				if lbl == "" {
					lbl = cur.Text
				}
				attrs := []style.Attr{
					style.Direction(style.Horizontal),
					style.Height(24),
					style.PaddingX(10),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(components.DefaultRadii.SM),
					style.Cursor(style.CursorPointer),
					style.NoShrink(true),
				}
				fg := c.muted
				if active {
					attrs = append(attrs,
						style.Background(c.canvasBg),
						style.BorderWidth(1),
						style.BorderColor(c.border),
						style.Shadow(c.cardShadow),
					)
					fg = c.ink
				} else {
					attrs = append(attrs, style.Hover(style.Background(c.hoverRow)))
				}
				myui.ButtonBase().
					Label(lbl).
					Style(attrs...).
					OnClick(func() {
						if onSelect != nil {
							onSelect(cur.ID)
						}
					}).
					Children(func() {
						myui.Text(cur.Text).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(12),
							style.FontWeight(500),
							style.TextColor(fg),
							style.NoWrap(true),
						)
					})
			}
		})
}

func nfOliveButton(c nfPalette, text, label, iconName string, onClick func()) {
	if label == "" {
		label = text
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(10),
			style.Gap(4),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(components.DefaultRadii.MD),
			style.Background(c.accent),
			style.Cursor(style.CursorPointer),
			style.NoShrink(true),
			style.Hover(style.Background(c.accentHover)),
		).
		OnClick(onClick).
		Children(func() {
			if iconName != "" {
				components.Icon(iconName, 13, c.onAccent)
			}
			myui.Text(text).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(c.onAccent),
				style.NoWrap(true),
			)
		})
}

func nfCleanSearchInput(c nfPalette, value *myui.Signal[string], placeholder string, width float32) {
	attrs := []style.Attr{
		style.Height(30),
		style.PaddingX(9),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(7),
		style.Background(c.canvasBg),
		style.BorderWidth(1),
		style.BorderColor(c.border),
	}
	if width > 0 {
		attrs = append(attrs, style.Width(width), style.NoShrink(true))
	} else {
		attrs = append(attrs, style.Width(style.Percent(100)))
	}
	myui.Row().Style(attrs...).Children(func() {
		components.Icon("search", 13, c.faint)
		inp := myui.TextInput(value)
		inp.Style(
			style.Grow(1),
			style.Height(24),
			style.PaddingX(0),
			style.Background(style.Transparent),
			style.BorderWidth(0),
			style.TextColor(c.ink),
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(12),
		)
		if placeholder != "" {
			inp.Placeholder(placeholder)
		}
	})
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

// notesViewState holds per-Workbench Notes state privately so registry.go stays untouched.
type notesViewState struct {
	mu  sync.Mutex
	rev *myui.Signal[uint64]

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
	BaseDocs       map[string]*note.BaseDocument
	BaseViewKind   protocol.BaseViewKind
	BaseSelectedID *myui.Signal[string]

	// Embedded whiteboard state (notes_whiteboard.go)
	WBCtrl         *wb.WhiteboardController
	WBCamera       surfaces.CameraState
	WBGuidance     wb.CanvasGuidance
	WBFollowActive bool

	// Inline Chart & Dolly preview specs
	ChartSpec     chart.ChartSpec
	DollySpec     dolly.DollySceneSpec
	DollyTimeSecs float64
	DollyPlaying  bool
}

var (
	notesStateMu sync.Mutex
	notesStates  = make(map[*Workbench]*notesViewState)
)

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
		rev: myui.NewSignal(uint64(0)),
		Entries: []noteEntry{
			{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Icon: "notes", Favorite: true, Default: notesTabEditor},
			{ID: "note-oauth", ParentID: "note-arch", Title: "OAuth2 令牌轮换与接口限流设计规范", NoteType: protocol.NoteTypeDoc, Icon: "notes", Favorite: true, Default: notesTabEditor},
			{ID: "note-onboard", ParentID: "note-arch", Title: "12 月新员工首周入职与开发环境指引", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-expense", ParentID: "note-arch", Title: "月度差旅报销、考勤折算与补贴细则", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-review", Title: "控制台审批台视觉标注评审", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor},
			{ID: "note-tracker", Title: "Q4 研发交付与人事行政重点台账", NoteType: protocol.NoteTypeBase, Icon: "catalog", Favorite: true, Default: notesTabBase},
			{ID: "note-recruit-base", Title: "2026 秋招候选人面试与 Offer 进度", NoteType: protocol.NoteTypeBase, Icon: "catalog", Default: notesTabBase},
			{ID: "note-accept", Title: "控制台审批台走查清单 Base", NoteType: protocol.NoteTypeBase, Icon: "catalog", Favorite: true, Default: notesTabBase},
			{ID: "note-canvas", Title: "网关高并发鉴权与主从容灾架构", NoteType: protocol.NoteTypeCanvas, Icon: "idea", Default: notesTabWhiteboard},
			{ID: "note-onboard-canvas", Title: "2026 秋招审批与 12 月新员工入职流", NoteType: protocol.NoteTypeCanvas, Icon: "idea", Default: notesTabWhiteboard},
			{ID: "note-weekly-rec", Title: "跨部门周会实录：网关压测复盘", NoteType: protocol.NoteTypeDoc, Icon: "video", Default: notesTabEditor},
			{ID: "note-metrics", Title: "2026 年度 360 绩效互评与效能图表", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabChart},
			{ID: "note-motion", Title: "本周版本封板与行政采购周会纪要", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabDolly},
		},
		SelectedNoteID: myui.NewSignal("note-arch"),
		SearchQuery:    myui.NewSignal(""),
		TreeCollapsed:  make(map[string]bool),
		ActiveTab:      notesTabEditor,
		ActiveOutline:  "sec-overview",
		TocExpanded:    false,
		ToggleExpanded: false,
		CoverWorld:     newNotesCoverWorld(),
		CoverSurface:   pixel.NewCanvasSurface(),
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
		LastAgentOrig:  "agent:turn-42",
		LogicalClock:   1700000003000,
		BaseDocs:       defaultBaseDocuments(),
		BaseViewKind:   protocol.BaseViewKindTable,
		BaseSelectedID: myui.NewSignal(""),
		WBCtrl:         newDefaultWhiteboardController(),
		WBCamera:       surfaces.DefaultCameraState(),
		ChartSpec:      defaultNotesChartSpec(),
		DollySpec:      defaultNotesDollySpec(),
		DollyTimeSecs:  0.65,
	}
	st.syncEditorFromCRDTLocked()
	return st
}

func (st *notesViewState) bump(s *shell.Shell) {
	if st.rev != nil {
		st.rev.Set(st.rev.Get() + 1)
	}
	if s != nil {
		s.Bump()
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

// renderNotesView renders the 3-column Papertrails /notes workbench matching docs/images/native-notes.png.
func renderNotesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	c := nfColors(p)
	st := notesStateFor(w)
	_ = st.rev.Get()

	st.mu.Lock()
	activeEntry := st.selectedEntryLocked()
	activeTab := st.ActiveTab
	favOnly := st.FavoritesOnly
	searchOpen := st.SearchOpen
	entries := append([]noteEntry(nil), st.Entries...)
	collapsed := make(map[string]bool, len(st.TreeCollapsed))
	maps.Copy(collapsed, st.TreeCollapsed)
	suggestions := append([]noteSuggestionItem(nil), st.Suggestions...)
	tasks := append([]noteTaskItem(nil), st.Tasks...)
	activeOutline := st.ActiveOutline
	tocExpanded := st.TocExpanded
	toggleExpanded := st.ToggleExpanded
	b0Text, _ := st.CRDT.TextGet("b0")
	b1Text, _ := st.CRDT.TextGet("b1")
	b2Text, _ := st.CRDT.TextGet("b2")
	mdSource := st.currentMarkdownLocked()
	chartSpec := st.ChartSpec
	dollySpec := st.DollySpec
	dollyTime := st.DollyTimeSecs
	dollyPlaying := st.DollyPlaying
	st.mu.Unlock()

	var pendingSugs []noteSuggestionItem
	for _, sug := range suggestions {
		if sug.Status == "pending" {
			pendingSugs = append(pendingSugs, sug)
		}
	}

	myui.Row().
		Label("notes-workbench").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.canvasBg)).
		Children(func() {
			// Column 1: Left 236px warm Papertrails sidebar (#F7F5EF, 1px #E6E3DA right border)
			renderNotesSidebar(p, c, s, st, entries, activeEntry.ID, favOnly, searchOpen, collapsed)

			// Columns 2 + 3: Top 48px document bar + suggestion banner + main canvas & right 190px outline
			myui.Column().
				Label("notes-main-pane").
				Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.canvasBg)).
				Children(func() {
					// Single 44px top document bar matching note-doc-light.png (no extra mode switcher bar)
					renderNotesTopBar(p, c, s, st, activeEntry, activeTab, len(pendingSugs))

					// Content body
					switch activeTab {
					case notesTabEditor:
						renderNotesDocWithOutline(p, c, s, st, activeEntry, b0Text, b1Text, b2Text, tasks, activeOutline, tocExpanded, toggleExpanded, pendingSugs)
					case notesTabMarkdown:
						renderNotesMarkdownPane(p, c, s, mdSource)
					case notesTabBase:
						myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(16), style.Background(c.warmPageBg)).Children(func() {
							renderNotesBaseView(p, s, st, activeEntry.ID)
						})
					case notesTabWhiteboard:
						myui.Column().Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.warmPageBg)).Children(func() {
							renderNotesWhiteboardView(p, s, st)
						})
					case notesTabChart:
						renderNotesChartPane(p, c, s, chartSpec)
					case notesTabDolly:
						renderNotesDollyPane(p, c, s, st, dollySpec, dollyTime, dollyPlaying)
					default:
						renderNotesDocWithOutline(p, c, s, st, activeEntry, b0Text, b1Text, b2Text, tasks, activeOutline, tocExpanded, toggleExpanded, pendingSugs)
					}
				})
		})
}

func renderNotesSidebar(
	p components.Palette,
	c nfPalette,
	s *shell.Shell,
	st *notesViewState,
	entries []noteEntry,
	selectedID string,
	favOnly bool,
	searchOpen bool,
	collapsed map[string]bool,
) {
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
			style.Background(c.sidebarBg),
			style.BorderWidth(0, 1, 0, 0),
			style.BorderColor(c.border),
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
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.Icon("sidebar", 15, c.muted)
						myui.Text(nfTr(s, "笔记", "Notes")).Style(
							style.Font(components.DefaultTypography.Sans),
							style.FontSize(13),
							style.FontWeight(600),
							style.TextColor(c.ink),
							style.NoWrap(true),
						)
					})
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						components.IconButton("search", nfTr(s, "搜索笔记", "Search notes"), searchOpen, p).
							OnClick(func() {
								st.mu.Lock()
								st.SearchOpen = !st.SearchOpen
								st.mu.Unlock()
								st.bump(s)
							})
						nfOliveButton(c, nfTr(s, "+ 新建", "+ New"), "notes-new-note", "", func() {
							st.mu.Lock()
							entry := st.createNoteLocked("", protocol.NoteTypeDoc)
							st.mu.Unlock()
							st.SelectedNoteID.Set(entry.ID)
							st.bump(s)
						})
					})
				})

			// "全部最近 13" row
			myui.Box().
				Style(
					style.PaddingX(8),
					style.PaddingY(7),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					rowBg := style.Transparent
					if favOnly {
						rowBg = c.activeRow
					}
					myui.ButtonBase().
						Label("notes-filter-favorites").
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(30),
							style.PaddingX(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.SpaceBetween),
							style.Radius(6),
							style.Background(rowBg),
							style.Hover(style.Background(c.hoverRow)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.mu.Lock()
							st.FavoritesOnly = !st.FavoritesOnly
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
								components.Icon("catalog", 13.5, c.muted)
								lbl := nfTr(s, "全部最近", "All Recent")
								if favOnly {
									lbl = nfTr(s, "已星标", "Starred")
								}
								myui.Text(lbl).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12.5),
									style.FontWeight(500),
									style.TextColor(c.ink),
									style.NoWrap(true),
								)
							})
						})
				})

			// Inline search bar when opened
			if searchOpen || q != "" {
				myui.Box().Style(style.PaddingX(10), style.PaddingTop(8), style.NoShrink(true)).Children(func() {
					nfCleanSearchInput(c, st.SearchQuery, nfTr(s, "筛选页面...", "Filter notes..."), 0)
				})
			}

			// Collapsible 页面树 section header
			myui.Row().
				Style(
					style.Height(32),
					style.PaddingX(12),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.NoShrink(true),
				).
				Children(func() {
					myui.Text(nfTr(s, "页面树", "Page Tree")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11.5),
						style.FontWeight(500),
						style.TextColor(c.faint),
						style.NoWrap(true),
					)
					components.IconButton("add", nfTr(s, "新建页面", "New page"), false, p).
						OnClick(func() {
							st.mu.Lock()
							entry := st.createNoteLocked("", protocol.NoteTypeDoc)
							st.mu.Unlock()
							st.SelectedNoteID.Set(entry.ID)
							st.bump(s)
						})
				})

			// Scrollable tree rows
			myui.Column().
				Style(style.Grow(1), style.Overflow(style.Scroll), style.PaddingX(8), style.Gap(2)).
				Children(func() {
					for _, root := range roots {
						r := root
						kids := childrenByParent[r.ID]
						renderNoteTreeRow(c, s, st, r, 0, len(kids) > 0, !collapsed[r.ID], r.ID == selectedID)
						if len(kids) > 0 && !collapsed[r.ID] {
							for _, kid := range kids {
								k := kid
								renderNoteTreeRow(c, s, st, k, 1, false, false, k.ID == selectedID)
							}
						}
					}
				})

			// Bottom pinned 模板中心 row
			myui.Box().
				Style(
					style.PaddingX(8),
					style.PaddingY(7),
					style.BorderWidth(1, 0, 0, 0),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).
				Children(func() {
					myui.ButtonBase().
						Label("notes-template-center").
						Style(
							style.Direction(style.Horizontal),
							style.Width(style.Percent(100)),
							style.Height(30),
							style.PaddingX(8),
							style.Gap(8),
							style.Align(style.Center),
							style.Justify(style.Start),
							style.Radius(6),
							style.Hover(style.Background(c.hoverRow)),
							style.Cursor(style.CursorPointer),
						).
						OnClick(func() {
							st.mu.Lock()
							st.LastStatusMsg = "模板中心已就绪"
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							components.Icon("notes", 13.5, c.muted)
							myui.Text(nfTr(s, "模板中心", "Templates")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12.5),
								style.FontWeight(500),
								style.TextColor(c.ink),
								style.NoWrap(true),
							)
						})
				})
		})
}

func renderNoteTreeRow(
	c nfPalette,
	s *shell.Shell,
	st *notesViewState,
	entry noteEntry,
	depth int,
	hasKids bool,
	expanded bool,
	active bool,
) {
	padLeft := float32(8 + depth*12)
	bg := style.Transparent
	fg := c.muted
	if active {
		bg = c.activeRow
		fg = c.ink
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
			style.Hover(style.Background(c.hoverRow)),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			st.SelectedNoteID.Set(entry.ID)
			st.mu.Lock()
			st.ActiveTab = entry.Default
			st.LastStatusMsg = "已打开 " + entry.Title
			st.mu.Unlock()
			st.bump(s)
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
							style.TextColor(c.faint),
						)
					})
			}
		})
}

func renderNotesTopBar(
	p components.Palette,
	c nfPalette,
	s *shell.Shell,
	st *notesViewState,
	activeEntry noteEntry,
	activeTab notesTab,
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
			style.Background(c.canvasBg),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(c.border),
			style.NoShrink(true),
		).
		Children(func() {
			// Left: document title + subtle 建议模式 chip (matching note-doc-light.png 1:1)
			myui.Row().Style(style.Grow(1), style.Gap(8), style.Align(style.Center), style.Overflow(style.Clip)).Children(func() {
				myui.Text(nfTruncateRunes(activeEntry.Title, 28)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(500),
					style.TextColor(c.ink),
					style.NoWrap(true),
				)
				myui.Row().Style(
					style.Height(22),
					style.PaddingX(7),
					style.Gap(4),
					style.Align(style.Center),
					style.Radius(components.DefaultRadii.SM),
					style.Background(c.sidebarBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
					style.NoShrink(true),
				).Children(func() {
					components.Icon("diff", 11, c.muted)
					myui.Text(nfTr(s, "建议模式", "Suggesting")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(400),
						style.TextColor(c.muted),
						style.NoWrap(true),
					)
				})
			})

			// Right: 第 1 稿 + 建议 (1) pill + quiet action icons (matching note-doc-light.png 1:1)
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				if activeTab != notesTabEditor {
					nfSegmentedControl(c, string(activeTab), []nfSegOption{
						{ID: string(notesTabEditor), Label: "notes-tab-editor", Text: nfTr(s, "文档", "Doc")},
						{ID: string(notesTabBase), Label: "notes-tab-base", Text: "Base"},
						{ID: string(notesTabWhiteboard), Label: "notes-tab-whiteboard", Text: nfTr(s, "白板", "Canvas")},
						{ID: string(notesTabChart), Label: "notes-tab-chart", Text: nfTr(s, "图表", "Chart")},
						{ID: string(notesTabMarkdown), Label: "notes-tab-markdown", Text: "MD"},
						{ID: string(notesTabDolly), Label: "notes-tab-dolly", Text: "Dolly"},
					}, func(id string) {
						st.mu.Lock()
						st.ActiveTab = notesTab(id)
						st.mu.Unlock()
						st.bump(s)
					})
				}

				myui.Text(nfTr(s, "第 1 稿", "v1")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11.5),
					style.FontWeight(400),
					style.TextColor(c.faint),
					style.NoWrap(true),
				)

				if pendingCount > 0 {
					myui.Row().
						Label("notes-suggestion-pill").
						Style(
							style.Height(26),
							style.PaddingX(9),
							style.Gap(5),
							style.Align(style.Center),
							style.Radius(components.DefaultRadii.MD),
							style.Background(c.sugBg),
							style.BorderWidth(1),
							style.BorderColor(c.calloutEdge.Alpha(0.45)),
							style.NoShrink(true),
						).
						Children(func() {
							components.Icon("edit", 11.5, c.sugInk)
							myui.Text(fmt.Sprintf("%s (%d)", nfTr(s, "建议", "Suggestions"), pendingCount)).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11.5),
								style.FontWeight(500),
								style.TextColor(c.sugInk),
								style.NoWrap(true),
							)
						})
				}

				components.IconButton("clock", nfTr(s, "版本历史 / 撤销 AI 修改", "History / Undo AI Origin"), false, p).
					Label("notes-undo-origin").
					OnClick(func() {
						st.mu.Lock()
						st.undoLastAgentOriginLocked()
						st.mu.Unlock()
						st.bump(s)
					})
				components.IconButton("thread", nfTr(s, "Markdown / 评论", "Markdown / Comments"), false, p).
					Label("notes-tab-markdown").
					OnClick(func() {
						st.mu.Lock()
						st.ActiveTab = notesTabMarkdown
						st.mu.Unlock()
						st.bump(s)
					})
				components.IconButton("more", nfTr(s, "图表 / 更多", "Chart / More"), false, p).
					Label("notes-tab-chart").
					OnClick(func() {
						st.mu.Lock()
						st.ActiveTab = notesTabChart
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
	_ components.Palette,
	c nfPalette,
	s *shell.Shell,
	st *notesViewState,
	sug noteSuggestionItem,
) {
	// Quiet floating suggestion review card at bottom of doc matching note-doc-light.png 1:1.
	myui.Column().
		Label("note-suggestion-"+sug.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(12, 16, 12, 16),
			style.Gap(6),
			style.Radius(components.DefaultRadii.XL),
			style.Background(c.canvasBg),
			style.BorderWidth(1),
			style.BorderColor(c.border),
			style.Shadow(style.BoxShadow{X: 0, Y: 4, Blur: 16, Color: style.RGBA(0x1C, 0x19, 0x17, 0.08)}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					components.Icon("diff", 13, c.muted)
					myui.Text(nfTr(s, "你的建议", "Your suggestion")).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(c.ink),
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
							style.Hover(style.Background(c.hoverRow)),
						).
						OnClick(func() {
							st.mu.Lock()
							st.applySuggestionLocked(sug.ID, false)
							st.mu.Unlock()
							st.bump(s)
						}).
						Children(func() {
							myui.Text(nfTr(s, "撤回", "Withdraw")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(12),
								style.FontWeight(400),
								style.TextColor(c.muted),
								style.NoWrap(true),
							)
						})
					nfOliveButton(c, nfTr(s, "接受 ⌥↵", "Accept ⌥↵"), "suggestion-accept-"+sug.ID, "", func() {
						st.mu.Lock()
						st.applySuggestionLocked(sug.ID, true)
						st.mu.Unlock()
						st.bump(s)
					})
				})
			})
			myui.Text(nfTr(s, "仅格式或空白变化", sug.Summary)).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(400),
				style.TextColor(c.muted),
			)
		})
}

func renderNotesDocWithOutline(
	p components.Palette,
	c nfPalette,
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

	myui.Box().
		Label("notes-editor-pane").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(c.canvasBg)).
		Children(func() {
			// Center scrollable document body symmetrically centered inside workspace (x=542..1210, w=668, y=84 cover)
			myui.Column().
				Style(
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Overflow(style.Scroll),
					style.Align(style.Center),
					style.Padding(40, 44, 110, 44),
				).
				Children(func() {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.MaxWidth(668), style.Gap(15)).
						Children(func() {
							// Rounded panoramic document cover banner (668x160) matching note-doc-light.png 1:1
							if st.CoverWorld != nil && st.CoverSurface != nil {
								myui.Box().
									Label("notes-doc-cover").
									Style(
										style.Width(style.Percent(100)),
										style.Height(160),
										style.MarginBottom(10),
										style.Radius(components.DefaultRadii.XL),
										style.Overflow(style.Clip),
										style.NoShrink(true),
									).
									Draw(func(painter *myui.Painter, bounds myui.Rect) {
										st.mu.Lock()
										st.CoverSurface.Draw(painter, bounds, st.CoverWorld)
										st.mu.Unlock()
									})
							}

							// Document Title (TSX BlockDocHeader.tsx:72: text-3xl = 30px font-bold leading-tight)
							myui.Text(docTitle).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(30),
								style.FontWeight(700),
								style.LineHeight(1.2),
								style.TextColor(c.ink),
							)

							// Quiet subtitle matching note-doc-light.png (13px regular muted)
							myui.Text("研发与人事协同总纲：网关高可用改造与 Q4 入职规范").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(13),
								style.FontWeight(400),
								style.TextColor(c.muted),
							)

							// Collapsible TOC (collapsed left-aligned `› 目录` by default matching note-doc-light.png)
							tocAttrs := []style.Attr{
								style.Align(style.Start),
								style.PaddingY(4),
								style.Gap(4),
							}
							if tocExpanded {
								tocAttrs = append(tocAttrs, style.PaddingLeft(12), style.BorderWidth(0, 0, 0, 2), style.BorderColor(c.border))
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
											myui.Text(tocChev+" "+nfTr(s, "目录", "Table of Contents")).Style(
												style.Font(components.DefaultTypography.Sans),
												style.FontSize(12),
												style.FontWeight(400),
												style.TextColor(c.faint),
											)
										})
									if tocExpanded {
										for _, item := range outline {
											cur := item
											wgt := 400
											col := c.muted
											if cur.Level == 0 {
												wgt = 500
												col = c.ink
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
								myui.Text(leadPara).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(13),
									style.FontWeight(400),
									style.LineHeight(1.54),
									style.TextColor(c.ink),
								)
								myui.Row().
									Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).
									Children(func() {
										myui.Text("核心鉴权方案见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(c.ink),
										)
										renderInlineDocChip(c, "notes", "OAuth2 令牌轮换与接口限流设计规范")
										myui.Text("，重点研发追踪见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(c.ink),
										)
										renderInlineIssueChip(c, p.Wheat, "#5")
										myui.Text("，入职协同单见").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(400),
											style.TextColor(c.ink),
										)
										renderInlineIssueChip(c, p.Water, "#14")
									})
							})

							// Callout (TSX StructuredBlocks.tsx:132-196: rounded-sm, 3px left bar, faint wheat@8% tint, NO full border!)
							myui.Column().
								Label("notes-callout-card").
								Style(
									style.Padding(8, 12, 8, 9),
									style.Gap(5),
									style.Radius(components.DefaultRadii.SM),
									style.Background(c.calloutBg),
									style.BorderWidth(0, 0, 0, 3),
									style.BorderColor(c.calloutEdge),
								).
								Children(func() {
									myui.Row().Style(style.Gap(7), style.Align(style.Center)).Children(func() {
										components.Icon("warn", 14, c.calloutInk)
										myui.Text("本周封板与财务截单提醒").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(600),
											style.TextColor(c.ink),
										)
									})
									myui.Text(calloutBody).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(400),
										style.LineHeight(1.54),
										style.TextColor(c.ink),
									)
								})

							// Section H2 heading (TSX blockEditorShared.ts: text-xl = 20px font-semibold 600, NOT 700!)
							myui.Text("工程指标基线与人事服务 SLA").Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(20),
								style.FontWeight(600),
								style.LineHeight(1.4),
								style.TextColor(c.ink),
							)

							// Blockquote (TSX ListQuoteBlocks.tsx:73-108: 2px left accent bar, 13px italic muted)
							myui.Column().
								Style(
									style.PaddingLeft(12),
									style.PaddingY(4),
									style.Gap(4),
									style.BorderWidth(0, 0, 0, 2),
									style.BorderColor(c.quoteBar),
								).
								Children(func() {
									myui.Text("让系统可观测、让流程少卡点——研发网关稳在毫秒级，新人第一天下午就能把代码跑起来。").Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(13),
										style.FontWeight(400),
										style.Italic(true),
										style.LineHeight(1.6),
										style.TextColor(c.muted),
									)
									myui.Text("Q4 工程效率与 People Ops 联合复盘").Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(12),
										style.FontWeight(400),
										style.TextColor(c.muted),
									)
								})

							// Olive-green task checkboxes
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
											st.mu.Lock()
											for idx := range st.Tasks {
												if st.Tasks[idx].ID == cur.ID {
													st.Tasks[idx].Checked = !st.Tasks[idx].Checked
													break
												}
											}
											st.mu.Unlock()
											st.bump(s)
										}).
										Children(func() {
											if cur.Checked {
												myui.Box().
													Style(
														style.Width(16),
														style.Height(16),
														style.Radius(4),
														style.Background(c.accent),
														style.Align(style.Center),
														style.Justify(style.Center),
														style.NoShrink(true),
													).
													Children(func() {
														components.Icon("check", 11, c.onAccent)
													})
												myui.Text(cur.Text).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.TextColor(c.faint),
												)
											} else {
												myui.Box().
													Style(
														style.Width(16),
														style.Height(16),
														style.Radius(4),
														style.Background(c.canvasBg),
														style.BorderWidth(1.2),
														style.BorderColor(c.borderStrong),
														style.NoShrink(true),
													)
												myui.Text(cur.Text).Style(
													style.Font(components.DefaultTypography.Sans),
													style.FontSize(13),
													style.TextColor(c.ink),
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
											style.TextColor(c.muted),
										)
										myui.Text("为什么把研发交付台账与入职筹备放在同一套多维 Base 协同？").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.FontWeight(600),
											style.TextColor(c.ink),
										)
									})
								if toggleExpanded {
									myui.Box().Style(style.PaddingLeft(18)).Children(func() {
										myui.Text("新员工账号开通、门禁与开发机镜像直接依赖架构组、前端组与行政 IT 并行验收；单套台账与关联工单能直观暴露跨部门阻塞点。").Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(13),
											style.TextColor(c.muted),
										)
									})
								} else {
									myui.Box().Style(style.PaddingLeft(18)).Children(func() {
										myui.Text(nfTr(s, "折叠内容...", "Collapsed content...")).Style(
											style.Font(components.DefaultTypography.Sans),
											style.FontSize(12.5),
											style.FontWeight(400),
											style.TextColor(c.faint),
										)
									})
								}
							})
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
							renderNotesSuggestionCard(p, c, s, st, pendingSugs[0])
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
							style.BorderColor(c.border),
						).
						Children(func() {
							myui.Text(nfTr(s, "大纲", "Outline")).Style(
								style.Font(components.DefaultTypography.Sans),
								style.FontSize(11),
								style.FontWeight(600),
								style.TextColor(c.faint),
								style.PaddingBottom(4),
							)
							for _, item := range outline {
								cur := item
								active := cur.ID == activeOutline
								fg := c.faint
								if active {
									fg = c.accent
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
										style.Hover(style.Background(c.hoverRow)),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() {
										st.mu.Lock()
										st.ActiveOutline = cur.ID
										st.mu.Unlock()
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

func renderInlineDocChip(c nfPalette, iconName, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(5),
			style.Background(c.chipBg),
			style.BorderWidth(1),
			style.BorderColor(c.chipBorder),
			style.NoShrink(true),
		).
		Children(func() {
			components.Icon(iconName, 11.5, c.muted)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(c.ink),
				style.NoWrap(true),
			)
		})
}

func renderInlineIssueChip(c nfPalette, dotColor style.Color, title string) {
	myui.Row().
		Style(
			style.PaddingX(7),
			style.PaddingY(2.5),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(5),
			style.Background(c.chipBg),
			style.BorderWidth(1),
			style.BorderColor(c.chipBorder),
			style.NoShrink(true),
		).
		Children(func() {
			components.StatusDot(7, dotColor)
			myui.Text(title).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(c.ink),
				style.NoWrap(true),
			)
		})
}

func renderNotesMarkdownPane(p components.Palette, c nfPalette, s *shell.Shell, source string) {
	components.ScrollContainer(p, func() {
		myui.Column().
			Label("notes-markdown-pane").
			Style(style.Grow(1), style.Align(style.Center), style.PaddingX(44), style.PaddingY(28), style.Background(c.canvasBg)).
			Children(func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.MaxWidth(760)).Children(func() {
					widgets.MarkdownView(p, widgets.MarkdownViewOptions{
						Source: source,
						Cache:  s.Env.LayoutCache,
						Width:  720,
					})
				})
			})
	})
}

func renderNotesChartPane(p components.Palette, c nfPalette, s *shell.Shell, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().
		Label("notes-chart-pane").
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(c.warmPageBg)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Tag("kit/chart", components.TagToneInfo, p)
				myui.Text(nfTr(s, "内嵌 GPU 效能图表", "Inline GPU Chart Preview")).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(c.ink),
				)
			})
			myui.Column().
				Style(
					style.Grow(1),
					style.Radius(10),
					style.Background(c.canvasBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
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
	c nfPalette,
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
		Style(style.Grow(1), style.Padding(20), style.Gap(12), style.Background(c.warmPageBg)).
		Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					components.Tag("kit/dolly", components.TagToneInfo, p)
					myui.Text(fmt.Sprintf("%s · t=%.2fs", nfTr(s, "Dolly 2D 动效舞台", "Dolly 2D Stage"), tSecs)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(c.ink),
					)
				})
				myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					playLabel := nfTr(s, "播放", "Play")
					if playing {
						playLabel = nfTr(s, "暂停", "Pause")
					}
					components.ActionButton(playLabel, components.ButtonSecondary, p).
						Label("notes-dolly-toggle").
						OnClick(func() {
							st.mu.Lock()
							st.DollyPlaying = !st.DollyPlaying
							st.mu.Unlock()
							st.bump(s)
						})
					components.ActionButton(nfTr(s, "步进 +0.25s", "Step +0.25s"), components.ButtonSecondary, p).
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
					style.Radius(10),
					style.Background(c.canvasBg),
					style.BorderWidth(1),
					style.BorderColor(c.border),
					style.Overflow(style.Clip),
				).
				Children(func() {
					surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
						dolly.PaintFrame(painter, viewport, &specCopy, tSecs, dark)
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
