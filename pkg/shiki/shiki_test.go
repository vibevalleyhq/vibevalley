package shiki

import (
	"errors"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestWarmLightAndDarkThemesMatchVibeValleyTokens(t *testing.T) {
	light := warmLightTheme()
	dark := warmDarkTheme()

	if light.Name != ThemeWarmLight || light.Mode != ModeLight {
		t.Fatalf("unexpected light theme meta: %+v", light)
	}
	if light.Foreground.Hex() != "#1C1917" || light.Background.Hex() != "#F3F1EE" {
		t.Fatalf("light theme fg/bg mismatch: fg=%s bg=%s", light.Foreground.Hex(), light.Background.Hex())
	}

	if dark.Name != themeWarmDark || dark.Mode != ModeDark {
		t.Fatalf("unexpected dark theme meta: %+v", dark)
	}
	if dark.Foreground.Hex() != "#ECEBE8" || dark.Background.Hex() != "#1D1C1A" {
		t.Fatalf("dark theme fg/bg mismatch: fg=%s bg=%s", dark.Foreground.Hex(), dark.Background.Hex())
	}

	h := NewHighlighter()
	code := "// greeting\nfunc main() { return \"hi\" }\n"
	lightRes := h.HighlightMode(code, "go", false)
	darkRes := h.HighlightMode(code, "go", true)

	if !lightRes.Highlighted || !darkRes.Highlighted {
		t.Fatalf("expected Go code to be highlighted")
	}

	// Line 0 is a comment -> italic with VibeValley comment color.
	if len(lightRes.Lines) < 2 || len(lightRes.Lines[0].Tokens) == 0 {
		t.Fatalf("expected comment tokens on line 0")
	}
	commentTokLight := lightRes.Lines[0].Tokens[0]
	if commentTokLight.TokenType != TokenComment || !commentTokLight.FontStyle.IsItalic() || commentTokLight.Color.Hex() != "#716A64" {
		t.Fatalf("unexpected light comment token: %+v", commentTokLight)
	}
	commentTokDark := darkRes.Lines[0].Tokens[0]
	if commentTokDark.TokenType != TokenComment || !commentTokDark.FontStyle.IsItalic() || commentTokDark.Color.Hex() != "#8B867F" {
		t.Fatalf("unexpected dark comment token: %+v", commentTokDark)
	}

	// Line 1 starts with keyword "func" -> VibeValley keyword color.
	kwLight := lightRes.Lines[1].Tokens[0]
	if kwLight.Text != "func" || kwLight.TokenType != TokenKeyword || kwLight.Color.Hex() != "#A83A2C" {
		t.Fatalf("unexpected light keyword token: %+v", kwLight)
	}
	kwDark := darkRes.Lines[1].Tokens[0]
	if kwDark.Text != "func" || kwDark.TokenType != TokenKeyword || kwDark.Color.Hex() != "#E47D6D" {
		t.Fatalf("unexpected dark keyword token: %+v", kwDark)
	}
}

func TestLanguageAliasResolutionAndAllCoreLanguages(t *testing.T) {
	h := NewHighlighter()

	samples := []struct {
		alias string
		code  string
	}{
		{"rs", "pub fn add(a: i32, b: i32) -> i32 { a + b }"},
		{"ts", "export const greet = (name: string): string => `hi ${name}`;"},
		{"tsx", "export const App = () => <div className=\"box\">Hello</div>;"},
		{"js", "function sum(a, b) { return a + b; }"},
		{"jsx", "const el = <Button label=\"ok\" />;"},
		{"sh", "if [ -f foo ]; then echo \"ok\"; fi"},
		{"zsh", "export PATH=\"$HOME/bin:$PATH\""},
		{"md", "# Heading\n\n**bold** and `code`"},
		{"yml", "name: vibevalley\nversion: 2\nenabled: true"},
		{"jsonc", "// comment\n{\"key\": 42, \"ok\": true}"},
		{"go", "package main\nfunc main() {}"},
		{"sql", "SELECT id, title FROM issue WHERE status = 'open';"},
		{"diff", "@@ -1,2 +1,2 @@\n-old\n+new"},
		{"toml", "[package]\nname = \"vibevalley\"\nedition = 2024"},
		{"py", "def fib(n):\n    return n if n < 2 else fib(n-1)"},
		{"cpp", "int main() { return 0; }"},
		{"mmd", "flowchart LR\n  A --> B %% edge"},
	}

	for _, s := range samples {
		t.Run(s.alias, func(t *testing.T) {
			canonical, found := h.ResolveLanguage(s.alias)
			if !found || canonical == "" {
				t.Fatalf("ResolveLanguage(%q) = (%q, %v), want found", s.alias, canonical, found)
			}
			res, err := h.Highlight(s.code, s.alias, themeWarmDark)
			if err != nil {
				t.Fatalf("Highlight(%q): %v", s.alias, err)
			}
			if !res.Highlighted {
				t.Fatalf("expected %q to be highlighted", s.alias)
			}
			for li, line := range res.Lines {
				for _, tok := range line.Tokens {
					if tok.Start < 0 || tok.End > len(line.Text) || tok.Start >= tok.End {
						t.Fatalf("%s line %d invalid token bounds: %+v for %q", s.alias, li, tok, line.Text)
					}
					if line.Text[tok.Start:tok.End] != tok.Text {
						t.Fatalf("%s line %d token text mismatch: slice=%q tok=%q", s.alias, li, line.Text[tok.Start:tok.End], tok.Text)
					}
				}
			}
		})
	}
}

func TestUnknownLanguageGracefulFallbackAndNamedThemes(t *testing.T) {
	h := NewHighlighter()

	// Unknown language must never panic or error; returns plain text with Highlighted=false.
	res, err := h.Highlight("hello 世界 🚀\nline 2", "totally-unknown-lang-xyz", ThemeWarmLight)
	if err != nil {
		t.Fatalf("unexpected error for unknown lang: %v", err)
	}
	if res.Highlighted {
		t.Fatalf("unknown lang should not set Highlighted=true")
	}
	if len(res.Lines) != 2 || res.Lines[0].Text != "hello 世界 🚀" || res.Lines[1].Text != "line 2" {
		t.Fatalf("unexpected fallback lines: %+v", res.Lines)
	}
	if len(res.Lines[0].Tokens) != 1 || res.Lines[0].Tokens[0].Text != "hello 世界 🚀" {
		t.Fatalf("unexpected fallback token: %+v", res.Lines[0].Tokens)
	}

	// Built-in Chroma named theme works.
	monokaiRes, err := h.Highlight("let x = 42;", "rs", "monokai")
	if err != nil {
		t.Fatalf("monokai theme failed: %v", err)
	}
	if !monokaiRes.Highlighted || monokaiRes.ThemeName != "monokai" {
		t.Fatalf("unexpected monokai result: %+v", monokaiRes)
	}

	// Custom palette theme registration works.
	customPalette := warmDarkPalette()
	customPalette.Name = "vv-custom-forest"
	customPalette.Keyword = "#ff00aa"
	if _, err := h.RegisterThemePalette(customPalette); err != nil {
		t.Fatalf("RegisterThemePalette: %v", err)
	}
	customRes, err := h.Highlight("return 1", "go", "vv-custom-forest")
	if err != nil {
		t.Fatalf("custom theme highlight: %v", err)
	}
	if customRes.Lines[0].Tokens[0].Color.Hex() != "#FF00AA" {
		t.Fatalf("expected custom keyword color #FF00AA, got %s", customRes.Lines[0].Tokens[0].Color.Hex())
	}

	// Missing theme returns typed ErrMissingTheme.
	_, err = h.Highlight("x", "go", "nonexistent-theme-999")
	if !errors.Is(err, errMissingTheme) {
		t.Fatalf("expected ErrMissingTheme, got %v", err)
	}
	var shikiErr *intError
	if !errors.As(err, &shikiErr) || shikiErr.Kind != errKindMissingTheme {
		t.Fatalf("expected *Error with ErrKindMissingTheme, got %T %+v", err, err)
	}

	// Invalid hex color in custom palette returns ErrInvalidColor.
	badPalette := warmLightPalette()
	badPalette.Name = "bad"
	badPalette.EditorFg = "not-a-color"
	if _, err := h.RegisterThemePalette(badPalette); !errors.Is(err, errInvalidColor) {
		t.Fatalf("expected ErrInvalidColor, got %v", err)
	}
}

func TestStreamHighlighterIncrementalCachingAndMultilineAccuracy(t *testing.T) {
	h := NewHighlighter()
	sh := h.NewStreamHighlighter("go", themeWarmDark)

	// Stream 20 single-line statements incrementally one line at a time.
	var sb strings.Builder
	for i := range 20 {
		sb.WriteString("var x = ")
		sb.WriteString(strings.Repeat("1", i%3+1))
		sb.WriteString("\n")
		res := sh.Update(sb.String())
		if !res.Highlighted {
			t.Fatalf("expected highlighted output at step %d", i)
		}
	}
	// Each completed line should have been tokenized once -> O(N), NOT O(N^2) (which would be 210).
	if got := sh.TotalLinesTokenized(); got != 20 {
		t.Fatalf("expected O(N) 20 lines tokenized, got %d", got)
	}

	// Partial tail skipping mode.
	before := sh.TotalLinesTokenized()
	_ = sh.UpdateWithTailMode(sb.String()+"func partial(", false)
	if sh.TotalLinesTokenized() != before {
		t.Fatalf("highlightPartialTail=false should not tokenize partial line")
	}

	// Partial tail caching when unchanged.
	_ = sh.UpdateWithTailMode(sb.String()+"func partial(", true)
	afterFirstTail := sh.TotalLinesTokenized()
	_ = sh.UpdateWithTailMode(sb.String()+"func partial(", true)
	if sh.TotalLinesTokenized() != afterFirstTail {
		t.Fatalf("unchanged partial tail should hit cache")
	}

	// Finish promotes into Highlighter LRU cache.
	finalCode := sb.String() + "func done() {}\n"
	sh.Finish(finalCode)
	statsBefore := h.CacheStats()
	cachedRes, err := h.Highlight(finalCode, "go", themeWarmDark)
	if err != nil || !cachedRes.Highlighted {
		t.Fatalf("Highlight after Finish failed: %v", err)
	}
	if h.CacheStats().Hits != statsBefore.Hits+1 {
		t.Fatalf("expected Finish to promote result into LRU cache (hits before=%d after=%d)", statsBefore.Hits, h.CacheStats().Hits)
	}

	// Multiline block comment streaming accuracy!
	shMulti := h.NewStreamHighlighter("rust", ThemeWarmLight)
	_ = shMulti.Update("let a = 1;\n/* open comment\n")
	res2 := shMulti.Update("let a = 1;\n/* open comment\nstill comment\n*/\nlet b = 2;\n")
	if len(res2.Lines) < 5 {
		t.Fatalf("expected >=5 lines, got %d", len(res2.Lines))
	}
	// Line 2 ("still comment") MUST be TokenComment!
	if len(res2.Lines[2].Tokens) == 0 || res2.Lines[2].Tokens[0].TokenType != TokenComment {
		t.Fatalf("multiline comment line 2 lost comment scope: %+v", res2.Lines[2].Tokens)
	}
	// Line 4 ("let b = 2;") MUST start with TokenKeyword!
	if len(res2.Lines[4].Tokens) == 0 || res2.Lines[4].Tokens[0].TokenType != TokenKeyword {
		t.Fatalf("line after closed multiline comment lost keyword scope: %+v", res2.Lines[4].Tokens)
	}
}

func TestUnicodeUTF8SafetyAndConcurrency(t *testing.T) {
	h := NewHighlighter()
	code := "// 中文注释 🚀\nconst msg = \"你好，VibeValley！\";\n"

	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for i := range 15 {
				dark := i%2 == 0
				res := h.HighlightMode(code, "ts", dark)
				for _, line := range res.Lines {
					for _, tok := range line.Tokens {
						if !utf8.ValidString(tok.Text) {
							t.Errorf("invalid UTF-8 token: %q", tok.Text)
						}
					}
				}
			}
		})
	}
	wg.Wait()
}

