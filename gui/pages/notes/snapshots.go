package notes

import (
	"maps"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/dolly"
)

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
		ID:       string(n.ID),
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
	return noteEntry{ID: "note-arch", Title: "研发与人事协同总纲：网关高可用与 Q4 入职", NoteType: protocol.NoteTypeDoc, Icon: "notes", Default: notesTabEditor}
}

func (st *Page) currentMarkdownLocked() string {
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

func (st *Page) snapshotNotesChrome() notesChromeSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	collapsed := make(map[string]bool, len(st.TreeCollapsed))
	maps.Copy(collapsed, st.TreeCollapsed)
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if st.ServerSynced && sug.ID == "sug-1" {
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

func (st *Page) snapshotNotesDoc() notesDocSnap {
	st.mu.Lock()
	defer st.mu.Unlock()
	b0Text, _ := st.CRDT.TextGet("b0")
	b1Text, _ := st.CRDT.TextGet("b1")
	b2Text, _ := st.CRDT.TextGet("b2")
	var pending []noteSuggestionItem
	for _, sug := range st.Suggestions {
		if st.ServerSynced && sug.ID == "sug-1" {
			continue
		}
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
