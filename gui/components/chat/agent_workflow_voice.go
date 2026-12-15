package chat

import (
	"fmt"
	"path"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// ---------------------------------------------------------------------------
// Plan steps & Risk levels (shared with PlanReviewCard & ToolApprovalCard)
// ---------------------------------------------------------------------------

// PlanStep is one line of the pre-execution checklist inside PlanReviewCard.
type PlanStep struct {
	Title  string
	Detail string
	State  AgentStepState
	Files  []string
}

// RiskLevel grades how dangerous a confirmed tool action is.
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

var (
	agentFlowHeaderRow = agentFullRow
	agentFlowFileChip  = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.MinWidth(0),
		style.MaxWidth(220),
		style.PaddingX(6),
		style.PaddingY(2),
		style.Radius(design.DefaultRadii.SM),
	)
	agentFlowGlyphBtn = style.Of(
		style.Width(26),
		style.Height(26),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentFlowCaptionCenter = style.Of(
		style.MinWidth(26),
		style.TextAlign(style.Center),
	)
)

func agentFlowPlanRow(i int, st PlanStep, last bool, p design.Palette) {
	ink := p.Ink
	if st.State == AgentStepPending || st.State == "" {
		ink = p.Muted
	}
	agentSpineRow(st.State, last, p, func() {
		agentShimmerText(st.Title, agentLabelAttrs, ink, p.Accent, st.State == AgentStepRunning)
		if st.Detail != "" {
			agentBody(st.Detail, p.Muted, 2)
		}
		if len(st.Files) > 0 {
			myui.Row().Style(style.Wrap(true), style.Gap(4), style.Width(style.Percent(100)), style.PaddingTop(2)).Children(func() {
				for _, f := range st.Files {
					myui.Row().BaseStyle(agentFlowFileChip, style.Background(p.Hover)).Children(func() {
						design.FileIcon(f, false, false, 12, p)
						myui.Text(path.Base(f)).Style(agentMonoAttrs, style.TextColor(p.Muted), style.MinWidth(0))
					})
				}
			})
		}
	}).Label(fmt.Sprintf("plan-step-%d", i))
}

// ---------------------------------------------------------------------------
// CheckpointBar
// ---------------------------------------------------------------------------

// CheckpointScope selects what CheckpointBar restores.
type CheckpointScope string

const (
	CheckpointCode CheckpointScope = "code"
	CheckpointChat CheckpointScope = "chat"
	CheckpointBoth CheckpointScope = "both"
)

// CheckpointBarKind selects whether CheckpointBar renders a checkpoint or context-compaction divider.
type CheckpointBarKind string

const (
	CheckpointBarCheckpoint CheckpointBarKind = "checkpoint"
	CheckpointBarCompacted  CheckpointBarKind = "compacted"
)

// CheckpointBarProps configures CheckpointBar: a horizontal timeline checkpoint & context-compaction
// divider with icon, summary/saved-tokens pill, timestamp, and hover-revealed Restore action.
type CheckpointBarProps struct {
	Kind         CheckpointBarKind
	Title        string
	Summary      string
	Time         string
	RestoreLabel string
	OnRestore    func(CheckpointScope)
	// TestLabel overrides the default "checkpoint-bar" element label.
	TestLabel string
}

var (
	checkpointBarRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
		style.PaddingY(4),
	)
	checkpointBarActions = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(2),
		style.NoShrink(true),
		style.Opacity(0.4),
		style.GroupHover(style.Opacity(1)),
		style.FocusWithin(style.Opacity(1)),
	)
	checkpointBarSummaryPill = style.Of(
		style.Padding(1, 7, 1, 7),
		style.Radius(design.DefaultRadii.Full),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// CheckpointBar renders a horizontal timeline checkpoint or context-compaction divider with icon,
// optional summary/saved-tokens pill, timestamp, and hover-revealed Restore button.
func CheckpointBar(props CheckpointBarProps, p design.Palette) myui.Element {
	title := props.Title
	if title == "" {
		if props.Kind == CheckpointBarCompacted {
			title = "Context compacted"
		} else {
			title = "Checkpoint"
		}
	}
	if props.Time != "" {
		title += " · " + props.Time
	}
	elemLabel := props.TestLabel
	if elemLabel == "" {
		elemLabel = "checkpoint-bar"
	}
	rule := func() {
		myui.Box().Style(style.Grow(1), style.MinWidth(12), style.Height(1), style.Background(p.Line))
	}
	return myui.Row().Group().Label(elemLabel).BaseStyle(checkpointBarRow).Children(func() {
		rule()
		if props.Kind == CheckpointBarCompacted {
			design.Icon("collapse", 12, p.Faint)
		} else {
			agentFlowGlyph("flag", 12, p.Faint, false)
		}
		myui.Text(title).Style(agentCaptionAttrs, style.TextColor(p.Muted), style.NoShrink(true))
		if props.Summary != "" {
			myui.Box().BaseStyle(checkpointBarSummaryPill, style.Background(p.Side), style.BorderColor(p.Line)).Children(func() {
				myui.Text(props.Summary).Style(agentCaptionAttrs, style.TextColor(p.Faint))
			})
		}
		if props.OnRestore != nil {
			restoreLbl := props.RestoreLabel
			if restoreLbl == "" {
				restoreLbl = "Restore"
			}
			myui.Row().BaseStyle(checkpointBarActions).Children(func() {
				design.Button(restoreLbl, design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "retry"}, p).
					Label("checkpoint-bar-restore").
					OnClick(func() { props.OnRestore(CheckpointBoth) })
			})
		}
		rule()
	})
}

