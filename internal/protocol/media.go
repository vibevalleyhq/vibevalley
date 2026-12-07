package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
)

type Id = string
type VoiceId = string
type SpeakerId = string
type InputName = string
type Tokens = int64
type LibraryItems = []LibraryItem

type MediaAudioFormat string

const (
	MediaAudioFormatWav  MediaAudioFormat = "wav"
	MediaAudioFormatMp3  MediaAudioFormat = "mp3"
	MediaAudioFormatFlac MediaAudioFormat = "flac"
	MediaAudioFormatAac  MediaAudioFormat = "aac"
	MediaAudioFormatOpus MediaAudioFormat = "opus"
	MediaAudioFormatPcm  MediaAudioFormat = "pcm"
)

var AllMediaAudioFormats = []MediaAudioFormat{
	MediaAudioFormatWav,
	MediaAudioFormatMp3,
	MediaAudioFormatFlac,
	MediaAudioFormatAac,
	MediaAudioFormatOpus,
	MediaAudioFormatPcm,
}

func ParseMediaAudioFormat(s string) (MediaAudioFormat, bool) {
	switch MediaAudioFormat(s) {
	case MediaAudioFormatWav,
		MediaAudioFormatMp3,
		MediaAudioFormatFlac,
		MediaAudioFormatAac,
		MediaAudioFormatOpus,
		MediaAudioFormatPcm:
		return MediaAudioFormat(s), true
	default:
		return "", false
	}
}

func (f *MediaAudioFormat) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAudioFormat", ParseMediaAudioFormat, f)
}

type MediaAudioAccountRequest struct {
	Id         Id     `json:"id"`
	Connection string `json:"connection"`
	Revision   int64  `json:"revision"`
}

type MediaSpeakersRequestSpeakers struct {
	Id    SpeakerId `json:"id"`
	Voice VoiceId   `json:"voice"`
}

type MediaSpeakersRequestSegments struct {
	Speaker SpeakerId `json:"speaker"`
	Text    string    `json:"text"`
}

type MediaSpeakersRequest struct {
	Id         Id                             `json:"id"`
	Connection string                         `json:"connection"`
	Revision   int64                          `json:"revision"`
	Speakers   []MediaSpeakersRequestSpeakers `json:"speakers"`
	Segments   []MediaSpeakersRequestSegments `json:"segments"`
	Format     MediaAudioFormat               `json:"format"`
}

func (r MediaSpeakersRequest) MarshalJSON() ([]byte, error) {
	type alias MediaSpeakersRequest
	cp := alias(r)
	cp.Speakers = NonNilSlice(cp.Speakers)
	cp.Segments = NonNilSlice(cp.Segments)
	return json.Marshal(cp)
}

type MediaVoiceDesignRequest struct {
	Id          Id               `json:"id"`
	Connection  string           `json:"connection"`
	Revision    int64            `json:"revision"`
	Text        string           `json:"text"`
	Instruction string           `json:"instruction"`
	Format      MediaAudioFormat `json:"format"`
}

type MediaCloneRequest struct {
	Id         Id      `json:"id"`
	Connection string  `json:"connection"`
	Revision   int64   `json:"revision"`
	Input      string  `json:"input"`
	Name       *string `json:"name,omitempty"`
	Consent    LitTrue `json:"consent"`
}

type MediaTranscriptionRequest struct {
	Id          Id        `json:"id"`
	Connection  string    `json:"connection"`
	Revision    int64     `json:"revision"`
	Input       string    `json:"input"`
	AllowUpload LitTrue   `json:"allowUpload"`
	Diarize     *bool     `json:"diarize,omitempty"`
	Keyterms    *[]string `json:"keyterms,omitempty"`
	Streaming   *bool     `json:"streaming,omitempty"`
}

type MediaAudioRequestKind string

const (
	MediaAudioRequestKindSpeakers      MediaAudioRequestKind = "speakers"
	MediaAudioRequestKindVoiceDesign   MediaAudioRequestKind = "voiceDesign"
	MediaAudioRequestKindClone         MediaAudioRequestKind = "clone"
	MediaAudioRequestKindTranscription MediaAudioRequestKind = "transcription"
)

// MediaAudioRequest is internally tagged by "kind": speakers | voiceDesign | clone | transcription.
type MediaAudioRequest struct {
	Kind          MediaAudioRequestKind      `json:"kind"`
	Speakers      *MediaSpeakersRequest      `json:"-"`
	VoiceDesign   *MediaVoiceDesignRequest   `json:"-"`
	Clone         *MediaCloneRequest         `json:"-"`
	Transcription *MediaTranscriptionRequest `json:"-"`
}

func NewMediaAudioRequestSpeakers(r MediaSpeakersRequest) MediaAudioRequest {
	return MediaAudioRequest{Kind: MediaAudioRequestKindSpeakers, Speakers: &r}
}

