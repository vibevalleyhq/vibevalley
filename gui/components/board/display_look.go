package board

import (
	"fmt"
	"slices"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

	"vibevalley.dev/vibevalley/locales"
)

// BoardLook is the persisted presentation of the Issue Board/List/Timeline/Calendar views.
// Every field is a closed vocabulary; callers decode once at the edge.
type BoardLook struct {
	View      string // "board" | "list" | "timeline" | "calendar"
	Grouping  string // "status" | "repo" | "agent" | "none"
	Ordering  string // "manual" | "priority" | "updated" | "created"
	GroupBy   string // "none" | "repo" | "owner" | "agent" | "priority" | "parent"
	Hierarchy string // "all" | "top_level" | "parents_only"
	Density   string // "comfortable" | "compact"
	Fields    IssueFieldVisibility
}

// IssueFieldKey names a toggleable issue metadata slot.
type IssueFieldKey string

// IssueFieldKeys lists the toggleable slots in display order.
var IssueFieldKeys = []IssueFieldKey{"number", "priority", "repo", "owner", "agent", "tags", "dates", "progress", "preview"}

// IssueFieldVisibility records the slots a user switched off. The zero value shows every slot.
type IssueFieldVisibility struct {
	Hidden map[IssueFieldKey]bool
}

// Shown reports whether key is visible.
func (v IssueFieldVisibility) Shown(key IssueFieldKey) bool { return !v.Hidden[key] }

// Toggled returns a copy with key flipped.
func (v IssueFieldVisibility) Toggled(key IssueFieldKey) IssueFieldVisibility {
	next := make(map[IssueFieldKey]bool, len(v.Hidden)+1)
	for k, off := range v.Hidden {
		if off {
			next[k] = true
		}
	}
	if next[key] {
		delete(next, key)
	} else {
		next[key] = true
	}
	return IssueFieldVisibility{Hidden: next}
}

// DefaultBoardLook is the look a fresh machine starts with.
func DefaultBoardLook() BoardLook {
	return BoardLook{View: "board", Grouping: "status", Ordering: "manual", GroupBy: "none", Hierarchy: "all", Density: "comfortable"}
}

// normalized fills empty vocabulary fields with defaults.
func (l BoardLook) normalized() BoardLook {
	d := DefaultBoardLook()
	if l.View == "" {
		l.View = d.View
	}
	if l.Grouping == "" {
		l.Grouping = d.Grouping
	}
	if l.Ordering == "" {
		l.Ordering = d.Ordering
	}
	if l.GroupBy == "" {
		l.GroupBy = d.GroupBy
	}
	if l.Hierarchy == "" {
		l.Hierarchy = d.Hierarchy
	}
	if l.Density == "" {
		l.Density = d.Density
	}
	return l
}

// IsLookCustomized reports whether any presentation setting (excluding the active view tab) differs from the default.
func IsLookCustomized(l BoardLook) bool {
	l = l.normalized()
	d := DefaultBoardLook()
	if l.Grouping != d.Grouping || l.Ordering != d.Ordering || l.GroupBy != d.GroupBy || l.Hierarchy != d.Hierarchy || l.Density != d.Density {
		return true
	}
	for _, k := range IssueFieldKeys {
		if !l.Fields.Shown(k) {
			return true
		}
	}
	return false
}

// ResetBoardLook restores every presentation setting to its default while keeping the active view tab.
func ResetBoardLook(l BoardLook) BoardLook {
	d := DefaultBoardLook()
	d.View = l.normalized().View
	return d
}

// ToggleBoardField returns a copy of l with one metadata slot flipped.
func ToggleBoardField(l BoardLook, key IssueFieldKey) BoardLook {
	l = l.normalized()
	l.Fields = l.Fields.Toggled(key)
	return l
}

// BoardLookMenuProps configures the Display popover.
type BoardLookMenuProps struct {
	Look     BoardLook
	OnChange func(next BoardLook)
}

type lookOpt struct {
	id    string
	label func() string
}

