//! `v-dolly`: Unified deep-module Dolly motion scene engine for the `v` framework.
//!
//! Consolidates Dolly's pure-Rust core (`core`: clock, easing curves, track timelines, scene diff,
//! frame ordering), 2D scene document & Taffy 0.16 layout engine (`scene`), video decode broker &
//! playhead router (`video`), sandboxed QuickJS-JIT scene evaluator (`runtime`), and declarative
//! deterministic poster/frame renderer (`poster`) on top of `v-audio`, `v-gfx`, and `v-geom`.

pub mod core;
pub mod engine;
pub mod error;
pub mod poster;
pub mod project;
pub mod runtime;
pub mod scene;
pub mod video;

pub use error::DollyError;
pub use v_audio as audio;
pub use v_audio::dsp as audio_dsp;
pub use v_geom as geom;
pub use v_gfx as gfx;
pub use v_gfx::{geo3d, marks, raster, style};

pub use poster::{
    AnimNumber, DollyNode, DollySceneSpec, DollySourceKind, DollyTrack, EaseKind, Keyframe, SpringConfig, evaluate_dolly_frame, render_dolly_poster_svg,
    validate_dolly_source,
};
pub use project::{
    DollyAudioTrackEntry, DollyProjectEngineKind, DollyProjectFile, DollyProjectFileKind, DollyProjectManifest, DollyProjectSnapshot, DollyProjectSummary,
    DollySceneEntry, export_project_frame_svg, init_project_dir, list_projects_in_dir, read_project_file, resolve_default_project_dir, scan_project_dir,
    slugify_project_name, write_project_file,
};
pub use runtime::{DollyRuntimeLimits, DollyScriptEval, DollySourceInspection, evaluate_dolly_script, inspect_dolly_source};
