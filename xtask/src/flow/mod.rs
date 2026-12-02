//! `cargo xtask flow`: composes justfile atoms into views and runs them with visible progress, staged fail-fast,
//! parallel lanes, one Cargo process at a time, per-step logs and a report. `check` runs only what a change reads;
//! every view reuses a step that passed before with the same inputs. The justfile's `check`, `pr`, `ci`, `gen`,
//! `gen-check`, `fix`, `plan`, `resume`, `status`, `explain` and `log` recipes hand over to it.

mod graph;
mod record;
mod sched;
mod scope;
mod step;
mod view;

use std::collections::{BTreeMap, BTreeSet};
use std::fs;
use std::hash::{Hash, Hasher};
use std::path::Path;
use std::process::Command;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use clap::{Args, Parser, Subcommand};

use record::{History, Ledger, RunReport, Status, flow_dir, format_secs, lock_hash};
use sched::PlannedStep;
use step::StepId;
use view::View;

#[derive(Subcommand)]
pub enum FlowCmd {
    /// Run a view.
    Run(RunArgs),
    /// Show what a view would run, why, in which stage and lane, and how long it usually takes. Runs nothing.
    Plan(RunArgs),
    /// Run the last run's view again: steps that passed with the same inputs are reused, the rest run.
    Resume,
    /// Summarize the last run.
    Status,
    /// What the last run rebuilt, step by step.
    Explain,
    /// Print one step's log from the last run.
    Log { recipe: String },
}

#[derive(Args, Clone)]
pub struct RunArgs {
    view: View,
    /// Run only these lanes or atoms (and what they depend on).
    #[arg(long, value_delimiter = ',')]
    only: Vec<String>,
    /// Leave out these lanes or atoms.
    #[arg(long, value_delimiter = ',')]
    skip: Vec<String>,
    /// Keep running the steps that do not depend on a failed one.
    #[arg(long)]
    keep_going: bool,
    /// Steps at a time.
    #[arg(long, default_value_t = 6)]
    jobs: usize,
    /// Print the run report as JSON on stdout.
    #[arg(long)]
    json: bool,
    /// What `check` compares against to find the change it runs for.
    #[arg(long, default_value = "origin/main")]
    base: String,
    /// `check` runs every step, not only the ones the change reads.
    #[arg(long)]
    all: bool,
    /// Run every selected step, even one that passed before with the same inputs.
    #[arg(long)]
    fresh: bool,
}

/// `flow resume` reads a stored `flow run` argument list back through the same parser.
#[derive(Parser)]
struct StoredRun {
    #[command(flatten)]
    run: RunArgs,
}

pub fn run(root: &Path, cmd: FlowCmd) -> Result<i32, String> {
    match cmd {
        FlowCmd::Run(args) => {
            let argv: Vec<String> = std::env::args().skip_while(|a| a != "run").skip(1).collect();
            run_view(root, &args, argv)
        }
        FlowCmd::Plan(args) => plan(root, &args),
        FlowCmd::Resume => {
            let last = RunReport::read_last(root)?;
            let stored = StoredRun::try_parse_from(std::iter::once("resume".to_owned()).chain(last.argv.clone()))
                .map_err(|e| format!("flow: cannot read the last run's arguments: {e}"))?;
            eprintln!("flow resume: {} {}", last.view, last.argv.join(" "));
            run_view(root, &stored.run, last.argv)
        }
        FlowCmd::Status => status(root),
        FlowCmd::Explain => explain(root),
        FlowCmd::Log { recipe } => log(root, &recipe),
    }
}

/// The steps a run takes, each with its arguments and why it was selected, and the ones a scoped `check` leaves out.
struct Selection {
    steps: Vec<(StepId, Vec<String>, String)>,
    left_out: Vec<StepId>,
}

