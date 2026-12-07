//! Full floating 2:1 isometric Jiangnan courtyard composer (sky, cloud-sea, island, crops, canal, agents, particles & lights).

use crate::world::{DioramaHit, DioramaWorld, PlotStage, TimeOfDay};

use super::backdrop::{paint_cloud_sea, paint_sky_backdrop};
use super::gbuf::{Brush, GBuffer, MaterialKind, OCC_CAST, bake_occlusion, hash2};
use super::iso::{IsoBoxSpec, SideStyle, TopStyle, iso, iso_z, paint_iso_box, paint_iso_bridge, paint_iso_top, paint_iso_workshop, paint_jiangnan_study};
use super::light::PointLight;
use super::mood::MoodConfig;
use super::palette::{BLOSSOM, CLIFF, CRIMSON, CROP_AU, CROP_G, LEAF, MEADOW, PATH, PLASTER, SOIL, SOIL_DR, STONE, TIMBER, WARM, WATER, hex_to_linear};
use super::sprites::{TreeKind, draw_calico_cat, draw_chibi_agent, draw_wupeng_boat, paint_iso_lantern, paint_iso_tree};

/// Paints the static atmospheric backdrop (sky gradient, stars, sun/moon disc, clouds, cloud-sea)
/// and the floating 11.2 × 10.6 isometric Jiangnan courtyard island with baked ambient occlusion.
pub fn bake_static_courtyard(gbuf: &mut GBuffer, world: &DioramaWorld, mood: &MoodConfig) {
    gbuf.clear();
    paint_sky_backdrop(gbuf, world.time_of_day, mood);
    paint_cloud_sea(gbuf, mood);
    paint_island_base(gbuf, world, mood);
    bake_occlusion(gbuf, 4, 0.58, 0.42);
}

