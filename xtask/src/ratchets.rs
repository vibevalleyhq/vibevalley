//! Async-concurrency & Tokio-slimming Rust ratchets.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;

use crate::rust_scan::{
    LineIndex, SourceFile, collect_cfg_test_submodules, is_excluded_by_cfg_test, is_ident_char, is_ident_start, strip_rust_comments_and_literals,
    strip_rust_non_code, walk_matching_files,
};

const CONCURRENCY_DOC: &str = "docs/style/rust-async-concurrency.md";
const SPINE_DOC: &str = "docs/architecture-topology.md";
const NAMING_DOC: &str = "docs/style/naming.md";

/// Zero-ceiling ratchet for non-test `rt::block_on(` calls under `crates/server/src/`
/// (excluding the standalone `crates/server/src/main.rs` binary root entrypoint).
pub const SERVER_BLOCK_ON_CEILING: usize = 0;

/// Zero-ceiling ratchet for non-test bespoke per-key lock maps (`HashMap<_, Arc/Weak<*Mutex<_>>>`)
/// across `crates/{server,runtime,oar,agent,machine}/src/`.
pub const SERVER_BESPOKE_KEY_LOCK_CEILING: usize = 0;

/// Zero-ceiling ratchet for non-test unbounded resident cache fields (`*cache*` / `closed_next` /
/// `capabilities` / `held` / `cannot` typed as `Mutex/RwLock<HashMap<...>>`) under
/// `crates/server/src/`.
pub const SERVER_UNBOUNDED_CACHE_CEILING: usize = 0;

/// Zero-ceiling ratchet for non-test direct `tokio::time::interval*` or `mpsc::unbounded_channel`
/// calls under `crates/server/src/`.
pub const SERVER_RAW_INTERVAL_OR_UNBOUNDED_SINK_CEILING: usize = 0;

/// Shrink-only ceiling for non-test lines containing CJK string literals across
/// `crates/{server,core,agent}/src/` (issue #300: prompts belong in `crates/server/assets`,
/// user-facing copy belongs in `crates/i18n/locales`).
pub const CJK_LITERAL_CEILING: usize = 499;
pub const MIRROR_ENUM_BRANCH_CEILING: usize = 111;
pub const REDUNDANT_ASYNC_SUFFIX_CEILING: usize = 1269;

#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord)]
#[allow(clippy::enum_variant_names)]
pub enum RustRatchetRule {
    NoPollster,
    NoThreadSleepInZeroedZones,
    NoMacRtHandle,
    NoRichSyncTryCurrent,
    NoRawTcpHttpMock,
    NoBlockOnInAsyncServer,
    NoAppHub,
    NoEventBus,
    NoAttachSlot,
    SingularServerStoreNames,
    NoBespokeKeyLock,
    NoUnboundedResidentCache,
    NoRawIntervalOrUnboundedSink,
    NoTokioIoInGpuiTask,
    NoPlaintextSecretField,
    CjkLiteralCeiling,
    MirrorEnumBranchCeiling,
    QueueLeaseAndReconcile,
    NoRawSystemTimeNow,
    NoUnboundedCommandOutput,
    NoScatteredVibeValleyEnv,
    RedundantAsyncSuffixCeiling,
}

impl RustRatchetRule {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::NoPollster => "no-pollster",
            Self::NoThreadSleepInZeroedZones => "no-thread-sleep-in-zeroed-zones",
            Self::NoMacRtHandle => "no-mac-rt-handle",
            Self::NoRichSyncTryCurrent => "no-rich-sync-try-current",
            Self::NoRawTcpHttpMock => "no-raw-tcp-http-mock",
            Self::NoBlockOnInAsyncServer => "no-block-on-in-async-server",
            Self::NoAppHub => "no-app-hub",
            Self::NoEventBus => "no-event-bus",
            Self::NoAttachSlot => "no-attach-slot",
            Self::SingularServerStoreNames => "singular-server-store-names",
            Self::NoBespokeKeyLock => "no-bespoke-key-lock",
            Self::NoUnboundedResidentCache => "no-unbounded-resident-cache",
            Self::NoRawIntervalOrUnboundedSink => "no-raw-interval-or-unbounded-sink",
            Self::NoTokioIoInGpuiTask => "no-tokio-io-in-gpui-task",
            Self::NoPlaintextSecretField => "no-plaintext-secret-field",
            Self::CjkLiteralCeiling => "cjk-literal-ceiling",
            Self::MirrorEnumBranchCeiling => "mirror-enum-branch-ceiling",
            Self::QueueLeaseAndReconcile => "queue-lease-and-reconcile",
            Self::NoRawSystemTimeNow => "no-raw-system-time-now",
            Self::NoUnboundedCommandOutput => "no-unbounded-command-output",
            Self::NoScatteredVibeValleyEnv => "no-scattered-vibevalley-env",
            Self::RedundantAsyncSuffixCeiling => "redundant-async-suffix-ceiling",
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct RatchetViolation {
    pub rule: RustRatchetRule,
    pub file: String,
    pub line: usize,
    pub message: String,
    pub fix: String,
    pub see: &'static str,
    pub details: Vec<String>,
}

pub struct AuditRatchetsResult {
    pub files_scanned: usize,
    pub server_block_on_count: usize,
    pub server_block_on_ceiling: usize,
    pub violations: Vec<RatchetViolation>,
}

/// Strips TOML `#` comments outside string literals while keeping string values and line numbers intact.
pub fn strip_toml_comments(source: &str) -> String {
    let bytes = source.as_bytes();
    let len = bytes.len();
    let mut out = Vec::with_capacity(len);
    let mut i = 0usize;

    while i < len {
        let ch = bytes[i];
        if ch == b'"' && bytes.get(i + 1) == Some(&b'"') && bytes.get(i + 2) == Some(&b'"') {
            out.extend_from_slice(b"\"\"\"");
            i += 3;
            while i < len {
                if bytes[i] == b'\\' && i + 1 < len {
                    out.extend_from_slice(&bytes[i..i + 2]);
                    i += 2;
                    continue;
                }
                if bytes[i] == b'"' && bytes.get(i + 1) == Some(&b'"') && bytes.get(i + 2) == Some(&b'"') {
                    out.extend_from_slice(b"\"\"\"");
                    i += 3;
                    break;
                }
                out.push(bytes[i]);
                i += 1;
            }
            continue;
        }

        if ch == b'"' {
            out.push(b'"');
            i += 1;
            while i < len {
                if bytes[i] == b'\\' && i + 1 < len {
                    out.extend_from_slice(&bytes[i..i + 2]);
                    i += 2;
                    continue;
                }
                let b = bytes[i];
                out.push(b);
                i += 1;
                if b == b'"' || b == b'\n' {
                    break;
                }
            }
            continue;
        }

        if ch == b'\'' && bytes.get(i + 1) == Some(&b'\'') && bytes.get(i + 2) == Some(&b'\'') {
            out.extend_from_slice(b"'''");
            i += 3;
            while i < len {
                if bytes[i] == b'\'' && bytes.get(i + 1) == Some(&b'\'') && bytes.get(i + 2) == Some(&b'\'') {
                    out.extend_from_slice(b"'''");
                    i += 3;
                    break;
                }
                out.push(bytes[i]);
                i += 1;
            }
            continue;
        }

        if ch == b'\'' {
            out.push(b'\'');
            i += 1;
            while i < len {
                let b = bytes[i];
                out.push(b);
                i += 1;
                if b == b'\'' || b == b'\n' {
                    break;
                }
            }
            continue;
        }

        if ch == b'#' {
            while i < len && bytes[i] != b'\n' {
                out.push(b' ');
                i += 1;
            }
            continue;
        }

        out.push(ch);
        i += 1;
    }

    String::from_utf8(out).expect("TOML stripper preserves valid UTF-8")
}

fn has_word_boundary_before(bytes: &[u8], idx: usize) -> bool {
    idx == 0 || !is_ident_char(bytes[idx - 1])
}

fn has_word_boundary_after(bytes: &[u8], end: usize) -> bool {
    end >= bytes.len() || !is_ident_char(bytes[end])
}

fn find_word_matches(haystack: &str, needle: &str) -> Vec<usize> {
    let bytes = haystack.as_bytes();
    let mut matches = Vec::new();
    let mut cursor = 0usize;
    while let Some(rel) = haystack[cursor..].find(needle) {
        let start = cursor + rel;
        let end = start + needle.len();
        if has_word_boundary_before(bytes, start) && has_word_boundary_after(bytes, end) {
            matches.push(start);
        }
        cursor = end;
    }
    matches
}

fn find_prefixed_call_matches(haystack: &str, optional_prefix: &str, core: &str, require_paren: bool) -> Vec<usize> {
    let bytes = haystack.as_bytes();
    let mut matches = Vec::new();
    let mut cursor = 0usize;
    while let Some(rel) = haystack[cursor..].find(core) {
        let core_start = cursor + rel;
        let core_end = core_start + core.len();
        let after_ok = if require_paren {
            let mut p = core_end;
            while p < bytes.len() && bytes[p].is_ascii_whitespace() {
                p += 1;
            }
            bytes.get(p) == Some(&b'(')
        } else {
            has_word_boundary_after(bytes, core_end)
        };
        if after_ok {
            let mut match_start = core_start;
            if haystack[..core_start].ends_with(optional_prefix) {
                let pref_start = core_start - optional_prefix.len();
                if has_word_boundary_before(bytes, pref_start) {
                    match_start = pref_start;
                }
            }
            if match_start < core_start || has_word_boundary_before(bytes, core_start) {
                matches.push(match_start);
            }
        }
        cursor = core_end;
    }
    matches
}

fn is_crate_or_mac_cargo_toml(path: &str) -> bool {
    (path.starts_with("crates/") || path.starts_with("apps/mac/")) && path.ends_with("/Cargo.toml")
}

fn is_crate_or_mac_rust(path: &str) -> bool {
    (path.starts_with("crates/") || path.starts_with("apps/mac/")) && path.ends_with(".rs")
}

fn is_thread_sleep_zeroed_zone(path: &str) -> bool {
    (path.starts_with("crates/server/tests/")
        || path.starts_with("apps/mac/src/")
        || path.starts_with("crates/kit/")
        || path.starts_with("crates/cli/src/")
        || path.starts_with("crates/core/")
        || path.starts_with("crates/note/")
        || path.starts_with("crates/farm/")
        || path.starts_with("crates/media/")
        || path.starts_with("crates/store-sql/")
        || path.starts_with("crates/git/")
        || path.starts_with("crates/protocol/")
        || path.starts_with("crates/i18n/")
        || path.starts_with("crates/rich/")
        || path.starts_with("crates/engines/")
        || path.starts_with("apps/mac/crates/diorama/")
        || path.starts_with("apps/mac/crates/workspace/")
        || path.starts_with("apps/mac/crates/terminal/src/"))
        && path.ends_with(".rs")
}

enum AllowanceStatus {
    Valid,
    MissingReason,
    None,
}

fn inspect_thread_sleep_allowance(text: &str) -> AllowanceStatus {
    let mut cursor = 0usize;
    while let Some(rel) = text[cursor..].find("//") {
        let after_slashes = text[cursor + rel + 2..].trim_start();
        if let Some(after_tag) = after_slashes.strip_prefix("ratchet-allow:") {
            let after_ws = after_tag.trim_start();
            if let Some(after_rule) = after_ws.strip_prefix("no-thread-sleep")
                && after_rule.as_bytes().first().is_none_or(|&b| !is_ident_char(b))
            {
                let reason = after_rule
                    .trim_start_matches(|c: char| c.is_whitespace() || c == ':' || c == '-' || c == '\u{2014}')
                    .trim();
                let valid = reason.chars().count() >= 3 && reason.chars().any(|c| c.is_ascii_alphanumeric() || ('\u{4e00}'..='\u{9fff}').contains(&c));
                return if valid { AllowanceStatus::Valid } else { AllowanceStatus::MissingReason };
            }
        }
        cursor += rel + 2;
    }
    AllowanceStatus::None
}

fn has_documented_thread_sleep_allowance(raw_lines: &[String], line: usize) -> bool {
    match inspect_thread_sleep_allowance(raw_lines.get(line.saturating_sub(1)).map_or("", String::as_str)) {
        AllowanceStatus::Valid => return true,
        AllowanceStatus::MissingReason => return false,
        AllowanceStatus::None => {}
    }

    if line < 2 {
        return false;
    }
    for idx in (0..=line - 2).rev() {
        let trimmed = raw_lines[idx].trim();
        if trimmed.is_empty() {
            continue;
        }
        if !trimmed.starts_with("//") {
            break;
        }
        match inspect_thread_sleep_allowance(trimmed) {
            AllowanceStatus::Valid => return true,
            AllowanceStatus::MissingReason => return false,
            AllowanceStatus::None => {}
        }
    }
    false
}

fn check_pollster(file: &SourceFile, stripped_code: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for offset in find_word_matches(stripped_code, "pollster") {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoPollster,
            file: file.path.clone(),
            line,
            message: format!("`pollster` is forbidden in crates/ and apps/mac/ ({})", index.snippet_at(line)),
            fix: "Remove `pollster` from Cargo.toml and Rust code; use `vibevalley_kit::rt::block_on` at sync boundaries or convert callers to async (`ServerDoor`).".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        });
    }
    violations
}

