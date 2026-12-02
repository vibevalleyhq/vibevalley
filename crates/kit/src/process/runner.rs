use std::ffi::{OsStr, OsString};
use std::path::{Path, PathBuf};
use std::process::{ExitStatus, Stdio};
use std::time::Duration;

use tokio::io::{AsyncRead, AsyncReadExt as _, AsyncWriteExt as _};
use tokio::process::Command;
use tokio_util::sync::CancellationToken;

const DEFAULT_MAX_OUTPUT_BYTES: usize = 16 * 1024 * 1024;

/// Accepts either an owned [`CancellationToken`] or `&CancellationToken` in builder methods.
pub trait IntoCancelToken {
    fn into_cancel_token(self) -> CancellationToken;
}

impl IntoCancelToken for CancellationToken {
    fn into_cancel_token(self) -> CancellationToken {
        self
    }
}

impl IntoCancelToken for &CancellationToken {
    fn into_cancel_token(self) -> CancellationToken {
        self.clone()
    }
}

/// Bounded subprocess execution output returned by [`CommandBuilder::output`].
#[derive(Debug, Clone)]
pub struct ProcessOutput {
    pub status: ExitStatus,
    pub stdout: Vec<u8>,
    pub stderr: Vec<u8>,
    pub stdout_truncated: bool,
    pub stderr_truncated: bool,
}

impl ProcessOutput {
    pub fn code(&self) -> Option<i32> {
        self.status.code()
    }

    pub fn success(&self) -> bool {
        self.status.success()
    }

    pub fn stdout_lossy(&self) -> String {
        String::from_utf8_lossy(&self.stdout).into_owned()
    }

    pub fn stderr_lossy(&self) -> String {
        String::from_utf8_lossy(&self.stderr).into_owned()
    }
}

fn format_exit_code(code: Option<i32>) -> String {
    match code {
        Some(c) => c.to_string(),
        None => "signal".to_owned(),
    }
}

fn format_stderr(stderr: &str) -> String {
    let trimmed = stderr.trim();
    if trimmed.is_empty() { String::new() } else { format!(": {trimmed}") }
}

/// Errors produced when spawning or awaiting a [`CommandBuilder`] subprocess.
#[derive(Debug, thiserror::Error)]
pub enum ProcessError {
    #[error("failed to spawn `{program}`: {source}")]
    Spawn {
        program: String,
        #[source]
        source: std::io::Error,
    },
    #[error("subprocess `{program}` I/O failed: {source}")]
    Io {
        program: String,
        #[source]
        source: std::io::Error,
    },
    #[error("subprocess `{program}` timed out after {}ms", duration.as_millis())]
    Timeout { program: String, duration: Duration },
    #[error("subprocess `{program}` cancelled")]
    Cancelled { program: String },
    #[error("subprocess `{program}` failed (exit {}){}", format_exit_code(*code), format_stderr(stderr))]
    Failed {
        program: String,
        code: Option<i32>,
        stderr: String,
        stdout: String,
    },
}

impl ProcessError {
    pub fn is_timeout(&self) -> bool {
        matches!(self, Self::Timeout { .. })
    }

    pub fn is_cancelled(&self) -> bool {
        matches!(self, Self::Cancelled { .. })
    }

    pub fn is_failed(&self) -> bool {
        matches!(self, Self::Failed { .. })
    }

    pub fn is_not_found(&self) -> bool {
        self.io_kind() == Some(std::io::ErrorKind::NotFound)
    }

    pub fn io_kind(&self) -> Option<std::io::ErrorKind> {
        match self {
            Self::Spawn { source, .. } | Self::Io { source, .. } => Some(source.kind()),
            Self::Timeout { .. } | Self::Cancelled { .. } | Self::Failed { .. } => None,
        }
    }
}

