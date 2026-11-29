use std::time::Duration;

use gpui::{Context, MouseButton, MouseMoveEvent, Window};

use crate::hosted::HostedView;
use crate::panes::PaneEntity;
use crate::theme::{MotionChoice, ThemeChoice, Ui};

use super::{SETTINGS_KEY, SIDEBAR_MAX, SIDEBAR_MIN, Shell};

impl Shell {
    pub(super) fn schedule_save(&mut self, cx: &mut Context<Self>) {
        if self.workspace.save_pending || self.workspace.store.is_none() {
            return;
        }
        self.workspace.save_pending = true;
        cx.spawn(async move |this, cx| {
            cx.background_executor().timer(Duration::from_millis(800)).await;
            let _ = this.update(cx, |s, cx| {
                s.workspace.save_pending = false;
                s.save_now(cx);
            });
        })
        .detach();
    }

    pub fn save_now(&mut self, cx: &mut Context<Self>) {
        let Some(store) = self.workspace.store.clone() else { return };
        let jobs = self.workspace.ws.save_jobs();
        Self::bg_tokio(
            cx,
            async move {
                for job in jobs {
                    if let Err(e) = job.run(&*store).await {
                        eprintln!("save: {e}");
                    }
                }
            },
            |_, _, _| {},
        );
    }

    pub(super) fn save_settings(&mut self, cx: &mut Context<Self>) {
        let Some(store) = self.workspace.store.clone() else { return };
        let mut settings = Ui::get(cx).settings.clone();
        settings.sidebar_width = self.chrome.sidebar_width;
        settings.sidebar_visible = self.chrome.sidebar_visible;
        settings.inspector_open = self.chrome.inspector_open;
        settings.inspector_width = self.chrome.inspector_width;
        settings.last_route = self.chrome.last_route.clone();
        Self::bg_tokio(
            cx,
            async move { vibevalley_workspace::persist::save_setting(&*store, SETTINGS_KEY, &settings).await },
            |_, r, _| {
                if let Err(e) = r {
                    eprintln!("save settings: {e}");
                }
            },
        );
    }

    pub fn toggle_sidebar(&mut self, cx: &mut Context<Self>) {
        self.chrome.sidebar_visible = !self.chrome.sidebar_visible;
        self.save_settings(cx);
        self.publish_host_debug(cx);
        cx.notify();
    }

    pub fn toggle_inspector(&mut self, cx: &mut Context<Self>) {
        self.chrome.inspector_open = !self.chrome.inspector_open;
        if !self.chrome.inspector_open {
            self.chrome.inspector = None;
        }
        self.save_settings(cx);
        self.push_sidebar(cx);
        cx.notify();
    }

    pub fn adjust_font_size(&mut self, delta: f32, cx: &mut Context<Self>) {
        let mut settings = Ui::get(cx).settings.clone();
        if self.chrome.native_workspace {
            settings.terminal_font_size = (settings.terminal_font_size + delta).clamp(9.0, 32.0);
            Ui::apply(settings, cx);
        } else {
            settings.ui_font_size = (settings.ui_font_size + delta).clamp(10.0, 24.0);
            Ui::apply(settings, cx);
            self.apply_ui_font_size(cx);
        }
        self.save_settings(cx);
        cx.notify();
    }

    pub fn reset_font_size(&mut self, cx: &mut Context<Self>) {
        let mut settings = Ui::get(cx).settings.clone();
        if self.chrome.native_workspace {
            settings.terminal_font_size = 13.0;
            Ui::apply(settings, cx);
        } else {
            settings.ui_font_size = 13.0;
            Ui::apply(settings, cx);
            self.apply_ui_font_size(cx);
        }
        self.save_settings(cx);
        cx.notify();
    }

    pub fn set_theme(&mut self, choice: ThemeChoice, cx: &mut Context<Self>) {
        let was_dark = Ui::get(cx).colors.dark;
        let mut settings = Ui::get(cx).settings.clone();
        settings.theme = choice;
        Ui::apply(settings, cx);
        if Ui::get(cx).colors.dark != was_dark {
            self.theme_changed(cx);
        }
        self.save_settings(cx);
    }

    pub fn toggle_theme(&mut self, cx: &mut Context<Self>) {
        let choice = if Ui::get(cx).colors.dark { ThemeChoice::Light } else { ThemeChoice::Dark };
        self.set_theme(choice, cx);
    }

