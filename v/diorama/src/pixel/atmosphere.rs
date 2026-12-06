//! Living world atmosphere, ambient wildlife, planar canal reflections, water caustics,
//! shoreline foam, chimney smoke, cloud shadows, and tactile micro-VFX juice for the pixel farm.

pub use super::gbuf::wind_gust;
use super::gbuf::{BLOSSOM, IsoProj, LEAF, MAT_DEFAULT, MAT_UNLIT, N_TOP, PixelBuf, WATER, hash2, iso_depth};
use crate::world::TimeOfDay;

/// Draws living environmental storytelling & nature layers over the courtyard G-buffer:
/// - Animated water caustics, shoreline wetness & foam around the spinning waterwheel & docks
/// - Planar shimmering reflections of bridge lanterns, boat bows, and waterside pavilion on the canal
/// - Curling chimney smoke rising from the Study & Workshop
/// - Ambient wildlife: daytime butterflies over crops/lotus + distant sky swallows + dusk/night fireflies
/// - Gentle drifting cloud-shadow wisps across the farm terraces
pub fn draw_living_atmosphere(pb: &mut PixelBuf, proj: &IsoProj, tod: TimeOfDay, elapsed: f32, lamps_on: bool) {
    draw_canal_caustics_and_reflections(pb, proj, elapsed, lamps_on);
    draw_waterwheel_foam(pb, proj, elapsed);
    draw_chimney_smoke(pb, proj, tod, elapsed);
    draw_ambient_wildlife(pb, proj, tod, elapsed);
}

/// Shimmering underwater caustics + dancing planar lantern/building reflections on the Grand Canal.
fn draw_canal_caustics_and_reflections(pb: &mut PixelBuf, proj: &IsoProj, elapsed: f32, lamps_on: bool) {
    pb.brush.occ = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);

    // 1. Subtle animated teal caustics & shoreline foam along both canal quays
    pb.brush.emis = 0;
    for k in 0..16_i32 {
        let phase = elapsed * 1.9 + k as f32 * 0.93;
        let cv = 0.8 + (k as f32) * 1.04 + (phase * 0.5).sin() * 0.18;
        if (4.5..=6.2).contains(&cv) || (11.7..=13.4).contains(&cv) {
            continue;
        }
        let cu = 10.85 + hash2(k, 11, 77) * 2.1 + (phase).cos() * 0.16;
        let (cx, cy) = proj.iso(cu, cv, 2.5);
        pb.brush.depth = iso_depth(cu, cv, 2.75, -0.003);
        let len = 3 + ((phase.sin() * 2.0 + 2.0) as i32);
        pb.fill_rect(cx, cy, len, 1, WATER[3]);
        // Thin shoreline foam glint hugging stone quay walls
        if k & 1 == 0 {
            let side_u = if k & 2 == 0 { 10.66 } else { 13.30 };
            let (fx, fy) = proj.iso(side_u, cv, 2.6);
            pb.brush.depth = iso_depth(side_u, cv, 2.8, -0.003);
            pb.fill_rect(fx, fy, 3, 1, WATER[4]);
        }
    }

    // 2. Planar shimmering warm reflections on canal water beneath bridges, boats & pavilion at Dusk/Night/Dawn!
    if lamps_on {
        pb.brush.emis = 95;
        pb.brush.mat = MAT_UNLIT;
        for &(ru, rv, rows, base_col) in &[
            (12.0_f32, 6.45_f32, 4_i32, 0xf2ba58_u32), // North bridge lantern reflection
            (12.0, 13.65, 4, 0xf2ba58),                // South bridge lantern reflection
            (12.35, 9.45, 3, 0xffcc68),                // Mid-canal 乌篷船 bow lantern reflection
            (12.05, 15.35, 3, 0xffcc68),               // South dock 乌篷船 bow lantern reflection
            (13.15, 14.3, 4, 0xe8a852),                // Waterside pavilion glow reflection
            (13.15, 3.1, 3, 0xe8a24c),                 // Workshop window glow reflection
        ] {
            for r in 0..rows {
                let wobble = ((elapsed * 3.4 + r as f32 * 1.3 + ru).sin() * 2.2).round() as i32;
                let (rx, ry) = proj.iso(ru, rv + r as f32 * 0.24, 2.55);
                pb.brush.depth = iso_depth(ru, rv + r as f32 * 0.24, 2.85, -0.004);
                let w = (7 - r).max(2);
                pb.fill_rect(rx - w / 2 + wobble, ry, w, 1, if r == 0 { 0xffe494 } else { base_col });
            }
        }
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
    }
}

