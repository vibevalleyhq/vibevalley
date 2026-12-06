//! True in-place inline text editing for [`super::WhiteboardView`] with native macOS IME
//! (`gpui::InputHandler`), cursor/selection navigation, clipboard support, and element-aligned layout.

use std::cell::Cell;
use std::ops::Range;
use std::rc::Rc;

use gpui::{
    AnyElement, App, Bounds, ClipboardItem, Context, Entity, FocusHandle, FontWeight, InputHandler, InteractiveElement as _, IntoElement, KeyDownEvent,
    MouseButton, ParentElement as _, Pixels, Point, Styled as _, UTF16Selection, Window, canvas, div, px,
};
use v_whiteboard::engine::{ElementKind, InlineEditTarget, Point2, Rect2, ShapeKind, resolve_arrow_label_positions, route_arrow, sample_polyline};

use super::WhiteboardView;
use super::vdp_bridge::{WbControlId, bounds_probe};
use crate::theme::Palette;

#[derive(Debug, Clone)]
struct EditSnapshot {
    title: String,
    body: String,
    editing_body: bool,
    cursor: usize,
    anchor: usize,
}

#[derive(Debug, Clone)]
pub(super) struct InlineEditState {
    pub(super) id: v_whiteboard::engine::ElementId,
    pub(super) milestone_index: Option<usize>,
    pub(super) title: String,
    pub(super) body: String,
    pub(super) has_body: bool,
    pub(super) editing_body: bool,
    pub(super) cursor: usize,
    pub(super) anchor: usize,
    pub(super) marked: Option<String>,
    pub(super) edit_bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    undo_stack: Vec<EditSnapshot>,
    redo_stack: Vec<EditSnapshot>,
}

impl InlineEditState {
    pub(super) fn from_target(target: InlineEditTarget, has_body: bool) -> Self {
        let len = target.title.len();
        Self {
            id: target.id,
            milestone_index: target.milestone_index,
            title: target.title,
            body: target.body,
            has_body,
            editing_body: false,
            cursor: len,
            // Select all on open so typing immediately replaces default placeholders (Figma/Excalidraw convention).
            anchor: 0,
            marked: None,
            edit_bounds: Rc::new(Cell::new(None)),
            undo_stack: Vec::new(),
            redo_stack: Vec::new(),
        }
    }

    fn snapshot(&self) -> EditSnapshot {
        EditSnapshot {
            title: self.title.clone(),
            body: self.body.clone(),
            editing_body: self.editing_body,
            cursor: self.cursor,
            anchor: self.anchor,
        }
    }

    fn push_undo(&mut self) {
        self.undo_stack.push(self.snapshot());
        if self.undo_stack.len() > 64 {
            self.undo_stack.remove(0);
        }
        self.redo_stack.clear();
    }

    pub(super) fn undo(&mut self) -> bool {
        let Some(prev) = self.undo_stack.pop() else {
            return false;
        };
        self.redo_stack.push(self.snapshot());
        self.marked = None;
        self.title = prev.title;
        self.body = prev.body;
        self.editing_body = prev.editing_body;
        self.cursor = prev.cursor;
        self.anchor = prev.anchor;
        true
    }

    pub(super) fn redo(&mut self) -> bool {
        let Some(next) = self.redo_stack.pop() else {
            return false;
        };
        self.undo_stack.push(self.snapshot());
        self.marked = None;
        self.title = next.title;
        self.body = next.body;
        self.editing_body = next.editing_body;
        self.cursor = next.cursor;
        self.anchor = next.anchor;
        true
    }

    pub(super) fn active_text(&self) -> &str {
        if self.editing_body { &self.body } else { &self.title }
    }

    fn active_text_mut(&mut self) -> &mut String {
        if self.editing_body { &mut self.body } else { &mut self.title }
    }

    pub(super) fn selection_range(&self) -> Range<usize> {
        let len = self.active_text().len();
        let a = clamp_char_boundary(self.active_text(), self.anchor.min(len));
        let c = clamp_char_boundary(self.active_text(), self.cursor.min(len));
        a.min(c)..a.max(c)
    }

