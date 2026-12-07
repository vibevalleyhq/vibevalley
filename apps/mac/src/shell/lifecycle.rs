use std::collections::{BTreeSet, HashMap};
use std::path::Path;
use std::sync::Arc;

use gpui::{AppContext as _, Context, FocusHandle, Focusable, Window};
use v_vfs::FsChange;
use vibevalley_workspace::{PaneKind, ProjectId, Store, Workspace, load_all, load_project, prune_missing_projects};

use crate::hosted::{HostedEvent, HostedView, Panel};
use crate::platform::host::types::SplitBounds;
use crate::platform::theme::{MotionChoice, Settings, ThemeChoice, Ui};

use super::{
    ACTIVE_KEY, HostChrome, NativeOverlays, SETTINGS_KEY, Shell, WorkspaceProjects, devtools_enabled,
    overlays::{self, devtools},
    projects,
};

impl Shell {
    pub fn new(window: &mut Window, cx: &mut Context<Self>) -> Self {
        let main_window = window.window_handle();
        let ui_settings = Ui::get(cx).settings.clone();
        let dark = Ui::get(cx).colors.dark;
        let initial_route = ui_settings.last_route.clone().filter(|r| !r.is_empty()).unwrap_or_else(|| "/issues".to_owned());
        let initial_native_route = super::NativeRoute::from_path(&initial_route);
        let t_sidebar = std::time::Instant::now();
        // Starts its QuickJS engine lazily on first `/workspace` display (`sync_sidebar`) and resets back to deferred after staying hidden.
        let sidebar = cx.new(|cx| {
            HostedView::deferred(
                "sidebar",
                serde_json::Map::from_iter([("contextual".to_owned(), serde_json::Value::Bool(true))]),
                dark,
                window,
                cx,
            )
        });
        crate::platform::perf::record_boot_stage("shell_sidebar_deferred", t_sidebar.elapsed().as_secs_f64() * 1_000.0);
        let sidebar_sub = cx.subscribe_in(&sidebar, window, |this, _, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(action) => this.on_action(action.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => this.push_sidebar(cx),
            HostedEvent::ContentReady => cx.notify(),
        });
        let t_wb = std::time::Instant::now();
        // Construct the workbench view deferred so `open_window` returns immediately and GPUI paints
        // Frame 1 (`OpeningView` / themed placeholder) before `nsh` initializes fonts and QuickJS.
        let workbench = cx.new(|cx| {
            HostedView::deferred(
                "vv",
                serde_json::Map::from_iter([
                    ("globalShell".to_owned(), serde_json::Value::Bool(true)),
                    ("route".to_owned(), serde_json::Value::String(initial_route.clone())),
                ]),
                dark,
                window,
                cx,
            )
        });
        crate::platform::perf::record_boot_stage("shell_workbench_deferred", t_wb.elapsed().as_secs_f64() * 1_000.0);
        let workbench_sub = cx.subscribe_in(&workbench, window, |this, _, event: &HostedEvent, window, cx| match event {
            HostedEvent::Action(action) => this.on_action(action.clone(), window, cx),
            HostedEvent::HostCall { op, reply } => this.host_call(op.clone(), reply.clone(), window, cx),
            HostedEvent::Ready => {
                this.workspace.workbench_ready = true;
                this.chrome.workbench.read(cx).push_update_state(&crate::platform::update::state(), cx);
                this.push_sidebar_topics(super::projects::SidebarTopics::RAIL, cx);
                this.arm_opening_content_fallback(cx);
                this.finish_opening(true, cx);
                cx.notify();
            }
            HostedEvent::ContentReady => {
                this.finish_opening(true, cx);
                cx.notify();
            }
        });
        let code_viewport_registry = super::adapters::ViewportRegistry::default();
        super::adapters::register_workbench_components(&workbench, cx.entity().downgrade(), code_viewport_registry.clone(), cx);
        // Always-on lightweight GPUI main-thread heartbeat watchdog (100ms period) to detect UI freezes (>50ms drift).
        cx.spawn(async move |this, cx| {
            const PERIOD_MS: u64 = 100;
            loop {
                let tick_start = std::time::Instant::now();
                cx.background_executor().timer(std::time::Duration::from_millis(PERIOD_MS)).await;
                if this.upgrade().is_none() {
                    break;
                }
                let elapsed_ms = tick_start.elapsed().as_secs_f64() * 1_000.0;
                crate::platform::perf::record_heartbeat_tick(elapsed_ms, PERIOD_MS as f64);
            }
        })
        .detach();
        let mut update_rx = crate::platform::update::subscribe();
        cx.spawn(async move |this, cx| {
            while update_rx.changed().await.is_ok() {
                let state = update_rx.borrow_and_update().clone();
                if this.update(cx, |shell, cx| shell.notify_update_state(state, cx)).is_err() {
                    break;
                }
            }
        })
        .detach();
        let (fs_tx, mut fs_rx) = tokio::sync::mpsc::unbounded_channel::<(ProjectId, Vec<FsChange>)>();
        cx.spawn(async move |this, cx| {
            while let Some(first) = fs_rx.recv().await {
                let mut batches = vec![first];
                while let Ok(more) = fs_rx.try_recv() {
                    batches.push(more);
                }
                if this.update(cx, |s, cx| s.on_fs_changes_batch(batches, cx)).is_err() {
                    break;
                }
            }
        })
        .detach();
        let quit = cx.on_app_quit(|this: &mut Shell, cx| {
            this.close_devtools(cx);
            this.overlays.devtools.overlay = None;
            this.chrome.sidebar_sub = None;
            this.chrome.inspector = None;
            this.overlays.palette = None;
            this.overlays.island = None;
            vibevalley_media::voice::live::stop(None);
            vibevalley_media::voice::asr::stop(None);
            vibevalley_media::voice::speech::stop(None);
            crate::platform::audio::stop_queued();
            let jobs = this.workspace.ws.save_jobs();
            let mut ws = std::mem::take(&mut this.workspace.ws);
            this.workspace.projects.clear();
            this.workspace.terminals.clear();
            this.workspace.panes.clear();
            this.workspace.chat_statuses.clear();
            let running = crate::hosted::serving::RunningServer::take_for_shutdown(cx);
            let store = this.workspace.store.take();
            async move {
                let _ = v_core::rt::current_or_global_handle()
                    .spawn(async move {
                        if let Some(store) = store {
                            for job in jobs {
                                if let Err(e) = job.run(&*store).await {
                                    tracing::warn!(error = %e, "failed to save workspace on quit");
                                }
                            }
                            if let Ok(store) = Arc::try_unwrap(store) {
                                let _ = store.close().await;
                            }
                        }
                        ws.shutdown_all_and_wait().await;
                        if let Some(running) = running {
                            running.shutdown().await;
                        }
                    })
                    .await;
            }
        });
        let appearance_sub = cx.observe_window_appearance(window, |this, _, cx| {
            if Ui::get(cx).settings.theme == ThemeChoice::System {
                let settings = Ui::get(cx).settings.clone();
                Ui::apply(settings, cx);
                this.theme_changed(cx);
            }
        });
        let activation_sub = cx.observe_window_activation(window, |this, window, cx| {
            if window.is_window_active() {
                this.restore_surface_focus(window, cx);
                cx.notify();
            }
        });
        let startup_rx = cx.try_global::<crate::hosted::ServerStartup>().map(|s| s.0.clone());
        let already_settled = startup_rx.as_ref().and_then(|rx| rx.borrow().clone());
        if matches!(already_settled, Some(Ok(()))) {
            crate::platform::perf::mark_server_ready();
        }
        let initial_failure = match &already_settled {
            Some(Err(failure)) => Some(failure.clone()),
            _ => None,
        };
        let mut shell = Shell {
            workspace: WorkspaceProjects {
                store: None,
                project_open: None,
                ws: Workspace::new(),
                loaded: false,
                server_ready: matches!(already_settled, Some(Ok(()))),
                workbench_ready: false,
                workbench_content_fallback: false,
                opening_finishing: false,
                load_error: initial_failure.as_ref().map(|f| f.summary.clone()),
                projects: HashMap::new(),
                git_summaries: HashMap::new(),
                terminals: HashMap::new(),
                terminal_notice: None,
                panes: HashMap::new(),
                chat_statuses: HashMap::new(),
                latest_board: None,
                latest_sessions: None,
                latest_inbox: None,
                chat_menu_group: None,
                tab_list_menu_group: None,
                tab_context_menu: None,
                tab_bar_scrolls: HashMap::new(),
                terminal_hooks: Default::default(),
                terminal_hooks_menu_group: None,
                save_pending: false,
                fs_tx,
                dir_refresh_pending: BTreeSet::new(),
                git_refresh_pending: BTreeSet::new(),
                summaries_gen: 0,
                pending_sidebar_topics: super::projects::SidebarTopics::EMPTY,
                sidebar_flush_scheduled: false,
            },
            chrome: HostChrome {
                main_window,
                sidebar,
                sidebar_sub: Some(sidebar_sub),
                sidebar_start_scheduled: false,
                sidebar_retention: Default::default(),
                inspector: None,
                inspector_retention: Default::default(),
                workbench,
                native_route: initial_native_route,
                code_viewport_registry,
                native_diorama: None,
                modal_overlay: false,
                global_rail_width: 76.0,
                panel: Panel::Files,
                inspector_open: ui_settings.inspector_open,
                inspector_width: ui_settings.inspector_width,
                last_route: Some(initial_route),
                explicit_route: false,
                sidebar_width: ui_settings.sidebar_width,
                sidebar_visible: ui_settings.sidebar_visible,
                resizing_sidebar: false,
                resizing_inspector: false,
                split_bounds: SplitBounds::default(),
                dragging_split: None,
                window_drag_origin: None,
            },
            overlays: NativeOverlays {
                island: None,
                launch: (!vibevalley_env::env::is_set("VIBEVALLEY_NO_OPENING")
                    && ui_settings.effective_motion() != MotionChoice::Off
                    && !matches!(already_settled, Some(Err(_))))
                .then(|| cx.new(crate::shell::overlays::OpeningView::new)),
                startup: overlays::startup_error::StartupUiState::new(initial_failure),
                palette: None,
                devtools: devtools::DevtoolsSlot::new(devtools_enabled()),
                tray: None,
                locale: None,
                probe: None,
            },
            focus: cx.focus_handle(),
            _subs: vec![workbench_sub, quit, appearance_sub, activation_sub],
        };
        if already_settled.is_none()
            && let Some(mut startup) = startup_rx
        {
            cx.spawn(async move |this, cx| {
                while startup.borrow().is_none() {
                    if startup.changed().await.is_err() {
                        break;
                    }
                }
                let result = startup.borrow().clone().unwrap_or_else(|| {
                    Err(crate::hosted::StartupFailure::simple(
                        crate::hosted::StartupFailureKind::ServerBoot,
                        "the server startup channel closed",
                        crate::hosted::server_home(),
                    ))
                });
                let _ = this.update(cx, |shell, cx| {
                    match result {
                        Ok(()) => {
                            shell.workspace.server_ready = true;
                            crate::platform::perf::mark_server_ready();
                            shell.overlays.startup.slow = false;
                            shell.reconcile_chat_statuses_from_feed(cx);
                            if shell.workspace.loaded {
                                shell.sync_all_project_mounts(cx);
                            }
                            shell.finish_opening(true, cx);
                        }
                        Err(failure) => {
                            tracing::error!(summary = %failure.summary, "embedded server startup failed");
                            shell.workspace.load_error = Some(failure.summary.clone());
                            shell.overlays.startup.failure = Some(failure);
                            shell.overlays.startup.slow = false;
                            shell.finish_opening(false, cx);
                        }
                    }
                    cx.notify();
                });
            })
            .detach();
            cx.spawn(async move |this, cx| {
                cx.background_executor().timer(std::time::Duration::from_secs(15)).await;
                let _ = this.update(cx, |shell, cx| {
                    if !shell.workspace.server_ready && shell.overlays.startup.failure.is_none() {
                        shell.overlays.startup.slow = true;
                        cx.notify();
                    }
                });
            })
            .detach();
        }
        shell.publish_host_debug(cx);
        shell.start_devtools_refresh(cx);
        shell.start_state_feed_observer(cx);
        v_gpui::terminal::prewarm_installed_fonts(cx.text_system().clone());
        shell.load(cx);
        shell
    }

