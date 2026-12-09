package trajectory

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

// ContextSaturationMeterProps configures the context-window fill meter.
type ContextSaturationMeterProps struct {
	Saturation ContextSaturation
	// Compact shrinks the bar and shows only the percentage.
	Compact bool
	TestID  string
}

func saturationColors(p design.Palette, l SaturationLevel) (bar, text style.Color) {
	switch l {
	case SaturationBad:
		return p.Berry, p.Berry
	case SaturationWarn:
		return p.Wheat, p.WarnInk
	}
	return p.Leaf, p.Muted
}

// ContextSaturationMeter renders a progressbar of context-window fill: green below 65%, wheat from
// 65%, berry from 85%.
func ContextSaturationMeter(p design.Palette, props ContextSaturationMeterProps) {
	s := props.Saturation
	if !s.HasContext {
		return
	}
	full := fmt.Sprintf("Context %d%% · %s / %s", s.Pct, FormatCompactTokens(s.Used), FormatCompactTokens(s.Window))
	bar, text := saturationColors(p, s.Level())
	trackW := float32(64)
	shown := full
	if props.Compact {
		trackW = 36
		shown = fmt.Sprintf("%d%%", s.Pct)
	}
	id := props.TestID
	if id == "" {
		id = "context-saturation"
	}
	myui.Row().Label(id).Tooltip(full).Style(style.NoShrink(true), style.Align(style.Center), style.Gap(6)).Children(func() {
		myui.Box().Label(id+"-track").Style(
			style.Width(trackW), style.Height(6), style.Radius(3), style.Overflow(style.Clip),
			style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line.Alpha(0.7)),
		).Children(func() {
			myui.Box().Label(id+"-fill").Style(style.Width(style.Percent(float32(s.Pct))), style.Height(style.Percent(100)), style.Radius(3), style.Background(bar))
		})
		myui.Text(shown).Label(id + "-text").Style(append(sans(10, 400, text), style.SingleLine(true), style.FontFeatures("tnum"))...)
	})
}

func dialogActions(p design.Palette, cancelID, cancelText string, onCancel func(), confirm func()) {
	myui.Row().Style(
		style.Width(style.Percent(100)), style.Justify(style.End), style.Align(style.Center), style.Gap(8),
		style.Padding(8, 0, 0, 0), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line),
	).Children(func() {
		components.ActionButton(cancelText, components.ButtonGhost, p).Label(cancelID).OnClick(func() {
			if onCancel != nil {
				onCancel()
			}
		})
		if confirm != nil {
			confirm()
		}
	})
}

func areaField(p design.Palette, sig *myui.Signal[string], id, placeholder string, h float32, mono bool) {
	ta := myui.TextArea(sig)
	ta.Placeholder(placeholder)
	ta.Label(id)
	font := design.DefaultTypography.Sans
	if mono {
		font = design.DefaultTypography.Mono
	}
	ta.Style(
		style.Width(style.Percent(100)), style.Height(h), style.Padding(8, 10, 8, 10),
		style.Radius(components.DefaultRadii.MD), style.Background(p.Page),
		style.BorderWidth(1), style.BorderColor(p.Line), style.Focused(style.BorderColor(p.Focus)),
		style.Font(font), style.FontSize(12), style.TextColor(p.Ink),
	)
}

// CodeModeDialogBodyProps configures the Code Mode (runCode) dialog body.
type CodeModeDialogBodyProps struct {
	// Script is the editable script; nil makes the body own it.
	Script *myui.Signal[string]
	// Result is the last run result, nil before the first run.
	Result  *protocol.SessionRunCodeResult
	Running bool
	OnRun   func(script string)
	OnClose func()
	// OnCopy receives the output JSON; nil writes to the window clipboard.
	OnCopy func(text string)
}