    pub(super) fn selected_text(&self) -> &str {
        let r = self.selection_range();
        &self.active_text()[r]
    }

    pub(super) fn insert_text(&mut self, text: &str) {
        self.push_undo();
        self.marked = None;
        let range = self.selection_range();
        let s = self.active_text_mut();
        s.replace_range(range.clone(), text);
        let next = range.start + text.len();
        self.cursor = next;
        self.anchor = next;
    }

    pub(super) fn set_marked(&mut self, marked: Option<String>) {
        if let Some(m) = marked
            && !m.is_empty()
        {
            // Clear any active selection once IME composition begins so replacement is clean.
            let range = self.selection_range();
            if !range.is_empty() {
                self.active_text_mut().replace_range(range.clone(), "");
                self.cursor = range.start;
                self.anchor = range.start;
            }
            self.marked = Some(m);
        } else {
            self.marked = None;
        }
    }

    pub(super) fn backspace(&mut self) {
        self.marked = None;
        let range = self.selection_range();
        if !range.is_empty() {
            self.push_undo();
            self.active_text_mut().replace_range(range.clone(), "");
            self.cursor = range.start;
            self.anchor = range.start;
            return;
        }
        let cur = self.cursor;
        let prev = prev_char_boundary(self.active_text(), cur);
        if prev < cur {
            self.push_undo();
            self.active_text_mut().replace_range(prev..cur, "");
            self.cursor = prev;
            self.anchor = prev;
        }
    }

    pub(super) fn backspace_word(&mut self) {
        self.marked = None;
        let range = self.selection_range();
        if !range.is_empty() {
            self.push_undo();
            self.active_text_mut().replace_range(range.clone(), "");
            self.cursor = range.start;
            self.anchor = range.start;
            return;
        }
        let cur = self.cursor;
        let prev = prev_word_boundary(self.active_text(), cur);
        if prev < cur {
            self.push_undo();
            self.active_text_mut().replace_range(prev..cur, "");
            self.cursor = prev;
            self.anchor = prev;
        }
    }

    pub(super) fn backspace_to_start(&mut self) {
        self.marked = None;
        let end = self.selection_range().end;
        if end > 0 {
            self.push_undo();
            self.active_text_mut().replace_range(0..end, "");
            self.cursor = 0;
            self.anchor = 0;
        }
    }

    pub(super) fn delete_forward(&mut self) {
        self.marked = None;
        let range = self.selection_range();
        if !range.is_empty() {
            self.push_undo();
            self.active_text_mut().replace_range(range.clone(), "");
            self.cursor = range.start;
            self.anchor = range.start;
            return;
        }
        let cur = self.cursor;
        let next = next_char_boundary(self.active_text(), cur);
        if next > cur {
            self.push_undo();
            self.active_text_mut().replace_range(cur..next, "");
            self.anchor = cur;
        }
    }

    pub(super) fn move_left(&mut self, extend: bool, word: bool, to_start: bool) {
        self.marked = None;
        let range = self.selection_range();
        if !extend && !range.is_empty() && !word && !to_start {
            self.cursor = range.start;
            self.anchor = range.start;
            return;
        }
        let next = if to_start {
            0
        } else if word {
            prev_word_boundary(self.active_text(), self.cursor)
        } else {
            prev_char_boundary(self.active_text(), self.cursor)
        };
        self.cursor = next;
        if !extend {
            self.anchor = next;
        }
    }

    pub(super) fn move_right(&mut self, extend: bool, word: bool, to_end: bool) {
        self.marked = None;
        let range = self.selection_range();
        if !extend && !range.is_empty() && !word && !to_end {
            self.cursor = range.end;
            self.anchor = range.end;
            return;
        }
        let len = self.active_text().len();
        let next = if to_end {
            len
        } else if word {
            next_word_boundary(self.active_text(), self.cursor)
        } else {
            next_char_boundary(self.active_text(), self.cursor)
        };
        self.cursor = next;
        if !extend {
            self.anchor = next;
        }
    }

    pub(super) fn select_all(&mut self) {
        self.marked = None;
        self.anchor = 0;
        self.cursor = self.active_text().len();
    }

