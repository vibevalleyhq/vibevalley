use gpui::{AnyElement, App, Context, Hsla, InteractiveElement as _, IntoElement, MouseButton, ParentElement as _, Styled as _, Window, div, px};
use serde_json::json;
use vibevalley_core::i18n::t;

use super::super::scene::DioramaAction;
use super::{DioramaEvent, DioramaView, SceneState};

#[derive(Debug, Clone, Copy, PartialEq)]
pub(super) struct HudPalette {
    pub dark: bool,
    pub surface: Hsla,
    pub border: Hsla,
    pub divider: Hsla,
    pub ink: Hsla,
    pub muted: Hsla,
    pub hover: Hsla,
    pub active_bg: Hsla,
    pub active_fg: Hsla,
    pub badge_dot: Hsla,
    pub badge_halo: Hsla,
    pub dot_vermilion: Hsla,
    pub dot_ochre: Hsla,
    pub dot_water: Hsla,
}

impl HudPalette {
    /// Selects a Papertrails warm-paper HUD surface for daytime light mode, and a
    /// deep translucent warm-charcoal surface whenever dark theme or night lighting is active.
    pub(super) fn for_scene(ui_dark: bool, tod: v_diorama::TimeOfDay) -> Self {
        if ui_dark || matches!(tod, v_diorama::TimeOfDay::Night) {
            Self::dark(&crate::theme::Palette::dark())
        } else {
            Self::light(&crate::theme::Palette::light())
        }
    }

    fn light(theme: &crate::theme::Palette) -> Self {
        Self {
            dark: false,
            surface: gpui::rgba(0xfbf7eeeb).into(),
            border: gpui::rgb(0xdfd4be).into(),
            divider: gpui::rgba(0x7c64473d).into(),
            ink: gpui::rgb(0x2f2318).into(),
            muted: gpui::rgb(0x6e5f4f).into(),
            hover: theme.hover,
            active_bg: theme.accent,
            active_fg: theme.on_accent,
            badge_dot: theme.danger,
            badge_halo: Hsla { a: 0.24, ..theme.danger },
            dot_vermilion: theme.danger,
            dot_ochre: theme.warning,
            dot_water: theme.info,
        }
    }

    fn dark(theme: &crate::theme::Palette) -> Self {
        Self {
            dark: true,
            surface: Hsla { a: 0.88, ..theme.elevated },
            border: Hsla { a: 0.16, ..theme.text },
            divider: Hsla { a: 0.16, ..theme.text },
            ink: theme.text,
            muted: theme.muted,
            hover: theme.hover,
            active_bg: theme.accent,
            active_fg: theme.on_accent,
            badge_dot: theme.danger,
            badge_halo: Hsla { a: 0.28, ..theme.danger },
            dot_vermilion: theme.danger,
            dot_ochre: theme.warning,
            dot_water: theme.info,
        }
    }

    pub(super) fn anchor_dot(&self, tone: &str) -> Hsla {
        match tone {
            "vermilion" => self.dot_vermilion,
            "ochre" => self.dot_ochre,
            _ => self.dot_water,
        }
    }
}

pub(super) const fn hud_tod_label_key(tod: v_diorama::TimeOfDay) -> &'static str {
    match tod {
        v_diorama::TimeOfDay::Dawn => "web.farm.hud.dawn",
        v_diorama::TimeOfDay::Noon => "web.farm.hud.noon",
        v_diorama::TimeOfDay::Dusk => "web.farm.hud.dusk",
        v_diorama::TimeOfDay::Night => "web.farm.hud.night",
    }
}

pub(super) const fn hud_cutaway_label_key(cutaway: bool) -> &'static str {
    if cutaway { "web.farm.hud.closeRoof" } else { "web.farm.hud.liftRoof" }
}

pub(super) const fn hud_weather_label_key(weather: v_diorama::WeatherKind) -> &'static str {
    match weather {
        v_diorama::WeatherKind::Clear => "web.farm.hud.weatherClear",
        v_diorama::WeatherKind::Blossom => "web.farm.hud.weatherBlossom",
        v_diorama::WeatherKind::Rain => "web.farm.hud.weatherRain",
    }
}

