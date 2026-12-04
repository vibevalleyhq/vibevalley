//! Replays a recorded `nsh_core::canvas::Drawing` into a `vibevalley_raster::strip_scene::StripScene`
//! for synchronous GPU tile rasterization via `Raster.metal`.

use std::f64::consts::FRAC_PI_2;

use nsh_core::Color;
use nsh_core::canvas::{CanvasGradient, CanvasOp, Composite, Drawing, FillRule, GradientShape, LineCap, LineJoin, Num, Paint, PathOp, arc_sweep, fit_radii};
use nsh_core::geometry::{Corners, px, radians, size};
use vibevalley_raster::binner::Binner;
use vibevalley_raster::encode::{record_gradient, record_solid};
use vibevalley_raster::flatten::{FlatPath, flatten};
use vibevalley_raster::strip_scene::StripScene;
use vibevalley_raster::stroker::Stroker;
use vibevalley_raster::{
    GRADIENT_KIND_BOX_SHADOW, LINE_CAP_BUTT, LINE_CAP_ROUND, LINE_CAP_SQUARE, LINE_JOIN_BEVEL, LINE_JOIN_MITER, LINE_JOIN_ROUND, PATH_VERB_CLOSE,
    PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD, Seg4,
};

/// Reusable CPU-side scratch buffers for replaying a `Drawing` into a `StripScene`.
pub struct DrawingReplayBuffers {
    binner: Binner,
    flat: FlatPath,
    stroker: Stroker,
    path_cmds: Vec<f64>,
    stroke_user_cmds: Vec<f64>,
    stroke_flat: FlatPath,
}

impl Default for DrawingReplayBuffers {
    fn default() -> Self {
        Self::new()
    }
}

impl DrawingReplayBuffers {
    pub fn new() -> Self {
        Self {
            binner: Binner::new(8, 256, false, None),
            flat: FlatPath::default(),
            stroker: Stroker::default(),
            path_cmds: Vec::with_capacity(2048),
            stroke_user_cmds: Vec::with_capacity(2048),
            stroke_flat: FlatPath::default(),
        }
    }
}

#[derive(Clone)]
struct ReplayState {
    matrix: [f64; 6],
    fill: Paint,
    stroke: Paint,
    alpha: f32,
    line_width: f32,
    line_cap: LineCap,
    line_join: LineJoin,
    miter_limit: f32,
    line_dash: Vec<f32>,
    line_dash_offset: f32,
    composite: Composite,
    shadow_color: Color,
    shadow_blur: f32,
    shadow_offset: (f32, f32),
}

impl ReplayState {
    fn initial(scale: f32) -> Self {
        let s = f64::from(scale);
        Self {
            matrix: [s, 0.0, 0.0, s, 0.0, 0.0],
            fill: Paint::Color(Color::BLACK),
            stroke: Paint::Color(Color::BLACK),
            alpha: 1.0,
            line_width: 1.0,
            line_cap: LineCap::Butt,
            line_join: LineJoin::Miter,
            miter_limit: 10.0,
            line_dash: Vec::new(),
            line_dash_offset: 0.0,
            composite: Composite::SourceOver,
            shadow_color: Color::TRANSPARENT,
            shadow_blur: 0.0,
            shadow_offset: (0.0, 0.0),
        }
    }

    fn concat(&mut self, n: [f64; 6]) {
        let m = self.matrix;
        self.matrix = [
            m[0] * n[0] + m[2] * n[1],
            m[1] * n[0] + m[3] * n[1],
            m[0] * n[2] + m[2] * n[3],
            m[1] * n[2] + m[3] * n[3],
            m[0] * n[4] + m[2] * n[5] + m[4],
            m[1] * n[4] + m[3] * n[5] + m[5],
        ];
    }

    #[inline]
    fn map_pt(&self, x: f64, y: f64) -> (f64, f64) {
        let m = self.matrix;
        (m[0] * x + m[2] * y + m[4], m[1] * x + m[3] * y + m[5])
    }

    fn invert_matrix(&self) -> Option<[f64; 6]> {
        let [a, b, c, d, tx, ty] = self.matrix;
        let det = a * d - b * c;
        if det.abs() < 1e-12 || !det.is_finite() {
            return None;
        }
        let inv = 1.0 / det;
        Some([d * inv, -b * inv, -c * inv, a * inv, (c * ty - d * tx) * inv, (b * tx - a * ty) * inv])
    }

    fn has_shadow(&self) -> bool {
        !self.shadow_color.is_transparent() && (self.shadow_blur > 0.0 || self.shadow_offset.0 != 0.0 || self.shadow_offset.1 != 0.0)
    }

