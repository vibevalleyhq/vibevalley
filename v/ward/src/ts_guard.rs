//! Native Rust TypeScript/TSX & JSX guard rules (`[guard.ts_rules]`),
//! replacing JS-side N-API AST linting and UI token scripts in a single multi-core pass.

use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::path::Path;

use crate::config::TsRulesConfig;
use crate::guard::Violation;
use crate::index::{FileKind, IndexedFile};
use crate::scan::{LineIndex, any_glob_matches, is_ident_char, normalize_rel_path, par_map};

pub fn run_ts_rules(root: &Path, files: &[IndexedFile], cfg: &TsRulesConfig) -> Vec<Violation> {
    let zh_catalogs = load_zh_catalogs(root, cfg.locales_zh_dir.as_deref());
    let package_roots = collect_package_roots(files);

    let ts_files: Vec<&IndexedFile> = files.iter().filter(|f| f.kind == FileKind::Ts).collect();
    par_map(&ts_files, 16, |file| {
        let mut out = Vec::new();
        let idx = LineIndex::new(&file.raw);

        check_comment_dividers(file, &mut out);

        if any_glob_matches(&cfg.cjk_in, &file.path) && !any_glob_matches(&cfg.cjk_exclude, &file.path) {
            check_ts_cjk_literals(file, &idx, &zh_catalogs, &mut out);
        }

        if any_glob_matches(&cfg.style_attrs_in, &file.path) && !any_glob_matches(&cfg.style_attrs_exclude, &file.path) {
            check_jsx_style_attrs(file, &idx, &mut out);
        }

        if !file.is_generated {
            check_cross_package_imports(file, &idx, &package_roots, &mut out);
            check_subpackage_base_layer(file, &idx, &mut out);
        }

        if let Some(ref ui_root) = cfg.ui_root
            && file.path.starts_with(ui_root.as_str())
            && !file.is_test_file
            && !file.is_generated
        {
            check_ui_layer_imports(file, ui_root, &idx, &mut out);
        }

        if any_glob_matches(&cfg.no_react_isms_in, &file.path) && !file.is_test_file && !file.is_generated {
            check_no_react_isms(file, &idx, &mut out);
        }

        if any_glob_matches(&cfg.no_test_sleep_in, &file.path) {
            check_no_test_sleep(file, &idx, &mut out);
        }

        if any_glob_matches(&cfg.no_cargo_spawn_in, &file.path) && !any_glob_matches(&cfg.no_cargo_spawn_exclude, &file.path) {
            check_no_cargo_spawn(file, &idx, &mut out);
        }

        if any_glob_matches(&cfg.child_process_forbid_in, &file.path) && !any_glob_matches(&cfg.child_process_exclude, &file.path) {
            check_no_child_process(file, &idx, &mut out);
        }

        if any_glob_matches(&cfg.ui_tokens_in, &file.path) && !any_glob_matches(&cfg.ui_tokens_exclude, &file.path) && !file.is_test_file && !file.is_generated
        {
            check_ui_raw_colors(file, &idx, &mut out);
        }

        out
    })
    .into_iter()
    .flatten()
    .collect()
}

fn load_zh_catalogs(root: &Path, dir: Option<&str>) -> BTreeSet<String> {
    let Some(rel) = dir else {
        return BTreeSet::new();
    };
    let Ok(entries) = fs::read_dir(root.join(rel)) else {
        return BTreeSet::new();
    };
    entries
        .flatten()
        .filter_map(|e| {
            let name = e.file_name().to_string_lossy().into_owned();
            name.strip_suffix(".json").map(str::to_owned)
        })
        .collect()
}

