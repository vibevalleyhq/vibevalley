//go:build darwin && !ios

package computer

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

const (
	cgEventLeftMouseDown  uint32 = 1
	cgEventLeftMouseUp    uint32 = 2
	cgEventRightMouseDown uint32 = 3
	cgEventRightMouseUp   uint32 = 4
	cgEventMouseMoved     uint32 = 5
	cgEventOtherMouseDown uint32 = 25
	cgEventOtherMouseUp   uint32 = 26

	cgMouseButtonLeft   uint32 = 0
	cgMouseButtonRight  uint32 = 1
	cgMouseButtonCenter uint32 = 2

	cgHIDEventTap             uint32 = 0
	cgMouseEventClickState    uint32 = 1
	cgScrollEventUnitPixel    uint32 = 0
	cgWindowListOptionOnScr   uint32 = 1

	cgEventFlagShift   uint64 = 0x00020000
	cgEventFlagControl uint64 = 0x00040000
	cgEventFlagAlt     uint64 = 0x00080000
	cgEventFlagCommand uint64 = 0x00100000

	cgEventSourceStatePrivate   int32  = -1
	cgEventSourceStateHIDSystem int32  = 1
	vkEscape                    uint16 = 0x35
)

var lastSyntheticMousePostNs atomic.Int64

type darwinBindings struct {
	once sync.Once
	err  error

	cfRelease         func(cf uintptr)
	cfGetTypeID       func(cf uintptr) uintptr
	cfStringGetTypeID func() uintptr
	cfArrayGetTypeID  func() uintptr
	cfArrayGetCount   func(arr uintptr) int
	cfArrayGetValAt   func(arr uintptr, idx int) uintptr
	cfDictGetValue    func(dict, key uintptr) uintptr
	cfNumberGetFloat  func(num uintptr, numType uintptr, out *float64) bool
	cfNumberGetInt64  func(num uintptr, numType uintptr, out *int64) bool
	cfStrCreateCStr   func(alloc uintptr, cstr *byte, encoding uint32) uintptr
	cfDataGetLength   func(data uintptr) int
	cfDataGetBytes    func(data uintptr, loc, length int, buf *byte)
	cfStringGetCStr   func(str uintptr, buf *byte, maxLen int, encoding uint32) bool

	cgWindowListCopyInfo     func(option uint32, relWin uint32) uintptr

	cgPreflightScreenCapture func() bool
	cgMainDisplayID          func() uint32
	cgGetActiveDisplayList   func(max uint32, active *uint32, count *uint32) int32
	cgDisplayPixelsWide      func(display uint32) uintptr
	cgDisplayPixelsHigh      func(display uint32) uintptr
	cgDisplayCopyMode        func(display uint32) uintptr
	cgDisplayModeGetWidth    func(mode uintptr) uintptr
	cgDisplayModeGetHeight   func(mode uintptr) uintptr
	cgDisplayModeGetPixWidth func(mode uintptr) uintptr
	cgDisplayModeRelease     func(mode uintptr)

	cgDisplayCreateImage      func(display uint32) uintptr
	cgImageRelease            func(img uintptr)
	cgImageGetWidth           func(img uintptr) uintptr
	cgImageGetHeight          func(img uintptr) uintptr
	cgImageGetBytesPerRow     func(img uintptr) uintptr
	cgImageGetBitsPerPixel    func(img uintptr) uintptr
	cgImageGetDataProvider    func(img uintptr) uintptr
	cgDataProviderCopyData    func(prov uintptr) uintptr

	cgEventCreateMouse       func(source uintptr, mouseType uint32, x, y float64, button uint32) uintptr
	cgEventSetIntField       func(event uintptr, field uint32, val int64)
	cgEventCreateScroll2     func(source uintptr, units uint32, wheelCount uint32, wheel1, wheel2, wheel3 int32) uintptr
	cgEventCreateKeyboard    func(source uintptr, virtualKey uint16, keyDown bool) uintptr
	cgEventSetUnicodeString  func(event uintptr, strLen uintptr, chars *uint16)
	cgEventSetFlags          func(event uintptr, flags uint64)
	cgEventPost              func(tap uint32, event uintptr)
	cgEventSourceCreate      func(stateID int32) uintptr
	cgEventSourceSecSince    func(stateID int32, eventType uint32) float64
	cgEventSourceKeyState    func(stateID int32, key uint16) bool

	axIsProcessTrusted       func() bool
	axCreateApp              func(pid int32) uintptr
	axCopyAttrValue          func(elem, attr uintptr, out *uintptr) int32
	axValueGetPointOrSize    func(val uintptr, valType uint32, out *[2]float64) bool
	isSecureEventInput       func() bool
}

