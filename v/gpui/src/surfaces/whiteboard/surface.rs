//! Synchronous Metal compute (`vibevalley-raster`) + GPUI `DynamicTexture` + CoreText
//! text surface for the native GPUI [`super::WhiteboardView`].
//!
//! Shapes are rasterized synchronously on Apple Silicon Metal (<1 ms) into a persistent
//! `gpui::DynamicTexture` and painted together with `TextSplit::runs` inside the same GPUI
//! `paint` pass, eliminating the async worker lag between vector geometry and native text.

use std::sync::Arc;

use gpui::{
    Bounds, ContentMask, Corners, DecorationRun, DevicePixels, Font, FontStyle, FontWeight, Hsla, Pixels, RenderImage, TextAlign, TextRun as GpuiTextRun,
    Window, point, px, size,
};
use nsh_core::canvas::Drawing;
use v_gfx::raster::metal::MetalRasterizer;
use v_gfx::raster::strip_scene::StripScene;
use v_whiteboard::engine::{DrawingReplayBuffers, ScreenRect, TextRun, TextRunMetrics, TextSplit, replay_drawing_into_scene, visible_pieces};

/// A decoded bitmap image positioned in whiteboard stage coordinates (points).
#[derive(Clone)]
pub struct PlacedImage {
    pub bounds: ScreenRect,
    pub image: Arc<RenderImage>,
}

/// Reusable Metal rasterizer + GPUI `DynamicTexture` backing one whiteboard canvas or minimap.
pub struct WhiteboardMetalSurface {
    raster: Option<MetalRasterizer>,
    raster_failed: bool,
    replay_bufs: DrawingReplayBuffers,
    scene: StripScene,
    bgra: Vec<u8>,
    texture: Option<gpui::DynamicTexture>,
    dims: (u32, u32),
    uploaded_gen: u64,
}

impl Default for WhiteboardMetalSurface {
    fn default() -> Self {
        Self::new()
    }
}

impl Drop for WhiteboardMetalSurface {
    fn drop(&mut self) {
        if let Some(texture) = self.texture {
            texture.remove();
        }
    }
}

impl WhiteboardMetalSurface {
    pub fn new() -> Self {
        Self {
            raster: None,
            raster_failed: false,
            replay_bufs: DrawingReplayBuffers::new(),
            scene: StripScene::new(),
            bgra: Vec::new(),
            texture: None,
            dims: (0, 0),
            uploaded_gen: 0,
        }
    }

    /// Rasterizes `drawing` via `Raster.metal` if `(frame_gen, pw, ph)` changed and paints it
    /// into `bounds` using a persistent `gpui::DynamicTexture`.
    pub fn paint_drawing(&mut self, drawing: &Drawing, frame_gen: u64, bounds: Bounds<Pixels>, window: &mut Window) -> bool {
        let scale = window.scale_factor();
        let pw = (f32::from(bounds.size.width) * scale).round().max(1.0) as u32;
        let ph = (f32::from(bounds.size.height) * scale).round().max(1.0) as u32;

        if self.dims == (pw, ph)
            && self.uploaded_gen == frame_gen
            && frame_gen != 0
            && let Some(texture) = self.texture
        {
            return window.paint_dynamic_texture(bounds, texture).is_ok();
        }

        replay_drawing_into_scene(drawing, scale, pw, ph, &mut self.replay_bufs, &mut self.scene);
        if self.raster.is_none() && !self.raster_failed {
            match MetalRasterizer::new() {
                Ok(r) => self.raster = Some(r),
                Err(err) => {
                    tracing::error!(error = %err, "failed to initialize MetalRasterizer for whiteboard");
                    self.raster_failed = true;
                }
            }
        }
        let Some(raster) = self.raster.as_mut() else {
            return false;
        };
        if let Err(err) = raster.rasterize_bgra(&self.scene, pw, ph, &mut self.bgra) {
            tracing::error!(error = %err, "MetalRasterizer::rasterize_bgra failed");
            return false;
        }

        let sz = size(DevicePixels(pw as i32), DevicePixels(ph as i32));
        if self.dims != (pw, ph) {
            if let Some(texture) = self.texture.take() {
                window.remove_dynamic_texture(texture);
            }
            self.dims = (pw, ph);
        }

        let byte_len = (pw as usize) * (ph as usize) * 4;
        if self.bgra.len() < byte_len {
            return false;
        }
        let pixels = &self.bgra[..byte_len];
        let texture = if let Some(texture) = self.texture {
            match window.update_dynamic_texture(texture, Bounds::new(point(DevicePixels(0), DevicePixels(0)), sz), pixels, pw * 4) {
                Ok(()) => {
                    self.uploaded_gen = frame_gen;
                    texture
                }
                Err(_) => {
                    // Staging queue was saturated by unpresented draws (e.g. headless capture or
                    // occluded window bursts). Replace the texture to drop the stale staging
                    // backlog and upload the latest pixels synchronously.
                    window.remove_dynamic_texture(texture);
                    self.texture = None;
                    match window.create_dynamic_texture(sz, pixels, pw * 4) {
                        Ok(fresh) => {
                            self.texture = Some(fresh);
                            self.uploaded_gen = frame_gen;
                            fresh
                        }
                        Err(err) => {
                            tracing::error!(error = %err, pw, ph, "create_dynamic_texture fallback failed for whiteboard");
                            return false;
                        }
                    }
                }
            }
        } else {
            match window.create_dynamic_texture(sz, pixels, pw * 4) {
                Ok(texture) => {
                    self.texture = Some(texture);
                    self.uploaded_gen = frame_gen;
                    texture
                }
                Err(err) => {
                    tracing::error!(error = %err, pw, ph, "create_dynamic_texture failed for whiteboard");
                    return false;
                }
            }
        };
        match window.paint_dynamic_texture(bounds, texture) {
            Ok(()) => true,
            Err(err) => {
                tracing::error!(error = %err, pw, ph, "paint_dynamic_texture failed for whiteboard");
                false
            }
        }
    }

