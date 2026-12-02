use std::fs::{File, OpenOptions};
use std::io::{BufReader, BufWriter, Read, Seek, SeekFrom, Write};
use std::os::unix::fs::OpenOptionsExt;
use std::path::{Path, PathBuf};
use std::sync::Arc;

use serde::{Deserialize, Serialize};
use vibevalley_kit::sync::Mutex;

use crate::voyage::{Header, Kind, Reader, Record, Writer, now_ms};
use crate::{AgentError, Event, EventKind, Result};

const TAIL_READ_BYTES: u64 = 64 * 1024;
const WRITER_BUF_CAPACITY: usize = 16 * 1024;

#[derive(Debug, Clone, PartialEq, Eq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct RecordHeader {
    pub format: String,
    pub runtime: String,
    pub model: Option<String>,
    pub cwd: PathBuf,
    pub session_id: String,
    pub started_at: u64,
    pub recorder: String,
}

pub struct RecordFile {
    path: PathBuf,
    file: File,
    last: Option<u64>,
    has_header: bool,
}

fn recover_last_seq(file: &mut File, len: u64) -> Result<Option<u64>> {
    // Validate the voyage header on line 1 without scanning the full file.
    file.seek(SeekFrom::Start(0)).map_err(|e| AgentError::Io(e.to_string()))?;
    let _ = Reader::new(BufReader::new(&*file))?;

    let start = len.saturating_sub(TAIL_READ_BYTES);
    file.seek(SeekFrom::Start(start)).map_err(|e| AgentError::Io(e.to_string()))?;
    let mut buf = Vec::with_capacity((len - start) as usize);
    file.read_to_end(&mut buf).map_err(|e| AgentError::Io(e.to_string()))?;

    let trimmed_len = buf.iter().rposition(|b| !matches!(b, b'\n' | b'\r' | b' ' | b'\t')).map_or(0, |idx| idx + 1);
    let trimmed = &buf[..trimmed_len];
    if trimmed.is_empty() {
        return Ok(None);
    }

    match trimmed.iter().rposition(|&b| b == b'\n') {
        Some(pos) => {
            let last_line = &trimmed[pos + 1..];
            if let Ok(rec) = serde_json::from_slice::<Record>(last_line)
                && rec.seq <= i64::MAX as u64
                && !rec.session_id.trim().is_empty()
            {
                return Ok(Some(rec.seq));
            }
        }
        None if start == 0 => {
            // Entire file is a single non-empty line, already validated as the header.
            return Ok(None);
        }
        None => {}
    }

    // Fallback when the last line exceeds `TAIL_READ_BYTES` or tail parse fails.
    file.seek(SeekFrom::Start(0)).map_err(|e| AgentError::Io(e.to_string()))?;
    let mut reader = Reader::new(BufReader::new(&*file))?;
    let mut last = None;
    while let Some(r) = reader.read()? {
        last = Some(r.seq);
    }
    Ok(last)
}

pub fn open_file(path: Option<&Path>) -> Result<Option<RecordFile>> {
    let Some(path) = path else { return Ok(None) };
    let mut file = OpenOptions::new()
        .create(true)
        .mode(0o600)
        .read(true)
        .append(true)
        .open(path)
        .map_err(|e| AgentError::Io(format!("{}: {e}", path.display())))?;
    let len = file.metadata().map_err(|e| AgentError::Io(e.to_string()))?.len();
    let has_header = len != 0;
    let last = if has_header {
        let seq = recover_last_seq(&mut file, len)?;
        file.seek(SeekFrom::End(0)).map_err(|e| AgentError::Io(e.to_string()))?;
        seq
    } else {
        None
    };
    Ok(Some(RecordFile {
        path: path.to_path_buf(),
        file,
        last,
        has_header,
    }))
}

#[derive(Clone)]
struct SharedBufWriter(Arc<Mutex<BufWriter<File>>>);

impl Write for SharedBufWriter {
    fn write(&mut self, buf: &[u8]) -> std::io::Result<usize> {
        self.0.lock().write(buf)
    }

    fn flush(&mut self) -> std::io::Result<()> {
        self.0.lock().flush()
    }
}

fn should_flush(rec: &Record) -> bool {
    rec.kind == Kind::Control
        || matches!(rec.frame_type.as_str(), "turn_ended" | "exited")
        || rec.events.iter().any(|e| matches!(e["kind"].as_str(), Some("turn_ended" | "exited")))
        || rec
            .native_events
            .iter()
            .any(|e| matches!(e.kind, EventKind::TurnFinished { .. } | EventKind::SessionEnded))
}

