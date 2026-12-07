package pele

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

type TreeNodeType uint8

const (
	TreeNodeFile TreeNodeType = iota
	TreeNodeDirectory
)

type TreeNode struct {
	ID          int
	Level       int
	Name        string
	NodeType    TreeNodeType
	Icon        string
	HasIcon     bool
	CSSClass    string
	Description string
	Children    []*TreeNode
}

type TreeViewModel struct {
	Title    string
	AccTitle string
	AccDescr string
	Root     *TreeNode
	Count    int
}

func (m *TreeViewModel) DiagramType() DiagramType { return DiagramTreeView }

// --- Box-drawing preprocessor ---

const (
	tvIndentUnit  = "    "
	tvBuiltinPack = "mermaid-treeview"
	tvFolderGlyph = "M3 6.5A1.5 1.5 0 0 1 4.5 5h4.6l2.4 2.5h8A1.5 1.5 0 0 1 21 9v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 18z"
	tvFileGlyph   = "M6.5 3h7L19 8.5v11a1.5 1.5 0 0 1-1.5 1.5h-11A1.5 1.5 0 0 1 5 19.5v-15A1.5 1.5 0 0 1 6.5 3zM13.5 3v5.5H19"
)

func tvIsBoxChar(c rune) bool {
	switch c {
	case '─', '━', '│', '┃', '└', '┗', '├', '┣':
		return true
	}
	return false
}

func tvIsBranchChar(c rune) bool {
	switch c {
	case '└', '┗', '├', '┣':
		return true
	}
	return false
}

func tvIsDashChar(c rune) bool {
	return c == '─' || c == '━'
}

func tvIsDecorationOnly(line string) bool {
	if line == "" {
		return false
	}
	for _, c := range line {
		if !IsSpace(c) && c != '│' && c != '┃' {
			return false
		}
	}
	return true
}

func tvIsBoxOnly(line string) bool {
	if line == "" {
		return false
	}
	for _, c := range line {
		if !IsSpace(c) && !tvIsBoxChar(c) {
			return false
		}
	}
	return true
}

func tvIsCommentLine(line string) bool {
	return strings.HasPrefix(strings.TrimLeftFunc(line, IsSpace), "%%")
}

func tvIsMetadataLine(line string) bool {
	rest := strings.TrimLeftFunc(line, IsSpace)
	if after, ok := strings.CutPrefix(rest, "title"); ok {
		return len(after) > 0 && (after[0] == ' ' || after[0] == '\t')
	}
	if after, ok := strings.CutPrefix(rest, "accTitle"); ok {
		return strings.HasPrefix(strings.TrimLeft(after, " \t"), ":")
	}
	if after, ok := strings.CutPrefix(rest, "accDescr"); ok {
		t := strings.TrimLeft(after, " \t")
		return strings.HasPrefix(t, ":") || strings.HasPrefix(t, "{")
	}
	return false
}

type tvColumnMap struct {
	originalLine string
	posChars     int
	indentLen    int
}

func tvBeforeTabs(line string, at int) int {
	i := 0
	n := 0
	for _, ch := range line {
		if n >= at {
			break
		}
		if ch == '\t' {
			n += 4
		} else {
			n++
		}
		i++
	}
	return i
}

func (c tvColumnMap) mapCol(atChars int) int {
	sub := atChars - c.indentLen
	if sub < 0 {
		sub = 0
	}
	return tvBeforeTabs(c.originalLine, c.posChars+sub)
}

type tvPreprocessResult struct {
	text    string
	lineMap map[int]int
	columns map[int]tvColumnMap
}

func tvFindBranchChar(line string) (int, int, bool) {
	charIdx := 0
	for byteIdx, ch := range line {
		if tvIsBranchChar(ch) {
			return charIdx, byteIdx, true
		}
		charIdx++
	}
	return 0, 0, false
}

func tvInferSegmentWidth(contentLines []string) int {
	for _, line := range contentLines {
		if charIdx, _, ok := tvFindBranchChar(line); ok && charIdx > 0 {
			return charIdx
		}
	}
	return 4
}

func tvLineStart(text string, line int) int {
	at := 0
	for i := 1; i < line; i++ {
		rel := strings.IndexByte(text[at:], '\n')
		if rel < 0 {
			return len(text)
		}
		at += rel + 1
	}
	return at
}

func tvCharToByteOffset(text string, lineByteStart, charCol int) int {
	rest := text[lineByteStart:]
	idx := 0
	for byteRel := range rest {
		if idx == charCol {
			return lineByteStart + byteRel
		}
		idx++
	}
	return len(text)
}

