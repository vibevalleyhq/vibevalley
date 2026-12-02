//! The MOSS Live socket: a typed writer and a reader that yields text, audio, or the close reason.
//! Protocol rules live in [`super::session::Session`]; this only moves frames.

use std::time::Duration;

use vibevalley_kit::core::Secret;
use vibevalley_kit::sync::CancellationToken;
use vibevalley_kit::time::DurationExt;
use vibevalley_kit::ws::{WsError, WsFrame, WsReceiver, WsSender};

use super::error::{ApiError, Error};
use super::live::LiveFrame;

const CONNECT_TIMEOUT: Duration = Duration::from_secs(20);
const SEND_TIMEOUT: Duration = Duration::from_secs(5);

/// Close codes MOSS documents.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum Closed {
    /// 1008: the first frame was not `attach_session`, or a session option was invalid.
    Refused {
        reason: String,
    },
    /// 1013: sessions are full or the server is draining; reconnect with growing pauses.
    RetryLater {
        reason: String,
    },
    Other {
        code: u16,
        reason: String,
    },
    /// The connection ended without a close frame.
    Dropped,
}

impl Closed {
    /// Returns a user-facing error message if the close was abnormal, or `None` for a clean close.
    pub fn into_error(self, is_live: bool) -> Option<String> {
        match self {
            Self::Refused { reason } => Some(format!("MOSS refused the session: {reason}")),
            Self::RetryLater { reason } => Some(format!("MOSS Live is busy, try again later: {reason}")),
            Self::Other { code, reason } if code != 1000 && code != 1001 => Some(format!("MOSS Live closed ({code}): {reason}")),
            Self::Dropped if !is_live => Some("MOSS closed the connection during setup".into()),
            Self::Dropped | Self::Other { .. } => None,
        }
    }
}

#[derive(Debug)]
pub enum Incoming {
    Text(String),
    Audio(Vec<u8>),
    Closed(Closed),
}

pub struct LiveWriter(WsSender);

pub struct LiveReader(WsReceiver);

/// Opens `url` with the key in the `Authorization` header; MOSS refuses keys in the query.
pub async fn connect_async(url: &str, key: &Secret, cancel: &CancellationToken) -> Result<(LiveWriter, LiveReader), Error> {
    let socket = vibevalley_kit::ws::connect(url)
        .bearer_secret(key)
        .timeout(CONNECT_TIMEOUT)
        .cancel(cancel)
        .connect()
        .await
        .map_err(|err| match err {
            WsError::InvalidUrl(e) => Error::Network(format!("invalid MOSS Live address: {e}")),
            WsError::InvalidHeader(_) => Error::Network("the MOSS key is not a valid header value".into()),
            WsError::Cancelled => Error::Cancelled,
            WsError::Timeout => Error::Timeout,
            WsError::Http { status, body } => Error::Api(ApiError::from_response(status, &body)),
            WsError::Transport(e) => Error::Network(format!("MOSS Live connection failed: {e}")),
        })?;
    let (writer, reader) = socket.split();
    Ok((LiveWriter(writer), LiveReader(reader)))
}

impl LiveWriter {
    pub async fn send_async(&mut self, frame: &LiveFrame) -> Result<(), Error> {
        match vibevalley_kit::task::timeout(SEND_TIMEOUT, self.0.send_text(frame.to_json())).await {
            Err(_) => Err(Error::Timeout),
            Ok(Err(e)) => Err(Error::Network(format!("MOSS Live send failed: {e}"))),
            Ok(Ok(())) => Ok(()),
        }
    }

    /// One tagged uplink frame from [`super::Session::push_mic`].
    pub async fn send_binary_async(&mut self, frame: Vec<u8>) -> Result<(), Error> {
        match vibevalley_kit::task::timeout(SEND_TIMEOUT, self.0.send_binary(frame)).await {
            Err(_) => Err(Error::Timeout),
            Ok(Err(e)) => Err(Error::Network(format!("MOSS Live send failed: {e}"))),
            Ok(Ok(())) => Ok(()),
        }
    }

    pub async fn close_async(mut self) {
        let _ = vibevalley_kit::task::timeout(500.millis(), self.0.close()).await;
    }
}

impl LiveReader {
    /// Next text or audio frame; pings are answered by the socket on the next write.
    pub async fn recv_async(&mut self) -> Result<Incoming, Error> {
        loop {
            match self.0.recv().await {
                Some(Ok(WsFrame::Text(text))) => return Ok(Incoming::Text(text)),
                Some(Ok(WsFrame::Binary(bytes))) => return Ok(Incoming::Audio(bytes)),
                Some(Ok(WsFrame::Ping(_) | WsFrame::Pong(_))) => {}
                Some(Ok(WsFrame::Close(frame))) => {
                    return Ok(Incoming::Closed(match frame {
                        None => Closed::Dropped,
                        Some(f) => match f.code {
                            1008 => Closed::Refused { reason: f.reason },
                            1013 => Closed::RetryLater { reason: f.reason },
                            code => Closed::Other { code, reason: f.reason },
                        },
                    }));
                }
                None => return Ok(Incoming::Closed(Closed::Dropped)),
                Some(Err(e)) => return Err(Error::Network(format!("MOSS Live connection failed: {e}"))),
            }
        }
    }
}
