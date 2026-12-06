//! Domain-agnostic pure-Rust 2:1 isometric deferred-2D pixel-art rendering engine.
//!
//! Zero external dependencies: provides multi-channel pixel G-buffers (`PixelBuf`),
//! deterministic noise & contact-AO baking, 2:1 isometric projection & prism/roof rasterizers,
//! Bayer-dithered sky/cloud backdrops, coherent traveling wind waves, and an allocation-free
//! deferred 2D lighting + bloom + ACES filmic grading + nearest-neighbor `BGRA8` upscaler.

pub mod gbuf;
pub mod iso;
pub mod lighting;
pub mod sky;
pub mod wind;

pub use gbuf::{Brush, MAT_DEFAULT, MAT_FOLIAGE, MAT_ROOF, MAT_UNLIT, MAT_WATER, N_LEFT, N_RIGHT, N_ROOF_L, N_ROOF_R, N_TOP, PixelBuf, hash2, value_noise};
pub use iso::{IsoProj, SideStyle, TILE_H, TILE_W, TopStyle, draw_diamond_outline, iso_depth, paint_hip_roof, paint_iso_box, paint_iso_top};
pub use lighting::{AtmosphereConfig, BAYER_4X4, LightingScratch, MoodLight, PointLight, filmic_tonemap, shade_and_upscale_bgra};
pub use sky::{SkyPalette, paint_sky_backdrop};
pub use wind::wind_gust;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn iso_projection_roundtrips_at_any_elevation() {
        let proj = IsoProj::new(640, 360, 320.0, 90.0, TILE_W, 1.0);
        for &(u, v, h) in &[(0.0_f32, 0.0_f32, 0.0_f32), (5.5, 8.25, 4.0), (14.2, 3.7, 10.0)] {
            let (sx, sy) = proj.iso(u, v, h);
            let (ru, rv) = proj.screen_to_iso(sx as f32, sy as f32, h);
            assert!((ru - u).abs() < 0.08 && (rv - v).abs() < 0.08, "({u},{v}) -> ({ru},{rv})");
        }
    }

    #[test]
    fn gbuf_bake_occlusion_and_allocation_free_lighting_pipeline() {
        let mut pb = PixelBuf::new(64, 48);
        let proj = IsoProj::new(64, 48, 32.0, 12.0, 14.0, 0.5);
        let ramp = [0x223344, 0x334455, 0x556677, 0x778899, 0x99aabb];
        paint_iso_box(
            &mut pb,
            &proj,
            0.5,
            0.5,
            2.0,
            2.0,
            0.0,
            8.0,
            Some(&ramp),
            &ramp,
            TopStyle::Stone,
            SideStyle::Block,
            176,
            MAT_DEFAULT,
            7,
            0.0,
        );
        pb.bake_occlusion();
        assert!(pb.albedo.iter().any(|&c| c != 0));

        let mut scratch = LightingScratch::default();
        let mut out = Vec::new();
        let atmo = AtmosphereConfig {
            mood: MoodLight::daylight(),
            god_ray_strength: 0.08,
            god_ray_color: [1.0, 0.85, 0.6],
            god_ray_from_left: true,
            cloud_shadow_strength: 0.06,
            elapsed: 1.5,
        };
        let lights = [PointLight {
            x: 32.0,
            y: 24.0,
            radius: 20.0,
            intensity: 0.6,
            color: [1.0, 0.78, 0.42],
        }];
        shade_and_upscale_bgra(&pb, &atmo, &lights, &mut scratch, 128, 96, &mut out);
        assert_eq!(out.len(), 128 * 96 * 4);
        assert!(out.chunks_exact(4).any(|px| px[0] > 0 || px[1] > 0 || px[2] > 0));
        assert!(scratch.estimated_bytes() > 0);
        scratch.release();
        assert_eq!(scratch.estimated_bytes(), 0);
    }

    #[test]
    fn filmic_tonemap_is_monotonic_and_bounded() {
        let a = filmic_tonemap(0.2);
        let b = filmic_tonemap(0.8);
        let c = filmic_tonemap(2.5);
        assert!(a < b && b < c && c <= 1.0 && a >= 0.0);
    }
}
