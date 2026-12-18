package motion

import (
	"bytes"
	"context"
	"image"
	"strconv"
	"testing"

	"github.com/egoist/mygo/plugins/render"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func TestCachedLayerAlternatingSizes(t *testing.T) {
	p := &Project{}
	defer p.Close()
	cmds := []DrawCmd{{
		Op: "cachedLayer", LayerKey: "outer", SW: 32, SH: 24,
		Children: []DrawCmd{{
			Op: "cachedLayer", LayerKey: "inner", SW: 12, SH: 8, DX: 4, DY: 6,
			Children: []DrawCmd{{
				Op:    "fill",
				Path:  &PathSpec{Box: &[4]float64{0, 0, 12, 8}},
				Paint: &PaintSpec{Kind: "color", Color: "#ff0000"},
			}},
		}},
	}}
	p.captureCmdListLayerDefs(cmds)
	draw := func(scale int) *image.RGBA {
		t.Helper()
		img, err := render.Still(render.Composition{
			Width: 32 * scale, Height: 24 * scale, FPS: 60, Frames: 1,
			View: func(render.Frame) {
				ui.Box().Style(style.Width(style.Fill), style.Height(style.Fill)).Draw(func(painter *ui.Painter, _ ui.Rect) {
					p.execDrawCmdList(painter, cmds, float32(scale), 1, ui.Identity)
				})
			},
		}, 0, render.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if c := img.RGBAAt(14*scale, 12*scale); c.R < 250 || c.G > 5 || c.B > 5 {
			t.Fatalf("nested layer at %dx = %v, want red", scale, c)
		}
		return img
	}

	key := layerCanvasKey{id: "outer", w: 32, h: 24}
	first := draw(1)
	one := p.cachedLayerCanvas(key)
	draw(2)
	two := p.cachedLayerCanvas(layerCanvasKey{id: "outer", w: 64, h: 48})
	if one == nil || two == nil || one == two {
		t.Fatal("expected separate canvases for 1x and 2x")
	}
	if again := draw(1); p.cachedLayerCanvas(key) != one || !bytes.Equal(first.Pix, again.Pix) {
		t.Fatal("returning to 1x did not reuse the identical canvas and pixels")
	}
	for i := range maxLayerCanvases {
		p.retainLayerCanvas(layerCanvasKey{id: strconv.Itoa(i), w: 2, h: 2}, ui.NewCanvas(2, 2))
	}
	if p.cachedLayerCanvas(key) != nil || p.layerCanvases.Len() != 48 {
		t.Fatal("old canvas survived the entry limit")
	}
	rebuilt := draw(1)
	if cv := p.cachedLayerCanvas(key); cv == nil || cv == one || !bytes.Equal(first.Pix, rebuilt.Pix) {
		t.Fatal("evicted layers did not rebuild with the same pixels")
	}
}

func TestCachedLayerPixelBudgetAndClose(t *testing.T) {
	p := &Project{}
	// Canvas pixels are allocated by the renderer. These undrawn canvases
	// exercise the real 4K weights without allocating their textures.
	key := func(i int) layerCanvasKey {
		return layerCanvasKey{id: strconv.Itoa(i), w: 3840, h: 2160}
	}
	for i := range 8 {
		p.retainLayerCanvas(key(i), ui.NewCanvas(3840, 2160))
	}
	if p.cachedLayerCanvas(key(0)) == nil {
		t.Fatal("eight UHD layers should fit the pixel budget")
	}
	p.retainLayerCanvas(key(8), ui.NewCanvas(3840, 2160))
	if p.cachedLayerCanvas(key(0)) == nil || p.cachedLayerCanvas(key(1)) != nil || p.cachedLayerCanvas(key(8)) == nil {
		t.Fatal("pixel pressure did not evict the least recently used canvas")
	}
	if got := p.layerCanvases.ByteStats().CurrentBytes; got != 8*3840*2160*4 {
		t.Fatalf("cached surface bytes = %d", got)
	}

	p.Close()
	// A draw or frame evaluation that began before Close may finish later.
	p.retainLayerCanvas(key(9), ui.NewCanvas(3840, 2160))
	p.storeLayerDef("late", []DrawCmd{{Op: "fill"}})
	if p.layerCanvases != nil || p.layerDefs != nil {
		t.Fatal("late publication repopulated a closed project")
	}
}

func TestSmallClippedLayer(t *testing.T) {
	const src = `import {Canvas, createLayer, defineMotion, scene, svgPath} from "vv:motion";
const tile = createLayer(64, 64, (d: any) => {
  for (const x of [0,32]) d.fill({toSpec: () => ({box:[x,0,32,64]})},"#ff0000");
});
export default defineMotion({width:128, height:64, fps:60, scenes:[
 scene("tile", {duration:2}, () => <Canvas w={128} h={64} draw={(d:any) => {
   d.group({clip:svgPath("M0 0L64 0L0 64Z")},()=>d.image(tile));
   d.image(tile, {x:64, y:0});
 }}/>),
]});`
	p, err := CompileProjectSource(context.Background(), t.TempDir(), "project.tsx", src)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for i := range 3 {
		img, err := p.RenderStill(float64(i)/60, 128, 64)
		if err != nil {
			t.Fatal(err)
		}
		if img.RGBAAt(12, 20).R < 250 || img.RGBAAt(50, 50).R > 50 || img.RGBAAt(110, 50).R < 250 {
			t.Errorf("bad clip or leaked clip at frame %d", i)
		}
		if (p.layerCanvases != nil) != (i > 0) {
			t.Errorf("unexpected cache state for frame %d", i)
		}
		frame, err := p.evalReactiveFrame(float64(i)/60, false)
		if err != nil || len(frame.Layers) == 0 {
			t.Fatalf("missing frame: %v", err)
		}
		root := frame.Layers[0].Root
		for len(root.Children) == 1 && len(root.DrawCmds) == 0 {
			root = root.Children[0]
		}
		cmds := root.DrawCmds
		if len(cmds) != 2 || cmds[1].Op != "group" {
			t.Fatalf("unclipped tile should stay inline, got %d commands in %s", len(cmds), root.Kind)
		}
	}
}
