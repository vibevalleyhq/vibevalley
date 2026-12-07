#![allow(dead_code, clippy::all, reason = "ported Dolly Studio native GPUI media components")]

use smallvec::SmallVec;
use std::{
    cell::{Cell, RefCell},
    collections::{HashMap, HashSet, VecDeque},
    fmt, fs,
    path::{Path, PathBuf},
    rc::Rc,
    sync::{
        Arc, LazyLock,
        atomic::{AtomicUsize, Ordering},
    },
};
use v_core::sync::Mutex;

use image::{Frame, RgbaImage, imageops};
use nsh_platform_gpui::{
    ComponentContext, NativeComponent,
    gpui::{
        self, AnyElement, BorderStyle, Bounds, ContentMask, Corners, Edges, Font, FontWeight, Hsla, InteractiveElement, IntoElement, MouseButton,
        MouseDownEvent, MouseMoveEvent, MouseUpEvent, ParentElement, PathBuilder, Pixels, RenderImage, SharedString, StatefulInteractiveElement, Styled,
        TextAlign, TextRun, Window, canvas, div, fill, linear_color_stop, linear_gradient, point, px, quad, rgb, rgba, size,
    },
};
use serde::Deserialize;
use serde_json::{Value, json};

use super::DollySurfaceError;

const MAX_ATLAS_CACHE_ENTRIES: usize = 4;
const MAX_POSTER_CACHE_ENTRIES: usize = 24;
const MAX_CARD_POSTER_WIDTH: u32 = 640;
const SCRUB_MOVE_THRESHOLD: f32 = 0.015;
const THEME_CARD_DARK: u32 = 0x151412;
const THEME_CARD_DARK_END: u32 = 0x1f1d1a;
const THEME_CARD_LIGHT: u32 = 0xf4f2ee;
const THEME_CARD_LIGHT_END: u32 = 0xe9e5dd;
const THEME_ACCENT_DARK: u32 = 0x7fae4f;
const THEME_ACCENT_LIGHT: u32 = 0x4d7a2a;

/// A single decoded filmstrip thumbnail tile positioned at `time` (seconds).
#[derive(Clone)]
pub struct StripTile {
    pub time: f64,
    pub image: Arc<RenderImage>,
}

impl fmt::Debug for StripTile {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        let dims = self.image.size(0);
        f.debug_struct("StripTile")
            .field("time", &self.time)
            .field("width", &dims.width)
            .field("height", &dims.height)
            .finish()
    }
}

/// Converts a decoded RGBA8 `image::RgbaImage` into a GPUI Metal `RenderImage` (BGRA byte order).
pub fn rgba_image_to_render_image(mut rgba: RgbaImage) -> Arc<RenderImage> {
    for px_val in rgba.pixels_mut() {
        px_val.0.swap(0, 2);
    }
    Arc::new(RenderImage::new(SmallVec::from_elem(Frame::new(rgba), 1)))
}

/// Loads a full-resolution JPEG or PNG poster image from disk for the Studio opening viewport.
pub fn load_poster_image(path: &Path) -> Result<Arc<RenderImage>, DollySurfaceError> {
    let dyn_img = image::open(path).map_err(|e| DollySurfaceError::image(format!("failed to decode poster {}", path.display()), e))?;
    let rgba = dyn_img.to_rgba8();
    if rgba.width() == 0 || rgba.height() == 0 {
        return Err(DollySurfaceError::Frame(format!(
            "poster {} has zero dimensions ({}x{})",
            path.display(),
            rgba.width(),
            rgba.height()
        )));
    }
    Ok(rgba_image_to_render_image(rgba))
}

/// Loads a JPEG or PNG poster image for a 288pt gallery card, downscaling >640px posters to
/// keep GPU texture memory ~9x smaller while preserving 2x Retina sharpness.
fn load_card_poster_image(path: &Path) -> Result<Arc<RenderImage>, DollySurfaceError> {
    let dyn_img = image::open(path).map_err(|e| DollySurfaceError::image(format!("failed to decode poster {}", path.display()), e))?;
    let w = dyn_img.width();
    let h = dyn_img.height();
    if w == 0 || h == 0 {
        return Err(DollySurfaceError::Frame(format!("poster {} has zero dimensions ({w}x{h})", path.display())));
    }
    let resized = if w > MAX_CARD_POSTER_WIDTH {
        let target_h = ((h as u64 * MAX_CARD_POSTER_WIDTH as u64) / w as u64).max(1) as u32;
        dyn_img.resize_exact(MAX_CARD_POSTER_WIDTH, target_h, imageops::FilterType::Triangle)
    } else {
        dyn_img
    };
    Ok(rgba_image_to_render_image(resized.to_rgba8()))
}

#[derive(Debug, Deserialize)]
struct ThumbsManifestFile {
    columns: u32,
    #[serde(default)]
    rows: u32,
    #[serde(rename = "cellWidth")]
    cell_width: u32,
    #[serde(rename = "cellHeight")]
    cell_height: u32,
    #[serde(default)]
    times: Vec<f64>,
}

