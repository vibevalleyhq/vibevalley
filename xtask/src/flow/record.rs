//! What a run leaves behind: `target/flow/<run>/` holds one log per step and `report.json`; `target/flow/last`
//! points at the latest run; `target/flow/history.jsonl` keeps every step's time across runs for ETAs and limits.

use std::collections::BTreeMap;
use std::fs::{self, OpenOptions};
use std::io::Write;
use std::path::{Path, PathBuf};
use std::time::Duration;

use serde::{Deserialize, Serialize};

/// How long a step may run before the flow stops it, when there is no history to go by.
pub const DEFAULT_LIMIT: Duration = Duration::from_secs(30 * 60);
// A limit catches a hung step, not a slow one: a step that is quick when warm can rebuild for minutes after a
// toolchain, lockfile or cache change, so no limit is shorter than this.
const MIN_LIMIT: Duration = Duration::from_secs(10 * 60);
const HISTORY_SAMPLES: usize = 10;

pub fn flow_dir(root: &Path) -> PathBuf {
    root.join("target").join("flow")
}

#[derive(Clone, Debug, Serialize, Deserialize, PartialEq, Eq)]
#[serde(tag = "status", rename_all = "kebab-case")]
pub enum Status {
    Passed,
    Failed {
        code: i32,
    },
    TimedOut,
    /// Not run: a dep or an earlier stage did not pass, or the run stopped first.
    Skipped {
        reason: String,
    },
    /// Not run again: it passed in `run` and nothing it reads has changed since.
    Reused {
        run: String,
    },
}

impl Status {
    /// Passed now or, with the same inputs, before: what lets the steps after it run.
    pub fn passed(&self) -> bool {
        matches!(self, Status::Passed | Status::Reused { .. })
    }
}

#[derive(Clone, Debug, Serialize, Deserialize)]
pub struct StepReport {
    pub recipe: String,
    pub args: Vec<String>,
    pub lane: String,
    pub stage: String,
    #[serde(flatten)]
    pub status: Status,
    pub secs: f64,
    pub log: PathBuf,
    /// Crates Cargo compiled or checked in this step, read from its log; `dep:` marks a third-party crate.
    #[serde(default)]
    pub compiled: Vec<String>,
    /// Why the view selected it: the changed file it reads, or that the view runs every step.
    #[serde(default)]
    pub why: String,
}

impl StepReport {
    /// The command that repeats only this step.
    pub fn rerun(&self) -> String {
        let mut cmd = format!("just {}", self.recipe);
        for a in &self.args {
            cmd.push(' ');
            cmd.push_str(a);
        }
        cmd
    }
}

#[derive(Debug, Serialize, Deserialize)]
pub struct RunReport {
    pub run: String,
    pub view: String,
    pub cargo: String,
    /// `rustc -V` and a hash of Cargo.lock: when either differs from the run before, dependencies rebuild on purpose.
    #[serde(default)]
    pub rustc: String,
    #[serde(default)]
    pub lock: String,
    /// The `flow run` arguments, so `just resume` can run the same selection again.
    #[serde(default)]
    pub argv: Vec<String>,
    pub passed: bool,
    pub wall_secs: f64,
    pub steps: Vec<StepReport>,
}

impl RunReport {
    pub fn write(&self, dir: &Path, flow: &Path) -> Result<(), String> {
        let json = serde_json::to_string_pretty(self).map_err(|e| e.to_string())?;
        fs::write(dir.join("report.json"), json).map_err(|e| format!("flow: cannot write report.json: {e}"))?;
        let last = flow.join("last");
        let _ = fs::remove_file(&last);
        std::os::unix::fs::symlink(dir, &last).map_err(|e| format!("flow: cannot link {}: {e}", last.display()))
    }

    pub fn read_last(root: &Path) -> Result<RunReport, String> {
        let path = flow_dir(root).join("last").join("report.json");
        let text = fs::read_to_string(&path).map_err(|_| format!("flow: no run yet ({} is missing)", path.display()))?;
        serde_json::from_str(&text).map_err(|e| format!("flow: cannot read {}: {e}", path.display()))
    }

    /// The run before `run`, if one left a report.
    pub fn read_before(root: &Path, run: &str) -> Option<RunReport> {
        let stamp = |name: &str| name.rsplit('-').next().and_then(|s| s.parse::<u64>().ok());
        let current = stamp(run)?;
        let previous = fs::read_dir(flow_dir(root))
            .ok()?
            .filter_map(|e| e.ok()?.file_name().into_string().ok())
            .filter_map(|name| Some((stamp(&name)?, name)))
            .filter(|(t, _)| *t < current)
            .max()?;
        let text = fs::read_to_string(flow_dir(root).join(previous.1).join("report.json")).ok()?;
        serde_json::from_str(&text).ok()
    }
}

#[derive(Serialize, Deserialize)]
struct Sample {
    recipe: String,
    secs: f64,
    passed: bool,
}

/// Median time of the recent passing runs of each recipe.
#[derive(Default)]
pub struct History {
    medians: BTreeMap<String, Duration>,
}

