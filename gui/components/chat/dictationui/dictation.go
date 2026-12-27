package dictationui

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/dictation"
)

// Slot renders the live dictation strip while the snapshot is active, and nothing otherwise.
func Slot(p design.Palette, sig *myui.Signal[dictation.Snapshot], onStop, onCancel func()) {
	if sig == nil {
		return
	}
	myui.Dynamic(func() {
		ds := sig.Get()
		if !ds.Active() {
			return
		}
		strip(p, ds, onStop, onCancel)
	})
}

// Button renders the composer's voice-dictate toggle, switching copy while dictation runs.
func Button(p design.Palette, active bool, onToggle func()) {
	bg, col, tip := style.Transparent, p.Muted, locales.ChatVoiceDictate()
	if active {
		bg, col, tip = p.BadSoft, p.Berry, locales.ChatStopDictationInsert()
	}
	myui.ButtonBase().Label("chat-voice-dictate").Tooltip(tip).
		Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Radius(6), style.Background(bg), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if onToggle != nil {
				onToggle()
			}
		}).
		Children(func() { design.Icon("record", 14.5, col) })
}

func strip(p design.Palette, ds dictation.Snapshot, onStop, onCancel func()) {
	dotColor, statusLabel := p.Berry, locales.ChatListening()
	switch ds.Phase {
	case dictation.PhaseConnecting:
		dotColor, statusLabel = p.Water, locales.ChatConnectingMicrophone()
	case dictation.PhaseFinishing:
		dotColor, statusLabel = p.Water, locales.ChatFinishingDictation()
	}
	committed, partial := strings.TrimSpace(ds.Text), strings.TrimSpace(ds.Partial)
	myui.Row().Label("chat-dictation-strip").
		Style(style.Width(style.Percent(100)), style.Padding(6, 10, 6, 12), style.Gap(8), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Background(p.Side), style.BorderWidth(0, 0, 1, 0), style.BorderColor(p.Line)).
		Children(func() {
			myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(7)).Children(func() {
				design.StatusDot(7, dotColor)
				meter(p, ds.MicLevel, ds.Phase == dictation.PhaseListening)
				if committed == "" && partial == "" {
					design.Text(statusLabel, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0), style.SingleLine(true))
				} else {
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4), style.Overflow(style.Clip)).Children(func() {
						if committed != "" {
							design.Text(committed, design.RoleCaption, p, style.TextColor(p.Ink), style.SingleLine(true))
						}
						if partial != "" {
							design.Text(partial, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
						}
					})
				}
			})
			myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
				doneLbl := locales.MobileStatusDone()
				if ds.Phase == dictation.PhaseFinishing {
					doneLbl = locales.ChatStopNow()
				}
				if onStop != nil {
					myui.ButtonBase().Label("chat-dictation-done").
						Style(style.Padding(3, 8, 3, 8), style.Radius(5), style.Background(p.Accent), style.Cursor(style.CursorPointer)).
						OnClick(onStop).
						Children(func() { design.Text(doneLbl, design.RoleCaption, p, style.TextColor(p.Page), style.NoWrap(true)) })
				}
				if onCancel != nil {
					design.CompactIconButton("close", locales.CommonCancel(), design.CompactToneDefault, p).Label("chat-dictation-cancel").OnClick(onCancel)
				}
			})
		})
}

func meter(p design.Palette, level float64, active bool) {
	weights := [5]float64{0.45, 0.85, 1.0, 0.8, 0.5}
	myui.Row().Style(style.Align(style.Center), style.Gap(2), style.Height(14), style.NoShrink(true)).Children(func() {
		for _, w := range weights {
			h, col := float32(3), p.LineStrong
			if active {
				scaled := level * w
				h = min(float32(14), float32(3+scaled*11))
				if scaled > 0.08 {
					col = p.Berry
				}
			}
			myui.Box().Style(style.Width(2.5), style.Height(h), style.Radius(2), style.Background(col))
		}
	})
}