var macAPI darwinBindings

func (b *darwinBindings) init() error {
	b.once.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			b.err = fmt.Errorf("computer: dlopen CoreFoundation: %w", err)
			return
		}
		cg, err := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			b.err = fmt.Errorf("computer: dlopen CoreGraphics: %w", err)
			return
		}
		appSvc, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			b.err = fmt.Errorf("computer: dlopen ApplicationServices: %w", err)
			return
		}
		carbon, _ := purego.Dlopen("/System/Library/Frameworks/Carbon.framework/Carbon", purego.RTLD_LAZY|purego.RTLD_GLOBAL)

		purego.RegisterLibFunc(&b.cfRelease, cf, "CFRelease")
		purego.RegisterLibFunc(&b.cfGetTypeID, cf, "CFGetTypeID")
		purego.RegisterLibFunc(&b.cfStringGetTypeID, cf, "CFStringGetTypeID")
		purego.RegisterLibFunc(&b.cfArrayGetTypeID, cf, "CFArrayGetTypeID")
		purego.RegisterLibFunc(&b.cfArrayGetCount, cf, "CFArrayGetCount")
		purego.RegisterLibFunc(&b.cfArrayGetValAt, cf, "CFArrayGetValueAtIndex")
		purego.RegisterLibFunc(&b.cfDictGetValue, cf, "CFDictionaryGetValue")
		purego.RegisterLibFunc(&b.cfNumberGetFloat, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&b.cfNumberGetInt64, cf, "CFNumberGetValue")
		purego.RegisterLibFunc(&b.cfStrCreateCStr, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&b.cfDataGetLength, cf, "CFDataGetLength")
		purego.RegisterLibFunc(&b.cfDataGetBytes, cf, "CFDataGetBytes")
		purego.RegisterLibFunc(&b.cfStringGetCStr, cf, "CFStringGetCString")
		purego.RegisterLibFunc(&b.cgWindowListCopyInfo, cg, "CGWindowListCopyWindowInfo")

		if sym, sErr := purego.Dlsym(cg, "CGPreflightScreenCaptureAccess"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.cgPreflightScreenCapture, sym)
		}
		purego.RegisterLibFunc(&b.cgMainDisplayID, cg, "CGMainDisplayID")
		purego.RegisterLibFunc(&b.cgGetActiveDisplayList, cg, "CGGetActiveDisplayList")
		purego.RegisterLibFunc(&b.cgDisplayPixelsWide, cg, "CGDisplayPixelsWide")
		purego.RegisterLibFunc(&b.cgDisplayPixelsHigh, cg, "CGDisplayPixelsHigh")
		purego.RegisterLibFunc(&b.cgDisplayCopyMode, cg, "CGDisplayCopyDisplayMode")
		purego.RegisterLibFunc(&b.cgDisplayModeGetWidth, cg, "CGDisplayModeGetWidth")
		purego.RegisterLibFunc(&b.cgDisplayModeGetHeight, cg, "CGDisplayModeGetHeight")
		purego.RegisterLibFunc(&b.cgDisplayModeGetPixWidth, cg, "CGDisplayModeGetPixelWidth")
		purego.RegisterLibFunc(&b.cgDisplayModeRelease, cg, "CGDisplayModeRelease")

		purego.RegisterLibFunc(&b.cgDisplayCreateImage, cg, "CGDisplayCreateImage")
		purego.RegisterLibFunc(&b.cgImageRelease, cg, "CGImageRelease")
		purego.RegisterLibFunc(&b.cgImageGetWidth, cg, "CGImageGetWidth")
		purego.RegisterLibFunc(&b.cgImageGetHeight, cg, "CGImageGetHeight")
		purego.RegisterLibFunc(&b.cgImageGetBytesPerRow, cg, "CGImageGetBytesPerRow")
		purego.RegisterLibFunc(&b.cgImageGetBitsPerPixel, cg, "CGImageGetBitsPerPixel")
		purego.RegisterLibFunc(&b.cgImageGetDataProvider, cg, "CGImageGetDataProvider")
		purego.RegisterLibFunc(&b.cgDataProviderCopyData, cg, "CGDataProviderCopyData")

		purego.RegisterLibFunc(&b.cgEventCreateMouse, cg, "CGEventCreateMouseEvent")
		purego.RegisterLibFunc(&b.cgEventSetIntField, cg, "CGEventSetIntegerValueField")
		purego.RegisterLibFunc(&b.cgEventCreateScroll2, cg, "CGEventCreateScrollWheelEvent2")
		purego.RegisterLibFunc(&b.cgEventCreateKeyboard, cg, "CGEventCreateKeyboardEvent")
		purego.RegisterLibFunc(&b.cgEventSetUnicodeString, cg, "CGEventKeyboardSetUnicodeString")
		purego.RegisterLibFunc(&b.cgEventSetFlags, cg, "CGEventSetFlags")
		purego.RegisterLibFunc(&b.cgEventPost, cg, "CGEventPost")
		if sym, sErr := purego.Dlsym(cg, "CGEventSourceCreate"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.cgEventSourceCreate, sym)
		}
		if sym, sErr := purego.Dlsym(cg, "CGEventSourceSecondsSinceLastEventType"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.cgEventSourceSecSince, sym)
		}
		if sym, sErr := purego.Dlsym(cg, "CGEventSourceKeyState"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.cgEventSourceKeyState, sym)
		}

		if sym, sErr := purego.Dlsym(appSvc, "AXIsProcessTrusted"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.axIsProcessTrusted, sym)
		}
		if sym, sErr := purego.Dlsym(appSvc, "AXUIElementCreateApplication"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.axCreateApp, sym)
		}
		if sym, sErr := purego.Dlsym(appSvc, "AXUIElementCopyAttributeValue"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.axCopyAttrValue, sym)
		}
		if sym, sErr := purego.Dlsym(appSvc, "AXValueGetValue"); sErr == nil && sym != 0 {
			purego.RegisterFunc(&b.axValueGetPointOrSize, sym)
		}
		if carbon != 0 {
			if sym, sErr := purego.Dlsym(carbon, "IsSecureEventInputEnabled"); sErr == nil && sym != 0 {
				purego.RegisterFunc(&b.isSecureEventInput, sym)
			}
		}
	})
	return b.err
}