// CodeModeDialogBody renders the script editor, Run button and the output JSON with replay stats.
func CodeModeDialogBody(p design.Palette, props CodeModeDialogBodyProps) {
	script := props.Script
	if script == nil {
		script = myui.NewSignal("")
	}
	cp := newCopier(props.OnCopy)
	run := func() {
		body := strings.TrimSpace(script.Peek())
		if body == "" || props.Running || props.OnRun == nil {
			return
		}
		props.OnRun(body)
	}
	myui.Column().Label("run-codemode-body").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).Children(func() {
		body("Run a script against this session. Tool calls and sleeps replay deterministically.", 11, p.Muted)
		label("Script", 11, 600, p.Muted)
		areaField(p, script, "run-codemode-script", "// await tools.read({ path: \"README.md\" })", 120, true)
		if r := props.Result; r != nil {
			myui.Column().Label("run-codemode-output").Style(
				style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.Padding(10),
				style.Radius(components.DefaultRadii.MD), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line),
			).Children(func() {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
					label(lblOutput(), 10, 500, p.Muted)
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						myui.Text(fmt.Sprintf("%d steps · %d calls · %d sleeps", r.ExecutedSteps, r.ReplayedCalls, r.ReplayedSleeps)).
							Label("run-codemode-stats").Style(append(monoAttrs(10, 400, p.Faint), style.SingleLine(true))...)
						isCopied := cp.is("out")
						inspectorIconBtn(p, "run-codemode-copy", lblCopy(), func() string {
							if isCopied() {
								return "check"
							}
							return "copy"
						}, false, func() { cp.copy("out", r.OutputJson) })
					})
				})
				myui.ScrollView().Style(style.MaxHeight(224), style.Width(style.Percent(100))).Children(func() {
					monoBody(r.OutputJson, 11, p.Ink).Label("run-codemode-json")
				})
			})
		}
		dialogActions(p, "run-codemode-cancel", lblClose(), props.OnClose, func() {
			components.ActionButtonWithIcon("bolt", "Run", components.ButtonPrimary, p).
				Label("run-codemode-submit").
				Disabled(props.Running).
				OnClick(run)
		})
	})
}

// RerunOption is one selectable rerun target: an expert agent or a runtime engine.
type RerunOption struct {
	// Value is "agent:<id>" or "runtime:<id>".
	Value string
	Label string
	Group string
}

// RerunTarget is a parsed RerunOption value.
type RerunTarget struct {
	Kind string // "agent" | "runtime"
	ID   string
}

// ParseRerunTarget splits an option value; values without a known prefix are treated as runtimes.
func ParseRerunTarget(value string) RerunTarget {
	if id, ok := strings.CutPrefix(value, "agent:"); ok {
		return RerunTarget{Kind: "agent", ID: id}
	}
	if id, ok := strings.CutPrefix(value, "runtime:"); ok {
		return RerunTarget{Kind: "runtime", ID: id}
	}
	return RerunTarget{Kind: "runtime", ID: value}
}

// DefaultRerunTarget prefers the first option that is neither the current agent nor the current
// runtime (rerunning on the same engine is rarely the point), else the first option.
func DefaultRerunTarget(opts []RerunOption, currentAgent, currentRuntime string) string {
	skipAgent, skipRuntime := "", ""
	if currentAgent != "" {
		skipAgent = "agent:" + currentAgent
	}
	if currentRuntime != "" {
		skipRuntime = "runtime:" + currentRuntime
	}
	for _, o := range opts {
		if o.Value != skipAgent && o.Value != skipRuntime {
			return o.Value
		}
	}
	if len(opts) > 0 {
		return opts[0].Value
	}
	return ""
}

// RerunDialogBodyProps configures the Rerun dialog body.
type RerunDialogBodyProps struct {
	Options []RerunOption
	// CurrentAgent / CurrentRuntime pick the default target (see DefaultRerunTarget).
	CurrentAgent   string
	CurrentRuntime string
	// Target is the selected option value; nil makes the body own it, defaulted via DefaultRerunTarget.
	// A caller-owned signal should be created with that default.
	Target *myui.Signal[string]
	// Note is the optional guidance text; nil makes the body own it.
	Note       *myui.Signal[string]
	Submitting bool
	OnSubmit   func(target RerunTarget, label, note string)
	OnCancel   func()
}

