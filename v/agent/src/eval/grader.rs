//! Code-based, trajectory-based, and model-based evaluation graders.

use std::fs;
use std::path::{Component, Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use serde::{Deserialize, Serialize};
use serde_json::{Value, json};
use tokio::process::Command;

use crate::ai::CancelToken;
use crate::ai::types::{ChatRequest, Message, ModelClient, ResponseFormat};
use crate::core::extension::RubricVerdict;
use crate::extensions::grader::strip_json_fences;

use super::trace::TraceMetrics;

fn default_shell_timeout() -> u64 {
    60
}

fn default_min_calls() -> usize {
    1
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(tag = "kind", rename_all = "camelCase")]
pub enum GraderSpec {
    Shell {
        command: String,
        #[serde(default = "default_shell_timeout")]
        timeout_secs: u64,
    },
    FileExists {
        path: String,
    },
    FileContains {
        path: String,
        needle: String,
    },
    FileNotContains {
        path: String,
        needle: String,
    },
    OutputContains {
        needle: String,
    },
    ExpectedTool {
        name: String,
        #[serde(default = "default_min_calls")]
        min_calls: usize,
    },
    ForbiddenTool {
        name: String,
    },
    TrajectoryBounds {
        #[serde(default)]
        max_turns: Option<usize>,
        #[serde(default)]
        max_tool_errors: Option<usize>,
        #[serde(default)]
        max_repeated_loops: Option<usize>,
        #[serde(default)]
        max_cost_usd: Option<f64>,
        #[serde(default)]
        max_duration_ms: Option<i64>,
    },
    Rubric {
        markdown: String,
        #[serde(default)]
        model: Option<String>,
    },
}

#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct GraderResult {
    pub kind: String,
    pub passed: bool,
    pub summary: String,
    pub details: Value,
}

pub struct GradeContext<'a> {
    pub workspace: &'a Path,
    pub task_prompt: &'a str,
    pub final_output: &'a str,
    pub metrics: &'a TraceMetrics,
    pub judge_client: Option<Arc<dyn ModelClient>>,
    pub default_model: &'a str,
}

pub async fn evaluate_graders(specs: &[GraderSpec], ctx: &GradeContext<'_>) -> Vec<GraderResult> {
    let mut out = Vec::with_capacity(specs.len());
    for spec in specs {
        out.push(evaluate_one(spec, ctx).await);
    }
    out
}

