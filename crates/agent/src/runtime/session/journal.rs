//! Each session's work log (`journal.ts`): the steps it took as
//! `SessionEvent`s, pushed live every 300 ms and written out to `session_event`
//! every 1.5 s while they change.

use std::collections::HashMap;
use std::sync::Arc;
use std::time::Duration;

use tokio::sync::Notify;
use tokio::task::JoinHandle as TaskHandle;
use tokio::time::Instant;
use v_core::sync::CancellationToken;
use v_core::sync::Mutex;
use vibevalley_core::i18n::t;
use vibevalley_core::rules::cut;
use vibevalley_protocol::{
    EventTokens, Outcome, SessionEvent, SessionEventKind, SessionEventListInput, SessionEventPage, SessionEventType, SessionInteractionRequest,
    SessionInteractionResolution, SessionPermissionRequest, ToolAction,
};

use crate::runtime::{RuntimeHost, Step};

pub const KEEP_EVENTS: usize = 240;
pub const MAX_STARTED_CALLS: usize = 512;
pub const TEXT_MAX: usize = 6000;
pub const ASKED_MAX: usize = 2000;
const INPUT_MAX: usize = 4000;
const OUTPUT_HEAD: usize = 2000;
const OUTPUT_TAIL: usize = 4000;
pub const PUSH_AFTER: Duration = Duration::from_millis(300);
const SAVE_AFTER: Duration = Duration::from_millis(1500);

fn clip_output(text: &str) -> String {
    let chars: Vec<char> = text.chars().collect();
    let n = chars.len();
    if n <= OUTPUT_HEAD + OUTPUT_TAIL + 40 {
        return text.to_string();
    }
    let head: String = chars[..OUTPUT_HEAD].iter().collect();
    let tail: String = chars[n - OUTPUT_TAIL..].iter().collect();
    format!(
        "{head}\n{}\n{tail}",
        t("server.session.log.clipped", &[("n", (n - OUTPUT_HEAD - OUTPUT_TAIL).into())])
    )
}

fn blank(kind: SessionEventType, text: String) -> SessionEvent {
    SessionEvent::of(SessionEventKind::from_type_and_text(kind, text))
}

/// Maps a typed OAR error code into localized user-facing copy and its settings remediation target.
#[doc(hidden)]
pub fn localize_oar_error(message: &str, code: Option<v_oar::ErrorCode>) -> (String, Option<vibevalley_protocol::Missing>) {
    match code {
        Some(v_oar::ErrorCode::MissingApiKey) => (
            vibevalley_core::i18n::t("server.runtime.missingApiKey", &[]),
            Some(vibevalley_protocol::Missing::DeepseekKey),
        ),
        None => (message.to_string(), None),
    }
}

fn append_capped(dst: &mut String, units: &mut usize, truncated: &mut bool, delta: &str, max: usize) -> bool {
    if *truncated || delta.is_empty() {
        return false;
    }
    if delta.is_ascii() && *units + delta.len() <= max {
        dst.push_str(delta);
        *units += delta.len();
        return true;
    }
    let before = dst.len();
    for ch in delta.chars() {
        let len = ch.len_utf16();
        if *units + len > max {
            dst.push('…');
            *truncated = true;
            break;
        }
        dst.push(ch);
        *units += len;
    }
    dst.len() != before
}

enum Draft {
    None,
    Text {
        event: SessionEvent,
        who: String,
        units: usize,
        truncated: bool,
    },
    /// A call whose input is not known yet.
    Tool {
        event: SessionEvent,
    },
}

type From<'a> = &'a [String];

fn call_key(from: From, call: &str) -> String {
    format!("{}|{call}", from.join("/"))
}

/// One session's log (`makeJournal`).
pub struct Journal {
    steps: Vec<SessionEvent>,
    next: i64,
    calls: HashMap<String, i64>,
    #[doc(hidden)]
    pub started: HashMap<String, i64>,
    draft: Draft,
    dirty: Vec<i64>,
    dirty_store: Vec<i64>,
    #[doc(hidden)]
    pub evicted_dirty: HashMap<i64, SessionEvent>,
    pushing: Option<Instant>,
    saving: Option<Instant>,
    urgent: bool,
    run: Option<String>,
    keep: usize,
}

impl Journal {
    pub fn new(initial: Vec<SessionEvent>) -> Journal {
        Self::new_with_next(initial, 0)
    }

    pub fn new_with_next(initial: Vec<SessionEvent>, min_next: i64) -> Journal {
        let next = initial.last().map(|e| e.seq + 1).unwrap_or(0).max(min_next);
        Journal {
            steps: initial,
            next,
            calls: HashMap::new(),
            started: HashMap::new(),
            draft: Draft::None,
            dirty: vec![],
            dirty_store: vec![],
            evicted_dirty: HashMap::new(),
            pushing: None,
            saving: None,
            urgent: false,
            run: None,
            keep: KEEP_EVENTS,
        }
    }

