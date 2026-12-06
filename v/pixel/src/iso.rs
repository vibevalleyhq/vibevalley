//! Exact 2:1 isometric projection (`IsoProj`) and crisp per-pixel-depth isometric
//! top-diamond, prism, hip-roof, and selection-outline rasterizers.

use crate::gbuf::{MAT_ROOF, MAT_UNLIT, N_LEFT, N_RIGHT, N_ROOF_L, N_ROOF_R, N_TOP, PixelBuf, hash2, value_noise};

pub const TILE_W: f32 = 28.0;
pub const TILE_H: f32 = 14.0;

/// Exact 2:1 isometric projection shared by rendering, picking, and floating UI anchors.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct IsoProj {
    pub art_w: u32,
    pub art_h: u32,
    pub origin_x: f32,
    pub origin_y: f32,
    pub tile_w: f32,
    pub tile_h: f32,
    pub h_scale: f32,
}

impl IsoProj {
    pub fn new(art_w: u32, art_h: u32, origin_x: f32, origin_y: f32, tile_w: f32, h_scale: f32) -> Self {
        let tw = tile_w.max(8.0);
        Self {
            art_w,
            art_h,
            origin_x,
            origin_y,
            tile_w: tw,
            tile_h: tw * 0.5,
            h_scale,
        }
    }

    /// Art-resolution `(art_w, art_h)` preserving viewport aspect ratio at a target vertical art height.
    pub fn art_dims_for_aspect(aspect: f32, art_h: u32, min_w: u32, max_w: u32) -> (u32, u32) {
        let raw_w = (art_h as f32 * aspect.clamp(0.75, 2.4)).round() as u32;
        let art_w = (raw_w.clamp(min_w, max_w) + 1) & !1;
        (art_w, art_h)
    }

    /// Maps `(u, v, height_px)` on the isometric grid to integer art pixels `(sx, sy)`.
    #[inline]
    pub fn iso(&self, u: f32, v: f32, h: f32) -> (i32, i32) {
        let sx = self.origin_x + (u - v) * (self.tile_w * 0.5);
        let sy = self.origin_y + (u + v) * (self.tile_h * 0.5) - h * self.h_scale;
        (sx.round() as i32, sy.round() as i32)
    }

    /// Inverse isometric projection at elevation `h` -> grid `(u, v)`.
    #[inline]
    pub fn screen_to_iso(&self, sx: f32, sy: f32, h: f32) -> (f32, f32) {
        let dx = (sx - self.origin_x) / (self.tile_w * 0.5);
        let dy = (sy + h * self.h_scale - self.origin_y) / (self.tile_h * 0.5);
        ((dx + dy) * 0.5, (dy - dx) * 0.5)
    }

    /// Projects `(u, v, h)` to normalized viewport `[0.0, 1.0]` coordinates.
    #[inline]
    pub fn to_norm(&self, u: f32, v: f32, h: f32) -> (f32, f32) {
        let (sx, sy) = self.iso(u, v, h);
        (sx as f32 / self.art_w.max(1) as f32, sy as f32 / self.art_h.max(1) as f32)
    }
}

/// Per-pixel exact isometric depth `u16` (smaller = nearer camera, `u16::MAX` = sky/empty).
#[inline]
pub fn iso_depth(u: f32, v: f32, h: f32, bias: f32) -> u16 {
    let d = 60_000.0 - ((u + v) * 1_120.0 + (h + 16.0) * 115.0) + bias * 10_000.0;
    d.clamp(1_000.0, 62_000.0) as u16
}

#[derive(Clone, Copy)]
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

#[derive(Clone, Copy)]
pub enum SideStyle {
    Block,
    Cliff,
    Plank,
    Plaster,
    WaterEdge,
}