fn with_deps(mut set: BTreeSet<StepId>) -> BTreeSet<StepId> {
    let mut todo: Vec<StepId> = set.iter().copied().collect();
    while let Some(id) = todo.pop() {
        for dep in id.spec().deps {
            if set.insert(*dep) {
                todo.push(*dep);
            }
        }
    }
    set
}

fn select(root: &Path, args: &RunArgs) -> Result<Selection, String> {
    let matches = |id: StepId, names: &[String]| names.iter().any(|n| n == id.recipe() || n == id.spec().lane.name());
    for name in args.only.iter().chain(&args.skip) {
        let known = step::ALL.iter().any(|id| matches(*id, std::slice::from_ref(name)));
        if !known {
            return Err(format!("flow: `{name}` is neither a lane nor a gate atom (see `just --list`)"));
        }
    }
    let mut chosen: BTreeSet<StepId> = args.view.steps();
    if !args.only.is_empty() {
        chosen = with_deps(chosen.iter().copied().filter(|id| matches(*id, &args.only)).collect());
    }
    chosen.retain(|id| !matches(*id, &args.skip));

    let scoped = matches!(args.view, View::Check | View::Pr) && !args.all;
    let mut why: BTreeMap<StepId, String> = BTreeMap::new();
    let mut clippy_args = args.view.args(StepId::RustClippy);
    let mut test_args = args.view.args(StepId::RustTests);
    if scoped {
        let changed = scope::changed_files(root, &args.base)?;
        for id in &chosen {
            if let Some(reason) = scope::reason(*id, &changed) {
                why.insert(*id, reason);
            }
        }
        let needed = with_deps(why.keys().copied().collect());
        for id in &needed {
            why.entry(*id).or_insert_with(|| "another selected step needs it".to_owned());
        }
        if why.contains_key(&StepId::RustClippy) || why.contains_key(&StepId::RustTests) {
            let changed_rust = scope::changed_rust_packages(root, &changed)?;
            if why.contains_key(&StepId::RustClippy) {
                if !changed_rust.all && !changed_rust.packages.is_empty() {
                    clippy_args.push(changed_rust.packages.join(" "));
                } else if args.view == View::Check {
                    clippy_args.push(String::new());
                }
            }
            if why.contains_key(&StepId::RustTests) && !changed_rust.all && !changed_rust.packages.is_empty() {
                test_args.push(changed_rust.packages.join(" "));
            }
        }
        if args.view == View::Check && why.contains_key(&StepId::RustClippy) {
            clippy_args.push("--lib --bins".to_owned());
        }
    } else {
        if args.view == View::Check {
            clippy_args.push(String::new());
            clippy_args.push("--lib --bins".to_owned());
        }
        for id in &chosen {
            why.insert(*id, format!("the {} view runs every step", args.view.name()));
        }
    }
    let left_out = chosen.iter().copied().filter(|id| !why.contains_key(id)).collect();
    let steps = why
        .into_iter()
        .map(|(id, reason)| {
            let a = match id {
                StepId::RustClippy => clippy_args.clone(),
                StepId::RustTests => test_args.clone(),
                _ => args.view.args(id),
            };
            (id, a, reason)
        })
        .collect();
    Ok(Selection { steps, left_out })
}

fn preflight(root: &Path, steps: &[(StepId, Vec<String>, String)]) -> Result<(), String> {
    let recipes = graph::load(root)?;
    let broken = graph::violations(&recipes);
    if !broken.is_empty() {
        return Err(format!("flow: the step graph and the justfile disagree:\n  - {}", broken.join("\n  - ")));
    }
    let needs_nsh = steps.iter().any(|(id, _, _)| id.needs_nsh());
    if needs_nsh && !root.join(".tools/bin/nsh").exists() {
        return Err("flow: the mac, mobile and workbench-fixture steps need nsh, which this worktree has not installed: run `just nsh-install`".to_owned());
    }
    Ok(())
}

fn version_of(root: &Path, program: &str) -> String {
    Command::new(program)
        .arg("-V")
        .current_dir(root)
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_owned())
        .unwrap_or_default()
}

