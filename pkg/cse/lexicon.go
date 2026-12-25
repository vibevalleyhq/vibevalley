package cse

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

// RegisterLexiconRules registers terminology, skin-fence, glyph, filename, and retired-symbol rules.
func registerLexiconRulesCore(reg *Registry) {
	reg.Register(
		RuleSpec{ID: "no-shard-filename", Dimension: DimLexicon, Scope: "all non-test Go files", Description: "Zero-tolerance ban on vague or mechanical shard filenames (*2.go, *_extra.go, *_more.go, *helper(s).go, *util(s).go, *common.go, *_polish.go, *_parity.go, *_alt.go)."},
		RuleSpec{ID: "lexicon-forbidden-term", Dimension: DimLexicon, Scope: "locales/*.json", Description: "Forbids blacklisted UI terms from docs/README.md#用语 in locale dictionaries."},
		RuleSpec{ID: "lexicon-skin-leak", Dimension: DimLexicon, Scope: "all packages + locales/*.json", AllowTag: "skin-metaphor", Description: "Confines farm/game metaphor vocabulary strictly to allowed skin and game packages."},
		RuleSpec{ID: "no-ui-glyph-chars", Dimension: DimLexicon, Scope: "gui/*, internal/client/*, locales/*.json", AllowTag: "ui-glyph", Description: "Forbids Unicode/ASCII pseudo-icon glyphs in UI strings and locale dictionaries in favor of vector icons."},
		RuleSpec{ID: "no-legacy-dual-track", Dimension: DimLexicon, Scope: "pkg/*, internal/*, gui/*", Description: "Forbids re-introducing retired dual-track types, helpers, and legacy widget identifiers."},
		RuleSpec{ID: "no-retired-ui-path", Dimension: DimLexicon, Scope: "all non-test Go comments", Description: "Forbids stale code comments referencing retired kit/ui or gui/shell paths."},
	)
}

// CheckLexicon evaluates filename discipline, terminology purity, skin metaphor fences, retired symbols, and locale glyphs.
func checkLexiconCore(snap *Snapshot, cfg Config) []Finding {
	var out []Finding
	retiredMap := toStringSet(cfg.Lexicon.RetiredIdents)
	retiredStoreMap := toStringSet(cfg.Lexicon.RetiredStoreIdents)
	allowedShardFiles := toStringSet(cfg.Lexicon.AllowedShardFilenames)

	for _, fm := range snap.FileMetrics {
		if reason, bad := detectShardFilename(fm.RelPath, allowedShardFiles); bad {
			out = append(out, Finding{
				Rule: "no-shard-filename", Dimension: DimLexicon, File: fm.RelPath,
				Message: fmt.Sprintf("mechanical shard or dumping-ground filename %q (%s)", filepath.Base(fm.RelPath), reason),
				Fix:     "Keep cohesive code in its domain file (up to 1500 lines) or name after an orthogonal domain noun, variant, or stage (docs/style/naming.md).",
			})
		}
	}

	for _, pkg := range snap.Packages {
		rp := RelPkg(pkg.PkgPath, snap.ModulePrefix)
		if IsPkgOrSub(rp, "pkg/cse") || IsPkgOrSub(rp, "cmd/cse") {
			continue
		}
		out = append(out, checkPackageLexicon(pkg, snap.AbsRoot, rp, cfg.Lexicon, retiredMap, retiredStoreMap)...)
	}
	out = append(out, checkLocalesLexicon(snap.AbsRoot, cfg.Lexicon)...)
	return out
}

func checkPackageLexicon(
	pkg *packages.Package,
	absRoot, rp string,
	lex LexiconConfig,
	retiredMap, retiredStoreMap map[string]bool,
) []Finding {
	var out []Finding
	checkRetired := IsPkgOrSub(rp, "pkg") || IsPkgOrSub(rp, "internal") || IsPkgOrSub(rp, "gui")
	isStore := IsPkgOrSub(rp, "internal/store")

	for _, file := range pkg.Syntax {
		filePath := pkg.Fset.Position(file.Package).Filename
		if strings.HasSuffix(filePath, "_test.go") || ast.IsGenerated(file) {
			continue
		}
		rel := RelPath(absRoot, filePath)
		allows := ParseAllowComments(pkg.Fset, file)
		out = append(out, checkCommentPaths(pkg, file, rel, lex.RetiredCommentPaths)...)
		if checkRetired && (len(retiredMap) > 0 || len(retiredStoreMap) > 0) {
			out = append(out, checkRetiredIdentifiers(pkg, file, rel, isStore, retiredMap, retiredStoreMap)...)
		}
		for _, fence := range lex.SkinFences {
			if !isSkinPathAllowed(rp, rel, fence.AllowedPrefixes) {
				out = append(out, checkGoSkinFence(pkg, file, rel, allows, fence)...)
			}
		}
	}
	return out
}

