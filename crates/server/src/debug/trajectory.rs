//! Read-only trajectory inspector across IssueSession, WorkspaceChat, and
//! Orchestrator trajectories, joining SQLite `session_event` rows, live
//! DB/`LiveState` state, and on-disk `oar-voyage/3` JSONL records.

use std::collections::{BTreeMap, BTreeSet, HashMap};
use std::io::BufReader;
use std::path::{Path, PathBuf};

use serde::Serialize;
use serde_json::{Value, json};
use vibevalley_agent::durable::{Store, Task, TaskStatus};
use vibevalley_agent::eval::{EvalProfile, ReplaySpec};
use vibevalley_oar::voyage::{Header as VoyageHeader, Kind as VoyageKind, Reader as VoyageReader, Record as VoyageRecord};
use vibevalley_oar::{EventKind as OarEventKind, StopReason};
use vibevalley_protocol::{
    ApiError, BizCode, DebugTrajectoryDetail, DebugTrajectoryExportRequest, DebugTrajectoryExportResult, DebugTrajectoryGetRequest, DebugTrajectoryKind,
    DebugTrajectoryRawEntry, DebugTrajectorySubagentNode, DebugTrajectorySummary, DebugTrajectoryTurn, EventTokens, Issue, ORCHESTRATOR_RUNTIME, Phase,
    Session, SessionController, SessionEvent, SessionEventType, SessionSubagents, SubagentStatus,
};

use super::collector::clip_utf8;
use super::redact::{Redactor, contains_ascii_ci};
use super::types::DebugDataSource;
use crate::context::ApiResultExt as _;
use crate::runtime::session::journal::event_tokens_of;

const RAW_PAYLOAD_MAX_BYTES: usize = 4096;
const SILENT_ERROR_MARKERS: [&str; 6] = [
    "QUOTA_EXHAUSTED",
    "INVALID_THINKING_SIGNATURE",
    "RESOURCE_EXHAUSTED",
    "RATE_LIMIT_EXCEEDED",
    "OVERLOADED_ERROR",
    "CONTEXT_LENGTH_EXCEEDED",
];

/// Minimal per-session metadata extracted under a brief `state snapshot` lock so
/// disk/JSONL and SQLite I/O run strictly outside the snapshot lock.
#[derive(Debug, Clone, Default)]
pub(crate) struct SessionStateMeta {
    pub exists: bool,
    pub is_orchestrator: bool,
    pub is_issue_session: bool,
    pub in_issue_history: bool,
    pub runtime: Option<String>,
    pub status: Option<&'static str>,
    pub updated_at: i64,
    pub title: Option<String>,
    pub subagents: Option<SessionSubagents>,
}

#[derive(Debug, Default)]
pub(crate) struct StateTrajectoryIndex {
    pub sessions: HashMap<String, SessionStateMeta>,
    pub known_ids: BTreeSet<String>,
}

pub(crate) fn is_safe_id(id: &str) -> bool {
    !id.is_empty() && !id.contains('/') && !id.contains('\\') && !id.contains("..") && id != "."
}

pub(crate) fn phase_status_str(phase: &Phase) -> &'static str {
    match phase {
        Phase::Working(_) => "working",
        Phase::Done(_) => "done",
        Phase::Failed(_) => "failed",
        Phase::Resting(_) => "resting",
        Phase::Closed(_) => "closed",
    }
}

pub(crate) fn classify_live_session(session: &Session, orchestrator_ids: &[String], in_issue_history: bool) -> DebugTrajectoryKind {
    if session.is_orchestrator() || session.controller == SessionController::Daemon || orchestrator_ids.iter().any(|o| o == &session.id) {
        return DebugTrajectoryKind::Orchestrator;
    }
    if session.is_board_worker() || in_issue_history {
        return DebugTrajectoryKind::IssueSession;
    }
    DebugTrajectoryKind::WorkspaceChat
}

fn classify_meta(id: &str, meta: Option<&SessionStateMeta>, orchestrator_ids: &[String], voyage_header: Option<&VoyageHeader>) -> DebugTrajectoryKind {
    if meta.is_some_and(|m| m.is_orchestrator) || orchestrator_ids.iter().any(|o| o == id) || voyage_header.is_some_and(|h| h.runtime == ORCHESTRATOR_RUNTIME) {
        return DebugTrajectoryKind::Orchestrator;
    }
    if meta.is_some_and(|m| m.is_issue_session || m.in_issue_history) {
        return DebugTrajectoryKind::IssueSession;
    }
    DebugTrajectoryKind::WorkspaceChat
}

fn session_state_meta(session: Option<&Session>, linked_issue: Option<(i64, &str)>, exec_issue: Option<(i64, &str)>) -> SessionStateMeta {
    let title = if let Some(s) = session {
        if let Some((num, t)) = linked_issue {
            Some(format!("#{num} {t}"))
        } else if !s.name.trim().is_empty() {
            Some(s.name.clone())
        } else {
            exec_issue.map(|(num, t)| format!("#{num} {t}"))
        }
    } else {
        linked_issue.or(exec_issue).map(|(num, t)| format!("#{num} {t}"))
    };
    SessionStateMeta {
        exists: session.is_some(),
        is_orchestrator: session.is_some_and(|s| s.is_orchestrator() || s.controller == SessionController::Daemon),
        is_issue_session: session.is_some_and(|s| s.is_board_worker() || linked_issue.is_some()),
        in_issue_history: exec_issue.is_some(),
        runtime: session.map(|s| s.runtime.clone()),
        status: session.map(|s| phase_status_str(&s.phase)),
        updated_at: session.map(|s| s.last_run.as_ref().map_or(s.hired_at, |r| r.at.max(s.hired_at))).unwrap_or(0),
        title,
        subagents: session.and_then(|s| s.subagents.clone()),
    }
}

pub(crate) fn extract_session_meta(issues: &[Issue], sessions: &[Session], id: &str) -> Option<SessionStateMeta> {
    let session = sessions.iter().find(|s| s.id == id);
    let exec_issue = issues
        .iter()
        .find(|i| i.executions().any(|e| e.session() == id))
        .map(|i| (i.number, i.title.as_str()));
    if session.is_none() && exec_issue.is_none() {
        return None;
    }
    let linked_issue = vibevalley_protocol::session_issue(issues, id)
        .map(|i| (i.number, i.title.as_str()))
        .or(exec_issue);
    Some(session_state_meta(session, linked_issue, exec_issue))
}

pub(crate) fn extract_trajectory_index(issues: &[Issue], sessions: &[Session]) -> StateTrajectoryIndex {
    let mut index = StateTrajectoryIndex::default();
    let issue_by_id: HashMap<&str, (i64, &str)> = issues.iter().map(|i| (i.id.as_str(), (i.number, i.title.as_str()))).collect();
    let mut exec_issue: HashMap<&str, (i64, &str)> = HashMap::new();
    for issue in issues {
        for exec in issue.executions() {
            let sid = exec.session();
            exec_issue.entry(sid).or_insert((issue.number, issue.title.as_str()));
            index.known_ids.insert(sid.to_string());
        }
    }

    for s in sessions {
        index.known_ids.insert(s.id.clone());
        let linked_exec = exec_issue.get(s.id.as_str()).copied();
        let linked_issue = vibevalley_protocol::session_issue_id(issues, &s.id).and_then(|id| issue_by_id.get(id).copied());
        index.sessions.insert(s.id.clone(), session_state_meta(Some(s), linked_issue, linked_exec));
    }

    for (sid, issue_ref) in exec_issue {
        index
            .sessions
            .entry(sid.to_string())
            .or_insert_with(|| session_state_meta(None, None, Some(issue_ref)));
    }

    index
}

