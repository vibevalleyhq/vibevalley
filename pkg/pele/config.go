package pele

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"
)

type FlowchartConfig struct {
	Curve         *string
	NodeSpacing   *float64
	RankSpacing   *float64
	WrappingWidth *float64
	InheritDir    bool
	UseMaxWidth   *bool
}

type MessageAlign int

const (
	MessageAlignCenter MessageAlign = iota
	MessageAlignLeft
	MessageAlignRight
)

type SequenceConfig struct {
	Wrap                   bool
	MirrorActors           *bool
	RightAngles            bool
	ActorMargin            *float64
	Width                  *float64
	Height                 *float64
	MessageMargin          *float64
	NoteMargin             *float64
	BoxMargin              *float64
	MessageAlign           *MessageAlign
	ShowSequenceNumbers    bool
	HideUnusedParticipants bool
	UseMaxWidth            *bool
}

type PieConfig struct {
	TextPosition   *float64
	DonutHole      *float64
	LegendPosition *string
	UseMaxWidth    *bool
}

type GanttConfig struct {
	DisplayMode *string
	UseMaxWidth *bool
}

type ThemeVariables struct {
	Values             map[string]string
	XYPlotColorPalette *string
}

// DiagramConfig holds typed configuration decoded once at the front-matter / directive boundary.
type DiagramConfig struct {
	Wrap                 *bool
	Flowchart            FlowchartConfig
	Sequence             SequenceConfig
	Pie                  PieConfig
	Gantt                GanttConfig
	ThemeVariables       ThemeVariables
	UseMaxWidthBySection map[string]bool
	Sections             map[string]*YamlMap
}

func DiagramConfigFromYAMLMap(m *YamlMap) DiagramConfig {
	var cfg DiagramConfig
	cfg.ApplyYAMLMap(m)
	return cfg
}

