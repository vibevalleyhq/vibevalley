package board

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// quietTriggerStyle returns the shared Papertrails borderless-at-rest trigger styling for inspector rows.
func quietTriggerStyle(p design.Palette) []style.Attr {
	return []style.Attr{
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.MinHeight(28),
		style.PaddingX(6),
		style.PaddingY(4),
		style.Gap(6),
		style.Align(style.Center),
		style.Justify(style.Start),
		style.Radius(design.DefaultRadii.MD),
		style.Background(style.Transparent),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	}
}

// OwnerOption describes a selectable human or agent owner with runtime readiness.
type OwnerOption struct {
	Ref          protocol.ActorRef
	Name         string
	RuntimeLabel string
	Ready        bool
}

// OwnerPickerProps configures the interactive OwnerPicker property editor.
type OwnerPickerProps struct {
	Current  *protocol.ActorRef
	Options  []OwnerOption
	OnSelect func(next *protocol.ActorRef)
}

// OwnerPicker renders a quiet Assignee property row whose popover lists Unassigned,
// human owners, and agents with runtime readiness indicators (zero horizontal overflow).
func OwnerPicker(p design.Palette, props OwnerPickerProps) {
	open := myui.NewSignal(false)
	query := myui.NewSignal("")
	curOpt := findCurrentOwnerOption(props.Current, props.Options)

	Property(p, PropertyProps{
		Label: locales.BoardAssignee(),
		Icon:  "agents",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("owner-picker").
				Style(quietTriggerStyle(p)...).
				OnClick(func() { query.Set(""); open.Set(!open.Peek()) }).
				Children(func() {
					renderOwnerPickerTriggerContent(p, props.Current, curOpt)
				})
			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 248, Placement: &place}, func() {
				renderOwnerPickerPopover(p, props, open, query)
			}, p)
		},
	})
}

func findCurrentOwnerOption(current *protocol.ActorRef, options []OwnerOption) *OwnerOption {
	if current == nil || current.Id == "" {
		return nil
	}
	for i := range options {
		o := options[i]
		if o.Ref.Kind == current.Kind && o.Ref.Id == current.Id {
			return &o
		}
	}
	return nil
}

func renderOwnerPickerTriggerContent(p design.Palette, current *protocol.ActorRef, curOpt *OwnerOption) {
	if current == nil || current.Id == "" {
		design.Ellipsis(locales.DashboardUnassigned(), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
		return
	}
	name := current.Id
	kind := string(current.Kind)
	showReady, ready := false, false
	if curOpt != nil {
		if trimmed := strings.TrimSpace(curOpt.Name); trimmed != "" {
			name = trimmed
		}
		showReady = curOpt.Ref.Kind == protocol.ActorRefKindAgent
		ready = curOpt.Ready
	}
	design.AgentAvatar(name, kind, 16, p)
	design.Ellipsis(name, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
	if showReady {
		dotCol := p.Berry
		if ready {
			dotCol = p.Leaf
		}
		design.StatusDot(6, dotCol)
	}
}

func renderOwnerPickerPopover(p design.Palette, props OwnerPickerProps, open *myui.Signal[bool], query *myui.Signal[string]) {
	myui.Column().Label("owner-picker-popover").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		if len(props.Options) > 4 {
			design.TextField(query, locales.SharedActionSearch(), p).
				AutoFocus().Label("owner-search-input").
				Style(style.Width(style.Percent(100)))
		}
		myui.Dynamic(func() {
			q := strings.ToLower(strings.TrimSpace(query.Get()))
			renderOwnerPickerOptionList(p, props, open, q)
		})
	})
}

func renderOwnerPickerOptionList(p design.Palette, props OwnerPickerProps, open *myui.Signal[bool], q string) {
	unassignedActive := props.Current == nil || props.Current.Id == ""
	myui.Column().Style(style.Width(style.Percent(100)), style.MaxHeight(292), style.Overflow(style.Scroll), style.Gap(2)).Children(func() {
		matches := 0
		if q == "" || strings.Contains(strings.ToLower(locales.DashboardUnassigned()), q) {
			matches++
			ownerPopoverRow(p, "owner-option-none", locales.DashboardUnassigned(), "", "", false, false, unassignedActive, func() {
				open.Set(false)
				if props.OnSelect != nil && !unassignedActive {
					props.OnSelect(nil)
				}
			})
		}
		for _, opt := range props.Options {
			if renderOwnerPickerOptionRow(p, props, open, opt, q) {
				matches++
			}
		}
		if matches == 0 {
			design.Text(locales.BoardNoOwners(), design.RoleMuted, p, style.Padding(8)).Label("owner-empty")
		}
	})
}

