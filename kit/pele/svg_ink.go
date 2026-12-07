package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
)

const (
	darkColorNames  = "black blue blueviolet brown crimson darkblue darkcyan darkgreen darkmagenta darkolivegreen darkorchid darkred darkslateblue darkslategray darkviolet dimgray firebrick forestgreen green indigo maroon mediumblue mediumslateblue mediumvioletred midnightblue navy olive purple rebeccapurple royalblue saddlebrown seagreen sienna slateblue steelblue teal"
	lightColorNames = "aliceblue antiquewhite aqua aquamarine azure beige bisque blanchedalmond burlywood cadetblue chartreuse chocolate coral cornflowerblue cornsilk cyan darkgoldenrod darkgray darkkhaki darkorange darksalmon darkseagreen darkturquoise deeppink deepskyblue dodgerblue floralwhite fuchsia gainsboro ghostwhite gold goldenrod gray greenyellow honeydew hotpink indianred ivory khaki lavender lavenderblush lawngreen lemonchiffon lightblue lightcoral lightcyan lightgoldenrodyellow lightgray lightgreen lightpink lightsalmon lightseagreen lightskyblue lightslategray lightsteelblue lightyellow lime limegreen linen magenta mediumaquamarine mediumorchid mediumpurple mediumseagreen mediumspringgreen mediumturquoise mintcream mistyrose moccasin navajowhite oldlace olivedrab orange orangered orchid palegoldenrod palegreen paleturquoise palevioletred papayawhip peachpuff peru pink plum powderblue red rosybrown salmon sandybrown seashell silver skyblue slategray snow springgreen tan thistle tomato turquoise violet wheat white whitesmoke yellow yellowgreen"
)

var (
	colorSetsOnce sync.Once
	darkSetMap    map[string]struct{}
	lightSetMap   map[string]struct{}
)

func initColorSets() {
	colorSetsOnce.Do(func() {
		darkSetMap = make(map[string]struct{}, 48)
		for _, n := range strings.Split(darkColorNames, " ") {
			darkSetMap[n] = struct{}{}
		}
		lightSetMap = make(map[string]struct{}, 110)
		for _, n := range strings.Split(lightColorNames, " ") {
			lightSetMap[n] = struct{}{}
		}
	})
}

type InkTone uint8

const (
	InkNone InkTone = iota
	InkOnLight
	InkOnDark
)

func (t InkTone) Paint(theme *SvgTheme) string {
	switch t {
	case InkOnLight:
		return theme.OnLight()
	case InkOnDark:
		return theme.OnDark()
	default:
		return ""
	}
}

func linearizeChannel(c float64) float64 {
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func srgbLuminance(r, g, b float64) float64 {
	return 0.2126*linearizeChannel(r) + 0.7152*linearizeChannel(g) + 0.0722*linearizeChannel(b)
}

func evenLuminance() float64 {
	fg := 31.0 / 255.0
	return math.Sqrt(1.05*(srgbLuminance(fg, fg, fg)+0.05)) - 0.05
}

func clamp01(n float64) float64 {
	if n < 0 {
		return 0
	}
	if n > 1 {
		return 1
	}
	return n
}

func parseCSSNumber(raw string) (float64, string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, "", false
	}
	i := 0
	if s[0] == '+' || s[0] == '-' {
		i++
	}
	hasInt := false
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		hasInt = true
		i++
	}
	hasFrac := false
	if i < len(s) && s[i] == '.' {
		i++
		fracStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			hasFrac = true
			i++
		}
		if i == fracStart {
			return 0, "", false
		}
	}
	if !hasInt && !hasFrac {
		return 0, "", false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		expStart := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		if i == expStart {
			return 0, "", false
		}
	}
	numVal, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		return 0, "", false
	}
	unit := s[i:]
	if unit != "" && unit != "%" &&
		!strings.EqualFold(unit, "deg") &&
		!strings.EqualFold(unit, "grad") &&
		!strings.EqualFold(unit, "rad") &&
		!strings.EqualFold(unit, "turn") {
		return 0, "", false
	}
	return numVal, unit, true
}

func cssAmount(raw string, full float64) float64 {
	n, unit, ok := parseCSSNumber(raw)
	if !ok || (unit != "" && unit != "%") {
		return math.NaN()
	}
	if unit == "%" {
		return clamp01(n / 100.0)
	}
	return clamp01(n / full)
}

func cssHue(raw string) float64 {
	n, unit, ok := parseCSSNumber(raw)
	if !ok || unit == "%" {
		return math.NaN()
	}
	switch {
	case strings.EqualFold(unit, "turn"):
		return n * 360.0
	case strings.EqualFold(unit, "rad"):
		return (n * 180.0) / math.Pi
	case strings.EqualFold(unit, "grad"):
		return n * 0.9
	default:
		return n
	}
}

