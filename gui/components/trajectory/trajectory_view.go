package trajectory

import (
	"fmt"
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
		myui.Row().Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Align(style.Stretch), style.Gap(8)).Children(func() {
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

// rowSummary is the one-line text of a step row.
func rowSummary(r RowSpec) string {
	if s := r.CollapsedSummary(); s != "" {
		return firstLine(s, 160)
	}
	step := r.Step
	if step.Type == protocol.SessionEventTypeToolCall || step.Type == protocol.SessionEventTypeToolResult {
		if a := r.ArgSummary(); a != "" {
			return a
		}
	}
	return firstLine(StepText(step), 160)
}

func (c *viewCtl) renderList() {
	p := c.p
	if c.listScroll != nil && c.props.HasMore && c.props.OnLoadOlder != nil {
		myui.Effect(func() {
			y := c.listScroll.Y()
			maxY := c.listScroll.MaxY()
			if c.props.LoadingMore || maxY <= 0 || y < maxY-120 {
				return
			}
			c.props.OnLoadOlder()
		})
	}
	myui.ScrollView().Label("trajectory-list").TrackScroll(c.listScroll).Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8)).Children(func() {
			myui.Dynamic(func() {
				gs := c.groups.Get()
				collapsed := c.collapsed.Get()
				filtered := c.filtered.Get()
				if len(gs) == 0 {
					text := "No steps yet"
					if filtered {
						text = "No steps match the current filter"
					}
					label(text, 12, 400, p.Muted).Label("trajectory-empty").Style(style.Padding(16))
					return
				}
				for _, g := range gs {
					c.renderGroup(g, collapsed[g.Key] && !filtered)
				}
			})
		})
	})
}

func (c *viewCtl) renderGroup(g RunGroup, folded bool) {
	p := c.p
	key := g.Key
	myui.Column().Label("trajectory-group-"+key).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
	).Children(func() {
		myui.ButtonBase().Label("trajectory-run-"+key).Style(
			style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(32), style.Align(style.Center),
			style.Gap(8), style.PaddingX(12), style.Background(p.Side), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() { c.toggleRun(key) }).Children(func() {
			if folded {
				design.Icon("expand", 10, p.Muted)
			} else {
				design.Icon("collapseAll", 10, p.Muted)
			}
			switch {
			case g.Live:
				design.StatusDot(7, p.Water)
			case g.HasError:
				design.Icon("cross", 12, p.Berry)
			default:
				design.Icon("check", 12, p.OkInk)
			}
			label(g.Label, 11, 600, p.Ink)
			if g.Summary != "" {
				labelGrow(g.Summary, 11, 400, p.Muted).Label("trajectory-run-summary-" + key)
			} else {
				myui.Spacer()
			}
			meta := fmt.Sprintf("%s · %s", lblStepsN(int64(g.StepsCount)), SecondsText(g.TookMs))
			if g.ToolsCount > 0 {
				meta += fmt.Sprintf(" · %d tools", g.ToolsCount)
			}
			if g.TokensIn+g.TokensOut > 0 {
				meta += " · " + FormatCompactTokens(g.TokensIn) + "/" + FormatCompactTokens(g.TokensOut)
			}
			col := p.Faint
			if g.Live {
				col = p.Water
				meta += " · live"
			} else if g.HasError {
				col = p.Berry
			}
			myui.Text(meta).Style(append(sans(10, 400, col), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))...)
		})
		if !folded {
			for i, r := range g.Rows {
				c.renderStep(r, i < len(g.Rows)-1)
			}
		}
	})
}

