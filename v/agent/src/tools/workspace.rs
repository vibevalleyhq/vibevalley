use std::path::{Path, PathBuf};
use std::time::Duration;

use v_core::fs::RootedPath;

use super::ToolError;

/// Where coding tools work and what their shell sees.
#[derive(Debug, Clone)]
pub struct Workspace {
    pub cwd: PathBuf,
    pub env: Vec<(String, String)>,
    pub bash_timeout: Duration,
    /// When `false` (default), file tools cannot read/write outside `cwd`.
    pub allow_outside: bool,
}

impl Workspace {
    pub fn new(cwd: impl Into<PathBuf>) -> Self {
        Self {
            cwd: cwd.into(),
            env: Vec::new(),
            bash_timeout: Duration::from_secs(120),
            allow_outside: false,
        }
    }

    pub fn resolve(&self, path: &str) -> PathBuf {
        let p = Path::new(path);
        if p.is_absolute() { p.to_path_buf() } else { self.cwd.join(p) }
    }

    /// Resolves `path` while keeping file tools confined to `self.cwd` unless `allow_outside` is enabled.
    pub fn resolve_confined(&self, path: &str) -> Result<PathBuf, ToolError> {
        let trimmed = path.trim();
        if trimmed.is_empty() || trimmed == "." {
            return Ok(self.cwd.clone());
        }
        if self.allow_outside {
            return Ok(self.resolve(trimmed));
        }
        let root = RootedPath::new(&self.cwd).map_err(ToolError::WorkspaceRoot)?;
        let candidate = Path::new(trimmed);
        if candidate.is_absolute() {
            let rel = candidate
                .strip_prefix(root.root())
                .or_else(|_| candidate.strip_prefix(&self.cwd))
                .map_err(|_| ToolError::permission_denied(format!("path '{trimmed}' is outside workspace '{}'", self.cwd.display())))?;
            if rel.as_os_str().is_empty() {
                return Ok(root.into_path_buf());
            }
            let rel_str = rel
                .to_str()
                .ok_or_else(|| ToolError::invalid_input(format!("invalid UTF-8 path '{trimmed}'")))?;
            return root.join_str(rel_str).map(RootedPath::into_path_buf).map_err(|source| ToolError::PathRejected {
                path: trimmed.to_owned(),
                source,
            });
        }
        root.join_str(trimmed).map(RootedPath::into_path_buf).map_err(|source| ToolError::PathRejected {
            path: trimmed.to_owned(),
            source,
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn resolve_confined_keeps_file_tools_inside_workspace_by_default() {
        let tmp = tempfile::tempdir().unwrap();
        let ws = Workspace::new(tmp.path());
        assert!(ws.resolve_confined("src/lib.rs").is_ok());
        assert!(ws.resolve_confined("../outside.txt").is_err());
        assert!(ws.resolve_confined("/etc/hosts").is_err());
        let inside_abs = tmp.path().join("nested/file.rs");
        assert!(ws.resolve_confined(&inside_abs.to_string_lossy()).is_ok());
    }
}
