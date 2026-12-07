use gpui::{AppContext as _, Context, Entity, Subscription, Window};
use vibevalley_workspace::{ProjectId, TabId};

use crate::hosted::{Action, HostedEvent, HostedView};
use crate::platform::theme::Ui;

use super::super::projects::{CHAT_PANE_VIEW, FILES_PANE_VIEW, SidebarTopics};
use super::super::{Shell, should_start_sidebar};
use crate::shell::overlays::inspector::{SIDEBAR_KEEP_ALIVE, SurfaceSyncDecision, surface_sync_decision};

impl Shell {
    /// Subscribes a workspace pane's hosted view so pane-scoped actions (such as `BindChatSession`)
    /// always resolve against the owning `(pid, pane_tab_id)` instead of scanning across projects.
    pub(in crate::shell) fn subscribe_pane_hosted(
        &mut self,
        pid: ProjectId,
        pane_tab_id: TabId,
        view: &Entity<HostedView>,
        window: &mut Window,
        cx: &mut Context<Self>,
    ) -> Subscription {
        cx.subscribe_in(view, window, move |this, view, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(Action::BindChatSession { session_id, runtime, .. }) => {
                this.bind_chat_session_in(Some(pid), pane_tab_id, session_id.clone(), runtime.clone(), cx);
            }
            HostedEvent::Action(a) => this.on_action(a.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => {
                view.read(cx).push_update_state(&crate::platform::update::state(), cx);
                let name = view.read(cx).view_name();
                if name == CHAT_PANE_VIEW || name == FILES_PANE_VIEW {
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
}
