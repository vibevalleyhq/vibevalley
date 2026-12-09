package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

func registerDiag_kanban() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramKanban,
		Section: "kanban",
		Math:    true,
		ParseFn: parseKanbanModel,
	})
}

type KanbanNode struct {
	ID         string
	Level      int
	Label      string
	Icon       string
	Assigned   string
	Ticket     string
	Priority   string
	CSSClasses string
}

type KanbanSection struct {
	Node  KanbanNode
	Items []KanbanNode
}

type KanbanModel struct {
	Title    string
	Sections []KanbanSection
}

func (m *KanbanModel) DiagramType() DiagramType { return DiagramKanban }

func (m *KanbanModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderKanban(m, ctx), nil
}

// --- Kanban outline lexer & parser ---

type kanbanTok uint8

const (
	ktEnd kanbanTok = iota
	ktError
	ktSpaceline
	ktNl
	ktEof
	ktKeyword
	ktSpacelist
	ktIcon
	ktClass
	ktNodeDStart
	ktNodeID
	ktNodeDescr
	ktNodeDEnd
	ktShapeData
)

func kanbanTokName(t kanbanTok) string {
	switch t {
	case ktEnd:
		return "1"
	case ktError:
		return "INVALID"
	case ktSpaceline:
		return "SPACELINE"
	case ktNl:
		return "NL"
	case ktEof:
		return "EOF"
	case ktKeyword:
		return "KANBAN"
	case ktSpacelist:
		return "SPACELIST"
	case ktIcon:
		return "ICON"
	case ktClass:
		return "CLASS"
	case ktNodeDStart:
		return "NODE_DSTART"
	case ktNodeID:
		return "NODE_ID"
	case ktNodeDescr:
		return "NODE_DESCR"
	case ktNodeDEnd:
		return "NODE_DEND"
	case ktShapeData:
		return "SHAPE_DATA"
	default:
		return "UNKNOWN"
	}
}

type kanbanLexState uint8

const (
	klInitial kanbanLexState = iota
	klClass
	klIcon
	klNode
	klNStr
	klNStr2
	klData
	klDataStr
)

func kanbanLetters(src string, p int, word string) bool {
	if p+len(word) > len(src) {
		return false
	}
	for k := 0; k < len(word); k++ {
		if (src[p+k] | 32) != word[k] {
			return false
		}
	}
	return true
}

func kanbanScanSpace(src string, from int) int {
	p := from
	for p < len(src) {
		r, sz := utf8.DecodeRuneInString(src[p:])
		if !IsSpace(r) {
			break
		}
		p += sz
	}
	return p
}

func kanbanScanLine(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		r, sz := utf8.DecodeRuneInString(src[p:])
		if IsLineEnd(r) {
			break
		}
		p += sz
	}
	return p, p > from
}

func kanbanScanID(src string, from int) (int, bool) {
	p := from
	for p < len(src) {
		b := src[p]
		if b == '(' || b == '[' || b == '\n' || b == ')' || b == '{' || b == '}' || b == '@' {
			break
		}
		p++
	}
	return p, p > from
}

func kanbanScanDescr(src string, from int) (int, bool) {
	p := from
	for p < len(src) && src[p] != ')' && src[p] != ']' && src[p] != '(' && src[p] != '}' {
		p++
	}
	return p, p > from
}

func kanbanScanMd(src string, from int) (int, bool) {
	p := from
	for p < len(src) && src[p] != '`' && src[p] != '"' {
		p++
	}
	return p, p > from
}

func kanbanScanData(src string, from int) (int, bool) {
	p := from
	for p < len(src) && src[p] != '}' && src[p] != '^' && src[p] != '"' {
		p++
	}
	return p, p > from
}

type kanbanTokens struct {
	types  []kanbanTok
	texts  []string
	starts []int
}