/// Loads filmstrip tiles from `.dolly/<stem>.thumbs.json` and `.dolly/<stem>.thumbs.jpg`
/// (falling back to stem `"project"` when present for single-project folders), slicing each
/// `(col, row)` cell into a BGRA `Arc<RenderImage>` sorted by `time`.
pub fn load_strip_tiles(project_dir: &Path, stem: &str) -> Vec<StripTile> {
    let dolly_dir = project_dir.join(".dolly");
    let resolved_stem = resolve_thumbs_stem(&dolly_dir, stem);
    let Some(resolved_stem) = resolved_stem else {
        return Vec::new();
    };

    let manifest_path = dolly_dir.join(format!("{resolved_stem}.thumbs.json"));
    let atlas_path = dolly_dir.join(format!("{resolved_stem}.thumbs.jpg"));

    let Ok(manifest_text) = fs::read_to_string(&manifest_path) else {
        return Vec::new();
    };
    let Ok(manifest) = serde_json::from_str::<ThumbsManifestFile>(&manifest_text) else {
        return Vec::new();
    };
    if manifest.columns == 0 || manifest.cell_width == 0 || manifest.cell_height == 0 || manifest.times.is_empty() {
        return Vec::new();
    }

    let Ok(atlas_dyn) = image::open(&atlas_path) else {
        return Vec::new();
    };
    let atlas = atlas_dyn.to_rgba8();
    let atlas_w = atlas.width();
    let atlas_h = atlas.height();
    let cols = manifest.columns;
    let cw = manifest.cell_width;
    let ch = manifest.cell_height;

    let mut tiles = Vec::with_capacity(manifest.times.len());
    for (idx, &time) in manifest.times.iter().enumerate() {
        if !time.is_finite() {
            continue;
        }
        let col = (idx as u32) % cols;
        let row = (idx as u32) / cols;
        if manifest.rows > 0 && row >= manifest.rows {
            break;
        }
        let x = col.saturating_mul(cw);
        let y = row.saturating_mul(ch);
        if x.saturating_add(cw) > atlas_w || y.saturating_add(ch) > atlas_h {
            continue;
        }
        let cell = imageops::crop_imm(&atlas, x, y, cw, ch).to_image();
        tiles.push(StripTile {
            time,
            image: rgba_image_to_render_image(cell),
        });
    }

    tiles.sort_by(|a, b| a.time.total_cmp(&b.time));
    tiles
}

fn resolve_thumbs_stem(dolly_dir: &Path, stem: &str) -> Option<String> {
    if !stem.is_empty() && dolly_dir.join(format!("{stem}.thumbs.json")).is_file() && dolly_dir.join(format!("{stem}.thumbs.jpg")).is_file() {
        return Some(stem.to_owned());
    }
    if stem != "project" && dolly_dir.join("project.thumbs.json").is_file() && dolly_dir.join("project.thumbs.jpg").is_file() {
        return Some("project".to_owned());
    }
    None
}

/// Shared store backing all `"dolly.miniWave"` Sound-tab waveform components.
#[derive(Debug, Default)]
pub struct MiniWaveStore {
    pub waves: HashMap<String, Vec<f32>>,
    pub redraw_handles: Vec<ComponentContext>,
}

impl MiniWaveStore {
    pub fn register_redraw(&mut self, cx: ComponentContext) {
        self.redraw_handles.push(cx);
    }

    pub fn set_waves(shared: &Arc<Mutex<Self>>, waves: HashMap<String, Vec<f32>>) {
        let handles = {
            let mut guard = shared.lock();
            guard.waves = waves;
            guard.redraw_handles.clone()
        };
        for cx in handles {
            cx.redraw();
        }
    }

    pub fn clear(shared: &Arc<Mutex<Self>>) {
        Self::set_waves(shared, HashMap::new());
    }
}

/// Loudness curve matching `TimelineModel.swift`'s `WaveformPath.level`:
/// `-48 dB` and below -> `0.0`, `0 dB` -> `1.0`.
pub fn waveform_level(peak: f32) -> f32 {
    let clamped = if peak.is_finite() { peak.abs().max(1e-6) as f64 } else { 1e-6 };
    (((20.0 * clamped.log10()) + 48.0) / 48.0).clamp(0.0, 1.0) as f32
}

/// Parses `#rgb`, `#rrggbb`, or `#rrggbbaa` into an `Hsla` color.
pub fn parse_hex_color(raw: &str) -> Hsla {
    let hex = raw.trim().trim_start_matches('#');
    let parsed = match hex.len() {
        3 => {
            let r = u8::from_str_radix(&hex[0..1], 16).ok().map(|v| v * 17);
            let g = u8::from_str_radix(&hex[1..2], 16).ok().map(|v| v * 17);
            let b = u8::from_str_radix(&hex[2..3], 16).ok().map(|v| v * 17);
            r.zip(g)
                .zip(b)
                .map(|((r, g), b)| ((r as u32) << 24) | ((g as u32) << 16) | ((b as u32) << 8) | 0xff)
        }
        6 => u32::from_str_radix(hex, 16).ok().map(|rgb_val| (rgb_val << 8) | 0xff),
        8 => u32::from_str_radix(hex, 16).ok(),
        _ => None,
    };
    Hsla::from(rgba(parsed.unwrap_or(0xf0f0f0ff)))
}

