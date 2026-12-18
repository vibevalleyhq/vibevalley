package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode"
)

var DefaultSeriesColors = [8]string{
	"#4c78a8", "#f58518", "#54a24b", "#e45756",
	"#72b7b2", "#eeca3b", "#b279a2", "#9d755d",
}

const (
	RootStyleVars = "--_bg:var(--pele-bg,#fff);--_fg:var(--pele-fg,#1f1f1f);--_m:var(--pele-muted,#6e6e6e);" +
		"--_l:var(--pele-line,#1f1f1f);--_s:var(--pele-surface,#f3f3f3);--_a:var(--pele-surface-alt,#e6e6e6);" +
		"--_b:var(--pele-border,#8a8a8a);--_c:var(--pele-accent,#5b7bd5);color:var(--_fg)"
	RadiusVar  = "var(--pele-radius,4px)"
	RoundedVar = ` style="rx:var(--_r)"`
)

type ThemePalette struct {
	Bg             string    `json:"bg"`
	Fg             string    `json:"fg"`
	Muted          string    `json:"muted"`
	Line           string    `json:"line"`
	Surface        string    `json:"surface"`
	SurfaceAlt     string    `json:"surface_alt"`
	Border         string    `json:"border"`
	Accent         string    `json:"accent"`
	Critical       string    `json:"critical"`
	FgOnLight      string    `json:"fg_on_light"`
	FgOnDark       string    `json:"fg_on_dark"`
	Series         [8]string `json:"series"`
	Radius         float64   `json:"radius"`
	FontFamily     string    `json:"font_family"`
	FontFamilyMono string    `json:"font_family_mono"`
	TitleWeight    string    `json:"title_weight"`
	HeadingWeight  string    `json:"heading_weight"`
	BoldWeight     string    `json:"bold_weight"`
}

func LightPalette() ThemePalette {
	return ThemePalette{
		Bg:             "#ffffff",
		Fg:             "#1f1f1f",
		Muted:          "#6e6e6e",
		Line:           "#1f1f1f",
		Surface:        "#f3f3f3",
		SurfaceAlt:     "#e6e6e6",
		Border:         "#8a8a8a",
		Accent:         "#5b7bd5",
		Critical:       "#e45756",
		FgOnLight:      "#1f1f1f",
		FgOnDark:       "#ffffff",
		Series:         DefaultSeriesColors,
		Radius:         4.0,
		FontFamily:     "sans-serif",
		FontFamilyMono: "monospace",
		TitleWeight:    "bold",
		HeadingWeight:  "bold",
		BoldWeight:     "bold",
	}
}

func DarkPalette() ThemePalette {
	return ThemePalette{
		Bg:             "#1e1e1e",
		Fg:             "#e6e6e6",
		Muted:          "#9e9e9e",
		Line:           "#d4d4d4",
		Surface:        "#2a2a2a",
		SurfaceAlt:     "#343434",
		Border:         "#5c5c5c",
		Accent:         "#7aa2f7",
		Critical:       "#f7768e",
		FgOnLight:      "#1f1f1f",
		FgOnDark:       "#ffffff",
		Series:         [8]string{"#7aa2f7", "#ff9e64", "#9ece6a", "#f7768e", "#73daca", "#e0af68", "#bb9af7", "#c0a36e"},
		Radius:         4.0,
		FontFamily:     "sans-serif",
		FontFamilyMono: "monospace",
		TitleWeight:    "bold",
		HeadingWeight:  "bold",
		BoldWeight:     "bold",
	}
}

type ThemeModeKind uint8

const (
	ThemeModeResolved ThemeModeKind = iota
	ThemeModeCSSVariables
)

type ThemeMode struct {
	Kind    ThemeModeKind
	Palette ThemePalette
}

func ThemeModeLight() ThemeMode {
	return ThemeMode{Kind: ThemeModeResolved, Palette: LightPalette()}
}