async fn voyage_record_path_async(home: &Path, id: &str) -> Option<PathBuf> {
    if !is_safe_id(id) {
        return None;
    }
    let candidate = vibevalley_protocol::home::records_dir(home).join(format!("{id}.jsonl"));
    tokio::fs::metadata(&candidate).await.is_ok_and(|m| m.is_file()).then_some(candidate)
}

async fn scan_record_ids_async(home: &Path) -> Vec<String> {
    let mut ids = Vec::new();
    let dir = vibevalley_protocol::home::records_dir(home);
    let Ok(mut entries) = tokio::fs::read_dir(&dir).await else {
        return ids;
    };
    while let Ok(Some(entry)) = entries.next_entry().await {
        let path = entry.path();
        if path.extension().is_some_and(|e| e == "jsonl")
            && let Some(stem) = path.file_stem().and_then(|s| s.to_str())
            && is_safe_id(stem)
        {
            ids.push(stem.to_string());
        }
    }
    ids
}

struct LoadedVoyage {
    header: VoyageHeader,
    records: Vec<VoyageRecord>,
}

async fn load_voyage_async(home: &Path, id: &str) -> Option<LoadedVoyage> {
    let path = voyage_record_path_async(home, id).await?;
    let file = tokio::fs::File::open(&path).await.ok()?.into_std().await;
    vibevalley_kit::task::spawn_blocking(move || {
        let mut reader = VoyageReader::new(BufReader::new(file)).ok()?;
        let header = reader.header.clone();
        let mut records = Vec::new();
        while let Ok(Some(rec)) = reader.read() {
            records.push(rec);
        }
        Some(LoadedVoyage { header, records })
    })
    .await
    .ok()
    .flatten()
}

fn merge_tokens(dst: &mut Option<EventTokens>, src: &EventTokens) {
    match dst {
        None => *dst = Some(src.clone()),
        Some(acc) => {
            acc.input += src.input;
            acc.cache_read += src.cache_read;
            acc.output += src.output;
            if let Some(v) = src.cache_write {
                acc.cache_write = Some(acc.cache_write.unwrap_or(0) + v);
            }
            if let Some(v) = src.reasoning {
                acc.reasoning = Some(acc.reasoning.unwrap_or(0) + v);
            }
            if let Some(v) = src.context_used {
                acc.context_used = Some(acc.context_used.map_or(v, |cur| cur.max(v)));
            }
            if let Some(v) = src.context_window {
                acc.context_window = Some(acc.context_window.map_or(v, |cur| cur.max(v)));
            }
        }
    }
}

fn tokens_from_voyage_record(rec: &VoyageRecord) -> Option<EventTokens> {
    let mut total: Option<EventTokens> = None;
    for native in &rec.native_events {
        if let OarEventKind::TurnFinished { usage, .. } = &native.kind
            && let Some(t) = event_tokens_of(usage)
        {
            merge_tokens(&mut total, &t);
        }
    }
    if total.is_some() {
        return total;
    }
    for ev in &rec.events {
        if ev.get("kind").and_then(Value::as_str) == Some("usage")
            && let Some(tok) = ev.pointer("/usage/tokens").and_then(Value::as_object)
        {
            let input = tok.get("inputTokens").and_then(Value::as_i64).unwrap_or(0);
            let output = tok.get("outputTokens").and_then(Value::as_i64).unwrap_or(0);
            let cache_read = tok.get("cacheReadTokens").and_then(Value::as_i64).unwrap_or(0);
            let cache_write = tok.get("cacheWriteTokens").and_then(Value::as_i64);
            let reasoning = tok.get("reasoningTokens").and_then(Value::as_i64);
            let context_used = tok.get("contextUsedTokens").and_then(Value::as_i64);
            let context_window = tok.get("contextWindowTokens").and_then(Value::as_i64);
            merge_tokens(
                &mut total,
                &EventTokens {
                    input,
                    cache_read,
                    output,
                    cache_write,
                    reasoning,
                    context_used,
                    context_window,
                    cost_micros: None,
                },
            );
        }
    }
    total
}

fn push_unique_error(errors: &mut Vec<String>, msg: String) {
    let trimmed = msg.trim();
    if !trimmed.is_empty() && !errors.iter().any(|existing| existing == trimmed) {
        errors.push(trimmed.to_string());
    }
}

fn raw_may_contain_step_type(text: &str) -> bool {
    text.contains("step_type") || text.contains("stepType") || text.contains("CORTEX_STEP_TYPE_ERROR_MESSAGE")
}

fn contains_step_type_17(text: &str) -> bool {
    text.contains("\"step_type\":17")
        || text.contains("\"step_type\": 17")
        || text.contains("\"stepType\":17")
        || text.contains("\"stepType\": 17")
        || text.contains("step_type = 17")
        || text.contains("step_type=17")
        || text.contains("CORTEX_STEP_TYPE_ERROR_MESSAGE")
}

fn text_has_silent_error(text: &str) -> bool {
    if text.is_empty() {
        return false;
    }
    if contains_step_type_17(text) {
        return true;
    }
    let bytes = text.as_bytes();
    SILENT_ERROR_MARKERS.iter().any(|marker| contains_ascii_ci(bytes, marker.as_bytes()))
}

fn value_has_silent_error_text(val: &Value) -> bool {
    match val {
        Value::String(s) => text_has_silent_error(s),
        Value::Array(items) => items.iter().any(value_has_silent_error_text),
        Value::Object(map) => map.iter().any(|(k, v)| text_has_silent_error(k) || value_has_silent_error_text(v)),
        Value::Null | Value::Bool(_) | Value::Number(_) => false,
    }
}

fn value_has_step_type_17(val: &Value) -> bool {
    match val {
        Value::Object(map) => {
            for (k, v) in map {
                if (k == "step_type" || k == "stepType")
                    && (v.as_i64() == Some(17) || v.as_str() == Some("17") || v.as_str() == Some("CORTEX_STEP_TYPE_ERROR_MESSAGE"))
                {
                    return true;
                }
                if value_has_step_type_17(v) {
                    return true;
                }
            }
            false
        }
        Value::Array(items) => items.iter().any(value_has_step_type_17),
        Value::Null | Value::Bool(_) | Value::Number(_) | Value::String(_) => false,
    }
}

/// Shared silent-error detector driving both boolean summary scanning (short-circuiting)
/// and redacted detail error collection so summary and detail views cannot drift.
enum SilentErrorMatcher<'a> {
    Any(&'a mut bool),
    Collect {
        redactor: &'a Redactor,
        redacted_count: &'a mut u32,
        out: &'a mut Vec<String>,
    },
}