/// Paints a crisp 2:1 isometric top diamond with per-pixel depth `iso_depth(gu, gv, h)`.
#[allow(clippy::too_many_arguments)]
pub fn paint_iso_top(
    pb: &mut PixelBuf,
    proj: &IsoProj,
    u: f32,
    v: f32,
    du: f32,
    dv: f32,
    h: f32,
    ramp: &[u32; 5],
    style: TopStyle,
    seed: u32,
    mat: u8,
    z_bias: f32,
) {
    let (_, y_top) = proj.iso(u, v, h);
    let (x_right, _) = proj.iso(u + du, v, h);
    let (x_left, _) = proj.iso(u, v + dv, h);
    let (_, y_bot) = proj.iso(u + du, v + dv, h);

    let min_x = (x_left - 1).max(0);
    let max_x = (x_right + 1).min(pb.w as i32 - 1);
    let min_y = (y_top - 1).max(0);
    let max_y = (y_bot + 1).min(pb.h as i32 - 1);

    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = mat;
    pb.set_normal(N_TOP);

    for sy in min_y..=max_y {
        for sx in min_x..=max_x {
            let (gu, gv) = proj.screen_to_iso(sx as f32 + 0.5, sy as f32 + 0.5, h);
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
                    let drift = hash2(ti, tj, seed);
                    let mut s = if seam || drift < 0.26 {
                        1
                    } else if drift > 0.72 {
                        3
                    } else {
                        2
                    };
                    if !seam && (fu < 0.13 || fv < 0.13) {
                        s = (s + 1).min(4);
                    }
                    s
                }
                TopStyle::Path => {
                    let n = value_noise(gu, gv, seed + 3);
                    if edge_rim || edge_bot {
                        1
                    } else if n > 0.58 {
                        3
                    } else if n < 0.32 {
                        1
                    } else {
                        2
                    }
                }
                TopStyle::Soil | TopStyle::SoilDry => {
                    let furrow = ((lv * 4.0).floor() as i32) & 1 == 0;
                    let sub = lv * 4.0 - (lv * 4.0).floor();
                    let mut s = if furrow { if sub < 0.35 { 3 } else { 2 } } else { 1 };
                    if hash2(sx >> 1, sy, seed + 5) > 0.88 {
                        s = (s - 1).max(0);
                    }
                    s
                }
                TopStyle::Fallow => {
                    if lu < 0.18 || lv < 0.18 || lu > du - 0.18 || lv > dv - 0.18 {
                        1
                    } else {
                        2
                    }
                }
                TopStyle::Wood => {
                    let plank = (lv * 4.0).floor() as i32;
                    let seam = (lv * 4.0 - plank as f32) < 0.11;
                    if seam {
                        0
                    } else if hash2(plank, ti, seed) > 0.65 {
                        3
                    } else {
                        2
                    }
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
            pb.brush.depth = iso_depth(gu, gv, h, z_bias);
            pb.put(sx, sy, ramp[step.clamp(0, 4) as usize]);
        }
    }
}

/// Paints a crisp 2:1 isometric prism (top + SW + SE vertical faces) with per-pixel depth and face normals.
#[allow(clippy::too_many_arguments)]
pub fn paint_iso_box(
    pb: &mut PixelBuf,
    proj: &IsoProj,
    u: f32,
    v: f32,
    du: f32,
    dv: f32,
    h0: f32,
    h1: f32,
    top_ramp: Option<&[u32; 5]>,
    side_ramp: &[u32; 5],
    top_style: TopStyle,
    side_style: SideStyle,
    occ: u8,
    mat: u8,
    seed: u32,
    z_bias: f32,
) {
    let h_px = ((h1 - h0) * proj.h_scale).round().max(1.0) as i32;
    if let Some(tr) = top_ramp {
        paint_iso_top(pb, proj, u, v, du, dv, h1, tr, top_style, seed, mat, z_bias);
    }

    let side_step = |i: i32, j: i32, span: i32, seed: u32, is_right: bool| -> usize {
        let s: i32 = match side_style {
            SideStyle::Block => {
                let row = j / 4;
                let seam_h = (j % 4) == 3;
                let bx = i + (row & 1) * 5;
                let seam_v = (bx % 10) == 0;
                let mut v = if seam_h || seam_v {
                    1
                } else if hash2(bx / 10, row, seed) > 0.7 {
                    3
                } else {
                    2
                };
                if j == 0 {
                    v = (v + 1).min(4);
                }
                v
            }
            SideStyle::Cliff => {
                if j < 2 {
                    3
                } else if j < 5 {
                    if !is_right && hash2(i >> 2, j, seed) > 0.62 { 3 } else { 2 }
                } else {
                    let row = j / 4;
                    if j % 4 == 3 || ((i + row * 4) % 10 == 0) {
                        0
                    } else if !is_right && hash2(i >> 3, row, seed) > 0.58 {
                        2
                    } else {
                        1
                    }
                }
            }
            SideStyle::Plank => {
                if j % 3 == 2 {
                    1
                } else if hash2(i >> 3, j / 3, seed) > 0.7 {
                    3
                } else {
                    2
                }
            }
            SideStyle::Plaster => {
                if i <= 1 || i >= span - 1 || j >= h_px - 4 {
                    1
                } else if j < 2 {
                    2
                } else {
                    3
                }
            }
            SideStyle::WaterEdge => {
                if j == 0 {
                    if is_right { 2 } else { 3 }
                } else if j == 1 && !is_right {
                    2
                } else {
                    1
                }
            }
        };
        s.clamp(0, 4) as usize
    };

    // SW (left) vertical face
    let (lx0, ly0) = proj.iso(u, v + dv, h1);
    let (lx1, ly1) = proj.iso(u + du, v + dv, h1);
    let l_span = (lx1 - lx0).max(1);
    pb.brush.occ = occ;
    pb.brush.emis = 0;
    pb.brush.mat = mat;
    pb.set_normal(N_LEFT);
    for i in 0..=l_span {
        let t = i as f32 / l_span as f32;
        let gu = u + du * t;
        let gv = v + dv;
        let x = lx0 + i;
        let y_top = (ly0 as f32 + (ly1 - ly0) as f32 * t).round() as i32;
        for j in 0..h_px {
            let cur_h = h1 - (j as f32 / proj.h_scale.max(0.5));
            pb.brush.depth = iso_depth(gu, gv, cur_h, z_bias - 0.001);
            pb.put(x, y_top + j, side_ramp[side_step(i, j, l_span, seed, false)]);
        }
    }

    // SE (right) vertical face
    let (rx0, ry0) = proj.iso(u + du, v + dv, h1);
    let (rx1, ry1) = proj.iso(u + du, v, h1);
    let r_span = (rx1 - rx0).max(1);
    pb.set_normal(N_RIGHT);
    for i in 0..=r_span {
        let t = i as f32 / r_span as f32;
        let gu = u + du;
        let gv = v + dv * (1.0 - t);
        let x = rx0 + i;
        let y_top = (ry0 as f32 + (ry1 - ry0) as f32 * t).round() as i32;
        for j in 0..h_px {
            let cur_h = h1 - (j as f32 / proj.h_scale.max(0.5));
            pb.brush.depth = iso_depth(gu, gv, cur_h, z_bias - 0.001);
            pb.put(x, y_top + j, side_ramp[side_step(i, j, r_span, seed + 19, true)]);
        }
    }
}

