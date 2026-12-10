package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"

	"vibevalley.dev/vibevalley/locales"
)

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

// OwnerPicker renders a human/agent owner selector with runtime readiness badges.
func OwnerPicker(p design.Palette, props OwnerPickerProps) {
	myui.Column().
		Label("owner-picker").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).
		Children(func() {
			myui.Text(locales.BoardAssignee()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
			)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				// Unassigned option
				unassignedActive := props.Current == nil || props.Current.Id == ""
				ownerChip(p, "owner-option-none", "Unassigned", "", "", false, false, unassignedActive, func() {
					if props.OnSelect != nil {
						props.OnSelect(nil)
					}
				})
				for _, opt := range props.Options {
					o := opt
					active := props.Current != nil && props.Current.Kind == o.Ref.Kind && props.Current.Id == o.Ref.Id
					displayName := strings.TrimSpace(o.Name)
					if displayName == "" {
						displayName = o.Ref.Id
					}
					showReady := o.Ref.Kind == protocol.ActorRefKindAgent
					ownerChip(p, "owner-option-"+o.Ref.Id, displayName, string(o.Ref.Kind), o.RuntimeLabel, showReady, o.Ready, active, func() {
						if props.OnSelect != nil {
							ref := o.Ref
							props.OnSelect(&ref)
						}
					})
				}
			})
		})
}

func ownerChip(
	p design.Palette,
	label, name, kind, runtimeLabel string,
	showReady, ready, active bool,
	onClick func(),
) {
	bg, border, fg := p.Page, p.Line, p.Ink
	if active {
		bg, border, fg = p.Selected, p.Accent, p.Ink
	}
	myui.ButtonBase().
		Label(label).
		Style(
			style.Direction(style.Horizontal),
			style.Height(26),
			style.PaddingX(8),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Cursor(style.CursorPointer),
		).
		OnClick(onClick).
		Children(func() {
			if kind != "" {
				design.AgentAvatar(name, kind, 14, p)
			}
			myui.Text(name).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightRegular),
				style.TextColor(fg),
				style.SingleLine(true),
			)
			if showReady {
				dotCol := p.Berry
				if ready {
					dotCol = p.Leaf
				}
				design.StatusDot(6, dotCol)
				if runtimeLabel != "" {
					myui.Text(runtimeLabel).Style(
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(10),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				}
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

// TagEditor renders existing tag chips with remove buttons plus an add-tag input.
func TagEditor(p design.Palette, props TagEditorProps) {
	draft := myui.NewSignal("")
	placeholder := strings.TrimSpace(props.Placeholder)
	if placeholder == "" {
		placeholder = "Add tag..."
	}
	submit := func() {
		v := strings.TrimSpace(draft.Peek())
		if v == "" {
			return
		}
		draft.Set("")
		if props.OnAdd != nil {
			props.OnAdd(v)
		}
	}

	myui.Column().
		Label("tag-editor").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).
		Children(func() {
			myui.Text(locales.BoardTags()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
			)
			if len(props.Tags) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					for _, t := range props.Tags {
						tag := t
						myui.Row().
							Label("tag-chip-"+tag).
							Style(
								style.Height(22),
								style.PaddingX(6),
								style.Gap(4),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.Background(p.Side),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).
							Children(func() {
								myui.Text(tag).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if props.OnRemove != nil {
									myui.ButtonBase().
										Label("tag-remove-"+tag).
										Style(style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer)).
										OnClick(func() { props.OnRemove(tag) }).
										Children(func() {
											design.Icon("close", 10, p.Muted)
										})
								}
							})
					}
				})
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				design.TextField(draft, placeholder, p).
					OnSubmit(submit).
					Label("tag-add-input").
					Style(style.Grow(1), style.MinWidth(0))
				design.ActionButton("Add", design.ButtonSecondary, p).
					Label("tag-add-submit").
					OnClick(submit)
			})
		})
}

