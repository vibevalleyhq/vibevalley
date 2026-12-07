// Package media implements VibeValley's L1 media domain:
// container/image/audio validation, SSRF-guarded downloads, MOSS multimodal
// vendor pipelines, 11-state media job engine, streamed speech delivery, and
// the media library.
package media

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// AttachmentMax is the maximum single attachment byte size (25 MiB).
	AttachmentMax = 25 * 1024 * 1024
	// MossBaseURL is the canonical MOSS multimodal API endpoint.
	MossBaseURL = "https://api.mosi.cn/v1"
)

// Supported MOSS model allowlists matching crates/protocol/src/ext.rs.
var (
	ImageModels = []string{
		"moss-image-base-1.0",
		"moss-image-sft-1.0",
		"moss-image-base-1.0-2026-10-09",
		"moss-image-sft-1.0-2026-10-09",
	}
	LiveModels = []string{
		"moss-live-1.0",
		"moss-live-1.0-2026-11-02",
	}
	SpeakersModels = []string{
		"moss-ttsd-1.0",
		"moss-ttsd-1.0-2026-03-20",
	}
	SpeechModels = []string{
		"moss-tts-2.0-flash-preview",
		"moss-tts-2.0-flash-preview-2026-11-04",
		"moss-tts-1.5-flash",
		"moss-tts-1.5-flash-2026-06-26",
		"moss-tts-1.0-pro",
		"moss-tts-1.0-pro-2026-02-07",
	}
	TranscriptionModels = []string{
		"moss-transcribe-diarize-pro",
		"moss-transcribe-diarize-pro-2026-07-03",
		"moss-transcribe-diarize-flash-2026-09-02",
	}
	UnderstandingModels = []string{
		"moss-vl-1.0",
		"moss-vl-1.0-2026-07-08",
	}
	VisionModels = []string{
		"moss-vl-realtime-1.0",
		"moss-vl-realtime-1.0-2026-09-09",
	}
	VoiceDesignModels = []string{
		"moss-voice-generator-1.0",
		"moss-voice-generator-1.0-2026-07-22",
	}
)

// BizCode classifies structured media and library errors.
type BizCode string

const (
	BizCodeMediaRefused       BizCode = "media_refused"
	BizCodeProviderRefused    BizCode = "provider_refused"
	BizCodeLibraryRefused     BizCode = "library_refused"
	BizCodeLibraryNotFound    BizCode = "library_not_found"
	BizCodeServiceUnavailable BizCode = "service_unavailable"
	BizCodeInternalError      BizCode = "internal_error"
)

// ApiError is the typed domain error returned by Media and Library methods.
type ApiError struct {
	Code    BizCode `json:"code"`
	Message string  `json:"message"`
	Cause   error   `json:"-"`
}

