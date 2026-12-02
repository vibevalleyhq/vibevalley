//! Process-wide shared Tokio runtime (`vibevalley-io-*`).

mod runtime;

pub use runtime::{block_on, configure_io_workers, current_or_global_handle, handle, on_runtime, spawn};