    fn current_draft(&self) -> Option<&SessionEvent> {
        match &self.draft {
            Draft::None => None,
            Draft::Text { event, .. } | Draft::Tool { event, .. } => Some(event),
        }
    }

    /// The log, oldest first, with what is being written last.
    pub fn entries(&self) -> Vec<SessionEvent> {
        let mut out = self.steps.clone();
        out.extend(self.current_draft().cloned());
        out
    }

    fn changed(&mut self, n: i64) {
        if !self.dirty.contains(&n) {
            self.dirty.push(n);
        }
        if !self.dirty_store.contains(&n) {
            self.dirty_store.push(n);
        }
        self.pushing.get_or_insert_with(Instant::now);
        self.saving.get_or_insert_with(Instant::now);
    }

    /// The steps changed since the last push, once their 300 ms are up (or
    /// now with `all`).
    pub fn due(&mut self, all: bool) -> Vec<SessionEvent> {
        match self.pushing {
            Some(at) if all || at.elapsed() >= PUSH_AFTER => {}
            _ => return vec![],
        }
        self.pushing = None;
        let dirty = std::mem::take(&mut self.dirty);
        let draft = self.current_draft().cloned();
        let out = dirty
            .into_iter()
            .filter_map(|n| {
                self.steps
                    .iter()
                    .rev()
                    .find(|s| s.seq == n)
                    .cloned()
                    .or_else(|| draft.clone().filter(|d| d.seq == n))
                    .or_else(|| self.evicted_dirty.get(&n).cloned())
            })
            .collect();
        self.evicted_dirty.retain(|seq, _| self.dirty_store.contains(seq));
        out
    }

    /// Collects events modified since the last DB flush (respecting `SAVE_AFTER` when `only_if_due` is set).
    pub fn take_dirty_for_save(&mut self, only_if_due: bool) -> Vec<SessionEvent> {
        if only_if_due {
            match self.saving {
                Some(at) if at.elapsed() >= SAVE_AFTER => {}
                _ => return vec![],
            }
        }
        self.saving = None;
        let dirty = std::mem::take(&mut self.dirty_store);
        if dirty.is_empty() {
            self.evicted_dirty.retain(|seq, _| self.dirty.contains(seq));
            return vec![];
        }
        let draft = self.current_draft().cloned();
        let out = dirty
            .into_iter()
            .filter_map(|n| {
                self.steps
                    .iter()
                    .rev()
                    .find(|s| s.seq == n)
                    .cloned()
                    .or_else(|| draft.clone().filter(|d| d.seq == n))
                    .or_else(|| self.evicted_dirty.get(&n).cloned())
            })
            .collect();
        self.evicted_dirty.retain(|seq, _| self.dirty.contains(seq));
        out
    }

    #[doc(hidden)]
    pub fn next_deadline(&self) -> Option<Instant> {
        match (self.pushing, self.saving) {
            (Some(p), Some(s)) => Some((p + PUSH_AFTER).min(s + SAVE_AFTER)),
            (Some(p), None) => Some(p + PUSH_AFTER),
            (None, Some(s)) => Some(s + SAVE_AFTER),
            (None, None) => None,
        }
    }

    fn parent_of(&self, from: From) -> Option<i64> {
        let (call, rest) = from.split_last()?;
        Some(self.started.get(&call_key(rest, call)).copied().unwrap_or(-1))
    }

    fn stamp(&mut self, mut step: SessionEvent, from: From) -> SessionEvent {
        step.seq = self.next;
        self.next += 1;
        step.revision = 0;
        step.time = crate::now_ms();
        step.under = self.parent_of(from);
        step.thread_id = from.last().cloned();
        step.run = self.run.clone();
        step
    }

    fn seal(&mut self) {
        if let Draft::Text { event, .. } | Draft::Tool { event, .. } = std::mem::replace(&mut self.draft, Draft::None) {
            self.append(event);
        }
    }

    fn add(&mut self, step: SessionEvent, from: From) -> i64 {
        self.seal();
        let s = self.stamp(step, from);
        let n = s.seq;
        self.append(s);
        n
    }

    fn append(&mut self, step: SessionEvent) {
        let n = step.seq;
        self.steps.push(step);
        if self.steps.len() > self.keep {
            let drop = self.steps.len() - self.keep;
            for ev in self.steps.drain(..drop) {
                if self.dirty_store.contains(&ev.seq) || self.dirty.contains(&ev.seq) {
                    self.evicted_dirty.insert(ev.seq, ev);
                }
            }
        }
        self.changed(n);
    }