/// A step's inputs key: its command, the toolchain, and a fingerprint of the files it reads. Steps that write files
/// have none, so they always run.
fn inputs_keys(root: &Path, steps: &[(StepId, Vec<String>, String)], toolchain: &str) -> Result<BTreeMap<StepId, String>, String> {
    let mut fingerprints: BTreeMap<String, u64> = BTreeMap::new();
    let mut keys = BTreeMap::new();
    for (id, args, _) in steps {
        if id.writes() {
            continue;
        }
        let inputs = id.inputs();
        let which = match &inputs {
            scope::Inputs::Everything => "everything".to_owned(),
            scope::Inputs::Paths(groups) => format!("{:?}", groups),
        };
        let fingerprint = match fingerprints.get(&which) {
            Some(f) => *f,
            None => {
                let f = scope::fingerprint(root, &inputs)?;
                fingerprints.insert(which, f);
                f
            }
        };
        let mut hasher = std::collections::hash_map::DefaultHasher::new();
        (id.recipe(), args, toolchain, fingerprint).hash(&mut hasher);
        keys.insert(*id, format!("{:016x}", hasher.finish()));
    }
    Ok(keys)
}

fn run_view(root: &Path, args: &RunArgs, argv: Vec<String>) -> Result<i32, String> {
    let selection = select(root, args)?;
    preflight(root, &selection.steps)?;
    let history = History::load(root);
    let flow = flow_dir(root);
    let stamp = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
    let run_id = format!("{}-{stamp}", args.view.name());
    let dir = flow.join(&run_id);
    fs::create_dir_all(&dir).map_err(|e| format!("flow: cannot create {}: {e}", dir.display()))?;
    let cargo = version_of(root, "cargo");
    let rustc = version_of(root, "rustc");

    let mut ledger = Ledger::load(root);
    let keys = inputs_keys(root, &selection.steps, &format!("{cargo} {rustc}"))?;
    let steps: Vec<PlannedStep> = selection
        .steps
        .iter()
        .map(|(id, a, why)| PlannedStep {
            id: *id,
            args: a.clone(),
            why: why.clone(),
            reused_from: if args.fresh {
                None
            } else {
                keys.get(id).and_then(|k| ledger.passed_with(id.recipe(), k)).map(str::to_owned)
            },
        })
        .collect();
    let to_run: Vec<StepId> = steps.iter().filter(|p| p.reused_from.is_none()).map(|p| p.id).collect();

    eprintln!(
        "flow {} · {} steps ({} to run{}) · {}{}",
        args.view.name(),
        steps.len(),
        to_run.len(),
        if selection.left_out.is_empty() {
            String::new()
        } else {
            format!(", {} left out: the change does not reach them", selection.left_out.len())
        },
        cargo,
        estimate(&to_run, &history)
            .map(|d| format!(" · usually ~{}", format_secs(d)))
            .unwrap_or_default()
    );
    let plan = sched::Plan {
        steps,
        keep_going: args.keep_going,
        jobs: args.jobs.max(1),
        heavy: 2,
    };
    let started = Instant::now();
    let outcome = sched::run(root, &dir, &plan, &history)?;
    let wall = started.elapsed();

    for (p, s) in plan.steps.iter().zip(&outcome.steps) {
        if let (Status::Passed, Some(key)) = (&s.status, keys.get(&p.id)) {
            ledger.record(p.id.recipe().to_owned(), key.clone(), run_id.clone());
        }
    }
    ledger.save(root)?;

    let passed = outcome.steps.iter().all(|s| s.status.passed());
    let report = RunReport {
        run: run_id,
        view: args.view.name().to_owned(),
        cargo,
        rustc,
        lock: lock_hash(root),
        argv,
        passed,
        wall_secs: wall.as_secs_f64(),
        steps: outcome.steps,
    };
    report.write(&dir, &flow)?;
    History::append(root, &report.steps);
    summarize(&report, &dir);
    if args.json {
        println!("{}", serde_json::to_string_pretty(&report).map_err(|e| e.to_string())?);
    }
    Ok(if outcome.interrupted {
        130
    } else if passed {
        0
    } else {
        1
    })
}