func (e *ApiError) Error() string {
	if e == nil {
		return ""
	}
	if e.Cause != nil {
		return fmt.Sprintf("%s: %s: %v", e.Code, e.Message, e.Cause)
	}
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

func (e *ApiError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.Cause
}

// NewApiError constructs a typed ApiError.
func NewApiError(code BizCode, message string) *ApiError {
	return &ApiError{Code: code, Message: message}
}

func refusedErr(key string) *ApiError {
	return NewApiError(BizCodeMediaRefused, mediaMessage(key))
}

func libraryRefusedErr(msg string) *ApiError {
	return NewApiError(BizCodeLibraryRefused, msg)
}

func mediaMessage(key string) string {
	switch key {
	case "inputInvalid":
		return "media input is invalid"
	case "inputStorage":
		return "media input storage is unavailable"
	case "audioInvalid":
		return "audio request is invalid"
	case "audioAccountChanged":
		return "audio provider account changed"
	case "audioCleanupPending":
		return "remote audio cleanup is pending"
	case "audioRejected":
		return "audio generation was rejected"
	case "audioUnknown":
		return "audio generation outcome is unknown"
	case "audioPollingPaused":
		return "audio polling paused"
	case "invalid":
		return "media request is invalid"
	case "missing":
		return "media job not found"
	case "reusedId":
		return "media job id was already used with different parameters"
	case "busy":
		return "media job is busy"
	case "canceled":
		return "media job was canceled"
	case "restarted":
		return "media job interrupted by restart"
	case "noDownload":
		return "media job has no downloadable result"
	case "downloadFailed":
		return "image download failed"
	case "speechDownloadFailed":
		return "audio download failed"
	case "speechInvalid":
		return "speech request is invalid"
	case "speechChanged":
		return "speech provider account changed"
	case "speechRejected":
		return "speech generation was rejected"
	case "speechUnknown":
		return "speech generation outcome is unknown"
	case "speechPollPaused":
		return "speech polling paused"
	case "speechNoResume":
		return "speech job cannot be resumed"
	case "speechPartial":
		return "speech stream ended partially"
	case "speechStreamUnavailable":
		return "speech stream is unavailable"
	case "rejected":
		return "image generation was rejected"
	case "unknown":
		return "image generation outcome is unknown"
	case "remoteAccountChanged":
		return "provider account changed"
	case "remoteCleanupFailed":
		return "remote file cleanup failed"
	case "remoteUploadUnknown":
		return "remote file upload outcome is unknown"
	case "remoteUploadRejected":
		return "remote file upload was rejected"
	case "consentChanged":
		return "understanding consent or provider account changed"
	case "authorizationRequired":
		return "understanding authorization is required"
	case "authorizationExpired":
		return "understanding authorization expired"
	case "understandingRejected":
		return "media understanding was rejected"
	case "understandingUnknown":
		return "media understanding outcome is unknown"
	case "releaseUnavailable":
		return "media job cannot be released"
	case "userRequired":
		return "user permission required for this media action"
	default:
		return "server.media." + key
	}
}

// SliceMask identifies dirty projection slices notified to the host.
type SliceMask uint32

const (
	SliceMaskOps SliceMask = 1 << 4
)

// ProviderScene identifies a bound provider capability slot.
type ProviderScene string

const (
	ProviderSceneImage         ProviderScene = "image"
	ProviderSceneSpeech        ProviderScene = "speech"
	ProviderSceneSpeakers      ProviderScene = "speakers"
	ProviderSceneVoiceDesign   ProviderScene = "voiceDesign"
	ProviderSceneTranscription ProviderScene = "transcription"
	ProviderSceneUnderstanding ProviderScene = "understanding"
	ProviderSceneLive          ProviderScene = "live"
	ProviderSceneVision        ProviderScene = "vision"
)

// SceneAccount carries resolved credentials for a provider scene.
type SceneAccount struct {
	Connection string
	Revision   int64
	Model      string
	Key        string
}

// Caller represents who invoked a media endpoint.
type Caller string

const (
	CallerUser         Caller = "user"
	CallerSession      Caller = "session"
	CallerOrchestrator Caller = "orchestrator"
	CallerAgent        Caller = "agent"
)

// Preview lists human-readable actions performed by a mutating operation.
type Preview struct {
	Does []string `json:"does"`
}

// Attachment is a content-addressed attachment stored by the host.
type Attachment struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

// AttachmentFile points to a local file holding attachment or staged input bytes.
type AttachmentFile struct {
	Path string
}

// MediaInputKind identifies an image, video, or audio staged input.
type MediaInputKind string

const (
	MediaInputKindImage MediaInputKind = "image"
	MediaInputKindVideo MediaInputKind = "video"
	MediaInputKindAudio MediaInputKind = "audio"
)

// MediaInputPhase describes the staging lifecycle of a media input.
type MediaInputPhase string

const (
	MediaInputPhaseReserved MediaInputPhase = "reserved"
	MediaInputPhaseReady    MediaInputPhase = "ready"
)

// MediaInputRequest declares an incoming media input upload.
type MediaInputRequest struct {
	Kind MediaInputKind `json:"kind"`
	Name string         `json:"name"`
	Mime string         `json:"mime"`
	Size int64          `json:"size"`
}

// MediaInput represents a staged media input record.
type MediaInput struct {
	ID        string          `json:"id"`
	Kind      MediaInputKind  `json:"kind"`
	Name      string          `json:"name"`
	Mime      string          `json:"mime"`
	Size      int64           `json:"size"`
	Phase     MediaInputPhase `json:"phase"`
	Hash      *string         `json:"hash,omitempty"`
	CanDelete bool            `json:"canDelete"`
}

// MediaInputReference is an immutable snapshot of a validated staged input bound to a job.
type MediaInputReference struct {
	ID   string         `json:"id"`
	Kind MediaInputKind `json:"kind"`
	Name string         `json:"name"`
	Mime string         `json:"mime"`
	Size int64          `json:"size"`
	Hash string         `json:"hash"`
}

// MediaSource identifies whether a job originated from the user or an orchestrator turn.
type MediaSource struct {
	Kind    string `json:"kind"` // "user" | "orchestrator"
	Agent   string `json:"agent,omitempty"`
	Channel string `json:"channel,omitempty"`
}

// UserSource returns a MediaSource representing direct user initiation.
func UserSource() MediaSource {
	return MediaSource{Kind: "user"}
}

// OrchestratorSource returns a MediaSource representing an orchestrator agent turn.
func OrchestratorSource(agent, channel string) MediaSource {
	return MediaSource{Kind: "orchestrator", Agent: agent, Channel: channel}
}

// MediaPhase is the public projection of a media job's phase.
type MediaPhase string

const (
	MediaPhaseQueued         MediaPhase = "queued"
	MediaPhaseGenerating     MediaPhase = "generating"
	MediaPhaseDownloading    MediaPhase = "downloading"
	MediaPhaseReady          MediaPhase = "ready"
	MediaPhaseFailed         MediaPhase = "failed"
	MediaPhaseUnknown        MediaPhase = "unknown"
	MediaPhaseCanceled       MediaPhase = "canceled"
	MediaPhaseDownloadFailed MediaPhase = "download_failed"
)

// MediaUnderstandingPhase is the public projection of an understanding job's phase.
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

// MediaCleanup describes remote file cleanup status for understanding jobs.
type MediaCleanup string

const (
	MediaCleanupPending MediaCleanup = "pending"
	MediaCleanupRunning MediaCleanup = "running"
	MediaCleanupDone    MediaCleanup = "done"
	MediaCleanupBlocked MediaCleanup = "blocked"
	MediaCleanupUnknown MediaCleanup = "unknown"
)

// MediaImageFormat distinguishes free-text prompts from structured layout prompts.
type MediaImageFormat string

const (
	MediaImageFormatText   MediaImageFormat = "text"
	MediaImageFormatLayout MediaImageFormat = "layout"
)

// MediaImageRequest requests MOSS image generation.
type MediaImageRequest struct {
	ID             string           `json:"id"`
	Prompt         string           `json:"prompt"`
	Width          int64            `json:"width"`
	Height         int64            `json:"height"`
	Format         MediaImageFormat `json:"format"`
	Enhance        bool             `json:"enhance"`
	Watermark      bool             `json:"watermark"`
	Seed           *int64           `json:"seed,omitempty"`
	Steps          *int64           `json:"steps,omitempty"`
	Guidance       *float64         `json:"guidance,omitempty"`
	NegativePrompt *string          `json:"negativePrompt,omitempty"`
}

// MediaImageUsage records generated image usage metrics.
type MediaImageUsage struct {
	Images int64 `json:"images"`
	Width  int64 `json:"width"`
	Height int64 `json:"height"`
}

// MediaAudioFormat identifies supported MOSS output audio formats.
type MediaAudioFormat string

const (
	MediaAudioFormatMP3  MediaAudioFormat = "mp3"
	MediaAudioFormatWAV  MediaAudioFormat = "wav"
	MediaAudioFormatPCM  MediaAudioFormat = "pcm"
	MediaAudioFormatFLAC MediaAudioFormat = "flac"
	MediaAudioFormatAAC  MediaAudioFormat = "aac"
	MediaAudioFormatOpus MediaAudioFormat = "opus"
)

var allAudioFormats = []MediaAudioFormat{
	MediaAudioFormatMP3,
	MediaAudioFormatWAV,
	MediaAudioFormatPCM,
	MediaAudioFormatFLAC,
	MediaAudioFormatAAC,
	MediaAudioFormatOpus,
}

// MediaAudioMetadataSource indicates whether audio metadata came from the provider or file probe.
type MediaAudioMetadataSource string

const (
	MediaAudioMetadataSourceFile     MediaAudioMetadataSource = "file"
	MediaAudioMetadataSourceProvider MediaAudioMetadataSource = "provider"
)

// MediaAudioMetadata captures sample rate, duration, channels, and bit depth.
type MediaAudioMetadata struct {
	Source     MediaAudioMetadataSource `json:"source"`
	SampleRate *float64                 `json:"sampleRate,omitempty"`
	Duration   *float64                 `json:"duration,omitempty"`
	Channels   *int64                   `json:"channels,omitempty"`
	BitDepth   *int64                   `json:"bitDepth,omitempty"`
}

// MediaAudioUsage captures token/character/duration accounting for audio jobs.
type MediaAudioUsage struct {
	InputCharacters   *int64   `json:"inputCharacters,omitempty"`
	PromptTokens      *int64   `json:"promptTokens,omitempty"`
	CompletionTokens  *int64   `json:"completionTokens,omitempty"`
	TotalTokens       *int64   `json:"totalTokens,omitempty"`
	InputAudioSeconds *float64 `json:"inputAudioSeconds,omitempty"`
}

// MediaAudioSegment is one diarized transcript segment.
type MediaAudioSegment struct {
	Speaker string  `json:"speaker"`
	Text    string  `json:"text"`
	Start   float64 `json:"start"`
	End     float64 `json:"end"`
}

// MediaAudioVoice describes a cloned custom voice returned by MOSS.
type MediaAudioVoice struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	CreatedAtSeconds float64 `json:"createdAtSeconds"`
}

