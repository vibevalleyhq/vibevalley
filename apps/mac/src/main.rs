mod debug;
mod hosted;
mod platform;
mod shell;

#[global_allocator]
static GLOBAL: mimalloc::MiMalloc = mimalloc::MiMalloc;

use std::sync::atomic::{AtomicBool, Ordering};

use gpui::{App, AppContext as _, Bounds, Focusable as _, TitlebarOptions, WindowBounds, WindowOptions, point, px, size};

static APP_ICON_INSTALLED: AtomicBool = AtomicBool::new(false);

fn ensure_app_icon(stage: &'static str) {
    if APP_ICON_INSTALLED.swap(true, Ordering::AcqRel) {
        return;
    }
    let t = std::time::Instant::now();
    platform::host::set_app_icon();
    platform::perf::record_boot_stage(stage, t.elapsed().as_secs_f64() * 1_000.0);
}

pub fn ensure_main_window(cx: &mut App) {
    if cx.windows().into_iter().any(|w| w.downcast::<shell::Shell>().is_some()) {
        return;
    }
    let bounds = Bounds::centered(None, size(px(1280.0), px(820.0)), cx);
    let options = WindowOptions {
        window_bounds: Some(WindowBounds::Windowed(bounds)),
        titlebar: Some(TitlebarOptions {
            title: Some("VibeValley".into()),
            appears_transparent: true,
            traffic_light_position: Some(point(px(12.0), px(11.0))),
        }),
        app_owns_titlebar_drag: true,
        // GPUI defaults unfocused windows to 30fps (33.3ms); disable so automated/background resize & live views stay 60-120fps.
        inactive_frame_interval: None,
        ..Default::default()
    };
    let mut built = None;
    let open_started = std::time::Instant::now();
    let window = cx
        .open_window(options, |window, cx| {
            platform::perf::mark_window_open();
            let shell_started = std::time::Instant::now();
            let shell = cx.new(|cx| shell::Shell::new(window, cx));
            platform::perf::record_boot_stage("shell_new", shell_started.elapsed().as_secs_f64() * 1_000.0);
            let initial_focus = {
                let s = shell.read(cx);
                if s.overlays.launch.is_some() {
                    s.focus_handle(cx)
                } else {
                    s.chrome.workbench.read(cx).focus_handle(cx)
                }
            };
            window.focus(&initial_focus, cx);
            built = Some(shell.clone());
            shell
        })
        .expect("failed to open window");
    platform::perf::record_boot_stage("open_window_total", open_started.elapsed().as_secs_f64() * 1_000.0);
    let shell = built.expect("open_window ran its build closure");
    ensure_app_icon("window_set_app_icon");
    let dbg_started = std::time::Instant::now();
    debug::start(shell, window, cx);
    platform::perf::record_boot_stage("debug_start", dbg_started.elapsed().as_secs_f64() * 1_000.0);
}

fn open_note_in_host(note_id: &str, cx: &mut App) {
    ensure_main_window(cx);
    cx.activate(true);
    let route = format!("/notes/{note_id}");
    let Some(handle) = cx.windows().into_iter().find_map(|w| w.downcast::<shell::Shell>()) else {
        return;
    };
    let already_ready = handle
        .update(cx, |shell, window, cx| {
            window.activate_window();
            if shell.chrome.workbench.read(cx).is_ready() {
                shell.on_action(hosted::Action::OpenRoute { path: route.clone() }, window, cx);
                true
            } else {
                false
            }
        })
        .unwrap_or(true);
    if !already_ready {
        cx.spawn(async move |cx| {
            for _ in 0..50 {
                cx.background_executor().timer(std::time::Duration::from_millis(100)).await;
                let done = handle
                    .update(cx, |shell, window, cx| {
                        if shell.chrome.workbench.read(cx).is_ready() {
                            cx.activate(true);
                            window.activate_window();
                            shell.on_action(hosted::Action::OpenRoute { path: route.clone() }, window, cx);
                            true
                        } else {
                            false
                        }
                    })
                    .unwrap_or(true);
                if done {
                    break;
                }
            }
        })
        .detach();
    }
}

fn has_background_flag() -> bool {
    has_background_flag_in(std::env::args().skip(1))
}

fn has_background_flag_in<I, S>(args: I) -> bool
where
    I: IntoIterator<Item = S>,
    S: AsRef<str>,
{
    args.into_iter().any(|arg| arg.as_ref() == "--background")
}