/// Starts configuring a child subprocess (`laravel::process` counterpart) with `.kill_on_drop(true)`.
pub fn command(program: impl AsRef<OsStr>) -> CommandBuilder {
    CommandBuilder {
        program: program.as_ref().to_os_string(),
        args: Vec::new(),
        cwd: None,
        envs: Vec::new(),
        stdin_bytes: None,
        timeout: None,
        cancel: None,
        max_output_bytes: DEFAULT_MAX_OUTPUT_BYTES,
    }
}

/// Fluent subprocess builder enforcing `.kill_on_drop(true)` and bounded stdout/stderr capture.
pub struct CommandBuilder {
    program: OsString,
    args: Vec<OsString>,
    cwd: Option<PathBuf>,
    envs: Vec<(OsString, OsString)>,
    stdin_bytes: Option<Vec<u8>>,
    timeout: Option<Duration>,
    cancel: Option<CancellationToken>,
    max_output_bytes: usize,
}

impl CommandBuilder {
    pub fn arg(mut self, arg: impl AsRef<OsStr>) -> Self {
        self.args.push(arg.as_ref().to_os_string());
        self
    }

    pub fn args<I, S>(mut self, args: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: AsRef<OsStr>,
    {
        self.args.extend(args.into_iter().map(|s| s.as_ref().to_os_string()));
        self
    }

    pub fn cwd(mut self, dir: impl AsRef<Path>) -> Self {
        self.cwd = Some(dir.as_ref().to_path_buf());
        self
    }

    pub fn env(mut self, key: impl AsRef<OsStr>, value: impl AsRef<OsStr>) -> Self {
        self.envs.push((key.as_ref().to_os_string(), value.as_ref().to_os_string()));
        self
    }

    pub fn envs<I, K, V>(mut self, vars: I) -> Self
    where
        I: IntoIterator<Item = (K, V)>,
        K: AsRef<OsStr>,
        V: AsRef<OsStr>,
    {
        self.envs
            .extend(vars.into_iter().map(|(k, v)| (k.as_ref().to_os_string(), v.as_ref().to_os_string())));
        self
    }

    pub fn stdin_bytes(mut self, bytes: impl Into<Vec<u8>>) -> Self {
        self.stdin_bytes = Some(bytes.into());
        self
    }

    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.timeout = Some(timeout);
        self
    }

    pub fn cancel(mut self, token: impl IntoCancelToken) -> Self {
        self.cancel = Some(token.into_cancel_token());
        self
    }

    pub fn max_output_bytes(mut self, max_bytes: usize) -> Self {
        self.max_output_bytes = max_bytes;
        self
    }

    /// Spawns the child with `.kill_on_drop(true)` and captures bounded stdout/stderr.
    pub async fn output(self) -> Result<ProcessOutput, ProcessError> {
        let program_label = self.program.to_string_lossy().into_owned();
        if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(ProcessError::Cancelled { program: program_label });
        }

