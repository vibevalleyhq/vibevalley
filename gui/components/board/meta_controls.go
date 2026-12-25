package board

import (
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/i18n"
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/x/date"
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

	var curOpt *OwnerOption
	if props.Current != nil && props.Current.Id != "" {
		for i := range props.Options {
			o := props.Options[i]
			if o.Ref.Kind == props.Current.Kind && o.Ref.Id == props.Current.Id {
				curOpt = &o
				break
			}
		}
	}

	Property(p, PropertyProps{
		Label: locales.BoardAssignee(),
		Icon:  "agents",
		Inset: true,
		Value: func() {
			trigger := myui.ButtonBase().
				Label("owner-picker").Style(quietTriggerStyle(p)...).OnClick(func() { query.Set(""); open.Set(!open.Peek()) }).
				Children(func() {
					if props.Current == nil || props.Current.Id == "" {
						design.Ellipsis(locales.DashboardUnassigned(), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.TextColor(p.Faint))
						return
					}
					name := props.Current.Id
					kind := string(props.Current.Kind)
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
				})

			place := myui.Placement{Side: myui.SideBottom, Align: style.End}
			design.Popover(trigger, open, design.PopoverOptions{Width: 248, Placement: &place}, func() {
				myui.Column().Label("owner-picker-popover").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
					if len(props.Options) > 4 {
						design.TextField(query, locales.SharedActionSearch(), p).
							AutoFocus().Label("owner-search-input").
							Style(style.Width(style.Percent(100)))
					}
					design.ScrollContainer(p, func() {
						myui.Dynamic(func() {
							q := strings.ToLower(strings.TrimSpace(query.Get()))
							matches := 0
							unassignedActive := props.Current == nil || props.Current.Id == ""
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
								o := opt
								displayName := strings.TrimSpace(o.Name)
								if displayName == "" {
									displayName = o.Ref.Id
								}
								if q != "" && !strings.Contains(strings.ToLower(displayName+" "+o.RuntimeLabel+" "+o.Ref.Id), q) {
									continue
								}
								active := props.Current != nil && props.Current.Kind == o.Ref.Kind && props.Current.Id == o.Ref.Id
								showReady := o.Ref.Kind == protocol.ActorRefKindAgent
								matches++
								ownerPopoverRow(p, "owner-option-"+o.Ref.Id, displayName, string(o.Ref.Kind), o.RuntimeLabel, showReady, o.Ready, active, func() {
									open.Set(false)
									if props.OnSelect != nil && !active {
										ref := o.Ref
										props.OnSelect(&ref)
									}
								})
							}
							if matches == 0 {
								design.Text(locales.BoardNoOwners(), design.RoleMuted, p, style.Padding(8)).Label("owner-empty")
							}
						})
					}).Style(style.Grow(0), style.Width(style.Percent(100)), style.MaxHeight(292), style.Gap(2))
				})
			}, p)
		},
	})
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
		Icon:       "filter",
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
						display := date.FormatFullDateIn(*props.Value, i18n.Locale(), time.UTC)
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
