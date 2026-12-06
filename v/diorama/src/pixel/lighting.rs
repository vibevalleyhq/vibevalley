//! Jiangnan mood lighting presets and scene point-light collector, delegating shading & upscaling to [`v_pixel`].

use super::actors::{PixelHelper, PixelPlot};
use super::gbuf::{AtmosphereConfig, IsoProj, MoodLight, PointLight};
use super::iso_art::plot_iso_rect;
use crate::world::{PlotStage, TimeOfDay};
use v_pixel::WeatherBlend;

pub fn mood_for_tod(tod: TimeOfDay) -> MoodLight {
    match tod {
        TimeOfDay::Dawn => MoodLight {
            sun_dir: [0.76, -0.64],
            sun_color: [1.0, 0.78, 0.58],
            sun_intensity: 0.92,
            ambient: [0.34, 0.30, 0.40],
            lamp_mul: 0.85,
            exposure: 1.04,
            lit_clamp: 1.05,
        },
        TimeOfDay::Noon => MoodLight::daylight(),
        TimeOfDay::Dusk => MoodLight {
            sun_dir: [-0.82, -0.56],
            sun_color: [1.0, 0.62, 0.38],
            sun_intensity: 0.94,
            ambient: [0.28, 0.23, 0.35],
            lamp_mul: 1.18,
            exposure: 1.05,
            lit_clamp: 0.98,
        },
        TimeOfDay::Night => MoodLight {
            sun_dir: [-0.52, -0.85],
            sun_color: [0.54, 0.72, 0.95],
            sun_intensity: 0.44,
            ambient: [0.16, 0.21, 0.33],
            lamp_mul: 1.45,
            exposure: 1.08,
            lit_clamp: 0.92,
        },
    }
}

pub fn atmosphere_for_tod(prev_tod: TimeOfDay, tod: TimeOfDay, tod_blend: f32, weather: WeatherBlend, elapsed: f32) -> AtmosphereConfig {
    let mood = MoodLight::lerp(mood_for_tod(prev_tod), mood_for_tod(tod), tod_blend);
    let wet = weather.rain.clamp(0.0, 1.0);
    let clear_sky = (1.0 - wet).clamp(0.0, 1.0);
    let god_ray_for = |t: TimeOfDay| -> (f32, [f32; 3], bool) {
        match t {
            TimeOfDay::Dawn => (0.10, [1.0, 0.86, 0.64], true),
            TimeOfDay::Dusk => (0.12, [1.0, 0.68, 0.40], false),
            _ => (0.0, [1.0, 0.85, 0.65], false),
        }
    };
    let (gr0, gc0, fl0) = god_ray_for(prev_tod);
    let (gr1, gc1, fl1) = god_ray_for(tod);
    let e = tod_blend.clamp(0.0, 1.0);
    let god_ray_strength = (gr0 + (gr1 - gr0) * e) * clear_sky;
    let god_ray_color = [gc0[0] + (gc1[0] - gc0[0]) * e, gc0[1] + (gc1[1] - gc0[1]) * e, gc0[2] + (gc1[2] - gc0[2]) * e];
    let god_ray_from_left = if e < 0.5 && gr0 > 0.0 { fl0 } else { fl1 };

    let cloud_for = |t: TimeOfDay| -> f32 {
        match t {
            TimeOfDay::Noon => 0.09,
            TimeOfDay::Dawn => 0.05,
            _ => 0.0,
        }
    };
    let cloud_shadow_strength = (cloud_for(prev_tod) + (cloud_for(tod) - cloud_for(prev_tod)) * e) * clear_sky;

    AtmosphereConfig {
        mood,
        god_ray_strength,
        god_ray_color,
        god_ray_from_left,
        cloud_shadow_strength,
        rain_wetness: wet,
        elapsed,
    }
}

/// Collects soft warm courtyard lanterns, window glows, harvest glows, Rabbit Lead's moving lantern, and the crimson radio beacon.
#[allow(clippy::too_many_arguments)]
pub fn collect_scene_lights(
    proj: &IsoProj,
    prev_tod: TimeOfDay,
    tod: TimeOfDay,
    tod_blend: f32,
    rain_amount: f32,
    elapsed: f32,
    plots: &[PixelPlot],
    helpers: &[PixelHelper],
) -> Vec<PointLight> {
    let ml = MoodLight::lerp(mood_for_tod(prev_tod), mood_for_tod(tod), tod_blend);
    let mut lights = Vec::with_capacity(20);
    let warm = [1.0, 0.74, 0.40];
    let lm = ml.lamp_mul.max(rain_amount.clamp(0.0, 1.0) * 0.72);
    if lm > 0.05 {
        for (lu, lv, lh, rad, inten) in [
            (2.4_f32, 3.6_f32, 22.0_f32, 66.0_f32, 0.38 * lm),
            (6.4, 3.2, 22.0, 62.0, 0.36 * lm),
            (4.3, 6.0, 18.0, 64.0, 0.48 * lm),
            (8.6, 6.0, 18.0, 64.0, 0.48 * lm),
            (12.0, 6.0, 17.0, 70.0, 0.54 * lm),
            (12.0, 13.2, 17.0, 70.0, 0.54 * lm),
            (15.4, 3.4, 20.0, 66.0, 0.42 * lm),
            (15.4, 6.8, 20.0, 62.0, 0.40 * lm),
            (14.8, 9.8, 13.0, 62.0, 0.46 * lm),
            (16.3, 14.4, 18.0, 72.0, 0.54 * lm),
            (10.0, 11.4, 12.0, 56.0, 0.46 * lm),
            (12.1, 15.2, 6.0, 48.0, 0.44 * lm),
            (12.4, 9.3, 6.0, 46.0, 0.42 * lm),
        ] {
            let (lx, ly) = proj.iso(lu, lv, lh);
            lights.push(PointLight {
                x: lx as f32,
                y: ly as f32,
                radius: rad * proj.h_scale,
                intensity: inten,
                color: warm,
            });
        }
        let total = plots.len().clamp(1, 24);
        for p in plots.iter().take(24) {
            if p.stage == PlotStage::Reviewing {
                let (pu, pv, pdu, pdv) = plot_iso_rect(p.index, total);
                let (lx, ly) = proj.iso(pu + pdu * 0.5, pv + pdv * 0.5, 10.0);
                lights.push(PointLight {
                    x: lx as f32,
                    y: ly as f32,
                    radius: 42.0 * proj.h_scale,
                    intensity: 0.36 * lm,
                    color: [1.0, 0.82, 0.42],
                });
            }
        }
        for h in helpers {
            if h.id == "orchestrator" || h.asset.contains("rabbit") {
                let (lx, ly) = proj.iso(h.u, h.v, h.h + 10.0);
                lights.push(PointLight {
                    x: lx as f32,
                    y: ly as f32,
                    radius: 56.0 * proj.h_scale,
                    intensity: 0.56 * lm,
                    color: [1.0, 0.78, 0.42],
                });
            }
        }
    }
    if (elapsed * 3.1).sin() > -0.2 {
        let (rx, ry) = proj.iso(16.35, 1.35, 72.0);
        lights.push(PointLight {
            x: rx as f32,
            y: ry as f32,
            radius: 22.0 * proj.h_scale,
            intensity: if ml.lamp_mul > 0.2 { 0.65 } else { 0.24 },
            color: [1.0, 0.34, 0.28],
        });
    }
    lights
}
