package dolly

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"strings"
	"testing"
	"time"

	mygostyle "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestAll30EasingsAndTrackTimeline(t *testing.T) {
	for raw := Easing(0); raw <= EasingSmooth; raw++ {
		v0 := Ease(raw, 0.0)
		v1 := Ease(raw, 1.0)
		if math.Abs(v0) > 1e-6 {
			t.Fatalf("easing %d at 0 = %f", raw, v0)
		}
		if math.Abs(v1-1.0) > 1e-6 {
			t.Fatalf("easing %d at 1 = %f", raw, v1)
		}
	}

	var tl TrackTimeline
	tl.Record(TrackKeyMeta{Time: 1.0, Kind: TrackKeyTween, Duration: 1.0, Easing: EasingInOutCubic})
	tl.Record(TrackKeyMeta{Time: 0.0, Kind: TrackKeySet})
	qBefore := tl.EvalAt(0.5)
	if qBefore.KeyIndex != 0 || qBefore.Mode != EvalCurrent {
		t.Fatalf("unexpected eval at 0.5: %+v", qBefore)
	}
	qMid := tl.EvalAt(1.5)
	if qMid.KeyIndex != 1 || qMid.Mode != EvalBlend || math.Abs(qMid.Weight-0.5) > 1e-6 {
		t.Fatalf("unexpected eval at 1.5: %+v", qMid)
	}
	qAfter := tl.EvalSince(3.0, 2.5, false)
	if !qAfter.Skip {
		t.Fatalf("expected skip after settle time")
	}
}

func TestGojaScriptDeterministicAndDSLAndTimeout(t *testing.T) {
	ctx := context.Background()
	script := `
		function scene(t) {
			const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
			return {
				width: 320,
				height: 180,
				duration: 2.0,
				background: "#faf9f5",
				root: {
					kind: "node",
					children: [
						{ kind: "rect", id: "card", x: 20 + p * 100, y: 40, width: 120, height: 80, radius: 12, fill: "#c96442", label: "Hello" }
					]
				}
			};
		}
	`
	a, err := EvaluateScript(ctx, script, 1.0, false, DefaultRuntimeLimits())
	if err != nil {
		t.Fatalf("EvaluateScript a: %v", err)
	}
	b, err := EvaluateScript(ctx, script, 1.0, false, DefaultRuntimeLimits())
	if err != nil {
		t.Fatalf("EvaluateScript b: %v", err)
	}
	if a.SHA256 != b.SHA256 {
		t.Fatalf("non-deterministic poster hash: %s != %s", a.SHA256, b.SHA256)
	}
	if a.NodeCount != 2 || !strings.Contains(a.SVG, `data-dolly-id="card"`) {
		t.Fatalf("unexpected eval output: nodes=%d svg=%s", a.NodeCount, a.SVG)
	}

	// Declarative DSL with Layout + spring
	dsl := `
		scene(({ Layout, Rect, Circle, useTime, spring }) => {
			const x = spring({ from: 0, to: 40, mass: 1, stiffness: 180, damping: 18 }, useTime());
			return Layout({
				direction: "row",
				gap: 12,
				padding: 16,
				children: [
					Rect({ id: "r1", x, width: 80, height: 48, radius: 8, fill: "var(--vv-accent)" }),
					Circle({ id: "c1", radius: 20, fill: "#336699" })
				]
			});
		});
	`
	evDSL, err := EvaluateScript(ctx, dsl, 0.4, false, DefaultRuntimeLimits())
	if err != nil {
		t.Fatalf("EvaluateScript DSL: %v", err)
	}
	if !strings.Contains(evDSL.SVG, `data-dolly-id="r1"`) || !strings.Contains(evDSL.SVG, `data-dolly-id="c1"`) {
		t.Fatalf("missing DSL nodes in SVG: %s", evDSL.SVG)
	}

	// Render PNG + direct mygo/ui Painter GPU/CPU smoke test
	pngBytes, err := RenderPosterPNG(evDSL.Spec, 0.4, false)
	if err != nil {
		t.Fatalf("RenderPosterPNG: %v", err)
	}
	if _, err := png.Decode(bytes.NewReader(pngBytes)); err != nil {
		t.Fatalf("png.Decode: %v", err)
	}

	tester := ui.NewTester(func() {
		ui.Box().Style(mygostyle.Width(320), mygostyle.Height(180)).Draw(func(p *ui.Painter, r ui.Rect) {
			PaintFrame(p, r, evDSL.Spec, 0.4, false)
		})
	}, 320, 180)
	tester.Frame()
	if tester.Image() == nil {
		t.Fatalf("expected non-nil tester image")
	}

	// Infinite loop must be preemptively interrupted by goja sandbox timeout.
	_, err = EvaluateScript(ctx, `function scene() { while (true) {} }`, 0, false, DollyRuntimeLimits{Timeout: 80 * time.Millisecond})
	if err == nil {
		t.Fatalf("expected timeout error on infinite loop")
	}

	// Forbidden Metal/3D construct rejection.
	if _, err := EvaluateScript(ctx, `const x = new Camera3D();`, 0, false, DefaultRuntimeLimits()); err == nil {
		t.Fatalf("expected unsupported 3D token error")
	}
}
