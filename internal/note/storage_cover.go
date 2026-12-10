package note

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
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

	"vibevalley.dev/vibevalley/internal/protocol"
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
