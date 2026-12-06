//! Additional Jiangnan water-town landmarks for the expanded `20.0 × 17.5` island:
//! Two-tier Library Pavilion (藏书阁 · 重檐歇山顶), Guild Hall (档案厅),
//! Granary Warehouse (粮仓货栈), Waterside Pavilion (临水八角凉亭),
//! Courtyard Notice Board (工单牌楼), and rustic Farm Well (水井).

use super::gbuf::{
    CRIMSON, IsoProj, MAT_DEFAULT, MAT_UNLIT, N_TOP, PLASTER, PixelBuf, SLATE, STONE, TIMBER, WARM, WATER, iso_depth, paint_hip_roof as vp_paint_hip_roof,
};
use super::iso_art::{SideStyle, TopStyle, paint_iso_box, paint_iso_top};
use super::iso_buildings::paint_iso_window;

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
