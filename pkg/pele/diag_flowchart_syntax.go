package pele

import (
	"fmt"
	"strings"
)

type parsedArrow struct {
	id         string
	arrowStart string
	arrowEnd   string
	thickness  string
	minLen     int32
	label      string
	labelType  FlowLabelType
	endIdx     int
}

func parseFlowEdgeOrNodeLine(line string, db *FlowDb, sgStack []*FlowSubgraph, dt DiagramType) *PeleError {
	pos := 0
	leftIDs, nextPos := parseFlowNodeGroup(line, pos, db, sgStack)
	if len(leftIDs) == 0 {
		return nil
	}
	pos = nextPos
	for {
		pos = skipFlowWS(line, pos)
		if pos >= len(line) {
			break
		}
		arr, ok := scanFlowArrow(line, pos)
		if !ok {
			break
		}
		pos = skipFlowWS(line, arr.endIdx)
		// Optional pipe label: -->|label|
		if pos < len(line) && line[pos] == '|' {
			if closeRel := strings.IndexByte(line[pos+1:], '|'); closeRel >= 0 {
				lbl, lt := decodeFlowLabel(strings.TrimSpace(line[pos+1 : pos+1+closeRel]))
				arr.label = lbl
				arr.labelType = lt
				pos = skipFlowWS(line, pos+1+closeRel+1)
			}
		}
		rightIDs, nextPos := parseFlowNodeGroup(line, pos, db, sgStack)
		if len(rightIDs) == 0 {
			break
		}
		for _, srcID := range leftIDs {
			for _, dstID := range rightIDs {
				if len(db.Edges) >= db.MaxEdges {
					return NewPeleError(fmt.Sprintf("Maximum number of edges (%d) exceeded.", db.MaxEdges), ErrorLimit).WithDiagramType(dt)
				}
				edgeID := arr.id
				userID := edgeID != ""
				if edgeID == "" {
					edgeID = fmt.Sprintf("L_%s_%s_%d", srcID, dstID, len(db.Edges))
				}
				db.Edges = append(db.Edges, &FlowEdge{
					ID:              edgeID,
					Start:           srcID,
					End:             dstID,
					ArrowStart:      arr.arrowStart,
					ArrowEnd:        arr.arrowEnd,
					Text:            arr.label,
					LabelType:       arr.labelType,
					Thickness:       arr.thickness,
					MinLen:          arr.minLen,
					IsUserDefinedID: userID,
				})
			}
		}
		leftIDs = rightIDs
		pos = nextPos
	}
	return nil
}

func skipFlowWS(s string, p int) int {
	for p < len(s) && (s[p] == ' ' || s[p] == '\t') {
		p++
	}
	return p
}

func parseFlowNodeGroup(line string, pos int, db *FlowDb, sgStack []*FlowSubgraph) ([]string, int) {
	var ids []string
	for {
		pos = skipFlowWS(line, pos)
		if pos >= len(line) {
			break
		}
		id, nextPos, ok := parseFlowNodeAtom(line, pos, db, sgStack)
		if !ok {
			break
		}
		ids = append(ids, id)
		pos = skipFlowWS(line, nextPos)
		if pos < len(line) && line[pos] == '&' {
			pos++
			continue
		}
		break
	}
	return ids, pos
}

