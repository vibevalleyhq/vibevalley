package rich

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
	"vibevalley.dev/vibevalley/kit/ui/components"
)

const (
	maxPreviewW          float32 = 288.0
	maxPreviewH          float32 = 184.0
	minPreviewW          float32 = 72.0
	minPreviewH          float32 = 72.0
	maxSnippetReadBytes  int64   = 65_536
	maxSnippetLines      int     = 8
	maxSnippetCharsLine  int     = 68
	maxDirEntriesCount   int     = 100
	imageHeaderProbeSize int64   = 65_536
)

// FilePreviewKind classifies a local file link by broad content category.
type FilePreviewKind uint8

const (
	FilePreviewImage FilePreviewKind = iota
	FilePreviewCode
	FilePreviewAudio
	FilePreviewVideo
	FilePreviewDocument
	FilePreviewOther
)

// FilePreviewKindFromExtension maps a file extension (with or without leading dot) to FilePreviewKind.
func FilePreviewKindFromExtension(ext string) FilePreviewKind {
	clean := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	switch clean {
	case "png", "jpg", "jpeg", "webp", "gif", "bmp", "ico", "avif", "tif", "tiff":
		return FilePreviewImage
	case "rs", "ts", "tsx", "js", "jsx", "mjs", "cjs", "py", "go", "swift",
		"c", "h", "cc", "cpp", "hpp", "java", "kt", "rb", "sh", "bash", "zsh", "fish",
		"sql", "css", "scss", "html", "htm", "xml", "svg", "json", "jsonc", "jsonl",
		"toml", "yaml", "yml", "md", "mdx", "txt", "log", "diff", "patch", "just",
		"wgsl", "glsl", "ini", "cfg", "conf", "env":
		return FilePreviewCode
	case "mp3", "wav", "m4a", "ogg", "flac", "aac", "aiff":
		return FilePreviewAudio
	case "mp4", "mov", "webm", "mkv", "avi", "m4v":
		return FilePreviewVideo
	case "pdf":
		return FilePreviewDocument
	default:
		return FilePreviewOther
	}
}

// BadgeLabel returns the short uppercase badge tag for k.
func (k FilePreviewKind) BadgeLabel() string {
	switch k {
	case FilePreviewImage:
		return "IMG"
	case FilePreviewCode:
		return "CODE"
	case FilePreviewAudio:
		return "AUDIO"
	case FilePreviewVideo:
		return "VIDEO"
	case FilePreviewDocument:
		return "PDF"
	default:
		return "FILE"
	}
}

// ParsedFileURL is a decoded local file:// URL or file:line:col reference.
type ParsedFileURL struct {
	RawURL    string
	Path      string
	LineStart *uint32
	LineEnd   *uint32
	Col       *uint32
	Kind      FilePreviewKind
}

// FileName returns the base file name of p.Path.
func (p ParsedFileURL) FileName() string {
	if p.Path == "" {
		return ""
	}
	norm := strings.ReplaceAll(p.Path, "\\", "/")
	base := path.Base(norm)
	if base == "." || base == "/" || base == "" {
		return p.Path
	}
	return base
}

// LineBadge formats the optional line anchor as "L12" or "L12–24".
func (p ParsedFileURL) LineBadge() string {
	if p.LineStart == nil {
		return ""
	}
	if p.LineEnd != nil && *p.LineEnd > *p.LineStart {
		return fmt.Sprintf("L%d–%d", *p.LineStart, *p.LineEnd)
	}
	return fmt.Sprintf("L%d", *p.LineStart)
}

// ShortDir returns a middle-truncated parent directory path with $HOME shortened to "~".
func (p ParsedFileURL) ShortDir() string {
	norm := strings.ReplaceAll(p.Path, "\\", "/")
	parent := path.Dir(norm)
	if parent == "." || parent == norm {
		return ""
	}
	shortened := parent
	if home := os.Getenv("HOME"); home != "" {
		homeNorm := strings.ReplaceAll(home, "\\", "/")
		if after, ok := strings.CutPrefix(parent, homeNorm); ok {
			rest := after
			if rest == "" {
				shortened = "~"
			} else if strings.HasPrefix(rest, "/") {
				shortened = "~" + rest
			}
		}
	}
	return truncateMiddle(shortened, 46)
}

