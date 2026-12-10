package protocol

import (
	"encoding/json"
	"fmt"
)

type MediaImageFormat string

const (
	MediaImageFormatText   MediaImageFormat = "text"
	MediaImageFormatLayout MediaImageFormat = "layout"
)

var AllMediaImageFormats = []MediaImageFormat{
	MediaImageFormatText,
	MediaImageFormatLayout,
}

func ParseMediaImageFormat(s string) (MediaImageFormat, bool) {
	return ParseWireEnum(s, AllMediaImageFormats)
}

func (f *MediaImageFormat) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaImageFormat", ParseMediaImageFormat, f)
}

type MediaImageRequest struct {
	Id             string           `json:"id"`
	Prompt         string           `json:"prompt"`
	Format         MediaImageFormat `json:"format"`
	Width          int64            `json:"width"`
	Height         int64            `json:"height"`
	Seed           *int64           `json:"seed,omitempty"`
	Steps          *int64           `json:"steps,omitempty"`
	Guidance       *JsNumber        `json:"guidance,omitempty"`
	NegativePrompt *string          `json:"negativePrompt,omitempty"`
	Enhance        bool             `json:"enhance"`
	Watermark      bool             `json:"watermark"`
}

type MediaImageUsage struct {
	Images int64 `json:"images"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

type MediaImageJobKind string

const (
	MediaImageJobKindImage MediaImageJobKind = "image"
)

var AllMediaImageJobKinds = []MediaImageJobKind{
	MediaImageJobKindImage,
}

func ParseMediaImageJobKind(s string) (MediaImageJobKind, bool) {
	return ParseWireEnum(s, AllMediaImageJobKinds)
}

func (k *MediaImageJobKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaImageJobKind", ParseMediaImageJobKind, k)
}

type MediaImageJob struct {
	Kind             MediaImageJobKind `json:"kind"`
	Id               string            `json:"id"`
	Prompt           string            `json:"prompt"`
	Model            string            `json:"model"`
	Connection       string            `json:"connection"`
	Revision         int64             `json:"revision"`
	Source           MediaSource       `json:"source"`
	Usage            *MediaImageUsage  `json:"usage,omitempty"`
	Phase            MediaPhase        `json:"phase"`
	PhaseText        string            `json:"phaseText"`
	Problem          string            `json:"problem"`
	Attachment       *Attachment       `json:"attachment,omitempty"`
	CanCancel        bool              `json:"canCancel"`
	CanRetryDownload bool              `json:"canRetryDownload"`
	CreatedAt        int64             `json:"createdAt"`
	UpdatedAt        int64             `json:"updatedAt"`
}

type MediaUnderstandingRequest struct {
	Id              string   `json:"id"`
	Prompt          string   `json:"prompt"`
	Inputs          []string `json:"inputs"`
	Connection      string   `json:"connection"`
	Revision        int64    `json:"revision"`
	AllowUpload     LitTrue  `json:"allowUpload"`
	MaxOutputTokens int64    `json:"maxOutputTokens"`
}

func (r MediaUnderstandingRequest) MarshalJSON() ([]byte, error) {
	type alias MediaUnderstandingRequest
	cp := alias(r)
	cp.Inputs = NonNilSlice(cp.Inputs)
	return json.Marshal(cp)
}

type MediaUnderstandingAuthorizationRequest struct {
	Id              string   `json:"id"`
	Prompt          string   `json:"prompt"`
	Inputs          []string `json:"inputs"`
	Connection      string   `json:"connection"`
	Revision        int64    `json:"revision"`
	AllowUpload     LitTrue  `json:"allowUpload"`
	MaxOutputTokens int64    `json:"maxOutputTokens"`
	Channel         string   `json:"channel"`
}

func (r MediaUnderstandingAuthorizationRequest) MarshalJSON() ([]byte, error) {
	type alias MediaUnderstandingAuthorizationRequest
	cp := alias(r)
	cp.Inputs = NonNilSlice(cp.Inputs)
	return json.Marshal(cp)
}

type MediaUnderstandingAuthorization struct {
	Channel   string `json:"channel"`
	ExpiresAt int64  `json:"expiresAt"`
}

type MediaUnderstandingStatus string

const (
	MediaUnderstandingStatusCompleted  MediaUnderstandingStatus = "completed"
	MediaUnderstandingStatusIncomplete MediaUnderstandingStatus = "incomplete"
)

var AllMediaUnderstandingStatuses = []MediaUnderstandingStatus{
	MediaUnderstandingStatusCompleted,
	MediaUnderstandingStatusIncomplete,
}

func ParseMediaUnderstandingStatus(s string) (MediaUnderstandingStatus, bool) {
	return ParseWireEnum(s, AllMediaUnderstandingStatuses)
}

func (s *MediaUnderstandingStatus) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaUnderstandingStatus", ParseMediaUnderstandingStatus, s)
}

type MediaUnderstandingResultIncompleteReason string

const (
	MediaUnderstandingResultIncompleteReasonMaxOutputTokens MediaUnderstandingResultIncompleteReason = "max_output_tokens"
)

var AllMediaUnderstandingResultIncompleteReasons = []MediaUnderstandingResultIncompleteReason{
	MediaUnderstandingResultIncompleteReasonMaxOutputTokens,
}

func ParseMediaUnderstandingResultIncompleteReason(s string) (MediaUnderstandingResultIncompleteReason, bool) {
	return ParseWireEnum(s, AllMediaUnderstandingResultIncompleteReasons)
}

func (r *MediaUnderstandingResultIncompleteReason) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaUnderstandingResultIncompleteReason", ParseMediaUnderstandingResultIncompleteReason, r)
}

type MediaUnderstandingResultUsage struct {
	InputTokens  Tokens `json:"inputTokens"`
	OutputTokens Tokens `json:"outputTokens"`
	TotalTokens  Tokens `json:"totalTokens"`
}

type MediaUnderstandingResult struct {
	Model            string                                    `json:"model"`
	Text             string                                    `json:"text"`
	Status           MediaUnderstandingStatus                  `json:"status"`
	IncompleteReason *MediaUnderstandingResultIncompleteReason `json:"incompleteReason"`
	Usage            MediaUnderstandingResultUsage             `json:"usage"`
}

type MediaUnderstandingJobKind string

const (
	MediaUnderstandingJobKindUnderstanding MediaUnderstandingJobKind = "understanding"
)

var AllMediaUnderstandingJobKinds = []MediaUnderstandingJobKind{
	MediaUnderstandingJobKindUnderstanding,
}

func ParseMediaUnderstandingJobKind(s string) (MediaUnderstandingJobKind, bool) {
	return ParseWireEnum(s, AllMediaUnderstandingJobKinds)
}

func (k *MediaUnderstandingJobKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaUnderstandingJobKind", ParseMediaUnderstandingJobKind, k)
}

type MediaUnderstandingPhase string

const (
	MediaUnderstandingPhaseAuthorized MediaUnderstandingPhase = "authorized"
	MediaUnderstandingPhaseQueued     MediaUnderstandingPhase = "queued"
	MediaUnderstandingPhaseUploading  MediaUnderstandingPhase = "uploading"
	MediaUnderstandingPhaseGenerating MediaUnderstandingPhase = "generating"
	MediaUnderstandingPhaseReady      MediaUnderstandingPhase = "ready"
	MediaUnderstandingPhaseIncomplete MediaUnderstandingPhase = "incomplete"
	MediaUnderstandingPhaseFailed     MediaUnderstandingPhase = "failed"
	MediaUnderstandingPhaseUnknown    MediaUnderstandingPhase = "unknown"
	MediaUnderstandingPhaseCanceled   MediaUnderstandingPhase = "canceled"
)

var AllMediaUnderstandingPhases = []MediaUnderstandingPhase{
	MediaUnderstandingPhaseAuthorized,
	MediaUnderstandingPhaseQueued,
	MediaUnderstandingPhaseUploading,
	MediaUnderstandingPhaseGenerating,
	MediaUnderstandingPhaseReady,
	MediaUnderstandingPhaseIncomplete,
	MediaUnderstandingPhaseFailed,
	MediaUnderstandingPhaseUnknown,
	MediaUnderstandingPhaseCanceled,
}

func ParseMediaUnderstandingPhase(s string) (MediaUnderstandingPhase, bool) {
	return ParseWireEnum(s, AllMediaUnderstandingPhases)
}

func (p *MediaUnderstandingPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaUnderstandingPhase", ParseMediaUnderstandingPhase, p)
}

type MediaCleanup string

const (
	MediaCleanupPending MediaCleanup = "pending"
	MediaCleanupRunning MediaCleanup = "running"
	MediaCleanupDone    MediaCleanup = "done"
	MediaCleanupBlocked MediaCleanup = "blocked"
	MediaCleanupUnknown MediaCleanup = "unknown"
)

var AllMediaCleanups = []MediaCleanup{
	MediaCleanupPending,
	MediaCleanupRunning,
	MediaCleanupDone,
	MediaCleanupBlocked,
	MediaCleanupUnknown,
}

func ParseMediaCleanup(s string) (MediaCleanup, bool) {
	return ParseWireEnum(s, AllMediaCleanups)
}

func (c *MediaCleanup) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaCleanup", ParseMediaCleanup, c)
}

type MediaUnderstandingJob struct {
	Kind             MediaUnderstandingJobKind        `json:"kind"`
	Id               string                           `json:"id"`
	Prompt           string                           `json:"prompt"`
	Inputs           []MediaInputReference            `json:"inputs"`
	Model            string                           `json:"model"`
	Connection       string                           `json:"connection"`
	Revision         int64                            `json:"revision"`
	Source           MediaSource                      `json:"source"`
	Authorization    *MediaUnderstandingAuthorization `json:"authorization"`
	Phase            MediaUnderstandingPhase          `json:"phase"`
	PhaseText        string                           `json:"phaseText"`
	Problem          string                           `json:"problem"`
	Result           *MediaUnderstandingResult        `json:"result"`
	Cleanup          MediaCleanup                     `json:"cleanup"`
	CleanupText      string                           `json:"cleanupText"`
	CanCancel        bool                             `json:"canCancel"`
	CanCleanup       bool                             `json:"canCleanup"`
	CanRetryDownload LitFalse                         `json:"canRetryDownload"`
	CreatedAt        int64                            `json:"createdAt"`
	UpdatedAt        int64                            `json:"updatedAt"`
}

func (j MediaUnderstandingJob) MarshalJSON() ([]byte, error) {
	type alias MediaUnderstandingJob
	cp := alias(j)
	cp.Inputs = NonNilSlice(cp.Inputs)
	return json.Marshal(cp)
}

type MediaSpeechEventType string

const (
	MediaSpeechEventTypeFormat MediaSpeechEventType = "format"
	MediaSpeechEventTypeAudio  MediaSpeechEventType = "audio"
	MediaSpeechEventTypeDone   MediaSpeechEventType = "done"
	MediaSpeechEventTypeFailed MediaSpeechEventType = "failed"
)

// MediaSpeechEvent is internally tagged by "type": format | audio | done | failed.
type MediaSpeechEvent struct {
	Type       MediaSpeechEventType `json:"type"`
	SampleRate int64                `json:"sampleRate,omitempty"`
	Channels   int64                `json:"channels,omitempty"`
	BitDepth   int64                `json:"bitDepth,omitempty"`
	Sequence   int64                `json:"sequence,omitempty"`
	Audio      string               `json:"audio,omitempty"`
}

func NewMediaSpeechEventFormat(sampleRate, channels, bitDepth int64) MediaSpeechEvent {
	return MediaSpeechEvent{Type: MediaSpeechEventTypeFormat, SampleRate: sampleRate, Channels: channels, BitDepth: bitDepth}
}

func NewMediaSpeechEventAudio(sequence int64, audio string) MediaSpeechEvent {
	return MediaSpeechEvent{Type: MediaSpeechEventTypeAudio, Sequence: sequence, Audio: audio}
}

func NewMediaSpeechEventDone() MediaSpeechEvent {
	return MediaSpeechEvent{Type: MediaSpeechEventTypeDone}
}

func NewMediaSpeechEventFailed() MediaSpeechEvent {
	return MediaSpeechEvent{Type: MediaSpeechEventTypeFailed}
}

func (e MediaSpeechEvent) MarshalJSON() ([]byte, error) {
	switch e.Type {
	case MediaSpeechEventTypeFormat:
		return json.Marshal(struct {
			Type       MediaSpeechEventType `json:"type"`
			SampleRate int64                `json:"sampleRate"`
			Channels   int64                `json:"channels"`
			BitDepth   int64                `json:"bitDepth"`
		}{e.Type, e.SampleRate, e.Channels, e.BitDepth})
	case MediaSpeechEventTypeAudio:
		return json.Marshal(struct {
			Type     MediaSpeechEventType `json:"type"`
			Sequence int64                `json:"sequence"`
			Audio    string               `json:"audio"`
		}{e.Type, e.Sequence, e.Audio})
	case MediaSpeechEventTypeDone, MediaSpeechEventTypeFailed:
		return json.Marshal(struct {
			Type MediaSpeechEventType `json:"type"`
		}{e.Type})
	default:
		return nil, fmt.Errorf("MediaSpeechEvent: unknown type %q", e.Type)
	}
}

func (e *MediaSpeechEvent) UnmarshalJSON(data []byte) error {
	var tag struct {
		Type MediaSpeechEventType `json:"type"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Type {
	case MediaSpeechEventTypeFormat:
		var v struct {
			SampleRate int64 `json:"sampleRate"`
			Channels   int64 `json:"channels"`
			BitDepth   int64 `json:"bitDepth"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = MediaSpeechEvent{Type: tag.Type, SampleRate: v.SampleRate, Channels: v.Channels, BitDepth: v.BitDepth}
		return nil
	case MediaSpeechEventTypeAudio:
		var v struct {
			Sequence int64  `json:"sequence"`
			Audio    string `json:"audio"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*e = MediaSpeechEvent{Type: tag.Type, Sequence: v.Sequence, Audio: v.Audio}
		return nil
	case MediaSpeechEventTypeDone, MediaSpeechEventTypeFailed:
		*e = MediaSpeechEvent{Type: tag.Type}
		return nil
	default:
		return fmt.Errorf("MediaSpeechEvent: unknown type %q", tag.Type)
	}
}

type MediaSpeechRequest struct {
	Id           string           `json:"id"`
	Text         string           `json:"text"`
	Voice        string           `json:"voice"`
	Format       MediaAudioFormat `json:"format"`
	Asynchronous *bool            `json:"asynchronous,omitempty"`
	Streaming    *bool            `json:"streaming,omitempty"`
	Connection   string           `json:"connection"`
	Revision     int64            `json:"revision"`
}

type MediaSpeechJobKind string

const (
	MediaSpeechJobKindSpeech MediaSpeechJobKind = "speech"
)

var AllMediaSpeechJobKinds = []MediaSpeechJobKind{
	MediaSpeechJobKindSpeech,
}

func ParseMediaSpeechJobKind(s string) (MediaSpeechJobKind, bool) {
	return ParseWireEnum(s, AllMediaSpeechJobKinds)
}

func (k *MediaSpeechJobKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaSpeechJobKind", ParseMediaSpeechJobKind, k)
}

type MediaSpeechJob struct {
	Kind             MediaSpeechJobKind   `json:"kind"`
	Id               string               `json:"id"`
	Prompt           string               `json:"prompt"`
	Model            string               `json:"model"`
	Connection       string               `json:"connection"`
	Revision         int64                `json:"revision"`
	Source           MediaSource          `json:"source"`
	Voice            string               `json:"voice"`
	Format           MediaAudioFormat     `json:"format"`
	ContentType      *string              `json:"contentType,omitempty"`
	Metadata         *MediaAudioMetadata  `json:"metadata,omitempty"`
	Usage            *MediaAudioUsage     `json:"usage,omitempty"`
	CanResume        *bool                `json:"canResume,omitempty"`
	CanRelease       bool                 `json:"canRelease"`
	Phase            MediaPhase           `json:"phase"`
	PhaseText        string               `json:"phaseText"`
	Problem          string               `json:"problem"`
	Attachment       *Attachment          `json:"attachment,omitempty"`
	ResultInput      *MediaInputReference `json:"resultInput"`
	CanCancel        bool                 `json:"canCancel"`
	CanRetryDownload bool                 `json:"canRetryDownload"`
	CreatedAt        int64                `json:"createdAt"`
	UpdatedAt        int64                `json:"updatedAt"`
}
