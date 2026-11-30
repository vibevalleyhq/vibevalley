//! Sans-IO `text/event-stream` decoder for MOSS streaming synthesis and transcription.

use serde::Deserialize;

use super::error::{ApiError, Error, ErrorCode};

#[derive(Debug, Clone, PartialEq, Eq)]
pub(crate) struct SseEvent {
    pub event: Option<String>,
    pub data: String,
}

pub(crate) struct SseDecoder {
    pending: Vec<u8>,
    event: Option<String>,
    data: Vec<String>,
    size: usize,
    max: usize,
}

impl SseDecoder {
    /// `max` caps one event's data and one unfinished line.
    pub fn new(max: usize) -> Self {
        Self {
            pending: Vec::new(),
            event: None,
            data: Vec::new(),
            size: 0,
            max,
        }
    }

    pub fn push(&mut self, bytes: &[u8]) -> Result<Vec<SseEvent>, Error> {
        self.pending.extend_from_slice(bytes);
        let mut out = Vec::new();
        while let Some(at) = self.pending.iter().position(|b| *b == b'\n') {
            let line: Vec<u8> = self.pending.drain(..=at).collect();
            let line = String::from_utf8(line).map_err(|_| Error::decode("an event-stream line is not UTF-8"))?;
            self.line(line.trim_end_matches(['\n', '\r']), &mut out)?;
        }
        if self.pending.len() > self.max {
            return Err(Error::decode("an event-stream line is too long"));
        }
        Ok(out)
    }

    /// The event left open when the body ends without a blank line.
    pub fn finish(&mut self) -> Option<SseEvent> {
        let mut out = Vec::new();
        if !self.pending.is_empty() {
            let line = String::from_utf8_lossy(&std::mem::take(&mut self.pending)).into_owned();
            let _ = self.line(line.trim_end_matches('\r'), &mut out);
        }
        let _ = self.line("", &mut out);
        out.pop()
    }

    fn line(&mut self, line: &str, out: &mut Vec<SseEvent>) -> Result<(), Error> {
        if line.is_empty() {
            if !self.data.is_empty() {
                out.push(SseEvent {
                    event: self.event.take(),
                    data: std::mem::take(&mut self.data).join("\n"),
                });
            }
            self.event = None;
            self.size = 0;
            return Ok(());
        }
        if line.starts_with(':') {
            return Ok(());
        }
        let (field, value) = line.split_once(':').map_or((line, ""), |(f, v)| (f, v.strip_prefix(' ').unwrap_or(v)));
        match field {
            "event" => self.event = Some(value.to_owned()),
            "data" => {
                self.size += value.len();
                if self.size > self.max {
                    return Err(Error::decode("an event-stream event is too large"));
                }
                self.data.push(value.to_owned());
            }
            _ => {}
        }
        Ok(())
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
