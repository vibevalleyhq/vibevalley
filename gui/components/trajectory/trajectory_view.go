package trajectory

import (
	"maps"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// DefaultLoadOlderRuns is the run count the "Load older" button advertises.
const DefaultLoadOlderRuns = 5

// ViewState is the UI state of a TrajectoryView. Pages that need to persist it across rebuilds
// (or drive it, e.g. jump to a step) create one with NewViewState and pass it in; otherwise the
// view creates its own.
type ViewState struct {
	Query         *myui.Signal[string]
	Filter        *myui.Signal[StepFilter]
	ShowTimeline  *myui.Signal[bool]
	Scale         *myui.Signal[SwimlaneScale]
	Selected      *myui.Signal[int64] // -1 means none
	InspectorOpen *myui.Signal[bool]
	Tab           *myui.Signal[InspectorTab]
	// Overrides holds explicit fold choices per run key (true = collapsed).
	Overrides *myui.Signal[map[string]bool]
	// Expanded is the set of step seqs whose inline detail is open.
	Expanded        *myui.Signal[map[int64]bool]
	MarkOpen        *myui.Signal[bool]
	MarkSeq         *myui.Signal[int64]
	MarkWant        *myui.Signal[string]
	InspectorScroll *myui.ScrollState
}

func neverEqualMap[K comparable](a, b map[K]bool) bool { return false }

// NewViewState returns a state with the legacy defaults: timeline shown, nothing selected.
func NewViewState() *ViewState {
	return &ViewState{
		Query:           myui.NewSignal(""),
		Filter:          myui.NewSignal(StepFilterAll),
		ShowTimeline:    myui.NewSignal(true),
		Scale:           myui.NewSignal(ScaleDuration),
		Selected:        myui.NewSignal(int64(-1)),
		InspectorOpen:   myui.NewSignal(false),
		Tab:             myui.NewSignal(InspectorSummary),
		Overrides:       myui.NewSignalFunc(map[string]bool{}, neverEqualMap[string]),
		Expanded:        myui.NewSignalFunc(map[int64]bool{}, neverEqualMap[int64]),
		MarkOpen:        myui.NewSignal(false),
		MarkSeq:         myui.NewSignal(int64(-1)),
		MarkWant:        myui.NewSignal(""),
		InspectorScroll: myui.NewScrollState(),
	}
}

// TrajectoryViewProps configures TrajectoryView.
type TrajectoryViewProps struct {
	Projection protocol.SessionTrajectoryProjection
	// State is the view state; nil makes the view own a fresh one.
	State *ViewState
	// SessionID is stamped on the eval request produced by Mark Wrong.
	SessionID   string
	SessionCwd  string
	NowMs       int64
	Working     bool
	HasMore     bool
	LoadingMore bool
	// LoadOlderRuns is the count shown on the Load Older button (default 5).
	LoadOlderRuns int
	// Head is an optional slot rendered at the start of the toolbar.
	Head func()

	OnLoadOlder func()
	// OnCopy receives text to copy; nil writes to the window clipboard.
	OnCopy     func(text string)
	OnOpenFile func(path string, line int64)
	OnOpenDiff func(path string)
	// OnMarkWrong enables Mark Wrong: it receives the eval request (On = the user message seq).
	OnMarkWrong func(req protocol.SessionEvalRequest)
	// MarkWrongBusy disables the dialog's Save while the request is in flight.
	MarkWrongBusy bool
}

// viewCtl bundles the derived memos and actions of one TrajectoryView.
type viewCtl struct {
	p          design.Palette
	props      TrajectoryViewProps
	st         *ViewState
	groups     *myui.Memo[[]RunGroup]
	collapsed  *myui.Memo[map[string]bool]
	filtered   *myui.Memo[bool]
	entries    *myui.Memo[[]Entry]
	counts     map[StepFilter]int
	errorCount int
	copier     *copier
	listScroll *myui.ScrollState
}

func newViewCtl(p design.Palette, props TrajectoryViewProps) *viewCtl {
	st := props.State
	if st == nil {
		st = NewViewState()
	}
	c := &viewCtl{p: p, props: props, st: st, copier: newCopier(props.OnCopy), listScroll: myui.NewScrollState()}
	c.counts = CountSteps(props.Projection.Shown)
	c.errorCount = c.counts[StepFilterErrors]
	c.filtered = myui.NewMemo(func() bool {
		return strings.TrimSpace(st.Query.Get()) != "" || st.Filter.Get() != StepFilterAll
	})
	c.groups = myui.NewMemoFunc(func() []RunGroup {
		return BuildRunGroups(props.Projection, GroupOptions{
			Filter: st.Filter.Get(), Query: st.Query.Get(), Working: props.Working,
			CanMark: props.OnMarkWrong != nil, NowMs: props.NowMs,
		})
	}, func(a, b []RunGroup) bool { return false })
	c.collapsed = myui.NewMemoFunc(func() map[string]bool {
		return CollapsedRuns(c.groups.Get(), st.Overrides.Get())
	}, func(a, b map[string]bool) bool { return false })
	c.entries = myui.NewMemoFunc(func() []Entry {
		return VisibleEntries(c.groups.Get(), c.collapsed.Get(), c.filtered.Get())
	}, func(a, b []Entry) bool { return false })
	return c
}

func (c *viewCtl) selectStep(seq int64) {
	c.st.Selected.Set(seq)
	c.st.InspectorOpen.Set(true)
}

func (c *viewCtl) setCollapsed(key string, collapsed bool) {
	next := make(map[string]bool, len(c.st.Overrides.Peek())+1)
	maps.Copy(next, c.st.Overrides.Peek())
	next[key] = collapsed
	c.st.Overrides.Set(next)
}

func (c *viewCtl) toggleRun(key string) { c.setCollapsed(key, !c.collapsed.Peek()[key]) }

func (c *viewCtl) toggleAll() {
	gs := c.groups.Peek()
	next := make(map[string]bool, len(gs))
	if AllExpanded(gs, c.collapsed.Peek(), c.filtered.Peek()) {
		for i, g := range gs {
			next[g.Key] = i > 0
		}
		c.st.Expanded.Set(map[int64]bool{})
	} else {
		for _, g := range gs {
			next[g.Key] = false
		}
	}
	c.st.Overrides.Set(next)
}

func (c *viewCtl) toggleRow(seq int64) {
	next := map[int64]bool{}
	maps.Copy(next, c.st.Expanded.Peek())
	if next[seq] {
		delete(next, seq)
	} else {
		next[seq] = true
	}
	c.st.Expanded.Set(next)
	c.st.Selected.Set(seq)
}

func (c *viewCtl) clearFilters() {
	c.st.Query.Set("")
	c.st.Filter.Set(StepFilterAll)
}

// jumpTo opens the step's run, selects it and shows the inspector. When the active filter hides the
// step and reset is set, filters are cleared first.
func (c *viewCtl) jumpTo(seq int64, reset bool) {
	e, ok := FindEntry(c.groups.Peek(), seq)
	if !ok && reset {
		c.clearFilters()
		e, ok = FindEntry(c.groups.Peek(), seq)
	}
	if ok {
		c.setCollapsed(e.GroupKey, false)
	}
	c.selectStep(seq)
}

func (c *viewCtl) stepSelection(delta int) bool {
	cur := c.st.Selected.Peek()
	seq, ok := StepSelection(c.entries.Peek(), cur, cur >= 0, delta)
	if ok {
		c.selectStep(seq)
	}
	return ok
}

func (c *viewCtl) stepError(delta int) bool {
	errs := ErrorSeqs(c.groups.Peek(), c.props.Projection)
	cur := c.st.Selected.Peek()
	seq, ok := NextError(errs, cur, cur >= 0, delta)
	if ok {
		c.jumpTo(seq, true)
	}
	return ok
}

func (c *viewCtl) jumpToFirstError() {
	if c.stepError(1) {
		return
	}
	if c.props.HasMore && c.props.OnLoadOlder != nil {
		c.props.OnLoadOlder()
	}
}

func (c *viewCtl) openMarkWrong(seq int64) {
	c.st.MarkSeq.Set(seq)
	c.st.MarkWant.Set("")
	c.st.MarkOpen.Set(true)
}

func (c *viewCtl) submitMarkWrong() {
	seq := c.st.MarkSeq.Peek()
	want := strings.TrimSpace(c.st.MarkWant.Peek())
	if seq < 0 || want == "" || c.props.OnMarkWrong == nil || c.props.MarkWrongBusy {
		return
	}
	req := protocol.SessionEvalRequest{On: protocol.JsNumber(seq), Want: want}
	if c.props.SessionID != "" {
		id := c.props.SessionID
		req.Id = &id
	}
	c.props.OnMarkWrong(req)
	c.st.MarkOpen.Set(false)
	c.st.MarkWant.Set("")
	c.st.MarkSeq.Set(-1)
}

// TrajectoryView renders the full trajectory workbench: filter pills, Next Error, search, the
// waterfall minimap, a collapsible run/step list, the StepInspector pane, Load Older and the Mark
// Wrong dialog. `e` / `Shift+E` step through errors and `j` / `k` through steps while focus is
// not in a text field.
func TrajectoryView(p design.Palette, props TrajectoryViewProps) {
	c := newViewCtl(p, props)
	root := myui.Column().Label("trajectory").Style(
		style.Width(style.Percent(100)), style.Grow(1), style.MinWidth(0), style.MinHeight(0), style.Gap(8),
	)
	design.OnKeyOutsideText(root, 0, myui.KeyE, func() { c.stepError(1) })
	design.OnKeyOutsideText(root, myui.Shift, myui.KeyE, func() { c.stepError(-1) })
	design.OnKeyOutsideTextIf(root, 0, myui.KeyJ, func() bool { return !c.st.InspectorOpen.Peek() }, func() { c.stepSelection(1) })
	design.OnKeyOutsideTextIf(root, 0, myui.KeyK, func() bool { return !c.st.InspectorOpen.Peek() }, func() { c.stepSelection(-1) })
	root.Children(func() {
		c.renderToolbar()
		myui.Show(func() bool { return c.st.ShowTimeline.Get() && len(props.Projection.Waterfall.Spans) > 0 }, func() {
			c.renderWaterfall()
		})
		myui.Row().Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Gap(8)).Children(func() {
			c.renderList()
			myui.Dynamic(c.renderInspector)
		})
		c.renderFooter()
		c.renderMarkWrongDialog()
	})
}