func tvRemapErrorLines(message string, lineMap map[int]int) string {
	var out strings.Builder
	out.Grow(len(message))
	n := len(message)
	i := 0
	for i < n {
		wordBefore := i == 0 || !(spIsASCIIAlnum(message[i-1]) || message[i-1] == '_')
		if wordBefore && i+4 <= n && strings.EqualFold(message[i:i+4], "line") {
			j := i + 4
			for j < n && (message[j] == ' ' || message[j] == '\t' || message[j] == '\n' || message[j] == '\r') {
				j++
			}
			if j > i+4 && j < n && message[j] >= '0' && message[j] <= '9' {
				numStart := j
				for j < n && message[j] >= '0' && message[j] <= '9' {
					j++
				}
				wordAfter := j == n || !(spIsASCIIAlnum(message[j]) || message[j] == '_')
				if wordAfter {
					if parsed, err := strconv.Atoi(message[numStart:j]); err == nil {
						if orig, ok := lineMap[parsed]; ok {
							out.WriteString(fmt.Sprintf("line %d", orig))
							i = j
							continue
						}
					}
				}
			}
		}
		r, sz := utf8.DecodeRuneInString(message[i:])
		out.WriteRune(r)
		i += sz
	}
	return out.String()
}

func tvFailBox(input string, index int, message string, origin *SourceMap) *PeleError {
	loc := Locate(input, tvLineStart(input, index+1), origin)
	err := NewPeleError(fmt.Sprintf("Line %d: %s", loc.Line, message), ErrorSyntax).WithDiagramType(DiagramTreeView)
	err.Line = loc.Line
	return err
}

func tvPreprocessBoxDrawing(input string, origin *SourceMap) (tvPreprocessResult, *PeleError) {
	lineMap := make(map[int]int)
	columns := make(map[int]tvColumnMap)
	hasBox := false
	for _, c := range input {
		if tvIsBoxChar(c) {
			hasBox = true
			break
		}
	}
	if !hasBox {
		return tvPreprocessResult{text: input, lineMap: lineMap, columns: columns}, nil
	}
	lines := strings.Split(input, "\n")
	keywordIdx := -1
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if t == "treeView-beta" || t == "treeView" {
			keywordIdx = i
			break
		}
	}
	if keywordIdx < 0 {
		return tvPreprocessResult{text: input, lineMap: lineMap, columns: columns}, nil
	}

	passes := func(line string) bool {
		return strings.TrimSpace(line) == "" || tvIsCommentLine(line) || tvIsMetadataLine(line)
	}

	var contentLines []string
	anyContentBox := false
	for _, line := range lines[keywordIdx+1:] {
		if passes(line) || tvIsDecorationOnly(line) {
			continue
		}
		norm := strings.ReplaceAll(line, "\t", "    ")
		for _, c := range norm {
			if tvIsBoxChar(c) {
				anyContentBox = true
				break
			}
		}
		contentLines = append(contentLines, norm)
	}
	if !anyContentBox {
		return tvPreprocessResult{text: input, lineMap: lineMap, columns: columns}, nil
	}

	segWidth := tvInferSegmentWidth(contentLines)
	var out []string
	for i := 0; i <= keywordIdx; i++ {
		out = append(out, lines[i])
		lineMap[len(out)] = i + 1
	}

	for i := keywordIdx + 1; i < len(lines); i++ {
		line := lines[i]
		if passes(line) {
			out = append(out, line)
			lineMap[len(out)] = i + 1
			continue
		}
		if tvIsDecorationOnly(line) {
			continue
		}
		normalized := strings.ReplaceAll(line, "\t", "    ")
		if branchChars, branchBytes, ok := tvFindBranchChar(normalized); ok {
			depth := int(math.Round(float64(branchChars)/float64(segWidth))) + 1
			_, brSz := utf8.DecodeRuneInString(normalized[branchBytes:])
			posBytes := branchBytes + brSz
			posChars := branchChars + 1
			for posBytes < len(normalized) {
				ch, sz := utf8.DecodeRuneInString(normalized[posBytes:])
				if tvIsDashChar(ch) {
					posBytes += sz
					posChars++
				} else {
					break
				}
			}
			for posBytes < len(normalized) && normalized[posBytes] == ' ' {
				posBytes++
				posChars++
			}
			content := strings.TrimRightFunc(normalized[posBytes:], IsSpace)
			if content == "" {
				return tvPreprocessResult{}, tvFailBox(input, i, "Empty node — expected a filename or directory name after the box-drawing prefix", origin)
			}
			indent := strings.Repeat(tvIndentUnit, depth)
			out = append(out, indent+content)
			outLine := len(out)
			lineMap[outLine] = i + 1
			columns[outLine] = tvColumnMap{
				originalLine: line,
				posChars:     posChars,
				indentLen:    len(indent),
			}
		} else if tvIsBoxOnly(normalized) {
			continue
		} else {
			lineHasBox := false
			for _, c := range normalized {
				if tvIsBoxChar(c) {
					lineHasBox = true
					break
				}
			}
			if lineHasBox {
				out = append(out, line)
				lineMap[len(out)] = i + 1
			} else if isFirstRuneSpace(normalized) {
				return tvPreprocessResult{}, tvFailBox(input, i, "Unexpected indentation without box-drawing characters. In box-drawing format, use ├── or └── prefixes for indented nodes.", origin)
			} else {
				out = append(out, line)
				lineMap[len(out)] = i + 1
			}
		}
	}

	return tvPreprocessResult{
		text:    strings.Join(out, "\n"),
		lineMap: lineMap,
		columns: columns,
	}, nil
}