fn summarize(report: &RunReport, dir: &Path) {
    for s in &report.steps {
        if matches!(s.status, Status::Failed { .. } | Status::TimedOut) {
            eprintln!("\n── {} failed ── last lines of {}", s.recipe, s.log.display());
            eprintln!("{}", sched::tail(&s.log));
            eprintln!("── rerun only this step: {}", s.rerun());
        }
    }
    let count = |f: fn(&Status) -> bool| report.steps.iter().filter(|s| f(&s.status)).count();
    eprintln!(
        "\nflow {} {} in {} · {} passed ({} reused), {} failed, {} skipped · report {}",
        report.view,
        if report.passed { "passed" } else { "FAILED" },
        format_secs(Duration::from_secs_f64(report.wall_secs)),
        count(Status::passed),
        count(|s| matches!(s, Status::Reused { .. })),
        count(|s| matches!(s, Status::Failed { .. } | Status::TimedOut)),
        count(|s| matches!(s, Status::Skipped { .. })),
        dir.join("report.json").display()
    );
    if !report.passed {
        eprintln!("after a fix, `just resume` runs this again and reuses every step whose inputs did not change");
    }
}

fn estimate(steps: &[StepId], history: &History) -> Option<Duration> {
    let mut cargo = Duration::ZERO;
    let mut other = Duration::ZERO;
    let mut known = false;
    for id in steps {
        let Some(d) = history.usual(id.recipe()) else { continue };
        known = true;
        if id.spec().resource == step::Resource::Cargo {
            cargo += d;
        } else {
            other = other.max(d);
        }
    }
    known.then(|| cargo.max(other))
}

fn plan(root: &Path, args: &RunArgs) -> Result<i32, String> {
    let selection = select(root, args)?;
    let mut steps = selection.steps.clone();
    steps.sort_by_key(|(id, _, _)| (id.spec().stage, id.spec().lane));
    let recipes = graph::load(root)?;
    let broken = graph::violations(&recipes);
    let history = History::load(root);
    println!("flow {} · {} steps", args.view.name(), steps.len());
    let mut stage = None;
    for (id, a, why) in &steps {
        let spec = id.spec();
        if stage != Some(spec.stage) {
            stage = Some(spec.stage);
            println!("\n{:?}", spec.stage);
        }
        let usual = history.usual(spec.recipe).map(format_secs).unwrap_or_else(|| "?".to_owned());
        let call = if a.is_empty() {
            spec.recipe.to_owned()
        } else {
            format!("{} {}", spec.recipe, a.join(" "))
        };
        println!(
            "  {:<34} {:<7} {:<6} {:>7}  {why}",
            call,
            spec.lane.name(),
            format!("{:?}", spec.resource).to_lowercase(),
            usual
        );
    }
    if !selection.left_out.is_empty() {
        let names: Vec<&str> = selection.left_out.iter().map(|id| id.recipe()).collect();
        println!("\nleft out (the change reaches nothing they read; --all runs them): {}", names.join(", "));
    }
    let ids: Vec<StepId> = steps.iter().map(|(id, _, _)| *id).collect();
    if let Some(d) = estimate(&ids, &history) {
        println!("\nusually ~{} (Cargo steps run one at a time; the rest overlap)", format_secs(d));
    }
    if !broken.is_empty() {
        println!("\nthe step graph and the justfile disagree:\n  - {}", broken.join("\n  - "));
        return Ok(1);
    }
    Ok(0)
}

