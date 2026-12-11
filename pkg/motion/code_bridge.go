package motion

import (
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/pkg/shiki"
)

type compiledCode struct {
	Lang  string
	Theme string
	Raw   string
	HC    *shiki.HighlightedCode
}

func compileShikiCode(raw, lang, theme string) *compiledCode {
	if theme == "" {
		theme = "vitesse-dark"
	}
	if lang == "" {
		lang = "plaintext"
	}
	hc, _ := shiki.DefaultHighlighter().Highlight(raw, lang, theme)
	return &compiledCode{
		Lang:  lang,
		Theme: theme,
		Raw:   raw,
		HC:    hc,
	}
}

func (sc *Scene) codeBlockFor(raw, lang, theme string) *compiledCode {
	if sc.CodeCache == nil {
		sc.CodeCache = make(map[string]*compiledCode)
	}
	key := theme + "\x00" + lang + "\x00" + raw
	if cc, ok := sc.CodeCache[key]; ok {
		return cc
	}
	cc := compileShikiCode(raw, lang, theme)
	sc.CodeCache[key] = cc
	return cc
}

type evaluatedCodeState struct {
	From     *compiledCode
	To       *compiledCode
	MorphU   float64 // 0 = show From only, (0,1) = crossfade From -> To, 1 = show To
	SelQuery []string
	SelAlpha float64 // [0, 1] how strongly unselected tokens are dimmed (0 = no spotlight)
}

func (sc *Scene) evalCodeState(n *Node, t float64) evaluatedCodeState {
	theme := n.Props.Theme
	if theme == "" {
		theme = "vitesse-dark"
	}
	base := sc.codeBlockFor(n.Props.Code, n.Props.Lang, theme)
	st := evaluatedCodeState{From: base, To: base, MorphU: 0}

	if sc.Tracks != nil {
		for _, seg := range sc.Tracks.CodeMorphs[n.ID] {
			if t < seg.Start {
				break
			}
			if seg.End <= seg.Start || t >= seg.End {
				st.From = sc.codeBlockFor(seg.ToCode, seg.ToLang, theme)
				st.To = st.From
				st.MorphU = 0
				continue
			}
			st.From = sc.codeBlockFor(seg.FromCode, seg.FromLang, theme)
			st.To = sc.codeBlockFor(seg.ToCode, seg.ToLang, theme)
			st.MorphU = EvalEase(seg.Ease, (t-seg.Start)/(seg.End-seg.Start))
			break
		}
		var prevQueries []string
		for _, seg := range sc.Tracks.CodeSelect[n.ID] {
			if t < seg.Start {
				break
			}
			if seg.End <= seg.Start || t >= seg.End {
				if seg.Clear {
					st.SelQuery = nil
					st.SelAlpha = 0
					prevQueries = nil
				} else {
					st.SelQuery = seg.Queries
					st.SelAlpha = 1
					prevQueries = seg.Queries
				}
				continue
			}
			u := EvalEase(seg.Ease, (t-seg.Start)/(seg.End-seg.Start))
			if seg.Clear {
				st.SelQuery = prevQueries
				st.SelAlpha = 1 - u
			} else {
				st.SelQuery = seg.Queries
				st.SelAlpha = u
			}
			break
		}
	}
	return st
}

