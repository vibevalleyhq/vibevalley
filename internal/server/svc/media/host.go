package media

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	domainmedia "vibevalley.dev/vibevalley/internal/media"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/internal/server/storage"
	"vibevalley.dev/vibevalley/internal/store"
)

var (
	_ domainmedia.MediaHost     = (*Service)(nil)
	_ domainmedia.MediaJobStore = (*Service)(nil)
)

// Now returns the current clock timestamp in Unix milliseconds.
func (m *Service) Now() int64 {
	return m.nowMS()
}

// HTTP returns the outbound MOSS API HTTP fetcher.
func (m *Service) HTTP() domainmedia.Fetcher {
	return m.httpFetcher
}

// Download returns the SSRF-guarded public HTTPS asset download fetcher.
func (m *Service) Download() domainmedia.Fetcher {
	return m.downloadFetcher
}

// MarkDirty synchronously flushes dirty slices (OpsSlice) into StateFeed.
func (m *Service) MarkDirty(mask protocol.SliceMask) {
	m.syncSlices.Sync(context.Background(), mask)
}

// SceneAccount resolves bound provider credentials for scene.
func (m *Service) SceneAccount(scene protocol.ProviderScene) (*protocol.SceneAccount, bool) {
	if m.sceneAccount == nil {
		return nil, false
	}
	return m.sceneAccount(scene)
}

// ConnectionAccount resolves provider credentials for connection ID and optional model override.
func (m *Service) ConnectionAccount(connection, model string) (*protocol.SceneAccount, bool) {
	if m.connectionAccount == nil {
		return nil, false
	}
	return m.connectionAccount(connection, model)
}

// GetInput loads a staged media input row from SQLite.
func (m *Service) GetInput(ctx context.Context, id string) (protocol.MediaInput, error) {
	inp, err := m.storageRepo.FindMediaInputWrite(ctx, id)
	if err != nil {
		return protocol.MediaInput{}, err
	}
	if inp == nil {
		return protocol.MediaInput{}, protocol.NewApiError(protocol.BizCodeMediaNotFound, "media input not found")
	}
	return *inp, nil
}

// OpenInput opens a seekable stream to a staged media input's object content.
func (m *Service) OpenInput(ctx context.Context, id string) (io.ReadSeekCloser, error) {
	rc, _, found, err := m.storage.Open(ctx, storage.MediaInputKey(id))
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, os.ErrNotExist
	}
	return rc, nil
}

// StageInput reserves, writes, marks ready, and pins a generated media input for jobID.
func (m *Service) StageInput(ctx context.Context, jobID string, kind protocol.MediaInputKind, name, mimeType string, data []byte) (protocol.MediaInputReference, error) {
	ref, apiErr := m.stageMediaInputBytes(ctx, kind, name, mimeType, data)
	if apiErr != nil {
		return protocol.MediaInputReference{}, apiErr
	}
	if err := m.storageRepo.PinMediaInput(ctx, ref.Id, jobID); err != nil {
		return protocol.MediaInputReference{}, err
	}
	return ref, nil
}

// AdoptPreviewInput promotes a generated voiceDesign attachment into a pinned ready MediaInput.
func (m *Service) AdoptPreviewInput(ctx context.Context, jobID, attachmentID string) (string, error) {
	inp, apiErr := m.InputAdopt(ctx, attachmentID)
	if apiErr != nil {
		return "", apiErr
	}
	if err := m.storageRepo.PinMediaInput(ctx, inp.Id, jobID); err != nil {
		return "", err
	}
	return inp.Id, nil
}

// ReleaseInputPins unpins all staged media inputs held by jobID.
func (m *Service) ReleaseInputPins(ctx context.Context, jobID string) error {
	_, err := m.storageRepo.ReleaseMediaInputPins(ctx, jobID)
	return err
}

// DeleteInput removes an unpinned staged media input from object storage and SQLite.
func (m *Service) DeleteInput(ctx context.Context, id string) error {
	_, err := m.deleteUnpinnedMediaInput(ctx, id)
	return err
}

// KeepAttachment stores content-addressed attachment bytes and records metadata in SQLite.
func (m *Service) KeepAttachment(ctx context.Context, data []byte, name, contentType string) (protocol.Attachment, error) {
	att, apiErr := m.storeAttachmentBytes(ctx, name, contentType, data)
	if apiErr != nil {
		return protocol.Attachment{}, apiErr
	}
	return att, nil
}

// FindMediaJob loads a single persisted media_job row by ID.
func (m *Service) FindMediaJob(ctx context.Context, id string) (*protocol.MediaJobRow, error) {
	return m.mediaRepo.FindJob(ctx, id)
}

// ListRecentMediaJobs loads recent media_job rows.
func (m *Service) ListRecentMediaJobs(ctx context.Context, limit int) ([]protocol.MediaJobRow, error) {
	return m.mediaRepo.ListRecentJobs(ctx, limit)
}

// ListMediaJobsByPhases loads media_job rows matching phases.
func (m *Service) ListMediaJobsByPhases(ctx context.Context, phases []string, oldestFirst bool) ([]protocol.MediaJobRow, error) {
	return m.mediaRepo.ListJobsByPhases(ctx, phases, oldestFirst)
}

// MutateMediaJob executes an atomic read-modify-write transaction on media_job.
func (m *Service) MutateMediaJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	patch func(row protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error),
) (bool, error) {
	changed, err := m.mediaRepo.MutateJob(ctx, id, activePhases, maxAdmitted, patch)
	if errors.Is(err, store.ErrMediaCapacityExceeded) {
		return false, protocol.NewApiError(protocol.BizCodeMediaRefused, "media job is busy")
	}
	return changed, err
}

// AdmitMediaJob executes an atomic deduplication, capacity check, insert, input pin, and outbox transaction.
func (m *Service) AdmitMediaJob(
	ctx context.Context,
	id string,
	activePhases []string,
	maxAdmitted int,
	decide func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error),
) (protocol.MediaJobRow, bool, error) {
	row, admitted, err := m.mediaRepo.AdmitJob(ctx, id, activePhases, maxAdmitted, decide)
	if errors.Is(err, store.ErrMediaCapacityExceeded) {
		return protocol.MediaJobRow{}, false, protocol.NewApiError(protocol.BizCodeMediaRefused, "media job is busy")
	}
	return row, admitted, err
}

func defaultHTTPFetcher() domainmedia.Fetcher {
	return domainmedia.NewStandardHTTPFetcher(120 * time.Second)
}

func defaultDownloadFetcher() domainmedia.Fetcher {
	return domainmedia.NewSafeDownloadFetcher(60 * time.Second)
}
