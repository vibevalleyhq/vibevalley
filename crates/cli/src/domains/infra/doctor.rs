//! `doctor`: verify home/channel, server health, SSE `/api/v1/slice/board`, runtimes, and model key.

use std::path::PathBuf;
use std::time::Duration;

use clap::Args;
use serde::Serialize;
use vibevalley_protocol::{BoardSlice, Feature, Installation, Missing, Next, Readiness, SettingsStatus, ops};

use crate::client::{Client, Done, Failure, ServerSource, decode_failure, exit};
use crate::output::line;

#[derive(Debug, Args)]
#[command(after_help = "Examples:\n  vibevalley doctor\n  vibevalley doctor --metrics\n  vibevalley doctor --json")]
pub struct DoctorCmd {
    /// Timeout in seconds for the /api/v1/slice/board SSE check
    #[arg(long, default_value_t = 5)]
    pub timeout: i64,
    /// Include diagnostic metrics/bundle summary
    #[arg(long, default_value_t = false)]
    pub metrics: bool,
}

#[derive(Serialize)]
#[serde(untagged)]
enum DoctorCheck {
    Home {
        check: &'static str,
        ok: bool,
        channel: &'static str,
        home: PathBuf,
        server: String,
        from: &'static str,
    },
    Logs {
        check: &'static str,
        ok: bool,
        path: PathBuf,
    },
    Crashes {
        check: &'static str,
        ok: bool,
        count: usize,
        latest: Option<PathBuf>,
    },
    Server {
        check: &'static str,
        ok: bool,
        version: String,
    },
    State {
        check: &'static str,
        ok: bool,
        seq: i64,
    },
    Runtimes {
        check: &'static str,
        ok: bool,
        installed: Vec<String>,
    },
    Model {
        check: &'static str,
        ok: bool,
    },
    Metrics {
        check: &'static str,
        ok: bool,
        bundle_path: String,
        files: usize,
    },
    Failed {
        check: &'static str,
        ok: bool,
        why: String,
        next: Vec<Next>,
    },
}

impl DoctorCheck {
    fn failed_name(&self) -> Option<&'static str> {
        match self {
            DoctorCheck::Home { ok, check, .. }
            | DoctorCheck::Logs { ok, check, .. }
            | DoctorCheck::Crashes { ok, check, .. }
            | DoctorCheck::Server { ok, check, .. }
            | DoctorCheck::State { ok, check, .. }
            | DoctorCheck::Runtimes { ok, check, .. }
            | DoctorCheck::Model { ok, check, .. }
            | DoctorCheck::Metrics { ok, check, .. }
            | DoctorCheck::Failed { ok, check, .. } => (!*ok).then_some(*check),
        }
    }

    fn text_line(&self) -> String {
        match self {
            DoctorCheck::Home {
                channel, home, server, from, ..
            } => line(&["home", "ok", channel, server, from, &home.display().to_string()]),
            DoctorCheck::Logs { path, .. } => line(&["logs", "ok", &path.display().to_string()]),
            DoctorCheck::Crashes { count, latest, .. } => {
                let summary = match latest {
                    Some(path) => format!("{count} report(s), latest: {}", path.display()),
                    None => "none".to_string(),
                };
                line(&["crashes", "ok", &summary])
            }
            DoctorCheck::Server { ok, version, .. } => line(&["server", if *ok { "ok" } else { "fail" }, version]),
            DoctorCheck::State { seq, .. } => line(&["state", "ok", &format!("seq {seq}")]),
            DoctorCheck::Runtimes { installed, .. } => line(&["runtimes", "ok", &installed.join(", ")]),
            DoctorCheck::Model { .. } => line(&["model", "ok", "chat ready"]),
            DoctorCheck::Metrics { bundle_path, files, .. } => line(&["metrics", "ok", &format!("{files} files -> {bundle_path}")]),
            DoctorCheck::Failed { check, why, .. } => line(&[check, "fail", why]),
        }
    }
}

fn render(checks: &[DoctorCheck]) -> String {
    checks.iter().map(DoctorCheck::text_line).collect::<Vec<_>>().join("\n")
}