func renderOwnerPickerOptionRow(
	p design.Palette,
	props OwnerPickerProps,
	open *myui.Signal[bool],
	o OwnerOption,
	q string,
) bool {
	displayName := strings.TrimSpace(o.Name)
	if displayName == "" {
		displayName = o.Ref.Id
	}
	if q != "" && !strings.Contains(strings.ToLower(displayName+" "+o.RuntimeLabel+" "+o.Ref.Id), q) {
		return false
	}
	active := props.Current != nil && props.Current.Kind == o.Ref.Kind && props.Current.Id == o.Ref.Id
	showReady := o.Ref.Kind == protocol.ActorRefKindAgent
	ownerPopoverRow(p, "owner-option-"+o.Ref.Id, displayName, string(o.Ref.Kind), o.RuntimeLabel, showReady, o.Ready, active, func() {
		open.Set(false)
		if props.OnSelect != nil && !active {
			ref := o.Ref
			props.OnSelect(&ref)
		}
	})
	return true
}

func ownerPopoverRow(
	p design.Palette,
	label, name, kind, runtimeLabel string,
	showReady, ready, active bool,
	onClick func(),
) {
	bg := style.Transparent
	if active {
		bg = p.Selected
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Height(28),
			style.PaddingX(8),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Start),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(onClick).
		Children(func() {
			if kind != "" {
				design.AgentAvatar(name, kind, 16, p)
			} else {
				myui.Box().Style(style.Width(16), style.Height(16), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					design.Icon("minus", 11, p.Faint)
				})
			}
			design.Ellipsis(name, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
			if showReady {
				dotCol := p.Berry
				if ready {
					dotCol = p.Leaf
				}
				design.StatusDot(6, dotCol)
				if runtimeLabel != "" {
					design.Text(runtimeLabel, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
				}
			}
			if active {
				design.Icon("check", 12, p.Accent)
			}
		})
}

// TagEditorProps configures the interactive TagEditor component.
type TagEditorProps struct {
	Tags        []string
	Placeholder string
	OnAdd       func(tag string)
	OnRemove    func(tag string)
}

// TagEditor renders a quiet Tags property row with wrapped, cross-free resting pills
// and a lightweight `+` trigger that opens a Popover for adding/removing tags.
func TagEditor(p design.Palette, props TagEditorProps) {
	open := myui.NewSignal(false)
	draft := myui.NewSignal("")
	placeholder := strings.TrimSpace(props.Placeholder)
	if placeholder == "" {
		placeholder = locales.BoardAddTags()
	}
	submit := func() {
		v := strings.TrimSpace(draft.Peek())
		if v == "" || slices.Contains(props.Tags, v) {
			return
		}
		draft.Set("")
		if props.OnAdd != nil {
			props.OnAdd(v)
		}
	}

	Property(p, PropertyProps{
		Label:      locales.BoardTags(),
		Icon:       "tag",
		AlignStart: true,
		Inset:      true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("tag-editor").
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.MinWidth(0),
					style.MinHeight(28),
					style.PaddingX(6),
					style.PaddingY(4),
					style.Gap(4),
					style.Wrap(true),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Radius(design.DefaultRadii.MD),
					style.Background(style.Transparent),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Hover)),
				).
				OnClick(func() { open.Set(!open.Peek()) }).
				Children(func() {
					if len(props.Tags) == 0 {
						design.Text(locales.BoardAddTags(), design.RoleMuted, p, style.TextColor(p.Faint))
						return
					}
					for _, t := range props.Tags {
						tag := t
						myui.Row().
							Label("tag-chip-"+tag).
							Style(
								style.Height(20),
								style.PaddingX(6),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								design.Ellipsis(tag, design.RoleCaption, p, style.TextColor(p.Ink), style.MinWidth(0), style.MaxWidth(168))
							})
					}
					myui.Row().
						Style(style.Height(20), style.PaddingX(4), style.Align(style.Center), style.Radius(design.DefaultRadii.SM)).
						Children(func() {
							design.Icon("add", 10, p.Muted)
						})
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 252, Placement: &place}, func() {
				myui.Column().Label("tag-editor-popover").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
						input := design.TextField(draft, placeholder, p)
						input.AutoFocus().Label("tag-add-input").Style(style.Grow(1), style.MinWidth(0))
						input.OnSubmit(func() {
							if !input.Composing() {
								submit()
							}
						})
						design.ActionButton(locales.RuntimesAdd(), design.ButtonSecondary, p).Disabled(func() bool {
							tag := strings.TrimSpace(draft.Get())
							return tag == "" || slices.Contains(props.Tags, tag)
						}).
							Label("tag-add-submit").
							OnClick(submit)
					})
					if len(props.Tags) > 0 {
						myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(4)).Children(func() {
							for _, t := range props.Tags {
								tag := t
								myui.Row().
									Style(
										style.Height(26), style.MaxWidth(style.Fill), style.PaddingX(6),
										style.Gap(4),
										style.Align(style.Center),
										style.Radius(design.DefaultRadii.SM),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
									).
									Children(func() {
										design.Ellipsis(tag, design.RoleCaption, p, style.TextColor(p.Ink), style.MinWidth(0), style.MaxWidth(168))
										if props.OnRemove != nil {
											myui.ButtonBase().
												Label("tag-remove-"+tag).
												Style(style.Width(22), style.Height(22), style.Radius(6), style.Hover(style.Background(p.BadSoft)), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
												OnClick(func() { props.OnRemove(tag) }).
												Children(func() {
													design.Icon("close", 10, p.Muted)
												})
										}
									})
							}
						})
					}
				})
			}, p)
		},
	})
}

