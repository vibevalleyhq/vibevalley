//! Container signature and audio stream validation for staged media inputs
//! and fetched media results.

use std::path::Path;

use v_core::task::try_blocking;
use vibevalley_core::i18n::t;
use vibevalley_protocol::{ApiError, BizCode, MediaInputKind, MediaInputRequest};

fn refused(key: &str) -> ApiError {
    ApiError::new(BizCode::MediaRefused, t(&format!("server.media.{key}"), &[]))
}

pub fn declared(r: &MediaInputRequest) -> Result<(), ApiError> {
    let (mimes, max): (&[&str], i64) = match r.kind {
        MediaInputKind::Image => (&["image/png", "image/jpeg", "image/webp", "image/gif", "image/bmp", "image/tiff"], 30_000_000),
        MediaInputKind::Video => (
            &[
                "video/mp4",
                "video/x-m4v",
                "video/quicktime",
                "video/x-msvideo",
                "video/webm",
                "video/x-matroska",
            ],
            200_000_000,
        ),
        MediaInputKind::Audio => (&["audio/wav", "audio/mpeg", "audio/mp4", "audio/flac", "audio/ogg", "audio/webm"], 512_000_000),
    };
    if !(16..=max).contains(&r.size)
        || !mimes.contains(&r.mime.as_str())
        || !(1..=256).contains(&r.name.chars().count())
        || r.name.trim().is_empty()
        || r.name.chars().any(|c| c.is_control() || c == '/' || c == '\\')
    {
        return Err(refused("inputInvalid"));
    }
    Ok(())
}

pub fn container(mime: &str, b: &[u8]) -> bool {
    let at = |n: usize, s: &[u8]| b.get(n..n + s.len()) == Some(s);
    match mime {
        "image/png" => at(0, b"\x89PNG\r\n\x1a\n"),
        "image/jpeg" => at(0, b"\xff\xd8\xff"),
        "image/webp" => at(0, b"RIFF") && at(8, b"WEBP"),
        "image/gif" => at(0, b"GIF87a") || at(0, b"GIF89a"),
        "image/bmp" => at(0, b"BM"),
        "image/tiff" => at(0, b"II\x2a\0") || at(0, b"MM\0\x2a"),
        "video/mp4" | "video/x-m4v" | "audio/mp4" => at(4, b"ftyp"),
        "video/quicktime" => [b"ftyp", b"moov", b"mdat", b"wide", b"free"].iter().any(|s| at(4, *s)),
        "video/x-msvideo" => at(0, b"RIFF") && at(8, b"AVI "),
        "video/webm" | "video/x-matroska" | "audio/webm" => at(0, b"\x1a\x45\xdf\xa3"),
        "audio/wav" => at(0, b"RIFF") && at(8, b"WAVE"),
        "audio/mpeg" => at(0, b"ID3") || (b.first() == Some(&255) && b.get(1).is_some_and(|v| v & 0xe0 == 0xe0)),
        "audio/flac" => at(0, b"fLaC"),
        "audio/ogg" => at(0, b"OggS"),
        _ => false,
    }
}

/// Inspects audio containers without loading the whole upload into memory.
/// Packet durations are counted when the container has no declared duration.
pub async fn audio(path: &Path, mime: &str) -> Result<(), ApiError> {
    use symphonia::core::io::MediaSourceStream;
    let file = tokio::fs::File::open(path).await.map_err(|_| refused("inputStorage"))?.into_std().await;
    let mime = mime.to_string();
    try_blocking(
        move || -> Result<(), ApiError> {
            let mut file = file;
            if mime == "audio/wav" {
                wave(&mut file)?;
                use std::io::Seek;
                file.seek(std::io::SeekFrom::Start(0)).map_err(|_| refused("inputInvalid"))?;
            }
            inspect(MediaSourceStream::new(Box::new(file), Default::default()), &mime).map(|_| ())
        },
        || refused("inputInvalid"),
    )
    .await
}

/// Audio container metadata extracted by probing stream packets.
pub struct AudioFacts {
    pub sample_rate: u32,
    pub channels: usize,
    pub bits: Option<u32>,
    pub seconds: f64,
}

