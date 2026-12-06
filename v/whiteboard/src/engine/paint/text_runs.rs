//! Splits a recorded whiteboard frame into the shapes the canvas keeps and the text runs the
//! screen draws as native text.
//!
//! The canvas backend outlines every `fillText` from the font's file, which it copies whole
//! into the heap, and starts another full-size pixel buffer whenever a shape overlaps text it
//! could not outline. A frame without text ops pays for neither. The painter stays the single
//! source of text layout: this walks its ops with the canvas state machine and lifts each
//! `fillText` out with the position, scale, font and color it had there.

use std::sync::Arc;

use nsh_core::Color;
use nsh_core::canvas::{CanvasFont, CanvasOp, CanvasTextAlign, CanvasTextBaseline, Composite, Drawing, Num, Paint, PathOp};

crate::mirror_enum!(
    fn to_text_run_align(CanvasTextAlign) -> TextRunAlign {
        Center
    }
    extra {
        CanvasTextAlign::Start | CanvasTextAlign::Left => TextRunAlign::Start,
        CanvasTextAlign::End | CanvasTextAlign::Right => TextRunAlign::End
    }
);

/// Runs smaller than this on screen are dropped: no glyph survives at that size.
const MIN_FONT_SIZE: f32 = 0.5;
/// Fills at least this opaque hide the text painted before them.
const OPAQUE_ALPHA: f32 = 0.98;
/// How far a rounded corner cuts into its rectangle, as a share of the radius (1 - cos 45°, rounded up).
const CORNER_INSET: f32 = 0.3;

/// An axis-aligned rectangle in canvas view points.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct ScreenRect {
    pub x: f32,
    pub y: f32,
    pub w: f32,
    pub h: f32,
}

impl ScreenRect {
    pub const fn new(x: f32, y: f32, w: f32, h: f32) -> Self {
        Self { x, y, w, h }
    }

    pub fn right(&self) -> f32 {
        self.x + self.w
    }

    pub fn bottom(&self) -> f32 {
        self.y + self.h
    }

    pub fn intersects(&self, other: &ScreenRect) -> bool {
        self.x < other.right() && other.x < self.right() && self.y < other.bottom() && other.y < self.bottom()
    }

    pub fn inflate(&self, dx: f32, dy: f32) -> ScreenRect {
        ScreenRect::new(self.x - dx, self.y - dy, self.w + dx * 2.0, self.h + dy * 2.0)
    }

    /// Pushes the parts of `self` outside `cut`: at most four disjoint rectangles.
    fn minus(&self, cut: &ScreenRect, out: &mut Vec<ScreenRect>) {
        if !self.intersects(cut) {
            out.push(*self);
            return;
        }
        let top = self.y.max(cut.y);
        let bottom = self.bottom().min(cut.bottom());
        if cut.y > self.y {
            out.push(ScreenRect::new(self.x, self.y, self.w, cut.y - self.y));
        }
        if cut.bottom() < self.bottom() {
            out.push(ScreenRect::new(self.x, cut.bottom(), self.w, self.bottom() - cut.bottom()));
        }
        if cut.x > self.x {
            out.push(ScreenRect::new(self.x, top, cut.x - self.x, bottom - top));
        }
        if cut.right() < self.right() {
            out.push(ScreenRect::new(cut.right(), top, self.right() - cut.right(), bottom - top));
        }
    }
}

/// The parts of `bounds` no rectangle of `covers` hides, as disjoint rectangles.
pub fn visible_pieces(bounds: ScreenRect, covers: &[ScreenRect]) -> Vec<ScreenRect> {
    let mut pieces = vec![bounds];
    for cover in covers {
        let mut next = Vec::with_capacity(pieces.len() + 3);
        for piece in &pieces {
            piece.minus(cover, &mut next);
        }
        next.retain(|p| p.w >= 0.5 && p.h >= 0.5);
        pieces = next;
        if pieces.is_empty() {
            break;
        }
    }
    pieces
}

/// Where a run sits horizontally relative to its `x`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TextRunAlign {
    Start,
    Center,
    End,
}

/// A font's measurements of one run at the run's unscaled size.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct TextRunMetrics {
    pub width: f32,
    pub ascent: f32,
    pub descent: f32,
}