type darwinDriver struct{}

// NewNativeDriver returns the zero-CGo purego macOS desktop Driver.
func NewNativeDriver() Driver {
	return darwinDriver{}
}

func (d darwinDriver) Permissions() PermissionsStatus {
	st := PermissionsStatus{Platform: "darwin"}
	if macAPI.init() != nil {
		return st
	}
	if macAPI.cgPreflightScreenCapture != nil {
		st.ScreenRecording = macAPI.cgPreflightScreenCapture()
	}
	if macAPI.axIsProcessTrusted != nil {
		st.Accessibility = macAPI.axIsProcessTrusted()
	}
	st.SecureInput = d.IsSecureInput()
	if app, err := d.FrontmostApp(); err == nil {
		st.FrontmostApp = app
	}
	return st
}

func (d darwinDriver) IsSecureInput() bool {
	if macAPI.init() != nil || macAPI.isSecureEventInput == nil {
		return false
	}
	return macAPI.isSecureEventInput()
}

func (d darwinDriver) FrontmostApp() (string, error) {
	wsCls := objc.GetClass("NSWorkspace")
	if wsCls == 0 {
		return "", errors.New("computer: NSWorkspace unavailable")
	}
	ws := objc.ID(wsCls).Send(objc.RegisterName("sharedWorkspace"))
	if ws == 0 {
		return "", errors.New("computer: sharedWorkspace nil")
	}
	app := ws.Send(objc.RegisterName("frontmostApplication"))
	if app == 0 {
		return "", errors.New("computer: no frontmostApplication")
	}
	nameObj := app.Send(objc.RegisterName("localizedName"))
	bundleObj := app.Send(objc.RegisterName("bundleIdentifier"))
	name := nsStringToGo(nameObj)
	bundle := nsStringToGo(bundleObj)
	if name != "" && bundle != "" {
		return name + " (" + bundle + ")", nil
	}
	if name != "" {
		return name, nil
	}
	return bundle, nil
}

