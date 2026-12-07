use gpui::{AppContext as _, Context, Entity, EntityId, Subscription, Window};

use crate::hosted::{HostedEvent, HostedView};
use crate::platform::theme::Ui;

use super::super::projects::{CHAT_PANE_VIEW, SidebarTopics};
use super::super::{InspectorSlot, Shell, should_mount_inspector, should_start_sidebar};
use crate::shell::overlays::inspector::{INSPECTOR_KEEP_ALIVE, INSPECTOR_REVEAL_TIMEOUT, SIDEBAR_KEEP_ALIVE, SurfaceSyncDecision, surface_sync_decision};

impl Shell {
    pub(in crate::shell) fn subscribe_hosted(&mut self, view: &Entity<HostedView>, window: &mut Window, cx: &mut Context<Self>) -> Subscription {
        cx.subscribe_in(view, window, move |this, view, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(a) => this.on_action(a.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => {
                view.read(cx).push_update_state(&crate::platform::update::state(), cx);
                if view.read(cx).view_name() == CHAT_PANE_VIEW {
                    this.push_git_to_chat_panes(cx);
                }
            }
            HostedEvent::ContentReady => {}
        })
    }

    /// Starts the sidebar's QuickJS engine lazily on the next frame after `/workspace` first shows it
    /// (never synchronously blocking `Shell::render`), and resets it back to deferred after staying hidden.
    pub(in crate::shell) fn sync_sidebar(&mut self, cx: &mut Context<Self>) {
        let should_mount = should_start_sidebar(self.chrome.is_workspace(), self.chrome.sidebar_visible);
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
                if !self.chrome.sidebar_start_scheduled {
                    self.chrome.sidebar_start_scheduled = true;
                    cx.spawn(async move |this, cx| {
                        cx.background_executor().timer(std::time::Duration::from_millis(1)).await;
                        let _ = this.update(cx, |s, cx| {
                            s.chrome.sidebar_start_scheduled = false;
                            if should_start_sidebar(s.chrome.is_workspace(), s.chrome.sidebar_visible) {
                                s.chrome.sidebar.update(cx, |view, cx| view.start(cx));
                            }
                        });
                    })
                    .detach();
                }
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
            cx.background_executor().timer(SIDEBAR_KEEP_ALIVE).await;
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

    fn subscribe_sidebar_view(&self, view: &Entity<HostedView>, window: &mut Window, cx: &mut Context<Self>) -> Subscription {
        cx.subscribe_in(view, window, |this, _, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(action) => this.on_action(action.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => this.push_sidebar(cx),
            HostedEvent::ContentReady => cx.notify(),
        })
    }

    fn reset_sidebar_deferred(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let dark = Ui::get(cx).colors.dark;
        let sidebar = cx.new(|cx| {
            HostedView::deferred(
                "sidebar",
                serde_json::Map::from_iter([("contextual".to_owned(), serde_json::Value::Bool(true))]),
                dark,
                window,
                cx,
            )
        });
        let sub = self.subscribe_sidebar_view(&sidebar, window, cx);
        self.chrome.sidebar = sidebar;
        self.chrome.sidebar_sub = Some(sub);
        self.chrome.sidebar_start_scheduled = false;
        cx.notify();
    }

    /// Makes the inspector QuickJS view lazily (deferred to `on_next_frame` so `Shell::render` stays non-blocking)
    /// the first time the workspace inspector is visible at a wide enough viewport.
    /// Any hidden inspector drops its VM after [`SURFACE_KEEP_ALIVE`].
    pub(in crate::shell) fn sync_inspector(&mut self, window: &mut Window, cx: &mut Context<Self>) {
        let should_mount = should_mount_inspector(self.chrome.is_workspace(), self.chrome.inspector_open, f32::from(window.viewport_size().width));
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
                let view = cx.new(|cx| {
                    HostedView::deferred(
                        "sidebar",
                        serde_json::Map::from_iter([("role".to_owned(), serde_json::Value::String("inspector".to_owned()))]),
                        dark,
                        window,
                        cx,
                    )
                });
                let sub = self.subscribe_sidebar_view(&view, window, cx);
                // `HostedEvent::ContentReady` already calls `cx.notify()`; avoid redundant double-observe notifications.
                let observe = cx.observe(&view, |_, _, _| {});
                self.schedule_inspector_reveal(view.entity_id(), cx);
                let view_id = view.entity_id();
                let view_weak = view.downgrade();
                cx.spawn(async move |this, cx| {
                    // Stagger inspector start behind sidebar (1ms) so both QuickJS engines do not
                    // simultaneously saturate `AppleTextSystem` on initial `/workspace` entry.
                    cx.background_executor().timer(std::time::Duration::from_millis(180)).await;
                    let still_mounted = this
                        .read_with(cx, |s, _| s.chrome.inspector.as_ref().is_some_and(|slot| slot.view.entity_id() == view_id))
                        .unwrap_or(false);
                    if still_mounted {
                        let _ = view_weak.update(cx, |v, cx| v.start(cx));
                    }
                })
                .detach();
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
            cx.background_executor().timer(INSPECTOR_KEEP_ALIVE).await;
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
