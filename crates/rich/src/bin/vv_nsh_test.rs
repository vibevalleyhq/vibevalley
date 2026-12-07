//! Headless `nsh` test runner for `apps/mac/ui` with the real native `"vibevalley/rich"` UI set
//! (`VvCore`, `VvI18n`, `VvPinyin`, `VvRichExport`, and native widgets) registered alongside `nsh/base`.

use std::path::{Path, PathBuf};
use std::process::ExitCode;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Instant;

use nsh_core::element::Registry;
use nsh_core::element::description::SetDescription;
use nsh_engine::Bundle;
use nsh_testing::{Built, Compile, Entry, TestResult, TestRun, TestStatus, run_file, test_sets};

const SLOW_SUITES: &[&str] = &[
    "workspace/workspace.test.tsx",
    "app/interactions.test.tsx",
    "app/scenarios.test.tsx",
    "app/theme.test.tsx",
];

#[derive(Debug, thiserror::Error)]
enum RunnerError {
    #[error("{0} requires a value")]
    MissingOptionValue(String),
    #[error("invalid jobs count: {0}")]
    InvalidJobsCount(String),
    #[error("unknown option: {0}")]
    UnknownOption(String),
    #[error("unexpected argument: {0}")]
    UnexpectedArgument(String),
    #[error("{}: {source}", path.display())]
    Io {
        path: PathBuf,
        #[source]
        source: std::io::Error,
    },
    #[error("{}: {source}", entry.display())]
    Bundle {
        entry: PathBuf,
        #[source]
        source: nsh_bundler::BundleError,
    },
    #[error("{}: {source}", entry.display())]
    Compile {
        entry: PathBuf,
        #[source]
        source: nsh_js::JsError,
    },
    #[error("{}: {message}", entry.display())]
    Capabilities { entry: PathBuf, message: String },
}

struct Args {
    target: PathBuf,
    jobs: usize,
    filter: Option<String>,
}

fn parse_args() -> Result<Args, RunnerError> {
    let mut args = std::env::args().skip(1).peekable();
    if args.peek().is_some_and(|a| a == "test") {
        args.next();
    }
    let default_jobs = std::thread::available_parallelism().map(|n| n.get().clamp(4, 12)).unwrap_or(4);
    let mut target: Option<PathBuf> = None;
    let mut jobs = default_jobs;
    let mut filter: Option<String> = None;

    while let Some(arg) = args.next() {
        if arg == "-j" || arg == "--jobs" {
            let val = args.next().ok_or_else(|| RunnerError::MissingOptionValue(arg.clone()))?;
            jobs = val
                .parse::<usize>()
                .ok()
                .filter(|&n| n >= 1)
                .ok_or_else(|| RunnerError::InvalidJobsCount(val))?;
        } else if let Some(val) = arg.strip_prefix("--jobs=") {
            jobs = val
                .parse::<usize>()
                .ok()
                .filter(|&n| n >= 1)
                .ok_or_else(|| RunnerError::InvalidJobsCount(val.to_string()))?;
        } else if arg == "--filter" {
            filter = Some(args.next().ok_or_else(|| RunnerError::MissingOptionValue(arg))?);
        } else if let Some(val) = arg.strip_prefix("--filter=") {
            filter = Some(val.to_string());
        } else if arg.starts_with('-') {
            return Err(RunnerError::UnknownOption(arg));
        } else if target.is_none() {
            target = Some(PathBuf::from(arg));
        } else {
            return Err(RunnerError::UnexpectedArgument(arg));
        }
    }

    Ok(Args {
        target: target.unwrap_or_else(|| PathBuf::from(".")),
        jobs,
        filter,
    })
}

fn collect_test_files(root: &Path, dir: &Path, out: &mut Vec<PathBuf>) -> Result<(), RunnerError> {
    let entries = std::fs::read_dir(dir).map_err(|source| RunnerError::Io {
        path: dir.to_path_buf(),
        source,
    })?;
    for entry in entries {
        let entry = entry.map_err(|source| RunnerError::Io {
            path: dir.to_path_buf(),
            source,
        })?;
        let path = entry.path();
        let name = entry.file_name();
        let name = name.to_string_lossy();
        if path.is_dir() {
            if matches!(name.as_ref(), ".nsh" | "build" | "build-shell" | "node_modules" | ".git") {
                continue;
            }
            collect_test_files(root, &path, out)?;
        } else if name.ends_with(".test.ts") || name.ends_with(".test.tsx") {
            out.push(path);
        }
    }
    let _ = root;
    Ok(())
}

