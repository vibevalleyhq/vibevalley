package media

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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
	moss          Moss
	download      Fetcher
	held          *heldStore
	runsMu        sync.Mutex
	runs          map[string]*runningJob
	semaphores    kindSemaphores
	scheduleMu    sync.Mutex
	cleaningMu    sync.Mutex
	jobUpdates    *broadcaster[[]MediaJob]
	announcements *broadcaster[MediaAnnouncement]
	streamsMu     sync.Mutex
	streams       map[string]*speechStreamSlot
	closed        atomic.Bool
	tasks         *core.TaskGroup
}

// OpenWithHost opens the Media engine, runs restart recovery (pickUp), publishes
// recent jobs, schedules waiting work, and starts the approval expiry sweeper.
func OpenWithHost(ctx context.Context, host MediaHost) (*Media, error) {
	tasks := core.NewTaskGroup(context.Background())
	m := &Media{
		host:          host,
		moss:          Moss{Fetch: host.HTTP()},
		download:      host.Download(),
		held:          newHeldStore(heldCacheCap),
		runs:          make(map[string]*runningJob),
		semaphores:    newKindSemaphores(),
		jobUpdates:    newBroadcaster[[]MediaJob](64),
		announcements: newBroadcaster[MediaAnnouncement](128),
		streams:       make(map[string]*speechStreamSlot),
		tasks:         tasks,
	}
	if err := m.pickUp(ctx); err != nil {
		tasks.Shutdown(time.Second)
		return nil, err
	}
	recent, err := m.recent(ctx)
	if err != nil {
		tasks.Shutdown(time.Second)
		return nil, err
	}
	m.publish(ctx)
	m.schedule(ctx)
	for i := range recent {
		m.postBack(&recent[i])
	}
	m.startSweeper()
	return m, nil
}

func (m *Media) startSweeper() {
	m.tasks.Every("media.approval.expire", time.Minute, func(ctx context.Context) bool {
		m.ExpireApprovals(ctx)
		return true
	})
}