// --- TreeView parser ---

type tvTok uint8

const (
	tvTokKeyword tvTok = iota
	tvTokAccDescr
	tvTokAccTitle
	tvTokTitle
	tvTokClassAnnotation
	tvTokIconAnnotation
	tvTokDescAnnotation
	tvTokIndentation
	tvTokQuotedName
	tvTokBareName
)

func tvTokName(k tvTok) string {
	switch k {
	case tvTokKeyword:
		return "treeView-beta"
	case tvTokAccDescr:
		return "ACC_DESCR"
	case tvTokAccTitle:
		return "ACC_TITLE"
	case tvTokTitle:
		return "TITLE"
	case tvTokClassAnnotation:
		return "CLASS_ANNOTATION"
	case tvTokIconAnnotation:
		return "ICON_ANNOTATION"
	case tvTokDescAnnotation:
		return "DESC_ANNOTATION"
	case tvTokIndentation:
		return "INDENTATION"
	case tvTokQuotedName:
		return "QUOTED_NAME"
	case tvTokBareName:
		return "BARE_NAME"
	default:
		return ""
	}
}

type tvNodeAst struct {
	indent          int
	hasIndent       bool
	name            string
	classAnnotation string
	iconAnnotation  string
	hasIcon         bool
	descAnnotation  string
}

type tvAst struct {
	title    string
	accTitle string
	accDescr string
	nodes    []tvNodeAst
}

func tvAnnotationAt(src string, at int) bool {
	if at >= len(src) {
		return false
	}
	rest := src[at:]
	if strings.HasPrefix(rest, "##") || strings.HasPrefix(rest, "icon(") {
		return true
	}
	if !strings.HasPrefix(rest, ":::") {
		return false
	}
	i := at + 3
	for i < len(src) && IsBlank(rune(src[i])) {
		i++
	}
	return i < len(src) && (spIsASCIIAlpha(src[i]) || src[i] == '_')
}

func tvMatchBareName(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if IsBlank(rune(first)) || first == '\n' || first == '\r' || first == '"' || first == '\'' {
		return 0, false
	}
	rest := src[at:]
	if strings.HasPrefix(rest, ":::") || strings.HasPrefix(rest, "icon(") || strings.HasPrefix(rest, "##") {
		return 0, false
	}
	n := len(src)
	i := at + 1
	for i < n {
		c := src[i]
		if c == '\n' || c == '\r' {
			break
		}
		if IsBlank(rune(c)) {
			j := i + 1
			for j < n && IsBlank(rune(src[j])) {
				j++
			}
			if tvAnnotationAt(src, j) {
				break
			}
			i = j
		} else {
			i++
		}
	}
	return i, true
}

func tvScanTitle(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "title") {
		return 0, false
	}
	p += 5
	if p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
		for p < len(src) && src[p] != '\n' && src[p] != '\r' {
			if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
				break
			}
			p++
		}
		return p, true
	}
	if p == len(src) || src[p] == '\n' || src[p] == '\r' || (src[p] == '%' && p+1 < len(src) && src[p+1] == '%') {
		return p, true
	}
	return 0, false
}

func tvScanClassAnnotation(src string, at int) (int, bool) {
	p := at
	for p < len(src) && IsBlank(rune(src[p])) {
		p++
	}
	if p == at || !strings.HasPrefix(src[p:], ":::") {
		return 0, false
	}
	p += 3
	for p < len(src) && IsBlank(rune(src[p])) {
		p++
	}
	if p >= len(src) || !(spIsASCIIAlpha(src[p]) || src[p] == '_') {
		return 0, false
	}
	p++
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
		p++
	}
	return p, true
}

func tvScanIconAnnotation(src string, at int) (int, bool) {
	p := at
	for p < len(src) && IsBlank(rune(src[p])) {
		p++
	}
	if p == at || !strings.HasPrefix(src[p:], "icon(") {
		return 0, false
	}
	p += 5
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
		p++
	}
	if p < len(src) && src[p] == ':' {
		p++
		seg := p
		for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-') {
			p++
		}
		if p == seg {
			return 0, false
		}
	}
	if p < len(src) && src[p] == ')' {
		return p + 1, true
	}
	return 0, false
}

func tvScanDescAnnotation(src string, at int) (int, bool) {
	p := at
	for p < len(src) && IsBlank(rune(src[p])) {
		p++
	}
	if p == at || !strings.HasPrefix(src[p:], "##") {
		return 0, false
	}
	p += 2
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		p++
	}
	return p, true
}

