//! MOSS (`api.mosi.cn`): MOSS Live, the realtime voice WebSocket, and the speech HTTP API
//! (synthesis, dialogue, voice design, voices, transcription, audio tasks, files).
//!
//! Callers interact only with this facade and [`http`] — wire types and framing stay internal.

mod client;
mod connect;
mod error;
mod file;
mod frame;
mod live;
mod model;
mod session;
mod speech;
mod sse;
mod task;
mod transcribe;
mod voice;

pub use client::Moss;
pub use connect::{Closed, Incoming, LiveReader, LiveWriter, connect_async};
pub use error::{ApiError, Error, ErrorCode, Limit};
pub use frame::{pcm16_duration, pcm16_frames_duration, pcm16_to_wav};
pub use live::{LiveFrame, ToolCall, split_instruction_chunks};
pub use model::{DialogueModel, LiveModel, SpeechModel, TranscribeModel, UnknownModel, VoiceDesignModel};
pub use session::{Effect, SETUP_TIMEOUT, Session, SessionError, Setup};

/// Typed HTTP request and response shapes for MOSS speech, dialogue, voice, transcription, task, and file endpoints.
pub mod http {
    pub use super::file::{File, FilePurpose, FileStatus, Upload};
    pub use super::speech::{AudioBytes, AudioFormat, AudioUrl, Dialogue, Line, Speaker, Speech, SpeechChunk, Usage, VoiceDesign};
    pub use super::task::{Submitted, Task, TaskKind, TaskState};
    pub use super::transcribe::{Segment, Source, Transcript, TranscriptChunk, Transcription};
    pub use super::voice::{Voice, VoicePage, VoiceQuery, VoiceSample};
}
