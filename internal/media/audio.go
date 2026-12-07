package media

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"
	"unicode/utf8"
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

func shownAudioJob(r *Record) (MediaAudioJob, error) {
	v, ok := r.audioView()
	if !ok || v == nil {
		return MediaAudioJob{}, refusedErr("missing")
	}
	return *v, nil
}

// Speakers starts or returns an idempotent multi-speaker dialogue job.
func (m *Media) Speakers(ctx context.Context, req MediaSpeakersRequest, source MediaSource) (MediaAudioJob, error) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "speakers", Speakers: &cp}, source)
}

// VoiceDesign starts or returns an idempotent synthetic voice design job.
func (m *Media) VoiceDesign(ctx context.Context, req MediaVoiceDesignRequest, source MediaSource) (MediaAudioJob, error) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "voiceDesign", VoiceDesign: &cp}, source)
}

// CloneVoice starts or returns an idempotent voice cloning job (user-only).
func (m *Media) CloneVoice(ctx context.Context, req MediaCloneRequest) (MediaAudioJob, error) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "clone", Clone: &cp}, UserSource())
}

// Transcription starts or returns an idempotent batch or streaming transcription job (user-only).
func (m *Media) Transcription(ctx context.Context, req MediaTranscriptionRequest) (MediaAudioJob, error) {
	cp := req
	return m.admitAudio(ctx, Ask{Kind: "transcription", Transcription: &cp}, UserSource())
}

