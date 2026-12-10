package trajectory

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

// ChatFences are fenced languages the chat draws as rich blocks; anything else is a code sample.
var ChatFences = []string{"mermaid", "chart", "canvas", "compare", "genui", "widget"}

// DocOnlyFences are doc block types a model may still write as a fence; they become Markdown the chat reads.
var DocOnlyFences = []string{"kpi", "callout", "toggle", "issueCard", "baseEmbed"}

type kpiWrapper struct {
	Items []kpiItem `json:"items"`
}

type kpiItem struct {
	Label *string          `json:"label"`
	Value json.RawMessage  `json:"value"`
	Delta *json.RawMessage `json:"delta"`
}

type calloutBlock struct {
	Tone  *string `json:"tone"`
	Title *string `json:"title"`
	Text  string  `json:"text"`
}

type toggleBlock struct {
	Title *string `json:"title"`
	Text  *string `json:"text"`
}

func jsonScalarString(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return ""
	}
	if trimmed[0] == '"' {
		var s string
		if err := json.Unmarshal(trimmed, &s); err == nil {
			return s
		}
	}
	return compactJSONRaw(trimmed)
}

func mdTableCell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", `\|`), "\n", " ")
}

func lowerKPI(body string) (string, bool) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return "", false
	}
	var items []kpiItem
	switch trimmed[0] {
	case '{':
		var w kpiWrapper
		if err := json.Unmarshal([]byte(trimmed), &w); err != nil {
			return "", false
		}
		items = w.Items
	case '[':
		if err := json.Unmarshal([]byte(trimmed), &items); err != nil {
			return "", false
		}
	default:
		return "", false
	}
	if len(items) == 0 {
		return "", false
	}
	for _, item := range items {
		if item.Label == nil || len(bytes.TrimSpace(item.Value)) == 0 {
			return "", false
		}
	}
	var out strings.Builder
	out.WriteString("| | |\n|---|---|\n")
	for _, item := range items {
		value := "**" + mdTableCell(jsonScalarString(item.Value)) + "**"
		if item.Delta != nil {
			dt := bytes.TrimSpace(*item.Delta)
			if len(dt) > 0 && !bytes.Equal(dt, []byte("null")) {
				if d := jsonScalarString(dt); d != "" {
					value += " (" + mdTableCell(d) + ")"
				}
			}
		}
		out.WriteString("| ")
		out.WriteString(mdTableCell(*item.Label))
		out.WriteString(" | ")
		out.WriteString(value)
		out.WriteString(" |\n")
	}
	return out.String(), true
}

func lowerCallout(body string) (string, bool) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return "", false
	}
	var c calloutBlock
	if err := json.Unmarshal([]byte(trimmed), &c); err != nil {
		return "", false
	}
	kind := "NOTE"
	if c.Tone != nil {
		switch *c.Tone {
		case "warn":
			kind = "WARNING"
		case "bad":
			kind = "CAUTION"
		case "ok":
			kind = "TIP"
		}
	}
	var out strings.Builder
	out.WriteString("> [!")
	out.WriteString(kind)
	out.WriteString("]\n")
	if c.Title != nil {
		if t := strings.TrimSpace(*c.Title); t != "" {
			out.WriteString("> **")
			out.WriteString(t)
			out.WriteString("**\n")
		}
	}
	for _, line := range splitLines(c.Text) {
		out.WriteString("> ")
		out.WriteString(line)
		out.WriteByte('\n')
	}
	return out.String(), true
}

func lowerToggle(body string) (string, bool) {
	trimmed := strings.TrimSpace(body)
	if !strings.HasPrefix(trimmed, "{") {
		return "", false
	}
	var t toggleBlock
	if err := json.Unmarshal([]byte(trimmed), &t); err != nil {
		return "", false
	}
	var out strings.Builder
	if t.Title != nil {
		if title := strings.TrimSpace(*t.Title); title != "" {
			out.WriteString("**")
			out.WriteString(title)
			out.WriteString("**\n\n")
		}
	}
	if t.Text != nil {
		out.WriteString(*t.Text)
		out.WriteByte('\n')
	}
	if out.Len() == 0 {
		return "", false
	}
	return out.String(), true
}

func lowerDocFence(lang, body string) string {
	var lowered string
	var ok bool
	switch lang {
	case "kpi":
		lowered, ok = lowerKPI(body)
	case "callout":
		lowered, ok = lowerCallout(body)
	case "toggle":
		lowered, ok = lowerToggle(body)
	}
	if ok {
		return lowered
	}
	if !strings.HasSuffix(body, "\n") {
		return body + "\n"
	}
	return body
}

func splitInclusiveNewline(s string) []string {
	if s == "" {
		return nil
	}
	var out []string
	for len(s) > 0 {
		idx := strings.IndexByte(s, '\n')
		if idx < 0 {
			out = append(out, s)
			break
		}
		out = append(out, s[:idx+1])
		s = s[idx+1:]
	}
	return out
}

// LowerDocFences rewrites every doc-only fence in text as Markdown; other text is kept byte for byte.
func LowerDocFences(text string) string {
	hasAny := false
	for _, lang := range DocOnlyFences {
		if strings.Contains(text, "```"+lang) {
			hasAny = true
			break
		}
	}
	if !hasAny {
		return text
	}
	var out strings.Builder
	out.Grow(len(text))
	lines := splitInclusiveNewline(text)
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		trimmed := strings.TrimRightFunc(line, unicode.IsSpace)
		after, isFence := strings.CutPrefix(trimmed, "```")
		if !isFence {
			out.WriteString(line)
			continue
		}
		lang := strings.TrimSpace(after)
		if slices.Contains(DocOnlyFences, lang) {
			var body strings.Builder
			closed := false
			for i+1 < len(lines) {
				i++
				inner := lines[i]
				if strings.TrimRightFunc(inner, unicode.IsSpace) == "```" {
					closed = true
					break
				}
				body.WriteString(inner)
			}
			if closed {
				out.WriteString(lowerDocFence(lang, body.String()))
			} else {
				out.WriteString(line)
				out.WriteString(body.String())
			}
		} else {
			out.WriteString(line)
			for i+1 < len(lines) {
				i++
				inner := lines[i]
				out.WriteString(inner)
				if strings.TrimRightFunc(inner, unicode.IsSpace) == "```" {
					break
				}
			}
		}
	}
	return out.String()
}