fn plot_stage_zh_hint(stage: v_diorama::PlotStage) -> &'static str {
    match stage {
        v_diorama::PlotStage::Empty => "空地 · 点击播种",
        v_diorama::PlotStage::Seeded => "已播种",
        v_diorama::PlotStage::Sprout => "发芽中",
        v_diorama::PlotStage::Leafy => "生长中",
        v_diorama::PlotStage::Flowering => "花期",
        v_diorama::PlotStage::Reviewing => "已成熟 · 点击收获",
        v_diorama::PlotStage::Asking => "等你回答 · 点击浇水",
        v_diorama::PlotStage::Conflict => "合并冲突",
        v_diorama::PlotStage::Failed => "测试告警",
        v_diorama::PlotStage::Weeds => "杂草待清理",
    }
}

fn helper_anim_zh_hint(state: v_diorama::PuppetAnimState) -> &'static str {
    match state {
        v_diorama::PuppetAnimState::Walk => "巡游中",
        v_diorama::PuppetAnimState::TendCrop => "照料农田",
        v_diorama::PuppetAnimState::WaveAsk => "挥手询问",
        v_diorama::PuppetAnimState::Celebrate => "丰收欢呼",
        v_diorama::PuppetAnimState::Idle => "庭院歇息",
    }
}

fn hud_divider(palette: &HudPalette) -> gpui::Div {
    div().w(px(1.0)).h(px(12.0)).mx(px(2.0)).bg(palette.divider)
}

pub(super) fn hud_surface(palette: &HudPalette, radius: f32) -> gpui::Div {
    div().rounded(px(radius)).bg(palette.surface).border_1().border_color(palette.border)
}

fn hud_pill(palette: &HudPalette, selected: bool) -> gpui::Div {
    let hover_bg = palette.hover;
    let button = div()
        .px(px(7.0))
        .py(px(3.0))
        .rounded(px(6.0))
        .cursor_pointer()
        .text_size(px(11.5))
        .bg(if selected { palette.active_bg } else { gpui::rgba(0x00000000).into() })
        .text_color(if selected { palette.active_fg } else { palette.ink });
    if selected { button } else { button.hover(move |s| s.bg(hover_bg)) }
}

fn phone_notification_dot(palette: &HudPalette) -> gpui::Div {
    div()
        .w(px(8.0))
        .h(px(8.0))
        .rounded_full()
        .flex()
        .items_center()
        .justify_center()
        .bg(palette.badge_halo)
        .child(div().w(px(5.0)).h(px(5.0)).rounded_full().bg(palette.badge_dot))
}

pub(super) fn resolve_dark(ui: Option<&crate::theme::Ui>, appearance: gpui::WindowAppearance) -> bool {
    ui.map_or_else(
        || matches!(appearance, gpui::WindowAppearance::Dark | gpui::WindowAppearance::VibrantDark),
        |ui| ui.colors.dark,
    )
}

pub(super) fn app_dark(window: &Window, cx: &App) -> bool {
    resolve_dark(cx.try_global::<crate::theme::Ui>(), window.appearance())
}

pub(super) fn motion_enabled(cx: &App) -> bool {
    cx.try_global::<crate::theme::Ui>()
        .is_none_or(|ui| ui.settings.effective_motion() != crate::theme::MotionChoice::Off)
}