func parseFlowNodeAtom(line string, pos int, db *FlowDb, sgStack []*FlowSubgraph) (string, int, bool) {
	start := pos
	for pos < len(line) {
		c := line[pos]
		if c == ' ' || c == '\t' || c == '[' || c == '(' || c == '{' || c == '>' ||
			c == '&' || c == ';' || c == ':' || c == '@' || c == '|' || c == '<' {
			break
		}
		// Stop before arrow sequences (`--`, `==`, `-.`, `~~`, `o-`, `x-`).
		if pos > start && ((c == '-' && pos+1 < len(line) && (line[pos+1] == '-' || line[pos+1] == '.' || line[pos+1] == '>')) ||
			(c == '=' && pos+1 < len(line) && line[pos+1] == '=') ||
			(c == '~' && pos+1 < len(line) && line[pos+1] == '~')) {
			break
		}
		pos++
	}
	if pos == start {
		return "", start, false
	}
	id := line[start:pos]
	// Edge ID prefix like `e1@-->` should not be consumed as a node atom if immediately followed by `@` + arrow.
	if pos < len(line) && line[pos] == '@' && (pos+1 >= len(line) || line[pos+1] != '{') {
		return "", start, false
	}

	node := db.ensureNode(id)
	db.addNodeToActiveSubgraph(id, sgStack)

	// Optional shape & label bracket immediately following ID
	if pos < len(line) {
		if shape, label, lt, endPos, ok := scanFlowNodeShape(line, pos); ok {
			node.ShapeType = shape
			node.Text = label
			node.HasText = true
			node.LabelType = lt
			pos = endPos
		} else if strings.HasPrefix(line[pos:], "@{") {
			if endPos, ok := applyFlowNodeMetadata(line, pos, node); ok {
				pos = endPos
			}
		}
	}

	// Optional :::className suffix
	if strings.HasPrefix(line[pos:], ":::") {
		cStart := pos + 3
		cEnd := cStart
		for cEnd < len(line) && (IsWord(rune(line[cEnd])) || line[cEnd] == '-' || line[cEnd] == ',') {
			cEnd++
		}
		for cls := range strings.SplitSeq(line[cStart:cEnd], ",") {
			if cls = strings.TrimSpace(cls); cls != "" {
				node.Classes = append(node.Classes, cls)
			}
		}
		pos = cEnd
	}
	return id, pos, true
}

func scanFlowNodeShape(s string, pos int) (string, string, FlowLabelType, int, bool) {
	type delim struct {
		open  string
		close string
		shape string
	}
	delims := []delim{
		{"(((", ")))", "dbl-circ"},
		{"((", "))", "circle"},
		{"([", "])", "stadium"},
		{"[[", "]]", "fr-rect"},
		{"[(", ")]", "cyl"},
		{"{{", "}}", "hex"},
		{"[/", "/]", "lean-r"},
		{"[\\", "\\]", "lean-l"},
		{"[/", "\\]", "trap-b"},
		{"[\\", "/]", "trap-t"},
		{"[", "]", "rect"},
		{"(", ")", "rounded"},
		{"{", "}", "diam"},
		{">", "]", "odd"},
	}
	for _, d := range delims {
		if !strings.HasPrefix(s[pos:], d.open) {
			continue
		}
		innerStart := pos + len(d.open)
		// Find matching close, respecting quotes and nested parens/brackets.
		closeIdx := findMatchingFlowClose(s, innerStart, d.open, d.close)
		if closeIdx < 0 {
			continue
		}
		raw := strings.TrimSpace(s[innerStart:closeIdx])
		lbl, lt := decodeFlowLabel(raw)
		return d.shape, lbl, lt, closeIdx + len(d.close), true
	}
	return "", "", FlowLabelText, pos, false
}

