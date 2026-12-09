package widgets

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// DrawerSide selects which viewport edge a Drawer slides in from.
type DrawerSide uint8

const (
	DrawerRight DrawerSide = iota
	DrawerLeft
	DrawerBottom
)

// DrawerOptions configures a slide-over Drawer coordinated with design.LayerStack.
type DrawerOptions struct {
	ID                  string
	Title               string
	CloseLabel          string
	Side                DrawerSide
	Size                float32
	DisableEscape       bool
	DisableOutsideClose bool
	OnClose             func()
	Body                func()
	Footer              func()
}

var (
	drawerScrimBase = style.Of(
		style.Position(style.Absolute),
		style.Left(0),
		style.Top(0),
		style.Right(0),
		style.Bottom(0),
		style.ZIndex(1050),
	)
	drawerHeaderBase = style.Of(
		style.Direction(style.Horizontal),
		style.PaddingX(16),
		style.PaddingY(12),
		style.Gap(8),
		style.MinWidth(0),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	)
	calCellBase = style.Of(
		style.Width(30),
		style.Height(28),
		style.NoShrink(true),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Radius(design.DefaultRadii.SM),
		style.Cursor(style.CursorPointer),
	)
	swatchBtnBase = style.Of(
		style.Width(22),
		style.Height(22),
		style.NoShrink(true),
		style.Radius(design.DefaultRadii.SM),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
		style.Pressed(style.Opacity(0.86)),
	)
)

// Drawer renders an edge-anchored slide-over panel registered in design.LayerStack
// so Escape closes the topmost layer.
func Drawer(p design.Palette, stack *design.LayerStack, open *myui.Signal[bool], opts DrawerOptions) myui.Element {
	if opts.ID == "" {
		opts.ID = "drawer"
	}
	if opts.Size <= 0 {
		if opts.Side == DrawerBottom {
			opts.Size = 320
		} else {
			opts.Size = 380
		}
	}
	closeLabel := opts.CloseLabel
	if closeLabel == "" {
		closeLabel = "Close"
	}
	if open == nil {
		return myui.Box()
	}

	if stack != nil {
		myui.Watch(func() bool { return open.Get() }, func(isOpen, prev bool) {
			if isOpen {
				if !stack.Contains(opts.ID) {
					stack.Push(design.LayerEntry{
						ID:             opts.ID,
						Kind:           design.LayerDrawer,
						CloseOnEscape:  !opts.DisableEscape,
						CloseOnOutside: !opts.DisableOutsideClose,
						TrapFocus:      true,
						OnDismiss: func() {
							open.Set(false)
						},
					})
				}
			} else {
				stack.Remove(opts.ID)
				if prev && opts.OnClose != nil {
					opts.OnClose()
				}
			}
		})
	} else if opts.OnClose != nil {
		first := true
		myui.Watch(func() bool { return open.Get() }, func(isOpen, prev bool) {
			if first {
				first = false
				return
			}
			if prev && !isOpen {
				opts.OnClose()
			}
		})
	}

	return myui.Box().Children(func() {
		myui.Show(open, func() {
			scrim := myui.Box().
				Label(opts.ID+"-scrim").
				BaseStyle(
					drawerScrimBase,
					style.Background(p.Scrim),
				)
			if !opts.DisableOutsideClose {
				scrim.OnClick(func() {
					open.Set(false)
				})
			}

			panelAttrs := []style.Attr{
				style.Position(style.Absolute),
				style.ZIndex(1051),
				style.Background(p.Elevated),
				style.BorderColor(p.Line),
				style.Shadow(style.BoxShadow{X: 0, Y: 12, Blur: 32, Color: p.Float}),
				style.Overflow(style.Clip),
			}
			switch opts.Side {
			case DrawerLeft:
				panelAttrs = append(panelAttrs,
					style.Left(0), style.Top(0), style.Bottom(0),
					style.Width(opts.Size),
					style.BorderWidth(0, 1, 0, 0),
				)
			case DrawerBottom:
				panelAttrs = append(panelAttrs,
					style.Left(0), style.Right(0), style.Bottom(0),
					style.Height(opts.Size),
					style.BorderWidth(1, 0, 0, 0),
				)
			default:
				panelAttrs = append(panelAttrs,
					style.Right(0), style.Top(0), style.Bottom(0),
					style.Width(opts.Size),
					style.BorderWidth(0, 0, 0, 1),
				)
			}

			myui.Column().Label(opts.ID).Style(panelAttrs...).Children(func() {
				myui.Row().BaseStyle(drawerHeaderBase).Children(func() {
					myui.Text(opts.Title).Style(
						style.Grow(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.SizeLG.Size),
						style.LineHeight(design.DefaultTypography.SizeLG.LineHeight),
						style.FontWeight(design.FontWeightSemibold),
						style.TextColor(p.Ink),
						style.SingleLine(true),
					)
					design.CloseButton(closeLabel, p).OnClick(func() {
						open.Set(false)
					})
				})
				design.Divider(p)
				myui.Column().Style(style.Grow(1), style.MinHeight(0), style.MinWidth(0), style.Padding(16), style.Gap(10)).Children(func() {
					if opts.Body != nil {
						opts.Body()
					}
				})
				if opts.Footer != nil {
					design.Divider(p)
					myui.Row().Style(
						style.PaddingX(16),
						style.PaddingY(10),
						style.Gap(8),
						style.Justify(style.End),
					).Children(func() {
						opts.Footer()
					})
				}
			})
		})
	})
}