async fn evaluate_one(spec: &GraderSpec, ctx: &GradeContext<'_>) -> GraderResult {
    match spec {
        GraderSpec::Shell { command, timeout_secs } => run_shell_grader(ctx.workspace, command, (*timeout_secs).max(1)).await,
        GraderSpec::FileExists { path } => match resolve_workspace_path(ctx.workspace, path) {
            Ok(target) => {
                let exists = target.exists();
                GraderResult {
                    kind: "fileExists".into(),
                    passed: exists,
                    summary: if exists {
                        format!("file exists: {path}")
                    } else {
                        format!("missing file: {path}")
                    },
                    details: json!({ "path": path, "exists": exists }),
                }
            }
            Err(err) => GraderResult {
                kind: "fileExists".into(),
                passed: false,
                summary: err.to_string(),
                details: json!({ "path": path }),
            },
        },
        GraderSpec::FileContains { path, needle } => check_file_needle(ctx.workspace, path, needle, true),
        GraderSpec::FileNotContains { path, needle } => check_file_needle(ctx.workspace, path, needle, false),
        GraderSpec::OutputContains { needle } => {
            let passed = ctx.final_output.contains(needle);
            GraderResult {
                kind: "outputContains".into(),
                passed,
                summary: if passed {
                    format!("output contains {:?}", needle)
                } else {
                    format!("output missing {:?}", needle)
                },
                details: json!({ "needle": needle }),
            }
        }
        GraderSpec::ExpectedTool { name, min_calls } => {
            let actual = ctx.metrics.tool_calls_by_name.get(name).copied().unwrap_or(0);
            let passed = actual >= *min_calls;
            GraderResult {
                kind: "expectedTool".into(),
                passed,
                summary: format!("tool `{name}` called {actual} time(s) (required >= {min_calls})"),
                details: json!({ "tool": name, "actual": actual, "minCalls": min_calls }),
            }
        }
        GraderSpec::ForbiddenTool { name } => {
            let actual = ctx.metrics.tool_calls_by_name.get(name).copied().unwrap_or(0);
            let passed = actual == 0;
            GraderResult {
                kind: "forbiddenTool".into(),
                passed,
                summary: if passed {
                    format!("forbidden tool `{name}` was not called")
                } else {
                    format!("forbidden tool `{name}` was called {actual} time(s)")
                },
                details: json!({ "tool": name, "actual": actual }),
            }
        }
        GraderSpec::TrajectoryBounds {
            max_turns,
            max_tool_errors,
            max_repeated_loops,
            max_cost_usd,
            max_duration_ms,
        } => {
            let mut failures = Vec::new();
            if let Some(max) = max_turns
                && ctx.metrics.turns > *max
            {
                failures.push(format!("turns {} > max {max}", ctx.metrics.turns));
            }
            if let Some(max) = max_tool_errors
                && ctx.metrics.tool_errors_total > *max
            {
                failures.push(format!("tool_errors {} > max {max}", ctx.metrics.tool_errors_total));
            }
            if let Some(max) = max_repeated_loops
                && ctx.metrics.repeated_tool_loops > *max
            {
                failures.push(format!("repeated_loops {} > max {max}", ctx.metrics.repeated_tool_loops));
            }
            if let Some(max) = max_cost_usd
                && ctx.metrics.cost_usd > *max
            {
                failures.push(format!("cost_usd {:.6} > max {max:.6}", ctx.metrics.cost_usd));
            }
            if let Some(max) = max_duration_ms
                && ctx.metrics.duration_ms > *max
            {
                failures.push(format!("duration_ms {} > max {max}", ctx.metrics.duration_ms));
            }
            let passed = failures.is_empty();
            GraderResult {
                kind: "trajectoryBounds".into(),
                passed,
                summary: if passed {
                    "all trajectory bounds satisfied".into()
                } else {
                    failures.join("; ")
                },
                details: json!({ "failures": failures }),
            }
        }
        GraderSpec::Rubric { markdown, model } => run_rubric_grader(ctx, markdown, model.as_deref()).await,
    }
}

fn check_file_needle(workspace: &Path, rel: &str, needle: &str, expect_present: bool) -> GraderResult {
    let kind = if expect_present { "fileContains" } else { "fileNotContains" };
    let target = match resolve_workspace_path(workspace, rel) {
        Ok(p) => p,
        Err(err) => {
            return GraderResult {
                kind: kind.into(),
                passed: false,
                summary: err.to_string(),
                details: json!({ "path": rel }),
            };
        }
    };
    let text = match fs::read_to_string(&target) {
        Ok(s) => s,
        Err(err) => {
            return GraderResult {
                kind: kind.into(),
                passed: !expect_present && err.kind() == std::io::ErrorKind::NotFound,
                summary: format!("read {rel}: {err}"),
                details: json!({ "path": rel }),
            };
        }
    };
    let contains = text.contains(needle);
    let passed = if expect_present { contains } else { !contains };
    GraderResult {
        kind: kind.into(),
        passed,
        summary: if passed {
            format!("{kind} check passed for {rel}")
        } else {
            format!("{kind} check failed for {rel}")
        },
        details: json!({ "path": rel, "needle": needle, "contains": contains }),
    }
}

#[derive(Debug, thiserror::Error)]
enum WorkspacePathError {
    #[error("absolute path is not allowed in workspace check: {0}")]
    Absolute(String),
    #[error("path escapes workspace: {0}")]
    EscapesWorkspace(String),
}

impl v_core::core::fault::Reportable for WorkspacePathError {
    fn error_class(&self) -> v_core::core::fault::ErrorClass {
        v_core::core::fault::ErrorClass::InvalidInput
    }
}

fn resolve_workspace_path(workspace: &Path, rel: &str) -> Result<PathBuf, WorkspacePathError> {
    let p = Path::new(rel);
    if p.is_absolute() {
        return Err(WorkspacePathError::Absolute(rel.to_owned()));
    }
    for comp in p.components() {
        if matches!(comp, Component::ParentDir | Component::Prefix(_) | Component::RootDir) {
            return Err(WorkspacePathError::EscapesWorkspace(rel.to_owned()));
        }
    }
    Ok(workspace.join(p))
}

