//! MOSS Live text frames: what the client sends ([`ClientEvent`]), what MOSS answers ([`ServerEvent`]),
//! the documented limits each frame is checked against, and the connection addresses.

use serde::de::DeserializeOwned;
use serde::{Deserialize, Deserializer, Serialize, Serializer};
use serde_json::value::RawValue;

use super::error::{Limit, codes};
use super::frame::VideoSource;
use super::modalities::{AudioProfile, VideoStreamConfig};
use super::model::{LIVE_URL, LiveModel};

/// Our cap on one inbound text frame; MOSS transcripts top out near 16 000 characters.
pub(crate) const TEXT_FRAME_MAX: usize = 256 * 1024;
pub(crate) const PERSONA_PROMPT_CHARS: usize = 8000;
/// Session instructions plus every `session.instructions.append`, cumulative.
pub(crate) const INSTRUCTIONS_CHARS: usize = 16_000;
pub(crate) const TOOLS_MAX: usize = 128;
pub(crate) const TOOL_NAME_CHARS: usize = 64;
pub(crate) const APPEND_CHARS: usize = 2000;
pub(crate) const EVENT_ID_BYTES: usize = 256;
/// Ids MOSS hands out (session, run, turn, chunk, call); longer ones are a protocol fault.
pub(crate) const ID_BYTES: usize = 256;

/// Splits text into MOSS-bounded commentary/instruction chunks (at most `APPEND_CHARS` each).
pub fn split_instruction_chunks(text: &str) -> Vec<String> {
    let characters: Vec<char> = text.trim().chars().collect();
    characters.chunks(APPEND_CHARS).map(|chunk| chunk.iter().collect()).collect()
}

/// An encoded-on-demand outbound MOSS Live control frame produced by [`super::Session`].
#[derive(Debug, Clone)]
pub struct LiveFrame(pub(crate) ClientEvent);

impl LiveFrame {
    pub fn to_json(&self) -> String {
        self.0.encode()
    }
}

/// `wss://…/v1/realtime`: the API key goes in the `Authorization` header, never the query.
#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct Endpoint {
    pub model: LiveModel,
    /// Stable end-user id; required for [`MemoryScope::User`] and must stay the same on reconnect.
    pub user: Option<String>,
}

impl Endpoint {
    pub fn new(model: LiveModel) -> Self {
        Self { model, user: None }
    }

