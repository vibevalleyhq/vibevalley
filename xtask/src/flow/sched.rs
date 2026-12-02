//! Runs the selected steps: in stage order, each when its deps passed and its resources are free, every one in a
//! process group of its own so a stop (failure, time limit, Ctrl-C) ends its whole tree and leaves nothing running.

use std::collections::{BTreeMap, BTreeSet};
use std::fs::{self, File};
use std::io::{IsTerminal, Write};
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::thread;
use std::time::{Duration, Instant};

use super::record::{History, Status, StepReport, compiled_in, format_secs};
use super::step::{Resource, StepId};

const TICK: Duration = Duration::from_millis(100);
const HEARTBEAT: Duration = Duration::from_secs(30);
const KILL_GRACE: Duration = Duration::from_secs(3);
const UNKNOWN_ESTIMATE: Duration = Duration::from_secs(10);
const TAIL_LINES: usize = 40;

static INTERRUPTED: AtomicBool = AtomicBool::new(false);

extern "C" fn on_interrupt(_: libc::c_int) {
    INTERRUPTED.store(true, Ordering::SeqCst);
}

pub struct Plan {
    pub steps: Vec<PlannedStep>,
    pub keep_going: bool,
    pub jobs: usize,
    pub heavy: usize,
}

pub struct PlannedStep {
    pub id: StepId,
    pub args: Vec<String>,
    /// Why the view selected it.
    pub why: String,
    /// The run it passed in with the same inputs, when it is reused instead of run.
    pub reused_from: Option<String>,
}

struct Running {
    child: Child,
    started: Instant,
    limit: Duration,
    beat: Instant,
}

enum State {
    Pending,
    Running(Running),
    Done(Status, Duration),
}

pub struct Outcome {
    pub steps: Vec<StepReport>,
    pub interrupted: bool,
}

pub fn run(root: &Path, dir: &Path, plan: &Plan, history: &History) -> Result<Outcome, String> {
    // SAFETY: the handler only stores to an atomic, which is async-signal-safe.
    unsafe {
        libc::signal(libc::SIGINT, on_interrupt as *const () as libc::sighandler_t);
        libc::signal(libc::SIGTERM, on_interrupt as *const () as libc::sighandler_t);
    }
    let selected: BTreeSet<StepId> = plan.steps.iter().map(|p| p.id).collect();
    let args: BTreeMap<StepId, Vec<String>> = plan.steps.iter().map(|p| (p.id, p.args.clone())).collect();
    let mut states: BTreeMap<StepId, State> = selected.iter().map(|id| (*id, State::Pending)).collect();
    let mut out = Progress::new(plan.steps.len(), history);
    for p in &plan.steps {
        if let Some(run) = &p.reused_from {
            let status = Status::Reused { run: run.clone() };
            out.finished(p.id, &status, Duration::ZERO);
            states.insert(p.id, State::Done(status, Duration::ZERO));
        }
    }
    let started = Instant::now();
    let mut stop: Option<String> = None;
    let xtask_bin = root.join("target").join("debug").join("xtask");

    loop {
        if INTERRUPTED.load(Ordering::SeqCst) && stop.is_none() {
            stop = Some("interrupted".to_owned());
        }

        let ids: Vec<StepId> = states.keys().copied().collect();
        for id in &ids {
            let State::Running(r) = states.get_mut(id).expect("state") else { continue };
            let finished = match r.child.try_wait() {
                Ok(Some(status)) => Some(match status.code() {
                    Some(0) => Status::Passed,
                    Some(code) => Status::Failed { code },
                    None => Status::Failed { code: -1 },
                }),
                Ok(None) if r.started.elapsed() > r.limit => {
                    kill_group(&mut r.child);
                    Some(Status::TimedOut)
                }
                Ok(None) => {
                    if r.beat.elapsed() >= HEARTBEAT {
                        r.beat = Instant::now();
                        out.heartbeat(*id, r.started.elapsed());
                    }
                    None
                }
                Err(err) => return Err(format!("flow: cannot wait for {}: {err}", id.recipe())),
            };
            if let Some(status) = finished {
                let took = r.started.elapsed();
                if !status.passed() && !plan.keep_going && stop.is_none() {
                    stop = Some(format!("{} did not pass", id.recipe()));
                }
                out.finished(*id, &status, took);
                states.insert(*id, State::Done(status, took));
            }
        }

        if let Some(reason) = &stop {
            for (id, state) in states.iter_mut() {
                match state {
                    State::Running(r) => {
                        kill_group(&mut r.child);
                        let took = r.started.elapsed();
                        let status = Status::Skipped {
                            reason: format!("stopped: {reason}"),
                        };
                        out.finished(*id, &status, took);
                        *state = State::Done(status, took);
                    }
                    State::Pending => {
                        *state = State::Done(
                            Status::Skipped {
                                reason: format!("not started: {reason}"),
                            },
                            Duration::ZERO,
                        )
                    }
                    State::Done(..) => {}
                }
            }
        }

        // Steps that can no longer run: a dep or an earlier stage did not pass.
        let mut blocked = Vec::new();
        for (id, state) in &states {
            if !matches!(state, State::Pending) {
                continue;
            }
            if let Some(reason) = blocked_by(*id, &states) {
                blocked.push((*id, reason));
            }
        }
        for (id, reason) in blocked {
            let status = Status::Skipped { reason };
            out.finished(id, &status, Duration::ZERO);
            states.insert(id, State::Done(status, Duration::ZERO));
        }

        let running: Vec<StepId> = states.iter().filter(|(_, s)| matches!(s, State::Running(_))).map(|(id, _)| *id).collect();
        let mut cargo_busy = running.iter().any(|id| id.spec().resource == Resource::Cargo);
        let mut heavy = running.iter().filter(|id| id.spec().resource == Resource::Heavy).count();
        let mut slots = plan.jobs.saturating_sub(running.len());

        let mut ready: Vec<StepId> = states
            .iter()
            .filter(|(id, s)| matches!(s, State::Pending) && is_ready(**id, &states))
            .map(|(id, _)| *id)
            .collect();
        // Longest first, so the critical path starts as early as it can.
        ready.sort_by_key(|id| std::cmp::Reverse(history.usual(id.recipe()).unwrap_or(UNKNOWN_ESTIMATE)));
        for id in ready {
            if slots == 0 {
                break;
            }
            match id.spec().resource {
                Resource::Cargo if cargo_busy => continue,
                Resource::Heavy if heavy >= plan.heavy => continue,
                Resource::Cargo => cargo_busy = true,
                Resource::Heavy => heavy += 1,
                Resource::Light => {}
            }
            let log = dir.join(format!("{}.log", id.recipe()));
            let child = spawn(root, &xtask_bin, id, &args[&id], &log)?;
            out.started(id);
            let now = Instant::now();
            states.insert(
                id,
                State::Running(Running {
                    child,
                    started: now,
                    limit: history.limit(id.recipe()),
                    beat: now,
                }),
            );
            slots -= 1;
        }

        if states.values().all(|s| matches!(s, State::Done(..))) {
            break;
        }
        out.tick(started.elapsed(), &states);
        pause();
    }
    out.clear_line();

    let steps = plan
        .steps
        .iter()
        .map(|p| {
            let id = &p.id;
            let State::Done(status, took) = &states[id] else {
                unreachable!("every step is done")
            };
            let spec = id.spec();
            StepReport {
                recipe: spec.recipe.to_owned(),
                args: p.args.clone(),
                lane: spec.lane.name().to_owned(),
                stage: format!("{:?}", spec.stage).to_lowercase(),
                status: status.clone(),
                secs: took.as_secs_f64(),
                log: dir.join(format!("{}.log", spec.recipe)),
                compiled: compiled_in(&dir.join(format!("{}.log", spec.recipe))),
                why: p.why.clone(),
            }
        })
        .collect();
    Ok(Outcome {
        steps,
        interrupted: INTERRUPTED.load(Ordering::SeqCst),
    })
}

