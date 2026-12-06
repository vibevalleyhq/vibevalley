//! Chat session stream grouping, tool target/todo/details formatting,
//! board text token parsing, and telemetry aggregation.

use std::collections::HashMap;

use vibevalley_protocol::{
    ActivityCommandPreview, ActivityEditedFile, ActivityStep, ActivitySummary, BoardTextToken, BoardTextTokenKind, ChatFeedItem, ChatSessionProjection,
    ChatTelemetry, ChatToolStepProjection, EventTokens, SessionEvent, SessionEventType, TodoChecklist, TodoStep, TodoStepStatus, ToolAction, ToolDetails,
    ToolTarget,
};

use super::fold::{BOARD_TOKEN_RE, READ_SCHEMA_REDUNDANT_KEYS, TOOL_INPUT_LINE_KEYS, TOOL_INPUT_PATH_KEYS, collapse_whitespace, visible_chat_steps};
use crate::tool_preview::tool_preview;

fn first_string_field(obj: &serde_json::Map<String, serde_json::Value>, keys: &[&str]) -> Option<String> {
    for &key in keys {
        if let Some(val) = obj.get(key).and_then(|v| v.as_str()) {
            let trimmed = val.trim();
            if !trimmed.is_empty() {
                return Some(trimmed.to_string());
            }
        }
    }
    None
}

fn first_positive_int(obj: &serde_json::Map<String, serde_json::Value>, keys: &[&str]) -> Option<i64> {
    for &key in keys {
        if let Some(val) = obj.get(key).and_then(|v| v.as_f64())
            && val.is_finite()
            && val > 0.0
        {
            return Some(val.floor() as i64);
        }
    }
    None
}

/// Extracts target file path, optional line number, and edit-diff capability from a tool step.
pub fn extract_tool_target(action: Option<ToolAction>, tool: Option<&str>, input: Option<&str>, text: &str) -> Option<ToolTarget> {
    let mut found_path: Option<String> = None;
    let mut found_line: Option<i64> = None;
    let mut input_kind: Option<String> = None;

    if let Some(raw) = input
        && let Ok(obj) = serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw)
    {
        found_path = first_string_field(&obj, &TOOL_INPUT_PATH_KEYS);
        found_line = first_positive_int(&obj, &TOOL_INPUT_LINE_KEYS);
        input_kind = first_string_field(&obj, &["kind"]).map(|k| k.to_ascii_lowercase());
    }

    if found_path.is_none()
        && matches!(action, Some(ToolAction::ReadFile | ToolAction::EditFile))
        && let Some(token) = text.split_whitespace().next()
        && (token.contains('/') || token.contains('.'))
    {
        let mut parts = token.splitn(2, ':');
        if let Some(raw_path) = parts.next().filter(|p| !p.is_empty()) {
            found_path = Some(raw_path.to_string());
        }
        if let Some(raw_line) = parts.next()
            && let Ok(n) = raw_line.parse::<f64>()
            && n.is_finite()
            && n > 0.0
        {
            found_line = Some(n.floor() as i64);
        }
    }

    let path = found_path?;
    let tool_lower = tool.unwrap_or("").to_lowercase();
    let kind_is_edit = matches!(input_kind.as_deref(), Some("edit" | "write" | "append" | "delete" | "move"));
    let can_diff = action == Some(ToolAction::EditFile)
        || kind_is_edit
        || tool_lower.contains("edit")
        || tool_lower.contains("write")
        || tool_lower.contains("replace")
        || tool_lower.contains("patch");

    Some(ToolTarget {
        path,
        line: found_line,
        can_diff,
    })
}

fn normalize_todo_status(raw: Option<&str>) -> Option<TodoStepStatus> {
    let s = raw?.trim().to_lowercase();
    match s.as_str() {
        "done" | "completed" | "complete" => Some(TodoStepStatus::Done),
        "in_progress" | "in-progress" | "working" | "running" => Some(TodoStepStatus::InProgress),
        "pending" | "todo" | "not_started" => Some(TodoStepStatus::Pending),
        "skipped" | "cancelled" | "canceled" => Some(TodoStepStatus::Skipped),
        "failed" | "error" => Some(TodoStepStatus::Failed),
        _ => None,
    }
}