var weekdayLabels = [7]string{"Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"}

func parseISODate(raw string) (time.Time, bool) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func calendarCellDate(monthStart time.Time, cellIdx int) time.Time {
	offset := cellIdx - int(monthStart.Weekday())
	return monthStart.AddDate(0, 0, offset)
}

// DateCalendar renders a month calendar grid with previous/next month controls
// backed by a reactive YYYY-MM-DD string signal (zero myui.Dynamic).
func DateCalendar(selected *myui.Signal[string], p design.Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal("2026-01-15")
	}
	initMonth := time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)
	if parsed, ok := parseISODate(selected.Peek()); ok {
		initMonth = time.Date(parsed.Year(), parsed.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	viewMonth := myui.NewSignal(initMonth)

	return myui.Column().Label("date-calendar").Style(
		style.Width(238),
		style.Padding(10),
		style.Gap(8),
		style.Radius(design.DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Button("", design.ButtonOptions{
				Tone:        design.ButtonGhost,
				Size:        design.ControlSizeSM,
				LeadingIcon: "previous",
				IconOnly:    true,
				Tooltip:     "Previous month",
			}, p).Label("calendar-prev").OnClick(func() {
				m := viewMonth.Peek()
				viewMonth.Set(m.AddDate(0, -1, 0))
			})

			myui.Text(func() string {
				return viewMonth.Get().Format("Jan 2006")
			}).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)

			design.Button("", design.ButtonOptions{
				Tone:        design.ButtonGhost,
				Size:        design.ControlSizeSM,
				LeadingIcon: "next",
				IconOnly:    true,
				Tooltip:     "Next month",
			}, p).Label("calendar-next").OnClick(func() {
				m := viewMonth.Peek()
				viewMonth.Set(m.AddDate(0, 1, 0))
			})
		})

		myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
			for _, wd := range weekdayLabels {
				myui.Box().Style(style.Width(30), style.Height(20), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
					myui.Text(wd).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Faint),
						style.SingleLine(true),
					)
				})
			}
		})

		for row := range 6 {
			myui.Row().Style(style.Gap(2), style.Align(style.Center)).Children(func() {
				for col := range 7 {
					cellIdx := row*7 + col
					myui.ButtonBase().
						Label(fmt.Sprintf("calendar-cell-%d", cellIdx)).
						BaseStyle(
							calCellBase,
							style.Hover(style.Background(p.Hover)),
							style.FocusVisible(style.BorderWidth(1), style.BorderColor(p.Focus)),
						).
						Style(
							style.Background(func() style.Color {
								d := calendarCellDate(viewMonth.Get(), cellIdx)
								if d.Format("2006-01-02") == selected.Get() {
									return p.Accent
								}
								return style.Transparent
							}),
						).
						OnClick(func() {
							d := calendarCellDate(viewMonth.Peek(), cellIdx)
							selected.Set(d.Format("2006-01-02"))
							if d.Month() != viewMonth.Peek().Month() {
								viewMonth.Set(time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC))
							}
						}).
						Children(func() {
							myui.Text(func() string {
								d := calendarCellDate(viewMonth.Get(), cellIdx)
								return strconv.Itoa(d.Day())
							}).Style(
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.SizeXS.Size),
								style.FontFeatures("tnum"),
								style.TextColor(func() style.Color {
									m := viewMonth.Get()
									d := calendarCellDate(m, cellIdx)
									if d.Format("2006-01-02") == selected.Get() {
										return p.OnAccent
									}
									if d.Month() != m.Month() {
										return p.Faint
									}
									return p.Ink
								}),
								style.SingleLine(true),
							)
						})
				}
			})
		}
	})
}

