//! Architectural painters for the 2:1 isometric Jiangnan courtyard:
//! White-Wall & Dark-Tile Study (白墙黛瓦马头墙 + cutaway room interior),
//! Timber Workshop (with rooftop radio lattice mast + cutaway interior),
//! and striped-awning Harvest Stall (田头小摊).

use super::gbuf::{
    CRIMSON, IRON, IsoProj, MAT_DEFAULT, MAT_ROOF, MAT_UNLIT, N_LEFT, N_RIGHT, N_ROOF_L, N_ROOF_R, N_TOP, PLASTER, PixelBuf, SLATE, STONE, TIMBER, WARM,
    iso_depth,
};
use super::iso_art::{SideStyle, TopStyle, paint_iso_box, paint_iso_top};

/// Paints a carved Jiangnan wooden lattice window on an isometric SW or SE wall.
#[allow(clippy::too_many_arguments)]
pub(super) fn paint_iso_window(
    pb: &mut PixelBuf,
    proj: &IsoProj,
    u: f32,
    v: f32,
    h_base: f32,
    left_face: bool,
    w_px: i32,
    h_px: i32,
    glass_col: u32,
    lit: bool,
) {
    let (ox, oy) = proj.iso(u, v, h_base);
    let slope = if left_face { 0.5_f32 } else { -0.5_f32 };
    let z = iso_depth(
        u + if left_face { 0.3 } else { 0.0 },
        v + if left_face { 0.0 } else { -0.3 },
        h_base + h_px as f32,
        -0.005,
    );
    pb.set_normal(if left_face { N_LEFT } else { N_RIGHT });
    pb.brush.depth = z;
    pb.brush.occ = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.brush.ztest = false;
    for i in 0..w_px {
        let dy = (i as f32 * slope).round() as i32;
        for j in 0..h_px {
            let border = i == 0 || i == w_px - 1 || j == 0 || j == h_px - 1;
            let mullion = i == (w_px >> 1) || j == (h_px >> 1);
            if border || mullion {
                pb.brush.emis = 0;
                pb.put(ox + i, oy + dy - j, TIMBER[if border { 1 } else { 0 }]);
            } else {
                pb.brush.emis = if lit { 135 } else { 0 };
                pb.put(ox + i, oy + dy - j, if lit { glass_col } else { 0x222a3a });
            }
        }
    }
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Paints the White-Wall & Dark-Tile Jiangnan Study (白墙黛瓦马头墙 + optional lifted cutaway roof!).
pub fn paint_jiangnan_study(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool, cutaway: bool) {
    let du = 2.9_f32;
    let dv = 2.4_f32;
    let wall_h = 24.0_f32;

    if cutaway {
        // Low cutaway exterior walls revealing a recessed cozy Jiangnan studio room inside!
        let rim_h = 15.0_f32;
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
            301,
            0.0,
        );
        // Recessed warm timber floorboards + crimson woven rug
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
            309,
            MAT_DEFAULT,
            -0.004,
        );
        paint_iso_top(
            pb,
            proj,
            u + 0.72,
            v + 0.70,
            du - 1.44,
            dv - 1.38,
            h_base + rim_h + 0.8,
            &CRIMSON,
            TopStyle::Fallow,
            311,
            MAT_DEFAULT,
            -0.005,
        );
        // Back wall bookshelves & timber scroll cabinet
        paint_iso_box(
            pb,
            proj,
            u + 0.24,
            v + 0.20,
            1.55,
            0.36,
            h_base + rim_h + 0.5,
            h_base + rim_h + 6.5,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            312,
            -0.006,
        );
        // Drafting desk & glowing warm workstation lantern
        paint_iso_box(
            pb,
            proj,
            u + 0.95,
            v + 1.05,
            1.05,
            0.60,
            h_base + rim_h + 0.5,
            h_base + rim_h + 4.2,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            310,
            -0.006,
        );
        let (dx, dy) = proj.iso(u + 1.48, v + 1.32, h_base + rim_h + 5.2);
        pb.brush.depth = iso_depth(u + 1.48, v + 1.32, h_base + rim_h + 7.0, -0.008);
        pb.brush.emis = 165;
        pb.brush.mat = MAT_UNLIT;
        pb.brush.ztest = false;
        pb.set_normal(N_TOP);
        pb.fill_rect(dx - 2, dy - 1, 5, 3, 0xffe494);
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.brush.ztest = true;
        // Back-edge plaster parapet cutaway rim
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            du,
            0.16,
            h_base + rim_h,
            h_base + wall_h - 2.0,
            Some(&SLATE),
            &PLASTER,
            TopStyle::Stone,
            SideStyle::Plaster,
            160,
            MAT_DEFAULT,
            302,
            -0.004,
        );
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            0.16,
            dv,
            h_base + rim_h,
            h_base + wall_h - 2.0,
            Some(&SLATE),
            &PLASTER,
            TopStyle::Stone,
            SideStyle::Plaster,
            160,
            MAT_DEFAULT,
            303,
            -0.004,
        );
        paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 4.0, true, 11, 8, 0xffe290, lamps_on);
        paint_iso_window(pb, proj, u + 1.45, v + dv, h_base + 1.0, true, 12, 12, 0x3b2618, false);
        paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 4.0, false, 13, 8, 0xffe290, lamps_on);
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
        301,
        0.0,
    );

    // Stepped Jiangnan 马头墙 (Horse-Head Gables) on both gable ends!
    for gu in [u - 0.08, u + du - 0.14] {
        for (v0, v1, dh) in [
            (v - 0.10, v + dv + 0.10, 6.0_f32),
            (v + 0.32, v + dv - 0.32, 12.0),
            (v + 0.78, v + dv - 0.78, 18.0),
        ] {
            paint_iso_box(
                pb,
                proj,
                gu,
                v0,
                0.24,
                v1 - v0,
                h_base + wall_h - 1.0,
                h_base + wall_h + dh,
                Some(&SLATE),
                &PLASTER,
                TopStyle::Stone,
                SideStyle::Plaster,
                176,
                MAT_ROOF,
                305,
                -0.004,
            );
        }
    }

    // Airtight silky concave dark-slate Jiangnan tile roof
    let roof_h = 16.0_f32;
    let v_mid = v + dv * 0.5;
    let steps_u = (du * 26.0).round() as i32;
    let steps_v = ((dv + 0.5) * 26.0).round() as i32;
    pb.brush.occ = 176;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_ROOF;
    for iv in 0..=steps_v {
        let gv = (v - 0.25) + (iv as f32 / steps_v as f32) * (dv + 0.5);
        let dist = (gv - v_mid).abs() / (dv * 0.5 + 0.25);
        let rh = (roof_h * (1.0 - dist).max(0.0).powf(0.84)).round();
        pb.set_normal(if gv < v_mid { N_ROOF_R } else { N_ROOF_L });
        for iu in 0..=steps_u {
            let gu = u + 0.10 + (iu as f32 / steps_u as f32) * (du - 0.20);
            let (sx, sy) = proj.iso(gu, gv, h_base + wall_h + rh);
            let rib = ((iu / 4) & 1) == 0;
            let course = ((iv / 5) & 1) == 0;
            let on_ridge = (gv - v_mid).abs() < 0.10;
            let on_eave = dist > 0.90;
            let step = if on_ridge {
                4
            } else if on_eave {
                1
            } else if rib || course {
                2
            } else {
                1
            };
            pb.brush.depth = iso_depth(gu, gv, h_base + wall_h + rh, -0.006);
            pb.put(sx, sy, SLATE[step]);
            pb.put(sx, sy + 1, SLATE[step.saturating_sub(1)]);
        }
    }

    // Lattice windows, carved wooden doorway & hanging red porch lanterns
    paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 8.0, true, 11, 10, 0xffe290, lamps_on);
    paint_iso_window(pb, proj, u + 1.45, v + dv, h_base + 1.0, true, 12, 16, 0x3b2618, false);
    paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 8.0, false, 13, 10, 0xffe290, lamps_on);
    if lamps_on {
        let (dx, dy) = proj.iso(u + 1.8, v + dv, h_base + 7.0);
        pb.brush.depth = iso_depth(u + 1.8, v + dv, h_base + 16.0, -0.007);
        pb.brush.emis = 80;
        pb.brush.ztest = false;
        pb.put(dx, dy, WARM[3]);
        pb.put(dx + 1, dy, WARM[2]);
    }
    for (lu, lv) in [(u + 1.25, v + dv + 0.16), (u + 2.45, v + dv + 0.16)] {
        let (lx, ly) = proj.iso(lu, lv, h_base + 19.0);
        pb.brush.depth = iso_depth(lu, lv, h_base + 26.0, -0.008);
        pb.brush.emis = if lamps_on { 145 } else { 0 };
        pb.brush.ztest = false;
        pb.put(lx, ly - 2, 0x24160e);
        pb.put(lx - 1, ly, 0xd44638);
        pb.put(lx, ly, if lamps_on { 0xffe694 } else { 0xe86c58 });
        pb.put(lx + 1, ly, 0xd44638);
        pb.put(lx - 1, ly + 1, 0xb03028);
        pb.put(lx, ly + 1, if lamps_on { 0xffc664 } else { 0xd44638 });
        pb.put(lx + 1, ly + 1, 0xb03028);
        pb.put(lx, ly + 2, 0xf2c258);
    }
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Paints the Timber Workshop & rooftop Radio Lattice Mast.
pub fn paint_iso_workshop(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool, cutaway: bool) {
    let du = 2.7_f32;
    let dv = 2.3_f32;
    let wall_h = 22.0_f32;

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
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            176,
            MAT_DEFAULT,
            340,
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
            342,
            MAT_DEFAULT,
            -0.004,
        );
        // Timber workbench + stone anvil/forge glow inside workshop
        paint_iso_box(
            pb,
            proj,
            u + 0.28,
            v + 0.28,
            1.25,
            0.55,
            h_base + rim_h + 0.5,
            h_base + rim_h + 4.8,
            Some(&TIMBER),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            140,
            MAT_DEFAULT,
            343,
            -0.006,
        );
        paint_iso_box(
            pb,
            proj,
            u + 1.55,
            v + 1.05,
            0.80,
            0.65,
            h_base + rim_h + 0.5,
            h_base + rim_h + 4.0,
            Some(&SLATE),
            &STONE,
            TopStyle::Stone,
            SideStyle::Block,
            140,
            MAT_DEFAULT,
            344,
            -0.006,
        );
        let (wx, wy) = proj.iso(u + 1.92, v + 1.35, h_base + rim_h + 5.0);
        pb.brush.depth = iso_depth(u + 1.92, v + 1.35, h_base + rim_h + 7.0, -0.008);
        pb.brush.emis = 185;
        pb.brush.mat = MAT_UNLIT;
        pb.brush.ztest = false;
        pb.set_normal(N_TOP);
        pb.fill_rect(wx - 2, wy - 1, 4, 3, 0xffb860);
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.brush.ztest = true;
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            du,
            0.16,
            h_base + rim_h,
            h_base + wall_h - 3.0,
            Some(&SLATE),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            160,
            MAT_DEFAULT,
            345,
            -0.004,
        );
        paint_iso_box(
            pb,
            proj,
            u,
            v,
            0.16,
            dv,
            h_base + rim_h,
            h_base + wall_h - 3.0,
            Some(&SLATE),
            &TIMBER,
            TopStyle::Wood,
            SideStyle::Plank,
            160,
            MAT_DEFAULT,
            346,
            -0.004,
        );
        paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 4.0, true, 11, 7, 0xffca68, lamps_on);
        paint_iso_window(pb, proj, u + 1.45, v + dv, h_base + 1.0, true, 11, 11, 0x301d12, false);
        paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 4.0, false, 11, 7, 0xffca68, lamps_on);
    } else {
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
            340,
            0.0,
        );
        let roof_h = 16.0_f32;
        let u_mid = u + du * 0.5;
        let v_mid = v + dv * 0.5;
        let steps_u = ((du + 0.5) * 26.0).round() as i32;
        let steps_v = ((dv + 0.5) * 26.0).round() as i32;
        pb.brush.occ = 176;
        pb.brush.emis = 0;
        pb.brush.mat = MAT_ROOF;
        for iv in 0..=steps_v {
            let gv = (v - 0.25) + (iv as f32 / steps_v as f32) * (dv + 0.5);
            for iu in 0..=steps_u {
                let gu = (u - 0.25) + (iu as f32 / steps_u as f32) * (du + 0.5);
                let dun = (gu - u_mid).abs() / (du * 0.5 + 0.25);
                let dvn = (gv - v_mid).abs() / (dv * 0.5 + 0.25);
                let d = dun.max(dvn);
                if d > 1.02 {
                    continue;
                }
                let rh = (roof_h * (1.0 - d * 0.94).max(0.0)).round();
                let n = if dun > dvn {
                    if gu < u_mid { N_ROOF_L } else { N_ROOF_R }
                } else if gv < v_mid {
                    N_ROOF_R
                } else {
                    N_ROOF_L
                };
                pb.set_normal(n);
                let (sx, sy) = proj.iso(gu, gv, h_base + wall_h + rh);
                let course = ((d * 10.0).floor() as i32 & 1) == 0;
                let step = if d < 0.13 {
                    4
                } else if course {
                    2
                } else {
                    1
                };
                pb.brush.depth = iso_depth(gu, gv, h_base + wall_h + rh, -0.006);
                pb.put(sx, sy, SLATE[step]);
                pb.put(sx, sy + 1, SLATE[step.saturating_sub(1)]);
            }
        }
        paint_iso_window(pb, proj, u + 0.35, v + dv, h_base + 7.0, true, 11, 10, 0xffca68, lamps_on);
        paint_iso_window(pb, proj, u + 1.45, v + dv, h_base + 1.0, true, 11, 15, 0x301d12, false);
        paint_iso_window(pb, proj, u + du, v + dv - 0.35, h_base + 7.0, false, 11, 10, 0xffca68, lamps_on);
    }

    // Rooftop radio lattice mast
    let (mx, my) = proj.iso(u + du - 0.45, v + 0.45, h_base + wall_h + 12.0);
    let z_mast = iso_depth(u + du - 0.45, v + 0.45, h_base + wall_h + 38.0, -0.010);
    pb.brush.depth = z_mast;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.ztest = false;
    pb.set_normal([0.0, -0.5]);
    for j in 0..28_i32 {
        let spread = (3.5 * (1.0 - j as f32 / 34.0)).round().max(1.0) as i32;
        pb.put(mx - spread, my - j, IRON[2]);
        pb.put(mx + spread, my - j, IRON[1]);
        if j % 5 == 0 {
            for x in -spread..=spread {
                pb.put(mx + x, my - j, IRON[2]);
            }
        } else if j % 5 == 2 {
            pb.put(mx, my - j, IRON[1]);
        }
    }
    pb.brush.depth = z_mast.saturating_sub(20);
    pb.brush.emis = 155;
    pb.put(mx - 1, my - 29, 0xff5a48);
    pb.put(mx, my - 29, 0xffc0ae);
    pb.put(mx + 1, my - 29, 0xff5a48);
    pb.put(mx, my - 30, 0xff5a48);
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

