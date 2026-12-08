//go:build darwin

package platform

import (
	"testing"

	"github.com/ebitengine/purego/objc"
)

func TestDisableDefaultFontSmoothingRegistersNSUserDefaults(t *testing.T) {
	DisableDefaultFontSmoothing()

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
		t.Fatal("AppleFontSmoothing not registered in NSUserDefaults after DisableDefaultFontSmoothing()")
	}
	got := objc.Send[int](defaults, objc.RegisterName("integerForKey:"), nsKey)
	if got != 0 {
		t.Fatalf("NSUserDefaults integerForKey(AppleFontSmoothing) = %d, want 0", got)
	}
}
