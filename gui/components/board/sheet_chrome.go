package board

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"

	"vibevalley.dev/vibevalley/locales"
)

var (
	sheetPadWide   = style.Padding(24, 32, 56, 32)
	sheetPadNarrow = style.Padding(16, 16, 40, 16)
)

// sheetWideMin is the laid-out width from which the inspector sits beside the main column.
const sheetWideMin float32 = 760

// IssueSheetProps configures the responsive Issue page layout.
// Heading and Main fill the centred reading column, Side fills the inspector.
type IssueSheetProps struct {
	Heading    func()
	Main       func()
	Side       func()
	MainScroll *myui.ScrollState
	SideScroll *myui.ScrollState
	// DesktopOpen shows the inspector beside the column when the sheet is wide.
	DesktopOpen bool
	// DrawerOpen shows the inspector as an overlay drawer when the sheet is narrow.
	DrawerOpen  bool
	DrawerTitle string
	// OnWideChange reports the measured layout so the top bar can pick which toggle it drives.
	OnWideChange  func(wide bool)
	OnCloseDrawer func()
}

// sheetIsWide reads a laid-out width; before the first layout the page is taken as wide.
func sheetIsWide(width float32) bool { return width == 0 || width >= sheetWideMin }

// IssueSheet lays an issue out as a page: what it is and the talk about it in a centred
// scrolling column, its properties in a collapsible right inspector (a drawer when narrow).
func IssueSheet(p design.Palette, props IssueSheetProps) {
	root := myui.Row().
		Label("issue-sheet").
		Style(style.Width(style.Percent(100)), style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Align(style.Stretch), style.Position(style.Relative))
	size := root.Size()
	wideMemo := myui.NewMemo(func() bool { return sheetIsWide(size.Get().Width) })
	if props.OnWideChange != nil {
		myui.Watch(wideMemo.Get, func(wide, _ bool) { props.OnWideChange(wide) })
	}
	root.Children(func() {
		mainSV := design.ScrollContainer(p, func() {
			myui.Column().Label("issue-scroll").Style(
				style.Width(style.Percent(100)), style.MaxWidth(804), style.AlignSelf(style.Center), style.MinWidth(0),
				style.Dynamic(func() style.Attr {
					if wideMemo.Get() {
						return sheetPadWide
					}
					return sheetPadNarrow
				}),
			).Children(func() {
				if props.Heading != nil {
					props.Heading()
				}
				myui.Column().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.MarginTop(10)).Children(func() {
					if props.Main != nil {
						props.Main()
					}
				})
			})
		})
		if props.MainScroll != nil {
			mainSV.TrackScroll(props.MainScroll)
		}
		myui.Show(wideMemo, func() {
			if props.DesktopOpen {
				myui.Column().
					Label("issue-inspector").
					Style(style.Width(304), style.NoShrink(true), style.MinHeight(0), style.Background(p.Side), style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line)).
					Children(func() {
						sideSV := design.ScrollContainer(p, func() {
							myui.Column().Style(style.Width(style.Percent(100)), sheetPadNarrow).Children(sheetSide(props))
						})
						if props.SideScroll != nil {
							sideSV.TrackScroll(props.SideScroll)
						}
					})
			}
		}, func() {
			if props.DrawerOpen {
				sheetDrawer(p, props)
			}
		})
	})
}

func sheetSide(props IssueSheetProps) func() {
	return func() {
		if props.Side != nil {
			props.Side()
		}
	}
}

func sheetDrawer(p design.Palette, props IssueSheetProps) {
	myui.ButtonBase().
		Label("issue-inspector-backdrop").
		Style(style.Position(style.Absolute), style.Top(0), style.Left(0), style.Right(0), style.Bottom(0), style.ZIndex(20), style.Background(p.Scrim)).
		OnClick(func() {
			if props.OnCloseDrawer != nil {
				props.OnCloseDrawer()
			}
		})
	title := props.DrawerTitle
	if title == "" {
		title = locales.BoardProperties()
	}
	myui.Column().
		Label("issue-inspector").
		Style(
			style.Position(style.Absolute), style.Top(0), style.Right(0), style.Bottom(0), style.ZIndex(30),
			style.Width(304), style.MaxWidth(style.Percent(100)), style.Background(p.Side),
			style.BorderWidth(0, 0, 0, 1), style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{X: 0, Y: 8, Blur: 24, Color: p.Float}),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Height(40), style.NoShrink(true), style.PaddingX(16), style.Align(style.Center), style.Justify(style.SpaceBetween), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).Children(func() {
				myui.Text(title).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
				design.IconButton("close", locales.CommonClose(), false, p).Label("issue-inspector-close").OnClick(func() {
					if props.OnCloseDrawer != nil {
						props.OnCloseDrawer()
					}
				})
			})
			drawerSV := design.ScrollContainer(p, func() {
				myui.Column().Style(style.Width(style.Percent(100)), style.Padding(12, 16, 40, 16)).Children(sheetSide(props))
			})
			if props.SideScroll != nil {
				drawerSV.TrackScroll(props.SideScroll)
			}
		})
}