    pub fn url(&self) -> String {
        let mut url = url::Url::parse(LIVE_URL).expect("LIVE_URL parses");
        {
            let mut q = url.query_pairs_mut();
            q.append_pair("model", self.model.as_str());
            if let Some(user) = &self.user {
                q.append_pair("user", user);
            }
        }
        url.into()
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum MemoryScope {
    #[default]
    Session,
    User,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum Delegation {
    #[default]
    None,
    Server,
    Client,
}

/// First frame on every connection; `session_id` resumes an earlier session.
#[derive(Debug, Clone, PartialEq, Eq, Default, Serialize)]
pub(crate) struct Attach {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub session_id: Option<String>,
    pub memory_scope: MemoryScope,
    #[serde(serialize_with = "delegation_object")]
    pub delegation: Delegation,
}

fn delegation_object<S: Serializer>(d: &Delegation, s: S) -> Result<S::Ok, S::Error> {
    #[derive(Serialize)]
    struct Wire {
        #[serde(rename = "type")]
        kind: Delegation,
    }
    Wire { kind: *d }.serialize(s)
}

/// A field `session.update` may leave alone, reset to the server default (`null`), or set.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub(crate) enum Patch<T> {
    #[default]
    Keep,
    #[allow(dead_code, reason = "explicit protocol reset variant exercised in unit tests")]
    Reset,
    Set(T),
}

impl<T> Patch<T> {
    pub fn is_keep(&self) -> bool {
        matches!(self, Self::Keep)
    }
}

impl<T: Serialize> Serialize for Patch<T> {
    fn serialize<S: Serializer>(&self, s: S) -> Result<S::Ok, S::Error> {
        match self {
            Self::Keep | Self::Reset => s.serialize_none(),
            Self::Set(v) => v.serialize(s),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub(crate) struct Persona {
    pub name: String,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    pub aliases: Vec<String>,
    pub prompt: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ExecutionMode {
    #[default]
    Sync,
    #[allow(dead_code, reason = "protocol execution mode exercised in unit tests")]
    AsyncQuery,
    AsyncEffect,
}

/// A function the voice model may call; keep the list stable for a session's whole life.
#[derive(Debug, Clone, Serialize)]
pub(crate) struct Tool {
    #[serde(rename = "type")]
    kind: &'static str,
    name: String,
    description: String,
    parameters: Box<RawValue>,
    execution_mode: ExecutionMode,
    #[serde(skip_serializing_if = "std::ops::Not::not")]
    read_only: bool,
}

impl Tool {
    pub fn function(
        name: impl Into<String>,
        description: impl Into<String>,
        parameters: &impl Serialize,
        mode: ExecutionMode,
    ) -> Result<Self, serde_json::Error> {
        Ok(Self {
            kind: "function",
            name: name.into(),
            description: description.into(),
            parameters: serde_json::value::to_raw_value(parameters)?,
            execution_mode: mode,
            read_only: false,
        })
    }

    #[cfg(test)]
    pub fn read_only(mut self) -> Self {
        self.read_only = true;
        self
    }

    fn check(&self) -> Result<(), Limit> {
        Limit::chars("tool name", &self.name, 1, TOOL_NAME_CHARS)?;
        if self.name.chars().all(|c| c.is_ascii_alphanumeric() || c == '_') {
            Ok(())
        } else {
            Err(Limit::new("tool name", &self.name, "letters, digits and underscores"))
        }
    }
}

#[derive(Debug, Clone, Default, Serialize)]
pub(crate) struct SessionPatch {
    #[serde(skip_serializing_if = "Patch::is_keep")]
    pub persona: Patch<Persona>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub instructions: Option<String>,
    /// Replaces the whole tool list; `Some(vec![])` clears it.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub tools: Option<Vec<Tool>>,
}

impl SessionPatch {
    fn check(&self) -> Result<(), Limit> {
        if let Patch::Set(p) = &self.persona {
            Limit::chars("persona prompt", &p.prompt, 0, PERSONA_PROMPT_CHARS)?;
        }
        if let Some(i) = &self.instructions {
            Limit::chars("session instructions", i, 0, INSTRUCTIONS_CHARS)?;
        }
        if let Some(tools) = &self.tools {
            Limit::count("tools", tools.len(), 0, TOOLS_MAX)?;
            let mut names = std::collections::HashSet::new();
            for t in tools {
                t.check()?;
                if !names.insert(t.name.as_str()) {
                    return Err(Limit::new("tool name", &t.name, "unique names"));
                }
            }
        }
        Ok(())
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub(crate) enum OutputFormat {
    Pcm16,
    Opus,
    Mp3,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub(crate) enum InputFormat {
    Pcm16,
    Opus,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct OutputAudio {
    pub format: OutputFormat,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub sample_rate: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bitrate: Option<u32>,
}

impl OutputAudio {
    /// What MOSS sends when nothing is negotiated: 48 kHz mono PCM S16LE.
    pub const DEFAULT: Self = Self {
        format: OutputFormat::Pcm16,
        sample_rate: Some(48_000),
        bitrate: None,
    };

    fn check(&self) -> Result<(), Limit> {
        match self.format {
            OutputFormat::Pcm16 => {
                if let Some(r) = self.sample_rate {
                    Limit::one_of("pcm16 output sample rate", r, &[48_000, 24_000, 16_000])?;
                }
            }
            OutputFormat::Opus => {
                if let Some(r) = self.sample_rate {
                    Limit::one_of("opus output sample rate", r, &[48_000])?;
                }
                if let Some(b) = self.bitrate {
                    Limit::range("opus output bitrate", b, 6_000, 128_000)?;
                }
            }
            OutputFormat::Mp3 => {
                let rate = self.sample_rate.unwrap_or(16_000);
                Limit::one_of("mp3 output sample rate", rate, &[16_000, 22_050, 24_000, 32_000, 44_100, 48_000])?;
                if let Some(b) = self.bitrate {
                    if rate <= 24_000 {
                        Limit::range("mp3 output bitrate", b, 8_000, 160_000)?;
                    } else {
                        Limit::range("mp3 output bitrate", b, 32_000, 320_000)?;
                    }
                }
            }
        }
        Ok(())
    }

    /// Sample rate of PCM output, the only format whose duration follows from its byte count.
    pub fn pcm_rate(&self) -> Option<u32> {
        (self.format == OutputFormat::Pcm16).then(|| self.sample_rate.unwrap_or(48_000))
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
pub(crate) struct InputAudio {
    pub format: InputFormat,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub sample_rate: Option<u32>,
    #[serde(default, skip_serializing_if = "Option::is_none")]
    pub bitrate: Option<u32>,
}

impl InputAudio {
    fn check(&self) -> Result<(), Limit> {
        match self.format {
            InputFormat::Pcm16 => {
                if let Some(r) = self.sample_rate {
                    Limit::one_of("pcm16 input sample rate", r, &[16_000])?;
                }
            }
            InputFormat::Opus => {
                if let Some(r) = self.sample_rate {
                    Limit::one_of("opus input sample rate", r, &[8_000, 12_000, 16_000, 24_000, 48_000])?;
                }
                if let Some(b) = self.bitrate {
                    Limit::range("opus input bitrate", b, 6_000, 128_000)?;
                }
            }
        }
        Ok(())
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "lowercase")]
pub(crate) enum PlaybackMode {
    /// The client's player reports real progress with `playback.*` receipts.
    #[default]
    Client,
    /// MOSS assumes real-time playback and ignores receipts: recording, transcription, forwarding.
    Server,
}

/// `media.configure`; every field left `None` keeps the current setting. Resend after each reconnect.
#[derive(Debug, Clone, PartialEq, Default, Serialize)]
pub(crate) struct MediaConfig {
    #[serde(skip_serializing_if = "Option::is_none")]
    pub output_audio: Option<OutputAudio>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub input_audio: Option<InputAudio>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub playback: Option<PlaybackMode>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub profile: Option<AudioProfile>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub video_stream: Option<VideoStreamConfig>,
}

impl MediaConfig {
    fn check(&self) -> Result<(), Limit> {
        if let Some(o) = &self.output_audio {
            o.check()?;
        }
        if let Some(i) = &self.input_audio {
            i.check()?;
        }
        if let Some(v) = &self.video_stream {
            v.check()?;
        }
        Ok(())
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
pub(crate) enum BinaryProtocol {
    /// Uplink audio carries a `0x00` tag byte ([`super::frame`]).
    #[default]
    #[serde(rename = "tagged-v1")]
    TaggedV1,
}

#[derive(Debug, Clone, PartialEq, Serialize)]
pub(crate) struct ClientContext {
    /// IANA name such as `Asia/Shanghai`; MOSS assumes Beijing time without it.
    pub time_zone: String,
}

/// One reply's audio: `run_id` names the reply, `turn_id` the user turn it answers.
#[derive(Debug, Clone, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub(crate) struct TurnRef {
    #[serde(default)]
    pub run_id: String,
    #[serde(default)]
    pub turn_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Hash, Serialize)]
pub(crate) struct ChunkRef {
    pub run_id: String,
    pub turn_id: String,
    pub chunk_id: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AppendStatus {
    Completed,
    InProgress,
    Failed,
}

/// `session.{commentary,instructions}.append`.
#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub(crate) struct Append {
    pub content: String,
    /// `None` speaks for the session; `Some` reports on one delegation.
    pub delegation_id: Option<String>,
    /// Idempotency key; a retry reuses the same id and payload.
    #[serde(skip_serializing_if = "Option::is_none")]
    pub event_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub status: Option<AppendStatus>,
}

impl Append {
    #[cfg(test)]
    pub fn new(content: impl Into<String>) -> Self {
        Self {
            content: content.into(),
            delegation_id: None,
            event_id: None,
            status: None,
        }
    }

    fn check(&self) -> Result<(), Limit> {
        Limit::chars("appended content", &self.content, 1, APPEND_CHARS)?;
        check_event_id(self.event_id.as_deref())
    }
}

fn check_event_id(id: Option<&str>) -> Result<(), Limit> {
    match id {
        Some("") => Err(Limit::new("event_id", "empty", "1 byte or more")),
        Some(id) => Limit::bytes("event_id", id.len(), EVENT_ID_BYTES),
        None => Ok(()),
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ItemKind {
    FunctionCallOutput,
    Message,
    #[default]
    #[serde(other)]
    Other,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub(crate) struct ToolOutputItem {
    #[serde(rename = "type")]
    pub kind: ItemKind,
    pub call_id: String,
    pub output: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub(crate) struct ResponseCreate {
    pub call_ids: Vec<String>,
}

#[derive(Debug, Clone, Serialize)]
#[serde(tag = "action")]
pub(crate) enum ClientEvent {
    #[serde(rename = "attach_session")]
    Attach(Attach),
    #[serde(rename = "change_voice")]
    ChangeVoice { voice_name: String },
    #[serde(rename = "session.update")]
    SessionUpdate { session: SessionPatch },
    #[serde(rename = "media.configure")]
    MediaConfigure(MediaConfig),
    #[serde(rename = "media.mode")]
    MediaMode { binary_protocol: BinaryProtocol },
    #[serde(rename = "client_context.update")]
    ClientContext { context: ClientContext },
    #[serde(rename = "mic_state")]
    MicState { enabled: bool },
    #[serde(rename = "playback.chunk.completed")]
    ChunkPlayed(ChunkRef),
    #[serde(rename = "playback.completed")]
    PlaybackCompleted(TurnRef),
    #[serde(rename = "playback.stopped")]
    PlaybackStopped { run_id: String, turn_id: String, played_audio_ms: u64 },
    #[serde(rename = "conversation.item.create")]
    ToolOutput { item: ToolOutputItem },
    #[serde(rename = "response.create")]
    ResponseCreate { response: ResponseCreate },
    #[serde(rename = "session.thinking.append")]
    AppendThinking(Append),
    #[serde(rename = "session.commentary.append")]
    AppendCommentary(Append),
    #[serde(rename = "session.instructions.append")]
    AppendInstructions(Append),
    #[serde(rename = "session.delegation.cancel")]
    DelegationCancel { delegation_id: String },
    #[serde(rename = "video.state")]
    VideoState { source: VideoSource, enabled: bool },
    #[serde(rename = "video.stream_focus")]
    VideoStreamFocus { source: VideoSource },
}

impl ClientEvent {
    pub fn encode(&self) -> String {
        serde_json::to_string(self).expect("MOSS client events have string keys and finite shapes")
    }

    /// Refuses a frame MOSS would reject for breaking a documented limit.
    pub fn check(&self) -> Result<(), Limit> {
        match self {
            Self::ChangeVoice { voice_name } => Limit::chars("voice_name", voice_name, 1, ID_BYTES),
            Self::SessionUpdate { session } => session.check(),
            Self::MediaConfigure(m) => m.check(),
            Self::ClientContext { context } => Limit::chars("time_zone", &context.time_zone, 1, 64),
            Self::AppendThinking(a) | Self::AppendCommentary(a) | Self::AppendInstructions(a) => a.check(),
            Self::DelegationCancel { delegation_id } => Limit::bytes("delegation_id", delegation_id.len(), ID_BYTES),
            Self::Attach(_)
            | Self::MediaMode { .. }
            | Self::MicState { .. }
            | Self::ChunkPlayed(_)
            | Self::PlaybackCompleted(_)
            | Self::PlaybackStopped { .. }
            | Self::ToolOutput { .. }
            | Self::ResponseCreate { .. }
            | Self::VideoState { .. }
            | Self::VideoStreamFocus { .. } => Ok(()),
        }
    }
}

/// Accepts `"text"`, a number, or `{ "code": …, "message": … }` and keeps something readable; empty means none.
fn problem<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Wire {
        Text(String),
        Detail {
            #[serde(default)]
            code: Option<String>,
            #[serde(default)]
            message: Option<String>,
        },
    }
    Ok(match Option::<Wire>::deserialize(d)? {
        None => None,
        Some(Wire::Text(t)) => Some(t),
        Some(Wire::Detail { code, message }) => match (code, message) {
            (Some(c), Some(m)) => Some(format!("{c}: {m}")),
            (c, m) => c.or(m),
        },
    }
    .filter(|t| !t.trim().is_empty()))
}

/// Turn numbers and close codes arrive as strings in some frames and numbers in others.
fn lenient<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Wire {
        Text(String),
        Int(i64),
    }
    Ok(Option::<Wire>::deserialize(d)?.map(|w| match w {
        Wire::Text(t) => t,
        Wire::Int(n) => n.to_string(),
    }))
}

/// `session_attached` echoes the delegation as a bare string; the request sends `{ "type": … }`.
fn delegation_echo<'de, D: Deserializer<'de>>(d: D) -> Result<Delegation, D::Error> {
    #[derive(Deserialize)]
    #[serde(untagged)]
    enum Wire {
        Bare(Delegation),
        Tagged {
            #[serde(rename = "type")]
            kind: Delegation,
        },
    }
    Ok(match Wire::deserialize(d)? {
        Wire::Bare(k) | Wire::Tagged { kind: k } => k,
    })
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct Attached {
    pub session_id: String,
    #[serde(default)]
    pub memory_scope: MemoryScope,
    #[serde(default, deserialize_with = "delegation_echo")]
    pub delegation: Delegation,
}

/// `session.updated`: `error` empty or absent means accepted.
#[derive(Debug, Clone, PartialEq, Eq, Default, Deserialize)]
pub(crate) struct Acknowledged {
    #[serde(default, deserialize_with = "problem")]
    pub error: Option<String>,
}

/// `media.configured`: what MOSS actually uses. Trust this over what was asked.
#[derive(Debug, Clone, PartialEq, Eq, Default, Deserialize)]
pub(crate) struct MediaConfigured {
    #[serde(default)]
    pub output_audio: Option<OutputAudio>,
    #[serde(default)]
    pub input_audio: Option<InputAudio>,
    #[serde(default)]
    pub playback: Option<PlaybackMode>,
    #[serde(default)]
    pub profile: Option<AudioProfile>,
    #[serde(default)]
    pub video_stream: Option<VideoStreamConfig>,
    #[serde(default, deserialize_with = "problem")]
    pub error: Option<String>,
}

impl MediaConfigured {
    pub fn output(&self) -> OutputAudio {
        self.output_audio.unwrap_or(OutputAudio::DEFAULT)
    }

    pub fn playback(&self) -> PlaybackMode {
        self.playback.unwrap_or_default()
    }
}

/// `input.transcript.*`: a full snapshot of the user's words; overwrite, never append.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct InputTranscript {
    pub text: String,
    #[serde(default, deserialize_with = "lenient")]
    pub turn: Option<String>,
}

/// `output.transcript.*`: a full snapshot of the reply's words.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct OutputTranscript {
    pub text: String,
}

/// `response.audio.context`: the next binary frame is this chunk's audio.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct AudioContext {
    pub run_id: String,
    #[serde(default)]
    pub turn_id: String,
    pub chunk_id: String,
    /// Present whenever the output is not 48 kHz PCM.
    #[serde(default)]
    pub duration_ms: Option<u32>,
}

impl AudioContext {
    pub fn chunk(&self) -> ChunkRef {
        ChunkRef {
            run_id: self.run_id.clone(),
            turn_id: self.turn_id.clone(),
            chunk_id: self.chunk_id.clone(),
        }
    }

    pub fn turn(&self) -> TurnRef {
        TurnRef {
            run_id: self.run_id.clone(),
            turn_id: self.turn_id.clone(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Deserialize)]
pub(crate) struct AudioStop {
    #[serde(default)]
    pub run_id: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum EndStatus {
    Completed,
    Aborted,
    Failed,
    #[default]
    #[serde(other)]
    Other,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ResponseEnded {
    #[serde(default)]
    pub run_id: String,
    #[serde(default)]
    pub status: EndStatus,
}

/// Terminal for a reply that had started speaking, or that failed to play.
#[derive(Debug, Clone, PartialEq, Eq, Default, Deserialize)]
pub(crate) struct Interrupted {
    #[serde(default)]
    pub run_id: String,
}

/// One function call the voice model wants run.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub struct ToolCall {
    pub call_id: String,
    pub name: String,
    /// JSON text of the arguments object.
    pub arguments: String,
}

impl ToolCall {
    pub fn new(call_id: impl Into<String>, name: impl Into<String>, arguments: impl Into<String>) -> Self {
        Self {
            call_id: call_id.into(),
            name: name.into(),
            arguments: arguments.into(),
        }
    }

    pub fn arguments<T: DeserializeOwned>(&self) -> Result<T, serde_json::Error> {
        serde_json::from_str(&self.arguments)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ResponseStatus {
    Completed,
    #[default]
    #[serde(other)]
    Other,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Deserialize)]
#[serde(rename_all = "snake_case")]
pub(crate) enum ItemStatus {
    Completed,
    #[default]
    #[serde(other)]
    Other,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
#[serde(tag = "type")]
pub(crate) enum OutputItem {
    #[serde(rename = "function_call")]
    FunctionCall {
        #[serde(default)]
        status: ItemStatus,
        #[serde(flatten)]
        call: ToolCall,
    },
    #[serde(other)]
    Other,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ResponseSummary {
    #[serde(default)]
    pub status: ResponseStatus,
    #[serde(default)]
    pub output: Vec<OutputItem>,
}

/// `response.done`: may repeat calls already sent as `response.function_call_arguments.done`.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ResponseDone {
    pub response: ResponseSummary,
}

impl ResponseDone {
    /// Calls of a completed response that were themselves completed.
    pub fn calls(&self) -> impl Iterator<Item = &ToolCall> {
        let done = self.response.status == ResponseStatus::Completed;
        self.response.output.iter().filter_map(move |o| match o {
            OutputItem::FunctionCall {
                status: ItemStatus::Completed,
                call,
            } if done => Some(call),
            OutputItem::FunctionCall { .. } | OutputItem::Other => None,
        })
    }
}

/// Stop the call and drop its late result; this does not confirm the work stopped.
#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ToolCancel {
    pub call_id: String,
    #[serde(default)]
    pub reason: Option<String>,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct CreatedItem {
    #[serde(default, rename = "type")]
    pub kind: ItemKind,
    #[serde(default)]
    pub call_id: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ItemCreated {
    pub item: CreatedItem,
}

#[derive(Debug, Clone, PartialEq, Eq, Default, Deserialize)]
pub(crate) struct Closing {
    #[serde(default, deserialize_with = "lenient")]
    pub code: Option<String>,
    #[serde(default)]
    pub reason: Option<String>,
    /// MOSS invites a reconnect with the same `session_id`.
    #[serde(default)]
    pub reconnect: Option<bool>,
}

codes! {
    /// `error.data.error.code` on the realtime socket.
    LiveErrorCode {
        InvalidRequest => ["invalid_request"],
        InvalidPublicRequest => ["invalid_public_request"],
        ServerError => ["server_error"],
        MemoryScopeRequiresUser => ["memory_scope_requires_user"],
        MemoryScopeImmutable => ["memory_scope_immutable"],
        InvalidMemoryScope => ["invalid_memory_scope"],
        SessionOptionMismatch => ["session_option_mismatch"],
        InvalidSessionOption => ["invalid_session_option"],
        InvalidContent => ["invalid_content"],
        ContentTooLong => ["content_too_long"],
        InstructionsFull => ["instructions_full"],
        InvalidStatus => ["invalid_status"],
        UnknownCallId => ["unknown_call_id"],
        InvalidEventId => ["invalid_event_id"],
        EventIdConflict => ["event_id_conflict"],
        InvalidDelegationId => ["invalid_delegation_id"],
        UnknownDelegationId => ["unknown_delegation_id"],
        DelegationTerminal => ["delegation_terminal"],
        DelegationCancelFailed => ["delegation_cancel_failed"],
        DelegationUnavailable => ["delegation_unavailable"],
        DelegationSubmitFailed => ["delegation_submit_failed"],
        PresentationCapacity => ["presentation_capacity"],
        FilesUnavailable => ["files_unavailable"],
        FilesAttachFailed => ["files_attach_failed"],
        ToolTaskConflict => ["tool_task_conflict"],
        UnknownToolTask => ["unknown_tool_task"],
        UnsupportedControl => ["unsupported_control"],
    }
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct LiveError {
    pub code: LiveErrorCode,
    #[serde(default)]
    pub message: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Deserialize)]
pub(crate) struct ErrorFrame {
    pub error: LiveError,
}

#[derive(Debug, Clone, PartialEq, Deserialize)]
#[serde(tag = "action")]
pub(crate) enum ServerEvent {
    #[serde(rename = "session_attached")]
    Attached { data: Attached },
    #[serde(rename = "session.updated")]
    SessionUpdated {
        #[serde(default)]
        data: Acknowledged,
    },
    #[serde(rename = "voice_changed")]
    VoiceChanged,
    #[serde(rename = "media.configured")]
    MediaConfigured {
        #[serde(default)]
        data: MediaConfigured,
    },
    #[serde(rename = "input.speech.started")]
    SpeechStarted,
    #[serde(rename = "input.transcript.updated")]
    InputTranscript { data: InputTranscript },
    #[serde(rename = "input.transcript.done")]
    InputTranscriptDone { data: InputTranscript },
    #[serde(rename = "output.transcript.updated")]
    OutputTranscript { data: OutputTranscript },
    #[serde(rename = "output.transcript.done")]
    OutputTranscriptDone { data: OutputTranscript },
    #[serde(rename = "response.audio.context")]
    AudioContext { data: AudioContext },
    #[serde(rename = "response.audio.done")]
    AudioDone {
        #[serde(default)]
        data: TurnRef,
    },
    /// Stop playing this reply now and drop what is queued.
    #[serde(rename = "response.audio.stop")]
    AudioStop {
        #[serde(default)]
        data: AudioStop,
    },
    #[serde(rename = "response.ended")]
    ResponseEnded { data: ResponseEnded },
    #[serde(rename = "response.interrupted")]
    Interrupted {
        #[serde(default)]
        data: Interrupted,
    },
    #[serde(rename = "response.function_call_arguments.done")]
    ToolCall { data: ToolCall },
    #[serde(rename = "response.done")]
    ResponseDone { data: ResponseDone },
    #[serde(rename = "response.function_call.cancel_requested")]
    ToolCancel { data: ToolCancel },
    #[serde(rename = "conversation.item.created")]
    ItemCreated { data: ItemCreated },
    #[serde(rename = "session.closing")]
    Closing {
        #[serde(default)]
        data: Closing,
    },
    #[serde(rename = "error")]
    Error { data: ErrorFrame },
    /// An action this client does not know yet; [`action_of`] names it.
    #[serde(other)]
    Unknown,
}

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum DecodeError {
    #[error("MOSS text frame is {0} bytes, over the {TEXT_FRAME_MAX}-byte cap")]
    TooLarge(usize),
    #[error("MOSS sent an unreadable `{action}` frame: {reason}")]
    Malformed { action: String, reason: String },
}

/// Decodes one inbound text frame.
pub(crate) fn decode(raw: &str) -> Result<ServerEvent, DecodeError> {
    if raw.len() > TEXT_FRAME_MAX {
        return Err(DecodeError::TooLarge(raw.len()));
    }
    serde_json::from_str(raw).map_err(|e| DecodeError::Malformed {
        action: action_of(raw).unwrap_or_else(|| "?".into()),
        reason: e.to_string(),
    })
}

/// The `action` of a frame, for logs about frames [`decode`] could not type.
pub(crate) fn action_of(raw: &str) -> Option<String> {
    #[derive(Deserialize)]
    struct Head {
        action: String,
    }
    serde_json::from_str::<Head>(raw).ok().map(|h| h.action)
}

#[cfg(test)]
mod tests {
    use serde_json::json;

    use super::*;

    fn wire(e: &ClientEvent) -> serde_json::Value {
        serde_json::from_str(&e.encode()).unwrap()
    }

    #[test]
    fn client_frames_match_the_documented_wire_shape() {
        assert_eq!(
            wire(&ClientEvent::Attach(Attach::default())),
            json!({ "action": "attach_session", "memory_scope": "session", "delegation": { "type": "none" } })
        );
        let resume = Attach {
            session_id: Some("s1".into()),
            memory_scope: MemoryScope::User,
            delegation: Delegation::Client,
        };
        assert_eq!(
            wire(&ClientEvent::Attach(resume)),
            json!({ "action": "attach_session", "session_id": "s1", "memory_scope": "user", "delegation": { "type": "client" } })
        );
        assert_eq!(
            wire(&ClientEvent::MediaMode {
                binary_protocol: BinaryProtocol::TaggedV1
            }),
            json!({ "action": "media.mode", "binary_protocol": "tagged-v1" })
        );
        assert_eq!(
            wire(&ClientEvent::PlaybackStopped {
                run_id: "r".into(),
                turn_id: "t".into(),
                played_audio_ms: 120
            }),
            json!({ "action": "playback.stopped", "run_id": "r", "turn_id": "t", "played_audio_ms": 120 })
        );
    }

    #[test]
    fn session_update_keeps_resets_or_sets_each_field() {
        let tool = Tool::function("lookup_status", "lookup", &json!({ "type": "object" }), ExecutionMode::AsyncQuery)
            .unwrap()
            .read_only();
        let set = SessionPatch {
            persona: Patch::Set(Persona {
                name: "小谷".into(),
                aliases: vec![],
                prompt: "p".into(),
            }),
            instructions: Some("i".into()),
            tools: Some(vec![tool]),
        };
        assert_eq!(
            wire(&ClientEvent::SessionUpdate { session: set }),
            json!({ "action": "session.update", "session": {
                "persona": { "name": "小谷", "prompt": "p" },
                "instructions": "i",
                "tools": [{ "type": "function", "name": "lookup_status", "description": "lookup",
                    "parameters": { "type": "object" }, "execution_mode": "async_query", "read_only": true }],
            } })
        );
        let reset = SessionPatch {
            persona: Patch::Reset,
            tools: Some(vec![]),
            ..SessionPatch::default()
        };
        assert_eq!(
            wire(&ClientEvent::SessionUpdate { session: reset }),
            json!({ "action": "session.update", "session": { "persona": null, "tools": [] } })
        );
    }

    #[test]
    fn frames_that_break_a_documented_limit_are_refused_before_sending() {
        let too_long = Append::new("字".repeat(APPEND_CHARS + 1));
        assert!(ClientEvent::AppendCommentary(too_long).check().is_err());
        assert!(ClientEvent::AppendCommentary(Append::new("字".repeat(APPEND_CHARS))).check().is_ok());
        let bad_name = Tool::function("ask-orchestrator", "", &json!({}), ExecutionMode::Sync).unwrap();
        let twice = Tool::function("a", "", &json!({}), ExecutionMode::Sync).unwrap();
        for tools in [vec![bad_name], vec![twice.clone(), twice]] {
            let session = SessionPatch {
                tools: Some(tools),
                ..SessionPatch::default()
            };
            assert!(ClientEvent::SessionUpdate { session }.check().is_err());
        }
        let mp3 = MediaConfig {
            output_audio: Some(OutputAudio {
                format: OutputFormat::Mp3,
                sample_rate: Some(48_000),
                bitrate: Some(16_000),
            }),
            ..MediaConfig::default()
        };
        assert!(ClientEvent::MediaConfigure(mp3).check().is_err());
        let chunks = split_instruction_chunks(&format!(" {} ", "字".repeat(4500)));
        let sizes: Vec<usize> = chunks.iter().map(|c| c.chars().count()).collect();
        assert_eq!(sizes, [2000, 2000, 500]);
    }

    #[test]
    fn server_frames_decode_into_typed_events() {
        let attached = decode(r#"{"action":"session_attached","data":{"session_id":"s","memory_scope":"session","delegation":"none"}}"#).unwrap();
        assert!(matches!(attached, ServerEvent::Attached { data } if data.session_id == "s" && data.delegation == Delegation::None));
        let tagged = decode(r#"{"action":"session_attached","data":{"session_id":"s","delegation":{"type":"client"}}}"#).unwrap();
        assert!(matches!(tagged, ServerEvent::Attached { data } if data.delegation == Delegation::Client));
        assert_eq!(
            decode(r#"{"action":"session.closing"}"#).unwrap(),
            ServerEvent::Closing { data: Closing::default() }
        );
        assert_eq!(
            decode(r#"{"action":"input.speech.started","data":{"at":1}}"#).unwrap(),
            ServerEvent::SpeechStarted
        );
        let refused = decode(r#"{"action":"session.updated","data":{"error":{"code":"bad","message":"tools"}}}"#).unwrap();
        assert!(matches!(refused, ServerEvent::SessionUpdated { data } if data.error.as_deref() == Some("bad: tools")));
        let ok = decode(r#"{"action":"session.updated","data":{"error":""}}"#).unwrap();
        assert!(matches!(ok, ServerEvent::SessionUpdated { data } if data.error.is_none()));
        let done = decode(r#"{"action":"input.transcript.done","data":{"text":"你好","turn":3}}"#).unwrap();
        assert!(matches!(done, ServerEvent::InputTranscriptDone { data } if data.turn.as_deref() == Some("3")));
        let err = decode(r#"{"action":"error","data":{"type":"error","error":{"code":"instructions_full","message":"m"}}}"#).unwrap();
        assert!(matches!(err, ServerEvent::Error { data } if data.error.code == LiveErrorCode::InstructionsFull));
        let ended = decode(r#"{"action":"response.ended","data":{"run_id":"r","turn_id":"t","status":"something_new"}}"#).unwrap();
        assert!(matches!(ended, ServerEvent::ResponseEnded { data } if data.status == EndStatus::Other));
    }

    #[test]
    fn unknown_actions_are_named_and_malformed_known_ones_fail() {
        let raw = r#"{"action":"session.brand_new","data":{}}"#;
        assert_eq!(decode(raw).unwrap(), ServerEvent::Unknown);
        assert_eq!(action_of(raw).as_deref(), Some("session.brand_new"));
        let bad = decode(r#"{"action":"response.audio.context","data":{"run_id":"r"}}"#).unwrap_err();
        assert!(matches!(bad, DecodeError::Malformed { action, .. } if action == "response.audio.context"));
        assert!(matches!(decode(&" ".repeat(TEXT_FRAME_MAX + 1)), Err(DecodeError::TooLarge(_))));
    }

    #[test]
    fn a_completed_response_yields_only_its_completed_calls() {
        let raw = json!({ "action": "response.done", "data": { "response": { "status": "completed", "output": [
            { "type": "function_call", "status": "completed", "call_id": "c1", "name": "t", "arguments": "{}" },
            { "type": "function_call", "status": "in_progress", "call_id": "c2", "name": "t", "arguments": "{}" },
            { "type": "message", "status": "completed" },
        ] } } });
        let ServerEvent::ResponseDone { data } = decode(&raw.to_string()).unwrap() else {
            panic!("not response.done")
        };
        assert_eq!(data.calls().map(|c| c.call_id.as_str()).collect::<Vec<_>>(), ["c1"]);
        let failed = json!({ "action": "response.done", "data": { "response": { "status": "failed", "output": [
            { "type": "function_call", "status": "completed", "call_id": "c1", "name": "t", "arguments": "{}" },
        ] } } });
        let ServerEvent::ResponseDone { data } = decode(&failed.to_string()).unwrap() else {
            panic!("not response.done")
        };
        assert_eq!(data.calls().count(), 0);
    }

    #[test]
    fn addresses_carry_the_model_and_never_the_key() {
        let mut e = Endpoint::new(LiveModel::Live);
        assert_eq!(e.url(), "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0");
        e.user = Some("u 1".into());
        assert_eq!(e.url(), "wss://api.mosi.cn/v1/realtime?model=moss-live-1.0&user=u+1");
    }
}
