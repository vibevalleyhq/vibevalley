package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"github.com/google/uuid"
)

// ManualClock is a deterministic millisecond clock for offline unit tests.
type ManualClock struct {
	now atomic.Int64
}

// NewManualClock constructs a ManualClock initialized to startMs.
func NewManualClock(startMs int64) *ManualClock {
	c := &ManualClock{}
	c.now.Store(startMs)
	return c
}

// Now returns the current clock time in milliseconds.
func (c *ManualClock) Now() int64 {
	return c.now.Load()
}

// Advance advances the clock by deltaMs milliseconds.
func (c *ManualClock) Advance(deltaMs int64) {
	c.now.Add(deltaMs)
}

type fakeInputEntry struct {
	input MediaInput
	path  string
	pins  map[string]struct{}
}

// FakeMediaHost is an in-memory + tempdir implementation of MediaHost for deterministic offline tests.
type FakeMediaHost struct {
	root          string
	clock         *ManualClock
	httpFetcher   Fetcher
	dlFetcher     Fetcher
	WriteGate     sync.Mutex // Exposed for concurrency/non-blocking drop regression tests.

	mu            sync.Mutex
	scenes        map[ProviderScene]SceneAccount
	connections   map[string]SceneAccount
	inputs        map[string]*fakeInputEntry
	attachments   map[string]Attachment
	attachPaths   map[string]string
	jobs          map[string]MediaJobRow
	library       map[string]LibraryItem
	removedLib    map[string]bool
	recordedJobs  map[string]bool
	dirtyMasks    []SliceMask
}

// NewFakeMediaHost constructs a FakeMediaHost rooted in dir.
func NewFakeMediaHost(dir string, clock *ManualClock, httpFetcher, dlFetcher Fetcher) *FakeMediaHost {
	if clock == nil {
		clock = NewManualClock(1_700_000_000_000)
	}
	return &FakeMediaHost{
		root:         dir,
		clock:        clock,
		httpFetcher:  httpFetcher,
		dlFetcher:    dlFetcher,
		scenes:       make(map[ProviderScene]SceneAccount),
		connections:  make(map[string]SceneAccount),
		inputs:       make(map[string]*fakeInputEntry),
		attachments:  make(map[string]Attachment),
		attachPaths:  make(map[string]string),
		jobs:         make(map[string]MediaJobRow),
		library:      make(map[string]LibraryItem),
		removedLib:   make(map[string]bool),
		recordedJobs: make(map[string]bool),
	}
}

// BindScene binds a provider scene and its underlying connection in FakeMediaHost.
func (h *FakeMediaHost) BindScene(scene ProviderScene, connection string, revision int64, model, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	acc := SceneAccount{Connection: connection, Revision: revision, Model: model, Key: key}
	h.scenes[scene] = acc
	h.connections[connection] = acc
}

// AttachmentPath returns the local file path of a stored CAS attachment.
func (h *FakeMediaHost) AttachmentPath(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.attachPaths[id]
}

func (h *FakeMediaHost) Now() int64        { return h.clock.Now() }
func (h *FakeMediaHost) HTTP() Fetcher     { return h.httpFetcher }
func (h *FakeMediaHost) Download() Fetcher { return h.dlFetcher }

func (h *FakeMediaHost) MarkDirty(mask SliceMask) {
	h.mu.Lock()
	h.dirtyMasks = append(h.dirtyMasks, mask)
	h.mu.Unlock()
}

func (h *FakeMediaHost) SceneAccount(scene ProviderScene) (*SceneAccount, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	acc, ok := h.scenes[scene]
	if !ok {
		return nil, false
	}
	return &acc, true
}

func (h *FakeMediaHost) ConnectionAccount(connection, model string) (*SceneAccount, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	acc, ok := h.connections[connection]
	if !ok {
		return nil, false
	}
	if model != "" {
		acc.Model = model
	}
	return &acc, true
}

func (h *FakeMediaHost) GetInput(_ context.Context, id string) (MediaInput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.inputs[id]
	if !ok {
		return MediaInput{}, refusedErr("inputInvalid")
	}
	out := e.input
	out.CanDelete = len(e.pins) == 0
	return out, nil
}

func (h *FakeMediaHost) InputContent(_ context.Context, id string) (AttachmentFile, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.inputs[id]
	if !ok || e.path == "" {
		return AttachmentFile{}, refusedErr("inputStorage")
	}
	return AttachmentFile{Path: e.path}, nil
}

