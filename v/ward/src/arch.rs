//! `ward arch` (架构师): deterministic AST, information-theoretic, and temporal git-history CT scanner
//! plus Lyapunov convergence verifier pairing full-repo mathematical signals with LLM judgment.
//!
//! Addresses the core blind spot of pure-LLM skills (such as `improve-codebase-architecture`):
//! instead of relying on an unguided sub-agent walking a fraction of the repo or naive LOC ratios
//! that can be gamed by padding, `ward arch` measures six orthogonal quantities under `ward doctor`'s
//! shrink-only token/complexity ceilings:
//! 1. Information Depth Ratio: $D(M) = (T_{\text{prod}} - T_{\text{pub}}) / \max(1, T_{\text{pub}})$
//! 2. Pass-Through & Glue Tax: $\tau(M) = F_{\text{pass}}(M) / \max(1, |F(M)|)$
//! 3. Hypothetical Single-Adapter Seam Tax: $U_{\text{trait}} = \sum_{m(T)\ge 4,\, k_{\text{prod}}(T)=1} m(T)$
//! 4. Cross-Crate Mirror DTO Isomorphism: $K_{\text{iso}} = |\{(A, B) : J(A, B) \ge 0.80\}|$
//! 5. Concept Scattering Entropy: $H(c) = -\sum_z p_c(z)\log_2 p_c(z)$, $N_{\text{eff}}(c) = 2^{H(c)}$
//! 6. Temporal Git Churn & Cross-Zone Co-Change Coupling (YAGNI leverage & empirical Locality loss)

use std::collections::{BTreeMap, BTreeSet};
use std::path::Path;
use std::process::Command;

use quote::ToTokens as _;
use serde::{Deserialize, Serialize};
use syn::visit::Visit;

use crate::arch_detectors::{count_isomorphic_struct_pairs, count_single_impl_trait_methods};
use crate::index::{FileKind, IndexedFile, WardIndex};
use crate::scan::{any_glob_matches, par_map, tokenize_code};

