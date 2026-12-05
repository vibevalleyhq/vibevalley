//! `ward clean` (保洁): cross-file structural clone radar (from precomputed index shingles),
//! legacy relic word scanner, commented-out code detector, and ephemeral build/run-log GC.

use std::collections::{BTreeSet, HashMap};
use std::fs;
use std::path::Path;

use serde::Serialize;

use crate::config::WardConfig;
use crate::guard::Violation;
use crate::index::WardIndex;
use crate::scan::{LineIndex, any_glob_matches, is_ident_char, par_map};

#[derive(Debug, Clone, Serialize)]
pub struct CloneCluster {
    pub file_a: String,
    pub line_a: u32,
    pub file_b: String,
    pub line_b: u32,
    pub matching_windows: usize,
    pub reclaimable_loc: usize,
}

#[derive(Debug, Clone, Serialize)]
pub struct CleanReport {
    pub clone_clusters: Vec<CloneCluster>,
    pub total_reclaimable_clone_loc: usize,
    pub relic_violations: Vec<Violation>,
    pub gc_removed_bytes: u64,
}

pub fn evaluate_clean(root: &Path, index: &WardIndex, cfg: &WardConfig, run_gc: bool) -> CleanReport {
    let clone_clusters = detect_shingle_clones(index, cfg.clean.clone_min_lines);
    let total_reclaimable_clone_loc = clone_clusters.iter().map(|c| c.reclaimable_loc).sum();
    let relic_violations = scan_relics(index, &cfg.clean.relic_words, &cfg.clean.relic_exclude);
    let gc_removed_bytes = if run_gc { run_garbage_collection(root, &cfg.clean.gc_paths) } else { 0 };

    CleanReport {
        clone_clusters,
        total_reclaimable_clone_loc,
        relic_violations,
        gc_removed_bytes,
    }
}

fn detect_shingle_clones(index: &WardIndex, min_lines: usize) -> Vec<CloneCluster> {
    let mut bucket: HashMap<u64, Vec<(usize, u32)>> = HashMap::new();
    for (file_idx, file) in index.files.iter().enumerate() {
        for &(hash, line) in &file.shingles {
            bucket.entry(hash).or_default().push((file_idx, line));
        }
    }

    let mut pair_hits: HashMap<(usize, usize), Vec<(u32, u32)>> = HashMap::new();
    for locs in bucket.values() {
        if locs.len() < 2 || locs.len() > 20 {
            continue;
        }
        for (i, &(fa, la)) in locs.iter().enumerate() {
            for &(fb, lb) in &locs[i + 1..] {
                if fa == fb {
                    continue;
                }
                let key = if fa < fb { (fa, fb) } else { (fb, fa) };
                let pair_line = if fa < fb { (la, lb) } else { (lb, la) };
                pair_hits.entry(key).or_default().push(pair_line);
            }
        }
    }

    let min_windows = (min_lines.saturating_sub(5)).max(3);
    let mut clusters = Vec::new();
    for ((fa, fb), mut pairs) in pair_hits {
        if pairs.len() < min_windows {
            continue;
        }
        pairs.sort_unstable();
        pairs.dedup_by(|a, b| a.0.abs_diff(b.0) <= 1 && a.1.abs_diff(b.1) <= 1);
        if pairs.len() < min_windows {
            continue;
        }
        let reclaimable_loc = pairs.len() + 5;
        clusters.push(CloneCluster {
            file_a: index.files[fa].path.clone(),
            line_a: pairs[0].0,
            file_b: index.files[fb].path.clone(),
            line_b: pairs[0].1,
            matching_windows: pairs.len(),
            reclaimable_loc,
        });
    }

    clusters.sort_by(|a, b| b.reclaimable_loc.cmp(&a.reclaimable_loc).then_with(|| a.file_a.cmp(&b.file_a)));
    clusters.truncate(30);
    clusters
}