func parseCSSFuncArgs(body string, hsl bool) ([]string, bool) {
	legacy := strings.ContainsRune(body, ',')
	var main, alpha string
	hasAlpha := false
	if legacy {
		main = body
	} else {
		parts := strings.Split(body, "/")
		if len(parts) > 2 {
			return nil, false
		}
		main = parts[0]
		if len(parts) == 2 {
			alpha = parts[1]
			hasAlpha = true
		}
	}
	var list []string
	if legacy {
		for _, p := range strings.Split(strings.TrimSpace(main), ",") {
			list = append(list, strings.TrimSpace(p))
		}
		if len(list) < 3 || len(list) > 4 {
			return nil, false
		}
	} else {
		list = strings.Fields(main)
		if len(list) != 3 {
			return nil, false
		}
	}
	if hasAlpha {
		list = append(list, strings.TrimSpace(alpha))
	}
	if !legacy {
		for i := range list {
			if list[i] == "none" {
				list[i] = "0"
			}
		}
		return list, true
	}
	start := 0
	expected := 3
	if hsl {
		start = 1
		expected = 2
	}
	percent := 0
	for _, c := range list[start:3] {
		if strings.HasSuffix(c, "%") {
			percent++
		}
	}
	if percent == expected || (!hsl && percent == 0) {
		return list, true
	}
	return nil, false
}

func IsHexColor(value string) bool {
	digits, ok := strings.CutPrefix(value, "#")
	if !ok {
		return false
	}
	n := len(digits)
	if n != 3 && n != 4 && n != 6 && n != 8 {
		return false
	}
	for i := 0; i < n; i++ {
		if !IsHex(rune(digits[i])) {
			return false
		}
	}
	return true
}

// ParseHexRGB parses `#rgb` / `#rrggbb` into (r, g, b) bytes.
func ParseHexRGB(raw string) (uint8, uint8, uint8, bool) {
	value := strings.TrimSpace(raw)
	digits, ok := strings.CutPrefix(value, "#")
	if !ok {
		return 0, 0, 0, false
	}
	for i := 0; i < len(digits); i++ {
		if !IsHex(rune(digits[i])) {
			return 0, 0, 0, false
		}
	}
	switch len(digits) {
	case 3, 4:
		r, _ := strconv.ParseUint(digits[0:1], 16, 8)
		g, _ := strconv.ParseUint(digits[1:2], 16, 8)
		b, _ := strconv.ParseUint(digits[2:3], 16, 8)
		return uint8(r) * 17, uint8(g) * 17, uint8(b) * 17, true
	case 6, 8:
		r, _ := strconv.ParseUint(digits[0:2], 16, 8)
		g, _ := strconv.ParseUint(digits[2:4], 16, 8)
		b, _ := strconv.ParseUint(digits[4:6], 16, 8)
		return uint8(r), uint8(g), uint8(b), true
	default:
		return 0, 0, 0, false
	}
}

func PlainColor(raw string) bool {
	initColorSets()
	value := strings.ToLower(strings.TrimSpace(raw))
	name := strings.ReplaceAll(value, "grey", "gray")
	if IsHexColor(value) || value == "transparent" || value == "currentcolor" {
		return true
	}
	if _, ok := darkSetMap[name]; ok {
		return true
	}
	_, ok := lightSetMap[name]
	return ok
}