async fn run_shell_grader(workspace: &Path, command: &str, timeout_secs: u64) -> GraderResult {
    let mut cmd = Command::new("sh");
    cmd.arg("-c").arg(command).current_dir(workspace);

    let output = match v_oar::run_output_with_timeout(cmd, Duration::from_secs(timeout_secs), Some(8192)).await {
        Ok(out) => out,
        Err(err) => {
            return GraderResult {
                kind: "shell".into(),
                passed: false,
                summary: format!("spawn failed: {err}"),
                details: json!({ "command": command }),
            };
        }
    };

    let out_str = output.stdout_lossy();
    let err_str = output.stderr_lossy();

    if output.timed_out {
        return GraderResult {
            kind: "shell".into(),
            passed: false,
            summary: format!("command timed out after {timeout_secs}s"),
            details: json!({ "command": command, "timedOut": true, "stdout": out_str, "stderr": err_str }),
        };
    }

    let code = output.code().unwrap_or(-1);
    let passed = output.success();
    GraderResult {
        kind: "shell".into(),
        passed,
        summary: if passed {
            format!("shell check exited 0: {command}")
        } else {
            format!("shell check exited {code}: {command}")
        },
        details: json!({ "command": command, "exitCode": code, "stdout": out_str, "stderr": err_str }),
    }
}

async fn run_rubric_grader(ctx: &GradeContext<'_>, markdown: &str, model_override: Option<&str>) -> GraderResult {
    let Some(judge) = &ctx.judge_client else {
        return GraderResult {
            kind: "rubric".into(),
            passed: false,
            summary: "no judge ModelClient available for rubric grader".into(),
            details: json!({}),
        };
    };

    let (deliverables, truncated) = collect_workspace_deliverables(ctx.workspace).await;
    let input = json!({
        "taskPrompt": ctx.task_prompt,
        "rubricMarkdown": markdown,
        "deliverables": deliverables,
        "evidenceTruncated": truncated,
        "candidateOutput": ctx.final_output,
    });
    let system = &crate::prompts::prompts().grader.eval_system;
    let req = ChatRequest {
        model: model_override.unwrap_or(ctx.default_model).to_owned(),
        messages: vec![Message::system(system), Message::user(input.to_string())],
        tools: vec![],
        effort: None,
        response_format: Some(ResponseFormat::JsonObject),
        ..Default::default()
    };
    let cancel = CancelToken::never();
    let mut noop = |_| {};
    match judge.complete_cancellable(&req, &cancel, &mut noop).await {
        Ok(resp) => {
            let raw = resp.message.content.unwrap_or_default();
            let clean = strip_json_fences(&raw);
            match serde_json::from_str::<RubricVerdict>(clean) {
                Ok(verdict) => GraderResult {
                    kind: "rubric".into(),
                    passed: verdict.satisfied,
                    summary: verdict.summary.clone(),
                    details: json!(verdict),
                },
                Err(err) => GraderResult {
                    kind: "rubric".into(),
                    passed: false,
                    summary: format!("invalid rubric JSON verdict: {err}"),
                    details: json!({ "raw": raw }),
                },
            }
        }
        Err(err) => GraderResult {
            kind: "rubric".into(),
            passed: false,
            summary: format!("judge request failed: {err}"),
            details: json!({}),
        },
    }
}

async fn collect_workspace_deliverables(workspace: &Path) -> (String, bool) {
    let mut parts = Vec::new();
    if workspace.join(".git").exists()
        && let Ok(Some(repo)) = v_core::git::Repo::discover(workspace).await
        && let Ok(out) = repo.run(&["status", "--short"]).await
        && out.ok()
    {
        parts.push(format!("git status:\n{}", String::from_utf8_lossy(&out.stdout)));
        if let Ok(diff) = repo.run(&["diff"]).await
            && diff.ok()
            && !diff.stdout.is_empty()
        {
            parts.push(format!("git diff:\n{}", String::from_utf8_lossy(&diff.stdout)));
        }
    }
    if parts.is_empty() {
        let mut listing = Vec::new();
        if let Ok(entries) = fs::read_dir(workspace) {
            for ent in entries.flatten() {
                listing.push(ent.file_name().to_string_lossy().into_owned());
            }
        }
        listing.sort();
        parts.push(format!("files: {}", listing.join(", ")));
    }
    let joined = parts.join("\n");
    const CAP: usize = 16_000;
    if joined.chars().count() <= CAP {
        (joined, false)
    } else {
        let trunc: String = joined.chars().take(CAP).collect();
        (format!("{trunc}\n[truncated]"), true)
    }
}