// DefaultInlineLabel returns the default inline link label (e.g. "lib.rs (L12–24)").
func (p ParsedFileURL) DefaultInlineLabel() string {
	name := p.FileName()
	if badge := p.LineBadge(); badge != "" {
		return fmt.Sprintf("%s (%s)", name, badge)
	}
	return name
}

// FileHoverSnapshotKind discriminates the lazy disk-inspection result for a file link.
type FileHoverSnapshotKind uint8

const (
	SnapshotMissing FileHoverSnapshotKind = iota
	SnapshotImage
	SnapshotTextSnippet
	SnapshotDirectory
	SnapshotFile
)

// SnippetLine is one numbered preview line inside a SnapshotTextSnippet.
type SnippetLine struct {
	Number      uint32
	Text        string
	Highlighted bool
}

// FileHoverSnapshot is the result of lazily inspecting a local path when hovered.
type FileHoverSnapshot struct {
	Kind          FileHoverSnapshotKind
	URI           string
	NaturalWidth  float32
	NaturalHeight float32
	HasNatural    bool
	Bytes         uint64
	Ext           string
	FileKind      FilePreviewKind
	Lines         []SnippetLine
	DirEntries    int
	DirCapped     bool
}

// SplitTrailingURLPunct splits trailing sentence punctuation off a bare file:// URL match
// while preserving balanced closing parentheses and brackets.
func SplitTrailingURLPunct(raw string) (string, string) {
	end := len(raw)
	for end > len("file://") {
		r, size := utf8.DecodeLastRuneInString(raw[:end])
		if r == utf8.RuneError && size == 0 {
			break
		}
		if !isTrailingURLPunct(r) {
			break
		}
		if r == ')' && strings.Count(raw[:end], "(") >= strings.Count(raw[:end], ")") {
			break
		}
		if r == ']' && strings.Count(raw[:end], "[") >= strings.Count(raw[:end], "]") {
			break
		}
		end -= size
	}
	return raw[:end], raw[end:]
}

func isTrailingURLPunct(r rune) bool {
	switch r {
	case '.', ',', ';', ':', '!', '?', ')', ']', '}', '。', '，', '；', '！', '？', '）', '》', '」':
		return true
	default:
		return false
	}
}

// ParseFileURL parses a local `file:///path/to/file.png`, `file://localhost/...`,
// or Windows `file:///C:/path` URL with optional `:line[:col]` or `#L10-L20` anchor.
func ParseFileURL(rawURL string) (ParsedFileURL, bool) {
	trimmed := strings.TrimSpace(rawURL)
	if len(trimmed) <= len("file://") || !equalFoldASCII(trimmed[:7], "file://") {
		return ParsedFileURL{}, false
	}
	afterScheme := trimmed[7:]
	afterHost := afterScheme
	if len(afterScheme) >= len("localhost/") && equalFoldASCII(afterScheme[:10], "localhost/") {
		afterHost = afterScheme[len("localhost"):]
	}

	beforeFrag, frag, hasFrag := strings.Cut(afterHost, "#")
	beforeQuery, _, _ := strings.Cut(beforeFrag, "?")

	rawPath, lineStart, lineEnd, col := stripColonLineColSuffix(beforeQuery)
	if hasFrag {
		if ls, le, ok := parseHashLineRange(frag); ok {
			lineStart = &ls
			lineEnd = le
			col = nil
		}
	}

	decoded := percentDecodeLossy(rawPath)
	if len(decoded) >= 3 && decoded[0] == '/' && isASCIILetter(decoded[1]) && decoded[2] == ':' {
		decoded = decoded[1:]
	}
	if !isAbsoluteFilePath(decoded) {
		return ParsedFileURL{}, false
	}

	ext := strings.TrimPrefix(path.Ext(strings.ReplaceAll(decoded, "\\", "/")), ".")
	kind := FilePreviewKindFromExtension(ext)

	return ParsedFileURL{
		RawURL:    trimmed,
		Path:      decoded,
		LineStart: lineStart,
		LineEnd:   lineEnd,
		Col:       col,
		Kind:      kind,
	}, true
}

