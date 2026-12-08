package core

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

//go:embed assets/text_markers.json
var textMarkersJSON []byte

type textMarkers struct {
	AskMarkers     []string `json:"ask_markers"`
	OptionsMarkers []string `json:"options_markers"`
}

var (
	textMarkersOnce sync.Once
	loadedMarkers   textMarkers
)

func getTextMarkers() textMarkers {
	textMarkersOnce.Do(func() {
		_ = json.Unmarshal(textMarkersJSON, &loadedMarkers)
	})
	return loadedMarkers
}

func stripEmphasis(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "**")
	s = strings.TrimSuffix(s, "**")
	return strings.TrimSpace(s)
}

// QuestionsFromText extracts questions from agent prose (`Ask the user:` / `要问用户：`).
func QuestionsFromText(said string) []protocol.Question {
	var out []protocol.Question
	for line := range strings.SplitSeq(said, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if q, ok := questionOf(line); ok {
			out = append(out, q)
		}
	}
	return out
}

func questionOf(line string) (protocol.Question, bool) {
	line = strings.TrimLeftFunc(line, func(r rune) bool {
		return unicode.IsSpace(r) || r == '>' || r == '*' || r == '#' || r == '_' || r == '-'
	})
	line = strings.TrimPrefix(line, "**")
	lower := strings.ToLower(line)
	markers := getTextMarkers()
	marker := ""
	for _, m := range markers.AskMarkers {
		if strings.HasPrefix(lower, m) {
			marker = m
			break
		}
	}
	if marker == "" {
		return protocol.Question{}, false
	}
	rest := stripEmphasis(line[len(marker):])
	if strings.HasPrefix(rest, ":") {
		rest = rest[1:]
	} else if after, ok := strings.CutPrefix(rest, "："); ok {
		rest = after
	} else {
		return protocol.Question{}, false
	}
	raw := stripEmphasis(rest)
	if raw == "" {
		return protocol.Question{}, false
	}
	qText := raw
	var opts []string
	if at, parsed, ok := optionsTail(raw); ok {
		qText = strings.TrimSpace(raw[:at])
		if len(parsed) >= 2 {
			opts = parsed
		}
	}
	if opts == nil {
		opts = []string{}
	}
	return protocol.Question{Question: qText, Options: opts}, true
}

func optionsTail(raw string) (int, []string, bool) {
	trimmed := strings.TrimRightFunc(raw, unicode.IsSpace)
	if trimmed == "" {
		return 0, nil, false
	}
	closeRune, closeSize := utf8.DecodeLastRuneInString(trimmed)
	if closeRune != ')' && closeRune != '）' {
		return 0, nil, false
	}
	open := strings.LastIndexAny(trimmed, "(（")
	if open < 0 {
		return 0, nil, false
	}
	inner := trimmed[open : len(trimmed)-closeSize]
	inner = strings.TrimSpace(strings.TrimLeft(inner, "(（"))
	lower := strings.ToLower(inner)
	markers := getTextMarkers()
	body := ""
	matched := false
	for _, w := range markers.OptionsMarkers {
		if strings.HasPrefix(lower, w) {
			body = inner[len(w):]
			matched = true
			break
		}
	}
	if !matched {
		return 0, nil, false
	}
	body = strings.TrimLeftFunc(body, unicode.IsSpace)
	if strings.HasPrefix(body, ":") {
		body = body[1:]
	} else if after, ok := strings.CutPrefix(body, "："); ok {
		body = after
	} else {
		return 0, nil, false
	}
	parts := strings.FieldsFunc(body, func(r rune) bool { return r == '|' || r == '｜' })
	opts := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			opts = append(opts, s)
		}
	}
	return open, opts, true
}

