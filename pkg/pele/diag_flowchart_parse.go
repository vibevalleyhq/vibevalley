package pele

import (
	"fmt"
	"strconv"
	"strings"
)

// --- Flowchart Parser ---

func parseFlowchart(src string, ctx *ParseContext, dt DiagramType) (*FlowDb, *PeleError) {
	db := NewFlowDb(dt, ctx.MaxEdges, ctx.Config.Flowchart.InheritDir)
	if ctx.Title != "" {
		db.Title = ctx.Title
	}

	lines := splitFlowStatements(src)
	if len(lines) == 0 {
		return nil, SyntaxError(dt, src, 0, "Empty diagram", false, ctx.Origin)
	}

	headerIdx := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "" || strings.HasPrefix(t, "%%") {
			continue
		}
		headerIdx = i
		break
	}
	if headerIdx < 0 {
		return nil, SyntaxError(dt, src, 0, "Missing diagram header", false, ctx.Origin)
	}

	header := strings.TrimSpace(lines[headerIdx])
	headerFields := strings.Fields(header)
	if len(headerFields) >= 2 {
		dir := normalizeFlowDir(headerFields[1])
		if dir != "" {
			db.Direction = dir
		}
	}

	var sgStack []*FlowSubgraph
	sgAutoIdx := 0

	for li := headerIdx + 1; li < len(lines); li++ {
		raw := lines[li]
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		// Accessibility directives
		if strings.HasPrefix(line, "accTitle") {
			if v := AccTitleValue(line); v != "" {
				db.AccTitle = v
			}
			continue
		}
		if strings.HasPrefix(line, "accDescr") {
			if strings.Contains(line, "{") && !strings.Contains(line, "}") {
				var accBuf strings.Builder
				accBuf.WriteString(line)
				for li+1 < len(lines) {
					li++
					accBuf.WriteByte('\n')
					accBuf.WriteString(lines[li])
					if strings.Contains(lines[li], "}") {
						break
					}
				}
				if v := AccDescrValue(accBuf.String()); v != "" {
					db.AccDescr = v
				}
			} else if v := AccDescrValue(line); v != "" {
				db.AccDescr = v
			}
			continue
		}
		// Direction statement inside subgraph or root
		if rest, ok := cutKeyword(line, "direction"); ok {
			if dir := normalizeFlowDir(strings.TrimSpace(rest)); dir != "" {
				if len(sgStack) > 0 {
					sgStack[len(sgStack)-1].Dir = dir
				} else {
					db.Direction = dir
				}
			}
			continue
		}
		// Subgraph opening
		if rest, ok := cutKeyword(line, "subgraph"); ok {
			sgID, sgTitle := parseSubgraphHeader(strings.TrimSpace(rest), &sgAutoIdx)
			sg := &FlowSubgraph{
				ID:        sgID,
				Title:     sgTitle,
				LabelType: FlowLabelText,
			}
			if len(sgStack) > 0 {
				sg.ParentID = sgStack[len(sgStack)-1].ID
			}
			db.Subgraphs = append(db.Subgraphs, sg)
			db.SubgraphByID[sgID] = sg
			sgStack = append(sgStack, sg)
			continue
		}
		if strings.EqualFold(line, "end") {
			if len(sgStack) > 0 {
				sgStack = sgStack[:len(sgStack)-1]
			}
			continue
		}
		// classDef
		if rest, ok := cutKeyword(line, "classDef"); ok {
			parseClassDef(strings.TrimSpace(rest), db)
			continue
		}
		// class a,b cls
		if rest, ok := cutKeyword(line, "class"); ok {
			parseClassAssign(strings.TrimSpace(rest), db)
			continue
		}
		// style id prop:val,...
		if rest, ok := cutKeyword(line, "style"); ok {
			parseStyleStmt(strings.TrimSpace(rest), db)
			continue
		}
		// linkStyle
		if rest, ok := cutKeyword(line, "linkStyle"); ok {
			parseLinkStyleStmt(strings.TrimSpace(rest), db)
			continue
		}
		// click
		if rest, ok := cutKeyword(line, "click"); ok {
			parseClickStmt(strings.TrimSpace(rest), db)
			continue
		}

		// Node / Edge statement (may span chained edges & `&` parallel groups)
		if err := parseFlowEdgeOrNodeLine(line, db, sgStack, dt); err != nil {
			return nil, err
		}
	}

	return db, nil
}

