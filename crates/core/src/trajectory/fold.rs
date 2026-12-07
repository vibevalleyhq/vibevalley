//! Session trajectory folding, step duration pairing, waterfall layout,
//! chat stream grouping, tool input parsing, and telemetry aggregation.

use std::collections::{BTreeMap, HashMap};
use std::sync::LazyLock;

use regex::Regex;
use serde::Deserialize;
use vibevalley_protocol::{
    SessionEvent, SessionEventType, SessionTelemetry, SessionTrajectoryProjection, TrajectoryLaneSpan, TrajectoryRunView, TrajectoryStepDuration,
    TrajectoryStepMeta, TrajectorySummary, TrajectoryWaterfall, TrajectoryWaterfallLane, TrajectoryWaterfallRun,
};

use super::chat::{extract_tool_target, first_string_field, summarize_tool_step};

pub const DEFAULT_STEP_LIMIT: usize = 240;
const WATERFALL_RATIO_THRESHOLD: f64 = 8.0;
const WATERFALL_MIN_RUN_SHARE: f64 = 0.08;
/// A model turn that starts longer than this after it was asked was queued or paused; the wait is not model time.
const MODEL_WAIT_LIMIT_MS: i64 = 30 * 60_000;
pub(super) const TOOL_INPUT_PATH_KEYS: [&str; 10] = [
    "path",
    "Path",
    "file_path",
    "filePath",
    "TargetFile",
    "targetFile",
    "AbsolutePath",
    "absolutePath",
    "notebook_path",
    "file",
];
pub(super) const TOOL_INPUT_LINE_KEYS: [&str; 6] = ["line", "start_line", "StartLine", "startLine", "lineNumber", "offset"];
pub(super) const READ_SCHEMA_REDUNDANT_KEYS: [&str; 21] = [
    "path",
    "Path",
    "file_path",
    "filePath",
    "TargetFile",
    "targetFile",
    "AbsolutePath",
    "absolutePath",
    "notebook_path",
    "file",
    "StartLine",
    "EndLine",
    "start_line",
    "end_line",
    "startLine",
    "endLine",
    "line",
    "lineNumber",
    "offset",
    "limit",
    "kind",
];

#[derive(Deserialize)]
struct ScaffoldAsset {
    prompt_scaffolding_re: String,
    chat_block_re: String,
    event_block_re: String,
    source_head_re: String,
    parenthetical_hint_re: String,
    envelope_line_re: String,
    user_said_marker: String,
    now_prefix: String,
    scaffold_block_starts: Vec<String>,
    situation_prefixes: Vec<String>,
    ignored_source_kinds: Vec<String>,
}

static SCAFFOLD: LazyLock<ScaffoldAsset> =
    LazyLock::new(|| serde_json::from_str(include_str!("../../assets/trajectory_scaffold.json")).expect("valid trajectory_scaffold.json"));