func paintCodeNode(p *ui.Painter, r ui.Rect, scale float32, n *Node, sc *Scene, t, alpha, scrollY float64) {
	st := sc.evalCodeState(n, t)
	fontFam := n.Props.Font
	if fontFam == "" {
		fontFam = "JetBrains Mono"
	}
	fontSize := n.Props.FontSize
	if fontSize <= 0 {
		fontSize = 24
	}
	lh := n.Props.LineHeight
	if lh <= 0 {
		lh = 1.5
	}
	scaledSize := max(float32(6), float32(fontSize)*scale)
	lineStep := scaledSize * float32(lh)
	attr := style.Of(
		style.Font(fontFam),
		style.FontSize(scaledSize),
		style.FontWeight(500),
	)

	drawHC := func(cc *compiledCode, layerAlpha float64) {
		if cc == nil || cc.HC == nil || layerAlpha <= 0.005 {
			return
		}
		defaultFG := RGBAf{
			R: float64(cc.HC.Foreground.R) / 255,
			G: float64(cc.HC.Foreground.G) / 255,
			B: float64(cc.HC.Foreground.B) / 255,
			A: 1,
		}
		if defaultFG.R == 0 && defaultFG.G == 0 && defaultFG.B == 0 {
			defaultFG = RGBAf{0.86, 0.88, 0.91, 1}
		}
		y := r.Y - float32(scrollY)*scale
		for li, line := range cc.HC.Lines {
			if y > r.Y+r.H+lineStep {
				break
			}
			if y+lineStep < r.Y-lineStep {
				y += lineStep
				continue
			}
			lineMatched := len(st.SelQuery) == 0 || lineMatchesQuery(li+1, line.Text, st.SelQuery)
			x := r.X
			if len(line.Tokens) == 0 {
				if line.Text != "" {
					dim := 1.0
					if !lineMatched && st.SelAlpha > 0 {
						dim = 1.0 - 0.72*st.SelAlpha
					}
					lay := p.ShapeText(line.Text, attr, r.W*2)
					p.Text(lay, x, y, defaultFG.StyleColor(layerAlpha*dim))
				}
				y += lineStep
				continue
			}
			for _, tok := range line.Tokens {
				if tok.Text == "" {
					continue
				}
				col := defaultFG
				if tok.HasColor {
					col = RGBAf{
						R: float64(tok.Color.R) / 255,
						G: float64(tok.Color.G) / 255,
						B: float64(tok.Color.B) / 255,
						A: 1,
					}
				}
				matched := len(st.SelQuery) == 0 || lineMatched || tokenMatchesQuery(tok.Text, st.SelQuery)
				dim := 1.0
				if !matched && st.SelAlpha > 0 {
					dim = 1.0 - 0.72*st.SelAlpha
				}
				lay := p.ShapeText(tok.Text, attr, r.W*2)
				p.Text(lay, x, y, col.StyleColor(layerAlpha*dim))
				x += lay.Width
			}
			y += lineStep
		}
	}

	p.Clip(r, 0, func() {
		if st.MorphU <= 0.001 || st.From == st.To {
			drawHC(st.From, alpha)
			return
		}
		if st.MorphU >= 0.999 {
			drawHC(st.To, alpha)
			return
		}
		drawHC(st.From, alpha*(1-st.MorphU))
		drawHC(st.To, alpha*st.MorphU)
	})
}

func lineMatchesQuery(lineNum int, lineText string, queries []string) bool {
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q == "" {
			continue
		}
		if after, ok := strings.CutPrefix(q, "line:"); ok {
			if n, err := strconv.Atoi(after); err == nil && n == lineNum {
				return true
			}
			continue
		}
		if after, ok := strings.CutPrefix(q, "lines:"); ok {
			parts := strings.Split(after, "-")
			if len(parts) == 2 {
				a, e1 := strconv.Atoi(parts[0])
				b, e2 := strconv.Atoi(parts[1])
				if e1 == nil && e2 == nil && lineNum >= a && lineNum <= b {
					return true
				}
			}
			continue
		}
		if strings.Contains(lineText, q) {
			return true
		}
	}
	return false
}

func tokenMatchesQuery(tok string, queries []string) bool {
	trimmed := strings.TrimSpace(tok)
	if trimmed == "" {
		return false
	}
	for _, q := range queries {
		q = strings.TrimSpace(q)
		if q == "" || strings.HasPrefix(q, "line:") || strings.HasPrefix(q, "lines:") {
			continue
		}
		if strings.Contains(trimmed, q) {
			return true
		}
	}
	return false
}