fn suite_priority(app_dir: &Path, path: &Path) -> (usize, String) {
    let rel = path.strip_prefix(app_dir).unwrap_or(path).to_string_lossy().replace('\\', "/");
    let bucket = SLOW_SUITES.iter().position(|s| *s == rel).unwrap_or_else(|| {
        if rel.ends_with(".test.tsx") {
            SLOW_SUITES.len()
        } else {
            SLOW_SUITES.len() + 1
        }
    });
    (bucket, rel)
}

fn find_app_dir(path: &Path) -> PathBuf {
    let start = if path.is_file() { path.parent().unwrap_or(Path::new(".")) } else { path };
    for ancestor in start.ancestors() {
        if ancestor.join("nsh.json").is_file() {
            return ancestor.to_path_buf();
        }
    }
    start.to_path_buf()
}

struct FileOutcome {
    rel: String,
    passed: usize,
    failed: usize,
    skipped: usize,
    elapsed_ms: u128,
    errors: Vec<String>,
}

fn format_failure(name: &str, result: &TestResult) -> String {
    let mut out = format!("  FAIL {name}");
    if let Some(failure) = &result.failure {
        out.push_str(&format!("\n    {}", failure.message));
        if let Some(stack) = &failure.stack {
            for line in stack.lines().take(8) {
                out.push_str(&format!("\n    {line}"));
            }
        }
    }
    out
}

fn test_file_of(entry: &Path) -> Option<PathBuf> {
    let code = std::fs::read_to_string(entry).ok()?;
    let mut lines = code.lines();
    if !lines.next()?.starts_with("// Made by `nsh test`") {
        return None;
    }
    let import = lines.next()?.strip_prefix("import ")?.strip_suffix(';')?;
    let path = PathBuf::from(serde_json::from_str::<String>(import).ok()?);
    if path.is_absolute() {
        Some(path)
    } else {
        entry.parent().map(|dir| dir.join(path))
    }
}

fn build_entry(entry: &Path, ui_sets: &[Registry], asset_root_from: Option<PathBuf>) -> Result<(Bundle, Option<String>, PathBuf), RunnerError> {
    let sets: Vec<SetDescription> = ui_sets.iter().flat_map(Registry::sets).map(SetDescription::from).collect();
    let bundle = nsh_bundler::bundle(&nsh_bundler::BundleOptions {
        entry: entry.to_path_buf(),
        minify: false,
        split: false,
        ui_sets: sets.clone(),
        development: true,
        asset_root_from,
        ..Default::default()
    })
    .map_err(|source| RunnerError::Bundle {
        entry: entry.to_path_buf(),
        source,
    })?;
    let bytecode = nsh_js::compile_bytecode_with(&bundle.code, false, &sets).map_err(|source| RunnerError::Compile {
        entry: entry.to_path_buf(),
        source,
    })?;
    let capabilities = bundle.capabilities.map(|c| c.to_json().to_string());
    // SAFETY: compiled by this runtime just now, from the app's sources.
    let app = unsafe { Bundle::bytecode(bytecode) }
        .with_capabilities_json(capabilities.as_deref())
        .map_err(|message| RunnerError::Capabilities {
            entry: entry.to_path_buf(),
            message,
        })?
        .with_links(bundle.links)
        .with_main_window(bundle.main_window.as_deref())
        .with_application(bundle.application.as_deref());
    Ok((app, bundle.source_map, bundle.asset_root))
}

fn compile_entry(entry: &Path, kind: Entry, ui_sets: &[Registry]) -> Result<Built, RunnerError> {
    let entry = if entry.is_dir() {
        nsh_bundler::app_dir::config_entry(entry)
            .ok()
            .flatten()
            .unwrap_or_else(|| entry.join(nsh_bundler::app_dir::ENTRY))
    } else {
        entry.to_owned()
    };
    let (bundle, source_map, asset_root) = match kind {
        Entry::App => build_entry(&entry, ui_sets, None)?,
        Entry::TestFile => {
            let mut sets = ui_sets.to_vec();
            sets.extend(test_sets());
            build_entry(&entry, &sets, test_file_of(&entry))?
        }
    };
    Ok(Built::Js {
        bundle: Box::new(bundle),
        source_map,
        asset_root,
    })
}

fn make_compiler(ui_sets: Vec<Registry>) -> Compile {
    Arc::new(move |entry: &Path, kind: Entry| match compile_entry(entry, kind, &ui_sets) {
        Ok(built) => Ok(built),
        Err(err) => Err(err.to_string()),
    })
}