// DatePicker renders a date trigger button with an anchored DateCalendar popover.
func DatePicker(selected *myui.Signal[string], open *myui.Signal[bool], placeholder string, p design.Palette) myui.Element {
	if selected == nil {
		selected = myui.NewSignal("")
	}
	if open == nil {
		open = myui.NewSignal(false)
	}
	if placeholder == "" {
		placeholder = "Pick a date"
	}

	trigger := myui.ButtonBase().Label("date-picker-trigger").Style(
		style.Direction(style.Horizontal),
		style.Height(design.DefaultControlHeights.Input),
		style.MinWidth(160),
		style.PaddingX(10),
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Radius(design.DefaultRadii.MD),
		style.Background(p.Page),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Cursor(style.CursorPointer),
		style.Hover(style.BorderColor(p.Faint)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() {
		open.Set(!open.Peek())
	}).Children(func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center), style.MinWidth(0)).Children(func() {
			design.Icon("calendar", design.IconSizeSM, p.Muted)
			myui.Text(func() string {
				v := selected.Get()
				if v == "" {
					return placeholder
				}
				return v
			}).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontFeatures("tnum"),
				style.TextColor(func() style.Color {
					if selected.Get() == "" {
						return p.Faint
					}
					return p.Ink
				}),
				style.SingleLine(true),
			)
		})
		design.Icon("choose", design.IconSizeXS, p.Muted)
	})

	design.Popover(trigger, open, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideBottom, Offset: 4},
	}, func() {
		DateCalendar(selected, p)
	}, p)

	return trigger
}

var defaultColorSwatches = []string{
	"#4D7A2A", "#74A046", "#2C6AA3", "#6E3CA6",
	"#A83A2C", "#E5A93C", "#5E5852", "#1C1917",
}

func parseHexRGB(raw string) (uint8, uint8, uint8, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(raw), "#")
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8((v >> 16) & 0xff), uint8((v >> 8) & 0xff), uint8(v & 0xff), true
}

func formatHexRGB(r, g, b uint8) string {
	return fmt.Sprintf("#%02X%02X%02X", r, g, b)
}

// ColorPicker renders a swatch grid, hex TextField, and synchronized RGB sliders.
func ColorPicker(hex *myui.Signal[string], swatches []string, p design.Palette) myui.Element {
	if hex == nil {
		hex = myui.NewSignal("#4D7A2A")
	}
	if len(swatches) == 0 {
		swatches = defaultColorSwatches
	}

	initR, initG, initB, ok := parseHexRGB(hex.Peek())
	if !ok {
		initR, initG, initB = 0x4D, 0x7A, 0x2A
	}
	rSig := myui.NewSignal(float32(initR))
	gSig := myui.NewSignal(float32(initG))
	bSig := myui.NewSignal(float32(initB))

	syncHexFromRGB := func() {
		next := formatHexRGB(uint8(rSig.Peek()), uint8(gSig.Peek()), uint8(bSig.Peek()))
		if !strings.EqualFold(hex.Peek(), next) {
			hex.Set(next)
		}
	}
	myui.Watch(func() float32 { return rSig.Get() }, func(_, _ float32) { syncHexFromRGB() })
	myui.Watch(func() float32 { return gSig.Get() }, func(_, _ float32) { syncHexFromRGB() })
	myui.Watch(func() float32 { return bSig.Get() }, func(_, _ float32) { syncHexFromRGB() })
	myui.Watch(func() string { return hex.Get() }, func(v, _ string) {
		rr, gg, bb, valid := parseHexRGB(v)
		if !valid {
			return
		}
		if uint8(rSig.Peek()) != rr {
			rSig.Set(float32(rr))
		}
		if uint8(gSig.Peek()) != gg {
			gSig.Set(float32(gg))
		}
		if uint8(bSig.Peek()) != bb {
			bSig.Set(float32(bb))
		}
	})

	return myui.Column().Label("color-picker").Style(
		style.Width(256),
		style.Padding(12),
		style.Gap(10),
		style.Radius(design.DefaultRadii.LG),
		style.Background(p.Elevated),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
	).Children(func() {
		myui.Row().Style(style.Gap(6), style.Wrap(true)).Children(func() {
			for idx, sw := range swatches {
				swHex := sw
				sr, sg, sb, valid := parseHexRGB(swHex)
				if !valid {
					continue
				}
				swCol := style.RGB(sr, sg, sb)
				myui.ButtonBase().
					Label(fmt.Sprintf("color-swatch-%d", idx)).
					Tooltip(swHex).
					BaseStyle(
						swatchBtnBase,
						style.Background(swCol),
					).
					Style(
						style.BorderColor(func() style.Color {
							if strings.EqualFold(hex.Get(), swHex) {
								return p.Ink
							}
							return p.LineStrong
						}),
					).
					OnClick(func() {
						hex.Set(swHex)
					})
			}
		})

		myui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			myui.Box().Style(
				style.Width(28),
				style.Height(28),
				style.NoShrink(true),
				style.Radius(design.DefaultRadii.MD),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
				style.Background(func() style.Color {
					rr, gg, bb, valid := parseHexRGB(hex.Get())
					if !valid {
						return p.Accent
					}
					return style.RGB(rr, gg, bb)
				}),
			)
			tf := design.TextField(hex, "#4D7A2A", p)
			tf.Label("color-picker-hex")
			tf.Style(style.Grow(1), style.MinWidth(0))
		})

		colorChannelRow("R", rSig, p)
		colorChannelRow("G", gSig, p)
		colorChannelRow("B", bSig, p)
	})
}