    fn linear_scale(&self) -> f64 {
        let [a, b, c, d, _, _] = self.matrix;
        let sx = (a * a + b * b).sqrt();
        let sy = (c * c + d * d).sqrt();
        sx.max(sy)
    }

    fn is_axis_aligned(&self) -> bool {
        let [a, b, c, d, _, _] = self.matrix;
        b.abs() <= 1e-6 && c.abs() <= 1e-6 && a > 0.0 && d > 0.0
    }
}

/// Metadata when the current path is a single upright rect or rounded rect (for fast clear & GPU box-shadow).
#[derive(Clone, Copy)]
struct SimpleRectMeta {
    /// Device-space bounds `(x0, y0, x1, y1)`.
    dev_bounds: [f64; 4],
    /// User-space corner radii `[tl, tr, br, bl]`.
    user_radii: [f64; 4],
    /// Whether all corners have zero radius.
    sharp: bool,
}

#[inline]
fn num_val(n: Num) -> f64 {
    match n {
        Num::Const(v) => f64::from(v),
        Num::Slot(_) => 0.0,
    }
}

#[inline]
fn color_rgba(c: Color) -> (f32, f32, f32, f32) {
    let (r, g, b, a) = c.to_f64();
    (r as f32, g as f32, b as f32, a as f32)
}

#[inline]
fn composite_code(c: Composite) -> i32 {
    match c {
        Composite::SourceOver => 0,
        Composite::SourceIn => 1,
        Composite::SourceOut => 2,
        Composite::SourceAtop => 3,
        Composite::DestinationOver => 4,
        Composite::DestinationIn => 5,
        Composite::DestinationOut => 6,
        Composite::DestinationAtop => 7,
        Composite::Lighter => 8,
        Composite::Copy => 9,
        Composite::Xor => 10,
        Composite::Multiply => 11,
        Composite::Screen => 12,
        Composite::Overlay => 13,
        Composite::Darken => 14,
        Composite::Lighten => 15,
        Composite::ColorDodge => 16,
        Composite::ColorBurn => 17,
        Composite::HardLight => 18,
        Composite::SoftLight => 19,
        Composite::Difference => 20,
        Composite::Exclusion => 21,
        Composite::Hue => 22,
        Composite::Saturation => 23,
        Composite::Color => 24,
        Composite::Luminosity => 25,
    }
}

#[inline]
fn cap_code(c: LineCap) -> i32 {
    match c {
        LineCap::Butt => LINE_CAP_BUTT,
        LineCap::Round => LINE_CAP_ROUND,
        LineCap::Square => LINE_CAP_SQUARE,
    }
}

#[inline]
fn join_code(j: LineJoin) -> i32 {
    match j {
        LineJoin::Miter => LINE_JOIN_MITER,
        LineJoin::Round => LINE_JOIN_ROUND,
        LineJoin::Bevel => LINE_JOIN_BEVEL,
    }
}

