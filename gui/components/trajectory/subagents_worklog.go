package trajectory

import (
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/core/trajectory"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// SubagentProgressProps configures the nested subagent thread list of one run.
type SubagentProgressProps struct {
	Session  string
	Progress SubagentSummary
	NowMs    int64
	// Opened lists the thread keys (ThreadView.Key) that start expanded.
	Opened map[string]bool
	// OnToggleThread is the expand/inspect callback: it fires with the thread id and its new open state.
	OnToggleThread func(threadID string, open bool)
	// RenderThreadLog fills the expanded body of a thread (pages mount a WorkLog of that thread's steps).
	RenderThreadLog func(threadID string)
}

func statusTone(s ThreadStatus) StepTone {
	switch s {
	case ThreadRunning, ThreadPendingInit:
		if s == ThreadPendingInit {
			return ToneWheat
		}
		return ToneWater
	case ThreadInterrupted:
		return ToneWheat
	case ThreadCompleted:
		return ToneLeaf
	case ThreadErrored:
		return ToneBad
	}
	return ToneMuted
}

func statusGlyph(s ThreadStatus) string {
	switch s {
	case ThreadCompleted:
		return "check"
	case ThreadErrored:
		return "cross"
	case ThreadInterrupted:
		return "warn"
	}
	return ""
}

// AgoText renders a coarse relative time (`5s ago`, `3m ago`).
func AgoText(nowMs, atMs int64) string {
	d := max(0, nowMs-atMs) / 1000
	switch {
	case d < 5:
		return "just now"
	case d < 60:
		return fmt.Sprintf("%ds ago", d)
	case d < 3600:
		return fmt.Sprintf("%dm ago", d/60)
	case d < 86400:
		return fmt.Sprintf("%dh ago", d/3600)
	}
	return fmt.Sprintf("%dd ago", d/86400)
}

func stepStatusLabel(s protocol.SubagentStepStatus) string {
	switch s {
	case protocol.SubagentStepStatusCompleted:
		return "Done"
	case protocol.SubagentStepStatusInProgress:
		return "In progress"
	}
	return "Pending"
}

// SubagentProgress renders nested subagent threads with status badges, a step checklist and an
// expand/inspect callback.
func SubagentProgress(p design.Palette, props SubagentProgressProps) {
	view := DescribeSubagents(props.Progress)
	myui.Column().Label("subagent-progress").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.PaddingY(8)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			label("Subagents", 13, 600, p.Ink)
			design.CountPill(fmt.Sprintf("%d", len(view.Threads)), false, p)
		})
		if at := props.Progress.DisconnectedAt; at != nil {
			subagentBanner(p, "subagent-disconnected", "warn", fmt.Sprintf("Disconnected %s", AgoText(props.NowMs, *at)), p.WarnSoft, p.WarnInk)
		}
		for _, w := range view.Waits {
			subagentBanner(p, "subagent-wait", "wait", w.Text, p.InfoSoft, p.Water)
		}
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
			for _, th := range view.Threads {
				subagentThread(p, props, view, th)
			}
		})
	})
}

func subagentBanner(p design.Palette, id, icon, text string, bg, fg style.Color) {
	myui.Row().Label(id).Style(
		style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8), style.PaddingX(10), style.PaddingY(6),
		style.Radius(design.DefaultRadii.MD), style.Background(bg),
	).Children(func() {
		design.Icon(icon, 12, fg)
		myui.Text(text).Style(append(sans(11, 500, fg), style.Grow(1), style.MinWidth(0))...)
	})
}

