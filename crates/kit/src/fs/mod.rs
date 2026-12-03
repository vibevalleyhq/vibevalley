//! Async filesystem facade and crash-safe atomic file writes.

mod atomic;
mod json;
mod rooted;

pub use atomic::{WriteFile, write};
pub use json::{FsJsonError, read_json, write_json};
pub use rooted::{AttachmentId, NoteId, RelPath, RootedPath, RootedPathError};
pub use tokio::fs::{create_dir_all, metadata, read, read_to_string, remove_dir_all, remove_file, rename, try_exists};
