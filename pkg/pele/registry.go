package pele

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

const (
	DefaultLimit       = 50_000
	DefaultOutputLimit = 4_000_000
	DefaultMaxEdges    = 5_000
)

type IconResolver func(name string) string

type MathSvg struct {
	SVG    string
	Width  float64
	Height float64
}

type MathResolver func(tex string, fontSize float64) *MathSvg

type MonospacePart uint8

const (
	MonoMembers MonospacePart = iota
	MonoAttributes
	MonoFiles
	MonoMessages
)

type ParseOptions struct {
	Limit    int
	MaxEdges int
	Config   *DiagramConfig
}

type RenderOptions struct {
	Measurer            TextMeasurer
	ThemeMode           ThemeMode
	FontFamily          string
	FontFamilyMono      string
	Monospace           []MonospacePart
	FontSize            *float64
	IDPrefix            string
	Responsive          *bool
	MaxWidth            *float64
	AutoDirection       *bool
	DirectionBreakpoint *float64
	Padding             *float64
	Limit               int
	OutputLimit         int
	MaxEdges            int
	LinkSchemes         []string
	ImageSchemes        []string
	DisableLinks        bool
	DisableImages       bool
	LinkRel             *string
	Icons               IconResolver
	Math                MathResolver
	Config              *DiagramConfig
	NowMs               *int64
}

func DefaultRenderOptions() RenderOptions {
	return RenderOptions{
		ThemeMode: ThemeModeLight(),
	}
}

func (o *RenderOptions) LinksEnabled() bool {
	if o == nil {
		return true
	}
	return !o.DisableLinks
}

func (o *RenderOptions) ImagesEnabled() bool {
	if o == nil {
		return true
	}
	return !o.DisableImages
}

func (o *RenderOptions) HasMonospace(part MonospacePart) bool {
	if o == nil {
		return false
	}
	return slices.Contains(o.Monospace, part)
}

type LinkInfo struct {
	ID       string
	Href     string
	Internal bool
}

type Rendered struct {
	SVG    string
	Width  float64
	Height float64
	Links  []LinkInfo
}

type RenderResult struct {
	DiagramType DiagramType
	MermaidType MermaidType
	SVG         string
	Width       float64
	Height      float64
	Links       []LinkInfo
	HitMap      DiagramHitMap
	Theme       *SvgTheme
}

type ParseContext struct {
	Config     *DiagramConfig
	Title      string
	LineOffset int
	MaxEdges   int
	Origin     *SourceMap
}

type RenderContext struct {
	Config     *DiagramConfig
	Options    *RenderOptions
	Responsive bool
	Theme      *SvgTheme
	Palette    *PaletteOverrides
	Measurer   TextMeasurer
	Icons      IconResolver
	Math       MathResolver
}

func (c *RenderContext) SVGDoc(kind string, width, height, fontSize float64, acc Accessible, content string) string {
	return SVGDocument(kind, width, height, fontSize, c.Options, c.Responsive, c.Theme, c.Palette, acc, content)
}

func (c *RenderContext) Finish(kind string, width, height, fontSize float64, acc Accessible, content string, links []LinkInfo) Rendered {
	return Rendered{
		SVG:    c.SVGDoc(kind, width, height, fontSize, acc, content),
		Width:  width,
		Height: height,
		Links:  links,
	}
}

func (c *RenderContext) FinishPlain(kind string, width, height, fontSize float64, acc Accessible, content string) Rendered {
	return c.Finish(kind, width, height, fontSize, acc, content, nil)
}

// DiagramModel is implemented by every parsed Mermaid diagram model.
type DiagramModel interface {
	DiagramType() DiagramType
	Render(ctx *RenderContext) (Rendered, *PeleError)
}

// DiagramSpec is implemented by each diagram family so the registry can parse and dispatch uniformly.
type DiagramSpec interface {
	DiagramType() DiagramType
	SectionName() string
	KeepComments() bool
	SupportsMath() bool
	ParseModel(src string, ctx *ParseContext) (DiagramModel, *PeleError)
}

// FuncDiagramSpec is a convenient adapter for registering diagram families.
type FuncDiagramSpec struct {
	Type    DiagramType
	Section string
	Keep    bool
	Math    bool
	ParseFn func(src string, ctx *ParseContext) (DiagramModel, *PeleError)
}