// MediaAudioResult holds structured output for clone or transcription jobs.
type MediaAudioResult struct {
	Kind     string              `json:"kind"` // "clone" | "transcription"
	Voice    *MediaAudioVoice    `json:"voice,omitempty"`
	Text     string              `json:"text,omitempty"`
	Segments []MediaAudioSegment `json:"segments,omitempty"`
}

// MediaSpeechRequest requests single-voice TTS generation (sync, async, or SSE PCM stream).
type MediaSpeechRequest struct {
	ID           string           `json:"id"`
	Text         string           `json:"text"`
	Voice        string           `json:"voice"`
	Format       MediaAudioFormat `json:"format"`
	Connection   string           `json:"connection"`
	Revision     int64            `json:"revision"`
	Streaming    *bool            `json:"streaming,omitempty"`
	Asynchronous *bool            `json:"asynchronous,omitempty"`
}

// MediaSpeakerSpec maps a dialogue speaker ID to a MOSS voice ID.
type MediaSpeakerSpec struct {
	ID    string `json:"id"`
	Voice string `json:"voice"`
}

// MediaSpeakerSegment is one dialogue turn spoken by Speaker.
type MediaSpeakerSegment struct {
	Speaker string `json:"speaker"`
	Text    string `json:"text"`
}

// MediaSpeakersRequest requests multi-speaker dialogue generation.
type MediaSpeakersRequest struct {
	ID         string                `json:"id"`
	Speakers   []MediaSpeakerSpec    `json:"speakers"`
	Segments   []MediaSpeakerSegment `json:"segments"`
	Format     MediaAudioFormat      `json:"format"`
	Connection string                `json:"connection"`
	Revision   int64                 `json:"revision"`
}

