package motion

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/MoeForge/moejs"
)

func TestReactiveFrameDecode(t *testing.T) {
	script, err := moejs.CompileScript("frame.js", `
function __vvEvalFrame(t, wantOutline) {
  if (t < 0) return { layers: "invalid" };
  const root = {
    kind: "canvas", id: "demo", opacity: 0.5, fill: undefined,
    text: t > 1 ? {toJSON() { return "钩子"; }} : "画面",
    mask: {kind: "box", radii: [1, 2, 3, 4]},
    children: [{kind: "vector", points: [[1, -2.5], [3, 4]]}],
    effects: [{kind: "shader", uniforms: {uTime: t, tint: [0, 0.5, 1]}}],
    drawCmds: [
      {op: "group", children: [{op: "image", imgSrc: "test.png", smooth: false}]},
      {op: "scene3d", scene3d: {textures: [{kind: "layer", cmds: [{op: "fill"}]}]}}
    ]
  };
  const outline = wantOutline ? [{id: root.id, kind: root.kind, depth: 1}] : undefined;
  return {tSecs: t, width: 1920, height: 1080, layers: [{sceneId: "one", localT: t, root}], outline};
}`)
	if err != nil {
		t.Fatal(err)
	}
	rt := moejs.NewRuntime(moejs.Options{})
	if _, err := rt.RunScript(script); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		time    float64
		outline int
	}{
		{0.25, 1},
		{1.25, 0},
	} {
		ts, withOutline := tc.time, tc.outline > 0
		got, err := evalReactiveFrameOnRuntime(context.Background(), rt, ts, withOutline)
		if err != nil {
			t.Fatal(err)
		}
		if got.TSecs != ts || len(got.Outline) != tc.outline {
			t.Fatalf("unexpected frame at %.2fs: time %g, outline %v", ts, got.TSecs, got.Outline)
		}
		value, err := callReactiveFrame(rt, ts, withOutline)
		if err != nil {
			t.Fatal(err)
		}
		data, err := rt.AppendJSON(nil, value)
		if err != nil {
			t.Fatal(err)
		}
		var want ReactiveFrame
		if err := json.Unmarshal(data, &want); err != nil {
			t.Fatal(err)
		}
		applyReactiveNodeDefaults(want.Layers[0].Root)
		if !reflect.DeepEqual(got, &want) {
			t.Fatalf("decoded frame at %.2fs differs from JSON snapshot %s", ts, data)
		}
	}
	frame, err := evalReactiveFrameOnRuntime(context.Background(), rt, -1, false)
	if frame != nil || err == nil || !strings.Contains(err.Error(), "decode reactive frame") {
		t.Fatalf("invalid layers: got frame %v, error %v", frame, err)
	}
}