    /// Subscribes once to typed `StateFeed` slices (`Board`, `Sessions`, `Inbox`) so `Shell`
    /// projects worktree session metadata and chat tab statuses directly in Rust.
    fn start_state_feed_observer(&self, cx: &mut Context<Self>) {
        use vibevalley_protocol::{BoardSlice, InboxSlice, SessionsSlice};

        let Some(bridge) = cx.try_global::<crate::hosted::BridgeHub>() else {
            return;
        };
        let server = bridge.0.server().clone();
        enum FeedMsg {
            Board(Arc<BoardSlice>),
            Sessions(Arc<SessionsSlice>),
            Inbox(Arc<InboxSlice>),
        }
        let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<FeedMsg>();
        v_core::rt::current_or_global_handle().spawn(async move {
            if let Some(ready) = server.ready() {
                ready.await;
            }
            let mut board_rx = crate::hosted::watch_typed_slice::<BoardSlice>(&*server);
            let mut sessions_rx = crate::hosted::watch_typed_slice::<SessionsSlice>(&*server);
            let mut inbox_rx = crate::hosted::watch_typed_slice::<InboxSlice>(&*server);
            if let Some(v) = board_rx.as_mut().map(|r| r.borrow_and_update().clone()) {
                let _ = tx.send(FeedMsg::Board(v));
            }
            if let Some(v) = sessions_rx.as_mut().map(|r| r.borrow_and_update().clone()) {
                let _ = tx.send(FeedMsg::Sessions(v));
            }
            if let Some(v) = inbox_rx.as_mut().map(|r| r.borrow_and_update().clone()) {
                let _ = tx.send(FeedMsg::Inbox(v));
            }
            loop {
                let msg = tokio::select! {
                    b = crate::hosted::next_watch(&mut board_rx) => b.map(FeedMsg::Board),
                    s = crate::hosted::next_watch(&mut sessions_rx) => s.map(FeedMsg::Sessions),
                    i = crate::hosted::next_watch(&mut inbox_rx) => i.map(FeedMsg::Inbox),
                };
                if board_rx.is_none() && sessions_rx.is_none() && inbox_rx.is_none() {
                    break;
                }
                if let Some(m) = msg
                    && tx.send(m).is_err()
                {
                    break;
                }
            }
        });
        cx.spawn(async move |this, cx| {
            while let Some(first) = rx.recv().await {
                // Coalesce a single server flush burst (Board + Sessions + Inbox) into ONE GPUI main-thread update.
                let mut latest_board = None;
                let mut latest_sessions = None;
                let mut latest_inbox = None;
                let mut apply = |msg: FeedMsg| match msg {
                    FeedMsg::Board(b) => latest_board = Some(b),
                    FeedMsg::Sessions(s) => latest_sessions = Some(s),
                    FeedMsg::Inbox(i) => latest_inbox = Some(i),
                };
                apply(first);
                while let Ok(more) = rx.try_recv() {
                    apply(more);
                }
                let ok = this.update(cx, |shell, cx| {
                    let mut git_changed = false;
                    let mut chat_changed = false;
                    if let Some(board) = latest_board {
                        shell.workspace.latest_board = Some(board);
                        git_changed = true;
                    }
                    if let Some(sessions) = latest_sessions {
                        shell.workspace.latest_sessions = Some(sessions);
                        git_changed = true;
                        chat_changed = true;
                    }
                    if let Some(inbox) = latest_inbox {
                        shell.workspace.latest_inbox = Some(inbox);
                        chat_changed = true;
                    }
                    if git_changed && (shell.chrome.is_code() || shell.chrome.inspector_open) {
                        shell.push_sidebar_topics(
                            super::projects::SidebarTopics {
                                rail: false,
                                files: false,
                                git: true,
                            },
                            cx,
                        );
                    }
                    if chat_changed {
                        shell.reconcile_chat_statuses_from_feed(cx);
                    }
                });
                if ok.is_err() {
                    break;
                }
            }
        })
        .detach();
    }