fn paint_island_base(pb: &mut GBuffer, world: &DioramaWorld, mood: &MoodConfig) {
    // A. Unbroken 11.2 × 10.6 miniature diorama cutaway island base.
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 0.0,
            v: 0.0,
            du: 7.3,
            dv: 10.6,
            h0: -12.0,
            h1: 4.0,
            top_ramp: Some(&MEADOW),
            side_ramp: &CLIFF,
            top_style: TopStyle::Grass,
            side_style: SideStyle::Cliff,
            occ: 0,
            mat: MaterialKind::Matte,
            seed: 10,
            z_bias: 0.0,
        },
    );
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 7.3,
            v: 0.0,
            du: 3.9,
            dv: 4.5,
            h0: -12.0,
            h1: 4.0,
            top_ramp: Some(&MEADOW),
            side_ramp: &CLIFF,
            top_style: TopStyle::Grass,
            side_style: SideStyle::Cliff,
            occ: 0,
            mat: MaterialKind::Matte,
            seed: 11,
            z_bias: 0.0,
        },
    );

    // Southeast jade canal basin (u 7.3..11.2, v 4.4..10.6).
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 7.3,
            v: 4.4,
            du: 3.9,
            dv: 6.2,
            h0: -12.0,
            h1: 0.0,
            top_ramp: Some(&WATER),
            side_ramp: &CLIFF,
            top_style: TopStyle::Water,
            side_style: SideStyle::Cliff,
            occ: 0,
            mat: MaterialKind::Water,
            seed: 12,
            z_bias: 0.0,
        },
    );
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 7.3,
            v: 4.4,
            du: 3.9,
            dv: 6.2,
            h0: 0.0,
            h1: 2.5,
            top_ramp: Some(&WATER),
            side_ramp: &WATER,
            top_style: TopStyle::Water,
            side_style: SideStyle::WaterEdge,
            occ: 0,
            mat: MaterialKind::Water,
            seed: 13,
            z_bias: -0.0005,
        },
    );

    // East blossom peninsula receiving the stone arch bridge.
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 9.6,
            v: 4.4,
            du: 1.6,
            dv: 3.0,
            h0: 0.0,
            h1: 4.0,
            top_ramp: Some(&MEADOW),
            side_ramp: &STONE,
            top_style: TopStyle::Grass,
            side_style: SideStyle::Block,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 15,
            z_bias: 0.0,
        },
    );

    // B. Upper elevated stone courtyard terrace (u 0..11.2, v 0..4.5, h = 4..10).
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 0.0,
            v: 0.0,
            du: 11.2,
            dv: 4.5,
            h0: 4.0,
            h1: 10.0,
            top_ramp: Some(&MEADOW),
            side_ramp: &STONE,
            top_style: TopStyle::Grass,
            side_style: SideStyle::Block,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 20,
            z_bias: 0.0,
        },
    );
    // Central Jiangnan flagstone plaza & veranda walkway.
    paint_iso_top(pb, 3.6, 0.5, 3.4, 3.8, 10.2, &STONE, TopStyle::Stone, 21, MaterialKind::Matte, 0.0);
    paint_iso_top(pb, 0.4, 3.2, 10.4, 1.0, 10.2, &STONE, TopStyle::Stone, 22, MaterialKind::Matte, 0.0);

    // Stone stairs stepping down from upper terrace to farm terrace.
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 4.4,
            v: 4.5,
            du: 1.3,
            dv: 0.42,
            h0: 4.0,
            h1: 8.0,
            top_ramp: Some(&STONE),
            side_ramp: &STONE,
            top_style: TopStyle::Stone,
            side_style: SideStyle::Block,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 24,
            z_bias: 0.0,
        },
    );
    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 4.4,
            v: 4.92,
            du: 1.3,
            dv: 0.42,
            h0: 4.0,
            h1: 6.0,
            top_ramp: Some(&STONE),
            side_ramp: &STONE,
            top_style: TopStyle::Stone,
            side_style: SideStyle::Block,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 25,
            z_bias: 0.0,
        },
    );

    // Stone balustrade parapet along upper terrace rim.
    for &(pu, du, seed) in &[(0.1f32, 4.1f32, 26u32), (5.9, 5.2, 27)] {
        paint_iso_box(
            pb,
            &IsoBoxSpec {
                u: pu,
                v: 4.25,
                du,
                dv: 0.25,
                h0: 10.0,
                h1: 13.0,
                top_ramp: Some(&STONE),
                side_ramp: &STONE,
                top_style: TopStyle::Stone,
                side_style: SideStyle::Block,
                occ: OCC_CAST,
                mat: MaterialKind::Matte,
                seed,
                z_bias: 0.0,
            },
        );
    }

    // C. Stepping paths crisscrossing the lower farm terrace + waterside wooden boat dock.
    paint_iso_top(pb, 0.25, 4.85, 6.95, 0.72, 4.2, &PATH, TopStyle::Path, 30, MaterialKind::Matte, 0.0);
    paint_iso_top(pb, 0.25, 7.62, 6.95, 0.44, 4.2, &PATH, TopStyle::Path, 31, MaterialKind::Matte, 0.0);
    paint_iso_top(pb, 2.50, 4.85, 0.34, 5.45, 4.2, &PATH, TopStyle::Path, 32, MaterialKind::Matte, 0.0);
    paint_iso_top(pb, 4.75, 4.85, 0.34, 5.45, 4.2, &PATH, TopStyle::Path, 33, MaterialKind::Matte, 0.0);
    paint_iso_top(pb, 0.25, 10.0, 6.95, 0.45, 4.2, &PATH, TopStyle::Path, 34, MaterialKind::Matte, 0.0);

    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 7.0,
            v: 8.2,
            du: 1.0,
            dv: 1.0,
            h0: 2.0,
            h1: 4.0,
            top_ramp: Some(&TIMBER),
            side_ramp: &TIMBER,
            top_style: TopStyle::Wood,
            side_style: SideStyle::Plank,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 35,
            z_bias: 0.0,
        },
    );

    // D. Raised 2:1 isometric diamond farm plot beds (dynamically tiled from `world.plots`).
    for (i, plot) in world.plots.iter().enumerate() {
        let is_dry = matches!(plot.stage, PlotStage::Waiting | PlotStage::Broken);
        let is_empty = matches!(plot.stage, PlotStage::Empty | PlotStage::Locked);
        let border_ramp = if plot.stage == PlotStage::Locked { &STONE } else { &TIMBER };
        let border_top = if plot.stage == PlotStage::Locked { TopStyle::Stone } else { TopStyle::Wood };
        let border_side = if plot.stage == PlotStage::Locked {
            SideStyle::Block
        } else {
            SideStyle::Plank
        };

        paint_iso_box(
            pb,
            &IsoBoxSpec {
                u: plot.u,
                v: plot.v,
                du: plot.du,
                dv: plot.dv,
                h0: plot.h,
                h1: plot.h + 2.0,
                top_ramp: Some(border_ramp),
                side_ramp: border_ramp,
                top_style: border_top,
                side_style: border_side,
                occ: OCC_CAST,
                mat: MaterialKind::Matte,
                seed: 60 + i as u32,
                z_bias: 0.0,
            },
        );
        let inset = (plot.du.min(plot.dv) * 0.08).clamp(0.08, 0.14);
        paint_iso_top(
            pb,
            plot.u + inset,
            plot.v + inset,
            plot.du - inset * 2.0,
            plot.dv - inset * 2.0,
            plot.h + 2.2,
            if is_dry { &SOIL_DR } else { &SOIL },
            if is_empty {
                TopStyle::Fallow
            } else if is_dry {
                TopStyle::SoilDry
            } else {
                TopStyle::Soil
            },
            70 + i as u32,
            MaterialKind::Matte,
            0.0,
        );

        if plot.stage == PlotStage::Harvested {
            paint_iso_box(
                pb,
                &IsoBoxSpec {
                    u: plot.u + plot.du * 0.16,
                    v: plot.v + plot.dv * 0.18,
                    du: plot.du * 0.32,
                    dv: plot.dv * 0.32,
                    h0: plot.h + 2.0,
                    h1: plot.h + 8.0,
                    top_ramp: Some(&TIMBER),
                    side_ramp: &TIMBER,
                    top_style: TopStyle::Wood,
                    side_style: SideStyle::Plank,
                    occ: OCC_CAST,
                    mat: MaterialKind::Matte,
                    seed: 80 + i as u32,
                    z_bias: 0.0,
                },
            );
            paint_iso_box(
                pb,
                &IsoBoxSpec {
                    u: plot.u + plot.du * 0.54,
                    v: plot.v + plot.dv * 0.44,
                    du: plot.du * 0.28,
                    dv: plot.dv * 0.28,
                    h0: plot.h + 2.0,
                    h1: plot.h + 7.0,
                    top_ramp: Some(&CROP_AU),
                    side_ramp: &CROP_AU,
                    top_style: TopStyle::Path,
                    side_style: SideStyle::Plank,
                    occ: OCC_CAST,
                    mat: MaterialKind::Matte,
                    seed: 81 + i as u32,
                    z_bias: 0.0,
                },
            );
        }
    }

    // E. Authentic Jiangnan architecture on upper terrace + central notice board.
    paint_jiangnan_study(pb, 0.7, 0.65, 10.0, mood.lamps_on);
    paint_iso_workshop(pb, 7.1, 0.7, 10.0, mood.lamps_on);

    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u: 4.8,
            v: 1.3,
            du: 1.0,
            dv: 0.2,
            h0: 13.0,
            h1: 20.0,
            top_ramp: Some(&TIMBER),
            side_ramp: &TIMBER,
            top_style: TopStyle::Wood,
            side_style: SideStyle::Plank,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 90,
            z_bias: 0.0,
        },
    );
    let (nbx, nby) = iso(5.05, 1.52, 17.0);
    pb.brush = Brush {
        z: iso_z(5.1, 1.6, 20.0, -0.005),
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: false,
    };
    pb.rect(nbx, nby, 4, 4, PLASTER[4]);
    pb.rect(nbx + 5, nby + 2, 4, 3, CROP_AU[3]);
    pb.brush.ztest = true;

    // F. Arched Jiangnan stone footbridge & carved stone lanterns.
    paint_iso_bridge(pb, 7.1, 5.7, 2.5, mood.lamps_on);
    paint_iso_lantern(pb, 4.1, 4.05, 10.0, mood.lamps_on);
    paint_iso_lantern(pb, 6.1, 4.05, 10.0, mood.lamps_on);
    paint_iso_lantern(pb, 7.0, 7.8, 4.0, mood.lamps_on);
    for prop in &world.props {
        paint_iso_lantern(pb, prop.u, prop.v, 10.0, mood.lamps_on);
    }

    // G. Hand-pixelled Jiangnan flora.
    paint_iso_tree(pb, 0.38, 3.5, 10.0, TreeKind::Blossom, 201);
    paint_iso_tree(pb, 4.1, 0.6, 10.0, TreeKind::Bamboo, 202);
    paint_iso_tree(pb, 6.4, 0.55, 10.0, TreeKind::Bamboo, 203);
    paint_iso_tree(pb, 10.5, 3.5, 10.0, TreeKind::Willow, 204);
    paint_iso_tree(pb, 10.4, 6.2, 4.0, TreeKind::Blossom, 205);

    // Meadow corner wildflowers.
    pb.brush = Brush {
        z: iso_z(1.0, 5.5, 5.0, -0.002),
        nx: 0.0,
        ny: -0.8,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: false,
    };
    for &(fu, fv, fh, fc) in &[
        (0.3f32, 4.65f32, 4.0f32, 0xffe898u32),
        (6.9, 4.9, 4.0, 0xf8c0ce),
        (0.35, 10.2, 4.0, 0xfff4d0),
        (6.8, 10.2, 4.0, 0xf8c0ce),
        (10.1, 5.1, 4.0, 0xffe898),
        (10.5, 7.0, 4.0, 0xf8c0ce),
    ] {
        let (fx, fy) = iso(fu, fv, fh);
        pb.rect(fx, fy, 2, 2, fc);
    }
    pb.brush.ztest = true;
}