const DEFAULT_ARCH_GLOBS: &[&str] = &["v/*/src/**/*.rs", "crates/*/src/**/*.rs", "apps/mac/src/**/*.rs"];
const DEFAULT_ARCH_EXCLUDE: &[&str] = &["v/ward/**"];
const ISO_EXTRA_EXCLUDE: &[&str] = &["crates/store-sql/src/db/entity/**"];

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ModuleArchMetric {
    pub file: String,
    pub prod_loc: usize,
    pub prod_tokens: usize,
    pub pub_tokens: usize,
    pub depth_ratio: f64,
    pub total_fns: usize,
    pub passthrough_fns: usize,
    pub passthrough_ratio: f64,
    pub recent_commits: usize,
    pub shallow_score: f64,
    pub priority_score: f64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct CoChangePair {
    pub zone_a: String,
    pub zone_b: String,
    pub shared_commits: usize,
    pub jaccard: f64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ConceptEntropy {
    pub concept: String,
    pub zone_hits: BTreeMap<String, usize>,
    pub touched_zones: usize,
    pub entropy_bits: f64,
    pub effective_zones: f64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchSummary {
    pub files_analyzed: usize,
    pub prod_loc: usize,
    pub prod_tokens: usize,
    pub pub_tokens: usize,
    pub aggregate_depth_ratio: f64,
    pub total_fns: usize,
    pub passthrough_fns: usize,
    pub passthrough_ratio: f64,
    pub single_impl_trait_methods: usize,
    pub isomorphic_struct_pairs: usize,
    pub lyapunov_energy: f64,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ArchSnapshot {
    pub scope: Vec<String>,
    pub summary: ArchSummary,
    pub concept_entropy: Option<ConceptEntropy>,
    pub cochange_hotspots: Vec<CoChangePair>,
    pub shallow_suspects: Vec<ModuleArchMetric>,
    pub single_impl_traits: Vec<String>,
    pub isomorphic_pairs: Vec<String>,
}

#[derive(Debug, Clone, Serialize, Deserialize)]
pub struct ConvergenceVerdict {
    pub converged: bool,
    pub energy_before: f64,
    pub energy_after: f64,
    pub delta_energy: f64,
    pub delta_depth_ratio: f64,
    pub delta_passthrough_ratio: f64,
    pub delta_single_impl_trait_methods: isize,
    pub delta_isomorphic_pairs: isize,
    pub delta_effective_zones: Option<f64>,
    pub reasons: Vec<String>,
}

pub fn evaluate_arch(root: Option<&Path>, index: &WardIndex, scope: &[String], concept: Option<&str>, commits: usize, top_n: usize) -> ArchSnapshot {
    let globs: Vec<String> = if scope.is_empty() {
        DEFAULT_ARCH_GLOBS.iter().map(|s| (*s).to_owned()).collect()
    } else {
        scope.to_vec()
    };
    let excl: Vec<String> = DEFAULT_ARCH_EXCLUDE.iter().map(|s| (*s).to_owned()).collect();
    let iso_excl: Vec<String> = ISO_EXTRA_EXCLUDE.iter().map(|s| (*s).to_owned()).collect();

    let (file_churn, cochange_hotspots) = match root {
        Some(r) if commits > 0 => collect_git_churn_and_cochange(r, commits, top_n.min(8)),
        _ => (BTreeMap::new(), Vec::new()),
    };

    let matching: Vec<&IndexedFile> = index
        .files
        .iter()
        .filter(|f| {
            f.kind == FileKind::Rust
                && !f.is_test_file
                && !f.is_generated
                && !f.is_exempt_data
                && any_glob_matches(&globs, &f.path)
                && !any_glob_matches(&excl, &f.path)
        })
        .collect();

    let iso_matching: Vec<&IndexedFile> = matching.iter().copied().filter(|f| !any_glob_matches(&iso_excl, &f.path)).collect();

    let mut modules: Vec<ModuleArchMetric> = par_map(&matching, 16, |file| {
        let churn = file_churn.get(&file.path).copied().unwrap_or(0);
        analyze_module(file, churn)
    });

    let tot_loc: usize = modules.iter().map(|m| m.prod_loc).sum();
    let tot_prod_tok: usize = modules.iter().map(|m| m.prod_tokens).sum();
    let tot_pub_tok: usize = modules.iter().map(|m| m.pub_tokens).sum();
    let tot_fns: usize = modules.iter().map(|m| m.total_fns).sum();
    let tot_pass: usize = modules.iter().map(|m| m.passthrough_fns).sum();

    let agg_depth = round2((tot_prod_tok.saturating_sub(tot_pub_tok)) as f64 / tot_pub_tok.max(1) as f64);
    let agg_pass = if tot_fns == 0 { 0.0 } else { round2(tot_pass as f64 / tot_fns as f64) };

    let trait_sites = count_single_impl_trait_methods(&matching);
    let single_impl_trait_methods = trait_sites.len();
    let mut single_impl_traits: Vec<String> = trait_sites
        .iter()
        .filter(|(_, _, msg)| msg.contains("[method 1/"))
        .map(|(file, line, msg)| format!("{file}:{line}: {msg}"))
        .collect();
    single_impl_traits.sort();

    let iso_sites = count_isomorphic_struct_pairs(&iso_matching);
    let isomorphic_struct_pairs = iso_sites.len();
    let isomorphic_pairs: Vec<String> = iso_sites.iter().map(|(file, line, msg)| format!("{file}:{line}: {msg}")).collect();

    let concept_entropy = concept
        .map(str::trim)
        .filter(|s| !s.is_empty())
        .map(|c| measure_concept_entropy(index, &globs, &excl, c));
    let eff_zones = concept_entropy.as_ref().map_or(0.0, |ce| ce.effective_zones);

    let lyapunov_energy = round2(
        4.0 * single_impl_trait_methods as f64 + 10.0 * isomorphic_struct_pairs as f64 + 1.5 * tot_pass as f64 + 8.0 * eff_zones - 6.0 * (1.0 + agg_depth).ln(),
    );

    modules.sort_by(|a, b| {
        b.priority_score
            .partial_cmp(&a.priority_score)
            .unwrap_or(std::cmp::Ordering::Equal)
            .then_with(|| a.file.cmp(&b.file))
    });
    let shallow_suspects: Vec<ModuleArchMetric> = modules.into_iter().filter(|m| m.shallow_score >= 8.0).take(top_n.max(1)).collect();

    ArchSnapshot {
        scope: globs,
        summary: ArchSummary {
            files_analyzed: matching.len(),
            prod_loc: tot_loc,
            prod_tokens: tot_prod_tok,
            pub_tokens: tot_pub_tok,
            aggregate_depth_ratio: agg_depth,
            total_fns: tot_fns,
            passthrough_fns: tot_pass,
            passthrough_ratio: agg_pass,
            single_impl_trait_methods,
            isomorphic_struct_pairs,
            lyapunov_energy,
        },
        concept_entropy,
        cochange_hotspots,
        shallow_suspects,
        single_impl_traits,
        isomorphic_pairs,
    }
}

pub fn verify_convergence(before: &ArchSnapshot, after: &ArchSnapshot) -> ConvergenceVerdict {
    let b = &before.summary;
    let a = &after.summary;
    let delta_energy = round2(a.lyapunov_energy - b.lyapunov_energy);
    let delta_depth_ratio = round2(a.aggregate_depth_ratio - b.aggregate_depth_ratio);
    let delta_passthrough_ratio = round2(a.passthrough_ratio - b.passthrough_ratio);
    let delta_single_impl_trait_methods = a.single_impl_trait_methods as isize - b.single_impl_trait_methods as isize;
    let delta_isomorphic_pairs = a.isomorphic_struct_pairs as isize - b.isomorphic_struct_pairs as isize;
    let delta_effective_zones = match (&before.concept_entropy, &after.concept_entropy) {
        (Some(bc), Some(ac)) => Some(round2(ac.effective_zones - bc.effective_zones)),
        _ => None,
    };

    let mut reasons = Vec::new();
    if a.lyapunov_energy >= b.lyapunov_energy {
        reasons.push(format!(
            "Lyapunov energy did not decrease ({:.2} -> {:.2})",
            b.lyapunov_energy, a.lyapunov_energy
        ));
    }
    if delta_single_impl_trait_methods > 0 {
        reasons.push(format!("single-impl trait methods grew (+{delta_single_impl_trait_methods})"));
    }
    if delta_isomorphic_pairs > 0 {
        reasons.push(format!("cross-crate isomorphic DTO pairs grew (+{delta_isomorphic_pairs})"));
    }

    ConvergenceVerdict {
        converged: reasons.is_empty(),
        energy_before: b.lyapunov_energy,
        energy_after: a.lyapunov_energy,
        delta_energy,
        delta_depth_ratio,
        delta_passthrough_ratio,
        delta_single_impl_trait_methods,
        delta_isomorphic_pairs,
        delta_effective_zones,
        reasons,
    }
}

fn collect_git_churn_and_cochange(root: &Path, commits: usize, max_pairs: usize) -> (BTreeMap<String, usize>, Vec<CoChangePair>) {
    let Ok(out) = Command::new("git")
        .args(["log", &format!("-n{commits}"), "--no-merges", "--name-only", "--pretty=format:---"])
        .current_dir(root)
        .output()
    else {
        return (BTreeMap::new(), Vec::new());
    };
    if !out.status.success() {
        return (BTreeMap::new(), Vec::new());
    }
    let text = String::from_utf8_lossy(&out.stdout);
    let mut file_churn: BTreeMap<String, usize> = BTreeMap::new();
    let mut zone_commits: BTreeMap<String, usize> = BTreeMap::new();
    let mut pair_commits: BTreeMap<(String, String), usize> = BTreeMap::new();

    for block in text.split("---") {
        let mut commit_zones: BTreeSet<String> = BTreeSet::new();
        let mut touched_files = 0usize;
        for line in block.lines() {
            let p = line.trim();
            if p.is_empty() || (!p.starts_with("v/") && !p.starts_with("crates/") && !p.starts_with("apps/") && !p.starts_with("packages/")) {
                continue;
            }
            touched_files += 1;
            *file_churn.entry(p.to_owned()).or_insert(0) += 1;
            let z = zone_of(p);
            if !z.is_empty() {
                commit_zones.insert(z);
            }
        }
        // Ignore sweeping formatting/codegen mega-commits (> 40 files) when measuring architectural locality coupling.
        if touched_files == 0 || touched_files > 40 || commit_zones.len() > 8 {
            continue;
        }
        let zvec: Vec<String> = commit_zones.into_iter().collect();
        for (i, za) in zvec.iter().enumerate() {
            *zone_commits.entry(za.clone()).or_insert(0) += 1;
            for zb in &zvec[i + 1..] {
                *pair_commits.entry((za.clone(), zb.clone())).or_insert(0) += 1;
            }
        }
    }

    let mut hotspots: Vec<CoChangePair> = pair_commits
        .into_iter()
        .filter(|(_, shared)| *shared >= 3)
        .map(|((za, zb), shared)| {
            let ca = zone_commits.get(&za).copied().unwrap_or(shared);
            let cb = zone_commits.get(&zb).copied().unwrap_or(shared);
            let union = (ca + cb).saturating_sub(shared).max(1);
            CoChangePair {
                zone_a: za,
                zone_b: zb,
                shared_commits: shared,
                jaccard: round2(shared as f64 / union as f64),
            }
        })
        .collect();
    hotspots.sort_by(|a, b| {
        b.shared_commits
            .cmp(&a.shared_commits)
            .then_with(|| b.jaccard.partial_cmp(&a.jaccard).unwrap_or(std::cmp::Ordering::Equal))
    });
    hotspots.truncate(max_pairs.max(1));

    (file_churn, hotspots)
}

fn analyze_module(file: &&IndexedFile, recent_commits: usize) -> ModuleArchMetric {
    let mut pub_tokens = 0usize;
    let mut total_fns = 0usize;
    let mut passthrough_fns = 0usize;

    if let Ok(ast) = syn::parse_file(&file.prod_code) {
        collect_module_ast_facts(&ast.items, &mut pub_tokens, &mut total_fns, &mut passthrough_fns);
    }

    let prod_tokens = file.prod_tokens.max(pub_tokens);
    let impl_tokens = prod_tokens.saturating_sub(pub_tokens);
    let depth_ratio = round2(impl_tokens as f64 / pub_tokens.max(1) as f64);
    let passthrough_ratio = if total_fns == 0 {
        0.0
    } else {
        round2(passthrough_fns as f64 / total_fns as f64)
    };
    let shallow_score = if total_fns < 3 {
        0.0
    } else {
        round2((100.0 * passthrough_ratio * (1.0 + total_fns as f64).ln()) / (1.0 + 0.25 * depth_ratio))
    };
    // Weight shallow suspects by recent commit churn (YAGNI leverage: hot shallow modules rank highest).
    let priority_score = round2(shallow_score * (1.0 + 0.35 * (recent_commits as f64).ln_1p()));

    ModuleArchMetric {
        file: file.path.clone(),
        prod_loc: file.prod_loc,
        prod_tokens,
        pub_tokens,
        depth_ratio,
        total_fns,
        passthrough_fns,
        passthrough_ratio,
        recent_commits,
        shallow_score,
        priority_score,
    }
}

fn collect_module_ast_facts(items: &[syn::Item], pub_tokens: &mut usize, total_fns: &mut usize, passthrough_fns: &mut usize) {
    for item in items {
        match item {
            syn::Item::Fn(f) => {
                if is_exposed_vis(&f.vis) {
                    *pub_tokens += count_stream_tokens(&f.sig.to_token_stream().to_string()) + 1;
                }
                *total_fns += 1;
                if is_passthrough_block(&f.block) {
                    *passthrough_fns += 1;
                }
            }
            syn::Item::Struct(s) => {
                if is_exposed_vis(&s.vis) {
                    *pub_tokens += count_stream_tokens(&s.to_token_stream().to_string());
                }
            }
            syn::Item::Enum(e) => {
                if is_exposed_vis(&e.vis) {
                    *pub_tokens += count_stream_tokens(&e.to_token_stream().to_string());
                }
            }
            syn::Item::Trait(t) => {
                if is_exposed_vis(&t.vis) {
                    *pub_tokens += count_stream_tokens(&t.to_token_stream().to_string());
                }
            }
            syn::Item::Type(ty) => {
                if is_exposed_vis(&ty.vis) {
                    *pub_tokens += count_stream_tokens(&ty.to_token_stream().to_string());
                }
            }
            syn::Item::Impl(imp) => {
                let is_trait_impl = imp.trait_.is_some();
                for sub in &imp.items {
                    if let syn::ImplItem::Fn(m) = sub {
                        if is_trait_impl || is_exposed_vis(&m.vis) {
                            *pub_tokens += count_stream_tokens(&m.sig.to_token_stream().to_string()) + 1;
                        }
                        *total_fns += 1;
                        if is_passthrough_block(&m.block) {
                            *passthrough_fns += 1;
                        }
                    }
                }
            }
            syn::Item::Mod(m) => {
                if let Some((_, sub_items)) = &m.content {
                    collect_module_ast_facts(sub_items, pub_tokens, total_fns, passthrough_fns);
                }
            }
            _ => {}
        }
    }
}

fn is_exposed_vis(vis: &syn::Visibility) -> bool {
    !matches!(vis, syn::Visibility::Inherited)
}

fn count_stream_tokens(s: &str) -> usize {
    tokenize_code(s).len()
}

fn is_passthrough_block(block: &syn::Block) -> bool {
    if block.stmts.is_empty() || block.stmts.len() > 2 {
        return false;
    }
    let mut probe = BranchAndCopyProbe::default();
    probe.visit_block(block);
    if probe.has_branch {
        return false;
    }
    block.stmts.len() == 1 || probe.field_accesses >= 3
}

#[derive(Default)]
struct BranchAndCopyProbe {
    has_branch: bool,
    field_accesses: usize,
}

impl<'ast> Visit<'ast> for BranchAndCopyProbe {
    fn visit_expr_if(&mut self, _: &'ast syn::ExprIf) {
        self.has_branch = true;
    }
    fn visit_expr_for_loop(&mut self, _: &'ast syn::ExprForLoop) {
        self.has_branch = true;
    }
    fn visit_expr_while(&mut self, _: &'ast syn::ExprWhile) {
        self.has_branch = true;
    }
    fn visit_expr_loop(&mut self, _: &'ast syn::ExprLoop) {
        self.has_branch = true;
    }
    fn visit_expr_field(&mut self, node: &'ast syn::ExprField) {
        self.field_accesses += 1;
        syn::visit::visit_expr_field(self, node);
    }
}

fn measure_concept_entropy(index: &WardIndex, globs: &[String], excl: &[String], concept: &str) -> ConceptEntropy {
    let needle = concept.to_ascii_lowercase();
    let mut zone_hits: BTreeMap<String, usize> = BTreeMap::new();
    for f in &index.files {
        if f.is_test_file || f.is_generated || f.is_exempt_data || !matches!(f.kind, FileKind::Rust | FileKind::Ts) {
            continue;
        }
        if !globs.is_empty() && f.kind == FileKind::Rust && (!any_glob_matches(globs, &f.path) || any_glob_matches(excl, &f.path)) {
            continue;
        }
        let hay = f.raw.to_ascii_lowercase();
        let hits = hay.matches(&needle).count();
        if hits > 0 {
            *zone_hits.entry(zone_of(&f.path)).or_insert(0) += hits;
        }
    }
    let total: usize = zone_hits.values().sum();
    let entropy_bits = if total == 0 {
        0.0
    } else {
        let h: f64 = zone_hits
            .values()
            .map(|&c| {
                let p = c as f64 / total as f64;
                -p * p.log2()
            })
            .sum();
        round3(h)
    };
    let effective_zones = if total == 0 { 0.0 } else { round2(2.0_f64.powf(entropy_bits)) };
    ConceptEntropy {
        concept: concept.to_owned(),
        touched_zones: zone_hits.len(),
        zone_hits,
        entropy_bits,
        effective_zones,
    }
}

fn zone_of(path: &str) -> String {
    let mut parts = path.split('/');
    match (parts.next(), parts.next()) {
        (Some(a), Some(b)) => format!("{a}/{b}"),
        (Some(a), None) => a.to_owned(),
        _ => String::new(),
    }
}

fn round2(v: f64) -> f64 {
    (v * 100.0).round() / 100.0
}

fn round3(v: f64) -> f64 {
    (v * 1000.0).round() / 1000.0
}

#[cfg(test)]
mod tests {
    use super::*;

    fn mk_rust_file(path: &str, code: &str) -> IndexedFile {
        let toks = tokenize_code(code).len();
        IndexedFile {
            path: path.to_owned(),
            kind: FileKind::Rust,
            byte_len: code.len(),
            raw: code.to_owned(),
            no_comments: code.to_owned(),
            prod_code: code.to_owned(),
            is_cfg_test_excluded: false,
            is_test_file: false,
            is_generated: false,
            is_exempt_data: false,
            prod_loc: code.lines().filter(|l| !l.trim().is_empty()).count(),
            test_loc: 0,
            prod_tokens: toks,
            mutex_count: 0,
            rwlock_count: 0,
            fn_metrics: Vec::new(),
            struct_cohesion: Vec::new(),
            shingles: Vec::new(),
        }
    }

    #[test]
    fn evaluate_arch_and_verify_convergence_prove_deepening_reduces_lyapunov_energy() {
        let before_idx = WardIndex {
            files: vec![
                mk_rust_file(
                    "crates/a/src/adapter.rs",
                    r#"
                    pub struct MirrorDto { pub x: f64, pub y: f64, pub w: f64, pub h: f64 }
                    pub trait SingleHost {
                        fn m1(&self);
                        fn m2(&self);
                        fn m3(&self);
                        fn m4(&self);
                    }
                    pub struct ShallowAdapter(Inner);
                    impl SingleHost for ShallowAdapter {
                        fn m1(&self) { self.0.m1() }
                        fn m2(&self) { self.0.m2() }
                        fn m3(&self) { self.0.m3() }
                        fn m4(&self) { self.0.m4() }
                    }
                    "#,
                ),
                mk_rust_file(
                    "crates/b/src/dto.rs",
                    r#"
                    pub struct CanonicalRect { pub x: f64, pub y: f64, pub w: f64, pub h: f64 }
                    "#,
                ),
            ],
            cache_hits: 0,
            reindexed: 2,
            elapsed_ms: 1.0,
        };

        let after_idx = WardIndex {
            files: vec![mk_rust_file(
                "crates/b/src/deep.rs",
                r#"
                pub struct CanonicalRect { pub x: f64, pub y: f64, pub w: f64, pub h: f64 }
                pub fn solve_layout(items: &[CanonicalRect]) -> Vec<CanonicalRect> {
                    let mut out = Vec::with_capacity(items.len());
                    let mut cursor = 0.0;
                    for item in items {
                        if item.w > 0.0 && item.h > 0.0 {
                            out.push(CanonicalRect { x: cursor, y: item.y, w: item.w, h: item.h });
                            cursor += item.w + 12.0;
                        }
                    }
                    out
                }
                "#,
            )],
            cache_hits: 0,
            reindexed: 1,
            elapsed_ms: 1.0,
        };

        let before = evaluate_arch(None, &before_idx, &["crates/**/*.rs".to_owned()], Some("canonical"), 0, 10);
        let after = evaluate_arch(None, &after_idx, &["crates/**/*.rs".to_owned()], Some("canonical"), 0, 10);

        assert_eq!(before.summary.single_impl_trait_methods, 4);
        assert_eq!(before.summary.isomorphic_struct_pairs, 1);
        assert!(!before.shallow_suspects.is_empty());

        assert_eq!(after.summary.single_impl_trait_methods, 0);
        assert_eq!(after.summary.isomorphic_struct_pairs, 0);
        assert!(after.summary.aggregate_depth_ratio > before.summary.aggregate_depth_ratio);

        let verdict = verify_convergence(&before, &after);
        assert!(verdict.converged, "{verdict:?}");
        assert!(verdict.delta_energy < 0.0);
    }
}