func findMatchingFlowClose(s string, start int, open, close string) int {
	inQuote := false
	var q byte
	depth := 1
	openLast := open[len(open)-1]
	closeFirst := close[0]
	for i := start; i < len(s); i++ {
		c := s[i]
		if inQuote {
			if c == '\\' && i+1 < len(s) {
				i++
				continue
			}
			if c == q {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '`' {
			inQuote = true
			q = c
			continue
		}
		if strings.HasPrefix(s[i:], close) {
			depth--
			if depth == 0 {
				return i
			}
		}
		if openLast != closeFirst && c == openLast && len(open) == 1 {
			depth++
		}
	}
	return -1
}

func applyFlowNodeMetadata(line string, pos int, node *FlowNode) (int, bool) {
	// Starts with "@{"
	depth := 0
	inQuote := false
	var q byte
	end := -1
	for i := pos + 1; i < len(line); i++ {
		c := line[i]
		if inQuote {
			if c == '\\' && i+1 < len(line) {
				i++
				continue
			}
			if c == q {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '\'' {
			inQuote = true
			q = c
			continue
		}
		if c == '{' {
			depth++
		} else if c == '}' {
			depth--
			if depth == 0 {
				end = i + 1
				break
			}
		}
	}
	if end < 0 {
		return pos, false
	}
	val, err := ParseYAML(line[pos+1 : end])
	if err != nil {
		return end, true
	}
	m, ok := val.AsMap()
	if !ok {
		return end, true
	}
	if s, ok := getMapStr(m, "shape"); ok {
		node.ShapeType = CanonicalFlowShape(s)
	}
	if s, ok := getMapStr(m, "label"); ok {
		lbl, lt := decodeFlowLabel(s)
		node.Text = lbl
		node.HasText = true
		node.LabelType = lt
	}
	if s, ok := getMapStr(m, "icon"); ok {
		node.Icon = s
		if node.ShapeType == "rect" {
			node.ShapeType = "icon"
		}
	}
	if s, ok := getMapStr(m, "form"); ok {
		node.Form = s
		switch s {
		case "circle":
			node.ShapeType = "iconCircle"
		case "rounded":
			node.ShapeType = "iconRounded"
		case "square":
			node.ShapeType = "iconSquare"
		}
	}
	if s, ok := getMapStr(m, "pos"); ok {
		node.Pos = s
	}
	if s, ok := getMapStr(m, "img"); ok {
		node.Img = s
	}
	if s, ok := getMapStr(m, "constraint"); ok {
		node.Constraint = s
	}
	if f, ok := getMapFloat(m, "w"); ok {
		node.AssetWidth = &f
	}
	if f, ok := getMapFloat(m, "h"); ok {
		node.AssetHeight = &f
	}
	return end, true
}

func decodeFlowLabel(raw string) (string, FlowLabelType) {
	if strings.HasPrefix(raw, "\"`") && strings.HasSuffix(raw, "`\"") && len(raw) >= 4 {
		return raw[2 : len(raw)-2], FlowLabelMarkdown
	}
	if strings.HasPrefix(raw, "\"") && strings.HasSuffix(raw, "\"") && len(raw) >= 2 {
		return unquoteFlowText(raw), FlowLabelString
	}
	return raw, FlowLabelText
}

func unquoteFlowText(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return strings.ReplaceAll(s[1:len(s)-1], `\"`, `"`)
	}
	return s
}

func scanFlowArrow(line string, pos int) (parsedArrow, bool) {
	arr := parsedArrow{thickness: "normal", minLen: 1}
	p := pos

	// Optional edge ID prefix: `e1@-->`
	if idEnd := p; idEnd < len(line) && IsWord(rune(line[idEnd])) {
		for idEnd < len(line) && (IsWord(rune(line[idEnd])) || line[idEnd] == '-') {
			idEnd++
		}
		if idEnd < len(line) && line[idEnd] == '@' && (idEnd+1 >= len(line) || line[idEnd+1] != '{') {
			arr.id = line[p:idEnd]
			p = idEnd + 1
		}
	}

	if p >= len(line) {
		return arr, false
	}

	// Invisible link: ~~~
	if strings.HasPrefix(line[p:], "~~~") {
		j := p
		for j < len(line) && line[j] == '~' {
			j++
		}
		arr.thickness = "invisible"
		arr.minLen = max(int32(j-p-2), 1)
		arr.endIdx = j
		return arr, true
	}

	// Optional start marker: <, o, x
	switch line[p] {
	case '<':
		arr.arrowStart = "arrow_point"
		p++
	case 'o':
		if p+1 < len(line) && (line[p+1] == '-' || line[p+1] == '=') {
			arr.arrowStart = "arrow_circle"
			p++
		}
	case 'x':
		if p+1 < len(line) && (line[p+1] == '-' || line[p+1] == '=') {
			arr.arrowStart = "arrow_cross"
			p++
		}
	}

	if p >= len(line) {
		return arr, false
	}

	// Dotted arrow: -.- / -.-> / -. text .-> / -. text .-
	if strings.HasPrefix(line[p:], "-.") {
		arr.thickness = "dotted"
		j := p + 2
		// Inline label: -. text .-> or -. text .-
		if j < len(line) && line[j] != '-' && line[j] != '.' && line[j] != '>' {
			dotRel := strings.Index(line[j:], ".-")
			if dotRel < 0 {
				return arr, false
			}
			lbl, lt := decodeFlowLabel(strings.TrimSpace(line[j : j+dotRel]))
			arr.label = lbl
			arr.labelType = lt
			j = j + dotRel + 2
		} else {
			for j < len(line) && (line[j] == '.' || line[j] == '-') {
				j++
			}
		}
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
			}
		}
		arr.endIdx = j
		return arr, true
	}

	// Thick arrow: ==>, ===, == text ==>
	if strings.HasPrefix(line[p:], "==") {
		arr.thickness = "thick"
		j := p
		for j < len(line) && line[j] == '=' {
			j++
		}
		stemLen := j - p
		// Inline label: == text ==> or == text ===
		if j < len(line) && line[j] != '>' && line[j] != 'o' && line[j] != 'x' && stemLen == 2 {
			eqRel := strings.Index(line[j:], "==")
			if eqRel >= 0 && !strings.ContainsAny(line[j:j+eqRel], "[](){}") {
				lbl, lt := decodeFlowLabel(strings.TrimSpace(line[j : j+eqRel]))
				arr.label = lbl
				arr.labelType = lt
				j = j + eqRel
				for j < len(line) && line[j] == '=' {
					j++
				}
			}
		}
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
			}
		}
		if stemLen >= 3 {
			arr.minLen = int32(stemLen - 1)
		}
		arr.endIdx = j
		return arr, true
	}

	// Normal arrow: -->, ---, --o, --x, -- text -->, -- text ---
	if strings.HasPrefix(line[p:], "--") {
		j := p
		for j < len(line) && line[j] == '-' {
			j++
		}
		stemLen := j - p
		// Check for inline text `-- text -->` or `-- text ---`
		if j < len(line) && line[j] != '>' && line[j] != 'o' && line[j] != 'x' && stemLen == 2 && line[j] == ' ' {
			if dashRel := strings.Index(line[j:], "--"); dashRel > 0 {
				candidate := strings.TrimSpace(line[j : j+dashRel])
				if candidate != "" && !strings.Contains(candidate, "-->") {
					lbl, lt := decodeFlowLabel(candidate)
					arr.label = lbl
					arr.labelType = lt
					j = j + dashRel
					for j < len(line) && line[j] == '-' {
						j++
					}
				}
			}
		}
		hasEnd := false
		if j < len(line) {
			switch line[j] {
			case '>':
				arr.arrowEnd = "arrow_point"
				j++
				hasEnd = true
			case 'o':
				arr.arrowEnd = "arrow_circle"
				j++
				hasEnd = true
			case 'x':
				arr.arrowEnd = "arrow_cross"
				j++
				hasEnd = true
			}
		}
		if !hasEnd && stemLen < 3 && arr.label == "" && arr.arrowStart == "" {
			return arr, false
		}
		if stemLen >= 3 {
			if hasEnd {
				arr.minLen = int32(stemLen - 1)
			} else {
				arr.minLen = int32(stemLen - 2)
			}
			if arr.minLen < 1 {
				arr.minLen = 1
			}
		}
		arr.endIdx = j
		return arr, true
	}

	return arr, false
}
