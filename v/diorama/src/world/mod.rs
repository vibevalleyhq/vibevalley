mod domain_sync;
mod editor;
mod history;
mod layout;
mod presets;
mod serialize;
mod simulation;
mod types;

#[cfg(test)]
mod tests;

pub use types::{
    BuildingState, DioramaHit, EditorCursor, EntityKind, HelperAnimSummary, HelperState, PlotStage, PlotState, PropState, SelectedTransform, TimeOfDay,
    building_display_info, helper_display_info, is_cutaway_building, prop_display_label,
};

use std::collections::BTreeMap;

use crate::asset::SceneSpec;
use crate::camera::CameraRig;
use crate::foley::SoundKind;
use crate::nav::NavGraph;
use crate::spring::FlapSpring;
use v_pixel::{FxSystem, WeatherKind};

use types::{AtlasSnapshot, EditAction};

pub struct DioramaWorld {
    pub plots: Vec<PlotState>,
    pub buildings: Vec<BuildingState>,
    pub props: Vec<PropState>,
    pub helpers: Vec<HelperState>,
    pub camera: CameraRig,
    pub time_of_day: TimeOfDay,
    pub prev_tod: TimeOfDay,
    pub tod_blend: f32,
    pub weather: WeatherKind,
    pub prev_weather: WeatherKind,
    pub weather_blend: f32,
    pub timelapse: bool,
    pub timelapse_clock: f32,
    pub fx: FxSystem,
    pub cat_pet_timer: f32,
    pub hovered: Option<DioramaHit>,
    pub selected: Option<DioramaHit>,
    pub editor_cursor: Option<EditorCursor>,
    pub elapsed: f32,
    pub pending_sounds: Vec<SoundKind>,
    pub ground_size: f32,
    pub active_preset: String,
    pub roof_cutaway_open: bool,
    pub roof_cutaway_spring: FlapSpring,
    pub show_routes: bool,
    pub nav: NavGraph,
    pub harvest_count: u32,
    pub focused_building: Option<String>,
    base_scene: SceneSpec,
    undo_stack: Vec<EditAction>,
    redo_stack: Vec<EditAction>,
    atlas_cache: BTreeMap<String, AtlasSnapshot>,
    next_dynamic_seq: u32,
}
