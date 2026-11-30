//! MOSS (`api.mosi.cn`): MOSS Live, the realtime voice WebSocket, and the speech HTTP API
//! (synthesis, dialogue, voice design, voices, transcription, audio tasks, files).
//!
//! Inside out:
//! - wire types decoded once at the edge: [`live`] (text frames), [`frame`] (binary frames),
//!   [`speech`], [`transcribe`], [`voice`], [`task`], [`file`];
//! - [`session::Session`]: sans-IO MOSS Live state machine (setup, playback receipts, interruption, tool calls);
//! - thin IO: [`connect`] for the WebSocket, [`client::Moss`] for HTTP through `vibevalley_kit`'s `Fetch`.

pub mod client;
pub mod connect;
pub mod error;
pub mod file;
pub mod frame;
pub mod live;
pub mod model;
pub mod session;
pub mod speech;
mod sse;
pub mod task;
pub mod transcribe;
pub mod voice;

pub use client::Moss;
pub use error::{ApiError, Error, ErrorCode, Limit};
pub use model::{DialogueModel, LiveModel, SpeechModel, TranscribeModel, VoiceDesignModel};
pub use session::{Effect, Session, SessionError, Setup};
