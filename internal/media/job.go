package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/pkg/core"
)

const (
	maxAdmittedJobs = 8
	resultMaxBytes  = 512_000_000
	streamMaxBytes  = 128*1024*1024 - 44
	pollInterval    = 3 * time.Second
	maxPolls        = 600
	downloadTimeout = 300 * time.Second
	heldCacheCap    = 256
)

type kindSemaphores struct {
	image                                                              chan struct{}
	speech, speakers, voiceDesign, clone, transcription, understanding chan struct{}
}

func newKindSemaphores() kindSemaphores {
	return kindSemaphores{
		image:         make(chan struct{}, 1),
		speech:        make(chan struct{}, 8),
		speakers:      make(chan struct{}, 8),
		voiceDesign:   make(chan struct{}, 8),
		clone:         make(chan struct{}, 8),
		transcription: make(chan struct{}, 8),
		understanding: make(chan struct{}, 8),
	}
}

func (s *kindSemaphores) forAsk(ask Ask) chan struct{} {
	switch ask.Kind {
	case "image":
		return s.image
	case "speech":
		return s.speech
	case "speakers":
		return s.speakers
	case "voiceDesign":
		return s.voiceDesign
	case "clone":
		return s.clone
	case "transcription":
		return s.transcription
	default:
		return s.understanding
	}
}

type runningJob struct {
	stop *Stop
	sem  chan struct{}
}

type heldStore struct {
	mu    sync.Mutex
	items map[string]heldWork
	order []string
	cap   int
}

func newHeldStore(capacity int) *heldStore {
	return &heldStore{
		items: make(map[string]heldWork),
		cap:   capacity,
	}
}

func (h *heldStore) put(id string, w heldWork) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, exists := h.items[id]; !exists {
		if h.cap > 0 && len(h.order) >= h.cap {
			oldest := h.order[0]
			h.order = h.order[1:]
			delete(h.items, oldest)
		}
		h.order = append(h.order, id)
	}
	h.items[id] = w
}

func (h *heldStore) forget(id string) (heldWork, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	w, ok := h.items[id]
	if ok {
		delete(h.items, id)
	}
	return w, ok
}

// Media is the 11-state media job engine managing image, speech, multi-speaker,
// voice design, voice clone, transcription, and multimodal understanding jobs.
type Media struct {
	host          MediaHost
	moss          Moss
	download      Fetcher
	held          *heldStore
	runsMu        sync.Mutex
	runs          map[string]*runningJob
	semaphores    kindSemaphores
	scheduleMu    sync.Mutex
	cleaningMu    sync.Mutex
	announcements *broadcaster[MediaAnnouncement]
	streamsMu     sync.Mutex
	streams       map[string]*speechStreamSlot
	closed        atomic.Bool
	tasks         *core.TaskGroup
}

// OpenWithHost opens the Media engine owning all 7 media job kinds.
func OpenWithHost(ctx context.Context, host MediaHost) (*Media, error) {
	tasks := core.NewTaskGroup(context.Background())
	m := &Media{
		host:          host,
		moss:          Moss{Fetch: host.HTTP()},
		download:      host.Download(),
		held:          newHeldStore(heldCacheCap),
		runs:          make(map[string]*runningJob),
		semaphores:    newKindSemaphores(),
		announcements: newBroadcaster[MediaAnnouncement](128),
		streams:       make(map[string]*speechStreamSlot),
		tasks:         tasks,
	}
	if err := m.pickUp(ctx); err != nil {
		tasks.Shutdown(time.Second)
		return nil, err
	}
	if _, err := m.recent(ctx); err != nil {
		tasks.Shutdown(time.Second)
		return nil, err
	}
	m.publish()
	m.schedule(ctx)
	m.startSweeper()
	return m, nil
}

func (m *Media) startSweeper() {
	m.tasks.Every("media.approval.expire", time.Minute, func(ctx context.Context) bool {
		m.ExpireApprovals(ctx)
		return true
	})
}

