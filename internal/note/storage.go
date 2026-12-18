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
	"vibevalley.dev/vibevalley/pkg/cache"
	"vibevalley.dev/vibevalley/pkg/core"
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

type storedPreviewCache struct {
	SchemaVersion uint32               `json:"schemaVersion"`
	Seq           int64                `json:"seq"`
	Preview       protocol.NotePreview `json:"preview"`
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

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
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
	if maxBytes := zone.MaxBytes(); len(data) > maxBytes {
		return nil, noteRefusedErr(fmt.Sprintf("%s exceeds %d byte limit", item.Path, maxBytes))
	}
	return data, nil
}

func (s *NoteStorage) cachedFileHash(root *os.Root, rootDir, rel string, info os.FileInfo) (string, int64, error) {
	mtime := info.ModTime().UnixMilli()
	if mtime <= 0 {
		mtime = s.clock.NowMS()
	}
	key := fileHashKey{abs: filepath.Join(rootDir, filepath.FromSlash(rel)), size: info.Size(), mtime: mtime}
	s.mu.Lock()
	if h, ok := s.fileHashCache.Get(key); ok {
		s.mu.Unlock()
		return h, mtime, nil
	}
	s.mu.Unlock()

	data, err := root.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		return "", mtime, err
	}
	h := SHA256Hex(data)
	s.mu.Lock()
	s.fileHashCache.Insert(key, h)
	s.mu.Unlock()
	return h, mtime, nil
}

func loadManifestOrDefault(root *os.Root, noteID string, noteType protocol.NoteType, title string) NoteManifest {
	if raw, err := root.ReadFile(ManifestFile); err == nil {
		if parsed, err := ParseManifest(string(raw)); err == nil {
			return parsed
		}
	}
	return DefaultManifest(noteID, noteType, title)
}

func writeManifestWithFiles(root *os.Root, manifest *NoteManifest) error {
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

	encoded, err := SerializeManifest(manifest)
	if err != nil {
		return err
	}
	if err := writeRootAtomic(root, ManifestFile, []byte(encoded)); err != nil {
		return internalErr("write manifest.json", err)
	}
	return nil
}

func refreshManifestFiles(root *os.Root, noteID string, noteType protocol.NoteType, title string) error {
	manifest := loadManifestOrDefault(root, noteID, noteType, title)
	manifest.ID = noteID
	manifest.NoteType = noteType
	if trimmed := strings.TrimSpace(title); trimmed != "" {
		manifest.Title = trimmed
	}
	if strings.TrimSpace(manifest.Entry) == "" {
		manifest.Entry = protocol.TypeSpec(noteType).EntryPath
	}
	return writeManifestWithFiles(root, &manifest)
}