/// Parses `update_steps`, `TodoWrite`, or `update_plan` payloads into a structured checklist.
pub fn parse_todo_checklist(seq: i64, event_type: SessionEventType, tool: Option<&str>, input: Option<&str>) -> Option<TodoChecklist> {
    if event_type != SessionEventType::ToolCall {
        return None;
    }
    let raw = input.map_or("", str::trim);
    if raw.is_empty() || !raw.starts_with('{') {
        return None;
    }
    let tool_lower = tool.unwrap_or("").to_lowercase();
    let is_todo_tool = tool_lower.contains("todo") || tool_lower.contains("plan") || tool_lower.contains("steps");
    // Fast pre-check before JSON parsing: non-todo tool calls (Read/Edit/Bash/etc.) never carry
    // checklist payloads, avoiding hundreds of serde_json::from_str calls per streamed event.
    let may_contain_checklist = raw.contains("\"steps\"") || (is_todo_tool && (raw.contains("\"todos\"") || raw.contains("\"plan\"")));
    if !may_contain_checklist {
        return None;
    }
    let obj = serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw).ok()?;

    let candidates = obj
        .get("steps")
        .and_then(|v| v.as_array())
        .or_else(|| is_todo_tool.then(|| obj.get("todos").and_then(|v| v.as_array())).flatten())
        .or_else(|| is_todo_tool.then(|| obj.get("plan").and_then(|v| v.as_array())).flatten())?;

    if candidates.is_empty() {
        return None;
    }

    let mut steps = Vec::new();
    for item in candidates {
        let Some(map) = item.as_object() else {
            continue;
        };
        let Some(title) = first_string_field(map, &["title", "content", "step", "label"]) else {
            continue;
        };
        let status = normalize_todo_status(map.get("status").and_then(|v| v.as_str())).unwrap_or(TodoStepStatus::Pending);
        steps.push(TodoStep { title, status });
    }
    if steps.is_empty() {
        return None;
    }

    let mut done_count = 0_i64;
    let mut in_progress_count = 0_i64;
    let mut failed_count = 0_i64;
    for s in &steps {
        match s.status {
            TodoStepStatus::Done => done_count += 1,
            TodoStepStatus::InProgress => in_progress_count += 1,
            TodoStepStatus::Failed => failed_count += 1,
            TodoStepStatus::Pending | TodoStepStatus::Skipped => {}
        }
    }
    let active_step = steps
        .iter()
        .find(|s| s.status == TodoStepStatus::InProgress)
        .or_else(|| steps.iter().find(|s| s.status == TodoStepStatus::Pending))
        .cloned();
    let total_count = steps.len() as i64;

    Some(TodoChecklist {
        seq,
        steps,
        done_count,
        in_progress_count,
        failed_count,
        total_count,
        active_step,
    })
}

/// Returns the latest todo checklist present in a transcript.
pub fn latest_session_todos(steps: &[SessionEvent]) -> Option<TodoChecklist> {
    steps
        .iter()
        .rev()
        .find_map(|s| parse_todo_checklist(s.seq, s.event_type(), s.tool(), s.input()))
}

fn is_intermediate_step(step: &SessionEvent) -> bool {
    // Each `AssistantThinking` step stays its own collapsible card; only consecutive tool calls
    // and memory recalls fold into a shared `Activity` cluster.
    matches!(step.event_type(), SessionEventType::ToolCall | SessionEventType::MemoryRecalled) && !is_subagent_call(step)
}