func tokenizeKanban(src string) kanbanTokens {
	n := len(src)
	var out kanbanTokens
	put := func(tok kanbanTok, text string, start int) {
		out.types = append(out.types, tok)
		out.texts = append(out.texts, text)
		out.starts = append(out.starts, start)
	}

	state := klInitial
	p := 0
	nextBreak := -1
	const keyword = "kanban"

	for p < n {
		c := src[p]
		var d byte
		if p+1 < n {
			d = src[p+1]
		}
		switch state {
		case klInitial:
			w := p
			if c <= 32 || c >= 128 {
				w = kanbanScanSpace(src, p)
			}
			if c == '@' && d == '{' {
				put(ktShapeData, "", p)
				p += 2
				state = klData
			} else if w+1 < n && src[w] == '%' && src[w+1] == '%' {
				end, ok := kanbanScanLine(src, w)
				if !ok {
					end = w
				}
				put(ktSpaceline, src[p:end], p)
				p = end
			} else if w > p {
				if nextBreak < p {
					if rel := strings.IndexByte(src[p:], '\n'); rel >= 0 {
						nextBreak = p + rel
					} else {
						nextBreak = n
					}
				}
				if nextBreak >= w {
					put(ktSpacelist, src[p:w], p)
					p = w
				} else if rel := strings.LastIndexByte(src[p:w], '\n'); rel > 0 {
					end := p + rel + 1
					put(ktSpaceline, src[p:end], p)
					p = end
				} else {
					put(ktNl, src[p:p+1], p)
					p++
				}
			} else if kanbanLetters(src, p, keyword) && (p+len(keyword) >= n || !IsWord(rune(src[p+len(keyword)]))) {
				end := p + len(keyword)
				put(ktKeyword, src[p:end], p)
				p = end
			} else if c == ':' && d == ':' && p+2 < n && src[p+2] == ':' {
				p += 3
				state = klClass
			} else if c == ':' && d == ':' && kanbanLetters(src, p+2, "icon") && p+6 < n && src[p+6] == '(' {
				p += 7
				state = klIcon
			} else if (c == '-' && d == ')') || (c == '(' && (d == '-' || d == '(')) || ((c == ')' || c == '{') && d == c) {
				end := p + 2
				put(ktNodeDStart, src[p:end], p)
				p = end
				state = klNode
			} else if c == ')' || c == '(' || c == '[' {
				end := p + 1
				put(ktNodeDStart, src[p:end], p)
				p = end
				state = klNode
			} else if end, ok := kanbanScanID(src, p); ok {
				put(ktNodeID, src[p:end], p)
				p = end
			} else {
				goto done
			}
		case klNode:
			if c == '"' {
				if d == '`' {
					state = klNStr2
					p += 2
				} else {
					state = klNStr
					p++
				}
			} else if c == ')' || c == '(' {
				sz := 1
				if d == c || (c == '(' && d == '-') {
					sz = 2
				}
				end := p + sz
				put(ktNodeDEnd, src[p:end], p)
				p = end
				state = klInitial
			} else if c == ']' {
				end := p + 1
				put(ktNodeDEnd, src[p:end], p)
				p = end
				state = klInitial
			} else if (c == '}' && d == '}') || (c == '-' && d == ')') {
				end := p + 2
				put(ktNodeDEnd, src[p:end], p)
				p = end
				state = klInitial
			} else {
				var end int
				if c == '}' {
					var ok bool
					if end, ok = kanbanScanLine(src, p); !ok {
						end = p
					}
				} else {
					var ok bool
					if end, ok = kanbanScanDescr(src, p); !ok {
						end = p
					}
				}
				put(ktNodeDescr, src[p:end], p)
				p = end
			}
		case klNStr:
			if c == '"' {
				p++
				state = klNode
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					end = p + rel
				}
				put(ktNodeDescr, src[p:end], p)
				p = end
			}
		case klNStr2:
			if c == '`' && d == '"' {
				p += 2
				state = klNode
			} else if end, ok := kanbanScanMd(src, p); ok {
				put(ktNodeDescr, src[p:end], p)
				p = end
			} else {
				goto done
			}
		case klClass:
			if end, ok := kanbanScanLine(src, p); ok {
				put(ktClass, src[p:end], p)
				p = end
				state = klInitial
			} else if c == '\n' {
				p++
				state = klInitial
			} else {
				goto done
			}
		case klIcon:
			if c == ')' {
				p++
				state = klInitial
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], ')'); rel >= 0 {
					end = p + rel
				}
				put(ktIcon, src[p:end], p)
				p = end
			}
		case klData:
			if c == '"' {
				put(ktShapeData, src[p:p+1], p)
				p++
				state = klDataStr
			} else if c == '}' {
				p++
				state = klInitial
			} else if end, ok := kanbanScanData(src, p); ok {
				put(ktShapeData, src[p:end], p)
				p = end
			} else {
				goto done
			}
		case klDataStr:
			if c == '"' {
				put(ktShapeData, src[p:p+1], p)
				p++
				state = klData
			} else {
				end := n
				if rel := strings.IndexByte(src[p:], '"'); rel >= 0 {
					end = p + rel
				}
				put(ktShapeData, ReplaceNLSpaces(src[p:end]), p)
				p = end
			}
		}
	}

