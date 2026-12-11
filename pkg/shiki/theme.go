package shiki

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/styles"
)

const (
	// ThemeWarmLight is the name of VibeValley's built-in warm light syntax theme.
	ThemeWarmLight = "vibevalley-warm-light"
	// ThemeWarmDark is the name of VibeValley's built-in warm dark syntax theme.
	ThemeWarmDark = "vibevalley-warm-dark"
	// ThemeVitesseDark is the built-in Vitesse Dark syntax theme used by code motion scenes.
	ThemeVitesseDark = "vitesse-dark"
)

// ThemeMode distinguishes light and dark themes.
type ThemeMode uint8

const (
	ModeLight ThemeMode = iota
	ModeDark
)

// String returns "light" or "dark".
func (m ThemeMode) String() string {
	if m == ModeDark {
		return "dark"
	}
	return "light"
}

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

// WarmLightPalette returns VibeValley's warm light syntax palette synchronized with v/component/src/theme.rs.
func WarmLightPalette() ThemePalette {
	return ThemePalette{
		Name:           ThemeWarmLight,
		DisplayName:    "VibeValley Warm Light",
		Mode:           ModeLight,
		EditorFg:       "#1c1917",
		EditorBg:       "#f3f1ee",
		Comment:        "#716a64",
		Keyword:        "#a83a2c",
		Operator:       "#5e5852",
		String:         "#3b6125",
		Escape:         "#94531f",
		Constant:       "#b8682a",
		Function:       "#2c6aa3",
		Type:           "#6d4c96",
		Tag:            "#4d7a2a",
		Attribute:      "#7f5b3b",
		LanguageVar:    "#94531f",
		MarkupText:     "#1c1917",
		MarkupCode:     "#4d7a2a",
		MarkupInserted: "#3b6125",
		MarkupDeleted:  "#a83a2c",
		MarkupChanged:  "#2c6aa3",
		Invalid:        "#a83a2c",
	}
}

// WarmDarkPalette returns VibeValley's warm dark syntax palette synchronized with v/component/src/theme.rs.
func WarmDarkPalette() ThemePalette {
	return ThemePalette{
		Name:           ThemeWarmDark,
		DisplayName:    "VibeValley Warm Dark",
		Mode:           ModeDark,
		EditorFg:       "#ecebe8",
		EditorBg:       "#1d1c1a",
		Comment:        "#8b867f",
		Keyword:        "#e47d6d",
		Operator:       "#a9a49e",
		String:         "#b0d488",
		Escape:         "#f3b07a",
		Constant:       "#e5a93c",
		Function:       "#6aa6dc",
		Type:           "#cbb2f0",
		Tag:            "#8dbb5c",
		Attribute:      "#d4b483",
		LanguageVar:    "#e0a062",
		MarkupText:     "#ecebe8",
		MarkupCode:     "#8dbb5c",
		MarkupInserted: "#b0d488",
		MarkupDeleted:  "#e47d6d",
		MarkupChanged:  "#6aa6dc",
		Invalid:        "#e47d6d",
	}
}