        let mut cmd = Command::new(&self.program);
        cmd.args(&self.args)
            .stdin(if self.stdin_bytes.is_some() { Stdio::piped() } else { Stdio::null() })
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true);
        if let Some(cwd) = &self.cwd {
            cmd.current_dir(cwd);
        }
        for (k, v) in &self.envs {
            cmd.env(k, v);
        }

        let mut child = cmd.spawn().map_err(|source| ProcessError::Spawn {
            program: program_label.clone(),
            source,
        })?;

        let stdin_payload = self.stdin_bytes;
        let child_stdin = child.stdin.take();
        let child_stdout = child.stdout.take();
        let child_stderr = child.stderr.take();
        let max_bytes = self.max_output_bytes;

        let drive = async {
            let stdin_fut = async move {
                if let (Some(mut pipe), Some(bytes)) = (child_stdin, stdin_payload) {
                    let _ = pipe.write_all(&bytes).await;
                    let _ = pipe.shutdown().await;
                }
            };
            let out_fut = read_bounded_optional(child_stdout, max_bytes);
            let err_fut = read_bounded_optional(child_stderr, max_bytes);
            let ((), (stdout, stdout_truncated), (stderr, stderr_truncated), wait_res) = tokio::join!(stdin_fut, out_fut, err_fut, child.wait());
            let status = wait_res.map_err(|source| ProcessError::Io {
                program: program_label.clone(),
                source,
            })?;
            Ok(ProcessOutput {
                status,
                stdout,
                stderr,
                stdout_truncated,
                stderr_truncated,
            })
        };

        let outcome = match (self.cancel.as_ref(), self.timeout) {
            (Some(token), Some(dur)) => tokio::select! {
                biased;
                () = token.cancelled() => Err(ProcessError::Cancelled { program: program_label.clone() }),
                res = tokio::time::timeout(dur, drive) => match res {
                    Ok(inner) => inner,
                    Err(_) => Err(ProcessError::Timeout { program: program_label.clone(), duration: dur }),
                },
            },
            (Some(token), None) => tokio::select! {
                biased;
                () = token.cancelled() => Err(ProcessError::Cancelled { program: program_label.clone() }),
                res = drive => res,
            },
            (None, Some(dur)) => match tokio::time::timeout(dur, drive).await {
                Ok(inner) => inner,
                Err(_) => Err(ProcessError::Timeout {
                    program: program_label.clone(),
                    duration: dur,
                }),
            },
            (None, None) => drive.await,
        };

        if outcome.is_err() {
            let _ = child.kill().await;
            let _ = child.wait().await;
        }
        outcome
    }

    /// Spawns the child with `.kill_on_drop(true)` and awaits its exit status without capturing output.
    pub async fn status(self) -> Result<ExitStatus, ProcessError> {
        let program_label = self.program.to_string_lossy().into_owned();
        if self.cancel.as_ref().is_some_and(CancellationToken::is_cancelled) {
            return Err(ProcessError::Cancelled { program: program_label });
        }

        let mut cmd = Command::new(&self.program);
        cmd.args(&self.args)
            .stdin(Stdio::null())
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .kill_on_drop(true);
        if let Some(cwd) = &self.cwd {
            cmd.current_dir(cwd);
        }
        for (k, v) in &self.envs {
            cmd.env(k, v);
        }

        let mut child = cmd.spawn().map_err(|source| ProcessError::Spawn {
            program: program_label.clone(),
            source,
        })?;

        let drive = async {
            child.wait().await.map_err(|source| ProcessError::Io {
                program: program_label.clone(),
                source,
            })
        };

        let outcome = match (self.cancel.as_ref(), self.timeout) {
            (Some(token), Some(dur)) => tokio::select! {
                biased;
                () = token.cancelled() => Err(ProcessError::Cancelled { program: program_label.clone() }),
                res = tokio::time::timeout(dur, drive) => match res {
                    Ok(inner) => inner,
                    Err(_) => Err(ProcessError::Timeout { program: program_label.clone(), duration: dur }),
                },
            },
            (Some(token), None) => tokio::select! {
                biased;
                () = token.cancelled() => Err(ProcessError::Cancelled { program: program_label.clone() }),
                res = drive => res,
            },
            (None, Some(dur)) => match tokio::time::timeout(dur, drive).await {
                Ok(inner) => inner,
                Err(_) => Err(ProcessError::Timeout {
                    program: program_label.clone(),
                    duration: dur,
                }),
            },
            (None, None) => drive.await,
        };

        if outcome.is_err() {
            let _ = child.kill().await;
            let _ = child.wait().await;
        }
        outcome
    }

    /// Runs the subprocess and returns `Err(ProcessError::Failed)` if the exit status is non-zero.
    pub async fn run_ok(self) -> Result<ProcessOutput, ProcessError> {
        let program = self.program.to_string_lossy().into_owned();
        let out = self.output().await?;
        if out.success() {
            Ok(out)
        } else {
            Err(ProcessError::Failed {
                program,
                code: out.code(),
                stderr: out.stderr_lossy(),
                stdout: out.stdout_lossy(),
            })
        }
    }

    /// Runs the subprocess, checks exit status, and returns lossy UTF-8 stdout.
    pub async fn stdout_ok(self) -> Result<String, ProcessError> {
        Ok(self.run_ok().await?.stdout_lossy())
    }
}

