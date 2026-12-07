//! Shared GPUI theme palette and process-wide `ThemeGlobal` read by all `v-gpui` components.

use gpui::{App, Global, Hsla, Rgba, SharedString, hsla};
use v_term::Rgb;
use v_vfs::HighlightKind;

pub fn transparent() -> Hsla {
    hsla(0.0, 0.0, 0.0, 0.0)
}

pub fn rgb_to_hsla(c: Rgb) -> Hsla {
    Rgba {
        r: c.0 as f32 / 255.0,
        g: c.1 as f32 / 255.0,
        b: c.2 as f32 / 255.0,
        a: 1.0,
    }
    .into()
}

/// Complete semantic color palette shared across GPUI chrome, diff, viewer, terminal, whiteboard, and Dolly views.
#[derive(Debug, Clone)]
pub struct ThemePalette {
    pub dark: bool,
    /// Pane background; equals the terminal background.
    pub bg: Hsla,
    /// Sidebars, tab bars, the rail.
    pub surface: Hsla,
    /// Popovers and modals.
    pub elevated: Hsla,
    pub border: Hsla,
    pub text: Hsla,
    pub muted: Hsla,
    pub faint: Hsla,
    pub accent: Hsla,
    pub on_accent: Hsla,
    pub hover: Hsla,
    pub selected: Hsla,
    pub danger: Hsla,
    pub warning: Hsla,
    pub success: Hsla,
    pub info: Hsla,
    pub added_bg: Hsla,
    pub removed_bg: Hsla,
    pub added_emphasis: Hsla,
    pub removed_emphasis: Hsla,
    pub match_bg: Hsla,
    pub syntax: [Hsla; 16],
    pub term: v_term::Theme,
}

impl ThemePalette {
    pub fn syntax(&self, kind: HighlightKind) -> Hsla {
        use HighlightKind::*;
        let index = match kind {
            Keyword => 0,
            Function => 1,
            Type => 2,
            Variable => 3,
            Property => 4,
            Constant => 5,
            String => 6,
            Number => 7,
            Comment => 8,
            Operator => 9,
            Punctuation => 10,
            Attribute => 11,
            Tag => 12,
            Heading => 13,
            Emphasis => 14,
            Link => 15,
        };
        self.syntax[index]
    }
}

/// Non-color typography and terminal behavior settings read by `v-gpui` views.
#[derive(Debug, Clone)]
pub struct ThemeConfig {
    pub mono_font: SharedString,
    pub terminal_font_size: f32,
    pub ui_font_size: f32,
    pub option_as_meta: bool,
    pub scrollback_lines: usize,
    pub cursor_blink: bool,
    pub motion_enabled: bool,
}

impl Default for ThemeConfig {
    fn default() -> Self {
        Self {
            mono_font: "Menlo".into(),
            terminal_font_size: 13.0,
            ui_font_size: 13.0,
            option_as_meta: true,
            scrollback_lines: 2_000,
            cursor_blink: true,
            motion_enabled: true,
        }
    }
}

/// Global GPUI theme state synchronized by the host shell whenever settings or appearance change.
#[derive(Debug, Clone)]
pub struct ThemeGlobal {
    pub colors: ThemePalette,
    pub config: ThemeConfig,
    /// Bumped on every theme/font change so cached shaped text knows to rebuild.
    pub epoch: u64,
}

impl Global for ThemeGlobal {}

impl ThemeGlobal {
    pub fn get(cx: &App) -> &Self {
        cx.global::<Self>()
    }

    pub fn try_get(cx: &App) -> Option<&Self> {
        cx.try_global::<Self>()
    }

    pub fn mono(&self) -> SharedString {
        self.config.mono_font.clone()
    }

    pub fn install(colors: ThemePalette, config: ThemeConfig, epoch: u64, cx: &mut App) {
        cx.set_global(Self { colors, config, epoch });
    }
}

#[cfg(test)]
impl ThemePalette {
    pub(crate) fn test_light() -> Self {
        let c = rgb_to_hsla(Rgb(0x20, 0x20, 0x20));
        let bg = rgb_to_hsla(Rgb(0xf7, 0xf5, 0xf0));
        Self {
            dark: false,
            bg,
            surface: bg,
            elevated: bg,
            border: c,
            text: c,
            muted: c,
            faint: c,
            accent: c,
            on_accent: bg,
            hover: c,
            selected: c,
            danger: c,
            warning: c,
            success: c,
            info: c,
            added_bg: c,
            removed_bg: c,
            added_emphasis: c,
            removed_emphasis: c,
            match_bg: c,
            syntax: [c; 16],
            term: v_term::Theme {
                foreground: Rgb(0x20, 0x20, 0x20),
                background: Rgb(0xf7, 0xf5, 0xf0),
                cursor: Rgb(0x20, 0x20, 0x20),
                selection: Rgb(0xc8, 0xd8, 0xf0),
                ansi: [Rgb(0x20, 0x20, 0x20); 16],
            },
        }
    }
}