/// Subtle Papertrails sprout emblem + slim progress track shown only when cold
/// diorama asset loading exceeds 150ms.
pub(super) fn diorama_loading_overlay() -> AnyElement {
    let leaf_hi = gpui::rgb(0x9ec867);
    let leaf_lo = gpui::rgb(0x6e9c3c);
    let stem = gpui::rgb(0x527a2d);
    let soil = gpui::rgb(0x5c4430);
    let sprout = div()
        .w(px(28.0))
        .h(px(24.0))
        .relative()
        .child(div().absolute().left(px(4.0)).top(px(4.0)).w(px(8.0)).h(px(5.0)).rounded(px(2.0)).bg(leaf_hi))
        .child(div().absolute().left(px(16.0)).top(px(2.0)).w(px(8.0)).h(px(5.0)).rounded(px(2.0)).bg(leaf_lo))
        .child(div().absolute().left(px(12.0)).top(px(7.0)).w(px(4.0)).h(px(11.0)).rounded(px(1.5)).bg(stem))
        .child(div().absolute().left(px(6.0)).top(px(18.0)).w(px(16.0)).h(px(4.0)).rounded(px(2.0)).bg(soil));
    div()
        .size_full()
        .flex()
        .flex_col()
        .items_center()
        .justify_center()
        .gap(px(10.0))
        .child(sprout)
        .child(
            div()
                .w(px(120.0))
                .h(px(4.0))
                .rounded_full()
                .bg(gpui::rgba(0xfdf6e31f))
                .overflow_hidden()
                .child(div().w(px(52.0)).h_full().rounded_full().bg(leaf_hi)),
        )
        .child(
            div()
                .text_size(px(11.5))
                .text_color(gpui::rgba(0xfdf6e399))
                .child(t("web.farm.native.loading", &[])),
        )
        .into_any_element()
}

pub(super) fn phone_overlay_size(view_size: (f32, f32), phone: &super::super::phone::Phone) -> (f32, f32) {
    let (vw, vh) = view_size;
    let max_w = (vw - 28.0).max(220.0);
    let max_h = (vh - 76.0).max(220.0);
    let narrow = vw - 16.0 < 640.0;
    let chat_only = narrow && phone.unfolded;
    let game = phone.game && !chat_only;
    let chrome_h: f32 = if game { 90.0 } else { 34.0 };
    let preferred_screen_h: f32 = if phone.unfolded && phone.large {
        680.0
    } else if game || phone.unfolded || phone.ringing.is_some() {
        440.0
    } else {
        296.0
    };
    let h = (preferred_screen_h + chrome_h).min(max_h);
    let apps_w: f32 = if game {
        332.0
    } else if phone.unfolded {
        296.0
    } else {
        240.0
    };
    let preferred_w = if chat_only {
        max_w
    } else if phone.unfolded {
        24.0 + apps_w + 2.0 + if phone.large { (vw - 396.0).clamp(320.0, 560.0) } else { 320.0 }
    } else {
        24.0 + apps_w + 32.0
    };
    (preferred_w.min(max_w), h)
}