func cloneOptStr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneOptF64(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneOptBool(p *bool) *bool {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneOptAlign(p *MessageAlign) *MessageAlign {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func (c *DiagramConfig) Clone() DiagramConfig {
	out := DiagramConfig{
		Wrap: cloneOptBool(c.Wrap),
		Flowchart: FlowchartConfig{
			Curve:         cloneOptStr(c.Flowchart.Curve),
			NodeSpacing:   cloneOptF64(c.Flowchart.NodeSpacing),
			RankSpacing:   cloneOptF64(c.Flowchart.RankSpacing),
			WrappingWidth: cloneOptF64(c.Flowchart.WrappingWidth),
			InheritDir:    c.Flowchart.InheritDir,
			UseMaxWidth:   cloneOptBool(c.Flowchart.UseMaxWidth),
		},
		Sequence: SequenceConfig{
			Wrap:                   c.Sequence.Wrap,
			MirrorActors:           cloneOptBool(c.Sequence.MirrorActors),
			RightAngles:            c.Sequence.RightAngles,
			ActorMargin:            cloneOptF64(c.Sequence.ActorMargin),
			Width:                  cloneOptF64(c.Sequence.Width),
			Height:                 cloneOptF64(c.Sequence.Height),
			MessageMargin:          cloneOptF64(c.Sequence.MessageMargin),
			NoteMargin:             cloneOptF64(c.Sequence.NoteMargin),
			BoxMargin:              cloneOptF64(c.Sequence.BoxMargin),
			MessageAlign:           cloneOptAlign(c.Sequence.MessageAlign),
			ShowSequenceNumbers:    c.Sequence.ShowSequenceNumbers,
			HideUnusedParticipants: c.Sequence.HideUnusedParticipants,
			UseMaxWidth:            cloneOptBool(c.Sequence.UseMaxWidth),
		},
		Pie: PieConfig{
			TextPosition:   cloneOptF64(c.Pie.TextPosition),
			DonutHole:      cloneOptF64(c.Pie.DonutHole),
			LegendPosition: cloneOptStr(c.Pie.LegendPosition),
			UseMaxWidth:    cloneOptBool(c.Pie.UseMaxWidth),
		},
		Gantt: GanttConfig{
			DisplayMode: cloneOptStr(c.Gantt.DisplayMode),
			UseMaxWidth: cloneOptBool(c.Gantt.UseMaxWidth),
		},
		ThemeVariables: ThemeVariables{
			XYPlotColorPalette: cloneOptStr(c.ThemeVariables.XYPlotColorPalette),
		},
	}
	if len(c.ThemeVariables.Values) > 0 {
		out.ThemeVariables.Values = make(map[string]string, len(c.ThemeVariables.Values))
		maps.Copy(out.ThemeVariables.Values, c.ThemeVariables.Values)
	}
	if len(c.UseMaxWidthBySection) > 0 {
		out.UseMaxWidthBySection = make(map[string]bool, len(c.UseMaxWidthBySection))
		maps.Copy(out.UseMaxWidthBySection, c.UseMaxWidthBySection)
	}
	if len(c.Sections) > 0 {
		out.Sections = make(map[string]*YamlMap, len(c.Sections))
		for k, v := range c.Sections {
			out.Sections[k] = v.Clone()
		}
	}
	return out
}

func (c *DiagramConfig) MergeOver(ov *DiagramConfig) {
	if ov == nil {
		return
	}
	if ov.Wrap != nil {
		c.Wrap = cloneOptBool(ov.Wrap)
	}
	if ov.Flowchart.Curve != nil {
		c.Flowchart.Curve = cloneOptStr(ov.Flowchart.Curve)
	}
	if ov.Flowchart.NodeSpacing != nil {
		c.Flowchart.NodeSpacing = cloneOptF64(ov.Flowchart.NodeSpacing)
	}
	if ov.Flowchart.RankSpacing != nil {
		c.Flowchart.RankSpacing = cloneOptF64(ov.Flowchart.RankSpacing)
	}
	if ov.Flowchart.WrappingWidth != nil {
		c.Flowchart.WrappingWidth = cloneOptF64(ov.Flowchart.WrappingWidth)
	}
	if ov.Flowchart.InheritDir {
		c.Flowchart.InheritDir = true
	}
	if ov.Flowchart.UseMaxWidth != nil {
		c.Flowchart.UseMaxWidth = cloneOptBool(ov.Flowchart.UseMaxWidth)
	}

	if ov.Sequence.Wrap {
		c.Sequence.Wrap = true
	}
	if ov.Sequence.MirrorActors != nil {
		c.Sequence.MirrorActors = cloneOptBool(ov.Sequence.MirrorActors)
	}
	if ov.Sequence.RightAngles {
		c.Sequence.RightAngles = true
	}
	if ov.Sequence.ActorMargin != nil {
		c.Sequence.ActorMargin = cloneOptF64(ov.Sequence.ActorMargin)
	}
	if ov.Sequence.Width != nil {
		c.Sequence.Width = cloneOptF64(ov.Sequence.Width)
	}
	if ov.Sequence.Height != nil {
		c.Sequence.Height = cloneOptF64(ov.Sequence.Height)
	}
	if ov.Sequence.MessageMargin != nil {
		c.Sequence.MessageMargin = cloneOptF64(ov.Sequence.MessageMargin)
	}
	if ov.Sequence.NoteMargin != nil {
		c.Sequence.NoteMargin = cloneOptF64(ov.Sequence.NoteMargin)
	}
	if ov.Sequence.BoxMargin != nil {
		c.Sequence.BoxMargin = cloneOptF64(ov.Sequence.BoxMargin)
	}
	if ov.Sequence.MessageAlign != nil {
		c.Sequence.MessageAlign = cloneOptAlign(ov.Sequence.MessageAlign)
	}
	if ov.Sequence.ShowSequenceNumbers {
		c.Sequence.ShowSequenceNumbers = true
	}
	if ov.Sequence.HideUnusedParticipants {
		c.Sequence.HideUnusedParticipants = true
	}
	if ov.Sequence.UseMaxWidth != nil {
		c.Sequence.UseMaxWidth = cloneOptBool(ov.Sequence.UseMaxWidth)
	}

	if ov.Pie.TextPosition != nil {
		c.Pie.TextPosition = cloneOptF64(ov.Pie.TextPosition)
	}
	if ov.Pie.DonutHole != nil {
		c.Pie.DonutHole = cloneOptF64(ov.Pie.DonutHole)
	}
	if ov.Pie.LegendPosition != nil {
		c.Pie.LegendPosition = cloneOptStr(ov.Pie.LegendPosition)
	}
	if ov.Pie.UseMaxWidth != nil {
		c.Pie.UseMaxWidth = cloneOptBool(ov.Pie.UseMaxWidth)
	}

	if ov.Gantt.DisplayMode != nil {
		c.Gantt.DisplayMode = cloneOptStr(ov.Gantt.DisplayMode)
	}
	if ov.Gantt.UseMaxWidth != nil {
		c.Gantt.UseMaxWidth = cloneOptBool(ov.Gantt.UseMaxWidth)
	}

	if len(ov.ThemeVariables.Values) > 0 {
		if c.ThemeVariables.Values == nil {
			c.ThemeVariables.Values = make(map[string]string, len(ov.ThemeVariables.Values))
		}
		maps.Copy(c.ThemeVariables.Values, ov.ThemeVariables.Values)
	}
	if ov.ThemeVariables.XYPlotColorPalette != nil {
		c.ThemeVariables.XYPlotColorPalette = cloneOptStr(ov.ThemeVariables.XYPlotColorPalette)
	}

	if len(ov.UseMaxWidthBySection) > 0 {
		if c.UseMaxWidthBySection == nil {
			c.UseMaxWidthBySection = make(map[string]bool, len(ov.UseMaxWidthBySection))
		}
		maps.Copy(c.UseMaxWidthBySection, ov.UseMaxWidthBySection)
	}
	if len(ov.Sections) > 0 {
		if c.Sections == nil {
			c.Sections = make(map[string]*YamlMap, len(ov.Sections))
		}
		for sec, entries := range ov.Sections {
			target, ok := c.Sections[sec]
			if !ok || target == nil {
				target = NewYamlMap()
				c.Sections[sec] = target
			}
			MergeYAMLMaps(target, entries)
		}
	}
}

func (c *DiagramConfig) ApplyYAMLMap(m *YamlMap) {
	if m == nil {
		return
	}
	if v, ok := m.Get("wrap"); ok {
		if b, ok := v.AsBool(); ok {
			c.Wrap = &b
		}
	}
	if flow, ok := yamlSubMap(m, "flowchart"); ok {
		c.applyFlowchartYAML(flow)
	}
	if seq, ok := yamlSubMap(m, "sequence"); ok {
		c.applySequenceYAML(seq)
	}
	if pie, ok := yamlSubMap(m, "pie"); ok {
		c.applyPieYAML(pie)
	}
	if gantt, ok := yamlSubMap(m, "gantt"); ok {
		c.applyGanttYAML(gantt)
	}
	if tv, ok := yamlSubMap(m, "themeVariables"); ok {
		c.applyThemeVariablesYAML(tv)
	}
	c.applySectionsYAML(m)
}

func yamlSubMap(m *YamlMap, key string) (*YamlMap, bool) {
	v, ok := m.Get(key)
	if !ok {
		return nil, false
	}
	return v.AsMap()
}

func parseMessageAlign(s string) (MessageAlign, bool) {
	switch s {
	case "left":
		return MessageAlignLeft, true
	case "right":
		return MessageAlignRight, true
	case "center":
		return MessageAlignCenter, true
	}
	return 0, false
}

func (c *DiagramConfig) applyFlowchartYAML(flow *YamlMap) {
	if s, ok := getMapStr(flow, "curve"); ok {
		c.Flowchart.Curve = &s
	}
	if f, ok := getMapFloat(flow, "nodeSpacing"); ok {
		c.Flowchart.NodeSpacing = &f
	}
	if f, ok := getMapFloat(flow, "rankSpacing"); ok {
		c.Flowchart.RankSpacing = &f
	}
	if f, ok := getMapFloat(flow, "wrappingWidth"); ok {
		c.Flowchart.WrappingWidth = &f
	}
	if b, ok := getMapBool(flow, "inheritDir"); ok {
		c.Flowchart.InheritDir = b
	}
	if b, ok := getMapBool(flow, "useMaxWidth"); ok {
		c.Flowchart.UseMaxWidth = &b
	}
}

func (c *DiagramConfig) applySequenceYAML(seq *YamlMap) {
	if b, ok := getMapBool(seq, "wrap"); ok {
		c.Sequence.Wrap = b
	}
	if b, ok := getMapBool(seq, "mirrorActors"); ok {
		c.Sequence.MirrorActors = &b
	}
	if b, ok := getMapBool(seq, "rightAngles"); ok {
		c.Sequence.RightAngles = b
	}
	if f, ok := getMapFloat(seq, "actorMargin"); ok {
		c.Sequence.ActorMargin = &f
	}
	if f, ok := getMapFloat(seq, "width"); ok {
		c.Sequence.Width = &f
	}
	if f, ok := getMapFloat(seq, "height"); ok {
		c.Sequence.Height = &f
	}
	if f, ok := getMapFloat(seq, "messageMargin"); ok {
		c.Sequence.MessageMargin = &f
	}
	if f, ok := getMapFloat(seq, "noteMargin"); ok {
		c.Sequence.NoteMargin = &f
	}
	if f, ok := getMapFloat(seq, "boxMargin"); ok {
		c.Sequence.BoxMargin = &f
	}
	if s, ok := getMapStr(seq, "messageAlign"); ok {
		if a, ok := parseMessageAlign(s); ok {
			c.Sequence.MessageAlign = &a
		}
	}
	if b, ok := getMapBool(seq, "showSequenceNumbers"); ok {
		c.Sequence.ShowSequenceNumbers = b
	}
	if b, ok := getMapBool(seq, "hideUnusedParticipants"); ok {
		c.Sequence.HideUnusedParticipants = b
	}
	if b, ok := getMapBool(seq, "useMaxWidth"); ok {
		c.Sequence.UseMaxWidth = &b
	}
}

func (c *DiagramConfig) applyPieYAML(pie *YamlMap) {
	if f, ok := getMapFloat(pie, "textPosition"); ok {
		c.Pie.TextPosition = &f
	}
	if f, ok := getMapFloat(pie, "donutHole"); ok {
		c.Pie.DonutHole = &f
	}
	if s, ok := getMapStr(pie, "legendPosition"); ok {
		c.Pie.LegendPosition = &s
	}
	if b, ok := getMapBool(pie, "useMaxWidth"); ok {
		c.Pie.UseMaxWidth = &b
	}
}

func (c *DiagramConfig) applyGanttYAML(gantt *YamlMap) {
	if s, ok := getMapStr(gantt, "displayMode"); ok {
		c.Gantt.DisplayMode = &s
	}
	if b, ok := getMapBool(gantt, "useMaxWidth"); ok {
		c.Gantt.UseMaxWidth = &b
	}
}

func (c *DiagramConfig) applyThemeVariablesYAML(tv *YamlMap) {
	for _, e := range tv.Entries {
		if e.Key == "xyChart" {
			if xy, ok := e.Value.AsMap(); ok {
				if pal, ok := getMapStr(xy, "plotColorPalette"); ok {
					c.ThemeVariables.XYPlotColorPalette = &pal
				}
			}
			continue
		}
		if s, ok := e.Value.AsStr(); ok {
			if c.ThemeVariables.Values == nil {
				c.ThemeVariables.Values = make(map[string]string)
			}
			c.ThemeVariables.Values[e.Key] = s
		}
	}
}

func (c *DiagramConfig) applySectionsYAML(m *YamlMap) {
	for _, e := range m.Entries {
		sub, ok := e.Value.AsMap()
		if !ok {
			continue
		}
		if umw, ok := getMapBool(sub, "useMaxWidth"); ok {
			if c.UseMaxWidthBySection == nil {
				c.UseMaxWidthBySection = make(map[string]bool)
			}
			c.UseMaxWidthBySection[e.Key] = umw
		}
		if c.Sections == nil {
			c.Sections = make(map[string]*YamlMap)
		}
		target, ok := c.Sections[e.Key]
		if !ok || target == nil {
			target = NewYamlMap()
			c.Sections[e.Key] = target
		}
		MergeYAMLMaps(target, sub)
	}
}

func getMapStr(m *YamlMap, key string) (string, bool) {
	v, ok := m.Get(key)
	if !ok {
		return "", false
	}
	return v.AsStr()
}

func getMapBool(m *YamlMap, key string) (bool, bool) {
	v, ok := m.Get(key)
	if !ok {
		return false, false
	}
	return v.AsBool()
}

func getMapFloat(m *YamlMap, key string) (float64, bool) {
	v, ok := m.Get(key)
	if !ok {
		return 0, false
	}
	return v.AsFloat()
}

func (c *DiagramConfig) SectionUseMaxWidth(section string) *bool {
	switch section {
	case "flowchart":
		return c.Flowchart.UseMaxWidth
	case "sequence":
		return c.Sequence.UseMaxWidth
	case "pie":
		return c.Pie.UseMaxWidth
	case "gantt":
		return c.Gantt.UseMaxWidth
	default:
		if v, ok := c.UseMaxWidthBySection[section]; ok {
			return &v
		}
		return nil
	}
}

func (c *DiagramConfig) Section(name string) *YamlMap {
	if c.Sections == nil {
		return nil
	}
	return c.Sections[name]
}

func (c *DiagramConfig) SectionFloatPos(section, key string, fallback, maxVal float64) float64 {
	sec := c.Section(section)
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && v > 0 {
		return math.Min(v, maxVal)
	}
	return fallback
}

func (c *DiagramConfig) SectionFloatIn(section, key string, fallback, minVal, maxVal float64) float64 {
	sec := c.Section(section)
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) && v >= minVal && v <= maxVal {
		return v
	}
	return fallback
}

func (c *DiagramConfig) SectionFloatClamped(section, key string, fallback, minVal, maxVal float64) float64 {
	sec := c.Section(section)
	if sec == nil {
		return fallback
	}
	if v, ok := getMapFloat(sec, key); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
		return math.Max(minVal, math.Min(maxVal, v))
	}
	return fallback
}

// DiagramType enumerates all 33 supported Mermaid diagram families.
type DiagramType int

const (
	DiagramFlowchart DiagramType = iota
	DiagramSequence
	DiagramClass
	DiagramState
	DiagramEr
	DiagramPie
	DiagramGantt
	DiagramGitGraph
	DiagramMindmap
	DiagramTimeline
	DiagramJourney
	DiagramXyChart
	DiagramQuadrantChart
	DiagramRequirement
	DiagramC4
	DiagramSankey
	DiagramBlock
	DiagramPacket
	DiagramKanban
	DiagramArchitecture
	DiagramRadar
	DiagramTreemap
	DiagramInfo
	DiagramAgentflow
	DiagramUsecase
	DiagramRailroad
	DiagramTreeView
	DiagramVenn
	DiagramCynefin
	DiagramWardley
	DiagramSwimlane
	DiagramIshikawa
	DiagramEventModeling
)

func (d DiagramType) String() string {
	switch d {
	case DiagramFlowchart:
		return "flowchart"
	case DiagramSequence:
		return "sequence"
	case DiagramClass:
		return "class"
	case DiagramState:
		return "state"
	case DiagramEr:
		return "er"
	case DiagramPie:
		return "pie"
	case DiagramGantt:
		return "gantt"
	case DiagramGitGraph:
		return "gitGraph"
	case DiagramMindmap:
		return "mindmap"
	case DiagramTimeline:
		return "timeline"
	case DiagramJourney:
		return "journey"
	case DiagramXyChart:
		return "xychart"
	case DiagramQuadrantChart:
		return "quadrantChart"
	case DiagramRequirement:
		return "requirement"
	case DiagramC4:
		return "c4"
	case DiagramSankey:
		return "sankey"
	case DiagramBlock:
		return "block"
	case DiagramPacket:
		return "packet"
	case DiagramKanban:
		return "kanban"
	case DiagramArchitecture:
		return "architecture"
	case DiagramRadar:
		return "radar"
	case DiagramTreemap:
		return "treemap"
	case DiagramInfo:
		return "info"
	case DiagramAgentflow:
		return "agentflow"
	case DiagramUsecase:
		return "usecase"
	case DiagramRailroad:
		return "railroad"
	case DiagramTreeView:
		return "treeView"
	case DiagramVenn:
		return "venn"
	case DiagramCynefin:
		return "cynefin"
	case DiagramWardley:
		return "wardley"
	case DiagramSwimlane:
		return "swimlane"
	case DiagramIshikawa:
		return "ishikawa"
	case DiagramEventModeling:
		return "eventmodeling"
	default:
		return "unknown"
	}
}

// MermaidType preserves the specific Mermaid syntax variant detected.
type MermaidType int

const (
	MermaidFlowchartElk MermaidType = iota
	MermaidFlowchartV2
	MermaidMindmap
	MermaidArchitecture
	MermaidAgentflow
	MermaidC4
	MermaidKanban
	MermaidClassDiagram
	MermaidEr
	MermaidGantt
	MermaidInfo
	MermaidPie
	MermaidRequirement
	MermaidSequence
	MermaidSwimlane
	MermaidTimeline
	MermaidGitGraph
	MermaidStateDiagram
	MermaidJourney
	MermaidQuadrantChart
	MermaidSankey
	MermaidPacket
	MermaidXyChart
	MermaidBlock
	MermaidEventModeling
	MermaidTreeView
	MermaidRadar
	MermaidIshikawa
	MermaidTreemap
	MermaidRailroad
	MermaidRailroadEbnf
	MermaidRailroadAbnf
	MermaidRailroadPeg
	MermaidVenn
	MermaidWardley
	MermaidCynefin
	MermaidUsecase
)

func (m MermaidType) String() string {
	switch m {
	case MermaidFlowchartElk:
		return "flowchart-elk"
	case MermaidFlowchartV2:
		return "flowchart-v2"
	case MermaidMindmap:
		return "mindmap"
	case MermaidArchitecture:
		return "architecture"
	case MermaidAgentflow:
		return "agentflow"
	case MermaidC4:
		return "c4"
	case MermaidKanban:
		return "kanban"
	case MermaidClassDiagram:
		return "classDiagram"
	case MermaidEr:
		return "er"
	case MermaidGantt:
		return "gantt"
	case MermaidInfo:
		return "info"
	case MermaidPie:
		return "pie"
	case MermaidRequirement:
		return "requirement"
	case MermaidSequence:
		return "sequence"
	case MermaidSwimlane:
		return "swimlane"
	case MermaidTimeline:
		return "timeline"
	case MermaidGitGraph:
		return "gitGraph"
	case MermaidStateDiagram:
		return "stateDiagram"
	case MermaidJourney:
		return "journey"
	case MermaidQuadrantChart:
		return "quadrantChart"
	case MermaidSankey:
		return "sankey"
	case MermaidPacket:
		return "packet"
	case MermaidXyChart:
		return "xychart"
	case MermaidBlock:
		return "block"
	case MermaidEventModeling:
		return "eventmodeling"
	case MermaidTreeView:
		return "treeView"
	case MermaidRadar:
		return "radar"
	case MermaidIshikawa:
		return "ishikawa"
	case MermaidTreemap:
		return "treemap"
	case MermaidRailroad:
		return "railroad"
	case MermaidRailroadEbnf:
		return "railroadEbnf"
	case MermaidRailroadAbnf:
		return "railroadAbnf"
	case MermaidRailroadPeg:
		return "railroadPeg"
	case MermaidVenn:
		return "venn"
	case MermaidWardley:
		return "wardley"
	case MermaidCynefin:
		return "cynefin"
	case MermaidUsecase:
		return "usecase"
	default:
		return "unknown"
	}
}

type Detected struct {
	DiagramType DiagramType
	MermaidType MermaidType
}

func startsWithWord(s, prefix string) bool {
	if !strings.HasPrefix(s, prefix) {
		return false
	}
	return len(s) == len(prefix) || !IsWord(rune(s[len(prefix)]))
}

func startsWithASCIICI(s, prefix string) bool {
	return len(s) >= len(prefix) && strings.EqualFold(s[:len(prefix)], prefix)
}

func startsWithWordCI(s, prefix string) bool {
	if !startsWithASCIICI(s, prefix) {
		return false
	}
	return len(s) == len(prefix) || !IsWord(rune(s[len(prefix)]))
}

// DetectDiagram runs Mermaid's detectors in registration order so the first match wins.
func DetectDiagram(cleaned string) (Detected, bool) {
	s := strings.TrimLeftFunc(cleaned, IsSpace)
	if strings.HasPrefix(s, "flowchart-elk") {
		return Detected{DiagramFlowchart, MermaidFlowchartElk}, true
	}
	if strings.HasPrefix(s, "mindmap") {
		return Detected{DiagramMindmap, MermaidMindmap}, true
	}
	if strings.HasPrefix(s, "architecture") {
		return Detected{DiagramArchitecture, MermaidArchitecture}, true
	}
	if startsWithWord(s, "agentflow-beta") || startsWithWord(s, "agentflow") {
		return Detected{DiagramAgentflow, MermaidAgentflow}, true
	}
	if strings.HasPrefix(s, "C4Context") || strings.HasPrefix(s, "C4Container") ||
		strings.HasPrefix(s, "C4Component") || strings.HasPrefix(s, "C4Dynamic") ||
		strings.HasPrefix(s, "C4Deployment") {
		return Detected{DiagramC4, MermaidC4}, true
	}
	if strings.HasPrefix(s, "kanban") {
		return Detected{DiagramKanban, MermaidKanban}, true
	}
	if strings.HasPrefix(s, "classDiagram") {
		return Detected{DiagramClass, MermaidClassDiagram}, true
	}
	if strings.HasPrefix(s, "erDiagram") {
		return Detected{DiagramEr, MermaidEr}, true
	}
	if strings.HasPrefix(s, "gantt") {
		return Detected{DiagramGantt, MermaidGantt}, true
	}
	if strings.HasPrefix(s, "info") {
		return Detected{DiagramInfo, MermaidInfo}, true
	}
	if strings.HasPrefix(s, "pie") {
		return Detected{DiagramPie, MermaidPie}, true
	}
	if strings.HasPrefix(s, "requirement") {
		return Detected{DiagramRequirement, MermaidRequirement}, true
	}
	if strings.HasPrefix(s, "sequenceDiagram") {
		return Detected{DiagramSequence, MermaidSequence}, true
	}
	if startsWithWord(s, "swimlane-beta") || startsWithWord(s, "swimlane") {
		return Detected{DiagramSwimlane, MermaidSwimlane}, true
	}
	if strings.HasPrefix(s, "graph") || strings.HasPrefix(s, "flowchart") {
		return Detected{DiagramFlowchart, MermaidFlowchartV2}, true
	}
	if strings.HasPrefix(s, "timeline") {
		return Detected{DiagramTimeline, MermaidTimeline}, true
	}
	if strings.HasPrefix(s, "gitGraph") {
		return Detected{DiagramGitGraph, MermaidGitGraph}, true
	}
	if strings.HasPrefix(s, "stateDiagram") {
		return Detected{DiagramState, MermaidStateDiagram}, true
	}
	if strings.HasPrefix(s, "journey") {
		return Detected{DiagramJourney, MermaidJourney}, true
	}
	if strings.HasPrefix(s, "quadrantChart") {
		return Detected{DiagramQuadrantChart, MermaidQuadrantChart}, true
	}
	if strings.HasPrefix(s, "sankey") {
		return Detected{DiagramSankey, MermaidSankey}, true
	}
	if strings.HasPrefix(s, "packet") {
		return Detected{DiagramPacket, MermaidPacket}, true
	}
	if strings.HasPrefix(s, "xychart") {
		return Detected{DiagramXyChart, MermaidXyChart}, true
	}
	if strings.HasPrefix(s, "block") {
		return Detected{DiagramBlock, MermaidBlock}, true
	}
	if strings.HasPrefix(s, "eventmodeling") {
		return Detected{DiagramEventModeling, MermaidEventModeling}, true
	}
	if strings.HasPrefix(s, "treeView-beta") || strings.HasPrefix(s, "treeView") {
		return Detected{DiagramTreeView, MermaidTreeView}, true
	}
	if strings.HasPrefix(s, "radar-beta") || strings.HasPrefix(s, "radar") {
		return Detected{DiagramRadar, MermaidRadar}, true
	}
	if startsWithWordCI(s, "ishikawa-beta") || startsWithWordCI(s, "ishikawa") {
		return Detected{DiagramIshikawa, MermaidIshikawa}, true
	}
	if strings.HasPrefix(s, "treemap") {
		return Detected{DiagramTreemap, MermaidTreemap}, true
	}
	if startsWithASCIICI(s, "railroad-ebnf-beta") {
		return Detected{DiagramRailroad, MermaidRailroadEbnf}, true
	}
	if startsWithASCIICI(s, "railroad-abnf-beta") {
		return Detected{DiagramRailroad, MermaidRailroadAbnf}, true
	}
	if startsWithASCIICI(s, "railroad-peg-beta") {
		return Detected{DiagramRailroad, MermaidRailroadPeg}, true
	}
	if startsWithASCIICI(s, "railroad-beta") || startsWithWordCI(s, "railroad") {
		return Detected{DiagramRailroad, MermaidRailroad}, true
	}
	if strings.HasPrefix(s, "venn-beta") || startsWithWord(s, "venn") {
		return Detected{DiagramVenn, MermaidVenn}, true
	}
	if startsWithASCIICI(s, "wardley-beta") || startsWithWordCI(s, "wardley") {
		return Detected{DiagramWardley, MermaidWardley}, true
	}
	if rest, ok := strings.CutPrefix(s, "cynefin-beta"); ok {
		if rest == "" || strings.HasPrefix(rest, ":") || isFirstRuneSpace(rest) {
			return Detected{DiagramCynefin, MermaidCynefin}, true
		}
	}
	if rest, ok := strings.CutPrefix(s, "usecase-beta"); ok {
		if rest == "" || isFirstRuneSpace(rest) {
			return Detected{DiagramUsecase, MermaidUsecase}, true
		}
	}
	return Detected{}, false
}

func isFirstRuneSpace(s string) bool {
	for _, r := range s {
		return IsSpace(r)
	}
	return false
}

// Detect returns the detected DiagramType for cleaned Mermaid text.
func Detect(cleaned string) (DiagramType, bool) {
	d, ok := DetectDiagram(cleaned)
	return d.DiagramType, ok
}

type ErrorCode int

const (
	ErrorUnsupportedDiagram ErrorCode = iota
	ErrorSyntax
	ErrorSemantic
	ErrorLimit
)

func (c ErrorCode) String() string {
	switch c {
	case ErrorUnsupportedDiagram:
		return "unsupported-diagram"
	case ErrorSyntax:
		return "syntax"
	case ErrorSemantic:
		return "semantic"
	case ErrorLimit:
		return "limit"
	default:
		return "unknown"
	}
}

type SourceLocation struct {
	Line    int
	Column  int
	Snippet string
}

type PeleError struct {
	Message     string
	Code        ErrorCode
	DiagramType *DiagramType
	MermaidType *MermaidType
	Line        int
	Column      int
	Snippet     string
}

func NewPeleError(msg string, code ErrorCode) *PeleError {
	return &PeleError{
		Message: msg,
		Code:    code,
	}
}

func (e *PeleError) Error() string {
	return e.Message
}

func (e *PeleError) WithDetected(d Detected) *PeleError {
	if e.DiagramType == nil {
		dt := d.DiagramType
		e.DiagramType = &dt
	}
	if e.MermaidType == nil {
		mt := d.MermaidType
		e.MermaidType = &mt
	}
	return e
}

func (e *PeleError) WithDiagramType(dt DiagramType) *PeleError {
	e.DiagramType = &dt
	return e
}

func (e *PeleError) WithLocation(loc SourceLocation) *PeleError {
	e.Line = loc.Line
	e.Column = loc.Column
	e.Snippet = loc.Snippet
	return e
}

func (e *PeleError) RestoreWrittenCodes() *PeleError {
	if m := WrittenCodes(e.Message); m != e.Message {
		e.Message = m
	}
	if s := WrittenCodes(e.Snippet); s != e.Snippet {
		e.Snippet = s
	}
	return e
}

// Edit represents a byte range [From, To) in input replaced by Length bytes in output.
type Edit struct {
	From   int
	To     int
	Length int
}

func stepInput(edits []Edit, at int) int {
	shift := 0
	for _, edit := range edits {
		start := edit.From - shift
		if at < start {
			break
		}
		if at < start+edit.Length {
			maxDelta := max(edit.To-edit.From-1, 0)
			delta := min(at-start, maxDelta)
			return edit.From + delta
		}
		shift += (edit.To - edit.From) - edit.Length
	}
	res := at + shift
	if res < 0 {
		return 0
	}
	return res
}

func InputOffset(steps [][]Edit, at int) int {
	for _, step := range slices.Backward(steps) {
		at = stepInput(step, at)
	}
	return at
}

// SourceMap lazily maps byte offsets in preprocessed source back to original normalized text.
type SourceMap struct {
	Parsed       string
	rawInput     string
	keepComments bool
	once         sync.Once
	original     string
	steps        [][]Edit
}

func NewSourceMap(parsed, rawInput string, keepComments bool) *SourceMap {
	return &SourceMap{
		Parsed:       parsed,
		rawInput:     rawInput,
		keepComments: keepComments,
	}
}

func (m *SourceMap) Resolve(src string, offset int) (string, int) {
	if src == m.Parsed {
		m.once.Do(func() {
			var steps [][]Edit
			if pre, err := PreprocessWithSteps(m.rawInput, &steps); err == nil {
				body := pre.WithComments
				if !m.keepComments {
					body = CleanupComments(pre.WithComments, &steps)
				}
				_ = EncodeEntities(body, &steps)
			}
			m.original = NormalizeLineBreaks(m.rawInput) + "\n"
			m.steps = steps
		})
		mapped := min(InputOffset(m.steps, offset), len(m.original))
		return m.original, mapped
	}
	if offset > len(src) {
		offset = len(src)
	}
	return src, offset
}

func Locate(src string, offset int, origin *SourceMap) SourceLocation {
	trimmedEnd := len(strings.TrimRightFunc(src, IsSpace))
	var resolvedSrc string
	var resolvedOffset int
	if trimmedEnd > 0 && offset >= trimmedEnd {
		lastCharStart := prevCharBoundary(src, trimmedEnd)
		if origin != nil {
			resolvedSrc, resolvedOffset = origin.Resolve(src, lastCharStart)
		} else {
			resolvedSrc, resolvedOffset = src, lastCharStart
		}
		resolvedOffset = nextCharBoundary(resolvedSrc, resolvedOffset)
	} else {
		if origin != nil {
			resolvedSrc, resolvedOffset = origin.Resolve(src, offset)
		} else {
			resolvedSrc = src
			resolvedOffset = min(offset, len(src))
		}
	}

	off := floorCharBoundary(resolvedSrc, resolvedOffset)
	line := 1
	lineStart := 0
	for i := range off {
		if resolvedSrc[i] == '\n' {
			line++
			lineStart = i + 1
		}
	}
	lineEnd := len(resolvedSrc)
	if rel := strings.IndexByte(resolvedSrc[off:], '\n'); rel >= 0 {
		lineEnd = off + rel
	}
	col := utf8.RuneCountInString(resolvedSrc[lineStart:off]) + 1
	text := resolvedSrc[lineStart:lineEnd]
	dashes := ""
	if col > 1 {
		dashes = strings.Repeat("-", col-1)
	}
	return SourceLocation{
		Line:    line,
		Column:  col,
		Snippet: fmt.Sprintf("%s\n%s^", text, dashes),
	}
}

func SyntaxError(dt DiagramType, src string, offset int, detail string, lexical bool, origin *SourceMap) *PeleError {
	loc := Locate(src, offset, origin)
	var msg string
	if lexical {
		msg = fmt.Sprintf("Lexical error on line %d. Unrecognized text.\n%s", loc.Line, loc.Snippet)
	} else {
		msg = fmt.Sprintf("Parse error on line %d:\n%s\n%s", loc.Line, loc.Snippet, detail)
	}
	return NewPeleError(msg, ErrorSyntax).WithDiagramType(dt).WithLocation(loc)
}

func floorCharBoundary(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	if idx < 0 {
		return 0
	}
	for idx > 0 && !utf8.RuneStart(s[idx]) {
		idx--
	}
	return idx
}

func prevCharBoundary(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	if idx == 0 {
		return 0
	}
	i := idx - 1
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return i
}

func nextCharBoundary(s string, idx int) int {
	if idx >= len(s) {
		return len(s)
	}
	i := idx + 1
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return i
}

// Advance widths of printable ASCII in thousandths of an em, two base-36 digits each (Arial).
const (
	regularPacked = "7q7q9vfgfgopij5b9999atg87q997q7qfgfgfgfgfgfgfgfgfgfg7q7qg8g8g8fgs7ijijk2k2ijgzlmk27qdwijfgn5k2lmijlmk2ijgzk2ijq8ijijgz7q7q7qd1fg99fgfgdwfgfg7qfgfg6666dw66n5fgfgfgfg99dw7qfgdwk2dwdwdw9a789ag8"
	boldPacked    = "7q99d6fgfgopk26m9999atg87q997q7qfgfgfgfgfgfgfgfgfgfg9999g8g8g8gzr3k2k2k2k2ijgzlmk27qfgk2gzn5k2lmijlmk2ijgzk2ijq8ijijgz997q99g8fg99fggzfggzfg99gzgz7q7qfg7qopgzgzgzgzatfg99gzfglmfgfgdwat7satg8"
	smallerRatio  = 1.2
)

// TextStyle is a bitmask of inline font/decoration flags.
type TextStyle uint8

const (
	TextStyleNone      TextStyle = 0
	TextStyleBold      TextStyle = 1
	TextStyleItalic    TextStyle = 2
	TextStyleMono      TextStyle = 4
	TextStyleSub       TextStyle = 8
	TextStyleSup       TextStyle = 16
	TextStyleUnderline TextStyle = 32
)

func (s TextStyle) Contains(other TextStyle) bool {
	return (s & other) == other
}

func (s TextStyle) Intersects(other TextStyle) bool {
	return (s & other) != 0
}

func (s TextStyle) IsEmpty() bool {
	return s == 0
}

// TextMeasurer is a pluggable text width measurement interface.
type TextMeasurer interface {
	Width(text string, size float64, style TextStyle) float64
}

// MonoMeasurer wraps a TextMeasurer and forces monospace measurement.
type MonoMeasurer struct {
	Inner TextMeasurer
}

func (m MonoMeasurer) Width(text string, size float64, style TextStyle) float64 {
	return m.Inner.Width(text, size, style|TextStyleMono)
}

func unpackMetrics(packed string) [95]uint16 {
	var out [95]uint16
	for i := range 95 {
		if i*2+2 <= len(packed) {
			v, _ := strconv.ParseUint(packed[i*2:i*2+2], 36, 16)
			out[i] = uint16(v)
		}
	}
	return out
}

var (
	metricsOnce  sync.Once
	regularTable [95]uint16
	boldTable    [95]uint16
)

func ensureMetricsTables() {
	metricsOnce.Do(func() {
		regularTable = unpackMetrics(regularPacked)
		boldTable = unpackMetrics(boldPacked)
	})
}

func isWideCodepoint(c rune) bool {
	return (c >= 0x1100 && c <= 0x115f) ||
		(c >= 0x2e80 && c <= 0xa4cf) ||
		(c >= 0xac00 && c <= 0xd7a3) ||
		(c >= 0xf900 && c <= 0xfaff) ||
		(c >= 0xfe30 && c <= 0xfe4f) ||
		(c >= 0xff00 && c <= 0xff60) ||
		(c >= 0xffe0 && c <= 0xffe6) ||
		c >= 0x10000
}

func isZeroWidthCodepoint(c rune) bool {
	return c == 0xad ||
		(c >= 0x300 && c <= 0x36f) ||
		(c >= 0x200b && c <= 0x200f) ||
		(c >= 0xfe00 && c <= 0xfe0f) ||
		c == 0xfeff
}

// MetricsMeasurer uses deterministic ASCII + CJK advance tables.
type MetricsMeasurer struct{}

// DefaultMeasurer is the singleton deterministic TextMeasurer.
var DefaultMeasurer TextMeasurer = MetricsMeasurer{}

func (MetricsMeasurer) Width(text string, size float64, style TextStyle) float64 {
	ensureMetricsTables()
	mono := style.Contains(TextStyleMono)
	eff := size
	if style.Intersects(TextStyleSub | TextStyleSup) {
		eff = size / smallerRatio
	}
	table := &regularTable
	if style.Contains(TextStyleBold) {
		table = &boldTable
	}
	var units float64
	for _, ch := range text {
		if ch < 32 {
			continue
		}
		if ch < 127 {
			if mono {
				units += 600.0
			} else {
				units += float64(table[ch-32])
			}
		} else if isZeroWidthCodepoint(ch) {
			continue
		} else if isWideCodepoint(ch) {
			if mono {
				units += 1200.0
			} else {
				units += 1000.0
			}
		} else {
			if mono {
				units += 600.0
			} else {
				units += 580.0
			}
		}
	}
	return (units * eff) / 1000.0
}
