package chat

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/syntax"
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
				lines := syntax.ShikiHighlight("bash", rawCmd, p.Dark)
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
					outputExpanded: props.OutputExpanded,
					outputCopied:   props.OutputCopied,
					zh:             props.Zh,
					copyLabel:      outCopyLabel,
					expandLabel:    outExpandLabel,
					onCopy:         onCopy,
					onToggle:       props.OnToggleOutput,
				})
			}
		})
}

type floatingOutputPaneProps struct {
	wrapAttrs      []style.Attr
	cleaned        string
	fg             style.Color
	previewLimit   int
	outputExpanded bool
	outputCopied   bool
	zh             bool
	copyLabel      string
	expandLabel    string
	onCopy         func(string)
	onToggle       func()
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

var (
	agentCodingDot = style.Of(
		style.Width(8),
		style.Height(8),
		style.NoShrink(true),
		style.Radius(design.DefaultRadii.Full),
	)
	agentCodingRowButton = style.Of(
		style.Direction(style.Vertical),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(6, 8),
		style.Gap(2),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentCodingFrameButton = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(4, 8),
		style.Gap(10),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentCodingPillButton = style.Of(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.PaddingX(8),
		style.Gap(5),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentCodingTitleButton = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
	agentCodingBar      = style.Of(style.Width(style.Percent(100)), style.Height(6), style.NoShrink(true))
	agentCodingFlexText = style.Of(style.Grow(1), style.MinWidth(0))
)

// FailedTest is one failing test in a TestResultCard.
type FailedTest struct {
	Name    string
	Message string
	File    string
}

// TestResultCardProps configures TestResultCard.
// MaxFailures <= 0 means 5; MaxFrames <= 0 means 6.
type TestResultCardProps struct {
	Framework   string
	Passed      int
	Failed      int
	Skipped     int
	Duration    time.Duration
	Failures    []FailedTest
	Frames      []StackFrame
	MaxFailures int
	MaxFrames   int
	OnOpenTest  func(FailedTest)
	OnOpenFrame func(StackFrame)
}

// TestResultCard shows pass/fail/skip totals, a stacked mini bar, failing tests, and optional stack frames.
// Labels: test-results-card, test-failure-N, stack-frame-N.
func TestResultCard(props TestResultCardProps, p design.Palette) myui.Element {
	total := props.Passed + props.Failed + props.Skipped
	limit := props.MaxFailures
	if limit <= 0 {
		limit = 5
	}
	shown := props.Failures[:min(len(props.Failures), limit)]
	hidden := len(props.Failures) - len(shown)
	frameLimit := props.MaxFrames
	if frameLimit <= 0 {
		frameLimit = 6
	}
	shownFrames := props.Frames[:min(len(props.Frames), frameLimit)]
	hiddenFrames := len(props.Frames) - len(shownFrames)
	return agentCard("test-results-card", p, func() {
		myui.Row().BaseStyle(agentCodingHeaderRow).Children(func() {
			if props.Failed > 0 {
				design.Icon("cross", 14, p.Berry)
				agentTitle("Tests failed", p.Berry)
			} else {
				design.Icon("check", 14, p.OkInk)
				agentTitle("Tests passed", p.Ink)
			}
			if props.Framework != "" {
				design.Tag(props.Framework, design.TagToneNeutral, p)
			}
			agentSpacer()
			if dur := agentFmtDuration(props.Duration); dur != "" {
				agentCaption(dur, p.Faint)
			}
		})
		myui.Box().BaseStyle(agentCodingBar).Draw(func(pt *myui.Painter, r myui.Rect) {
			pt.Fill(r, p.Track, 3)
			if total == 0 {
				return
			}
			x := r.X
			for _, seg := range [...]struct {
				n int
				c style.Color
			}{{props.Passed, p.Leaf}, {props.Failed, p.Berry}, {props.Skipped, p.Faint}} {
				if seg.n <= 0 {
					continue
				}
				w := r.W * float32(seg.n) / float32(total)
				pt.Fill(myui.Rect{X: x, Y: r.Y, W: max(w-1, 1), H: r.H}, seg.c, 3)
				x += w
			}
		})
		myui.Row().BaseStyle(agentCodingHeaderRow, style.Gap(14)).Children(func() {
			agentCodingCount(props.Passed, "passed", p.Leaf, p.Ink, p)
			agentCodingCount(props.Failed, "failed", p.Berry, p.Ink, p)
			agentCodingCount(props.Skipped, "skipped", p.Faint, p.Muted, p)
		})
		for i, f := range shown {
			ft := f
			row := myui.ButtonBase().Label(fmt.Sprintf("test-failure-%d", i)).BaseStyle(
				agentCodingRowButton,
				style.Background(p.BadSoft),
				style.BorderColor(p.Berry.Alpha(0.25)),
				style.Hover(style.BorderColor(p.Berry.Alpha(0.6))),
				style.FocusVisible(style.BorderColor(p.Focus)),
			)
			if props.OnOpenTest != nil {
				row = row.OnClick(func() { props.OnOpenTest(ft) })
			}
			row.Children(func() {
				myui.Row().BaseStyle(agentCodingHeaderRow, style.Gap(6)).Children(func() {
					design.Icon("bug", 12, p.Berry)
					design.EllipsisText(ft.Name, agentMonoAttrs, agentCodingFlexText, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Ink))
					if ft.File != "" {
						myui.Text(agentCodingShortPath(ft.File)).Style(agentMonoAttrs, style.NoShrink(true), style.TextColor(p.Link))
					}
				})
				if ft.Message != "" {
					agentBody(ft.Message, p.Muted, 2)
				}
			})
		}
		if hidden > 0 {
			agentCaption(fmt.Sprintf("… %d more failing", hidden), p.Faint)
		}
		if len(shownFrames) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				for i, f := range shownFrames {
					agentCodingFrameRow(i, f, props.OnOpenFrame, p)
				}
			})
			if hiddenFrames > 0 {
				agentCaption(fmt.Sprintf("… %d more frames", hiddenFrames), p.Faint)
			}
		}
	})
}

