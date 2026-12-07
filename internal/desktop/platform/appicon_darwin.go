//go:build darwin

package platform

import (
	"sync"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

const appleFontSmoothingKey = "AppleFontSmoothing"

var fontSmoothingOnce sync.Once

// DisableDefaultFontSmoothing disables macOS CoreGraphics' default font-smoothing
// stroke dilation (10–22% heavier ink) in-memory before text rendering initializes,
// while preserving any explicit user `defaults` or CLI `-AppleFontSmoothing` setting.
// Mirrors apps/mac/src/platform/host/ops.rs:213-225 using purego/objc (zero CGO).
func DisableDefaultFontSmoothing() {
	fontSmoothingOnce.Do(func() {
		disableDefaultFontSmoothingFor(appleFontSmoothingKey)
	})
}

func disableDefaultFontSmoothingFor(key string) {
	if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL); err != nil {
		return
	}
	clsDefaults := objc.GetClass("NSUserDefaults")
	clsString := objc.GetClass("NSString")
	clsNumber := objc.GetClass("NSNumber")
	clsDict := objc.GetClass("NSDictionary")
	if clsDefaults == 0 || clsString == 0 || clsNumber == 0 || clsDict == 0 {
		return
	}

	defaults := objc.ID(clsDefaults).Send(objc.RegisterName("standardUserDefaults"))
	if defaults == 0 {
		return
	}
	nsKey := objc.ID(clsString).Send(objc.RegisterName("stringWithUTF8String:"), key)
	if nsKey == 0 {
		return
	}
	// Preserve any explicit user preference or CLI override.
	if existing := defaults.Send(objc.RegisterName("objectForKey:"), nsKey); existing != 0 {
		return
	}
	zero := objc.ID(clsNumber).Send(objc.RegisterName("numberWithInt:"), int32(0))
	if zero == 0 {
		return
	}
	dict := objc.ID(clsDict).Send(objc.RegisterName("dictionaryWithObject:forKey:"), zero, nsKey)
	if dict != 0 {
		defaults.Send(objc.RegisterName("registerDefaults:"), dict)
	}
}

func activateRegularApp() {
	if !appRunning.Load() {
		return
	}
	mygo.App.SetActivationPolicy(mygo.ActivationPolicyRegular)
	mygo.App.Focus()
}