// ParseFilePathRef parses a path reference with optional `:line[:col]` or `#L10-L20` suffix
// (for example `internal/rich/markdown.go:42:7` or `/tmp/demo.rs#L3-L8`).
func ParseFilePathRef(raw string) (ParsedFileURL, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ParsedFileURL{}, false
	}
	if strings.HasPrefix(strings.ToLower(trimmed), "file://") {
		return ParseFileURL(trimmed)
	}
	if strings.Contains(trimmed, "://") {
		return ParsedFileURL{}, false
	}
	beforeFrag, frag, hasFrag := strings.Cut(trimmed, "#")
	rawPath, lineStart, lineEnd, col := stripColonLineColSuffix(beforeFrag)
	if hasFrag {
		if ls, le, ok := parseHashLineRange(frag); ok {
			lineStart = &ls
			lineEnd = le
			col = nil
		}
	}
	if rawPath == "" {
		return ParsedFileURL{}, false
	}
	ext := strings.TrimPrefix(path.Ext(strings.ReplaceAll(rawPath, "\\", "/")), ".")
	return ParsedFileURL{
		RawURL:    trimmed,
		Path:      rawPath,
		LineStart: lineStart,
		LineEnd:   lineEnd,
		Col:       col,
		Kind:      FilePreviewKindFromExtension(ext),
	}, true
}

func isAbsoluteFilePath(p string) bool {
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) >= 3 && isASCIILetter(p[0]) && p[1] == ':' && (p[2] == '/' || p[2] == '\\') {
		return true
	}
	return false
}