func (d darwinDriver) FocusApp(query string) (string, error) {
	want := strings.ToLower(strings.TrimSpace(query))
	if want == "" {
		return "", ErrApplicationNotFound
	}
	wsCls := objc.GetClass("NSWorkspace")
	if wsCls == 0 {
		return "", errors.New("computer: NSWorkspace unavailable")
	}
	ws := objc.ID(wsCls).Send(objc.RegisterName("sharedWorkspace"))
	if ws == 0 {
		return "", errors.New("computer: sharedWorkspace nil")
	}
	apps := ws.Send(objc.RegisterName("runningApplications"))
	if apps == 0 {
		return "", ErrApplicationNotFound
	}
	count := int(apps.Send(objc.RegisterName("count")))
	selAt := objc.RegisterName("objectAtIndex:")
	selName := objc.RegisterName("localizedName")
	selBundle := objc.RegisterName("bundleIdentifier")
	selActivate := objc.RegisterName("activateWithOptions:")

	var partialApp objc.ID
	var partialLabel string
	for i := range count {
		app := apps.Send(selAt, uintptr(i))
		if app == 0 {
			continue
		}
		name := nsStringToGo(app.Send(selName))
		bundle := nsStringToGo(app.Send(selBundle))
		ln := strings.ToLower(name)
		lb := strings.ToLower(bundle)
		if ln == want || lb == want {
			// NSApplicationActivateIgnoringOtherApps = 1 << 1
			app.Send(selActivate, uintptr(2))
			if name != "" {
				return name, nil
			}
			return bundle, nil
		}
		if partialApp == 0 && ((ln != "" && strings.Contains(ln, want)) || (lb != "" && strings.Contains(lb, want))) {
			partialApp = app
			if name != "" {
				partialLabel = name
			} else {
				partialLabel = bundle
			}
		}
	}
	if partialApp != 0 {
		partialApp.Send(selActivate, uintptr(2))
		return partialLabel, nil
	}
	return "", fmt.Errorf("%w: %s", ErrApplicationNotFound, query)
}

func (d darwinDriver) RecentPhysicalInput(windowSeconds float64) (bool, string) {
	if macAPI.init() != nil {
		return false, ""
	}
	if windowSeconds <= 0 {
		windowSeconds = 0.35
	}
	if macAPI.cgEventSourceKeyState != nil && macAPI.cgEventSourceKeyState(cgEventSourceStateHIDSystem, vkEscape) {
		return true, "physical Escape key pressed"
	}
	if macAPI.cgEventSourceSecSince == nil {
		return false, ""
	}
	// Ignore mouse-move timestamps falling inside our own synthetic mouse post guard window (120ms).
	sinceSynthSec := 999.0
	if lastNs := lastSyntheticMousePostNs.Load(); lastNs > 0 {
		sinceSynthSec = float64(time.Now().UnixNano()-lastNs) / 1e9
	}
	for _, evType := range []uint32{cgEventMouseMoved, cgEventLeftMouseDown, cgEventRightMouseDown} {
		sec := macAPI.cgEventSourceSecSince(cgEventSourceStateHIDSystem, evType)
		if sec >= 0 && sec <= windowSeconds && sinceSynthSec > 0.14 {
			return true, "physical mouse movement"
		}
	}
	return false, ""
}

