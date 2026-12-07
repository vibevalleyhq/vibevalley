//! The diff view, painted by GPUI: unified or side by side, word emphasis
//! from `DiffLine::emphasis`, and per-hunk stage / unstage / discard.

use super::model::{DiffViewOptions, Mode, Row, next_hunk_row_index};
#[cfg(test)]
use super::model::{hunk_actions, rows};

use std::cell::RefCell;
use std::collections::{HashMap, HashSet};
use std::error::Error;
use std::fmt;
#[cfg(test)]
use std::ops::Range;
use std::path::PathBuf;
use std::rc::Rc;
use std::sync::Arc;
use std::time::Duration;

use super::DiffSpec;
use gpui::{AppContext as _, Context, EventEmitter, FocusHandle, Focusable, ScrollStrategy, UniformListScrollHandle};
#[cfg(test)]
use v_core::git::{Change, LineKind};
use v_core::git::{FileDiff, GitError, Repo};
#[cfg(test)]
use v_vfs::HighlightKind;

#[cfg(test)]
use super::model::split_hunk_header;
use super::model::{CONTEXT_EXPAND_STEP, ExpansionState, PreparedFile, prepare_file_highlighting, read_source_bytes, rows_with_state};
#[cfg(test)]
use super::render::merge_highlight_ranges;

/// Emitted after a hunk was staged, unstaged or discarded.
pub struct DiffChanged;

/// Errors returned while loading diffs or applying hunk operations in [`DiffView`].
#[derive(Debug)]
pub enum DiffError {
    /// Target directory is not inside a git repository.
    NotGitRepository,
    /// Underlying `v_core::git` failure.
    Git(GitError),
    /// Background Tokio task failed or was cancelled.
    TaskJoin(tokio::task::JoinError),
}

impl fmt::Display for DiffError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::NotGitRepository => f.write_str("not a git repository"),
            Self::Git(err) => fmt::Display::fmt(err, f),
            Self::TaskJoin(err) => fmt::Display::fmt(err, f),
        }
    }
}

impl Error for DiffError {
    fn source(&self) -> Option<&(dyn Error + 'static)> {
        match self {
            Self::NotGitRepository => None,
            Self::Git(err) => Some(err),
            Self::TaskJoin(err) => Some(err),
        }
    }
}

impl From<GitError> for DiffError {
    fn from(err: GitError) -> Self {
        Self::Git(err)
    }
}

impl From<tokio::task::JoinError> for DiffError {
    fn from(err: tokio::task::JoinError) -> Self {
        Self::TaskJoin(err)
    }
}

#[derive(Clone, Copy)]
pub(super) enum HunkOp {
    Stage,
    Unstage,
    Discard,
}

pub(super) type StyledLineEntry = (gpui::SharedString, Arc<[(std::ops::Range<usize>, gpui::HighlightStyle)]>);

/// Per-row cached `(clean_text, merged_highlights)` for [`DiffView`] so window resize & scroll
/// frames reuse pre-merged syntax + word-diff highlight spans without re-allocating or re-sorting.
#[derive(Default)]
pub(super) struct StyledLineCache {
    pub(super) dark: bool,
    pub(super) entries: HashMap<(usize, bool), StyledLineEntry>,
}

pub struct DiffView {
    pub(super) repo_root: PathBuf,
    pub(super) spec: DiffSpec,
    pub(super) path: Option<PathBuf>,
    pub(super) files: Option<Result<Arc<Vec<FileDiff>>, DiffError>>,
    pub(super) prepared: Arc<Vec<PreparedFile>>,
    pub(super) rows: Arc<Vec<Row>>,
    pub(super) styled_cache: Rc<RefCell<StyledLineCache>>,
    pub(super) collapsed: HashSet<usize>,
    pub(super) expansion: ExpansionState,
    pub(super) mode: Mode,
    pub(super) ignore_whitespace: bool,
    pub(super) embedded: bool,
    pub(super) scroll_handle: UniformListScrollHandle,
    pub(super) current_hunk: usize,
    pub(super) focus: FocusHandle,
    pub(super) busy: bool,
    pub(super) armed_discard: Option<(usize, usize)>,
    pub(super) error: Option<String>,
    pub(super) load_gen: u64,
    pub(super) show_skeleton: bool,
}

