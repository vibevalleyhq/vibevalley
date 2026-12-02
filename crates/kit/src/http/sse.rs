use std::mem;

#[cfg(feature = "net-client")]
use std::{
    collections::VecDeque,
    fmt,
    pin::Pin,
    task::{Context, Poll},
};

#[cfg(feature = "net-client")]
use futures_util::Stream;
#[cfg(feature = "net-client")]
use tokio_util::sync::CancellationToken;

#[cfg(feature = "net-client")]
use super::client::{HttpError, Response};

const DEFAULT_MAX_LINE_BYTES: usize = 8 * 1024 * 1024;
const UTF8_BOM: char = '\u{FEFF}';

/// Decoded Server-Sent Events (`text/event-stream`) frame.
#[derive(Debug, Clone, Default, PartialEq, Eq)]
pub struct SseEvent {
    pub event: Option<String>,
    pub data: String,
    pub id: Option<String>,
    pub retry: Option<u64>,
}

/// Errors produced when decoding raw SSE byte streams.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum SseError {
    #[error("SSE line exceeds maximum size of {max_bytes} bytes")]
    LineTooLarge { max_bytes: usize },
}

/// Stateful, UTF-8 chunk-split-safe Server-Sent Events (`text/event-stream`) decoder.
///
/// Buffers incomplete lines as raw bytes until `\n`, `\r\n`, or confirmed `\r` arrives,
/// guaranteeing multi-byte UTF-8 sequences split across TCP chunks are never corrupted.
#[derive(Debug)]
pub struct SseDecoder {
    raw_buf: Vec<u8>,
    max_line_bytes: usize,
    first_line: bool,
    event_type: Option<String>,
    data_lines: Vec<String>,
    last_id: Option<String>,
    retry: Option<u64>,
}

impl Default for SseDecoder {
    fn default() -> Self {
        Self::new()
    }
}

impl SseDecoder {
    pub fn new() -> Self {
        Self::with_max_line_bytes(DEFAULT_MAX_LINE_BYTES)
    }

    pub fn with_max_line_bytes(max_line_bytes: usize) -> Self {
        Self {
            raw_buf: Vec::new(),
            max_line_bytes: max_line_bytes.max(64),
            first_line: true,
            event_type: None,
            data_lines: Vec::new(),
            last_id: None,
            retry: None,
        }
    }

    fn decode_line_bytes(&mut self, bytes: &[u8]) -> Result<String, SseError> {
        if bytes.len() > self.max_line_bytes {
            return Err(SseError::LineTooLarge {
                max_bytes: self.max_line_bytes,
            });
        }
        let mut text = match std::str::from_utf8(bytes) {
            Ok(valid) => valid.to_owned(),
            Err(_) => String::from_utf8_lossy(bytes).into_owned(),
        };
        if self.first_line {
            self.first_line = false;
            if text.starts_with(UTF8_BOM) {
                text.remove(0);
            }
        }
        Ok(text)
    }

    /// Appends raw TCP bytes and extracts all complete UTF-8 lines (holding back trailing lone `\r`).
    pub fn push_lines_from_chunk(&mut self, chunk: &[u8]) -> Result<Vec<String>, SseError> {
        if chunk.is_empty() {
            return Ok(Vec::new());
        }
        self.raw_buf.extend_from_slice(chunk);
        let mut lines = Vec::new();
        let mut start = 0usize;
        let len = self.raw_buf.len();
        let mut i = 0usize;

        while i < len {
            let b = self.raw_buf[i];
            if b == b'\n' {
                let line_end = if i > start && self.raw_buf[i - 1] == b'\r' { i - 1 } else { i };
                let slice = self.raw_buf[start..line_end].to_vec();
                lines.push(self.decode_line_bytes(&slice)?);
                start = i + 1;
                i += 1;
                continue;
            }
            if b == b'\r' {
                if i + 1 < len {
                    let slice = self.raw_buf[start..i].to_vec();
                    lines.push(self.decode_line_bytes(&slice)?);
                    if self.raw_buf[i + 1] == b'\n' {
                        start = i + 2;
                        i += 2;
                    } else {
                        start = i + 1;
                        i += 1;
                    }
                    continue;
                }
                // Trailing `\r` at end of chunk: wait for next byte to disambiguate `\r\n` vs `\r`.
                break;
            }
            if i - start + 1 > self.max_line_bytes {
                self.raw_buf.clear();
                return Err(SseError::LineTooLarge {
                    max_bytes: self.max_line_bytes,
                });
            }
            i += 1;
        }

        if start > 0 {
            self.raw_buf.drain(..start);
        }
        Ok(lines)
    }

