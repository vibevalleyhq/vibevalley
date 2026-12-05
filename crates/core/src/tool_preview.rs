//! What a tool call does, read from its input and output: the inline patch of one edit, a shell command's coloured
//! output, a subagent's brief, or the input as key/value lines. Chat tool cards and permission cards show these instead
//! of raw JSON.

use std::sync::LazyLock;

use regex::Regex;
use serde_json::{Map, Value};
use similar::TextDiff;
use vibevalley_protocol::{PlanOutcome, TerminalColor, TerminalLine, TerminalSpan, ToolField, ToolPreview};

/// Output lines a command preview keeps (the last ones; the rest are counted in `hidden_lines`).
pub const COMMAND_OUTPUT_LINES: usize = 400;
/// Lines of a written file the preview shows.
const WRITE_PREVIEW_LINES: usize = 200;
const FIELD_VALUE_CHARS: usize = 240;
/// Characters of a fetched page or search result the web preview keeps.
const WEB_EXCERPT_CHARS: usize = 600;

static EXIT_CODE_RE: LazyLock<Regex> = LazyLock::new(|| Regex::new(r"^\s*Exit code:?\s*(-?\d+)\s*$").expect("valid exit code regex"));
static BACKGROUND_ID_RE: LazyLock<Regex> =
    LazyLock::new(|| Regex::new(r"(?i)running in (?:the )?background with ID:\s*([A-Za-z0-9_-]+)").expect("valid background id regex"));

fn input_object(input: Option<&str>) -> Option<Map<String, Value>> {
    let raw = input?.trim();
    if raw.is_empty() {
        return None;
    }
    serde_json::from_str::<Map<String, Value>>(raw).ok()
}

fn text_field(obj: &Map<String, Value>, keys: &[&str]) -> Option<String> {
    keys.iter().find_map(|k| obj.get(*k).and_then(Value::as_str)).map(str::to_string)
}

fn non_empty(s: Option<String>) -> Option<String> {
    s.filter(|v| !v.trim().is_empty())
}

/// The preview of a tool call named `tool` with JSON `input`, its `output` once it ran, and whether it succeeded.
/// `None` for calls the chat shows as their plain headline.
pub fn tool_preview(tool: Option<&str>, input: Option<&str>, output: Option<&str>, ok: Option<bool>) -> Option<ToolPreview> {
    let obj = input_object(input)?;
    let tool = tool.unwrap_or("");
    let kind = obj.get("kind").and_then(Value::as_str);
    match tool {
        "Edit" | "edit_file" | "edit" | "str_replace_based_edit_tool" | "replace_file_content" => multi_edit_preview(&obj).or_else(|| edit_preview(&obj)),
        "MultiEdit" | "multi_replace_file_content" => multi_edit_preview(&obj).or_else(|| edit_preview(&obj)),
        "Write" | "write_file" | "write" | "write_to_file" | "create_file" => write_preview(&obj),
        "NotebookEdit" => notebook_preview(&obj),
        "Bash" | "bash" | "shell" | "exec_command" | "run_terminal_cmd" | "run_command" | "RunCommand" | "execute" => command_preview(&obj, output, ok),
        "BashOutput" | "KillShell" | "KillBash" => shell_preview(&obj, output, ok),
        "Task" | "Agent" => subagent_preview(&obj),
        "ExitPlanMode" => plan_preview(&obj, output, ok),
        "WebFetch" | "web_fetch" | "fetch" | "read_url_content" => web_preview(&obj, output, ok, false),
        "WebSearch" | "web_search" | "webSearch" | "search_web" => web_preview(&obj, output, ok, true),
        name => match kind {
            Some("edit") => multi_edit_preview(&obj).or_else(|| edit_preview(&obj)),
            Some("write" | "append") => write_preview(&obj),
            Some("execute") => command_preview(&obj, output, ok),
            _ => mcp_preview(name, &obj),
        },
    }
}

/// What a permission request for `tool` with `input` asks to do: a command line, the patch, the path, or the input as
/// key/value lines; never raw JSON.
pub fn permission_preview(tool: &str, input: Option<&str>) -> Option<ToolPreview> {
    // Before it runs a fetch has no excerpt; its input (the url and what to ask of the page) says more.
    if let Some(preview) = tool_preview(Some(tool), input, None, None).filter(|p| !matches!(p, ToolPreview::Web { .. })) {
        return Some(preview);
    }
    let obj = input_object(input)?;
    let kind_is_read = obj.get("kind").and_then(Value::as_str) == Some("read");
    if (kind_is_read || matches!(tool, "Read" | "read_file" | "read" | "view_file" | "NotebookRead" | "LS" | "Glob"))
        && let Some(path) = edit_path(&obj)
    {
        let line = ["StartLine", "start_line", "startLine", "line", "offset"]
            .iter()
            .find_map(|k| obj.get(*k).and_then(Value::as_i64).filter(|n| *n > 0));
        return Some(ToolPreview::Read { path, line });
    }
    let fields = input_fields(&obj);
    (!fields.is_empty()).then_some(ToolPreview::Fields { fields })
}

/// Prepared syntax-highlighted tool output payload returned by [`prepare_tool_output_code`].
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct PreparedToolOutputCode {
    pub code: String,
    pub language: Option<String>,
    pub meta: Option<String>,
}