/// One `fillText` of a frame, placed in canvas view points.
#[derive(Debug, Clone, PartialEq)]
pub struct TextRun {
    pub text: Arc<str>,
    /// The anchor `align` and `baseline` refer to.
    pub x: f32,
    pub y: f32,
    /// The painter's units to view points at this run (board zoom times any element scale).
    pub scale: f32,
    /// Clockwise rotation in radians extracted from the canvas transform (`0.0` for upright text).
    pub rotation: f32,
    /// The font as the painter set it, unscaled.
    pub font: CanvasFont,
    /// The fill color with the global alpha folded in.
    pub color: Color,
    pub align: TextRunAlign,
    pub baseline: CanvasTextBaseline,
    /// Opaque rectangles painted after the run that may hide part of it.
    pub covers: Vec<ScreenRect>,
}

impl TextRun {
    /// The font size on screen.
    pub fn font_size(&self) -> f32 {
        self.font.size.0 * self.scale
    }

    /// The run's line box on screen: `metrics.width` wide, from the font's ascent to its descent.
    pub fn line_box(&self, metrics: TextRunMetrics) -> ScreenRect {
        let width = metrics.width * self.scale;
        let ascent = metrics.ascent * self.scale;
        let descent = metrics.descent * self.scale;
        let dx = match self.align {
            TextRunAlign::Start => 0.0,
            TextRunAlign::Center => -width * 0.5,
            TextRunAlign::End => -width,
        };
        // How far below `y` the baseline goes, as the canvas backend places it.
        let down = match self.baseline {
            CanvasTextBaseline::Alphabetic => 0.0,
            CanvasTextBaseline::Top => ascent,
            CanvasTextBaseline::Hanging => ascent * 0.8,
            CanvasTextBaseline::Middle => (ascent - descent) * 0.5,
            CanvasTextBaseline::Ideographic | CanvasTextBaseline::Bottom => -descent,
        };
        ScreenRect::new(self.x + dx, self.y + down - ascent, width, ascent + descent)
    }

    /// A box the run cannot leave whatever its font measures: for culling before measuring.
    pub fn estimated_bounds(&self) -> ScreenRect {
        let size = self.font_size();
        let width = self.text.chars().count() as f32 * size * 1.3 + size;
        let left = match self.align {
            TextRunAlign::Start => self.x - size * 0.5,
            TextRunAlign::Center => self.x - width * 0.5,
            TextRunAlign::End => self.x - width + size * 0.5,
        };
        ScreenRect::new(left, self.y - size * 1.6, width, size * 3.2)
    }
}

/// A frame split for the screen.
#[derive(Debug, Clone, PartialEq)]
pub struct TextSplit {
    /// The frame without the text ops that became `runs`.
    pub drawing: Drawing,
    /// The visible text, in paint order.
    pub runs: Vec<TextRun>,
}

/// The canvas transform `[a, b, c, d, e, f]`: `x' = a·x + c·y + e`, `y' = b·x + d·y + f`.
type Matrix = [f32; 6];

const IDENTITY: Matrix = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];

fn concat(m: &Matrix, n: &Matrix) -> Matrix {
    [
        m[0] * n[0] + m[2] * n[1],
        m[1] * n[0] + m[3] * n[1],
        m[0] * n[2] + m[2] * n[3],
        m[1] * n[2] + m[3] * n[3],
        m[0] * n[4] + m[2] * n[5] + m[4],
        m[1] * n[4] + m[3] * n[5] + m[5],
    ]
}

/// The uniform scale and rotation (radians) of an orthogonal, non-mirrored transform.
/// Returns `None` for sheared, non-uniformly scaled, mirrored, or degenerate matrices.
fn uniform_orthogonal_scale_and_rotation(m: &Matrix) -> Option<(f32, f32)> {
    let sx = m[0].hypot(m[1]);
    let sy = m[2].hypot(m[3]);
    if sx <= 1e-6 || sy <= 1e-6 {
        return None;
    }
    if (sx - sy).abs() > 1e-3 * sx.max(sy) {
        return None;
    }
    let det = m[0] * m[3] - m[1] * m[2];
    if det <= 0.0 {
        return None;
    }
    let dot = m[0] * m[2] + m[1] * m[3];
    if dot.abs() > 1e-3 * sx * sy {
        return None;
    }
    let rotation = m[1].atan2(m[0]);
    Some((sx, if rotation.abs() <= 1e-4 { 0.0 } else { rotation }))
}

