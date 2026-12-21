package workspace

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// TerminalHoverLink carries the link currently Cmd/Ctrl-hovered inside a Ghostty terminal view.
type TerminalHoverLink struct {
	Link string
	Path bool
}

// ResolvedTerminalFile is an existing local file or directory resolved from a
// Cmd/Ctrl-clicked terminal link (plain path, git diff path, or OSC 8 file:// URL).
type ResolvedTerminalFile struct {
	AbsPath string
	RelPath string
	Line    int
	Col     int
	IsDir   bool
}

// TargetWithLine returns RelPath (or RelPath:Line when a 1-based line number was parsed).
func (r ResolvedTerminalFile) TargetWithLine() string {
	base := r.RelPath
	if base == "" {
		base = r.AbsPath
	}
	if r.Line > 0 {
		return fmt.Sprintf("%s:%d", base, r.Line)
	}
	return base
}

// ResolveTerminalFileLink resolves a terminal link (plain path, :line:col, (line,col),
// #Lline, git diff a/ b/ path, ~/path, or OSC 8 file:// URL) against searchDirs in order.
// External http/https/ftp/mailto URLs and non-existent paths return (zero, false) so the
// terminal plugin can pass external URLs to the OS and ignore dotted false positives.
func ResolveTerminalFileLink(raw string, searchDirs ...string) (ResolvedTerminalFile, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ResolvedTerminalFile{}, false
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") ||
		strings.HasPrefix(low, "ftp://") || strings.HasPrefix(low, "mailto:") {
		return ResolvedTerminalFile{}, false
	}

	var line, col int
	if strings.HasPrefix(low, "file://") {
		parsedPath, fl, fc, ok := decodeTerminalFileURL(s)
		if !ok {
			return ResolvedTerminalFile{}, false
		}
		s = parsedPath
		line, col = fl, fc
	}

	cleanPath, pl, pc := splitTerminalPathLocation(s)
	if line == 0 && pl > 0 {
		line, col = pl, pc
	}
	cleanPath = strings.TrimSpace(cleanPath)
	if cleanPath == "" {
		return ResolvedTerminalFile{}, false
	}

	if strings.HasPrefix(cleanPath, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			cleanPath = filepath.Join(home, cleanPath[2:])
		}
	}

	absPath, info, ok := locateExistingTerminalPath(cleanPath, searchDirs)
	if !ok {
		return ResolvedTerminalFile{}, false
	}

	relPath := absPath
	for _, rawRoot := range slices.Backward(searchDirs) {
		root := strings.TrimSpace(rawRoot)
		if root == "" {
			continue
		}
		if r, err := filepath.Rel(root, absPath); err == nil && r != "." && !strings.HasPrefix(r, "..") {
			relPath = filepath.ToSlash(r)
			break
		}
	}

	return ResolvedTerminalFile{
		AbsPath: absPath,
		RelPath: relPath,
		Line:    line,
		Col:     col,
		IsDir:   info.IsDir(),
	}, true
}

func decodeTerminalFileURL(raw string) (path string, line, col int, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || !strings.EqualFold(u.Scheme, "file") {
		return "", 0, 0, false
	}
	p := u.Path
	if p == "" {
		return "", 0, 0, false
	}
	if u.Fragment != "" {
		if l, c, hasLoc := parseHashLineCol(u.Fragment); hasLoc {
			line, col = l, c
		}
	}
	if runtime.GOOS == "windows" && len(p) >= 3 && p[0] == '/' && p[2] == ':' {
		p = p[1:]
	}
	return filepath.FromSlash(p), line, col, true
}

