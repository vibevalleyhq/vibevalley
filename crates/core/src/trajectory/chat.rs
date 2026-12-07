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

pub(super) fn first_string_field(obj: &serde_json::Map<String, serde_json::Value>, keys: &[&str]) -> Option<String> {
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

    let mut headline = target.as_ref().map(|t| display_tool_path(&t.path)).unwrap_or_else(|| {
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
        let in_path = first_string_field(m, &["path", "Path", "SearchPath", "SearchDirectory", "directory", "dir", "Directory"]);
        headline = match in_path {
            Some(p) => format!("{query} in {}", display_tool_path(&p)),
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

fn truncate_single_line(raw: &str, max_chars: usize) -> String {
    let collapsed = collapse_whitespace(raw);
    let trimmed = collapsed.trim();
    if trimmed.chars().count() <= max_chars {
        return trimmed.to_string();
    }
    let prefix: String = trimmed.chars().take(max_chars.saturating_sub(1)).collect();
    format!("{}…", prefix.trim_end())
}

fn is_opaque_brace_noise(s: &str) -> bool {
    let t = s.trim();
    t.is_empty() || t == "{" || t == "}" || t == "{}" || t == "[]" || t == "{...}" || t == "{..." || t == "{…}" || t == "{…"
}

fn first_meaningful_line(raw: &str) -> Option<String> {
    raw.lines()
        .map(|l| collapse_whitespace(l).trim().to_string())
        .find(|l| !l.is_empty() && !is_opaque_brace_noise(l))
}

fn strip_ansi_sgr(raw: &str) -> String {
    if !raw.contains('\u{1b}') {
        return raw.to_string();
    }
    let mut out = String::with_capacity(raw.len());
    let mut chars = raw.chars().peekable();
    while let Some(c) = chars.next() {
        if c == '\u{1b}' && chars.peek() == Some(&'[') {
            chars.next();
            for nc in chars.by_ref() {
                if ('@'..='~').contains(&nc) {
                    break;
                }
            }
            continue;
        }
        out.push(c);
    }
    out
}

fn clean_error_output_line(raw: &str) -> Option<String> {
    let stripped = strip_ansi_sgr(raw);
    let candidates: Vec<String> = stripped
        .lines()
        .map(|l| {
            let trimmed = l.trim();
            let after_prefix = trimmed.strip_prefix("<tool_use_error>").unwrap_or(trimmed);
            let untagged = after_prefix.strip_suffix("</tool_use_error>").unwrap_or(after_prefix);
            collapse_whitespace(untagged).trim().to_string()
        })
        .filter(|l| !l.is_empty() && !is_opaque_brace_noise(l) && !l.starts_with("Exit code") && !l.starts_with("Compiling ") && !l.starts_with("Finished "))
        .collect();
    if let Some(err_line) = candidates.iter().find(|l| {
        let low = l.to_ascii_lowercase();
        low.contains("error")
            || low.contains("failed")
            || low.contains("panic")
            || low.contains("exception")
            || low.contains("denied")
            || low.contains("not found")
    }) {
        return Some(err_line.clone());
    }
    candidates.into_iter().next()
}

fn canonical_tool_name(step: &SessionEvent, obj: Option<&serde_json::Map<String, serde_json::Value>>) -> String {
    let raw = step.tool().unwrap_or("").trim();
    let input_kind = obj.and_then(|m| m.get("kind").and_then(serde_json::Value::as_str)).map(str::to_ascii_lowercase);
    if (raw.is_empty() || raw.eq_ignore_ascii_case("file"))
        && let Some(kind) = input_kind.as_deref()
    {
        match kind {
            "read" | "edit" | "write" | "delete" | "move" | "glob" => return kind.to_string(),
            "append" => return "write".to_string(),
            "search" => return "grep".to_string(),
            "list" => return "ls".to_string(),
            _ => {}
        }
    }
    match raw {
        "Read" | "read_file" | "ReadFile" | "read" | "view_file" | "NotebookRead" => "read".to_string(),
        "Edit"
        | "edit_file"
        | "EditFile"
        | "edit"
        | "MultiEdit"
        | "str_replace_based_edit_tool"
        | "replace_file_content"
        | "multi_replace_file_content"
        | "apply_patch"
        | "ApplyPatch"
        | "patch_file"
        | "NotebookEdit" => "edit".to_string(),
        "Write" | "write_file" | "WriteFile" | "write" | "write_to_file" | "create_file" => "write".to_string(),
        "Bash" | "bash" | "shell" | "shell_command" | "local_shell" | "terminal" | "exec_command" | "run_terminal_cmd" | "run_command" | "RunCommand"
        | "execute" => "bash".to_string(),
        "Grep" | "grep" | "grep_search" | "GrepSearch" | "ripgrep" | "search_files" => "grep".to_string(),
        "Glob" | "glob" | "find_by_name" | "FindByName" | "find_files" => "glob".to_string(),
        "LS" | "ls" | "list_dir" | "ListDir" | "list_directory" => "ls".to_string(),
        "WebSearch" | "web_search" | "webSearch" | "search_web" => "web".to_string(),
        "WebFetch" | "web_fetch" | "fetch" | "read_url_content" => "fetch".to_string(),
        "Task" | "Agent" => "task".to_string(),
        "TodoWrite" | "update_steps" | "update_plan" => "plan".to_string(),
        "BashOutput" | "KillShell" | "KillBash" | "command_status" | "send_command_input" => "shell".to_string(),
        other if other.starts_with("mcp__") || other.starts_with("mcp_") => {
            let trimmed = other.strip_prefix("mcp__").or_else(|| other.strip_prefix("mcp_")).unwrap_or(other);
            let normalized = trimmed.replace("__", ".");
            if normalized.chars().count() <= 24 {
                normalized
            } else if let Some((_, tail)) = normalized.rsplit_once('.') {
                truncate_single_line(tail, 24)
            } else {
                truncate_single_line(&normalized, 24)
            }
        }
        other if !other.is_empty() && !other.eq_ignore_ascii_case("tool") => other.to_string(),
        _ => match step.action() {
            Some(ToolAction::ReadFile) => "read".to_string(),
            Some(ToolAction::EditFile) => "edit".to_string(),
            Some(ToolAction::RunCommand) => "bash".to_string(),
            Some(ToolAction::Search) => "grep".to_string(),
            Some(ToolAction::Web) => "web".to_string(),
            Some(ToolAction::Mcp) => "mcp".to_string(),
            Some(ToolAction::Wait) => "wait".to_string(),
            Some(ToolAction::Other) | None => "tool".to_string(),
        },
    }
}

fn compact_json_arg_hint(obj: &serde_json::Map<String, serde_json::Value>) -> Option<String> {
    const PRIORITY_KEYS: [&str; 18] = [
        "path",
        "Path",
        "file_path",
        "filePath",
        "TargetFile",
        "AbsolutePath",
        "command",
        "CommandLine",
        "cmd",
        "pattern",
        "Pattern",
        "query",
        "Query",
        "target",
        "id",
        "title",
        "url",
        "description",
    ];
    let mut parts: Vec<String> = Vec::new();
    for key in PRIORITY_KEYS {
        if let Some(val) = obj.get(key)
            && let Some(rendered) = compact_scalar(val)
        {
            let compact = if rendered.starts_with('/') { display_tool_path(&rendered) } else { rendered };
            parts.push(compact);
            if parts.len() >= 2 {
                break;
            }
        }
    }
    if parts.is_empty() {
        for (k, val) in obj {
            if k == "toolSummary" || k == "kind" {
                continue;
            }
            if let Some(rendered) = compact_scalar(val) {
                parts.push(format!("{k}={rendered}"));
                if parts.len() >= 2 {
                    break;
                }
            }
        }
    }
    (!parts.is_empty()).then(|| truncate_single_line(&parts.join(" · "), 120))
}

fn compact_scalar(val: &serde_json::Value) -> Option<String> {
    match val {
        serde_json::Value::String(s) => {
            let trimmed = collapse_whitespace(s);
            let t = trimmed.trim();
            if t.is_empty() || is_opaque_brace_noise(t) {
                None
            } else {
                Some(truncate_single_line(t, 64))
            }
        }
        serde_json::Value::Number(n) => Some(n.to_string()),
        serde_json::Value::Bool(b) => Some(b.to_string()),
        _ => None,
    }
}

fn format_byte_size(bytes: usize) -> String {
    if bytes < 1024 {
        format!("{bytes} B")
    } else if bytes < 1024 * 1024 {
        format!("{:.1} KB", bytes as f64 / 1024.0)
    } else {
        format!("{:.1} MB", bytes as f64 / (1024.0 * 1024.0))
    }
}

fn parse_showing_lines_summary(first_line: &str) -> Option<String> {
    let rest = first_line.strip_prefix("Showing lines ")?;
    let (range, total_str) = rest.split_once(" of ")?;
    let (start_str, end_str) = range.split_once('-')?;
    let start: usize = start_str.parse().ok()?;
    let end: usize = end_str.parse().ok()?;
    let total: usize = total_str.parse().ok()?;
    let count = end.saturating_sub(start).saturating_add(1);
    if start == 1 && end >= total {
        Some(format!("{total} lines"))
    } else {
        Some(format!("{count} lines (of {total})"))
    }
}

fn summarize_tool_result(tool_name: &str, step: &SessionEvent) -> Option<String> {
    let ok = step.ok()?;
    let output = step.output().unwrap_or("").trim();

    if !ok {
        if let Some(first) = clean_error_output_line(output) {
            return Some(truncate_single_line(&first, 96));
        }
        return Some("failed".to_string());
    }

    if let Some(preview) = tool_preview(step.tool(), step.input(), step.output(), step.ok()) {
        match preview {
            vibevalley_protocol::ToolPreview::Edit { added, removed, created, .. } => {
                if created && removed == 0 {
                    return Some(if added == 1 {
                        "created · 1 line".to_string()
                    } else {
                        format!("created · {added} lines")
                    });
                }
                if added > 0 || removed > 0 {
                    return Some(format!("+{added} -{removed}"));
                }
                return Some("updated".to_string());
            }
            vibevalley_protocol::ToolPreview::Command {
                exit_code,
                output: cmd_lines,
                hidden_lines,
                ..
            } => {
                let total_lines = cmd_lines.len().saturating_add(hidden_lines.max(0) as usize);
                let flat_lines: Vec<String> = cmd_lines
                    .iter()
                    .map(|l| l.spans.iter().map(|s| s.text.as_str()).collect::<String>())
                    .map(|s| collapse_whitespace(&s).trim().to_string())
                    .filter(|s| !s.is_empty())
                    .collect();
                if let Some(test_line) = flat_lines.iter().rev().find(|l| {
                    l.contains("test result:") || l.starts_with("PASS ") || l.contains(" passed, ") || l.contains(" passed;") || l.contains("0 failed")
                }) {
                    return Some(truncate_single_line(test_line, 88));
                }
                if total_lines == 1
                    && let Some(only) = flat_lines.first()
                {
                    return Some(truncate_single_line(only, 88));
                }
                if let Some(code) = exit_code {
                    return if code == 0 && total_lines > 0 {
                        Some(format!("{total_lines} lines"))
                    } else if total_lines > 0 {
                        Some(format!("exit {code} · {total_lines} lines"))
                    } else {
                        Some(format!("exit {code}"))
                    };
                }
                if total_lines > 0 {
                    return Some(format!("{total_lines} lines"));
                }
                return Some("exit 0".to_string());
            }
            _ => {}
        }
    }

    match tool_name {
        "read" => {
            if output.is_empty() {
                return Some("empty".to_string());
            }
            if let Some(first) = output.lines().next()
                && let Some(summary) = parse_showing_lines_summary(first.trim())
            {
                return Some(summary);
            }
            let count = output.lines().count();
            Some(if count == 1 { "1 line".to_string() } else { format!("{count} lines") })
        }
        "grep" => {
            let clean = strip_ansi_sgr(output);
            let lines: Vec<&str> = clean.lines().map(str::trim).filter(|l| !l.is_empty() && *l != "--").collect();
            if lines.is_empty() {
                return Some("0 matches".to_string());
            }
            if lines.len() == 1 {
                let low = lines[0].to_ascii_lowercase();
                if low.contains("no matches") || low.contains("no files found") || low.contains("0 matches") {
                    return Some("0 matches".to_string());
                }
            }
            let mut files = std::collections::HashSet::new();
            let mut all_bare_paths = true;
            for line in &lines {
                if let Some((path, rest)) = line.split_once(':')
                    && !path.is_empty()
                    && (path.contains('/') || path.contains('.'))
                    && rest.chars().next().is_some_and(|c| c.is_ascii_digit())
                {
                    files.insert(path);
                    all_bare_paths = false;
                } else if line.contains(' ') || !(line.contains('/') || line.contains('.')) {
                    all_bare_paths = false;
                }
            }
            if !files.is_empty() {
                Some(format!(
                    "{} {} · {} {}",
                    lines.len(),
                    if lines.len() == 1 { "match" } else { "matches" },
                    files.len(),
                    if files.len() == 1 { "file" } else { "files" },
                ))
            } else if all_bare_paths {
                Some(if lines.len() == 1 {
                    truncate_single_line(&display_tool_path(lines[0]), 80)
                } else {
                    format!("{} files", lines.len())
                })
            } else {
                Some(format!("{} {}", lines.len(), if lines.len() == 1 { "match" } else { "matches" }))
            }
        }
        "glob" | "ls" => {
            let lines: Vec<&str> = output.lines().map(str::trim).filter(|l| !l.is_empty()).collect();
            if lines.is_empty() {
                Some("0 files".to_string())
            } else if lines.len() == 1 {
                Some(truncate_single_line(&display_tool_path(lines[0]), 80))
            } else {
                Some(format!("{} files", lines.len()))
            }
        }
        "edit" | "write" => first_meaningful_line(output)
            .map(|l| truncate_single_line(&l, 80))
            .or_else(|| Some("updated".to_string())),
        _ => {
            if output.is_empty() {
                return Some("ok".to_string());
            }
            if ((output.starts_with('{') && output.ends_with('}')) || (output.starts_with('[') && output.ends_with(']')))
                && let Ok(val) = serde_json::from_str::<serde_json::Value>(output)
            {
                return match val {
                    serde_json::Value::Array(arr) => Some(format!("{} items", arr.len())),
                    serde_json::Value::Object(map) => {
                        if let Some(err) = first_string_field(&map, &["error", "message"]) {
                            return Some(truncate_single_line(&err, 88));
                        }
                        for key in ["items", "issues", "results", "files", "hits", "sessions"] {
                            if let Some(arr) = map.get(key).and_then(serde_json::Value::as_array) {
                                return Some(format!("{} {key}", arr.len()));
                            }
                        }
                        Some(format!("ok · {}", format_byte_size(output.len())))
                    }
                    _ => Some("ok".to_string()),
                };
            }
            first_meaningful_line(&strip_ansi_sgr(output))
                .map(|l| truncate_single_line(&l, 88))
                .or_else(|| Some("ok".to_string()))
        }
    }
}

/// Projects high-signal `(tool_name, arg_summary, result_summary)` for a `tool/call` step.
/// Non-tool steps return `(None, None, None)`.
pub fn summarize_tool_step(step: &SessionEvent) -> (Option<String>, Option<String>, Option<String>) {
    if step.event_type() != SessionEventType::ToolCall {
        return (None, None, None);
    }
    let raw = step.input().map_or("", str::trim);
    let obj = (!raw.is_empty())
        .then(|| serde_json::from_str::<serde_json::Map<String, serde_json::Value>>(raw).ok())
        .flatten();
    let tool_name = canonical_tool_name(step, obj.as_ref());
    let details = format_tool_details(step);

    let mut arg = details.headline.trim().to_string();
    if let Some(stripped) = arg.strip_prefix("$ ")
        && tool_name == "bash"
    {
        arg = stripped.trim().to_string();
    }
    for prefix in ["File ", "file ", "Read ", "read ", "Edit ", "edit ", "Write ", "write "] {
        if let Some(rest) = arg.strip_prefix(prefix) {
            arg = rest.trim().to_string();
            break;
        }
    }
    if (tool_name == "glob" || tool_name == "ls")
        && let Some(m) = obj.as_ref()
        && let Some(pat) = first_string_field(m, &["pattern", "Pattern", "glob", "DirectoryPath", "SearchDirectory", "path", "Path"])
    {
        let dir = first_string_field(m, &["SearchDirectory", "path", "Path", "directory", "DirectoryPath"]);
        arg = match dir {
            Some(d) if d != pat => format!("{} in {}", pat, display_tool_path(&d)),
            _ => display_tool_path(&pat),
        };
    }
    if is_opaque_brace_noise(&arg) || arg.eq_ignore_ascii_case(&tool_name) || arg.eq_ignore_ascii_case(step.tool().unwrap_or("")) {
        arg = obj.as_ref().and_then(compact_json_arg_hint).unwrap_or_default();
    }
    let arg_summary = (!arg.is_empty() && !is_opaque_brace_noise(&arg)).then(|| truncate_single_line(&arg, 140));
    let result_summary = summarize_tool_result(&tool_name, step);
    (Some(tool_name), arg_summary, result_summary)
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