/// Frothy whitecap splashes & ripples churning beneath the spinning Workshop waterwheel.
fn draw_waterwheel_foam(pb: &mut PixelBuf, proj: &IsoProj, elapsed: f32) {
    let (wx, wy) = proj.iso(13.35, 2.25, 2.6);
    pb.brush.depth = iso_depth(13.35, 2.25, 3.4, -0.006);
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    for i in 0..5_i32 {
        let cyc = (elapsed * 2.4 + i as f32 * 0.21).fract();
        let dx = ((i - 2) * 3) + ((cyc * 4.0).sin() * 1.5).round() as i32;
        let dy = (cyc * 5.0).round() as i32;
        let col = if cyc < 0.45 { 0xdcf4f8 } else { WATER[4] };
        pb.fill_rect(wx + dx, wy + dy, 2, 1, col);
    }
}

/// Soft curling chimney smoke wisps rising from the Study & Workshop hearths (environmental storytelling).
fn draw_chimney_smoke(pb: &mut PixelBuf, proj: &IsoProj, tod: TimeOfDay, elapsed: f32) {
    // Cozy warm hearth smoke strongest at Dawn, Dusk & Night (subtle during Noon)
    let puffs = if matches!(tod, TimeOfDay::Noon) { 3 } else { 5 };
    let smoke_col = match tod {
        TimeOfDay::Noon => 0xe6ecee,
        TimeOfDay::Dawn => 0xf0dcd0,
        TimeOfDay::Dusk => 0xdcaeb0,
        TimeOfDay::Night => 0x7c8ca8,
    };
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.brush.ztest = false;
    pb.set_normal([0.0, -0.7]);

    for &(cu, cv, ch) in &[(1.65_f32, 1.05_f32, 42.0_f32), (14.85, 1.15, 39.0)] {
        for i in 0..puffs {
            let cyc = (elapsed * 0.28 + i as f32 / puffs as f32).fract();
            let drift = wind_gust(cu, cv, elapsed) * cyc * 1.4 + cyc * 0.9;
            let (sx, sy) = proj.iso(cu + drift * 0.55, cv - cyc * 0.45, ch + cyc * 24.0);
            pb.brush.depth = iso_depth(cu, cv, ch + 28.0, -0.012);
            let r = if cyc < 0.35 {
                2
            } else if cyc < 0.72 {
                3
            } else {
                1
            };
            pb.fill_rect(sx - r / 2, sy - r / 2, r, r, smoke_col);
        }
    }
    pb.brush.ztest = true;
}