// SubscribeJobUpdates subscribes to projected MediaJob list snapshots.
func (m *Media) SubscribeJobUpdates() (<-chan []MediaJob, func()) {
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

func (m *Media) openForWork() error {
	if m.closed.Load() {
		return NewApiError(BizCodeServiceUnavailable, "media closed")
	}
	return nil
}

func (m *Media) readJob(ctx context.Context, id string) (*Record, error) {
	row, err := m.host.FindMediaJob(ctx, id)
	if err != nil || row == nil {
		return nil, err
	}
	r, err := decodeRow(*row)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (m *Media) found(ctx context.Context, id string) (Record, error) {
	r, err := m.readJob(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if r == nil {
		return Record{}, refusedErr("missing")
	}
	return *r, nil
}

func (m *Media) recent(ctx context.Context) ([]Record, error) {
	rows, err := m.host.ListRecentMediaJobs(ctx, 100)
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

func (m *Media) publish(ctx context.Context) {
	recs, err := m.recent(ctx)
	if err != nil {
		slog.Warn("failed to publish media jobs", "error", err)
		return
	}
	views := make([]MediaJob, 0, len(recs))
	for i := range recs {
		views = append(views, recs[i].View())
	}
	m.jobUpdates.send(views)
	m.host.MarkDirty(SliceMaskOps)
}

func (m *Media) change(ctx context.Context, id string, before []Phase, patch func(*Record)) (bool, error) {
	if m.closed.Load() {
		return false, nil
	}
	at := m.host.Now()
	changed, err := m.host.MutateMediaJob(ctx, id, ActivePhaseStrings, maxAdmittedJobs, func(row MediaJobRow) (*MediaJobRow, bool, error) {
		r, err := decodeRow(row)
		if err != nil {
			return nil, false, err
		}
		if !slices.Contains(before, r.Phase) {
			return nil, false, nil
		}
		wasActive := IsActive(r.Phase)
		patch(&r)
		checkCap := !wasActive && IsActive(r.Phase)
		r.UpdatedAt = at
		updated, err := r.toRow()
		if err != nil {
			return nil, false, err
		}
		return &updated, checkCap, nil
	})
	if err != nil {
		return false, err
	}
	if changed {
		m.publish(ctx)
	}
	return changed, nil
}

func (m *Media) note(ctx context.Context, id string, patch func(*Record)) (bool, error) {
	return m.change(ctx, id, AllPhases, patch)
}

func (m *Media) known(ctx context.Context, ask Ask, alike func(*Record) bool) (*Record, error) {
	old, err := m.readJob(ctx, ask.id())
	if err != nil {
		return nil, err
	}
	if old == nil {
		return nil, nil
	}
	if !old.Ask.equal(ask) || !alike(old) {
		return nil, refusedErr("reusedId")
	}
	return old, nil
}

func (m *Media) admit(ctx context.Context, r Record, held *heldWork) (Record, error) {
	if err := m.openForWork(); err != nil {
		return Record{}, err
	}
	m.scheduleMu.Lock()
	at := m.host.Now()
	row, admitted, err := m.host.AdmitMediaJob(ctx, r.id(), ActivePhaseStrings, maxAdmittedJobs, func(existing *MediaJobRow) (AdmitOutcome, error) {
		if existing != nil {
			old, err := decodeRow(*existing)
			if err != nil {
				return AdmitOutcome{}, err
			}
			authMatch := (old.Authorization == nil && r.Authorization == nil) ||
				(old.Authorization != nil && r.Authorization != nil && old.Authorization.Channel == r.Authorization.Channel)
			if !old.Ask.equal(r.Ask) || old.Source != r.Source || !authMatch {
				return AdmitOutcome{}, refusedErr("reusedId")
			}
			return AdmitOutcome{Existing: existing}, nil
		}
		var pins []string
		if r.Input != nil {
			pins = append(pins, r.Input.ID)
		}
		for _, in := range r.Inputs {
			pins = append(pins, in.ID)
		}
		r.UpdatedAt = at
		encoded, err := r.toRow()
		if err != nil {
			return AdmitOutcome{}, err
		}
		return AdmitOutcome{AdmitRow: &encoded, PinInputIDs: pins}, nil
	})
	if err != nil {
		m.scheduleMu.Unlock()
		return Record{}, err
	}
	rec, err := decodeRow(row)
	if err != nil {
		m.scheduleMu.Unlock()
		return Record{}, err
	}
	if admitted && held != nil {
		m.held.put(rec.id(), *held)
	}
	m.scheduleMu.Unlock()
	if !admitted {
		return rec, nil
	}
	m.publish(ctx)
	m.schedule(ctx)
	return rec, nil
}

func (m *Media) bound(scene ProviderScene) (Account, error) {
	acc, ok := m.host.SceneAccount(scene)
	if !ok || acc == nil {
		return Account{}, NewApiError(BizCodeProviderRefused, fmt.Sprintf("provider scene %s is unbound", scene))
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

func (m *Media) accountOf(r *Record) (Account, error) {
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
func (m *Media) Image(ctx context.Context, req MediaImageRequest, source MediaSource) (MediaImageJob, error) {
	if err := ValidateImageRequest(req); err != nil {
		return MediaImageJob{}, refusedErr("invalid")
	}
	if source.Kind == "orchestrator" && (source.Agent == "" || source.Channel == "") {
		return MediaImageJob{}, refusedErr("invalid")
	}
	if err := m.openForWork(); err != nil {
		return MediaImageJob{}, err
	}
	ask := Ask{Kind: "image", Image: &req}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return MediaImageJob{}, err
	} else if old != nil {
		return old.imageView(), nil
	}
	account, err := m.bound(ProviderSceneImage)
	if err != nil {
		return MediaImageJob{}, err
	}
	if !slices.Contains(ImageModels, account.Model) {
		return MediaImageJob{}, NewApiError(BizCodeProviderRefused, "unsupported image model")
	}
	body, verr := PrepareImage(account.Model, req)
	if verr != nil {
		return MediaImageJob{}, refusedErr("invalid")
	}
	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	out, err := m.admit(ctx, rec, &heldWork{account: account, body: &body})
	if err != nil {
		return MediaImageJob{}, err
	}
	return out.imageView(), nil
}

// Speech creates or returns an idempotent TTS speech job (sync, async, or SSE PCM stream).
func (m *Media) Speech(ctx context.Context, req MediaSpeechRequest, source MediaSource) (MediaSpeechJob, error) {
	if err := m.openForWork(); err != nil {
		return MediaSpeechJob{}, err
	}
	streaming := req.Streaming != nil && *req.Streaming
	isAsync := req.Asynchronous != nil && *req.Asynchronous
	if streaming && (source.Kind != "user" || isAsync || req.Format != MediaAudioFormatPCM) {
		return MediaSpeechJob{}, refusedErr("speechInvalid")
	}
	if streaming {
		m.streamsMu.Lock()
		n := len(m.streams)
		m.streamsMu.Unlock()
		if n >= 8 {
			return MediaSpeechJob{}, refusedErr("speechInvalid")
		}
	}
	reqCopy := req
	ask := Ask{Kind: "speech", Speech: &reqCopy}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return MediaSpeechJob{}, err
	} else if old != nil {
		return old.speechView(), nil
	}
	account, err := m.bound(ProviderSceneSpeech)
	if err != nil {
		return MediaSpeechJob{}, err
	}
	if req.Connection != account.Connection || req.Revision != account.Revision {
		return MediaSpeechJob{}, refusedErr("speechChanged")
	}
	body, verr := PrepareSpeech(account.Model, req.Text, req.Voice, string(req.Format))
	if verr != nil {
		return MediaSpeechJob{}, refusedErr("speechInvalid")
	}
	if streaming {
		ch := make(chan SpeechStreamEventPayload, 16)
		m.streamsMu.Lock()
		m.streams[req.ID] = &speechStreamSlot{tx: ch, rx: ch}
		m.streamsMu.Unlock()
	}
	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	out, err := m.admit(ctx, rec, &heldWork{account: account, body: &body})
	if err != nil {
		return MediaSpeechJob{}, err
	}
	return out.speechView(), nil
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
		for _, f := range allAudioFormats {
			if string(f) == g.Format {
				fv := f
				rec.ResultFormat = &fv
				break
			}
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
		account, err := m.accountOf(&r)
		if err != nil {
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
						rec.Made = &MediaAudioResult{
							Kind:     "transcription",
							Text:     task.Text,
							Segments: task.Segments,
						}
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
		attachment *Attachment
		inputRef   *MediaInputReference
		metadata   *MediaAudioMetadata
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
	if stop.Aborted() {
		return
	}
	var previewID *string
	if r.Ask.Kind == "voiceDesign" && fetchErr == nil && attachment != nil && metadata != nil {
		previewID = m.adoptPreview(ctx, &r, attachment, metadata)
	}
	if fetchErr == nil {
		_, err = m.change(ctx, id, []Phase{PhaseDownloading}, func(rec *Record) {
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
	} else {
		slog.Warn("media download failed", "job_id", id, "error", fetchErr)
		_, err = m.change(ctx, id, []Phase{PhaseDownloading}, func(rec *Record) {
			rec.Phase = PhaseDownloadFailed
			rec.Problem = mediaMessage(failedKey)
		})
	}
	if err != nil {
		slog.Warn("failed to update media download state", "job_id", id, "error", err)
	}
	if updated, err := m.found(ctx, id); err == nil {
		m.postBack(&updated)
	}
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
	if stop != nil {
		ctx = stop.Context()
	}
	resp, err := m.download.Fetch(ctx, HTTPRequest{
		Method:  "GET",
		URL:     rawURL,
		Headers: [][2]string{{"accept", joinStrings(allowedMimes, ", ")}},
		Timeout: timeout,
	})
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	kind := resp.MediaType()
	if resp.Status != 200 || !slices.Contains(allowedMimes, kind) {
		return nil, "", fmt.Errorf("unexpected response %d %s", resp.Status, kind)
	}
	var declared int
	hasDeclared := false
	if requireExactSize {
		if cl := resp.Header("content-length"); cl != "" {
			if n, perr := strconv.Atoi(cl); perr == nil {
				if n <= 0 || n > maxBytes {
					return nil, "", errors.New("invalid declared content-length")
				}
				declared = n
				hasDeclared = true
			}
		}
	}
	data, verr := ReadMax(resp.Body, maxBytes, stop)
	if verr != nil {
		return nil, "", verr
	}
	if requireExactSize && (len(data) == 0 || (hasDeclared && len(data) != declared)) {
		return nil, "", errors.New("downloaded size mismatch")
	}
	return data, kind, nil
}

func (m *Media) fetchImage(ctx context.Context, rawURL string, width, height int64, id string, stop *Stop) (*Attachment, error) {
	data, _, err := m.fetchPublicBytes(ctx, rawURL, []string{"image/png"}, 60*time.Second, AttachmentMax, false, stop)
	if err != nil {
		return nil, err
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

func (m *Media) fetchAudio(ctx context.Context, rawURL string, format MediaAudioFormat, id string, stop *Stop) (*Attachment, *MediaInputReference, *MediaAudioMetadata, error) {
	types := AudioMimes(string(format))
	data, kind, err := m.fetchPublicBytes(ctx, rawURL, types, downloadTimeout, resultMaxBytes, true, stop)
	if err != nil {
		return nil, nil, nil, err
	}
	facts, err := ProbeAudioFacts(data, kind)
	if err != nil {
		return nil, nil, nil, err
	}
	sr := float64(facts.SampleRate)
	dur := facts.Seconds
	ch := int64(facts.Channels)
	var bits *int64
	if facts.Bits != nil {
		b := int64(*facts.Bits)
		bits = &b
	}
	meta := &MediaAudioMetadata{
		Source:     MediaAudioMetadataSourceFile,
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

func (m *Media) adoptPreview(ctx context.Context, r *Record, att *Attachment, meta *MediaAudioMetadata) *string {
	if meta.Duration == nil || *meta.Duration > 30.0 || att.Size > 10_000_000 || r.ResultFormat == nil {
		return nil
	}
	switch *r.ResultFormat {
	case MediaAudioFormatWAV, MediaAudioFormatMP3, MediaAudioFormatFLAC:
	default:
		return nil
	}
	in, err := m.host.AdoptInput(ctx, att.ID)
	if err != nil {
		return nil
	}
	if err := m.host.PinInputs(ctx, []string{in.ID}, r.id()); err != nil {
		return nil
	}
	id := in.ID
	return &id
}

func (m *Media) keepBytes(ctx context.Context, id string, data []byte, name, kind string) (*Attachment, *MediaInputReference, error) {
	if len(data) <= AttachmentMax {
		att, err := m.host.KeepAttachment(ctx, data, name, kind)
		if err != nil {
			return nil, nil, err
		}
		return &att, nil, nil
	}
	in, err := m.host.CreateInput(ctx, MediaInputRequest{
		Kind: MediaInputKindAudio,
		Name: name,
		Mime: kind,
		Size: int64(len(data)),
	})
	if err != nil {
		return nil, nil, err
	}
	in, err = m.host.UploadInput(ctx, in.ID, data)
	if err != nil {
		return nil, nil, err
	}
	if err := m.host.PinInputs(ctx, []string{in.ID}, id); err != nil {
		return nil, nil, err
	}
	hash := ""
	if in.Hash != nil {
		hash = *in.Hash
	}
	return nil, &MediaInputReference{
		ID:   in.ID,
		Kind: in.Kind,
		Name: in.Name,
		Mime: in.Mime,
		Size: in.Size,
		Hash: hash,
	}, nil
}

func (m *Media) emitSpeechEvent(id string, ev SpeechStreamEventPayload, stop *Stop) bool {
	m.streamsMu.Lock()
	slot := m.streams[id]
	m.streamsMu.Unlock()
	if slot == nil || stop.Aborted() {
		return false
	}
	select {
	case <-stop.Context().Done():
		return false
	case slot.tx <- ev:
		return true
	}
}

func (m *Media) recordRemoteTask(ctx context.Context, id, taskID string) {
	_, _ = m.change(ctx, id, []Phase{PhaseGenerating, PhaseCanceled}, func(rec *Record) {
		t := taskID
		rec.RemoteTask = &t
	})
}

func (m *Media) receiveSpeech(ctx context.Context, id string, account Account, body MossBody, stop *Stop) {
	var (
		pcm      []byte
		pending  []byte
		sequence int64
		rate     int64
		channels int64
		hasFmt   bool
		usage    *MediaAudioUsage
		duration *float64
		complete bool
	)
	serr := m.moss.SpeechStream(ctx, account.Key, body, stop, func(ev SpeechVendorEvent) error {
		switch ev.Kind {
		case "task_created":
			m.recordRemoteTask(ctx, id, ev.TaskID)
		case "created":
			if ev.BitDepth != 16 {
				return errors.New("unsupported bit depth")
			}
			rate = ev.SampleRate
			channels = ev.Channels
			hasFmt = true
			m.emitSpeechEvent(id, SpeechStreamEventPayload{
				Type:       "format",
				SampleRate: rate,
				Channels:   channels,
				BitDepth:   16,
			}, stop)
		case "delta":
			if !hasFmt {
				return errors.New("audio delta before format")
			}
			if len(pcm)+len(ev.Audio) > streamMaxBytes {
				return errors.New("stream exceeded max bytes")
			}
			block := int(channels) * 2
			pcm = append(pcm, ev.Audio...)
			pending = append(pending, ev.Audio...)
			avail := len(pending) - (len(pending) % block)
			step := (32768 / block) * block
			for off := 0; off < avail; off += step {
				end := min(off+step, avail)
				m.emitSpeechEvent(id, SpeechStreamEventPayload{
					Type:     "audio",
					Sequence: sequence,
					Audio:    base64.StdEncoding.EncodeToString(pending[off:end]),
				}, stop)
				sequence++
			}
			pending = pending[avail:]
		case "done":
			if len(pcm) == 0 || len(pending) != 0 {
				return errors.New("incomplete PCM stream")
			}
			usage = ev.Usage
			duration = ev.Duration
			complete = true
		}
		return nil
	})

	var saveErr error
	hasSaved := false
	if hasFmt {
		hasSaved = true
		saveErr = m.keepSpeechStream(ctx, id, pcm, rate, channels, complete, duration)
	}
	if hasSaved && saveErr == nil && (!stop.Aborted() || complete) {
		if complete {
			_, _ = m.change(ctx, id, []Phase{PhaseReady}, func(rec *Record) {
				if usage != nil {
					rec.Usage = &RecordUsage{Audio: usage}
				}
			})
			m.emitSpeechEvent(id, SpeechStreamEventPayload{Type: "done"}, stop)
		} else {
			m.emitSpeechEvent(id, SpeechStreamEventPayload{Type: "failed"}, stop)
		}
	} else if serr != nil || !hasSaved || saveErr != nil {
		_, _ = m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
			rec.Phase = PhaseUnknown
			rec.Problem = mediaMessage("speechUnknown")
		})
		m.emitSpeechEvent(id, SpeechStreamEventPayload{Type: "failed"}, stop)
	}

	jobID := id
	m.tasks.Go("media.speech.stream_cleanup", func(tctx context.Context) {
		timer := time.NewTimer(60 * time.Second)
		defer timer.Stop()
		select {
		case <-tctx.Done():
		case <-timer.C:
		}
		m.streamsMu.Lock()
		delete(m.streams, jobID)
		m.streamsMu.Unlock()
	})
}

func (m *Media) keepSpeechStream(ctx context.Context, id string, pcm []byte, rate, channels int64, complete bool, duration *float64) error {
	block := int(channels) * 2
	length := len(pcm) - (len(pcm) % block)
	if length == 0 {
		return errors.New("empty speech stream")
	}
	wav := make([]byte, 0, 44+length)
	wav = append(wav, WAVHeaderPCM16(uint32(rate), uint16(channels), uint32(length))...)
	wav = append(wav, pcm[:length]...)
	suffix := "-partial"
	if complete {
		suffix = ""
	}
	name := fmt.Sprintf("moss-%s%s.wav", id, suffix)
	att, ref, err := m.keepBytes(ctx, id, wav, name, "audio/wav")
	if err != nil {
		return err
	}
	seconds := float64(length) / float64(rate*int64(block))
	src := MediaAudioMetadataSourceFile
	if complete && duration != nil {
		seconds = *duration
		src = MediaAudioMetadataSourceProvider
	}
	sr := float64(rate)
	ch := channels
	bd := int64(16)
	meta := &MediaAudioMetadata{
		Source:     src,
		SampleRate: &sr,
		Duration:   &seconds,
		Channels:   &ch,
		BitDepth:   &bd,
	}
	patch := func(rec *Record) {
		rec.Attachment = att
		rec.ResultInput = ref
		wf := MediaAudioFormatWAV
		rec.ResultFormat = &wf
		ct := "audio/wav"
		rec.ContentType = &ct
		rec.Metadata = meta
	}
	moved, err := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		patch(rec)
		if complete {
			rec.Phase = PhaseReady
			rec.Problem = ""
		} else {
			rec.Phase = PhaseUnknown
			rec.Problem = mediaMessage("speechPartial")
		}
	})
	if err != nil {
		return err
	}
	if !moved {
		_, err = m.change(ctx, id, []Phase{PhaseCanceled}, patch)
		return err
	}
	return nil
}

func (m *Media) postBack(r *Record) {
	if ann, ok := imageAnnouncement(r); ok {
		m.announcements.send(*ann)
	}
}

// pickUp performs startup restart recovery:
//   - marks in-flight uploading remote files as unknown
//   - keeps downloading jobs & non-streamed generating jobs with remote_task schedulable
//   - cancels unsent queued/authorized jobs (releasing input pins)
//   - marks in-flight generating/uploading jobs without remote_task as unknown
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
		if _, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
			if unsent {
				rec.Phase = PhaseCanceled
			} else {
				rec.Phase = PhaseUnknown
			}
			rec.Problem = mediaMessage("restarted")
			if unsent && rec.Cleanup != nil {
				done := MediaCleanupDone
				rec.Cleanup = &done
			}
		}); err != nil {
			return err
		}
		if unsent {
			if err := m.host.ReleaseInputPins(ctx, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// List returns the most recent 100 projected media jobs.
func (m *Media) List(ctx context.Context) ([]MediaJob, error) {
	recs, err := m.recent(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MediaJob, 0, len(recs))
	for i := range recs {
		out = append(out, recs[i].View())
	}
	return out, nil
}

// Get returns a single projected media job by ID.
func (m *Media) Get(ctx context.Context, id string) (MediaJob, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaJob{}, err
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
func (m *Media) Cancel(ctx context.Context, id string) (MediaJob, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaJob{}, err
	}
	if IsActive(r.Phase) {
		unsent := r.Ask.Kind == "understanding" && (r.Phase == PhaseAuthorized || r.Phase == PhaseQueued)
		moved, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
			rec.Phase = PhaseCanceled
			rec.Problem = mediaMessage("canceled")
			if unsent {
				done := MediaCleanupDone
				rec.Cleanup = &done
			}
		})
		if err != nil {
			return MediaJob{}, err
		}
		if moved && unsent {
			_ = m.host.ReleaseInputPins(ctx, id)
		}
		m.held.forget(id)
		m.stopRun(id)
		m.schedule(ctx)
		m.settle(ctx, id)
	}
	return m.Get(ctx, id)
}

// RetryDownload retries only the download phase of a DownloadFailed or Canceled job with a saved URL.
func (m *Media) RetryDownload(ctx context.Context, id string) (MediaJob, error) {
	if err := m.openForWork(); err != nil {
		return MediaJob{}, err
	}
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaJob{}, err
	}
	if r.Phase == PhaseReady || r.Phase == PhaseDownloading {
		return r.View(), nil
	}
	if !r.canRetryDownload() {
		return MediaJob{}, refusedErr("noDownload")
	}
	if _, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
		rec.Phase = PhaseDownloading
		rec.Problem = ""
	}); err != nil {
		return MediaJob{}, err
	}
	m.schedule(ctx)
	return m.Get(ctx, id)
}

func (m *Media) resumed(ctx context.Context, r Record) (Record, error) {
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

// Resume resumes polling an Unknown or Canceled async speech task with a remote_task ID.
func (m *Media) Resume(ctx context.Context, id string) (MediaSpeechJob, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaSpeechJob{}, err
	}
	if r.Ask.Kind != "speech" {
		return MediaSpeechJob{}, refusedErr("missing")
	}
	updated, err := m.resumed(ctx, r)
	if err != nil {
		return MediaSpeechJob{}, err
	}
	return updated.speechView(), nil
}

// PreviewRelease returns a preview of actions taken when releasing a settled audio/speech job.
func (m *Media) PreviewRelease(ctx context.Context, id string) (Preview, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	if IsActive(r.Phase) || !r.releasable() {
		return Preview{}, refusedErr("releaseUnavailable")
	}
	if !r.canRelease() {
		return Preview{Does: []string{}}, nil
	}
	return Preview{Does: []string{
		"Release local staged inputs and result references for this job",
		"Preserve any attachments already referenced in messages or library",
		"Abandon pending remote download URL",
	}}, nil
}

// Release releases input pins, result/preview staged inputs, and clears cached URLs on a settled job.
func (m *Media) Release(ctx context.Context, id string) (MediaJob, error) {
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaJob{}, err
	}
	if IsActive(r.Phase) || !r.releasable() {
		return MediaJob{}, refusedErr("releaseUnavailable")
	}
	if !r.Released {
		if err := m.host.ReleaseInputPins(ctx, id); err != nil {
			return MediaJob{}, err
		}
		if r.ResultInput != nil {
			_ = m.host.DeleteInput(ctx, r.ResultInput.ID)
		}
		if r.PreviewInput != nil {
			_ = m.host.DeleteInput(ctx, *r.PreviewInput)
		}
		if _, err := m.change(ctx, id, []Phase{r.Phase}, func(rec *Record) {
			rec.Released = true
			rec.Attachment = nil
			rec.ResultInput = nil
			rec.PreviewInput = nil
			rec.URL = nil
		}); err != nil {
			return MediaJob{}, err
		}
	}
	return m.Get(ctx, id)
}

// Claim claims the SSE event channel for an active streamed speech job.
// Calling SpeechClaim.Gone cancels the job asynchronously without blocking the caller.
func (m *Media) Claim(id string) (*SpeechClaim, error) {
	m.streamsMu.Lock()
	slot := m.streams[id]
	if slot == nil || slot.rx == nil {
		m.streamsMu.Unlock()
		return nil, refusedErr("speechStreamUnavailable")
	}
	rx := slot.rx
	slot.rx = nil
	m.streamsMu.Unlock()

	var once sync.Once
	return &SpeechClaim{
		Events: rx,
		Gone: func() {
			once.Do(func() {
				m.streamsMu.Lock()
				delete(m.streams, id)
				m.streamsMu.Unlock()
				m.tasks.Go("media.speech.cancel_on_drop", func(tctx context.Context) {
					_, _ = m.change(tctx, id, []Phase{PhaseQueued, PhaseGenerating}, func(rec *Record) {
						rec.Phase = PhaseCanceled
						rec.Problem = mediaMessage("canceled")
					})
					m.stopRun(id)
				})
			})
		},
	}, nil
}

// CreateImageForCaller enforces caller permissions (User or Session) before starting image generation.
func (m *Media) CreateImageForCaller(ctx context.Context, caller Caller, req MediaImageRequest) (MediaImageJob, error) {
	if caller != CallerUser && caller != CallerSession {
		return MediaImageJob{}, refusedErr("userRequired")
	}
	return m.Image(ctx, req, UserSource())
}

// CreateSpeechForCaller enforces User permission before starting speech generation.
func (m *Media) CreateSpeechForCaller(ctx context.Context, caller Caller, req MediaSpeechRequest) (MediaSpeechJob, error) {
	if caller != CallerUser {
		return MediaSpeechJob{}, refusedErr("userRequired")
	}
	return m.Speech(ctx, req, UserSource())
}

// CreateSpeakersForCaller enforces User permission before starting multi-speaker generation.
func (m *Media) CreateSpeakersForCaller(ctx context.Context, caller Caller, req MediaSpeakersRequest) (MediaAudioJob, error) {
	if caller != CallerUser {
		return MediaAudioJob{}, refusedErr("userRequired")
	}
	return m.Speakers(ctx, req, UserSource())
}

// CreateVoiceDesignForCaller enforces User permission before starting voice design.
func (m *Media) CreateVoiceDesignForCaller(ctx context.Context, caller Caller, req MediaVoiceDesignRequest) (MediaAudioJob, error) {
	if caller != CallerUser {
		return MediaAudioJob{}, refusedErr("userRequired")
	}
	return m.VoiceDesign(ctx, req, UserSource())
}

// StartUnderstandingForCaller enforces Orchestrator permission before starting an authorized understanding job.
func (m *Media) StartUnderstandingForCaller(ctx context.Context, caller Caller, id string, resolveAgent func(channel string) string) (MediaUnderstandingJob, error) {
	if caller != CallerOrchestrator {
		return MediaUnderstandingJob{}, refusedErr("authorizationRequired")
	}
	return m.StartUnderstandingWithAgent(ctx, id, resolveAgent)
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