func (c *viewCtl) renderToolbar() {
	p, st := c.p, c.st
	myui.Row().Label("trajectory-toolbar").Style(
		style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(8), style.NoShrink(true),
	).Children(func() {
		if c.props.Head != nil {
			myui.Row().Style(style.MinWidth(0), style.Shrink(1)).Children(c.props.Head)
		}
		segmentRail(p, "trajectory-filters").Children(func() {
			for _, f := range StepFilters {
				text := lblFilter(f)
				if n := c.counts[f]; n > 0 {
					text = text + " " + itoa(n)
				}
				toggleButton("trajectory-filter-"+string(f), text, p,
					func() bool { return st.Filter.Get() == f },
					func() { st.Filter.Set(f) })
			}
		})
		if c.errorCount > 0 {
			design.ActionButtonWithIcon("warn", "Next error", design.ButtonDanger, p).
				Label("trajectory-jump-error").OnClick(c.jumpToFirstError)
		}
		myui.Spacer()
		if len(c.props.Projection.Waterfall.Spans) > 0 {
			design.ActionButtonWithIcon("clock", "Timeline", design.ButtonSecondary, p).
				Label("trajectory-toggle-timeline").OnClick(func() { st.ShowTimeline.Set(!st.ShowTimeline.Peek()) })
		}
		myui.Show(func() bool { return !c.filtered.Get() && len(c.groups.Get()) > 1 }, func() {
			myui.Dynamic(func() {
				icon, text := "expandAll", "Expand all"
				if AllExpanded(c.groups.Get(), c.collapsed.Get(), c.filtered.Get()) {
					icon, text = "collapseAll", "Collapse all"
				}
				design.ActionButtonWithIcon(icon, text, design.ButtonSecondary, p).
					Label("trajectory-toggle-all").OnClick(c.toggleAll)
			})
		})
		c.renderSearch()
		myui.Show(c.filtered, func() {
			design.ActionButton("Clear filters", design.ButtonGhost, p).Label("trajectory-clear-filters").OnClick(c.clearFilters)
		})
	})
}

