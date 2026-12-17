package rich

import (
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// ShortTitleChars is the maximum number of runes shown in an issue chip before trailing off with an ellipsis.
const ShortTitleChars = 18

// IssueStatusTone maps an issue lifecycle status string onto a semantic palette tone.
type IssueStatusTone string

const (
	IssueStatusToneFaint IssueStatusTone = "faint"
	IssueStatusToneMuted IssueStatusTone = "muted"
	IssueStatusToneWater IssueStatusTone = "water"
	IssueStatusToneWheat IssueStatusTone = "wheat"
	IssueStatusToneLeaf  IssueStatusTone = "leaf"
)

// IssueEntry is a primitive, protocol-agnostic summary of one issue for IssueDirectory.
type IssueEntry struct {
	Number int64
	Title  string
	Status string
}

// IssueChip holds the compact metadata rendered for an inline `#N` issue reference.
type IssueChip struct {
	Status string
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
func (c IssueChip) Tone() IssueStatusTone {
	return IssueStatusToneOf(c.Status)
}

// IssueStatusToneOf returns the semantic tone for any issue status string.
func IssueStatusToneOf[S ~string](status S) IssueStatusTone {
	switch string(status) {
	case "todo":
		return IssueStatusToneMuted
	case "in_progress":
		return IssueStatusToneWater
	case "in_review":
		return IssueStatusToneWheat
	case "done":
		return IssueStatusToneLeaf
	default:
		return IssueStatusToneFaint
	}
}

// IssueStatusColor maps an IssueStatusTone to a palette color.
func IssueStatusColor(tone IssueStatusTone, p design.Palette) style.Color {
	switch tone {
	case IssueStatusToneMuted:
		return p.Muted
	case IssueStatusToneWater:
		return p.Water
	case IssueStatusToneWheat:
		return p.Wheat
	case IssueStatusToneLeaf:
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

// Set replaces the directory contents from entries and returns the current revision
// (unchanged when the chip map is identical).
func (d *IssueDirectory) Set(entries []IssueEntry) uint32 {
	next := make(map[uint32]IssueChip, len(entries))
	for _, iss := range entries {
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
func SetIssueDirectory(entries []IssueEntry) uint32 {
	return defaultIssueDirectory.Set(entries)
}

// IssueDirectoryRevision returns the global issue directory revision.
func IssueDirectoryRevision() uint32 {
	return defaultIssueDirectory.Revision()
}

// LookupIssueChip looks up an issue chip in the global directory.
func LookupIssueChip(number uint32) (IssueChip, bool) {
	return defaultIssueDirectory.Chip(number)
}

// IssueStatusLabel returns the localized display label for an issue status string.
func IssueStatusLabel(st string) string {
	switch st {
	case "backlog":
		return locales.SharedStatusBacklog()
	case "todo":
		return locales.SharedStatusTodo()
	case "in_progress":
		return locales.SharedStatusInProgress()
	case "in_review":
		return locales.SharedStatusInReview()
	case "done":
		return locales.SharedStatusDone()
	case "canceled":
		return locales.SharedStatusCanceled()
	default:
		return st
	}
}

// IssueStatusTagTone maps an issue status string to a design.TagTone badge color.
func IssueStatusTagTone(st string) design.TagTone {
	switch st {
	case "done":
		return design.TagToneOk
	case "canceled":
		return design.TagToneBad
	case "in_review":
		return design.TagToneWait
	case "in_progress", "todo":
		return design.TagToneInfo
	default:
		return design.TagToneNeutral
	}
}

// RenderIssueChip renders a clickable `#N` issue chip with status dot, number, and short title
// (or compact `#N` on repeated occurrences) and a full-title + status tooltip.
func RenderIssueChip(
	p design.Palette,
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
		statusLabel := IssueStatusLabel(chip.Status)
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
		style.Radius(design.DefaultRadii.SM),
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
			design.StatusDot(6, dotColor)
		}
		myui.Text(labelText).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
	})
}
