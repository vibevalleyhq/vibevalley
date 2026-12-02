//! Async filesystem facade and crash-safe atomic file writes.

mod atomic;
mod json;

pub use atomic::{write_atomic, write_atomic_private, write_atomic_private_sync, write_atomic_sync};
pub use json::{FsJsonError, read_json, write_json_atomic, write_json_atomic_private};
pub use tokio::fs::{create_dir_all, metadata, read, read_to_string, remove_dir_all, remove_file, rename, try_exists, write};
