package note

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf16"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	// ManifestFile is the canonical manifest filename at the root of a note directory.
	ManifestFile = "manifest.json"
	// StructureDir holds structured content files (Markdown, JSON, HTML, CSS, JS, Mermaid).
	StructureDir = "structure"
	// AssetDir holds media and binary/raw assets referenced via `asset/<name>`.
	AssetDir = "asset"

	// StructureFileMaxBytes is the maximum byte size for a single file inside `structure/`.
	StructureFileMaxBytes = 2 * 1024 * 1024
	// AssetFileMaxBytes is the maximum byte size for a single file inside `asset/`.
	AssetFileMaxBytes = 32 * 1024 * 1024
	// FileMaxCount is the maximum file count within one note directory.
	FileMaxCount = 500
	// PathMaxLen is the maximum UTF-16 code-unit length for a relative note path.
	PathMaxLen = 240
)

// NotePathZone identifies the logical zone inside `<storage>/note/<id>/`.
type NotePathZone string

const (
	NotePathZoneManifest  NotePathZone = "manifest"
	NotePathZoneStructure NotePathZone = "structure"
	NotePathZoneAsset     NotePathZone = "asset"
)

// MaxBytes returns the per-file size limit for this zone.
func (z NotePathZone) MaxBytes() int {
	switch z {
	case NotePathZoneAsset:
		return AssetFileMaxBytes
	default:
		return StructureFileMaxBytes
	}
}

func utf16Len(s string) int {
	return len(utf16.Encode([]rune(s)))
}

func hasControlChar(s string) bool {
	for _, r := range s {
		if r <= 0x1f || r == 0x7f {
			return true
		}
	}
	return false
}

