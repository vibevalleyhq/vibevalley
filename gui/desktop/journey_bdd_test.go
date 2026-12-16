package desktop

import (
	"strings"
	"testing"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/host/platform"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/gui/testkit"
	"vibevalley.dev/vibevalley/internal/client/bridge"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

// DesktopDriver defines the narrow behavioral contract shared by in-memory UI
// journeys (testerDesktopDriver) and external process automation journeys.
type DesktopDriver interface {
	ExpectVisible(t testing.TB, label string)
	ExpectHidden(t testing.TB, label string)
	Press(t testing.TB, label string)
	Shortcut(t testing.TB, mods myui.Modifiers, key myui.Key)
	ExpectRoute(t testing.TB, route shell.RouteID)
	SetRailOpen(t testing.TB, open bool)
	Restart(t testing.TB)
	CheckClean(t testing.TB)
}

type testerDesktopDriver struct {
	t        *testing.T
	prefsDir string
	width    float32
	height   float32
	hygiene  testkit.HygieneOptions
	wb       *Workbench
	sh       *shell.Shell
	tt       *myui.Tester
}

func newTesterDesktopDriver(t *testing.T, w, h float32, opts ...testkit.HygieneOptions) *testerDesktopDriver {
	t.Helper()
	var hygiene testkit.HygieneOptions
	if len(opts) > 0 {
		hygiene = opts[0]
	}
	d := &testerDesktopDriver{
		t:        t,
		prefsDir: t.TempDir(),
		width:    w,
		height:   h,
		hygiene:  hygiene,
	}
	d.mount()
	return d
}

func (d *testerDesktopDriver) mount() {
	d.t.Helper()
	wb, sh, _ := newSeededWorkbenchWithPrefs(d.t, d.prefsDir)
	d.wb = wb
	d.sh = sh
	d.sh.OpeningVisible = false
	d.sh.SetLocale(protocol.LocaleZh)
	d.tt = testkit.NewTester(d.t, d.sh.View, d.width, d.height, d.hygiene)
	d.settle()
}

func (d *testerDesktopDriver) settle() {
	d.tt.Frame()
	d.tt.Advance(180 * time.Millisecond)
	d.tt.Frame()
}

func (d *testerDesktopDriver) ExpectVisible(t testing.TB, label string) {
	t.Helper()
	testkit.AssertVisibleBounds(t, d.tt, d.width, d.height, label)
}

func (d *testerDesktopDriver) ExpectHidden(t testing.TB, label string) {
	t.Helper()
	if _, ok := d.tt.Find(label); ok {
		t.Fatalf("expected %q to be hidden, but it is visible", label)
	}
}

func (d *testerDesktopDriver) Press(t testing.TB, label string) {
	t.Helper()
	if err := d.tt.Click(label); err != nil {
		t.Fatalf("press %q: %v", label, err)
	}
	d.settle()
}

func (d *testerDesktopDriver) Shortcut(t testing.TB, mods myui.Modifiers, key myui.Key) {
	t.Helper()
	d.tt.Key(mods, key)
	d.settle()
}

func (d *testerDesktopDriver) ExpectRoute(t testing.TB, route shell.RouteID) {
	t.Helper()
	if d.sh.Route != route {
		t.Fatalf("route = %q, want %q", d.sh.Route, route)
	}
}

func (d *testerDesktopDriver) SetRailOpen(t testing.TB, open bool) {
	t.Helper()
	d.sh.SetSidebarOpen(open)
	d.settle()
}

func (d *testerDesktopDriver) Restart(t testing.TB) {
	t.Helper()
	if d.wb != nil {
		d.wb.Close()
	}
	if d.sh != nil {
		d.sh.Close()
	}
	d.mount()
}

func (d *testerDesktopDriver) CheckClean(t testing.TB) {
	t.Helper()
	testkit.AssertHygiene(t, d.tt, d.hygiene)
}

func railLabelForRoute(t testing.TB, route shell.RouteID) string {
	t.Helper()
	for _, it := range shell.DefaultNavItems {
		if it.Route == route {
			if it.LabelFn != nil {
				if lbl := it.LabelFn(); lbl != "" {
					return lbl
				}
			}
			return it.Label
		}
	}
	t.Fatalf("route %q not found in DefaultNavItems", route)
	return ""
}

func newSeededWorkbenchWithPrefs(t *testing.T, prefsDir string) (*Workbench, *shell.Shell, *stubInProc) {
	t.Helper()
	wb0, sh0, stub := newSeededWorkbench(t)
	wb0.Close()
	sh0.Close()

	b := bridge.NewBridge(nil)
	if err := b.AttachEmbedded(stub); err != nil {
		t.Fatalf("AttachEmbedded: %v", err)
	}
	sh := shell.NewShellWithOptions(b, platform.NewHost(), false, shell.Options{PrefsDir: prefsDir})
	sh.OpeningVisible = false
	wb := NewWorkbench()
	wb.Bind(sh)
	t.Cleanup(func() {
		wb.Close()
		sh.Close()
	})
	return wb, sh, stub
}

func TestJourneyLeftRailCollapseRestoreAndRestart(t *testing.T) {
	d := newTesterDesktopDriver(t, 1280, 820)

	// Given a freshly launched desktop app, the left navigation rail is visible.
	d.ExpectVisible(t, "nav-rail")

	// When the user collapses the rail, a slim restore strip appears.
	d.SetRailOpen(t, false)
	d.ExpectHidden(t, "nav-rail")
	d.ExpectVisible(t, "nav-rail-reopen")

	// When the user clicks the restore trigger, the rail returns.
	d.Press(t, locales.ProjectsShowSidebar())
	d.ExpectVisible(t, "nav-rail")

	// When the rail is collapsed again and the app restarts with persisted prefs,
	// the left rail is still visible on launch.
	d.SetRailOpen(t, false)
	d.Restart(t)
	d.ExpectVisible(t, "nav-rail")
	d.CheckClean(t)
}

func TestJourneyRailNavigationAcrossCoreRoutes(t *testing.T) {
	// TODO: tighten AllowOwnedWrites once pre-existing signal writes in
	// gui/state/query.go:295, gui/pages/channels/helpers.go:27, and
	// gui/pages/settings/{state,page_profile_voice,page_memory_github}.go are refactored.
	d := newTesterDesktopDriver(t, 1440, 900, testkit.HygieneOptions{AllowOwnedWrites: true})

	routes := []shell.RouteID{
		shell.RouteBoard,
		shell.RouteChannels,
		shell.RouteProjects,
		shell.RouteNotes,
		shell.RouteSettings,
	}
	for _, route := range routes {
		d.Press(t, railLabelForRoute(t, route))
		d.ExpectRoute(t, route)
		d.ExpectVisible(t, "nav-rail")
	}
	d.CheckClean(t)
}

func TestJourneyCommandPaletteQuickSwitchAndDismiss(t *testing.T) {
	d := newTesterDesktopDriver(t, 1440, 900)

	// Given the app is on /board, Cmd+K opens the command palette and Esc dismisses it.
	d.Press(t, railLabelForRoute(t, shell.RouteBoard))
	d.ExpectRoute(t, shell.RouteBoard)

	d.Shortcut(t, myui.Cmd, myui.KeyK)
	if !d.sh.PaletteState.Open.Peek() {
		t.Fatal("expected Cmd+K to open command palette")
	}
	d.Shortcut(t, 0, myui.KeyEscape)
	if d.sh.PaletteState.Open.Peek() {
		t.Fatal("expected Escape to dismiss command palette")
	}
	d.ExpectVisible(t, "nav-rail")
	d.CheckClean(t)
}

func TestJourneyBoardIssueModalOpenAndDismiss(t *testing.T) {
	d := newTesterDesktopDriver(t, 1440, 900)

	d.Press(t, railLabelForRoute(t, shell.RouteBoard))
	d.ExpectRoute(t, shell.RouteBoard)

	d.wb.Board.SelectIssue(d.sh, "iss-1")
	d.settle()
	d.ExpectVisible(t, "issue-detail-modal")
	if !strings.Contains(strings.Join(d.tt.Texts(), " "), "Implement native Kanban") {
		t.Fatalf("expected issue detail title in modal, got %v", d.tt.Texts())
	}

	d.Shortcut(t, 0, myui.KeyEscape)
	d.ExpectHidden(t, "issue-detail-modal")
	d.ExpectVisible(t, "nav-rail")
	d.CheckClean(t)
}