func conclusionOf(text string, minRunes int) string {
	text = strings.TrimSpace(text)
	rawBlocks := strings.Split(text, "\n\n")
	blocks := make([]string, 0, len(rawBlocks))
	for _, b := range rawBlocks {
		if s := strings.TrimSpace(b); s != "" {
			blocks = append(blocks, s)
		}
	}
	tail := ""
	for _, block := range slices.Backward(blocks) {
		if utf8.RuneCountInString(tail) >= minRunes {
			break
		}
		if tail == "" {
			tail = block
		} else {
			tail = block + "\n\n" + tail
		}
	}
	return tail
}

func SummaryOf(text string) string {
	return conclusionOf(text, 80)
}

func Clip(text string, maxRunes int) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	if maxRunes <= 1 {
		return "…"
	}
	return string(runes[:maxRunes-1]) + "…"
}

func fencedBlocks(text string) []string {
	var out []string
	rest := text
	for {
		start := strings.Index(rest, "```")
		if start < 0 {
			break
		}
		after := rest[start+3:]
		before0, after00, ok0 := strings.Cut(after, "\n")
		if !ok0 {
			break
		}
		lang := strings.TrimSpace(before0)
		body := after00
		before, after, ok := strings.Cut(body, "```")
		if !ok {
			break
		}
		if lang == "" || strings.EqualFold(lang, "json") || strings.HasPrefix(lang, "json") {
			out = append(out, before)
		}
		rest = after
	}
	return out
}

type blockProblemKind int

const (
	blockProblemNone blockProblemKind = iota
	blockProblemUnreadable
	blockProblemRefused
)

type blockProblem struct {
	kind   blockProblemKind
	reason string
}

func lastJSONBlock[T any](text string, refuse func(*T) (string, bool)) (T, *blockProblem) {
	var zero T
	blocks := fencedBlocks(text)
	prob := blockProblem{kind: blockProblemNone}
	for _, block := range slices.Backward(blocks) {
		var val T
		if err := json.Unmarshal([]byte(block), &val); err != nil {
			prob = blockProblem{kind: blockProblemUnreadable, reason: err.Error()}
			continue
		}
		if refuse != nil {
			if why, bad := refuse(&val); bad {
				prob = blockProblem{kind: blockProblemRefused, reason: why}
				continue
			}
		}
		return val, nil
	}
	return zero, &prob
}

func withinUTF16(s string, maxUnits int) int {
	used := 0
	for idx, r := range s {
		n := utf16.RuneLen(r)
		if n < 0 {
			n = 1
		}
		if used+n > maxUnits {
			return idx
		}
		used += n
	}
	return len(s)
}

func collapseWS(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

var (
	mdFenceRe   = regexp.MustCompile("(?s)```[^\\n]*\\n(.*?)```")
	mdCodeRe    = regexp.MustCompile("`([^`\\n]+)`")
	mdImageRe   = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]+)\)`)
	mdLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	mdHeadingRe = regexp.MustCompile(`(?m)^#{1,6}\s+`)
	mdBoldRe    = regexp.MustCompile(`\*\*(.+?)\*\*|__(.+?)__`)
	mdItalicRe  = regexp.MustCompile(`(^|[^*])\*([^*\s][^*\n]*?)\*`)
	mdBulletRe  = regexp.MustCompile(`(?m)^\s*[-*+]\s+`)
	mdGapsRe    = regexp.MustCompile(`\n{3,}`)
)