    /// Flushes any trailing unterminated line at stream EOF.
    pub fn finish_lines(&mut self) -> Result<Option<String>, SseError> {
        if self.raw_buf.is_empty() {
            return Ok(None);
        }
        let mut tail = mem::take(&mut self.raw_buf);
        if tail.last() == Some(&b'\r') {
            tail.pop();
        }
        Ok(Some(self.decode_line_bytes(&tail)?))
    }

    fn dispatch_pending(&mut self) -> Option<SseEvent> {
        if self.data_lines.is_empty() && self.event_type.is_none() && self.last_id.is_none() && self.retry.is_none() {
            return None;
        }
        let data = mem::take(&mut self.data_lines).join("\n");
        Some(SseEvent {
            event: self.event_type.take(),
            data,
            id: self.last_id.take(),
            retry: self.retry.take(),
        })
    }

    /// Feeds a single decoded SSE line (with or without trailing `\r`/`\n`), returning an event on blank dispatch line.
    pub fn push_line(&mut self, raw_line: &str) -> Option<SseEvent> {
        let mut line = raw_line.trim_end_matches(['\r', '\n']);
        if self.first_line {
            self.first_line = false;
            line = line.strip_prefix(UTF8_BOM).unwrap_or(line);
        }
        if line.is_empty() {
            return self.dispatch_pending();
        }
        if line.starts_with(':') {
            return None;
        }
        let (field, raw_val) = match line.split_once(':') {
            Some((f, v)) => (f, v.strip_prefix(' ').unwrap_or(v)),
            None => (line, ""),
        };
        match field {
            "event" => {
                self.event_type = (!raw_val.is_empty()).then(|| raw_val.to_owned());
            }
            "data" => {
                self.data_lines.push(raw_val.to_owned());
            }
            "id" => {
                if !raw_val.contains('\0') {
                    self.last_id = Some(raw_val.to_owned());
                }
            }
            "retry" => {
                if !raw_val.is_empty()
                    && raw_val.bytes().all(|b| b.is_ascii_digit())
                    && let Ok(ms) = raw_val.parse::<u64>()
                {
                    self.retry = Some(ms);
                }
            }
            _ => {}
        }
        None
    }

    /// Feeds raw bytes into the decoder and returns all complete [`SseEvent`]s emitted so far.
    pub fn push_chunk(&mut self, chunk: &[u8]) -> Result<Vec<SseEvent>, SseError> {
        let lines = self.push_lines_from_chunk(chunk)?;
        let mut events = Vec::new();
        for line in lines {
            if let Some(ev) = self.push_line(&line) {
                events.push(ev);
            }
        }
        Ok(events)
    }

    /// Flushes any trailing unterminated line and pending event fields at clean stream EOF.
    pub fn finish(&mut self) -> Result<Vec<SseEvent>, SseError> {
        let mut events = Vec::new();
        if let Some(tail) = self.finish_lines()?
            && let Some(ev) = self.push_line(&tail)
        {
            events.push(ev);
        }
        if let Some(pending) = self.dispatch_pending() {
            events.push(pending);
        }
        Ok(events)
    }
}

/// Error returned by [`drive_sse_lines`] and [`drive_sse_events`].
#[cfg(feature = "net-client")]
#[derive(Debug)]
pub enum SseDriveError<E> {
    Transport(HttpError),
    Callback(E),
}

#[cfg(feature = "net-client")]
impl<E: fmt::Display> fmt::Display for SseDriveError<E> {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Transport(err) => fmt::Display::fmt(err, f),
            Self::Callback(err) => fmt::Display::fmt(err, f),
        }
    }
}