func ThemeModeDark() ThemeMode {
	return ThemeMode{Kind: ThemeModeResolved, Palette: DarkPalette()}
}

func ThemeModeResolvedPalette(p ThemePalette) ThemeMode {
	return ThemeMode{Kind: ThemeModeResolved, Palette: p}
}

func ThemeModeCSSVars() ThemeMode {
	return ThemeMode{Kind: ThemeModeCSSVariables, Palette: LightPalette()}
}

type SvgTheme struct {
	mode           ThemeMode
	fontFamily     string
	fontFamilyMono string
}

func NewSvgTheme(mode ThemeMode, optFontFamily, optFontMono string) *SvgTheme {
	if mode.Kind == ThemeModeResolved && mode.Palette.Bg == "" {
		mode.Palette = LightPalette()
	}
	defaultFont := "sans-serif"
	defaultMono := "monospace"
	if mode.Kind == ThemeModeResolved {
		if mode.Palette.FontFamily != "" {
			defaultFont = mode.Palette.FontFamily
		}
		if mode.Palette.FontFamilyMono != "" {
			defaultMono = mode.Palette.FontFamilyMono
		}
	}
	return &SvgTheme{
		mode:           mode,
		fontFamily:     SafeFontFamilies(optFontFamily, defaultFont),
		fontFamilyMono: SafeFontFamilies(optFontMono, defaultMono),
	}
}

func (t *SvgTheme) IsResolved() bool          { return t.mode.Kind == ThemeModeResolved }
func (t *SvgTheme) Palette() ThemePalette     { return t.mode.Palette }
func (t *SvgTheme) FontFamily() string        { return t.fontFamily }
func (t *SvgTheme) FontFamilyMonoRaw() string { return t.fontFamilyMono }

func (t *SvgTheme) Bg() string {
	if t.IsResolved() {
		return t.mode.Palette.Bg
	}
	return "var(--_bg)"
}

func (t *SvgTheme) Fg() string {
	if t.IsResolved() {
		return t.mode.Palette.Fg
	}
	return "var(--_fg)"
}

func (t *SvgTheme) Muted() string {
	if t.IsResolved() {
		return t.mode.Palette.Muted
	}
	return "var(--_m)"
}

func (t *SvgTheme) Line() string {
	if t.IsResolved() {
		return t.mode.Palette.Line
	}
	return "var(--_l)"
}

func (t *SvgTheme) Surface() string {
	if t.IsResolved() {
		return t.mode.Palette.Surface
	}
	return "var(--_s)"
}

func (t *SvgTheme) SurfaceAlt() string {
	if t.IsResolved() {
		return t.mode.Palette.SurfaceAlt
	}
	return "var(--_a)"
}

func (t *SvgTheme) Border() string {
	if t.IsResolved() {
		return t.mode.Palette.Border
	}
	return "var(--_b)"
}

func (t *SvgTheme) Accent() string {
	if t.IsResolved() {
		return t.mode.Palette.Accent
	}
	return "var(--_c)"
}

func (t *SvgTheme) Critical() string {
	if t.IsResolved() {
		return t.mode.Palette.Critical
	}
	return "var(--pele-critical,#e45756)"
}

func (t *SvgTheme) OnLight() string {
	if t.IsResolved() {
		return t.mode.Palette.FgOnLight
	}
	return "var(--pele-fg-on-light,#1f1f1f)"
}

func (t *SvgTheme) OnDark() string {
	if t.IsResolved() {
		return t.mode.Palette.FgOnDark
	}
	return "var(--pele-fg-on-dark,#fff)"
}

func (t *SvgTheme) FontMono() string {
	if t.IsResolved() {
		return t.fontFamilyMono
	}
	return "var(--_fm)"
}

func (t *SvgTheme) TitleWeight() string {
	if t.IsResolved() {
		return t.mode.Palette.TitleWeight
	}
	return "var(--_tw)"
}