/// The x and y scale of a transform that neither rotates, skews nor mirrors.
fn upright_scale(m: &Matrix) -> Option<(f32, f32)> {
    let tolerance = 1e-4 * m[0].abs().max(m[3].abs()).max(1e-6);
    (m[1].abs() <= tolerance && m[2].abs() <= tolerance && m[0] > 0.0 && m[3] > 0.0).then_some((m[0], m[3]))
}

fn constant(num: Num) -> Option<f32> {
    match num {
        Num::Const(value) => Some(value),
        Num::Slot(_) => None,
    }
}

fn constants<const N: usize>(nums: &[Num; N]) -> Option<[f32; N]> {
    let mut out = [0.0; N];
    for (value, num) in out.iter_mut().zip(nums) {
        *value = constant(*num)?;
    }
    Some(out)
}

/// The canvas state `save` / `restore` keep, as far as text and occlusion need it.
#[derive(Clone)]
struct Pen {
    /// `None` once an animated value entered the transform.
    matrix: Option<Matrix>,
    /// `None` for gradients and animated paints.
    fill: Option<Color>,
    /// `None` for an animated alpha.
    alpha: Option<f32>,
    font: CanvasFont,
    numeric_variant: u8,
    align: CanvasTextAlign,
    baseline: CanvasTextBaseline,
    clipped: bool,
    source_over: bool,
    shadow_color: Color,
    shadow_blur: f32,
    shadow_offset: (f32, f32),
}

impl Pen {
    fn initial() -> Self {
        Self {
            matrix: Some(IDENTITY),
            fill: Some(Color::BLACK),
            alpha: Some(1.0),
            font: CanvasFont::default(),
            numeric_variant: 0,
            align: CanvasTextAlign::Start,
            baseline: CanvasTextBaseline::Alphabetic,
            clipped: false,
            source_over: true,
            shadow_color: Color::TRANSPARENT,
            shadow_blur: 0.0,
            shadow_offset: (0.0, 0.0),
        }
    }

    fn apply(&mut self, step: Option<Matrix>) {
        self.matrix = self.matrix.zip(step).map(|(m, n)| concat(&m, &n));
    }

    fn casts_shadow(&self) -> bool {
        !self.shadow_color.is_transparent() && (self.shadow_blur > 0.0 || self.shadow_offset.0 != 0.0 || self.shadow_offset.1 != 0.0)
    }

    /// Whether what it fills hides everything under it.
    fn fills_opaque(&self) -> bool {
        let solid = self.fill.is_some_and(|c| (c.0 & 0xff) as f32 / 255.0 >= OPAQUE_ALPHA);
        solid && self.alpha.is_some_and(|a| a >= OPAQUE_ALPHA) && self.source_over && !self.clipped
    }

    /// The rectangle `[x, y, w, h]` on screen, shrunk to stay inside corners of `radius`;
    /// `None` when the transform turns it or an animated value moves it.
    fn screen_rect(&self, rect: &[Num; 4], radius: f32) -> Option<ScreenRect> {
        let [x, y, w, h] = constants(rect)?;
        let m = self.matrix?;
        let (sx, sy) = upright_scale(&m)?;
        if w <= 0.0 || h <= 0.0 {
            return None;
        }
        let inset = radius.max(0.0) * CORNER_INSET;
        let out = ScreenRect::new(
            m[0] * (x + inset) + m[4],
            m[3] * (y + inset) + m[5],
            (w - inset * 2.0) * sx,
            (h - inset * 2.0) * sy,
        );
        (out.w >= 2.0 && out.h >= 2.0).then_some(out)
    }