impl DiffView {
    pub fn new(repo_root: PathBuf, spec: DiffSpec, path: Option<PathBuf>, cx: &mut Context<Self>) -> Self {
        let mut view = DiffView {
            repo_root,
            spec,
            path,
            files: None,
            prepared: Arc::new(Vec::new()),
            rows: Arc::new(Vec::new()),
            styled_cache: Rc::new(RefCell::new(StyledLineCache::default())),
            collapsed: HashSet::new(),
            expansion: ExpansionState::default(),
            mode: Mode::Unified,
            ignore_whitespace: false,
            embedded: false,
            scroll_handle: UniformListScrollHandle::new(),
            current_hunk: 0,
            focus: cx.focus_handle(),
            busy: false,
            armed_discard: None,
            error: None,
            load_gen: 0,
            show_skeleton: false,
        };
        view.reload(cx);
        view
    }

    /// Updates the diff target in place (reused by `/code` when switching files/commits).
    pub fn set_target(&mut self, repo_root: PathBuf, spec: DiffSpec, path: Option<PathBuf>, options: DiffViewOptions, cx: &mut Context<Self>) {
        let target_changed = self.repo_root != repo_root || self.spec != spec || self.path != path || self.ignore_whitespace != options.ignore_whitespace;
        let view_changed = options.mode.is_some_and(|m| m != self.mode) || self.embedded != options.embedded;
        if let Some(m) = options.mode {
            self.mode = m;
        }
        self.embedded = options.embedded;
        if target_changed {
            self.repo_root = repo_root;
            self.spec = spec;
            self.path = path;
            self.ignore_whitespace = options.ignore_whitespace;
            self.collapsed.clear();
            self.expansion = ExpansionState::default();
            self.current_hunk = 0;
            self.files = None;
            self.prepared = Arc::new(Vec::new());
            self.rows = Arc::new(Vec::new());
            self.styled_cache.borrow_mut().entries.clear();
            self.reload(cx);
        } else if view_changed {
            self.rebuild();
            cx.notify();
        }
    }

    /// Scrolls the diff viewport to the previous or next hunk header row.
    pub fn step_hunk(&mut self, delta: isize, cx: &mut Context<Self>) {
        if let Some((next_hunk, row_idx)) = next_hunk_row_index(&self.rows, self.current_hunk, delta) {
            self.current_hunk = next_hunk;
            self.scroll_handle.scroll_to_item(row_idx, ScrollStrategy::Top);
            cx.notify();
        }
    }

    pub fn summary(&self) -> String {
        match &self.files {
            None => "loading".into(),
            Some(Err(e)) => format!("error {e}"),
            Some(Ok(files)) => format!(
                "{} files, {} hunks, {} rows, mode {:?}",
                files.len(),
                files.iter().map(|f| f.hunks.len()).sum::<usize>(),
                self.rows.len(),
                self.mode
            ),
        }
    }

