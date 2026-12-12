package media

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/store"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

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

func (m *Service) saveJob(ctx context.Context, job protocol.MediaJob) *protocol.ApiError {
	raw, err := json.Marshal(job)
	if err != nil {
		return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	id, kind, phase, createdAt, updatedAt := mediaJobMeta(job)
	if err := m.mediaRepo.SaveJob(ctx, store.MediaJobRow{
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

func (m *Service) loadJob(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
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

func (m *Service) mediaInputRef(ctx context.Context, inputID string) (*protocol.MediaInputReference, *protocol.ApiError) {
	inp, err := m.storageRepo.FindMediaInput(ctx, inputID)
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
func (m *Service) DialogueCreate(ctx context.Context, req protocol.MediaSpeakersRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	if len(req.Segments) == 0 {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "dialogue requires at least one segment")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) VoiceDesignCreate(ctx context.Context, req protocol.MediaVoiceDesignRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Text) == "" {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "voice design text is required")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) CloneCreate(ctx context.Context, req protocol.MediaCloneRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	ref, apiErr := m.mediaInputRef(ctx, req.Input)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) TranscriptionCreate(ctx context.Context, req protocol.MediaTranscriptionRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	ref, apiErr := m.mediaInputRef(ctx, req.Input)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) AudioResume(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if job.Audio == nil {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an audio job")
	}
	job.Audio.Phase = protocol.MediaPhaseQueued
	job.Audio.PhaseText = "resumed"
	job.Audio.UpdatedAt = m.nowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return *job.Audio, nil
}

// AudioPreviewCleanup previews cleanup of an audio job's remote artifacts.
func (m *Service) AudioPreviewCleanup(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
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
func (m *Service) AudioCleanup(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaAudioJob{}, apiErr
	}
	if job.Audio == nil {
		return protocol.MediaAudioJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an audio job")
	}
	job.Audio.CanCleanup = false
	job.Audio.UpdatedAt = m.nowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return *job.Audio, nil
}

// ImageCreate admits and executes an image generation job through the single Media job engine.
func (m *Service) ImageCreate(ctx context.Context, req protocol.MediaImageRequest) (protocol.MediaImageJob, *protocol.ApiError) {
	return m.ImageCreateWithSource(ctx, req, protocol.MediaSourceUser())
}

// ImageCreateWithSource admits and executes an image generation job for a user or orchestrator source.
func (m *Service) ImageCreateWithSource(ctx context.Context, req protocol.MediaImageRequest, source protocol.MediaSource) (protocol.MediaImageJob, *protocol.ApiError) {
	if req.Id == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	return m.engine.Image(ctx, req, source)
}

// UnderstandingCreate queues a multimodal understanding job.
func (m *Service) UnderstandingCreate(ctx context.Context, req protocol.MediaUnderstandingRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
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
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) UnderstandingAuthorize(ctx context.Context, req protocol.MediaUnderstandingAuthorizationRequest) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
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
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) UnderstandingStart(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaUnderstandingJob{}, apiErr
	}
	if job.Understanding == nil {
		return protocol.MediaUnderstandingJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not an understanding job")
	}
	job.Understanding.Phase = protocol.MediaUnderstandingPhaseQueued
	job.Understanding.PhaseText = "queued"
	job.Understanding.UpdatedAt = m.nowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return *job.Understanding, nil
}

// UnderstandingCleanup marks cleanup complete for an understanding job.
func (m *Service) UnderstandingCleanup(ctx context.Context, id string) (protocol.MediaUnderstandingJob, *protocol.ApiError) {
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
	job.Understanding.UpdatedAt = m.nowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaUnderstandingJob{}, err
	}
	return *job.Understanding, nil
}

// SpeechCreate queues a text-to-speech synthesis job.
func (m *Service) SpeechCreate(ctx context.Context, req protocol.MediaSpeechRequest) (protocol.MediaSpeechJob, *protocol.ApiError) {
	if strings.TrimSpace(req.Text) == "" {
		return protocol.MediaSpeechJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "speech text is required")
	}
	if strings.TrimSpace(req.Id) == "" {
		req.Id = kitcore.PrefixedID("mjob")
	}
	now := m.nowMS()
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
func (m *Service) SpeechResume(ctx context.Context, id string) (protocol.MediaSpeechJob, *protocol.ApiError) {
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaSpeechJob{}, apiErr
	}
	if job.Speech == nil {
		return protocol.MediaSpeechJob{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "job is not a speech job")
	}
	job.Speech.Phase = protocol.MediaPhaseQueued
	job.Speech.PhaseText = "resumed"
	job.Speech.UpdatedAt = m.nowMS()
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	return *job.Speech, nil
}

// JobGet returns a single media job by id.
func (m *Service) JobGet(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	if m.engineHandles(row.Kind) {
		return m.engine.Get(ctx, id)
	}
	return m.loadJob(ctx, id)
}

// JobCancel cancels an in-flight media job.
func (m *Service) JobCancel(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	if m.engineHandles(row.Kind) {
		return m.engine.Cancel(ctx, id)
	}
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.nowMS()
	switch {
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
	_, _ = m.storageRepo.ReleaseMediaInputPins(ctx, id)
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaJob{}, err
	}
	return job, nil
}

// JobPreviewRelease previews releasing a media job's temporary buffers.
func (m *Service) JobPreviewRelease(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.Preview{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	if m.engineHandles(row.Kind) {
		return m.engine.PreviewRelease(ctx, id)
	}
	return protocol.Preview{
		Does: []string{fmt.Sprintf("Release pinned media inputs and temporary state for job %s", id)},
	}, nil
}

// JobRelease releases pinned inputs and marks CanRelease=false on a media job.
func (m *Service) JobRelease(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	if m.engineHandles(row.Kind) {
		return m.engine.Release(ctx, id)
	}
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.nowMS()
	if job.Speech != nil {
		job.Speech.CanRelease = false
		job.Speech.UpdatedAt = now
	}
	if job.Audio != nil {
		job.Audio.CanRelease = false
		job.Audio.UpdatedAt = now
	}
	_, _ = m.storageRepo.ReleaseMediaInputPins(ctx, id)
	if err := m.saveJob(ctx, job); err != nil {
		return protocol.MediaJob{}, err
	}
	return job, nil
}

// JobDownload retries downloading a media job's output artifact.
func (m *Service) JobDownload(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if row == nil {
		return protocol.MediaJob{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media job not found")
	}
	if m.engineHandles(row.Kind) {
		return m.engine.RetryDownload(ctx, id)
	}
	job, apiErr := m.loadJob(ctx, id)
	if apiErr != nil {
		return protocol.MediaJob{}, apiErr
	}
	now := m.nowMS()
	switch {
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
func (m *Service) JobList(ctx context.Context) []protocol.MediaJob {
	rows, err := m.mediaRepo.ListRecentJobs(ctx, 200)
	if err != nil {
		return []protocol.MediaJob{}
	}
	var engMap map[string]protocol.MediaJob
	if m.engine != nil {
		if engJobs, apiErr := m.engine.List(ctx); apiErr == nil {
			engMap = make(map[string]protocol.MediaJob, len(engJobs))
			for _, ej := range engJobs {
				id, _, _, _, _ := mediaJobMeta(ej)
				if id != "" {
					engMap[id] = ej
				}
			}
		}
	}
	out := make([]protocol.MediaJob, 0, len(rows))
	for _, r := range rows {
		if m.engineHandles(r.Kind) {
			if ej, ok := engMap[r.ID]; ok {
				out = append(out, ej)
			} else if ej, apiErr := m.engine.Get(ctx, r.ID); apiErr == nil {
				out = append(out, ej)
			}
			continue
		}
		var job protocol.MediaJob
		if json.Unmarshal([]byte(r.Data), &job) == nil {
			out = append(out, job)
		}
	}
	return out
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

// LibraryAdd adds an existing attachment or local file path to the media library.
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
	default:
		return protocol.LibraryItem{}, protocol.NewApiError(protocol.BizCodeInvalidInput, "library.add requires attachment or path")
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
