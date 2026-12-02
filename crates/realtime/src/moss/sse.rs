//! Sans-IO `text/event-stream` decoder for MOSS streaming synthesis and transcription.

use serde::Deserialize;

use super::error::{ApiError, Error, ErrorCode};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct SseEvent {
    pub event: Option<String>,
    pub data: String,
}

pub(crate) struct SseDecoder {
    inner: vibevalley_kit::http::SseDecoder,
    max: usize,
}

impl SseDecoder {
    /// `max` caps one event's data and one unfinished line.
    pub fn new(max: usize) -> Self {
        Self {
            inner: vibevalley_kit::http::SseDecoder::with_max_line_bytes(max),
            max,
        }
    }

    pub fn push(&mut self, bytes: &[u8]) -> Result<Vec<SseEvent>, Error> {
        let events = self.inner.push_chunk(bytes).map_err(|_| Error::decode("an event-stream line is too long"))?;
        let mut out = Vec::with_capacity(events.len());
        for ev in events {
            if ev.data.len() > self.max {
                return Err(Error::decode("an event-stream event is too large"));
            }
            if !ev.data.is_empty() {
                out.push(SseEvent {
                    event: ev.event,
                    data: ev.data,
                });
            }
        }
        Ok(out)
    }

    /// The event left open when the body ends without a blank line.
    pub fn finish(&mut self) -> Option<SseEvent> {
        let mut events = self.inner.finish().ok()?;
        events.pop().filter(|ev| !ev.data.is_empty() && ev.data.len() <= self.max).map(|ev| SseEvent {
            event: ev.event,
            data: ev.data,
        })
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn events_split_across_reads_and_line_endings_decode_whole() {
        let mut d = SseDecoder::new(1024);
        assert!(d.push(b"data: {\"a\"").unwrap().is_empty());
        let out = d.push(b":1}\r\n\r\n: keepalive\nevent: done\ndata: x\ndata: y\n\n").unwrap();
        assert_eq!(
            out,
            [
                SseEvent {
                    event: None,
                    data: "{\"a\":1}".into()
                },
                SseEvent {
                    event: Some("done".into()),
                    data: "x\ny".into()
                },
            ]
        );
        d.push(b"data: tail").unwrap();
        assert_eq!(d.finish().unwrap().data, "tail");
        assert!(d.finish().is_none());
    }

    #[test]
    fn oversized_events_are_refused() {
        let mut d = SseDecoder::new(8);
        assert!(d.push(b"data: 0123456789\n").is_err());
        let mut d = SseDecoder::new(8);
        assert!(d.push(b"data: 0123456789").is_err());
    }
}