/// A call that runs a subagent (`Task`, newer `Agent`): the steps it runs carry its `seq` in `under`.
pub fn is_subagent_call(step: &SessionEvent) -> bool {
    step.event_type() == SessionEventType::ToolCall && matches!(step.tool(), Some("Task" | "Agent"))
}

/// For each of `steps`, the index of the outermost subagent call it runs under (following `under` through nested
/// calls), if any; a subagent call itself has none.
pub(crate) fn subagent_roots(steps: &[SessionEvent]) -> Vec<Option<usize>> {
    let index_of: HashMap<i64, usize> = steps.iter().enumerate().filter(|(_, s)| is_subagent_call(s)).map(|(i, s)| (s.seq, i)).collect();
    let mut roots: Vec<Option<usize>> = Vec::with_capacity(steps.len());
    for step in steps {
        // A parent always comes before its steps, so its own root is already known.
        let root = step
            .under
            .and_then(|parent| index_of.get(&parent).copied())
            .map(|parent| roots.get(parent).copied().flatten().unwrap_or(parent));
        roots.push(root);
    }
    roots
}

fn extract_command_text(step: &SessionEvent) -> Option<String> {
    if step.event_type() != SessionEventType::ToolCall || step.action() != Some(ToolAction::RunCommand) {
        return None;
    }
    let raw = step.input().map_or("", str::trim);
    if !raw.is_empty()
        && let Ok(obj) = serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw)
        && let Some(cmd) = first_string_field(&obj, &["command", "CommandLine", "cmd"])
    {
        return Some(collapse_whitespace(&cmd).trim().to_string());
    }
    let collapsed = collapse_whitespace(step.text());
    let fallback = collapsed.trim().strip_prefix('$').map_or(collapsed.trim(), str::trim_start);
    (!fallback.is_empty()).then(|| fallback.to_string())
}

fn summarize_activity(run: &[ActivityStep], end_time: i64) -> ActivitySummary {
    let mut thinking_count = 0_i64;
    let mut read_count = 0_i64;
    let mut search_count = 0_i64;
    let mut edit_count = 0_i64;
    let mut command_count = 0_i64;
    let mut other_tool_count = 0_i64;
    let mut running_count = 0_i64;
    let mut failed_count = 0_i64;
    let mut edited_order: Vec<String> = Vec::new();
    let mut edited_by_path: HashMap<String, ActivityEditedFile> = HashMap::new();
    let mut latest_running_cmd: Option<ActivityCommandPreview> = None;
    let mut latest_any_cmd: Option<ActivityCommandPreview> = None;

    for ActivityStep { step, .. } in run {
        if step.event_type() == SessionEventType::AssistantThinking {
            thinking_count += 1;
            continue;
        }
        if step.event_type() != SessionEventType::ToolCall {
            continue;
        }
        match step.ok() {
            None => running_count += 1,
            Some(false) => failed_count += 1,
            Some(true) => {}
        }

        match step.action() {
            Some(ToolAction::ReadFile) => read_count += 1,
            Some(ToolAction::Search | ToolAction::Web) => search_count += 1,
            Some(ToolAction::EditFile) => edit_count += 1,
            Some(ToolAction::RunCommand) => {
                command_count += 1;
                if let Some(command) = extract_command_text(step) {
                    let preview = ActivityCommandPreview {
                        seq: step.seq,
                        command,
                        running: step.ok().is_none(),
                        failed: step.ok() == Some(false),
                    };
                    if preview.running {
                        latest_running_cmd = Some(preview.clone());
                    }
                    latest_any_cmd = Some(preview);
                }
            }
            Some(ToolAction::Mcp | ToolAction::Wait | ToolAction::Other) | None => other_tool_count += 1,
        }

        if let Some(target) = extract_tool_target(step.action(), step.tool(), step.input(), step.text())
            && target.can_diff
        {
            if let Some(existing) = edited_by_path.get_mut(&target.path) {
                if target.line.is_some() {
                    existing.line = target.line;
                }
            } else {
                edited_order.push(target.path.clone());
                edited_by_path.insert(
                    target.path.clone(),
                    ActivityEditedFile {
                        path: target.path,
                        line: target.line,
                        can_diff: true,
                    },
                );
            }
        }
    }

    let first = run.first();
    let last = run.last();
    let started_at = first.map_or(end_time, |a| a.step.time);
    let duration_ms = match (first, last) {
        (Some(_), Some(_)) => (end_time - started_at).max(0),
        _ => 0,
    };
    let edited_files = edited_order.into_iter().filter_map(|p| edited_by_path.remove(&p)).collect();

    ActivitySummary {
        total_steps: run.len() as i64,
        thinking_count,
        read_count,
        search_count,
        edit_count,
        command_count,
        other_tool_count,
        total_tools: read_count + search_count + edit_count + command_count + other_tool_count,
        running_count,
        failed_count,
        started_at,
        duration_ms,
        edited_files,
        latest_command: latest_running_cmd.or(latest_any_cmd),
    }
}