fn check_thread_sleep(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for offset in find_prefixed_call_matches(stripped_rust, "std::", "thread::sleep", false) {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        if has_documented_thread_sleep_allowance(index.lines(), line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoThreadSleepInZeroedZones,
            file: file.path.clone(),
            line,
            message: format!("`std::thread::sleep` is forbidden in zeroed zones ({})", index.snippet_at(line)),
            fix: "Use virtual-clock `tokio::time::advance` / `tokio::time::sleep` (`#[tokio::test(start_paused = true)]`) or event-driven sync (`Notify`, channels); if an OS thread genuinely requires a sleep, add `// ratchet-allow: no-thread-sleep -- <reason>`.".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        });
    }
    violations
}

fn check_mac_rt_handle(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for offset in find_prefixed_call_matches(stripped_rust, "vibevalley_kit::", "rt::handle", false) {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoMacRtHandle,
            file: file.path.clone(),
            line,
            message: format!("`rt::handle` is forbidden in `apps/mac/src/` ({})", index.snippet_at(line)),
            fix: "Use async `Server::call_with_async` or GPUI `cx.spawn` instead of reaching for `vibevalley_kit::rt::handle`.".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        });
    }
    violations
}

/// Tokio APIs that panic (`missing_rt`, "no reactor running") when a GPUI executor polls them.
const TOKIO_BOUND_NEEDLES: &[&str] = &[
    "tokio::time::",
    "tokio::process::",
    "tokio::fs::",
    "tokio::net::",
    "tokio::spawn",
    "tokio::task::spawn_blocking",
    "reqwest::",
    "Handle::current",
];

fn skip_ws(bytes: &[u8], mut p: usize) -> usize {
    while p < bytes.len() && bytes[p].is_ascii_whitespace() {
        p += 1;
    }
    p
}

/// The byte offset of the `)` closing the `(` at `open`, on code with comments and literals stripped.
fn matching_paren(bytes: &[u8], open: usize) -> Option<usize> {
    let mut depth = 0usize;
    for (i, &b) in bytes.iter().enumerate().skip(open) {
        match b {
            b'(' => depth += 1,
            b')' => {
                depth -= 1;
                if depth == 0 {
                    return Some(i);
                }
            }
            _ => {}
        }
    }
    None
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum SpawnKind {
    /// A GPUI executor polls the future: `cx.spawn(async move |..|)`, `window.spawn(cx, ..)`,
    /// `cx.background_spawn(..)`, `cx.background_executor().spawn(..)`.
    Gpui,
    /// The future moves to Tokio: `on_runtime(..)`, a Tokio handle's `spawn` / `spawn_blocking`.
    Tokio,
}

/// Every spawn-like call in `code` with the span of its arguments, classified by which executor polls the future.
fn spawn_calls(code: &str) -> Vec<(SpawnKind, usize, usize)> {
    let bytes = code.as_bytes();
    let mut calls = Vec::new();
    for (callee, default_kind) in [
        ("background_spawn", Some(SpawnKind::Gpui)),
        ("on_runtime", Some(SpawnKind::Tokio)),
        ("spawn_blocking", Some(SpawnKind::Tokio)),
        ("spawn", None),
    ] {
        let mut cursor = 0usize;
        while let Some(rel) = code[cursor..].find(callee) {
            let start = cursor + rel;
            let end = start + callee.len();
            cursor = end;
            if !has_word_boundary_before(bytes, start) || !has_word_boundary_after(bytes, end) {
                continue;
            }
            let open = skip_ws(bytes, end);
            if bytes.get(open) != Some(&b'(') {
                continue;
            }
            let Some(close) = matching_paren(bytes, open) else { continue };
            let kind = match default_kind {
                Some(kind) => kind,
                None => {
                    let receiver = code[..start].trim_end();
                    let Some(receiver) = receiver.strip_suffix('.') else { continue };
                    let arg = &code[skip_ws(bytes, open + 1)..close];
                    let gpui_closure = arg.starts_with("async move |") || arg.starts_with("async |") || arg.starts_with("cx,");
                    if receiver.trim_end().ends_with("background_executor()") || gpui_closure {
                        SpawnKind::Gpui
                    } else {
                        SpawnKind::Tokio
                    }
                }
            };
            calls.push((kind, open + 1, close));
        }
    }
    calls
}

/// Flags Tokio-bound calls written directly inside a future a GPUI executor polls (`apps/mac/src/`, non-test).
fn check_mac_gpui_task_tokio_io(file: &SourceFile, code: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let bytes = code.as_bytes();
    let calls = spawn_calls(code);
    let tokio_spans: Vec<(usize, usize)> = calls.iter().filter(|(k, ..)| *k == SpawnKind::Tokio).map(|&(_, a, b)| (a, b)).collect();
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for &(_, from, to) in calls.iter().filter(|(k, ..)| *k == SpawnKind::Gpui) {
        for needle in TOKIO_BOUND_NEEDLES {
            let mut cursor = from;
            while let Some(rel) = code[cursor..to].find(needle) {
                let at = cursor + rel;
                cursor = at + needle.len();
                if !has_word_boundary_before(bytes, at) {
                    continue;
                }
                // Inside `on_runtime(..)` or a Tokio spawn nested in this task, the call runs on Tokio.
                if tokio_spans.iter().any(|&(a, b)| a > from && a <= at && at < b) {
                    continue;
                }
                let line = index.line_at(at);
                if !seen_line.insert(line) {
                    continue;
                }
                violations.push(RatchetViolation {
                    rule: RustRatchetRule::NoTokioIoInGpuiTask,
                    file: file.path.clone(),
                    line,
                    message: format!("`{needle}` inside a future a GPUI executor polls panics without a Tokio context ({})", index.snippet_at(line)),
                    fix: "Wrap the Tokio-bound part in `vibevalley_kit::rt::on_runtime(..)` (or spawn it on `vibevalley_kit::rt::current_or_global_handle()` and await the JoinHandle); GPUI timers are `cx.background_executor().timer(..)`.".to_owned(),
                    see: CONCURRENCY_DOC,
                    details: Vec::new(),
                });
            }
        }
    }
    violations.sort_by_key(|v| v.line);
    violations
}

fn check_rich_sync_try_current(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for offset in find_word_matches(stripped_rust, "Handle::try_current") {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoRichSyncTryCurrent,
            file: file.path.clone(),
            line,
            message: format!("`Handle::try_current()` is forbidden outside `crates/rich/src/highlight.rs` ({})", index.snippet_at(line)),
            fix: "Move background CPU rendering behind `crate::highlight::run_offloaded` instead of probing `Handle::try_current()` and falling back synchronously on the UI thread.".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        });
    }
    violations
}

fn imports_tcp_listener(stripped_rust: &str, ns_prefix: &str) -> bool {
    let bytes = stripped_rust.as_bytes();
    let mut cursor = 0usize;
    while let Some(rel) = stripped_rust[cursor..].find("use") {
        let start = cursor + rel;
        let end = start + 3;
        if has_word_boundary_before(bytes, start) && bytes.get(end).is_some_and(u8::is_ascii_whitespace) {
            let rest = stripped_rust[end..].trim_start();
            if let Some(after_ns) = rest.strip_prefix(ns_prefix) {
                if let Some(after_brace) = after_ns.strip_prefix('{') {
                    if let Some(close) = after_brace.find('}')
                        && !find_word_matches(&after_brace[..close], "TcpListener").is_empty()
                    {
                        return true;
                    }
                } else if after_ns.starts_with("TcpListener") && has_word_boundary_after(after_ns.as_bytes(), "TcpListener".len()) {
                    return true;
                }
            }
        }
        cursor = end;
    }
    false
}

fn extract_path_prefix_before(code: &str, target_start: usize) -> &str {
    let bytes = code.as_bytes();
    let mut pos = target_start;
    while pos >= 2 && &bytes[pos - 2..pos] == b"::" {
        let mut seg_start = pos - 2;
        while seg_start > 0 && is_ident_char(bytes[seg_start - 1]) {
            seg_start -= 1;
        }
        if seg_start == pos - 2 || !crate::rust_scan::is_ident_start(bytes[seg_start]) {
            break;
        }
        pos = seg_start;
    }
    &code[pos..target_start]
}

fn check_raw_tcp_http_mock(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let imports_tokio = imports_tcp_listener(stripped_rust, "tokio::net::");
    let imports_std = imports_tcp_listener(stripped_rust, "std::net::");

    let index = LineIndex::new(&file.text);
    let mut raw_sites = Vec::new();
    let mut seen_line = BTreeSet::new();

    let needle = "TcpListener::bind";
    let bytes = stripped_rust.as_bytes();
    let mut cursor = 0usize;
    while let Some(rel) = stripped_rust[cursor..].find(needle) {
        let start = cursor + rel;
        let end = start + needle.len();
        cursor = end;
        let mut paren = end;
        while paren < bytes.len() && bytes[paren].is_ascii_whitespace() {
            paren += 1;
        }
        if bytes.get(paren) != Some(&b'(') {
            continue;
        }
        let prefix = extract_path_prefix_before(stripped_rust, start);
        if prefix == "tokio::net::" {
            continue;
        }
        if prefix.is_empty() && imports_tokio && !imports_std {
            continue;
        }
        let line = index.line_at(start);
        if seen_line.insert(line) {
            raw_sites.push(line);
        }
    }

    if file.path == "crates/server/tests/connector.rs"
        && raw_sites.len() <= 1
        && stripped_rust.contains("serve_ws")
        && stripped_rust.contains("tungstenite::accept")
    {
        return Vec::new();
    }

    raw_sites
        .into_iter()
        .map(|line| RatchetViolation {
            rule: RustRatchetRule::NoRawTcpHttpMock,
            file: file.path.clone(),
            line,
            message: format!("raw `TcpListener::bind` test mock in `crates/server/tests/` ({})", index.snippet_at(line)),
            fix: "Replace raw `std::net::TcpListener::bind` HTTP mocks with `axum::Router` + `tokio::net::TcpListener::bind` + `axum::serve`.".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        })
        .collect()
}

