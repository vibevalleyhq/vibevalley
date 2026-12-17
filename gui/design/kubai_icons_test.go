package design_test

import (
	"bytes"
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

func clonePix(img *image.RGBA) []byte {
	if img == nil {
		return nil
	}
	cp := make([]byte, len(img.Pix))
	copy(cp, img.Pix)
	return cp
}

func TestKubaiLineAndLayeredCatalogsRenderAllIcons(t *testing.T) {
	p := design.LightPalette
	lineNames := design.AllIconNames()
	if len(lineNames) != 147 {
		t.Fatalf("expected 147 Kubai Line icons, got %d", len(lineNames))
	}
	layeredNames := design.AllLayeredIconNames()
	if len(layeredNames) < 30 {
		t.Fatalf("expected >= 30 Kubai Layered icons, got %d", len(layeredNames))
	}
	for _, name := range layeredNames {
		if !design.HasLayeredIcon(name) {
			t.Fatalf("HasLayeredIcon(%q) = false", name)
		}
	}

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Column().Style(style.Padding(6), style.Gap(6)).Children(func() {
			myui.Row().Style(style.Wrap(true), style.Gap(4)).Children(func() {
				for _, name := range lineNames {
					design.Icon(name, 16, p.Ink)
				}
			})
			myui.Row().Style(style.Wrap(true), style.Gap(6)).Children(func() {
				for _, name := range layeredNames {
					design.LayeredIcon(name, 24, design.LayeredIconOptions{
						Color:    p.Accent,
						Variant:  design.LayeredColor,
						NoShadow: true,
					})
				}
			})
		})
	}, 640, 420)
	defer tt.Close()
	tt.Frame()
	if tt.Image() == nil {
		t.Fatal("expected non-nil rendered image for full Kubai catalog")
	}
	if len(tt.Untracked()) > 0 {
		t.Fatalf("unexpected untracked signal reads: %v", tt.Untracked())
	}
	if len(tt.StaticEffects()) > 0 {
		t.Fatalf("unexpected static effects: %v", tt.StaticEffects())
	}
}

func TestKubaiLineIconAnimatesOnHoverAndHonorsReduceMotion(t *testing.T) {
	design.ResetMotionOverride()
	p := design.LightPalette

	tt := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(12)).Children(func() {
			design.Icon("settings", 28, p.Ink)
		})
	}, 80, 80)
	defer tt.Close()

	tt.Frame()
	restPix := clonePix(tt.Image())

	// Hover directly over the 28x28 settings gear centered around (26, 26).
	tt.MoveTo(myui.Point{X: 26, Y: 26})
	tt.Advance(140 * time.Millisecond)
	midPix := clonePix(tt.Image())
	if bytes.Equal(restPix, midPix) {
		t.Fatal("expected settings Kubai Line icon to animate pixels during hover")
	}

	// Verify ReduceMotion suppresses hover animation frames.
	ttReduced := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(12)).Children(func() {
			design.Icon("settings", 28, p.Ink)
		})
	}, 80, 80)
	defer ttReduced.Close()
	ttReduced.SetReduceMotion(true)
	ttReduced.Frame()
	redRest := clonePix(ttReduced.Image())
	ttReduced.MoveTo(myui.Point{X: 26, Y: 26})
	ttReduced.Advance(140 * time.Millisecond)
	redMid := clonePix(ttReduced.Image())
	if !bytes.Equal(redRest, redMid) {
		t.Fatal("expected ReduceMotion=true to keep Kubai Line icon still on hover")
	}
}

func TestHoverGroupDrivesParentButtonAndLayeredIconMotion(t *testing.T) {
	design.ResetMotionOverride()
	p := design.LightPalette

	// 1. Hovering the label side of a Button must trigger its leading Kubai Line icon.
	ttBtn := myui.NewTester(func() {
		design.ApplyTheme(p)
		myui.Row().Style(style.Padding(8)).Children(func() {
			design.Button("Settings", design.ButtonOptions{
				Tone:        design.ButtonSecondary,
				LeadingIcon: "settings",
			}, p).Label("hover-btn")
		})
	}, 200, 56)
	defer ttBtn.Close()
	ttBtn.Frame()
	b, ok := ttBtn.Find("hover-btn")
	if !ok {
		t.Fatal("missing hover-btn")
	}
	// Hover the right side of the button (over text, away from the leading icon).
	ttBtn.MoveTo(myui.Point{X: b.X + b.W - 10, Y: b.Y + b.H*0.5})
	ttBtn.Frame()
	hoverStart := clonePix(ttBtn.Image())
	ttBtn.Advance(140 * time.Millisecond)
	hoverMid := clonePix(ttBtn.Image())
	if bytes.Equal(hoverStart, hoverMid) {
		t.Fatal("expected HoverGroup on Button to animate leading Kubai icon while hovering button text")
	}

	// 2. Hovering a HoverGroup container with a Layered 3D folder icon must animate it.
	ttLayered := myui.NewTester(func() {
		design.ApplyTheme(p)
		hg := design.NewHoverGroup()
		hg.Attach(myui.Row().Label("layered-card").Style(
			style.Padding(12), style.Gap(10), style.Align(style.Center),
		)).Children(func() {
			hg.LayeredIcon("folder", 32, design.LayeredIconOptions{
				Color:   p.Accent,
				Variant: design.LayeredColor,
			})
			myui.Text("Projects").Style(style.FontSize(13), style.TextColor(p.Ink))
		})
	}, 220, 72)
	defer ttLayered.Close()
	ttLayered.Frame()
	cb, ok := ttLayered.Find("layered-card")
	if !ok {
		t.Fatal("missing layered-card")
	}
	ttLayered.MoveTo(myui.Point{X: cb.X + cb.W - 12, Y: cb.Y + cb.H*0.5})
	ttLayered.Frame()
	layStart := clonePix(ttLayered.Image())
	ttLayered.Advance(220 * time.Millisecond)
	layMid := clonePix(ttLayered.Image())
	if bytes.Equal(layStart, layMid) {
		t.Fatal("expected HoverGroup container hover to animate Layered 3D Kubai icon")
	}
}