func (h *FakeMediaHost) CreateInput(_ context.Context, req MediaInputRequest) (MediaInput, error) {
	if err := ValidateDeclared(req); err != nil {
		return MediaInput{}, err
	}
	id := "in_" + uuid.NewString()[:8]
	in := MediaInput{
		ID:        id,
		Kind:      req.Kind,
		Name:      req.Name,
		Mime:      req.Mime,
		Size:      req.Size,
		Phase:     MediaInputPhaseReserved,
		CanDelete: true,
	}
	h.mu.Lock()
	h.inputs[id] = &fakeInputEntry{input: in, pins: make(map[string]struct{})}
	h.mu.Unlock()
	return in, nil
}

func (h *FakeMediaHost) UploadInput(_ context.Context, id string, data []byte) (MediaInput, error) {
	h.mu.Lock()
	e, ok := h.inputs[id]
	if !ok {
		h.mu.Unlock()
		return MediaInput{}, refusedErr("inputInvalid")
	}
	if !ValidContainerSignature(e.input.Mime, data) {
		h.mu.Unlock()
		return MediaInput{}, refusedErr("inputInvalid")
	}
	p := filepath.Join(h.root, "inputs", id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.mu.Unlock()
		return MediaInput{}, refusedErr("inputStorage")
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		h.mu.Unlock()
		return MediaInput{}, refusedErr("inputStorage")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	e.path = p
	e.input.Phase = MediaInputPhaseReady
	e.input.Size = int64(len(data))
	e.input.Hash = &hash
	out := e.input
	out.CanDelete = len(e.pins) == 0
	h.mu.Unlock()
	return out, nil
}

func (h *FakeMediaHost) AdoptInput(ctx context.Context, attachmentID string) (MediaInput, error) {
	h.mu.Lock()
	att, ok := h.attachments[attachmentID]
	p := h.attachPaths[attachmentID]
	h.mu.Unlock()
	if !ok {
		return MediaInput{}, refusedErr("inputInvalid")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return MediaInput{}, refusedErr("inputStorage")
	}
	in, err := h.CreateInput(ctx, MediaInputRequest{
		Kind: MediaInputKindAudio,
		Name: att.Name,
		Mime: att.ContentType,
		Size: int64(len(data)),
	})
	if err != nil {
		return MediaInput{}, err
	}
	return h.UploadInput(ctx, in.ID, data)
}

func (h *FakeMediaHost) PinInputs(_ context.Context, ids []string, jobID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, id := range ids {
		if e, ok := h.inputs[id]; ok {
			e.pins[jobID] = struct{}{}
		}
	}
	return nil
}

func (h *FakeMediaHost) ReleaseInputPins(_ context.Context, jobID string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.inputs {
		delete(e.pins, jobID)
	}
	return nil
}

func (h *FakeMediaHost) DeleteInput(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if e, ok := h.inputs[id]; ok && len(e.pins) == 0 {
		if e.path != "" {
			_ = os.Remove(e.path)
		}
		delete(h.inputs, id)
	}
	return nil
}

func (h *FakeMediaHost) KeepAttachment(_ context.Context, data []byte, name, contentType string) (Attachment, error) {
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	p := filepath.Join(h.root, "attachments", id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return Attachment{}, NewApiError(BizCodeInternalError, err.Error())
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return Attachment{}, NewApiError(BizCodeInternalError, err.Error())
	}
	att := Attachment{
		ID:          id,
		Name:        name,
		ContentType: contentType,
		Size:        int64(len(data)),
	}
	h.mu.Lock()
	h.attachments[id] = att
	h.attachPaths[id] = p
	h.mu.Unlock()
	return att, nil
}

func (h *FakeMediaHost) RequireAttachment(_ context.Context, id string) (Attachment, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	att, ok := h.attachments[id]
	if !ok {
		return Attachment{}, refusedErr("missing")
	}
	return att, nil
}

func (h *FakeMediaHost) FindMediaJob(_ context.Context, id string) (*MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.jobs[id]
	if !ok {
		return nil, nil
	}
	return &row, nil
}

func (h *FakeMediaHost) ListRecentMediaJobs(_ context.Context, limit int) ([]MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]MediaJobRow, 0, len(h.jobs))
	for _, r := range h.jobs {
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].ID < out[j].ID
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (h *FakeMediaHost) ListMediaJobsByPhases(_ context.Context, phases []string, oldestFirst bool) ([]MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []MediaJobRow
	for _, r := range h.jobs {
		if slices.Contains(phases, r.Phase) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if oldestFirst {
			if out[i].CreatedAt == out[j].CreatedAt {
				return out[i].ID < out[j].ID
			}
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out, nil
}

func (h *FakeMediaHost) countActiveLocked(activePhases []string) int {
	n := 0
	for _, r := range h.jobs {
		if slices.Contains(activePhases, r.Phase) {
			n++
		}
	}
	return n
}

func (h *FakeMediaHost) MutateMediaJob(_ context.Context, id string, activePhases []string, maxAdmitted int, patch MediaJobPatch) (bool, error) {
	h.WriteGate.Lock()
	defer h.WriteGate.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.jobs[id]
	if !ok {
		return false, nil
	}
	updated, needCap, err := patch(row)
	if err != nil {
		return false, err
	}
	if updated == nil {
		return false, nil
	}
	if needCap && h.countActiveLocked(activePhases) >= maxAdmitted {
		return false, refusedErr("busy")
	}
	h.jobs[id] = *updated
	return true, nil
}

func (h *FakeMediaHost) AdmitMediaJob(_ context.Context, id string, activePhases []string, maxAdmitted int, decide MediaJobAdmit) (MediaJobRow, bool, error) {
	h.WriteGate.Lock()
	defer h.WriteGate.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	var existing *MediaJobRow
	if row, ok := h.jobs[id]; ok {
		cp := row
		existing = &cp
	}
	outcome, err := decide(existing)
	if err != nil {
		return MediaJobRow{}, false, err
	}
	if outcome.Existing != nil {
		return *outcome.Existing, false, nil
	}
	if outcome.AdmitRow == nil {
		return MediaJobRow{}, false, NewApiError(BizCodeInternalError, "empty admit outcome")
	}
	if h.countActiveLocked(activePhases) >= maxAdmitted {
		return MediaJobRow{}, false, refusedErr("busy")
	}
	for _, pid := range outcome.PinInputIDs {
		if e, ok := h.inputs[pid]; ok {
			e.pins[id] = struct{}{}
		}
	}
	h.jobs[id] = *outcome.AdmitRow
	return *outcome.AdmitRow, true, nil
}

func (h *FakeMediaHost) FindLibraryItem(_ context.Context, id string) (*LibraryItem, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	item, ok := h.library[id]
	if !ok {
		return nil, nil
	}
	return &item, nil
}

func (h *FakeMediaHost) KeepLibraryItem(_ context.Context, id string, origin LibraryOrigin, at int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	att, ok := h.attachments[id]
	if !ok {
		return refusedErr("missing")
	}
	if _, exists := h.library[id]; !exists {
		h.library[id] = LibraryItem{
			ID:         id,
			Attachment: att,
			Origin:     origin,
			CreatedAt:  at,
		}
	}
	return nil
}

func (h *FakeMediaHost) RecordGeneratedLibraryItem(_ context.Context, attachmentID, jobID string, origin LibraryOrigin, at int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	key := fmt.Sprintf("%s:%s", jobID, attachmentID)
	if h.recordedJobs[key] {
		return nil
	}
	h.recordedJobs[key] = true
	if h.removedLib[attachmentID] {
		return nil
	}
	att, ok := h.attachments[attachmentID]
	if !ok {
		return refusedErr("missing")
	}
	if _, exists := h.library[attachmentID]; !exists {
		h.library[attachmentID] = LibraryItem{
			ID:         attachmentID,
			Attachment: att,
			Origin:     origin,
			CreatedAt:  at,
		}
	}
	return nil
}

func (h *FakeMediaHost) ListLibraryItems(_ context.Context, req LibraryListRequest, limit int) ([]LibraryItem, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []LibraryItem
	for _, item := range h.library {
		if req.Origin != nil && item.Origin.Kind != *req.Origin {
			continue
		}
		out = append(out, item)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (h *FakeMediaHost) RemoveLibraryItem(_ context.Context, id string, _ int64) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.library, id)
	h.removedLib[id] = true
	return nil
}
