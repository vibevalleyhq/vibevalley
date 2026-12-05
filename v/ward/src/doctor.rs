//! `ward doctor` (医生): numerical management ledger (`prod_loc` + `prod_tokens` per battlefield),
//! shrink-only file-size & `mod.rs` watermarks, cognitive complexity, `LCOM4` struct cohesion,
//! lock & `.await`-across-lock state machine vitals, and Git churn × complexity hotspot prescriptions.

use std::collections::BTreeMap;
use std::path::Path;
use std::process::Command;

use serde::Serialize;

use crate::config::{BattlefieldWatermarks, WardConfig, WardLock};
use crate::guard::Violation;
use crate::index::{FileKind, WardIndex};
use crate::scan::any_glob_matches;

#[derive(Debug, Clone, Serialize)]
pub struct BattlefieldReport {
    pub id: String,
    pub label: String,
    pub files: usize,
    pub prod_loc: usize,
    pub prod_tokens: usize,
    pub lock_loc: Option<usize>,
    pub lock_tokens: Option<usize>,
    pub target_cut_pct: usize,
    pub target_loc: usize,
}

#[derive(Debug, Clone, Serialize)]
pub struct HotspotPrescription {
    pub file: String,
    pub prod_loc: usize,
    pub max_cognitive: u32,
    pub max_lcom4: u32,
    pub git_commits_30d: usize,
    pub score: usize,
    pub reason: String,
}

#[derive(Debug, Clone, Serialize)]
pub struct DoctorReport {
    pub total_prod_files: usize,
    pub total_prod_loc: usize,
    pub total_test_loc: usize,
    pub total_prod_tokens: usize,
    pub total_mutex: usize,
    pub total_rwlock: usize,
    pub await_while_locked_count: usize,
    pub battlefields: Vec<BattlefieldReport>,
    pub hotspots: Vec<HotspotPrescription>,
    pub budget_violations: Vec<Violation>,
    pub measured_grandfather: BTreeMap<String, usize>,
}

