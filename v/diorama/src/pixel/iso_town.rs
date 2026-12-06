//! Additional Jiangnan water-town landmarks for the expanded `20.0 × 17.5` island:
//! Two-tier Library Pavilion (藏书阁 · 重檐歇山顶), Guild Hall (档案厅),
//! Granary Warehouse (粮仓货栈), Waterside Pavilion (临水八角凉亭),
//! Courtyard Notice Board (工单牌楼), and rustic Farm Well (水井).

use super::gbuf::{
    CLIFF, CRIMSON, IsoProj, MAT_DEFAULT, MAT_UNLIT, MAT_WATER, MEADOW, N_TOP, PATH, PLASTER, PixelBuf, SLATE, SOIL, SOIL_DR, STONE, TIMBER, WARM, WATER,
    iso_depth, paint_hip_roof as vp_paint_hip_roof, paint_sky_backdrop, sky_for_tod,
};
use super::iso_art::{SideStyle, TopStyle, TreeKind, paint_iso_box, paint_iso_bridge, paint_iso_lantern, paint_iso_top, paint_iso_tree, plot_iso_rect};
use super::iso_buildings::{paint_iso_stall, paint_iso_window, paint_iso_workshop, paint_jiangnan_study};
use crate::world::{PlotStage, TimeOfDay};

/// Jiangnan dark-slate hip roof helper delegating to [`v_pixel::paint_hip_roof`].
#[allow(clippy::too_many_arguments)]
fn paint_hip_roof(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, du: f32, dv: f32, h_base: f32, roof_h: f32) {
    vp_paint_hip_roof(pb, proj, u, v, du, dv, h_base, roof_h, &SLATE);
}

/// Paints the Two-Tier Jiangnan Library Pavilion (藏书阁 · 重檐歇山顶 + cutaway interior).
pub fn paint_jiangnan_library(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool, cutaway: bool) {
    let du = 2.6_f32;
    let dv = 2.2_f32;
    let wall_h = 20.0_f32;

    if cutaway {
        let rim_h = 14.0_f32;
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            du,
            dv,
            h_base,
            h_base + rim_h,
            Some(&PLASTER),
            &PLASTER,
            TopStyle::Stone,
            SideStyle::Plaster,
            176,
            MAT_DEFAULT,
            370,
            0.0,
        );
        paint_iso_top(
            pb,
            proj,
            u + 0.16,
            v + 0.16,
            du - 0.32,
            dv - 0.32,
            h_base + rim_h + 0.4,
            &TIMBER,
            TopStyle::Wood,
            371,
            MAT_DEFAULT,
            -0.004,
        );
        paint_iso_box(
            pb,
            proj,
            u + 0.24,
            v + 0.22,
            1.85,
            0.36,
            h_base + rim_h + 0.5,
            h_base + rim_h + 6.8,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            372,
            -0.006,
        );
        paint_iso_box(
            pb,
            proj,
            u + 0.80,
            v + 1.05,
            1.05,
            0.55,
            h_base + rim_h + 0.5,
            h_base + rim_h + 3.8,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            373,
            -0.006,
        );
        let (dx, dy) = proj.iso(u + 1.32, v + 1.32, h_base + rim_h + 4.8);
        pb.brush.depth = iso_depth(u + 1.32, v + 1.32, h_base + rim_h + 6.5, -0.008);
        pb.brush.emis = 165;
        pb.brush.mat = MAT_UNLIT;
        pb.brush.ztest = false;
        pb.set_normal(N_TOP);
        pb.fill_rect(dx - 2, dy - 1, 5, 3, 0xffe494);
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.brush.ztest = true;
        paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 4.0, true, 10, 7, 0xffe290, lamps_on);
        paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 4.0, false, 10, 7, 0xffe290, lamps_on);
        return;
    }

    paint_iso_box(
        pb,
        proj,
        u,
        v,
        du,
        dv,
        h_base,
        h_base + wall_h,
        Some(&PLASTER),
        &PLASTER,
        TopStyle::Stone,
        SideStyle::Plaster,
        176,
        MAT_DEFAULT,
        370,
        0.0,
    );
    paint_hip_roof(pb, proj, u - 0.18, v - 0.18, du + 0.36, dv + 0.36, h_base + wall_h - 1.0, 9.0);
    paint_iso_box(
        pb,
        proj,
        u + 0.42,
        v + 0.38,
        du - 0.84,
        dv - 0.76,
        h_base + wall_h + 5.0,
        h_base + wall_h + 15.0,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        176,
        MAT_DEFAULT,
        374,
        -0.004,
    );
    paint_hip_roof(pb, proj, u + 0.22, v + 0.18, du - 0.44, dv - 0.36, h_base + wall_h + 14.5, 11.0);

    paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 6.0, true, 10, 9, 0xffe290, lamps_on);
    paint_iso_window(pb, proj, u + 1.35, v + dv, h_base + 1.0, true, 10, 14, 0x3b2618, false);
    paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 6.0, false, 11, 9, 0xffe290, lamps_on);
    paint_iso_window(pb, proj, u + 0.82, v + dv - 0.38, h_base + wall_h + 7.5, true, 9, 6, 0xffe698, lamps_on);
}

