//! Jiangnan courtyard material palettes, world-to-isometric mapping, camera framing,
//! and re-exports of the domain-agnostic [`v_pixel`] engine primitives.

pub use v_pixel::{
    AtmosphereConfig, Brush, IsoProj, LightingScratch, MAT_DEFAULT, MAT_FOLIAGE, MAT_ROOF, MAT_UNLIT, MAT_WATER, MoodLight, N_LEFT, N_RIGHT, N_ROOF_L,
    N_ROOF_R, N_TOP, PixelBuf, PointLight, SideStyle, SkyPalette, TILE_H, TILE_W, TopStyle, WeatherBlend, draw_diamond_outline, hash2, iso_depth,
    paint_dynamic_sky, paint_hip_roof, paint_iso_box, paint_iso_top, paint_sky_backdrop, shade_and_upscale_bgra, value_noise, wind_gust,
};

use crate::world::{DioramaWorld, TimeOfDay};

// ---- Curated 16-bit Jiangnan Material Ramps (unlit mid-tone, dark -> light, 5 steps)
pub const MEADOW: [u32; 5] = [0x21442c, 0x356b3a, 0x529047, 0x7cb458, 0xaed474];
pub const LEAF: [u32; 5] = [0x163226, 0x26543b, 0x3d7d4e, 0x62a861, 0x94cf7a];
pub const BAMBOO: [u32; 5] = [0x173a2b, 0x2a6642, 0x459254, 0x72bc68, 0xa8de84];
pub const BLOSSOM: [u32; 5] = [0x5e293d, 0x9e4c64, 0xd47d92, 0xf2b0be, 0xffdce4];
pub const STONE: [u32; 5] = [0x313640, 0x555d6a, 0x7f8894, 0xaab1ba, 0xd4d8dc];
pub const CLIFF: [u32; 5] = [0x1d1c22, 0x36343c, 0x545058, 0x787175, 0x9d9490];
pub const PATH: [u32; 5] = [0x4d3f30, 0x7b654b, 0xa88d6b, 0xcfb48e, 0xead6b6];
pub const SOIL: [u32; 5] = [0x26170e, 0x42291a, 0x613d26, 0x825537, 0xa4714d];
pub const SOIL_DR: [u32; 5] = [0x3a2614, 0x624322, 0x8f6638, 0xbc8c52, 0xdfb476];
pub const WATER: [u32; 5] = [0x123244, 0x1e5368, 0x327d90, 0x60afc0, 0xa6dce4];
pub const PLASTER: [u32; 5] = [0x5c5347, 0x938676, 0xc5b8a4, 0xe8decb, 0xfbf5e6];
pub const SLATE: [u32; 5] = [0x171e2d, 0x29364e, 0x415474, 0x657c9e, 0x98aecb];
pub const TIMBER: [u32; 5] = [0x2e1b10, 0x4f301b, 0x74492b, 0x9c673f, 0xc48b5c];
pub const CROP_G: [u32; 5] = [0x1e4422, 0x387832, 0x5ea641, 0x8ecf54, 0xc4ea78];
pub const CROP_AU: [u32; 5] = [0x543510, 0x8e611c, 0xc6902c, 0xecba44, 0xffe284];
pub const CRIMSON: [u32; 5] = [0x581820, 0x8c2630, 0xc44242, 0xe46b60, 0xf69c8e];
pub const IRON: [u32; 5] = [0x1c212a, 0x374050, 0x5d6a80, 0x8b99b0, 0xb8c4d6];
pub const WARM: [u32; 5] = [0x883f14, 0xd47626, 0xf8b448, 0xffe696, 0xfff9db];

/// Computes crisp 360p art dimensions matching viewport `aspect`.
pub fn art_dims_for_aspect(aspect: f32) -> (u32, u32) {
    IsoProj::art_dims_for_aspect(aspect, 360, 280, 800)
}