/// Groups consecutive intermediate steps into an `Activity` cluster: a run of 2+, or a lone tool call.
pub fn group_chat_steps(steps: &[SessionEvent]) -> Vec<ChatFeedItem> {
    group_chat_steps_from(steps, 0).0
}

/// [`group_chat_steps`] for `steps[start..]`, where `start` begins a feed item, so the items equal the tail of the whole
/// grouping (`trailing` and durations read the steps after, which are all there); also each item's first step index.
/// Steps a subagent ran fold into its call's [`ChatFeedItem::Subagent`]; a caller regrouping from `start` must start at
/// or before the call of every subagent step it changes (`chat_watch`).
pub(crate) fn group_chat_steps_from(steps: &[SessionEvent], start: usize) -> (Vec<ChatFeedItem>, Vec<usize>) {
    let roots = subagent_roots(steps);
    group_chat_steps_from_with_roots(steps, start, &roots)
}

pub(crate) fn group_chat_steps_from_with_roots(steps: &[SessionEvent], start: usize, roots: &[Option<usize>]) -> (Vec<ChatFeedItem>, Vec<usize>) {
    let mut items: Vec<ChatFeedItem> = Vec::new();
    let mut starts: Vec<usize> = Vec::new();
    let mut buffer: Vec<ActivityStep> = Vec::new();
    let mut buffer_start = start;

    let flush = |buf: &mut Vec<ActivityStep>, first_idx: usize, items: &mut Vec<ChatFeedItem>, starts: &mut Vec<usize>| {
        let (Some(first), Some(last)) = (buf.first(), buf.last()) else {
            return;
        };
        let end_idx = first_idx + buf.len() - 1;
        let trailing = end_idx + 1 == steps.len();
        starts.push(first_idx);
        // A lone tool call is still a group, so one command reads like the runs around it; a lone thought stays a step.
        if buf.len() == 1 && first.step.event_type() != SessionEventType::ToolCall {
            items.push(ChatFeedItem::Step {
                key: format!("s:{}", first.step.seq),
                step: first.step.clone(),
                duration_ms: first.duration_ms,
                trailing,
            });
            buf.clear();
        } else {
            let end_time = steps.get(end_idx + 1).map_or(last.step.time, |after| after.time);
            let moved = std::mem::take(buf);
            let first_seq = moved[0].step.seq;
            let summary = summarize_activity(&moved, end_time);
            items.push(ChatFeedItem::Activity {
                key: format!("g:{first_seq}"),
                steps: moved,
                summary,
                trailing,
            });
        }
    };

    for (i, step) in steps.iter().enumerate().skip(start) {
        if roots[i].is_some() {
            continue;
        }
        let duration_ms = steps.get(i + 1).map(|next| (next.time - step.time).max(0));
        if is_subagent_call(step) {
            flush(&mut buffer, buffer_start, &mut items, &mut starts);
            starts.push(i);
            items.push(subagent_item(steps, roots, i));
        } else if is_intermediate_step(step) {
            if buffer.is_empty() {
                buffer_start = i;
            }
            buffer.push(ActivityStep {
                step: step.clone(),
                duration_ms,
            });
        } else {
            flush(&mut buffer, buffer_start, &mut items, &mut starts);
            starts.push(i);
            items.push(ChatFeedItem::Step {
                key: format!("s:{}", step.seq),
                step: step.clone(),
                duration_ms,
                trailing: i + 1 == steps.len(),
            });
        }
    }
    flush(&mut buffer, buffer_start, &mut items, &mut starts);
    (items, starts)
}

