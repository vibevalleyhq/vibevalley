//! Crisp 2:1 isometric pixel-art painting kit (per-pixel isometric depth Z + 28×14 tiles).
//! Zero z-clipping, airtight tile roofs, exact 2:1 pixel diagonals, authentic Jiangnan architecture.

use super::gbuf::{Brush, GBuffer, MaterialKind, OCC_CAST, hash2, value_noise};
use super::palette::{IRON, PLASTER, SLATE, STONE, TIMBER, WARM};

pub const TILE_W: f32 = 28.0;
pub const TILE_H: f32 = 14.0;
pub const ORIGIN_X: f32 = 242.0;
pub const ORIGIN_Y: f32 = 58.0;

pub const N_TOP: [f32; 2] = [0.0, -0.84];
pub const N_LEFT: [f32; 2] = [-0.76, 0.24];
pub const N_RIGHT: [f32; 2] = [0.76, 0.24];
pub const N_ROOF_L: [f32; 2] = [-0.54, -0.74];
pub const N_ROOF_R: [f32; 2] = [0.54, -0.74];

/// Exact 2:1 isometric projection: grid `(u, v, height_px)` -> art pixel `(sx, sy)`.
#[inline]
pub fn iso(u: f32, v: f32, h: f32) -> (i32, i32) {
    (
        (ORIGIN_X + (u - v) * (TILE_W * 0.5)).round() as i32,
        (ORIGIN_Y + (u + v) * (TILE_H * 0.5) - h).round() as i32,
    )
}

/// Floating-point 2:1 isometric projection for smooth anchor placement.
#[inline]
pub fn iso_f(u: f32, v: f32, h: f32) -> (f32, f32) {
    (ORIGIN_X + (u - v) * (TILE_W * 0.5), ORIGIN_Y + (u + v) * (TILE_H * 0.5) - h)
}

/// Inverse 2:1 isometric projection at elevation `h` -> floating grid `(u, v)`.
#[inline]
pub fn screen_to_iso(sx: f32, sy: f32, h: f32) -> (f32, f32) {
    let dx = (sx - ORIGIN_X) / (TILE_W * 0.5);
    let dy = (sy + h - ORIGIN_Y) / (TILE_H * 0.5);
    ((dx + dy) * 0.5, (dy - dx) * 0.5)
}