// SubscribeAnnouncements subscribes to orchestrator image ready announcements.
func (m *Media) SubscribeAnnouncements() (<-chan MediaAnnouncement, func()) {
	return m.announcements.subscribe()
}

// Close cancels in-flight work, stops background tasks, and waits for workers to exit.
func (m *Media) Close() {
	if m.closed.Swap(true) {
		return
	}
	m.runsMu.Lock()
	for id, run := range m.runs {
		run.stop.Abort()
		delete(m.runs, id)
	}
	m.runsMu.Unlock()
	m.closeAllSpeechStreams()
	m.tasks.Shutdown(5 * time.Second)
}

func (m *Media) openForWork() *protocol.ApiError {
	if m.closed.Load() {
		return protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media closed")
	}
	return nil
}

func asApiErr(err error) *protocol.ApiError {
	if err == nil {
		return nil
	}
	if apiErr, ok := errors.AsType[*protocol.ApiError](err); ok {
		return apiErr
	}
	return protocol.NewApiError(protocol.BizCodeInternalError, err.Error())
}

func (m *Media) readJob(ctx context.Context, id string) (*Record, *protocol.ApiError) {
	row, err := m.host.FindMediaJob(ctx, id)
	if err != nil {
		return nil, asApiErr(err)
	}
	if row == nil {
		return nil, nil
	}
	r, err := decodeRow(*row)
	if err != nil {
		return nil, asApiErr(err)
	}
	return &r, nil
}