    pub(super) fn switch_field(&mut self, to_body: bool) {
        if !self.has_body {
            return;
        }
        self.marked = None;
        self.editing_body = to_body;
        let len = self.active_text().len();
        self.cursor = len;
        self.anchor = len;
    }

    fn text_slices(&self) -> (&str, &str, &str, &str) {
        let text = self.active_text();
        let r = self.selection_range();
        let before = &text[..r.start];
        let selected = &text[r.start..r.end];
        let marked = self.marked.as_deref().unwrap_or("");
        let after = &text[r.end..];
        (before, selected, marked, after)
    }
}

fn clamp_char_boundary(s: &str, idx: usize) -> usize {
    let mut i = idx.min(s.len());
    while i > 0 && !s.is_char_boundary(i) {
        i -= 1;
    }
    i
}

fn prev_char_boundary(s: &str, idx: usize) -> usize {
    let i = clamp_char_boundary(s, idx);
    if i == 0 {
        return 0;
    }
    s[..i].char_indices().next_back().map_or(0, |(pos, _)| pos)
}

fn next_char_boundary(s: &str, idx: usize) -> usize {
    let i = clamp_char_boundary(s, idx);
    if i >= s.len() {
        return s.len();
    }
    s[i..].chars().next().map_or(s.len(), |c| i + c.len_utf8())
}

fn prev_word_boundary(s: &str, idx: usize) -> usize {
    let mut i = clamp_char_boundary(s, idx);
    let prefix = &s[..i];
    let mut iter = prefix.char_indices().rev().peekable();
    while let Some(&(pos, ch)) = iter.peek() {
        if !ch.is_whitespace() {
            break;
        }
        i = pos;
        iter.next();
    }
    while let Some(&(pos, ch)) = iter.peek() {
        if ch.is_whitespace() {
            break;
        }
        i = pos;
        iter.next();
    }
    i
}

fn next_word_boundary(s: &str, idx: usize) -> usize {
    let i = clamp_char_boundary(s, idx);
    let suffix = &s[i..];
    let mut iter = suffix.char_indices().peekable();
    let mut off = 0;
    while let Some(&(pos, ch)) = iter.peek() {
        if !ch.is_whitespace() {
            break;
        }
        off = pos + ch.len_utf8();
        iter.next();
    }
    while let Some(&(pos, ch)) = iter.peek() {
        if ch.is_whitespace() {
            break;
        }
        off = pos + ch.len_utf8();
        iter.next();
    }
    (i + off).min(s.len())
}

/// Platform text/IME input handler for whiteboard inline editing: supports macOS Chinese/CJK
/// composition anchored directly at the edited element's screen bounds.
struct WhiteboardInlineInput {
    view: Entity<WhiteboardView>,
    bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
}

impl InputHandler for WhiteboardInlineInput {
    fn selected_text_range(&mut self, _ignore_disabled: bool, _: &mut Window, cx: &mut App) -> Option<UTF16Selection> {
        let ed = self.view.read(cx).inline_edit.as_ref()?;
        let r = ed.selection_range();
        let text = ed.active_text();
        let start = text[..r.start].encode_utf16().count();
        let end = text[..r.end].encode_utf16().count();
        Some(UTF16Selection {
            range: start..end,
            reversed: ed.cursor < ed.anchor,
        })
    }

    fn marked_text_range(&mut self, _: &mut Window, cx: &mut App) -> Option<Range<usize>> {
        let ed = self.view.read(cx).inline_edit.as_ref()?;
        let marked = ed.marked.as_ref()?;
        let base = ed.active_text()[..ed.selection_range().start].encode_utf16().count();
        Some(base..base + marked.encode_utf16().count())
    }

    fn text_for_range(&mut self, range: Range<usize>, _: &mut Option<Range<usize>>, _: &mut Window, cx: &mut App) -> Option<String> {
        let ed = self.view.read(cx).inline_edit.as_ref()?;
        let units: Vec<u16> = ed.active_text().encode_utf16().collect();
        let start = range.start.min(units.len());
        let end = range.end.min(units.len()).max(start);
        String::from_utf16(&units[start..end]).ok()
    }