#[cfg(feature = "net-client")]
impl<E: std::error::Error + 'static> std::error::Error for SseDriveError<E> {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Transport(err) => Some(err),
            Self::Callback(err) => Some(err),
        }
    }
}

/// Async stream of [`SseEvent`]s decoded from an HTTP [`Response`].
#[cfg(feature = "net-client")]
pub struct SseStream {
    chunks: Pin<Box<dyn Stream<Item = Result<Vec<u8>, HttpError>> + Send>>,
    decoder: SseDecoder,
    queued: VecDeque<SseEvent>,
    cancel: Option<CancellationToken>,
    eof: bool,
}

#[cfg(feature = "net-client")]
impl SseStream {
    pub(crate) fn new(chunks: Pin<Box<dyn Stream<Item = Result<Vec<u8>, HttpError>> + Send>>, cancel: Option<CancellationToken>) -> Self {
        Self {
            chunks,
            decoder: SseDecoder::new(),
            queued: VecDeque::new(),
            cancel,
            eof: false,
        }
    }

    pub async fn next_event(&mut self) -> Result<Option<SseEvent>, HttpError> {
        use futures_util::StreamExt as _;
        self.next().await.transpose()
    }
}

#[cfg(feature = "net-client")]
impl Stream for SseStream {
    type Item = Result<SseEvent, HttpError>;

    fn poll_next(mut self: Pin<&mut Self>, cx: &mut Context<'_>) -> Poll<Option<Self::Item>> {
        if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Poll::Ready(Some(Err(HttpError::Cancelled)));
        }
        if let Some(ev) = self.queued.pop_front() {
            return Poll::Ready(Some(Ok(ev)));
        }
        if self.eof {
            return Poll::Ready(None);
        }

        loop {
            if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Poll::Ready(Some(Err(HttpError::Cancelled)));
            }
            match self.chunks.as_mut().poll_next(cx) {
                Poll::Pending => return Poll::Pending,
                Poll::Ready(Some(Err(err))) => return Poll::Ready(Some(Err(err))),
                Poll::Ready(Some(Ok(chunk))) => match self.decoder.push_chunk(&chunk) {
                    Ok(events) => {
                        self.queued.extend(events);
                        if let Some(ev) = self.queued.pop_front() {
                            return Poll::Ready(Some(Ok(ev)));
                        }
                    }
                    Err(err) => return Poll::Ready(Some(Err(HttpError::Decode(err.to_string())))),
                },
                Poll::Ready(None) => {
                    self.eof = true;
                    match self.decoder.finish() {
                        Ok(events) => {
                            self.queued.extend(events);
                            return Poll::Ready(self.queued.pop_front().map(Ok));
                        }
                        Err(err) => return Poll::Ready(Some(Err(HttpError::Decode(err.to_string())))),
                    }
                }
            }
        }
    }
}

/// Drives UTF-8 chunk-split-safe SSE lines from `response` until EOF, cancellation, or `on_line` returning `Ok(true)`.
#[cfg(feature = "net-client")]
pub async fn drive_sse_lines<F, E>(response: Response, cancel: &CancellationToken, mut on_line: F) -> Result<(), SseDriveError<E>>
where
    F: FnMut(&str) -> Result<bool, E>,
{
    use futures_util::StreamExt as _;

    let mut decoder = SseDecoder::new();
    let (mut stream, req_cancel) = response.into_parts();
    loop {
        if cancel.is_cancelled() || req_cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(SseDriveError::Transport(HttpError::Cancelled));
        }
        let next = match &req_cancel {
            Some(req_tok) => tokio::select! {
                biased;
                () = cancel.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                () = req_tok.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                item = stream.next() => item,
            },
            None => tokio::select! {
                biased;
                () = cancel.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                item = stream.next() => item,
            },
        };
        let Some(chunk_res) = next else {
            if let Some(tail) = decoder.finish_lines().map_err(|e| SseDriveError::Transport(HttpError::Decode(e.to_string())))?
                && !tail.is_empty()
            {
                let _ = on_line(&tail).map_err(SseDriveError::Callback)?;
            }
            break;
        };
        let chunk = chunk_res.map_err(SseDriveError::Transport)?;
        let lines = decoder
            .push_lines_from_chunk(&chunk)
            .map_err(|e| SseDriveError::Transport(HttpError::Decode(e.to_string())))?;
        for line in lines {
            if on_line(&line).map_err(SseDriveError::Callback)? {
                return Ok(());
            }
            if cancel.is_cancelled() || req_cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Err(SseDriveError::Transport(HttpError::Cancelled));
            }
        }
    }
    Ok(())
}