    pub fn set_motion(&mut self, choice: MotionChoice, cx: &mut Context<Self>) {
        let mut settings = Ui::get(cx).settings.clone();
        settings.motion = choice;
        let effective = settings.effective_motion();
        Ui::apply(settings, cx);
        if effective == MotionChoice::Off {
            self.overlays.launch = None;
            for t in self.workspace.terminals.values() {
                t.view.update(cx, |t, cx| {
                    if !t.blink_on {
                        t.blink_on = true;
                        cx.notify();
                    }
                });
            }
        }
        self.notify_motion(effective, cx);
        self.save_settings(cx);
        cx.notify();
    }

    pub(super) fn start_island(&mut self, cx: &mut Context<Self>) {
        if self.overlays.island.is_some() {
            return;
        }
        let initial_settings = crate::island::IslandSettings::from_ui(&Ui::get(cx).settings);
        match crate::island::Island::start(initial_settings.clone()) {
            Ok(Some((island, mut opened))) => {
                let mut settings_rx = island.subscribe_settings();
                self.overlays.island = Some(island);
                struct IslandOutlet(tokio::sync::mpsc::UnboundedSender<(String, serde_json::Value)>);
                impl vibevalley_server::gateway::bridge::Outlet for IslandOutlet {
                    fn send(&self, event: &str, data: serde_json::Value) {
                        let _ = self.0.send((event.to_string(), data));
                    }
                }
                let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<(String, serde_json::Value)>();
                let identity = crate::hosted::next_client_identity(vibevalley_server::ClientKind::GpuiShell, "island");
                let bridge = cx.global::<crate::hosted::BridgeHub>().0.clone();
                let server = bridge.server().clone();
                let client = std::sync::Arc::new(bridge.attach(identity, std::sync::Arc::new(IslandOutlet(tx))));
                for topic in ["slice:board", "slice:sessions", "slice:ops", "live"] {
                    if let Err(error) = client.watch(topic) {
                        eprintln!("island watch {topic}: {error}");
                    }
                }
                self.overlays.island_client = Some(client.clone());

                let routes = std::sync::Arc::new(parking_lot::RwLock::new(std::collections::HashMap::<String, String>::new()));
                let routes_for_click = routes.clone();
                let (glance_tx, mut glance_rx) = tokio::sync::mpsc::unbounded_channel::<crate::island::Glance>();

                vibevalley_kit::rt::current_or_global_handle().spawn(async move {
                    let (agents_tx, mut agents_rx) = tokio::sync::mpsc::unbounded_channel::<Vec<vibevalley_protocol::Agent>>();
                    let spawn_agent_fetch =
                        |srv: std::sync::Arc<dyn vibevalley_server::gateway::bridge::Server>,
                         tx: tokio::sync::mpsc::UnboundedSender<Vec<vibevalley_protocol::Agent>>| {
                            vibevalley_kit::rt::current_or_global_handle().spawn(async move {
                                let env = srv
                                    .call_with_async(
                                        vibevalley_server::gateway::bridge::CallerContext::local(),
                                        "agent.list".into(),
                                        serde_json::json!({}),
                                    )
                                    .await;
                                if env.error().is_none()
                                    && let Some(data) = env.data
                                    && let Ok(agents) = serde_json::from_value::<Vec<vibevalley_protocol::Agent>>(data)
                                {
                                    let _ = tx.send(agents);
                                }
                            });
                        };
                    spawn_agent_fetch(server.clone(), agents_tx.clone());

                    let mut state = crate::island::IslandState::default();
                    let mut current_settings = initial_settings;
                    let mut last_agent_fetch = std::time::Instant::now();
                    let mut tick = tokio::time::interval(Duration::from_secs(5));
                    tick.set_missed_tick_behavior(tokio::time::MissedTickBehavior::Skip);

                    let emit = |state: &mut crate::island::IslandState,
                                settings: &crate::island::IslandSettings,
                                routes: &parking_lot::RwLock<std::collections::HashMap<String, String>>,
                                tx: &tokio::sync::mpsc::UnboundedSender<crate::island::Glance>| {
                        let glance = state.build_glance(settings, crate::island::now_millis());
                        *routes.write() = state.routes.clone();
                        let _ = tx.send(glance);
                    };

                    // Emit initial frame immediately if triggerMode is `always`.
                    if current_settings.trigger_mode == vibevalley_protocol::HostIslandTriggerMode::Always {
                        emit(&mut state, &current_settings, &routes, &glance_tx);
                    }

                    loop {
                        let dirty = tokio::select! {
                            biased;
                            changed = settings_rx.changed() => {
                                if changed.is_err() {
                                    break;
                                }
                                current_settings = settings_rx.borrow_and_update().clone();
                                true
                            }
                            maybe_agents = agents_rx.recv() => {
                                let Some(agents) = maybe_agents else {
                                    break;
                                };
                                state.set_agents(agents);
                                true
                            }
                            maybe_msg = rx.recv() => {
                                let Some((event, envelope)) = maybe_msg else {
                                    break;
                                };
                                let mut updated = false;
                                if let Some(topic) = event.strip_prefix("frame:") {
                                    let rev = envelope["rev"].as_u64().unwrap_or(0);
                                    let data = envelope["data"].clone();
                                    match topic {
                                        "slice:board" => {
                                            if let Ok(board) = serde_json::from_value::<vibevalley_protocol::BoardSlice>(data) {
                                                state.apply_board(board);
                                                updated = true;
                                            }
                                            client.applied_slice("slice:board", rev);
                                        }
                                        "slice:sessions" => {
                                            if let Ok(sessions) = serde_json::from_value::<vibevalley_protocol::SessionsSlice>(data) {
                                                state.apply_sessions(sessions);
                                                updated = true;
                                            }
                                            client.applied_slice("slice:sessions", rev);
                                        }
                                        "slice:ops" => {
                                            if let Ok(ops) = serde_json::from_value::<vibevalley_protocol::OpsSlice>(data) {
                                                state.apply_ops(ops);
                                                updated = true;
                                            }
                                            client.applied_slice("slice:ops", rev);
                                        }
                                        "live" => {
                                            if let Ok(live) = serde_json::from_value::<vibevalley_protocol::LiveEvent>(data) {
                                                state.apply_live(&live);
                                                updated = true;
                                            }
                                        }
                                        _ => {}
                                    }
                                    if updated && state.has_unknown_profiles() && last_agent_fetch.elapsed() >= Duration::from_secs(3) {
                                        last_agent_fetch = std::time::Instant::now();
                                        spawn_agent_fetch(server.clone(), agents_tx.clone());
                                    }
                                }
                                updated
                            }
                            _ = tick.tick() => {
                                !state.routes.is_empty()
                            }
                        };
                        if dirty {
                            emit(&mut state, &current_settings, &routes, &glance_tx);
                        }
                    }
                });

                cx.spawn(async move |this, cx| {
                    while let Some(glance) = glance_rx.recv().await {
                        let alive = this.update(cx, |shell, _| {
                            if let Some(island) = &shell.overlays.island {
                                island.show(&glance);
                            }
                        });
                        if alive.is_err() {
                            break;
                        }
                    }
                })
                .detach();

                cx.spawn(async move |this, cx| {
                    while let Some(id) = opened.recv().await {
                        let route = routes_for_click.read().get(&id).cloned().unwrap_or_else(|| format!("/issues/{id}"));
                        if this
                            .update(cx, |shell, cx| {
                                shell.navigate_workbench(&route, cx);
                                cx.activate(true);
                            })
                            .is_err()
                        {
                            break;
                        }
                    }
                })
                .detach();
            }
            Ok(None) => {}
            Err(error) => eprintln!("island: {error}"),
        }
    }

