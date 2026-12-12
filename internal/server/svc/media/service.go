// Package media implements the isolated CAS attachment, media input, async media job, and library service.
// It explicitly depends only on store.MediaService, store.StorageService, storage.Backend, and kit/core.Clock.
package media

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
	"slices"
	"strings"
	"time"

	"vibevalley.dev/vibevalley/internal/env"
	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/feed"
	"vibevalley.dev/vibevalley/internal/server/gateway"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const (
	maxAttachmentBytes  int64 = 50 << 20
	maxMediaUploadBytes int64 = 512 << 20
	maxMediaInputsCount int64 = 256
	maxMediaInputsBytes int64 = 4 << 30
	mediaInputTTLMS     int64 = 24 * 60 * 60 * 1000
)

// Deps declares the explicit, immutable dependencies of the Media service.
type Deps struct {
	MediaRepo           *store.MediaService
	StorageRepo         *store.StorageService
	Storage             storage.Backend
	Clock               kitcore.Clock
	Home                string
	WorkRoot            string
	SyncSlices          feed.SyncFunc
	SceneAccount        func(protocol.ProviderScene) (*protocol.SceneAccount, bool)
	ConnectionAccount   func(connection, model string) (*protocol.SceneAccount, bool)
	ResolveChannelAgent func(ctx context.Context, channelID string) string
	HTTPFetcher         domainmedia.Fetcher
	DownloadFetcher     domainmedia.Fetcher
	EnabledKinds        []string
}

// Service owns CAS attachments, media inputs, SQL-backed async media jobs, and media library items.
type Service struct {
	mediaRepo           *store.MediaService
	storageRepo         *store.StorageService
	storage             storage.Backend
	clock               kitcore.Clock
	home                string
	workRoot            string
	syncSlices          feed.SyncFunc
	sceneAccount        func(protocol.ProviderScene) (*protocol.SceneAccount, bool)
	connectionAccount   func(connection, model string) (*protocol.SceneAccount, bool)
	resolveChannelAgent func(ctx context.Context, channelID string) string
	httpFetcher         domainmedia.Fetcher
	downloadFetcher     domainmedia.Fetcher
	enabledKinds        []string
	engine              *domainmedia.Media
}

// Open boots the Media Service, marks interrupted uploading media inputs failed,
// and opens the underlying domainmedia.Media job engine with restart recovery.
func Open(ctx context.Context, deps Deps) (*Service, error) {
	clk := deps.Clock
	if clk == nil {
		clk = kitcore.SystemClock{}
	}
	httpFetch := deps.HTTPFetcher
	if httpFetch == nil {
		httpFetch = defaultHTTPFetcher()
	}
	dlFetch := deps.DownloadFetcher
	if dlFetch == nil {
		dlFetch = defaultDownloadFetcher()
	}
	kinds := slices.Clone(deps.EnabledKinds)
	if len(kinds) == 0 {
		kinds = []string{"image"}
	}
	if deps.StorageRepo != nil {
		_, _ = deps.StorageRepo.FailUploadingMediaInputs(ctx)
	}
	svc := &Service{
		mediaRepo:           deps.MediaRepo,
		storageRepo:         deps.StorageRepo,
		storage:             deps.Storage,
		clock:               clk,
		home:                deps.Home,
		workRoot:            deps.WorkRoot,
		syncSlices:          deps.SyncSlices,
		sceneAccount:        deps.SceneAccount,
		connectionAccount:   deps.ConnectionAccount,
		resolveChannelAgent: deps.ResolveChannelAgent,
		httpFetcher:         httpFetch,
		downloadFetcher:     dlFetch,
		enabledKinds:        kinds,
	}
	if deps.MediaRepo != nil {
		eng, err := domainmedia.OpenWithHostAndKinds(ctx, svc, kinds)
		if err != nil {
			return nil, err
		}
		svc.engine = eng
	}
	return svc, nil
}

// New opens a Media Service with context.Background() for unit test convenience.
func New(deps Deps) *Service {
	svc, err := Open(context.Background(), deps)
	if err != nil {
		panic(err)
	}
	return svc
}

// Close stops background media workers and sweeper tasks.
func (m *Service) Close() {
	if m != nil && m.engine != nil {
		m.engine.Close()
	}
}

// SpeechStreams returns the SpeechStreams port backed by the active Media engine.
func (m *Service) SpeechStreams() domainmedia.SpeechStreams {
	if m == nil {
		return nil
	}
	return m.engine
}