    fn make_draft(&mut self, e: SessionEvent, from: From, call: Option<String>, units: usize, truncated: bool) -> i64 {
        self.seal();
        let event = self.stamp(e, from);
        let n = event.seq;
        self.draft = match call {
            Some(_) => Draft::Tool { event },
            None => Draft::Text {
                event,
                who: from.join("/"),
                units,
                truncated,
            },
        };
        self.changed(n);
        n
    }

    pub fn run_started(&mut self, id: &str) {
        self.run = Some(id.to_string());
        self.add(SessionEvent::of(SessionEventKind::RunStart { text: String::new() }), &[]);
    }

    pub fn run_ended(&mut self, id: &str, outcome: Outcome) {
        if self.run.as_deref() != Some(id) {
            return;
        }
        let text = outcome.as_str().to_string();
        self.add(SessionEvent::of(SessionEventKind::RunEnd { outcome: Some(outcome), text }), &[]);
        self.run = None;
        self.started.retain(|k, _| self.calls.contains_key(k));
    }

    pub fn asked(&mut self, text: &str, attachments: Vec<String>, send_key: Option<String>, from: From) {
        let step = SessionEvent::of(SessionEventKind::UserMessage {
            text: cut(text.trim(), ASKED_MAX),
            attachments: (!attachments.is_empty()).then_some(attachments),
            send_key,
        });
        self.add(step, from);
    }

    /// Puts the images call `call` returned on its result step (its card shows them).
    pub fn tool_images(&mut self, call: &str, attachments: Vec<String>, from: From) {
        let Some(&n) = self.started.get(&call_key(from, call)) else { return };
        let Some(result) = self
            .steps
            .iter_mut()
            .rev()
            .find(|s| matches!(&s.kind, SessionEventKind::ToolResult { call: Some(c), .. } if *c == n))
        else {
            return;
        };
        if let SessionEventKind::ToolResult { attachments: slot, .. } = &mut result.kind {
            slot.get_or_insert_with(Vec::new).extend(attachments);
        }
        result.revision += 1;
        let seq = result.seq;
        self.changed(seq);
        self.urgent = true;
    }

    /// A hook blocked the agent or failed: a quiet row naming it and what it said.
    pub fn hook_notice(&mut self, hook: &str, blocked: bool, message: &str, from: From) {
        let step = SessionEvent::of(SessionEventKind::HookNotice {
            text: message.to_string(),
            tool: (!hook.is_empty()).then(|| hook.to_string()),
            ok: blocked.then_some(false),
        });
        self.add(step, from);
        self.urgent = true;
    }

    fn run_on(&mut self, kind: SessionEventType, text: &str, from: From) {
        if text.is_empty() {
            return;
        }
        let who = from.join("/");
        if let Draft::Text {
            event,
            who: w,
            units,
            truncated,
        } = &mut self.draft
            && event.event_type() == kind
            && *w == who
        {
            if append_capped(event.text_mut(), units, truncated, text, TEXT_MAX) {
                event.revision += 1;
                let n = event.seq;
                self.changed(n);
            }
            return;
        }
        let mut buf = String::with_capacity(text.len().min(TEXT_MAX));
        let mut units = 0;
        let mut truncated = false;
        append_capped(&mut buf, &mut units, &mut truncated, text, TEXT_MAX);
        self.make_draft(blank(kind, buf), from, None, units, truncated);
    }

    pub fn said(&mut self, text: &str, from: From) {
        self.run_on(SessionEventType::AssistantMessage, text, from);
    }

    pub fn thought(&mut self, text: &str, from: From) {
        self.run_on(SessionEventType::AssistantThinking, text, from);
    }

    fn prune_started(&mut self) {
        if self.started.len() <= MAX_STARTED_CALLS {
            return;
        }
        let mut finished: Vec<(i64, String)> = self
            .started
            .iter()
            .filter(|(k, _)| !self.calls.contains_key(*k))
            .map(|(k, &seq)| (seq, k.clone()))
            .collect();
        if finished.is_empty() {
            return;
        }
        let excess = self.started.len().saturating_sub(MAX_STARTED_CALLS / 2);
        finished.sort_unstable_by_key(|(seq, _)| *seq);
        for (_, key) in finished.into_iter().take(excess) {
            self.started.remove(&key);
        }
    }

    pub fn tool_started(&mut self, call: &str, text: String, action: ToolAction, tool: &str, input: Option<String>, from: From) {
        let key = call_key(from, call);
        let step = SessionEvent::of(SessionEventKind::ToolCall {
            text,
            action: Some(action),
            action_text: Some(t(&format!("shared.action.{}", action.as_str()), &[])),
            tool: Some(tool.to_string()),
            input: input.as_deref().map(|s| cut(s, INPUT_MAX)),
            output: None,
            ok: None,
            attachments: None,
            connection: None,
        });
        let n = if input.is_some() {
            self.add(step, from)
        } else {
            self.make_draft(step, from, Some(key.clone()), 0, false)
        };
        self.calls.insert(key.clone(), n);
        self.started.insert(key, n);
        self.prune_started();
    }