/// Replays `drawing` at `scale` (window scale factor) into `scene` for a `width x height` device-pixel target.
pub fn replay_drawing_into_scene(drawing: &Drawing, scale: f32, width: u32, height: u32, bufs: &mut DrawingReplayBuffers, scene: &mut StripScene) {
    scene.reset();
    bufs.path_cmds.clear();
    bufs.stroke_user_cmds.clear();
    let w = width as isize;
    let h = height as isize;
    let cols = (w + 15) >> 4;
    let rows = (h + 15) >> 4;
    bufs.binner.cull(cols, rows, std::ptr::null(), None);

    let mut st = ReplayState::initial(scale);
    let mut stack: Vec<ReplayState> = Vec::with_capacity(16);
    let mut cur_pt: Option<(f64, f64)> = None;
    let mut simple_rect: Option<SimpleRectMeta> = None;
    let mut path_op_count = 0usize;
    let mut next_grad_id: isize = 1;

    for op in &drawing.ops {
        match op {
            CanvasOp::Save => stack.push(st.clone()),
            CanvasOp::Restore => {
                if let Some(prev) = stack.pop() {
                    st = prev;
                }
            }
            CanvasOp::Translate(x, y) => st.concat([1.0, 0.0, 0.0, 1.0, num_val(*x), num_val(*y)]),
            CanvasOp::Scale(x, y) => st.concat([num_val(*x), 0.0, 0.0, num_val(*y), 0.0, 0.0]),
            CanvasOp::Rotate(angle) => {
                let (sin, cos) = num_val(*angle).sin_cos();
                st.concat([cos, sin, -sin, cos, 0.0, 0.0]);
            }
            CanvasOp::Transform(m) => {
                st.concat([num_val(m[0]), num_val(m[1]), num_val(m[2]), num_val(m[3]), num_val(m[4]), num_val(m[5])]);
            }
            CanvasOp::SetTransform(m) => {
                let s = f64::from(scale);
                st.matrix = [
                    num_val(m[0]) * s,
                    num_val(m[1]) * s,
                    num_val(m[2]) * s,
                    num_val(m[3]) * s,
                    num_val(m[4]) * s,
                    num_val(m[5]) * s,
                ];
            }
            CanvasOp::FillStyle(paint) => st.fill = paint.clone(),
            CanvasOp::StrokeStyle(paint) => st.stroke = paint.clone(),
            CanvasOp::GlobalAlpha(a) => st.alpha = (num_val(*a) as f32).clamp(0.0, 1.0),
            CanvasOp::LineWidth(lw) => st.line_width = (num_val(*lw) as f32).max(0.0),
            CanvasOp::LineCap(cap) => st.line_cap = *cap,
            CanvasOp::LineJoin(join) => st.line_join = *join,
            CanvasOp::MiterLimit(ml) => st.miter_limit = ml.max(1.0),
            CanvasOp::LineDash(dashes) => st.line_dash = dashes.iter().map(|d| d.0).collect(),
            CanvasOp::LineDashOffset(off) => st.line_dash_offset = num_val(*off) as f32,
            CanvasOp::Composite(c) => st.composite = *c,
            CanvasOp::ShadowColor(c) => st.shadow_color = *c,
            CanvasOp::ShadowBlur(b) => st.shadow_blur = b.0.max(0.0),
            CanvasOp::ShadowOffset(off) => st.shadow_offset = (off.x.0, off.y.0),
            CanvasOp::BeginPath => {
                bufs.path_cmds.clear();
                bufs.stroke_user_cmds.clear();
                cur_pt = None;
                simple_rect = None;
                path_op_count = 0;
            }
            CanvasOp::Path(path_op) => {
                path_op_count += 1;
                if path_op_count > 1 {
                    simple_rect = None;
                }
                append_path_op(
                    path_op,
                    &st,
                    &mut bufs.path_cmds,
                    &mut bufs.stroke_user_cmds,
                    &mut cur_pt,
                    if path_op_count == 1 { Some(&mut simple_rect) } else { None },
                );
            }
            CanvasOp::Fill(None, rule) => {
                let even_odd = *rule == FillRule::EvenOdd;
                // Fast clear-color path for full-canvas opaque backdrop rectangle.
                if scene.is_empty()
                    && !st.has_shadow()
                    && st.composite == Composite::SourceOver
                    && st.alpha >= 0.999
                    && let Some(meta) = simple_rect
                    && meta.sharp
                    && meta.dev_bounds[0] <= 0.0
                    && meta.dev_bounds[1] <= 0.0
                    && meta.dev_bounds[2] >= f64::from(width)
                    && meta.dev_bounds[3] >= f64::from(height)
                    && let Paint::Color(c) = st.fill
                {
                    let (r, g, b, a) = color_rgba(c);
                    if a >= 0.999 {
                        scene.set_clear_color(Seg4::new(r, g, b, 1.0));
                        continue;
                    }
                }
                if st.has_shadow() {
                    emit_shadow(
                        scene,
                        &mut bufs.binner,
                        &st,
                        simple_rect,
                        &bufs.path_cmds,
                        &mut bufs.flat,
                        scale,
                        w,
                        h,
                        &mut next_grad_id,
                    );
                }
                emit_fill(
                    scene,
                    &mut bufs.binner,
                    &mut bufs.flat,
                    &bufs.path_cmds,
                    &st,
                    simple_rect,
                    even_odd,
                    w,
                    h,
                    &mut next_grad_id,
                );
            }
            CanvasOp::Stroke(None) => {
                emit_stroke(
                    scene,
                    &mut bufs.binner,
                    &mut bufs.stroke_flat,
                    &mut bufs.stroker,
                    &bufs.stroke_user_cmds,
                    &st,
                    w,
                    h,
                    &mut next_grad_id,
                );
            }
            CanvasOp::FillRect(rect) => {
                let rw = num_val(rect[2]);
                let rh = num_val(rect[3]);
                if rw <= 0.0 || rh <= 0.0 {
                    continue;
                }
                let mut tmp_cmds = Vec::with_capacity(16);
                let mut tmp_user = Vec::new();
                let mut tmp_pt = None;
                let mut meta = None;
                append_path_op(&PathOp::Rect(*rect), &st, &mut tmp_cmds, &mut tmp_user, &mut tmp_pt, Some(&mut meta));
                if st.has_shadow() {
                    emit_shadow(scene, &mut bufs.binner, &st, meta, &tmp_cmds, &mut bufs.flat, scale, w, h, &mut next_grad_id);
                }
                emit_fill(scene, &mut bufs.binner, &mut bufs.flat, &tmp_cmds, &st, meta, false, w, h, &mut next_grad_id);
            }
            CanvasOp::StrokeRect(rect) => {
                let mut tmp_cmds = Vec::new();
                let mut tmp_user = Vec::with_capacity(16);
                let mut tmp_pt = None;
                append_path_op(&PathOp::Rect(*rect), &st, &mut tmp_cmds, &mut tmp_user, &mut tmp_pt, None);
                emit_stroke(
                    scene,
                    &mut bufs.binner,
                    &mut bufs.stroke_flat,
                    &mut bufs.stroker,
                    &tmp_user,
                    &st,
                    w,
                    h,
                    &mut next_grad_id,
                );
            }
            // Text is lifted by `split_text_runs` and painted synchronously via GPUI's text_system.
            CanvasOp::FillText { .. }
            | CanvasOp::StrokeText { .. }
            | CanvasOp::Font(_)
            | CanvasOp::FontVariantNumeric(_)
            | CanvasOp::TextAlign(_)
            | CanvasOp::TextBaseline(_)
            | CanvasOp::Clip(..)
            | CanvasOp::ClearRect(_)
            | CanvasOp::Fill(Some(_), _)
            | CanvasOp::Stroke(Some(_))
            | CanvasOp::DrawImage { .. } => {}
        }
    }
}

