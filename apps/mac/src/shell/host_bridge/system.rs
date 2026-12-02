use std::path::PathBuf;

use gpui::{Context, Window};
use serde_json::Value;
use vibevalley_protocol::{
    HostAssetsDir, HostFontPayload, HostFontSettings, HostInfo, HostIslandPayload, HostNotifyPayload, HostOpenTerminalPayload, HostOpenUrlPayload,
    HostOpenedTerminal, HostOpeningPayload, HostOpeningPhase, HostTrayPayload, HostVdpCallPayload, HostVdpDiscoverPayload, Locale, host_ops,
};
use vibevalley_server::gateway::bridge::{BizCode, Envelope, refusal};

use crate::hosted::Replier;
use crate::theme::Ui;

use super::super::{Shell, update_menus};
use super::reply_result;

#[derive(Clone, Copy)]
pub(super) enum CliOp {
    State,
    Install,
    Remove,
    Replace,
}

impl Shell {
    pub(super) fn host_info(&self, reply: Replier, cx: &mut Context<Self>) {
        let settings = Ui::get(cx).settings.clone();
        if let Some(fonts) = crate::host::cached_mono_fonts() {
            reply.send(Envelope::answer::<host_ops::Info>(shell_info(&settings, fonts)));
            return;
        }
        Self::bg(cx, crate::host::mono_fonts, move |_, fonts, _| {
            reply.send(Envelope::answer::<host_ops::Info>(shell_info(&settings, &fonts)));
        });
    }

    pub(super) fn run_cli_op(&self, cli_op: CliOp, reply: Replier, cx: &mut Context<Self>) {
        Self::bg(
            cx,
            move || execute_cli_op(cli_op),
            move |_, result, _| reply_result::<host_ops::CliState>(reply, BizCode::Refused, result),
        );
    }

    pub(super) fn host_font(&mut self, req: HostFontPayload, cx: &mut Context<Self>) -> Envelope {
        let was_ui = Ui::get(cx).settings.ui_font_size;
        let mut settings = Ui::get(cx).settings.clone();
        if let Some(family) = req.mono_font.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
            settings.mono_font = family.to_string();
        }
        if let Some(size) = req.terminal_font_size {
            settings.terminal_font_size = (size as f32).clamp(9.0, 32.0);
        }
        if let Some(size) = req.ui_font_size {
            settings.ui_font_size = (size as f32).clamp(10.0, 24.0);
        }
        let mono = settings.mono_font.clone();
        let term_size = settings.terminal_font_size;
        let ui_size = settings.ui_font_size;
        Ui::apply(settings, cx);
        if (ui_size - was_ui).abs() > 0.01 {
            self.apply_ui_font_size(cx);
        }
        self.save_settings(cx);
        cx.notify();
        Envelope::answer::<host_ops::Font>(HostFontSettings {
            mono_font: mono,
            terminal_font_size: term_size,
            ui_font_size: ui_size,
        })
    }

    pub(super) fn host_notify(&self, req: HostNotifyPayload, cx: &mut Context<Self>) -> Envelope {
        Self::bg(
            cx,
            move || crate::host::notify(&req.title, &req.body),
            |_, r, _| {
                if let Err(e) = r {
                    tracing::warn!(error = %e, "failed to deliver desktop notification");
                }
            },
        );
        Envelope::void()
    }

    pub(super) fn host_tray(&mut self, tray: HostTrayPayload) -> Envelope {
        let summary = crate::tray::Summary {
            title: tray.title.clone(),
            lines: tray.lines.clone(),
        };
        crate::tray::update(&summary);
        self.overlays.tray = Some(serde_json::to_value(&tray).unwrap_or(Value::Null));
        Envelope::void()
    }

    pub(super) fn host_locale(&mut self, locale: Locale, cx: &mut Context<Self>) -> Envelope {
        let loc = locale.as_str();
        vibevalley_i18n::set_locale(loc);
        update_menus(cx);
        crate::tray::refresh();
        self.notify_locale(locale, cx);
        self.refresh_island(cx);
        self.overlays.locale = Some(loc.to_string());
        Envelope::void()
    }

    pub(super) fn host_island(&mut self, req: HostIslandPayload, cx: &mut Context<Self>) -> Envelope {
        let updated = self.update_island_settings(req, cx);
        Envelope::answer::<host_ops::Island>(crate::host::island_settings(&updated))
    }

    pub(super) fn host_opening(&mut self, state: HostOpeningPayload, cx: &mut Context<Self>) -> Envelope {
        if let Some(opening) = &self.overlays.launch {
            let phase = crate::diorama::opening::Phase::from_host_phase(state.phase);
            opening.update(cx, |view, _| view.set_phase(phase, (state.progress as f32).clamp(0.0, 100.0)));
        }
        self.overlays.opening = Some(serde_json::to_value(&state).unwrap_or(Value::Null));
        if state.phase == HostOpeningPhase::Ready {
            self.finish_opening(true, cx);
        }
        cx.notify();
        Envelope::void()
    }

    pub(super) fn host_open_terminal(&mut self, req: HostOpenTerminalPayload, reply: Replier, window: &mut Window, cx: &mut Context<Self>) {
        self.open_terminal_at(PathBuf::from(req.cwd), req.title, req.command, window, cx, move |result| {
            reply_result::<host_ops::OpenTerminal>(reply, BizCode::Refused, result.map(|id| HostOpenedTerminal { terminal_id: id.to_string() }));
        });
    }

    pub(super) fn host_open_url(&self, req: HostOpenUrlPayload, cx: &mut Context<Self>) -> Envelope {
        if req.url.starts_with("https://") || req.url.starts_with("http://") || req.url.starts_with("mailto:") {
            cx.open_url(&req.url);
            return Envelope::void();
        }
        refusal(BizCode::InvalidInput, "only http(s) and mailto URLs open")
    }

    // VibeValley's processed Papertrails assets directory (`avatars/`, `engines/`, `brand/`, ...).
    pub(super) fn host_assets_dir(&self, reply: Replier, cx: &mut Context<Self>) {
        Self::bg(
            cx,
            || {
                let dir = crate::assets::assets_dir();
                dir.is_dir().then_some(dir)
            },
            move |_, found, _| {
                reply.send(match found {
                    Some(dir) => Envelope::answer::<host_ops::AssetsDir>(HostAssetsDir {
                        path: dir.to_string_lossy().into_owned(),
                    }),
                    None => refusal(BizCode::NotFound, "the assets directory is not installed"),
                });
            },
        );
    }

    pub(super) fn host_vdp_discover(&self, req: HostVdpDiscoverPayload, reply: Replier, cx: &mut Context<Self>) {
        let extra: Vec<PathBuf> = req.extra_homes.unwrap_or_default().into_iter().map(PathBuf::from).collect();
        Self::bg(
            cx,
            move || vibevalley_protocol::home::discover_local_debug_endpoints(&extra),
            move |_, endpoints, _| reply.send(Envelope::answer::<host_ops::VdpDiscover>(endpoints)),
        );
    }

    pub(super) fn host_vdp_call(req: HostVdpCallPayload, reply: Replier) {
        vibevalley_kit::rt::current_or_global_handle().spawn(async move {
            let envelope = crate::vdp_bus::call_remote_vdp(req).await;
            reply.send(envelope);
        });
    }
}