// MediaVoiceDesignRequest requests synthetic voice design from a natural-language instruction.
type MediaVoiceDesignRequest struct {
	ID          string           `json:"id"`
	Text        string           `json:"text"`
	Instruction string           `json:"instruction"`
	Format      MediaAudioFormat `json:"format"`
	Connection  string           `json:"connection"`
	Revision    int64            `json:"revision"`
}

// MediaCloneRequest requests voice cloning from a staged <=30s, <=10MB audio input.
type MediaCloneRequest struct {
	ID         string  `json:"id"`
	Input      string  `json:"input"`
	Name       *string `json:"name,omitempty"`
	Connection string  `json:"connection"`
	Revision   int64   `json:"revision"`
}

// MediaTranscriptionRequest requests batch or streaming audio transcription.
type MediaTranscriptionRequest struct {
	ID         string   `json:"id"`
	Input      string   `json:"input"`
	Diarize    *bool    `json:"diarize,omitempty"`
	Keyterms   []string `json:"keyterms,omitempty"`
	Streaming  *bool    `json:"streaming,omitempty"`
	Connection string   `json:"connection"`
	Revision   int64    `json:"revision"`
}

// MediaUnderstandingStatus indicates whether understanding finished completely or hit token cap.
type MediaUnderstandingStatus string

const (
	MediaUnderstandingStatusCompleted  MediaUnderstandingStatus = "completed"
	MediaUnderstandingStatusIncomplete MediaUnderstandingStatus = "incomplete"
)

// MediaUnderstandingUsage records token accounting for an understanding query.
type MediaUnderstandingUsage struct {
	InputTokens  int64 `json:"inputTokens"`
	OutputTokens int64 `json:"outputTokens"`
	TotalTokens  int64 `json:"totalTokens"`
}