fn record_paint(scene: &mut StripScene, paint: &Paint, st: &ReplayState, rule: i32, factor: f32, next_grad_id: &mut isize) -> Option<i32> {
    let blend = composite_code(st.composite);
    match paint {
        Paint::Color(c) => {
            let (r, g, b, a) = color_rgba(*c);
            if a * st.alpha <= 0.0 && blend == 0 {
                return None;
            }
            Some(record_solid(scene, blend, st.alpha, r, g, b, a, factor, rule))
        }
        Paint::Gradient(grad) => record_canvas_gradient(scene, grad, st, blend, rule, factor, next_grad_id),
        Paint::Slot(_) => None,
    }
}

fn record_canvas_gradient(
    scene: &mut StripScene,
    grad: &CanvasGradient,
    st: &ReplayState,
    blend: i32,
    rule: i32,
    factor: f32,
    next_grad_id: &mut isize,
) -> Option<i32> {
    let inv = st.invert_matrix()?;
    let (kind, c): (i32, [f64; 6]) = match grad.shape {
        GradientShape::Linear { start, end } => (
            0,
            [f64::from(start.x.0), f64::from(start.y.0), 0.0, f64::from(end.x.0), f64::from(end.y.0), 0.0],
        ),
        GradientShape::Radial {
            start,
            start_radius,
            end,
            end_radius,
        } => (
            1,
            [
                f64::from(start.x.0),
                f64::from(start.y.0),
                f64::from(start_radius.0),
                f64::from(end.x.0),
                f64::from(end.y.0),
                f64::from(end_radius.0),
            ],
        ),
        GradientShape::Conic { .. } => {
            let (_, col) = grad.stops.first()?;
            let (r, g, b, a) = color_rgba(*col);
            return Some(record_solid(scene, blend, st.alpha, r, g, b, a, factor, rule));
        }
    };
    let stops: Vec<[f32; 5]> = grad
        .stops
        .iter()
        .map(|(off, col)| {
            let (r, g, b, a) = color_rgba(*col);
            [off.0, r, g, b, a]
        })
        .collect();
    if stops.is_empty() {
        return None;
    }
    let gid = *next_grad_id;
    *next_grad_id += 1;
    Some(record_gradient(scene, st.alpha, blend, rule, factor, 0, gid, kind, &inv, &c, &stops))
}