fn scan_relics(index: &WardIndex, words: &[String], exclude: &[String]) -> Vec<Violation> {
    if words.is_empty() {
        return Vec::new();
    }
    let candidates: Vec<_> = index
        .files
        .iter()
        .filter(|f| f.path != "ward.toml" && !f.is_generated && !any_glob_matches(exclude, &f.path))
        .collect();

    par_map(&candidates, 16, |file| {
        if !words.iter().any(|w| file.raw.contains(w.as_str())) {
            return Vec::new();
        }
        let idx = LineIndex::new(&file.raw);
        let bytes = file.raw.as_bytes();
        let mut seen = BTreeSet::new();
        let mut out = Vec::new();
        for word in words {
            let mut cur = 0usize;
            while let Some(rel) = file.raw[cur..].find(word.as_str()) {
                let start = cur + rel;
                let end = start + word.len();
                cur = end;
                let b_ok = start == 0 || !(is_ident_char(bytes[start - 1]) || bytes[start - 1] == b'-');
                let a_ok = end >= bytes.len() || !(is_ident_char(bytes[end]) || bytes[end] == b'-');
                if !b_ok || !a_ok {
                    continue;
                }
                let line = idx.line_at(start);
                if seen.insert((line, word.as_str())) {
                    out.push(Violation {
                        rule: "clean-stale-relic".to_owned(),
                        file: file.path.clone(),
                        line,
                        message: format!("retired relic name `{word}` found ({})", idx.snippet_at(line)),
                        fix: "Update or delete references to retired module/crate/type names.".to_owned(),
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

fn dir_size(path: &Path) -> u64 {
    let Ok(meta) = fs::symlink_metadata(path) else { return 0 };
    if meta.is_file() {
        return meta.len();
    }
    if meta.is_dir() {
        return fs::read_dir(path).ok().into_iter().flatten().flatten().map(|e| dir_size(&e.path())).sum();
    }
    0
}

fn run_garbage_collection(root: &Path, gc_paths: &[String]) -> u64 {
    let mut freed = 0u64;
    for rel in gc_paths {
        let target = root.join(rel);
        if target.exists() {
            freed += dir_size(&target);
            let _ = fs::remove_dir_all(&target);
        }
    }
    freed
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::CleanConfig;
    use crate::index::{FileKind, IndexedFile, WardIndex};

    #[test]
    fn clean_detects_shingle_clones_and_respects_relic_boundaries() {
        let shared: Vec<(u64, u32)> = (0..16).map(|i| (1000 + i, (i as u32) * 3 + 1)).collect();
        let f1 = IndexedFile {
            path: "crates/a/src/one.rs".to_owned(),
            kind: FileKind::Rust,
            byte_len: 100,
            raw: "let p = \"pkg/workspace\";\nlet old = \"legacy-kit\";\n".to_owned(),
            no_comments: String::new(),
            prod_code: String::new(),
            is_cfg_test_excluded: false,
            is_test_file: false,
            is_generated: false,
            is_exempt_data: false,
            prod_loc: 40,
            test_loc: 0,
            prod_tokens: 200,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: shared.clone(),
        };
        let mut f2 = IndexedFile {
            path: "crates/b/src/two.rs".to_owned(),
            kind: FileKind::Rust,
            byte_len: 100,
            raw: "fn ok() {}\n".to_owned(),
            no_comments: String::new(),
            prod_code: String::new(),
            is_cfg_test_excluded: false,
            is_test_file: false,
            is_generated: false,
            is_exempt_data: false,
            prod_loc: 40,
            test_loc: 0,
            prod_tokens: 200,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: shared,
        };
        f2.shingles[0].1 = 5;
        let idx = WardIndex {
            files: vec![f1, f2],
            cache_hits: 0,
            reindexed: 2,
            elapsed_ms: 1.0,
        };
        let cfg = CleanConfig {
            clone_min_lines: 20,
            clone_similarity: 0.8,
            relic_words: vec!["pkg/work".to_owned(), "legacy-kit".to_owned()],
            relic_exclude: Vec::new(),
            gc_paths: Vec::new(),
        };
        let wcfg = WardConfig {
            clean: cfg,
            ..WardConfig::default()
        };
        let report = evaluate_clean(Path::new("."), &idx, &wcfg, false);
        assert_eq!(report.clone_clusters.len(), 1);
        assert_eq!(report.relic_violations.len(), 1);
        assert_eq!(report.relic_violations[0].line, 2);
    }
}