    pub fn tool_ended(&mut self, call: &str, output: &str, ok: bool, from: From) {
        let key = call_key(from, call);
        let Some(n) = self.calls.remove(&key) else { return };
        let step = SessionEvent::of(SessionEventKind::ToolResult {
            call: Some(n),
            text: String::new(),
            output: (!output.trim().is_empty()).then(|| clip_output(output.trim_end())),
            ok: Some(ok),
            attachments: None,
        });
        self.add(step, from);
        self.prune_started();
    }

    pub fn note(&mut self, kind: SessionEventType, text: &str, from: From) {
        self.note_with_fix(kind, text, None, from);
    }

    pub fn note_with_fix(&mut self, kind: SessionEventType, text: &str, fix: Option<vibevalley_protocol::Missing>, from: From) {
        let step = match kind {
            SessionEventType::RunError => SessionEvent::of(SessionEventKind::RunError {
                text: text.to_string(),
                connection: None,
                fix,
            }),
            other => blank(other, text.to_string()),
        };
        self.add(step, from);
        if matches!(kind, SessionEventType::RunError) {
            self.urgent = true;
        }
    }

    /// The context was summarized: `text` is the trigger (`manual`/`auto`), `tokens.contextUsed` what is left.
    pub fn compacted(&mut self, trigger: &str, tokens_after: Option<u64>, from: From) {
        let tokens = tokens_after.map(|after| EventTokens {
            context_used: Some(i64::try_from(after).unwrap_or(i64::MAX)),
            ..Default::default()
        });
        let step = SessionEvent::of(SessionEventKind::ContextCompacted {
            text: trigger.to_string(),
            tokens,
        });
        self.add(step, from);
        self.urgent = true;
    }

    /// The labels of `option_ids` as the interaction request `request_id` named them.
    fn option_labels(&self, request_id: &str, option_ids: &[String]) -> String {
        let options = self
            .steps
            .iter()
            .rev()
            .filter_map(|s| s.interaction())
            .find(|i| i.request_id == request_id)
            .map(|i| i.options.as_slice())
            .unwrap_or_default();
        option_ids
            .iter()
            .map(|id| options.iter().find(|o| o.id == *id).map_or(id.as_str(), |o| o.label.as_str()))
            .collect::<Vec<_>>()
            .join(", ")
    }

    pub fn permission_requested(&mut self, request: SessionPermissionRequest, from: From) {
        let step = SessionEvent::of(SessionEventKind::PermissionRequest {
            text: request.summary.clone(),
            tool: Some(request.tool.clone()),
            input: request.input.clone(),
            permission: Some(request),
        });
        self.add(step, from);
        self.urgent = true;
    }

    pub fn permission_resolved(&mut self, request_id: &str, decision: &v_oar::PermissionDecision, from: From) {
        let (text, allowed) = match decision {
            v_oar::PermissionDecision::AllowOnce => ("allowOnce".to_string(), true),
            v_oar::PermissionDecision::AllowAlways => ("allowAlways".to_string(), true),
            v_oar::PermissionDecision::Deny { message } => (message.as_deref().map(str::trim).filter(|m| !m.is_empty()).unwrap_or("deny").to_string(), false),
        };
        let step = SessionEvent::of(SessionEventKind::PermissionResolved {
            text,
            ok: Some(allowed),
            permission: Some(SessionPermissionRequest {
                request_id: request_id.to_string(),
                tool: String::new(),
                summary: String::new(),
                input: None,
                plan: None,
            }),
        });
        self.add(step, from);
        self.urgent = true;
    }

    pub fn interaction_requested(&mut self, request: SessionInteractionRequest, from: From) {
        let step = SessionEvent::of(SessionEventKind::InteractionRequest {
            text: request.question.clone(),
            interaction: Some(request),
        });
        self.add(step, from);
        self.urgent = true;
    }

    pub fn interaction_resolved(&mut self, resolution: SessionInteractionResolution, from: From) {
        let text = resolution.choice.clone().unwrap_or_else(|| {
            if resolution.accepted {
                "accepted".to_string()
            } else {
                "cancelled".to_string()
            }
        });
        let step = SessionEvent::of(SessionEventKind::InteractionResolved {
            text,
            ok: Some(resolution.accepted),
            interaction_resolution: Some(resolution),
        });
        self.add(step, from);
        self.urgent = true;
    }

    pub fn usage(&mut self, tokens: EventTokens, from: From) {
        let step = SessionEvent::of(SessionEventKind::LlmUsage {
            text: String::new(),
            tokens: Some(tokens),
        });
        self.add(step, from);
        self.urgent = true;
    }

