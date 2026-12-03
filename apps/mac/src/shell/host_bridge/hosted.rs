use gpui::{AppContext as _, Context, Entity, EntityId, Subscription, Window};
use serde_json::json;

use crate::hosted::{HostedEvent, HostedView};
use crate::theme::Ui;

use super::super::inspector::{INSPECTOR_REVEAL_TIMEOUT, SURFACE_KEEP_ALIVE, SurfaceSyncDecision, surface_sync_decision};
use super::super::projects::{CHAT_PANE_VIEW, SidebarTopics};
use super::super::{InspectorSlot, Shell, should_mount_inspector, should_start_sidebar};

impl Shell {
    pub(in crate::shell) fn subscribe_hosted(&mut self, view: &Entity<HostedView>, window: &mut Window, cx: &mut Context<Self>) -> Subscription {
        cx.subscribe_in(view, window, move |this, view, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(a) => this.on_action(a.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => {
                view.read(cx).push_update_state(&crate::update::state(), cx);
                if view.read(cx).view_name() == CHAT_PANE_VIEW {
                    this.push_git_to_chat_panes(cx);
                }
            }
        })
    }

    /// Starts the sidebar's QuickJS engine lazily the first time `/workspace` shows it, and resets it
    /// back to an unstarted deferred view after staying hidden or off-workspace for [`SURFACE_KEEP_ALIVE`].
    pub(in crate::shell) fn sync_sidebar(&mut self, cx: &mut Context<Self>) {
        let should_mount = should_start_sidebar(self.chrome.native_workspace, self.chrome.sidebar_visible);
        let is_started = self.chrome.sidebar.read(cx).is_started();
        match surface_sync_decision(should_mount, is_started) {
            SurfaceSyncDecision::Idle => {}
            SurfaceSyncDecision::ScheduleRelease => self.schedule_sidebar_close(cx),
            SurfaceSyncDecision::Keep => {
                if self.chrome.sidebar_retention.opened() {
                    self.push_sidebar_topics(SidebarTopics::RAIL, cx);
                }
            }
            SurfaceSyncDecision::Mount => {
                self.chrome.sidebar_retention.opened();
                self.chrome.sidebar.update(cx, |view, cx| view.start(cx));
            }
        }
    }

    fn schedule_sidebar_close(&mut self, cx: &mut Context<Self>) {
        if !self.chrome.sidebar.read(cx).is_started() {
            return;
        }
        let Some(ticket) = self.chrome.sidebar_retention.closed() else {
            return;
        };
        let window_handle = self.chrome.main_window;
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(SURFACE_KEEP_ALIVE).await;
            let _ = cx.update_window(window_handle, |_, window, cx| {
                let _ = this.update(cx, |s, cx| {
                    if s.chrome.sidebar_retention.expire(ticket) {
                        s.reset_sidebar_deferred(window, cx);
                    }
                });
            });
        })
        .detach();
    }

    fn reset_sidebar_deferred(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let dark = Ui::get(cx).colors.dark;
        let sidebar = cx.new(|cx| HostedView::deferred("sidebar", serde_json::from_value(json!({"contextual":true})).unwrap(), dark, window, cx));
        let sub = cx.subscribe_in(&sidebar, window, |this, _, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(action) => this.on_action(action.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => this.push_sidebar(cx),
        });
        self.chrome.sidebar = sidebar;
        self.chrome.sidebar_sub = Some(sub);
        cx.notify();
    }

    /// Makes the inspector QuickJS view the first time the workspace inspector is visible at a wide enough viewport.
    /// Any hidden inspector (toggled closed, off `/workspace`, or narrow viewport) drops its VM after [`SURFACE_KEEP_ALIVE`].
    pub(in crate::shell) fn sync_inspector(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let should_mount = should_mount_inspector(
            self.chrome.native_workspace,
            self.chrome.inspector_open,
            f32::from(window.viewport_size().width),
        );
        match surface_sync_decision(should_mount, self.chrome.inspector.is_some()) {
            SurfaceSyncDecision::Idle => {}
            SurfaceSyncDecision::ScheduleRelease => self.schedule_inspector_close(cx),
            SurfaceSyncDecision::Keep => {
                if self.chrome.inspector_retention.opened() {
                    self.push_sidebar(cx);
                }
            }
            SurfaceSyncDecision::Mount => {
                self.chrome.inspector_retention.opened();
                let dark = Ui::get(cx).colors.dark;
                let view = cx.new(|cx| HostedView::new("sidebar", serde_json::from_value(json!({"role":"inspector"})).unwrap(), dark, window, cx));
                let sub = cx.subscribe_in(&view, window, |this, _, event: &HostedEvent, window, cx| match event {
                    HostedEvent::Action(action) => this.on_action(action.clone(), window, cx),
                    HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
                    HostedEvent::Ready => this.push_sidebar(cx),
                });
                // The view notifies once it has drawn pushed content; the panel then swaps its placeholder for it.
                let observe = cx.observe(&view, |_, _, cx| cx.notify());
                self.schedule_inspector_reveal(view.entity_id(), cx);
                self.chrome.inspector = Some(InspectorSlot {
                    view,
                    reveal_anyway: false,
                    _sub: sub,
                    _observe: observe,
                });
            }
        }
    }

    fn schedule_inspector_close(&mut self, cx: &mut Context<Self>) {
        if self.chrome.inspector.is_none() {
            return;
        }
        let Some(ticket) = self.chrome.inspector_retention.closed() else {
            return;
        };
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(SURFACE_KEEP_ALIVE).await;
            let _ = this.update(cx, |s, _| {
                if s.chrome.inspector_retention.expire(ticket) {
                    s.chrome.inspector = None;
                }
            });
        })
        .detach();
    }

    fn schedule_inspector_reveal(&mut self, id: EntityId, cx: &mut Context<Self>) {
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(INSPECTOR_REVEAL_TIMEOUT).await;
            let _ = this.update(cx, |s, cx| {
                if let Some(slot) = s.chrome.inspector.as_mut().filter(|slot| slot.view.entity_id() == id && !slot.reveal_anyway) {
                    slot.reveal_anyway = true;
                    cx.notify();
                }
            });
        })
        .detach();
    }
}
