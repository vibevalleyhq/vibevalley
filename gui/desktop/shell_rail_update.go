package desktop

import (
	"fmt"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/host/updater"
	"vibevalley.dev/vibevalley/gui/state"
	"vibevalley.dev/vibevalley/locales"
)

const updateAmbientPeriod = 2800 * time.Millisecond

func renderUpdateBeaconDot(col style.Color) {
	var beaconStart time.Time
	myui.Box().
		Style(
			style.Position(style.Absolute),
			style.Right(5),
			style.Top(4),
			style.Width(12),
			style.Height(12),
		).
		Draw(func(pt *myui.Painter, r myui.Rect) {
			cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
			var core myui.Path
			core.Circle(cx, cy, 2.5)
			pt.FillPath(&core, col)
			if pt.ReduceMotion() || design.MotionDisabled() {
				return
			}
			now := pt.Now()
			if beaconStart.IsZero() {
				beaconStart = now
			}
			const pulseDur = 920 * time.Millisecond
			cycle := now.Sub(beaconStart) % updateAmbientPeriod
			if cycle < 0 {
				cycle += updateAmbientPeriod
			}
			if cycle < pulseDur {
				t := float32(cycle) / float32(pulseDur)
				ease := 1 - (1-t)*(1-t)
				var ring myui.Path
				ring.Circle(cx, cy, 2.5+3.3*ease)
				pt.StrokePath(&ring, 1.1, col.Alpha(0.55*(1-t)))
				pt.AnimationFrame()
			} else {
				pt.RepaintAfter(updateAmbientPeriod - cycle)
			}
		})
}

// RenderRailUpdateSlot renders the bottom-left self-update rail slot with a periodic
// 2.8s ambient Kubai Layered icon pulse and breathing beacon dot.
func (s *Shell) RenderRailUpdateSlot(p design.Palette, compact bool) {
	st := s.UpdateSnapshot()
	slotW, slotH, iconSz := float32(64), float32(50), float32(20)
	if compact {
		slotW, slotH, iconSz = 40, 40, 18
	}
	switch st.Phase {
	case updater.UpdateReady:
		tip := locales.ShellUpdateReadyTooltip()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		updateHG := design.NewHoverGroup()
		updateHG.Attach(myui.ButtonBase().
			Label("rail-update-ready").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.OkSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Accent.Alpha(0.24)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Accent.Alpha(0.14))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				if err := s.InstallUpdateAndRestart(); err != nil {
					s.NotifyError(locales.SettingsUpdateRestartInstall(), err)
				}
				s.BumpChrome()
			})).
			Children(func() {
				renderUpdateBeaconDot(p.Accent)
				updateHG.LayeredIcon("update", iconSz, design.LayeredIconOptions{
					Color:         p.OkInk,
					Variant:       design.LayeredSoft,
					NoShadow:      true,
					AmbientPeriod: updateAmbientPeriod,
				})
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateReady(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.OkInk),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateInstalling:
		myui.Column().
			Label("rail-update-installing").
			Style(
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.Selected),
			).
			Children(func() {
				design.Icon("update", iconSz, p.Muted)
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateInstalling(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.Muted),
						style.MaxWidth(60),
					)
				}
			})

	case updater.UpdateManual:
		tip := locales.SettingsUpdateManualHint()
		if st.NextVersion != "" {
			tip = fmt.Sprintf("v%s · %s", st.NextVersion, tip)
		}
		updateHG := design.NewHoverGroup()
		updateHG.Attach(myui.ButtonBase().
			Label("rail-update-manual").
			Tooltip(tip).
			Style(
				style.Direction(style.Vertical),
				style.Width(slotW),
				style.Height(slotH),
				style.PaddingX(2),
				style.NoShrink(true),
				style.Align(style.Center),
				style.Justify(style.Center),
				style.Gap(2),
				style.Radius(design.DefaultRadii.LG),
				style.Background(p.WarnSoft),
				style.BorderWidth(1),
				style.BorderColor(p.Wheat.Alpha(0.45)),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Wheat.Alpha(0.22))),
				style.Pressed(style.Opacity(0.86)),
			).
			OnClick(func() {
				s.Navigate(string(state.RouteSettings) + "/updates")
			})).
			Children(func() {
				renderUpdateBeaconDot(p.WarnInk)
				updateHG.LayeredIcon("update", iconSz, design.LayeredIconOptions{
					Color:         p.WarnInk,
					Variant:       design.LayeredSoft,
					NoShadow:      true,
					AmbientPeriod: updateAmbientPeriod,
				})
				if !compact {
					design.EllipsisText(
						locales.ShellUpdateManual(),
						design.FontSans(),
						style.FontSize(design.DefaultTypography.Size2XS.Size),
						style.FontWeight(style.Weight(design.FontWeightRegular)),
						style.TextColor(p.WarnInk),
						style.MaxWidth(60),
					)
				}
			})
	}
}