/// Drives decoded [`SseEvent`] frames from `response` until EOF, cancellation, or `on_event` returning `Ok(true)`.
#[cfg(feature = "net-client")]
pub async fn drive_sse_events<F, E>(response: Response, cancel: &CancellationToken, mut on_event: F) -> Result<(), SseDriveError<E>>
where
    F: FnMut(SseEvent) -> Result<bool, E>,
{
    use futures_util::StreamExt as _;

    let mut decoder = SseDecoder::new();
    let (mut stream, req_cancel) = response.into_parts();
    loop {
        if cancel.is_cancelled() || req_cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(SseDriveError::Transport(HttpError::Cancelled));
        }
        let next = match &req_cancel {
            Some(req_tok) => tokio::select! {
                biased;
                () = cancel.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                () = req_tok.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                item = stream.next() => item,
            },
            None => tokio::select! {
                biased;
                () = cancel.cancelled() => return Err(SseDriveError::Transport(HttpError::Cancelled)),
                item = stream.next() => item,
            },
        };
        let Some(chunk_res) = next else {
            let tail_events = decoder.finish().map_err(|e| SseDriveError::Transport(HttpError::Decode(e.to_string())))?;
            for ev in tail_events {
                if on_event(ev).map_err(SseDriveError::Callback)? {
                    return Ok(());
                }
            }
            break;
        };
        let chunk = chunk_res.map_err(SseDriveError::Transport)?;
        let events = decoder
            .push_chunk(&chunk)
            .map_err(|e| SseDriveError::Transport(HttpError::Decode(e.to_string())))?;
        for ev in events {
            if on_event(ev).map_err(SseDriveError::Callback)? {
                return Ok(());
            }
            if cancel.is_cancelled() || req_cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
                return Err(SseDriveError::Transport(HttpError::Cancelled));
            }
        }
    }
    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sse_decoder_reassembles_split_utf8_and_crlf_across_byte_chunks() {
        let raw = "\u{FEFF}: keepalive\r\nevent: message_delta\r\nid: 7\r\nretry: 1500\r\ndata: 你好深度求索\r\ndata: 第二行 🚀\r\n\r\n";
        let bytes = raw.as_bytes();
        let mut decoder = SseDecoder::new();
        let mut emitted = Vec::new();

        // Feed 1 byte at a time so every multi-byte UTF-8 character and `\r\n` boundary is split.
        for b in bytes {
            emitted.extend(decoder.push_chunk(std::slice::from_ref(b)).unwrap());
        }
        emitted.extend(decoder.finish().unwrap());

        assert_eq!(
            emitted,
            vec![SseEvent {
                event: Some("message_delta".to_owned()),
                data: "你好深度求索\n第二行 🚀".to_owned(),
                id: Some("7".to_owned()),
                retry: Some(1500),
            }]
        );
    }

    #[test]
    fn sse_decoder_enforces_line_size_cap_and_flushes_eof_event() {
        let mut small = SseDecoder::with_max_line_bytes(64);
        let huge = format!("data: {}", "x".repeat(128));
        assert_eq!(small.push_chunk(huge.as_bytes()), Err(SseError::LineTooLarge { max_bytes: 64 }));

        let mut eof_dec = SseDecoder::new();
        assert!(eof_dec.push_chunk(b"data: [DONE]\n").unwrap().is_empty());
        assert_eq!(
            eof_dec.finish().unwrap(),
            vec![SseEvent {
                event: None,
                data: "[DONE]".to_owned(),
                id: None,
                retry: None,
            }]
        );
    }
}
