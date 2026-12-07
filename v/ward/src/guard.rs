//! `ward guard` (保安): deterministic architectural boundaries, DAG cycle detection,
//! manifest dependency bans, declarative AST/pattern prohibitions, shrink-only ratchets,
//! GPUI/Tokio executor safety, secret wrappers, entity/lease invariants, and Rust<->TS SSOT.

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;
use std::process::Command;

use serde::Serialize;

use crate::config::{
    CrateBudgetRule, EntityTableRule, GuardConfig, ModuleDagRule, PatternRule, QueueReconcileRule, RatchetRule, SecretFieldRule, SsotRuleSet, WardConfig,
    WardLock,
};
use crate::index::{FileKind, IndexedFile, WardIndex};
use crate::scan::{
    LineIndex, PathRef, any_glob_matches, extract_rust_path_refs, is_ident_char, is_ident_start, par_map, shortest_cycles_in_scc,
    strip_rust_comments_keep_strings, tarjan_scc, tokenize_code,
};
use crate::ts_guard::run_ts_rules;

#[derive(Debug, Clone, PartialEq, Eq, Serialize)]
pub struct Violation {
    pub rule: String,
    pub file: String,
    pub line: usize,
    pub message: String,
    pub fix: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct GuardOutcome {
    pub files_scanned: usize,
    pub ratchet_counts: BTreeMap<String, usize>,
    pub violations: Vec<Violation>,
}

pub fn evaluate_guard(root: &Path, index: &WardIndex, cfg: &WardConfig, lock: &WardLock, check_crate_budget: bool) -> GuardOutcome {
    let g = &cfg.guard;
    let mut violations = Vec::new();
    let mut ratchet_counts = BTreeMap::new();

    violations.extend(check_manifests(&index.files, g));

    for dag in &g.module_dags {
        violations.extend(check_module_dag(&index.files, dag));
    }

    for rule in &g.rules {
        violations.extend(check_pattern_rule(&index.files, rule));
    }

    for ratchet in &g.ratchets {
        let sites = count_ratchet_sites(&index.files, ratchet);
        let count = sites.len();
        ratchet_counts.insert(ratchet.id.clone(), count);
        if let Some(&ceiling) = lock.ratchets.get(&ratchet.id)
            && count > ceiling
            && let Some((file, line, snippet)) = sites.first()
        {
            violations.push(Violation {
                rule: format!("ratchet:{}", ratchet.id),
                file: file.clone(),
                line: *line,
                message: format!("{} ({count} > lock ceiling {ceiling}; first: {snippet})", ratchet.message),
                fix: ratchet.fix.clone(),
            });
        }
    }

    if let Some(ref sec) = g.secret_fields {
        violations.extend(check_secret_fields(&index.files, sec));
    }

    if let Some(ref gpui) = g.gpui_tokio_io {
        violations.extend(check_gpui_tokio_io(&index.files, &gpui.in_globs));
    }

    for ent in &g.entity_tables {
        violations.extend(check_entity_tables(&index.files, ent));
    }

    if let Some(ref qr) = g.queue_reconcile {
        violations.extend(check_queue_reconcile(&index.files, qr));
    }

    if let Some(ref ssot) = g.ssot {
        violations.extend(check_ssot(&index.files, ssot));
    }

    if let Some(ref ts_cfg) = g.ts_rules {
        violations.extend(run_ts_rules(root, &index.files, ts_cfg));
    }

    if check_crate_budget && let Some(ref cb) = g.crate_budget {
        let (cb_viols, total_ext, dup_ext) = check_cargo_tree_budget(root, cb, lock);
        ratchet_counts.insert(cb.lock_total_key.clone(), total_ext);
        ratchet_counts.insert(cb.lock_dup_key.clone(), dup_ext);
        violations.extend(cb_viols);
    }

    violations.sort_by(|a, b| a.rule.cmp(&b.rule).then_with(|| a.file.cmp(&b.file)).then_with(|| a.line.cmp(&b.line)));

    GuardOutcome {
        files_scanned: index.files.len(),
        ratchet_counts,
        violations,
    }
}

fn check_manifests(files: &[IndexedFile], g: &GuardConfig) -> Vec<Violation> {
    let mut out = Vec::new();
    for f in files {
        if f.kind != FileKind::Toml || !f.path.ends_with("/Cargo.toml") {
            continue;
        }
        if let (Some(kit_pfx), Some(prod_pfx)) = (&g.kit_prefix, &g.product_crate_prefix)
            && f.path.starts_with(kit_pfx.as_str())
        {
            for (idx, line) in f.raw.lines().enumerate() {
                let code = line.split('#').next().unwrap_or("");
                if code.contains(prod_pfx.as_str()) || code.contains("sea-orm") {
                    out.push(Violation {
                        rule: "kit-zero-product-import".to_owned(),
                        file: f.path.clone(),
                        line: idx + 1,
                        message: format!("Ring-0 framework manifest `{}` depends on product or ORM crate", f.path),
                        fix: "Keep framework crates strictly independent of product crates and SQL ORMs.".to_owned(),
                    });
                }
            }
        }

        for ban in &g.crate_layer_bans {
            if f.path == ban.manifest {
                let mut in_pkg = false;
                for (idx, line) in f.raw.lines().enumerate() {
                    let code = line.split('#').next().unwrap_or("").trim();
                    if code.starts_with('[') && code.ends_with(']') {
                        in_pkg = code == "[package]";
                        continue;
                    }
                    if in_pkg || code.is_empty() {
                        continue;
                    }
                    for forbidden in &ban.forbid {
                        if code.contains(forbidden.as_str()) {
                            out.push(Violation {
                                rule: "crate-layer-ban".to_owned(),
                                file: f.path.clone(),
                                line: idx + 1,
                                message: format!("`{}` depends on forbidden crate `{forbidden}`", f.path),
                                fix: ban.fix.clone(),
                            });
                        }
                    }
                }
            }
        }

        for dep_rule in &g.forbid_deps {
            if !any_glob_matches(&dep_rule.in_globs, &f.path) || any_glob_matches(&dep_rule.exclude, &f.path) {
                continue;
            }
            for (idx, line) in f.raw.lines().enumerate() {
                let code = line.split('#').next().unwrap_or("").trim();
                if code.is_empty() {
                    continue;
                }
                let lhs = code.split_once('=').map(|(k, _)| k.trim());
                for crate_name in &dep_rule.crates {
                    let hit = lhs.is_some_and(|k| k == crate_name || k.starts_with(&format!("{crate_name}.")))
                        || code.contains(&format!("\"{crate_name}\""))
                        || code.contains(&format!("\"{crate_name}/"))
                        || code.contains(&format!("dep:{crate_name}"));
                    if hit {
                        out.push(Violation {
                            rule: dep_rule.id.clone(),
                            file: f.path.clone(),
                            line: idx + 1,
                            message: format!("direct dependency `{crate_name}` is forbidden in `{}`", f.path),
                            fix: dep_rule.fix.clone(),
                        });
                    }
                }
            }
        }
    }
    out
}

fn module_id_in_crate(rel: &str, compound_parents: &BTreeSet<&str>) -> Option<(String, Vec<String>)> {
    let stem = rel.strip_suffix(".rs")?;
    if matches!(stem, "lib" | "main") {
        return None;
    }
    let mut parts: Vec<String> = stem.split('/').map(str::to_owned).collect();
    let file_mod_path = {
        let mut p = parts.clone();
        if p.last().is_some_and(|s| s == "mod") {
            p.pop();
        }
        p
    };
    if parts.last().is_some_and(|s| s == "mod") && parts.len() > 1 {
        parts.pop();
    }
    let first = parts.first()?;
    let id = if compound_parents.contains(first.as_str()) && parts.len() >= 2 {
        format!("{first}/{}", parts[1])
    } else {
        first.clone()
    };
    Some((id, file_mod_path))
}

fn resolve_ref_in_crate(pr: &PathRef, file_mod_path: &[String], alias: Option<&str>) -> Option<Vec<String>> {
    let head = pr.segments.first()?.as_str();
    if head == "crate" || alias == Some(head) {
        return Some(pr.segments[1..].to_vec());
    }
    if head == "super" {
        let mut base = file_mod_path.to_vec();
        base.extend(pr.inline_mods.iter().cloned());
        let mut idx = 0usize;
        while pr.segments.get(idx).is_some_and(|s| s == "super") {
            base.pop()?;
            idx += 1;
        }
        base.extend(pr.segments[idx..].iter().cloned());
        return Some(base);
    }
    None
}

fn check_module_dag(files: &[IndexedFile], dag: &ModuleDagRule) -> Vec<Violation> {
    let prefix = format!("{}/", dag.src_root.trim_end_matches('/'));
    let compound_parents: BTreeSet<&str> = dag.module_layers.keys().filter_map(|k| k.split_once('/').map(|(p, _)| p)).collect();
    let layer_rank: BTreeMap<&str, usize> = dag.layers.iter().enumerate().map(|(i, l)| (l.as_str(), i)).collect();
    let peer_set: BTreeSet<&str> = dag.peer_domains.iter().map(String::as_str).collect();
    let ignore_cyc: BTreeSet<&str> = dag.ignore_cycle_modules.iter().map(String::as_str).collect();

    let relevant: Vec<&IndexedFile> = files
        .iter()
        .filter(|f| f.kind == FileKind::Rust && !f.is_cfg_test_excluded && f.path.starts_with(&prefix))
        .collect();

    let partials = par_map(&relevant, 16, |file| {
        let mut viols = Vec::new();
        let mut edges: Vec<(String, String, String, usize)> = Vec::new();
        let rel = &file.path[prefix.len()..];
        let idx = LineIndex::new(&file.raw);
        let toks = tokenize_code(&file.prod_code);
        let refs = extract_rust_path_refs(&toks, dag.crate_alias.as_deref());

        if any_glob_matches(&dag.spine_files, &file.path) {
            let spine_mod_path = module_id_in_crate(rel, &compound_parents).map(|(_, p)| p).unwrap_or_default();
            for r in &refs {
                if let Some(segs) = resolve_ref_in_crate(r, &spine_mod_path, dag.crate_alias.as_deref())
                    && let Some(first) = segs.first()
                    && first.chars().next().is_some_and(|c| c.is_ascii_lowercase())
                    && !dag.spine_allowed_targets.contains(first)
                {
                    let line = idx.line_at(r.offset);
                    viols.push(Violation {
                        rule: format!("{}:spine-isolation", dag.id),
                        file: file.path.clone(),
                        line,
                        message: format!("spine/gateway file imports concrete module `{first}` ({})", idx.snippet_at(line)),
                        fix: "Depend only on narrow spine/gateway API ports and wire concrete modules in the composition root.".to_owned(),
                    });
                }
            }
            return (viols, edges);
        }

        let Some((src_mod, file_mod_path)) = module_id_in_crate(rel, &compound_parents) else {
            return (viols, edges);
        };
        let src_rank = dag.module_layers.get(&src_mod).and_then(|l| layer_rank.get(l.as_str())).copied();

        let mut seen = BTreeSet::new();
        for r in &refs {
            let Some(segs) = resolve_ref_in_crate(r, &file_mod_path, dag.crate_alias.as_deref()) else {
                continue;
            };
            let Some(first) = segs.first() else { continue };
            let dst_mod = if compound_parents.contains(first.as_str()) && segs.len() >= 2 {
                let cand = format!("{first}/{}", segs[1]);
                if dag.module_layers.contains_key(&cand) { cand } else { first.clone() }
            } else {
                first.clone()
            };
            if dst_mod == src_mod || dst_mod == "*" {
                continue;
            }
            let line = idx.line_at(r.offset);
            if !seen.insert((dst_mod.clone(), line)) {
                continue;
            }

            for [forbid_from, forbid_to] in &dag.forbid_edges {
                if src_mod == *forbid_from && dst_mod == *forbid_to {
                    viols.push(Violation {
                        rule: format!("{}:forbid-edge", dag.id),
                        file: file.path.clone(),
                        line,
                        message: format!("forbidden module dependency `{src_mod}` -> `{dst_mod}` ({})", idx.snippet_at(line)),
                        fix: "Invert the dependency through narrow ports or lift coordination to the orchestration layer.".to_owned(),
                    });
                }
            }

            if let (Some(sr), Some(dr)) = (src_rank, dag.module_layers.get(&dst_mod).and_then(|l| layer_rank.get(l.as_str())).copied()) {
                if dr > sr {
                    viols.push(Violation {
                        rule: format!("{}:layer-order", dag.id),
                        file: file.path.clone(),
                        line,
                        message: format!("lower-layer module `{src_mod}` imports higher-layer `{dst_mod}` ({})", idx.snippet_at(line)),
                        fix: "Keep module dependencies flowing strictly from higher layers down to lower layers.".to_owned(),
                    });
                } else if sr == dr && peer_set.contains(src_mod.as_str()) && peer_set.contains(dst_mod.as_str()) {
                    viols.push(Violation {
                        rule: format!("{}:peer-isolation", dag.id),
                        file: file.path.clone(),
                        line,
                        message: format!("peer domain `{src_mod}` imports peer domain `{dst_mod}` directly ({})", idx.snippet_at(line)),
                        fix: "Coordinate peer domains from the orchestration layer above them.".to_owned(),
                    });
                }
            }

            if dag.check_cycles && !ignore_cyc.contains(src_mod.as_str()) && !ignore_cyc.contains(dst_mod.as_str()) {
                edges.push((src_mod.clone(), dst_mod, file.path.clone(), line));
            }
        }

        (viols, edges)
    });

    let mut out = Vec::new();
    let mut adj: BTreeMap<String, BTreeSet<String>> = BTreeMap::new();
    let mut edge_loc: BTreeMap<(String, String), (String, usize)> = BTreeMap::new();
    let mut known_mods = BTreeSet::new();

    for f in &relevant {
        let rel = &f.path[prefix.len()..];
        if let Some((m, _)) = module_id_in_crate(rel, &compound_parents)
            && !ignore_cyc.contains(m.as_str())
        {
            known_mods.insert(m);
        }
    }

    for (v, es) in partials {
        out.extend(v);
        for (src, dst, file, line) in es {
            if known_mods.contains(&src) && known_mods.contains(&dst) {
                adj.entry(src.clone()).or_default().insert(dst.clone());
                edge_loc.entry((src, dst)).or_insert((file, line));
            }
        }
    }

    if dag.check_cycles {
        for scc in tarjan_scc(&adj) {
            for cyc in shortest_cycles_in_scc(&scc, &adj) {
                let (file, line) = edge_loc
                    .get(&(cyc[0].clone(), cyc[1 % cyc.len()].clone()))
                    .cloned()
                    .unwrap_or_else(|| (format!("{prefix}lib.rs"), 1));
                let label = format!("{} -> {}", cyc.join(" -> "), cyc[0]);
                out.push(Violation {
                    rule: format!("{}:acyclic", dag.id),
                    file,
                    line,
                    message: format!("directed module cycle: {label}"),
                    fix: "Break the cycle by extracting shared types/ports downward or lifting coordination upward.".to_owned(),
                });
            }
        }
    }

    out
}

fn has_word_boundaries(haystack: &[u8], start: usize, end: usize) -> bool {
    let before = start == 0 || !is_ident_char(haystack[start - 1]);
    let after = end >= haystack.len() || !is_ident_char(haystack[end]);
    before && after
}

fn check_pattern_rule(files: &[IndexedFile], rule: &PatternRule) -> Vec<Violation> {
    let matching: Vec<&IndexedFile> = files
        .iter()
        .filter(|f| {
            (!rule.skip_tests || !f.is_test_file) && !f.is_generated && any_glob_matches(&rule.in_globs, &f.path) && !any_glob_matches(&rule.exclude, &f.path)
        })
        .collect();

    par_map(&matching, 16, |file| {
        let surface = match rule.surface.as_str() {
            "no_comments" => &file.no_comments,
            "raw" => &file.raw,
            _ => &file.prod_code,
        };
        if !rule.patterns.iter().any(|p| surface.contains(p.as_str())) {
            return Vec::new();
        }
        let cfg_test_line = (rule.skip_tests && file.kind == FileKind::Rust)
            .then(|| {
                file.raw
                    .lines()
                    .enumerate()
                    .find_map(|(i, l)| l.trim().starts_with("#[cfg(test)]").then_some(i + 1))
            })
            .flatten();
        let idx = LineIndex::new(&file.raw);
        let raw_lines: Vec<&str> = if rule.allow_comment_marker.is_some() {
            file.raw.lines().collect()
        } else {
            Vec::new()
        };
        let mut seen = BTreeSet::new();
        let mut out = Vec::new();
        let bytes = surface.as_bytes();

        for pat in &rule.patterns {
            let mut cur = 0usize;
            while let Some(rel) = surface[cur..].find(pat.as_str()) {
                let start = cur + rel;
                let end = start + pat.len();
                cur = end;
                if rule.word_boundary && !has_word_boundaries(bytes, start, end) {
                    continue;
                }
                let line = idx.line_at(start);
                if cfg_test_line.is_some_and(|s| line >= s) {
                    continue;
                }
                if let Some(ref marker) = rule.allow_comment_marker {
                    let allowed = (line.saturating_sub(2)..=line)
                        .filter_map(|ln| raw_lines.get(ln.saturating_sub(1)))
                        .any(|l| l.contains(marker.as_str()));
                    if allowed {
                        continue;
                    }
                }
                if seen.insert(line) {
                    out.push(Violation {
                        rule: rule.id.clone(),
                        file: file.path.clone(),
                        line,
                        message: format!("{} ({})", rule.message, idx.snippet_at(line)),
                        fix: rule.fix.clone(),
                    });
                }
            }
        }
        out
    })
    .into_iter()
    .flatten()
    .collect()
}

pub fn count_ratchet_sites(files: &[IndexedFile], rule: &RatchetRule) -> Vec<(String, usize, String)> {
    let include_tests = rule.detector == "test_fragmented_block_on";
    let matching: Vec<&IndexedFile> = files
        .iter()
        .filter(|f| {
            (include_tests || !f.is_test_file) && !f.is_generated && any_glob_matches(&rule.in_globs, &f.path) && !any_glob_matches(&rule.exclude, &f.path)
        })
        .collect();

    match rule.detector.as_str() {
        "single_impl_trait_methods" => return crate::arch_detectors::count_single_impl_trait_methods(&matching),
        "isomorphic_struct_pairs" => return crate::arch_detectors::count_isomorphic_struct_pairs(&matching),
        _ => {}
    }

    par_map(&matching, 16, |file| {
        let mut sites = Vec::new();
        let cfg_test_line = file
            .raw
            .lines()
            .enumerate()
            .find_map(|(i, l)| l.trim().starts_with("#[cfg(test)]").then_some(i + 1));

        match rule.detector.as_str() {
            "cjk_literal" => {
                for (i, line) in file.raw.lines().enumerate() {
                    let ln = i + 1;
                    if cfg_test_line.is_some_and(|s| ln >= s) {
                        break;
                    }
                    if line_has_cjk_in_rust_string(line) {
                        sites.push((file.path.clone(), ln, line.trim().chars().take(90).collect()));
                    }
                }
            }
            "mirror_enum_branch" => {
                for (i, line) in file.prod_code.lines().enumerate() {
                    if line_has_mirror_enum(line) {
                        sites.push((file.path.clone(), i + 1, line.trim().to_owned()));
                    }
                }
            }
            "redundant_async_suffix" => {
                for (i, line) in file.prod_code.lines().enumerate() {
                    if let Some(ident) = fn_decl_ident(line)
                        && ident.len() > 6
                        && ident.ends_with("_async")
                    {
                        sites.push((file.path.clone(), i + 1, line.trim().to_owned()));
                    }
                }
            }
            "test_fragmented_block_on" => {
                for (line, fn_name, count) in find_fragmented_test_block_on(&file.raw) {
                    sites.push((file.path.clone(), line, format!("fn {fn_name} ({count}x block_on)")));
                }
            }
            "raw_path_join" => {
                for (i, line) in file.raw.lines().enumerate() {
                    let ln = i + 1;
                    if cfg_test_line.is_some_and(|s| ln >= s) {
                        break;
                    }
                    let code = line.split("//").next().unwrap_or("");
                    if let Some(pos) = code.find(".join(") {
                        let rest = &code[pos + 6..];
                        let is_str_join = rest.starts_with('"') || rest.contains("as_rel_path()") || rest.starts_with("&sid") || rest.starts_with("&rel_path");
                        if !is_str_join {
                            sites.push((file.path.clone(), ln, line.trim().chars().take(90).collect()));
                        }
                    }
                }
            }
            "result_string" => {
                for (i, line) in file.prod_code.lines().enumerate() {
                    if crate::obs_detectors::line_has_result_string(line) {
                        sites.push((file.path.clone(), i + 1, line.trim().chars().take(90).collect()));
                    }
                }
            }
            "map_err_stringify" => {
                for (i, line) in file.prod_code.lines().enumerate() {
                    if crate::obs_detectors::line_has_map_err_stringify(line) {
                        sites.push((file.path.clone(), i + 1, line.trim().chars().take(90).collect()));
                    }
                }
            }
            "tracing_noncanonical_field" => {
                for (i, line) in file.prod_code.lines().enumerate() {
                    if crate::obs_detectors::line_has_tracing_noncanonical_field(line) {
                        sites.push((file.path.clone(), i + 1, line.trim().chars().take(90).collect()));
                    }
                }
            }
            _ => {
                let idx = LineIndex::new(&file.raw);
                if rule.surface == "raw" {
                    let raw_no_comments = strip_rust_comments_keep_strings(&file.raw);
                    for (i, line) in raw_no_comments.lines().enumerate() {
                        let ln = i + 1;
                        if cfg_test_line.is_some_and(|s| ln >= s) {
                            break;
                        }
                        if rule.patterns.iter().any(|p| line.contains(p.as_str())) {
                            sites.push((file.path.clone(), ln, idx.snippet_at(ln).to_owned()));
                        }
                    }
                } else {
                    for (i, line) in file.prod_code.lines().enumerate() {
                        if rule.patterns.iter().any(|p| line.contains(p.as_str())) {
                            sites.push((file.path.clone(), i + 1, idx.snippet_at(i + 1).to_owned()));
                        }
                    }
                }
            }
        }
        sites
    })
    .into_iter()
    .flatten()
    .collect()
}

fn fn_decl_ident(line: &str) -> Option<&str> {
    let bytes = line.as_bytes();
    let mut offset = 0usize;
    while let Some(pos) = line[offset..].find("fn ") {
        let abs = offset + pos;
        let prev_ok = abs == 0 || !is_ident_char(bytes[abs - 1]);
        if prev_ok {
            let rest = line[abs + 3..].trim_start();
            let ident = rest.split(|c: char| !(c.is_ascii_alphanumeric() || c == '_')).next().unwrap_or("");
            if !ident.is_empty() {
                let after = rest[ident.len()..].trim_start();
                if after.starts_with('(') || after.starts_with('<') {
                    return Some(ident);
                }
            }
        }
        offset = abs + 3;
    }
    None
}

fn count_ident_calls(code: &str, needle: &str) -> usize {
    let bytes = code.as_bytes();
    let mut count = 0usize;
    let mut offset = 0usize;
    while let Some(pos) = code[offset..].find(needle) {
        let abs = offset + pos;
        if abs == 0 || !is_ident_char(bytes[abs - 1]) {
            count += 1;
        }
        offset = abs + needle.len();
    }
    count
}

fn find_fragmented_test_block_on(raw: &str) -> Vec<(usize, String, usize)> {
    let scrubbed = crate::scan::strip_rust_comments_and_literals(raw);
    let mut out = Vec::new();
    let raw_lines: Vec<&str> = raw.lines().collect();
    let code_lines: Vec<&str> = scrubbed.lines().collect();
    let mut i = 0usize;
    while i < raw_lines.len() {
        let trimmed = raw_lines[i].trim();
        if trimmed == "#[test]" || trimmed.starts_with("#[test]") {
            let mut j = i + 1;
            while j < raw_lines.len() && raw_lines[j].trim().starts_with("#[") {
                j += 1;
            }
            if j < raw_lines.len()
                && let Some(fn_name) = fn_decl_ident(raw_lines[j])
            {
                let start_line = j + 1;
                let mut depth = 0i32;
                let mut seen_open = false;
                let mut block_on_count = 0usize;
                let mut k = j;
                while k < code_lines.len() {
                    let code = code_lines[k];
                    if k > j {
                        block_on_count += count_ident_calls(code, "block_on(");
                    }
                    for ch in code.chars() {
                        if ch == '{' {
                            depth += 1;
                            seen_open = true;
                        } else if ch == '}' {
                            depth -= 1;
                        }
                    }
                    k += 1;
                    if seen_open && depth <= 0 {
                        break;
                    }
                }
                if block_on_count > 1 {
                    out.push((start_line, fn_name.to_owned(), block_on_count));
                }
                i = k;
                continue;
            }
        }
        i += 1;
    }
    out
}

fn line_has_cjk_in_rust_string(line: &str) -> bool {
    let mut in_str = false;
    let mut esc = false;
    let mut chars = line.chars().peekable();
    while let Some(c) = chars.next() {
        if !in_str {
            if c == '/' && chars.peek() == Some(&'/') {
                break;
            }
            if c == '"' {
                in_str = true;
            }
        } else if esc {
            esc = false;
        } else if c == '\\' {
            esc = true;
        } else if c == '"' {
            in_str = false;
        } else if ('\u{4E00}'..='\u{9FFF}').contains(&c) {
            return true;
        }
    }
    false
}

fn parse_mirror_enum_side(s: &str) -> Option<(&str, &str)> {
    let t = s.trim().trim_end_matches([',', ';']).trim();
    if t.is_empty() || !t.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == ':') {
        return None;
    }
    let (ty, var) = t.rsplit_once("::")?;
    (!ty.is_empty() && var.chars().next().is_some_and(|c| c.is_ascii_uppercase())).then_some((ty, var))
}

