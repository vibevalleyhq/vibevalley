package board

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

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

func formatRelationKindShort(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "blocks":
		return "Blocks"
	case "blocked_by":
		return "Blocked"
	case "duplicates":
		return "Dup"
	case "relates_to", "related":
		return "Related"
	default:
		if kind == "" {
			return "Related"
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
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).
				Children(func() {
					design.Text(locales.BoardSubIssuesDependencies(), design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
					if len(props.Candidates) > 0 {
						addBtn := design.IconButton("add", "Link issue", false, p).
							Label("relation-add-trigger").
							OnClick(func() { open.Set(!open.Peek()) })

						place := myui.Placement{Side: myui.SideBottom, Align: style.End}
						design.Popover(addBtn, open, design.PopoverOptions{Width: 276, Placement: &place}, func() {
							myui.Column().Label("relation-add-popover").Style(style.Width(style.Percent(100)), style.Gap(8)).Children(func() {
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
												design.Text(kind.label, design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
											})
									}
								})

								design.TextField(query, "Search...", p).
									Label("relation-search-input").
									Style(style.Width(style.Percent(100)))

								myui.Dynamic(func() {
									q := strings.ToLower(strings.TrimSpace(query.Get()))
									myui.Column().Style(style.Width(style.Percent(100)), style.Gap(2)).Children(func() {
										shown := 0
										for _, cand := range props.Candidates {
											if shown >= 8 {
												break
											}
											c := cand
											full := fmt.Sprintf("#%d %s", c.Number, c.Title)
											if q != "" && !strings.Contains(strings.ToLower(full), q) {
												continue
											}
											shown++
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
										if shown == 0 {
											design.Text("No matching issues", design.RoleCaption, p, style.PaddingX(6), style.PaddingY(4))
										}
									})
								})
							})
						}, p)
					}
				})

			if !hasAny {
				design.Text("None", design.RoleMuted, p, style.TextColor(p.Faint), style.PaddingX(2))
				return
			}

			myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(3)).Children(func() {
				if props.Parent != nil {
					parentID := props.Parent.ID
					relationRow(
						p,
						"relation-parent-"+parentID,
						"Parent",
						fmt.Sprintf("#%d", props.Parent.Number),
						props.Parent.Title,
						p.Side, p.Line, p.Muted,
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
				}
				for _, b := range props.BlockedBy {
					blk := b
					relationRow(
						p,
						"relation-blockedby-"+blk.ID,
						"Blocked",
						fmt.Sprintf("#%d", blk.Number),
						blk.Title,
						p.WarnSoft, p.Wheat.Alpha(0.45), p.WarnInk,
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
				for _, rel := range props.Relations {
					r := rel
					numText := ""
					if r.Number > 0 {
						numText = fmt.Sprintf("#%d", r.Number)
					}
					relationRow(
						p,
						fmt.Sprintf("relation-item-%s-%s", r.Kind, r.IssueID),
						formatRelationKindShort(r.Kind),
						numText,
						r.Title,
						p.Page, p.Line, p.Muted,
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
				Label(label + "-open").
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
				Label(label + "-remove").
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

// AttachmentStrip renders compact vertical attachment rows with file-kind icons, human byte size,
// image lightbox preview callback, remove button, and pending upload indicators.
func AttachmentStrip(p design.Palette, props AttachmentStripProps) {
	myui.Column().
		Label("issue-attachment-strip").
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				design.Text(locales.BoardAttachFiles(), design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
				if props.OnAttach != nil {
					design.ActionButtonWithIcon("attach", locales.BoardAttach(), design.ButtonGhost, p).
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
						Label("attachment-tile-"+att.Id).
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
								Label("attachment-open-"+att.Id).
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
									design.Text(FormatHumanBytes(att.Size), design.RoleCode, p, style.FontSize(10), style.TextColor(p.Faint), style.NoShrink(true))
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
