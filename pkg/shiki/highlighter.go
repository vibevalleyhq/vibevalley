package shiki

import (
	"slices"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"

	"vibevalley.dev/vibevalley/pkg/cache"
)

const (
	defaultCacheMaxEntries = 128
	defaultCacheMaxBytes   = 2 * 1024 * 1024 // 2 MiB matching v/component/src/highlight.rs
)

type highlightCacheKey struct {
	themeName string
	language  string
	digest    cache.DigestKey
}

// Option configures a Highlighter.
type Option func(*highlighterConfig)

type highlighterConfig struct {
	cacheMaxEntries int
	cacheMaxBytes   int
}

// WithCacheBudget overrides the LRU cache entry count and heap-byte budget.
func WithCacheBudget(maxEntries, maxBytes int) Option {
	return func(c *highlighterConfig) {
		if maxEntries > 0 {
			c.cacheMaxEntries = maxEntries
		}
		if maxBytes > 0 {
			c.cacheMaxBytes = maxBytes
		}
	}
}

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

var (
	defaultHighlighterOnce sync.Once
	defaultHighlighterInst *Highlighter
)

// DefaultHighlighter returns the process-wide shared Highlighter preloaded with
// VibeValley's warm light and warm dark themes.
func DefaultHighlighter() *Highlighter {
	defaultHighlighterOnce.Do(func() {
		defaultHighlighterInst = NewHighlighter()
	})
	return defaultHighlighterInst
}

// NewHighlighter constructs an isolated Highlighter preloaded with VibeValley's
// warm light and warm dark themes and default language aliases.
func NewHighlighter(opts ...Option) *Highlighter {
	cfg := highlighterConfig{
		cacheMaxEntries: defaultCacheMaxEntries,
		cacheMaxBytes:   defaultCacheMaxBytes,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}
	h := &Highlighter{
		themes: map[string]*Theme{
			ThemeWarmLight: builtinWarmLight,
			ThemeWarmDark:  builtinWarmDark,
		},
		themeOrder:  []string{ThemeWarmLight, ThemeWarmDark},
		aliases:     defaultLangAliases(),
		customLexer: make(map[string]chroma.Lexer),
		cache:       cache.NewSyncByteWeightedLRU[highlightCacheKey, *HighlightedCode](cfg.cacheMaxEntries, cfg.cacheMaxBytes),
	}
	return h
}

// RegisterAlias maps alias -> target (case-insensitive) and clears the highlight cache.
func (h *Highlighter) RegisterAlias(alias, target string) {
	a := strings.ToLower(strings.TrimSpace(alias))
	t := strings.ToLower(strings.TrimSpace(target))
	if a == "" || t == "" {
		return
	}
	h.mu.Lock()
	h.aliases[a] = t
	h.mu.Unlock()
	h.cache.Clear()
}

// RegisterLexer registers a custom chroma.Lexer under canonical name and optional aliases.
func (h *Highlighter) RegisterLexer(canonical string, lexer chroma.Lexer, aliases ...string) {
	name := strings.ToLower(strings.TrimSpace(canonical))
	if name == "" || lexer == nil {
		return
	}
	h.mu.Lock()
	h.customLexer[name] = lexer
	for _, alias := range aliases {
		a := strings.ToLower(strings.TrimSpace(alias))
		if a != "" {
			h.aliases[a] = name
		}
	}
	h.mu.Unlock()
	h.cache.Clear()
}

// RegisterTheme registers or replaces a custom Theme and clears the highlight cache.
func (h *Highlighter) RegisterTheme(theme *Theme) error {
	if theme == nil || strings.TrimSpace(theme.Name) == "" || theme.style == nil {
		return &Error{Kind: ErrKindInvalidTheme, Detail: "nil theme or empty name"}
	}
	key := strings.ToLower(strings.TrimSpace(theme.Name))
	h.mu.Lock()
	if _, exists := h.themes[key]; !exists {
		h.themeOrder = append(h.themeOrder, theme.Name)
	}
	h.themes[key] = theme
	h.mu.Unlock()
	h.cache.Clear()
	return nil
}

// RegisterThemePalette compiles and registers a ThemePalette.
func (h *Highlighter) RegisterThemePalette(palette ThemePalette) (*Theme, error) {
	theme, err := NewThemeFromPalette(palette)
	if err != nil {
		return nil, err
	}
	if err := h.RegisterTheme(theme); err != nil {
		return nil, err
	}
	return theme, nil
}