func tvScanQuotedName(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	quote := src[at]
	if quote != '"' && quote != '\'' {
		return 0, false
	}
	rel := strings.IndexByte(src[at+1:], quote)
	if rel < 0 {
		return 0, false
	}
	return at + 1 + rel + 1, true
}

func tokenizeTreeView(src string, origin *SourceMap) (spTokenStream[tvTok], *PeleError) {
	tb := spNewTokenBuilder[tvTok](src)
	unclosedDescr := false
	n := len(src)
	p := 0
	for p < n {
		b := src[p]
		if b == 't' {
			kwEnd, kwOk := ScanKeyword(src, p, "treeView-beta")
			if !kwOk {
				kwEnd, kwOk = ScanKeyword(src, p, "treeView")
			}
			if kwOk {
				if bareEnd, bareOk := tvMatchBareName(src, p); bareOk && bareEnd > kwEnd {
					tb.push(tvTokBareName, p, bareEnd)
					p = bareEnd
					continue
				}
				tb.push(tvTokKeyword, p, kwEnd)
				p = kwEnd
				continue
			}
		}
		if b == '\t' || b == ' ' || b == 'a' {
			if end, ok := spScanAccDescr(src, p, &unclosedDescr); tb.tryPush(tvTokAccDescr, end, ok, &p) {
				continue
			}
			if end, ok := spScanAccTitle(src, p); tb.tryPush(tvTokAccTitle, end, ok, &p) {
				continue
			}
		}
		if b == '\t' || b == ' ' || b == 't' {
			if end, ok := tvScanTitle(src, p); tb.tryPush(tvTokTitle, end, ok, &p) {
				continue
			}
		}
		if b == ' ' || b == '\t' {
			if end, ok := tvScanClassAnnotation(src, p); tb.tryPush(tvTokClassAnnotation, end, ok, &p) {
				continue
			}
			if end, ok := tvScanIconAnnotation(src, p); tb.tryPush(tvTokIconAnnotation, end, ok, &p) {
				continue
			}
			if end, ok := tvScanDescAnnotation(src, p); tb.tryPush(tvTokDescAnnotation, end, ok, &p) {
				continue
			}
			if end, ok := ScanWhitespace(src, p); tb.tryPush(tvTokIndentation, end, ok, &p) {
				continue
			}
		}
		if b == '"' || b == '\'' {
			if end, ok := tvScanQuotedName(src, p); tb.tryPush(tvTokQuotedName, end, ok, &p) {
				continue
			}
		}
		if b == '%' && p+1 < n && src[p+1] == '%' {
			p += 2
			for p < n && src[p] != '\n' {
				p++
			}
			continue
		}
		if b == '\r' || b == '\n' {
			if end, ok := ScanNewline(src, p); ok {
				p = end
				continue
			}
		}
		if end, ok := tvMatchBareName(src, p); tb.tryPush(tvTokBareName, end, ok, &p) {
			continue
		}
		return spTokenStream[tvTok]{}, SyntaxError(DiagramTreeView, src, p, "", true, origin)
	}
	return tb.finish(), nil
}

func parseTreeView(src string, origin *SourceMap) (tvAst, *PeleError) {
	tokens, err := tokenizeTreeView(src, origin)
	if err != nil {
		return tvAst{}, err
	}
	r := spNewTokenReader(tokens, DiagramTreeView, origin, tvTokName)
	var ast tvAst

	if _, err := r.expect(tvTokKeyword); err != nil {
		return tvAst{}, err
	}
	for {
		kind, ok := r.kind()
		if !ok {
			break
		}
		switch kind {
		case tvTokAccDescr:
			ast.accDescr = AccDescrValue(r.take())
		case tvTokAccTitle:
			ast.accTitle = AccTitleValue(r.take())
		case tvTokTitle:
			ast.title = TitleValue(r.take())
		default:
			goto doneMeta
		}
	}
doneMeta:
	for {
		if _, ok := r.kind(); !ok {
			break
		}
		var node tvNodeAst
		if r.hasKind(tvTokIndentation) {
			node.indent = len(r.take())
			node.hasIndent = true
		}
		kind, ok := r.kind()
		if !ok {
			return tvAst{}, r.fail("a name")
		}
		switch kind {
		case tvTokQuotedName:
			s := r.take()
			node.name = s[1 : len(s)-1]
		case tvTokBareName:
			node.name = strings.TrimRight(r.take(), " \t")
		default:
			return tvAst{}, r.fail("a name")
		}
		for {
			ak, ok := r.kind()
			if !ok {
				break
			}
			switch ak {
			case tvTokClassAnnotation:
				t := strings.TrimSpace(r.take())
				node.classAnnotation = strings.TrimSpace(t[3:])
			case tvTokIconAnnotation:
				t := strings.TrimSpace(r.take())
				node.iconAnnotation = t[5 : len(t)-1]
				node.hasIcon = true
			case tvTokDescAnnotation:
				t := strings.TrimSpace(r.take())
				node.descAnnotation = strings.TrimSpace(t[2:])
			default:
				goto doneAnn
			}
		}
	doneAnn:
		ast.nodes = append(ast.nodes, node)
	}
	return ast, nil
}

