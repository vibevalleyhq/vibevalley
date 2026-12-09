package chat

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// Coding cards: pure Props+Callbacks blocks for file edits and terminal runs. Companion cards
// (tests, stack traces, commits, task stream) live in agent_coding_cards2.go.

var (
	agentCodingHeaderRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Gap(8),
	)
	agentCodingActionRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Justify(style.End),
		style.Gap(6),
	)
	agentCodingBlockBase = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(4, 0),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	agentCodingLineRow = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.PaddingX(8),
		style.Gap(6),
		style.Align(style.Center),
	)
	agentCodingLineNo = style.Of(
		style.Width(30),
		style.NoShrink(true),
		style.TextAlign(style.End),
	)
	agentCodingMark = style.Of(
		style.Width(10),
		style.NoShrink(true),
	)
	agentCodingLineText = style.Of(
		style.Grow(1),
		style.MinWidth(0),
	)
	agentCodingBadgeBase = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.NoShrink(true),
	)
	agentCodingLinePad = style.Of(
		style.PaddingX(8),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
	)
)

// DiffLineKind classifies one preview line of a file edit.
type DiffLineKind string

const (
	DiffLineAdd DiffLineKind = "add"
	DiffLineDel DiffLineKind = "del"
	DiffLineCtx DiffLineKind = "ctx"
)

// DiffLine is one line of a diff preview. LineNo <= 0 renders an empty gutter.
type DiffLine struct {
	Kind   DiffLineKind
	Text   string
	LineNo int
}

// FileEditStatus is the review state of a proposed file edit.
type FileEditStatus string

const (
	FileEditPending  FileEditStatus = "pending"
	FileEditAccepted FileEditStatus = "accepted"
	FileEditRejected FileEditStatus = "rejected"
)

// FileEditCardProps configures FileEditCard. Added/Removed fall back to counting Lines when both
// are zero. MaxLines <= 0 means 8. Accept/Reject show only while Status is pending (or empty).
type FileEditCardProps struct {
	Path     string
	Added    int
	Removed  int
	Lines    []DiffLine
	MaxLines int
	Status   FileEditStatus
	OnAccept func()
	OnReject func()
	OnOpen   func()
}

// FileEditCard summarizes a proposed edit: file, +/- counters, diff preview and review actions.
// Labels: file-edit-card, file-edit-accept, file-edit-reject, file-edit-open.
func FileEditCard(props FileEditCardProps, p design.Palette) myui.Element {
	added, removed := props.Added, props.Removed
	if added == 0 && removed == 0 {
		for _, l := range props.Lines {
			switch l.Kind {
			case DiffLineAdd:
				added++
			case DiffLineDel:
				removed++
			}
		}
	}
	limit := props.MaxLines
	if limit <= 0 {
		limit = 8
	}
	shown := props.Lines[:min(len(props.Lines), limit)]
	hidden := len(props.Lines) - len(shown)
	pending := props.Status == "" || props.Status == FileEditPending
	return agentCard("file-edit-card", p, func() {
		myui.Row().BaseStyle(agentCodingHeaderRow).Children(func() {
			design.FileIcon(props.Path, false, false, 16, p)
			design.MiddlePathText(props.Path, style.Grow(1), style.MinWidth(0), style.Font(design.DefaultTypography.Mono),
				style.FontSize(design.DefaultTypography.SizeXS.Size), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
			agentDiffStats(added, removed, p)
			agentCodingStatusChip(props.Status, p)
		})
		if len(shown) > 0 {
			myui.Column().BaseStyle(agentCodingBlockBase, style.Background(p.Page), style.BorderColor(p.Line)).Children(func() {
				for _, l := range shown {
					agentCodingDiffRow(l, p)
				}
			})
		}
		if hidden > 0 {
			agentCaption(fmt.Sprintf("… %d more", hidden), p.Faint)
		}
		if (pending && (props.OnAccept != nil || props.OnReject != nil)) || props.OnOpen != nil {
			myui.Row().BaseStyle(agentCodingActionRow).Children(func() {
				if props.OnOpen != nil {
					design.Button("Open", design.ButtonOptions{Tone: design.ButtonGhost, Size: design.ControlSizeSM, LeadingIcon: "open"}, p).
						Label("file-edit-open").OnClick(props.OnOpen)
				}
				if pending && props.OnReject != nil {
					design.Button("Reject", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM, LeadingIcon: "cross"}, p).
						Label("file-edit-reject").OnClick(props.OnReject)
				}
				if pending && props.OnAccept != nil {
					design.Button("Accept", design.ButtonOptions{Tone: design.ButtonPrimary, Size: design.ControlSizeSM, LeadingIcon: "check"}, p).
						Label("file-edit-accept").OnClick(props.OnAccept)
				}
			})
		}
	})
}

func agentCodingStatusChip(s FileEditStatus, p design.Palette) {
	switch s {
	case FileEditAccepted:
		design.Chip("Accepted", design.ChipOptions{Tone: design.TagToneOk, Icon: "check", Soft: true}, p)
	case FileEditRejected:
		design.Chip("Rejected", design.ChipOptions{Tone: design.TagToneBad, Icon: "cross", Soft: true}, p)
	default:
		design.Chip("Pending", design.ChipOptions{Tone: design.TagToneWait, Soft: true}, p)
	}
}

