package domains

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/storesql"
)

const (
	maxAttachmentBytes  int64 = 50 << 20
	maxMediaUploadBytes int64 = 512 << 20
	maxMediaInputsCount int64 = 256
	maxMediaInputsBytes int64 = 4 << 30
	mediaInputTTLMS     int64 = 24 * 60 * 60 * 1000
)

var _ gateway.MediaPort = (*MediaService)(nil)

// MediaService owns CAS attachments, media inputs, SQL-backed async media jobs,
// media library items, and implements gateway.MediaPort.
type MediaService struct {
	mu             sync.Mutex
	store          *Store
	cron           *CronService
	openNoteCover  func(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError)
	exportNoteHTML func(ctx context.Context, id string) (string, *protocol.ApiError)
}

// OpenMedia initializes MediaService and wires its OpsSnapshot into CronService (if non-nil).
func OpenMedia(ctx context.Context, store *Store, cron *CronService) *MediaService {
	svc := &MediaService{
		store: store,
		cron:  cron,
	}
	if cron != nil {
		cron.SetMediaProvider(svc.OpsSnapshot)
		cron.PublishOps(ctx)
	}
	return svc
}

// SetNoteCallbacks wires note cover streaming and HTML export callbacks for gateway.MediaPort.
func (m *MediaService) SetNoteCallbacks(
	openCover func(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError),
	exportHTML func(ctx context.Context, id string) (string, *protocol.ApiError),
) {
	m.mu.Lock()
	m.openNoteCover = openCover
	m.exportNoteHTML = exportHTML
	m.mu.Unlock()
}

// SetNoteService connects NoteService to MediaService for note cover and HTML export HTTP routes.
func (m *MediaService) SetNoteService(notes *NoteService) {
	if notes == nil {
		return
	}
	m.SetNoteCallbacks(notes.OpenCover, notes.ExportHTMLContent)
}

func (m *MediaService) publishOps(ctx context.Context) {
	if m.cron != nil {
		m.cron.PublishOps(ctx)
	}
}

func attachmentStorageKey(id string) string { return "attachments/" + id }
func mediaInputStorageKey(id string) string { return "media_inputs/" + id }

func sha256HexBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func decodeBase64Payload(raw string) ([]byte, error) {
	cleaned := strings.TrimSpace(raw)
	if idx := strings.Index(cleaned, ","); idx >= 0 && strings.HasPrefix(cleaned, "data:") {
		cleaned = cleaned[idx+1:]
	}
	if b, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return b, nil
	}
	if b, err := base64.RawStdEncoding.DecodeString(cleaned); err == nil {
		return b, nil
	}
	return base64.URLEncoding.DecodeString(cleaned)
}

func inferContentType(name, fallback string) string {
	if strings.TrimSpace(fallback) != "" {
		return strings.TrimSpace(fallback)
	}
	if ext := filepath.Ext(name); ext != "" {
		if mt := mime.TypeByExtension(ext); mt != "" {
			return mt
		}
	}
	return "application/octet-stream"
}

func inferMediaInputKind(contentType string) protocol.MediaInputKind {
	ct := strings.ToLower(contentType)
	switch {
	case strings.HasPrefix(ct, "image/"):
		return protocol.MediaInputKindImage
	case strings.HasPrefix(ct, "video/"):
		return protocol.MediaInputKindVideo
	default:
		return protocol.MediaInputKindAudio
	}
}

func (m *MediaService) storeAttachmentBytes(ctx context.Context, name, contentType string, data []byte) (protocol.Attachment, *protocol.ApiError) {
	if int64(len(data)) > maxAttachmentBytes {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "attachment exceeds maximum size")
	}
	if strings.TrimSpace(name) == "" {
		name = "attachment"
	}
	ct := inferContentType(name, contentType)
	id := sha256HexBytes(data)
	if _, err := m.store.Storage.Put(ctx, attachmentStorageKey(id), data, ct); err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := m.store.SQL.Storage.InsertAttachment(ctx, id, name, ct, int64(len(data)), m.store.NowMS()); err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return protocol.Attachment{
		Id:   id,
		Name: name,
		Type: ct,
		Size: int64(len(data)),
	}, nil
}

// --- Attachments ---