func NewMediaAudioRequestVoiceDesign(r MediaVoiceDesignRequest) MediaAudioRequest {
	return MediaAudioRequest{Kind: MediaAudioRequestKindVoiceDesign, VoiceDesign: &r}
}

func NewMediaAudioRequestClone(r MediaCloneRequest) MediaAudioRequest {
	return MediaAudioRequest{Kind: MediaAudioRequestKindClone, Clone: &r}
}

func NewMediaAudioRequestTranscription(r MediaTranscriptionRequest) MediaAudioRequest {
	return MediaAudioRequest{Kind: MediaAudioRequestKindTranscription, Transcription: &r}
}

func (r MediaAudioRequest) MarshalJSON() ([]byte, error) {
	switch r.Kind {
	case MediaAudioRequestKindSpeakers:
		if r.Speakers == nil {
			return nil, fmt.Errorf("MediaAudioRequest(speakers): nil payload")
		}
		type raw MediaSpeakersRequest
		cp := raw(*r.Speakers)
		cp.Speakers = NonNilSlice(cp.Speakers)
		cp.Segments = NonNilSlice(cp.Segments)
		return json.Marshal(struct {
			Kind MediaAudioRequestKind `json:"kind"`
			raw
		}{r.Kind, cp})
	case MediaAudioRequestKindVoiceDesign:
		if r.VoiceDesign == nil {
			return nil, fmt.Errorf("MediaAudioRequest(voiceDesign): nil payload")
		}
		return json.Marshal(struct {
			Kind MediaAudioRequestKind `json:"kind"`
			*MediaVoiceDesignRequest
		}{r.Kind, r.VoiceDesign})
	case MediaAudioRequestKindClone:
		if r.Clone == nil {
			return nil, fmt.Errorf("MediaAudioRequest(clone): nil payload")
		}
		return json.Marshal(struct {
			Kind MediaAudioRequestKind `json:"kind"`
			*MediaCloneRequest
		}{r.Kind, r.Clone})
	case MediaAudioRequestKindTranscription:
		if r.Transcription == nil {
			return nil, fmt.Errorf("MediaAudioRequest(transcription): nil payload")
		}
		return json.Marshal(struct {
			Kind MediaAudioRequestKind `json:"kind"`
			*MediaTranscriptionRequest
		}{r.Kind, r.Transcription})
	default:
		return nil, fmt.Errorf("MediaAudioRequest: unknown kind %q", r.Kind)
	}
}

func (r *MediaAudioRequest) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MediaAudioRequestKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*r = MediaAudioRequest{Kind: tag.Kind}
	switch tag.Kind {
	case MediaAudioRequestKindSpeakers:
		var v MediaSpeakersRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Speakers = &v
	case MediaAudioRequestKindVoiceDesign:
		var v MediaVoiceDesignRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.VoiceDesign = &v
	case MediaAudioRequestKindClone:
		var v MediaCloneRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Clone = &v
	case MediaAudioRequestKindTranscription:
		var v MediaTranscriptionRequest
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		r.Transcription = &v
	default:
		return fmt.Errorf("MediaAudioRequest: unknown kind %q", tag.Kind)
	}
	return nil
}

type MediaAudioVoice struct {
	Id               string   `json:"id"`
	Name             string   `json:"name"`
	CreatedAtSeconds JsNumber `json:"createdAtSeconds"`
}

type MediaAudioSegment struct {
	Speaker string   `json:"speaker"`
	Text    string   `json:"text"`
	Start   JsNumber `json:"start"`
	End     JsNumber `json:"end"`
}

type MediaAudioResultKind string

const (
	MediaAudioResultKindClone         MediaAudioResultKind = "clone"
	MediaAudioResultKindTranscription MediaAudioResultKind = "transcription"
)

// MediaAudioResult is internally tagged by "kind": clone | transcription.
type MediaAudioResult struct {
	Kind     MediaAudioResultKind `json:"kind"`
	Voice    *MediaAudioVoice     `json:"voice,omitempty"`
	Text     string               `json:"text,omitempty"`
	Segments []MediaAudioSegment  `json:"segments,omitempty"`
}

func NewMediaAudioResultClone(voice MediaAudioVoice) MediaAudioResult {
	return MediaAudioResult{Kind: MediaAudioResultKindClone, Voice: &voice}
}

func NewMediaAudioResultTranscription(text string, segments []MediaAudioSegment) MediaAudioResult {
	return MediaAudioResult{Kind: MediaAudioResultKindTranscription, Text: text, Segments: segments}
}

func (r MediaAudioResult) MarshalJSON() ([]byte, error) {
	switch r.Kind {
	case MediaAudioResultKindClone:
		if r.Voice == nil {
			return nil, fmt.Errorf("MediaAudioResult(clone): nil voice")
		}
		return json.Marshal(struct {
			Kind  MediaAudioResultKind `json:"kind"`
			Voice MediaAudioVoice      `json:"voice"`
		}{r.Kind, *r.Voice})
	case MediaAudioResultKindTranscription:
		return json.Marshal(struct {
			Kind     MediaAudioResultKind `json:"kind"`
			Text     string               `json:"text"`
			Segments []MediaAudioSegment  `json:"segments"`
		}{r.Kind, r.Text, NonNilSlice(r.Segments)})
	default:
		return nil, fmt.Errorf("MediaAudioResult: unknown kind %q", r.Kind)
	}
}