#[allow(clippy::too_many_arguments)]
fn emit_shadow(
    scene: &mut StripScene,
    binner: &mut Binner,
    st: &ReplayState,
    simple_rect: Option<SimpleRectMeta>,
    dev_cmds: &[f64],
    flat: &mut FlatPath,
    scale: f32,
    w: isize,
    h: isize,
    next_grad_id: &mut isize,
) {
    let (sr, sg, sb, sa) = color_rgba(st.shadow_color);
    let alpha = sa * st.alpha;
    if alpha <= 1e-4 {
        return;
    }
    let ox = f64::from(st.shadow_offset.0 * scale);
    let oy = f64::from(st.shadow_offset.1 * scale);
    let sigma = f64::from((st.shadow_blur * scale * 0.5).max(0.5));

    // Analytical rounded-rectangle Gaussian box shadow directly in Raster.metal!
    if let Some(meta) = simple_rect
        && st.is_axis_aligned()
    {
        let sx = st.matrix[0];
        let sy = st.matrix[3];
        let x0 = meta.dev_bounds[0] + ox;
        let y0 = meta.dev_bounds[1] + oy;
        let x1 = meta.dev_bounds[2] + ox;
        let y1 = meta.dev_bounds[3] + oy;
        let pad = (sigma * 3.0).ceil();
        let bx0 = (x0 - pad) as f32;
        let by0 = (y0 - pad) as f32;
        let bx1 = (x1 + pad) as f32;
        let by1 = (y1 + pad) as f32;
        let r = meta.user_radii;
        let c: [f64; 14] = [
            x0,
            y0,
            x1,
            y1,
            sigma,
            0.0,
            r[0] * sx,
            r[0] * sy,
            r[1] * sx,
            r[1] * sy,
            r[2] * sx,
            r[2] * sy,
            r[3] * sx,
            r[3] * sy,
        ];
        let identity_inv = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];
        let stops = [[0.0, sr, sg, sb, sa]];
        let gid = *next_grad_id;
        *next_grad_id += 1;
        let draw = record_gradient(scene, st.alpha, 0, 0, 1.0, 0, gid, GRADIENT_KIND_BOX_SHADOW, &identity_inv, &c, &stops);
        binner.bin_rect(scene, draw, bx0, by0, bx1, by1, w, h, None, true, false);
        return;
    }

    // Fallback for non-rect shapes: offset low-alpha silhouette.
    if dev_cmds.is_empty() {
        return;
    }
    flat.reset();
    flatten(dev_cmds, Some([1.0, 0.0, 0.0, 1.0, ox, oy]), flat);
    if flat.pts.is_empty() {
        return;
    }
    let draw = record_solid(scene, 0, st.alpha * 0.45, sr, sg, sb, sa, 1.0, 0);
    binner.closed_polylines(&flat.pts, &flat.starts);
    binner.bin(scene, draw, w, h, false, false, None, true, false);
}

#[allow(clippy::too_many_arguments)]
fn emit_fill(
    scene: &mut StripScene,
    binner: &mut Binner,
    flat: &mut FlatPath,
    dev_cmds: &[f64],
    st: &ReplayState,
    simple_rect: Option<SimpleRectMeta>,
    even_odd: bool,
    w: isize,
    h: isize,
    next_grad_id: &mut isize,
) {
    let rule = i32::from(even_odd);
    if let Some(meta) = simple_rect
        && meta.sharp
        && st.is_axis_aligned()
    {
        let Some(draw) = record_paint(scene, &st.fill, st, rule, 1.0, next_grad_id) else {
            return;
        };
        binner.bin_rect(
            scene,
            draw,
            meta.dev_bounds[0] as f32,
            meta.dev_bounds[1] as f32,
            meta.dev_bounds[2] as f32,
            meta.dev_bounds[3] as f32,
            w,
            h,
            None,
            true,
            false,
        );
        return;
    }
    if dev_cmds.is_empty() {
        return;
    }
    flat.reset();
    flatten(dev_cmds, None, flat);
    if flat.pts.is_empty() {
        return;
    }
    let Some(draw) = record_paint(scene, &st.fill, st, rule, 1.0, next_grad_id) else {
        return;
    };
    binner.closed_polylines(&flat.pts, &flat.starts);
    binner.bin(scene, draw, w, h, even_odd, false, None, true, false);
}

