package notes

import (
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
	wb "vibevalley.dev/vibevalley/pkg/canvas"
)

func boardModifiers(m myui.Modifiers) wb.Modifiers {
	return wb.Modifiers{Shift: m&myui.Shift != 0, Alt: m&myui.Alt != 0, Accel: m&(myui.Cmd|myui.Ctrl) != 0}
}

func (st *Page) syncBoardCameraLocked() {
	cam := st.WBCtrl.Camera
	st.WBCamera.PanX, st.WBCamera.PanY, st.WBCamera.Zoom = float32(cam.PanX), float32(cam.PanY), float32(cam.Zoom)
	st.WBCamera.ClampZoom()
}

func (st *Page) boardKey(s *shell.Shell, k myui.KeyEvent) bool {
	if myui.Current().FocusTakesText() || k.Mods&myui.Alt != 0 {
		return false
	}
	mods := boardModifiers(k.Mods)
	key := map[myui.Key]string{myui.KeyEnter: "enter", myui.KeyEscape: "escape", myui.KeyBackspace: "backspace", myui.KeyDelete: "delete", myui.KeyUp: "up", myui.KeyDown: "down", myui.KeyLeft: "left", myui.KeyRight: "right", myui.KeyBracketLeft: "[", myui.KeyBracketRight: "]", myui.Key0: "0", myui.Key1: "1", myui.Key2: "2"}[k.Key]
	if k.Key >= myui.KeyA && k.Key <= myui.KeyZ {
		letter := rune('a') + rune(k.Key-myui.KeyA)
		keys := "vhtfcsrodpbeal"
		if mods.Accel {
			keys = "zydaglcxv"
		}
		if !strings.ContainsRune(keys, letter) {
			return false
		}
		key = string(letter)
	} else if mods.Accel && k.Key != myui.Key0 && k.Key != myui.Key1 && k.Key != myui.Key2 {
		return false
	}
	if key == "" {
		return false
	}
	st.mu.Lock()
	if st.wbEdit != nil || st.WBCtrl == nil {
		st.mu.Unlock()
		return false
	}
	effects := st.WBCtrl.HandleKeyDown(key, mods)
	st.syncBoardCameraLocked()
	st.mu.Unlock()
	st.applyBoardEffects(s, effects, true)
	return true
}

func (st *Page) applyBoardEffects(s *shell.Shell, effects []wb.ControllerEffect, settled bool) {
	save := false
	for _, e := range effects {
		switch e.Kind {
		case wb.EffectFlushBatch:
			save = true
		case wb.EffectOpenInlineEditor:
			st.mu.Lock()
			st.wbEdit = e.Inline
			if e.Inline != nil {
				st.wbTitle = myui.NewSignal(e.Inline.Title)
				st.wbBody = myui.NewSignal(e.Inline.Body)
			}
			st.mu.Unlock()
		}
	}
	if save {
		st.persistWhiteboardRPC(s, "canvas edit")
	}
	if settled {
		st.mu.Lock()
		st.wbFocus = true
		st.mu.Unlock()
		st.bumpDoc(s)
	}
}

// Place the editor over the target, outside the canvas pointer handler.
func (st *Page) boardEditor(s *shell.Shell, p design.Palette, ctrl *wb.WhiteboardController, target *wb.InlineEditTarget) {
	title, body := st.wbTitle, st.wbBody
	finish := func(save bool) {
		st.mu.Lock()
		if st.WBCtrl != ctrl || st.wbEdit != target {
			st.mu.Unlock()
			return
		}
		st.wbEdit = nil
		var effects []wb.ControllerEffect
		if save {
			effects = ctrl.CommitInlineEdit(target.ID, title.Peek(), body.Peek(), target.MilestoneIndex)
		}
		st.mu.Unlock()
		st.applyBoardEffects(s, effects, true)
	}
	x := max(8, min(target.ScreenRect.X, ctrl.ViewportW-288))
	y := max(8, min(target.ScreenRect.Y, ctrl.ViewportH-164))
	myui.Column().Label("wb-editor").Style(style.Position(style.Absolute), style.Left(float32(x)), style.Top(float32(y)), style.ZIndex(20), style.Width(280), style.MaxWidth(style.Percent(100)), style.Padding(8), style.Gap(8), style.Background(p.Elevated), style.Radius(design.DefaultRadii.LG), style.BorderWidth(1), style.BorderColor(p.Line), style.Shadow(style.BoxShadow{Y: 4, Blur: 14, Color: p.Float})).Children(func() {
		field := design.BareInput(title, p)
		field.Label("wb-title").AutoFocus(myui.FocusOptions{}).Style(style.Width(style.Fill), style.Height(28), style.PaddingX(8), style.FontSize(14), style.TextColor(p.Ink), style.Background(p.Page), style.Radius(design.DefaultRadii.SM), style.BorderWidth(1), style.BorderColor(p.Focus))
		field.OnSubmit(func() {
			if !field.Composing() {
				finish(true)
			}
		})
		field.OnTextKey(func(k myui.TextKey) bool {
			if k.Key == myui.KeyEscape && !field.Composing() {
				finish(false)
				return true
			}
			return false
		})
		if el := ctrl.Doc.Element(target.ID); el != nil {
			if _, ok := el.Kind.(*wb.ShapeElement); ok {
				area := design.HeadlessTextArea(body)
				area.Label("wb-body").Style(style.Width(style.Fill), style.Height(56), style.Padding(6), style.FontSize(13), style.TextColor(p.Ink), style.Background(p.Side), style.Radius(design.DefaultRadii.SM))
				area.OnTextKey(func(k myui.TextKey) bool {
					if k.Key == myui.KeyEscape && !area.Composing() {
						finish(false)
						return true
					}
					return false
				})
			}
		}
		myui.Row().Style(style.Justify(style.End), style.Gap(4)).Children(func() {
			design.ActionButton(locales.CommonCancel(), design.ButtonGhost, p).Label("wb-cancel").OnClick(func() { finish(false) })
			design.ActionButton(locales.CommonSave(), design.ButtonPrimary, p).Label("wb-save").OnClick(func() { finish(true) })
		})
	})
}