func (s *NoteStorage) fileMetaFor(root *os.Root, rel string) (protocol.NoteFileMeta, error) {
	cleanRel := filepath.FromSlash(rel)
	data, err := root.ReadFile(cleanRel)
	if err != nil {
		return protocol.NoteFileMeta{}, internalErr("read file meta", err)
	}
	info, err := root.Stat(cleanRel)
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

// InitDirectory initializes `<home>/note/<id>/` with starter files for noteType plus any overrides.
func (s *NoteStorage) InitDirectory(
	id string,
	noteType protocol.NoteType,
	title string,
	entryOverride *string,
	initialFiles []protocol.NoteFileWriteItem,
) (InitDirectoryResult, error) {
	root, rootDir, err := s.ensureNoteRoot(id)
	if err != nil {
		return InitDirectoryResult{}, err
	}
	defer root.Close()

	starter := StarterDirectoryFor(id, noteType, title)
	for _, relDir := range starter.Dirs {
		if err := root.MkdirAll(filepath.FromSlash(relDir), 0o755); err != nil {
			return InitDirectoryResult{}, internalErr("create starter dir", err)
		}
	}
	for _, f := range starter.Files {
		if err := writeRootAtomic(root, f.Path, []byte(f.Content)); err != nil {
			return InitDirectoryResult{}, internalErr("write starter file", err)
		}
	}
	if entryOverride != nil {
		entryPath := protocol.TypeSpec(noteType).EntryPath
		enc := protocol.NoteFileEncodingUtf8
		item := protocol.NoteFileWriteItem{Path: entryPath, Content: *entryOverride, Encoding: &enc}
		zone, err := ValidateNotePath(item.Path)
		if err != nil {
			return InitDirectoryResult{}, noteRefusedErr(err.Error())
		}
		data, err := decodeWriteBytes(item, zone)
		if err != nil {
			return InitDirectoryResult{}, err
		}
		if err := writeRootAtomic(root, item.Path, data); err != nil {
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
		if err := writeRootAtomic(root, item.Path, data); err != nil {
			return InitDirectoryResult{}, internalErr("write initial file", err)
		}
	}
	if _, err := root.Stat(ManifestFile); errors.Is(err, os.ErrNotExist) {
		encoded, err := SerializeManifest(&starter.Manifest)
		if err != nil {
			return InitDirectoryResult{}, err
		}
		if err := writeRootAtomic(root, ManifestFile, []byte(encoded)); err != nil {
			return InitDirectoryResult{}, internalErr("write manifest", err)
		}
	}
	if err := refreshManifestFiles(root, id, noteType, title); err != nil {
		return InitDirectoryResult{}, err
	}

	metas, err := s.listDirFiles(root, rootDir, "")
	if err != nil {
		return InitDirectoryResult{}, err
	}
	if len(metas) > FileMaxCount {
		return InitDirectoryResult{}, noteRefusedErr(fmt.Sprintf("note exceeds %d file limit", FileMaxCount))
	}
	raw := make(map[string][]byte, len(metas))
	for _, m := range metas {
		data, err := root.ReadFile(filepath.FromSlash(m.Path))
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
	root, rootDir, err := s.openNoteRoot(id)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []protocol.NoteFileMeta{}, nil
		}
		return nil, err
	}
	defer root.Close()
	return s.listDirFiles(root, rootDir, prefix)
}

// ReadRawEntry reads one raw managed file without scanning sibling assets.
func (s *NoteStorage) ReadRawEntry(noteID, relPath string) ([]byte, bool, error) {
	if _, err := ValidateNotePath(relPath); err != nil {
		return nil, false, noteRefusedErr(err.Error())
	}
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	defer root.Close()

	data, err := root.ReadFile(filepath.FromSlash(relPath))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, internalErr("read raw entry", err)
	}
	return data, true, nil
}

// WriteFiles validates paths, enforces optimistic ExpectedHash (returning BizCodeNoteRefused on conflict),
// writes files atomically inside *os.Root, and refreshes manifest.json.
func (s *NoteStorage) WriteFiles(
	noteID string,
	noteType protocol.NoteType,
	title string,
	items []protocol.NoteFileWriteItem,
) ([]protocol.NoteFileMeta, error) {
	root, rootDir, err := s.ensureNoteRoot(noteID)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	if err := root.MkdirAll(StructureDir, 0o755); err != nil {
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
			cleanRel := filepath.FromSlash(item.Path)
			current := ""
			if info, statErr := root.Stat(cleanRel); statErr == nil && !info.IsDir() {
				diskBytes, readErr := root.ReadFile(cleanRel)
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
		cleanRel := filepath.FromSlash(dec.path)
		if err := writeRootAtomic(root, dec.path, dec.bytes); err != nil {
			return nil, internalErr("write note file", err)
		}
		info, err := root.Stat(cleanRel)
		if err != nil {
			return nil, internalErr("stat written note file", err)
		}
		hash := SHA256Hex(dec.bytes)
		mtime := info.ModTime().UnixMilli()
		if mtime <= 0 {
			mtime = s.clock.NowMS()
		}
		s.mu.Lock()
		s.fileHashCache.Insert(fileHashKey{abs: filepath.Join(rootDir, cleanRel), size: info.Size(), mtime: mtime}, hash)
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
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
		}
		return err
	}
	defer root.Close()

	cleanRel := filepath.FromSlash(path)
	info, err := root.Stat(cleanRel)
	if err != nil || info.IsDir() {
		return noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", path, title))
	}
	if err := root.Remove(cleanRel); err != nil {
		return internalErr("delete note file", err)
	}
	return refreshManifestFiles(root, noteID, noteType, title)
}