    pub fn reload(&mut self, cx: &mut Context<Self>) {
        self.load_gen = self.load_gen.wrapping_add(1);
        let generation = self.load_gen;
        if self.files.is_none() {
            self.show_skeleton = false;
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(Duration::from_millis(150)).await;
                let _ = this.update(cx, |v, cx| {
                    if v.load_gen == generation && v.files.is_none() {
                        v.show_skeleton = true;
                        cx.notify();
                    }
                });
            })
            .detach();
        }
        let (root, target, path, ignore_ws) = (self.repo_root.clone(), self.spec.to_target(), self.path.clone(), self.ignore_whitespace);
        let io_task = v_core::rt::current_or_global_handle().spawn(async move {
            let repo = Repo::discover(&root).await?.ok_or(DiffError::NotGitRepository)?;
            let files = repo.diff_with_options(&target, path.as_deref(), ignore_ws).await?;
            let mut sources = Vec::with_capacity(files.len());
            for f in &files {
                let rel_path = f.new_path.as_deref().or(f.old_path.as_deref());
                let bytes = match (!f.binary).then_some(rel_path).flatten() {
                    Some(p) => read_source_bytes(&repo, &target, p).await,
                    None => None,
                };
                sources.push(bytes);
            }
            Ok::<_, DiffError>((files, sources))
        });
        cx.spawn(async move |this, cx| {
            let result = match io_task.await {
                Ok(Ok((files, sources))) => {
                    cx.background_spawn(async move {
                        let prepared: Vec<PreparedFile> = files.iter().zip(sources).map(|(f, bytes)| prepare_file_highlighting(f, bytes)).collect();
                        Ok::<_, DiffError>((files, prepared))
                    })
                    .await
                }
                Ok(Err(err)) => Err(err),
                Err(err) => Err(DiffError::TaskJoin(err)),
            };
            let _ = this.update(cx, |v, cx| {
                if v.load_gen != generation {
                    return;
                }
                match result {
                    Ok((files, prepared)) => {
                        let len = files.len();
                        v.collapsed.retain(|&idx| idx < len);
                        v.files = Some(Ok(Arc::new(files)));
                        v.prepared = Arc::new(prepared);
                    }
                    Err(err) => {
                        v.files = Some(Err(err));
                        v.prepared = Arc::new(Vec::new());
                    }
                }
                v.show_skeleton = false;
                v.rebuild();
                cx.notify();
            });
        })
        .detach();
    }

    fn rebuild(&mut self) {
        self.rows = Arc::new(match &self.files {
            Some(Ok(files)) => rows_with_state(files, &self.prepared, self.mode, &self.collapsed, &self.expansion),
            _ => Vec::new(),
        });
        self.styled_cache.borrow_mut().entries.clear();
    }

    pub(super) fn set_mode(&mut self, mode: Mode, cx: &mut Context<Self>) {
        self.mode = mode;
        self.rebuild();
        cx.notify();
    }

    pub(super) fn toggle_ignore_whitespace(&mut self, cx: &mut Context<Self>) {
        self.ignore_whitespace = !self.ignore_whitespace;
        self.reload(cx);
    }

    pub(super) fn toggle_expand_all_context(&mut self, cx: &mut Context<Self>) {
        self.expansion.expand_all = !self.expansion.expand_all;
        self.rebuild();
        cx.notify();
    }

    pub(super) fn expand_hunk_up(&mut self, file: usize, hunk: usize, cx: &mut Context<Self>) {
        *self.expansion.up.entry((file, hunk)).or_insert(0) += CONTEXT_EXPAND_STEP;
        self.rebuild();
        cx.notify();
    }

    pub(super) fn expand_hunk_down(&mut self, file: usize, after_hunk: usize, cx: &mut Context<Self>) {
        *self.expansion.down.entry((file, after_hunk)).or_insert(0) += CONTEXT_EXPAND_STEP;
        self.rebuild();
        cx.notify();
    }

    pub(super) fn toggle_file(&mut self, file: usize, cx: &mut Context<Self>) {
        if !self.collapsed.remove(&file) {
            self.collapsed.insert(file);
        }
        self.rebuild();
        cx.notify();
    }

    pub(super) fn all_expandable_collapsed(&self) -> bool {
        let Some(Ok(files)) = &self.files else {
            return false;
        };
        let mut any = false;
        for (i, f) in files.iter().enumerate() {
            if !f.hunks.is_empty() {
                any = true;
                if !self.collapsed.contains(&i) {
                    return false;
                }
            }
        }
        any
    }

    pub(super) fn toggle_all_files(&mut self, cx: &mut Context<Self>) {
        let Some(Ok(files)) = &self.files else {
            return;
        };
        if self.all_expandable_collapsed() {
            self.collapsed.clear();
        } else {
            self.collapsed.clear();
            for (i, f) in files.iter().enumerate() {
                if !f.hunks.is_empty() {
                    self.collapsed.insert(i);
                }
            }
        }
        self.rebuild();
        cx.notify();
    }

    pub(super) fn arm_discard(&mut self, file: usize, hunk: usize, cx: &mut Context<Self>) {
        self.armed_discard = Some((file, hunk));
        cx.notify();
    }

    pub(super) fn cancel_discard(&mut self, cx: &mut Context<Self>) {
        if self.armed_discard.take().is_some() {
            cx.notify();
        }
    }

    pub(super) fn hunk_op(&mut self, file: usize, hunk: usize, op: HunkOp, cx: &mut Context<Self>) {
        self.armed_discard = None;
        let Some(Ok(files)) = &self.files else { return };
        let (Some(f), root) = (files.get(file).cloned(), self.repo_root.clone()) else {
            return;
        };
        let Some(h) = f.hunks.get(hunk).cloned() else { return };
        self.busy = true;
        let task = v_core::rt::current_or_global_handle().spawn(async move {
            let repo = Repo::discover(&root).await?.ok_or(DiffError::NotGitRepository)?;
            match op {
                HunkOp::Stage => repo.stage_hunk(&f, &h).await?,
                HunkOp::Unstage => repo.unstage_hunk(&f, &h).await?,
                HunkOp::Discard => repo.discard_hunk(&f, &h).await?,
            }
            Ok::<(), DiffError>(())
        });
        cx.spawn(async move |this, cx| {
            let result = match task.await {
                Ok(res) => res,
                Err(err) => Err(DiffError::TaskJoin(err)),
            };
            let _ = this.update(cx, |v, cx| {
                v.busy = false;
                v.error = result.err().map(|e| e.to_string());
                v.reload(cx);
                cx.emit(DiffChanged);
            });
        })
        .detach();
    }
}