// VitesseDarkPalette returns the Vitesse Dark syntax palette.
func VitesseDarkPalette() ThemePalette {
	return ThemePalette{
		Name:           ThemeVitesseDark,
		DisplayName:    "Vitesse Dark",
		Mode:           ModeDark,
		EditorFg:       "#dbd7ca",
		EditorBg:       "#121212",
		Comment:        "#758575",
		Keyword:        "#4d9375",
		Operator:       "#cb7676",
		String:         "#c98a7d",
		Escape:         "#d4976c",
		Constant:       "#c99076",
		Function:       "#80a665",
		Type:           "#5da9a7",
		Tag:            "#4d9375",
		Attribute:      "#bd976a",
		LanguageVar:    "#cb7676",
		MarkupText:     "#dbd7ca",
		MarkupCode:     "#4d9375",
		MarkupInserted: "#80a665",
		MarkupDeleted:  "#cb7676",
		MarkupChanged:  "#6394bf",
		Invalid:        "#cb7676",
	}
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

// Style returns the underlying chroma.Style.
func (t *Theme) Style() *chroma.Style {
	return t.style
}

// ResolveTokenStyle resolves the color, optional background, and FontStyle for a chroma.TokenType.
func (t *Theme) ResolveTokenStyle(ct chroma.TokenType) (fg RGBA, hasFg bool, bg RGBA, hasBg bool, fs FontStyle) {
	if t == nil || t.style == nil {
		return RGBA{}, false, RGBA{}, false, FontNone
	}
	entry := t.style.Get(ct)
	fs = fontStyleFromChroma(entry)
	if c, ok := rgbaFromChroma(entry.Colour); ok {
		fg = c
		hasFg = true
	} else if !t.Foreground.IsZero() {
		fg = t.Foreground
		hasFg = true
	}
	if b, ok := rgbaFromChroma(entry.Background); ok && b != t.Background {
		bg = b
		hasBg = true
	}
	return fg, hasFg, bg, hasBg, fs
}

// NewThemeFromPalette compiles a ThemePalette into a Theme backed by chroma.Style.
func NewThemeFromPalette(p ThemePalette) (*Theme, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, &Error{Kind: ErrKindInvalidTheme, Detail: "theme name is required"}
	}
	fg, ok := ParseHex(p.EditorFg)
	if !ok {
		return nil, &Error{Kind: ErrKindInvalidColor, Detail: "editor_fg: " + p.EditorFg}
	}
	bg, ok := ParseHex(p.EditorBg)
	if !ok {
		return nil, &Error{Kind: ErrKindInvalidColor, Detail: "editor_bg: " + p.EditorBg}
	}

	// Fill any omitted token colors with sensible defaults from EditorFg.
	orFg := func(v string) string {
		if strings.TrimSpace(v) == "" {
			return p.EditorFg
		}
		return v
	}
	comment := orFg(p.Comment)
	keyword := orFg(p.Keyword)
	operator := orFg(p.Operator)
	str := orFg(p.String)
	escape := orFg(p.Escape)
	constant := orFg(p.Constant)
	fn := orFg(p.Function)
	ty := orFg(p.Type)
	tag := orFg(p.Tag)
	attr := orFg(p.Attribute)
	langVar := orFg(p.LanguageVar)
	markupText := orFg(p.MarkupText)
	markupCode := orFg(p.MarkupCode)
	markupIns := orFg(p.MarkupInserted)
	markupDel := orFg(p.MarkupDeleted)
	markupChg := orFg(p.MarkupChanged)
	invalid := orFg(p.Invalid)

	entries := chroma.StyleEntries{
		chroma.Background:            fmt.Sprintf("%s bg:%s", p.EditorFg, p.EditorBg),
		chroma.Text:                  p.EditorFg,
		chroma.Comment:               "italic " + comment,
		chroma.CommentSingle:         "italic " + comment,
		chroma.CommentMultiline:      "italic " + comment,
		chroma.CommentSpecial:        "italic " + comment,
		chroma.CommentHashbang:       "italic " + comment,
		chroma.CommentPreproc:        keyword,
		chroma.CommentPreprocFile:    str,
		chroma.Keyword:               keyword,
		chroma.KeywordDeclaration:    keyword,
		chroma.KeywordNamespace:      keyword,
		chroma.KeywordPseudo:         keyword,
		chroma.KeywordReserved:       keyword,
		chroma.KeywordConstant:       constant,
		chroma.KeywordType:           ty,
		chroma.Operator:              operator,
		chroma.OperatorWord:          keyword,
		chroma.Punctuation:           operator,
		chroma.LiteralString:         str,
		chroma.LiteralStringDouble:   str,
		chroma.LiteralStringSingle:   str,
		chroma.LiteralStringDoc:      "italic " + comment,
		chroma.LiteralStringEscape:   escape,
		chroma.LiteralStringRegex:    escape,
		chroma.LiteralStringInterpol: escape,
		chroma.LiteralStringAffix:    keyword,
		chroma.LiteralStringBacktick: markupCode,
		chroma.LiteralNumber:         constant,
		chroma.LiteralDate:           constant,
		chroma.Name:                  p.EditorFg,
		chroma.NameFunction:          fn,
		chroma.NameFunctionMagic:     fn,
		chroma.NameBuiltin:           fn,
		chroma.NameBuiltinPseudo:     "italic " + langVar,
		chroma.NameClass:             ty,
		chroma.NameException:         ty,
		chroma.NameNamespace:         ty,
		chroma.NameConstant:          constant,
		chroma.NameTag:               tag,
		chroma.NameAttribute:         attr,
		chroma.NameDecorator:         attr,
		chroma.NameProperty:          tag,
		chroma.NameLabel:             attr,
		chroma.NameVariable:          p.EditorFg,
		chroma.NameVariableInstance:  attr,
		chroma.NameVariableClass:     ty,
		chroma.NameVariableMagic:     "italic " + langVar,
		chroma.GenericHeading:        "bold " + markupText,
		chroma.GenericSubheading:     "bold " + markupText,
		chroma.GenericStrong:         "bold " + markupText,
		chroma.GenericEmph:           "italic " + markupText,
		chroma.GenericInserted:       markupIns,
		chroma.GenericDeleted:        markupDel,
		chroma.GenericPrompt:         markupChg,
		chroma.GenericOutput:         comment,
		chroma.GenericError:          "underline " + invalid,
		chroma.Error:                 "underline " + invalid,
	}

	style, err := chroma.NewStyle(name, entries)
	if err != nil {
		return nil, &Error{Kind: ErrKindInvalidTheme, Detail: name, Cause: err}
	}
	display := p.DisplayName
	if display == "" {
		display = name
	}
	return &Theme{
		Name:        name,
		DisplayName: display,
		Mode:        p.Mode,
		Foreground:  fg,
		Background:  bg,
		style:       style,
	}, nil
}

