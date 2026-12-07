//! Unified `ward` CLI (`ward index | guard | doctor | clean | tend`).

use std::fs;
use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};
use std::time::Instant;

use clap::{Parser, Subcommand};
use v_ward::arch::{ArchSnapshot, evaluate_arch, verify_convergence};
use v_ward::clean::evaluate_clean;
use v_ward::config::{WardConfig, WardLock};
use v_ward::doctor::evaluate_doctor;
use v_ward::guard::evaluate_guard;
use v_ward::index::WardIndex;
use v_ward::tend::{FlowReport, RunOptions, check_docs_steward, print_plan, run_view, tighten_lock};

#[derive(Parser)]
#[command(name = "ward", about = "Declarative codebase governance engine (guard · doctor · clean · tend)")]
struct Cli {
    /// Repository root (defaults to parent directory containing `ward.toml` or current working directory).
    #[arg(long, global = true)]
    root: Option<PathBuf>,

    #[command(subcommand)]
    cmd: Cmd,
}

#[derive(Subcommand)]
enum Cmd {
    /// Build or incrementally refresh `.ward/index.v1`.
    Index,
    /// 保安: enforce boundaries, DAGs, forbidden patterns, security rules, SSOT, and ratchets.
    Guard {
        #[arg(long)]
        crate_budget: bool,
        #[arg(long)]
        json: bool,
    },
    /// 医生: numerical LOC/token battlefield ledger, file budgets, complexity/LCOM4, and hotspots.
    Doctor {
        #[arg(long)]
        strict: bool,
        #[arg(long)]
        hotspots: bool,
        #[arg(long)]
        json: bool,
    },
    /// 保洁: cross-file structural clone radar, retired relic sweep, and cache GC.
    Clean {
        #[arg(long)]
        strict: bool,
        #[arg(long)]
        gc: bool,
        #[arg(long)]
        json: bool,
    },
    /// 保姆: incremental task DAG runner, doc-budget/link steward, and `ward.lock` ratchet tightener.
    Tend {
        #[command(subcommand)]
        sub: TendSub,
    },
    /// Run Loom concurrency models for one package or the configured set.
    Loom {
        #[arg(short, long)]
        package: Option<String>,
    },
    /// 架构师: mathematical AST + git-history CT scan (depth, pass-through, single-adapter seams, mirror DTOs, entropy, co-change) + Lyapunov convergence proof.
    Arch {
        /// Optional target file globs (comma-separated); defaults to workspace Rust production crates.
        #[arg(long, value_delimiter = ',')]
        scope: Vec<String>,
        /// Optional domain concept keyword to compute scattering entropy H(c) and effective touch zones 2^H(c).
        #[arg(long)]
        concept: Option<String>,
        /// Number of recent non-merge git commits to weight YAGNI churn and cross-zone co-change locality.
        #[arg(long, default_value_t = 200)]
        commits: usize,
        /// Top N shallow/adapter suspect modules to display.
        #[arg(long, default_value_t = 12)]
        top: usize,
        /// Write snapshot JSON to disk for pre-refactoring baseline capture.
        #[arg(long)]
        save: Option<PathBuf>,
        /// Verify post-refactoring Lyapunov convergence (ΔE < 0, no new single-impl traits or mirror DTOs) against a saved baseline JSON.
        #[arg(long)]
        verify: Option<PathBuf>,
        #[arg(long)]
        json: bool,
    },
}

#[derive(Subcommand)]
enum TendSub {
    /// Execute a configured task view (`check`, `pr`, `release-check`, `ci`, `gen`, `gen-check`, `fix`).
    Run(TendViewArgs),
    /// Show which tasks a view selects and why, without running them.
    Plan(TendViewArgs),
    /// Re-run the last view, reusing tasks whose input fingerprints have not changed.
    Resume,
    /// Print the last run summary, slowest task first.
    Status,
    /// Explain why each task in the last run executed.
    Explain,
    /// Print one task's log from the last run.
    Log { task: String },
    /// Check documentation byte budgets, skill caps, and markdown relative links.
    Docs,
    /// Monotonically tighten shrink-only watermarks in `ward.lock` (`--init` to populate missing keys).
    Tighten {
        #[arg(long)]
        init: bool,
    },
}

#[derive(Parser, Clone)]
struct TendViewArgs {
    #[arg(default_value = "check")]
    view: String,
    #[arg(long, value_delimiter = ',')]
    only: Vec<String>,
    #[arg(long, value_delimiter = ',')]
    skip: Vec<String>,
    #[arg(long)]
    keep_going: bool,
    #[arg(long, default_value_t = 6)]
    jobs: usize,
    #[arg(long)]
    json: bool,
    #[arg(long, default_value = "origin/main")]
    base: String,
    #[arg(long)]
    all: bool,
    #[arg(long)]
    fresh: bool,
}

