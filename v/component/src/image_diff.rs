//! The difference mask between a before and an after screenshot for the acceptance reviewer: both scaled to one width
//! (the width they align on), changed pixels painted over transparency, and the share that changed.

use std::fmt;
use std::io::Cursor;
use std::num::NonZeroUsize;
use std::path::{Path, PathBuf};
use std::sync::{Mutex, OnceLock};

use base64::Engine as _;
use base64::engine::general_purpose::STANDARD as BASE64;
use image::imageops::FilterType;
use image::{ImageFormat, Rgba, RgbaImage};
use nsh_core::prelude::*;
use v_cache::{LruCache, hash_str};

/// A channel differs once it moves more than this, so antialiasing and compression noise read as unchanged.
const CHANNEL_TOLERANCE: u8 = 32;
const CHANGED: Rgba<u8> = Rgba([255, 45, 85, 200]);
const UNCHANGED: Rgba<u8> = Rgba([0, 0, 0, 0]);
const CACHE_CAPACITY: usize = 8;

/// The difference mask of a before/after pair, returned by `VvRichExport::image_diff_mask`.
#[derive(Debug, Clone, Default, PartialEq, JsObject)]
pub struct VvImageDiffMask {
    pub ok: bool,
    /// The mask as a PNG data URL, `width` by `height`: changed pixels in red, the rest transparent.
    pub mask_data_url: Option<SharedString>,
    pub width: u32,
    pub height: u32,
    pub before_width: u32,
    pub before_height: u32,
    pub after_width: u32,
    pub after_height: u32,
    /// The share of the mask's pixels that changed, 0 to 1.
    pub changed: f64,
    pub error: Option<SharedString>,
}

/// The mask of `before` against `after`, both scaled to `width` (at most the after's width); rows only one image
/// reaches count as changed. Returns the mask and the share of its pixels that changed.
pub fn diff_mask(before: &RgbaImage, after: &RgbaImage, max_width: u32) -> (RgbaImage, f64) {
    let width = after.width().min(max_width).max(1);
    let scaled = |img: &RgbaImage| {
        let height = ((u64::from(img.height()) * u64::from(width)) / u64::from(img.width().max(1))).max(1) as u32;
        image::imageops::resize(img, width, height, FilterType::Triangle)
    };
    let (b, a) = (scaled(before), scaled(after));
    let height = b.height().max(a.height());
    let mut mask = RgbaImage::new(width, height);
    let mut changed = 0u64;
    for y in 0..height {
        for x in 0..width {
            let differs = match (b.get_pixel_checked(x, y), a.get_pixel_checked(x, y)) {
                (Some(p), Some(q)) => p.0.iter().zip(q.0.iter()).take(3).any(|(l, r)| l.abs_diff(*r) > CHANNEL_TOLERANCE),
                _ => true,
            };
            if differs {
                changed += 1;
            }
            mask.put_pixel(x, y, if differs { CHANGED } else { UNCHANGED });
        }
    }
    let share = changed as f64 / (f64::from(width) * f64::from(height));
    (mask, share)
}

/// Where an image comes from: a local file (a path or a `file://` URI) or bytes inlined as a `data:` URI, the two forms
/// the pages resolve screenshots to.
enum Source<'a> {
    File(&'a Path),
    Inline(&'a str),
}

#[derive(Debug)]
enum ImageDiffError {
    FileOpen { path: PathBuf, source: image::ImageError },
    InvalidDataUri,
    Base64Decode(base64::DecodeError),
    ImageDecode(image::ImageError),
    PngEncode(image::ImageError),
}

impl fmt::Display for ImageDiffError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::FileOpen { path, source } => write!(f, "{}: {source}", path.display()),
            Self::InvalidDataUri => f.write_str("not a base64 data URI"),
            Self::Base64Decode(err) => write!(f, "{err}"),
            Self::ImageDecode(err) => write!(f, "{err}"),
            Self::PngEncode(err) => write!(f, "{err}"),
        }
    }
}

