package tools

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	reTitle         = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reNoiseBlock    = regexp.MustCompile(`(?is)<script\b[^>]*>.*?</script>|<style\b[^>]*>.*?</style>|<noscript\b[^>]*>.*?</noscript>|<svg\b[^>]*>.*?</svg>|<nav\b[^>]*>.*?</nav>|<footer\b[^>]*>.*?</footer>|<header\b[^>]*>.*?</header>|<aside\b[^>]*>.*?</aside>`)
	reComment       = regexp.MustCompile(`(?s)<!--.*?-->`)
	rePre           = regexp.MustCompile(`(?is)<pre[^>]*>(.*?)</pre>`)
	reCode          = regexp.MustCompile(`(?is)<code[^>]*>(.*?)</code>`)
	reLink          = regexp.MustCompile(`(?is)<a\b[^>]*href\s*=\s*["']([^"']*)["'][^>]*>(.*?)</a>`)
	reHeading       = regexp.MustCompile(`(?is)<h([1-4])\b[^>]*>(.*?)</h[1-4]>`)
	reBlockquote    = regexp.MustCompile(`(?is)<blockquote\b[^>]*>(.*?)</blockquote>`)
	reLi            = regexp.MustCompile(`(?is)<li\b[^>]*>(.*?)</li>`)
	reBr            = regexp.MustCompile(`(?i)<br\s*/?>`)
	reBlockEnd      = regexp.MustCompile(`(?i)</?(p|div|section|article|main|tr|table|ul|ol|dl|dt|dd|figure|figcaption)\b[^>]*>`)
	reTag           = regexp.MustCompile(`(?s)<[^>]+>`)
	reMultiNL       = regexp.MustCompile(`\n{3,}`)
	reNumericEntity = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)
	reDDGLink       = regexp.MustCompile(`(?is)<a[^>]*class="[^"]*result__a[^"]*"[^>]*href="([^"]+)"[^>]*>(.*?)</a>`)
	reDDGSnippet    = regexp.MustCompile(`(?is)<[^>]*class="[^"]*result__snippet[^"]*"[^>]*>(.*?)</[^>]+>`)
)

// FetchedDocument represents a web page fetched and converted to readable Markdown.
type FetchedDocument struct {
	URL       string `json:"url"`
	Title     string `json:"title"`
	Markdown  string `json:"markdown"`
	Truncated bool   `json:"truncated"`
}

const (
	defaultMaxFetchChars = 16_000
	minMaxFetchChars     = 500
	maxMaxFetchChars     = 32_000
)

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func truncateDocument(doc FetchedDocument, maxChars int) FetchedDocument {
	limit := clampInt(maxChars, minMaxFetchChars, maxMaxFetchChars)
	runes := []rune(doc.Markdown)
	if len(runes) > limit {
		doc.Markdown = strings.TrimRight(string(runes[:limit]), " \t\r\n")
		doc.Truncated = true
	}
	return doc
}

func stripHTMLTags(input string) string {
	return reTag.ReplaceAllString(input, "")
}

func collapseInlineWS(input string) string {
	var b strings.Builder
	b.Grow(len(input))
	prevWS := false
	for _, r := range input {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f' || r == '\v' {
			if !prevWS {
				b.WriteByte(' ')
				prevWS = true
			}
		} else {
			b.WriteRune(r)
			prevWS = false
		}
	}
	return b.String()
}

