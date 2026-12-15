package chat

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// Coding cards: pure Props+Callbacks blocks for file edits and terminal runs. Companion cards
// (tests, stack traces, commits, task stream) live in agent_coding_cards2.go.

var (
	agentCodingHeaderRow = agentFullRow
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
	commandRunCardRoot = style.Of(
		style.Width(style.Percent(100)),
		style.Radius(design.DefaultRadii.LG),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	commandRunCmdPane = style.Of(
		style.Position(style.Relative),
		style.Width(style.Percent(100)),
		style.Padding(8, 38, 8, 12),
		style.Gap(4),
	)
	commandRunOutWrap = style.Of(
		style.Position(style.Relative),
		style.Width(style.Percent(100)),
	)
	commandRunOutPane = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(8, 38, 8, 12),
		style.Gap(6),
	)
	commandRunCwdText = style.Of(
		agentMonoAttrs,
		style.FontSize(10.5),
	)
	floatingCopyCorner = style.Of(
		style.Position(style.Absolute),
		style.Top(6),
		style.Right(6),
		style.ZIndex(5),
	)
)

// CommandRunCardProps configures CommandRunCard: a unified command + output execution card.
// Never renders an "exit 0" chip or "bash ·" language header.
type CommandRunCardProps struct {
	Label          string
	CmdCopyLabel   string
	OutCopyLabel   string
	OutExpandLabel string
	LocsSeq        int64
	Command        string
	Cwd            string
	Output         string
	Failed         bool
	Running        bool
	HasWorkspace   bool
	OutputExpanded bool
	OutputCopied   bool
	PreviewLimit   int
	Zh             bool
	OnCopyCommand  func(string)
	OnCopyOutput   func(string)
	OnToggleOutput func()
	OnOpenFile     func(string)
}

// CommandRunCard renders a single unified shell command + output card with Shiki bash highlighting,
// copy actions, file-location chips, and expandable output without "exit 0" or "bash ·" headers.
func CommandRunCard(props CommandRunCardProps, p design.Palette) myui.Element {
	rawCmd := strings.TrimRight(props.Command, "\n")
	cleanedOut := strings.TrimRight(StripANSI(props.Output), "\n")
	if rawCmd == "" && cleanedOut == "" {
		return myui.Box()
	}
	cardLabel := props.Label
	if cardLabel == "" {
		cardLabel = "command-run-card"
	}
	cmdCopyLabel := props.CmdCopyLabel
	if cmdCopyLabel == "" {
		cmdCopyLabel = "command-run-cmd-copy"
	}
	outCopyLabel := props.OutCopyLabel
	if outCopyLabel == "" {
		outCopyLabel = "command-run-out-copy"
	}
	outExpandLabel := props.OutExpandLabel
	if outExpandLabel == "" {
		outExpandLabel = "command-run-out-expand"
	}
	limit := props.PreviewLimit
	if limit <= 0 {
		limit = 1200
	}
	return myui.Column().
		Label(cardLabel).
		BaseStyle(commandRunCardRoot, style.Background(p.CodeBg), style.BorderColor(p.Line)).
		Children(func() {
			if rawCmd != "" {
				lines := widgets.ShikiHighlight("bash", rawCmd, p.Dark)
				if len(lines) == 0 {
					lines = widgets.PlainCodeLines(rawCmd, p.CodeInk)
				}
				myui.Column().
					BaseStyle(commandRunCmdPane, style.Background(p.CodeBg)).
					Children(func() {
						if props.Cwd != "" {
							myui.Text(props.Cwd).Style(commandRunCwdText, style.TextColor(p.Faint))
						}
						myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(0)).Children(func() {
							for _, l := range lines {
								renderHighlightedCodeLine(p, l)
							}
						})
						if props.OnCopyCommand != nil {
							cmd := rawCmd
							renderFloatingCopyCorner(p, "copy", design.CompactToneDefault, cmdCopyLabel, func() {
								props.OnCopyCommand(cmd)
							})
						}
					})
			}

			if cleanedOut != "" {
				bg, fg := p.Page, p.Muted
				if props.Failed {
					bg, fg = p.BadSoft, p.Berry
				}
				wrapAttrs := []style.Attr{commandRunOutWrap, style.Background(bg)}
				if rawCmd != "" {
					wrapAttrs = append(wrapAttrs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line))
				}
				onCopy := props.OnCopyOutput
				if onCopy == nil {
					onCopy = props.OnCopyCommand
				}
				renderFloatingOutputPane(p, floatingOutputPaneProps{
					wrapAttrs:      wrapAttrs,
					cleaned:        cleanedOut,
					fg:             fg,
					previewLimit:   limit,
					locsSeq:        props.LocsSeq,
					hasWorkspace:   props.HasWorkspace,
					outputExpanded: props.OutputExpanded,
					outputCopied:   props.OutputCopied,
					zh:             props.Zh,
					copyLabel:      outCopyLabel,
					expandLabel:    outExpandLabel,
					onCopy:         onCopy,
					onToggle:       props.OnToggleOutput,
					onOpenFile:     props.OnOpenFile,
				})
			}
		})
}

