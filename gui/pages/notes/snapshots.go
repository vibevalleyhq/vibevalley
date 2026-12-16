package notes

import (
	"context"
	"maps"
	"strings"
	"vibevalley.dev/vibevalley/internal/note"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/motion"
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