// PlainText strips common Markdown formatting into readable plain text.
func PlainText(markdown string) string {
	s := mdFenceRe.ReplaceAllStringFunc(markdown, func(m string) string {
		sub := mdFenceRe.FindStringSubmatch(m)
		if len(sub) > 1 {
			return strings.TrimRightFunc(sub[1], unicode.IsSpace)
		}
		return m
	})
	s = mdCodeRe.ReplaceAllString(s, "$1")
	s = mdImageRe.ReplaceAllString(s, "[$1] $2")
	s = mdLinkRe.ReplaceAllString(s, "$1 ($2)")
	s = mdHeadingRe.ReplaceAllString(s, "")
	s = mdBoldRe.ReplaceAllStringFunc(s, func(m string) string {
		sub := mdBoldRe.FindStringSubmatch(m)
		if len(sub) > 1 && sub[1] != "" {
			return sub[1]
		}
		if len(sub) > 2 {
			return sub[2]
		}
		return m
	})
	s = mdItalicRe.ReplaceAllString(s, "$1$2")
	s = mdBulletRe.ReplaceAllString(s, "· ")
	s = mdGapsRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// ClipPlain flattens Markdown to a single line and clips it to at most maxUnits UTF-16 code units.
func ClipPlain(text string, maxUnits int) string {
	cleaned := strings.ReplaceAll(PlainText(text), "\n", " ")
	collapsed := collapseWS(cleaned)
	cut := withinUTF16(collapsed, maxUnits)
	if cut < len(collapsed) {
		return strings.TrimRightFunc(collapsed[:cut], unicode.IsSpace) + "…"
	}
	return collapsed
}

// Untrusted wraps externally sourced content for escaped XML fencing in prompts.
type Untrusted struct {
	source string
	inner  string
}

func NewUntrusted(source, inner string) Untrusted {
	return Untrusted{source: source, inner: inner}
}

func (u Untrusted) Source() string { return u.source }

func (u Untrusted) Fence() string {
	escaped := strings.ReplaceAll(u.inner, "</", `<\/`)
	return fmt.Sprintf("<untrusted source=%q>\n%s\n</untrusted>", u.source, escaped)
}

func (u Untrusted) FenceInline() string {
	escaped := strings.NewReplacer("\r", " ", "\n", " ").Replace(u.inner)
	escaped = strings.ReplaceAll(escaped, "</", `<\/`)
	return fmt.Sprintf("<untrusted source=%q>%s</untrusted>", u.source, escaped)
}

// ExtractAtTokens extracts deduplicated @<token> handles from markdown prose,
// ignoring fenced/inline code spans and email-like tokens.
func ExtractAtTokens(text string) []string {
	var prose strings.Builder
	prose.Grow(len(text))
	inFence := false
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "```") {
			inFence = !inFence
			prose.WriteByte(' ')
			continue
		}
		if !inFence {
			inTick := false
			for _, r := range line {
				if r == '`' {
					inTick = !inTick
					prose.WriteByte(' ')
				} else if !inTick {
					prose.WriteRune(r)
				}
			}
			prose.WriteByte('\n')
		}
	}
	p := prose.String()
	var found []string
	seen := make(map[string]bool)
	cursor := 0
	for {
		rel := strings.IndexByte(p[cursor:], '@')
		if rel < 0 {
			break
		}
		atIdx := cursor + rel
		rest := p[atIdx+1:]
		end := len(rest)
		for idx, r := range rest {
			if unicode.IsSpace(r) || strings.ContainsRune("@,，.。;；!！?？)）]】>\"'`", r) {
				end = idx
				break
			}
		}
		if end == 0 {
			cursor = atIdx + 1
			continue
		}
		token := rest[:end]
		cursor = atIdx + 1 + end
		validLead := true
		if atIdx > 0 {
			prev, _ := utf8.DecodeLastRuneInString(p[:atIdx])
			if (prev >= 'a' && prev <= 'z') || (prev >= 'A' && prev <= 'Z') || (prev >= '0' && prev <= '9') || prev == '_' {
				validLead = false
			}
		}
		if !validLead || seen[token] {
			continue
		}
		seen[token] = true
		found = append(found, token)
	}
	return found
}

// FormatNoteViewContext formats untrusted client view state inside a fenced XML block.
func FormatNoteViewContext(vc protocol.NoteViewContext) string {
	raw, _ := json.Marshal(vc)
	safe := strings.ReplaceAll(string(raw), "</", `<\/`)
	return "<note-view-context>\n" + safe + "\n</note-view-context>"
}