func (t *SvgTheme) HeadingWeight() string {
	if t.IsResolved() {
		return t.mode.Palette.HeadingWeight
	}
	return "var(--_hw)"
}

func (t *SvgTheme) BoldWeight() string {
	if t.IsResolved() {
		return t.mode.Palette.BoldWeight
	}
	return "var(--_w)"
}

func (t *SvgTheme) ShapeAttrs() string {
	return fmt.Sprintf(` fill="%s" stroke="%s"`, t.Surface(), t.Border())
}

func (t *SvgTheme) LineAttrs() string {
	return fmt.Sprintf(` stroke="%s"`, t.Border())
}

func (t *SvgTheme) RoundedStandalone() string {
	if t.IsResolved() {
		return fmt.Sprintf(` rx="%s"`, Num(t.mode.Palette.Radius))
	}
	return RoundedVar
}

func (t *SvgTheme) Rounded(attrs string) string {
	if t.IsResolved() {
		if strings.Contains(attrs, " rx=") || strings.Contains(attrs, "rx:") {
			return attrs
		}
		return fmt.Sprintf(`%s rx="%s"`, attrs, Num(t.mode.Palette.Radius))
	}
	idx := strings.Index(attrs, ` style="`)
	if idx < 0 {
		return attrs + RoundedVar
	}
	return attrs[:idx+8] + "rx:var(--_r);" + attrs[idx+8:]
}

func (t *SvgTheme) SeriesColor(index int, overrides *PaletteOverrides) string {
	k := index % 8
	if k < 0 {
		k += 8
	}
	if t.IsResolved() {
		if overrides != nil && overrides.Colors[k] != "" {
			c := overrides.Colors[k]
			if !strings.Contains(c, "var(") && !strings.Contains(c, "light-dark(") && !strings.Contains(c, "color-mix(") {
				return c
			}
		}
		return t.mode.Palette.Series[k]
	}
	return fmt.Sprintf("var(--pele-series-%d,%s)", k+1, DefaultSeriesColors[k])
}

func (t *SvgTheme) ClusterHalo(depth int) string {
	weight := 1.0 - math.Pow(0.5, float64(depth))
	if t.IsResolved() {
		ar, ag, ab, ok1 := ParseHexRGB(t.mode.Palette.SurfaceAlt)
		br, bg, bb, ok2 := ParseHexRGB(t.mode.Palette.Bg)
		if ok1 && ok2 {
			mix := func(a, b uint8) uint8 {
				return uint8(math.Round(float64(a)*weight + float64(b)*(1.0-weight)))
			}
			return fmt.Sprintf("#%02x%02x%02x", mix(ar, br), mix(ag, bg), mix(ab, bb))
		}
		return t.mode.Palette.Bg
	}
	return fmt.Sprintf("color-mix(in srgb,var(--_a) %s%%,var(--_bg))", Num(100.0*weight))
}

func (t *SvgTheme) RootFontStyle(size float64) string {
	return fmt.Sprintf(
		";--_fm:var(--pele-font-mono,%s);font:%spx sans-serif;letter-spacing:normal;word-spacing:normal;text-transform:none;direction:ltr;font-family:var(--pele-font,%s)",
		t.fontFamilyMono,
		Num(size),
		t.fontFamily,
	)
}

func SafeFontFamilies(list, generic string) string {
	if list != "" && isValidFontFamilyList(list) {
		return list
	}
	return generic
}

func isValidFontFamilyList(list string) bool {
	trimmed := strings.TrimSpace(list)
	if trimmed == "" {
		return false
	}
	for part := range strings.SplitSeq(trimmed, ",") {
		p := strings.TrimSpace(part)
		if p == "" {
			return false
		}
		if (strings.HasPrefix(p, "\"") && strings.HasSuffix(p, "\"") && len(p) >= 2) ||
			(strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") && len(p) >= 2) {
			inner := p[1 : len(p)-1]
			if strings.ContainsAny(inner, "\"'\\\n<>{}();:@") {
				return false
			}
		} else {
			for idx, c := range p {
				if idx == 0 {
					if !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '-') {
						return false
					}
				} else {
					if !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == ' ' || c == '.' || c == '-') {
						return false
					}
				}
			}
		}
	}
	return true
}