impl SilentErrorMatcher<'_> {
    fn is_done(&self) -> bool {
        matches!(self, Self::Any(found) if **found)
    }

    fn record_static(&mut self, msg: &str) {
        match self {
            Self::Any(found) => **found = true,
            Self::Collect { out, .. } => push_unique_error(out, msg.to_owned()),
        }
    }

    fn record_raw(&mut self, msg: &str) {
        if msg.trim().is_empty() {
            return;
        }
        match self {
            Self::Any(found) => **found = true,
            Self::Collect { redactor, redacted_count, out } => {
                let clean = redactor.redact_str(msg, redacted_count);
                push_unique_error(out, clean);
            }
        }
    }

    fn scan_text(&mut self, text: &str, already_redacted: bool) {
        if self.is_done() || text.is_empty() {
            return;
        }
        match self {
            Self::Any(found) => {
                if text_has_silent_error(text) {
                    **found = true;
                }
            }
            Self::Collect { redactor, redacted_count, out } => {
                let clean = if already_redacted {
                    std::borrow::Cow::Borrowed(text)
                } else {
                    redactor.redact_cow(text, redacted_count)
                };
                if contains_step_type_17(&clean) {
                    push_unique_error(out, "step_type=17 error step detected".into());
                }
                let bytes = clean.as_bytes();
                for marker in SILENT_ERROR_MARKERS {
                    if contains_ascii_ci(bytes, marker.as_bytes()) {
                        let (snippet, _) = clip_utf8(&clean, 160);
                        push_unique_error(out, format!("{marker}: {snippet}"));
                    }
                }
            }
        }
    }

    fn scan_session_event(&mut self, ev: &SessionEvent, already_redacted: bool) {
        if self.is_done() {
            return;
        }
        if ev.is_failure() {
            self.record_static(ev.summary());
            if self.is_done() {
                return;
            }
        }
        self.scan_text(ev.text(), already_redacted);
        if let Some(output) = ev.output() {
            self.scan_text(output, already_redacted);
        }
    }

    fn scan_voyage_record(&mut self, rec: &VoyageRecord, clean_raw: Option<&str>) {
        if self.is_done() {
            return;
        }
        for native in &rec.native_events {
            match &native.kind {
                OarEventKind::Error { message, .. } => self.record_raw(message),
                OarEventKind::TurnFinished { reason: StopReason::Error, .. } => self.record_static("turn_finished: error"),
                OarEventKind::SessionStarted { .. }
                | OarEventKind::TurnStarted { .. }
                | OarEventKind::TextDelta { .. }
                | OarEventKind::ThinkingDelta { .. }
                | OarEventKind::ToolCallStarted { .. }
                | OarEventKind::ToolCallFinished { .. }
                | OarEventKind::SubagentSpawned { .. }
                | OarEventKind::SubagentWait { .. }
                | OarEventKind::SubagentMessage { .. }
                | OarEventKind::SubagentPlanUpdated { .. }
                | OarEventKind::SubagentStatusChanged { .. }
                | OarEventKind::FileChanged { .. }
                | OarEventKind::PermissionRequested { .. }
                | OarEventKind::PermissionResolved { .. }
                | OarEventKind::InteractionRequested { .. }
                | OarEventKind::InteractionResolved { .. }
                | OarEventKind::Question { .. }
                | OarEventKind::PlanProposed { .. }
                | OarEventKind::PermissionModeChanged { .. }
                | OarEventKind::CommandsAvailable { .. }
                | OarEventKind::ContextCompacted { .. }
                | OarEventKind::ToolImages { .. }
                | OarEventKind::HookNotice { .. }
                | OarEventKind::TurnFinished { .. }
                | OarEventKind::SessionEnded => {}
            }
            if self.is_done() {
                return;
            }
        }
        for ev in &rec.events {
            if value_has_step_type_17(ev) {
                self.record_static("step_type=17 error step detected");
            }
            if ev.get("kind").and_then(Value::as_str) == Some("error") {
                let msg = ev
                    .get("message")
                    .or_else(|| ev.get("error"))
                    .and_then(Value::as_str)
                    .unwrap_or("voyage error event");
                self.record_raw(msg);
            }
            if ev.get("kind").and_then(Value::as_str) == Some("turn_ended") && ev.pointer("/outcome/kind").and_then(Value::as_str) == Some("failed") {
                let reason = ev.pointer("/outcome/reason").and_then(Value::as_str).unwrap_or("turn_ended: failed");
                self.record_raw(reason);
            }
            if !self.is_done() && value_has_silent_error_text(ev) {
                match self {
                    Self::Any(found) => **found = true,
                    Self::Collect { .. } => self.scan_text(&ev.to_string(), false),
                }
            }
            if self.is_done() {
                return;
            }
        }
        if let Some(marker) = &rec.marker {
            if value_has_step_type_17(marker) {
                self.record_static("step_type=17 error marker detected");
            }
            if matches!(marker.get("name").and_then(Value::as_str), Some("error" | "silent_error")) {
                match self {
                    Self::Any(found) => **found = true,
                    Self::Collect { .. } => self.record_raw(&marker.to_string()),
                }
            }
            if self.is_done() {
                return;
            }
        }
        if let Some(clean) = clean_raw {
            if raw_may_contain_step_type(clean)
                && let Ok(parsed) = serde_json::from_str::<Value>(clean)
                && value_has_step_type_17(&parsed)
            {
                self.record_static("step_type=17 error frame detected");
            }
            self.scan_text(clean, true);
        } else if !rec.raw.is_empty() {
            let raw_text = String::from_utf8_lossy(&rec.raw);
            self.scan_text(&raw_text, false);
            if !self.is_done()
                && raw_may_contain_step_type(&raw_text)
                && let Ok(parsed) = serde_json::from_str::<Value>(&raw_text)
                && value_has_step_type_17(&parsed)
            {
                self.record_static("step_type=17 error frame detected");
            }
        }
    }
}

fn voyage_kind_str(kind: VoyageKind) -> &'static str {
    match kind {
        VoyageKind::Frame => "frame",
        VoyageKind::Control => "control",
        VoyageKind::Marker => "marker",
    }
}

fn redacted_raw_text(rec: &VoyageRecord, redactor: &Redactor, count: &mut u32) -> Option<String> {
    if rec.raw.is_empty() {
        return None;
    }
    let lossy = String::from_utf8_lossy(&rec.raw);
    Some(redactor.redact_str(&lossy, count))
}

fn raw_entry_of(rec: &VoyageRecord, clean_raw: Option<String>, redactor: &Redactor, count: &mut u32) -> DebugTrajectoryRawEntry {
    let clean_payload = if clean_raw.is_some() {
        clean_raw
    } else if !rec.events.is_empty() || rec.control.is_some() || rec.marker.is_some() {
        let mut obj = serde_json::Map::new();
        if !rec.events.is_empty() {
            obj.insert("events".into(), Value::Array(rec.events.clone()));
        }
        if let Some(ctrl) = &rec.control {
            obj.insert("control".into(), ctrl.clone());
        }
        if let Some(marker) = &rec.marker {
            obj.insert("marker".into(), marker.clone());
        }
        serde_json::to_string(&Value::Object(obj)).ok().map(|s| redactor.redact_owned(s, count))
    } else {
        None
    };

    let (payload, original_bytes, truncated) = match clean_payload {
        Some(clean) => {
            let original_bytes = u32::try_from(clean.len()).unwrap_or(u32::MAX);
            let (clipped, truncated) = clip_utf8(&clean, RAW_PAYLOAD_MAX_BYTES);
            let payload = if truncated { clipped.to_string() } else { clean };
            (Some(payload), original_bytes, truncated)
        }
        None => (None, 0, false),
    };

    let summary_raw = if !rec.frame_type.is_empty() {
        if let Some(first_kind) = rec.events.first().and_then(|e| e.get("kind")).and_then(Value::as_str)
            && first_kind != rec.frame_type
        {
            format!("{} ({first_kind})", rec.frame_type)
        } else {
            rec.frame_type.clone()
        }
    } else if let Some(marker_name) = rec.marker.as_ref().and_then(|m| m.get("name")).and_then(Value::as_str) {
        format!("marker:{marker_name}")
    } else {
        voyage_kind_str(rec.kind).to_string()
    };

    DebugTrajectoryRawEntry {
        seq: rec.seq as i64,
        time: rec.received_at as i64,
        kind: voyage_kind_str(rec.kind).to_string(),
        frame_type: (!rec.frame_type.is_empty()).then(|| rec.frame_type.clone()),
        agent_path: rec.agent_path.clone(),
        trace_id: rec.trace_id.clone(),
        summary: redactor.redact_str(&summary_raw, count),
        payload,
        original_bytes,
        truncated,
    }
}