struct BlockOnSite {
    file: String,
    line: usize,
    snippet: String,
}

const LEGACY_ATTACH_SLOTS: &[&str] = &[
    "attach_mcp",
    "attach_remote_auth",
    "attach_machine_bus",
    "attach_media_inputs",
    "attach_voice",
    "attach_speech_streams",
    "attach_observer",
    "attach_fault_gate",
    "attach_host_debug",
    "attach_hub",
];

const BANNED_PLURAL_STORE_NAMES: &[&str] = &[
    "Agents",
    "Crons",
    "Repos",
    "Memories",
    "Notes",
    "Attachments",
    "Connectors",
    "Machines",
    "Pulls",
    "Sessions",
];

fn next_ident_after_keyword<'a>(source: &'a str, keyword: &str, cursor: &mut usize) -> Option<(usize, &'a str)> {
    let bytes = source.as_bytes();
    while let Some(rel) = source[*cursor..].find(keyword) {
        let kw_start = *cursor + rel;
        let kw_end = kw_start + keyword.len();
        *cursor = kw_end;
        if !has_word_boundary_before(bytes, kw_start) || !has_word_boundary_after(bytes, kw_end) {
            continue;
        }
        let mut prev = kw_start;
        while prev > 0 && bytes[prev - 1].is_ascii_whitespace() {
            prev -= 1;
        }
        if prev > 0 && (bytes[prev - 1] == b'.' || (prev >= 2 && &bytes[prev - 2..prev] == b"::")) {
            continue;
        }
        let mut p = kw_end;
        while p < bytes.len() && bytes[p].is_ascii_whitespace() {
            p += 1;
        }
        if p < bytes.len() && is_ident_start(bytes[p]) {
            let ident_start = p;
            p += 1;
            while p < bytes.len() && is_ident_char(bytes[p]) {
                p += 1;
            }
            return Some((ident_start, &source[ident_start..p]));
        }
    }
    None
}

fn check_no_app_hub(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut violations = Vec::new();
    if file.path.starts_with("crates/server/src/app/hub/") || file.path == "crates/server/src/app/hub.rs" {
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoAppHub,
            file: file.path.clone(),
            line: 1,
            message: format!("legacy `app/hub` module `{}` is forbidden", file.path),
            fix: "Delete `crates/server/src/app/hub*`; compose domain stores directly in `app/mod.rs`, `app/bootstrap.rs`, and `app/door.rs`.".to_owned(),
            see: SPINE_DOC,
            details: Vec::new(),
        });
        return violations;
    }

    let mut seen_line = BTreeSet::new();
    if file.path == "crates/server/src/app/mod.rs" {
        let mut cursor = 0usize;
        while let Some((offset, ident)) = next_ident_after_keyword(stripped_rust, "mod", &mut cursor) {
            if ident == "hub" {
                let line = index.line_at(offset);
                if seen_line.insert(line) {
                    violations.push(RatchetViolation {
                        rule: RustRatchetRule::NoAppHub,
                        file: file.path.clone(),
                        line,
                        message: format!("`mod hub` is forbidden in `crates/server/src/app/mod.rs` ({})", index.snippet_at(line)),
                        fix: "Remove `mod hub;` and wire domain stores directly through `App` and `ServerDoor`.".to_owned(),
                        see: SPINE_DOC,
                        details: Vec::new(),
                    });
                }
            }
        }
    }

    for offset in find_prefixed_call_matches(stripped_rust, "", "app::hub", false) {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoAppHub,
            file: file.path.clone(),
            line,
            message: format!("reference to removed `app::hub` spine module ({})", index.snippet_at(line)),
            fix: "Import spine primitives from `crate::app::{live, outbox, port, refusal, runtime, slice, ticker}` instead of `app::hub`.".to_owned(),
            see: SPINE_DOC,
            details: Vec::new(),
        });
    }
    violations
}

fn check_no_event_bus(file: &SourceFile, stripped_rust: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for offset in find_prefixed_call_matches(stripped_rust, "", "EventBus", false) {
        let line = index.line_at(offset);
        if !seen_line.insert(line) {
            continue;
        }
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoEventBus,
            file: file.path.clone(),
            line,
            message: format!("legacy `EventBus` reference is forbidden ({})", index.snippet_at(line)),
            fix: "Use typed narrow ports in `crates/server/src/app/port.rs`, `SliceProjector`, or `tokio::sync::broadcast` streams instead of `EventBus`."
                .to_owned(),
            see: SPINE_DOC,
            details: Vec::new(),
        });
    }
    violations
}

fn check_no_attach_slots(file: &SourceFile, stripped_rust: &str, non_test_code: Option<&str>) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();

    if let Some(code) = non_test_code
        && (file.path == "crates/server/src/app.rs"
            || file.path.starts_with("crates/server/src/app/")
            || file.path == "crates/server/src/boot.rs"
            || file.path == "crates/server/src/projection.rs")
    {
        let mut cursor = 0usize;
        while let Some((offset, ident)) = next_ident_after_keyword(code, "fn", &mut cursor) {
            if ident.starts_with("attach_") {
                let line = index.line_at(offset);
                if seen_line.insert(line) {
                    violations.push(RatchetViolation {
                        rule: RustRatchetRule::NoAttachSlot,
                        file: file.path.clone(),
                        line,
                        message: format!(
                            "late-binding `{ident}` slot in `crates/server/src/app/` is forbidden ({})",
                            index.snippet_at(line)
                        ),
                        fix: "Inject dependencies eagerly at construction time in `app/bootstrap.rs` instead of adding late-binding `attach_*` slots."
                            .to_owned(),
                        see: SPINE_DOC,
                        details: Vec::new(),
                    });
                }
            }
        }
    }

    for slot in LEGACY_ATTACH_SLOTS {
        for offset in find_prefixed_call_matches(stripped_rust, "", slot, false) {
            let line = index.line_at(offset);
            if !seen_line.insert(line) {
                continue;
            }
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoAttachSlot,
                file: file.path.clone(),
                line,
                message: format!("legacy late-binding slot `{slot}` is forbidden ({})", index.snippet_at(line)),
                fix: "Pass dependencies directly to constructors in `app/bootstrap.rs` or `ServerConfig` instead of calling/defining `attach_*`.".to_owned(),
                see: SPINE_DOC,
                details: Vec::new(),
            });
        }
    }
    violations.sort_by_key(|v| v.line);
    violations
}

fn check_singular_server_store_names(file: &SourceFile, non_test_code: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut seen_line = BTreeSet::new();
    let mut violations = Vec::new();
    for kw in ["struct", "enum", "type"] {
        let mut cursor = 0usize;
        while let Some((offset, ident)) = next_ident_after_keyword(non_test_code, kw, &mut cursor) {
            if BANNED_PLURAL_STORE_NAMES.contains(&ident) {
                let line = index.line_at(offset);
                if seen_line.insert(line) {
                    violations.push(RatchetViolation {
                        rule: RustRatchetRule::SingularServerStoreNames,
                        file: file.path.clone(),
                        line,
                        message: format!("plural server store type `{kw} {ident}` is forbidden ({})", index.snippet_at(line)),
                        fix: "Use singular `*Store` / `Manager` names (e.g. `NoteStore`, `IssueStore`, `AgentStore`) with no plural compatibility aliases."
                            .to_owned(),
                        see: NAMING_DOC,
                        details: Vec::new(),
                    });
                }
            }
        }
    }
    violations.sort_by_key(|v| v.line);
    violations
}

fn is_bespoke_key_lock_crate_src(path: &str) -> bool {
    (path.starts_with("crates/server/src/")
        || path.starts_with("crates/oar/src/")
        || path.starts_with("crates/agent/src/")
        || path.starts_with("crates/machine/src/"))
        && path.ends_with(".rs")
}

fn collect_excluded_cfg_test_targets(files: &[SourceFile]) -> BTreeSet<String> {
    let mut excluded_targets = BTreeSet::new();
    for file in files {
        if is_bespoke_key_lock_crate_src(&file.path) {
            let stripped = strip_rust_comments_and_literals(&file.text);
            for target in collect_cfg_test_submodules(&file.path, &file.text, &stripped) {
                excluded_targets.insert(target);
            }
        }
    }
    excluded_targets
}

fn collect_server_block_on_sites(files: &[SourceFile], excluded_targets: &BTreeSet<String>) -> Vec<BlockOnSite> {
    let mut sites = Vec::new();
    for file in files {
        if !(file.path.starts_with("crates/server/src/") && file.path.ends_with(".rs")) {
            continue;
        }
        if is_excluded_by_cfg_test(&file.path, excluded_targets) {
            continue;
        }
        let non_test_code = strip_rust_non_code(&file.text, &file.path);
        let index = LineIndex::new(&file.text);
        let mut seen_line = BTreeSet::new();
        let mut file_sites = Vec::new();
        for offset in find_prefixed_call_matches(&non_test_code, "vibevalley_kit::", "rt::block_on", true) {
            let line = index.line_at(offset);
            if seen_line.insert(line) {
                file_sites.push(BlockOnSite {
                    file: file.path.clone(),
                    line,
                    snippet: index.snippet_at(line).to_owned(),
                });
            }
        }
        if file.path == "crates/server/src/main.rs" {
            sites.extend(file_sites.into_iter().skip(1));
        } else {
            sites.extend(file_sites);
        }
    }
    sites
}

fn is_bespoke_key_lock_line(compact_line: &str) -> bool {
    let Some(map_pos) = compact_line.find("HashMap<") else {
        return false;
    };
    let after_map = &compact_line[map_pos + "HashMap<".len()..];
    [
        "Arc<AsyncMutex<",
        "Arc<tokio::sync::Mutex<",
        "Arc<parking_lot::Mutex<",
        "Arc<Mutex<",
        "Weak<AsyncMutex<",
        "Weak<tokio::sync::Mutex<",
        "Weak<parking_lot::Mutex<",
        "Weak<Mutex<",
    ]
    .iter()
    .any(|pat| after_map.contains(pat))
}

fn collect_bespoke_key_lock_sites(files: &[SourceFile], excluded_targets: &BTreeSet<String>) -> Vec<BlockOnSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_bespoke_key_lock_crate_src(&file.path) || is_excluded_by_cfg_test(&file.path, excluded_targets) {
            continue;
        }
        let non_test_code = strip_rust_non_code(&file.text, &file.path);
        let index = LineIndex::new(&file.text);
        for (line_idx, line) in non_test_code.lines().enumerate() {
            let compact: String = line.chars().filter(|c| !c.is_whitespace()).collect();
            if is_bespoke_key_lock_line(&compact) {
                let line_no = line_idx + 1;
                sites.push(BlockOnSite {
                    file: file.path.clone(),
                    line: line_no,
                    snippet: index.snippet_at(line_no).to_owned(),
                });
            }
        }
    }
    sites
}

fn is_unbounded_cache_field_line(line: &str) -> bool {
    let trimmed = line.trim();
    if trimmed.starts_with("let ") || trimmed.starts_with("fn ") || trimmed.starts_with("pub fn ") || trimmed.starts_with("type ") {
        return false;
    }
    let Some((lhs, rhs)) = trimmed.split_once(':') else {
        return false;
    };
    let field_name = lhs.split_whitespace().last().unwrap_or("");
    let is_cache_name = field_name.contains("cache") || matches!(field_name, "closed_next" | "capabilities" | "held" | "cannot");
    if !is_cache_name {
        return false;
    }
    let compact_rhs: String = rhs.chars().filter(|c| !c.is_whitespace()).collect();
    compact_rhs.contains("Mutex<HashMap<") || compact_rhs.contains("RwLock<HashMap<")
}