static WHITESPACE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"\s+").expect("valid whitespace regex"));
static PROMPT_SCAFFOLDING_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.prompt_scaffolding_re).expect("valid scaffold regex"));
static CHAT_BLOCK_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.chat_block_re).expect("valid chat block regex"));
static EVENT_BLOCK_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.event_block_re).expect("valid event block regex"));
static SOURCE_HEAD_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.source_head_re).expect("valid source head regex"));
static PARENTHETICAL_HINT_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.parenthetical_hint_re).expect("valid paren hint regex"));
static ENVELOPE_LINE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(&SCAFFOLD.envelope_line_re).expect("valid envelope line regex"));
pub(super) static BOARD_TOKEN_RE: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(@[a-zA-Z0-9_-]+|#[0-9]+|\[(?:done|stall)\])").expect("valid board token regex"));

pub(super) fn collapse_whitespace(s: &str) -> String {
    WHITESPACE_RE.replace_all(s, " ").into_owned()
}

fn is_default_hidden(t: SessionEventType) -> bool {
    matches!(t, SessionEventType::ToolResult | SessionEventType::RunStart | SessionEventType::RunEnd)
}

pub(crate) fn is_chat_hidden(t: SessionEventType) -> bool {
    matches!(
        t,
        SessionEventType::RunStart
            | SessionEventType::ToolResult
            | SessionEventType::PermissionRequest
            | SessionEventType::PermissionResolved
            | SessionEventType::InteractionRequest
            | SessionEventType::RunEnd
    )
}

/// Merges `incoming` events into `log` by `seq` and `revision`, independent of
/// arrival order, capping to `limit` when provided.
pub fn merge_steps(mut log: Vec<SessionEvent>, incoming: &[SessionEvent], limit: Option<usize>, replace_same_revision: bool) -> Vec<SessionEvent> {
    if incoming.is_empty() {
        return log;
    }
    if incoming.len() == 1 {
        let s = &incoming[0];
        if let Some(last) = log.last_mut() {
            if s.seq > last.seq {
                if let Some(cap) = limit
                    && log.len() >= cap
                {
                    let drain_n = log.len() - cap + 1;
                    log.drain(0..drain_n);
                }
                log.push(s.clone());
                return log;
            }
            if s.seq == last.seq {
                let stale = if replace_same_revision {
                    s.revision < last.revision
                } else {
                    s.revision <= last.revision
                };
                if !stale {
                    *last = s.clone();
                }
                return log;
            }
        } else {
            return vec![s.clone()];
        }
    }

    let mut by_seq: BTreeMap<i64, SessionEvent> = log.into_iter().map(|s| (s.seq, s)).collect();
    for s in incoming {
        let replace = by_seq.get(&s.seq).is_none_or(|before| {
            if replace_same_revision {
                s.revision >= before.revision
            } else {
                s.revision > before.revision
            }
        });
        if replace {
            by_seq.insert(s.seq, s.clone());
        }
    }
    let mut all: Vec<SessionEvent> = by_seq.into_values().collect();
    if let Some(cap) = limit
        && all.len() > cap
    {
        all.drain(0..all.len() - cap);
    }
    all
}

fn filter_shown_events(log: &[SessionEvent], hidden: impl Fn(SessionEventType) -> bool) -> Vec<SessionEvent> {
    let mut results: HashMap<i64, &SessionEvent> = HashMap::new();
    for e in log {
        if let Some(call_seq) = e.call() {
            results.insert(call_seq, e);
        }
    }
    let mut out = Vec::with_capacity(log.len());
    for e in log {
        if hidden(e.event_type()) {
            continue;
        }
        if e.event_type() == SessionEventType::ToolCall
            && let Some(res) = results.get(&e.seq)
        {
            let mut merged = e.clone();
            if let vibevalley_protocol::SessionEventKind::ToolCall { output, ok, attachments, .. } = &mut merged.kind {
                if let Some(res_out) = res.output() {
                    *output = Some(res_out.to_string());
                }
                if let Some(res_ok) = res.ok() {
                    *ok = Some(res_ok);
                }
                if let Some(res_att) = res.attachments() {
                    *attachments = Some(res_att.to_vec());
                }
            }
            out.push(merged);
            continue;
        }
        out.push(e.clone());
    }
    out
}

/// Folds `tool/result` onto its matching `tool/call` (`call == seq`) and drops run/result wrappers.
pub fn shown_events(log: &[SessionEvent]) -> Vec<SessionEvent> {
    filter_shown_events(log, is_default_hidden)
}

/// Folds `tool/result` onto its matching `tool/call` and drops non-chat lifecycle/prompt wrappers.
pub fn visible_chat_steps(steps: &[SessionEvent]) -> Vec<SessionEvent> {
    filter_shown_events(steps, is_chat_hidden)
}

/// Splits where `run` changes; the first top-level `user/message` becomes `asked`.
pub fn runs_of(steps: &[SessionEvent]) -> Vec<TrajectoryRunView> {
    let mut views: Vec<TrajectoryRunView> = Vec::new();
    for s in steps {
        let same_run = views.last().is_some_and(|v| v.run == s.run);
        if !same_run {
            views.push(TrajectoryRunView {
                run: s.run.clone(),
                asked: None,
                steps: Vec::new(),
                summary: TrajectorySummary::default(),
            });
        }
        let view = views.last_mut().expect("non-empty run view");
        if view.asked.is_none() && view.steps.is_empty() && s.event_type() == SessionEventType::UserMessage && s.under.is_none() {
            view.asked = Some(s.clone());
        } else {
            view.steps.push(s.clone());
        }
    }
    views
}

fn all_of(r: &TrajectoryRunView) -> Vec<&SessionEvent> {
    let mut all = Vec::with_capacity(usize::from(r.asked.is_some()) + r.steps.len());
    if let Some(asked) = &r.asked {
        all.push(asked);
    }
    all.extend(&r.steps);
    all
}

/// Per-step duration in milliseconds: pairs `tool/call` with `tool/result` (or `end_ms`
/// while running) and measures other steps until the next event in their run.
pub fn step_durations_of(log: &[SessionEvent], end_ms: i64) -> Vec<TrajectoryStepDuration> {
    let mut durations: BTreeMap<i64, i64> = BTreeMap::new();
    let shown = shown_events(log);
    let views = runs_of(&shown);

    for (idx, view) in views.iter().enumerate() {
        let all = all_of(view);
        let last_time = all.last().map_or(end_ms, |e| e.time);
        let run_end = if idx + 1 == views.len() { end_ms.max(last_time) } else { last_time };
        for (i, step) in all.iter().enumerate() {
            if matches!(
                step.event_type(),
                SessionEventType::LlmUsage | SessionEventType::RunError | SessionEventType::ToolCall
            ) {
                continue;
            }
            let until = all.get(i + 1).map_or(run_end, |next| next.time);
            durations.insert(step.seq, (until - step.time).max(0));
        }
    }

    let mut open_calls: BTreeMap<i64, (i64, Option<&str>)> = BTreeMap::new();
    let mut run_ends: HashMap<Option<&str>, i64> = HashMap::new();
    for e in log {
        if matches!(e.event_type(), SessionEventType::RunStart | SessionEventType::RunEnd) {
            continue;
        }
        let run_key = e.run.as_deref();
        let entry = run_ends.entry(run_key).or_insert(0);
        if e.time > *entry {
            *entry = e.time;
        }
        if e.event_type() == SessionEventType::ToolCall {
            open_calls.insert(e.seq, (e.time, run_key));
        } else if let Some(call_seq) = e.call()
            && let Some((call_time, _)) = open_calls.remove(&call_seq)
        {
            durations.insert(call_seq, (e.time - call_time).max(0));
        }
    }

    let last_run = views.last().and_then(|v| v.run.as_deref());
    for (seq, (call_time, call_run)) in open_calls {
        let observed_end = run_ends.get(&call_run).copied().unwrap_or(call_time);
        let fallback_end = if call_run == last_run { end_ms.max(observed_end) } else { observed_end };
        durations.insert(seq, (fallback_end - call_time).max(0));
    }

    durations
        .into_iter()
        .map(|(seq, duration_ms)| TrajectoryStepDuration { seq, duration_ms })
        .collect()
}

/// Each run's fraction of the waterfall track (summing to 1); dampens extreme duration ratios
/// so short runs remain legible.
pub fn waterfall_shares(durations: &[f64]) -> Vec<f64> {
    if durations.is_empty() {
        return Vec::new();
    }
    let n = durations.len() as f64;
    let safe: Vec<f64> = durations.iter().map(|&d| if d.is_finite() && d > 0.0 { d } else { 0.0 }).collect();
    let total: f64 = safe.iter().sum();
    if total <= 0.0 {
        return vec![1.0 / n; safe.len()];
    }

    let positive_count = safe.iter().filter(|&&d| d > 0.0).count();
    let min_pos = safe.iter().copied().filter(|&d| d > 0.0).fold(f64::INFINITY, f64::min);
    let max_pos = safe.iter().copied().filter(|&d| d > 0.0).fold(0.0_f64, f64::max);
    if max_pos / min_pos <= WATERFALL_RATIO_THRESHOLD {
        return safe.into_iter().map(|d| d / total).collect();
    }

    let min_share = WATERFALL_MIN_RUN_SHARE.min(1.0 / n);
    let extra = 1.0 - (positive_count as f64) * min_share;
    let weights: Vec<f64> = safe.iter().map(|&d| if d > 0.0 { d.sqrt() } else { 0.0 }).collect();
    let weight_total: f64 = weights.iter().sum();
    safe.iter()
        .zip(weights.iter())
        .map(|(&d, &w)| if d > 0.0 { min_share + (extra * w) / weight_total } else { 0.0 })
        .collect()
}

/// Builds waterfall run intervals and lane spans from `log`.
pub fn waterfall_of(log: &[SessionEvent], end_ms: i64) -> TrajectoryWaterfall {
    let top: Vec<SessionEvent> = log
        .iter()
        .filter(|e| e.under.is_none() && !matches!(e.event_type(), SessionEventType::RunStart | SessionEventType::RunEnd))
        .cloned()
        .collect();
    let views = runs_of(&top);
    let mut ranges: Vec<[i64; 2]> = Vec::new();
    let mut spans: Vec<TrajectoryLaneSpan> = Vec::new();

    for (g, view) in views.iter().enumerate() {
        let steps = all_of(view);
        let (Some(first), Some(last)) = (steps.first(), steps.last()) else {
            continue;
        };
        let from = first.time;
        let to = if g + 1 == views.len() && end_ms > last.time { end_ms } else { last.time };
        ranges.push([from, to]);

        let mut calls: BTreeMap<i64, i64> = BTreeMap::new();
        let mut waiting = from;
        let mut open: Option<(i64, i64)> = None;
        let mut prev = from;

        let close_open = |at: i64, open: &mut Option<(i64, i64)>, spans: &mut Vec<TrajectoryLaneSpan>| {
            if let Some((start, seq)) = open.take() {
                spans.push(TrajectoryLaneSpan {
                    lane: TrajectoryWaterfallLane::Model,
                    start,
                    end: if at < start { start } else { at },
                    seq,
                });
            }
        };

        for (i, e) in steps.iter().enumerate() {
            match e.event_type() {
                SessionEventType::UserMessage => {
                    close_open(prev, &mut open, &mut spans);
                    spans.push(TrajectoryLaneSpan {
                        lane: TrajectoryWaterfallLane::Asked,
                        start: e.time,
                        end: steps.get(i + 1).map_or(to, |next| next.time),
                        seq: e.seq,
                    });
                    waiting = e.time;
                }
                SessionEventType::AssistantThinking | SessionEventType::AssistantMessage | SessionEventType::ToolCall => {
                    if open.is_none() {
                        let start = if e.time - waiting > MODEL_WAIT_LIMIT_MS { e.time } else { waiting };
                        open = Some((start, e.seq));
                    }
                    if e.event_type() == SessionEventType::ToolCall {
                        calls.insert(e.seq, e.time);
                    }
                }
                SessionEventType::LlmUsage | SessionEventType::RunError => {
                    close_open(e.time, &mut open, &mut spans);
                    waiting = e.time;
                }
                SessionEventType::ToolResult => {
                    close_open(prev, &mut open, &mut spans);
                    if let Some(call_seq) = e.call()
                        && let Some(start) = calls.remove(&call_seq)
                    {
                        spans.push(TrajectoryLaneSpan {
                            lane: TrajectoryWaterfallLane::Tool,
                            start,
                            end: e.time,
                            seq: call_seq,
                        });
                    }
                    waiting = e.time;
                }
                SessionEventType::MemoryRecalled if open.is_none() => {
                    waiting = e.time;
                }
                _ => {}
            }
            prev = e.time;
        }
        close_open(to, &mut open, &mut spans);
        for (seq, start) in calls {
            spans.push(TrajectoryLaneSpan {
                lane: TrajectoryWaterfallLane::Tool,
                start,
                end: to,
                seq,
            });
        }
    }

    let took: Vec<f64> = ranges.iter().map(|[from, to]| (to - from) as f64).collect();
    let runs = ranges
        .iter()
        .zip(waterfall_shares(&took))
        .map(|(&[start, end], share)| TrajectoryWaterfallRun { start, end, share })
        .collect();
    TrajectoryWaterfall { runs, spans }
}

/// Computes trajectory footer summary metrics (runs, visible non-usage steps, lane ms, token sums).
pub fn summary_of(log: &[SessionEvent], end_ms: i64) -> TrajectorySummary {
    let shown = shown_events(log);
    let fall = waterfall_of(log, end_ms);
    let sum_lane = |lane: TrajectoryWaterfallLane| -> i64 { fall.spans.iter().filter(|s| s.lane == lane).map(|s| s.end - s.start).sum() };
    let mut input = 0_i64;
    let mut cache_read = 0_i64;
    let mut output = 0_i64;
    for e in log {
        if let Some(tok) = e.tokens() {
            input += tok.input;
            cache_read += tok.cache_read;
            output += tok.output;
        }
    }
    TrajectorySummary {
        runs: runs_of(&shown).len() as i64,
        steps: shown.iter().filter(|e| e.event_type() != SessionEventType::LlmUsage).count() as i64,
        model_ms: sum_lane(TrajectoryWaterfallLane::Model),
        tool_ms: sum_lane(TrajectoryWaterfallLane::Tool),
        input,
        cache_read,
        output,
    }
}

/// Formats a `tool/call`'s input: `$ <command>` when it has a JSON `command`/`CommandLine`/`cmd` field,
/// pretty-printed JSON for objects, otherwise raw trimmed text.
pub fn readable_input(step: &SessionEvent) -> String {
    let raw = step.input().map_or("", str::trim);
    if raw.is_empty() {
        return String::new();
    }
    if let Ok(obj) = serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw) {
        if let Some(cmd) = first_string_field(&obj, &["command", "CommandLine", "cmd"]) {
            return format!("$ {cmd}");
        }
        if let Some(arr) = obj.get("command").and_then(serde_json::Value::as_array) {
            let parts: Vec<&str> = arr.iter().filter_map(serde_json::Value::as_str).collect();
            if !parts.is_empty() {
                return format!("$ {}", parts.join(" "));
            }
        }
        if let Ok(pretty) = serde_json::to_string_pretty(&obj) {
            return pretty;
        }
    }
    raw.to_string()
}