func isASCIILetter(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func percentDecodeLossy(s string) string {
	if !strings.ContainsRune(s, '%') {
		return s
	}
	if decoded, err := url.PathUnescape(s); err == nil {
		return decoded
	}
	return s
}

func parseHashLineRange(frag string) (uint32, *uint32, bool) {
	f := strings.TrimSpace(frag)
	if len(f) < 2 || (f[0] != 'L' && f[0] != 'l') {
		return 0, nil, false
	}
	rest := f[1:]
	if a, b, ok := strings.Cut(rest, "-"); ok {
		start, ok := parseLeadingUint32(a)
		if !ok {
			return 0, nil, false
		}
		bClean := strings.TrimPrefix(strings.TrimPrefix(b, "L"), "l")
		if end, ok := parseLeadingUint32(bClean); ok && end >= start {
			return start, &end, true
		}
		return start, nil, true
	}
	start, ok := parseLeadingUint32(rest)
	if !ok {
		return 0, nil, false
	}
	return start, nil, true
}

func parseLeadingUint32(s string) (uint32, bool) {
	end := 0
	for end < len(s) && s[end] >= '0' && s[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	v, err := strconv.ParseUint(s[:end], 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(v), true
}

func stripColonLineColSuffix(raw string) (string, *uint32, *uint32, *uint32) {
	idx := strings.LastIndexByte(raw, ':')
	if idx <= 0 {
		return raw, nil, nil, nil
	}
	n1, err := strconv.ParseUint(raw[idx+1:], 10, 32)
	if err != nil || n1 == 0 {
		return raw, nil, nil, nil
	}
	prefix := raw[:idx]
	if idx2 := strings.LastIndexByte(prefix, ':'); idx2 > 0 {
		if n0, err2 := strconv.ParseUint(prefix[idx2+1:], 10, 32); err2 == nil && n0 > 0 {
			line := uint32(n0)
			col := uint32(n1)
			return prefix[:idx2], &line, nil, &col
		}
	}
	line := uint32(n1)
	return prefix, &line, nil, nil
}

// ReadLocalImageDimensions probes raster image header dimensions without full pixel decoding.
func ReadLocalImageDimensions(filePath string) (float32, float32, bool) {
	f, err := os.Open(filePath)
	if err != nil {
		return 0, 0, false
	}
	defer f.Close()

	var header bytes.Buffer
	if _, err := io.CopyN(&header, f, imageHeaderProbeSize); err != nil && err != io.EOF {
		return 0, 0, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(header.Bytes()))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return float32(cfg.Width), float32(cfg.Height), true
}

// InspectFilePreview lazily inspects parsed.Path for hover preview card rendering.
func InspectFilePreview(parsed ParsedFileURL) FileHoverSnapshot {
	info, err := os.Stat(parsed.Path)
	if err != nil {
		return FileHoverSnapshot{Kind: SnapshotMissing}
	}
	if info.IsDir() {
		entries, _ := os.ReadDir(parsed.Path)
		count := len(entries)
		capped := false
		if count >= maxDirEntriesCount {
			count = maxDirEntriesCount
			capped = true
		}
		return FileHoverSnapshot{
			Kind:       SnapshotDirectory,
			DirEntries: count,
			DirCapped:  capped,
		}
	}

	sizeBytes := uint64(max(0, info.Size()))
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(parsed.Path), "."))

	switch parsed.Kind {
	case FilePreviewImage:
		w, h, ok := ReadLocalImageDimensions(parsed.Path)
		return FileHoverSnapshot{
			Kind:          SnapshotImage,
			URI:           parsed.Path,
			NaturalWidth:  w,
			NaturalHeight: h,
			HasNatural:    ok,
			Bytes:         sizeBytes,
			Ext:           ext,
			FileKind:      FilePreviewImage,
		}
	case FilePreviewCode:
		if lines := readTextSnippet(parsed.Path, parsed.LineStart, parsed.LineEnd); len(lines) > 0 {
			return FileHoverSnapshot{
				Kind:     SnapshotTextSnippet,
				Lines:    lines,
				Bytes:    sizeBytes,
				Ext:      ext,
				FileKind: FilePreviewCode,
			}
		}
		return FileHoverSnapshot{
			Kind:     SnapshotFile,
			Bytes:    sizeBytes,
			FileKind: parsed.Kind,
			Ext:      ext,
		}
	default:
		return FileHoverSnapshot{
			Kind:     SnapshotFile,
			Bytes:    sizeBytes,
			FileKind: parsed.Kind,
			Ext:      ext,
		}
	}
}

func readTextSnippet(filePath string, lineStart, lineEnd *uint32) []SnippetLine {
	f, err := os.Open(filePath)
	if err != nil {
		return nil
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxSnippetReadBytes))
	if err != nil || len(buf) == 0 || bytes.IndexByte(buf, 0) >= 0 || !utf8.Valid(buf) {
		return nil
	}

	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	allLines := strings.Split(text, "\n")
	if len(allLines) == 0 {
		return nil
	}

	targetStart := 1
	targetEnd := 0
	startIdx := 0
	if lineStart != nil {
		targetStart = max(1, int(*lineStart))
		if lineEnd != nil {
			targetEnd = int(*lineEnd)
		} else {
			targetEnd = targetStart
		}
		startIdx = min(max(0, targetStart-2), len(allLines)-1)
	}
	endIdx := min(startIdx+maxSnippetLines, len(allLines))

	out := make([]SnippetLine, 0, endIdx-startIdx)
	for offset, rawLine := range allLines[startIdx:endIdx] {
		lineNo := uint32(startIdx + offset + 1)
		highlighted := lineStart != nil && int(lineNo) >= targetStart && int(lineNo) <= max(targetEnd, targetStart)
		out = append(out, SnippetLine{
			Number:      lineNo,
			Text:        truncateLine(rawLine, maxSnippetCharsLine),
			Highlighted: highlighted,
		})
	}
	return out
}

