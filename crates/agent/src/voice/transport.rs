//! Transport boundary between [`super::VoiceLoop`] and MOSS Live WebSocket I/O.

use vibevalley_kit::core::Secret;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_oar::BoxFuture;
use vibevalley_realtime::moss::{Incoming, LiveFrame, LiveReader, LiveWriter, connect};

use super::types::VoiceError;

/// Async bidirectional frame transport for a MOSS Live voice session.
///
/// Production code uses [`MossLiveTransport`]; unit tests plug in an in-memory mock transport
/// to exercise the full `VoiceLoop` offline without network or API keys.
pub trait VoiceTransport: Send {
    fn send_frame<'a>(&'a mut self, frame: &'a LiveFrame) -> BoxFuture<'a, Result<(), VoiceError>>;
    fn send_binary<'a>(&'a mut self, bytes: Vec<u8>) -> BoxFuture<'a, Result<(), VoiceError>>;
    fn recv<'a>(&'a mut self) -> BoxFuture<'a, Result<Incoming, VoiceError>>;
    fn close<'a>(&'a mut self) -> BoxFuture<'a, ()>;
}

/// Production [`VoiceTransport`] backed by `vibevalley_realtime::moss::{LiveWriter, LiveReader}`.
pub struct MossLiveTransport {
    writer: Option<LiveWriter>,
    reader: LiveReader,
}

impl MossLiveTransport {
    pub fn new(writer: LiveWriter, reader: LiveReader) -> Self {
        Self {
            writer: Some(writer),
            reader,
        }
    }

    pub async fn connect(url: &str, api_key: &Secret, cancel: &CancellationToken) -> Result<Self, VoiceError> {
        let (writer, reader) = connect(url, api_key, cancel)
            .await
            .map_err(|e| VoiceError::Transport(e.to_string()))?;
        Ok(Self::new(writer, reader))
    }
}

impl VoiceTransport for MossLiveTransport {
    fn send_frame<'a>(&'a mut self, frame: &'a LiveFrame) -> BoxFuture<'a, Result<(), VoiceError>> {
        Box::pin(async move {
            let writer = self
                .writer
                .as_mut()
                .ok_or_else(|| VoiceError::Closed("transport writer already closed".into()))?;
            writer.send(frame).await.map_err(|e| VoiceError::Transport(e.to_string()))
        })
    }

    fn send_binary<'a>(&'a mut self, bytes: Vec<u8>) -> BoxFuture<'a, Result<(), VoiceError>> {
        Box::pin(async move {
            let writer = self
                .writer
                .as_mut()
                .ok_or_else(|| VoiceError::Closed("transport writer already closed".into()))?;
            writer.send_binary(bytes).await.map_err(|e| VoiceError::Transport(e.to_string()))
        })
    }

    fn recv<'a>(&'a mut self) -> BoxFuture<'a, Result<Incoming, VoiceError>> {
        Box::pin(async move { self.reader.recv().await.map_err(|e| VoiceError::Transport(e.to_string())) })
    }

    fn close<'a>(&'a mut self) -> BoxFuture<'a, ()> {
        Box::pin(async move {
            if let Some(writer) = self.writer.take() {
                writer.close().await;
            }
        })
    }
}