func splitTerminalPathLocation(raw string) (path string, line, col int) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", 0, 0
	}
	// Strip GitHub-style #L42 or #L42C10.
	if hash := strings.LastIndexByte(s, '#'); hash > 0 {
		if l, c, ok := parseHashLineCol(s[hash+1:]); ok {
			return s[:hash], l, c
		}
	}
	// Strip TypeScript/MSBuild-style (line,col) or (line).
	if strings.HasSuffix(s, ")") {
		if open := strings.LastIndexByte(s, '('); open > 0 {
			inner := s[open+1 : len(s)-1]
			if l, c, ok := parseParenLineCol(inner); ok {
				return s[:open], l, c
			}
		}
	}
	// Strip compiler/grep-style :line or :line:col (with optional trailing ':').
	trimmed := strings.TrimSuffix(s, ":")
	if idx := strings.LastIndexByte(trimmed, ':'); idx > 0 {
		if n, ok := parsePositiveInt(trimmed[idx+1:]); ok {
			prefix := trimmed[:idx]
			if idx2 := strings.LastIndexByte(prefix, ':'); idx2 > 0 {
				if ln, ok2 := parsePositiveInt(prefix[idx2+1:]); ok2 {
					return prefix[:idx2], ln, n
				}
			}
			return prefix, n, 0
		}
	}
	return s, 0, 0
}

func parseHashLineCol(frag string) (line, col int, ok bool) {
	s := strings.TrimSpace(frag)
	if len(s) < 2 || (s[0] != 'L' && s[0] != 'l') {
		return 0, 0, false
	}
	rest := s[1:]
	if cIdx := strings.IndexAny(rest, "Cc"); cIdx > 0 {
		l, ok1 := parsePositiveInt(rest[:cIdx])
		c, ok2 := parsePositiveInt(rest[cIdx+1:])
		if ok1 && ok2 {
			return l, c, true
		}
		return 0, 0, false
	}
	if l, ok1 := parsePositiveInt(rest); ok1 {
		return l, 0, true
	}
	return 0, 0, false
}

func parseParenLineCol(inner string) (line, col int, ok bool) {
	if comma := strings.IndexByte(inner, ','); comma > 0 {
		l, ok1 := parsePositiveInt(strings.TrimSpace(inner[:comma]))
		c, ok2 := parsePositiveInt(strings.TrimSpace(inner[comma+1:]))
		if ok1 && ok2 {
			return l, c, true
		}
		return 0, 0, false
	}
	if l, ok1 := parsePositiveInt(strings.TrimSpace(inner)); ok1 {
		return l, 0, true
	}
	return 0, 0, false
}

func parsePositiveInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		return 0, false
	}
	return n, true
}

func locateExistingTerminalPath(cleanPath string, searchDirs []string) (string, os.FileInfo, bool) {
	native := filepath.FromSlash(cleanPath)
	if filepath.IsAbs(native) {
		abs := filepath.Clean(native)
		if info, err := os.Stat(abs); err == nil {
			return abs, info, true
		}
		return "", nil, false
	}

	candidates := []string{native}
	// Support git diff "a/path" and "b/path" prefixes when clicking diff output.
	if stripped, ok := strings.CutPrefix(cleanPath, "a/"); ok && stripped != "" {
		candidates = append(candidates, filepath.FromSlash(stripped))
	} else if stripped, ok := strings.CutPrefix(cleanPath, "b/"); ok && stripped != "" {
		candidates = append(candidates, filepath.FromSlash(stripped))
	}

	seenDirs := make(map[string]struct{}, len(searchDirs))
	for _, dir := range searchDirs {
		d := strings.TrimSpace(dir)
		if d == "" {
			continue
		}
		if _, dup := seenDirs[d]; dup {
			continue
		}
		seenDirs[d] = struct{}{}
		for _, cand := range candidates {
			full := filepath.Clean(filepath.Join(d, cand))
			if info, err := os.Stat(full); err == nil {
				return full, info, true
			}
		}
	}
	return "", nil, false
}

