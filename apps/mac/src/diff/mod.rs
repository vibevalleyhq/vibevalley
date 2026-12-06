//! The diff view, painted by GPUI: unified or side by side, word emphasis
//! from `DiffLine::emphasis`, and per-hunk stage / unstage / discard.

mod model;
mod render;
mod view;

pub use model::{DiffViewOptions, Mode};
pub use view::{DiffChanged, DiffView};