fn voyage_turn_prompt(rec: &VoyageRecord) -> Option<String> {
    for native in &rec.native_events {
        if let OarEventKind::TurnStarted { prompt } = &native.kind {
            return Some(prompt.clone());
        }
    }
    for ev in &rec.events {
        if ev.get("kind").and_then(Value::as_str) == Some("turn_started")
            && let Some(input) = ev.get("input").and_then(Value::as_str)
        {
            return Some(input.to_string());
        }
    }
    None
}

fn extract_voyage_system_prompt(voyage: &LoadedVoyage) -> Option<String> {
    if let Some(p) = voyage
        .header
        .metadata
        .get("systemPrompt")
        .or_else(|| voyage.header.metadata.get("system_prompt"))
        .filter(|s| !s.trim().is_empty())
    {
        return Some(p.clone());
    }
    for rec in &voyage.records {
        for ev in &rec.events {
            if let Some(p) = ev
                .get("systemPrompt")
                .or_else(|| ev.get("system_prompt"))
                .and_then(Value::as_str)
                .filter(|s| !s.trim().is_empty())
            {
                return Some(p.to_string());
            }
        }
    }
    None
}

#[derive(Default)]
struct TurnState {
    started_at: i64,
    run: Option<String>,
    has_prompt: bool,
    has_run_end: bool,
    has_non_preamble: bool,
    has_tokens: bool,
}

fn should_start_session_turn(kind: SessionEventType, last: Option<&TurnState>) -> bool {
    let Some(last) = last else {
        return true;
    };
    match kind {
        SessionEventType::RunStart => last.has_prompt || last.has_run_end,
        SessionEventType::UserMessage => last.has_prompt || last.has_non_preamble,
        _ => false,
    }
}

fn find_turn_index(turns: &[TurnState], span_id: &str, received_at: u64) -> usize {
    if !span_id.is_empty()
        && let Some(pos) = (0..turns.len()).rev().find(|&i| turns[i].run.as_deref() == Some(span_id))
    {
        return pos;
    }
    let ts = received_at as i64;
    (0..turns.len()).rev().find(|&i| turns[i].started_at <= ts).unwrap_or(0)
}

fn record_voyage_agent_path(rec: &VoyageRecord, redactor: &Redactor, count: &mut u32, subagent_paths: &mut BTreeSet<String>) {
    if !rec.agent_path.is_empty() {
        subagent_paths.insert(redactor.redact_str(&rec.agent_path.join("/"), count));
    }
}

fn new_detail_turn(index: u32, prompt: Option<String>, started_at: i64) -> DebugTrajectoryTurn {
    DebugTrajectoryTurn {
        index,
        prompt,
        started_at,
        ended_at: Some(started_at),
        duration_ms: Some(0),
        events: Vec::new(),
        raw_entries: Vec::new(),
        tokens: None,
        silent_errors: Vec::new(),
        trace_ids: Vec::new(),
    }
}

struct FoldedTrajectory {
    total_tokens: Option<EventTokens>,
    updated_at: i64,
    has_silent_error: bool,
    turns: Vec<DebugTrajectoryTurn>,
    subagent_paths: BTreeSet<String>,
}

/// Single-pass trajectory folder shared by both summary listing and full detail inspection
/// so turn grouping, token totals, timestamps, and silent-error flags cannot drift.
fn fold_trajectory(
    events: Vec<SessionEvent>,
    voyage: Option<&LoadedVoyage>,
    initial_updated_at: i64,
    mut detail_redactor: Option<(&Redactor, &mut u32)>,
) -> FoldedTrajectory {
    let mut turn_states: Vec<TurnState> = Vec::new();
    let mut turns: Vec<DebugTrajectoryTurn> = Vec::new();
    let mut subagent_paths = BTreeSet::new();
    let mut total_tokens: Option<EventTokens> = None;
    let mut updated_at = initial_updated_at;
    let mut has_silent_error = false;

    for raw_ev in events {
        let ev = match &mut detail_redactor {
            Some((redactor, count)) => {
                let redacted = redactor.redact_session_event(raw_ev, count);
                if let Some(tid) = &redacted.thread_id
                    && !tid.is_empty()
                {
                    subagent_paths.insert(redactor.redact_str(tid, count));
                }
                redacted
            }
            None => raw_ev,
        };

        let start_new = should_start_session_turn(ev.event_type(), turn_states.last());
        if start_new {
            turn_states.push(TurnState {
                started_at: ev.time,
                run: ev.run.clone(),
                has_prompt: ev.event_type() == SessionEventType::UserMessage,
                has_run_end: false,
                has_non_preamble: false,
                has_tokens: false,
            });
            if detail_redactor.is_some() {
                let prompt = (ev.event_type() == SessionEventType::UserMessage).then(|| ev.text().to_string());
                turns.push(new_detail_turn(turns.len() as u32, prompt, ev.time));
            }
        } else if ev.event_type() == SessionEventType::UserMessage
            && let Some(st) = turn_states.last_mut()
            && !st.has_prompt
        {
            st.has_prompt = true;
            if let Some(cur) = turns.last_mut() {
                cur.prompt = Some(ev.text().to_string());
            }
        }

        if let Some(st) = turn_states.last_mut() {
            if st.run.is_none() && ev.run.is_some() {
                st.run = ev.run.clone();
            }
            if ev.event_type() == SessionEventType::RunEnd {
                st.has_run_end = true;
            }
            if !matches!(ev.event_type(), SessionEventType::RunStart | SessionEventType::MemoryRecalled) {
                st.has_non_preamble = true;
            }
            updated_at = updated_at.max(ev.time);
            if let Some(tokens) = ev.tokens() {
                merge_tokens(&mut total_tokens, tokens);
                st.has_tokens = true;
                if let Some(cur) = turns.last_mut() {
                    merge_tokens(&mut cur.tokens, tokens);
                }
            }
        }

        match (&mut detail_redactor, turns.last_mut()) {
            (Some((redactor, count)), Some(cur)) => {
                cur.ended_at = Some(cur.ended_at.map_or(ev.time, |end| end.max(ev.time)));
                SilentErrorMatcher::Collect {
                    redactor,
                    redacted_count: count,
                    out: &mut cur.silent_errors,
                }
                .scan_session_event(&ev, true);
                if !cur.silent_errors.is_empty() {
                    has_silent_error = true;
                }
                cur.events.push(ev);
            }
            _ => {
                SilentErrorMatcher::Any(&mut has_silent_error).scan_session_event(&ev, false);
            }
        }
    }

    if let Some(loaded) = voyage {
        if turn_states.is_empty() {
            let mut active_span: Option<&str> = None;
            for rec in &loaded.records {
                let ts = rec.received_at as i64;
                updated_at = updated_at.max(ts);
                let voyage_tokens = tokens_from_voyage_record(rec);
                if let Some(tokens) = &voyage_tokens {
                    merge_tokens(&mut total_tokens, tokens);
                }
                if let Some((redactor, count)) = &mut detail_redactor {
                    record_voyage_agent_path(rec, redactor, count, &mut subagent_paths);
                    let prompt = voyage_turn_prompt(rec).map(|p| redactor.redact_owned(p, count));
                    let span_changed = !rec.span_id.is_empty() && active_span.is_some_and(|s| s != rec.span_id);
                    let start_new = turns.is_empty() || prompt.is_some() || span_changed;
                    if start_new {
                        turns.push(new_detail_turn(turns.len() as u32, prompt, ts));
                    }
                    if !rec.span_id.is_empty() && (start_new || active_span.is_none()) {
                        active_span = Some(rec.span_id.as_str());
                    }
                    if let Some(cur) = turns.last_mut() {
                        cur.ended_at = Some(cur.ended_at.map_or(ts, |end| end.max(ts)));
                        if let Some(tokens) = &voyage_tokens {
                            merge_tokens(&mut cur.tokens, tokens);
                        }
                        let clean_raw = redacted_raw_text(rec, redactor, count);
                        SilentErrorMatcher::Collect {
                            redactor,
                            redacted_count: count,
                            out: &mut cur.silent_errors,
                        }
                        .scan_voyage_record(rec, clean_raw.as_deref());
                        if !cur.silent_errors.is_empty() {
                            has_silent_error = true;
                        }
                        cur.raw_entries.push(raw_entry_of(rec, clean_raw, redactor, count));
                    }
                } else {
                    SilentErrorMatcher::Any(&mut has_silent_error).scan_voyage_record(rec, None);
                }
            }
        } else {
            for rec in &loaded.records {
                let idx = find_turn_index(&turn_states, &rec.span_id, rec.received_at);
                let need_tokens = turn_states.get(idx).is_some_and(|st| !st.has_tokens);
                let voyage_tokens = need_tokens.then(|| tokens_from_voyage_record(rec)).flatten();
                if let Some(tokens) = &voyage_tokens {
                    merge_tokens(&mut total_tokens, tokens);
                    if let Some(st) = turn_states.get_mut(idx) {
                        st.has_tokens = true;
                    }
                }
                if let Some((redactor, count)) = &mut detail_redactor {
                    record_voyage_agent_path(rec, redactor, count, &mut subagent_paths);
                    if let Some(cur) = turns.get_mut(idx) {
                        if let Some(tokens) = &voyage_tokens {
                            merge_tokens(&mut cur.tokens, tokens);
                        }
                        let clean_raw = redacted_raw_text(rec, redactor, count);
                        SilentErrorMatcher::Collect {
                            redactor,
                            redacted_count: count,
                            out: &mut cur.silent_errors,
                        }
                        .scan_voyage_record(rec, clean_raw.as_deref());
                        if !cur.silent_errors.is_empty() {
                            has_silent_error = true;
                        }
                        cur.raw_entries.push(raw_entry_of(rec, clean_raw, redactor, count));
                    }
                } else {
                    SilentErrorMatcher::Any(&mut has_silent_error).scan_voyage_record(rec, None);
                }
            }
        }
        updated_at = max_voyage_updated_at(updated_at, loaded);
    }

    for turn in &mut turns {
        turn.duration_ms = turn.ended_at.map(|end| (end - turn.started_at).max(0));
        let trace_set: BTreeSet<String> = turn.raw_entries.iter().filter_map(|e| e.trace_id.clone()).collect();
        turn.trace_ids = trace_set.into_iter().collect();
    }

    FoldedTrajectory {
        total_tokens,
        updated_at,
        has_silent_error,
        turns,
        subagent_paths,
    }
}