// IssueDangerAction is a destructive action behind the More menu. A non-empty Question is
// asked in a confirmation dialog (with Consequences listed) before Run is called.
type IssueDangerAction struct {
	Label        string
	TestID       string
	Question     string
	Consequences []string
	Disabled     bool
	Run          func()
}

// IssueParentCrumb is the parent issue trail shown in the top bar.
type IssueParentCrumb struct {
	ID     string
	Number int64
	Title  string
}

// Label is the crumb text: "#12 Title", or a generic word when the parent is not resolved yet.
func (c IssueParentCrumb) Label() string {
	if c.Number <= 0 {
		return locales.BoardParentIssue()
	}
	return strings.TrimSpace(fmt.Sprintf("#%d %s", c.Number, c.Title))
}

// IssueMoreMenuProps configures the `⋯` overflow menu of the Issue top bar.
// A nil callback hides its row; the whole menu disappears when nothing is available.
type IssueMoreMenuProps struct {
	IssueNumber      int64
	OnExpand         func()
	OnOpenBodyNote   func()
	OnOpenTrajectory func()
	OnCopyRef        func(text string)
	Danger           *IssueDangerAction
}

func (m IssueMoreMenuProps) hasAny() bool {
	return m.OnExpand != nil || m.OnOpenBodyNote != nil || m.OnOpenTrajectory != nil || m.Danger != nil || m.IssueNumber > 0
}

// IssueMoreMenu renders the overflow menu: Expand, Open Body Note, Open Trajectory,
// Copy #num and a danger action that asks for confirmation with its consequences.
func IssueMoreMenu(p design.Palette, props IssueMoreMenuProps) {
	if !props.hasAny() {
		return
	}
	open := myui.NewSignal(false)
	asking := myui.NewSignal(false)
	menu := design.Menu(open, p)
	menu.Trigger.Label("issue-more-menu").Style(
		style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center),
		style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Children(func() { design.Icon("more", 14, p.Muted) })

	menu.Popup(200, func() {
		if props.OnExpand != nil {
			menu.Item("enlarge", locales.BoardExpandIssue(), "", false, props.OnExpand).Label("issue-peek-expand")
		}
		if props.OnOpenBodyNote != nil {
			menu.Item("notes", locales.BoardOpenBodyNote(), "", false, props.OnOpenBodyNote).Label("issue-open-body-note")
		}
		if props.OnOpenTrajectory != nil {
			menu.Item("log", locales.ProjectsOpenTrajectory(), "", false, props.OnOpenTrajectory).Label("issue-open-trajectory")
		}
		if props.IssueNumber > 0 {
			ref := fmt.Sprintf("#%d", props.IssueNumber)
			menu.Item("copy", locales.WebBaseRichCopy()+" "+ref, "", false, func() {
				if props.OnCopyRef != nil {
					props.OnCopyRef(ref)
				}
			}).Label("issue-copy-ref")
		}
		if d := props.Danger; d != nil {
			menu.Separator()
			menu.Item("delete", d.Label, "", true, func() {
				if d.Disabled {
					return
				}
				if d.Question == "" {
					if d.Run != nil {
						d.Run()
					}
					return
				}
				asking.Set(true)
			}).Label("issue-more-" + dangerID(d))
		}
	}, myui.Placement{})

	if d := props.Danger; d != nil && d.Question != "" {
		issueDangerDialog(p, asking, d)
	}
}

func dangerID(d *IssueDangerAction) string {
	if d.TestID != "" {
		return d.TestID
	}
	return "danger"
}

