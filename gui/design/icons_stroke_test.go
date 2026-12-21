package design

import "testing"

func TestEffectiveIconStrokeCompensation(t *testing.T) {
	// At 10px icon size (scale = 10/24), base stroke 1.5 would render at 0.625px without compensation.
	// Compensation must lift effective screen stroke to at least minIconScreenStroke (1.25px).
	for _, size := range []IconSize{IconSize2XS, IconSizeXS, IconSizeSM, IconSizeMD} {
		scale := size / IconViewBox
		got := effectiveIconStroke(1.5, scale, minIconScreenStroke)
		screenStroke := got * scale
		if screenStroke < minIconScreenStroke-1e-4 {
			t.Fatalf("size=%v: effective screen stroke = %.3f, want >= %.2f", size, screenStroke, minIconScreenStroke)
		}
	}
	// At 24px (scale = 1.0), base stroke 1.5 is already >= 1.25px so it stays unchanged.
	if got := effectiveIconStroke(1.5, 1.0, minIconScreenStroke); got != 1.5 {
		t.Fatalf("24px stroke = %v, want 1.5", got)
	}
}

func TestOpticalLineStrokeScalesCrisplyAcrossSizes(t *testing.T) {
	w12 := opticalLineStroke(IconSizeXS)
	w16 := opticalLineStroke(IconSizeMD)
	w24 := opticalLineStroke(IconSizeXL)
	if !(w12 > w16 && w16 > w24) {
		t.Fatalf("expected monotonically thinner optical stroke as size grows: 12px=%.2f 16px=%.2f 24px=%.2f", w12, w16, w24)
	}
	if _, ic := resolveLineIcon("more"); ic == nil {
		t.Fatalf("expected Kubai Line icon for 'more'")
	}
}
