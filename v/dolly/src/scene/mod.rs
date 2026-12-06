//! 2D scene document, Taffy 0.16 flexbox/grid layout, timeline motion, display-list painting,
//! and live scene inspection.

#![allow(
    clippy::assign_op_pattern,
    clippy::chunks_exact_to_as_chunks,
    clippy::excessive_precision,
    clippy::explicit_counter_loop,
    clippy::if_same_then_else,
    clippy::len_without_is_empty,
    clippy::manual_clamp,
    clippy::missing_safety_doc,
    clippy::module_inception,
    clippy::needless_late_init,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::new_without_default,
    clippy::question_mark,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    clippy::type_complexity,
    clippy::unnecessary_map_or,
    clippy::unnecessary_unwrap,
    reason = "ported Dolly 2D scene graph and layout kernels"
)]

pub mod document;
pub mod inspect;
pub mod layout;
pub mod motion;
#[path = "nodes.generated.rs"]
pub mod nodes_generated;
pub mod paint;
pub mod state;
#[cfg(test)]
mod tests;
pub mod values;