/// Native GPUI mini-waveform component (`"dolly.miniWave"`) for Studio's Sound inspector tab.
/// Props: `layer: String` (`"voice" | "music" | "effects" | "master"`), `color: String` (`"#rrggbb"`).
pub struct DollyMiniWave {
    store: Arc<Mutex<MiniWaveStore>>,
    layer: String,
    color: Hsla,
}

impl DollyMiniWave {
    pub fn new(cx: ComponentContext, store: Arc<Mutex<MiniWaveStore>>) -> Self {
        {
            let mut guard = store.lock();
            guard.register_redraw(cx);
        }
        Self {
            store,
            layer: "master".to_owned(),
            color: Hsla::from(rgb(0xf0f0f0)),
        }
    }
}

impl NativeComponent for DollyMiniWave {
    fn render(&mut self, _window: &mut Window, _cx: &mut gpui::App) -> Option<AnyElement> {
        let peaks = {
            let guard = self.store.lock();
            guard.waves.get(&self.layer).cloned().unwrap_or_default()
        };
        let fill_color = self.color.opacity(0.75);

        Some(
            canvas(
                |bounds, _window, _cx| bounds,
                move |bounds, _, window, _cx| {
                    if peaks.is_empty() {
                        return;
                    }
                    let rx = f32::from(bounds.origin.x);
                    let ry = f32::from(bounds.origin.y) + 2.0;
                    let rw = f32::from(bounds.size.width).max(1.0);
                    let rh = (f32::from(bounds.size.height) - 4.0).max(1.0);

                    let columns = ((rw / 1.5).floor() as usize).max(1);
                    let col_w = rw / (columns as f32);
                    let mut tops = Vec::with_capacity(columns);
                    let count = peaks.len();

                    for c in 0..columns {
                        let a = ((c as f64 / columns as f64) * (count as f64)) as usize;
                        let b = ((((c + 1) as f64) / columns as f64) * (count as f64)) as usize;
                        let start = a.min(count - 1);
                        let end = b.max(a + 1).min(count);
                        let max_peak = peaks[start..end].iter().copied().filter(|v| v.is_finite()).fold(0.0_f32, f32::max);
                        tops.push(waveform_level(max_peak));
                    }

                    let half = rh * 0.5;
                    let base = ry + half;
                    let mut builder = PathBuilder::fill();
                    builder.move_to(point(px(rx), px(base)));
                    for (c, &v) in tops.iter().enumerate() {
                        builder.line_to(point(px(rx + (c as f32) * col_w), px(base - v * half)));
                    }
                    builder.line_to(point(px(rx + rw), px(base)));
                    for (c, &v) in tops.iter().enumerate().rev() {
                        builder.line_to(point(px(rx + (c as f32) * col_w), px(base + v * half)));
                    }
                    builder.close();
                    if let Ok(path) = builder.build() {
                        window.paint_path(path, fill_color);
                    }
                },
            )
            .size_full()
            .into_any_element(),
        )
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, window: &mut Window, _cx: &mut gpui::App) {
        let mut changed = false;
        match name {
            "layer" => {
                let next = value.and_then(Value::as_str).unwrap_or("master").to_owned();
                if self.layer != next {
                    self.layer = next;
                    changed = true;
                }
            }
            "color" => {
                if let Some(hex) = value.and_then(Value::as_str) {
                    let next = parse_hex_color(hex);
                    if self.color != next {
                        self.color = next;
                        changed = true;
                    }
                }
            }
            _ => {}
        }
        if changed {
            window.refresh();
        }
    }
}

struct CachedAtlas {
    cell_width: u32,
    cell_height: u32,
    cells: Vec<Arc<RenderImage>>,
}

struct ScrubMediaCache {
    posters: HashMap<String, Option<Arc<RenderImage>>>,
    poster_order: VecDeque<String>,
    pending_posters: HashSet<String>,
    poster_waiters: HashMap<String, Vec<ComponentContext>>,
    atlases: HashMap<String, Arc<CachedAtlas>>,
    atlas_order: VecDeque<String>,
    pending_atlases: HashSet<String>,
    failed_atlases: HashSet<String>,
    atlas_waiters: HashMap<String, Vec<ComponentContext>>,
}

impl ScrubMediaCache {
    fn new() -> Self {
        Self {
            posters: HashMap::new(),
            poster_order: VecDeque::new(),
            pending_posters: HashSet::new(),
            poster_waiters: HashMap::new(),
            atlases: HashMap::new(),
            atlas_order: VecDeque::new(),
            pending_atlases: HashSet::new(),
            failed_atlases: HashSet::new(),
            atlas_waiters: HashMap::new(),
        }
    }

    fn touch_poster(&mut self, key: &str) -> Option<Option<Arc<RenderImage>>> {
        let hit = self.posters.get(key).cloned()?;
        if let Some(pos) = self.poster_order.iter().position(|k| k == key) {
            self.poster_order.remove(pos);
        }
        self.poster_order.push_back(key.to_owned());
        Some(hit)
    }

