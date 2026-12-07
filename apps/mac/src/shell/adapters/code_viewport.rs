//! Embedded native GPUI `DiffView` / `FileViewer` adapter inside `/code` (`vv.code-viewport`).

use std::path::PathBuf;

use gpui::{
    AnyElement, App, AppContext as _, Entity, FocusHandle, Focusable as _, IntoElement as _, ParentElement as _, Styled as _, Subscription, WeakEntity, Window,
    div,
};
use nsh_platform_gpui::{ComponentContext, NativeComponent};
use serde_json::Value;
use v_gpui::diff::{DiffChanged, DiffSpec, DiffView, DiffViewOptions, Mode as DiffMode};
use v_gpui::viewer::FileViewer;

use super::ViewportRegistry;
use crate::shell::Shell;

pub const CODE_VIEWPORT_COMPONENT: &str = "vv.code-viewport";

v_core::mirror_enum!(
    pub fn to_gpui_diff_spec(vibevalley_workspace::DiffSpec) -> DiffSpec {
        Unstaged, Staged, Uncommitted
    } extra {
        vibevalley_workspace::DiffSpec::Commit { id } => DiffSpec::Commit { id },
        vibevalley_workspace::DiffSpec::Range { from, to } => DiffSpec::Range { from, to },
    }
);

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
enum CodeViewportKind {
    #[default]
    Empty,
    Diff,
    File,
}

impl CodeViewportKind {
    fn from_prop(raw: Option<&str>) -> Self {
        match raw {
            Some("diff") => Self::Diff,
            Some("file") => Self::File,
            _ => Self::Empty,
        }
    }
}

/// Embedded native GPUI `DiffView` / `FileViewer` inside `/code` (`vv.code-viewport`).
pub(super) struct CodeViewportComponent {
    cx: ComponentContext,
    shell: WeakEntity<Shell>,
    registry: ViewportRegistry,
    active: bool,
    kind: CodeViewportKind,
    repo_path: String,
    path: String,
    staged: bool,
    commit_id: String,
    mode: Option<DiffMode>,
    ignore_whitespace: bool,
    hunk_nav_seq: String,
    dirty: bool,
    diff: Option<Entity<DiffView>>,
    _diff_sub: Option<Subscription>,
    file: Option<(PathBuf, Entity<FileViewer>)>,
    focus: Option<FocusHandle>,
}

impl CodeViewportComponent {
    pub(super) fn new(cx: ComponentContext, shell: WeakEntity<Shell>, registry: ViewportRegistry) -> Self {
        Self {
            cx,
            shell,
            registry,
            active: false,
            kind: CodeViewportKind::Empty,
            repo_path: String::new(),
            path: String::new(),
            staged: false,
            commit_id: String::new(),
            mode: None,
            ignore_whitespace: false,
            hunk_nav_seq: String::new(),
            dirty: true,
            diff: None,
            _diff_sub: None,
            file: None,
            focus: None,
        }
    }

    fn resolve_root(&self, cx: &App) -> Option<PathBuf> {
        self.shell
            .read_with(cx, |s, _| s.workspace.ws.active().map(|p| p.root().to_path_buf()))
            .ok()
            .flatten()
            .or_else(|| (!self.repo_path.is_empty()).then(|| PathBuf::from(&self.repo_path)))
    }

    fn hide_file(&self, cx: &mut App) {
        if let Some((_, viewer)) = &self.file {
            viewer.update(cx, |v, cx| v.set_occluded(true, cx));
        }
        self.registry.inner.borrow_mut().file_active = false;
    }

