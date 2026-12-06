//! Exact IEEE-754 3D geometry, curves, extrusion, SVG outline parsing, render list, and scene graph.

#![allow(
    clippy::assign_op_pattern,
    clippy::chunks_exact_to_as_chunks,
    clippy::excessive_precision,
    clippy::explicit_counter_loop,
    clippy::len_without_is_empty,
    clippy::manual_clamp,
    clippy::missing_safety_doc,
    clippy::module_inception,
    clippy::needless_late_init,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::new_without_default,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    clippy::type_complexity,
    reason = "ported IEEE-754 3D geometry and scene graph kernels"
)]

pub mod curves;
pub mod extrude;
pub mod geometry;
pub mod outline;
#[path = "protocol.generated.rs"]
pub mod protocol;
pub mod render_list;
pub mod scene_graph;
#[cfg(test)]
mod tests;
