package shiki

import (
	"fmt"
	"strings"

	"github.com/alecthomas/chroma/v2"
)

// RGBA is an 8-bit sRGB color with alpha matching v/shiki::Rgba.
type RGBA struct {
	R uint8 `json:"r"`
	G uint8 `json:"g"`
	B uint8 `json:"b"`
	A uint8 `json:"a"`
}

// RGB constructs an opaque RGBA color.
func RGB(r, g, b uint8) RGBA {
	return RGBA{R: r, G: g, B: b, A: 255}
}

// ParseHex parses a CSS hex color string (#rgb, #rgba, #rrggbb, #rrggbbaa).
func ParseHex(hex string) (RGBA, bool) {
	if !strings.HasPrefix(hex, "#") {
		return RGBA{}, false
	}
	h := hex[1:]
	switch len(h) {
	case 3:
		r, ok1 := parseHexNibble(h[0])
		g, ok2 := parseHexNibble(h[1])
		b, ok3 := parseHexNibble(h[2])
		if !ok1 || !ok2 || !ok3 {
			return RGBA{}, false
		}
		return RGBA{R: r * 17, G: g * 17, B: b * 17, A: 255}, true
	case 4:
		r, ok1 := parseHexNibble(h[0])
		g, ok2 := parseHexNibble(h[1])
		b, ok3 := parseHexNibble(h[2])
		a, ok4 := parseHexNibble(h[3])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return RGBA{}, false
		}
		return RGBA{R: r * 17, G: g * 17, B: b * 17, A: a * 17}, true
	case 6:
		r, ok1 := parseHexByte(h[0], h[1])
		g, ok2 := parseHexByte(h[2], h[3])
		b, ok3 := parseHexByte(h[4], h[5])
		if !ok1 || !ok2 || !ok3 {
			return RGBA{}, false
		}
		return RGBA{R: r, G: g, B: b, A: 255}, true
	case 8:
		r, ok1 := parseHexByte(h[0], h[1])
		g, ok2 := parseHexByte(h[2], h[3])
		b, ok3 := parseHexByte(h[4], h[5])
		a, ok4 := parseHexByte(h[6], h[7])
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return RGBA{}, false
		}
		return RGBA{R: r, G: g, B: b, A: a}, true
	default:
		return RGBA{}, false
	}
}

// IsValidHexColor validates #rgb, #rgba, #rrggbb, and #rrggbbaa hex colors.
func IsValidHexColor(hex string) bool {
	_, ok := ParseHex(hex)
	return ok
}

