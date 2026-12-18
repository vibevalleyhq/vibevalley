package rich

import (
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/markdown"
)

// Pattern constants aligned with crates/rich/src/markdown_base.rs and markdown_ext.rs.
const (
	// PatternIssue matches `#12` issue references outside code and links.
	PatternIssue = `(^|[\s(（，。,])#(\d+)\b`
	// PatternMention matches `@mention` tokens (including canonical agent:/user:/session: prefixes).
	PatternMention = `(^|[\s(（，。,])@((?:agent:|user:|session:)?[\p{L}\p{N}_-]+)`
	// PatternNote matches `[[note:id]]` or `[[note:id|Label]]` wikilinks.
	PatternNote = `\[\[note:([^\]|\n]+)(?:\|([^\]\n]+))?\]\]`
	// PatternFileURL matches bare `file://...` URLs.
	PatternFileURL = `file://[^\s<>"'\x60]+`
	// PatternLocalImagePath matches bare absolute or home-relative local image paths in prose.
	PatternLocalImagePath = `(?i)(^|[\s(（，。,:：])((?:~|/Users|/tmp|/private|/var|/Volumes)/[^\s<>"'\x60，。；：！？、（）]+\.(?:png|jpe?g|gif|webp|svg|bmp|ico))`
)

var (
	reIssue          = regexp.MustCompile(PatternIssue)
	reMention        = regexp.MustCompile(PatternMention)
	reNote           = regexp.MustCompile(PatternNote)
	reFileURL        = regexp.MustCompile(PatternFileURL)
	reLocalImagePath = regexp.MustCompile(PatternLocalImagePath)
)

// VvInlineMark is a formatting or link mark on a VvInlineSpan.
type VvInlineMark struct {
	Kind string `json:"kind"`
	Href string `json:"href,omitempty"`
}

// VvInlineRef is an entity reference payload carried by a VvInlineSpan when Kind == "ref".
type VvInlineRef struct {
	Kind  string `json:"kind"`
	ID    string `json:"id"`
	Label string `json:"label"`
	Embed bool   `json:"embed"`
	Raw   string `json:"raw"`
}

// VvInlineSpan is one structured inline Markdown span matching crates/rich/src/inline_spans.rs.
type VvInlineSpan struct {
	Kind    string         `json:"kind"`
	Text    string         `json:"text,omitempty"`
	URL     string         `json:"url,omitempty"`
	Display bool           `json:"display,omitempty"`
	Target  *VvInlineRef   `json:"target,omitempty"`
	Marks   []VvInlineMark `json:"marks"`
}

// ParseInlineSpans parses inline Markdown into structured VvInlineSpan runs via kit/markdown.
func ParseInlineSpans(input string) []VvInlineSpan {
	raw := markdown.ParseInlineSpans(input)
	out := make([]VvInlineSpan, 0, len(raw))
	for _, sp := range raw {
		marks := make([]VvInlineMark, len(sp.Marks))
		for i, m := range sp.Marks {
			marks[i] = VvInlineMark{
				Kind: m.Kind.String(),
				Href: m.Href,
			}
		}
		switch sp.Kind {
		case markdown.SpanText:
			out = append(out, VvInlineSpan{
				Kind:  "text",
				Text:  sp.Text,
				Marks: marks,
			})
		case markdown.SpanRef:
			var ref *VvInlineRef
			if sp.Target != nil {
				ref = &VvInlineRef{
					Kind:  sp.Target.Kind.String(),
					ID:    sp.Target.ID,
					Label: sp.Target.Label,
					Embed: sp.Target.Embed,
					Raw:   sp.Target.Raw,
				}
			}
			out = append(out, VvInlineSpan{
				Kind:   "ref",
				Target: ref,
				Marks:  marks,
			})
		case markdown.SpanHardBreak:
			out = append(out, VvInlineSpan{
				Kind:  "hardBreak",
				Marks: []VvInlineMark{},
			})
		case markdown.SpanMath:
			out = append(out, VvInlineSpan{
				Kind:    "math",
				Text:    sp.Text,
				Display: sp.Display,
				Marks:   marks,
			})
		case markdown.SpanImage:
			out = append(out, VvInlineSpan{
				Kind:  "image",
				Text:  sp.Alt,
				URL:   sp.URL,
				Marks: marks,
			})
		}
	}
	return out
}

// InlineEntityKind classifies VibeValley entity tokens discovered inside plain Markdown text runs.
type InlineEntityKind uint8

