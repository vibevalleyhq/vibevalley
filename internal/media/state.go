package media

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"vibevalley.dev/vibevalley/internal/protocol"
)

// Phase is the 11-state internal media job phase machine.
type Phase string

const (
	PhaseAuthorized     Phase = "authorized"
	PhaseQueued         Phase = "queued"
	PhaseUploading      Phase = "uploading"
	PhaseGenerating     Phase = "generating"
	PhaseDownloading    Phase = "downloading"
	PhaseReady          Phase = "ready"
	PhaseIncomplete     Phase = "incomplete"
	PhaseFailed         Phase = "failed"
	PhaseUnknown        Phase = "unknown"
	PhaseCanceled       Phase = "canceled"
	PhaseDownloadFailed Phase = "download_failed"
)

var (
	// AllPhases lists all 11 states in the media job state machine.
	AllPhases = []Phase{
		PhaseAuthorized,
		PhaseQueued,
		PhaseUploading,
		PhaseGenerating,
		PhaseDownloading,
		PhaseReady,
		PhaseIncomplete,
		PhaseFailed,
		PhaseUnknown,
		PhaseCanceled,
		PhaseDownloadFailed,
	}
	// EndedPhases lists the 6 terminal/settled states.
	EndedPhases = []Phase{
		PhaseReady,
		PhaseIncomplete,
		PhaseFailed,
		PhaseUnknown,
		PhaseCanceled,
		PhaseDownloadFailed,
	}
	// ActivePhases lists the 5 active phases in the media job state machine.
	ActivePhases = []Phase{
		PhaseAuthorized,
		PhaseQueued,
		PhaseUploading,
		PhaseGenerating,
		PhaseDownloading,
	}
	// ActivePhaseStrings lists the 5 active phases counted toward the 8-job admission cap.
	ActivePhaseStrings = []string{"queued", "generating", "downloading", "authorized", "uploading"}
	// WaitingPhaseStrings lists the phases picked up by the scheduler.
	WaitingPhaseStrings = []string{"queued", "generating", "downloading"}
)

// IsActive reports whether p is one of the 5 in-flight phases.
func IsActive(p Phase) bool {
	switch p {
	case PhaseAuthorized, PhaseQueued, PhaseUploading, PhaseGenerating, PhaseDownloading:
		return true
	default:
		return false
	}
}

// Shown projects the 11-state Phase to the public 8-state protocol.MediaPhase.
func (p Phase) Shown() protocol.MediaPhase {
	switch p {
	case PhaseAuthorized, PhaseQueued:
		return protocol.MediaPhaseQueued
	case PhaseUploading, PhaseGenerating:
		return protocol.MediaPhaseGenerating
	case PhaseDownloading:
		return protocol.MediaPhaseDownloading
	case PhaseReady, PhaseIncomplete:
		return protocol.MediaPhaseReady
	case PhaseFailed:
		return protocol.MediaPhaseFailed
	case PhaseUnknown:
		return protocol.MediaPhaseUnknown
	case PhaseCanceled:
		return protocol.MediaPhaseCanceled
	case PhaseDownloadFailed:
		return protocol.MediaPhaseDownloadFailed
	default:
		return protocol.MediaPhaseUnknown
	}
}

// Understanding projects the 11-state Phase to protocol.MediaUnderstandingPhase.
func (p Phase) Understanding() protocol.MediaUnderstandingPhase {
	switch p {
	case PhaseAuthorized:
		return protocol.MediaUnderstandingPhaseAuthorized
	case PhaseQueued:
		return protocol.MediaUnderstandingPhaseQueued
	case PhaseUploading:
		return protocol.MediaUnderstandingPhaseUploading
	case PhaseGenerating, PhaseDownloading:
		return protocol.MediaUnderstandingPhaseGenerating
	case PhaseReady:
		return protocol.MediaUnderstandingPhaseReady
	case PhaseIncomplete:
		return protocol.MediaUnderstandingPhaseIncomplete
	case PhaseFailed, PhaseDownloadFailed:
		return protocol.MediaUnderstandingPhaseFailed
	case PhaseUnknown:
		return protocol.MediaUnderstandingPhaseUnknown
	case PhaseCanceled:
		return protocol.MediaUnderstandingPhaseCanceled
	default:
		return protocol.MediaUnderstandingPhaseUnknown
	}
}

