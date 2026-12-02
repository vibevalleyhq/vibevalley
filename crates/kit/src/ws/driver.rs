use std::time::Duration;

use serde::Serialize;
use tokio::sync::mpsc;
use tokio::time::{Interval, MissedTickBehavior};

use super::client::{WsError, WsReceiver, WsStream};
use crate::net::{WsCloseFrame, WsFrame};
use crate::process::IntoCancelToken;
use crate::sync::CancellationToken;

/// Errors returned by [`WsStream::drive_with_heartbeat`].
#[derive(Debug, thiserror::Error)]
pub enum WsDriveError<E> {
    #[error("WebSocket driver cancelled")]
    Cancelled,
    #[error(transparent)]
    Ws(#[from] WsError),
    #[error(transparent)]
    Handler(E),
}

/// Control handle passed to `on_frame` inside [`WsStream::drive_with_heartbeat`].
#[derive(Debug, Default)]
pub struct WsControl {
    outbound: Vec<WsFrame>,
    heartbeat: Option<Option<Duration>>,
    stop: bool,
}

impl WsControl {
    /// Queues a frame to be written immediately after `on_frame` returns.
    pub fn send(&mut self, frame: WsFrame) {
        self.outbound.push(frame);
    }

    /// Queues a UTF-8 text frame to be written after `on_frame` returns.
    pub fn send_text(&mut self, text: impl Into<String>) {
        self.outbound.push(WsFrame::Text(text.into()));
    }

    /// Queues a binary frame to be written after `on_frame` returns.
    pub fn send_binary(&mut self, bytes: impl Into<Vec<u8>>) {
        self.outbound.push(WsFrame::Binary(bytes.into()));
    }

    /// Serializes `value` as JSON and queues a text frame to be written after `on_frame` returns.
    pub fn send_json<T: Serialize + ?Sized>(&mut self, value: &T) -> Result<(), WsError> {
        let text = serde_json::to_string(value).map_err(|e| WsError::Transport(e.to_string()))?;
        self.outbound.push(WsFrame::Text(text));
        Ok(())
    }

    /// Dynamically updates (or disables when `None`) the heartbeat interval.
    pub fn set_heartbeat(&mut self, interval: Option<Duration>) {
        self.heartbeat = Some(interval);
    }