func (f FuncDiagramSpec) DiagramType() DiagramType { return f.Type }
func (f FuncDiagramSpec) SectionName() string      { return f.Section }
func (f FuncDiagramSpec) KeepComments() bool       { return f.Keep }
func (f FuncDiagramSpec) SupportsMath() bool       { return f.Math }
func (f FuncDiagramSpec) ParseModel(src string, ctx *ParseContext) (DiagramModel, *PeleError) {
	return f.ParseFn(src, ctx)
}

type ParsedDiagram struct {
	DiagramType  DiagramType
	MermaidType  MermaidType
	Model        DiagramModel
	Config       DiagramConfig
	SectionName  string
	SupportsMath bool
}

var (
	builtinOnce  sync.Once
	builtinMu    sync.RWMutex
	builtinSpecs = make(map[DiagramType]DiagramSpec)
)

func ensureBuiltinsRegistered() {
	builtinOnce.Do(func() {
		registerDiag_agentflow()
		registerDiag_architecture()
		registerDiag_block()
		registerDiag_c4()
		registerDiag_class()
		registerDiag_cynefin()
		registerDiag_er()
		registerDiag_eventmodeling()
		registerDiag_flowchart()
		registerDiag_gantt()
		registerDiag_git()
		registerDiag_info()
		registerDiag_ishikawa()
		registerDiag_journey()
		registerDiag_kanban()
		registerDiag_mindmap()
		registerDiag_packet()
		registerDiag_pie()
		registerDiag_quadrant()
		registerDiag_radar()
		registerDiag_railroad()
		registerDiag_requirement()
		registerDiag_sankey()
		registerDiag_sequence()
		registerDiag_state()
		registerDiag_swimlane()
		registerDiag_timeline()
		registerDiag_treemap()
		registerDiag_treeview()
		registerDiag_usecase()
		registerDiag_venn()
		registerDiag_wardley()
		registerDiag_xychart()
	})
}

// RegisterBuiltin registers a built-in diagram spec (called from init() in diagram files).
func RegisterBuiltin(spec DiagramSpec) {
	builtinMu.Lock()
	builtinSpecs[spec.DiagramType()] = spec
	builtinMu.Unlock()
}

type Registry struct {
	diagrams map[DiagramType]DiagramSpec
}

func NewRegistry() *Registry {
	return &Registry{diagrams: make(map[DiagramType]DiagramSpec)}
}

func NewBuiltinRegistry() *Registry {
	ensureBuiltinsRegistered()
	r := NewRegistry()
	builtinMu.RLock()
	maps.Copy(r.diagrams, builtinSpecs)
	builtinMu.RUnlock()
	return r
}

func (r *Registry) Register(spec DiagramSpec) {
	r.diagrams[spec.DiagramType()] = spec
}

func (r *Registry) Registered(dt DiagramType) bool {
	_, ok := r.diagrams[dt]
	return ok
}

func (r *Registry) RegisteredCount() int {
	return len(r.diagrams)
}

func (r *Registry) DetectType(text string) (DiagramType, bool) {
	pre, err := Preprocess(text)
	if err != nil {
		return 0, false
	}
	return Detect(pre.Text)
}

func (r *Registry) Supports(text string) bool {
	dt, ok := r.DetectType(text)
	return ok && r.Registered(dt)
}

func (r *Registry) Parse(text string, options ParseOptions) (*ParsedDiagram, *PeleError) {
	limit := options.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	if utf8.RuneCountInString(text) > limit {
		return nil, NewPeleError(fmt.Sprintf("Diagram source is longer than the limit of %d characters.", limit), ErrorLimit)
	}
	pre, err := Preprocess(text)
	if err != nil {
		return nil, err
	}
	found, ok := DetectDiagram(pre.Text)
	if !ok {
		return nil, NewPeleError("No diagram type detected for the given text.", ErrorUnsupportedDiagram)
	}
	diagram, ok := r.diagrams[found.DiagramType]
	if !ok {
		return nil, NewPeleError(
			fmt.Sprintf(`Diagram type "%s" is not supported yet.`, found.DiagramType.String()),
			ErrorUnsupportedDiagram,
		).WithDetected(found)
	}
	cfg := pre.Config
	if options.Config != nil {
		merged := options.Config.Clone()
		merged.MergeOver(&pre.Config)
		cfg = merged
	}
	keepComments := diagram.KeepComments()
	body := pre.Text
	if keepComments {
		body = pre.WithComments
	}
	parsedSrc := EncodeEntities(body, nil) + "\n"
	origin := NewSourceMap(parsedSrc, text, keepComments)
	title := ""
	if pre.Title != nil {
		title = *pre.Title
	}
	maxEdges := options.MaxEdges
	if maxEdges <= 0 {
		maxEdges = DefaultMaxEdges
	}
	ctx := &ParseContext{
		Config:     &cfg,
		Title:      title,
		LineOffset: pre.LineOffset,
		MaxEdges:   maxEdges,
		Origin:     origin,
	}
	model, err := diagram.ParseModel(parsedSrc, ctx)
	if err != nil {
		return nil, tagPeleError(err, found)
	}
	return &ParsedDiagram{
		DiagramType:  found.DiagramType,
		MermaidType:  found.MermaidType,
		Model:        model,
		Config:       cfg,
		SectionName:  diagram.SectionName(),
		SupportsMath: diagram.SupportsMath(),
	}, nil
}