impl std::error::Error for ImageDiffError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::FileOpen { source, .. } => Some(source),
            Self::InvalidDataUri => None,
            Self::Base64Decode(err) => Some(err),
            Self::ImageDecode(err) | Self::PngEncode(err) => Some(err),
        }
    }
}

impl From<base64::DecodeError> for ImageDiffError {
    fn from(err: base64::DecodeError) -> Self {
        Self::Base64Decode(err)
    }
}

impl<'a> Source<'a> {
    fn of(src: &'a str) -> Self {
        let src = src.trim();
        if src.starts_with("data:") {
            Source::Inline(src)
        } else {
            Source::File(Path::new(src.strip_prefix("file://").unwrap_or(src)))
        }
    }

    /// What the cache keys on: a file's size and modification time, or a hash of the inlined bytes.
    fn stamp(&self) -> String {
        match self {
            Source::File(path) => {
                let meta = std::fs::metadata(path).ok();
                let modified = meta
                    .as_ref()
                    .and_then(|m| m.modified().ok())
                    .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok());
                format!("{}:{:?}:{:?}", path.display(), meta.map(|m| m.len()), modified)
            }
            Source::Inline(raw) => format!("data:{}:{}", raw.len(), hash_str(raw)),
        }
    }

    fn decode(&self) -> Result<RgbaImage, ImageDiffError> {
        match self {
            Source::File(path) => image::open(path).map(|img| img.to_rgba8()).map_err(|source| ImageDiffError::FileOpen {
                path: path.to_path_buf(),
                source,
            }),
            Source::Inline(raw) => {
                let payload = raw.split_once(";base64,").map(|(_, b)| b).ok_or(ImageDiffError::InvalidDataUri)?;
                let bytes = BASE64.decode(payload.trim())?;
                image::load_from_memory(&bytes).map(|img| img.to_rgba8()).map_err(ImageDiffError::ImageDecode)
            }
        }
    }
}

fn cache() -> &'static Mutex<LruCache<String, VvImageDiffMask>> {
    static CACHE: OnceLock<Mutex<LruCache<String, VvImageDiffMask>>> = OnceLock::new();
    CACHE.get_or_init(|| Mutex::new(LruCache::new(NonZeroUsize::new(CACHE_CAPACITY).expect("non-zero capacity"))))
}

/// Evicts all cached image-diff masks.
pub fn clear_image_diff_cache() {
    cache().lock().unwrap_or_else(|p| p.into_inner()).clear();
}

fn failed(error: ImageDiffError) -> VvImageDiffMask {
    VvImageDiffMask {
        ok: false,
        error: Some(SharedString::from(error.to_string())),
        ..Default::default()
    }
}

/// Encodes a raster RGBA pixel-difference mask as a PNG data URL for `VvRichExport::image_diff_mask`.
fn export_mask_png_data_url(mask: &RgbaImage) -> Result<SharedString, ImageDiffError> {
    let mut png = Vec::new();
    mask.write_to(&mut Cursor::new(&mut png), ImageFormat::Png).map_err(ImageDiffError::PngEncode)?;
    Ok(SharedString::from(format!("data:image/png;base64,{}", BASE64.encode(&png))))
}

fn compute(before: &Source<'_>, after: &Source<'_>, max_width: u32) -> VvImageDiffMask {
    let (before, after) = match (before.decode(), after.decode()) {
        (Ok(b), Ok(a)) => (b, a),
        (Err(e), _) | (_, Err(e)) => return failed(e),
    };
    let (mask, changed) = diff_mask(&before, &after, max_width);
    let mask_data_url = match export_mask_png_data_url(&mask) {
        Ok(url) => Some(url),
        Err(e) => return failed(e),
    };
    VvImageDiffMask {
        ok: true,
        mask_data_url,
        width: mask.width(),
        height: mask.height(),
        before_width: before.width(),
        before_height: before.height(),
        after_width: after.width(),
        after_height: after.height(),
        changed,
        error: None,
    }
}