func (r *MediaAudioResult) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MediaAudioResultKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case MediaAudioResultKindClone:
		var v struct {
			Voice MediaAudioVoice `json:"voice"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*r = MediaAudioResult{Kind: tag.Kind, Voice: &v.Voice}
		return nil
	case MediaAudioResultKindTranscription:
		var v struct {
			Text     string              `json:"text"`
			Segments []MediaAudioSegment `json:"segments"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*r = MediaAudioResult{Kind: tag.Kind, Text: v.Text, Segments: v.Segments}
		return nil
	default:
		return fmt.Errorf("MediaAudioResult: unknown kind %q", tag.Kind)
	}
}

type MediaSourceKind string

const (
	MediaSourceKindUser         MediaSourceKind = "user"
	MediaSourceKindOrchestrator MediaSourceKind = "orchestrator"
)

// MediaSource is internally tagged by "kind": user | orchestrator.
type MediaSource struct {
	Kind    MediaSourceKind `json:"kind"`
	Agent   string          `json:"agent,omitempty"`
	Channel string          `json:"channel,omitempty"`
}

func MediaSourceUser() MediaSource {
	return MediaSource{Kind: MediaSourceKindUser}
}

func MediaSourceOrchestrator(agent, channel string) MediaSource {
	return MediaSource{Kind: MediaSourceKindOrchestrator, Agent: agent, Channel: channel}
}

func (s MediaSource) MarshalJSON() ([]byte, error) {
	switch s.Kind {
	case MediaSourceKindUser:
		return json.Marshal(struct {
			Kind MediaSourceKind `json:"kind"`
		}{s.Kind})
	case MediaSourceKindOrchestrator:
		return json.Marshal(struct {
			Kind    MediaSourceKind `json:"kind"`
			Agent   string          `json:"agent"`
			Channel string          `json:"channel"`
		}{s.Kind, s.Agent, s.Channel})
	default:
		return nil, fmt.Errorf("MediaSource: unknown kind %q", s.Kind)
	}
}