    fn replace_text_in_range(&mut self, _: Option<Range<usize>>, text: &str, _: &mut Window, cx: &mut App) {
        self.view.update(cx, |view, cx| {
            if let Some(ed) = &mut view.inline_edit {
                ed.insert_text(text);
                cx.notify();
            }
        });
    }

    fn replace_and_mark_text_in_range(&mut self, _: Option<Range<usize>>, new_text: &str, _: Option<Range<usize>>, _: &mut Window, cx: &mut App) {
        self.view.update(cx, |view, cx| {
            if let Some(ed) = &mut view.inline_edit {
                ed.set_marked(Some(new_text.to_owned()));
                cx.notify();
            }
        });
    }

    fn unmark_text(&mut self, _: &mut Window, cx: &mut App) {
        self.view.update(cx, |view, cx| {
            if let Some(ed) = &mut view.inline_edit {
                ed.set_marked(None);
                cx.notify();
            }
        });
    }

    fn bounds_for_range(&mut self, _: Range<usize>, _: &mut Window, _: &mut App) -> Option<Bounds<Pixels>> {
        self.bounds.get()
    }

    fn character_index_for_point(&mut self, _: Point<Pixels>, _: &mut Window, _: &mut App) -> Option<usize> {
        None
    }

    fn apple_press_and_hold_enabled(&mut self) -> bool {
        true
    }
}

struct InlineLayout {
    x: f32,
    y: f32,
    w: f32,
    h: f32,
    font_size: f32,
    centered: bool,
    pill_bg: bool,
    pad_x: f32,
    pad_y: f32,
}

impl WhiteboardView {
    pub(super) fn open_inline_edit(&mut self, target: InlineEditTarget) {
        let has_body = self
            .controller
            .doc
            .element(&target.id)
            .is_some_and(|el| matches!(el.kind, ElementKind::Shape { .. } | ElementKind::Timeline { .. }));
        self.inline_edit = Some(InlineEditState::from_target(target, has_body));
    }

    /// Handles structural/navigation/clipboard keys during inline editing. Printable characters and
    /// CJK IME composition are delivered by macOS through [`WhiteboardInlineInput`].
    pub(super) fn handle_inline_key_down(&mut self, e: &KeyDownEvent, cx: &mut Context<Self>) -> bool {
        let Some(ed) = &mut self.inline_edit else {
            return false;
        };
        let mods = e.keystroke.modifiers;
        let cmd = mods.platform;
        let shift = mods.shift;
        let alt = mods.alt;
        match e.keystroke.key.as_str() {
            "escape" => {
                self.inline_edit = None;
                self.bump_frame();
                cx.notify();
                true
            }
            "enter" => {
                if shift && !cmd {
                    ed.insert_text("\n");
                    cx.notify();
                } else {
                    self.commit_inline_edit(cx);
                }
                true
            }
            "tab" => {
                if ed.has_body {
                    let next = !ed.editing_body;
                    ed.switch_field(next);
                    cx.notify();
                } else {
                    self.commit_inline_edit(cx);
                }
                true
            }
            "backspace" => {
                if cmd {
                    ed.backspace_to_start();
                } else if alt {
                    ed.backspace_word();
                } else {
                    ed.backspace();
                }
                cx.notify();
                true
            }
            "delete" => {
                ed.delete_forward();
                cx.notify();
                true
            }
            "left" => {
                ed.move_left(shift, alt, cmd);
                cx.notify();
                true
            }
            "right" => {
                ed.move_right(shift, alt, cmd);
                cx.notify();
                true
            }
            "home" => {
                ed.move_left(shift, false, true);
                cx.notify();
                true
            }
            "end" => {
                ed.move_right(shift, false, true);
                cx.notify();
                true
            }
            "z" if cmd => {
                let changed = if shift { ed.redo() } else { ed.undo() };
                if changed {
                    cx.notify();
                }
                true
            }
            "a" if cmd => {
                ed.select_all();
                cx.notify();
                true
            }
            "c" if cmd => {
                let sel = ed.selected_text().to_owned();
                if !sel.is_empty() {
                    cx.write_to_clipboard(ClipboardItem::new_string(sel));
                }
                true
            }
            "x" if cmd => {
                let sel = ed.selected_text().to_owned();
                if !sel.is_empty() {
                    cx.write_to_clipboard(ClipboardItem::new_string(sel));
                    ed.backspace();
                    cx.notify();
                }
                true
            }
            "v" if cmd => {
                if let Some(text) = cx.read_from_clipboard().and_then(|item| item.text()) {
                    let clean = if ed.editing_body { text } else { text.replace(['\r', '\n'], " ") };
                    ed.insert_text(&clean);
                    cx.notify();
                }
                true
            }
            _ => {
                // Swallow modified shortcuts while editing, but let unmodified printable keys fall
                // through to macOS InputHandler so CJK IME and dead keys work natively.
                cmd || mods.control
            }
        }
    }