done:
	if p < n {
		put(ktError, "", p)
	} else {
		if state == klInitial {
			put(ktEof, "", n)
		}
		put(ktEnd, "", n)
	}
	return out
}

func kanbanYAMLTruthy(v YamlValue) (string, bool) {
	switch v.Kind {
	case YamlNull:
		return "", false
	case YamlBool:
		if !v.Bool {
			return "", false
		}
		return "true", true
	case YamlNumber:
		if v.Number == 0 || math.IsNaN(v.Number) {
			return "", false
		}
		if math.Trunc(v.Number) == v.Number && math.Abs(v.Number) < 1e15 {
			return strconv.FormatInt(int64(v.Number), 10), true
		}
		return strconv.FormatFloat(v.Number, 'g', -1, 64), true
	case YamlString:
		if v.Str == "" {
			return "", false
		}
		return v.Str, true
	case YamlSeq:
		parts := make([]string, len(v.Seq))
		for i, item := range v.Seq {
			s, _ := kanbanYAMLTruthy(item)
			parts[i] = s
		}
		return strings.Join(parts, ","), true
	case YamlMapKind:
		return "[object Object]", true
	default:
		return "", false
	}
}

type kanbanLastKind uint8

const (
	kanbanLastNone kanbanLastKind = iota
	kanbanLastSection
	kanbanLastItem
)

type kanbanDB struct {
	title        string
	sections     []KanbanSection
	lastKind     kanbanLastKind
	lastSec      int
	lastItem     int
	sectionLevel int
	misplaced    string
	hasMisplaced bool
}

func (db *kanbanDB) addNode(level int, id, descr string, shapeData *string) *PeleError {
	node := KanbanNode{
		ID:    id,
		Level: level,
		Label: descr,
	}
	if shapeData != nil {
		raw := *shapeData
		var yamlSrc string
		if strings.ContainsRune(raw, '\n') {
			yamlSrc = raw + "\n"
		} else {
			yamlSrc = "{\n" + raw + "\n}"
		}
		doc, err := ParseYAML(yamlSrc)
		if err != nil {
			return NewPeleError(fmt.Sprintf(`Metadata of "%s" is not valid YAML. %s`, node.ID, err.Error()), ErrorSyntax).WithDiagramType(DiagramKanban)
		}
		if m, ok := doc.AsMap(); ok {
			if v, ok := m.Get("shape"); ok {
				if shape, ok := kanbanYAMLTruthy(v); ok {
					if shape != strings.ToLower(shape) || strings.ContainsRune(shape, '_') {
						return NewPeleError(fmt.Sprintf("No such shape: %s. Shape names should be lowercase.", shape), ErrorSemantic).WithDiagramType(DiagramKanban)
					}
				}
			}
			if v, ok := m.Get("label"); ok {
				if s, ok := kanbanYAMLTruthy(v); ok {
					node.Label = s
				}
			}
			if v, ok := m.Get("icon"); ok {
				if s, ok := kanbanYAMLTruthy(v); ok {
					node.Icon = s
				}
			}
			if v, ok := m.Get("assigned"); ok {
				if s, ok := kanbanYAMLTruthy(v); ok {
					node.Assigned = s
				}
			}
			if v, ok := m.Get("ticket"); ok {
				if s, ok := kanbanYAMLTruthy(v); ok {
					node.Ticket = s
				}
			}
			if v, ok := m.Get("priority"); ok {
				if s, ok := kanbanYAMLTruthy(v); ok {
					node.Priority = s
				}
			}
		}
	}

	if db.hasMisplaced {
		return NewPeleError(fmt.Sprintf(`Items without section detected, found section ("%s")`, db.misplaced), ErrorSemantic).WithDiagramType(DiagramKanban)
	}
	if len(db.sections) == 0 {
		db.sectionLevel = level
	}
	if level == db.sectionLevel {
		secIdx := len(db.sections)
		db.sections = append(db.sections, KanbanSection{Node: node})
		db.lastKind = kanbanLastSection
		db.lastSec = secIdx
	} else {
		secIdx := len(db.sections) - 1
		if level < db.sectionLevel {
			db.misplaced = node.Label
			db.hasMisplaced = true
		}
		itemIdx := len(db.sections[secIdx].Items)
		db.sections[secIdx].Items = append(db.sections[secIdx].Items, node)
		db.lastKind = kanbanLastItem
		db.lastSec = secIdx
		db.lastItem = itemIdx
	}
	return nil
}

