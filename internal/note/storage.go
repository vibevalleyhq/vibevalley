package note

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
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
