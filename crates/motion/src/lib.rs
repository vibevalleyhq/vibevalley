#![forbid(unsafe_code)]
//! Pure-Rust 2D motion scene engine (`dolly`) and hand-drawn rough marks geometry (`marks`).
//!
//! Zero GPUI / UI-framework dependencies so `vibevalley-whiteboard`, `vibevalley-export`,
//! `vibevalley-note`, and `vibevalley-server` can all share one deterministic 2D motion
//! and hand-drawn stroke foundation.

pub mod dolly;
pub mod marks;

pub use dolly::{
    AnimNumber, DollyError, DollyNode, DollySceneSpec, DollySourceKind, DollyTrack, EaseKind, Keyframe, SpringConfig, render_dolly_poster_svg,
    validate_dolly_source,
};
pub use marks::{
    CubicSegment, Point2, Rect2, RoughOptions, RoughRng, Vec2, catmull_rom_cubics, cubics_to_svg_path, double_line, ellipse_polygon, perturb_cubic,
    rough_cubics, rough_diamond, rough_ellipse, rough_hachure_fill, rough_polygon, rough_polyline, rough_rect, rough_rounded_rect, rough_single_line,
    rough_triangle, rounded_rect_polygon, seed_from_id, trim_cubic_chain,
};
