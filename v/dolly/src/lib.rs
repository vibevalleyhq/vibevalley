//! `v-dolly`: Unified deep-module Dolly motion scene engine for the `v` framework.
//!
//! Consolidates Dolly's pure-Rust core (`core`: clock, easing curves, track timelines, scene diff,
//! frame ordering), 2D scene document & Taffy 0.16 layout engine (`scene`), video decode broker &
//! playhead router (`video`), sandboxed QuickJS-JIT scene evaluator (`runtime`), and declarative
//! deterministic poster/frame renderer (`poster`) on top of `v-audio`, `v-gfx`, and `v-geom`.

pub mod core;
pub mod poster;
pub mod runtime;
pub mod scene;
pub mod video;

pub use v_audio as audio;
pub use v_geom as geom;
pub use v_gfx as gfx;

pub use poster::{
    AnimNumber, DollyError, DollyNode, DollySceneSpec, DollySourceKind, DollyTrack, EaseKind, Keyframe, SpringConfig, evaluate_dolly_frame,
    render_dolly_poster_svg, validate_dolly_source,
};
pub use runtime::{DollyRuntimeLimits, DollyScriptEval, DollySourceInspection, evaluate_dolly_script, inspect_dolly_source};
