package farm

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/engine"
	"vibevalley.dev/vibevalley/gui/engine/math3d"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/game"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func TestFarmHUD(t *testing.T) {
	b := bridge.NewBridge(nil)
	defer b.Close()
	b.ApplyBundle(protocol.SliceMaskFarm, protocol.SliceBundle{
		Farm: protocol.FarmFrame{Seq: 1, Progress: &protocol.Progress{
			Coins: 1200, Daily: &protocol.DailyTaskBoard{Tasks: []protocol.DailyTask{{Completed: true}, {}, {}}},
		}},
	})
	s := shell.NewShell(b, platform.NewHost(), false)
	defer s.Close()
	defer s.SetLocale(s.Locale)
	s.SetLocale(protocol.LocaleEn)
	clock := int64(2500)
	s.DioramaClockMS = &clock
	pg := New()
	defer pg.Close()
	tt := myui.NewTester(func() { pg.Render(s) }, 1280, 760)
	defer tt.Close()
	tt.Frame()

	snap := func(name string) {
		if dir := os.Getenv("VV_ACCEPT_SHOTS_DIR"); dir != "" {
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			f, err := os.Create(filepath.Join(dir, "farm-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	snap("day")
	for _, dst := range []struct {
		preset engine.CameraPreset
		target math3d.Vec3
	}{
		{engine.CameraTea, math3d.V3(-2.3, .7, 9.8)},
		{engine.CameraHarbor, math3d.V3(10.5, 1, -2.2)},
	} {
		r, _ := tt.Find("farm-view")
		cam := pg.surface.Camera
		x, y, _ := cam.Project(dst.target, r.X+r.W*.5, r.Y+r.H*.52)
		pos := myui.Point{X: x, Y: y}
		tt.MoveTo(pos)
		tt.Frame()
		if tt.Cursor() != style.CursorPointer || pg.world.CamPreset != engine.CameraOverview {
			t.Errorf("hovering %s should only indicate that the district can be selected", dst.preset)
		}
		tt.ClickAt(pos)
		tt.Frame()
		if pg.world.CamPreset != dst.preset || cam.Target != dst.target || cam.Zoom != 1.8 {
			t.Errorf("map pick for %s selected %s at %v with zoom %v", dst.preset, pg.world.CamPreset, cam.Target, cam.Zoom)
		}
		snap(string(dst.preset))
		click("farm-view-full")
	}
	for _, width := range []float32{1280, 1200, 960, 780, 670, 570, 440} {
		tt.Resize(width, 580)
		tt.Frame()
		var rects []myui.Rect
		for _, label := range []string{locales.FarmShop(), "farm-view-full", "farm-view-tea", "farm-view-village", "farm-view-town", "farm-view-harbor", "farm-reset-camera", "Dawn", "Day", "Dusk", "Night", "Rain", "farm-repos", "farm-phone"} {
			r, ok := tt.Find(label)
			if !ok || r.W < 28 || r.H < 28 || r.X < 0 || r.X+r.W > width || r.Y < 0 || r.Y+r.H > 580 {
				t.Errorf("width %v: %s missing, clipped or too small: %v", width, label, r)
			}
			for _, prev := range rects {
				if r.X < prev.X+prev.W && r.X+r.W > prev.X && r.Y < prev.Y+prev.H && r.Y+r.H > prev.Y {
					t.Errorf("width %v: %s overlaps: %v and %v", width, label, r, prev)
				}
			}
			rects = append(rects, r)
		}
		snap(fmt.Sprintf("%.0f", width))
	}
	for _, preset := range []engine.CameraPreset{engine.CameraTown, engine.CameraTea, engine.CameraVillage, engine.CameraHarbor} {
		click("farm-view-" + string(preset))
		if pg.world.CamPreset != preset {
			t.Errorf("camera %s not selected", preset)
		}
	}
	click("farm-reset-camera")
	if pg.world.CamPreset != engine.CameraOverview {
		t.Error("camera not reset")
	}
	s.SetLocale(protocol.LocaleZh)
	tt.Frame()
	click("Night")
	click("Rain")
	if pg.world.TimeOfDay != engine.TimeNight || !pg.world.RainEnabled {
		t.Error("sky/rain controls did not reach world")
	}
	tt.Resize(1080, 680)
	tt.Frame()
	snap("night")
	before, _ := tt.Find("farm-phone")
	click(locales.FarmShop())
	if !pg.ShopOpen.Peek() || len(pg.shopView.Items) != 0 || pg.lastMsg == "" {
		t.Fatal("an offline shop should display a sync error without offering sample purchases")
	}
	// A short catalog should not push the footer down to the bottom of the scene.
	pg.shopView.Items = []protocol.ShopItem{
		{Id: "lantern", Title: "Lantern"}, {Id: "bench", Title: "Bench"}, {Id: "pavilion", Title: "Pavilion"},
	}
	s.MarkDirty()
	tt.Frame()
	last, itemOK := tt.Find("farm-shop-buy-pavilion")
	footer, footerOK := tt.Find("farm-share-channel")
	tools, toolsOK := tt.Find("farm-phone")
	if gap := footer.Y - (last.Y + last.H); !itemOK || !footerOK || gap < 0 || gap > 52 || pg.shopScroll.MaxY() > 0 {
		t.Errorf("short catalog should fit above its footer: item=%v footer=%v scroll=%v", last, footer, pg.shopScroll.MaxY())
	}
	if !toolsOK || tools != before {
		t.Errorf("scene tools moved with the shop footer: %v to %v", before, tools)
	}
	pg.shopView.Items = game.ShopItemsView([]string{"deco_stone_lantern"}, nil)
	pg.lastMsg = ""
	s.MarkDirty()
	tt.Frame()
	snap("shop")
	if pg.shopScroll.MaxY() <= 0 {
		t.Fatal("catalog should scroll")
	}
	pg.shopScroll.ScrollTo(0, pg.shopScroll.MaxY())
	tt.Frame()
	s.MarkDirty()
	tt.Frame()
	if pg.shopScroll.Y() <= 0 {
		t.Error("catalog jumped back to the top after a refresh")
	}
	click("farm-shop-refresh")
	if len(pg.shopView.Items) == 0 || pg.lastMsg == "" {
		t.Error("a failed refresh should keep the last catalog and show the error")
	}
	click("farm-shop-close")
	if pg.ShopOpen.Peek() {
		t.Fatal("shop did not close")
	}
	if u, st := tt.Untracked(), tt.StaticEffects(); len(u)+len(st) != 0 {
		t.Errorf("untracked %v, static %v", u, st)
	}
}