// DatePropertyEditorProps configures the interactive StartAt/DueAt date property editor.
type DatePropertyEditorProps struct {
	Label          string
	Value          *int64
	TestIDPrefix   string
	MinDay, MaxDay *int64
	OnChange       func(next *int64)
}

// FormatISODate formats a Unix-ms timestamp as YYYY-MM-DD in UTC.
func FormatISODate(ms int64) string {
	return time.UnixMilli(ms).UTC().Format("2006-01-02")
}

// ParseISODate parses a YYYY-MM-DD date string into UTC midnight Unix-ms.
func ParseISODate(s string) (int64, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return 0, false
	}
	return t.UTC().UnixMilli(), true
}

// DatePropertyEditor renders a quiet date property row whose popover hosts quick presets
// (Today/+1d/+7d/Clear), a native MyGo Calendar, and a YYYY-MM-DD input.
func DatePropertyEditor(p design.Palette, props DatePropertyEditorProps) {
	prefix := strings.TrimSpace(props.TestIDPrefix)
	if prefix == "" {
		prefix = "date-editor"
	}
	open := myui.NewSignal(false)
	initial := ""
	calInit := myui.Current().Now()
	if props.Value != nil {
		initial = FormatISODate(*props.Value)
		calInit = time.UnixMilli(*props.Value).UTC()
	}
	dateInput := myui.NewSignal(initial)
	calSig := myui.NewSignal(calInit)

	problem := myui.NewSignal("")
	applyMs := func(ms int64) {
		if (props.MinDay != nil && ms < *props.MinDay) || (props.MaxDay != nil && ms > *props.MaxDay) {
			problem.Set(locales.BoardInvalidRange())
			return
		}
		problem.Set("")
		dateInput.Set(FormatISODate(ms))
		calSig.Set(time.UnixMilli(ms).UTC())
		open.Set(false)
		if props.OnChange != nil {
			v := ms
			props.OnChange(&v)
		}
	}

	applyInput := func() {
		ms, ok := ParseISODate(dateInput.Peek())
		if !ok {
			problem.Set(locales.NotesInvalidDate())
			return
		}
		applyMs(ms)
	}

	fieldLabel := props.Label
	if fieldLabel == "" {
		fieldLabel = locales.NotesDate()
	}

	Property(p, PropertyProps{
		Label: fieldLabel,
		Icon:  "calendar",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label(prefix).
				Style(quietTriggerStyle(p)...).
				OnClick(func() {
					problem.Set("")
					dateInput.Set(initial)
					calSig.Set(calInit)
					if !open.Peek() && props.Value == nil {
						calSig.Set(myui.Current().Now())
					}
					open.Set(!open.Peek())
				}).
				Children(func() {
					if props.Value != nil {
						day := time.UnixMilli(*props.Value).UTC()
						display := day.Format(locales.BoardDateFormat())
						if day.Year() != myui.Current().Now().Year() {
							display = FormatISODate(*props.Value)
						}
						design.Ellipsis(display, design.RoleBody, p, style.Grow(1), style.MinWidth(0), style.FontSize(12))
					} else {
						design.Ellipsis(locales.BoardSetDate(), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
					}
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 268, Placement: &place}, func() {
				myui.Column().Label(prefix+"-popover").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
					myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(4)).Children(func() {
						presets := []struct {
							key   string
							label string
							days  int
						}{
							{"today", locales.BoardToday(), 0},
							{"plus1d", "+1d", 1},
							{"plus7d", "+7d", 7},
						}
						for _, pr := range presets {
							item := pr
							design.ActionButton(item.label, design.ButtonGhost, p).
								Label(prefix+"-"+item.key).
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									// The popover may stay open past local midnight.
									today := CalendarDayMs(myui.Current().Now())
									applyMs(today + int64(item.days)*dayMillis)
								})
						}
						if props.Value != nil {
							design.ActionButton(locales.BoardClearDate(), design.ButtonGhost, p).
								Label(prefix+"-clear").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									dateInput.Set("")
									open.Set(false)
									if props.OnChange != nil {
										props.OnChange(nil)
									}
								})
						}
					})

					myui.Calendar(calSig).
						OnChoose(func(day time.Time) {
							applyMs(CalendarDayMs(day))
						}).
						Label(prefix + "-calendar")

					myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
						input := design.TextField(dateInput, "YYYY-MM-DD", p)
						input.Label(prefix+"-input").Style(style.Grow(1), style.MinWidth(0))
						input.OnChange(func() { problem.Set("") })
						input.OnSubmit(func() {
							if !input.Composing() {
								applyInput()
							}
						})
						design.ActionButton(locales.BoardApplyDate(), design.ButtonSecondary, p).
							Label(prefix + "-apply").
							OnClick(applyInput)
					})
					myui.DynamicOn(problem.Get, func(msg string) {
						if msg != "" {
							design.Text(msg, design.RoleCaption, p, style.TextColor(p.Berry)).Role(myui.RoleAlert).Label(prefix + "-invalid")
						}
					})
				})
			}, p)
		},
	})
}

