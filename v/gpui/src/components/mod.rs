//! Tier 1 — Pure base GPUI components (theme palette, vector icons, tooltips,
//! buttons, popovers, badges/avatars, and locale/i18n hooks).

pub mod badge;
pub mod button;
pub mod icon;
pub mod palette;
pub mod popover;
pub mod strings;
pub mod tooltip;

pub use badge::{avatar_chip, pill_badge, status_dot};
pub use button::{CompactIconTone, action_button_div, compact_icon_button, icon_button, icon_button_danger, icon_caret_button, icon_toggle_button};
pub use icon::gpui_icon;
pub use palette::{ThemeConfig, ThemeGlobal, ThemePalette, rgb_to_hsla, transparent};
pub use popover::{floating_card, floating_pill, menu_divider, menu_row, pill_divider, popover_surface};
pub use tooltip::{TOOLTIP_SHOW_DELAY, TooltipView, gpui_tooltip};