fn language_from_path(raw: Option<&str>) -> Option<&'static str> {
    let raw = raw?;
    if raw.is_empty() {
        return None;
    }
    let cleaned = raw.split(|c: char| c.is_whitespace() || matches!(c, ':' | '?' | '#')).next().unwrap_or(raw);
    let dot = cleaned.rfind('.')?;
    if dot + 1 >= cleaned.len() {
        return None;
    }
    match cleaned[dot + 1..].to_ascii_lowercase().as_str() {
        "md" | "markdown" => Some("markdown"),
        "rs" => Some("rust"),
        "ts" => Some("typescript"),
        "tsx" => Some("tsx"),
        "js" | "mjs" | "cjs" => Some("javascript"),
        "jsx" => Some("jsx"),
        "json" => Some("json"),
        "toml" => Some("toml"),
        "yaml" | "yml" => Some("yaml"),
        "sh" | "bash" | "zsh" => Some("bash"),
        "py" => Some("python"),
        "css" => Some("css"),
        "html" => Some("html"),
        "xml" => Some("xml"),
        "sql" => Some("sql"),
        "swift" => Some("swift"),
        "go" => Some("go"),
        _ => None,
    }
}

/// Parses a compact JSON object (1..=6 flat scalar keys, strings <= 240 chars without newlines)
/// into key/value display rows for tool call cards.
pub fn parse_compact_input_fields(raw: &str) -> Option<Vec<ToolField>> {
    let trimmed = raw.trim();
    if !trimmed.starts_with('{') || !trimmed.ends_with('}') {
        return None;
    }
    let obj = serde_json::from_str::<Map<String, Value>>(trimmed).ok()?;
    if obj.is_empty() || obj.len() > 6 {
        return None;
    }
    let mut fields = Vec::with_capacity(obj.len());
    for (key, val) in obj {
        let value = match val {
            Value::Null => "null".to_owned(),
            Value::String(s) => {
                if s.contains('\n') || s.chars().count() > FIELD_VALUE_CHARS {
                    return None;
                }
                s
            }
            Value::Number(n) => n.to_string(),
            Value::Bool(b) => b.to_string(),
            Value::Array(_) | Value::Object(_) => return None,
        };
        fields.push(ToolField { key, value });
    }
    Some(fields)
}

fn is_showing_lines_header(line: &str) -> bool {
    let Some(rest) = line.strip_prefix("Showing lines ") else {
        return false;
    };
    let Some((range, total)) = rest.split_once(" of ") else {
        return false;
    };
    let Some((start, end)) = range.split_once('-') else {
        return false;
    };
    !start.is_empty()
        && start.bytes().all(|b| b.is_ascii_digit())
        && !end.is_empty()
        && end.bytes().all(|b| b.is_ascii_digit())
        && !total.is_empty()
        && total.bytes().all(|b| b.is_ascii_digit())
}

fn strip_line_number_prefix(line: &str) -> Option<&str> {
    let trimmed = line.trim_start();
    let digits = trimmed.bytes().take_while(u8::is_ascii_digit).count();
    if digits == 0 || trimmed.as_bytes().get(digits) != Some(&b':') {
        return None;
    }
    let after = &trimmed[digits + 1..];
    Some(after.strip_prefix(' ').unwrap_or(after))
}

fn strip_headline_verb(headline: &str) -> &str {
    for prefix in ["file ", "read ", "edit ", "write "] {
        if headline.len() > prefix.len() && headline.as_bytes()[..prefix.len()].eq_ignore_ascii_case(prefix.as_bytes()) {
            return headline[prefix.len()..].trim_start();
        }
    }
    headline
}

/// Prepares tool output text for syntax-highlighted rendering: strips `Showing lines X-Y of Z`
/// headers, strips line-number prefixes when the first 5 lines are numbered, and infers language
/// from `target_path`, `headline`, or valid JSON payload.
pub fn prepare_tool_output_code(raw: &str, headline: &str, target_path: Option<&str>) -> Option<PreparedToolOutputCode> {
    let trimmed = raw.trim_end();
    if trimmed.is_empty() {
        return None;
    }
    let lines: Vec<&str> = trimmed.split('\n').collect();
    let (meta, body_lines) = if let Some(&first) = lines.first()
        && is_showing_lines_header(first.trim())
    {
        (Some(first.trim().to_owned()), &lines[1..])
    } else {
        (None, &lines[..])
    };
    let numbered = !body_lines.is_empty() && body_lines.iter().take(5).all(|line| strip_line_number_prefix(line).is_some());
    let code = if numbered {
        body_lines
            .iter()
            .map(|line| strip_line_number_prefix(line).unwrap_or(line))
            .collect::<Vec<_>>()
            .join("\n")
    } else {
        body_lines.join("\n")
    };

    let headline_path = strip_headline_verb(headline);
    let mut language = language_from_path(target_path)
        .or_else(|| language_from_path(Some(headline_path)))
        .map(str::to_owned);
    if language.is_none() && !numbered {
        let check = code.trim();
        if ((check.starts_with('{') && check.ends_with('}')) || (check.starts_with('[') && check.ends_with(']')))
            && serde_json::from_str::<Value>(check).is_ok()
        {
            language = Some("json".to_owned());
        }
    }
    if language.is_none() && !numbered && meta.is_none() {
        return None;
    }
    Some(PreparedToolOutputCode { code, language, meta })
}

fn input_fields(obj: &Map<String, Value>) -> Vec<ToolField> {
    let mut entries: Vec<(&String, &Value)> = obj.iter().collect();
    entries.sort_by(|a, b| a.0.cmp(b.0));
    entries
        .into_iter()
        .filter_map(|(key, value)| {
            let text = match value {
                Value::Null => return None,
                Value::String(s) => s.clone(),
                other => other.to_string(),
            };
            let value = if text.chars().count() > FIELD_VALUE_CHARS {
                format!("{}…", text.chars().take(FIELD_VALUE_CHARS).collect::<String>())
            } else {
                text
            };
            Some(ToolField { key: key.clone(), value })
        })
        .collect()
}