pub fn evaluate_doctor(root: &Path, index: &WardIndex, cfg: &WardConfig, lock: &WardLock, include_git_churn: bool) -> DoctorReport {
    let mut total_prod_files = 0usize;
    let mut total_prod_loc = 0usize;
    let mut total_test_loc = 0usize;
    let mut total_prod_tokens = 0usize;
    let mut total_mutex = 0usize;
    let mut total_rwlock = 0usize;
    let mut await_while_locked_count = 0usize;

    let mut bf_accum: BTreeMap<String, (usize, usize, usize)> = cfg.doctor.battlefields.keys().map(|k| (k.clone(), (0, 0, 0))).collect();
    let mut budget_violations = Vec::new();
    let mut measured_grandfather = BTreeMap::new();

    let b = &cfg.doctor.budgets;

    for f in &index.files {
        total_test_loc += f.test_loc;
        if !matches!(f.kind, FileKind::Rust | FileKind::Ts) || f.is_test_file || f.is_generated || f.is_exempt_data {
            continue;
        }
        total_prod_files += 1;
        total_prod_loc += f.prod_loc;
        total_prod_tokens += f.prod_tokens;
        total_mutex += f.mutex_count;
        total_rwlock += f.rwlock_count;
        await_while_locked_count += f.fn_metrics.iter().filter(|m| m.await_while_locked).count();

        for (bf_id, spec) in &cfg.doctor.battlefields {
            if any_glob_matches(&spec.globs, &f.path) {
                let entry = bf_accum.entry(bf_id.clone()).or_default();
                entry.0 += 1;
                entry.1 += f.prod_loc;
                entry.2 += f.prod_tokens;
                break;
            }
        }

        // File size ceiling check
        if f.path.ends_with("/mod.rs") && f.prod_loc > b.mod_rs_lines {
            let grandfathered = lock.grandfather_files.get(&f.path).copied();
            if grandfathered.is_none_or(|cap| f.prod_loc > cap) {
                budget_violations.push(Violation {
                    rule: "thin-mod-rs".to_owned(),
                    file: f.path.clone(),
                    line: 1,
                    message: format!(
                        "facade `{}` has {} prod LOC (ceiling {})",
                        f.path,
                        f.prod_loc,
                        grandfathered.unwrap_or(b.mod_rs_lines)
                    ),
                    fix: "Keep `mod.rs` as a thin module facade and move implementation into child submodules.".to_owned(),
                });
            }
            measured_grandfather.insert(f.path.clone(), f.prod_loc);
            continue;
        }

        let base_ceiling = if let Some(&ov) = b.file_overrides.get(&f.path) {
            ov
        } else if let Some((_, &crate_cap)) = b.crate_ceilings.iter().find(|(prefix, _)| f.path.starts_with(prefix.as_str())) {
            crate_cap
        } else if f.kind == FileKind::Rust {
            b.default_rust_deny
        } else {
            b.default_ts_deny
        };

        if f.prod_loc > base_ceiling {
            measured_grandfather.insert(f.path.clone(), f.prod_loc);
            let effective_cap = lock.grandfather_files.get(&f.path).copied().unwrap_or(base_ceiling);
            if f.prod_loc > effective_cap {
                budget_violations.push(Violation {
                    rule: "file-size-budget".to_owned(),
                    file: f.path.clone(),
                    line: 1,
                    message: format!("`{}` has {} prod LOC, exceeding ceiling {effective_cap}", f.path, f.prod_loc),
                    fix: "Decompose the file into focused modules instead of growing a monolith.".to_owned(),
                });
            }
        }
    }

    let mut battlefields = Vec::new();
    for (id, spec) in &cfg.doctor.battlefields {
        let (files, prod_loc, prod_tokens) = bf_accum.get(id).copied().unwrap_or_default();
        let locked = lock.battlefields.get(id);
        if let Some(wm) = locked
            && prod_loc > wm.prod_loc
        {
            budget_violations.push(Violation {
                rule: format!("battlefield-loc:{id}"),
                file: "ward.lock".to_owned(),
                line: 1,
                message: format!("battlefield `{id}` grew to {prod_loc} prod LOC (lock watermark: {})", wm.prod_loc),
                fix: "Subtract dead/duplicate code in the battlefield before adding net LOC, or explicitly re-baseline when adding a new subsystem.".to_owned(),
            });
        }
        let target_loc = prod_loc.saturating_sub(prod_loc * spec.target_cut_pct / 100);
        battlefields.push(BattlefieldReport {
            id: id.clone(),
            label: spec.label.clone(),
            files,
            prod_loc,
            prod_tokens,
            lock_loc: locked.map(|w| w.prod_loc),
            lock_tokens: locked.map(|w| w.prod_tokens),
            target_cut_pct: spec.target_cut_pct,
            target_loc,
        });
    }

    let churn_map = if include_git_churn { recent_git_churn(root) } else { BTreeMap::new() };
    let mut hotspots = Vec::new();
    for f in &index.files {
        if f.prod_loc < 250 {
            continue;
        }
        let max_cog = f.fn_metrics.iter().map(|m| m.cognitive).max().unwrap_or(0);
        let max_lcom = f.struct_cohesion.iter().map(|s| s.lcom4).max().unwrap_or(1);
        let commits = churn_map.get(&f.path).copied().unwrap_or(1);
        let score = (f.prod_loc / 20) * (1 + (max_cog as usize) / 10) * (max_lcom as usize).max(1) * (1 + commits.min(15) / 3);
        if score >= 35 {
            let mut reasons = Vec::new();
            if f.prod_loc >= 600 {
                reasons.push(format!("{} LOC", f.prod_loc));
            }
            if max_cog as usize > b.max_cognitive_complexity {
                reasons.push(format!("max_cog={max_cog}"));
            }
            if max_lcom as usize > b.max_lcom4 {
                reasons.push(format!("LCOM4={max_lcom}"));
            }
            if commits >= 5 {
                reasons.push(format!("{commits} recent commits"));
            }
            hotspots.push(HotspotPrescription {
                file: f.path.clone(),
                prod_loc: f.prod_loc,
                max_cognitive: max_cog,
                max_lcom4: max_lcom,
                git_commits_30d: commits,
                score,
                reason: reasons.join(", "),
            });
        }
    }
    hotspots.sort_by(|a, b| b.score.cmp(&a.score).then_with(|| a.file.cmp(&b.file)));
    hotspots.truncate(12);

    DoctorReport {
        total_prod_files,
        total_prod_loc,
        total_test_loc,
        total_prod_tokens,
        total_mutex,
        total_rwlock,
        await_while_locked_count,
        battlefields,
        hotspots,
        budget_violations,
        measured_grandfather,
    }
}

