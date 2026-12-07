//! One theme for the terminal and the rest of the UI, plus the persisted
//! settings that select and size it.

use gpui::{App, Global, Hsla, SharedString};
use serde::{Deserialize, Serialize};
use v_term::Rgb;

pub use v_gpui::kit::{ThemePalette as Palette, rgb_to_hsla as hsla};

include!("tokens.rs");

pub use vibevalley_protocol::{HostMotionChoice as MotionChoice, HostThemeChoice as ThemeChoice};

fn is_truthy_env(raw: Option<&str>) -> bool {
    matches!(raw.map(str::trim), Some("1" | "true" | "TRUE" | "True"))
}

/// `VIBEVALLEY_NO_ANIMATION=1` (or `true`) forces animations off for deterministic UI testing
/// without overwriting persisted `Settings.motion`.
pub fn env_no_animation() -> bool {
    is_truthy_env(vibevalley_env::env::var("VIBEVALLEY_NO_ANIMATION").as_deref())
}

const fn default_true() -> bool {
    true
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub theme: ThemeChoice,
    #[serde(default)]
    pub motion: MotionChoice,
    pub mono_font: String,
    pub terminal_font_size: f32,
    pub ui_font_size: f32,
    /// Option sends ESC-prefixed keys instead of composing characters.
    pub option_as_meta: bool,
    pub scrollback_lines: usize,
    pub cursor_blink: bool,
    #[serde(default = "default_true")]
    pub island_enabled: bool,
    #[serde(default)]
    pub island_trigger_mode: vibevalley_protocol::HostIslandTriggerMode,
    #[serde(default)]
    pub island_compact_style: vibevalley_protocol::HostIslandCompactStyle,
    #[serde(default)]
    pub island_redact_details: bool,
    #[serde(default)]
    pub island_agent_policies: std::collections::BTreeMap<String, vibevalley_protocol::HostIslandAgentPolicy>,
    pub sidebar_width: f32,
    pub sidebar_visible: bool,
    pub inspector_open: bool,
    pub inspector_width: f32,
    pub last_route: Option<String>,
}

impl Settings {
    pub fn effective_motion(&self) -> MotionChoice {
        if env_no_animation() { MotionChoice::Off } else { self.motion }
    }
}

impl Default for Settings {
    fn default() -> Self {
        Settings {
            theme: ThemeChoice::System,
            motion: MotionChoice::System,
            mono_font: DEFAULT_MONO_FONT.into(),
            terminal_font_size: 13.0,
            ui_font_size: 13.0,
            option_as_meta: true,
            scrollback_lines: 2_000,
            cursor_blink: true,
            island_enabled: true,
            island_trigger_mode: vibevalley_protocol::HostIslandTriggerMode::ActiveOrWaiting,
            island_compact_style: vibevalley_protocol::HostIslandCompactStyle::AvatarsAndAction,
            island_redact_details: false,
            island_agent_policies: std::collections::BTreeMap::new(),
            sidebar_width: 280.0,
            sidebar_visible: true,
            inspector_open: true,
            inspector_width: 280.0,
            last_route: None,
        }
    }
}

pub const SETTINGS_KEY: &str = "app.settings";

/// Path of the lightweight synchronous boot-preferences mirror stored alongside `workspace.db`.
/// SQLite remains the SSOT; this tiny JSON file lets `main()` apply the right Dark/Light theme,
/// motion preference, and `last_route` BEFORE opening the window so Frame 0 never flashes wrong
/// theme colors or double-navigates from `/issues`.
pub fn boot_prefs_path(db_path: &std::path::Path) -> std::path::PathBuf {
    db_path.with_file_name("boot-prefs.json")
}

/// Synchronously reads cached boot settings (<0.1ms) before `open_window`, falling back to defaults.
pub fn load_boot_settings(db_path: &std::path::Path) -> Settings {
    let path = boot_prefs_path(db_path);
    std::fs::read_to_string(&path)
        .ok()
        .and_then(|raw| serde_json::from_str::<Settings>(&raw).ok())
        .unwrap_or_default()
}

/// Atomically mirrors `settings` to `boot-prefs.json` for fast next-launch Frame 0 hydration.
pub fn save_boot_settings(db_path: &std::path::Path, settings: &Settings) {
    let path = boot_prefs_path(db_path);
    let Some(parent) = path.parent() else { return };
    if std::fs::create_dir_all(parent).is_err() {
        return;
    }
    let Ok(bytes) = serde_json::to_vec(settings) else { return };
    let tmp = path.with_extension("json.tmp");
    if std::fs::write(&tmp, bytes).is_ok() {
        let _ = std::fs::rename(&tmp, &path);
    }
}

const fn hex(v: u32) -> Rgb {
    Rgb((v >> 16) as u8, (v >> 8) as u8, v as u8)
}

fn h(v: u32) -> Hsla {
    hsla(hex(v))
}

fn alpha(c: Hsla, a: f32) -> Hsla {
    Hsla { a, ..c }
}

