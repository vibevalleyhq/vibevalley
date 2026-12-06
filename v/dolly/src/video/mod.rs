//! Video decode broker, pthread TSD tracker, 5-priority playhead router, sliding-window frame
//! index, and color/fit math.

#![allow(
    clippy::disallowed_types,
    clippy::explicit_counter_loop,
    clippy::missing_safety_doc,
    clippy::module_inception,
    clippy::new_without_default,
    clippy::not_unsafe_ptr_arg_deref,
    clippy::too_many_arguments,
    clippy::type_complexity,
    reason = "pure-sync non-Tokio Ring-0 Dolly video decode broker kernels"
)]

pub mod broker;
pub mod layer_math;
pub mod stream;
#[cfg(test)]
mod tests;
pub mod thread_tracker;
