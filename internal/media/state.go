package media

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Phase is the 11-state internal media job phase machine matching crates/media/src/state.rs.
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

// Shown projects the 11-state Phase to the public 8-state MediaPhase.
func (p Phase) Shown() MediaPhase {
	switch p {
	case PhaseAuthorized, PhaseQueued:
		return MediaPhaseQueued
	case PhaseUploading, PhaseGenerating:
		return MediaPhaseGenerating
	case PhaseDownloading:
		return MediaPhaseDownloading
	case PhaseReady, PhaseIncomplete:
		return MediaPhaseReady
	case PhaseFailed:
		return MediaPhaseFailed
	case PhaseUnknown:
		return MediaPhaseUnknown
	case PhaseCanceled:
		return MediaPhaseCanceled
	case PhaseDownloadFailed:
		return MediaPhaseDownloadFailed
	default:
		return MediaPhaseUnknown
	}
}

// Understanding projects the 11-state Phase to MediaUnderstandingPhase.
func (p Phase) Understanding() MediaUnderstandingPhase {
	switch p {
	case PhaseAuthorized:
		return MediaUnderstandingPhaseAuthorized
	case PhaseQueued:
		return MediaUnderstandingPhaseQueued
	case PhaseUploading:
		return MediaUnderstandingPhaseUploading
	case PhaseGenerating, PhaseDownloading:
		return MediaUnderstandingPhaseGenerating
	case PhaseReady:
		return MediaUnderstandingPhaseReady
	case PhaseIncomplete:
		return MediaUnderstandingPhaseIncomplete
	case PhaseFailed, PhaseDownloadFailed:
		return MediaUnderstandingPhaseFailed
	case PhaseUnknown:
		return MediaUnderstandingPhaseUnknown
	case PhaseCanceled:
		return MediaUnderstandingPhaseCanceled
	default:
		return MediaUnderstandingPhaseUnknown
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

// Authorization stores a 15-minute upload approval for an orchestrator understanding job.
type Authorization struct {
	Channel   string `json:"channel"`
	ExpiresAt int64  `json:"expiresAt"`
}

// Ask is the tagged union of all 7 media request kinds persisted inside Record.
type Ask struct {
	Kind          string                     `json:"kind"`
	Image         *MediaImageRequest         `json:"-"`
	Speech        *MediaSpeechRequest        `json:"-"`
	Speakers      *MediaSpeakersRequest      `json:"-"`
	VoiceDesign   *MediaVoiceDesignRequest   `json:"-"`
	Clone         *MediaCloneRequest         `json:"-"`
	Transcription *MediaTranscriptionRequest `json:"-"`
	Understanding *MediaUnderstandingRequest `json:"-"`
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
		var v MediaImageRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Image = &v
	case "speech":
		var v MediaSpeechRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Speech = &v
	case "speakers":
		var v MediaSpeakersRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Speakers = &v
	case "voiceDesign":
		var v MediaVoiceDesignRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.VoiceDesign = &v
	case "clone":
		var v MediaCloneRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Clone = &v
	case "transcription":
		var v MediaTranscriptionRequest
		if err := json.Unmarshal(w.Request, &v); err != nil {
			return err
		}
		a.Transcription = &v
	case "understanding":
		var v MediaUnderstandingRequest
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
	return err1 == nil && err2 == nil && string(b1) == string(b2)
}

func (a Ask) id() string {
	switch a.Kind {
	case "image":
		return a.Image.ID
	case "speech":
		return a.Speech.ID
	case "speakers":
		return a.Speakers.ID
	case "voiceDesign":
		return a.VoiceDesign.ID
	case "clone":
		return a.Clone.ID
	case "transcription":
		return a.Transcription.ID
	case "understanding":
		return a.Understanding.ID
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

func (a Ask) audioFormat() (MediaAudioFormat, bool) {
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
	Image *MediaImageUsage `json:"image,omitempty"`
	Audio *MediaAudioUsage `json:"audio,omitempty"`
}

// Record is the persisted internal state of any media job.
type Record struct {
	Ask           Ask                       `json:"ask"`
	Source        MediaSource               `json:"source"`
	Model         string                    `json:"model"`
	Connection    string                    `json:"connection"`
	Revision      int64                     `json:"revision"`
	Fingerprint   string                    `json:"fingerprint"`
	Phase         Phase                     `json:"phase"`
	Problem       string                    `json:"problem"`
	RemoteTask    *string                   `json:"remoteTask,omitempty"`
	URL           *string                   `json:"url,omitempty"`
	Usage         *RecordUsage              `json:"usage,omitempty"`
	Metadata      *MediaAudioMetadata       `json:"metadata,omitempty"`
	ResultFormat  *MediaAudioFormat         `json:"resultFormat,omitempty"`
	ContentType   *string                   `json:"contentType,omitempty"`
	Attachment    *Attachment               `json:"attachment,omitempty"`
	ResultInput   *MediaInputReference      `json:"resultInput,omitempty"`
	Released      bool                      `json:"released"`
	Input         *MediaInputReference      `json:"input,omitempty"`
	Inputs        []MediaInputReference     `json:"inputs,omitempty"`
	PreviewInput  *string                   `json:"previewInput,omitempty"`
	Made          *MediaAudioResult         `json:"made,omitempty"`
	Understood    *MediaUnderstandingResult `json:"understood,omitempty"`
	Authorization *Authorization            `json:"authorization,omitempty"`
	Remote        []RemoteFile              `json:"remote,omitempty"`
	Cleanup       *MediaCleanup             `json:"cleanup,omitempty"`
	CreatedAt     int64                     `json:"createdAt"`
	UpdatedAt     int64                     `json:"updatedAt"`
}

func newRecord(ask Ask, source MediaSource, connection string, revision int64, model, fingerprint string, at int64) Record {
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

func (r *Record) audioView() (*MediaAudioJob, bool) {
	if !r.Ask.isAudio() {
		return nil, false
	}
	var prompt string
	var reqRaw json.RawMessage
	switch r.Ask.Kind {
	case "speakers":
		lines := make([]string, 0, len(r.Ask.Speakers.Segments))
		for _, s := range r.Ask.Speakers.Segments {
			lines = append(lines, fmt.Sprintf("%s: %s", s.Speaker, s.Text))
		}
		prompt = strings.Join(lines, "\n")
		reqRaw, _ = json.Marshal(r.Ask.Speakers)
	case "voiceDesign":
		prompt = r.Ask.VoiceDesign.Text
		reqRaw, _ = json.Marshal(r.Ask.VoiceDesign)
	case "clone":
		if r.Ask.Clone.Name != nil {
			prompt = *r.Ask.Clone.Name
		}
		reqRaw, _ = json.Marshal(r.Ask.Clone)
	case "transcription":
		if r.Input != nil {
			prompt = r.Input.Name
		}
		reqRaw, _ = json.Marshal(r.Ask.Transcription)
	}
	var usage *MediaAudioUsage
	if r.Usage != nil {
		usage = r.Usage.Audio
	}
	return &MediaAudioJob{
		Kind:             r.Ask.Kind,
		ID:               r.id(),
		Prompt:           prompt,
		Model:            r.Model,
		Connection:       r.Connection,
		Revision:         r.Revision,
		Source:           r.Source,
		Phase:            r.Phase.Shown(),
		PhaseText:        r.phaseText(),
		Problem:          r.Problem,
		Format:           r.ResultFormat,
		ContentType:      r.ContentType,
		Metadata:         r.Metadata,
		Usage:            usage,
		Input:            r.Input,
		ResultInput:      r.ResultInput,
		Attachment:       r.Attachment,
		PreviewInput:     r.PreviewInput,
		Result:           r.Made,
		CanCancel:        IsActive(r.Phase),
		CanRetryDownload: r.canRetryDownload(),
		CanResume:        r.canResume(),
		CanCleanup:       r.canCleanupAudio(),
		CanRelease:       r.canRelease(),
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
		Request:          reqRaw,
	}, true
}

func (r *Record) understandingView() MediaUnderstandingJob {
	cleanup := MediaCleanupPending
	if r.Cleanup != nil {
		cleanup = *r.Cleanup
	}
	var auth *MediaUnderstandingAuthorization
	if r.Authorization != nil {
		auth = &MediaUnderstandingAuthorization{
			Channel:   r.Authorization.Channel,
			ExpiresAt: r.Authorization.ExpiresAt,
		}
	}
	inputs := r.Inputs
	if inputs == nil {
		inputs = []MediaInputReference{}
	}
	up := r.Phase.Understanding()
	return MediaUnderstandingJob{
		Kind:             "understanding",
		ID:               r.Ask.Understanding.ID,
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
		CanCleanup:       !IsActive(r.Phase) && (cleanup == MediaCleanupPending || cleanup == MediaCleanupBlocked),
		CanRetryDownload: false,
		CreatedAt:        r.CreatedAt,
		UpdatedAt:        r.UpdatedAt,
	}
}

func (r *Record) imageView() MediaImageJob {
	var usage *MediaImageUsage
	if r.Usage != nil {
		usage = r.Usage.Image
	}
	return MediaImageJob{
		Kind:             "image",
		ID:               r.Ask.Image.ID,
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

func (r *Record) speechView() MediaSpeechJob {
	fmtVal := r.Ask.Speech.Format
	if r.ResultFormat != nil {
		fmtVal = *r.ResultFormat
	}
	var usage *MediaAudioUsage
	if r.Usage != nil {
		usage = r.Usage.Audio
	}
	canResume := r.canResume()
	return MediaSpeechJob{
		Kind:             "speech",
		ID:               r.Ask.Speech.ID,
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

// View projects the internal Record to a public MediaJob.
func (r *Record) View() MediaJob {
	switch r.Ask.Kind {
	case "image":
		v := r.imageView()
		return MediaJob{Kind: "image", Image: &v}
	case "speech":
		v := r.speechView()
		return MediaJob{Kind: "speech", Speech: &v}
	case "understanding":
		v := r.understandingView()
		return MediaJob{Kind: "understanding", Understanding: &v}
	default:
		v, _ := r.audioView()
		return MediaJob{Kind: r.Ask.Kind, Audio: v}
	}
}

func (r *Record) toRow() (MediaJobRow, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return MediaJobRow{}, NewApiError(BizCodeInternalError, fmt.Sprintf("media job storage: %v", err))
	}
	return MediaJobRow{
		ID:        r.id(),
		Kind:      r.Ask.Kind,
		Phase:     string(r.Phase),
		Data:      string(raw),
		CreatedAt: r.CreatedAt,
		UpdatedAt: r.UpdatedAt,
	}, nil
}

func decodeRow(row MediaJobRow) (Record, error) {
	var r Record
	if err := json.Unmarshal([]byte(row.Data), &r); err != nil {
		return Record{}, NewApiError(BizCodeInternalError, fmt.Sprintf("media job storage: %v", err))
	}
	return r, nil
}

func decodeRows(rows []MediaJobRow) ([]Record, error) {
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
	if r.Ask.Kind != "image" || r.Phase != PhaseReady || r.Source.Kind != "orchestrator" || r.Attachment == nil {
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
		Attachments: []string{r.Attachment.ID},
		SendKey:     "media:" + r.id(),
	}, true
}

type heldWork struct {
	account Account
	body    *MossBody
}
