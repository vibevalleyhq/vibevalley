package pele

import (
	"fmt"
	"strings"
)

func spOptFloat(p *float64, fallback float64) float64 {
	if p != nil && *p > 0 {
		return *p
	}
	return fallback
}

func registerDiag_info() {
	registerBuiltin(funcDiagramSpec{
		Type:    DiagramInfo,
		Section: "info",
		ParseFn: func(src string, ctx *parseContext) (diagramModel, *Error) {
			return parseInfoModel(src, ctx)
		},
	})
}

type infoModel struct {
	title, accTitle, accDescr string
}

func (m *infoModel) DiagramType() DiagramType { return DiagramInfo }

func parseInfoModel(src string, ctx *parseContext) (diagramModel, *Error) {
	m := &infoModel{title: ctx.Title}
	started := false
	for rawLine := range strings.SplitSeq(src, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		if !started {
			if strings.HasPrefix(strings.ToLower(line), "info") {
				started = true
				continue
			}
			return nil, syntaxError(DiagramInfo, src, 0, "Expected info header", false, ctx.Origin)
		}
		if strings.HasPrefix(line, "accTitle") {
			if v := accTitleValue(line); v != "" {
				m.accTitle = v
			}
		} else if strings.HasPrefix(line, "accDescr") {
			if v := accDescrValue(line); v != "" {
				m.accDescr = v
			}
		} else if strings.HasPrefix(strings.ToLower(line), "title ") {
			m.title = strings.Trim(strings.TrimSpace(line[len("title "):]), `"`)
		}
	}
	if !started {
		return nil, syntaxError(DiagramInfo, src, 0, "Expected info header", false, ctx.Origin)
	}
	return m, nil
}

func (m *infoModel) Render(ctx *renderContext) (intRendered, *Error) {
	size := spOptFloat(ctx.Options.FontSize, 14.0)
	pad := spOptFloat(ctx.Options.Padding, 16.0)
	const version = "Pele v0.1.0"
	tw := max(140.0, ctx.Measurer.Width(version, size, TextStyleBold)+36.0)
	boxH := 48.0
	body := fmt.Sprintf(`<g class="pele-info-card"><rect x="%s" y="%s" width="%s" height="%s" rx="8" fill="%s" stroke="%s" stroke-width="1.5"/>`+
		`<text x="%s" y="%s" text-anchor="middle" dominant-baseline="central" font-size="%s" font-weight="700" fill="%s">%s</text></g>`,
		intNum(pad), intNum(pad), intNum(tw), intNum(boxH), ctx.Theme.Surface(), ctx.Theme.Border(),
		intNum(pad+tw/2.0), intNum(pad+boxH/2.0), intNum(size), ctx.Theme.Fg(), version)
	titled := withTitle(m.title, ctx.Measurer, size*1.15, pad, tw+pad*2, boxH+pad*2, body, ctx.Theme)
	return ctx.Finish("info", titled.Width, titled.Height, size, accessible{AccTitle: m.accTitle, AccDescr: m.accDescr}, titled.Content, nil), nil
}