// RerunDialogBody renders a grouped expert-agent / runtime picker plus a note field.
func RerunDialogBody(p design.Palette, props RerunDialogBodyProps) {
	target := props.Target
	if target == nil {
		target = myui.NewSignal(DefaultRerunTarget(props.Options, props.CurrentAgent, props.CurrentRuntime))
	}
	note := props.Note
	if note == nil {
		note = myui.NewSignal("")
	}
	labelOf := func(v string) string {
		for _, o := range props.Options {
			if o.Value == v {
				return o.Label
			}
		}
		return v
	}
	submit := func() {
		v := strings.TrimSpace(target.Peek())
		if v == "" {
			v = DefaultRerunTarget(props.Options, props.CurrentAgent, props.CurrentRuntime)
		}
		if v == "" || props.Submitting || props.OnSubmit == nil {
			return
		}
		props.OnSubmit(ParseRerunTarget(v), labelOf(v), strings.TrimSpace(note.Peek()))
	}
	myui.Column().Label("run-rerun-body").Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(10)).Children(func() {
		label("Rerun with", 11, 600, p.Muted)
		myui.Column().Label("run-rerun-target").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
			group := "\x00"
			for _, o := range props.Options {
				if o.Group != group {
					group = o.Group
					if group != "" {
						label(group, 10, 600, p.Faint).Style(style.PaddingTop(4))
					}
				}
				rerunOption(p, o, target)
			}
		})
		label("Note", 11, 600, p.Muted)
		components.TextField(note, "Optional guidance for the new run", p).
			OnSubmit(submit).Label("run-rerun-note").Style(style.Width(style.Percent(100)))
		dialogActions(p, "run-rerun-cancel", lblClose(), props.OnCancel, func() {
			components.ActionButtonWithIcon("shuffle", "Rerun", components.ButtonPrimary, p).
				Label("run-rerun-confirm").
				Disabled(props.Submitting).
				OnClick(submit)
		})
	})
}

func rerunOption(p design.Palette, o RerunOption, target *myui.Signal[string]) {
	selected := func() bool { return target.Get() == o.Value }
	myui.ButtonBase().Label("run-rerun-option-"+o.Value).Style(
		style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Height(28), style.PaddingX(8),
		style.Align(style.Center), style.Gap(8), style.Radius(components.DefaultRadii.SM), style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			if selected() {
				return p.Selected
			}
			return style.Transparent
		}),
		style.Hover(style.Background(p.Hover)), style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() { target.Set(o.Value) }).Children(func() {
		myui.Dynamic(func() {
			if selected() {
				components.Icon("check", 12, p.Ink)
			} else {
				myui.Box().Style(style.Width(12), style.Height(12))
			}
		})
		labelGrow(o.Label, 12, 400, p.Ink)
	})
}

// CompactResultBannerProps configures the compact outcome banner.
type CompactResultBannerProps struct {
	Result    protocol.SessionCompactResult
	OnDismiss func()
}

// CompactResultBanner reports a /compact outcome: the compaction summary on success, the reason
// when nothing was compacted.
func CompactResultBanner(p design.Palette, props CompactResultBannerProps) {
	r := props.Result
	title := "Context compacted"
	bg, fg, icon := p.OkSoft, p.OkInk, "check"
	detail := ""
	if r.Summary != nil {
		detail = strings.TrimSpace(*r.Summary)
	}
	if !r.Compacted {
		title = "Nothing to compact"
		bg, fg, icon = p.WarnSoft, p.WarnInk, "info"
		detail = ""
		if r.Reason != nil {
			detail = strings.TrimSpace(*r.Reason)
		}
	}
	myui.Column().Label("compact-result").Style(
		style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4), style.Padding(8, 12, 8, 12),
		style.Radius(components.DefaultRadii.MD), style.Background(bg),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
			components.Icon(icon, 12, fg)
			labelGrow(title, 12, 600, fg).Label("compact-result-title")
			if props.OnDismiss != nil {
				inspectorIconBtn(p, "compact-result-dismiss", lblClose(), staticIcon("close"), false, props.OnDismiss)
			}
		})
		if detail != "" {
			myui.Text(detail).Label("compact-result-detail").Style(append(sans(11, 400, p.Ink), style.MinWidth(0), style.MaxLines(6))...)
		}
	})
}