// ---------------------------------------------------------------------------
// Edits
// ---------------------------------------------------------------------------

/// One hunk's lines, before they are numbered into a patch.
struct Hunk {
    old_start: usize,
    new_start: usize,
    lines: Vec<(char, String)>,
}

fn text_lines(s: &str) -> Vec<String> {
    if s.is_empty() {
        return Vec::new();
    }
    s.strip_suffix('\n').unwrap_or(s).split('\n').map(str::to_string).collect()
}

/// The hunks turning `old` into `new`, numbered from `old_base` / `new_base` (1-based).
fn diff_hunks(old: &str, new: &str, old_base: usize, new_base: usize) -> Vec<Hunk> {
    let old_lines = text_lines(old);
    let new_lines = text_lines(new);
    let old_text = old_lines.iter().map(|l| format!("{l}\n")).collect::<String>();
    let new_text = new_lines.iter().map(|l| format!("{l}\n")).collect::<String>();
    let diff = TextDiff::from_lines(&old_text, &new_text);
    let mut hunks = Vec::new();
    for group in diff.grouped_ops(3) {
        let (Some(first), Some(_)) = (group.first(), group.last()) else { continue };
        let mut lines = Vec::new();
        for op in &group {
            for change in diff.iter_changes(op) {
                let mark = match change.tag() {
                    similar::ChangeTag::Equal => ' ',
                    similar::ChangeTag::Delete => '-',
                    similar::ChangeTag::Insert => '+',
                };
                lines.push((mark, change.value().trim_end_matches('\n').to_string()));
            }
        }
        hunks.push(Hunk {
            old_start: old_base + first.old_range().start,
            new_start: new_base + first.new_range().start,
            lines,
        });
    }
    hunks
}

fn render_patch(path: &str, hunks: &[Hunk], created: bool) -> (String, i64, i64, i64) {
    let mut out = String::new();
    let (mut added, mut removed, mut rows) = (0_i64, 0_i64, 0_i64);
    out.push_str(if created { "--- /dev/null\n" } else { "--- a/" });
    if !created {
        out.push_str(path);
        out.push('\n');
    }
    out.push_str("+++ b/");
    out.push_str(path);
    out.push('\n');
    for hunk in hunks {
        let old_len = hunk.lines.iter().filter(|(m, _)| *m != '+').count();
        let new_len = hunk.lines.iter().filter(|(m, _)| *m != '-').count();
        let old_start = if old_len == 0 { hunk.old_start.saturating_sub(1) } else { hunk.old_start };
        let new_start = if new_len == 0 { hunk.new_start.saturating_sub(1) } else { hunk.new_start };
        out.push_str(&format!("@@ -{old_start},{old_len} +{new_start},{new_len} @@\n"));
        for (mark, text) in &hunk.lines {
            out.push(*mark);
            out.push_str(text);
            out.push('\n');
            match mark {
                '+' => added += 1,
                '-' => removed += 1,
                _ => {}
            }
        }
        rows += old_len.max(new_len) as i64 + 1;
    }
    (out, added, removed, rows)
}

fn edit_preview_of(path: String, pairs: &[(String, String)]) -> Option<ToolPreview> {
    let mut hunks = Vec::new();
    // Each edit is numbered from its own snippet; later edits continue below the earlier ones so hunks stay ordered.
    let (mut old_base, mut new_base) = (1_usize, 1_usize);
    for (old, new) in pairs {
        let edit = diff_hunks(old, new, old_base, new_base);
        old_base += text_lines(old).len() + 1;
        new_base += text_lines(new).len() + 1;
        hunks.extend(edit);
    }
    if hunks.is_empty() {
        return None;
    }
    let (patch, added, removed, rows) = render_patch(&path, &hunks, false);
    Some(ToolPreview::Edit {
        path,
        patch,
        added,
        removed,
        rows,
        created: false,
    })
}

fn edit_pair(obj: &Map<String, Value>) -> Option<(String, String)> {
    let old = text_field(obj, &["old_string", "old_str", "Target", "TargetContent", "old_text", "oldText"])?;
    let new = text_field(obj, &["new_string", "new_str", "Replacement", "ReplacementContent", "new_text", "newText"]).unwrap_or_default();
    Some((old, new))
}

fn edit_path(obj: &Map<String, Value>) -> Option<String> {
    non_empty(text_field(
        obj,
        &[
            "file_path",
            "path",
            "Path",
            "filePath",
            "TargetFile",
            "targetFile",
            "AbsolutePath",
            "absolutePath",
            "notebook_path",
        ],
    ))
}

fn edit_preview(obj: &Map<String, Value>) -> Option<ToolPreview> {
    let path = edit_path(obj)?;
    let pair = edit_pair(obj)?;
    edit_preview_of(path, &[pair])
}

fn multi_edit_preview(obj: &Map<String, Value>) -> Option<ToolPreview> {
    let path = edit_path(obj)?;
    let pairs: Vec<(String, String)> = obj
        .get("edits")
        .or_else(|| obj.get("Edits"))
        .or_else(|| obj.get("ReplacementChunks"))
        .and_then(Value::as_array)?
        .iter()
        .filter_map(|e| e.as_object().and_then(edit_pair))
        .collect();
    edit_preview_of(path, &pairs)
}

