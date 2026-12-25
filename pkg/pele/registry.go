package pele

import (
	"fmt"
	"maps"
	"slices"
	"sync"
	"unicode/utf8"
)

const (
	defaultLimit       = 50_000
	defaultOutputLimit = 4_000_000
	defaultMaxEdges    = 5_000
)

type parseOptions struct {
	Limit    int
	MaxEdges int
	Config   *DiagramConfig
}

func defaultRenderOptions() RenderOptions {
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

type intRendered struct {
	SVG    string
	Width  float64
	Height float64
	Links  []LinkInfo
}

type parseContext struct {
	Config     *DiagramConfig
	Title      string
	LineOffset int
	MaxEdges   int
	Origin     *sourceMap
}

type renderContext struct {
	Config     *DiagramConfig
	Options    *RenderOptions
	Responsive bool
	Theme      *SvgTheme
	Palette    *PaletteOverrides
	Measurer   TextMeasurer
	Icons      IconResolver
	Math       MathResolver
}

func (c *renderContext) SVGDoc(kind string, width, height, fontSize float64, acc accessible, content string) string {
	return svgDocument(kind, width, height, fontSize, c.Options, c.Responsive, c.Theme, c.Palette, acc, content)
}

func (c *renderContext) Finish(kind string, width, height, fontSize float64, acc accessible, content string, links []LinkInfo) intRendered {
	return intRendered{
		SVG:    c.SVGDoc(kind, width, height, fontSize, acc, content),
		Width:  width,
		Height: height,
		Links:  links,
	}
}

func (c *renderContext) FinishPlain(kind string, width, height, fontSize float64, acc accessible, content string) intRendered {
	return c.Finish(kind, width, height, fontSize, acc, content, nil)
}

// DiagramModel is implemented by every parsed Mermaid diagram model.
type diagramModel interface {
	DiagramType() DiagramType
	Render(ctx *renderContext) (intRendered, *Error)
}

// DiagramSpec is implemented by each diagram family so the registry can parse and dispatch uniformly.
type diagramSpec interface {
	DiagramType() DiagramType
	SectionName() string
	KeepComments() bool
	SupportsMath() bool
	ParseModel(src string, ctx *parseContext) (diagramModel, *Error)
}

// FuncDiagramSpec is a convenient adapter for registering diagram families.
type funcDiagramSpec struct {
	Type    DiagramType
	Section string
	Keep    bool
	Math    bool
	ParseFn func(src string, ctx *parseContext) (diagramModel, *Error)
}

func (f funcDiagramSpec) DiagramType() DiagramType { return f.Type }
func (f funcDiagramSpec) SectionName() string      { return f.Section }
func (f funcDiagramSpec) KeepComments() bool       { return f.Keep }
func (f funcDiagramSpec) SupportsMath() bool       { return f.Math }
func (f funcDiagramSpec) ParseModel(src string, ctx *parseContext) (diagramModel, *Error) {
	return f.ParseFn(src, ctx)
}

type parsedDiagram struct {
	DiagramType  DiagramType
	MermaidType  MermaidType
	Model        diagramModel
	Config       DiagramConfig
	SectionName  string
	SupportsMath bool
}

var (
	builtinOnce  sync.Once
	builtinMu    sync.RWMutex
	builtinSpecs = make(map[DiagramType]diagramSpec)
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
func registerBuiltin(spec diagramSpec) {
	builtinMu.Lock()
	builtinSpecs[spec.DiagramType()] = spec
	builtinMu.Unlock()
}

type registry struct {
	diagrams map[DiagramType]diagramSpec
}

func newRegistry() *registry {
	return &registry{diagrams: make(map[DiagramType]diagramSpec)}
}

func newBuiltinRegistry() *registry {
	ensureBuiltinsRegistered()
	r := newRegistry()
	builtinMu.RLock()
	maps.Copy(r.diagrams, builtinSpecs)
	builtinMu.RUnlock()
	return r
}

func (r *registry) Registered(dt DiagramType) bool {
	_, ok := r.diagrams[dt]
	return ok
}

func (r *registry) RegisteredCount() int {
	return len(r.diagrams)
}

func (r *registry) DetectType(text string) (DiagramType, bool) {
	pre, err := preprocess(text)
	if err != nil {
		return 0, false
	}
	return Detect(pre.Text)
}

func (r *registry) Supports(text string) bool {
	dt, ok := r.DetectType(text)
	return ok && r.Registered(dt)
}

func (r *registry) Parse(text string, options parseOptions) (*parsedDiagram, *Error) {
	limit := options.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if utf8.RuneCountInString(text) > limit {
		return nil, newError(fmt.Sprintf("Diagram source is longer than the limit of %d characters.", limit), ErrorLimit)
	}
	pre, err := preprocess(text)
	if err != nil {
		return nil, err
	}
	found, ok := detectDiagram(pre.Text)
	if !ok {
		return nil, newError("No diagram type detected for the given text.", ErrorUnsupportedDiagram)
	}
	diagram, ok := r.diagrams[found.DiagramType]
	if !ok {
		return nil, newError(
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
	parsedSrc := encodeEntities(body, nil) + "\n"
	origin := newSourceMap(parsedSrc, text, keepComments)
	title := ""
	if pre.Title != nil {
		title = *pre.Title
	}
	maxEdges := options.MaxEdges
	if maxEdges <= 0 {
		maxEdges = defaultMaxEdges
	}
	ctx := &parseContext{
		Config:     &cfg,
		Title:      title,
		LineOffset: pre.LineOffset,
		MaxEdges:   maxEdges,
		Origin:     origin,
	}
	model, err := diagram.ParseModel(parsedSrc, ctx)
	if err != nil {
		return nil, tagError(err, found)
	}
	return &parsedDiagram{
		DiagramType:  found.DiagramType,
		MermaidType:  found.MermaidType,
		Model:        model,
		Config:       cfg,
		SectionName:  diagram.SectionName(),
		SupportsMath: diagram.SupportsMath(),
	}, nil
}

func (r *registry) RenderModel(parsed *parsedDiagram, options RenderOptions) (*RenderResult, *Error) {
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
	theme := newSvgTheme(options.ThemeMode, options.FontFamily, options.FontFamilyMono)
	palette := buildPaletteOverrides(parsed.DiagramType, &parsed.Config.ThemeVariables)
	measurer := options.Measurer
	if measurer == nil {
		measurer = defaultMeasurer
	}
	var wrappedIcons IconResolver
	if options.Icons != nil {
		fn := options.Icons
		wrappedIcons = func(name string) string { return fn(decodeEntities(name)) }
	}
	var mathRef MathResolver
	if parsed.SupportsMath {
		mathRef = options.Math
	}
	ctx := &renderContext{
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
		return nil, tagError(err, found)
	}
	outLimit := options.OutputLimit
	if outLimit <= 0 {
		outLimit = defaultOutputLimit
	}
	if len(rendered.SVG) > outLimit {
		return nil, newError(
			fmt.Sprintf("Diagram output is longer than the limit of %d characters.", outLimit),
			ErrorLimit,
		).WithDetected(found)
	}
	for i := range rendered.Links {
		rendered.Links[i].ID = decodeEntities(rendered.Links[i].ID)
	}
	hitMap := buildDiagramHitMap(parsed.Model, rendered.SVG, rendered.Width, rendered.Height, rendered.Links)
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

func (r *registry) Render(text string, options RenderOptions) (*RenderResult, *Error) {
	parsed, err := r.Parse(text, parseOptions{
		Limit:    options.Limit,
		MaxEdges: options.MaxEdges,
		Config:   options.Config,
	})
	if err != nil {
		return nil, err
	}
	return r.RenderModel(parsed, options)
}

func tagError(err *Error, found Detected) *Error {
	return err.WithDetected(found).RestoreWrittenCodes()
}

var (
	defaultRegOnce sync.Once
	defaultReg     *registry
)

func defaultRegistry() *registry {
	defaultRegOnce.Do(func() {
		defaultReg = newBuiltinRegistry()
	})
	return defaultReg
}

func detectType(text string) (DiagramType, bool) {
	return defaultRegistry().DetectType(text)
}

func supports(text string) bool {
	return defaultRegistry().Supports(text)
}

func parse(text string, options parseOptions) (*parsedDiagram, *Error) {
	return defaultRegistry().Parse(text, options)
}

func renderModel(parsed *parsedDiagram, options RenderOptions) (*RenderResult, *Error) {
	return defaultRegistry().RenderModel(parsed, options)
}
