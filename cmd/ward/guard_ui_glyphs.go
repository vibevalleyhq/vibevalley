package main

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/tools/go/packages"
)

func checkNoInlineBilingual(pkg *packages.Package, file *ast.File, rel string, allowLines allowSet, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		ce, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		line := pkg.Fset.Position(ce.Pos()).Line
		if allowLines.allows(line, "inline-bilingual") {
			return true
		}
		switch fn := ce.Fun.(type) {
		case *ast.Ident:
			if fn.Name == "nfTr" {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-inline-bilingual",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: "inline bilingual helper nfTr(...) is forbidden",
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'make i18n-gen'.",
				})
			}
		case *ast.SelectorExpr:
			if (fn.Sel.Name == "L" && len(ce.Args) == 2) || fn.Sel.Name == "Tr" {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-inline-bilingual",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: fmt.Sprintf("inline bilingual helper .%s(...) is forbidden", fn.Sel.Name),
					Fix:     "Use generated vibevalley.dev/vibevalley/locales accessors and run 'make i18n-gen'.",
				})
			}
		}
		return true
	})
}

func isForbiddenUIGlyphRune(r rune) bool {
	switch r {
	case '✓', '✔', '✕', '✖', '✗', '✘', '☐', '☑', '☒',
		'○', '●', '◉', '◎', '◯', '◐', '◑',
		'■', '□', '▪', '▫', '◆', '◇', '★', '☆',
		'▸', '▹', '►', '▶', '▾', '▿', '▼', '◀', '◁', '▲', '△',
		'›', '‹', '⌄', '▷', '⏸', '⏹', '⏭', '⏮',
		'↑', '↓', '↗', '↩', '⟳', '↻', '↺',
		'✅', '❌', '⭕', '⚠', '⚡', '⏳', '⌛',
		'🔴', '🟢', '🟡', '🔵', '⚪', '⚫', '🟣', '🟠', '🟤':
		return true
	default:
		return false
	}
}

func findForbiddenUIGlyph(s string) (rune, bool) {
	for _, r := range s {
		if isForbiddenUIGlyphRune(r) {
			return r, true
		}
	}
	return 0, false
}

func isStandaloneSymbolControlText(s string) bool {
	switch s {
	case "×", "+", "−", "[ ]", "[x]":
		return true
	default:
		return false
	}
}

func checkNoUIGlyphChars(pkg *packages.Package, file *ast.File, rel string, allowLines allowSet, report *GuardReport) {
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(node.Value)
			if err != nil || val == "" {
				return true
			}
			line := pkg.Fset.Position(node.Pos()).Line
			if allowLines.allows(line, "ui-glyph") {
				return true
			}
			if r, ok := findForbiddenUIGlyph(val); ok {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					Package: pkg.PkgPath,
					File:    rel,
					Line:    line,
					Message: fmt.Sprintf("UI string literal contains Unicode glyph %q (U+%04X)", string(r), r),
					Fix:     "Use components.Icon(...) or components.ActionButtonWithIcon(...) instead of Unicode glyph characters (or //ward:allow ui-glyph for emoji pickers).",
				})
			}
		case *ast.CallExpr:
			if len(node.Args) == 0 {
				return true
			}
			callName := ""
			switch fn := node.Fun.(type) {
			case *ast.SelectorExpr:
				callName = fn.Sel.Name
			case *ast.Ident:
				callName = fn.Name
			}
			if callName != "ActionButton" && callName != "Text" {
				return true
			}
			lit, ok := node.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil || !isStandaloneSymbolControlText(val) {
				return true
			}
			line := pkg.Fset.Position(lit.Pos()).Line
			if allowLines.allows(line, "ui-glyph") {
				return true
			}
			report.Violations = append(report.Violations, Violation{
				Rule:    "no-ui-glyph-chars",
				Package: pkg.PkgPath,
				File:    rel,
				Line:    line,
				Message: fmt.Sprintf("%s(%q) uses a standalone symbol character instead of a vector icon", callName, val),
				Fix:     "Use components.Icon / CompactIconButton / IconButton / Checkbox instead of text symbol controls.",
			})
		}
		return true
	})
}

func scanLocaleGlyphViolations(root string, report *GuardReport) {
	localesDir := filepath.Join(root, "locales")
	entries, err := os.ReadDir(localesDir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(localesDir, entry.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		rel := relPath(root, fullPath)
		lines := strings.Split(string(raw), "\n")
		for idx, line := range lines {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "\"") {
				continue
			}
			colonIdx := strings.Index(trimmed, ":")
			if colonIdx <= 0 {
				continue
			}
			var key, val string
			if err := json.Unmarshal([]byte(strings.TrimSpace(trimmed[:colonIdx])), &key); err != nil {
				continue
			}
			rawVal := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed[colonIdx+1:]), ","))
			if err := json.Unmarshal([]byte(rawVal), &val); err != nil {
				continue
			}
			lineNo := idx + 1
			if r, ok := findForbiddenUIGlyph(val); ok {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					File:    rel,
					Line:    lineNo,
					Message: fmt.Sprintf("locale key %q contains Unicode glyph %q (U+%04X)", key, string(r), r),
					Fix:     "Keep locale strings glyph-free and render vector icons with components.Icon / ActionButtonWithIcon.",
				})
			} else if strings.HasPrefix(val, "+ ") {
				report.Violations = append(report.Violations, Violation{
					Rule:    "no-ui-glyph-chars",
					File:    rel,
					Line:    lineNo,
					Message: fmt.Sprintf("locale key %q uses ASCII \"+ \" prefix instead of an icon", key),
					Fix:     "Remove the \"+ \" prefix and render with components.ActionButtonWithIcon(\"add\", ...).",
				})
			}
		}
	}
}
