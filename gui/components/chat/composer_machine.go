package chat

import (
	"fmt"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func renderComposerMachineChip(p design.Palette, props PromptInputProps, readSnap func() ComposerSnapshot, snap ComposerSnapshot, tier func() uint8) {
	if props.OnSelectMachine == nil && len(snap.Machines) == 0 {
		return
	}
	machineBg := style.Transparent
	if snap.MachineMenuOpen {
		machineBg = p.Selected
	}
	isRemote := snap.ActiveMachineID != "" && snap.ActiveMachineID != "local"
	label := snap.ActiveMachineLabel
	if label == "" {
		label = design.PickLocale(snap.Zh, "本机", "Local")
	}
	ink := p.Muted
	if isRemote {
		ink = p.Accent
	}
	btn := myui.ButtonBase().
		Label("chat-machine-select").
		Tooltip(design.PickLocale(snap.Zh, "执行机器（支持 !cmd 直接运行 bash）", "Target machine (use !cmd for direct bash)")).
		Style(
			style.Direction(style.Horizontal),
			style.Height(28),
			style.PaddingX(8),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(6),
			style.Background(machineBg),
			style.Cursor(style.CursorPointer),
			style.Shrink(1),
			style.MinWidth(0),
			style.Overflow(style.Clip),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggleMachineMenu != nil {
				props.OnToggleMachineMenu()
			}
		}).
		Children(func() {
			dotColor := p.Leaf
			if isRemote {
				dotColor = p.Accent
			}
			myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dotColor), style.NoShrink(true))
			myui.Show(func() bool { return tier() < 2 || isRemote }, func() {
				design.Ellipsis(label, design.RoleMuted, p, style.TextColor(ink), style.Shrink(1), style.MinWidth(0), style.MaxWidth(110))
			})
			design.Icon("expand", 9, p.Faint)
		})

	if props.MachineMenuSig == nil {
		return
	}
	design.Popover(btn, props.MachineMenuSig, design.PopoverOptions{
		Placement: &myui.Placement{Side: myui.SideTop, Offset: 6},
	}, func() {
		myui.Dynamic(func() {
			cur := readSnap()
			renderMachinePopoverContent(p, cur, props.OnSelectMachine)
		})
	}, p)
}

func renderMachinePopoverContent(p design.Palette, snap ComposerSnapshot, onSelect func(string)) {
	myui.Column().Style(style.Width(260), style.Padding(6, 6, 6, 6), style.Gap(2)).Children(func() {
		myui.Row().Style(style.Padding(4, 8, 4, 8), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
			design.Text(design.PickLocale(snap.Zh, "执行机器", "Execution Machine"), design.RoleCaption, p, style.TextColor(p.Muted))
			design.Text("!cmd = bash", design.RoleCaption, p, style.TextColor(p.Faint))
		})
		for _, m := range snap.Machines {
			opt := m
			selected := opt.ID == snap.ActiveMachineID || (snap.ActiveMachineID == "" && opt.Local)
			locked := snap.Working && !selected
			rowBg := style.Transparent
			if selected {
				rowBg = p.Selected
			}
			dot := p.Leaf
			if !opt.Online && !opt.Local {
				dot = p.Faint
			}
			meta := opt.Platform
			if opt.Runtimes > 0 {
				if meta != "" {
					meta += " · "
				}
				meta += fmt.Sprintf("%d OAR", opt.Runtimes)
			}
			if !opt.Online && !opt.Local {
				if meta != "" {
					meta += " · "
				}
				meta += design.PickLocale(snap.Zh, "离线", "offline")
			}
			cursor := style.CursorPointer
			if locked {
				cursor = style.CursorDefault
			}
			row := myui.ButtonBase().
				Label("chat-machine-option-"+opt.ID).
				Style(
					style.Direction(style.Horizontal),
					style.Width(style.Percent(100)),
					style.Padding(6, 8, 6, 8),
					style.Gap(8),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(6),
					style.Background(rowBg),
					style.Cursor(cursor),
				)
			if locked {
				row = row.Tooltip(design.PickLocale(snap.Zh, "当前轮次运行中，停止后可切换机器", "Stop the active turn before switching machines"))
			} else {
				row = row.Style(style.Hover(style.Background(p.Hover))).OnClick(func() {
					if onSelect != nil {
						onSelect(opt.ID)
					}
				})
			}
			row.Children(func() {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(7)).Children(func() {
						myui.Box().Style(style.Width(6), style.Height(6), style.Radius(3), style.Background(dot), style.NoShrink(true))
						myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
							design.Ellipsis(opt.Name, design.RoleBody, p, style.MinWidth(0))
							if meta != "" {
								design.Ellipsis(meta, design.RoleCaption, p, style.TextColor(p.Faint), style.MinWidth(0))
							}
						})
					})
					if selected {
						design.Icon("check", 12, p.Accent)
					}
				})
		}
		if len(snap.Machines) <= 1 {
			myui.Box().Style(style.Padding(6, 8, 4, 8)).Children(func() {
				design.Text(
					design.PickLocale(snap.Zh, "远端运行 vibevalley-cli machine up 即可接入", "Run `vibevalley-cli machine up` on a remote host"),
					design.RoleCaption,
					p,
					style.TextColor(p.Faint),
				)
			})
		}
	})
}