var (
	reGoTestCase   = regexp.MustCompile(`^---\s+(PASS|FAIL|SKIP):\s+(\S+)\s+\(([0-9.]+)s\)`)
	reGoPkgSummary = regexp.MustCompile(`^(ok|FAIL)\s+\S+\s+(?:([0-9.]+)s|\(cached\))`)
	reGoFailLoc    = regexp.MustCompile(`^\s+([A-Za-z0-9_./-]+\.go:\d+):\s*(.*)$`)
	rePytestCount  = regexp.MustCompile(`(\d+)\s+(passed|failed|skipped|errors?)`)
	rePytestDur    = regexp.MustCompile(`\bin\s+([0-9.]+)s\b`)
	rePytestFail   = regexp.MustCompile(`^FAILED\s+([^\s]+::[^\s]+)(?:\s+-\s+(.*))?$`)
	reVitestLine   = regexp.MustCompile(`(?i)^\s*Tests:?\s+(.+)$`)
	reVitestDur    = regexp.MustCompile(`(?i)(?:Duration|Time:)\s+([0-9.]+)\s*(ms|s)\b`)
	reVitestFail   = regexp.MustCompile(`^FAIL\s+([^\s]+\.(?:test|spec)\.[jt]sx?)\s*(.*)$`)
)

// ParseTestRunOutput parses go test, pytest, and vitest/jest command outputs into structured
// TestResultCardProps. Returns (_, false) when output does not contain recognized test results.
func ParseTestRunOutput(command, output string) (TestResultCardProps, bool) {
	cleaned := strings.TrimSpace(StripANSI(output))
	if cleaned == "" {
		return TestResultCardProps{}, false
	}
	cmdLower := strings.ToLower(strings.TrimSpace(command))
	lines := strings.Split(cleaned, "\n")

	if res, ok := parseGoTestOutput(cmdLower, lines); ok {
		return res, true
	}
	if res, ok := parsePytestOutput(cmdLower, lines); ok {
		return res, true
	}
	if res, ok := parseVitestOutput(cmdLower, lines); ok {
		return res, true
	}
	return TestResultCardProps{}, false
}