// AttachmentCreate decodes a base64 upload, deduplicates by SHA-256, and persists to Storage + SQL.
func (m *MediaService) AttachmentCreate(ctx context.Context, req protocol.AttachmentUpload) (protocol.Attachment, *protocol.ApiError) {
	if strings.TrimSpace(req.Data) == "" {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "attachment data is required")
	}
	data, err := decodeBase64Payload(req.Data)
	if err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "invalid base64 attachment payload")
	}
	return m.storeAttachmentBytes(ctx, req.Name, req.Type, data)
}

// AttachmentImportPath reads a local regular file directly into CAS storage + SQL.
func (m *MediaService) AttachmentImportPath(ctx context.Context, req protocol.AttachmentImportPathInput) (protocol.Attachment, *protocol.ApiError) {
	p := strings.TrimSpace(req.Path)
	if p == "" {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "file path is required")
	}
	info, err := os.Stat(p)
	if err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeNotFound, "source file not found")
	}
	if info.IsDir() || !info.Mode().IsRegular() {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "path must point to a regular file")
	}
	if info.Size() > maxAttachmentBytes {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "file exceeds maximum attachment size")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	name := filepath.Base(p)
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		name = strings.TrimSpace(*req.Name)
	}
	ct := ""
	if req.Mime != nil {
		ct = *req.Mime
	}
	return m.storeAttachmentBytes(ctx, name, ct, data)
}

// AttachmentReadBytes reads raw attachment bytes and filename for internal consumers (e.g. NoteService).
func (m *MediaService) AttachmentReadBytes(ctx context.Context, id string) (string, []byte, *protocol.ApiError) {
	att, err := m.store.SQL.Storage.FindAttachment(ctx, id)
	if err != nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	data, _, ok, err := m.store.Storage.Get(ctx, attachmentStorageKey(id))
	if err != nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
	}
	return att.Name, data, nil
}

// OpenAttachment implements gateway.MediaPort for GET /attachment/{id}.
func (m *MediaService) OpenAttachment(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	att, err := m.store.SQL.Storage.FindAttachment(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	key := attachmentStorageKey(id)
	meta, ok, err := m.store.Storage.Head(ctx, key)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
	}
	ct := att.Type
	if ct == "" {
		ct = meta.ContentType
	}
	return &gateway.MediaFile{
		ContentType: ct,
		Size:        meta.Size,
		ModTime:     time.UnixMilli(meta.LastModifiedMS),
		Open: func() (io.ReadSeekCloser, error) {
			rc, _, found, openErr := m.store.Storage.Open(ctx, key)
			if openErr != nil {
				return nil, openErr
			}
			if !found {
				return nil, os.ErrNotExist
			}
			return rc, nil
		},
	}, nil
}

// OpenNoteCover implements gateway.MediaPort for GET /note/{id}/cover.
func (m *MediaService) OpenNoteCover(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	m.mu.Lock()
	fn := m.openNoteCover
	m.mu.Unlock()
	if fn == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNoteNotFound, "note cover provider not configured")
	}
	return fn(ctx, id)
}

// ExportNoteHTML implements gateway.MediaPort for GET /note/{id}/export.html.
func (m *MediaService) ExportNoteHTML(ctx context.Context, id string) (string, *protocol.ApiError) {
	m.mu.Lock()
	fn := m.exportNoteHTML
	m.mu.Unlock()
	if fn == nil {
		return "", protocol.NewApiError(protocol.BizCodeNoteNotFound, "note html export provider not configured")
	}
	return fn(ctx, id)
}

// --- Media Inputs ---

// InputCreate reserves a new media input slot in SQL.
func (m *MediaService) InputCreate(ctx context.Context, req protocol.MediaInputRequest) (protocol.MediaInput, *protocol.ApiError) {
	if strings.TrimSpace(req.Name) == "" {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "media input name is required")
	}
	if req.Size < 0 || req.Size > maxMediaUploadBytes {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "media input size out of bounds")
	}
	now := m.store.NowMS()
	id := NewID("min")
	inp, err := m.store.SQL.Storage.ReserveMediaInput(ctx, id, req, now, now+mediaInputTTLMS, maxMediaInputsCount, maxMediaInputsBytes)
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, err.Error())
	}
	if inp == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "media input quota exceeded")
	}
	return *inp, nil
}

