//! Narrow async stream and I/O codec facade encapsulating `futures-util::stream` and `tokio-util`.

pub use futures_util::stream::{self, Stream, StreamExt, iter, once, pending, unfold};
pub use tokio_util::codec::{FramedRead, LinesCodec};
pub use tokio_util::io::{StreamReader, SyncIoBridge};
