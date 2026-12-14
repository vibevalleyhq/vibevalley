package computer

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const defaultMaxScreenshotEdge = 1280

// Options configures a desktop Computer Use Engine.
type Options struct {
	Driver Driver
	Policy Policy
}

// Engine coordinates desktop observation and input actions behind four mandatory
// safety gates: KillSwitch, OS TCC Permissions, AllowedApps Scope Jail, and SecureInput Fuse.
type Engine struct {
	driver Driver
	kill   KillSwitch

	mu     sync.RWMutex
	policy Policy
}

// NewEngine creates a Computer Use Engine using opts.Driver (defaults to NewNativeDriver()).
func NewEngine(opts Options) *Engine {
	drv := opts.Driver
	if drv == nil {
		drv = NewNativeDriver()
	}
	pol := opts.Policy
	if pol.MaxScreenshotEdge <= 0 {
		pol.MaxScreenshotEdge = defaultMaxScreenshotEdge
	}
	return &Engine{
		driver: drv,
		policy: pol,
	}
}

// SetPolicy updates the engine's runtime safety policy (e.g. AllowedApps scope).
func (e *Engine) SetPolicy(p Policy) {
	if p.MaxScreenshotEdge <= 0 {
		p.MaxScreenshotEdge = defaultMaxScreenshotEdge
	}
	e.mu.Lock()
	e.policy = p
	e.mu.Unlock()
}

// Policy returns the engine's active safety Policy.
func (e *Engine) Policy() Policy {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.policy
}

// KillSwitchStatus reports whether the emergency stop latch is tripped.
func (e *Engine) KillSwitchStatus() (tripped bool, reason string) {
	return e.kill.Status()
}

// TripKillSwitch immediately halts all mutating desktop actions and notifies TakeoverObserver.
func (e *Engine) TripKillSwitch(reason string) {
	e.kill.Trip(reason)
	pol := e.Policy()
	if pol.OnTakeover != nil {
		_, r := e.kill.Status()
		pol.OnTakeover(false, "emergency_stop: "+r)
	}
}

// ResetKillSwitch clears the emergency stop latch.
func (e *Engine) ResetKillSwitch() {
	e.kill.Reset()
}

// Permissions returns OS Screen Recording, Accessibility, frontmost app, and SecureInput status.
func (e *Engine) Permissions(_ context.Context) PermissionsStatus {
	return e.driver.Permissions()
}

// Displays lists active monitors in logical coordinates with Retina scale factors.
func (e *Engine) Displays(_ context.Context) ([]DisplayInfo, error) {
	return e.driver.Displays()
}

// Windows lists visible desktop windows.
func (e *Engine) Windows(_ context.Context) ([]WindowInfo, error) {
	return e.driver.Windows()
}

// AXSnapshot captures a compact accessibility control tree of the frontmost desktop app
// with pre-computed [0..1000] normalized coordinates for zero-screenshot clicking.
func (e *Engine) AXSnapshot(ctx context.Context, maxNodes int) (AXSnapshot, error) {
	if ctx != nil && ctx.Err() != nil {
		return AXSnapshot{}, ctx.Err()
	}
	pol := e.Policy()
	if pol.RequirePermissions {
		st := e.driver.Permissions()
		if !st.Accessibility {
			return AXSnapshot{}, fmt.Errorf("%w: grant Accessibility access in System Settings > Privacy & Security", ErrMissingPermissions)
		}
	}
	return e.driver.AXSnapshot(maxNodes)
}

// FormatAXSnapshot renders controls into a compact indentation-structured text block.
func FormatAXSnapshot(app string, controls []AXControl) AXSnapshot {
	var b strings.Builder
	fmt.Fprintf(&b, "app=%q controls=%d\n", app, len(controls))
	actionable := 0
	for _, c := range controls {
		indent := strings.Repeat("  ", min(c.Depth, 8))
		b.WriteString(indent)
		if c.Ref != "" {
			fmt.Fprintf(&b, "[%s] ", c.Ref)
			actionable++
		}
		b.WriteString(c.Role)
		if c.Title != "" {
			fmt.Fprintf(&b, " %q", c.Title)
		}
		if c.Value != "" && c.Value != c.Title {
			fmt.Fprintf(&b, " value=%q", c.Value)
		}
		if c.HasBounds {
			fmt.Fprintf(&b, " display=%d norm=(%.1f, %.1f)", c.DisplayID, c.NormX, c.NormY)
		}
		b.WriteByte('\n')
	}
	return AXSnapshot{
		App:          app,
		Text:         strings.TrimRight(b.String(), "\n"),
		Controls:     controls,
		ControlCount: actionable,
	}
}