func (s *MediaSource) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MediaSourceKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case MediaSourceKindUser:
		*s = MediaSource{Kind: tag.Kind}
		return nil
	case MediaSourceKindOrchestrator:
		var v struct {
			Agent   string `json:"agent"`
			Channel string `json:"channel"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*s = MediaSource{Kind: tag.Kind, Agent: v.Agent, Channel: v.Channel}
		return nil
	default:
		return fmt.Errorf("MediaSource: unknown kind %q", tag.Kind)
	}
}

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

var AllMediaPhases = []MediaPhase{
	MediaPhaseQueued,
	MediaPhaseGenerating,
	MediaPhaseDownloading,
	MediaPhaseReady,
	MediaPhaseFailed,
	MediaPhaseUnknown,
	MediaPhaseCanceled,
	MediaPhaseDownloadFailed,
}

func ParseMediaPhase(s string) (MediaPhase, bool) {
	switch MediaPhase(s) {
	case MediaPhaseQueued,
		MediaPhaseGenerating,
		MediaPhaseDownloading,
		MediaPhaseReady,
		MediaPhaseFailed,
		MediaPhaseUnknown,
		MediaPhaseCanceled,
		MediaPhaseDownloadFailed:
		return MediaPhase(s), true
	default:
		return "", false
	}
}

func (p *MediaPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaPhase", ParseMediaPhase, p)
}

type MediaAudioMetadataSource string

const (
	MediaAudioMetadataSourceFile     MediaAudioMetadataSource = "file"
	MediaAudioMetadataSourceProvider MediaAudioMetadataSource = "provider"
)

var AllMediaAudioMetadataSources = []MediaAudioMetadataSource{
	MediaAudioMetadataSourceFile,
	MediaAudioMetadataSourceProvider,
}

func ParseMediaAudioMetadataSource(s string) (MediaAudioMetadataSource, bool) {
	switch MediaAudioMetadataSource(s) {
	case MediaAudioMetadataSourceFile, MediaAudioMetadataSourceProvider:
		return MediaAudioMetadataSource(s), true
	default:
		return "", false
	}
}

func (s *MediaAudioMetadataSource) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaAudioMetadataSource", ParseMediaAudioMetadataSource, s)
}

type MediaAudioMetadata struct {
	Source     MediaAudioMetadataSource `json:"source"`
	SampleRate *JsNumber                `json:"sampleRate,omitempty"`
	Duration   *JsNumber                `json:"duration,omitempty"`
	Channels   *int64                   `json:"channels,omitempty"`
	BitDepth   *int64                   `json:"bitDepth,omitempty"`
}

type MediaAudioUsage struct {
	InputCharacters   *int64    `json:"inputCharacters,omitempty"`
	PromptTokens      *int64    `json:"promptTokens,omitempty"`
	CompletionTokens  *int64    `json:"completionTokens,omitempty"`
	TotalTokens       *int64    `json:"totalTokens,omitempty"`
	InputAudioSeconds *JsNumber `json:"inputAudioSeconds,omitempty"`
}

type MediaInputKind string

const (
	MediaInputKindImage MediaInputKind = "image"
	MediaInputKindVideo MediaInputKind = "video"
	MediaInputKindAudio MediaInputKind = "audio"
)

var AllMediaInputKinds = []MediaInputKind{
	MediaInputKindImage,
	MediaInputKindVideo,
	MediaInputKindAudio,
}

func ParseMediaInputKind(s string) (MediaInputKind, bool) {
	switch MediaInputKind(s) {
	case MediaInputKindImage, MediaInputKindVideo, MediaInputKindAudio:
		return MediaInputKind(s), true
	default:
		return "", false
	}
}

func (k *MediaInputKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaInputKind", ParseMediaInputKind, k)
}

type MediaInputReference struct {
	Id   string         `json:"id"`
	Kind MediaInputKind `json:"kind"`
	Name string         `json:"name"`
	Mime string         `json:"mime"`
	Size int64          `json:"size"`
	Hash string         `json:"hash"`
}

type MediaAudioJobKind string

const (
	MediaAudioJobKindSpeakers      MediaAudioJobKind = "speakers"
	MediaAudioJobKindVoiceDesign   MediaAudioJobKind = "voiceDesign"
	MediaAudioJobKindClone         MediaAudioJobKind = "clone"
	MediaAudioJobKindTranscription MediaAudioJobKind = "transcription"
)

// MediaAudioJobBase holds the shared fields of all 4 MediaAudioJob variants.
type MediaAudioJobBase struct {
	Id               string               `json:"id"`
	Prompt           string               `json:"prompt"`
	Model            string               `json:"model"`
	Connection       string               `json:"connection"`
	Revision         int64                `json:"revision"`
	Source           MediaSource          `json:"source"`
	Phase            MediaPhase           `json:"phase"`
	PhaseText        string               `json:"phaseText"`
	Problem          string               `json:"problem"`
	Format           *MediaAudioFormat    `json:"format"`
	ContentType      *string              `json:"contentType"`
	Metadata         *MediaAudioMetadata  `json:"metadata,omitempty"`
	Usage            *MediaAudioUsage     `json:"usage,omitempty"`
	Input            *MediaInputReference `json:"input"`
	ResultInput      *MediaInputReference `json:"resultInput"`
	Attachment       *Attachment          `json:"attachment,omitempty"`
	PreviewInput     *string              `json:"previewInput"`
	Result           *MediaAudioResult    `json:"result"`
	CanCancel        bool                 `json:"canCancel"`
	CanRetryDownload bool                 `json:"canRetryDownload"`
	CanResume        bool                 `json:"canResume"`
	CanCleanup       bool                 `json:"canCleanup"`
	CanRelease       bool                 `json:"canRelease"`
	CreatedAt        int64                `json:"createdAt"`
	UpdatedAt        int64                `json:"updatedAt"`
}

// MediaAudioJob is internally tagged by "kind": speakers | voiceDesign | clone | transcription.
type MediaAudioJob struct {
	Kind MediaAudioJobKind `json:"kind"`
	MediaAudioJobBase
	SpeakersRequest      *MediaSpeakersRequest      `json:"-"`
	VoiceDesignRequest   *MediaVoiceDesignRequest   `json:"-"`
	CloneRequest         *MediaCloneRequest         `json:"-"`
	TranscriptionRequest *MediaTranscriptionRequest `json:"-"`
}

func (j MediaAudioJob) MarshalJSON() ([]byte, error) {
	switch j.Kind {
	case MediaAudioJobKindSpeakers:
		if j.SpeakersRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(speakers): nil request")
		}
		return json.Marshal(struct {
			Kind MediaAudioJobKind `json:"kind"`
			MediaAudioJobBase
			Request MediaSpeakersRequest `json:"request"`
		}{j.Kind, j.MediaAudioJobBase, *j.SpeakersRequest})
	case MediaAudioJobKindVoiceDesign:
		if j.VoiceDesignRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(voiceDesign): nil request")
		}
		return json.Marshal(struct {
			Kind MediaAudioJobKind `json:"kind"`
			MediaAudioJobBase
			Request MediaVoiceDesignRequest `json:"request"`
		}{j.Kind, j.MediaAudioJobBase, *j.VoiceDesignRequest})
	case MediaAudioJobKindClone:
		if j.CloneRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(clone): nil request")
		}
		return json.Marshal(struct {
			Kind MediaAudioJobKind `json:"kind"`
			MediaAudioJobBase
			Request MediaCloneRequest `json:"request"`
		}{j.Kind, j.MediaAudioJobBase, *j.CloneRequest})
	case MediaAudioJobKindTranscription:
		if j.TranscriptionRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(transcription): nil request")
		}
		return json.Marshal(struct {
			Kind MediaAudioJobKind `json:"kind"`
			MediaAudioJobBase
			Request MediaTranscriptionRequest `json:"request"`
		}{j.Kind, j.MediaAudioJobBase, *j.TranscriptionRequest})
	default:
		return nil, fmt.Errorf("MediaAudioJob: unknown kind %q", j.Kind)
	}
}

func (j *MediaAudioJob) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind MediaAudioJobKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	var base MediaAudioJobBase
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	*j = MediaAudioJob{Kind: tag.Kind, MediaAudioJobBase: base}
	switch tag.Kind {
	case MediaAudioJobKindSpeakers:
		var req struct {
			Request MediaSpeakersRequest `json:"request"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return err
		}
		j.SpeakersRequest = &req.Request
	case MediaAudioJobKindVoiceDesign:
		var req struct {
			Request MediaVoiceDesignRequest `json:"request"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return err
		}
		j.VoiceDesignRequest = &req.Request
	case MediaAudioJobKindClone:
		var req struct {
			Request MediaCloneRequest `json:"request"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return err
		}
		j.CloneRequest = &req.Request
	case MediaAudioJobKindTranscription:
		var req struct {
			Request MediaTranscriptionRequest `json:"request"`
		}
		if err := json.Unmarshal(data, &req); err != nil {
			return err
		}
		j.TranscriptionRequest = &req.Request
	default:
		return fmt.Errorf("MediaAudioJob: unknown kind %q", tag.Kind)
	}
	return nil
}