func parseGoTestOutput(cmdLower string, lines []string) (TestResultCardProps, bool) {
	var res TestResultCardProps
	var pkgPassed, pkgFailed int
	var caseDur, pkgDur float64
	var curFail *FailedTest
	seenGoSignal := strings.Contains(cmdLower, "go test")

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if m := reGoTestCase.FindStringSubmatch(trimmed); len(m) == 4 {
			seenGoSignal = true
			curFail = nil
			if sec, err := strconv.ParseFloat(m[3], 64); err == nil {
				caseDur += sec
			}
			switch m[1] {
			case "PASS":
				res.Passed++
			case "SKIP":
				res.Skipped++
			case "FAIL":
				res.Failed++
				res.Failures = append(res.Failures, FailedTest{Name: m[2]})
				curFail = &res.Failures[len(res.Failures)-1]
			}
			continue
		}
		if curFail != nil {
			if m := reGoFailLoc.FindStringSubmatch(raw); len(m) == 3 {
				if curFail.File == "" {
					curFail.File = m[1]
				}
				if curFail.Message == "" {
					curFail.Message = strings.TrimSpace(m[2])
				}
				continue
			}
		}
		if m := reGoPkgSummary.FindStringSubmatch(trimmed); len(m) == 3 {
			seenGoSignal = true
			curFail = nil
			if m[1] == "ok" {
				pkgPassed++
			} else {
				pkgFailed++
			}
			if m[2] != "" {
				if sec, err := strconv.ParseFloat(m[2], 64); err == nil {
					pkgDur += sec
				}
			}
		}
	}
	if !seenGoSignal {
		return TestResultCardProps{}, false
	}
	if res.Passed == 0 && res.Failed == 0 && res.Skipped == 0 {
		res.Passed = pkgPassed
		res.Failed = pkgFailed
	}
	if res.Passed+res.Failed+res.Skipped == 0 {
		return TestResultCardProps{}, false
	}
	dur := pkgDur
	if dur == 0 {
		dur = caseDur
	}
	res.Framework = "go test"
	res.Duration = time.Duration(dur * float64(time.Second))
	return res, true
}

func parsePytestOutput(cmdLower string, lines []string) (TestResultCardProps, bool) {
	var res TestResultCardProps
	seenPytest := strings.Contains(cmdLower, "pytest")
	var foundSummary bool

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if m := rePytestFail.FindStringSubmatch(trimmed); len(m) == 3 {
			seenPytest = true
			file, _, _ := strings.Cut(m[1], "::")
			res.Failures = append(res.Failures, FailedTest{
				Name:    m[1],
				File:    file,
				Message: strings.TrimSpace(m[2]),
			})
			continue
		}
		if strings.HasPrefix(trimmed, "==") && strings.HasSuffix(trimmed, "==") {
			matches := rePytestCount.FindAllStringSubmatch(trimmed, -1)
			if len(matches) > 0 {
				seenPytest = true
				foundSummary = true
				for _, m := range matches {
					n, _ := strconv.Atoi(m[1])
					switch {
					case m[2] == "passed":
						res.Passed = n
					case m[2] == "skipped":
						res.Skipped = n
					default:
						res.Failed += n
					}
				}
				if dm := rePytestDur.FindStringSubmatch(trimmed); len(dm) == 2 {
					if sec, err := strconv.ParseFloat(dm[1], 64); err == nil {
						res.Duration = time.Duration(sec * float64(time.Second))
					}
				}
			}
		}
	}
	if !seenPytest || (!foundSummary && len(res.Failures) == 0) {
		return TestResultCardProps{}, false
	}
	if res.Failed == 0 && len(res.Failures) > 0 {
		res.Failed = len(res.Failures)
	}
	if res.Passed+res.Failed+res.Skipped == 0 {
		return TestResultCardProps{}, false
	}
	res.Framework = "pytest"
	return res, true
}