// RelationOption identifies a referenced issue in RelationPicker.
type RelationOption struct {
	ID     string
	Number int64
	Title  string
}

// RelationItem represents a typed relation link on an issue.
type RelationItem struct {
	Kind    string // "blocks" | "blocked_by" | "relates_to" | "duplicates" | protocol.IssueRelationKind
	IssueID string
	Number  int64
	Title   string
}

// RelationPickerProps configures the interactive RelationPicker property editor.
type RelationPickerProps struct {
	Parent            *RelationOption
	BlockedBy         []RelationOption
	Relations         []RelationItem
	Candidates        []RelationOption
	OnSetParent       func(issueID string)
	OnToggleBlockedBy func(issueID string)
	OnAddRelation     func(kind string, issueID string)
	OnRemoveRelation  func(kind string, issueID string)
	OnOpenIssue       func(issueID string)
}

var relationKinds = []struct {
	id    string
	label func() string
}{
	{"blocks", locales.BoardBlocksIssue},
	{"blocked_by", locales.BoardBlocked},
	{"relates_to", locales.BoardRelated},
	{"duplicates", locales.BoardDuplicateOf},
}

func formatRelationKindShort(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "blocks":
		return locales.BoardBlocksIssue()
	case "blocked_by":
		return locales.BoardBlocked()
	case "duplicates":
		return locales.BoardDuplicateOf()
	case "relates_to", "related":
		return locales.BoardRelated()
	default:
		if kind == "" {
			return locales.BoardRelated()
		}
		return kind
	}
}