    /// Requests a clean close and exit after flushing any frames queued on this turn.
    pub fn stop(&mut self) {
        self.stop = true;
    }
}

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

fn make_heartbeat_interval(dur: Duration) -> Interval {
    let mut interval = tokio::time::interval(dur.max(Duration::from_millis(1)));
    interval.set_missed_tick_behavior(MissedTickBehavior::Delay);
    interval.reset();
    interval
}

async fn tick_optional(interval: &mut Option<Interval>) {
    match interval {
        Some(iv) => {
            iv.tick().await;
        }
        None => std::future::pending::<()>().await,
    }
}

impl WsStream {
    /// Splits this WebSocket into a managed bounded background writer task (auto-closing on
    /// cancellation or channel drop) and a cancel-aware [`WsReader`].
    pub fn into_actor(self, cancel: impl IntoCancelToken, outbound_cap: usize) -> (WsWriter, WsReader) {
        let (mut sink, rx) = self.split();
        let (tx, mut out_rx) = mpsc::channel::<WsFrame>(outbound_cap.max(1));
        let actor_cancel = cancel.into_cancel_token().child_token();
        let writer_cancel = actor_cancel.clone();

        crate::task::spawn(async move {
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

    /// Drives incoming WebSocket frames alongside an optional dynamic heartbeat timer and
    /// `biased` cancellation in a single loop.
    pub async fn drive_with_heartbeat<E>(
        &mut self,
        cancel: impl IntoCancelToken,
        initial_heartbeat: Option<Duration>,
        mut make_heartbeat: impl FnMut() -> WsFrame,
        mut on_frame: impl AsyncFnMut(WsFrame, &mut WsControl) -> Result<(), E>,
    ) -> Result<(), WsDriveError<E>> {
        let cancel = cancel.into_cancel_token();
        let mut heartbeat = initial_heartbeat.map(make_heartbeat_interval);

        loop {
            if cancel.is_cancelled() {
                let _ = self.close().await;
                return Err(WsDriveError::Cancelled);
            }
            tokio::select! {
                biased;
                () = cancel.cancelled() => {
                    let _ = self.close().await;
                    return Err(WsDriveError::Cancelled);
                }
                () = tick_optional(&mut heartbeat) => {
                    let frame = make_heartbeat();
                    self.send_frame(frame).await?;
                }
                maybe_frame = self.recv() => {
                    let Some(frame_res) = maybe_frame else {
                        return Ok(());
                    };
                    let frame = frame_res?;
                    let mut ctrl = WsControl::default();
                    on_frame(frame, &mut ctrl).await.map_err(WsDriveError::Handler)?;
                    for out in ctrl.outbound {
                        self.send_frame(out).await?;
                    }
                    if let Some(next_hb) = ctrl.heartbeat {
                        heartbeat = next_hb.map(make_heartbeat_interval);
                    }
                    if ctrl.stop {
                        let _ = self.close().await;
                        return Ok(());
                    }
                }
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use std::sync::Arc;
    use std::sync::atomic::{AtomicUsize, Ordering};

    use serde::{Deserialize, Serialize};
    use tokio::net::TcpListener;

    use super::*;
    use crate::core::Secret;
    use crate::ws::{accept_with_headers, connect};

    #[derive(Debug, Serialize, Deserialize, PartialEq, Eq)]
    struct Msg {
        kind: String,
    }

    #[tokio::test]
    async fn ws_actor_and_bearer_secret_roundtrip_json_and_close() {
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
        let stream = connect(format!("ws://{addr}"))
            .bearer_secret(&Secret::new("  trimmed-tok  "))
            .connect()
            .await
            .unwrap();
        let (writer, mut reader) = stream.into_actor(&cancel, 8);
        writer.send_json(&Msg { kind: "hello".into() }).await.unwrap();
        assert_eq!(reader.recv().await.unwrap().unwrap(), WsFrame::Text(r#"{"kind":"ack"}"#.into()));
        writer.close().await.unwrap();
        server.await.unwrap();
    }

    #[tokio::test]
    async fn drive_with_heartbeat_emits_heartbeats_updates_interval_and_stops_cleanly() {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let addr = listener.local_addr().unwrap();

        let server = tokio::spawn(async move {
            let (tcp, _) = listener.accept().await.unwrap();
            let mut ws = crate::ws::accept(tcp).await.unwrap();
            // Send hello to kick off dynamic heartbeat
            ws.send_text("hello").await.unwrap();
            // Expect at least one heartbeat text frame
            let hb = ws.recv().await.unwrap().unwrap();
            assert_eq!(hb, WsFrame::Text("hb".into()));
            // Send stop command
            ws.send_text("bye").await.unwrap();
            let reply = ws.recv().await.unwrap().unwrap();
            assert_eq!(reply, WsFrame::Text("goodbye".into()));
        });

        let cancel = CancellationToken::new();
        let mut ws = connect(format!("ws://{addr}")).connect().await.unwrap();
        let hb_count = Arc::new(AtomicUsize::new(0));
        let hb_ref = hb_count.clone();

        ws.drive_with_heartbeat(
            &cancel,
            None,
            move || {
                hb_ref.fetch_add(1, Ordering::SeqCst);
                WsFrame::Text("hb".into())
            },
            async |frame, ctrl| -> Result<(), &'static str> {
                match frame {
                    WsFrame::Text(t) if t == "hello" => {
                        ctrl.set_heartbeat(Some(Duration::from_millis(15)));
                    }
                    WsFrame::Text(t) if t == "bye" => {
                        ctrl.send_text("goodbye");
                        ctrl.stop();
                    }
                    _ => {}
                }
                Ok(())
            },
        )
        .await
        .unwrap();

        assert!(hb_count.load(Ordering::SeqCst) >= 1);
        server.await.unwrap();
    }
}