// SubscribeAnnouncements subscribes to orchestrator image ready announcements.
func (m *Service) SubscribeAnnouncements() (<-chan domainmedia.MediaAnnouncement, func()) {
	if m == nil || m.engine == nil {
		ch := make(chan domainmedia.MediaAnnouncement)
		close(ch)
		return ch, func() {}
	}
	return m.engine.SubscribeAnnouncements()
}

func (m *Service) engineHandles(kind string) bool {
	return m != nil && m.engine != nil && slices.Contains(m.enabledKinds, kind)
}

func (m *Service) nowMS() int64 {
	return m.clock.Now().UnixMilli()
}

func (m *Service) publishOps(ctx context.Context) {
	m.syncSlices.Sync(ctx, protocol.SliceMaskOps)
}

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

func (m *Service) storeAttachmentBytes(ctx context.Context, name, contentType string, data []byte) (protocol.Attachment, *protocol.ApiError) {
	if int64(len(data)) > maxAttachmentBytes {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "attachment exceeds maximum size")
	}
	if strings.TrimSpace(name) == "" {
		name = "attachment"
	}
	ct := inferContentType(name, contentType)
	id := sha256HexBytes(data)
	if _, err := m.storage.Put(ctx, storage.AttachmentKey(id), data, ct); err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := m.storageRepo.InsertAttachment(ctx, id, name, ct, int64(len(data)), m.nowMS()); err != nil {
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
func (m *Service) AttachmentCreate(ctx context.Context, req protocol.AttachmentUpload) (protocol.Attachment, *protocol.ApiError) {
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
func (m *Service) AttachmentImportPath(ctx context.Context, req protocol.AttachmentImportPathInput) (protocol.Attachment, *protocol.ApiError) {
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
func (m *Service) AttachmentReadBytes(ctx context.Context, id string) (string, []byte, *protocol.ApiError) {
	att, err := m.storageRepo.FindAttachment(ctx, id)
	if err != nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	data, _, ok, err := m.storage.Get(ctx, storage.AttachmentKey(id))
	if err != nil {
		return "", nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return "", nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
	}
	return att.Name, data, nil
}

// OpenAttachment implements gateway.MediaPort for GET /attachment/{id}.
func (m *Service) OpenAttachment(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	att, err := m.storageRepo.FindAttachment(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return nil, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	key := storage.AttachmentKey(id)
	meta, ok, err := m.storage.Head(ctx, key)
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
			rc, _, found, openErr := m.storage.Open(ctx, key)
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

// --- Media Inputs ---

// InputCreate reserves a new media input slot in SQL.
func (m *Service) InputCreate(ctx context.Context, req protocol.MediaInputRequest) (protocol.MediaInput, *protocol.ApiError) {
	if strings.TrimSpace(req.Name) == "" {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "media input name is required")
	}
	if req.Size < 0 || req.Size > maxMediaUploadBytes {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "media input size out of bounds")
	}
	now := m.nowMS()
	id := kitcore.PrefixedID("min")
	inp, err := m.storageRepo.ReserveMediaInput(ctx, id, req, now, now+mediaInputTTLMS, maxMediaInputsCount, maxMediaInputsBytes)
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, err.Error())
	}
	if inp == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "media input quota exceeded")
	}
	return *inp, nil
}

// InputAdopt promotes an existing attachment into a ready MediaInput.
func (m *Service) InputAdopt(ctx context.Context, attachmentID string) (protocol.MediaInput, *protocol.ApiError) {
	att, err := m.storageRepo.FindAttachment(ctx, attachmentID)
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if att == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment not found")
	}
	data, _, ok, err := m.storage.Get(ctx, storage.AttachmentKey(att.Id))
	if err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !ok {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeNotFound, "attachment content missing")
	}
	now := m.nowMS()
	id := kitcore.PrefixedID("min")
	req := protocol.MediaInputRequest{
		Kind: inferMediaInputKind(att.Type),
		Name: att.Name,
		Mime: att.Type,
		Size: int64(len(data)),
	}
	inp, err := m.storageRepo.ReserveMediaInput(ctx, id, req, now, now+mediaInputTTLMS, maxMediaInputsCount, maxMediaInputsBytes)
	if err != nil || inp == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "unable to reserve media input")
	}
	if _, err := m.storage.Put(ctx, storage.MediaInputKey(id), data, att.Type); err != nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	hash := sha256HexBytes(data)
	_ = m.storageRepo.SetMediaInputHash(ctx, id, hash)
	_ = m.storageRepo.MarkMediaInputReady(ctx, id, now+mediaInputTTLMS)
	ready, err := m.storageRepo.FindMediaInputWrite(ctx, id)
	if err != nil || ready == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load adopted media input")
	}
	return *ready, nil
}

