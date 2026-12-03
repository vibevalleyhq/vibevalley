//! Whiteboard rough-arrow builder and `nsh_core::Painter` tracing adapters.
//!
//! Pure-Rust hand-drawn geometry primitives live in [`vibevalley_motion::marks`] and are
//! re-exported here so callers share a single stroke engine across Whiteboard and Motion.

use nsh_core::prelude::{Painter, point, px};
pub use vibevalley_motion::marks::{
    RoughOptions, RoughRng, double_line, ellipse_polygon, perturb_cubic, rough_cubics, rough_diamond, rough_ellipse, rough_hachure_fill, rough_polygon,
    rough_polyline, rough_rect, rough_rounded_rect, rough_single_line, rough_triangle, rounded_rect_polygon, seed_from_id, trim_cubic_chain,
};

use crate::engine::geometry::{ArrowGeometry, CubicSegment, HeadShape, RouteShape, arrowhead_geometry};
use crate::engine::model::{ArrowHead, Vec2};

/// Generated rough arrow geometry separated into progressive shaft passes and arrowhead strokes.
#[derive(Debug, Clone, PartialEq)]
pub struct RoughArrowPaths {
    pub shaft_passes: Vec<Vec<CubicSegment>>,
    pub start_head_strokes: Vec<CubicSegment>,
    pub start_head_loops: Vec<Vec<CubicSegment>>,
    pub end_head_strokes: Vec<CubicSegment>,
    pub end_head_loops: Vec<Vec<CubicSegment>>,
}

/// Generates rough arrow shaft passes (progressively trimmed by `reveal_t`) and hand-drawn arrowheads.
pub fn rough_arrow(
    geom: &ArrowGeometry,
    start_head: ArrowHead,
    end_head: ArrowHead,
    head_scale: f64,
    reveal_t: f32,
    opts: &RoughOptions,
    rng: &mut RoughRng,
) -> RoughArrowPaths {
    let reveal_t = reveal_t.clamp(0.0, 1.0);

    let full_passes = match &geom.shape {
        RouteShape::Polyline(pts) => rough_polyline(pts, opts, rng),
        RouteShape::Cubics(segs) => rough_cubics(segs, opts, rng),
    };
    let shaft_passes = if reveal_t < 0.999 {
        full_passes
            .into_iter()
            .map(|pass| trim_cubic_chain(&pass, f64::from(reveal_t)))
            .filter(|pass| !pass.is_empty())
            .collect()
    } else {
        full_passes
    };

    let head_opts = RoughOptions {
        roughness: opts.roughness * 0.85,
        bowing: opts.bowing * 0.6,
        max_randomness_offset: (opts.max_randomness_offset * 0.65).min(1.4),
        ..*opts
    };

    let (start_head_strokes, start_head_loops) = arrowhead_geometry(geom.start, Vec2::new(-geom.start_dir.x, -geom.start_dir.y), start_head, head_scale)
        .map(|h| rough_head_shape(h, &head_opts, rng))
        .unwrap_or_default();

    let (end_head_strokes, end_head_loops) = arrowhead_geometry(geom.end, geom.end_dir, end_head, head_scale)
        .map(|h| rough_head_shape(h, &head_opts, rng))
        .unwrap_or_default();

    RoughArrowPaths {
        shaft_passes,
        start_head_strokes,
        start_head_loops,
        end_head_strokes,
        end_head_loops,
    }
}

fn rough_head_shape(shape: HeadShape, opts: &RoughOptions, rng: &mut RoughRng) -> (Vec<CubicSegment>, Vec<Vec<CubicSegment>>) {
    match shape {
        HeadShape::Triangle([tip, left, right]) => {
            let mut strokes = double_line(tip, left, opts, rng);
            strokes.extend(double_line(tip, right, opts, rng));
            (strokes, Vec::new())
        }
        HeadShape::Diamond([a, b, c, d]) => (rough_polygon(&[a, b, c, d], true, opts, rng), Vec::new()),
        HeadShape::Circle { center, radius } => (Vec::new(), rough_ellipse(center.x, center.y, radius, radius, opts, rng)),
    }
}

/// Traces independent rough cubic segments into a single `Painter` path (each segment starts with `move_to`).
pub fn trace_rough_segments(mut painter: Painter, segs: &[CubicSegment]) -> Painter {
    for seg in segs {
        painter = painter.move_to(seg.p0.x as f32, seg.p0.y as f32).bezier_curve_to(
            point(px(seg.c1.x as f32), px(seg.c1.y as f32)),
            point(px(seg.c2.x as f32), px(seg.c2.y as f32)),
            point(px(seg.p3.x as f32), px(seg.p3.y as f32)),
        );
    }
    painter
}

/// Traces a list of continuous rough cubic chains (e.g. ellipse loops or arrow passes) into a `Painter` path.
pub fn trace_rough_chains(mut painter: Painter, chains: &[Vec<CubicSegment>]) -> Painter {
    for chain in chains {
        if let Some(first) = chain.first() {
            painter = painter.move_to(first.p0.x as f32, first.p0.y as f32);
            for seg in chain {
                painter = painter.bezier_curve_to(
                    point(px(seg.c1.x as f32), px(seg.c1.y as f32)),
                    point(px(seg.c2.x as f32), px(seg.c2.y as f32)),
                    point(px(seg.p3.x as f32), px(seg.p3.y as f32)),
                );
            }
        }
    }
    painter
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::engine::model::Point2;

    #[test]
    fn rough_arrow_supports_progressive_reveal_without_prefix_jitter() {
        let geom = ArrowGeometry {
            shape: RouteShape::Polyline(vec![Point2::new(0.0, 0.0), Point2::new(100.0, 0.0), Point2::new(200.0, 80.0)]),
            start: Point2::new(0.0, 0.0),
            end: Point2::new(200.0, 80.0),
            start_dir: Vec2::new(1.0, 0.0),
            end_dir: Vec2::new(0.78, 0.62),
            label_pos: Point2::new(100.0, -10.0),
        };
        let opts = RoughOptions::default();

        let full = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 1.0, &opts, &mut RoughRng::from_id("arrow-1"));
        let half = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 0.5, &opts, &mut RoughRng::from_id("arrow-1"));
        let zero = rough_arrow(&geom, ArrowHead::None, ArrowHead::Arrow, 1.0, 0.0, &opts, &mut RoughRng::from_id("arrow-1"));

        assert!(zero.shaft_passes.is_empty());
        assert_eq!(full.shaft_passes.len(), 2);
        assert_eq!(half.shaft_passes.len(), 2);
        assert_eq!(full.end_head_strokes.len(), 4);

        let full_len: f64 = full.shaft_passes[0].iter().map(|s| s.approx_length()).sum();
        let half_len: f64 = half.shaft_passes[0].iter().map(|s| s.approx_length()).sum();
        assert!((half_len - full_len * 0.5).abs() < 6.0, "half={half_len}, full={full_len}");
        assert_eq!(full.shaft_passes[0][0].p0, half.shaft_passes[0][0].p0);
    }
}
