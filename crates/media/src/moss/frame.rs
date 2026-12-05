//! MOSS Live binary frames under `media.mode` `tagged-v1` (audio, camera/screen video,
//! low-bitrate MLD1 Opus packet tables) and PCM/WAV helpers.
//!
//! Uplink audio is `0x00` + payload. Video frames use `0x05` (camera) or `0x06` (screen),
//! followed by an 8-byte little-endian 16 kHz sample timestamp, 1-byte keyframe/fragment flags,
//! and payload. Downlink binary audio frames carry no tag.

use std::time::Duration;

use super::error::Limit;

const AUDIO_TAG: u8 = 0x00;
/// Uplink binary tag for camera video stream frames (`0x05`).
pub const CAMERA_VIDEO_TAG: u8 = 0x05;
/// Uplink binary tag for screen-share video stream frames (`0x06`).
pub const SCREEN_VIDEO_TAG: u8 = 0x06;
/// Video frame header length: 1B stream tag + 8B 16 kHz sample timestamp + 1B flags.
pub const VIDEO_HEADER_BYTES: usize = 10;

/// Bitmask flags carried in the 1-byte video frame header flag field.
pub const VIDEO_FLAG_KEYFRAME: u8 = 0x01;
pub const VIDEO_FLAG_FRAGMENT_START: u8 = 0x02;
pub const VIDEO_FLAG_FRAGMENT_END: u8 = 0x04;

/// Low-bitrate Opus (`profile: low`) MLD1 packet table magic header.
const MLD1_MAGIC: &[u8; 4] = b"MLD1";
const MLD1_MAX_FRAMES: usize = 256;

/// 20 ms of the default uplink: 16 kHz mono PCM S16LE.
pub(crate) const UPLINK_FRAME_BYTES: usize = 640;

/// Video stream source identifying the binary frame tag (`0x05` camera, `0x06` screen).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, serde::Serialize, serde::Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum VideoSource {
    Camera,
    Screen,
}

impl VideoSource {
    pub const fn binary_tag(self) -> u8 {
        match self {
            Self::Camera => CAMERA_VIDEO_TAG,
            Self::Screen => SCREEN_VIDEO_TAG,
        }
    }

    pub const fn from_tag(tag: u8) -> Option<Self> {
        match tag {
            CAMERA_VIDEO_TAG => Some(Self::Camera),
            SCREEN_VIDEO_TAG => Some(Self::Screen),
            _ => None,
        }
    }
}

/// Decoded MOSS Live binary video frame (`0x05`/`0x06` + 8B 16 kHz timestamp + 1B flags + payload).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct VideoFrame<'a> {
    pub source: VideoSource,
    pub timestamp_16khz: u64,
    pub flags: u8,
    pub payload: &'a [u8],
}

impl VideoFrame<'_> {
    pub const fn is_keyframe(&self) -> bool {
        (self.flags & VIDEO_FLAG_KEYFRAME) != 0
    }

    pub const fn is_fragment_start(&self) -> bool {
        (self.flags & VIDEO_FLAG_FRAGMENT_START) != 0
    }

    pub const fn is_fragment_end(&self) -> bool {
        (self.flags & VIDEO_FLAG_FRAGMENT_END) != 0
    }
}

/// Encodes one MOSS Live video frame (`0x05`/`0x06` + 8B LE 16 kHz sample timestamp + 1B flags + payload).
pub fn encode_video_frame(source: VideoSource, timestamp_16khz: u64, flags: u8, payload: &[u8]) -> Result<Vec<u8>, Limit> {
    if payload.is_empty() {
        return Err(Limit::new("video frame payload", 0, "1 byte or more"));
    }
    let mut out = Vec::with_capacity(VIDEO_HEADER_BYTES + payload.len());
    out.push(source.binary_tag());
    out.extend_from_slice(&timestamp_16khz.to_le_bytes());
    out.push(flags);
    out.extend_from_slice(payload);
    Ok(out)
}

/// Decodes one MOSS Live binary video frame.
pub fn decode_video_frame(bytes: &[u8]) -> Result<VideoFrame<'_>, Limit> {
    if bytes.len() <= VIDEO_HEADER_BYTES {
        return Err(Limit::new("video frame", bytes.len(), "more than 10 header bytes"));
    }
    let source = VideoSource::from_tag(bytes[0]).ok_or_else(|| Limit::new("video frame tag", bytes[0], "0x05 (camera) or 0x06 (screen)"))?;
    let mut ts = [0u8; 8];
    ts.copy_from_slice(&bytes[1..9]);
    let timestamp_16khz = u64::from_le_bytes(ts);
    let flags = bytes[9];
    Ok(VideoFrame {
        source,
        timestamp_16khz,
        flags,
        payload: &bytes[VIDEO_HEADER_BYTES..],
    })
}

