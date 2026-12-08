package note

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/cache"
	"vibevalley.dev/vibevalley/kit/core"
)

const (
	coverMetaFile            = ".cover.json"
	coverHashChars           = 12
	previewCacheFile         = ".preview.json"
	previewCacheVersion      = uint32(1)
	coverMaxBytes            = 2 * 1024 * 1024
	previewStructureMaxBytes = 512 * 1024
	noteMetadataCacheCap     = 256
	fileHashCacheCap         = 1024
)

type storedCoverMeta struct {
	File      string   `json:"file"`
	Mime      string   `json:"mime"`
	Seq       int64    `json:"seq"`
	Width     *uint32  `json:"width,omitempty"`
	Height    *uint32  `json:"height,omitempty"`
	AssetPath *string  `json:"assetPath,omitempty"`
	FocalY    *float64 `json:"focalY,omitempty"`
	Source    *string  `json:"source,omitempty"`
	Prompt    *string  `json:"prompt,omitempty"`
	UpdatedAt int64    `json:"updatedAt"`
}

type manifestCoverMeta struct {
	AssetPath string   `json:"assetPath"`
	Mime      string   `json:"mime"`
	Width     *uint32  `json:"width,omitempty"`
	Height    *uint32  `json:"height,omitempty"`
	FocalY    *float64 `json:"focalY,omitempty"`
	Source    *string  `json:"source,omitempty"`
	Prompt    *string  `json:"prompt,omitempty"`
	UpdatedAt int64    `json:"updatedAt"`
}

type storedPreviewCache struct {
	SchemaVersion uint32               `json:"schemaVersion"`
	Seq           int64                `json:"seq"`
	Preview       protocol.NotePreview `json:"preview"`
}

// CoverMutation is the result of a directory-aware cover mutation (set or clear).
type CoverMutation struct {
	Cover            *protocol.NoteCover
	WrittenFiles     []protocol.NoteFileMeta
	DeletedFiles     []string
	TouchedDirectory bool
}

// InitDirectoryResult holds the initial file metadata and raw contents created for a note.
type InitDirectoryResult struct {
	Metas []protocol.NoteFileMeta
	Raw   map[string][]byte
}

type previewCacheEntry struct {
	seq     int64
	preview protocol.NotePreview
}

type coverCacheEntry struct {
	present bool
	cover   *protocol.NoteCover
}

type fileHashKey struct {
	abs   string
	size  int64
	mtime int64
}

// NoteStorage manages atomic directory-backed note storage (`<home>/note/<id>/`)
// and immutable version snapshots (`<home>/note_snapshot/<id>/<storage_id>/`).
// Dot-prefixed derived cache files (`.preview.json`, `.cover.json`, `.cover-*`) are
// strictly excluded from note file listings, manifest.files, snapshots, and CRDT trees.
type NoteStorage struct {
	liveRoot     string
	snapshotRoot string
	clock        core.Clock

	mu            sync.Mutex
	previewCache  *cache.LRU[string, previewCacheEntry]
	coverCache    *cache.LRU[string, coverCacheEntry]
	fileHashCache *cache.LRU[fileHashKey, string]
}

// OpenNoteStorage opens or initializes a NoteStorage rooted under homeDir.
func OpenNoteStorage(homeDir string, clock core.Clock) *NoteStorage {
	if clock == nil {
		clock = core.DefaultClock()
	}
	return &NoteStorage{
		liveRoot:      filepath.Join(homeDir, "note"),
		snapshotRoot:  filepath.Join(homeDir, "note_snapshot"),
		clock:         clock,
		previewCache:  cache.NewLRU[string, previewCacheEntry](noteMetadataCacheCap),
		coverCache:    cache.NewLRU[string, coverCacheEntry](noteMetadataCacheCap),
		fileHashCache: cache.NewLRU[fileHashKey, string](fileHashCacheCap),
	}
}