func issueDangerDialog(p design.Palette, asking *myui.Signal[bool], d *IssueDangerAction) {
	id := dangerID(d)
	design.Dialog(asking, design.DialogOptions{
		ID:         id + "-dialog",
		Title:      d.Question,
		CloseLabel: locales.CommonClose(),
		Width:      420,
		Body: func() {
			if len(d.Consequences) == 0 {
				return
			}
			myui.Column().Label(id+"-consequences").Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				for _, c := range d.Consequences {
					myui.Text("• "+c).Style(design.FontSans(), style.FontSize(12), style.TextColor(p.Muted))
				}
			})
		},
		Footer: func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label(id + "-cancel").OnClick(func() { asking.Set(false) })
			design.ActionButton(d.Label, design.ButtonDanger, p).Label(id).OnClick(func() {
				asking.Set(false)
				if d.Run != nil {
					d.Run()
				}
			})
		},
	}, p)
}

// IssueTopBarProps configures the Issue page top bar.
type IssueTopBarProps struct {
	BackLabel   string
	Number      int64
	StatusKey   string // status key for StatusMark
	StatusLabel string
	Parent      *IssueParentCrumb
	// Position is "3 / 12" style stepper text; empty hides the J/K stepper.
	Position         string
	PositionLabel    string
	HasPrev, HasNext bool
	// ExpandLabel overrides the Expand button label (default "issue-expand").
	ExpandLabel string
	// ShowInspectorToggle shows the inspector button; InspectorVisible tints it.
	ShowInspectorToggle bool
	InspectorVisible    bool
	Menu                IssueMoreMenuProps
	// ExtraRight appends trailing controls (e.g. Chat toggle, modal Close button) inside the same bar.
	ExtraRight func()

	OnBack            func()
	OnOpenParent      func(id string)
	OnCopyNumber      func(text string)
	OnPrev, OnNext    func()
	OnExpand          func()
	OnToggleInspector func()
}

// IssueTopBar renders back, parent crumb, a copyable #number pill, status pill, J/K stepper,
// an Expand button, the `⋯` menu, the inspector toggle, and optional trailing controls.
func IssueTopBar(p design.Palette, props IssueTopBarProps) {
	myui.Row().
		Label("issue-top-bar").
		Style(
			style.Width(style.Percent(100)), style.Height(40), style.NoShrink(true), style.PaddingX(12), style.Gap(6),
			style.Align(style.Center), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line), style.Background(p.Page),
		).
		Children(func() {
			if props.OnBack != nil {
				// Keyboard entry focuses this first control. Keep its label visible
				// so a tooltip cannot consume the first Escape meant for the sheet.
				label := props.BackLabel
				if label == "" {
					label = locales.BoardCloseIssueDetail()
				}
				design.ActionButtonWithIcon("back", label, design.ButtonGhost, p).OnClick(props.OnBack)
			}
			if c := props.Parent; c != nil {
				crumb := *c
				myui.Row().Label("issue-trail").Style(style.MinWidth(0), style.Gap(6), style.Align(style.Center)).Children(func() {
					myui.ButtonBase().
						Label("parent-issue").
						Style(style.Height(28), style.MinWidth(0), style.MaxWidth(208), style.PaddingX(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if props.OnOpenParent != nil {
								props.OnOpenParent(crumb.ID)
							}
						}).
						Children(func() {
							design.Ellipsis(crumb.Label(), design.RoleMuted, p, style.MinWidth(0))
						})
					design.Icon("next", 10, p.Faint)
				})
			}
			if props.Number > 0 {
				IssueNumberPill(p, IssueNumberPillProps{Number: props.Number, OnCopy: props.OnCopyNumber})
			}
			if props.StatusLabel != "" {
				myui.Row().Label("issue-status-pill").Style(style.Height(22), style.PaddingX(8), style.Gap(5), style.Align(style.Center), style.Radius(11), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).Children(func() {
					StatusMark(props.StatusKey, 12, p)
					design.Text(props.StatusLabel, design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
				})
			}
			myui.Box().Style(style.Grow(1))
			if props.Position != "" {
				posLabel := props.PositionLabel
				if posLabel == "" {
					posLabel = "issue-step-position"
				}
				myui.Row().Label("issue-stepper").Style(style.Gap(2), style.Align(style.Center)).Children(func() {
					stepButton(p, "previous", "issue-step-prev", props.HasPrev, props.OnPrev)
					design.Text(props.Position, design.RoleCode, p, style.FontSize(11), style.TextColor(p.Muted), style.PaddingX(2), style.SingleLine(true)).Label(posLabel)
					stepButton(p, "next", "issue-step-next", props.HasNext, props.OnNext)
				})
			}
			if props.OnExpand != nil {
				expLbl := props.ExpandLabel
				if expLbl == "" {
					expLbl = "issue-expand"
				}
				design.IconButton("enlarge", locales.BoardExpandIssue(), false, p).Label(expLbl).OnClick(props.OnExpand)
			}
			if props.ShowInspectorToggle {
				design.IconToggleButton("sidebarRight", 14, locales.BoardProperties(), props.InspectorVisible, p).Label("issue-inspector-toggle").OnClick(func() {
					if props.OnToggleInspector != nil {
						props.OnToggleInspector()
					}
				})
			}
			menu := props.Menu
			if menu.IssueNumber == 0 {
				menu.IssueNumber = props.Number
			}
			IssueMoreMenu(p, menu)
			if props.ExtraRight != nil {
				props.ExtraRight()
			}
		})
}