fn is_ready(id: StepId, states: &BTreeMap<StepId, State>) -> bool {
    let deps_ok = id.spec().deps.iter().all(|d| match states.get(d) {
        Some(State::Done(s, _)) => s.passed(),
        Some(_) => false,
        None => true,
    });
    let stage = id.spec().stage;
    let earlier_ok = states.iter().filter(|(o, _)| o.spec().stage < stage).all(|(_, s)| match s {
        State::Done(status, _) => status.passed(),
        _ => false,
    });
    deps_ok && earlier_ok
}

fn blocked_by(id: StepId, states: &BTreeMap<StepId, State>) -> Option<String> {
    for d in id.spec().deps {
        if let Some(State::Done(s, _)) = states.get(d)
            && !s.passed()
        {
            return Some(format!("{} did not pass", d.recipe()));
        }
    }
    let stage = id.spec().stage;
    states.iter().find_map(|(o, s)| match s {
        State::Done(status, _) if o.spec().stage < stage && !status.passed() => Some(format!("an earlier stage did not pass ({})", o.recipe())),
        _ => None,
    })
}

fn spawn(root: &Path, xtask_bin: &Path, id: StepId, args: &[String], log: &Path) -> Result<Child, String> {
    let file = File::create(log).map_err(|e| format!("flow: cannot create {}: {e}", log.display()))?;
    let err = file.try_clone().map_err(|e| e.to_string())?;
    #[allow(clippy::disallowed_methods, reason = "xtask build scheduler isolates child command groups for cancellation")]
    Command::new("just")
        .arg(id.recipe())
        .args(args)
        .current_dir(root)
        // The audits run the xtask binary the build-xtask step made, not `cargo xtask`, so they never wait on the
        // Cargo lock another step holds.
        .env("VV_XTASK", xtask_bin)
        .stdin(Stdio::null())
        .stdout(file)
        .stderr(err)
        .process_group(0)
        .spawn()
        .map_err(|e| format!("flow: cannot start `just {}`: {e}", id.recipe()))
}