fn catalog_of_path(path: &str, zh_catalogs: &BTreeSet<String>) -> String {
    if path.contains("apps/mac/ui/workspace/") {
        return "web.shell".to_owned();
    }
    let Some(rest) = path.strip_prefix("apps/mac/ui/") else {
        return "shared".to_owned();
    };
    let parts: Vec<&str> = rest.split('/').collect();
    if parts.len() < 2 {
        return "web".to_owned();
    }
    let sub = &parts[1..parts.len() - 1];
    let mut folders: Vec<&str> = match parts[0] {
        "design" => std::iter::once("ui").chain(sub.iter().copied()).collect(),
        "features" | "infra" => sub.to_vec(),
        "farm" => std::iter::once("farm").chain(sub.iter().copied()).collect(),
        _ => Vec::new(),
    };
    while !folders.is_empty() {
        let cand = format!("web.{}", folders.join("."));
        if zh_catalogs.contains(&cand) {
            return cand;
        }
        folders.pop();
    }
    "web".to_owned()
}

fn check_comment_dividers(file: &IndexedFile, out: &mut Vec<Violation>) {
    if file.is_generated {
        return;
    }
    for (idx, line) in file.raw.lines().enumerate() {
        let t = line.trim();
        let body = if let Some(r) = t.strip_prefix("//") {
            r.trim()
        } else if let Some(r) = t.strip_prefix("/*").and_then(|s| s.strip_suffix("*/")) {
            r.trim()
        } else {
            continue;
        };
        let dash_run = body.chars().take_while(|&c| matches!(c, '─' | '━' | '═' | '-' | '=')).count();
        if dash_run >= 4 || body.starts_with("── ") {
            out.push(Violation {
                rule: "ts-no-comment-divider".to_owned(),
                file: file.path.clone(),
                line: idx + 1,
                message: format!("decorative comment divider banner `{t}`"),
                fix: "Delete the banner comment or split into focused modules.".to_owned(),
            });
        }
    }
}

fn is_han_or_cjk_punct(c: char) -> bool {
    ('\u{4E00}'..='\u{9FFF}').contains(&c)
        || matches!(
            c,
            '、' | '，' | '。' | '：' | '；' | '（' | '）' | '！' | '？' | '「' | '」' | '【' | '】' | '〔' | '〕'
        )
}

fn check_ts_cjk_literals(file: &IndexedFile, idx: &LineIndex<'_>, zh_catalogs: &BTreeSet<String>, out: &mut Vec<Violation>) {
    let code = &file.no_comments;
    let bytes = code.as_bytes();
    let mut i = 0usize;
    let mut seen_line = BTreeSet::new();
    while i < bytes.len() {
        let b = bytes[i];
        if b == b'"' || b == b'\'' || b == b'`' {
            let q = b;
            let start = i;
            i += 1;
            let mut has_cjk = false;
            while i < bytes.len() {
                if bytes[i] == b'\\' {
                    i = (i + 2).min(bytes.len());
                    continue;
                }
                let ch = code[i..].chars().next().unwrap_or(' ');
                i += ch.len_utf8();
                if ch == q as char {
                    break;
                }
                if is_han_or_cjk_punct(ch) {
                    has_cjk = true;
                }
            }
            if has_cjk {
                let line = idx.line_at(start);
                if seen_line.insert(line) {
                    let cat = catalog_of_path(&file.path, zh_catalogs);
                    out.push(Violation {
                        rule: "ts-no-cjk-literal".to_owned(),
                        file: file.path.clone(),
                        line,
                        message: format!("untranslated CJK literal in shipped TS/TSX ({})", idx.snippet_at(line)),
                        fix: format!("Move user-facing copy to `{cat}.json` in locales and read via `t(\"{cat}.<key>\")`."),
                    });
                }
            }
            continue;
        }
        let ch = code[i..].chars().next().unwrap_or(' ');
        if is_han_or_cjk_punct(ch) {
            let line = idx.line_at(i);
            let snippet = idx.snippet_at(line);
            let is_regex_line =
                snippet.contains("/u") || snippet.contains("/iu") || snippet.contains("/gu") || snippet.contains("/mu") || snippet.contains("RegExp");
            if !is_regex_line && seen_line.insert(line) {
                let cat = catalog_of_path(&file.path, zh_catalogs);
                out.push(Violation {
                    rule: "ts-no-cjk-literal".to_owned(),
                    file: file.path.clone(),
                    line,
                    message: format!("untranslated CJK text in JSX ({snippet})"),
                    fix: format!("Move user-facing copy to `{cat}.json` in locales and read via `t(\"{cat}.<key>\")`."),
                });
            }
        }
        i += ch.len_utf8();
    }
}