func subagentThread(p design.Palette, props SubagentProgressProps, view SubagentView, th ThreadView) {
	id := th.Thread.ThreadId
	key := th.Key(props.Session, props.Progress.Run)
	open := myui.NewSignal(props.Opened[key])
	tone := statusTone(th.Status)
	myui.Column().Label("subagent-thread-"+id).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.MarginLeft(float32(th.Depth)*14),
		style.Radius(design.DefaultRadii.LG), style.Background(p.Elevated),
		style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
	).Children(func() {
		myui.ButtonBase().Label("subagent-toggle-"+id).Style(
			style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Gap(2), style.Padding(8, 10, 8, 10),
			style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() {
			next := !open.Peek()
			open.Set(next)
			if props.OnToggleThread != nil {
				props.OnToggleThread(id, next)
			}
		}).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
				myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					if g := statusGlyph(th.Status); g != "" {
						design.Icon(g, 12, toneFg(p, tone))
					} else {
						design.StatusDot(7, toneBar(p, tone))
					}
				})
				labelGrow(th.Name, 12, 500, p.Ink)
				if th.StepsTotal > 0 {
					label(fmt.Sprintf("%d/%d", th.StepsDone, th.StepsTotal), 10, 400, p.Muted).Label("subagent-progress-" + id)
				}
				pill(th.Status.Label(), toneBg(p, tone), toneFg(p, tone)).Label("subagent-status-" + id)
				label(AgoText(props.NowMs, th.Thread.UpdatedAt), 10, 400, p.Faint)
			})
			if th.Activity != "" || th.Parent != "" {
				myui.Column().Style(style.Width(style.Percent(100)), style.PaddingLeft(22), style.Gap(2)).Children(func() {
					if th.Activity != "" {
						col := p.Muted
						switch th.Status {
						case ThreadErrored:
							col = p.Berry
						case ThreadRunning:
							col = p.Ink
						}
						myui.Text(th.Activity).Style(append(sans(11, 400, col), style.MinWidth(0), style.MaxLines(2))...).Label("subagent-activity-" + id)
					}
					if th.Parent != "" {
						label("Created by "+view.Name(th.Parent), 10, 400, p.Faint)
					}
				})
			}
		})
		myui.Show(open, func() {
			myui.Column().Label("subagent-body-"+id).Style(
				style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8), style.Padding(8, 10, 8, 22),
				style.Background(p.Side), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
			).Children(func() {
				if th.StepsTotal > 0 {
					subagentSteps(p, th)
				}
				if props.RenderThreadLog != nil {
					props.RenderThreadLog(id)
				}
			})
		})
	})
}

func subagentSteps(p design.Palette, th ThreadView) {
	myui.Column().Label("subagent-steps").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
			label("Steps", 11, 600, p.Muted)
			label(fmt.Sprintf("%d/%d", th.StepsDone, th.StepsTotal), 10, 400, p.Faint)
		})
		for i, st := range *th.Thread.Steps {
			myui.Row().Label(fmt.Sprintf("subagent-step-%s-%d", th.Thread.ThreadId, i)).Style(style.Width(style.Percent(100)), style.Gap(8), style.PaddingY(2)).Children(func() {
				myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					switch st.Status {
					case protocol.SubagentStepStatusCompleted:
						design.Icon("check", 12, p.OkInk)
					case protocol.SubagentStepStatusInProgress:
						design.StatusDot(6, p.Water)
					default:
						design.StatusDot(6, p.Idle)
					}
				})
				col := p.Faint
				switch st.Status {
				case protocol.SubagentStepStatusCompleted:
					col = p.OkInk
				case protocol.SubagentStepStatusInProgress:
					col = p.Water
				}
				label(stepStatusLabel(st.Status), 11, 500, col).Style(style.MinWidth(64), style.NoShrink(true))
				txtCol := p.Ink
				if st.Status == protocol.SubagentStepStatusCompleted {
					txtCol = p.Muted
				}
				myui.Text(st.Step).Style(append(sans(11, 400, txtCol), style.Grow(1), style.MinWidth(0))...)
			})
		}
	})
}

// ---------------------------------------------------------------------------
// WorkLog / RunSteps: compact expandable per-run step trace (also reusable in issue activity).
// ---------------------------------------------------------------------------

// AnswerOf returns the last top-level assistant message of a run.
func AnswerOf(r protocol.TrajectoryRunView) (protocol.SessionEvent, bool) {
	for _, s := range slices.Backward(r.Steps) {
		if s.Type == protocol.SessionEventTypeAssistantMessage && s.Under == nil {
			return s, true
		}
	}
	return protocol.SessionEvent{}, false
}