func TestHexColorAndFontStyleHelpers(t *testing.T) {
	if !isValidHexColor("#abc") || !isValidHexColor("#abcd") || !isValidHexColor("#1c1917") || !isValidHexColor("#1c191780") {
		t.Fatalf("valid hex colors rejected")
	}
	if isValidHexColor("1c1917") || isValidHexColor("#12345") || isValidHexColor("#zzzzzz") {
		t.Fatalf("invalid hex colors accepted")
	}
	c, ok := parseHex("#abc")
	if !ok || c.Hex() != "#AABBCC" {
		t.Fatalf("short hex expansion failed: %+v", c)
	}
	fs := FontBold | FontItalic | FontUnderline
	if !fs.IsBold() || !fs.IsItalic() || !fs.IsUnderline() || fs.IsStrikethrough() {
		t.Fatalf("unexpected font style flags: %v", fs)
	}
	if fs.String() != "italic bold underline" {
		t.Fatalf("unexpected font style string: %q", fs.String())
	}
}

func TestVitesseDarkAndMotionLanguages(t *testing.T) {
	h := DefaultHighlighter()
	cases := []struct {
		lang string
		code string
	}{
		{"rust", "const MESH: [[f32; 3]; 12] = [];"},
		{"csharp", "public class SwitchNode { public int Resolve() => 0; }"},
		{"javascript", "function update() { return this.speed > 0.1; }"},
		{"json", `{"idle": {"animation": "/animations/idle.anim"}}`},
		{"yaml", "idle:\n  animation: /animations/idle.anim\n"},
		{"gdscript", "func _initialize():\n  self.scale = 1.0\n"},
	}
	for _, tc := range cases {
		res, err := h.Highlight(tc.code, tc.lang, ThemeVitesseDark)
		if err != nil {
			t.Fatalf("Highlight(%s, vitesse-dark) failed: %v", tc.lang, err)
		}
		if res == nil || len(res.Lines) == 0 {
			t.Fatalf("Highlight(%s, vitesse-dark) returned empty result", tc.lang)
		}
		hasColored := false
		for _, ln := range res.Lines {
			for _, tok := range ln.Tokens {
				if tok.HasColor {
					hasColored = true
				}
			}
		}
		if !hasColored {
			t.Errorf("Highlight(%s, vitesse-dark) produced no colored tokens", tc.lang)
		}
	}
}
