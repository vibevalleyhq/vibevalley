#![deny(unsafe_code)]
//! `v-gfx`: 2D vector sparse-strip Metal rasterizer (`raster`), Dolly 2D keyframe/spring scene evaluator (`motion::dolly`), and rough hand-drawn geometry (`motion::marks`).

pub mod motion;
#[allow(unsafe_code)]
pub mod raster;

pub use motion::*;