func idOK(id string) bool {
	if len(id) < 1 || len(id) > 80 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		isAlphaNum := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
		if !isAlphaNum && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// RemoteState tracks the lifecycle of a file uploaded to the vendor.
type RemoteState string

const (
	RemoteStateUploading RemoteState = "uploading"
	RemoteStateReady     RemoteState = "ready"
	RemoteStateRejected  RemoteState = "rejected"
	RemoteStateUnknown   RemoteState = "unknown"
	RemoteStateDeleted   RemoteState = "deleted"
)

// RemoteFile tracks a vendor-uploaded input file so cleanup can delete it reliably.
type RemoteFile struct {
	Input    string      `json:"input"`
	Filename string      `json:"filename"`
	State    RemoteState `json:"state"`
	RemoteID *string     `json:"remoteId,omitempty"`
}

func (f RemoteFile) kept() bool {
	return f.RemoteID != nil && f.State != RemoteStateDeleted
}

func (f RemoteFile) unresolved() bool {
	return f.RemoteID == nil && (f.State == RemoteStateUploading || f.State == RemoteStateUnknown)
}

// Ask is the tagged union of all 7 media request kinds persisted inside Record.
type Ask struct {
	Kind          string                              `json:"kind"`
	Image         *protocol.MediaImageRequest         `json:"-"`
	Speech        *protocol.MediaSpeechRequest        `json:"-"`
	Speakers      *protocol.MediaSpeakersRequest      `json:"-"`
	VoiceDesign   *protocol.MediaVoiceDesignRequest   `json:"-"`
	Clone         *protocol.MediaCloneRequest         `json:"-"`
	Transcription *protocol.MediaTranscriptionRequest `json:"-"`
	Understanding *protocol.MediaUnderstandingRequest `json:"-"`
}

type wireAsk struct {
	Kind    string          `json:"kind"`
	Request json.RawMessage `json:"request"`
}

func (a Ask) MarshalJSON() ([]byte, error) {
	var req any
	switch a.Kind {
	case "image":
		req = a.Image
	case "speech":
		req = a.Speech
	case "speakers":
		req = a.Speakers
	case "voiceDesign":
		req = a.VoiceDesign
	case "clone":
		req = a.Clone
	case "transcription":
		req = a.Transcription
	case "understanding":
		req = a.Understanding
	default:
		return nil, fmt.Errorf("unknown ask kind %q", a.Kind)
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	return json.Marshal(wireAsk{Kind: a.Kind, Request: raw})
}

func (a *Ask) UnmarshalJSON(data []byte) error {
	var w wireAsk
	if err := json.Unmarshal(data, &w); err != nil {
		return err
	}
	a.Kind = w.Kind
	switch w.Kind {
	case "image":
		var v protocol.MediaImageRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Image = &v
	case "speech":
		var v protocol.MediaSpeechRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Speech = &v
	case "speakers":
		var v protocol.MediaSpeakersRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Speakers = &v
	case "voiceDesign":
		var v protocol.MediaVoiceDesignRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.VoiceDesign = &v
	case "clone":
		var v protocol.MediaCloneRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Clone = &v
	case "transcription":
		var v protocol.MediaTranscriptionRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Transcription = &v
	case "understanding":
		var v protocol.MediaUnderstandingRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Understanding = &v
	default:
		return fmt.Errorf("unknown ask kind %q", w.Kind)
	}
	return nil
}

func (a Ask) equal(other Ask) bool {
	if a.Kind != other.Kind {
		return false
	}
	b1, err1 := json.Marshal(a)
	b2, err2 := json.Marshal(other)
	return err1 == nil && err2 == nil && bytes.Equal(b1, b2)
}

func (a Ask) id() string {
	switch a.Kind {
	case "image":
		return a.Image.Id
	case "speech":
		return a.Speech.Id
	case "speakers":
		return a.Speakers.Id
	case "voiceDesign":
		return a.VoiceDesign.Id
	case "clone":
		return a.Clone.Id
	case "transcription":
		return a.Transcription.Id
	case "understanding":
		return a.Understanding.Id
	default:
		return ""
	}
}

func (a Ask) streamed() bool {
	switch a.Kind {
	case "speech":
		return a.Speech != nil && a.Speech.Streaming != nil && *a.Speech.Streaming
	case "transcription":
		return a.Transcription != nil && a.Transcription.Streaming != nil && *a.Transcription.Streaming
	default:
		return false
	}
}

func (a Ask) taskKind() (TaskKind, bool) {
	switch a.Kind {
	case "speech", "speakers":
		return TaskKindSpeech, true
	case "voiceDesign":
		return TaskKindVoiceGeneration, true
	case "transcription":
		return TaskKindTranscription, true
	default:
		return "", false
	}
}

func (a Ask) audioFormat() (protocol.MediaAudioFormat, bool) {
	switch a.Kind {
	case "speech":
		return a.Speech.Format, true
	case "speakers":
		return a.Speakers.Format, true
	case "voiceDesign":
		return a.VoiceDesign.Format, true
	default:
		return "", false
	}
}

func (a Ask) isAudio() bool {
	return a.Kind == "speakers" || a.Kind == "voiceDesign" || a.Kind == "clone" || a.Kind == "transcription"
}

func (a Ask) libraryJobKind() (protocol.JobKind, bool) {
	switch a.Kind {
	case "image":
		return protocol.JobKindImage, true
	case "speech":
		return protocol.JobKindSpeech, true
	case "speakers":
		return protocol.JobKindSpeakers, true
	case "voiceDesign":
		return protocol.JobKindVoiceDesign, true
	case "clone":
		return protocol.JobKindClone, true
	case "transcription":
		return protocol.JobKindTranscription, true
	default:
		return "", false
	}
}

type phaseWords struct {
	rejected       string
	unknown        string
	paused         string
	noResume       string
	accountChanged string
}

func (a Ask) words() phaseWords {
	switch a.Kind {
	case "image":
		return phaseWords{
			rejected:       "rejected",
			unknown:        "unknown",
			paused:         "unknown",
			noResume:       "noDownload",
			accountChanged: "remoteAccountChanged",
		}
	case "speech":
		return phaseWords{
			rejected:       "speechRejected",
			unknown:        "speechUnknown",
			paused:         "speechPollPaused",
			noResume:       "speechNoResume",
			accountChanged: "remoteAccountChanged",
		}
	case "understanding":
		return phaseWords{
			rejected:       "understandingRejected",
			unknown:        "understandingUnknown",
			paused:         "understandingUnknown",
			noResume:       "noDownload",
			accountChanged: "consentChanged",
		}
	default:
		return phaseWords{
			rejected:       "audioRejected",
			unknown:        "audioUnknown",
			paused:         "audioPollingPaused",
			noResume:       "audioPollingPaused",
			accountChanged: "audioAccountChanged",
		}
	}
}

// RecordUsage holds either image or audio usage inside a persisted Record.
type RecordUsage struct {
	Image *protocol.MediaImageUsage `json:"image,omitempty"`
	Audio *protocol.MediaAudioUsage `json:"audio,omitempty"`
}

// Record is the persisted internal state of any media job.
type Record struct {
	Ask           Ask                                       `json:"ask"`
	Source        protocol.MediaSource                      `json:"source"`
	Model         string                                    `json:"model"`
	Connection    string                                    `json:"connection"`
	Revision      int64                                     `json:"revision"`
	Fingerprint   string                                    `json:"fingerprint"`
	Phase         Phase                                     `json:"phase"`
	Problem       string                                    `json:"problem"`
	RemoteTask    *string                                   `json:"remoteTask,omitempty"`
	URL           *string                                   `json:"url,omitempty"`
	Usage         *RecordUsage                              `json:"usage,omitempty"`
	Metadata      *protocol.MediaAudioMetadata              `json:"metadata,omitempty"`
	ResultFormat  *protocol.MediaAudioFormat                `json:"resultFormat,omitempty"`
	ContentType   *string                                   `json:"contentType,omitempty"`
	Attachment    *protocol.Attachment                      `json:"attachment,omitempty"`
	ResultInput   *protocol.MediaInputReference             `json:"resultInput,omitempty"`
	Released      bool                                      `json:"released"`
	Input         *protocol.MediaInputReference             `json:"input,omitempty"`
	Inputs        []protocol.MediaInputReference            `json:"inputs,omitempty"`
	PreviewInput  *string                                   `json:"previewInput,omitempty"`
	Made          *protocol.MediaAudioResult                `json:"made,omitempty"`
	Understood    *protocol.MediaUnderstandingResult        `json:"understood,omitempty"`
	Authorization *protocol.MediaUnderstandingAuthorization `json:"authorization,omitempty"`
	Remote        []RemoteFile                              `json:"remote,omitempty"`
	Cleanup       *protocol.MediaCleanup                    `json:"cleanup,omitempty"`
	CreatedAt     int64                                     `json:"createdAt"`
	UpdatedAt     int64                                     `json:"updatedAt"`
}

func newRecord(ask Ask, source protocol.MediaSource, connection string, revision int64, model, fingerprint string, at int64) Record {
	return Record{
		Ask:         ask,
		Source:      source,
		Model:       model,
		Connection:  connection,
		Revision:    revision,
		Fingerprint: fingerprint,
		Phase:       PhaseQueued,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
}

func (r *Record) id() string {
	return r.Ask.id()
}

func (r *Record) isSchedulable() bool {
	switch r.Phase {
	case PhaseQueued, PhaseDownloading:
		return true
	case PhaseGenerating:
		return r.RemoteTask != nil
	default:
		return false
	}
}

func (r *Record) initialWorkPhase() Phase {
	if r.Ask.Kind == "understanding" {
		return PhaseUploading
	}
	return PhaseGenerating
}

func (r *Record) canRetryDownload() bool {
	return !r.Released && r.URL != nil && (r.Phase == PhaseDownloadFailed || r.Phase == PhaseCanceled)
}

func (r *Record) canResume() bool {
	_, hasTask := r.Ask.taskKind()
	return hasTask &&
		!r.Released &&
		!r.Ask.streamed() &&
		r.RemoteTask != nil &&
		(r.Phase == PhaseUnknown || r.Phase == PhaseCanceled) &&
		r.URL == nil &&
		r.Made == nil
}

func (r *Record) releasable() bool {
	return r.Ask.Kind != "image" && r.Ask.Kind != "understanding"
}

func (r *Record) canRelease() bool {
	return r.releasable() && !IsActive(r.Phase) && !r.Released
}

func (r *Record) canCleanupAudio() bool {
	if r.Phase != PhaseReady && r.Phase != PhaseFailed {
		return false
	}
	for _, f := range r.Remote {
		if f.kept() {
			return true
		}
	}
	return false
}

func (r *Record) phaseText() string {
	return string(r.Phase.Shown())
}

func (r *Record) audioView() (*protocol.MediaAudioJob, bool) {
	if !r.Ask.isAudio() {
		return nil, false
	}
	var (
		kind   protocol.MediaAudioJobKind
		prompt string
	)
	switch r.Ask.Kind {
	case "speakers":
		kind = protocol.MediaAudioJobKindSpeakers
		lines := make([]string, 0, len(r.Ask.Speakers.Segments))
		for _, s := range r.Ask.Speakers.Segments {
			lines = append(lines, fmt.Sprintf("%s: %s", s.Speaker, s.Text))
		}
		prompt = strings.Join(lines, "\n")
	case "voiceDesign":
		kind = protocol.MediaAudioJobKindVoiceDesign
		prompt = r.Ask.VoiceDesign.Text
	case "clone":
		kind = protocol.MediaAudioJobKindClone
		if r.Ask.Clone.Name != nil && strings.TrimSpace(*r.Ask.Clone.Name) != "" {
			prompt = *r.Ask.Clone.Name
		} else if r.Input != nil {
			prompt = r.Input.Name
		}
	case "transcription":
		kind = protocol.MediaAudioJobKindTranscription
		if r.Input != nil {
			prompt = r.Input.Name
		}
	}
	var usage *protocol.MediaAudioUsage
	if r.Usage != nil {
		usage = r.Usage.Audio
	}
	fmtPtr := r.ResultFormat
	if fmtPtr == nil {
		if af, ok := r.Ask.audioFormat(); ok {
			afCopy := af
			fmtPtr = &afCopy
		}
	}
	job := &protocol.MediaAudioJob{
		Kind:                 kind,
		Id:                   r.id(),
		Prompt:               prompt,
		Model:                r.Model,
		Connection:           r.Connection,
		Revision:             r.Revision,
		Source:               r.Source,
		Phase:                r.Phase.Shown(),
		PhaseText:            r.phaseText(),
		Problem:              r.Problem,
		Format:               fmtPtr,
		ContentType:          r.ContentType,
		Metadata:             r.Metadata,
		Usage:                usage,
		Input:                r.Input,
		ResultInput:          r.ResultInput,
		Attachment:           r.Attachment,
		PreviewInput:         r.PreviewInput,
		Result:               r.Made,
		CanCancel:            IsActive(r.Phase),
		CanRetryDownload:     r.canRetryDownload(),
		CanResume:            r.canResume(),
		CanCleanup:           r.canCleanupAudio(),
		CanRelease:           r.canRelease(),
		CreatedAt:            r.CreatedAt,
		UpdatedAt:            r.UpdatedAt,
		SpeakersRequest:      r.Ask.Speakers,
		VoiceDesignRequest:   r.Ask.VoiceDesign,
		CloneRequest:         r.Ask.Clone,
		TranscriptionRequest: r.Ask.Transcription,
	}
	return job, true
}

func (r *Record) understandingView() protocol.MediaUnderstandingJob {
	cleanup := protocol.MediaCleanupPending
	if r.Cleanup != nil {
		cleanup = *r.Cleanup
	}
	var auth *protocol.MediaUnderstandingAuthorization
	if r.Authorization != nil {
		cp := *r.Authorization
		auth = &cp
	}
	inputs := protocol.NonNilSlice(r.Inputs)
	up := r.Phase.Understanding()
	return protocol.MediaUnderstandingJob{
		Kind:             protocol.MediaUnderstandingJobKindUnderstanding,
		Id:               r.Ask.Understanding.Id,
		Prompt:           r.Ask.Understanding.Prompt,
		Inputs:           inputs,
		Model:            r.Model,
		Connection:       r.Connection,
		Revision:         r.Revision,
		Source:           r.Source,
		Authorization:    auth,
		Phase:            up,
		PhaseText:        string(up),
		Problem:          r.Problem,
		Result:           r.Understood,
		Cleanup:          cleanup,
		CleanupText:      string(cleanup),
		CanCancel:        IsActive(r.Phase),
		CanCleanup:       !IsActive(r.Phase) && (cleanup == protocol.MediaCleanupPending || cleanup == protocol.MediaCleanupBlocked),
		CanRetryDownload: protocol.LitFalse{},
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

func (r *Record) imageView() protocol.MediaImageJob {
	var usage *protocol.MediaImageUsage
	if r.Usage != nil {
		usage = r.Usage.Image
	}
	return protocol.MediaImageJob{
		Kind:             protocol.MediaImageJobKindImage,
		Id:               r.Ask.Image.Id,
		Prompt:           r.Ask.Image.Prompt,
		Model:            r.Model,
		Connection:       r.Connection,
		Revision:         r.Revision,
		Source:           r.Source,
		Usage:            usage,
		Phase:            r.Phase.Shown(),
		PhaseText:        r.phaseText(),
		Problem:          r.Problem,
		Attachment:       r.Attachment,
		CanCancel:        IsActive(r.Phase),
		CanRetryDownload: r.canRetryDownload(),
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

func (r *Record) speechView() protocol.MediaSpeechJob {
	fmtVal := r.Ask.Speech.Format
	if r.ResultFormat != nil {
		fmtVal = *r.ResultFormat
	}
	var usage *protocol.MediaAudioUsage
	if r.Usage != nil {
		usage = r.Usage.Audio
	}
	canResume := r.canResume()
	return protocol.MediaSpeechJob{
		Kind:             protocol.MediaSpeechJobKindSpeech,
		Id:               r.Ask.Speech.Id,
		Prompt:           r.Ask.Speech.Text,
		Model:            r.Model,
		Connection:       r.Connection,
		Revision:         r.Revision,
		Source:           r.Source,
		Voice:            r.Ask.Speech.Voice,
		Format:           fmtVal,
		ContentType:      r.ContentType,
		Metadata:         r.Metadata,
		Usage:            usage,
		CanResume:        &canResume,
		CanRelease:       r.canRelease(),
		Phase:            r.Phase.Shown(),
		PhaseText:        r.phaseText(),
		Problem:          r.Problem,
		Attachment:       r.Attachment,
		ResultInput:      r.ResultInput,
		CanCancel:        IsActive(r.Phase),
		CanRetryDownload: r.canRetryDownload(),
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

// View projects the internal Record directly to a public protocol.MediaJob without JSON round-trips.
func (r *Record) View() protocol.MediaJob {
	switch r.Ask.Kind {
	case "image":
		return protocol.NewMediaJobImage(r.imageView())
	case "speech":
		return protocol.NewMediaJobSpeech(r.speechView())
	case "understanding":
		return protocol.NewMediaJobUnderstanding(r.understandingView())
	default:
		v, _ := r.audioView()
		if v == nil {
			return protocol.MediaJob{}
		}
		return protocol.NewMediaJobAudio(*v)
	}
}

func (r *Record) toRow() (protocol.MediaJobRow, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return protocol.MediaJobRow{}, protocol.NewApiError(protocol.BizCodeInternalError, fmt.Sprintf("media job storage: %v", err))
	}
	return protocol.MediaJobRow{
		Id:        r.id(),
		Kind:      r.Ask.Kind,
		Phase:     string(r.Phase),
		Data:      string(raw),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}, nil
}

func decodeRow(row protocol.MediaJobRow) (Record, error) {
	var r Record
	if err := json.Unmarshal([]byte(row.Data), &r); err != nil {
		return Record{}, protocol.NewApiError(protocol.BizCodeInternalError, fmt.Sprintf("media job storage: %v", err))
	}
	return r, nil
}

func decodeRows(rows []protocol.MediaJobRow) ([]Record, error) {
	out := make([]Record, 0, len(rows))
	for _, row := range rows {
		r, err := decodeRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

func imageAnnouncement(r *Record) (*MediaAnnouncement, bool) {
	if r.Ask.Kind != "image" || r.Phase != PhaseReady || r.Source.Kind != protocol.MediaSourceKindOrchestrator || r.Attachment == nil {
		return nil, false
	}
	runes := []rune(r.Ask.Image.Prompt)
	if len(runes) > 80 {
		runes = runes[:80]
	}
	return &MediaAnnouncement{
		From:        r.Source.Agent,
		Channel:     r.Source.Channel,
		Text:        fmt.Sprintf("Generated image: %s", string(runes)),
		Attachments: []string{r.Attachment.Id},
		SendKey:     "media:" + r.id(),
	}, true
}

func (r *Record) generatedLibraryEntry() *protocol.MediaGeneratedLibraryRecord {
	if r.Phase != PhaseReady || r.Attachment == nil {
		return nil
	}
	jk, ok := r.Ask.libraryJobKind()
	if !ok {
		return nil
	}
	return &protocol.MediaGeneratedLibraryRecord{
		AttachmentID: r.Attachment.Id,
		Origin:       protocol.LibraryOriginGenerated(r.id(), jk),
	}
}

type heldWork struct {
	account Account
	body    *MossBody
}