func (c *viewCtl) renderStep(r RowSpec, divider bool) {
	p, st := c.p, c.st
	step := r.Step
	seq := step.Seq
	tone := StepToneOf(step)
	badge := StepKindBadge(step)
	bw := float32(0)
	if divider {
		bw = 1
	}
	selected := func() bool { return st.Selected.Get() == seq }
	thread := step.Under != nil
	myui.Column().Label(fmt.Sprintf("trajectory-row-%d", seq)).Style(
		style.Width(style.Percent(100)), style.MinWidth(0),
		style.BorderWidth(0, 0, bw, 0), style.BorderColor(p.Line.Alpha(0.45)),
		style.Background(func() style.Color {
			if selected() {
				return p.Selected
			}
			return style.Transparent
		}),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center)).Children(func() {
			myui.ButtonBase().Label(fmt.Sprintf("trajectory-step-%d", seq)).Style(
				style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Height(28), style.Align(style.Center),
				style.Gap(8), style.PaddingLeft(func() float32 {
					if thread {
						return 24
					}
					return 12
				}()), style.PaddingRight(4), style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
			).OnClick(func() { c.selectStep(seq) }).Children(func() {
				design.Icon(badge.Icon, 12, toneFg(p, tone))
				pill(r.Tag, toneBg(p, tone), toneFg(p, tone))
				if n := r.ToolName(); n != "" && step.Type == protocol.SessionEventTypeToolCall {
					label(n, 11, 600, p.Ink).Style(style.NoShrink(true))
				}
				col := p.Ink
				if IsErrorStep(step) {
					col = p.Berry
				} else if step.Type == protocol.SessionEventTypeAssistantThinking {
					col = p.Muted
				}
				labelGrow(rowSummary(r), 11, 400, col)
				if rs := r.ResultSummary(); rs != "" {
					myui.Text(rs).Style(append(monoAttrs(10, 400, toneFg(p, resultTone(r, rs))), style.SingleLine(true), style.NoShrink(true))...)
				}
				if tok := CompactTokenBadge(step); tok != "" {
					label(tok, 10, 400, p.Faint)
				}
				if r.HasTiming {
					myui.Text(SecondsText(r.DurationMs)).Style(append(sans(10, 400, p.Faint), style.SingleLine(true), style.NoShrink(true), style.FontFeatures("tnum"))...)
				}
			})
			c.renderRowActions(r)
		})
		myui.Show(func() bool { return st.Expanded.Get()[seq] }, func() { c.renderRowDetail(r) })
	})
}

func (c *viewCtl) renderRowActions(r RowSpec) {
	p, seq := c.p, r.Step.Seq
	isOpen := func() bool { return c.st.Expanded.Get()[seq] }
	myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(2), style.PaddingRight(8)).Children(func() {
		inspectorIconBtn(p, fmt.Sprintf("trajectory-expand-%d", seq), "Expand", func() string {
			if isOpen() {
				return "collapseAll"
			}
			return "expand"
		}, false, func() { c.toggleRow(seq) })
		isCopied := c.copier.is(fmt.Sprintf("row-%d", seq))
		inspectorIconBtn(p, fmt.Sprintf("trajectory-copy-%d", seq), "Copy detail", func() string {
			if isCopied() {
				return "check"
			}
			return "copy"
		}, false, func() { c.copier.copy(fmt.Sprintf("row-%d", seq), CopyTextOfStep(r)) })
		if r.Markable {
			inspectorIconBtn(p, fmt.Sprintf("trajectory-mark-%d", seq), "Mark wrong", staticIcon("warn"), false, func() { c.openMarkWrong(seq) })
		}
	})
}

func (c *viewCtl) renderRowDetail(r RowSpec) {
	p := c.p
	step := r.Step
	myui.Column().Label(fmt.Sprintf("trajectory-detail-%d", step.Seq)).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.PaddingLeft(34), style.PaddingRight(12), style.PaddingBottom(8),
	).Children(func() {
		if t := strings.TrimSpace(StepText(step)); t != "" {
			body(ClampPreview(t, SummaryPreviewMaxLines).Text, 11, p.Ink)
		}
		if in := r.PayloadText(); in != "" {
			codeBox(p).Children(func() { monoBody(ClampPreview(in, SummaryPreviewMaxLines).Text, 10, p.Ink) })
		}
		if out := r.ResultText(); out != "" {
			terminalBlock(p, out, 12)
		}
	})
}

// StepInspectorProps configures the right-hand step inspector drawer.
type StepInspectorProps struct {
	Row        RowSpec
	GroupLabel string
	// Live is true while the owning run is still running (an unfinished tool call shows "Running").
	Live       bool
	SessionCwd string
	HasPrev    bool
	HasNext    bool
	// Tab is the active tab; nil makes the inspector own it. A tab without content for the
	// current step falls back to Summary.
	Tab         *myui.Signal[InspectorTab]
	ScrollState *myui.ScrollState

	OnPrev  func()
	OnNext  func()
	OnClose func()
	// OnCopy receives text to copy; nil writes to the window clipboard.
	OnCopy func(text string)
	// OnOpenFile / OnOpenDiff receive the target path already resolved against SessionCwd.
	OnOpenFile func(path string, line int64)
	OnOpenDiff func(path string)
	// OnMarkWrong shows the Mark Wrong button for markable rows.
	OnMarkWrong func(seq int64)
}