fn status(root: &Path) -> Result<i32, String> {
    let report = RunReport::read_last(root)?;
    println!(
        "{} · {} · {} · {}",
        report.run,
        if report.passed { "passed" } else { "FAILED" },
        format_secs(Duration::from_secs_f64(report.wall_secs)),
        report.cargo
    );
    let mut steps: Vec<_> = report.steps.iter().collect();
    steps.sort_by(|a, b| b.secs.total_cmp(&a.secs));
    for s in steps {
        let mark = match &s.status {
            Status::Passed => "✔".to_owned(),
            Status::Failed { code } => format!("✘ exit {code}"),
            Status::TimedOut => "✘ timed out".to_owned(),
            Status::Skipped { reason } => format!("· {reason}"),
            Status::Reused { run } => format!("↺ reused from {run}"),
        };
        println!("  {:<26} {:>8}  {mark}", s.recipe, format_secs(Duration::from_secs_f64(s.secs)));
    }
    Ok(i32::from(!report.passed))
}

fn explain(root: &Path) -> Result<i32, String> {
    let report = RunReport::read_last(root)?;
    println!("{} · {} · {}", report.run, if report.passed { "passed" } else { "FAILED" }, report.cargo);
    let prev = RunReport::read_before(root, &report.run);
    // Why a step rebuilt dependencies, most specific cause first: a changed toolchain or lockfile, or this step not
    // finishing last time (stopped by a failure elsewhere), before blaming the Cargo cache.
    let why_deps = |recipe: &str| match &prev {
        None => "dependencies rebuilt; there is no earlier run to compare with".to_owned(),
        Some(p) if p.rustc.is_empty() => "dependencies rebuilt; the earlier run did not record its toolchain".to_owned(),
        Some(p) if p.rustc != report.rustc => format!("dependencies rebuilt: the toolchain changed ({} → {})", p.rustc, report.rustc),
        Some(p) if p.lock != report.lock => "dependencies rebuilt: Cargo.lock changed since the run before".to_owned(),
        Some(p) => match p.steps.iter().find(|s| s.recipe == recipe).map(|s| &s.status) {
            Some(Status::Passed) => {
                "dependencies rebuilt although this step passed last time with the same Cargo.lock and toolchain: the Cargo cache evicted them".to_owned()
            }
            Some(_) => format!(
                "dependencies rebuilt: this step did not finish in the run before ({}), so it went on building",
                p.run
            ),
            None => format!("dependencies rebuilt: the run before ({}) did not run this step", p.run),
        },
    };
    let mut cargo_secs = 0.0;
    for s in &report.steps {
        let deps = s.compiled.iter().filter(|c| c.starts_with("dep:")).count();
        let own: Vec<&str> = s.compiled.iter().filter(|c| !c.starts_with("dep:")).map(String::as_str).collect();
        if s.compiled.is_empty() {
            continue;
        }
        cargo_secs += s.secs;
        println!(
            "  {:<22} {:>8}  rebuilt {} crates ({deps} dependencies){}  [ran because: {}]",
            s.recipe,
            format_secs(Duration::from_secs_f64(s.secs)),
            s.compiled.len(),
            if own.is_empty() { String::new() } else { format!(": {}", own.join(", ")) },
            s.why
        );
        if deps > 0 {
            println!("  {:<22} {:>8}  {}", "", "", why_deps(&s.recipe));
        }
    }
    println!(
        "\nsteps that compiled took {} of the {} run",
        format_secs(Duration::from_secs_f64(cargo_secs)),
        format_secs(Duration::from_secs_f64(report.wall_secs))
    );
    Ok(0)
}

fn log(root: &Path, recipe: &str) -> Result<i32, String> {
    let report = RunReport::read_last(root)?;
    let Some(step) = report.steps.iter().find(|s| s.recipe == recipe) else {
        return Err(format!("flow: the last run ({}) has no step `{recipe}`", report.run));
    };
    let text = fs::read_to_string(&step.log).map_err(|e| format!("flow: cannot read {}: {e}", step.log.display()))?;
    print!("{text}");
    eprintln!("── {} · rerun: {}", step.log.display(), step.rerun());
    Ok(0)
}