/// Zero-copy `MediaSource` backed by `Arc<Vec<u8>>` so large audio buffers are never cloned for probing.
struct SharedBytesSource {
    bytes: std::sync::Arc<Vec<u8>>,
    pos: usize,
}

impl std::io::Read for SharedBytesSource {
    fn read(&mut self, buf: &mut [u8]) -> std::io::Result<usize> {
        let remaining = self.bytes.get(self.pos..).unwrap_or(&[]);
        let n = remaining.len().min(buf.len());
        buf[..n].copy_from_slice(&remaining[..n]);
        self.pos += n;
        Ok(n)
    }
}

impl std::io::Seek for SharedBytesSource {
    fn seek(&mut self, pos: std::io::SeekFrom) -> std::io::Result<u64> {
        let len = self.bytes.len() as i64;
        let next = match pos {
            std::io::SeekFrom::Start(n) => i64::try_from(n).unwrap_or(i64::MAX),
            std::io::SeekFrom::End(d) => len.saturating_add(d),
            std::io::SeekFrom::Current(d) => (self.pos as i64).saturating_add(d),
        };
        if next < 0 {
            return Err(std::io::Error::new(std::io::ErrorKind::InvalidInput, "seek before start"));
        }
        self.pos = usize::try_from(next).unwrap_or(usize::MAX).min(self.bytes.len());
        Ok(self.pos as u64)
    }
}

impl symphonia::core::io::MediaSource for SharedBytesSource {
    fn is_seekable(&self) -> bool {
        true
    }

    fn byte_len(&self) -> Option<u64> {
        Some(self.bytes.len() as u64)
    }
}

/// Reads audio facts from in-memory bytes without cloning the buffer, returning the original `Vec<u8>`.
pub fn audio_facts_owned(bytes: Vec<u8>, mime: &str) -> Result<(Vec<u8>, AudioFacts), ApiError> {
    use symphonia::core::io::MediaSourceStream;
    let shared = std::sync::Arc::new(bytes);
    let source = SharedBytesSource { bytes: shared.clone(), pos: 0 };
    let facts = inspect(MediaSourceStream::new(Box::new(source), Default::default()), mime)?;
    let recovered = std::sync::Arc::try_unwrap(shared).unwrap_or_else(|arc| (*arc).clone());
    Ok((recovered, facts))
}

/// Reads audio facts from owned bytes when the caller does not need the buffer back.
pub fn audio_facts(bytes: Vec<u8>, mime: &str) -> Result<AudioFacts, ApiError> {
    audio_facts_owned(bytes, mime).map(|(_, facts)| facts)
}

fn inspect(source: symphonia::core::io::MediaSourceStream<'static>, mime: &str) -> Result<AudioFacts, ApiError> {
    use symphonia::core::formats::{TrackType, probe::Hint};
    let bad = || refused("inputInvalid");
    let mut format = symphonia::default::get_probe()
        .probe(&Hint::new(), source, Default::default(), Default::default())
        .map_err(|_| bad())?;
    if format.default_track(TrackType::Video).is_some() {
        return Err(bad());
    }
    let track = format.default_track(TrackType::Audio).ok_or_else(bad)?;
    let params = track.codec_params.as_ref().and_then(|p| p.audio()).ok_or_else(bad)?;
    if !params.sample_rate.is_some_and(|r| (8000..=384000).contains(&r))
        || !params.channels.as_ref().is_some_and(|c| (1..=32).contains(&c.count()))
        || params.bits_per_sample.is_some_and(|b| !(1..=64).contains(&b))
    {
        return Err(bad());
    }
    if params.codec == symphonia::core::codecs::audio::CODEC_ID_NULL_AUDIO
        || (mime == "audio/mpeg" && params.codec != symphonia::core::codecs::audio::well_known::CODEC_ID_MP3)
    {
        return Err(bad());
    }
    let (sample_rate, channels, bits) = (
        params.sample_rate.unwrap_or(0),
        params.channels.as_ref().map(|c| c.count()).unwrap_or(0),
        params.bits_per_sample,
    );
    let facts = |seconds| AudioFacts {
        sample_rate,
        channels,
        bits,
        seconds,
    };
    // O(1) header duration fast path when container metadata already reports frame count.
    if let Some(num_frames) = track.num_frames
        && num_frames > 0
        && sample_rate > 0
    {
        let seconds = num_frames as f64 / f64::from(sample_rate);
        if seconds > 0.0 && seconds.is_finite() && seconds <= 3600.0 {
            return Ok(facts(seconds));
        }
    }
    let id = track.id;
    let base = track.time_base.ok_or_else(bad)?;
    let mut seconds = 0.0;
    while let Some(packet) = format.next_packet().map_err(|_| bad())? {
        if packet.track_id != id {
            continue;
        }
        let t = base.calc_duration(packet.dur).ok_or_else(bad)?;
        seconds += t.as_secs_f64();
        if seconds > 3600.0 {
            return Err(bad());
        }
    }
    if seconds <= 0.0 || !seconds.is_finite() {
        return Err(bad());
    }
    Ok(facts(seconds))
}