    fn sync(&mut self, cx: &mut App) {
        self.dirty = false;
        if !self.active || self.kind == CodeViewportKind::Empty {
            self.hide_file(cx);
            self.focus = None;
            return;
        }
        let Some(root) = self.resolve_root(cx) else {
            self.hide_file(cx);
            self.focus = None;
            return;
        };
        match self.kind {
            CodeViewportKind::Empty => {
                self.hide_file(cx);
                self.focus = None;
            }
            CodeViewportKind::Diff => {
                self.hide_file(cx);
                let spec = if !self.commit_id.is_empty() {
                    DiffSpec::Commit { id: self.commit_id.clone() }
                } else if self.staged {
                    DiffSpec::Staged
                } else {
                    DiffSpec::Unstaged
                };
                let rel_path = (!self.path.is_empty()).then(|| PathBuf::from(&self.path));
                let options = DiffViewOptions {
                    mode: self.mode,
                    ignore_whitespace: self.ignore_whitespace,
                    embedded: true,
                };
                if let Some(existing) = self.diff.clone() {
                    existing.update(cx, |v, cx| {
                        v.set_target(root, spec, rel_path, options, cx);
                    });
                    self.focus = Some(existing.read(cx).focus_handle(cx));
                    self.registry.inner.borrow_mut().active_diff = Some(existing.downgrade());
                } else {
                    let view = cx.new(|cx| DiffView::new(root.clone(), spec.clone(), rel_path.clone(), cx));
                    view.update(cx, |v, cx| {
                        v.set_target(root, spec, rel_path, options, cx);
                    });
                    let shell_weak = self.shell.clone();
                    let sub = cx.subscribe(&view, move |_, _: &DiffChanged, cx| {
                        let _ = shell_weak.update(cx, |this, cx| {
                            if let Some(id) = this.workspace.ws.active_id() {
                                this.refresh_git(id, cx);
                            }
                        });
                    });
                    self.focus = Some(view.read(cx).focus_handle(cx));
                    self.registry.inner.borrow_mut().active_diff = Some(view.downgrade());
                    self.diff = Some(view);
                    self._diff_sub = Some(sub);
                }
            }
            CodeViewportKind::File => {
                if self.path.is_empty() {
                    self.hide_file(cx);
                    self.focus = None;
                    return;
                }
                let full_path = {
                    let p = PathBuf::from(&self.path);
                    if p.is_absolute() { p } else { root.join(p) }
                };
                let already_same = self.file.as_ref().is_some_and(|(p, _)| *p == full_path);
                if !already_same {
                    self.hide_file(cx);
                    let view = cx.new(|cx| FileViewer::new(full_path.clone(), cx));
                    self.file = Some((full_path, view));
                }
                if let Some((_, viewer)) = &self.file {
                    viewer.update(cx, |v, cx| v.set_occluded(false, cx));
                    self.focus = Some(viewer.read(cx).focus_handle(cx));
                    let mut reg = self.registry.inner.borrow_mut();
                    reg.active_file = Some(viewer.downgrade());
                    reg.file_active = true;
                }
            }
        }
    }
}

impl Drop for CodeViewportComponent {
    fn drop(&mut self) {
        let mut reg = self.registry.inner.borrow_mut();
        reg.active_diff = None;
        reg.active_file = None;
        reg.file_active = false;
    }
}

impl NativeComponent for CodeViewportComponent {
    fn render(&mut self, _window: &mut Window, cx: &mut App) -> Option<AnyElement> {
        if self.dirty {
            self.sync(cx);
        }
        if !self.active {
            return None;
        }
        match self.kind {
            CodeViewportKind::Empty => None,
            CodeViewportKind::Diff => self.diff.as_ref().map(|v| div().size_full().child(v.clone()).into_any_element()),
            CodeViewportKind::File => self.file.as_ref().map(|(_, v)| div().size_full().child(v.clone()).into_any_element()),
        }
    }

    fn focus_handle(&self) -> Option<FocusHandle> {
        self.focus.clone()
    }

    fn set_prop(&mut self, name: &str, value: Option<&Value>, _window: &mut Window, cx: &mut App) {
        match name {
            "active" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.active != next {
                    self.active = next;
                    self.dirty = true;
                    if !next {
                        self.hide_file(cx);
                    }
                    self.cx.redraw();
                }
            }
            "kind" => {
                let next = CodeViewportKind::from_prop(value.and_then(Value::as_str));
                if self.kind != next {
                    self.kind = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "repoPath" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.repo_path != next {
                    self.repo_path.clear();
                    self.repo_path.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "path" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.path != next {
                    self.path.clear();
                    self.path.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "staged" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.staged != next {
                    self.staged = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "commitId" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if self.commit_id != next {
                    self.commit_id.clear();
                    self.commit_id.push_str(next);
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "mode" => {
                let next = match value.and_then(Value::as_str) {
                    Some("split") => Some(DiffMode::Split),
                    Some("unified") => Some(DiffMode::Unified),
                    _ => None,
                };
                if self.mode != next {
                    self.mode = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "ignoreWhitespace" => {
                let next = value.and_then(Value::as_bool).unwrap_or(false);
                if self.ignore_whitespace != next {
                    self.ignore_whitespace = next;
                    self.dirty = true;
                    self.cx.redraw();
                }
            }
            "hunkNavSeq" => {
                let next = value.and_then(Value::as_str).unwrap_or_default();
                if !next.is_empty() && self.hunk_nav_seq != next {
                    self.hunk_nav_seq.clear();
                    self.hunk_nav_seq.push_str(next);
                    if let Some(diff) = self.diff.clone() {
                        let delta = if next.starts_with("prev:") { -1 } else { 1 };
                        diff.update(cx, |v, cx| v.step_hunk(delta, cx));
                    }
                }
            }
            _ => {}
        }
    }
}