fn clean_envelope_line(line: &str) -> String {
    let trimmed = line.trim();
    if let Some(cap) = ENVELOPE_LINE_RE.captures(trimmed) {
        let from = cap.get(1).map_or("", |m| m.as_str()).trim();
        let text = cap.get(2).map_or("", |m| m.as_str()).trim();
        if !from.is_empty() && !text.is_empty() {
            return format!("{from}: {text}");
        }
        return if !text.is_empty() { text.to_string() } else { from.to_string() };
    }
    trimmed.to_string()
}

fn first_payload_line(block: &str) -> String {
    block
        .split('\n')
        .map(str::trim)
        .find(|l| !l.is_empty() && !l.starts_with('│'))
        .map(clean_envelope_line)
        .unwrap_or_default()
}

fn is_scaffold_block_start(line: &str) -> bool {
    SCAFFOLD.scaffold_block_starts.iter().any(|p| line.starts_with(p.as_str()))
}

fn is_situation_line(line: &str) -> bool {
    SCAFFOLD.situation_prefixes.iter().any(|p| line.starts_with(p.as_str()))
        || line.starts_with("- ")
        || line.starts_with("+ ")
        || line.starts_with("− ")
        || line.starts_with("[target=")
        || line.starts_with('│')
}

/// Strips Markdown formatting to plain single-line text for collapsed step previews.
fn strip_markdown_summary(body: &str) -> String {
    if !body.contains("```") {
        return crate::rules::plain_text(body);
    }
    let without_fences: String = body.lines().filter(|line| !line.trim_start().starts_with("```")).collect::<Vec<_>>().join("\n");
    let plain = crate::rules::plain_text(&without_fences);
    if !plain.is_empty() {
        plain
    } else {
        collapse_whitespace(&without_fences).trim().to_string()
    }
}

