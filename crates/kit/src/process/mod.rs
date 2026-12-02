//! Bounded async subprocess runner enforcing `.kill_on_drop(true)`.

mod runner;

pub use crate::sync::IntoCancelToken;
pub use runner::{CommandBuilder, ProcessError, ProcessOutput, command};