func (m *Media) found(ctx context.Context, id string) (Record, *protocol.ApiError) {
	r, err := m.readJob(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if r == nil {
		return Record{}, missingErr()
	}
	return *r, nil
}

func (m *Media) recent(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListRecentMediaJobs(ctx, 200)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) waitingJobs(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListMediaJobsByPhases(ctx, WaitingPhaseStrings, true)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) activeJobs(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListMediaJobsByPhases(ctx, ActivePhaseStrings, false)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) authorizedJobs(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListMediaJobsByPhases(ctx, []string{"authorized"}, false)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) publish() {
	m.host.MarkDirty(protocol.SliceMaskOps)
}

func (m *Media) change(ctx context.Context, id string, before []Phase, patch func(*Record)) (bool, *protocol.ApiError) {
	return m.changeWithEffects(ctx, id, before, false, patch)
}

func (m *Media) changeWithEffects(ctx context.Context, id string, before []Phase, releasePins bool, patch func(*Record)) (bool, *protocol.ApiError) {
	if m.closed.Load() {
		return false, nil
	}
	at := m.host.Now()
	var emittedAnn *MediaAnnouncement
	changed, err := m.host.MutateMediaJob(ctx, id, ActivePhaseStrings, maxAdmittedJobs, func(row protocol.MediaJobRow) (protocol.MediaJobMutateDecision, error) {
		r, err := decodeRow(row)
		if err != nil {
			return protocol.MediaJobMutateDecision{}, err
		}
		if !slices.Contains(before, r.Phase) {
			return protocol.MediaJobMutateDecision{}, nil
		}
		wasActive := IsActive(r.Phase)
		wasReady := r.Phase == PhaseReady
		patch(&r)
		checkCap := !wasActive && IsActive(r.Phase)
		r.UpdatedAt = at
		updated, err := r.toRow()
		if err != nil {
			return protocol.MediaJobMutateDecision{}, err
		}
		out := protocol.MediaJobMutateDecision{
			Updated:            &updated,
			NeedsCapacityCheck: checkCap,
			ReleaseInputPins:   releasePins || (!wasReady && r.Phase == PhaseCanceled && r.Cleanup != nil && *r.Cleanup == protocol.MediaCleanupDone),
		}
		if !wasReady && r.Phase == PhaseReady {
			out.GeneratedLibrary = r.generatedLibraryEntry()
			if ann, ok := imageAnnouncement(&r); ok {
				emittedAnn = ann
				if rawAnn, merr := json.Marshal(ann); merr == nil {
					out.Outbox = append(out.Outbox, protocol.MediaOutboxMessage{
						Topic:       "media.announcement",
						PayloadJSON: string(rawAnn),
					})
				}
			}
		} else {
			emittedAnn = nil
		}
		return out, nil
	})
	if err != nil {
		return false, asApiErr(err)
	}
	if changed {
		m.publish()
		if emittedAnn != nil {
			m.announcements.send(*emittedAnn)
		}
	}
	return changed, nil
}

func (m *Media) note(ctx context.Context, id string, patch func(*Record)) (bool, *protocol.ApiError) {
	return m.change(ctx, id, AllPhases, patch)
}

func (m *Media) known(ctx context.Context, ask Ask, alike func(*Record) bool) (*Record, *protocol.ApiError) {
	row, err := m.host.FindMediaJob(ctx, ask.id())
	if err != nil {
		return nil, asApiErr(err)
	}
	if row == nil {
		return nil, nil
	}
	if row.Kind != ask.Kind {
		return nil, refusedErr("reusedId")
	}
	old, derr := decodeRow(*row)
	if derr != nil {
		return nil, asApiErr(derr)
	}
	if !old.Ask.equal(ask) || !alike(&old) {
		return nil, refusedErr("reusedId")
	}
	return &old, nil
}

func (m *Media) admit(ctx context.Context, r Record, held *heldWork, wantStream bool) (Record, *protocol.ApiError) {
	if err := m.openForWork(); err != nil {
		return Record{}, err
	}
	m.scheduleMu.Lock()
	at := m.host.Now()
	row, admitted, err := m.host.AdmitMediaJob(ctx, r.id(), ActivePhaseStrings, maxAdmittedJobs, func(existing *protocol.MediaJobRow) (protocol.MediaJobAdmitDecision, error) {
		if existing != nil {
			if existing.Kind != r.Ask.Kind {
				return protocol.MediaJobAdmitDecision{}, refusedErr("reusedId")
			}
			old, derr := decodeRow(*existing)
			if derr != nil {
				return protocol.MediaJobAdmitDecision{}, derr
			}
			authMatch := (old.Authorization == nil && r.Authorization == nil) ||
				(old.Authorization != nil && r.Authorization != nil && old.Authorization.Channel == r.Authorization.Channel)
			if !old.Ask.equal(r.Ask) || old.Source != r.Source || !authMatch {
				return protocol.MediaJobAdmitDecision{}, refusedErr("reusedId")
			}
			return protocol.MediaJobAdmitDecision{Existing: existing}, nil
		}
		if wantStream {
			m.streamsMu.Lock()
			streamCount := len(m.streams)
			m.streamsMu.Unlock()
			if streamCount >= 8 {
				return protocol.MediaJobAdmitDecision{}, refusedErr("speechInvalid")
			}
		}
		var pins []string
		if r.Input != nil {
			pins = append(pins, r.Input.Id)
		}
		for _, in := range r.Inputs {
			pins = append(pins, in.Id)
		}
		r.UpdatedAt = at
		encoded, eerr := r.toRow()
		if eerr != nil {
			return protocol.MediaJobAdmitDecision{}, eerr
		}
		return protocol.MediaJobAdmitDecision{AdmitRow: &encoded, PinInputIDs: pins}, nil
	})
	if err != nil {
		m.scheduleMu.Unlock()
		return Record{}, asApiErr(err)
	}
	rec, derr := decodeRow(row)
	if derr != nil {
		m.scheduleMu.Unlock()
		return Record{}, asApiErr(derr)
	}
	if admitted {
		if wantStream {
			ch := make(chan SpeechStreamEventPayload, 16)
			m.streamsMu.Lock()
			m.streams[rec.id()] = &speechStreamSlot{tx: ch, rx: ch}
			m.streamsMu.Unlock()
		}
		if held != nil {
			m.held.put(rec.id(), *held)
		}
	}
	m.scheduleMu.Unlock()
	if !admitted {
		return rec, nil
	}
	m.publish()
	m.schedule(ctx)
	return rec, nil
}

func (m *Media) bound(scene protocol.ProviderScene) (Account, *protocol.ApiError) {
	acc, ok := m.host.SceneAccount(scene)
	if !ok || acc == nil {
		return Account{}, protocol.NewApiError(protocol.BizCodeProviderRefused, fmt.Sprintf("provider scene %s is unbound", scene))
	}
	return keyedAccount(*acc), nil
}

func (m *Media) onConnection(connection string) (Account, bool) {
	acc, ok := m.host.ConnectionAccount(connection, "")
	if !ok || acc == nil {
		return Account{}, false
	}
	return keyedAccount(*acc), true
}

func (m *Media) accountOf(r *Record) (Account, *protocol.ApiError) {
	acc, ok := m.host.ConnectionAccount(r.Connection, r.Model)
	if !ok || acc == nil {
		return Account{}, refusedErr(r.Ask.words().accountChanged)
	}
	k := keyedAccount(*acc)
	if k.Fingerprint != r.Fingerprint {
		return Account{}, refusedErr(r.Ask.words().accountChanged)
	}
	k.Revision = r.Revision
	return k, nil
}

// Image creates or returns an idempotent image generation job.
func (m *Media) Image(ctx context.Context, req protocol.MediaImageRequest, source protocol.MediaSource) (protocol.MediaImageJob, *protocol.ApiError) {
	if err := m.openForWork(); err != nil {
		return protocol.MediaImageJob{}, err
	}
	if err := ValidateImageRequest(req); err != nil {
		return protocol.MediaImageJob{}, refusedErr("invalid")
	}
	if source.Kind == protocol.MediaSourceKindOrchestrator && (source.Agent == "" || source.Channel == "") {
		return protocol.MediaImageJob{}, refusedErr("invalid")
	}
	cp := req
	ask := Ask{Kind: "image", Image: &cp}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return protocol.MediaImageJob{}, err
	} else if old != nil {
		return old.imageView(), nil
	}
	account, err := m.bound(protocol.ProviderSceneImage)
	if err != nil {
		return protocol.MediaImageJob{}, err
	}
	if !slices.Contains(protocol.ImageModels, account.Model) {
		return protocol.MediaImageJob{}, protocol.NewApiError(protocol.BizCodeProviderRefused, "unsupported image model")
	}
	body, verr := PrepareImage(account.Model, req)
	if verr != nil {
		return protocol.MediaImageJob{}, refusedErr("invalid")
	}
	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	out, aerr := m.admit(ctx, rec, &heldWork{account: account, body: &body}, false)
	if aerr != nil {
		return protocol.MediaImageJob{}, aerr
	}
	return out.imageView(), nil
}

