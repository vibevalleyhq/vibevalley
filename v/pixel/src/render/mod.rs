//! Pure-Rust Pixelcore deferred 2D pixel-art renderer & integer-crisp BGRA/RGBA upscaler.

pub mod backdrop;
pub mod gbuf;
pub mod iso;
pub mod light;
pub mod mood;
pub mod palette;
pub mod renderer;
pub mod scene;
pub mod sprites;

pub use renderer::{FrameStats, PixelRenderer, art_to_viewport_norm, render_opening_bgra, viewport_norm_to_art};