impl From<&TendViewArgs> for RunOptions {
    fn from(a: &TendViewArgs) -> Self {
        Self {
            view: a.view.clone(),
            only: a.only.clone(),
            skip: a.skip.clone(),
            keep_going: a.keep_going,
            jobs: a.jobs,
            json: a.json,
            base: a.base.clone(),
            all: a.all,
            fresh: a.fresh,
        }
    }
}

fn discover_root(explicit: Option<PathBuf>) -> PathBuf {
    if let Some(p) = explicit {
        return p;
    }
    let cwd = std::env::current_dir().unwrap_or_else(|_| PathBuf::from("."));
    let mut cur: &Path = &cwd;
    loop {
        if cur.join("ward.toml").is_file() {
            return cur.to_path_buf();
        }
        let Some(parent) = cur.parent() else { break };
        cur = parent;
    }
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .and_then(Path::parent)
        .map_or(cwd, Path::to_path_buf)
}

fn run_cli(cli: Cli) -> Result<i32, String> {
    let root = discover_root(cli.root);
    let cfg = WardConfig::load(&root)?;

    match cli.cmd {
        Cmd::Index => {
            let idx = WardIndex::load_or_build(&root, &cfg)?;
            println!(
                "ward index: {} files ready in {:.1}ms (cached={}, reindexed={})",
                idx.files.len(),
                idx.elapsed_ms,
                idx.cache_hits,
                idx.reindexed
            );
            Ok(0)
        }
        Cmd::Guard { crate_budget, json } => {
            let t0 = Instant::now();
            let idx = WardIndex::load_or_build(&root, &cfg)?;
            let lock = WardLock::load(&root)?;
            let out = evaluate_guard(&root, &idx, &cfg, &lock, crate_budget);
            let total_ms = t0.elapsed().as_secs_f64() * 1000.0;
            if json {
                println!("{}", serde_json::to_string_pretty(&out).map_err(|e| e.to_string())?);
            } else if out.violations.is_empty() {
                println!(
                    "ward guard: {} files ok in {:.1}ms (index={:.1}ms, cached={})",
                    out.files_scanned, total_ms, idx.elapsed_ms, idx.cache_hits
                );
            } else {
                eprintln!("ward guard: {} violation(s) in {:.1}ms:", out.violations.len(), total_ms);
                for v in &out.violations {
                    eprintln!("  [{}] {}:{}: {}\n    Fix: {}", v.rule, v.file, v.line, v.message, v.fix);
                }
            }
            Ok(if out.violations.is_empty() { 0 } else { 1 })
        }
        Cmd::Doctor { strict, hotspots, json } => {
            let t0 = Instant::now();
            let idx = WardIndex::load_or_build(&root, &cfg)?;
            let lock = WardLock::load(&root)?;
            let rep = evaluate_doctor(&root, &idx, &cfg, &lock, hotspots);
            let total_ms = t0.elapsed().as_secs_f64() * 1000.0;
            if json {
                println!("{}", serde_json::to_string_pretty(&rep).map_err(|e| e.to_string())?);
            } else {
                println!(
                    "ward doctor: {} prod files ({} LOC, {} tokens; test={} LOC) in {:.1}ms · locks(Mutex={}, RwLock={}, await-locked={})",
                    rep.total_prod_files,
                    rep.total_prod_loc,
                    rep.total_prod_tokens,
                    rep.total_test_loc,
                    total_ms,
                    rep.total_mutex,
                    rep.total_rwlock,
                    rep.await_while_locked_count
                );
                for b in &rep.battlefields {
                    let lock_str = b.lock_loc.map_or_else(String::new, |l| format!(" (lock <= {l})"));
                    println!(
                        "  {:<20} {:>4} files  {:>7} LOC{}  {:>8} tokens  target(-{}%)={}",
                        b.id, b.files, b.prod_loc, lock_str, b.prod_tokens, b.target_cut_pct, b.target_loc
                    );
                }
                if !rep.hotspots.is_empty() {
                    println!("\n  Top structural prescriptions:");
                    for h in &rep.hotspots {
                        println!("    score={:<5} {:<52} ({})", h.score, h.file, h.reason);
                    }
                }
                if !rep.budget_violations.is_empty() {
                    eprintln!("\n  Budget violations ({}):", rep.budget_violations.len());
                    for v in &rep.budget_violations {
                        eprintln!("    [{}] {}:{}: {}", v.rule, v.file, v.line, v.message);
                    }
                }
            }
            Ok(if strict && !rep.budget_violations.is_empty() { 1 } else { 0 })
        }
        Cmd::Clean { strict, gc, json } => {
            let t0 = Instant::now();
            let idx = WardIndex::load_or_build(&root, &cfg)?;
            let rep = evaluate_clean(&root, &idx, &cfg, gc);
            let total_ms = t0.elapsed().as_secs_f64() * 1000.0;
            if json {
                println!("{}", serde_json::to_string_pretty(&rep).map_err(|e| e.to_string())?);
            } else {
                println!(
                    "ward clean: {:.1}ms · clone_clusters={} (reclaimable ~{} LOC) · relics={} · gc_freed={}KB",
                    total_ms,
                    rep.clone_clusters.len(),
                    rep.total_reclaimable_clone_loc,
                    rep.relic_violations.len(),
                    rep.gc_removed_bytes / 1024
                );
                for c in rep.clone_clusters.iter().take(10) {
                    println!("  clone (~{} LOC): {}:{} <-> {}:{}", c.reclaimable_loc, c.file_a, c.line_a, c.file_b, c.line_b);
                }
                for v in &rep.relic_violations {
                    eprintln!("  [{}] {}:{}: {}", v.rule, v.file, v.line, v.message);
                }
            }
            Ok(if strict && !rep.relic_violations.is_empty() { 1 } else { 0 })
        }
        Cmd::Tend { sub } => match sub {
            TendSub::Run(a) => {
                let argv: Vec<String> = std::env::args().skip_while(|s| s != "run").skip(1).collect();
                run_view(&root, &cfg, &RunOptions::from(&a), argv)
            }
            TendSub::Plan(a) => print_plan(&root, &cfg, &RunOptions::from(&a)),
            TendSub::Resume => {
                let raw = fs::read_to_string(root.join(".ward/last.json")).map_err(|_| "ward tend resume: no previous run found".to_owned())?;
                let last: FlowReport = serde_json::from_str(&raw).map_err(|e| e.to_string())?;
                let parsed = TendViewArgs::parse_from(std::iter::once("run".to_owned()).chain(last.argv.clone()));
                run_view(&root, &cfg, &RunOptions::from(&parsed), last.argv)
            }
            TendSub::Status | TendSub::Explain => {
                let raw = fs::read_to_string(root.join(".ward/last.json")).map_err(|_| "ward tend: no previous run found".to_owned())?;
                let mut last: FlowReport = serde_json::from_str(&raw).map_err(|e| e.to_string())?;
                if matches!(sub, TendSub::Status) {
                    last.steps.sort_by(|a, b| b.secs.total_cmp(&a.secs));
                }
                println!("ward tend {} · {:.1}s · passed={}", last.run, last.wall_secs, last.passed);
                for s in &last.steps {
                    println!("  {:<22} {:>5.1}s  {:?}  ({})", s.id, s.secs, s.status, s.why);
                }
                Ok(0)
            }
            TendSub::Log { task } => {
                let raw = fs::read_to_string(root.join(".ward/last.json")).map_err(|_| "ward tend: no previous run found".to_owned())?;
                let last: FlowReport = serde_json::from_str(&raw).map_err(|e| e.to_string())?;
                let step = last.steps.iter().find(|s| s.id == task).ok_or_else(|| format!("unknown task `{task}`"))?;
                print!("{}", fs::read_to_string(&step.log).unwrap_or_default());
                Ok(0)
            }
            TendSub::Docs => {
                let idx = WardIndex::load_or_build(&root, &cfg)?;
                let viols = check_docs_steward(&root, &idx, &cfg);
                if viols.is_empty() {
                    println!("ward tend docs: budgets, skills, and markdown links ok");
                    Ok(0)
                } else {
                    for v in &viols {
                        eprintln!("  [{}] {}:{}: {}\n    Fix: {}", v.rule, v.file, v.line, v.message, v.fix);
                    }
                    Ok(1)
                }
            }
            TendSub::Tighten { init } => {
                let idx = WardIndex::load_or_build(&root, &cfg)?;
                let (_lock, changes) = tighten_lock(&root, &idx, &cfg, init)?;
                println!("ward tend tighten: updated {changes} watermark(s) in ward.lock");
                Ok(0)
            }
        },
        Cmd::Loom { package } => {
            let pkgs: Vec<String> = match package {
                Some(p) => vec![p],
                None => cfg.tend.loom_packages.clone(),
            };
            for pkg in &pkgs {
                let st = Command::new("cargo")
                    .args(["test", "--profile", "loom", "-p", pkg, "--features", "loom", "--lib", "loom_models"])
                    .current_dir(&root)
                    .status()
                    .map_err(|e| e.to_string())?;
                if !st.success() {
                    return Ok(st.code().unwrap_or(1));
                }
            }
            Ok(0)
        }
        Cmd::Arch {
            scope,
            concept,
            commits,
            top,
            save,
            verify,
            json,
        } => {
            let t0 = Instant::now();
            let idx = WardIndex::load_or_build(&root, &cfg)?;
            let snap = evaluate_arch(Some(&root), &idx, &scope, concept.as_deref(), commits, top);
            let total_ms = t0.elapsed().as_secs_f64() * 1000.0;

            if let Some(ref out_path) = save {
                let encoded = serde_json::to_string_pretty(&snap).map_err(|e| e.to_string())?;
                fs::write(out_path, encoded).map_err(|e| format!("ward arch: cannot write {}: {e}", out_path.display()))?;
            }

            if let Some(ref baseline_path) = verify {
                let raw = fs::read_to_string(baseline_path).map_err(|e| format!("ward arch: cannot read {}: {e}", baseline_path.display()))?;
                let before: ArchSnapshot = serde_json::from_str(&raw).map_err(|e| format!("ward arch: invalid baseline JSON: {e}"))?;
                let verdict = verify_convergence(&before, &snap);
                if json {
                    println!(
                        "{}",
                        serde_json::to_string_pretty(&serde_json::json!({ "snapshot": snap, "verdict": verdict })).map_err(|e| e.to_string())?
                    );
                } else {
                    print_arch_snapshot(&snap, total_ms);
                    println!(
                        "\n  Convergence verdict: {} (E: {:.2} -> {:.2}, ΔE={:+.2}, ΔD={:+.2}, Δτ={:+.2}, ΔU_trait={:+}, ΔK_iso={:+})",
                        if verdict.converged { "CONVERGED" } else { "DIVERGED" },
                        verdict.energy_before,
                        verdict.energy_after,
                        verdict.delta_energy,
                        verdict.delta_depth_ratio,
                        verdict.delta_passthrough_ratio,
                        verdict.delta_single_impl_trait_methods,
                        verdict.delta_isomorphic_pairs
                    );
                    for r in &verdict.reasons {
                        eprintln!("    reason: {r}");
                    }
                }
                return Ok(if verdict.converged { 0 } else { 1 });
            }

            if json {
                println!("{}", serde_json::to_string_pretty(&snap).map_err(|e| e.to_string())?);
            } else {
                print_arch_snapshot(&snap, total_ms);
            }
            Ok(0)
        }
    }
}

