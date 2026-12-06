//! Process-wide shared Tokio runtime (`vibevalley-io-*`).

use std::future::Future;
use std::pin::Pin;

mod runtime;

/// Canonical heap-allocated `Send` future returned by object-safe async traits across the workspace.
pub type BoxFuture<'a, T> = Pin<Box<dyn Future<Output = T> + Send + 'a>>;

pub use runtime::{block_on, configure_io_workers, current_or_global_handle, handle, on_runtime, spawn};
