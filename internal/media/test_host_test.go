package media

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"
	"sync/atomic"

	"uuid"

	"vibevalley.dev/vibevalley/internal/protocol"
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
	input protocol.MediaInput
	path  string
	pins  map[string]struct{}
}

// FakeMediaHost is an in-memory + tempdir implementation of MediaHost for deterministic offline tests.
type FakeMediaHost struct {
	root        string
	clock       *ManualClock
	httpFetcher Fetcher
	dlFetcher   Fetcher
	WriteGate   sync.Mutex // Exposed for concurrency/non-blocking drop regression tests.

	mu           sync.Mutex
	scenes       map[protocol.ProviderScene]protocol.SceneAccount
	connections  map[string]protocol.SceneAccount
	inputs       map[string]*fakeInputEntry
	attachments  map[string]protocol.Attachment
	attachPaths  map[string]string
	jobs         map[string]protocol.MediaJobRow
	library      map[string]protocol.LibraryItem
	removedLib   map[string]bool
	recordedJobs map[string]bool
	outbox       []OutboxEntry
	dirtyMasks   []protocol.SliceMask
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
		scenes:       make(map[protocol.ProviderScene]protocol.SceneAccount),
		connections:  make(map[string]protocol.SceneAccount),
		inputs:       make(map[string]*fakeInputEntry),
		attachments:  make(map[string]protocol.Attachment),
		attachPaths:  make(map[string]string),
		jobs:         make(map[string]protocol.MediaJobRow),
		library:      make(map[string]protocol.LibraryItem),
		removedLib:   make(map[string]bool),
		recordedJobs: make(map[string]bool),
	}
}

// BindScene binds a provider scene and its underlying connection in FakeMediaHost.
func (h *FakeMediaHost) BindScene(scene protocol.ProviderScene, connection string, revision int64, model, key string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	acc := protocol.SceneAccount{Connection: connection, Revision: revision, Model: model, Key: protocol.NewSecret(key)}
	h.scenes[scene] = acc
	h.connections[connection] = acc
}

// AttachmentPath returns the local file path of a stored CAS attachment.
func (h *FakeMediaHost) AttachmentPath(id string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.attachPaths[id]
}

// OutboxEntries returns a snapshot of transactional outbox entries enqueued via FakeMediaHost.
func (h *FakeMediaHost) OutboxEntries() []OutboxEntry {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.outbox)
}

// FindLibraryItem returns a recorded library item if present and not removed.
func (h *FakeMediaHost) FindLibraryItem(id string) (*protocol.LibraryItem, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.removedLib[id] {
		return nil, false
	}
	it, ok := h.library[id]
	if !ok {
		return nil, false
	}
	return &it, true
}

func (h *FakeMediaHost) Now() int64        { return h.clock.Now() }
func (h *FakeMediaHost) HTTP() Fetcher     { return h.httpFetcher }
func (h *FakeMediaHost) Download() Fetcher { return h.dlFetcher }

func (h *FakeMediaHost) MarkDirty(mask protocol.SliceMask) {
	h.mu.Lock()
	h.dirtyMasks = append(h.dirtyMasks, mask)
	h.mu.Unlock()
}

func (h *FakeMediaHost) SceneAccount(scene protocol.ProviderScene) (*protocol.SceneAccount, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	acc, ok := h.scenes[scene]
	if !ok {
		return nil, false
	}
	return &acc, true
}