// InputAdopt promotes an existing attachment into a ready MediaInput.
func (m *MediaService) InputAdopt(ctx context.Context, attachmentID string) (protocol.MediaInput, *protocol.ApiError) {
	att, err := m.store.SQL.Storage.FindAttachment(ctx, attachmentID)
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	data, _, ok, err := m.store.Storage.Get(ctx, attachmentStorageKey(att.Id))
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
	}
	now := m.store.NowMS()
	id := NewID("min")
	req := protocol.MediaInputRequest{
		Kind: inferMediaInputKind(att.Type),
		Name: att.Name,
		Mime: att.Type,
		Size: int64(len(data)),
	}
	inp, err := m.store.SQL.Storage.ReserveMediaInput(ctx, id, req, now, now+mediaInputTTLMS, maxMediaInputsCount, maxMediaInputsBytes)
	if err != nil || inp == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "unable to reserve media input")
	}
	if _, err := m.store.Storage.Put(ctx, mediaInputStorageKey(id), data, att.Type); err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	hash := sha256HexBytes(data)
	_ = m.store.SQL.Storage.SetMediaInputHash(ctx, id, hash)
	_ = m.store.SQL.Storage.MarkMediaInputReady(ctx, id, now+mediaInputTTLMS)
	ready, err := m.store.SQL.Storage.FindMediaInputWrite(ctx, id)
	if err != nil || ready == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load adopted media input")
	}
	return *ready, nil
}

// InputList returns all tracked media inputs from SQL.
func (m *MediaService) InputList(ctx context.Context) []protocol.MediaInput {
	items, err := m.store.SQL.Storage.ListMediaInputs(ctx)
	if err != nil {
		return []protocol.MediaInput{}
	}
	return protocol.NonNilSlice(items)
}

