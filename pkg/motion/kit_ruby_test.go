package motion

import (
	"bytes"
	"context"
	"image"
	"testing"
)

func TestKitRuby(t *testing.T) {
	const src = `
import { defineMotion, scene, Box } from "vv:motion";
import { Ruby } from "vv:motion/kit";

export default defineMotion({
  width: 640, height: 320, fps: 30, background: "#141414",
  scenes: [scene("gems", {duration: 3}, () => (
    <Box w={640} h={320}>
      <Ruby size={260} x={-160} sides={6} speed={0} />
      <Ruby size={260} x={160} sides={10} color="#1864FF" speed={36} />
    </Box>
  ))]
});`
	p, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	frame := func(seconds float64) *image.RGBA {
		t.Helper()
		im, err := p.RenderStill(seconds, 640, 320)
		if err != nil {
			t.Fatal(err)
		}
		return im
	}
	first := frame(0)
	moved := frame(0.5)
	red, blue, changed := 0, 0, 0
	for y := range 320 {
		for x := range 320 {
			a, b := first.RGBAAt(x, y), first.RGBAAt(x+320, y)
			if a.R > a.B && a.R-a.B > 32 {
				red++
			}
			if b.B > b.R && b.B-b.R > 32 {
				blue++
			}
			if a != moved.RGBAAt(x, y) {
				t.Fatal("speed=0 must freeze the cut")
			}
			if b != moved.RGBAAt(x+320, y) {
				changed++
			}
		}
	}
	if red < 10000 || blue < 10000 || changed < 8000 {
		t.Fatalf("insufficient facet coverage: red=%d blue=%d changed=%d", red, blue, changed)
	}
	if !bytes.Equal(first.Pix, frame(0).Pix) {
		t.Fatal("seeking back changed the first frame")
	}
}
