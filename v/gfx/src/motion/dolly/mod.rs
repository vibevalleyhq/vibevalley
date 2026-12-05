//! Pure 2D + SVG deterministic Dolly scene subset evaluator and poster frame SVG renderer.

mod eval;
mod render;
mod spec;

pub use eval::{eval_easing, eval_keyframes, eval_spring, use_time};
pub use render::{evaluate_dolly_frame, render_dolly_poster_svg};
pub use spec::{
    AnimNumber, AnimNumberDefLineX2, AnimNumberDefZero, DollyClip, DollyError, DollyGradient, DollyGradientStop, DollyMask, DollyNode, DollyPadding,
    DollyPaint, DollySceneSpec, DollyShadow, DollySourceKind, DollyTrack, EaseKind, FlexAlign, FlexDirection, FlexJustify, Keyframe, Point2D, ShapePaint,
    SpringConfig, StrokeStyle, TransformCommon, detect_unsupported_3d_or_metal, validate_dolly_source,
};