/// Computes crisp 2:1 isometric framing across the grand `20.0 × 17.5` Jiangnan water-town island,
/// smoothly tracking `DioramaWorld::camera` presets (`Village` / `Town` / `Overview`), pan, zoom, and focus flights.
pub fn iso_proj_from_world(world: &DioramaWorld, art_w: u32, art_h: u32) -> IsoProj {
    let vp = world.camera.view_params(1.0);
    let dist = vp.eye.sub(vp.target).len().max(5.5);
    let zoom = (16.8 / dist).clamp(0.74, 1.72);
    let tile_w = (TILE_W * zoom).max(18.0);
    let tile_h = tile_w * 0.5;
    let (focus_u, focus_v) = world_to_iso_uv(vp.target.x, vp.target.z);
    let origin_x = art_w as f32 * 0.50 - (focus_u - focus_v) * (tile_w * 0.5);
    let origin_y = art_h as f32 * 0.54 - (focus_u + focus_v) * (tile_h * 0.5) + 6.0 * zoom;
    IsoProj::new(art_w, art_h, origin_x, origin_y, tile_w, zoom)
}

/// Maps VibeValley `DioramaWorld` metric `(x, z)` coordinates (`x in -7.5..7.5`, `z in -6.5..5.5`)
/// cleanly onto our grand `20.0 × 17.5` Jiangnan water-town `(u, v)` space.
#[inline]
pub fn world_to_iso_uv(x: f32, z: f32) -> (f32, f32) {
    let u = ((x + 7.5) / 15.0 * 18.4 + 0.8).clamp(0.4, 19.6);
    let v = ((z + 6.5) / 12.0 * 15.8 + 0.8).clamp(0.4, 17.1);
    (u, v)
}

/// Computes ground elevation `h` on the `20.0 × 17.5` Jiangnan water-town island at `(u, v)`.
#[inline]
pub fn island_elevation(u: f32, v: f32) -> f32 {
    if (10.6..=13.4).contains(&u) {
        if (4.5..=6.2).contains(&v) || (11.7..=13.4).contains(&v) {
            let t = ((u - 10.6) / 2.8).clamp(0.0, 1.0);
            return 5.5 + (t * std::f32::consts::PI).sin() * 8.0;
        }
        return 2.5;
    }
    if (u < 10.6 && v < 6.6) || (u > 13.4 && v < 7.2) { 10.0 } else { 4.0 }
}

/// Returns the Jiangnan sky & cloud-sea palette for `tod`.
pub fn sky_for_tod(tod: TimeOfDay) -> SkyPalette<'static> {
    match tod {
        TimeOfDay::Dawn => SkyPalette {
            sky_tones: &[0x333f63, 0x57638a, 0x8a819e, 0xc69998, 0xebb898, 0xfcdcb2, 0xfff0ce],
            cloud_tones: [0x6e6a88, 0xac8a8c, 0xe4b292, 0xffe6bc],
            disc_fx: 0.14,
            disc_fy: 0.14,
            disc_r: 9,
            disc_col: 0xffe8b4,
            crescent_moon: false,
            star_density: 0.0004,
        },
        TimeOfDay::Noon => SkyPalette {
            sky_tones: &[0x588ec0, 0x76acd4, 0x98c6e2, 0xbcdced, 0xd8ebe9, 0xedf4ec, 0xf8f8ee],
            cloud_tones: [0xa6c7dc, 0xc9dfeb, 0xe8f1f0, 0xfafaf2],
            disc_fx: 0.87,
            disc_fy: 0.12,
            disc_r: 8,
            disc_col: 0xfffbe0,
            crescent_moon: false,
            star_density: 0.0,
        },
        TimeOfDay::Dusk => SkyPalette {
            sky_tones: &[0x222242, 0x3e325c, 0x6b4266, 0xa8585e, 0xdc7b58, 0xf5ab6c, 0xfdd896],
            cloud_tones: [0x583654, 0x92505c, 0xda7e5c, 0xfac888],
            disc_fx: 0.86,
            disc_fy: 0.18,
            disc_r: 10,
            disc_col: 0xffcc7e,
            crescent_moon: false,
            star_density: 0.0008,
        },
        TimeOfDay::Night => SkyPalette {
            sky_tones: &[0x0a1020, 0x111c34, 0x1a2a4a, 0x243a60, 0x314e74, 0x41648a],
            cloud_tones: [0x1a2946, 0x263c5e, 0x38547a, 0x56769c],
            disc_fx: 0.85,
            disc_fy: 0.13,
            disc_r: 8,
            disc_col: 0xe8f2ff,
            crescent_moon: true,
            star_density: 0.0024,
        },
    }
}