// Theme looks up a registered or built-in theme by name.
func (h *Highlighter) Theme(name string) (*Theme, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	h.mu.RLock()
	t, ok := h.themes[key]
	h.mu.RUnlock()
	if ok {
		return t, true
	}
	return ResolveBuiltinTheme(name)
}

// LoadedThemes returns the names of explicitly registered themes in insertion order.
func (h *Highlighter) LoadedThemes() []string {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]string, len(h.themeOrder))
	copy(out, h.themeOrder)
	return out
}

// ResolveLanguage resolves a language name or alias to its canonical name and reports whether
// a syntax lexer is available for it.
func (h *Highlighter) ResolveLanguage(lang string) (canonical string, found bool) {
	resolved := h.resolveAlias(lang)
	if IsPlainLang(resolved) {
		return "plaintext", false
	}
	lexer := h.lookupLexer(resolved)
	if lexer == nil {
		return resolved, false
	}
	if cfg := lexer.Config(); cfg != nil && cfg.Name != "" {
		return strings.ToLower(cfg.Name), true
	}
	return resolved, true
}

func (h *Highlighter) resolveAlias(lang string) string {
	current := strings.ToLower(strings.TrimSpace(lang))
	if current == "" {
		return ""
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	seen := make(map[string]struct{}, 4)
	for {
		next, ok := h.aliases[current]
		if !ok {
			return current
		}
		if _, dup := seen[current]; dup {
			return current
		}
		seen[current] = struct{}{}
		current = next
	}
}

func (h *Highlighter) lookupLexer(resolved string) chroma.Lexer {
	h.mu.RLock()
	custom := h.customLexer
	h.mu.RUnlock()
	return resolveChromaLexer(resolved, custom)
}

// ClearCache evicts all cached highlight results.
func (h *Highlighter) ClearCache() {
	h.cache.Clear()
}

// CacheStats returns bounded LRU cache statistics.
func (h *Highlighter) CacheStats() cache.ByteCacheStats {
	return h.cache.ByteStats()
}

// Highlight tokenizes and styles code in language using themeName (LRU-cached).
//
// Unknown or plain languages never error or panic: they gracefully fall back to plain-text
// lines with Highlighted == false. Returns *Error (ErrMissingTheme) only if themeName is
// neither registered nor a known built-in theme.
func (h *Highlighter) Highlight(code, language, themeName string) (*HighlightedCode, error) {
	theme, ok := h.Theme(themeName)
	if !ok {
		return nil, &Error{Kind: ErrKindMissingTheme, Detail: themeName}
	}
	resolvedLang := h.resolveAlias(language)
	cacheKey := highlightCacheKey{
		themeName: theme.Name,
		language:  resolvedLang,
		digest:    cache.MakeDigestKey(code),
	}
	if hit, found := h.cache.Get(cacheKey); found {
		return hit, nil
	}
	result := h.highlightUncached(code, resolvedLang, theme)
	h.cache.Insert(cacheKey, result, highlightedCodeBytes(result))
	return result, nil
}

// HighlightLines is a convenience helper returning just the highlighted lines.
func (h *Highlighter) HighlightLines(code, language, themeName string) ([]HighlightedLine, error) {
	res, err := h.Highlight(code, language, themeName)
	if err != nil {
		return nil, err
	}
	return res.Lines, nil
}

// HighlightMode highlights code using VibeValley's built-in warm dark (dark=true) or
// warm light (dark=false) theme. Never returns an error and never panics.
func (h *Highlighter) HighlightMode(code, language string, dark bool) *HighlightedCode {
	themeName := ThemeWarmLight
	if dark {
		themeName = ThemeWarmDark
	}
	res, err := h.Highlight(code, language, themeName)
	if err != nil {
		return plainHighlightedCode(code, language, ThemeForMode(dark))
	}
	return res
}

// Highlight is a package-level convenience using DefaultHighlighter().
func Highlight(code, language, themeName string) (*HighlightedCode, error) {
	return DefaultHighlighter().Highlight(code, language, themeName)
}

// HighlightMode is a package-level convenience using DefaultHighlighter().
func HighlightMode(code, language string, dark bool) *HighlightedCode {
	return DefaultHighlighter().HighlightMode(code, language, dark)
}

func (h *Highlighter) highlightUncached(code, resolvedLang string, theme *Theme) *HighlightedCode {
	lexer := h.lookupLexer(resolvedLang)
	if lexer == nil {
		return plainHighlightedCode(code, resolvedLang, theme)
	}
	lines, ok := tokenizeToLines(code, lexer, theme)
	if !ok {
		return plainHighlightedCode(code, resolvedLang, theme)
	}
	canonical := resolvedLang
	if cfg := lexer.Config(); cfg != nil && cfg.Name != "" {
		canonical = strings.ToLower(cfg.Name)
	}
	return &HighlightedCode{
		Lines:       lines,
		ThemeName:   theme.Name,
		Language:    canonical,
		Foreground:  theme.Foreground,
		Background:  theme.Background,
		Highlighted: true,
	}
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

// NewStreamHighlighter creates an incremental StreamHighlighter bound to h.
// If themeName is unknown, it gracefully falls back to WarmLightTheme().
func (h *Highlighter) NewStreamHighlighter(language, themeName string) *StreamHighlighter {
	s := &StreamHighlighter{highlighter: h}
	s.initState(language, themeName)
	return s
}

// NewStreamHighlighterForMode creates an incremental StreamHighlighter using DefaultHighlighter()
// and VibeValley's warm dark (dark=true) or warm light (dark=false) theme.
func NewStreamHighlighterForMode(language string, dark bool) *StreamHighlighter {
	themeName := ThemeWarmLight
	if dark {
		themeName = ThemeWarmDark
	}
	return DefaultHighlighter().NewStreamHighlighter(language, themeName)
}

func (s *StreamHighlighter) initState(language, themeName string) {
	s.language = strings.TrimSpace(language)
	s.resolved = s.highlighter.resolveAlias(s.language)
	s.themeName = strings.TrimSpace(themeName)
	theme, ok := s.highlighter.Theme(s.themeName)
	if !ok {
		theme = builtinWarmLight
	}
	s.theme = theme
	s.lexer = s.highlighter.lookupLexer(s.resolved)
	if s.lexer != nil {
		if cfg := s.lexer.Config(); cfg != nil && cfg.Name != "" {
			s.canonical = strings.ToLower(cfg.Name)
		} else {
			s.canonical = s.resolved
		}
	} else if s.resolved != "" {
		s.canonical = s.resolved
	} else {
		s.canonical = "plaintext"
	}
	s.Reset()
}

// Reset clears cached line state without changing language or theme.
func (s *StreamHighlighter) Reset() {
	s.committedTexts = nil
	s.committedLines = nil
	s.committedGround = nil
	s.hasTrailingCache = false
	s.trailingText = ""
	s.trailingLine = HighlightedLine{}
}

// Reconfigure updates language or theme, resetting cached lines only when they actually change.
func (s *StreamHighlighter) Reconfigure(language, themeName string) {
	normLang := strings.TrimSpace(language)
	normTheme := strings.TrimSpace(themeName)
	if s.language == normLang && s.themeName == normTheme {
		return
	}
	s.initState(normLang, normTheme)
}

// TotalLinesTokenized returns the cumulative number of lines tokenized across all streaming updates.
func (s *StreamHighlighter) TotalLinesTokenized() int {
	return s.totalLinesTokenized
}

// Update incrementally highlights code, tokenizing only newly appended or changed lines.
func (s *StreamHighlighter) Update(code string) *HighlightedCode {
	return s.UpdateWithTailMode(code, true)
}

// UpdateWithTailMode incrementally highlights code while controlling whether an unfinished
// trailing line (not yet terminated by '\n') is tokenized on this tick.
func (s *StreamHighlighter) UpdateWithTailMode(code string, highlightPartialTail bool) *HighlightedCode {
	norm := code
	if strings.IndexByte(code, '\r') >= 0 {
		norm = strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n")
	}

	rawLines := SplitLines(norm)
	// Lines 0..committedCount-1 are '\n'-terminated; the final entry is the trailing partial line
	// (which is empty when norm == "" or norm ends with '\n').
	committedCount := max(0, len(rawLines)-1)
	trailing := rawLines[len(rawLines)-1].Text

	// Find longest unchanged prefix among committed lines.
	common := 0
	maxCommon := min(len(s.committedTexts), committedCount)
	for common < maxCommon && s.committedTexts[common] == rawLines[common].Text {
		common++
	}

	// Roll back to the latest ground-state checkpoint at or before common so multiline constructs
	// (block comments, docstrings, raw strings) are always re-tokenized from their opening line.
	checkpoint := common
	for checkpoint > 0 && !s.committedGround[checkpoint-1] {
		checkpoint--
	}

	// If committed lines changed past checkpoint, tokenize only [checkpoint : committedCount].
	if checkpoint < len(s.committedTexts) || committedCount > len(s.committedTexts) {
		s.committedTexts = s.committedTexts[:checkpoint]
		s.committedLines = s.committedLines[:checkpoint]
		s.committedGround = s.committedGround[:checkpoint]
		s.hasTrailingCache = false

		if committedCount > checkpoint {
			chunkTexts := make([]string, committedCount-checkpoint)
			for i := checkpoint; i < committedCount; i++ {
				chunkTexts[i-checkpoint] = rawLines[i].Text
			}
			chunkSrc := strings.Join(chunkTexts, "\n") + "\n"
			hlLines, ground := s.tokenizeSlice(chunkSrc, len(chunkTexts))
			s.committedTexts = append(s.committedTexts, chunkTexts...)
			s.committedLines = append(s.committedLines, hlLines...)
			s.committedGround = append(s.committedGround, ground...)
		}
	}

	// Assemble output lines: committed lines + optional trailing partial line.
	needsEmptyTail := trailing == "" && (len(s.committedLines) == 0 || strings.HasSuffix(norm, "\n"))
	extra := 0
	if trailing != "" || needsEmptyTail {
		extra = 1
	}
	outLines := make([]HighlightedLine, 0, len(s.committedLines)+extra)
	outLines = append(outLines, s.committedLines...)

	if trailing != "" {
		if highlightPartialTail {
			// Check whether the last committed line is in ground state; if not, include open context
			// from the last ground-state checkpoint so an unfinished block comment tail highlights accurately.
			tailStart := len(s.committedLines)
			for tailStart > 0 && !s.committedGround[tailStart-1] {
				tailStart--
			}
			if tailStart == len(s.committedLines) {
				if s.hasTrailingCache && s.trailingText == trailing {
					outLines = append(outLines, s.trailingLine)
				} else {
					hl, _ := s.tokenizeSlice(trailing, 1)
					s.trailingText = trailing
					s.trailingLine = hl[0]
					s.hasTrailingCache = true
					outLines = append(outLines, hl[0])
				}
			} else {
				// Multiline context open: tokenize from tailStart..end + trailing.
				ctxLines := make([]string, 0, len(s.committedTexts)-tailStart+1)
				ctxLines = append(ctxLines, s.committedTexts[tailStart:]...)
				ctxLines = append(ctxLines, trailing)
				hl, _ := s.tokenizeSlice(strings.Join(ctxLines, "\n"), len(ctxLines))
				outLines = append(outLines[:tailStart], hl...)
			}
		} else {
			outLines = append(outLines, plainSingleLine(trailing, s.theme))
		}
	} else if needsEmptyTail {
		outLines = append(outLines, HighlightedLine{Text: ""})
	}

	return &HighlightedCode{
		Lines:       outLines,
		ThemeName:   s.theme.Name,
		Language:    s.canonical,
		Foreground:  s.theme.Foreground,
		Background:  s.theme.Background,
		Highlighted: s.lexer != nil,
	}
}

// Finish finalizes streaming highlighting and promotes the completed HighlightedCode
// directly into the parent Highlighter's LRU cache with zero duplicate tokenization.
func (s *StreamHighlighter) Finish(code string) *HighlightedCode {
	res := s.Update(code)
	cacheKey := highlightCacheKey{
		themeName: s.theme.Name,
		language:  s.resolved,
		digest:    cache.MakeDigestKey(code),
	}
	s.highlighter.cache.Insert(cacheKey, res, highlightedCodeBytes(res))
	return res
}

func (s *StreamHighlighter) tokenizeSlice(chunk string, expectedLines int) ([]HighlightedLine, []bool) {
	if s.lexer == nil {
		raw := SplitLines(strings.TrimSuffix(chunk, "\n"))
		lines := plainLinesWithGround(raw, s.theme)
		if len(lines) > expectedLines {
			lines = lines[:expectedLines]
		}
		return lines, makeTrueSlice(len(lines))
	}
	s.totalLinesTokenized += expectedLines
	lines, ground, ok := tokenizeToLinesWithState(chunk, s.lexer, s.theme)
	if !ok {
		raw := SplitLines(strings.TrimSuffix(chunk, "\n"))
		lines = plainLinesWithGround(raw, s.theme)
		ground = makeTrueSlice(len(lines))
	}
	if len(lines) > expectedLines {
		lines = lines[:expectedLines]
		ground = ground[:expectedLines]
	}
	// Clone slices to prevent aliasing.
	outLines := slices.Clone(lines)
	outGround := slices.Clone(ground)
	return outLines, outGround
}