fn is_domain_or_server_src_rs(path: &str) -> bool {
    path.ends_with(".rs")
        && [
            "crates/server/src/",
            "crates/store-sql/src/",
            "crates/note/src/",
            "crates/media/src/",
            "crates/farm/src/",
            "crates/work/src/",
            "crates/execution/src/",
        ]
        .iter()
        .any(|prefix| path.starts_with(prefix))
}

fn collect_unbounded_cache_sites(files: &[SourceFile], excluded_targets: &BTreeSet<String>) -> Vec<BlockOnSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_domain_or_server_src_rs(&file.path) {
            continue;
        }
        if is_excluded_by_cfg_test(&file.path, excluded_targets) {
            continue;
        }
        let non_test_code = strip_rust_non_code(&file.text, &file.path);
        let index = LineIndex::new(&file.text);
        for (line_idx, line) in non_test_code.lines().enumerate() {
            if is_unbounded_cache_field_line(line) {
                let line_no = line_idx + 1;
                sites.push(BlockOnSite {
                    file: file.path.clone(),
                    line: line_no,
                    snippet: index.snippet_at(line_no).to_owned(),
                });
            }
        }
    }
    sites
}

fn collect_raw_interval_or_unbounded_sink_sites(files: &[SourceFile], excluded_targets: &BTreeSet<String>) -> Vec<BlockOnSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_domain_or_server_src_rs(&file.path) {
            continue;
        }
        if is_excluded_by_cfg_test(&file.path, excluded_targets) {
            continue;
        }
        let non_test_code = strip_rust_non_code(&file.text, &file.path);
        let index = LineIndex::new(&file.text);
        let mut seen_line = BTreeSet::new();
        for offset in find_prefixed_call_matches(&non_test_code, "tokio::", "time::interval", true)
            .into_iter()
            .chain(find_prefixed_call_matches(&non_test_code, "tokio::", "time::interval_at", true))
            .chain(find_word_matches(&non_test_code, "unbounded_channel"))
        {
            let line = index.line_at(offset);
            if seen_line.insert(line) {
                sites.push(BlockOnSite {
                    file: file.path.clone(),
                    line,
                    snippet: index.snippet_at(line).to_owned(),
                });
            }
        }
    }
    sites
}

fn run_ratchets(files: &[SourceFile], ceiling: usize) -> (usize, Vec<RatchetViolation>) {
    let mut sorted: Vec<SourceFile> = files
        .iter()
        .map(|f| SourceFile {
            path: f.path.replace('\\', "/"),
            text: f.text.clone(),
        })
        .collect();
    sorted.sort_by(|a, b| a.path.cmp(&b.path));

    let excluded_server_tests = collect_excluded_cfg_test_targets(&sorted);
    let mut violations = Vec::new();

    for file in &sorted {
        if is_crate_or_mac_cargo_toml(&file.path) {
            violations.extend(check_pollster(file, &strip_toml_comments(&file.text)));
            continue;
        }
        if !is_crate_or_mac_rust(&file.path) {
            continue;
        }
        let stripped_rust = strip_rust_comments_and_literals(&file.text);
        violations.extend(check_pollster(file, &stripped_rust));
        violations.extend(check_no_app_hub(file, &stripped_rust));

        if file.path.starts_with("crates/server/") || file.path.starts_with("apps/mac/") {
            violations.extend(check_no_event_bus(file, &stripped_rust));
            let is_non_test_server_src = file.path.starts_with("crates/server/src/") && !is_excluded_by_cfg_test(&file.path, &excluded_server_tests);
            let non_test_code = is_non_test_server_src.then(|| strip_rust_non_code(&file.text, &file.path));
            violations.extend(check_no_attach_slots(file, &stripped_rust, non_test_code.as_deref()));
            if let Some(code) = non_test_code.as_deref() {
                violations.extend(check_singular_server_store_names(file, code));
                violations.extend(check_no_raw_system_time_now(file, code));
                if !file.path.starts_with("crates/server/src/fake/") {
                    violations.extend(check_no_unbounded_command_output(file, code));
                }
            }
        }
        if file.path.starts_with("crates/work/src/") && !is_excluded_by_cfg_test(&file.path, &excluded_server_tests) {
            let code = strip_rust_non_code(&file.text, &file.path);
            violations.extend(check_no_raw_system_time_now(file, &code));
            violations.extend(check_no_unbounded_command_output(file, &code));
        }

        if is_thread_sleep_zeroed_zone(&file.path) {
            violations.extend(check_thread_sleep(file, &stripped_rust));
        }
        if file.path.starts_with("apps/mac/src/") {
            violations.extend(check_mac_rt_handle(file, &stripped_rust));
            violations.extend(check_mac_gpui_task_tokio_io(file, &strip_rust_non_code(&file.text, &file.path)));
        }
        if file.path.starts_with("crates/rich/src/") && file.path != "crates/rich/src/highlight.rs" {
            violations.extend(check_rich_sync_try_current(file, &stripped_rust));
        }
        if file.path.starts_with("crates/server/tests/") {
            violations.extend(check_raw_tcp_http_mock(file, &stripped_rust));
        }
    }

    let block_on_sites = collect_server_block_on_sites(&sorted, &excluded_server_tests);
    if block_on_sites.len() > ceiling {
        let first = &block_on_sites[0];
        violations.push(RatchetViolation {
            rule: RustRatchetRule::NoBlockOnInAsyncServer,
            file: first.file.clone(),
            line: first.line,
            message: format!(
                "`crates/server/src/` has {} non-test `rt::block_on(` call(s), exceeding shrink-only ceiling {ceiling}",
                block_on_sites.len()
            ),
            fix: "Convert the new caller to `async fn` / `ServerDoor` instead of adding `rt::block_on(`, or migrate existing sites to async and lower `SERVER_BLOCK_ON_CEILING` in `xtask/src/ratchets.rs`.".to_owned(),
            see: CONCURRENCY_DOC,
            details: block_on_sites.iter().map(|s| format!("{}:{}: {}", s.file, s.line, s.snippet)).collect(),
        });
    }

    let key_lock_sites = collect_bespoke_key_lock_sites(&sorted, &excluded_server_tests);
    if key_lock_sites.len() > SERVER_BESPOKE_KEY_LOCK_CEILING {
        for site in &key_lock_sites {
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoBespokeKeyLock,
                file: site.file.clone(),
                line: site.line,
                message: format!("bespoke per-key lock table is forbidden ({})", site.snippet),
                fix: "Use vibevalley_kit::sync::KeyLock<K> for leak-free per-key synchronization.".to_owned(),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }

    let cache_sites = collect_unbounded_cache_sites(&sorted, &excluded_server_tests);
    if cache_sites.len() > SERVER_UNBOUNDED_CACHE_CEILING {
        for site in &cache_sites {
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoUnboundedResidentCache,
                file: site.file.clone(),
                line: site.line,
                message: format!("unbounded resident HashMap cache is forbidden ({})", site.snippet),
                fix: "Use vibevalley_kit::cache::{LruCache, TtlCache} with an explicit NonZeroUsize capacity.".to_owned(),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }

    let raw_interval_or_sink_sites = collect_raw_interval_or_unbounded_sink_sites(&sorted, &excluded_server_tests);
    if raw_interval_or_sink_sites.len() > SERVER_RAW_INTERVAL_OR_UNBOUNDED_SINK_CEILING {
        for site in &raw_interval_or_sink_sites {
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoRawIntervalOrUnboundedSink,
                file: site.file.clone(),
                line: site.line,
                message: format!(
                    "direct `tokio::time::interval*` or `mpsc::unbounded_channel` is forbidden in `crates/server/src/` ({})",
                    site.snippet
                ),
                fix: "Use vibevalley_kit::task::Ticker and vibevalley_kit::queue::{KeyedLane, BoundedSink}.".to_owned(),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }

    for file in &sorted {
        if !is_secret_field_audited_path(&file.path) {
            continue;
        }
        if is_excluded_by_cfg_test(&file.path, &excluded_server_tests) {
            continue;
        }
        let code = strip_rust_comments_and_literals(&file.text);
        let cfg_test_start = first_cfg_test_line(&file.text);
        for (idx, line) in code.lines().enumerate() {
            let line_no = idx + 1;
            if cfg_test_start.is_some_and(|start| line_no >= start) {
                break;
            }
            if let Some(field) = find_plaintext_secret_field(line) {
                let raw_line = file.text.lines().nth(idx).unwrap_or("").trim();
                violations.push(RatchetViolation {
                    rule: RustRatchetRule::NoPlaintextSecretField,
                    file: file.path.clone(),
                    line: line_no,
                    message: format!("plaintext credential field `{field}` must use `Secret` instead of `String` ({raw_line})"),
                    fix: "Wrap the credential field in `Secret` (or `Option<Secret>`) and call `.expose()` only at the outbound request boundary.".to_owned(),
                    see: "AGENTS.md",
                    details: Vec::new(),
                });
            }
        }
    }

    let cjk_sites = collect_cjk_literal_sites(&sorted, &excluded_server_tests);
    if cjk_sites.len() > CJK_LITERAL_CEILING {
        let first = &cjk_sites[0];
        violations.push(RatchetViolation {
            rule: RustRatchetRule::CjkLiteralCeiling,
            file: first.file.clone(),
            line: first.line,
            message: format!(
                "`crates/{{server,core,agent}}/src/` has {} non-test line(s) with CJK string literals, exceeding shrink-only ceiling {CJK_LITERAL_CEILING}",
                cjk_sites.len()
            ),
            fix: "Move user-facing text into `crates/i18n/locales/` and model prompts into `crates/server/assets/`.".to_owned(),
            see: "AGENTS.md",
            details: cjk_sites.iter().take(15).map(|s| format!("{}:{}: {}", s.file, s.line, s.snippet)).collect(),
        });
    }

    let mirror_sites = collect_mirror_enum_branch_sites(&sorted, &excluded_server_tests);
    if mirror_sites.len() > MIRROR_ENUM_BRANCH_CEILING {
        violations.push(RatchetViolation {
            rule: RustRatchetRule::MirrorEnumBranchCeiling,
            file: "crates/".to_owned(),
            line: 1,
            message: format!(
                "mirror enum branches (`A::X => B::X`) in `crates/` reached {}, exceeding ceiling {}",
                mirror_sites.len(),
                MIRROR_ENUM_BRANCH_CEILING
            ),
            fix: "Unify duplicate enums onto a shared leaf type (e.g. `vibevalley-protocol`), or generate exhaustive conversions with `vibevalley_kit::mirror_enum!`.".to_owned(),
            see: "crates/kit/src/core/mirror.rs",
            details: mirror_sites.iter().take(15).map(|s| format!("{}:{}: {}", s.file, s.line, s.snippet)).collect(),
        });
    }

    violations.extend(check_queue_lease_and_reconcile(&sorted));

    for file in &sorted {
        if !is_crate_or_mac_rust(&file.path) || is_test_only_env_file(&file.path) || is_allowed_raw_env_file(&file.path) {
            continue;
        }
        violations.extend(check_no_scattered_vibevalley_env(file));
    }

    let async_suffix_sites = collect_redundant_async_suffix_sites(&sorted, &excluded_server_tests);
    if async_suffix_sites.len() > REDUNDANT_ASYNC_SUFFIX_CEILING {
        violations.push(RatchetViolation {
            rule: RustRatchetRule::RedundantAsyncSuffixCeiling,
            file: "crates/".to_owned(),
            line: 1,
            message: format!(
                "`async fn <name>_async` definitions across `crates/` and `apps/mac/src/` reached {}, exceeding shrink-only ceiling {}",
                async_suffix_sites.len(),
                REDUNDANT_ASYNC_SUFFIX_CEILING
            ),
            fix: "Drop the redundant `_async` suffix on `async fn` declarations (`async fn foo` already communicates async in the signature; #236).".to_owned(),
            see: "docs/style/naming.md",
            details: async_suffix_sites
                .iter()
                .take(15)
                .map(|s| format!("{}:{}: {}", s.file, s.line, s.snippet))
                .collect(),
        });
    }

    (block_on_sites.len(), violations)
}

fn is_redundant_async_suffix_audited_path(rel_path: &str) -> bool {
    (rel_path.starts_with("crates/") || rel_path.starts_with("apps/mac/src/"))
        && rel_path.ends_with(".rs")
        && !rel_path.ends_with("_tests.rs")
        && !rel_path.ends_with("/tests.rs")
        && !rel_path.contains("/tests/")
}

fn line_has_async_fn_async_suffix(line: &str) -> bool {
    let code = line.split("//").next().unwrap_or("");
    let Some(pos) = code.find("async fn ") else {
        return false;
    };
    let rest = code[pos + "async fn ".len()..].trim_start();
    let ident: &str = rest.split(|c: char| !(c.is_ascii_alphanumeric() || c == '_')).next().unwrap_or("");
    ident.len() > "_async".len() && ident.ends_with("_async")
}

struct RedundantAsyncSuffixSite {
    file: String,
    line: usize,
    snippet: String,
}

fn collect_redundant_async_suffix_sites(files: &[SourceFile], excluded_tests: &BTreeSet<String>) -> Vec<RedundantAsyncSuffixSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_redundant_async_suffix_audited_path(&file.path) || is_excluded_by_cfg_test(&file.path, excluded_tests) {
            continue;
        }
        let cfg_test_start = first_cfg_test_line(&file.text);
        for (idx, line) in file.text.lines().enumerate() {
            let line_no = idx + 1;
            if cfg_test_start.is_some_and(|start| line_no >= start) {
                break;
            }
            if line_has_async_fn_async_suffix(line) {
                sites.push(RedundantAsyncSuffixSite {
                    file: file.path.clone(),
                    line: line_no,
                    snippet: line.trim().chars().take(100).collect(),
                });
            }
        }
    }
    sites
}

fn is_mirror_enum_audited_path(rel_path: &str) -> bool {
    rel_path.starts_with("crates/")
        && rel_path.ends_with(".rs")
        && !rel_path.ends_with("_tests.rs")
        && !rel_path.ends_with("/tests.rs")
        && !rel_path.contains("/tests/")
        && !rel_path.ends_with("crates/kit/src/core/mirror.rs")
}

fn extract_unit_variant(segment: &str) -> Option<(&str, &str)> {
    let trimmed = segment.trim().trim_end_matches([',', ';']).trim();
    if trimmed.is_empty() || !trimmed.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == ':') {
        return None;
    }
    let (ty, variant) = trimmed.rsplit_once("::")?;
    if ty.is_empty() || !variant.chars().next().is_some_and(|c| c.is_ascii_uppercase()) {
        return None;
    }
    Some((ty, variant))
}