/// Strips internal orchestrator prompt-injection scaffolding for collapsed trajectory rows.
/// Returns empty string when only scaffolding was present so callers can localize a context-update label.
pub fn collapsed_step_summary_raw(step_type: SessionEventType, body: &str) -> String {
    if step_type != SessionEventType::UserMessage || !PROMPT_SCAFFOLDING_RE.is_match(body) {
        return strip_markdown_summary(body);
    }
    if let Some(pos) = body.rfind(SCAFFOLD.user_said_marker.as_str()) {
        let after = &body[pos + SCAFFOLD.user_said_marker.len()..];
        let said = strip_markdown_summary(after);
        if !said.is_empty() {
            return said;
        }
    }
    if let Some(cap) = CHAT_BLOCK_RE.captures(body) {
        let target = cap.get(1).map_or("", |m| m.as_str()).trim();
        let first = first_payload_line(cap.get(2).map_or("", |m| m.as_str()));
        if !first.is_empty() {
            let one = strip_markdown_summary(&first);
            if !one.is_empty() {
                return if target.is_empty() { one } else { format!("{target} · {one}") };
            }
        }
    }
    if let Some(cap) = EVENT_BLOCK_RE.captures(body) {
        let first = first_payload_line(cap.get(1).map_or("", |m| m.as_str()));
        if !first.is_empty() {
            let one = strip_markdown_summary(&first);
            if !one.is_empty() {
                return one;
            }
        }
    }

    let mut source_label = String::new();
    let mut kept: Vec<String> = Vec::new();
    let mut skipping_block = false;
    for raw_line in body.split('\n') {
        let line = raw_line.trim();
        if line.is_empty() {
            if skipping_block {
                skipping_block = false;
            }
            continue;
        }
        if line.starts_with(SCAFFOLD.now_prefix.as_str()) {
            continue;
        }
        if is_scaffold_block_start(line) {
            skipping_block = true;
            continue;
        }
        if let Some(cap) = SOURCE_HEAD_RE.captures(line) {
            skipping_block = false;
            let kind = cap.get(1).map_or("", |m| m.as_str()).trim();
            if !kind.is_empty() && !SCAFFOLD.ignored_source_kinds.iter().any(|k| k == kind) {
                source_label = kind.to_string();
            }
            continue;
        }
        if skipping_block {
            if is_situation_line(line) || raw_line.starts_with("  ") {
                continue;
            }
            skipping_block = false;
        }
        if PARENTHETICAL_HINT_RE.is_match(line) {
            continue;
        }
        kept.push(clean_envelope_line(line));
    }

    let summary = strip_markdown_summary(&kept.join(" "));
    if !summary.is_empty() {
        return if source_label.is_empty() {
            summary
        } else {
            format!("{source_label} · {summary}")
        };
    }
    source_label
}

/// Fills each run view's own summary from the raw events behind it (a `tool/result` goes with its call).
fn with_run_summaries(mut views: Vec<TrajectoryRunView>, events: &[SessionEvent], end_ms: i64) -> Vec<TrajectoryRunView> {
    let mut view_of: HashMap<i64, usize> = HashMap::new();
    for (i, view) in views.iter().enumerate() {
        for e in view.asked.iter().chain(&view.steps) {
            view_of.insert(e.seq, i);
        }
    }
    let mut raw: Vec<Vec<SessionEvent>> = vec![Vec::new(); views.len()];
    for e in events {
        let key = e.call().unwrap_or(e.seq);
        if let Some(&i) = view_of.get(&key) {
            raw[i].push(e.clone());
        }
    }
    let last = views.len().saturating_sub(1);
    for (i, (view, log)) in views.iter_mut().zip(raw).enumerate() {
        view.summary = summary_of(&log, if i == last { end_ms } else { 0 });
    }
    views
}