func (r *Registry) RenderModel(parsed *ParsedDiagram, options RenderOptions) (*RenderResult, *PeleError) {
	section := parsed.SectionName
	if section == "" {
		section = parsed.DiagramType.String()
	}
	fixed := false
	if umw := parsed.Config.SectionUseMaxWidth(section); umw != nil && !*umw {
		fixed = true
	}
	responsive := !fixed
	if options.Responsive != nil {
		responsive = *options.Responsive
	}
	theme := NewSvgTheme(options.ThemeMode, options.FontFamily, options.FontFamilyMono)
	palette := BuildPaletteOverrides(parsed.DiagramType, &parsed.Config.ThemeVariables)
	measurer := options.Measurer
	if measurer == nil {
		measurer = DefaultMeasurer
	}
	var wrappedIcons IconResolver
	if options.Icons != nil {
		fn := options.Icons
		wrappedIcons = func(name string) string { return fn(DecodeEntities(name)) }
	}
	var mathRef MathResolver
	if parsed.SupportsMath {
		mathRef = options.Math
	}
	ctx := &RenderContext{
		Config:     &parsed.Config,
		Options:    &options,
		Responsive: responsive,
		Theme:      theme,
		Palette:    &palette,
		Measurer:   measurer,
		Icons:      wrappedIcons,
		Math:       mathRef,
	}
	found := Detected{
		DiagramType: parsed.DiagramType,
		MermaidType: parsed.MermaidType,
	}
	rendered, err := parsed.Model.Render(ctx)
	if err != nil {
		return nil, tagPeleError(err, found)
	}
	outLimit := options.OutputLimit
	if outLimit <= 0 {
		outLimit = DefaultOutputLimit
	}
	if len(rendered.SVG) > outLimit {
		return nil, NewPeleError(
			fmt.Sprintf("Diagram output is longer than the limit of %d characters.", outLimit),
			ErrorLimit,
		).WithDetected(found)
	}
	for i := range rendered.Links {
		rendered.Links[i].ID = DecodeEntities(rendered.Links[i].ID)
	}
	hitMap := BuildDiagramHitMap(parsed.Model, rendered.SVG, rendered.Width, rendered.Height, rendered.Links)
	return &RenderResult{
		DiagramType: parsed.DiagramType,
		MermaidType: parsed.MermaidType,
		SVG:         rendered.SVG,
		Width:       rendered.Width,
		Height:      rendered.Height,
		Links:       rendered.Links,
		HitMap:      hitMap,
		Theme:       theme,
	}, nil
}

func (r *Registry) Render(text string, options RenderOptions) (*RenderResult, *PeleError) {
	parsed, err := r.Parse(text, ParseOptions{
		Limit:    options.Limit,
		MaxEdges: options.MaxEdges,
		Config:   options.Config,
	})
	if err != nil {
		return nil, err
	}
	return r.RenderModel(parsed, options)
}

func tagPeleError(err *PeleError, found Detected) *PeleError {
	return err.WithDetected(found).RestoreWrittenCodes()
}

var (
	defaultRegOnce sync.Once
	defaultReg     *Registry
)

func DefaultRegistry() *Registry {
	defaultRegOnce.Do(func() {
		defaultReg = NewBuiltinRegistry()
	})
	return defaultReg
}

func DetectType(text string) (DiagramType, bool) {
	return DefaultRegistry().DetectType(text)
}

func Supports(text string) bool {
	return DefaultRegistry().Supports(text)
}

func Parse(text string, options ParseOptions) (*ParsedDiagram, *PeleError) {
	return DefaultRegistry().Parse(text, options)
}

func RenderModel(parsed *ParsedDiagram, options RenderOptions) (*RenderResult, *PeleError) {
	return DefaultRegistry().RenderModel(parsed, options)
}

