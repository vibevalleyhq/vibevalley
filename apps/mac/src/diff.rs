//! The diff view, painted by GPUI: unified or side by side, word emphasis
//! from `DiffLine::emphasis`, and per-hunk stage / unstage / discard.

use std::collections::{HashMap, HashSet};
use std::ops::Range;
use std::path::{Path, PathBuf};
use std::sync::Arc;
use std::time::Duration;

use gpui::{
    AnyElement, AppContext as _, Context, EventEmitter, FocusHandle, Focusable, FontWeight, HighlightStyle, Hsla, InteractiveElement as _, IntoElement,
    ParentElement as _, Render, StatefulInteractiveElement as _, Styled as _, StyledText, Window, div, px, uniform_list,
};
use v_core::git::{Change, DiffTarget, FileDiff, LineKind, Repo};
use v_vfs::{HighlightKind, Language};
use vibevalley_workspace::DiffSpec;

use crate::icon::{CompactIconTone, compact_icon_button, gpui_icon, icon_button};
use crate::theme::{Palette, Ui};
use crate::viewer::highlight::{clip_spans, highlight_lines};

const CONTEXT_EXPAND_STEP: u32 = 20;
const MAX_CONTEXT_FILE_BYTES: usize = 512 * 1024;

/// Emitted after a hunk was staged, unstaged or discarded.
pub struct DiffChanged;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Mode {
    Unified,
    Split,
}

#[derive(Debug, Clone, PartialEq)]
pub struct Side {
    pub no: Option<u32>,
    pub kind: LineKind,
    pub text: String,
    pub emphasis: Vec<Range<usize>>,
    pub syntax: Vec<(Range<usize>, HighlightKind)>,
}

#[derive(Debug, Clone, PartialEq)]
pub enum Row {
    File {
        file: usize,
        name: String,
        added: u32,
        removed: u32,
        change: Change,
        binary: bool,
        hunks: usize,
        collapsed: bool,
    },
    Hunk {
        file: usize,
        hunk: usize,
        header: String,
        can_expand_up: bool,
        can_expand_down: bool,
        hidden_lines: u32,
    },
    ExpandTail {
        file: usize,
        after_hunk: usize,
        hidden_lines: u32,
    },
    Line {
        old_no: Option<u32>,
        new_no: Option<u32>,
        side: Side,
    },
    Pair {
        left: Option<Side>,
        right: Option<Side>,
    },
}

type SyntaxSpans = Vec<(Range<usize>, HighlightKind)>;

#[derive(Debug, Clone, Copy, Default)]
pub struct DiffViewOptions {
    pub mode: Option<Mode>,
    pub ignore_whitespace: bool,
    pub word_wrap: bool,
}

#[derive(Debug, Clone, Default)]
struct PreparedFile {
    source_lines: Vec<String>,
    source_syntax: Vec<SyntaxSpans>,
    hunk_syntax: Vec<Vec<SyntaxSpans>>,
}

#[derive(Debug, Clone, Default)]
struct ExpansionState {
    up: HashMap<(usize, usize), u32>,
    down: HashMap<(usize, usize), u32>,
    expand_all: bool,
}

fn side(line: &v_core::git::DiffLine, no: Option<u32>, syntax: Vec<(Range<usize>, HighlightKind)>) -> Side {
    Side {
        no,
        kind: line.kind,
        text: line.text.clone(),
        emphasis: line.emphasis.clone(),
        syntax,
    }
}

fn context_side(no: u32, text: String, syntax: Vec<(Range<usize>, HighlightKind)>) -> Side {
    Side {
        no: Some(no),
        kind: LineKind::Context,
        text,
        emphasis: Vec::new(),
        syntax,
    }
}

fn push_context_range(out: &mut Vec<Row>, mode: Mode, prep: &PreparedFile, start_new: u32, end_new: u32, old_offset: i64) {
    if start_new == 0 || start_new > end_new {
        return;
    }
    let max_len = prep.source_lines.len() as u32;
    let clamped_end = end_new.min(max_len);
    for new_no in start_new..=clamped_end {
        let idx = (new_no - 1) as usize;
        let text = prep.source_lines[idx].clone();
        let syn = prep.source_syntax.get(idx).cloned().unwrap_or_default();
        let old_no = u32::try_from(new_no as i64 + old_offset).ok().filter(|&n| n > 0);
        match mode {
            Mode::Unified => out.push(Row::Line {
                old_no,
                new_no: Some(new_no),
                side: context_side(new_no, text, syn),
            }),
            Mode::Split => {
                let left = Side {
                    no: old_no,
                    kind: LineKind::Context,
                    text: text.clone(),
                    emphasis: Vec::new(),
                    syntax: syn.clone(),
                };
                let right = context_side(new_no, text, syn);
                out.push(Row::Pair {
                    left: Some(left),
                    right: Some(right),
                });
            }
        }
    }
}

const MAX_EAGER_FULL_FILE_HIGHLIGHT_BYTES: usize = 64 * 1024;

fn prepare_file_highlighting(f: &FileDiff, source_bytes: Option<Vec<u8>>) -> PreparedFile {
    let rel_path = f.new_path.as_deref().or(f.old_path.as_deref());
    let lang = rel_path.and_then(Language::from_path);
    let (source_lines, source_syntax) = match source_bytes {
        Some(bytes) if bytes.len() <= MAX_CONTEXT_FILE_BYTES => match String::from_utf8(bytes) {
            Ok(text) => {
                let lines: Vec<String> = text.lines().map(ToOwned::to_owned).collect();
                let syntax = match &lang {
                    Some(l) if text.len() <= MAX_EAGER_FULL_FILE_HIGHLIGHT_BYTES => {
                        let raw = highlight_lines(&text, l);
                        lines
                            .iter()
                            .enumerate()
                            .map(|(idx, line)| raw.get(idx).map(|s| clip_spans(line, s)).unwrap_or_default())
                            .collect()
                    }
                    _ => Vec::new(),
                };
                (lines, syntax)
            }
            Err(_) => (Vec::new(), Vec::new()),
        },
        _ => (Vec::new(), Vec::new()),
    };
    let hunk_syntax = f
        .hunks
        .iter()
        .map(|h| match &lang {
            Some(l) => {
                let joined: String = h.lines.iter().map(|line| line.text.trim_end_matches('\n')).collect::<Vec<_>>().join("\n");
                let raw = highlight_lines(&joined, l);
                h.lines
                    .iter()
                    .enumerate()
                    .map(|(idx, line)| {
                        let clean = line.text.trim_end_matches('\n');
                        raw.get(idx).map(|s| clip_spans(clean, s)).unwrap_or_default()
                    })
                    .collect()
            }
            None => vec![Vec::new(); h.lines.len()],
        })
        .collect();
    PreparedFile {
        source_lines,
        source_syntax,
        hunk_syntax,
    }
}

