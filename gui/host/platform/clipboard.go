package platform

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
)

var (
	headlessClipMu    sync.Mutex
	headlessClipValue string
	headlessClipImage []byte
	headlessClipFiles []string
)

// ClipboardRead reads plain text from the OS clipboard (or headless fallback buffer).
func ClipboardRead() string {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		return headlessClipValue
	}
	return mygo.Clipboard.ReadText()
}

// ClipboardWrite writes plain text to the OS clipboard (or headless fallback buffer).
func ClipboardWrite(text string) {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		headlessClipValue = text
		headlessClipImage = nil
		headlessClipFiles = nil
		headlessClipMu.Unlock()
		return
	}
	mygo.Clipboard.WriteText(text)
}

// ClipboardReadImage reads a PNG image from the OS clipboard (or headless fallback buffer).
func ClipboardReadImage() []byte {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		if len(headlessClipImage) == 0 {
			return nil
		}
		return bytes.Clone(headlessClipImage)
	}
	return mygo.Clipboard.ReadImage()
}

// ClipboardWriteImage writes image bytes to the OS clipboard as PNG (auto-converting JPEG/GIF if needed).
func ClipboardWriteImage(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	pngBytes := ensurePNGBytes(data)
	if !IsAppRunning() {
		headlessClipMu.Lock()
		headlessClipImage = bytes.Clone(pngBytes)
		headlessClipValue = ""
		headlessClipFiles = nil
		headlessClipMu.Unlock()
		return nil
	}
	return mygo.Clipboard.WriteImage(pngBytes)
}

// ClipboardReadFiles reads local file paths from the OS clipboard (e.g. Finder Cmd+C).
func ClipboardReadFiles() []string {
	if !IsAppRunning() {
		headlessClipMu.Lock()
		defer headlessClipMu.Unlock()
		if len(headlessClipFiles) == 0 {
			return nil
		}
		out := make([]string, len(headlessClipFiles))
		copy(out, headlessClipFiles)
		return out
	}
	files, err := mygo.Clipboard.ReadFiles()
	if err != nil {
		return nil
	}
	return files
}

// SetHeadlessClipboardFiles sets file paths in the headless fallback clipboard for unit tests.
func SetHeadlessClipboardFiles(paths []string) {
	headlessClipMu.Lock()
	headlessClipFiles = append([]string(nil), paths...)
	headlessClipValue = ""
	headlessClipImage = nil
	headlessClipMu.Unlock()
}

// PastedImage is a decoded image payload obtained from the OS clipboard (raw PNG or copied image file).
type PastedImage struct {
	Name string
	Mime string
	Data []byte
}

// ClipboardReadPastedFiles returns local filesystem paths copied to the OS clipboard
// (e.g. Finder Cmd+C) when the paste action represents those files rather than ordinary text.
// Callers should prefer referencing local files/videos/folders by path instead of duplicating bytes.
func ClipboardReadPastedFiles(pastedText string) []string {
	files := ClipboardReadFiles()
	if len(files) == 0 {
		return nil
	}
	trimmedText := strings.TrimSpace(pastedText)
	if trimmedText != "" && !textMatchesCopiedFileNames(trimmedText, files) {
		return nil
	}
	out := make([]string, 0, len(files))
	for _, fp := range files {
		clean := strings.TrimSpace(fp)
		if clean != "" {
			out = append(out, clean)
		}
	}
	return out
}