// InputDelete removes an unpinned media input from Storage and SQL.
func (m *MediaService) InputDelete(ctx context.Context, id string) *protocol.ApiError {
	existing, err := m.store.SQL.Storage.FindMediaInput(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	marked, err := m.store.SQL.Storage.MarkMediaInputDeletingIfUnpinned(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !marked {
		return protocol.NewApiError(protocol.BizCodeMediaRefused, "media input is currently pinned by an active job")
	}
	_, _ = m.store.Storage.Delete(ctx, mediaInputStorageKey(id))
	if err := m.store.SQL.Storage.DeleteMediaInput(ctx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// InputPreviewDelete describes what deleting a media input will do.
func (m *MediaService) InputPreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, err := m.store.SQL.Storage.FindMediaInput(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Delete media input %q (%s)", existing.Name, existing.Id)},
	}, nil
}

// OpenMediaInput implements gateway.MediaPort for GET /media/input/{id}/content.
func (m *MediaService) OpenMediaInput(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	inp, err := m.store.SQL.Storage.FindMediaInput(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inp == nil {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	key := mediaInputStorageKey(id)
	meta, ok, err := m.store.Storage.Head(ctx, key)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input content not uploaded")
	}
	ct := inp.Mime
	if ct == "" {
		ct = meta.ContentType
	}
	return &gateway.MediaFile{
		ContentType: ct,
		Size:        meta.Size,
		ModTime:     time.UnixMilli(meta.LastModifiedMS),
		Open: func() (io.ReadSeekCloser, error) {
			rc, _, found, openErr := m.store.Storage.Open(ctx, key)
			if openErr != nil {
				return nil, openErr
			}
			if !found {
				return nil, os.ErrNotExist
			}
			return rc, nil
		},
	}, nil
}

// MediaInputLocalPath returns the on-disk path for a media input derived from the storage backend.
func (m *MediaService) MediaInputLocalPath(id string) string {
	key := mediaInputStorageKey(id)
	if lp, ok := m.store.Storage.(interface{ LocalPath(string) (string, error) }); ok {
		if p, err := lp.LocalPath(key); err == nil && p != "" {
			return p
		}
	}
	return filepath.Join(env.HomeSubdirAttachments.PathUnder(m.store.Home), filepath.FromSlash(key))
}

// UploadMediaInput implements gateway.MediaPort for PUT /media/input/{id}/content with a 512 MiB cap.
// Streams into a temp file with io.TeeReader SHA-256 hashing so large uploads never buffer 512 MiB in RAM.
func (m *MediaService) UploadMediaInput(ctx context.Context, id string, contentType string, r io.Reader) (json.RawMessage, *protocol.ApiError) {
	inp, err := m.store.SQL.Storage.FindMediaInputWrite(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inp == nil {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseUploading)

	tmp, err := os.CreateTemp("", "vv-media-upload-*.tmp")
	if err != nil {
		_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()

	hasher := sha256.New()
	n, copyErr := io.Copy(tmp, io.TeeReader(io.LimitReader(r, maxMediaUploadBytes+1), hasher))
	if copyErr != nil {
		_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, copyErr.Error())
	}
	if n > maxMediaUploadBytes {
		_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodePayloadTooLarge, "media upload exceeds 512 MiB limit")
	}
	ct := inferContentType(inp.Name, contentType)
	if inp.Mime != "" {
		ct = inp.Mime
	}
	if _, seekErr := tmp.Seek(0, io.SeekStart); seekErr != nil {
		_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, seekErr.Error())
	}
	if streamer, ok := m.store.Storage.(interface {
		PutStream(context.Context, string, io.Reader, string) (storage.ObjectMeta, error)
	}); ok {
		if _, err := streamer.PutStream(ctx, mediaInputStorageKey(id), tmp, ct); err != nil {
			_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	} else {
		data, readErr := io.ReadAll(tmp)
		if readErr != nil {
			_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, readErr.Error())
		}
		if _, err := m.store.Storage.Put(ctx, mediaInputStorageKey(id), data, ct); err != nil {
			_ = m.store.SQL.Storage.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	now := m.store.NowMS()
	_ = m.store.SQL.Storage.SetMediaInputHash(ctx, id, hex.EncodeToString(hasher.Sum(nil)))
	_ = m.store.SQL.Storage.MarkMediaInputReady(ctx, id, now+mediaInputTTLMS)
	updated, err := m.store.SQL.Storage.FindMediaInputWrite(ctx, id)
	if err != nil || updated == nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load uploaded media input")
	}
	raw, err := json.Marshal(updated)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return raw, nil
}

// --- Media Jobs (SQL-backed via store.SQL.Media) ---

func mediaJobMeta(j protocol.MediaJob) (id, kind, phase string, createdAt, updatedAt int64) {
	switch {
	case j.Image != nil:
		return j.Image.Id, string(j.Image.Kind), string(j.Image.Phase), j.Image.CreatedAt, j.Image.UpdatedAt
	case j.Understanding != nil:
		return j.Understanding.Id, string(j.Understanding.Kind), string(j.Understanding.Phase), j.Understanding.CreatedAt, j.Understanding.UpdatedAt
	case j.Speech != nil:
		return j.Speech.Id, string(j.Speech.Kind), string(j.Speech.Phase), j.Speech.CreatedAt, j.Speech.UpdatedAt
	case j.Audio != nil:
		return j.Audio.Id, string(j.Audio.Kind), string(j.Audio.Phase), j.Audio.CreatedAt, j.Audio.UpdatedAt
	default:
		return "", "", "", 0, 0
	}
}

func isMediaPhaseActive(phase string) bool {
	switch phase {
	case string(protocol.MediaPhaseQueued),
		string(protocol.MediaPhaseGenerating),
		string(protocol.MediaPhaseDownloading),
		string(protocol.MediaUnderstandingPhaseAuthorized),
		string(protocol.MediaUnderstandingPhaseUploading):
		return true
	default:
		return false
	}
}

func (m *MediaService) saveJob(ctx context.Context, job protocol.MediaJob) *protocol.ApiError {
	raw, err := json.Marshal(job)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	id, kind, phase, createdAt, updatedAt := mediaJobMeta(job)
	if err := m.store.SQL.Media.SaveJob(ctx, storesql.MediaJobRow{
		ID:        id,
		Kind:      kind,
		Phase:     phase,
		Data:      string(raw),
		CreatedAt: createdAt,
		UpdatedAt: updatedAt,
	}); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	m.publishOps(ctx)
	return nil
}

func (m *MediaService) loadJob(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.store.SQL.Media.FindJob(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	var job protocol.MediaJob
	if err := json.Unmarshal([]byte(row.Data), &job); err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, "corrupt media job payload: "+err.Error())
	}
	return job, nil
}

func (m *MediaService) mediaInputRef(ctx context.Context, inputID string) (*protocol.MediaInputReference, *protocol.ApiError) {
	inp, err := m.store.SQL.Storage.FindMediaInput(ctx, inputID)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inp == nil {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, fmt.Sprintf("media input %q not found", inputID))
	}
	hash := ""
	if inp.Hash != nil {
		hash = *inp.Hash
	}
	return &protocol.MediaInputReference{
		Id:   inp.Id,
		Kind: inp.Kind,
		Name: inp.Name,
		Mime: inp.Mime,
		Size: inp.Size,
		Hash: hash,
	}, nil
}

// DialogueCreate queues a multi-speaker dialogue audio job.
func (m *MediaService) DialogueCreate(ctx context.Context, req protocol.MediaSpeakersRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	if len(req.Segments) == 0 {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "dialogue requires at least one segment")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	fmtCopy := req.Format
	reqCopy := req
	job := protocol.MediaAudioJob{
		Kind:            protocol.MediaAudioJobKindSpeakers,
		Id:              req.Id,
		Prompt:          req.Segments[0].Text,
		Model:           "moss-tts",
		Connection:      req.Connection,
		Revision:        req.Revision,
		Source:          protocol.MediaSourceUser(),
		Phase:           protocol.MediaPhaseQueued,
		PhaseText:       "queued",
		Format:          &fmtCopy,
		CanCancel:       true,
		CreatedAt:       now,
		UpdatedAt:       now,
		SpeakersRequest: &reqCopy,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobAudio(job)); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return job, nil
}

// VoiceDesignCreate queues a voice design audio job.
func (m *MediaService) VoiceDesignCreate(ctx context.Context, req protocol.MediaVoiceDesignRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Text) == "" {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "voice design text is required")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	fmtCopy := req.Format
	reqCopy := req
	job := protocol.MediaAudioJob{
		Kind:               protocol.MediaAudioJobKindVoiceDesign,
		Id:                 req.Id,
		Prompt:             req.Text,
		Model:              "moss-voice-design",
		Connection:         req.Connection,
		Revision:           req.Revision,
		Source:             protocol.MediaSourceUser(),
		Phase:              protocol.MediaPhaseQueued,
		PhaseText:          "queued",
		Format:             &fmtCopy,
		CanCancel:          true,
		CreatedAt:          now,
		UpdatedAt:          now,
		VoiceDesignRequest: &reqCopy,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobAudio(job)); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return job, nil
}

// CloneCreate queues a voice cloning job.
func (m *MediaService) CloneCreate(ctx context.Context, req protocol.MediaCloneRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	ref, apiErr := m.mediaInputRef(ctx, req.Input)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	prompt := ref.Name
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		prompt = strings.TrimSpace(*req.Name)
	}
	reqCopy := req
	job := protocol.MediaAudioJob{
		Kind:         protocol.MediaAudioJobKindClone,
		Id:           req.Id,
		Prompt:       prompt,
		Model:        "moss-clone",
		Connection:   req.Connection,
		Revision:     req.Revision,
		Source:       protocol.MediaSourceUser(),
		Phase:        protocol.MediaPhaseQueued,
		PhaseText:    "queued",
		Input:        ref,
		CanCancel:    true,
		CreatedAt:    now,
		UpdatedAt:    now,
		CloneRequest: &reqCopy,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobAudio(job)); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return job, nil
}