/// Projects the full trajectory payload (`shown`, `runs`, `waterfall`, `summary`, `step_durations`, `step_meta`, `telemetry`).
pub fn project_trajectory(events: &[SessionEvent], end_ms: i64) -> SessionTrajectoryProjection {
    let shown = shown_events(events);
    let runs = with_run_summaries(runs_of(&shown), events, end_ms);
    let waterfall = waterfall_of(events, end_ms);
    let summary = summary_of(events, end_ms);
    let step_durations = step_durations_of(events, end_ms);
    let duration_map: HashMap<i64, i64> = step_durations.iter().map(|d| (d.seq, d.duration_ms)).collect();
    let step_meta = shown
        .iter()
        .map(|s| {
            let readable = readable_input(s);
            let collapsed = matches!(
                s.event_type(),
                SessionEventType::UserMessage | SessionEventType::AssistantMessage | SessionEventType::AssistantThinking | SessionEventType::RunError
            )
            .then(|| collapsed_step_summary_raw(s.event_type(), s.text()));
            let (tool_name, arg_summary, result_summary) = summarize_tool_step(s);
            let target = (s.event_type() == SessionEventType::ToolCall)
                .then(|| extract_tool_target(s.action(), s.tool(), s.input(), s.text()))
                .flatten();
            TrajectoryStepMeta {
                seq: s.seq,
                duration_ms: duration_map.get(&s.seq).copied().unwrap_or(0),
                readable_input: (!readable.is_empty()).then_some(readable),
                collapsed_summary: collapsed,
                tool_name,
                arg_summary,
                result_summary,
                target,
            }
        })
        .collect();
    let telemetry: SessionTelemetry = crate::telemetry::fold_session_telemetry(events).unwrap_or_default();
    SessionTrajectoryProjection {
        shown,
        runs,
        waterfall,
        summary,
        step_durations,
        step_meta,
        telemetry,
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::trajectory::*;
    use vibevalley_protocol::{
        ActivityCommandPreview, ActivityEditedFile, BoardTextToken, BoardTextTokenKind, ChatFeedItem, EventTokens, ToolAction, ToolTarget,
    };

    fn step(seq: i64, r#type: SessionEventType) -> SessionEvent {
        SessionEvent::new(
            seq,
            1,
            1_700_000_000_000 + seq * 1_000,
            vibevalley_protocol::SessionEventKind::from_type_and_text(r#type, String::new()),
        )
    }

    fn tool_call_step(seq: i64, action: Option<ToolAction>, tool: Option<&str>, input: Option<&str>, ok: Option<bool>, under: Option<i64>) -> SessionEvent {
        let mut ev = SessionEvent::new(
            seq,
            1,
            1_700_000_000_000 + seq * 1_000,
            vibevalley_protocol::SessionEventKind::ToolCall {
                text: String::new(),
                action,
                action_text: None,
                tool: tool.map(Into::into),
                input: input.map(Into::into),
                output: None,
                ok,
                attachments: None,
                connection: None,
            },
        );
        ev.under = under;
        ev
    }

    fn tool_result_step(seq: i64, call: i64, ok: Option<bool>) -> SessionEvent {
        SessionEvent::new(
            seq,
            1,
            1_700_000_000_000 + seq * 1_000,
            vibevalley_protocol::SessionEventKind::ToolResult {
                call: Some(call),
                text: String::new(),
                output: None,
                ok,
                attachments: None,
            },
        )
    }

    #[test]
    fn waterfall_shares_handle_empty_zero_mild_and_extreme_ratios() {
        assert!(waterfall_shares(&[]).is_empty());

        assert_eq!(waterfall_shares(&[0.0, 0.0, 0.0]), vec![1.0 / 3.0; 3]);
        assert_eq!(waterfall_shares(&[-5.0, 0.0]), vec![0.5, 0.5]);

        let mild = waterfall_shares(&[10_000.0, 40_000.0, 30_000.0]);
        assert!((mild[0] - 0.125).abs() < 1e-9);
        assert!((mild[1] - 0.5).abs() < 1e-9);
        assert!((mild[2] - 0.375).abs() < 1e-9);

        let eleven_seconds = 11_000.0;
        let seven_hours = ((7 * 60 + 36) * 60_000) as f64;
        let shares = waterfall_shares(&[eleven_seconds, seven_hours]);
        assert_eq!(shares.len(), 2);
        assert!(shares[0] >= WATERFALL_MIN_RUN_SHARE);
        assert!(shares[1] > shares[0]);
        assert!((shares.iter().sum::<f64>() - 1.0).abs() < 1e-9);

        let with_zero = waterfall_shares(&[0.0, eleven_seconds, seven_hours]);
        assert_eq!(with_zero[0], 0.0);
        assert!(with_zero[1] >= WATERFALL_MIN_RUN_SHARE);
        assert!(with_zero[2] > with_zero[1]);
        assert!((with_zero.iter().sum::<f64>() - 1.0).abs() < 1e-9);
    }

    #[test]
    fn projection_gives_each_run_its_own_summary_and_waterfall_share() {
        let mut result = tool_result_step(3, 2, None);
        result.run = Some("r1".into());
        result.time = 4_000;
        let log = [
            at(1, SessionEventType::UserMessage, Some("r1"), 1_000),
            at(2, SessionEventType::ToolCall, Some("r1"), 2_000),
            result,
            at(4, SessionEventType::AssistantMessage, Some("r1"), 5_000),
            at(5, SessionEventType::UserMessage, Some("r2"), 9_000),
            at(6, SessionEventType::AssistantMessage, Some("r2"), 9_500),
        ];
        let p = project_trajectory(&log, 9_500);
        assert_eq!(p.runs.len(), 2);
        assert_eq!((p.runs[0].summary.model_ms, p.runs[0].summary.tool_ms), (2_000, 2_000));
        assert_eq!((p.runs[0].summary.runs, p.runs[0].summary.steps), (1, 3));
        assert_eq!((p.runs[1].summary.model_ms, p.runs[1].summary.tool_ms), (500, 0));
        assert_eq!(p.summary.model_ms, p.runs.iter().map(|r| r.summary.model_ms).sum::<i64>());
        assert_eq!(p.waterfall.runs.len(), 2);
        assert!((p.waterfall.runs.iter().map(|r| r.share).sum::<f64>() - 1.0).abs() < 1e-9);
    }

    #[test]
    fn collapsed_step_summary_strips_markdown_for_user_and_assistant() {
        let md_user = "【现在】 2026-11-30\n\n用户说：**网关架构双周同步** — 见 [文档](https://x.dev/a)";
        assert_eq!(collapsed_step_summary_raw(SessionEventType::UserMessage, md_user), "网关架构双周同步 — 见 文档");
        let md_code = "```rust\nfn main() {}\n```";
        assert_eq!(collapsed_step_summary_raw(SessionEventType::AssistantMessage, md_code), "fn main() {}");
        let unclosed = "```rust\nlet x = 1;";
        assert_eq!(collapsed_step_summary_raw(SessionEventType::AssistantThinking, unclosed), "let x = 1;");
    }

    #[test]
    fn collapsed_step_summary_strips_orchestrator_scaffolding() {
        let user_prompt = [
            "【现在】2026-11-26 21:00",
            "【现状】",
            "用户的语言：zh（你说的话、写给用户和帮工的都用它）",
            "仓库（工作目录 /var/folders/xx/work 下的文件夹）：app",
            "[来源：用户]",
            "用户说：帮我把登录超时修一下",
        ]
        .join("\n");
        assert_eq!(collapsed_step_summary_raw(SessionEventType::UserMessage, &user_prompt), "帮我把登录超时修一下");

        let chat_prompt = [
            "【现在】2026-11-26 21:05",
            "【现状变了】",
            "+ - 小林（在忙）",
            "[来源：群聊]（帮工写的是它的汇报）",
            "【群聊】#general 里有给你的话：",
            "[target=#general msg=12 from=小林] 所有单元测试都通过了",
            "  │ [附件 log.txt：/tmp/log.txt]",
            "",
            "你的回答会发在 #general。",
        ]
        .join("\n");
        assert_eq!(
            collapsed_step_summary_raw(SessionEventType::UserMessage, &chat_prompt),
            "#general · 小林: 所有单元测试都通过了"
        );

        let cron_prompt = [
            "【现在】2026-11-26 09:00",
            "【现状】",
            "仓库（工作目录 /var/folders/xx/work 下的文件夹）：app",
            "",
            "[来源：定时]",
            "每天九点跑一遍回归测试",
        ]
        .join("\n");
        assert_eq!(
            collapsed_step_summary_raw(SessionEventType::UserMessage, &cron_prompt),
            "定时 · 每天九点跑一遍回归测试"
        );

        let scaffolding_only = "【现在】2026-11-26 09:00\n【现状】\n用户的语言：zh\n仓库（工作目录 /var/folders/xx 下的文件夹）：（还没有）";
        assert_eq!(collapsed_step_summary_raw(SessionEventType::UserMessage, scaffolding_only), "");
        assert_eq!(
            collapsed_step_summary_raw(SessionEventType::UserMessage, "Fix login timeout"),
            "Fix login timeout"
        );
    }

    fn at(seq: i64, r#type: SessionEventType, run: Option<&str>, time: i64) -> SessionEvent {
        let mut e = step(seq, r#type);
        e.run = run.map(Into::into);
        e.time = time;
        e
    }

    const HOUR: i64 = 3_600_000;
    const MIN: i64 = 60_000;

    #[test]
    fn regression_summary_closes_model_time_at_each_new_user_message() {
        // Two turns twelve hours apart in one run-less log: the idle night is not model time.
        let log = [
            at(1, SessionEventType::UserMessage, None, 1_000),
            at(2, SessionEventType::AssistantMessage, None, 6_000),
            at(3, SessionEventType::UserMessage, None, 1_000 + 12 * HOUR + 5 * MIN),
            at(4, SessionEventType::AssistantMessage, None, 5_000 + 12 * HOUR + 5 * MIN),
        ];
        let summary = summary_of(&log, 5_000 + 12 * HOUR + 5 * MIN);
        assert_eq!(summary.model_ms, 9_000);
        assert_eq!(summary.tool_ms, 0);
    }

    #[test]
    fn regression_summary_skips_a_long_wait_before_the_model_starts() {
        // A message queued overnight: the model's time starts when it first answers, not when it was asked.
        let log = [
            at(1, SessionEventType::UserMessage, Some("r1"), 1_000),
            at(2, SessionEventType::AssistantThinking, Some("r1"), 1_000 + 12 * HOUR),
            at(3, SessionEventType::AssistantMessage, Some("r1"), 4_000 + 12 * HOUR),
        ];
        let summary = summary_of(&log, 4_000 + 12 * HOUR);
        assert_eq!(summary.model_ms, 3_000);
    }

    #[test]
    fn summary_counts_model_and_tool_time_of_a_finished_run() {
        let mut result = tool_result_step(4, 3, None);
        result.run = Some("r1".into());
        result.time = 15_500;
        let log = [
            at(1, SessionEventType::UserMessage, Some("r1"), 10_000),
            at(2, SessionEventType::AssistantThinking, Some("r1"), 12_000),
            at(3, SessionEventType::ToolCall, Some("r1"), 13_000),
            result,
            at(5, SessionEventType::AssistantMessage, Some("r1"), 16_500),
            at(6, SessionEventType::ToolCall, Some("r1"), 16_500),
        ];
        let summary = summary_of(&log, 16_500);
        assert_eq!(summary.model_ms, 4_000);
        assert_eq!(summary.tool_ms, 2_500);
    }

    #[test]
    fn step_durations_pair_tool_calls_with_results() {
        let mut s1 = step(1, SessionEventType::UserMessage);
        s1.run = Some("r1".into());
        s1.time = 1_000;
        let mut s2 = step(2, SessionEventType::AssistantThinking);
        s2.run = Some("r1".into());
        s2.time = 1_500;
        let mut s3 = step(3, SessionEventType::ToolCall);
        s3.run = Some("r1".into());
        s3.time = 2_000;
        let mut s4 = step(4, SessionEventType::ToolCall);
        s4.run = Some("r1".into());
        s4.time = 2_200;
        let mut s5 = tool_result_step(5, 3, None);
        s5.run = Some("r1".into());
        s5.time = 2_800;
        let mut s6 = tool_result_step(6, 4, None);
        s6.run = Some("r1".into());
        s6.time = 3_700;
        let mut s7 = step(7, SessionEventType::AssistantMessage);
        s7.run = Some("r1".into());
        s7.time = 4_000;
        let mut s8 = step(8, SessionEventType::ToolCall);
        s8.run = Some("r2".into());
        s8.time = 5_000;

        let map: BTreeMap<i64, i64> = step_durations_of(&[s1, s2, s3, s4, s5, s6, s7, s8], 7_500)
            .into_iter()
            .map(|d| (d.seq, d.duration_ms))
            .collect();
        assert_eq!(map[&1], 500);
        assert_eq!(map[&2], 500);
        assert_eq!(map[&3], 800);
        assert_eq!(map[&4], 1_500);
        assert_eq!(map[&7], 0);
        assert_eq!(map[&8], 2_500);
    }

    #[test]
    fn extracts_tool_targets_telemetry_board_tokens_and_chat_groups() {
        let target1 = extract_tool_target(
            Some(ToolAction::ReadFile),
            Some("read_file"),
            Some(r#"{"file_path":"crates/runtime/src/oar/acp/mod.rs","start_line":136}"#),
            "",
        );
        assert_eq!(
            target1,
            Some(ToolTarget {
                path: "crates/runtime/src/oar/acp/mod.rs".into(),
                line: Some(136),
                can_diff: false,
            })
        );

        let target2 = extract_tool_target(
            Some(ToolAction::EditFile),
            Some("replace_file_content"),
            Some(r#"{"TargetFile":"apps/mac/src/panes.rs","StartLine":42}"#),
            "",
        );
        assert_eq!(
            target2,
            Some(ToolTarget {
                path: "apps/mac/src/panes.rs".into(),
                line: Some(42),
                can_diff: true,
            })
        );

        let target3 = extract_tool_target(Some(ToolAction::ReadFile), None, None, "apps/mac/ui/workspace/ChatPane.tsx:88");
        assert_eq!(
            target3,
            Some(ToolTarget {
                path: "apps/mac/ui/workspace/ChatPane.tsx".into(),
                line: Some(88),
                can_diff: false,
            })
        );

        assert!(extract_tool_target(Some(ToolAction::RunCommand), None, Some(r#"{"command":"cargo test"}"#), "").is_none());

        let mut u = step(1, SessionEventType::UserMessage);
        *u.text_mut() = "Upgrade ACP".into();
        let tc = tool_call_step(2, Some(ToolAction::ReadFile), None, None, None, None);
        let tr = tool_result_step(3, 2, Some(true));
        let lu = SessionEvent::new(
            4,
            1,
            1_700_000_004_000,
            vibevalley_protocol::SessionEventKind::LlmUsage {
                text: String::new(),
                tokens: Some(EventTokens {
                    input: 76_000,
                    cache_read: 62_400,
                    output: 6_800,
                    cache_write: None,
                    reasoning: Some(2_100),
                    context_used: Some(76_000),
                    context_window: Some(200_000),
                    cost_micros: None,
                }),
            },
        );
        let tel = compute_telemetry(&[u, tc, tr, lu], None, 200_000);
        assert!(tel.has_data);
        assert_eq!(tel.turns, 1);
        assert_eq!(tel.tool_count, 1);
        assert_eq!(tel.cached_read, 62_400);
        assert_eq!(tel.uncached_input, 13_600);
        assert_eq!(tel.output, 6_800);
        assert_eq!(tel.reasoning, 2_100);
        assert_eq!(tel.context_pct, 38);
        assert_eq!(tel.cache_hit_pct, 82);

        let tokens = parse_board_tokens("@verifier [done] Verified #185 with @all");
        assert_eq!(
            tokens,
            vec![
                BoardTextToken {
                    kind: BoardTextTokenKind::Mention,
                    value: "@verifier".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Text,
                    value: " ".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Tag,
                    value: "[done]".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Text,
                    value: " Verified ".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Seq,
                    value: "#185".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Text,
                    value: " with ".into(),
                },
                BoardTextToken {
                    kind: BoardTextTokenKind::Mention,
                    value: "@all".into(),
                },
            ]
        );
    }

    #[test]
    fn groups_chat_steps_and_parses_todo_checklists() {
        let mut s5 = step(5, SessionEventType::AssistantThinking);
        *s5.text_mut() = "Planning edits".into();
        let s6 = tool_call_step(
            6,
            Some(ToolAction::ReadFile),
            None,
            Some(r#"{"path":"src/a.rs","start_line":10}"#),
            Some(true),
            None,
        );
        let s7 = tool_call_step(
            7,
            Some(ToolAction::Search),
            None,
            Some(r#"{"query":"Handshake","path":"src"}"#),
            Some(true),
            None,
        );
        let s8 = tool_call_step(
            8,
            Some(ToolAction::EditFile),
            Some("replace_file_content"),
            Some(r#"{"path":"src/a.rs","StartLine":15}"#),
            Some(true),
            None,
        );
        let s9 = tool_call_step(
            9,
            Some(ToolAction::EditFile),
            Some("replace_file_content"),
            Some(r#"{"path":"src/a.rs","StartLine":42}"#),
            Some(true),
            None,
        );
        let s10 = tool_call_step(10, Some(ToolAction::RunCommand), None, Some(r#"{"command":"cargo test"}"#), Some(false), None);

        let items = group_chat_steps(&[
            step(1, SessionEventType::UserMessage),
            step(2, SessionEventType::AssistantThinking),
            step(3, SessionEventType::AssistantMessage),
            step(4, SessionEventType::UserMessage),
            s5,
            s6,
            s7,
            s8,
            s9,
            s10,
        ]);
        assert_eq!(items.len(), 6);
        assert!(matches!(&items[4], ChatFeedItem::Step { key, step, .. } if key == "s:5" && step.event_type() == SessionEventType::AssistantThinking));
        match &items[5] {
            ChatFeedItem::Activity { key, summary, trailing, .. } => {
                assert_eq!(key, "g:6");
                assert!(*trailing);
                assert_eq!(summary.total_steps, 5);
                assert_eq!(summary.thinking_count, 0);
                assert_eq!(summary.read_count, 1);
                assert_eq!(summary.search_count, 1);
                assert_eq!(summary.edit_count, 2);
                assert_eq!(summary.command_count, 1);
                assert_eq!(summary.total_tools, 5);
                assert_eq!(summary.failed_count, 1);
                assert_eq!(summary.duration_ms, 4_000);
                assert_eq!(
                    summary.edited_files,
                    vec![ActivityEditedFile {
                        path: "src/a.rs".into(),
                        line: Some(42),
                        can_diff: true,
                    }]
                );
                assert_eq!(
                    summary.latest_command,
                    Some(ActivityCommandPreview {
                        seq: 10,
                        command: "cargo test".into(),
                        running: false,
                        failed: true,
                    })
                );
            }
            other => panic!("expected activity cluster, got {other:?}"),
        }

        let todo_step = tool_call_step(
            1,
            Some(ToolAction::Other),
            Some("update_steps"),
            Some(r#"{"steps":[{"status":"done","title":"Step 1"},{"status":"in_progress","title":"Step 2"},{"status":"failed","title":"Step 3"}]}"#),
            None,
            None,
        );
        let checklist = parse_todo_checklist(todo_step.seq, todo_step.event_type(), todo_step.tool(), todo_step.input()).expect("todo checklist");
        assert_eq!(checklist.done_count, 1);
        assert_eq!(checklist.in_progress_count, 1);
        assert_eq!(checklist.failed_count, 1);
        assert_eq!(checklist.total_count, 3);
        assert_eq!(format_tool_details(&todo_step).headline, "1/3 · Step 2");
    }

    #[test]
    fn merge_steps_handles_ascending_appends_stale_revisions_and_limit_eviction() {
        let mut e1 = step(1, SessionEventType::AssistantMessage);
        e1.revision = 1;
        let mut e2 = step(2, SessionEventType::AssistantMessage);
        e2.revision = 1;

        let initial = merge_steps(vec![], &[e1, e2], Some(DEFAULT_STEP_LIMIT), false);
        assert_eq!(initial.iter().map(|s| s.seq).collect::<Vec<_>>(), vec![1, 2]);

        let mut e2_rev2 = step(2, SessionEventType::AssistantMessage);
        e2_rev2.revision = 2;
        let replaced = merge_steps(initial, &[e2_rev2.clone()], Some(DEFAULT_STEP_LIMIT), false);
        assert_eq!(replaced.last().map(|s| s.revision), Some(2));

        let same_rev = merge_steps(replaced.clone(), &[e2_rev2], Some(DEFAULT_STEP_LIMIT), false);
        assert_eq!(same_rev.last().map(|s| s.revision), Some(2));

        let mut e2_rev1 = step(2, SessionEventType::AssistantMessage);
        e2_rev1.revision = 1;
        let stale_rev = merge_steps(replaced.clone(), &[e2_rev1], Some(DEFAULT_STEP_LIMIT), false);
        assert_eq!(stale_rev.last().map(|s| s.revision), Some(2));

        let e3 = step(3, SessionEventType::AssistantMessage);
        let with_three = merge_steps(replaced, &[e3], Some(DEFAULT_STEP_LIMIT), false);
        let with_mid = merge_steps(with_three, &[step(0, SessionEventType::UserMessage)], Some(DEFAULT_STEP_LIMIT), false);
        assert_eq!(with_mid.iter().map(|s| s.seq).collect::<Vec<_>>(), vec![0, 1, 2, 3]);

        let mut log = Vec::new();
        for i in 1..=260 {
            log = merge_steps(log, &[step(i, SessionEventType::ToolCall)], Some(DEFAULT_STEP_LIMIT), false);
        }
        assert_eq!(log.len(), DEFAULT_STEP_LIMIT);
        assert_eq!(log.first().map(|s| s.seq), Some(21));
        assert_eq!(log.last().map(|s| s.seq), Some(260));
    }

    fn tool(seq: i64, name: &str, input: &str, under: Option<i64>) -> SessionEvent {
        tool_call_step(seq, None, Some(name), Some(input), None, under)
    }

    #[test]
    fn a_subagent_call_folds_the_steps_it_ran_into_one_group() {
        let mut task = tool(
            2,
            "Task",
            r#"{"description":"Find callers","prompt":"List every caller of foo()","subagent_type":"Explore"}"#,
            None,
        );
        if let vibevalley_protocol::SessionEventKind::ToolCall { output, ok, .. } = &mut task.kind {
            *output = Some("Found 3 callers.".into());
            *ok = Some(true);
        }
        let mut u1 = step(1, SessionEventType::UserMessage);
        *u1.text_mut() = "find foo".into();
        let mut t4 = step(4, SessionEventType::AssistantThinking);
        *t4.text_mut() = "looking".into();
        t4.under = Some(2);
        let mut m6 = step(6, SessionEventType::AssistantMessage);
        *m6.text_mut() = "3 callers".into();
        let steps = vec![
            u1,
            task,
            tool_call_step(
                3,
                Some(ToolAction::Search),
                Some("Grep"),
                Some(r#"{"pattern":"foo\\(","path":"src"}"#),
                None,
                Some(2),
            ),
            t4,
            tool_call_step(5, Some(ToolAction::ReadFile), Some("Read"), Some(r#"{"file_path":"src/a.rs"}"#), None, Some(2)),
            m6,
        ];
        let items = group_chat_steps(&steps);
        let kinds: Vec<&str> = items
            .iter()
            .map(|i| match i {
                ChatFeedItem::Step { .. } => "step",
                ChatFeedItem::Activity { .. } => "activity",
                ChatFeedItem::Subagent { .. } => "subagent",
            })
            .collect();
        assert_eq!(kinds, vec!["step", "subagent", "step"]);
        let ChatFeedItem::Subagent {
            key,
            task,
            steps: children,
            summary,
            duration_ms,
            trailing,
        } = &items[1]
        else {
            panic!("the Task call is a subagent group");
        };
        assert_eq!(key, "t:2");
        assert_eq!(task.seq, 2);
        assert_eq!(children.iter().map(|c| c.step.seq).collect::<Vec<_>>(), vec![3, 4, 5]);
        assert_eq!((summary.search_count, summary.read_count, summary.thinking_count), (1, 1, 1));
        assert_eq!(*duration_ms, Some(4_000));
        assert!(!trailing);
        let entry = chat_tool_entry(&steps[1]);
        assert_eq!(entry.details.headline, "Find callers");
        assert!(matches!(entry.preview, Some(vibevalley_protocol::ToolPreview::Subagent { .. })));
    }

    #[test]
    fn nested_subagent_steps_fold_into_the_outer_call_and_unknown_parents_stay_flat() {
        let steps = vec![
            tool(1, "Task", r#"{"description":"outer","prompt":"p"}"#, None),
            tool(2, "Task", r#"{"description":"inner","prompt":"q"}"#, Some(1)),
            tool(3, "Read", r#"{"file_path":"a"}"#, Some(2)),
            tool(4, "Read", r#"{"file_path":"b"}"#, Some(-1)),
        ];
        let items = group_chat_steps(&steps);
        assert_eq!(items.len(), 2);
        let ChatFeedItem::Subagent { steps: children, .. } = &items[0] else {
            panic!("outer group");
        };
        assert_eq!(children.iter().map(|c| c.step.seq).collect::<Vec<_>>(), vec![2, 3]);
        assert!(matches!(&items[1], ChatFeedItem::Activity { steps, .. } if steps.len() == 1 && steps[0].step.seq == 4));
    }

    #[test]
    fn an_edit_call_projects_its_own_patch() {
        let entry = chat_tool_entry(&tool(
            1,
            "Edit",
            r#"{"file_path":"/w/src/main.rs","old_string":"let x = 1;","new_string":"let x = 2;"}"#,
            None,
        ));
        let Some(vibevalley_protocol::ToolPreview::Edit { added, removed, .. }) = entry.preview else {
            panic!("an Edit projects a patch");
        };
        assert_eq!((added, removed), (1, 1));
    }

    #[test]
    fn regression_pascal_case_file_read_formats_compact_path_and_line_range_without_redundant_json() {
        let ev = tool_call_step(
            9,
            Some(ToolAction::ReadFile),
            Some("read_file"),
            Some(r#"{"EndLine":120,"Path":"/Users/lucasay/orca/projects/vibevalley/scripts/release/regression.ts","StartLine":1,"kind":"read"}"#),
            Some(true),
            None,
        );
        let entry = chat_tool_entry(&ev);
        assert_eq!(
            entry.target,
            Some(ToolTarget {
                path: "/Users/lucasay/orca/projects/vibevalley/scripts/release/regression.ts".into(),
                line: Some(1),
                can_diff: false,
            })
        );
        assert_eq!(entry.details.headline, "scripts/release/regression.ts:1-120");
        assert!(entry.details.formatted_input.is_empty());
    }

    #[test]
    fn summarize_tool_step_projects_canonical_tool_arg_and_result_summaries() {
        let mut read = tool_call_step(
            1,
            Some(ToolAction::ReadFile),
            Some("File"),
            Some(r#"{"kind":"read","Path":"/Users/me/work/repo/crates/server/src/gateway.rs","StartLine":1,"EndLine":80}"#),
            Some(true),
            None,
        );
        if let vibevalley_protocol::SessionEventKind::ToolCall { ref mut output, .. } = read.kind {
            *output = Some("Showing lines 1-80 of 420\n1: fn main() {}".into());
        }
        assert_eq!(
            summarize_tool_step(&read),
            (Some("read".into()), Some("server/src/gateway.rs:1-80".into()), Some("80 lines (of 420)".into()),)
        );

        let edit = tool_call_step(
            2,
            Some(ToolAction::EditFile),
            Some("Edit"),
            Some(r#"{"file_path":"apps/mac/ui/ChatComposer.tsx","old_string":"a\nb","new_string":"a\nc\nd"}"#),
            Some(true),
            None,
        );
        assert_eq!(
            summarize_tool_step(&edit),
            (Some("edit".into()), Some("apps/mac/ui/ChatComposer.tsx".into()), Some("+2 -1".into()))
        );

        let mut grep = tool_call_step(
            3,
            Some(ToolAction::Search),
            Some("Grep"),
            Some(r#"{"pattern":"pub fn deferred","path":"apps/mac/src"}"#),
            Some(true),
            None,
        );
        if let vibevalley_protocol::SessionEventKind::ToolCall { ref mut output, .. } = grep.kind {
            *output = Some("apps/mac/src/a.rs:12:pub fn deferred()\napps/mac/src/b.rs:44:pub fn deferred()\napps/mac/src/a.rs:90:pub fn deferred()".into());
        }
        assert_eq!(
            summarize_tool_step(&grep),
            (
                Some("grep".into()),
                Some("pub fn deferred in apps/mac/src".into()),
                Some("3 matches · 2 files".into()),
            )
        );

        let mut bash = tool_call_step(
            4,
            Some(ToolAction::RunCommand),
            Some("Bash"),
            Some(r#"{"command":"cargo test -p v-component"}"#),
            Some(true),
            None,
        );
        if let vibevalley_protocol::SessionEventKind::ToolCall { ref mut output, .. } = bash.kind {
            *output = Some("running 35 tests\ntest result: ok. 35 passed; 0 failed".into());
        }
        assert_eq!(
            summarize_tool_step(&bash),
            (
                Some("bash".into()),
                Some("cargo test -p v-component".into()),
                Some("test result: ok. 35 passed; 0 failed".into()),
            )
        );

        let mut mcp = tool_call_step(
            5,
            Some(ToolAction::Mcp),
            Some("mcp_vibevalley_issue_get"),
            Some(r##"{"id":"#447"}"##),
            Some(true),
            None,
        );
        if let vibevalley_protocol::SessionEventKind::ToolCall { ref mut output, .. } = mcp.kind {
            *output = Some(r#"{"id":"iss-447","number":447}"#.into());
        }
        assert_eq!(
            summarize_tool_step(&mcp),
            (Some("vibevalley_issue_get".into()), Some("#447".into()), Some("ok · 29 B".into()))
        );
    }
}