#[allow(clippy::too_many_arguments)]
fn emit_stroke(
    scene: &mut StripScene,
    binner: &mut Binner,
    stroke_flat: &mut FlatPath,
    stroker: &mut Stroker,
    user_cmds: &[f64],
    st: &ReplayState,
    w: isize,
    h: isize,
    next_grad_id: &mut isize,
) {
    if user_cmds.is_empty() || st.line_width <= 0.0 {
        return;
    }
    let lin_scale = st.linear_scale();
    if lin_scale <= 1e-6 || !lin_scale.is_finite() {
        return;
    }
    // Flatten in user space (scaled tolerance) then stroke in user space with device transform.
    stroke_flat.reset();
    flatten(user_cmds, None, stroke_flat);
    if stroke_flat.pts.is_empty() {
        return;
    }
    let hw = st.line_width * 0.5;
    let dev_r = (hw as f64 * lin_scale) as f32;
    let (eff_hw, factor) = if dev_r < 0.5 {
        let min_hw = (0.5 / lin_scale) as f32;
        (min_hw, (dev_r * 2.0).clamp(0.05, 1.0))
    } else {
        (hw, 1.0)
    };
    let Some(draw) = record_paint(scene, &st.stroke, st, 0, factor, next_grad_id) else {
        return;
    };

    stroker.configure(
        eff_hw,
        cap_code(st.line_cap),
        join_code(st.line_join),
        st.miter_limit,
        dev_r.max(0.5),
        Some(st.matrix),
        (0.25 / lin_scale) as f32,
    );

    let has_dash = !st.line_dash.is_empty() && st.line_dash.iter().any(|d| *d > 0.0);
    let count = stroke_flat.count();
    for i in 0..count {
        let s = stroke_flat.starts[i] as usize;
        let e = if i + 1 < count {
            stroke_flat.starts[i + 1] as usize
        } else {
            stroke_flat.pts.len()
        };
        if e <= s {
            continue;
        }
        let closed = stroke_flat.closed[i] != 0;
        let pts = &stroke_flat.pts[s..e];
        if has_dash {
            stroker.dashed(pts, closed, &st.line_dash, st.line_dash_offset);
        } else {
            stroker.stroke(pts, closed);
        }
        for (ci, &cs) in stroker.out_contours.iter().enumerate() {
            let ce = stroker.out_contours.get(ci + 1).copied().unwrap_or(stroker.out_segs.len() as i32) as usize;
            binner.begin_contour();
            for seg in &stroker.out_segs[cs as usize..ce] {
                binner.add(seg.x0, seg.y0, seg.x1, seg.y1);
            }
        }
    }
    binner.bin(scene, draw, w, h, false, false, None, true, false);
}

fn push_move(dev: &mut Vec<f64>, user: &mut Vec<f64>, st: &ReplayState, x: f64, y: f64) {
    let (dx, dy) = st.map_pt(x, y);
    dev.extend_from_slice(&[PATH_VERB_MOVE, dx, dy]);
    user.extend_from_slice(&[PATH_VERB_MOVE, x, y]);
}

fn push_line(dev: &mut Vec<f64>, user: &mut Vec<f64>, st: &ReplayState, x: f64, y: f64) {
    let (dx, dy) = st.map_pt(x, y);
    dev.extend_from_slice(&[PATH_VERB_LINE, dx, dy]);
    user.extend_from_slice(&[PATH_VERB_LINE, x, y]);
}

fn push_quad(dev: &mut Vec<f64>, user: &mut Vec<f64>, st: &ReplayState, cx: f64, cy: f64, x: f64, y: f64) {
    let (dcx, dcy) = st.map_pt(cx, cy);
    let (dx, dy) = st.map_pt(x, y);
    dev.extend_from_slice(&[PATH_VERB_QUAD, dcx, dcy, dx, dy]);
    user.extend_from_slice(&[PATH_VERB_QUAD, cx, cy, x, y]);
}

#[allow(clippy::too_many_arguments)]
fn push_cubic(dev: &mut Vec<f64>, user: &mut Vec<f64>, st: &ReplayState, c1x: f64, c1y: f64, c2x: f64, c2y: f64, x: f64, y: f64) {
    let (dc1x, dc1y) = st.map_pt(c1x, c1y);
    let (dc2x, dc2y) = st.map_pt(c2x, c2y);
    let (dx, dy) = st.map_pt(x, y);
    dev.extend_from_slice(&[PATH_VERB_CUBIC, dc1x, dc1y, dc2x, dc2y, dx, dy]);
    user.extend_from_slice(&[PATH_VERB_CUBIC, c1x, c1y, c2x, c2y, x, y]);
}

fn push_close(dev: &mut Vec<f64>, user: &mut Vec<f64>) {
    dev.push(PATH_VERB_CLOSE);
    user.push(PATH_VERB_CLOSE);
}

