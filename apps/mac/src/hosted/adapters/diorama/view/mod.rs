//! GPUI pane hosting the live 2:1 isometric pixel-art [`DioramaScene`], fed by the
//! server's per-domain state slices and paired with hosted form/phone overlays.

mod bridge;
mod hud;
mod render;
mod surface;
#[cfg(test)]
mod tests;

use std::cell::Cell;
use std::rc::Rc;

use gpui::{App, Bounds, Context, Entity, EventEmitter, FocusHandle, Focusable, Pixels, Point, Subscription};
use serde_json::Value;

use super::scene::DioramaScene;
use crate::hosted::{BridgeHub, HostedView};

use bridge::pump_diorama_slices;
use surface::FrameSurface;

/// Events emitted by [`DioramaView`] to the enclosing [`crate::shell::Shell`].
#[derive(Debug, Clone)]
pub enum DioramaEvent {
    Sound(vibevalley_protocol::HostSoundName),
    HostCall {
        op: vibevalley_protocol::HostOp,
        reply: crate::hosted::Replier,
    },
    /// A VibeValley workbench route (`/issues/<id>`, `/agents`, `/repos`, …).
    Route(String),
    /// Open a native terminal in a session worktree or repository.
    Terminal {
        cwd: String,
        title: String,
    },
}

pub struct DioramaView {
    pub kind: String,
    scene: Box<DioramaScene>,
    focus: FocusHandle,
    surface: FrameSurface,
    bounds: Rc<Cell<Option<Bounds<Pixels>>>>,
    display_scale: f32,
    drag_start: Option<Point<Pixels>>,
    drag_last: Option<Point<Pixels>>,
    drag_moved: f32,
    pump_scheduled: bool,
    hibernate_scheduled: bool,
    pub frames_seen: u64,
    pub taps: Vec<String>,
    pub unpainted_draws: u64,
    phone: Option<(Entity<HostedView>, Subscription)>,
    last_calls: Option<vibevalley_protocol::HostFarmCalls>,
    sheet_request: Option<Value>,
    sheet: Option<(Entity<HostedView>, Subscription)>,
    last_dark: Option<bool>,
    _theme_sub: Subscription,
    _slice_task: gpui::Task<()>,
}

impl EventEmitter<DioramaEvent> for DioramaView {}

impl Focusable for DioramaView {
    fn focus_handle(&self, _: &App) -> FocusHandle {
        self.focus.clone()
    }
}

impl DioramaView {
    pub fn new(kind: &str, props: Value, cx: &mut Context<Self>) -> Self {
        let server = cx.global::<BridgeHub>().0.server().clone();
        let slice_task = cx.spawn(async move |this, cx| {
            pump_diorama_slices(server, |slice| this.update(cx, |v, cx| v.on_slice(slice, cx)).is_ok()).await;
        });
        let theme_sub = cx.observe_global::<crate::platform::theme::Ui>(|_, cx| cx.notify());
        let mut scene = DioramaScene::new();
        if let Some(repo) = props["repo"].as_str() {
            scene.repo = Some(repo.to_string());
            scene.sync_from_frame();
        }

        let mut view = Self {
            kind: kind.to_string(),
            scene: Box::new(scene),
            focus: cx.focus_handle(),
            surface: FrameSurface::default(),
            bounds: Rc::new(Cell::new(None)),
            display_scale: 1.0,
            drag_start: None,
            drag_last: None,
            drag_moved: 0.0,
            pump_scheduled: false,
            hibernate_scheduled: false,
            frames_seen: 0,
            taps: Vec::new(),
            unpainted_draws: 0,
            phone: None,
            last_calls: None,
            sheet_request: None,
            sheet: None,
            last_dark: None,
            _theme_sub: theme_sub,
            _slice_task: slice_task,
        };
        view.fetch_agents(cx);
        view
    }
}