func colorLumAlpha(raw string) (float64, float64, bool) {
	initColorSets()
	value := strings.ToLower(strings.TrimSpace(raw))
	name := strings.ReplaceAll(value, "grey", "gray")
	if _, ok := darkSetMap[name]; ok {
		return 0.0, 1.0, true
	}
	if _, ok := lightSetMap[name]; ok {
		return 1.0, 1.0, true
	}
	if IsHexColor(value) {
		hex := value[1:]
		digits := hex
		if len(hex) < 6 {
			var b strings.Builder
			for i := 0; i < len(hex); i++ {
				b.WriteByte(hex[i])
				b.WriteByte(hex[i])
			}
			digits = b.String()
		}
		ch := func(i int) float64 {
			v, _ := strconv.ParseUint(digits[2*i:2*i+2], 16, 8)
			return float64(v) / 255.0
		}
		alpha := 1.0
		if len(digits) == 8 {
			alpha = ch(3)
		}
		return srgbLuminance(ch(0), ch(1), ch(2)), alpha, true
	}
	open := strings.IndexByte(value, '(')
	if open < 0 || !strings.HasSuffix(value, ")") {
		return 0, 0, false
	}
	fnName := value[:open]
	body := value[open+1 : len(value)-1]
	if strings.ContainsAny(body, "()") {
		return 0, 0, false
	}
	var hsl bool
	switch fnName {
	case "rgb", "rgba":
		hsl = false
	case "hsl", "hsla":
		hsl = true
	default:
		return 0, 0, false
	}
	list, ok := parseCSSFuncArgs(body, hsl)
	if !ok {
		return 0, 0, false
	}
	alpha := 1.0
	if len(list) == 4 {
		alpha = cssAmount(list[3], 1.0)
	}
	if math.IsNaN(alpha) {
		return 0, 0, false
	}
	var rgb [3]float64
	if !hsl {
		r := cssAmount(list[0], 255.0)
		g := cssAmount(list[1], 255.0)
		b := cssAmount(list[2], 255.0)
		if math.IsNaN(r) || math.IsNaN(g) || math.IsNaN(b) {
			return 0, 0, false
		}
		rgb = [3]float64{r, g, b}
	} else {
		hDeg := cssHue(list[0])
		s := cssAmount(list[1], 100.0)
		l := cssAmount(list[2], 100.0)
		if math.IsNaN(hDeg) || math.IsNaN(s) || math.IsNaN(l) {
			return 0, 0, false
		}
		h := math.Mod(math.Mod(hDeg, 360.0)+360.0, 360.0) / 30.0
		a := s * math.Min(l, 1.0-l)
		ch := func(k float64) float64 {
			t := math.Mod(k+h, 12.0)
			v := math.Min(t-3.0, 9.0-t)
			if v < -1.0 {
				v = -1.0
			} else if v > 1.0 {
				v = 1.0
			}
			return l - a*v
		}
		rgb = [3]float64{ch(0.0), ch(8.0), ch(4.0)}
	}
	lum := srgbLuminance(rgb[0], rgb[1], rgb[2])
	if math.IsNaN(lum + alpha) {
		return 0, 0, false
	}
	return lum, alpha, true
}

func ExtractCSSProp(style, prop string) (string, bool) {
	needle := prop + ":"
	search := 0
	for {
		rel := strings.Index(style[search:], needle)
		if rel < 0 {
			return "", false
		}
		pos := search + rel
		boundary := pos == 0 || style[pos-1] == '"' || style[pos-1] == ';' || style[pos-1] == ' '
		if boundary {
			valStart := pos + len(needle)
			valEnd := len(style)
			if r := strings.IndexAny(style[valStart:], ";\""); r >= 0 {
				valEnd = valStart + r
			}
			return style[valStart:valEnd], true
		}
		search = pos + 1
	}
}

func styleOpacity(shape string) float64 {
	product := 1.0
	for _, prop := range []string{"fill-opacity", "opacity"} {
		needle := prop + ":"
		search := 0
		for {
			rel := strings.Index(shape[search:], needle)
			if rel < 0 {
				break
			}
			pos := search + rel
			boundary := pos == 0 || shape[pos-1] == '"' || shape[pos-1] == ';'
			if boundary {
				valStart := pos + len(needle)
				valEnd := len(shape)
				if r := strings.IndexAny(shape[valStart:], ";\""); r >= 0 {
					valEnd = valStart + r
				}
				product *= cssAmount(strings.TrimSpace(shape[valStart:valEnd]), 1.0)
			}
			search = pos + 1
		}
	}
	return product
}

func InkToneFor(shape, text string) InkTone {
	fill, ok := ExtractCSSProp(shape, "fill")
	if !ok {
		return InkNone
	}
	if _, hasTextFill := ExtractCSSProp(text, "fill"); hasTextFill {
		return InkNone
	}
	lum, alpha, ok := colorLumAlpha(fill)
	if !ok {
		return InkNone
	}
	eff := alpha * styleOpacity(shape)
	if math.IsNaN(eff) || eff < 0.5 {
		return InkNone
	}
	if lum > evenLuminance() {
		return InkOnLight
	}
	return InkOnDark
}

func Ink(shape, text string, theme *SvgTheme) (string, bool) {
	tone := InkToneFor(shape, text)
	if tone == InkNone {
		return "", false
	}
	return tone.Paint(theme), true
}

func Paints(shape string) bool {
	fill, ok := ExtractCSSProp(shape, "fill")
	if !ok {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(fill))
	if lower == "" || lower == "none" || lower == "transparent" {
		return false
	}
	scale := styleOpacity(shape)
	if math.IsNaN(scale) {
		scale = 1.0
	}
	alpha := 1.0
	if _, a, ok := colorLumAlpha(lower); ok {
		alpha = a
	}
	return alpha*scale > 0.0
}

func InkFill(shape, text string, theme *SvgTheme, fallback string) string {
	color, ok := Ink(shape, text, theme)
	if !ok {
		color = fallback
	}
	if color == "" {
		return ""
	}
	return fmt.Sprintf(` fill="%s"`, color)
}