func Render(text string, options RenderOptions) (*RenderResult, *PeleError) {
	return DefaultRegistry().Render(text, options)
}

type Preprocessed struct {
	Text         string
	Title        *string
	Config       DiagramConfig
	RawConfig    *YamlMap
	WithComments string
	LineOffset   int
}

func NormalizeLineBreaks(text string) string {
	if !strings.ContainsRune(text, '\r') {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(text); i++ {
		if text[i] == '\r' {
			if i+1 < len(text) && text[i+1] == '\n' {
				i++
			}
			out.WriteByte('\n')
		} else {
			out.WriteByte(text[i])
		}
	}
	return out.String()
}

func CleanupComments(text string, steps *[][]Edit) string {
	without := text
	if strings.Contains(text, "%%") {
		without = removeCommentLines(text, steps)
	}
	trimmed := strings.TrimLeftFunc(without, unicode.IsSpace)
	dropped := len(without) - len(trimmed)
	if steps != nil {
		*steps = append(*steps, []Edit{{From: 0, To: dropped, Length: 0}})
	}
	return trimmed
}

func removeCommentLines(text string, steps *[][]Edit) string {
	var out strings.Builder
	out.Grow(len(text))
	var edits []Edit
	i := 0
	last := 0
	for i < len(text) {
		lineStart := i
		lineEnd := len(text)
		if rel := strings.IndexByte(text[i:], '\n'); rel >= 0 {
			lineEnd = i + rel
		}
		next := lineEnd
		if lineEnd < len(text) {
			next = lineEnd + 1
		}
		line := text[lineStart:lineEnd]
		trimmed := strings.TrimLeftFunc(line, unicode.IsSpace)
		if after, ok := strings.CutPrefix(trimmed, "%%"); ok && !strings.HasPrefix(after, "{") && after != "" {
			out.WriteString(text[last:lineStart])
			edits = append(edits, Edit{From: lineStart, To: next, Length: 0})
			last = next
		}
		i = next
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

type frontMatter struct {
	indent string
	body   string
	length int
}

func matchFrontMatter(text string) (*frontMatter, bool) {
	cursor := 0
	for cursor < len(text) {
		r, sz := utf8.DecodeRuneInString(text[cursor:])
		if unicode.IsSpace(r) && r != '\n' && r != '\r' {
			cursor += sz
		} else {
			break
		}
	}
	indent := text[:cursor]
	if !strings.HasPrefix(text[cursor:], "---") {
		return nil, false
	}
	var openingEnds []int
	i := cursor + 3
	for i < len(text) {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if !unicode.IsSpace(r) {
			break
		}
		if r == '\n' || r == '\r' {
			openingEnds = append(openingEnds, i)
		}
		i += sz
	}
	if len(openingEnds) == 0 {
		return nil, false
	}
	fence := indent + "---"
	closingEnd := func(at int) (int, bool) {
		if at >= len(text) {
			return 0, false
		}
		r, _ := utf8.DecodeRuneInString(text[at:])
		if r != '\n' && r != '\r' {
			return 0, false
		}
		afterNL := at + 1
		if afterNL > len(text) || !strings.HasPrefix(text[afterNL:], fence) {
			return 0, false
		}
		last := -1
		j := afterNL + len(fence)
		for j < len(text) {
			c, sz := utf8.DecodeRuneInString(text[j:])
			if !unicode.IsSpace(c) {
				break
			}
			if c == '\n' || c == '\r' {
				last = j
			}
			j += sz
		}
		if last < 0 {
			return 0, false
		}
		return last, true
	}
	needle := "\n" + fence
	lastFence := -1
	searchEnd := len(text)
	for {
		idx := strings.LastIndex(text[:searchEnd], needle)
		if idx < 0 || idx <= openingEnds[0] {
			break
		}
		if _, ok := closingEnd(idx); ok {
			lastFence = idx
			break
		}
		searchEnd = idx
	}
	if lastFence < 0 {
		return nil, false
	}
	openingEnd := openingEnds[0]
	for _, cand := range openingEnds {
		if cand < lastFence {
			openingEnd = cand
		}
	}
	bodyStart := openingEnd + 1
	searchFrom := max(bodyStart-1, 0)
	for searchFrom <= lastFence {
		rel := strings.Index(text[searchFrom:], needle)
		if rel < 0 {
			break
		}
		idx := searchFrom + rel
		if idx > lastFence {
			break
		}
		if idx >= bodyStart {
			if end, ok := closingEnd(idx); ok {
				return &frontMatter{
					indent: indent,
					body:   text[bodyStart:idx],
					length: end + 1,
				}, true
			}
		}
		searchFrom = idx + 1
	}
	return nil, false
}

func normalizeHTMLAttrQuotes(text string) string {
	lastClose := strings.LastIndexByte(text, '>')
	if lastClose < 0 || !strings.ContainsRune(text[:lastClose], '<') {
		return text
	}
	prefix := text[:lastClose+1]
	var out strings.Builder
	out.Grow(len(text))
	for i := 0; i < len(prefix); {
		if prefix[i] == '<' {
			j := i + 1
			for j < len(prefix) && IsWord(rune(prefix[j])) {
				j++
			}
			if j > i+1 {
				if rel := strings.IndexByte(prefix[j:], '>'); rel >= 0 {
					closeIdx := j + rel
					out.WriteString(prefix[i:j])
					attrs := prefix[j:closeIdx]
					for k := 0; k < len(attrs); {
						if attrs[k] == '=' && k+1 < len(attrs) && attrs[k+1] == '"' {
							if qrel := strings.IndexByte(attrs[k+2:], '"'); qrel >= 0 {
								out.WriteString("='")
								out.WriteString(attrs[k+2 : k+2+qrel])
								out.WriteByte('\'')
								k = k + 2 + qrel + 1
								continue
							}
						}
						r, sz := utf8.DecodeRuneInString(attrs[k:])
						out.WriteRune(r)
						k += sz
					}
					out.WriteByte('>')
					i = closeIdx + 1
					continue
				}
			}
		}
		r, sz := utf8.DecodeRuneInString(prefix[i:])
		out.WriteRune(r)
		i += sz
	}
	out.WriteString(text[lastClose+1:])
	return out.String()
}

func extractDirectives(text string, rawConfig *YamlMap, steps *[][]Edit) string {
	if !strings.Contains(text, "%%{") {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	var edits []Edit
	cursor := 0
	for {
		rel := strings.Index(text[cursor:], "%%{")
		if rel < 0 {
			break
		}
		start := cursor + rel
		innerStart := start + 3
		innerEnd := len(text)
		end := len(text)
		if r := strings.Index(text[innerStart:], "}%%"); r >= 0 {
			innerEnd = innerStart + r
			end = innerEnd + 3
		}
		body := strings.TrimSpace(text[innerStart:innerEnd])
		parseDirectiveBody(body, rawConfig)
		out.WriteString(text[cursor:start])
		edits = append(edits, Edit{From: start, To: end, Length: 0})
		cursor = end
	}
	out.WriteString(text[cursor:])
	if steps != nil {
		*steps = append(*steps, edits)
	}
	return out.String()
}

func parseDirectiveBody(body string, rawConfig *YamlMap) {
	normalized := strings.ReplaceAll(body, "'", "\"")
	i := 0
	for i < len(normalized) && IsWord(rune(normalized[i])) {
		i++
	}
	if i == 0 {
		return
	}
	kind := normalized[:i]
	if strings.EqualFold(kind, "wrap") {
		rawConfig.Set("wrap", YamlBoolVal(true))
		return
	}
	if strings.EqualFold(kind, "init") || strings.EqualFold(kind, "initialize") {
		rest := strings.TrimSpace(normalized[i:])
		rest = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
		if rest != "" {
			if val, err := ParseJSONToYAML(rest); err == nil {
				if m, ok := val.AsMap(); ok {
					MergeYAMLMaps(rawConfig, m)
				}
			}
		}
	}
}

func Preprocess(source string) (Preprocessed, *PeleError) {
	return PreprocessWithSteps(source, nil)
}

func PreprocessWithSteps(source string, steps *[][]Edit) (Preprocessed, *PeleError) {
	text := NormalizeLineBreaks(source)
	text = normalizeHTMLAttrQuotes(text)

	rawConfig := NewYamlMap()
	var title *string
	lineOffset := 0

	if strings.Contains(text, "---") {
		if front, ok := matchFrontMatter(text); ok {
			body := front.body
			if front.indent != "" {
				lines := strings.Split(body, "\n")
				for i, l := range lines {
					lines[i] = strings.TrimPrefix(l, front.indent)
				}
				body = strings.Join(lines, "\n")
			}
			parsed, err := ParseYAML(body)
			if err != nil {
				return Preprocessed{}, NewPeleError(fmt.Sprintf("Front matter is not valid YAML. %s", err.Error()), ErrorSyntax)
			}
			if m, ok := parsed.AsMap(); ok {
				if t, ok := m.Get("title"); ok && t.IsTruthy() {
					s := t.ToDisplayString()
					title = &s
				}
				if cfgVal, ok := m.Get("config"); ok {
					if cfgMap, ok := cfgVal.AsMap(); ok {
						MergeYAMLMaps(rawConfig, cfgMap)
					}
				}
				if dm, ok := m.Get("displayMode"); ok && dm.IsTruthy() {
					var ganttMap *YamlMap
					if cur := rawConfig.GetPtr("gantt"); cur != nil && cur.Kind == YamlMapKind && cur.Map != nil {
						ganttMap = cur.Map
					} else {
						ganttMap = NewYamlMap()
						rawConfig.Set("gantt", YamlMapVal(ganttMap))
					}
					ganttMap.Set("displayMode", YamlStrVal(dm.ToDisplayString()))
				}
			}
			lineOffset = strings.Count(text[:front.length], "\n")
			text = text[front.length:]
			if steps != nil {
				*steps = append(*steps, []Edit{{From: 0, To: front.length, Length: 0}})
			}
		}
	}

	text = extractDirectives(text, rawConfig, steps)
	cleaned := CleanupComments(text, nil)
	cfg := DiagramConfigFromYAMLMap(rawConfig)
	return Preprocessed{
		Text:         cleaned,
		Title:        title,
		Config:       cfg,
		RawConfig:    rawConfig,
		WithComments: text,
		LineOffset:   lineOffset,
	}, nil
}

func findPreprocessLineEnd(text string, from int) int {
	for i := from; i < len(text); {
		r, sz := utf8.DecodeRuneInString(text[i:])
		if IsLineEnd(r) {
			return i
		}
		i += sz
	}
	return len(text)
}

func dropColorSemicolons(text, keyword string, steps *[][]Edit) string {
	var edits []Edit
	from := strings.Index(text, keyword)
	if from < 0 {
		if steps != nil {
			*steps = append(*steps, edits)
		}
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	last := 0
	for {
		lineEnd := findPreprocessLineEnd(text, from)
		afterColon := false
		hash := -1
		for i := from + len(keyword); i < lineEnd; {
			r, sz := utf8.DecodeRuneInString(text[i:])
			if r == ':' {
				afterColon = true
			} else if r == '#' {
				if afterColon {
					hash = i
					break
				}
			} else if IsSpace(r) {
				afterColon = false
			}
			i += sz
		}
		if hash >= 0 {
			if semi := strings.LastIndexByte(text[:lineEnd], ';'); semi > hash {
				edits = append(edits, Edit{From: semi, To: semi + 1, Length: 0})
				out.WriteString(text[last:semi])
				last = semi + 1
			}
		}
		if lineEnd >= len(text) {
			break
		}
		_, sz := utf8.DecodeRuneInString(text[lineEnd:])
		nextStart := lineEnd + sz
		if nextStart >= len(text) {
			break
		}
		rel := strings.Index(text[nextStart:], keyword)
		if rel < 0 {
			break
		}
		from = nextStart + rel
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

// EncodeEntities encodes Mermaid `#name;` / `#35;` codes behind placeholders so `#` and `;` survive lexing.
func EncodeEntities(text string, steps *[][]Edit) string {
	if !strings.ContainsRune(text, '#') {
		return text
	}
	t1 := dropColorSemicolons(text, "style", steps)
	t2 := dropColorSemicolons(t1, "classDef", steps)
	var edits []Edit
	var out strings.Builder
	out.Grow(len(t2))
	i := 0
	last := 0
	for i < len(t2) {
		if t2[i] == '#' {
			j := i + 1
			for j < len(t2) && IsWord(rune(t2[j])) {
				j++
			}
			if j > i+1 && j < len(t2) && t2[j] == ';' {
				inner := t2[i+1 : j]
				rest := strings.TrimPrefix(inner, "+")
				isInt := len(rest) > 0
				for k := 0; k < len(rest); k++ {
					if rest[k] < '0' || rest[k] > '9' {
						isInt = false
						break
					}
				}
				prefix := "ﬂ°"
				if isInt {
					prefix = "ﬂ°°"
				}
				code := prefix + inner + "¶ß"
				out.WriteString(t2[last:i])
				out.WriteString(code)
				edits = append(edits, Edit{From: i, To: j + 1, Length: len(code)})
				i = j + 1
				last = i
				continue
			}
		}
		i++
	}
	if steps != nil {
		*steps = append(*steps, edits)
	}
	if last == 0 {
		return t2
	}
	out.WriteString(t2[last:])
	return out.String()
}

// StreamingMermaidPrefix is a repaired Mermaid prefix ready for progressive streaming layout.
type StreamingMermaidPrefix struct {
	Source            string
	CompleteLines     int
	SyntheticClosures int
}

type openBlock uint8

const (
	openBlockEnd openBlock = iota
	openBlockBrace
)

type headerFamily uint8

const (
	headerFlowchart headerFamily = iota
	headerSequence
	headerState
	headerClass
	headerEr
	headerOther
)

// RepairStreamingPrefix repairs a streaming Mermaid source prefix up to the last complete `\n`-terminated line.
func RepairStreamingPrefix(source string) (StreamingMermaidPrefix, bool) {
	before, _, ok0 := strings.CutLast(source, "\n")
	if !ok0 {
		return StreamingMermaidPrefix{}, false
	}
	complete := before
	rawLines := strings.Split(strings.ReplaceAll(complete, "\r\n", "\n"), "\n")

	for len(rawLines) > 0 && isStreamBlankOrComment(rawLines[len(rawLines)-1]) {
		rawLines = rawLines[:len(rawLines)-1]
	}
	if len(rawLines) == 0 {
		return StreamingMermaidPrefix{}, false
	}

	bodyStart := 0
	for bodyStart < len(rawLines) && isStreamBlankOrComment(rawLines[bodyStart]) {
		bodyStart++
	}
	if bodyStart < len(rawLines) && strings.TrimSpace(rawLines[bodyStart]) == "---" {
		closed := -1
		for i := bodyStart + 1; i < len(rawLines); i++ {
			if strings.TrimSpace(rawLines[i]) == "---" {
				closed = i
				break
			}
		}
		if closed < 0 {
			return StreamingMermaidPrefix{}, false
		}
		bodyStart = closed + 1
		for bodyStart < len(rawLines) && isStreamBlankOrComment(rawLines[bodyStart]) {
			bodyStart++
		}
	}

	if bodyStart >= len(rawLines) {
		return StreamingMermaidPrefix{}, false
	}
	family, ok := classifyStreamHeader(strings.TrimSpace(rawLines[bodyStart]))
	if !ok {
		return StreamingMermaidPrefix{}, false
	}

	keptEnd := len(rawLines)
	for range 3 {
		for keptEnd > bodyStart+1 && isStreamBlankOrComment(rawLines[keptEnd-1]) {
			keptEnd--
		}
		if keptEnd <= bodyStart+1 {
			break
		}
		tail := strings.TrimSpace(rawLines[keptEnd-1])
		if isStreamDanglingTail(tail, family) {
			keptEnd--
		} else {
			break
		}
	}

	bodyCount := 0
	for _, l := range rawLines[bodyStart+1 : keptEnd] {
		if !isStreamBlankOrComment(l) {
			bodyCount++
		}
	}
	if bodyCount == 0 {
		return StreamingMermaidPrefix{}, false
	}

	kept := rawLines[:keptEnd]
	var stack []openBlock
	for _, rawLine := range kept[bodyStart+1:] {
		trimmed := strings.TrimSpace(rawLine)
		if trimmed == "" || strings.HasPrefix(trimmed, "%%") {
			continue
		}
		stack = updateStreamBlockStack(stack, trimmed, family)
	}

	var out strings.Builder
	out.Grow(len(complete) + len(stack)*6 + 2)
	for idx, line := range kept {
		if idx > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(line)
	}
	syntheticClosures := len(stack)
	for _, s := range slices.Backward(stack) {
		out.WriteByte('\n')
		if s == openBlockEnd {
			out.WriteString("end")
		} else {
			out.WriteByte('}')
		}
	}
	return StreamingMermaidPrefix{
		Source:            out.String(),
		CompleteLines:     len(kept),
		SyntheticClosures: syntheticClosures,
	}, true
}

func isStreamBlankOrComment(line string) bool {
	t := strings.TrimSpace(line)
	return t == "" || strings.HasPrefix(t, "%%")
}

func classifyStreamHeader(trimmed string) (headerFamily, bool) {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return 0, false
	}
	lower := strings.ToLower(fields[0])
	switch {
	case lower == "flowchart" || lower == "flowchart-v2" || lower == "flowchart-elk" || lower == "graph":
		return headerFlowchart, true
	case lower == "sequencediagram":
		return headerSequence, true
	case strings.HasPrefix(lower, "statediagram"):
		return headerState, true
	case strings.HasPrefix(lower, "classdiagram"):
		return headerClass, true
	case lower == "erdiagram":
		return headerEr, true
	default:
		switch lower {
		case "gantt", "timeline", "kanban", "gitgraph", "mindmap", "pie", "quadrantchart",
			"xychart-beta", "xychart", "journey", "sankey-beta", "sankey", "block-beta", "block",
			"architecture-beta", "architecture", "c4context", "c4container", "c4component",
			"c4dynamic", "c4deployment", "requirementdiagram", "radar-beta", "packet-beta",
			"treemap-beta", "treemap", "venn", "venn-beta", "swimlane", "swimlane-beta",
			"agentflow", "agentflow-beta", "cynefin-beta", "wardley-beta", "usecase-beta",
			"ishikawa-beta", "ishikawa", "treeview-beta", "eventmodeling", "info",
			"railroad-beta", "railroad-ebnf-beta", "railroad-abnf-beta", "railroad-peg-beta":
			return headerOther, true
		}
	}
	return 0, false
}

func firstKeyword(trimmed string) string {
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return ""
	}
	return strings.ToLower(fields[0])
}

func opensEndBlock(trimmed string, family headerFamily) bool {
	kw := firstKeyword(trimmed)
	switch family {
	case headerSequence:
		switch kw {
		case "loop", "alt", "opt", "par", "critical", "break", "rect", "box":
			return true
		}
		return false
	default:
		return kw == "subgraph"
	}
}

func isBranchDivider(trimmed string, family headerFamily) bool {
	if family != headerSequence {
		return false
	}
	switch firstKeyword(trimmed) {
	case "else", "and", "option":
		return true
	}
	return false
}

func lineBraceDelta(trimmed string) (int, int) {
	opens, closes := 0, 0
	inQuotes := false
	prevEscape := false
	for _, ch := range trimmed {
		if prevEscape {
			prevEscape = false
			continue
		}
		if ch == '\\' && inQuotes {
			prevEscape = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
			continue
		}
		if !inQuotes {
			if ch == '{' {
				opens++
			} else if ch == '}' {
				closes++
			}
		}
	}
	return opens, closes
}

func updateStreamBlockStack(stack []openBlock, trimmed string, family headerFamily) []openBlock {
	if strings.EqualFold(trimmed, "end") {
		for i, s := range slices.Backward(stack) {
			if s == openBlockEnd {
				return append(stack[:i], stack[i+1:]...)
			}
		}
		return stack
	}
	if opensEndBlock(trimmed, family) {
		return append(stack, openBlockEnd)
	}
	if family == headerClass || family == headerEr || family == headerState {
		opens, closes := lineBraceDelta(trimmed)
		if opens > closes {
			for k := 0; k < opens-closes; k++ {
				stack = append(stack, openBlockBrace)
			}
		} else if closes > opens {
			for k := 0; k < closes-opens; k++ {
				for i, s := range slices.Backward(stack) {
					if s == openBlockBrace {
						stack = append(stack[:i], stack[i+1:]...)
						break
					}
				}
			}
		}
	}
	return stack
}

func hasUnbalancedQuotes(trimmed string) bool {
	inQuotes := false
	prevEscape := false
	for _, ch := range trimmed {
		if prevEscape {
			prevEscape = false
			continue
		}
		if ch == '\\' && inQuotes {
			prevEscape = true
			continue
		}
		if ch == '"' {
			inQuotes = !inQuotes
		}
	}
	return inQuotes
}

func isStreamDanglingTail(trimmed string, family headerFamily) bool {
	if opensEndBlock(trimmed, family) || isBranchDivider(trimmed, family) {
		return true
	}
	if (family == headerClass || family == headerEr || family == headerState) && strings.HasSuffix(trimmed, "{") {
		return true
	}
	if hasUnbalancedQuotes(trimmed) {
		return true
	}
	if family == headerFlowchart || family == headerState || family == headerClass {
		for _, suffix := range []string{"-->", "---", "-.->", "==>", "-->|", "--->", "--x", "--o", "<-->", ":::", "direction"} {
			if strings.HasSuffix(trimmed, suffix) {
				return true
			}
		}
	}
	if family == headerSequence && strings.HasSuffix(trimmed, ":") && !strings.Contains(trimmed, "->>") && !strings.Contains(trimmed, "-->") {
		return true
	}
	return false
}