    fn take_urgent(&mut self) -> bool {
        std::mem::take(&mut self.urgent)
    }

    /// Seals what is being written.
    fn close(&mut self) {
        self.seal();
    }

    pub fn body(&self) -> String {
        serde_json::to_string(&self.steps).unwrap_or_else(|_| "[]".into())
    }
}

pub fn event_tokens_of(usage: &v_oar::Usage) -> Option<EventTokens> {
    if usage.input_tokens.is_none()
        && usage.cost_usd.is_none()
        && usage.output_tokens.is_none()
        && usage.cache_read_tokens.is_none()
        && usage.cache_write_tokens.is_none()
        && usage.reasoning_tokens.is_none()
        && usage.context_used_tokens.is_none()
        && usage.context_window_tokens.is_none()
    {
        return None;
    }
    let to_i64 = |v: Option<u64>| v.and_then(|n| i64::try_from(n).ok());
    Some(EventTokens {
        input: to_i64(usage.input_tokens).unwrap_or(0),
        cache_read: to_i64(usage.cache_read_tokens).unwrap_or(0),
        output: to_i64(usage.output_tokens).unwrap_or(0),
        cache_write: to_i64(usage.cache_write_tokens),
        reasoning: to_i64(usage.reasoning_tokens),
        context_used: to_i64(usage.context_used_tokens),
        context_window: to_i64(usage.context_window_tokens),
        cost_micros: usage.cost_usd.filter(|c| c.is_finite() && *c >= 0.0).map(|c| (c * 1_000_000.0).round() as i64),
    })
}

/// What a tool call is shown as: the command, file, pattern or address it
/// names, near the session's folder; else the tool's name.
#[doc(hidden)]
pub fn tool_detail(input: &serde_json::Value, cwd: &str) -> String {
    let pick = [
        "command",
        "CommandLine",
        "cmd",
        "file_path",
        "filePath",
        "Path",
        "TargetFile",
        "targetFile",
        "AbsolutePath",
        "absolutePath",
        "path",
        "notebook_path",
        "pattern",
        "Pattern",
        "url",
        "Url",
        "query",
        "Query",
    ];
    let found = pick.iter().find_map(|k| match &input[*k] {
        serde_json::Value::String(s) if !s.is_empty() => Some(s.clone()),
        serde_json::Value::Array(a) if !a.is_empty() => Some(a.iter().filter_map(|v| v.as_str()).collect::<Vec<_>>().join(" ")),
        _ => None,
    });
    let Some(detail) = found else { return String::new() };
    if cwd.is_empty() {
        return detail;
    }
    let prefix = format!("{}/", cwd.trim_end_matches('/'));
    let detail = detail.strip_prefix(&format!("cd {cwd} && ")).map(String::from).unwrap_or(detail);
    detail.replace(&prefix, "")
}

v_core::mirror_enum!(
    fn from_oar_tool_action(v_oar::ToolAction) -> ToolAction {
        RunCommand, ReadFile, EditFile, Search, Web, Mcp, Wait, Other
    }
);

pub(super) fn tool_action(name: &str, input: &serde_json::Value) -> ToolAction {
    from_oar_tool_action(v_oar::tool_action(name, input))
}

/// Nothing that leads out of the folder.
fn known_id(id: &str) -> bool {
    !id.is_empty() && id.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '-')
}

const CLOSED_NEXT_CACHE_CAPACITY: usize = 2048;

/// Every session's log (`Trajectory`): hot drafts in memory, full durable
/// history in `session_event` via `ctx.service.session` with cursor pagination.
pub struct Trajectory {
    host: Arc<dyn RuntimeHost>,
    open: Mutex<HashMap<String, Journal>>,
    closed_next: v_core::cache::Cache<String, i64>,
    wake: Arc<Notify>,
    worker: Mutex<Option<(CancellationToken, TaskHandle<()>)>>,
}

impl Trajectory {
    /// Opens `Trajectory` on the shared [`RuntimeHost`] and starts the event-driven pusher/flusher task.
    pub fn open(host: Arc<dyn RuntimeHost>) -> Arc<Trajectory> {
        let wake = Arc::new(Notify::new());
        let t = Arc::new(Trajectory {
            host: host.clone(),
            open: Mutex::default(),
            closed_next: v_core::cache::Cache::new(CLOSED_NEXT_CACHE_CAPACITY),
            wake: wake.clone(),
            worker: Mutex::new(None),
        });
        let weak = Arc::downgrade(&t);
        let cancel = host.task().child_token();
        let task_cancel = cancel.clone();
        let handle = host.spawn(
            "trajectory.flush",
            Box::pin(async move {
                loop {
                    if task_cancel.is_cancelled() {
                        break;
                    }
                    let Some(deadline) = weak.upgrade().map(|t| t.next_deadline()) else { return };
                    let stopped = match deadline {
                        None => tokio::select! {
                            biased;
                            _ = task_cancel.cancelled() => true,
                            _ = wake.notified() => false,
                        },
                        Some(at) if at <= Instant::now() => false,
                        Some(at) => tokio::select! {
                            biased;
                            _ = task_cancel.cancelled() => true,
                            _ = wake.notified() => false,
                            _ = tokio::time::sleep_until(at) => false,
                        },
                    };
                    if stopped {
                        break;
                    }
                    let Some(t) = weak.upgrade() else { return };
                    t.flush(false).await;
                }
                if let Some(t) = weak.upgrade() {
                    t.finish_all().await;
                }
            }),
        );
        *t.worker.lock() = Some((cancel, handle));
        t
    }

