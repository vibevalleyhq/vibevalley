package pele

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

func init() {
	RegisterBuiltin(FuncDiagramSpec{
		Type:    DiagramGitGraph,
		Section: "gitGraph",
		ParseFn: parseGitModel,
	})
}

type GitCommitType uint8

const (
	GitCommitNormal GitCommitType = iota
	GitCommitReverse
	GitCommitHighlight
	GitCommitMerge
	GitCommitCherryPick
)

func (t GitCommitType) ClassName() string {
	switch t {
	case GitCommitNormal:
		return "normal"
	case GitCommitReverse:
		return "reverse"
	case GitCommitHighlight:
		return "highlight"
	case GitCommitMerge:
		return "merge"
	case GitCommitCherryPick:
		return "cherry-pick"
	default:
		return "normal"
	}
}

func (t GitCommitType) IsUserWrittenMessage() bool {
	return t == GitCommitNormal || t == GitCommitReverse || t == GitCommitHighlight
}

type GitDirection uint8

const (
	GitDirLR GitDirection = iota
	GitDirTB
	GitDirBT
)

type GitCommit struct {
	ID         string
	Message    string
	Seq        int
	CommitType GitCommitType
	Tags       []string
	Parents    []string
	Branch     string
	CustomType *GitCommitType
	CustomID   bool
}

type GitModel struct {
	Title         string
	AccTitle      string
	AccDescr      string
	Direction     GitDirection
	Commits       map[string]*GitCommit
	CommitOrder   []string
	Branches      map[string]string
	BranchExists  map[string]bool
	Lanes         []string
	CurrentBranch string
	Head          *GitCommit
	Warnings      []string
}

func (m *GitModel) DiagramType() DiagramType { return DiagramGitGraph }

func (m *GitModel) Render(ctx *RenderContext) (Rendered, *PeleError) {
	return renderGit(m, ctx), nil
}

// --- Git lexer & parser ---

type gitTok uint8

const (
	gtEOF gitTok = iota
	gtCherryPick
	gtGitGraphColon
	gtHighlight
	gtGitGraph
	gtCheckout
	gtReverse
	gtParent
	gtCommit
	gtNormal
	gtBranch
	gtOrder
	gtSwitch
	gtType
	gtMerge
	gtMsg
	gtTag
	gtID
	gtLR
	gtTB
	gtBT
	gtColon
	gtAccDescr
	gtAccTitle
	gtTitle
	gtInt
	gtString
	gtNewline
	gtReference
)

func gitTokName(t gitTok) string {
	switch t {
	case gtCherryPick:
		return "cherry-pick"
	case gtGitGraphColon:
		return "gitGraph:"
	case gtHighlight:
		return "HIGHLIGHT"
	case gtGitGraph:
		return "gitGraph"
	case gtCheckout:
		return "checkout"
	case gtReverse:
		return "REVERSE"
	case gtParent:
		return "parent:"
	case gtCommit:
		return "commit"
	case gtNormal:
		return "NORMAL"
	case gtBranch:
		return "branch"
	case gtOrder:
		return "order:"
	case gtSwitch:
		return "switch"
	case gtType:
		return "type:"
	case gtMerge:
		return "merge"
	case gtMsg:
		return "msg:"
	case gtTag:
		return "tag:"
	case gtID:
		return "id:"
	case gtLR:
		return "LR"
	case gtTB:
		return "TB"
	case gtBT:
		return "BT"
	case gtColon:
		return ":"
	case gtAccDescr:
		return "ACC_DESCR"
	case gtAccTitle:
		return "ACC_TITLE"
	case gtTitle:
		return "TITLE"
	case gtInt:
		return "INT"
	case gtString:
		return "STRING"
	case gtNewline:
		return "NEWLINE"
	case gtReference:
		return "REFERENCE"
	default:
		return "EOF"
	}
}

func gitScanReference(src string, at int) (int, bool) {
	if at >= len(src) || !IsWord(rune(src[at])) {
		return 0, false
	}
	p := at + 1
	for p < len(src) && (IsWord(rune(src[p])) || src[p] == '-' || src[p] == '.' || src[p] == '/') {
		p++
	}
	for p > at+1 && (src[p-1] == '.' || src[p-1] == '/') {
		p--
	}
	return p, true
}

func gitScanTitle(src string, at int) (int, bool) {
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
	q := p
	for q < len(src) {
		b := src[q]
		if b == '-' || IsWord(rune(b)) {
			return 0, false
		}
		if b == '.' || b == '/' {
			q++
		} else {
			break
		}
	}
	return p, true
}

func gitScanInt(src string, at int) (int, bool) {
	if at >= len(src) {
		return 0, false
	}
	first := src[at]
	if first == '0' {
		return at + 1, true
	}
	if first < '1' || first > '9' {
		return 0, false
	}
	p := at + 1
	for p < len(src) && src[p] >= '0' && src[p] <= '9' {
		p++
	}
	if p < len(src) && src[p] == '.' {
		if p > at+1 {
			return p - 1, true
		}
		return 0, false
	}
	return p, true
}

func gitScanAccTitle(src string, at int) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "accTitle") {
		return 0, false
	}
	p += 8
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if p >= len(src) || src[p] != ':' {
		return 0, false
	}
	p++
	for p < len(src) && src[p] != '\n' && src[p] != '\r' {
		if src[p] == '%' && p+1 < len(src) && src[p+1] == '%' {
			break
		}
		p++
	}
	return p, true
}

func gitScanAccDescr(src string, at int, unclosed *bool) (int, bool) {
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "accDescr") {
		return 0, false
	}
	p += 8
	q := p
	for q < len(src) && (src[q] == ' ' || src[q] == '\t') {
		q++
	}
	if q < len(src) && src[q] == ':' {
		q++
		for q < len(src) && src[q] != '\n' && src[q] != '\r' {
			if src[q] == '%' && q+1 < len(src) && src[q+1] == '%' {
				break
			}
			q++
		}
		return q, true
	}
	ws := p
	for ws < len(src) {
		r, sz := utf8.DecodeRuneInString(src[ws:])
		if IsSpace(r) {
			ws += sz
		} else {
			break
		}
	}
	if ws < len(src) && src[ws] == '{' {
		if *unclosed {
			return 0, false
		}
		if rel := strings.IndexByte(src[ws+1:], '}'); rel >= 0 {
			return ws + 1 + rel + 1, true
		}
		*unclosed = true
	}
	return 0, false
}