// MediaUnderstandingResult holds the model response from image/video understanding.
type MediaUnderstandingResult struct {
	Model            string                   `json:"model"`
	Text             string                   `json:"text"`
	Status           MediaUnderstandingStatus `json:"status"`
	IncompleteReason *string                  `json:"incompleteReason,omitempty"`
	Usage            MediaUnderstandingUsage  `json:"usage"`
}

// MediaUnderstandingAuthorization captures a 15-minute user upload approval for an orchestrator channel.
type MediaUnderstandingAuthorization struct {
	Channel   string `json:"channel"`
	ExpiresAt int64  `json:"expiresAt"`
}

// MediaUnderstandingRequest requests image or video understanding.
type MediaUnderstandingRequest struct {
	ID              string   `json:"id"`
	Prompt          string   `json:"prompt"`
	Inputs          []string `json:"inputs"`
	Connection      string   `json:"connection"`
	Revision        int64    `json:"revision"`
	AllowUpload     bool     `json:"allowUpload"`
	MaxOutputTokens int64    `json:"maxOutputTokens"`
}

// MediaUnderstandingAuthorizationRequest pre-authorizes an understanding query for a channel.
type MediaUnderstandingAuthorizationRequest struct {
	ID              string   `json:"id"`
	Prompt          string   `json:"prompt"`
	Inputs          []string `json:"inputs"`
	Connection      string   `json:"connection"`
	Revision        int64    `json:"revision"`
	AllowUpload     bool     `json:"allowUpload"`
	MaxOutputTokens int64    `json:"maxOutputTokens"`
	Channel         string   `json:"channel"`
}

// MediaImageJob is the projected view of an image generation job.
type MediaImageJob struct {
	Kind             string           `json:"kind"` // "image"
	ID               string           `json:"id"`
	Prompt           string           `json:"prompt"`
	Model            string           `json:"model"`
	Connection       string           `json:"connection"`
	Revision         int64            `json:"revision"`
	Source           MediaSource      `json:"source"`
	Usage            *MediaImageUsage `json:"usage,omitempty"`
	Phase            MediaPhase       `json:"phase"`
	PhaseText        string           `json:"phaseText"`
	Problem          string           `json:"problem"`
	Attachment       *Attachment      `json:"attachment,omitempty"`
	CanCancel        bool             `json:"canCancel"`
	CanRetryDownload bool             `json:"canRetryDownload"`
	CreatedAt        int64            `json:"createdAt"`
	UpdatedAt        int64            `json:"updatedAt"`
}

// MediaSpeechJob is the projected view of a speech generation job.
type MediaSpeechJob struct {
	Kind             string               `json:"kind"` // "speech"
	ID               string               `json:"id"`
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
	ResultInput      *MediaInputReference `json:"resultInput,omitempty"`
	CanCancel        bool                 `json:"canCancel"`
	CanRetryDownload bool                 `json:"canRetryDownload"`
	CreatedAt        int64                `json:"createdAt"`
	UpdatedAt        int64                `json:"updatedAt"`
}

// MediaAudioJob is the projected view of speakers, voiceDesign, clone, or transcription jobs.
type MediaAudioJob struct {
	Kind             string               `json:"kind"` // "speakers" | "voiceDesign" | "clone" | "transcription"
	ID               string               `json:"id"`
	Prompt           string               `json:"prompt"`
	Model            string               `json:"model"`
	Connection       string               `json:"connection"`
	Revision         int64                `json:"revision"`
	Source           MediaSource          `json:"source"`
	Phase            MediaPhase           `json:"phase"`
	PhaseText        string               `json:"phaseText"`
	Problem          string               `json:"problem"`
	Format           *MediaAudioFormat    `json:"format,omitempty"`
	ContentType      *string              `json:"contentType,omitempty"`
	Metadata         *MediaAudioMetadata  `json:"metadata,omitempty"`
	Usage            *MediaAudioUsage     `json:"usage,omitempty"`
	Input            *MediaInputReference `json:"input,omitempty"`
	ResultInput      *MediaInputReference `json:"resultInput,omitempty"`
	Attachment       *Attachment          `json:"attachment,omitempty"`
	PreviewInput     *string              `json:"previewInput,omitempty"`
	Result           *MediaAudioResult    `json:"result,omitempty"`
	CanCancel        bool                 `json:"canCancel"`
	CanRetryDownload bool                 `json:"canRetryDownload"`
	CanResume        bool                 `json:"canResume"`
	CanCleanup       bool                 `json:"canCleanup"`
	CanRelease       bool                 `json:"canRelease"`
	CreatedAt        int64                `json:"createdAt"`
	UpdatedAt        int64                `json:"updatedAt"`
	Request          json.RawMessage      `json:"request,omitempty"`
}