// SyncManifestTitle updates title inside manifest.json after note.update.
func (s *NoteStorage) SyncManifestTitle(noteID string, noteType protocol.NoteType, title string) error {
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer root.Close()
	return refreshManifestFiles(root, noteID, noteType, title)
}

// SetManifestInTree updates the inTree visibility flag inside manifest.json.
func (s *NoteStorage) SetManifestInTree(noteID string, noteType protocol.NoteType, title string, inTree *bool) error {
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	defer root.Close()

	manifest := loadManifestOrDefault(root, noteID, noteType, title)
	manifest.InTree = inTree
	encoded, err := SerializeManifest(&manifest)
	if err != nil {
		return err
	}
	if err := writeRootAtomic(root, ManifestFile, []byte(encoded)); err != nil {
		return internalErr("write manifest inTree", err)
	}
	return refreshManifestFiles(root, noteID, noteType, title)
}

func (s *NoteStorage) resolveFramePath(root *os.Root, rootDir string, preview *protocol.NotePreview) {
	var resolved *string
	if rel, ok := PreviewFrameAsset(*preview); ok {
		if zone, err := ValidateNotePath(rel); err == nil && zone == NotePathZoneAsset {
			cleanRel := filepath.FromSlash(rel)
			if info, statErr := root.Stat(cleanRel); statErr == nil && !info.IsDir() {
				confined := filepath.Join(rootDir, cleanRel)
				resolved = &confined
			}
		}
	}
	SetPreviewFramePath(preview, resolved)
}

// HydratePreview populates local frame paths on a cached NotePreview.
func (s *NoteStorage) HydratePreview(noteID string, preview *protocol.NotePreview) {
	root, rootDir, err := s.openNoteRoot(noteID)
	if err != nil {
		return
	}
	defer root.Close()
	s.resolveFramePath(root, rootDir, preview)
}

// Preview extracts (or serves from memory/`.preview.json` dot-prefix cache) a NotePreview keyed by (noteID, seq).
func (s *NoteStorage) Preview(noteID string, noteType protocol.NoteType, seq int64) protocol.NotePreview {
	s.mu.Lock()
	if entry, ok := s.previewCache.Get(noteID); ok && entry.seq == seq {
		s.mu.Unlock()
		return entry.preview
	}
	s.mu.Unlock()

	root, rootDir, err := s.openNoteRoot(noteID)
	if err != nil {
		preview := ExtractNotePreview(noteType, nil)
		if errors.Is(err, os.ErrNotExist) {
			s.mu.Lock()
			s.previewCache.Insert(noteID, previewCacheEntry{seq: seq, preview: preview})
			s.mu.Unlock()
		}
		return preview
	}
	defer root.Close()

	if disk, err := readRootJSON[storedPreviewCache](root, previewCacheFile); err == nil &&
		disk.SchemaVersion == previewCacheVersion && disk.Seq == seq {
		s.resolveFramePath(root, rootDir, &disk.Preview)
		s.mu.Lock()
		s.previewCache.Insert(noteID, previewCacheEntry{seq: seq, preview: disk.Preview})
		s.mu.Unlock()
		return disk.Preview
	}

	files := make(map[string][]byte)
	if paths, err := collectRelativeFiles(root, false); err == nil {
		for rel := range paths {
			if strings.HasPrefix(rel, "structure/") {
				cleanRel := filepath.FromSlash(rel)
				if info, statErr := root.Stat(cleanRel); statErr == nil && !info.IsDir() && info.Size() <= previewStructureMaxBytes {
					if data, rErr := root.ReadFile(cleanRel); rErr == nil {
						files[rel] = data
					}
				}
			} else if strings.HasPrefix(rel, "asset/") {
				files[rel] = nil
			}
		}
	}

	preview := ExtractNotePreview(noteType, files)
	s.resolveFramePath(root, rootDir, &preview)
	_ = writeRootJSONAtomic(root, previewCacheFile, storedPreviewCache{
		SchemaVersion: previewCacheVersion,
		Seq:           seq,
		Preview:       preview,
	})
	s.mu.Lock()
	s.previewCache.Insert(noteID, previewCacheEntry{seq: seq, preview: preview})
	s.mu.Unlock()
	return preview
}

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

