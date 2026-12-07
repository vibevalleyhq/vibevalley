package vfs

import (
	"bytes"
	"encoding/binary"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

const sniffBytes = 8192

var imageExtensions = []string{
	"png", "jpg", "jpeg", "gif", "webp", "bmp", "ico", "icns",
	"tif", "tiff", "heic", "heif", "avif", "svg",
}

var supportedLanguages = []string{
	"rust",
	"typescript",
	"tsx",
	"javascript",
	"json",
	"toml",
	"yaml",
	"markdown",
	"python",
	"go",
	"bash",
	"html",
	"css",
	"c",
	"cpp",
	"zig",
	"swift",
}

// SupportedLanguages returns the canonical list of supported highlight language names.
func SupportedLanguages() []string {
	return slices.Clone(supportedLanguages)
}

// LanguageFromPath resolves a canonical Language from a file's name or extension.
func LanguageFromPath(path string) (Language, bool) {
	if path == "" {
		return "", false
	}
	name := filepath.Base(path)
	switch name {
	case "Cargo.lock", "Pipfile", "poetry.lock", "uv.lock":
		return "toml", true
	case ".bashrc", ".bash_profile", ".bash_aliases", ".zshrc", ".zshenv", ".zprofile", ".profile", ".envrc", "PKGBUILD":
		return "bash", true
	case ".babelrc", ".eslintrc", ".prettierrc", "composer.lock", "flake.lock":
		return "json", true
	case ".clang-format", ".clang-tidy":
		return "yaml", true
	}
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(name)), ".")
	if ext == "" {
		return "", false
	}
	switch ext {
	case "rs":
		return "rust", true
	case "ts", "mts", "cts":
		return "typescript", true
	case "tsx":
		return "tsx", true
	case "js", "mjs", "cjs", "jsx":
		return "javascript", true
	case "json", "jsonc", "json5", "geojson", "webmanifest", "ipynb":
		return "json", true
	case "toml":
		return "toml", true
	case "yaml", "yml":
		return "yaml", true
	case "md", "markdown", "mdown", "mkd":
		return "markdown", true
	case "py", "pyi", "pyw":
		return "python", true
	case "go":
		return "go", true
	case "sh", "bash", "zsh", "ksh", "command":
		return "bash", true
	case "html", "htm", "xhtml":
		return "html", true
	case "css":
		return "css", true
	case "c", "h":
		return "c", true
	case "cc", "cpp", "cxx", "c++", "hh", "hpp", "hxx", "h++", "ipp", "inl", "mm":
		return "cpp", true
	case "zig", "zon":
		return "zig", true
	case "swift":
		return "swift", true
	default:
		return "", false
	}
}

func languageFromShebang(text string) (Language, bool) {
	firstLine, _, _ := strings.Cut(text, "\n")
	rest, ok := strings.CutPrefix(firstLine, "#!")
	if !ok {
		return "", false
	}
	words := strings.Fields(rest)
	if len(words) == 0 {
		return "", false
	}
	prog := words[0]
	if idx := strings.LastIndexByte(prog, '/'); idx >= 0 {
		prog = prog[idx+1:]
	}
	if prog == "env" {
		found := ""
		for _, w := range words[1:] {
			if !strings.HasPrefix(w, "-") && !strings.Contains(w, "=") {
				found = w
				break
			}
		}
		if found == "" {
			return "", false
		}
		prog = found
	}
	prog = strings.TrimRight(prog, "0123456789.")
	switch prog {
	case "sh", "bash", "zsh", "dash", "ksh":
		return "bash", true
	case "python", "pypy":
		return "python", true
	case "node", "nodejs", "bun", "deno":
		return "javascript", true
	case "swift":
		return "swift", true
	default:
		return "", false
	}
}

func isImagePath(path string) bool {
	ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(path)), ".")
	return ext != "" && slices.Contains(imageExtensions, ext)
}

func decodeUTF16(data []byte, littleEndian bool) string {
	n := len(data) / 2
	units := make([]uint16, n)
	for i := range n {
		if littleEndian {
			units[i] = binary.LittleEndian.Uint16(data[i*2 : i*2+2])
		} else {
			units[i] = binary.BigEndian.Uint16(data[i*2 : i*2+2])
		}
	}
	return string(utf16.Decode(units))
}

func decodeLossyUTF8(data []byte) string {
	if utf8.Valid(data) {
		return string(data)
	}
	var b strings.Builder
	b.Grow(len(data))
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		b.WriteRune(r)
		data = data[size:]
	}
	return b.String()
}

// LoadFile classifies and safely loads a file up to maxBytes.
// Images (by extension, including SVG) are not read from disk.
// Binary sniffing runs before the size check so huge binaries report ContentBinary.
func LoadFile(path string, maxBytes uint64) (FileContent, error) {
	st, err := os.Stat(path)
	if err != nil {
		return FileContent{}, ioErr(path, err)
	}
	if st.IsDir() {
		return FileContent{}, ioErr(path, "is a directory")
	}
	if isImagePath(path) {
		return FileContent{Kind: ContentImage, Path: path}, nil
	}

	size := uint64(st.Size())
	f, err := os.Open(path)
	if err != nil {
		return FileContent{}, ioErr(path, err)
	}
	defer f.Close()

	headLen := min(size, uint64(sniffBytes))
	head := make([]byte, headLen)
	n, err := io.ReadFull(f, head)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return FileContent{}, ioErr(path, err)
	}
	head = head[:n]

	var utf16Mode int // 0 = not UTF-16, 1 = LE, 2 = BE
	if len(head) >= 2 {
		if head[0] == 0xFF && head[1] == 0xFE {
			utf16Mode = 1
		} else if head[0] == 0xFE && head[1] == 0xFF {
			utf16Mode = 2
		}
	}

	if utf16Mode == 0 && bytes.IndexByte(head, 0) >= 0 {
		return FileContent{Kind: ContentBinary, Size: size}, nil
	}
	if size > maxBytes {
		return FileContent{Kind: ContentTooLarge, Size: size}, nil
	}

	remaining := uint64(0)
	if maxBytes > uint64(len(head)) {
		remaining = maxBytes - uint64(len(head))
	}
	tail, err := io.ReadAll(io.LimitReader(f, int64(remaining)))
	if err != nil {
		return FileContent{}, ioErr(path, err)
	}
	all := append(head, tail...)

	var text string
	switch utf16Mode {
	case 1:
		text = decodeUTF16(all[2:], true)
	case 2:
		text = decodeUTF16(all[2:], false)
	default:
		body := bytes.TrimPrefix(all, []byte{0xEF, 0xBB, 0xBF})
		text = decodeLossyUTF8(body)
	}

	lang, ok := LanguageFromPath(path)
	if !ok {
		lang, _ = languageFromShebang(text)
	}
	return FileContent{
		Kind:     ContentText,
		Text:     text,
		Language: lang,
		Size:     size,
	}, nil
}