// ToolChip is one tool name used in a run, flagged when any of its calls failed.
type ToolChip struct {
	Name   string
	Failed bool
}

// RunToolsSummary lists up to limit distinct tool names in first-use order.
func RunToolsSummary(steps []protocol.SessionEvent, limit int) []ToolChip {
	var out []ToolChip
	idx := map[string]int{}
	for _, s := range steps {
		if s.Type != protocol.SessionEventTypeToolCall || s.Tool == nil || strings.TrimSpace(*s.Tool) == "" {
			continue
		}
		name := strings.TrimSpace(*s.Tool)
		i, ok := idx[name]
		if !ok {
			i = len(out)
			idx[name] = i
			out = append(out, ToolChip{Name: name})
		}
		if s.Ok != nil && !*s.Ok {
			out[i].Failed = true
		}
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// RunLabel is the folded one-line label of a run's steps ("" when the run has no steps).
func RunLabel(steps []protocol.SessionEvent, orchestrator bool) string {
	if len(steps) == 0 {
		return ""
	}
	took := SecondsText(max(0, steps[len(steps)-1].Time-steps[0].Time))
	who := "Worked"
	if orchestrator {
		who = "Orchestrated"
	}
	return fmt.Sprintf("%s · %s · %s", who, lblStepsN(int64(len(steps))), took)
}

// WorkLogProps configures WorkLog.
type WorkLogProps struct {
	Steps []protocol.SessionEvent
	// Trajectory supplies runs, per-step meta and durations; nil derives them from Steps.
	Trajectory  *protocol.SessionTrajectoryProjection
	NowMs       int64
	Working     bool
	ScrollState *myui.ScrollState
	// OnSelectStep fires when a step row is clicked (open it in the StepInspector).
	OnSelectStep func(seq int64)
}

func workLogProjection(props WorkLogProps) protocol.SessionTrajectoryProjection {
	if props.Trajectory != nil {
		return *props.Trajectory
	}
	return ProjectEvents(props.Steps, props.NowMs)
}

// WorkLog renders each run as a foldable card: header, asked text, time bar and step rows. The
// newest run starts open; older runs fold down to their answer.
func WorkLog(p design.Palette, props WorkLogProps) {
	proj := workLogProjection(props)
	meta := metaIndex(proj)
	durs := durationIndex(proj)
	wlSV := myui.ScrollView().Label("worklog")
	if props.ScrollState != nil {
		wlSV = wlSV.TrackScroll(props.ScrollState)
	}
	wlSV.Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0), style.MinWidth(0)).Children(func() {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
			for i, run := range proj.Runs {
				runFold(p, props, run, i, i == len(proj.Runs)-1, meta, durs)
			}
		})
	})
}

func runRows(run protocol.TrajectoryRunView, meta map[int64]protocol.TrajectoryStepMeta, durs map[int64]int64, steps []protocol.SessionEvent) []RowSpec {
	rows := make([]RowSpec, 0, len(steps))
	for _, s := range steps {
		m, hasMeta := meta[s.Seq]
		d, hasD := durs[s.Seq]
		rows = append(rows, RowSpec{Step: s, Tag: StepKindBadge(s).Label, Meta: m, HasMeta: hasMeta, DurationMs: d, HasTiming: hasD})
	}
	return rows
}