func (db *kanbanDB) decorateNode(icon, class string) {
	var node *KanbanNode
	switch db.lastKind {
	case kanbanLastSection:
		node = &db.sections[db.lastSec].Node
	case kanbanLastItem:
		node = &db.sections[db.lastSec].Items[db.lastItem]
	default:
		return
	}
	if icon != "" {
		node.Icon = icon
	}
	if class != "" {
		node.CSSClasses = class
	}
}

func isKanbanStop(t kanbanTok) bool {
	return t == ktSpaceline || t == ktNl || t == ktEof
}

func isKanbanStart(t kanbanTok) bool {
	return t == ktSpaceline || t == ktSpacelist || t == ktIcon || t == ktClass || t == ktNodeDStart || t == ktNodeID
}

func parseKanbanModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	db := &kanbanDB{title: ctx.Title}
	tokens := tokenizeKanban(src)
	types := tokens.types
	texts := tokens.texts
	starts := tokens.starts
	const stopStr = "'SPACELINE', 'NL', 'EOF'"
	const dataStr = ", 'SHAPE_DATA'"
	i := 0

	fail := func(idx int, expected string) *PeleError {
		t := types[idx]
		if t == ktError {
			return SyntaxError(DiagramKanban, src, starts[idx], "", true, ctx.Origin)
		}
		return SyntaxError(DiagramKanban, src, starts[idx], fmt.Sprintf("Expecting %s, got '%s'", expected, kanbanTokName(t)), false, ctx.Origin)
	}

	if types[i] == ktSpaceline {
		i++
		for types[i] == ktSpaceline || types[i] == ktNl {
			i++
		}
		if types[i] != ktKeyword {
			return nil, fail(i, "'SPACELINE', 'NL', 'KANBAN'")
		}
	} else if types[i] != ktKeyword {
		return nil, fail(i, "'SPACELINE', 'KANBAN'")
	}
	i++
	first := "'SPACELINE', 'NL', 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'"
	if types[i] == ktNl {
		i++
		first = "'SPACELINE', 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'"
	}

	for {
		t := types[i]
		level := 0
		indented := t == ktSpacelist
		if indented {
			level = utf8.RuneCountInString(texts[i])
			i++
			t = types[i]
		}
		if t == ktNodeID || t == ktNodeDStart {
			var id string
			hasID := false
			var descr string
			if t == ktNodeID {
				id = texts[i]
				hasID = true
				i++
			}
			if types[i] == ktNodeDStart {
				i++
				if types[i] != ktNodeDescr {
					return nil, fail(i, "'NODE_DESCR'")
				}
				descr = texts[i]
				i++
				if types[i] != ktNodeDEnd {
					return nil, fail(i, "'NODE_DEND'")
				}
				i++
				if !isKanbanStop(types[i]) && types[i] != ktShapeData {
					return nil, fail(i, stopStr+dataStr)
				}
			} else {
				if !isKanbanStop(types[i]) && types[i] != ktShapeData {
					return nil, fail(i, stopStr+", 'NODE_DSTART'"+dataStr)
				}
				descr = id
			}
			nodeID := descr
			if hasID {
				nodeID = id
			}
			if types[i] == ktShapeData {
				var sd strings.Builder
				sd.WriteString(texts[i])
				i++
				for types[i] == ktShapeData {
					sd.WriteString(texts[i])
					i++
				}
				if !isKanbanStop(types[i]) {
					return nil, fail(i, stopStr+dataStr)
				}
				sdStr := sd.String()
				if err := db.addNode(level, nodeID, descr, &sdStr); err != nil {
					return nil, err
				}
			} else {
				if err := db.addNode(level, nodeID, descr, nil); err != nil {
					return nil, err
				}
			}
		} else if t == ktIcon || t == ktClass {
			text := texts[i]
			i++
			if !isKanbanStop(types[i]) {
				return nil, fail(i, stopStr)
			}
			if t == ktIcon {
				db.decorateNode(text, "")
			} else {
				db.decorateNode("", text)
			}
		} else if indented {
			if !isKanbanStop(t) {
				return nil, fail(i, stopStr+", 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'")
			}
		} else if t == ktSpaceline {
			i++
			if !isKanbanStop(types[i]) {
				return nil, fail(i, stopStr)
			}
		} else {
			return nil, fail(i, first)
		}

		i++
		for types[i] == ktNl || types[i] == ktEof {
			i++
		}
		if types[i] == ktEnd {
			return &KanbanModel{Title: db.title, Sections: db.sections}, nil
		}
		if !isKanbanStart(types[i]) {
			return nil, fail(i, stopStr+", 'SPACELIST', 'ICON', 'CLASS', 'NODE_DSTART', 'NODE_ID'")
		}
	}
}