async fn read_bounded_optional<R: AsyncRead + Unpin>(pipe: Option<R>, max_bytes: usize) -> (Vec<u8>, bool) {
    let Some(mut pipe) = pipe else {
        return (Vec::new(), false);
    };
    let mut out = Vec::new();
    let mut chunk = [0u8; 4096];
    let mut truncated = false;
    loop {
        match pipe.read(&mut chunk).await {
            Ok(0) | Err(_) => break,
            Ok(n) => {
                let remaining = max_bytes.saturating_sub(out.len());
                if remaining > 0 {
                    out.extend_from_slice(&chunk[..n.min(remaining)]);
                }
                if n > remaining {
                    truncated = true;
                }
            }
        }
    }
    (out, truncated)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[cfg(unix)]
    #[tokio::test]
    async fn command_captures_stdin_env_cwd_output_cap_timeout_and_cancel() {
        let dir = tempfile::tempdir().unwrap();
        let out = command("sh")
            .args(["-c", "printf '%s:' \"$DEMO_VAR\"; pwd; cat"])
            .cwd(dir.path())
            .env("DEMO_VAR", "ok")
            .stdin_bytes("tail")
            .timeout(Duration::from_secs(5))
            .output()
            .await
            .unwrap();
        assert!(out.success());
        assert_eq!(out.code(), Some(0));
        let text = out.stdout_lossy();
        assert!(text.starts_with("ok:"));
        assert!(text.ends_with("tail"));

        // Output truncation cap.
        let capped = command("sh")
            .args(["-c", "printf '0123456789abcdef'"])
            .max_output_bytes(6)
            .output()
            .await
            .unwrap();
        assert_eq!(capped.stdout, b"012345");
        assert!(capped.stdout_truncated);

        // Timeout kills long-running child cleanly.
        let timed_out = command("sh")
            .args(["-c", "sleep 10"])
            .timeout(Duration::from_millis(40))
            .output()
            .await
            .unwrap_err();
        assert!(timed_out.is_timeout());

        // Pre-cancelled token short-circuits immediately.
        let cancel = CancellationToken::new();
        cancel.cancel();
        let cancelled = command("sh").arg("-c").arg("echo nope").cancel(&cancel).output().await.unwrap_err();
        assert!(cancelled.is_cancelled());

        // status() returns exit status and is_not_found() detects missing binaries.
        let status = command("sh").args(["-c", "exit 0"]).timeout(Duration::from_secs(5)).status().await.unwrap();
        assert!(status.success());

        let missing = command("/definitely/missing/vibevalley-kit-bin").status().await.unwrap_err();
        assert!(missing.is_not_found());

        // run_ok / stdout_ok succeed on exit 0 and return ProcessError::Failed on non-zero exit.
        let ok_stdout = command("sh").args(["-c", "printf 'hello ok'"]).stdout_ok().await.unwrap();
        assert_eq!(ok_stdout, "hello ok");

        let failed = command("sh")
            .args(["-c", "printf 'out'; printf 'bad stuff\\n' >&2; exit 7"])
            .run_ok()
            .await
            .unwrap_err();
        assert!(failed.is_failed());
        let msg = failed.to_string();
        assert!(msg.contains("exit 7"), "unexpected message: {msg}");
        assert!(msg.contains("bad stuff"), "unexpected message: {msg}");
        match failed {
            ProcessError::Failed { code, stdout, stderr, .. } => {
                assert_eq!(code, Some(7));
                assert_eq!(stdout, "out");
                assert_eq!(stderr, "bad stuff\n");
            }
            other => panic!("expected Failed, got {other:?}"),
        }
    }
}
