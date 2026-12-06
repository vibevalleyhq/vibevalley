#![deny(unsafe_code)]
//! `v-gfx`: unified 2D/3D graphics primitives for the `v` framework.
//!
//! - [`raster`]: Vello-style 16×16 sparse-strip Metal rasterizer, IEEE-754 curve flattening,
//!   stroker, ribbon, command stream replay, post grading, adaptive blur, and PNG/image I/O.
//! - [`marks`]: Rough hand-drawn geometry primitives and bit-identical IEEE-754 Dolly marks
//!   (cel, hatch, smooth, specks, squiggle, wob, path ops).
//! - [`style`]: Zero-dependency CSS value/gradient/filter/transform and SVG path/XML parser.
//! - [`geo3d`]: Exact IEEE-754 3D geometry, curves, extrusion, SVG outline parsing, and scene graph.

#[allow(unsafe_code)]
pub mod geo3d;
#[allow(unsafe_code)]
pub mod marks;
#[allow(unsafe_code)]
pub mod raster;
pub mod style;