pub fn dark_palette() -> Palette {
    let term = v_term::Theme {
        foreground: hex(TERM_DARK_FOREGROUND),
        background: hex(TERM_DARK_BACKGROUND),
        cursor: hex(TERM_DARK_CURSOR),
        selection: hex(TERM_DARK_SELECTION),
        ansi: TERM_DARK_ANSI.map(hex),
    };
    Palette {
        dark: true,
        bg: hsla(term.background),
        surface: h(DARK_SURFACE),
        elevated: h(DARK_ELEVATED),
        border: h(DARK_BORDER),
        text: hsla(term.foreground),
        muted: h(DARK_MUTED),
        faint: h(DARK_FAINT),
        accent: h(DARK_ACCENT),
        on_accent: h(DARK_ON_ACCENT),
        hover: alpha(h(DARK_HOVER_BASE), 0.07),
        selected: alpha(h(DARK_ACCENT), 0.20),
        danger: h(DARK_DANGER),
        warning: h(DARK_WARNING),
        success: h(DARK_SUCCESS),
        info: h(DARK_INFO),
        added_bg: alpha(h(DARK_ACCENT), 0.14),
        removed_bg: alpha(h(DARK_DANGER), 0.14),
        added_emphasis: alpha(h(DARK_ACCENT), 0.34),
        removed_emphasis: alpha(h(DARK_DANGER), 0.34),
        match_bg: alpha(h(DARK_MATCH_BASE), 0.30),
        syntax: SYNTAX_DARK.map(h),
        term,
    }
}

pub fn light_palette() -> Palette {
    let term = v_term::Theme {
        foreground: hex(TERM_LIGHT_FOREGROUND),
        background: hex(TERM_LIGHT_BACKGROUND),
        cursor: hex(TERM_LIGHT_CURSOR),
        selection: hex(TERM_LIGHT_SELECTION),
        ansi: TERM_LIGHT_ANSI.map(hex),
    };
    Palette {
        dark: false,
        bg: hsla(term.background),
        surface: h(LIGHT_SURFACE),
        elevated: h(LIGHT_ELEVATED),
        border: h(LIGHT_BORDER),
        text: hsla(term.foreground),
        muted: h(LIGHT_MUTED),
        faint: h(LIGHT_FAINT),
        accent: h(LIGHT_ACCENT),
        on_accent: h(LIGHT_ON_ACCENT),
        hover: alpha(h(LIGHT_HOVER_BASE), 0.055),
        selected: alpha(h(LIGHT_ACCENT), 0.14),
        danger: h(LIGHT_DANGER),
        warning: h(LIGHT_WARNING),
        success: h(LIGHT_SUCCESS),
        info: h(LIGHT_INFO),
        added_bg: alpha(h(LIGHT_ACCENT), 0.13),
        removed_bg: alpha(h(LIGHT_DANGER), 0.10),
        added_emphasis: alpha(h(LIGHT_ACCENT), 0.32),
        removed_emphasis: alpha(h(LIGHT_DANGER), 0.26),
        match_bg: alpha(h(LIGHT_MATCH_BASE), 0.34),
        syntax: SYNTAX_LIGHT.map(h),
        term,
    }
}

/// App-wide look, readable from any render through `Ui::get(cx)`.
pub struct Ui {
    pub settings: Settings,
    pub colors: Palette,
    /// Bumped on every change so cached shaped text knows to rebuild.
    pub epoch: u64,
}

impl Global for Ui {}

impl Ui {
    pub fn new(settings: Settings, system_dark: bool) -> Self {
        let dark = match settings.theme {
            ThemeChoice::Dark => true,
            ThemeChoice::Light => false,
            ThemeChoice::System => system_dark,
        };
        let colors = if dark { dark_palette() } else { light_palette() };
        Ui { settings, colors, epoch: 0 }
    }

    pub fn get(cx: &App) -> &Ui {
        cx.global::<Ui>()
    }

    pub fn mono(&self) -> SharedString {
        self.settings.mono_font.clone().into()
    }

    /// Applies new settings everywhere (including `v_gpui::kit::ThemeGlobal`).
    pub fn apply(settings: Settings, cx: &mut App) {
        let appearance_override = match settings.theme {
            ThemeChoice::Dark => Some(gpui::WindowAppearance::Dark),
            ThemeChoice::Light => Some(gpui::WindowAppearance::Light),
            ThemeChoice::System => None,
        };
        cx.set_window_appearance(appearance_override);
        let system_dark = matches!(cx.window_appearance(), gpui::WindowAppearance::Dark | gpui::WindowAppearance::VibrantDark);
        let epoch = cx.try_global::<Ui>().map_or(0, |ui| ui.epoch + 1);
        let mut ui = Ui::new(settings, system_dark);
        ui.epoch = epoch;
        let theme_cfg = v_gpui::kit::ThemeConfig {
            mono_font: ui.settings.mono_font.clone().into(),
            terminal_font_size: ui.settings.terminal_font_size,
            ui_font_size: ui.settings.ui_font_size,
            option_as_meta: ui.settings.option_as_meta,
            scrollback_lines: ui.settings.scrollback_lines,
            cursor_blink: ui.settings.cursor_blink,
            motion_enabled: ui.settings.effective_motion() != MotionChoice::Off,
        };
        v_gpui::kit::ThemeGlobal::install(ui.colors.clone(), theme_cfg, epoch, cx);
        cx.set_global(ui);
        cx.refresh_windows();
    }
}