type MediaInputRequest struct {
	Kind MediaInputKind `json:"kind"`
	Name InputName      `json:"name"`
	Mime string         `json:"mime"`
	Size int64          `json:"size"`
}

type MediaInputPhase string

const (
	MediaInputPhaseReserved  MediaInputPhase = "reserved"
	MediaInputPhaseUploading MediaInputPhase = "uploading"
	MediaInputPhaseReady     MediaInputPhase = "ready"
	MediaInputPhaseFailed    MediaInputPhase = "failed"
	MediaInputPhaseDeleting  MediaInputPhase = "deleting"
)

var AllMediaInputPhases = []MediaInputPhase{
	MediaInputPhaseReserved,
	MediaInputPhaseUploading,
	MediaInputPhaseReady,
	MediaInputPhaseFailed,
	MediaInputPhaseDeleting,
}

func ParseMediaInputPhase(s string) (MediaInputPhase, bool) {
	switch MediaInputPhase(s) {
	case MediaInputPhaseReserved,
		MediaInputPhaseUploading,
		MediaInputPhaseReady,
		MediaInputPhaseFailed,
		MediaInputPhaseDeleting:
		return MediaInputPhase(s), true
	default:
		return "", false
	}
}

func (p *MediaInputPhase) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "MediaInputPhase", ParseMediaInputPhase, p)
}

type MediaInput struct {
	Id        string          `json:"id"`
	Kind      MediaInputKind  `json:"kind"`
	Name      string          `json:"name"`
	Mime      string          `json:"mime"`
	Size      int64           `json:"size"`
	Phase     MediaInputPhase `json:"phase"`
	Hash      *string         `json:"hash"`
	CreatedAt int64           `json:"createdAt"`
	ExpiresAt int64           `json:"expiresAt"`
	CanDelete bool            `json:"canDelete"`
}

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
	switch MediaImageFormat(s) {
	case MediaImageFormatText, MediaImageFormatLayout:
		return MediaImageFormat(s), true
	default:
		return "", false
	}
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
	switch MediaImageJobKind(s) {
	case MediaImageJobKindImage:
		return MediaImageJobKind(s), true
	default:
		return "", false
	}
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
	switch MediaUnderstandingStatus(s) {
	case MediaUnderstandingStatusCompleted, MediaUnderstandingStatusIncomplete:
		return MediaUnderstandingStatus(s), true
	default:
		return "", false
	}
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
	switch MediaUnderstandingResultIncompleteReason(s) {
	case MediaUnderstandingResultIncompleteReasonMaxOutputTokens:
		return MediaUnderstandingResultIncompleteReason(s), true
	default:
		return "", false
	}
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
	switch MediaUnderstandingJobKind(s) {
	case MediaUnderstandingJobKindUnderstanding:
		return MediaUnderstandingJobKind(s), true
	default:
		return "", false
	}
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
	switch MediaUnderstandingPhase(s) {
	case MediaUnderstandingPhaseAuthorized,
		MediaUnderstandingPhaseQueued,
		MediaUnderstandingPhaseUploading,
		MediaUnderstandingPhaseGenerating,
		MediaUnderstandingPhaseReady,
		MediaUnderstandingPhaseIncomplete,
		MediaUnderstandingPhaseFailed,
		MediaUnderstandingPhaseUnknown,
		MediaUnderstandingPhaseCanceled:
		return MediaUnderstandingPhase(s), true
	default:
		return "", false
	}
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
	switch MediaCleanup(s) {
	case MediaCleanupPending,
		MediaCleanupRunning,
		MediaCleanupDone,
		MediaCleanupBlocked,
		MediaCleanupUnknown:
		return MediaCleanup(s), true
	default:
		return "", false
	}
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
	switch MediaSpeechJobKind(s) {
	case MediaSpeechJobKindSpeech:
		return MediaSpeechJobKind(s), true
	default:
		return "", false
	}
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