func runFold(p design.Palette, props WorkLogProps, run protocol.TrajectoryRunView, idx int, last bool, meta map[int64]protocol.TrajectoryStepMeta, durs map[int64]int64) {
	live := props.Working && last
	open := myui.NewSignal(last)
	all := allSteps(run)
	hasError := slicesAnyError(run.Steps)
	took := run.Summary.ModelMs + run.Summary.ToolMs
	if len(all) > 0 && (live || took == 0) {
		end := all[len(all)-1].Time
		if live && props.NowMs > 0 {
			end = props.NowMs
		}
		took = max(0, end-all[0].Time)
	}
	answer, hasAnswer := AnswerOf(run)
	id := fmt.Sprintf("%d", idx)
	myui.Column().Label("run-"+id).Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(design.DefaultRadii.LG),
		style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
	).Children(func() {
		myui.ButtonBase().Label("run-fold-"+id).Style(
			style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(32), style.Align(style.Center),
			style.Gap(8), style.PaddingX(12), style.Background(p.Side), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			myui.Dynamic(func() {
				if open.Get() {
					design.Icon("collapseAll", 10, p.Muted)
				} else {
					design.Icon("expand", 10, p.Muted)
				}
			})
			switch {
			case live:
				design.StatusDot(7, p.Water)
			case hasError:
				design.Icon("cross", 12, p.Berry)
			default:
				design.Icon("check", 12, p.OkInk)
			}
			label(lblRunN(idx+1), 11, 600, p.Ink)
			tail := fmt.Sprintf("%s · %s", lblStepsN(int64(len(run.Steps))), SecondsText(took))
			col := p.Muted
			if live {
				tail += " · live"
				col = p.Water
			} else if hasError {
				col = p.Berry
			}
			labelGrow(tail, 10, 400, col).Label("run-summary-" + id)
			if run.Asked != nil {
				label(AgoText(props.NowMs, run.Asked.Time), 10, 400, p.Faint)
			}
		})
		if run.Asked != nil {
			myui.Box().Label("run-asked-"+id).Style(
				style.Width(style.Percent(100)), style.PaddingX(12), style.PaddingY(6), style.Background(p.WarnSoft.Alpha(0.5)),
			).Children(func() {
				myui.Text(run.Asked.Text).Style(append(sans(11, 400, p.Ink), style.MinWidth(0), style.MaxLines(4))...)
			})
		}
		if len(run.Steps) > 0 {
			runTimeBar(p, id, run, durs)
		}
		myui.Show(open, func() {
			workLogRows(p, props, runRows(run, meta, durs, run.Steps), "run-step")
		}, func() {
			if hasAnswer {
				workLogRows(p, props, runRows(run, meta, durs, []protocol.SessionEvent{answer}), "run-answer")
			}
			if len(run.Steps) > 1 || (len(run.Steps) == 1 && !hasAnswer) {
				myui.ButtonBase().Label("run-see-"+id).Style(
					style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6),
					style.PaddingX(12), style.PaddingY(6), style.Background(p.Side), style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).OnClick(func() { open.Set(true) }).Children(func() {
					design.Icon("expand", 10, p.Muted)
					label(fmt.Sprintf("See all %d steps", len(run.Steps)), 11, 400, p.Muted)
				})
			}
		})
	})
}

func slicesAnyError(steps []protocol.SessionEvent) bool {
	return slices.ContainsFunc(steps, IsErrorStep)
}

// runTimeBar draws one proportional segment per timed step, coloured by step tone.
func runTimeBar(p design.Palette, id string, run protocol.TrajectoryRunView, durs map[int64]int64) {
	myui.Row().Label("run-timebar-"+id).Style(
		style.Width(style.Percent(100)), style.Height(6), style.Gap(1), style.Radius(3), style.Overflow(style.Clip),
		style.Background(p.Line), style.MarginX(12), style.MarginY(6),
	).Children(func() {
		for _, s := range run.Steps {
			if d := durs[s.Seq]; d > 0 {
				myui.Box().Style(style.Grow(float32(d)), style.Height(style.Percent(100)), style.Background(toneBar(p, StepToneOf(s))))
			}
		}
	})
}

func workLogRows(p design.Palette, props WorkLogProps, rows []RowSpec, prefix string) {
	for i, r := range rows {
		myui.Box().Style(style.Width(style.Percent(100)), style.MinWidth(0),
			style.BorderWidth(0, 0, func() float32 {
				if i < len(rows)-1 {
					return 1
				}
				return 0
			}(), 0), style.BorderColor(p.Line.Alpha(0.45)),
		).Children(func() {
			WorkLogStep(p, WorkLogStepProps{Row: r, TestID: fmt.Sprintf("%s-%d", prefix, r.Step.Seq), NowMs: props.NowMs, OnSelect: props.OnSelectStep})
		})
	}
}