// CoverMutation is the result of a directory-aware cover mutation (set or clear).
type CoverMutation struct {
	Cover            *protocol.NoteCover
	WrittenFiles     []protocol.NoteFileMeta
	DeletedFiles     []string
	TouchedDirectory bool
}

type coverCacheEntry struct {
	present bool
	cover   *protocol.NoteCover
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
	switch chunk := string(b[12:16]); chunk {
	case "VP8X":
		if len(b) < 30 {
			return 0, 0, errors.New("truncated VP8X chunk")
		}
		return 1 + (int(b[24]) | (int(b[25]) << 8) | (int(b[26]) << 16)),
			1 + (int(b[27]) | (int(b[28]) << 8) | (int(b[29]) << 16)), nil
	case "VP8 ":
		if len(b) < 30 || b[23] != 0x9d || b[24] != 0x01 || b[25] != 0x2a {
			return 0, 0, errors.New("invalid VP8 keyframe")
		}
		return int(binary.LittleEndian.Uint16(b[26:28]) & 0x3fff),
			int(binary.LittleEndian.Uint16(b[28:30]) & 0x3fff), nil
	case "VP8L":
		if len(b) < 25 || b[20] != 0x2f {
			return 0, 0, errors.New("invalid VP8L header")
		}
		bits := binary.LittleEndian.Uint32(b[21:25])
		return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, nil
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
	v = min(max(v, 0), 1)
	return &v, nil
}

func (s *NoteStorage) setCoverCache(noteID string, cover *protocol.NoteCover) {
	s.mu.Lock()
	s.coverCache.Insert(noteID, coverCacheEntry{present: true, cover: cover})
	s.mu.Unlock()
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
	s.setCoverCache(noteID, cover)
	return cover
}

func (s *NoteStorage) readCoverFromDisk(noteID string) *protocol.NoteCover {
	root, rootDir, err := s.openNoteRoot(noteID)
	if err != nil {
		return nil
	}
	defer root.Close()

	if meta, err := readRootJSON[storedCoverMeta](root, coverMetaFile); err == nil && isSafeCoverFile(meta.File) {
		cleanRel := filepath.FromSlash(meta.File)
		if info, statErr := root.Stat(cleanRel); statErr == nil && !info.IsDir() {
			wire := coverWire(noteID, filepath.Join(rootDir, cleanRel), meta)
			return &wire
		}
	}
	rawManifest, err := root.ReadFile(ManifestFile)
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
	cleanRel := filepath.FromSlash(mc.AssetPath)
	if info, statErr := root.Stat(cleanRel); statErr != nil || info.IsDir() {
		return nil
	}
	ap := mc.AssetPath
	wire := coverWire(noteID, filepath.Join(rootDir, cleanRel), storedCoverMeta{
		File: mc.AssetPath, Mime: mc.Mime, Width: mc.Width, Height: mc.Height,
		AssetPath: &ap, FocalY: mc.FocalY, Source: mc.Source, Prompt: mc.Prompt, UpdatedAt: mc.UpdatedAt,
	})
	return &wire
}

func cleanupDotCoverFiles(root *os.Root, keep string) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".cover") && name != coverMetaFile && name != keep {
			_ = root.Remove(name)
		}
	}
}

func cleanupAssetCoverFiles(root *os.Root, keepRel string) []string {
	var deleted []string
	entries, err := fs.ReadDir(root.FS(), AssetDir)
	if err != nil {
		return deleted
	}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "cover.") {
			if rel := "asset/" + name; rel != keepRel {
				_ = root.Remove(filepath.Join(AssetDir, name))
				deleted = append(deleted, rel)
			}
		}
	}
	sort.Strings(deleted)
	return deleted
}

func updateManifestCover(root *os.Root, noteID string, noteType protocol.NoteType, title string, cm *manifestCoverMeta) (bool, error) {
	_, statErr := root.Stat(ManifestFile)
	exists := statErr == nil
	if !exists && cm == nil {
		return false, nil
	}
	manifest := loadManifestOrDefault(root, noteID, noteType, title)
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
	if err := writeManifestWithFiles(root, &manifest); err != nil {
		return false, err
	}
	return cm != nil || hadCover, nil
}