func stepButton(p design.Palette, icon, testID string, enabled bool, onClick func()) {
	tip := locales.BoardPreviousItem()
	if icon == "next" {
		tip = locales.BoardNextItem()
	}
	btn := design.IconButton(icon, tip, false, p).Label(testID)
	if !enabled {
		btn.Disabled(func() bool { return true })
		return
	}
	btn.OnClick(func() {
		if onClick != nil {
			onClick()
		}
	})
}

// IssueNumberPillProps configures the copyable `#number` pill.
type IssueNumberPillProps struct {
	Number int64
	OnCopy func(text string)
}

// IssueNumberPill is a clickable `#number` pill that copies the reference and shows a check
// until the pointer leaves.
func IssueNumberPill(p design.Palette, props IssueNumberPillProps) {
	copied := myui.NewSignal(false)
	ref := fmt.Sprintf("#%d", props.Number)
	var cancelReset func()
	myui.OnCleanup(func() {
		if cancelReset != nil {
			cancelReset()
		}
	})
	myui.ButtonBase().
		Label("issue-copy-id").
		Tooltip(locales.WebBaseRichCopy()).
		Style(style.Height(28), style.PaddingLeft(6), style.PaddingRight(6), style.Gap(4), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			copied.Set(true)
			if cancelReset != nil {
				cancelReset()
			}
			if ctx := myui.Current(); ctx != nil {
				cancelReset = ctx.After(2*time.Second, func() {
					copied.Set(false)
				})
			}
			if props.OnCopy != nil {
				props.OnCopy(ref)
			}
		}).
		Children(func() {
			myui.Text(ref).Style(
				design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular),
				style.TextColor(func() style.Color {
					if copied.Get() {
						return p.Leaf
					}
					return p.Ink
				}), style.SingleLine(true))
			myui.Show(copied, func() {
				design.Icon("check", 12, p.Leaf).Label("issue-copy-check")
			}, func() {
				design.Icon("copy", 12, p.Faint)
			})
		})
}

// ReopenTarget is a status a closed issue can be reopened to.
type ReopenTarget struct {
	Status string
	Label  string
}

// ReopenControlProps configures the closed banner's reopen split button.
type ReopenControlProps struct {
	Targets  []ReopenTarget
	Busy     bool
	OnReopen func(status string)
}

// ReopenControl is a primary Reopen button (to the first target) with a chooser menu when
// more than one target exists.
func ReopenControl(p design.Palette, props ReopenControlProps) {
	if len(props.Targets) == 0 {
		return
	}
	emit := func(status string) {
		if !props.Busy && props.OnReopen != nil {
			props.OnReopen(status)
		}
	}
	first := props.Targets[0]
	myui.Row().Label("issue-reopen-control").Style(style.NoShrink(true), style.Align(style.Center)).Children(func() {
		btn := design.ActionButton(locales.SharedActReopen(), design.ButtonSecondary, p).Label("todo-reopen").OnClick(func() { emit(first.Status) })
		if props.Busy {
			btn.Style(style.Opacity(0.5))
		}
		if len(props.Targets) < 2 {
			return
		}
		open := myui.NewSignal(false)
		menu := design.Menu(open, p)
		menu.Trigger.Label("todo-reopen-where").Style(
			style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center),
			style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover)),
		).Children(func() { design.Icon("choose", 12, p.Muted) })
		menu.Popup(180, func() {
			for _, t := range props.Targets {
				target := t
				menu.Item("", locales.SharedActReopen()+" → "+target.Label, "", false, func() { emit(target.Status) }).Label("todo-reopen-" + target.Status)
			}
		}, myui.Placement{})
	})
}

// IssueClosedBannerProps configures the read-only banner of a closed issue.
type IssueClosedBannerProps struct {
	// Note is the read-only sentence, e.g. "Done · read only".
	Note   string
	TestID string
	Right  func()
}

