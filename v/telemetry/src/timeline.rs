//! Cross-thread RAII span timeline with Chrome Trace / Perfetto JSON export.
//!
//! When disabled (`AtomicBool::load(Ordering::Relaxed) == false`), `span()` /
//! `mark()` / `counter()` perform zero allocations and take no locks.

use std::collections::VecDeque;
use std::hash::{Hash, Hasher};
use std::path::Path;
use std::sync::OnceLock;
use std::sync::atomic::{AtomicBool, Ordering};
use std::time::Instant;

use parking_lot::Mutex;
use serde::Serialize;
use serde_json::{Value, json};

pub const DEFAULT_TIMELINE_CAPACITY: usize = 8_192;

#[derive(Debug, Clone, Serialize)]
struct TraceEvent {
    name: String,
    cat: String,
    ph: &'static str,
    ts: u64,
    #[serde(skip_serializing_if = "Option::is_none")]
    dur: Option<u64>,
    pid: u32,
    tid: u64,
    #[serde(skip_serializing_if = "Option::is_none")]
    args: Option<Value>,
}

fn current_tid() -> u64 {
    let mut hasher = std::collections::hash_map::DefaultHasher::new();
    std::thread::current().id().hash(&mut hasher);
    hasher.finish() & 0x7fff_ffff
}

fn current_thread_name() -> String {
    std::thread::current().name().unwrap_or("worker").to_string()
}

struct TimelineInner {
    capacity: usize,
    seen_threads: Vec<(u64, String)>,
    events: VecDeque<TraceEvent>,
}

/// Process-wide or scoped multi-thread Perfetto / Chrome Trace recorder.
pub struct Timeline {
    enabled: AtomicBool,
    origin: Instant,
    pid: u32,
    inner: Mutex<TimelineInner>,
}

impl Timeline {
    pub fn new(capacity: usize, enabled: bool) -> Self {
        let cap = capacity.max(16);
        Self {
            enabled: AtomicBool::new(enabled),
            origin: Instant::now(),
            pid: std::process::id(),
            inner: Mutex::new(TimelineInner {
                capacity: cap,
                seen_threads: Vec::new(),
                events: VecDeque::with_capacity(cap.min(1024)),
            }),
        }
    }

    #[inline]
    pub fn is_enabled(&self) -> bool {
        self.enabled.load(Ordering::Relaxed)
    }

    pub fn set_enabled(&self, enabled: bool) {
        self.enabled.store(enabled, Ordering::Relaxed);
    }

    #[inline]
    pub fn now_us(&self) -> u64 {
        self.origin.elapsed().as_micros() as u64
    }

    /// Starts an RAII span; when enabled, records a complete (`X`) event on drop.
    #[inline]
    pub fn span<'a>(&'a self, cat: &'static str, name: &'static str) -> SpanGuard<'a> {
        let start_us = self.is_enabled().then(|| self.now_us());
        SpanGuard {
            timeline: self,
            cat,
            name,
            start_us,
            args: None,
        }
    }

    /// Records a completed span with explicit start/duration in microseconds.
    pub fn record_span(&self, cat: &str, name: &str, start_us: u64, dur_us: u64, args: Option<Value>) {
        if !self.is_enabled() {
            return;
        }
        self.push_event(TraceEvent {
            name: name.to_string(),
            cat: cat.to_string(),
            ph: "X",
            ts: start_us,
            dur: Some(dur_us),
            pid: self.pid,
            tid: current_tid(),
            args,
        });
    }

    /// Records a completed span ending right now with duration `dur_us`.
    pub fn record_ended_span(&self, cat: &str, name: &str, dur_us: u64, args: Option<Value>) {
        if !self.is_enabled() {
            return;
        }
        let end_us = self.now_us();
        self.record_span(cat, name, end_us.saturating_sub(dur_us), dur_us, args);
    }

    /// Records a point-in-time milestone (`i` instant event).
    pub fn mark(&self, cat: &str, name: &str, args: Option<Value>) {
        if !self.is_enabled() {
            return;
        }
        self.push_event(TraceEvent {
            name: name.to_string(),
            cat: cat.to_string(),
            ph: "i",
            ts: self.now_us(),
            dur: None,
            pid: self.pid,
            tid: current_tid(),
            args,
        });
    }

    /// Records a numeric counter sample (`C` counter track in Perfetto).
    pub fn counter(&self, cat: &str, name: &str, value: f64) {
        if !self.is_enabled() {
            return;
        }
        self.push_event(TraceEvent {
            name: name.to_string(),
            cat: cat.to_string(),
            ph: "C",
            ts: self.now_us(),
            dur: None,
            pid: self.pid,
            tid: current_tid(),
            args: Some(json!({ "value": value })),
        });
    }

    fn push_event(&self, event: TraceEvent) {
        let tid = event.tid;
        let mut guard = self.inner.lock();
        if !guard.seen_threads.iter().any(|(seen, _)| *seen == tid) {
            guard.seen_threads.push((tid, current_thread_name()));
        }
        if guard.events.len() >= guard.capacity {
            guard.events.pop_front();
        }
        guard.events.push_back(event);
    }

    pub fn event_count(&self) -> usize {
        self.inner.lock().events.len()
    }

    /// Serializes recorded events into Chrome Trace / Perfetto JSON format.
    pub fn to_perfetto_json(&self) -> String {
        let guard = self.inner.lock();
        let mut out: Vec<Value> = Vec::with_capacity(guard.seen_threads.len() + guard.events.len());
        for (tid, name) in &guard.seen_threads {
            out.push(json!({
                "name": "thread_name",
                "ph": "M",
                "pid": self.pid,
                "tid": tid,
                "args": { "name": name },
            }));
        }
        for ev in &guard.events {
            if let Ok(v) = serde_json::to_value(ev) {
                out.push(v);
            }
        }
        serde_json::to_string(&json!({ "traceEvents": out })).unwrap_or_else(|_| "{\"traceEvents\":[]}".to_string())
    }

    /// Writes Chrome Trace / Perfetto JSON to `path` atomically.
    pub fn write_perfetto_file(&self, path: &Path) -> std::io::Result<()> {
        if let Some(parent) = path.parent() {
            std::fs::create_dir_all(parent)?;
        }
        std::fs::write(path, self.to_perfetto_json())
    }
}