#[allow(
    clippy::disallowed_methods,
    reason = "the flow is a synchronous process runner; it polls child processes between ticks"
)]
fn pause() {
    thread::sleep(TICK);
}

fn kill_group(child: &mut Child) {
    let Ok(pid) = libc::pid_t::try_from(child.id()) else { return };
    // SAFETY: killpg only sends a signal; the group is the one spawn() created for this child.
    unsafe { libc::killpg(pid, libc::SIGTERM) };
    let deadline = Instant::now() + KILL_GRACE;
    while Instant::now() < deadline {
        if matches!(child.try_wait(), Ok(Some(_))) {
            return;
        }
        pause();
    }
    // SAFETY: as above.
    unsafe { libc::killpg(pid, libc::SIGKILL) };
    let _ = child.wait();
}

/// Progress on stderr: on a terminal, finished steps as lines plus one live status line; elsewhere (agents, CI),
/// one line per event and a heartbeat for each long step.
struct Progress<'h> {
    tty: bool,
    total: usize,
    done: usize,
    history: &'h History,
}

impl<'h> Progress<'h> {
    fn new(total: usize, history: &'h History) -> Self {
        Progress {
            tty: std::io::stderr().is_terminal(),
            total,
            done: 0,
            history,
        }
    }

    fn started(&mut self, id: StepId) {
        if !self.tty {
            eprintln!("  ▶ {}", id.recipe());
        }
    }

    fn finished(&mut self, id: StepId, status: &Status, took: Duration) {
        self.done += 1;
        self.clear_line();
        let line = match status {
            Status::Passed => format!("  ✔ {} {}", id.recipe(), format_secs(took)),
            Status::Failed { code } => format!("  ✘ {} {} (exit {code})", id.recipe(), format_secs(took)),
            Status::TimedOut => format!("  ✘ {} timed out after {}", id.recipe(), format_secs(took)),
            Status::Skipped { reason } => format!("  · {} skipped: {reason}", id.recipe()),
            Status::Reused { run } => format!("  ↺ {} reused: nothing it reads changed since {run}", id.recipe()),
        };
        eprintln!("{line}");
    }

    fn heartbeat(&mut self, id: StepId, took: Duration) {
        if self.tty {
            return;
        }
        let usual = self
            .history
            .usual(id.recipe())
            .map(|u| format!(" (usually {})", format_secs(u)))
            .unwrap_or_default();
        eprintln!("  … still running {} {}{usual}", id.recipe(), format_secs(took));
    }

    fn tick(&mut self, elapsed: Duration, states: &BTreeMap<StepId, State>) {
        if !self.tty {
            return;
        }
        let running: Vec<String> = states
            .iter()
            .filter_map(|(id, s)| match s {
                State::Running(r) => Some(format!("{} {}", id.recipe(), format_secs(r.started.elapsed()))),
                _ => None,
            })
            .collect();
        let left = eta(states, self.history).map(|d| format!(" · ~{} left", format_secs(d))).unwrap_or_default();
        let mut line = format!("[{}/{}] {}{left} · {}", self.done, self.total, format_secs(elapsed), running.join(", "));
        let width = terminal_width();
        if line.chars().count() > width {
            line = line.chars().take(width.saturating_sub(1)).collect::<String>() + "…";
        }
        eprint!("\r\x1b[2K{line}");
        let _ = std::io::stderr().flush();
    }

    fn clear_line(&self) {
        if self.tty {
            eprint!("\r\x1b[2K");
        }
    }
}

/// Remaining time: Cargo steps run one at a time, so their estimates add up; the other steps overlap, so the
/// longest one counts. Unknown steps count as ten seconds.
fn eta(states: &BTreeMap<StepId, State>, history: &History) -> Option<Duration> {
    let mut cargo = Duration::ZERO;
    let mut other = Duration::ZERO;
    let mut any = false;
    for (id, s) in states {
        let usual = history.usual(id.recipe());
        any |= usual.is_some();
        let est = usual.unwrap_or(UNKNOWN_ESTIMATE);
        let left = match s {
            State::Pending => est,
            State::Running(r) => est.saturating_sub(r.started.elapsed()),
            State::Done(..) => continue,
        };
        if id.spec().resource == Resource::Cargo {
            cargo += left;
        } else {
            other = other.max(left);
        }
    }
    any.then(|| cargo.max(other))
}

fn terminal_width() -> usize {
    // SAFETY: TIOCGWINSZ fills a winsize the call owns; a failure leaves the default.
    let mut ws: libc::winsize = unsafe { std::mem::zeroed() };
    let ok = unsafe { libc::ioctl(libc::STDERR_FILENO, libc::TIOCGWINSZ, &mut ws) } == 0;
    if ok && ws.ws_col > 0 { usize::from(ws.ws_col) } else { 100 }
}

/// The last lines of a step's log, for the failure summary.
pub fn tail(log: &PathBuf) -> String {
    let text = fs::read_to_string(log).unwrap_or_default();
    let lines: Vec<&str> = text.lines().collect();
    lines[lines.len().saturating_sub(TAIL_LINES)..].join("\n")
}