fn subagent_status_str(status: SubagentStatus) -> &'static str {
    match status {
        SubagentStatus::PendingInit => "pending_init",
        SubagentStatus::Running => "running",
        SubagentStatus::Interrupted => "interrupted",
        SubagentStatus::Completed => "completed",
        SubagentStatus::Errored => "errored",
        SubagentStatus::Shutdown => "shutdown",
        SubagentStatus::NotFound => "not_found",
    }
}

fn oar_subagent_status_str(status: &vibevalley_oar::SubagentStatus) -> &'static str {
    match status {
        vibevalley_oar::SubagentStatus::PendingInit => "pending_init",
        vibevalley_oar::SubagentStatus::Running => "running",
        vibevalley_oar::SubagentStatus::Interrupted => "interrupted",
        vibevalley_oar::SubagentStatus::Completed => "completed",
        vibevalley_oar::SubagentStatus::Errored => "errored",
        vibevalley_oar::SubagentStatus::Shutdown => "shutdown",
        vibevalley_oar::SubagentStatus::NotFound => "not_found",
    }
}

#[derive(Default)]
struct SubagentNodeAccum {
    parent_id: Option<String>,
    path: String,
    label: String,
    agent_name: Option<String>,
    status: Option<String>,
    turns: BTreeSet<u32>,
    event_count: u32,
    raw_count: u32,
    started_at: Option<i64>,
    ended_at: Option<i64>,
    trace_ids: BTreeSet<String>,
}

fn touch_subagent_time(acc: &mut SubagentNodeAccum, ts: i64) {
    if ts > 0 {
        acc.started_at = Some(acc.started_at.map_or(ts, |s| s.min(ts)));
        acc.ended_at = Some(acc.ended_at.map_or(ts, |e| e.max(ts)));
    }
}

