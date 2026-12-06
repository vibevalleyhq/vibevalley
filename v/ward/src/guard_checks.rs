//! Specialized `ward guard` checks: secret wrappers, GPUI/Tokio executor safety,
//! SQL entity/queue invariants, Rust<->TS SSOT, and third-party crate budgets.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;
use std::process::Command;

use crate::config::{CrateBudgetRule, EntityTableRule, QueueReconcileRule, SecretFieldRule, SsotRuleSet, WardLock};
use crate::guard::Violation;
use crate::index::{FileKind, IndexedFile};
use crate::scan::{LineIndex, any_glob_matches, is_ident_char, is_ident_start, strip_rust_comments_keep_strings};

pub(crate) fn check_secret_fields(files: &[IndexedFile], rule: &SecretFieldRule) -> Vec<Violation> {
    let mut out = Vec::new();
    for file in files {
        if file.kind != FileKind::Rust || file.is_test_file || !any_glob_matches(&rule.in_globs, &file.path) {
            continue;
        }
        for (i, line) in file.prod_code.lines().enumerate() {
            let t = line.trim();
            if t.is_empty() || t.starts_with("fn ") || t.starts_with("pub fn ") || t.starts_with("let ") {
                continue;
            }
            let Some(rest) = t
                .strip_prefix("pub(crate) ")
                .or_else(|| t.strip_prefix("pub(super) "))
                .or_else(|| t.strip_prefix("pub "))
            else {
                continue;
            };
            let Some((name, ty_part)) = rest.split_once(':') else { continue };
            let name = name.trim();
            if name.is_empty() || !name.bytes().all(is_ident_char) || !is_ident_start(name.as_bytes()[0]) {
                continue;
            }
            let matches_suffix = rule.suffixes.iter().any(|s| name == s || name.ends_with(&format!("_{s}")));
            if !matches_suffix {
                continue;
            }
            let ty = ty_part.trim().trim_end_matches(',').trim();
            if rule.forbid_types.iter().any(|ft| ft == ty) {
                out.push(Violation {
                    rule: "no-plaintext-secret-field".to_owned(),
                    file: file.path.clone(),
                    line: i + 1,
                    message: format!("plaintext credential field `{name}: {ty}`"),
                    fix: rule.fix.clone(),
                });
            }
        }
    }
    out
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum ExecutorSpawnKind {
    Gpui,
    Tokio,
}

fn classify_spawn_calls(code: &str) -> Vec<(ExecutorSpawnKind, usize, usize)> {
    let bytes = code.as_bytes();
    let mut calls = Vec::new();
    for (callee, default_kind) in [
        ("background_spawn", Some(ExecutorSpawnKind::Gpui)),
        ("on_runtime", Some(ExecutorSpawnKind::Tokio)),
        ("spawn_blocking", Some(ExecutorSpawnKind::Tokio)),
        ("spawn", None),
    ] {
        let mut cursor = 0usize;
        while let Some(rel) = code[cursor..].find(callee) {
            let start = cursor + rel;
            let end = start + callee.len();
            cursor = end;
            let wb_before = start == 0 || !is_ident_char(bytes[start - 1]);
            let wb_after = end >= bytes.len() || !is_ident_char(bytes[end]);
            if !wb_before || !wb_after {
                continue;
            }
            let mut open = end;
            while open < bytes.len() && bytes[open].is_ascii_whitespace() {
                open += 1;
            }
            if bytes.get(open) != Some(&b'(') {
                continue;
            }
            let mut depth = 0usize;
            let mut close_opt = None;
            for (i, &b) in bytes.iter().enumerate().skip(open) {
                if b == b'(' {
                    depth += 1;
                } else if b == b')' {
                    depth = depth.saturating_sub(1);
                    if depth == 0 {
                        close_opt = Some(i);
                        break;
                    }
                }
            }
            let Some(close) = close_opt else { continue };
            let kind = match default_kind {
                Some(k) => k,
                None => {
                    let receiver = code[..start].trim_end();
                    let Some(receiver) = receiver.strip_suffix('.') else { continue };
                    let arg = code[open + 1..close].trim_start();
                    let gpui_closure = arg.starts_with("async move |") || arg.starts_with("async |") || arg.starts_with("cx,");
                    if receiver.trim_end().ends_with("background_executor()") || receiver.trim_end().ends_with("foreground_executor()") || gpui_closure {
                        ExecutorSpawnKind::Gpui
                    } else {
                        ExecutorSpawnKind::Tokio
                    }
                }
            };
            calls.push((kind, open + 1, close));
        }
    }
    calls
}

pub fn check_gpui_tokio_io_in_code(file_path: &str, raw: &str, prod_code: &str) -> Vec<Violation> {
    const REACTOR_CALLS: &[&str] = &[
        "tokio::net::",
        "tokio::fs::",
        "tokio::process::",
        "tokio::time::sleep",
        "tokio::time::timeout",
        "tokio::time::interval",
        "reqwest::",
        "tokio_tungstenite::",
        "connect_async(",
    ];
    if !REACTOR_CALLS.iter().any(|s| prod_code.contains(s)) {
        return Vec::new();
    }
    let idx = LineIndex::new(raw);
    let bytes = prod_code.as_bytes();
    let calls = classify_spawn_calls(prod_code);
    let tokio_spans: Vec<(usize, usize)> = calls.iter().filter(|(k, ..)| *k == ExecutorSpawnKind::Tokio).map(|&(_, a, b)| (a, b)).collect();
    let mut seen_line = BTreeSet::new();
    let mut out = Vec::new();
    for &(_, from, to) in calls.iter().filter(|(k, ..)| *k == ExecutorSpawnKind::Gpui) {
        for call in REACTOR_CALLS {
            let mut cursor = from;
            while let Some(rel) = prod_code[cursor..to].find(call) {
                let at = cursor + rel;
                cursor = at + call.len();
                if at > 0 && is_ident_char(bytes[at - 1]) {
                    continue;
                }
                if tokio_spans.iter().any(|&(a, b)| a > from && a <= at && at < b) {
                    continue;
                }
                let line = idx.line_at(at);
                if !seen_line.insert(line) {
                    continue;
                }
                out.push(Violation {
                    rule: "no-tokio-io-in-gpui-task".to_owned(),
                    file: file_path.to_owned(),
                    line,
                    message: format!("GPUI executor task polls Tokio reactor call `{call}` directly ({})", idx.snippet_at(line)),
                    fix: "Wrap the Tokio-bound part in `on_runtime(..)` or spawn it onto the shared Tokio runtime handle.".to_owned(),
                });
            }
        }
    }
    out.sort_by_key(|v| v.line);
    out
}

pub(crate) fn check_gpui_tokio_io(files: &[IndexedFile], globs: &[String]) -> Vec<Violation> {
    let mut out = Vec::new();
    for f in files {
        if f.kind == FileKind::Rust && !f.is_test_file && any_glob_matches(globs, &f.path) {
            out.extend(check_gpui_tokio_io_in_code(&f.path, &f.raw, &f.prod_code));
        }
    }
    out
}

fn extract_sql_tables(raw: &str, macro_name: &str) -> Vec<(usize, String)> {
    let stripped = strip_rust_comments_keep_strings(raw);
    let idx = LineIndex::new(raw);
    let needle = format!("{macro_name}!");
    let mut found = Vec::new();
    let mut cur = 0usize;
    while let Some(rel) = stripped[cur..].find(&needle) {
        let start = cur + rel;
        cur = start + needle.len();
        let tail = stripped[cur..].trim_start();
        if let Some(body) = tail.strip_prefix('{').or_else(|| tail.strip_prefix('('))
            && let Some(po) = body.find('(')
            && let Some(pc) = body[po + 1..].find(')')
            && let Some(inner) = body[po + 1..po + 1 + pc].trim().strip_prefix('"').and_then(|s| s.strip_suffix('"'))
        {
            found.push((idx.line_at(start), inner.to_owned()));
        }
    }
    found
}

pub(crate) fn check_entity_tables(files: &[IndexedFile], rule: &EntityTableRule) -> Vec<Violation> {
    let prefix = format!("{}/", rule.dir.trim_end_matches('/'));
    let mut out = Vec::new();
    for f in files {
        let Some(rel) = f.path.strip_prefix(&prefix) else { continue };
        if rel.contains('/') || !rel.ends_with(".rs") || rel == "mod.rs" {
            continue;
        }
        let stem = rel.trim_end_matches(".rs");
        let tables = extract_sql_tables(&f.raw, &rule.macro_name);
        if tables.len() != 1 || tables[0].1 != stem {
            out.push(Violation {
                rule: "one-table-one-entity-file".to_owned(),
                file: f.path.clone(),
                line: tables.first().map_or(1, |t| t.0),
                message: format!("entity file `{}` must declare exactly one `{}` for `{stem}`", f.path, rule.macro_name),
                fix: format!("Keep a 1:1 mapping between `{}` and table `{stem}`.", f.path),
            });
        }
    }
    out
}

pub(crate) fn check_queue_reconcile(files: &[IndexedFile], qr: &QueueReconcileRule) -> Vec<Violation> {
    let Some(enums_f) = files.iter().find(|f| f.path == qr.enums_file) else {
        return Vec::new();
    };
    let mut in_flight_enums = BTreeSet::new();
    let mut cur_enum: Option<String> = None;
    for line in enums_f.raw.lines() {
        let t = line.trim();
        if let Some(pos) = t.find("enum ") {
            let name: String = t[pos + 5..].chars().take_while(|c| c.is_ascii_alphanumeric() || *c == '_').collect();
            if !name.is_empty() {
                cur_enum = Some(name);
            }
        }
        if (t.contains("= \"claimed\"") || t.contains("= \"processing\""))
            && let Some(ref e) = cur_enum
        {
            in_flight_enums.insert(e.clone());
        }
        if t == "}" {
            cur_enum = None;
        }
    }

    let mut registered = BTreeSet::new();
    if let Some(rec_f) = files.iter().find(|f| f.path == qr.reconcile_file) {
        let mut rest = rec_f.raw.as_str();
        while let Some(pos) = rest.find("table:") {
            rest = &rest[pos + 6..];
            if let Some(inner) = rest.trim_start().strip_prefix('"')
                && let Some(end) = inner.find('"')
            {
                registered.insert(inner[..end].to_owned());
                rest = &inner[end + 1..];
            }
        }
    }

    let mut out = Vec::new();
    let ent_prefix = format!("{}/", qr.entity_dir.trim_end_matches('/'));
    for f in files {
        if !f.path.starts_with(&ent_prefix) || !f.path.ends_with(".rs") || f.path.ends_with("/mod.rs") {
            continue;
        }
        if !in_flight_enums.iter().any(|e| f.raw.contains(e.as_str())) {
            continue;
        }
        let Some((_, table)) = extract_sql_tables(&f.raw, "sql_table").into_iter().next() else {
            continue;
        };
        if !f.raw.contains("pub locked_until:") {
            out.push(Violation {
                rule: "queue-lease-and-reconcile".to_owned(),
                file: f.path.clone(),
                line: 1,
                message: format!("in-flight queue table `{table}` is missing `locked_until` lease column"),
                fix: format!("Add `pub locked_until: Option<i64>` to `{table}`."),
            });
        }
        if !registered.contains(&table) {
            out.push(Violation {
                rule: "queue-lease-and-reconcile".to_owned(),
                file: qr.reconcile_file.clone(),
                line: 1,
                message: format!("in-flight queue table `{table}` is not registered in STARTUP_RECONCILERS"),
                fix: format!("Register `{table}` in `{}`.", qr.reconcile_file),
            });
        }
    }
    if let Some(app_f) = files.iter().find(|f| f.path == qr.app_file)
        && !app_f.raw.contains("run_startup_reconciliation")
    {
        out.push(Violation {
            rule: "queue-lease-and-reconcile".to_owned(),
            file: app_f.path.clone(),
            line: 1,
            message: "`create_app` must invoke `run_startup_reconciliation` on boot".to_owned(),
            fix: "Call `run_startup_reconciliation` during server startup.".to_owned(),
        });
    }
    out
}

pub(crate) fn check_ssot(files: &[IndexedFile], ssot: &SsotRuleSet) -> Vec<Violation> {
    let mut out = Vec::new();

    // 1. host-dto-bypass
    let host_prefix = format!("{}/", ssot.host_dto_dir.trim_end_matches('/'));
    let allow: BTreeSet<(&str, &str)> = ssot.host_dto_allowlist.iter().map(|[f, s]| (f.as_str(), s.as_str())).collect();
    for f in files {
        if f.kind != FileKind::Rust || f.is_test_file || !f.path.starts_with(&host_prefix) {
            continue;
        }
        let Ok(ast) = syn::parse_file(&f.prod_code) else { continue };
        let idx = LineIndex::new(&f.raw);
        for item in ast.items {
            let (attrs, name) = match item {
                syn::Item::Struct(s) => (s.attrs, s.ident.to_string()),
                syn::Item::Enum(e) => (e.attrs, e.ident.to_string()),
                _ => continue,
            };
            let has_serde = attrs.iter().any(|a| {
                a.path().is_ident("derive")
                    && a.meta.require_list().is_ok_and(|l| {
                        let s = l.tokens.to_string();
                        s.contains("Serialize") || s.contains("Deserialize")
                    })
            });
            if has_serde && !allow.contains(&(f.path.as_str(), name.as_str())) {
                let line = f.prod_code.find(&name).map_or(1, |o| idx.line_at(o));
                out.push(Violation {
                    rule: "ssot-host-dto-bypass".to_owned(),
                    file: f.path.clone(),
                    line,
                    message: format!("`{name}` derives Serialize/Deserialize in `{}` outside protocol crate", f.path),
                    fix: "Define shared IPC/Bridge DTOs in `crates/protocol/src/contract/`.".to_owned(),
                });
            }
        }
    }

    // 2. doc-blocks-loop
    let allow_blocks: BTreeSet<&str> = ssot.doc_blocks_allowlist.iter().map(String::as_str).collect();
    for f in files {
        if f.is_test_file || f.is_generated || allow_blocks.contains(f.path.as_str()) {
            continue;
        }
        if f.kind == FileKind::Rust && any_glob_matches(&ssot.doc_blocks_rust_dirs, &f.path) {
            for (i, line) in f.prod_code.lines().enumerate() {
                let t = line.trim();
                if t.starts_with("for ") && t.contains(" in ") && t.contains(".blocks") {
                    out.push(Violation {
                        rule: "ssot-doc-blocks-loop".to_owned(),
                        file: f.path.clone(),
                        line: i + 1,
                        message: "top-level `.blocks` loop skips nested recursive blocks".to_owned(),
                        fix: "Use canonical recursive `visit_blocks` / `visit_blocks_mut` visitor.".to_owned(),
                    });
                }
            }
        } else if f.kind == FileKind::Ts && any_glob_matches(&ssot.doc_blocks_ts_dirs, &f.path) {
            for (i, line) in f.no_comments.lines().enumerate() {
                let t = line.trim();
                if t.starts_with("for ") && t.contains(" of ") && t.contains(".blocks") {
                    out.push(Violation {
                        rule: "ssot-doc-blocks-loop".to_owned(),
                        file: f.path.clone(),
                        line: i + 1,
                        message: "top-level `.blocks` loop skips nested recursive blocks".to_owned(),
                        fix: "Use `{ walkBlocks, mapBlocks }` from `docBlocks`.".to_owned(),
                    });
                }
            }
        }
    }

    out
}

pub(crate) fn check_cargo_tree_budget(root: &Path, cb: &CrateBudgetRule, lock: &WardLock) -> (Vec<Violation>, usize, usize) {
    let out = Command::new("cargo")
        .args([
            "tree",
            "--workspace",
            "--locked",
            "-e",
            "normal,build",
            "--target",
            &cb.target,
            "--prefix",
            "none",
            "--format",
            "{p}",
        ])
        .current_dir(root)
        .output();
    let Ok(out) = out else {
        return (Vec::new(), 0, 0);
    };
    if !out.status.success() {
        return (Vec::new(), 0, 0);
    }
    let text = String::from_utf8_lossy(&out.stdout);
    let mut crates: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
    for line in text.lines() {
        let line = line.trim().trim_end_matches(" (*)").trim_end_matches(" (proc-macro)");
        let mut parts = line.splitn(3, ' ');
        let (Some(name), Some(ver)) = (parts.next(), parts.next()) else { continue };
        if parts.next().is_some_and(|r| r.starts_with("(/")) || !ver.starts_with('v') {
            continue;
        }
        crates.entry(name.to_owned()).or_default().insert(ver.to_owned());
    }
    let total: usize = crates.values().map(BTreeSet::len).sum();
    let dups = crates.values().filter(|v| v.len() > 1).count();
    let mut viols = Vec::new();
    if let Some(&max_total) = lock.ratchets.get(&cb.lock_total_key)
        && total > max_total
    {
        viols.push(Violation {
            rule: "crate-budget-total".to_owned(),
            file: "Cargo.lock".to_owned(),
            line: 1,
            message: format!("third-party crate count {total} exceeds ward.lock ceiling {max_total}"),
            fix: "Drop redundant dependencies or disable default features.".to_owned(),
        });
    }
    if let Some(&max_dup) = lock.ratchets.get(&cb.lock_dup_key)
        && dups > max_dup
    {
        viols.push(Violation {
            rule: "crate-budget-duplicates".to_owned(),
            file: "Cargo.lock".to_owned(),
            line: 1,
            message: format!("duplicate crate count {dups} exceeds ward.lock ceiling {max_dup}"),
            fix: "Align duplicate crate versions with `cargo tree -d`.".to_owned(),
        });
    }
    (viols, total, dups)
}