// WorkLogStepProps configures one compact step line.
type WorkLogStepProps struct {
	Row    RowSpec
	TestID string
	NowMs  int64
	// OnSelect fires with the step seq when the row is clicked.
	OnSelect func(seq int64)
}

// WorkLogStep renders one compact step line: icon, headline, tool/duration/token pills; tool
// steps expand to the formatted input and ANSI-aware terminal output.
func WorkLogStep(p design.Palette, props WorkLogStepProps) {
	row := props.Row
	step := row.Step
	tone := StepToneOf(step)
	open := myui.NewSignal(false)
	headline := row.CollapsedSummary()
	var details trajectory.ToolDetails
	isTool := step.Type == protocol.SessionEventTypeToolCall || step.Type == protocol.SessionEventTypeToolResult
	if isTool {
		details = trajectory.FormatToolDetails(&step)
		if headline == "" {
			headline = details.Headline
		}
	}
	if headline == "" {
		headline = strings.TrimSpace(StepText(step))
	}
	bg := style.Transparent
	switch step.Type {
	case protocol.SessionEventTypeLlmRetry:
		bg = p.WarnSoft
	case protocol.SessionEventTypeRunError:
		bg = p.BadSoft
	case protocol.SessionEventTypeLlmUsage:
		bg = p.Hover
	}
	maxLines := 6
	if step.Type == protocol.SessionEventTypeAssistantThinking {
		maxLines = 3
	}
	expandable := isTool && (details.FormattedInput != "" || row.ResultText() != "")
	id := props.TestID
	if id == "" {
		id = fmt.Sprintf("worklog-step-%d", step.Seq)
	}
	myui.Column().Label(id).Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Background(bg)).Children(func() {
		myui.ButtonBase().Label(id+"-head").Style(
			style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.PaddingX(12), style.PaddingY(6), style.Gap(8),
			style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() {
			if expandable {
				open.Set(!open.Peek())
			}
			if props.OnSelect != nil {
				props.OnSelect(step.Seq)
			}
		}).Children(func() {
			myui.Box().Style(style.Width(14), style.Height(14), style.NoShrink(true), style.MarginTop(1)).Children(func() {
				design.Icon(StepIcon(step), 12, toneFg(p, tone))
			})
			col := p.Ink
			if step.Type == protocol.SessionEventTypeAssistantThinking {
				col = p.Muted
			} else if IsErrorStep(step) {
				col = p.Berry
			}
			myui.Text(headline).Style(append(sans(11, 400, col), style.Grow(1), style.MinWidth(0), style.MaxLines(maxLines))...)
			if n := row.ToolName(); n != "" && step.Type == protocol.SessionEventTypeToolCall {
				pill(n, p.Hover, p.Muted)
			}
			if tok := CompactTokenBadge(step); tok != "" {
				label(tok, 10, 400, p.Faint)
			}
			if row.HasTiming {
				label(SecondsText(row.DurationMs), 10, 400, p.Faint)
			}
		})
		myui.Show(open, func() {
			myui.Column().Label(id+"-detail").Style(style.Width(style.Percent(100)), style.PaddingLeft(34), style.PaddingRight(12), style.PaddingBottom(8), style.Gap(6)).Children(func() {
				if details.FormattedInput != "" {
					codeBox(p).Children(func() { monoBody(ClampPreview(details.FormattedInput, SummaryPreviewMaxLines).Text, 10, p.Ink) })
				}
				if out := row.ResultText(); out != "" {
					terminalBlock(p, out, 12)
				}
			})
		})
	})
}

// terminalBlock renders the last keep lines of raw output with ANSI colours/weights resolved.
func terminalBlock(p design.Palette, raw string, keep int) {
	lines, hidden := trajectory.TerminalLines(raw, keep)
	codeBox(p).Style(style.Gap(1)).Children(func() {
		if hidden > 0 {
			label(fmt.Sprintf("… %d earlier lines hidden", hidden), 10, 400, p.Faint)
		}
		for _, ln := range lines {
			myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				for _, sp := range ln.Spans {
					w := 400
					if sp.Bold {
						w = 700
					}
					col := p.Terminal.Foreground
					if sp.Color != nil {
						col = terminalColor(p, *sp.Color)
					}
					if sp.Dim {
						col = col.Alpha(0.6)
					}
					myui.Text(sp.Text).Style(append(monoAttrs(10, w, col), style.SingleLine(true))...)
				}
			})
		}
	})
}