    #[doc(hidden)]
    pub fn next_deadline(&self) -> Option<Instant> {
        self.open.lock().values().filter_map(Journal::next_deadline).min()
    }

    fn notify_worker(&self) {
        self.wake.notify_one();
    }

    /// Pre-loads the stored event tail into memory if `id` is not yet open.
    pub async fn prepare(&self, id: &str) {
        if !known_id(id) || self.open.lock().contains_key(id) {
            return;
        }
        let existing_tail = self.host.session_list_events_tail(id, "", KEEP_EVENTS as i64).await.unwrap_or_default();
        let min_next = self.closed_next.get(id).unwrap_or(0);
        let mut open = self.open.lock();
        open.entry(id.to_string()).or_insert_with(|| Journal::new_with_next(existing_tail, min_next));
    }

    async fn persist_dirty(&self, writes: Vec<(String, Vec<SessionEvent>)>) {
        if writes.is_empty() {
            return;
        }
        let flat: Vec<(String, SessionEvent)> = writes
            .into_iter()
            .flat_map(|(id, events)| events.into_iter().map(move |e| (id.clone(), e)))
            .collect();
        if let Err(e) = self.host.session_upsert_events_batch(&flat).await {
            tracing::warn!(error = %e, "persisting session events failed");
        }
    }

    async fn flush_session(&self, id: &str) {
        let dirty = {
            let mut open = self.open.lock();
            open.get_mut(id).map(|j| j.take_dirty_for_save(false)).unwrap_or_default()
        };
        if !dirty.is_empty() {
            self.persist_dirty(vec![(id.to_string(), dirty)]).await;
        }
    }

    pub async fn flush(&self, all: bool) {
        let mut pushes = Vec::new();
        let mut writes = Vec::new();
        {
            let mut open = self.open.lock();
            for (id, j) in open.iter_mut() {
                for e in j.due(all) {
                    pushes.push((id.clone(), e));
                }
                let dirty = j.take_dirty_for_save(!all);
                if !dirty.is_empty() {
                    writes.push((id.clone(), dirty));
                }
            }
        }
        let at = self.host.now();
        for (id, e) in pushes {
            self.host.live_publish_session_event(at, id, e);
        }
        self.persist_dirty(writes).await;
    }

    fn with<R>(&self, id: &str, f: impl FnOnce(&mut Journal) -> R) -> Option<R> {
        if !known_id(id) {
            return None;
        }
        let (out, dirty) = {
            let min_next = self.closed_next.get(id).unwrap_or(0);
            let mut open = self.open.lock();
            let j = open.entry(id.to_string()).or_insert_with(|| Journal::new_with_next(Vec::new(), min_next));
            let out = f(j);
            (out, j.next_deadline().is_some())
        };
        if dirty {
            self.notify_worker();
        }
        Some(out)
    }

    /// Synchronous read of events currently in the open in-memory journal for `id`.
    pub fn open_events(&self, id: &str) -> Vec<SessionEvent> {
        self.open.lock().get(id).map(Journal::entries).unwrap_or_default()
    }

    /// A session's log, oldest first; a run's only when `run` is given.
    pub async fn events(&self, id: &str, run: Option<&str>) -> Option<Vec<SessionEvent>> {
        self.events_tail(id, run, 1_000_000).await
    }

    /// Bounded tail of a session's log, oldest first (up to `limit` most recent events).
    pub async fn events_tail(&self, id: &str, run: Option<&str>, limit: usize) -> Option<Vec<SessionEvent>> {
        if !known_id(id) {
            return None;
        }
        self.flush_session(id).await;
        let is_open = self.open.lock().contains_key(id);
        let run_id = run.filter(|r| !r.is_empty()).unwrap_or("");
        let max_seq = self.host.session_max_event_seq(id).await.ok().flatten()?;
        if max_seq < 0 && !is_open {
            return None;
        }
        let limit = i64::try_from(limit).unwrap_or(i64::MAX);
        let rows = self.host.session_list_events_tail(id, run_id, limit).await.ok()?;
        Some(rows)
    }

