package pele

import (
	"fmt"
	"strings"
	"unicode"
)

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
		for i := 0; i < paletteSlots; i++ {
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
	for i := 0; i < paletteSlots; i++ {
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
