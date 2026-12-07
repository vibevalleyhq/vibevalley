package views

import (
	"fmt"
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

// noteSuggestionItem represents a pending agent note_suggestion review banner.
type noteSuggestionItem struct {
	ID          string
	Origin      string
	Author      string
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
	Favorite bool
	IsFolder bool
	Default  notesTab
}

// notesViewState holds per-Workbench Notes state privately so registry.go stays untouched.
type notesViewState struct {
	mu  sync.Mutex
	rev *myui.Signal[uint64]

	// PageTree hierarchy & filtering
	Entries        []noteEntry
	SelectedNoteID *myui.Signal[string]
	SearchQuery    *myui.Signal[string]
	FavoritesOnly  bool
	ActiveTab      notesTab
	NextNoteSeq    int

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
	_ = doc.TextInsert("b0", 0, "VibeValley Native Notes Workbench")
	_ = doc.TextInsert("b1", 0, "Pure Go FugueMax CRDT with live cursors, suggestions, and origin undo.")
	_, _ = doc.Commit(crdt.CommitMeta{
		Author: "human",
		Origin: "human:initial",
		At:     1700000001000,
	})

	agentName := "codex-agent"
	summary := "Append rollout checklist"
	_ = doc.TextInsert("b2", 0, "Agent note: verify zero-CGo build across darwin, windows, and linux.")
	_, _ = doc.Commit(crdt.CommitMeta{
		Author:  "agent",
		Agent:   &agentName,
		Origin:  "agent:turn-42",
		Summary: &summary,
		At:      1700000002000,
	})

	anchor, anchorErr := doc.AnchorTextRange("b1", 0, len("Pure Go FugueMax CRDT"))
	var anchorPtr *crdt.TextRangeAnchor
	if anchorErr == nil {
		anchorPtr = &anchor
	}

	st := &notesViewState{
		rev: myui.NewSignal(uint64(0)),
		Entries: []noteEntry{
			{ID: "folder-workspace", Title: "Workspace", IsFolder: true, NoteType: protocol.NoteTypeDoc, Default: notesTabEditor},
			{ID: "note-arch", ParentID: "folder-workspace", Title: "Architecture Spec", NoteType: protocol.NoteTypeDoc, Favorite: true, Default: notesTabEditor},
			{ID: "note-tracker", ParentID: "folder-workspace", Title: "Delivery Base", NoteType: protocol.NoteTypeBase, Favorite: true, Default: notesTabBase},
			{ID: "note-accept", ParentID: "folder-workspace", Title: "Release Acceptance", NoteType: protocol.NoteTypeBase, Favorite: true, Default: notesTabBase},
			{ID: "note-canvas", ParentID: "folder-workspace", Title: "System Whiteboard", NoteType: protocol.NoteTypeCanvas, Default: notesTabWhiteboard},
			{ID: "folder-visuals", Title: "Visual Previews", IsFolder: true, NoteType: protocol.NoteTypeDoc, Default: notesTabChart},
			{ID: "note-metrics", ParentID: "folder-visuals", Title: "Throughput Chart", NoteType: protocol.NoteTypeDoc, Default: notesTabChart},
			{ID: "note-motion", ParentID: "folder-visuals", Title: "Dolly Motion Card", NoteType: protocol.NoteTypeDoc, Default: notesTabDolly},
		},
		SelectedNoteID: myui.NewSignal("note-arch"),
		SearchQuery:    myui.NewSignal(""),
		ActiveTab:      notesTabEditor,
		NextNoteSeq:    1,
		CRDT:           doc,
		BlockKeys:      []string{"b0", "b1", "b2"},
		Peers: []notePeerCursor{
			{ActorID: "human-1", Name: "You", Initials: "YU", BlockIndex: 0, Offset: 10, Color: style.Hex("#2F7D4A"), Active: true},
			{ActorID: "agent-codex", Name: "Codex", Initials: "CX", BlockIndex: 2, Offset: 12, Color: style.Hex("#D96B27"), Active: true},
			{ActorID: "agent-reviewer", Name: "Reviewer", Initials: "RV", BlockIndex: 1, Offset: 4, Color: style.Hex("#3B6FE0"), Active: true},
		},
		Suggestions: []noteSuggestionItem{
			{
				ID:          "sug-1",
				Origin:      "agent:suggestion-1",
				Author:      "Codex",
				BlockKey:    "b1",
				Summary:     "Clarify FugueMax non-interleaving guarantee",
				BeforeText:  "Pure Go FugueMax CRDT",
				AfterText:   "Pure Go FugueMax non-interleaving CRDT",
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
			st.LastStatusMsg = "Rejected suggestion " + sug.ID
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
				st.LastStatusMsg = "Accepted suggestion " + sug.ID
				return true
			}
		}
		// Fallback full-block diff update if anchor was invalidated by concurrent edits.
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
		st.LastStatusMsg = "Accepted suggestion " + sug.ID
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
	st.LastStatusMsg = fmt.Sprintf("Reverted %d op(s) from %s", count, st.LastAgentOrig)
	return count
}

func (st *notesViewState) createNoteLocked(title string, ty protocol.NoteType) noteEntry {
	id := fmt.Sprintf("note-custom-%d", st.NextNoteSeq)
	st.NextNoteSeq++
	if strings.TrimSpace(title) == "" {
		title = fmt.Sprintf("Untitled %s %d", ty, st.NextNoteSeq)
	}
	tab := notesTabEditor
	switch ty {
	case protocol.NoteTypeBase:
		tab = notesTabBase
	case protocol.NoteTypeCanvas:
		tab = notesTabWhiteboard
	}
	entry := noteEntry{
		ID:       id,
		ParentID: "folder-workspace",
		Title:    title,
		NoteType: ty,
		Default:  tab,
	}
	st.Entries = append(st.Entries, entry)
	st.ActiveTab = tab
	st.LastStatusMsg = "Created " + title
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
	b.WriteString("## CRDT Status\n\n")
	b.WriteString("- Engine: **FugueMax + Kleppmann MoveTree**\n")
	b.WriteString("- Active peers: `")
	b.WriteString(formatCount(len(st.Peers)))
	b.WriteString("`\n")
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
	return noteEntry{ID: "note-arch", Title: "Architecture Spec", NoteType: protocol.NoteTypeDoc, Default: notesTabEditor}
}

func (st *notesViewState) buildTreeNodesLocked() []widgets.TreeItemNode {
	q := strings.ToLower(strings.TrimSpace(st.SearchQuery.Get()))
	childrenByParent := make(map[string][]widgets.TreeItemNode)
	var roots []noteEntry

	for _, e := range st.Entries {
		if e.ParentID == "" {
			roots = append(roots, e)
			continue
		}
		if st.FavoritesOnly && !e.Favorite {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(e.Title), q) {
			continue
		}
		childrenByParent[e.ParentID] = append(childrenByParent[e.ParentID], widgets.TreeItemNode{
			ID:    e.ID,
			Label: e.Title,
			Icon:  noteEntryIcon(e),
			Badge: noteEntryBadge(e),
		})
	}

	out := make([]widgets.TreeItemNode, 0, len(roots))
	for _, r := range roots {
		kids := childrenByParent[r.ID]
		if q != "" && len(kids) == 0 && !strings.Contains(strings.ToLower(r.Title), q) {
			continue
		}
		if st.FavoritesOnly && len(kids) == 0 && !r.Favorite {
			continue
		}
		out = append(out, widgets.TreeItemNode{
			ID:       r.ID,
			Label:    r.Title,
			Icon:     "folder",
			Badge:    formatCount(len(kids)),
			Children: kids,
		})
	}
	return out
}

func noteEntryIcon(e noteEntry) string {
	if e.IsFolder {
		return "folder"
	}
	switch e.NoteType {
	case protocol.NoteTypeBase:
		return "table"
	case protocol.NoteTypeCanvas:
		return "layers"
	default:
		return "file-text"
	}
}

func noteEntryBadge(e noteEntry) string {
	if e.Favorite {
		return "★"
	}
	switch e.NoteType {
	case protocol.NoteTypeBase:
		return "Base"
	case protocol.NoteTypeCanvas:
		return "Board"
	default:
		return ""
	}
}

func defaultNotesChartSpec() chart.ChartSpec {
	title := "CRDT Merge & Render Latency (ms)"
	subtitle := "Pure Go desktop pipeline"
	w, h := 620.0, 280.0
	cr := 4.0
	c1, c2 := "#2F7D4A", "#D96B27"
	return chart.ChartSpec{
		Title:    &title,
		Subtitle: &subtitle,
		Width:    &w,
		Height:   &h,
		Legend:   chart.LegendTop,
		Kind: chart.ChartKind{
			Type: chart.ChartTypeBar,
			Bar: &chart.BarSpec{
				Categories: []string{"Doc", "Base", "Canvas", "Chart", "Dolly"},
				Series: []chart.BarSeries{
					{
						Name:  "P50",
						Data:  []*float64{chart.FloatPtr(1.8), chart.FloatPtr(2.4), chart.FloatPtr(3.1), chart.FloatPtr(2.0), chart.FloatPtr(1.5)},
						Color: &c1,
					},
					{
						Name:  "P99",
						Data:  []*float64{chart.FloatPtr(4.2), chart.FloatPtr(5.6), chart.FloatPtr(7.2), chart.FloatPtr(4.8), chart.FloatPtr(3.4)},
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

// renderNotesView renders the /notes workbench (PageTree, CRDT BlockEditor, Base, Whiteboard, Chart, Dolly).
func renderNotesView(w *Workbench, s *shell.Shell) {
	p := s.Env.Palette
	st := notesStateFor(w)
	_ = st.rev.Get()

	st.mu.Lock()
	activeEntry := st.selectedEntryLocked()
	activeTab := st.ActiveTab
	favOnly := st.FavoritesOnly
	treeRoots := st.buildTreeNodesLocked()
	peers := append([]notePeerCursor(nil), st.Peers...)
	suggestions := append([]noteSuggestionItem(nil), st.Suggestions...)
	statusMsg := st.LastStatusMsg
	frontiers := len(st.CRDT.Frontiers().IDs())
	lastOrigin := st.LastAgentOrig
	editorState := st.Editor
	mdSource := st.currentMarkdownLocked()
	chartSpec := st.ChartSpec
	dollySpec := st.DollySpec
	dollyTime := st.DollyTimeSecs
	dollyPlaying := st.DollyPlaying
	st.mu.Unlock()

	myui.Column().
		Label("notes-workbench").
		Style(style.Grow(1), style.Height(style.Percent(100)), style.Background(p.Page)).
		Children(func() {
			viewHeader(p, "notes", activeEntry.Title, fmt.Sprintf("CRDT f=%d", frontiers), func() {
				// Live collaborator presence chips
				myui.Row().Label("notes-peer-cursors").Style(style.Gap(4), style.Align(style.Center)).Children(func() {
					for _, peer := range peers {
						myui.Row().
							Label("peer-cursor-"+peer.ActorID).
							Style(style.Gap(4), style.Align(style.Center), style.PaddingX(6), style.PaddingY(2), style.Radius(99), style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line)).
							Children(func() {
								components.StatusDot(6, peer.Color)
								components.AvatarChip(peer.Initials, 18, peer.Color, p.Page)
								myui.Text(fmt.Sprintf("%s · B%d:%d", peer.Name, peer.BlockIndex+1, peer.Offset)).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Muted),
									style.NoWrap(true),
								)
							})
					}
				})

				// Origin attribution undo button
				components.ActionButton("Undo AI Origin", components.ButtonSecondary, p).
					Label("notes-undo-origin").
					OnClick(func() {
						st.mu.Lock()
						st.undoLastAgentOriginLocked()
						st.mu.Unlock()
						st.bump(s)
					})

				components.ActionButton("+ New Note", components.ButtonPrimary, p).
					Label("notes-new-note").
					OnClick(func() {
						st.mu.Lock()
						entry := st.createNoteLocked("", protocol.NoteTypeDoc)
						st.mu.Unlock()
						st.SelectedNoteID.Set(entry.ID)
						st.bump(s)
					})
			})

			myui.Row().Style(style.Grow(1), style.Height(style.Percent(100))).Children(func() {
				// Left PageTree sidebar
				renderNotesSidebar(p, s, st, treeRoots, favOnly)

				// Right main pane
				myui.Column().
					Label("notes-main-pane").
					Style(style.Grow(1), style.Height(style.Percent(100)), style.Padding(12), style.Gap(10)).
					Children(func() {
						// Mode tabs bar
						renderNotesTabBar(p, s, st, activeTab, lastOrigin, statusMsg)

						// Active pane body
						switch activeTab {
						case notesTabEditor:
							renderNotesEditorPane(p, s, st, editorState, peers, suggestions)
						case notesTabMarkdown:
							renderNotesMarkdownPane(p, s, mdSource)
						case notesTabBase:
							renderNotesBaseView(p, s, st, activeEntry.ID)
						case notesTabWhiteboard:
							renderNotesWhiteboardView(p, s, st)
						case notesTabChart:
							renderNotesChartPane(p, chartSpec)
						case notesTabDolly:
							renderNotesDollyPane(p, s, st, dollySpec, dollyTime, dollyPlaying)
						default:
							renderNotesEditorPane(p, s, st, editorState, peers, suggestions)
						}
					})
			})
		})
}

func renderNotesSidebar(p components.Palette, s *shell.Shell, st *notesViewState, roots []widgets.TreeItemNode, favOnly bool) {
	myui.Column().
		Label("notes-pagetree-sidebar").
		Style(
			style.Width(240),
			style.Height(style.Percent(100)),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Padding(10),
			style.Gap(8),
		).
		Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text("PageTree").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(600),
					style.TextColor(p.Muted),
				)
				favVar := components.ButtonGhost
				if favOnly {
					favVar = components.ButtonPrimary
				}
				components.ActionButton("★ Favorites", favVar, p).
					Label("notes-filter-favorites").
					OnClick(func() {
						st.mu.Lock()
						st.FavoritesOnly = !st.FavoritesOnly
						st.mu.Unlock()
						st.bump(s)
					})
			})

			components.SearchField(st.SearchQuery, "Filter notes...", p)

			widgets.TreeView(p, roots, st.SelectedNoteID, func(id string) {
				st.mu.Lock()
				for _, e := range st.Entries {
					if e.ID == id && !e.IsFolder {
						st.ActiveTab = e.Default
						st.LastStatusMsg = "Opened " + e.Title
						break
					}
				}
				st.mu.Unlock()
				st.bump(s)
			})
		})
}

