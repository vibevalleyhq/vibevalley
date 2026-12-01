//! MOSS Live binary frames under `media.mode` `tagged-v1`, and PCM/WAV helpers.
//!
//! Uplink audio is `0x00` + payload. Downlink binary frames carry no tag.

use std::time::Duration;

const AUDIO_TAG: u8 = 0x00;
/// 20 ms of the default uplink: 16 kHz mono PCM S16LE.
pub(crate) const UPLINK_FRAME_BYTES: usize = 640;

pub(crate) fn audio(payload: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(payload.len() + 1);
    out.push(AUDIO_TAG);
    out.extend_from_slice(payload);
    out
}

/// Tagged silence of the same length, for a muted microphone that keeps streaming.
pub(crate) fn silent_audio(len: usize) -> Vec<u8> {
    vec![0; len + 1]
}

/// Play time of mono PCM S16LE byte count.
pub fn pcm16_duration(bytes: usize, sample_rate: u32) -> Duration {
    if sample_rate == 0 {
        return Duration::ZERO;
    }
    Duration::from_micros((bytes as u64 / 2) * 1_000_000 / u64::from(sample_rate))
}

/// Play time of mono PCM S16LE sample frame count.
pub fn pcm16_frames_duration(frames: u64, sample_rate: u32) -> Duration {
    if sample_rate == 0 {
        return Duration::ZERO;
    }
    Duration::from_nanos((u128::from(frames) * 1_000_000_000 / u128::from(sample_rate)) as u64)
}

/// Wraps signed 16-bit little-endian PCM bytes into a standard 44-byte RIFF/WAVE container.
pub fn pcm16_to_wav(pcm: &[u8], sample_rate: u32, channels: u16) -> Vec<u8> {
    let data_len = u32::try_from(pcm.len()).unwrap_or(u32::MAX);
    let block_align = channels.saturating_mul(2);
    let byte_rate = sample_rate.saturating_mul(u32::from(block_align));
    let mut wav = Vec::with_capacity(44 + pcm.len());
    wav.extend_from_slice(b"RIFF");
    wav.extend_from_slice(&data_len.saturating_add(36).to_le_bytes());
    wav.extend_from_slice(b"WAVEfmt ");
    wav.extend_from_slice(&16u32.to_le_bytes());
    wav.extend_from_slice(&1u16.to_le_bytes());
    wav.extend_from_slice(&channels.to_le_bytes());
    wav.extend_from_slice(&sample_rate.to_le_bytes());
    wav.extend_from_slice(&byte_rate.to_le_bytes());
    wav.extend_from_slice(&block_align.to_le_bytes());
    wav.extend_from_slice(&16u16.to_le_bytes());
    wav.extend_from_slice(b"data");
    wav.extend_from_slice(&data_len.to_le_bytes());
    wav.extend_from_slice(pcm);
    wav
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn audio_frames_carry_the_zero_tag_and_silence_keeps_the_length() {
        assert_eq!(audio(&[1, 2]), [0, 1, 2]);
        assert_eq!(silent_audio(UPLINK_FRAME_BYTES).len(), UPLINK_FRAME_BYTES + 1);
        assert_eq!(pcm16_duration(UPLINK_FRAME_BYTES, 16_000), Duration::from_millis(20));
    }

    #[test]
    fn frames_duration_and_wav_wrapping_match_pcm_layout() {
        assert_eq!(pcm16_frames_duration(4_800, 48_000), Duration::from_millis(100));
        assert_eq!(pcm16_frames_duration(100, 0), Duration::ZERO);
        let wav = pcm16_to_wav(&[1, 0, 2, 0], 16_000, 1);
        assert_eq!(&wav[0..4], b"RIFF");
        assert_eq!(&wav[8..12], b"WAVE");
        assert_eq!(wav.len(), 48);
    }
}