// IssueClosedBanner is the read-only banner at the top of a closed issue's inspector,
// with an optional trailing control such as ReopenControl.
func IssueClosedBanner(p design.Palette, props IssueClosedBannerProps) {
	testID := props.TestID
	if testID == "" {
		testID = "issue-closed-banner"
	}
	note := props.Note
	if note == "" {
		note = locales.BoardClosedReadOnly()
	}
	padRight := float32(12)
	if props.Right != nil {
		padRight = 4
	}
	myui.Row().
		Label(testID).
		Style(
			style.Width(style.Percent(100)), style.MinHeight(36), style.Padding(4, padRight, 4, 12), style.Gap(8),
			style.Align(style.Center), style.Radius(design.DefaultRadii.LG), style.Background(p.Hover), style.MarginBottom(12),
		).
		Children(func() {
			design.Icon("lock", 12, p.Muted)
			myui.Text(note).Style(style.Grow(1), style.MinWidth(0), design.FontSans(), style.FontSize(12), style.TextColor(p.Muted), style.SingleLine(true))
			if props.Right != nil {
				props.Right()
			}
		})
}

// PropertyProps configures one inspector row.
type PropertyProps struct {
	Label      string
	Icon       string
	AlignStart bool
	Inset      bool
	Value      func()
}

// Property is a fixed-width leading-icon field column aligned cleanly with a quiet value column.
func Property(p design.Palette, props PropertyProps) {
	align := style.Center
	if props.AlignStart {
		align = style.Start
	}
	valuePad := float32(6)
	if props.Inset {
		valuePad = 0
	}
	myui.Row().
		Label("property-"+props.Label).
		Style(style.Width(style.Percent(100)), style.MinHeight(30), style.PaddingY(2), style.Gap(6), style.Align(align)).
		Children(func() {
			fieldAttrs := []style.Attr{style.Width(88), style.NoShrink(true), style.Gap(6), style.Align(style.Center)}
			if props.AlignStart {
				fieldAttrs = append(fieldAttrs, style.Height(26))
			}
			myui.Row().Label("property-field").Style(fieldAttrs...).Children(func() {
				myui.Box().Style(style.Width(14), style.NoShrink(true), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					if props.Icon != "" {
						design.Icon(props.Icon, 13, p.Muted)
					}
				})
				design.Ellipsis(props.Label, design.RoleMuted, p, style.Grow(1), style.MinWidth(0))
			})
			myui.Column().Label("property-value").Style(style.Grow(1), style.MinWidth(0), style.PaddingX(valuePad)).Children(func() {
				if props.Value != nil {
					props.Value()
				}
			})
		})
}

// SheetLabel is an inspector section label; first drops the top gap, divider adds a rule.
func SheetLabel(p design.Palette, text string, first, divider bool) {
	attrs := []style.Attr{style.Width(style.Percent(100)), style.MarginBottom(8)}
	switch {
	case first:
	case divider:
		attrs = append(attrs, style.MarginTop(12), style.PaddingTop(12), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line))
	default:
		attrs = append(attrs, style.MarginTop(16))
	}
	myui.Row().Label("sheet-label-" + text).Style(attrs...).Children(func() {
		design.Text(text, design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted))
	})
}

// SheetMore is the disclosure that hides the properties asked about less often.
func SheetMore(p design.Palette, body func()) {
	open := myui.NewSignal(false)
	myui.Column().Style(style.Width(style.Percent(100)), style.MarginTop(8)).Children(func() {
		myui.ButtonBase().
			Key("sheet-more").Label(func() string {
			if open.Get() {
				return locales.WebBaseRichLess()
			}
			return locales.RailMore()
		}).
			Style(style.AlignSelf(style.Start), style.PaddingX(6), style.PaddingY(4), style.Gap(6), style.Align(style.Center), style.Radius(design.DefaultRadii.MD), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
			OnClick(func() { open.Set(!open.Peek()) }).
			Children(func() {
				myui.Show(open, func() {
					design.Icon("chevronUp", 10, p.Muted)
				}, func() {
					design.Icon("chevronDown", 10, p.Muted)
				})
				myui.Text(func() string {
					if open.Get() {
						return locales.WebBaseRichLess()
					}
					return locales.RailMore()
				}).Style(design.FontSans(), style.FontSize(12), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Muted))
			})
		myui.Show(open, func() {
			if body != nil {
				myui.Column().Label("sheet-more-body").Style(style.Width(style.Percent(100)), style.MarginTop(4)).Children(body)
			}
		})
	})
}