/// Paints the Guild Hall (档案厅) on the East Bank with optional cutaway roof.
pub fn paint_guild_hall(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool, cutaway: bool) {
    let du = 2.6_f32;
    let dv = 2.1_f32;
    let wall_h = 20.0_f32;

    if cutaway {
        let rim_h = 13.0_f32;
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            du,
            dv,
            h_base,
            h_base + rim_h,
            Some(&PLASTER),
            &PLASTER,
            TopStyle::Stone,
            SideStyle::Plaster,
            176,
            MAT_DEFAULT,
            380,
            0.0,
        );
        paint_iso_top(
            pb,
            proj,
            u + 0.16,
            v + 0.16,
            du - 0.32,
            dv - 0.32,
            h_base + rim_h + 0.4,
            &STONE,
            TopStyle::Stone,
            381,
            MAT_DEFAULT,
            -0.004,
        );
        paint_iso_box(
            pb,
            proj,
            u + 0.65,
            v + 0.65,
            1.30,
            0.75,
            h_base + rim_h + 0.5,
            h_base + rim_h + 4.0,
            Some(&CRIMSON),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            382,
            -0.006,
        );
        paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 4.0, true, 10, 7, 0xffd87c, lamps_on);
        paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 4.0, false, 10, 7, 0xffd87c, lamps_on);
        return;
    }

    paint_iso_box(
        pb,
        proj,
        u,
        v,
        du,
        dv,
        h_base,
        h_base + wall_h,
        Some(&PLASTER),
        &PLASTER,
        TopStyle::Stone,
        SideStyle::Plaster,
        176,
        MAT_DEFAULT,
        380,
        0.0,
    );
    paint_hip_roof(pb, proj, u - 0.22, v - 0.22, du + 0.44, dv + 0.44, h_base + wall_h, 14.0);
    paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 6.0, true, 10, 9, 0xffdc80, lamps_on);
    paint_iso_window(pb, proj, u + 1.38, v + dv, h_base + 1.0, true, 10, 14, 0x382416, false);
    paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 6.0, false, 11, 9, 0xffdc80, lamps_on);
}

/// Paints the Granary / Warehouse (粮仓货栈) with stacked timber cargo crates.
pub fn paint_warehouse(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let du = 2.2_f32;
    let dv = 2.0_f32;
    let wall_h = 18.0_f32;
    paint_iso_box(
        pb,
        proj,
        u,
        v,
        du,
        dv,
        h_base,
        h_base + wall_h,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        176,
        MAT_DEFAULT,
        390,
        0.0,
    );
    paint_hip_roof(pb, proj, u - 0.18, v - 0.18, du + 0.36, dv + 0.36, h_base + wall_h, 12.0);
    paint_iso_window(pb, proj, u + 0.32, v + dv, h_base + 6.0, true, 9, 8, 0xffca68, lamps_on);
    paint_iso_window(pb, proj, u + 1.15, v + dv, h_base + 1.0, true, 10, 12, 0x2f1d12, false);
    paint_iso_box(
        pb,
        proj,
        u - 0.48,
        v + 1.25,
        0.45,
        0.45,
        h_base,
        h_base + 5.5,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        140,
        MAT_DEFAULT,
        392,
        0.0,
    );
    paint_iso_box(
        pb,
        proj,
        u - 0.45,
        v + 0.72,
        0.42,
        0.42,
        h_base,
        h_base + 4.5,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        140,
        MAT_DEFAULT,
        393,
        0.0,
    );
}

