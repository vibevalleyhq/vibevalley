//! Live 3D Papertrails diorama view.

pub mod phone;
pub mod scene;
pub mod view;

pub use vibevalley_core::farm_frame::{FarmSliceFrame as Frame, SessionExt};
pub use view::{DioramaEvent, DioramaView};
