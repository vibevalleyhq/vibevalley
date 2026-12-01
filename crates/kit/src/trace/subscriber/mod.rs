//! Global `tracing_subscriber` formatter setup.

mod init;

pub use init::{RedactingMakeWriter, RedactingWriter, init_subscriber};