// --- Kanban renderer ---

const (
	kanbanColGap  = 12.0
	kanbanColPad  = 8.0
	kanbanCardPad = 10.0
	kanbanCardGap = 8.0
	kanbanMetaGap = 4.0
	kanbanIconGap = 6.0
)

func kanbanPriorityStroke(priority string, theme *SvgTheme) string {
	switch priority {
	case "very high":
		return fmt.Sprintf(`stroke="%s"`, theme.Critical())
	case "high":
		return fmt.Sprintf(`stroke="%s" opacity="0.5"`, theme.Critical())
	case "low":
		return fmt.Sprintf(`stroke="%s" opacity="0.5"`, theme.Muted())
	case "very low":
		return fmt.Sprintf(`stroke="%s"`, theme.Muted())
	default:
		return ""
	}
}

func kanbanFitLabel(raw string, markdown bool, size, maxW float64, base TextStyle, ctx *RenderContext) Label {
	if raw == "" {
		return EmptyLabel()
	}
	label := LayoutLabel(raw, markdown, ctx.Measurer, size, maxW, base, ctx.Icons, ctx.Math)
	if label.Width <= maxW {
		return label
	}
	hasHeights := len(label.Heights) > 0
	var lines [][]Span
	var widths []float64
	widest := 0.0

	var line []Span
	width := 0.0
	commit := func() {
		lines = append(lines, line)
		widths = append(widths, width)
		if width > widest {
			widest = width
		}
		line = nil
		width = 0
	}

	for i, srcLine := range label.Lines {
		if label.Widths[i] <= maxW {
			line = append([]Span(nil), srcLine...)
			width = label.Widths[i]
			commit()
			continue
		}
		for _, span := range srcLine {
			if span.Icon != "" || span.Math != nil {
				if width > 0 && width+span.Width > maxW {
					commit()
				}
				line = append(line, span)
				width += span.Width
				continue
			}
			var text strings.Builder
			from := width
			for _, ch := range span.Text {
				w := ctx.Measurer.Width(string(ch), size, span.Style)
				if width > 0 && width+w > maxW {
					if text.Len() > 0 {
						line = append(line, PlainSpan(text.String(), span.Style, width-from))
						text.Reset()
					}
					commit()
					from = 0
				}
				text.WriteRune(ch)
				width += w
			}
			if text.Len() > 0 {
				line = append(line, PlainSpan(text.String(), span.Style, width-from))
			}
		}
		commit()
	}

	fitted := Label{
		Height:     float64(len(lines)) * label.LineHeight,
		Lines:      lines,
		Widths:     widths,
		Width:      widest,
		Size:       label.Size,
		LineHeight: label.LineHeight,
	}
	if hasHeights {
		return WithHeights(fitted)
	}
	return fitted
}

