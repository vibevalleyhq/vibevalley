package chat

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"vibevalley.dev/vibevalley/gui/design"
)

// CleanReadOutput strips common line-number prefixes and header notices from read_file outputs.
func CleanReadOutput(raw string, startLine int) (code string, effectiveStart int) {
	effectiveStart = max(1, startLine)
	cleaned := reSystemRemind.ReplaceAllString(raw, "")
	trimmed := strings.TrimRight(cleaned, "\n")
	if trimmed == "" {
		return "", effectiveStart
	}
	lines := strings.Split(trimmed, "\n")
	startIdx := 0
	if len(lines) > 0 && strings.HasPrefix(lines[0], "Showing lines ") {
		startIdx = 1
	}
	out := make([]string, 0, len(lines)-startIdx)
	firstParsed := false
	for i := startIdx; i < len(lines); i++ {
		line := lines[i]
		trimmedLeft := strings.TrimLeft(line, " ")
		digits := 0
		for digits < len(trimmedLeft) && trimmedLeft[digits] >= '0' && trimmedLeft[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits < len(trimmedLeft) {
			rest := trimmedLeft[digits:]
			var stripped string
			matched := false
			if after, ok := strings.CutPrefix(rest, ": "); ok {
				stripped, matched = after, true
			} else if rest == ":" {
				stripped, matched = "", true
			} else if after, ok := strings.CutPrefix(rest, "→"); ok {
				stripped, matched = after, true
			}
			if matched {
				if !firstParsed {
					if n, err := strconv.Atoi(trimmedLeft[:digits]); err == nil && n > 0 {
						effectiveStart = n
					}
					firstParsed = true
				}
				out = append(out, stripped)
				continue
			}
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n"), effectiveStart
}

// ShouldRenderPreviewFailureOutput reports whether a failed rich tool preview should surface raw error output.
func ShouldRenderPreviewFailureOutput(failed, hasRichPreview bool, rawOutput string) bool {
	return failed && hasRichPreview && strings.TrimSpace(rawOutput) != ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func firstPositive(vals ...int) int {
	for _, v := range vals {
		if v > 0 {
			return v
		}
	}
	return 0
}

func parseExitCodeFromOutput(output string, failed bool) *int {
	if m := reExitCodeLine.FindStringSubmatch(output); len(m) == 2 {
		if code, err := strconv.Atoi(m[1]); err == nil {
			if failed && code == 0 {
				c := 1
				return &c
			}
			return &code
		}
	}
	if failed {
		c := 1
		return &c
	}
	return nil
}

func inferCodeLangFromPath(fp string) string {
	switch strings.ToLower(filepath.Base(fp)) {
	case "dockerfile":
		return "dockerfile"
	case "makefile", "gnumakefile":
		return "makefile"
	case "justfile":
		return "bash"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(fp), "."))
	switch ext {
	case "rs":
		return "rust"
	case "ts", "mts", "cts":
		return "typescript"
	case "js", "mjs", "cjs":
		return "javascript"
	case "py":
		return "python"
	case "sh", "zsh":
		return "bash"
	case "yml":
		return "yaml"
	case "md":
		return "markdown"
	case "scss", "less":
		return "css"
	case "htm", "xml", "svg", "vue", "svelte":
		return "html"
	case "h":
		return "c"
	case "cc", "cxx", "hpp", "hh":
		return "cpp"
	case "kt", "kts":
		return "kotlin"
	case "rb":
		return "ruby"
	case "gql":
		return "graphql"
	case "tf":
		return "hcl"
	case "patch":
		return "diff"
	case "env", "conf":
		return "ini"
	default:
		return ext
	}
}

func extractURLDomain(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

func parseWebSourcesFromOutput(output, fallbackURL string) []WebSourceItem {
	seen := make(map[string]bool)
	var out []WebSourceItem
	add := func(title, rawURL, snippet string) {
		rawURL = strings.TrimRight(strings.TrimSpace(rawURL), ".,;:")
		if rawURL == "" || seen[rawURL] {
			return
		}
		dom := extractURLDomain(rawURL)
		if dom == "" {
			return
		}
		seen[rawURL] = true
		title = strings.TrimSpace(title)
		if title == "" {
			title = dom
		}
		out = append(out, WebSourceItem{
			Title:   design.TruncateRunes(title, 72),
			URL:     rawURL,
			Domain:  dom,
			Snippet: design.TruncateRunes(strings.TrimSpace(snippet), 140),
		})
	}
	trimmed := strings.TrimSpace(output)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		type webRes struct {
			Title   string `json:"title"`
			URL     string `json:"url"`
			Link    string `json:"link"`
			Snippet string `json:"snippet"`
			Summary string `json:"summary"`
		}
		var env struct {
			Results []webRes `json:"results"`
			Sources []webRes `json:"sources"`
			Items   []webRes `json:"items"`
		}
		if json.Unmarshal([]byte(trimmed), &env) == nil {
			for _, list := range [][]webRes{env.Results, env.Sources, env.Items} {
				for _, r := range list {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		} else {
			var arr []webRes
			if json.Unmarshal([]byte(trimmed), &arr) == nil {
				for _, r := range arr {
					add(r.Title, firstNonEmpty(r.URL, r.Link), firstNonEmpty(r.Snippet, r.Summary))
				}
			}
		}
	}
	if len(out) == 0 {
		for _, m := range reMarkdownLink.FindAllStringSubmatch(output, 16) {
			if len(m) == 3 {
				add(m[1], m[2], "")
			}
		}
	}
	if len(out) == 0 {
		for _, raw := range reBareHTTPURL.FindAllString(output, 16) {
			add("", raw, "")
		}
	}
	if len(out) == 0 && fallbackURL != "" {
		add("", fallbackURL, "")
	}
	return out
}

func parseSearchMatchGroups(output string, maxFiles, maxLinesPerFile int) ([]SearchMatchGroup, int) {
	if strings.TrimSpace(output) == "" {
		return nil, 0
	}
	var order []string
	byFile := make(map[string]*SearchMatchGroup)
	total := 0
	for rawLine := range strings.SplitSeq(output, "\n") {
		line := strings.TrimRight(rawLine, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		if m := reGrepMatchRow.FindStringSubmatch(line); len(m) == 4 {
			fp := strings.TrimSpace(m[1])
			ln, _ := strconv.Atoi(m[2])
			txt := strings.TrimSpace(m[3])
			total++
			grp, ok := byFile[fp]
			if !ok {
				if len(order) >= maxFiles {
					continue
				}
				order = append(order, fp)
				grp = &SearchMatchGroup{FilePath: fp}
				byFile[fp] = grp
			}
			if len(grp.Matches) < maxLinesPerFile {
				grp.Matches = append(grp.Matches, SearchMatchLine{Line: ln, Text: txt})
			}
			continue
		}
		cand := strings.TrimSpace(line)
		if !strings.ContainsAny(cand, " \t") && (strings.Contains(cand, "/") || strings.Contains(cand, ".")) {
			total++
			if _, ok := byFile[cand]; !ok && len(order) < maxFiles {
				order = append(order, cand)
				byFile[cand] = &SearchMatchGroup{FilePath: cand}
			}
		}
	}
	out := make([]SearchMatchGroup, 0, len(order))
	for _, fp := range order {
		out = append(out, *byFile[fp])
	}
	return out, total
}

func parseStructuredToolParams(rawJSON string) []ToolParamKV {
	trimmed := strings.TrimSpace(rawJSON)
	if !strings.HasPrefix(trimmed, "{") {
		return nil
	}
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed), &obj) != nil || len(obj) == 0 {
		return nil
	}
	keys := make([]string, 0, len(obj))
	for k := range obj {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]ToolParamKV, 0, len(keys))
	for _, k := range keys {
		raw := strings.TrimSpace(string(obj[k]))
		if raw == "" || raw == "null" || raw == `""` || raw == "[]" || raw == "{}" {
			continue
		}
		val := raw
		var s string
		if json.Unmarshal(obj[k], &s) == nil {
			val = strings.TrimSpace(s)
			if val == "" {
				continue
			}
		}
		isURL := strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://")
		isPath := !isURL && !strings.ContainsAny(val, "\n\t ") && (strings.Contains(val, "/") || strings.HasSuffix(val, ".go") || strings.HasSuffix(val, ".md") || strings.HasSuffix(val, ".ts") || strings.HasSuffix(val, ".json"))
		isLong := strings.Contains(val, "\n") || len([]rune(val)) > 72
		out = append(out, ToolParamKV{Key: k, Value: val, IsPath: isPath, IsURL: isURL, Long: isLong})
	}
	return out
}