func newPrivateEventSource() (uintptr, func()) {
	if macAPI.cgEventSourceCreate == nil {
		return 0, func() {}
	}
	src := macAPI.cgEventSourceCreate(cgEventSourceStatePrivate)
	if src == 0 {
		return 0, func() {}
	}
	return src, func() { macAPI.cfRelease(src) }
}

func nsStringToGo(ns objc.ID) string {
	if ns == 0 || macAPI.init() != nil {
		return ""
	}
	const cfStringEncodingUTF8 uint32 = 0x08000100
	var buf [512]byte
	if !macAPI.cfStringGetCStr(uintptr(ns), &buf[0], len(buf), cfStringEncodingUTF8) {
		return ""
	}
	if idx := bytes.IndexByte(buf[:], 0); idx >= 0 {
		return string(buf[:idx])
	}
	return string(buf[:])
}

func (d darwinDriver) Displays() ([]DisplayInfo, error) {
	if err := macAPI.init(); err != nil {
		return nil, err
	}
	var ids [16]uint32
	var count uint32
	if rc := macAPI.cgGetActiveDisplayList(uint32(len(ids)), &ids[0], &count); rc != 0 || count == 0 {
		mainID := macAPI.cgMainDisplayID()
		if mainID == 0 {
			return nil, ErrDisplayNotFound
		}
		ids[0] = mainID
		count = 1
	}
	mainID := macAPI.cgMainDisplayID()
	out := make([]DisplayInfo, 0, count)
	offsetX := 0.0
	for i := uint32(0); i < count; i++ {
		id := ids[i]
		logicalW := float64(macAPI.cgDisplayPixelsWide(id))
		logicalH := float64(macAPI.cgDisplayPixelsHigh(id))
		scale := 1.0
		if mode := macAPI.cgDisplayCopyMode(id); mode != 0 {
			mw := float64(macAPI.cgDisplayModeGetWidth(mode))
			mh := float64(macAPI.cgDisplayModeGetHeight(mode))
			pw := float64(macAPI.cgDisplayModeGetPixWidth(mode))
			macAPI.cgDisplayModeRelease(mode)
			if mw > 0 && mh > 0 {
				logicalW = mw
				logicalH = mh
				if pw > 0 {
					scale = pw / mw
				}
			}
		}
		out = append(out, DisplayInfo{
			ID:          id,
			Primary:     id == mainID || (i == 0 && mainID == 0),
			OriginX:     offsetX,
			OriginY:     0,
			Width:       logicalW,
			Height:      logicalH,
			ScaleFactor: scale,
		})
		offsetX += logicalW
	}
	return out, nil
}