/// Paints all per-frame dynamic elements (pennant, canal shimmer/koi/boat, crops, cat, chibi agents, particles)
/// and collects the frame's deferred soft point lights.
pub fn paint_dynamic_layer(pb: &mut GBuffer, world: &DioramaWorld, mood: &MoodConfig, lights: &mut Vec<PointLight>) {
    lights.clear();
    let t = world.sim_time;

    // 1. Rooftop Workshop waving crimson pennant flag.
    let (px_flag, py_flag) = iso(9.35, 1.15, 70.0);
    pb.brush = Brush {
        z: 0.26,
        nx: 0.0,
        ny: -0.4,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    for col in 0..12 {
        let phase = t * 5.0 - col as f32 * 0.45;
        let wy = (phase.sin() * (col as f32 * 0.14)).round() as i32;
        let tone = if phase.sin() > 0.25 {
            CRIMSON[3]
        } else if phase.sin() > -0.35 {
            CRIMSON[2]
        } else {
            CRIMSON[1]
        };
        let height = if col > 9 { 4 } else { 5 };
        pb.rect(px_flag + 2 + col, py_flag + wy, 1, height, tone);
    }

    // 2. Canal water shimmer, lotus blossoms, swimming koi & bobbing moored 乌篷船.
    paint_canal_life(pb, t, mood.lamps_on);

    // 3. Dynamic isometric crops + selection/hover diamond outlines + status badges + night plot glow.
    paint_crops(pb, world, lights);

    // 4. Napping breathing calico cat on Study porch.
    let (cat_x, cat_y) = iso(2.2, 3.6, 10.5);
    let breathe = i32::from((t * 2.2).sin() > 0.35);
    draw_calico_cat(pb, cat_x, cat_y, breathe, iso_z(2.2, 3.6, 14.0, -0.008));

    // 5. Depth-sorted chibi isometric teammates.
    let mut order: Vec<usize> = (0..world.helpers.len()).collect();
    order.sort_by(|&a, &b| {
        let da = world.helpers[a].u + world.helpers[a].v;
        let db = world.helpers[b].u + world.helpers[b].v;
        da.total_cmp(&db)
    });
    for idx in order {
        let h = &world.helpers[idx];
        let (sx, sy) = iso(h.u, h.v, h.h + 0.5);
        let z_a = iso_z(h.u, h.v, h.h + 14.0, -0.012);
        draw_chibi_agent(pb, sx, sy, z_a, h.colors, h.phase, h.working, h.dir_x, h.has_hat);
        let is_sel = matches!(&world.selected, Some(DioramaHit::Helper { id, .. }) if id == &h.id);
        let is_hov = matches!(&world.hovered, Some(DioramaHit::Helper { id, .. }) if id == &h.id);
        if is_sel || is_hov {
            pb.brush = Brush {
                z: 0.21,
                nx: 0.0,
                ny: 0.0,
                occ: 0,
                emis: 100,
                mat: MaterialKind::Unlit,
                ztest: false,
            };
            pb.rect(sx - 6, sy + 2, 13, 2, if is_sel { 0xffe484 } else { 0xd8f0ff });
            pb.brush.ztest = true;
        }
    }

    // 6. Living ambient particles (peach blossom petals, chimney smoke, fireflies, optional rain).
    paint_particles(pb, world, mood);

    // 7. Collect deferred soft warm lantern/window/beacon lights.
    if mood.lamps_on {
        let lm = mood.lamp_mul;
        let warm_col = hex_to_linear(0xffc66e);
        for &(lu, lv, lh, radius, inten) in &[
            (2.0f32, 3.3f32, 22.0f32, 62.0f32, 0.38 * lm),
            (3.8, 2.5, 22.0, 54.0, 0.34 * lm),
            (4.1, 4.05, 18.0, 70.0, 0.52 * lm),
            (6.1, 4.05, 18.0, 70.0, 0.52 * lm),
            (8.3, 3.3, 20.0, 62.0, 0.42 * lm),
            (8.4, 7.0, 17.0, 72.0, 0.58 * lm),
            (7.0, 7.8, 12.0, 58.0, 0.48 * lm),
            (9.8, 9.1, 5.0, 48.0, 0.44 * lm),
        ] {
            let (lx, ly) = iso(lu, lv, lh);
            lights.push(PointLight {
                x: lx as f32,
                y: ly as f32,
                radius,
                intensity: inten,
                color: warm_col,
            });
        }
    }

    // Radio tower blinking crimson beacon.
    if (t * 3.1).sin() > -0.2 {
        let (rx, ry) = iso(9.35, 1.15, 72.0);
        lights.push(PointLight {
            x: rx as f32,
            y: ry as f32,
            radius: 22.0,
            intensity: if mood.lamps_on { 0.62 } else { 0.24 },
            color: hex_to_linear(0xff5a48),
        });
    }
}

fn paint_canal_life(pb: &mut GBuffer, t: f32, lamps_on: bool) {
    let z_w = iso_z(9.2, 9.2, 2.8, -0.004);
    pb.brush = Brush {
        z: z_w,
        nx: 0.0,
        ny: -0.8,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Water,
        ztest: true,
    };

    for k in 0..6 {
        let shift = (t * 1.4 + k as f32 * 1.3).sin() * 0.22;
        let (wx, wy) = iso(7.8 + (k % 3) as f32 + shift, 7.8 + (k / 3) as f32 * 1.2 + (k % 2) as f32 * 0.4, 2.5);
        pb.rect(wx, wy, 8, 1, WATER[4]);
        pb.rect(wx + 2, wy + 1, 5, 1, WATER[3]);
    }

    for &(lu, lv, has_flower) in &[
        (8.0f32, 5.1f32, true),
        (9.1, 5.1, false),
        (8.2, 9.9, true),
        (10.2, 9.7, true),
        (10.6, 8.3, false),
    ] {
        let (lx, ly) = iso(lu, lv, 2.5);
        pb.rect(lx - 3, ly - 1, 7, 3, LEAF[3]);
        pb.rect(lx - 2, ly, 5, 2, LEAF[2]);
        if has_flower {
            pb.rect(lx - 1, ly - 2, 3, 2, BLOSSOM[3]);
            pb.rect(lx, ly - 2, 1, 1, 0xfff2a8);
        }
    }

    let (k1x, k1y) = iso(8.9 + (t * 0.6).cos() * 0.7, 9.4 + (t * 0.6).sin() * 0.6, 2.5);
    pb.rect(k1x, k1y, 4, 2, 0xf27b44);
    pb.rect(k1x + 1, k1y, 2, 1, 0xfff0d4);

    let (k2x, k2y) = iso(8.5 + (t * 0.5 + 1.4).sin() * 0.6, 5.1 + (t * 0.5 + 1.4).cos() * 0.3, 2.5);
    pb.rect(k2x, k2y, 4, 2, 0xffd268);

    let (bx, by) = iso(9.2, 8.7, 3.5);
    let boat_bob = (t * 2.1).sin().round() as i32;
    draw_wupeng_boat(pb, bx, by, boat_bob, iso_z(9.2, 8.7, 7.0, -0.010), lamps_on);
}

fn draw_diamond_outline(pb: &mut GBuffer, u: f32, v: f32, du: f32, dv: f32, h: f32, col: u32) {
    let pts = [iso(u, v, h), iso(u + du, v, h), iso(u + du, v + dv, h), iso(u, v + dv, h)];
    pb.brush = Brush {
        z: 0.21,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 105,
        mat: MaterialKind::Unlit,
        ztest: false,
    };
    for e in 0..4 {
        let (x0, y0) = pts[e];
        let (x1, y1) = pts[(e + 1) % 4];
        let steps = (x1 - x0).abs().max((y1 - y0).abs()).max(1);
        let mut s = 0;
        while s <= steps {
            let fx = x0 + ((x1 - x0) * s) / steps;
            let fy = y0 + ((y1 - y0) * s) / steps;
            pb.rect(fx, fy, 2, 1, col);
            s += 2;
        }
    }
    pb.brush.ztest = true;
}

fn paint_crops(pb: &mut GBuffer, world: &DioramaWorld, lights: &mut Vec<PointLight>) {
    let t = world.sim_time;
    let sway = ((t * 2.5).sin() * 1.1).round() as i32;

    for (i, plot) in world.plots.iter().enumerate() {
        let is_sel = matches!(&world.selected, Some(DioramaHit::Plot { index, .. }) if *index == i);
        let is_hov = matches!(&world.hovered, Some(DioramaHit::Plot { index, .. }) if *index == i);
        if is_sel || is_hov {
            draw_diamond_outline(
                pb,
                plot.u - 0.06,
                plot.v - 0.06,
                plot.du + 0.12,
                plot.dv + 0.12,
                plot.h + 2.5,
                if is_sel { 0xffe484 } else { 0xd8f0ff },
            );
        }

        let z_base = iso_z(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 5.0, -0.008);
        pb.brush = Brush {
            z: z_base,
            nx: 0.0,
            ny: -0.6,
            occ: 0,
            emis: 0,
            mat: MaterialKind::Foliage,
            ztest: true,
        };

        let grid_n = if plot.du >= 1.5 { 3 } else { 2 };
        let step_u = (plot.du - 0.50).max(0.4) / grid_n as f32;
        let step_v = (plot.dv - 0.50).max(0.4) / grid_n as f32;
        let off_u = plot.u + 0.34;
        let off_v = plot.v + 0.34;

        match plot.stage {
            PlotStage::Seeding => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        pb.rect(sx, sy - 2, 2, 3, CROP_G[2]);
                        pb.rect(sx - 2, sy - 3, 2, 2, CROP_G[4]);
                        pb.rect(sx + 1, sy - 3, 2, 2, CROP_G[3]);
                    }
                }
            }
            PlotStage::Growing => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        let tip = if (ri + ci) & 1 == 1 { sway } else { -sway };
                        pb.rect(sx - 1, sy - 5, 3, 5, CROP_G[1]);
                        pb.rect(sx - 2 + tip, sy - 7, 5, 4, CROP_G[3]);
                        pb.rect(sx - 1 + tip, sy - 8, 3, 2, CROP_G[4]);
                    }
                }
            }
            PlotStage::Flowering => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        let tip = if (ri + ci) & 1 == 1 { sway } else { 0 };
                        pb.rect(sx - 1, sy - 6, 3, 6, CROP_AU[1]);
                        pb.rect(sx - 2 + tip, sy - 8, 5, 4, CROP_AU[3]);
                        pb.rect(sx - 1 + tip, sy - 9, 3, 2, CROP_AU[4]);
                    }
                }
                let (cx, cy) = iso(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 16.0);
                let bob = ((t * 3.8 + i as f32).sin() * 2.0).round() as i32;
                pb.brush = Brush {
                    z: 0.22,
                    nx: 0.0,
                    ny: 0.0,
                    occ: 0,
                    emis: 140,
                    mat: MaterialKind::Unlit,
                    ztest: false,
                };
                pb.rect(cx - 1, cy - 3 + bob, 3, 7, 0xffe68a);
                pb.rect(cx - 3, cy - 1 + bob, 7, 3, 0xffe68a);
                pb.rect(cx, cy - 1 + bob, 1, 3, 0xfffce4);
                pb.brush.ztest = true;

                if matches!(world.time_of_day, TimeOfDay::Dusk | TimeOfDay::Night) {
                    let (lx, ly) = iso(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 6.0);
                    lights.push(PointLight {
                        x: lx as f32,
                        y: ly as f32,
                        radius: 42.0,
                        intensity: 0.45,
                        color: hex_to_linear(0xffd268),
                    });
                }
            }
            PlotStage::Waiting => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        pb.rect(sx, sy - 4, 2, 5, SOIL_DR[2]);
                        pb.rect(sx + 1, sy - 5, 3, 2, SOIL_DR[3]);
                    }
                }
                draw_alert_badge(pb, plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 15.0, t, 0xf28749);
            }
            PlotStage::Weedy => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        pb.rect(sx - 2, sy - 4, 4, 4, LEAF[0]);
                        pb.rect(sx - 1, sy - 6, 3, 3, LEAF[1]);
                    }
                }
                draw_alert_badge(pb, plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 15.0, t, 0x72bc68);
            }
            PlotStage::Broken => {
                for ri in 0..grid_n {
                    for ci in 0..grid_n {
                        let (sx, sy) = iso(off_u + ci as f32 * step_u, off_v + ri as f32 * step_v, plot.h + 2.0);
                        pb.rect(sx, sy - 3, 2, 4, SOIL_DR[1]);
                    }
                }
                draw_alert_badge(pb, plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 15.0, t, 0xd24c4a);
            }
            PlotStage::Harvested => {
                let (fx, fy) = iso(plot.u + 0.2, plot.v + 0.2, plot.h + 9.0);
                pb.brush = Brush {
                    z: 0.22,
                    nx: 0.0,
                    ny: 0.0,
                    occ: 0,
                    emis: 90,
                    mat: MaterialKind::Unlit,
                    ztest: false,
                };
                pb.rect(fx, fy - 5, 1, 8, TIMBER[3]);
                pb.rect(fx + 1, fy - 5, 6, 4, 0x6fd38a);
                pb.brush.ztest = true;
            }
            PlotStage::Empty => {
                let (cx, cy) = iso(plot.u + plot.du * 0.5, plot.v + plot.dv * 0.5, plot.h + 3.0);
                pb.brush = Brush {
                    z: z_base - 0.002,
                    nx: 0.0,
                    ny: -0.8,
                    occ: 0,
                    emis: 0,
                    mat: MaterialKind::Matte,
                    ztest: true,
                };
                pb.rect(cx - 1, cy - 4, 2, 8, PLASTER[4]);
                pb.rect(cx - 4, cy - 1, 8, 2, PLASTER[4]);
            }
            PlotStage::Locked => {}
        }
    }
}