func checkCommentPaths(pkg *packages.Package, file *ast.File, rel string, retiredPaths []string) []Finding {
	if len(retiredPaths) == 0 {
		return nil
	}
	var out []Finding
	for _, cg := range file.Comments {
		for _, c := range cg.List {
			for _, tok := range retiredPaths {
				if strings.Contains(c.Text, tok) {
					out = append(out, Finding{
						Rule: "no-retired-ui-path", Dimension: DimLexicon, Package: pkg.PkgPath, File: rel,
						Line:    pkg.Fset.Position(c.Pos()).Line,
						Message: fmt.Sprintf("stale comment references retired UI path %q", tok),
						Fix:     "Update comment to converged gui/{design,components,state,host,pages,desktop,mobile} paths.",
					})
					break
				}
			}
		}
	}
	return out
}

func checkRetiredIdentifiers(
	pkg *packages.Package,
	file *ast.File,
	rel string,
	isStore bool,
	retiredMap, retiredStoreMap map[string]bool,
) []Finding {
	var out []Finding
	ast.Inspect(file, func(n ast.Node) bool {
		id, ok := n.(*ast.Ident)
		if !ok {
			return true
		}
		if retiredMap[id.Name] || (isStore && retiredStoreMap[id.Name]) {
			out = append(out, Finding{
				Rule: "no-legacy-dual-track", Dimension: DimLexicon, Package: pkg.PkgPath, File: rel,
				Line:    pkg.Fset.Position(id.Pos()).Line,
				Message: fmt.Sprintf("retired dual-track identifier %q is forbidden", id.Name),
				Fix:     "Use the canonical single-track architecture (6-slice Store, unified Endpoints, RuntimePort, Orchestration, Bridge.Call).",
			})
		}
		return true
	})
	return out
}

func isSkinPathAllowed(rp, rel string, allowed []string) bool {
	for _, p := range allowed {
		if IsPkgOrSub(rp, p) || rel == p || strings.HasPrefix(rel, strings.TrimSuffix(p, "/")+"/") {
			return true
		}
	}
	return false
}

func checkGoSkinFence(pkg *packages.Package, file *ast.File, rel string, allows AllowSet, fence SkinFenceRule) []Finding {
	var out []Finding
	ast.Inspect(file, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Ident:
			line := pkg.Fset.Position(node.Pos()).Line
			if allows.Allows(line, "skin-metaphor") {
				return true
			}
			for _, tok := range fence.GoTokens {
				if strings.Contains(node.Name, tok) {
					out = append(out, Finding{
						Rule: "lexicon-skin-leak", Dimension: DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
						Message: fmt.Sprintf("%s-skin metaphor identifier %q leaked outside %s boundary", fence.Name, node.Name, fence.Name),
						Fix:     fence.Fix,
					})
					break
				}
			}
		case *ast.BasicLit:
			if node.Kind != token.STRING {
				return true
			}
			val, err := strconv.Unquote(node.Value)
			if err != nil || val == "" {
				return true
			}
			line := pkg.Fset.Position(node.Pos()).Line
			if allows.Allows(line, "skin-metaphor") {
				return true
			}
			for _, zh := range fence.ZHTokens {
				if strings.Contains(val, zh) {
					out = append(out, Finding{
						Rule: "lexicon-skin-leak", Dimension: DimLexicon, Package: pkg.PkgPath, File: rel, Line: line,
						Message: fmt.Sprintf("%s-skin metaphor literal %q leaked outside %s boundary", fence.Name, zh, fence.Name),
						Fix:     fence.Fix,
					})
					break
				}
			}
		}
		return true
	})
	return out
}

func checkLocalesLexicon(absRoot string, lex LexiconConfig) []Finding {
	localesDir := filepath.Join(absRoot, "locales")
	entries, err := os.ReadDir(localesDir)
	if err != nil {
		return nil
	}
	var out []Finding
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(localesDir, entry.Name())
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		rel := RelPath(absRoot, fullPath)
		isZH := strings.Contains(entry.Name(), "zh")
		out = append(out, scanOneLocaleFile(rel, string(raw), isZH, lex)...)
	}
	return out
}

func scanOneLocaleFile(rel, content string, isZH bool, lex LexiconConfig) []Finding {
	var out []Finding
	lines := strings.Split(content, "\n")
	for idx, line := range lines {
		key, val, ok := parseFlatJSONKeyValue(line)
		if !ok {
			continue
		}
		lineNo := idx + 1
		out = append(out, checkLocaleGlyphs(rel, lineNo, key, val)...)
		out = append(out, checkLocaleTerms(rel, lineNo, key, val, isZH, lex)...)
	}
	return out
}

func parseFlatJSONKeyValue(line string) (key, val string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmed, "\"") {
		return "", "", false
	}
	colonIdx := strings.IndexByte(trimmed, ':')
	if colonIdx <= 0 {
		return "", "", false
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(trimmed[:colonIdx])), &key); err != nil {
		return "", "", false
	}
	rawVal := strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(trimmed[colonIdx+1:]), ","))
	if err := json.Unmarshal([]byte(rawVal), &val); err != nil {
		return "", "", false
	}
	return key, val, true
}

