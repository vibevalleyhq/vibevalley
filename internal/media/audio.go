package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"vibevalley.dev/vibevalley/internal/protocol"
)

const (
	cloneSampleMaxBytes   int64   = 10_000_000
	cloneSampleMaxSeconds float64 = 30.0
	transcriptCheckpoint          = 200 * time.Millisecond
)

func sampleFormatForMime(mime string) (string, bool) {
	switch mime {
	case "audio/wav":
		return "wav", true
	case "audio/mpeg":
		return "mp3", true
	case "audio/mp4":
		return "m4a", true
	case "audio/flac":
		return "flac", true
	default:
		return "", false
	}
}

func shownAudioJob(r *Record) (protocol.MediaAudioJob, *protocol.ApiError) {
	v, ok := r.audioView()
	if !ok || v == nil {
		return protocol.MediaAudioJob{}, missingErr()
	}
	return *v, nil
}

func derefKeyterms(kt *[]string) []string {
	if kt == nil {
		return nil
	}
	return *kt
}

// Speakers starts or returns an idempotent multi-speaker dialogue job.
func (m *Media) Speakers(ctx context.Context, req protocol.MediaSpeakersRequest, source protocol.MediaSource) (protocol.MediaAudioJob, *protocol.ApiError) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "speakers", Speakers: &cp}, source)
}

// VoiceDesign starts or returns an idempotent synthetic voice design job.
func (m *Media) VoiceDesign(ctx context.Context, req protocol.MediaVoiceDesignRequest, source protocol.MediaSource) (protocol.MediaAudioJob, *protocol.ApiError) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "voiceDesign", VoiceDesign: &cp}, source)
}

// CloneVoice starts or returns an idempotent voice cloning job (user-only).
func (m *Media) CloneVoice(ctx context.Context, req protocol.MediaCloneRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "clone", Clone: &cp}, protocol.MediaSourceUser())
}

// Transcription starts or returns an idempotent batch or streaming transcription job (user-only).
func (m *Media) Transcription(ctx context.Context, req protocol.MediaTranscriptionRequest) (protocol.MediaAudioJob, *protocol.ApiError) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "transcription", Transcription: &cp}, protocol.MediaSourceUser())
}