impl DioramaView {
    pub(super) fn render_hud(&mut self, window: &Window, cx: &mut Context<Self>) -> Option<AnyElement> {
        let SceneState::Ready(d) = &mut self.scene else {
            return None;
        };
        let active_tod = d.world.time_of_day;
        let timelapse_on = d.world.timelapse;
        let active_weather = d.world.weather;
        let cutaway = d.world.roof_cutaway_open();
        let phone_open = d.phone.open;
        let focused_building = d
            .world
            .focused_building
            .as_ref()
            .and_then(|fid| d.world.buildings.iter().find(|b| &b.id == fid).map(|b| (b.label.clone(), b.opens.clone())));
        let anchors = d.anchors.clone();
        let bounds = self.bounds.get();
        let (vw, vh) = bounds.map(|b| (f32::from(b.size.width), f32::from(b.size.height))).unwrap_or(d.view_size);
        let hovered_text = d.hovered.as_ref().map(|h| match h {
            v_diorama::DioramaHit::Plot { title, stage, .. } => format!("{title} · {}", plot_stage_zh_hint(*stage)),
            v_diorama::DioramaHit::Building { label, .. } => label.clone(),
            v_diorama::DioramaHit::Helper { name, role, anim_state, .. } => {
                if role.is_empty() {
                    format!("{name} · {}", helper_anim_zh_hint(*anim_state))
                } else {
                    format!("{name} · {role} · {}", helper_anim_zh_hint(*anim_state))
                }
            }
            v_diorama::DioramaHit::Prop { label, .. } => label.clone(),
            v_diorama::DioramaHit::Ground => String::new(),
        });
        let toast_text = d.active_toast().map(str::to_string);
        let has_missed = d.phone.ringing.is_some() || d.phone.missed(d.frame.inbox_items()).next().is_some();
        let shop_coins = d.frame.progress().map_or(0, |p| p.coins);
        let daily_summary = d.frame.progress().and_then(|p| p.daily.as_ref()).map(|board| {
            let done = board.tasks.iter().filter(|task| task.completed).count() as i64;
            (done, board.tasks.len() as i64)
        });

        let minimap_plots: Vec<(f32, f32, v_diorama::PlotStage)> = d
            .world
            .plots
            .iter()
            .map(|p| (((p.pos.x + 7.5) / 15.0).clamp(0.04, 0.96), ((p.pos.z + 6.5) / 12.0).clamp(0.04, 0.96), p.stage))
            .collect();
        let minimap_helpers: Vec<(f32, f32)> = d
            .world
            .helpers
            .iter()
            .map(|h| (((h.pos.x + 7.5) / 15.0).clamp(0.04, 0.96), ((h.pos.z + 6.5) / 12.0).clamp(0.04, 0.96)))
            .collect();
        let minimap_cam = d.minimap_camera_norm();

        let ui_dark = app_dark(window, cx);
        let palette = HudPalette::for_scene(ui_dark, active_tod);
        let hover_bg = palette.hover;

        if self.photo_mode {
            let hint_w = 216.0_f32;
            let photo_overlay = div().absolute().inset_0().child(
                hud_surface(&palette, 999.0)
                    .absolute()
                    .bottom(px(16.0))
                    .left(px(((vw - hint_w) * 0.5).max(16.0)))
                    .px(px(12.0))
                    .py(px(5.0))
                    .cursor_pointer()
                    .text_size(px(11.5))
                    .text_color(palette.muted)
                    .hover(move |s| s.bg(hover_bg))
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|v, _, _, cx| {
                            cx.stop_propagation();
                            v.photo_mode = false;
                            cx.notify();
                        }),
                    )
                    .child(t("web.farm.hud.photoHint", &[])),
            );
            return Some(photo_overlay.into_any_element());
        }

        let active_preset = d.world.camera.preset;
        let region_buttons = [
            (v_diorama::CameraPreset::Village, "web.farm.hud.village"),
            (v_diorama::CameraPreset::Town, "web.farm.hud.town"),
            (v_diorama::CameraPreset::Overview, "web.farm.hud.overview"),
        ]
        .into_iter()
        .map(|(preset, label_key)| {
            hud_pill(&palette, active_preset == preset)
                .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |v, _, _, cx| {
                        cx.stop_propagation();
                        if let SceneState::Ready(d) = &mut v.scene {
                            d.set_camera_preset(preset);
                            cx.notify();
                        }
                    }),
                )
                .child(t(label_key, &[]))
        });

        let tod_buttons = [
            v_diorama::TimeOfDay::Dawn,
            v_diorama::TimeOfDay::Noon,
            v_diorama::TimeOfDay::Dusk,
            v_diorama::TimeOfDay::Night,
        ]
        .into_iter()
        .map(|tod| {
            hud_pill(&palette, !timelapse_on && active_tod == tod)
                .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |v, _, _, cx| {
                        cx.stop_propagation();
                        if let SceneState::Ready(d) = &mut v.scene {
                            d.set_time_of_day(tod, false);
                            cx.notify();
                        }
                    }),
                )
                .child(t(hud_tod_label_key(tod), &[]))
        });

        let timelapse_button = hud_pill(&palette, timelapse_on)
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|v, _, _, cx| {
                    cx.stop_propagation();
                    if let SceneState::Ready(d) = &mut v.scene {
                        d.toggle_timelapse();
                        cx.notify();
                    }
                }),
            )
            .child(t("web.farm.hud.timelapse", &[]));

        let weather_button = hud_pill(&palette, !matches!(active_weather, v_diorama::WeatherKind::Clear))
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|v, _, _, cx| {
                    cx.stop_propagation();
                    if let SceneState::Ready(d) = &mut v.scene {
                        d.cycle_weather();
                        cx.notify();
                    }
                }),
            )
            .child(t(hud_weather_label_key(active_weather), &[]));

        let cutaway_button = hud_pill(&palette, cutaway)
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|v, _, _, cx| {
                    cx.stop_propagation();
                    if let SceneState::Ready(d) = &mut v.scene {
                        d.toggle_cutaway();
                        cx.notify();
                    }
                }),
            )
            .child(t(hud_cutaway_label_key(cutaway), &[]));

        let minimap_button = hud_pill(&palette, self.show_minimap)
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|v, _, _, cx| {
                    cx.stop_propagation();
                    v.show_minimap = !v.show_minimap;
                    cx.notify();
                }),
            )
            .child(t("web.farm.hud.minimap", &[]));

        let photo_button = hud_pill(&palette, self.photo_mode)
            .on_mouse_down(
                MouseButton::Left,
                cx.listener(|v, _, _, cx| {
                    cx.stop_propagation();
                    v.photo_mode = !v.photo_mode;
                    cx.notify();
                }),
            )
            .child(t("web.farm.hud.photoMode", &[]));

        let toolbar = hud_surface(&palette, 10.0)
            .flex()
            .items_center()
            .gap(px(3.0))
            .px(px(7.0))
            .py(px(4.0))
            .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
            .children(region_buttons)
            .child(hud_divider(&palette))
            .children(tod_buttons)
            .child(timelapse_button)
            .child(hud_divider(&palette))
            .child(weather_button)
            .child(cutaway_button)
            .child(minimap_button)
            .child(photo_button)
            .child(hud_divider(&palette))
            .child(
                hud_pill(&palette, false)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|v, _, _, cx| {
                            cx.stop_propagation();
                            if let SceneState::Ready(d) = &mut v.scene {
                                d.reset_camera();
                                cx.notify();
                            }
                        }),
                    )
                    .child(t("web.farm.hud.resetCamera", &[])),
            )
            .child(hud_divider(&palette))
            .child(
                hud_pill(&palette, false)
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|_, _, _, cx| {
                            cx.stop_propagation();
                            cx.emit(DioramaEvent::Route("/repos".into()));
                        }),
                    )
                    .child(t("web.farm.menu.repos", &[])),
            )
            .child(
                hud_pill(&palette, false)
                    .flex()
                    .items_center()
                    .gap(px(5.0))
                    .on_mouse_down(
                        MouseButton::Left,
                        cx.listener(|v, _, _, cx| {
                            cx.stop_propagation();
                            if let SceneState::Ready(d) = &mut v.scene {
                                if d.phone.open {
                                    d.phone.close();
                                } else {
                                    d.phone.open = true;
                                }
                                cx.notify();
                            }
                        }),
                    )
                    .children(has_missed.then(|| phone_notification_dot(&palette)))
                    .child(t("web.farm.hud.phone", &[])),
            );

        let anchor_pills = anchors.into_iter().map(|anchor| {
            let dot = palette.anchor_dot(&anchor.tone);
            let left_px = (anchor.x * vw - 56.0).clamp(10.0, (vw - 220.0).max(10.0));
            let top_px = (anchor.y * vh - 14.0).clamp(48.0, (vh - 64.0).max(48.0));
            let clicked = anchor.clone();
            hud_surface(&palette, 8.0)
                .absolute()
                .left(px(left_px))
                .top(px(top_px))
                .flex()
                .items_center()
                .gap(px(5.0))
                .px(px(8.0))
                .py(px(3.0))
                .cursor_pointer()
                .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(move |v, _, _, cx| {
                        cx.stop_propagation();
                        if let SceneState::Ready(d) = &mut v.scene {
                            let action = d.activate_anchor(&clicked);
                            v.taps.push(format!("{action:?}"));
                            v.dispatch_action(action, cx);
                        }
                    }),
                )
                .child(div().w(px(6.0)).h(px(6.0)).flex_shrink_0().rounded_full().bg(dot))
                .child(
                    div()
                        .flex_shrink_0()
                        .whitespace_nowrap()
                        .text_size(px(11.0))
                        .text_color(palette.ink)
                        .child(anchor.badge),
                )
                .child(
                    div()
                        .text_size(px(11.0))
                        .text_color(palette.muted)
                        .max_w(px(140.0))
                        .overflow_hidden()
                        .text_ellipsis()
                        .whitespace_nowrap()
                        .child(anchor.label),
                )
        });

        let shop_pill = {
            let mut pill = hud_surface(&palette, 9.0)
                .absolute()
                .top(px(12.0))
                .left(px(14.0))
                .flex()
                .items_center()
                .gap(px(8.0))
                .px(px(9.0))
                .py(px(4.0))
                .cursor_pointer()
                .hover(move |s| s.bg(hover_bg))
                .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                .on_mouse_down(
                    MouseButton::Left,
                    cx.listener(|v, _, _, cx| {
                        cx.stop_propagation();
                        let req = match &v.scene {
                            SceneState::Ready(d) => json!({ "kind": "shop", "repo": d.repo }),
                            _ => return,
                        };
                        v.dispatch_action(DioramaAction::OpenForm(req), cx);
                    }),
                )
                .child(
                    div()
                        .text_size(px(11.5))
                        .text_color(palette.ink)
                        .child(t("web.farm.hud.coins", &[("n", shop_coins.into())])),
                );
            if let Some((done, total)) = daily_summary {
                pill = pill.child(hud_divider(&palette)).child(
                    div()
                        .text_size(px(11.5))
                        .text_color(palette.muted)
                        .child(t("web.farm.hud.daily", &[("done", done.into()), ("total", total.into())])),
                );
            }
            pill.child(hud_divider(&palette))
                .child(div().text_size(px(11.5)).text_color(palette.ink).child(t("web.farm.hud.shop", &[])))
        };

        let mut overlay = div()
            .absolute()
            .inset_0()
            .children(anchor_pills)
            .child(shop_pill)
            .child(div().absolute().top(px(12.0)).right(px(12.0)).child(toolbar));

        if let Some(msg) = toast_text.filter(|m| !m.is_empty()) {
            overlay = overlay.child(
                hud_surface(&palette, 8.0)
                    .absolute()
                    .top(px(48.0))
                    .left(px(14.0))
                    .px(px(10.0))
                    .py(px(5.0))
                    .text_size(px(12.0))
                    .text_color(palette.ink)
                    .child(msg),
            );
        }

        if let Some(label) = hovered_text.filter(|s| !s.is_empty()) {
            overlay = overlay.child(
                hud_surface(&palette, 8.0)
                    .absolute()
                    .bottom(px(14.0))
                    .left(px(14.0))
                    .px(px(9.0))
                    .py(px(4.0))
                    .text_size(px(11.5))
                    .text_color(palette.ink)
                    .child(label),
            );
        }

        if let Some((label, opens)) = focused_building {
            overlay = overlay.child(
                hud_surface(&palette, 10.0)
                    .absolute()
                    .bottom(px(14.0))
                    .left(px((vw * 0.5 - 120.0).max(16.0)))
                    .flex()
                    .items_center()
                    .gap(px(8.0))
                    .px(px(10.0))
                    .py(px(5.0))
                    .on_mouse_down(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .on_mouse_up(MouseButton::Left, |_, _, cx| cx.stop_propagation())
                    .child(div().text_size(px(12.0)).text_color(palette.ink).child(label))
                    .child(
                        hud_pill(&palette, true)
                            .px(px(8.0))
                            .on_mouse_down(
                                MouseButton::Left,
                                cx.listener(move |v, _, _, cx| {
                                    cx.stop_propagation();
                                    if let SceneState::Ready(d) = &mut v.scene {
                                        let action = d.dispatch_building_opens(&opens);
                                        v.dispatch_action(action, cx);
                                    }
                                }),
                            )
                            .child(t("web.farm.hud.enter", &[])),
                    )
                    .child(
                        hud_pill(&palette, false)
                            .px(px(8.0))
                            .text_color(palette.muted)
                            .on_mouse_down(
                                MouseButton::Left,
                                cx.listener(|v, _, _, cx| {
                                    cx.stop_propagation();
                                    if let SceneState::Ready(d) = &mut v.scene {
                                        d.exit_focus();
                                        cx.notify();
                                    }
                                }),
                            )
                            .child(t("web.farm.hud.backToYard", &[])),
                    ),
            );
        }

        if self.show_minimap && !phone_open && vw >= 720.0 && vh >= 420.0 {
            overlay = overlay.child(super::minimap::render_minimap(
                &palette,
                bounds,
                vw,
                vh,
                minimap_plots,
                minimap_helpers,
                minimap_cam,
                cx,
            ));
        }

        Some(overlay.into_any_element())
    }
}
