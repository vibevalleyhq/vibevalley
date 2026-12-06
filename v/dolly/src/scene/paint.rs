//! Pure 2D geometry, 3D perspective homography, CSS box/gradient/radius math, and tree extents.
//!
//! Uses explicit non-FMA arithmetic (`a * b + c`, never `.mul_add`) to stay bit-exact with Swift.

use std::f64::consts::PI;
use std::ffi::c_void;

use v_gfx::style::paint::Paint as StylePaint;
use v_gfx::style::svg::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD, parse_path_data};

use crate::scene::document::{SceneDocument, SceneNode};
use crate::scene::nodes_generated::{ChildMode, HandKind, NodeKind, Prop, SceneFilterKind, choice};
use crate::scene::values::{HandPaint, ScenePaint, UIColor, UIShadow};

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct RectF64 {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

impl RectF64 {
    pub const ZERO: Self = Self {
        x: 0.0,
        y: 0.0,
        w: 0.0,
        h: 0.0,
    };

    #[inline]
    pub const fn new(x: f64, y: f64, w: f64, h: f64) -> Self {
        Self { x, y, w, h }
    }

    #[inline]
    pub fn min_x(self) -> f64 {
        self.x
    }
    #[inline]
    pub fn max_x(self) -> f64 {
        self.x + self.w
    }
    #[inline]
    pub fn min_y(self) -> f64 {
        self.y
    }
    #[inline]
    pub fn max_y(self) -> f64 {
        self.y + self.h
    }
    #[inline]
    pub fn mid_x(self) -> f64 {
        self.x + 0.5 * self.w
    }
    #[inline]
    pub fn mid_y(self) -> f64 {
        self.y + 0.5 * self.h
    }

    #[inline]
    pub fn inset_by(self, dx: f64, dy: f64) -> Self {
        Self {
            x: self.x + dx,
            y: self.y + dy,
            w: self.w - 2.0 * dx,
            h: self.h - 2.0 * dy,
        }
    }

    #[inline]
    pub fn offset_by(self, dx: f64, dy: f64) -> Self {
        Self {
            x: self.x + dx,
            y: self.y + dy,
            w: self.w,
            h: self.h,
        }
    }

    #[inline]
    pub fn union(self, other: Self) -> Self {
        let min_x = self.min_x().min(other.min_x());
        let min_y = self.min_y().min(other.min_y());
        let max_x = self.max_x().max(other.max_x());
        let max_y = self.max_y().max(other.max_y());
        Self::new(min_x, min_y, max_x - min_x, max_y - min_y)
    }

    pub fn applying(self, m: Affine2D) -> Self {
        let corners = [
            m.apply_point(self.min_x(), self.min_y()),
            m.apply_point(self.max_x(), self.min_y()),
            m.apply_point(self.min_x(), self.max_y()),
            m.apply_point(self.max_x(), self.max_y()),
        ];
        let mut min_x = f64::INFINITY;
        let mut max_x = f64::NEG_INFINITY;
        let mut min_y = f64::INFINITY;
        let mut max_y = f64::NEG_INFINITY;
        for (px, py) in corners {
            if px < min_x {
                min_x = px;
            }
            if px > max_x {
                max_x = px;
            }
            if py < min_y {
                min_y = py;
            }
            if py > max_y {
                max_y = py;
            }
        }
        Self::new(min_x, min_y, max_x - min_x, max_y - min_y)
    }
}

/// 2D affine transform matching CoreGraphics `CGAffineTransform`.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Affine2D {
    pub a: f64,
    pub b: f64,
    pub c: f64,
    pub d: f64,
    pub tx: f64,
    pub ty: f64,
}

impl Affine2D {
    pub const IDENTITY: Self = Self {
        a: 1.0,
        b: 0.0,
        c: 0.0,
        d: 1.0,
        tx: 0.0,
        ty: 0.0,
    };

    #[inline]
    pub const fn translation(tx: f64, ty: f64) -> Self {
        Self {
            a: 1.0,
            b: 0.0,
            c: 0.0,
            d: 1.0,
            tx,
            ty,
        }
    }

    #[inline]
    pub fn rotated(self, angle: f64) -> Self {
        let cos_a = angle.cos();
        let sin_a = angle.sin();
        Self {
            a: self.a * cos_a + self.c * sin_a,
            b: self.b * cos_a + self.d * sin_a,
            c: self.c * cos_a - self.a * sin_a,
            d: self.d * cos_a - self.b * sin_a,
            tx: self.tx,
            ty: self.ty,
        }
    }

    #[inline]
    pub fn scaled_by(self, sx: f64, sy: f64) -> Self {
        Self {
            a: self.a * sx,
            b: self.b * sx,
            c: self.c * sy,
            d: self.d * sy,
            tx: self.tx,
            ty: self.ty,
        }
    }

    #[inline]
    pub fn apply_point(self, x: f64, y: f64) -> (f64, f64) {
        (self.a * x + self.c * y + self.tx, self.b * x + self.d * y + self.ty)
    }
}

/// Row-major 4x4 matrix matching `Transforms.swift`'s `Matrix4`.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Matrix4 {
    pub v: [f64; 16],
}

impl Matrix4 {
    #[inline]
    pub fn get(self, r: usize, c: usize) -> f64 {
        self.v[r * 4 + c]
    }

    #[inline]
    pub fn translation(x: f64, y: f64) -> Self {
        Self {
            v: [
                1.0, 0.0, 0.0, x, //
                0.0, 1.0, 0.0, y, //
                0.0, 0.0, 1.0, 0.0, //
                0.0, 0.0, 0.0, 1.0,
            ],
        }
    }

    #[inline]
    pub fn scale(x: f64, y: f64) -> Self {
        Self {
            v: [
                x, 0.0, 0.0, 0.0, //
                0.0, y, 0.0, 0.0, //
                0.0, 0.0, 1.0, 0.0, //
                0.0, 0.0, 0.0, 1.0,
            ],
        }
    }

    #[inline]
    pub fn rotation_z(a: f64) -> Self {
        let c = a.cos();
        let s = a.sin();
        Self {
            v: [
                c, -s, 0.0, 0.0, //
                s, c, 0.0, 0.0, //
                0.0, 0.0, 1.0, 0.0, //
                0.0, 0.0, 0.0, 1.0,
            ],
        }
    }

    #[inline]
    pub fn rotation_y(a: f64) -> Self {
        let c = a.cos();
        let s = a.sin();
        Self {
            v: [
                c, 0.0, s, 0.0, //
                0.0, 1.0, 0.0, 0.0, //
                -s, 0.0, c, 0.0, //
                0.0, 0.0, 0.0, 1.0,
            ],
        }
    }

    #[inline]
    pub fn rotation_x(a: f64) -> Self {
        let c = a.cos();
        let s = a.sin();
        Self {
            v: [
                1.0, 0.0, 0.0, 0.0, //
                0.0, c, -s, 0.0, //
                0.0, s, c, 0.0, //
                0.0, 0.0, 0.0, 1.0,
            ],
        }
    }

    #[inline]
    pub fn perspective(d: f64) -> Self {
        Self {
            v: [
                1.0,
                0.0,
                0.0,
                0.0, //
                0.0,
                1.0,
                0.0,
                0.0, //
                0.0,
                0.0,
                1.0,
                0.0, //
                0.0,
                0.0,
                -1.0 / d,
                1.0,
            ],
        }
    }

    pub fn mul(self, b: Self) -> Self {
        let mut r = [0.0; 16];
        for i in 0..4 {
            for j in 0..4 {
                let mut s = 0.0;
                for k in 0..4 {
                    s = s + self.v[i * 4 + k] * b.v[k * 4 + j];
                }
                r[i * 4 + j] = s;
            }
        }
        Self { v: r }
    }
}

#[inline]
pub fn filter_reach(sigma: f64) -> f64 {
    if sigma > 0.0 { (4.0 * sigma + 2.0).ceil() } else { 0.0 }
}

#[inline]
pub fn shadow_sigma(blur: f64) -> f64 {
    blur / 2.0
}