// TranscriptionCreate queues a speech-to-text transcription job.
func (m *MediaService) TranscriptionCreate(ctx context.Context, req protocol.MediaTranscriptionRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	ref, apiErr := m.mediaInputRef(ctx, req.Input)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	reqCopy := req
	job := protocol.MediaAudioJob{
		Kind:                 protocol.MediaAudioJobKindTranscription,
		Id:                   req.Id,
		Prompt:               ref.Name,
		Model:                "moss-asr",
		Connection:           req.Connection,
		Revision:             req.Revision,
		Source:               protocol.MediaSourceUser(),
		Phase:                protocol.MediaPhaseQueued,
		PhaseText:            "queued",
		Input:                ref,
		CanCancel:            true,
		CreatedAt:            now,
		UpdatedAt:            now,
		TranscriptionRequest: &reqCopy,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobAudio(job)); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return job, nil
}

// AudioResume resumes an audio job.
func (m *MediaService) AudioResume(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if job.Audio == nil {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an audio job")
	}
	job.Audio.Phase = protocol.MediaPhaseQueued
	job.Audio.PhaseText = "resumed"
	job.Audio.UpdatedAt = m.store.NowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return *job.Audio, nil
}

// AudioPreviewCleanup previews cleanup of an audio job's remote artifacts.
func (m *MediaService) AudioPreviewCleanup(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	if job.Audio == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an audio job")
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Clean up remote artifacts for audio job %s", job.Audio.Id)},
	}, nil
}