func (e *Engine) checkActionGates(ctx context.Context, requireKeyboard bool, actionDesc string) error {
	if ctx != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	if tripped, reason := e.kill.Status(); tripped {
		return fmt.Errorf("%w (%s)", ErrKillSwitchTripped, reason)
	}
	pol := e.Policy()
	if pol.BeforeActionGate != nil {
		if err := pol.BeforeActionGate(ctx, actionDesc); err != nil {
			return err
		}
		if tripped, reason := e.kill.Status(); tripped {
			return fmt.Errorf("%w (%s)", ErrKillSwitchTripped, reason)
		}
	}
	if pol.YieldOnPhysicalInput {
		if det, ok := e.driver.(PhysicalInputDetector); ok {
			win := pol.PhysicalYieldWindow
			if win <= 0 {
				win = 350 * 1e6 // 350ms in time.Duration
			}
			if intervened, reason := det.RecentPhysicalInput(win.Seconds()); intervened {
				if pol.OnPhysicalYield != nil {
					pol.OnPhysicalYield(reason)
				}
				return fmt.Errorf("%w (%s)", ErrUserInputYield, reason)
			}
		}
	}
	if pol.RequirePermissions {
		st := e.driver.Permissions()
		if !st.Accessibility {
			return fmt.Errorf("%w: grant Accessibility access in System Settings > Privacy & Security", ErrMissingPermissions)
		}
	}
	if len(pol.AllowedApps) > 0 {
		front, err := e.driver.FrontmostApp()
		if err != nil {
			return fmt.Errorf("%w: %v", ErrAppOutOfScope, err)
		}
		if err := pol.checkFrontmostApp(front); err != nil {
			return err
		}
	}
	if requireKeyboard && e.driver.IsSecureInput() {
		return ErrSecureInputActive
	}
	if pol.OnTakeover != nil {
		pol.OnTakeover(true, actionDesc)
	}
	return nil
}

// FocusApplication brings a running desktop application matching query (localized name or bundle ID)
// to the foreground after verifying safety gates.
func (e *Engine) FocusApplication(ctx context.Context, query string) (string, error) {
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return "", fmt.Errorf("%w: empty application query", ErrApplicationNotFound)
	}
	if ctx != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if tripped, reason := e.kill.Status(); tripped {
		return "", fmt.Errorf("%w (%s)", ErrKillSwitchTripped, reason)
	}
	pol := e.Policy()
	if pol.BeforeActionGate != nil {
		if err := pol.BeforeActionGate(ctx, "focus:"+trimmed); err != nil {
			return "", err
		}
		if tripped, reason := e.kill.Status(); tripped {
			return "", fmt.Errorf("%w (%s)", ErrKillSwitchTripped, reason)
		}
	}
	focuser, ok := e.driver.(AppFocuser)
	if !ok {
		return "", ErrUnsupportedPlatform
	}
	activated, err := focuser.FocusApp(trimmed)
	if err != nil {
		return "", err
	}
	if pol.OnTakeover != nil {
		pol.OnTakeover(true, "focus:"+activated)
	}
	return activated, nil
}

func (e *Engine) resolveCoord(coord NormalizedCoord) (DisplayInfo, float64, float64, error) {
	disps, err := e.driver.Displays()
	if err != nil {
		return DisplayInfo{}, 0, 0, err
	}
	return coord.ResolveToLogical(disps)
}

