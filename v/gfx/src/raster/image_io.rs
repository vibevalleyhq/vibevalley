//! Row-by-row SHA-256 pixel hashing (`sha2`), BT.709 limited-range NV12 -> RGBA conversion,
//! PNG encoding/decoding (`png`), and `data:` URL decoding (`base64`).

use std::fmt::{self, Write as _};
use std::io::Cursor;

use base64::Engine as _;
use sha2::{Digest as _, Sha256};

/// Errors returned when encoding or decoding PNG buffers.
#[derive(Debug)]
pub enum ImageIoError {
    /// Width * height * 4 overflowed `usize`.
    DimensionsOverflow,
    /// Provided RGBA byte slice length does not match `width * height * 4`.
    BufferLengthMismatch { actual: usize, width: u32, height: u32 },
    /// Failed to write PNG header.
    EncodeHeader(png::EncodingError),
    /// Failed to write PNG image data.
    EncodeWrite(png::EncodingError),
    /// Failed to parse PNG header/metadata.
    DecodeHeader(png::DecodingError),
    /// PNG decoder output buffer size overflowed `usize`.
    OutputBufferOverflow,
    /// Failed to decode PNG frame data.
    DecodeFrame(png::DecodingError),
    /// Decoded PNG uses an unsupported color type.
    UnsupportedColorType(png::ColorType),
}

impl fmt::Display for ImageIoError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::DimensionsOverflow => f.write_str("PNG dimensions overflow"),
            Self::BufferLengthMismatch { actual, width, height } => {
                write!(f, "PNG RGBA buffer length {actual} does not match {width}x{height}x4")
            }
            Self::EncodeHeader(err) => write!(f, "PNG header error: {err}"),
            Self::EncodeWrite(err) => write!(f, "PNG write error: {err}"),
            Self::DecodeHeader(err) => write!(f, "PNG decode error: {err}"),
            Self::OutputBufferOverflow => f.write_str("PNG output buffer size overflow"),
            Self::DecodeFrame(err) => write!(f, "PNG frame decode error: {err}"),
            Self::UnsupportedColorType(color_type) => write!(f, "unsupported PNG color type: {color_type:?}"),
        }
    }
}

impl std::error::Error for ImageIoError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::EncodeHeader(err) | Self::EncodeWrite(err) => Some(err),
            Self::DecodeHeader(err) | Self::DecodeFrame(err) => Some(err),
            Self::DimensionsOverflow | Self::BufferLengthMismatch { .. } | Self::OutputBufferOverflow | Self::UnsupportedColorType(_) => None,
        }
    }
}

/// Formats a byte slice as lower-case hexadecimal (`shasum` style).
pub fn hex_digest(bytes: &[u8]) -> String {
    let mut out = String::with_capacity(bytes.len() * 2);
    for b in bytes {
        let _ = write!(out, "{b:02x}");
    }
    out
}

/// Computes the lower-case SHA-256 hex digest of an arbitrary byte slice.
pub fn sha256_hex(bytes: &[u8]) -> String {
    let mut hasher = Sha256::new();
    hasher.update(bytes);
    hex_digest(&hasher.finalize())
}

/// Computes row-by-row SHA-256 over a single-plane BGRA buffer, ignoring row padding.
pub fn pixel_hash_single_plane(base: &[u8], width: usize, height: usize, row_bytes: usize) -> String {
    let mut hasher = Sha256::new();
    let row_len = width * 4;
    for y in 0..height {
        let start = y * row_bytes;
        hasher.update(&base[start..start + row_len]);
    }
    hex_digest(&hasher.finalize())
}

/// Computes row-by-row SHA-256 over planar pixel data (e.g. NV12 Y then UV), ignoring row padding.
pub fn pixel_hash_planes(planes: &[(&[u8], usize, usize, usize)]) -> String {
    let mut hasher = Sha256::new();
    for &(base, height, bytes_per_row_content, row_bytes) in planes {
        for y in 0..height {
            let start = y * row_bytes;
            hasher.update(&base[start..start + bytes_per_row_content]);
        }
    }
    hex_digest(&hasher.finalize())
}