const (
	InlineEntityText InlineEntityKind = iota
	InlineEntityIssue
	InlineEntityMention
	InlineEntityNote
	InlineEntityFileLink
)

// InlineEntityToken is one plain-text or entity token emitted by ScanInlineEntities.
type InlineEntityToken struct {
	Kind        InlineEntityKind
	Text        string
	IssueNumber uint32
	MentionName string
	NoteID      string
	NoteLabel   string
	FileURL     *ParsedFileURL
}

// ParseNoteAttrs normalizes (noteID, displayLabel) from a `[[note:id|alias]]` match.
func ParseNoteAttrs(idRaw, aliasRaw string) (string, string, bool) {
	id := strings.TrimSpace(idRaw)
	if id == "" {
		return "", "", false
	}
	label := strings.TrimSpace(aliasRaw)
	if label == "" {
		label = id
	}
	return id, label, true
}

// ScanInlineEntities tokenizes plain text (outside code/links) into text segments and
// VibeValley inline entities: `#123` issue chips, `@mention` handles (when mentions=true),
// `[[note:id|Label]]` wikilinks, and bare `file://...` URLs.
func ScanInlineEntities(text string, mentions bool) []InlineEntityToken {
	if text == "" {
		return nil
	}

	type candidate struct {
		start int
		end   int
		tok   InlineEntityToken
	}

	var out []InlineEntityToken
	pos := 0

	for pos < len(text) {
		rem := text[pos:]
		var best *candidate

		pick := func(c candidate) {
			if best == nil || c.start < best.start || (c.start == best.start && c.end > best.end) {
				cp := c
				best = &cp
			}
		}

		// 1. Issue `#123`
		if loc := reIssue.FindStringSubmatchIndex(rem); loc != nil {
			prefixEnd := loc[3] // end of group 1 (leading boundary)
			numStr := rem[loc[4]:loc[5]]
			if num64, err := strconv.ParseUint(numStr, 10, 32); err == nil {
				// Enforce boundary only at start of whole string if group 1 is empty.
				if prefixEnd > 0 || pos == 0 || isEntityBoundaryBefore(text[:pos]) {
					pick(candidate{
						start: pos + prefixEnd,
						end:   pos + loc[1],
						tok: InlineEntityToken{
							Kind:        InlineEntityIssue,
							Text:        "#" + numStr,
							IssueNumber: uint32(num64),
						},
					})
				}
			}
		}

		// 2. Mention `@handle`
		if mentions {
			if loc := reMention.FindStringSubmatchIndex(rem); loc != nil {
				prefixEnd := loc[3]
				name := rem[loc[4]:loc[5]]
				if name != "" && (prefixEnd > 0 || pos == 0 || isEntityBoundaryBefore(text[:pos])) {
					pick(candidate{
						start: pos + prefixEnd,
						end:   pos + loc[1],
						tok: InlineEntityToken{
							Kind:        InlineEntityMention,
							Text:        "@" + name,
							MentionName: name,
						},
					})
				}
			}
		}

		// 3. Note wikilink `[[note:id|Label]]`
		if loc := reNote.FindStringSubmatchIndex(rem); loc != nil {
			idRaw := rem[loc[2]:loc[3]]
			aliasRaw := ""
			if loc[4] >= 0 && loc[5] >= 0 {
				aliasRaw = rem[loc[4]:loc[5]]
			}
			if noteID, noteLabel, ok := ParseNoteAttrs(idRaw, aliasRaw); ok {
				pick(candidate{
					start: pos + loc[0],
					end:   pos + loc[1],
					tok: InlineEntityToken{
						Kind:      InlineEntityNote,
						Text:      rem[loc[0]:loc[1]],
						NoteID:    noteID,
						NoteLabel: noteLabel,
					},
				})
			}
		}

		// 4. Bare `file://...` URL
		if loc := reFileURL.FindStringIndex(rem); loc != nil {
			rawMatch := rem[loc[0]:loc[1]]
			cleanURL, _ := SplitTrailingURLPunct(rawMatch)
			if parsed, ok := ParseFileURL(cleanURL); ok {
				p := parsed
				pick(candidate{
					start: pos + loc[0],
					end:   pos + loc[0] + len(cleanURL),
					tok: InlineEntityToken{
						Kind:    InlineEntityFileLink,
						Text:    cleanURL,
						FileURL: &p,
					},
				})
			}
		}

		// 5. Bare absolute/home local image path (`/tmp/shot.png`, `/Users/.../img.png`, `~/...`)
		if loc := reLocalImagePath.FindStringSubmatchIndex(rem); loc != nil {
			pathStart := loc[4]
			pathEnd := loc[5]
			rawPath := rem[pathStart:pathEnd]
			cleanPath, _ := SplitTrailingURLPunct(rawPath)
			if parsed, ok := ParseMarkdownLocalFileURL(cleanPath); ok && parsed.Kind == FilePreviewImage {
				p := parsed
				pick(candidate{
					start: pos + pathStart,
					end:   pos + pathStart + len(cleanPath),
					tok: InlineEntityToken{
						Kind:    InlineEntityFileLink,
						Text:    cleanPath,
						FileURL: &p,
					},
				})
			}
		}

		if best == nil {
			out = append(out, InlineEntityToken{Kind: InlineEntityText, Text: rem})
			break
		}

		if best.start > pos {
			out = append(out, InlineEntityToken{Kind: InlineEntityText, Text: text[pos:best.start]})
		}
		out = append(out, best.tok)
		pos = best.end
	}

	return out
}