func renderNotesTabBar(p components.Palette, s *shell.Shell, st *notesViewState, active notesTab, lastOrigin, statusMsg string) {
	tabs := []struct {
		id    notesTab
		label string
	}{
		{notesTabEditor, "Editor"},
		{notesTabMarkdown, "Markdown"},
		{notesTabBase, "Base"},
		{notesTabWhiteboard, "Whiteboard"},
		{notesTabChart, "Chart"},
		{notesTabDolly, "Dolly"},
	}
	myui.Row().
		Label("notes-mode-tabs").
		Style(style.Gap(6), style.Align(style.Center), style.Justify(style.SpaceBetween)).
		Children(func() {
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				for _, tab := range tabs {
					t := tab
					v := components.ButtonSecondary
					if active == t.id {
						v = components.ButtonPrimary
					}
					components.ActionButton(t.label, v, p).
						Label("notes-tab-" + string(t.id)).
						OnClick(func() {
							st.mu.Lock()
							st.ActiveTab = t.id
							st.mu.Unlock()
							st.bump(s)
						})
				}
			})

			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				if lastOrigin != "" {
					components.Tag("Origin: "+lastOrigin, components.TagToneInfo, p)
				}
				if statusMsg != "" {
					components.PillBadge(statusMsg, p)
				}
			})
		})
}