/// Converts BT.709 limited-range NV12 (`Y` 16..235, `Cb/Cr` 16..240) to opaque RGBA8 `[R, G, B, 255]`.
/// Uses replicated 4:2:0 chroma (`cx = x / 2, cy = y / 2`) matching `vImageConvert_420Yp8_CbCr8ToARGB8888`.
pub fn nv12_to_rgba(y_plane: &[u8], y_rb: usize, uv_plane: &[u8], uv_rb: usize, w: usize, h: usize) -> Vec<u8> {
    let mut out = vec![0u8; w * h * 4];
    for y in 0..h {
        let y_row = &y_plane[y * y_rb..y * y_rb + w];
        let uv_row = &uv_plane[(y / 2) * uv_rb..(y / 2) * uv_rb + (w / 2) * 2];
        let dst_row = &mut out[y * w * 4..(y + 1) * w * 4];
        for x in 0..w {
            let yv = (y_row[x] as f64 - 16.0) / 219.0;
            let cx = x / 2;
            let cb = (uv_row[cx * 2] as f64 - 128.0) / 224.0;
            let cr = (uv_row[cx * 2 + 1] as f64 - 128.0) / 224.0;

            let r = yv + 1.5748 * cr;
            let g = yv - (0.0722 * 1.8556 / 0.7152) * cb - (0.2126 * 1.5748 / 0.7152) * cr;
            let b = yv + 1.8556 * cb;

            let o = x * 4;
            dst_row[o] = (r * 255.0).round().clamp(0.0, 255.0) as u8;
            dst_row[o + 1] = (g * 255.0).round().clamp(0.0, 255.0) as u8;
            dst_row[o + 2] = (b * 255.0).round().clamp(0.0, 255.0) as u8;
            dst_row[o + 3] = 255;
        }
    }
    out
}