// Hex formats c as uppercase #RRGGBB (or #RRGGBBAA when alpha < 255).
func (c RGBA) Hex() string {
	if c.A == 255 {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

// Float32 converts c into normalized [0, 1] RGBA float components for GPU shaders / UI painters.
func (c RGBA) Float32() (r, g, b, a float32) {
	return float32(c.R) / 255.0, float32(c.G) / 255.0, float32(c.B) / 255.0, float32(c.A) / 255.0
}

// IsZero reports whether all channels (including alpha) are zero.
func (c RGBA) IsZero() bool {
	return c.R == 0 && c.G == 0 && c.B == 0 && c.A == 0
}

func rgbaFromChroma(col chroma.Colour) (RGBA, bool) {
	if !col.IsSet() {
		return RGBA{}, false
	}
	return RGBA{R: col.Red(), G: col.Green(), B: col.Blue(), A: 255}, true
}

func parseHexNibble(b byte) (uint8, bool) {
	switch {
	case b >= '0' && b <= '9':
		return b - '0', true
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10, true
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10, true
	default:
		return 0, false
	}
}

func parseHexByte(hi, lo byte) (uint8, bool) {
	h, ok1 := parseHexNibble(hi)
	l, ok2 := parseHexNibble(lo)
	if !ok1 || !ok2 {
		return 0, false
	}
	return (h << 4) | l, true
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

// Has reports whether all flags in other are set on f.
func (f FontStyle) Has(other FontStyle) bool { return (f & other) == other }

// IsItalic reports whether FontItalic is set.
func (f FontStyle) IsItalic() bool { return f.Has(FontItalic) }

// IsBold reports whether FontBold is set.
func (f FontStyle) IsBold() bool { return f.Has(FontBold) }

// IsUnderline reports whether FontUnderline is set.
func (f FontStyle) IsUnderline() bool { return f.Has(FontUnderline) }

// IsStrikethrough reports whether FontStrikethrough is set.
func (f FontStyle) IsStrikethrough() bool { return f.Has(FontStrikethrough) }

// String returns a space-separated description such as "bold italic" or "none".
func (f FontStyle) String() string {
	if f == FontNone {
		return "none"
	}
	var parts []string
	if f.IsItalic() {
		parts = append(parts, "italic")
	}
	if f.IsBold() {
		parts = append(parts, "bold")
	}
	if f.IsUnderline() {
		parts = append(parts, "underline")
	}
	if f.IsStrikethrough() {
		parts = append(parts, "strikethrough")
	}
	return strings.Join(parts, " ")
}

func fontStyleFromChroma(entry chroma.StyleEntry) FontStyle {
	var fs FontStyle
	if entry.Italic == chroma.Yes {
		fs |= FontItalic
	}
	if entry.Bold == chroma.Yes {
		fs |= FontBold
	}
	if entry.Underline == chroma.Yes {
		fs |= FontUnderline
	}
	return fs
}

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

// String returns the semantic name of the TokenType.
func (t TokenType) String() string {
	switch t {
	case TokenPlain:
		return "plain"
	case TokenComment:
		return "comment"
	case TokenKeyword:
		return "keyword"
	case TokenOperator:
		return "operator"
	case TokenPunctuation:
		return "punctuation"
	case TokenString:
		return "string"
	case TokenEscape:
		return "escape"
	case TokenRegex:
		return "regex"
	case TokenNumber:
		return "number"
	case TokenConstant:
		return "constant"
	case TokenFunction:
		return "function"
	case TokenTypeName:
		return "type"
	case TokenTag:
		return "tag"
	case TokenAttribute:
		return "attribute"
	case TokenVariable:
		return "variable"
	case TokenLanguageVar:
		return "languageVar"
	case TokenMarkupHeading:
		return "markupHeading"
	case TokenMarkupBold:
		return "markupBold"
	case TokenMarkupItalic:
		return "markupItalic"
	case TokenMarkupCode:
		return "markupCode"
	case TokenDiffInserted:
		return "diffInserted"
	case TokenDiffDeleted:
		return "diffDeleted"
	case TokenDiffChanged:
		return "diffChanged"
	case TokenError:
		return "error"
	default:
		return "plain"
	}
}

func mapChromaTokenType(ct chroma.TokenType) TokenType {
	switch ct {
	case chroma.Error, chroma.GenericError:
		return TokenError
	case chroma.KeywordConstant:
		return TokenConstant
	case chroma.KeywordType:
		return TokenTypeName
	case chroma.OperatorWord:
		return TokenKeyword
	case chroma.LiteralStringEscape:
		return TokenEscape
	case chroma.LiteralStringRegex:
		return TokenRegex
	case chroma.LiteralStringBacktick:
		return TokenString
	case chroma.NameFunction, chroma.NameFunctionMagic, chroma.NameBuiltin:
		return TokenFunction
	case chroma.NameClass, chroma.NameException, chroma.NameNamespace:
		return TokenTypeName
	case chroma.NameTag:
		return TokenTag
	case chroma.NameAttribute, chroma.NameDecorator, chroma.NameProperty, chroma.NameLabel:
		return TokenAttribute
	case chroma.NameConstant:
		return TokenConstant
	case chroma.NameBuiltinPseudo, chroma.NameVariableMagic:
		return TokenLanguageVar
	case chroma.GenericHeading, chroma.GenericSubheading:
		return TokenMarkupHeading
	case chroma.GenericStrong:
		return TokenMarkupBold
	case chroma.GenericEmph:
		return TokenMarkupItalic
	case chroma.GenericInserted:
		return TokenDiffInserted
	case chroma.GenericDeleted:
		return TokenDiffDeleted
	case chroma.GenericPrompt, chroma.GenericOutput:
		return TokenDiffChanged
	}

	switch ct.SubCategory() {
	case chroma.LiteralString:
		return TokenString
	case chroma.LiteralNumber:
		return TokenNumber
	case chroma.NameFunction:
		return TokenFunction
	case chroma.NameVariable:
		return TokenVariable
	case chroma.NameBuiltin:
		return TokenFunction
	case chroma.CommentPreproc:
		return TokenKeyword
	}

	switch ct.Category() {
	case chroma.Comment:
		return TokenComment
	case chroma.Keyword:
		return TokenKeyword
	case chroma.Operator:
		return TokenOperator
	case chroma.Punctuation:
		return TokenPunctuation
	case chroma.Literal:
		return TokenConstant
	case chroma.Name:
		return TokenPlain
	default:
		return TokenPlain
	}
}
