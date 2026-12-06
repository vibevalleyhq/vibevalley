//! Domain-agnostic pure-Rust 2:1 isometric deferred-2D pixel-art rendering engine.
//!
//! Zero external dependencies: provides multi-channel pixel G-buffers (`PixelBuf`),
//! deterministic noise & contact-AO baking, 2:1 isometric projection & prism/roof rasterizers,
//! Bayer-dithered sky/cloud backdrops, coherent traveling wind waves, and an allocation-free
//! deferred 2D lighting + bloom + ACES filmic grading + nearest-neighbor `BGRA8` upscaler.

pub mod fx;
pub mod gbuf;
pub mod iso;
pub mod lighting;
pub mod sky;
pub mod weather;
pub mod wind;

pub use fx::{CameraTrauma, EmoteKind, FxSystem};
pub use gbuf::{Brush, MAT_DEFAULT, MAT_FOLIAGE, MAT_ROOF, MAT_UNLIT, MAT_WATER, N_LEFT, N_RIGHT, N_ROOF_L, N_ROOF_R, N_TOP, PixelBuf, hash2, value_noise};
pub use iso::{IsoProj, SideStyle, TILE_H, TILE_W, TopStyle, draw_diamond_outline, iso_depth, paint_hip_roof, paint_iso_box, paint_iso_top};
pub use lighting::{AtmosphereConfig, BAYER_4X4, LightingScratch, MoodLight, PointLight, filmic_tonemap, shade_and_upscale_bgra};
pub use sky::{SkyPalette, paint_dynamic_sky, paint_sky_backdrop};
pub use weather::{WeatherBlend, WeatherKind, draw_weather_overlay};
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
            rain_wetness: 0.0,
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

    #[test]
    fn fx_system_spawns_steps_renders_and_settles_cleanly() {
        let mut fx = FxSystem::new();
        assert!(!fx.is_active());
        fx.spawn_burst(5.0, 5.0, 6.0, 4.0, 8, &[0xffd252, 0xfff8d0], 1.5, 28.0, true, 42);
        fx.spawn_emote(5.0, 5.0, 8.0, EmoteKind::Heart);
        fx.spawn_ripple(12.0, 10.0, 2.6, 12.0, 0xa6dce4);
        fx.trauma.add(0.45);
        assert!(fx.is_active());

        let mut pb = PixelBuf::new(96, 64);
        let proj = IsoProj::new(96, 64, 48.0, 16.0, 14.0, 0.5);
        fx.step(0.05);
        fx.render(&mut pb, &proj);
        assert!(pb.albedo.iter().any(|&c| c != 0));

        for _ in 0..40 {
            fx.step(0.05);
        }
        assert!(!fx.is_active(), "all transient VFX and trauma must expire cleanly");
    }

    #[test]
    fn weather_cycles_and_renders_blossom_and_rain_without_panicking() {
        let mut w = WeatherKind::Clear;
        w = w.next();
        assert_eq!(w, WeatherKind::Blossom);
        w = w.next();
        assert_eq!(w, WeatherKind::Rain);
        assert_eq!(w.wetness(), 1.0);
        assert_eq!(w.next(), WeatherKind::Clear);

        let proj = IsoProj::new(120, 80, 60.0, 18.0, 14.0, 0.5);
        for (from, to) in [(WeatherKind::Clear, WeatherKind::Blossom), (WeatherKind::Blossom, WeatherKind::Rain)] {
            let mid = WeatherKind::blend_weights(from, to, 0.5);
            assert!(mid.blossom > 0.0 || mid.rain > 0.0);
            let mut pb = PixelBuf::new(120, 80);
            draw_weather_overlay(&mut pb, &proj, mid, 2.3, false, 20.0, 17.5);
            assert!(pb.albedo.iter().any(|&c| c != 0));
        }
    }

    #[test]
    fn dynamic_sky_crossfades_and_darkens_with_rain_overcast() {
        let day = SkyPalette {
            sky_tones: &[0x588ec0, 0x98c6e2, 0xf8f8ee],
            cloud_tones: [0xa6c7dc, 0xc9dfeb, 0xe8f1f0, 0xfafaf2],
            disc_fx: 0.85,
            disc_fy: 0.14,
            disc_r: 6,
            disc_col: 0xfffbe0,
            crescent_moon: false,
            star_density: 0.0,
        };
        let night = SkyPalette {
            sky_tones: &[0x0a1020, 0x1a2a4a, 0x41648a],
            cloud_tones: [0x1a2946, 0x263c5e, 0x38547a, 0x56769c],
            disc_fx: 0.85,
            disc_fy: 0.14,
            disc_r: 6,
            disc_col: 0xe8f2ff,
            crescent_moon: true,
            star_density: 0.002,
        };
        let mut clear_sky = PixelBuf::new(64, 48);
        paint_dynamic_sky(&mut clear_sky, &day, &night, 0.5, 0.0, 1.0);
        let mut storm_sky = PixelBuf::new(64, 48);
        paint_dynamic_sky(&mut storm_sky, &day, &night, 0.5, 1.0, 1.0);
        assert_ne!(clear_sky.albedo, storm_sky.albedo, "rain overcast must visibly shift sky & clouds");
    }
}
