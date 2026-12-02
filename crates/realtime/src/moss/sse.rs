//! MOSS `text/event-stream` event and in-stream fault shapes.

use serde::Deserialize;

use super::error::{ApiError, Error, ErrorCode};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct SseEvent {
    pub event: Option<String>,
    pub data: String,
}

impl From<vibevalley_kit::http::SseEvent> for SseEvent {
    fn from(ev: vibevalley_kit::http::SseEvent) -> Self {
        Self {
            event: ev.event,
            data: ev.data,
        }
    }
}

/// The `error` event of a stream that already answered 200; its envelope is not documented, so both shapes are read.
#[derive(Debug, Deserialize)]
pub(crate) struct Fault {
    #[serde(default)]
    error: Option<FaultDetail>,
    #[serde(default)]
    code: Option<String>,
    #[serde(default)]
    message: Option<String>,
}

#[derive(Debug, Deserialize)]
struct FaultDetail {
    #[serde(default)]
    code: Option<String>,
    #[serde(default)]
    message: Option<String>,
}

impl Fault {
    pub fn into_error(self) -> Error {
        let (code, message) = match self.error {
            Some(d) => (d.code.or(self.code), d.message.or(self.message)),
            None => (self.code, self.message),
        };
        Error::Api(ApiError {
            status: 200,
            code: code.map_or(ErrorCode::Unknown("stream_error".into()), |c| ErrorCode::parse(&c)),
            message: message.unwrap_or_default(),
            param: None,
        })
    }
}