func validateNoteIDSegment(id string) error {
	if id == "" || id == "." || id == ".." ||
		strings.ContainsAny(id, `/\`) ||
		hasControlChar(id) || hasWindowsDrive(id) {
		return noteRefusedErr(fmt.Sprintf("invalid note id %q", id))
	}
	return nil
}

// NoteDir returns the absolute live directory path for noteID (validated against traversal).
func (s *NoteStorage) NoteDir(noteID string) (string, error) {
	if err := validateNoteIDSegment(noteID); err != nil {
		return "", err
	}
	root, err := core.NewRootedPath(s.liveRoot)
	if err != nil {
		return "", internalErr("open note storage root", err)
	}
	dir, err := root.Join(noteID)
	if err != nil {
		return "", noteRefusedErr(fmt.Sprintf("invalid note path %q", noteID))
	}
	return dir, nil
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

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ValidateImageBytes validates image magic bytes and decodes dimensions (PNG, JPEG, WebP, optional GIF).
func ValidateImageBytes(data []byte, allowGIF bool) (mime string, ext string, width uint32, height uint32, err error) {
	if len(data) == 0 {
		return "", "", 0, 0, noteRefusedErr("image data is empty")
	}
	switch {
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		mime, ext = "image/png", "png"
	case len(data) >= 3 && bytes.Equal(data[:3], []byte{0xff, 0xd8, 0xff}):
		mime, ext = "image/jpeg", "jpg"
	case len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP":
		mime, ext = "image/webp", "webp"
	case allowGIF && len(data) >= 6 && (string(data[0:6]) == "GIF87a" || string(data[0:6]) == "GIF89a"):
		mime, ext = "image/gif", "gif"
	default:
		return "", "", 0, 0, noteRefusedErr("unsupported or invalid image bytes (expected png, jpeg, webp, or gif)")
	}

	var w, h int
	if mime == "image/webp" {
		w, h, err = decodeWebPDimensions(data)
		if err != nil {
			return "", "", 0, 0, noteRefusedErr(fmt.Sprintf("invalid image header: %v", err))
		}
	} else {
		cfg, _, decErr := image.DecodeConfig(bytes.NewReader(data))
		if decErr != nil {
			return "", "", 0, 0, noteRefusedErr(fmt.Sprintf("invalid image header: %v", decErr))
		}
		w, h = cfg.Width, cfg.Height
	}
	if w <= 0 || h <= 0 {
		return "", "", 0, 0, noteRefusedErr("invalid image dimensions")
	}
	return mime, ext, uint32(w), uint32(h), nil
}

// decodeWebPDimensions parses VP8, VP8L, and VP8X WebP headers in pure Go (zero external deps).
func decodeWebPDimensions(b []byte) (int, int, error) {
	if len(b) < 20 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, errors.New("not a webp file")
	}
	chunk := string(b[12:16])
	switch chunk {
	case "VP8X":
		if len(b) < 30 {
			return 0, 0, errors.New("truncated VP8X chunk")
		}
		w := 1 + (int(b[24]) | (int(b[25]) << 8) | (int(b[26]) << 16))
		h := 1 + (int(b[27]) | (int(b[28]) << 8) | (int(b[29]) << 16))
		return w, h, nil
	case "VP8 ":
		if len(b) < 30 || b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, errors.New("invalid VP8 keyframe")
		}
		w := int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff)
		h := int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff)
		return w, h, nil
	case "VP8L":
		if len(b) < 25 || b[20] != 0x2f {
			return 0, 0, errors.New("invalid VP8L header")
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		w := int(bits&0x3fff) + 1
		h := int((bits>>14)&0x3fff) + 1
		return w, h, nil
	default:
		return 0, 0, fmt.Errorf("unsupported webp chunk %q", chunk)
	}
}

func coverExtForMIME(mime string) (string, string, bool) {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return "image/png", "png", true
	case "image/jpeg", "image/jpg":
		return "image/jpeg", "jpg", true
	case "image/webp":
		return "image/webp", "webp", true
	default:
		return "", "", false
	}
}

func isSafeCoverFile(rel string) bool {
	if rel == "" || strings.Contains(rel, "..") || strings.ContainsRune(rel, '\\') || strings.HasPrefix(rel, "/") {
		return false
	}
	if strings.HasPrefix(rel, ".cover-") && !strings.ContainsRune(rel, '/') {
		return true
	}
	zone, err := ValidateNotePath(rel)
	return err == nil && zone == NotePathZoneAsset
}

func coverWire(noteID, absPath string, stored storedCoverMeta) protocol.NoteCover {
	var focal *protocol.JsNumber
	if stored.FocalY != nil {
		v := protocol.JsNumber(*stored.FocalY)
		focal = &v
	}
	return protocol.NoteCover{
		Path:      absPath,
		Url:       fmt.Sprintf("/api/v1/note/%s/cover?v=%d", noteID, stored.UpdatedAt),
		Mime:      stored.Mime,
		Seq:       stored.Seq,
		Width:     stored.Width,
		Height:    stored.Height,
		AssetPath: stored.AssetPath,
		FocalY:    focal,
		Source:    stored.Source,
		Prompt:    stored.Prompt,
		UpdatedAt: stored.UpdatedAt,
	}
}

func clampFocalY(raw *protocol.JsNumber) (*float64, error) {
	if raw == nil {
		return nil, nil
	}
	v := float64(*raw)
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, noteRefusedErr("cover focalY must be a finite number")
	}
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	return &v, nil
}

func decodeWriteBytes(item protocol.NoteFileWriteItem, zone NotePathZone) ([]byte, error) {
	enc := InferEncoding(item.Path)
	if item.Encoding != nil {
		enc = *item.Encoding
	}
	var data []byte
	switch enc {
	case protocol.NoteFileEncodingUtf8:
		data = []byte(item.Content)
	case protocol.NoteFileEncodingBase64:
		var err error
		data, err = base64.StdEncoding.DecodeString(strings.TrimSpace(item.Content))
		if err != nil {
			return nil, noteRefusedErr(fmt.Sprintf("%s: invalid base64 content: %v", item.Path, err))
		}
	default:
		return nil, noteRefusedErr(fmt.Sprintf("%s: unsupported encoding %q", item.Path, enc))
	}
	maxBytes := zone.MaxBytes()
	if len(data) > maxBytes {
		return nil, noteRefusedErr(fmt.Sprintf("%s exceeds %d byte limit", item.Path, maxBytes))
	}
	return data, nil
}

// collectRelativeFiles walks root returning all valid note files (strictly skipping dot-prefixed
// derived cache files like `.preview.json`, `.cover.json`, `.cover-*`, temp files, and symlinks).
func collectRelativeFiles(root string, skipAssets bool) (map[string]string, error) {
	out := make(map[string]string)
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == root {
			return nil
		}
		name := d.Name()
		// Dot-prefix derived cache isolation: never expose .preview.json, .cover.json, .cover-*, or temp files.
		if strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if skipAssets && rel == AssetDir {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if _, err := ValidateNotePath(rel); err != nil {
			return nil
		}
		out[rel] = p
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *NoteStorage) cachedFileHash(abs string, info os.FileInfo) (string, int64, error) {
	mtime := info.ModTime().UnixMilli()
	if mtime <= 0 {
		mtime = s.clock.NowMS()
	}
	key := fileHashKey{abs: abs, size: info.Size(), mtime: mtime}
	s.mu.Lock()
	if h, ok := s.fileHashCache.Get(key); ok {
		s.mu.Unlock()
		return h, mtime, nil
	}
	s.mu.Unlock()

	data, err := os.ReadFile(abs)
	if err != nil {
		return "", mtime, err
	}
	h := SHA256Hex(data)
	s.mu.Lock()
	s.fileHashCache.Insert(key, h)
	s.mu.Unlock()
	return h, mtime, nil
}

func (s *NoteStorage) listDirFiles(root string, prefix string) ([]protocol.NoteFileMeta, error) {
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
		abs := paths[rel]
		info, err := os.Stat(abs)
		if err != nil || info.IsDir() {
			continue
		}
		hash, mtime, err := s.cachedFileHash(abs, info)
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

func refreshManifestFiles(root, noteID string, noteType protocol.NoteType, title string) error {
	manifestAbs := filepath.Join(root, ManifestFile)
	var manifest NoteManifest
	if raw, err := os.ReadFile(manifestAbs); err == nil {
		if parsed, err := ParseManifest(string(raw)); err == nil {
			manifest = parsed
		} else {
			manifest = DefaultManifest(noteID, noteType, title)
		}
	} else {
		manifest = DefaultManifest(noteID, noteType, title)
	}
	manifest.ID = noteID
	manifest.NoteType = noteType
	if trimmed := strings.TrimSpace(title); trimmed != "" {
		manifest.Title = trimmed
	}
	if strings.TrimSpace(manifest.Entry) == "" {
		manifest.Entry = protocol.TypeSpec(noteType).EntryPath
	}

	filesMap, err := collectRelativeFiles(root, false)
	if err != nil {
		return internalErr("scan note directory for manifest", err)
	}
	fileList := make([]string, 0, len(filesMap))
	for rel := range filesMap {
		if rel != ManifestFile {
			fileList = append(fileList, rel)
		}
	}
	sort.Strings(fileList)
	manifest.Files = fileList

	encoded, err := SerializeManifest(&manifest)
	if err != nil {
		return err
	}
	if err := core.WriteAtomic(manifestAbs, []byte(encoded)); err != nil {
		return internalErr("write manifest.json", err)
	}
	return nil
}

// InitDirectory initializes `<home>/note/<id>/` with starter files for noteType plus any overrides.
func (s *NoteStorage) InitDirectory(
	id string,
	noteType protocol.NoteType,
	title string,
	entryOverride *string,
	initialFiles []protocol.NoteFileWriteItem,
) (InitDirectoryResult, error) {
	root, err := s.NoteDir(id)
	if err != nil {
		return InitDirectoryResult{}, err
	}
	starter := StarterDirectoryFor(id, noteType, title)
	for _, relDir := range starter.Dirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(relDir)), 0o755); err != nil {
			return InitDirectoryResult{}, internalErr("create starter dir", err)
		}
	}
	for _, f := range starter.Files {
		if err := core.WriteAtomic(filepath.Join(root, filepath.FromSlash(f.Path)), []byte(f.Content)); err != nil {
			return InitDirectoryResult{}, internalErr("write starter file", err)
		}
	}
	if entryOverride != nil {
		entryPath := protocol.TypeSpec(noteType).EntryPath
		enc := protocol.NoteFileEncodingUtf8
		item := protocol.NoteFileWriteItem{
			Path:     entryPath,
			Content:  *entryOverride,
			Encoding: &enc,
		}
		zone, err := ValidateNotePath(item.Path)
		if err != nil {
			return InitDirectoryResult{}, noteRefusedErr(err.Error())
		}
		data, err := decodeWriteBytes(item, zone)
		if err != nil {
			return InitDirectoryResult{}, err
		}
		if err := core.WriteAtomic(filepath.Join(root, filepath.FromSlash(item.Path)), data); err != nil {
			return InitDirectoryResult{}, internalErr("write entry override", err)
		}
	}
	for _, item := range initialFiles {
		zone, err := ValidateNotePath(item.Path)
		if err != nil {
			return InitDirectoryResult{}, noteRefusedErr(err.Error())
		}
		data, err := decodeWriteBytes(item, zone)
		if err != nil {
			return InitDirectoryResult{}, err
		}
		if zone == NotePathZoneManifest {
			if !utf8.Valid(data) {
				return InitDirectoryResult{}, noteRefusedErr("manifest.json must be valid utf-8")
			}
			if _, err := ParseManifest(string(data)); err != nil {
				return InitDirectoryResult{}, noteRefusedErr(err.Error())
			}
		}
		if err := core.WriteAtomic(filepath.Join(root, filepath.FromSlash(item.Path)), data); err != nil {
			return InitDirectoryResult{}, internalErr("write initial file", err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ManifestFile)); errors.Is(err, os.ErrNotExist) {
		encoded, err := SerializeManifest(&starter.Manifest)
		if err != nil {
			return InitDirectoryResult{}, err
		}
		if err := core.WriteAtomic(filepath.Join(root, ManifestFile), []byte(encoded)); err != nil {
			return InitDirectoryResult{}, internalErr("write manifest", err)
		}
	}
	if err := refreshManifestFiles(root, id, noteType, title); err != nil {
		return InitDirectoryResult{}, err
	}

	metas, err := s.listDirFiles(root, "")
	if err != nil {
		return InitDirectoryResult{}, err
	}
	if len(metas) > FileMaxCount {
		return InitDirectoryResult{}, noteRefusedErr(fmt.Sprintf("note exceeds %d file limit", FileMaxCount))
	}
	raw := make(map[string][]byte, len(metas))
	for _, m := range metas {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(m.Path)))
		if err != nil {
			return InitDirectoryResult{}, internalErr("read initialized file", err)
		}
		raw[m.Path] = data
	}
	return InitDirectoryResult{Metas: metas, Raw: raw}, nil
}

// ListFiles lists all managed files inside `<home>/note/<id>/` matching optional prefix
// (dot-prefixed derived cache files are strictly excluded).
func (s *NoteStorage) ListFiles(id string, prefix string) ([]protocol.NoteFileMeta, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix != "" {
		if err := ValidatePrefix(prefix); err != nil {
			return nil, noteRefusedErr(err.Error())
		}
	}
	root, err := s.NoteDir(id)
	if err != nil {
		return nil, err
	}
	return s.listDirFiles(root, prefix)
}

// ReadFile reads one file from live directory or from immutable snapshot storageID.
func (s *NoteStorage) ReadFile(noteID, title, path string, storageID *string) (protocol.NoteFileContent, error) {
	if _, err := ValidateNotePath(path); err != nil {
		return protocol.NoteFileContent{}, noteRefusedErr(err.Error())
	}
	var root string
	var err error
	if storageID != nil && *storageID != "" {
		root, err = s.SnapshotDir(noteID, *storageID)
	} else {
		root, err = s.NoteDir(noteID)
	}
	if err != nil {
		return protocol.NoteFileContent{}, err
	}

	abs := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return protocol.NoteFileContent{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
	}
	data, err := os.ReadFile(abs)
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
	var root string
	var err error
	if storageID != nil && *storageID != "" {
		root, err = s.SnapshotDir(noteID, *storageID)
	} else {
		root, err = s.NoteDir(noteID)
	}
	if err != nil {
		return nil, err
	}
	paths, err := collectRelativeFiles(root, skipAssets)
	if err != nil {
		return nil, internalErr("scan note tree", err)
	}
	out := make(map[string][]byte, len(paths))
	for rel, abs := range paths {
		data, err := os.ReadFile(abs)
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

// ReadRawEntry reads one raw managed file without scanning sibling assets.
func (s *NoteStorage) ReadRawEntry(noteID, relPath string) ([]byte, bool, error) {
	if _, err := ValidateNotePath(relPath); err != nil {
		return nil, false, noteRefusedErr(err.Error())
	}
	root, err := s.NoteDir(noteID)
	if err != nil {
		return nil, false, err
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relPath)))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, internalErr("read raw entry", err)
	}
	return data, true, nil
}

// WriteFiles validates paths, enforces optimistic ExpectedHash (returning BizCodeNoteRefused on conflict),
// writes files atomically via kit/core.WriteAtomic, and refreshes manifest.json.
func (s *NoteStorage) WriteFiles(
	noteID string,
	noteType protocol.NoteType,
	title string,
	items []protocol.NoteFileWriteItem,
) ([]protocol.NoteFileMeta, error) {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(root, StructureDir), 0o755); err != nil {
		return nil, internalErr("create structure dir", err)
	}

	existingMap, err := collectRelativeFiles(root, false)
	if err != nil {
		return nil, internalErr("scan existing files", err)
	}
	projectedPaths := make(map[string]struct{}, len(existingMap)+len(items))
	for rel := range existingMap {
		projectedPaths[rel] = struct{}{}
	}

	type decodedItem struct {
		path  string
		zone  NotePathZone
		bytes []byte
	}
	decoded := make([]decodedItem, 0, len(items))
	for _, item := range items {
		zone, err := ValidateNotePath(item.Path)
		if err != nil {
			return nil, noteRefusedErr(err.Error())
		}
		if item.ExpectedHash != nil {
			abs := filepath.Join(root, filepath.FromSlash(item.Path))
			current := ""
			if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
				diskBytes, readErr := os.ReadFile(abs)
				if readErr != nil {
					return nil, internalErr("read file for expectedHash check", readErr)
				}
				current = SHA256Hex(diskBytes)
			}
			if current != *item.ExpectedHash {
				return nil, noteRefusedErr(fmt.Sprintf(
					"file %s changed concurrently (expected hash %s, current %s)",
					item.Path, *item.ExpectedHash, current,
				))
			}
		}
		data, err := decodeWriteBytes(item, zone)
		if err != nil {
			return nil, err
		}
		if zone == NotePathZoneManifest {
			if !utf8.Valid(data) {
				return nil, noteRefusedErr("manifest.json must be valid utf-8")
			}
			if _, err := ParseManifest(string(data)); err != nil {
				return nil, noteRefusedErr(err.Error())
			}
		}
		projectedPaths[item.Path] = struct{}{}
		decoded = append(decoded, decodedItem{path: item.Path, zone: zone, bytes: data})
	}
	if len(projectedPaths) > FileMaxCount {
		return nil, noteRefusedErr(fmt.Sprintf("note exceeds %d file limit", FileMaxCount))
	}

	changed := make([]protocol.NoteFileMeta, 0, len(decoded))
	wroteManifest := false
	for _, dec := range decoded {
		if dec.zone == NotePathZoneManifest {
			wroteManifest = true
		}
		abs := filepath.Join(root, filepath.FromSlash(dec.path))
		if err := core.WriteAtomic(abs, dec.bytes); err != nil {
			return nil, internalErr("write note file", err)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, internalErr("stat written note file", err)
		}
		hash := SHA256Hex(dec.bytes)
		mtime := info.ModTime().UnixMilli()
		if mtime <= 0 {
			mtime = s.clock.NowMS()
		}
		s.mu.Lock()
		s.fileHashCache.Insert(fileHashKey{abs: abs, size: info.Size(), mtime: mtime}, hash)
		s.mu.Unlock()
		changed = append(changed, protocol.NoteFileMeta{
			Path:      dec.path,
			Mime:      InferMIME(dec.path),
			Size:      int64(len(dec.bytes)),
			Hash:      hash,
			UpdatedAt: mtime,
		})
	}
	if !wroteManifest {
		if err := refreshManifestFiles(root, noteID, noteType, title); err != nil {
			return nil, err
		}
	}
	return changed, nil
}

// DeleteFile deletes one file under structure/ or asset/ (manifest.json cannot be deleted).
func (s *NoteStorage) DeleteFile(noteID string, noteType protocol.NoteType, title, path string) error {
	if _, err := ValidateDeletablePath(path); err != nil {
		return noteRefusedErr(err.Error())
	}
	root, err := s.NoteDir(noteID)
	if err != nil {
		return err
	}
	abs := filepath.Join(root, filepath.FromSlash(path))
	info, err := os.Stat(abs)
	if err != nil || info.IsDir() {
		return noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
	}
	if err := os.Remove(abs); err != nil {
		return internalErr("delete note file", err)
	}
	return refreshManifestFiles(root, noteID, noteType, title)
}

// SyncManifestTitle updates title inside manifest.json after note.update.
func (s *NoteStorage) SyncManifestTitle(noteID string, noteType protocol.NoteType, title string) error {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return refreshManifestFiles(root, noteID, noteType, title)
}

// SetManifestInTree updates the inTree visibility flag inside manifest.json.
func (s *NoteStorage) SetManifestInTree(noteID string, noteType protocol.NoteType, title string, inTree *bool) error {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return err
	}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	manifestAbs := filepath.Join(root, ManifestFile)
	var manifest NoteManifest
	if raw, err := os.ReadFile(manifestAbs); err == nil {
		if parsed, err := ParseManifest(string(raw)); err == nil {
			manifest = parsed
		} else {
			manifest = DefaultManifest(noteID, noteType, title)
		}
	} else {
		manifest = DefaultManifest(noteID, noteType, title)
	}
	manifest.InTree = inTree
	encoded, err := SerializeManifest(&manifest)
	if err != nil {
		return err
	}
	if err := core.WriteAtomic(manifestAbs, []byte(encoded)); err != nil {
		return internalErr("write manifest inTree", err)
	}
	return refreshManifestFiles(root, noteID, noteType, title)
}

// MaterializeDirectory reconciles live `<home>/note/<id>/` to the exact files map,
// skipping byte-identical files to preserve inodes and avoid redundant fsyncs.
func (s *NoteStorage) MaterializeDirectory(
	noteID string,
	noteType protocol.NoteType,
	title string,
	files map[string][]byte,
) ([]protocol.NoteFileMeta, []string, error) {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return nil, nil, err
	}
	for _, relDir := range protocol.TypeSpec(noteType).DefaultDirs {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(relDir)), 0o755); err != nil {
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
				_ = os.Remove(filepath.Join(root, filepath.FromSlash(oldRel)))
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
		abs := filepath.Join(root, filepath.FromSlash(rel))
		hash := SHA256Hex(data)

		var updatedAt int64
		unchanged := false
		if _, exists := current[rel]; exists {
			if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() && info.Size() == int64(len(data)) {
				if existingHash, mtime, hErr := s.cachedFileHash(abs, info); hErr == nil && existingHash == hash {
					unchanged = true
					updatedAt = mtime
				}
			}
		}
		if !unchanged {
			if err := core.WriteAtomic(abs, data); err != nil {
				return nil, nil, internalErr("materialize file", err)
			}
			info, err := os.Stat(abs)
			if err != nil {
				return nil, nil, internalErr("stat materialized file", err)
			}
			mtime := info.ModTime().UnixMilli()
			if mtime <= 0 {
				mtime = s.clock.NowMS()
			}
			updatedAt = mtime
			s.mu.Lock()
			s.fileHashCache.Insert(fileHashKey{abs: abs, size: info.Size(), mtime: mtime}, hash)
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
	srcRoot, err := s.NoteDir(noteID)
	if err != nil {
		return "", 0, err
	}
	if _, statErr := os.Stat(srcRoot); errors.Is(statErr, os.ErrNotExist) {
		return "", 0, internalErr("note directory does not exist for snapshotting", nil)
	}
	storageID = core.NewID()
	dstRoot, err := s.SnapshotDir(noteID, storageID)
	if err != nil {
		return "", 0, err
	}
	files, err := collectRelativeFiles(srcRoot, false)
	if err != nil {
		return "", 0, internalErr("scan note for snapshot", err)
	}
	for rel, abs := range files {
		data, err := os.ReadFile(abs)
		if err != nil {
			return "", 0, internalErr("read file for snapshot", err)
		}
		totalBytes += int64(len(data))
		if err := core.WriteAtomic(filepath.Join(dstRoot, filepath.FromSlash(rel)), data); err != nil {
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

	live, err := s.NoteDir(noteID)
	if err != nil {
		return err
	}
	if err := os.RemoveAll(live); err != nil {
		return internalErr("delete live note dir", err)
	}
	snapRoot, err := core.NewRootedPath(s.snapshotRoot)
	if err == nil {
		if snapDir, jErr := snapRoot.Join(noteID); jErr == nil {
			_ = os.RemoveAll(snapDir)
		}
	}
	return nil
}

func (s *NoteStorage) resolveFramePath(root string, preview *protocol.NotePreview) {
	var resolved *string
	if rel, ok := PreviewFrameAsset(*preview); ok {
		if zone, err := ValidateNotePath(rel); err == nil && zone == NotePathZoneAsset {
			if rooted, err := core.NewRootedPath(root); err == nil {
				if confined, err := rooted.Join(filepath.FromSlash(rel)); err == nil {
					if info, statErr := os.Stat(confined); statErr == nil && !info.IsDir() {
						resolved = &confined
					}
				}
			}
		}
	}
	SetPreviewFramePath(preview, resolved)
}

// HydratePreview populates local frame paths on a cached NotePreview.
func (s *NoteStorage) HydratePreview(noteID string, preview *protocol.NotePreview) {
	if root, err := s.NoteDir(noteID); err == nil {
		s.resolveFramePath(root, preview)
	}
}

// Preview extracts (or serves from memory/`.preview.json` dot-prefix cache) a NotePreview keyed by (noteID, seq).
func (s *NoteStorage) Preview(noteID string, noteType protocol.NoteType, seq int64) protocol.NotePreview {
	s.mu.Lock()
	if entry, ok := s.previewCache.Get(noteID); ok && entry.seq == seq {
		s.mu.Unlock()
		return entry.preview
	}
	s.mu.Unlock()

	root, err := s.NoteDir(noteID)
	if err != nil {
		return ExtractNotePreview(noteType, nil)
	}
	cacheFile := filepath.Join(root, previewCacheFile)
	if disk, err := core.ReadJSON[storedPreviewCache](cacheFile); err == nil &&
		disk.SchemaVersion == previewCacheVersion && disk.Seq == seq {
		s.resolveFramePath(root, &disk.Preview)
		s.mu.Lock()
		s.previewCache.Insert(noteID, previewCacheEntry{seq: seq, preview: disk.Preview})
		s.mu.Unlock()
		return disk.Preview
	}

	files := make(map[string][]byte)
	if paths, err := collectRelativeFiles(root, false); err == nil {
		for rel, abs := range paths {
			if strings.HasPrefix(rel, "structure/") {
				if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() && info.Size() <= previewStructureMaxBytes {
					if data, rErr := os.ReadFile(abs); rErr == nil {
						files[rel] = data
					}
				}
			} else if strings.HasPrefix(rel, "asset/") {
				files[rel] = nil
			}
		}
	}

	preview := ExtractNotePreview(noteType, files)
	s.resolveFramePath(root, &preview)

	if info, statErr := os.Stat(root); statErr == nil && info.IsDir() {
		_ = core.WriteJSONAtomic(cacheFile, storedPreviewCache{
			SchemaVersion: previewCacheVersion,
			Seq:           seq,
			Preview:       preview,
		}, false)
	}
	s.mu.Lock()
	s.previewCache.Insert(noteID, previewCacheEntry{seq: seq, preview: preview})
	s.mu.Unlock()
	return preview
}

// Cover reads the cover metadata for noteID from `.cover.json` or manifest fallback.
func (s *NoteStorage) Cover(noteID string) *protocol.NoteCover {
	s.mu.Lock()
	if entry, ok := s.coverCache.Get(noteID); ok {
		s.mu.Unlock()
		return entry.cover
	}
	s.mu.Unlock()

	cover := s.readCoverFromDisk(noteID)
	s.mu.Lock()
	s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: cover})
	s.mu.Unlock()
	return cover
}

func (s *NoteStorage) readCoverFromDisk(noteID string) *protocol.NoteCover {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return nil
	}
	if meta, err := core.ReadJSON[storedCoverMeta](filepath.Join(root, coverMetaFile)); err == nil && isSafeCoverFile(meta.File) {
		abs := filepath.Join(root, filepath.FromSlash(meta.File))
		if info, statErr := os.Stat(abs); statErr == nil && !info.IsDir() {
			wire := coverWire(noteID, abs, meta)
			return &wire
		}
	}
	rawManifest, err := os.ReadFile(filepath.Join(root, ManifestFile))
	if err != nil {
		return nil
	}
	manifest, err := ParseManifest(string(rawManifest))
	if err != nil {
		return nil
	}
	rawCover, ok := manifest.Meta["cover"]
	if !ok {
		return nil
	}
	var mc manifestCoverMeta
	if err := json.Unmarshal(rawCover, &mc); err != nil || !isSafeCoverFile(mc.AssetPath) {
		return nil
	}
	abs := filepath.Join(root, filepath.FromSlash(mc.AssetPath))
	if info, statErr := os.Stat(abs); statErr != nil || info.IsDir() {
		return nil
	}
	ap := mc.AssetPath
	stored := storedCoverMeta{
		File:      mc.AssetPath,
		Mime:      mc.Mime,
		Seq:       0,
		Width:     mc.Width,
		Height:    mc.Height,
		AssetPath: &ap,
		FocalY:    mc.FocalY,
		Source:    mc.Source,
		Prompt:    mc.Prompt,
		UpdatedAt: mc.UpdatedAt,
	}
	wire := coverWire(noteID, abs, stored)
	return &wire
}

func cleanupDotCoverFiles(root string, keep string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".cover") && name != coverMetaFile && name != keep {
			_ = os.Remove(filepath.Join(root, name))
		}
	}
}

func cleanupAssetCoverFiles(root string, keepRel string) []string {
	var deleted []string
	entries, err := os.ReadDir(filepath.Join(root, AssetDir))
	if err != nil {
		return deleted
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "cover.") {
			rel := "asset/" + name
			if rel != keepRel {
				_ = os.Remove(filepath.Join(root, AssetDir, name))
				deleted = append(deleted, rel)
			}
		}
	}
	sort.Strings(deleted)
	return deleted
}

func updateManifestCover(root, noteID string, noteType protocol.NoteType, title string, cm *manifestCoverMeta) (bool, error) {
	manifestAbs := filepath.Join(root, ManifestFile)
	_, statErr := os.Stat(manifestAbs)
	exists := statErr == nil
	if !exists && cm == nil {
		return false, nil
	}
	var manifest NoteManifest
	if exists {
		raw, err := os.ReadFile(manifestAbs)
		if err != nil {
			return false, internalErr("read manifest for cover update", err)
		}
		if parsed, err := ParseManifest(string(raw)); err == nil {
			manifest = parsed
		} else {
			manifest = DefaultManifest(noteID, noteType, title)
		}
	} else {
		manifest = DefaultManifest(noteID, noteType, title)
	}
	manifest.ID = noteID
	manifest.NoteType = noteType
	manifest.Title = title
	if strings.TrimSpace(manifest.Entry) == "" {
		manifest.Entry = protocol.TypeSpec(noteType).EntryPath
	}
	_, hadCover := manifest.Meta["cover"]
	if cm != nil {
		if manifest.Meta == nil {
			manifest.Meta = make(map[string]json.RawMessage)
		}
		enc, err := json.Marshal(cm)
		if err != nil {
			return false, internalErr("marshal manifest cover", err)
		}
		manifest.Meta["cover"] = enc
	} else if manifest.Meta != nil {
		delete(manifest.Meta, "cover")
	}

	filesMap, err := collectRelativeFiles(root, false)
	if err != nil {
		return false, internalErr("scan files for cover manifest", err)
	}
	list := make([]string, 0, len(filesMap))
	for rel := range filesMap {
		if rel != ManifestFile {
			list = append(list, rel)
		}
	}
	sort.Strings(list)
	manifest.Files = list

	encoded, err := SerializeManifest(&manifest)
	if err != nil {
		return false, err
	}
	if err := core.WriteAtomic(manifestAbs, []byte(encoded)); err != nil {
		return false, internalErr("write manifest cover", err)
	}
	return cm != nil || hadCover, nil
}

func (s *NoteStorage) fileMetaFor(root, rel string) (protocol.NoteFileMeta, error) {
	abs := filepath.Join(root, filepath.FromSlash(rel))
	data, err := os.ReadFile(abs)
	if err != nil {
		return protocol.NoteFileMeta{}, internalErr("read file meta", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return protocol.NoteFileMeta{}, internalErr("stat file meta", err)
	}
	mtime := info.ModTime().UnixMilli()
	if mtime <= 0 {
		mtime = s.clock.NowMS()
	}
	return protocol.NoteFileMeta{
		Path:      rel,
		Mime:      InferMIME(rel),
		Size:      int64(len(data)),
		Hash:      SHA256Hex(data),
		UpdatedAt: mtime,
	}, nil
}

// MutateCover sets, repositions, or clears a note cover image (`asset/cover.<hash>.<ext>` or `.cover-*` capture).
func (s *NoteStorage) MutateCover(
	noteID string,
	noteType protocol.NoteType,
	title string,
	currentSeq int64,
	req protocol.NoteCoverSetRequest,
) (CoverMutation, error) {
	root, err := s.NoteDir(noteID)
	if err != nil {
		return CoverMutation{}, err
	}
	if req.Clear != nil && *req.Clear {
		_ = os.Remove(filepath.Join(root, coverMetaFile))
		cleanupDotCoverFiles(root, "")
		deleted := cleanupAssetCoverFiles(root, "")
		manifestChanged, err := updateManifestCover(root, noteID, noteType, title, nil)
		if err != nil {
			return CoverMutation{}, err
		}
		var written []protocol.NoteFileMeta
		if manifestChanged {
			if _, statErr := os.Stat(filepath.Join(root, ManifestFile)); statErr == nil {
				if fm, err := s.fileMetaFor(root, ManifestFile); err == nil {
					written = append(written, fm)
				}
			}
		}
		s.mu.Lock()
		s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: nil})
		s.mu.Unlock()
		return CoverMutation{
			Cover:            nil,
			WrittenFiles:     written,
			DeletedFiles:     deleted,
			TouchedDirectory: len(deleted) > 0 || manifestChanged,
		}, nil
	}

	source := cleanOptStr(req.Source)
	prompt := cleanOptStr(req.Prompt)
	focalY, err := clampFocalY(req.FocalY)
	if err != nil {
		return CoverMutation{}, err
	}

	// Focal-only update.
	if req.AssetPath == nil && req.Data == nil && req.Mime == nil {
		if focalY == nil {
			return CoverMutation{}, noteRefusedErr("note.cover.set requires clear, focalY, assetPath, or data/mime")
		}
		existing := s.Cover(noteID)
		if existing == nil {
			return CoverMutation{}, noteRefusedErr("no existing cover to reposition")
		}
		nowAt := s.clock.NowMS()
		stored, err := core.ReadJSON[storedCoverMeta](filepath.Join(root, coverMetaFile))
		if err != nil {
			fileRel := filepath.Base(existing.Path)
			if existing.AssetPath != nil {
				fileRel = *existing.AssetPath
			}
			stored = storedCoverMeta{
				File:      fileRel,
				Mime:      existing.Mime,
				Seq:       existing.Seq,
				Width:     existing.Width,
				Height:    existing.Height,
				AssetPath: existing.AssetPath,
				Source:    existing.Source,
				Prompt:    existing.Prompt,
				UpdatedAt: existing.UpdatedAt,
			}
		}
		stored.FocalY = focalY
		stored.UpdatedAt = nowAt
		if err := core.WriteJSONAtomic(filepath.Join(root, coverMetaFile), stored, false); err != nil {
			return CoverMutation{}, internalErr("write cover meta", err)
		}
		var written []protocol.NoteFileMeta
		touched := false
		if stored.AssetPath != nil {
			mc := manifestCoverMeta{
				AssetPath: *stored.AssetPath,
				Mime:      stored.Mime,
				Width:     stored.Width,
				Height:    stored.Height,
				FocalY:    stored.FocalY,
				Source:    stored.Source,
				Prompt:    stored.Prompt,
				UpdatedAt: nowAt,
			}
			changed, err := updateManifestCover(root, noteID, noteType, title, &mc)
			if err != nil {
				return CoverMutation{}, err
			}
			if changed {
				touched = true
				if fm, err := s.fileMetaFor(root, ManifestFile); err == nil {
					written = append(written, fm)
				}
			}
		}
		wire := coverWire(noteID, filepath.Join(root, filepath.FromSlash(stored.File)), stored)
		s.mu.Lock()
		s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: &wire})
		s.mu.Unlock()
		return CoverMutation{Cover: &wire, WrittenFiles: written, TouchedDirectory: touched}, nil
	}

	// Upload or assetPath cover.
	var data []byte
	var canonicalMIME, ext string
	var width, height *uint32
	if req.AssetPath != nil && strings.TrimSpace(*req.AssetPath) != "" {
		rawAP := strings.TrimSpace(*req.AssetPath)
		if presetName, isPreset := strings.CutPrefix(rawAP, "preset:"); isPreset {
			presetData, w, h, ok := renderPresetCoverPNG(presetName)
			if !ok {
				return CoverMutation{}, noteRefusedErr(fmt.Sprintf("unknown cover preset %q", rawAP))
			}
			if source == nil {
				source = new("preset")
			}
			return s.persistDirectoryCover(root, noteID, noteType, title, currentSeq+1, presetData, "image/png", "png", &w, &h, focalY, source, prompt)
		}
		zone, err := ValidateNotePath(rawAP)
		if err != nil || zone != NotePathZoneAsset {
			return CoverMutation{}, noteRefusedErr("cover assetPath must reside under asset/")
		}
		data, err = os.ReadFile(filepath.Join(root, filepath.FromSlash(rawAP)))
		if err != nil {
			return CoverMutation{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", rawAP, title))
		}
		if len(data) > AssetFileMaxBytes {
			return CoverMutation{}, noteRefusedErr(fmt.Sprintf("cover exceeds %d byte limit", AssetFileMaxBytes))
		}
		m, e, w, h, err := ValidateImageBytes(data, false)
		if err != nil {
			return CoverMutation{}, err
		}
		canonicalMIME, ext = m, e
		width, height = &w, &h
		if req.Width != nil {
			width = req.Width
		}
		if req.Height != nil {
			height = req.Height
		}
		if source == nil {
			source = new("asset")
		}
		return s.persistDirectoryCover(root, noteID, noteType, title, currentSeq+1, data, canonicalMIME, ext, width, height, focalY, source, prompt)
	}

	mimeRaw := ""
	if req.Mime != nil {
		mimeRaw = *req.Mime
	}
	var ok bool
	canonicalMIME, ext, ok = coverExtForMIME(mimeRaw)
	if !ok {
		return CoverMutation{}, noteRefusedErr("cover mime must be image/png, image/jpeg, or image/webp")
	}
	rawB64 := ""
	if req.Data != nil {
		rawB64 = strings.TrimSpace(*req.Data)
	}
	data, err = base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return CoverMutation{}, noteRefusedErr(fmt.Sprintf("cover: invalid base64 content: %v", err))
	}
	if len(data) == 0 {
		return CoverMutation{}, noteRefusedErr("cover image data is empty")
	}
	if len(data) > coverMaxBytes {
		return CoverMutation{}, noteRefusedErr(fmt.Sprintf("cover exceeds %d byte limit", coverMaxBytes))
	}
	detectedMIME, _, inferredW, inferredH, err := ValidateImageBytes(data, false)
	if err != nil {
		return CoverMutation{}, err
	}
	if detectedMIME != canonicalMIME {
		return CoverMutation{}, noteRefusedErr(fmt.Sprintf("cover bytes do not match %s", canonicalMIME))
	}
	width, height = &inferredW, &inferredH
	if req.Width != nil {
		width = req.Width
	}
	if req.Height != nil {
		height = req.Height
	}

	isCapture := req.Seq != nil && (source == nil || *source == "capture")
	if !isCapture {
		if source == nil {
			source = new("upload")
		}
		return s.persistDirectoryCover(root, noteID, noteType, title, currentSeq+1, data, canonicalMIME, ext, width, height, focalY, source, prompt)
	}

	seq := *req.Seq
	if existing := s.Cover(noteID); existing != nil && existing.Seq > seq {
		return CoverMutation{Cover: existing}, nil
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return CoverMutation{}, internalErr("mkdir note root for capture cover", err)
	}
	nowAt := s.clock.NowMS()
	filename := fmt.Sprintf(".cover-%d-%d.%s", seq, nowAt, ext)
	stored := storedCoverMeta{
		File:      filename,
		Mime:      canonicalMIME,
		Seq:       seq,
		Width:     width,
		Height:    height,
		FocalY:    focalY,
		Source:    source,
		Prompt:    prompt,
		UpdatedAt: nowAt,
	}
	coverAbs := filepath.Join(root, filename)
	if err := core.WriteAtomic(coverAbs, data); err != nil {
		return CoverMutation{}, internalErr("write capture cover", err)
	}
	if err := core.WriteJSONAtomic(filepath.Join(root, coverMetaFile), stored, false); err != nil {
		return CoverMutation{}, internalErr("write capture cover meta", err)
	}
	cleanupDotCoverFiles(root, filename)

	wire := coverWire(noteID, coverAbs, stored)
	s.mu.Lock()
	s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: &wire})
	s.mu.Unlock()
	return CoverMutation{Cover: &wire}, nil
}

func (s *NoteStorage) persistDirectoryCover(
	root, noteID string,
	noteType protocol.NoteType,
	title string,
	nextSeq int64,
	data []byte,
	canonicalMIME, ext string,
	width, height *uint32,
	focalY *float64,
	source, prompt *string,
) (CoverMutation, error) {
	if err := os.MkdirAll(filepath.Join(root, AssetDir), 0o755); err != nil {
		return CoverMutation{}, internalErr("mkdir asset dir", err)
	}
	nowAt := s.clock.NowMS()
	rel := fmt.Sprintf("asset/cover.%s.%s", SHA256Hex(data)[:coverHashChars], ext)
	abs := filepath.Join(root, filepath.FromSlash(rel))

	filesMap, err := collectRelativeFiles(root, false)
	if err != nil {
		return CoverMutation{}, internalErr("scan files for cover limit", err)
	}
	if _, exists := filesMap[rel]; !exists && len(filesMap) >= FileMaxCount {
		return CoverMutation{}, noteRefusedErr(fmt.Sprintf("note exceeds %d file limit", FileMaxCount))
	}

	if err := core.WriteAtomic(abs, data); err != nil {
		return CoverMutation{}, internalErr("write directory cover", err)
	}
	deleted := cleanupAssetCoverFiles(root, rel)
	cleanupDotCoverFiles(root, "")

	mc := manifestCoverMeta{
		AssetPath: rel,
		Mime:      canonicalMIME,
		Width:     width,
		Height:    height,
		FocalY:    focalY,
		Source:    source,
		Prompt:    prompt,
		UpdatedAt: nowAt,
	}
	if _, err := updateManifestCover(root, noteID, noteType, title, &mc); err != nil {
		return CoverMutation{}, err
	}

	ap := rel
	stored := storedCoverMeta{
		File:      rel,
		Mime:      canonicalMIME,
		Seq:       nextSeq,
		Width:     width,
		Height:    height,
		AssetPath: &ap,
		FocalY:    focalY,
		Source:    source,
		Prompt:    prompt,
		UpdatedAt: nowAt,
	}
	if err := core.WriteJSONAtomic(filepath.Join(root, coverMetaFile), stored, false); err != nil {
		return CoverMutation{}, internalErr("write cover meta", err)
	}
	wire := coverWire(noteID, abs, stored)
	s.mu.Lock()
	s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: &wire})
	s.mu.Unlock()

	f1, err := s.fileMetaFor(root, rel)
	if err != nil {
		return CoverMutation{}, err
	}
	f2, err := s.fileMetaFor(root, ManifestFile)
	if err != nil {
		return CoverMutation{}, err
	}
	return CoverMutation{
		Cover:            &wire,
		WrittenFiles:     []protocol.NoteFileMeta{f1, f2},
		DeletedFiles:     deleted,
		TouchedDirectory: true,
	}, nil
}

func renderPresetCoverPNG(name string) ([]byte, uint32, uint32, bool) {
	var top, bot color.RGBA
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "morning":
		top = color.RGBA{R: 0xF5, G: 0xE7, B: 0xCE, A: 0xFF}
		bot = color.RGBA{R: 0xD8, G: 0xE6, B: 0xC8, A: 0xFF}
	case "day":
		top = color.RGBA{R: 0xDF, G: 0xEC, B: 0xF5, A: 0xFF}
		bot = color.RGBA{R: 0xE9, G: 0xF0, B: 0xDC, A: 0xFF}
	case "evening", "dusk":
		top = color.RGBA{R: 0xE8, G: 0xC2, B: 0xA2, A: 0xFF}
		bot = color.RGBA{R: 0x7A, G: 0x86, B: 0x9E, A: 0xFF}
	case "night":
		top = color.RGBA{R: 0x22, G: 0x28, B: 0x38, A: 0xFF}
		bot = color.RGBA{R: 0x35, G: 0x45, B: 0x54, A: 0xFF}
	case "paper":
		top = color.RGBA{R: 0xF6, G: 0xF4, B: 0xEE, A: 0xFF}
		bot = color.RGBA{R: 0xEB, G: 0xE6, B: 0xDA, A: 0xFF}
	default:
		return nil, 0, 0, false
	}
	const w, h = 640, 200
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		t := float64(y) / float64(h-1)
		c := color.RGBA{
			R: uint8(float64(top.R)*(1-t) + float64(bot.R)*t),
			G: uint8(float64(top.G)*(1-t) + float64(bot.G)*t),
			B: uint8(float64(top.B)*(1-t) + float64(bot.B)*t),
			A: 0xFF,
		}
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, 0, 0, false
	}
	return buf.Bytes(), w, h, true
}
