//! Public progress sanitization, deduplication, and optional `{"moss_progress": ...}` stream parsing.
//!
//! Mirrors `@mossai/mosslive`'s `progress.mjs` and `pi-progress.mjs` rules:
//! whitespace normalization, control/BiDi rejection, UTF-8 byte & Unicode char caps,
//! per-task deduplication, and secret scrubbing.

use std::collections::HashSet;
use std::sync::Arc;

use serde::Deserialize;
use vibevalley_kit::core::Secret;
use vibevalley_kit::sync::Mutex;

use super::error::{LiveError, LiveErrorCode};
use super::protocol::MAX_CONTENT_CHARS;

/// Default maximum UTF-8 byte length for one public progress update.
pub const MAX_PROGRESS_BYTES: usize = 600;
/// Maximum buffered line length while scanning streaming stdout for marked progress lines.
const MAX_SCANNED_LINE_BYTES: usize = 16 * 1024;

/// Options controlling how a progress update is surfaced to MOSS Live.
#[derive(Debug, Clone, Copy, Default, PartialEq, Eq)]
pub struct ProgressOptions {
    /// When `false` (default), emits `session.thinking.append` (silent context).
    /// When `true`, emits `session.commentary.append` (eligible for speech).
    pub spoken: bool,
}

impl ProgressOptions {
    pub const fn spoken() -> Self {
        Self { spoken: true }
    }
}

fn is_forbidden_char(ch: char) -> bool {
    matches!(
        ch,
        '\u{0000}'..='\u{0008}'
            | '\u{000B}'
            | '\u{000C}'
            | '\u{000E}'..='\u{001F}'
            | '\u{007F}'
            | '\u{202A}'..='\u{202E}'
            | '\u{2066}'..='\u{2069}'
    )
}

/// Normalizes and validates one public progress string against byte and character limits.
///
/// Returns `None` when empty, containing forbidden control/BiDi characters, exceeding
/// [`MAX_CONTENT_CHARS`] Unicode scalars, or exceeding `max_bytes` UTF-8 bytes.
pub fn normalize_progress_text(text: &str, max_bytes: usize) -> Result<Option<String>, LiveError> {
    if max_bytes == 0 {
        return Err(LiveError::new(LiveErrorCode::InvalidProgressLimit));
    }
    let normalized = text.split_whitespace().collect::<Vec<_>>().join(" ");
    if normalized.is_empty() || normalized.chars().any(is_forbidden_char) || normalized.chars().count() > MAX_CONTENT_CHARS || normalized.len() > max_bytes {
        return Ok(None);
    }
    Ok(Some(normalized))
}

type ReportFn = Arc<dyn Fn(String, ProgressOptions) -> bool + Send + Sync>;
type ActiveFn = Arc<dyn Fn() -> bool + Send + Sync>;

/// Thread-safe, per-task progress reporter enforcing sanitization and deduplication.
#[derive(Clone)]
pub struct ProgressSink {
    report: ReportFn,
    active: ActiveFn,
    max_bytes: usize,
    seen: Arc<Mutex<HashSet<String>>>,
}

impl std::fmt::Debug for ProgressSink {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.debug_struct("ProgressSink").field("max_bytes", &self.max_bytes).finish_non_exhaustive()
    }
}

impl ProgressSink {
    /// Builds a [`ProgressSink`] with an explicit delivery callback, active predicate, and byte cap.
    pub fn new(
        report: impl Fn(String, ProgressOptions) -> bool + Send + Sync + 'static,
        active: impl Fn() -> bool + Send + Sync + 'static,
        max_bytes: usize,
    ) -> Result<Self, LiveError> {
        if max_bytes == 0 {
            return Err(LiveError::new(LiveErrorCode::InvalidProgressLimit));
        }
        Ok(Self {
            report: Arc::new(report),
            active: Arc::new(active),
            max_bytes,
            seen: Arc::new(Mutex::new(HashSet::new())),
        })
    }

    /// Reports a silent progress milestone (`spoken = false`, `session.thinking.append`).
    ///
    /// Returns `Ok(false)` when dropped due to cancellation, completion, deduplication,
    /// or delivery backpressure; returns `Err(InvalidPublicProgress)` if `text` violates bounds.
    pub fn report(&self, text: &str) -> Result<bool, LiveError> {
        self.report_with(text, ProgressOptions::default())
    }

    /// Reports a progress milestone with explicit [`ProgressOptions`].
    pub fn report_with(&self, text: &str, options: ProgressOptions) -> Result<bool, LiveError> {
        if !(self.active)() {
            return Ok(false);
        }
        let value = normalize_progress_text(text, self.max_bytes)?.ok_or_else(|| LiveError::new(LiveErrorCode::InvalidPublicProgress))?;
        {
            let seen = self.seen.lock();
            if seen.contains(&value) {
                return Ok(false);
            }
        }
        let accepted = (self.report)(value.clone(), options);
        if accepted {
            self.seen.lock().insert(value);
        }
        Ok(accepted)
    }
}

#[derive(Deserialize)]
#[serde(deny_unknown_fields)]
struct MarkedProgressLine {
    moss_progress: String,
}

/// Incremental parser for agent output lines carrying standalone `{"moss_progress": "..."}` markers.
///
/// Mirrors `@mossai/mosslive/pi`'s `createPiProgress`: extracts public milestones,
/// filters out any line containing the configured credential, and strips marker lines
/// from the final answer text.
pub struct MarkedProgressParser {
    sink: ProgressSink,
    credential: Option<Secret>,
    max_bytes: usize,
    pending: String,
    discard_line: bool,
}