    /// Bounded slice of a session's log with `seq > after_seq`, oldest first (up to `limit` events).
    pub async fn events_after(&self, id: &str, run: Option<&str>, after_seq: i64, limit: usize) -> Option<Vec<SessionEvent>> {
        if !known_id(id) {
            return None;
        }
        self.flush_session(id).await;
        let is_open = self.open.lock().contains_key(id);
        let run_id = run.filter(|r| !r.is_empty()).unwrap_or("");
        let max_seq = self.host.session_max_event_seq(id).await.ok().flatten()?;
        if max_seq < 0 && !is_open {
            return None;
        }
        let limit = i64::try_from(limit).unwrap_or(i64::MAX);
        let rows = self.host.session_list_events_after(id, run_id, after_seq, limit).await.ok()?;
        Some(rows)
    }

    /// Cursor-paged events for `session.event.list`.
    pub async fn events_page(&self, input: &SessionEventListInput) -> Option<SessionEventPage> {
        if !known_id(&input.id) {
            return None;
        }
        self.flush_session(&input.id).await;
        let run_id = input.run.as_deref().unwrap_or("");
        let (events, has_more) = if run_id.is_empty()
            && input.after_seq.is_none()
            && let Some(recent_runs) = input.recent_runs
        {
            let max_events = input.limit.unwrap_or(1000).clamp(1, 2000);
            self.host
                .session_list_events_recent_runs(&input.id, input.before_seq, recent_runs.clamp(1, 50), max_events)
                .await
                .unwrap_or_default()
        } else {
            let limit = input.limit.unwrap_or(200).clamp(1, 1000);
            let fetch = limit + 1;
            let mut events = if let Some(after) = input.after_seq {
                self.host.session_list_events_after(&input.id, run_id, after, fetch).await.unwrap_or_default()
            } else if let Some(before) = input.before_seq {
                self.host.session_list_events_before(&input.id, run_id, before, fetch).await.unwrap_or_default()
            } else {
                self.host.session_list_events_tail(&input.id, run_id, fetch).await.unwrap_or_default()
            };
            let has_more = events.len() > limit as usize;
            if has_more {
                if input.after_seq.is_some() {
                    events.truncate(limit as usize);
                } else {
                    // Backward/tail queries returned ascending after `.reverse()`, so index 0 is the oldest extra item.
                    events.drain(0..events.len() - limit as usize);
                }
            }
            (events, has_more)
        };
        let oldest_seq = events.first().map(|e| e.seq);
        let newest_seq = events.last().map(|e| e.seq);
        let end_ms = events.last().map_or(0, |e| e.time);
        let mut trajectory = vibevalley_core::trajectory::project_trajectory(&events, end_ms);
        // A page holds only part of the log; the session's own telemetry is the fold of all of it, the same
        // one the sessions slice carries, so a run's detail and its list row never disagree.
        if run_id.is_empty()
            && let Ok(Some(whole)) = self.host.session_telemetry_for_session(&input.id).await
        {
            trajectory.telemetry = whole;
        }
        Some(SessionEventPage {
            events,
            has_more,
            oldest_seq,
            newest_seq,
            trajectory,
        })
    }

    /// Seals and flushes a session's open log to the database.
    pub async fn finish(&self, id: &str) {
        let Some(mut j) = self.open.lock().remove(id) else { return };
        j.close();
        let pushes = j.due(true);
        let dirty = j.take_dirty_for_save(false);
        self.closed_next.put(id.to_string(), j.next);
        let at = self.host.now();
        for e in pushes {
            self.host.live_publish_session_event(at, id.to_string(), e);
        }
        if !dirty.is_empty() {
            self.persist_dirty(vec![(id.to_string(), dirty)]).await;
        }
    }

    async fn finish_all(&self) {
        let ids: Vec<String> = self.open.lock().keys().cloned().collect();
        for id in ids {
            self.finish(&id).await;
        }
    }

    /// Asynchronously stops the flusher worker and seals/flushes every open log.
    pub async fn close(&self) {
        let worker = self.worker.lock().take();
        if let Some((cancel, handle)) = worker {
            cancel.cancel();
            let _ = handle.await;
        }
        self.finish_all().await;
    }

    /// The open log of `id`, for writing to it.
    pub fn with_log<R>(&self, id: &str, f: impl FnOnce(&mut Journal) -> R) -> Option<R> {
        self.with(id, f)
    }

    /// Session ids that currently have an open in-memory journal.
    pub fn open_session_ids(&self) -> Vec<String> {
        self.open.lock().keys().cloned().collect()
    }

    /// Deletes a session's log.
    pub async fn forget(&self, id: &str) {
        if !known_id(id) {
            return;
        }
        self.open.lock().remove(id);
        self.closed_next.forget(id);
        let _ = self.host.session_delete_events(id).await;
    }