// AudioCleanup marks remote cleanup done on an audio job.
func (m *MediaService) AudioCleanup(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if job.Audio == nil {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an audio job")
	}
	job.Audio.CanCleanup = false
	job.Audio.UpdatedAt = m.store.NowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return *job.Audio, nil
}

// ImageCreate queues an image generation job.
func (m *MediaService) ImageCreate(ctx context.Context, req protocol.MediaImageRequest) (protocol.MediaImageJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Prompt) == "" {
		return protocol.MediaImageJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "image prompt is required")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	job := protocol.MediaImageJob{
		Kind:       protocol.MediaImageJobKindImage,
		Id:         req.Id,
		Prompt:     req.Prompt,
		Model:      "moss-image",
		Connection: "default",
		Revision:   1,
		Source:     protocol.MediaSourceUser(),
		Phase:      protocol.MediaPhaseQueued,
		PhaseText:  "queued",
		CanCancel:  true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobImage(job)); err != nil {
		return protocol.MediaImageJob{}, err
	}
	return job, nil
}

// UnderstandingCreate queues a multimodal understanding job.
func (m *MediaService) UnderstandingCreate(ctx context.Context, req protocol.MediaUnderstandingRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Prompt) == "" {
		return protocol.MediaUnderstandingJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "understanding prompt is required")
	}
	refs := make([]protocol.MediaInputReference, 0, len(req.Inputs))
	for _, inpID := range req.Inputs {
		ref, apiErr := m.mediaInputRef(ctx, inpID)
		if apiErr != nil {
			return protocol.MediaUnderstandingJob{}, apiErr
		}
		refs = append(refs, *ref)
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	job := protocol.MediaUnderstandingJob{
		Kind:        protocol.MediaUnderstandingJobKindUnderstanding,
		Id:          req.Id,
		Prompt:      req.Prompt,
		Inputs:      refs,
		Model:       "moss-understanding",
		Connection:  req.Connection,
		Revision:    req.Revision,
		Source:      protocol.MediaSourceUser(),
		Phase:       protocol.MediaUnderstandingPhaseQueued,
		PhaseText:   "queued",
		Cleanup:     protocol.MediaCleanupPending,
		CleanupText: "pending",
		CanCancel:   true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobUnderstanding(job)); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return job, nil
}

// UnderstandingAuthorize creates an authorized understanding job awaiting explicit start.
func (m *MediaService) UnderstandingAuthorize(ctx context.Context, req protocol.MediaUnderstandingAuthorizationRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Prompt) == "" {
		return protocol.MediaUnderstandingJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "understanding prompt is required")
	}
	refs := make([]protocol.MediaInputReference, 0, len(req.Inputs))
	for _, inpID := range req.Inputs {
		ref, apiErr := m.mediaInputRef(ctx, inpID)
		if apiErr != nil {
			return protocol.MediaUnderstandingJob{}, apiErr
		}
		refs = append(refs, *ref)
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	job := protocol.MediaUnderstandingJob{
		Kind:       protocol.MediaUnderstandingJobKindUnderstanding,
		Id:         req.Id,
		Prompt:     req.Prompt,
		Inputs:     refs,
		Model:      "moss-understanding",
		Connection: req.Connection,
		Revision:   req.Revision,
		Source:     protocol.MediaSourceUser(),
		Authorization: &protocol.MediaUnderstandingAuthorization{
			Channel:   req.Channel,
			ExpiresAt: now + 30*60*1000,
		},
		Phase:       protocol.MediaUnderstandingPhaseAuthorized,
		PhaseText:   "authorized",
		Cleanup:     protocol.MediaCleanupPending,
		CleanupText: "pending",
		CanCancel:   true,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobUnderstanding(job)); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return job, nil
}

// UnderstandingStart transitions an authorized understanding job into queued state.
func (m *MediaService) UnderstandingStart(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaUnderstandingJob{}, apiErr
	}
	if job.Understanding == nil {
		return protocol.MediaUnderstandingJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an understanding job")
	}
	job.Understanding.Phase = protocol.MediaUnderstandingPhaseQueued
	job.Understanding.PhaseText = "queued"
	job.Understanding.UpdatedAt = m.store.NowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return *job.Understanding, nil
}

