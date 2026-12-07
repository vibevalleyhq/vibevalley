//! Pixelcore stateful frame renderer & integer-crisp nearest-neighbor BGRA8 upscaler.

use std::time::Instant;

use crate::DioramaError;
use crate::world::{DioramaWorld, TimeOfDay};

use super::gbuf::{ART_H, ART_W, GBuffer};
use super::light::{LightScratch, PointLight};
use super::mood::MoodConfig;
use super::palette::PaletteLut;
use super::scene;

/// Per-frame timing & cache telemetry returned by [`PixelRenderer::render_bgra`].
#[derive(Debug, Clone, Copy, Default)]
pub struct FrameStats {
    pub render_ms: f32,
    pub static_cached: bool,
    pub skipped_redundant: bool,
    pub width: u32,
    pub height: u32,
}

/// Pure-Rust Pixelcore renderer producing crisp nearest-neighbor BGRA8 frames directly for GPUI.
pub struct PixelRenderer {
    cached_static_key: Option<(TimeOfDay, u64)>,
    static_gbuf: GBuffer,
    frame_gbuf: GBuffer,
    cached_lut: [Option<PaletteLut>; 4],
    mood_configs: [MoodConfig; 4],
    light_scratch: LightScratch,
    lights: Vec<PointLight>,
    art_rgb: Vec<u8>,
    last_frame_key: Option<(u64, u32, u32)>,
    skipped_redundant_frames: u64,
}

impl Default for PixelRenderer {
    fn default() -> Self {
        Self::new()
    }
}

impl PixelRenderer {
    pub fn new() -> Self {
        Self {
            cached_static_key: None,
            static_gbuf: GBuffer::new(ART_W, ART_H),
            frame_gbuf: GBuffer::new(ART_W, ART_H),
            cached_lut: [None, None, None, None],
            mood_configs: [
                MoodConfig::for_time(TimeOfDay::Dawn),
                MoodConfig::for_time(TimeOfDay::Noon),
                MoodConfig::for_time(TimeOfDay::Dusk),
                MoodConfig::for_time(TimeOfDay::Night),
            ],
            light_scratch: LightScratch::default(),
            lights: Vec::with_capacity(24),
            art_rgb: vec![0; ART_W * ART_H * 3],
            last_frame_key: None,
            skipped_redundant_frames: 0,
        }
    }

    pub fn skipped_redundant_frames(&self) -> u64 {
        self.skipped_redundant_frames
    }

    /// Estimated RAM bytes held by cached pixel buffers and LUTs.
    pub fn estimated_target_bytes(&self) -> usize {
        let gbuf_bytes = ART_W * ART_H * (4 + 4 + 4 + 4 + 1 + 1 + 1 + 1) * 2;
        let lut_bytes = self.cached_lut.iter().filter(|l| l.is_some()).count() * (32 * 32 * 32 * 3);
        gbuf_bytes + lut_bytes + self.art_rgb.len()
    }

    /// Drops transient caches when the diorama pane is hidden/hibernated.
    pub fn release_transient_targets(&mut self) -> usize {
        let freed = self.estimated_target_bytes();
        self.cached_static_key = None;
        self.last_frame_key = None;
        freed
    }

    fn ensure_lut(&mut self, tod: TimeOfDay) -> usize {
        let idx = tod.index();
        if self.cached_lut[idx].is_none() {
            self.cached_lut[idx] = Some(self.mood_configs[idx].build_palette_lut(tod));
        }
        idx
    }

    /// Renders `world` at `480×270` internal pixel resolution, then upscales with crisp nearest-neighbor
    /// sampling (honoring camera pan/zoom) into `out_bgra` (`width * height * 4`).
    pub fn render_bgra(&mut self, world: &DioramaWorld, width: u32, height: u32, out_bgra: &mut Vec<u8>) -> Result<FrameStats, DioramaError> {
        if width == 0 || height == 0 {
            return Err(DioramaError::InvalidViewport { width, height });
        }
        let t0 = Instant::now();
        let fp = world.frame_fingerprint();
        let needed_bytes = (width as usize) * (height as usize) * 4;
        if self.last_frame_key == Some((fp, width, height)) && out_bgra.len() == needed_bytes {
            self.skipped_redundant_frames = self.skipped_redundant_frames.saturating_add(1);
            return Ok(FrameStats {
                render_ms: 0.0,
                static_cached: true,
                skipped_redundant: true,
                width,
                height,
            });
        }

        let static_key = (world.time_of_day, world.static_layout_fingerprint());
        let mood_idx = self.ensure_lut(world.time_of_day);
        let static_cached = if self.cached_static_key == Some(static_key) {
            true
        } else {
            scene::bake_static_courtyard(&mut self.static_gbuf, world, &self.mood_configs[mood_idx]);
            self.cached_static_key = Some(static_key);
            false
        };

        self.frame_gbuf.copy_from(&self.static_gbuf);
        scene::paint_dynamic_layer(&mut self.frame_gbuf, world, &self.mood_configs[mood_idx], &mut self.lights);

        if let Some(lut) = &self.cached_lut[mood_idx] {
            self.light_scratch
                .shade_frame(&self.frame_gbuf, &self.mood_configs[mood_idx], lut, &self.lights, &mut self.art_rgb);
        }

        upscale_nearest_bgra(
            &self.art_rgb,
            ART_W,
            ART_H,
            width as usize,
            height as usize,
            world.cam_pan_x,
            world.cam_pan_y,
            world.cam_zoom,
            out_bgra,
        );
        self.last_frame_key = Some((fp, width, height));

        Ok(FrameStats {
            render_ms: t0.elapsed().as_secs_f32() * 1_000.0,
            static_cached,
            skipped_redundant: false,
            width,
            height,
        })
    }