func overrideDims(inferredW, inferredH uint32, reqW, reqH *uint32) (*uint32, *uint32) {
	w, h := &inferredW, &inferredH
	if reqW != nil {
		w = reqW
	}
	if reqH != nil {
		h = reqH
	}
	return w, h
}

// MutateCover sets, repositions, or clears a note cover image (`asset/cover.<hash>.<ext>` or `.cover-*` capture).
func (s *NoteStorage) MutateCover(
	noteID string,
	noteType protocol.NoteType,
	title string,
	currentSeq int64,
	req protocol.NoteCoverSetRequest,
) (CoverMutation, error) {
	if _, err := s.NoteDir(noteID); err != nil {
		return CoverMutation{}, err
	}
	if req.Clear != nil && *req.Clear {
		return s.clearCover(noteID, noteType, title)
	}

	source := cleanOptStr(req.Source)
	prompt := cleanOptStr(req.Prompt)
	focalY, err := clampFocalY(req.FocalY)
	if err != nil {
		return CoverMutation{}, err
	}
	if req.AssetPath == nil && req.Data == nil && req.Mime == nil {
		return s.repositionCover(noteID, noteType, title, focalY)
	}
	if req.AssetPath != nil && strings.TrimSpace(*req.AssetPath) != "" {
		return s.setCoverFromAsset(noteID, noteType, title, currentSeq, req, focalY, source, prompt)
	}

	mimeRaw := ""
	if req.Mime != nil {
		mimeRaw = *req.Mime
	}
	canonicalMIME, ext, ok := coverExtForMIME(mimeRaw)
	if !ok {
		return CoverMutation{}, noteRefusedErr("cover mime must be image/png, image/jpeg, or image/webp")
	}
	rawB64 := ""
	if req.Data != nil {
		rawB64 = strings.TrimSpace(*req.Data)
	}
	data, err := base64.StdEncoding.DecodeString(rawB64)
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
	width, height := overrideDims(inferredW, inferredH, req.Width, req.Height)

	if !(req.Seq != nil && (source == nil || *source == "capture")) {
		if source == nil {
			source = new("upload")
		}
		return s.persistDirectoryCover(noteID, noteType, title, currentSeq+1, data, canonicalMIME, ext, width, height, focalY, source, prompt)
	}

	seq := *req.Seq
	if existing := s.Cover(noteID); existing != nil && existing.Seq > seq {
		return CoverMutation{Cover: existing}, nil
	}
	root, rootDir, err := s.ensureNoteRoot(noteID)
	if err != nil {
		return CoverMutation{}, err
	}
	defer root.Close()

	nowAt := s.clock.NowMS()
	filename := fmt.Sprintf(".cover-%d-%d.%s", seq, nowAt, ext)
	stored := storedCoverMeta{
		File: filename, Mime: canonicalMIME, Seq: seq, Width: width, Height: height,
		FocalY: focalY, Source: source, Prompt: prompt, UpdatedAt: nowAt,
	}
	if err := writeRootAtomic(root, filename, data); err != nil {
		return CoverMutation{}, internalErr("write capture cover", err)
	}
	if err := writeRootJSONAtomic(root, coverMetaFile, stored); err != nil {
		return CoverMutation{}, internalErr("write capture cover meta", err)
	}
	cleanupDotCoverFiles(root, filename)

	wire := coverWire(noteID, filepath.Join(rootDir, filename), stored)
	s.setCoverCache(noteID, &wire)
	return CoverMutation{Cover: &wire}, nil
}