    /// The run a `fillText` here draws; `None` when only the canvas can draw it (skewed,
    /// squeezed, clipped, shadowed, composited or gradient text).
    fn text_run(&self, text: &Arc<str>, x: Num, y: Num) -> Option<TextRun> {
        let (x, y) = (constant(x)?, constant(y)?);
        let m = self.matrix?;
        let (scale, rotation) = uniform_orthogonal_scale_and_rotation(&m)?;
        let color = self.fill?;
        let alpha = self.alpha?.clamp(0.0, 1.0);
        if self.clipped || !self.source_over || self.casts_shadow() || self.font.variant.0 != 0 || self.numeric_variant != 0 {
            return None;
        }
        let faded = ((color.0 & 0xff) as f32 * alpha).round() as u32;
        Some(TextRun {
            text: text.clone(),
            x: m[0] * x + m[2] * y + m[4],
            y: m[1] * x + m[3] * y + m[5],
            scale,
            rotation,
            font: self.font.clone(),
            color: Color((color.0 & !0xff) | faded.min(0xff)),
            align: to_text_run_align(self.align),
            baseline: self.baseline,
            covers: Vec::new(),
        })
    }
}

/// The current path, as far as occlusion needs it.
#[derive(Clone, Copy)]
enum Outline {
    Empty,
    /// One upright rectangle (its rounded corners already inset).
    Rect(ScreenRect),
    Other,
}

fn path_rect(pen: &Pen, op: &PathOp) -> Option<ScreenRect> {
    match op {
        PathOp::Rect(rect) => pen.screen_rect(rect, 0.0),
        PathOp::RoundRect(rect, radii) => {
            let radii = constants(radii)?;
            pen.screen_rect(rect, radii.into_iter().fold(0.0, f32::max))
        }
        PathOp::MoveTo(..)
        | PathOp::LineTo(..)
        | PathOp::QuadTo(_)
        | PathOp::CubicTo(_)
        | PathOp::Arc { .. }
        | PathOp::ArcTo(_)
        | PathOp::Ellipse { .. }
        | PathOp::Close => None,
    }
}

