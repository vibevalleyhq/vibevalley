//! Dynamic live overlay pass for the 2:1 isometric pixel farm:
//! all 10 [`PlotStage`] crops & status badges, hover/select outlines, animated canal shimmer & 乌篷船,
//! waving rooftop pennant, napping calico cat, shop decorations, chibi teammates, petals & fireflies.

use super::atmosphere::{draw_living_atmosphere, draw_selection_pulse, wind_gust};
use super::gbuf::{
    BLOSSOM, CRIMSON, CROP_AU, CROP_G, IsoProj, LEAF, MAT_DEFAULT, MAT_UNLIT, N_TOP, PLASTER, PixelBuf, SOIL_DR, WATER, draw_diamond_outline, island_elevation,
    iso_depth, world_to_iso_uv,
};
use super::iso_art::{TreeKind, paint_iso_lantern, paint_iso_tree, plot_iso_rect};
use super::sprites::{draw_animal_helper, species_for_helper};
use crate::rig::PuppetAnimState;
use crate::world::{PlotStage, TimeOfDay};
use v_pixel::{FxSystem, WeatherBlend, draw_weather_overlay};

#[derive(Clone, Debug)]
pub struct PixelPlot {
    pub index: usize,
    pub stage: PlotStage,
    pub title: String,
    pub highlighted: bool,
    pub selected: bool,
}

#[derive(Clone, Debug)]
pub struct PixelHelper {
    pub id: String,
    pub asset: String,
    pub u: f32,
    pub v: f32,
    pub h: f32,
    pub anim_state: PuppetAnimState,
    pub walk_phase: f32,
    pub dir_x: f32,
    pub dir_z: f32,
    pub highlighted: bool,
}

#[derive(Clone, Debug)]
pub struct PixelDecoration {
    pub asset: String,
    pub u: f32,
    pub v: f32,
    pub is_lamp: bool,
}