func (h *FakeMediaHost) ConnectionAccount(connection, model string) (*protocol.SceneAccount, bool) {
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

func (h *FakeMediaHost) GetInput(_ context.Context, id string) (protocol.MediaInput, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e, ok := h.inputs[id]
	if !ok {
		return protocol.MediaInput{}, refusedErr("inputInvalid")
	}
	out := e.input
	out.CanDelete = len(e.pins) == 0
	return out, nil
}

func (h *FakeMediaHost) OpenInput(_ context.Context, id string) (io.ReadSeekCloser, error) {
	h.mu.Lock()
	e, ok := h.inputs[id]
	var p string
	if ok {
		p = e.path
	}
	h.mu.Unlock()
	if !ok || p == "" {
		return nil, refusedErr("inputStorage")
	}
	return os.Open(p)
}

func (h *FakeMediaHost) CreateInput(_ context.Context, req protocol.MediaInputRequest) (protocol.MediaInput, error) {
	if err := ValidateDeclared(req); err != nil {
		return protocol.MediaInput{}, err
	}
	id := "in_" + uuid.New().String()[:8]
	now := h.Now()
	in := protocol.MediaInput{
		Id:        id,
		Kind:      req.Kind,
		Name:      req.Name,
		Mime:      req.Mime,
		Size:      req.Size,
		Phase:     protocol.MediaInputPhaseReserved,
		CreatedAt: now,
		ExpiresAt: now + 86_400_000,
		CanDelete: true,
	}
	h.mu.Lock()
	h.inputs[id] = &fakeInputEntry{input: in, pins: make(map[string]struct{})}
	h.mu.Unlock()
	return in, nil
}

func (h *FakeMediaHost) UploadInput(_ context.Context, id string, data []byte) (protocol.MediaInput, error) {
	h.mu.Lock()
	e, ok := h.inputs[id]
	if !ok {
		h.mu.Unlock()
		return protocol.MediaInput{}, refusedErr("inputInvalid")
	}
	if !ValidContainerSignature(e.input.Mime, data) {
		h.mu.Unlock()
		return protocol.MediaInput{}, refusedErr("inputInvalid")
	}
	p := filepath.Join(h.root, "inputs", id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		h.mu.Unlock()
		return protocol.MediaInput{}, refusedErr("inputStorage")
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		h.mu.Unlock()
		return protocol.MediaInput{}, refusedErr("inputStorage")
	}
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	e.path = p
	e.input.Phase = protocol.MediaInputPhaseReady
	e.input.Size = int64(len(data))
	e.input.Hash = &hash
	out := e.input
	out.CanDelete = len(e.pins) == 0
	h.mu.Unlock()
	return out, nil
}

func (h *FakeMediaHost) StageInput(ctx context.Context, jobID string, kind protocol.MediaInputKind, name, mime string, data []byte) (protocol.MediaInputReference, error) {
	in, err := h.CreateInput(ctx, protocol.MediaInputRequest{
		Kind: kind,
		Name: name,
		Mime: mime,
		Size: int64(len(data)),
	})
	if err != nil {
		return protocol.MediaInputReference{}, err
	}
	in, err = h.UploadInput(ctx, in.Id, data)
	if err != nil {
		return protocol.MediaInputReference{}, err
	}
	h.mu.Lock()
	if e, ok := h.inputs[in.Id]; ok {
		e.pins[jobID] = struct{}{}
	}
	h.mu.Unlock()
	hash := ""
	if in.Hash != nil {
		hash = *in.Hash
	}
	return protocol.MediaInputReference{
		Id:   in.Id,
		Kind: in.Kind,
		Name: in.Name,
		Mime: in.Mime,
		Size: in.Size,
		Hash: hash,
	}, nil
}

func (h *FakeMediaHost) AdoptPreviewInput(ctx context.Context, jobID, attachmentID string) (string, error) {
	h.mu.Lock()
	att, ok := h.attachments[attachmentID]
	p := h.attachPaths[attachmentID]
	h.mu.Unlock()
	if !ok {
		return "", refusedErr("inputInvalid")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", refusedErr("inputStorage")
	}
	ref, err := h.StageInput(ctx, jobID, protocol.MediaInputKindAudio, att.Name, att.Type, data)
	if err != nil {
		return "", err
	}
	return ref.Id, nil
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

func (h *FakeMediaHost) KeepAttachment(_ context.Context, data []byte, name, contentType string) (protocol.Attachment, error) {
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	p := filepath.Join(h.root, "attachments", id)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		return protocol.Attachment{}, protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
	}
	att := protocol.Attachment{
		Id:   id,
		Name: name,
		Type: contentType,
		Size: int64(len(data)),
	}
	h.mu.Lock()
	h.attachments[id] = att
	h.attachPaths[id] = p
	h.mu.Unlock()
	return att, nil
}

func (h *FakeMediaHost) FindMediaJob(_ context.Context, id string) (*protocol.MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	row, ok := h.jobs[id]
	if !ok {
		return nil, nil
	}
	return &row, nil
}

func (h *FakeMediaHost) PutRawJobRow(row protocol.MediaJobRow) {
	h.mu.Lock()
	h.jobs[row.Id] = row
	h.mu.Unlock()
}

func (h *FakeMediaHost) ListRecentMediaJobs(_ context.Context, kinds []string, limit int) ([]protocol.MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]protocol.MediaJobRow, 0, len(h.jobs))
	for _, r := range h.jobs {
		if len(kinds) > 0 && !slices.Contains(kinds, r.Kind) {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt == out[j].CreatedAt {
			return out[i].Id < out[j].Id
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (h *FakeMediaHost) ListMediaJobsByPhases(_ context.Context, kinds []string, phases []string, oldestFirst bool) ([]protocol.MediaJobRow, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out []protocol.MediaJobRow
	for _, r := range h.jobs {
		if len(kinds) > 0 && !slices.Contains(kinds, r.Kind) {
			continue
		}
		if slices.Contains(phases, r.Phase) {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if oldestFirst {
			if out[i].CreatedAt == out[j].CreatedAt {
				return out[i].Id < out[j].Id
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
	dec, err := patch(row)
	if err != nil || dec.Updated == nil {
		return false, err
	}
	if dec.NeedsCapacityCheck && h.countActiveLocked(activePhases) >= maxAdmitted {
		return false, refusedErr("busy")
	}
	h.jobs[id] = *dec.Updated
	if dec.ReleaseInputPins {
		for _, e := range h.inputs {
			delete(e.pins, id)
		}
	}
	if dec.GeneratedLibrary != nil {
		key := fmt.Sprintf("%s:%s", id, dec.GeneratedLibrary.AttachmentID)
		if !h.recordedJobs[key] && !h.removedLib[dec.GeneratedLibrary.AttachmentID] {
			if att, hasAtt := h.attachments[dec.GeneratedLibrary.AttachmentID]; hasAtt {
				h.recordedJobs[key] = true
				h.library[att.Id] = protocol.LibraryItem{
					Attachment: att,
					Origin:     dec.GeneratedLibrary.Origin,
					AddedAt:    dec.Updated.UpdatedAt,
					LastAt:     dec.Updated.UpdatedAt,
				}
			}
		}
	}
	h.outbox = append(h.outbox, dec.Outbox...)
	return true, nil
}

func (h *FakeMediaHost) AdmitMediaJob(_ context.Context, id string, activePhases []string, maxAdmitted int, decide MediaJobAdmit) (protocol.MediaJobRow, bool, error) {
	h.WriteGate.Lock()
	defer h.WriteGate.Unlock()
	h.mu.Lock()
	defer h.mu.Unlock()
	var existing *protocol.MediaJobRow
	if row, ok := h.jobs[id]; ok {
		cp := row
		existing = &cp
	}
	outcome, err := decide(existing)
	if err != nil {
		return protocol.MediaJobRow{}, false, err
	}
	if outcome.Existing != nil {
		return *outcome.Existing, false, nil
	}
	if outcome.AdmitRow == nil {
		return protocol.MediaJobRow{}, false, protocol.NewApiError(protocol.BizCodeInternalError, "empty admit outcome")
	}
	if h.countActiveLocked(activePhases) >= maxAdmitted {
		return protocol.MediaJobRow{}, false, refusedErr("busy")
	}
	for _, pid := range outcome.PinInputIDs {
		if e, ok := h.inputs[pid]; ok {
			e.pins[id] = struct{}{}
		}
	}
	h.jobs[id] = *outcome.AdmitRow
	h.outbox = append(h.outbox, outcome.Outbox...)
	return *outcome.AdmitRow, true, nil
}

// Ensure bytes is referenced if needed in helper extensions.
var _ = bytes.NewReader