/// The subagent call at `at` with every later step whose root it is.
fn subagent_item(steps: &[SessionEvent], roots: &[Option<usize>], at: usize) -> ChatFeedItem {
    let task = &steps[at];
    let members: Vec<usize> = (at + 1..steps.len()).filter(|&j| roots[j] == Some(at)).collect();
    let last = members.last().copied().unwrap_or(at);
    let after = steps.get(last + 1).map(|s| s.time);
    let end_time = after.unwrap_or(steps[last].time);
    let children: Vec<ActivityStep> = members
        .iter()
        .map(|&j| ActivityStep {
            step: steps[j].clone(),
            duration_ms: steps.get(j + 1).map(|next| (next.time - steps[j].time).max(0)),
        })
        .collect();
    let summary = summarize_activity(&children, end_time);
    ChatFeedItem::Subagent {
        key: format!("t:{}", task.seq),
        task: task.clone(),
        duration_ms: after.map(|t| (t - task.time).max(0)),
        steps: children,
        summary,
        trailing: last + 1 == steps.len(),
    }
}

/// Compacts deep absolute filesystem paths (e.g. `/Users/me/work/repo/scripts/release/regression.ts`)
/// to their trailing 3 segments for compact tool headlines while leaving relative paths untouched.
fn display_tool_path(path: &str) -> String {
    if !path.starts_with('/') {
        return path.to_string();
    }
    let parts: Vec<&str> = path.split('/').filter(|s| !s.is_empty()).collect();
    if parts.len() <= 4 {
        return path.to_string();
    }
    parts[parts.len() - 3..].join("/")
}