// ClampPreviewSize computes a preview box (width, height) in DIPs fitting within the
// hover card without upscaling small images.
func ClampPreviewSize(nw, nh float32, hasNatural bool) (float32, float32) {
	if !hasNatural || nw <= 0 || nh <= 0 {
		return 240, 144
	}
	scale := min(min(maxPreviewW/nw, maxPreviewH/nh), float32(1.0))
	w := clampFloat32(nw*scale, min(minPreviewW, nw), maxPreviewW)
	h := clampFloat32(nh*scale, min(minPreviewH, nh), maxPreviewH)
	return float32(math.Round(float64(w))), float32(math.Round(float64(h)))
}

func clampFloat32(v, lo, hi float32) float32 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// FormatBytes formats byte sizes cleanly ("420 B", "42.5 KB", "1.8 MB").
func FormatBytes(n uint64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024.0)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024.0*1024.0))
	}
}

func truncateLine(line string, maxChars int) string {
	expanded := strings.ReplaceAll(line, "\t", "  ")
	runes := []rune(expanded)
	if len(runes) <= maxChars {
		return expanded
	}
	if maxChars <= 1 {
		return "…"
	}
	return string(runes[:maxChars-1]) + "…"
}

func truncateMiddle(s string, maxChars int) string {
	runes := []rune(s)
	total := len(runes)
	if total <= maxChars || maxChars < 6 {
		return s
	}
	keepHead := (maxChars - 1) / 3
	keepTail := maxChars - 1 - keepHead
	return string(runes[:keepHead]) + "…" + string(runes[total-keepTail:])
}

// RenderFileLink renders an interactive inline file link with a rich hover preview card and click callback.
func RenderFileLink(
	p components.Palette,
	parsed ParsedFileURL,
	explicitLabel string,
	onOpen func(rawURL string),
) myui.Element {
	display := strings.TrimSpace(explicitLabel)
	if display == "" || strings.HasPrefix(strings.ToLower(display), "file://") {
		display = parsed.DefaultInlineLabel()
	}

	el := myui.ButtonBase().Style(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(4),
		style.PaddingX(3),
		style.PaddingY(1),
		style.Radius(components.DefaultRadii.XS),
		style.Cursor(style.CursorPointer),
		style.Hover(style.Background(p.Hover)),
	).Label(display)

	if onOpen != nil {
		u := parsed.RawURL
		el = el.OnClick(func() {
			onOpen(u)
		})
	}
	attachFileLinkPreviewCard(el, p, parsed, onOpen)

	return el.Children(func() {
		if parsed.Kind == FilePreviewImage {
			components.Icon("image", 12, p.Muted)
		}
		myui.Text(display).Style(
			style.Font(components.DefaultTypography.Sans),
			style.FontSize(components.DefaultTypography.SizeSM.Size),
			style.TextColor(p.Ink),
			style.Underline(true),
			style.DecorationColor(p.Ink.Alpha(0.45)),
			style.NoWrap(true),
		)
	})
}

// RenderFileHoverCard renders an elevated preview card for an inspected local file snapshot.
func RenderFileHoverCard(p components.Palette, parsed ParsedFileURL, snap FileHoverSnapshot) myui.Element {
	var imgEntry cachedLocalImage
	var imgOK bool
	if snap.Kind == SnapshotImage || parsed.Kind == FilePreviewImage {
		imgEntry, imgOK = getLocalImgCache().Get(localImgCacheKey{rawSrc: parsed.Path})
	}
	return renderFileHoverCardBody(p, parsed, snap, imgEntry, imgOK, nil)
}