func checkLocaleGlyphs(rel string, lineNo int, key, val string) []Finding {
	if r, ok := FindForbiddenUIGlyph(val); ok {
		return []Finding{{
			Rule: "no-ui-glyph-chars", Dimension: DimLexicon, File: rel, Line: lineNo,
			Message: fmt.Sprintf("locale key %q contains Unicode glyph %q (U+%04X)", key, string(r), r),
			Fix:     "Keep locale strings glyph-free and render vector icons with design.Icon / ActionButtonWithIcon.",
		}}
	}
	if strings.HasPrefix(val, "+ ") {
		return []Finding{{
			Rule: "no-ui-glyph-chars", Dimension: DimLexicon, File: rel, Line: lineNo,
			Message: fmt.Sprintf("locale key %q uses ASCII \"+ \" prefix instead of an icon", key),
			Fix:     "Remove the \"+ \" prefix and render with ActionButtonWithIcon(\"add\", ...).",
		}}
	}
	return nil
}

func checkLocaleTerms(rel string, lineNo int, key, val string, isZH bool, lex LexiconConfig) []Finding {
	var out []Finding
	forbidden := lex.ForbiddenLocaleEN
	if isZH {
		forbidden = lex.ForbiddenLocaleZH
	}
	for _, bad := range forbidden {
		if bad != "" && strings.Contains(val, bad) {
			out = append(out, Finding{
				Rule: "lexicon-forbidden-term", Dimension: DimLexicon, File: rel, Line: lineNo,
				Message: fmt.Sprintf("locale key %q contains forbidden glossary term %q (value: %q)", key, bad, val),
				Fix:     "Use the canonical user-facing term defined in docs/README.md#用语 and run `make i18n-gen`.",
			})
		}
	}
	if !isZH {
		return out
	}
	lowerKey := strings.ToLower(key)
	for _, fence := range lex.SkinFences {
		if matchesSubstrings(lowerKey, fence.AllowedLocaleKeys) {
			continue
		}
		for _, tok := range fence.ZHTokens {
			if tok != "" && strings.Contains(val, tok) {
				out = append(out, Finding{
					Rule: "lexicon-skin-leak", Dimension: DimLexicon, File: rel, Line: lineNo,
					Message: fmt.Sprintf("non-%s locale key %q contains %s metaphor %q", fence.Name, key, fence.Name, tok),
					Fix:     fence.Fix,
				})
			}
		}
	}
	return out
}

func matchesSubstrings(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, strings.ToLower(sub)) {
			return true
		}
	}
	return false
}

func toStringSet(items []string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, it := range items {
		if it != "" {
			out[it] = true
		}
	}
	return out
}

var (
	forbiddenExactBasenames = map[string]bool{
		"helper": true, "helpers": true, "util": true, "utils": true,
		"common": true, "misc": true, "extra": true, "more": true, "ux_polish": true,
	}
	forbiddenBasenameSuffixes = []string{
		"_extra", "_more", "_ext", "_helper", "_helpers",
		"_util", "_utils", "_common", "_misc", "_polish", "_parity", "_alt",
	}
	allowedNumericTokens = []string{
		"v1", "v2", "v3", "v4", "2d", "3d", "c4", "s3",
		"sha1", "sha256", "sha512", "int8", "int16", "int32", "int64",
		"uint8", "uint16", "uint32", "uint64", "float32", "float64",
		"base32", "base64", "utf8", "utf16", "http2", "http3", "oauth2",
		"vec2", "vec3", "vec4", "mat2", "mat3", "mat4",
	}
)

func detectShardFilename(relPath string, allowed map[string]bool) (string, bool) {
	if allowed[relPath] {
		return "", false
	}
	base := strings.TrimSuffix(filepath.Base(relPath), ".go")
	lower := strings.ToLower(base)
	if forbiddenExactBasenames[lower] {
		return "vague bucket basename", true
	}
	for _, suf := range forbiddenBasenameSuffixes {
		if strings.HasSuffix(lower, suf) {
			return "forbidden shard suffix " + suf, true
		}
	}
	if len(lower) > 0 && lower[len(lower)-1] >= '0' && lower[len(lower)-1] <= '9' {
		if !hasAllowedNumericDomainToken(lower) {
			return "numbered file shard", true
		}
	}
	return "", false
}

func hasAllowedNumericDomainToken(lower string) bool {
	if len(lower) >= 3 && lower[0] == 's' && lower[1] >= '0' && lower[1] <= '9' {
		return true
	}
	for _, tok := range allowedNumericTokens {
		if lower == tok || strings.HasSuffix(lower, "_"+tok) || strings.Contains(lower, tok) {
			return true
		}
	}
	return false
}

// FindForbiddenUIGlyph returns the first disallowed pseudo-icon Unicode glyph in s.
func findForbiddenUIGlyphCore(s string) (rune, bool) {
	for _, r := range s {
		if isForbiddenUIGlyphRune(r) {
			return r, true
		}
	}
	return 0, false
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