func parseVitestOutput(cmdLower string, lines []string) (TestResultCardProps, bool) {
	var res TestResultCardProps
	seenVitest := strings.Contains(cmdLower, "vitest") || strings.Contains(cmdLower, "jest")
	var foundTests bool

	for _, raw := range lines {
		trimmed := strings.TrimSpace(raw)
		if m := reVitestFail.FindStringSubmatch(trimmed); len(m) == 3 {
			seenVitest = true
			name := strings.TrimSpace(m[2])
			if name == "" {
				name = m[1]
			}
			res.Failures = append(res.Failures, FailedTest{
				Name: name,
				File: m[1],
			})
			continue
		}
		if m := reVitestLine.FindStringSubmatch(trimmed); len(m) == 2 {
			counts := rePytestCount.FindAllStringSubmatch(m[1], -1)
			if len(counts) > 0 {
				foundTests = true
				for _, c := range counts {
					n, _ := strconv.Atoi(c[1])
					switch c[2] {
					case "passed":
						res.Passed = n
					case "failed":
						res.Failed = n
					case "skipped":
						res.Skipped = n
					}
				}
			}
			continue
		}
		if dm := reVitestDur.FindStringSubmatch(trimmed); len(dm) == 3 {
			if val, err := strconv.ParseFloat(dm[1], 64); err == nil {
				if strings.EqualFold(dm[2], "ms") {
					res.Duration = time.Duration(val * float64(time.Millisecond))
				} else {
					res.Duration = time.Duration(val * float64(time.Second))
				}
			}
		}
	}
	if !foundTests && !(seenVitest && len(res.Failures) > 0) {
		return TestResultCardProps{}, false
	}
	if res.Failed == 0 && len(res.Failures) > 0 {
		res.Failed = len(res.Failures)
	}
	if res.Passed+res.Failed+res.Skipped == 0 {
		return TestResultCardProps{}, false
	}
	res.Framework = "vitest"
	if strings.Contains(cmdLower, "jest") && !strings.Contains(cmdLower, "vitest") {
		res.Framework = "jest"
	}
	return res, true
}

func agentCodingCount(n int, word string, dot, ink style.Color, p design.Palette) {
	myui.Row().BaseStyle(agentCodingBadgeBase, style.Gap(5)).Children(func() {
		myui.Box().BaseStyle(agentCodingDot, style.Background(dot))
		agentLabel(fmt.Sprintf("%d %s", n, word), ink)
	})
}

// StackFrame is one frame of a StackTraceCard; App marks first-party code.
type StackFrame struct {
	Func string
	File string
	Line int
	Col  int
	App  bool
}

// StackTraceCardProps configures StackTraceCard. MaxFrames <= 0 means 8.
type StackTraceCardProps struct {
	Title       string
	Message     string
	Frames      []StackFrame
	MaxFrames   int
	OnOpenFrame func(StackFrame)
}

// StackTraceCard renders an error with clickable "file.go:line" frames; non-app frames dim.
// Labels: stack-trace-card, stack-frame-N.
func StackTraceCard(props StackTraceCardProps, p design.Palette) myui.Element {
	limit := props.MaxFrames
	if limit <= 0 {
		limit = 8
	}
	shown := props.Frames[:min(len(props.Frames), limit)]
	hidden := len(props.Frames) - len(shown)
	return agentCard("stack-trace-card", p, func() {
		myui.Row().BaseStyle(agentCodingHeaderRow).Children(func() {
			design.Icon("warn", 14, p.Berry)
			design.EllipsisText(props.Title, agentTitleAttrs, agentCodingFlexText, style.TextColor(p.Berry))
		})
		if props.Message != "" {
			agentBody(props.Message, p.Ink, 3)
		}
		if len(shown) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0)).Children(func() {
				for i, f := range shown {
					agentCodingFrameRow(i, f, props.OnOpenFrame, p)
				}
			})
		}
		if hidden > 0 {
			agentCaption(fmt.Sprintf("… %d more frames", hidden), p.Faint)
		}
	})
}