/// Paints dynamic crops, status signs, and hover/select outlines across all active plots.
pub fn draw_dynamic_plots(pb: &mut PixelBuf, proj: &IsoProj, plots: &[PixelPlot], elapsed: f32) {
    let total = plots.len().clamp(1, 24);
    let density = if total <= 9 { 3_i32 } else { 2_i32 };

    for p in plots.iter().take(24) {
        let (pu, pv, pdu, pdv) = plot_iso_rect(p.index, total);
        if p.highlighted || p.selected {
            let col = if p.selected { 0xffe484 } else { 0xd8f0ff };
            draw_diamond_outline(pb, proj, pu - 0.05, pv - 0.05, pdu + 0.10, pdv + 0.10, 6.4, col);
        }

        let z_base = iso_depth(pu + pdu * 0.5, pv + pdv * 0.5, 9.0, -0.008);
        pb.brush.depth = z_base;
        pb.brush.occ = 0;
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.set_normal(N_TOP);

        let step_u = (pdu - 0.52).max(0.25) / (density.max(2) - 1) as f32;
        let step_v = (pdv - 0.52).max(0.25) / (density.max(2) - 1) as f32;

        match p.stage {
            PlotStage::Empty => {
                let (cx, cy) = proj.iso(pu + pdu * 0.5, pv + pdv * 0.5, 6.5);
                pb.brush.depth = z_base.saturating_sub(25);
                pb.fill_rect(cx - 1, cy - 3, 2, 7, PLASTER[4]);
                pb.fill_rect(cx - 3, cy - 1, 7, 2, PLASTER[4]);
            }
            PlotStage::Seeded => {
                for ri in 0..density {
                    for ci in 0..density {
                        let (sx, sy) = proj.iso(pu + 0.28 + ci as f32 * step_u, pv + 0.28 + ri as f32 * step_v, 6.0);
                        pb.fill_rect(sx, sy - 1, 2, 2, CROP_G[2]);
                        pb.put(sx, sy - 2, CROP_G[4]);
                    }
                }
            }
            PlotStage::Sprout => {
                for ri in 0..density {
                    for ci in 0..density {
                        let (sx, sy) = proj.iso(pu + 0.28 + ci as f32 * step_u, pv + 0.28 + ri as f32 * step_v, 6.0);
                        pb.fill_rect(sx, sy - 2, 2, 3, CROP_G[2]);
                        pb.fill_rect(sx - 2, sy - 3, 2, 2, CROP_G[4]);
                        pb.fill_rect(sx + 1, sy - 3, 2, 2, CROP_G[3]);
                    }
                }
            }
            PlotStage::Leafy => {
                for ri in 0..density {
                    for ci in 0..density {
                        let cu = pu + 0.26 + ci as f32 * step_u;
                        let cv = pv + 0.26 + ri as f32 * step_v;
                        let (sx, sy) = proj.iso(cu, cv, 6.0);
                        let tip = (wind_gust(cu, cv, elapsed) * 1.25).round() as i32;
                        pb.fill_rect(sx - 1, sy - 5, 3, 5, CROP_G[1]);
                        pb.fill_rect(sx - 2 + tip, sy - 7, 5, 4, CROP_G[3]);
                        pb.fill_rect(sx - 1 + tip, sy - 8, 3, 2, CROP_G[4]);
                    }
                }
            }
            PlotStage::Flowering => {
                for ri in 0..density {
                    for ci in 0..density {
                        let cu = pu + 0.26 + ci as f32 * step_u;
                        let cv = pv + 0.26 + ri as f32 * step_v;
                        let (sx, sy) = proj.iso(cu, cv, 6.0);
                        let tip = (wind_gust(cu, cv, elapsed) * 1.45).round() as i32;
                        pb.fill_rect(sx - 1, sy - 5, 3, 5, CROP_G[1]);
                        pb.fill_rect(sx - 2 + tip, sy - 7, 5, 4, CROP_G[3]);
                        pb.fill_rect(sx - 1 + tip, sy - 9, 3, 2, BLOSSOM[3]);
                        pb.put(sx + tip, sy - 9, 0xfff4c4);
                    }
                }
            }
            PlotStage::Reviewing => {
                for ri in 0..density {
                    for ci in 0..density {
                        let cu = pu + 0.26 + ci as f32 * step_u;
                        let cv = pv + 0.26 + ri as f32 * step_v;
                        let (sx, sy) = proj.iso(cu, cv, 6.0);
                        let tip = (wind_gust(cu, cv, elapsed) * 1.75).round() as i32;
                        pb.fill_rect(sx - 1, sy - 6, 3, 6, CROP_AU[1]);
                        pb.fill_rect(sx - 2 + tip, sy - 8, 5, 4, CROP_AU[3]);
                        pb.fill_rect(sx - 1 + tip, sy - 9, 3, 2, CROP_AU[4]);
                    }
                }
                let (cx, cy) = proj.iso(pu + pdu * 0.5, pv + pdv * 0.5, 19.0);
                let bob = ((elapsed * 3.8 + p.index as f32).sin() * 2.0).round() as i32;
                pb.brush.depth = 1_600;
                pb.brush.emis = 135;
                pb.brush.mat = MAT_UNLIT;
                pb.brush.ztest = false;
                pb.fill_rect(cx - 1, cy - 3 + bob, 3, 7, 0xffe68a);
                pb.fill_rect(cx - 3, cy - 1 + bob, 7, 3, 0xffe68a);
                pb.fill_rect(cx, cy - 1 + bob, 1, 3, 0xfffce4);
                pb.brush.emis = 0;
                pb.brush.ztest = true;
            }
            PlotStage::Asking => {
                for ri in 0..density {
                    for ci in 0..density {
                        let (sx, sy) = proj.iso(pu + 0.28 + ci as f32 * step_u, pv + 0.28 + ri as f32 * step_v, 6.0);
                        pb.fill_rect(sx, sy - 4, 2, 5, SOIL_DR[2]);
                        pb.fill_rect(sx + 1, sy - 5, 3, 2, SOIL_DR[3]);
                    }
                }
                draw_alert_badge(pb, proj, pu + pdu * 0.5, pv + pdv * 0.5, elapsed + p.index as f32, 0xf28749);
            }
            PlotStage::Conflict | PlotStage::Failed => {
                for ri in 0..density {
                    for ci in 0..density {
                        let (sx, sy) = proj.iso(pu + 0.28 + ci as f32 * step_u, pv + 0.28 + ri as f32 * step_v, 6.0);
                        pb.fill_rect(sx, sy - 4, 2, 5, CRIMSON[1]);
                        pb.fill_rect(sx - 1, sy - 5, 4, 2, CRIMSON[2]);
                    }
                }
                draw_alert_badge(pb, proj, pu + pdu * 0.5, pv + pdv * 0.5, elapsed + p.index as f32, 0xe04842);
            }
            PlotStage::Weeds => {
                for ri in 0..density {
                    for ci in 0..density {
                        let (sx, sy) = proj.iso(pu + 0.28 + ci as f32 * step_u, pv + 0.28 + ri as f32 * step_v, 6.0);
                        pb.fill_rect(sx - 2, sy - 3, 5, 3, LEAF[1]);
                        pb.fill_rect(sx - 1, sy - 5, 3, 2, LEAF[2]);
                    }
                }
            }
        }
        if p.selected {
            draw_selection_pulse(pb, proj, pu + pdu * 0.5, pv + pdv * 0.5, 6.0, elapsed);
        }
    }
}