func colorChannelRow(channel string, sig *myui.Signal[float32], p design.Palette) {
	myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Width(style.Percent(100))).Children(func() {
		myui.Text(channel).Style(
			style.Width(14),
			style.NoShrink(true),
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontWeight(design.FontWeightMedium),
			style.TextColor(p.Muted),
		)
		design.Slider(sig, 0, 255, 1, p).Label("color-slider-"+channel).Style(style.Grow(1))
		myui.Text(func() string {
			return strconv.Itoa(int(sig.Get()))
		}).Style(
			style.Width(28),
			style.NoShrink(true),
			style.Font(design.DefaultTypography.Mono),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.FontFeatures("tnum"),
			style.TextColor(p.Muted),
			style.TextAlign(style.End),
		)
	})
}

// FileUploadItem describes one attached file in FileUpload.
type FileUploadItem struct {
	Name      string
	SizeLabel string
}

// FileUploadOptions configures a FileUpload dropzone card and file list.
type FileUploadOptions struct {
	Title       string
	Hint        string
	ButtonLabel string
	Files       []FileUploadItem
	OnPick      func()
	OnRemove    func(int)
}

// FileUpload renders a dropzone upload card with a pick trigger and attached file list.
func FileUpload(opts FileUploadOptions, p design.Palette) myui.Element {
	title := opts.Title
	if title == "" {
		title = "Drop files here"
	}
	btnLabel := opts.ButtonLabel
	if btnLabel == "" {
		btnLabel = "Choose files"
	}
	return myui.Column().Label("file-upload").Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(8),
	).Children(func() {
		myui.Column().Style(
			style.Width(style.Percent(100)),
			style.Padding(16),
			style.Gap(6),
			style.Align(style.Center),
			style.Justify(style.Center),
			style.Radius(design.DefaultRadii.LG),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.LineStrong),
		).Children(func() {
			design.Icon("upload", design.IconSizeLG, p.Muted)
			myui.Text(title).Style(
				style.Font(design.DefaultTypography.Sans),
				style.FontSize(design.DefaultTypography.SizeSM.Size),
				style.FontWeight(design.FontWeightMedium),
				style.TextColor(p.Ink),
				style.SingleLine(true),
			)
			if opts.Hint != "" {
				myui.Text(opts.Hint).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(design.DefaultTypography.SizeXS.Size),
					style.TextColor(p.Muted),
					style.TextAlign(style.Center),
				)
			}
			pickBtn := design.Button(btnLabel, design.ButtonOptions{
				Tone:        design.ButtonSecondary,
				Size:        design.ControlSizeSM,
				LeadingIcon: "attach",
			}, p).Label("file-upload-pick")
			if opts.OnPick != nil {
				pickBtn.OnClick(opts.OnPick)
			}
		})

		if len(opts.Files) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
				for idx, f := range opts.Files {
					i := idx
					file := f
					myui.Row().Style(
						style.Width(style.Percent(100)),
						style.Padding(6, 10),
						style.Gap(8),
						style.Align(style.Center),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).Children(func() {
						design.Icon("file", design.IconSizeSM, p.Muted)
						myui.Text(file.Name).Style(
							style.Grow(1),
							style.MinWidth(0),
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(design.DefaultTypography.SizeXS.Size),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						if file.SizeLabel != "" {
							myui.Text(file.SizeLabel).Style(
								style.NoShrink(true),
								style.Font(design.DefaultTypography.Sans),
								style.FontSize(design.DefaultTypography.Size2XS.Size),
								style.FontFeatures("tnum"),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						if opts.OnRemove != nil {
							design.CloseButton("Remove file", p).Label(fmt.Sprintf("file-upload-remove-%d", i)).OnClick(func() {
								opts.OnRemove(i)
							})
						}
					})
				}
			})
		}
	})
}
