//! Encapsulated GPUI Git Diff viewer supporting unified/split modes, inline word emphasis,
//! syntax highlighting, hunk stage/unstage/discard, and incremental context expansion.

mod model;
mod render;
mod view;

/// Which git diff to display.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DiffSpec {
    Unstaged,
    Staged,
    Uncommitted,
    Commit { id: String },
    Range { from: String, to: String },
}

v_core::mirror_enum!(
    fn diff_spec_to_target(&DiffSpec) -> v_core::git::DiffTarget {
        Unstaged, Staged, Uncommitted
    } extra {
        DiffSpec::Commit { id } => v_core::git::DiffTarget::Commit(id.clone()),
        DiffSpec::Range { from, to } => v_core::git::DiffTarget::Range {
            from: from.clone(),
            to: to.clone(),
        },
    }
);

impl DiffSpec {
    pub fn to_target(&self) -> v_core::git::DiffTarget {
        diff_spec_to_target(self)
    }
}

pub use model::{DiffViewOptions, Mode};
pub use view::{DiffChanged, DiffError, DiffView};