// UnderstandingCleanup marks cleanup complete for an understanding job.
func (m *MediaService) UnderstandingCleanup(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaUnderstandingJob{}, apiErr
	}
	if job.Understanding == nil {
		return protocol.MediaUnderstandingJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an understanding job")
	}
	job.Understanding.Cleanup = protocol.MediaCleanupDone
	job.Understanding.CleanupText = "done"
	job.Understanding.CanCleanup = false
	job.Understanding.UpdatedAt = m.store.NowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return *job.Understanding, nil
}

// SpeechCreate queues a text-to-speech synthesis job.
func (m *MediaService) SpeechCreate(ctx context.Context, req protocol.MediaSpeechRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Text) == "" {
		return protocol.MediaSpeechJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "speech text is required")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = NewID("mjob")
	}
	now := m.store.NowMS()
	job := protocol.MediaSpeechJob{
		Kind:       protocol.MediaSpeechJobKindSpeech,
		Id:         req.Id,
		Prompt:     req.Text,
		Model:      "moss-tts",
		Connection: req.Connection,
		Revision:   req.Revision,
		Source:     protocol.MediaSourceUser(),
		Voice:      req.Voice,
		Format:     req.Format,
		Phase:      protocol.MediaPhaseQueued,
		PhaseText:  "queued",
		CanCancel:  true,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if err := m.saveJob(ctx, protocol.NewMediaJobSpeech(job)); err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	return job, nil
}

// SpeechResume resumes a speech synthesis job.
func (m *MediaService) SpeechResume(ctx context.Context, id string) (protocol.MediaSpeechJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaSpeechJob{}, apiErr
	}
	if job.Speech == nil {
		return protocol.MediaSpeechJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not a speech job")
	}
	job.Speech.Phase = protocol.MediaPhaseQueued
	job.Speech.PhaseText = "resumed"
	job.Speech.UpdatedAt = m.store.NowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	return *job.Speech, nil
}

// JobGet returns a single media job by id.
func (m *MediaService) JobGet(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	return m.loadJob(ctx, id)
}

// JobCancel cancels an in-flight media job.
func (m *MediaService) JobCancel(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.store.NowMS()
	switch {
	case job.Image != nil:
		job.Image.Phase = protocol.MediaPhaseCanceled
		job.Image.PhaseText = "canceled"
		job.Image.CanCancel = false
		job.Image.UpdatedAt = now
	case job.Understanding != nil:
		job.Understanding.Phase = protocol.MediaUnderstandingPhaseCanceled
		job.Understanding.PhaseText = "canceled"
		job.Understanding.CanCancel = false
		job.Understanding.UpdatedAt = now
	case job.Speech != nil:
		job.Speech.Phase = protocol.MediaPhaseCanceled
		job.Speech.PhaseText = "canceled"
		job.Speech.CanCancel = false
		job.Speech.UpdatedAt = now
	case job.Audio != nil:
		job.Audio.Phase = protocol.MediaPhaseCanceled
		job.Audio.PhaseText = "canceled"
		job.Audio.CanCancel = false
		job.Audio.UpdatedAt = now
	}
	_, _ = m.store.SQL.Storage.ReleaseMediaInputPins(ctx, id)
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaJob{}, err
	}
	return job, nil
}

// JobPreviewRelease previews releasing a media job's temporary buffers.
func (m *MediaService) JobPreviewRelease(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	if _, apiErr := m.loadJob(ctx, id); apiErr != nil {
		return protocol.Preview{}, apiErr
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Release pinned media inputs and temporary state for job %s", id)},
	}, nil
}

// JobRelease releases pinned inputs and marks CanRelease=false on a media job.
func (m *MediaService) JobRelease(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.store.NowMS()
	if job.Speech != nil {
		job.Speech.CanRelease = false
		job.Speech.UpdatedAt = now
	}
	if job.Audio != nil {
		job.Audio.CanRelease = false
		job.Audio.UpdatedAt = now
	}
	_, _ = m.store.SQL.Storage.ReleaseMediaInputPins(ctx, id)
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaJob{}, err
	}
	return job, nil
}