fn draw_alert_badge(pb: &mut GBuffer, u: f32, v: f32, h: f32, t: f32, fill: u32) {
    let (cx, cy) = iso(u, v, h);
    let bob = ((t * 4.5).sin() * 2.0).round() as i32;
    pb.brush = Brush {
        z: 0.22,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 120,
        mat: MaterialKind::Unlit,
        ztest: false,
    };
    pb.rect(cx - 4, cy - 4 + bob, 9, 8, 0x2b1812);
    pb.rect(cx - 3, cy - 3 + bob, 7, 6, fill);
    pb.rect(cx, cy - 2 + bob, 1, 3, 0xfff4d6);
    pb.rect(cx, cy + 2 + bob, 1, 1, 0xfff4d6);
    pb.brush.ztest = true;
}

fn paint_particles(pb: &mut GBuffer, world: &DioramaWorld, mood: &MoodConfig) {
    let t = world.sim_time;
    pb.brush = Brush {
        z: 0.20,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Unlit,
        ztest: false,
    };

    // Drifting peach-blossom petals.
    for i in 0..8 {
        let phase = (t * 0.18 + i as f32 * 0.137).fract();
        let (ox, oy) = iso(if i % 2 == 0 { 0.4 } else { 10.4 }, if i % 2 == 0 { 3.6 } else { 6.2 }, 28.0);
        let px = ox + (phase * 38.0 + (phase * 8.0 + i as f32).sin() * 5.0).round() as i32;
        let py = oy + (phase * 26.0).round() as i32;
        pb.rect(px, py, 2, 1, if i % 2 == 0 { BLOSSOM[4] } else { BLOSSOM[3] });
    }

    // Subtle rising chimney smoke puffs above Workshop.
    let (sx0, sy0) = iso(8.4, 1.4, 42.0);
    for i in 0..5 {
        let phase = (t * 0.35 + i as f32 * 0.2).fract();
        let px = sx0 + (phase * 10.0 + (phase * 5.0).sin() * 2.0).round() as i32;
        let py = sy0 - (phase * 18.0).round() as i32;
        let col = if phase < 0.4 { PLASTER[4] } else { STONE[3] };
        pb.rect(px, py, 2, 2, col);
    }

    // Warm golden fireflies over rice fields & canal at dawn/dusk/night.
    if mood.fireflies > 0.0 {
        pb.brush.emis = 165;
        let count = (10.0 * mood.fireflies).round() as i32;
        for i in 0..count {
            let fu = 1.0 + hash2(i, 3, 99) * 9.8;
            let fv = 4.2 + hash2(i, 7, 99) * 6.0;
            let (fx, fy) = iso(fu, fv, 10.0);
            let dx = ((t * 1.1 + i as f32 * 1.7).sin() * 6.0).round() as i32;
            let dy = ((t * 1.6 + i as f32 * 2.3).cos() * 4.0).round() as i32;
            if ((t * 2.8 + i as f32 * 1.1).sin()) > -0.1 {
                pb.rect(fx + dx, fy + dy, 2, 2, if i % 2 == 0 { WARM[4] } else { CROP_AU[4] });
            }
        }
        pb.brush.emis = 0;
    }

    // Optional crisp diagonal pixel rain streaks.
    if world.rain_enabled {
        for i in 0..64 {
            let phase = (t * 2.4 + hash2(i, 11, 777)).fract();
            let rx = ((hash2(i, 23, 777) * pb.w as f32) as i32 + (phase * 28.0) as i32) % pb.w as i32;
            let ry = ((hash2(i, 31, 777) * pb.h as f32) as i32 + (phase * 140.0) as i32) % pb.h as i32;
            pb.put(rx, ry, WATER[4]);
            pb.put(rx - 1, ry + 2, WATER[3]);
            pb.put(rx - 2, ry + 4, WATER[2]);
        }
    }

    pb.brush.ztest = true;
}