    /// Async entry point that ensures the stored event tail is loaded before recording `step`.
    pub async fn step(&self, id: &str, cwd: &str, step: Step) {
        self.prepare(id).await;
        self.record_step(id, cwd, step);
    }

    /// Takes one of the board's steps for session `id` working in `cwd`.
    pub fn record_step(&self, id: &str, cwd: &str, step: Step) {
        let urgent = self
            .with(id, |j| {
                match step {
                    Step::RunStarted { run } => j.run_started(&run),
                    Step::RunEnded { run, outcome } => {
                        j.run_ended(&run, outcome);
                        j.close();
                    }
                    Step::Asked { text, attachments, send_key } => j.asked(&text, attachments, send_key, &[]),
                    Step::ToolStarted {
                        call,
                        name,
                        action,
                        detail,
                        input,
                        from,
                    } => {
                        let text = if detail.is_empty() { name.clone() } else { detail };
                        j.tool_started(&call, text, action, &name, input, &from);
                    }
                    Step::ToolImages { call, from, attachments } => j.tool_images(&call, attachments, &from),
                    Step::Agent(event) => {
                        let from = event.agent_path.as_slice();
                        use v_oar::EventKind as K;
                        match event.kind {
                            K::TextDelta { text } => j.said(&text, from),
                            K::ThinkingDelta { text } => j.thought(&text, from),
                            K::ToolCallStarted { id: call, name, input } => {
                                let detail = tool_detail(&input, cwd);
                                let text = if detail.is_empty() { name.clone() } else { detail };
                                let action = tool_action(&name, &input);
                                let input = match &input {
                                    serde_json::Value::Null => None,
                                    serde_json::Value::String(s) => Some(s.clone()),
                                    v => Some(v.to_string()),
                                };
                                j.tool_started(&call, text, action, &name, input, from);
                            }
                            K::ToolCallFinished { id: call, ok, output } => j.tool_ended(&call, &output, ok, from),
                            K::PermissionRequested {
                                request_id,
                                tool,
                                input,
                                summary,
                            } => {
                                let req = SessionPermissionRequest {
                                    request_id,
                                    tool,
                                    summary,
                                    input: super::workspace::clip_json_input(&input),
                                    plan: None,
                                };
                                j.permission_requested(req, from);
                            }
                            K::PlanProposed { request_id, plan } => j.permission_requested(super::workspace::plan_request(request_id, plan), from),
                            K::ContextCompacted { trigger, tokens_after, .. } => j.compacted(&trigger, tokens_after, from),
                            K::HookNotice { hook, blocked, message } => j.hook_notice(&hook, blocked, &message, from),
                            K::PermissionResolved { request_id, decision } => j.permission_resolved(&request_id, &decision, from),
                            K::InteractionRequested {
                                request_id,
                                question,
                                options,
                                allow_custom,
                                header,
                                multi_select,
                            } => {
                                let req = SessionInteractionRequest {
                                    request_id,
                                    question,
                                    options: super::workspace::map_interaction_options(options),
                                    allow_custom,
                                    header,
                                    multi_select,
                                };
                                j.interaction_requested(req, from);
                            }
                            K::InteractionResolved { request_id, decision } => {
                                let resolution = match decision {
                                    v_oar::InteractionDecision::Select { option_id } => SessionInteractionResolution {
                                        choice: Some(j.option_labels(&request_id, std::slice::from_ref(&option_id))),
                                        request_id,
                                        accepted: true,
                                    },
                                    v_oar::InteractionDecision::SelectMany { option_ids } => SessionInteractionResolution {
                                        choice: Some(j.option_labels(&request_id, &option_ids)),
                                        request_id,
                                        accepted: true,
                                    },
                                    v_oar::InteractionDecision::Custom { text } => SessionInteractionResolution {
                                        request_id,
                                        accepted: true,
                                        choice: Some(text),
                                    },
                                    v_oar::InteractionDecision::Cancel => SessionInteractionResolution {
                                        request_id,
                                        accepted: false,
                                        choice: None,
                                    },
                                };
                                j.interaction_resolved(resolution, from);
                            }
                            K::TurnFinished { usage, .. } if from.is_empty() => {
                                if let Some(tokens) = event_tokens_of(&usage) {
                                    j.usage(tokens, from);
                                }
                            }
                            K::Question { text } => j.said(&text, from),
                            K::Error { message, code } => {
                                let (text, fix) = localize_oar_error(&message, code);
                                j.note_with_fix(SessionEventType::RunError, &text, fix, from);
                            }
                            _ => {}
                        }
                    }
                }
                if j.take_urgent() { j.due(true) } else { vec![] }
            })
            .unwrap_or_default();
        if !urgent.is_empty() {
            let at = self.host.now();
            for e in urgent {
                self.host.live_publish_session_event(at, id.to_string(), e);
            }
        }
    }
}