func readTreeView(source string, origin *SourceMap) (tvAst, *PeleError) {
	pre, err := tvPreprocessBoxDrawing(source, origin)
	if err != nil {
		return tvAst{}, err
	}
	if pre.text == source {
		return parseTreeView(source, origin)
	}
	ast, err := parseTreeView(pre.text, nil)
	if err == nil {
		return ast, nil
	}
	origLine, ok := pre.lineMap[err.Line]
	if !ok {
		return tvAst{}, err
	}
	atChars := 0
	if err.Column > 0 {
		if cm, ok := pre.columns[err.Line]; ok {
			atChars = cm.mapCol(err.Column - 1)
		} else {
			atChars = err.Column - 1
		}
	}
	byteOff := tvCharToByteOffset(source, tvLineStart(source, origLine), atChars)
	written := Locate(source, byteOff, origin)
	headEnd := strings.IndexByte(err.Message, '\n')
	if headEnd < 0 {
		headEnd = len(err.Message)
	}
	head := err.Message[:headEnd]
	rest := err.Message[headEnd:]
	remappedHead := tvRemapErrorLines(head, map[int]int{err.Line: written.Line})
	remappedRest := rest
	if err.Snippet != "" {
		remappedRest = strings.Replace(rest, err.Snippet, written.Snippet, 1)
	}
	mapped := NewPeleError(remappedHead+remappedRest, err.Code)
	mapped.DiagramType = err.DiagramType
	mapped.Line = written.Line
	if err.Column > 0 {
		mapped.Column = written.Column
	}
	if err.Snippet != "" {
		mapped.Snippet = written.Snippet
	}
	return tvAst{}, mapped
}

func buildTreeView(ast tvAst, title string) *TreeViewModel {
	root := &TreeNode{
		ID:       0,
		Level:    -1,
		Name:     "/",
		NodeType: TreeNodeDirectory,
	}
	stack := []*TreeNode{root}
	count := 1

	for _, n := range ast.nodes {
		level := 0
		if n.hasIndent {
			level = n.indent
		}
		name := n.name
		nodeType := TreeNodeFile
		if dir, ok := strings.CutSuffix(name, "/"); ok {
			name = dir
			nodeType = TreeNodeDirectory
		}
		icon := ""
		hasIcon := n.hasIcon
		if hasIcon {
			if n.iconAnnotation == "" {
				icon = "none"
			} else {
				icon = n.iconAnnotation
			}
		}
		for len(stack) > 1 && level <= stack[len(stack)-1].Level {
			finished := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, finished)
		}
		tn := &TreeNode{
			ID:          count,
			Level:       level,
			Name:        name,
			NodeType:    nodeType,
			Icon:        icon,
			HasIcon:     hasIcon,
			CSSClass:    n.classAnnotation,
			Description: n.descAnnotation,
		}
		count++
		stack = append(stack, tn)
	}
	for len(stack) > 1 {
		finished := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		parent := stack[len(stack)-1]
		parent.Children = append(parent.Children, finished)
	}
	resolvedTitle := ast.title
	if resolvedTitle == "" {
		resolvedTitle = title
	}
	return &TreeViewModel{
		Title:    resolvedTitle,
		AccTitle: spTrimAccTitle(ast.accTitle),
		AccDescr: spTrimAccDescr(ast.accDescr),
		Root:     stack[0],
		Count:    count,
	}
}

// --- TreeView icons & rendering ---

type tvIconConfig struct {
	showIcons       bool
	defaultIconPack string
	filenameIcons   map[string]string
	extensionIcons  map[string]string
}

func tvGlyphFor(name string) (string, bool) {
	switch name {
	case "folder":
		return tvFolderGlyph, true
	case "file":
		return tvFileGlyph, true
	default:
		return "", false
	}
}

func tvDetectIcon(name string, cfg *tvIconConfig) string {
	if v := cfg.filenameIcons[name]; v != "" {
		return v
	}
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		ext := strings.ToLower(name[dot:])
		if v := cfg.extensionIcons[ext]; v != "" {
			return v
		}
		if v := cfg.extensionIcons[ext[1:]]; v != "" {
			return v
		}
	}
	return ""
}

func tvQualifyIcon(icon, defaultPack string) string {
	if strings.ContainsRune(icon, ':') {
		return icon
	}
	if _, ok := tvGlyphFor(icon); ok || defaultPack == "" {
		return tvBuiltinPack + ":" + icon
	}
	return defaultPack + ":" + icon
}

