//! The MOSS Live socket: a typed writer and a reader that yields text, audio, or the close reason.
//! Protocol rules live in [`super::session::Session`]; this only moves frames.

use std::time::Duration;

use futures_util::stream::{SplitSink, SplitStream};
use futures_util::{SinkExt, StreamExt};
use tokio::net::TcpStream;
use tokio_tungstenite::tungstenite::client::IntoClientRequest;
use tokio_tungstenite::tungstenite::{self, Message};
use tokio_tungstenite::{MaybeTlsStream, WebSocketStream};
use tokio_util::sync::CancellationToken;
use vibevalley_kit::core::Secret;
use vibevalley_kit::net::outbound::install_tls;

use super::error::{ApiError, Error};
use super::live::LiveFrame;

const CONNECT_TIMEOUT: Duration = Duration::from_secs(20);
const SEND_TIMEOUT: Duration = Duration::from_secs(5);

type Socket = WebSocketStream<MaybeTlsStream<TcpStream>>;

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

pub struct LiveWriter(SplitSink<Socket, Message>);

pub struct LiveReader(SplitStream<Socket>);

/// Opens `url` with the key in the `Authorization` header; MOSS refuses keys in the query.
pub async fn connect_async(url: &str, key: &Secret, cancel: &CancellationToken) -> Result<(LiveWriter, LiveReader), Error> {
    install_tls();
    let mut request = url
        .into_client_request()
        .map_err(|e| Error::Network(format!("invalid MOSS Live address: {e}")))?;
    let bearer = format!("Bearer {}", key.expose())
        .parse()
        .map_err(|_| Error::Network("the MOSS key is not a valid header value".into()))?;
    request.headers_mut().insert("authorization", bearer);
    let socket = tokio::select! {
        biased;
        () = cancel.cancelled() => return Err(Error::Cancelled),
        result = tokio::time::timeout(CONNECT_TIMEOUT, tokio_tungstenite::connect_async(request)) => match result {
            Err(_) => return Err(Error::Timeout),
            Ok(Ok((socket, _))) => socket,
            Ok(Err(tungstenite::Error::Http(response))) => {
                let body = response.body().as_deref().unwrap_or_default().to_vec();
                return Err(Error::Api(ApiError::from_response(response.status().as_u16(), &body)));
            }
            Ok(Err(e)) => return Err(Error::Network(format!("MOSS Live connection failed: {e}"))),
        },
    };
    let (writer, reader) = socket.split();
    Ok((LiveWriter(writer), LiveReader(reader)))
}

impl LiveWriter {
    pub async fn send_async(&mut self, frame: &LiveFrame) -> Result<(), Error> {
        self.write(Message::text(frame.to_json())).await
    }

    /// One tagged uplink frame from [`super::Session::push_mic`].
    pub async fn send_binary_async(&mut self, frame: Vec<u8>) -> Result<(), Error> {
        self.write(Message::binary(frame)).await
    }

    pub async fn close_async(mut self) {
        let _ = tokio::time::timeout(Duration::from_millis(500), self.0.close()).await;
    }

    async fn write(&mut self, message: Message) -> Result<(), Error> {
        match tokio::time::timeout(SEND_TIMEOUT, self.0.send(message)).await {
            Err(_) => Err(Error::Timeout),
            Ok(Err(e)) => Err(Error::Network(format!("MOSS Live send failed: {e}"))),
            Ok(Ok(())) => Ok(()),
        }
    }
}

impl LiveReader {
    /// Next text or audio frame; pings are answered by the socket on the next write.
    pub async fn recv_async(&mut self) -> Result<Incoming, Error> {
        loop {
            match self.0.next().await {
                Some(Ok(Message::Text(text))) => return Ok(Incoming::Text(text.as_str().to_owned())),
                Some(Ok(Message::Binary(bytes))) => return Ok(Incoming::Audio(bytes.into())),
                Some(Ok(Message::Ping(_) | Message::Pong(_) | Message::Frame(_))) => {}
                Some(Ok(Message::Close(frame))) => {
                    return Ok(Incoming::Closed(match frame {
                        None => Closed::Dropped,
                        Some(f) => {
                            let reason = f.reason.as_str().to_owned();
                            match u16::from(f.code) {
                                1008 => Closed::Refused { reason },
                                1013 => Closed::RetryLater { reason },
                                code => Closed::Other { code, reason },
                            }
                        }
                    }));
                }
                None => return Ok(Incoming::Closed(Closed::Dropped)),
                Some(Err(e)) => return Err(Error::Network(format!("MOSS Live connection failed: {e}"))),
            }
        }
    }
}
