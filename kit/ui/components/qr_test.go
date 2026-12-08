package components_test

import (
	"testing"

	"vibevalley.dev/vibevalley/kit/ui/components"
)

func TestEncodeQRBitmap(t *testing.T) {
	bmp, err := components.EncodeQRBitmap("https://liteapp.weixin.qq.com/q/test-token", 2, 6)
	if err != nil {
		t.Fatalf("EncodeQRBitmap failed: %v", err)
	}
	if bmp == nil {
		t.Fatalf("expected non-nil QR bitmap")
	}
	if _, err := components.EncodeQRBitmap("", 2, 6); err == nil {
		t.Fatalf("expected error on empty QR text")
	}
}
