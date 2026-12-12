//go:build darwin && !ios

package computer

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/ebitengine/purego/objc"
)

const (
	cfEncodingUTF8            uint32  = 0x08000100
	cfNumberInt64Type         uintptr = 4
	cfNumberFloat64Type       uintptr = 13
	cgWindowOptOnScreenNoDesk uint32  = 1 | 16 // kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements
	axValueTypeCGPoint        uint32  = 1
	axValueTypeCGSize         uint32  = 2
	defaultMaxAXNodes                 = 200
)

func newCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return macAPI.cfStrCreateCStr(0, &b[0], cfEncodingUTF8)
}

func cfRefToString(ref uintptr) string {
	if ref == 0 || macAPI.cfGetTypeID(ref) != macAPI.cfStringGetTypeID() {
		return ""
	}
	var buf [512]byte
	if !macAPI.cfStringGetCStr(ref, &buf[0], len(buf), cfEncodingUTF8) {
		return ""
	}
	if idx := bytes.IndexByte(buf[:], 0); idx >= 0 {
		return string(buf[:idx])
	}
	return string(buf[:])
}

func cfDictString(dict uintptr, key uintptr) string {
	return cfRefToString(macAPI.cfDictGetValue(dict, key))
}

func cfDictInt64(dict uintptr, key uintptr) (int64, bool) {
	v := macAPI.cfDictGetValue(dict, key)
	if v == 0 {
		return 0, false
	}
	var out int64
	if !macAPI.cfNumberGetInt64(v, cfNumberInt64Type, &out) {
		return 0, false
	}
	return out, true
}

func cfDictFloat64(dict uintptr, key uintptr) (float64, bool) {
	v := macAPI.cfDictGetValue(dict, key)
	if v == 0 {
		return 0, false
	}
	var out float64
	if !macAPI.cfNumberGetFloat(v, cfNumberFloat64Type, &out) {
		return 0, false
	}
	return out, true
}

// Windows enumerates visible normal-layer on-screen macOS windows via CGWindowListCopyWindowInfo.
func (d darwinDriver) Windows() ([]WindowInfo, error) {
	if err := macAPI.init(); err != nil {
		return nil, err
	}
	arr := macAPI.cgWindowListCopyInfo(cgWindowOptOnScreenNoDesk, 0)
	if arr == 0 {
		return nil, errors.New("computer: CGWindowListCopyWindowInfo returned nil")
	}
	defer macAPI.cfRelease(arr)

	kNum := newCFString("kCGWindowNumber")
	kOwner := newCFString("kCGWindowOwnerName")
	kName := newCFString("kCGWindowName")
	kLayer := newCFString("kCGWindowLayer")
	kBounds := newCFString("kCGWindowBounds")
	kX := newCFString("X")
	kY := newCFString("Y")
	kW := newCFString("Width")
	kH := newCFString("Height")
	defer func() {
		for _, k := range []uintptr{kNum, kOwner, kName, kLayer, kBounds, kX, kY, kW, kH} {
			if k != 0 {
				macAPI.cfRelease(k)
			}
		}
	}()

	count := macAPI.cfArrayGetCount(arr)
	var out []WindowInfo
	for i := range count {
		dict := macAPI.cfArrayGetValAt(arr, i)
		if dict == 0 {
			continue
		}
		if layer, ok := cfDictInt64(dict, kLayer); ok && layer != 0 {
			continue
		}
		winID, _ := cfDictInt64(dict, kNum)
		owner := strings.TrimSpace(cfDictString(dict, kOwner))
		title := strings.TrimSpace(cfDictString(dict, kName))
		var x, y, w, h float64
		if bDict := macAPI.cfDictGetValue(dict, kBounds); bDict != 0 {
			x, _ = cfDictFloat64(bDict, kX)
			y, _ = cfDictFloat64(bDict, kY)
			w, _ = cfDictFloat64(bDict, kW)
			h, _ = cfDictFloat64(bDict, kH)
		}
		if w <= 1 || h <= 1 || owner == "" {
			continue
		}
		out = append(out, WindowInfo{
			WindowID:  uint32(winID),
			OwnerName: owner,
			Title:     title,
			X:         x,
			Y:         y,
			Width:     w,
			Height:    h,
		})
	}
	return out, nil
}

