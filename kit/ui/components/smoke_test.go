package components_test

import (
	"testing"
	"unicode/utf16"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

type smokeIMEClient struct {
	text      string
	selStart  int
	selEnd    int
	markStart int
	markEnd   int
	hasMark   bool
	shaped    components.ShapedEntry
	cache     *components.LayoutCache
	font      components.TextFont
	rev       uint64
}

func newSmokeIMEClient() *smokeIMEClient {
	c := &smokeIMEClient{
		cache: components.NewLayoutCache(32, 1024*1024),
		font:  components.TextFont{Size: 14},
	}
	c.relayout()
	return c
}

func (c *smokeIMEClient) relayout() {
	c.rev++
	c.shaped = c.cache.ShapeText("smoke", c.rev, c.text, c.font, 320, 1)
}

func (c *smokeIMEClient) utf16Len() int {
	return len(utf16.Encode([]rune(c.text)))
}

func (c *smokeIMEClient) clampRange(r myui.TextInputRange) myui.TextInputRange {
	n := c.utf16Len()
	s := max(0, min(r.Start, n))
	e := max(s, min(r.End, n))
	return myui.TextInputRange{Start: s, End: e}
}

func (c *smokeIMEClient) TextForRange(r myui.TextInputRange) (string, myui.TextInputRange) {
	clamped := c.clampRange(r)
	u16 := utf16.Encode([]rune(c.text))
	return string(utf16.Decode(u16[clamped.Start:clamped.End])), clamped
}

func (c *smokeIMEClient) Selection() myui.TextInputSelection {
	return myui.TextInputSelection{
		Range: myui.TextInputRange{Start: c.selStart, End: c.selEnd},
	}
}

func (c *smokeIMEClient) MarkedRange() (myui.TextInputRange, bool) {
	if !c.hasMark {
		return myui.TextInputRange{}, false
	}
	return myui.TextInputRange{Start: c.markStart, End: c.markEnd}, true
}

func (c *smokeIMEClient) replaceRange(r *myui.TextInputRange, s string) (start, end int) {
	u16 := utf16.Encode([]rune(c.text))
	var target myui.TextInputRange
	if r != nil {
		target = c.clampRange(*r)
	} else if c.hasMark {
		target = c.clampRange(myui.TextInputRange{Start: c.markStart, End: c.markEnd})
	} else {
		target = c.clampRange(myui.TextInputRange{Start: c.selStart, End: c.selEnd})
	}
	ins := utf16.Encode([]rune(s))
	next := make([]uint16, 0, len(u16)-(target.End-target.Start)+len(ins))
	next = append(next, u16[:target.Start]...)
	next = append(next, ins...)
	next = append(next, u16[target.End:]...)
	c.text = string(utf16.Decode(next))
	c.relayout()
	return target.Start, target.Start + len(ins)
}

func (c *smokeIMEClient) ReplaceText(r *myui.TextInputRange, s string) {
	_, end := c.replaceRange(r, s)
	c.hasMark = false
	c.markStart, c.markEnd = 0, 0
	c.selStart, c.selEnd = end, end
}

func (c *smokeIMEClient) SetMarkedText(r *myui.TextInputRange, s string, sel myui.TextInputRange) {
	start, end := c.replaceRange(r, s)
	if s == "" {
		c.hasMark = false
		c.markStart, c.markEnd = 0, 0
		c.selStart, c.selEnd = start, start
		return
	}
	c.hasMark = true
	c.markStart, c.markEnd = start, end
	c.selStart = min(end, start+max(0, sel.Start))
	c.selEnd = min(end, start+max(0, sel.End))
}

func (c *smokeIMEClient) UnmarkText() {
	c.hasMark = false
	c.markStart, c.markEnd = 0, 0
}

func (c *smokeIMEClient) BoundsForRange(r myui.TextInputRange) (myui.Rect, myui.TextInputRange, bool) {
	clamped := c.clampRange(r)
	return c.shaped.Caret(clamped.Start), clamped, true
}

func (c *smokeIMEClient) IndexForPoint(pt myui.Point) (int, bool) {
	return c.shaped.IndexAt(pt), true
}

const smokeShaderSrc = `package main

var Time float

func Fragment(dst vec4, pos vec2) vec4 {
	sz := rectSize()
	u := clamp(pos.x / max(sz.x, 1.0), 0.0, 1.0)
	v := clamp(pos.y / max(sz.y, 1.0), 0.0, 1.0)
	base := image0Sample(pos)
	tint := vec4(u, v, 0.5+0.5*sin(Time), 1.0)
	return mix(tint, base, base.a)
}
`

func TestMyGoUISmokeIME_Canvas_Shader_RetainedText(t *testing.T) {
	compiled, err := shader.Compile(smokeShaderSrc)
	if err != nil {
		t.Fatalf("shader.Compile failed: %v", err)
	}
	uTime := compiled.Uniform("Time")
	vals := compiled.NewValues().Float(uTime, 1.25)

	iconPath, err := myui.ParsePath("M4 12 L10 18 L20 6")
	if err != nil {
		t.Fatalf("ui.ParsePath failed: %v", err)
	}

	canvas := myui.NewCanvas(64, 64)
	ime := newSmokeIMEClient()
	inputText := myui.NewSignal("hello")

	view := func() {
		myui.Column().Style(style.Padding(12), style.Gap(8), style.Width(400), style.Height(300)).Children(func() {
			myui.TextInput(inputText).Label("query")

			myui.Box().
				Label("custom-ime").
				Focusable().
				Style(style.Width(320), style.Height(60)).
				TextInputClient(ime).
				Draw(func(p *myui.Painter, r myui.Rect) {
					p.Fill(r, style.Hex("#18181b"), 6)
					ime.shaped.Draw(p, r.X+8, r.Y+8, style.RGB(240, 240, 245))
				})

			myui.Box().
				Label("gpu-stage").
				Style(style.Width(128), style.Height(64)).
				Draw(func(p *myui.Painter, r myui.Rect) {
					canvas.Draw(p, func(cp *myui.Painter) {
						cp.Fill(myui.Rect{W: 64, H: 64}, style.RGBA(40, 120, 200, 0.8), 8)
						cp.StrokePath(iconPath, 2, style.RGB(255, 255, 255))
					})
					compiled.Draw(p, r, shader.Options{
						Values: vals,
						Images: [4]*myui.Bitmap{canvas.Bitmap()},
						Radius: 8,
					})
				})
		})
	}

	tester := myui.NewTester(view, 400, 300)
	tester.Frame()

	if err := tester.Click("custom-ime"); err != nil {
		t.Fatalf("click custom-ime: %v", err)
	}
	tester.Compose("nihao", 5)
	if !ime.hasMark || ime.text != "nihao" {
		t.Fatalf("expected marked text 'nihao', got mark=%v text=%q", ime.hasMark, ime.text)
	}
	tester.Type("你好世界")
	if ime.hasMark || ime.text != "你好世界" {
		t.Fatalf("expected committed CJK text '你好世界', got mark=%v text=%q", ime.hasMark, ime.text)
	}

	if ime.shaped.Width <= 0 || ime.shaped.Height <= 0 {
		t.Fatalf("expected positive retained text layout size, got (%v, %v)", ime.shaped.Width, ime.shaped.Height)
	}

	img := tester.Image()
	if img == nil || img.Bounds().Dx() != 400 || img.Bounds().Dy() != 300 {
		t.Fatalf("unexpected rendered tester image: %v", img)
	}
}