func renderFileHoverCardBody(
	p components.Palette,
	parsed ParsedFileURL,
	snap FileHoverSnapshot,
	imgEntry cachedLocalImage,
	imgOK bool,
	onOpen func(),
) myui.Element {
	fileName := parsed.FileName()
	shortDir := parsed.ShortDir()

	return myui.Column().
		Label("file-hover-card").
		Style(
			style.Gap(6),
			style.Padding(8),
			style.MaxWidth(316),
			style.Radius(10),
			style.Background(p.Elevated),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 18, Color: p.Float}),
		).
		Children(func() {
			switch snap.Kind {
			case SnapshotImage:
				meta := ""
				if snap.Bytes > 0 {
					meta = FormatBytes(snap.Bytes)
				}
				nw, nh, hasDims := snap.NaturalWidth, snap.NaturalHeight, snap.HasNatural
				if !hasDims && imgOK && imgEntry.hasDims {
					nw, nh, hasDims = imgEntry.w, imgEntry.h, true
				}
				if hasDims {
					if meta != "" {
						meta = fmt.Sprintf("%d×%d · %s", int(nw), int(nh), meta)
					} else {
						meta = fmt.Sprintf("%d×%d", int(nw), int(nh))
					}
				}
				renderFileCardHeader(p, fileName, "IMG", meta)
				renderFileHoverImageStage(p, snap, imgEntry, imgOK, onOpen)
			case SnapshotTextSnippet:
				badge := "TEXT"
				if snap.Ext != "" {
					badge = strings.ToUpper(snap.Ext)
				}
				meta := FormatBytes(snap.Bytes)
				if lb := parsed.LineBadge(); lb != "" {
					meta = fmt.Sprintf("%s · %s", lb, meta)
				}
				renderFileCardHeader(p, fileName, badge, meta)
				myui.Column().Style(
					style.Gap(2),
					style.PaddingX(8),
					style.PaddingY(6),
					style.Radius(6),
					style.Background(p.CodeBg),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).Children(func() {
					for _, ln := range snap.Lines {
						attrs := []style.Attr{
							style.Gap(8),
							style.Align(style.Center),
							style.PaddingX(3),
							style.Radius(3),
						}
						if ln.Highlighted {
							attrs = append(attrs, style.Background(p.Hover))
						}
						myui.Row().Style(attrs...).Children(func() {
							myui.Textf("%3d", ln.Number).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.NoWrap(true),
							)
							myui.Text(ln.Text).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Ink),
								style.NoWrap(true),
							)
						})
					}
				})
			case SnapshotDirectory:
				count := fmt.Sprintf("%d items", snap.DirEntries)
				if snap.DirCapped {
					count = fmt.Sprintf("%d+ items", snap.DirEntries)
				} else if snap.DirEntries == 1 {
					count = "1 item"
				}
				renderFileCardHeader(p, fileName, "DIR", count)
			case SnapshotFile:
				badge := snap.FileKind.BadgeLabel()
				if snap.Ext != "" {
					badge = strings.ToUpper(snap.Ext)
				}
				renderFileCardHeader(p, fileName, badge, FormatBytes(snap.Bytes))
			default:
				renderFileCardHeader(p, fileName, "MISSING", "")
			}

			if shortDir != "" {
				myui.Text(shortDir).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(10.5),
					style.TextColor(p.Faint),
					style.NoWrap(true),
				)
			}
		})
}

func renderFileCardHeader(p components.Palette, fileName, badge, meta string) {
	myui.Row().Style(
		style.Gap(8),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
	).Children(func() {
		myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
			myui.Box().Style(
				style.PaddingX(5),
				style.PaddingY(1),
				style.Radius(4),
				style.Background(p.Side),
				style.BorderWidth(1),
				style.BorderColor(p.Line),
			).Children(func() {
				myui.Text(badge).Style(
					style.Font(components.DefaultTypography.Mono),
					style.FontSize(9.5),
					style.FontWeight(600),
					style.TextColor(p.Muted),
					style.NoWrap(true),
				)
			})
			myui.Text(truncateMiddle(fileName, 26)).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(12),
				style.FontWeight(500),
				style.TextColor(p.Ink),
				style.NoWrap(true),
			)
		})
		if meta != "" {
			myui.Text(meta).Style(
				style.Font(components.DefaultTypography.Sans),
				style.FontSize(11),
				style.TextColor(p.Muted),
				style.NoWrap(true),
			)
		}
	})
}