func agentCodingDiffRow(l DiffLine, p design.Palette) {
	bg, mark, markColor := style.Transparent, " ", p.Faint
	switch l.Kind {
	case DiffLineAdd:
		bg, mark, markColor = p.AddedBg, "+", p.OkInk
	case DiffLineDel:
		bg, mark, markColor = p.RemovedBg, "−", p.Berry
	}
	no := ""
	if l.LineNo > 0 {
		no = fmt.Sprint(l.LineNo)
	}
	myui.Row().BaseStyle(agentCodingLineRow, style.Background(bg)).Children(func() {
		myui.Text(no).Style(agentMonoAttrs, agentCodingLineNo, style.TextColor(p.Faint))
		myui.Text(mark).Style(agentMonoAttrs, agentCodingMark, style.TextColor(markColor))
		myui.Text(l.Text).Style(agentMonoAttrs, agentCodingLineText, style.TextColor(p.Ink))
	})
}

// TerminalLine is one output line; Stderr lines render in the error color.
type TerminalLine struct {
	Text   string
	Stderr bool
}

// TerminalCardProps configures TerminalCard. MaxLines <= 0 means 12. By default the first
// MaxLines lines show with a trailing "… N more lines"; Tail shows the last ones with the
// marker on top instead. ExitCode and Duration apply once Running is false.
type TerminalCardProps struct {
	Command  string
	Cwd      string
	Lines    []TerminalLine
	MaxLines int
	Tail     bool
	Running  bool
	ExitCode int
	Duration time.Duration
	OnStop   func()
	OnCopy   func()
}

// TerminalCard renders a command run: "$ command", cwd, output, and exit-code/duration or a
// shimmering "Running…" with stop. Labels: terminal-card, terminal-stop, terminal-copy.
func TerminalCard(props TerminalCardProps, p design.Palette) myui.Element {
	limit := props.MaxLines
	if limit <= 0 {
		limit = 12
	}
	n := len(props.Lines)
	shown, hidden := props.Lines[:min(n, limit)], max(0, n-limit)
	if props.Tail {
		shown = props.Lines[hidden:]
	}
	moreRow := func() {
		myui.Text(fmt.Sprintf("… %d more lines", hidden)).Style(agentCaptionAttrs, agentCodingLinePad, style.TextColor(p.Terminal.Foreground.Alpha(0.55)))
	}
	return agentCard("terminal-card", p, func() {
		myui.Row().BaseStyle(agentCodingHeaderRow).Children(func() {
			design.Icon("terminal", 14, p.Muted)
			myui.Text("$").Style(agentMonoAttrs, agentCodingMark, style.TextColor(p.Accent), style.FontWeight(design.FontWeightSemibold))
			design.EllipsisText(props.Command, agentMonoAttrs, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
			if props.Running {
				design.Spinner(14, p.Accent)
				agentShimmerText("Running…", agentLabelAttrs, p.Muted, p.Ink, true)
				if props.OnStop != nil {
					design.Button("Stop", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM, LeadingIcon: "stop"}, p).
						Label("terminal-stop").OnClick(props.OnStop)
				}
			} else {
				agentCodingExitBadge(props.ExitCode, props.Duration, p)
			}
			if props.OnCopy != nil {
				design.IconButton("copy", "Copy output", false, p).Label("terminal-copy").OnClick(props.OnCopy)
			}
		})
		if props.Cwd != "" {
			myui.Row().BaseStyle(agentCodingHeaderRow, style.Gap(4)).Children(func() {
				design.Icon("folder", 12, p.Faint)
				design.MiddlePathText(props.Cwd, agentCaptionAttrs, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
			})
		}
		if len(shown) == 0 {
			return
		}
		myui.Column().BaseStyle(agentCodingBlockBase, style.Background(p.Terminal.Background), style.BorderColor(p.Line)).Children(func() {
			if hidden > 0 && props.Tail {
				moreRow()
			}
			for _, l := range shown {
				c := p.Terminal.Foreground
				if l.Stderr {
					c = p.Berry
				}
				myui.Text(l.Text).Style(agentMonoAttrs, agentCodingLinePad, style.TextColor(c))
			}
			if hidden > 0 && !props.Tail {
				moreRow()
			}
		})
	})
}

func agentCodingExitBadge(code int, d time.Duration, p design.Palette) {
	tone, icon := design.TagToneOk, "check"
	if code != 0 {
		tone, icon = design.TagToneBad, "cross"
	}
	myui.Row().BaseStyle(agentCodingBadgeBase).Children(func() {
		design.Chip(fmt.Sprintf("exit %d", code), design.ChipOptions{Tone: tone, Icon: icon, Soft: true}, p)
		if d > 0 {
			agentCaption(agentFmtDuration(d), p.Faint)
		}
	})
}

// agentCodingBaseName returns the last path segment, trimming trailing slashes.
func agentCodingBaseName(path string) string {
	path = strings.TrimRight(path, "/")
	if i := strings.LastIndexByte(path, '/'); i >= 0 {
		return path[i+1:]
	}
	return path
}
