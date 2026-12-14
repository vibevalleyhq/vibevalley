package protocol

import (
	"encoding/json"
	"fmt"
)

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
	return ParseWireEnum(s, AllMediaAudioFormats)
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
		return MarshalTagged("MediaAudioRequest", "kind", r.Kind, r.Speakers)
	case MediaAudioRequestKindVoiceDesign:
		return MarshalTagged("MediaAudioRequest", "kind", r.Kind, r.VoiceDesign)
	case MediaAudioRequestKindClone:
		return MarshalTagged("MediaAudioRequest", "kind", r.Kind, r.Clone)
	case MediaAudioRequestKindTranscription:
		return MarshalTagged("MediaAudioRequest", "kind", r.Kind, r.Transcription)
	default:
		return nil, fmt.Errorf("MediaAudioRequest: unknown kind %q", r.Kind)
	}
}

func (r *MediaAudioRequest) UnmarshalJSON(data []byte) error {
	t, err := UnmarshalKindTag[MediaAudioRequestKind](data)
	if err != nil {
		return err
	}
	*r = MediaAudioRequest{Kind: t}
	switch t {
	case MediaAudioRequestKindSpeakers:
		return UnmarshalTagged(data, &r.Speakers)
	case MediaAudioRequestKindVoiceDesign:
		return UnmarshalTagged(data, &r.VoiceDesign)
	case MediaAudioRequestKindClone:
		return UnmarshalTagged(data, &r.Clone)
	case MediaAudioRequestKindTranscription:
		return UnmarshalTagged(data, &r.Transcription)
	default:
		return fmt.Errorf("MediaAudioRequest: unknown kind %q", t)
	}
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
		return MarshalTaggedValue("kind", r.Kind, struct {
			Voice MediaAudioVoice `json:"voice"`
		}{*r.Voice})
	case MediaAudioResultKindTranscription:
		return MarshalTaggedValue("kind", r.Kind, struct {
			Text     string              `json:"text"`
			Segments []MediaAudioSegment `json:"segments"`
		}{r.Text, NonNilSlice(r.Segments)})
	default:
		return nil, fmt.Errorf("MediaAudioResult: unknown kind %q", r.Kind)
	}
}

func (r *MediaAudioResult) UnmarshalJSON(data []byte) error {
	type alias MediaAudioResult
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case MediaAudioResultKindClone:
		voice := MediaAudioVoice{}
		if raw.Voice != nil {
			voice = *raw.Voice
		}
		*r = MediaAudioResult{Kind: raw.Kind, Voice: &voice}
	case MediaAudioResultKindTranscription:
		*r = MediaAudioResult{Kind: raw.Kind, Text: raw.Text, Segments: raw.Segments}
	default:
		return fmt.Errorf("MediaAudioResult: unknown kind %q", raw.Kind)
	}
	return nil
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
		return MarshalTagOnly("kind", s.Kind)
	case MediaSourceKindOrchestrator:
		return MarshalTaggedValue("kind", s.Kind, struct {
			Agent   string `json:"agent"`
			Channel string `json:"channel"`
		}{s.Agent, s.Channel})
	default:
		return nil, fmt.Errorf("MediaSource: unknown kind %q", s.Kind)
	}
}

func (s *MediaSource) UnmarshalJSON(data []byte) error {
	type alias MediaSource
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case MediaSourceKindUser:
		*s = MediaSource{Kind: raw.Kind}
	case MediaSourceKindOrchestrator:
		*s = MediaSource{Kind: raw.Kind, Agent: raw.Agent, Channel: raw.Channel}
	default:
		return fmt.Errorf("MediaSource: unknown kind %q", raw.Kind)
	}
	return nil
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
	return ParseWireEnum(s, AllMediaPhases)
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
	return ParseWireEnum(s, AllMediaAudioMetadataSources)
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
	return ParseWireEnum(s, AllMediaInputKinds)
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
	var req any
	switch j.Kind {
	case MediaAudioJobKindSpeakers:
		if j.SpeakersRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(speakers): nil request")
		}
		req = *j.SpeakersRequest
	case MediaAudioJobKindVoiceDesign:
		if j.VoiceDesignRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(voiceDesign): nil request")
		}
		req = *j.VoiceDesignRequest
	case MediaAudioJobKindClone:
		if j.CloneRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(clone): nil request")
		}
		req = *j.CloneRequest
	case MediaAudioJobKindTranscription:
		if j.TranscriptionRequest == nil {
			return nil, fmt.Errorf("MediaAudioJob(transcription): nil request")
		}
		req = *j.TranscriptionRequest
	default:
		return nil, fmt.Errorf("MediaAudioJob: unknown kind %q", j.Kind)
	}
	return json.Marshal(struct {
		Kind MediaAudioJobKind `json:"kind"`
		MediaAudioJobBase
		Request any `json:"request"`
	}{j.Kind, j.MediaAudioJobBase, req})
}

func (j *MediaAudioJob) UnmarshalJSON(data []byte) error {
	var hdr struct {
		Kind    MediaAudioJobKind `json:"kind"`
		Request json.RawMessage   `json:"request"`
	}
	if err := json.Unmarshal(data, &hdr); err != nil {
		return err
	}
	var base MediaAudioJobBase
	if err := json.Unmarshal(data, &base); err != nil {
		return err
	}
	*j = MediaAudioJob{Kind: hdr.Kind, MediaAudioJobBase: base}
	switch hdr.Kind {
	case MediaAudioJobKindSpeakers:
		return UnmarshalTagged(hdr.Request, &j.SpeakersRequest)
	case MediaAudioJobKindVoiceDesign:
		return UnmarshalTagged(hdr.Request, &j.VoiceDesignRequest)
	case MediaAudioJobKindClone:
		return UnmarshalTagged(hdr.Request, &j.CloneRequest)
	case MediaAudioJobKindTranscription:
		return UnmarshalTagged(hdr.Request, &j.TranscriptionRequest)
	default:
		return fmt.Errorf("MediaAudioJob: unknown kind %q", hdr.Kind)
	}
}