func frontmostPID() (int32, string, error) {
	wsCls := objc.GetClass("NSWorkspace")
	if wsCls == 0 {
		return 0, "", errors.New("computer: NSWorkspace unavailable")
	}
	ws := objc.ID(wsCls).Send(objc.RegisterName("sharedWorkspace"))
	if ws == 0 {
		return 0, "", errors.New("computer: sharedWorkspace nil")
	}
	app := ws.Send(objc.RegisterName("frontmostApplication"))
	if app == 0 {
		return 0, "", errors.New("computer: no frontmostApplication")
	}
	pid := int32(app.Send(objc.RegisterName("processIdentifier")))
	name := nsStringToGo(app.Send(objc.RegisterName("localizedName")))
	bundle := nsStringToGo(app.Send(objc.RegisterName("bundleIdentifier")))
	label := name
	if name != "" && bundle != "" {
		label = name + " (" + bundle + ")"
	} else if label == "" {
		label = bundle
	}
	if pid <= 0 {
		return 0, label, errors.New("computer: invalid frontmost PID")
	}
	return pid, label, nil
}

// AXSnapshot walks the frontmost macOS application's AXUIElement control tree and
// pre-computes [0..1000] normalized click coordinates for interactive controls.
func (d darwinDriver) AXSnapshot(maxNodes int) (AXSnapshot, error) {
	if err := macAPI.init(); err != nil {
		return AXSnapshot{}, err
	}
	if macAPI.axCreateApp == nil || macAPI.axCopyAttrValue == nil {
		return AXSnapshot{}, ErrUnsupportedPlatform
	}
	if macAPI.axIsProcessTrusted != nil && !macAPI.axIsProcessTrusted() {
		return AXSnapshot{}, fmt.Errorf("%w: grant Accessibility access to inspect native AX control trees", ErrMissingPermissions)
	}
	if maxNodes <= 0 {
		maxNodes = defaultMaxAXNodes
	}

	pid, appLabel, err := frontmostPID()
	if err != nil {
		return AXSnapshot{}, err
	}
	disps, _ := d.Displays()

	appElem := macAPI.axCreateApp(pid)
	if appElem == 0 {
		return AXSnapshot{}, errors.New("computer: AXUIElementCreateApplication returned nil")
	}
	defer macAPI.cfRelease(appElem)

	kWindows := newCFString("AXWindows")
	kChildren := newCFString("AXChildren")
	kRole := newCFString("AXRole")
	kTitle := newCFString("AXTitle")
	kDesc := newCFString("AXDescription")
	kVal := newCFString("AXValue")
	kPos := newCFString("AXPosition")
	kSize := newCFString("AXSize")
	defer func() {
		for _, k := range []uintptr{kWindows, kChildren, kRole, kTitle, kDesc, kVal, kPos, kSize} {
			if k != 0 {
				macAPI.cfRelease(k)
			}
		}
	}()

	copyAttr := func(elem, attr uintptr) (uintptr, bool) {
		var out uintptr
		if rc := macAPI.axCopyAttrValue(elem, attr, &out); rc != 0 || out == 0 {
			return 0, false
		}
		return out, true
	}
	readStrAttr := func(elem, attr uintptr) string {
		v, ok := copyAttr(elem, attr)
		if !ok {
			return ""
		}
		defer macAPI.cfRelease(v)
		return strings.TrimSpace(cfRefToString(v))
	}
	readPointOrSize := func(elem, attr uintptr, kind uint32) ([2]float64, bool) {
		if macAPI.axValueGetPointOrSize == nil {
			return [2]float64{}, false
		}
		v, ok := copyAttr(elem, attr)
		if !ok {
			return [2]float64{}, false
		}
		defer macAPI.cfRelease(v)
		var pair [2]float64
		if !macAPI.axValueGetPointOrSize(v, kind, &pair) {
			return [2]float64{}, false
		}
		return pair, true
	}

	var controls []AXControl
	nextRef := 1

	var walk func(elem uintptr, depth int)
	walk = func(elem uintptr, depth int) {
		if elem == 0 || len(controls) >= maxNodes || depth > 12 {
			return
		}
		role := readStrAttr(elem, kRole)
		title := readStrAttr(elem, kTitle)
		if title == "" {
			title = readStrAttr(elem, kDesc)
		}
		val := readStrAttr(elem, kVal)

		pos, hasPos := readPointOrSize(elem, kPos, axValueTypeCGPoint)
		sz, hasSz := readPointOrSize(elem, kSize, axValueTypeCGSize)

		keep := role != "" && (!isNoiseAXRole(role) || title != "" || val != "")
		childDepth := depth
		if keep {
			ctrl := AXControl{
				Role:  role,
				Title: title,
				Value: val,
				Depth: depth,
			}
			if hasPos && hasSz && sz[0] > 1 && sz[1] > 1 {
				cx := pos[0] + sz[0]/2.0
				cy := pos[1] + sz[1]/2.0
				if dispID, nx, ny, ok := logicalToNormalized(disps, cx, cy); ok {
					ctrl.DisplayID = dispID
					ctrl.NormX = nx
					ctrl.NormY = ny
					ctrl.HasBounds = true
					if isInteractiveAXRole(role) {
						ctrl.Ref = fmt.Sprintf("c%d", nextRef)
						nextRef++
					}
				}
			}
			controls = append(controls, ctrl)
			childDepth = depth + 1
		}

		attrKey := kChildren
		if depth == 0 {
			attrKey = kWindows
		}
		arr, ok := copyAttr(elem, attrKey)
		if !ok && depth == 0 {
			arr, ok = copyAttr(elem, kChildren)
		}
		if !ok {
			return
		}
		defer macAPI.cfRelease(arr)
		if macAPI.cfGetTypeID(arr) != macAPI.cfArrayGetTypeID() {
			return
		}
		n := macAPI.cfArrayGetCount(arr)
		for i := range n {
			if len(controls) >= maxNodes {
				break
			}
			walk(macAPI.cfArrayGetValAt(arr, i), childDepth)
		}
	}

	walk(appElem, 0)
	return FormatAXSnapshot(appLabel, controls), nil
}

