//! Rust workspace checks and analysis tools (`cargo xtask`). Each gate command does one thing; the `justfile`
//! names it as an atom, and composing atoms is the job of the flow, not of a subcommand here.

pub mod arch_audit;
pub mod arch_metrics;
mod boundaries;
mod changed;
mod clean_cache;
mod codegraph;
mod deps;
mod deps_budget;
mod flow;
mod health;
mod map;
mod qa;
mod ratchets;
mod ssot;
mod trace;

use std::path::{Path, PathBuf};
use std::process::{Command, ExitCode};

use clap::{Args, Parser, Subcommand};

#[derive(Parser)]
#[command(
    name = "cargo xtask",
    bin_name = "cargo xtask",
    about = "Rust workspace checks (one job each) and analysis tools"
)]
struct Cli {
    #[command(subcommand)]
    command: Cmd,
}

#[derive(Subcommand)]
enum Cmd {
    /// Compose justfile atoms into a view and run it: progress, staged fail-fast, parallel lanes, logs, report.
    Flow {
        #[command(subcommand)]
        cmd: flow::FlowCmd,
    },
    /// Module boundaries: the flat DAG, gateway isolation and the {db,service} data edge.
    Boundaries,
    /// Async and concurrency ratchets.
    Ratchets,
    /// Third-party crates the macOS build compiles, and how many in more than one version, against exact ceilings.
    DepsBudget,
    /// Check that the generated TypeScript contract matches crates/protocol, or write it with --write.
    Protocol {
        #[arg(long)]
        write: bool,
    },
    /// Check that apps/mac/ui/infra/rich.gen.ts matches crates/rich metadata, or write it with --write.
    Rich {
        #[arg(long)]
        write: bool,
    },
    /// Loom models of the concurrent state machines, for one package or for all of them.
    Loom {
        #[arg(short, long)]
        package: Option<String>,
    },
    /// Server architecture rules and the lock report.
    #[command(disable_help_flag = true)]
    ArchAudit(Passthrough),
    /// Architectural metrics, hotspots and diagnostics.
    #[command(disable_help_flag = true)]
    Diagnose(Passthrough),
    /// Rust AST system health checkup (locked state machines, LCOM4, risky async fns, single-impl traits, swallowed errors).
    #[command(disable_help_flag = true)]
    Health(Passthrough),
    /// Trace a contract symbol, op or slice across the layers.
    #[command(disable_help_flag = true)]
    Trace(Passthrough),
    /// Module facades, pub surface and fn complexity.
    #[command(disable_help_flag = true)]
    Map(Passthrough),
    /// Module and crate dependency graph, cycles and UI layering.
    #[command(disable_help_flag = true)]
    Deps(Passthrough),
    /// Rust <-> TS SSOT drift and structural clones.
    #[command(disable_help_flag = true)]
    Ssot(Passthrough),
    /// Cyclomatic complexity and coverage CRAP scores.
    #[command(disable_help_flag = true)]
    Crap(Passthrough),
    /// Structural clones within each language.
    #[command(disable_help_flag = true)]
    Dry(Passthrough),
    /// Hash-cached, coverage-gated mutation tests.
    #[command(disable_help_flag = true)]
    Mutate(Passthrough),
    /// Dependency rule, architecture lenses, UML export and viewer.
    #[command(disable_help_flag = true)]
    Uml(Passthrough),
    /// Changed Rust crates and their reverse dependents.
    #[command(disable_help_flag = true)]
    Changed(Passthrough),
    /// Remove local ephemeral build artifacts and flow logs (`--dry-run` to preview).
    CleanCache {
        #[arg(long)]
        dry_run: bool,
    },
}

/// A tool keeps its own option parser; everything after the subcommand goes to it unchanged.
#[derive(Args)]
struct Passthrough {
    #[arg(trailing_var_arg = true, allow_hyphen_values = true)]
    args: Vec<String>,
}

const LOOM_PACKAGES: [&str; 4] = ["vibevalley-kit", "vibevalley-oar", "vibevalley-machine", "vibevalley-server"];

fn workspace_root() -> PathBuf {
    Path::new(env!("CARGO_MANIFEST_DIR"))
        .parent()
        .expect("xtask lives directly under workspace root")
        .to_path_buf()
}