func renderNotesEditorPane(
	p components.Palette,
	s *shell.Shell,
	st *notesViewState,
	editorState *widgets.BlockEditorState,
	peers []notePeerCursor,
	suggestions []noteSuggestionItem,
) {
	components.ScrollContainer(p, func() {
		myui.Column().Label("notes-editor-pane").Style(style.Grow(1), style.Gap(10)).Children(func() {
			// note_suggestion review banners
			for _, sug := range suggestions {
				if sug.Status != "pending" {
					continue
				}
				cur := sug
				myui.Row().
					Label("note-suggestion-"+cur.ID).
					Style(
						style.Padding(10),
						style.Gap(10),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.Background(p.WarnSoft),
						style.BorderWidth(1),
						style.BorderColor(p.LineStrong),
						style.Radius(components.DefaultRadii.MD),
					).
					Children(func() {
						myui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
							myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
								components.Tag("note_suggestion", components.TagToneWait, p)
								myui.Text(cur.Author+": "+cur.Summary).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(600),
									style.TextColor(p.Ink),
								)
							})
							myui.Text(fmt.Sprintf("%q -> %q", cur.BeforeText, cur.AfterText)).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Muted),
							)
						})

						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							components.ActionButton("Accept", components.ButtonPrimary, p).
								Label("suggestion-accept-" + cur.ID).
								OnClick(func() {
									st.mu.Lock()
									st.applySuggestionLocked(cur.ID, true)
									st.mu.Unlock()
									st.bump(s)
								})
							components.ActionButton("Reject", components.ButtonDanger, p).
								Label("suggestion-reject-" + cur.ID).
								OnClick(func() {
									st.mu.Lock()
									st.applySuggestionLocked(cur.ID, false)
									st.mu.Unlock()
									st.bump(s)
								})
						})
					})
			}

			// Collaborative BlockEditor surface
			widgets.BlockEditor(p, editorState, 680)

			// Active peer cursor indicator footer
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				myui.Text("Live CRDT cursors:").Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(11),
					style.TextColor(p.Faint),
				)
				for _, peer := range peers {
					components.Tag(fmt.Sprintf("%s @ block %d", peer.Name, peer.BlockIndex+1), components.TagToneNeutral, p)
				}
			})
		})
	})
}

