//! `cargo xtask flow`: composes justfile atoms into views and runs them with visible progress, staged fail-fast,
//! parallel lanes, one Cargo process at a time, per-step logs and a report. The justfile's `check`, `pr`, `ci`,
//! `gen`, `gen-check`, `fix`, `plan`, `status` and `log` recipes hand over to it.

mod graph;
mod record;
mod sched;
mod step;
mod view;

use std::collections::BTreeSet;
use std::fs;
use std::path::Path;
use std::process::Command;
use std::time::{Duration, Instant, SystemTime, UNIX_EPOCH};

use clap::{Args, Subcommand};

use record::{History, RunReport, Status, flow_dir, format_secs};
use step::{Lane, StepId};
use view::View;

#[derive(Subcommand)]
pub enum FlowCmd {
    /// Run a view.
    Run(RunArgs),
    /// Show what a view would run, in which stage and lane, and how long it usually takes. Runs nothing.
    Plan(RunArgs),
    /// Summarize the last run.
    Status,
    /// Print one step's log from the last run.
    Log { recipe: String },
}

#[derive(Args)]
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
}

pub fn run(root: &Path, cmd: FlowCmd) -> Result<i32, String> {
    match cmd {
        FlowCmd::Run(args) => run_view(root, &args),
        FlowCmd::Plan(args) => plan(root, &args),
        FlowCmd::Status => status(root),
        FlowCmd::Log { recipe } => log(root, &recipe),
    }
}

fn select(args: &RunArgs) -> Result<Vec<(StepId, Vec<String>)>, String> {
    let matches = |id: StepId, names: &[String]| names.iter().any(|n| n == id.recipe() || n == id.spec().lane.name());
    for name in args.only.iter().chain(&args.skip) {
        let known = step::ALL.iter().any(|id| matches(*id, std::slice::from_ref(name)));
        if !known {
            return Err(format!("flow: `{name}` is neither a lane nor a gate atom (see `just --list`)"));
        }
    }
    let mut chosen: BTreeSet<StepId> = args.view.steps();
    if !args.only.is_empty() {
        let mut keep: BTreeSet<StepId> = chosen.iter().copied().filter(|id| matches(*id, &args.only)).collect();
        let mut todo: Vec<StepId> = keep.iter().copied().collect();
        while let Some(id) = todo.pop() {
            for dep in id.spec().deps {
                if keep.insert(*dep) {
                    todo.push(*dep);
                }
            }
        }
        chosen = keep;
    }
    chosen.retain(|id| !matches(*id, &args.skip));
    Ok(chosen.into_iter().map(|id| (id, args.view.args(id))).collect())
}

fn preflight(root: &Path, steps: &[(StepId, Vec<String>)]) -> Result<(), String> {
    let recipes = graph::load(root)?;
    let broken = graph::violations(&recipes);
    if !broken.is_empty() {
        return Err(format!("flow: the step graph and the justfile disagree:\n  - {}", broken.join("\n  - ")));
    }
    let needs_nsh = steps.iter().any(|(id, _)| matches!(id.spec().lane, Lane::Mac | Lane::Mobile));
    if needs_nsh && !root.join(".tools/bin/nsh").exists() {
        return Err("flow: the mac and mobile steps need nsh, which this worktree has not installed: run `just nsh-install`".to_owned());
    }
    Ok(())
}

fn cargo_version(root: &Path) -> String {
    Command::new("cargo")
        .arg("-V")
        .current_dir(root)
        .output()
        .ok()
        .map(|o| String::from_utf8_lossy(&o.stdout).trim().to_owned())
        .unwrap_or_default()
}

fn run_view(root: &Path, args: &RunArgs) -> Result<i32, String> {
    let steps = select(args)?;
    preflight(root, &steps)?;
    let history = History::load(root);
    let flow = flow_dir(root);
    let stamp = SystemTime::now().duration_since(UNIX_EPOCH).map(|d| d.as_secs()).unwrap_or(0);
    let run_id = format!("{}-{stamp}", args.view.name());
    let dir = flow.join(&run_id);
    fs::create_dir_all(&dir).map_err(|e| format!("flow: cannot create {}: {e}", dir.display()))?;
    let cargo = cargo_version(root);

    eprintln!(
        "flow {} · {} steps · {}{}",
        args.view.name(),
        steps.len(),
        cargo,
        estimate(&steps, &history)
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

    let passed = outcome.steps.iter().all(|s| s.status.passed());
    let report = RunReport {
        run: run_id,
        view: args.view.name().to_owned(),
        cargo,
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
        "\nflow {} {} in {} · {} passed, {} failed, {} skipped · report {}",
        report.view,
        if report.passed { "passed" } else { "FAILED" },
        format_secs(Duration::from_secs_f64(report.wall_secs)),
        count(Status::passed),
        count(|s| matches!(s, Status::Failed { .. } | Status::TimedOut)),
        count(|s| matches!(s, Status::Skipped { .. })),
        dir.join("report.json").display()
    );
}

fn estimate(steps: &[(StepId, Vec<String>)], history: &History) -> Option<Duration> {
    let mut cargo = Duration::ZERO;
    let mut other = Duration::ZERO;
    let mut known = false;
    for (id, _) in steps {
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
    let mut steps = select(args)?;
    steps.sort_by_key(|(id, _)| (id.spec().stage, id.spec().lane));
    let recipes = graph::load(root)?;
    let broken = graph::violations(&recipes);
    let history = History::load(root);
    println!("flow {} · {} steps", args.view.name(), steps.len());
    let mut stage = None;
    for (id, a) in &steps {
        let spec = id.spec();
        if stage != Some(spec.stage) {
            stage = Some(spec.stage);
            println!("\n{:?}", spec.stage);
        }
        let usual = history.usual(spec.recipe).map(format_secs).unwrap_or_else(|| "?".to_owned());
        let deps: Vec<&str> = spec.deps.iter().map(|d| d.recipe()).collect();
        let call = if a.is_empty() {
            spec.recipe.to_owned()
        } else {
            format!("{} {}", spec.recipe, a.join(" "))
        };
        println!(
            "  {:<28} {:<7} {:<6} {:>7}{}",
            call,
            spec.lane.name(),
            format!("{:?}", spec.resource).to_lowercase(),
            usual,
            if deps.is_empty() {
                String::new()
            } else {
                format!("  after {}", deps.join(", "))
            }
        );
    }
    if let Some(d) = estimate(&steps, &history) {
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
        };
        println!("  {:<26} {:>8}  {mark}", s.recipe, format_secs(Duration::from_secs_f64(s.secs)));
    }
    Ok(i32::from(!report.passed))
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
