//! The program a terminal runs: argv, working directory and environment, and how it starts on a PTY slave as the
//! leader of a new session whose controlling terminal is that slave.

use std::collections::BTreeMap;
use std::ffi::{CStr, OsStr, OsString};
use std::os::fd::OwnedFd;
use std::os::unix::ffi::OsStrExt;
use std::os::unix::process::CommandExt;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};

pub(crate) struct CommandBuilder {
    /// Empty runs the user's login shell.
    argv: Vec<OsString>,
    cwd: Option<PathBuf>,
    /// Changes over the inherited environment; `None` removes the variable.
    env: BTreeMap<OsString, Option<OsString>>,
}

impl CommandBuilder {
    pub(crate) fn new(program: impl AsRef<OsStr>) -> Self {
        Self {
            argv: vec![program.as_ref().to_owned()],
            cwd: None,
            env: BTreeMap::new(),
        }
    }

    /// The user's shell, started as a login shell.
    pub(crate) fn new_default_prog() -> Self {
        Self {
            argv: Vec::new(),
            cwd: None,
            env: BTreeMap::new(),
        }
    }

    pub(crate) fn args<I, S>(&mut self, args: I)
    where
        I: IntoIterator<Item = S>,
        S: AsRef<OsStr>,
    {
        assert!(!self.argv.is_empty(), "the login shell takes no arguments");
        self.argv.extend(args.into_iter().map(|a| a.as_ref().to_owned()));
    }

    pub(crate) fn cwd(&mut self, dir: impl AsRef<Path>) {
        self.cwd = Some(dir.as_ref().to_owned());
    }

    pub(crate) fn env(&mut self, key: impl AsRef<OsStr>, value: impl AsRef<OsStr>) {
        self.env.insert(key.as_ref().to_owned(), Some(value.as_ref().to_owned()));
    }

    pub(crate) fn env_remove(&mut self, key: impl AsRef<OsStr>) {
        self.env.insert(key.as_ref().to_owned(), None);
    }

    /// The value the child will see.
    pub(crate) fn get_env(&self, key: impl AsRef<OsStr>) -> Option<OsString> {
        match self.env.get(key.as_ref()) {
            Some(value) => value.clone(),
            None => std::env::var_os(key),
        }
    }

    /// `$SHELL` when it is executable, else the passwd database's shell, else `/bin/sh`.
    pub(crate) fn get_shell(&self) -> OsString {
        if let Some(shell) = self.get_env("SHELL").filter(|s| executable(Path::new(s))) {
            return shell;
        }
        let entry = unsafe { libc::getpwuid(libc::getuid()) };
        if !entry.is_null() {
            let shell = OsStr::from_bytes(unsafe { CStr::from_ptr((*entry).pw_shell) }.to_bytes());
            if executable(Path::new(shell)) {
                return shell.to_owned();
            }
        }
        OsString::from("/bin/sh")
    }

    fn command(&self) -> Command {
        let shell = self.get_shell();
        let mut cmd = match self.argv.split_first() {
            None => {
                let mut cmd = Command::new(&shell);
                // A leading `-` in argv[0] is how a shell learns it is a login shell.
                let name = Path::new(&shell).file_name().unwrap_or(shell.as_os_str());
                let mut arg0 = OsString::from("-");
                arg0.push(name);
                cmd.arg0(arg0);
                cmd
            }
            Some((program, args)) => {
                let mut cmd = Command::new(program);
                cmd.args(args);
                cmd
            }
        };
        let home = std::env::var_os("HOME").map(PathBuf::from).unwrap_or_else(|| PathBuf::from("/"));
        cmd.current_dir(self.cwd.as_deref().filter(|d| d.is_dir()).unwrap_or(&home));
        cmd.env("SHELL", &shell);
        for (key, value) in &self.env {
            match value {
                Some(value) => cmd.env(key, value),
                None => cmd.env_remove(key),
            };
        }
        cmd
    }

    /// Starts the program with `slave` as its stdio and controlling terminal.
    pub(crate) fn spawn_on(&self, slave: &OwnedFd) -> std::io::Result<Child> {
        let mut cmd = self.command();
        let stdio = || slave.try_clone().map(Stdio::from);
        cmd.stdin(stdio()?).stdout(stdio()?).stderr(stdio()?);
        // Only async-signal-safe calls run between fork and exec.
        unsafe {
            cmd.pre_exec(|| {
                for signo in [libc::SIGCHLD, libc::SIGHUP, libc::SIGINT, libc::SIGQUIT, libc::SIGTERM, libc::SIGALRM] {
                    libc::signal(signo, libc::SIG_DFL);
                }
                let empty: libc::sigset_t = std::mem::zeroed();
                libc::sigprocmask(libc::SIG_SETMASK, &empty, std::ptr::null_mut());
                if libc::setsid() == -1 {
                    return Err(std::io::Error::last_os_error());
                }
                // Without a controlling terminal the shell gets no SIGWINCH on resize and no job control.
                if libc::ioctl(0, libc::TIOCSCTTY as _, 0) == -1 {
                    return Err(std::io::Error::last_os_error());
                }
                // The app may hold descriptors opened without close-on-exec; the shell must not inherit them.
                // Close-on-exec ones stay: std reports a failed exec through one of them.
                let limit = libc::getdtablesize().clamp(3, 65_536);
                for fd in 3..limit {
                    let flags = libc::fcntl(fd, libc::F_GETFD);
                    if flags >= 0 && flags & libc::FD_CLOEXEC == 0 {
                        libc::close(fd);
                    }
                }
                Ok(())
            });
        }
        let mut child = cmd.spawn()?;
        child.stdin.take();
        child.stdout.take();
        child.stderr.take();
        Ok(child)
    }
}

fn executable(path: &Path) -> bool {
    let Ok(c) = std::ffi::CString::new(path.as_os_str().as_bytes()) else {
        return false;
    };
    unsafe { libc::access(c.as_ptr(), libc::X_OK) == 0 }
}

#[cfg(test)]
mod tests {
    use super::CommandBuilder;

    #[test]
    fn env_changes_layer_over_the_inherited_environment() {
        let mut cmd = CommandBuilder::new("/bin/echo");
        assert_eq!(cmd.get_env("PATH"), std::env::var_os("PATH"));
        cmd.env("VV_TERM_TEST", "1");
        assert_eq!(cmd.get_env("VV_TERM_TEST").as_deref(), Some(std::ffi::OsStr::new("1")));
        cmd.env_remove("PATH");
        assert_eq!(cmd.get_env("PATH"), None);
    }

    #[test]
    fn the_default_program_is_an_executable_shell() {
        let shell = CommandBuilder::new_default_prog().get_shell();
        assert!(super::executable(std::path::Path::new(&shell)), "{shell:?}");
    }
}