fn execute_cli_op(cli_op: CliOp) -> Result<<host_ops::CliState as vibevalley_protocol::wire::Op>::Result, String> {
    let cli = crate::command_line::CommandLine::current()?;
    match cli_op {
        CliOp::Install => cli.install(),
        CliOp::Remove => cli.remove(),
        CliOp::Replace => cli.replace(),
        CliOp::State if cli.available() => Ok(cli.state()),
        CliOp::State => Err("the CLI is not installed beside the app".into()),
    }
}

/// The main window's `host.info`: every capability, the title bar beside the traffic lights.
fn shell_info(settings: &crate::theme::Settings, fonts: &[String]) -> HostInfo {
    crate::host::host_info(
        settings,
        fonts,
        vibevalley_protocol::HostTitleBar { top: 28, left: 68 },
        vibevalley_protocol::HostCapability::ALL.to_vec(),
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::theme::{SETTINGS_KEY, Settings, ThemeChoice};

    #[tokio::test]
    async fn host_info_reports_persisted_theme_choice() {
        let store = vibevalley_workspace::Store::open_in_memory().await.expect("open in-memory workspace store");
        for (choice, expected) in [(ThemeChoice::Light, "light"), (ThemeChoice::Dark, "dark"), (ThemeChoice::System, "system")] {
            let settings = Settings {
                theme: choice,
                island_enabled: false,
                ..Settings::default()
            };
            vibevalley_workspace::persist::save_setting(&store, SETTINGS_KEY, &settings)
                .await
                .expect("persist settings");
            let reloaded: Settings = vibevalley_workspace::persist::load_setting(&store, SETTINGS_KEY).await;
            let info = serde_json::to_value(shell_info(&reloaded, &["Menlo".into()])).expect("HostInfo serializes");
            assert_eq!(info["theme"], expected);
            assert_eq!(info["islandEnabled"], false);
            assert_eq!(info["islandTriggerMode"], "activeOrWaiting");
            assert_eq!(info["islandCompactStyle"], "avatarsAndAction");
            assert_eq!(info["islandRedactDetails"], false);
            assert_eq!(info["islandAgentPolicies"], serde_json::json!({}));
            let caps = info["capabilities"].as_array().expect("capabilities array");
            assert!(caps.iter().any(|c| c == "theme"));
            assert!(caps.iter().any(|c| c == "island"));
            assert!(caps.iter().any(|c| c == "applet"));
            assert!(caps.iter().any(|c| c == "captureWebView"));
            assert!(!caps.iter().any(|c| c == "seekAudio" || c == "pcm"));
        }
    }
}