func (s *NoteStorage) setCoverFromAsset(
	noteID string, noteType protocol.NoteType, title string, currentSeq int64,
	req protocol.NoteCoverSetRequest, focalY *float64, source, prompt *string,
) (CoverMutation, error) {
	rawAP := strings.TrimSpace(*req.AssetPath)
	if presetName, isPreset := strings.CutPrefix(rawAP, "preset:"); isPreset {
		presetData, w, h, ok := renderPresetCoverPNG(presetName)
		if !ok {
			return CoverMutation{}, noteRefusedErr(fmt.Sprintf("unknown cover preset %q", rawAP))
		}
		if source == nil {
			source = new("preset")
		}
		return s.persistDirectoryCover(noteID, noteType, title, currentSeq+1, presetData, "image/png", "png", &w, &h, focalY, source, prompt)
	}
	zone, err := ValidateNotePath(rawAP)
	if err != nil || zone != NotePathZoneAsset {
		return CoverMutation{}, noteRefusedErr("cover assetPath must reside under asset/")
	}
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return CoverMutation{}, noteNotFoundErr(fmt.Sprintf("file %q not found in note %q", rawAP, title))
		}
		return CoverMutation{}, err
	}
	data, err := root.ReadFile(filepath.FromSlash(rawAP))
	_ = root.Close()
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
	width, height := overrideDims(w, h, req.Width, req.Height)
	if source == nil {
		source = new("asset")
	}
	return s.persistDirectoryCover(noteID, noteType, title, currentSeq+1, data, m, e, width, height, focalY, source, prompt)
}

func (s *NoteStorage) clearCover(noteID string, noteType protocol.NoteType, title string) (CoverMutation, error) {
	root, _, err := s.openNoteRoot(noteID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.setCoverCache(noteID, nil)
			return CoverMutation{}, nil
		}
		return CoverMutation{}, err
	}
	defer root.Close()

	_ = root.Remove(coverMetaFile)
	cleanupDotCoverFiles(root, "")
	deleted := cleanupAssetCoverFiles(root, "")
	manifestChanged, err := updateManifestCover(root, noteID, noteType, title, nil)
	if err != nil {
		return CoverMutation{}, err
	}
	var written []protocol.NoteFileMeta
	if manifestChanged {
		if _, statErr := root.Stat(ManifestFile); statErr == nil {
			if fm, err := s.fileMetaFor(root, ManifestFile); err == nil {
				written = append(written, fm)
			}
		}
	}
	s.setCoverCache(noteID, nil)
	return CoverMutation{
		WrittenFiles:     written,
		DeletedFiles:     deleted,
		TouchedDirectory: len(deleted) > 0 || manifestChanged,
	}, nil
}