impl EventEmitter<DiffChanged> for DiffView {}

impl Focusable for DiffView {
    fn focus_handle(&self, _: &gpui::App) -> FocusHandle {
        self.focus.clone()
    }
}

impl DiffView {
    pub(super) fn spec_label(&self) -> String {
        match &self.spec {
            DiffSpec::Unstaged => "Unstaged".to_string(),
            DiffSpec::Staged => "Staged".to_string(),
            DiffSpec::Uncommitted => "Uncommitted".to_string(),
            DiffSpec::Commit { id } => format!("Commit {}", &id[..id.len().min(10)]),
            DiffSpec::Range { from, to } => format!("{from}..{to}"),
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use v_core::git::{DiffLine, Hunk};

    fn line(kind: LineKind, old: Option<u32>, new: Option<u32>, text: &str) -> DiffLine {
        DiffLine {
            kind,
            old_no: old,
            new_no: new,
            text: text.into(),
            emphasis: vec![],
        }
    }

    fn file() -> FileDiff {
        FileDiff {
            old_path: Some("a.rs".into()),
            new_path: Some("a.rs".into()),
            change: Change::Modified,
            binary: false,
            added: 3,
            removed: 1,
            hunks: vec![Hunk {
                header: "@@ -1,3 +1,5 @@".into(),
                old_start: 1,
                old_lines: 3,
                new_start: 1,
                new_lines: 5,
                lines: vec![
                    line(LineKind::Context, Some(1), Some(1), "a"),
                    line(LineKind::Removed, Some(2), None, "b"),
                    line(LineKind::Added, None, Some(2), "B"),
                    line(LineKind::Added, None, Some(3), "B2"),
                    line(LineKind::Added, None, Some(4), "B3"),
                    line(LineKind::Context, Some(3), Some(5), "c"),
                ],
            }],
        }
    }

    #[test]
    fn unified_has_one_row_per_line() {
        let r = rows(&[file()], Mode::Unified);
        assert_eq!(r.len(), 2 + 6);
        assert!(matches!(r[0], Row::File { added: 3, removed: 1, .. }));
        assert!(matches!(r[1], Row::Hunk { file: 0, hunk: 0, .. }));
    }

    #[test]
    fn split_pairs_removed_with_added() {
        let r = rows(&[file()], Mode::Split);
        // context, (b|B), (_|B2), (_|B3), context
        assert_eq!(r.len(), 2 + 5);
        let Row::Pair { left, right } = &r[3] else { panic!() };
        assert_eq!(left.as_ref().unwrap().text, "b");
        assert_eq!(left.as_ref().unwrap().no, Some(2));
        assert_eq!(right.as_ref().unwrap().text, "B");
        let Row::Pair { left, right } = &r[5] else { panic!() };
        assert!(left.is_none());
        assert_eq!(right.as_ref().unwrap().text, "B3");
        let Row::Pair { left, right } = &r[6] else { panic!() };
        assert_eq!((left.as_ref().unwrap().no, right.as_ref().unwrap().no), (Some(3), Some(5)));
    }

    #[test]
    fn collapsed_file_hides_hunks_and_lines() {
        let collapsed = HashSet::from([0]);
        let r = rows_with_state(&[file()], &[], Mode::Unified, &collapsed, &ExpansionState::default());
        assert_eq!(r.len(), 1);
        assert!(matches!(r[0], Row::File { collapsed: true, hunks: 1, .. }));
    }

    #[test]
    fn merges_syntax_and_word_emphasis_without_overlap() {
        let palette = crate::kit::ThemePalette::test_light();
        let text = "let count = 42;";
        let syntax = vec![(0..3, HighlightKind::Keyword), (12..14, HighlightKind::Number)];
        let emphasis = 2..6;
        let merged = merge_highlight_ranges(text.len(), text, &syntax, std::slice::from_ref(&emphasis), palette.added_emphasis, &palette);
        let ranges: Vec<Range<usize>> = merged.iter().map(|(r, _)| r.clone()).collect();
        assert_eq!(ranges, vec![0..2, 2..3, 3..6, 12..14]);
        assert!(merged[0].1.color.is_some() && merged[0].1.background_color.is_none());
        assert!(merged[1].1.color.is_some() && merged[1].1.background_color.is_some());
        assert!(merged[2].1.color.is_none() && merged[2].1.background_color.is_some());
        assert!(merged[3].1.color.is_some() && merged[3].1.background_color.is_none());
    }

    #[test]
    fn incremental_context_expansion_reveals_hidden_lines() {
        let mut f = file();
        f.hunks[0].old_start = 5;
        f.hunks[0].new_start = 5;
        let prep = PreparedFile {
            source_lines: (1..=12).map(|n| format!("line {n}")).collect(),
            source_syntax: vec![Vec::new(); 12],
            hunk_syntax: vec![vec![Vec::new(); 6]],
        };
        let initial = rows_with_state(
            std::slice::from_ref(&f),
            std::slice::from_ref(&prep),
            Mode::Unified,
            &HashSet::new(),
            &ExpansionState::default(),
        );
        assert!(matches!(
            initial[1],
            Row::Hunk {
                can_expand_up: true,
                hidden_lines: 4,
                ..
            }
        ));
        assert!(matches!(initial.last(), Some(Row::ExpandTail { hidden_lines: 3, .. })));

        let mut exp = ExpansionState::default();
        exp.up.insert((0, 0), 2);
        let expanded = rows_with_state(&[f], &[prep], Mode::Unified, &HashSet::new(), &exp);
        assert!(matches!(
            expanded[1],
            Row::Hunk {
                can_expand_up: true,
                hidden_lines: 2,
                ..
            }
        ));
        assert!(matches!(&expanded[2], Row::Line { new_no: Some(3), .. }));
        assert!(matches!(&expanded[3], Row::Line { new_no: Some(4), .. }));
    }

    #[test]
    fn splits_hunk_header_into_range_and_context() {
        assert_eq!(split_hunk_header("@@ -1,3 +1,5 @@ fn render()"), ("@@ -1,3 +1,5 @@", "fn render()"));
        assert_eq!(split_hunk_header("@@ -1,3 +1,5 @@"), ("@@ -1,3 +1,5 @@", ""));
    }

    #[test]
    fn actions_follow_the_target() {
        assert_eq!(hunk_actions(&DiffSpec::Unstaged), (true, false, true));
        assert_eq!(hunk_actions(&DiffSpec::Staged), (false, true, false));
        assert_eq!(hunk_actions(&DiffSpec::Commit { id: "x".into() }), (false, false, false));
    }
}