pub fn measured_battlefield_watermarks(report: &DoctorReport) -> BTreeMap<String, BattlefieldWatermarks> {
    report
        .battlefields
        .iter()
        .map(|b| {
            (
                b.id.clone(),
                BattlefieldWatermarks {
                    prod_loc: b.prod_loc,
                    prod_tokens: b.prod_tokens,
                },
            )
        })
        .collect()
}

fn recent_git_churn(root: &Path) -> BTreeMap<String, usize> {
    let Ok(out) = Command::new("git")
        .args(["log", "--since=30 days ago", "--name-only", "--pretty=format:"])
        .current_dir(root)
        .output()
    else {
        return BTreeMap::new();
    };
    if !out.status.success() {
        return BTreeMap::new();
    }
    let mut counts = BTreeMap::new();
    for line in String::from_utf8_lossy(&out.stdout).lines() {
        let p = line.trim();
        if !p.is_empty() {
            *counts.entry(p.to_owned()).or_insert(0) += 1;
        }
    }
    counts
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::config::{BattlefieldSpec, DoctorConfig, SizeBudgets};
    use crate::index::{FileKind, IndexedFile, WardIndex};

    #[test]
    fn shrink_only_battlefield_and_grandfather_budgets_flag_growth() {
        let cfg = WardConfig {
            doctor: DoctorConfig {
                budgets: SizeBudgets {
                    default_rust_deny: 500,
                    ..SizeBudgets::default()
                },
                battlefields: BTreeMap::from([(
                    "core".to_owned(),
                    BattlefieldSpec {
                        label: "Core".to_owned(),
                        globs: vec!["crates/**".to_owned()],
                        target_cut_pct: 20,
                    },
                )]),
            },
            ..WardConfig::default()
        };
        let mut lock = WardLock::default();
        lock.battlefields.insert(
            "core".to_owned(),
            BattlefieldWatermarks {
                prod_loc: 600,
                prod_tokens: 5000,
            },
        );
        lock.grandfather_files.insert("crates/a.rs".to_owned(), 600);

        let index = WardIndex {
            files: vec![IndexedFile {
                path: "crates/a.rs".to_owned(),
                kind: FileKind::Rust,
                byte_len: 100,
                raw: String::new(),
                no_comments: String::new(),
                prod_code: String::new(),
                is_cfg_test_excluded: false,
                is_test_file: false,
                is_generated: false,
                is_exempt_data: false,
                prod_loc: 620,
                test_loc: 0,
                prod_tokens: 4000,
                mutex_count: 0,
                rwlock_count: 0,
                fn_metrics: Vec::new(),
                struct_cohesion: Vec::new(),
                shingles: Vec::new(),
            }],
            cache_hits: 0,
            reindexed: 1,
            elapsed_ms: 1.0,
        };

        let report = evaluate_doctor(Path::new("."), &index, &cfg, &lock, false);
        let rules: Vec<String> = report.budget_violations.into_iter().map(|v| v.rule).collect();
        assert!(rules.contains(&"file-size-budget".to_owned()));
        assert!(rules.contains(&"battlefield-loc:core".to_owned()));
    }
}