    pub(super) fn render_inline_editor(&self, colors: &Palette, cx: &mut Context<Self>) -> Option<AnyElement> {
        let edit = self.inline_edit.as_ref()?;
        let zoom = (self.controller.camera.zoom as f32).clamp(0.4, 3.0);
        let layout = self.inline_layout(&edit.id, edit.milestone_index, zoom)?;

        let render_active_line = |font_size: f32, weight: FontWeight, text_color: gpui::Hsla, placeholder: &str| {
            let (before, selected, marked, after) = edit.text_slices();
            let empty = before.is_empty() && selected.is_empty() && marked.is_empty() && after.is_empty();
            let caret = div().w(px(1.5)).h(px((font_size * 1.18).max(12.0))).bg(colors.accent).flex_shrink_0();
            let mut line = div()
                .flex()
                .flex_row()
                .flex_wrap()
                .items_center()
                .text_size(px(font_size))
                .font_weight(weight)
                .text_color(text_color);
            if layout.centered {
                line = line.justify_center();
            }
            if empty {
                line = line
                    .child(caret)
                    .child(div().text_color(colors.muted.opacity(0.65)).child(placeholder.to_owned()));
            } else {
                if !before.is_empty() {
                    line = line.child(before.to_owned());
                }
                if !selected.is_empty() {
                    line = line.child(
                        div()
                            .rounded(px(2.0))
                            .bg(colors.accent.opacity(0.24))
                            .text_color(text_color)
                            .child(selected.to_owned()),
                    );
                } else {
                    line = line.child(caret);
                }
                if !marked.is_empty() {
                    line = line.child(div().border_b_1().border_color(colors.accent).child(marked.to_owned()));
                }
                if !after.is_empty() {
                    line = line.child(after.to_owned());
                }
            }
            line
        };

        let is_en = vibevalley_core::i18n::locale().starts_with("en");
        let title_placeholder = if is_en { "Type…" } else { "输入内容…" };
        let body_placeholder = if is_en { "Add note…" } else { "补充说明…" };
        let body_font = (layout.font_size * 0.85).clamp(10.0, 24.0);
        let show_body = edit.has_body && (edit.editing_body || !edit.body.is_empty());

        let title_row = if !edit.editing_body {
            render_active_line(layout.font_size, FontWeight::SEMIBOLD, colors.text, title_placeholder).into_any_element()
        } else {
            let mut row = div()
                .id("wb-inline-title")
                .flex()
                .flex_row()
                .items_center()
                .text_size(px(layout.font_size))
                .font_weight(FontWeight::SEMIBOLD)
                .text_color(if edit.title.is_empty() { colors.muted.opacity(0.6) } else { colors.text })
                .cursor_text()
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|this, _, _, cx| {
                        cx.stop_propagation();
                        if let Some(ed) = &mut this.inline_edit {
                            ed.switch_field(false);
                            cx.notify();
                        }
                    }),
                )
                .child(if edit.title.is_empty() {
                    title_placeholder.to_owned()
                } else {
                    edit.title.clone()
                });
            if layout.centered {
                row = row.justify_center();
            }
            row.into_any_element()
        };

        let mut surface = div()
            .id("wb-inline-surface")
            .relative()
            .min_w(px(layout.w))
            .min_h(px(layout.h))
            .px(px(layout.pad_x))
            .py(px(layout.pad_y))
            .flex()
            .flex_col()
            .gap(px((3.0 * zoom).clamp(2.0, 8.0)))
            .cursor_text()
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation());

        if layout.centered {
            surface = surface.items_center().justify_center();
        }
        if layout.pill_bg {
            surface = surface
                .rounded(px(6.0))
                .bg(colors.surface.opacity(0.94))
                .border_1()
                .border_color(colors.accent.opacity(0.6));
        }

        // Native IME hook: captures exact screen bounds during prepaint and registers
        // `WhiteboardInlineInput` during paint (GPUI requires `window.handle_input` in paint phase).
        let view_entity = cx.entity().clone();
        let focus_handle: FocusHandle = self.focus.clone();
        let bounds_cell = Rc::clone(&edit.edit_bounds);
        let bounds_cell_paint = Rc::clone(&edit.edit_bounds);
        let ime_hook = canvas(
            move |bounds, _, _| {
                bounds_cell.set(Some(bounds));
            },
            move |bounds, _, window, cx| {
                bounds_cell_paint.set(Some(bounds));
                window.handle_input(
                    &focus_handle,
                    WhiteboardInlineInput {
                        view: view_entity.clone(),
                        bounds: Rc::clone(&bounds_cell_paint),
                    },
                    cx,
                );
            },
        )
        .absolute()
        .inset_0();

        surface = surface
            .child(bounds_probe(WbControlId::InlineEditor, &self.control_bounds))
            .child(ime_hook)
            .child(title_row);

        if show_body {
            let body_el = if edit.editing_body {
                render_active_line(body_font, FontWeight::NORMAL, colors.muted, body_placeholder).into_any_element()
            } else {
                let mut row = div()
                    .id("wb-inline-body")
                    .flex()
                    .flex_row()
                    .items_center()
                    .text_size(px(body_font))
                    .text_color(colors.muted)
                    .cursor_text()
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|this, _, _, cx| {
                            cx.stop_propagation();
                            if let Some(ed) = &mut this.inline_edit {
                                ed.switch_field(true);
                                cx.notify();
                            }
                        }),
                    )
                    .child(edit.body.clone());
                if layout.centered {
                    row = row.justify_center();
                }
                row.into_any_element()
            };
            surface = surface.child(body_el);
        }

        Some(div().absolute().left(px(layout.x)).top(px(layout.y)).child(surface).into_any_element())
    }

    fn inline_layout(&self, id: &v_whiteboard::engine::ElementId, milestone_index: Option<usize>, zoom: f32) -> Option<InlineLayout> {
        let el = self.controller.doc.element(id)?;
        let cam = &self.controller.camera;
        let to_screen = |r: Rect2| -> (f32, f32, f32, f32) {
            let tl = cam.world_to_screen(Point2::new(r.x, r.y));
            let br = cam.world_to_screen(Point2::new(r.right(), r.bottom()));
            (tl.x as f32, tl.y as f32, (br.x - tl.x).max(0.0) as f32, (br.y - tl.y).max(0.0) as f32)
        };

        match &el.kind {
            ElementKind::Shape { shape, .. } => {
                let (x, y, w, h) = to_screen(el.bbox(&self.controller.lookup));
                let centered = !matches!(shape, ShapeKind::Sticky | ShapeKind::Card);
                Some(InlineLayout {
                    x,
                    y,
                    w: w.max(64.0),
                    h: h.max(28.0),
                    font_size: (13.0 * zoom).clamp(11.0, 32.0),
                    centered,
                    pill_bg: false,
                    pad_x: (10.0 * zoom).clamp(6.0, 20.0),
                    pad_y: (8.0 * zoom).clamp(4.0, 16.0),
                })
            }
            ElementKind::Container { .. } => {
                let (x, y, w, _) = to_screen(el.bbox(&self.controller.lookup));
                Some(InlineLayout {
                    x: x + (8.0 * zoom).clamp(4.0, 16.0),
                    y: y + (6.0 * zoom).clamp(4.0, 14.0),
                    w: (w - 16.0 * zoom).max(96.0),
                    h: (26.0 * zoom).clamp(22.0, 44.0),
                    font_size: (13.0 * zoom).clamp(11.0, 28.0),
                    centered: false,
                    pill_bg: false,
                    pad_x: 4.0,
                    pad_y: 2.0,
                })
            }
            ElementKind::Text { .. } => {
                let (x, y, w, h) = to_screen(el.bbox(&self.controller.lookup));
                Some(InlineLayout {
                    x,
                    y,
                    w: w.max(72.0),
                    h: h.max(26.0),
                    font_size: (14.0 * zoom).clamp(11.0, 36.0),
                    centered: false,
                    pill_bg: true,
                    pad_x: 6.0,
                    pad_y: 3.0,
                })
            }
            ElementKind::Arrow { from, to, bends, curve, .. } => {
                let g = route_arrow(from, to, bends, *curve, &self.controller.lookup)?;
                let pos = resolve_arrow_label_positions(&self.controller.doc, &self.controller.lookup)
                    .get(&el.id)
                    .copied()
                    .unwrap_or(g.label_pos);
                let center = cam.world_to_screen(pos);
                let w = 128.0;
                let h = 28.0;
                Some(InlineLayout {
                    x: center.x as f32 - w * 0.5,
                    y: center.y as f32 - h * 0.5,
                    w,
                    h,
                    font_size: (12.0 * zoom).clamp(11.0, 22.0),
                    centered: true,
                    pill_bg: true,
                    pad_x: 8.0,
                    pad_y: 3.0,
                })
            }
            ElementKind::Timeline { points, milestones, .. } => {
                let idx = milestone_index?;
                let m = milestones.get(idx)?;
                let pt = m.pos.unwrap_or_else(|| sample_polyline(points, m.t.unwrap_or(0.5)));
                let center = cam.world_to_screen(pt);
                let w = 148.0;
                let h = 32.0;
                Some(InlineLayout {
                    x: center.x as f32 - w * 0.5,
                    y: center.y as f32 - h * 0.5,
                    w,
                    h,
                    font_size: (12.5 * zoom).clamp(11.0, 24.0),
                    centered: true,
                    pill_bg: true,
                    pad_x: 8.0,
                    pad_y: 4.0,
                })
            }
            _ => None,
        }
    }
}