fn build_subagent_nodes(
    meta: Option<&SessionStateMeta>,
    turns: &[DebugTrajectoryTurn],
    voyage: Option<&LoadedVoyage>,
    redactor: &Redactor,
    count: &mut u32,
) -> Vec<DebugTrajectorySubagentNode> {
    let mut nodes: BTreeMap<String, SubagentNodeAccum> = BTreeMap::new();
    let root_thread = meta.and_then(|m| m.subagents.as_ref()).map(|s| s.root_thread_id.as_str());

    let ensure_path_chain = |nodes: &mut BTreeMap<String, SubagentNodeAccum>, segments: &[&str], count: &mut u32| -> Option<String> {
        let mut parent: Option<String> = None;
        let mut prefix = String::new();
        for (idx, seg) in segments.iter().enumerate() {
            let clean_seg = redactor.redact_str(seg.trim(), count);
            if clean_seg.is_empty() {
                continue;
            }
            if !prefix.is_empty() {
                prefix.push('/');
            }
            prefix.push_str(&clean_seg);
            let entry = nodes.entry(prefix.clone()).or_insert_with(|| SubagentNodeAccum {
                parent_id: parent.clone(),
                path: prefix.clone(),
                label: clean_seg.clone(),
                ..Default::default()
            });
            if idx > 0 && entry.parent_id.is_none() {
                entry.parent_id = parent.clone();
            }
            parent = Some(prefix.clone());
        }
        parent
    };

    if let Some(subagents) = meta.and_then(|m| m.subagents.as_ref()) {
        for thread in &subagents.threads {
            let id = redactor.redact_str(thread.thread_id.trim(), count);
            if id.is_empty() {
                continue;
            }
            let parent_id = thread
                .parent_thread_id
                .as_deref()
                .map(str::trim)
                .filter(|p| !p.is_empty() && Some(*p) != root_thread)
                .map(|p| redactor.redact_str(p, count));
            let agent_name = thread.agent_name.as_deref().map(|n| redactor.redact_str(n, count));
            let label = agent_name.clone().unwrap_or_else(|| id.clone());
            let entry = nodes.entry(id.clone()).or_insert_with(|| SubagentNodeAccum {
                parent_id: parent_id.clone(),
                path: id.clone(),
                label: label.clone(),
                agent_name: agent_name.clone(),
                ..Default::default()
            });
            if entry.parent_id.is_none() {
                entry.parent_id = parent_id;
            }
            if entry.agent_name.is_none() {
                entry.agent_name = agent_name;
            }
            if entry.label.is_empty() {
                entry.label = label;
            }
            if let Some(status) = thread.status {
                entry.status = Some(subagent_status_str(status).to_string());
            }
            touch_subagent_time(entry, thread.updated_at);
        }
    }

    for turn in turns {
        for ev in &turn.events {
            let Some(raw_tid) = ev.thread_id.as_deref().map(str::trim).filter(|s| !s.is_empty()) else {
                continue;
            };
            let tid = redactor.redact_str(raw_tid, count);
            let entry = nodes.entry(tid.clone()).or_insert_with(|| SubagentNodeAccum {
                parent_id: None,
                path: tid.clone(),
                label: tid.clone(),
                ..Default::default()
            });
            entry.turns.insert(turn.index);
            entry.event_count += 1;
            touch_subagent_time(entry, ev.time);
        }
        for raw in &turn.raw_entries {
            if raw.agent_path.is_empty() {
                continue;
            }
            let segs: Vec<&str> = raw.agent_path.iter().map(String::as_str).collect();
            if let Some(leaf_id) = ensure_path_chain(&mut nodes, &segs, count)
                && let Some(entry) = nodes.get_mut(&leaf_id)
            {
                entry.turns.insert(turn.index);
                entry.raw_count += 1;
                touch_subagent_time(entry, raw.time);
                if let Some(trace) = raw.trace_id.as_ref() {
                    entry.trace_ids.insert(trace.clone());
                }
            }
        }
    }

    if let Some(loaded) = voyage {
        for rec in &loaded.records {
            let parent_from_rec = if rec.agent_path.is_empty() {
                None
            } else {
                let segs: Vec<&str> = rec.agent_path.iter().map(String::as_str).collect();
                ensure_path_chain(&mut nodes, &segs, count)
            };
            for native in &rec.native_events {
                match &native.kind {
                    OarEventKind::SubagentSpawned { thread_id, agent_name, .. } => {
                        let id = redactor.redact_str(thread_id.trim(), count);
                        if id.is_empty() {
                            continue;
                        }
                        let agent_clean = agent_name.as_deref().map(|n| redactor.redact_str(n, count));
                        let entry = nodes.entry(id.clone()).or_insert_with(|| SubagentNodeAccum {
                            parent_id: parent_from_rec.clone().filter(|p| p != &id),
                            path: parent_from_rec.as_ref().map_or_else(|| id.clone(), |p| format!("{p}/{id}")),
                            label: agent_clean.clone().unwrap_or_else(|| id.clone()),
                            agent_name: agent_clean.clone(),
                            status: Some("running".to_string()),
                            ..Default::default()
                        });
                        if entry.parent_id.is_none() {
                            entry.parent_id = parent_from_rec.clone().filter(|p| p != &id);
                        }
                        if entry.agent_name.is_none() {
                            entry.agent_name = agent_clean;
                        }
                        touch_subagent_time(entry, rec.received_at as i64);
                        if let Some(trace) = rec.trace_id.as_ref() {
                            entry.trace_ids.insert(trace.clone());
                        }
                    }
                    OarEventKind::SubagentStatusChanged { thread_id, status, .. } => {
                        let id = redactor.redact_str(thread_id.trim(), count);
                        if id.is_empty() {
                            continue;
                        }
                        let entry = nodes.entry(id.clone()).or_insert_with(|| SubagentNodeAccum {
                            parent_id: parent_from_rec.clone().filter(|p| p != &id),
                            path: id.clone(),
                            label: id.clone(),
                            ..Default::default()
                        });
                        entry.status = Some(oar_subagent_status_str(status).to_string());
                        touch_subagent_time(entry, rec.received_at as i64);
                    }
                    OarEventKind::SubagentWait { thread_id, .. }
                    | OarEventKind::SubagentMessage { thread_id, .. }
                    | OarEventKind::SubagentPlanUpdated { thread_id, .. } => {
                        let id = redactor.redact_str(thread_id.trim(), count);
                        if !id.is_empty() {
                            let entry = nodes.entry(id.clone()).or_insert_with(|| SubagentNodeAccum {
                                parent_id: parent_from_rec.clone().filter(|p| p != &id),
                                path: id.clone(),
                                label: id.clone(),
                                ..Default::default()
                            });
                            touch_subagent_time(entry, rec.received_at as i64);
                        }
                    }
                    _ => {}
                }
            }
        }
    }

    let existing_ids: BTreeSet<String> = nodes.keys().cloned().collect();
    nodes
        .into_iter()
        .map(|(id, acc)| DebugTrajectorySubagentNode {
            parent_id: acc.parent_id.filter(|p| p != &id && existing_ids.contains(p)),
            id,
            path: acc.path,
            label: acc.label,
            agent_name: acc.agent_name,
            status: acc.status,
            turn_count: acc.turns.len() as u32,
            event_count: acc.event_count,
            raw_count: acc.raw_count,
            started_at: acc.started_at,
            ended_at: acc.ended_at,
            trace_ids: acc.trace_ids.into_iter().collect(),
        })
        .collect()
}

fn resolve_trajectory_runtime(meta: Option<&SessionStateMeta>, voyage: Option<&LoadedVoyage>, kind: DebugTrajectoryKind) -> String {
    meta.and_then(|m| m.runtime.clone())
        .or_else(|| voyage.map(|v| v.header.runtime.clone()).filter(|r| !r.is_empty()))
        .unwrap_or_else(|| {
            if kind == DebugTrajectoryKind::Orchestrator {
                ORCHESTRATOR_RUNTIME.to_string()
            } else {
                "unknown".to_string()
            }
        })
}

fn max_voyage_updated_at(mut updated_at: i64, loaded: &LoadedVoyage) -> i64 {
    updated_at = updated_at.max(loaded.header.created_at as i64);
    if let Some(last) = loaded.records.last() {
        updated_at = updated_at.max(last.received_at as i64);
    }
    updated_at
}

struct LoadedTrajectoryInputs {
    events: Vec<SessionEvent>,
    voyage: Option<LoadedVoyage>,
}

async fn load_trajectory_inputs(
    home: &Path,
    id: &str,
    meta: Option<&SessionStateMeta>,
    sources: &dyn DebugDataSource,
    orchestrator_ids: &[String],
) -> Option<LoadedTrajectoryInputs> {
    let events = sources.trajectory_events(id);
    let voyage = load_voyage_async(home, id).await;
    let exists_in_state = meta.is_some_and(|m| m.exists || m.in_issue_history);
    let is_orchestrator_profile = orchestrator_ids.iter().any(|o| o == id);
    if !exists_in_state && events.is_empty() && voyage.is_none() && !is_orchestrator_profile {
        return None;
    }
    Some(LoadedTrajectoryInputs { events, voyage })
}

#[allow(clippy::too_many_arguments)]
fn assemble_summary(
    id: &str,
    kind: DebugTrajectoryKind,
    meta: Option<&SessionStateMeta>,
    voyage: Option<&LoadedVoyage>,
    event_count: u32,
    voyage_record_count: u32,
    folded: &FoldedTrajectory,
    redactor: &Redactor,
    redacted_count: &mut u32,
) -> DebugTrajectorySummary {
    let runtime = resolve_trajectory_runtime(meta, voyage, kind);
    let status = meta.and_then(|m| m.status).unwrap_or("recorded").to_string();
    let raw_title = meta.and_then(|m| m.title.as_deref()).unwrap_or(id);
    let title = redactor.redact_str(raw_title, redacted_count);
    DebugTrajectorySummary {
        id: id.to_string(),
        kind,
        title,
        runtime,
        status,
        updated_at: folded.updated_at,
        event_count: event_count.max(voyage_record_count),
        has_voyage_record: voyage.is_some(),
        has_silent_error: folded.has_silent_error,
        tokens: folded.total_tokens.clone(),
    }
}