func (m *Media) admitAudio(ctx context.Context, ask Ask, source protocol.MediaSource) (protocol.MediaAudioJob, *protocol.ApiError) {
	if err := m.openForWork(); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	if !idOK(ask.id()) {
		return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if source.Kind == protocol.MediaSourceKindOrchestrator && (source.Agent == "" || source.Channel == "") {
		return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return protocol.MediaAudioJob{}, err
	} else if old != nil {
		return shownAudioJob(old)
	}

	var (
		account    intAccount
		connection string
		revision   int64
		err        *protocol.ApiError
	)
	switch ask.Kind {
	case "speakers":
		account, err = m.bound(protocol.ProviderSceneSpeakers)
		connection, revision = ask.Speakers.Connection, ask.Speakers.Revision
	case "voiceDesign":
		account, err = m.bound(protocol.ProviderSceneVoiceDesign)
		connection, revision = ask.VoiceDesign.Connection, ask.VoiceDesign.Revision
	case "transcription":
		account, err = m.bound(protocol.ProviderSceneTranscription)
		connection, revision = ask.Transcription.Connection, ask.Transcription.Revision
	case "clone":
		var ok bool
		account, ok = m.onConnection(ask.Clone.Connection)
		if !ok {
			return protocol.MediaAudioJob{}, refusedErr("audioAccountChanged")
		}
		connection, revision = ask.Clone.Connection, ask.Clone.Revision
	default:
		return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if err != nil {
		return protocol.MediaAudioJob{}, err
	}
	if account.Connection != connection || account.Revision != revision {
		return protocol.MediaAudioJob{}, refusedErr("audioAccountChanged")
	}

	var inputRef *protocol.MediaInputReference
	switch ask.Kind {
	case "speakers":
		if _, verr := prepareSpeakers(account.Model, ask.Speakers.Speakers, ask.Speakers.Segments, string(ask.Speakers.Format)); verr != nil {
			return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
		}
	case "voiceDesign":
		if _, verr := prepareDesign(account.Model, ask.VoiceDesign.Text, ask.VoiceDesign.Instruction, string(ask.VoiceDesign.Format)); verr != nil {
			return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
		}
	case "clone":
		if ask.Clone.Name != nil {
			n := utf8.RuneCountInString(*ask.Clone.Name)
			if n < 1 || n > 1000 {
				return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
			}
		}
		ref, rerr := m.audioInput(ctx, ask.Clone.Input)
		if rerr != nil {
			return protocol.MediaAudioJob{}, rerr
		}
		if _, _, serr := m.cloneSample(ctx, ref); serr != nil {
			return protocol.MediaAudioJob{}, serr
		}
		inputRef = &ref
	case "transcription":
		ref, rerr := m.audioInput(ctx, ask.Transcription.Input)
		if rerr != nil {
			return protocol.MediaAudioJob{}, rerr
		}
		body, verr := prepareTranscription(account.Model, "file", ask.Transcription.Diarize, derefKeyterms(ask.Transcription.Keyterms))
		if verr != nil {
			return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
		}
		if ask.Transcription.Streaming != nil && *ask.Transcription.Streaming && !streamsTranscripts(body) {
			return protocol.MediaAudioJob{}, refusedErr("audioInvalid")
		}
		inputRef = &ref
	}

	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	rec.Input = inputRef
	out, aerr := m.admit(ctx, rec, &heldWork{account: account}, false)
	if aerr != nil {
		return protocol.MediaAudioJob{}, aerr
	}
	return shownAudioJob(&out)
}

func (m *Media) audioInput(ctx context.Context, id string) (protocol.MediaInputReference, *protocol.ApiError) {
	in, err := m.host.GetInput(ctx, id)
	if err != nil {
		return protocol.MediaInputReference{}, refusedErr("audioInvalid")
	}
	if in.Kind != protocol.MediaInputKindAudio || in.Phase != protocol.MediaInputPhaseReady || in.Hash == nil {
		return protocol.MediaInputReference{}, refusedErr("audioInvalid")
	}
	return protocol.MediaInputReference{
		Id:   in.Id,
		Kind: in.Kind,
		Name: in.Name,
		Mime: in.Mime,
		Size: in.Size,
		Hash: *in.Hash,
	}, nil
}

func (m *Media) cloneSample(ctx context.Context, in protocol.MediaInputReference) ([]byte, string, *protocol.ApiError) {
	ext, ok := sampleFormatForMime(in.Mime)
	if !ok || in.Size > cloneSampleMaxBytes {
		return nil, "", refusedErr("audioInvalid")
	}
	rc, err := m.host.OpenInput(ctx, in.Id)
	if err != nil {
		return nil, "", refusedErr("audioInvalid")
	}
	defer func() { _ = rc.Close() }()
	data, err := io.ReadAll(io.LimitReader(rc, cloneSampleMaxBytes+1))
	if err != nil || int64(len(data)) > cloneSampleMaxBytes {
		return nil, "", refusedErr("audioInvalid")
	}
	facts, err := probeAudioFacts(data, in.Mime)
	if err != nil || facts.Seconds > cloneSampleMaxSeconds {
		return nil, "", refusedErr("audioInvalid")
	}
	return data, "sample." + ext, nil
}

func (m *Media) generateAudio(ctx context.Context, r *Record, account intAccount, stop *intStop) {
	id := r.id()
	switch r.Ask.Kind {
	case "speakers":
		body, verr := prepareSpeakers(account.Model, r.Ask.Speakers.Speakers, r.Ask.Speakers.Segments, string(r.Ask.Speakers.Format))
		if verr != nil {
			m.failed(ctx, id, verr.Outcome)
			return
		}
		m.follow(ctx, id, account, "/audio/speech/speakers", body, stop)
	case "voiceDesign":
		body, verr := prepareDesign(account.Model, r.Ask.VoiceDesign.Text, r.Ask.VoiceDesign.Instruction, string(r.Ask.VoiceDesign.Format))
		if verr != nil {
			m.failed(ctx, id, verr.Outcome)
			return
		}
		m.follow(ctx, id, account, "/audio/voice/generations", body, stop)
	case "clone":
		if r.Input == nil {
			m.failed(ctx, id, outcomeNotSubmitted)
			return
		}
		data, name, err := m.cloneSample(ctx, *r.Input)
		if err != nil {
			m.failed(ctx, id, outcomeNotSubmitted)
			return
		}
		voice, verr := m.moss.forAccount(account).CloneVoice(ctx, account.Key, data, name, r.Ask.Clone.Name, stop)
		if verr != nil {
			if !stop.Aborted() {
				m.failed(ctx, id, verr.Outcome)
			}
			return
		}
		// Once cloned, record the voice regardless of concurrent cancellation.
		_, _ = m.change(ctx, id, []Phase{PhaseGenerating, PhaseCanceled, PhaseUnknown}, func(rec *Record) {
			res := protocol.NewMediaAudioResultClone(voice)
			rec.Made = &res
			rec.Phase = PhaseReady
			rec.Problem = ""
		})
	case "transcription":
		if r.Input == nil {
			m.failed(ctx, id, outcomeNotSubmitted)
			return
		}
		fileID, outcome := m.upload(ctx, id, *r.Input, account, stop)
		if outcome != "" {
			m.failed(ctx, id, outcome)
			return
		}
		body, verr := prepareTranscription(account.Model, fileID, r.Ask.Transcription.Diarize, derefKeyterms(r.Ask.Transcription.Keyterms))
		if verr != nil {
			m.failed(ctx, id, verr.Outcome)
			return
		}
		if stop.Aborted() {
			return
		}
		if r.Ask.Transcription.Streaming != nil && *r.Ask.Transcription.Streaming {
			m.receiveTranscript(ctx, id, account, body, stop)
		} else {
			m.follow(ctx, id, account, "/audio/transcriptions", body, stop)
		}
	default:
		m.failed(ctx, id, outcomeUnknown)
	}
}

func (m *Media) receiveTranscript(ctx context.Context, id string, account intAccount, body mossBody, stop *intStop) {
	var (
		text     strings.Builder
		segments []protocol.MediaAudioSegment
		seen     = make(map[int64]struct{})
		usage    *protocol.MediaAudioUsage
		savedAt  time.Time
		dirty    bool
	)
	serr := m.moss.forAccount(account).TranscriptionStream(ctx, account.Key, body, stop, func(ev transcriptionVendorEvent) error {
		switch ev.Kind {
		case "task_created":
			m.recordRemoteTask(ctx, id, ev.TaskID)
		case "delta":
			text.WriteString(ev.Delta)
			dirty = true
			if savedAt.IsZero() || time.Since(savedAt) >= transcriptCheckpoint {
				m.saveTranscript(ctx, id, text.String(), segments, usage, false)
				savedAt = time.Now()
				dirty = false
			}
		case "segment":
			if _, dup := seen[ev.Index]; dup {
				return errors.New("duplicate segment index")
			}
			seen[ev.Index] = struct{}{}
			if ev.Segment != nil {
				segments = append(segments, *ev.Segment)
			}
			if ev.Usage != nil {
				usage = ev.Usage
			}
			m.saveTranscript(ctx, id, text.String(), segments, usage, false)
			savedAt = time.Now()
			dirty = false
		case "done":
			text.Reset()
			text.WriteString(ev.Text)
			if ev.Usage != nil {
				usage = ev.Usage
			}
			m.saveTranscript(ctx, id, text.String(), segments, usage, true)
			dirty = false
		}
		return nil
	})
	if dirty {
		m.saveTranscript(ctx, id, text.String(), segments, usage, false)
	}
	if serr == nil || serr.Stopped {
		return
	}
	if serr.Vendor != nil {
		m.failed(ctx, id, serr.Vendor.Outcome)
	} else {
		m.failed(ctx, id, outcomeUnknown)
	}
}

func (m *Media) saveTranscript(ctx context.Context, id, text string, segments []protocol.MediaAudioSegment, usage *protocol.MediaAudioUsage, complete bool) {
	segsCopy := make([]protocol.MediaAudioSegment, len(segments))
	copy(segsCopy, segments)
	apply := func(rec *Record) {
		res := protocol.NewMediaAudioResultTranscription(text, segsCopy)
		rec.Made = &res
		if usage != nil {
			rec.Usage = &RecordUsage{Audio: usage}
		}
	}
	if !complete {
		_, _ = m.change(ctx, id, []Phase{PhaseGenerating, PhaseCanceled, PhaseUnknown}, apply)
		return
	}
	moved, _ := m.change(ctx, id, []Phase{PhaseGenerating}, func(rec *Record) {
		apply(rec)
		rec.Phase = PhaseReady
		rec.Problem = ""
	})
	if !moved {
		_, _ = m.change(ctx, id, []Phase{PhaseCanceled, PhaseUnknown}, apply)
	}
}

func (m *Media) tidyAudio(ctx context.Context, id string) {
	m.cleaningMu.Lock()
	defer m.cleaningMu.Unlock()
	r, err := m.found(ctx, id)
	if err != nil {
		return
	}
	ended := r.Phase == PhaseReady || r.Phase == PhaseFailed || (r.Phase == PhaseCanceled && r.RemoteTask == nil)
	if !ended {
		return
	}
	for _, f := range r.Remote {
		if f.unresolved() {
			return
		}
	}
	pending := mediaMessage("audioCleanupPending")
	cleanErr := m.removeRemote(ctx, id)
	if cleanErr == nil && r.Input != nil && r.Made == nil {
		cleanErr = m.host.ReleaseInputPins(ctx, id)
	}
	var nextProblem string
	if cleanErr == nil {
		if r.Problem != pending {
			return
		}
		nextProblem = ""
	} else {
		slog.Warn("media cleanup is pending", "media_id", id, "error", cleanErr)
		nextProblem = pending
	}
	_, _ = m.change(ctx, id, []Phase{PhaseReady, PhaseFailed, PhaseCanceled}, func(rec *Record) {
		rec.Problem = nextProblem
	})
}

func (m *Media) audioJob(ctx context.Context, id string) (Record, *protocol.ApiError) {
	r, err := m.found(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if !r.Ask.isAudio() {
		return Record{}, refusedErr("audioInvalid")
	}
	return r, nil
}

// AudioResume resumes polling an Unknown or Canceled async audio job.
func (m *Media) AudioResume(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	r, err := m.audioJob(ctx, id)
	if err != nil {
		return protocol.MediaAudioJob{}, err
	}
	updated, err := m.resumed(ctx, r)
	if err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return shownAudioJob(&updated)
}

func (m *Media) cleanableAudio(ctx context.Context, id string) (Record, *protocol.ApiError) {
	r, err := m.audioJob(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if r.Phase != PhaseReady && r.Phase != PhaseFailed {
		return Record{}, refusedErr("busy")
	}
	return r, nil
}

// PreviewAudioCleanup previews remote file cleanup for a settled audio job.
func (m *Media) PreviewAudioCleanup(ctx context.Context, id string) (protocol.Preview, *protocol.ApiError) {
	r, err := m.cleanableAudio(ctx, id)
	if err != nil {
		return protocol.Preview{}, err
	}
	kept := 0
	for _, f := range r.Remote {
		if f.kept() {
			kept++
		}
	}
	if kept == 0 {
		return protocol.Preview{Does: []string{}}, nil
	}
	return protocol.Preview{Does: []string{fmt.Sprintf("Delete %d remote uploaded file(s) from %s", kept, r.Connection)}}, nil
}

// AudioCleanup runs remote file cleanup on a settled audio job.
func (m *Media) AudioCleanup(ctx context.Context, id string) (protocol.MediaAudioJob, *protocol.ApiError) {
	if _, err := m.cleanableAudio(ctx, id); err != nil {
		return protocol.MediaAudioJob{}, err
	}
	m.tidyAudio(ctx, id)
	r, err := m.found(ctx, id)
	if err != nil {
		return protocol.MediaAudioJob{}, err
	}
	return shownAudioJob(&r)
}