// DecodeHTMLEntities decodes standard named and numeric HTML character entities.
func DecodeHTMLEntities(input string) string {
	replacer := strings.NewReplacer(
		"&amp;", "&",
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", `"`,
		"&#39;", "'",
		"&apos;", "'",
		"&nbsp;", " ",
	)
	replaced := replacer.Replace(input)
	return reNumericEntity.ReplaceAllStringFunc(replaced, func(match string) string {
		sub := reNumericEntity.FindStringSubmatch(match)
		if len(sub) < 2 {
			return match
		}
		raw := sub[1]
		var code int64
		var err error
		if strings.HasPrefix(raw, "x") || strings.HasPrefix(raw, "X") {
			code, err = strconv.ParseInt(raw[1:], 16, 32)
		} else {
			code, err = strconv.ParseInt(raw, 10, 32)
		}
		if err != nil || code < 0 || code > 0x10FFFF {
			return match
		}
		return string(rune(code))
	})
}

func looksLikeHTML(text string) bool {
	trimmed := strings.TrimLeft(text, " \t\r\n")
	if len(trimmed) > 256 {
		trimmed = trimmed[:256]
	}
	lower := strings.ToLower(trimmed)
	return strings.Contains(lower, "<!doctype html") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "<body") ||
		strings.Contains(lower, "<article") ||
		strings.Contains(lower, "<p>")
}

// ExtractReadableMarkdown extracts title and readable Markdown from raw HTML.
func ExtractReadableMarkdown(html, rawURL string, maxChars int) FetchedDocument {
	title := ""
	if m := reTitle.FindStringSubmatch(html); len(m) >= 2 {
		title = strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(m[1])))
	}
	baseURL, _ := url.Parse(rawURL)

	text := reComment.ReplaceAllString(html, "")
	text = reNoiseBlock.ReplaceAllString(text, "")

	text = rePre.ReplaceAllStringFunc(text, func(match string) string {
		sub := rePre.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1])))
		return "\n\n```\n" + inner + "\n```\n\n"
	})

	text = reCode.ReplaceAllStringFunc(text, func(match string) string {
		sub := reCode.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1])))
		if inner == "" {
			return ""
		}
		return "`" + inner + "`"
	})

	text = reHeading.ReplaceAllStringFunc(text, func(match string) string {
		sub := reHeading.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		level, err := strconv.Atoi(sub[1])
		if err != nil {
			level = 1
		}
		level = clampInt(level, 1, 4)
		hashes := strings.Repeat("#", level)
		inner := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[2]))))
		if inner == "" {
			return ""
		}
		return "\n\n" + hashes + " " + inner + "\n\n"
	})

	text = reBlockquote.ReplaceAllStringFunc(text, func(match string) string {
		sub := reBlockquote.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := DecodeHTMLEntities(stripHTMLTags(sub[1]))
		var lines []string
		for _, l := range SplitLines(inner) {
			cl := collapseInlineWS(strings.TrimSpace(l))
			if cl != "" {
				lines = append(lines, "> "+cl)
			}
		}
		if len(lines) == 0 {
			return ""
		}
		return "\n\n" + strings.Join(lines, "\n") + "\n\n"
	})

	text = reLink.ReplaceAllStringFunc(text, func(match string) string {
		sub := reLink.FindStringSubmatch(match)
		if len(sub) < 3 {
			return ""
		}
		href := strings.TrimSpace(DecodeHTMLEntities(sub[1]))
		label := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[2]))))
		if label == "" {
			return ""
		}
		if href == "" || strings.HasPrefix(href, "#") || strings.HasPrefix(strings.ToLower(href), "javascript:") {
			return label
		}
		resolved := href
		if baseURL != nil {
			if ref, err := url.Parse(href); err == nil {
				resolved = baseURL.ResolveReference(ref).String()
			}
		}
		return "[" + label + "](" + resolved + ")"
	})

	text = reLi.ReplaceAllStringFunc(text, func(match string) string {
		sub := reLi.FindStringSubmatch(match)
		if len(sub) < 2 {
			return ""
		}
		inner := collapseInlineWS(strings.TrimSpace(DecodeHTMLEntities(stripHTMLTags(sub[1]))))
		if inner == "" {
			return ""
		}
		return "\n- " + inner
	})

	text = reBr.ReplaceAllString(text, "\n")
	text = reBlockEnd.ReplaceAllString(text, "\n\n")
	text = stripHTMLTags(text)
	text = DecodeHTMLEntities(text)

	rawLines := SplitLines(text)
	normLines := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		trimmed := strings.TrimRight(line, " \t\r")
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "#") ||
			strings.HasPrefix(trimmed, "- ") || strings.HasPrefix(trimmed, "> ") {
			normLines = append(normLines, strings.TrimLeft(trimmed, " \t"))
		} else {
			normLines = append(normLines, collapseInlineWS(strings.TrimSpace(trimmed)))
		}
	}
	joined := strings.TrimSpace(strings.Join(normLines, "\n"))
	collapsed := reMultiNL.ReplaceAllString(joined, "\n\n")

	doc := FetchedDocument{
		URL:       rawURL,
		Title:     title,
		Markdown:  collapsed,
		Truncated: false,
	}
	return truncateDocument(doc, maxChars)
}
