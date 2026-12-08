package rich

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// ShortTitleChars is the maximum number of runes shown in an issue chip before trailing off with an ellipsis.
const ShortTitleChars = 18

// IssueChip holds the compact metadata rendered for an inline `#N` issue reference.
type IssueChip struct {
	Status protocol.IssueStatus
	Title  string
}

// ShortTitle trims and truncates the title to ShortTitleChars runes, appending "…" when truncated.
func (c IssueChip) ShortTitle() string {
	trimmed := strings.TrimSpace(c.Title)
	runes := []rune(trimmed)
	if len(runes) <= ShortTitleChars {
		return trimmed
	}
	cut := strings.TrimRight(string(runes[:ShortTitleChars]), " \t\n\r")
	return cut + "…"
}

// Tone returns the semantic IssueStatusTone for this chip's status.
func (c IssueChip) Tone() protocol.IssueStatusTone {
	return IssueStatusToneOf(c.Status)
}

// IssueStatusToneOf returns the semantic tone for an IssueStatus.
func IssueStatusToneOf(status protocol.IssueStatus) protocol.IssueStatusTone {
	for _, spec := range protocol.AllIssueStatusSpecs() {
		if spec.Status == status {
			return spec.Tone
		}
	}
	return protocol.IssueStatusToneFaint
}

// IssueStatusColor maps an IssueStatusTone to a palette color.
func IssueStatusColor(tone protocol.IssueStatusTone, p components.Palette) style.Color {
	switch tone {
	case protocol.IssueStatusToneMuted:
		return p.Muted
	case protocol.IssueStatusToneWater:
		return p.Water
	case protocol.IssueStatusToneWheat:
		return p.Wheat
	case protocol.IssueStatusToneLeaf:
		return p.Leaf
	default:
		return p.Faint
	}
}

// IssueDirectory stores a concurrency-safe lookup table from issue number to IssueChip
// with a monotonically increasing revision counter that only bumps when entries change.
type IssueDirectory struct {
	mu       sync.RWMutex
	entries  map[uint32]IssueChip
	revision atomic.Uint32
}

// NewIssueDirectory constructs an empty IssueDirectory.
func NewIssueDirectory() *IssueDirectory {
	return &IssueDirectory{
		entries: make(map[uint32]IssueChip),
	}
}

// Set replaces the directory contents from issues and returns the current revision
// (unchanged when the chip map is identical).
func (d *IssueDirectory) Set(issues []protocol.Issue) uint32 {
	next := make(map[uint32]IssueChip, len(issues))
	for _, iss := range issues {
		if iss.Number < 0 || iss.Number > int64(^uint32(0)) {
			continue
		}
		next[uint32(iss.Number)] = IssueChip{
			Status: iss.Status,
			Title:  iss.Title,
		}
	}
	d.mu.Lock()
	if maps.Equal(d.entries, next) {
		d.mu.Unlock()
		return d.revision.Load()
	}
	d.entries = next
	rev := d.revision.Add(1)
	d.mu.Unlock()
	return rev
}

// Revision returns the current directory revision counter.
func (d *IssueDirectory) Revision() uint32 {
	return d.revision.Load()
}

// Chip looks up the IssueChip for issue number.
func (d *IssueDirectory) Chip(number uint32) (IssueChip, bool) {
	d.mu.RLock()
	chip, ok := d.entries[number]
	d.mu.RUnlock()
	return chip, ok
}

var defaultIssueDirectory = NewIssueDirectory()

// SetIssueDirectory replaces the global issue chip directory and returns its revision.
func SetIssueDirectory(issues []protocol.Issue) uint32 {
	return defaultIssueDirectory.Set(issues)
}

// IssueDirectoryRevision returns the global issue directory revision.
func IssueDirectoryRevision() uint32 {
	return defaultIssueDirectory.Revision()
}

// LookupIssueChip looks up an issue chip in the global directory.
func LookupIssueChip(number uint32) (IssueChip, bool) {
	return defaultIssueDirectory.Chip(number)
}

func issueStatusLabel(st protocol.IssueStatus) string {
	switch st {
	case protocol.IssueStatusBacklog:
		return locales.SharedStatusBacklog()
	case protocol.IssueStatusTodo:
		return locales.SharedStatusTodo()
	case protocol.IssueStatusInProgress:
		return locales.SharedStatusInProgress()
	case protocol.IssueStatusInReview:
		return locales.SharedStatusInReview()
	case protocol.IssueStatusDone:
		return locales.SharedStatusDone()
	case protocol.IssueStatusCanceled:
		return locales.SharedStatusCanceled()
	default:
		return string(st)
	}
}

// RenderIssueChip renders a clickable `#N` issue chip with status dot, number, and short title
// (or compact `#N` on repeated occurrences) and a full-title + status tooltip.
func RenderIssueChip(
	p components.Palette,
	number uint32,
	compact bool,
	dir *IssueDirectory,
	onPress func(uint32),
) myui.Element {
	if dir == nil {
		dir = defaultIssueDirectory
	}

	chip, found := dir.Chip(number)
	labelText := fmt.Sprintf("#%d", number)
	tooltipText := labelText
	dotColor := p.Faint
	showDot := false

	if found {
		dotColor = IssueStatusColor(chip.Tone(), p)
		statusLabel := issueStatusLabel(chip.Status)
		if !compact {
			showDot = true
			if short := chip.ShortTitle(); short != "" {
				labelText = fmt.Sprintf("#%d %s", number, short)
			}
		}
		if title := strings.TrimSpace(chip.Title); title != "" {
			tooltipText = fmt.Sprintf("#%d %s · %s", number, title, statusLabel)
		} else {
			tooltipText = fmt.Sprintf("#%d · %s", number, statusLabel)
		}
	}

	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(5),
		style.PaddingY(1),
		style.MarginX(2),
		style.Radius(components.DefaultRadii.SM),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(labelText).Tooltip(tooltipText)

	if onPress != nil {
		num := number
		el = el.OnClick(func() {
			onPress(num)
		})
	}

	return el.Children(func() {
		if showDot {
			components.StatusDot(6, dotColor)
		}
		myui.Text(labelText).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeXS.Size),
			style.FontWeight(500),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
	})
}
