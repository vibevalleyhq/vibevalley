//! Bounded async subprocess runner enforcing `.kill_on_drop(true)`.

mod runner;

pub use runner::{CommandBuilder, IntoCancelToken, ProcessError, ProcessOutput, command};
