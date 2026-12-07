//! Cross-platform MOSS Live voice call, dictation ASR, and streamed TTS speech runtimes.
//!
//! Platform shells (`apps/mac`, future `apps/mobile`) install a [`VoiceAudioHost`] at startup
//! and delegate all session management, VAD, framing, and trajectory projection here.

pub mod asr;
pub mod audio_device;
pub mod live;
pub mod ports;
pub mod session;
pub mod speech;

pub use audio_device::{AudioDeviceError, AudioLease, PcmFormat, VoiceAudioHost, install_audio_host, pcm16_rms_level};
pub use ports::{LiveVoiceLine, LiveVoiceOutbound, LiveVoicePort, SharedLiveVoice, VoiceBoxFuture, VoiceViewportContext, WhiteboardVoiceCommand};
pub use session::VoiceSessionError;