/// Ambient living wildlife: daytime butterflies fluttering over crops & lotus, distant sky swallows,
/// and pulsing dusk/night fireflies across both banks of the Jiangnan water-town.
fn draw_ambient_wildlife(pb: &mut PixelBuf, proj: &IsoProj, tod: TimeOfDay, elapsed: f32) {
    pb.brush.depth = 1_380;
    pb.brush.occ = 0;
    pb.brush.ztest = false;

    if matches!(tod, TimeOfDay::Noon | TimeOfDay::Dawn) {
        // 1. Drifting pink peach-blossom petals carried on the wind wave
        pb.brush.emis = 20;
        pb.brush.mat = MAT_DEFAULT;
        for k in 0..14_i32 {
            let cyc = (elapsed * 0.19 + k as f32 * 0.13).fract();
            let base_u = if k & 1 == 0 { 0.8 } else { 14.2 };
            let base_v = if k & 1 == 0 { 3.5 } else { 12.2 };
            let gust = wind_gust(base_u, base_v, elapsed);
            let pu = base_u + cyc * (5.6 + gust * 0.9);
            let pv = base_v + cyc * 3.8 + (elapsed * 0.9 + k as f32).sin() * 0.45;
            let ph = 28.0 * (1.0 - cyc) + 5.0;
            let (px, py) = proj.iso(pu, pv, ph);
            pb.fill_rect(px, py, 2, 1, BLOSSOM[if k & 1 == 0 { 4 } else { 3 }]);
        }

        // 2. Fluttering golden/cream butterflies over the farm beds & east blossom orchard
        for b in 0..5_i32 {
            let ph = elapsed * 1.2 + b as f32 * 1.9;
            let bu = if b < 3 { 2.5 + b as f32 * 2.6 } else { 15.2 + (b - 3) as f32 * 2.2 } + (ph * 0.7).cos() * 1.2;
            let bv = if b < 3 { 9.2 + (b % 2) as f32 * 3.6 } else { 14.2 } + (ph * 0.9).sin() * 1.1;
            let bh = 11.5 + (ph * 2.3).sin() * 2.8;
            let (bx, by) = proj.iso(bu, bv, bh);
            let wing_up = ((elapsed * 11.0 + b as f32).sin()) > 0.0;
            let col = if b & 1 == 0 { 0xffe680 } else { 0xffd2e0 };
            if wing_up {
                pb.put(bx - 1, by - 1, col);
                pb.put(bx + 1, by - 1, col);
                pb.put(bx, by, 0x3b2c24);
            } else {
                pb.fill_rect(bx - 1, by, 3, 1, col);
            }
        }

        // 3. Distant silhouetted Jiangnan swallows gliding slowly across the upper sky
        let w = pb.w as f32;
        for s in 0..3_i32 {
            let cyc = (elapsed * 0.032 + s as f32 * 0.31).fract();
            let sx = (cyc * (w + 40.0) - 20.0) as i32;
            let sy = 22 + s * 9 + ((elapsed * 1.4 + s as f32).sin() * 3.0) as i32;
            let flap = ((elapsed * 5.2 + s as f32 * 1.3).sin()) > 0.0;
            let bird = if matches!(tod, TimeOfDay::Dawn) { 0x3e324a } else { 0x2d4868 };
            pb.put(sx, sy, bird);
            pb.put(sx - 1, sy - i32::from(flap), bird);
            pb.put(sx + 1, sy - i32::from(flap), bird);
            pb.put(sx - 2, sy - i32::from(flap), bird);
            pb.put(sx + 2, sy - i32::from(flap), bird);
        }
    }

    if matches!(tod, TimeOfDay::Dusk | TimeOfDay::Night) {
        let count = if matches!(tod, TimeOfDay::Night) { 22 } else { 12 };
        pb.brush.emis = 175;
        pb.brush.mat = MAT_UNLIT;
        for k in 0..count {
            let phase = elapsed * 0.85 + k as f32 * 1.7;
            let pulse = phase.sin();
            if pulse < -0.20 {
                continue;
            }
            let fu = 1.0 + hash2(k, 3, 99) * 18.0 + (phase * 0.6).cos() * 0.55;
            let fv = 2.0 + hash2(k, 7, 99) * 14.5 + (phase * 0.5).sin() * 0.55;
            let fh = 10.0 + (phase * 1.1).sin() * 4.2;
            let (fx, fy) = proj.iso(fu, fv, fh);
            let col = if pulse > 0.55 { 0xfff6b8 } else { 0xd8f078 };
            pb.fill_rect(fx, fy, 2, 2, col);
        }
    }

    // Subtle animated breeze rustle glints on the riverside bamboo & willow tips!
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    for &(bu, bv, bh) in &[(4.4_f32, 0.65_f32, 34.0_f32), (8.4, 0.65, 34.0), (18.0, 1.2, 34.0), (14.2, 15.8, 22.0)] {
        let sway = (wind_gust(bu, bv, elapsed) * 2.0).round() as i32;
        let (bx, by) = proj.iso(bu, bv, bh);
        pb.fill_rect(bx + sway - 2, by, 3, 1, LEAF[4]);
    }

    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Draws a brief celebratory / tactile sparkle burst around a recently selected plot or helper.
pub fn draw_selection_pulse(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h: f32, elapsed: f32) {
    let (cx, cy) = proj.iso(u, v, h + 8.0);
    pb.brush.depth = 1_350;
    pb.brush.occ = 0;
    pb.brush.emis = 170;
    pb.brush.mat = MAT_UNLIT;
    pb.brush.ztest = false;
    for k in 0..4_i32 {
        let a = elapsed * 2.6 + (k as f32) * std::f32::consts::FRAC_PI_2;
        let ox = (a.cos() * 10.0).round() as i32;
        let oy = (a.sin() * 5.0).round() as i32;
        pb.put(cx + ox, cy + oy, 0xfff4b0);
    }
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.brush.ztest = true;
}