func isShapeProp(prop string) bool {
	switch prop {
	case "fill", "fill-opacity", "stroke", "stroke-width", "stroke-dasharray", "stroke-dashoffset",
		"stroke-linecap", "stroke-linejoin", "stroke-opacity", "opacity", "rx", "ry":
		return true
	}
	return false
}

func isTextProp(prop string) bool {
	switch prop {
	case "color", "font-size", "font-family", "font-weight", "font-style", "text-decoration",
		"letter-spacing", "word-spacing", "opacity":
		return true
	}
	return false
}

func isUnsafeStyleValue(value string) bool {
	if strings.ContainsAny(value, "<>{};\\") {
		return true
	}
	lower := strings.ToLower(value)
	if strings.Contains(lower, "javascript:") || strings.Contains(lower, "@import") ||
		strings.Contains(lower, "image-set") || strings.Contains(lower, "/*") {
		return true
	}
	for _, kw := range []string{"url", "expression"} {
		search := 0
		for {
			rel := strings.Index(lower[search:], kw)
			if rel < 0 {
				break
			}
			after := strings.TrimLeftFunc(lower[search+rel+len(kw):], unicode.IsSpace)
			if strings.HasPrefix(after, "(") {
				return true
			}
			search += rel + len(kw)
		}
	}
	return false
}

type ResolvedStyle struct {
	Shape    string
	Line     string
	Text     string
	Stroke   string
	Bold     bool
	Italic   bool
	FontSize *float64
}

func (r ResolvedStyle) TextStyle() TextStyle {
	ts := TextStyleNone
	if r.Bold {
		ts |= TextStyleBold
	}
	if r.Italic {
		ts |= TextStyleItalic
	}
	return ts
}

func ResolveCombinedStyle(base, extra []string) ResolvedStyle {
	if len(extra) == 0 {
		return ResolveStyle(base)
	}
	if len(base) == 0 {
		return ResolveStyle(extra)
	}
	combined := make([]string, 0, len(base)+len(extra))
	combined = append(combined, base...)
	combined = append(combined, extra...)
	return ResolveStyle(combined)
}

func SetsFill(shape string) bool {
	return strings.Contains(shape, `"fill:`) || strings.Contains(shape, `;fill:`)
}

type kvPair struct {
	k string
	v string
}

func setOrderedKV(pairs *[]kvPair, k, v string) {
	for i := range *pairs {
		if (*pairs)[i].k == k {
			(*pairs)[i].v = v
			return
		}
	}
	*pairs = append(*pairs, kvPair{k, v})
}

func getOrderedKV(pairs []kvPair, k string) (string, bool) {
	for _, p := range pairs {
		if p.k == k {
			return p.v, true
		}
	}
	return "", false
}

