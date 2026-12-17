package trajectory

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

func sans(size float32, weight int, col style.Color) []style.Attr {
	return []style.Attr{
		design.FontSans(),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(col),
	}
}

func monoAttrs(size float32, weight int, col style.Color) []style.Attr {
	return []style.Attr{
		design.FontMono(),
		style.FontSize(size),
		style.FontWeight(weight),
		style.TextColor(col),
	}
}

// label renders single-line sans text.
func label(s string, size float32, weight int, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, weight, col), style.SingleLine(true))...)
}

// labelGrow renders single-line sans text that fills and truncates in a row.
func labelGrow(s string, size float32, weight int, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, weight, col), style.SingleLine(true), style.Grow(1), style.MinWidth(0))...)
}

// body renders wrapping sans text.
func body(s string, size float32, col style.Color) myui.Element {
	return myui.Text(s).Style(append(sans(size, 400, col), style.MinWidth(0))...)
}

// monoBody renders wrapping monospace text.
func monoBody(s string, size float32, col style.Color) myui.Element {
	return myui.Text(s).Style(append(monoAttrs(size, 400, col), style.MinWidth(0))...)
}

func toneFg(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.OkInk
	case ToneWheat:
		return p.WarnInk
	case ToneBerry, ToneBad:
		return p.Berry
	case ToneWater:
		return p.Water
	}
	return p.Muted
}

func toneBg(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.OkSoft
	case ToneWheat:
		return p.WarnSoft
	case ToneBerry, ToneBad:
		return p.BadSoft
	case ToneWater:
		return p.InfoSoft
	}
	return p.Hover
}

// toneBar is the solid waterfall colour of a tone.
func toneBar(p design.Palette, t StepTone) style.Color {
	switch t {
	case ToneLeaf:
		return p.Leaf
	case ToneWheat:
		return p.Wheat
	case ToneBerry, ToneBad:
		return p.Berry
	case ToneWater:
		return p.Water
	}
	return p.Faint
}

// pill renders a small tinted badge.
func pill(text string, bg, fg style.Color) myui.Element {
	return myui.Row().Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Background(bg),
		style.PaddingX(6),
		style.PaddingY(1),
	).Children(func() {
		label(text, 10, 600, fg)
	})
}

// toggleButton is a labeled button whose look follows a reactive selected state.
func toggleButton(id, text string, p design.Palette, selected func() bool, onClick func()) myui.Element {
	return myui.ButtonBase().Label(id).Style(
		style.Direction(style.Horizontal),
		style.Height(22),
		style.PaddingX(8),
		style.Gap(4),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
		style.Background(func() style.Color {
			if selected() {
				return p.Elevated
			}
			return style.Transparent
		}),
		style.Hover(style.Background(p.Hover)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(onClick).Children(func() {
		design.Text(text, design.RoleCaption, p, style.TextColor(func() style.Color {
			if selected() {
				return p.Ink
			}
			return p.Muted
		}), style.SingleLine(true))
	})
}

// segmentRail is the rounded track hosting toggleButtons.
func segmentRail(p design.Palette, id string) myui.Element {
	return myui.Row().Label(id).Style(
		style.NoShrink(true),
		style.Align(style.Center),
		style.Gap(2),
		style.Padding(2),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	)
}

// codeBox is a bordered monospace block surface.
func codeBox(p design.Palette) myui.Element {
	return myui.Column().Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(8, 10, 8, 10),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.CodeBg),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	)
}

const copiedFlash = 1500 * time.Millisecond

// copier writes to the clipboard (or hands the text to a caller callback) and flashes a "copied"
// state keyed by which button was used. Build it in the view body, never in a handler.
type copier struct {
	ctx      *myui.Context
	onCopy   func(text string)
	flashed  *myui.Signal[string]
	cancelFn func()
}

func newCopier(onCopy func(text string)) *copier {
	return &copier{ctx: myui.Current(), onCopy: onCopy, flashed: myui.NewSignal("")}
}

func (c *copier) copy(key, text string) {
	if c.onCopy != nil {
		c.onCopy(text)
	} else {
		c.ctx.WriteClipboard(text)
	}
	if c.cancelFn != nil {
		c.cancelFn()
	}
	c.flashed.Set(key)
	c.cancelFn = c.ctx.After(copiedFlash, func() { c.flashed.Set("") })
}

// is reports reactively whether key is the button currently flashing "copied".
func (c *copier) is(key string) func() bool {
	return func() bool { return c.flashed.Get() == key }
}

// Labels. Existing locale catalog keys are reused where one fits; everything else is a plain
// English fallback kept in this single file so a later i18n pass can swap it in one place.

func lblAll() string     { return locales.CommonAll() }
func lblCancel() string  { return locales.CommonCancel() }
func lblClose() string   { return locales.CommonClose() }
func lblSave() string    { return locales.CommonSave() }
func lblCopy() string    { return locales.ChatCopy() }
func lblCopied() string  { return locales.WebBaseRichCopied() }
func lblRunning() string { return locales.ChatRunning() }
func lblRetry() string   { return locales.ChatRetry() }
func lblInput() string   { return locales.ChatInput() }
func lblOutput() string  { return locales.ChatOutput() }