// JobDownload retries downloading a media job's output artifact.
func (m *MediaService) JobDownload(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.store.NowMS()
	switch {
	case job.Image != nil:
		job.Image.Phase = protocol.MediaPhaseDownloading
		job.Image.PhaseText = "downloading"
		job.Image.UpdatedAt = now
	case job.Speech != nil:
		job.Speech.Phase = protocol.MediaPhaseDownloading
		job.Speech.PhaseText = "downloading"
		job.Speech.UpdatedAt = now
	case job.Audio != nil:
		job.Audio.Phase = protocol.MediaPhaseDownloading
		job.Audio.PhaseText = "downloading"
		job.Audio.UpdatedAt = now
	}
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaJob{}, err
	}
	return job, nil
}

// JobList returns recent media jobs ordered newest first.
func (m *MediaService) JobList(ctx context.Context) []protocol.MediaJob {
	rows, err := m.store.SQL.Media.ListRecentJobs(ctx, 200)
	if err != nil {
		return []protocol.MediaJob{}
	}
	out := make([]protocol.MediaJob, 0, len(rows))
	for _, r := range rows {
		var job protocol.MediaJob
		if json.Unmarshal([]byte(r.Data), &job) == nil {
			out = append(out, job)
		}
	}
	return out
}

// OpsSnapshot computes the current MediaJob list and MediaSummary for OpsSlice projection.
func (m *MediaService) OpsSnapshot(ctx context.Context) ([]protocol.MediaJob, protocol.MediaSummary) {
	jobs := m.JobList(ctx)
	activeIDs := make([]string, 0)
	for _, j := range jobs {
		id, _, phase, _, _ := mediaJobMeta(j)
		if isMediaPhaseActive(phase) {
			activeIDs = append(activeIDs, id)
		}
	}
	return jobs, protocol.MediaSummary{
		ActiveCount: int64(len(activeIDs)),
		ActiveIds:   activeIDs,
	}
}

// --- Media Library (SQL-backed via store.SQL.Media) ---

// LibraryList lists kept media library items with optional filtering and sorting.
func (m *MediaService) LibraryList(ctx context.Context, req protocol.LibraryListRequest) []protocol.LibraryItem {
	items, err := m.store.SQL.Media.ListLibraryItems(ctx, req, 200)
	if err != nil {
		return []protocol.LibraryItem{}
	}
	return protocol.NonNilSlice(items)
}

// LibraryAdd adds an existing attachment or local file path to the media library.
func (m *MediaService) LibraryAdd(ctx context.Context, req protocol.LibraryAddRequest) (protocol.LibraryItem, *protocol.ApiError) {
	var attID string
	var origin protocol.LibraryOrigin
	switch {
	case req.Attachment != nil && strings.TrimSpace(*req.Attachment) != "":
		attID = strings.TrimSpace(*req.Attachment)
		att, err := m.store.SQL.Storage.FindAttachment(ctx, attID)
		if err != nil {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
		if att == nil {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
		}
		origin = protocol.LibraryOriginUploaded(nil, nil)
	case req.Path != nil && strings.TrimSpace(*req.Path) != "":
		att, apiErr := m.AttachmentImportPath(ctx, protocol.AttachmentImportPathInput{
			Path: *req.Path,
			Name: req.Name,
		})
		if apiErr != nil {
			return protocol.LibraryItem{}, apiErr
		}
		attID = att.Id
		origin = protocol.LibraryOriginFetched("user", nil, protocol.LibraryOriginFetchedFromPath(*req.Path))
	default:
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "library.add requires attachment or path")
	}
	if err := m.store.SQL.Media.KeepLibraryItem(ctx, attID, origin, m.store.NowMS()); err != nil {
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	item, err := m.store.SQL.Media.FindLibraryItem(ctx, attID)
	if err != nil || item == nil {
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load library item")
	}
	return *item, nil
}

// LibraryDelete removes an item from the media library.
func (m *MediaService) LibraryDelete(ctx context.Context, id string) *protocol.ApiError {
	existing, err := m.store.SQL.Media.FindLibraryItem(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeMediaNotFound, "library item not found")
	}
	if err := m.store.SQL.Media.RemoveLibraryItem(ctx, id, m.store.NowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// LibraryPreviewDelete previews deleting a library item.
func (m *MediaService) LibraryPreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, err := m.store.SQL.Media.FindLibraryItem(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "library item not found")
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Remove %q from media library", existing.Attachment.Name)},
	}, nil
}
