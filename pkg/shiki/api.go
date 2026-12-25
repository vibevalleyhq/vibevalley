package shiki

import (
	"sync"

	"github.com/alecthomas/chroma/v2"
	"vibevalley.dev/vibevalley/pkg/cache"
)

// RGBA is an 8-bit sRGB color with alpha matching v/shiki::Rgba.
type RGBA struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
	A uint8 `json:"a"`
}

// FontStyle is a bitmask matching v/shiki's FontStyle (Bold / Italic / Underline / Strikethrough).
type FontStyle uint8

const (
	FontNone          FontStyle = 0
	FontItalic        FontStyle = 1 << 0
	FontBold          FontStyle = 1 << 1
	FontUnderline     FontStyle = 1 << 2
	FontStrikethrough FontStyle = 1 << 3
)

// TokenType classifies a syntax token into VibeValley's semantic token vocabulary.
type TokenType uint8

const (
	TokenPlain TokenType = iota
	TokenComment
	TokenKeyword
	TokenOperator
	TokenPunctuation
	TokenString
	TokenEscape
	TokenRegex
	TokenNumber
	TokenConstant
	TokenFunction
	TokenTypeName
	TokenTag
	TokenAttribute
	TokenVariable
	TokenLanguageVar
	TokenMarkupHeading
	TokenMarkupBold
	TokenMarkupItalic
	TokenMarkupCode
	TokenDiffInserted
	TokenDiffDeleted
	TokenDiffChanged
	TokenError
)

// Option configures a Highlighter.
type Option func(*highlighterConfig)

// Highlighter is a concurrency-safe syntax highlighting engine backed by chroma/v2
// with bounded LRU caching, custom themes, language aliases, and incremental streaming support.
type Highlighter struct {
	mu          sync.RWMutex
	themes      map[string]*Theme
	themeOrder  []string
	aliases     map[string]string
	customLexer map[string]chroma.Lexer
	cache       *cache.SyncByteWeightedLRU[highlightCacheKey, *HighlightedCode]
}

// StreamHighlighter is an incremental line-cached syntax highlighter for streaming code blocks.
//
// Completed '\n'-terminated lines are cached once and reused across updates so streaming appends
// only re-highlight newly appended lines (O(delta)), while ground-state checkpointing ensures
// multiline constructs (/* ... */, docstrings, raw strings) remain 100% syntactically accurate.
type StreamHighlighter struct {
	highlighter *Highlighter
	language    string
	resolved    string
	themeName   string
	theme       *Theme
	lexer       chroma.Lexer
	canonical   string

	// Cached committed ('\n'-terminated) lines.
	committedTexts  []string
	committedLines  []HighlightedLine
	committedGround []bool // true when committedLines[i] ended in ground state

	// Cached unfinished trailing line (without '\n').
	hasTrailingCache bool
	trailingText     string
	trailingLine     HighlightedLine

	totalLinesTokenized int
}

// Token is a single syntax-highlighted slice inside a HighlightedLine.
type Token struct {
	// Text is the token substring within the line.
	Text string `json:"text"`
	// Start and End are UTF-8 byte offsets within HighlightedLine.Text.
	Start int `json:"start"`
	End   int `json:"end"`
	// Color is the resolved foreground color (valid when HasColor is true).
	Color    RGBA `json:"color"`
	HasColor bool `json:"hasColor,omitempty"`
	// BgColor is an optional token-specific background color (valid when HasBgColor is true).
	BgColor    RGBA `json:"bgColor"`
	HasBgColor bool `json:"hasBgColor,omitempty"`
	// FontStyle holds Bold / Italic / Underline / Strikethrough flags.
	FontStyle FontStyle `json:"fontStyle,omitempty"`
	// TokenType holds the semantic token category.
	TokenType TokenType `json:"tokenType"`
}

// HighlightedLine holds one source line (without trailing line break) and its styled tokens.
type HighlightedLine struct {
	Text   string  `json:"text"`
	Tokens []Token `json:"tokens,omitempty"`
}

// HighlightedCode is the highlighted representation of a code block ready for GPU UI rendering.
type HighlightedCode struct {
	Lines       []HighlightedLine `json:"lines"`
	ThemeName   string            `json:"themeName"`
	Language    string            `json:"language"`
	Foreground  RGBA              `json:"foreground"`
	Background  RGBA              `json:"background"`
	Highlighted bool              `json:"highlighted"`
}

const (
	// ThemeWarmLight is the name of VibeValley's built-in warm light syntax theme.
	ThemeWarmLight = "vibevalley-warm-light"
	// ThemeWarmDark is the name of VibeValley's built-in warm dark syntax theme.
	themeWarmDark = "vibevalley-warm-dark"
	// ThemeVitesseDark is the built-in Vitesse Dark syntax theme used by code motion scenes.
	ThemeVitesseDark = "vitesse-dark"
)

// ThemeMode distinguishes light and dark themes.
type ThemeMode uint8

const (
	ModeLight ThemeMode = iota
	ModeDark
)

// ThemePalette defines the semantic token colors matching VibeValley's ShikiThemeColors
// in v/component/src/theme.rs.
type ThemePalette struct {
	Name           string
	DisplayName    string
	Mode           ThemeMode
	EditorFg       string
	EditorBg       string
	Comment        string
	Keyword        string
	Operator       string
	String         string
	Escape         string
	Constant       string
	Function       string
	Type           string
	Tag            string
	Attribute      string
	LanguageVar    string
	MarkupText     string
	MarkupCode     string
	MarkupInserted string
	MarkupDeleted  string
	MarkupChanged  string
	Invalid        string
}

// Theme is a compiled syntax highlighting theme backed by a chroma.Style.
type Theme struct {
	Name        string
	DisplayName string
	Mode        ThemeMode
	Foreground  RGBA
	Background  RGBA
	style       *chroma.Style
}

// DefaultHighlighter returns the process-wide shared Highlighter preloaded with
// VibeValley's warm light and warm dark themes.
func DefaultHighlighter() *Highlighter {
	return defaultHighlighterImpl()
}

// NewHighlighter constructs an isolated Highlighter preloaded with VibeValley's
// warm light and warm dark themes and default language aliases.
func NewHighlighter(opts ...Option) *Highlighter {
	return newHighlighterImpl(opts...)
}

// HighlightMode is a package-level convenience using DefaultHighlighter().
func HighlightMode(code, language string, dark bool) *HighlightedCode {
	return highlightModeImpl(code, language, dark)
}

// NewStreamHighlighterForMode creates an incremental StreamHighlighter using DefaultHighlighter()
// and VibeValley's warm dark (dark=true) or warm light (dark=false) theme.
func NewStreamHighlighterForMode(language string, dark bool) *StreamHighlighter {
	return newStreamHighlighterForModeImpl(language, dark)
}

// IsPlainLang reports whether lang selects plain unhighlighted text (matching v/shiki::is_plain_lang).
func IsPlainLang(lang string) bool {
	return isPlainLangImpl(lang)
}
