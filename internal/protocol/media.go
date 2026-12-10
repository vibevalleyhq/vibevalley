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