func (s *NoteStorage) repositionCover(noteID string, noteType protocol.NoteType, title string, focalY *float64) (CoverMutation, error) {
	if focalY == nil {
		return CoverMutation{}, noteRefusedErr("note.cover.set requires clear, focalY, assetPath, or data/mime")
	}
	existing := s.Cover(noteID)
	if existing == nil {
		return CoverMutation{}, noteRefusedErr("no existing cover to reposition")
	}
	root, rootDir, err := s.ensureNoteRoot(noteID)
	if err != nil {
		return CoverMutation{}, err
	}
	defer root.Close()

	nowAt := s.clock.NowMS()
	stored, err := readRootJSON[storedCoverMeta](root, coverMetaFile)
	if err != nil {
		fileRel := filepath.Base(existing.Path)
		if existing.AssetPath != nil {
			fileRel = *existing.AssetPath
		}
		stored = storedCoverMeta{
			File: fileRel, Mime: existing.Mime, Seq: existing.Seq, Width: existing.Width,
			Height: existing.Height, AssetPath: existing.AssetPath, Source: existing.Source,
			Prompt: existing.Prompt, UpdatedAt: existing.UpdatedAt,
		}
	}
	stored.FocalY = focalY
	stored.UpdatedAt = nowAt
	if err := writeRootJSONAtomic(root, coverMetaFile, stored); err != nil {
		return CoverMutation{}, internalErr("write cover meta", err)
	}
	var written []protocol.NoteFileMeta
	touched := false
	if stored.AssetPath != nil {
		mc := manifestCoverMeta{
			AssetPath: *stored.AssetPath, Mime: stored.Mime, Width: stored.Width, Height: stored.Height,
			FocalY: stored.FocalY, Source: stored.Source, Prompt: stored.Prompt, UpdatedAt: nowAt,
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
	wire := coverWire(noteID, filepath.Join(rootDir, filepath.FromSlash(stored.File)), stored)
	s.setCoverCache(noteID, &wire)
	return CoverMutation{Cover: &wire, WrittenFiles: written, TouchedDirectory: touched}, nil
}

func (s *NoteStorage) persistDirectoryCover(
	noteID string, noteType protocol.NoteType, title string, nextSeq int64,
	data []byte, canonicalMIME, ext string, width, height *uint32, focalY *float64, source, prompt *string,
) (CoverMutation, error) {
	root, rootDir, err := s.ensureNoteRoot(noteID)
	if err != nil {
		return CoverMutation{}, err
	}
	defer root.Close()

	if err := root.MkdirAll(AssetDir, 0o755); err != nil {
		return CoverMutation{}, internalErr("mkdir asset dir", err)
	}
	nowAt := s.clock.NowMS()
	rel := fmt.Sprintf("asset/cover.%s.%s", SHA256Hex(data)[:coverHashChars], ext)

	filesMap, err := collectRelativeFiles(root, false)
	if err != nil {
		return CoverMutation{}, internalErr("scan files for cover limit", err)
	}
	if _, exists := filesMap[rel]; !exists && len(filesMap) >= FileMaxCount {
		return CoverMutation{}, noteRefusedErr(fmt.Sprintf("note exceeds %d file limit", FileMaxCount))
	}
	if err := writeRootAtomic(root, rel, data); err != nil {
		return CoverMutation{}, internalErr("write directory cover", err)
	}
	deleted := cleanupAssetCoverFiles(root, rel)
	cleanupDotCoverFiles(root, "")

	mc := manifestCoverMeta{
		AssetPath: rel, Mime: canonicalMIME, Width: width, Height: height,
		FocalY: focalY, Source: source, Prompt: prompt, UpdatedAt: nowAt,
	}
	if _, err := updateManifestCover(root, noteID, noteType, title, &mc); err != nil {
		return CoverMutation{}, err
	}
	ap := rel
	stored := storedCoverMeta{
		File: rel, Mime: canonicalMIME, Seq: nextSeq, Width: width, Height: height,
		AssetPath: &ap, FocalY: focalY, Source: source, Prompt: prompt, UpdatedAt: nowAt,
	}
	if err := writeRootJSONAtomic(root, coverMetaFile, stored); err != nil {
		return CoverMutation{}, internalErr("write cover meta", err)
	}
	wire := coverWire(noteID, filepath.Join(rootDir, filepath.FromSlash(rel)), stored)
	s.setCoverCache(noteID, &wire)

	f1, err := s.fileMetaFor(root, rel)
	if err != nil {
		return CoverMutation{}, err
	}
	f2, err := s.fileMetaFor(root, ManifestFile)
	if err != nil {
		return CoverMutation{}, err
	}
	return CoverMutation{
		Cover: &wire, WrittenFiles: []protocol.NoteFileMeta{f1, f2},
		DeletedFiles: deleted, TouchedDirectory: true,
	}, nil
}

var presetCoverGradients = map[string][2]color.RGBA{
	"morning": {{0xF5, 0xE7, 0xCE, 0xFF}, {0xD8, 0xE6, 0xC8, 0xFF}},
	"day":     {{0xDF, 0xEC, 0xF5, 0xFF}, {0xE9, 0xF0, 0xDC, 0xFF}},
	"evening": {{0xE8, 0xC2, 0xA2, 0xFF}, {0x7A, 0x86, 0x9E, 0xFF}},
	"dusk":    {{0xE8, 0xC2, 0xA2, 0xFF}, {0x7A, 0x86, 0x9E, 0xFF}},
	"night":   {{0x22, 0x28, 0x38, 0xFF}, {0x35, 0x45, 0x54, 0xFF}},
	"paper":   {{0xF6, 0xF4, 0xEE, 0xFF}, {0xEB, 0xE6, 0xDA, 0xFF}},
}

func renderPresetCoverPNG(name string) ([]byte, uint32, uint32, bool) {
	pair, ok := presetCoverGradients[strings.ToLower(strings.TrimSpace(name))]
	if !ok {
		return nil, 0, 0, false
	}
	top, bot := pair[0], pair[1]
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

const (
	// ManifestSchemaVersion is the current manifest schema version for directory-backed notes.
	ManifestSchemaVersion uint32 = 1
	// TitleMaxLen is the maximum UTF-16 code-unit length for a note title.
	TitleMaxLen = 200
	// ManifestKind is the reserved manifest identifier documenting canonical relative zones.
	ManifestKind = "vibevalley.note"
)

// NoteManifest is the on-disk `<storage>/note/<id>/manifest.json`.
type NoteManifest struct {
	SchemaVersion uint32                     `json:"schemaVersion"`
	ID            string                     `json:"id"`
	NoteType      protocol.NoteType          `json:"noteType"`
	Title         string                     `json:"title"`
	Entry         string                     `json:"entry"`
	Files         []string                   `json:"files"`
	Meta          map[string]json.RawMessage `json:"meta,omitempty"`
	InTree        *bool                      `json:"inTree,omitempty"`
}

// DefaultManifest constructs a default manifest for a newly created note directory.
func DefaultManifest(id string, noteType protocol.NoteType, title string) NoteManifest {
	spec := protocol.TypeSpec(noteType)
	return NoteManifest{
		SchemaVersion: ManifestSchemaVersion,
		ID:            id,
		NoteType:      noteType,
		Title:         title,
		Entry:         spec.EntryPath,
		Files:         []string{spec.EntryPath},
	}
}

// TitleProblem validates a note title; returns ("", false) when valid.
func TitleProblem(title string) (string, bool) {
	trimmed := strings.TrimSpace(title)
	if trimmed == "" {
		return "note title cannot be empty", true
	}
	if utf16Len(trimmed) > TitleMaxLen {
		return fmt.Sprintf("note title exceeds %d characters", TitleMaxLen), true
	}
	return "", false
}

// ValidateManifest validates structural invariants of a decoded `manifest.json`.
func ValidateManifest(m *NoteManifest) error {
	if m == nil {
		return invalidInputErr("manifest is nil", nil)
	}
	if m.SchemaVersion != ManifestSchemaVersion {
		return invalidInputErr(fmt.Sprintf("unsupported manifest schemaVersion %d", m.SchemaVersion), nil)
	}
	if strings.TrimSpace(m.ID) == "" {
		return invalidInputErr("manifest.id cannot be empty", nil)
	}
	if problem, bad := TitleProblem(m.Title); bad {
		return invalidInputErr(problem, nil)
	}
	entryZone, err := ValidateNotePath(m.Entry)
	if err != nil {
		return err
	}
	if entryZone != NotePathZoneStructure {
		return invalidInputErr("manifest.entry must reside under structure/", nil)
	}
	for _, f := range m.Files {
		zone, err := ValidateNotePath(f)
		if err != nil {
			return err
		}
		if zone == NotePathZoneManifest {
			return invalidInputErr("manifest.files cannot list manifest.json", nil)
		}
	}
	return nil
}

// ParseManifest parses and validates `manifest.json` UTF-8 text.
func ParseManifest(raw string) (NoteManifest, error) {
	var m NoteManifest
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return NoteManifest{}, invalidInputErr("invalid manifest.json", err)
	}
	if m.Files == nil {
		m.Files = []string{}
	}
	if err := ValidateManifest(&m); err != nil {
		return NoteManifest{}, err
	}
	return m, nil
}

// SerializeManifest validates and serializes a NoteManifest as pretty JSON with trailing newline.
func SerializeManifest(m *NoteManifest) (string, error) {
	if err := ValidateManifest(m); err != nil {
		return "", err
	}
	cp := *m
	if cp.Files == nil {
		cp.Files = []string{}
	}
	if len(cp.Meta) == 0 {
		cp.Meta = nil
	}
	b, err := json.MarshalIndent(cp, "", "  ")
	if err != nil {
		return "", internalErr("serialize manifest.json failed", err)
	}
	return string(b) + "\n", nil
}

// FormatDirectorySummary formats a concise Markdown directory summary for agent/CLI inspection.
func FormatDirectorySummary(title string, noteType protocol.NoteType, seq int64, files []protocol.NoteFileMeta) string {
	header := fmt.Sprintf("# %s\n\ntype: %s · seq: %d · files: %d", title, noteType, seq, len(files))
	if len(files) == 0 {
		return header + "\n\n(empty directory)"
	}
	var b strings.Builder
	b.WriteString(header)
	b.WriteString("\n\n## Files\n\n")
	for i, f := range files {
		if i > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "- `%s` (%s, %d B)", f.Path, f.Mime, f.Size)
	}
	return b.String()
}