func lblKindError() string   { return "Error" }
func lblKindAsked() string   { return "Asked" }
func lblKindReply() string   { return "Reply" }
func lblKindThought() string { return "Thought" }
func lblKindTool() string    { return "Tool" }
func lblKindStatus() string  { return "Status" }
func lblKindTurn() string    { return "Turn" }

func lblTokensInOut(in, out string) string { return fmt.Sprintf("%s in / %s out", in, out) }
func lblRunsN(n int64) string {
	if n == 1 {
		return "1 run"
	}
	return fmt.Sprintf("%d runs", n)
}
func lblStepsN(n int64) string {
	if n == 1 {
		return "1 step"
	}
	return fmt.Sprintf("%d steps", n)
}
func lblModelTime(took string) string { return "model " + took }
func lblToolTime(took string) string  { return "tools " + took }
func lblCacheHit(pct int) string      { return fmt.Sprintf("%d%% cache hit", pct) }
func lblRunN(n int) string            { return fmt.Sprintf("Run %d", n) }
func lblEarlier() string              { return "Earlier" }
func lblPayload() string              { return "Payload" }
func lblResult() string               { return "Result" }
func lblSummary() string              { return "Summary" }
func lblSubagentRoot() string         { return "Root" }

func lblFilter(f StepFilter) string {
	switch f {
	case StepFilterTools:
		return "Tools"
	case StepFilterThoughts:
		return "Thoughts"
	case StepFilterMessages:
		return "Messages"
	case StepFilterErrors:
		return "Errors"
	}
	return lblAll()
}

func lblScale(s SwimlaneScale) string {
	if s == ScaleWall {
		return "Wall-clock"
	}
	return "Duration"
}

func lblLane(l string) string {
	switch l {
	case "asked":
		return "Input"
	case "model":
		return "Model"
	}
	return "Tools"
}

func lblInspectorTab(t InspectorTab) string {
	switch t {
	case InspectorPayload:
		return lblPayload()
	case InspectorResult:
		return lblResult()
	}
	return lblSummary()
}

const (
	// SummaryPreviewMaxLines caps a Summary-tab block.
	SummaryPreviewMaxLines = 14
	// SummaryPreviewMaxChars caps a Summary-tab block regardless of line count.
	SummaryPreviewMaxChars = 2400
	// FullTabMaxChars caps the Payload/Result full views.
	FullTabMaxChars = 32000
)

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]")

// StripANSI removes ANSI SGR/CSI escape sequences from tool output.
func StripANSI(raw string) string { return ansiRe.ReplaceAllString(raw, "") }

// Preview is a clamped text block and whether it was cut.
type Preview struct {
	Text      string
	Truncated bool
}

func cutRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

// ClampPreview strips ANSI and keeps at most maxLines lines / SummaryPreviewMaxChars characters.
func ClampPreview(raw string, maxLines int) Preview {
	clean := StripANSI(raw)
	lines := strings.Split(strings.ReplaceAll(clean, "\r\n", "\n"), "\n")
	chars := len([]rune(clean))
	if len(lines) <= maxLines && chars <= SummaryPreviewMaxChars {
		return Preview{Text: clean}
	}
	if len(lines) > maxLines {
		sliced := strings.Join(lines[:maxLines], "\n")
		if len([]rune(sliced)) > SummaryPreviewMaxChars {
			sliced = cutRunes(sliced, SummaryPreviewMaxChars) + "…"
		}
		return Preview{Text: fmt.Sprintf("%s\n… (+%d lines)", sliced, len(lines)-maxLines), Truncated: true}
	}
	return Preview{
		Text:      fmt.Sprintf("%s… (+%d chars)", cutRunes(clean, SummaryPreviewMaxChars), chars-SummaryPreviewMaxChars),
		Truncated: true,
	}
}

// ClampFullText strips ANSI and caps the text at FullTabMaxChars.
func ClampFullText(raw string) string {
	clean := StripANSI(raw)
	n := len([]rune(clean))
	if n <= FullTabMaxChars {
		return clean
	}
	return fmt.Sprintf("%s\n… (+%d chars)", cutRunes(clean, FullTabMaxChars), n-FullTabMaxChars)
}

var winAbsRe = regexp.MustCompile(`^[A-Za-z]:[/\\]`)

// ResolveTargetPath resolves a tool target path against the session cwd. Absolute paths pass through.
func ResolveTargetPath(path, sessionCwd string) string {
	if sessionCwd == "" || strings.HasPrefix(path, "/") || winAbsRe.MatchString(path) {
		return path
	}
	base := strings.TrimRight(sessionCwd, "/")
	rel := strings.TrimPrefix(path, "./")
	if base == "" {
		return path
	}
	return base + "/" + rel
}

func itoa(n int) string { return fmt.Sprintf("%d", n) }

// firstLine returns the first non-empty line of s, cut to max runes with an ellipsis.
func firstLine(s string, max int) string {
	for line := range strings.SplitSeq(StripANSI(s), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			if r := []rune(line); len(r) > max {
				return string(r[:max]) + "…"
			}
			return line
		}
	}
	return ""
}