type inspectorStatus struct {
	label string
	tone  StepTone
}

func inspectorStatusOf(row RowSpec, live bool) inspectorStatus {
	switch {
	case IsErrorStep(row.Step):
		return inspectorStatus{"Failed", ToneBad}
	case row.Step.Type == protocol.SessionEventTypeToolCall:
		if row.Step.Ok == nil {
			if live {
				return inspectorStatus{lblRunning(), ToneWater}
			}
			return inspectorStatus{"Interrupted", ToneMuted}
		}
	}
	return inspectorStatus{"OK", ToneLeaf}
}

// InspectorHasContent reports whether tab has something to show for row.
func InspectorHasContent(row RowSpec, tab InspectorTab) bool {
	switch tab {
	case InspectorPayload:
		return row.PayloadText() != ""
	case InspectorResult:
		return row.ResultText() != "" || strings.TrimSpace(StepText(row.Step)) != ""
	}
	return true
}

func resultTone(row RowSpec, summary string) StepTone {
	switch {
	case IsErrorStep(row.Step):
		return ToneBad
	case strings.HasPrefix(summary, "+0 "):
		return ToneWheat
	case strings.HasPrefix(summary, "+"), strings.HasPrefix(summary, "created"),
		strings.HasPrefix(summary, "test result: ok"), strings.HasPrefix(summary, "PASS "):
		return ToneLeaf
	}
	return ToneMuted
}

func inspectorIconBtn(p design.Palette, id, tip string, icon func() string, disabled bool, onClick func()) myui.Element {
	el := myui.ButtonBase().Label(id).Tooltip(tip).Style(
		style.Width(22), style.Height(22), style.NoShrink(true),
		style.Align(style.Center), style.Justify(style.Center),
		style.Radius(design.DefaultRadii.SM), style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	)
	el.Disabled(disabled)
	el.OnClick(onClick)
	return el.Children(func() {
		myui.Dynamic(func() { design.Icon(icon(), 12, p.Muted) })
	})
}

func staticIcon(name string) func() string { return func() string { return name } }

// codeSection is a titled, copyable monospace/prose block.
func codeSection(p design.Palette, cp *copier, title, text string, mono bool, copyID, copyKey, copyText string) {
	myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
			label(title, 10, 600, p.Muted)
			isCopied := cp.is(copyKey)
			inspectorIconBtn(p, copyID, lblCopy(), func() string {
				if isCopied() {
					return "check"
				}
				return "copy"
			}, false, func() { cp.copy(copyKey, copyText) })
		})
		codeBox(p).Children(func() {
			if mono {
				monoBody(text, 10, p.Ink).Label(copyID + "-text")
			} else {
				body(text, 11, p.Ink).Label(copyID + "-text")
			}
		})
	})
}

func metaRow(p design.Palette, key string, id string, valueFn func() myui.Element) {
	myui.Row().Label(id).Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
		label(key, 10, 400, p.Muted).Style(style.NoShrink(true))
		valueFn()
	})
}