fn line_has_mirror_enum(line: &str) -> bool {
    let Some((lhs, rhs)) = line.split_once("=>") else { return false };
    let (Some((lt, lv)), Some((rt, rv))) = (parse_mirror_enum_side(lhs), parse_mirror_enum_side(rhs)) else {
        return false;
    };
    lv == rv && lt != rt
}

fn check_secret_fields(files: &[IndexedFile], rule: &SecretFieldRule) -> Vec<Violation> {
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

fn check_gpui_tokio_io(files: &[IndexedFile], globs: &[String]) -> Vec<Violation> {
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

fn check_entity_tables(files: &[IndexedFile], rule: &EntityTableRule) -> Vec<Violation> {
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

fn check_queue_reconcile(files: &[IndexedFile], qr: &QueueReconcileRule) -> Vec<Violation> {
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

fn check_ssot(files: &[IndexedFile], ssot: &SsotRuleSet) -> Vec<Violation> {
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

fn check_cargo_tree_budget(root: &Path, cb: &CrateBudgetRule, lock: &WardLock) -> (Vec<Violation>, usize, usize) {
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

#[cfg(test)]
mod tests {
    use super::*;
    use crate::scan::{strip_cfg_test, strip_rust_comments_and_literals};

    #[test]
    fn regression_no_tokio_io_in_gpui_task_flags_reactor_calls_a_gpui_executor_would_poll() {
        let bad = concat!(
            "fn a(cx: &mut Context<S>) {\n",
            "    cx.spawn(async move |this, cx| {\n",
            "        tokio::time::sleep(D).await;\n",
            "    }).detach();\n",
            "    cx.background_executor().spawn(async move {\n",
            "        tokio::process::Command::new(\"/usr/bin/open\").status().await\n",
            "    });\n",
            "    cx.background_spawn(async move { tokio::fs::read(p).await });\n",
            "}\n",
        );
        let no_c = strip_rust_comments_and_literals(bad);
        let (prod, _, _) = strip_cfg_test(bad, &no_c, "apps/mac/src/shell/x.rs");
        let tags: Vec<String> = check_gpui_tokio_io_in_code("apps/mac/src/shell/x.rs", bad, &prod)
            .iter()
            .map(|v| format!("{}:{}", v.rule, v.line))
            .collect();
        assert_eq!(
            tags,
            vec!["no-tokio-io-in-gpui-task:3", "no-tokio-io-in-gpui-task:6", "no-tokio-io-in-gpui-task:8",]
        );

        let good = concat!(
            "fn b(cx: &mut Context<S>) {\n",
            "    cx.spawn(async move |this, cx| {\n",
            "        cx.background_executor().timer(D).await;\n",
            "        rt::on_runtime(async move { tokio::time::sleep(D).await }).await;\n",
            "        let h = rt::current_or_global_handle().spawn(async move { tokio::fs::read(p).await });\n",
            "        let _ = h.await;\n",
            "    }).detach();\n",
            "    rt::current_or_global_handle().spawn(async move { tokio::time::sleep(D).await });\n",
            "}\n",
            "#[cfg(test)]\nmod tests { fn t(cx: &mut Context<S>) { cx.spawn(async move |cx| { tokio::time::sleep(D).await; }); } }\n",
        );
        let no_c2 = strip_rust_comments_and_literals(good);
        let (prod2, _, _) = strip_cfg_test(good, &no_c2, "apps/mac/src/shell/y.rs");
        assert!(check_gpui_tokio_io_in_code("apps/mac/src/shell/y.rs", good, &prod2).is_empty());
    }

    #[test]
    fn redundant_async_suffix_detects_both_async_fn_and_box_future_traits() {
        assert_eq!(fn_decl_ident("    pub async fn fetch_async(&self) -> Result<()> {"), Some("fetch_async"));
        assert_eq!(
            fn_decl_ident("    fn get_note_async<'a>(&'a self, id: &'a str) -> BoxFuture<'a, ()>;"),
            Some("get_note_async")
        );
        assert_eq!(fn_decl_ident("    let x = foo_async();"), None);
    }

    #[test]
    fn fragmented_test_block_on_flags_only_multi_call_tests() {
        let src = concat!(
            "#[test]\n",
            "fn single_ok() {\n",
            "    v_core::testing::async_test(async { ok().await; });\n",
            "}\n",
            "#[test]\n",
            "fn single_block_on() {\n",
            "    v_core::rt::block_on(async { ok().await; });\n",
            "}\n",
            "#[test]\n",
            "fn fragmented_bad() {\n",
            "    v_core::rt::block_on(a());\n",
            "    v_core::rt::block_on(b());\n",
            "}\n",
        );
        assert_eq!(find_fragmented_test_block_on(src), vec![(10, "fragmented_bad".to_owned(), 2)]);
    }
}