func renderNotesMarkdownPane(p components.Palette, s *shell.Shell, source string) {
	components.ScrollContainer(p, func() {
		myui.Column().Label("notes-markdown-pane").Style(style.Grow(1), style.Padding(8)).Children(func() {
			widgets.MarkdownView(p, widgets.MarkdownViewOptions{
				Source: source,
				Cache:  s.Env.LayoutCache,
				Width:  660,
			})
		})
	})
}

func renderNotesChartPane(p components.Palette, spec chart.ChartSpec) {
	specCopy := spec
	myui.Column().Label("notes-chart-pane").Style(style.Grow(1), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			components.Tag("kit/chart", components.TagToneInfo, p)
			myui.Text("Inline GPU Chart Preview").Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(600),
				style.TextColor(p.Ink),
			)
		})
		surfaces.ChartHost(p, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
			_, _ = chart.PaintSpec(painter, &specCopy, &chart.PainterOptions{
				Viewport:       viewport,
				Fit:            true,
				Clip:           true,
				FillBackground: true,
			})
		}, nil)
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
	myui.Column().Label("notes-dolly-pane").Style(style.Grow(1), style.Gap(8)).Children(func() {
		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				components.Tag("kit/dolly", components.TagToneInfo, p)
				myui.Text(fmt.Sprintf("Dolly 2D Stage · t=%.2fs", tSecs)).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
			})
			myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
				playLabel := "Play"
				if playing {
					playLabel = "Pause"
				}
				components.ActionButton(playLabel, components.ButtonSecondary, p).
					Label("notes-dolly-toggle").
					OnClick(func() {
						st.mu.Lock()
						st.DollyPlaying = !st.DollyPlaying
						st.mu.Unlock()
						st.bump(s)
					})
				components.ActionButton("Step +0.25s", components.ButtonSecondary, p).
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
		surfaces.DollyHost(p, playing, func(painter *myui.Painter, viewport myui.Rect, _ surfaces.CameraState) {
			dolly.PaintFrame(painter, viewport, &specCopy, tSecs, dark)
		})
	})
}