fn added_file_preview(path: String, content: &str) -> ToolPreview {
    let lines = text_lines(content);
    let total = lines.len() as i64;
    let shown: Vec<(char, String)> = lines.into_iter().take(WRITE_PREVIEW_LINES).map(|l| ('+', l)).collect();
    let hunk = Hunk {
        old_start: 1,
        new_start: 1,
        lines: shown,
    };
    let (patch, _, removed, rows) = render_patch(&path, std::slice::from_ref(&hunk), true);
    ToolPreview::Edit {
        path,
        patch,
        added: total,
        removed,
        rows,
        created: true,
    }
}

fn write_preview(obj: &Map<String, Value>) -> Option<ToolPreview> {
    let path = edit_path(obj)?;
    let content = text_field(obj, &["content", "Content", "CodeContent"]).unwrap_or_default();
    let append = obj.get("Append").and_then(Value::as_bool) == Some(true) || obj.get("kind").and_then(Value::as_str) == Some("append");
    match added_file_preview(path, &content) {
        ToolPreview::Edit {
            path,
            patch,
            added,
            removed,
            rows,
            ..
        } => Some(ToolPreview::Edit {
            path,
            patch,
            added,
            removed,
            rows,
            created: !append,
        }),
        other => Some(other),
    }
}

fn notebook_preview(obj: &Map<String, Value>) -> Option<ToolPreview> {
    let path = edit_path(obj)?;
    if obj.get("edit_mode").and_then(Value::as_str) == Some("delete") {
        return None;
    }
    let source = text_field(obj, &["new_source"])?;
    match added_file_preview(path, &source) {
        ToolPreview::Edit {
            path,
            patch,
            added,
            removed,
            rows,
            ..
        } => Some(ToolPreview::Edit {
            path,
            patch,
            added,
            removed,
            rows,
            created: false,
        }),
        other => Some(other),
    }
}

// ---------------------------------------------------------------------------
// Commands
// ---------------------------------------------------------------------------

/// The exit code a failed shell result states (`Exit code 2`), and the output without that line.
fn split_exit_code(output: &str) -> (Option<i64>, String) {
    let mut code = None;
    let kept: Vec<&str> = output
        .lines()
        .filter(|line| {
            if code.is_none()
                && let Some(c) = EXIT_CODE_RE.captures(line).and_then(|c| c[1].parse::<i64>().ok())
            {
                code = Some(c);
                return false;
            }
            true
        })
        .collect();
    (code, kept.join("\n"))
}

fn command_preview(obj: &Map<String, Value>, output: Option<&str>, ok: Option<bool>) -> Option<ToolPreview> {
    let command = match obj.get("command").or_else(|| obj.get("CommandLine")).or_else(|| obj.get("cmd")) {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Array(parts)) => parts.iter().filter_map(Value::as_str).collect::<Vec<_>>().join(" "),
        _ => return None,
    };
    let background = obj.get("run_in_background").and_then(Value::as_bool).unwrap_or(false);
    let raw = output.unwrap_or("");
    let shell = if background {
        BACKGROUND_ID_RE.captures(raw).map(|c| c[1].to_string())
    } else {
        None
    };
    Some(finish_command(
        command,
        non_empty(text_field(obj, &["cwd", "workdir", "Cwd", "WorkDir"])),
        non_empty(text_field(obj, &["description", "toolSummary"])),
        background,
        shell,
        raw,
        ok,
    ))
}

fn shell_preview(obj: &Map<String, Value>, output: Option<&str>, ok: Option<bool>) -> Option<ToolPreview> {
    let shell = non_empty(text_field(obj, &["bash_id", "shell_id", "id"]))?;
    Some(finish_command(String::new(), None, None, false, Some(shell), output.unwrap_or(""), ok))
}

fn finish_command(
    command: String,
    cwd: Option<String>,
    description: Option<String>,
    background: bool,
    shell: Option<String>,
    raw: &str,
    ok: Option<bool>,
) -> ToolPreview {
    let (stated, body) = split_exit_code(raw);
    let exit_code = stated.or(match ok {
        Some(true) if !background => Some(0),
        _ => None,
    });
    let (output, hidden_lines) = terminal_lines(&body, COMMAND_OUTPUT_LINES);
    ToolPreview::Command {
        command,
        cwd,
        description,
        background,
        shell,
        exit_code,
        output,
        hidden_lines,
    }
}

// ---------------------------------------------------------------------------
// Subagents
// ---------------------------------------------------------------------------

fn subagent_preview(obj: &Map<String, Value>) -> Option<ToolPreview> {
    let prompt = text_field(obj, &["prompt"]).unwrap_or_default();
    let description = non_empty(text_field(obj, &["description"]));
    if prompt.is_empty() && description.is_none() {
        return None;
    }
    Some(ToolPreview::Subagent {
        description,
        prompt,
        agent: non_empty(text_field(obj, &["subagent_type", "agent"])),
    })
}

// ---------------------------------------------------------------------------
// Plans, the web and MCP tools
// ---------------------------------------------------------------------------

/// A plan is waiting until its call ends; a failed call is the user keeping it in planning, its output their words.
fn plan_preview(obj: &Map<String, Value>, output: Option<&str>, ok: Option<bool>) -> Option<ToolPreview> {
    let plan = non_empty(text_field(obj, &["plan"]))?;
    let (outcome, feedback) = match ok {
        None => (PlanOutcome::Waiting, None),
        Some(true) => (PlanOutcome::Approved, None),
        Some(false) => (
            PlanOutcome::KeptPlanning,
            non_empty(output.map(|o| o.trim().trim_start_matches("Error:").trim().to_string())),
        ),
    };
    Some(ToolPreview::Plan { plan, outcome, feedback })
}

