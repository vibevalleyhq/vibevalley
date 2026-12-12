package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path"
	"net/url"
	"strings"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

func ensureMediaJobID(id string) string {
	if strings.TrimSpace(id) == "" {
		return kitcore.PrefixedID("mjob")
	}
	return id
}

// DialogueCreate admits and executes a multi-speaker dialogue audio job.
func (m *Service) DialogueCreate(ctx context.Context, req protocol.MediaSpeakersRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	return m.DialogueCreateWithSource(ctx, req, protocol.MediaSourceUser())
}

// DialogueCreateWithSource admits and executes a multi-speaker dialogue audio job for user or orchestrator source.
func (m *Service) DialogueCreateWithSource(ctx context.Context, req protocol.MediaSpeakersRequest, source protocol.MediaSource) (protocol.MediaAudioJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.Speakers(ctx, req, source)
}

// VoiceDesignCreate admits and executes a voice design audio job.
func (m *Service) VoiceDesignCreate(ctx context.Context, req protocol.MediaVoiceDesignRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	return m.VoiceDesignCreateWithSource(ctx, req, protocol.MediaSourceUser())
}

// VoiceDesignCreateWithSource admits and executes a voice design audio job for user or orchestrator source.
func (m *Service) VoiceDesignCreateWithSource(ctx context.Context, req protocol.MediaVoiceDesignRequest, source protocol.MediaSource) (protocol.MediaAudioJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.VoiceDesign(ctx, req, source)
}

// CloneCreate admits and executes a voice cloning job.
func (m *Service) CloneCreate(ctx context.Context, req protocol.MediaCloneRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.CloneVoice(ctx, req)
}

// TranscriptionCreate admits and executes a speech-to-text transcription job.
func (m *Service) TranscriptionCreate(ctx context.Context, req protocol.MediaTranscriptionRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.Transcription(ctx, req)
}

// AudioResume resumes polling an interrupted async audio job with a saved remoteTask.
func (m *Service) AudioResume(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	return m.engine.AudioResume(ctx, id)
}

// AudioPreviewCleanup previews remote artifact cleanup for a settled audio job.
func (m *Service) AudioPreviewCleanup(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	return m.engine.PreviewAudioCleanup(ctx, id)
}

// AudioCleanup executes remote artifact cleanup on a settled audio job.
func (m *Service) AudioCleanup(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	return m.engine.AudioCleanup(ctx, id)
}

// ImageCreate admits and executes an image generation job through the single Media job engine.
func (m *Service) ImageCreate(ctx context.Context, req protocol.MediaImageRequest) (protocol.MediaImageJob, *protocol.ApiError) {
	return m.ImageCreateWithSource(ctx, req, protocol.MediaSourceUser())
}

// ImageCreateWithSource admits and executes an image generation job for a user or orchestrator source.
func (m *Service) ImageCreateWithSource(ctx context.Context, req protocol.MediaImageRequest, source protocol.MediaSource) (protocol.MediaImageJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.Image(ctx, req, source)
}

// UnderstandingCreate admits and executes a direct user multimodal understanding job.
func (m *Service) UnderstandingCreate(ctx context.Context, req protocol.MediaUnderstandingRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.Understanding(ctx, req)
}

// UnderstandingAuthorize creates an authorized understanding job awaiting explicit orchestrator start.
func (m *Service) UnderstandingAuthorize(ctx context.Context, req protocol.MediaUnderstandingAuthorizationRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.AuthorizeUnderstanding(ctx, req)
}

// UnderstandingStart transitions an authorized understanding job into queued execution for the bound channel agent.
func (m *Service) UnderstandingStart(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	return m.engine.StartUnderstandingWithAgent(ctx, id, func(ch string) string {
		if m.resolveChannelAgent != nil {
			return m.resolveChannelAgent(ctx, ch)
		}
		return ""
	})
}

// UnderstandingCleanup retries remote file cleanup for a settled understanding job.
func (m *Service) UnderstandingCleanup(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	return m.engine.UnderstandingCleanup(ctx, id)
}

// SpeechCreate admits and executes a text-to-speech synthesis job.
func (m *Service) SpeechCreate(ctx context.Context, req protocol.MediaSpeechRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
	return m.SpeechCreateWithSource(ctx, req, protocol.MediaSourceUser())
}

// SpeechCreateWithSource admits and executes a text-to-speech synthesis job for user or orchestrator source.
func (m *Service) SpeechCreateWithSource(ctx context.Context, req protocol.MediaSpeechRequest, source protocol.MediaSource) (protocol.MediaSpeechJob, *protocol.ApiError) {
	req.Id = ensureMediaJobID(req.Id)
	return m.engine.Speech(ctx, req, source)
}

// SpeechResume resumes polling an interrupted async speech synthesis job with a saved remoteTask.
func (m *Service) SpeechResume(ctx context.Context, id string) (protocol.MediaSpeechJob, *protocol.ApiError) {
	return m.engine.Resume(ctx, id)
}