func gitScanYAMLBlock(src string, at int, dead *bool) (int, bool) {
	if *dead || !strings.HasPrefix(src[at:], "---") {
		return 0, false
	}
	p := at + 3
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	nl, ok := ScanNewline(src, p)
	if !ok {
		return 0, false
	}
	p = nl
	for p < len(src) {
		if strings.HasPrefix(src[p:], "---") {
			q := p + 3
			for q < len(src) && (src[q] == ' ' || src[q] == '\t') {
				q++
			}
			if q == len(src) {
				return q, true
			}
			if endNL, ok := ScanNewline(src, q); ok {
				return endNL, true
			}
		}
		if rel := strings.IndexByte(src[p:], '\n'); rel >= 0 {
			p += rel + 1
		} else {
			break
		}
	}
	*dead = true
	return 0, false
}

func gitScanDirective(src string, at int, dead *bool) (int, bool) {
	if *dead {
		return 0, false
	}
	p := at
	for p < len(src) && (src[p] == ' ' || src[p] == '\t') {
		p++
	}
	if !strings.HasPrefix(src[p:], "%%{") {
		return 0, false
	}
	if rel := strings.Index(src[p+3:], "}%%"); rel >= 0 {
		return p + 3 + rel + 3, true
	}
	*dead = true
	return 0, false
}

func gitMatchWordLonger(src string, at int, word string, kind gitTok) (gitTok, int, bool) {
	if !strings.HasPrefix(src[at:], word) {
		return 0, 0, false
	}
	end := at + len(word)
	if refEnd, ok := gitScanReference(src, at); ok && refEnd > end {
		return gtReference, refEnd, true
	}
	return kind, end, true
}

type gitTokenStream struct {
	kinds  []gitTok
	starts []int
	ends   []int
	src    string
}

