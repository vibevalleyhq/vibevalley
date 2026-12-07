//! Core domain & simulation types for the 2:1 isometric pixel-art courtyard world.

use serde::{Deserialize, Serialize};

use crate::render::sprites::ChibiColors;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum TimeOfDay {
    Dawn,
    #[default]
    Noon,
    Dusk,
    Night,
}

impl TimeOfDay {
    #[inline]
    pub const fn index(self) -> usize {
        match self {
            Self::Dawn => 0,
            Self::Noon => 1,
            Self::Dusk => 2,
            Self::Night => 3,
        }
    }

    pub const fn as_str(self) -> &'static str {
        match self {
            Self::Dawn => "dawn",
            Self::Noon => "noon",
            Self::Dusk => "dusk",
            Self::Night => "night",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum CameraPreset {
    #[default]
    Overview,
    Village,
    Town,
}

impl CameraPreset {
    pub const fn pan_and_zoom(self) -> (f32, f32, f32) {
        match self {
            Self::Overview => (0.0, 0.0, 1.0),
            Self::Village => (34.0, -20.0, 1.32),
            Self::Town => (-12.0, 26.0, 1.32),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub enum PlotStage {
    #[default]
    Empty,
    Seeding,
    Growing,
    Flowering,
    Waiting,
    Weedy,
    Broken,
    Harvested,
    Locked,
}

impl PlotStage {
    pub const fn badge(self) -> (&'static str, &'static str, bool) {
        match self {
            Self::Waiting => ("!", "ochre", true),
            Self::Broken => ("!", "vermilion", true),
            Self::Weedy => ("~", "ochre", false),
            Self::Flowering => ("*", "ochre", true),
            Self::Harvested => ("✓", "water", false),
            Self::Growing | Self::Seeding => ("·", "water", false),
            Self::Empty | Self::Locked => ("", "water", false),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum DioramaHit {
    Plot { index: usize, stage: PlotStage, title: String },
    Building { id: String, label: String, opens: String },
    Helper { id: String, name: String },
    Prop { id: String, label: String },
    Ground,
}

#[derive(Debug, Clone, PartialEq)]
pub struct PropInstance {
    pub id: String,
    pub asset: String,
    pub u: f32,
    pub v: f32,
}

#[derive(Debug, Clone)]
pub struct PlotBed {
    pub index: usize,
    pub u: f32,
    pub v: f32,
    pub du: f32,
    pub dv: f32,
    pub h: f32,
    pub stage: PlotStage,
    pub title: String,
    pub harvest_count: u32,
}

#[derive(Debug, Clone)]
pub struct BuildingSpec {
    pub id: &'static str,
    pub label: &'static str,
    pub opens: &'static str,
    pub u: f32,
    pub v: f32,
    pub du: f32,
    pub dv: f32,
    pub h: f32,
}

pub const BUILDINGS: &[BuildingSpec] = &[
    BuildingSpec {
        id: "b_study",
        label: "书屋 · 统筹",
        opens: "study",
        u: 0.7,
        v: 0.65,
        du: 3.1,
        dv: 2.6,
        h: 10.0,
    },
    BuildingSpec {
        id: "b_workshop",
        label: "工坊 · 电台",
        opens: "workshop",
        u: 7.0,
        v: 0.65,
        du: 3.0,
        dv: 2.6,
        h: 10.0,
    },
    BuildingSpec {
        id: "b_canal",
        label: "石拱桥 · 荷塘",
        opens: "canal",
        u: 7.2,
        v: 5.2,
        du: 3.8,
        dv: 5.0,
        h: 2.5,
    },
];

#[derive(Debug, Clone)]
pub struct HelperActor {
    pub id: String,
    pub name: String,
    pub role: String,
    pub home_plot: Option<usize>,
    pub default_spot: String,
    pub u: f32,
    pub v: f32,
    pub h: f32,
    pub waypoints: Vec<(f32, f32, f32)>,
    pub wp_index: usize,
    pub dir_x: i32,
    pub phase: f32,
    pub wait_timer: f32,
    pub working: bool,
    pub speed: f32,
    pub has_hat: bool,
    pub colors: ChibiColors,
}

/// Curated chibi teammate outfits cycled deterministically across real VibeValley agents.
pub const CHIBI_SWATCHES: &[ChibiColors] = &[
    ChibiColors {
        coat: 0x2c4278,
        coat_hi: 0x4868ad,
        accent: 0xf2c258,
        pants: 0x1b2130,
        skin: 0xeeb996,
        skin_hi: 0xfad8bc,
        hair: 0x18151d,
        hair_hi: 0x3b3346,
    },
    ChibiColors {
        coat: 0xb25138,
        coat_hi: 0xd97a5a,
        accent: 0x4a2c18,
        pants: 0x262c3a,
        skin: 0xeeb996,
        skin_hi: 0xfad8bc,
        hair: 0x1c1518,
        hair_hi: 0x45353a,
    },
    ChibiColors {
        coat: 0x25686d,
        coat_hi: 0x44969a,
        accent: 0xdfae4c,
        pants: 0x1c232e,
        skin: 0xeeb996,
        skin_hi: 0xfad8bc,
        hair: 0x1c1c24,
        hair_hi: 0x424658,
    },
    ChibiColors {
        coat: 0xc29332,
        coat_hi: 0xe6be5c,
        accent: 0x613a1c,
        pants: 0x282d3a,
        skin: 0xeeb996,
        skin_hi: 0xfad8bc,
        hair: 0x231a18,
        hair_hi: 0x523c36,
    },
];