pub(crate) async fn build_detail_async(
    home: &Path,
    meta: Option<&SessionStateMeta>,
    sources: &dyn DebugDataSource,
    redactor: &Redactor,
    req: &DebugTrajectoryGetRequest,
    orchestrator_ids: &[String],
    redacted_count: &mut u32,
) -> Result<DebugTrajectoryDetail, ApiError> {
    let id = req.id.trim();
    if !is_safe_id(id) {
        return Err(ApiError::new(BizCode::InvalidInput, "invalid trajectory id"));
    }
    let Some(inputs) = load_trajectory_inputs(home, id, meta, sources, orchestrator_ids).await else {
        return Err(ApiError::new(BizCode::SessionNotFound, format!("trajectory not found: {id}")));
    };

    let kind = req
        .kind
        .unwrap_or_else(|| classify_meta(id, meta, orchestrator_ids, inputs.voyage.as_ref().map(|v| &v.header)));
    let event_count = inputs.events.len() as u32;
    let voyage_record_count = inputs.voyage.as_ref().map(|v| v.records.len() as u32).unwrap_or(0);

    let raw_system_prompt = sources
        .system_prompt_async(id, kind)
        .await
        .or_else(|| inputs.voyage.as_ref().and_then(extract_voyage_system_prompt));
    let system_prompt = redactor.redact_opt_str(raw_system_prompt, redacted_count);

    let mut folded = fold_trajectory(
        inputs.events,
        inputs.voyage.as_ref(),
        meta.map_or(0, |m| m.updated_at),
        Some((redactor, redacted_count)),
    );
    let subagent_nodes = build_subagent_nodes(meta, &folded.turns, inputs.voyage.as_ref(), redactor, redacted_count);
    for node in &subagent_nodes {
        folded.subagent_paths.insert(node.path.clone());
    }

    let summary = assemble_summary(
        id,
        kind,
        meta,
        inputs.voyage.as_ref(),
        event_count,
        voyage_record_count,
        &folded,
        redactor,
        redacted_count,
    );

    Ok(DebugTrajectoryDetail {
        summary,
        system_prompt,
        turns: folded.turns,
        subagent_paths: folded.subagent_paths.into_iter().collect(),
        subagent_nodes,
        voyage_record_count,
    })
}

async fn build_summary_async(
    home: &Path,
    id: &str,
    meta: Option<&SessionStateMeta>,
    sources: &dyn DebugDataSource,
    redactor: &Redactor,
    orchestrator_ids: &[String],
    redacted_count: &mut u32,
) -> Option<DebugTrajectorySummary> {
    if !is_safe_id(id) {
        return None;
    }
    let inputs = load_trajectory_inputs(home, id, meta, sources, orchestrator_ids).await?;
    let kind = classify_meta(id, meta, orchestrator_ids, inputs.voyage.as_ref().map(|v| &v.header));
    let event_count = inputs.events.len() as u32;
    let voyage_record_count = inputs.voyage.as_ref().map(|v| v.records.len() as u32).unwrap_or(0);
    let folded = fold_trajectory(inputs.events, inputs.voyage.as_ref(), meta.map_or(0, |m| m.updated_at), None);
    Some(assemble_summary(
        id,
        kind,
        meta,
        inputs.voyage.as_ref(),
        event_count,
        voyage_record_count,
        &folded,
        redactor,
        redacted_count,
    ))
}

pub(crate) async fn list_summaries_async(
    home: &Path,
    index: &StateTrajectoryIndex,
    sources: &dyn DebugDataSource,
    redactor: &Redactor,
    orchestrator_ids: &[String],
    redacted_count: &mut u32,
) -> Vec<DebugTrajectorySummary> {
    let mut ids = index.known_ids.clone();
    for id in orchestrator_ids {
        ids.insert(id.clone());
    }
    for id in sources.open_trajectory_ids() {
        ids.insert(id);
    }
    for id in scan_record_ids_async(home).await {
        ids.insert(id);
    }

    let mut out = Vec::with_capacity(ids.len());
    for id in ids {
        let meta = index.sessions.get(&id);
        if let Some(summary) = build_summary_async(home, &id, meta, sources, redactor, orchestrator_ids, redacted_count).await {
            out.push(summary);
        }
    }
    out.sort_by(|a, b| b.updated_at.cmp(&a.updated_at).then_with(|| a.id.cmp(&b.id)));
    out
}

#[derive(Serialize)]
pub(crate) struct TrajectoryExport {
    summaries: Vec<DebugTrajectorySummary>,
    details: BTreeMap<String, DebugTrajectoryDetail>,
}

pub(crate) async fn export_snapshot_async(
    home: &Path,
    index: &StateTrajectoryIndex,
    sources: &dyn DebugDataSource,
    redactor: &Redactor,
    orchestrator_ids: &[String],
    redacted_count: &mut u32,
) -> TrajectoryExport {
    let summaries = list_summaries_async(home, index, sources, redactor, orchestrator_ids, redacted_count).await;
    let mut details = BTreeMap::new();
    for summary in summaries.iter().take(20) {
        let req = DebugTrajectoryGetRequest {
            id: summary.id.clone(),
            kind: Some(summary.kind),
        };
        let meta = index.sessions.get(&summary.id);
        if let Ok(detail) = build_detail_async(home, meta, sources, redactor, &req, orchestrator_ids, redacted_count).await {
            details.insert(summary.id.clone(), detail);
        }
    }
    TrajectoryExport { summaries, details }
}

async fn redact_jsonl_tree_async(root: &Path, redactor: &Redactor) -> Result<(), ApiError> {
    let mut stack = vec![root.to_path_buf()];
    while let Some(dir) = stack.pop() {
        let Ok(mut entries) = tokio::fs::read_dir(&dir).await else {
            continue;
        };
        while let Ok(Some(entry)) = entries.next_entry().await {
            let path = entry.path();
            if path.is_dir() {
                stack.push(path);
                continue;
            }
            if path.extension().is_some_and(|e| e == "jsonl")
                && let Ok(raw) = tokio::fs::read_to_string(&path).await
            {
                let mut count = 0u32;
                let clean = redactor.redact_owned(raw, &mut count);
                if count > 0 {
                    tokio::fs::write(&path, clean)
                        .await
                        .map_err(|e| ApiError::new(BizCode::InternalError, format!("redact export {}: {e}", path.display())))?;
                }
            }
        }
    }
    Ok(())
}

fn turn_prompt_for_replay(detail: &DebugTrajectoryDetail) -> String {
    detail
        .turns
        .iter()
        .rev()
        .find_map(|t| t.prompt.as_deref().map(str::trim).filter(|p| !p.is_empty()))
        .unwrap_or("Continue from the exported trajectory state.")
        .to_string()
}