    pub(super) fn stop_island(&mut self) {
        if let Some(client) = self.overlays.island_client.take() {
            for topic in ["slice:board", "slice:sessions", "slice:ops", "live"] {
                client.unwatch(topic);
            }
        }
        self.overlays.island = None;
    }

    pub(super) fn refresh_island(&self, cx: &Context<Self>) {
        if let Some(island) = &self.overlays.island {
            island.set_settings(crate::island::IslandSettings::from_ui(&Ui::get(cx).settings));
        }
    }

    pub fn update_island_settings(&mut self, req: vibevalley_protocol::HostIslandPayload, cx: &mut Context<Self>) -> crate::theme::Settings {
        let mut settings = Ui::get(cx).settings.clone();
        if let Some(enabled) = req.enabled {
            settings.island_enabled = enabled;
        }
        if let Some(trigger_mode) = req.trigger_mode {
            settings.island_trigger_mode = trigger_mode;
        }
        if let Some(compact_style) = req.compact_style {
            settings.island_compact_style = compact_style;
        }
        if let Some(redact_details) = req.redact_details {
            settings.island_redact_details = redact_details;
        }
        if let Some(policies) = req.agent_policies {
            settings.island_agent_policies = policies;
        }
        let enabled = settings.island_enabled;
        Ui::apply(settings.clone(), cx);
        if enabled {
            self.start_island(cx);
            self.refresh_island(cx);
        } else {
            self.stop_island();
        }
        self.save_settings(cx);
        cx.notify();
        settings
    }