fn failed(check: &'static str, why: String, next: Vec<Next>) -> DoctorCheck {
    DoctorCheck::Failed { check, ok: false, why, next }
}

pub async fn run(client: &Client, cmd: DoctorCmd) -> Done {
    let channel = vibevalley_protocol::home::current_channel().as_str();
    let home = client.home.clone();
    let from = match client.server_source {
        ServerSource::ServerJson => "server.json",
        ServerSource::AuthFile => "auth.json",
        ServerSource::DefaultPort => "default",
        ServerSource::Flag | ServerSource::Env => "override",
    };
    let mut checks = vec![
        DoctorCheck::Home {
            check: "home",
            ok: true,
            channel,
            home: home.clone(),
            server: client.server.clone(),
            from,
        },
        logs_writable_check(&home),
        crashes_check(&home),
    ];

    match client.ask::<ops::ServerHealthGet>(&()).await {
        Ok(health) => checks.push(DoctorCheck::Server {
            check: "server",
            ok: health.ok,
            version: health.version,
        }),
        Err(failure) => {
            checks.push(failed(
                "server",
                failure.text,
                vec![Next {
                    say: "Start VibeValley (desktop app or `cargo run -p vibevalley-server`)".into(),
                    run: None,
                }],
            ));
            client.output.show(&checks, |cs| render(cs));
            return Err(Failure::new(exit::UNREACHABLE, "Doctor", format!("server unreachable at {}", client.server)));
        }
    }

    let mut state_seq: Option<i64> = None;
    let state_timeout = Duration::from_secs(cmd.timeout.max(1) as u64);
    match client
        .sse("/api/v1/slice/board", Some(state_timeout), async |data| {
            let slice: BoardSlice = serde_json::from_str(data).map_err(decode_failure)?;
            state_seq = Some(slice.seq);
            Ok(false)
        })
        .await
    {
        Ok(()) => checks.push(DoctorCheck::State {
            check: "state",
            ok: true,
            seq: state_seq.unwrap_or(0),
        }),
        Err(failure) => checks.push(failed(
            "state",
            failure.text,
            vec![Next {
                say: "Inspect /api/v1/slice/board directly".into(),
                run: Some(vec!["state".into(), "--slice".into(), "board".into(), "--json".into()]),
            }],
        )),
    }

    let runtimes = client.ask::<ops::RuntimeList>(&()).await?;
    let installed: Vec<String> = runtimes
        .iter()
        .filter(|r| matches!(r.installation, Installation::Available(_)))
        .map(|r| r.id.clone())
        .collect();
    checks.push(if installed.is_empty() {
        failed(
            "runtimes",
            "no coding runtimes available".into(),
            vec![Next {
                say: "Inspect runtime installation status".into(),
                run: Some(vec!["runtime".into(), "list".into()]),
            }],
        )
    } else {
        DoctorCheck::Runtimes {
            check: "runtimes",
            ok: true,
            installed,
        }
    });

    let settings = client.ask::<ops::SettingGet>(&()).await?;
    checks.push(model_check(&settings));

    if cmd.metrics {
        match client.ask::<ops::DebugBundleExport>(&()).await {
            Ok(bundle) => checks.push(DoctorCheck::Metrics {
                check: "metrics",
                ok: true,
                bundle_path: bundle.path,
                files: bundle.files.len(),
            }),
            Err(failure) => checks.push(failed("metrics", failure.text, Vec::new())),
        }
    }

    let wrong: Vec<&str> = checks.iter().filter_map(DoctorCheck::failed_name).collect();
    client.output.show(&checks, |cs| render(cs));
    if wrong.is_empty() {
        Ok(())
    } else {
        Err(Failure::new(exit::OTHER, "Doctor", format!("checks failed: {}", wrong.join(", "))))
    }
}