func isEntityBoundaryBefore(prefix string) bool {
	if prefix == "" {
		return true
	}
	r := []rune(prefix)
	last := r[len(r)-1]
	switch last {
	case ' ', '\t', '\n', '\r', '(', '（', '，', '。', ',':
		return true
	default:
		return false
	}
}

// ShortTitleChars is the maximum number of runes shown in an issue chip before trailing off with an ellipsis.
const ShortTitleChars = 18

// IssueStatusTone maps an issue lifecycle status string onto a semantic palette tone.
type IssueStatusTone string

const (
	IssueStatusToneFaint IssueStatusTone = "faint"
	IssueStatusToneMuted IssueStatusTone = "muted"
	IssueStatusToneWater IssueStatusTone = "water"
	IssueStatusToneWheat IssueStatusTone = "wheat"
	IssueStatusToneLeaf  IssueStatusTone = "leaf"
)

// IssueEntry is a primitive, protocol-agnostic summary of one issue for IssueDirectory.
type IssueEntry struct {
	Number int64
	Title  string
	Status string
}

// IssueChip holds the compact metadata rendered for an inline `#N` issue reference.
type IssueChip struct {
	Status string
	Title  string
}

// ShortTitle trims and truncates the title to ShortTitleChars runes, appending "…" when truncated.
func (c IssueChip) ShortTitle() string {
	trimmed := strings.TrimSpace(c.Title)
	runes := []rune(trimmed)
	if len(runes) <= ShortTitleChars {
		return trimmed
	}
	cut := strings.TrimRight(string(runes[:ShortTitleChars]), " \t\n\r")
	return cut + "…"
}

// Tone returns the semantic IssueStatusTone for this chip's status.
func (c IssueChip) Tone() IssueStatusTone {
	return IssueStatusToneOf(c.Status)
}

// IssueStatusToneOf returns the semantic tone for any issue status string.
func IssueStatusToneOf[S ~string](status S) IssueStatusTone {
	switch string(status) {
	case "todo":
		return IssueStatusToneMuted
	case "in_progress":
		return IssueStatusToneWater
	case "in_review":
		return IssueStatusToneWheat
	case "done":
		return IssueStatusToneLeaf
	default:
		return IssueStatusToneFaint
	}
}

// IssueStatusColor maps an IssueStatusTone to a palette color.
func IssueStatusColor(tone IssueStatusTone, p design.Palette) style.Color {
	switch tone {
	case IssueStatusToneMuted:
		return p.Muted
	case IssueStatusToneWater:
		return p.Water
	case IssueStatusToneWheat:
		return p.Wheat
	case IssueStatusToneLeaf:
		return p.Leaf
	default:
		return p.Faint
	}
}

// IssueDirectory stores a concurrency-safe lookup table from issue number to IssueChip
// with a monotonically increasing revision counter that only bumps when entries change.
type IssueDirectory struct {
	mu       sync.RWMutex
	entries  map[uint32]IssueChip
	revision atomic.Uint32
}

// NewIssueDirectory constructs an empty IssueDirectory.
func NewIssueDirectory() *IssueDirectory {
	return &IssueDirectory{
		entries: make(map[uint32]IssueChip),
	}
}