func (m *Media) schedule(ctx context.Context) {
	if m.closed.Load() {
		return
	}
	m.scheduleMu.Lock()
	waiting, err := m.waitingJobs(ctx)
	if err != nil {
		m.scheduleMu.Unlock()
		slog.Warn("failed to load waiting media jobs", "error", err)
		return
	}
	for i := range waiting {
		r := waiting[i]
		if !r.isSchedulable() {
			continue
		}
		id := r.id()
		sem := m.semaphores.forAsk(r.Ask)
		m.runsMu.Lock()
		if _, activeRun := m.runs[id]; activeRun {
			m.runsMu.Unlock()
			continue
		}
		select {
		case sem <- struct{}{}:
		default:
			m.runsMu.Unlock()
			continue
		}
		stop := NewStop(m.tasks.Context())
		run := &runningJob{stop: stop, sem: sem}
		m.runs[id] = run
		m.runsMu.Unlock()

		jobID := id
		rj := run
		m.tasks.Go("media.job.run", func(tctx context.Context) {
			defer func() {
				<-rj.sem
				m.runsMu.Lock()
				if cur, ok := m.runs[jobID]; ok && cur == rj {
					delete(m.runs, jobID)
				}
				m.runsMu.Unlock()
				m.schedule(m.tasks.Context())
			}()
			m.work(tctx, jobID, rj.stop)
		})
	}
	m.scheduleMu.Unlock()
}

