package computer

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
)

type fakeDriver struct {
	mu          sync.Mutex
	perms       PermissionsStatus
	displays    []DisplayInfo
	frontmost   string
	secureInput bool
	clicks      [][2]float64
	typed       []string
	keys        []string
}

func newFakeDriver() *fakeDriver {
	return &fakeDriver{
		perms: PermissionsStatus{
			Platform:        "darwin",
			ScreenRecording: true,
			Accessibility:   true,
		},
		displays: []DisplayInfo{
			{ID: 1, Primary: true, OriginX: 0, OriginY: 0, Width: 1512, Height: 982, ScaleFactor: 2.0},
			{ID: 2, Primary: false, OriginX: 1512, OriginY: 0, Width: 1920, Height: 1080, ScaleFactor: 2.0},
		},
		frontmost: "Simulator (com.apple.iphonesimulator)",
	}
}

func (f *fakeDriver) Permissions() PermissionsStatus {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := f.perms
	p.FrontmostApp = f.frontmost
	p.SecureInput = f.secureInput
	return p
}

func (f *fakeDriver) Displays() ([]DisplayInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]DisplayInfo, len(f.displays))
	copy(out, f.displays)
	return out, nil
}

func (f *fakeDriver) Windows() ([]WindowInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return []WindowInfo{{WindowID: 10, OwnerName: f.frontmost, Title: "iPhone 16 Pro", Width: 420, Height: 880}}, nil
}

func (f *fakeDriver) AXSnapshot(_ int) (AXSnapshot, error) {
	f.mu.Lock()
	app := f.frontmost
	f.mu.Unlock()
	return FormatAXSnapshot(app, []AXControl{
		{Role: "AXWindow", Title: "iPhone 16 Pro", Depth: 0},
		{Ref: "c1", Role: "AXButton", Title: "Home", DisplayID: 1, NormX: 500, NormY: 920, HasBounds: true, Depth: 1},
	}), nil
}

func (f *fakeDriver) FrontmostApp() (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.frontmost, nil
}

func (f *fakeDriver) IsSecureInput() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.secureInput
}

func (f *fakeDriver) CaptureDisplay(displayID uint32) (image.Image, DisplayInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	disp := f.displays[0]
	for _, d := range f.displays {
		if displayID == d.ID {
			disp = d
		}
	}
	// Simulate a 3024x1964 Retina 2x backing buffer.
	img := image.NewRGBA(image.Rect(0, 0, 2000, 1200))
	img.Set(0, 0, color.RGBA{R: 40, G: 80, B: 120, A: 255})
	return img, disp, nil
}

func (f *fakeDriver) MouseClick(lx, ly float64, _ string, _ int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clicks = append(f.clicks, [2]float64{lx, ly})
	return nil
}

func (f *fakeDriver) MouseMove(float64, float64) error               { return nil }
func (f *fakeDriver) MouseScroll(float64, float64, int32, int32) error { return nil }

func (f *fakeDriver) TypeText(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.typed = append(f.typed, text)
	return nil
}

func (f *fakeDriver) KeyTap(key string, _ []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, key)
	return nil
}