fn excerpt(text: &str, chars: usize) -> Option<String> {
    let text = text.trim();
    if text.is_empty() {
        return None;
    }
    Some(if text.chars().count() > chars {
        format!("{}…", text.chars().take(chars).collect::<String>().trim_end())
    } else {
        text.to_string()
    })
}

fn web_preview(obj: &Map<String, Value>, output: Option<&str>, ok: Option<bool>, search: bool) -> Option<ToolPreview> {
    let (url, query) = if search {
        (None, non_empty(text_field(obj, &["query", "q", "search_term"])))
    } else {
        (non_empty(text_field(obj, &["url", "Url", "uri"])), None)
    };
    if url.is_none() && query.is_none() {
        return None;
    }
    let excerpt = (ok == Some(true)).then(|| output.and_then(|o| excerpt(o, WEB_EXCERPT_CHARS))).flatten();
    Some(ToolPreview::Web { url, query, excerpt })
}

/// `mcp__<server>__<tool>`, as Claude names an MCP server's tool.
fn mcp_preview(name: &str, obj: &Map<String, Value>) -> Option<ToolPreview> {
    let rest = name.strip_prefix("mcp__")?;
    let (server, tool) = rest.split_once("__")?;
    if server.is_empty() || tool.is_empty() {
        return None;
    }
    Some(ToolPreview::Mcp {
        server: server.to_string(),
        tool: tool.to_string(),
        fields: input_fields(obj),
    })
}

// ---------------------------------------------------------------------------
// Terminal text
// ---------------------------------------------------------------------------

#[derive(Clone, Copy, Default, PartialEq, Eq)]
struct Style {
    color: Option<TerminalColor>,
    bold: bool,
    dim: bool,
}

const BASE_COLORS: [TerminalColor; 8] = [
    TerminalColor::Black,
    TerminalColor::Red,
    TerminalColor::Green,
    TerminalColor::Yellow,
    TerminalColor::Blue,
    TerminalColor::Magenta,
    TerminalColor::Cyan,
    TerminalColor::White,
];
const BRIGHT_COLORS: [TerminalColor; 8] = [
    TerminalColor::BrightBlack,
    TerminalColor::BrightRed,
    TerminalColor::BrightGreen,
    TerminalColor::BrightYellow,
    TerminalColor::BrightBlue,
    TerminalColor::BrightMagenta,
    TerminalColor::BrightCyan,
    TerminalColor::BrightWhite,
];

fn palette(n: u16) -> Option<TerminalColor> {
    match n {
        0..=7 => Some(BASE_COLORS[n as usize]),
        8..=15 => Some(BRIGHT_COLORS[n as usize - 8]),
        _ => None,
    }
}

fn apply_sgr(style: &mut Style, params: &str) {
    let codes: Vec<u16> = if params.is_empty() {
        vec![0]
    } else {
        params.split([';', ':']).map(|p| p.parse::<u16>().unwrap_or(0)).collect()
    };
    let mut i = 0;
    while i < codes.len() {
        match codes[i] {
            0 => *style = Style::default(),
            1 => style.bold = true,
            2 => style.dim = true,
            22 => {
                style.bold = false;
                style.dim = false;
            }
            c @ 30..=37 => style.color = Some(BASE_COLORS[(c - 30) as usize]),
            c @ 90..=97 => style.color = Some(BRIGHT_COLORS[(c - 90) as usize]),
            39 => style.color = None,
            38 => match codes.get(i + 1) {
                Some(5) => {
                    style.color = codes.get(i + 2).and_then(|n| palette(*n));
                    i += 2;
                }
                Some(2) => {
                    style.color = None;
                    i += 4;
                }
                _ => {}
            },
            48 => match codes.get(i + 1) {
                Some(5) => i += 2,
                Some(2) => i += 4,
                _ => {}
            },
            _ => {}
        }
        i += 1;
    }
}

struct LineBuilder {
    spans: Vec<TerminalSpan>,
}

impl LineBuilder {
    fn push(&mut self, text: &str, style: Style) {
        if text.is_empty() {
            return;
        }
        if let Some(last) = self.spans.last_mut()
            && last.color == style.color
            && last.bold == style.bold
            && last.dim == style.dim
        {
            last.text.push_str(text);
            return;
        }
        self.spans.push(TerminalSpan {
            text: text.to_string(),
            color: style.color,
            bold: style.bold,
            dim: style.dim,
        });
    }
}