async fn read_source_bytes(repo: &Repo, target: &DiffTarget, path: &Path) -> Option<Vec<u8>> {
    match target {
        DiffTarget::Unstaged | DiffTarget::Uncommitted => v_core::fs::read(&repo.root().join(path)).await.ok(),
        DiffTarget::Staged => repo.show_file(None, path).await.ok(),
        DiffTarget::Commit(rev) => repo.show_file(Some(rev), path).await.ok(),
        DiffTarget::Range { to, .. } => repo.show_file(Some(to), path).await.ok(),
    }
}

fn file_display_name(f: &FileDiff) -> String {
    match (&f.old_path, &f.new_path) {
        (Some(old), Some(new)) if old != new => format!("{} → {}", old.display(), new.display()),
        (_, Some(new)) => new.to_string_lossy().into_owned(),
        (Some(old), None) => old.to_string_lossy().into_owned(),
        (None, None) => String::new(),
    }
}

/// Flattens files into display rows. Side by side, each run of removed
/// lines is paired line by line with the run of added lines after it.
#[cfg(test)]
pub fn rows(files: &[FileDiff], mode: Mode) -> Vec<Row> {
    rows_with_state(files, &[], mode, &HashSet::new(), &ExpansionState::default())
}

fn rows_with_state(files: &[FileDiff], prepared: &[PreparedFile], mode: Mode, collapsed: &HashSet<usize>, expansion: &ExpansionState) -> Vec<Row> {
    let mut out = Vec::new();
    let empty_prep = PreparedFile::default();
    for (fi, f) in files.iter().enumerate() {
        let is_collapsed = collapsed.contains(&fi);
        out.push(Row::File {
            file: fi,
            name: file_display_name(f),
            added: f.added,
            removed: f.removed,
            change: f.change,
            binary: f.binary,
            hunks: f.hunks.len(),
            collapsed: is_collapsed,
        });
        if is_collapsed {
            continue;
        }
        let prep = prepared.get(fi).unwrap_or(&empty_prep);
        let has_source = !prep.source_lines.is_empty();
        let mut prev_new_end: u32 = 0;
        let mut prev_old_end: u32 = 0;
        for (hi, h) in f.hunks.iter().enumerate() {
            let gap_start_new = if hi == 0 { 1 } else { prev_new_end.saturating_add(1) };
            let gap_end_new = h.new_start.saturating_sub(1);
            let gap_len = if has_source && gap_start_new <= gap_end_new {
                gap_end_new - gap_start_new + 1
            } else {
                0
            };
            let old_offset = if hi == 0 { 0i64 } else { prev_old_end as i64 - prev_new_end as i64 };
            let mut down = if hi > 0 && gap_len > 0 {
                if expansion.expand_all {
                    gap_len
                } else {
                    expansion.down.get(&(fi, hi - 1)).copied().unwrap_or(0).min(gap_len)
                }
            } else {
                0
            };
            let mut up = if gap_len > 0 {
                if expansion.expand_all {
                    gap_len.saturating_sub(down)
                } else {
                    expansion.up.get(&(fi, hi)).copied().unwrap_or(0).min(gap_len.saturating_sub(down))
                }
            } else {
                0
            };
            if down + up > gap_len {
                up = gap_len.saturating_sub(down);
            }
            if down > 0 {
                push_context_range(&mut out, mode, prep, gap_start_new, gap_start_new + down - 1, old_offset);
            }
            let hidden = gap_len.saturating_sub(down + up);
            if !(expansion.expand_all && hidden == 0 && hi > 0 && gap_len > 0) {
                out.push(Row::Hunk {
                    file: fi,
                    hunk: hi,
                    header: h.header.clone(),
                    can_expand_up: hidden > 0,
                    can_expand_down: hi > 0 && hidden > 0,
                    hidden_lines: hidden,
                });
            }
            if up > 0 {
                let up_start = gap_end_new.saturating_sub(up - 1);
                let up_old_offset = h.old_start as i64 - h.new_start as i64;
                push_context_range(&mut out, mode, prep, up_start, gap_end_new, up_old_offset);
            }
            let hunk_syn = prep.hunk_syntax.get(hi);
            let line_syntax = |idx: usize, l: &v_core::git::DiffLine| -> Vec<(Range<usize>, HighlightKind)> {
                if matches!(l.kind, LineKind::Added | LineKind::Context)
                    && let Some(new_no) = l.new_no
                    && let Some(s) = new_no.checked_sub(1).and_then(|i| prep.source_syntax.get(i as usize))
                    && !s.is_empty()
                {
                    return s.clone();
                }
                hunk_syn.and_then(|hs| hs.get(idx)).cloned().unwrap_or_default()
            };
            match mode {
                Mode::Unified => {
                    for (idx, l) in h.lines.iter().enumerate() {
                        out.push(Row::Line {
                            old_no: l.old_no,
                            new_no: l.new_no,
                            side: side(l, l.new_no.or(l.old_no), line_syntax(idx, l)),
                        });
                    }
                }
                Mode::Split => {
                    let mut i = 0;
                    while i < h.lines.len() {
                        let l = &h.lines[i];
                        match l.kind {
                            LineKind::Removed | LineKind::Added => {
                                let mut removed = Vec::new();
                                while i < h.lines.len() && h.lines[i].kind == LineKind::Removed {
                                    removed.push(side(&h.lines[i], h.lines[i].old_no, line_syntax(i, &h.lines[i])));
                                    i += 1;
                                }
                                let mut added = Vec::new();
                                while i < h.lines.len() && h.lines[i].kind == LineKind::Added {
                                    added.push(side(&h.lines[i], h.lines[i].new_no, line_syntax(i, &h.lines[i])));
                                    i += 1;
                                }
                                let n = removed.len().max(added.len());
                                let mut removed = removed.into_iter();
                                let mut added = added.into_iter();
                                for _ in 0..n {
                                    out.push(Row::Pair {
                                        left: removed.next(),
                                        right: added.next(),
                                    });
                                }
                            }
                            LineKind::NoNewline => {
                                out.push(Row::Pair {
                                    left: None,
                                    right: Some(side(l, None, Vec::new())),
                                });
                                i += 1;
                            }
                            LineKind::Context => {
                                let syn = line_syntax(i, l);
                                out.push(Row::Pair {
                                    left: Some(side(l, l.old_no, syn.clone())),
                                    right: Some(side(l, l.new_no, syn)),
                                });
                                i += 1;
                            }
                        }
                    }
                }
            }
            prev_new_end = h.new_start.saturating_add(h.new_lines.saturating_sub(1));
            prev_old_end = h.old_start.saturating_add(h.old_lines.saturating_sub(1));
            // Suppress unused mut warning when expansion is off
            let _ = &mut down;
        }
        if has_source && !f.hunks.is_empty() {
            let total_lines = prep.source_lines.len() as u32;
            if prev_new_end < total_lines {
                let tail_start = prev_new_end + 1;
                let tail_len = total_lines - prev_new_end;
                let last_hi = f.hunks.len() - 1;
                let down = if expansion.expand_all {
                    tail_len
                } else {
                    expansion.down.get(&(fi, last_hi)).copied().unwrap_or(0).min(tail_len)
                };
                if down > 0 {
                    let old_offset = prev_old_end as i64 - prev_new_end as i64;
                    push_context_range(&mut out, mode, prep, tail_start, tail_start + down - 1, old_offset);
                }
                let remaining = tail_len.saturating_sub(down);
                if remaining > 0 {
                    out.push(Row::ExpandTail {
                        file: fi,
                        after_hunk: last_hi,
                        hidden_lines: remaining,
                    });
                }
            }
        }
    }
    out
}

