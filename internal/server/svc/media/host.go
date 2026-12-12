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
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

var _ domainmedia.MediaHost = (*Service)(nil)

func toProtocolJobRow(r store.MediaJobRow) protocol.MediaJobRow {
	return protocol.MediaJobRow{
		Id:        r.ID,
		Kind:      r.Kind,
		Phase:     r.Phase,
		Data:      r.Data,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func toStoreJobRow(r protocol.MediaJobRow) store.MediaJobRow {
	return store.MediaJobRow{
		ID:        r.Id,
		Kind:      r.Kind,
		Phase:     r.Phase,
		Data:      r.Data,
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}
}

func toStoreOutbox(items []domainmedia.OutboxEntry) []store.MediaOutboxMessage {
	if len(items) == 0 {
		return nil
	}
	out := make([]store.MediaOutboxMessage, len(items))
	for i, it := range items {
		out[i] = store.MediaOutboxMessage{
			Topic:       it.Topic,
			PayloadJSON: it.PayloadJSON,
		}
	}
	return out
}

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
	now := m.nowMS()
	id := kitcore.PrefixedID("min")
	req := protocol.MediaInputRequest{
		Kind: kind,
		Name: name,
		Mime: mimeType,
		Size: int64(len(data)),
	}
	inp, err := m.storageRepo.ReserveMediaInput(ctx, id, req, now, now+mediaInputTTLMS, maxMediaInputsCount, maxMediaInputsBytes)
	if err != nil {
		return protocol.MediaInputReference{}, err
	}
	if inp == nil {
		return protocol.MediaInputReference{}, protocol.NewApiError(protocol.BizCodeMediaRefused, "media input quota exceeded")
	}
	if _, err := m.storage.Put(ctx, storage.MediaInputKey(id), data, mimeType); err != nil {
		_ = m.storageRepo.DeleteMediaInput(ctx, id)
		return protocol.MediaInputReference{}, err
	}
	hash := sha256HexBytes(data)
	if err := m.storageRepo.SetMediaInputHash(ctx, id, hash); err != nil {
		return protocol.MediaInputReference{}, err
	}
	if err := m.storageRepo.MarkMediaInputReady(ctx, id, now+mediaInputTTLMS); err != nil {
		return protocol.MediaInputReference{}, err
	}
	if err := m.pinInputForJob(ctx, id, jobID); err != nil {
		return protocol.MediaInputReference{}, err
	}
	return protocol.MediaInputReference{
		Id:   id,
		Kind: kind,
		Name: name,
		Mime: mimeType,
		Size: int64(len(data)),
		Hash: hash,
	}, nil
}

// AdoptPreviewInput promotes a generated voiceDesign attachment into a pinned ready MediaInput.
func (m *Service) AdoptPreviewInput(ctx context.Context, jobID, attachmentID string) (string, error) {
	inp, apiErr := m.InputAdopt(ctx, attachmentID)
	if apiErr != nil {
		return "", apiErr
	}
	if err := m.pinInputForJob(ctx, inp.Id, jobID); err != nil {
		return "", err
	}
	return inp.Id, nil
}

func (m *Service) pinInputForJob(ctx context.Context, inputID, jobID string) error {
	return m.storageRepo.PinMediaInput(ctx, inputID, jobID)
}

// ReleaseInputPins unpins all staged media inputs held by jobID.
func (m *Service) ReleaseInputPins(ctx context.Context, jobID string) error {
	_, err := m.storageRepo.ReleaseMediaInputPins(ctx, jobID)
	return err
}

// DeleteInput removes an unpinned staged media input from object storage and SQLite.
func (m *Service) DeleteInput(ctx context.Context, id string) error {
	marked, err := m.storageRepo.MarkMediaInputDeletingIfUnpinned(ctx, id)
	if err != nil || !marked {
		return err
	}
	_, _ = m.storage.Delete(ctx, storage.MediaInputKey(id))
	return m.storageRepo.DeleteMediaInput(ctx, id)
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
	row, err := m.mediaRepo.FindJob(ctx, id)
	if err != nil || row == nil {
		return nil, err
	}
	pr := toProtocolJobRow(*row)
	return &pr, nil
}

// ListRecentMediaJobs loads recent media_job rows restricted to kinds.
func (m *Service) ListRecentMediaJobs(ctx context.Context, kinds []string, limit int) ([]protocol.MediaJobRow, error) {
	rows, err := m.mediaRepo.ListRecentJobsByKinds(ctx, kinds, limit)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = toProtocolJobRow(r)
	}
	return out, nil
}

