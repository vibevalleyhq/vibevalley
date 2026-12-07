//! `v-pixel`: Pure-Rust procedural 2:1 isometric Pixelcore courtyard engine.
//!
//! Zero `wgpu`, zero external binary assets, zero async runtime dependencies:
//! - [`render`]: `480×270` deferred 2D G-buffer, Oklab Bayer-4×4 palette snap, directional cast shadows,
//!   warm point lights, emissive bloom, and crisp nearest-neighbor BGRA upscaling.
//! - [`world`]: Dynamic isometric farm plot tiling (6..24 beds), chibi teammate pathfinding,
//!   exact 2:1 pointer hit-testing, and viewport `ScreenAnchor` projection.
//! - [`foley`]: Cozy 16-bit procedural WAV SFX via `v-audio`.

pub mod domain;
pub mod error;
pub mod foley;
pub mod render;
pub mod world;

pub use domain::{DecorationSync, HelperTaskSync, PlayerIntent, PlotActionOutcome, PlotTicketSync, ScreenAnchor, YardSnapshotSync};
pub use error::DioramaError;
pub use foley::{SoundKind, synthesize_wav};
pub use render::gbuf::{ART_H, ART_W};
pub use render::{FrameStats, PixelRenderer, art_to_viewport_norm, render_opening_bgra, viewport_norm_to_art};
pub use world::{CameraPreset, DioramaHit, DioramaWorld, MAX_PLOT_BEDS, PlotStage, TimeOfDay};

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn renders_all_four_moods_deterministically_and_reuses_static_cache() {
        let mut world = DioramaWorld::new_demo();
        let mut renderer = PixelRenderer::new();
        let mut bgra = Vec::new();

        for tod in [TimeOfDay::Dawn, TimeOfDay::Noon, TimeOfDay::Dusk, TimeOfDay::Night] {
            world.set_time_of_day(tod, true);
            world.sim_time = 1.5;
            let stats1 = renderer.render_bgra(&world, 960, 540, &mut bgra).expect("render first frame");
            assert_eq!(bgra.len(), 960 * 540 * 4);
            assert!(!stats1.static_cached);
            assert!(!stats1.skipped_redundant);

            // Identical frame hits redundant frame skip.
            let stats_dup = renderer.render_bgra(&world, 960, 540, &mut bgra).expect("render redundant frame");
            assert!(stats_dup.skipped_redundant);

            // Advancing simulation time reuses static baked GBuffer.
            world.step(0.05, true);
            let stats2 = renderer.render_bgra(&world, 960, 540, &mut bgra).expect("render animated frame");
            assert!(stats2.static_cached);
            assert!(!stats2.skipped_redundant);
        }
        assert!(renderer.skipped_redundant_frames() >= 4);
    }

    #[test]
    fn opening_splash_bgra_renders_crisp_frame_without_disk_assets() {
        let bytes = render_opening_bgra(TimeOfDay::Night, 960, 540).expect("render opening splash");
        assert_eq!(bytes.len(), 960 * 540 * 4);
        assert!(bytes.iter().any(|&b| b != 0 && b != 255), "rendered frame must contain non-blank pixel art");
    }

    #[test]
    fn isometric_pick_and_interact_plot_transitions_flowering_to_harvested() {
        let mut world = DioramaWorld::new_demo();
        let plot = &world.plots[1];
        assert_eq!(plot.stage, PlotStage::Flowering);
        let (ax, ay) = render::iso::iso_f(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 6.0);
        let (nx, ny) = art_to_viewport_norm(ax, ay, 960.0, 540.0, 0.0, 0.0, 1.0);
        let hit = world.pick(nx, ny, 960.0, 540.0);
        assert!(matches!(hit, DioramaHit::Plot { index: 1, .. }), "expected plot 1 hit, got {hit:?}");

        let outcome = world.interact_plot(1).expect("interact flowering plot");
        assert_eq!(outcome.prev_stage, PlotStage::Flowering);
        assert_eq!(outcome.next_stage, PlotStage::Harvested);
        assert_eq!(outcome.harvest_delta, 1);
        assert_eq!(outcome.sound, SoundKind::HarvestChime);
    }

    #[test]
    fn dynamic_plot_grid_scales_cleanly_up_to_24_beds() {
        let mut world = DioramaWorld::new();
        let plots: Vec<PlotTicketSync> = (0..18)
            .map(|index| PlotTicketSync {
                index,
                stage: PlotStage::Growing,
                title: format!("#{} task", 500 + index),
                locked: None,
                pos: None,
                size: None,
            })
            .collect();
        world.apply_domain_sync(&YardSnapshotSync {
            plots,
            helpers: Vec::new(),
            decorations: Vec::new(),
            time_of_day: Some(TimeOfDay::Dusk),
        });
        assert_eq!(world.plots.len(), 18);
        assert_eq!(world.time_of_day, TimeOfDay::Dusk);
        let anchors = world.project_anchors(960.0, 540.0);
        assert_eq!(anchors.len(), 18);
    }

    #[test]
    fn optional_dump_mood_previews_when_env_set() {
        let Ok(out_dir) = std::env::var("V_DIORAMA_DUMP_DIR") else {
            return;
        };
        std::fs::create_dir_all(&out_dir).expect("create dump dir");
        let mut world = DioramaWorld::new_demo();
        let mut renderer = PixelRenderer::new();
        for tod in [TimeOfDay::Dawn, TimeOfDay::Noon, TimeOfDay::Dusk, TimeOfDay::Night] {
            world.set_time_of_day(tod, true);
            world.sim_time = 2.4;
            let rgb = renderer.render_art_rgb(&world);
            // 2x nearest-neighbor upscale to 960x540 for crystal-clear visual inspection.
            let mut big = vec![0u8; (ART_W * 2) * (ART_H * 2) * 3];
            for y in 0..ART_H {
                for x in 0..ART_W {
                    let si = (y * ART_W + x) * 3;
                    for dy in 0..2 {
                        for dx in 0..2 {
                            let di = ((y * 2 + dy) * (ART_W * 2) + (x * 2 + dx)) * 3;
                            big[di..di + 3].copy_from_slice(&rgb[si..si + 3]);
                        }
                    }
                }
            }
            let img = image::RgbImage::from_raw((ART_W * 2) as u32, (ART_H * 2) as u32, big).expect("rgb image");
            let path = format!("{out_dir}/pixel-{}.png", tod.as_str());
            img.save(&path).expect("save preview png");
        }
    }
}