    fn insert_poster(&mut self, key: String, img: Option<Arc<RenderImage>>) {
        if let Some(pos) = self.poster_order.iter().position(|k| k == &key) {
            self.poster_order.remove(pos);
        }
        self.posters.insert(key.clone(), img);
        self.poster_order.push_back(key);
        while self.poster_order.len() > MAX_POSTER_CACHE_ENTRIES {
            if let Some(evicted) = self.poster_order.pop_front() {
                self.posters.remove(&evicted);
            }
        }
    }

    fn touch_atlas(&mut self, key: &str) -> Option<Arc<CachedAtlas>> {
        let hit = self.atlases.get(key).cloned()?;
        if let Some(pos) = self.atlas_order.iter().position(|k| k == key) {
            self.atlas_order.remove(pos);
        }
        self.atlas_order.push_back(key.to_owned());
        Some(hit)
    }

    fn insert_atlas(&mut self, key: String, atlas: Arc<CachedAtlas>) {
        if let Some(pos) = self.atlas_order.iter().position(|k| k == &key) {
            self.atlas_order.remove(pos);
        }
        self.atlases.insert(key.clone(), atlas);
        self.atlas_order.push_back(key);
        while self.atlas_order.len() > MAX_ATLAS_CACHE_ENTRIES {
            if let Some(evicted) = self.atlas_order.pop_front() {
                self.atlases.remove(&evicted);
            }
        }
    }
}

static SCRUB_CACHE: LazyLock<Mutex<ScrubMediaCache>> = LazyLock::new(|| Mutex::new(ScrubMediaCache::new()));

fn get_or_load_poster(path: &str, cx: &ComponentContext) -> Option<Arc<RenderImage>> {
    if path.is_empty() {
        return None;
    }
    let should_spawn = {
        let mut cache = SCRUB_CACHE.lock();
        if let Some(entry) = cache.touch_poster(path) {
            return entry;
        }
        cache.poster_waiters.entry(path.to_owned()).or_default().push(cx.clone());
        cache.pending_posters.insert(path.to_owned())
    };

    if should_spawn {
        let key = path.to_owned();
        v_core::rt::current_or_global_handle().spawn_blocking(move || {
            let decoded = load_card_poster_image(Path::new(&key)).ok();
            let waiters = {
                let mut cache = SCRUB_CACHE.lock();
                cache.pending_posters.remove(&key);
                cache.insert_poster(key.clone(), decoded);
                cache.poster_waiters.remove(&key).unwrap_or_default()
            };
            for waiter in waiters {
                waiter.redraw();
            }
        });
    }
    None
}

fn get_or_load_atlas(path: &str, columns: u32, rows: u32, count: usize, cx: &ComponentContext) -> Option<Arc<CachedAtlas>> {
    if path.is_empty() || columns == 0 || rows == 0 {
        return None;
    }
    let cache_key = format!("{path}|{columns}x{rows}|{count}");
    let should_spawn = {
        let mut cache = SCRUB_CACHE.lock();
        if let Some(hit) = cache.touch_atlas(&cache_key) {
            return Some(hit);
        }
        if cache.failed_atlases.contains(&cache_key) {
            return None;
        }
        cache.atlas_waiters.entry(cache_key.clone()).or_default().push(cx.clone());
        cache.pending_atlases.insert(cache_key.clone())
    };

    if should_spawn {
        let file_path = PathBuf::from(path);
        let key = cache_key;
        v_core::rt::current_or_global_handle().spawn_blocking(move || {
            let decoded = decode_atlas_cells(&file_path, columns, rows, count);
            let waiters = {
                let mut cache = SCRUB_CACHE.lock();
                cache.pending_atlases.remove(&key);
                if let Some(atlas) = decoded {
                    cache.insert_atlas(key.clone(), Arc::new(atlas));
                } else {
                    cache.failed_atlases.insert(key.clone());
                }
                cache.atlas_waiters.remove(&key).unwrap_or_default()
            };
            for waiter in waiters {
                waiter.redraw();
            }
        });
    }
    None
}

fn decode_atlas_cells(path: &Path, columns: u32, rows: u32, count: usize) -> Option<CachedAtlas> {
    let cols = columns.max(1);
    let rws = rows.max(1);
    let atlas = image::open(path).ok()?.to_rgba8();
    let cw = atlas.width() / cols;
    let ch = atlas.height() / rws;
    if cw == 0 || ch == 0 {
        return None;
    }
    let max_cells = (cols as usize).saturating_mul(rws as usize);
    let target = if count > 0 { count.min(max_cells) } else { max_cells };
    let mut cells = Vec::with_capacity(target);
    for idx in 0..target {
        let col = (idx as u32) % cols;
        let row = (idx as u32) / cols;
        let x = col * cw;
        let y = row * ch;
        let cropped = imageops::crop_imm(&atlas, x, y, cw, ch).to_image();
        cells.push(rgba_image_to_render_image(cropped));
    }
    if cells.is_empty() {
        return None;
    }
    Some(CachedAtlas {
        cell_width: cw,
        cell_height: ch,
        cells,
    })
}

