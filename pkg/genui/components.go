package genui

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ComponentStream consumes complete lines of an assistant's ui fence. It owns
// the unfinished suffix and open container stack. The runtime owns all nodes and user edits.
type ComponentStream struct {
	pending     string
	line, count int
	bytes       int
	stack       []componentFrame
}

type componentFrame struct {
	tag, id string
	tab     *string
	start   int
}

const (
	maxInterfaceBytes = 64 << 10
	maxComponentBytes = 4096
	maxComponents     = 64
)

// Push applies only complete controls and formulas to rt. On error, stop
// feeding the stream and keep the valid prefix for read-only inspection.
func (s *ComponentStream) Push(rt *GenUiRuntime, delta string, finish bool) error {
	if len(delta) > maxInterfaceBytes-s.bytes {
		return errors.New("interface byte budget exceeded")
	}
	s.bytes += len(delta)
	for len(delta) > 0 {
		part, rest, complete := strings.Cut(delta, "\n")
		if len(s.pending)+len(part) > maxComponentBytes {
			return fmt.Errorf("line %d exceeds component budget", s.line+1)
		}
		if !complete {
			s.pending += part
			break
		}
		if err := s.append(rt, s.pending+part); err != nil {
			return err
		}
		s.pending = ""
		delta = rest
	}
	if finish {
		if s.pending != "" {
			if err := s.append(rt, s.pending); err != nil {
				return err
			}
			s.pending = ""
		}
		if len(s.stack) != 0 {
			return errors.New("unclosed container")
		}
		if s.count == 0 {
			return errors.New("empty interface")
		}
		rt.markComplete()
	}
	return nil
}

func (s *ComponentStream) append(rt *GenUiRuntime, line string) error {
	s.line++
	line = strings.TrimSpace(line)
	if line == "" {
		return nil
	}
	if err := s.applyLine(rt, line); err != nil {
		return fmt.Errorf("line %d: %w", s.line, err)
	}
	return nil
}

func (s *ComponentStream) applyLine(rt *GenUiRuntime, line string) error {
	parent := componentFrame{id: "root"}
	if depth := len(s.stack); depth > 0 {
		parent = s.stack[depth-1]
		if isClosingTag(line, parent.tag) {
			if parent.start == s.count {
				return errors.New("empty container")
			}
			s.stack = s.stack[:depth-1]
			return nil
		}
	}
	if s.count >= maxComponents {
		return errors.New("component limit reached")
	}
	spec, attrs, err := readElement(line)
	if err != nil {
		return err
	}
	if (parent.tag == "Tabs") != (spec.Tag == "Tab") || (parent.tag == "Table") != (spec.Tag == "Row") {
		return errors.New("invalid parent")
	}
	id := strconv.Itoa(s.count + 1)
	if spec.Tag == "Tab" || spec.Tag == "Row" {
		frame, err := appendItem(rt, parent.id, spec.Tag, attrs, id)
		if err != nil {
			return err
		}
		s.count++
		if spec.Tag == "Tab" {
			frame.start = s.count
			s.stack = append(s.stack, frame)
		}
		return nil
	}
	if spec.Tag == "Tabs" && parent.tag != "" || spec.Tag == "Grid" && parent.tag == "Grid" {
		return errors.New("invalid layout nesting")
	}
	k, initial, err := decodeComponent(spec, attrs, id, rt.State())
	if err != nil {
		return err
	}
	if k.Bind != "" {
		if err := rt.initState(k.Bind, initial); err != nil {
			return err
		}
	}
	if s.count == 0 {
		rt.ensureRoot()
	}
	s.count++
	if err := rt.appendChild(parent.id, parent.tab, NewNode(id, k)); err != nil {
		return err
	}
	if spec.Container {
		s.stack = append(s.stack, componentFrame{tag: spec.Tag, id: id, start: s.count})
	}
	return nil
}

func isClosingTag(line, tag string) bool {
	if !strings.HasPrefix(line, "</") || !strings.HasSuffix(line, ">") {
		return false
	}
	return strings.TrimSpace(line[2:len(line)-1]) == tag
}

func normalizeComponentFormula(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if after, ok := strings.CutPrefix(trimmed, "="); ok {
		return strings.TrimSpace(after)
	}
	return trimmed
}