func (d darwinDriver) CaptureDisplay(displayID uint32) (image.Image, DisplayInfo, error) {
	if err := macAPI.init(); err != nil {
		return nil, DisplayInfo{}, err
	}
	disps, err := d.Displays()
	if err != nil {
		return nil, DisplayInfo{}, err
	}
	var target DisplayInfo
	found := false
	for _, info := range disps {
		if (displayID == 0 && info.Primary) || info.ID == displayID {
			target = info
			found = true
			break
		}
	}
	if !found {
		return nil, DisplayInfo{}, ErrDisplayNotFound
	}

	cgImg := macAPI.cgDisplayCreateImage(target.ID)
	if cgImg == 0 {
		return nil, DisplayInfo{}, fmt.Errorf("%w: CGDisplayCreateImage returned nil (check Screen Recording permission)", ErrMissingPermissions)
	}
	defer macAPI.cgImageRelease(cgImg)

	w := int(macAPI.cgImageGetWidth(cgImg))
	h := int(macAPI.cgImageGetHeight(cgImg))
	bpr := int(macAPI.cgImageGetBytesPerRow(cgImg))
	bpp := int(macAPI.cgImageGetBitsPerPixel(cgImg))
	if w <= 0 || h <= 0 || bpp < 24 {
		return nil, DisplayInfo{}, errors.New("computer: unsupported CGImage pixel layout")
	}

	prov := macAPI.cgImageGetDataProvider(cgImg)
	if prov == 0 {
		return nil, DisplayInfo{}, errors.New("computer: nil CGImageDataProvider")
	}
	cfData := macAPI.cgDataProviderCopyData(prov)
	if cfData == 0 {
		return nil, DisplayInfo{}, errors.New("computer: nil CFData from display capture")
	}
	defer macAPI.cfRelease(cfData)

	length := macAPI.cfDataGetLength(cfData)
	if length < h*bpr || length <= 0 {
		return nil, DisplayInfo{}, errors.New("computer: truncated display buffer")
	}
	src := make([]byte, length)
	macAPI.cfDataGetBytes(cfData, 0, length, &src[0])

	rgba := image.NewRGBA(image.Rect(0, 0, w, h))
	step := bpp / 8
	for y := range h {
		row := src[y*bpr:]
		for x := range w {
			px := row[x*step:]
			// macOS CGDisplayCreateImage uses BGRA little-endian (kCGBitmapByteOrder32Little | PremultipliedFirst).
			b := px[0]
			g := px[1]
			r := px[2]
			a := byte(255)
			if step >= 4 {
				a = px[3]
			}
			rgba.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
	}
	return rgba, target, nil
}

func (d darwinDriver) MouseMove(lx, ly float64) error {
	if err := macAPI.init(); err != nil {
		return err
	}
	src, releaseSrc := newPrivateEventSource()
	defer releaseSrc()
	ev := macAPI.cgEventCreateMouse(src, cgEventMouseMoved, lx, ly, cgMouseButtonLeft)
	if ev == 0 {
		return errors.New("computer: CGEventCreateMouseEvent failed")
	}
	defer macAPI.cfRelease(ev)
	lastSyntheticMousePostNs.Store(time.Now().UnixNano())
	macAPI.cgEventPost(cgHIDEventTap, ev)
	lastSyntheticMousePostNs.Store(time.Now().UnixNano())
	return nil
}

func (d darwinDriver) MouseClick(lx, ly float64, button string, clicks int) error {
	if err := macAPI.init(); err != nil {
		return err
	}
	if clicks <= 0 {
		clicks = 1
	}
	src, releaseSrc := newPrivateEventSource()
	defer releaseSrc()
	downType, upType, btn := cgEventLeftMouseDown, cgEventLeftMouseUp, cgMouseButtonLeft
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "right":
		downType, upType, btn = cgEventRightMouseDown, cgEventRightMouseUp, cgMouseButtonRight
	case "middle", "center":
		downType, upType, btn = cgEventOtherMouseDown, cgEventOtherMouseUp, cgMouseButtonCenter
	}
	for i := 1; i <= clicks; i++ {
		down := macAPI.cgEventCreateMouse(src, downType, lx, ly, btn)
		up := macAPI.cgEventCreateMouse(src, upType, lx, ly, btn)
		if down == 0 || up == 0 {
			if down != 0 {
				macAPI.cfRelease(down)
			}
			if up != 0 {
				macAPI.cfRelease(up)
			}
			return errors.New("computer: CGEventCreateMouseEvent failed")
		}
		macAPI.cgEventSetIntField(down, cgMouseEventClickState, int64(i))
		macAPI.cgEventSetIntField(up, cgMouseEventClickState, int64(i))
		lastSyntheticMousePostNs.Store(time.Now().UnixNano())
		macAPI.cgEventPost(cgHIDEventTap, down)
		macAPI.cgEventPost(cgHIDEventTap, up)
		lastSyntheticMousePostNs.Store(time.Now().UnixNano())
		macAPI.cfRelease(down)
		macAPI.cfRelease(up)
	}
	return nil
}