func isInteractiveAXRole(role string) bool {
	switch role {
	case "AXButton", "AXTextField", "AXTextArea", "AXSearchField", "AXCheckBox",
		"AXRadioButton", "AXPopUpButton", "AXComboBox", "AXMenuItem", "AXMenuButton",
		"AXTab", "AXLink", "AXSlider", "AXIncrementor", "AXSwitch":
		return true
	default:
		return false
	}
}

func isNoiseAXRole(role string) bool {
	switch role {
	case "AXGroup", "AXSplitGroup", "AXScrollArea", "AXLayoutArea", "AXUnknown":
		return true
	default:
		return false
	}
}

func logicalToNormalized(displays []DisplayInfo, lx, ly float64) (uint32, float64, float64, bool) {
	for _, d := range displays {
		if d.Width <= 0 || d.Height <= 0 {
			continue
		}
		if lx >= d.OriginX && lx <= d.OriginX+d.Width && ly >= d.OriginY && ly <= d.OriginY+d.Height {
			nx := math.Round(((lx-d.OriginX)/d.Width)*10000) / 10
			ny := math.Round(((ly-d.OriginY)/d.Height)*10000) / 10
			return d.ID, min(1000, max(0, nx)), min(1000, max(0, ny)), true
		}
	}
	return 0, 0, 0, false
}