/// The mask for two images, each a local path, a `file://` URI or a `data:` URI; remembered per pair while neither
/// changes. Decoding and comparing run on a worker thread, off the UI thread.
pub async fn image_diff_mask(before_src: String, after_src: String, max_width: u32) -> VvImageDiffMask {
    crate::highlight::run_offloaded(move || image_diff_mask_blocking(&before_src, &after_src, max_width)).await
}

fn image_diff_mask_blocking(before_src: &str, after_src: &str, max_width: u32) -> VvImageDiffMask {
    let (before, after) = (Source::of(before_src), Source::of(after_src));
    let key = format!("{}\n{}\n{max_width}", before.stamp(), after.stamp());
    if let Some(hit) = cache().lock().unwrap_or_else(|p| p.into_inner()).get(&key) {
        return hit.clone();
    }
    let made = compute(&before, &after, max_width.clamp(16, 1024));
    if made.ok {
        cache().lock().unwrap_or_else(|p| p.into_inner()).insert(key, made.clone());
    }
    made
}

#[cfg(test)]
mod tests {
    use super::*;

    fn solid(width: u32, height: u32, color: [u8; 4]) -> RgbaImage {
        RgbaImage::from_pixel(width, height, Rgba(color))
    }

    #[test]
    fn unchanged_pixels_stay_clear_and_changed_ones_are_marked() {
        let before = solid(40, 20, [10, 10, 10, 255]);
        let mut after = before.clone();
        for x in 0..20 {
            for y in 0..20 {
                after.put_pixel(x, y, Rgba([200, 10, 10, 255]));
            }
        }
        let (mask, changed) = diff_mask(&before, &after, 40);
        assert_eq!((mask.width(), mask.height()), (40, 20));
        assert!((changed - 0.5).abs() < 0.05, "{changed}");
        assert_eq!(*mask.get_pixel(5, 5), CHANGED);
        assert_eq!(*mask.get_pixel(35, 5), UNCHANGED);
    }

    #[test]
    fn small_noise_is_not_a_change_and_sizes_align_on_width() {
        let before = solid(80, 40, [100, 100, 100, 255]);
        let after = solid(40, 30, [110, 100, 95, 255]);
        let (mask, changed) = diff_mask(&before, &after, 400);
        assert_eq!(mask.width(), 40, "both scale to the after's width");
        assert_eq!(mask.height(), 30, "the taller of the scaled pair");
        let unchanged_rows = (0..20).all(|y| *mask.get_pixel(0, y) == UNCHANGED);
        assert!(unchanged_rows);
        assert_eq!(*mask.get_pixel(0, 25), CHANGED, "rows only the after reaches count as changed");
        assert!(changed > 0.3 && changed < 0.4, "{changed}");
    }

    #[test]
    fn inline_images_diff_like_files() {
        let encode = |img: &RgbaImage| {
            let mut png = Vec::new();
            img.write_to(&mut Cursor::new(&mut png), ImageFormat::Png).unwrap();
            format!("data:image/png;base64,{}", BASE64.encode(&png))
        };
        let before = encode(&solid(8, 8, [0, 0, 0, 255]));
        let after = encode(&solid(8, 8, [255, 255, 255, 255]));
        let res = image_diff_mask_blocking(&before, &after, 256);
        assert!(res.ok, "{:?}", res.error);
        assert_eq!((res.width, res.after_width), (8, 8));
        assert!((res.changed - 1.0).abs() < f64::EPSILON);
        assert!(res.mask_data_url.as_deref().is_some_and(|u| u.starts_with("data:image/png;base64,")));
    }

    #[test]
    fn missing_files_fail_with_a_reason() {
        let res = image_diff_mask_blocking("/nonexistent/before.png", "/nonexistent/after.png", 256);
        assert!(!res.ok);
        assert!(res.error.is_some());
    }
}
