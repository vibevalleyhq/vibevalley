package note

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

func (s *NoteStorage) openNoteRoot(noteID string) (*os.Root, string, error) {
	dir, err := s.NoteDir(noteID)
	if err != nil {
		return nil, "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, dir, err
	}
	return root, dir, nil
}

func (s *NoteStorage) ensureNoteRoot(noteID string) (*os.Root, string, error) {
	dir, err := s.NoteDir(noteID)
	if err != nil {
		return nil, "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, dir, internalErr("create note directory", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, dir, internalErr("open note root", err)
	}
	return root, dir, nil
}

func writeRootAtomic(root *os.Root, rel string, data []byte) error {
	cleanRel := filepath.FromSlash(rel)
	dir := filepath.Dir(cleanRel)
	if dir != "." && dir != "" {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	tmpRel := ".tmp-" + core.NewID()
	if dir != "." && dir != "" {
		tmpRel = filepath.Join(dir, tmpRel)
	}
	f, err := root.OpenFile(tmpRel, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpRel)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpRel)
		return err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpRel)
		return err
	}
	if err := root.Rename(tmpRel, cleanRel); err != nil {
		_ = root.Remove(tmpRel)
		return err
	}
	return nil
}

func readRootJSON[T any](root *os.Root, rel string) (T, error) {
	var zero T
	raw, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return zero, err
	}
	return out, nil
}

func writeRootJSONAtomic(root *os.Root, rel string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeRootAtomic(root, rel, raw)
}