fn main() {
    platform::perf::mark_process_start();
    platform::log::init();
    v_gpui::kit::strings::install_i18n(vibevalley_core::i18n::locale, |key| vibevalley_core::i18n::t(key, &[]));
    v_gpui::kit::install_nsh_host(hosted::ensure_ui_sets, || platform::host::Storage::configured().views);
    platform::host::install_editor_provider();
    platform::audio::install_voice_audio_host();
    hosted::adapters::markdown_pane::install_markdown_preview_host();
    let home = platform::env::server_home();
    v_telemetry::install_panic_hook(home.clone(), "vibevalley-mac", env!("CARGO_PKG_VERSION"));
    if let Some(crash) = v_telemetry::latest_crash_report(&home) {
        tracing::warn!(path = %crash.display(), "previous crash report detected; export a diagnostic bundle to inspect");
    }
    debug::configure_from_env_and_args();
    platform::host::disable_default_font_smoothing();
    platform::update::enter_bundle();
    vibevalley_core::i18n::set_locale(vibevalley_server::home::saved_locale(&platform::env::server_home()));
    let background = has_background_flag();
    tracing::info!(
        version = env!("CARGO_PKG_VERSION"),
        channel = vibevalley_env::home::current_channel().as_str(),
        pid = std::process::id(),
        background,
        home = %home.display(),
        "vibevalley-mac starting"
    );
    let app = gpui_platform::application();
    app.on_reopen(|cx| {
        ensure_main_window(cx);
        cx.activate(true);
    });
    let app_run_started = std::time::Instant::now();
    app.run(move |cx| {
        platform::perf::record_boot_stage("app_run_enter", app_run_started.elapsed().as_secs_f64() * 1_000.0);
        if !background {
            ensure_app_icon("boot_set_app_icon");
        }
        let t = std::time::Instant::now();
        shell::tray::install(cx);
        platform::perf::record_boot_stage("tray_install", t.elapsed().as_secs_f64() * 1_000.0);
        let t_prefs = std::time::Instant::now();
        let boot_settings = platform::theme::load_boot_settings(&platform::host::Storage::configured().database);
        platform::perf::record_boot_stage("boot_prefs_load", t_prefs.elapsed().as_secs_f64() * 1_000.0);
        platform::theme::Ui::apply(boot_settings, cx);
        shell::bind_keys(cx);
        cx.on_action(|_: &shell::Quit, cx| {
            tracing::info!("quit requested via app action");
            cx.quit();
        });
        cx.on_action(|_: &shell::Hide, cx| cx.hide());
        cx.on_action(|_: &shell::HideOthers, cx| cx.hide_other_apps());
        cx.on_action(|_: &shell::ShowAll, cx| cx.unhide_other_apps());
        let t = std::time::Instant::now();
        hosted::BridgeHub::install(cx);
        platform::perf::record_boot_stage("bridge_hub_install", t.elapsed().as_secs_f64() * 1_000.0);
        shell::tray::start_feed(cx);
        if cx.has_global::<hosted::serving::RunningServer>() {
            let shutdown_handle = cx.global::<hosted::serving::RunningServer>().shutdown_handle();
            let desktop_quit_budget = vibevalley_server::SHUTDOWN_BUDGET.min(std::time::Duration::from_secs(4));
            platform::terminate_ffi::install_deferred_termination(desktop_quit_budget, move || {
                shutdown_handle.take().map(|running| Box::pin(running.shutdown()) as _)
            });
        }
        hosted::applet::set_open_note_handler(cx, open_note_in_host);
        let t = std::time::Instant::now();
        hosted::applet::AppletHost::install(cx);
        platform::perf::record_boot_stage("applet_install", t.elapsed().as_secs_f64() * 1_000.0);
        platform::update::install(cx);
        if !background {
            ensure_main_window(cx);
            let t = std::time::Instant::now();
            cx.activate(true);
            platform::perf::record_boot_stage("app_activate", t.elapsed().as_secs_f64() * 1_000.0);
        }
        cx.on_app_quit(|cx| {
            platform::perf::flush_perfetto_if_configured();
            let started = std::time::Instant::now();
            debug::shutdown(cx);
            hosted::applet::AppletHost::shutdown(cx);
            let running = hosted::serving::RunningServer::take_for_shutdown(cx);
            tracing::info!(server_remaining = running.is_some(), "on_app_quit entered");
            async move {
                if let Some(running) = running {
                    // Closing the server drains Tokio tasks and sqlx pools, so it must run on the shared runtime, not a GPUI executor.
                    v_core::rt::on_runtime(running.shutdown()).await;
                }
                tracing::info!(duration_us = started.elapsed().as_micros() as u64, "on_app_quit completed");
            }
        })
        .detach();
    });
}

#[cfg(test)]
mod tests {
    use super::has_background_flag_in;

    #[test]
    fn background_flag_parser_detects_exact_flag() {
        assert!(has_background_flag_in(["--background"]));
        assert!(has_background_flag_in(["--foo", "--background"]));
        assert!(!has_background_flag_in(["--background=true", "--other"]));
        assert!(!has_background_flag_in(Vec::<String>::new()));
    }
}
