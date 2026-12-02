//! Spawning `git` via `vibevalley_kit::process` with a predictable environment.

use std::ffi::{OsStr, OsString};
use std::os::unix::ffi::{OsStrExt, OsStringExt};
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use tokio::sync::Semaphore;
use vibevalley_kit::process::{ProcessError, command};
pub(crate) use vibevalley_kit::rt::block_on;

use crate::{GitError, Result};

/// Default timeout for local git subprocesses.
pub const DEFAULT_GIT_TIMEOUT: Duration = Duration::from_secs(120);
/// Extended timeout for network-bound git subprocesses (`clone`, `fetch`, `pull`, `push`, `ls-remote`).
pub const NETWORK_GIT_TIMEOUT: Duration = Duration::from_secs(300);
/// Process-wide cap on concurrent `git` child processes spawned by `vibevalley-git`.
pub const MAX_CONCURRENT_GIT_SUBPROCESSES: usize = 8;

static GIT_SUBPROCESS_SEMAPHORE: Semaphore = Semaphore::const_new(MAX_CONCURRENT_GIT_SUBPROCESSES);
static ACTIVE_GIT_SUBPROCESSES: AtomicUsize = AtomicUsize::new(0);

/// Number of `git` subprocesses currently running through `vibevalley-git`.
pub fn active_git_subprocesses() -> usize {
    ACTIVE_GIT_SUBPROCESSES.load(Ordering::Relaxed)
}

struct ActiveSubprocessGuard {
    counter: &'static AtomicUsize,
}

impl ActiveSubprocessGuard {
    fn enter() -> Self {
        Self::for_counter(&ACTIVE_GIT_SUBPROCESSES)
    }

    fn for_counter(counter: &'static AtomicUsize) -> Self {
        counter.fetch_add(1, Ordering::Relaxed);
        Self { counter }
    }
}

impl Drop for ActiveSubprocessGuard {
    fn drop(&mut self) {
        self.counter.fetch_sub(1, Ordering::Relaxed);
    }
}

/// Variables that would redirect git away from the repository at `cwd`.
const REPO_OVERRIDES: &[&str] = &[
    "GIT_DIR",
    "GIT_WORK_TREE",
    "GIT_INDEX_FILE",
    "GIT_OBJECT_DIRECTORY",
    "GIT_ALTERNATE_OBJECT_DIRECTORIES",
    "GIT_COMMON_DIR",
    "GIT_NAMESPACE",
    "GIT_PREFIX",
];

pub(crate) struct Output {
    pub code: i32,
    pub stdout: Vec<u8>,
    pub stderr: String,
}

impl Output {
    pub fn ok(&self) -> bool {
        self.code == 0
    }

    pub fn text(&self) -> String {
        String::from_utf8_lossy(&self.stdout).trim_end_matches(['\n', '\r']).to_string()
    }
}

pub(crate) struct Cmd<'a> {
    cwd: &'a Path,
    args: Vec<OsString>,
    envs: Vec<(OsString, OsString)>,
    stdin: Option<Vec<u8>>,
    read_only: bool,
    user_facing: bool,
    timeout: Duration,
}

impl<'a> Cmd<'a> {
    pub fn new(cwd: &'a Path, subcommand: &str) -> Self {
        let timeout = if matches!(subcommand, "clone" | "fetch" | "pull" | "push" | "ls-remote") {
            NETWORK_GIT_TIMEOUT
        } else {
            DEFAULT_GIT_TIMEOUT
        };
        Cmd {
            cwd,
            args: vec![subcommand.into()],
            envs: Vec::new(),
            stdin: None,
            read_only: false,
            user_facing: false,
            timeout,
        }
    }

    #[cfg(test)]
    pub fn timeout(mut self, timeout: Duration) -> Self {
        self.timeout = timeout;
        self
    }

    pub fn arg(mut self, arg: impl AsRef<OsStr>) -> Self {
        self.args.push(arg.as_ref().to_os_string());
        self
    }

    pub fn args<I, S>(mut self, args: I) -> Self
    where
        I: IntoIterator<Item = S>,
        S: AsRef<OsStr>,
    {
        self.args.extend(args.into_iter().map(|a| a.as_ref().to_os_string()));
        self
    }

    pub fn env(mut self, key: impl AsRef<OsStr>, value: impl AsRef<OsStr>) -> Self {
        self.envs.push((key.as_ref().to_os_string(), value.as_ref().to_os_string()));
        self
    }

    pub fn stdin(mut self, data: impl Into<Vec<u8>>) -> Self {
        self.stdin = Some(data.into());
        self
    }

    /// A command that only reads: git must not take locks to refresh the
    /// index in the background while the user's own git commands run.
    pub fn read(mut self) -> Self {
        self.read_only = true;
        self
    }

    /// A command that runs the user's hooks (commit, merge, switch, worktree
    /// add). Its output is not parsed, so nothing of ours (locale, config
    /// overrides) is put into the environment the hooks inherit.
    pub fn user_facing(mut self) -> Self {
        self.user_facing = true;
        self
    }

    fn label(&self) -> String {
        self.args[0].to_string_lossy().into_owned()
    }