func TestEngine_NormalizedCoordsMultiDisplayAndFourSafetyGates(t *testing.T) {
	ctx := context.Background()
	drv := newFakeDriver()

	var takeoverEvents []string
	eng := NewEngine(Options{
		Driver: drv,
		Policy: Policy{
			AllowedApps:        []string{"Simulator", "VibeValley"},
			RequirePermissions: true,
			MaxScreenshotEdge:  640,
			OnTakeover: func(active bool, summary string) {
				if active {
					takeoverEvents = append(takeoverEvents, "active:"+summary)
				} else {
					takeoverEvents = append(takeoverEvents, "stopped:"+summary)
				}
			},
		},
	})

	// 1. Center click (500, 500) on primary Retina display maps to exact logical midpoint (756, 491).
	lx, ly, err := eng.Click(ctx, NormalizedCoord{X: 500, Y: 500}, "left", 1)
	if err != nil {
		t.Fatalf("Click primary center: %v", err)
	}
	if lx != 756 || ly != 491 {
		t.Fatalf("expected logical (756, 491), got (%.1f, %.1f)", lx, ly)
	}

	// 2. Secondary display (ID=2, OriginX=1512, Width=1920x1080): (500, 500) -> (1512+960=2472, 540).
	lx2, ly2, err := eng.Click(ctx, NormalizedCoord{DisplayID: 2, X: 500, Y: 500}, "left", 1)
	if err != nil {
		t.Fatalf("Click secondary display: %v", err)
	}
	if lx2 != 2472 || ly2 != 540 {
		t.Fatalf("expected secondary logical (2472, 540), got (%.1f, %.1f)", lx2, ly2)
	}

	// 3. Out-of-range coordinates fail closed.
	if _, _, err := eng.Click(ctx, NormalizedCoord{X: 1200, Y: 100}, "left", 1); !errors.Is(err, ErrCoordOutOfRange) {
		t.Fatalf("expected ErrCoordOutOfRange, got %v", err)
	}

	// 4. Screenshot downscales 2000x1200 Retina image to MaxScreenshotEdge=640 (640x384).
	shot, err := eng.Screenshot(ctx, 0, "jpeg", "")
	if err != nil {
		t.Fatalf("Screenshot: %v", err)
	}
	if shot.Width != 640 || shot.Height != 384 || shot.Base64 == "" {
		t.Fatalf("expected downscaled 640x384 screenshot, got %+v", shot)
	}

	// 4b. AXSnapshot returns compact control tree with pre-computed normalized coords.
	axSnap, err := eng.AXSnapshot(ctx, 0)
	if err != nil || axSnap.ControlCount != 1 {
		t.Fatalf("AXSnapshot unexpected: snap=%+v err=%v", axSnap, err)
	}

	// 5. App Scope Jail: switching frontmost app to Terminal immediately blocks injection!
	drv.mu.Lock()
	drv.frontmost = "Terminal (com.apple.Terminal)"
	drv.mu.Unlock()
	if _, _, err := eng.Click(ctx, NormalizedCoord{X: 100, Y: 100}, "left", 1); !errors.Is(err, ErrAppOutOfScope) {
		t.Fatalf("expected ErrAppOutOfScope when Terminal is frontmost, got %v", err)
	}

	// Restore Simulator frontmost, then test SecureInput password fuse!
	drv.mu.Lock()
	drv.frontmost = "Simulator (com.apple.iphonesimulator)"
	drv.secureInput = true
	drv.mu.Unlock()
	if err := eng.Type(ctx, "hunter2"); !errors.Is(err, ErrSecureInputActive) {
		t.Fatalf("expected ErrSecureInputActive during password entry, got %v", err)
	}
	if err := eng.Key(ctx, "enter", nil); !errors.Is(err, ErrSecureInputActive) {
		t.Fatalf("expected ErrSecureInputActive on KeyTap, got %v", err)
	}

	drv.mu.Lock()
	drv.secureInput = false
	drv.mu.Unlock()
	if err := eng.Type(ctx, "hello simulator"); err != nil {
		t.Fatalf("Type after secureInput cleared: %v", err)
	}

	// 6. KillSwitch trips atomically, blocks ALL actions, notifies takeover hook, and recovers on Reset.
	eng.TripKillSwitch("user pressed Cmd+Shift+.")
	if _, _, err := eng.Click(ctx, NormalizedCoord{X: 200, Y: 200}, "left", 1); !errors.Is(err, ErrKillSwitchTripped) {
		t.Fatalf("expected ErrKillSwitchTripped, got %v", err)
	}
	eng.ResetKillSwitch()
	if _, _, err := eng.Click(ctx, NormalizedCoord{X: 200, Y: 200}, "left", 1); err != nil {
		t.Fatalf("expected Click to succeed after ResetKillSwitch, got %v", err)
	}

	// 7. Missing OS permission gate.
	drv.mu.Lock()
	drv.perms.Accessibility = false
	drv.mu.Unlock()
	if _, _, err := eng.Click(ctx, NormalizedCoord{X: 200, Y: 200}, "left", 1); !errors.Is(err, ErrMissingPermissions) {
		t.Fatalf("expected ErrMissingPermissions, got %v", err)
	}
	if len(takeoverEvents) == 0 {
		t.Fatalf("expected OnTakeover observer events")
	}
}