// MediaUnderstandingJob is the projected view of an image/video understanding job.
type MediaUnderstandingJob struct {
	Kind             string                           `json:"kind"` // "understanding"
	ID               string                           `json:"id"`
	Prompt           string                           `json:"prompt"`
	Inputs           []MediaInputReference            `json:"inputs"`
	Model            string                           `json:"model"`
	Connection       string                           `json:"connection"`
	Revision         int64                            `json:"revision"`
	Source           MediaSource                      `json:"source"`
	Authorization    *MediaUnderstandingAuthorization `json:"authorization,omitempty"`
	Phase            MediaUnderstandingPhase          `json:"phase"`
	PhaseText        string                           `json:"phaseText"`
	Problem          string                           `json:"problem"`
	Result           *MediaUnderstandingResult        `json:"result,omitempty"`
	Cleanup          MediaCleanup                     `json:"cleanup"`
	CleanupText      string                           `json:"cleanupText"`
	CanCancel        bool                             `json:"canCancel"`
	CanCleanup       bool                             `json:"canCleanup"`
	CanRetryDownload bool                             `json:"canRetryDownload"`
	CreatedAt        int64                            `json:"createdAt"`
	UpdatedAt        int64                            `json:"updatedAt"`
}

// MediaJob is the tagged union projection across all media job kinds.
type MediaJob struct {
	Kind          string                 `json:"kind"`
	Image         *MediaImageJob         `json:"-"`
	Speech        *MediaSpeechJob        `json:"-"`
	Audio         *MediaAudioJob         `json:"-"`
	Understanding *MediaUnderstandingJob `json:"-"`
}

func (j MediaJob) MarshalJSON() ([]byte, error) {
	switch {
	case j.Image != nil:
		return json.Marshal(j.Image)
	case j.Speech != nil:
		return json.Marshal(j.Speech)
	case j.Audio != nil:
		return json.Marshal(j.Audio)
	case j.Understanding != nil:
		return json.Marshal(j.Understanding)
	default:
		return []byte("null"), nil
	}
}

func (j *MediaJob) UnmarshalJSON(data []byte) error {
	var head struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return err
	}
	j.Kind = head.Kind
	switch head.Kind {
	case "image":
		var v MediaImageJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Image = &v
	case "speech":
		var v MediaSpeechJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Speech = &v
	case "speakers", "voiceDesign", "clone", "transcription":
		var v MediaAudioJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Audio = &v
	case "understanding":
		var v MediaUnderstandingJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Understanding = &v
	default:
		return fmt.Errorf("unknown media job kind %q", head.Kind)
	}
	return nil
}

// MediaJobRow is the persisted DB row representation for a media job.
type MediaJobRow struct {
	ID        string
	Kind      string
	Phase     string
	Data      string
	CreatedAt int64
	UpdatedAt int64
}

// JobKind classifies the media job type that produced a library item.
type JobKind string

const (
	JobKindImage         JobKind = "image"
	JobKindSpeech        JobKind = "speech"
	JobKindSpeakers      JobKind = "speakers"
	JobKindVoiceDesign   JobKind = "voiceDesign"
	JobKindClone         JobKind = "clone"
	JobKindTranscription JobKind = "transcription"
)

// LibraryOriginKind distinguishes generated, uploaded, and fetched library provenance.
type LibraryOriginKind string

const (
	LibraryOriginGenerated LibraryOriginKind = "generated"
	LibraryOriginUploaded  LibraryOriginKind = "uploaded"
	LibraryOriginFetched   LibraryOriginKind = "fetched"
)

// LibraryOriginFetchedFrom records whether an agent fetched from a URL or workspace path.
type LibraryOriginFetchedFrom struct {
	Kind string `json:"kind"` // "url" | "path"
	URL  string `json:"url,omitempty"`
	Path string `json:"path,omitempty"`
}

// LibraryOrigin records the first provenance of a media library item.
type LibraryOrigin struct {
	Kind    LibraryOriginKind         `json:"kind"`
	Job     string                    `json:"job,omitempty"`
	JobKind JobKind                   `json:"jobKind,omitempty"`
	Channel *string                   `json:"channel,omitempty"`
	Message *string                   `json:"message,omitempty"`
	Agent   string                    `json:"agent,omitempty"`
	Session *string                   `json:"session,omitempty"`
	From    *LibraryOriginFetchedFrom `json:"from,omitempty"`
}

