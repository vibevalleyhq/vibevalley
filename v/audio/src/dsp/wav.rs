// wav.rs: 16-bit PCM and 32-bit IEEE float stereo RIFF WAV encoding and buffered writing.

use std::fs::{self, File};
use std::io::{BufWriter, Write};
use std::path::Path;

use crate::AudioError;

const WRITE_CHUNK_FRAMES: usize = 16_384;

/// Converts a normalized `f32` sample to signed 16-bit PCM with symmetric rounding and clamping.
#[inline]
pub fn f32_to_i16(sample: f32) -> i16 {
    if !sample.is_finite() {
        return 0;
    }
    let clamped = sample.clamp(-1.0, 1.0);
    (clamped * 32_767.0).round() as i16
}

/// Writes a 44-byte RIFF WAVE header for interleaved stereo PCM or IEEE float audio.
pub fn write_wav_header<W: Write>(
    writer: &mut W,
    channels: u16,
    sample_rate: u32,
    bits_per_sample: u16,
    is_float: bool,
    frames: usize,
) -> Result<(), AudioError> {
    let bytes_per_sample = u32::from(bits_per_sample / 8);
    let block_align = u32::from(channels) * bytes_per_sample;
    let byte_rate = sample_rate.checked_mul(block_align).ok_or(AudioError::WavLimit("WAV byte rate overflow"))?;
    let data_bytes_u64 = (frames as u64) * u64::from(block_align);
    let data_bytes = u32::try_from(data_bytes_u64).map_err(|_| AudioError::WavLimit("WAV data size exceeds 4 GiB RIFF limit"))?;
    let riff_size = 36u32.checked_add(data_bytes).ok_or(AudioError::WavLimit("WAV RIFF size exceeds 4 GiB limit"))?;
    let format_tag: u16 = if is_float { 3 } else { 1 };
    let block_align_u16 = u16::try_from(block_align).map_err(|_| AudioError::WavLimit("WAV block align overflow"))?;

    let mut hdr = [0u8; 44];
    hdr[0..4].copy_from_slice(b"RIFF");
    hdr[4..8].copy_from_slice(&riff_size.to_le_bytes());
    hdr[8..12].copy_from_slice(b"WAVE");
    hdr[12..16].copy_from_slice(b"fmt ");
    hdr[16..20].copy_from_slice(&16u32.to_le_bytes());
    hdr[20..22].copy_from_slice(&format_tag.to_le_bytes());
    hdr[22..24].copy_from_slice(&channels.to_le_bytes());
    hdr[24..28].copy_from_slice(&sample_rate.to_le_bytes());
    hdr[28..32].copy_from_slice(&byte_rate.to_le_bytes());
    hdr[32..34].copy_from_slice(&block_align_u16.to_le_bytes());
    hdr[34..36].copy_from_slice(&bits_per_sample.to_le_bytes());
    hdr[36..40].copy_from_slice(b"data");
    hdr[40..44].copy_from_slice(&data_bytes.to_le_bytes());

    writer.write_all(&hdr).map_err(AudioError::WavHeaderWrite)
}

/// Encodes stereo `f32` channels as an in-memory 16-bit PCM RIFF WAV byte buffer.
pub fn encode_wav_i16(left: &[f32], right: &[f32], sample_rate: u32) -> Result<Vec<u8>, AudioError> {
    let frames = left.len().min(right.len());
    let mut out = Vec::with_capacity(44 + frames * 4);
    write_wav_header(&mut out, 2, sample_rate, 16, false, frames)?;
    for i in 0..frames {
        out.extend_from_slice(&f32_to_i16(left[i]).to_le_bytes());
        out.extend_from_slice(&f32_to_i16(right[i]).to_le_bytes());
    }
    Ok(out)
}

/// Encodes stereo `f32` channels as an in-memory 32-bit IEEE float RIFF WAV byte buffer.
pub fn encode_wav_f32(left: &[f32], right: &[f32], sample_rate: u32) -> Result<Vec<u8>, AudioError> {
    let frames = left.len().min(right.len());
    let mut out = Vec::with_capacity(44 + frames * 8);
    write_wav_header(&mut out, 2, sample_rate, 32, true, frames)?;
    for i in 0..frames {
        out.extend_from_slice(&left[i].to_le_bytes());
        out.extend_from_slice(&right[i].to_le_bytes());
    }
    Ok(out)
}

/// Writes stereo `f32` channels to `path` as a 16-bit PCM RIFF WAV file.
pub fn write_wav_i16(path: &Path, left: &[f32], right: &[f32], sample_rate: u32) -> Result<(), AudioError> {
    let frames = left.len().min(right.len());
    let _ = fs::remove_file(path);
    let file = File::create(path).map_err(|source| AudioError::WriteFile {
        path: path.to_path_buf(),
        source,
    })?;
    let mut writer = BufWriter::with_capacity(256 * 1024, file);
    write_wav_header(&mut writer, 2, sample_rate, 16, false, frames).map_err(|source| AudioError::WriteFileHeader {
        path: path.to_path_buf(),
        source: Box::new(source),
    })?;

    let mut scratch = vec![0u8; WRITE_CHUNK_FRAMES * 4];
    let mut at = 0usize;
    while at < frames {
        let n = WRITE_CHUNK_FRAMES.min(frames - at);
        let mut off = 0usize;
        for i in at..at + n {
            let l = f32_to_i16(left[i]).to_le_bytes();
            let r = f32_to_i16(right[i]).to_le_bytes();
            scratch[off] = l[0];
            scratch[off + 1] = l[1];
            scratch[off + 2] = r[0];
            scratch[off + 3] = r[1];
            off += 4;
        }
        writer.write_all(&scratch[..off]).map_err(|source| AudioError::WriteFile {
            path: path.to_path_buf(),
            source,
        })?;
        at += n;
    }
    writer.flush().map_err(|source| AudioError::FlushFile {
        path: path.to_path_buf(),
        source,
    })
}

