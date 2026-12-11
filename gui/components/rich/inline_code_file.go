package rich

import (
	"os"
	"path/filepath"
	"strings"
)

// ResolveInlineCodeLocalFile resolves an inline code span (such as `/tmp/shot.png`,
// `file:///.../shot.png`, `~/Desktop/a.png`, or a baseDir-relative path like `assets/logo.png`)
// to a ParsedFileURL when it points to an existing local non-directory file.
func ResolveInlineCodeLocalFile(codeText, baseDir string) (ParsedFileURL, bool) {
	trimmed := strings.TrimSpace(codeText)
	if trimmed == "" || strings.ContainsAny(trimmed, "\r\n\t") {
		return ParsedFileURL{}, false
	}
	if !strings.ContainsAny(trimmed, "/\\.") {
		return ParsedFileURL{}, false
	}
	if parsed, ok := ParseMarkdownLocalFileURL(trimmed); ok {
		if info, err := os.Stat(parsed.Path); err == nil && !info.IsDir() {
			return parsed, true
		}
		return ParsedFileURL{}, false
	}
	base := strings.TrimSpace(baseDir)
	if base == "" || strings.Contains(trimmed, "://") || filepath.IsAbs(trimmed) {
		return ParsedFileURL{}, false
	}
	relParsed, ok := ParseFilePathRef(trimmed)
	if !ok || strings.TrimSpace(relParsed.Path) == "" {
		return ParsedFileURL{}, false
	}
	cand := filepath.Clean(filepath.Join(base, filepath.FromSlash(relParsed.Path)))
	info, err := os.Stat(cand)
	if err != nil || info.IsDir() {
		return ParsedFileURL{}, false
	}
	relParsed.Path = cand
	norm := filepath.ToSlash(cand)
	if !strings.HasPrefix(norm, "/") {
		norm = "/" + norm
	}
	relParsed.RawURL = "file://" + norm
	if lb := relParsed.LineBadge(); lb != "" {
		relParsed.RawURL += "#" + strings.ReplaceAll(lb, "–", "-L")
	}
	return relParsed, true
}
