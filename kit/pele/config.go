package pele

import "math"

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
		for k, v := range c.ThemeVariables.Values {
			out.ThemeVariables.Values[k] = v
		}
	}
	if len(c.UseMaxWidthBySection) > 0 {
		out.UseMaxWidthBySection = make(map[string]bool, len(c.UseMaxWidthBySection))
		for k, v := range c.UseMaxWidthBySection {
			out.UseMaxWidthBySection[k] = v
		}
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
		for k, v := range ov.ThemeVariables.Values {
			c.ThemeVariables.Values[k] = v
		}
	}
	if ov.ThemeVariables.XYPlotColorPalette != nil {
		c.ThemeVariables.XYPlotColorPalette = cloneOptStr(ov.ThemeVariables.XYPlotColorPalette)
	}

	if len(ov.UseMaxWidthBySection) > 0 {
		if c.UseMaxWidthBySection == nil {
			c.UseMaxWidthBySection = make(map[string]bool, len(ov.UseMaxWidthBySection))
		}
		for k, v := range ov.UseMaxWidthBySection {
			c.UseMaxWidthBySection[k] = v
		}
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
	if v, ok := m.Get("flowchart"); ok {
		if flow, ok := v.AsMap(); ok {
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
	}
	if v, ok := m.Get("sequence"); ok {
		if seq, ok := v.AsMap(); ok {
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
				var a MessageAlign
				switch s {
				case "left":
					a = MessageAlignLeft
					c.Sequence.MessageAlign = &a
				case "right":
					a = MessageAlignRight
					c.Sequence.MessageAlign = &a
				case "center":
					a = MessageAlignCenter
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
	}
	if v, ok := m.Get("pie"); ok {
		if pie, ok := v.AsMap(); ok {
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
	}
	if v, ok := m.Get("gantt"); ok {
		if gantt, ok := v.AsMap(); ok {
			if s, ok := getMapStr(gantt, "displayMode"); ok {
				c.Gantt.DisplayMode = &s
			}
			if b, ok := getMapBool(gantt, "useMaxWidth"); ok {
				c.Gantt.UseMaxWidth = &b
			}
		}
	}
	if v, ok := m.Get("themeVariables"); ok {
		if tv, ok := v.AsMap(); ok {
			for _, e := range tv.Entries {
				if e.Key == "xyChart" {
					if xy, ok := e.Value.AsMap(); ok {
						if pal, ok := getMapStr(xy, "plotColorPalette"); ok {
							c.ThemeVariables.XYPlotColorPalette = &pal
						}
					}
				} else if s, ok := e.Value.AsStr(); ok {
					if c.ThemeVariables.Values == nil {
						c.ThemeVariables.Values = make(map[string]string)
					}
					c.ThemeVariables.Values[e.Key] = s
				}
			}
		}
	}
	for _, e := range m.Entries {
		if sub, ok := e.Value.AsMap(); ok {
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