fn run_cargo(root: &Path, args: &[&str], extra_env: &[(&str, &str)]) -> Result<i32, String> {
    let mut cmd = Command::new("cargo");
    cmd.args(args).current_dir(root);
    for (k, v) in extra_env {
        cmd.env(k, v);
    }
    let status = cmd.status().map_err(|err| format!("failed to run cargo {}: {err}", args.join(" ")))?;
    Ok(status.code().unwrap_or(1))
}

fn loom(root: &Path, package: Option<&str>) -> Result<i32, String> {
    let packages = match package {
        Some(pkg) => vec![pkg],
        None => LOOM_PACKAGES.to_vec(),
    };
    for pkg in packages {
        let code = run_cargo(
            root,
            &["test", "--profile", "loom", "-p", pkg, "--features", "loom", "--lib", "loom_models"],
            &[],
        )?;
        if code != 0 {
            return Ok(code);
        }
    }
    Ok(0)
}

fn protocol(root: &Path, write: bool) -> Result<i32, String> {
    let args = ["test", "-p", "vibevalley-protocol", "--features", "ts-gen", "--test", "typescript"];
    let env: &[(&str, &str)] = if write { &[("VIBEVALLEY_WRITE_TS", "1")] } else { &[] };
    run_cargo(root, &args, env)
}

fn rich(root: &Path, write: bool) -> Result<i32, String> {
    use std::io::Write as _;
    use std::process::Stdio;

    let output = Command::new("cargo")
        .args(["run", "-q", "-p", "vibevalley-rich", "--features", "ts-gen", "--example", "export_rich_meta"])
        .current_dir(root)
        .output()
        .map_err(|err| format!("failed to run export_rich_meta: {err}"))?;
    if !output.status.success() {
        let _ = std::io::stderr().write_all(&output.stderr);
        return Ok(output.status.code().unwrap_or(1));
    }

    let mut cmd = Command::new("vpx");
    cmd.arg("scripts/gen/rich.ts").arg("--stdin");
    if !write {
        cmd.arg("--check");
    }
    let mut child = cmd
        .current_dir(root)
        .stdin(Stdio::piped())
        .spawn()
        .map_err(|err| format!("failed to run vpx scripts/gen/rich.ts: {err}"))?;
    if let Some(mut stdin) = child.stdin.take() {
        stdin
            .write_all(&output.stdout)
            .map_err(|err| format!("failed to pipe rich metadata to scripts/gen/rich.ts: {err}"))?;
    }
    let status = child.wait().map_err(|err| format!("failed to wait for scripts/gen/rich.ts: {err}"))?;
    Ok(status.code().unwrap_or(1))
}

fn dispatch(root: &Path, command: Cmd) -> Result<i32, String> {
    match command {
        Cmd::Flow { cmd } => flow::run(root, cmd),
        Cmd::Boundaries => boundaries::run(root),
        Cmd::Ratchets => ratchets::run(root),
        Cmd::DepsBudget => deps_budget::run(root),
        Cmd::Protocol { write } => protocol(root, write),
        Cmd::Rich { write } => rich(root, write),
        Cmd::Loom { package } => loom(root, package.as_deref()),
        Cmd::ArchAudit(p) => arch_audit::run(root, &p.args),
        Cmd::Diagnose(p) => arch_metrics::run(root, &p.args),
        Cmd::Health(p) => Ok(health::run(root, &p.args)),
        Cmd::Trace(p) => trace::run(root, &p.args),
        Cmd::Map(p) => map::run(root, &p.args),
        Cmd::Deps(p) => deps::run(root, &p.args),
        Cmd::Ssot(p) => ssot::run(root, &p.args),
        Cmd::Crap(p) => qa::crap::run(root, &p.args),
        Cmd::Dry(p) => qa::dry::run(root, &p.args),
        Cmd::Mutate(p) => qa::mutate::run(root, &p.args),
        Cmd::Uml(p) => qa::uml::run(root, &p.args),
        Cmd::Changed(p) => changed::run(root, &p.args),
        Cmd::CleanCache { dry_run } => clean_cache::run(root, dry_run),
    }
}

fn main() -> ExitCode {
    let cli = Cli::parse();
    match dispatch(&workspace_root(), cli.command) {
        Ok(code) => ExitCode::from(u8::try_from(code).unwrap_or(1)),
        Err(err) => {
            eprintln!("{err}");
            ExitCode::from(1)
        }
    }
}