// LibraryItem pairs an attachment with its first-seen library provenance.
type LibraryItem struct {
	ID         string        `json:"id"`
	Attachment Attachment    `json:"attachment"`
	Origin     LibraryOrigin `json:"origin"`
	CreatedAt  int64         `json:"createdAt"`
}

// LibraryListRequest filters library queries.
type LibraryListRequest struct {
	Query  *string            `json:"query,omitempty"`
	Origin *LibraryOriginKind `json:"origin,omitempty"`
	Kind   *string            `json:"kind,omitempty"`
}

// LibraryAddRequest adds an existing attachment, public URL, or workspace file to the library.
type LibraryAddRequest struct {
	Attachment *string `json:"attachment,omitempty"`
	URL        *string `json:"url,omitempty"`
	Path       *string `json:"path,omitempty"`
	Name       *string `json:"name,omitempty"`
}

// ChatMessage is the narrow chat message shape consumed by Library.RecordSaid.
type ChatMessage struct {
	ID          string
	Channel     string
	IsUser      bool
	IsChat      bool
	At          int64
	Edited      *int64
	Attachments []Attachment
}

// MediaAnnouncement is emitted when an orchestrator-originated image job becomes ready.
type MediaAnnouncement struct {
	From        string
	Channel     string
	Text        string
	Attachments []string
	SendKey     string
}

// SpeechStreamEventPayload is the typed event streamed to speech SSE clients.
type SpeechStreamEventPayload struct {
	Type       string `json:"type"` // "format" | "audio" | "done" | "failed"
	SampleRate int64  `json:"sampleRate,omitempty"`
	Channels   int64  `json:"channels,omitempty"`
	BitDepth   int64  `json:"bitDepth,omitempty"`
	Sequence   int64  `json:"sequence,omitempty"`
	Audio      string `json:"audio,omitempty"`
}

// SpeechClaim is returned when a caller claims a streamed speech job's SSE feed.
type SpeechClaim struct {
	Events <-chan SpeechStreamEventPayload
	// Gone must be called once when the reader disconnects; cancels asynchronously.
	Gone func()
}

// SpeechStreams allows HTTP gateways to claim an active streamed speech job.
type SpeechStreams interface {
	Claim(id string) (*SpeechClaim, error)
}

// Stop is a cooperative cancellation token for vendor and download tasks.
type Stop struct {
	ctx     context.Context
	cancel  context.CancelFunc
	aborted atomic.Bool
}

// NewStop creates a fresh cooperative cancellation token.
func NewStop(parent context.Context) *Stop {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancel(parent)
	return &Stop{ctx: ctx, cancel: cancel}
}

// Abort cancels the token immediately.
func (s *Stop) Abort() {
	if s == nil {
		return
	}
	s.aborted.Store(true)
	s.cancel()
}

// Aborted reports whether the token has been canceled.
func (s *Stop) Aborted() bool {
	if s == nil {
		return false
	}
	return s.aborted.Load() || s.ctx.Err() != nil
}

// Context returns the underlying cancellable context.
func (s *Stop) Context() context.Context {
	if s == nil {
		return context.Background()
	}
	return s.ctx
}

// WaitTimeout waits for d or returns true early if aborted.
func (s *Stop) WaitTimeout(d time.Duration) bool {
	if s.Aborted() {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-s.ctx.Done():
		return true
	case <-timer.C:
		return false
	}
}

// HTTPRequest is the narrow outbound HTTP request passed to Fetcher.
type HTTPRequest struct {
	Method  string
	URL     string
	Headers [][2]string
	Body    io.Reader
	Timeout time.Duration
}

// HTTPResponse is the narrow outbound HTTP response returned by Fetcher.
type HTTPResponse struct {
	Status  int
	Headers [][2]string
	Body    io.ReadCloser
}

// Header returns the first case-insensitive matching header value.
func (r *HTTPResponse) Header(name string) string {
	for _, h := range r.Headers {
		if strings.EqualFold(h[0], name) {
			return h[1]
		}
	}
	return ""
}