/// Which hunk actions a diff target allows: (stage, unstage, discard).
pub fn hunk_actions(spec: &DiffSpec) -> (bool, bool, bool) {
    match spec {
        DiffSpec::Unstaged => (true, false, true),
        DiffSpec::Staged => (false, true, false),
        DiffSpec::Uncommitted | DiffSpec::Commit { .. } | DiffSpec::Range { .. } => (false, false, false),
    }
}

#[derive(Clone, Copy)]
enum HunkOp {
    Stage,
    Unstage,
    Discard,
}

pub struct DiffView {
    repo_root: PathBuf,
    spec: DiffSpec,
    path: Option<PathBuf>,
    files: Option<Result<Arc<Vec<FileDiff>>, String>>,
    prepared: Arc<Vec<PreparedFile>>,
    rows: Arc<Vec<Row>>,
    collapsed: HashSet<usize>,
    expansion: ExpansionState,
    mode: Mode,
    ignore_whitespace: bool,
    word_wrap: bool,
    focus: FocusHandle,
    busy: bool,
    armed_discard: Option<(usize, usize)>,
    error: Option<String>,
    load_gen: u64,
    show_skeleton: bool,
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
            collapsed: HashSet::new(),
            expansion: ExpansionState::default(),
            mode: Mode::Unified,
            ignore_whitespace: false,
            word_wrap: false,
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
        let view_changed = options.mode.is_some_and(|m| m != self.mode) || self.word_wrap != options.word_wrap;
        if let Some(m) = options.mode {
            self.mode = m;
        }
        self.word_wrap = options.word_wrap;
        if target_changed {
            self.repo_root = repo_root;
            self.spec = spec;
            self.path = path;
            self.ignore_whitespace = options.ignore_whitespace;
            self.collapsed.clear();
            self.expansion = ExpansionState::default();
            self.files = None;
            self.prepared = Arc::new(Vec::new());
            self.rows = Arc::new(Vec::new());
            self.reload(cx);
        } else if view_changed {
            self.rebuild();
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
            let repo = Repo::discover(&root).await.map_err(|e| e.to_string())?.ok_or("not a git repository")?;
            let files = repo.diff_with_options(&target, path.as_deref(), ignore_ws).await.map_err(|e| e.to_string())?;
            let mut sources = Vec::with_capacity(files.len());
            for f in &files {
                let rel_path = f.new_path.as_deref().or(f.old_path.as_deref());
                let bytes = match (!f.binary).then_some(rel_path).flatten() {
                    Some(p) => read_source_bytes(&repo, &target, p).await,
                    None => None,
                };
                sources.push(bytes);
            }
            Ok::<_, String>((files, sources))
        });
        cx.spawn(async move |this, cx| {
            let result = match io_task.await {
                Ok(Ok((files, sources))) => {
                    cx.background_spawn(async move {
                        let prepared: Vec<PreparedFile> = files.iter().zip(sources).map(|(f, bytes)| prepare_file_highlighting(f, bytes)).collect();
                        Ok::<_, String>((files, prepared))
                    })
                    .await
                }
                Ok(Err(err)) => Err(err),
                Err(err) => Err(err.to_string()),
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
    }

    fn set_mode(&mut self, mode: Mode, cx: &mut Context<Self>) {
        self.mode = mode;
        self.rebuild();
        cx.notify();
    }

    fn toggle_ignore_whitespace(&mut self, cx: &mut Context<Self>) {
        self.ignore_whitespace = !self.ignore_whitespace;
        self.reload(cx);
    }

    fn toggle_expand_all_context(&mut self, cx: &mut Context<Self>) {
        self.expansion.expand_all = !self.expansion.expand_all;
        self.rebuild();
        cx.notify();
    }

    fn expand_hunk_up(&mut self, file: usize, hunk: usize, cx: &mut Context<Self>) {
        *self.expansion.up.entry((file, hunk)).or_insert(0) += CONTEXT_EXPAND_STEP;
        self.rebuild();
        cx.notify();
    }

    fn expand_hunk_down(&mut self, file: usize, after_hunk: usize, cx: &mut Context<Self>) {
        *self.expansion.down.entry((file, after_hunk)).or_insert(0) += CONTEXT_EXPAND_STEP;
        self.rebuild();
        cx.notify();
    }

    fn toggle_file(&mut self, file: usize, cx: &mut Context<Self>) {
        if !self.collapsed.remove(&file) {
            self.collapsed.insert(file);
        }
        self.rebuild();
        cx.notify();
    }

    fn all_expandable_collapsed(&self) -> bool {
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

    fn toggle_all_files(&mut self, cx: &mut Context<Self>) {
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

    fn arm_discard(&mut self, file: usize, hunk: usize, cx: &mut Context<Self>) {
        self.armed_discard = Some((file, hunk));
        cx.notify();
    }

    fn cancel_discard(&mut self, cx: &mut Context<Self>) {
        if self.armed_discard.take().is_some() {
            cx.notify();
        }
    }

    fn hunk_op(&mut self, file: usize, hunk: usize, op: HunkOp, cx: &mut Context<Self>) {
        self.armed_discard = None;
        let Some(Ok(files)) = &self.files else { return };
        let (Some(f), root) = (files.get(file).cloned(), self.repo_root.clone()) else {
            return;
        };
        let Some(h) = f.hunks.get(hunk).cloned() else { return };
        self.busy = true;
        let task = v_core::rt::current_or_global_handle().spawn(async move {
            let repo = Repo::discover(&root).await.map_err(|e| e.to_string())?.ok_or("not a git repository")?;
            match op {
                HunkOp::Stage => repo.stage_hunk(&f, &h).await,
                HunkOp::Unstage => repo.unstage_hunk(&f, &h).await,
                HunkOp::Discard => repo.discard_hunk(&f, &h).await,
            }
            .map_err(|e| e.to_string())
        });
        cx.spawn(async move |this, cx| {
            let result = task.await.unwrap_or_else(|e| Err(e.to_string()));
            let _ = this.update(cx, |v, cx| {
                v.busy = false;
                v.error = result.err();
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

fn transparent() -> Hsla {
    gpui::hsla(0.0, 0.0, 0.0, 0.0)
}

fn change_badge(change: Change, c: &Palette) -> (&'static str, Hsla, Hsla) {
    let warn_bg = Hsla {
        a: if c.dark { 0.20 } else { 0.12 },
        ..c.warning
    };
    let info_bg = Hsla {
        a: if c.dark { 0.20 } else { 0.12 },
        ..c.info
    };
    match change {
        Change::Added | Change::Untracked => ("A", c.added_bg, c.success),
        Change::Modified | Change::TypeChanged => ("M", warn_bg, c.warning),
        Change::Deleted => ("D", c.removed_bg, c.danger),
        Change::Renamed => ("R", info_bg, c.info),
        Change::Copied => ("C", info_bg, c.info),
        Change::Conflicted => ("!", c.removed_bg, c.danger),
        Change::Unmodified | Change::Ignored => ("·", c.hover, c.muted),
    }
}

fn split_hunk_header(header: &str) -> (&str, &str) {
    if let Some(rest) = header.strip_prefix("@@")
        && let Some(end) = rest.find("@@")
    {
        let split_at = 2 + end + 2;
        return (&header[..split_at], header[split_at..].trim_start());
    }
    (header, "")
}

fn max_line_number(files: &[FileDiff]) -> u32 {
    files
        .iter()
        .flat_map(|f| f.hunks.iter())
        .flat_map(|h| h.lines.iter())
        .filter_map(|l| l.old_no.max(l.new_no))
        .max()
        .unwrap_or(1)
}

fn totals(files: &[FileDiff]) -> (u32, u32) {
    files
        .iter()
        .fold((0u32, 0u32), |(a, r), f| (a.saturating_add(f.added), r.saturating_add(f.removed)))
}

fn line_colors(kind: LineKind, c: &Palette) -> (Option<Hsla>, Hsla, &'static str, Hsla) {
    match kind {
        LineKind::Added => (Some(c.added_bg), c.added_emphasis, "+", c.success),
        LineKind::Removed => (Some(c.removed_bg), c.removed_emphasis, "−", c.danger),
        LineKind::NoNewline => (None, c.hover, "\\", c.faint),
        LineKind::Context => (None, c.hover, " ", c.faint),
    }
}

fn merge_highlight_ranges(
    len: usize,
    text: &str,
    syntax: &[(Range<usize>, HighlightKind)],
    emphasis: &[Range<usize>],
    emph_bg: Hsla,
    c: &Palette,
) -> Vec<(Range<usize>, HighlightStyle)> {
    if syntax.is_empty() && emphasis.is_empty() {
        return Vec::new();
    }
    let valid_range = |r: &Range<usize>| r.start < r.end && r.end <= len && text.is_char_boundary(r.start) && text.is_char_boundary(r.end);
    let mut bounds: Vec<usize> = Vec::with_capacity((syntax.len() + emphasis.len()) * 2);
    for (r, _) in syntax {
        if valid_range(r) {
            bounds.push(r.start);
            bounds.push(r.end);
        }
    }
    for r in emphasis {
        if valid_range(r) {
            bounds.push(r.start);
            bounds.push(r.end);
        }
    }
    bounds.sort_unstable();
    bounds.dedup();
    let mut out = Vec::new();
    for pair in bounds.windows(2) {
        let (start, end) = (pair[0], pair[1]);
        if start >= end {
            continue;
        }
        let syn_kind = syntax.iter().find(|(r, _)| r.start <= start && end <= r.end).map(|(_, k)| *k);
        let in_emph = emphasis.iter().any(|r| r.start <= start && end <= r.end);
        if syn_kind.is_none() && !in_emph {
            continue;
        }
        out.push((
            start..end,
            HighlightStyle {
                color: syn_kind.map(|k| c.syntax(k)),
                background_color: in_emph.then_some(emph_bg),
                ..Default::default()
            },
        ));
    }
    out
}

fn styled(text: &str, syntax: &[(Range<usize>, HighlightKind)], emphasis: &[Range<usize>], color: Hsla, c: &Palette) -> StyledText {
    let clean = text.trim_end_matches('\n');
    let highlights = merge_highlight_ranges(clean.len(), clean, syntax, emphasis, color, c);
    StyledText::new(clean.to_string()).with_highlights(highlights)
}

fn gutter_number(no: Option<u32>, width: f32, tinted: bool, border_right: bool, c: &Palette) -> gpui::Div {
    let mut cell = div()
        .w(px(width))
        .h_full()
        .flex_none()
        .pr(px(8.0))
        .flex()
        .items_center()
        .justify_end()
        .text_color(c.faint)
        .child(no.map(|n| n.to_string()).unwrap_or_default());
    if !tinted {
        cell = cell.bg(c.surface);
    }
    if border_right {
        cell = cell.border_r_1().border_color(c.border);
    }
    cell
}

fn sign_cell(width: f32, sign: &'static str, color: Hsla) -> gpui::Div {
    div()
        .w(px(width))
        .h_full()
        .flex_none()
        .flex()
        .items_center()
        .justify_center()
        .font_weight(FontWeight::MEDIUM)
        .text_color(color)
        .child(sign)
}

fn code_cell(pad_right: f32, color: Hsla, text: StyledText) -> gpui::Div {
    div()
        .flex_1()
        .min_w_0()
        .h_full()
        .flex()
        .items_center()
        .pr(px(pad_right))
        .overflow_hidden()
        .whitespace_nowrap()
        .text_color(color)
        .child(text)
}

fn side_cell(s: Option<&Side>, width: f32, c: &Palette) -> impl IntoElement {
    let (bg, emph, sign, sign_color) = s.map_or((None, c.hover, " ", c.faint), |s| line_colors(s.kind, c));
    let mut cell = div().flex_1().min_w_0().h_full().flex().flex_row().items_center().overflow_hidden();
    if let Some(bg) = bg {
        cell = cell.bg(bg);
    } else if s.is_none() {
        cell = cell.bg(c.surface);
    }
    let text_color = if s.is_some_and(|s| s.kind == LineKind::NoNewline) { c.faint } else { c.text };
    let content = s.map_or_else(|| StyledText::new(""), |s| styled(&s.text, &s.syntax, &s.emphasis, emph, c));
    cell.child(gutter_number(s.and_then(|s| s.no), width, bg.is_some() || s.is_none(), true, c))
        .child(sign_cell(20.0, sign, sign_color))
        .child(code_cell(12.0, text_color, content))
}

fn diff_skeleton(line_height: f32, colors: &Palette) -> AnyElement {
    const ROWS: &[(f32, f32)] = &[
        (0.0, 260.0),
        (14.0, 320.0),
        (14.0, 210.0),
        (28.0, 290.0),
        (14.0, 180.0),
        (0.0, 240.0),
        (14.0, 350.0),
        (14.0, 220.0),
        (0.0, 140.0),
    ];
    let header = div()
        .h(px(line_height + 4.0))
        .w_full()
        .px(px(12.0))
        .flex()
        .flex_row()
        .items_center()
        .gap(px(8.0))
        .bg(colors.surface)
        .border_b_1()
        .border_color(colors.border)
        .child(div().size(px(14.0)).rounded(px(4.0)).bg(colors.hover))
        .child(div().w(px(180.0)).h(px(10.0)).rounded(px(4.0)).bg(colors.hover));
    let mut rows = div().size_full().flex().flex_col().child(header);
    for (i, &(indent, width)) in ROWS.iter().enumerate() {
        let bar_bg = if i % 2 == 0 { colors.hover } else { colors.surface };
        rows = rows.child(
            div()
                .h(px(line_height))
                .w_full()
                .flex()
                .flex_row()
                .items_center()
                .child(
                    div()
                        .w(px(46.0))
                        .h_full()
                        .flex_none()
                        .bg(colors.surface)
                        .border_r_1()
                        .border_color(colors.border)
                        .flex()
                        .items_center()
                        .justify_center()
                        .child(div().w(px(16.0)).h(px(8.0)).rounded(px(4.0)).bg(colors.hover)),
                )
                .child(
                    div()
                        .flex_1()
                        .min_w_0()
                        .h_full()
                        .pl(px(16.0 + indent))
                        .flex()
                        .items_center()
                        .child(div().w(px(width)).max_w_full().h(px(10.0)).rounded(px(4.0)).bg(bar_bg)),
                ),
        );
    }
    rows.into_any_element()
}

fn state_card(title: &'static str, detail: String, danger: bool, colors: &Palette) -> AnyElement {
    let (bg, border, title_color) = if danger {
        (colors.removed_bg, Hsla { a: 0.35, ..colors.danger }, colors.danger)
    } else {
        (colors.surface, colors.border, colors.text)
    };
    div()
        .size_full()
        .flex()
        .items_center()
        .justify_center()
        .p(px(24.0))
        .child(
            div()
                .max_w(px(420.0))
                .px(px(20.0))
                .py(px(16.0))
                .rounded(px(8.0))
                .border_1()
                .border_color(border)
                .bg(bg)
                .flex()
                .flex_col()
                .items_center()
                .gap(px(5.0))
                .child(div().text_size(px(13.0)).font_weight(FontWeight::SEMIBOLD).text_color(title_color).child(title))
                .child(
                    div()
                        .text_size(px(12.0))
                        .text_color(if danger { colors.text } else { colors.muted })
                        .child(detail),
                ),
        )
        .into_any_element()
}

impl Render for DiffView {
    fn render(&mut self, _: &mut Window, cx: &mut Context<Self>) -> impl IntoElement {
        let ui = Ui::get(cx);
        let colors = ui.colors.clone();
        let mono = ui.mono();
        let font_size = ui.settings.terminal_font_size;
        let line_height = (font_size * 1.7).round().max(22.0);
        let mode = self.mode;
        let stats = match &self.files {
            Some(Ok(files)) if !files.is_empty() => Some((files.len(), totals(files))),
            _ => None,
        };
        let multi_expandable = match &self.files {
            Some(Ok(files)) => files.len() > 1 && files.iter().any(|f| !f.hunks.is_empty()),
            _ => false,
        };
        let all_collapsed = self.all_expandable_collapsed();
        let segment = |id: &'static str, label: &'static str, active: bool| {
            let text_color = colors.text;
            let btn = div()
                .id(id)
                .h_full()
                .px(px(8.0))
                .flex()
                .items_center()
                .justify_center()
                .rounded(px(4.0))
                .cursor_pointer()
                .text_size(px(11.5))
                .font_weight(FontWeight::MEDIUM)
                .child(label);
            if active {
                btn.bg(colors.elevated).text_color(colors.text)
            } else {
                btn.bg(transparent()).text_color(colors.muted).hover(move |s| s.text_color(text_color))
            }
        };
        let toolbar = div()
            .h(px(34.0))
            .flex_none()
            .flex()
            .flex_row()
            .items_center()
            .gap(px(8.0))
            .px(px(12.0))
            .bg(colors.surface)
            .border_b_1()
            .border_color(colors.border)
            .child(
                div()
                    .flex_1()
                    .min_w_0()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.0))
                    .child(
                        div()
                            .flex_none()
                            .h(px(20.0))
                            .px(px(7.0))
                            .flex()
                            .items_center()
                            .rounded(px(4.0))
                            .border_1()
                            .border_color(colors.border)
                            .bg(colors.elevated)
                            .text_size(px(11.0))
                            .font_weight(FontWeight::MEDIUM)
                            .text_color(colors.text)
                            .child(self.spec_label()),
                    )
                    .children(self.path.as_ref().map(|p| {
                        div()
                            .min_w_0()
                            .overflow_hidden()
                            .text_ellipsis()
                            .whitespace_nowrap()
                            .font_family(mono.clone())
                            .text_size(px(12.0))
                            .text_color(colors.muted)
                            .child(p.display().to_string())
                    }))
                    .children(stats.map(|(file_count, (added, removed))| {
                        let stat_pill = |count: u32, bg: Hsla, fg: Hsla, text: String| {
                            div()
                                .h(px(19.0))
                                .px(px(5.0))
                                .flex()
                                .items_center()
                                .rounded(px(4.0))
                                .bg(if count > 0 { bg } else { colors.hover })
                                .font_family(mono.clone())
                                .text_size(px(11.0))
                                .font_weight(FontWeight::SEMIBOLD)
                                .text_color(if count > 0 { fg } else { colors.faint })
                                .child(text)
                        };
                        div()
                            .flex_none()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(6.0))
                            .child(div().text_size(px(11.5)).text_color(colors.faint).child(if file_count == 1 {
                                "1 file".to_string()
                            } else {
                                format!("{file_count} files")
                            }))
                            .child(stat_pill(added, colors.added_bg, colors.success, format!("+{added}")))
                            .child(stat_pill(removed, colors.removed_bg, colors.danger, format!("−{removed}")))
                    })),
            )
            .children(self.error.clone().map(|e| {
                div()
                    .max_w(px(260.0))
                    .h(px(22.0))
                    .px(px(7.0))
                    .flex()
                    .items_center()
                    .rounded(px(4.0))
                    .bg(colors.removed_bg)
                    .overflow_hidden()
                    .text_ellipsis()
                    .whitespace_nowrap()
                    .text_size(px(11.5))
                    .text_color(colors.danger)
                    .child(e)
            }))
            .child(
                div()
                    .flex_none()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(6.0))
                    .child(
                        div()
                            .h(px(24.0))
                            .p(px(2.0))
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(2.0))
                            .rounded(px(6.0))
                            .border_1()
                            .border_color(colors.border)
                            .bg(colors.hover)
                            .child(segment("unified", "Unified", mode == Mode::Unified).on_click(cx.listener(|v, _, _, cx| v.set_mode(Mode::Unified, cx))))
                            .child(segment("split", "Split", mode == Mode::Split).on_click(cx.listener(|v, _, _, cx| v.set_mode(Mode::Split, cx)))),
                    )
                    .child(
                        segment("ignore-ws", "−w", self.ignore_whitespace)
                            .h(px(24.0))
                            .border_1()
                            .border_color(colors.border)
                            .on_click(cx.listener(|v, _, _, cx| v.toggle_ignore_whitespace(cx))),
                    )
                    .children((!self.prepared.is_empty()).then(|| {
                        icon_button(
                            "expand-context",
                            if self.expansion.expand_all { "collapseAll" } else { "expandAll" },
                            if self.expansion.expand_all {
                                "Collapse context"
                            } else {
                                "Expand all context"
                            },
                            self.expansion.expand_all,
                            &colors,
                        )
                        .on_click(cx.listener(|v, _, _, cx| v.toggle_expand_all_context(cx)))
                    }))
                    .children(multi_expandable.then(|| {
                        icon_button(
                            "fold-all",
                            if all_collapsed { "expandAll" } else { "collapseAll" },
                            if all_collapsed { "Expand all" } else { "Collapse all" },
                            false,
                            &colors,
                        )
                        .on_click(cx.listener(|v, _, _, cx| v.toggle_all_files(cx)))
                    }))
                    .child(icon_button("refresh", "refresh", "Refresh", false, &colors).on_click(cx.listener(|v, _, _, cx| v.reload(cx)))),
            );
        let body: AnyElement = match &self.files {
            None if self.show_skeleton => diff_skeleton(line_height, &colors),
            None => div().size_full().into_any_element(),
            Some(Err(e)) => state_card("Could not read diff", e.clone(), true, &colors),
            Some(Ok(files)) if files.is_empty() => state_card("No changes", "This diff target is clean.".into(), false, &colors),
            Some(Ok(files)) => {
                let rows = self.rows.clone();
                let (can_stage, can_unstage, can_discard) = hunk_actions(&self.spec);
                let entity = cx.entity();
                let busy = self.busy;
                let armed_discard = self.armed_discard;
                let digits = max_line_number(files).max(1).to_string().len().max(3);
                let num_w = (digits as f32 * font_size * 0.64 + 16.0).ceil().max(40.0);
                let any_expandable = files.iter().any(|f| !f.hunks.is_empty());
                uniform_list("diff-rows", rows.len(), move |range, _, cx| {
                    let c = Ui::get(cx).colors.clone();
                    range
                        .map(|i| {
                            let base = div().h(px(line_height)).w_full().flex().flex_row().items_center();
                            match &rows[i] {
                                Row::File {
                                    file,
                                    name,
                                    added,
                                    removed,
                                    change,
                                    binary,
                                    hunks,
                                    collapsed,
                                } => {
                                    let file_idx = *file;
                                    let has_hunks = *hunks > 0;
                                    let (mark, badge_bg, badge_fg) = change_badge(*change, &c);
                                    let row_hover = c.hover;
                                    let mut row = div()
                                        .id(("diff-file", i))
                                        .h(px(line_height))
                                        .w_full()
                                        .flex()
                                        .flex_row()
                                        .items_center()
                                        .px(px(10.0))
                                        .gap(px(8.0))
                                        .bg(c.surface)
                                        .border_b_1()
                                        .border_color(c.border);
                                    if i > 0 && !matches!(rows[i - 1], Row::File { .. }) {
                                        row = row.border_t_1();
                                    }
                                    if has_hunks {
                                        let entity = entity.clone();
                                        row = row.cursor_pointer().hover(move |s| s.bg(row_hover)).on_click(move |_, _, cx| {
                                            entity.update(cx, |v, cx| v.toggle_file(file_idx, cx));
                                        });
                                    }
                                    row.children(any_expandable.then(|| {
                                        let slot = div().w(px(14.0)).flex_none().flex().items_center().justify_center();
                                        if has_hunks {
                                            slot.child(gpui_icon(
                                                if *collapsed { "expand" } else { "choose" },
                                                11.0,
                                                if *collapsed { c.muted } else { c.text },
                                            ))
                                        } else {
                                            slot
                                        }
                                    }))
                                    .child(
                                        div()
                                            .size(px(16.0))
                                            .flex_none()
                                            .flex()
                                            .items_center()
                                            .justify_center()
                                            .rounded(px(4.0))
                                            .bg(badge_bg)
                                            .text_size(px(10.5))
                                            .font_weight(FontWeight::SEMIBOLD)
                                            .text_color(badge_fg)
                                            .child(mark),
                                    )
                                    .child(
                                        div()
                                            .flex_1()
                                            .min_w_0()
                                            .overflow_hidden()
                                            .text_ellipsis()
                                            .whitespace_nowrap()
                                            .text_size(px(12.0))
                                            .font_weight(FontWeight::MEDIUM)
                                            .text_color(c.text)
                                            .child(name.clone()),
                                    )
                                    .children((*collapsed && has_hunks).then(|| {
                                        div().flex_none().text_size(px(11.0)).text_color(c.faint).child(if *hunks == 1 {
                                            "1 hunk".to_string()
                                        } else {
                                            format!("{hunks} hunks")
                                        })
                                    }))
                                    .children(binary.then(|| {
                                        div()
                                            .flex_none()
                                            .px(px(6.0))
                                            .rounded(px(4.0))
                                            .bg(c.hover)
                                            .text_size(px(10.5))
                                            .text_color(c.muted)
                                            .child("binary")
                                    }))
                                    .children((!binary).then(|| {
                                        let count_col = |count: u32, fg: Hsla, text: String| {
                                            div()
                                                .min_w(px(36.0))
                                                .flex()
                                                .justify_end()
                                                .text_size(px(11.5))
                                                .font_weight(FontWeight::MEDIUM)
                                                .text_color(if count > 0 { fg } else { c.faint })
                                                .child(text)
                                        };
                                        div()
                                            .flex_none()
                                            .flex()
                                            .flex_row()
                                            .items_center()
                                            .gap(px(6.0))
                                            .child(count_col(*added, c.success, format!("+{added}")))
                                            .child(count_col(*removed, c.danger, format!("−{removed}")))
                                    }))
                                    .into_any_element()
                                }
                                Row::Hunk {
                                    file,
                                    hunk,
                                    header,
                                    can_expand_up,
                                    can_expand_down,
                                    hidden_lines,
                                } => {
                                    let (file, hunk) = (*file, *hunk);
                                    let (range_part, context_part) = split_hunk_header(header);
                                    let hunk_bg = if c.dark { c.elevated } else { c.hover };
                                    let action = |id: &'static str, icon_name: &'static str, tooltip: &'static str, op: HunkOp| {
                                        let entity = entity.clone();
                                        let tone = if busy {
                                            CompactIconTone::Disabled
                                        } else {
                                            match op {
                                                HunkOp::Stage => CompactIconTone::Accent,
                                                HunkOp::Unstage => CompactIconTone::Default,
                                                HunkOp::Discard => CompactIconTone::Danger,
                                            }
                                        };
                                        compact_icon_button((id, i), icon_name, tooltip, tone, &c).on_click(move |_, _, cx| {
                                            if !busy {
                                                entity.update(cx, |v, cx| v.hunk_op(file, hunk, op, cx));
                                            }
                                        })
                                    };
                                    let mut row = base.px(px(10.0)).gap(px(4.0)).bg(hunk_bg).border_b_1().border_color(c.border);
                                    if hunk > 0 {
                                        row = row.border_t_1();
                                    }
                                    let is_armed_discard = armed_discard == Some((file, hunk));
                                    row.children((*can_expand_up).then(|| {
                                        let entity = entity.clone();
                                        compact_icon_button(("expand-up", i), "moveUp", "Expand up 20 lines", CompactIconTone::Default, &c).on_click(
                                            move |_, _, cx| {
                                                entity.update(cx, |v, cx| v.expand_hunk_up(file, hunk, cx));
                                            },
                                        )
                                    }))
                                    .children((*can_expand_down && hunk > 0).then(|| {
                                        let entity = entity.clone();
                                        compact_icon_button(("expand-down", i), "moveDown", "Expand down 20 lines", CompactIconTone::Default, &c).on_click(
                                            move |_, _, cx| {
                                                entity.update(cx, |v, cx| v.expand_hunk_down(file, hunk - 1, cx));
                                            },
                                        )
                                    }))
                                    .child(
                                        div()
                                            .flex_1()
                                            .min_w_0()
                                            .flex()
                                            .flex_row()
                                            .items_center()
                                            .gap(px(8.0))
                                            .overflow_hidden()
                                            .whitespace_nowrap()
                                            .child(
                                                div()
                                                    .flex_none()
                                                    .text_size(px(11.5))
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .text_color(c.info)
                                                    .child(range_part.to_string()),
                                            )
                                            .children((*hidden_lines > 0).then(|| {
                                                div()
                                                    .flex_none()
                                                    .text_size(px(11.0))
                                                    .text_color(c.faint)
                                                    .child(format!("({hidden_lines} hidden)"))
                                            }))
                                            .children((!context_part.is_empty()).then(|| {
                                                div()
                                                    .flex_1()
                                                    .min_w_0()
                                                    .overflow_hidden()
                                                    .text_ellipsis()
                                                    .whitespace_nowrap()
                                                    .text_size(px(11.5))
                                                    .text_color(c.muted)
                                                    .child(context_part.to_string())
                                            })),
                                    )
                                    .children((!is_armed_discard && can_stage).then(|| action("stage", "add", "Stage hunk", HunkOp::Stage)))
                                    .children((!is_armed_discard && can_unstage).then(|| action("unstage", "minus", "Unstage hunk", HunkOp::Unstage)))
                                    .children((!is_armed_discard && can_discard).then(|| {
                                        let entity = entity.clone();
                                        let tone = if busy { CompactIconTone::Disabled } else { CompactIconTone::Danger };
                                        compact_icon_button(("discard", i), "undo", "Discard hunk", tone, &c).on_click(move |_, _, cx| {
                                            if !busy {
                                                entity.update(cx, |v, cx| v.arm_discard(file, hunk, cx));
                                            }
                                        })
                                    }))
                                    .children(is_armed_discard.then(|| {
                                        let confirm_entity = entity.clone();
                                        let cancel_entity = entity.clone();
                                        let hover = c.hover;
                                        div()
                                            .flex_none()
                                            .flex()
                                            .flex_row()
                                            .items_center()
                                            .gap(px(4.0))
                                            .child(
                                                div()
                                                    .id(("discard-confirm", i))
                                                    .h(px(20.0))
                                                    .px(px(7.0))
                                                    .rounded(px(4.0))
                                                    .bg(c.danger)
                                                    .text_color(c.bg)
                                                    .text_size(px(11.0))
                                                    .font_weight(FontWeight::MEDIUM)
                                                    .flex()
                                                    .items_center()
                                                    .cursor_pointer()
                                                    .hover(|s| s.opacity(0.9))
                                                    .child("Discard")
                                                    .on_click(move |_, _, cx| {
                                                        if !busy {
                                                            confirm_entity.update(cx, |v, cx| v.hunk_op(file, hunk, HunkOp::Discard, cx));
                                                        }
                                                    }),
                                            )
                                            .child(
                                                div()
                                                    .id(("discard-cancel", i))
                                                    .h(px(20.0))
                                                    .px(px(7.0))
                                                    .rounded(px(4.0))
                                                    .border_1()
                                                    .border_color(c.border)
                                                    .bg(c.bg)
                                                    .text_color(c.text)
                                                    .text_size(px(11.0))
                                                    .flex()
                                                    .items_center()
                                                    .cursor_pointer()
                                                    .hover(move |s| s.bg(hover))
                                                    .child("Cancel")
                                                    .on_click(move |_, _, cx| {
                                                        cancel_entity.update(cx, |v, cx| v.cancel_discard(cx));
                                                    }),
                                            )
                                    }))
                                    .into_any_element()
                                }
                                Row::ExpandTail {
                                    file,
                                    after_hunk,
                                    hidden_lines,
                                } => {
                                    let (file, after_hunk) = (*file, *after_hunk);
                                    let hunk_bg = if c.dark { c.elevated } else { c.hover };
                                    let entity = entity.clone();
                                    base.px(px(10.0))
                                        .gap(px(6.0))
                                        .bg(hunk_bg)
                                        .border_t_1()
                                        .border_b_1()
                                        .border_color(c.border)
                                        .child(
                                            compact_icon_button(("expand-tail", i), "moveDown", "Expand down 20 lines", CompactIconTone::Default, &c).on_click(
                                                move |_, _, cx| {
                                                    entity.update(cx, |v, cx| v.expand_hunk_down(file, after_hunk, cx));
                                                },
                                            ),
                                        )
                                        .child(
                                            div()
                                                .text_size(px(11.0))
                                                .text_color(c.faint)
                                                .child(format!("Show more context ({hidden_lines} lines hidden)")),
                                        )
                                        .into_any_element()
                                }
                                Row::Line { old_no, new_no, side } => {
                                    let (bg, emph, sign, sign_color) = line_colors(side.kind, &c);
                                    let text_color = if side.kind == LineKind::NoNewline { c.faint } else { c.text };
                                    let mut row = base
                                        .child(gutter_number(*old_no, num_w, bg.is_some(), false, &c))
                                        .child(gutter_number(*new_no, num_w, bg.is_some(), true, &c))
                                        .child(sign_cell(22.0, sign, sign_color))
                                        .child(code_cell(14.0, text_color, styled(&side.text, &side.syntax, &side.emphasis, emph, &c)));
                                    if let Some(bg) = bg {
                                        row = row.bg(bg);
                                    }
                                    row.into_any_element()
                                }
                                Row::Pair { left, right } => base
                                    .child(side_cell(left.as_ref(), num_w, &c))
                                    .child(div().w(px(1.0)).h_full().flex_none().bg(c.border))
                                    .child(side_cell(right.as_ref(), num_w, &c))
                                    .into_any_element(),
                            }
                        })
                        .collect()
                })
                .size_full()
                .font_family(mono)
                .text_size(px(font_size))
                .into_any_element()
            }
        };
        div()
            .id("diff")
            .track_focus(&self.focus)
            .key_context("DiffView")
            .size_full()
            .flex()
            .flex_col()
            .bg(colors.bg)
            .text_color(colors.text)
            .child(toolbar)
            .child(div().flex_1().min_h_0().child(body))
    }
}

impl DiffView {
    fn spec_label(&self) -> String {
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
        let palette = Palette::light();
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