fn check_jsx_style_attrs(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    if !file.path.ends_with(".tsx") {
        return;
    }
    for (line_idx, line) in file.no_comments.lines().enumerate() {
        if line.contains("className=") || line.contains("classList=") {
            out.push(Violation {
                rule: "ts-style-attrs".to_owned(),
                file: file.path.clone(),
                line: line_idx + 1,
                message: "JSX uses `className` or `classList` instead of `class`".to_owned(),
                fix: "Use `class=...` with Tailwind utility classes.".to_owned(),
            });
        }
    }
}

fn collect_package_roots(files: &[IndexedFile]) -> BTreeMap<String, String> {
    let mut roots = BTreeMap::new();
    for f in files {
        if f.path.ends_with("/package.json") {
            let dir = f.path.strip_suffix("/package.json").unwrap_or("").to_owned();
            if let Ok(v) = serde_json::from_str::<serde_json::Value>(&f.raw)
                && let Some(name) = v.get("name").and_then(serde_json::Value::as_str)
            {
                roots.insert(dir, name.to_owned());
            }
        }
    }
    roots
}

fn owner_package<'a>(path: &str, roots: &'a BTreeMap<String, String>) -> Option<(&'a str, &'a str)> {
    roots
        .iter()
        .filter(|(dir, _)| path.starts_with(dir.as_str()) && path.as_bytes().get(dir.len()) == Some(&b'/'))
        .max_by_key(|(dir, _)| dir.len())
        .map(|(d, n)| (d.as_str(), n.as_str()))
}

pub fn extract_ts_import_specifiers(no_comments: &str) -> Vec<(usize, String)> {
    let mut out = Vec::new();
    for (line_idx, line) in no_comments.lines().enumerate() {
        let t = line.trim();
        let is_imp = t.starts_with("import ") || t.starts_with("export ");
        if !is_imp {
            continue;
        }
        if let Some(from_pos) = t.rfind(" from ") {
            let after = t[from_pos + 6..].trim().trim_end_matches(';').trim();
            if after.len() >= 2 && ((after.starts_with('"') && after.ends_with('"')) || (after.starts_with('\'') && after.ends_with('\''))) {
                out.push((line_idx + 1, after[1..after.len() - 1].to_owned()));
            }
        }
    }
    out
}

fn check_cross_package_imports(file: &IndexedFile, _idx: &LineIndex<'_>, roots: &BTreeMap<String, String>, out: &mut Vec<Violation>) {
    let Some((from_dir, _)) = owner_package(&file.path, roots) else {
        return;
    };
    let file_dir = file.path.rfind('/').map_or("", |i| &file.path[..i]);
    for (line, spec) in extract_ts_import_specifiers(&file.no_comments) {
        if !spec.starts_with('.') {
            continue;
        }
        let resolved = normalize_rel_path(&format!("{file_dir}/{spec}"));
        if resolved.starts_with("assets/") {
            continue;
        }
        if let Some((to_dir, to_name)) = owner_package(&resolved, roots)
            && to_dir != from_dir
        {
            out.push(Violation {
                rule: "ts-no-cross-package-path".to_owned(),
                file: file.path.clone(),
                line,
                message: format!("relative import `{spec}` reaches across package boundary into `{to_name}`"),
                fix: format!("Import via workspace package name `{to_name}` instead of a relative path."),
            });
        }
    }
}