pub struct Recorder {
    path: PathBuf,
    file: Option<RecordFile>,
    buf: Option<SharedBufWriter>,
    writer: Option<Writer<SharedBufWriter>>,
    header: Header,
    base: u64,
}
impl Recorder {
    pub fn start(file: Option<RecordFile>, runtime: &str, session_id: &str, cwd: &Path, model: Option<&str>) -> Option<Self> {
        let file = file?;
        let path = file.path.clone();
        let base = file.last.map_or(0, |s| s + 1);
        let mut header = Header::new(runtime, session_id, now_ms());
        header.metadata.insert("cwd".into(), cwd.to_string_lossy().into_owned());
        if let Some(model) = model {
            header.metadata.insert("model".into(), model.into());
        }
        header
            .metadata
            .insert("recorder".into(), concat!("vibevalley-oar/", env!("CARGO_PKG_VERSION")).into());
        Some(Self {
            path,
            file: Some(file),
            buf: None,
            writer: None,
            header,
            base,
        })
    }
    pub(crate) fn path(&self) -> &Path {
        &self.path
    }
    pub(crate) fn base(&self) -> u64 {
        self.base
    }
    pub fn flush(&mut self) -> Result<()> {
        if let Some(buf) = &self.buf {
            buf.0.lock().flush().map_err(|e| AgentError::Io(e.to_string()))?;
        }
        Ok(())
    }
    pub fn write(&mut self, rec: &Record) -> Result<()> {
        if let Some(file) = self.file.take() {
            let shared = SharedBufWriter(Arc::new(Mutex::new(BufWriter::with_capacity(WRITER_BUF_CAPACITY, file.file))));
            let writer = if file.has_header {
                Writer::from_existing(shared.clone(), file.last)
            } else {
                Writer::new(shared.clone(), self.header.clone())?
            };
            self.buf = Some(shared);
            self.writer = Some(writer);
        }
        let mut persisted = rec.clone();
        persisted.seq += self.base;
        persisted.trace_id = crate::voyage::normalize_trace_id(persisted.trace_id);
        self.writer.as_mut().expect("opened recorder").write(&persisted)?;
        if should_flush(rec) {
            self.flush()?;
        }
        Ok(())
    }
}

impl Drop for Recorder {
    fn drop(&mut self) {
        if let Some(buf) = &self.buf {
            let _ = buf.0.lock().flush();
        }
    }
}

pub(crate) fn read_session_records(path: &Path, base: u64, count: u64) -> Vec<Record> {
    if count == 0 {
        return Vec::new();
    }
    let Ok(file) = File::open(path) else {
        return Vec::new();
    };
    let Ok(mut reader) = Reader::new(BufReader::new(file)) else {
        return Vec::new();
    };
    let end = base.saturating_add(count);
    let mut out = Vec::new();
    while let Ok(Some(mut rec)) = reader.read() {
        if rec.seq >= base && rec.seq < end {
            rec.seq -= base;
            out.push(rec);
        }
    }
    out
}

pub fn read_record_with_header(path: &Path) -> Result<(Option<RecordHeader>, Vec<Event>)> {
    let file = File::open(path).map_err(|e| AgentError::Io(e.to_string()))?;
    let mut reader = Reader::new(BufReader::new(file))?;
    let mut events = vec![];
    while let Some(row) = reader.read()? {
        events.extend(row.native_events);
    }
    let h = reader.header;
    Ok((
        Some(RecordHeader {
            format: h.format,
            runtime: h.runtime,
            model: h.metadata.get("model").cloned(),
            cwd: PathBuf::from(h.metadata.get("cwd").cloned().unwrap_or_default()),
            session_id: h.session_id,
            started_at: h.created_at,
            recorder: h.metadata.get("recorder").cloned().unwrap_or_default(),
        }),
        events,
    ))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn buffered_recorder_flushes_and_tail_reopen_handles_small_large_and_header_only_files() {
        let dir = tempfile::tempdir().unwrap();

        // 1. Header-only file reopens cleanly with `last == None`.
        let header_only = dir.path().join("header_only.jsonl");
        {
            let f = File::create(&header_only).unwrap();
            let _w = Writer::new(f, Header::new("scripted", "s-hdr", 100)).unwrap();
        }
        let reopened_hdr = open_file(Some(&header_only)).unwrap().unwrap();
        assert!(reopened_hdr.has_header);
        assert_eq!(reopened_hdr.last, None);

        // 2. Buffered writes flush on explicit flush and drop; tail reopen recovers last_seq.
        let path = dir.path().join("session.jsonl");
        {
            let file = open_file(Some(&path)).unwrap();
            let mut rec = Recorder::start(file, "scripted", "s1", dir.path(), None).unwrap();
            let mut r0 = Record::new(Kind::Frame, "s1".into(), 100);
            r0.seq = 0;
            r0.frame_type = "text_delta".into();
            rec.write(&r0).unwrap();

            let mut r1 = Record::new(Kind::Frame, "s1".into(), 101);
            r1.seq = 1;
            r1.frame_type = "text_delta".into();
            rec.write(&r1).unwrap();
            rec.flush().unwrap();

            let reopened = open_file(Some(&path)).unwrap().unwrap();
            assert!(reopened.has_header);
            assert_eq!(reopened.last, Some(1));
        }

        // 3. Large trailing record (>64 KiB) falls back to full read cleanly.
        {
            let file = open_file(Some(&path)).unwrap();
            let mut rec = Recorder::start(file, "scripted", "s1", dir.path(), None).unwrap();
            assert_eq!(rec.base(), 2);
            let mut big = Record::new(Kind::Frame, "s1".into(), 102);
            big.seq = 0;
            big.frame_type = "raw_chunk".into();
            big.raw = vec![b'x'; 80 * 1024];
            rec.write(&big).unwrap();
        }
        let reopened_big = open_file(Some(&path)).unwrap().unwrap();
        assert!(reopened_big.has_header);
        assert_eq!(reopened_big.last, Some(2));
    }
}
