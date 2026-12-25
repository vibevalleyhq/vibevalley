package note

import (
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
	xid "vibevalley.dev/vibevalley/pkg/x/id"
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
	tmpRel := ".tmp-" + xid.New()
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

	storageID = xid.New()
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