func (c *viewCtl) renderWaterfall() {
	proj := c.props.Projection
	bySeq := make(map[int64]protocol.SessionEvent, len(proj.Shown))
	for _, s := range proj.Shown {
		bySeq[s.Seq] = s
	}
	meta := metaIndex(proj)
	WaterfallView(c.p, WaterfallProps{
		Waterfall:   proj.Waterfall,
		Scale:       c.st.Scale,
		SelectedSeq: c.st.Selected.Get,
		ToneOf: func(seq int64, lane protocol.TrajectoryWaterfallLane) StepTone {
			if ev, ok := bySeq[seq]; ok && lane == protocol.TrajectoryWaterfallLaneTool {
				return StepToneOf(ev)
			}
			return defaultLaneTone(seq, lane)
		},
		SummaryOf: func(seq int64) string {
			if m, ok := meta[seq]; ok && m.CollapsedSummary != nil {
				return *m.CollapsedSummary
			}
			if ev, ok := bySeq[seq]; ok {
				return firstLine(StepText(ev), 80)
			}
			return ""
		},
		OnPick: func(seq int64) { c.jumpTo(seq, true) },
	})
}

func (c *viewCtl) renderInspector() {
	if !c.st.InspectorOpen.Get() {
		return
	}
	seq := c.st.Selected.Get()
	if seq < 0 {
		return
	}
	e, ok := FindEntry(c.groups.Get(), seq)
	if !ok {
		return
	}
	entries := c.entries.Get()
	idx := -1
	for i, en := range entries {
		if en.Row.Step.Seq == seq {
			idx = i
			break
		}
	}
	props := StepInspectorProps{
		Row: e.Row, GroupLabel: e.GroupLabel, Live: e.Live, SessionCwd: c.props.SessionCwd,
		HasPrev: idx > 0, HasNext: idx >= 0 && idx+1 < len(entries),
		Tab:         c.st.Tab,
		ScrollState: c.st.InspectorScroll,
		OnPrev:      func() { c.stepSelection(-1) },
		OnNext:      func() { c.stepSelection(1) },
		OnClose:     func() { c.st.InspectorOpen.Set(false) },
		OnCopy:      c.props.OnCopy, OnOpenFile: c.props.OnOpenFile, OnOpenDiff: c.props.OnOpenDiff,
	}
	if c.props.OnMarkWrong != nil {
		props.OnMarkWrong = c.openMarkWrong
	}
	StepInspector(c.p, props)
}