// ---------------------------------------------------------------------------
// BranchPicker + FeedbackBar
// ---------------------------------------------------------------------------

// BranchPickerProps configures the R2 BranchPicker "‹ 2/3 ›" response variant switch.
type BranchPickerProps struct {
	// Index is 1-based and clamped to [1, Total].
	Index  int
	Total  int
	OnPrev func()
	OnNext func()
}

// BranchPicker renders the compact response-branch pager; the arrows dim at either end.
func BranchPicker(props BranchPickerProps, p design.Palette) myui.Element {
	total := max(props.Total, 1)
	idx := min(max(props.Index, 1), total)
	arrow := func(icon, label string, enabled bool, fn func()) {
		opacity := float32(0.35)
		if enabled {
			opacity = 1
		}
		b := myui.ButtonBase().Label(label).BaseStyle(agentFlowGlyphBtn, style.Width(20), style.Height(20), style.Opacity(opacity),
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)))
		if enabled && fn != nil {
			b.OnClick(fn)
		}
		b.Children(func() { design.Icon(icon, design.IconSizeXS, p.Muted) })
	}
	return myui.Row().Label("branch-picker").Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
		arrow("previous", "branch-prev", idx > 1, props.OnPrev)
		myui.Text(fmt.Sprintf("%d/%d", idx, total)).Label("branch-position").Style(agentCaptionAttrs, agentFlowCaptionCenter, style.TextColor(p.Muted))
		arrow("next", "branch-next", idx < total, props.OnNext)
	})
}

// FeedbackChoice is the rating FeedbackBar currently shows.
type FeedbackChoice string

const (
	FeedbackNone FeedbackChoice = ""
	FeedbackUp   FeedbackChoice = "up"
	FeedbackDown FeedbackChoice = "down"
)

// FeedbackBarProps configures the R2 FeedbackBar message action row.
type FeedbackBarProps struct {
	// Selected is the caller-owned rating; clicking a thumb toggles it. Nil keeps a private signal.
	Selected *myui.Signal[FeedbackChoice]
	// Copied is an optional caller-owned flag that swaps the copy icon for a check.
	Copied  *myui.Signal[bool]
	OnUp    func()
	OnDown  func()
	OnCopy  func()
	OnRetry func()
}

// FeedbackBar renders thumbs up/down, copy and retry actions under an assistant message.
func FeedbackBar(props FeedbackBarProps, p design.Palette) myui.Element {
	sel := props.Selected
	if sel == nil {
		sel = myui.NewSignal(FeedbackNone)
	}
	btn := func(label, tip string, glyph func(), onClick func()) {
		myui.ButtonBase().Label(label).Tooltip(tip).BaseStyle(agentFlowGlyphBtn,
			style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
		).OnClick(onClick).Children(glyph)
	}
	thumb := func(kind string, choice FeedbackChoice) func() {
		on := myui.NewMemo(func() bool { return sel.Get() == choice })
		return func() {
			myui.Show(on, func() { agentFlowGlyph(kind, 14, p.Accent, true) }, func() { agentFlowGlyph(kind, 14, p.Muted, false) })
		}
	}
	rate := func(choice FeedbackChoice, cb func()) func() {
		return func() {
			next := choice
			if sel.Peek() == choice {
				next = FeedbackNone
			}
			sel.Set(next)
			if cb != nil {
				cb()
			}
		}
	}
	call := func(cb func()) func() {
		return func() {
			if cb != nil {
				cb()
			}
		}
	}
	return myui.Row().Label("feedback-bar").Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
		btn("feedback-up", "Good response", thumb("thumbUp", FeedbackUp), rate(FeedbackUp, props.OnUp))
		btn("feedback-down", "Bad response", thumb("thumbDown", FeedbackDown), rate(FeedbackDown, props.OnDown))
		btn("feedback-copy", "Copy", func() {
			if props.Copied == nil {
				design.Icon("copy", design.IconSizeSM, p.Muted)
				return
			}
			myui.Show(props.Copied, func() { design.Icon("check", design.IconSizeSM, p.Leaf) }, func() { design.Icon("copy", design.IconSizeSM, p.Muted) })
		}, call(props.OnCopy))
		btn("feedback-retry", "Retry", func() { design.Icon("retry", design.IconSizeSM, p.Muted) }, call(props.OnRetry))
	})
}