fn print_arch_snapshot(snap: &ArchSnapshot, total_ms: f64) {
    let s = &snap.summary;
    println!(
        "ward arch: {} files ({} LOC, {} tokens) in {:.1}ms · D={:.2} · τ={:.2} ({}/{}) · U_trait={} · K_iso={} · E={:.2}",
        s.files_analyzed,
        s.prod_loc,
        s.prod_tokens,
        total_ms,
        s.aggregate_depth_ratio,
        s.passthrough_ratio,
        s.passthrough_fns,
        s.total_fns,
        s.single_impl_trait_methods,
        s.isomorphic_struct_pairs,
        s.lyapunov_energy
    );
    if let Some(ref ce) = snap.concept_entropy {
        println!(
            "  Concept `{}`: {} touched zones · H={:.3} bits · N_eff(2^H)={:.2}",
            ce.concept, ce.touched_zones, ce.entropy_bits, ce.effective_zones
        );
    }
    if !snap.cochange_hotspots.is_empty() {
        println!("\n  Cross-zone git co-change hotspots (empirical Locality coupling):");
        for cc in &snap.cochange_hotspots {
            println!("    {:>3} commits (J={:.2})  {} <-> {}", cc.shared_commits, cc.jaccard, cc.zone_a, cc.zone_b);
        }
    }
    if !snap.shallow_suspects.is_empty() {
        println!("\n  Churn-weighted shallow / pass-through suspects (for LLM C1-C4 seam adjudication):");
        for m in &snap.shallow_suspects {
            println!(
                "    prio={:<6.1} (shallow={:<5.1}, commits={:>2}) D={:<5.2} τ={:<4.2} ({:>2}/{:<2} fns)  {}",
                m.priority_score, m.shallow_score, m.recent_commits, m.depth_ratio, m.passthrough_ratio, m.passthrough_fns, m.total_fns, m.file
            );
        }
    }
    if !snap.single_impl_traits.is_empty() {
        println!("\n  Single-impl traits (m >= 4, 1 prod impl):");
        for t in &snap.single_impl_traits {
            println!("    {t}");
        }
    }
    if !snap.isomorphic_pairs.is_empty() {
        println!("\n  Cross-crate isomorphic DTO pairs (Jaccard >= 0.80):");
        for p in &snap.isomorphic_pairs {
            println!("    {p}");
        }
    }
}

fn main() -> ExitCode {
    let cli = Cli::parse();
    match run_cli(cli) {
        Ok(code) => ExitCode::from(u8::try_from(code).unwrap_or(1)),
        Err(err) => {
            eprintln!("{err}");
            ExitCode::from(1)
        }
    }
}