pub(crate) async fn export_bundle_async(
    home: &Path,
    meta: Option<&SessionStateMeta>,
    sources: &dyn DebugDataSource,
    redactor: &Redactor,
    req: &DebugTrajectoryExportRequest,
    orchestrator_ids: &[String],
) -> Result<DebugTrajectoryExportResult, ApiError> {
    let get_req = DebugTrajectoryGetRequest {
        id: req.id.clone(),
        kind: req.kind,
    };
    let mut redacted_count = 0u32;
    let detail = build_detail_async(home, meta, sources, redactor, &get_req, orchestrator_ids, &mut redacted_count).await?;
    let safe_id = detail.summary.id.clone();
    let dest_dir = match req.out_dir.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
        Some(custom) => PathBuf::from(custom),
        None => home
            .join("debug-exports")
            .join(format!("trajectory-{safe_id}-{}", detail.summary.updated_at.max(0))),
    };
    tokio::fs::create_dir_all(&dest_dir).await.internal_ctx("create export dir")?;

    let (conv_id, source_kind, entries_exported, tasks_exported, conversations_exported, at_seq) =
        if let Some(durable) = sources.export_durable_conversation_async(&safe_id, &dest_dir).await? {
            redact_jsonl_tree_async(&dest_dir, redactor).await?;
            let ro = Store::open_any_read_only(&dest_dir).await.internal_ctx("verify exported store")?;
            let target_conv = durable.conversation_id.clone();
            let seq = ro
                .read_async(move |r| Box::pin(async move { Ok(r.conversation_async(&target_conv).await.map(|c| (c.next_seq - 1).max(0)).unwrap_or(0)) }))
                .await
                .unwrap_or(0);
            let _ = ro.close().await;
            (
                durable.conversation_id,
                "durable".to_string(),
                durable.entries_exported,
                durable.tasks_exported,
                durable.conversations_exported,
                seq,
            )
        } else {
            let store = Store::jsonl(&dest_dir).internal_ctx("open jsonl export store")?;
            let root_conv = safe_id.clone();
            let detail_clone = detail.clone();
            let (entries_exported, tasks_exported, conversations_exported, at_seq) = store
                .write_with_async((root_conv.clone(), detail_clone), |tx, (conv_id, detail)| {
                    Box::pin(async move {
                        tx.create_conversation_async(conv_id, &detail.summary.runtime).await?;
                        let mut convs = 1u32;
                        let mut entries = 0u32;
                        let mut tasks = 0u32;
                        if let Some(sys) = &detail.system_prompt
                            && !sys.trim().is_empty()
                        {
                            tx.append_entry_async(conv_id, "pi.system", &json!({ "text": sys })).await?;
                            entries += 1;
                        }
                        for turn in &detail.turns {
                            if let Some(prompt) = &turn.prompt
                                && !prompt.trim().is_empty()
                            {
                                tx.append_entry_async(conv_id, "pi.user", &json!({ "text": prompt })).await?;
                                entries += 1;
                            }
                            if !turn.events.is_empty() {
                                for ev in &turn.events {
                                    match ev.event_type() {
                                        SessionEventType::AssistantMessage => {
                                            tx.append_entry_async(conv_id, "pi.assistant", &json!({ "text": ev.text() })).await?;
                                            entries += 1;
                                        }
                                        SessionEventType::ToolCall => {
                                            let tool_name = ev.tool().unwrap_or("tool");
                                            tx.append_entry_async(
                                                conv_id,
                                                "pi.assistant",
                                                &json!({
                                                    "text": "",
                                                    "toolCalls": [{
                                                        "id": format!("call-{}-{}", turn.index, ev.seq),
                                                        "toolName": tool_name,
                                                        "argsJson": ev.input().unwrap_or("{}"),
                                                    }]
                                                }),
                                            )
                                            .await?;
                                            entries += 1;
                                        }
                                        SessionEventType::ToolResult => {
                                            let tool_name = ev.tool().unwrap_or("tool");
                                            tx.append_entry_async(
                                                conv_id,
                                                "pi.tool_result",
                                                &json!({
                                                    "toolCallId": format!("call-{}-{}", turn.index, ev.seq),
                                                    "toolName": tool_name,
                                                    "ok": ev.ok().unwrap_or(true),
                                                    "output": ev.output().unwrap_or(ev.text()),
                                                }),
                                            )
                                            .await?;
                                            entries += 1;
                                        }
                                        SessionEventType::RunError => {
                                            tx.append_entry_async(conv_id, "pi.error", &json!({ "text": ev.text() })).await?;
                                            entries += 1;
                                        }
                                        _ => {}
                                    }
                                }
                            } else if !turn.raw_entries.is_empty() {
                                for raw in &turn.raw_entries {
                                    tx.append_entry_async(
                                        conv_id,
                                        "pi.assistant",
                                        &json!({
                                            "text": raw.summary,
                                            "frameType": raw.frame_type,
                                            "agentPath": raw.agent_path,
                                        }),
                                    )
                                    .await?;
                                    entries += 1;
                                }
                            }
                        }
                        for (idx, node) in detail.subagent_nodes.iter().enumerate() {
                            let child_conv = format!("subagent:{}", node.id);
                            let task_id = format!("task-subagent-{idx}");
                            let mut task = Task::new("subagent", node.status.as_deref().unwrap_or("done"));
                            task.id = task_id.clone();
                            task.conversation_id = conv_id.clone();
                            task.status = TaskStatus::Terminal;
                            task.terminal_reason = node.status.clone().unwrap_or_else(|| "done".into());
                            task.memo = json!({
                                "threadId": node.id,
                                "parentId": node.parent_id,
                                "path": node.path,
                                "label": node.label,
                            });
                            tx.create_task_async(task).await?;
                            tasks += 1;
                            tx.create_owned_conversation_async(&child_conv, &detail.summary.runtime, &task_id).await?;
                            tx.append_entry_async(
                                &child_conv,
                                "pi.assistant",
                                &json!({
                                    "text": format!("subagent {} ({})", node.label, node.path),
                                    "turnCount": node.turn_count,
                                    "eventCount": node.event_count,
                                }),
                            )
                            .await?;
                            convs += 1;
                            entries += 1;
                        }
                        let head = tx.conversation_async(conv_id).await.map(|c| (c.next_seq - 1).max(0)).unwrap_or(0);
                        Ok((entries, tasks, convs, head))
                    })
                })
                .await
                .internal_ctx("write trajectory jsonl bundle")?;
            store.close().await.internal_ctx("flush trajectory export store")?;
            (
                root_conv,
                "trajectory".to_string(),
                entries_exported,
                tasks_exported,
                conversations_exported,
                at_seq,
            )
        };

    let replay_spec_path = dest_dir.join("replay.json");
    let spec = ReplaySpec {
        source_path: dest_dir.clone(),
        conversation_id: Some(conv_id.clone()),
        at_seq,
        prompt: turn_prompt_for_replay(&detail),
        workspace: None,
        profile: EvalProfile::default(),
        graders: Vec::new(),
        timeout_secs: 120,
    };
    let spec_json = serde_json::to_string_pretty(&spec).map_internal()?;
    tokio::fs::write(&replay_spec_path, spec_json).await.internal_ctx("write replay spec")?;

    let dir_str = dest_dir.display().to_string();
    let replay_str = replay_spec_path.display().to_string();
    Ok(DebugTrajectoryExportResult {
        dir: dir_str.clone(),
        replay_spec_path: replay_str.clone(),
        conversation_id: conv_id,
        source_kind,
        entries_exported,
        tasks_exported,
        conversations_exported,
        inspect_cmd: format!("vibevalley-eval inspect {dir_str}"),
        replay_cmd: format!("vibevalley-eval replay {replay_str}"),
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn session_turn_splitting_respects_run_start_and_preamble_rules() {
        assert!(should_start_session_turn(SessionEventType::AssistantMessage, None));
        let empty = TurnState::default();
        assert!(!should_start_session_turn(SessionEventType::RunStart, Some(&empty)));
        assert!(!should_start_session_turn(SessionEventType::UserMessage, Some(&empty)));
        assert!(should_start_session_turn(
            SessionEventType::UserMessage,
            Some(&TurnState {
                has_non_preamble: true,
                ..TurnState::default()
            })
        ));
        assert!(should_start_session_turn(
            SessionEventType::RunStart,
            Some(&TurnState {
                has_run_end: true,
                ..TurnState::default()
            })
        ));
        assert!(!should_start_session_turn(
            SessionEventType::ToolCall,
            Some(&TurnState {
                has_prompt: true,
                has_run_end: true,
                has_non_preamble: true,
                ..TurnState::default()
            })
        ));
    }

    #[test]
    fn find_turn_index_matches_latest_span_else_timestamp_floor() {
        let turns = [
            TurnState {
                started_at: 100,
                run: Some("r1".into()),
                ..TurnState::default()
            },
            TurnState {
                started_at: 200,
                run: Some("r2".into()),
                ..TurnState::default()
            },
            TurnState {
                started_at: 300,
                run: Some("r2".into()),
                ..TurnState::default()
            },
        ];
        assert_eq!(find_turn_index(&turns, "r2", 150), 2);
        assert_eq!(find_turn_index(&turns, "missing", 250), 1);
        assert_eq!(find_turn_index(&turns, "", 50), 0);
    }
}