/// Maps a normalized `[0, 1]` hover fraction to an atlas cell index, matching `LibraryRules.atlasIndex`.
pub fn atlas_index(fraction: f32, count: usize) -> usize {
    if count == 0 {
        return 0;
    }
    let x = fraction.clamp(0.0, 1.0);
    ((x * (count as f32)) as usize).min(count - 1)
}

/// Centers `(content_w, content_h)` inside `container` preserving aspect ratio (`LibraryRules.aspectFitRect`).
pub fn aspect_fit_rect(content_w: f32, content_h: f32, container: Bounds<Pixels>) -> Bounds<Pixels> {
    let cw = f32::from(container.size.width);
    let ch = f32::from(container.size.height);
    if content_w <= 0.0 || content_h <= 0.0 || cw <= 0.0 || ch <= 0.0 {
        return container;
    }
    let scale = (cw / content_w).min(ch / content_h);
    let w = content_w * scale;
    let h = content_h * scale;
    let x = f32::from(container.origin.x) + (cw - w) * 0.5;
    let y = f32::from(container.origin.y) + (ch - h) * 0.5;
    Bounds::new(point(px(x), px(y)), size(px(w), px(h)))
}

/// Formats seconds as `m:ss` to the nearest second, matching `Theme.minutes` in `StudioStyle.swift`.
pub fn format_minutes(seconds: f64) -> String {
    let whole = if seconds.is_finite() { seconds.round().max(0.0) as u64 } else { 0 };
    format!("{}:{:02}", whole / 60, whole % 60)
}

fn json_u32(val: Option<&Value>, default: u32) -> u32 {
    let Some(v) = val else {
        return default;
    };
    if let Some(n) = v.as_u64() {
        return u32::try_from(n).unwrap_or(default);
    }
    if let Some(f) = v.as_f64()
        && f.is_finite()
        && f >= 0.0
    {
        return f.round() as u32;
    }
    default
}

