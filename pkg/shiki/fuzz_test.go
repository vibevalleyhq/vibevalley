package shiki

import "testing"

var fuzzShikiLangs = [...]string{
	"go",
	"typescript",
	"tsx",
	"json",
	"bash",
	"sh",
	"markdown",
	"md",
	"plaintext",
	"",
}

func FuzzHighlight(f *testing.F) {
	type seed struct {
		code    string
		langIdx uint8
		dark    bool
	}
	seeds := []seed{
		// Go
		{
			code:    "package main\n\nimport \"fmt\"\n\nfunc main() {\n\tfmt.Println(\"hello\", 999999999999999999)\n}\n",
			langIdx: 0,
			dark:    true,
		},
		// TypeScript / TSX
		{
			code:    "async function fetchAll(urls: string[]): Promise<number[]> {\n  return urls.map((u, i) => u.length + i);\n}\n",
			langIdx: 1,
			dark:    true,
		},
		{
			code:    "type Box<T extends Record<string, unknown>> = { value: T };\nexport const App = () => <div className=\"p-2\">{`count: ${1 + 2}`}</div>;\n",
			langIdx: 2,
			dark:    false,
		},
		// JSON
		{
			code:    "{\"name\":\"vibevalley\",\"limits\":[0,-1e308,99999999999999999999999999999],\"flags\":{\"cgo\":false}}",
			langIdx: 3,
			dark:    true,
		},
		// Bash
		{
			code:    "#!/usr/bin/env bash\nset -euo pipefail\nfor f in \"$@\"; do\n  echo \"checking ${f:-default} $((1 + 2))\"\ndone\n",
			langIdx: 4,
			dark:    false,
		},
		// Markdown with nested fences
		{
			code:    "# Notes\n\n```go\nfunc add(a, b int) int { return a + b }\n```\n\n- **item** `inline`\n",
			langIdx: 6,
			dark:    true,
		},
		// Malformed LLM outputs: unclosed raw strings, comments, heredocs, fences, deep nesting, invalid UTF-8, control chars, empty
		{code: "", langIdx: 9, dark: false},
		{code: "   \n\r\n\t ", langIdx: 8, dark: true},
		{code: "package p\n/* unclosed block comment\nfunc f() { s := `unclosed raw string\n", langIdx: 0, dark: true},
		{code: "const x = `unclosed ${nested({a: [1, 2, `inner", langIdx: 1, dark: false},
		{code: "{{{{[[[{\"key\": \"unclosed\\u0000\\xZZ\", \"huge\": 999999999999999999999999999999999999999999999999", langIdx: 3, dark: true},
		{code: "cat <<'EOF'\nunclosed heredoc $(echo $((1/0))\n", langIdx: 5, dark: true},
		{code: "````markdown\n```ts\nconst x = 1;\n", langIdx: 7, dark: false},
		{code: "\xff\xfe\xfd\x80\x81\xc3\x28\nfunc \xff() {\x00\x01\x07\x1b[31m\x7f}", langIdx: 0, dark: true},
		{code: "unknown-lang-\xff\x00\npayload", langIdx: 255, dark: false},
	}
	for _, s := range seeds {
		f.Add(s.code, s.langIdx, s.dark)
	}

	hl := NewHighlighter(WithCacheBudget(32, 256*1024))

	f.Fuzz(func(t *testing.T, code string, langIdx uint8, dark bool) {
		if len(code) > 2048 {
			return
		}

		var lang string
		if langIdx == 255 && len(code) > 0 {
			lang = code[:min(len(code), 24)]
		} else {
			lang = fuzzShikiLangs[int(langIdx)%len(fuzzShikiLangs)]
		}

		_ = IsPlainLang(lang)
		_, _ = ParseHex(lang)
		_ = IsValidHexColor(lang)
		_ = SplitLines(code)

		hc := hl.HighlightMode(code, lang, dark)
		if hc == nil {
			t.Fatalf("HighlightMode returned nil")
		}

		themeName := "warm-light"
		if dark {
			themeName = "warm-dark"
		}
		sh := hl.NewStreamHighlighter(lang, themeName)
		mid := len(code) / 2
		if partial := sh.Update(code[:mid]); partial == nil {
			t.Fatalf("StreamHighlighter.Update returned nil")
		}
		if fin := sh.Finish(code); fin == nil {
			t.Fatalf("StreamHighlighter.Finish returned nil")
		}
	})
}