/// Lifts the text of `drawing` (one frame of a canvas `viewport` points large) out of its ops.
///
/// Every `fillText` under an upright, uniformly scaled transform with a plain color becomes a
/// [`TextRun`] and leaves the drawing; runs outside the viewport, blank or too small to read
/// are dropped. Text only the canvas can draw (rotated elements, `strokeText`) stays in the
/// drawing. Each run lists the opaque rectangles filled after it, so the screen can clip it
/// where a later shape covers it, as the canvas would have painted over it.
pub fn split_text_runs(drawing: Drawing, viewport: (f32, f32)) -> TextSplit {
    let Drawing {
        ops,
        slots,
        nodes,
        view_paints,
    } = drawing;
    let view = ScreenRect::new(0.0, 0.0, viewport.0.max(1.0), viewport.1.max(1.0));

    let mut pen = Pen::initial();
    let mut stack: Vec<Pen> = Vec::new();
    let mut outline = Outline::Empty;
    let mut runs: Vec<TextRun> = Vec::new();
    // Each with how many runs were painted before it.
    let mut occluders: Vec<(ScreenRect, usize)> = Vec::new();
    let mut kept: Vec<CanvasOp> = Vec::with_capacity(ops.len());
    // Where each op went, for `view_paints`.
    let mut moved: Vec<Option<u32>> = Vec::with_capacity(ops.len());

    for op in ops {
        let keep = match &op {
            CanvasOp::Save => {
                stack.push(pen.clone());
                true
            }
            CanvasOp::Restore => {
                if let Some(saved) = stack.pop() {
                    pen = saved;
                }
                true
            }
            CanvasOp::Translate(x, y) => {
                pen.apply(constant(*x).zip(constant(*y)).map(|(x, y)| [1.0, 0.0, 0.0, 1.0, x, y]));
                true
            }
            CanvasOp::Scale(x, y) => {
                pen.apply(constant(*x).zip(constant(*y)).map(|(x, y)| [x, 0.0, 0.0, y, 0.0, 0.0]));
                true
            }
            CanvasOp::Rotate(angle) => {
                pen.apply(constant(*angle).map(|angle| {
                    let (sin, cos) = angle.sin_cos();
                    [cos, sin, -sin, cos, 0.0, 0.0]
                }));
                true
            }
            CanvasOp::Transform(matrix) => {
                pen.apply(constants(matrix));
                true
            }
            CanvasOp::SetTransform(matrix) => {
                pen.matrix = constants(matrix);
                true
            }
            CanvasOp::BeginPath => {
                outline = Outline::Empty;
                true
            }
            CanvasOp::Path(path_op) => {
                outline = match (outline, path_rect(&pen, path_op)) {
                    (Outline::Empty, Some(rect)) => Outline::Rect(rect),
                    (Outline::Empty, None) | (Outline::Rect(_) | Outline::Other, _) => Outline::Other,
                };
                true
            }
            CanvasOp::Fill(None, _) => {
                if let Outline::Rect(rect) = outline
                    && !runs.is_empty()
                    && pen.fills_opaque()
                {
                    occluders.push((rect, runs.len()));
                }
                true
            }
            CanvasOp::FillRect(rect) => {
                if !runs.is_empty()
                    && pen.fills_opaque()
                    && let Some(rect) = pen.screen_rect(rect, 0.0)
                {
                    occluders.push((rect, runs.len()));
                }
                true
            }
            CanvasOp::Clip(..) => {
                pen.clipped = true;
                true
            }
            CanvasOp::FillStyle(paint) => {
                pen.fill = match paint {
                    Paint::Color(color) => Some(*color),
                    Paint::Slot(_) | Paint::Gradient(_) => None,
                };
                true
            }
            CanvasOp::GlobalAlpha(alpha) => {
                pen.alpha = constant(*alpha);
                true
            }
            CanvasOp::Composite(composite) => {
                pen.source_over = *composite == Composite::SourceOver;
                true
            }
            CanvasOp::ShadowColor(color) => {
                pen.shadow_color = *color;
                true
            }
            CanvasOp::ShadowBlur(blur) => {
                pen.shadow_blur = blur.0;
                true
            }
            CanvasOp::ShadowOffset(offset) => {
                pen.shadow_offset = (offset.x.0, offset.y.0);
                true
            }
            CanvasOp::Font(font) => {
                pen.font = font.clone();
                true
            }
            CanvasOp::FontVariantNumeric(variant) => {
                pen.numeric_variant = variant.0;
                true
            }
            CanvasOp::TextAlign(align) => {
                pen.align = *align;
                true
            }
            CanvasOp::TextBaseline(baseline) => {
                pen.baseline = *baseline;
                true
            }
            CanvasOp::FillText { text, x, y, max_width: None } => match pen.text_run(text, *x, *y) {
                Some(run) => {
                    if !run.text.trim().is_empty() && run.font_size() >= MIN_FONT_SIZE && run.estimated_bounds().intersects(&view) {
                        runs.push(run);
                    }
                    false
                }
                None => true,
            },
            CanvasOp::FillText { max_width: Some(_), .. }
            | CanvasOp::StrokeText { .. }
            | CanvasOp::Fill(Some(_), _)
            | CanvasOp::Stroke(_)
            | CanvasOp::StrokeRect(_)
            | CanvasOp::ClearRect(_)
            | CanvasOp::StrokeStyle(_)
            | CanvasOp::LineWidth(_)
            | CanvasOp::LineCap(_)
            | CanvasOp::LineJoin(_)
            | CanvasOp::MiterLimit(_)
            | CanvasOp::LineDash(_)
            | CanvasOp::LineDashOffset(_)
            | CanvasOp::DrawImage { .. } => true,
        };
        if keep {
            moved.push(Some(kept.len() as u32));
            kept.push(op);
        } else {
            moved.push(None);
        }
    }

    let bounds: Vec<ScreenRect> = runs.iter().map(TextRun::estimated_bounds).collect();
    for (rect, before) in &occluders {
        for (run, bounds) in runs.iter_mut().zip(&bounds).take(*before) {
            if bounds.intersects(rect) {
                run.covers.push(*rect);
            }
        }
    }

    let view_paints = view_paints
        .into_iter()
        .filter_map(|(index, paint)| moved.get(index as usize).copied().flatten().map(|index| (index, paint)))
        .collect();

    TextSplit {
        drawing: Drawing {
            ops: kept,
            slots,
            nodes,
            view_paints,
        },
        runs,
    }
}