func agentCodingFrameRow(i int, f StackFrame, open func(StackFrame), p design.Palette) {
	fn, loc := p.Muted, p.Faint
	weight := design.FontWeightRegular
	if f.App {
		fn, loc, weight = p.Ink, p.Link, design.FontWeightSemibold
	}
	where := agentCodingShortPath(f.File)
	if f.Line > 0 {
		where += fmt.Sprintf(":%d", f.Line)
		if f.Col > 0 {
			where += fmt.Sprintf(":%d", f.Col)
		}
	}
	btn := myui.ButtonBase().Label(fmt.Sprintf("stack-frame-%d", i)).Tooltip(f.File).BaseStyle(
		agentCodingFrameButton,
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	)
	if open != nil {
		btn = btn.OnClick(func() { open(f) })
	}
	btn.Children(func() {
		design.EllipsisText(f.Func, agentMonoAttrs, agentCodingFlexText, style.FontWeight(weight), style.TextColor(fn))
		myui.Text(where).Style(agentMonoAttrs, style.NoShrink(true), style.TextColor(loc))
	})
}

// agentCodingShortPath keeps the last two path segments ("pkg/file.go").
func agentCodingShortPath(path string) string {
	parts := strings.Split(strings.TrimRight(path, "/"), "/")
	return strings.Join(parts[max(0, len(parts)-2):], "/")
}

// CommitCardProps configures CommitCard. Time/Now drive the relative-time text; a zero Now uses
// the wall clock and a zero Time hides it. AuthorPNG optionally overrides the generated avatar.
type CommitCardProps struct {
	SHA        string
	Subject    string
	Body       string
	Author     string
	AuthorRole string
	AuthorPNG  []byte
	Time       time.Time
	Now        time.Time
	Files      int
	Added      int
	Removed    int
	OnOpen     func()
	OnCopySHA  func()
}

// CommitCard renders a commit: short SHA pill, subject, optional body, author, age and stats.
// Labels: commit-card, commit-open, commit-copy-sha.
func CommitCard(props CommitCardProps, p design.Palette) myui.Element {
	sha := props.SHA
	if len(sha) > 7 {
		sha = sha[:7]
	}
	return agentCard("commit-card", p, func() {
		myui.Row().BaseStyle(agentCodingHeaderRow, style.Align(style.Start)).Children(func() {
			title := myui.ButtonBase().Label("commit-open").BaseStyle(agentCodingTitleButton, style.Grow(1))
			if props.OnOpen != nil {
				title = title.OnClick(props.OnOpen)
			}
			title.Children(func() {
				myui.Text(props.Subject).Style(agentTitleAttrs, style.SingleLine(false), style.MaxLines(2), style.TextColor(p.Ink))
			})
			pill := myui.ButtonBase().Label("commit-copy-sha").Tooltip("Copy SHA").BaseStyle(
				agentCodingPillButton,
				style.Background(p.Well),
				style.BorderColor(p.Line),
				style.Hover(style.BorderColor(p.LineStrong)),
				style.FocusVisible(style.BorderColor(p.Focus)),
			)
			if props.OnCopySHA != nil {
				pill = pill.OnClick(props.OnCopySHA)
			}
			pill.Children(func() {
				design.Icon("branch", 12, p.Muted)
				agentMono(sha, p.Ink)
				design.Icon("copy", 12, p.Faint)
			})
		})
		if props.Body != "" {
			agentBody(props.Body, p.Muted, 3)
		}
		myui.Row().BaseStyle(agentCodingHeaderRow).Children(func() {
			if props.Author != "" {
				design.Avatar(props.Author, props.AuthorRole, props.AuthorPNG, 20, p)
				design.EllipsisText(props.Author, agentLabelAttrs, style.MaxWidth(160), style.TextColor(p.Ink))
			}
			if !props.Time.IsZero() {
				agentCaption("· "+agentCodingRelTime(props.Time, props.Now), p.Faint)
			}
			agentSpacer()
			if props.Files > 0 {
				agentCaption(fmt.Sprintf("%d files", props.Files), p.Muted)
			}
			agentDiffStats(props.Added, props.Removed, p)
		})
	})
}

// agentCodingRelTime formats t relative to now: "just now", "5m ago", "3h ago", "2d ago".
func agentCodingRelTime(t, now time.Time) string {
	if now.IsZero() {
		now = time.Now()
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	default:
		return t.Format("Jan 2, 2006")
	}
}