// Opening and closing tags occupy their own lines so no incomplete element
// changes the tree. Closing tags are matched against the stack in applyLine.
func readElement(line string) (ComponentSpec, map[string]string, error) {
	d := xml.NewDecoder(strings.NewReader(line))
	tok, err := d.RawToken()
	tag, ok := tok.(xml.StartElement)
	if err != nil || !ok || tag.Name.Space != "" {
		return ComponentSpec{}, nil, errors.New("invalid component")
	}
	spec, known := LookupComponent(tag.Name.Local)
	if !known {
		return ComponentSpec{}, nil, errors.New("unsupported component")
	}
	if spec.Container {
		if strings.HasSuffix(line, "/>") {
			return ComponentSpec{}, nil, errors.New("expected opening tag")
		}
	} else {
		if t, _ := d.RawToken(); t != tag.End() || !strings.HasSuffix(line, "/>") {
			return ComponentSpec{}, nil, errors.New("expected self-closing component")
		}
	}
	if _, err := d.RawToken(); err != io.EOF {
		return ComponentSpec{}, nil, errors.New("expected one tag per line")
	}
	attrs := make(map[string]string, len(tag.Attr))
	for _, a := range tag.Attr {
		if _, exists := attrs[a.Name.Local]; exists || a.Name.Space != "" || a.Value == "" {
			return ComponentSpec{}, nil, errors.New("invalid attribute")
		}
		if !spec.AllowsAttr(a.Name.Local) {
			return ComponentSpec{}, nil, errors.New("unsupported attribute")
		}
		attrs[a.Name.Local] = a.Value
	}
	for _, req := range spec.RequiredAttrs {
		if attrs[req] == "" {
			return ComponentSpec{}, nil, fmt.Errorf("missing required attribute %q", req)
		}
	}
	return spec, attrs, nil
}

func appendItem(rt *GenUiRuntime, parentID, tag string, attrs map[string]string, id string) (componentFrame, error) {
	var frame componentFrame
	parent, ok := rt.Doc().Nodes[parentID]
	if !ok {
		return frame, errors.New("unknown parent")
	}
	k := parent.Kind
	if tag == "Tab" {
		label := attrs["label"]
		if !plainComponentText(label) || len(k.Tabs) >= 8 {
			return frame, errors.New("invalid tab")
		}
		for _, tab := range k.Tabs {
			if label == tab.Label {
				return frame, errors.New("duplicate tab")
			}
		}
		if err := rt.appendTab(parentID, TabItem{ID: id, Label: label}); err != nil {
			return frame, err
		}
		return componentFrame{id: parentID, tag: tag, tab: &id}, nil
	}

	cells := strings.Split(attrs["cells"], "|")
	if len(cells) != len(k.TableColumns) || len(k.TableRows) >= 24 {
		return frame, errors.New("invalid table row")
	}
	row := make([]TextExpr, len(cells))
	for i, cell := range cells {
		cell = strings.TrimSpace(cell)
		if formula, ok := strings.CutPrefix(cell, "="); ok {
			if strings.ContainsAny(formula, "{}") || !validFormula(formula, rt.State()) {
				return frame, errors.New("invalid cell formula")
			}
			row[i] = TextExpr("${" + formula + "}")
		} else {
			if !plainComponentText(cell) {
				return frame, errors.New("invalid table cell")
			}
			row[i] = TextExpr(cell)
		}
	}
	if err := rt.appendTableRow(parentID, TableRow{Cells: row}); err != nil {
		return frame, err
	}
	return frame, nil
}