func hasWindowsDrive(s string) bool {
	if len(s) < 2 {
		return false
	}
	c := s[0]
	return ((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')) && s[1] == ':'
}

func validateRelativeSegments(path string) error {
	if path == "" {
		return invalidInputErr("empty path", nil)
	}
	if utf16Len(path) > PathMaxLen {
		return invalidInputErr(fmt.Sprintf("path exceeds %d characters", PathMaxLen), nil)
	}
	if hasControlChar(path) {
		return invalidInputErr("path contains control characters", nil)
	}
	if strings.ContainsRune(path, '\\') {
		return invalidInputErr("use forward slashes (/)", nil)
	}
	if hasWindowsDrive(path) || strings.HasPrefix(path, "/") || strings.HasSuffix(path, "/") {
		return invalidInputErr("path must be relative without leading or trailing /", nil)
	}
	for _, seg := range strings.Split(path, "/") {
		if seg == "" {
			return invalidInputErr("path contains empty segment (//)", nil)
		}
		if seg == "." || seg == ".." {
			return invalidInputErr("dot path segments (. or ..) are not allowed", nil)
		}
	}
	return nil
}

// ValidateNotePath validates a relative file path inside `<storage>/note/<id>/`.
// Only `manifest.json`, `structure/<rel>`, and `asset/<rel>` are permitted.
func ValidateNotePath(path string) (NotePathZone, error) {
	if err := validateRelativeSegments(path); err != nil {
		return "", err
	}
	if path == ManifestFile {
		return NotePathZoneManifest, nil
	}
	if rest, ok := strings.CutPrefix(path, "structure/"); ok && rest != "" {
		return NotePathZoneStructure, nil
	}
	if rest, ok := strings.CutPrefix(path, "asset/"); ok && rest != "" {
		return NotePathZoneAsset, nil
	}
	return "", invalidInputErr("path must be manifest.json or under structure/ or asset/", nil)
}

// ValidateDeletablePath validates a relative path that may be deleted (`structure/*` or `asset/*`; never `manifest.json`).
func ValidateDeletablePath(path string) (NotePathZone, error) {
	zone, err := ValidateNotePath(path)
	if err != nil {
		return "", err
	}
	if zone == NotePathZoneManifest {
		return "", invalidInputErr("manifest.json cannot be deleted", nil)
	}
	return zone, nil
}

// ValidatePrefix validates an optional directory prefix filter passed to `note.file.list`.
func ValidatePrefix(prefix string) error {
	if prefix == "" {
		return nil
	}
	trimmed := strings.TrimSuffix(prefix, "/")
	if err := validateRelativeSegments(trimmed); err != nil {
		return err
	}
	top, _, _ := strings.Cut(trimmed, "/")
	switch top {
	case ManifestFile, StructureDir, AssetDir:
		return nil
	default:
		return invalidInputErr("prefix must start with manifest.json, structure/, or asset/", nil)
	}
}

func extOf(path string) string {
	base := path
	if idx := strings.LastIndexAny(path, "/\\"); idx >= 0 {
		base = path[idx+1:]
	}
	if dot := strings.LastIndexByte(base, '.'); dot >= 0 {
		return strings.ToLower(base[dot:])
	}
	return ""
}

// InferMIME infers a canonical MIME type from a file path extension.
func InferMIME(path string) string {
	switch extOf(path) {
	case ".json":
		return "application/json"
	case ".md", ".markdown":
		return "text/markdown"
	case ".mmd":
		return "text/vnd.mermaid"
	case ".html", ".htm":
		return "text/html"
	case ".css":
		return "text/css"
	case ".js", ".mjs":
		return "text/javascript"
	case ".svg":
		return "image/svg+xml"
	case ".csv":
		return "text/csv"
	case ".txt", ".log":
		return "text/plain"
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	case ".heic":
		return "image/heic"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ttf":
		return "font/ttf"
	case ".otf":
		return "font/otf"
	case ".mp3":
		return "audio/mpeg"
	case ".m4a":
		return "audio/mp4"
	case ".flac":
		return "audio/flac"
	case ".aac":
		return "audio/aac"
	case ".wav":
		return "audio/wav"
	case ".ogg", ".opus":
		return "audio/ogg"
	case ".mp4", ".m4v":
		return "video/mp4"
	case ".mov":
		return "video/quicktime"
	case ".webm":
		return "video/webm"
	case ".pdf":
		return "application/pdf"
	case ".zip":
		return "application/zip"
	default:
		return "application/octet-stream"
	}
}

// IsTextMIME returns true when mime is safe to read and write as UTF-8 text.
func IsTextMIME(mime string) bool {
	return strings.HasPrefix(mime, "text/") ||
		mime == "application/json" ||
		mime == "application/javascript" ||
		mime == "image/svg+xml"
}

// IsTextFile returns true when either mime or path's extension indicates UTF-8 text content.
func IsTextFile(mime, path string) bool {
	if IsTextMIME(mime) {
		return true
	}
	if IsTextMIME(InferMIME(path)) {
		return true
	}
	switch extOf(path) {
	case ".ts", ".tsx", ".yaml", ".yml":
		return true
	default:
		return false
	}
}

// InferEncoding infers whether a file should be transported as UTF-8 text or base64 bytes.
func InferEncoding(path string) protocol.NoteFileEncoding {
	if IsTextMIME(InferMIME(path)) {
		return protocol.NoteFileEncodingUtf8
	}
	return protocol.NoteFileEncodingBase64
}

// CanonicalJSON validates and re-serializes JSON into compact canonical text.
func CanonicalJSON(raw string) (string, error) {
	if !json.Valid([]byte(raw)) {
		return "", invalidInputErr("invalid JSON", nil)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, []byte(raw)); err != nil {
		return "", invalidInputErr("invalid JSON", err)
	}
	return buf.String(), nil
}

// ApplyJSONMergePatch applies an RFC 7396 JSON Merge Patch to an optional existing JSON string.
func ApplyJSONMergePatch(currentRaw *string, patchRaw string) (string, error) {
	if !json.Valid([]byte(patchRaw)) {
		return "", invalidInputErr("invalid JSON merge patch", nil)
	}
	target := json.RawMessage("{}")
	if currentRaw != nil && strings.TrimSpace(*currentRaw) != "" {
		if !json.Valid([]byte(*currentRaw)) {
			return "", invalidInputErr("invalid target JSON", nil)
		}
		target = json.RawMessage(*currentRaw)
	}
	merged, err := jsonMergePatchRaw(target, json.RawMessage(patchRaw))
	if err != nil {
		return "", invalidInputErr("json merge patch failed", err)
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, merged); err != nil {
		return "", invalidInputErr("compact merged JSON failed", err)
	}
	return buf.String(), nil
}

func jsonMergePatchRaw(target, patch json.RawMessage) (json.RawMessage, error) {
	patchTrim := bytes.TrimSpace(patch)
	if len(patchTrim) == 0 || patchTrim[0] != '{' {
		return patchTrim, nil
	}
	var patchObj map[string]json.RawMessage
	if err := json.Unmarshal(patchTrim, &patchObj); err != nil {
		return nil, err
	}

	baseObj := make(map[string]json.RawMessage)
	targetTrim := bytes.TrimSpace(target)
	if len(targetTrim) > 0 && targetTrim[0] == '{' {
		if err := json.Unmarshal(targetTrim, &baseObj); err != nil {
			return nil, err
		}
	}

	for key, val := range patchObj {
		valTrim := bytes.TrimSpace(val)
		if bytes.Equal(valTrim, []byte("null")) {
			delete(baseObj, key)
			continue
		}
		prev, ok := baseObj[key]
		if !ok {
			prev = json.RawMessage("null")
		}
		merged, err := jsonMergePatchRaw(prev, valTrim)
		if err != nil {
			return nil, err
		}
		baseObj[key] = merged
	}
	out, err := json.Marshal(baseObj)
	if err != nil {
		return nil, err
	}
	return out, nil
}
