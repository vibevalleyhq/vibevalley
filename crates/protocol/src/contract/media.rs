#![allow(clippy::large_enum_variant, clippy::enum_variant_names)]

use serde::{Deserialize, Serialize};
use serde_with::skip_serializing_none;
#[cfg(feature = "ts-gen")]
use ts_rs::TS;

use super::*;
use crate::wire::*;

pub type Id = String;

pub type VoiceId = String;

pub type SpeakerId = String;

crate::wire_enum! {
    pub enum MediaAudioFormat {
        Wav => "wav",
        Mp3 => "mp3",
        Flac => "flac",
        Aac => "aac",
        Opus => "opus",
        Pcm => "pcm",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAudioAccountRequest {
    pub id: Id,
    pub connection: String,
    pub revision: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSpeakersRequestSpeakers {
    pub id: SpeakerId,
    pub voice: VoiceId,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSpeakersRequestSegments {
    pub speaker: SpeakerId,
    pub text: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSpeakersRequest {
    pub id: Id,
    pub connection: String,
    pub revision: i64,
    pub speakers: Vec<MediaSpeakersRequestSpeakers>,
    pub segments: Vec<MediaSpeakersRequestSegments>,
    pub format: MediaAudioFormat,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaVoiceDesignRequest {
    pub id: Id,
    pub connection: String,
    pub revision: i64,
    pub text: String,
    pub instruction: String,
    pub format: MediaAudioFormat,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaCloneRequest {
    pub id: Id,
    pub connection: String,
    pub revision: i64,
    pub input: String,
    pub name: Option<String>,
    pub consent: LitTrue,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaTranscriptionRequest {
    pub id: Id,
    pub connection: String,
    pub revision: i64,
    pub input: String,
    pub allow_upload: LitTrue,
    pub diarize: Option<bool>,
    pub keyterms: Option<Vec<String>>,
    pub streaming: Option<bool>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum MediaAudioRequest {
    #[serde(rename = "speakers", rename_all = "camelCase")]
    Speakers {
        id: Id,
        connection: String,
        revision: i64,
        speakers: Vec<MediaSpeakersRequestSpeakers>,
        segments: Vec<MediaSpeakersRequestSegments>,
        format: MediaAudioFormat,
    },
    #[serde(rename = "voiceDesign", rename_all = "camelCase")]
    VoiceDesign {
        id: Id,
        connection: String,
        revision: i64,
        text: String,
        instruction: String,
        format: MediaAudioFormat,
    },
    #[serde(rename = "clone", rename_all = "camelCase")]
    Clone {
        id: Id,
        connection: String,
        revision: i64,
        input: String,
        name: Option<String>,
        consent: LitTrue,
    },
    #[serde(rename = "transcription", rename_all = "camelCase")]
    Transcription {
        id: Id,
        connection: String,
        revision: i64,
        input: String,
        allow_upload: LitTrue,
        diarize: Option<bool>,
        keyterms: Option<Vec<String>>,
        streaming: Option<bool>,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAudioVoice {
    pub id: String,
    pub name: String,
    pub created_at_seconds: JsNumber,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAudioSegment {
    pub speaker: String,
    pub text: String,
    pub start: JsNumber,
    pub end: JsNumber,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum MediaAudioResult {
    #[serde(rename = "clone", rename_all = "camelCase")]
    Clone { voice: MediaAudioVoice },
    #[serde(rename = "transcription", rename_all = "camelCase")]
    Transcription { text: String, segments: Vec<MediaAudioSegment> },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum MediaSource {
    #[serde(rename = "user")]
    User {},
    #[serde(rename = "orchestrator", rename_all = "camelCase")]
    Orchestrator { agent: String, channel: String },
}

crate::wire_enum! {
    pub enum MediaPhase {
        Queued => "queued",
        Generating => "generating",
        Downloading => "downloading",
        Ready => "ready",
        Failed => "failed",
        Unknown => "unknown",
        Canceled => "canceled",
        DownloadFailed => "download_failed",
    }
}

crate::wire_enum! {
    pub enum MediaAudioMetadataSource {
        File => "file",
        Provider => "provider",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAudioMetadata {
    pub source: MediaAudioMetadataSource,
    pub sample_rate: Option<JsNumber>,
    pub duration: Option<JsNumber>,
    pub channels: Option<i64>,
    pub bit_depth: Option<i64>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaAudioUsage {
    pub input_characters: Option<i64>,
    pub prompt_tokens: Option<i64>,
    pub completion_tokens: Option<i64>,
    pub total_tokens: Option<i64>,
    pub input_audio_seconds: Option<JsNumber>,
}

crate::wire_enum! {
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum MediaInputKind {
        Image => "image",
        Video => "video",
        Audio => "audio",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaInputReference {
    pub id: String,
    pub kind: MediaInputKind,
    pub name: String,
    pub mime: String,
    pub size: i64,
    pub hash: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum MediaAudioJob {
    #[serde(rename = "speakers", rename_all = "camelCase")]
    Speakers {
        id: String,
        prompt: String,
        model: String,
        connection: String,
        revision: i64,
        source: MediaSource,
        phase: MediaPhase,
        phase_text: String,
        problem: String,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        format: Option<MediaAudioFormat>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        content_type: Option<String>,
        metadata: Option<MediaAudioMetadata>,
        usage: Option<MediaAudioUsage>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        input: Option<MediaInputReference>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result_input: Option<MediaInputReference>,
        attachment: Option<Attachment>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        preview_input: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result: Option<MediaAudioResult>,
        can_cancel: bool,
        can_retry_download: bool,
        can_resume: bool,
        can_cleanup: bool,
        can_release: bool,
        created_at: i64,
        updated_at: i64,
        request: MediaSpeakersRequest,
    },
    #[serde(rename = "voiceDesign", rename_all = "camelCase")]
    VoiceDesign {
        id: String,
        prompt: String,
        model: String,
        connection: String,
        revision: i64,
        source: MediaSource,
        phase: MediaPhase,
        phase_text: String,
        problem: String,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        format: Option<MediaAudioFormat>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        content_type: Option<String>,
        metadata: Option<MediaAudioMetadata>,
        usage: Option<MediaAudioUsage>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        input: Option<MediaInputReference>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result_input: Option<MediaInputReference>,
        attachment: Option<Attachment>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        preview_input: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result: Option<MediaAudioResult>,
        can_cancel: bool,
        can_retry_download: bool,
        can_resume: bool,
        can_cleanup: bool,
        can_release: bool,
        created_at: i64,
        updated_at: i64,
        request: MediaVoiceDesignRequest,
    },
    #[serde(rename = "clone", rename_all = "camelCase")]
    Clone {
        id: String,
        prompt: String,
        model: String,
        connection: String,
        revision: i64,
        source: MediaSource,
        phase: MediaPhase,
        phase_text: String,
        problem: String,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        format: Option<MediaAudioFormat>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        content_type: Option<String>,
        metadata: Option<MediaAudioMetadata>,
        usage: Option<MediaAudioUsage>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        input: Option<MediaInputReference>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result_input: Option<MediaInputReference>,
        attachment: Option<Attachment>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        preview_input: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result: Option<MediaAudioResult>,
        can_cancel: bool,
        can_retry_download: bool,
        can_resume: bool,
        can_cleanup: bool,
        can_release: bool,
        created_at: i64,
        updated_at: i64,
        request: MediaCloneRequest,
    },
    #[serde(rename = "transcription", rename_all = "camelCase")]
    Transcription {
        id: String,
        prompt: String,
        model: String,
        connection: String,
        revision: i64,
        source: MediaSource,
        phase: MediaPhase,
        phase_text: String,
        problem: String,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        format: Option<MediaAudioFormat>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        content_type: Option<String>,
        metadata: Option<MediaAudioMetadata>,
        usage: Option<MediaAudioUsage>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        input: Option<MediaInputReference>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result_input: Option<MediaInputReference>,
        attachment: Option<Attachment>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        preview_input: Option<String>,
        #[serialize_always]
        #[cfg_attr(feature = "ts-gen", ts(optional = false))]
        result: Option<MediaAudioResult>,
        can_cancel: bool,
        can_retry_download: bool,
        can_resume: bool,
        can_cleanup: bool,
        can_release: bool,
        created_at: i64,
        updated_at: i64,
        request: MediaTranscriptionRequest,
    },
}

pub type InputName = String;

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaInputRequest {
    pub kind: MediaInputKind,
    pub name: InputName,
    pub mime: String,
    pub size: i64,
}

crate::wire_enum! {
    pub enum MediaInputPhase {
        Reserved => "reserved",
        Uploading => "uploading",
        Ready => "ready",
        Failed => "failed",
        Deleting => "deleting",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaInput {
    pub id: String,
    pub kind: MediaInputKind,
    pub name: String,
    pub mime: String,
    pub size: i64,
    pub phase: MediaInputPhase,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub hash: Option<String>,
    pub created_at: i64,
    pub expires_at: i64,
    pub can_delete: bool,
}

crate::wire_enum! {
    #[cfg_attr(feature = "schema", derive(schemars::JsonSchema))]
    pub enum MediaImageFormat {
        Text => "text",
        Layout => "layout",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaImageRequest {
    pub id: String,
    pub prompt: String,
    pub format: MediaImageFormat,
    pub width: i64,
    pub height: i64,
    pub seed: Option<i64>,
    pub steps: Option<i64>,
    pub guidance: Option<JsNumber>,
    pub negative_prompt: Option<String>,
    pub enhance: bool,
    pub watermark: bool,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaImageUsage {
    pub images: i64,
    pub width: i64,
    pub height: i64,
}

crate::wire_enum! {
    pub enum MediaImageJobKind {
        Image => "image",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaImageJob {
    pub kind: MediaImageJobKind,
    pub id: String,
    pub prompt: String,
    pub model: String,
    pub connection: String,
    pub revision: i64,
    pub source: MediaSource,
    pub usage: Option<MediaImageUsage>,
    pub phase: MediaPhase,
    pub phase_text: String,
    pub problem: String,
    pub attachment: Option<Attachment>,
    pub can_cancel: bool,
    pub can_retry_download: bool,
    pub created_at: i64,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingRequest {
    pub id: String,
    pub prompt: String,
    pub inputs: Vec<String>,
    pub connection: String,
    pub revision: i64,
    pub allow_upload: LitTrue,
    pub max_output_tokens: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingAuthorizationRequest {
    pub id: String,
    pub prompt: String,
    pub inputs: Vec<String>,
    pub connection: String,
    pub revision: i64,
    pub allow_upload: LitTrue,
    pub max_output_tokens: i64,
    pub channel: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingAuthorization {
    pub channel: String,
    pub expires_at: i64,
}

pub type Tokens = i64;

crate::wire_enum! {
    pub enum MediaUnderstandingStatus {
        Completed => "completed",
        Incomplete => "incomplete",
    }
}

crate::wire_enum! {
    pub enum MediaUnderstandingResultIncompleteReason {
        MaxOutputTokens => "max_output_tokens",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingResultUsage {
    pub input_tokens: Tokens,
    pub output_tokens: Tokens,
    pub total_tokens: Tokens,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingResult {
    pub model: String,
    pub text: String,
    pub status: MediaUnderstandingStatus,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub incomplete_reason: Option<MediaUnderstandingResultIncompleteReason>,
    pub usage: MediaUnderstandingResultUsage,
}

crate::wire_enum! {
    pub enum MediaUnderstandingJobKind {
        Understanding => "understanding",
    }
}

crate::wire_enum! {
    pub enum MediaUnderstandingPhase {
        Authorized => "authorized",
        Queued => "queued",
        Uploading => "uploading",
        Generating => "generating",
        Ready => "ready",
        Incomplete => "incomplete",
        Failed => "failed",
        Unknown => "unknown",
        Canceled => "canceled",
    }
}

crate::wire_enum! {
    pub enum MediaCleanup {
        Pending => "pending",
        Running => "running",
        Done => "done",
        Blocked => "blocked",
        Unknown => "unknown",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaUnderstandingJob {
    pub kind: MediaUnderstandingJobKind,
    pub id: String,
    pub prompt: String,
    pub inputs: Vec<MediaInputReference>,
    pub model: String,
    pub connection: String,
    pub revision: i64,
    pub source: MediaSource,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub authorization: Option<MediaUnderstandingAuthorization>,
    pub phase: MediaUnderstandingPhase,
    pub phase_text: String,
    pub problem: String,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub result: Option<MediaUnderstandingResult>,
    pub cleanup: MediaCleanup,
    pub cleanup_text: String,
    pub can_cancel: bool,
    pub can_cleanup: bool,
    pub can_retry_download: LitFalse,
    pub created_at: i64,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "type")]
pub enum MediaSpeechEvent {
    #[serde(rename = "format", rename_all = "camelCase")]
    Format {
        sample_rate: i64,
        channels: i64,
        /// Always 16.
        #[cfg_attr(feature = "ts-gen", ts(type = "16"))]
        bit_depth: i64,
    },
    #[serde(rename = "audio", rename_all = "camelCase")]
    Audio { sequence: i64, audio: String },
    #[serde(rename = "done")]
    Done {},
    #[serde(rename = "failed")]
    Failed {},
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSpeechRequest {
    pub id: String,
    pub text: String,
    pub voice: String,
    pub format: MediaAudioFormat,
    pub asynchronous: Option<bool>,
    pub streaming: Option<bool>,
    pub connection: String,
    pub revision: i64,
}

crate::wire_enum! {
    pub enum MediaSpeechJobKind {
        Speech => "speech",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSpeechJob {
    pub kind: MediaSpeechJobKind,
    pub id: String,
    pub prompt: String,
    pub model: String,
    pub connection: String,
    pub revision: i64,
    pub source: MediaSource,
    pub voice: String,
    pub format: MediaAudioFormat,
    pub content_type: Option<String>,
    pub metadata: Option<MediaAudioMetadata>,
    pub usage: Option<MediaAudioUsage>,
    pub can_resume: Option<bool>,
    pub can_release: bool,
    pub phase: MediaPhase,
    pub phase_text: String,
    pub problem: String,
    pub attachment: Option<Attachment>,
    #[serialize_always]
    #[cfg_attr(feature = "ts-gen", ts(optional = false))]
    pub result_input: Option<MediaInputReference>,
    pub can_cancel: bool,
    pub can_retry_download: bool,
    pub created_at: i64,
    pub updated_at: i64,
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(untagged)]
pub enum MediaJob {
    MediaImageJob(MediaImageJob),
    MediaUnderstandingJob(MediaUnderstandingJob),
    MediaSpeechJob(MediaSpeechJob),
    MediaAudioJob(MediaAudioJob),
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaJobRequest {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct FactMediaChanged {
    pub at: i64,
    pub jobs: Vec<MediaJob>,
}

crate::wire_enum! {
    pub enum JobKind {
        Image => "image",
        Understanding => "understanding",
        Speech => "speech",
        Speakers => "speakers",
        VoiceDesign => "voiceDesign",
        Clone => "clone",
        Transcription => "transcription",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(untagged)]
pub enum LibraryOriginFetchedFrom {
    Url { url: String },
    Path { path: String },
}

/// Duplicate bytes only advance lastAt without overwriting origin.
#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(tag = "kind")]
pub enum LibraryOrigin {
    #[serde(rename = "generated", rename_all = "camelCase")]
    Generated { job: String, job_kind: JobKind },
    #[serde(rename = "uploaded", rename_all = "camelCase")]
    Uploaded {
        channel: Option<String>,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::MessageId>"))]
        message: Option<MessageId>,
    },
    #[serde(rename = "fetched", rename_all = "camelCase")]
    Fetched {
        agent: String,
        #[cfg_attr(feature = "ts-gen", ts(as = "Option<crate::typescript::SessionId>"))]
        session: Option<SessionId>,
        from: LibraryOriginFetchedFrom,
    },
}

#[skip_serializing_none]
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LibraryItem {
    pub attachment: Attachment,
    pub origin: LibraryOrigin,
    pub added_at: i64,
    pub last_at: i64,
}

pub type LibraryItems = Vec<LibraryItem>;

crate::wire_enum! {
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum LibraryOriginKind {
        Generated => "generated",
        Uploaded => "uploaded",
        Fetched => "fetched",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum LibraryFileKind {
        Image => "image",
        Audio => "audio",
        Video => "video",
        Other => "other",
    }
}

crate::wire_enum! {
    #[cfg_attr(feature = "clap", derive(clap::ValueEnum))]
    pub enum LibrarySort {
        Recent => "recent",
        Name => "name",
        Size => "size",
    }
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LibraryListRequest {
    pub origin: Option<LibraryOriginKind>,
    pub r#type: Option<LibraryFileKind>,
    pub text: Option<String>,
    pub sort: Option<LibrarySort>,
}

/// Exactly one of attachment, url, or path must be set.
#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LibraryAddRequest {
    pub attachment: Option<String>,
    pub url: Option<String>,
    pub path: Option<String>,
    pub name: Option<String>,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaInputAdoptInput {
    pub attachment: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct LibraryItemDeleteInput {
    pub id: String,
}

#[skip_serializing_none]
#[derive(Debug, Clone, Default, PartialEq, Eq, Serialize, Deserialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[cfg_attr(feature = "ts-gen", ts(optional_fields))]
#[serde(rename_all = "camelCase")]
pub struct MediaSummary {
    pub active_count: i64,
    pub active_ids: Vec<String>,
}

/// A media input's id (`media.input.file`).
#[derive(Debug, Clone, Deserialize, Serialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(deny_unknown_fields)]
pub struct MediaInputFileInput {
    pub id: String,
}

/// A local file to keep as media input `id` (`media.input.uploadFile`).
#[derive(Debug, Clone, Deserialize, Serialize)]
#[cfg_attr(feature = "ts-gen", derive(TS))]
#[serde(deny_unknown_fields)]
pub struct MediaInputUploadFileInput {
    pub id: String,
    pub path: String,
}

#[cfg(feature = "ts-gen")]
crate::typescript::module! {
    "media";
    types: [MediaAudioFormat,
    MediaInputFileInput,
    MediaInputUploadFileInput,
    MediaSummary,
    MediaAudioAccountRequest,
    MediaSpeakersRequestSpeakers,
    MediaSpeakersRequestSegments,
    MediaSpeakersRequest,
    MediaVoiceDesignRequest,
    MediaCloneRequest,
    MediaTranscriptionRequest,
    MediaAudioRequest,
    MediaAudioVoice,
    MediaAudioSegment,
    MediaAudioResult,
    MediaSource,
    MediaPhase,
    MediaAudioMetadataSource,
    MediaAudioMetadata,
    MediaAudioUsage,
    MediaInputKind,
    MediaInputReference,
    MediaAudioJob,
    MediaInputRequest,
    MediaInputPhase,
    MediaInput,
    MediaImageFormat,
    MediaImageRequest,
    MediaImageUsage,
    MediaImageJobKind,
    MediaImageJob,
    MediaUnderstandingRequest,
    MediaUnderstandingAuthorizationRequest,
    MediaUnderstandingAuthorization,
    MediaUnderstandingStatus,
    MediaUnderstandingResultIncompleteReason,
    MediaUnderstandingResultUsage,
    MediaUnderstandingResult,
    MediaUnderstandingJobKind,
    MediaUnderstandingPhase,
    MediaCleanup,
    MediaUnderstandingJob,
    MediaSpeechEvent,
    MediaSpeechRequest,
    MediaSpeechJobKind,
    MediaSpeechJob,
    MediaJob,
    MediaJobRequest,
    FactMediaChanged,
    JobKind,
    LibraryOriginFetchedFrom,
    LibraryOrigin,
    LibraryItem,
    LibraryOriginKind,
    LibraryFileKind,
    LibrarySort,
    LibraryListRequest,
    LibraryAddRequest,
    MediaInputAdoptInput,
    LibraryItemDeleteInput];
    aliases: [Id,
    VoiceId,
    SpeakerId,
    InputName,
    Tokens,
    LibraryItems];
}