// ClipboardReadPastedImages checks whether the current paste action carries clipboard image data
// (either Finder-copied image files or raw pasteboard image bytes like macOS screenshots / browser Copy Image).
// Normal plain-text pastes return nil so text editing is never intercepted.
func ClipboardReadPastedImages(pastedText string) []PastedImage {
	trimmedText := strings.TrimSpace(pastedText)

	// 1. Check Finder-copied local image files first (macOS often places filenames as plain text alongside file URLs).
	if files := ClipboardReadFiles(); len(files) > 0 {
		var imgPaths []string
		for _, fp := range files {
			if isClipboardImagePath(fp) {
				imgPaths = append(imgPaths, fp)
			}
		}
		if len(imgPaths) > 0 && (trimmedText == "" || textMatchesCopiedFileNames(trimmedText, imgPaths)) {
			var out []PastedImage
			for _, fp := range imgPaths {
				raw, err := os.ReadFile(fp)
				if err != nil || len(raw) == 0 {
					continue
				}
				mt := http.DetectContentType(raw)
				if !strings.HasPrefix(mt, "image/") {
					mt = inferImageMimeFromExt(fp)
				}
				out = append(out, PastedImage{
					Name: filepath.Base(fp),
					Mime: mt,
					Data: raw,
				})
			}
			if len(out) > 0 {
				return out
			}
		}
	}

	// 2. Check raw pasteboard image bytes (screenshots, browser "Copy Image", IM apps, Preview).
	// Some apps place an image URL or filename alongside the raw image bytes on macOS NSPasteboard.
	if trimmedText == "" || looksLikeImageCompanionText(trimmedText) {
		if raw := ClipboardReadImage(); len(raw) > 0 {
			mt := http.DetectContentType(raw)
			ext := ".png"
			if !strings.HasPrefix(mt, "image/") {
				mt = "image/png"
			} else if mt == "image/jpeg" {
				ext = ".jpg"
			} else if mt == "image/gif" {
				ext = ".gif"
			} else if mt == "image/webp" {
				ext = ".webp"
			}
			name := fmt.Sprintf("pasted-image-%s%s", time.Now().Format("150405"), ext)
			return []PastedImage{{Name: name, Mime: mt, Data: raw}}
		}
	}
	return nil
}

// SaveClipboardTempImage persists a pure-clipboard image payload into a local temporary
// staging directory (sweeping files older than 24h) and returns its absolute file path.
func SaveClipboardTempImage(name string, raw []byte) (string, error) {
	if len(raw) == 0 {
		return "", errors.New("empty clipboard image")
	}
	dir := filepath.Join(os.TempDir(), "vibevalley-clipboard")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Best-effort cleanup of stale clipboard staging files (>24h).
	cutoff := time.Now().Add(-24 * time.Hour)
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			if info, err := e.Info(); err == nil && info.ModTime().Before(cutoff) {
				_ = os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == string(filepath.Separator) {
		base = fmt.Sprintf("pasted-image-%d.png", time.Now().UnixMilli())
	}
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	dst := filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, time.Now().UnixNano()%1_000_000, ext))
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		return "", err
	}
	return dst, nil
}

// looksLikeImageCompanionText returns true when macOS apps (browsers, WeChat, Feishu, Preview)
// attach a single-line image URL or image filename alongside raw image bytes in the clipboard.
func looksLikeImageCompanionText(s string) bool {
	if s == "" || strings.ContainsAny(s, "\r\n") {
		return false
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "data:image/") {
		return true
	}
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "file://") {
		if strings.ContainsAny(s, " \t") {
			return false
		}
		return true
	}
	if !strings.ContainsAny(s, "\t") && isClipboardImagePath(s) {
		return true
	}
	return false
}

func isClipboardImagePath(fp string) bool {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(fp))) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff":
		return true
	default:
		return false
	}
}

func inferImageMimeFromExt(fp string) string {
	switch strings.ToLower(filepath.Ext(fp)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".bmp":
		return "image/bmp"
	default:
		return "image/png"
	}
}

func textMatchesCopiedFileNames(pastedText string, paths []string) bool {
	lines := strings.Split(strings.TrimSpace(pastedText), "\n")
	if len(lines) != len(paths) {
		return false
	}
	for i, line := range lines {
		l := strings.TrimSpace(line)
		p := strings.TrimSpace(paths[i])
		if l != p && l != filepath.Base(p) && l != "file://"+p {
			return false
		}
	}
	return true
}

func ensurePNGBytes(data []byte) []byte {
	// PNG magic header: 89 50 4E 47 0D 0A 1A 0A
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return data
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return data
	}
	return buf.Bytes()
}
