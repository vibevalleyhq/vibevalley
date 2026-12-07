//! Shared external-editor target types, toolbar state, and native GPUI editor picker popover.

use std::path::{Path, PathBuf};
use std::rc::Rc;
use std::sync::{Arc, OnceLock};
use std::time::Duration;

use gpui::{
    App, AppContext as _, ClipboardItem, Context, Div, FocusHandle, Hsla, InteractiveElement as _, MouseButton, ParentElement as _, Stateful,
    StatefulInteractiveElement as _, Styled as _, Window, div, px,
};

use crate::components::{ThemePalette, gpui_icon, menu_divider, menu_row, popover_surface};

/// Destination for opening a workspace file from native viewer / Markdown toolbars.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum EditorTarget {
    Cursor { app_path: PathBuf },
    VsCode { app_path: PathBuf },
    Zed { app_path: PathBuf },
    TerminalEditor,
    DefaultApp,
}

impl EditorTarget {
    pub fn is_gui(&self) -> bool {
        matches!(self, EditorTarget::Cursor { .. } | EditorTarget::VsCode { .. } | EditorTarget::Zed { .. })
    }
}

/// Menu row shown inside the native "Open in editor" popover.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct EditorOption {
    pub target: EditorTarget,
    pub label: String,
    pub subtitle: Option<String>,
}

/// Platform host hook supplying installed external editors.
pub trait EditorProvider: Send + Sync + 'static {
    fn cached_options(&self) -> Vec<EditorOption>;
    fn detect_options_blocking(&self) -> Vec<EditorOption>;
}

static EDITOR_PROVIDER: OnceLock<Arc<dyn EditorProvider>> = OnceLock::new();

pub fn install_editor_provider(provider: Arc<dyn EditorProvider>) {
    let _ = EDITOR_PROVIDER.set(provider);
}

fn cached_editor_options() -> Vec<EditorOption> {
    EDITOR_PROVIDER.get().map_or_else(Vec::new, |p| p.cached_options())
}

fn detect_editor_options_blocking() -> Vec<EditorOption> {
    EDITOR_PROVIDER.get().map_or_else(Vec::new, |p| p.detect_options_blocking())
}

/// Shared toolbar state for copy-path feedback and the "Open in editor" popover.
pub struct EditorToolbarState {
    pub copied: bool,
    copy_gen: u64,
    pub editor_menu_open: bool,
    pub editor_options: Vec<EditorOption>,
}

impl Default for EditorToolbarState {
    fn default() -> Self {
        Self::new()
    }
}

impl EditorToolbarState {
    pub fn new() -> Self {
        Self {
            copied: false,
            copy_gen: 0,
            editor_menu_open: false,
            editor_options: cached_editor_options(),
        }
    }

    pub fn refresh_editors<V: 'static>(cx: &mut Context<V>, field: fn(&mut V) -> &mut Self) {
        let task = cx.background_spawn(async { detect_editor_options_blocking() });
        cx.spawn(async move |this, cx| {
            let options = task.await;
            let _ = this.update(cx, |v, cx| {
                let state = field(v);
                if state.editor_options != options {
                    state.editor_options = options;
                    cx.notify();
                }
            });
        })
        .detach();
    }

    pub fn copy_path<V: 'static>(&mut self, path: &Path, cx: &mut Context<V>, field: fn(&mut V) -> &mut Self) {
        cx.write_to_clipboard(ClipboardItem::new_string(path.to_string_lossy().into_owned()));
        self.copied = true;
        self.copy_gen = self.copy_gen.wrapping_add(1);
        let generation = self.copy_gen;
        cx.notify();
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(Duration::from_millis(1500)).await;
            let _ = this.update(cx, |v, cx| {
                let state = field(v);
                if state.copy_gen == generation && state.copied {
                    state.copied = false;
                    cx.notify();
                }
            });
        })
        .detach();
    }

    pub fn toggle_editor_menu<V: 'static>(
        &mut self,
        was_open: bool,
        focus: &FocusHandle,
        window: &mut Window,
        cx: &mut Context<V>,
        field: fn(&mut V) -> &mut Self,
    ) {
        self.editor_menu_open = !was_open;
        if self.editor_menu_open {
            window.focus(focus, cx);
            Self::refresh_editors(cx, field);
        }
        cx.notify();
    }
}

type EditorSelectCallback = Rc<dyn Fn(EditorTarget, &mut Window, &mut App)>;

/// Shared native GPUI popover listing detected GUI editors, divider, Terminal (`$EDITOR`), and Default App.
pub fn editor_popover(
    id: &'static str,
    options: &[EditorOption],
    colors: &ThemePalette,
    on_select: impl Fn(EditorTarget, &mut Window, &mut App) + 'static,
    on_dismiss: impl Fn(&mut Window, &mut App) + 'static,
) -> Stateful<Div> {
    let on_select: EditorSelectCallback = Rc::new(on_select);
    let gui_options: Vec<(usize, &EditorOption)> = options.iter().enumerate().filter(|(_, opt)| opt.target.is_gui()).collect();
    let fallback_options: Vec<(usize, &EditorOption)> = options.iter().enumerate().filter(|(_, opt)| !opt.target.is_gui()).collect();

    let build_row = |idx: usize, opt: &EditorOption, icon_name: &'static str, icon_color: Hsla| {
        let on_select = on_select.clone();
        let target = opt.target.clone();
        let label = opt.label.clone();
        let subtitle = opt.subtitle.clone();
        menu_row((id, idx), colors)
            .justify_between()
            .gap(px(8.0))
            .child(
                div()
                    .flex()
                    .flex_row()
                    .items_center()
                    .gap(px(8.0))
                    .child(gpui_icon(icon_name, 13.0, icon_color))
                    .child(label),
            )
            .children(subtitle.map(|sub| div().text_size(px(11.0)).text_color(colors.faint).child(sub)))
            .on_click(move |_, window, cx| on_select(target.clone(), window, cx))
    };

    let mut panel = popover_surface(id, 224.0, colors)
        .absolute()
        .top(px(36.0))
        .right(px(10.0))
        .gap(px(2.0))
        .occlude()
        .on_mouse_down_out(move |_, window, cx| on_dismiss(window, cx))
        .on_mouse_down(MouseButton::Right, |_, _, cx| cx.stop_propagation());

    if !gui_options.is_empty() {
        for (idx, opt) in gui_options {
            panel = panel.child(build_row(idx, opt, "open", colors.accent));
        }
        panel = panel.child(menu_divider(colors));
    }

    for (idx, opt) in fallback_options {
        let icon_name = match opt.target {
            EditorTarget::TerminalEditor => "terminal",
            EditorTarget::DefaultApp | EditorTarget::Cursor { .. } | EditorTarget::VsCode { .. } | EditorTarget::Zed { .. } => "open",
        };
        panel = panel.child(build_row(idx, opt, icon_name, colors.muted));
    }

    panel
}