// StepInspector renders the Summary/Payload/Result drawer for one step: kind + token/duration
// pills, file targets resolved against the session cwd, Copy Detail and Mark Wrong.
func StepInspector(p design.Palette, props StepInspectorProps) {
	row := props.Row
	tab := props.Tab
	if tab == nil {
		tab = myui.NewSignal(InspectorSummary)
	}
	cp := newCopier(props.OnCopy)
	badge := StepKindBadge(row.Step)
	tone := StepToneOf(row.Step)
	status := inspectorStatusOf(row, props.Live)
	primary := strings.TrimSpace(StepText(row.Step))
	payload := row.PayloadText()
	result := row.ResultText()
	effective := func() InspectorTab {
		t := tab.Get()
		if !InspectorHasContent(row, t) {
			return InspectorSummary
		}
		return t
	}
	metaLine := fmt.Sprintf("Step #%d", row.Step.Seq)
	if props.GroupLabel != "" {
		metaLine = props.GroupLabel + " · " + metaLine
	}
	target := row.Target()
	fireClick := func(f func()) func() {
		return func() {
			if f != nil {
				f()
			}
		}
	}

	myui.Column().Label("trajectory-inspector").Style(
		style.Width(384), style.MaxWidth(style.Percent(46)), style.MinHeight(0), style.NoShrink(true),
		style.Overflow(style.Clip), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(
			style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center), style.Justify(style.SpaceBetween),
			style.Gap(8), style.PaddingX(12), style.PaddingY(6), style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Row().Label("trajectory-inspector-kind").Style(
					style.NoShrink(true), style.Align(style.Center), style.Gap(4), style.PaddingX(6), style.PaddingY(2),
					style.Radius(design.DefaultRadii.SM), style.Background(toneBg(p, tone)),
				).Children(func() {
					design.Icon(badge.Icon, 10, toneFg(p, tone))
					label(badge.Label, 10, 600, toneFg(p, tone))
				})
				labelGrow(metaLine, 10, 500, p.Muted).Label("trajectory-inspector-meta")
			})
			myui.Row().Style(style.NoShrink(true), style.Align(style.Center), style.Gap(2)).Children(func() {
				if target != nil && props.OnOpenFile != nil {
					path := ResolveTargetPath(target.Path, props.SessionCwd)
					var line int64
					if target.Line != nil {
						line = *target.Line
					}
					inspectorIconBtn(p, "trajectory-inspector-open-file", "Open file", staticIcon("file"), false, func() { props.OnOpenFile(path, line) })
				}
				if target != nil && target.CanDiff && props.OnOpenDiff != nil {
					path := ResolveTargetPath(target.Path, props.SessionCwd)
					inspectorIconBtn(p, "trajectory-inspector-open-diff", "Open diff", staticIcon("diff"), false, func() { props.OnOpenDiff(path) })
				}
				inspectorIconBtn(p, "trajectory-inspector-prev", "Previous step", staticIcon("moveUp"), !props.HasPrev, fireClick(props.OnPrev))
				inspectorIconBtn(p, "trajectory-inspector-next", "Next step", staticIcon("moveDown"), !props.HasNext, fireClick(props.OnNext))
				copiedAll := cp.is("all")
				inspectorIconBtn(p, "trajectory-inspector-copy", "Copy detail", func() string {
					if copiedAll() {
						return "check"
					}
					return "copy"
				}, false, func() { cp.copy("all", CopyTextOfStep(row)) })
				if row.Markable && props.OnMarkWrong != nil {
					seq := row.Step.Seq
					inspectorIconBtn(p, "trajectory-inspector-mark", "Mark wrong", staticIcon("warn"), false, func() { props.OnMarkWrong(seq) })
				}
				inspectorIconBtn(p, "trajectory-inspector-close", lblClose(), staticIcon("close"), false, fireClick(props.OnClose))
			})
		})

		myui.Row().Label("trajectory-inspector-tabs").Style(
			style.Width(style.Percent(100)), style.NoShrink(true), style.Align(style.Center), style.Gap(4),
			style.PaddingX(12), style.PaddingTop(4), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line),
		).Children(func() {
			for _, t := range InspectorTabs {
				inspectorTab(p, t, InspectorHasContent(row, t), effective, tab)
			}
		})

		bodySV := myui.ScrollView().Label("trajectory-inspector-body")
		if props.ScrollState != nil {
			bodySV = bodySV.TrackScroll(props.ScrollState)
		}
		bodySV.Style(style.Grow(1), style.MinHeight(0), style.Padding(12), style.Gap(10)).Children(func() {
			myui.Show(func() bool { return effective() == InspectorSummary }, func() {
				inspectorSummaryBody(p, cp, props, status, primary, payload, result, badge.Label)
			})
			myui.Show(func() bool { return effective() == InspectorPayload }, func() {
				if payload != "" {
					codeSection(p, cp, lblPayload(), ClampFullText(payload), true, "trajectory-inspector-copy-payload-tab", "payload", payload)
				} else {
					label("Nothing to show", 11, 400, p.Muted)
				}
			})
			myui.Show(func() bool { return effective() == InspectorResult }, func() {
				text, mono := result, true
				if text == "" {
					text, mono = primary, false
				}
				if text != "" {
					codeSection(p, cp, lblResult(), ClampFullText(text), mono, "trajectory-inspector-copy-result-tab", "result", text)
				} else {
					label("Nothing to show", 11, 400, p.Muted)
				}
			})
		})
	})
}

