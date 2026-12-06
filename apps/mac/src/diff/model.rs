//! Pure diff row layout, syntax preparation, and incremental context expansion.

use std::collections::{HashMap, HashSet};
use std::ops::Range;
use std::path::Path;

use v_core::git::{Change, DiffTarget, FileDiff, LineKind, Repo};
use v_vfs::{HighlightKind, Language};
use vibevalley_workspace::DiffSpec;

use crate::viewer::highlight::{clip_spans, highlight_lines};

pub(super) const CONTEXT_EXPAND_STEP: u32 = 20;
pub(super) const MAX_CONTEXT_FILE_BYTES: usize = 512 * 1024;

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
    pub embedded: bool,
}

#[derive(Debug, Clone, Default)]
pub(super) struct PreparedFile {
    pub(super) source_lines: Vec<String>,
    pub(super) source_syntax: Vec<SyntaxSpans>,
    pub(super) hunk_syntax: Vec<Vec<SyntaxSpans>>,
}

#[derive(Debug, Clone, Default)]
pub(super) struct ExpansionState {
    pub(super) up: HashMap<(usize, usize), u32>,
    pub(super) down: HashMap<(usize, usize), u32>,
    pub(super) expand_all: bool,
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

pub(super) fn prepare_file_highlighting(f: &FileDiff, source_bytes: Option<Vec<u8>>) -> PreparedFile {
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

pub(super) async fn read_source_bytes(repo: &Repo, target: &DiffTarget, path: &Path) -> Option<Vec<u8>> {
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

pub(super) fn rows_with_state(files: &[FileDiff], prepared: &[PreparedFile], mode: Mode, collapsed: &HashSet<usize>, expansion: &ExpansionState) -> Vec<Row> {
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

pub(super) fn split_hunk_header(header: &str) -> (&str, &str) {
    if let Some(rest) = header.strip_prefix("@@")
        && let Some(end) = rest.find("@@")
    {
        let split_at = 2 + end + 2;
        return (&header[..split_at], header[split_at..].trim_start());
    }
    (header, "")
}

pub(super) fn max_line_number(files: &[FileDiff]) -> u32 {
    files
        .iter()
        .flat_map(|f| f.hunks.iter())
        .flat_map(|h| h.lines.iter())
        .filter_map(|l| l.old_no.max(l.new_no))
        .max()
        .unwrap_or(1)
}

/// Returns the next `(hunk_ordinal, row_index)` when stepping through `Row::Hunk` entries by `delta`.
pub fn next_hunk_row_index(rows: &[Row], current_hunk: usize, delta: isize) -> Option<(usize, usize)> {
    let hunk_rows: Vec<usize> = rows
        .iter()
        .enumerate()
        .filter_map(|(idx, row)| matches!(row, Row::Hunk { .. }).then_some(idx))
        .collect();
    if hunk_rows.is_empty() {
        return None;
    }
    let len = hunk_rows.len() as isize;
    let clamped = (current_hunk.min(hunk_rows.len() - 1)) as isize;
    let next = (clamped + delta).rem_euclid(len) as usize;
    Some((next, hunk_rows[next]))
}

pub(super) fn totals(files: &[FileDiff]) -> (u32, u32) {
    files
        .iter()
        .fold((0u32, 0u32), |(a, r), f| (a.saturating_add(f.added), r.saturating_add(f.removed)))
}

#[cfg(test)]
mod tests {
    use super::*;

    fn sample_hunk(hunk: usize) -> Row {
        Row::Hunk {
            file: 0,
            hunk,
            header: format!("@@ -{hunk},1 +{hunk},1 @@"),
            can_expand_up: false,
            can_expand_down: false,
            hidden_lines: 0,
        }
    }

    #[test]
    fn regression_next_hunk_row_index_wraps_and_handles_empty() {
        assert_eq!(next_hunk_row_index(&[], 0, 1), None);
        let rows = vec![
            Row::ExpandTail {
                file: 0,
                after_hunk: 0,
                hidden_lines: 1,
            },
            sample_hunk(0),
            Row::ExpandTail {
                file: 0,
                after_hunk: 0,
                hidden_lines: 2,
            },
            sample_hunk(1),
            sample_hunk(2),
        ];
        assert_eq!(next_hunk_row_index(&rows, 0, 1), Some((1, 3)));
        assert_eq!(next_hunk_row_index(&rows, 2, 1), Some((0, 1)));
        assert_eq!(next_hunk_row_index(&rows, 0, -1), Some((2, 4)));
    }
}
