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
	return ParseWireEnum(s, AllMediaInputPhases)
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
	kind, err := UnmarshalKindTag[string](data)
	if err != nil {
		return err
	}
	*j = MediaJob{}
	switch kind {
	case string(MediaImageJobKindImage):
		return UnmarshalTagged(data, &j.Image)
	case string(MediaUnderstandingJobKindUnderstanding):
		return UnmarshalTagged(data, &j.Understanding)
	case string(MediaSpeechJobKindSpeech):
		return UnmarshalTagged(data, &j.Speech)
	case string(MediaAudioJobKindSpeakers),
		string(MediaAudioJobKindVoiceDesign),
		string(MediaAudioJobKindClone),
		string(MediaAudioJobKindTranscription):
		return UnmarshalTagged(data, &j.Audio)
	default:
		return fmt.Errorf("MediaJob: unknown kind %q", kind)
	}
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
	return ParseWireEnum(s, AllJobKinds)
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
	return ParseWireEnum(s, AllLibraryOriginKinds)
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
	type alias LibraryOrigin
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Kind {
	case LibraryOriginKindGenerated:
		if raw.JobKind == nil {
			return fmt.Errorf("LibraryOrigin(generated): missing jobKind")
		}
		*o = LibraryOrigin{Kind: raw.Kind, Job: raw.Job, JobKind: raw.JobKind}
	case LibraryOriginKindUploaded:
		*o = LibraryOrigin{Kind: raw.Kind, Channel: raw.Channel, Message: raw.Message}
	case LibraryOriginKindFetched:
		if raw.From == nil {
			return fmt.Errorf("LibraryOrigin(fetched): missing from")
		}
		*o = LibraryOrigin{Kind: raw.Kind, Agent: raw.Agent, Session: raw.Session, From: raw.From}
	default:
		return fmt.Errorf("LibraryOrigin: unknown kind %q", raw.Kind)
	}
	return nil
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
	return ParseWireEnum(s, AllLibraryFileKinds)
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
	return ParseWireEnum(s, AllLibrarySorts)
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
		return MarshalTaggedValue("type", e.Type, struct {
			SampleRate int64 `json:"sampleRate"`
			Channels   int64 `json:"channels"`
			BitDepth   int64 `json:"bitDepth"`
		}{e.SampleRate, e.Channels, e.BitDepth})
	case MediaSpeechEventTypeAudio:
		return MarshalTaggedValue("type", e.Type, struct {
			Sequence int64  `json:"sequence"`
			Audio    string `json:"audio"`
		}{e.Sequence, e.Audio})
	case MediaSpeechEventTypeDone, MediaSpeechEventTypeFailed:
		return MarshalTagOnly("type", e.Type)
	default:
		return nil, fmt.Errorf("MediaSpeechEvent: unknown type %q", e.Type)
	}
}

func (e *MediaSpeechEvent) UnmarshalJSON(data []byte) error {
	type alias MediaSpeechEvent
	var raw alias
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	switch raw.Type {
	case MediaSpeechEventTypeFormat:
		*e = MediaSpeechEvent{Type: raw.Type, SampleRate: raw.SampleRate, Channels: raw.Channels, BitDepth: raw.BitDepth}
	case MediaSpeechEventTypeAudio:
		*e = MediaSpeechEvent{Type: raw.Type, Sequence: raw.Sequence, Audio: raw.Audio}
	case MediaSpeechEventTypeDone, MediaSpeechEventTypeFailed:
		*e = MediaSpeechEvent{Type: raw.Type}
	default:
		return fmt.Errorf("MediaSpeechEvent: unknown type %q", raw.Type)
	}
	return nil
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

type CallState string

const (
	CallStateIdle       CallState = "idle"
	CallStateConnecting CallState = "connecting"
	CallStateLive       CallState = "live"
	CallStateEnding     CallState = "ending"
	CallStateError      CallState = "error"
)

var AllCallStates = []CallState{
	CallStateIdle,
	CallStateConnecting,
	CallStateLive,
	CallStateEnding,
	CallStateError,
}

func ParseCallState(s string) (CallState, bool) {
	return ParseWireEnum(s, AllCallStates)
}

func (c *CallState) UnmarshalJSON(data []byte) error {
	return unmarshalWireEnum(data, "CallState", ParseCallState, c)
}

type FactCallChanged struct {
	At     int64     `json:"at"`
	State  CallState `json:"state"`
	Reason string    `json:"reason"`
}

type VoiceCall struct {
	AgentId string `json:"agentId"`
}

type VoiceGrant struct {
	Channel string `json:"channel"`
	Uid     string `json:"uid"`
}

// VoiceCallStatus projects live full-duplex MOSS Live call state onto InboxSlice and voice.call.* RPCs.
type VoiceCallStatus struct {
	State            CallState `json:"state"`
	TurnPhase        string    `json:"turnPhase,omitempty"`
	SessionId        string    `json:"sessionId,omitempty"`
	AgentId          string    `json:"agentId,omitempty"`
	Muted            bool      `json:"muted"`
	MicSilentWarning bool      `json:"micSilentWarning,omitempty"`
	Heard            string    `json:"heard,omitempty"`
	Said             string    `json:"said,omitempty"`
	ActiveTask       string    `json:"activeTask,omitempty"`
	Reason           string    `json:"reason,omitempty"`
	UpdatedAt        int64     `json:"updatedAt"`
}

// VoiceCallStartInput starts a full-duplex MOSS Live voice call (`voice.call.start`).
type VoiceCallStartInput struct {
	AgentId string `json:"agentId,omitempty"`
	Context string `json:"context,omitempty"`
}

// VoiceCallStopInput ends the active MOSS Live voice call (`voice.call.stop`).
type VoiceCallStopInput struct {
	Reason string `json:"reason,omitempty"`
}

// VoiceCallMuteInput toggles microphone mute on the active MOSS Live voice call (`voice.call.mute`).
type VoiceCallMuteInput struct {
	Muted bool `json:"muted"`
}

// VoiceCallSayInput injects typed user text into the active MOSS Live voice call (`voice.call.say`).
type VoiceCallSayInput struct {
	Text string `json:"text"`
}

type VoiceSettings struct {
	Persona     string `json:"persona"`
	Greeting    string `json:"greeting"`
	VoiceId     string `json:"voiceId,omitempty"`
	ActionModel string `json:"actionModel,omitempty"`
}

// SettingsUpdateVoice is a change to the voice settings: the keys it names.
type SettingsUpdateVoice struct {
	Persona     *string `json:"persona,omitempty"`
	Greeting    *string `json:"greeting,omitempty"`
	VoiceId     *string `json:"voiceId,omitempty"`
	ActionModel *string `json:"actionModel,omitempty"`
}