var (
	lookGroupBys = []lookOpt{
		{"none", locales.BoardLookNone}, {"repo", locales.BoardLookRepo}, {"owner", locales.BoardAssignee}, {"agent", locales.ChatAgent}, {"priority", locales.BoardPriority}, {"parent", locales.BoardParentIssue},
	}
	lookGroupings = []lookOpt{{"status", locales.BoardLookStatus}, {"repo", locales.BoardLookRepo}, {"agent", locales.ChatAgent}, {"none", locales.BoardLookNone}}
	lookHierarchy = []lookOpt{{"all", locales.CommonAll}, {"top_level", locales.BoardLookTopLevel}, {"parents_only", locales.BoardLookParentsOnly}}
	lookOrdering  = []lookOpt{{"manual", locales.BoardLookManual}, {"priority", locales.BoardPriority}, {"updated", locales.BoardLookUpdated}, {"created", locales.BoardLookCreated}}
	lookDensity   = []lookOpt{{"comfortable", locales.BoardLookComfortable}, {"compact", locales.BoardLookCompact}}
	lookKeys      = []struct {
		say  func() string
		caps string
	}{
		{locales.BoardNewIssue, "C"}, {locales.BoardLookMove, "J K"}, {locales.BoardLookPeek, "↵"}, {locales.BoardLookOpen, "E"}, {locales.BoardLookShortcuts, "?"},
	}
)

func lookFieldLabel(k IssueFieldKey) string {
	switch k {
	case "number":
		return locales.BoardLookNumber()
	case "priority":
		return locales.BoardPriority()
	case "repo":
		return locales.BoardLookRepo()
	case "owner":
		return locales.BoardAssignee()
	case "agent":
		return locales.ChatAgent()
	case "tags":
		return locales.BoardTags()
	case "dates":
		return locales.BoardLookDates()
	case "progress":
		return locales.BoardLookProgress()
	default:
		return locales.BoardPreview()
	}
}

// lookNotes explains the interplay between settings, as the legacy Display panel did.
func lookNotes(l BoardLook) []string {
	var notes []string
	if l.View == "board" && l.GroupBy == "none" {
		notes = append(notes, locales.BoardLookLanes())
	}
	if l.Ordering != "manual" {
		notes = append(notes, locales.BoardLookAutoOrder())
	}
	if l.View != "board" && l.Ordering == "manual" {
		notes = append(notes, locales.BoardLookKeepOrder())
	}
	return notes
}

func lookRowLabel(p design.Palette, text string) {
	myui.Text(text).Style(
		style.Width(80), style.NoShrink(true),
		design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
		style.TextColor(p.Muted), style.SingleLine(true))
}

func lookSegmentRow(p design.Palette, title, testPrefix string, opts []lookOpt, active string, pick func(id string)) {
	segs := make([]design.SegmentedOption, len(opts))
	for i, o := range opts {
		segs[i] = design.SegmentedOption{ID: o.id, Label: o.label(), TestLabel: testPrefix + o.id}
	}
	// Keep the radio group intact when its translated labels need the full row.
	myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.GapX(10), style.GapY(4)).Children(func() {
		lookRowLabel(p, title)
		sel := myui.NewSignal(max(0, slices.IndexFunc(segs, func(o design.SegmentedOption) bool { return o.ID == active })))
		design.Segmented(sel, segs, false, p).OnChange(func() {
			if pick != nil {
				pick(segs[sel.Peek()].ID)
			}
		})
	})
}

func lookChip(p design.Palette, testID, text string, active bool, onClick func()) {
	bg, border, fg := p.Page, p.Line, p.Muted
	if active {
		bg, border, fg = p.Selected, p.Accent, p.Ink
	}
	myui.ButtonBase().
		Label(testID).
		Style(
			style.Height(22), style.PaddingX(8), style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM), style.Background(bg),
			style.BorderWidth(1), style.BorderColor(border), style.Cursor(style.CursorPointer),
			style.Hover(style.BorderColor(p.LineStrong)),
		).
		OnClick(onClick).
		Children(func() {
			myui.Text(text).Style(
				design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg), style.SingleLine(true))
		})
}