func tokenizeGit(src string, origin *SourceMap) (gitTokenStream, *PeleError) {
	ts := gitTokenStream{src: src}
	push := func(k gitTok, s, e int) {
		ts.kinds = append(ts.kinds, k)
		ts.starts = append(ts.starts, s)
		ts.ends = append(ts.ends, e)
	}
	unclosedDescr := false
	yamlDead := false
	dirDead := false
	n := len(src)
	p := 0

	for p < n {
		b := src[p]
		if b == 'c' {
			if k, e, ok := gitMatchWordLonger(src, p, "cherry-pick", gtCherryPick); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'g' && strings.HasPrefix(src[p:], "gitGraph:") {
			push(gtGitGraphColon, p, p+9)
			p += 9
			continue
		}
		if b == 'H' {
			if k, e, ok := gitMatchWordLonger(src, p, "HIGHLIGHT", gtHighlight); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'g' {
			if end, ok := ScanKeyword(src, p, "gitGraph"); ok {
				if refEnd, ok := gitScanReference(src, p); ok && refEnd > end {
					push(gtReference, p, refEnd)
					p = refEnd
				} else {
					push(gtGitGraph, p, end)
					p = end
				}
				continue
			}
		}
		if b == 'c' {
			if k, e, ok := gitMatchWordLonger(src, p, "checkout", gtCheckout); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'R' {
			if k, e, ok := gitMatchWordLonger(src, p, "REVERSE", gtReverse); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'p' && strings.HasPrefix(src[p:], "parent:") {
			push(gtParent, p, p+7)
			p += 7
			continue
		}
		if b == 'c' {
			if k, e, ok := gitMatchWordLonger(src, p, "commit", gtCommit); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'N' {
			if k, e, ok := gitMatchWordLonger(src, p, "NORMAL", gtNormal); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'b' {
			if k, e, ok := gitMatchWordLonger(src, p, "branch", gtBranch); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'o' && strings.HasPrefix(src[p:], "order:") {
			push(gtOrder, p, p+6)
			p += 6
			continue
		}
		if b == 's' {
			if k, e, ok := gitMatchWordLonger(src, p, "switch", gtSwitch); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 't' && strings.HasPrefix(src[p:], "type:") {
			push(gtType, p, p+5)
			p += 5
			continue
		}
		if b == 'm' {
			if k, e, ok := gitMatchWordLonger(src, p, "merge", gtMerge); ok {
				push(k, p, e)
				p = e
				continue
			}
			if strings.HasPrefix(src[p:], "msg:") {
				push(gtMsg, p, p+4)
				p += 4
				continue
			}
		}
		if b == 't' && strings.HasPrefix(src[p:], "tag:") {
			push(gtTag, p, p+4)
			p += 4
			continue
		}
		if b == 'i' && strings.HasPrefix(src[p:], "id:") {
			push(gtID, p, p+3)
			p += 3
			continue
		}
		if b == 'L' {
			if k, e, ok := gitMatchWordLonger(src, p, "LR", gtLR); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'T' {
			if k, e, ok := gitMatchWordLonger(src, p, "TB", gtTB); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == 'B' {
			if k, e, ok := gitMatchWordLonger(src, p, "BT", gtBT); ok {
				push(k, p, e)
				p = e
				continue
			}
		}
		if b == ':' {
			push(gtColon, p, p+1)
			p++
			continue
		}
		if b == ' ' || b == '\t' || b == 'a' {
			if e, ok := gitScanAccDescr(src, p, &unclosedDescr); ok {
				push(gtAccDescr, p, e)
				p = e
				continue
			}
			if e, ok := gitScanAccTitle(src, p); ok {
				push(gtAccTitle, p, e)
				p = e
				continue
			}
		}
		if b == ' ' || b == '\t' || b == 't' {
			if e, ok := gitScanTitle(src, p); ok {
				push(gtTitle, p, e)
				p = e
				continue
			}
		}
		if b >= '0' && b <= '9' {
			if e, ok := gitScanInt(src, p); ok {
				push(gtInt, p, e)
				p = e
				continue
			}
		}
		if b == '"' || b == '\'' {
			if e, ok := ScanString(src, p); ok {
				push(gtString, p, e)
				p = e
				continue
			}
		}
		if b == '\r' || b == '\n' {
			if e, ok := ScanNewline(src, p); ok {
				push(gtNewline, p, e)
				p = e
				continue
			}
		}
		if b == ' ' || b == '\t' {
			if e, ok := ScanWhitespace(src, p); ok {
				p = e
				continue
			}
		}
		if b == '-' {
			if e, ok := gitScanYAMLBlock(src, p, &yamlDead); ok {
				p = e
				continue
			}
		}
		if b == ' ' || b == '\t' || b == '%' {
			if e, ok := gitScanDirective(src, p, &dirDead); ok {
				p = e
				continue
			}
			if e, ok := ScanSingleLineComment(src, p); ok {
				p = e
				continue
			}
		}
		if e, ok := gitScanReference(src, p); ok {
			push(gtReference, p, e)
			p = e
			continue
		}
		return ts, SyntaxError(DiagramGitGraph, src, p, "", true, origin)
	}
	return ts, nil
}

type gitStmtKind uint8

const (
	gitStmtCommit gitStmtKind = iota
	gitStmtBranch
	gitStmtMerge
	gitStmtCheckout
	gitStmtCherryPick
)

type gitStmt struct {
	kind       gitStmtKind
	id         string
	hasID      bool
	message    string
	branch     string
	order      *float64
	tags       []string
	commitType *GitCommitType
	parent     string
}

type gitAST struct {
	dir      *GitDirection
	title    string
	accTitle string
	accDescr string
	stmts    []gitStmt
}

func parseGitAST(src string, origin *SourceMap) (gitAST, *PeleError) {
	ts, err := tokenizeGit(src, origin)
	if err != nil {
		return gitAST{}, err
	}
	i := 0
	n := len(ts.kinds)
	kind := func() gitTok {
		if i < n {
			return ts.kinds[i]
		}
		return gtEOF
	}
	take := func() string {
		s := ts.src[ts.starts[i]:ts.ends[i]]
		i++
		return s
	}
	accept := func(k gitTok) bool {
		if kind() == k {
			i++
			return true
		}
		return false
	}
	fail := func(expected string) *PeleError {
		off := len(src)
		got := "EOF"
		if i < n {
			off = ts.starts[i]
			got = gitTokName(ts.kinds[i])
		}
		return SyntaxError(DiagramGitGraph, src, off, fmt.Sprintf("Expecting %s, got '%s'", expected, got), false, origin)
	}
	expect := func(k gitTok) (string, *PeleError) {
		if kind() != k {
			return "", fail("'" + gitTokName(k) + "'")
		}
		return take(), nil
	}
	endOfLine := func() *PeleError {
		if kind() == gtEOF {
			return nil
		}
		if kind() != gtNewline {
			return fail("a line break or the end of input")
		}
		for kind() == gtNewline {
			i++
		}
		return nil
	}
	readName := func() (string, *PeleError) {
		switch kind() {
		case gtReference:
			return take(), nil
		case gtString:
			return StringValue(take()), nil
		default:
			return "", fail("a branch name")
		}
	}
	readStr := func() (string, *PeleError) {
		s, err := expect(gtString)
		if err != nil {
			return "", err
		}
		return StringValue(s), nil
	}
	readCommitType := func() (GitCommitType, *PeleError) {
		switch kind() {
		case gtNormal:
			i++
			return GitCommitNormal, nil
		case gtReverse:
			i++
			return GitCommitReverse, nil
		case gtHighlight:
			i++
			return GitCommitHighlight, nil
		default:
			return GitCommitNormal, fail("NORMAL, REVERSE, or HIGHLIGHT")
		}
	}

	var ast gitAST
	for kind() == gtNewline {
		i++
	}
	if !accept(gtGitGraphColon) {
		if _, err := expect(gtGitGraph); err != nil {
			return gitAST{}, err
		}
		var next gitTok
		if i+1 < n {
			next = ts.kinds[i+1]
		}
		if next == gtColon {
			switch kind() {
			case gtLR:
				d := GitDirLR
				ast.dir = &d
				i += 2
			case gtTB:
				d := GitDirTB
				ast.dir = &d
				i += 2
			case gtBT:
				d := GitDirBT
				ast.dir = &d
				i += 2
			default:
				accept(gtColon)
			}
		} else {
			accept(gtColon)
		}
	}

	for kind() != gtEOF {
		switch kind() {
		case gtNewline:
			i++
		case gtAccDescr:
			ast.accDescr = AccDescrValue(take())
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
		case gtAccTitle:
			ast.accTitle = AccTitleValue(take())
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
		case gtTitle:
			ast.title = TitleValue(take())
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
		case gtCommit:
			i++
			st := gitStmt{kind: gitStmtCommit}
			for {
				if accept(gtID) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.id = v
					st.hasID = true
				} else if accept(gtTag) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.tags = append(st.tags, v)
				} else if accept(gtType) {
					ct, err := readCommitType()
					if err != nil {
						return gitAST{}, err
					}
					st.commitType = &ct
				} else if accept(gtMsg) || kind() == gtString {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.message = v
				} else {
					break
				}
			}
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
			ast.stmts = append(ast.stmts, st)
		case gtBranch:
			i++
			name, err := readName()
			if err != nil {
				return gitAST{}, err
			}
			var ord *float64
			if accept(gtOrder) {
				s, err := expect(gtInt)
				if err != nil {
					return gitAST{}, err
				}
				v, _ := strconv.ParseFloat(s, 64)
				ord = &v
			}
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
			ast.stmts = append(ast.stmts, gitStmt{kind: gitStmtBranch, branch: name, order: ord})
		case gtMerge:
			i++
			branch, err := readName()
			if err != nil {
				return gitAST{}, err
			}
			st := gitStmt{kind: gitStmtMerge, branch: branch}
			for {
				if accept(gtID) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.id = v
					st.hasID = true
				} else if accept(gtTag) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.tags = append(st.tags, v)
				} else if accept(gtType) {
					ct, err := readCommitType()
					if err != nil {
						return gitAST{}, err
					}
					st.commitType = &ct
				} else {
					break
				}
			}
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
			ast.stmts = append(ast.stmts, st)
		case gtCheckout, gtSwitch:
			i++
			branch, err := readName()
			if err != nil {
				return gitAST{}, err
			}
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
			ast.stmts = append(ast.stmts, gitStmt{kind: gitStmtCheckout, branch: branch})
		case gtCherryPick:
			i++
			st := gitStmt{kind: gitStmtCherryPick}
			for {
				if accept(gtID) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.id = v
					st.hasID = true
				} else if accept(gtTag) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.tags = append(st.tags, v)
				} else if accept(gtParent) {
					v, err := readStr()
					if err != nil {
						return gitAST{}, err
					}
					st.parent = v
				} else {
					break
				}
			}
			if err := endOfLine(); err != nil {
				return gitAST{}, err
			}
			ast.stmts = append(ast.stmts, st)
		default:
			return gitAST{}, fail("a statement, a title, or a line break")
		}
	}
	return ast, nil
}

type gitBranchOrderEntry struct {
	name string
	ord  float64
	idx  int
}

type gitBuilder struct {
	commits      map[string]*GitCommit
	commitOrder  []string
	branches     map[string]string
	branchExists map[string]bool
	branchList   []string
	orders       map[string]*float64
	warnings     []string
	head         *GitCommit
	current      string
	direction    GitDirection
	seq          int
}

func gitSemErr(msg string) *PeleError {
	return NewPeleError(msg, ErrorSemantic).WithDiagramType(DiagramGitGraph)
}

func (b *gitBuilder) nextID() string {
	salt := uint32(b.seq) + 1
	for {
		h := salt * 0x9e3779b1
		hexStr := fmt.Sprintf("%08x", h)
		id := fmt.Sprintf("%d-%s", b.seq, hexStr[:7])
		if _, exists := b.commits[id]; !exists {
			return id
		}
		salt += 0x9e3779b1
	}
}

func (b *gitBuilder) add(c *GitCommit) {
	b.head = c
	if _, exists := b.commits[c.ID]; !exists {
		b.commitOrder = append(b.commitOrder, c.ID)
	}
	b.commits[c.ID] = c
	b.branches[b.current] = c.ID
	b.branchExists[b.current] = true
}

func (b *gitBuilder) checkout(branch string) *PeleError {
	if !b.branchExists[branch] {
		return gitSemErr(fmt.Sprintf(`Trying to checkout branch which is not yet created. (Help try using "branch %s")`, branch))
	}
	b.current = branch
	cid := b.branches[branch]
	if cid != "" {
		b.head = b.commits[cid]
	} else {
		b.head = nil
	}
	return nil
}

func parseGitModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	ast, err := parseGitAST(src, ctx.Origin)
	if err != nil {
		return nil, err
	}
	mainName := "main"
	mainOrder := 0.0
	if cfg := ctx.Config.Section("gitGraph"); cfg != nil {
		if v, ok := cfg.Get("mainBranchName"); ok {
			if s, ok := v.AsStr(); ok && s != "" {
				mainName = s
			}
		}
		if v, ok := cfg.Get("mainBranchOrder"); ok {
			if f, ok := v.AsFloat(); ok {
				mainOrder = f
			}
		}
	}
	b := &gitBuilder{
		commits:      make(map[string]*GitCommit),
		branches:     map[string]string{mainName: ""},
		branchExists: map[string]bool{mainName: true},
		branchList:   []string{mainName},
		orders:       map[string]*float64{mainName: &mainOrder},
		current:      mainName,
		direction:    GitDirLR,
	}
	if ast.dir != nil {
		b.direction = *ast.dir
	}
	for _, st := range ast.stmts {
		switch st.kind {
		case gitStmtCommit:
			id := st.id
			if !st.hasID || id == "" {
				id = b.nextID()
			}
			seq := b.seq
			b.seq++
			var parents []string
			if b.head != nil {
				parents = []string{b.head.ID}
			}
			ct := GitCommitNormal
			if st.commitType != nil {
				ct = *st.commitType
			}
			if _, exists := b.commits[id]; exists {
				b.warnings = append(b.warnings, fmt.Sprintf("Commit ID %s already exists", id))
			}
			b.add(&GitCommit{
				ID:         id,
				Message:    st.message,
				Seq:        seq,
				CommitType: ct,
				Tags:       st.tags,
				Parents:    parents,
				Branch:     b.current,
			})
		case gitStmtBranch:
			if b.branchExists[st.branch] {
				return nil, gitSemErr(fmt.Sprintf(`Trying to create an existing branch. (Help: Either use a new name if you want create a new branch or try using "checkout %s")`, st.branch))
			}
			headID := ""
			if b.head != nil {
				headID = b.head.ID
			}
			b.branches[st.branch] = headID
			b.branchExists[st.branch] = true
			b.branchList = append(b.branchList, st.branch)
			ord := 0.0
			if st.order != nil {
				ord = *st.order
			}
			b.orders[st.branch] = &ord
			if err := b.checkout(st.branch); err != nil {
				return nil, err
			}
		case gitStmtMerge:
			other := st.branch
			curHead := b.branches[b.current]
			otherHead := b.branches[other]
			curCommit := b.commits[curHead]
			otherCommit := b.commits[otherHead]
			if curCommit != nil && otherCommit != nil && curCommit.Branch == other {
				return nil, gitSemErr(fmt.Sprintf("Cannot merge branch '%s' into itself.", other))
			}
			if b.current == other {
				return nil, gitSemErr(`Incorrect usage of "merge". Cannot merge a branch to itself`)
			}
			if curCommit == nil {
				return nil, gitSemErr(fmt.Sprintf(`Incorrect usage of "merge". Current branch (%s)has no commits`, b.current))
			}
			if !b.branchExists[other] {
				return nil, gitSemErr(fmt.Sprintf(`Incorrect usage of "merge". Branch to be merged (%s) does not exist`, other))
			}
			if otherCommit == nil {
				return nil, gitSemErr(fmt.Sprintf(`Incorrect usage of "merge". Branch to be merged (%s) has no commits`, other))
			}
			if curCommit.ID == otherCommit.ID {
				return nil, gitSemErr(`Incorrect usage of "merge". Both branches have same head`)
			}
			if st.id != "" {
				if _, exists := b.commits[st.id]; exists {
					return nil, gitSemErr(fmt.Sprintf(`Incorrect usage of "merge". Commit with id:%s already exists, use different custom id`, st.id))
				}
			}
			customID := st.id != ""
			id := st.id
			if !customID {
				id = b.nextID()
			}
			seq := b.seq
			b.seq++
			var parents []string
			if b.head != nil {
				parents = []string{b.head.ID, otherHead}
			}
			b.add(&GitCommit{
				ID:         id,
				Message:    fmt.Sprintf("merged branch %s into %s", other, b.current),
				Seq:        seq,
				Parents:    parents,
				Branch:     b.current,
				CommitType: GitCommitMerge,
				CustomType: st.commitType,
				CustomID:   customID,
				Tags:       st.tags,
			})
		case gitStmtCheckout:
			if err := b.checkout(st.branch); err != nil {
				return nil, err
			}
		case gitStmtCherryPick:
			var source *GitCommit
			if st.id != "" {
				source = b.commits[st.id]
			}
			if source == nil {
				return nil, gitSemErr(`Incorrect usage of "cherryPick". Source commit id should exist and provided`)
			}
			if st.parent != "" {
				found := false
				for _, p := range source.Parents {
					if p == st.parent {
						found = true
						break
					}
				}
				if !found {
					return nil, gitSemErr("Invalid operation: The specified parent commit is not an immediate parent of the cherry-picked commit.")
				}
			}
			if source.CommitType == GitCommitMerge && st.parent == "" {
				return nil, gitSemErr("Incorrect usage of cherry-pick: If the source commit is a merge commit, an immediate parent commit must be specified.")
			}
			if source.Branch == b.current {
				return nil, gitSemErr(`Incorrect usage of "cherryPick". Source commit is already on current branch`)
			}
			curHead := b.branches[b.current]
			if curHead == "" || b.commits[curHead] == nil {
				return nil, gitSemErr(fmt.Sprintf(`Incorrect usage of "cherry-pick". Current branch (%s)has no commits`, b.current))
			}
			id := b.nextID()
			seq := b.seq
			b.seq++
			var parents []string
			if b.head != nil {
				parents = []string{b.head.ID, source.ID}
			}
			var tags []string
			if len(st.tags) > 0 {
				for _, t := range st.tags {
					if t != "" {
						tags = append(tags, t)
					}
				}
			} else {
				suffix := ""
				if source.CommitType == GitCommitMerge {
					suffix = "|parent:" + st.parent
				}
				tags = []string{fmt.Sprintf("cherry-pick:%s%s", source.ID, suffix)}
			}
			b.add(&GitCommit{
				ID:         id,
				Message:    fmt.Sprintf("cherry-picked %s into %s", source.Message, b.current),
				Seq:        seq,
				Parents:    parents,
				Branch:     b.current,
				CommitType: GitCommitCherryPick,
				Tags:       tags,
			})
		}
	}

	entries := make([]gitBranchOrderEntry, len(b.branchList))
	for i, name := range b.branchList {
		ord := 0.0
		if p := b.orders[name]; p != nil {
			ord = *p
		} else {
			ord, _ = strconv.ParseFloat(fmt.Sprintf("0.%d", i), 64)
		}
		entries[i] = gitBranchOrderEntry{name: name, ord: ord, idx: i}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		return entries[i].ord < entries[j].ord
	})
	lanes := make([]string, len(entries))
	for i, e := range entries {
		lanes[i] = e.name
	}

	title := ast.title
	if title == "" {
		title = ctx.Title
	}
	return &GitModel{
		Title:         title,
		AccTitle:      TrimAccTitle(ast.accTitle),
		AccDescr:      CollapseNewlineWS(ast.accDescr),
		Direction:     b.direction,
		Commits:       b.commits,
		CommitOrder:   b.commitOrder,
		Branches:      b.branches,
		BranchExists:  b.branchExists,
		Lanes:         lanes,
		CurrentBranch: b.current,
		Head:          b.head,
		Warnings:      b.warnings,
	}, nil
}

// --- Git renderer ---

const (
	gitDot      = 7.0
	gitStep     = 44.0
	gitLane     = 44.0
	gitCurve    = 36.0
	gitGap      = 8.0
	gitLabelGap = 20.0
	gitTail     = 20.0
	gitNotch    = 7.0
	gitTagGap   = 6.0
)

type gitView struct {
	commit *GitCommit
	lane   int
	m      float64
	label  *Label
	tags   []Label
}

func gitFlag(cfg *DiagramConfig, key string, fallback bool) bool {
	if sec := cfg.Section("gitGraph"); sec != nil {
		if v, ok := sec.Get(key); ok {
			if b, ok := v.AsBool(); ok {
				return b
			}
		}
	}
	return fallback
}

func gitTagWidth(tag *Label) float64 {
	return gitNotch + 4.0 + tag.Width + 6.0
}

func gitSymbolSVG(ct GitCommitType, x, y float64, color string, theme *SvgTheme) string {
	at := fmt.Sprintf(`cx="%s" cy="%s"`, Num(x), Num(y))
	switch ct {
	case GitCommitHighlight:
		return fmt.Sprintf(`<rect %s rx="2" fill="%s"/>`,
			RectBox(x-gitDot-1.0, y-gitDot-1.0, 2.0*gitDot+2.0, 2.0*gitDot+2.0), color)
	case GitCommitMerge:
		return fmt.Sprintf(`<circle %s r="%s" fill="%s" stroke="%s" stroke-width="2"/><circle %s r="2.5" fill="%s"/>`,
			at, Num(gitDot-1.0), theme.Bg(), color, at, color)
	case GitCommitNormal:
		return fmt.Sprintf(`<circle %s r="%s" fill="%s"/>`, at, Num(gitDot), color)
	case GitCommitReverse:
		return fmt.Sprintf(`<circle %s r="%s" fill="%s"/><path d="M%s,%sl6,6M%s,%sl6,-6" fill="none" stroke="%s" stroke-width="1.5" stroke-linecap="round"/>`,
			at, Num(gitDot), color, Num(x-3.0), Num(y-3.0), Num(x-3.0), Num(y+3.0), theme.Bg())
	case GitCommitCherryPick:
		return fmt.Sprintf(`<circle %s r="%s" fill="%s"/><path d="M%s,%sL%s,%sL%s,%s" fill="none" stroke="%s" stroke-linejoin="round"/><circle cx="%s" cy="%s" r="1.8" fill="%s"/><circle cx="%s" cy="%s" r="1.8" fill="%s"/>`,
			at, Num(gitDot), color,
			Num(x-2.6), Num(y+1.0), Num(x+0.8), Num(y-4.2), Num(x+2.6), Num(y+1.0), theme.Bg(),
			Num(x-2.6), Num(y+2.2), theme.Bg(),
			Num(x+2.6), Num(y+2.2), theme.Bg())
	default:
		return fmt.Sprintf(`<circle %s r="%s" fill="%s"/>`, at, Num(gitDot), color)
	}
}

func renderGit(model *GitModel, ctx *RenderContext) Rendered {
	if model.Direction == GitDirLR {
		return TurnToFit(ctx.Options, func(down bool) Rendered {
			if down {
				return drawGit(model, ctx, GitDirTB)
			}
			return drawGit(model, ctx, GitDirLR)
		})
	}
	return drawGit(model, ctx, model.Direction)
}

func drawGit(model *GitModel, ctx *RenderContext, dir GitDirection) Rendered {
	size := 16.0
	if ctx.Options != nil && ctx.Options.FontSize != nil {
		size = *ctx.Options.FontSize
	}
	small := math.Round(size * 0.75)
	medium := math.Round(size * 0.875)
	pad := 8.0
	if ctx.Options != nil && ctx.Options.Padding != nil {
		pad = *ctx.Options.Padding
	}
	rounded := ctx.Theme.RoundedStandalone()

	showBranches := gitFlag(ctx.Config, "showBranches", true)
	showCommitLabel := gitFlag(ctx.Config, "showCommitLabel", true)
	rotate := gitFlag(ctx.Config, "rotateCommitLabel", true)
	parallel := gitFlag(ctx.Config, "parallelCommits", false)
	vertical := dir != GitDirLR
	flip := dir == GitDirBT

	laneOf := make(map[string]int, len(model.Lanes))
	laneCount := len(model.Lanes)
	names := make([]Label, laneCount)
	for i, name := range model.Lanes {
		laneOf[name] = i
		txt := ""
		if showBranches {
			txt = name
		}
		names[i] = PlainLabel(txt, ctx.Measurer, medium, 4000.0, TextStyleNone)
	}

	ordered := make([]*GitCommit, 0, len(model.CommitOrder))
	for _, cid := range model.CommitOrder {
		if c := model.Commits[cid]; c != nil {
			ordered = append(ordered, c)
		}
	}
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Seq < ordered[j].Seq })

	views := make([]gitView, 0, len(ordered))
	byID := make(map[string]int, len(ordered))
	for _, commit := range ordered {
		labelled := showCommitLabel && commit.CommitType != GitCommitCherryPick && (commit.CommitType != GitCommitMerge || commit.CustomID)
		var tags []Label
		for _, tag := range commit.Tags {
			lbl := PlainLabel(tag, ctx.Measurer, small, 4000.0, TextStyleNone)
			if len(lbl.Lines) > 0 {
				tags = append(tags, lbl)
			}
		}
		var lblPtr *Label
		if labelled {
			lbl := PlainLabel(commit.ID, ctx.Measurer, small, 4000.0, TextStyleNone)
			lblPtr = &lbl
		}
		idx := len(views)
		byID[commit.ID] = idx
		views = append(views, gitView{
			commit: commit,
			lane:   laneOf[commit.Branch],
			label:  lblPtr,
			tags:   tags,
		})
	}

	half := make([]float64, len(views))
	tagHalf := make([]float64, len(views))
	lo := make([]float64, laneCount)
	hi := make([]float64, laneCount)
	for i := range lo {
		lo[i] = gitDot
		hi[i] = gitDot
	}
	invSqrt2 := 1.0 / math.Sqrt2

	for k := range views {
		v := &views[k]
		tagsMain, tagsCross := 0.0, 0.0
		for ti := range v.tags {
			tag := &v.tags[ti]
			w := gitTagWidth(tag)
			if vertical {
				tagsMain = math.Max(tagsMain, tag.Height)
				tagsCross += w + 4.0
			} else {
				tagsMain = math.Max(tagsMain, w)
				tagsCross += tag.Height + 3.0
			}
		}
		labelMain, labelCross := 0.0, 0.0
		if v.label != nil && len(v.label.Lines) > 0 {
			if rotate {
				labelCross = 3.0 + invSqrt2*(v.label.Width+v.label.Height)
			} else if vertical {
				labelMain = v.label.Height
				labelCross = 6.0 + v.label.Width
			} else {
				labelMain = v.label.Width
				labelCross = 6.0 + v.label.Height
			}
		}
		half[k] = math.Max(gitDot, math.Max(tagsMain/2.0, labelMain/2.0))
		tagHalf[k] = tagsMain / 2.0
		tagSide := gitDot
		if len(v.tags) > 0 {
			tagSide += gitTagGap + tagsCross
		}
		labelSide := gitDot + labelCross
		if v.lane < laneCount {
			if vertical {
				lo[v.lane] = math.Max(lo[v.lane], labelSide)
				hi[v.lane] = math.Max(hi[v.lane], tagSide)
			} else {
				lo[v.lane] = math.Max(lo[v.lane], tagSide)
				hi[v.lane] = math.Max(hi[v.lane], labelSide)
			}
		}
	}

	lead := make([]float64, len(views))
	if !vertical {
		for k := range views {
			if tagHalf[k] == 0 {
				continue
			}
			for _, pid := range views[k].commit.Parents {
				if pidx, ok := byID[pid]; ok && views[pidx].lane < views[k].lane {
					lead[k] = tagHalf[k] + 4.0
				}
			}
		}
	}

	space := func(p, k int) float64 {
		s := math.Max(gitStep, half[p]+half[k]+gitGap)
		if lead[k] > 0 {
			s = math.Max(s, half[p]+gitCurve+lead[k])
		}
		return s
	}

	end := 0.0
	for k := range views {
		if !parallel {
			if k > 0 {
				views[k].m = views[k-1].m + space(k-1, k)
			}
		} else {
			m := 0.0
			for _, pid := range views[k].commit.Parents {
				if pidx, ok := byID[pid]; ok && pidx < k {
					m = math.Max(m, views[pidx].m+space(pidx, k))
				}
			}
			views[k].m = m
		}
		if views[k].m > end {
			end = views[k].m
		}
	}

	cross := make([]float64, laneCount)
	for i := 0; i < laneCount; i++ {
		name := &names[i]
		reach := 0.0
		if len(name.Lines) > 0 {
			if vertical {
				reach = name.Width/2.0 + 8.0
			} else {
				reach = name.Height/2.0 + 2.0
			}
		}
		lo[i] = math.Max(lo[i], reach)
		hi[i] = math.Max(hi[i], reach)
		if i > 0 {
			cross[i] = cross[i-1] + math.Max(gitLane, hi[i-1]+lo[i]+gitGap)
		}
	}

	px := func(m, c float64) float64 {
		if vertical {
			return c
		}
		return m
	}
	py := func(m, c float64) float64 {
		if vertical {
			if flip {
				return -m
			}
			return m
		}
		return c
	}
	point := func(m, c float64) string {
		return fmt.Sprintf("%s,%s", Num(px(m, c)), Num(py(m, c)))
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	grow := func(x0, y0, x1, y1 float64) {
		if x0 < minX {
			minX = x0
		}
		if y0 < minY {
			minY = y0
		}
		if x1 > maxX {
			maxX = x1
		}
		if y1 > maxY {
			maxY = y1
		}
	}

	var branchesSVG strings.Builder
	if showBranches {
		defaultOnColor := fmt.Sprintf(` fill="%s"`, ctx.Theme.Bg())
		for i := 0; i < laneCount; i++ {
			name := &names[i]
			color := ctx.Theme.SeriesColor(i, ctx.Palette)
			c := cross[i]
			w := name.Width + 16.0
			h := name.Height + 4.0
			span := w
			if vertical {
				span = h
			}
			from := -gitLabelGap
			if len(name.Lines) > 0 {
				from = -gitLabelGap - span
			}
			cx := px(from+span/2.0, c)
			cy := py(from+span/2.0, c)
			grow(px(-gitLabelGap, c), py(-gitLabelGap, c), px(-gitLabelGap, c), py(-gitLabelGap, c))
			grow(px(end+gitTail, c), py(end+gitTail, c), px(end+gitTail, c), py(end+gitTail, c))
			branchesSVG.WriteString(fmt.Sprintf(
				`<g class="pele-branch" data-id="%s"><path class="pele-lane" d="M%sL%s" stroke="%s" stroke-dasharray="2 4"/>`,
				EscText(model.Lanes[i]), point(-gitLabelGap, c), point(end+gitTail, c), color,
			))
			if len(name.Lines) > 0 {
				grow(cx-w/2.0, cy-h/2.0, cx+w/2.0, cy+h/2.0)
				ink := ctx.Palette.SeriesInkFill(i, ctx.Theme)
				if ink == "" {
					ink = defaultOnColor
				}
				labelAttrs := ` class="pele-label"` + ink
				branchesSVG.WriteString(fmt.Sprintf(`<rect %s fill="%s"%s/>%s`,
					RectBox(cx-w/2.0, cy-h/2.0, w, h), color, rounded, LabelSVG(name, cx, cy, labelAttrs, ctx.Theme, nil)))
			}
			branchesSVG.WriteString("</g>")
		}
	}

	taken := make([][]float64, laneCount)
	for _, v := range views {
		if v.lane < laneCount {
			taken[v.lane] = append(taken[v.lane], v.m)
		}
	}
	if parallel {
		for l := range taken {
			sort.Float64s(taken[l])
		}
	}
	busy := func(lane int, from, to float64) bool {
		list := taken[lane]
		loI, hiI := 0, len(list)
		for loI < hiI {
			mid := (loI + hiI) >> 1
			if list[mid] <= from {
				loI = mid + 1
			} else {
				hiI = mid
			}
		}
		return loI < len(list) && list[loI] < to
	}

	var curves, lines strings.Builder
	for viewIdx := range views {
		v := &views[viewIdx]
		c2 := cross[v.lane]
		m2 := v.m
		for j, pid := range v.commit.Parents {
			pidx, ok := byID[pid]
			if !ok || pidx == viewIdx {
				continue
			}
			parent := &views[pidx]
			c1 := cross[parent.lane]
			m1 := parent.m
			if parent.lane == v.lane {
				lines.WriteString(fmt.Sprintf(`<path class="pele-edge" d="M%sL%s" stroke="%s"/>`,
					point(m1, c1), point(m2, c2), ctx.Theme.SeriesColor(v.lane, ctx.Palette)))
				continue
			}
			merged := j > 0 && v.commit.CommitType == GitCommitMerge
			picked := j > 0 && !merged
			var d strings.Builder
			d.WriteString("M")
			d.WriteString(point(m1, c1))
			if m2 <= m1 {
				mid := (m1 + m2) / 2.0
				d.WriteString(fmt.Sprintf("C%s %s %s", point(mid, c1), point(mid, c2), point(m2, c2)))
			} else if !merged && !busy(v.lane, m1, m2) {
				s := math.Min(gitCurve, m2-m1)
				d.WriteString(fmt.Sprintf("C%s %s %sL%s",
					point(m1+s/2.0, c1), point(m1+s/2.0, c2), point(m1+s, c2), point(m2, c2)))
			} else {
				to := m2
				if parent.lane < v.lane && m2-lead[viewIdx] > m1 {
					to = m2 - lead[viewIdx]
				}
				s := math.Min(gitCurve, to-m1)
				along := c1
				if !merged || busy(parent.lane, m1, m2) {
					if c1 > c2 {
						along = c2 + hi[v.lane] + gitGap/2.0
					} else {
						along = c2 - lo[v.lane] - gitGap/2.0
					}
					s = math.Min(gitCurve, (to-m1)/2.0)
					d.WriteString(fmt.Sprintf("C%s %s %s", point(m1+s/2.0, c1), point(m1+s/2.0, along), point(m1+s, along)))
				}
				d.WriteString(fmt.Sprintf("L%sC%s %s %s",
					point(to-s, along), point(to-s/2.0, along), point(to-s/2.0, c2), point(to, c2)))
				if to < m2 {
					d.WriteString("L")
					d.WriteString(point(m2, c2))
				}
			}
			edgeCls := ""
			if merged {
				edgeCls = " pele-edge-merge"
			} else if picked {
				edgeCls = " pele-edge-cherry-pick"
			}
			strokeLane := v.lane
			if merged {
				strokeLane = parent.lane
			}
			dash := ""
			if picked {
				dash = ` stroke-dasharray="4 3"`
			}
			curves.WriteString(fmt.Sprintf(`<path class="pele-edge%s" d="%s" stroke="%s"%s/>`,
				edgeCls, d.String(), ctx.Theme.SeriesColor(strokeLane, ctx.Palette), dash))
		}
	}

	var commitsSVG strings.Builder
	tagTextAttrs := fmt.Sprintf(` fill="%s"`, ctx.Theme.Fg())
	for vi := range views {
		v := &views[vi]
		commit := v.commit
		x := px(v.m, cross[v.lane])
		y := py(v.m, cross[v.lane])
		effType := commit.CommitType
		if commit.CustomType != nil {
			effType = *commit.CustomType
		}
		grow(x-gitDot-1.0, y-gitDot-1.0, x+gitDot+1.0, y+gitDot+1.0)
		var body strings.Builder
		if commit.CommitType.IsUserWrittenMessage() && commit.Message != "" {
			body.WriteString(fmt.Sprintf("<title>%s</title>", EscText(commit.Message)))
		}
		color := ctx.Theme.SeriesColor(v.lane, ctx.Palette)
		body.WriteString(gitSymbolSVG(effType, x, y, color, ctx.Theme))

		if v.label != nil && len(v.label.Lines) > 0 {
			w := v.label.Width
			h := v.label.Height
			back := func(cx, cy float64) string {
				return fmt.Sprintf(`<rect %s rx="3" fill="%s"/>`,
					RectBox(cx-w/2.0-2.0, cy-h/2.0+2.0, w+4.0, h-4.0), ctx.Theme.Bg())
			}
			if rotate {
				k := (invSqrt2 * h) / 2.0
				ax, ay := x+3.0, y+gitDot+3.0+k
				if vertical {
					ax, ay = x-gitDot-3.0-k, y
				}
				reach := invSqrt2*w + k
				if flip {
					grow(ax-reach, ay-reach, ax+k, ay+k)
				} else {
					grow(ax-reach, ay-k, ax+k, ay+reach)
				}
				ang := -45
				if flip {
					ang = 45
				}
				body.WriteString(fmt.Sprintf(`<g class="pele-commit-label" transform="rotate(%d %s %s)">%s%s</g>`,
					ang, Num(ax), Num(ay), back(ax-w/2.0, ay), LabelSVG(v.label, ax-w/2.0, ay, "", ctx.Theme, nil)))
			} else {
				cx, cy := x, y+gitDot+6.0+h/2.0
				if vertical {
					cx, cy = x-gitDot-6.0-w/2.0, y
				}
				grow(cx-w/2.0, cy-h/2.0, cx+w/2.0, cy+h/2.0)
				body.WriteString(fmt.Sprintf(`<g class="pele-commit-label">%s%s</g>`,
					back(cx, cy), LabelSVG(v.label, cx, cy, "", ctx.Theme, nil)))
			}
		}

		offset := gitDot + gitTagGap
		for idx := 0; idx < len(v.tags); idx++ {
			tIdx := idx
			if !vertical {
				tIdx = len(v.tags) - 1 - idx
			}
			tag := &v.tags[tIdx]
			w := gitTagWidth(tag)
			h := tag.Height
			left := x - w/2.0
			cy := y - offset - h/2.0
			if vertical {
				left = x + offset
				cy = y
				offset += w + 4.0
			} else {
				offset += h + 3.0
			}
			grow(left, cy-h/2.0, left+w, cy+h/2.0)
			body.WriteString(fmt.Sprintf(
				`<g class="pele-tag"><path d="M%s,%sL%s,%sH%sV%sH%sZ" fill="%s" stroke="%s" stroke-linejoin="round"/><circle cx="%s" cy="%s" r="1.5" fill="%s"/>%s</g>`,
				Num(left), Num(cy), Num(left+gitNotch), Num(cy-h/2.0), Num(left+w), Num(cy+h/2.0), Num(left+gitNotch),
				ctx.Theme.Surface(), ctx.Theme.Border(), Num(left+gitNotch), Num(cy), ctx.Theme.Border(),
				LabelSVG(tag, left+gitNotch+4.0+tag.Width/2.0, cy, tagTextAttrs, ctx.Theme, nil),
			))
		}

		mergeCls := ""
		if commit.CommitType == GitCommitMerge && effType != GitCommitMerge {
			mergeCls = " pele-commit-merge"
		}
		commitsSVG.WriteString(fmt.Sprintf(`<g class="pele-commit pele-commit-%s%s" data-id="%s">%s</g>`,
			effType.ClassName(), mergeCls, EscText(commit.ID), body.String()))
	}

	if minX > maxX {
		minX, minY, maxX, maxY = 0, 0, 0, 0
	}
	title := LayoutLabel(model.Title, false, ctx.Measurer, size, 4000.0, TextStyleBold, nil, nil)
	titleHeight := 0.0
	if title.Height > 0 {
		titleHeight = title.Height + 16.0
	}
	inner := math.Max(maxX-minX, title.Width)
	width := math.Ceil(inner + 2.0*pad)
	height := math.Ceil(maxY - minY + titleHeight + 2.0*pad)
	dx := pad - minX + (inner-(maxX-minX))/2.0
	dy := pad + titleHeight - minY

	titleAttrs := fmt.Sprintf(` class="pele-title" font-weight="%s"`, ctx.Theme.TitleWeight())
	var innerGroups strings.Builder
	if branchesSVG.Len() > 0 {
		innerGroups.WriteString(fmt.Sprintf(`<g class="pele-branches" fill="none" font-size="%s">%s</g>`, Num(medium), branchesSVG.String()))
	}
	if curves.Len() > 0 || lines.Len() > 0 {
		innerGroups.WriteString(fmt.Sprintf(`<g class="pele-edges" fill="none" stroke-width="2" stroke-linecap="round">%s%s</g>`, curves.String(), lines.String()))
	}
	if commitsSVG.Len() > 0 {
		innerGroups.WriteString(fmt.Sprintf(`<g class="pele-commits" font-size="%s" fill="%s">%s</g>`, Num(small), ctx.Theme.Muted(), commitsSVG.String()))
	}

	content := fmt.Sprintf(`%s<g %s>%s</g>`,
		LabelSVG(&title, width/2.0, pad+title.Height/2.0, titleAttrs, ctx.Theme, nil),
		TranslateAttr(dx, dy),
		innerGroups.String(),
	)
	return ctx.FinishPlain("gitGraph", width, height, size, Accessible{AccTitle: model.AccTitle, AccDescr: model.AccDescr}, content)
}
