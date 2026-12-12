package media

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// MimeForFilename resolves a conservative MIME type from a filename extension.
func MimeForFilename(name string) string {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "png":
		return "image/png"
	case "jpg", "jpeg":
		return "image/jpeg"
	case "gif":
		return "image/gif"
	case "webp":
		return "image/webp"
	case "svg":
		return "image/svg+xml"
	case "mp3":
		return "audio/mpeg"
	case "wav":
		return "audio/wav"
	case "m4a":
		return "audio/mp4"
	case "flac":
		return "audio/flac"
	case "ogg":
		return "audio/ogg"
	case "mp4":
		return "video/mp4"
	case "mov":
		return "video/quicktime"
	case "webm":
		return "video/webm"
	case "pdf":
		return "application/pdf"
	case "txt":
		return "text/plain"
	case "md":
		return "text/markdown"
	case "csv":
		return "text/csv"
	case "json":
		return "application/json"
	case "html":
		return "text/html"
	default:
		return "application/octet-stream"
	}
}

// ReadConfinedWorkFile safely reads a regular file confined inside dir using os.OpenRoot,
// rejecting path traversal, symlinks escaping dir, non-regular files, and payloads > protocol.AttachmentMax.
func ReadConfinedWorkFile(dir, relPath string) ([]byte, string, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, "", libraryRefusedErr("no workspace directory available")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	absDir = filepath.Clean(absDir)
	canonRoot, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	canonRoot = filepath.Clean(canonRoot)

	root, err := os.OpenRoot(canonRoot)
	if err != nil {
		return nil, "", libraryRefusedErr("workspace directory is unreadable")
	}
	defer func() { _ = root.Close() }()

	rel, ok := resolveWorkFileRel(absDir, canonRoot, strings.TrimSpace(relPath))
	if !ok {
		return nil, "", libraryRefusedErr("path escapes workspace directory")
	}

	f, err := root.Open(rel)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, "", libraryRefusedErr("workspace file not found")
		}
		if strings.Contains(err.Error(), "escapes from parent") {
			return nil, "", libraryRefusedErr("path escapes workspace directory")
		}
		return nil, "", libraryRefusedErr("failed to read workspace file")
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, "", libraryRefusedErr("target is not a regular file")
	}
	if info.Size() > protocol.AttachmentMax {
		return nil, "", libraryRefusedErr(fmt.Sprintf("file exceeds %d MB limit", protocol.AttachmentMax/1024/1024))
	}
	data, err := io.ReadAll(io.LimitReader(f, protocol.AttachmentMax+1))
	if err != nil {
		return nil, "", libraryRefusedErr("failed to read workspace file")
	}
	if int64(len(data)) > protocol.AttachmentMax {
		return nil, "", libraryRefusedErr(fmt.Sprintf("file exceeds %d MB limit", protocol.AttachmentMax/1024/1024))
	}
	return data, filepath.Base(rel), nil
}

func resolveWorkFileRel(absRoot, canonRoot, target string) (string, bool) {
	if target == "" {
		return "", false
	}
	if filepath.IsAbs(target) {
		cleaned := filepath.Clean(target)
		if rel, ok := workRelInside(absRoot, cleaned); ok {
			return rel, true
		}
		if canonRoot != absRoot {
			if rel, ok := workRelInside(canonRoot, cleaned); ok {
				return rel, true
			}
		}
		canonCandidate := canonicalizeWorkPrefix(cleaned)
		return workRelInside(canonRoot, canonCandidate)
	}
	cleaned := filepath.Clean(target)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) || filepath.IsAbs(cleaned) {
		return "", false
	}
	return cleaned, true
}

func workRelInside(root, target string) (string, bool) {
	prefix := root + string(filepath.Separator)
	if !strings.HasPrefix(target, prefix) {
		return "", false
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

func canonicalizeWorkPrefix(p string) string {
	cur := filepath.Clean(p)
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			out := filepath.Clean(resolved)
			for _, seg := range slices.Backward(tail) {
				out = filepath.Join(out, seg)
			}
			return filepath.Clean(out)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(p)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}