fn check_subpackage_base_layer(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    if !file.path.contains("/src/base/") {
        return;
    }
    let file_dir = file.path.rfind('/').map_or("", |i| &file.path[..i]);
    for (line, spec) in extract_ts_import_specifiers(&file.no_comments) {
        if matches!(
            spec.as_str(),
            "node:fs" | "node:fs/promises" | "node:child_process" | "node:net" | "node:http" | "node:https"
        ) {
            out.push(Violation {
                rule: "ts-subpackage-layers".to_owned(),
                file: file.path.clone(),
                line,
                message: format!("pure `src/base/` module imports host IO module `{spec}`"),
                fix: "Keep `src/base/` pure and pass IO results in from `infra/` or `scripts/`.".to_owned(),
            });
        }
        if spec.starts_with('.') {
            let resolved = normalize_rel_path(&format!("{file_dir}/{spec}"));
            if ["/infra/", "/ui/", "/state/", "/features/", "/sections/"]
                .iter()
                .any(|seg| resolved.contains(seg))
            {
                out.push(Violation {
                    rule: "ts-subpackage-layers".to_owned(),
                    file: file.path.clone(),
                    line,
                    message: format!("`src/base/` imports higher subpackage layer `{spec}`"),
                    fix: "Keep `src/base/` as a zero-upward-dependency leaf layer.".to_owned(),
                });
            }
        }
    }
}

fn ui_layer_rank(layer: &str) -> Option<u8> {
    match layer {
        "infra" => Some(0),
        "design" => Some(1),
        "features" => Some(2),
        "app" | "farm" | "workspace" => Some(3),
        _ => None,
    }
}

fn check_ui_layer_imports(file: &IndexedFile, ui_root: &str, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    let prefix = format!("{}/", ui_root.trim_end_matches('/'));
    let Some(rel) = file.path.strip_prefix(&prefix) else {
        return;
    };
    let Some((from_layer, _)) = rel.split_once('/') else {
        return;
    };
    let Some(from_rank) = ui_layer_rank(from_layer) else {
        return;
    };
    let file_dir = file.path.rfind('/').map_or("", |i| &file.path[..i]);
    for (line, spec) in extract_ts_import_specifiers(&file.no_comments) {
        let resolved = if let Some(sub) = spec.strip_prefix("#/") {
            format!("{prefix}{sub}")
        } else if spec.starts_with('.') {
            normalize_rel_path(&format!("{file_dir}/{spec}"))
        } else {
            continue;
        };
        let Some(target_rel) = resolved.strip_prefix(&prefix) else {
            continue;
        };
        let to_layer = target_rel.split('/').next().unwrap_or("");
        let Some(to_rank) = ui_layer_rank(to_layer) else {
            continue;
        };
        if to_rank > from_rank {
            out.push(Violation {
                rule: "ts-ui-layer-boundaries".to_owned(),
                file: file.path.clone(),
                line,
                message: format!("UI layer `{from_layer}` imports upward from `{to_layer}` (`{spec}`)"),
                fix: "Respect UI flow `infra -> design -> features -> (app | farm | workspace)`.".to_owned(),
            });
        }
    }
}

fn check_no_react_isms(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    if !file.path.ends_with(".tsx") {
        return;
    }
    for (line_idx, line) in file.no_comments.lines().enumerate() {
        for hook in ["useState(", "useEffect(", "useMemo(", "useCallback(", "useRef("] {
            if let Some(pos) = line.find(hook) {
                let before_ok = pos == 0 || !is_ident_char(line.as_bytes()[pos - 1]);
                if before_ok {
                    out.push(Violation {
                        rule: "ts-nsh-no-react-isms".to_owned(),
                        file: file.path.clone(),
                        line: line_idx + 1,
                        message: format!("React hook `{}` used inside fine-grained reactive TSX", hook.trim_end_matches('(')),
                        fix: "Use nsh/Solid signals (`signal`, `computed`, `effect`) instead of React hooks.".to_owned(),
                    });
                }
            }
        }
    }
}

fn check_no_test_sleep(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    for (line_idx, line) in file.no_comments.lines().enumerate() {
        if line.contains("waitForTimeout(") || line.contains("node:timers/promises") {
            out.push(Violation {
                rule: "ts-no-test-sleep".to_owned(),
                file: file.path.clone(),
                line: line_idx + 1,
                message: "wall-clock sleep inside unit/UI test".to_owned(),
                fix: "Wait on deterministic conditions (`until(...)`) or advance virtual timers.".to_owned(),
            });
        }
    }
}