// MediaType returns the lowercased MIME type stripped of parameters.
func (r *HTTPResponse) MediaType() string {
	ct := r.Header("content-type")
	if idx := strings.IndexByte(ct, ';'); idx >= 0 {
		ct = ct[:idx]
	}
	return strings.ToLower(strings.TrimSpace(ct))
}

// Fetcher abstracts outbound HTTP requests so unit tests run 100% offline.
type Fetcher interface {
	Fetch(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)
}

// FetchFunc adapts a plain function to Fetcher.
type FetchFunc func(ctx context.Context, req HTTPRequest) (*HTTPResponse, error)

func (f FetchFunc) Fetch(ctx context.Context, req HTTPRequest) (*HTTPResponse, error) {
	return f(ctx, req)
}

// ErrFetchTimeout signals a transport timeout.
var ErrFetchTimeout = errors.New("http fetch timeout")

// AdmitOutcome is returned by the atomic admission callback in MediaHost.AdmitMediaJob.
type AdmitOutcome struct {
	Existing    *MediaJobRow
	AdmitRow    *MediaJobRow
	PinInputIDs []string
}

// MediaJobPatch atomically mutates a persisted row; returning nil row indicates no change.
type MediaJobPatch func(row MediaJobRow) (updated *MediaJobRow, needsCapacityCheck bool, err error)

// MediaJobAdmit atomically decides whether to return an existing job or admit a new one.
type MediaJobAdmit func(existing *MediaJobRow) (AdmitOutcome, error)

// MediaHost decouples Media and Library from storage, settings, and HTTP plumbing.
type MediaHost interface {
	Now() int64
	HTTP() Fetcher
	Download() Fetcher
	MarkDirty(mask SliceMask)

	SceneAccount(scene ProviderScene) (*SceneAccount, bool)
	ConnectionAccount(connection, model string) (*SceneAccount, bool)

	GetInput(ctx context.Context, id string) (MediaInput, error)
	InputContent(ctx context.Context, id string) (AttachmentFile, error)
	CreateInput(ctx context.Context, req MediaInputRequest) (MediaInput, error)
	UploadInput(ctx context.Context, id string, data []byte) (MediaInput, error)
	AdoptInput(ctx context.Context, attachmentID string) (MediaInput, error)
	PinInputs(ctx context.Context, ids []string, jobID string) error
	ReleaseInputPins(ctx context.Context, jobID string) error
	DeleteInput(ctx context.Context, id string) error

	KeepAttachment(ctx context.Context, data []byte, name, contentType string) (Attachment, error)
	RequireAttachment(ctx context.Context, id string) (Attachment, error)

	FindMediaJob(ctx context.Context, id string) (*MediaJobRow, error)
	ListRecentMediaJobs(ctx context.Context, limit int) ([]MediaJobRow, error)
	ListMediaJobsByPhases(ctx context.Context, phases []string, oldestFirst bool) ([]MediaJobRow, error)
	MutateMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, patch MediaJobPatch) (bool, error)
	AdmitMediaJob(ctx context.Context, id string, activePhases []string, maxAdmitted int, decide MediaJobAdmit) (MediaJobRow, bool, error)

	FindLibraryItem(ctx context.Context, id string) (*LibraryItem, error)
	KeepLibraryItem(ctx context.Context, id string, origin LibraryOrigin, at int64) error
	RecordGeneratedLibraryItem(ctx context.Context, attachmentID, jobID string, origin LibraryOrigin, at int64) error
	ListLibraryItems(ctx context.Context, req LibraryListRequest, limit int) ([]LibraryItem, error)
	RemoveLibraryItem(ctx context.Context, id string, at int64) error
}

// Fingerprint computes the lowercase hex SHA-256 of an API key.
func Fingerprint(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:])
}

// broadcaster is a simple bounded non-blocking pub/sub fan-out for Media updates.
type broadcaster[T any] struct {
	mu   sync.RWMutex
	subs map[chan T]struct{}
	buf  int
}

func newBroadcaster[T any](buf int) *broadcaster[T] {
	return &broadcaster[T]{
		subs: make(map[chan T]struct{}),
		buf:  buf,
	}
}

func (b *broadcaster[T]) subscribe() (<-chan T, func()) {
	ch := make(chan T, b.buf)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	unsub := func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
	return ch, unsub
}

func (b *broadcaster[T]) send(v T) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs {
		select {
		case ch <- v:
		default:
			// Drop oldest on full subscriber queue to prevent blocking producers.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- v:
			default:
			}
		}
	}
}
