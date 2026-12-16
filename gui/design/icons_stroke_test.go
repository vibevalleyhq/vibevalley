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

func TestMoreIconUsesCrispFilledDotsWithoutStrokeBloat(t *testing.T) {
	compiled, err := CompileIcon("more")
	if err != nil || compiled == nil {
		t.Fatalf("CompileIcon(more) = (%v, %v), want non-nil", compiled, err)
	}
	if len(compiled.Shapes) != 3 {
		t.Fatalf("len(more.Shapes) = %d, want 3 dots", len(compiled.Shapes))
	}
	for i, sh := range compiled.Shapes {
		if !sh.Fill || sh.Stroke != 0 {
			t.Fatalf("more dot %d: Fill=%v Stroke=%v, want solid filled dot (Fill=true, Stroke=0)", i, sh.Fill, sh.Stroke)
		}
	}
}
