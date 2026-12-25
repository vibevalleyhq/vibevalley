package pele

import (
	"fmt"
	"math"
	"strings"
)

const defaultDirectionBreakpoint = 640.0

// FitWidth draws a chart whose plot can be any width so the whole diagram fits max_width.
func fitWidth(options *RenderOptions, natural, least float64, draw func(plot float64, fitted bool) intRendered) intRendered {
	result := draw(natural, false)
	if options == nil || options.MaxWidth == nil {
		return result
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || result.Width <= available {
		return result
	}
	floor := math.Min(least, natural)
	plot := natural
	result = draw(plot, true)
	for range 3 {
		if result.Width <= available || plot <= floor {
			break
		}
		plot = math.Max(floor, plot-(result.Width-available))
		result = draw(plot, true)
	}
	return result
}

func titleRoom(options *RenderOptions) float64 {
	if options != nil && options.MaxWidth != nil && *options.MaxWidth > 0 {
		pad := 8.0
		if options.Padding != nil {
			pad = *options.Padding
		}
		return math.Max(80.0, *options.MaxWidth-2.0*pad)
	}
	return 4000.0
}

func turnToFit(options *RenderOptions, draw func(turnDown bool) intRendered) intRendered {
	across := draw(false)
	if options == nil || options.MaxWidth == nil {
		return across
	}
	available := *options.MaxWidth
	if (options.AutoDirection != nil && !*options.AutoDirection) || math.IsNaN(available) || available <= 0 || across.Width <= available {
		return across
	}
	bp := defaultDirectionBreakpoint
	if options.DirectionBreakpoint != nil && *options.DirectionBreakpoint > 0 {
		bp = *options.DirectionBreakpoint
	}
	if available >= bp {
		return across
	}
	down := draw(true)
	if down.Width < across.Width {
		return down
	}
	return across
}

func runsAcross(dir string) bool {
	return dir == "LR" || dir == "RL"
}

func tighten(options *RenderOptions, draw func(tight bool) intRendered) intRendered {
	loose := draw(false)
	if options == nil || options.MaxWidth == nil {
		return loose
	}
	available := *options.MaxWidth
	if math.IsNaN(available) || available <= 0 || loose.Width <= available {
		return loose
	}
	tight := draw(true)
	if tight.Width < loose.Width {
		return tight
	}
	return loose
}

func pairTildes(text string) string {
	count := strings.Count(text, "~")
	if count <= 1 {
		return text
	}
	lead := count%2 == 1 && strings.HasPrefix(text, "~")
	chars := []rune(text)
	var at []int
	start := 0
	if lead {
		start = 1
	}
	for i := start; i < len(chars); i++ {
		if chars[i] == '~' {
			at = append(at, i)
		}
	}
	lo, hi := 0, len(at)-1
	for lo < hi {
		chars[at[lo]] = '<'
		chars[at[hi]] = '>'
		lo++
		hi--
	}
	return string(chars)
}

func parseGenericTypes(input string) string {
	if !strings.ContainsRune(input, '~') {
		return input
	}
	var sets []string
	start := 0
	for i := 0; i < len(input); i++ {
		if input[i] == ',' {
			sets = append(sets, input[start:i], ",")
			start = i + 1
		}
	}
	sets = append(sets, input[start:])
	var output []string
	for i := 0; i < len(sets); {
		if sets[i] == "," && i > 0 && i+1 < len(sets) && strings.Count(sets[i-1], "~") == 1 && strings.Count(sets[i+1], "~") == 1 {
			combined := sets[i-1] + "," + sets[i+1]
			output = output[:len(output)-1]
			output = append(output, pairTildes(combined))
			i += 2
			continue
		}
		output = append(output, pairTildes(sets[i]))
		i++
	}
	return strings.Join(output, "")
}

func iconSVG(name string, x, y, side float64, icons IconResolver) string {
	inner := ""
	if icons != nil {
		inner = icons(name)
	}
	return fmt.Sprintf(`<svg class="pele-icon" data-icon="%s" %s viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
		escText(name), rectBox(x, y, side, side), inner)
}

// --- Shared lexer helpers (ported from diagram/common/lex.rs) ---

func collapseSingleSpace(text string) string {
	trimmed := strings.TrimSpace(text)
	var out strings.Builder
	out.Grow(len(trimmed))
	inSpace := false
	for _, ch := range trimmed {
		if ch == ' ' || ch == '\t' {
			if !inSpace {
				out.WriteByte(' ')
				inSpace = true
			}
		} else {
			inSpace = false
			out.WriteRune(ch)
		}
	}
	return out.String()
}

func titleValue(text string) string {
	if _, after, ok := strings.Cut(text, "title"); ok {
		return collapseSingleSpace(after)
	}
	return ""
}

func accTitleValue(text string) string {
	if _, after, ok := strings.Cut(text, "accTitle"); ok {
		rest := after
		if _, after, ok := strings.Cut(rest, ":"); ok {
			return collapseSingleSpace(after)
		}
	}
	return ""
}

func accDescrValue(text string) string {
	_, after, ok := strings.Cut(text, "accDescr")
	if !ok {
		return ""
	}
	rest := after
	p := 0
	for p < len(rest) && (rest[p] == ' ' || rest[p] == '\t') {
		p++
	}
	if p < len(rest) && rest[p] == ':' {
		return collapseSingleSpace(rest[p+1:])
	}
	if open := strings.IndexByte(rest, '{'); open >= 0 {
		if closeRel := strings.IndexByte(rest[open+1:], '}'); closeRel >= 0 {
			inner := rest[open+1 : open+1+closeRel]
			var lines []string
			for _, line := range strings.FieldsFunc(inner, func(r rune) bool { return r == '\n' || r == '\r' }) {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					lines = append(lines, collapseSingleSpace(trimmed))
				}
			}
			return strings.Join(lines, "\n")
		}
	}
	return ""
}