func tvGetNodeIcon(node *TreeNode, cfg *tvIconConfig) (string, bool) {
	if node.HasIcon && node.Icon == "none" {
		return "", false
	}
	if node.HasIcon && node.Icon != "" {
		return tvQualifyIcon(node.Icon, cfg.defaultIconPack), true
	}
	if !cfg.showIcons {
		return "", false
	}
	if node.NodeType == TreeNodeFile {
		if detected := tvDetectIcon(node.Name, cfg); detected != "" {
			if detected == "none" {
				return "", false
			}
			return tvQualifyIcon(detected, cfg.defaultIconPack), true
		}
	}
	if node.NodeType == TreeNodeDirectory {
		return tvBuiltinPack + ":folder", true
	}
	return tvBuiltinPack + ":file", true
}

func tvStringMap(v YamlValue, ok bool) map[string]string {
	out := make(map[string]string)
	if !ok {
		return out
	}
	m, isMap := v.AsMap()
	if !isMap {
		return out
	}
	for _, e := range m.Entries {
		if s, ok := e.Value.AsStr(); ok {
			out[e.Key] = s
		}
	}
	return out
}

func tvLoadIconConfig(cfg *DiagramConfig) tvIconConfig {
	sec := cfg.Section("treeView")
	if sec == nil {
		return tvIconConfig{}
	}
	showIcons := false
	if v, ok := sec.Get("showIcons"); ok {
		switch v.Kind {
		case YamlBool:
			showIcons = v.Bool
		case YamlNumber:
			showIcons = v.Number != 0 && !math.IsNaN(v.Number)
		case YamlString:
			showIcons = v.Str != ""
		case YamlSeq, YamlMapKind:
			showIcons = true
		}
	}
	defaultPack, _ := getMapStr(sec, "defaultIconPack")
	fnVal, fnOk := sec.Get("filenameIcons")
	extVal, extOk := sec.Get("extensionIcons")
	return tvIconConfig{
		showIcons:       showIcons,
		defaultIconPack: defaultPack,
		filenameIcons:   tvStringMap(fnVal, fnOk),
		extensionIcons:  tvStringMap(extVal, extOk),
	}
}

type tvSettings struct {
	paddingX      float64
	paddingY      float64
	rowIndent     float64
	lineThickness float64
}

func tvLoadSettings(cfg *DiagramConfig) tvSettings {
	return tvSettings{
		paddingX:      cfg.SectionFloatIn("treeView", "paddingX", 5.0, 0.0, 100.0),
		paddingY:      cfg.SectionFloatIn("treeView", "paddingY", 2.0, 0.0, 100.0),
		rowIndent:     cfg.SectionFloatIn("treeView", "rowIndent", 15.0, 0.0, 400.0),
		lineThickness: cfg.SectionFloatIn("treeView", "lineThickness", 1.0, 0.25, 12.0),
	}
}

const (
	tvIconGap           = 6.0
	tvDescGap           = 16.0
	tvGuideInset        = 7.0
	tvElbow             = 4.0
	tvHighlightOverhang = 4.0
)

type tvRow struct {
	node        *TreeNode
	x           float64
	cy          float64
	icon        string
	hasIcon     bool
	text        string
	labelX      float64
	highlighted bool
	label       *Label
	description *Label
	top         float64
	height      float64
}

func (m *TreeViewModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return Tighten(ctx.Options, func(tight bool) Rendered {
		return m.draw(ctx, tight)
	}), nil
}