// DatePropertyEditorProps configures the interactive StartAt/DueAt date property editor.
type DatePropertyEditorProps struct {
	Label        string
	Value        *int64
	NowMs        int64
	TestIDPrefix string
	OnChange     func(next *int64)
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

// DatePropertyEditor renders quick presets (Today/+1d/+7d), a YYYY-MM-DD input, and clear button.
func DatePropertyEditor(p design.Palette, props DatePropertyEditorProps) {
	prefix := strings.TrimSpace(props.TestIDPrefix)
	if prefix == "" {
		prefix = "date-editor"
	}
	nowMs := props.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UTC().UnixMilli()
	}
	todayUTC := time.UnixMilli(nowMs).UTC()
	todayMidnight := time.Date(todayUTC.Year(), todayUTC.Month(), todayUTC.Day(), 0, 0, 0, 0, time.UTC)

	initial := ""
	if props.Value != nil {
		initial = FormatISODate(*props.Value)
	}
	dateInput := myui.NewSignal(initial)

	applyInput := func() {
		ms, ok := ParseISODate(dateInput.Peek())
		if !ok {
			return
		}
		if props.OnChange != nil {
			v := ms
			props.OnChange(&v)
		}
	}

	myui.Column().
		Label(prefix).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).
		Children(func() {
			if props.Label != "" {
				myui.Text(props.Label).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Muted),
				)
			}
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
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
						Label(prefix + "-" + item.key).
						OnClick(func() {
							ms := todayMidnight.AddDate(0, 0, item.days).UnixMilli()
							dateInput.Set(FormatISODate(ms))
							if props.OnChange != nil {
								v := ms
								props.OnChange(&v)
							}
						})
				}
				design.TextField(dateInput, "YYYY-MM-DD", p).
					OnSubmit(applyInput).
					Label(prefix + "-input").
					Style(style.Width(116))
				design.ActionButton("Set", design.ButtonSecondary, p).
					Label(prefix + "-apply").
					OnClick(applyInput)
				if props.Value != nil {
					design.ActionButton("Clear", design.ButtonGhost, p).
						Label(prefix + "-clear").
						OnClick(func() {
							dateInput.Set("")
							if props.OnChange != nil {
								props.OnChange(nil)
							}
						})
				}
			})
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
	label string
}{
	{"blocks", "Blocks"},
	{"blocked_by", "Blocked by"},
	{"relates_to", "Relates to"},
	{"duplicates", "Duplicates"},
}

// RelationPicker renders Parent, BlockedBy, and typed IssueRelation links with add/remove controls.
func RelationPicker(p design.Palette, props RelationPickerProps) {
	selectedKind := myui.NewSignal("relates_to")

	myui.Column().
		Label("relation-picker").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(8)).
		Children(func() {
			myui.Text(locales.BoardSubIssuesDependencies()).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(11),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Muted),
			)

			// Parent row
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				myui.Text("Parent:").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted))
				if props.Parent != nil {
					parentID := props.Parent.ID
					relationChip(p, "relation-parent-"+parentID, fmt.Sprintf("#%d %s", props.Parent.Number, props.Parent.Title), p.Side, p.Line, p.Ink,
						func() {
							if props.OnOpenIssue != nil {
								props.OnOpenIssue(parentID)
							}
						},
						func() {
							if props.OnSetParent != nil {
								props.OnSetParent("")
							}
						},
					)
				} else {
					myui.Text("None").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Faint))
				}
			})

			// BlockedBy row
			if len(props.BlockedBy) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					myui.Text(locales.BoardBlockedBy()+":").Style(style.Font(design.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.WarnInk))
					for _, b := range props.BlockedBy {
						blk := b
						relationChip(p, "relation-blockedby-"+blk.ID, fmt.Sprintf("#%d %s", blk.Number, blk.Title), p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk,
							func() {
								if props.OnOpenIssue != nil {
									props.OnOpenIssue(blk.ID)
								}
							},
							func() {
								if props.OnToggleBlockedBy != nil {
									props.OnToggleBlockedBy(blk.ID)
								}
							},
						)
					}
				})
			}

			// Typed relations list
			if len(props.Relations) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					for _, rel := range props.Relations {
						r := rel
						chipLabel := fmt.Sprintf("%s #%d %s", r.Kind, r.Number, r.Title)
						relationChip(p, fmt.Sprintf("relation-item-%s-%s", r.Kind, r.IssueID), chipLabel, p.Side, p.Line, p.Ink,
							func() {
								if props.OnOpenIssue != nil {
									props.OnOpenIssue(r.IssueID)
								}
							},
							func() {
								if props.OnRemoveRelation != nil {
									props.OnRemoveRelation(r.Kind, r.IssueID)
								}
							},
						)
					}
				})
			}

			// Add relation controls
			if len(props.Candidates) > 0 {
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(4)).Children(func() {
					for _, k := range relationKinds {
						kind := k
						myui.ButtonBase().
							Label("relation-kind-"+kind.id).
							Style(
								style.Height(22),
								style.PaddingX(6),
								style.Align(style.Center),
								style.Radius(design.DefaultRadii.SM),
								style.BorderWidth(1),
								style.Dynamic(func() style.Attr {
									if selectedKind.Get() == kind.id {
										attrs := []style.Attr{style.Background(p.Selected), style.BorderColor(p.Accent)}
										return style.Of(attrs...)
									}
									attrs := []style.Attr{style.Background(p.Page), style.BorderColor(p.Line)}
									return style.Of(attrs...)
								}),
								style.Cursor(style.CursorPointer),
							).
							OnClick(func() { selectedKind.Set(kind.id) }).
							Children(func() {
								myui.Text(kind.label).Style(
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(10),
									style.FontWeight(design.FontWeightRegular),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
					}
				})
				myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
					for _, cand := range props.Candidates {
						c := cand
						design.ActionButton(fmt.Sprintf("+ #%d %s", c.Number, c.Title), design.ButtonGhost, p).
							Label("relation-add-" + c.ID).
							OnClick(func() {
								if props.OnAddRelation != nil {
									props.OnAddRelation(selectedKind.Peek(), c.ID)
								}
							})
					}
				})
			}
		})
}

