//! Curated atmospheric moods (`Dawn`, `Noon`, `Dusk`, `Night`) for the floating Jiangnan pixel diorama.

use crate::world::TimeOfDay;

use super::palette::{PaletteLut, build_mood_palette_colors, hex_to_linear};

#[derive(Debug, Clone)]
pub struct MoodConfig {
    pub sky: Vec<u32>,
    pub cloud_tones: [u32; 4],
    pub sea_tones: [u32; 4],
    pub haze: [f32; 3],
    pub sun_azimuth_deg: f32,
    pub sun_elevation_deg: f32,
    pub sun_color: [f32; 3],
    pub sun_intensity: f32,
    pub ambient_near: [f32; 3],
    pub ambient_far: [f32; 3],
    pub gi_sky: [f32; 3],
    pub lamps_on: bool,
    pub lamp_mul: f32,
    pub stars: f32,
    pub fireflies: f32,
    pub disc: (i32, i32, i32, u32),
    pub lit_clamp: f32,
    pub exposure: f32,
    pub bloom_intensity: f32,
    pub cloud_light_dir: f32,
    pub crescent_moon: bool,
}

impl MoodConfig {
    pub fn for_time(tod: TimeOfDay) -> Self {
        match tod {
            TimeOfDay::Dawn => Self {
                sky: vec![0x333f63, 0x57638a, 0x8a819e, 0xc69998, 0xebb898, 0xfcdcb2, 0xfff0ce],
                cloud_tones: [0x6e6a88, 0xac8a8c, 0xe4b292, 0xffe6bc],
                sea_tones: [0x6e6985, 0x9c828c, 0xd4a492, 0xf8d8b2],
                haze: hex_to_linear(0xe6baa2),
                sun_azimuth_deg: 34.0,
                sun_elevation_deg: 26.0,
                sun_color: hex_to_linear(0xffd09c),
                sun_intensity: 1.24,
                ambient_near: [0.24, 0.21, 0.28],
                ambient_far: [0.28, 0.25, 0.32],
                gi_sky: [0.20, 0.18, 0.24],
                lamps_on: true,
                lamp_mul: 0.85,
                stars: 0.14,
                fireflies: 0.45,
                disc: (66, 36, 9, 0xffe8b4),
                lit_clamp: 0.98,
                exposure: 1.04,
                bloom_intensity: 0.68,
                cloud_light_dir: -1.0,
                crescent_moon: false,
            },
            TimeOfDay::Noon => Self {
                sky: vec![0x588ec0, 0x76acd4, 0x98c6e2, 0xbcdced, 0xd8ebe9, 0xedf4ec, 0xf8f8ee],
                cloud_tones: [0xa6c7dc, 0xc9dfeb, 0xe8f1f0, 0xfafaf2],
                sea_tones: [0x9bc0d6, 0xbad6e4, 0xdcebf0, 0xf6f8f0],
                haze: hex_to_linear(0xcce2e8),
                sun_azimuth_deg: 132.0,
                sun_elevation_deg: 42.0,
                sun_color: hex_to_linear(0xfff4d8),
                sun_intensity: 1.40,
                ambient_near: [0.38, 0.39, 0.38],
                ambient_far: [0.40, 0.42, 0.42],
                gi_sky: [0.24, 0.27, 0.30],
                lamps_on: false,
                lamp_mul: 0.12,
                stars: 0.0,
                fireflies: 0.0,
                disc: (418, 30, 8, 0xfffbe0),
                lit_clamp: 1.08,
                exposure: 1.03,
                bloom_intensity: 0.42,
                cloud_light_dir: 1.0,
                crescent_moon: false,
            },
            TimeOfDay::Dusk => Self {
                sky: vec![0x222242, 0x3e325c, 0x6b4266, 0xa8585e, 0xdc7b58, 0xf5ab6c, 0xfdd896],
                cloud_tones: [0x583654, 0x92505c, 0xda7e5c, 0xfac888],
                sea_tones: [0x4c2d4b, 0x7b4456, 0xb8665a, 0xe8a472],
                haze: hex_to_linear(0xc48272),
                sun_azimuth_deg: 162.0,
                sun_elevation_deg: 18.0,
                sun_color: hex_to_linear(0xffa668),
                sun_intensity: 1.28,
                ambient_near: [0.18, 0.15, 0.24],
                ambient_far: [0.22, 0.18, 0.26],
                gi_sky: [0.16, 0.13, 0.20],
                lamps_on: true,
                lamp_mul: 1.22,
                stars: 0.32,
                fireflies: 0.95,
                disc: (414, 48, 10, 0xffcc7e),
                lit_clamp: 0.92,
                exposure: 1.06,
                bloom_intensity: 0.78,
                cloud_light_dir: 1.0,
                crescent_moon: false,
            },
            TimeOfDay::Night => Self {
                sky: vec![0x0a1020, 0x111c34, 0x1a2a4a, 0x243a60, 0x314e74, 0x41648a],
                cloud_tones: [0x1a2946, 0x263c5e, 0x38547a, 0x56769c],
                sea_tones: [0x111c34, 0x1a2c4c, 0x243b62, 0x365582],
                haze: hex_to_linear(0x243b5a),
                sun_azimuth_deg: 145.0,
                sun_elevation_deg: 46.0,
                sun_color: hex_to_linear(0x8cb8ec),
                sun_intensity: 0.56,
                ambient_near: [0.11, 0.14, 0.23],
                ambient_far: [0.13, 0.17, 0.26],
                gi_sky: [0.09, 0.12, 0.20],
                lamps_on: true,
                lamp_mul: 1.50,
                stars: 1.0,
                fireflies: 1.50,
                disc: (406, 34, 8, 0xe8f2ff),
                lit_clamp: 0.84,
                exposure: 1.08,
                bloom_intensity: 0.95,
                cloud_light_dir: 1.0,
                crescent_moon: true,
            },
        }
    }

    pub fn sun_hex(tod: TimeOfDay) -> u32 {
        match tod {
            TimeOfDay::Dawn => 0xffd09c,
            TimeOfDay::Noon => 0xfff4d8,
            TimeOfDay::Dusk => 0xffa668,
            TimeOfDay::Night => 0x8cb8ec,
        }
    }

    pub fn build_palette_lut(&self, tod: TimeOfDay) -> PaletteLut {
        let colors = build_mood_palette_colors(self, Self::sun_hex(tod));
        PaletteLut::build(&colors)
    }
}