impl History {
    pub fn load(root: &Path) -> History {
        let Ok(text) = fs::read_to_string(flow_dir(root).join("history.jsonl")) else {
            return History::default();
        };
        let mut by_recipe: BTreeMap<String, Vec<f64>> = BTreeMap::new();
        for s in text.lines().filter_map(|l| serde_json::from_str::<Sample>(l).ok()) {
            if s.passed {
                by_recipe.entry(s.recipe).or_default().push(s.secs);
            }
        }
        let medians = by_recipe
            .into_iter()
            .map(|(recipe, all)| {
                let mut recent: Vec<f64> = all.iter().rev().take(HISTORY_SAMPLES).copied().collect();
                recent.sort_by(f64::total_cmp);
                (recipe, Duration::from_secs_f64(recent[recent.len() / 2]))
            })
            .collect();
        History { medians }
    }

    pub fn usual(&self, recipe: &str) -> Option<Duration> {
        self.medians.get(recipe).copied()
    }

    pub fn limit(&self, recipe: &str) -> Duration {
        match self.usual(recipe) {
            Some(d) => (d * 3).clamp(MIN_LIMIT, DEFAULT_LIMIT),
            None => DEFAULT_LIMIT,
        }
    }

    pub fn append(root: &Path, steps: &[StepReport]) {
        let Ok(mut file) = OpenOptions::new().create(true).append(true).open(flow_dir(root).join("history.jsonl")) else {
            return;
        };
        for s in steps {
            if matches!(s.status, Status::Skipped { .. } | Status::Reused { .. }) {
                continue;
            }
            let sample = Sample {
                recipe: s.recipe.clone(),
                secs: s.secs,
                passed: s.status.passed(),
            };
            if let Ok(line) = serde_json::to_string(&sample) {
                let _ = writeln!(file, "{line}");
            }
        }
    }
}

/// The crates a step's Cargo output says it compiled. A workspace crate prints its path, a dependency does not.
pub fn compiled_in(log: &Path) -> Vec<String> {
    let text = fs::read_to_string(log).unwrap_or_default();
    text.lines()
        .filter_map(|line| {
            let mut words = line.split_whitespace();
            let verb = words.next()?;
            if verb != "Compiling" && verb != "Checking" {
                return None;
            }
            let name = words.next()?;
            Some(if line.contains("(/") { name.to_owned() } else { format!("dep:{name}") })
        })
        .collect()
}

/// A fingerprint of Cargo.lock, to tell a dependency change from a cache eviction.
pub fn lock_hash(root: &Path) -> String {
    use std::hash::{Hash, Hasher};
    let mut hasher = std::collections::hash_map::DefaultHasher::new();
    fs::read(root.join("Cargo.lock")).unwrap_or_default().hash(&mut hasher);
    format!("{:016x}", hasher.finish())
}

/// Each step's inputs key from the run it last passed in: `target/flow/ledger.json`.
#[derive(Default, Serialize, Deserialize)]
pub struct Ledger {
    passed: BTreeMap<String, LedgerEntry>,
}

#[derive(Clone, Serialize, Deserialize)]
struct LedgerEntry {
    key: String,
    run: String,
}

impl Ledger {
    pub fn load(root: &Path) -> Ledger {
        fs::read_to_string(flow_dir(root).join("ledger.json"))
            .ok()
            .and_then(|t| serde_json::from_str(&t).ok())
            .unwrap_or_default()
    }

    pub fn save(&self, root: &Path) -> Result<(), String> {
        let json = serde_json::to_string_pretty(self).map_err(|e| e.to_string())?;
        fs::write(flow_dir(root).join("ledger.json"), json).map_err(|e| format!("flow: cannot write ledger.json: {e}"))
    }

    /// The run a step passed in with exactly this inputs key, if any.
    pub fn passed_with(&self, step: &str, key: &str) -> Option<&str> {
        self.passed.get(step).filter(|e| e.key == key).map(|e| e.run.as_str())
    }

    pub fn record(&mut self, step: String, key: String, run: String) {
        self.passed.insert(step, LedgerEntry { key, run });
    }
}

pub fn format_secs(d: Duration) -> String {
    let s = d.as_secs_f64();
    if s < 60.0 {
        format!("{s:.1}s")
    } else {
        let m = (s / 60.0).floor();
        format!("{m:.0}m{:02.0}s", s - m * 60.0)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn limits_follow_the_median_within_bounds() {
        let mut h = History::default();
        h.medians.insert("fast".to_owned(), Duration::from_secs(5));
        h.medians.insert("slow".to_owned(), Duration::from_secs(400));
        assert_eq!(h.limit("fast"), MIN_LIMIT);
        assert_eq!(h.limit("slow"), Duration::from_secs(1200));
        assert_eq!(h.limit("new"), DEFAULT_LIMIT);
    }

    #[test]
    fn compiled_crates_come_from_the_cargo_lines_of_a_log() {
        let dir = std::env::temp_dir().join(format!("flow-compiled-{}", std::process::id()));
        fs::create_dir_all(&dir).unwrap();
        let log = dir.join("rust-clippy.log");
        fs::write(
            &log,
            "   Compiling serde v1.0.229\n    Checking vibevalley-core v0.1.0 (/repo/crates/core)\n    Finished `dev` profile\n",
        )
        .unwrap();
        assert_eq!(compiled_in(&log), ["dep:serde", "vibevalley-core"]);
        fs::remove_dir_all(&dir).unwrap();
    }

    #[test]
    fn secs_read_as_minutes_past_a_minute() {
        assert_eq!(format_secs(Duration::from_millis(4300)), "4.3s");
        assert_eq!(format_secs(Duration::from_secs(125)), "2m05s");
    }
}