    /// Returns a copy of the raw `480×270` RGB8 art frame (for deterministic visual inspection & tests).
    pub fn render_art_rgb(&mut self, world: &DioramaWorld) -> Vec<u8> {
        let static_key = (world.time_of_day, world.static_layout_fingerprint());
        let mood_idx = self.ensure_lut(world.time_of_day);
        if self.cached_static_key != Some(static_key) {
            scene::bake_static_courtyard(&mut self.static_gbuf, world, &self.mood_configs[mood_idx]);
            self.cached_static_key = Some(static_key);
        }
        self.frame_gbuf.copy_from(&self.static_gbuf);
        scene::paint_dynamic_layer(&mut self.frame_gbuf, world, &self.mood_configs[mood_idx], &mut self.lights);
        if let Some(lut) = &self.cached_lut[mood_idx] {
            self.light_scratch
                .shade_frame(&self.frame_gbuf, &self.mood_configs[mood_idx], lut, &self.lights, &mut self.art_rgb);
        }
        self.art_rgb.clone()
    }
}

/// Renders a crisp procedural pixel-art splash backdrop in BGRA8 (zero external `.webp` files).
pub fn render_opening_bgra(tod: TimeOfDay, width: u32, height: u32) -> Result<Vec<u8>, DioramaError> {
    let mut world = DioramaWorld::new_demo();
    world.set_time_of_day(tod, true);
    world.sim_time = 2.4;
    let mut renderer = PixelRenderer::new();
    let mut out = Vec::new();
    renderer.render_bgra(&world, width, height, &mut out)?;
    Ok(out)
}

/// Maps normalized viewport coordinates `(nx, ny)` in `[0.0, 1.0]` to art-pixel `(ax, ay)` in `480×270`,
/// matching [`upscale_nearest_bgra`] aspect-cover & pan/zoom transform exactly.
pub fn viewport_norm_to_art(nx: f32, ny: f32, view_w: f32, view_h: f32, pan_x: f32, pan_y: f32, zoom: f32) -> (f32, f32) {
    let vw = view_w.max(1.0);
    let vh = view_h.max(1.0);
    let art_w = ART_W as f32;
    let art_h = ART_H as f32;
    let cover_scale = (vw / art_w).max(vh / art_h) * zoom.clamp(0.75, 2.5);
    let px = nx * vw;
    let py = ny * vh;
    let ax = (px - vw * 0.5) / cover_scale + art_w * 0.5 - pan_x;
    let ay = (py - vh * 0.5) / cover_scale + art_h * 0.5 - pan_y;
    (ax, ay)
}

/// Inverse of [`viewport_norm_to_art`]: projects art-pixel `(ax, ay)` into normalized viewport `[0.0, 1.0]`.
pub fn art_to_viewport_norm(ax: f32, ay: f32, view_w: f32, view_h: f32, pan_x: f32, pan_y: f32, zoom: f32) -> (f32, f32) {
    let vw = view_w.max(1.0);
    let vh = view_h.max(1.0);
    let art_w = ART_W as f32;
    let art_h = ART_H as f32;
    let cover_scale = (vw / art_w).max(vh / art_h) * zoom.clamp(0.75, 2.5);
    let px = (ax + pan_x - art_w * 0.5) * cover_scale + vw * 0.5;
    let py = (ay + pan_y - art_h * 0.5) * cover_scale + vh * 0.5;
    (px / vw, py / vh)
}

#[allow(clippy::too_many_arguments)]
fn upscale_nearest_bgra(art_rgb: &[u8], art_w: usize, art_h: usize, dst_w: usize, dst_h: usize, pan_x: f32, pan_y: f32, zoom: f32, out_bgra: &mut Vec<u8>) {
    out_bgra.resize(dst_w * dst_h * 4, 255);
    let vw = dst_w as f32;
    let vh = dst_h as f32;
    let aw = art_w as f32;
    let ah = art_h as f32;
    let cover_scale = (vw / aw).max(vh / ah) * zoom.clamp(0.75, 2.5);
    let inv_scale = 1.0 / cover_scale;
    let cx = aw * 0.5 - pan_x;
    let cy = ah * 0.5 - pan_y;

    let mut x_map = Vec::with_capacity(dst_w);
    for dx in 0..dst_w {
        let sx = (((dx as f32 + 0.5 - vw * 0.5) * inv_scale + cx).floor() as isize).clamp(0, art_w as isize - 1) as usize;
        x_map.push(sx * 3);
    }

    for dy in 0..dst_h {
        let sy = (((dy as f32 + 0.5 - vh * 0.5) * inv_scale + cy).floor() as isize).clamp(0, art_h as isize - 1) as usize;
        let src_row = sy * art_w * 3;
        let dst_row = dy * dst_w * 4;
        for (dx, &sx_off) in x_map.iter().enumerate() {
            let si = src_row + sx_off;
            let di = dst_row + dx * 4;
            out_bgra[di] = art_rgb[si + 2];
            out_bgra[di + 1] = art_rgb[si + 1];
            out_bgra[di + 2] = art_rgb[si];
            out_bgra[di + 3] = 255;
        }
    }
}