func inspectorTab(p design.Palette, t InspectorTab, hasContent bool, effective func() InspectorTab, tab *myui.Signal[InspectorTab]) {
	active := func() bool { return effective() == t }
	myui.ButtonBase().Label("trajectory-inspector-tab-"+string(t)).Style(
		style.PaddingX(8), style.PaddingTop(4), style.PaddingBottom(6),
		style.Cursor(style.CursorPointer),
		style.Opacity(func() float32 {
			if hasContent {
				return 1
			}
			return 0.5
		}()),
		style.BorderWidth(0, 0, 2, 0),
		style.BorderColor(func() style.Color {
			if active() {
				return p.Accent
			}
			return style.Transparent
		}),
		style.Hover(style.BorderColor(p.Line)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() { tab.Set(t) }).Children(func() {
		design.Text(lblInspectorTab(t), design.RoleCaption, p, style.TextColor(func() style.Color {
			if active() {
				return p.Ink
			}
			return p.Muted
		}), style.SingleLine(true), style.FontWeight(func() style.Weight {
			if active() {
				return 500
			}
			return 400
		}))
	})
}

func inspectorSummaryBody(p design.Palette, cp *copier, props StepInspectorProps, status inspectorStatus, primary, payload, result, badgeLabel string) {
	row := props.Row
	myui.Column().Label("trajectory-inspector-facts").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.Padding(8, 10, 8, 10),
		style.Radius(design.DefaultRadii.MD), style.Background(p.Side),
		style.BorderWidth(1), style.BorderColor(p.Line),
	).Children(func() {
		metaRow(p, "Status", "trajectory-inspector-status", func() myui.Element {
			return label(status.label, 10, 500, toneFg(p, status.tone))
		})
		if row.Step.Type == protocol.SessionEventTypeToolCall {
			if name := row.ToolName(); name != "" {
				metaRow(p, "Tool", "trajectory-inspector-tool", func() myui.Element {
					return myui.Text(name).Style(append(monoAttrs(10, 600, p.Ink), style.SingleLine(true))...)
				})
			}
		}
		if a := row.ArgSummary(); a != "" {
			metaRow(p, lblInput(), "trajectory-inspector-arg", func() myui.Element {
				return myui.Text(a).Style(append(monoAttrs(10, 400, p.Ink), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
		if row.HasTiming {
			metaRow(p, "Timing", "trajectory-inspector-duration", func() myui.Element {
				return label(SecondsText(row.DurationMs), 10, 500, p.Ink)
			})
		}
		if tok := CompactTokenBadge(row.Step); tok != "" {
			metaRow(p, "Tokens", "trajectory-inspector-tokens", func() myui.Element {
				return label(tok, 10, 400, p.Ink)
			})
		}
		if rs := row.ResultSummary(); rs != "" {
			metaRow(p, lblResult(), "trajectory-inspector-result-summary", func() myui.Element {
				return myui.Text(rs).Style(append(monoAttrs(10, 400, toneFg(p, resultTone(row, rs))), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
		if t := row.Target(); t != nil {
			metaRow(p, "File", "trajectory-inspector-target", func() myui.Element {
				full := ResolveTargetPath(t.Path, props.SessionCwd)
				if t.Line != nil {
					full = fmt.Sprintf("%s:%d", full, *t.Line)
				}
				return myui.Text(full).Style(append(monoAttrs(10, 400, p.Ink), style.SingleLine(true), style.MinWidth(0))...)
			})
		}
	})
	if primary != "" {
		codeSection(p, cp, badgeLabel, ClampPreview(primary, SummaryPreviewMaxLines).Text, false, "trajectory-inspector-copy-body", "body", primary)
	}
	if payload != "" {
		codeSection(p, cp, lblPayload(), ClampPreview(payload, SummaryPreviewMaxLines).Text, true, "trajectory-inspector-copy-payload", "payload-s", payload)
	}
	if result != "" {
		codeSection(p, cp, lblResult(), ClampPreview(result, SummaryPreviewMaxLines).Text, true, "trajectory-inspector-copy-result", "result-s", result)
	}
}