// RelationPicker renders Parent, BlockedBy, and typed IssueRelation links as clean vertical
// single-line rows (zero overlap) with a `+` Popover for searching and linking candidates.
func RelationPicker(p design.Palette, props RelationPickerProps) {
	open := myui.NewSignal(false)
	selectedKind := myui.NewSignal("relates_to")
	query := myui.NewSignal("")
	hasAny := props.Parent != nil || len(props.BlockedBy) > 0 || len(props.Relations) > 0

	myui.Column().
		Label("relation-picker").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).
		Children(func() {
			renderRelationPickerHeader(p, props, open, selectedKind, query)
			if !hasAny {
				design.Text(locales.BoardNoLinks(), design.RoleMuted, p, style.TextColor(p.Faint), style.PaddingX(2))
				return
			}
			renderRelationLinksList(p, props)
		})
}

func renderRelationPickerHeader(
	p design.Palette,
	props RelationPickerProps,
	open *myui.Signal[bool],
	selectedKind, query *myui.Signal[string],
) {
	myui.Row().
		Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).
		Children(func() {
			design.Text(locales.BoardSubIssuesDependencies(), design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
			if len(props.Candidates) == 0 {
				return
			}
			addBtn := design.IconButton("add", locales.BoardLinkIssue(), false, p).
				Label("relation-add-trigger").
				OnClick(func() { open.Set(!open.Peek()) })
			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(addBtn, open, design.PopoverOptions{Width: 276, Placement: &place}, func() {
				renderRelationAddPopover(p, props, open, selectedKind, query)
			}, p)
		})
}

func renderRelationAddPopover(
	p design.Palette,
	props RelationPickerProps,
	open *myui.Signal[bool],
	selectedKind, query *myui.Signal[string],
) {
	myui.Column().Label("relation-add-popover").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
		renderRelationKindChips(p, selectedKind)
		design.TextField(query, locales.SharedActionSearch(), p).
			Label("relation-search-input").
			Style(style.Width(style.Percent(100)))
		myui.Dynamic(func() {
			q := strings.ToLower(strings.TrimSpace(query.Get()))
			renderRelationCandidateList(p, props, open, selectedKind, q)
		})
	})
}

func renderRelationKindChips(p design.Palette, selectedKind *myui.Signal[string]) {
	myui.Row().Style(style.Width(style.Percent(100)), style.Wrap(true), style.Align(style.Center), style.Gap(4)).Children(func() {
		for _, k := range relationKinds {
			kind := k
			myui.ButtonBase().
				Label("relation-kind-"+kind.id).
				Style(
					style.Height(22),
					style.PaddingX(7),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.SM),
					style.BorderWidth(1),
					style.Dynamic(func() style.Attr {
						if selectedKind.Get() == kind.id {
							return style.Background(p.Selected)
						}
						return style.Background(p.Page)
					}),
					style.Dynamic(func() style.Attr {
						if selectedKind.Get() == kind.id {
							return style.BorderColor(p.Accent)
						}
						return style.BorderColor(p.Line)
					}),
					style.Cursor(style.CursorPointer),
				).
				OnClick(func() { selectedKind.Set(kind.id) }).
				Children(func() {
					design.Text(kind.label(), design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
				})
		}
	})
}

func renderRelationCandidateList(
	p design.Palette,
	props RelationPickerProps,
	open *myui.Signal[bool],
	selectedKind *myui.Signal[string],
	q string,
) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
		shown := 0
		for _, c := range props.Candidates {
			if shown >= 8 {
				break
			}
			full := fmt.Sprintf("#%d %s", c.Number, c.Title)
			if q != "" && !strings.Contains(strings.ToLower(full), q) {
				continue
			}
			shown++
			renderRelationCandidateRow(p, props, open, selectedKind, c)
		}
		if shown == 0 {
			design.Text(locales.BoardNoMatchingIssues(), design.RoleCaption, p, style.PaddingX(6), style.PaddingY(4))
		}
	})
}