/// Encodes low-bitrate Opus packets into MOSS Live's MLD1 packet table (`b"MLD1"` + u16 count + u16[] lengths + payloads).
pub fn encode_mld1_packet(frames: &[&[u8]]) -> Result<Vec<u8>, Limit> {
    Limit::count("mld1 frames", frames.len(), 1, MLD1_MAX_FRAMES)?;
    let mut total_payload = 0usize;
    for &f in frames {
        if f.is_empty() || f.len() > usize::from(u16::MAX) {
            return Err(Limit::new("mld1 frame length", f.len(), "1..=65535 bytes"));
        }
        total_payload += f.len();
    }
    let mut out = Vec::with_capacity(4 + 2 + frames.len() * 2 + total_payload);
    out.extend_from_slice(MLD1_MAGIC);
    out.extend_from_slice(&(frames.len() as u16).to_le_bytes());
    for &f in frames {
        out.extend_from_slice(&(f.len() as u16).to_le_bytes());
    }
    for &f in frames {
        out.extend_from_slice(f);
    }
    Ok(out)
}

/// Decodes an MLD1 low-bitrate Opus packet table into its individual Opus packet slices.
pub fn decode_mld1_packet(bytes: &[u8]) -> Result<Vec<&[u8]>, Limit> {
    if bytes.len() < 6 || &bytes[0..4] != MLD1_MAGIC {
        return Err(Limit::new("mld1 header", bytes.len(), "MLD1 magic + u16 frame count"));
    }
    let count = usize::from(u16::from_le_bytes([bytes[4], bytes[5]]));
    Limit::count("mld1 frames", count, 1, MLD1_MAX_FRAMES)?;
    let table_end = 6 + count * 2;
    if bytes.len() < table_end {
        return Err(Limit::new("mld1 length table", bytes.len(), format!("{table_end} bytes or more")));
    }
    let mut lengths = Vec::with_capacity(count);
    let mut expected_payload = 0usize;
    for i in 0..count {
        let off = 6 + i * 2;
        let len = usize::from(u16::from_le_bytes([bytes[off], bytes[off + 1]]));
        if len == 0 {
            return Err(Limit::new("mld1 frame length", 0, "1 byte or more"));
        }
        expected_payload += len;
        lengths.push(len);
    }
    if bytes.len() != table_end + expected_payload {
        return Err(Limit::new(
            "mld1 packet size",
            bytes.len(),
            format!("exactly {} bytes", table_end + expected_payload),
        ));
    }
    let mut out = Vec::with_capacity(count);
    let mut cursor = table_end;
    for len in lengths {
        out.push(&bytes[cursor..cursor + len]);
        cursor += len;
    }
    Ok(out)
}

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

    #[test]
    fn video_frames_pack_tag_16khz_timestamp_and_fragment_flags() {
        let encoded = encode_video_frame(
            VideoSource::Camera,
            48_000,
            VIDEO_FLAG_KEYFRAME | VIDEO_FLAG_FRAGMENT_START | VIDEO_FLAG_FRAGMENT_END,
            b"\x00\x00\x01\x65nal",
        )
        .unwrap();
        assert_eq!(encoded[0], CAMERA_VIDEO_TAG);
        assert_eq!(encoded.len(), VIDEO_HEADER_BYTES + 7);
        let decoded = decode_video_frame(&encoded).unwrap();
        assert_eq!(decoded.source, VideoSource::Camera);
        assert_eq!(decoded.timestamp_16khz, 48_000);
        assert!(decoded.is_keyframe() && decoded.is_fragment_start() && decoded.is_fragment_end());
        assert_eq!(decoded.payload, b"\x00\x00\x01\x65nal");

        let screen = encode_video_frame(VideoSource::Screen, 96_000, VIDEO_FLAG_FRAGMENT_START, b"chunk").unwrap();
        assert_eq!(decode_video_frame(&screen).unwrap().source, VideoSource::Screen);
        assert!(encode_video_frame(VideoSource::Camera, 0, 0, &[]).is_err());
        assert!(decode_video_frame(&[0x00; 12]).is_err());
    }

    #[test]
    fn mld1_low_bitrate_opus_packet_table_round_trips_and_rejects_truncation() {
        let pkt = encode_mld1_packet(&[b"opus-1", b"opus-22", b"x"]).unwrap();
        assert_eq!(&pkt[0..4], b"MLD1");
        let decoded = decode_mld1_packet(&pkt).unwrap();
        assert_eq!(decoded, vec![b"opus-1".as_slice(), b"opus-22".as_slice(), b"x".as_slice()]);

        assert!(encode_mld1_packet(&[]).is_err());
        assert!(encode_mld1_packet(&[b""]).is_err());
        assert!(decode_mld1_packet(&pkt[..pkt.len() - 1]).is_err());
        assert!(decode_mld1_packet(b"BAD!00").is_err());
    }
}