// collectRelativeFiles walks root returning all valid note relative paths (strictly skipping
// dot-prefixed derived cache files like `.preview.json`, `.cover.json`, `.cover-*`, temp files,
// and symlinks).
func collectRelativeFiles(root *os.Root, skipAssets bool) (map[string]struct{}, error) {
	out := make(map[string]struct{})
	err := fs.WalkDir(root.FS(), ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		name := d.Name()
		// Dot-prefix derived cache isolation: never expose .preview.json, .cover.json, .cover-*, or temp files.
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if skipAssets && rel == AssetDir {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if _, err := ValidateNotePath(rel); err != nil {
			return nil
		}
		out[rel] = struct{}{}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *NoteStorage) listDirFiles(root *os.Root, rootDir, prefix string) ([]protocol.NoteFileMeta, error) {
	paths, err := collectRelativeFiles(root, false)
	if err != nil {
		return nil, internalErr("list note files", err)
	}
	keys := make([]string, 0, len(paths))
	for rel := range paths {
		if prefix != "" && !strings.HasPrefix(rel, prefix) {
			continue
		}
		keys = append(keys, rel)
	}
	sort.Strings(keys)

	out := make([]protocol.NoteFileMeta, 0, len(keys))
	for _, rel := range keys {
		info, err := root.Stat(filepath.FromSlash(rel))
		if err != nil || info.IsDir() {
			continue
		}
		hash, mtime, err := s.cachedFileHash(root, rootDir, rel, info)
		if err != nil {
			return nil, internalErr("hash note file", err)
		}
		out = append(out, protocol.NoteFileMeta{
			Path:      rel,
			Mime:      InferMIME(rel),
			Size:      info.Size(),
			Hash:      hash,
			UpdatedAt: mtime,
		})
	}
	return out, nil
}

// SnapshotDir returns the absolute immutable snapshot directory path for (noteID, storageID).
func (s *NoteStorage) SnapshotDir(noteID, storageID string) (string, error) {
	if err := validateNoteIDSegment(noteID); err != nil {
		return "", err
	}
	if err := validateNoteIDSegment(storageID); err != nil {
		return "", noteRefusedErr(fmt.Sprintf("invalid snapshot id %q", storageID))
	}
	root, err := core.NewRootedPath(s.snapshotRoot)
	if err != nil {
		return "", internalErr("open snapshot root", err)
	}
	dir, err := root.Join(filepath.Join(noteID, storageID))
	if err != nil {
		return "", noteRefusedErr(fmt.Sprintf("invalid snapshot path %q/%q", noteID, storageID))
	}
	return dir, nil
}

func (s *NoteStorage) openRootForStorage(noteID string, storageID *string) (*os.Root, error) {
	var dir string
	var err error
	if storageID != nil && *storageID != "" {
		dir, err = s.SnapshotDir(noteID, *storageID)
	} else {
		dir, err = s.NoteDir(noteID)
	}
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// ReadFile reads one file from live directory or from immutable snapshot storageID.
func (s *NoteStorage) ReadFile(noteID, title, path string, storageID *string) (protocol.NoteFileContent, error) {
	if _, err := ValidateNotePath(path); err != nil {
		return protocol.NoteFileContent{}, noteRefusedErr(err.Error())
	}
	root, err := s.openRootForStorage(noteID, storageID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return protocol.NoteFileContent{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
		}
		return protocol.NoteFileContent{}, err
	}
	defer root.Close()

	cleanRel := filepath.FromSlash(path)
	info, err := root.Stat(cleanRel)
	if err != nil || info.IsDir() {
		return protocol.NoteFileContent{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
	}
	data, err := root.ReadFile(cleanRel)
	if err != nil {
		return protocol.NoteFileContent{}, internalErr("read note file", err)
	}
	mime := InferMIME(path)
	hash := SHA256Hex(data)
	encoding := protocol.NoteFileEncodingBase64
	content := ""
	if IsTextMIME(mime) && utf8.Valid(data) {
		encoding = protocol.NoteFileEncodingUtf8
		content = string(data)
	} else {
		content = base64.StdEncoding.EncodeToString(data)
	}
	mtime := info.ModTime().UnixMilli()
	if mtime <= 0 {
		mtime = s.clock.NowMS()
	}
	return protocol.NoteFileContent{
		NoteId:    protocol.NoteId(noteID),
		Path:      path,
		Mime:      mime,
		Encoding:  encoding,
		Content:   content,
		Size:      info.Size(),
		Hash:      hash,
		UpdatedAt: mtime,
	}, nil
}

func (s *NoteStorage) readRawTree(noteID string, storageID *string, skipAssets bool) (map[string][]byte, error) {
	root, err := s.openRootForStorage(noteID, storageID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string][]byte{}, nil
		}
		return nil, err
	}
	defer root.Close()

	paths, err := collectRelativeFiles(root, skipAssets)
	if err != nil {
		return nil, internalErr("scan note tree", err)
	}
	out := make(map[string][]byte, len(paths))
	for rel := range paths {
		data, err := root.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return nil, internalErr("read note tree file", err)
		}
		out[rel] = data
	}
	return out, nil
}

// ReadAllRaw reads every managed file from live directory or immutable snapshot.
func (s *NoteStorage) ReadAllRaw(noteID string, storageID *string) (map[string][]byte, error) {
	return s.readRawTree(noteID, storageID, false)
}

// ReadStructureFiles reads only manifest.json and structure/* files (skipping asset/*).
func (s *NoteStorage) ReadStructureFiles(noteID string, storageID *string) (map[string][]byte, error) {
	return s.readRawTree(noteID, storageID, true)
}

// MaterializeDirectory reconciles live `<home>/note/<id>/` to the exact files map,
// skipping byte-identical files to preserve inodes and avoid redundant fsyncs.
func (s *NoteStorage) MaterializeDirectory(
	noteID string,
	noteType protocol.NoteType,
	title string,
	files map[string][]byte,
) ([]protocol.NoteFileMeta, []string, error) {
	root, rootDir, err := s.ensureNoteRoot(noteID)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()

	for _, relDir := range protocol.TypeSpec(noteType).DefaultDirs {
		if err := root.MkdirAll(filepath.FromSlash(relDir), 0o755); err != nil {
			return nil, nil, internalErr("mkdir default dir", err)
		}
	}
	current, err := collectRelativeFiles(root, false)
	if err != nil {
		return nil, nil, internalErr("scan current dir", err)
	}

	var deleted []string
	for oldRel := range current {
		if oldRel != ManifestFile {
			if _, keep := files[oldRel]; !keep {
				_ = root.Remove(filepath.FromSlash(oldRel))
				deleted = append(deleted, oldRel)
			}
		}
	}
	sort.Strings(deleted)

	paths := make([]string, 0, len(files))
	for rel := range files {
		paths = append(paths, rel)
	}
	sort.Strings(paths)

	updatedMetas := make([]protocol.NoteFileMeta, 0, len(paths))
	for _, rel := range paths {
		data := files[rel]
		cleanRel := filepath.FromSlash(rel)
		hash := SHA256Hex(data)

		var updatedAt int64
		unchanged := false
		if _, exists := current[rel]; exists {
			if info, statErr := root.Stat(cleanRel); statErr == nil && !info.IsDir() && info.Size() == int64(len(data)) {
				if existingHash, mtime, hErr := s.cachedFileHash(root, rootDir, rel, info); hErr == nil && existingHash == hash {
					unchanged = true
					updatedAt = mtime
				}
			}
		}
		if !unchanged {
			if err := writeRootAtomic(root, rel, data); err != nil {
				return nil, nil, internalErr("materialize file", err)
			}
			info, err := root.Stat(cleanRel)
			if err != nil {
				return nil, nil, internalErr("stat materialized file", err)
			}
			mtime := info.ModTime().UnixMilli()
			if mtime <= 0 {
				mtime = s.clock.NowMS()
			}
			updatedAt = mtime
			s.mu.Lock()
			s.fileHashCache.Insert(fileHashKey{abs: filepath.Join(rootDir, cleanRel), size: info.Size(), mtime: mtime}, hash)
			s.mu.Unlock()
		}
		updatedMetas = append(updatedMetas, protocol.NoteFileMeta{
			Path:      rel,
			Mime:      InferMIME(rel),
			Size:      int64(len(data)),
			Hash:      hash,
			UpdatedAt: updatedAt,
		})
	}
	if _, hasManifest := files[ManifestFile]; !hasManifest {
		if err := refreshManifestFiles(root, noteID, noteType, title); err != nil {
			return nil, nil, err
		}
	}
	return updatedMetas, deleted, nil
}

// SnapshotVersion creates an immutable version snapshot under `<home>/note_snapshot/<id>/<storage_id>/`.
func (s *NoteStorage) SnapshotVersion(noteID string) (storageID string, totalBytes int64, err error) {
	srcRoot, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", 0, internalErr("note directory does not exist for snapshotting", nil)
		}
		return "", 0, err
	}
	defer srcRoot.Close()

	storageID = core.NewID()
	dstDir, err := s.SnapshotDir(noteID, storageID)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", 0, internalErr("create snapshot dir", err)
	}
	dstRoot, err := os.OpenRoot(dstDir)
	if err != nil {
		return "", 0, internalErr("open snapshot root", err)
	}
	defer dstRoot.Close()

	files, err := collectRelativeFiles(srcRoot, false)
	if err != nil {
		return "", 0, internalErr("scan note for snapshot", err)
	}
	for rel := range files {
		data, err := srcRoot.ReadFile(filepath.FromSlash(rel))
		if err != nil {
			return "", 0, internalErr("read file for snapshot", err)
		}
		totalBytes += int64(len(data))
		if err := writeRootAtomic(dstRoot, rel, data); err != nil {
			return "", 0, internalErr("write snapshot file", err)
		}
	}
	return storageID, totalBytes, nil
}