fn append_path_op(
    op: &PathOp,
    st: &ReplayState,
    dev: &mut Vec<f64>,
    user: &mut Vec<f64>,
    cur: &mut Option<(f64, f64)>,
    simple_rect: Option<&mut Option<SimpleRectMeta>>,
) {
    match op {
        PathOp::MoveTo(x, y) => {
            let (x, y) = (num_val(*x), num_val(*y));
            push_move(dev, user, st, x, y);
            *cur = Some((x, y));
        }
        PathOp::LineTo(x, y) => {
            let (x, y) = (num_val(*x), num_val(*y));
            if cur.is_none() {
                push_move(dev, user, st, x, y);
            } else {
                push_line(dev, user, st, x, y);
            }
            *cur = Some((x, y));
        }
        PathOp::QuadTo(a) => {
            let (cx, cy, x, y) = (num_val(a[0]), num_val(a[1]), num_val(a[2]), num_val(a[3]));
            if cur.is_none() {
                push_move(dev, user, st, cx, cy);
            }
            push_quad(dev, user, st, cx, cy, x, y);
            *cur = Some((x, y));
        }
        PathOp::CubicTo(a) => {
            let (c1x, c1y, c2x, c2y, x, y) = (num_val(a[0]), num_val(a[1]), num_val(a[2]), num_val(a[3]), num_val(a[4]), num_val(a[5]));
            if cur.is_none() {
                push_move(dev, user, st, c1x, c1y);
            }
            push_cubic(dev, user, st, c1x, c1y, c2x, c2y, x, y);
            *cur = Some((x, y));
        }
        PathOp::Rect(r) => {
            let (x, y, rw, rh) = (num_val(r[0]), num_val(r[1]), num_val(r[2]), num_val(r[3]));
            push_move(dev, user, st, x, y);
            push_line(dev, user, st, x + rw, y);
            push_line(dev, user, st, x + rw, y + rh);
            push_line(dev, user, st, x, y + rh);
            push_close(dev, user);
            *cur = Some((x, y));
            if let Some(slot) = simple_rect
                && st.is_axis_aligned()
                && rw > 0.0
                && rh > 0.0
            {
                let (x0, y0) = st.map_pt(x, y);
                let (x1, y1) = st.map_pt(x + rw, y + rh);
                *slot = Some(SimpleRectMeta {
                    dev_bounds: [x0, y0, x1, y1],
                    user_radii: [0.0; 4],
                    sharp: true,
                });
            }
        }
        PathOp::RoundRect(r, radii) => {
            let (x, y, rw, rh) = (num_val(r[0]), num_val(r[1]), num_val(r[2]), num_val(r[3]));
            let raw = [
                (num_val(radii[0]) as f32).max(0.0),
                (num_val(radii[1]) as f32).max(0.0),
                (num_val(radii[2]) as f32).max(0.0),
                (num_val(radii[3]) as f32).max(0.0),
            ];
            let fitted = fit_radii(
                size(px(rw.abs() as f32), px(rh.abs() as f32)),
                Corners {
                    top_left: px(raw[0]),
                    top_right: px(raw[1]),
                    bottom_right: px(raw[2]),
                    bottom_left: px(raw[3]),
                },
            );
            let [tl, tr, br, bl] = [
                f64::from(fitted.top_left.0),
                f64::from(fitted.top_right.0),
                f64::from(fitted.bottom_right.0),
                f64::from(fitted.bottom_left.0),
            ];
            const K: f64 = 0.552_284_749_830_793_6;
            push_move(dev, user, st, x + tl, y);
            push_line(dev, user, st, x + rw - tr, y);
            if tr > 0.0 {
                push_cubic(dev, user, st, x + rw - tr * (1.0 - K), y, x + rw, y + tr * (1.0 - K), x + rw, y + tr);
            }
            push_line(dev, user, st, x + rw, y + rh - br);
            if br > 0.0 {
                push_cubic(
                    dev,
                    user,
                    st,
                    x + rw,
                    y + rh - br * (1.0 - K),
                    x + rw - br * (1.0 - K),
                    y + rh,
                    x + rw - br,
                    y + rh,
                );
            }
            push_line(dev, user, st, x + bl, y + rh);
            if bl > 0.0 {
                push_cubic(dev, user, st, x + bl * (1.0 - K), y + rh, x, y + rh - bl * (1.0 - K), x, y + rh - bl);
            }
            push_line(dev, user, st, x, y + tl);
            if tl > 0.0 {
                push_cubic(dev, user, st, x, y + tl * (1.0 - K), x + tl * (1.0 - K), y, x + tl, y);
            }
            push_close(dev, user);
            *cur = Some((x + tl, y));
            if let Some(slot) = simple_rect
                && st.is_axis_aligned()
                && rw > 0.0
                && rh > 0.0
            {
                let (x0, y0) = st.map_pt(x, y);
                let (x1, y1) = st.map_pt(x + rw, y + rh);
                let sharp = tl == 0.0 && tr == 0.0 && br == 0.0 && bl == 0.0;
                *slot = Some(SimpleRectMeta {
                    dev_bounds: [x0, y0, x1, y1],
                    user_radii: [tl, tr, br, bl],
                    sharp,
                });
            }
        }
        PathOp::Arc { x, y, radius, start, end, ccw } => {
            let r = num_val(*radius);
            if r <= 0.0 {
                return;
            }
            append_elliptical_arc(dev, user, st, cur, num_val(*x), num_val(*y), r, r, 0.0, num_val(*start), num_val(*end), *ccw);
        }
        PathOp::Ellipse { geometry, start, end, ccw } => {
            let rx = num_val(geometry[2]);
            let ry = num_val(geometry[3]);
            if rx <= 0.0 || ry <= 0.0 {
                return;
            }
            append_elliptical_arc(
                dev,
                user,
                st,
                cur,
                num_val(geometry[0]),
                num_val(geometry[1]),
                rx,
                ry,
                num_val(geometry[4]),
                num_val(*start),
                num_val(*end),
                *ccw,
            );
        }
        PathOp::ArcTo(a) => {
            let (x1, y1, x2, y2, radius) = (num_val(a[0]), num_val(a[1]), num_val(a[2]), num_val(a[3]), num_val(a[4]));
            if let Some((x0, y0)) = *cur {
                if radius <= 0.0 || (x0 == x1 && y0 == y1) || (x1 == x2 && y1 == y2) {
                    push_line(dev, user, st, x1, y1);
                    *cur = Some((x1, y1));
                    return;
                }
                let (v1x, v1y) = (x0 - x1, y0 - y1);
                let (v2x, v2y) = (x2 - x1, y2 - y1);
                let l1 = (v1x * v1x + v1y * v1y).sqrt();
                let l2 = (v2x * v2x + v2y * v2y).sqrt();
                let (u1x, u1y) = (v1x / l1, v1y / l1);
                let (u2x, u2y) = (v2x / l2, v2y / l2);
                let cross = u1x * u2y - u1y * u2x;
                if cross.abs() < 1e-6 {
                    push_line(dev, user, st, x1, y1);
                    *cur = Some((x1, y1));
                    return;
                }
                let dot = (u1x * u2x + u1y * u2y).clamp(-1.0, 1.0);
                let angle = dot.acos();
                let dist = radius / (angle * 0.5).tan();
                let t1x = x1 + u1x * dist;
                let t1y = y1 + u1y * dist;
                let t2x = x1 + u2x * dist;
                let t2y = y1 + u2y * dist;
                let bis_x = u1x + u2x;
                let bis_y = u1y + u2y;
                let bis_l = (bis_x * bis_x + bis_y * bis_y).sqrt();
                let center_dist = radius / (angle * 0.5).sin();
                let cx = x1 + bis_x / bis_l * center_dist;
                let cy = y1 + bis_y / bis_l * center_dist;
                push_line(dev, user, st, t1x, t1y);
                *cur = Some((t1x, t1y));
                let a0 = (t1y - cy).atan2(t1x - cx);
                let a1 = (t2y - cy).atan2(t2x - cx);
                append_elliptical_arc(dev, user, st, cur, cx, cy, radius, radius, 0.0, a0, a1, cross > 0.0);
            } else {
                push_move(dev, user, st, x1, y1);
                *cur = Some((x1, y1));
            }
        }
        PathOp::Close => {
            push_close(dev, user);
        }
    }
}

