package pele

import (
	"fmt"
	"maps"
	"slices"
	"sync"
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