fn line_has_mirror_enum_branch(line: &str) -> bool {
    let code = line.split("//").next().unwrap_or("");
    let Some((lhs, rhs)) = code.split_once("=>") else {
        return false;
    };
    let Some((lhs_ty, lhs_var)) = extract_unit_variant(lhs) else {
        return false;
    };
    let Some((rhs_ty, rhs_var)) = extract_unit_variant(rhs) else {
        return false;
    };
    lhs_var == rhs_var && lhs_ty != rhs_ty
}

struct MirrorEnumBranchSite {
    file: String,
    line: usize,
    snippet: String,
}

fn collect_mirror_enum_branch_sites(files: &[SourceFile], excluded_tests: &BTreeSet<String>) -> Vec<MirrorEnumBranchSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_mirror_enum_audited_path(&file.path) || is_excluded_by_cfg_test(&file.path, excluded_tests) {
            continue;
        }
        let cfg_test_start = first_cfg_test_line(&file.text);
        for (idx, line) in file.text.lines().enumerate() {
            let line_no = idx + 1;
            if cfg_test_start.is_some_and(|start| line_no >= start) {
                break;
            }
            if line_has_mirror_enum_branch(line) {
                sites.push(MirrorEnumBranchSite {
                    file: file.path.clone(),
                    line: line_no,
                    snippet: line.trim().chars().take(100).collect(),
                });
            }
        }
    }
    sites
}

fn is_cjk_literal_audited_path(rel_path: &str) -> bool {
    if !rel_path.ends_with(".rs") || rel_path.ends_with("_tests.rs") || rel_path.ends_with("/tests.rs") || rel_path.contains("/tests/") {
        return false;
    }
    const PREFIXES: &[&str] = &["crates/server/src/", "crates/core/src/", "crates/agent/src/"];
    PREFIXES.iter().any(|p| rel_path.starts_with(p))
}

fn line_has_cjk_in_string_literal(line: &str) -> bool {
    let mut in_str = false;
    let mut escaped = false;
    let mut chars = line.chars().peekable();
    while let Some(c) = chars.next() {
        if !in_str {
            if c == '/' && chars.peek() == Some(&'/') {
                break;
            }
            if c == '"' {
                in_str = true;
            }
        } else if escaped {
            escaped = false;
        } else if c == '\\' {
            escaped = true;
        } else if c == '"' {
            in_str = false;
        } else if ('\u{4E00}'..='\u{9FFF}').contains(&c) {
            return true;
        }
    }
    false
}

struct CjkLiteralSite {
    file: String,
    line: usize,
    snippet: String,
}

fn collect_cjk_literal_sites(files: &[SourceFile], excluded_tests: &BTreeSet<String>) -> Vec<CjkLiteralSite> {
    let mut sites = Vec::new();
    for file in files {
        if !is_cjk_literal_audited_path(&file.path) || is_excluded_by_cfg_test(&file.path, excluded_tests) {
            continue;
        }
        let cfg_test_start = first_cfg_test_line(&file.text);
        for (idx, line) in file.text.lines().enumerate() {
            let line_no = idx + 1;
            if cfg_test_start.is_some_and(|start| line_no >= start) {
                break;
            }
            if line_has_cjk_in_string_literal(line) {
                sites.push(CjkLiteralSite {
                    file: file.path.clone(),
                    line: line_no,
                    snippet: line.trim().chars().take(100).collect(),
                });
            }
        }
    }
    sites
}

fn is_secret_field_audited_path(rel_path: &str) -> bool {
    if !rel_path.ends_with(".rs") || rel_path.ends_with("_tests.rs") || rel_path.ends_with("/tests.rs") || rel_path.contains("/tests/") {
        return false;
    }
    const PREFIXES: &[&str] = &[
        "crates/server/src/",
        "crates/execution/src/",
        "crates/oar/src/",
        "crates/machine/src/",
        "crates/store-sql/src/",
        "apps/mac/src/",
    ];
    PREFIXES.iter().any(|p| rel_path.starts_with(p))
}

fn first_cfg_test_line(contents: &str) -> Option<usize> {
    contents.lines().enumerate().find_map(|(i, l)| {
        let t = l.trim();
        (t == "#[cfg(test)]" || t.starts_with("#[cfg(test)] ")).then_some(i + 1)
    })
}

fn find_plaintext_secret_field(line: &str) -> Option<&str> {
    const SUFFIXES: &[&str] = &[
        "api_key",
        "secret_key",
        "private_key",
        "access_token",
        "refresh_token",
        "auth_token",
        "github_token",
        "api_token",
        "bearer_token",
        "bot_token",
    ];
    let trimmed = line.trim();
    if trimmed.is_empty() || trimmed.starts_with("fn ") || trimmed.starts_with("pub fn ") || trimmed.starts_with("let ") {
        return None;
    }
    let without_vis = trimmed
        .strip_prefix("pub(crate) ")
        .or_else(|| trimmed.strip_prefix("pub(super) "))
        .or_else(|| trimmed.strip_prefix("pub "))
        .unwrap_or(trimmed);
    let (name, rest) = without_vis.split_once(':')?;
    let name = name.trim();
    if name.is_empty() || !name.bytes().all(is_ident_char) || !is_ident_start(name.as_bytes()[0]) {
        return None;
    }
    if !SUFFIXES.iter().any(|s| name == *s || name.ends_with(&format!("_{s}"))) {
        return None;
    }
    let ty = rest.trim().trim_end_matches(',').trim();
    let is_plain_string = ty == "String" || ty == "Option<String>";
    is_plain_string.then_some(name)
}

fn extract_in_flight_db_enums(enums_src: &str) -> BTreeSet<String> {
    let mut enums = BTreeSet::new();
    let mut current_enum: Option<String> = None;
    let mut brace_depth = 0usize;
    for line in enums_src.lines() {
        let trimmed = line.trim();
        if let Some(pos) = trimmed.find("enum ") {
            let after = &trimmed[pos + 5..];
            let name: String = after.chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if !name.is_empty() {
                current_enum = Some(name);
                brace_depth = 0;
            }
        }
        if current_enum.is_some() {
            brace_depth += trimmed.bytes().filter(|&b| b == b'{').count();
            if (trimmed.contains("= \"claimed\"") || trimmed.contains("= \"processing\""))
                && let Some(name) = &current_enum
            {
                enums.insert(name.clone());
            }
            let closes = trimmed.bytes().filter(|&b| b == b'}').count();
            if closes >= brace_depth && brace_depth > 0 {
                current_enum = None;
                brace_depth = 0;
            } else {
                brace_depth = brace_depth.saturating_sub(closes);
            }
        }
    }
    enums
}

fn extract_sea_orm_table_name(entity_src: &str) -> Option<String> {
    let marker = "table_name = \"";
    let start = entity_src.find(marker)? + marker.len();
    let end = entity_src[start..].find('"')? + start;
    Some(entity_src[start..end].to_owned())
}

fn extract_registered_reconcile_tables(reconcile_src: &str) -> BTreeSet<String> {
    let mut tables = BTreeSet::new();
    let mut rest = reconcile_src;
    while let Some(pos) = rest.find("table:") {
        rest = &rest[pos + "table:".len()..];
        let trimmed = rest.trim_start();
        if let Some(inner) = trimmed.strip_prefix('"')
            && let Some(end) = inner.find('"')
        {
            tables.insert(inner[..end].to_owned());
            rest = &inner[end + 1..];
        }
    }
    tables
}