func kanbanTextBlock(label *Label, x, y float64, attrs string, ctx *RenderContext, end bool) string {
	var out strings.Builder
	for i, line := range label.Lines {
		cy := y + label.LineMiddle(i)
		if len(line) == 1 && line[0].Icon == "" && line[0].Math == nil &&
			!(line[0].Style.Contains(TextStyleSub) || line[0].Style.Contains(TextStyleSup) || line[0].Style.Contains(TextStyleUnderline)) {
			anchor := ""
			if end {
				anchor = ` text-anchor="end"`
			}
			out.WriteString(fmt.Sprintf(`<text%s %s%s>%s</text>`,
				TextStyleAttrs(attrs, line[0].Style, ctx.Theme),
				XYAttrs(x, cy+label.Size*0.35),
				anchor,
				Esc(line[0].Text),
			))
		} else {
			w := label.Widths[i]
			cx := x + w/2.0
			if end {
				cx = x - w/2.0
			}
			single := label.SingleLine(i)
			out.WriteString(LabelSVG(&single, cx, cy, attrs, ctx.Theme, ctx.Icons))
		}
	}
	return out.String()
}

type kanbanCard struct {
	item     *KanbanNode
	label    Label
	ticket   Label
	assigned Label
	meta     float64
	height   float64
}