#[cfg(test)]
mod tests {
    use v_whiteboard::engine::{ElementId, InlineEditTarget, Rect2};

    use super::*;

    fn target(title: &str, body: &str) -> InlineEditTarget {
        InlineEditTarget {
            id: ElementId::new("n1"),
            screen_rect: Rect2::new(10.0, 10.0, 120.0, 60.0),
            title: title.to_owned(),
            body: body.to_owned(),
            milestone_index: None,
        }
    }

    #[test]
    fn inline_edit_state_supports_selection_ime_utf8_and_word_navigation() {
        let mut st = InlineEditState::from_target(target("Milestone", ""), true);
        // Opens with full title selected so first typed text replaces placeholder cleanly.
        assert_eq!(st.selected_text(), "Milestone");
        st.insert_text("需求评审");
        assert_eq!(st.title, "需求评审");
        assert!(st.selected_text().is_empty());

        // UTF-8 char-safe navigation and IME marked composition.
        st.move_left(false, false, false);
        st.set_marked(Some("zh".into()));
        assert_eq!(st.marked.as_deref(), Some("zh"));
        st.insert_text("终");
        assert_eq!(st.title, "需求评终审");
        assert!(st.marked.is_none());

        // Tab switches to body on two-field shapes; single-field elements ignore Tab switch.
        st.switch_field(true);
        assert!(st.editing_body);
        st.insert_text("alpha beta");
        st.backspace_word();
        assert_eq!(st.body, "alpha ");

        let mut single = InlineEditState::from_target(target("Label", ""), false);
        single.switch_field(true);
        assert!(!single.editing_body);

        // Per-edit undo/redo stack and multiline insertion.
        let mut undo_st = InlineEditState::from_target(target("Init", ""), true);
        undo_st.insert_text("Line 1");
        undo_st.insert_text("\nLine 2");
        assert_eq!(undo_st.title, "Line 1\nLine 2");
        assert!(undo_st.undo());
        assert_eq!(undo_st.title, "Line 1");
        assert!(undo_st.redo());
        assert_eq!(undo_st.title, "Line 1\nLine 2");
    }
}
