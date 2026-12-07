//! Platform-agnostic PCM audio device trait and calibration helpers injected by desktop/mobile shells.

use std::any::Any;
use std::sync::{Arc, OnceLock};

/// Type-erased RAII lease returned by a platform audio backend (capture, output, or full-duplex call).
pub type AudioLease = Box<dyn Any + Send + Sync>;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct PcmFormat {
    pub sample_rate: u32,
    pub channels: u32,
}

impl PcmFormat {
    pub fn validate(&self) -> Result<(), String> {
        if !(8_000..=192_000).contains(&self.sample_rate) || !(1..=2).contains(&self.channels) {
            return Err("PCM requires 8000–192000 Hz, mono or stereo signed 16-bit little-endian samples".into());
        }
        Ok(())
    }
}

/// Computes calibrated microphone RMS amplitude in `0.0..=1.0` from signed 16-bit little-endian PCM bytes.
/// Applies a noise-floor gate and dB/gamma curve so quiet room noise stays near 0 while normal speech maps across `0.25..0.95`.
pub fn pcm16_rms_level(bytes: &[u8]) -> f64 {
    const NOISE_FLOOR_RMS: f64 = 0.002; // ~ -54 dBFS
    const FLOOR_DB: f64 = -54.0;
    const CEIL_DB: f64 = -14.0;
    const LEVEL_GAMMA: f64 = 0.80;

    let samples = bytes.len() / 2;
    if samples == 0 {
        return 0.0;
    }
    let mut sum_sq = 0.0_f64;
    for chunk in bytes.as_chunks::<2>().0 {
        let s = f64::from(i16::from_le_bytes(*chunk)) / 32_768.0;
        sum_sq += s * s;
    }
    let raw_rms = (sum_sq / samples as f64).sqrt();
    if raw_rms <= NOISE_FLOOR_RMS {
        return 0.0;
    }
    let db = 20.0 * raw_rms.log10();
    let normalized = ((db - FLOOR_DB) / (CEIL_DB - FLOOR_DB)).clamp(0.0, 1.0);
    normalized.powf(LEVEL_GAMMA).clamp(0.0, 1.0)
}

/// Platform audio I/O backend implemented by `apps/mac` (CoreAudio) and future mobile shells.
pub trait VoiceAudioHost: Send + Sync + 'static {
    fn reserve_output(&self) -> Result<AudioLease, String>;
    fn reserve_capture(&self) -> Result<AudioLease, String>;
    fn reserve_for_call(&self) -> Result<AudioLease, String>;
    fn output_reserved(&self) -> bool;
    fn capture_reserved(&self) -> bool;
    fn start_pcm(&self, format: PcmFormat) -> Result<(), String>;
    fn append_bytes(&self, bytes: &[u8]) -> Result<(), String>;
    fn queued_seconds(&self) -> f64;
    fn completed_frames(&self) -> u64;
    fn stop_output(&self);
    fn capture_start(&self) -> Result<(), String>;
    fn capture_read(&self) -> Result<Vec<u8>, String>;
    fn capture_stop(&self);
}

static AUDIO_HOST: OnceLock<Arc<dyn VoiceAudioHost>> = OnceLock::new();

/// Installs the process-wide platform audio backend once at app startup.
pub fn install_audio_host(host: Arc<dyn VoiceAudioHost>) {
    let _ = AUDIO_HOST.set(host);
}

pub(crate) fn audio_host() -> Result<&'static Arc<dyn VoiceAudioHost>, String> {
    AUDIO_HOST.get().ok_or_else(|| "platform audio host is not installed".to_owned())
}

pub(crate) fn output_reserved() -> bool {
    AUDIO_HOST.get().is_some_and(|h| h.output_reserved())
}

pub(crate) fn capture_reserved() -> bool {
    AUDIO_HOST.get().is_some_and(|h| h.capture_reserved())
}