func renderRelationCandidateRow(
	p design.Palette,
	props RelationPickerProps,
	open *myui.Signal[bool],
	selectedKind *myui.Signal[string],
	c RelationOption,
) {
	myui.ButtonBase().
		Label("relation-add-"+c.ID).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Height(26),
			style.PaddingX(6),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Start),
			style.Radius(design.DefaultRadii.SM),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			open.Set(false)
			if props.OnAddRelation != nil {
				props.OnAddRelation(selectedKind.Peek(), c.ID)
			}
		}).
		Children(func() {
			design.Text(fmt.Sprintf("#%d", c.Number), design.RoleCode, p, style.FontSize(11), style.TextColor(p.Muted), style.NoShrink(true))
			design.Ellipsis(c.Title, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
		})
}

func renderRelationLinksList(p design.Palette, props RelationPickerProps) {
	openIssue := func(id string) func() {
		return func() {
			if props.OnOpenIssue != nil {
				props.OnOpenIssue(id)
			}
		}
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(3)).Children(func() {
		if props.Parent != nil {
			parentID := props.Parent.ID
			relationRow(
				p,
				"relation-parent-"+parentID,
				locales.BoardParentIssue(),
				fmt.Sprintf("#%d", props.Parent.Number),
				props.Parent.Title,
				p.Side, p.Line, p.Muted,
				openIssue(parentID),
				func() {
					if props.OnSetParent != nil {
						props.OnSetParent("")
					}
				},
			)
		}
		for _, blk := range props.BlockedBy {
			id := blk.ID
			relationRow(
				p,
				"relation-blockedby-"+id,
				locales.BoardBlocked(),
				fmt.Sprintf("#%d", blk.Number),
				blk.Title,
				p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk,
				openIssue(id),
				func() {
					if props.OnToggleBlockedBy != nil {
						props.OnToggleBlockedBy(id)
					}
				},
			)
		}
		for _, r := range props.Relations {
			rel := r
			numText := ""
			if rel.Number > 0 {
				numText = fmt.Sprintf("#%d", rel.Number)
			}
			relationRow(
				p,
				fmt.Sprintf("relation-item-%s-%s", rel.Kind, rel.IssueID),
				formatRelationKindShort(rel.Kind),
				numText,
				rel.Title,
				p.Page, p.Line, p.Muted,
				openIssue(rel.IssueID),
				func() {
					if props.OnRemoveRelation != nil {
						props.OnRemoveRelation(rel.Kind, rel.IssueID)
					}
				},
			)
		}
	})
}

func relationRow(
	p design.Palette,
	label, kindBadge, numText, title string,
	badgeBg, badgeBorder, badgeFg style.Color,
	onOpen, onRemove func(),
) {
	myui.Row().
		Label(label).
		Style(
			style.Width(style.Percent(100)),
			style.MinWidth(0),
			style.Height(26),
			style.PaddingX(4),
			style.Gap(6),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM),
			style.Hover(style.Background(p.Hover)),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Height(18),
					style.PaddingX(5),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Radius(design.DefaultRadii.SM),
					style.Background(badgeBg),
					style.BorderWidth(1),
					style.BorderColor(badgeBorder),
				).
				Children(func() {
					design.Text(kindBadge, design.RoleCaption, p, style.FontSize(10), style.TextColor(badgeFg), style.SingleLine(true))
				})
			myui.ButtonBase().
				Label(label+"-open").
				Style(
					style.Direction(style.Horizontal),
					style.Grow(1),
					style.MinWidth(0),
					style.Gap(4),
					style.Align(style.Center),
					style.Justify(style.Start),
					style.Cursor(style.CursorPointer),
				).
				OnClick(onOpen).
				Children(func() {
					if numText != "" {
						design.Text(numText, design.RoleCode, p, style.FontSize(11), style.TextColor(p.Muted), style.NoShrink(true))
					}
					design.Ellipsis(title, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
				})
			myui.ButtonBase().
				Label(label+"-remove").
				Style(
					style.Width(18),
					style.Height(18),
					style.NoShrink(true),
					style.Align(style.Center),
					style.Justify(style.Center),
					style.Radius(design.DefaultRadii.SM),
					style.Cursor(style.CursorPointer),
					style.Hover(style.Background(p.Page)),
				).
				OnClick(onRemove).
				Children(func() {
					design.Icon("close", 10, p.Muted)
				})
		})
}

