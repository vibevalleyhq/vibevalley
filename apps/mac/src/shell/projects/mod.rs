mod git;
mod lifecycle;
mod sidebar;
pub(in crate::shell) use lifecycle::ProjectOpenError;
pub(in crate::shell) use sidebar::{CHAT_PANE_VIEW, FILES_PANE_VIEW, TRAJECTORY_PANE_VIEW};
#[cfg(test)]
mod tests;

use std::path::{Path, PathBuf};

use v_core::git::Repo;

#[derive(Debug, Default, Clone, Copy, PartialEq, Eq)]
pub(super) struct SidebarTopics {
    pub rail: bool,
    pub files: bool,
    pub git: bool,
}

impl SidebarTopics {
    pub const EMPTY: Self = Self {
        rail: false,
        files: false,
        git: false,
    };
    pub const ALL: Self = Self {
        rail: true,
        files: true,
        git: true,
    };
    pub const RAIL: Self = Self {
        rail: true,
        files: false,
        git: false,
    };
    pub const FILES: Self = Self {
        rail: false,
        files: true,
        git: false,
    };

    pub const fn is_empty(&self) -> bool {
        !self.rail && !self.files && !self.git
    }

    pub fn merge(&mut self, other: Self) {
        self.rail |= other.rail;
        self.files |= other.files;
        self.git |= other.git;
    }
}

/// Compares two filesystem paths ignoring trailing slashes (while preserving `"/"`).
pub(in crate::shell) fn paths_equal_normalized(a: &Path, b: &Path) -> bool {
    let norm = |p: &Path| {
        let s = p.to_string_lossy();
        let trimmed = s.trim_end_matches('/');
        if trimmed.is_empty() && !s.is_empty() {
            "/".to_owned()
        } else {
            trimmed.to_owned()
        }
    };
    norm(a) == norm(b)
}

/// Resolves the main git repository root to mount for a Workspace directory, or `None` when not a git repo.
fn git_repo_mount_root(path: &Path) -> Option<PathBuf> {
    let repo = Repo::discover_blocking(path).ok()??;
    if let Ok(worktrees) = repo.worktrees_blocking()
        && let Some(main) = worktrees.into_iter().find(|w| w.is_main)
    {
        return Some(main.path);
    }
    Some(repo.root().to_path_buf())
}

pub(super) fn first_workspace_repo(work_root: &Path) -> Option<PathBuf> {
    let entries = std::fs::read_dir(work_root).ok()?;
    let mut dirs: Vec<PathBuf> = entries.filter_map(|e| e.ok()).map(|e| e.path()).filter(|p| p.is_dir()).collect();
    dirs.sort();
    dirs.iter()
        .find(|p| Repo::discover_blocking(p).ok().flatten().is_some())
        .cloned()
        .or_else(|| dirs.into_iter().next())
}
