package pele

import (
	"fmt"
	"math"
	"strings"
)

type Accessible struct {
	AccTitle string
	AccDescr string
}

var svgWeights = [3][2]string{
	{"tw", "title"},
	{"hw", "heading"},
	{"w", "bold"},
}

func SVGDocument(
	diagramType string,
	width, height, fontSize float64,
	options *RenderOptions,
	responsive bool,
	theme *SvgTheme,
	palette *PaletteOverrides,
	acc Accessible,
	content string,
) string {
	prefix := "pele"
	if options != nil && options.IDPrefix != "" {
		prefix = Esc(options.IDPrefix)
	}
	var head, aria strings.Builder
	if acc.AccTitle != "" {
		head.WriteString(fmt.Sprintf(`<title id="%s-title">%s</title>`, prefix, EscText(acc.AccTitle)))
		aria.WriteString(fmt.Sprintf(` aria-labelledby="%s-title"`, prefix))
	}
	if acc.AccDescr != "" {
		head.WriteString(fmt.Sprintf(`<desc id="%s-desc">%s</desc>`, prefix, EscText(acc.AccDescr)))
		aria.WriteString(fmt.Sprintf(` aria-describedby="%s-desc"`, prefix))
	}

	wStr := Num(width)
	hStr := Num(height)
	fit := ""
	if responsive {
		fit = "max-width:100%;height:auto;"
	}

	if theme.IsResolved() {
		styleAttr := ""
		if fit != "" {
			styleAttr = fmt.Sprintf(` style="%s"`, fit)
		}
		return fmt.Sprintf(
			`<svg xmlns="http://www.w3.org/2000/svg" class="pele pele-%s" viewBox="0 0 %s %s" width="%s" height="%s"%s font-family="%s" font-size="%s" fill="%s" role="graphics-document document" aria-roledescription="%s"%s>%s%s</svg>`,
			diagramType, wStr, hStr, wStr, hStr, styleAttr,
			Esc(theme.FontFamily()), Num(fontSize), Esc(theme.Fg()),
			diagramType, aria.String(), head.String(), content,
		)
	}

	var weights strings.Builder
	if strings.Contains(content, "var(--_r)") {
		weights.WriteString(";--_r:" + RadiusVar)
	}
	for _, w := range svgWeights {
		if strings.Contains(content, "var(--_"+w[0]+")") {
			weights.WriteString(fmt.Sprintf(";--_%s:var(--pele-%s-weight,bold)", w[0], w[1]))
		}
	}
	palStyle := ""
	if palette != nil {
		palStyle = palette.Style
	}
	return fmt.Sprintf(
		`<svg xmlns="http://www.w3.org/2000/svg" class="pele pele-%s" viewBox="0 0 %s %s" width="%s" height="%s" style="%s%s%s%s%s" fill="var(--_fg)" role="graphics-document document" aria-roledescription="%s"%s>%s%s</svg>`,
		diagramType, wStr, hStr, wStr, hStr,
		fit, RootStyleVars, weights.String(), Esc(theme.RootFontStyle(fontSize)), palStyle,
		diagramType, aria.String(), head.String(), content,
	)
}

func TitleLabel(title string, measurer TextMeasurer, size, maxWidth float64) Label {
	return LayoutLabel(title, false, measurer, size, maxWidth, TextStyleBold, nil, nil)
}

func TitleSVG(label *Label, x, y float64, theme *SvgTheme, icons IconResolver) string {
	attrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, theme.TitleWeight())
	return LabelSVG(label, x, y, attrs, theme, icons)
}

type Titled struct {
	Width   float64
	Height  float64
	Content string
}

func WithTitle(title string, measurer TextMeasurer, size, pad, width, height float64, content string, theme *SvgTheme) Titled {
	label := TitleLabel(title, measurer, size, 4000.0)
	if label.Height == 0 {
		return Titled{Width: width, Height: height, Content: content}
	}
	shift := label.Height + 12.0
	full := math.Max(width, math.Ceil(label.Width+2.0*pad))
	attrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, theme.TitleWeight())
	return Titled{
		Width:  full,
		Height: math.Ceil(height + shift),
		Content: fmt.Sprintf(`%s<g %s>%s</g>`,
			LabelSVG(&label, full/2.0, pad+label.Height/2.0, attrs, theme, nil),
			TranslateAttr((full-width)/2.0, shift),
			content,
		),
	}
}