/// Validates RIFF lengths, PCM layout, and data chunk alignment of a WAV file.
fn wave<F: std::io::Read + std::io::Seek>(file: &mut F) -> Result<(), ApiError> {
    use std::io::SeekFrom;
    let bad = || refused("inputInvalid");
    let size = file.seek(SeekFrom::End(0)).map_err(|_| bad())?;
    file.seek(SeekFrom::Start(0)).map_err(|_| bad())?;
    let mut header = [0; 12];
    file.read_exact(&mut header).map_err(|_| bad())?;
    let u32_at = |b: &[u8], n: usize| u32::from_le_bytes(b[n..n + 4].try_into().unwrap_or([0; 4]));
    let u16_at = |b: &[u8], n: usize| u16::from_le_bytes(b[n..n + 2].try_into().unwrap_or([0; 2]));
    if &header[..4] != b"RIFF" || &header[8..] != b"WAVE" || u32_at(&header, 4) as u64 + 8 != size {
        return Err(bad());
    }
    let mut offset = 12;
    let mut block = 0;
    let mut data = false;
    while offset < size {
        file.seek(SeekFrom::Start(offset)).map_err(|_| bad())?;
        let mut chunk = [0; 8];
        file.read_exact(&mut chunk).map_err(|_| bad())?;
        let len = u32_at(&chunk, 4) as u64;
        let end = offset + 8 + len + len % 2;
        if end > size {
            return Err(bad());
        }
        if &chunk[..4] == b"fmt " {
            if block != 0 || !(16..=40).contains(&len) {
                return Err(bad());
            }
            let mut fmt = vec![0; len as usize];
            file.read_exact(&mut fmt).map_err(|_| bad())?;
            if len != 16 && (len < 18 || u16_at(&fmt, 16) as u64 != len - 18) {
                return Err(bad());
            }
            let mut encoding = u16_at(&fmt, 0);
            let channels = u16_at(&fmt, 2);
            let rate = u32_at(&fmt, 4);
            let bits = u16_at(&fmt, 14);
            if encoding == 0xfffe {
                if len != 40 || u16_at(&fmt, 18) == 0 || u16_at(&fmt, 18) > bits || fmt[26..40] != [0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113] {
                    return Err(bad());
                }
                encoding = u16_at(&fmt, 24);
            }
            if ![1, 3].contains(&encoding)
                || !(1..=8).contains(&channels)
                || !(8000..=192000).contains(&rate)
                || (encoding == 1 && ![8, 16, 24, 32].contains(&bits))
                || (encoding == 3 && bits != 32)
            {
                return Err(bad());
            }
            block = channels as u64 * bits as u64 / 8;
            if u16_at(&fmt, 12) as u64 != block || u32_at(&fmt, 8) as u64 != rate as u64 * block {
                return Err(bad());
            }
        } else if &chunk[..4] == b"data" {
            if data || block == 0 || len == 0 || !len.is_multiple_of(block) {
                return Err(bad());
            }
            data = true;
        }
        offset = end;
    }
    if !data {
        return Err(bad());
    }
    Ok(())
}