/// `raw` command output as styled lines: SGR colours and weights are read, other escape sequences dropped, a bare `\r`
/// starts its line over (progress bars). Keeps the last `keep` lines and returns how many earlier ones it left out.
pub fn terminal_lines(raw: &str, keep: usize) -> (Vec<TerminalLine>, i64) {
    let mut lines: Vec<TerminalLine> = Vec::new();
    let mut line = LineBuilder { spans: Vec::new() };
    let mut style = Style::default();
    let mut text = String::new();
    let mut chars = raw.chars().peekable();
    while let Some(c) = chars.next() {
        match c {
            '\u{1b}' => {
                line.push(&text, style);
                text.clear();
                match chars.next() {
                    Some('[') => {
                        let mut params = String::new();
                        let mut fin = None;
                        for p in chars.by_ref() {
                            if ('\u{40}'..='\u{7e}').contains(&p) {
                                fin = Some(p);
                                break;
                            }
                            params.push(p);
                        }
                        if fin == Some('m') {
                            apply_sgr(&mut style, &params);
                        }
                    }
                    Some(']') => {
                        while let Some(p) = chars.next() {
                            if p == '\u{7}' {
                                break;
                            }
                            if p == '\u{1b}' && chars.peek() == Some(&'\\') {
                                chars.next();
                                break;
                            }
                        }
                    }
                    _ => {}
                }
            }
            '\n' => {
                line.push(&text, style);
                text.clear();
                lines.push(TerminalLine {
                    spans: std::mem::take(&mut line.spans),
                });
            }
            '\r' => {
                if chars.peek() != Some(&'\n') {
                    text.clear();
                    line.spans.clear();
                }
            }
            '\t' => text.push_str("    "),
            c if c.is_control() => {}
            c => text.push(c),
        }
    }
    line.push(&text, style);
    if !line.spans.is_empty() {
        lines.push(TerminalLine { spans: line.spans });
    }
    while lines.last().is_some_and(|l| l.spans.iter().all(|s| s.text.trim().is_empty())) {
        lines.pop();
    }
    paint_plain_diff(&mut lines);
    let hidden = lines.len().saturating_sub(keep);
    (lines.split_off(hidden), hidden as i64)
}