// MediaJob is an untagged union of MediaImageJob | MediaUnderstandingJob | MediaSpeechJob | MediaAudioJob,
// discriminated on the wire by each variant's disjoint "kind" field.
type MediaJob struct {
	Image         *MediaImageJob         `json:"-"`
	Understanding *MediaUnderstandingJob `json:"-"`
	Speech        *MediaSpeechJob        `json:"-"`
	Audio         *MediaAudioJob         `json:"-"`
}

func NewMediaJobImage(j MediaImageJob) MediaJob {
	return MediaJob{Image: &j}
}

func NewMediaJobUnderstanding(j MediaUnderstandingJob) MediaJob {
	return MediaJob{Understanding: &j}
}

func NewMediaJobSpeech(j MediaSpeechJob) MediaJob {
	return MediaJob{Speech: &j}
}

func NewMediaJobAudio(j MediaAudioJob) MediaJob {
	return MediaJob{Audio: &j}
}

func (j MediaJob) MarshalJSON() ([]byte, error) {
	switch {
	case j.Image != nil:
		return json.Marshal(j.Image)
	case j.Understanding != nil:
		return json.Marshal(j.Understanding)
	case j.Speech != nil:
		return json.Marshal(j.Speech)
	case j.Audio != nil:
		return json.Marshal(j.Audio)
	default:
		return nil, fmt.Errorf("MediaJob: no variant set")
	}
}

func (j *MediaJob) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	*j = MediaJob{}
	switch tag.Kind {
	case string(MediaImageJobKindImage):
		var v MediaImageJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Image = &v
	case string(MediaUnderstandingJobKindUnderstanding):
		var v MediaUnderstandingJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Understanding = &v
	case string(MediaSpeechJobKindSpeech):
		var v MediaSpeechJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Speech = &v
	case string(MediaAudioJobKindSpeakers),
		string(MediaAudioJobKindVoiceDesign),
		string(MediaAudioJobKindClone),
		string(MediaAudioJobKindTranscription):
		var v MediaAudioJob
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		j.Audio = &v
	default:
		return fmt.Errorf("MediaJob: unknown kind %q", tag.Kind)
	}
	return nil
}

type MediaJobRequest struct {
	Id string `json:"id"`
}

type FactMediaChanged struct {
	At   int64      `json:"at"`
	Jobs []MediaJob `json:"jobs"`
}

func (f FactMediaChanged) MarshalJSON() ([]byte, error) {
	type alias FactMediaChanged
	cp := alias(f)
	cp.Jobs = NonNilSlice(cp.Jobs)
	return json.Marshal(cp)
}

type JobKind string

const (
	JobKindImage         JobKind = "image"
	JobKindUnderstanding JobKind = "understanding"
	JobKindSpeech        JobKind = "speech"
	JobKindSpeakers      JobKind = "speakers"
	JobKindVoiceDesign   JobKind = "voiceDesign"
	JobKindClone         JobKind = "clone"
	JobKindTranscription JobKind = "transcription"
)

var AllJobKinds = []JobKind{
	JobKindImage,
	JobKindUnderstanding,
	JobKindSpeech,
	JobKindSpeakers,
	JobKindVoiceDesign,
	JobKindClone,
	JobKindTranscription,
}

func ParseJobKind(s string) (JobKind, bool) {
	switch JobKind(s) {
	case JobKindImage,
		JobKindUnderstanding,
		JobKindSpeech,
		JobKindSpeakers,
		JobKindVoiceDesign,
		JobKindClone,
		JobKindTranscription:
		return JobKind(s), true
	default:
		return "", false
	}
}

func (k *JobKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "JobKind", ParseJobKind, k)
}

// LibraryOriginFetchedFrom is an untagged union: `{"url":"..."}` or `{"path":"..."}`.
type LibraryOriginFetchedFrom struct {
	Url  *string `json:"url,omitempty"`
	Path *string `json:"path,omitempty"`
}

func LibraryOriginFetchedFromUrl(url string) LibraryOriginFetchedFrom {
	return LibraryOriginFetchedFrom{Url: &url}
}

func LibraryOriginFetchedFromPath(path string) LibraryOriginFetchedFrom {
	return LibraryOriginFetchedFrom{Path: &path}
}