func ResolveStyle(declarations []string) ResolvedStyle {
	if len(declarations) == 0 {
		return ResolvedStyle{}
	}
	var shape, text []kvPair
	for _, decl := range declarations {
		at := strings.IndexByte(decl, ':')
		if at <= 0 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(decl[:at]))
		value := strings.TrimSpace(stripImportant(decl[at+1:]))
		if value == "" || isUnsafeStyleValue(value) || HasInvalidXMLChar(value) {
			continue
		}
		if isShapeProp(prop) {
			setOrderedKV(&shape, prop, value)
		}
		if isTextProp(prop) {
			mapped := prop
			if prop == "color" {
				mapped = "fill"
			}
			setOrderedKV(&text, mapped, value)
		}
	}
	if len(shape) == 0 && len(text) == 0 {
		return ResolvedStyle{}
	}
	var shapeCSS, lineCSS, textCSS strings.Builder
	for _, p := range shape {
		shapeCSS.WriteString(p.k)
		shapeCSS.WriteByte(':')
		shapeCSS.WriteString(p.v)
		shapeCSS.WriteByte(';')
		if p.k != "fill" && p.k != "fill-opacity" {
			lineCSS.WriteString(p.k)
			lineCSS.WriteByte(':')
			lineCSS.WriteString(p.v)
			lineCSS.WriteByte(';')
		}
	}
	for _, p := range text {
		textCSS.WriteString(p.k)
		textCSS.WriteByte(':')
		textCSS.WriteString(p.v)
		textCSS.WriteByte(';')
	}
	bold := false
	if w, ok := getOrderedKV(text, "font-weight"); ok {
		if w == "bold" || w == "bolder" {
			bold = true
		} else if n, err := strconv.ParseFloat(w, 64); err == nil && n >= 600.0 {
			bold = true
		}
	}
	italic := false
	if fs, ok := getOrderedKV(text, "font-style"); ok && fs == "italic" {
		italic = true
	}
	var fontSize *float64
	if fs, ok := getOrderedKV(text, "font-size"); ok {
		stripped := strings.TrimSuffix(fs, "px")
		if stripped != "" {
			valid := true
			for i := 0; i < len(stripped); i++ {
				if (stripped[i] < '0' || stripped[i] > '9') && stripped[i] != '.' {
					valid = false
					break
				}
			}
			if valid {
				if px, err := strconv.ParseFloat(stripped, 64); err == nil && px > 0 && px <= 200.0 {
					fontSize = &px
				}
			}
		}
	}
	stroke, _ := getOrderedKV(shape, "stroke")
	res := ResolvedStyle{
		Stroke:   stroke,
		Bold:     bold,
		Italic:   italic,
		FontSize: fontSize,
	}
	if shapeCSS.Len() > 0 {
		res.Shape = fmt.Sprintf(` style="%s"`, Esc(shapeCSS.String()))
	}
	if lineCSS.Len() > 0 {
		res.Line = fmt.Sprintf(` style="%s"`, Esc(lineCSS.String()))
	}
	if textCSS.Len() > 0 {
		res.Text = fmt.Sprintf(` style="%s"`, Esc(textCSS.String()))
	}
	return res
}

func stripImportant(s string) string {
	lower := strings.ToLower(s)
	if !strings.Contains(lower, "!important") {
		return s
	}
	var out strings.Builder
	out.Grow(len(s))
	cursor := 0
	for {
		rel := strings.Index(lower[cursor:], "!important")
		if rel < 0 {
			break
		}
		at := cursor + rel
		out.WriteString(s[cursor:at])
		cursor = at + 10
	}
	out.WriteString(s[cursor:])
	return out.String()
}

func ClassNames(raw string) string {
	var out strings.Builder
	inWord := false
	for _, ch := range raw {
		if IsWord(ch) || ch == '-' {
			if !inWord {
				out.WriteByte(' ')
				inWord = true
			}
			out.WriteRune(ch)
		} else {
			inWord = false
		}
	}
	return out.String()
}

const paletteSlots = 8

type PaletteOverrides struct {
	Style  string
	Colors [paletteSlots]string
	Inks   [paletteSlots]InkTone
}

func (p *PaletteOverrides) SeriesInkFill(index int, theme *SvgTheme) string {
	if p == nil {
		return ""
	}
	k := index % paletteSlots
	if k < 0 {
		k += paletteSlots
	}
	if p.Inks[k] == InkNone {
		return ""
	}
	return fmt.Sprintf(` fill="%s"`, p.Inks[k].Paint(theme))
}

func isAllowedColorFn(name string) bool {
	switch name {
	case "rgb", "rgba", "hsl", "hsla", "hwb", "lab", "lch", "oklab", "oklch", "color", "color-mix", "light-dark", "var":
		return true
	}
	return false
}