#[allow(clippy::too_many_arguments)]
fn append_elliptical_arc(
    dev: &mut Vec<f64>,
    user: &mut Vec<f64>,
    st: &ReplayState,
    cur: &mut Option<(f64, f64)>,
    cx: f64,
    cy: f64,
    rx: f64,
    ry: f64,
    rot: f64,
    start: f64,
    end: f64,
    ccw: bool,
) {
    let sweep = f64::from(arc_sweep(radians(start as f32), radians(end as f32), ccw).0);
    let (s_rot, c_rot) = rot.sin_cos();
    let eval = |theta: f64| -> (f64, f64) {
        let (st_, ct_) = theta.sin_cos();
        let ex = rx * ct_;
        let ey = ry * st_;
        (cx + ex * c_rot - ey * s_rot, cy + ex * s_rot + ey * c_rot)
    };
    let deriv = |theta: f64| -> (f64, f64) {
        let (st_, ct_) = theta.sin_cos();
        let dx = -rx * st_;
        let dy = ry * ct_;
        (dx * c_rot - dy * s_rot, dx * s_rot + dy * c_rot)
    };
    let (sx, sy) = eval(start);
    if cur.is_none() {
        push_move(dev, user, st, sx, sy);
    } else {
        push_line(dev, user, st, sx, sy);
    }
    let segs = (sweep.abs() / FRAC_PI_2).ceil().max(1.0) as usize;
    let dtheta = sweep / segs as f64;
    let alpha = (4.0 / 3.0) * (dtheta * 0.25).tan();
    let mut t0 = start;
    let mut p0 = (sx, sy);
    for _ in 0..segs {
        let t1 = t0 + dtheta;
        let p1 = eval(t1);
        let d0 = deriv(t0);
        let d1 = deriv(t1);
        push_cubic(
            dev,
            user,
            st,
            p0.0 + alpha * d0.0,
            p0.1 + alpha * d0.1,
            p1.0 - alpha * d1.0,
            p1.1 - alpha * d1.1,
            p1.0,
            p1.1,
        );
        t0 = t1;
        p0 = p1;
    }
    *cur = Some(p0);
}
