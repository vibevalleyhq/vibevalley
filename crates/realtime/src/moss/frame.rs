//! MOSS Live binary frames under `media.mode` `tagged-v1`, and the Opus packet table both directions share.
//!
//! Uplink audio is `0x00` + payload, kept even with video off. Uplink video is a 10-byte header
//! (tag, capture time as u64 LE in 16 kHz samples, flags) + one encoded frame or a fragment of one.
//! Downlink binary frames carry no tag.

use std::time::Duration;

use super::live::VideoSource;

pub const AUDIO_TAG: u8 = 0x00;
pub const CAMERA_TAG: u8 = 0x05;
pub const SCREEN_TAG: u8 = 0x06;
pub const VIDEO_HEADER: usize = 10;
/// Video capture time counts 16 kHz audio samples, not milliseconds.
pub const CAPTURE_HZ: u64 = 16_000;
/// 20 ms of the default uplink: 16 kHz mono PCM S16LE.
pub const UPLINK_FRAME_BYTES: usize = 640;

const KEYFRAME: u8 = 0b001;
const MORE: u8 = 0b010;
const CONTINUES: u8 = 0b100;
const OPUS_MAGIC: &[u8; 4] = b"MLD1";

pub fn audio(payload: &[u8]) -> Vec<u8> {
    let mut out = Vec::with_capacity(payload.len() + 1);
    out.push(AUDIO_TAG);
    out.extend_from_slice(payload);
    out
}

/// Tagged silence of the same length, for a muted microphone that keeps streaming.
pub fn silent_audio(len: usize) -> Vec<u8> {
    vec![0; len + 1]
}

pub fn capture_samples(since_start: Duration) -> u64 {
    (since_start.as_micros() * u128::from(CAPTURE_HZ) / 1_000_000) as u64
}

/// Splits one encoded video frame into messages of at most `max_message` bytes, header included.
/// Fragments share the capture time and must be sent in order; audio may go in between.
pub fn video(source: VideoSource, capture_samples: u64, keyframe: bool, encoded: &[u8], max_message: usize) -> Vec<Vec<u8>> {
    let room = max_message.saturating_sub(VIDEO_HEADER).max(1);
    let pieces: Vec<&[u8]> = if encoded.is_empty() { vec![encoded] } else { encoded.chunks(room).collect() };
    let last = pieces.len() - 1;
    pieces
        .into_iter()
        .enumerate()
        .map(|(i, piece)| {
            let mut flags = 0;
            if keyframe {
                flags |= KEYFRAME;
            }
            if i < last {
                flags |= MORE;
            }
            if i > 0 {
                flags |= CONTINUES;
            }
            let mut out = Vec::with_capacity(VIDEO_HEADER + piece.len());
            out.push(match source {
                VideoSource::Camera => CAMERA_TAG,
                VideoSource::Screen => SCREEN_TAG,
            });
            out.extend_from_slice(&capture_samples.to_le_bytes());
            out.push(flags);
            out.extend_from_slice(piece);
            out
        })
        .collect()
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, thiserror::Error)]
pub enum PacketError {
    #[error("an Opus packet table holds at most 65535 packets of at most 65535 bytes")]
    TooLarge,
    #[error("the Opus packet table does not start with MLD1")]
    Magic,
    #[error("the Opus packet table is shorter than its header says")]
    Truncated,
    #[error("the Opus packet table has bytes after its last packet")]
    Trailing,
}

/// `"MLD1"`, packet count as u16 LE, each packet length as u16 BE, then the packets back to back.
pub fn pack_opus(packets: &[&[u8]]) -> Result<Vec<u8>, PacketError> {
    let count = u16::try_from(packets.len()).map_err(|_| PacketError::TooLarge)?;
    let body: usize = packets.iter().map(|p| p.len()).sum();
    let mut out = Vec::with_capacity(6 + packets.len() * 2 + body);
    out.extend_from_slice(OPUS_MAGIC);
    out.extend_from_slice(&count.to_le_bytes());
    for p in packets {
        out.extend_from_slice(&u16::try_from(p.len()).map_err(|_| PacketError::TooLarge)?.to_be_bytes());
    }
    for p in packets {
        out.extend_from_slice(p);
    }
    Ok(out)
}

pub fn unpack_opus(table: &[u8]) -> Result<Vec<&[u8]>, PacketError> {
    let (magic, rest) = table.split_at_checked(4).ok_or(PacketError::Truncated)?;
    if magic != OPUS_MAGIC {
        return Err(PacketError::Magic);
    }
    let (count, mut rest) = rest.split_at_checked(2).ok_or(PacketError::Truncated)?;
    let count = usize::from(u16::from_le_bytes([count[0], count[1]]));
    let (lengths, body) = rest.split_at_checked(count * 2).ok_or(PacketError::Truncated)?;
    rest = body;
    let mut packets = Vec::with_capacity(count);
    for len in lengths.as_chunks::<2>().0 {
        let (packet, after) = rest.split_at_checked(usize::from(u16::from_be_bytes(*len))).ok_or(PacketError::Truncated)?;
        packets.push(packet);
        rest = after;
    }
    if rest.is_empty() { Ok(packets) } else { Err(PacketError::Trailing) }
}

/// Play time of mono PCM S16LE.
pub fn pcm16_duration(bytes: usize, sample_rate: u32) -> Duration {
    if sample_rate == 0 {
        return Duration::ZERO;
    }
    Duration::from_micros((bytes as u64 / 2) * 1_000_000 / u64::from(sample_rate))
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
    fn a_large_video_frame_splits_into_ordered_fragments_with_one_capture_time() {
        let at = capture_samples(Duration::from_millis(1500));
        assert_eq!(at, 24_000);
        let parts = video(VideoSource::Screen, at, true, &[7; 25], VIDEO_HEADER + 10);
        assert_eq!(parts.len(), 3);
        for p in &parts {
            assert_eq!(p[0], SCREEN_TAG);
            assert_eq!(u64::from_le_bytes(p[1..9].try_into().unwrap()), 24_000);
        }
        assert_eq!(
            [parts[0][9], parts[1][9], parts[2][9]],
            [KEYFRAME | MORE, KEYFRAME | MORE | CONTINUES, KEYFRAME | CONTINUES]
        );
        assert_eq!(parts.iter().map(|p| p.len() - VIDEO_HEADER).sum::<usize>(), 25);
        let single = video(VideoSource::Camera, 0, false, &[1, 2, 3], 1 << 16);
        assert_eq!(single, [vec![CAMERA_TAG, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 2, 3]]);
    }

    #[test]
    fn opus_tables_round_trip_and_reject_damage() {
        let table = pack_opus(&[&[1, 2, 3], &[], &[9]]).unwrap();
        assert_eq!(&table[..6], b"MLD1\x03\x00");
        assert_eq!(&table[6..12], [0, 3, 0, 0, 0, 1]);
        assert_eq!(unpack_opus(&table).unwrap(), [&[1u8, 2, 3][..], &[], &[9]]);
        assert_eq!(unpack_opus(&table[..table.len() - 1]), Err(PacketError::Truncated));
        assert_eq!(unpack_opus(&[table.as_slice(), &[0]].concat()), Err(PacketError::Trailing));
        assert_eq!(unpack_opus(b"MLD2\x00\x00"), Err(PacketError::Magic));
        assert_eq!(unpack_opus(b"MLD1"), Err(PacketError::Truncated));
    }
}