func renderKanban(model *KanbanModel, ctx *RenderContext) Rendered {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	small := math.Round(size * 0.875)
	lineH := math.Round(size * 1.5)
	smallLine := math.Round(small * 1.5)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	conf := ctx.Config.Section("kanban")
	var sectionWidth float64
	hasSectionWidth := false
	if conf != nil {
		if v, ok := conf.Get("sectionWidth"); ok {
			if f, ok := v.AsFloat(); ok && !math.IsNaN(f) && !math.IsInf(f, 0) && f > 0 {
				sectionWidth = math.Max(80.0, math.Min(2000.0, f))
				hasSectionWidth = true
			}
		}
	}
	glyph := small * 1.25

	hasIcon := func(name string) bool {
		return name != "" && ctx.Icons != nil && ctx.Icons(name) != ""
	}

	mathWidth := 0.0
	holds := func(raw string, fontSize, reserved float64) {
		if raw == "" || !strings.Contains(raw, "$$") {
			return
		}
		lbl := LayoutLabel(raw, true, ctx.Measurer, fontSize, math.Inf(1), TextStyleNone, ctx.Icons, ctx.Math)
		for _, spans := range lbl.Lines {
			for _, span := range spans {
				if span.Math != nil {
					if span.Math.Width+reserved > mathWidth {
						mathWidth = span.Math.Width + reserved
					}
				}
			}
		}
	}

	for si := range model.Sections {
		sec := &model.Sections[si]
		countW := ctx.Measurer.Width(strconv.Itoa(len(sec.Items)), small, TextStyleNone)
		iconW := 0.0
		if hasIcon(sec.Node.Icon) {
			iconW = glyph + kanbanIconGap
		}
		holds(sec.Node.Label, size, 2.0*kanbanColPad+8.0+countW+12.0+iconW)
		for ii := range sec.Items {
			item := &sec.Items[ii]
			reserved := 2.0 * (kanbanColPad + kanbanCardPad)
			itemIconW := 0.0
			if hasIcon(item.Icon) {
				itemIconW = glyph + kanbanIconGap
			}
			holds(item.Label, small, reserved+itemIconW)
			holds(item.Ticket, small, reserved)
			holds(item.Assigned, small, reserved)
		}
	}

	baseCol := 200.0
	if hasSectionWidth {
		baseCol = sectionWidth
	}
	ownWidth := math.Max(baseCol, math.Ceil(mathWidth))

	room := math.Inf(1)
	if ctx.Options != nil && ctx.Options.MaxWidth != nil && *ctx.Options.MaxWidth > 0 {
		room = *ctx.Options.MaxWidth - 2.0*pad
	}
	count := len(model.Sections)
	fits := float64(count)*(ownWidth+kanbanColGap)-kanbanColGap <= room
	perRow := max(count, 1)
	if !fits {
		perRow = max(int(math.Floor((room+kanbanColGap)/(ownWidth+kanbanColGap))), 1)
	}
	columnWidth := ownWidth
	if !fits {
		divided := math.Min(math.Floor((room+kanbanColGap)/float64(perRow))-kanbanColGap, ownWidth*2.0)
		columnWidth = math.Max(math.Max(math.Min(ownWidth, room), divided), math.Ceil(mathWidth))
	}
	baseURL := ""
	if conf != nil {
		if v, ok := conf.Get("ticketBaseUrl"); ok {
			if s, ok := v.AsStr(); ok {
				baseURL = s
			}
		}
	}
	cardWidth := columnWidth - 2.0*kanbanColPad
	textWidth := cardWidth - 2.0*kanbanCardPad
	var links []LinkInfo

	titles := make([]Label, len(model.Sections))
	countWidths := make([]float64, len(model.Sections))
	cards := make([][]kanbanCard, len(model.Sections))
	headHeight := lineH
	bodyHeights := make([]float64, len(model.Sections))

	for si := range model.Sections {
		sec := &model.Sections[si]
		countW := ctx.Measurer.Width(strconv.Itoa(len(sec.Items)), small, TextStyleNone)
		reserved := countW + 12.0
		if hasIcon(sec.Node.Icon) {
			reserved += glyph + kanbanIconGap
		}
		titleLbl := kanbanFitLabel(sec.Node.Label, true, size, cardWidth-8.0-reserved, TextStyleBold, ctx)
		if titleLbl.Height > headHeight {
			headHeight = titleLbl.Height
		}
		countWidths[si] = countW
		titles[si] = titleLbl

		list := make([]kanbanCard, 0, len(sec.Items))
		h := 0.0
		for ii := range sec.Items {
			item := &sec.Items[ii]
			itemIconW := 0.0
			if hasIcon(item.Icon) {
				itemIconW = glyph + kanbanIconGap
			}
			lbl := kanbanFitLabel(item.Label, true, small, textWidth-itemIconW, TextStyleNone, ctx)
			ticket := kanbanFitLabel(item.Ticket, false, small, textWidth, TextStyleNone, ctx)
			assigned := kanbanFitLabel(item.Assigned, false, small, textWidth, TextStyleNone, ctx)
			meta := math.Max(ticket.Height, assigned.Height)
			if ticket.Width+assigned.Width+8.0 > textWidth {
				meta = ticket.Height + assigned.Height
			}
			cardH := 2.0*kanbanCardPad + math.Max(lbl.Height, smallLine)
			if meta > 0 {
				cardH += kanbanMetaGap + meta
			}
			list = append(list, kanbanCard{
				item:     item,
				label:    lbl,
				ticket:   ticket,
				assigned: assigned,
				meta:     meta,
				height:   cardH,
			})
			h += cardH + kanbanCardGap
		}
		cards[si] = list
		bodyHeights[si] = h
	}
	headHeight += 2.0 * kanbanColPad

	var rowHeights, rowTops []float64
	first := 0
	yAcc := 0.0
	for first < len(model.Sections) {
		tallest := kanbanCardGap
		end := min(len(model.Sections), first+perRow)
		for _, bh := range bodyHeights[first:end] {
			if bh > tallest {
				tallest = bh
			}
		}
		rowTops = append(rowTops, yAcc)
		rowHeights = append(rowHeights, headHeight+tallest)
		yAcc += headHeight + tallest + kanbanColGap
		first += perRow
	}
	boardHeight := 0.0
	if len(rowHeights) > 0 {
		boardHeight = rowTops[len(rowTops)-1] + rowHeights[len(rowHeights)-1]
	}

	title := TitleLabel(model.Title, ctx.Measurer, size, TitleRoom(ctx.Options))
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}
	cols := min(len(model.Sections), perRow)
	boardWidth := math.Max(0, float64(cols)*(columnWidth+kanbanColGap)-kanbanColGap)
	width := math.Max(boardWidth, title.Width)
	left := pad + (width-boardWidth)/2.0
	edge := columnWidth - kanbanColPad - 4.0

	rounded := ctx.Theme.RoundedStandalone()
	colLabelAttrs := fmt.Sprintf(` class="pele-cluster-label" font-weight="%s"`, ctx.Theme.HeadingWeight())
	ticketMuted := fmt.Sprintf(` class="pele-ticket" fill="%s"`, ctx.Theme.Muted())
	ticketLink := fmt.Sprintf(` class="pele-ticket" fill="%s"`, ctx.Theme.Accent())
	assignedAttrs := fmt.Sprintf(` class="pele-assigned" fill="%s"`, ctx.Theme.Muted())

	var out strings.Builder
	for index := range model.Sections {
		sec := &model.Sections[index]
		row := index / perRow
		var body strings.Builder
		body.WriteString(fmt.Sprintf(
			`<rect width="%s" height="%s" fill="%s"%s/>%s<text class="pele-count" %s text-anchor="end" font-size="%s" fill="%s">%d</text>`,
			Num(columnWidth),
			Num(rowHeights[row]),
			ctx.Theme.Surface(),
			rounded,
			kanbanTextBlock(&titles[index], kanbanColPad+4.0, kanbanColPad, colLabelAttrs, ctx, false),
			XYAttrs(edge, kanbanColPad+lineH/2.0+small*0.35),
			Num(small),
			ctx.Theme.Muted(),
			len(sec.Items),
		))
		if hasIcon(sec.Node.Icon) {
			body.WriteString(IconSVG(sec.Node.Icon, edge-countWidths[index]-kanbanIconGap-glyph, kanbanColPad+(lineH-glyph)/2.0, glyph, ctx.Icons))
		}

		y := headHeight
		for ci := range cards[index] {
			card := &cards[index][ci]
			item := card.item
			priority := strings.ToLower(strings.TrimSpace(item.Priority))
			prioColor := kanbanPriorityStroke(priority, ctx.Theme)
			var inner strings.Builder
			inner.WriteString(fmt.Sprintf(
				`<rect width="%s" height="%s" fill="%s" stroke="%s"%s/>`,
				Num(cardWidth), Num(card.height), ctx.Theme.Bg(), ctx.Theme.Border(), rounded,
			))
			if prioColor != "" {
				inner.WriteString(fmt.Sprintf(
					`<path class="pele-priority" d="M2.5,5V%s" fill="none" %s stroke-width="3" stroke-linecap="round"/>`,
					Num(card.height-5.0), prioColor,
				))
			}
			inner.WriteString(kanbanTextBlock(&card.label, kanbanCardPad, kanbanCardPad, ` class="pele-label"`, ctx, false))
			if hasIcon(item.Icon) {
				inner.WriteString(IconSVG(item.Icon, cardWidth-kanbanCardPad-glyph, kanbanCardPad+(smallLine-glyph)/2.0, glyph, ctx.Icons))
			}
			bottom := card.height - kanbanCardPad
			if item.Ticket != "" {
				top := bottom - card.meta
				href := ""
				if baseURL != "" {
					replaced := strings.Replace(baseURL, "#TICKET#", item.Ticket, 1)
					sanitized := SafeURL(replaced)
					if u, ok := LinkURL(sanitized, ctx.Options); ok {
						href = u
					}
				}
				if href != "" {
					inner.WriteString(fmt.Sprintf(`<a href="%s" target="_blank"%s>%s</a>`,
						Esc(href), RelAttr(ctx.Options), kanbanTextBlock(&card.ticket, kanbanCardPad, top, ticketLink, ctx, false)))
					links = append(links, LinkInfo{ID: item.ID, Href: href, Internal: false})
				} else {
					inner.WriteString(kanbanTextBlock(&card.ticket, kanbanCardPad, top, ticketMuted, ctx, false))
				}
			}
			if item.Assigned != "" {
				inner.WriteString(kanbanTextBlock(&card.assigned, cardWidth-kanbanCardPad, bottom-card.assigned.Height, assignedAttrs, ctx, true))
			}
			prioCls := ""
			if prioColor != "" {
				prioCls = " pele-priority-" + strings.ReplaceAll(priority, " ", "-")
			}
			extraCls := ClassNames(item.CSSClasses)
			body.WriteString(fmt.Sprintf(
				`<g class="pele-node pele-card%s%s" data-id="%s" %s font-size="%s">%s</g>`,
				prioCls, extraCls, EscText(item.ID), TranslateAttr(kanbanColPad, y), Num(small), inner.String(),
			))
			y += card.height + kanbanCardGap
		}

		secCls := ClassNames(sec.Node.CSSClasses)
		out.WriteString(fmt.Sprintf(
			`<g class="pele-cluster pele-column%s" data-id="%s" %s>%s</g>`,
			secCls, EscText(sec.Node.ID),
			TranslateAttr(left+float64(index%perRow)*(columnWidth+kanbanColGap), pad+titleHeight+rowTops[row]),
			body.String(),
		))
	}

	totalWidth := math.Ceil(width + 2.0*pad)
	totalHeight := math.Ceil(boardHeight + titleHeight + 2.0*pad)
	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	content := LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons) + out.String()
	return ctx.Finish("kanban", totalWidth, totalHeight, size, Accessible{}, content, links)
}