/// A unified diff printed without colour (an agent's `git diff` is not a tty) is coloured the way git colours it:
/// additions green, removals red, hunk headers blue, file headers bold. Output that already carries any colour is
/// left alone, and so are lines before the first `diff --git` or `@@`, such as a `--stat` summary.
fn paint_plain_diff(lines: &mut [TerminalLine]) {
    if lines.iter().any(|l| l.spans.iter().any(|s| s.color.is_some())) {
        return;
    }
    let text = |l: &TerminalLine| l.spans.iter().map(|s| s.text.as_str()).collect::<String>();
    let Some(start) = lines.iter().position(|l| {
        let t = text(l);
        t.starts_with("diff --git ") || t.starts_with("@@ ")
    }) else {
        return;
    };
    for line in &mut lines[start..] {
        let t = text(line);
        let (color, bold) = if t.starts_with("diff --git ") || t.starts_with("index ") || t.starts_with("--- ") || t.starts_with("+++ ") {
            (None, true)
        } else if t.starts_with("@@") {
            (Some(TerminalColor::Cyan), false)
        } else if t.starts_with('+') {
            (Some(TerminalColor::Green), false)
        } else if t.starts_with('-') {
            (Some(TerminalColor::Red), false)
        } else {
            continue;
        };
        line.spans = vec![TerminalSpan {
            text: t,
            color,
            bold,
            dim: false,
        }];
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn plain(lines: &[TerminalLine]) -> Vec<String> {
        lines.iter().map(|l| l.spans.iter().map(|s| s.text.as_str()).collect()).collect()
    }

    #[test]
    fn an_edit_shows_only_its_own_strings_as_one_patch() {
        let input = r#"{"file_path":"/repo/src/lib.rs","old_string":"fn a() {\n    1\n}","new_string":"fn a() {\n    2\n}","replace_all":false}"#;
        let Some(ToolPreview::Edit {
            path,
            patch,
            added,
            removed,
            rows,
            created,
        }) = tool_preview(Some("Edit"), Some(input), None, None)
        else {
            panic!("an Edit has an edit preview");
        };
        assert_eq!(path, "/repo/src/lib.rs");
        assert_eq!((added, removed, created), (1, 1, false));
        assert_eq!(
            patch,
            "--- a//repo/src/lib.rs\n+++ b//repo/src/lib.rs\n@@ -1,3 +1,3 @@\n fn a() {\n-    1\n+    2\n }\n"
        );
        assert_eq!(rows, 4);
    }

    #[test]
    fn a_multi_edit_is_its_edits_in_order() {
        let input = r#"{"file_path":"src/a.ts","edits":[{"old_string":"const a = 1;","new_string":"const a = 2;"},{"old_string":"b()","new_string":"b();\nc();","replace_all":true}]}"#;
        let Some(ToolPreview::Edit { patch, added, removed, .. }) = tool_preview(Some("MultiEdit"), Some(input), None, None) else {
            panic!("a MultiEdit has an edit preview");
        };
        assert_eq!((added, removed), (3, 2));
        let hunks: Vec<&str> = patch.lines().filter(|l| l.starts_with("@@")).collect();
        assert_eq!(hunks, vec!["@@ -1,1 +1,1 @@", "@@ -3,1 +3,2 @@"]);
    }

    #[test]
    fn a_write_is_a_new_file_of_added_lines() {
        let input = r##"{"file_path":"notes/todo.md","content":"# Todo\n\n- one\n"}"##;
        let Some(ToolPreview::Edit {
            patch,
            added,
            removed,
            created,
            ..
        }) = tool_preview(Some("Write"), Some(input), None, None)
        else {
            panic!("a Write has an edit preview");
        };
        assert_eq!((added, removed, created), (3, 0, true));
        assert_eq!(patch, "--- /dev/null\n+++ b/notes/todo.md\n@@ -0,0 +1,3 @@\n+# Todo\n+\n+- one\n");
    }

    #[test]
    fn a_bash_call_reads_colours_and_its_exit_code() {
        let input = r#"{"command":"cargo test -p demo","description":"Run tests","timeout":120000}"#;
        let output = "\u{1b}[1m\u{1b}[32m   Compiling\u{1b}[0m demo v0.1.0\n\u{1b}[31merror\u{1b}[0m: test failed\nExit code 101";
        let Some(ToolPreview::Command {
            command,
            description,
            exit_code,
            output: lines,
            hidden_lines,
            ..
        }) = tool_preview(Some("Bash"), Some(input), Some(output), Some(false))
        else {
            panic!("a Bash call has a command preview");
        };
        assert_eq!(command, "cargo test -p demo");
        assert_eq!(description.as_deref(), Some("Run tests"));
        assert_eq!(exit_code, Some(101));
        assert_eq!(hidden_lines, 0);
        assert_eq!(plain(&lines), vec!["   Compiling demo v0.1.0", "error: test failed"]);
        assert_eq!(
            lines[0].spans[0],
            TerminalSpan {
                text: "   Compiling".into(),
                color: Some(TerminalColor::Green),
                bold: true,
                dim: false
            }
        );
        assert_eq!(lines[1].spans[0].color, Some(TerminalColor::Red));
        assert_eq!(lines[1].spans[1].color, None);
    }

    #[test]
    fn a_successful_command_exits_zero_and_progress_rewrites_its_line() {
        let input = r#"{"command":"npm install"}"#;
        let Some(ToolPreview::Command { exit_code, output, .. }) = tool_preview(Some("Bash"), Some(input), Some("10%\r50%\r100%\ndone\n\n"), Some(true)) else {
            panic!("command preview");
        };
        assert_eq!(exit_code, Some(0));
        assert_eq!(plain(&output), vec!["100%", "done"]);
    }

    #[test]
    fn a_background_shell_is_named_and_its_reads_point_at_it() {
        let input = r#"{"command":"npm run dev","run_in_background":true}"#;
        let Some(ToolPreview::Command {
            background, shell, exit_code, ..
        }) = tool_preview(Some("Bash"), Some(input), Some("Command running in background with ID: bash_3"), Some(true))
        else {
            panic!("command preview");
        };
        assert!(background);
        assert_eq!(shell.as_deref(), Some("bash_3"));
        assert_eq!(exit_code, None);
        let Some(ToolPreview::Command { shell, command, .. }) =
            tool_preview(Some("BashOutput"), Some(r#"{"bash_id":"bash_3"}"#), Some("ready on :3000"), Some(true))
        else {
            panic!("BashOutput reads a shell");
        };
        assert_eq!((shell.as_deref(), command.as_str()), (Some("bash_3"), ""));
    }

    #[test]
    fn a_plain_git_diff_is_coloured_after_its_stat() {
        let raw =
            " a.rs | 2 +-\n 1 file changed\ndiff --git a/a.rs b/a.rs\nindex 1..2 100644\n--- a/a.rs\n+++ b/a.rs\n@@ -1,2 +1,2 @@ fn x\n keep\n-old\n+new\n";
        let (lines, _) = terminal_lines(raw, COMMAND_OUTPUT_LINES);
        let look: Vec<(Option<TerminalColor>, bool)> = lines.iter().map(|l| (l.spans[0].color, l.spans[0].bold)).collect();
        assert_eq!(
            look,
            vec![
                (None, false),
                (None, false),
                (None, true),
                (None, true),
                (None, true),
                (None, true),
                (Some(TerminalColor::Cyan), false),
                (None, false),
                (Some(TerminalColor::Red), false),
                (Some(TerminalColor::Green), false),
            ]
        );
        let coloured = "\u{1b}[32m+new\u{1b}[0m\ndiff --git a/a b/a\n-old\n";
        let (lines, _) = terminal_lines(coloured, COMMAND_OUTPUT_LINES);
        assert_eq!(lines[2].spans[0].color, None);
    }

    #[test]
    fn long_output_keeps_its_tail() {
        let raw: String = (0..450).map(|n| format!("line {n}\n")).collect();
        let (lines, hidden) = terminal_lines(&raw, COMMAND_OUTPUT_LINES);
        assert_eq!((lines.len(), hidden), (400, 50));
        assert_eq!(plain(&lines[..1]), vec!["line 50"]);
    }

    #[test]
    fn a_plan_stays_readable_with_what_the_user_did_with_it() {
        let input = Some(r##"{"plan":"# Plan\n\n1. Write hello.txt","planFilePath":"/x.md"}"##);
        let waiting = tool_preview(Some("ExitPlanMode"), input, None, None);
        assert!(matches!(
            waiting,
            Some(ToolPreview::Plan {
                outcome: PlanOutcome::Waiting,
                ..
            })
        ));
        let approved = tool_preview(Some("ExitPlanMode"), input, Some("User has approved your plan."), Some(true));
        assert!(matches!(approved, Some(ToolPreview::Plan { outcome: PlanOutcome::Approved, feedback: None, ref plan }) if plan.starts_with("# Plan")));
        let kept = tool_preview(Some("ExitPlanMode"), input, Some("Error: also add bye.txt"), Some(false));
        assert_eq!(
            kept,
            Some(ToolPreview::Plan {
                plan: "# Plan\n\n1. Write hello.txt".into(),
                outcome: PlanOutcome::KeptPlanning,
                feedback: Some("also add bye.txt".into()),
            })
        );
    }

    #[test]
    fn web_calls_show_their_url_or_query_and_mcp_calls_their_server_tool_and_fields() {
        let fetched = tool_preview(
            Some("WebFetch"),
            Some(r#"{"url":"https://example.com","prompt":"title?"}"#),
            Some("Example Domain\n"),
            Some(true),
        );
        assert_eq!(
            fetched,
            Some(ToolPreview::Web {
                url: Some("https://example.com".into()),
                query: None,
                excerpt: Some("Example Domain".into()),
            })
        );
        let searching = tool_preview(Some("WebSearch"), Some(r#"{"query":"rust loom"}"#), None, None);
        assert!(matches!(searching, Some(ToolPreview::Web { query: Some(ref q), excerpt: None, .. }) if q == "rust loom"));
        let mcp = tool_preview(Some("mcp__vibevalley__vv_issue_get"), Some(r#"{"id":"263"}"#), None, None);
        assert_eq!(
            mcp,
            Some(ToolPreview::Mcp {
                server: "vibevalley".into(),
                tool: "vv_issue_get".into(),
                fields: vec![ToolField {
                    key: "id".into(),
                    value: "263".into()
                }],
            })
        );
        assert_eq!(tool_preview(Some("Grep"), Some(r#"{"pattern":"x"}"#), None, None), None);
    }

    #[test]
    fn a_task_call_is_a_subagent_brief() {
        let input = r#"{"description":"Find callers","prompt":"List every caller of foo()","subagent_type":"general-purpose"}"#;
        assert_eq!(
            tool_preview(Some("Task"), Some(input), None, None),
            Some(ToolPreview::Subagent {
                description: Some("Find callers".into()),
                prompt: "List every caller of foo()".into(),
                agent: Some("general-purpose".into()),
            })
        );
    }

    #[test]
    fn a_permission_reads_as_a_command_a_patch_a_path_or_fields() {
        assert!(matches!(
            permission_preview("Bash", Some(r#"{"command":"rm -rf build"}"#)),
            Some(ToolPreview::Command { command, .. }) if command == "rm -rf build"
        ));
        assert!(matches!(
            permission_preview("Read", Some(r#"{"file_path":"/etc/hosts","offset":10}"#)),
            Some(ToolPreview::Read { path, line: Some(10) }) if path == "/etc/hosts"
        ));
        assert_eq!(
            permission_preview("WebFetch", Some(r#"{"url":"https://example.com","prompt":"summarize"}"#)),
            Some(ToolPreview::Fields {
                fields: vec![
                    ToolField {
                        key: "prompt".into(),
                        value: "summarize".into()
                    },
                    ToolField {
                        key: "url".into(),
                        value: "https://example.com".into()
                    },
                ]
            })
        );
        assert_eq!(permission_preview("WebFetch", Some("not json")), None);
    }

    #[test]
    fn compact_input_fields_and_tool_output_code_prep_work() {
        let fields = parse_compact_input_fields(r#"{"path":"src/lib.rs","limit":50,"ok":true}"#).expect("compact");
        assert_eq!(fields.len(), 3);
        assert_eq!(parse_compact_input_fields(r#"{"nested":{"a":1}}"#), None);
        assert_eq!(parse_compact_input_fields(r#"{"multi":"a\nb"}"#), None);

        let prepared = prepare_tool_output_code("Showing lines 1-2 of 10\n1: fn main() {}\n2: // ok", "Read src/main.rs", None).expect("prepared");
        assert_eq!(prepared.meta.as_deref(), Some("Showing lines 1-2 of 10"));
        assert_eq!(prepared.language.as_deref(), Some("rust"));
        assert_eq!(prepared.code, "fn main() {}\n// ok");

        let json_out = prepare_tool_output_code(r#"{"ok": true}"#, "Run check", None).expect("json");
        assert_eq!(json_out.language.as_deref(), Some("json"));
        assert_eq!(prepare_tool_output_code("plain text output", "Run check", None), None);
    }

    #[test]
    fn file_edit_write_and_run_command_schemas_project_patches_and_terminal_blocks() {
        let edit_input = r#"{"Path":"src/a.rs","Target":"let x = 1;","Replacement":"let x = 2;","kind":"edit"}"#;
        assert!(matches!(
            tool_preview(Some("File"), Some(edit_input), None, Some(true)),
            Some(ToolPreview::Edit { ref path, added: 1, removed: 1, created: false, .. }) if path == "src/a.rs"
        ));

        let multi_edit_input = r#"{"Path":"src/b.rs","Edits":[{"Target":"a","Replacement":"b"},{"Target":"c","Replacement":"d"}]}"#;
        assert!(matches!(
            tool_preview(Some("edit_file"), Some(multi_edit_input), None, Some(true)),
            Some(ToolPreview::Edit { ref path, added: 2, removed: 2, created: false, .. }) if path == "src/b.rs"
        ));

        let write_input = r#"{"Path":"src/new.rs","Content":"fn a() {}\nfn b() {}\n","kind":"write"}"#;
        assert!(matches!(
            tool_preview(Some("File"), Some(write_input), None, Some(true)),
            Some(ToolPreview::Edit { ref path, added: 2, removed: 0, created: true, .. }) if path == "src/new.rs"
        ));

        let cmd_input = r#"{"CommandLine":"cargo test -p vibevalley-core","WorkDir":"/repo"}"#;
        assert!(matches!(
            tool_preview(Some("run_command"), Some(cmd_input), Some("ok\n"), Some(true)),
            Some(ToolPreview::Command { ref command, exit_code: Some(0), .. }) if command == "cargo test -p vibevalley-core"
        ));

        let read_input = r#"{"Path":"/Users/me/work/repo/scripts/release/regression.ts","StartLine":1,"EndLine":120,"kind":"read"}"#;
        assert_eq!(
            permission_preview("File", Some(read_input)),
            Some(ToolPreview::Read {
                path: "/Users/me/work/repo/scripts/release/regression.ts".into(),
                line: Some(1),
            })
        );
    }
}
