package motion

import (
	"context"
	"testing"
)

func TestKitWriteOnKeepsCachedPathUntrimmed(t *testing.T) {
	const src = `
import { defineMotion, scene, Box, Vector, at } from "vv:motion"
import { WriteOn } from "vv:motion/kit"
const d = "M -100 0 L 100 0"
export default defineMotion({width:320,height:180,background:"#000000",scenes:[
  scene("ink",{duration:2},() => (
    <Box w={320} h={180}>
      <WriteOn d={d} y={-40} width={10} stroke="#FFFFFF" progress={()=>at(0,1)}/>
      <Vector pos="absolute" d={d} stroke="#FFFFFF" width={10} trim={[0.5,1]}/>
      <Vector pos="absolute" d={d} y={40} stroke="#FFFFFF" width={10}/>
    </Box>
  ))
]})`
	p, err := CompileProjectSource(context.Background(), "", "project.tsx", src)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, ts := range []float64{0, 0.5, 1, 0.5} {
		img, err := p.RenderStill(ts, 320, 180)
		if err != nil {
			t.Fatal(err)
		}
		for _, point := range []struct {
			x, y int
			ink  bool
		}{
			{110, 50, ts > 0.25}, {210, 50, ts > 0.75},
			{110, 90, false}, {210, 90, true},
			{110, 130, true}, {210, 130, true},
		} {
			if (img.RGBAAt(point.x, point.y).R > 128) != point.ink {
				t.Errorf("at %gs (%d,%d) expected ink=%v", ts, point.x, point.y, point.ink)
			}
		}
	}
}