fn shape_badge_text(window: &mut Window, text: &str, font_size: f32, weight: FontWeight, color: Hsla) -> (gpui::ShapedLine, f32) {
    let font = Font { weight, ..Font::default() };
    let run = TextRun {
        len: text.len(),
        font,
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let line = window
        .text_system()
        .shape_line(SharedString::from(text.to_owned()), px(font_size), &[run], None);
    let width = f32::from(line.width);
    (line, width)
}

static NEXT_SCRUB_CARD_ID: AtomicUsize = AtomicUsize::new(1);

/// Native GPUI Library scrub card (`"dolly.scrubCard"`), faithfully matching `LibraryView.swift`
/// and `ScrubView.swift` (lazy poster/atlas decoding, 1.5% hover scrub threshold, crisp cell swap,
/// `"Open"` badge, duration/timestamp pills, progress bar, and `"pick"` event emission).
pub struct DollyScrubCard {
    instance_id: usize,
    cx: ComponentContext,
    poster_path: String,
    atlas_path: String,
    columns: u32,
    rows: u32,
    count: usize,
    times: Rc<RefCell<Vec<f64>>>,
    duration: f64,
    current: bool,
    dark: bool,
    last_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    inside: Rc<Cell<bool>>,
    moved: Rc<Cell<bool>>,
    pressed: Rc<Cell<bool>>,
    enter_fraction: Rc<Cell<Option<f32>>>,
    fraction: Rc<Cell<f32>>,
}

impl DollyScrubCard {
    pub fn new(cx: ComponentContext) -> Self {
        Self {
            instance_id: NEXT_SCRUB_CARD_ID.fetch_add(1, Ordering::Relaxed),
            cx,
            poster_path: String::new(),
            atlas_path: String::new(),
            columns: 1,
            rows: 1,
            count: 0,
            times: Rc::new(RefCell::new(Vec::new())),
            duration: 0.0,
            current: false,
            dark: false,
            last_bounds: Rc::new(Cell::new(None)),
            inside: Rc::new(Cell::new(false)),
            moved: Rc::new(Cell::new(false)),
            pressed: Rc::new(Cell::new(false)),
            enter_fraction: Rc::new(Cell::new(None)),
            fraction: Rc::new(Cell::new(0.0)),
        }
    }
}

impl NativeComponent for DollyScrubCard {
    fn render(&mut self, _window: &mut Window, _cx: &mut gpui::App) -> Option<AnyElement> {
        let poster = get_or_load_poster(&self.poster_path, &self.cx);
        let inside = self.inside.get();
        let moved = self.moved.get();
        let fraction = self.fraction.get();
        let times_vec = self.times.borrow().clone();
        let effective_count = if self.count > 0 { self.count } else { times_vec.len() };
        let atlas = if inside && !self.atlas_path.is_empty() {
            get_or_load_atlas(&self.atlas_path, self.columns.max(1), self.rows.max(1), effective_count, &self.cx)
        } else {
            None
        };
        let scrubbing = inside && moved && atlas.is_some();
        let current = self.current;
        let duration = self.duration;
        let dark = self.dark;
        let card_hex = if dark { THEME_CARD_DARK } else { THEME_CARD_LIGHT };
        let card_end_hex = if dark { THEME_CARD_DARK_END } else { THEME_CARD_LIGHT_END };
        let accent_hex = if dark { THEME_ACCENT_DARK } else { THEME_ACCENT_LIGHT };

        let bounds_prepaint = self.last_bounds.clone();
        let bounds_move = self.last_bounds.clone();
        let bounds_up = self.last_bounds.clone();

        let inside_hover = self.inside.clone();
        let moved_hover = self.moved.clone();
        let pressed_hover = self.pressed.clone();
        let enter_hover = self.enter_fraction.clone();

        let inside_move = self.inside.clone();
        let moved_move = self.moved.clone();
        let enter_move = self.enter_fraction.clone();
        let frac_move = self.fraction.clone();

        let pressed_down = self.pressed.clone();
        let pressed_up = self.pressed.clone();
        let pressed_up_out = self.pressed.clone();
        let moved_up = self.moved.clone();
        let frac_up = self.fraction.clone();
        let times_up = self.times.clone();
        let duration_up = self.duration;
        let cx_up = self.cx.clone();

        Some(
            div()
                .id(("dolly-scrub-card", self.instance_id))
                .size_full()
                .cursor_pointer()
                .rounded(px(10.0))
                .overflow_hidden()
                .on_hover(move |hovered: &bool, window, _cx| {
                    inside_hover.set(*hovered);
                    moved_hover.set(false);
                    enter_hover.set(None);
                    if !*hovered {
                        pressed_hover.set(false);
                    }
                    window.refresh();
                })
                .on_mouse_move(move |ev: &MouseMoveEvent, window, _cx| {
                    let Some(bounds) = bounds_move.get() else {
                        return;
                    };
                    let bx = f32::from(bounds.origin.x);
                    let by = f32::from(bounds.origin.y);
                    let bw = f32::from(bounds.size.width).max(1.0);
                    let bh = f32::from(bounds.size.height).max(1.0);
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    if mx < bx || mx > bx + bw || my < by || my > by + bh {
                        return;
                    }
                    if !inside_move.get() {
                        inside_move.set(true);
                    }
                    let next_frac = ((mx - bx) / bw).clamp(0.0, 1.0);
                    match enter_move.get() {
                        None => enter_move.set(Some(next_frac)),
                        Some(start) if (next_frac - start).abs() > SCRUB_MOVE_THRESHOLD => {
                            moved_move.set(true);
                        }
                        Some(_) => {}
                    }
                    frac_move.set(next_frac);
                    window.refresh();
                })
                .on_mouse_down(MouseButton::Left, move |_ev: &MouseDownEvent, _window, _cx| {
                    pressed_down.set(true);
                })
                .on_mouse_up(MouseButton::Left, move |ev: &MouseUpEvent, _window, _cx| {
                    if !pressed_up.replace(false) {
                        return;
                    }
                    let Some(bounds) = bounds_up.get() else {
                        return;
                    };
                    let bx = f32::from(bounds.origin.x);
                    let by = f32::from(bounds.origin.y);
                    let bw = f32::from(bounds.size.width);
                    let bh = f32::from(bounds.size.height);
                    let mx = f32::from(ev.position.x);
                    let my = f32::from(ev.position.y);
                    if mx < bx || mx > bx + bw || my < by || my > by + bh {
                        return;
                    }
                    let frac = frac_up.get();
                    let times_ref = times_up.borrow();
                    let time = if !times_ref.is_empty() {
                        let idx = atlas_index(frac, times_ref.len());
                        times_ref.get(idx).copied().unwrap_or(0.0)
                    } else if duration_up > 0.0 {
                        (frac as f64) * duration_up
                    } else {
                        0.0
                    };
                    cx_up.emit(
                        "pick",
                        json!({
                            "moved": moved_up.get(),
                            "time": time,
                        }),
                    );
                })
                .on_mouse_up_out(MouseButton::Left, move |_: &MouseUpEvent, _window, _cx| {
                    pressed_up_out.set(false);
                })
                .child(
                    canvas(
                        move |bounds, _window, _cx| {
                            bounds_prepaint.set(Some(bounds));
                            bounds
                        },
                        move |bounds, _, window, cx| {
                            let bx = f32::from(bounds.origin.x);
                            let by = f32::from(bounds.origin.y);
                            let bw = f32::from(bounds.size.width).max(1.0);
                            let bh = f32::from(bounds.size.height).max(1.0);
                            let radius = Corners::all(px(10.0));

                            let active_image: Option<(Arc<RenderImage>, f32, f32)> = if scrubbing && let Some(ref atl) = atlas {
                                let cell_count = atl.cells.len();
                                let idx = atlas_index(fraction, cell_count);
                                atl.cells.get(idx).cloned().map(|img| (img, atl.cell_width as f32, atl.cell_height as f32))
                            } else {
                                poster.as_ref().map(|img| {
                                    let sz = img.size(0);
                                    (img.clone(), sz.width.0 as f32, sz.height.0 as f32)
                                })
                            };

                            let bg_color = if active_image.is_some() {
                                if dark { rgb(0x0c0b0a) } else { rgb(0xeae6df) }
                            } else {
                                rgb(card_hex)
                            };

                            window.with_content_mask(Some(ContentMask { bounds }), |window| {
                                window.paint_quad(fill(bounds, bg_color).corner_radii(radius));

                                if let Some((img, iw, ih)) = &active_image {
                                    let fit = aspect_fit_rect(*iw, *ih, bounds);
                                    let _ = window.paint_image(fit, fit, Corners::default(), img.clone(), 0, false);
                                } else {
                                    window.paint_quad(
                                        fill(
                                            bounds,
                                            linear_gradient(135.0, linear_color_stop(rgb(card_hex), 0.0), linear_color_stop(rgb(card_end_hex), 1.0)),
                                        )
                                        .corner_radii(radius),
                                    );
                                }

                                // Top-left "Open" capsule badge when this project is currently open.
                                if current {
                                    let (label_line, label_w) = shape_badge_text(window, "Open", 10.0, FontWeight::SEMIBOLD, Hsla::from(rgba(0xfffffff2)));
                                    let pill_w = 6.0 + 5.0 + 4.0 + label_w + 6.0;
                                    let pill_h = 18.0;
                                    let px0 = bx + 7.0;
                                    let py0 = by + 7.0;
                                    let pill_bounds = Bounds::new(point(px(px0), px(py0)), size(px(pill_w), px(pill_h)));
                                    window.paint_quad(quad(
                                        pill_bounds,
                                        Corners::all(px(pill_h * 0.5)),
                                        rgba(0x14110ecc),
                                        Edges::all(px(0.75)),
                                        Hsla::from(rgb(accent_hex)).opacity(0.65),
                                        BorderStyle::Solid,
                                    ));
                                    let dot_bounds = Bounds::new(point(px(px0 + 6.0), px(py0 + (pill_h - 5.0) * 0.5)), size(px(5.0), px(5.0)));
                                    window.paint_quad(fill(dot_bounds, rgb(accent_hex)).corner_radii(Corners::all(px(2.5))));
                                    let _ = label_line.paint(point(px(px0 + 15.0), px(py0 + 3.0)), px(12.0), TextAlign::Left, None, window, cx);
                                }

                                if scrubbing {
                                    // Bottom gradient under scrubbed timestamp & progress bar.
                                    let grad_h = 36.0_f32.min(bh);
                                    let grad_bounds = Bounds::new(point(px(bx), px(by + bh - grad_h)), size(px(bw), px(grad_h)));
                                    window.paint_quad(fill(
                                        grad_bounds,
                                        linear_gradient(180.0, linear_color_stop(rgba(0x00000000), 0.0), linear_color_stop(rgba(0x0000008c), 1.0)),
                                    ));

                                    // Bottom-left m:ss scrubbed timestamp pill.
                                    let scrub_time = if !times_vec.is_empty() {
                                        let idx = atlas_index(fraction, times_vec.len());
                                        times_vec.get(idx).copied().unwrap_or(0.0)
                                    } else {
                                        (fraction as f64) * duration.max(0.0)
                                    };
                                    let ts_text = format_minutes(scrub_time);
                                    let (ts_line, ts_w) = shape_badge_text(window, &ts_text, 10.5, FontWeight::MEDIUM, Hsla::from(rgba(0xfffffff2)));
                                    let pill_w = ts_w + 12.0;
                                    let pill_h = 17.0;
                                    let pill_x = bx + 7.0;
                                    let pill_y = by + bh - 7.0 - pill_h;
                                    window.paint_quad(
                                        fill(Bounds::new(point(px(pill_x), px(pill_y)), size(px(pill_w), px(pill_h))), rgba(0x14110eb8))
                                            .corner_radii(Corners::all(px(4.0))),
                                    );
                                    let _ = ts_line.paint(point(px(pill_x + 6.0), px(pill_y + 2.0)), px(13.0), TextAlign::Left, None, window, cx);

                                    // 2px bottom scrub progress bar.
                                    let bar_y = by + bh - 2.0;
                                    window.paint_quad(fill(Bounds::new(point(px(bx), px(bar_y)), size(px(bw), px(2.0))), rgba(0xffffff38)));
                                    let fill_w = (bw * fraction.max(0.004)).min(bw);
                                    window.paint_quad(fill(Bounds::new(point(px(bx), px(bar_y)), size(px(fill_w), px(2.0))), rgb(accent_hex)));
                                } else if duration > 0.0 {
                                    // Bottom-right m:ss duration pill when not scrubbing.
                                    let dur_text = format_minutes(duration);
                                    let (dur_line, dur_w) = shape_badge_text(window, &dur_text, 10.5, FontWeight::MEDIUM, Hsla::from(rgba(0xffffffeb)));
                                    let pill_w = dur_w + 12.0;
                                    let pill_h = 17.0;
                                    let pill_x = bx + bw - 7.0 - pill_w;
                                    let pill_y = by + bh - 7.0 - pill_h;
                                    window.paint_quad(
                                        fill(Bounds::new(point(px(pill_x), px(pill_y)), size(px(pill_w), px(pill_h))), rgba(0x14110eb8))
                                            .corner_radii(Corners::all(px(4.0))),
                                    );
                                    let _ = dur_line.paint(point(px(pill_x + 6.0), px(pill_y + 2.0)), px(13.0), TextAlign::Left, None, window, cx);
                                }

                                let (border_color, border_w) = if current {
                                    (Hsla::from(rgb(accent_hex)), 1.5_f32)
                                } else if inside {
                                    if dark {
                                        (Hsla::from(rgba(0xffffff3d)), 1.0_f32)
                                    } else {
                                        (Hsla::from(rgb(0x1c1917)).opacity(0.24), 1.0_f32)
                                    }
                                } else if dark {
                                    (Hsla::from(rgba(0xffffff13)), 1.0_f32)
                                } else {
                                    (Hsla::from(rgb(0x1c1917)).opacity(0.10), 1.0_f32)
                                };
                                window.paint_quad(quad(
                                    bounds,
                                    radius,
                                    rgba(0x00000000),
                                    Edges::all(px(border_w)),
                                    border_color,
                                    BorderStyle::Solid,
                                ));
                            });
                        },
                    )
                    .size_full(),
                )
                .into_any_element(),
        )
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, window: &mut Window, _cx: &mut gpui::App) {
        let mut changed = false;
        match name {
            "posterPath" => {
                let next = value.and_then(Value::as_str).unwrap_or("").to_owned();
                if self.poster_path != next {
                    self.poster_path = next;
                    changed = true;
                }
            }
            "atlasPath" => {
                let next = value.and_then(Value::as_str).unwrap_or("").to_owned();
                if self.atlas_path != next {
                    self.atlas_path = next;
                    changed = true;
                }
            }
            "columns" => {
                let next = json_u32(value, 1).max(1);
                if self.columns != next {
                    self.columns = next;
                    changed = true;
                }
            }
            "rows" => {
                let next = json_u32(value, 1).max(1);
                if self.rows != next {
                    self.rows = next;
                    changed = true;
                }
            }
            "count" => {
                let next = json_u32(value, 0) as usize;
                if self.count != next {
                    self.count = next;
                    changed = true;
                }
            }
            "times" => {
                let parsed: Vec<f64> = value
                    .and_then(Value::as_array)
                    .map(|arr| arr.iter().filter_map(Value::as_f64).filter(|v| v.is_finite()).collect())
                    .unwrap_or_default();
                let mut cur = self.times.borrow_mut();
                if *cur != parsed {
                    *cur = parsed;
                    changed = true;
                }
            }
            "duration" => {
                let next = value.and_then(Value::as_f64).filter(|v| v.is_finite() && *v >= 0.0).unwrap_or(0.0);
                if (self.duration - next).abs() > f64::EPSILON {
                    self.duration = next;
                    changed = true;
                }
            }
            "current" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.current != next {
                    self.current = next;
                    changed = true;
                }
            }
            "dark" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.dark != next {
                    self.dark = next;
                    changed = true;
                }
            }
            _ => {}
        }
        if changed {
            window.refresh();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use image::Rgba;

    #[test]
    fn rgba_to_render_image_swaps_red_and_blue_to_bgra() {
        let mut img = RgbaImage::new(2, 1);
        img.put_pixel(0, 0, Rgba([10, 20, 30, 255]));
        img.put_pixel(1, 0, Rgba([200, 100, 50, 128]));

        let render = rgba_image_to_render_image(img);
        assert_eq!(render.as_bytes(0), Some(&[30, 20, 10, 255, 50, 100, 200, 128][..]));
    }

    #[test]
    fn waveform_level_matches_swift_db_curve() {
        assert!((waveform_level(1.0) - 1.0).abs() < 1e-5);
        assert!((waveform_level(0.0) - 0.0).abs() < 1e-5);
        // -24 dB (~0.0630957) -> 0.5
        assert!((waveform_level(0.063_095_73) - 0.5).abs() < 1e-3);
    }

    #[test]
    fn atlas_index_and_format_minutes_match_native_rules() {
        assert_eq!(atlas_index(-0.5, 48), 0);
        assert_eq!(atlas_index(0.0, 48), 0);
        assert_eq!(atlas_index(0.5, 48), 24);
        assert_eq!(atlas_index(1.0, 48), 47);
        assert_eq!(atlas_index(0.5, 0), 0);

        assert_eq!(format_minutes(0.0), "0:00");
        assert_eq!(format_minutes(63.0), "1:03");
        assert_eq!(format_minutes(59.6), "1:00");
    }

    #[test]
    fn loads_strip_tiles_from_real_atlas_if_present() {
        let manifest_dir = PathBuf::from(env!("CARGO_MANIFEST_DIR"));
        let Some(repo_root) = manifest_dir
            .ancestors()
            .find(|dir| dir.join("src/projects/P008-raven-promo-v3/.dolly/project.thumbs.json").is_file())
        else {
            return;
        };
        let proj_dir = repo_root.join("src/projects/P008-raven-promo-v3");
        let tiles = load_strip_tiles(&proj_dir, "project");
        assert!(!tiles.is_empty());
        assert!(tiles.windows(2).all(|w| w[0].time <= w[1].time));

        let poster = load_poster_image(&proj_dir.join(".dolly/project.poster.jpg")).expect("P008 poster.jpg should decode");
        let dims = poster.size(0);
        assert!(dims.width.0 > 0 && dims.height.0 > 0);
    }
}
