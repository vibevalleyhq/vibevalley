//! Isometric pixel courtyard simulation state, dynamic plot layout, and hit-testing.

pub mod sim;
pub mod types;

pub use sim::{DioramaWorld, MAX_PLOT_BEDS};
pub use types::{BUILDINGS, BuildingSpec, CHIBI_SWATCHES, CameraPreset, DioramaHit, HelperActor, PlotBed, PlotStage, PropInstance, TimeOfDay};