type floatingOutputPaneProps struct {
	wrapAttrs      []style.Attr
	cleaned        string
	fg             style.Color
	previewLimit   int
	locsSeq        int64
	hasWorkspace   bool
	outputExpanded bool
	outputCopied   bool
	zh             bool
	copyLabel      string
	expandLabel    string
	onCopy         func(string)
	onToggle       func()
	onOpenFile     func(string)
}

func renderFloatingCopyCorner(p design.Palette, icon string, tone design.CompactIconTone, label string, onClick func()) {
	myui.Box().BaseStyle(floatingCopyCorner).Children(func() {
		design.CompactIconButton(icon, locales.ChatCopy(), tone, p).
			Label(label).
			OnClick(onClick)
	})
}

func renderFloatingOutputPane(p design.Palette, cfg floatingOutputPaneProps) {
	isLong := len([]rune(cfg.cleaned)) > cfg.previewLimit
	shown := cfg.cleaned
	if isLong && !cfg.outputExpanded {
		shown = TruncateRunes(cfg.cleaned, cfg.previewLimit)
	}
	contentAttrs := []style.Attr{commandRunOutPane}
	if cfg.outputExpanded {
		contentAttrs = append(contentAttrs, style.MaxHeight(320), style.Overflow(style.Scroll))
	}
	myui.Box().Style(cfg.wrapAttrs...).Children(func() {
		myui.Column().Style(contentAttrs...).Children(func() {
			if cfg.hasWorkspace && cfg.onOpenFile != nil {
				renderOutputLocationChips(p, cfg.locsSeq, cfg.cleaned, cfg.onOpenFile)
			}
			design.Text(shown, design.RoleCode, p, style.TextColor(cfg.fg), style.Width(style.Percent(100)), style.MinWidth(0), style.FixedLineHeight(17)).Selectable()
			if isLong && cfg.onToggle != nil {
				lbl := design.PickLocale(cfg.zh, "展开全部输出", "Show full output")
				if cfg.outputExpanded {
					lbl = design.PickLocale(cfg.zh, "收起", "Show less")
				}
				myui.ButtonBase().
					Label(cfg.expandLabel).
					Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
					OnClick(cfg.onToggle).
					Children(func() {
						design.Text(lbl, design.RoleCaption, p, style.TextColor(p.Accent))
					})
			}
		})
		copyIcon, copyTone := "copy", design.CompactToneDefault
		if cfg.outputCopied {
			copyIcon, copyTone = "check", design.CompactToneAccent
		}
		renderFloatingCopyCorner(p, copyIcon, copyTone, cfg.copyLabel, func() {
			if cfg.onCopy != nil {
				cfg.onCopy(cfg.cleaned)
			}
		})
	})
}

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
			design.MiddlePathText(props.Path, agentMonoAttrs, style.Grow(1), style.MinWidth(0),
				style.FontSize(design.DefaultTypography.SizeXS.Size), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Ink))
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
		design.TagWithIcon("check", "Accepted", design.TagToneOk, p)
	case FileEditRejected:
		design.TagWithIcon("cross", "Rejected", design.TagToneBad, p)
	default:
		design.Tag("Pending", design.TagToneWait, p)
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
			myui.Text("$").Style(agentMonoAttrs, agentCodingMark, style.TextColor(p.Accent), style.FontWeight(design.FontWeightMedium))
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
		design.TagWithIcon(icon, fmt.Sprintf("exit %d", code), tone, p)
		if dur := agentFmtDuration(d); dur != "" {
			agentCaption(dur, p.Faint)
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
