//! First-class `nsh` `NativeComponent` adapters for GPUI surfaces embedded inside TSX pages.
//!
//! Each surface adapter lives in its own focused file:
//! - [`code_viewport`] — `/code` `DiffView` + `FileViewer` (`vv.code-viewport`)
//! - [`whiteboard`] — `/notes` Metal `WhiteboardView` (`vv.whiteboard-viewport`)
//! - [`dolly`] — `/video` Dolly Studio `DollyHost` integration

pub mod code_viewport;
pub mod dolly;
pub mod whiteboard;

use std::cell::RefCell;
use std::rc::Rc;
use std::sync::Arc;

use gpui::{App, Entity, WeakEntity};
use serde_json::Value;
use v_gpui::diff::DiffView;
use v_gpui::viewer::FileViewer;
use v_gpui::whiteboard::WhiteboardView;

use super::Shell;

pub use code_viewport::{CODE_VIEWPORT_COMPONENT, to_gpui_diff_spec};
pub use whiteboard::WHITEBOARD_VIEWPORT_COMPONENT;

#[derive(Default)]
pub(super) struct ViewportRegistryInner {
    pub(super) active_diff: Option<WeakEntity<DiffView>>,
    pub(super) active_file: Option<WeakEntity<FileViewer>>,
    pub(super) active_whiteboard: Option<WeakEntity<WhiteboardView>>,
    pub(super) file_active: bool,
}

/// Handle kept by `Shell` so git refreshes can reload the embedded `/code` `DiffView`,
/// modal/palette overlays can occlude an embedded HTML-preview `FileViewer` `WKWebView`,
/// and VDP can inspect or type into the active embedded `/notes` `WhiteboardView`.
#[derive(Clone, Default)]
pub struct ViewportRegistry {
    pub(super) inner: Rc<RefCell<ViewportRegistryInner>>,
}

impl ViewportRegistry {
    pub fn reload_active_diff(&self, cx: &mut App) {
        let diff = self.inner.borrow().active_diff.as_ref().and_then(WeakEntity::upgrade);
        if let Some(diff) = diff {
            diff.update(cx, |v, cx| v.reload(cx));
        }
    }

    pub fn sync_file_occlusion(&self, unoccluded: bool, cx: &mut App) {
        let (file, file_active) = {
            let guard = self.inner.borrow();
            (guard.active_file.as_ref().and_then(WeakEntity::upgrade), guard.file_active)
        };
        if let Some(file) = file {
            let shown = unoccluded && file_active;
            file.update(cx, |v, cx| v.set_occluded(!shown, cx));
        }
    }

    pub fn set_active_whiteboard(&self, view: Option<WeakEntity<WhiteboardView>>) {
        self.inner.borrow_mut().active_whiteboard = view;
    }

    pub fn whiteboard_debug_state(&self, cx: &App) -> Option<Value> {
        let wb = self.inner.borrow().active_whiteboard.as_ref().and_then(WeakEntity::upgrade)?;
        Some(wb.read(cx).debug_state())
    }

    pub fn type_into_whiteboard(&self, text: &str, cx: &mut App) -> bool {
        let Some(wb) = self.inner.borrow().active_whiteboard.as_ref().and_then(WeakEntity::upgrade) else {
            return false;
        };
        wb.update(cx, |v, cx| v.insert_ime_text(text, cx))
    }
}

/// Registers all embedded GPUI native components on the workbench `HostedView`.
pub fn register_workbench_components(workbench: &Entity<crate::hosted::HostedView>, shell: WeakEntity<Shell>, registry: ViewportRegistry, cx: &App) {
    let wb_registry = registry.clone();
    workbench.read(cx).register_component(
        CODE_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(code_viewport::CodeViewportComponent::new(ctx, shell.clone(), registry.clone()))),
        cx,
    );
    workbench.read(cx).register_component(
        WHITEBOARD_VIEWPORT_COMPONENT,
        Rc::new(move |ctx| Box::new(whiteboard::WhiteboardViewportComponent::new(ctx, wb_registry.clone()))),
        cx,
    );
    let app_view = workbench.read(cx).app_view().read(cx);
    v_gpui::dolly::register_dolly_studio(app_view, Arc::new(dolly::MacDollyHost));
}