/// Extracts scannable headline, formatted input, and output line count for a tool step.
pub fn format_tool_details(step: &SessionEvent) -> ToolDetails {
    let raw = step.input().map_or("", str::trim);
    let obj = (!raw.is_empty())
        .then(|| serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw).ok())
        .flatten();
    let target = extract_tool_target(step.action(), step.tool(), step.input(), step.text());
    let output = step.output().unwrap_or("");
    let output_lines = if output.is_empty() { 0 } else { output.split('\n').count() as i64 };

    let mut formatted_input = obj
        .as_ref()
        .and_then(|m| serde_json::to_string_pretty(m).ok())
        .unwrap_or_else(|| raw.to_string());

    let mut headline = target.as_ref().map(|t| t.path.clone()).unwrap_or_else(|| {
        if !step.text().is_empty() {
            step.text().to_string()
        } else {
            step.tool().unwrap_or_default().to_string()
        }
    });

    if is_subagent_call(step)
        && let Some(m) = &obj
        && let Some(description) = first_string_field(m, &["description"])
    {
        headline = description;
    } else if matches!(step.tool(), Some("BashOutput" | "KillShell" | "KillBash"))
        && let Some(m) = &obj
        && let Some(shell) = first_string_field(m, &["bash_id", "shell_id"])
    {
        headline = shell;
    } else if let Some(todo) = parse_todo_checklist(step.seq, step.event_type(), step.tool(), step.input()) {
        headline = match todo.active_step {
            Some(active) => format!("{}/{} · {}", todo.done_count, todo.total_count, active.title),
            None => format!("{}/{}", todo.done_count, todo.total_count),
        };
    } else if step.action() == Some(ToolAction::RunCommand)
        && let Some(m) = &obj
        && let Some(cmd) = first_string_field(m, &["command", "CommandLine", "cmd"])
    {
        headline = format!("$ {cmd}");
        let cwd = first_string_field(m, &["cwd", "Cwd", "workdir", "WorkDir"]);
        formatted_input = match cwd {
            Some(c) => format!("$ {cmd}\ncwd: {c}"),
            None => format!("$ {cmd}"),
        };
    } else if step.action() == Some(ToolAction::Search)
        && let Some(m) = &obj
        && let Some(query) = first_string_field(m, &["query", "Query", "pattern", "Pattern"])
    {
        let in_path = first_string_field(m, &["path", "SearchPath", "directory", "dir", "Directory"]);
        headline = match in_path {
            Some(p) => format!("{query} in {p}"),
            None => query,
        };
    } else if matches!(step.action(), Some(ToolAction::ReadFile | ToolAction::EditFile))
        && let Some(t) = &target
    {
        let start_line = t.line.or_else(|| obj.as_ref().and_then(|m| first_positive_int(m, &TOOL_INPUT_LINE_KEYS)));
        let end_line = obj.as_ref().and_then(|m| {
            first_positive_int(m, &["EndLine", "end_line", "endLine"]).or_else(|| {
                let limit = first_positive_int(m, &["limit"])?;
                let start = start_line.unwrap_or(1);
                Some(start.saturating_add(limit.saturating_sub(1)))
            })
        });
        let shown = display_tool_path(&t.path);
        headline = match (start_line, end_line) {
            (Some(s), Some(e)) if e > s => format!("{shown}:{s}-{e}"),
            (Some(s), _) => format!("{shown}:{s}"),
            (None, Some(e)) => format!("{shown}:1-{e}"),
            _ => shown,
        };
        if step.action() == Some(ToolAction::ReadFile)
            && let Some(m) = &obj
        {
            let extra: serde_json::Map<String, serde_json::Value> = m
                .iter()
                .filter(|(k, _)| !READ_SCHEMA_REDUNDANT_KEYS.contains(&k.as_str()))
                .map(|(k, v)| (k.clone(), v.clone()))
                .collect();
            formatted_input = if extra.is_empty() {
                String::new()
            } else {
                serde_json::to_string_pretty(&extra).unwrap_or_default()
            };
        }
    } else if step.action() == Some(ToolAction::Web)
        && let Some(m) = &obj
        && let Some(web_target) = first_string_field(m, &["url", "Url", "query", "Query"])
    {
        headline = web_target;
    }

    ToolDetails {
        headline,
        formatted_input,
        output_lines,
    }
}