// BoardLookPanel renders the Display panel body: GroupBy, Hierarchy, Ordering, Density,
// issue field visibility toggles, keyboard hints, interplay notes and Reset.
func BoardLookPanel(p design.Palette, props BoardLookMenuProps) {
	look := props.Look.normalized()
	emit := func(next BoardLook) {
		if props.OnChange != nil {
			props.OnChange(next)
		}
	}
	listing := look.View == "board" || look.View == "list"
	sectionRule := func() {
		myui.Box().Style(style.Width(style.Percent(100)), style.Height(1), style.Background(p.Line))
	}

	myui.Column().
		Label("look-menu").
		Style(
			style.Width(360), style.Padding(12), style.Gap(10),
			style.Radius(design.DefaultRadii.LG), style.Background(p.Elevated),
			style.BorderWidth(1), style.BorderColor(p.Line),
		).
		Children(func() {
			if listing {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(10)).Children(func() {
					lookRowLabel(p, locales.BoardLookGroupBy())
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Wrap(true), style.Gap(4)).Children(func() {
						for _, o := range lookGroupBys {
							opt := o
							lookChip(p, "look-groupby-"+opt.id, opt.label(), look.GroupBy == opt.id, func() {
								next := look
								next.GroupBy = opt.id
								emit(next)
							})
						}
					})
				})
			}
			if look.View == "list" && look.GroupBy == "none" {
				lookSegmentRow(p, locales.BoardLookGrouping(), "look-grouping-", lookGroupings, look.Grouping, func(id string) {
					next := look
					next.Grouping = id
					emit(next)
				})
			}
			lookSegmentRow(p, locales.BoardLookHierarchy(), "look-hierarchy-", lookHierarchy, look.Hierarchy, func(id string) {
				next := look
				next.Hierarchy = id
				emit(next)
			})
			if listing {
				lookSegmentRow(p, locales.BoardLookOrder(), "look-ordering-", lookOrdering, look.Ordering, func(id string) {
					next := look
					next.Ordering = id
					emit(next)
				})
			}
			lookSegmentRow(p, locales.BoardLookDensity(), "look-density-", lookDensity, look.Density, func(id string) {
				next := look
				next.Density = id
				emit(next)
			})

			sectionRule()
			myui.Text(locales.BoardLookFields()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
			myui.Row().Label("look-fields").Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(6)).Children(func() {
				for _, k := range IssueFieldKeys {
					key := k
					lookChip(p, "look-field-"+string(key), lookFieldLabel(key), look.Fields.Shown(key), func() {
						emit(ToggleBoardField(look, key))
					})
				}
			})

			sectionRule()
			myui.Text(locales.BoardLookKeys()).Style(design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
			myui.Row().Label("look-keys").Style(style.Width(style.Percent(100)), style.Wrap(true), style.Gap(12), style.Align(style.Center)).Children(func() {
				for _, k := range lookKeys {
					hint := k
					myui.Row().Style(style.Align(style.Center), style.Gap(4)).Children(func() {
						design.KeyCap(hint.caps, p)
						myui.Text(hint.say()).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
					})
				}
			})

			if notes := lookNotes(look); len(notes) > 0 {
				sectionRule()
				myui.Column().Label("look-notes").Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
					for _, n := range notes {
						myui.Text(n).Style(design.FontSans(), style.FontSize(11), style.TextColor(p.Muted))
					}
				})
			}
			if IsLookCustomized(look) {
				design.ActionButton(locales.BoardLookReset(), design.ButtonGhost, p).
					Label("look-reset").
					OnClick(func() { emit(ResetBoardLook(look)) })
			}
		})
}

// BoardLookMenu renders the Display trigger button (with an active dot when the look is
// customised) and its anchored popover holding BoardLookPanel.
func BoardLookMenu(p design.Palette, props BoardLookMenuProps) {
	open := myui.NewSignal(false)
	changed := IsLookCustomized(props.Look)
	trigger := myui.ButtonBase().
		Label("look-display").
		Style(
			style.Height(28), style.PaddingX(10), style.Gap(6), style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD), style.Background(p.Page),
			style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() { open.Set(!open.Peek()) }).
		Children(func() {
			design.Icon("settings", 14, p.Muted)
			myui.Text(locales.BoardDisplay()).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Ink), style.SingleLine(true))
			if changed {
				design.StatusDot(6, p.Leaf).Label("look-active-dot")
			}
		})
	design.Popover(trigger, open, design.PopoverOptions{}, func() {
		BoardLookPanel(p, props)
	}, p)
}

// OlderLinkProps configures the folded-older-closed-issues link under a lane or list group.
type OlderLinkProps struct {
	Hidden    int
	TotalHint string
	OnClick   func()
}

// OlderLink shows how many older closed issues are folded away, or offers the way back to recent ones.
func OlderLink(p design.Palette, props OlderLinkProps) {
	myui.Column().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(2)).
		Children(func() {
			if props.Hidden > 0 || props.OnClick != nil {
				text := "Back to recent"
				if props.Hidden > 0 {
					text = fmt.Sprintf("%d earlier", props.Hidden)
				}
				myui.ButtonBase().
					Label("board-older-link").
					Style(
						style.AlignSelf(style.Center), style.PaddingX(10), style.PaddingY(4),
						style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						if props.OnClick != nil {
							props.OnClick()
						}
					}).
					Children(func() {
						myui.Text(text).Style(
							design.FontSans(), style.FontSize(11), style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Muted), style.Underline(true), style.SingleLine(true))
					})
			}
			if props.TotalHint != "" {
				myui.Text(props.TotalHint).
					Label("board-older-hint").
					Style(
						design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightRegular),
						style.TextColor(p.Faint), style.SingleLine(true))
			}
		})
}