func (d darwinDriver) MouseScroll(lx, ly float64, deltaX, deltaY int32) error {
	if err := d.MouseMove(lx, ly); err != nil {
		return err
	}
	ev := macAPI.cgEventCreateScroll2(0, cgScrollEventUnitPixel, 2, deltaY, deltaX, 0)
	if ev == 0 {
		return errors.New("computer: CGEventCreateScrollWheelEvent2 failed")
	}
	defer macAPI.cfRelease(ev)
	macAPI.cgEventPost(cgHIDEventTap, ev)
	return nil
}

func (d darwinDriver) TypeText(text string) error {
	if err := macAPI.init(); err != nil {
		return err
	}
	if text == "" {
		return nil
	}
	u16 := utf16.Encode([]rune(text))
	const chunk = 16
	for start := 0; start < len(u16); start += chunk {
		end := min(start+chunk, len(u16))
		part := u16[start:end]
		for _, isDown := range []bool{true, false} {
			ev := macAPI.cgEventCreateKeyboard(0, 0, isDown)
			if ev == 0 {
				return errors.New("computer: CGEventCreateKeyboardEvent failed")
			}
			macAPI.cgEventSetUnicodeString(ev, uintptr(len(part)), &part[0])
			macAPI.cgEventPost(cgHIDEventTap, ev)
			macAPI.cfRelease(ev)
		}
	}
	return nil
}

func (d darwinDriver) KeyTap(key string, modifiers []string) error {
	if err := macAPI.init(); err != nil {
		return err
	}
	vk, ok := macVirtualKeyCode(key)
	if !ok {
		return fmt.Errorf("computer: unsupported key %q", key)
	}
	flags := parseMacModifierFlags(modifiers)
	for _, isDown := range []bool{true, false} {
		ev := macAPI.cgEventCreateKeyboard(0, vk, isDown)
		if ev == 0 {
			return errors.New("computer: CGEventCreateKeyboardEvent failed")
		}
		if flags != 0 {
			macAPI.cgEventSetFlags(ev, flags)
		}
		macAPI.cgEventPost(cgHIDEventTap, ev)
		macAPI.cfRelease(ev)
	}
	return nil
}

func parseMacModifierFlags(mods []string) uint64 {
	var f uint64
	for _, m := range mods {
		switch strings.ToLower(strings.TrimSpace(m)) {
		case "cmd", "command", "meta", "super":
			f |= cgEventFlagCommand
		case "shift":
			f |= cgEventFlagShift
		case "ctrl", "control":
			f |= cgEventFlagControl
		case "alt", "opt", "option":
			f |= cgEventFlagAlt
		}
	}
	return f
}

func macVirtualKeyCode(key string) (uint16, bool) {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "return", "enter":
		return 0x24, true
	case "tab":
		return 0x30, true
	case "space":
		return 0x31, true
	case "backspace", "delete":
		return 0x33, true
	case "esc", "escape":
		return 0x35, true
	case "left", "arrowleft":
		return 0x7B, true
	case "right", "arrowright":
		return 0x7C, true
	case "down", "arrowdown":
		return 0x7D, true
	case "up", "arrowup":
		return 0x7E, true
	case "a":
		return 0x00, true
	case "s":
		return 0x01, true
	case "d":
		return 0x02, true
	case "f":
		return 0x03, true
	case "z":
		return 0x06, true
	case "x":
		return 0x07, true
	case "c":
		return 0x08, true
	case "v":
		return 0x09, true
	case "w":
		return 0x0D, true
	case "q":
		return 0x0C, true
	case "r":
		return 0x0F, true
	case "t":
		return 0x11, true
	default:
		return 0, false
	}
}