// InputList returns all tracked media inputs from SQL.
func (m *Service) InputList(ctx context.Context) []protocol.MediaInput {
	items, err := m.storageRepo.ListMediaInputs(ctx)
	if err != nil {
		return []protocol.MediaInput{}
	}
	return protocol.NonNilSlice(items)
}

// InputDelete removes an unpinned media input from Storage and SQL.
func (m *Service) InputDelete(ctx context.Context, id string) *protocol.ApiError {
	existing, err := m.storageRepo.FindMediaInput(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	marked, err := m.storageRepo.MarkMediaInputDeletingIfUnpinned(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if !marked {
		return protocol.NewApiError(protocol.BizCodeMediaRefused, "media input is currently pinned by an active job")
	}
	_, _ = m.storage.Delete(ctx, storage.MediaInputKey(id))
	if err := m.storageRepo.DeleteMediaInput(ctx, id); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// InputPreviewDelete describes what deleting a media input will do.
func (m *Service) InputPreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, err := m.storageRepo.FindMediaInput(ctx, id)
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
func (m *Service) OpenMediaInput(ctx context.Context, id string) (*gateway.MediaFile, *protocol.ApiError) {
	inp, err := m.storageRepo.FindMediaInput(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inp == nil {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	key := storage.MediaInputKey(id)
	meta, ok, err := m.storage.Head(ctx, key)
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
			rc, _, found, openErr := m.storage.Open(ctx, key)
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
func (m *Service) MediaInputLocalPath(id string) string {
	key := storage.MediaInputKey(id)
	if lp, ok := m.storage.(interface{ LocalPath(string) (string, error) }); ok {
		if p, err := lp.LocalPath(key); err == nil && p != "" {
			return p
		}
	}
	return filepath.Join(env.HomeSubdirAttachments.PathUnder(m.home), filepath.FromSlash(key))
}

// UploadMediaInput implements gateway.MediaPort for PUT /media/input/{id}/content with a 512 MiB cap.
// Streams into a temp file with io.TeeReader SHA-256 hashing so large uploads never buffer 512 MiB in RAM.
func (m *Service) UploadMediaInput(ctx context.Context, id string, contentType string, r io.Reader) (json.RawMessage, *protocol.ApiError) {
	inp, err := m.storageRepo.FindMediaInputWrite(ctx, id)
	if err != nil {
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if inp == nil {
		return nil, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseUploading)

	tmp, err := os.CreateTemp("", "vv-media-upload-*.tmp")
	if err != nil {
		_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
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
		_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, copyErr.Error())
	}
	if n > maxMediaUploadBytes {
		_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodePayloadTooLarge, "media upload exceeds 512 MiB limit")
	}
	ct := inferContentType(inp.Name, contentType)
	if inp.Mime != "" {
		ct = inp.Mime
	}
	if _, seekErr := tmp.Seek(0, io.SeekStart); seekErr != nil {
		_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
		return nil, protocol.NewApiError(protocol.BizCodeInternalError, seekErr.Error())
	}
	if streamer, ok := m.storage.(interface {
		PutStream(context.Context, string, io.Reader, string) (storage.ObjectMeta, error)
	}); ok {
		if _, err := streamer.PutStream(ctx, storage.MediaInputKey(id), tmp, ct); err != nil {
			_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	} else {
		data, readErr := io.ReadAll(tmp)
		if readErr != nil {
			_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, readErr.Error())
		}
		if _, err := m.storage.Put(ctx, storage.MediaInputKey(id), data, ct); err != nil {
			_ = m.storageRepo.SetMediaInputPhase(ctx, id, protocol.MediaInputPhaseFailed)
			return nil, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
		}
	}
	now := m.nowMS()
	_ = m.storageRepo.SetMediaInputHash(ctx, id, hex.EncodeToString(hasher.Sum(nil)))
	_ = m.storageRepo.MarkMediaInputReady(ctx, id, now+mediaInputTTLMS)
	updated, err := m.storageRepo.FindMediaInputWrite(ctx, id)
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