/// Per-pixel exact isometric depth `z` from `(u + v)` and height `h` (smaller `z` = nearer camera).
#[inline]
pub fn iso_z(u: f32, v: f32, h: f32, bias: f32) -> f32 {
    let depth = (u + v) * 0.0085 + (h + 16.0) * 0.00085;
    (0.58 - depth + bias).clamp(0.22, 0.60)
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TopStyle {
    Grass,
    Stone,
    Path,
    Soil,
    SoilDry,
    Fallow,
    Wood,
    Water,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum SideStyle {
    Block,
    Cliff,
    Plank,
    Plaster,
    WaterEdge,
}

pub struct IsoBoxSpec<'a> {
    pub u: f32,
    pub v: f32,
    pub du: f32,
    pub dv: f32,
    pub h0: f32,
    pub h1: f32,
    pub top_ramp: Option<&'a [u32]>,
    pub side_ramp: &'a [u32],
    pub top_style: TopStyle,
    pub side_style: SideStyle,
    pub occ: u8,
    pub mat: MaterialKind,
    pub seed: u32,
    pub z_bias: f32,
}

/// Paints a crisp 2:1 isometric top diamond with per-pixel isometric depth Z.
#[allow(clippy::too_many_arguments)]
pub fn paint_iso_top(pb: &mut GBuffer, u: f32, v: f32, du: f32, dv: f32, h: f32, ramp: &[u32], style: TopStyle, seed: u32, mat: MaterialKind, z_bias: f32) {
    let (_, y_top) = iso(u, v, h);
    let (x_right, _) = iso(u + du, v, h);
    let (x_left, _) = iso(u, v + dv, h);
    let (_, y_bot) = iso(u + du, v + dv, h);

    let min_x = (x_left - 1).max(0);
    let max_x = (x_right + 1).min(pb.w as i32 - 1);
    let min_y = (y_top - 1).max(0);
    let max_y = (y_bot + 1).min(pb.h as i32 - 1);
    let max_idx = ramp.len().saturating_sub(1);

    pb.brush = Brush {
        z: 0.5,
        nx: N_TOP[0],
        ny: N_TOP[1],
        occ: 0,
        emis: 0,
        mat,
        ztest: true,
    };

    for sy in min_y..=max_y {
        for sx in min_x..=max_x {
            let (gu, gv) = screen_to_iso(sx as f32 + 0.5, sy as f32 + 0.5, h);
            if gu < u || gu >= u + du || gv < v || gv >= v + dv {
                continue;
            }
            let lu = gu - u;
            let lv = gv - v;
            let fu = lu - lu.floor();
            let fv = lv - lv.floor();
            let ti = gu.floor() as i32;
            let tj = gv.floor() as i32;
            let edge_rim = lu < 0.06 || lv < 0.06;
            let edge_bot = lu > du - 0.06 || lv > dv - 0.06;

            let step: i32 = match style {
                TopStyle::Grass => {
                    let n = value_noise(gu * 0.5, gv * 0.5, seed);
                    let mut s = if n > 0.62 {
                        3
                    } else if n < 0.28 {
                        1
                    } else {
                        2
                    };
                    if hash2(sx >> 1, sy, seed + 7) > 0.91 {
                        s = (s + 1).min(4);
                    }
                    if edge_rim && hash2(sx, sy, seed + 13) > 0.35 {
                        s = (s + 1).min(3);
                    }
                    s
                }
                TopStyle::Stone => {
                    let seam = fu < 0.065 || fv < 0.065;
                    let h_tile = hash2(ti, tj, seed);
                    let drift = if h_tile < 0.26 {
                        -1
                    } else if h_tile > 0.72 {
                        1
                    } else {
                        0
                    };
                    let mut s = if seam { 1 } else { 2 + drift };
                    if !seam && (fu < 0.13 || fv < 0.13) {
                        s = (s + 1).min(4);
                    }
                    s
                }
                TopStyle::Path => {
                    let n = value_noise(gu, gv, seed + 3);
                    let s = if n > 0.58 {
                        3
                    } else if n < 0.32 {
                        1
                    } else {
                        2
                    };
                    if edge_rim || edge_bot { 1 } else { s }
                }
                TopStyle::Soil | TopStyle::SoilDry => {
                    let furrow = ((lv * 4.0).floor() as i32) % 2 == 0;
                    let sub = lv * 4.0 - (lv * 4.0).floor();
                    let mut s = if furrow { if sub < 0.35 { 3 } else { 2 } } else { 1 };
                    if hash2(sx >> 1, sy, seed + 5) > 0.88 {
                        s = (s - 1).max(0);
                    }
                    s
                }
                TopStyle::Fallow => {
                    let border = lu < 0.18 || lv < 0.18 || lu > du - 0.18 || lv > dv - 0.18;
                    if border { 1 } else { 2 }
                }
                TopStyle::Wood => {
                    let plank = (lv * 4.0).floor() as i32;
                    let seam = (lv * 4.0 - plank as f32) < 0.11;
                    if seam { 0 } else { 2 + i32::from(hash2(plank, ti, seed) > 0.65) }
                }
                TopStyle::Water => {
                    let bank = lu < 0.20 || lv < 0.20 || lu > du - 0.20 || lv > dv - 0.20;
                    if edge_rim {
                        3
                    } else if bank {
                        2
                    } else {
                        1
                    }
                }
            };

            pb.brush.z = iso_z(gu, gv, h, z_bias);
            pb.put(sx, sy, ramp[(step.clamp(0, max_idx as i32)) as usize]);
        }
    }
}

/// Paints a crisp 2:1 isometric prism with per-pixel depth Z on all 3 visible faces (Top + SW + SE).
pub fn paint_iso_box(pb: &mut GBuffer, spec: &IsoBoxSpec<'_>) {
    let h = ((spec.h1 - spec.h0).round() as i32).max(1);
    let max_idx = spec.side_ramp.len().saturating_sub(1) as i32;

    if let Some(top_ramp) = spec.top_ramp {
        paint_iso_top(
            pb,
            spec.u,
            spec.v,
            spec.du,
            spec.dv,
            spec.h1,
            top_ramp,
            spec.top_style,
            spec.seed,
            spec.mat,
            spec.z_bias,
        );
    }

    // Left (SW) vertical face: (u, v+dv) -> (u+du, v+dv)
    let (lx0, ly0) = iso(spec.u, spec.v + spec.dv, spec.h1);
    let (lx1, ly1) = iso(spec.u + spec.du, spec.v + spec.dv, spec.h1);
    let l_span = (lx1 - lx0).max(1);
    pb.brush = Brush {
        z: 0.5,
        nx: N_LEFT[0],
        ny: N_LEFT[1],
        occ: spec.occ,
        emis: 0,
        mat: spec.mat,
        ztest: true,
    };
    for i in 0..=l_span {
        let t = i as f32 / l_span as f32;
        let gu = spec.u + spec.du * t;
        let gv = spec.v + spec.dv;
        let x = lx0 + i;
        let y_top = (ly0 as f32 + (ly1 - ly0) as f32 * t).round() as i32;
        for j in 0..h {
            let y = y_top + j;
            let cur_h = spec.h1 - j as f32;
            let step = side_step(spec.side_style, i, j, l_span, h, spec.seed, false);
            pb.brush.z = iso_z(gu, gv, cur_h, spec.z_bias - 0.001);
            pb.put(x, y, spec.side_ramp[step.clamp(0, max_idx) as usize]);
        }
    }

    // Right (SE) vertical face: (u+du, v+dv) -> (u+du, v)
    let (rx0, ry0) = iso(spec.u + spec.du, spec.v + spec.dv, spec.h1);
    let (rx1, ry1) = iso(spec.u + spec.du, spec.v, spec.h1);
    let r_span = (rx1 - rx0).max(1);
    pb.brush.nx = N_RIGHT[0];
    pb.brush.ny = N_RIGHT[1];
    for i in 0..=r_span {
        let t = i as f32 / r_span as f32;
        let gu = spec.u + spec.du;
        let gv = spec.v + spec.dv * (1.0 - t);
        let x = rx0 + i;
        let y_top = (ry0 as f32 + (ry1 - ry0) as f32 * t).round() as i32;
        for j in 0..h {
            let y = y_top + j;
            let cur_h = spec.h1 - j as f32;
            let step = side_step(spec.side_style, i, j, r_span, h, spec.seed + 19, true);
            pb.brush.z = iso_z(gu, gv, cur_h, spec.z_bias - 0.001);
            pb.put(x, y, spec.side_ramp[step.clamp(0, max_idx) as usize]);
        }
    }
}

#[inline]
fn side_step(style: SideStyle, i: i32, j: i32, span: i32, h: i32, seed: u32, right_face: bool) -> i32 {
    match style {
        SideStyle::Block => {
            let row = j / 4;
            let seam_h = (j % 4) == 3;
            let bx = i + (row & 1) * 5;
            let seam_v = (bx % 10) == 0;
            let mut s = if seam_h || seam_v {
                1
            } else {
                2 + i32::from(hash2(bx / 10, row, seed) > 0.7)
            };
            if j == 0 {
                s = (s + 1).min(4);
            }
            s
        }
        SideStyle::Cliff => {
            if j < 2 {
                3
            } else if j < 5 {
                if right_face { 2 } else { 2 + i32::from(hash2(i >> 2, j, seed) > 0.62) }
            } else {
                let row = j / 4;
                if j % 4 == 3 || ((i + row * 4) % 10 == 0) {
                    0
                } else if right_face {
                    1
                } else {
                    1 + i32::from(hash2(i >> 3, row, seed) > 0.58)
                }
            }
        }
        SideStyle::Plank => {
            if (j % 3) == 2 {
                1
            } else {
                2 + i32::from(hash2(i >> 3, j / 3, seed) > 0.7)
            }
        }
        SideStyle::Plaster => {
            let mut s = if j >= h - 4 {
                1
            } else if j < 2 {
                2
            } else {
                3
            };
            if i <= 1 || i >= span - 1 {
                s = 1;
            }
            s
        }
        SideStyle::WaterEdge => {
            if right_face {
                if j == 0 { 2 } else { 1 }
            } else if j == 0 {
                3
            } else if j == 1 {
                2
            } else {
                1
            }
        }
    }
}

/// Paints a Jiangnan carved wooden lattice window on the SW (`left = true`) or SE (`left = false`) wall.
#[allow(clippy::too_many_arguments)]
pub fn paint_iso_window(pb: &mut GBuffer, u: f32, v: f32, h_base: f32, left: bool, w_px: i32, h_px: i32, frame_ramp: &[u32], glass_col: u32, lit: bool) {
    let (ox, oy) = iso(u, v, h_base);
    let (nx, ny) = if left { (N_LEFT[0], N_LEFT[1]) } else { (N_RIGHT[0], N_RIGHT[1]) };
    let slope = if left { 0.5f32 } else { -0.5f32 };
    let z = iso_z(
        u + if left { 0.3 } else { 0.0 },
        v + if !left { -0.3 } else { 0.0 },
        h_base + h_px as f32,
        -0.004,
    );

    for i in 0..w_px {
        let dy = (i as f32 * slope).round() as i32;
        for j in 0..h_px {
            let border = i == 0 || i == w_px - 1 || j == 0 || j == h_px - 1;
            let mullion = i == (w_px >> 1) || j == (h_px >> 1);
            if border || mullion {
                pb.brush = Brush {
                    z,
                    nx,
                    ny,
                    occ: 0,
                    emis: 0,
                    mat: MaterialKind::Matte,
                    ztest: false,
                };
                pb.put(ox + i, oy + dy - j, frame_ramp[usize::from(border)]);
            } else {
                pb.brush = Brush {
                    z,
                    nx,
                    ny,
                    occ: 0,
                    emis: if lit { 140 } else { 0 },
                    mat: MaterialKind::Matte,
                    ztest: false,
                };
                pb.put(ox + i, oy + dy - j, if lit { glass_col } else { 0x222a3a });
            }
        }
    }
    pb.brush.ztest = true;
    pb.brush.emis = 0;
}

/// Paints an authentic Jiangnan Study (白墙黛瓦马头墙 + 密实瓦片微弧屋面 + 雕花格窗 + 廊下红灯笼).
pub fn paint_jiangnan_study(pb: &mut GBuffer, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let du = 2.9f32;
    let dv = 2.4f32;
    let wall_h = 24.0f32;

    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u,
            v,
            du,
            dv,
            h0: h_base,
            h1: h_base + wall_h,
            top_ramp: Some(&PLASTER),
            side_ramp: &PLASTER,
            top_style: TopStyle::Stone,
            side_style: SideStyle::Plaster,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 301,
            z_bias: 0.0,
        },
    );

    // Stepped Jiangnan 马头墙 (Horse-Head Gables) capping both ends.
    for gu in [u - 0.08, u + du - 0.14] {
        for &(v0, v1, dh) in &[(v - 0.10, v + dv + 0.10, 6.0), (v + 0.32, v + dv - 0.32, 12.0), (v + 0.78, v + dv - 0.78, 18.0)] {
            paint_iso_box(
                pb,
                &IsoBoxSpec {
                    u: gu,
                    v: v0,
                    du: 0.24,
                    dv: v1 - v0,
                    h0: h_base + wall_h - 1.0,
                    h1: h_base + wall_h + dh,
                    top_ramp: Some(&SLATE),
                    side_ramp: &PLASTER,
                    top_style: TopStyle::Stone,
                    side_style: SideStyle::Plaster,
                    occ: OCC_CAST,
                    mat: MaterialKind::Roof,
                    seed: 305,
                    z_bias: -0.004,
                },
            );
        }
    }

    // Airtight concave Jiangnan dark-slate tile roof.
    let roof_h = 16.0f32;
    let v_mid = v + dv * 0.5;
    let steps_u = (du * 26.0).round() as i32;
    let steps_v = ((dv + 0.5) * 26.0).round() as i32;
    for iv in 0..=steps_v {
        let gv = (v - 0.25) + (iv as f32 / steps_v as f32) * (dv + 0.5);
        let dist = (gv - v_mid).abs() / (dv * 0.5 + 0.25);
        let rh = (roof_h * (1.0 - dist).max(0.0).powf(0.84)).round();
        let n = if gv < v_mid { N_ROOF_R } else { N_ROOF_L };
        for iu in 0..=steps_u {
            let gu = u + 0.10 + (iu as f32 / steps_u as f32) * (du - 0.20);
            let (sx, sy) = iso(gu, gv, h_base + wall_h + rh);
            let rib = ((iu / 4) % 2) == 0;
            let course = ((iv / 5) % 2) == 0;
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
            pb.brush = Brush {
                z: iso_z(gu, gv, h_base + wall_h + rh, -0.006),
                nx: n[0],
                ny: n[1],
                occ: OCC_CAST,
                emis: 0,
                mat: MaterialKind::Roof,
                ztest: true,
            };
            pb.put(sx, sy, SLATE[step]);
            pb.put(sx, sy + 1, SLATE[step.saturating_sub(1)]);
        }
    }

    // Ornate wooden lattice windows & carved entrance door.
    paint_iso_window(pb, u + 0.35, v + dv, h_base + 8.0, true, 11, 10, &TIMBER, 0xffe290, lamps_on);
    paint_iso_window(pb, u + 1.45, v + dv, h_base + 1.0, true, 12, 16, &TIMBER, 0x3b2618, false);
    if lamps_on {
        let (dx, dy) = iso(u + 1.8, v + dv, h_base + 7.0);
        pb.brush = Brush {
            z: iso_z(u + 1.8, v + dv, h_base + 16.0, -0.006),
            nx: N_LEFT[0],
            ny: N_LEFT[1],
            occ: 0,
            emis: 85,
            mat: MaterialKind::Matte,
            ztest: false,
        };
        pb.put(dx, dy, WARM[3]);
        pb.put(dx + 1, dy, WARM[2]);
    }
    paint_iso_window(pb, u + du, v + dv - 0.35, h_base + 8.0, false, 13, 10, &TIMBER, 0xffe290, lamps_on);

    // Hanging red porch lanterns under eaves.
    for &(lu, lv) in &[(u + 1.25, v + dv + 0.16), (u + 2.45, v + dv + 0.16)] {
        let (lx, ly) = iso(lu, lv, h_base + 19.0);
        pb.brush = Brush {
            z: iso_z(lu, lv, h_base + 26.0, -0.008),
            nx: 0.0,
            ny: 0.0,
            occ: 0,
            emis: if lamps_on { 155 } else { 0 },
            mat: MaterialKind::Matte,
            ztest: false,
        };
        pb.put(lx, ly - 2, 0x24160e);
        pb.put(lx - 1, ly, 0xd44638);
        pb.put(lx, ly, if lamps_on { 0xffe694 } else { 0xe86c58 });
        pb.put(lx + 1, ly, 0xd44638);
        pb.put(lx - 1, ly + 1, 0xb03028);
        pb.put(lx, ly + 1, if lamps_on { 0xffc664 } else { 0xd44638 });
        pb.put(lx + 1, ly + 1, 0xb03028);
        pb.put(lx, ly + 2, 0xf2c258);
    }
    pb.brush.ztest = true;
    pb.brush.emis = 0;
}