/// Aggregates token usage, context fill, turns, and tool counts across session steps.
pub fn compute_telemetry(steps: &[SessionEvent], latest_tokens: Option<&EventTokens>, default_window: i64) -> ChatTelemetry {
    let mut cached_read = 0_i64;
    let mut total_input = 0_i64;
    let mut output = 0_i64;
    let mut reasoning = 0_i64;
    let mut context_used = 0_i64;
    let mut context_window = default_window;
    let mut turns = 0_i64;
    let mut tool_count = 0_i64;
    let mut has_data = false;

    let mut fold = |tok: &EventTokens| {
        cached_read += tok.cache_read.max(0);
        let step_total_in = tok.input.max(tok.cache_read);
        total_input += step_total_in;
        output += tok.output.max(0);
        reasoning += tok.reasoning.unwrap_or(0).max(0);
        context_used = match tok.context_used {
            Some(used) if used > 0 => used,
            _ => step_total_in,
        };
        if let Some(win) = tok.context_window
            && win > 0
        {
            context_window = win;
        }
    };

    let mut cost_micros = 0_i64;
    let mut last_turn_cost_micros = None;
    for step in steps {
        if step.event_type() == SessionEventType::UserMessage && step.under.is_none() {
            turns += 1;
        }
        if step.event_type() == SessionEventType::ToolCall {
            tool_count += 1;
        }
        if let Some(tok) = step.tokens() {
            has_data = true;
            fold(tok);
            if let Some(cost) = tok.cost_micros.filter(|c| *c >= 0) {
                cost_micros += cost;
                last_turn_cost_micros = Some(cost);
            }
        }
    }

    if !has_data {
        if let Some(tok) = latest_tokens {
            has_data = true;
            fold(tok);
        }
    } else if let Some(tok) = latest_tokens {
        if let Some(used) = tok.context_used
            && used > 0
        {
            context_used = used;
        }
        if let Some(win) = tok.context_window
            && win > 0
        {
            context_window = win;
        }
    }

    let uncached_input = (total_input - cached_read).max(0);
    let effective_window = context_window.max(1);
    let context_pct = (((context_used as f64 / effective_window as f64) * 100.0).round() as i64).min(100);
    let cache_hit_pct = if total_input > 0 {
        (((cached_read as f64 / total_input as f64) * 100.0).round() as i64).min(100)
    } else {
        0
    };

    ChatTelemetry {
        cached_read,
        uncached_input,
        total_input,
        output,
        reasoning,
        context_used,
        context_window: effective_window,
        context_pct,
        cache_hit_pct,
        turns,
        tool_count,
        has_data,
        cost_micros,
        last_turn_cost_micros,
    }
}

/// Splits swarm message text into plain text, `@mention`, `#seq`, and `[done]`/`[stall]` tokens.
pub fn parse_board_tokens(text: &str) -> Vec<BoardTextToken> {
    let mut tokens = Vec::new();
    let mut cursor = 0usize;
    for m in BOARD_TOKEN_RE.find_iter(text) {
        if m.start() > cursor {
            tokens.push(BoardTextToken {
                kind: BoardTextTokenKind::Text,
                value: text[cursor..m.start()].to_string(),
            });
        }
        let hit = m.as_str();
        let kind = if hit.starts_with('@') {
            BoardTextTokenKind::Mention
        } else if hit.starts_with('#') {
            BoardTextTokenKind::Seq
        } else {
            BoardTextTokenKind::Tag
        };
        tokens.push(BoardTextToken { kind, value: hit.to_string() });
        cursor = m.end();
    }
    if cursor < text.len() {
        tokens.push(BoardTextToken {
            kind: BoardTextTokenKind::Text,
            value: text[cursor..].to_string(),
        });
    }
    if tokens.is_empty() {
        tokens.push(BoardTextToken {
            kind: BoardTextTokenKind::Text,
            value: text.to_string(),
        });
    }
    tokens
}

/// What the chat shows beside one tool call: its target, headline details and todo checklist.
pub(crate) fn chat_tool_entry(s: &SessionEvent) -> ChatToolStepProjection {
    ChatToolStepProjection {
        seq: s.seq,
        target: extract_tool_target(s.action(), s.tool(), s.input(), s.text()),
        details: format_tool_details(s),
        todo: parse_todo_checklist(s.seq, s.event_type(), s.tool(), s.input()),
        preview: tool_preview(s.tool(), s.input(), s.output(), s.ok()),
    }
}

/// Computes the complete workspace chat projection from event history and optional snapshot tokens.
pub fn project_chat_session(events: &[SessionEvent], latest_tokens: Option<&EventTokens>, default_window: i64) -> ChatSessionProjection {
    let visible_steps = visible_chat_steps(events);
    let feed_items = group_chat_steps(&visible_steps);
    let latest_todos = latest_session_todos(&visible_steps);
    let telemetry = compute_telemetry(events, latest_tokens, default_window);
    let tool_entries = visible_steps
        .iter()
        .filter(|s| s.event_type() == SessionEventType::ToolCall)
        .map(chat_tool_entry)
        .collect();
    ChatSessionProjection {
        visible_steps,
        feed_items,
        latest_todos,
        telemetry,
        tool_entries,
    }
}
