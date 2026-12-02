//! Channel-to-stream SSE adapters (`net-web`) encapsulating `tokio-stream`.

pub use tokio_stream::wrappers::errors::BroadcastStreamRecvError;
pub use tokio_stream::wrappers::{BroadcastStream, ReceiverStream};