// ListMediaJobsByPhases loads media_job rows matching kinds and phases.
func (m *Service) ListMediaJobsByPhases(ctx context.Context, kinds []string, phases []string, oldestFirst bool) ([]protocol.MediaJobRow, error) {
	rows, err := m.mediaRepo.ListJobsByKindsAndPhases(ctx, kinds, phases, oldestFirst)
	if err != nil {
		return nil, err
	}
	out := make([]protocol.MediaJobRow, len(rows))
	for i, r := range rows {
		out[i] = toProtocolJobRow(r)
	}
	return out, nil
}

// MutateMediaJob executes an atomic read-modify-write transaction on media_job.
func (m *Service) MutateMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, patch domainmedia.MediaJobPatch) (bool, error) {
	changed, err := m.mediaRepo.MutateJob(ctx, id, activePhases, maxAdmitted, func(row store.MediaJobRow) (store.MediaJobMutateDecision, error) {
		dec, perr := patch(toProtocolJobRow(row))
		if perr != nil || dec.Updated == nil {
			return store.MediaJobMutateDecision{}, perr
		}
		updated := toStoreJobRow(*dec.Updated)
		var genLib *store.MediaGeneratedLibraryRecord
		if dec.GeneratedLibrary != nil {
			genLib = &store.MediaGeneratedLibraryRecord{
				AttachmentID: dec.GeneratedLibrary.AttachmentID,
				Origin:       dec.GeneratedLibrary.Origin,
			}
		}
		return store.MediaJobMutateDecision{
			Updated:            &updated,
			NeedsCapacityCheck: dec.NeedsCapacityCheck,
			ReleaseInputPins:   dec.ReleaseInputPins,
			GeneratedLibrary:   genLib,
			Outbox:             toStoreOutbox(dec.Outbox),
		}, nil
	})
	if errors.Is(err, store.ErrMediaCapacityExceeded) {
		return false, protocol.NewApiError(protocol.BizCodeMediaRefused, "media job is busy")
	}
	return changed, err
}

// AdmitMediaJob executes an atomic deduplication, capacity check, insert, input pin, and outbox transaction.
func (m *Service) AdmitMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, decide domainmedia.MediaJobAdmit) (protocol.MediaJobRow, bool, error) {
	row, admitted, err := m.mediaRepo.AdmitJob(ctx, id, activePhases, maxAdmitted, func(existing *store.MediaJobRow) (store.MediaJobAdmitDecision, error) {
		var exProto *protocol.MediaJobRow
		if existing != nil {
			pr := toProtocolJobRow(*existing)
			exProto = &pr
		}
		dec, derr := decide(exProto)
		if derr != nil {
			return store.MediaJobAdmitDecision{}, derr
		}
		if dec.Existing != nil {
			exStore := toStoreJobRow(*dec.Existing)
			return store.MediaJobAdmitDecision{Existing: &exStore}, nil
		}
		var admitStore *store.MediaJobRow
		if dec.AdmitRow != nil {
			ar := toStoreJobRow(*dec.AdmitRow)
			admitStore = &ar
		}
		return store.MediaJobAdmitDecision{
			AdmitRow:    admitStore,
			PinInputIDs: dec.PinInputIDs,
			Outbox:      toStoreOutbox(dec.Outbox),
		}, nil
	})
	if errors.Is(err, store.ErrMediaCapacityExceeded) {
		return protocol.MediaJobRow{}, false, protocol.NewApiError(protocol.BizCodeMediaRefused, "media job is busy")
	}
	if err != nil {
		return protocol.MediaJobRow{}, false, err
	}
	return toProtocolJobRow(row), admitted, nil
}

func defaultHTTPFetcher() domainmedia.Fetcher {
	return domainmedia.NewStandardHTTPFetcher(120 * time.Second)
}

func defaultDownloadFetcher() domainmedia.Fetcher {
	return domainmedia.NewSafeDownloadFetcher(60 * time.Second)
}
