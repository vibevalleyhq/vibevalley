package media

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"sync"
	"time"

	"vibevalley.dev/vibevalley/internal/protocol"
)

type speechStreamSlot struct {
	mu     sync.Mutex
	closed bool
	tx     chan SpeechStreamEventPayload
	rx     <-chan SpeechStreamEventPayload
}

func (s *speechStreamSlot) close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.closed {
		s.closed = true
		close(s.tx)
	}
	s.mu.Unlock()
}

func (m *Media) closeAllSpeechStreams() {
	m.streamsMu.Lock()
	for id, slot := range m.streams {
		slot.close()
		delete(m.streams, id)
	}
	m.streamsMu.Unlock()
}

// Speech creates or returns an idempotent TTS speech job (sync, async, or SSE PCM stream).
func (m *Media) Speech(ctx context.Context, req protocol.MediaSpeechRequest, source protocol.MediaSource) (protocol.MediaSpeechJob, *protocol.ApiError) {
	if err := m.openForWork(); err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	if !idOK(req.Id) {
		return protocol.MediaSpeechJob{}, refusedErr("speechInvalid")
	}
	streaming := req.Streaming != nil && *req.Streaming
	isAsync := req.Asynchronous != nil && *req.Asynchronous
	if streaming && (source.Kind != protocol.MediaSourceKindUser || isAsync || req.Format != protocol.MediaAudioFormatPcm) {
		return protocol.MediaSpeechJob{}, refusedErr("speechInvalid")
	}
	reqCopy := req
	ask := Ask{Kind: "speech", Speech: &reqCopy}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return protocol.MediaSpeechJob{}, err
	} else if old != nil {
		return old.speechView(), nil
	}
	account, err := m.bound(protocol.ProviderSceneSpeech)
	if err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	if req.Connection != account.Connection || req.Revision != account.Revision {
		return protocol.MediaSpeechJob{}, refusedErr("speechChanged")
	}
	body, verr := prepareSpeech(account.Model, req.Text, req.Voice, string(req.Format))
	if verr != nil {
		return protocol.MediaSpeechJob{}, refusedErr("speechInvalid")
	}
	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	out, aerr := m.admit(ctx, rec, &heldWork{account: account, body: &body}, streaming)
	if aerr != nil {
		return protocol.MediaSpeechJob{}, aerr
	}
	return out.speechView(), nil
}

// Resume resumes polling an Unknown or Canceled async speech task with a remote_task ID.
func (m *Media) Resume(ctx context.Context, id string) (protocol.MediaSpeechJob, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	if r.Ask.Kind != "speech" {
		return protocol.MediaSpeechJob{}, refusedErr("speechNoResume")
	}
	updated, err := m.resumed(ctx, r)
	if err != nil {
		return protocol.MediaSpeechJob{}, err
	}
	return updated.speechView(), nil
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

func (m *Media) closeSpeechStream(id string) {
	m.streamsMu.Lock()
	slot := m.streams[id]
	m.streamsMu.Unlock()
	slot.close()
}

func (m *Media) emitSpeechEvent(id string, ev SpeechStreamEventPayload, stop *intStop) bool {
	m.streamsMu.Lock()
	slot := m.streams[id]
	m.streamsMu.Unlock()
	if slot == nil || stop.Aborted() {
		return false
	}
	slot.mu.Lock()
	defer slot.mu.Unlock()
	if slot.closed {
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

func (m *Media) receiveSpeech(ctx context.Context, id string, account intAccount, body mossBody, stop *intStop) {
	defer m.closeSpeechStream(id)
	var (
		pcm      []byte
		pending  []byte
		sequence int64
		rate     int64
		channels int64
		hasFmt   bool
		usage    *protocol.MediaAudioUsage
		duration *float64
		complete bool
	)
	serr := m.moss.forAccount(account).SpeechStream(ctx, account.Key, body, stop, func(ev speechVendorEvent) error {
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
			m.emitSpeechEvent(id, protocol.NewMediaSpeechEventFormat(rate, channels, 16), stop)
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
				m.emitSpeechEvent(id, protocol.NewMediaSpeechEventAudio(sequence, base64.StdEncoding.EncodeToString(pending[off:end])), stop)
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
			m.emitSpeechEvent(id, protocol.NewMediaSpeechEventDone(), stop)
		} else {
			m.emitSpeechEvent(id, protocol.NewMediaSpeechEventFailed(), stop)
		}
	} else if serr != nil || !hasSaved || saveErr != nil {
		_, _ = m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
			rec.Phase = PhaseUnknown
			rec.Problem = mediaMessage("speechUnknown")
		})
		m.emitSpeechEvent(id, protocol.NewMediaSpeechEventFailed(), stop)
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
	src := protocol.MediaAudioMetadataSourceFile
	if complete && duration != nil {
		seconds = *duration
		src = protocol.MediaAudioMetadataSourceProvider
	}
	sr := protocol.JsNumber(rate)
	dur := protocol.JsNumber(seconds)
	ch := channels
	bd := int64(16)
	meta := &protocol.MediaAudioMetadata{
		Source:     src,
		SampleRate: &sr,
		Duration:   &dur,
		Channels:   &ch,
		BitDepth:   &bd,
	}
	patch := func(rec *Record) {
		rec.Attachment = att
		rec.ResultInput = ref
		wf := protocol.MediaAudioFormatWav
		rec.ResultFormat = &wf
		ct := "audio/wav"
		rec.ContentType = &ct
		rec.Metadata = meta
	}
	moved, cerr := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		patch(rec)
		if complete {
			rec.Phase = PhaseReady
			rec.Problem = ""
		} else {
			rec.Phase = PhaseUnknown
			rec.Problem = mediaMessage("speechPartial")
		}
	})
	if cerr != nil {
		return cerr
	}
	if !moved {
		_, cerr = m.change(ctx, id, []Phase{PhaseCanceled}, patch)
		if cerr != nil {
			return cerr
		}
	}
	return nil
}
