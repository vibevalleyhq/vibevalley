use std::fmt;
use std::path::{Path, PathBuf};

pub use vibevalley_protocol::HostCommandLineState as State;

#[derive(Debug)]
pub enum CommandLineError {
    Io(std::io::Error),
    PathIo { path: PathBuf, source: std::io::Error },
    ExecutableHasNoDirectory,
    HomeNotSet,
    CliNotInstalledBesideApp(PathBuf),
    CliUnavailable,
    CommandHasNoDirectory,
    LinkIsDirectory(PathBuf),
    ForeignInstallation,
}

impl fmt::Display for CommandLineError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Io(err) => write!(f, "{err}"),
            Self::PathIo { path, source } => write!(f, "{}: {source}", path.display()),
            Self::ExecutableHasNoDirectory => f.write_str("the executable has no directory"),
            Self::HomeNotSet => f.write_str("HOME is not set"),
            Self::CliNotInstalledBesideApp(path) => write!(f, "the CLI is not installed beside the app: {}", path.display()),
            Self::CliUnavailable => f.write_str("the CLI is not installed beside the app"),
            Self::CommandHasNoDirectory => f.write_str("the command has no directory"),
            Self::LinkIsDirectory(path) => write!(f, "{} is a directory", path.display()),
            Self::ForeignInstallation => f.write_str("the command belongs to another installation"),
        }
    }
}

impl std::error::Error for CommandLineError {
    fn source(&self) -> Option<&(dyn std::error::Error + 'static)> {
        match self {
            Self::Io(err) | Self::PathIo { source: err, .. } => Some(err),
            _ => None,
        }
    }
}

impl From<std::io::Error> for CommandLineError {
    fn from(err: std::io::Error) -> Self {
        Self::Io(err)
    }
}

pub struct CommandLine {
    binary: PathBuf,
    link: PathBuf,
    path: Vec<PathBuf>,
}

impl CommandLine {
    pub fn current() -> Result<Self, CommandLineError> {
        let exe = std::env::current_exe()?;
        let parent = exe.parent().ok_or(CommandLineError::ExecutableHasNoDirectory)?;
        let binary = parent.join("vibevalley");
        let home = std::env::var_os("HOME").ok_or(CommandLineError::HomeNotSet)?;
        let path = std::env::var_os("PATH").map(|p| std::env::split_paths(&p).collect()).unwrap_or_default();
        Ok(Self {
            binary,
            link: PathBuf::from(home).join(".local/bin/vibevalley"),
            path,
        })
    }

    fn owns_link(&self) -> bool {
        std::fs::read_link(&self.link).is_ok_and(|target| target == self.binary)
    }

    pub fn available(&self) -> bool {
        self.binary.is_file() || self.owns_link()
    }

    pub fn state(&self) -> State {
        let installed = self.owns_link();
        let taken = !installed && std::fs::symlink_metadata(&self.link).is_ok();
        State {
            command: "vibevalley".into(),
            link: self.link.to_string_lossy().into_owned(),
            installed,
            on_path: self.link.parent().is_some_and(|dir| self.path.iter().any(|entry| same_dir(entry, dir))),
            taken,
        }
    }

    pub fn install(&self) -> Result<State, CommandLineError> {
        if !self.binary.is_file() {
            return Err(CommandLineError::CliNotInstalledBesideApp(self.binary.clone()));
        }
        if self.owns_link() {
            return Ok(self.state());
        }
        let parent = self.link.parent().ok_or(CommandLineError::CommandHasNoDirectory)?;
        std::fs::create_dir_all(parent)?;
        std::os::unix::fs::symlink(&self.binary, &self.link).map_err(|source| CommandLineError::PathIo {
            path: self.link.clone(),
            source,
        })?;
        Ok(self.state())
    }

    /// Installs over whatever another installation left at the link: a file or a link, never a directory.
    pub fn replace(&self) -> Result<State, CommandLineError> {
        if !self.binary.is_file() {
            return Err(CommandLineError::CliNotInstalledBesideApp(self.binary.clone()));
        }
        if self.state().taken {
            let meta = std::fs::symlink_metadata(&self.link)?;
            if meta.is_dir() {
                return Err(CommandLineError::LinkIsDirectory(self.link.clone()));
            }
            std::fs::remove_file(&self.link).map_err(|source| CommandLineError::PathIo {
                path: self.link.clone(),
                source,
            })?;
        }
        self.install()
    }

    pub fn remove(&self) -> Result<State, CommandLineError> {
        if self.owns_link() {
            std::fs::remove_file(&self.link)?;
        } else if self.state().taken {
            return Err(CommandLineError::ForeignInstallation);
        }
        Ok(self.state())
    }
}

fn same_dir(a: &Path, b: &Path) -> bool {
    a == b || matches!((a.canonicalize(), b.canonicalize()), (Ok(a), Ok(b)) if a == b)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn regression_install_and_remove_only_our_own_link() {
        let temp = tempfile::tempdir().unwrap();
        let binary = temp.path().join("app/vibevalley");
        std::fs::create_dir(binary.parent().unwrap()).unwrap();
        std::fs::write(&binary, b"cli").unwrap();
        let bin = temp.path().join("bin");
        let cli = CommandLine {
            binary,
            link: bin.join("vibevalley"),
            path: vec![bin],
        };
        assert!(!cli.state().installed);
        let state = cli.install().unwrap();
        assert!(state.installed && state.on_path && !state.taken);
        assert!(cli.install().unwrap().installed);
        assert!(!cli.remove().unwrap().installed);
        std::fs::write(&cli.link, b"someone else").unwrap();
        assert!(cli.state().taken);
        assert!(cli.install().is_err());
        assert!(cli.remove().is_err());
        assert_eq!(std::fs::read(&cli.link).unwrap(), b"someone else");
    }

    #[test]
    fn replacing_overwrites_a_foreign_file_or_link_but_never_a_directory() {
        let temp = tempfile::tempdir().unwrap();
        let binary = temp.path().join("app-cli");
        std::fs::write(&binary, b"cli").unwrap();
        let cli = CommandLine {
            binary: binary.clone(),
            link: temp.path().join("vibevalley"),
            path: vec![],
        };
        std::fs::write(&cli.link, b"someone else").unwrap();
        assert!(cli.replace().unwrap().installed);
        assert_eq!(std::fs::read_link(&cli.link).unwrap(), binary);
        std::fs::remove_file(&cli.link).unwrap();
        std::os::unix::fs::symlink("missing", &cli.link).unwrap();
        assert!(cli.replace().unwrap().installed);
        std::fs::remove_file(&cli.link).unwrap();
        std::fs::create_dir(&cli.link).unwrap();
        assert!(cli.replace().is_err());
        assert!(cli.link.is_dir());
    }

    #[test]
    fn regression_dangling_foreign_links_are_never_overwritten() {
        let temp = tempfile::tempdir().unwrap();
        let binary = temp.path().join("app-cli");
        std::fs::write(&binary, b"cli").unwrap();
        let cli = CommandLine {
            binary,
            link: temp.path().join("vibevalley"),
            path: vec![],
        };
        std::os::unix::fs::symlink("missing", &cli.link).unwrap();
        assert!(cli.state().taken);
        assert!(cli.install().is_err());
        assert!(cli.remove().is_err());
    }
}
