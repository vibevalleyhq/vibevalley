//! Narrow async stream facade encapsulating `futures-util::stream`.

pub use futures_util::stream::{self, Stream, StreamExt, iter, once, pending, unfold};
