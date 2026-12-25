//go:build darwin

package platform

import (
	"runtime"
	"sync"

	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"vibevalley.dev/vibevalley/pkg/nativeabi"
)

const appleFontSmoothingKey = "AppleFontSmoothing"

var (
	fontSmoothingOnce sync.Once
	foundationOnce    sync.Once
	foundationLib     *nativeabi.Library
)

func initFoundationABI() *nativeabi.Library {
	foundationOnce.Do(func() {
		foundationLib, _ = nativeabi.Open("/System/Library/Frameworks/Foundation.framework/Foundation")
	})
	return foundationLib
}

func init() {
	DisableDefaultFontSmoothing()
}

// DisableDefaultFontSmoothing disables macOS CoreGraphics' default font-smoothing
// stroke dilation (10–22% heavier ink) in-memory before text rendering initializes,
// while preserving any explicit user `defaults` or CLI `-AppleFontSmoothing` setting.
// Mirrors apps/mac/src/platform/host/ops.rs:213-225 using purego/objc (zero CGO).
func disableDefaultFontSmoothing() {
	fontSmoothingOnce.Do(func() {
		disableDefaultFontSmoothingFor(appleFontSmoothingKey)
	})
}

func nsStringUTF8(s string) objc.ID {
	clsString := objc.GetClass("NSString")
	if clsString == 0 {
		return 0
	}
	cstr := append([]byte(s), 0)
	id := objc.Send[objc.ID](objc.ID(clsString), objc.RegisterName("stringWithUTF8String:"), &cstr[0])
	runtime.KeepAlive(cstr)
	return id
}

func disableDefaultFontSmoothingFor(key string) {
	if lib := initFoundationABI(); lib == nil || !lib.OK() {
		return
	}
	clsDefaults := objc.GetClass("NSUserDefaults")
	clsNumber := objc.GetClass("NSNumber")
	clsDict := objc.GetClass("NSDictionary")
	if clsDefaults == 0 || clsNumber == 0 || clsDict == 0 {
		return
	}

	defaults := objc.Send[objc.ID](objc.ID(clsDefaults), objc.RegisterName("standardUserDefaults"))
	if defaults == 0 {
		return
	}
	nsKey := nsStringUTF8(key)
	if nsKey == 0 {
		return
	}
	// Preserve any explicit user preference or CLI override.
	if existing := objc.Send[objc.ID](defaults, objc.RegisterName("objectForKey:"), nsKey); existing != 0 {
		return
	}
	zero := objc.Send[objc.ID](objc.ID(clsNumber), objc.RegisterName("numberWithInt:"), int32(0))
	if zero == 0 {
		return
	}
	dict := objc.Send[objc.ID](objc.ID(clsDict), objc.RegisterName("dictionaryWithObject:forKey:"), zero, nsKey)
	if dict != 0 {
		objc.Send[struct{}](defaults, objc.RegisterName("registerDefaults:"), dict)
	}
}

func activateRegularApp() {
	if !appRunning.Load() {
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	mygo.App.Focus()
}
