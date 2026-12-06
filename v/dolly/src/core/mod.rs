//! Pure-Rust Dolly timing, easing curves, track timelines, diffing, and frame ordering.

#![allow(
    clippy::assign_op_pattern,
    clippy::disallowed_types,
    clippy::excessive_precision,
    clippy::manual_clamp,
    clippy::manual_is_multiple_of,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::too_many_arguments,
    clippy::unnecessary_sort_by,
    reason = "pure-sync non-Tokio Ring-0 Dolly timing, diff, and frame-order kernels"
)]

pub mod clock;
pub mod diff;
#[path = "easing.generated.rs"]
pub mod easing;
pub mod frame_order;
pub mod prefetch;
pub mod tracks;
