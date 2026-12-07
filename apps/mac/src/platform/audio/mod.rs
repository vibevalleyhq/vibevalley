//! Host audio playback, microphone capture leases, and synthesized UI sound effects.
//!
//! Raw CoreAudio/AVAudioEngine FFI lives in `crate::platform::audio_ffi`.

#![forbid(unsafe_code)]

mod device;
#[cfg(test)]
mod tests;

#[cfg(test)]
pub use device::{PcmFormat, SoundName, append_bytes, pcm16_rms_level, reserve_capture, reserve_for_call, reserve_output, state};
pub use device::{dispatch, install_voice_audio_host, play, play_sound, stop, stop_queued};