func terminalColor(p design.Palette, c trajectory.TerminalColor) style.Color {
	idx := map[trajectory.TerminalColor]int{
		trajectory.TerminalColorBlack: 0, trajectory.TerminalColorRed: 1, trajectory.TerminalColorGreen: 2,
		trajectory.TerminalColorYellow: 3, trajectory.TerminalColorBlue: 4, trajectory.TerminalColorMagenta: 5,
		trajectory.TerminalColorCyan: 6, trajectory.TerminalColorWhite: 7, trajectory.TerminalColorBrightBlack: 8,
	}
	if i, ok := idx[c]; ok {
		return p.Terminal.ANSI[i]
	}
	return p.Terminal.Foreground
}

// RunStepsProps configures the folded per-run trace under a report or answer.
type RunStepsProps struct {
	Session      string
	Run          string
	Steps        []protocol.SessionEvent
	Orchestrator bool
	NowMs        int64
	// Open is the fold state; nil makes the component own it (starts folded).
	Open       *myui.Signal[bool]
	Trajectory *protocol.SessionTrajectoryProjection
	// OnSelectStep fires when a step row is clicked.
	OnSelectStep func(seq int64)
}

// RunSteps folds one run's steps to a single summary line with up to three tool chips; clicking
// it opens the WorkLog of that run inline.
func RunSteps(p design.Palette, props RunStepsProps) {
	text := RunLabel(props.Steps, props.Orchestrator)
	if props.Run == "" || text == "" {
		return
	}
	open := props.Open
	if open == nil {
		open = myui.NewSignal(false)
	}
	chips := RunToolsSummary(props.Steps, 3)
	myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.PaddingTop(6)).Children(func() {
		myui.ButtonBase().Label("run-steps").Style(
			style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6), style.PaddingX(8), style.PaddingY(4),
			style.Radius(design.DefaultRadii.MD), style.BorderWidth(1),
			style.BorderColor(func() style.Color {
				if open.Get() {
					return p.Line
				}
				return style.Transparent
			}),
			style.Background(func() style.Color {
				if open.Get() {
					return p.Hover
				}
				return style.Transparent
			}),
			style.Hover(style.Background(p.Hover), style.BorderColor(p.Line)),
			style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
			myui.Dynamic(func() {
				if open.Get() {
					design.Icon("collapseAll", 10, p.Muted)
				} else {
					design.Icon("expand", 10, p.Muted)
				}
			})
			design.Icon("log", 12, p.Muted)
			label(text, 11, 500, p.Muted).Label("run-steps-label")
			for _, c := range chips {
				myui.Row().Label("run-tool-"+c.Name).Style(style.Align(style.Center), style.Gap(4), style.PaddingX(6), style.PaddingY(1), style.Radius(design.DefaultRadii.SM), style.Background(p.Hover)).Children(func() {
					if c.Failed {
						myui.Box().Label("run-tool-failed-"+c.Name).Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(p.Berry))
					}
					myui.Text(c.Name).Style(append(monoAttrs(10, 400, p.Muted), style.SingleLine(true))...)
				})
			}
		})
		myui.Show(open, func() {
			proj := props.Trajectory
			if proj == nil {
				pr := ProjectEvents(props.Steps, props.NowMs)
				proj = &pr
			}
			meta := metaIndex(*proj)
			durs := durationIndex(*proj)
			myui.Column().Label("run-steps-log").Style(
				style.Width(style.Percent(100)), style.MinWidth(0), style.Radius(design.DefaultRadii.LG),
				style.Background(p.Elevated), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip),
			).Children(func() {
				workLogRows(p, WorkLogProps{NowMs: props.NowMs, OnSelectStep: props.OnSelectStep}, runRows(protocol.TrajectoryRunView{}, meta, durs, props.Steps), "run-steps-row")
			})
		})
	})
}