#[cfg(test)]
mod tests {
    use std::ffi::OsString;

    use v_core::sync::Mutex;

    use super::*;

    static ENV_LOCK: Mutex<()> = Mutex::new(());

    struct EnvGuard {
        key: &'static str,
        previous: Option<OsString>,
    }

    impl EnvGuard {
        fn set(key: &'static str, value: Option<&str>) -> Self {
            let previous = std::env::var_os(key);
            // SAFETY: serialized via `ENV_LOCK` across tests in this module.
            unsafe {
                match value {
                    Some(v) => std::env::set_var(key, v),
                    None => std::env::remove_var(key),
                }
            }
            EnvGuard { key, previous }
        }
    }

    impl Drop for EnvGuard {
        fn drop(&mut self) {
            // SAFETY: serialized via `ENV_LOCK` across tests in this module.
            unsafe {
                match &self.previous {
                    Some(v) => std::env::set_var(self.key, v),
                    None => std::env::remove_var(self.key),
                }
            }
        }
    }

    #[test]
    fn theme_choice_serde_roundtrip() {
        for (choice, wire) in [
            (ThemeChoice::Dark, "\"dark\""),
            (ThemeChoice::Light, "\"light\""),
            (ThemeChoice::System, "\"system\""),
        ] {
            let encoded = serde_json::to_string(&choice).expect("serialize ThemeChoice");
            assert_eq!(encoded, wire);
            let decoded: ThemeChoice = serde_json::from_str(&encoded).expect("deserialize ThemeChoice");
            assert_eq!(decoded, choice);
            assert_eq!(format!("\"{}\"", choice.as_str()), wire);
        }

        let settings: Settings = serde_json::from_str("{}").expect("default settings deserialize");
        assert_eq!(settings.theme, ThemeChoice::System);
    }

    #[test]
    fn motion_choice_serde_roundtrip() {
        for (choice, wire) in [
            (MotionChoice::Off, "\"off\""),
            (MotionChoice::On, "\"on\""),
            (MotionChoice::System, "\"system\""),
        ] {
            let encoded = serde_json::to_string(&choice).expect("serialize MotionChoice");
            assert_eq!(encoded, wire);
            let decoded: MotionChoice = serde_json::from_str(&encoded).expect("deserialize MotionChoice");
            assert_eq!(decoded, choice);
            assert_eq!(format!("\"{}\"", choice.as_str()), wire);
        }

        let settings: Settings = serde_json::from_str("{}").expect("default settings deserialize");
        assert_eq!(settings.motion, MotionChoice::System);
    }

    #[test]
    fn effective_motion_respects_env_no_animation_override() {
        let _lock = ENV_LOCK.lock();
        let on = Settings {
            motion: MotionChoice::On,
            ..Settings::default()
        };
        let system = Settings::default();

        {
            let _unset = EnvGuard::set("VIBEVALLEY_NO_ANIMATION", None);
            assert!(!env_no_animation());
            assert_eq!(on.effective_motion(), MotionChoice::On);
            assert_eq!(system.effective_motion(), MotionChoice::System);
        }
        {
            let _zero = EnvGuard::set("VIBEVALLEY_NO_ANIMATION", Some("0"));
            assert!(!env_no_animation());
            assert_eq!(on.effective_motion(), MotionChoice::On);
        }
        {
            let _one = EnvGuard::set("VIBEVALLEY_NO_ANIMATION", Some("1"));
            assert!(env_no_animation());
            assert_eq!(on.effective_motion(), MotionChoice::Off);
            assert_eq!(system.effective_motion(), MotionChoice::Off);
        }
        {
            let _true = EnvGuard::set("VIBEVALLEY_NO_ANIMATION", Some("true"));
            assert!(env_no_animation());
            assert_eq!(on.effective_motion(), MotionChoice::Off);
        }
    }

    #[test]
    fn boot_prefs_roundtrip_and_fallback_on_missing_or_corrupt() {
        let dir = tempfile::tempdir().unwrap();
        let db_path = dir.path().join("workspace.db");
        assert_eq!(load_boot_settings(&db_path), Settings::default());

        let custom = Settings {
            theme: ThemeChoice::Dark,
            motion: MotionChoice::Off,
            last_route: Some("/code".into()),
            sidebar_width: 312.0,
            ..Settings::default()
        };
        save_boot_settings(&db_path, &custom);
        assert_eq!(load_boot_settings(&db_path), custom);

        std::fs::write(boot_prefs_path(&db_path), "{not valid json").unwrap();
        assert_eq!(load_boot_settings(&db_path), Settings::default());
    }
}