fn logs_writable_check(home: &std::path::Path) -> DoctorCheck {
    let dir = home.join("logs");
    if let Err(err) = std::fs::create_dir_all(&dir) {
        return failed("logs", format!("cannot create {}: {err}", dir.display()), Vec::new());
    }
    let probe = dir.join(".doctor-write-probe");
    match std::fs::OpenOptions::new().create(true).write(true).truncate(true).open(&probe) {
        Ok(_) => {
            let _ = std::fs::remove_file(&probe);
            DoctorCheck::Logs {
                check: "logs",
                ok: true,
                path: dir,
            }
        }
        Err(err) => failed("logs", format!("{} is not writable: {err}", dir.display()), Vec::new()),
    }
}

fn crashes_check(home: &std::path::Path) -> DoctorCheck {
    let dir = home.join("crash");
    let mut reports: Vec<PathBuf> = std::fs::read_dir(&dir)
        .ok()
        .into_iter()
        .flatten()
        .flatten()
        .map(|e| e.path())
        .filter(|p| p.is_file() && p.extension().and_then(|s| s.to_str()) == Some("txt"))
        .collect();
    reports.sort();
    DoctorCheck::Crashes {
        check: "crashes",
        ok: true,
        count: reports.len(),
        latest: reports.pop(),
    }
}

/// Reads the server's own chat verdict (`chat_readiness`) instead of guessing from which keys are set.
fn model_check(settings: &SettingsStatus) -> DoctorCheck {
    match settings.readiness.get(&Feature::Orchestrator) {
        Some(Readiness::True { .. }) => DoctorCheck::Model { check: "model", ok: true },
        Some(Readiness::False { missing, .. }) => failed(
            "model",
            format!("orchestrator cannot chat: missing {}", missing.as_str()),
            vec![Next {
                say: match missing {
                    Missing::DeepseekKey => {
                        "Add a chat model provider in Settings, set DEEPSEEK_API_KEY, or run `vibevalley setting update --deepseek-key <key>`"
                    }
                    Missing::Binding => "Pick an orchestrator model under Settings > Models",
                    Missing::MossOff => "Turn the bound provider back on under Settings > Providers",
                    Missing::MossKey | Missing::MossAccount => "Add an API key to the bound provider under Settings > Providers",
                }
                .into(),
                run: None,
            }],
        ),
        None => failed("model", "server reported no orchestrator readiness".into(), Vec::new()),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use vibevalley_protocol::{LitFalse, LitTrue};

    fn status_with(readiness: Readiness) -> SettingsStatus {
        let mut status: SettingsStatus = serde_json::from_value(serde_json::json!({
            "file": "", "home": "", "paths": { "repos": "" }, "version": "test", "locale": "zh",
            "deepseekApiKey": {}, "githubToken": {},
            "voice": { "persona": "", "greeting": "" }, "voiceDefaults": { "persona": "", "greeting": "" },
            "readiness": {}, "memorySources": [], "storageBackend": "sqlite"
        }))
        .unwrap();
        status.readiness.insert(Feature::Orchestrator, readiness);
        status
    }

    #[test]
    fn regression_doctor_passes_when_only_a_non_deepseek_provider_is_ready() {
        let status = status_with(Readiness::True { ready: LitTrue });
        assert!(status.deepseek_api_key.source.is_none());
        assert!(model_check(&status).failed_name().is_none());
    }

    #[test]
    fn doctor_fails_with_the_servers_missing_reason() {
        let status = status_with(Readiness::False {
            ready: LitFalse,
            missing: Missing::Binding,
        });
        assert_eq!(model_check(&status).failed_name(), Some("model"));
    }

    #[test]
    fn logs_and_crashes_checks_report_writable_dir_and_crash_files() {
        let dir = tempfile::tempdir().unwrap();
        assert!(logs_writable_check(dir.path()).failed_name().is_none());
        let no_crash = crashes_check(dir.path());
        assert!(no_crash.failed_name().is_none());
        assert!(no_crash.text_line().contains("none"));

        let crash_dir = dir.path().join("crash");
        std::fs::create_dir_all(&crash_dir).unwrap();
        std::fs::write(crash_dir.join("crash-1000.txt"), "panic").unwrap();
        let with_crash = crashes_check(dir.path());
        assert!(with_crash.text_line().contains("1 report(s)"));
        assert!(with_crash.text_line().contains("crash-1000.txt"));
    }
}