/// Writes stereo `f32` channels to `path` as a 32-bit IEEE float RIFF WAV file.
pub fn write_wav_f32(path: &Path, left: &[f32], right: &[f32], sample_rate: u32) -> Result<(), AudioError> {
    let frames = left.len().min(right.len());
    let _ = fs::remove_file(path);
    let file = File::create(path).map_err(|source| AudioError::WriteFile {
        path: path.to_path_buf(),
        source,
    })?;
    let mut writer = BufWriter::with_capacity(256 * 1024, file);
    write_wav_header(&mut writer, 2, sample_rate, 32, true, frames).map_err(|source| AudioError::WriteFileHeader {
        path: path.to_path_buf(),
        source: Box::new(source),
    })?;

    let mut scratch = vec![0u8; WRITE_CHUNK_FRAMES * 8];
    let mut at = 0usize;
    while at < frames {
        let n = WRITE_CHUNK_FRAMES.min(frames - at);
        let mut off = 0usize;
        for i in at..at + n {
            let l = left[i].to_le_bytes();
            let r = right[i].to_le_bytes();
            scratch[off..off + 4].copy_from_slice(&l);
            scratch[off + 4..off + 8].copy_from_slice(&r);
            off += 8;
        }
        writer.write_all(&scratch[..off]).map_err(|source| AudioError::WriteFile {
            path: path.to_path_buf(),
            source,
        })?;
        at += n;
    }
    writer.flush().map_err(|source| AudioError::FlushFile {
        path: path.to_path_buf(),
        source,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn le_u16(b: &[u8]) -> u16 {
        u16::from_le_bytes([b[0], b[1]])
    }

    fn le_u32(b: &[u8]) -> u32 {
        u32::from_le_bytes([b[0], b[1], b[2], b[3]])
    }

    #[test]
    fn encodes_16bit_pcm_wav_header_and_rounding() {
        let left = [0.0f32, 1.0, -1.0, 1.5, -1.5, f32::NAN, 0.5 / 32_767.0];
        let right = [0.5f32, -0.5, 0.25, -0.25, 0.0, 0.0, -0.5 / 32_767.0];
        let bytes = encode_wav_i16(&left, &right, 48_000).unwrap();

        assert_eq!(bytes.len(), 44 + left.len() * 4);
        assert_eq!(&bytes[0..4], b"RIFF");
        assert_eq!(le_u32(&bytes[4..8]), 36 + (left.len() as u32) * 4);
        assert_eq!(&bytes[8..12], b"WAVE");
        assert_eq!(&bytes[12..16], b"fmt ");
        assert_eq!(le_u32(&bytes[16..20]), 16);
        assert_eq!(le_u16(&bytes[20..22]), 1);
        assert_eq!(le_u16(&bytes[22..24]), 2);
        assert_eq!(le_u32(&bytes[24..28]), 48_000);
        assert_eq!(le_u32(&bytes[28..32]), 48_000 * 4);
        assert_eq!(le_u16(&bytes[32..34]), 4);
        assert_eq!(le_u16(&bytes[34..36]), 16);
        assert_eq!(&bytes[36..40], b"data");
        assert_eq!(le_u32(&bytes[40..44]), (left.len() as u32) * 4);

        let sample_at = |frame: usize, ch: usize| -> i16 {
            let idx = 44 + frame * 4 + ch * 2;
            i16::from_le_bytes([bytes[idx], bytes[idx + 1]])
        };
        assert_eq!(sample_at(0, 0), 0);
        assert_eq!(sample_at(1, 0), 32_767);
        assert_eq!(sample_at(2, 0), -32_767);
        assert_eq!(sample_at(3, 0), 32_767);
        assert_eq!(sample_at(4, 0), -32_767);
        assert_eq!(sample_at(5, 0), 0);
        assert_eq!(sample_at(6, 0), 1);
        assert_eq!(sample_at(6, 1), -1);
    }

    #[test]
    fn encodes_32bit_float_wav_header_and_exact_samples() {
        let left = [0.25f32, -0.75, 0.123_456_79];
        let right = [-0.5f32, 0.875, -0.987_654_3];
        let bytes = encode_wav_f32(&left, &right, 48_000).unwrap();

        assert_eq!(bytes.len(), 44 + left.len() * 8);
        assert_eq!(le_u16(&bytes[20..22]), 3);
        assert_eq!(le_u16(&bytes[22..24]), 2);
        assert_eq!(le_u32(&bytes[24..28]), 48_000);
        assert_eq!(le_u32(&bytes[28..32]), 48_000 * 8);
        assert_eq!(le_u16(&bytes[32..34]), 8);
        assert_eq!(le_u16(&bytes[34..36]), 32);
        assert_eq!(le_u32(&bytes[40..44]), (left.len() as u32) * 8);

        for i in 0..left.len() {
            let idx = 44 + i * 8;
            let l = f32::from_le_bytes(bytes[idx..idx + 4].try_into().unwrap());
            let r = f32::from_le_bytes(bytes[idx + 4..idx + 8].try_into().unwrap());
            assert_eq!(l.to_bits(), left[i].to_bits());
            assert_eq!(r.to_bits(), right[i].to_bits());
        }
    }
}