    pub(crate) fn for_each_hosted_view(&self, cx: &mut Context<Self>, mut f: impl FnMut(&mut HostedView, &mut Context<HostedView>)) {
        self.chrome.sidebar.update(cx, &mut f);
        if let Some(slot) = &self.chrome.inspector {
            slot.view.update(cx, &mut f);
        }
        self.chrome.workbench.update(cx, &mut f);
        if let Some(p) = &self.overlays.palette {
            p.view.update(cx, &mut f);
        }
        self.devtools_for_each_view(cx, &mut f);
        for pane in self.workspace.panes.values() {
            if let PaneEntity::Hosted(view) = &pane.entity {
                view.update(cx, &mut f);
            }
        }
    }

    pub(super) fn notify_motion(&mut self, motion: MotionChoice, cx: &mut Context<Self>) {
        self.for_each_hosted_view(cx, |v, cx| v.set_motion(motion, cx));
    }

    pub(super) fn apply_ui_font_size(&mut self, cx: &mut Context<Self>) {
        let size = Ui::get(cx).settings.ui_font_size;
        self.for_each_hosted_view(cx, |v, cx| v.set_ui_font_size(size, cx));
        for pane in self.workspace.panes.values() {
            if let PaneEntity::Markdown(view) = &pane.entity {
                view.update(cx, |v, cx| v.set_ui_font_size(size, cx));
            }
        }
    }

    pub(super) fn notify_locale(&mut self, locale: &str, cx: &mut Context<Self>) {
        self.for_each_hosted_view(cx, |v, cx| v.set_locale(locale, cx));
    }

    pub(super) fn notify_update_state(&mut self, state: serde_json::Value, cx: &mut Context<Self>) {
        self.for_each_hosted_view(cx, |v, cx| v.push_update_state(state.clone(), cx));
    }

    /// Tells every open terminal, native markdown pane, and hosted view about the new theme.
    pub(super) fn theme_changed(&mut self, cx: &mut Context<Self>) {
        let dark = Ui::get(cx).colors.dark;
        for t in self.workspace.terminals.values() {
            t.view.update(cx, |t, cx| t.apply_theme(cx));
        }
        self.for_each_hosted_view(cx, |v, cx| v.set_dark(dark, cx));
        for pane in self.workspace.panes.values() {
            if let PaneEntity::Markdown(view) = &pane.entity {
                view.update(cx, |v, cx| v.set_dark(dark, cx));
            }
        }
        cx.notify();
    }

    pub(super) fn on_mouse_move(&mut self, e: &MouseMoveEvent, window: &mut Window, cx: &mut Context<Self>) {
        if self.chrome.resizing_sidebar {
            let next = (f32::from(e.position.x) - self.chrome.global_rail_width).clamp(SIDEBAR_MIN, SIDEBAR_MAX);
            if (self.chrome.sidebar_width - next).abs() > 0.01 {
                self.chrome.sidebar_width = next;
                cx.notify();
            }
        } else if self.chrome.resizing_inspector {
            let win_w = f32::from(window.viewport_size().width);
            let next = (win_w - f32::from(e.position.x)).clamp(SIDEBAR_MIN, SIDEBAR_MAX);
            if (self.chrome.inspector_width - next).abs() > 0.01 {
                self.chrome.inspector_width = next;
                cx.notify();
            }
        } else if let Some((split, index)) = self.chrome.dragging_split
            && let Some(project) = self.workspace.ws.active_mut()
            && let Some(fraction) = self.chrome.split_bounds.fraction(&project.layout, split, index, e.position)
        {
            project.layout.resize(split, index, fraction);
            cx.notify();
        } else if let Some(origin) = self.chrome.window_drag_origin {
            if e.pressed_button != Some(MouseButton::Left) {
                self.chrome.window_drag_origin = None;
            } else if crate::panes::exceeded_window_drag_slop(origin, (f32::from(e.position.x), f32::from(e.position.y))) {
                self.chrome.window_drag_origin = None;
                if !window.is_fullscreen() {
                    window.start_window_move();
                }
            }
        }
    }

    pub(super) fn has_active_chrome_drag(&self) -> bool {
        self.chrome.resizing_sidebar || self.chrome.resizing_inspector || self.chrome.dragging_split.is_some() || self.chrome.window_drag_origin.is_some()
    }

    pub(super) fn on_mouse_up(&mut self, cx: &mut Context<Self>) {
        self.chrome.window_drag_origin = None;
        if self.chrome.resizing_sidebar {
            self.chrome.resizing_sidebar = false;
            self.save_settings(cx);
        }
        if self.chrome.resizing_inspector {
            self.chrome.resizing_inspector = false;
            self.save_settings(cx);
        }
        if self.chrome.dragging_split.take().is_some() {
            self.schedule_save(cx);
        }
    }
}
