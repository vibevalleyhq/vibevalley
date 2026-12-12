package media

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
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

type speechStreamSlot struct {
	tx chan SpeechStreamEventPayload
	rx <-chan SpeechStreamEventPayload
}

type kindSemaphores struct {
	image         chan struct{}
	speech        chan struct{}
	speakers      chan struct{}
	voiceDesign   chan struct{}
	clone         chan struct{}
	transcription chan struct{}
	understanding chan struct{}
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
	kinds         []string
	moss          Moss
	download      Fetcher
	held          *heldStore
	runsMu        sync.Mutex
	runs          map[string]*runningJob
	semaphores    kindSemaphores
	scheduleMu    sync.Mutex
	cleaningMu    sync.Mutex
	jobUpdates    *broadcaster[[]protocol.MediaJob]
	announcements *broadcaster[MediaAnnouncement]
	streamsMu     sync.Mutex
	streams       map[string]*speechStreamSlot
	closed        atomic.Bool
	tasks         *core.TaskGroup
}

// OpenWithHost opens the Media engine owning all 7 media job kinds.
func OpenWithHost(ctx context.Context, host MediaHost) (*Media, error) {
	return OpenWithHostAndKinds(ctx, host, AllHandledKinds)
}

// OpenWithHostAndKinds opens the Media engine restricted to the specified job kinds,
// isolating startup recovery (pickUp), scheduling, listings, and approval expiry from
// any other kind rows in media_job.
func OpenWithHostAndKinds(ctx context.Context, host MediaHost, kinds []string) (*Media, error) {
	ownedKinds := slices.Clone(kinds)
	if len(ownedKinds) == 0 {
		ownedKinds = slices.Clone(AllHandledKinds)
	}
	tasks := core.NewTaskGroup(context.Background())
	m := &Media{
		host:          host,
		kinds:         ownedKinds,
		moss:          Moss{Fetch: host.HTTP()},
		download:      host.Download(),
		held:          newHeldStore(heldCacheCap),
		runs:          make(map[string]*runningJob),
		semaphores:    newKindSemaphores(),
		jobUpdates:    newBroadcaster[[]protocol.MediaJob](64),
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
	m.publish(ctx)
	m.schedule(ctx)
	if m.handlesKind("understanding") {
		m.startSweeper()
	}
	return m, nil
}

func (m *Media) handlesKind(kind string) bool {
	return slices.Contains(m.kinds, kind)
}

func (m *Media) startSweeper() {
	m.tasks.Every("media.approval.expire", time.Minute, func(ctx context.Context) bool {
		m.ExpireApprovals(ctx)
		return true
	})
}

// SubscribeJobUpdates subscribes to projected MediaJob list snapshots.
func (m *Media) SubscribeJobUpdates() (<-chan []protocol.MediaJob, func()) {
	return m.jobUpdates.subscribe()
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
	m.tasks.Shutdown(5 * time.Second)
}

func (m *Media) openForWork() *protocol.ApiError {
	if m.closed.Load() {
		return protocol.NewApiError(protocol.BizCodeServiceUnavailable, "media closed")
	}
	return nil
}

func (m *Media) openForKind(kind string) *protocol.ApiError {
	if err := m.openForWork(); err != nil {
		return err
	}
	if !m.handlesKind(kind) {
		return protocol.NewApiError(protocol.BizCodeServiceUnavailable, fmt.Sprintf("media kind %s is not handled by this engine", kind))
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
	if row == nil || !m.handlesKind(row.Kind) {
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
	rows, err := m.host.ListRecentMediaJobs(ctx, m.kinds, 200)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) waitingJobs(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListMediaJobsByPhases(ctx, m.kinds, WaitingPhaseStrings, true)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) activeJobs(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListMediaJobsByPhases(ctx, m.kinds, ActivePhaseStrings, false)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) authorizedJobs(ctx context.Context) ([]Record, error) {
	if !m.handlesKind("understanding") {
		return nil, nil
	}
	rows, err := m.host.ListMediaJobsByPhases(ctx, []string{"understanding"}, []string{"authorized"}, false)
	if err != nil {
		return nil, err
	}
	return decodeRows(rows)
}

func (m *Media) publish(ctx context.Context) {
	recs, err := m.recent(ctx)
	if err != nil {
		slog.Warn("failed to publish media jobs", "error", err)
		return
	}
	views := make([]protocol.MediaJob, 0, len(recs))
	for i := range recs {
		views = append(views, recs[i].View())
	}
	m.jobUpdates.send(views)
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
	changed, err := m.host.MutateMediaJob(ctx, id, ActivePhaseStrings, maxAdmittedJobs, func(row protocol.MediaJobRow) (MutateOutcome, error) {
		if !m.handlesKind(row.Kind) {
			return MutateOutcome{}, nil
		}
		r, err := decodeRow(row)
		if err != nil {
			return MutateOutcome{}, err
		}
		if !slices.Contains(before, r.Phase) {
			return MutateOutcome{}, nil
		}
		wasActive := IsActive(r.Phase)
		wasReady := r.Phase == PhaseReady
		patch(&r)
		checkCap := !wasActive && IsActive(r.Phase)
		r.UpdatedAt = at
		updated, err := r.toRow()
		if err != nil {
			return MutateOutcome{}, err
		}
		out := MutateOutcome{
			Updated:            &updated,
			NeedsCapacityCheck: checkCap,
			ReleaseInputPins:   releasePins,
		}
		if !wasReady && r.Phase == PhaseReady {
			out.GeneratedLibrary = r.generatedLibraryEntry()
			if ann, ok := imageAnnouncement(&r); ok {
				emittedAnn = ann
				if rawAnn, merr := json.Marshal(ann); merr == nil {
					out.Outbox = append(out.Outbox, OutboxEntry{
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
		m.publish(ctx)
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
	// Check whether any row exists for ask.id() across all kinds so reusing an ID from another kind fails with reusedId.
	row, err := m.host.FindMediaJob(ctx, ask.id())
	if err != nil {
		return nil, asApiErr(err)
	}
	if row == nil {
		return nil, nil
	}
	if row.Kind != ask.Kind || !m.handlesKind(row.Kind) {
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
	if err := m.openForKind(r.Ask.Kind); err != nil {
		return Record{}, err
	}
	m.scheduleMu.Lock()
	at := m.host.Now()
	row, admitted, err := m.host.AdmitMediaJob(ctx, r.id(), ActivePhaseStrings, maxAdmittedJobs, func(existing *protocol.MediaJobRow) (AdmitOutcome, error) {
		if existing != nil {
			if existing.Kind != r.Ask.Kind || !m.handlesKind(existing.Kind) {
				return AdmitOutcome{}, refusedErr("reusedId")
			}
			old, derr := decodeRow(*existing)
			if derr != nil {
				return AdmitOutcome{}, derr
			}
			authMatch := (old.Authorization == nil && r.Authorization == nil) ||
				(old.Authorization != nil && r.Authorization != nil && old.Authorization.Channel == r.Authorization.Channel)
			if !old.Ask.equal(r.Ask) || old.Source != r.Source || !authMatch {
				return AdmitOutcome{}, refusedErr("reusedId")
			}
			return AdmitOutcome{Existing: existing}, nil
		}
		if wantStream {
			m.streamsMu.Lock()
			streamCount := len(m.streams)
			m.streamsMu.Unlock()
			if streamCount >= 8 {
				return AdmitOutcome{}, refusedErr("speechInvalid")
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
			return AdmitOutcome{}, eerr
		}
		return AdmitOutcome{AdmitRow: &encoded, PinInputIDs: pins}, nil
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
	m.publish(ctx)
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
	if err := m.openForKind("image"); err != nil {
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
		if !m.handlesKind(r.Ask.Kind) || !r.isSchedulable() {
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
			taskID, verr := m.moss.SpeechTask(ctx, held.account.Key, *held.body, stop)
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
			g, verr := m.moss.SpeechGenerate(ctx, held.account.Key, *held.body, stop)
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
	rawURL, usage, verr := m.moss.Image(ctx, account.Key, body, width, height, stop)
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

func (m *Media) failed(ctx context.Context, id string, outcome Outcome) {
	r, err := m.found(ctx, id)
	if err != nil {
		return
	}
	words := r.Ask.words()
	phase := PhaseUnknown
	key := words.unknown
	if outcome == OutcomeRejected || outcome == OutcomeNotSubmitted {
		phase = PhaseFailed
		key = words.rejected
	}
	_, _ = m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		rec.Phase = phase
		rec.Problem = mediaMessage(key)
	})
}

func (m *Media) follow(ctx context.Context, id, key, path string, body MossBody, stop *Stop) {
	taskID, verr := m.moss.Submit(ctx, key, path, body, stop)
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
}

func (m *Media) recordGenerated(ctx context.Context, id string, g Generated) bool {
	moved, err := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		u := g.URL
		rec.URL = &u
		if parsed, ok := protocol.ParseMediaAudioFormat(g.Format); ok {
			rec.ResultFormat = &parsed
		}
		ct := g.ContentType
		rec.ContentType = &ct
		if g.Usage != nil {
			rec.Usage = &RecordUsage{Audio: g.Usage}
		}
		rec.Phase = PhaseDownloading
		rec.Problem = ""
	})
	return err == nil && moved
}

func (m *Media) poll(ctx context.Context, id string, stop *Stop) {
	for range maxPolls {
		if stop.Aborted() {
			return
		}
		r, err := m.found(ctx, id)
		if err != nil || r.RemoteTask == nil || r.Phase != PhaseGenerating {
			return
		}
		account, aerr := m.accountOf(&r)
		if aerr != nil {
			break
		}
		task, verr := m.moss.Task(ctx, account.Key, *r.RemoteTask, stop)
		if verr != nil {
			if !verr.Retryable() {
				break
			}
		} else {
			wantKind, hasKind := r.Ask.taskKind()
			switch task.State {
			case TaskStateWaiting:
			case TaskStateFailed:
				m.failed(ctx, id, OutcomeRejected)
				return
			case TaskStateAudio:
				if hasKind && task.Kind == wantKind && task.Audio != nil {
					if m.recordGenerated(ctx, id, *task.Audio) {
						m.downloadAsset(ctx, id, stop)
					}
					return
				}
				m.failed(ctx, id, OutcomeUnknown)
				return
			case TaskStateTranscription:
				if hasKind && wantKind == TaskKindTranscription {
					_, _ = m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
						res := protocol.NewMediaAudioResultTranscription(task.Text, task.Segments)
						rec.Made = &res
						if task.Usage != nil {
							rec.Usage = &RecordUsage{Audio: task.Usage}
						}
						rec.Phase = PhaseReady
						rec.Problem = ""
					})
					return
				}
				m.failed(ctx, id, OutcomeUnknown)
				return
			default:
				m.failed(ctx, id, OutcomeUnknown)
				return
			}
		}
		if stop.WaitTimeout(pollInterval) {
			return
		}
	}
	_, _ = m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		rec.Phase = PhaseUnknown
		rec.Problem = mediaMessage(rec.Ask.words().paused)
	})
}

func (m *Media) downloadAsset(ctx context.Context, id string, stop *Stop) {
	r, err := m.found(ctx, id)
	if err != nil || r.URL == nil || r.Phase != PhaseDownloading {
		return
	}
	var (
		attachment *protocol.Attachment
		inputRef   *protocol.MediaInputReference
		metadata   *protocol.MediaAudioMetadata
		failedKey  string
		fetchErr   error
	)
	if r.Ask.Kind == "image" {
		failedKey = "downloadFailed"
		attachment, fetchErr = m.fetchImage(ctx, *r.URL, r.Ask.Image.Width, r.Ask.Image.Height, id, stop)
	} else if asked, ok := r.Ask.audioFormat(); ok {
		failedKey = "speechDownloadFailed"
		fmtUse := asked
		if r.ResultFormat != nil {
			fmtUse = *r.ResultFormat
		}
		attachment, inputRef, metadata, fetchErr = m.fetchAudio(ctx, *r.URL, fmtUse, id, stop)
	} else {
		return
	}
	cleanupLateStaged := func(ref *protocol.MediaInputReference, prev *string) {
		if ref != nil || prev != nil {
			_ = m.host.ReleaseInputPins(ctx, id)
		}
		if ref != nil {
			_ = m.host.DeleteInput(ctx, ref.Id)
		}
		if prev != nil {
			_ = m.host.DeleteInput(ctx, *prev)
		}
	}
	if stop.Aborted() {
		cleanupLateStaged(inputRef, nil)
		return
	}
	var previewID *string
	if r.Ask.Kind == "voiceDesign" && fetchErr == nil && attachment != nil && metadata != nil {
		previewID = m.adoptPreview(ctx, &r, attachment, metadata)
	}
	if fetchErr == nil {
		moved, cerr := m.change(ctx, id, []Phase{PhaseDownloading}, func(rec *Record) {
			if metadata != nil {
				rec.Metadata = metadata
			}
			rec.Attachment = attachment
			rec.ResultInput = inputRef
			rec.PreviewInput = previewID
			rec.URL = nil
			rec.Phase = PhaseReady
			rec.Problem = ""
		})
		if cerr != nil {
			slog.Warn("failed to update media download state", "job_id", id, "error", cerr)
		}
		if !moved {
			// Job was canceled before PhaseReady committed: discard late staged inputs.
			cleanupLateStaged(inputRef, previewID)
		}
	} else {
		slog.Warn("media download failed", "job_id", id, "error", fetchErr)
		if _, cerr := m.change(ctx, id, []Phase{PhaseDownloading}, func(rec *Record) {
			rec.Phase = PhaseDownloadFailed
			rec.Problem = mediaMessage(failedKey)
		}); cerr != nil {
			slog.Warn("failed to update media download failure state", "job_id", id, "error", cerr)
		}
	}
}

func isPermanentSSRFError(err error) bool {
	return errors.Is(err, ErrNotPublicHTTPS) ||
		errors.Is(err, ErrRedirectDisallowed) ||
		errors.Is(err, ErrDisallowedIP)
}

func (m *Media) fetchPublicBytes(
	ctx context.Context,
	rawURL string,
	allowedMimes []string,
	timeout time.Duration,
	maxBytes int,
	requireExactSize bool,
	stop *Stop,
) ([]byte, string, error) {
	if _, err := ValidatePublicHTTPSURL(rawURL); err != nil {
		return nil, "", err
	}
	if m.download == nil {
		return nil, "", errors.New("download fetcher unavailable")
	}
	// Retry transient transport/5xx download errors at most 1 time (never re-sending billing POST).
	data, kind, retryable, err := m.fetchPublicBytesOnce(ctx, rawURL, allowedMimes, timeout, maxBytes, requireExactSize, stop)
	if err != nil && retryable && (stop == nil || !stop.Aborted()) {
		data, kind, _, err = m.fetchPublicBytesOnce(ctx, rawURL, allowedMimes, timeout, maxBytes, requireExactSize, stop)
	}
	return data, kind, err
}

func (m *Media) fetchPublicBytesOnce(
	ctx context.Context,
	rawURL string,
	allowedMimes []string,
	timeout time.Duration,
	maxBytes int,
	requireExactSize bool,
	stop *Stop,
) ([]byte, string, bool, error) {
	reqCtx := ctx
	if stop != nil {
		reqCtx = stop.Context()
	}
	resp, err := m.download.Fetch(reqCtx, HTTPRequest{
		Method:  "GET",
		URL:     rawURL,
		Headers: [][2]string{{"accept", joinStrings(allowedMimes, ", ")}},
		Timeout: timeout,
	})
	if err != nil {
		return nil, "", !isPermanentSSRFError(err), err
	}
	defer func() { _ = resp.Body.Close() }()
	kind := resp.MediaType()
	if resp.Status != 200 || !slices.Contains(allowedMimes, kind) {
		retryable := resp.Status == 429 || resp.Status >= 500
		return nil, "", retryable, fmt.Errorf("unexpected response %d %s", resp.Status, kind)
	}
	var declared int
	hasDeclared := false
	if requireExactSize {
		if cl := resp.Header("content-length"); cl != "" {
			if n, perr := strconv.Atoi(cl); perr == nil {
				if n <= 0 || n > maxBytes {
					return nil, "", false, errors.New("invalid declared content-length")
				}
				declared = n
				hasDeclared = true
			}
		}
	}
	data, verr := ReadMax(resp.Body, maxBytes, stop)
	if verr != nil {
		return nil, "", verr.Reason == ReasonNetwork || verr.Reason == ReasonTimeout, verr
	}
	if requireExactSize && (len(data) == 0 || (hasDeclared && len(data) != declared)) {
		return nil, "", true, errors.New("downloaded size mismatch")
	}
	return data, kind, false, nil
}

func (m *Media) fetchImage(ctx context.Context, rawURL string, width, height int64, id string, stop *Stop) (*protocol.Attachment, error) {
	data, _, err := m.fetchPublicBytes(ctx, rawURL, []string{"image/png"}, 60*time.Second, protocol.AttachmentMax, false, stop)
	if err != nil {
		return nil, err
	}
	if stop != nil && stop.Aborted() {
		return nil, context.Canceled
	}
	if !ValidPNG(data, width, height) {
		return nil, errors.New("invalid PNG payload")
	}
	att, err := m.host.KeepAttachment(ctx, data, fmt.Sprintf("moss-%s.png", id), "image/png")
	if err != nil {
		return nil, err
	}
	return &att, nil
}

func (m *Media) fetchAudio(ctx context.Context, rawURL string, format protocol.MediaAudioFormat, id string, stop *Stop) (*protocol.Attachment, *protocol.MediaInputReference, *protocol.MediaAudioMetadata, error) {
	types := AudioMimes(string(format))
	data, kind, err := m.fetchPublicBytes(ctx, rawURL, types, downloadTimeout, resultMaxBytes, true, stop)
	if err != nil {
		return nil, nil, nil, err
	}
	if stop != nil && stop.Aborted() {
		return nil, nil, nil, context.Canceled
	}
	facts, err := ProbeAudioFacts(data, kind)
	if err != nil {
		return nil, nil, nil, err
	}
	sr := protocol.JsNumber(facts.SampleRate)
	dur := protocol.JsNumber(facts.Seconds)
	ch := int64(facts.Channels)
	var bits *int64
	if facts.Bits != nil {
		b := int64(*facts.Bits)
		bits = &b
	}
	meta := &protocol.MediaAudioMetadata{
		Source:     protocol.MediaAudioMetadataSourceFile,
		SampleRate: &sr,
		Duration:   &dur,
		Channels:   &ch,
		BitDepth:   bits,
	}
	att, ref, err := m.keepBytes(ctx, id, data, fmt.Sprintf("moss-%s.%s", id, format), kind)
	if err != nil {
		return nil, nil, nil, err
	}
	return att, ref, meta, nil
}

func (m *Media) adoptPreview(ctx context.Context, r *Record, att *protocol.Attachment, meta *protocol.MediaAudioMetadata) *string {
	if meta.Duration == nil || meta.Duration.Get() > 30.0 || att.Size > 10_000_000 || r.ResultFormat == nil {
		return nil
	}
	switch *r.ResultFormat {
	case protocol.MediaAudioFormatWav, protocol.MediaAudioFormatMp3, protocol.MediaAudioFormatFlac:
	default:
		return nil
	}
	inID, err := m.host.AdoptPreviewInput(ctx, r.id(), att.Id)
	if err != nil || inID == "" {
		return nil
	}
	return &inID
}

func (m *Media) keepBytes(ctx context.Context, id string, data []byte, name, kind string) (*protocol.Attachment, *protocol.MediaInputReference, error) {
	if len(data) <= protocol.AttachmentMax {
		att, err := m.host.KeepAttachment(ctx, data, name, kind)
		if err != nil {
			return nil, nil, err
		}
		return &att, nil, nil
	}
	ref, err := m.host.StageInput(ctx, id, protocol.MediaInputKindAudio, name, kind, data)
	if err != nil {
		return nil, nil, err
	}
	return nil, &ref, nil
}

// pickUp performs startup restart recovery across m.kinds:
//   - marks in-flight uploading remote files as unknown
//   - keeps downloading jobs & non-streamed generating jobs with remote_task schedulable
//   - cancels unsent queued/authorized jobs (releasing input pins atomically)
//   - marks in-flight generating/uploading jobs without remote_task as unknown (never re-POSTing billing call)
func (m *Media) pickUp(ctx context.Context) error {
	active, err := m.activeJobs(ctx)
	if err != nil {
		return err
	}
	for _, r := range active {
		id := r.id()
		if _, err := m.note(ctx, id, func(rec *Record) {
			for i := range rec.Remote {
				if rec.Remote[i].State == RemoteStateUploading {
					rec.Remote[i].State = RemoteStateUnknown
				}
			}
		}); err != nil {
			return err
		}
		if r.Phase == PhaseDownloading {
			continue
		}
		if r.Phase == PhaseGenerating && r.RemoteTask != nil && !r.Ask.streamed() {
			continue
		}
		unsent := r.Phase == PhaseQueued || r.Phase == PhaseAuthorized
		if _, err := m.changeWithEffects(ctx, id, []Phase{r.Phase}, unsent, func(rec *Record) {
			if unsent {
				rec.Phase = PhaseCanceled
			} else {
				rec.Phase = PhaseUnknown
			}
			rec.Problem = mediaMessage("restarted")
			if unsent && rec.Cleanup != nil {
				done := protocol.MediaCleanupDone
				rec.Cleanup = &done
			}
		}); err != nil {
			return err
		}
	}
	return nil
}

// List returns recent projected media jobs owned by this engine.
func (m *Media) List(ctx context.Context) ([]protocol.MediaJob, *protocol.ApiError) {
	recs, err := m.recent(ctx)
	if err != nil {
		return nil, asApiErr(err)
	}
	out := make([]protocol.MediaJob, 0, len(recs))
	for i := range recs {
		out = append(out, recs[i].View())
	}
	return out, nil
}

// Get returns a single projected media job by ID.
func (m *Media) Get(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, err
	}
	return r.View(), nil
}

func (m *Media) stopRun(id string) {
	m.runsMu.Lock()
	run, ok := m.runs[id]
	if ok {
		delete(m.runs, id)
	}
	m.runsMu.Unlock()
	if ok {
		run.stop.Abort()
	}
}

// Cancel cancels an active media job, releases input pins for unsent understanding jobs, and triggers rescheduling.
func (m *Media) Cancel(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, err
	}
	if IsActive(r.Phase) {
		unsent := r.Ask.Kind == "understanding" && (r.Phase == PhaseAuthorized || r.Phase == PhaseQueued)
		if _, err := m.changeWithEffects(ctx, id, []Phase{r.Phase}, unsent, func(rec *Record) {
			rec.Phase = PhaseCanceled
			rec.Problem = mediaMessage("canceled")
			if unsent {
				done := protocol.MediaCleanupDone
				rec.Cleanup = &done
			}
		}); err != nil {
			return protocol.MediaJob{}, err
		}
		m.held.forget(id)
		m.stopRun(id)
		m.schedule(ctx)
		m.settle(ctx, id)
	}
	return m.Get(ctx, id)
}

// RetryDownload retries only the download phase of a DownloadFailed or Canceled job with a saved URL.
func (m *Media) RetryDownload(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	if err := m.openForWork(); err != nil {
		return protocol.MediaJob{}, err
	}
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, err
	}
	if r.Phase == PhaseReady || r.Phase == PhaseDownloading {
		return r.View(), nil
	}
	if !r.canRetryDownload() {
		return protocol.MediaJob{}, refusedErr("noDownload")
	}
	if _, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
		rec.Phase = PhaseDownloading
		rec.Problem = ""
	}); err != nil {
		return protocol.MediaJob{}, err
	}
	m.schedule(ctx)
	return m.Get(ctx, id)
}

func (m *Media) resumed(ctx context.Context, r Record) (Record, *protocol.ApiError) {
	if r.Phase == PhaseReady || IsActive(r.Phase) {
		return r, nil
	}
	if !r.canResume() {
		return Record{}, refusedErr(r.Ask.words().noResume)
	}
	if _, err := m.accountOf(&r); err != nil {
		return Record{}, err
	}
	m.scheduleMu.Lock()
	_, err := m.change(ctx, r.id(), []Phase{r.Phase}, func(rec *Record) {
		rec.Phase = PhaseGenerating
		rec.Problem = ""
	})
	if err != nil {
		m.scheduleMu.Unlock()
		return Record{}, err
	}
	updated, err := m.found(ctx, r.id())
	m.scheduleMu.Unlock()
	if err != nil {
		return Record{}, err
	}
	m.schedule(ctx)
	return updated, nil
}

// PreviewRelease returns a preview of actions taken when releasing a settled audio/speech job.
func (m *Media) PreviewRelease(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.Preview{}, err
	}
	if IsActive(r.Phase) || !r.releasable() {
		return protocol.Preview{}, refusedErr("releaseUnavailable")
	}
	if !r.canRelease() {
		return protocol.Preview{Does: []string{}}, nil
	}
	return protocol.Preview{Does: []string{
		"Release local staged inputs and result references for this job",
		"Preserve any attachments already referenced in messages or library",
		"Abandon pending remote download URL",
	}}, nil
}

// Release releases input pins, result/preview staged inputs, and clears cached URLs on a settled job.
func (m *Media) Release(ctx context.Context, id string) (protocol.MediaJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaJob{}, err
	}
	if IsActive(r.Phase) || !r.releasable() {
		return protocol.MediaJob{}, refusedErr("releaseUnavailable")
	}
	if !r.Released {
		if r.ResultInput != nil {
			_ = m.host.DeleteInput(ctx, r.ResultInput.Id)
		}
		if r.PreviewInput != nil {
			_ = m.host.DeleteInput(ctx, *r.PreviewInput)
		}
		if _, err := m.changeWithEffects(ctx, id, []Phase{r.Phase}, true, func(rec *Record) {
			rec.Released = true
			rec.Attachment = nil
			rec.ResultInput = nil
			rec.PreviewInput = nil
			rec.URL = nil
		}); err != nil {
			return protocol.MediaJob{}, err
		}
	}
	return m.Get(ctx, id)
}

func joinStrings(xs []string, sep string) string {
	if len(xs) == 0 {
		return ""
	}
	var out strings.Builder
	out.WriteString(xs[0])
	for _, s := range xs[1:] {
		out.WriteString(sep + s)
	}
	return out.String()
}