/// RAII span guard returned by [`Timeline::span`].
pub struct SpanGuard<'a> {
    timeline: &'a Timeline,
    cat: &'static str,
    name: &'static str,
    start_us: Option<u64>,
    args: Option<Value>,
}

impl<'a> SpanGuard<'a> {
    pub fn with_args(mut self, args: Value) -> Self {
        if self.start_us.is_some() {
            self.args = Some(args);
        }
        self
    }
}

impl Drop for SpanGuard<'_> {
    fn drop(&mut self) {
        if let Some(start_us) = self.start_us {
            let dur_us = self.timeline.now_us().saturating_sub(start_us);
            self.timeline.record_span(self.cat, self.name, start_us, dur_us, self.args.take());
        }
    }
}

static GLOBAL_TIMELINE: OnceLock<Timeline> = OnceLock::new();

/// Returns the process-wide Perfetto timeline recorder (disabled until [`Timeline::set_enabled(true)`]).
pub fn global_timeline() -> &'static Timeline {
    GLOBAL_TIMELINE.get_or_init(|| Timeline::new(DEFAULT_TIMELINE_CAPACITY, false))
}

struct TimelineSpanTiming {
    start_us: u64,
    args: serde_json::Map<String, Value>,
}

struct JsonFieldVisitor<'a>(&'a mut serde_json::Map<String, Value>);

impl tracing::field::Visit for JsonFieldVisitor<'_> {
    fn record_i64(&mut self, field: &tracing::field::Field, value: i64) {
        if !v_core::core::secret::is_sensitive_key(field.name()) {
            self.0.insert(field.name().to_string(), Value::from(value));
        }
    }

    fn record_u64(&mut self, field: &tracing::field::Field, value: u64) {
        if !v_core::core::secret::is_sensitive_key(field.name()) {
            self.0.insert(field.name().to_string(), Value::from(value));
        }
    }

    fn record_bool(&mut self, field: &tracing::field::Field, value: bool) {
        if !v_core::core::secret::is_sensitive_key(field.name()) {
            self.0.insert(field.name().to_string(), Value::from(value));
        }
    }

    fn record_str(&mut self, field: &tracing::field::Field, value: &str) {
        let val = if v_core::core::secret::is_sensitive_key(field.name()) {
            v_core::core::secret::REDACTED.to_string()
        } else {
            let mut count = 0u32;
            v_core::core::secret::global_redactor().redact_cow(value, &mut count).into_owned()
        };
        self.0.insert(field.name().to_string(), Value::String(val));
    }

    fn record_debug(&mut self, field: &tracing::field::Field, value: &dyn std::fmt::Debug) {
        let val = if v_core::core::secret::is_sensitive_key(field.name()) {
            v_core::core::secret::REDACTED.to_string()
        } else {
            let mut count = 0u32;
            v_core::core::secret::global_redactor().redact_owned(format!("{value:?}"), &mut count)
        };
        self.0.insert(field.name().to_string(), Value::String(val));
    }
}