func (f LibraryOriginFetchedFrom) MarshalJSON() ([]byte, error) {
	if f.Url != nil {
		return json.Marshal(struct {
			Url string `json:"url"`
		}{*f.Url})
	}
	if f.Path != nil {
		return json.Marshal(struct {
			Path string `json:"path"`
		}{*f.Path})
	}
	return nil, fmt.Errorf("LibraryOriginFetchedFrom: neither url nor path set")
}

func (f *LibraryOriginFetchedFrom) UnmarshalJSON(data []byte) error {
	var raw struct {
		Url  *string `json:"url"`
		Path *string `json:"path"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	if raw.Url != nil {
		*f = LibraryOriginFetchedFrom{Url: raw.Url}
		return nil
	}
	if raw.Path != nil {
		*f = LibraryOriginFetchedFrom{Path: raw.Path}
		return nil
	}
	return fmt.Errorf("LibraryOriginFetchedFrom: expected url or path")
}

type LibraryOriginKind string

const (
	LibraryOriginKindGenerated LibraryOriginKind = "generated"
	LibraryOriginKindUploaded  LibraryOriginKind = "uploaded"
	LibraryOriginKindFetched   LibraryOriginKind = "fetched"
)

var AllLibraryOriginKinds = []LibraryOriginKind{
	LibraryOriginKindGenerated,
	LibraryOriginKindUploaded,
	LibraryOriginKindFetched,
}

func ParseLibraryOriginKind(s string) (LibraryOriginKind, bool) {
	switch LibraryOriginKind(s) {
	case LibraryOriginKindGenerated, LibraryOriginKindUploaded, LibraryOriginKindFetched:
		return LibraryOriginKind(s), true
	default:
		return "", false
	}
}

func (k *LibraryOriginKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "LibraryOriginKind", ParseLibraryOriginKind, k)
}

// LibraryOrigin is internally tagged by "kind": generated | uploaded | fetched.
type LibraryOrigin struct {
	Kind    LibraryOriginKind         `json:"kind"`
	Job     string                    `json:"job,omitempty"`
	JobKind *JobKind                  `json:"jobKind,omitempty"`
	Channel *string                   `json:"channel,omitempty"`
	Message *MessageId                `json:"message,omitempty"`
	Agent   string                    `json:"agent,omitempty"`
	Session *SessionId                `json:"session,omitempty"`
	From    *LibraryOriginFetchedFrom `json:"from,omitempty"`
}

func LibraryOriginGenerated(job string, jobKind JobKind) LibraryOrigin {
	return LibraryOrigin{Kind: LibraryOriginKindGenerated, Job: job, JobKind: &jobKind}
}

func LibraryOriginUploaded(channel *string, message *MessageId) LibraryOrigin {
	return LibraryOrigin{Kind: LibraryOriginKindUploaded, Channel: channel, Message: message}
}

func LibraryOriginFetched(agent string, session *SessionId, from LibraryOriginFetchedFrom) LibraryOrigin {
	return LibraryOrigin{Kind: LibraryOriginKindFetched, Agent: agent, Session: session, From: &from}
}

func (o LibraryOrigin) MarshalJSON() ([]byte, error) {
	switch o.Kind {
	case LibraryOriginKindGenerated:
		if o.JobKind == nil {
			return nil, fmt.Errorf("LibraryOrigin(generated): missing jobKind")
		}
		return json.Marshal(struct {
			Kind    LibraryOriginKind `json:"kind"`
			Job     string            `json:"job"`
			JobKind JobKind           `json:"jobKind"`
		}{o.Kind, o.Job, *o.JobKind})
	case LibraryOriginKindUploaded:
		return json.Marshal(struct {
			Kind    LibraryOriginKind `json:"kind"`
			Channel *string           `json:"channel,omitempty"`
			Message *MessageId        `json:"message,omitempty"`
		}{o.Kind, o.Channel, o.Message})
	case LibraryOriginKindFetched:
		if o.From == nil {
			return nil, fmt.Errorf("LibraryOrigin(fetched): missing from")
		}
		return json.Marshal(struct {
			Kind    LibraryOriginKind        `json:"kind"`
			Agent   string                   `json:"agent"`
			Session *SessionId               `json:"session,omitempty"`
			From    LibraryOriginFetchedFrom `json:"from"`
		}{o.Kind, o.Agent, o.Session, *o.From})
	default:
		return nil, fmt.Errorf("LibraryOrigin: unknown kind %q", o.Kind)
	}
}

func (o *LibraryOrigin) UnmarshalJSON(data []byte) error {
	var tag struct {
		Kind LibraryOriginKind `json:"kind"`
	}
	if err := json.Unmarshal(data, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case LibraryOriginKindGenerated:
		var v struct {
			Job     string   `json:"job"`
			JobKind *JobKind `json:"jobKind"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.JobKind == nil {
			return fmt.Errorf("LibraryOrigin(generated): missing jobKind")
		}
		*o = LibraryOrigin{Kind: tag.Kind, Job: v.Job, JobKind: v.JobKind}
		return nil
	case LibraryOriginKindUploaded:
		var v struct {
			Channel *string    `json:"channel,omitempty"`
			Message *MessageId `json:"message,omitempty"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		*o = LibraryOrigin{Kind: tag.Kind, Channel: v.Channel, Message: v.Message}
		return nil
	case LibraryOriginKindFetched:
		var v struct {
			Agent   string                    `json:"agent"`
			Session *SessionId                `json:"session,omitempty"`
			From    *LibraryOriginFetchedFrom `json:"from"`
		}
		if err := json.Unmarshal(data, &v); err != nil {
			return err
		}
		if v.From == nil {
			return fmt.Errorf("LibraryOrigin(fetched): missing from")
		}
		*o = LibraryOrigin{Kind: tag.Kind, Agent: v.Agent, Session: v.Session, From: v.From}
		return nil
	default:
		return fmt.Errorf("LibraryOrigin: unknown kind %q", tag.Kind)
	}
}

type LibraryItem struct {
	Attachment Attachment    `json:"attachment"`
	Origin     LibraryOrigin `json:"origin"`
	AddedAt    int64         `json:"addedAt"`
	LastAt     int64         `json:"lastAt"`
}

type LibraryFileKind string

const (
	LibraryFileKindImage LibraryFileKind = "image"
	LibraryFileKindAudio LibraryFileKind = "audio"
	LibraryFileKindVideo LibraryFileKind = "video"
	LibraryFileKindOther LibraryFileKind = "other"
)

var AllLibraryFileKinds = []LibraryFileKind{
	LibraryFileKindImage,
	LibraryFileKindAudio,
	LibraryFileKindVideo,
	LibraryFileKindOther,
}

func ParseLibraryFileKind(s string) (LibraryFileKind, bool) {
	switch LibraryFileKind(s) {
	case LibraryFileKindImage, LibraryFileKindAudio, LibraryFileKindVideo, LibraryFileKindOther:
		return LibraryFileKind(s), true
	default:
		return "", false
	}
}

func (k *LibraryFileKind) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "LibraryFileKind", ParseLibraryFileKind, k)
}

type LibrarySort string

const (
	LibrarySortRecent LibrarySort = "recent"
	LibrarySortName   LibrarySort = "name"
	LibrarySortSize   LibrarySort = "size"
)

var AllLibrarySorts = []LibrarySort{
	LibrarySortRecent,
	LibrarySortName,
	LibrarySortSize,
}

func ParseLibrarySort(s string) (LibrarySort, bool) {
	switch LibrarySort(s) {
	case LibrarySortRecent, LibrarySortName, LibrarySortSize:
		return LibrarySort(s), true
	default:
		return "", false
	}
}

func (s *LibrarySort) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "LibrarySort", ParseLibrarySort, s)
}

type LibraryListRequest struct {
	Origin *LibraryOriginKind `json:"origin,omitempty"`
	Type   *LibraryFileKind   `json:"type,omitempty"`
	Text   *string            `json:"text,omitempty"`
	Sort   *LibrarySort       `json:"sort,omitempty"`
}

// LibraryAddRequest adds a library item; exactly one of Attachment, Url, or Path must be set.
type LibraryAddRequest struct {
	Attachment *string `json:"attachment,omitempty"`
	Url        *string `json:"url,omitempty"`
	Path       *string `json:"path,omitempty"`
	Name       *string `json:"name,omitempty"`
}

type MediaInputAdoptInput struct {
	Attachment string `json:"attachment"`
}

type LibraryItemDeleteInput struct {
	Id string `json:"id"`
}

type MediaSummary struct {
	ActiveCount int64    `json:"activeCount"`
	ActiveIds   []string `json:"activeIds"`
}

func (s MediaSummary) MarshalJSON() ([]byte, error) {
	type alias MediaSummary
	cp := alias(s)
	cp.ActiveIds = NonNilSlice(cp.ActiveIds)
	return json.Marshal(cp)
}

// MediaInputFileInput identifies a media input (`media.input.file`); denies unknown JSON fields.
type MediaInputFileInput struct {
	Id string `json:"id"`
}

func (i *MediaInputFileInput) UnmarshalJSON(data []byte) error {
	type alias MediaInputFileInput
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var tmp alias
	if err := dec.Decode(&tmp); err != nil {
		return err
	}
	*i = MediaInputFileInput(tmp)
	return nil
}

// MediaInputUploadFileInput specifies a local file to keep as media input `id` (`media.input.uploadFile`); denies unknown JSON fields.
type MediaInputUploadFileInput struct {
	Id   string `json:"id"`
	Path string `json:"path"`
}

func (i *MediaInputUploadFileInput) UnmarshalJSON(data []byte) error {
	type alias MediaInputUploadFileInput
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var tmp alias
	if err := dec.Decode(&tmp); err != nil {
		return err
	}
	*i = MediaInputUploadFileInput(tmp)
	return nil
}