// DeleteDirectory removes live directory and all version snapshots for noteID.
func (s *NoteStorage) DeleteDirectory(noteID string) error {
	s.mu.Lock()
	s.previewCache.Remove(noteID)
	s.coverCache.Remove(noteID)
	s.mu.Unlock()

	if err := validateNoteIDSegment(noteID); err != nil {
		return err
	}
	if liveRoot, err := os.OpenRoot(s.liveRoot); err == nil {
		defer liveRoot.Close()
		if err := liveRoot.RemoveAll(noteID); err != nil && !errors.Is(err, os.ErrNotExist) {
			return internalErr("delete live note dir", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return internalErr("delete live note dir", err)
	}
	if snapRoot, err := os.OpenRoot(s.snapshotRoot); err == nil {
		defer snapRoot.Close()
		_ = snapRoot.RemoveAll(noteID)
	}
	return nil
}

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

func utf16Len(s string) int { return core.UTF16Len(s) }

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
	for seg := range strings.SplitSeq(path, "/") {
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

const (
	// MediaSchemaVersion is the current schema version for structure/media.json.
	MediaSchemaVersion uint32 = 1
	// MediaFilePath is the canonical entry path for NoteTypeMedia.
	MediaFilePath = "structure/media.json"
)

// MediaDocumentItem is one media storyboard/gallery/transcript item inside structure/media.json.
type MediaDocumentItem struct {
	ID          string                     `json:"id"`
	Kind        *string                    `json:"kind,omitempty"`
	Src         *string                    `json:"src,omitempty"`
	Title       *string                    `json:"title,omitempty"`
	Caption     *string                    `json:"caption,omitempty"`
	DurationSec *float64                   `json:"durationSec,omitempty"`
	PosterAsset *string                    `json:"posterAsset,omitempty"`
	Annotations []protocol.MediaAnnotation `json:"annotations,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var mediaItemKnownKeys = map[string]struct{}{
	"id": {}, "kind": {}, "src": {}, "title": {}, "caption": {},
	"durationSec": {}, "posterAsset": {}, "annotations": {},
}

func (item MediaDocumentItem) MarshalJSON() ([]byte, error) {
	m := make(map[string]json.RawMessage, len(item.Extra)+8)
	for k, v := range item.Extra {
		if _, known := mediaItemKnownKeys[k]; !known {
			m[k] = v
		}
	}
	var err error
	if m["id"], err = json.Marshal(item.ID); err != nil {
		return nil, err
	}
	if item.Kind != nil {
		if m["kind"], err = json.Marshal(*item.Kind); err != nil {
			return nil, err
		}
	}
	if item.Src != nil {
		if m["src"], err = json.Marshal(*item.Src); err != nil {
			return nil, err
		}
	}
	if item.Title != nil {
		if m["title"], err = json.Marshal(*item.Title); err != nil {
			return nil, err
		}
	}
	if item.Caption != nil {
		if m["caption"], err = json.Marshal(*item.Caption); err != nil {
			return nil, err
		}
	}
	if item.DurationSec != nil {
		if m["durationSec"], err = json.Marshal(*item.DurationSec); err != nil {
			return nil, err
		}
	}
	if item.PosterAsset != nil {
		if m["posterAsset"], err = json.Marshal(*item.PosterAsset); err != nil {
			return nil, err
		}
	}
	if len(item.Annotations) > 0 {
		if m["annotations"], err = json.Marshal(item.Annotations); err != nil {
			return nil, err
		}
	}
	return json.Marshal(m)
}

func (item *MediaDocumentItem) UnmarshalJSON(data []byte) error {
	type alias MediaDocumentItem
	var dec alias
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	for k, v := range raw {
		if _, known := mediaItemKnownKeys[k]; !known {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[k] = v
		}
	}
	*item = MediaDocumentItem(dec)
	item.Extra = extra
	return nil
}

// MediaDocument is the canonical `structure/media.json` document schema for NoteTypeMedia.
type MediaDocument struct {
	Version     uint32                     `json:"version"`
	Title       string                     `json:"title"`
	MediaKind   string                     `json:"mediaKind"`
	Caption     string                     `json:"caption"`
	DurationSec *float64                   `json:"durationSec,omitempty"`
	PosterAsset *string                    `json:"posterAsset,omitempty"`
	Items       []MediaDocumentItem        `json:"items,omitempty"`
	Annotations []protocol.MediaAnnotation `json:"annotations,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var mediaDocKnownKeys = map[string]struct{}{
	"version": {}, "title": {}, "mediaKind": {}, "caption": {},
	"durationSec": {}, "posterAsset": {}, "items": {}, "annotations": {},
}

// DefaultMediaDocument constructs an empty MediaDocument with default version and mediaKind.
func DefaultMediaDocument() MediaDocument {
	return MediaDocument{
		Version:   MediaSchemaVersion,
		MediaKind: "audio",
	}
}

func (doc MediaDocument) MarshalJSON() ([]byte, error) {
	m := make(map[string]json.RawMessage, len(doc.Extra)+8)
	for k, v := range doc.Extra {
		if _, known := mediaDocKnownKeys[k]; !known {
			m[k] = v
		}
	}
	var err error
	if m["version"], err = json.Marshal(doc.Version); err != nil {
		return nil, err
	}
	if m["title"], err = json.Marshal(doc.Title); err != nil {
		return nil, err
	}
	if m["mediaKind"], err = json.Marshal(doc.MediaKind); err != nil {
		return nil, err
	}
	if m["caption"], err = json.Marshal(doc.Caption); err != nil {
		return nil, err
	}
	if doc.DurationSec != nil {
		if m["durationSec"], err = json.Marshal(*doc.DurationSec); err != nil {
			return nil, err
		}
	}
	if doc.PosterAsset != nil {
		if m["posterAsset"], err = json.Marshal(*doc.PosterAsset); err != nil {
			return nil, err
		}
	}
	if len(doc.Items) > 0 {
		if m["items"], err = json.Marshal(doc.Items); err != nil {
			return nil, err
		}
	}
	if len(doc.Annotations) > 0 {
		if m["annotations"], err = json.Marshal(doc.Annotations); err != nil {
			return nil, err
		}
	}
	return json.Marshal(m)
}

func (doc *MediaDocument) UnmarshalJSON(data []byte) error {
	type alias MediaDocument
	dec := alias{Version: MediaSchemaVersion, MediaKind: "audio"}
	if err := json.Unmarshal(data, &dec); err != nil {
		return err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	var extra map[string]json.RawMessage
	for k, v := range raw {
		if _, known := mediaDocKnownKeys[k]; !known {
			if extra == nil {
				extra = make(map[string]json.RawMessage)
			}
			extra[k] = v
		}
	}
	*doc = MediaDocument(dec)
	doc.Extra = extra
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return nil
}

// ParseMediaDocument parses `structure/media.json` into a strongly-typed MediaDocument.
func ParseMediaDocument(raw string) (MediaDocument, error) {
	var doc MediaDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return MediaDocument{}, invalidInputErr("invalid media.json", err)
	}
	if strings.TrimSpace(doc.MediaKind) == "" {
		doc.MediaKind = "audio"
	}
	return doc, nil
}

// SerializeMediaDocument serializes a MediaDocument to canonical pretty JSON with trailing newline.
func SerializeMediaDocument(doc *MediaDocument) (string, error) {
	b, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return "", internalErr("serialize media.json failed", err)
	}
	return string(b) + "\n", nil
}

// CollectMediaAnnotations collects all root and per-item MediaAnnotation entries from a MediaDocument.
func CollectMediaAnnotations(doc *MediaDocument) []protocol.MediaAnnotation {
	if doc == nil {
		return nil
	}
	out := append([]protocol.MediaAnnotation(nil), doc.Annotations...)
	for _, item := range doc.Items {
		out = append(out, item.Annotations...)
	}
	return out
}

// ExtractMediaLinks extracts typed wikilinks and `#NN` issue references from a MediaDocument's text fields.
func ExtractMediaLinks(doc *MediaDocument) []protocol.NoteLinkRef {
	if doc == nil {
		return nil
	}
	var out []protocol.NoteLinkRef
	out = append(out, ExtractMarkdownLinks(doc.Title)...)
	out = append(out, ExtractMarkdownLinks(doc.Caption)...)
	for _, item := range doc.Items {
		if item.Title != nil {
			out = append(out, ExtractMarkdownLinks(*item.Title)...)
		}
		if item.Caption != nil {
			out = append(out, ExtractMarkdownLinks(*item.Caption)...)
		}
	}
	anns := CollectMediaAnnotations(doc)
	out = append(out, ExtractAnnotationLinks(anns)...)
	return DedupLinks(out)
}

// ErrorClass mirrors the Rust Reportable error taxonomy for note domain errors.
type ErrorClass string

const (
	ErrorClassInvalidInput ErrorClass = "InvalidInput"
	ErrorClassNotFound     ErrorClass = "NotFound"
	ErrorClassRefused      ErrorClass = "Refused"
	ErrorClassInternal     ErrorClass = "Internal"
)

// DomainError is a typed domain error that maps cleanly to protocol.BizCode / protocol.ApiError.
type DomainError struct {
	Class   ErrorClass
	BizCode protocol.BizCode
	Message string
	Cause   error
}

func (e *DomainError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil && e.Message != "" {
		return fmt.Sprintf("%s: %v", e.Message, e.Cause)
	}
	if e.Message != "" {
		return e.Message
	}
	if e.Cause != nil {
		return e.Cause.Error()
	}
	return string(e.Class)
}

func (e *DomainError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// ToApiError converts a DomainError to a protocol.ApiError.
func (e *DomainError) ToApiError() *protocol.ApiError {
	if e == nil {
		return nil
	}
	code := e.BizCode
	if code == protocol.BizCodeOk {
		switch e.Class {
		case ErrorClassNotFound:
			code = protocol.BizCodeNoteNotFound
		case ErrorClassRefused:
			code = protocol.BizCodeNoteRefused
		case ErrorClassInternal:
			code = protocol.BizCodeInternalError
		default:
			code = protocol.BizCodeInvalidInput
		}
	}
	return protocol.NewApiError(code, e.Error())
}

// AsApiError converts any error from internal/note into a *protocol.ApiError.
func AsApiError(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*protocol.ApiError](err); ok {
		return apiErr
	}
	if domErr, ok := errors.AsType[*DomainError](err); ok {
		return domErr.ToApiError()
	}
	return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
}

func invalidInputErr(msg string, cause error) *DomainError {
	return &DomainError{
		Class:   ErrorClassInvalidInput,
		BizCode: protocol.BizCodeInvalidInput,
		Message: msg,
		Cause:   cause,
	}
}

func noteNotFoundErr(msg string) *DomainError {
	return &DomainError{
		Class:   ErrorClassNotFound,
		BizCode: protocol.BizCodeNoteNotFound,
		Message: msg,
	}
}

func noteRefusedErr(msg string) *DomainError {
	return &DomainError{
		Class:   ErrorClassRefused,
		BizCode: protocol.BizCodeNoteRefused,
		Message: msg,
	}
}

func internalErr(msg string, cause error) *DomainError {
	return &DomainError{
		Class:   ErrorClassInternal,
		BizCode: protocol.BizCodeInternalError,
		Message: msg,
		Cause:   cause,
	}
}

// ptrStr returns a pointer to s if non-empty after trim, else nil.
func ptrTrimmed(s string) *string {
	if len(s) == 0 {
		return nil
	}
	v := s
	return &v
}

// boolPtr returns a pointer to b.
//
//go:fix inline
func boolPtr(b bool) *bool {
	return new(b)
}

// int64Ptr returns a pointer to v.
//
//go:fix inline
func int64Ptr(v int64) *int64 {
	return new(v)
}

// uint32Ptr returns a pointer to v.
//
//go:fix inline
func uint32Ptr(v uint32) *uint32 {
	return new(v)
}