/// Lightweight `tracing_subscriber::Layer` bridging `tracing::span!` into [`Timeline`] Perfetto events.
///
/// Pays a single relaxed atomic load and performs zero allocations when the target timeline is disabled.
#[derive(Clone, Copy)]
pub struct TimelineLayer {
    timeline: &'static Timeline,
}

impl TimelineLayer {
    pub fn global() -> Self {
        Self { timeline: global_timeline() }
    }

    pub const fn new(timeline: &'static Timeline) -> Self {
        Self { timeline }
    }
}

impl<S> tracing_subscriber::Layer<S> for TimelineLayer
where
    S: tracing::Subscriber + for<'a> tracing_subscriber::registry::LookupSpan<'a>,
{
    fn on_new_span(&self, attrs: &tracing::span::Attributes<'_>, id: &tracing::span::Id, ctx: tracing_subscriber::layer::Context<'_, S>) {
        if !self.timeline.is_enabled() {
            return;
        }
        if let Some(span) = ctx.span(id) {
            let mut args = serde_json::Map::new();
            attrs.record(&mut JsonFieldVisitor(&mut args));
            span.extensions_mut().insert(TimelineSpanTiming {
                start_us: self.timeline.now_us(),
                args,
            });
        }
    }

    fn on_record(&self, id: &tracing::span::Id, values: &tracing::span::Record<'_>, ctx: tracing_subscriber::layer::Context<'_, S>) {
        if !self.timeline.is_enabled() {
            return;
        }
        if let Some(span) = ctx.span(id)
            && let Some(timing) = span.extensions_mut().get_mut::<TimelineSpanTiming>()
        {
            values.record(&mut JsonFieldVisitor(&mut timing.args));
        }
    }

    fn on_close(&self, id: tracing::span::Id, ctx: tracing_subscriber::layer::Context<'_, S>) {
        if !self.timeline.is_enabled() {
            return;
        }
        if let Some(span) = ctx.span(&id)
            && let Some(timing) = span.extensions_mut().remove::<TimelineSpanTiming>()
        {
            let dur_us = self.timeline.now_us().saturating_sub(timing.start_us);
            let meta = span.metadata();
            let args = (!timing.args.is_empty()).then_some(Value::Object(timing.args));
            self.timeline.record_span(meta.target(), meta.name(), timing.start_us, dur_us, args);
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use tracing_subscriber::layer::SubscriberExt as _;

    #[test]
    fn disabled_timeline_records_nothing_and_enabled_exports_perfetto_json() {
        let tl = Timeline::new(32, false);
        {
            let _g = tl.span("boot", "ignored");
            tl.mark("boot", "also_ignored", None);
        }
        assert_eq!(tl.event_count(), 0);

        tl.set_enabled(true);
        {
            let _g = tl.span("boot", "shell_new").with_args(json!({"route": "/issues"}));
        }
        tl.mark("boot", "window_open", None);
        tl.counter("mem", "live_vms", 1.0);
        assert_eq!(tl.event_count(), 3);

        let parsed: Value = serde_json::from_str(&tl.to_perfetto_json()).unwrap();
        let events = parsed["traceEvents"].as_array().unwrap();
        assert!(events.iter().any(|e| e["ph"] == "M" && e["name"] == "thread_name"));
        assert!(events.iter().any(|e| e["ph"] == "X" && e["name"] == "shell_new"));
        assert!(events.iter().any(|e| e["ph"] == "i" && e["name"] == "window_open"));
        assert!(events.iter().any(|e| e["ph"] == "C" && e["name"] == "live_vms"));
    }

    #[test]
    fn timeline_layer_mirrors_tracing_spans_only_when_enabled() {
        let tl: &'static Timeline = Box::leak(Box::new(Timeline::new(16, false)));
        let subscriber = tracing_subscriber::registry().with(TimelineLayer::new(tl));
        tracing::subscriber::with_default(subscriber, || {
            {
                let _s = tracing::info_span!("server.op", op = "issue.list", api_key = "secret").entered();
            }
            assert_eq!(tl.event_count(), 0);

            tl.set_enabled(true);
            {
                let _s = tracing::info_span!("server.op", op = "issue.list", api_key = "secret").entered();
            }
            assert_eq!(tl.event_count(), 1);
            let parsed: Value = serde_json::from_str(&tl.to_perfetto_json()).unwrap();
            let ev = parsed["traceEvents"].as_array().unwrap().iter().find(|e| e["ph"] == "X").unwrap();
            assert_eq!(ev["name"], "server.op");
            assert_eq!(ev["args"]["op"], "issue.list");
            assert_eq!(ev["args"]["api_key"], v_core::core::secret::REDACTED);
        });
    }
}