/// Converts premultiplied BGRA8 (with optional row padding) to straight RGBA8 for PNG encoding.
pub fn bgra_premul_to_straight_rgba(bgra: &[u8], w: usize, h: usize, row_bytes: usize) -> Vec<u8> {
    let mut out = vec![0u8; w * h * 4];
    for y in 0..h {
        let src = &bgra[y * row_bytes..y * row_bytes + w * 4];
        let dst = &mut out[y * w * 4..(y + 1) * w * 4];
        for x in 0..w {
            let o = x * 4;
            let b = src[o];
            let g = src[o + 1];
            let r = src[o + 2];
            let a = src[o + 3];
            if a == 255 {
                dst[o] = r;
                dst[o + 1] = g;
                dst[o + 2] = b;
                dst[o + 3] = 255;
            } else if a == 0 {
                dst[o] = 0;
                dst[o + 1] = 0;
                dst[o + 2] = 0;
                dst[o + 3] = 0;
            } else {
                let af = a as f64;
                dst[o] = ((r as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 1] = ((g as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 2] = ((b as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 3] = a;
            }
        }
    }
    out
}

/// Converts premultiplied RGBA8 (with optional row padding) to straight RGBA8 for PNG encoding.
pub fn rgba_premul_to_straight_rgba(rgba: &[u8], w: usize, h: usize, row_bytes: usize) -> Vec<u8> {
    let mut out = vec![0u8; w * h * 4];
    for y in 0..h {
        let src = &rgba[y * row_bytes..y * row_bytes + w * 4];
        let dst = &mut out[y * w * 4..(y + 1) * w * 4];
        for x in 0..w {
            let o = x * 4;
            let r = src[o];
            let g = src[o + 1];
            let b = src[o + 2];
            let a = src[o + 3];
            if a == 255 {
                dst[o] = r;
                dst[o + 1] = g;
                dst[o + 2] = b;
                dst[o + 3] = 255;
            } else if a == 0 {
                dst[o] = 0;
                dst[o + 1] = 0;
                dst[o + 2] = 0;
                dst[o + 3] = 0;
            } else {
                let af = a as f64;
                dst[o] = ((r as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 1] = ((g as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 2] = ((b as f64 * 255.0) / af).round().clamp(0.0, 255.0) as u8;
                dst[o + 3] = a;
            }
        }
    }
    out
}

/// Encodes premultiplied BGRA8 (with optional row padding) directly to PNG bytes.
pub fn encode_png_bgra_premul(bgra: &[u8], w: u32, h: u32, row_bytes: usize) -> Result<Vec<u8>, ImageIoError> {
    let straight = bgra_premul_to_straight_rgba(bgra, w as usize, h as usize, row_bytes);
    encode_png_rgba(&straight, w, h)
}

/// Encodes premultiplied RGBA8 (with optional row padding) directly to PNG bytes.
pub fn encode_png_rgba_premul(rgba: &[u8], w: u32, h: u32, row_bytes: usize) -> Result<Vec<u8>, ImageIoError> {
    let straight = rgba_premul_to_straight_rgba(rgba, w as usize, h as usize, row_bytes);
    encode_png_rgba(&straight, w, h)
}

/// Encodes tightly-packed straight RGBA8 pixels into PNG bytes in memory.
pub fn encode_png_rgba(rgba: &[u8], w: u32, h: u32) -> Result<Vec<u8>, ImageIoError> {
    let expected = (w as usize)
        .checked_mul(h as usize)
        .and_then(|n| n.checked_mul(4))
        .ok_or(ImageIoError::DimensionsOverflow)?;
    if rgba.len() != expected {
        return Err(ImageIoError::BufferLengthMismatch {
            actual: rgba.len(),
            width: w,
            height: h,
        });
    }
    let mut buf = Vec::new();
    {
        let mut encoder = png::Encoder::new(&mut buf, w, h);
        encoder.set_color(png::ColorType::Rgba);
        encoder.set_depth(png::BitDepth::Eight);
        let mut writer = encoder.write_header().map_err(ImageIoError::EncodeHeader)?;
        writer.write_image_data(rgba).map_err(ImageIoError::EncodeWrite)?;
    }
    Ok(buf)
}

/// Decodes a PNG buffer into 8-bit premultiplied RGBA pixels, top row first.
pub fn decode_png_premul_rgba(bytes: &[u8]) -> Result<(u32, u32, Vec<u8>), ImageIoError> {
    let mut decoder = png::Decoder::new(Cursor::new(bytes));
    decoder.set_transformations(png::Transformations::EXPAND | png::Transformations::ALPHA);
    let mut reader = decoder.read_info().map_err(ImageIoError::DecodeHeader)?;
    let buf_size = reader.output_buffer_size().ok_or(ImageIoError::OutputBufferOverflow)?;
    let mut buf = vec![0u8; buf_size];
    let info = reader.next_frame(&mut buf).map_err(ImageIoError::DecodeFrame)?;
    buf.truncate(info.buffer_size());

    let w = info.width;
    let h = info.height;
    let rgba = match info.color_type {
        png::ColorType::Rgba => {
            let mut out = buf;
            for px in out.chunks_exact_mut(4) {
                let a = px[3];
                if a < 255 {
                    let af = a as f64 / 255.0;
                    px[0] = (px[0] as f64 * af).round() as u8;
                    px[1] = (px[1] as f64 * af).round() as u8;
                    px[2] = (px[2] as f64 * af).round() as u8;
                }
            }
            out
        }
        png::ColorType::Rgb => {
            let mut out = Vec::with_capacity((w as usize) * (h as usize) * 4);
            for px in buf.chunks_exact(3) {
                out.extend_from_slice(&[px[0], px[1], px[2], 255]);
            }
            out
        }
        png::ColorType::GrayscaleAlpha => {
            let mut out = Vec::with_capacity((w as usize) * (h as usize) * 4);
            for px in buf.chunks_exact(2) {
                let g = px[0];
                let a = px[1];
                let pm = if a < 255 { ((g as f64) * (a as f64 / 255.0)).round() as u8 } else { g };
                out.extend_from_slice(&[pm, pm, pm, a]);
            }
            out
        }
        png::ColorType::Grayscale => {
            let mut out = Vec::with_capacity((w as usize) * (h as usize) * 4);
            for &g in &buf {
                out.extend_from_slice(&[g, g, g, 255]);
            }
            out
        }
        other => return Err(ImageIoError::UnsupportedColorType(other)),
    };
    Ok((w, h, rgba))
}

/// Decodes `data:[<type>][;base64],<payload>` into `(media_type, bytes)`.
pub fn data_url_bytes(s: &str) -> Option<(String, Vec<u8>)> {
    let rest = s.strip_prefix("data:")?;
    let comma = rest.find(',')?;
    let head = &rest[..comma];
    let body = &rest[comma + 1..];
    let data = if head.ends_with(";base64") {
        let filtered: Vec<u8> = body
            .bytes()
            .filter(|&b| b.is_ascii_alphanumeric() || b == b'+' || b == b'/' || b == b'=')
            .collect();
        base64::engine::general_purpose::STANDARD.decode(&filtered).ok()?
    } else {
        percent_decode(body)?
    };
    let media_type = head.split(';').next().unwrap_or("").to_string();
    Some((media_type, data))
}

fn percent_decode(input: &str) -> Option<Vec<u8>> {
    let bytes = input.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            if i + 2 >= bytes.len() {
                return None;
            }
            let hi = hex_val(bytes[i + 1])?;
            let lo = hex_val(bytes[i + 2])?;
            out.push((hi << 4) | lo);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    // Validate UTF-8 to match Swift `removingPercentEncoding?.data(using: .utf8)`.
    std::str::from_utf8(&out).ok()?;
    Some(out)
}

fn hex_val(b: u8) -> Option<u8> {
    match b {
        b'0'..=b'9' => Some(b - b'0'),
        b'a'..=b'f' => Some(b - b'a' + 10),
        b'A'..=b'F' => Some(b - b'A' + 10),
        _ => None,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::msl_stdlib::PAPER_NOISE_PNG;

    #[test]
    fn pixel_hash_ignores_row_padding() {
        let padded = [1, 2, 3, 4, 99, 99, 5, 6, 7, 8, 99, 99];
        let tight = [1, 2, 3, 4, 5, 6, 7, 8];
        assert_eq!(pixel_hash_single_plane(&padded, 1, 2, 6), pixel_hash_single_plane(&tight, 1, 2, 4));
    }

    #[test]
    fn nv12_bt709_limited_range_roundtrip_primaries() {
        // BT.709 limited-range white: Y=235, Cb=128, Cr=128 -> (255, 255, 255, 255)
        let rgba = nv12_to_rgba(&[235, 235, 235, 235], 2, &[128, 128], 2, 2, 2);
        assert_eq!(&rgba[0..4], &[255, 255, 255, 255]);
        // BT.709 limited-range black: Y=16, Cb=128, Cr=128 -> (0, 0, 0, 255)
        let black = nv12_to_rgba(&[16, 16, 16, 16], 2, &[128, 128], 2, 2, 2);
        assert_eq!(&black[0..4], &[0, 0, 0, 255]);
    }

    #[test]
    fn png_roundtrip_and_paper_noise_decode() {
        let rgba = [255, 0, 0, 255, 0, 255, 0, 255, 0, 0, 255, 255, 255, 255, 255, 255];
        let png_bytes = encode_png_rgba(&rgba, 2, 2).unwrap();
        assert_eq!(&png_bytes[..8], &[0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]);
        let (w, h, decoded) = decode_png_premul_rgba(&png_bytes).unwrap();
        assert_eq!((w, h), (2, 2));
        assert_eq!(decoded, rgba);

        let (nw, nh, noise) = decode_png_premul_rgba(PAPER_NOISE_PNG).unwrap();
        assert_eq!((nw, nh), (128, 128));
        assert_eq!(noise.len(), 128 * 128 * 4);
    }

    #[test]
    fn data_url_base64_and_percent() {
        let (ty, data) = data_url_bytes("data:image/png;base64,a GVs\nbG8=").unwrap();
        assert_eq!(ty, "image/png");
        assert_eq!(data, b"hello");

        let (ty2, data2) = data_url_bytes("data:image/svg+xml,%3Csvg%3E%3C/svg%3E").unwrap();
        assert_eq!(ty2, "image/svg+xml");
        assert_eq!(data2, b"<svg></svg>");

        assert!(data_url_bytes("not-a-url").is_none());
    }
}