    /// Paints a split whiteboard frame atomically: Metal-rasterized vector shapes first,
    /// followed by decoded raster images and every `TextRun` via GPUI's CoreText `text_system`.
    pub fn paint_split_frame(
        &mut self,
        split: &TextSplit,
        images: &[PlacedImage],
        frame_gen: u64,
        bounds: Bounds<Pixels>,
        window: &mut Window,
        cx: &mut gpui::App,
    ) -> bool {
        let ok = self.paint_drawing(&split.drawing, frame_gen, bounds, window);
        let view_rect = ScreenRect::new(0.0, 0.0, f32::from(bounds.size.width).max(1.0), f32::from(bounds.size.height).max(1.0));
        window.with_content_mask(Some(ContentMask { bounds }), |window| {
            for placed in images {
                if !placed.bounds.intersects(&view_rect) || placed.bounds.w < 2.0 || placed.bounds.h < 2.0 {
                    continue;
                }
                let img_bounds = Bounds::new(
                    point(bounds.origin.x + px(placed.bounds.x), bounds.origin.y + px(placed.bounds.y)),
                    size(px(placed.bounds.w), px(placed.bounds.h)),
                );
                let _ = window.paint_image(img_bounds, img_bounds, Corners::all(px(8.0)), placed.image.clone(), 0, false);
            }
            for run in &split.runs {
                paint_text_run(run, view_rect, bounds, window, cx);
            }
        });
        ok
    }
}

fn paint_text_run(run: &TextRun, view_rect: ScreenRect, stage_bounds: Bounds<Pixels>, window: &mut Window, cx: &mut gpui::App) {
    let font_size = run.font_size();
    if font_size < 0.5 || run.text.is_empty() {
        return;
    }
    let color = nsh_color_to_hsla(run.color);
    let mut font = Font::default();
    if let Some(family) = run.font.family.as_deref() {
        let primary = family.split(',').next().unwrap_or(family).trim().trim_matches('\'').trim_matches('"');
        if !primary.is_empty() && primary != "system-ui" && primary != "sans-serif" {
            font.family = primary.to_owned().into();
        }
    }
    font.weight = FontWeight(f32::from(run.font.weight));
    if run.font.italic {
        font.style = FontStyle::Italic;
    }

    let gpui_run = GpuiTextRun {
        len: run.text.len(),
        font,
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    };
    let shaped = window.text_system().layout_line(&run.text, px(font_size), &[gpui_run], None);
    let scale = run.scale.max(1e-4);
    let metrics = TextRunMetrics {
        width: f32::from(shaped.width) / scale,
        ascent: f32::from(shaped.ascent) / scale,
        descent: f32::from(shaped.descent) / scale,
    };
    let line = run.line_box(metrics);
    if line.w <= 0.0 || line.h <= 0.0 {
        return;
    }
    let reach = line.inflate(font_size * 0.3, font_size * 0.15);
    if !reach.intersects(&view_rect) {
        return;
    }

    let origin = point(stage_bounds.origin.x + px(line.x), stage_bounds.origin.y + px(line.y));
    let line_height = px((f32::from(shaped.ascent) + f32::from(shaped.descent)).max(1.0));
    let align = TextAlign::Left;
    let decoration = [DecorationRun {
        len: run.text.len() as u32,
        color,
        background_color: None,
        underline: None,
        strikethrough: None,
    }];

    if run.covers.is_empty() {
        let _ = shaped.paint(origin, line_height, align, None, &decoration, window, cx);
        return;
    }

    let pieces = visible_pieces(reach, &run.covers);
    if pieces.len() == 1 && pieces[0] == reach {
        let _ = shaped.paint(origin, line_height, align, None, &decoration, window, cx);
        return;
    }
    for piece in pieces {
        let clip = Bounds::new(
            point(stage_bounds.origin.x + px(piece.x), stage_bounds.origin.y + px(piece.y)),
            size(px(piece.w), px(piece.h)),
        );
        window.with_content_mask(Some(ContentMask { bounds: clip }), |window| {
            let _ = shaped.paint(origin, line_height, align, None, &decoration, window, cx);
        });
    }
}

fn nsh_color_to_hsla(c: nsh_core::Color) -> Hsla {
    let (r, g, b, a) = c.to_f64();
    gpui::Rgba {
        r: r as f32,
        g: g as f32,
        b: b as f32,
        a: a as f32,
    }
    .into()
}