func (m *Media) admitAudio(ctx context.Context, ask Ask, source MediaSource) (MediaAudioJob, error) {
	if err := m.openForWork(); err != nil {
		return MediaAudioJob{}, err
	}
	if !idOK(ask.id()) {
		return MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if source.Kind == "orchestrator" && (source.Agent == "" || source.Channel == "") {
		return MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if old, err := m.known(ctx, ask, func(o *Record) bool { return o.Source == source }); err != nil {
		return MediaAudioJob{}, err
	} else if old != nil {
		return shownAudioJob(old)
	}

	var (
		account    Account
		connection string
		revision   int64
		err        error
	)
	switch ask.Kind {
	case "speakers":
		account, err = m.bound(ProviderSceneSpeakers)
		connection, revision = ask.Speakers.Connection, ask.Speakers.Revision
	case "voiceDesign":
		account, err = m.bound(ProviderSceneVoiceDesign)
		connection, revision = ask.VoiceDesign.Connection, ask.VoiceDesign.Revision
	case "transcription":
		account, err = m.bound(ProviderSceneTranscription)
		connection, revision = ask.Transcription.Connection, ask.Transcription.Revision
	case "clone":
		var ok bool
		account, ok = m.onConnection(ask.Clone.Connection)
		if !ok {
			return MediaAudioJob{}, refusedErr("audioAccountChanged")
		}
		connection, revision = ask.Clone.Connection, ask.Clone.Revision
	default:
		return MediaAudioJob{}, refusedErr("audioInvalid")
	}
	if err != nil {
		return MediaAudioJob{}, err
	}
	if account.Connection != connection || account.Revision != revision {
		return MediaAudioJob{}, refusedErr("audioAccountChanged")
	}

	var inputRef *MediaInputReference
	switch ask.Kind {
	case "speakers":
		if _, verr := PrepareSpeakers(account.Model, ask.Speakers.Speakers, ask.Speakers.Segments, string(ask.Speakers.Format)); verr != nil {
			return MediaAudioJob{}, refusedErr("audioInvalid")
		}
	case "voiceDesign":
		if _, verr := PrepareDesign(account.Model, ask.VoiceDesign.Text, ask.VoiceDesign.Instruction, string(ask.VoiceDesign.Format)); verr != nil {
			return MediaAudioJob{}, refusedErr("audioInvalid")
		}
	case "clone":
		if ask.Clone.Name != nil {
			n := utf8.RuneCountInString(*ask.Clone.Name)
			if n < 1 || n > 1000 {
				return MediaAudioJob{}, refusedErr("audioInvalid")
			}
		}
		ref, err := m.audioInput(ctx, ask.Clone.Input)
		if err != nil {
			return MediaAudioJob{}, err
		}
		if _, _, err := m.cloneSample(ctx, ref); err != nil {
			return MediaAudioJob{}, err
		}
		inputRef = &ref
	case "transcription":
		ref, err := m.audioInput(ctx, ask.Transcription.Input)
		if err != nil {
			return MediaAudioJob{}, err
		}
		body, verr := PrepareTranscription(account.Model, "file", ask.Transcription.Diarize, ask.Transcription.Keyterms)
		if verr != nil {
			return MediaAudioJob{}, refusedErr("audioInvalid")
		}
		if ask.Transcription.Streaming != nil && *ask.Transcription.Streaming && !StreamsTranscripts(body) {
			return MediaAudioJob{}, refusedErr("audioInvalid")
		}
		inputRef = &ref
	}

	rec := newRecord(ask, source, account.Connection, account.Revision, account.Model, account.Fingerprint, m.host.Now())
	rec.Input = inputRef
	out, err := m.admit(ctx, rec, &heldWork{account: account})
	if err != nil {
		return MediaAudioJob{}, err
	}
	return shownAudioJob(&out)
}

func (m *Media) audioInput(ctx context.Context, id string) (MediaInputReference, error) {
	in, err := m.host.GetInput(ctx, id)
	if err != nil {
		return MediaInputReference{}, refusedErr("audioInvalid")
	}
	if in.Kind != MediaInputKindAudio || in.Phase != MediaInputPhaseReady || in.Hash == nil {
		return MediaInputReference{}, refusedErr("audioInvalid")
	}
	return MediaInputReference{
		ID:   in.ID,
		Kind: in.Kind,
		Name: in.Name,
		Mime: in.Mime,
		Size: in.Size,
		Hash: *in.Hash,
	}, nil
}

func (m *Media) cloneSample(ctx context.Context, in MediaInputReference) ([]byte, string, error) {
	ext, ok := sampleFormatForMime(in.Mime)
	if !ok || in.Size > cloneSampleMaxBytes {
		return nil, "", refusedErr("audioInvalid")
	}
	content, err := m.host.InputContent(ctx, in.ID)
	if err != nil {
		return nil, "", refusedErr("audioInvalid")
	}
	data, err := os.ReadFile(content.Path)
	if err != nil {
		return nil, "", refusedErr("audioInvalid")
	}
	facts, err := ProbeAudioFacts(data, in.Mime)
	if err != nil || facts.Seconds > cloneSampleMaxSeconds {
		return nil, "", refusedErr("audioInvalid")
	}
	return data, "sample." + ext, nil
}

func (m *Media) generateAudio(ctx context.Context, r *Record, account Account, stop *Stop) {
	id := r.id()
	switch r.Ask.Kind {
	case "speakers":
		body, verr := PrepareSpeakers(account.Model, r.Ask.Speakers.Speakers, r.Ask.Speakers.Segments, string(r.Ask.Speakers.Format))
		if verr != nil {
			m.failed(ctx, id, verr.Outcome)
			return
		}
		m.follow(ctx, id, account.Key, "/audio/speech/speakers", body, stop)
	case "voiceDesign":
		body, verr := PrepareDesign(account.Model, r.Ask.VoiceDesign.Text, r.Ask.VoiceDesign.Instruction, string(r.Ask.VoiceDesign.Format))
		if verr != nil {
			m.failed(ctx, id, verr.Outcome)
			return
		}
		m.follow(ctx, id, account.Key, "/audio/voice/generations", body, stop)
	case "clone":
		if r.Input == nil {
			m.failed(ctx, id, OutcomeNotSubmitted)
			return
		}
		data, name, err := m.cloneSample(ctx, *r.Input)
		if err != nil {
			m.failed(ctx, id, OutcomeNotSubmitted)
			return
		}
		voice, verr := m.moss.CloneVoice(ctx, account.Key, data, name, r.Ask.Clone.Name, stop)
		if verr != nil {
			if !stop.Aborted() {
				m.failed(ctx, id, verr.Outcome)
			}
			return
		}
		// Once cloned, record the voice regardless of concurrent cancellation.
		_, _ = m.change(ctx, id, []Phase{PhaseGenerating, PhaseCanceled, PhaseUnknown}, func(rec *Record) {
			v := voice
			rec.Made = &MediaAudioResult{Kind: "clone", Voice: &v}
			rec.Phase = PhaseReady
			rec.Problem = ""
		})
	case "transcription":
		if r.Input == nil {
			m.failed(ctx, id, OutcomeNotSubmitted)
			return
		}
		fileID, outcome := m.upload(ctx, id, *r.Input, account, stop)
		if outcome != "" {
			m.failed(ctx, id, outcome)
			return
		}
		body, verr := PrepareTranscription(account.Model, fileID, r.Ask.Transcription.Diarize, r.Ask.Transcription.Keyterms)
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
			m.follow(ctx, id, account.Key, "/audio/transcriptions", body, stop)
		}
	default:
		m.failed(ctx, id, OutcomeUnknown)
	}
}

func (m *Media) receiveTranscript(ctx context.Context, id string, account Account, body MossBody, stop *Stop) {
	var (
		text     strings.Builder
		segments []MediaAudioSegment
		seen     = make(map[int64]struct{})
		usage    *MediaAudioUsage
		savedAt  time.Time
		dirty    bool
	)
	serr := m.moss.TranscriptionStream(ctx, account.Key, body, stop, func(ev TranscriptionVendorEvent) error {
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
		m.failed(ctx, id, OutcomeUnknown)
	}
}

func (m *Media) saveTranscript(ctx context.Context, id, text string, segments []MediaAudioSegment, usage *MediaAudioUsage, complete bool) {
	segsCopy := make([]MediaAudioSegment, len(segments))
	copy(segsCopy, segments)
	apply := func(rec *Record) {
		rec.Made = &MediaAudioResult{
			Kind:     "transcription",
			Text:     text,
			Segments: segsCopy,
		}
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

func (m *Media) audioJob(ctx context.Context, id string) (Record, error) {
	r, err := m.found(ctx, id)
	if err != nil || !r.Ask.isAudio() {
		return Record{}, refusedErr("missing")
	}
	return r, nil
}

// AudioResume resumes polling an Unknown or Canceled async audio job.
func (m *Media) AudioResume(ctx context.Context, id string) (MediaAudioJob, error) {
	r, err := m.audioJob(ctx, id)
	if err != nil {
		return MediaAudioJob{}, err
	}
	updated, err := m.resumed(ctx, r)
	if err != nil {
		return MediaAudioJob{}, err
	}
	return shownAudioJob(&updated)
}

func (m *Media) cleanableAudio(ctx context.Context, id string) (Record, error) {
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
func (m *Media) PreviewAudioCleanup(ctx context.Context, id string) (Preview, error) {
	r, err := m.cleanableAudio(ctx, id)
	if err != nil {
		return Preview{}, err
	}
	kept := 0
	for _, f := range r.Remote {
		if f.kept() {
			kept++
		}
	}
	if kept == 0 {
		return Preview{Does: []string{}}, nil
	}
	return Preview{Does: []string{fmt.Sprintf("Delete %d remote uploaded file(s) from %s", kept, r.Connection)}}, nil
}

// AudioCleanup runs remote file cleanup on a settled audio job.
func (m *Media) AudioCleanup(ctx context.Context, id string) (MediaAudioJob, error) {
	if _, err := m.cleanableAudio(ctx, id); err != nil {
		return MediaAudioJob{}, err
	}
	m.tidyAudio(ctx, id)
	r, err := m.found(ctx, id)
	if err != nil {
		return MediaAudioJob{}, err
	}
	return shownAudioJob(&r)
}