func relationChip(p design.Palette, label, text string, bg, border, fg style.Color, onOpen, onRemove func()) {
	myui.Row().
		Label(label).
		Style(
			style.Height(22),
			style.PaddingX(6),
			style.Gap(4),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.SM),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
		).
		Children(func() {
			myui.ButtonBase().
				Label(label + "-open").
				Style(style.Cursor(style.CursorPointer)).
				OnClick(onOpen).
				Children(func() {
					myui.Text(text).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.TextColor(fg),
						style.SingleLine(true),
					)
				})
			myui.ButtonBase().
				Label(label + "-remove").
				Style(style.Cursor(style.CursorPointer)).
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

// FormatHumanBytes formats a byte count into human-readable B/KB/MB/GB text.
func FormatHumanBytes(n int64) string {
	if n < 0 {
		n = 0
	}
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// AttachmentStrip renders rich attachment tiles with file-kind icons, human byte size,
// image lightbox preview callback, remove button, and pending upload indicators.
func AttachmentStrip(p design.Palette, props AttachmentStripProps) {
	myui.Column().
		Label("issue-attachment-strip").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(locales.BoardAttachFiles()).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(11),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Muted),
				)
				if props.OnAttach != nil {
					design.ActionButtonWithIcon("attach", locales.BoardAttach(), design.ButtonGhost, p).
						Label("attachment-add").
						OnClick(props.OnAttach)
				}
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
				for _, f := range props.Files {
					att := f
					isImage := strings.HasPrefix(strings.ToLower(att.Type), "image/")
					myui.Row().
						Label("attachment-tile-"+att.Id).
						Style(
							style.Height(36),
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
								Label("attachment-open-"+att.Id).
								Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(6), style.Cursor(style.CursorPointer)).
								OnClick(func() {
									if isImage && props.OnPreviewImage != nil {
										props.OnPreviewImage(att)
									} else if props.OnOpenFile != nil {
										props.OnOpenFile(att)
									}
								}).
								Children(func() {
									design.FileIcon(att.Name, false, false, 16, p)
									myui.Column().Style(style.Gap(1)).Children(func() {
										myui.Text(att.Name).Style(
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(11),
											style.FontWeight(design.FontWeightRegular),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										myui.Text(FormatHumanBytes(att.Size)).Style(
											style.Font(design.DefaultTypography.Mono),
											style.FontSize(10),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
								})
							if props.OnRemove != nil {
								myui.ButtonBase().
									Label("attachment-remove-" + att.Id).
									Style(style.Cursor(style.CursorPointer)).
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
							style.Height(36),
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
							myui.Textf("%s (%.0f%%)", u.Name, u.Progress*100).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(11),
								style.TextColor(p.OkInk),
								style.SingleLine(true),
							)
						})
				}
			})
		})
}