// NewThemeFromChroma wraps an existing chroma.Style as a VibeValley Theme.
func NewThemeFromChroma(style *chroma.Style, mode ThemeMode) *Theme {
	if style == nil {
		return nil
	}
	bgEntry := style.Get(chroma.Background)
	fg, hasFg := rgbaFromChroma(bgEntry.Colour)
	if !hasFg {
		if textFg, ok := rgbaFromChroma(style.Get(chroma.Text).Colour); ok {
			fg = textFg
		} else if mode == ModeDark {
			fg = RGB(0xec, 0xeb, 0xe8)
		} else {
			fg = RGB(0x1c, 0x19, 0x17)
		}
	}
	bg, hasBg := rgbaFromChroma(bgEntry.Background)
	if !hasBg {
		if mode == ModeDark {
			bg = RGB(0x1d, 0x1c, 0x1a)
		} else {
			bg = RGB(0xf3, 0xf1, 0xee)
		}
	}
	return &Theme{
		Name:        style.Name,
		DisplayName: style.Name,
		Mode:        mode,
		Foreground:  fg,
		Background:  bg,
		style:       style,
	}
}

var (
	builtinWarmLight   *Theme
	builtinWarmDark    *Theme
	builtinVitesseDark *Theme
)

func init() {
	var err error
	builtinWarmLight, err = NewThemeFromPalette(WarmLightPalette())
	if err != nil {
		panic("shiki: invalid built-in warm light theme: " + err.Error())
	}
	builtinWarmDark, err = NewThemeFromPalette(WarmDarkPalette())
	if err != nil {
		panic("shiki: invalid built-in warm dark theme: " + err.Error())
	}
	builtinVitesseDark, err = NewThemeFromPalette(VitesseDarkPalette())
	if err != nil {
		panic("shiki: invalid built-in vitesse-dark theme: " + err.Error())
	}
}

// WarmLightTheme returns VibeValley's built-in warm light Theme.
func WarmLightTheme() *Theme { return builtinWarmLight }

// WarmDarkTheme returns VibeValley's built-in warm dark Theme.
func WarmDarkTheme() *Theme { return builtinWarmDark }

// ThemeForMode returns WarmDarkTheme() when dark is true and WarmLightTheme() otherwise.
func ThemeForMode(dark bool) *Theme {
	if dark {
		return builtinWarmDark
	}
	return builtinWarmLight
}

// ResolveBuiltinTheme resolves VibeValley's built-in themes ("vibevalley-warm-light",
// "vibevalley-warm-dark", "light", "dark") as well as any built-in Chroma style name
// (e.g. "github", "github-dark", "monokai", "nord", "dracula").
func ResolveBuiltinTheme(name string) (*Theme, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	switch lower {
	case "", ThemeWarmLight, "light", "warm-light":
		return builtinWarmLight, true
	case ThemeWarmDark, "dark", "warm-dark":
		return builtinWarmDark, true
	case ThemeVitesseDark:
		return builtinVitesseDark, true
	}
	if st, ok := styles.Registry[lower]; ok && st != nil {
		mode := ModeLight
		if st.Mode() == chroma.Dark {
			mode = ModeDark
		}
		return NewThemeFromChroma(st, mode), true
	}
	return nil, false
}
