//! Hand-drawn rough geometry primitives (`rough`) and bit-identical IEEE-754 Dolly marks.

#![allow(
    clippy::assign_op_pattern,
    clippy::chunks_exact_to_as_chunks,
    clippy::excessive_precision,
    clippy::explicit_counter_loop,
    clippy::manual_clamp,
    clippy::missing_safety_doc,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    clippy::type_complexity,
    reason = "ported IEEE-754 hand-drawn mark kernels"
)]

pub mod cel;
pub mod hatch;
pub mod js_math;
pub mod path_ops;
pub mod rough;
pub mod smooth;
pub mod specks;
pub mod squiggle;
pub mod wob;

pub use rough::*;

/// `PathVerb` raw values shared with `v_gfx::raster`.
pub const PATH_VERB_MOVE: f64 = 1.0;
pub const PATH_VERB_LINE: f64 = 2.0;
pub const PATH_VERB_QUAD: f64 = 3.0;
pub const PATH_VERB_CUBIC: f64 = 4.0;
pub const PATH_VERB_CLOSE: f64 = 5.0;