fn draw_alert_badge(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, phase: f32, bg: u32) {
    let (cx, cy) = proj.iso(u, v, 18.0);
    let bob = ((phase * 4.4).sin() * 2.0).round() as i32;
    pb.brush.depth = 1_550;
    pb.brush.emis = 135;
    pb.brush.mat = MAT_UNLIT;
    pb.brush.ztest = false;
    pb.fill_rect(cx - 4, cy - 4 + bob, 9, 8, 0x2b1812);
    pb.fill_rect(cx - 3, cy - 3 + bob, 7, 6, bg);
    pb.fill_rect(cx, cy - 2 + bob, 1, 3, 0xfff4d6);
    pb.put(cx, cy + 2 + bob, 0xfff4d6);
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Paints canal ripples, lotus blossoms, swimming koi, bobbing 乌篷船, waving radio pennant,
/// calico cat, unlocked decorations, animal teammates (with rain umbrellas!), VFX & dynamic weather!
#[allow(clippy::too_many_arguments)]
pub fn draw_dynamic_world(
    pb: &mut PixelBuf,
    proj: &IsoProj,
    tod: TimeOfDay,
    weather: WeatherBlend,
    elapsed: f32,
    cat_awake: bool,
    hovered_outline: Option<(f32, f32, f32, f32, f32)>,
    plots: &[PixelPlot],
    helpers: &[PixelHelper],
    decorations: &[PixelDecoration],
    fx: &FxSystem,
) {
    let lamps_on = !matches!(tod, TimeOfDay::Noon) || weather.rain > 0.35;
    let is_raining = weather.rain > 0.25;

    // 1. Unlocked shop decorations placed cleanly on the island!
    for (idx, d) in decorations.iter().enumerate() {
        let h = island_elevation(d.u, d.v);
        if d.is_lamp || d.asset.contains("lantern") {
            paint_iso_lantern(pb, proj, d.u, d.v, h, lamps_on);
        } else if d.asset.contains("bamboo") {
            paint_iso_tree(pb, proj, d.u, d.v, h, TreeKind::Bamboo, 600 + idx as u32);
        } else if d.asset.contains("willow") {
            paint_iso_tree(pb, proj, d.u, d.v, h, TreeKind::Willow, 600 + idx as u32);
        } else {
            paint_iso_tree(pb, proj, d.u, d.v, h, TreeKind::Blossom, 600 + idx as u32);
        }
    }

    // 2. Dynamic crops & status icons + hovered building/toybox landmark outline
    draw_dynamic_plots(pb, proj, plots, elapsed);
    if let Some((hu, hv, hdu, hdv, hh)) = hovered_outline {
        draw_diamond_outline(pb, proj, hu, hv, hdu, hdv, hh, 0xffe484);
    }

    // 3. Rooftop waving crimson radio pennant atop the East Workshop tower
    let (flag_x, flag_y) = proj.iso(16.35, 1.35, 70.0);
    pb.brush.depth = iso_depth(16.35, 1.35, 72.0, -0.012);
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.brush.ztest = false;
    for col in 0..14_i32 {
        let wave = ((elapsed * 5.0 - col as f32 * 0.45).sin() * 1.3).round() as i32;
        let tone = if ((col / 3) & 1) == 0 { CRIMSON[2] } else { CRIMSON[3] };
        pb.fill_rect(flag_x + 2 + col, flag_y + wave, 1, 5, tone);
    }
    pb.brush.ztest = true;

    // 3b. Spinning wooden canal-side waterwheel beside the East Workshop (u=13.5, v=2.1)
    let (wwx, wwy) = proj.iso(13.55, 2.15, 7.5);
    let z_ww = iso_depth(13.55, 2.15, 12.0, -0.008);
    pb.brush.depth = z_ww;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    let ang0 = elapsed * 1.8;
    for sp in 0..6_i32 {
        let a = ang0 + (sp as f32) * (std::f32::consts::TAU / 6.0);
        let dx = (a.cos() * 7.0).round() as i32;
        let dy = (a.sin() * 7.0).round() as i32;
        pb.fill_rect(wwx + dx - 1, wwy + dy - 1, 3, 2, 0x8f5d38);
        pb.put(wwx + dx / 2, wwy + dy / 2, 0x6b4326);
    }
    pb.fill_rect(wwx - 2, wwy - 2, 4, 4, 0x4b2f1c);

    // 4. Grand Central Canal (u in 10.6..13.4, v in 0.4..17.0): shimmer streaks, lotus, koi & two 乌篷船!
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    for k in 0..12_i32 {
        let shift = (elapsed * 1.4 + k as f32 * 1.1).sin() * 0.25;
        let wu = 11.1 + ((k % 3) as f32) * 0.72 + shift;
        let wv = 1.2 + (k as f32) * 1.32;
        if (4.5..=6.2).contains(&wv) || (11.7..=13.4).contains(&wv) {
            continue;
        }
        pb.brush.depth = iso_depth(wu, wv, 2.8, -0.004);
        let (wx, wy) = proj.iso(wu, wv, 2.5);
        pb.fill_rect(wx, wy, 9, 1, WATER[4]);
        pb.fill_rect(wx + 2, wy + 1, 5, 1, WATER[3]);
    }
    for (lu, lv, has_flower) in [
        (11.3_f32, 2.6_f32, true),
        (12.6, 3.3, false),
        (11.4, 7.6, true),
        (12.7, 9.8, true),
        (11.3, 14.5, true),
        (12.6, 16.0, false),
    ] {
        pb.brush.depth = iso_depth(lu, lv, 2.9, -0.004);
        let (lx, ly) = proj.iso(lu, lv, 2.5);
        pb.fill_rect(lx - 3, ly - 1, 7, 3, LEAF[3]);
        pb.fill_rect(lx - 2, ly, 5, 2, LEAF[2]);
        if has_flower {
            pb.fill_rect(lx - 1, ly - 2, 3, 2, BLOSSOM[3]);
            pb.put(lx, ly - 2, 0xfff2a8);
        }
    }
    for (ku, kv, ph, col) in [
        (12.0_f32, 8.6_f32, 0.0_f32, 0xf27b44_u32),
        (12.2, 3.6, 1.5, 0xffd268),
        (11.8, 15.2, 2.8, 0xf27b44),
        (12.4, 10.6, 4.1, 0xffd268),
    ] {
        let su = ku + (elapsed * 0.55 + ph).cos() * 0.45;
        let sv = kv + (elapsed * 0.55 + ph).sin() * 0.55;
        pb.brush.depth = iso_depth(su, sv, 2.9, -0.004);
        let (kx, ky) = proj.iso(su, sv, 2.5);
        pb.fill_rect(kx, ky, 4, 2, col);
        pb.fill_rect(kx + 1, ky, 2, 1, 0xfff0d4);
    }

    // Two Jiangnan 乌篷船 boats gently bobbing in the canal (South Dock & Mid Canal)
    for (bu, bv, phase) in [(11.85_f32, 14.8_f32, 0.0_f32), (12.15, 8.9, 1.8)] {
        let (bx, by) = proj.iso(bu, bv, 3.5);
        let boat_bob = (elapsed * 2.0 + phase).sin().round() as i32;
        draw_wupeng_boat(pb, bx, by + boat_bob, iso_depth(bu, bv, 7.0, -0.010), lamps_on);
    }

    // 5. Calico cat on the sunny Study veranda (napping peacefully, or perked up & purring when petted!)
    let (cat_x, cat_y) = proj.iso(2.4, 3.85, 10.5);
    let breathe = i32::from((elapsed * 2.2).sin() > 0.35);
    draw_calico_cat(pb, cat_x, cat_y, breathe, cat_awake, elapsed, iso_depth(2.4, 3.85, 14.0, -0.008));

    // 6. Papertrails animal teammates depth-sorted by (u + v)!
    let mut order: Vec<usize> = (0..helpers.len()).collect();
    order.sort_by(|&a, &b| {
        (helpers[a].u + helpers[a].v)
            .partial_cmp(&(helpers[b].u + helpers[b].v))
            .unwrap_or(std::cmp::Ordering::Equal)
    });
    for idx in order {
        let h = &helpers[idx];
        let (sx, sy) = proj.iso(h.u, h.v, h.h + 0.5);
        let z_a = iso_depth(h.u, h.v, h.h + 14.0, -0.012);
        let species = species_for_helper(&h.id, &h.asset);
        draw_animal_helper(
            pb,
            sx,
            sy,
            z_a,
            species,
            h.anim_state,
            h.walk_phase,
            elapsed,
            h.dir_x,
            h.dir_z,
            lamps_on,
            is_raining,
        );
        if h.highlighted {
            pb.brush.depth = 1_550;
            pb.brush.emis = 105;
            pb.brush.mat = MAT_UNLIT;
            pb.brush.ztest = false;
            pb.fill_rect(sx - 7, sy + 2, 15, 2, 0xffe484);
            pb.brush.emis = 0;
            pb.brush.ztest = true;
        }
    }

    // 7. Living atmosphere: canal caustics, planar reflections, waterwheel foam, chimney smoke & ambient wildlife!
    draw_living_atmosphere(pb, proj, tod, elapsed, lamps_on);

    // 8. Interactive VFX bursts, floating emotes, ripples & dynamic weather (Blossom storm / Misty Rain)!
    fx.render(pb, proj);
    draw_weather_overlay(pb, proj, weather, elapsed, matches!(tod, TimeOfDay::Night), 20.0, 17.5);
}

fn draw_wupeng_boat(pb: &mut PixelBuf, sx: i32, sy: i32, z: u16, lamps_on: bool) {
    pb.brush.depth = z;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    pb.fill_rect(sx - 12, sy + 5, 26, 2, 0x102834);
    for i in -11..=12_i32 {
        let dy = (i as f32 * 0.5).round() as i32;
        pb.fill_rect(sx + i, sy + dy, 2, 3, if i % 3 == 0 { 0x5c361e } else { 0x7c4c2c });
        pb.fill_rect(sx + i, sy + dy - 1, 2, 1, 0xa86f44);
    }
    for i in -4..=5_i32 {
        let dy = (i as f32 * 0.5).round() as i32;
        pb.fill_rect(sx + i, sy + dy - 6, 2, 5, if i < 1 { 0x2a3140 } else { 0x1c222e });
        pb.fill_rect(sx + i, sy + dy - 7, 2, 1, 0x455066);
    }
    if lamps_on {
        pb.brush.emis = 155;
        pb.brush.mat = MAT_UNLIT;
        pb.fill_rect(sx + 12, sy + 3, 2, 2, 0xffe284);
        pb.brush.emis = 0;
    }
}

fn draw_calico_cat(pb: &mut PixelBuf, sx: i32, sy: i32, breathe: i32, awake: bool, elapsed: f32, z: u16) {
    pb.brush.depth = z;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    pb.fill_rect(sx - 4, sy + 1, 9, 2, 0x20262c);
    if awake {
        // Perked up happily sitting & wagging ginger tail after being petted!
        let hop = i32::from((elapsed * 7.0).sin() > 0.4);
        let wag = ((elapsed * 9.0).sin() * 1.5).round() as i32;
        pb.fill_rect(sx - 3, sy - 4 - hop, 6, 5, 0xf2e8d4);
        pb.fill_rect(sx - 2, sy - 4 - hop, 3, 3, 0xd8823c);
        pb.fill_rect(sx - 4, sy - 8 - hop, 6, 4, 0xf2e8d4);
        pb.fill_rect(sx - 4, sy - 10 - hop, 2, 2, 0xd8823c);
        pb.fill_rect(sx, sy - 10 - hop, 2, 2, 0x3a2c24);
        // Happy squinting "^ ^" eyes + rosy cheeks
        pb.put(sx - 3, sy - 6 - hop, 0x241a16);
        pb.put(sx - 1, sy - 6 - hop, 0x241a16);
        pb.put(sx - 4, sy - 5 - hop, 0xf29aa6);
        pb.fill_rect(sx + 3, sy - 4 + wag, 2, 3, 0xd8823c);
    } else {
        pb.fill_rect(sx - 4, sy - 2 - breathe, 8, 4 + breathe, 0xf2e8d4);
        pb.fill_rect(sx - 2, sy - 2 - breathe, 4, 3, 0xd8823c);
        pb.fill_rect(sx + 2, sy - 1, 2, 2, 0x3a2c24);
        pb.fill_rect(sx - 4, sy - 3, 1, 2, 0xd8823c);
        pb.fill_rect(sx - 2, sy - 3, 1, 2, 0x3a2c24);
        pb.put(sx - 3, sy - 1, 0x241a16);
        pb.fill_rect(sx + 3, sy, 2, 1, 0xd8823c);
    }
}

/// Converts a world helper position `(x, z)` into crisp isometric `(u, v, h)` coordinates,
/// funneling canal crossings cleanly onto the North/South arched stone footbridges so helpers
/// never stand on open canal water!
pub fn helper_world_to_iso(x: f32, z: f32) -> (f32, f32, f32) {
    let (mut u, mut v) = world_to_iso_uv(x, z);
    if (10.45..=13.55).contains(&u) {
        let on_north_bridge = (4.6..=6.1).contains(&v);
        let on_south_bridge = (11.8..=13.3).contains(&v);
        if !on_north_bridge && !on_south_bridge {
            let d_north = (v - 5.4).abs();
            let d_south = (v - 12.6).abs();
            if d_north < 2.2 {
                v = 5.4;
            } else if d_south < 2.2 {
                v = 12.6;
            } else {
                u = if u < 12.0 { 10.15 } else { 13.85 };
            }
        }
    }
    let h = island_elevation(u, v);
    (u, v, h)
}
