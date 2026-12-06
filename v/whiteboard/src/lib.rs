#![forbid(unsafe_code)]
//! Domain-agnostic pure-Rust collaborative infinite whiteboard engine (`v-whiteboard`).
//!
//! With `default-features = false`, exposes the zero-UI scene model ([`engine::model`]),
//! live collaborator presence ([`engine::presence`]), and canonical wire codec ([`engine::codec`]).
//! With the default `paint` feature enabled, additionally exposes spatial indexing, snapping,
//! hit testing, ink outlines, interaction state machine, templates, stickers, SVG/JSON Canvas
//! export, and GPUI/`nsh` + `v-gfx` rendering.

#[cfg(feature = "paint")]
macro_rules! mirror_enum {
    (
        $vis:vis fn $name:ident($src:ty) -> $dst:ty { $($variant:ident),+ $(,)? }
    ) => {
        $vis fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
            }
        }
    };
    (
        $vis:vis fn $name:ident($src:ty) -> $dst:ty { $($variant:ident),+ $(,)? }
        extra { $($pat:pat => $expr:expr),+ $(,)? }
    ) => {
        $vis fn $name(value: $src) -> $dst {
            match value {
                $(<$src>::$variant => <$dst>::$variant,)+
                $($pat => $expr,)+
            }
        }
    };
}
#[cfg(feature = "paint")]
pub(crate) use mirror_enum;

pub mod engine;

#[cfg(feature = "paint")]
pub use engine::stickers::{clear_sticker_cache, sticker_cache_stats};