fn check_no_cargo_spawn(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    for (line_idx, line) in file.no_comments.lines().enumerate() {
        if (line.contains("spawnSync(") || line.contains("execFileSync(") || line.contains("spawn(")) && line.contains("\"cargo\"") {
            out.push(Violation {
                rule: "ts-no-cargo-spawn".to_owned(),
                file: file.path.clone(),
                line: line_idx + 1,
                message: "script spawns `cargo` directly instead of delegating to `ward tend` / `just`".to_owned(),
                fix: "Declare Cargo builds in `ward.toml` / `justfile` so a single Cargo lock token governs concurrency.".to_owned(),
            });
        }
    }
}

fn check_no_child_process(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    for (line, spec) in extract_ts_import_specifiers(&file.no_comments) {
        if spec == "node:child_process" || spec == "child_process" {
            out.push(Violation {
                rule: "ts-child-process-door".to_owned(),
                file: file.path.clone(),
                line,
                message: format!("shipped package/UI code imports `{spec}`"),
                fix: "Keep subprocess spawning inside CLI/tooling doors.".to_owned(),
            });
        }
    }
}

fn check_ui_raw_colors(file: &IndexedFile, _idx: &LineIndex<'_>, out: &mut Vec<Violation>) {
    for (line_idx, line) in file.no_comments.lines().enumerate() {
        let bytes = line.as_bytes();
        let mut i = 0usize;
        while i + 7 <= bytes.len() {
            if bytes[i] == b'#'
                && (bytes[i + 1..i + 7].iter().all(|b| b.is_ascii_hexdigit()))
                && (i == 0 || matches!(bytes[i - 1], b'"' | b'\'' | b'`' | b':' | b' ' | b'['))
                && bytes.get(i + 7).is_none_or(|b| !is_ident_char(*b))
            {
                out.push(Violation {
                    rule: "ui-no-raw-hex-token".to_owned(),
                    file: file.path.clone(),
                    line: line_idx + 1,
                    message: format!("hardcoded hex color `{}` bypasses semantic design tokens", &line[i..i + 7]),
                    fix: "Use semantic theme tokens from `design/tokens.json` / `theme` instead of raw hex literals.".to_owned(),
                });
                break;
            }
            i += 1;
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::index::FileKind;
    use crate::scan::strip_ts_comments_keep_strings;

    fn ts_file(path: &str, raw: &str) -> IndexedFile {
        let no_comments = strip_ts_comments_keep_strings(raw);
        IndexedFile {
            path: path.to_owned(),
            kind: FileKind::Ts,
            byte_len: raw.len(),
            raw: raw.to_owned(),
            prod_code: no_comments.clone(),
            no_comments,
            is_cfg_test_excluded: false,
            is_test_file: path.ends_with(".test.ts") || path.ends_with(".test.tsx"),
            is_generated: false,
            is_exempt_data: false,
            prod_loc: raw.lines().count(),
            test_loc: 0,
            prod_tokens: 10,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: Vec::new(),
        }
    }

    #[test]
    fn ts_rules_detect_style_attrs_raw_hex_cjk_and_layer_violations() {
        let cfg = TsRulesConfig {
            cjk_in: vec!["apps/mac/ui/**/*.tsx".to_owned()],
            style_attrs_in: vec!["apps/mac/ui/**/*.tsx".to_owned()],
            ui_root: Some("apps/mac/ui".to_owned()),
            ui_tokens_in: vec!["apps/mac/ui/features/**/*.tsx".to_owned()],
            ..TsRulesConfig::default()
        };
        let files = vec![
            ts_file(
                "apps/mac/ui/design/Button.tsx",
                "import { x } from \"#/features/issue/Board\";\nexport const B = () => <View className=\"p-2\">你好</View>;\n",
            ),
            ts_file("apps/mac/ui/features/issue/Card.tsx", "export const Card = () => <View color=\"#ff00aa\" />;\n"),
        ];
        let rules: Vec<String> = run_ts_rules(Path::new("."), &files, &cfg).into_iter().map(|v| v.rule).collect();
        assert!(rules.contains(&"ts-ui-layer-boundaries".to_owned()));
        assert!(rules.contains(&"ts-style-attrs".to_owned()));
        assert!(rules.contains(&"ts-no-cjk-literal".to_owned()));
        assert!(rules.contains(&"ui-no-raw-hex-token".to_owned()));
    }
}