impl MarkedProgressParser {
    pub fn new(sink: ProgressSink, credential: Option<Secret>, max_bytes: usize) -> Result<Self, LiveError> {
        if max_bytes == 0 {
            return Err(LiveError::new(LiveErrorCode::InvalidProgressLimit));
        }
        Ok(Self {
            sink,
            credential,
            max_bytes,
            pending: String::new(),
            discard_line: false,
        })
    }

    pub fn reset(&mut self) {
        self.pending.clear();
        self.discard_line = false;
    }

    fn inspect_line(&self, line: &str, emit: bool) -> bool {
        let trimmed = line.trim();
        let Some(after_brace) = trimmed.strip_prefix('{') else {
            return false;
        };
        if !after_brace.trim_start().starts_with("\"moss_progress\"") {
            return false;
        }
        let Ok(parsed) = serde_json::from_str::<MarkedProgressLine>(trimmed) else {
            return true;
        };
        if let Some(secret) = &self.credential
            && !secret.expose().is_empty()
            && parsed.moss_progress.contains(secret.expose())
        {
            return true;
        }
        if emit && let Ok(Some(clean)) = normalize_progress_text(&parsed.moss_progress, self.max_bytes) {
            let _ = self.sink.report(&clean);
        }
        true
    }

    /// Feeds a streaming text chunk; completed lines carrying `moss_progress` are emitted immediately.
    pub fn push_delta(&mut self, chunk: &str) {
        for ch in chunk.chars() {
            if ch == '\n' {
                if !self.discard_line {
                    self.inspect_line(&self.pending, true);
                }
                self.pending.clear();
                self.discard_line = false;
            } else if !self.discard_line {
                self.pending.push(ch);
                if self.pending.len() > MAX_SCANNED_LINE_BYTES {
                    self.pending.clear();
                    self.discard_line = true;
                }
            }
        }
    }

    /// Strips any `{"moss_progress": ...}` lines from `text` and returns the trimmed final answer.
    pub fn finalize(&self, text: &str, emit: bool) -> String {
        text.split('\n')
            .filter(|line| !self.inspect_line(line, emit))
            .collect::<Vec<_>>()
            .join("\n")
            .trim()
            .to_owned()
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn normalize_collapses_whitespace_and_rejects_bidi_control_and_overlong() {
        assert_eq!(
            normalize_progress_text("  found\t3\nflights  ", MAX_PROGRESS_BYTES).unwrap().as_deref(),
            Some("found 3 flights")
        );
        assert_eq!(normalize_progress_text("   \n\t ", MAX_PROGRESS_BYTES).unwrap(), None);
        assert_eq!(normalize_progress_text("bad\u{0007}bell", MAX_PROGRESS_BYTES).unwrap(), None);
        assert_eq!(normalize_progress_text("bad\u{202E}rtl", MAX_PROGRESS_BYTES).unwrap(), None);
        assert_eq!(normalize_progress_text("bad\u{2066}iso", MAX_PROGRESS_BYTES).unwrap(), None);
        assert_eq!(normalize_progress_text(&"a".repeat(601), 600).unwrap(), None);
        assert_eq!(normalize_progress_text(&"a".repeat(600), 600).unwrap().map(|s| s.len()), Some(600));
        assert_eq!(normalize_progress_text(&"中".repeat(201), 600).unwrap(), None);
        assert_eq!(normalize_progress_text(&"a".repeat(2001), 4000).unwrap(), None);
    }

    #[test]
    fn progress_sink_deduplicates_and_drops_when_inactive() {
        let delivered = Arc::new(Mutex::new(Vec::<(String, bool)>::new()));
        let active = Arc::new(std::sync::atomic::AtomicBool::new(true));
        let sink = {
            let delivered = delivered.clone();
            let active = active.clone();
            ProgressSink::new(
                move |text, opts| {
                    delivered.lock().push((text, opts.spoken));
                    true
                },
                move || active.load(std::sync::atomic::Ordering::SeqCst),
                MAX_PROGRESS_BYTES,
            )
            .unwrap()
        };

        assert!(sink.report("  step   1 ").unwrap());
        assert!(!sink.report("step 1").unwrap());
        assert!(sink.report_with("step 2", ProgressOptions::spoken()).unwrap());
        assert_eq!(sink.report("   ").unwrap_err().code(), LiveErrorCode::InvalidPublicProgress);

        active.store(false, std::sync::atomic::Ordering::SeqCst);
        assert!(!sink.report("step 3").unwrap());
        assert_eq!(*delivered.lock(), vec![("step 1".into(), false), ("step 2".into(), true)]);
    }

    #[test]
    fn marked_progress_parser_emits_scrubbed_lines_and_strips_final_output() {
        let delivered = Arc::new(Mutex::new(Vec::<String>::new()));
        let sink = {
            let delivered = delivered.clone();
            ProgressSink::new(
                move |text, _| {
                    delivered.lock().push(text);
                    true
                },
                || true,
                MAX_PROGRESS_BYTES,
            )
            .unwrap()
        };
        let mut parser = MarkedProgressParser::new(sink, Some(Secret::new("sk-secret")), MAX_PROGRESS_BYTES).unwrap();
        parser.push_delta("{\"moss_progress\":\"checking ");
        parser.push_delta("status\"}\n{\"moss_progress\":\"leaked sk-secret\"}\nnormal line\n");
        let final_text = parser.finalize(
            "{\"moss_progress\":\"checking status\"}\nAll checks passed.\n{\"moss_progress\":\"done\"}",
            false,
        );
        assert_eq!(final_text, "All checks passed.");
        assert_eq!(*delivered.lock(), vec!["checking status".to_owned()]);
    }
}