fn check_queue_lease_and_reconcile(files: &[SourceFile]) -> Vec<RatchetViolation> {
    let enums_file = files.iter().find(|f| f.path == "crates/store-sql/src/db/enums.rs");
    let reconcile_file = files.iter().find(|f| f.path == "crates/server/src/reconcile.rs");
    if enums_file.is_none() && reconcile_file.is_none() {
        return Vec::new();
    }

    let mut violations = Vec::new();
    let mut in_flight_tables: BTreeMap<String, String> = BTreeMap::new();

    let in_flight_enums = enums_file.map(|f| extract_in_flight_db_enums(&f.text)).unwrap_or_default();

    for file in files {
        if !file.path.starts_with("crates/store-sql/src/db/entity/") || !file.path.ends_with(".rs") || file.path.ends_with("/mod.rs") {
            continue;
        }
        let uses_in_flight_enum = in_flight_enums.iter().any(|en| !find_word_matches(&file.text, en).is_empty());
        if !uses_in_flight_enum {
            continue;
        }
        let Some(table_name) = extract_sea_orm_table_name(&file.text) else {
            continue;
        };
        in_flight_tables.insert(table_name.clone(), file.path.clone());
        if !file.text.contains("pub locked_until:") {
            violations.push(RatchetViolation {
                rule: RustRatchetRule::QueueLeaseAndReconcile,
                file: file.path.clone(),
                line: 1,
                message: format!("table `{table_name}` writes a `claimed`/`processing` in-flight status without a `locked_until` lease column"),
                fix: format!("Add a nullable `locked_until: Option<i64>` lease column to `{table_name}` and update migrations/claims."),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }

    if let Some(verify_file) = files.iter().find(|f| f.path == "crates/store-sql/src/db/verify.rs") {
        in_flight_tables.insert("outbox_item".to_owned(), verify_file.path.clone());
        let search_start = verify_file.text.find("fn expected_kit_schema").unwrap_or(0);
        if let Some(rel) = verify_file.text[search_start..].find("\"outbox_item\"") {
            let pos = search_start + rel;
            let slice_end = (pos + 400).min(verify_file.text.len());
            if !verify_file.text[pos..slice_end].contains("\"locked_until\"") {
                violations.push(RatchetViolation {
                    rule: RustRatchetRule::QueueLeaseAndReconcile,
                    file: verify_file.path.clone(),
                    line: LineIndex::new(&verify_file.text).line_at(pos),
                    message: "kit table `outbox_item` must declare `locked_until` lease column in expected_kit_schema".to_owned(),
                    fix: "Add `\"locked_until\"` to `outbox_item` in expected_kit_schema and enable OutboxLeaseMode::LockedUntilColumn.".to_owned(),
                    see: CONCURRENCY_DOC,
                    details: Vec::new(),
                });
            }
        }
    }

    let registered = reconcile_file.map(|f| extract_registered_reconcile_tables(&f.text)).unwrap_or_default();
    let reconcile_path = reconcile_file
        .map(|f| f.path.clone())
        .unwrap_or_else(|| "crates/server/src/reconcile.rs".to_owned());

    for (table_name, entity_path) in &in_flight_tables {
        if !registered.contains(table_name) {
            violations.push(RatchetViolation {
                rule: RustRatchetRule::QueueLeaseAndReconcile,
                file: reconcile_path.clone(),
                line: 1,
                message: format!("table `{table_name}` (from `{entity_path}`) writes `claimed`/`processing` but is missing from STARTUP_RECONCILERS"),
                fix: format!("Register a startup reconciler for `{table_name}` in `crates/server/src/reconcile.rs::STARTUP_RECONCILERS`."),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }

    if let Some(app_file) = files.iter().find(|f| f.path == "crates/server/src/app.rs")
        && !app_file.text.contains("run_startup_reconciliation_async")
    {
        violations.push(RatchetViolation {
            rule: RustRatchetRule::QueueLeaseAndReconcile,
            file: app_file.path.clone(),
            line: 1,
            message: "`create_app` must invoke `run_startup_reconciliation_async` on boot".to_owned(),
            fix: "Call `crate::reconcile::run_startup_reconciliation_async(&ctx).await?;` right after `open_context(&config).await?`.".to_owned(),
            see: CONCURRENCY_DOC,
            details: Vec::new(),
        });
    }

    violations
}

fn is_test_only_env_file(path: &str) -> bool {
    path.contains("/tests/") || path.ends_with("/tests.rs") || path.ends_with("_tests.rs")
}

fn is_allowed_raw_env_file(path: &str) -> bool {
    matches!(
        path,
        "crates/protocol/src/env.rs" | "crates/kit/src/rt/runtime.rs" | "crates/oar/src/process.rs" | "apps/mac/build.rs"
    )
}

fn check_no_scattered_vibevalley_env(file: &SourceFile) -> Vec<RatchetViolation> {
    const NEEDLES: &[&str] = &[
        "std::env::var(\"VIBEVALLEY_",
        "std::env::var_os(\"VIBEVALLEY_",
        "std::env::var(\"DEEPSEEK_",
        "std::env::var_os(\"DEEPSEEK_",
    ];
    let index = LineIndex::new(&file.text);
    let mut violations = Vec::new();
    let mut seen_line = BTreeSet::new();
    let test_boundary = file.text.find("#[cfg(test)]").unwrap_or(file.text.len());
    let scan_slice = &file.text[..test_boundary];

    for needle in NEEDLES {
        let mut cursor = 0usize;
        while let Some(rel) = scan_slice[cursor..].find(needle) {
            let offset = cursor + rel;
            cursor = offset + needle.len();
            let line = index.line_at(offset);
            if !seen_line.insert(line) {
                continue;
            }
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoScatteredVibeValleyEnv,
                file: file.path.clone(),
                line,
                message: format!(
                    "direct `std::env::var` for VIBEVALLEY_/DEEPSEEK_ is forbidden outside `crates/protocol/src/env.rs` ({})",
                    index.snippet_at(line)
                ),
                fix:
                    "Decode through `vibevalley_protocol::env::Env` or `vibevalley_protocol::env::{var, var_trimmed, var_os, var_path, var_flag, var_secret}`."
                        .to_owned(),
                see: SPINE_DOC,
                details: Vec::new(),
            });
        }
    }
    violations.sort_by_key(|v| v.line);
    violations
}

#[cfg(test)]
pub fn audit_rust_ratchets(files: &[SourceFile], ceiling: Option<usize>) -> Vec<RatchetViolation> {
    run_ratchets(files, ceiling.unwrap_or(SERVER_BLOCK_ON_CEILING)).1
}

fn check_no_raw_system_time_now(file: &SourceFile, code: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut violations = Vec::new();
    for (idx, line) in code.lines().enumerate() {
        if line.contains("SystemTime::now()") {
            let line_no = idx + 1;
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoRawSystemTimeNow,
                file: file.path.clone(),
                line: line_no,
                message: format!("direct `SystemTime::now()` bypasses injectable `Clock` ({})", index.snippet_at(line_no)),
                fix: "Read timestamps through `ctx.now()` or `vibevalley_kit::core::time::Clock` instead of calling `SystemTime::now()` directly.".to_owned(),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }
    violations
}

fn check_no_unbounded_command_output(file: &SourceFile, code: &str) -> Vec<RatchetViolation> {
    let index = LineIndex::new(&file.text);
    let mut violations = Vec::new();
    if !code.contains("Command::new") {
        return violations;
    }
    for (idx, line) in code.lines().enumerate() {
        if line.contains(".output()") {
            let line_no = idx + 1;
            violations.push(RatchetViolation {
                rule: RustRatchetRule::NoUnboundedCommandOutput,
                file: file.path.clone(),
                line: line_no,
                message: format!("unbounded subprocess `.output()` without a timeout ({})", index.snippet_at(line_no)),
                fix: "Run subprocesses through `vibevalley_oar::run_output_with_timeout` or `vibevalley_git` with an explicit timeout.".to_owned(),
                see: CONCURRENCY_DOC,
                details: Vec::new(),
            });
        }
    }
    violations
}

pub fn audit_workspace_ratchets(root: &Path, ceiling: Option<usize>) -> Result<AuditRatchetsResult, String> {
    let files = walk_matching_files(root, &["crates", "apps/mac"], |rel| {
        is_crate_or_mac_cargo_toml(rel) || is_crate_or_mac_rust(rel)
    })?;
    let ceiling = ceiling.unwrap_or(SERVER_BLOCK_ON_CEILING);
    let (count, violations) = run_ratchets(&files, ceiling);
    Ok(AuditRatchetsResult {
        files_scanned: files.len(),
        server_block_on_count: count,
        server_block_on_ceiling: ceiling,
        violations,
    })
}

pub fn format_ratchet_violations(violations: &[RatchetViolation]) -> String {
    let mut lines = Vec::new();
    for v in violations {
        lines.push(format!("[{}] {}:{}: {}", v.rule.as_str(), v.file, v.line, v.message));
        for detail in &v.details {
            lines.push(format!("  site: {detail}"));
        }
        lines.push(format!("  Fix: {}", v.fix));
        lines.push(format!("  See: {}", v.see));
    }
    lines.join("\n")
}

pub fn run(root: &Path) -> Result<i32, String> {
    let result = audit_workspace_ratchets(root, None)?;
    if !result.violations.is_empty() {
        let mut by_rule: BTreeMap<&str, usize> = BTreeMap::new();
        for v in &result.violations {
            *by_rule.entry(v.rule.as_str()).or_insert(0) += 1;
        }
        let summary = by_rule.iter().map(|(rule, count)| format!("{rule}={count}")).collect::<Vec<_>>().join(", ");
        eprintln!(
            "rust ratchets: {} violation(s) ({summary}; server block_on={}/{})\n\n{}",
            result.violations.len(),
            result.server_block_on_count,
            result.server_block_on_ceiling,
            format_ratchet_violations(&result.violations)
        );
        return Ok(1);
    }
    println!(
        "rust ratchets: {} files ok (server block_on={}/{})",
        result.files_scanned, result.server_block_on_count, result.server_block_on_ceiling
    );
    Ok(0)
}

#[cfg(test)]
mod tests {
    use std::fs;
    use std::path::PathBuf;
    use std::sync::atomic::{AtomicU64, Ordering};

    use super::*;

    static NEXT_TEMP: AtomicU64 = AtomicU64::new(1);

    struct TempDir(PathBuf);

    impl TempDir {
        fn new(prefix: &str) -> Self {
            let n = NEXT_TEMP.fetch_add(1, Ordering::Relaxed);
            let dir = std::env::temp_dir().join(format!("{prefix}-{}-{n}", std::process::id()));
            fs::create_dir_all(&dir).unwrap();
            Self(dir)
        }

        fn write(&self, rel: &str, content: &str) {
            let full = self.0.join(rel);
            if let Some(parent) = full.parent() {
                fs::create_dir_all(parent).unwrap();
            }
            fs::write(full, content).unwrap();
        }
    }

    impl Drop for TempDir {
        fn drop(&mut self) {
            let _ = fs::remove_dir_all(&self.0);
        }
    }

    fn sf(path: &str, text: &str) -> SourceFile {
        SourceFile {
            path: path.to_owned(),
            text: text.to_owned(),
        }
    }

    #[test]
    fn regression_no_tokio_io_in_gpui_task_flags_reactor_calls_a_gpui_executor_would_poll() {
        let bad = sf(
            "apps/mac/src/shell/x.rs",
            concat!(
                "fn a(cx: &mut Context<S>) {\n",
                "    cx.spawn(async move |this, cx| {\n",
                "        tokio::time::sleep(D).await;\n",
                "    }).detach();\n",
                "    cx.background_executor().spawn(async move {\n",
                "        tokio::process::Command::new(\"/usr/bin/open\").status().await\n",
                "    });\n",
                "    cx.background_spawn(async move { tokio::fs::read(p).await });\n",
                "}\n",
            ),
        );
        let tags: Vec<String> = audit_rust_ratchets(&[bad], None)
            .iter()
            .map(|v| format!("{}:{}", v.rule.as_str(), v.line))
            .collect();
        assert_eq!(
            tags,
            vec!["no-tokio-io-in-gpui-task:3", "no-tokio-io-in-gpui-task:6", "no-tokio-io-in-gpui-task:8"]
        );

        let good = sf(
            "apps/mac/src/shell/y.rs",
            concat!(
                "fn b(cx: &mut Context<S>) {\n",
                "    cx.spawn(async move |this, cx| {\n",
                "        cx.background_executor().timer(D).await;\n",
                "        vibevalley_kit::rt::on_runtime(async move { tokio::time::sleep(D).await }).await;\n",
                "        let h = vibevalley_kit::rt::current_or_global_handle().spawn(async move { tokio::fs::read(p).await });\n",
                "        let _ = h.await;\n",
                "    }).detach();\n",
                "    vibevalley_kit::rt::current_or_global_handle().spawn(async move { tokio::time::sleep(D).await });\n",
                "}\n",
                "#[cfg(test)]\nmod tests { fn t(cx: &mut Context<S>) { cx.spawn(async move |cx| { tokio::time::sleep(D).await; }); } }\n",
            ),
        );
        assert!(audit_rust_ratchets(&[good], None).is_empty());
    }

    #[test]
    fn no_pollster_forbids_cargo_and_rust_while_ignoring_comments_and_strings() {
        let files = vec![
            sf("crates/server/Cargo.toml", "[dependencies]\npollster = \"0.4\"\n"),
            sf("apps/mac/Cargo.toml", "[dependencies]\npollster.workspace = true\n"),
            sf("crates/kit/src/lib.rs", "pub fn run() { pollster::block_on(async {}); }\n"),
            sf(
                "apps/mac/src/shell/mod.rs",
                "#[cfg(test)]\nmod tests { fn t() { let _ = pollster::block_on(async { 1 }); } }\n",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-pollster@apps/mac/Cargo.toml:2",
                "no-pollster@apps/mac/src/shell/mod.rs:2",
                "no-pollster@crates/kit/src/lib.rs:1",
                "no-pollster@crates/server/Cargo.toml:2",
            ]
        );
        let formatted = format_ratchet_violations(&violations);
        assert!(formatted.contains("Fix:"));
        assert!(formatted.contains("See: docs/style/rust-async-concurrency.md"));

        let clean = vec![
            sf(
                "crates/server/Cargo.toml",
                "# Keep pollster out of dependencies.\n[dependencies]\ntokio = \"1\"\n",
            ),
            sf(
                "crates/server/src/lib.rs",
                "// Never call pollster::block_on.\nconst MSG: &str = \"pollster is banned\";\n",
            ),
        ];
        assert!(audit_rust_ratchets(&clean, None).is_empty());
    }

    #[test]
    fn no_thread_sleep_in_zeroed_zones_and_allows_documented_reason() {
        let files = vec![
            sf(
                "crates/server/tests/issue.rs",
                "fn wait() { std::thread::sleep(std::time::Duration::from_millis(10)); }\n",
            ),
            sf(
                "apps/mac/src/hosted/mod.rs",
                "use std::thread;\nfn pause() { thread::sleep(std::time::Duration::from_millis(5)); }\n",
            ),
            sf(
                "crates/cli/src/domains/work/issue.rs",
                "fn retry() { std::thread::sleep(std::time::Duration::from_secs(1)); }\n",
            ),
            sf(
                "crates/kit/src/rt.rs",
                "fn step() { std::thread::sleep(std::time::Duration::from_millis(1)); }\n",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-thread-sleep-in-zeroed-zones@apps/mac/src/hosted/mod.rs:2",
                "no-thread-sleep-in-zeroed-zones@crates/cli/src/domains/work/issue.rs:1",
                "no-thread-sleep-in-zeroed-zones@crates/kit/src/rt.rs:1",
                "no-thread-sleep-in-zeroed-zones@crates/server/tests/issue.rs:1",
            ]
        );
        let formatted = format_ratchet_violations(&violations);
        assert!(formatted.contains("tokio::time::advance"));

        let allowed = vec![
            sf(
                "apps/mac/src/speech_audio.rs",
                "// ratchet-allow: no-thread-sleep -- CoreAudio ring buffer drain waits for hardware callback\nstd::thread::sleep(std::time::Duration::from_millis(2));",
            ),
            sf(
                "crates/server/tests/watch.rs",
                "// ratchet-allow: no-thread-sleep\nstd::thread::sleep(std::time::Duration::from_millis(2));",
            ),
            sf(
                "crates/server/tests/clean.rs",
                "tokio::time::sleep(std::time::Duration::from_millis(2)).await;\n",
            ),
        ];
        let violations = audit_rust_ratchets(&allowed, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(tags, vec!["no-thread-sleep-in-zeroed-zones@crates/server/tests/watch.rs:2"]);
    }

    #[test]
    fn no_mac_rt_handle_allows_current_or_global_handle() {
        let files = vec![
            sf("apps/mac/src/island.rs", "fn spawn_bad() { vibevalley_kit::rt::handle().spawn(async {}); }\n"),
            sf(
                "apps/mac/src/hosted/remote.rs",
                "use vibevalley_kit::rt;\nfn spawn_bad2() { rt::handle().spawn(async {}); }\n",
            ),
            sf(
                "apps/mac/src/live_voice.rs",
                "fn spawn_ok() { vibevalley_kit::rt::current_or_global_handle().spawn(async {}); }\n",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec!["no-mac-rt-handle@apps/mac/src/hosted/remote.rs:2", "no-mac-rt-handle@apps/mac/src/island.rs:1",]
        );
        assert!(format_ratchet_violations(&violations).contains("Server::call_with_async"));
    }

    #[test]
    fn no_rich_sync_try_current_exempts_highlight_rs() {
        let files = vec![
            sf("crates/rich/src/code_block.rs", "if tokio::runtime::Handle::try_current().is_ok() {}\n"),
            sf(
                "crates/rich/src/mermaid.rs",
                "use tokio::runtime::Handle;\nlet ok = Handle::try_current().is_ok();\n",
            ),
            sf(
                "crates/rich/src/highlight.rs",
                "pub fn run_offloaded() { let _ = tokio::runtime::Handle::try_current(); }\n",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-rich-sync-try-current@crates/rich/src/code_block.rs:1",
                "no-rich-sync-try-current@crates/rich/src/mermaid.rs:2",
            ]
        );
        assert!(format_ratchet_violations(&violations).contains("crate::highlight::run_offloaded"));
    }

    #[test]
    fn no_raw_tcp_http_mock_and_connector_allowlist() {
        let files = vec![
            sf(
                "crates/server/tests/ai_mock.rs",
                "use std::net::TcpListener;\nfn mock() { let _ = TcpListener::bind(\"127.0.0.1:0\"); }\n",
            ),
            sf(
                "crates/server/tests/qualified_mock.rs",
                "fn mock() { let _ = std::net::TcpListener::bind(\"127.0.0.1:0\"); }\n",
            ),
            sf(
                "crates/server/tests/axum_good.rs",
                "use tokio::net::TcpListener;\nasync fn mock() { let _ = TcpListener::bind(\"127.0.0.1:0\").await; }",
            ),
            sf(
                "crates/server/tests/connector.rs",
                "use std::net::TcpListener;\nasync fn serve_http() { let _ = tokio::net::TcpListener::bind(\"127.0.0.1:0\").await; }\nfn serve_ws() { let l = TcpListener::bind(\"127.0.0.1:0\").unwrap(); let _ = tungstenite::accept(l.incoming().next().unwrap().unwrap()); }",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-raw-tcp-http-mock@crates/server/tests/ai_mock.rs:2",
                "no-raw-tcp-http-mock@crates/server/tests/qualified_mock.rs:1",
            ]
        );

        let extra_site = vec![sf(
            "crates/server/tests/connector.rs",
            "use std::net::TcpListener;\nfn serve_ws() { let _ = TcpListener::bind(\"127.0.0.1:0\"); let _ = tungstenite::accept; }\nfn serve_extra_http() { let _ = TcpListener::bind(\"127.0.0.1:0\"); }",
        )];
        let violations = audit_rust_ratchets(&extra_site, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-raw-tcp-http-mock@crates/server/tests/connector.rs:2",
                "no-raw-tcp-http-mock@crates/server/tests/connector.rs:3",
            ]
        );
    }

    #[test]
    fn block_on_ceiling_excludes_cfg_test() {
        assert_eq!(SERVER_BLOCK_ON_CEILING, 0);

        let files = vec![
            sf("crates/server/src/main.rs", "fn main() { vibevalley_kit::rt::block_on(async {}); }\n"),
            sf(
                "crates/server/src/db/mod.rs",
                "pub fn a() { vibevalley_kit::rt::block_on(async {}); }\npub fn b() { rt::block_on(async {}); }\n// rt::block_on(ignored_comment)\n#[cfg(test)]\nmod tests { fn c() { vibevalley_kit::rt::block_on(async {}); } }",
            ),
            sf("crates/server/src/transport/http/mod.rs", "#[cfg(test)]\nmod tests;\n"),
            sf(
                "crates/server/src/transport/http/tests.rs",
                "fn test_only() { vibevalley_kit::rt::block_on(async {}); }\n",
            ),
        ];

        assert!(audit_rust_ratchets(&files, Some(2)).is_empty());

        let violations = audit_rust_ratchets(&files, Some(1));
        assert_eq!(violations.len(), 1);
        assert_eq!(violations[0].rule, RustRatchetRule::NoBlockOnInAsyncServer);
        assert!(
            violations[0]
                .message
                .contains("2 non-test `rt::block_on(` call(s), exceeding shrink-only ceiling 1")
        );
        assert_eq!(
            violations[0].details,
            vec![
                "crates/server/src/db/mod.rs:1: pub fn a() { vibevalley_kit::rt::block_on(async {}); }",
                "crates/server/src/db/mod.rs:2: pub fn b() { rt::block_on(async {}); }",
            ]
        );
    }

    #[test]
    fn audits_workspace_ratchets_from_disk() {
        let dir = TempDir::new("vv-rust-ratchets");
        dir.write("crates/server/Cargo.toml", "[package]\nname = \"server\"\n");
        dir.write("crates/server/src/lib.rs", "pub fn ok() {}\n");
        dir.write(
            "crates/rich/src/highlight.rs",
            "pub fn run_offloaded() { let _ = tokio::runtime::Handle::try_current(); }\n",
        );
        dir.write("apps/mac/src/main.rs", "fn main() {}\n");

        let clean = audit_workspace_ratchets(&dir.0, None).unwrap();
        assert_eq!(clean.files_scanned, 4);
        assert_eq!(clean.server_block_on_count, 0);
        assert!(clean.violations.is_empty());

        dir.write("crates/rich/src/code_block.rs", "fn bad() { let _ = tokio::runtime::Handle::try_current(); }\n");
        let dirty = audit_workspace_ratchets(&dir.0, None).unwrap();
        assert_eq!(
            dirty.violations.iter().map(|v| v.rule).collect::<Vec<_>>(),
            vec![RustRatchetRule::NoRichSyncTryCurrent]
        );
    }

    #[test]
    fn spine_guardrails_reject_hub_event_bus_attach_slots_and_plural_stores() {
        let files = vec![
            sf("crates/server/src/app/hub/mod.rs", "pub struct Hub;\n"),
            sf("crates/server/src/app/mod.rs", "mod hub;\npub fn attach_custom(&self) {}\n"),
            sf("crates/server/src/work/issue/mod.rs", "use crate::app::hub::Hub;\npub fn bus(b: EventBus) {}\n"),
            sf(
                "crates/server/src/note/mod.rs",
                "pub struct NoteStore;\npub type Notes = NoteStore;\npub struct Sessions;\n",
            ),
            sf(
                "apps/mac/src/hosted/mod.rs",
                "fn ok(h: &Handle) { h.attach_clients(); remote.attach_headers(); }\nfn bad(app: &App) { app.attach_observer(); }\n",
            ),
            sf("crates/server/src/work/session/sessions.rs", "pub async fn attach_binding_async() {}\n"),
            sf(
                "crates/server/src/note/tests.rs",
                "pub struct Notes;\n// EventBus and app::hub in comments are ignored\n",
            ),
            sf(
                "crates/server/src/note/mod_with_cfg_test.rs",
                "#[cfg(test)]\nmod tests { pub struct Memories; }\n",
            ),
        ];

        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-attach-slot@apps/mac/src/hosted/mod.rs:2",
                "no-app-hub@crates/server/src/app/hub/mod.rs:1",
                "no-app-hub@crates/server/src/app/mod.rs:1",
                "no-attach-slot@crates/server/src/app/mod.rs:2",
                "singular-server-store-names@crates/server/src/note/mod.rs:2",
                "singular-server-store-names@crates/server/src/note/mod.rs:3",
                "singular-server-store-names@crates/server/src/note/tests.rs:1",
                "no-app-hub@crates/server/src/work/issue/mod.rs:1",
                "no-event-bus@crates/server/src/work/issue/mod.rs:2",
            ]
        );
    }

    #[test]
    fn singular_store_guardrail_ignores_cfg_test_external_submodules_and_comments() {
        let files = vec![
            sf("crates/server/src/note/mod.rs", "#[cfg(test)]\nmod tests;\n"),
            sf("crates/server/src/note/tests.rs", "pub struct Notes;\n"),
            sf(
                "crates/server/src/content/library.rs",
                "// struct Agents\nconst DOC: &str = \"struct Sessions; EventBus; app::hub; attach_mcp\";\npub struct LibraryStore;\n",
            ),
        ];
        assert!(audit_rust_ratchets(&files, None).is_empty());
    }

    #[test]
    fn zero_ceiling_kit_ratchets_reject_bespoke_locks_unbounded_caches_and_raw_interval_or_sink() {
        assert_eq!(SERVER_BESPOKE_KEY_LOCK_CEILING, 0);
        assert_eq!(SERVER_UNBOUNDED_CACHE_CEILING, 0);
        assert_eq!(SERVER_RAW_INTERVAL_OR_UNBOUNDED_SINK_CEILING, 0);

        let files = vec![
            sf(
                "crates/server/src/issue/board.rs",
                "struct Board { issue_locks: Mutex<HashMap<String, Weak<AsyncMutex<()>>>> }\n",
            ),
            sf("crates/oar/src/session.rs", "struct Pool { gates: Mutex<HashMap<String, Arc<Mutex<()>>>> }\n"),
            sf(
                "crates/machine/src/local.rs",
                "struct Local { locks: Mutex<HashMap<String, Arc<tokio::sync::Mutex<()>>>> }\n",
            ),
            sf(
                "crates/agent/src/runner.rs",
                "struct Runner { locks: Mutex<HashMap<String, Weak<Mutex<()>>>> }\n",
            ),
            sf(
                "crates/note/src/storage.rs",
                "struct Storage { preview_cache: RwLock<HashMap<String, usize>> }\n",
            ),
            sf(
                "crates/server/src/connector/feishu.rs",
                "async fn run() {\n    let mut p = tokio::time::interval(Duration::from_secs(5));\n    let (tx, rx) = mpsc::unbounded_channel::<String>();\n}\n",
            ),
            sf(
                "crates/server/src/issue/pull/poll.rs",
                "async fn poll() { let mut t = tokio::time::interval_at(now, dur); }\n#[cfg(test)]\nmod tests {\n    fn ok() { let _ = tokio::time::interval(dur); let _ = mpsc::unbounded_channel::<()>(); }\n}\n",
            ),
            sf(
                "crates/server/src/runtime/session/journal.rs",
                "struct Journal {\n    closed_next: Mutex<LruCache<String, i64>>,\n    locks: KeyLock<String>,\n}\nfn ok() { let _ = Ticker::periodic(dur); let _ = bounded_stream::<()>(cap, policy); }\n",
            ),
        ];
        let violations = audit_rust_ratchets(&files, None);
        let tags: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            tags,
            vec![
                "no-bespoke-key-lock@crates/agent/src/runner.rs:1",
                "no-bespoke-key-lock@crates/machine/src/local.rs:1",
                "no-bespoke-key-lock@crates/oar/src/session.rs:1",
                "no-bespoke-key-lock@crates/server/src/issue/board.rs:1",
                "no-unbounded-resident-cache@crates/note/src/storage.rs:1",
                "no-raw-interval-or-unbounded-sink@crates/server/src/connector/feishu.rs:2",
                "no-raw-interval-or-unbounded-sink@crates/server/src/connector/feishu.rs:3",
                "no-raw-interval-or-unbounded-sink@crates/server/src/issue/pull/poll.rs:1",
            ]
        );
        let formatted = format_ratchet_violations(&violations);
        assert!(formatted.contains("vibevalley_kit::sync::KeyLock<K>"));
        assert!(formatted.contains("vibevalley_kit::cache::{LruCache, TtlCache}"));
        assert!(formatted.contains("vibevalley_kit::task::Ticker and vibevalley_kit::queue::{KeyedLane, BoundedSink}"));
    }

    #[test]
    fn zero_trust_canary_negative_and_empty_scan() {
        let empty = TempDir::new("vv-ratchets-canary-empty");
        let empty_res = audit_workspace_ratchets(&empty.0, None).unwrap();
        assert_eq!(empty_res.files_scanned, 0);

        let dirty = TempDir::new("vv-ratchets-canary-dirty");
        dirty.write("crates/server/src/leak.rs", "pub fn leak() { rt::block_on(async {}); }\n");
        let dirty_res = audit_workspace_ratchets(&dirty.0, None).unwrap();
        assert_eq!(dirty_res.files_scanned, 1);
        assert_eq!(dirty_res.violations.len(), 1);
        assert_eq!(dirty_res.violations[0].rule, RustRatchetRule::NoBlockOnInAsyncServer);
        assert_eq!(run(&dirty.0), Ok(1));
    }

    #[test]
    fn flags_plaintext_secret_fields_and_allows_secret_wrapper() {
        let files = vec![SourceFile {
            path: "crates/server/src/sample_cfg.rs".into(),
            text: "\
pub struct Sample {
    pub deepseek_api_key: String,
    pub github_token: Option<String>,
    pub safe_api_key: Secret,
    pub safe_token: Option<Secret>,
    pub cache_key: String,
}
"
            .into(),
        }];
        let violations = audit_rust_ratchets(&files, None);
        let hits: Vec<String> = violations.iter().map(|v| format!("{}@{}:{}", v.rule.as_str(), v.file, v.line)).collect();
        assert_eq!(
            hits,
            vec![
                "no-plaintext-secret-field@crates/server/src/sample_cfg.rs:2",
                "no-plaintext-secret-field@crates/server/src/sample_cfg.rs:3",
            ]
        );
    }

    #[test]
    fn cjk_literal_scanner_ignores_comments_and_tests_and_counts_literals() {
        assert!(!line_has_cjk_in_string_literal("// 中文注释不算"));
        assert!(!line_has_cjk_in_string_literal("let x = \"english only\"; // 中文尾注释"));
        assert!(line_has_cjk_in_string_literal("let x = \"中文提示\";"));
    }

    #[test]
    fn mirror_enum_branch_scanner_matches_same_variant_cross_type_arms() {
        assert!(line_has_mirror_enum_branch("    ProviderScene::Orchestrator => Use::Orchestrator,"));
        assert!(line_has_mirror_enum_branch("    Oar::RunCommand => ToolAction::RunCommand,"));
        assert!(!line_has_mirror_enum_branch("    Foo::A => Foo::A,"));
        assert!(!line_has_mirror_enum_branch("    Foo::A => Bar::B,"));
        assert!(!line_has_mirror_enum_branch("    // Foo::A => Bar::A,"));
    }

    #[test]
    fn queue_lease_and_reconcile_ratchet_enforces_locked_until_and_registry() {
        let enums = sf(
            "crates/store-sql/src/db/enums.rs",
            "db_active_enum! { pub(crate) enum DbJobState { Pending = \"pending\", Claimed = \"claimed\", Done = \"done\", } }\n",
        );
        let bad_entity = sf(
            "crates/store-sql/src/db/entity/job_queue.rs",
            "#[sea_orm(table_name = \"job_queue\")]\npub struct Model { pub id: i64, pub state: DbJobState }\n",
        );
        let empty_reconcile = sf("crates/server/src/reconcile.rs", "pub const STARTUP_RECONCILERS: &[ReconcileEntry] = &[];\n");
        let violations = audit_rust_ratchets(&[enums.clone(), bad_entity, empty_reconcile], None);
        assert_eq!(violations.len(), 2);
        assert!(violations.iter().all(|v| v.rule == RustRatchetRule::QueueLeaseAndReconcile));

        let good_entity = sf(
            "crates/store-sql/src/db/entity/job_queue.rs",
            "#[sea_orm(table_name = \"job_queue\")]\npub struct Model { pub id: i64, pub state: DbJobState, pub locked_until: Option<i64> }\n",
        );
        let good_reconcile = sf(
            "crates/server/src/reconcile.rs",
            "pub const STARTUP_RECONCILERS: &[ReconcileEntry] = &[ReconcileEntry { table: \"job_queue\", run: |_| todo!() }];\n",
        );
        let ok = audit_rust_ratchets(&[enums, good_entity, good_reconcile], None);
        assert!(ok.is_empty(), "unexpected violations: {ok:?}");
    }

    #[test]
    fn enforces_no_raw_system_time_now_and_no_unbounded_command_output() {
        let dirty = vec![
            sf(
                "crates/server/src/issue/bad.rs",
                "pub fn f() { let _ = SystemTime::now(); let _ = tokio::process::Command::new(\"gh\").output(); }\n",
            ),
            sf(
                "crates/work/src/repo/bad.rs",
                "pub fn g() { let _ = SystemTime::now(); let _ = std::process::Command::new(\"git\").output(); }\n",
            ),
        ];
        let (_, violations) = run_ratchets(&dirty, 0);
        let rules: Vec<RustRatchetRule> = violations.iter().map(|v| v.rule).collect();
        assert_eq!(
            rules,
            vec![
                RustRatchetRule::NoRawSystemTimeNow,
                RustRatchetRule::NoUnboundedCommandOutput,
                RustRatchetRule::NoRawSystemTimeNow,
                RustRatchetRule::NoUnboundedCommandOutput,
            ]
        );
    }

    #[test]
    fn no_scattered_vibevalley_env_forbids_direct_std_env_var_outside_env_rs() {
        let files = vec![
            SourceFile {
                path: "crates/protocol/src/env.rs".into(),
                text: "pub fn ok() { let _ = std::env::var(\"VIBEVALLEY_PORT\"); }\n".into(),
            },
            SourceFile {
                path: "crates/server/src/good.rs".into(),
                text: "pub fn ok() { let _ = vibevalley_protocol::env::var(\"VIBEVALLEY_PORT\"); }\n".into(),
            },
            SourceFile {
                path: "crates/server/src/bad.rs".into(),
                text: "pub fn leak() { let _ = std::env::var(\"VIBEVALLEY_PORT\"); let _ = std::env::var(\"DEEPSEEK_API_KEY\"); }\n".into(),
            },
        ];
        let violations = audit_rust_ratchets(&files, None);
        assert_eq!(violations.len(), 1);
        assert_eq!(violations[0].rule, RustRatchetRule::NoScatteredVibeValleyEnv);
        assert_eq!(violations[0].file, "crates/server/src/bad.rs");
    }

    #[test]
    fn redundant_async_suffix_scanner_matches_async_fn_ending_in_async() {
        assert!(line_has_async_fn_async_suffix("    pub async fn send_frame_async(&self) {}"));
        assert!(line_has_async_fn_async_suffix("async fn run_async() {}"));
        assert!(!line_has_async_fn_async_suffix("    pub async fn send_frame(&self) {}"));
        assert!(!line_has_async_fn_async_suffix("    // pub async fn foo_async() {}"));
    }
}