    fn load(&mut self, cx: &mut Context<Self>) {
        #[derive(Debug)]
        enum WorkspaceLoadError {
            Io(std::io::Error),
            Store(vibevalley_workspace::StoreError),
        }
        impl std::fmt::Display for WorkspaceLoadError {
            fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
                match self {
                    Self::Io(err) => write!(f, "{err}"),
                    Self::Store(err) => write!(f, "{err}"),
                }
            }
        }
        impl From<std::io::Error> for WorkspaceLoadError {
            fn from(err: std::io::Error) -> Self {
                Self::Io(err)
            }
        }
        impl From<vibevalley_workspace::StoreError> for WorkspaceLoadError {
            fn from(err: vibevalley_workspace::StoreError) -> Self {
                Self::Store(err)
            }
        }

        let cwd = std::env::current_dir().ok();
        let work_root = crate::hosted::serving::work_root();
        let path = crate::platform::host::Storage::configured().database;
        Self::bg_tokio(
            cx,
            async move {
                if let Some(dir) = path.parent() {
                    tokio::fs::create_dir_all(dir).await?;
                }
                let store = Store::open(&path).await?;
                let loaded = load_all(&store).await?;
                let mut projects = prune_missing_projects(&store, loaded).await;
                if projects.is_empty() {
                    let initial = v_core::task::blocking(move || {
                        cwd.filter(|dir| dir != Path::new("/") && v_core::git::Repo::discover_blocking(dir).ok().flatten().is_some())
                            .or_else(|| projects::first_workspace_repo(&work_root))
                    })
                    .await;
                    if let Some(dir) = initial {
                        projects.push(load_project(&store, &dir).await?);
                    }
                }
                let settings: Settings = vibevalley_workspace::persist::load_setting(&store, SETTINGS_KEY).await;
                let terminal_hooks = vibevalley_workspace::load_terminal_hooks(&store).await;
                let active: Option<ProjectId> = store.setting(ACTIVE_KEY).await.ok().flatten().and_then(|v| v.as_i64());
                Ok::<_, WorkspaceLoadError>((Arc::new(store), projects, settings, terminal_hooks, active))
            },
            |this, result, cx| match result {
                Ok((store, projects, settings, terminal_hooks, active)) => {
                    this.workspace.terminal_hooks = terminal_hooks;
                    let was_dark = Ui::get(cx).colors.dark;
                    let was_ui_size = Ui::get(cx).settings.ui_font_size;
                    let was_motion = Ui::get(cx).settings.effective_motion();
                    this.chrome.sidebar_width = settings.sidebar_width;
                    this.chrome.sidebar_visible = settings.sidebar_visible;
                    this.chrome.inspector_open = settings.inspector_open;
                    this.chrome.inspector_width = settings.inspector_width;
                    let saved_route = settings.last_route.clone();
                    let ui_size = settings.ui_font_size;
                    let settings_for_cache = settings.clone();
                    let db_path = crate::platform::host::Storage::configured().database;
                    v_core::rt::current_or_global_handle().spawn(async move {
                        let _ = v_core::task::blocking(move || crate::platform::theme::save_boot_settings(&db_path, &settings_for_cache)).await;
                    });
                    Ui::apply(settings, cx);
                    let effective_motion = Ui::get(cx).settings.effective_motion();
                    if effective_motion != was_motion {
                        this.notify_motion(effective_motion, cx);
                    }
                    if effective_motion == MotionChoice::Off {
                        this.overlays.launch = None;
                    }
                    if Ui::get(cx).settings.island_enabled {
                        this.start_island(cx);
                    } else {
                        this.stop_island();
                    }
                    let current_route = this.chrome.last_route.as_deref().unwrap_or("/issues");
                    let route_redirected = !this.chrome.explicit_route && saved_route.as_deref().is_some_and(|r| !r.is_empty() && r != current_route);
                    if route_redirected && let Some(route) = saved_route.clone() {
                        this.chrome.last_route = Some(route.clone());
                        this.sync_devtools_route(&route);
                        this.chrome.workbench.update(cx, |v, cx| v.navigate(&route, cx));
                    }
                    let theme_flipped = Ui::get(cx).colors.dark != was_dark;
                    crate::platform::perf::mark_settings_loaded(theme_flipped, route_redirected, saved_route);
                    if theme_flipped {
                        this.theme_changed(cx);
                    }
                    if (ui_size - was_ui_size).abs() > 0.01 {
                        this.apply_ui_font_size(cx);
                    }
                    for p in projects {
                        let id = this.workspace.ws.open(p);
                        if let Some(proj) = this.workspace.ws.project_mut(id) {
                            // Workbench pages now belong to the application router.
                            let old_pages: Vec<_> = proj
                                .layout
                                .tabs()
                                .filter(|t| matches!(&t.kind, PaneKind::Hosted { module, .. } if module == "vv" || module == "vibevalley"))
                                .map(|t| t.id)
                                .collect();
                            for tab_id in old_pages {
                                proj.close_tab(tab_id);
                            }
                        }
                    }
                    if let Some(id) = active {
                        this.workspace.ws.activate(id);
                    }
                    this.workspace.store = Some(store);
                    this.workspace.loaded = true;
                    if super::should_warm_workspace_projects(this.chrome.is_workspace() || this.chrome.is_code()) {
                        this.ensure_workspace_projects_warm(cx);
                    }
                    this.reconcile_chat_statuses_from_feed(cx);
                    if this.workspace.server_ready {
                        this.sync_all_project_mounts(cx);
                    }
                    this.push_sidebar(cx);
                    this.finish_opening(true, cx);
                    cx.notify();
                }
                Err(e) => {
                    tracing::error!(error = %e, "could not load workspace store");
                    let summary = e.to_string();
                    if this.overlays.startup.failure.is_none() {
                        this.overlays.startup.failure = Some(crate::hosted::StartupFailure::simple(
                            crate::hosted::StartupFailureKind::WorkspaceStore,
                            summary.clone(),
                            crate::hosted::server_home(),
                        ));
                    }
                    this.workspace.load_error = Some(summary);
                    this.workspace.loaded = true;
                    this.finish_opening(false, cx);
                    cx.notify();
                }
            },
        );
    }
}

impl Drop for Shell {
    fn drop(&mut self) {
        if self.workspace.ws.projects().is_empty() {
            return;
        }
        let jobs = self.workspace.ws.save_jobs();
        let mut ws = std::mem::take(&mut self.workspace.ws);
        let store = self.workspace.store.take();
        v_core::rt::current_or_global_handle().spawn(async move {
            if let Some(store) = store {
                for job in jobs {
                    let _ = job.run(&*store).await;
                }
            }
            ws.shutdown_all_and_wait().await;
        });
    }
}

impl Focusable for Shell {
    fn focus_handle(&self, _: &gpui::App) -> FocusHandle {
        self.focus.clone()
    }
}