func (c *viewCtl) renderFooter() {
	p := c.p
	sum := c.props.Projection.Summary
	myui.Row().Label("trajectory-footer").Style(
		style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center), style.Justify(style.SpaceBetween),
		style.Gap(8), style.PaddingTop(8), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Text(SummaryText(sum)).Label("trajectory-summary").Style(append(sans(11, 400, p.Muted), style.SingleLine(true), style.MinWidth(0), style.FontFeatures("tnum"))...)
			if c.props.HasMore {
				pill("Recent "+lblRunsN(int64(len(c.props.Projection.Runs))), p.Hover, p.Muted).Label("trajectory-recent-hint")
			}
		})
		if c.props.HasMore && c.props.OnLoadOlder != nil {
			n := c.props.LoadOlderRuns
			if n <= 0 {
				n = DefaultLoadOlderRuns
			}
			text := "Load " + itoa(n) + " older runs"
			if c.props.LoadingMore {
				text = "Loading older runs…"
			}
			design.ActionButtonWithIcon("clock", text, design.ButtonSecondary, p).
				Label("trajectory-load-older").Disabled(c.props.LoadingMore).OnClick(c.props.OnLoadOlder)
		}
	})
}

func (c *viewCtl) renderMarkWrongDialog() {
	p, st := c.p, c.st
	if c.props.OnMarkWrong == nil {
		return
	}
	design.Dialog(st.MarkOpen, design.DialogOptions{
		ID: "trajectory-mark-wrong-dialog", Title: "Mark this turn wrong", CloseLabel: lblClose(), Width: 460,
		Body: func() {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
				label("What should it have done?", 11, 600, p.Muted)
				areaField(p, st.MarkWant, "trajectory-mark-wrong-input", "Describe the expected behaviour — saved as an eval case", 96, false)
			})
		},
		Footer: func() {
			design.ActionButton(lblCancel(), design.ButtonGhost, p).Label("trajectory-mark-wrong-cancel").OnClick(func() { st.MarkOpen.Set(false) })
			design.ActionButton(lblSave(), design.ButtonPrimary, p).
				Label("trajectory-mark-wrong-submit").
				Disabled(func() bool { return strings.TrimSpace(st.MarkWant.Get()) == "" || c.props.MarkWrongBusy }).
				OnClick(c.submitMarkWrong)
		},
	}, p)
}

// renderSearch is a compact search box: icon, text input labelled `trajectory-search`, clear button.
func (c *viewCtl) renderSearch() {
	p, q := c.p, c.st.Query
	myui.Row().Label("trajectory-search-box").Style(
		style.Width(200), style.Height(28), style.NoShrink(true), style.Align(style.Center), style.Gap(6), style.PaddingX(8),
		style.Radius(design.DefaultRadii.MD), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		design.Icon("search", 14, p.Muted)
		in := design.HeadlessInput(q)
		in.Placeholder("Search steps")
		in.Label("trajectory-search")
		in.Style(
			style.Grow(1), style.MinWidth(0), style.Background(style.Transparent), style.TextColor(p.Ink),
			design.FontSans(), style.FontSize(12),
		)
		myui.Show(func() bool { return q.Get() != "" }, func() {
			inspectorIconBtn(p, "trajectory-search-clear", "Clear search", staticIcon("close"), false, func() { q.Set("") })
		})
	})
}
