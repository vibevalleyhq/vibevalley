package core

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/goccy/go-yaml"
)

// SplitFrontMatter splits a Markdown document beginning with a `---` YAML front
// matter fence into (yamlHeader, body, true). If no valid front matter envelope
// exists, it returns ("", text, false).
func SplitFrontMatter(text string) (header string, body string, ok bool) {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	rest, hasOpen := strings.CutPrefix(normalized, "---\n")
	if !hasOpen {
		return "", normalized, false
	}
	if afterEmpty, isEmpty := strings.CutPrefix(rest, "---\n"); isEmpty {
		return "", afterEmpty, true
	}
	if rest == "---" {
		return "", "", true
	}
	if fm, after, found := strings.Cut(rest, "\n---\n"); found {
		return fm, after, true
	}
	if fm, found := strings.CutSuffix(rest, "\n---"); found {
		return fm, "", true
	}
	return "", normalized, false
}

// ParseFrontMatterMap decodes a YAML front matter block into a flat string map
// using goccy/go-yaml (ordered MapSlice, zero map[string]any). String values
// are trimmed of surrounding whitespace/newlines.
func ParseFrontMatterMap(yamlHeader string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(yamlHeader) == "" {
		return out
	}
	var entries yaml.MapSlice
	if err := yaml.UnmarshalWithOptions([]byte(yamlHeader), &entries, yaml.UseOrderedMap(), yaml.AllowDuplicateMapKey()); err != nil {
		return out
	}
	for _, item := range entries {
		k, ok := item.Key.(string)
		if !ok {
			k = fmt.Sprint(item.Key)
		}
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		if s, ok := yamlScalarToString(item.Value); ok {
			out[key] = s
		}
	}
	return out
}

func yamlScalarToString(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(x), true
	case bool:
		return strconv.FormatBool(x), true
	case int:
		return strconv.Itoa(x), true
	case int64:
		return strconv.FormatInt(x, 10), true
	case uint64:
		return strconv.FormatUint(x, 10), true
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), true
	default:
		return "", false
	}
}