// Set replaces the directory contents from entries and returns the current revision
// (unchanged when the chip map is identical).
func (d *IssueDirectory) Set(entries []IssueEntry) uint32 {
	next := make(map[uint32]IssueChip, len(entries))
	for _, iss := range entries {
		if iss.Number < 0 || iss.Number > int64(^uint32(0)) {
			continue
		}
		next[uint32(iss.Number)] = IssueChip{
			Status: iss.Status,
			Title:  iss.Title,
		}
	}
	d.mu.Lock()
	if maps.Equal(d.entries, next) {
		d.mu.Unlock()
		return d.revision.Load()
	}
	d.entries = next
	rev := d.revision.Add(1)
	d.mu.Unlock()
	return rev
}

// Revision returns the current directory revision counter.
func (d *IssueDirectory) Revision() uint32 {
	return d.revision.Load()
}

// Chip looks up the IssueChip for issue number.
func (d *IssueDirectory) Chip(number uint32) (IssueChip, bool) {
	d.mu.RLock()
	chip, ok := d.entries[number]
	d.mu.RUnlock()
	return chip, ok
}

var defaultIssueDirectory = NewIssueDirectory()

// SetIssueDirectory replaces the global issue chip directory and returns its revision.
func SetIssueDirectory(entries []IssueEntry) uint32 {
	return defaultIssueDirectory.Set(entries)
}

// IssueDirectoryRevision returns the global issue directory revision.
func IssueDirectoryRevision() uint32 {
	return defaultIssueDirectory.Revision()
}

// LookupIssueChip looks up an issue chip in the global directory.
func LookupIssueChip(number uint32) (IssueChip, bool) {
	return defaultIssueDirectory.Chip(number)
}

// IssueStatusLabel returns the localized display label for an issue status string.
func IssueStatusLabel(st string) string {
	switch st {
	case "backlog":
		return locales.SharedStatusBacklog()
	case "todo":
		return locales.SharedStatusTodo()
	case "in_progress":
		return locales.SharedStatusInProgress()
	case "in_review":
		return locales.SharedStatusInReview()
	case "done":
		return locales.SharedStatusDone()
	case "canceled":
		return locales.SharedStatusCanceled()
	default:
		return st
	}
}

// IssueStatusTagTone maps an issue status string to a design.TagTone badge color.
func IssueStatusTagTone(st string) design.TagTone {
	switch st {
	case "done":
		return design.TagToneOk
	case "canceled":
		return design.TagToneBad
	case "in_review":
		return design.TagToneWait
	case "in_progress", "todo":
		return design.TagToneInfo
	default:
		return design.TagToneNeutral
	}
}

// RenderIssueChip renders a clickable `#N` issue chip with status dot, number, and short title
// (or compact `#N` on repeated occurrences) and a full-title + status tooltip.
func RenderIssueChip(
	p design.Palette,
	number uint32,
	compact bool,
	dir *IssueDirectory,
	onPress func(uint32),
) myui.Element {
	if dir == nil {
		dir = defaultIssueDirectory
	}

	chip, found := dir.Chip(number)
	labelText := fmt.Sprintf("#%d", number)
	tooltipText := labelText
	dotColor := p.Faint
	showDot := false

	if found {
		dotColor = IssueStatusColor(chip.Tone(), p)
		statusLabel := IssueStatusLabel(chip.Status)
		if !compact {
			showDot = true
			if short := chip.ShortTitle(); short != "" {
				labelText = fmt.Sprintf("#%d %s", number, short)
			}
		}
		if title := strings.TrimSpace(chip.Title); title != "" {
			tooltipText = fmt.Sprintf("#%d %s · %s", number, title, statusLabel)
		} else {
			tooltipText = fmt.Sprintf("#%d · %s", number, statusLabel)
		}
	}

	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(5),
		style.PaddingY(1),
		style.MarginX(2),
		style.Radius(design.DefaultRadii.SM),
		style.Background(p.Side),
		style.BorderWidth(1),
		style.BorderColor(p.Line),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(labelText).Tooltip(tooltipText)

	if onPress != nil {
		num := number
		el = el.OnClick(func() {
			onPress(num)
		})
	}

	return el.Children(func() {
		if showDot {
			design.StatusDot(6, dotColor)
		}
		myui.Text(labelText).Style(
			design.FontSans(),
			style.FontSize(design.DefaultTypography.SizeXS.Size),
			style.LineHeight(1.25),
			style.FontWeight(design.FontWeightRegular),
			style.TextColor(p.Ink),
			style.NoWrap(true),
		)
	})
}
