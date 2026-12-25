package shiki

import (
	"strings"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// LineSlice represents one line extracted from source code along with its starting byte offset.
type lineSlice struct {
	Text   string
	Offset int
}

// SplitLines splits code into LineSlice items handling \r\n, \n, and \r identically to v/shiki::split_lines.
func splitLines(code string) []lineSlice {
	var lines []lineSlice
	start := 0
	for i := 0; i < len(code); {
		switch code[i] {
		case '\r':
			lines = append(lines, lineSlice{Text: code[start:i], Offset: start})
			if i+1 < len(code) && code[i+1] == '\n' {
				i += 2
			} else {
				i++
			}
			start = i
		case '\n':
			lines = append(lines, lineSlice{Text: code[start:i], Offset: start})
			i++
			start = i
		default:
			i++
		}
	}
	lines = append(lines, lineSlice{Text: code[start:], Offset: start})
	return lines
}

// IsPlainLang reports whether lang selects plain unhighlighted text (matching v/shiki::is_plain_lang).
func isPlainLangImpl(lang string) bool {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", "text", "txt", "plain", "plaintext":
		return true
	default:
		return false
	}
}

// defaultLangAliases maps VibeValley fence aliases to canonical Chroma lexer aliases.
func defaultLangAliases() map[string]string {
	return map[string]string{
		// Rust
		"rs": "rust",
		// TypeScript / JavaScript
		"ts":              "typescript",
		"tsx":             "typescript",
		"mts":             "typescript",
		"cts":             "typescript",
		"typescriptreact": "typescript",
		"js":              "javascript",
		"jsx":             "react",
		"mjs":             "javascript",
		"cjs":             "javascript",
		"javascriptreact": "react",
		// JSON family
		"jsonc":  "json",
		"json5":  "json",
		"jsonl":  "json",
		"canvas": "json",
		// Python
		"py":      "python",
		"python3": "python",
		"pyi":     "python",
		// Shell
		"sh":          "bash",
		"shell":       "bash",
		"zsh":         "bash",
		"shellscript": "bash",
		"console":     "bash",
		// Go
		"golang": "go",
		// C / C++
		"h":   "c",
		"cpp": "c++",
		"cxx": "c++",
		"cc":  "c++",
		"hpp": "c++",
		// SQL family
		"sqlite":     "sql",
		"postgres":   "postgresql",
		"postgresql": "postgresql",
		// Web / Markup
		"htm":   "html",
		"xhtml": "html",
		"svg":   "xml",
		"yml":   "yaml",
		"md":    "markdown",
		"gfm":   "markdown",
		"mdx":   "markdown",
		// Diff
		"patch": "diff",
		"udiff": "diff",
		// Ruby
		"rb": "ruby",
		// Mermaid
		"mmd": "mermaid",
		// Shaders
		"msl": "metal",
		// C# & GDScript
		"cs":       "csharp",
		"gd":       "gdscript3",
		"gdscript": "gdscript3",
	}
}

// mermaidLexer provides syntax highlighting for Mermaid diagrams matching v/component/src/grammars.rs.
var mermaidLexer = chroma.MustNewLexer(
	&chroma.Config{
		Name:      "Mermaid",
		Aliases:   []string{"mermaid", "mmd"},
		Filenames: []string{"*.mmd", "*.mermaid"},
		MimeTypes: []string{"text/x-mermaid"},
	},
	func() chroma.Rules {
		return chroma.Rules{
			"root": {
				{Pattern: `%%.*$`, Type: chroma.CommentSingle},
				{Pattern: `"(?:\\.|[^"\\])*"`, Type: chroma.LiteralStringDouble},
				{Pattern: `\b(?:flowchart|graph|sequenceDiagram|pie|classDiagram|stateDiagram(?:-v2)?|erDiagram|gantt|journey|gitGraph|mindmap|timeline|xychart-beta|subgraph|end|participant|actor|loop|alt|else|opt|par|and|critical|option|break|rect|note|over|left of|right of|activate|deactivate|classDef|class|style|linkStyle|click|direction|title|showData)\b`, Type: chroma.Keyword},
				{Pattern: `\b(?:TB|TD|BT|RL|LR)\b`, Type: chroma.KeywordConstant},
				{Pattern: `<-->|-->|---|-\.-|-\.->|==>|->>|-->>|->|--x|--\)|-x`, Type: chroma.Operator},
				{Pattern: `\b[0-9]+(?:\.[0-9]+)?\b`, Type: chroma.LiteralNumber},
				{Pattern: `[\[\](){}|:;,.]+`, Type: chroma.Punctuation},
				{Pattern: `[A-Za-z_][A-Za-z0-9_-]*`, Type: chroma.Name},
				{Pattern: `\s+`, Type: chroma.Text},
				{Pattern: `.`, Type: chroma.Text},
			},
		}
	},
)

func resolveChromaLexer(canonical string, custom map[string]chroma.Lexer) chroma.Lexer {
	if canonical == "" || IsPlainLang(canonical) {
		return nil
	}
	if custom != nil {
		if l, ok := custom[canonical]; ok && l != nil {
			return l
		}
	}
	if canonical == "mermaid" {
		return mermaidLexer
	}
	if l := lexers.Get(canonical); l != nil {
		return l
	}
	if canonical == "gdscript3" {
		if l := lexers.Get("gdscript"); l != nil {
			return l
		}
		return lexers.Get("python")
	}
	return nil
}