pub fn color_filter_matrix(kind: SceneFilterKind, amount: f64) -> Option<[f64; 20]> {
    let rgb = |m: [f64; 9], offset: f64| -> [f64; 20] {
        [
            m[0], m[1], m[2], 0.0, offset, //
            m[3], m[4], m[5], 0.0, offset, //
            m[6], m[7], m[8], 0.0, offset, //
            0.0, 0.0, 0.0, 1.0, 0.0,
        ]
    };
    let a = amount;
    match kind {
        SceneFilterKind::Blur => None,
        SceneFilterKind::Brightness => Some(rgb([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.0)),
        SceneFilterKind::Contrast => Some(rgb([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.5 - 0.5 * a)),
        SceneFilterKind::Saturate => Some(rgb(
            [
                0.213 + 0.787 * a,
                0.715 - 0.715 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 + 0.285 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 - 0.715 * a,
                0.072 + 0.928 * a,
            ],
            0.0,
        )),
        SceneFilterKind::Hue => {
            let angle = a * std::f64::consts::PI / 180.0;
            let c = angle.cos();
            let s = angle.sin();
            Some([
                0.213 + c * 0.787 - s * 0.213,
                0.715 - c * 0.715 - s * 0.715,
                0.072 - c * 0.072 + s * 0.928,
                0.0,
                0.0,
                0.213 - c * 0.213 + s * 0.143,
                0.715 + c * 0.285 + s * 0.140,
                0.072 - c * 0.072 - s * 0.283,
                0.0,
                0.0,
                0.213 - c * 0.213 - s * 0.787,
                0.715 - c * 0.715 + s * 0.715,
                0.072 + c * 0.928 + s * 0.072,
                0.0,
                0.0,
                0.0,
                0.0,
                0.0,
                1.0,
                0.0,
            ])
        }
    }
}

/// Computes `(radii_4, is_rectangular)` matching `ScenePaint.roundedBox`.
pub fn rounded_radii(n: &SceneNode, b: RectF64) -> ([f64; 4], bool) {
    if !n.kind.has_prop(Prop::Radius) {
        return ([0.0; 4], true);
    }
    let limit = b.w.min(b.h) / 2.0;
    if !(limit > 0.0) {
        return ([0.0; 4], true);
    }
    let edges = n.value_or_default(Prop::Radius).as_edges();
    if !edges.iter().any(|&e| e > 0.0) {
        return ([0.0; 4], true);
    }
    let r = [
        edges[0].max(0.0).min(limit),
        edges[1].max(0.0).min(limit),
        edges[2].max(0.0).min(limit),
        edges[3].max(0.0).min(limit),
    ];
    let rect = r.iter().all(|&x| x <= 0.0);
    (r, rect)
}

/// Computes `(source, destination)` rectangles for `<Img objectFit>`.
pub fn fitted_rect(fit: choice::ObjectFit, img_w: f64, img_h: f64, box_rect: RectF64) -> (RectF64, RectF64) {
    let whole = RectF64::new(0.0, 0.0, img_w, img_h);
    let sx = box_rect.w / img_w;
    let sy = box_rect.h / img_h;
    match fit {
        choice::ObjectFit::Cover => {
            let s = sx.max(sy);
            let w = box_rect.w / s;
            let h = box_rect.h / s;
            (RectF64::new((img_w - w) / 2.0, (img_h - h) / 2.0, w, h), box_rect)
        }
        choice::ObjectFit::Fill => (whole, box_rect),
        choice::ObjectFit::Contain => {
            let s = sx.min(sy);
            let w = img_w * s;
            let h = img_h * s;
            (whole, RectF64::new(box_rect.mid_x() - w / 2.0, box_rect.mid_y() - h / 2.0, w, h))
        }
    }
}

impl SceneDocument {
    /// Node `n`'s box in its own coordinates.
    pub fn box_rect(&self, n: &SceneNode) -> RectF64 {
        if matches!(n.kind, NodeKind::Line | NodeKind::Path) {
            return n.shape_bounds.unwrap_or(RectF64::ZERO);
        }
        let (fx, fy) = if n.kind.has_prop(Prop::OffsetX) {
            (self.node_value(n, Prop::OffsetX).as_number(), self.node_value(n, Prop::OffsetY).as_number())
        } else {
            (0.0, 0.0)
        };
        let (ox, oy) = if n.kind.has_prop(Prop::OffsetX) || n.kind == NodeKind::Node {
            ((fx + 1.0) / 2.0, (fy + 1.0) / 2.0)
        } else {
            (0.0, 0.0)
        };
        RectF64::new(-ox * n.size.0, -oy * n.size.1, n.size.0, n.size.1)
    }

    pub fn anchor(&self, id: usize, n: &SceneNode) -> (f64, f64) {
        let x = self.node_value(n, Prop::X).as_number();
        let y = self.node_value(n, Prop::Y).as_number();
        let Some(p) = self.node(n.parent) else {
            return (x, y);
        };
        if n.flow.is_none() {
            if matches!(p.kind, NodeKind::Line | NodeKind::Path) {
                return (x, y);
            }
            let pb = self.box_rect(p);
            return (pb.min_x() + 0.5 * pb.w + x, pb.min_y() + 0.5 * pb.h + y);
        }
        let pos = self.computed_position(id);
        let (ox, oy) = if p.kind.has_prop(Prop::Layout) {
            let pb = self.box_rect(p);
            (pb.mid_x(), pb.mid_y())
        } else {
            (0.0, 0.0)
        };
        (pos.0 + ox, pos.1 + oy)
    }

    pub fn placement(&self, id: usize, n: &SceneNode) -> Affine2D {
        if !n.kind.has_prop(Prop::X) {
            return Affine2D::IDENTITY;
        }
        let at = self.anchor(id, n);
        let sx = self.node_value(n, Prop::ScaleX).as_number();
        let sy = self.node_value(n, Prop::ScaleY).as_number();
        let rot = self.node_value(n, Prop::Rotation).as_number() * std::f64::consts::PI / 180.0;
        Affine2D::translation(at.0, at.1).rotated(rot).scaled_by(sx, sy)
    }

    pub fn warp(&self, id: usize, n: &SceneNode) -> Option<[f64; 9]> {
        if !n.kind.has_prop(Prop::RotationY) {
            return None;
        }
        let p = self.node(n.parent)?;
        if !p.kind.has_prop(Prop::Perspective) {
            return None;
        }
        let ry = self.node_value(n, Prop::RotationY).as_number();
        let rx = self.node_value(n, Prop::RotationX).as_number();
        let d = self.node_value(p, Prop::Perspective).as_number();
        if !(d > 0.0) || (ry == 0.0 && rx == 0.0) {
            return None;
        }
        let at = self.anchor(id, n);
        let sx = self.node_value(n, Prop::ScaleX).as_number();
        let sy = self.node_value(n, Prop::ScaleY).as_number();
        let rot = self.node_value(n, Prop::Rotation).as_number();
        let rad = std::f64::consts::PI / 180.0;
        let m = Matrix4::translation(at.0, at.1)
            .mul(Matrix4::rotation_z(rot * rad))
            .mul(Matrix4::rotation_y(ry * rad))
            .mul(Matrix4::rotation_x(rx * rad))
            .mul(Matrix4::scale(sx, sy));
        let pb = self.box_rect(p);
        let cx = pb.mid_x();
        let cy = pb.mid_y();
        let f = Matrix4::translation(cx, cy)
            .mul(Matrix4::perspective(d))
            .mul(Matrix4::translation(-cx, -cy))
            .mul(m);
        Some([
            f.get(0, 0),
            f.get(0, 1),
            f.get(0, 3),
            f.get(1, 0),
            f.get(1, 1),
            f.get(1, 3),
            f.get(3, 0),
            f.get(3, 1),
            f.get(3, 3),
        ])
    }

    pub fn visible_shadows(&self, n: &SceneNode) -> Vec<UIShadow> {
        if !n.kind.has_prop(Prop::Shadow) {
            return Vec::new();
        }
        let list = self.node_value(n, Prop::Shadow);
        let ss = list.as_shadows();
        if ss.is_empty() {
            return Vec::new();
        }
        ss.iter().copied().filter(|s| s.color.a > 0.0).collect()
    }

    pub fn own_extent(&self, n: &SceneNode) -> RectF64 {
        let mut b = self.box_rect(n);
        if n.draws && !self.node_value(n, Prop::Cache).as_bool() {
            return b.inset_by(-1e5, -1e5);
        }
        if n.kind.has_prop(Prop::LineWidth) {
            let arrow = if n.kind == NodeKind::Line {
                self.node_value(n, Prop::ArrowSize).as_number()
            } else {
                0.0
            };
            let w = self.node_value(n, Prop::LineWidth).as_number() / 2.0 + arrow;
            b = b.inset_by(-w, -w);
        }
        for s in self.visible_shadows(n) {
            if s.inset {
                continue;
            }
            let reach = filter_reach(shadow_sigma(s.blur)) + s.spread.abs();
            b = b.union(b.offset_by(s.x, s.y).inset_by(-reach, -reach));
        }
        b
    }

    pub fn extent_of(&self, id: usize) -> Option<RectF64> {
        let mut cache = Vec::new();
        let mut computed = Vec::new();
        self.extent_cached(id, &mut cache, &mut computed)
    }

    pub fn extent_cached(&self, id: usize, cache: &mut Vec<Option<RectF64>>, computed: &mut Vec<bool>) -> Option<RectF64> {
        if computed.is_empty() {
            cache.resize(self.nodes.len(), None);
            computed.resize(self.nodes.len(), false);
        }
        if id > 0 && id < computed.len() && computed[id] {
            return cache[id];
        }
        let n = self.node(id)?;
        let mut r = self.own_extent(n);
        if n.kind.children() != ChildMode::Inline {
            for &c in &n.children {
                let Some(cn) = self.node(c) else {
                    continue;
                };
                let Some(e) = self.extent_cached(c, cache, computed) else {
                    continue;
                };
                if let Some(h) = self.warp(c, cn) {
                    let pts = [(e.min_x(), e.min_y()), (e.max_x(), e.min_y()), (e.min_x(), e.max_y()), (e.max_x(), e.max_y())];
                    for (px, py) in pts {
                        let w = h[6] * px + h[7] * py + h[8];
                        if w > 1e-6 {
                            let x = (h[0] * px + h[1] * py + h[2]) / w;
                            let y = (h[3] * px + h[4] * py + h[5]) / w;
                            r = r.union(RectF64::new(x, y, 0.0, 0.0));
                        }
                    }
                } else {
                    r = r.union(e.applying(self.placement(c, cn)));
                }
            }
        }
        if id > 0 && id < computed.len() {
            cache[id] = Some(r);
            computed[id] = true;
        }
        Some(r)
    }

    /// Computes layer bounds for `id` if a filter/layer is active, matching `ScenePaint.paint`.
    pub fn layer_bounds(&self, id: usize, blur: f64, cache: &mut Vec<Option<RectF64>>, computed: &mut Vec<bool>) -> Option<RectF64> {
        let reach = filter_reach(blur);
        self.extent_cached(id, cache, computed).map(|r| r.inset_by(-reach, -reach))
    }

    /// Resolves `paint` over `box_rect` for `look`.
    pub fn paint_is_clear(paint: &ScenePaint) -> bool {
        paint.is_clear()
    }

    /// Builds the complete display list for `root` on a `width` x `height` page.
    pub fn display_list(&mut self, root: usize, width: f64, height: f64) -> OwnedDisplayList {
        self.layout(root, width, height);
        let mut dl = OwnedDisplayList::with_capacity(self.nodes.len());
        dl.push_save();
        dl.push_transform(Affine2D::translation(width / 2.0, height / 2.0));
        let mut ext_cache = Vec::new();
        let mut ext_computed = Vec::new();
        self.paint_node(root, "", 0, false, &mut ext_cache, &mut ext_computed, &mut dl);
        dl.push_restore();
        dl
    }

    fn paint_node(
        &mut self,
        id: usize,
        inherited_look: &str,
        uses: usize,
        given: bool,
        ext_cache: &mut Vec<Option<RectF64>>,
        ext_computed: &mut Vec<bool>,
        dl: &mut OwnedDisplayList,
    ) {
        self.refresh_shape(id);
        let Some(n) = self.node(id).cloned() else {
            return;
        };
        let own_look = if n.kind.has_prop(Prop::Look) {
            self.node_value(&n, Prop::Look).as_str().to_string()
        } else {
            String::new()
        };
        let look: &str = if own_look.is_empty() || (given && !inherited_look.is_empty()) {
            inherited_look
        } else {
            &own_look
        };
        let opacity = if n.kind.has_prop(Prop::Opacity) {
            self.node_value(&n, Prop::Opacity).as_number()
        } else {
            1.0
        };
        if !(opacity > 0.0) {
            return;
        }
        let blend = if n.kind.has_prop(Prop::CompositeOperation) {
            self.node_value(&n, Prop::CompositeOperation).as_choice()
        } else {
            0
        };
        let isolates = (n.kind.has_prop(Prop::Cache) && self.node_value(&n, Prop::Cache).as_bool()) || blend != 0;

        dl.push_save();
        let warp_opt = self.warp(id, &n);
        if warp_opt.is_none() {
            dl.push_transform(self.placement(id, &n));
        }
        let b = self.box_rect(&n);

        let mut passes = filter_passes(self, &n);
        let blur_sum: f64 = passes.iter().map(|p| p.blur).sum();
        let masks: Vec<StylePaint> = if n.kind.has_prop(Prop::Mask) {
            let mask_paint = self.node_value(&n, Prop::Mask).as_paint();
            if matches!(&mask_paint, ScenePaint::Layers(ps) if ps.is_empty()) {
                Vec::new()
            } else {
                mask_paint.given(look).bottom_up().into_iter().map(|p| p.resolved(b)).collect()
            }
        } else {
            Vec::new()
        };

        if passes.is_empty() && ((opacity < 1.0 && (!n.children.is_empty() || n.draws)) || !masks.is_empty() || warp_opt.is_some() || isolates) {
            passes.push(FilterPass::default());
        }

        if !passes.is_empty() {
            let layer_bounds = self.layer_bounds(id, blur_sum, ext_cache, ext_computed).unwrap_or(RectF64::ZERO);
            let pass_count = passes.len();
            for (rev_idx, pass) in passes.iter().rev().enumerate() {
                let is_outer = rev_idx == 0;
                dl.push_begin_layer(
                    layer_bounds,
                    if is_outer { opacity } else { 1.0 },
                    pass.blur,
                    if is_outer { &masks } else { &[] },
                    &pass.matrices,
                    None,
                    if is_outer { warp_opt } else { None },
                    if is_outer { blend } else { 0 },
                );
            }
            if false && pass_count == 0 {
                unreachable!();
            }
        }
        if passes.is_empty() && opacity < 1.0 {
            dl.push_opacity(opacity);
        }

        self.draw_own(id, &n, b, look, dl);
        if n.draws {
            dl.push_drawing(id, b, look);
        }

        let of = if n.kind == NodeKind::Use {
            self.node_value(&n, Prop::Of).as_number() as isize
        } else {
            0
        };
        if of > 0 && (of as usize) != id && uses < 4 && self.node(of as usize).is_some() {
            let shape = self.node_value(&n, Prop::Shape).as_str().to_string();
            dl.push_save();
            if !shape.is_empty() {
                let cmds = parse_path_data(&shape);
                dl.push_clip_path(&cmds);
            }
            self.paint_node(of as usize, look, uses + 1, true, ext_cache, ext_computed, dl);
            dl.push_restore();
        }

        if !n.children.is_empty() && n.kind.children() != ChildMode::Inline {
            let clips = n.kind.has_prop(Prop::Clip) && self.node_value(&n, Prop::Clip).as_bool();
            if clips {
                dl.push_save();
                self.clip_children(&n, b, dl);
            }
            let has_z = n.children.len() > 1
                && n.children
                    .iter()
                    .any(|&c| self.node(c).is_some_and(|cn| self.node_value(cn, Prop::ZIndex).as_number() != 0.0));
            if !has_z {
                for &c in &n.children {
                    self.paint_node(c, look, uses, false, ext_cache, ext_computed, dl);
                }
            } else {
                let mut kids: Vec<(f64, usize, usize)> = n
                    .children
                    .iter()
                    .enumerate()
                    .map(|(offset, &c)| {
                        let z = self.node(c).map_or(0.0, |cn| self.node_value(cn, Prop::ZIndex).as_number());
                        (z, offset, c)
                    })
                    .collect();
                kids.sort_by(|a, c| {
                    if a.0 != c.0 {
                        a.0.partial_cmp(&c.0).unwrap_or(std::cmp::Ordering::Equal)
                    } else {
                        a.1.cmp(&c.1)
                    }
                });
                for (_, _, c) in kids {
                    self.paint_node(c, look, uses, false, ext_cache, ext_computed, dl);
                }
            }
            if clips {
                dl.push_restore();
            }
        }

        for _ in 0..passes.len() {
            dl.push_end_layer();
        }
        dl.push_restore();
    }

    fn clip_children(&self, n: &SceneNode, b: RectF64, dl: &mut OwnedDisplayList) {
        match n.kind {
            NodeKind::Circle => {
                let (fill_path, _) = self.circle_paths(n, b);
                dl.push_clip_path(&fill_path);
            }
            NodeKind::Line | NodeKind::Path => {
                dl.push_clip_path(&n.shape_cmds);
            }
            _ => {
                let (radii, is_rect) = rounded_radii(n, b);
                dl.push_clip(b, radii, is_rect);
            }
        }
    }

    fn draw_own(&self, id: usize, n: &SceneNode, b: RectF64, look: &str, dl: &mut OwnedDisplayList) {
        match n.kind {
            NodeKind::Node | NodeKind::Layout | NodeKind::Shape | NodeKind::Curve | NodeKind::Use => {}
            NodeKind::Rect => {
                let (radii, is_rect) = rounded_radii(n, b);
                let under = self.stroke_under_fill(n);
                self.box_shadows(n, b, radii, is_rect, false, dl);
                if under {
                    let rp = rounded_path(b, radii, is_rect);
                    self.push_stroke_for(n, &rp, dl);
                }
                let fill_paint = self.node_value(n, Prop::Fill).as_paint().given(look);
                fill_display(&fill_paint, Some((b, radii, is_rect)), None, b, dl);
                self.box_shadows(n, b, radii, is_rect, true, dl);
                if !under {
                    let rp = rounded_path(b, radii, is_rect);
                    self.push_stroke_for(n, &rp, dl);
                }
            }
            NodeKind::Circle => {
                let (fill_path, outline) = self.circle_paths(n, b);
                let has_shadow = self.begin_outline_shadow(n, dl);
                if self.stroke_under_fill(n) {
                    self.push_stroke_for(n, &outline, dl);
                }
                let fill_paint = self.node_value(n, Prop::Fill).as_paint().given(look);
                fill_display(&fill_paint, None, Some(&fill_path), b, dl);
                if !self.stroke_under_fill(n) {
                    self.push_stroke_for(n, &outline, dl);
                }
                if has_shadow {
                    dl.push_end_layer();
                }
            }
            NodeKind::Path => {
                if !n.has_shape {
                    return;
                }
                let has_shadow = self.begin_outline_shadow(n, dl);
                if self.stroke_under_fill(n) {
                    self.push_stroke_for(n, &n.shape_cmds, dl);
                }
                let fill_paint = self.node_value(n, Prop::Fill).as_paint().given(look);
                fill_display(&fill_paint, None, Some(&n.shape_cmds), b, dl);
                if !self.stroke_under_fill(n) {
                    self.push_stroke_for(n, &n.shape_cmds, dl);
                }
                if has_shadow {
                    dl.push_end_layer();
                }
            }
            NodeKind::Line => {
                if !n.has_shape {
                    return;
                }
                let drawn = self.trimmed_path(n, &n.shape_cmds);
                let under = self.stroke_under_fill(n);
                if under {
                    self.push_stroke_for(n, &n.shape_cmds, dl);
                }
                if n.kind.has_prop(Prop::Fill) {
                    let fill_paint = self.node_value(n, Prop::Fill).as_paint().given(look);
                    fill_display(&fill_paint, None, Some(&n.shape_cmds), b, dl);
                }
                if !under {
                    self.push_stroke_for(n, &n.shape_cmds, dl);
                }
                let color = self.node_value(n, Prop::Stroke).as_color();
                let size = self.node_value(n, Prop::ArrowSize).as_number();
                if !(color.a > 0.0 && size > 0.0) {
                    return;
                }
                let pieces: Vec<Segment> = flattened(&drawn).into_iter().filter(|s| s.length() > 0.0).collect();
                if self.node_value(n, Prop::EndArrow).as_bool()
                    && let Some(last) = pieces.last()
                {
                    push_arrow(last.bx, last.by, last.ax, last.ay, size, color, dl);
                }
                if self.node_value(n, Prop::StartArrow).as_bool()
                    && let Some(first) = pieces.first()
                {
                    push_arrow(first.ax, first.ay, first.bx, first.by, size, color, dl);
                }
            }
            NodeKind::Txt => {
                let has_shadow = self.begin_outline_shadow(n, dl);
                self.draw_text(id, n, b, look, dl);
                if has_shadow {
                    dl.push_end_layer();
                }
            }
            NodeKind::Canvas => {
                let cid = self.node_value(n, Prop::Canvas).as_number() as isize;
                if cid <= 0 {
                    return;
                }
                let (radii, is_rect) = rounded_radii(n, b);
                if is_rect {
                    dl.push_canvas(cid, b);
                } else {
                    dl.push_save();
                    dl.push_clip(b, radii, false);
                    dl.push_canvas(cid, b);
                    dl.push_restore();
                }
            }
            NodeKind::Img => {
                let src = self.node_value(n, Prop::Src);
                let Some(info) = self.call_image_info_cb(src.as_str()) else {
                    return;
                };
                if !(info.width > 0.0 && info.height > 0.0) {
                    return;
                }
                let (radii, is_rect) = rounded_radii(n, b);
                self.box_shadows(n, b, radii, is_rect, false, dl);
                let fit = choice::ObjectFit::from_i32(self.node_value(n, Prop::ObjectFit).as_choice()).unwrap_or(choice::ObjectFit::Contain);
                let (source, destination) = fitted_rect(fit, info.width, info.height, b);
                let sx = info.pixel_width / info.width;
                let sy = info.pixel_height / info.height;
                let rounded = !is_rect;
                if rounded {
                    dl.push_save();
                    dl.push_clip(b, radii, false);
                }
                let src_px = RectF64::new(source.min_x() * sx, source.min_y() * sy, source.w * sx, source.h * sy);
                let smooth = !n.kind.has_prop(Prop::Smoothing) || self.node_value(n, Prop::Smoothing).as_bool();
                dl.push_image(info.id, src_px, destination, smooth);
                if rounded {
                    dl.push_restore();
                }
            }
        }
    }

    fn box_shadows(&self, n: &SceneNode, r: RectF64, radii: [f64; 4], is_rect: bool, inset: bool, dl: &mut OwnedDisplayList) {
        let ss = self.visible_shadows(n);
        for &s in ss.iter().rev() {
            if s.inset == inset {
                if inset {
                    dl.push_inset_shadow(r, radii, is_rect, s);
                } else {
                    dl.push_shadow(r, radii, is_rect, s);
                }
            }
        }
    }

    fn begin_outline_shadow(&self, n: &SceneNode, dl: &mut OwnedDisplayList) -> bool {
        let ss = self.visible_shadows(n);
        let Some(&s) = ss.iter().find(|s| !s.inset) else {
            return false;
        };
        let bounds = self.own_extent(n);
        dl.push_begin_layer(bounds, 1.0, 0.0, &[], &[], Some(s), None, 0);
        true
    }

    fn stroke_under_fill(&self, n: &SceneNode) -> bool {
        n.kind.has_prop(Prop::StrokeFirst) && self.node_value(n, Prop::StrokeFirst).as_bool()
    }

    fn push_stroke_for(&self, n: &SceneNode, path: &[f64], dl: &mut OwnedDisplayList) {
        let width = self.node_value(n, Prop::LineWidth).as_number();
        let color = self.node_value(n, Prop::Stroke).as_color();
        if !(width > 0.0 && color.a > 0.0) {
            return;
        }
        let wobble = if n.kind.has_prop(Prop::Wobble) {
            self.node_value(n, Prop::Wobble).as_number()
        } else {
            0.0
        };
        let trimmed = self.trimmed_path(n, path);
        if wobble > 0.0 {
            let mut seed: u32 = 2_166_136_261;
            for ch in self.node_value(n, Prop::Key).as_str().chars() {
                seed = (seed ^ ((ch as u32) & 0xffff)).wrapping_mul(16_777_619);
            }
            dl.push_wobbly(&trimmed, color, width, wobble, seed as f64);
            return;
        }
        let cap = self.node_value(n, Prop::LineCap).as_choice();
        let join = self.node_value(n, Prop::LineJoin).as_choice();
        let dashes = self.node_value(n, Prop::LineDash);
        let dash_offset = self.node_value(n, Prop::LineDashOffset).as_number();
        dl.push_stroke_path(&trimmed, color, width, cap, join, 10.0, dashes.as_numbers(), dash_offset);
    }

    fn trimmed_path(&self, n: &SceneNode, path: &[f64]) -> Vec<f64> {
        let start = self.node_value(n, Prop::Start).as_number();
        let end = self.node_value(n, Prop::End).as_number();
        if !(start > 0.0 || end < 1.0) {
            return path.to_vec();
        }
        let pieces = flattened(path);
        let total: f64 = pieces.iter().map(Segment::length).sum();
        let from = total * start.min(end);
        let to = total * start.max(end);
        let mut out = Vec::new();
        let mut at = 0.0;
        let mut last: Option<(f64, f64)> = None;
        for p in pieces {
            let len = p.length();
            let a = at;
            let z = at + len;
            at = z;
            if !(z > from && a < to && len > 0.0) {
                continue;
            }
            let u0 = ((from - a) / len).max(0.0);
            let u1 = ((to - a) / len).min(1.0);
            let p0 = (p.ax + (p.bx - p.ax) * u0, p.ay + (p.by - p.ay) * u0);
            let p1 = (p.ax + (p.bx - p.ax) * u1, p.ay + (p.by - p.ay) * u1);
            if last != Some(p0) {
                out.push(PATH_VERB_MOVE);
                out.push(p0.0);
                out.push(p0.1);
            }
            out.push(PATH_VERB_LINE);
            out.push(p1.0);
            out.push(p1.1);
            last = Some(p1);
        }
        out
    }

    fn circle_paths(&self, n: &SceneNode, b: RectF64) -> (Vec<f64>, Vec<f64>) {
        let start = self.node_value(n, Prop::StartAngle).as_number();
        let end = self.node_value(n, Prop::EndAngle).as_number();
        let full = (end - start).abs() >= 360.0;
        let cx = b.mid_x();
        let cy = b.mid_y();
        let rx = b.w / 2.0;
        let ry = b.h / 2.0;
        if full {
            const KAPPA: f64 = 0.552_284_749_830_793_6; // 4 * (sqrt(2) - 1) / 3
            let kx = rx * KAPPA;
            let ky = ry * KAPPA;
            let cmds = vec![
                PATH_VERB_MOVE,
                cx + rx,
                cy,
                PATH_VERB_CUBIC,
                cx + rx,
                cy + ky,
                cx + kx,
                cy + ry,
                cx,
                cy + ry,
                PATH_VERB_CUBIC,
                cx - kx,
                cy + ry,
                cx - rx,
                cy + ky,
                cx - rx,
                cy,
                PATH_VERB_CUBIC,
                cx - rx,
                cy - ky,
                cx - kx,
                cy - ry,
                cx,
                cy - ry,
                PATH_VERB_CUBIC,
                cx + kx,
                cy - ry,
                cx + rx,
                cy - ky,
                cx + rx,
                cy,
                PATH_VERB_CLOSE,
            ];
            return (cmds.clone(), cmds);
        }

        let start_rad = start * PI / 180.0;
        let end_rad = end * PI / 180.0;
        let dt = end_rad - start_rad;
        let segs = ((dt.abs() / (PI / 2.0)).ceil() as usize).max(1);
        let step = dt / (segs as f64);
        let alpha = (4.0 / 3.0) * (step / 4.0).tan();

        let sx = cx + rx * start_rad.cos();
        let sy = cy + ry * start_rad.sin();

        let mut fill_path = Vec::with_capacity(6 + segs * 7 + 1);
        let mut outline = Vec::with_capacity(3 + segs * 7);
        fill_path.extend_from_slice(&[PATH_VERB_MOVE, cx, cy, PATH_VERB_LINE, sx, sy]);
        outline.extend_from_slice(&[PATH_VERB_MOVE, sx, sy]);

        for k in 0..segs {
            let a0 = start_rad + (k as f64) * step;
            let a1 = if k + 1 == segs { end_rad } else { start_rad + ((k + 1) as f64) * step };
            let (s0, c0) = a0.sin_cos();
            let (s1, c1) = a1.sin_cos();
            let c1x = cx + rx * (c0 - alpha * s0);
            let c1y = cy + ry * (s0 + alpha * c0);
            let c2x = cx + rx * (c1 + alpha * s1);
            let c2y = cy + ry * (s1 - alpha * c1);
            let ex = cx + rx * c1;
            let ey = cy + ry * s1;
            let cubic = [PATH_VERB_CUBIC, c1x, c1y, c2x, c2y, ex, ey];
            fill_path.extend_from_slice(&cubic);
            outline.extend_from_slice(&cubic);
        }
        fill_path.push(PATH_VERB_CLOSE);
        (fill_path, outline)
    }

    fn draw_text(&self, root_id: usize, n: &SceneNode, b: RectF64, look: &str, dl: &mut OwnedDisplayList) {
        let Some(t) = self.call_query_text_cb(root_id) else {
            return;
        };
        if t.character_starts.is_empty() {
            return;
        }
        struct SpanStyle {
            paints: Vec<StylePaint>,
            opacity: f64,
            baseline_shift: f64,
            decoration: choice::TextDecoration,
            highlight: UIColor,
            highlight_padding: [f64; 4],
            highlight_radius: f64,
        }
        let styles: Vec<SpanStyle> = t
            .piece_nodes
            .iter()
            .map(|&piece_id| {
                let mut span_opacity = 1.0;
                let mut cur = piece_id;
                while cur != 0 && cur != root_id {
                    let Some(cur_node) = self.node(cur) else {
                        break;
                    };
                    span_opacity *= self.node_value(cur_node, Prop::Opacity).as_number();
                    cur = cur_node.parent;
                }
                let piece_node = self.node(piece_id);
                let fill = piece_node.map_or(ScenePaint::Color(UIColor::TRANSPARENT), |pn| {
                    self.node_value(pn, Prop::Fill).as_paint().given(look)
                });
                let paints: Vec<StylePaint> = if let ScenePaint::Color(c) = fill {
                    if c.a > 0.0 {
                        vec![StylePaint::Color(v_gfx::style::css::Color::new(c.r, c.g, c.b, c.a))]
                    } else {
                        Vec::new()
                    }
                } else {
                    fill.bottom_up().into_iter().filter(|p| !p.is_clear()).map(|p| p.resolved(b)).collect()
                };
                SpanStyle {
                    paints,
                    opacity: span_opacity,
                    baseline_shift: piece_node.map_or(0.0, |pn| self.node_value(pn, Prop::BaselineShift).as_number()),
                    decoration: piece_node
                        .and_then(|pn| choice::TextDecoration::from_i32(self.node_value(pn, Prop::TextDecoration).as_choice()))
                        .unwrap_or(choice::TextDecoration::None),
                    highlight: piece_node.map_or(UIColor::TRANSPARENT, |pn| self.node_value(pn, Prop::Highlight).as_color()),
                    highlight_padding: piece_node.map_or([2.0, 6.0, 2.0, 6.0], |pn| self.node_value(pn, Prop::HighlightPadding).as_edges()),
                    highlight_radius: piece_node.map_or(6.0, |pn| self.node_value(pn, Prop::HighlightRadius).as_number()),
                }
            })
            .collect();

        if !styles.iter().any(|s| s.opacity > 0.0 && (!s.paints.is_empty() || s.highlight.a > 0.0)) {
            return;
        }
        let align = choice::TextAlign::from_i32(self.node_value(n, Prop::TextAlign).as_choice()).unwrap_or(choice::TextAlign::Left);
        let reveal = self.node_value(n, Prop::Reveal).as_number();
        let starts = &t.character_starts;
        let whole = if reveal <= 0.0 { 0 } else { (reveal as usize).min(starts.len() - 1) };
        let shown_end = starts[whole];
        let part_end = if whole + 1 < starts.len() { starts[whole + 1] } else { shown_end };
        let part = reveal - (whole as f64);

        let line_dx = |line_w: f64| -> f64 {
            match align {
                choice::TextAlign::Left | choice::TextAlign::Start => 0.0,
                choice::TextAlign::Center => (b.w - line_w) / 2.0,
                choice::TextAlign::Right | choice::TextAlign::End => b.w - line_w,
            }
        };

        // Pass 1: inline highlight pills behind text.
        if styles.iter().any(|s| s.opacity > 0.0 && s.highlight.a > 0.0) {
            for line in &t.lines {
                let dx = line_dx(line.width);
                let mut active_piece: Option<usize> = None;
                let mut min_x = f64::MAX;
                let mut max_x = -f64::MAX;
                let mut ascent = 0.0f64;
                let mut descent = 0.0f64;
                let mut has_shown = false;
                let mut has_fading = false;

                let flush_highlight = |active_piece: &mut Option<usize>,
                                       min_x: f64,
                                       max_x: f64,
                                       ascent: f64,
                                       descent: f64,
                                       has_shown: bool,
                                       has_fading: bool,
                                       dl: &mut OwnedDisplayList| {
                    let Some(piece) = *active_piece else {
                        return;
                    };
                    *active_piece = None;
                    if !(max_x > min_x && (has_shown || has_fading)) {
                        return;
                    }
                    let style = &styles[piece];
                    let base_y = b.min_y() + line.top + line.baseline - style.baseline_shift;
                    let pad = style.highlight_padding;
                    let rect = RectF64::new(
                        min_x - pad[3],
                        (base_y - ascent) - pad[0],
                        (max_x - min_x) + pad[3] + pad[1],
                        (ascent + descent) + pad[0] + pad[2],
                    );
                    let limit = rect.w.min(rect.h) / 2.0;
                    let r = style.highlight_radius.max(0.0).min(limit);
                    let radii = [r, r, r, r];
                    let factor = style.opacity * if has_shown { 1.0 } else { part };
                    let hl = style.highlight;
                    let color = if factor < 1.0 {
                        v_gfx::style::css::Color::new(hl.r, hl.g, hl.b, hl.a * factor)
                    } else {
                        v_gfx::style::css::Color::new(hl.r, hl.g, hl.b, hl.a)
                    };
                    dl.push_fill(rect, radii, !(r > 0.0), &StylePaint::Color(color));
                };

                for run in &line.runs {
                    if run.piece >= styles.len() {
                        flush_highlight(&mut active_piece, min_x, max_x, ascent, descent, has_shown, has_fading, dl);
                        continue;
                    }
                    let style = &styles[run.piece];
                    if !(style.opacity > 0.0 && style.highlight.a > 0.0) {
                        flush_highlight(&mut active_piece, min_x, max_x, ascent, descent, has_shown, has_fading, dl);
                        continue;
                    }
                    if active_piece != Some(run.piece) {
                        flush_highlight(&mut active_piece, min_x, max_x, ascent, descent, has_shown, has_fading, dl);
                        active_piece = Some(run.piece);
                        min_x = f64::MAX;
                        max_x = -f64::MAX;
                        ascent = 0.0;
                        descent = 0.0;
                        has_shown = false;
                        has_fading = false;
                    }
                    for k in 0..run.glyphs.len() {
                        let idx = run.indices[k];
                        let is_shown = idx < shown_end;
                        let is_fading = !is_shown && idx < part_end && part > 0.0;
                        if !(is_shown || is_fading) {
                            continue;
                        }
                        let gx = b.min_x() + dx + run.pos_x[k];
                        min_x = min_x.min(gx);
                        max_x = max_x.max(gx + run.advances[k]);
                        if is_shown {
                            has_shown = true;
                        } else {
                            has_fading = true;
                        }
                    }
                    if has_shown || has_fading {
                        ascent = ascent.max(run.font_ascent);
                        descent = descent.max(run.font_descent);
                    }
                }
                flush_highlight(&mut active_piece, min_x, max_x, ascent, descent, has_shown, has_fading, dl);
            }
        }

        // Pass 2: glyphs and underline / line-through decorations.
        for line in &t.lines {
            let dx = line_dx(line.width);
            for run in &line.runs {
                if run.piece >= styles.len() {
                    continue;
                }
                let style = &styles[run.piece];
                if !(style.opacity > 0.0 && !style.paints.is_empty()) {
                    continue;
                }
                let shift_y = style.baseline_shift;
                let mut shown_g: Vec<u16> = Vec::new();
                let mut shown_pos: Vec<f64> = Vec::new();
                let mut fading_g: Vec<u16> = Vec::new();
                let mut fading_pos: Vec<f64> = Vec::new();
                let mut shown_min_x = f64::MAX;
                let mut shown_max_x = -f64::MAX;
                let mut fading_min_x = f64::MAX;
                let mut fading_max_x = -f64::MAX;

                for k in 0..run.glyphs.len() {
                    let gx = b.min_x() + dx + run.pos_x[k];
                    let gy = if shift_y == 0.0 {
                        b.min_y() + run.pos_y[k]
                    } else {
                        b.min_y() + run.pos_y[k] - shift_y
                    };
                    let idx = run.indices[k];
                    if idx < shown_end {
                        if shown_g.is_empty() {
                            let rem = run.glyphs.len() - k;
                            shown_g.reserve(rem);
                            shown_pos.reserve(rem * 2);
                        }
                        shown_g.push(run.glyphs[k]);
                        shown_pos.push(gx);
                        shown_pos.push(gy);
                        if style.decoration != choice::TextDecoration::None {
                            shown_min_x = shown_min_x.min(gx);
                            shown_max_x = shown_max_x.max(gx + run.advances[k]);
                        }
                    } else if idx < part_end && part > 0.0 {
                        fading_g.push(run.glyphs[k]);
                        fading_pos.push(gx);
                        fading_pos.push(gy);
                        if style.decoration != choice::TextDecoration::None {
                            fading_min_x = fading_min_x.min(gx);
                            fading_max_x = fading_max_x.max(gx + run.advances[k]);
                        }
                    }
                }
                for paint in &style.paints {
                    let effective = if style.opacity < 1.0 {
                        paint_with_alpha(paint, style.opacity)
                    } else {
                        paint.clone()
                    };
                    if !shown_g.is_empty() {
                        dl.push_glyphs(run.font_ptr, &shown_g, &shown_pos, &effective);
                    }
                    if !fading_g.is_empty() {
                        let fade_paint = paint_with_alpha(paint, part * style.opacity);
                        dl.push_glyphs(run.font_ptr, &fading_g, &fading_pos, &fade_paint);
                    }
                }
                if style.decoration != choice::TextDecoration::None && (shown_max_x > shown_min_x || fading_max_x > fading_min_x) {
                    let thickness = run.font_underline_thickness.max(1.0);
                    let base_y = b.min_y() + line.top + line.baseline - shift_y;
                    let line_y = match style.decoration {
                        choice::TextDecoration::None => base_y,
                        choice::TextDecoration::Underline => {
                            base_y
                                + if run.font_underline_pos != 0.0 {
                                    -run.font_underline_pos
                                } else {
                                    (run.font_descent * 0.45).max(2.0)
                                }
                        }
                        choice::TextDecoration::LineThrough => {
                            base_y
                                - if run.font_x_height > 0.0 {
                                    run.font_x_height * 0.5
                                } else {
                                    run.font_ascent * 0.35
                                }
                        }
                    };
                    for paint in &style.paints {
                        if shown_max_x > shown_min_x {
                            let rect = RectF64::new(shown_min_x, line_y - thickness / 2.0, shown_max_x - shown_min_x, thickness);
                            let effective = if style.opacity < 1.0 {
                                paint_with_alpha(paint, style.opacity)
                            } else {
                                paint.clone()
                            };
                            dl.push_fill(rect, [0.0; 4], true, &effective);
                        }
                        if fading_max_x > fading_min_x {
                            let rect = RectF64::new(fading_min_x, line_y - thickness / 2.0, fading_max_x - fading_min_x, thickness);
                            let fade_paint = paint_with_alpha(paint, part * style.opacity);
                            dl.push_fill(rect, [0.0; 4], true, &fade_paint);
                        }
                    }
                }
            }
        }
    }
}

// ---- Path geometry helpers ----

/// Tight bounding box of a `PathVerb` command buffer matching `CGPath.boundingBoxOfPath`.
pub fn path_tight_bounds(cmds: &[f64]) -> RectF64 {
    let mut min_x = f64::INFINITY;
    let mut min_y = f64::INFINITY;
    let mut max_x = f64::NEG_INFINITY;
    let mut max_y = f64::NEG_INFINITY;
    let mut has_pt = false;
    let mut cur = (0.0, 0.0);
    let mut start = (0.0, 0.0);

    let expand_x = |x: f64, min_x: &mut f64, max_x: &mut f64| {
        if x < *min_x {
            *min_x = x;
        }
        if x > *max_x {
            *max_x = x;
        }
    };
    let expand_y = |y: f64, min_y: &mut f64, max_y: &mut f64| {
        if y < *min_y {
            *min_y = y;
        }
        if y > *max_y {
            *max_y = y;
        }
    };

    let quad_extrema = |p0: f64, c: f64, p1: f64, lo: &mut f64, hi: &mut f64| {
        let denom = p0 - 2.0 * c + p1;
        if denom.abs() > 1e-12 {
            let t = (p0 - c) / denom;
            if t > 0.0 && t < 1.0 {
                let u = 1.0 - t;
                let v = u * u * p0 + 2.0 * u * t * c + t * t * p1;
                if v < *lo {
                    *lo = v;
                }
                if v > *hi {
                    *hi = v;
                }
            }
        }
    };

    let cubic_extrema = |p0: f64, p1: f64, p2: f64, p3: f64, lo: &mut f64, hi: &mut f64| {
        let a = -p0 + 3.0 * p1 - 3.0 * p2 + p3;
        let b = 2.0 * (p0 - 2.0 * p1 + p2);
        let c = p1 - p0;
        let mut eval = |t: f64| {
            if t > 0.0 && t < 1.0 {
                let u = 1.0 - t;
                let v = u * u * u * p0 + 3.0 * u * u * t * p1 + 3.0 * u * t * t * p2 + t * t * t * p3;
                if v < *lo {
                    *lo = v;
                }
                if v > *hi {
                    *hi = v;
                }
            }
        };
        if a.abs() < 1e-12 {
            if b.abs() > 1e-12 {
                eval(-c / b);
            }
        } else {
            let disc = b * b - 4.0 * a * c;
            if disc >= 0.0 {
                let s = disc.sqrt();
                eval((-b + s) / (2.0 * a));
                eval((-b - s) / (2.0 * a));
            }
        }
    };

    let mut i = 0;
    while i < cmds.len() {
        let verb = cmds[i];
        if verb == PATH_VERB_MOVE && i + 2 < cmds.len() {
            let x = cmds[i + 1];
            let y = cmds[i + 2];
            cur = (x, y);
            start = cur;
            has_pt = true;
            expand_x(x, &mut min_x, &mut max_x);
            expand_y(y, &mut min_y, &mut max_y);
            i += 3;
        } else if verb == PATH_VERB_LINE && i + 2 < cmds.len() {
            let x = cmds[i + 1];
            let y = cmds[i + 2];
            cur = (x, y);
            has_pt = true;
            expand_x(x, &mut min_x, &mut max_x);
            expand_y(y, &mut min_y, &mut max_y);
            i += 3;
        } else if verb == PATH_VERB_QUAD && i + 4 < cmds.len() {
            let cx = cmds[i + 1];
            let cy = cmds[i + 2];
            let x = cmds[i + 3];
            let y = cmds[i + 4];
            has_pt = true;
            quad_extrema(cur.0, cx, x, &mut min_x, &mut max_x);
            quad_extrema(cur.1, cy, y, &mut min_y, &mut max_y);
            expand_x(x, &mut min_x, &mut max_x);
            expand_y(y, &mut min_y, &mut max_y);
            cur = (x, y);
            i += 5;
        } else if verb == PATH_VERB_CUBIC && i + 6 < cmds.len() {
            let c1x = cmds[i + 1];
            let c1y = cmds[i + 2];
            let c2x = cmds[i + 3];
            let c2y = cmds[i + 4];
            let x = cmds[i + 5];
            let y = cmds[i + 6];
            has_pt = true;
            cubic_extrema(cur.0, c1x, c2x, x, &mut min_x, &mut max_x);
            cubic_extrema(cur.1, c1y, c2y, y, &mut min_y, &mut max_y);
            expand_x(x, &mut min_x, &mut max_x);
            expand_y(y, &mut min_y, &mut max_y);
            cur = (x, y);
            i += 7;
        } else if verb == PATH_VERB_CLOSE {
            cur = start;
            i += 1;
        } else {
            break;
        }
    }
    if !has_pt {
        RectF64::ZERO
    } else {
        RectF64::new(min_x, min_y, max_x - min_x, max_y - min_y)
    }
}

pub fn rounded_path(b: RectF64, radii: [f64; 4], is_rect: bool) -> Vec<f64> {
    if is_rect {
        return vec![
            PATH_VERB_MOVE,
            b.min_x(),
            b.min_y(),
            PATH_VERB_LINE,
            b.max_x(),
            b.min_y(),
            PATH_VERB_LINE,
            b.max_x(),
            b.max_y(),
            PATH_VERB_LINE,
            b.min_x(),
            b.max_y(),
            PATH_VERB_CLOSE,
        ];
    }
    const KAPPA: f64 = 0.552_284_749_830_793_6;
    let [tl, tr, br, bl] = radii;
    let min_x = b.min_x();
    let max_x = b.max_x();
    let min_y = b.min_y();
    let max_y = b.max_y();
    let mut cmds = Vec::with_capacity(42);
    cmds.extend_from_slice(&[PATH_VERB_MOVE, min_x + tl, min_y]);
    cmds.extend_from_slice(&[PATH_VERB_LINE, max_x - tr, min_y]);
    if tr > 0.0 {
        let k = tr * KAPPA;
        cmds.extend_from_slice(&[PATH_VERB_CUBIC, max_x - tr + k, min_y, max_x, min_y + tr - k, max_x, min_y + tr]);
    }
    cmds.extend_from_slice(&[PATH_VERB_LINE, max_x, max_y - br]);
    if br > 0.0 {
        let k = br * KAPPA;
        cmds.extend_from_slice(&[PATH_VERB_CUBIC, max_x, max_y - br + k, max_x - br + k, max_y, max_x - br, max_y]);
    }
    cmds.extend_from_slice(&[PATH_VERB_LINE, min_x + bl, max_y]);
    if bl > 0.0 {
        let k = bl * KAPPA;
        cmds.extend_from_slice(&[PATH_VERB_CUBIC, min_x + bl - k, max_y, min_x, max_y - bl + k, min_x, max_y - bl]);
    }
    cmds.extend_from_slice(&[PATH_VERB_LINE, min_x, min_y + tl]);
    if tl > 0.0 {
        let k = tl * KAPPA;
        cmds.extend_from_slice(&[PATH_VERB_CUBIC, min_x, min_y + tl - k, min_x + tl - k, min_y, min_x + tl, min_y]);
    }
    cmds.push(PATH_VERB_CLOSE);
    cmds
}

#[derive(Debug, Clone, Copy)]
struct Segment {
    ax: f64,
    ay: f64,
    bx: f64,
    by: f64,
}

impl Segment {
    #[inline]
    fn length(&self) -> f64 {
        (self.bx - self.ax).hypot(self.by - self.ay)
    }
}

fn flattened(cmds: &[f64]) -> Vec<Segment> {
    let mut out = Vec::new();
    let mut pos = (0.0, 0.0);
    let mut start = (0.0, 0.0);
    let mut i = 0;
    while i < cmds.len() {
        let verb = cmds[i];
        if verb == PATH_VERB_MOVE && i + 2 < cmds.len() {
            pos = (cmds[i + 1], cmds[i + 2]);
            start = pos;
            i += 3;
        } else if verb == PATH_VERB_LINE && i + 2 < cmds.len() {
            let to = (cmds[i + 1], cmds[i + 2]);
            out.push(Segment {
                ax: pos.0,
                ay: pos.1,
                bx: to.0,
                by: to.1,
            });
            pos = to;
            i += 3;
        } else if verb == PATH_VERB_QUAD && i + 4 < cmds.len() {
            let p0 = pos;
            let cx = cmds[i + 1];
            let cy = cmds[i + 2];
            let p1 = (cmds[i + 3], cmds[i + 4]);
            for k in 1..=24 {
                let t = (k as f64) / 24.0;
                let u = 1.0 - t;
                let to = (u * u * p0.0 + 2.0 * u * t * cx + t * t * p1.0, u * u * p0.1 + 2.0 * u * t * cy + t * t * p1.1);
                out.push(Segment {
                    ax: pos.0,
                    ay: pos.1,
                    bx: to.0,
                    by: to.1,
                });
                pos = to;
            }
            i += 5;
        } else if verb == PATH_VERB_CUBIC && i + 6 < cmds.len() {
            let p0 = pos;
            let c1 = (cmds[i + 1], cmds[i + 2]);
            let c2 = (cmds[i + 3], cmds[i + 4]);
            let p1 = (cmds[i + 5], cmds[i + 6]);
            for k in 1..=32 {
                let t = (k as f64) / 32.0;
                let u = 1.0 - t;
                let x = u * u * u * p0.0 + 3.0 * u * u * t * c1.0 + 3.0 * u * t * t * c2.0 + t * t * t * p1.0;
                let y = u * u * u * p0.1 + 3.0 * u * u * t * c1.1 + 3.0 * u * t * t * c2.1 + t * t * t * p1.1;
                out.push(Segment {
                    ax: pos.0,
                    ay: pos.1,
                    bx: x,
                    by: y,
                });
                pos = (x, y);
            }
            i += 7;
        } else if verb == PATH_VERB_CLOSE {
            out.push(Segment {
                ax: pos.0,
                ay: pos.1,
                bx: start.0,
                by: start.1,
            });
            pos = start;
            i += 1;
        } else {
            break;
        }
    }
    out
}

fn push_arrow(tip_x: f64, tip_y: f64, from_x: f64, from_y: f64, size: f64, color: UIColor, dl: &mut OwnedDisplayList) {
    let a = (tip_y - from_y).atan2(tip_x - from_x);
    let cmds = [
        PATH_VERB_MOVE,
        tip_x,
        tip_y,
        PATH_VERB_LINE,
        tip_x - size * (a - 0.45).cos(),
        tip_y - size * (a - 0.45).sin(),
        PATH_VERB_LINE,
        tip_x - size * (a + 0.45).cos(),
        tip_y - size * (a + 0.45).sin(),
        PATH_VERB_CLOSE,
    ];
    let paint = StylePaint::Color(v_gfx::style::css::Color::new(color.r, color.g, color.b, color.a));
    dl.push_fill_path(&cmds, &paint);
}

#[derive(Default)]
struct FilterPass {
    blur: f64,
    matrices: Vec<[f64; 20]>,
}

fn filter_passes(doc: &SceneDocument, n: &SceneNode) -> Vec<FilterPass> {
    if !n.kind.has_prop(Prop::Filters) {
        return Vec::new();
    }
    let val = doc.node_value(n, Prop::Filters);
    let filters = val.as_filters();
    if filters.is_empty() {
        return Vec::new();
    }
    let mut passes: Vec<FilterPass> = Vec::new();
    for &filter in filters {
        if filter.value == filter.kind.neutral() {
            continue;
        }
        if filter.kind == SceneFilterKind::Blur {
            passes.push(FilterPass {
                blur: filter.value,
                matrices: Vec::new(),
            });
        } else if let Some(m) = color_filter_matrix(filter.kind, filter.value) {
            if passes.is_empty() {
                passes.push(FilterPass::default());
            }
            passes.last_mut().unwrap().matrices.push(m);
        }
    }
    passes
}

fn paint_with_alpha(paint: &StylePaint, factor: f64) -> StylePaint {
    match paint {
        StylePaint::Color(c) => StylePaint::Color(v_gfx::style::css::Color::new(c.r, c.g, c.b, c.a * factor)),
        StylePaint::Linear { start, end, stops } => StylePaint::Linear {
            start: *start,
            end: *end,
            stops: stops
                .iter()
                .map(|s| v_gfx::style::paint::Stop {
                    offset: s.offset,
                    color: v_gfx::style::css::Color::new(s.color.r, s.color.g, s.color.b, s.color.a * factor),
                })
                .collect(),
        },
        StylePaint::Radial { center, radius, stops } => StylePaint::Radial {
            center: *center,
            radius: *radius,
            stops: stops
                .iter()
                .map(|s| v_gfx::style::paint::Stop {
                    offset: s.offset,
                    color: v_gfx::style::css::Color::new(s.color.r, s.color.g, s.color.b, s.color.a * factor),
                })
                .collect(),
        },
    }
}

fn fill_display(paint: &ScenePaint, rect: Option<(RectF64, [f64; 4], bool)>, path: Option<&[f64]>, box_rect: RectF64, dl: &mut OwnedDisplayList) {
    if paint.is_clear() {
        return;
    }
    if let ScenePaint::Layers(_) = paint {
        for p in paint.bottom_up() {
            fill_display(&p, rect, path, box_rect, dl);
        }
        return;
    }
    if let ScenePaint::Tile(size, inner) = paint {
        let tile_paint = inner.resolved(RectF64::new(0.0, 0.0, size.0, size.1));
        if let Some((clip_rect, radii, is_rect)) = rect {
            dl.push_pattern(box_rect, clip_rect, radii, is_rect, *size, (box_rect.x, box_rect.y), &tile_paint);
        } else if let Some(p) = path {
            dl.push_save();
            dl.push_clip_path(p);
            dl.push_pattern(box_rect, box_rect, [0.0; 4], true, *size, (box_rect.x, box_rect.y), &tile_paint);
            dl.push_restore();
        }
        return;
    }
    if let ScenePaint::Hand(h) = paint {
        if let Some(p) = path {
            dl.push_hand(p, *h, box_rect);
        } else if let Some((r, radii, is_rect)) = rect {
            let rp = rounded_path(r, radii, is_rect);
            dl.push_hand(&rp, *h, box_rect);
        }
        return;
    }
    let resolved = paint.resolved(box_rect);
    if let Some((r, radii, is_rect)) = rect {
        dl.push_fill(r, radii, is_rect, &resolved);
    } else if let Some(p) = path {
        dl.push_fill_path(p, &resolved);
    }
}

// ---- Display list flat storage & C ABI types ----

#[repr(u8)]
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum DisplayItemTag {
    Save = 0,
    Restore = 1,
    Transform = 2,
    Opacity = 3,
    Clip = 4,
    ClipPath = 5,
    Fill = 6,
    Shadow = 7,
    InsetShadow = 8,
    Pattern = 9,
    Glyphs = 10,
    Path = 11,
    Image = 12,
    Canvas = 13,
    Drawing = 14,
    Hand = 15,
    Wobbly = 16,
    BeginLayer = 17,
    EndLayer = 18,
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayStopC {
    pub offset: f64,
    pub r: f64,
    pub g: f64,
    pub b: f64,
    pub a: f64,
}

/// `tag`: 0 = Color, 1 = Linear, 2 = Radial.
#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayPaintC {
    pub tag: u8,
    pub a: f64,
    pub b: f64,
    pub c: f64,
    pub d: f64,
    pub stops_start: usize,
    pub stops_len: usize,
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayShadowC {
    pub x: f64,
    pub y: f64,
    pub blur: f64,
    pub spread: f64,
    pub r: f64,
    pub g: f64,
    pub b: f64,
    pub a: f64,
    pub inset: bool,
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayStrokeC {
    pub paint_idx: usize,
    pub width: f64,
    pub cap: i32,
    pub join: i32,
    pub miter_limit: f64,
    pub dashes_start: usize,
    pub dashes_len: usize,
    pub dash_offset: f64,
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayHandC {
    pub kind: i32,
    pub nums: [f64; 12],
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayLayerC {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    pub opacity: f64,
    pub blur: f64,
    pub masks_start: usize,
    pub masks_len: usize,
    pub filters_start: usize,
    pub filters_len: usize,
    pub has_drop_shadow: bool,
    pub drop_shadow: DisplayShadowC,
    pub has_warp: bool,
    pub warp: [f64; 9],
    pub blend: i32,
}

#[repr(C)]
#[derive(Clone, Copy)]
pub struct DisplayItemC {
    pub tag: u8,
    pub flag: bool,
    pub index: isize,
    pub index2: isize,
    pub start: usize,
    pub len: usize,
    pub ptr: *const c_void,
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
    pub x2: f64,
    pub y2: f64,
    pub w2: f64,
    pub h2: f64,
    pub d4: [f64; 4],
    pub a: f64,
    pub b: f64,
    pub c: f64,
    pub d: f64,
    pub e: f64,
    pub f: f64,
}

impl Default for DisplayItemC {
    fn default() -> Self {
        Self {
            tag: 0,
            flag: false,
            index: -1,
            index2: -1,
            start: 0,
            len: 0,
            ptr: std::ptr::null(),
            x: 0.0,
            y: 0.0,
            w: 0.0,
            h: 0.0,
            x2: 0.0,
            y2: 0.0,
            w2: 0.0,
            h2: 0.0,
            d4: [0.0; 4],
            a: 0.0,
            b: 0.0,
            c: 0.0,
            d: 0.0,
            e: 0.0,
            f: 0.0,
        }
    }
}

pub struct OwnedDisplayList {
    pub items: Vec<DisplayItemC>,
    pub paints: Vec<DisplayPaintC>,
    pub stops: Vec<DisplayStopC>,
    pub shadows: Vec<DisplayShadowC>,
    pub strokes: Vec<DisplayStrokeC>,
    pub dashes: Vec<f64>,
    pub hands: Vec<DisplayHandC>,
    pub layers: Vec<DisplayLayerC>,
    pub layer_masks: Vec<usize>,
    pub layer_filters: Vec<f64>,
    pub path_cmds: Vec<f64>,
    pub glyphs: Vec<u16>,
    pub glyph_pos: Vec<f64>,
    pub utf8: Vec<u8>,
}

impl OwnedDisplayList {
    pub fn with_capacity(node_count: usize) -> Self {
        Self {
            items: Vec::with_capacity((node_count * 4).clamp(16, 16384)),
            paints: Vec::new(),
            stops: Vec::new(),
            shadows: Vec::new(),
            strokes: Vec::new(),
            dashes: Vec::new(),
            hands: Vec::new(),
            layers: Vec::new(),
            layer_masks: Vec::new(),
            layer_filters: Vec::new(),
            path_cmds: Vec::new(),
            glyphs: Vec::new(),
            glyph_pos: Vec::new(),
            utf8: Vec::new(),
        }
    }

    fn push_paint(&mut self, p: &StylePaint) -> usize {
        let idx = self.paints.len();
        match p {
            StylePaint::Color(c) => self.paints.push(DisplayPaintC {
                tag: 0,
                a: c.r,
                b: c.g,
                c: c.b,
                d: c.a,
                stops_start: 0,
                stops_len: 0,
            }),
            StylePaint::Linear { start, end, stops } => {
                let s0 = self.stops.len();
                for s in stops {
                    self.stops.push(DisplayStopC {
                        offset: s.offset,
                        r: s.color.r,
                        g: s.color.g,
                        b: s.color.b,
                        a: s.color.a,
                    });
                }
                self.paints.push(DisplayPaintC {
                    tag: 1,
                    a: start.0,
                    b: start.1,
                    c: end.0,
                    d: end.1,
                    stops_start: s0,
                    stops_len: stops.len(),
                });
            }
            StylePaint::Radial { center, radius, stops } => {
                let s0 = self.stops.len();
                for s in stops {
                    self.stops.push(DisplayStopC {
                        offset: s.offset,
                        r: s.color.r,
                        g: s.color.g,
                        b: s.color.b,
                        a: s.color.a,
                    });
                }
                self.paints.push(DisplayPaintC {
                    tag: 2,
                    a: center.0,
                    b: center.1,
                    c: radius.0,
                    d: radius.1,
                    stops_start: s0,
                    stops_len: stops.len(),
                });
            }
        }
        idx
    }

    fn push_save(&mut self) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Save as u8,
            ..Default::default()
        });
    }

    fn push_restore(&mut self) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Restore as u8,
            ..Default::default()
        });
    }

    fn push_transform(&mut self, t: Affine2D) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Transform as u8,
            a: t.a,
            b: t.b,
            c: t.c,
            d: t.d,
            e: t.tx,
            f: t.ty,
            ..Default::default()
        });
    }

    fn push_opacity(&mut self, opacity: f64) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Opacity as u8,
            a: opacity,
            ..Default::default()
        });
    }

    fn push_clip(&mut self, r: RectF64, radii: [f64; 4], is_rect: bool) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Clip as u8,
            flag: is_rect,
            x: r.x,
            y: r.y,
            w: r.w,
            h: r.h,
            d4: radii,
            ..Default::default()
        });
    }

    fn push_clip_path(&mut self, cmds: &[f64]) {
        let start = self.path_cmds.len();
        self.path_cmds.extend_from_slice(cmds);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::ClipPath as u8,
            start,
            len: cmds.len(),
            ..Default::default()
        });
    }

    fn push_fill(&mut self, r: RectF64, radii: [f64; 4], is_rect: bool, paint: &StylePaint) {
        let paint_idx = self.push_paint(paint) as isize;
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Fill as u8,
            flag: is_rect,
            index: paint_idx,
            x: r.x,
            y: r.y,
            w: r.w,
            h: r.h,
            d4: radii,
            ..Default::default()
        });
    }

    fn push_shadow(&mut self, r: RectF64, radii: [f64; 4], is_rect: bool, s: UIShadow) {
        let s_idx = self.shadows.len() as isize;
        self.shadows.push(DisplayShadowC {
            x: s.x,
            y: s.y,
            blur: s.blur,
            spread: s.spread,
            r: s.color.r,
            g: s.color.g,
            b: s.color.b,
            a: s.color.a,
            inset: s.inset,
        });
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Shadow as u8,
            flag: is_rect,
            index: s_idx,
            x: r.x,
            y: r.y,
            w: r.w,
            h: r.h,
            d4: radii,
            ..Default::default()
        });
    }

    fn push_inset_shadow(&mut self, r: RectF64, radii: [f64; 4], is_rect: bool, s: UIShadow) {
        let s_idx = self.shadows.len() as isize;
        self.shadows.push(DisplayShadowC {
            x: s.x,
            y: s.y,
            blur: s.blur,
            spread: s.spread,
            r: s.color.r,
            g: s.color.g,
            b: s.color.b,
            a: s.color.a,
            inset: s.inset,
        });
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::InsetShadow as u8,
            flag: is_rect,
            index: s_idx,
            x: r.x,
            y: r.y,
            w: r.w,
            h: r.h,
            d4: radii,
            ..Default::default()
        });
    }

    fn push_pattern(&mut self, area: RectF64, clip: RectF64, radii: [f64; 4], is_rect: bool, tile: (f64, f64), origin: (f64, f64), paint: &StylePaint) {
        let paint_idx = self.push_paint(paint) as isize;
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Pattern as u8,
            flag: is_rect,
            index: paint_idx,
            x: clip.x,
            y: clip.y,
            w: clip.w,
            h: clip.h,
            x2: area.x,
            y2: area.y,
            w2: area.w,
            h2: area.h,
            d4: radii,
            a: tile.0,
            b: tile.1,
            c: origin.0,
            d: origin.1,
            ..Default::default()
        });
    }

    fn push_glyphs(&mut self, font_ptr: usize, glyphs: &[u16], positions: &[f64], paint: &StylePaint) {
        let paint_idx = self.push_paint(paint) as isize;
        let start = self.glyphs.len();
        self.glyphs.extend_from_slice(glyphs);
        self.glyph_pos.extend_from_slice(positions);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Glyphs as u8,
            index: paint_idx,
            start,
            len: glyphs.len(),
            ptr: font_ptr as *const c_void,
            ..Default::default()
        });
    }

    fn push_fill_path(&mut self, cmds: &[f64], paint: &StylePaint) {
        let paint_idx = self.push_paint(paint) as isize;
        let start = self.path_cmds.len();
        self.path_cmds.extend_from_slice(cmds);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Path as u8,
            flag: false,
            index: paint_idx,
            index2: -1,
            start,
            len: cmds.len(),
            ..Default::default()
        });
    }

    #[allow(clippy::too_many_arguments)]
    fn push_stroke_path(&mut self, cmds: &[f64], color: UIColor, width: f64, cap: i32, join: i32, miter_limit: f64, dashes: &[f64], dash_offset: f64) {
        let paint_idx = self.push_paint(&StylePaint::Color(v_gfx::style::css::Color::new(color.r, color.g, color.b, color.a)));
        let dashes_start = self.dashes.len();
        self.dashes.extend_from_slice(dashes);
        let stroke_idx = self.strokes.len() as isize;
        self.strokes.push(DisplayStrokeC {
            paint_idx,
            width,
            cap,
            join,
            miter_limit,
            dashes_start,
            dashes_len: dashes.len(),
            dash_offset,
        });
        let start = self.path_cmds.len();
        self.path_cmds.extend_from_slice(cmds);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Path as u8,
            flag: false,
            index: -1,
            index2: stroke_idx,
            start,
            len: cmds.len(),
            ..Default::default()
        });
    }

    fn push_image(&mut self, id: isize, src: RectF64, dst: RectF64, smooth: bool) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Image as u8,
            flag: smooth,
            index: id,
            x: src.x,
            y: src.y,
            w: src.w,
            h: src.h,
            x2: dst.x,
            y2: dst.y,
            w2: dst.w,
            h2: dst.h,
            ..Default::default()
        });
    }

    fn push_canvas(&mut self, id: isize, dst: RectF64) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Canvas as u8,
            index: id,
            x: dst.x,
            y: dst.y,
            w: dst.w,
            h: dst.h,
            ..Default::default()
        });
    }

    fn push_drawing(&mut self, node: usize, box_rect: RectF64, look: &str) {
        let start = self.utf8.len();
        self.utf8.extend_from_slice(look.as_bytes());
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Drawing as u8,
            index: node as isize,
            start,
            len: look.len(),
            x: box_rect.x,
            y: box_rect.y,
            w: box_rect.w,
            h: box_rect.h,
            ..Default::default()
        });
    }

    fn push_hand(&mut self, cmds: &[f64], h: HandPaint, box_rect: RectF64) {
        let hand_idx = self.hands.len() as isize;
        let mut nums = [0.0; 12];
        let src = h.numbers();
        for (dst, &val) in nums.iter_mut().zip(src.iter()) {
            *dst = val;
        }
        let kind = match h.kind() {
            HandKind::Hatch => 0,
            HandKind::Wash => 1,
            HandKind::Grained => 2,
        };
        self.hands.push(DisplayHandC { kind, nums });
        let start = self.path_cmds.len();
        self.path_cmds.extend_from_slice(cmds);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Hand as u8,
            index: hand_idx,
            start,
            len: cmds.len(),
            x: box_rect.x,
            y: box_rect.y,
            w: box_rect.w,
            h: box_rect.h,
            ..Default::default()
        });
    }

    fn push_wobbly(&mut self, cmds: &[f64], color: UIColor, width: f64, amplitude: f64, seed: f64) {
        let start = self.path_cmds.len();
        self.path_cmds.extend_from_slice(cmds);
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::Wobbly as u8,
            start,
            len: cmds.len(),
            d4: [color.r, color.g, color.b, color.a],
            a: width,
            b: amplitude,
            c: seed,
            ..Default::default()
        });
    }

    #[allow(clippy::too_many_arguments)]
    fn push_begin_layer(
        &mut self,
        bounds: RectF64,
        opacity: f64,
        blur: f64,
        masks: &[StylePaint],
        matrices: &[[f64; 20]],
        drop_shadow: Option<UIShadow>,
        warp: Option<[f64; 9]>,
        blend: i32,
    ) {
        let masks_start = self.layer_masks.len();
        for m in masks {
            let pid = self.push_paint(m);
            self.layer_masks.push(pid);
        }
        let filters_start = self.layer_filters.len();
        for m in matrices {
            self.layer_filters.extend_from_slice(m);
        }
        let layer_idx = self.layers.len() as isize;
        let ds = drop_shadow.unwrap_or(UIShadow {
            x: 0.0,
            y: 0.0,
            blur: 0.0,
            spread: 0.0,
            color: UIColor::TRANSPARENT,
            inset: false,
        });
        self.layers.push(DisplayLayerC {
            x: bounds.x,
            y: bounds.y,
            w: bounds.w,
            h: bounds.h,
            opacity,
            blur,
            masks_start,
            masks_len: masks.len(),
            filters_start,
            filters_len: matrices.len(),
            has_drop_shadow: drop_shadow.is_some(),
            drop_shadow: DisplayShadowC {
                x: ds.x,
                y: ds.y,
                blur: ds.blur,
                spread: ds.spread,
                r: ds.color.r,
                g: ds.color.g,
                b: ds.color.b,
                a: ds.color.a,
                inset: ds.inset,
            },
            has_warp: warp.is_some(),
            warp: warp.unwrap_or([0.0; 9]),
            blend,
        });
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::BeginLayer as u8,
            index: layer_idx,
            ..Default::default()
        });
    }

    fn push_end_layer(&mut self) {
        self.items.push(DisplayItemC {
            tag: DisplayItemTag::EndLayer as u8,
            ..Default::default()
        });
    }
}