    /// Runs git asynchronously and returns whatever it exited with.
    pub async fn output_async(self) -> Result<Output> {
        let label = self.label();
        let cwd = self.cwd;
        let mut cmd = command("git")
            .cwd(cwd)
            .process_group(true)
            .env_removes(REPO_OVERRIDES.iter().copied())
            .timeout(self.timeout);
        if !self.user_facing {
            cmd = cmd
                .args(["--no-pager", "-c", "core.quotepath=off", "-c", "color.ui=never"])
                .env("LC_ALL", "C")
                .env("GIT_PAGER", "cat")
                .env("GIT_EDITOR", "true")
                .env("GIT_TERMINAL_PROMPT", "0")
                // Paths come from file listings, never from a user typing globs.
                .env("GIT_LITERAL_PATHSPECS", "1");
        }
        if self.read_only {
            cmd = cmd.env("GIT_OPTIONAL_LOCKS", "0");
        }
        #[cfg(test)]
        for (key, value) in crate::tests::ISOLATED_ENV {
            cmd = cmd.env(key, value);
        }
        cmd = cmd.envs(self.envs).args(self.args);
        cmd = match self.stdin {
            Some(data) => cmd.stdin_bytes(data),
            None => cmd.stdin_null(),
        };

        let _permit = GIT_SUBPROCESS_SEMAPHORE
            .acquire()
            .await
            .map_err(|_| GitError::Io("git subprocess semaphore closed".into()))?;
        let _active = ActiveSubprocessGuard::enter();

        let out = cmd.output().await.map_err(|err| match err {
            ProcessError::Spawn { source, .. } => {
                if source.kind() == std::io::ErrorKind::NotFound && cwd.is_dir() {
                    GitError::GitNotFound
                } else {
                    GitError::Io(format!("{}: {source}", cwd.display()))
                }
            }
            ProcessError::Io { source, .. } => GitError::Io(source.to_string()),
            ProcessError::Timeout { duration, .. } => GitError::Command {
                command: label,
                stderr: format!("timed out after {}ms", duration.as_millis()),
            },
            ProcessError::Cancelled { .. } => GitError::Command {
                command: label,
                stderr: "cancelled".into(),
            },
            ProcessError::Failed { stderr, .. } => GitError::Command { command: label, stderr },
        })?;

        let code = out.code().unwrap_or(-1);
        let stderr = out.stderr_lossy().trim().to_string();
        Ok(Output {
            // Killed by a signal: report as a generic failure.
            code,
            stdout: out.stdout,
            stderr,
        })
    }

    /// Runs git asynchronously and fails unless it exits with 0.
    pub async fn run_async(self) -> Result<Output> {
        let label = self.label();
        let out = self.output_async().await?;
        if out.ok() { Ok(out) } else { Err(failure(&label, &out)) }
    }
}

pub(crate) fn failure(command: &str, out: &Output) -> GitError {
    let stderr = if out.stderr.is_empty() {
        let stdout = out.text();
        if stdout.is_empty() { format!("exit status {}", out.code) } else { stdout }
    } else {
        out.stderr.clone()
    };
    GitError::Command {
        command: command.to_string(),
        stderr,
    }
}

pub(crate) fn path_from_bytes(bytes: &[u8]) -> PathBuf {
    PathBuf::from(OsString::from_vec(bytes.to_vec()))
}

pub(crate) fn path_bytes(path: &Path) -> &[u8] {
    path.as_os_str().as_bytes()
}

/// NUL-separated list for `--pathspec-from-file=- --pathspec-file-nul`.
pub(crate) fn nul_list<P: AsRef<Path>>(paths: &[P]) -> Vec<u8> {
    let mut out = Vec::new();
    for path in paths {
        out.extend_from_slice(path_bytes(path.as_ref()));
        out.push(0);
    }
    out
}

pub(crate) fn split_nul(bytes: &[u8]) -> impl Iterator<Item = &[u8]> {
    bytes.split(|b| *b == 0).filter(|part| !part.is_empty())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test]
    async fn git_cmd_enforces_timeout() {
        let dir = tempfile::tempdir().unwrap();
        let err = Cmd::new(dir.path(), "-c")
            .args(["alias.slow=!sleep 5", "slow"])
            .timeout(Duration::from_millis(80))
            .output_async()
            .await
            .err()
            .expect("slow git command must time out");
        assert!(
            matches!(err, GitError::Command { ref stderr, .. } if stderr.contains("timed out")),
            "unexpected error: {err}"
        );
    }

    #[tokio::test]
    async fn git_subprocess_semaphore_bounds_concurrent_children() {
        let dir = tempfile::tempdir().unwrap();
        let peak = std::sync::Arc::new(AtomicUsize::new(0));
        let mut set = tokio::task::JoinSet::new();
        for _ in 0..(MAX_CONCURRENT_GIT_SUBPROCESSES + 4) {
            let path = dir.path().to_path_buf();
            let peak = std::sync::Arc::clone(&peak);
            set.spawn(async move {
                let out = Cmd::new(&path, "--version").output_async().await.unwrap();
                let current = active_git_subprocesses();
                peak.fetch_max(current, Ordering::Relaxed);
                assert!(out.ok());
            });
        }
        while let Some(res) = set.join_next().await {
            res.unwrap();
        }
        assert!(peak.load(Ordering::Relaxed) <= MAX_CONCURRENT_GIT_SUBPROCESSES);
        assert!(active_git_subprocesses() <= MAX_CONCURRENT_GIT_SUBPROCESSES);
    }

    #[test]
    fn active_subprocess_guard_releases_on_drop() {
        static TEST_COUNTER: AtomicUsize = AtomicUsize::new(0);
        assert_eq!(TEST_COUNTER.load(Ordering::Relaxed), 0);
        {
            let _g1 = ActiveSubprocessGuard::for_counter(&TEST_COUNTER);
            let _g2 = ActiveSubprocessGuard::for_counter(&TEST_COUNTER);
            assert_eq!(TEST_COUNTER.load(Ordering::Relaxed), 2);
        }
        assert_eq!(TEST_COUNTER.load(Ordering::Relaxed), 0);
    }
}