func isSafeColorChar(c rune) bool {
	if IsWord(c) || unicode.IsSpace(c) {
		return true
	}
	switch c {
	case '#', '%', '.', ',', '+', '-', '/', '(', ')':
		return true
	}
	return false
}

func safeColor(raw string) (string, bool) {
	color := strings.TrimSpace(raw)
	if color == "" || len(color) > 200 {
		return "", false
	}
	for _, c := range color {
		if !isSafeColorChar(c) {
			return "", false
		}
	}
	if !strings.ContainsRune(color, '(') {
		if PlainColor(color) {
			return color, true
		}
		return "", false
	}
	depth := 0
	for _, ch := range color {
		if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth < 0 {
				return "", false
			}
		}
	}
	if depth != 0 {
		return "", false
	}
	for idx := 0; idx < len(color); idx++ {
		if color[idx] == '(' {
			end := idx
			for end > 0 && (color[end-1] == ' ' || color[end-1] == '\t') {
				end--
			}
			start := end
			for start > 0 && (IsWord(rune(color[start-1])) || color[start-1] == '-') {
				start--
			}
			fnName := strings.ToLower(color[start:end])
			if !isAllowedColorFn(fnName) {
				return "", false
			}
			if fnName == "var" {
				rest := strings.TrimLeftFunc(color[idx+1:], unicode.IsSpace)
				if !strings.HasPrefix(rest, "--pele-") {
					return "", false
				}
			}
		}
	}
	return color, true
}

func splitColorList(value string) []string {
	var parts []string
	depth := 0
	start := 0
	for idx, ch := range value {
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				parts = append(parts, strings.TrimSpace(value[start:idx]))
				start = idx + 1
			}
		}
	}
	parts = append(parts, strings.TrimSpace(value[start:]))
	return parts
}

type paletteSpec struct {
	prefix string
	first  int
	repeat bool
}

func getPaletteSpec(dt DiagramType) (paletteSpec, bool) {
	switch dt {
	case DiagramPie:
		return paletteSpec{"pie", 1, false}, true
	case DiagramGitGraph:
		return paletteSpec{"git", 0, false}, true
	case DiagramTimeline, DiagramRadar, DiagramTreemap:
		return paletteSpec{"cScale", 0, false}, true
	case DiagramMindmap:
		return paletteSpec{"cScale", 1, false}, true
	case DiagramVenn:
		return paletteSpec{"venn", 1, true}, true
	default:
		return paletteSpec{}, false
	}
}

func BuildPaletteOverrides(dt DiagramType, vars *ThemeVariables) PaletteOverrides {
	if vars == nil {
		return PaletteOverrides{}
	}
	var list []string
	var repeat bool
	if dt == DiagramXyChart {
		if vars.XYPlotColorPalette == nil {
			return PaletteOverrides{}
		}
		list = splitColorList(*vars.XYPlotColorPalette)
		repeat = true
	} else {
		spec, ok := getPaletteSpec(dt)
		if !ok {
			return PaletteOverrides{}
		}
		repeat = spec.repeat
		for i := range paletteSlots {
			v := vars.Values[fmt.Sprintf("%s%d", spec.prefix, spec.first+i)]
			if spec.repeat {
				if v != "" {
					list = append(list, v)
				}
			} else {
				list = append(list, v)
			}
		}
	}
	if len(list) == 0 {
		return PaletteOverrides{}
	}
	var style strings.Builder
	var out PaletteOverrides
	for i := range paletteSlots {
		if !repeat && i >= len(list) {
			break
		}
		raw := list[i%len(list)]
		if raw == "" {
			continue
		}
		color, ok := safeColor(raw)
		if !ok {
			continue
		}
		style.WriteString(fmt.Sprintf(";--pele-series-%d:%s", i+1, color))
		out.Inks[i] = InkToneFor(";fill:"+color, "")
		out.Colors[i] = color
	}
	if style.Len() == 0 {
		return PaletteOverrides{}
	}
	out.Style = Esc(style.String())
	return out
}
