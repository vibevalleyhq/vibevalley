package farm

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/locales"
)

type hudLayout int

const (
	hudWide hudLayout = iota
	hudTwoRows
	hudCompact
)

// Equal side tracks keep the camera selector centred as the balance changes.
func hudSide(align style.Alignment, content func()) {
	myui.Column().Style(style.Grow(1), style.Width(0), style.MinWidth(0), style.Align(align)).Children(content)
}

func hudSurface(el myui.Element, p design.Palette) myui.Element {
	return el.Style(
		style.Background(p.Elevated.Alpha(.97)), style.BorderWidth(1), style.BorderColor(p.Line),
		style.Radius(13), style.Shadow(style.BoxShadow{Y: 3, Blur: 12, Color: p.Float}),
	)
}

func hudBar(p design.Palette, content func()) {
	hudSurface(myui.Row(), p).Style(style.NoShrink(true), style.Padding(5), style.Gap(3),
		style.Align(style.Center)).Children(content)
}

func hudDivider(p design.Palette) {
	myui.Box().Style(style.Width(1), style.Height(16), style.MarginX(4), style.Background(p.LineStrong))
}

// The farm's sky and storefront controls supplement the shared icon set.
var farmGlyphs = map[string]*myui.Path{
	"map":      hudPath("M2 5L8 2L16 5L22 2V19L16 22L8 19L2 22Z M8 2V19 M16 5V22"),
	"tea":      hudPath("M2 20L10 5L18 20Z M6.5 12L9 14L11 12L14 13 M14 12L17 8L23 20H18 M16 4A1.5 1.5 0 1 1 19 4A1.5 1.5 0 1 1 16 4Z"),
	"village":  hudPath("M2 10L12 2L22 10 M4 9V21H20V9 M9 21V14H15V21"),
	"workshop": hudPath("M2 21V4H6L7 12L14 7V12L22 7V21Z M6 17H8 M12 17H14 M18 17H18.5"),
	"harbor":   hudPath("M2 15H22L18 20H6Z M12 15V2L20 12H12 M9 6V12H4Z"),
	"dawn":     hudPath("M2 17H22 M5 21H19 M6 17A6 6 0 0 1 18 17 M12 8V2 M9 5L12 2L15 5 M4 9L5.5 10.5 M20 9L18.5 10.5"),
	"dusk":     hudPath("M2 17H22 M5 21H19 M6 17A6 6 0 0 1 18 17 M12 2V8 M9 5L12 8L15 5 M4 9L5.5 10.5 M20 9L18.5 10.5"),
	"rain":     hudPath("M5 15C0 13 1 6 6 6C9 0 18 2 18 8C23 8 24 15 19 15 M8 14L6 19 M13 15L11 21 M18 14L16 19"),
	"stall":    hudPath("M4 11V21H20V11 M2 8L5 3H19L22 8 M2 8C2 13 9 13 9 8C9 13 15 13 15 8C15 13 22 13 22 8Z M9 21V15H15V21"),
}

func hudPath(path string) *myui.Path {
	glyph, err := myui.ParsePath(path)
	if err != nil {
		panic(err)
	}
	return glyph.Cap(myui.RoundCap).Join(myui.RoundJoin)
}

func hudIcon(name string, fg style.Color) {
	glyph := farmGlyphs[name]
	if glyph == nil {
		design.Icon(name, 17, fg)
		return
	}
	myui.Box().Style(style.Width(17), style.Height(17), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		pt.Transform(myui.Scaling(r.W/24, r.H/24).Then(myui.Translation(r.X, r.Y)), func() {
			pt.StrokePath(glyph, 1.9, fg)
		})
	})
}

func hudButton(p design.Palette, label, text, icon string, active bool, onClick func()) myui.Element {
	bg, fg, hover := style.Transparent, p.Ink, p.Hover
	if active {
		bg, fg, hover = p.Accent, p.OnAccent, p.AccentHover
	}
	inset := 10
	if text == "" {
		inset = 7
	}
	return myui.ButtonBase().Label(label).Style(
		style.Direction(style.Horizontal), style.Height(31), style.PaddingX(inset), style.Gap(6),
		style.Align(style.Center), style.Justify(style.Center), style.Radius(8), style.NoShrink(true),
		style.Background(bg), style.Hover(style.Background(hover)), style.Cursor(style.CursorPointer),
	).OnClick(onClick).Children(func() {
		if icon != "" {
			hudIcon(icon, fg)
		}
		if text != "" {
			design.Text(text, design.RoleHeading, p, style.TextColor(fg), style.SingleLine(true))
		}
	})
}

