//! Zero-dependency CSS value, gradient, filter, SVG path, transform, XML, and style engine.

#![allow(
    clippy::assign_op_pattern,
    clippy::excessive_precision,
    clippy::if_same_then_else,
    clippy::manual_clamp,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::new_without_default,
    clippy::question_mark,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    reason = "ported CSS/SVG parser and style kernels"
)]

pub mod css;
#[path = "named_colors.generated.rs"]
pub mod named_colors;
pub mod paint;
pub mod svg;
pub mod svg_doc;
pub mod svg_json;
pub mod svg_source;

pub use svg_source::SvgError;