func (m *Media) work(ctx context.Context, id string, stop *Stop) {
	r, err := m.found(ctx, id)
	if err != nil {
		return
	}
	switch r.Phase {
	case PhaseQueued:
		m.generate(ctx, r, stop)
	case PhaseDownloading:
		m.downloadAsset(ctx, id, stop)
	case PhaseGenerating:
		if r.RemoteTask != nil {
			m.poll(ctx, id, stop)
		}
	}
	m.settle(ctx, id)
}

func (m *Media) settle(ctx context.Context, id string) {
	if m.closed.Load() {
		return
	}
	if r, err := m.found(ctx, id); err == nil && r.Ask.isAudio() {
		m.tidyAudio(ctx, id)
	}
}

func (m *Media) generate(ctx context.Context, r Record, stop *Stop) {
	id := r.id()
	held, hasHeld := m.held.forget(id)
	first := r.initialWorkPhase()
	moved, err := m.change(ctx, id, []Phase{PhaseQueued}, func(rec *Record) {
		rec.Phase = first
	})
	if err != nil || !moved {
		return
	}
	if !hasHeld {
		m.failed(ctx, id, OutcomeUnknown)
		return
	}
	switch r.Ask.Kind {
	case "understanding":
		m.understand(ctx, &r, r.Ask.Understanding, held.account, stop)
	case "speakers", "voiceDesign", "clone", "transcription":
		m.generateAudio(ctx, &r, held.account, stop)
	case "image":
		if held.body == nil {
			m.failed(ctx, id, OutcomeUnknown)
			return
		}
		m.generateImage(ctx, id, r.Ask.Image.Width, r.Ask.Image.Height, held.account, *held.body, stop)
	case "speech":
		if held.body == nil {
			m.failed(ctx, id, OutcomeUnknown)
			return
		}
		req := r.Ask.Speech
		if req.Streaming != nil && *req.Streaming {
			m.receiveSpeech(ctx, id, held.account, *held.body, stop)
		} else if req.Asynchronous != nil && *req.Asynchronous {
			taskID, verr := m.moss.forAccount(held.account).SpeechTask(ctx, held.account.Key, *held.body, stop)
			if verr != nil {
				if !stop.Aborted() {
					m.failed(ctx, id, verr.Outcome)
				}
				return
			}
			_, _ = m.change(ctx, id, []Phase{PhaseGenerating, PhaseCanceled, PhaseUnknown}, func(rec *Record) {
				rec.RemoteTask = &taskID
			})
			m.poll(ctx, id, stop)
		} else {
			g, verr := m.moss.forAccount(held.account).SpeechGenerate(ctx, held.account.Key, *held.body, stop)
			if verr != nil {
				if !stop.Aborted() {
					m.failed(ctx, id, verr.Outcome)
				}
				return
			}
			if !stop.Aborted() && m.recordGenerated(ctx, id, g) {
				m.downloadAsset(ctx, id, stop)
			}
		}
	default:
		m.failed(ctx, id, OutcomeUnknown)
	}
}

func (m *Media) generateImage(ctx context.Context, id string, width, height int64, account Account, body MossBody, stop *Stop) {
	rawURL, usage, verr := m.moss.forAccount(account).Image(ctx, account.Key, body, width, height, stop)
	if stop.Aborted() {
		return
	}
	if verr != nil {
		m.failed(ctx, id, verr.Outcome)
		return
	}
	moved, err := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		rec.URL = &rawURL
		u := usage
		rec.Usage = &RecordUsage{Image: &u}
		rec.Phase = PhaseDownloading
	})
	if err == nil && moved {
		m.downloadAsset(ctx, id, stop)
	}
}