/// Paints the cozy striped-awning Harvest Stall (田头小摊 / 茶铺) on the east market bank.
pub fn paint_iso_stall(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, indigo: bool) {
    let du = 1.35_f32;
    let dv = 1.1_f32;
    paint_iso_box(
        pb,
        proj,
        u,
        v,
        du,
        dv,
        h_base,
        h_base + 7.5,
        Some(&TIMBER),
        &TIMBER,
        TopStyle::Wood,
        SideStyle::Plank,
        176,
        MAT_DEFAULT,
        360,
        0.0,
    );
    let stripe_hi = if indigo { SLATE[2] } else { CRIMSON[2] };
    let stripe_lo = if indigo { SLATE[1] } else { CRIMSON[1] };
    let steps_u = 28_i32;
    let steps_v = 22_i32;
    pb.brush.occ = 176;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_ROOF_L);
    for iv in 0..=steps_v {
        let fv = iv as f32 / steps_v as f32;
        let gv = v - 0.1 + fv * (dv + 0.2);
        let rh = 13.5 - fv * 3.0;
        for iu in 0..=steps_u {
            let fu = iu as f32 / steps_u as f32;
            let gu = u - 0.1 + fu * (du + 0.2);
            let (sx, sy) = proj.iso(gu, gv, h_base + rh);
            let stripe = ((iu / 4) & 1) == 0;
            pb.brush.depth = iso_depth(gu, gv, h_base + rh, -0.006);
            pb.put(sx, sy, if stripe { stripe_hi } else { PLASTER[4] });
            pb.put(sx, sy + 1, if stripe { stripe_lo } else { PLASTER[3] });
        }
    }
}