func (m *TreeViewModel) draw(ctx *RenderContext, tight bool) Rendered {
	size := spOptFloat(ctx.Options.FontSize, 16.0)
	pad := spOptFloat(ctx.Options.Padding, 8.0)
	iconsCfg := tvLoadIconConfig(ctx.Config)
	mono := ctx.Options.HasMonospace(MonoFiles)
	family := ""
	if mono {
		family = fmt.Sprintf(` font-family="%s"`, ctx.Theme.FontMono())
	}

	settings := tvLoadSettings(ctx.Config)
	maxDepth := 0
	if tight && m.Root != nil {
		type depthItem struct {
			node  *TreeNode
			depth int
		}
		var queue []depthItem
		for _, c := range m.Root.Children {
			queue = append(queue, depthItem{c, 0})
		}
		for i := 0; i < len(queue); i++ {
			cur := queue[i]
			if cur.depth > maxDepth {
				maxDepth = cur.depth
			}
			for _, c := range cur.node.Children {
				queue = append(queue, depthItem{c, cur.depth + 1})
			}
		}
	}

	step := settings.rowIndent + settings.paddingX
	if tight {
		denom := maxDepth
		if denom < 1 {
			denom = 1
		}
		avail := (spOptFloat(ctx.Options.MaxWidth, 320.0) - 120.0) / float64(denom)
		step = math.Min(step, math.Max(2.0, avail))
	}
	rowHeight := math.Round(size*1.5) + 2.0*settings.paddingY
	iconSize := size

	titleMaxW := 4000.0
	if tight {
		titleMaxW = TitleRoom(ctx.Options)
	}
	title := LayoutLabel(m.Title, false, ctx.Measurer, size, titleMaxW, TextStyleBold, ctx.Icons, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 12.0
	}

	type pendingItem struct {
		node  *TreeNode
		depth int
		slot  bool
	}
	var pending []pendingItem
	pushChildren := func(list []*TreeNode, depth int) {
		slot := false
		for _, child := range list {
			if _, ok := tvGetNodeIcon(child, &iconsCfg); ok {
				slot = true
				break
			}
		}
		for i := len(list) - 1; i >= 0; i-- {
			pending = append(pending, pendingItem{list[i], depth, slot})
		}
	}
	if m.Root != nil {
		pushChildren(m.Root.Children, 0)
	}

	var rows []tvRow
	rowOf := make(map[int]int)
	labelRight := 0.0
	anyHighlight := false
	rowsHeight := 0.0

	for len(pending) > 0 {
		item := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		node := item.node
		x := float64(item.depth) * step
		text := DecodeEntities(node.Name)
		labelX := x
		if item.slot {
			labelX += iconSize + tvIconGap
		}
		room := math.Max(40.0, spOptFloat(ctx.Options.MaxWidth, 320.0)-2.0*pad-2.0*tvHighlightOverhang-labelX)
		style := TextStyleNone
		if node.NodeType == TreeNodeDirectory {
			style |= TextStyleBold
		}
		if mono {
			style |= TextStyleMono
		}
		var lblPtr *Label
		var descPtr *Label
		if tight {
			l := LiteralLabel(text, ctx.Measurer, size, room, style)
			lblPtr = &l
			if node.Description != "" {
				d := LiteralLabel(DecodeEntities(node.Description), ctx.Measurer, size, room, TextStyleItalic)
				descPtr = &d
			}
		}
		w := 0.0
		if lblPtr != nil {
			w = lblPtr.Width
		} else {
			w = ctx.Measurer.Width(text, size, style)
		}
		if labelX+w > labelRight {
			labelRight = labelX + w
		}
		highlighted := false
		if node.CSSClass != "" {
			for _, cls := range strings.Fields(node.CSSClass) {
				if cls == "highlight" {
					highlighted = true
					break
				}
			}
		}
		if highlighted {
			anyHighlight = true
		}
		h := rowHeight
		if tight {
			lh := 0.0
			if lblPtr != nil {
				lh = lblPtr.Height
			}
			dh := 0.0
			if descPtr != nil {
				dh = descPtr.Height
			}
			h = math.Max(rowHeight, lh+dh+2.0*settings.paddingY)
		}
		cy := rowsHeight + h/2.0
		if tight {
			lh := 0.0
			if lblPtr != nil {
				lh = lblPtr.Height
			}
			cy = rowsHeight + settings.paddingY + math.Max(iconSize, lh)/2.0
		}
		iconName, hasIcon := tvGetNodeIcon(node, &iconsCfg)
		rowIdx := len(rows)
		rows = append(rows, tvRow{
			node:        node,
			x:           x,
			cy:          cy,
			icon:        iconName,
			hasIcon:     hasIcon,
			text:        text,
			labelX:      labelX,
			highlighted: highlighted,
			label:       lblPtr,
			description: descPtr,
			top:         rowsHeight,
			height:      h,
		})
		rowOf[node.ID] = rowIdx
		rowsHeight += h
		pushChildren(node.Children, item.depth+1)
	}

	descX := labelRight + tvDescGap
	width := labelRight
	for _, row := range rows {
		if row.node.Description != "" {
			w := 0.0
			if row.description != nil {
				w = row.description.Width
			} else {
				w = ctx.Measurer.Width(DecodeEntities(row.node.Description), size, TextStyleItalic)
			}
			baseX := descX
			if tight {
				baseX = row.labelX
			}
			if baseX+w > width {
				width = baseX + w
			}
		}
	}
	if title.Width > width {
		width = title.Width
	}

	inset := pad
	if anyHighlight {
		inset += tvHighlightOverhang
	}
	top := pad + titleHeight
	totalWidth := math.Ceil(width + 2.0*inset)
	totalHeight := math.Ceil(top + rowsHeight + pad)

	var guides strings.Builder
	for _, row := range rows {
		children := row.node.Children
		if len(children) == 0 {
			continue
		}
		gx := inset + row.x + tvGuideInset
		tick := math.Max(gx, inset+row.x+step-settings.paddingX)
		lastRow := rows[rowOf[children[len(children)-1].ID]]
		last := top + lastRow.cy
		r := math.Min(tvElbow, tick-gx)
		var d strings.Builder
		d.WriteString(fmt.Sprintf("M%s,%sV%s", Num(gx), Num(top+row.top+row.height-2.0), Num(last-r)))
		if r > 0 {
			d.WriteString(fmt.Sprintf("Q%s,%s %s,%sH%s", Num(gx), Num(last), Num(gx+r), Num(last), Num(tick)))
		}
		if tick > gx {
			for _, child := range children[:len(children)-1] {
				childRow := rows[rowOf[child.ID]]
				d.WriteString(fmt.Sprintf("M%s,%sH%s", Num(gx), Num(top+childRow.cy), Num(tick)))
			}
		}
		guides.WriteString(fmt.Sprintf(`<path d="%s"/>`, d.String()))
	}

	baseline := size * 0.35
	rounded := ctx.Theme.RoundedStandalone()
	dirWeight := fmt.Sprintf(` font-weight="%s"`, ctx.Theme.HeadingWeight())
	descAttrs := fmt.Sprintf(` class="pele-tree-description" font-style="italic" fill="%s"`, ctx.Theme.Muted())
	packPrefix := tvBuiltinPack + ":"
	var body strings.Builder

	for _, row := range rows {
		node := row.node
		cy := top + row.cy
		directory := node.NodeType == TreeNodeDirectory
		var inner strings.Builder
		if row.highlighted {
			hx := inset + row.x - tvHighlightOverhang
			inner.WriteString(fmt.Sprintf(
				`<rect class="pele-tree-highlight" %s fill="%s" fill-opacity="0.14"%s/>`,
				RectBox(hx, top+row.top+1.0, totalWidth-inset+tvHighlightOverhang-hx, row.height-2.0),
				ctx.Theme.Accent(), rounded,
			))
		}
		if row.hasIcon {
			short := strings.TrimPrefix(row.icon, packPrefix)
			if short == row.icon {
				short = ""
			}
			glyph, ok := tvGlyphFor(short)
			if !ok {
				if directory {
					glyph = tvFolderGlyph
				} else {
					glyph = tvFileGlyph
				}
			}
			drawn := ""
			if ctx.Icons != nil {
				drawn = ctx.Icons(row.icon)
			}
			if drawn == "" {
				drawn = fmt.Sprintf(`<path d="%s" stroke="%s" stroke-width="1.5"/>`, glyph, ctx.Theme.Muted())
			}
			iconStroke := "currentColor"
			if ctx.Theme.IsResolved() {
				iconStroke = ctx.Theme.Fg()
			}
			inner.WriteString(fmt.Sprintf(
				`<svg class="pele-icon" data-icon="%s" %s viewBox="0 0 24 24" fill="none" stroke="%s" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
				EscText(row.icon), RectBox(inset+row.x, cy-iconSize/2.0, iconSize, iconSize), iconStroke, drawn,
			))
		}
		weightAttr := ""
		if directory {
			weightAttr = dirWeight
		}
		if row.label != nil {
			attrs := fmt.Sprintf(` class="pele-label"%s%s`, weightAttr, family)
			inner.WriteString(LeftLabelSVG(row.label, inset+row.labelX, top+row.top+settings.paddingY, attrs, ctx.Theme))
		} else if row.text != "" {
			inner.WriteString(fmt.Sprintf(
				`<text class="pele-label" %s%s%s xml:space="preserve">%s</text>`,
				XYAttrs(inset+row.labelX, cy+baseline), weightAttr, family, Esc(row.text),
			))
		}
		if row.description != nil {
			lblH := 0.0
			if row.label != nil {
				lblH = row.label.Height
			}
			inner.WriteString(LeftLabelSVG(row.description, inset+row.labelX, top+row.top+settings.paddingY+lblH, descAttrs, ctx.Theme))
		} else if node.Description != "" {
			inner.WriteString(fmt.Sprintf(
				`<text class="pele-tree-description" %s font-style="italic" fill="%s" xml:space="preserve">%s</text>`,
				XYAttrs(inset+descX, cy+baseline), ctx.Theme.Muted(), Esc(DecodeEntities(node.Description)),
			))
		}
		kindCls := "file"
		if directory {
			kindCls = "dir"
		}
		extraCls := ClassNames(node.CSSClass)
		body.WriteString(fmt.Sprintf(
			`<g class="pele-node pele-tree-%s%s" data-id="%s">%s</g>`,
			kindCls, extraCls, EscText(node.Name), inner.String(),
		))
	}

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var content strings.Builder
	content.WriteString(LabelSVG(&title, totalWidth/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, ctx.Icons))
	if guides.Len() > 0 {
		content.WriteString(fmt.Sprintf(
			`<g class="pele-tree-guides" fill="none" stroke="%s" stroke-width="%s">%s</g>`,
			ctx.Theme.Border(), Num(settings.lineThickness), guides.String(),
		))
	}
	content.WriteString(body.String())

	return ctx.FinishPlain("treeView", totalWidth, totalHeight, size, Accessible{
		AccTitle: m.AccTitle,
		AccDescr: m.AccDescr,
	}, content.String())
}

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramTreeView,
		Section: "treeView",
		ParseFn: func(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
			ast, err := readTreeView(src, ctx.Origin)
			if err != nil {
				return nil, err
			}
			return buildTreeView(ast, ctx.Title), nil
		},
	})
}