var componentBinding = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]{0,31}$`)

func plainComponentText(s string) bool {
	if strings.TrimSpace(s) == "" || utf8.RuneCountInString(s) > 80 || strings.Contains(s, "${") || strings.ContainsAny(s, "@\u2028\u2029") {
		return false
	}
	return !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) })
}

func decodeComponent(spec ComponentSpec, attrs map[string]string, id string, state *StateStore) (NodeKind, StateValue, error) {
	var k NodeKind
	var initial StateValue
	invalid := func(reason string) (NodeKind, StateValue, error) {
		return NodeKind{}, StateValue{}, errors.New(reason)
	}
	if !spec.Container {
		label := attrs["label"]
		if !plainComponentText(label) {
			return invalid("expected a short plain label")
		}
		k.Label = label
	}
	switch spec.Tag {
	case "Grid":
		cols, err := strconv.Atoi(attrs["columns"])
		if err != nil || cols < 1 || cols > 3 {
			return invalid("expected 1–3 columns")
		}
		k = NodeKind{Kind: KindGrid, Columns: uint16(cols)}
	case "Tabs":
		k = NodeKind{Kind: KindTabs, Bind: "$tabs" + id}
		initial = TextValue("")
	case "Table":
		columns := strings.Split(attrs["columns"], "|")
		if !validLabels(columns, 4) {
			return invalid("invalid table columns")
		}
		k = NodeKind{Kind: KindTable}
		for _, c := range columns {
			k.TableColumns = append(k.TableColumns, TableColumn{Label: c})
		}
	case "Chart":
		bind := attrs["bind"]
		if !componentBinding.MatchString(bind) || state.ContainsKey(bind) {
			return invalid("invalid or duplicate binding")
		}
		categories := strings.Split(attrs["categories"], "|")
		values := strings.Split(attrs["values"], "|")
		if !validLabels(categories, 12) || len(categories) != len(values) {
			return invalid("invalid chart categories")
		}
		exprs := make([]ExprSource, len(values))
		for i, raw := range values {
			expr := normalizeComponentFormula(raw)
			if !validFormula(expr, state) {
				return invalid("invalid chart formula")
			}
			exprs[i] = ExprSource(expr)
		}
		k = NodeKind{
			Kind:       KindChartChoice,
			Label:      k.Label,
			Bind:       bind,
			Categories: categories,
			ChartExprs: exprs,
		}
		initial = TextValue(categories[0])
	case "Slider", "Select", "Switch", "Diff":
		k.Bind = attrs["bind"]
		if !componentBinding.MatchString(k.Bind) || state.ContainsKey(k.Bind) {
			return invalid("invalid or duplicate binding")
		}
		raw := attrs["initial"]
		switch spec.Tag {
		case "Diff":
			before, after := attrs["before"], attrs["after"]
			if before == after || !validExcerpt(before) || !validExcerpt(after) {
				return invalid("invalid diff preview")
			}
			k.Kind = KindDiff
			k.Before = before
			k.After = after
			initial = BoolValue(false)
		case "Slider":
			k.Kind = KindSlider
			number := func(raw string, fallback float64) float64 {
				if raw == "" {
					return fallback
				}
				v, e := strconv.ParseFloat(raw, 64)
				if e != nil {
					return math.NaN()
				}
				return v
			}
			k.Min = number(attrs["min"], 0)
			k.Max = number(attrs["max"], 100)
			k.Step = number(attrs["step"], 1)
			v := number(raw, k.Min)
			// Positive checks reject NaN. Bound tick count before creating a native slider.
			span := k.Max - k.Min
			bounded := k.Min >= -1e9 && k.Max <= 1e9 && v >= k.Min && v <= k.Max
			if !bounded || !(k.Step > 0 && k.Step <= span && span/k.Step <= 1e6) {
				return invalid("invalid slider range")
			}
			if unit := attrs["unit"]; unit != "" {
				if !plainComponentText(unit) || utf8.RuneCountInString(unit) > 16 {
					return invalid("invalid slider unit")
				}
				k.Unit = unit
			}
			initial = MustNumberValue(v)
		case "Switch":
			k.Kind = KindSwitch
			if raw != "" && raw != "true" && raw != "false" {
				return invalid("expected true or false")
			}
			initial = BoolValue(raw == "true")
		case "Select":
			k.Kind = KindSelect
			choices := strings.Split(attrs["options"], "|")
			if !validLabels(choices, 12) {
				return invalid("invalid select options")
			}
			for _, v := range choices {
				k.Options = append(k.Options, SelectOption{Value: v, Label: v})
			}
			if raw == "" {
				raw = choices[0]
			}
			if !slices.Contains(choices, raw) {
				return invalid("unknown initial choice")
			}
			initial = TextValue(raw)
		}
	case "Metric", "Progress":
		value := normalizeComponentFormula(attrs["value"])
		if !validFormula(value, state) {
			return invalid("invalid formula or unknown binding")
		}
		k.ValueExpr = ExprSource(value)
		if spec.Tag == "Progress" {
			k.Kind = KindProgress
			maximum, e := strconv.ParseFloat(attrs["max"], 64)
			if e != nil || !(maximum > 0) || math.IsInf(maximum, 0) {
				return invalid("invalid progress maximum")
			}
			k.MaxValue = maximum
		} else {
			k.Kind = KindMetric
			if f := attrs["format"]; f != "" {
				format, e := ParseFormatKind(f)
				if e != nil {
					return invalid("invalid metric format")
				}
				k.Format = &format
			}
		}
	default:
		return invalid("unsupported component")
	}
	return k, initial, nil
}

func validLabels(labels []string, maxLen int) bool {
	if len(labels) < 2 || len(labels) > maxLen {
		return false
	}
	for i, v := range labels {
		labels[i] = strings.TrimSpace(v)
		if !plainComponentText(labels[i]) || slices.Contains(labels[:i], labels[i]) {
			return false
		}
	}
	return true
}

func validFormula(value string, state *StateStore) bool {
	if len(value) > 512 {
		return false
	}
	ex, err := ParseExpr(value)
	if err != nil {
		return false
	}
	for _, key := range ReferencedKeys(ex) {
		if !state.ContainsKey(key) {
			return false
		}
	}
	return true
}

func validExcerpt(s string) bool {
	return strings.Count(s, "\n") < 32 && !strings.ContainsFunc(s, func(r rune) bool {
		return r != '\n' && r != '\t' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r))
	})
}
