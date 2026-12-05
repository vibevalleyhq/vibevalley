use serde::Serialize;
use tokio::sync::mpsc;

use super::client::{WsError, WsReceiver, WsStream};
use crate::net::{WsCloseFrame, WsFrame};
use v_core::sync::{CancellationToken, IntoCancelToken};

/// Cloneable bounded outbound writer handle returned by [`WsStream::into_actor`].
#[derive(Clone, Debug)]
pub struct WsWriter {
    tx: mpsc::Sender<WsFrame>,
    cancel: CancellationToken,
}

impl WsWriter {
    pub async fn send_frame(&self, frame: WsFrame) -> Result<(), WsError> {
        if self.cancel.is_cancelled() {
            return Err(WsError::Cancelled);
        }
        tokio::select! {
            biased;
            () = self.cancel.cancelled() => Err(WsError::Cancelled),
            res = self.tx.send(frame) => res.map_err(|_| WsError::Transport("WebSocket writer closed".into())),
        }
    }

    pub async fn send_text(&self, text: impl Into<String>) -> Result<(), WsError> {
        self.send_frame(WsFrame::Text(text.into())).await
    }

    pub async fn send_binary(&self, bytes: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.send_frame(WsFrame::Binary(bytes.into())).await
    }

    pub async fn send_json<T: Serialize + ?Sized>(&self, value: &T) -> Result<(), WsError> {
        let text = serde_json::to_string(value).map_err(|e| WsError::Transport(e.to_string()))?;
        self.send_text(text).await
    }

    pub async fn send_ping(&self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.send_frame(WsFrame::Ping(payload.into())).await
    }

    pub async fn send_pong(&self, payload: impl Into<Vec<u8>>) -> Result<(), WsError> {
        self.send_frame(WsFrame::Pong(payload.into())).await
    }

    pub fn try_send_frame(&self, frame: WsFrame) -> Result<(), WsError> {
        if self.cancel.is_cancelled() {
            return Err(WsError::Cancelled);
        }
        self.tx.try_send(frame).map_err(|err| match err {
            mpsc::error::TrySendError::Full(_) => WsError::Transport("WebSocket outbound queue full".into()),
            mpsc::error::TrySendError::Closed(_) => WsError::Transport("WebSocket writer closed".into()),
        })
    }

    pub fn try_send_text(&self, text: impl Into<String>) -> Result<(), WsError> {
        self.try_send_frame(WsFrame::Text(text.into()))
    }

    pub async fn close(&self) -> Result<(), WsError> {
        let res = self.send_frame(WsFrame::Close(None)).await;
        self.cancel.cancel();
        res
    }

    pub async fn close_with(&self, code: u16, reason: impl Into<String>) -> Result<(), WsError> {
        let res = self.send_frame(WsFrame::Close(Some(WsCloseFrame { code, reason: reason.into() }))).await;
        self.cancel.cancel();
        res
    }

    pub fn is_closed(&self) -> bool {
        self.cancel.is_cancelled() || self.tx.is_closed()
    }
}

/// Cancel-aware read half returned by [`WsStream::into_actor`].
pub struct WsReader {
    rx: WsReceiver,
    cancel: CancellationToken,
}

impl WsReader {
    /// Awaits the next WebSocket frame, returning `None` cleanly on cancellation or EOF.
    pub async fn recv(&mut self) -> Option<Result<WsFrame, WsError>> {
        if self.cancel.is_cancelled() {
            return None;
        }
        tokio::select! {
            biased;
            () = self.cancel.cancelled() => None,
            frame = self.rx.recv() => frame,
        }
    }

    pub fn is_cancelled(&self) -> bool {
        self.cancel.is_cancelled()
    }
}

impl WsStream {
    /// Splits this WebSocket into a managed bounded background writer task (auto-closing on
    /// cancellation or channel drop) and a cancel-aware [`WsReader`].
    pub fn into_actor(self, cancel: impl IntoCancelToken, outbound_cap: usize) -> (WsWriter, WsReader) {
        let (mut sink, rx) = self.split();
        let (tx, mut out_rx) = mpsc::channel::<WsFrame>(outbound_cap.max(1));
        let actor_cancel = cancel.into_cancel_token().map_or_else(CancellationToken::new, |t| t.child_token());
        let writer_cancel = actor_cancel.clone();

        v_core::task::spawn(async move {
            loop {
                tokio::select! {
                    biased;
                    () = writer_cancel.cancelled() => {
                        let _ = sink.close().await;
                        break;
                    }
                    maybe_frame = out_rx.recv() => {
                        let Some(frame) = maybe_frame else {
                            let _ = sink.close().await;
                            break;
                        };
                        let is_close = matches!(frame, WsFrame::Close(_));
                        if sink.send_frame(frame).await.is_err() || is_close {
                            break;
                        }
                    }
                }
            }
        });

        (
            WsWriter {
                tx,
                cancel: actor_cancel.clone(),
            },
            WsReader { rx, cancel: actor_cancel },
        )
    }
}

#[cfg(test)]
mod tests {
    use serde::{Deserialize, Serialize};
    use tokio::net::TcpListener;

    use super::*;
    use crate::ws::{accept_with_headers, connect};
    use v_core::core::Secret;

    #[derive(Debug, Serialize, Deserialize, PartialEq, Eq)]
    struct Msg {
        kind: String,
    }

    #[tokio::test]
    async fn ws_actor_and_bearer_roundtrip_json_and_close() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut ws = accept_with_headers(tcp, |headers| {
                assert!(
                    headers.iter().any(|(k, v)| k == "authorization" && v == "Bearer trimmed-tok"),
                    "headers: {headers:?}"
                );
            })
            .await
            .unwrap();

            let frame = ws.recv().await.unwrap().unwrap();
            assert_eq!(frame, WsFrame::Text(r#"{"kind":"hello"}"#.into()));
            ws.send_json(&Msg { kind: "ack".into() }).await.unwrap();
            let _ = ws.close().await;
        });

        let cancel = CancellationToken::new();
        let stream = connect(format!("ws://{addr}")).bearer(Secret::new("  trimmed-tok  ")).connect().await.unwrap();
        let (writer, mut reader) = stream.into_actor(&cancel, 8);
        writer.send_json(&Msg { kind: "hello".into() }).await.unwrap();
        assert_eq!(reader.recv().await.unwrap().unwrap(), WsFrame::Text(r#"{"kind":"ack"}"#.into()));
        writer.close().await.unwrap();
        server.await.unwrap();
    }
}