// JobGet returns a single projected media job by ID.
func (m *Service) JobGet(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	return m.engine.Get(ctx, id)
}

// JobCancel cancels an active media job.
func (m *Service) JobCancel(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	return m.engine.Cancel(ctx, id)
}

// JobPreviewRelease previews releasing a settled media job's temporary inputs and buffers.
func (m *Service) JobPreviewRelease(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	return m.engine.PreviewRelease(ctx, id)
}

// JobRelease releases pinned inputs and temporary buffers on a settled media job.
func (m *Service) JobRelease(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	return m.engine.Release(ctx, id)
}

// JobDownload retries downloading a media job's output artifact without re-submitting billing work.
func (m *Service) JobDownload(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	return m.engine.RetryDownload(ctx, id)
}

// JobList returns recent projected media jobs ordered newest first.
func (m *Service) JobList(ctx context.Context) []protocol.MediaJob {
	if m == nil || m.engine == nil {
		return []protocol.MediaJob{}
	}
	jobs, apiErr := m.engine.List(ctx)
	if apiErr != nil {
		return []protocol.MediaJob{}
	}
	return protocol.NonNilSlice(jobs)
}

// --- Media Library (SQL-backed via store.SQL.Media) ---

// LibraryList lists kept media library items with optional filtering and sorting.
func (m *Service) LibraryList(ctx context.Context, req protocol.LibraryListRequest) []protocol.LibraryItem {
	items, err := m.mediaRepo.ListLibraryItems(ctx, req, 200)
	if err != nil {
		return []protocol.LibraryItem{}
	}
	return protocol.NonNilSlice(items)
}

// LibraryAdd adds an existing attachment, local file path, or SSRF-guarded HTTPS URL to the media library.
func (m *Service) LibraryAdd(ctx context.Context, req protocol.LibraryAddRequest) (protocol.LibraryItem, *protocol.ApiError) {
	var attID string
	var origin protocol.LibraryOrigin
	switch {
	case req.Attachment != nil && strings.TrimSpace(*req.Attachment) != "":
		attID = strings.TrimSpace(*req.Attachment)
		att, err := m.storageRepo.FindAttachment(ctx, attID)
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
	case req.Url != nil && strings.TrimSpace(*req.Url) != "":
		rawURL := strings.TrimSpace(*req.Url)
		parsedURL, err := url.Parse(rawURL)
		if err != nil || !strings.EqualFold(parsedURL.Scheme, "https") || parsedURL.Host == "" {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "library URL must use https")
		}
		resp, ferr := m.Download().Fetch(ctx, domainmedia.HTTPRequest{
			Method: http.MethodGet,
			URL:    rawURL,
		})
		if ferr != nil {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeMediaRefused, ferr.Error())
		}
		defer func() {
			if resp != nil && resp.Body != nil {
				_ = resp.Body.Close()
			}
		}()
		if resp.Status < 200 || resp.Status >= 300 {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeMediaRefused, fmt.Sprintf("download returned HTTP %d", resp.Status))
		}
		data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxAttachmentBytes+1))
		if rerr != nil {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, rerr.Error())
		}
		if int64(len(data)) > maxAttachmentBytes {
			return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "downloaded file exceeds maximum attachment size")
		}
		name := path.Base(parsedURL.Path)
		if name == "" || name == "." || name == "/" {
			name = "asset"
		}
		if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
			name = strings.TrimSpace(*req.Name)
		}
		att, apiErr := m.storeAttachmentBytes(ctx, name, resp.MediaType(), data)
		if apiErr != nil {
			return protocol.LibraryItem{}, apiErr
		}
		attID = att.Id
		origin = protocol.LibraryOriginFetched("user", nil, protocol.LibraryOriginFetchedFromUrl(rawURL))
	default:
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "library.add requires attachment, path, or url")
	}
	if err := m.mediaRepo.KeepLibraryItem(ctx, attID, origin, m.nowMS()); err != nil {
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	item, err := m.mediaRepo.FindLibraryItem(ctx, attID)
	if err != nil || item == nil {
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInternalError, "failed to load library item")
	}
	return *item, nil
}

// LibraryDelete removes an item from the media library.
func (m *Service) LibraryDelete(ctx context.Context, id string) *protocol.ApiError {
	existing, err := m.mediaRepo.FindLibraryItem(ctx, id)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if existing == nil {
		return protocol.NewApiError(protocol.BizCodeMediaNotFound, "library item not found")
	}
	if err := m.mediaRepo.RemoveLibraryItem(ctx, id, m.nowMS()); err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	return nil
}

// LibraryPreviewDelete previews deleting a library item.
func (m *Service) LibraryPreviewDelete(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	existing, err := m.mediaRepo.FindLibraryItem(ctx, id)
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