func (pg *Page) wallet(s *shell.Shell, p design.Palette, coins, daily string, open bool, layout hudLayout) {
	hudBar(p, func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(5), style.PaddingX(6)).Children(func() {
			design.Icon("spend", 21, p.WarnInk)
			design.Ellipsis(coins, design.RoleMetric, p, style.FontSize(16), style.MaxWidth(68)).
				Tooltip(coins + " " + locales.FarmCoins())
			if layout != hudCompact {
				design.Text(locales.FarmCoins(), design.RoleMuted, p)
			}
		})
		if daily != "—" {
			hudDivider(p)
			myui.Row().Style(style.Gap(5), style.Align(style.Center), style.PaddingRight(7)).Children(func() {
				if layout != hudCompact {
					design.Text(locales.FarmToday(), design.RoleMuted, p)
				} else {
					design.Icon("calendar", 15, p.Muted)
				}
				design.Text(daily, design.RoleHeading, p).Tooltip(locales.FarmToday())
			})
		}
		title := locales.FarmShop()
		if layout == hudCompact {
			title = ""
		}
		btn := hudButton(p, locales.FarmShop(), title, "stall", open, func() {
			nowOpen := !pg.ShopOpen.Peek()
			pg.ShopOpen.Set(nowOpen)
			if nowOpen {
				pg.LoadShop(s)
			} else {
				pg.repaintStage()
			}
		}).Tooltip(locales.FarmShop())
		if !open {
			btn.Style(style.Background(p.OkSoft), style.Hover(style.Background(p.Accent.Alpha(.22))))
		}
	})
}

func cameraTitle(preset engine.CameraPreset) string {
	switch preset {
	case engine.CameraTea:
		return locales.FarmTeaHills()
	case engine.CameraVillage:
		return locales.FarmVillage()
	case engine.CameraTown:
		return locales.FarmWorkshop()
	case engine.CameraHarbor:
		return locales.FarmHarbor()
	default:
		return locales.FarmOverview()
	}
}

func (pg *Page) cameraControls(s *shell.Shell, p design.Palette, preset engine.CameraPreset, layout hudLayout) {
	hudBar(p, func() {
		// After the overview, list districts in their left-to-right map order.
		for _, opt := range []struct {
			preset      engine.CameraPreset
			label, icon string
		}{
			{engine.CameraOverview, "farm-view-full", "map"},
			{engine.CameraTea, "farm-view-tea", "tea"},
			{engine.CameraVillage, "farm-view-village", "village"},
			{engine.CameraTown, "farm-view-town", "workshop"},
			{engine.CameraHarbor, "farm-view-harbor", "harbor"},
		} {
			active := preset == opt.preset
			title, icon := cameraTitle(opt.preset), opt.icon
			if layout == hudCompact && !active {
				title = ""
			} else if layout == hudTwoRows {
				icon = ""
			}
			hudButton(p, opt.label, title, icon, active, func() {
				pg.mu.Lock()
				pg.world.SetCameraPreset(opt.preset)
				pg.mu.Unlock()
				pg.bumpHUD(s)
			}).Tooltip(locales.FarmScenicView(cameraTitle(opt.preset)))
		}
		hudDivider(p)
		hudButton(p, "farm-reset-camera", "", "wbFit", false, func() {
			pg.mu.Lock()
			pg.world.ResetCamera()
			pg.mu.Unlock()
			pg.bumpHUD(s)
		}).Tooltip(locales.FarmReset())
	})
}

func (pg *Page) weather(s *shell.Shell, p design.Palette, tod engine.TimeOfDay, rain bool, layout hudLayout) {
	sky := p
	sky.Accent, sky.OnAccent, sky.AccentHover = p.WarnSoft, p.WarnInk, p.Wheat.Alpha(.27)
	if tod == engine.TimeNight {
		sky.Accent, sky.OnAccent, sky.AccentHover = p.Water.Alpha(.2), p.Water, p.Water.Alpha(.3)
	}
	hudBar(p, func() {
		for _, opt := range []struct {
			tod                engine.TimeOfDay
			label, title, icon string
		}{
			{engine.TimeDawn, "Dawn", locales.FarmDawn(), "dawn"},
			{engine.TimeNoon, "Day", locales.FarmDay(), "themeLight"},
			{engine.TimeDusk, "Dusk", locales.FarmDusk(), "dusk"},
			{engine.TimeNight, "Night", locales.FarmNight(), "themeDark"},
		} {
			title := ""
			active := tod == opt.tod
			if active && layout != hudCompact {
				title = opt.title
			}
			hudButton(sky, opt.label, title, opt.icon, active, func() {
				pg.mu.Lock()
				pg.world.SetTimeOfDay(opt.tod)
				pg.lastMsg = locales.FarmSkySwitched(opt.title)
				pg.mu.Unlock()
				pg.bumpHUD(s)
			}).Tooltip(opt.title)
		}
		hudDivider(p)
		sky.Accent, sky.OnAccent, sky.AccentHover = p.Water.Alpha(.2), p.Water, p.Water.Alpha(.3)
		hudButton(sky, "Rain", "", "rain", rain, func() {
			pg.mu.Lock()
			pg.world.ToggleRain()
			pg.mu.Unlock()
			pg.bumpHUD(s)
		}).Tooltip(locales.FarmRain())
	})
}

func hudTools(s *shell.Shell, p design.Palette, layout hudLayout) {
	hudBar(p, func() {
		repos, phone := locales.FarmRepos(), locales.FarmPhone()
		if layout == hudCompact {
			repos, phone = "", ""
		}
		hudButton(p, "farm-repos", repos, "repos", false, func() {
			s.Navigate(string(shell.RouteProjects))
		}).Tooltip(locales.FarmRepos())
		hudDivider(p)
		hudButton(p, "farm-phone", phone, "call", false, func() {
			s.Navigate(string(shell.RouteChannels))
		}).Tooltip(locales.FarmPhone())
	})
}
