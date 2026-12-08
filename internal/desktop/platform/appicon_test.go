//go:build darwin

package platform

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

func TestDisableDefaultFontSmoothingRegistersNSUserDefaults(t *testing.T) {
	// init() already registers AppleFontSmoothing=0 before any mygo text engine boots.
	clsDefaults := objc.GetClass("NSUserDefaults")
	if clsDefaults == 0 {
		t.Fatal("NSUserDefaults class unavailable")
	}
	defaults := objc.Send[objc.ID](objc.ID(clsDefaults), objc.RegisterName("standardUserDefaults"))
	if defaults == 0 {
		t.Fatal("standardUserDefaults returned nil")
	}
	nsKey := nsStringUTF8(appleFontSmoothingKey)
	if nsKey == 0 {
		t.Fatal("nsStringUTF8 returned nil")
	}
	obj := objc.Send[objc.ID](defaults, objc.RegisterName("objectForKey:"), nsKey)
	if obj == 0 {
		t.Fatal("AppleFontSmoothing not registered in NSUserDefaults from init()")
	}
	got := objc.Send[int](defaults, objc.RegisterName("integerForKey:"), nsKey)
	if got != 0 {
		t.Fatalf("NSUserDefaults integerForKey(AppleFontSmoothing) = %d, want 0", got)
	}

	// Verify AppleFontSmoothing=0 survives a subsequent registerDefaults: call
	// (matching mygo/internal/darwin/app.go registering NSAutoFillHeuristicsEnabled).
	clsNumber := objc.GetClass("NSNumber")
	clsDict := objc.GetClass("NSDictionary")
	otherVal := objc.Send[objc.ID](objc.ID(clsNumber), objc.RegisterName("numberWithBool:"), false)
	otherKey := nsStringUTF8("NSAutoFillHeuristicsEnabled")
	otherDict := objc.Send[objc.ID](objc.ID(clsDict), objc.RegisterName("dictionaryWithObject:forKey:"), otherVal, otherKey)
	objc.Send[struct{}](defaults, objc.RegisterName("registerDefaults:"), otherDict)

	DisableDefaultFontSmoothing()
	if gotAfter := objc.Send[int](defaults, objc.RegisterName("integerForKey:"), nsKey); gotAfter != 0 {
		t.Fatalf("AppleFontSmoothing after second registerDefaults: = %d, want 0", gotAfter)
	}
}
