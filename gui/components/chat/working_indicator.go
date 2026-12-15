package chat

import (
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// thinkingPoems is a curated set of brief, contemplative Tang/Song poetic lines
// shown quietly beside the live elapsed timer while the agent is thinking.
var thinkingPoems = [...]string{
	"问渠那得清如许，为有源头活水来",
	"山重水复疑无路，柳暗花明又一村",
	"不畏浮云遮望眼，自缘身在最高层",
	"纸上得来终觉浅，绝知此事要躬行",
	"行到水穷处，坐看云起时",
	"博观而约取，厚积而薄发",
	"操千曲而后晓声，观千剑而后识器",
	"欲穷千里目，更上一层楼",
	"千淘万漉虽辛苦，吹尽狂沙始到金",
	"长风破浪会有时，直挂云帆济沧海",
	"横看成岭侧成峰，远近高低各不同",
	"竹杖芒鞋轻胜马，一蓑烟雨任平生",
	"旧书不厌百回读，熟读深思子自知",
	"看似寻常最奇崛，成如容易却艰辛",
	"沉舟侧畔千帆过，病树前头万木春",
	"莫听穿林打叶声，何妨吟啸且徐行",
	"会当凌绝顶，一览众山小",
	"大鹏一日同风起，扶摇直上九万里",
	"删繁就简三秋树，领异标新二月花",
	"半亩方塘一鉴开，天光云影共徘徊",
	"云淡风轻近午天，傍花随柳过前川",
	"众里寻他千百度，蓦然回首，那人却在灯火阑珊处",
}

const thinkingPoemRotateSecs = 12

// ThinkingPoemFor picks a deterministic Tang/Song line for a thinking turn,
// rotating gently every 12 seconds on longer runs.
func ThinkingPoemFor(seedMs, elapsedSec int64) string {
	n := int64(len(thinkingPoems))
	if n == 0 {
		return ""
	}
	base := seedMs / 1000
	if base < 0 {
		base = -base
	}
	step := max(int64(0), elapsedSec) / thinkingPoemRotateSecs
	idx := (base + step) % n
	return thinkingPoems[idx]
}

// WorkingIndicator renders the active thinking line at the bottom of the feed:
// GPU sparkle sprite + rotating Tang/Song poetic line + live elapsed seconds (`Ns`).
func WorkingIndicator(p design.Palette, startedAtMs int64) {
	if startedAtMs <= 0 {
		startedAtMs = time.Now().UnixMilli()
	}

	myui.Row().
		Label("chat-working-indicator").
		Style(
			style.Width(style.Percent(100)),
			style.Align(style.Center),
			style.Gap(7),
			style.Padding(5, 6, 5, 4),
		).
		Children(func() {
			agentThinkingGlyph(ThinkingStars, true, p)
			myui.Box().
				Label("chat-working-live-meta").
				Style(style.Grow(1), style.MinWidth(80), style.Height(18), style.Overflow(style.Clip)).
				Draw(func(pt *myui.Painter, r myui.Rect) {
					elapsedMs := max(int64(0), time.Now().UnixMilli()-startedAtMs)
					elapsedSec := elapsedMs / 1000
					clockStr := FormatDuration(elapsedMs)
					poem := ThinkingPoemFor(startedAtMs, elapsedSec)

					clockStyle := style.Of(append(design.TextAttrs(design.RoleCode, p), style.FontSize(11), style.FontFeatures("tnum"))...)
					clockLayout := pt.ShapeText(clockStr, clockStyle, 0)
					clockW := float32(0)
					if clockStr != "" {
						clockW = clockLayout.Width + 10
					}

					clockX := r.X
					if poem != "" {
						poemStyle := style.Of(append(design.TextAttrs(design.RoleCaption, p), style.FontSize(12))...)
						poemLayout := pt.ShapeText(poem, poemStyle, 0)
						py := r.Y + (r.H-poemLayout.Height)*0.5
						maxPoemW := r.W - clockW
						if maxPoemW > 20 {
							drawW := min(poemLayout.Width, maxPoemW)
							pt.Clip(myui.Rect{X: r.X, Y: r.Y, W: drawW, H: r.H}, 0, func() {
								pt.Text(poemLayout, r.X, py, p.Muted)
							})
							clockX = r.X + drawW + 8
						}
					}
					if clockStr != "" {
						cy := r.Y + (r.H-clockLayout.Height)*0.5
						pt.Text(clockLayout, clockX, cy, p.Faint)
					}

					if !design.MotionDisabled() {
						pt.RepaintAfter(time.Second)
					}
				})
		})
}
