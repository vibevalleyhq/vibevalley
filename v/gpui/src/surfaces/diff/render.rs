//! GPUI rendering for [`super::DiffView`].

use std::cell::RefCell;
use std::ops::Range;
use std::rc::Rc;
use std::sync::Arc;

use gpui::{
    AnyElement, Context, FontWeight, HighlightStyle, Hsla, InteractiveElement as _, IntoElement, ParentElement as _, Render, SharedString,
    StatefulInteractiveElement as _, Styled as _, StyledText, Window, div, px, uniform_list,
};
use v_core::git::{Change, LineKind};
use v_vfs::HighlightKind;

use crate::kit::{CompactIconTone, ThemeGlobal as Ui, ThemePalette as Palette, compact_icon_button, gpui_icon, icon_button, transparent};

use super::model::{Mode, Row, Side, hunk_actions, max_line_number, split_hunk_header, totals};
use super::view::{DiffView, HunkOp, StyledLineCache};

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

fn line_colors(kind: LineKind, c: &Palette) -> (Option<Hsla>, Hsla, &'static str, Hsla) {
    match kind {
        LineKind::Added => (Some(c.added_bg), c.added_emphasis, "+", c.success),
        LineKind::Removed => (Some(c.removed_bg), c.removed_emphasis, "−", c.danger),
        LineKind::NoNewline => (None, c.hover, "\\", c.faint),
        LineKind::Context => (None, c.hover, " ", c.faint),
    }
}

pub(super) fn merge_highlight_ranges(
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

fn styled_cached(
    cache: &Rc<RefCell<StyledLineCache>>,
    row_idx: usize,
    is_right: bool,
    text: &str,
    syntax: &[(Range<usize>, HighlightKind)],
    emphasis: &[Range<usize>],
    color: Hsla,
    c: &Palette,
) -> StyledText {
    let mut guard = cache.borrow_mut();
    if guard.dark != c.dark {
        guard.dark = c.dark;
        guard.entries.clear();
    }
    let (clean, highlights) = guard.entries.entry((row_idx, is_right)).or_insert_with(|| {
        let clean = text.trim_end_matches('\n');
        let merged = merge_highlight_ranges(clean.len(), clean, syntax, emphasis, color, c);
        (SharedString::from(clean.to_owned()), Arc::from(merged))
    });
    StyledText::new(clean.clone()).with_highlights(highlights.iter().cloned())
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

fn side_cell(s: Option<&Side>, row_idx: usize, is_right: bool, cache: &Rc<RefCell<StyledLineCache>>, width: f32, c: &Palette) -> impl IntoElement {
    let (bg, emph, sign, sign_color) = s.map_or((None, c.hover, " ", c.faint), |s| line_colors(s.kind, c));
    let mut cell = div().flex_1().min_w_0().h_full().flex().flex_row().items_center().overflow_hidden();
    if let Some(bg) = bg {
        cell = cell.bg(bg);
    } else if s.is_none() {
        cell = cell.bg(c.surface);
    }
    let text_color = if s.is_some_and(|s| s.kind == LineKind::NoNewline) { c.faint } else { c.text };
    let content = s.map_or_else(
        || StyledText::new(""),
        |s| styled_cached(cache, row_idx, is_right, &s.text, &s.syntax, &s.emphasis, emph, c),
    );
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
        let font_size = ui.config.terminal_font_size;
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
                        div()
                            .flex_none()
                            .flex()
                            .flex_row()
                            .items_center()
                            .gap(px(2.0))
                            .child(icon_button("prev-hunk", "moveUp", "Previous hunk", false, &colors).on_click(cx.listener(|v, _, _, cx| v.step_hunk(-1, cx))))
                            .child(icon_button("next-hunk", "moveDown", "Next hunk", false, &colors).on_click(cx.listener(|v, _, _, cx| v.step_hunk(1, cx))))
                    }))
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
                let styled_cache = self.styled_cache.clone();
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
                                        .child(code_cell(
                                            14.0,
                                            text_color,
                                            styled_cached(&styled_cache, i, false, &side.text, &side.syntax, &side.emphasis, emph, &c),
                                        ));
                                    if let Some(bg) = bg {
                                        row = row.bg(bg);
                                    }
                                    row.into_any_element()
                                }
                                Row::Pair { left, right } => base
                                    .child(side_cell(left.as_ref(), i, false, &styled_cache, num_w, &c))
                                    .child(div().w(px(1.0)).h_full().flex_none().bg(c.border))
                                    .child(side_cell(right.as_ref(), i, true, &styled_cache, num_w, &c))
                                    .into_any_element(),
                            }
                        })
                        .collect()
                })
                .track_scroll(&self.scroll_handle)
                .size_full()
                .font_family(mono)
                .text_size(px(font_size))
                .into_any_element()
            }
        };
        let embedded_error = self.embedded.then(|| self.error.clone()).flatten().map(|e| {
            div()
                .flex_none()
                .px(px(12.0))
                .py(px(6.0))
                .bg(colors.removed_bg)
                .border_b_1()
                .border_color(colors.border)
                .text_size(px(11.5))
                .text_color(colors.danger)
                .child(e)
        });
        div()
            .id("diff")
            .track_focus(&self.focus)
            .key_context("DiffView")
            .size_full()
            .flex()
            .flex_col()
            .bg(colors.bg)
            .text_color(colors.text)
            .children((!self.embedded).then_some(toolbar))
            .children(embedded_error)
            .child(div().flex_1().min_h_0().child(body))
    }
}