/// Paints the Timber Workshop & Radio Pavilion (木构工坊 + 屋顶电台铁塔).
pub fn paint_iso_workshop(pb: &mut GBuffer, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let du = 2.7f32;
    let dv = 2.3f32;
    let wall_h = 22.0f32;

    paint_iso_box(
        pb,
        &IsoBoxSpec {
            u,
            v,
            du,
            dv,
            h0: h_base,
            h1: h_base + wall_h,
            top_ramp: Some(&TIMBER),
            side_ramp: &TIMBER,
            top_style: TopStyle::Wood,
            side_style: SideStyle::Plank,
            occ: OCC_CAST,
            mat: MaterialKind::Matte,
            seed: 340,
            z_bias: 0.0,
        },
    );

    // Airtight pitched hip dark-slate roof with crisp tile ribs.
    let roof_h = 16.0f32;
    let u_mid = u + du * 0.5;
    let v_mid = v + dv * 0.5;
    let steps_u = ((du + 0.5) * 26.0).round() as i32;
    let steps_v = ((dv + 0.5) * 26.0).round() as i32;
    for iv in 0..=steps_v {
        let gv = (v - 0.25) + (iv as f32 / steps_v as f32) * (dv + 0.5);
        for iu in 0..=steps_u {
            let gu = (u - 0.25) + (iu as f32 / steps_u as f32) * (du + 0.5);
            let du_n = (gu - u_mid).abs() / (du * 0.5 + 0.25);
            let dv_n = (gv - v_mid).abs() / (dv * 0.5 + 0.25);
            let d = du_n.max(dv_n);
            if d > 1.02 {
                continue;
            }
            let rh = (roof_h * (1.0 - d * 0.94).max(0.0)).round();
            let n = if du_n > dv_n {
                if gu < u_mid { N_ROOF_L } else { N_ROOF_R }
            } else if gv < v_mid {
                N_ROOF_R
            } else {
                N_ROOF_L
            };
            let (sx, sy) = iso(gu, gv, h_base + wall_h + rh);
            let course = ((d * 10.0).floor() as i32) % 2 == 0;
            let step = if d < 0.13 {
                4
            } else if course {
                2
            } else {
                1
            };
            pb.brush = Brush {
                z: iso_z(gu, gv, h_base + wall_h + rh, -0.006),
                nx: n[0],
                ny: n[1],
                occ: OCC_CAST,
                emis: 0,
                mat: MaterialKind::Roof,
                ztest: true,
            };
            pb.put(sx, sy, SLATE[step]);
            pb.put(sx, sy + 1, SLATE[step.saturating_sub(1)]);
        }
    }

    paint_iso_window(pb, u + 0.35, v + dv, h_base + 7.0, true, 11, 10, &TIMBER, 0xffca68, lamps_on);
    paint_iso_window(pb, u + 1.45, v + dv, h_base + 1.0, true, 11, 15, &TIMBER, 0x301d12, false);
    paint_iso_window(pb, u + du, v + dv - 0.35, h_base + 7.0, false, 11, 10, &TIMBER, 0xffca68, lamps_on);

    // Radio lattice mast rising from north-east roof.
    let (mx, my) = iso(u + du - 0.45, v + 0.45, h_base + wall_h + 12.0);
    let z_mast = iso_z(u + du - 0.45, v + 0.45, h_base + wall_h + 38.0, -0.010);
    pb.brush = Brush {
        z: z_mast,
        nx: 0.0,
        ny: -0.5,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: false,
    };
    for j in 0..28 {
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
    pb.brush.z = z_mast - 0.002;
    pb.brush.emis = 165;
    pb.put(mx - 1, my - 29, 0xff5a48);
    pb.put(mx, my - 29, 0xffc0ae);
    pb.put(mx + 1, my - 29, 0xff5a48);
    pb.put(mx, my - 30, 0xff5a48);
    pb.brush.ztest = true;
    pb.brush.emis = 0;
}

/// Paints a crisp 2:1 isometric arched Jiangnan stone footbridge spanning the canal.
pub fn paint_iso_bridge(pb: &mut GBuffer, u: f32, v: f32, h_water: f32, lamps_on: bool) {
    let du = 2.6f32;
    let dv = 1.3f32;
    let steps_u = (du * 26.0).round() as i32;
    let steps_v = (dv * 26.0).round() as i32;

    for iu in 0..=steps_u {
        let t = iu as f32 / steps_u as f32;
        let arch_h = (t * std::f32::consts::PI).sin() * 8.0 + 3.0;
        let gu = u + t * du;
        for iv in 0..=steps_v {
            let gv = v + (iv as f32 / steps_v as f32) * dv;
            let (sx, sy) = iso(gu, gv, h_water + arch_h.round());
            let is_edge = iv <= 2 || iv >= steps_v - 2;
            let step_flag = if ((iu / 6) % 2) == 0 { 2 } else { 3 };
            let z = iso_z(gu, gv, h_water + arch_h, -0.005);
            pb.brush = Brush {
                z,
                nx: N_TOP[0],
                ny: N_TOP[1],
                occ: OCC_CAST,
                emis: 0,
                mat: MaterialKind::Matte,
                ztest: true,
            };
            pb.put(sx, sy, STONE[if is_edge { 4 } else { step_flag }]);
            pb.put(sx, sy + 1, STONE[if is_edge { 3 } else { step_flag }]);

            if iv == steps_v {
                pb.brush.z = z - 0.001;
                pb.brush.nx = N_LEFT[0];
                pb.brush.ny = N_LEFT[1];
                for k in 1..=5 {
                    pb.put(sx, sy + k, STONE[if k == 5 { 1 } else { 2 }]);
                }
                if iu % 14 == 0 {
                    for k in 1..=5 {
                        pb.put(sx, sy - k, STONE[3]);
                    }
                }
                pb.put(sx, sy - 4, STONE[4]);
            }
            if iv == 0 {
                pb.brush.z = z - 0.0005;
                pb.brush.occ = 0;
                pb.brush.nx = N_RIGHT[0];
                pb.brush.ny = N_RIGHT[1];
                if iu % 14 == 0 {
                    for k in 1..=5 {
                        pb.put(sx, sy - k, STONE[3]);
                    }
                }
                pb.put(sx, sy - 4, STONE[4]);
            }
        }
    }

    let (lx, ly) = iso(u + du * 0.5, v + dv, h_water + 16.0);
    let z_l = iso_z(u + du * 0.5, v + dv, h_water + 18.0, -0.010);
    pb.brush = Brush {
        z: z_l,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: if lamps_on { 155 } else { 0 },
        mat: MaterialKind::Matte,
        ztest: false,
    };
    pb.put(lx - 1, ly, if lamps_on { 0xffdc78 } else { STONE[2] });
    pb.put(lx, ly, if lamps_on { 0xfff8d6 } else { STONE[3] });
    pb.put(lx + 1, ly, if lamps_on { 0xffdc78 } else { STONE[2] });
    pb.brush.z = z_l - 0.001;
    pb.brush.emis = 0;
    pb.brush.occ = OCC_CAST;
    pb.put(lx - 1, ly - 1, STONE[3]);
    pb.put(lx, ly - 2, STONE[4]);
    pb.put(lx + 1, ly - 1, STONE[3]);
    pb.brush.ztest = true;
}