func splitFlowStatements(src string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	quoteChar := byte(0)
	braceDepth := 0
	bracketDepth := 0
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inQuote {
			cur.WriteByte(c)
			if c == '\\' && i+1 < len(src) {
				i++
				cur.WriteByte(src[i])
			} else if c == quoteChar {
				inQuote = false
			}
			continue
		}
		if c == '"' || c == '`' {
			inQuote = true
			quoteChar = c
			cur.WriteByte(c)
			continue
		}
		if c == '{' {
			braceDepth++
			cur.WriteByte(c)
			continue
		}
		if c == '}' {
			if braceDepth > 0 {
				braceDepth--
			}
			cur.WriteByte(c)
			continue
		}
		if c == '[' {
			bracketDepth++
			cur.WriteByte(c)
			continue
		}
		if c == ']' {
			if bracketDepth > 0 {
				bracketDepth--
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\n' && braceDepth == 0 {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		if c == ';' && braceDepth == 0 && bracketDepth == 0 {
			// Check if inside style/classDef/linkStyle — those use commas or semicolons; keep semicolons inside style lines
			trimmed := strings.TrimSpace(cur.String())
			if strings.HasPrefix(trimmed, "style ") || strings.HasPrefix(trimmed, "classDef ") || strings.HasPrefix(trimmed, "linkStyle ") {
				cur.WriteByte(c)
				continue
			}
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}

func cutKeyword(line, kw string) (string, bool) {
	if !strings.HasPrefix(line, kw) {
		return "", false
	}
	if len(line) == len(kw) {
		return "", true
	}
	next := line[len(kw)]
	if next == ' ' || next == '\t' {
		return line[len(kw)+1:], true
	}
	return "", false
}

func normalizeFlowDir(s string) string {
	switch strings.ToUpper(strings.TrimSpace(s)) {
	case "TB", "TD":
		return "TB"
	case "BT":
		return "BT"
	case "LR":
		return "LR"
	case "RL":
		return "RL"
	default:
		return ""
	}
}

func parseSubgraphHeader(rest string, autoIdx *int) (string, string) {
	if rest == "" {
		*autoIdx++
		id := fmt.Sprintf("subGraph%d", *autoIdx)
		return id, ""
	}
	// Pattern: id [Title] or id["Title"]
	if idx := strings.IndexByte(rest, '['); idx > 0 && strings.HasSuffix(rest, "]") {
		id := strings.TrimSpace(rest[:idx])
		title := unquoteFlowText(strings.TrimSpace(rest[idx+1 : len(rest)-1]))
		return id, title
	}
	// Quoted title only: subgraph "My Title"
	if strings.HasPrefix(rest, "\"") && strings.HasSuffix(rest, "\"") && len(rest) >= 2 {
		title := unquoteFlowText(rest)
		return title, title
	}
	// Single identifier or title
	fields := strings.Fields(rest)
	if len(fields) == 1 {
		return fields[0], fields[0]
	}
	return rest, rest
}

func parseClassDef(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	names := strings.Split(strings.TrimSpace(rest[:idx]), ",")
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		cd, ok := db.ClassDefs[name]
		if !ok {
			cd = &FlowClassDef{ID: name}
			db.ClassDefs[name] = cd
		}
		cd.Styles = append(cd.Styles, styles...)
	}
}

func parseClassAssign(rest string, db *FlowDb) {
	idx := strings.LastIndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	nodeIDs := strings.Split(strings.TrimSpace(rest[:idx]), ",")
	className := strings.TrimSpace(rest[idx+1:])
	if className == "" {
		return
	}
	for _, id := range nodeIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if sg, ok := db.SubgraphByID[id]; ok {
			sg.Classes = append(sg.Classes, className)
			continue
		}
		n := db.ensureNode(id)
		n.Classes = append(n.Classes, className)
	}
}

func parseStyleStmt(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	id := strings.TrimSpace(rest[:idx])
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	if sg, ok := db.SubgraphByID[id]; ok {
		sg.Styles = append(sg.Styles, styles...)
		return
	}
	n := db.ensureNode(id)
	n.Styles = append(n.Styles, styles...)
}

func parseLinkStyleStmt(rest string, db *FlowDb) {
	idx := strings.IndexAny(rest, " \t")
	if idx <= 0 {
		return
	}
	target := strings.TrimSpace(rest[:idx])
	styles := splitStyleDecls(strings.TrimSpace(rest[idx+1:]))
	if strings.EqualFold(target, "default") {
		db.DefaultLinkStyle = append(db.DefaultLinkStyle, styles...)
		return
	}
	for part := range strings.SplitSeq(target, ",") {
		if n, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && n >= 0 {
			db.LinkStyles[n] = append(db.LinkStyles[n], styles...)
		}
	}
}

func parseClickStmt(rest string, db *FlowDb) {
	// click nodeId "url" "tooltip" _blank
	// click nodeId href "url" "tooltip" _blank
	tokens := splitClickTokens(rest)
	if len(tokens) < 2 {
		return
	}
	nodeID := tokens[0]
	n := db.ensureNode(nodeID)
	i := 1
	if i < len(tokens) && strings.EqualFold(tokens[i], "href") {
		i++
	} else if i < len(tokens) && (strings.EqualFold(tokens[i], "call") || !strings.HasPrefix(tokens[i], "\"")) {
		// Callback click handler without URL; optional tooltip follows.
		if strings.EqualFold(tokens[i], "call") {
			i += 2
		} else {
			i++
		}
		if i < len(tokens) && strings.HasPrefix(tokens[i], "\"") {
			n.Tooltip = unquoteFlowText(tokens[i])
		}
		return
	}
	if i < len(tokens) {
		n.Link = SafeURL(unquoteFlowText(tokens[i]))
		i++
	}
	if i < len(tokens) && strings.HasPrefix(tokens[i], "\"") {
		n.Tooltip = unquoteFlowText(tokens[i])
		i++
	}
	if i < len(tokens) && strings.HasPrefix(tokens[i], "_") {
		n.LinkTarget = tokens[i]
	}
}

func splitClickTokens(s string) []string {
	var out []string
	i := 0
	for i < len(s) {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= len(s) {
			break
		}
		if s[i] == '"' {
			start := i
			i++
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) {
					i += 2
					continue
				}
				if s[i] == '"' {
					i++
					break
				}
				i++
			}
			out = append(out, s[start:i])
		} else {
			start := i
			for i < len(s) && s[i] != ' ' && s[i] != '\t' {
				i++
			}
			out = append(out, s[start:i])
		}
	}
	return out
}

func splitStyleDecls(s string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			depth++
			cur.WriteByte(c)
		} else if c == ')' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
		} else if (c == ',' || c == ';') && depth == 0 {
			if t := strings.TrimSpace(cur.String()); t != "" {
				out = append(out, t)
			}
			cur.Reset()
		} else {
			cur.WriteByte(c)
		}
	}
	if t := strings.TrimSpace(cur.String()); t != "" {
		out = append(out, t)
	}
	return out
}
