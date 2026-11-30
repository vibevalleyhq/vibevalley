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
const MIN_LIMIT: Duration = Duration::from_secs(2 * 60);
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
}

impl Status {
    pub fn passed(&self) -> bool {
        matches!(self, Status::Passed)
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
            if matches!(s.status, Status::Skipped { .. }) {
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
        h.medians.insert("slow".to_owned(), Duration::from_secs(300));
        assert_eq!(h.limit("fast"), MIN_LIMIT);
        assert_eq!(h.limit("slow"), Duration::from_secs(900));
        assert_eq!(h.limit("new"), DEFAULT_LIMIT);
    }

    #[test]
    fn secs_read_as_minutes_past_a_minute() {
        assert_eq!(format_secs(Duration::from_millis(4300)), "4.3s");
        assert_eq!(format_secs(Duration::from_secs(125)), "2m05s");
    }
}