fn main() -> ExitCode {
    let args = match parse_args() {
        Ok(a) => a,
        Err(msg) => {
            eprintln!("vv-nsh-test: {msg}");
            return ExitCode::from(2);
        }
    };

    let target = match std::fs::canonicalize(&args.target) {
        Ok(p) => p,
        Err(e) => {
            eprintln!("vv-nsh-test: {}: {e}", args.target.display());
            return ExitCode::from(2);
        }
    };
    let app_dir = find_app_dir(&target);
    let mut files = Vec::new();
    if target.is_file() {
        files.push(target);
    } else if let Err(msg) = collect_test_files(&app_dir, &target, &mut files) {
        eprintln!("vv-nsh-test: {msg}");
        return ExitCode::from(2);
    }
    if files.is_empty() {
        eprintln!("vv-nsh-test: no test files found under {}", app_dir.display());
        return ExitCode::from(1);
    }
    files.sort_by_key(|p| suite_priority(&app_dir, p));

    let ui_sets = vec![nsh_base::registry(), vibevalley_rich::registry()];
    let run = Arc::new(TestRun {
        ui_sets: ui_sets.clone(),
        compile: make_compiler(ui_sets),
        work_dir: app_dir.join(".nsh").join("test"),
        filter: args.filter,
        trace: None,
        host: None,
        target: None,
        page_host: None,
    });

    let started = Instant::now();
    let files = Arc::new(files);
    let cursor = Arc::new(AtomicUsize::new(0));
    let outcomes = Arc::new(Mutex::new(Vec::<FileOutcome>::with_capacity(files.len())));
    let worker_count = args.jobs.min(files.len()).max(1);

    std::thread::scope(|scope| {
        for _ in 0..worker_count {
            let files = Arc::clone(&files);
            let cursor = Arc::clone(&cursor);
            let outcomes = Arc::clone(&outcomes);
            let run = Arc::clone(&run);
            let app_dir = app_dir.clone();
            scope.spawn(move || {
                loop {
                    let idx = cursor.fetch_add(1, Ordering::Relaxed);
                    let Some(file) = files.get(idx) else {
                        break;
                    };
                    let rel = file.strip_prefix(&app_dir).unwrap_or(file).to_string_lossy().replace('\\', "/");
                    let t0 = Instant::now();
                    let mut passed = 0usize;
                    let mut failed = 0usize;
                    let mut skipped = 0usize;
                    let mut errors = Vec::new();
                    match run_file(&run, file, &mut |_res| {}) {
                        Ok(results) => {
                            for res in &results {
                                match res.status {
                                    TestStatus::Passed => passed += 1,
                                    TestStatus::Failed => {
                                        failed += 1;
                                        errors.push(format_failure(&res.name, res));
                                    }
                                    TestStatus::Skipped | TestStatus::Todo => skipped += 1,
                                }
                            }
                        }
                        Err(err) => {
                            failed += 1;
                            errors.push(format!("  LOAD ERROR {rel}: {err}"));
                        }
                    }
                    let elapsed_ms = t0.elapsed().as_millis();
                    let tag = if failed == 0 { "PASS" } else { "FAIL" };
                    println!("{tag} ({:.2}s) {rel}: {passed} passed, {failed} failed", elapsed_ms as f64 / 1000.0);
                    for err in &errors {
                        eprintln!("{err}");
                    }
                    outcomes.lock().unwrap().push(FileOutcome {
                        rel,
                        passed,
                        failed,
                        skipped,
                        elapsed_ms,
                        errors,
                    });
                }
            });
        }
    });

    let outcomes = outcomes.lock().unwrap();
    let total_passed: usize = outcomes.iter().map(|o| o.passed).sum();
    let total_failed: usize = outcomes.iter().map(|o| o.failed).sum();
    let total_skipped: usize = outcomes.iter().map(|o| o.skipped).sum();
    let failed_files: Vec<&FileOutcome> = outcomes.iter().filter(|o| o.failed > 0).collect();

    println!(
        "\n{total_passed} passed, {total_failed} failed, {total_skipped} skipped ({} files in {:.2}s)",
        outcomes.len(),
        started.elapsed().as_secs_f64()
    );

    if failed_files.is_empty() {
        ExitCode::SUCCESS
    } else {
        eprintln!("\nFailed suites ({}):", failed_files.len());
        for f in &failed_files {
            eprintln!("  - {} ({:.2}s)", f.rel, f.elapsed_ms as f64 / 1000.0);
            for err in &f.errors {
                eprintln!("{err}");
            }
        }
        ExitCode::from(1)
    }
}