/// Paints the Waterside Jiangnan Pavilion (临水江南凉亭) with crimson lacquered pillars & upturned eaves.
pub fn paint_waterside_pavilion(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let du = 2.0_f32;
    let dv = 2.0_f32;
    paint_iso_box(
        pb,
        proj,
        u,
        v,
        du,
        dv,
        h_base,
        h_base + 3.5,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        176,
        MAT_DEFAULT,
        400,
        0.0,
    );
    for (pu, pv) in [
        (u + 0.18, v + 0.18),
        (u + du - 0.36, v + 0.18),
        (u + 0.18, v + dv - 0.36),
        (u + du - 0.36, v + dv - 0.36),
    ] {
        paint_iso_box(
            pb,
            proj,
            pu,
            pv,
            0.18,
            0.18,
            h_base + 3.5,
            h_base + 18.0,
            Some(&CRIMSON),
            &CRIMSON,
            TopStyle::Fallow,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            401,
            -0.002,
        );
    }
    paint_hip_roof(pb, proj, u - 0.28, v - 0.28, du + 0.56, dv + 0.56, h_base + 17.5, 13.5);
    let (fx, fy) = proj.iso(u + du * 0.5, v + dv * 0.5, h_base + 31.5);
    pb.brush.depth = iso_depth(u + du * 0.5, v + dv * 0.5, h_base + 33.0, -0.009);
    pb.brush.emis = if lamps_on { 120 } else { 0 };
    pb.brush.ztest = false;
    pb.fill_rect(fx - 1, fy - 2, 3, 3, WARM[2]);
    if lamps_on {
        let (lx, ly) = proj.iso(u + du * 0.5, v + dv * 0.5, h_base + 13.5);
        pb.brush.depth = iso_depth(u + du * 0.5, v + dv * 0.5, h_base + 16.0, -0.008);
        pb.brush.emis = 160;
        pb.fill_rect(lx - 1, ly, 3, 3, 0xffe288);
    }
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Paints the Courtyard Notice Board (工单牌楼) with pinned colored ticket notes.
pub fn paint_notice_board(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32) {
    paint_iso_box(
        pb,
        proj,
        u,
        v,
        1.35,
        0.30,
        h_base,
        h_base + 11.5,
        Some(&SLATE),
        &TIMBER,
        TopStyle::Stone,
        SideStyle::Plank,
        140,
        MAT_DEFAULT,
        410,
        0.0,
    );
    let (bx, by) = proj.iso(u + 0.35, v + 0.30, h_base + 7.0);
    pb.brush.depth = iso_depth(u + 0.35, v + 0.30, h_base + 11.0, -0.007);
    pb.brush.ztest = false;
    pb.fill_rect(bx, by, 4, 3, 0xf2e4c8);
    pb.fill_rect(bx + 5, by + 2, 4, 3, 0xffd274);
    pb.fill_rect(bx + 10, by + 4, 3, 3, 0xf08c84);
    pb.brush.ztest = true;
}

/// Paints a stone farm well (青石水井) with timber canopy beside the West Farm beds.
pub fn paint_farm_well(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32) {
    paint_iso_box(
        pb,
        proj,
        u,
        v,
        0.85,
        0.85,
        h_base,
        h_base + 5.0,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        140,
        MAT_DEFAULT,
        420,
        0.0,
    );
    paint_iso_top(
        pb,
        proj,
        u + 0.16,
        v + 0.16,
        0.53,
        0.53,
        h_base + 5.2,
        &WATER,
        TopStyle::Water,
        421,
        MAT_DEFAULT,
        -0.003,
    );
    paint_iso_box(
        pb,
        proj,
        u + 0.05,
        v + 0.35,
        0.12,
        0.12,
        h_base + 5.0,
        h_base + 12.5,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        0,
        MAT_DEFAULT,
        422,
        -0.004,
    );
    paint_iso_box(
        pb,
        proj,
        u + 0.68,
        v + 0.35,
        0.12,
        0.12,
        h_base + 5.0,
        h_base + 12.5,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        0,
        MAT_DEFAULT,
        423,
        -0.004,
    );
    paint_hip_roof(pb, proj, u - 0.10, v - 0.05, 1.05, 0.95, h_base + 12.0, 4.5);
}

/// Bakes the entire static grand `20.0 × 17.5` 2:1 isometric Jiangnan water-town island into `pb`:
/// West Village farmland, North Courtyard (Study + Library + Notice Board), Central Grand Canal
/// spanned by two arched stone footbridges, and East Bank Market Town (Waterwheel Workshop + Radio Mast
/// + Guild Hall + Granary Warehouse + Twin Stalls + Waterside Pavilion + Peach & Willow Groves).
pub fn bake_static_courtyard(pb: &mut PixelBuf, proj: &IsoProj, tod: TimeOfDay, plot_stages: &[PlotStage], cutaway: bool) {
    let lamps_on = !matches!(tod, TimeOfDay::Noon);
    let sky = sky_for_tod(tod);
    paint_sky_backdrop(pb, &sky);

    // 1. Grand 20.0 × 17.5 cutaway floating island cliff slabs (West Bank, Central Canal Basin, East Bank)
    paint_iso_box(
        pb,
        proj,
        0.0,
        0.0,
        10.6,
        17.5,
        -14.0,
        4.0,
        Some(&MEADOW),
        &CLIFF,
        TopStyle::Grass,
        SideStyle::Cliff,
        0,
        MAT_DEFAULT,
        10,
        0.0,
    );
    // Central Grand Jiangnan Canal slicing all the way from v=0.0 to v=17.5 with translucent cutaway water edge
    paint_iso_box(
        pb,
        proj,
        10.6,
        0.0,
        2.8,
        17.5,
        -14.0,
        0.0,
        Some(&WATER),
        &CLIFF,
        TopStyle::Water,
        SideStyle::Cliff,
        0,
        MAT_WATER,
        12,
        0.0,
    );
    paint_iso_box(
        pb,
        proj,
        10.6,
        0.0,
        2.8,
        17.5,
        0.0,
        2.5,
        Some(&WATER),
        &WATER,
        TopStyle::Water,
        SideStyle::WaterEdge,
        0,
        MAT_WATER,
        13,
        -0.0005,
    );
    // East Bank Water-Town cliff slab
    paint_iso_box(
        pb,
        proj,
        13.4,
        0.0,
        6.6,
        17.5,
        -14.0,
        4.0,
        Some(&MEADOW),
        &CLIFF,
        TopStyle::Grass,
        SideStyle::Cliff,
        0,
        MAT_DEFAULT,
        15,
        0.0,
    );

    // Stone quay walls lining both banks of the canal
    paint_iso_box(
        pb,
        proj,
        10.25,
        0.0,
        0.35,
        17.5,
        2.0,
        4.4,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        140,
        MAT_DEFAULT,
        16,
        0.0,
    );
    paint_iso_box(
        pb,
        proj,
        13.4,
        0.0,
        0.35,
        17.5,
        2.0,
        4.4,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        140,
        MAT_DEFAULT,
        17,
        0.0,
    );

    // 2. Upper North Courtyard Terrace (West Bank, h=10) + Flagstone Plaza + Twin Staircases + Balustrades
    paint_iso_box(
        pb,
        proj,
        0.0,
        0.0,
        10.35,
        6.6,
        4.0,
        10.0,
        Some(&MEADOW),
        &STONE,
        TopStyle::Grass,
        SideStyle::Block,
        176,
        MAT_DEFAULT,
        20,
        0.0,
    );
    paint_iso_top(pb, proj, 0.6, 3.6, 9.4, 2.6, 10.2, &STONE, TopStyle::Stone, 21, MAT_DEFAULT, 0.0);
    paint_iso_top(pb, proj, 4.0, 0.7, 1.3, 5.4, 10.2, &STONE, TopStyle::Stone, 22, MAT_DEFAULT, 0.0);
    paint_iso_top(pb, proj, 8.0, 0.7, 2.0, 5.4, 10.2, &STONE, TopStyle::Stone, 23, MAT_DEFAULT, 0.0);
    // Stone stairs descending to West Farm
    for (st_u, st_v0, h_top, seed) in [(4.2, 6.6, 8.0, 24), (4.2, 7.0, 6.0, 25), (8.4, 6.6, 8.0, 26), (8.4, 7.0, 6.0, 27)] {
        paint_iso_box(
            pb,
            proj,
            st_u,
            st_v0,
            1.4,
            0.42,
            4.0,
            h_top,
            Some(&STONE),
            &STONE,
            TopStyle::Stone,
            SideStyle::Block,
            176,
            MAT_DEFAULT,
            seed,
            0.0,
        );
    }
    // Carved stone balustrade segments along courtyard drop-off
    for (bu, bdu, seed) in [(0.15, 3.85, 28), (5.8, 2.4, 29)] {
        paint_iso_box(
            pb,
            proj,
            bu,
            6.32,
            bdu,
            0.24,
            10.0,
            13.0,
            Some(&STONE),
            &STONE,
            TopStyle::Stone,
            SideStyle::Block,
            176,
            MAT_DEFAULT,
            seed,
            0.0,
        );
    }

    // 3. Upper East Workshop & Guild Terrace (East Bank, h=10) + Stairs to Market Square
    paint_iso_box(
        pb,
        proj,
        13.7,
        0.0,
        6.3,
        7.2,
        4.0,
        10.0,
        Some(&MEADOW),
        &STONE,
        TopStyle::Grass,
        SideStyle::Block,
        176,
        MAT_DEFAULT,
        30,
        0.0,
    );
    paint_iso_top(pb, proj, 13.9, 3.4, 5.7, 3.5, 10.2, &STONE, TopStyle::Stone, 31, MAT_DEFAULT, 0.0);
    paint_iso_box(
        pb,
        proj,
        15.0,
        7.2,
        1.5,
        0.42,
        4.0,
        8.0,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        176,
        MAT_DEFAULT,
        32,
        0.0,
    );
    paint_iso_box(
        pb,
        proj,
        15.0,
        7.62,
        1.5,
        0.42,
        4.0,
        6.0,
        Some(&STONE),
        &STONE,
        TopStyle::Stone,
        SideStyle::Block,
        176,
        MAT_DEFAULT,
        33,
        0.0,
    );

    // 4. Lower Terraces: West Farm gravel lanes, East Market cobblestone plaza, Wooden Canal Docks
    paint_iso_top(pb, proj, 0.35, 7.05, 9.7, 9.55, 4.15, &PATH, TopStyle::Path, 34, MAT_DEFAULT, 0.0);
    paint_iso_top(pb, proj, 13.85, 7.6, 5.7, 5.5, 4.15, &STONE, TopStyle::Stone, 35, MAT_DEFAULT, 0.0);
    // West Farm Dock & East Market Dock jutting onto the canal
    paint_iso_box(
        pb,
        proj,
        10.1,
        14.3,
        1.1,
        1.2,
        2.0,
        4.1,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        176,
        MAT_DEFAULT,
        36,
        0.0,
    );
    paint_iso_box(
        pb,
        proj,
        12.8,
        8.5,
        1.0,
        1.1,
        2.0,
        4.1,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        176,
        MAT_DEFAULT,
        37,
        0.0,
    );
    // Rustic timber fence along West Farm cliff rim
    for k in 0..5_i32 {
        paint_iso_box(
            pb,
            proj,
            0.20,
            7.8 + k as f32 * 1.75,
            0.14,
            1.4,
            4.0,
            7.5,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            0,
            MAT_DEFAULT,
            38 + k as u32,
            0.0,
        );
    }

    // 5. Dynamic 9..=24 raised 2:1 isometric timber farm beds across the West Farm!
    let total = plot_stages.len().clamp(1, 24);
    for (idx, &stage) in plot_stages.iter().take(24).enumerate() {
        let (pu, pv, pdu, pdv) = plot_iso_rect(idx, total);
        let is_dry = matches!(stage, PlotStage::Asking | PlotStage::Conflict | PlotStage::Failed);
        let is_empty = matches!(stage, PlotStage::Empty);
        paint_iso_box(
            pb,
            proj,
            pu,
            pv,
            pdu,
            pdv,
            4.0,
            5.8,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            176,
            MAT_DEFAULT,
            60 + idx as u32,
            0.0,
        );
        paint_iso_top(
            pb,
            proj,
            pu + 0.10,
            pv + 0.10,
            (pdu - 0.20).max(0.25),
            (pdv - 0.20).max(0.25),
            6.0,
            if is_dry { &SOIL_DR } else { &SOIL },
            if is_empty {
                TopStyle::Fallow
            } else if is_dry {
                TopStyle::SoilDry
            } else {
                TopStyle::Soil
            },
            70 + idx as u32,
            MAT_DEFAULT,
            0.0,
        );
    }

    // 6. Full Jiangnan Water-Town Architecture (8 distinct landmarks!)
    // North Courtyard (West Bank)
    paint_jiangnan_study(pb, proj, 0.9, 0.85, 10.0, lamps_on, cutaway);
    paint_jiangnan_library(pb, proj, 5.1, 0.95, 10.0, lamps_on, cutaway);
    paint_notice_board(pb, proj, 8.4, 3.6, 10.0);
    paint_farm_well(pb, proj, 9.15, 7.6, 4.0);
    // East Bank Upper Terrace
    paint_iso_workshop(pb, proj, 14.1, 0.9, 10.0, lamps_on, cutaway);
    paint_guild_hall(pb, proj, 14.1, 4.5, 10.0, lamps_on, cutaway);
    // East Bank Market & Blossom Peninsula
    paint_warehouse(pb, proj, 17.1, 7.9, 4.0, lamps_on);
    paint_iso_stall(pb, proj, 14.15, 8.2, 4.0, false);
    paint_iso_stall(pb, proj, 14.15, 10.35, 4.0, true);
    paint_waterside_pavilion(pb, proj, 15.3, 13.4, 4.0, lamps_on);

    // 7. Twin Arched Stone Footbridges across the Grand Central Canal + Carved Stone Lanterns
    paint_iso_bridge(pb, proj, 10.4, 4.7, 2.5, lamps_on);
    paint_iso_bridge(pb, proj, 10.4, 11.9, 2.5, lamps_on);

    for (lu, lv, lh) in [
        (4.3_f32, 6.0_f32, 10.0_f32),
        (8.6, 6.0, 10.0),
        (10.0, 11.4, 4.0),
        (13.9, 6.7, 10.0),
        (14.0, 13.2, 4.0),
        (17.9, 13.1, 4.0),
    ] {
        paint_iso_lantern(pb, proj, lu, lv, lh, lamps_on);
    }

    // 8. Lush Jiangnan Flora: Peach Blossom Orchards, Emerald Bamboo Groves & Riverside Weeping Willows
    for (tu, tv, th, kind, seed) in [
        (0.55_f32, 4.5_f32, 10.0_f32, TreeKind::Blossom, 201_u32),
        (4.4, 0.65, 10.0, TreeKind::Bamboo, 202),
        (8.4, 0.65, 10.0, TreeKind::Bamboo, 203),
        (9.7, 1.5, 10.0, TreeKind::Willow, 204),
        (0.8, 16.6, 4.0, TreeKind::Blossom, 205),
        (9.7, 16.3, 4.0, TreeKind::Willow, 206),
        (18.0, 1.2, 10.0, TreeKind::Bamboo, 207),
        (18.4, 4.8, 10.0, TreeKind::Blossom, 208),
        (18.6, 11.6, 4.0, TreeKind::Bamboo, 209),
        (14.2, 15.8, 4.0, TreeKind::Willow, 210),
        (18.4, 15.2, 4.0, TreeKind::Blossom, 211),
        (17.2, 16.5, 4.0, TreeKind::Blossom, 212),
    ] {
        paint_iso_tree(pb, proj, tu, tv, th, kind, seed);
    }

    // Subtle 2px pastel wildflowers on meadow edges
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.brush.ztest = false;
    for (fu, fv, fh, fc) in [
        (0.45_f32, 6.95_f32, 4.0_f32, 0xffe898_u32),
        (3.2, 16.7, 4.0, 0xf8c0ce),
        (6.4, 16.8, 4.0, 0xfff4d0),
        (18.9, 6.5, 10.0, 0xf8c0ce),
        (14.6, 16.8, 4.0, 0xffe898),
        (19.2, 14.0, 4.0, 0xf8c0ce),
    ] {
        let (fx, fy) = proj.iso(fu, fv, fh);
        pb.brush.depth = iso_depth(fu, fv, fh + 1.0, -0.002);
        pb.fill_rect(fx, fy, 2, 2, fc);
    }
    pb.brush.ztest = true;

    pb.bake_occlusion();
}