/// Paints an airtight tiled hip roof over `[u..u+du, v..v+dv]` rising from `h_base` by `roof_h`.
#[allow(clippy::too_many_arguments)]
pub fn paint_hip_roof(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, du: f32, dv: f32, h_base: f32, roof_h: f32, roof_ramp: &[u32; 5]) {
    let u_mid = u + du * 0.5;
    let v_mid = v + dv * 0.5;
    let steps_u = (du * 24.0).round() as i32;
    let steps_v = (dv * 24.0).round() as i32;
    pb.brush.occ = 176;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_ROOF;
    for iv in 0..=steps_v {
        let gv = v + (iv as f32 / steps_v.max(1) as f32) * dv;
        for iu in 0..=steps_u {
            let gu = u + (iu as f32 / steps_u.max(1) as f32) * du;
            let dun = (gu - u_mid).abs() / (du * 0.5).max(0.01);
            let dvn = (gv - v_mid).abs() / (dv * 0.5).max(0.01);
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
            let (sx, sy) = proj.iso(gu, gv, h_base + rh);
            let course = ((d * 10.0).floor() as i32 & 1) == 0;
            let step = if d < 0.13 {
                4
            } else if course {
                2
            } else {
                1
            };
            pb.brush.depth = iso_depth(gu, gv, h_base + rh, -0.006);
            pb.put(sx, sy, roof_ramp[step]);
            pb.put(sx, sy + 1, roof_ramp[step.saturating_sub(1)]);
        }
    }
}

/// Paints a glowing isometric selection/hover diamond outline around `(u..u+du, v..v+dv)` at height `h`.
#[allow(clippy::too_many_arguments)]
pub fn draw_diamond_outline(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, du: f32, dv: f32, h: f32, col: u32) {
    let corners = [proj.iso(u, v, h), proj.iso(u + du, v, h), proj.iso(u + du, v + dv, h), proj.iso(u, v + dv, h)];
    pb.brush.depth = 1_500;
    pb.brush.occ = 0;
    pb.brush.emis = 110;
    pb.brush.mat = MAT_UNLIT;
    pb.brush.ztest = false;
    for edge in 0..4 {
        let (x0, y0) = corners[edge];
        let (x1, y1) = corners[(edge + 1) % 4];
        let steps = (x1 - x0).abs().max((y1 - y0).abs()).max(1);
        for s in 0..=steps {
            let t = s as f32 / steps as f32;
            let x = (x0 as f32 + (x1 - x0) as f32 * t).round() as i32;
            let y = (y0 as f32 + (y1 - y0) as f32 * t).round() as i32;
            pb.put(x, y, col);
            pb.put(x, y + 1, col);
        }
    }
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}