// Screenshot captures DisplayID (0 = primary), downscales to Policy.MaxScreenshotEdge,
// and encodes as JPEG (default) or PNG.
func (e *Engine) Screenshot(ctx context.Context, displayID uint32, format, savePath string) (ScreenshotResult, error) {
	if ctx != nil && ctx.Err() != nil {
		return ScreenshotResult{}, ctx.Err()
	}
	pol := e.Policy()
	if pol.RequirePermissions {
		st := e.driver.Permissions()
		if !st.ScreenRecording {
			return ScreenshotResult{}, fmt.Errorf("%w: grant Screen Recording access in System Settings > Privacy & Security", ErrMissingPermissions)
		}
	}

	img, disp, err := e.driver.CaptureDisplay(displayID)
	if err != nil {
		return ScreenshotResult{}, err
	}
	scaled := downscaleNearest(img, pol.MaxScreenshotEdge)
	bounds := scaled.Bounds()

	fmtName := strings.ToLower(strings.TrimSpace(format))
	if fmtName != "png" {
		fmtName = "jpeg"
	}
	var buf bytes.Buffer
	if fmtName == "png" {
		err = png.Encode(&buf, scaled)
	} else {
		err = jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: 78})
	}
	if err != nil {
		return ScreenshotResult{}, fmt.Errorf("computer: encode %s screenshot: %w", fmtName, err)
	}

	raw := buf.Bytes()
	res := ScreenshotResult{
		DisplayID:   disp.ID,
		Format:      fmtName,
		Width:       bounds.Dx(),
		Height:      bounds.Dy(),
		ScaleFactor: disp.ScaleFactor,
		ByteLength:  len(raw),
	}
	if sp := strings.TrimSpace(savePath); sp != "" {
		if err := os.MkdirAll(filepath.Dir(sp), 0o755); err != nil {
			return ScreenshotResult{}, err
		}
		if err := os.WriteFile(sp, raw, 0o644); err != nil {
			return ScreenshotResult{}, err
		}
		res.SavedPath = sp
	} else {
		res.Base64 = base64.StdEncoding.EncodeToString(raw)
	}
	return res, nil
}

// Click moves to normalized [0..1000] coord and clicks button ("left", "right", "middle").
func (e *Engine) Click(ctx context.Context, coord NormalizedCoord, button string, clicks int) (float64, float64, error) {
	if err := e.checkActionGates(ctx, false, fmt.Sprintf("click(%.0f,%.0f)", coord.X, coord.Y)); err != nil {
		return 0, 0, err
	}
	_, lx, ly, err := e.resolveCoord(coord)
	if err != nil {
		return 0, 0, err
	}
	if err := e.driver.MouseClick(lx, ly, button, clicks); err != nil {
		return 0, 0, err
	}
	return lx, ly, nil
}

// Move moves the cursor to normalized [0..1000] coord.
func (e *Engine) Move(ctx context.Context, coord NormalizedCoord) (float64, float64, error) {
	if err := e.checkActionGates(ctx, false, fmt.Sprintf("move(%.0f,%.0f)", coord.X, coord.Y)); err != nil {
		return 0, 0, err
	}
	_, lx, ly, err := e.resolveCoord(coord)
	if err != nil {
		return 0, 0, err
	}
	if err := e.driver.MouseMove(lx, ly); err != nil {
		return 0, 0, err
	}
	return lx, ly, nil
}

// Scroll moves to normalized [0..1000] coord and scrolls by pixel deltas (deltaX, deltaY).
func (e *Engine) Scroll(ctx context.Context, coord NormalizedCoord, deltaX, deltaY int32) error {
	if err := e.checkActionGates(ctx, false, "scroll"); err != nil {
		return err
	}
	_, lx, ly, err := e.resolveCoord(coord)
	if err != nil {
		return err
	}
	return e.driver.MouseScroll(lx, ly, deltaX, deltaY)
}

// Type injects Unicode text when all four safety gates (including SecureInput fuse) pass.
func (e *Engine) Type(ctx context.Context, text string) error {
	if err := e.checkActionGates(ctx, true, "type"); err != nil {
		return err
	}
	return e.driver.TypeText(text)
}

// Key taps a named virtual key with optional modifiers ("cmd", "shift", "ctrl", "alt").
func (e *Engine) Key(ctx context.Context, key string, modifiers []string) error {
	if err := e.checkActionGates(ctx, true, "key:"+key); err != nil {
		return err
	}
	return e.driver.KeyTap(key, modifiers)
}

func downscaleNearest(src image.Image, maxEdge int) image.Image {
	if maxEdge <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxEdge && h <= maxEdge {
		return src
	}
	var dstW, dstH int
	if w >= h {
		dstW = maxEdge
		dstH = max(1, (h*maxEdge)/w)
	} else {
		dstH = maxEdge
		dstW = max(1, (w*maxEdge)/h)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
	for y := 0; y < dstH; y++ {
		sy := b.Min.Y + (y*h)/dstH
		for x := 0; x < dstW; x++ {
			sx := b.Min.X + (x*w)/dstW
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}