// RenderTerminalHoverPill renders a floating bottom-left link preview badge inside
// a Position(Relative) terminal container whenever the user Cmd/Ctrl-hovers a link.
func RenderTerminalHoverPill(p design.Palette, h *PTYHandle) {
	if h == nil || h.HoveredLink() == nil {
		return
	}
	sig := h.HoveredLink()
	myui.Show(func() bool { return sig.Get().Link != "" }, func() {
		myui.ButtonBase().
			Label("terminal-hover-link-pill").
			Style(
				style.Direction(style.Horizontal),
				style.Position(style.Absolute),
				style.Left(10),
				style.Bottom(8),
				style.MaxWidth(style.Percent(92)),
				style.Direction(style.Horizontal),
				style.Padding(3, 8, 3, 8),
				style.Gap(5),
				style.Align(style.Center),
				style.Radius(5),
				style.Background(p.Elevated),
				style.BorderWidth(1),
				style.BorderColor(p.LineStrong),
				style.Shadow(style.BoxShadow{X: 0, Y: 2, Blur: 8, Color: p.Float}),
				style.Cursor(style.CursorPointer),
				style.Hover(style.Background(p.Hover)),
				style.ZIndex(6),
			).
			OnClick(func() {
				if cur := sig.Peek(); cur.Link != "" {
					h.OpenLink(cur.Link)
				}
			}).
			Children(func() {
				shortcut := "Ctrl+Click"
				if runtime.GOOS == "darwin" {
					shortcut = "⌘ Click"
				}
				myui.Text(shortcut).Style(
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(10.5),
					style.FontWeight(design.FontWeightRegular),
					style.TextColor(p.Faint),
					style.NoShrink(true),
					style.SingleLine(true),
				)
				myui.Dynamic(func() {
					cur := sig.Get()
					if isTerminalImagePath(cur.Link) {
						design.Tag("IMG", design.TagToneNeutral, p)
					}
					design.EllipsisText(cur.Link,
						style.Shrink(1),
						style.MinWidth(0),
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(11),
						style.TextColor(p.Ink),
					)
				})
			})
	})
}

var (
	reTermQuotedImg = regexp.MustCompile(`(?i)["']([^"'\r\n]+\.(?:png|jpe?g|gif|webp|svg|bmp|ico))["']`)
	reTermPlainImg  = regexp.MustCompile(`(?i)((?:file://)?[^\s"'<>` + "`" + `()\[\]{},;，。；：！？、（）]+\.(?:png|jpe?g|gif|webp|svg|bmp|ico))`)
)

func isTerminalImagePath(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(s), "file://") {
		if p, _, _, ok := decodeTerminalFileURL(s); ok {
			s = p
		}
	}
	s, _, _ = splitTerminalPathLocation(s)
	switch strings.ToLower(filepath.Ext(s)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".bmp", ".ico", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

// ExtractTerminalImageLinks scans the trailing lines of terminal text for existing
// local image paths or file:// image URLs, returning up to limit deduplicated entries
// ordered from most recent to oldest.
func ExtractTerminalImageLinks(termText string, limit int, searchDirs ...string) []ResolvedTerminalFile {
	if strings.TrimSpace(termText) == "" {
		return nil
	}
	if limit <= 0 {
		limit = 4
	}
	lines := strings.Split(termText, "\n")
	if len(lines) > 40 {
		lines = lines[len(lines)-40:]
	}
	seen := make(map[string]bool, limit)
	out := make([]ResolvedTerminalFile, 0, limit)
	tryToken := func(tok string) {
		if len(out) >= limit {
			return
		}
		res, ok := ResolveTerminalFileLink(tok, searchDirs...)
		if !ok || res.IsDir || !isTerminalImagePath(res.AbsPath) {
			return
		}
		if seen[res.AbsPath] {
			return
		}
		seen[res.AbsPath] = true
		out = append(out, res)
	}
	for i := len(lines) - 1; i >= 0 && len(out) < limit; i-- {
		line := lines[i]
		if !strings.Contains(line, ".") {
			continue
		}
		for _, m := range slices.Backward(reTermQuotedImg.FindAllStringSubmatch(line, -1)) {
			if len(m) == 2 {
				tryToken(m[1])
			}
		}
		for _, m := range slices.Backward(reTermPlainImg.FindAllStringSubmatch(line, -1)) {
			if len(m) == 2 {
				tryToken(m[1])
			}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