// PendingAttachmentUpload describes an in-flight attachment upload shown in AttachmentStrip.
type PendingAttachmentUpload struct {
	Key      string
	Name     string
	Progress float32
}

// AttachmentStripProps configures the interactive AttachmentStrip component.
type AttachmentStripProps struct {
	Files          []protocol.Attachment
	Uploading      []PendingAttachmentUpload
	OnPreviewImage func(att protocol.Attachment)
	OnOpenFile     func(att protocol.Attachment)
	OnRemove       func(id string)
	OnAttach       func()
}

// AttachmentStrip renders compact vertical attachment rows with file-kind icons, human byte size,
// image lightbox preview callback, remove button, and pending upload indicators.
func AttachmentStrip(p design.Palette, props AttachmentStripProps) {
	prefix := ""
	if props.OnAttach == nil {
		prefix = "body-"
	}
	myui.Column().
		Label(prefix+"issue-attachment-strip").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.WebBaseRichAttachmentLabel(), design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
				if props.OnAttach != nil {
					design.ActionButtonWithIcon("attach", locales.BoardAddIssueFiles(), design.ButtonGhost, p).
						Label("attachment-add").
						Style(style.Height(24), style.PaddingX(6)).
						OnClick(props.OnAttach)
				}
			})

			if len(props.Files) == 0 && len(props.Uploading) == 0 {
				return
			}

			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).Children(func() {
				for _, f := range props.Files {
					att := f
					isImage := strings.HasPrefix(strings.ToLower(att.Type), "image/")
					myui.Row().
						Label(prefix+"attachment-tile-"+att.Id).
						Style(
							style.Width(style.Percent(100)),
							style.MinWidth(0),
							style.Height(32),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.Page),
							style.BorderWidth(1),
							style.BorderColor(p.Line),
						).
						Children(func() {
							myui.ButtonBase().
								Label(prefix+"attachment-open-"+att.Id).
								Style(
									style.Direction(style.Horizontal),
									style.Grow(1),
									style.MinWidth(0),
									style.Align(style.Center),
									style.Justify(style.Start),
									style.Gap(6),
									style.Cursor(style.CursorPointer),
								).
								OnClick(func() {
									if isImage && props.OnPreviewImage != nil {
										props.OnPreviewImage(att)
									} else if props.OnOpenFile != nil {
										props.OnOpenFile(att)
									}
								}).
								Children(func() {
									design.FileIcon(att.Name, false, false, 14, p)
									design.Ellipsis(att.Name, design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Ink))
									design.Text(design.FormatHumanBytes(att.Size), design.RoleCode, p, style.FontSize(10), style.TextColor(p.Faint), style.NoShrink(true))
								})
							if props.OnRemove != nil {
								myui.ButtonBase().
									Label("attachment-remove-"+att.Id).
									Style(
										style.Width(18),
										style.Height(18),
										style.NoShrink(true),
										style.Align(style.Center),
										style.Justify(style.Center),
										style.Cursor(style.CursorPointer),
									).
									OnClick(func() { props.OnRemove(att.Id) }).
									Children(func() {
										design.Icon("close", 10, p.Muted)
									})
							}
						})
				}

				for _, up := range props.Uploading {
					u := up
					myui.Row().
						Label("attachment-uploading-"+u.Key).
						Style(
							style.Width(style.Percent(100)),
							style.MinWidth(0),
							style.Height(30),
							style.PaddingX(8),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(design.DefaultRadii.MD),
							style.Background(p.OkSoft),
							style.BorderWidth(1),
							style.BorderColor(p.Leaf.Alpha(0.35)),
						).
						Children(func() {
							design.Icon("wait", 12, p.Leaf)
							design.Ellipsis(fmt.Sprintf("%s (%.0f%%)", u.Name, u.Progress*100), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.OkInk))
						})
				}
			})
		})
}
