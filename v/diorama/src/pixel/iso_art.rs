//! Jiangnan courtyard landscape props built on [`v_pixel`]:
//! dynamic farm plot grid geometry, arched stone footbridges, peach/willow/bamboo flora,
//! and carved stone garden lanterns.

use super::gbuf::{BAMBOO, BLOSSOM, IsoProj, LEAF, MAT_DEFAULT, MAT_FOLIAGE, N_LEFT, N_RIGHT, N_TOP, PixelBuf, STONE, TIMBER, hash2, iso_depth};
pub use super::gbuf::{SideStyle, TopStyle, paint_iso_box, paint_iso_top};

/// Computes dynamic isometric `(u, v, du, dv)` bounds for each of the `total_plots` (`9..=24`)
/// inside the expansive West Farm terrace (`u in 0.75..9.45`, `v in 7.50..16.00`).
pub fn plot_iso_rect(index: usize, total_plots: usize) -> (f32, f32, f32, f32) {
    let count = total_plots.clamp(1, 24);
    let cols = if count <= 15 { 3 } else { 4 };
    let rows = count.div_ceil(cols).max(1);
    let col = index % cols;
    let row = index / cols;

    let area_u0 = 0.75_f32;
    let area_u1 = 9.45_f32;
    let area_v0 = 7.50_f32;
    let area_v1 = 16.00_f32;
    let gap_u = if cols >= 4 { 0.30 } else { 0.44 };
    let gap_v = if rows >= 5 {
        0.26
    } else if rows >= 4 {
        0.34
    } else {
        0.44
    };

    let du = ((area_u1 - area_u0) - gap_u * (cols.saturating_sub(1) as f32)) / cols as f32;
    let dv = ((area_v1 - area_v0) - gap_v * (rows.saturating_sub(1) as f32)) / rows as f32;
    let u = area_u0 + col as f32 * (du + gap_u);
    let v = area_v0 + row as f32 * (dv + gap_v);
    (u, v, du, dv)
}

#[derive(Clone, Copy)]
pub enum TreeKind {
    Blossom,
    Willow,
    Bamboo,
}

/// Paints the arched Jiangnan stone footbridge spanning the canal.
pub fn paint_iso_bridge(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_water: f32, lamps_on: bool) {
    let du = 3.2_f32;
    let dv = 1.45_f32;
    let steps_u = (du * 26.0).round() as i32;
    let steps_v = (dv * 26.0).round() as i32;
    for iu in 0..=steps_u {
        let t = iu as f32 / steps_u as f32;
        let arch_h = (t * std::f32::consts::PI).sin() * 8.0 + 3.0;
        let gu = u + t * du;
        for iv in 0..=steps_v {
            let gv = v + (iv as f32 / steps_v as f32) * dv;
            let (sx, sy) = proj.iso(gu, gv, h_water + arch_h);
            let is_edge = iv <= 2 || iv >= steps_v - 2;
            let step_flag = if ((iu / 6) & 1) == 0 { 2 } else { 3 };
            let z = iso_depth(gu, gv, h_water + arch_h, -0.005);
            pb.brush.depth = z;
            pb.brush.occ = 176;
            pb.brush.emis = 0;
            pb.brush.mat = MAT_DEFAULT;
            pb.set_normal(N_TOP);
            pb.put(sx, sy, STONE[if is_edge { 4 } else { step_flag }]);
            pb.put(sx, sy + 1, STONE[if is_edge { 3 } else { step_flag }]);

            if iv == steps_v {
                pb.brush.depth = z.saturating_sub(10);
                pb.set_normal(N_LEFT);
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
                pb.brush.depth = z.saturating_sub(5);
                pb.brush.occ = 0;
                pb.set_normal(N_RIGHT);
                if iu % 14 == 0 {
                    for k in 1..=5 {
                        pb.put(sx, sy - k, STONE[3]);
                    }
                }
                pb.put(sx, sy - 4, STONE[4]);
            }
        }
    }
    let (lx, ly) = proj.iso(u + du * 0.5, v + dv, h_water + 16.0);
    let z_l = iso_depth(u + du * 0.5, v + dv, h_water + 18.0, -0.010);
    pb.brush.depth = z_l;
    pb.brush.occ = 0;
    pb.brush.emis = if lamps_on { 145 } else { 0 };
    pb.brush.ztest = false;
    pb.put(lx - 1, ly, if lamps_on { 0xffdc78 } else { STONE[2] });
    pb.put(lx, ly, if lamps_on { 0xfff8d6 } else { STONE[3] });
    pb.put(lx + 1, ly, if lamps_on { 0xffdc78 } else { STONE[2] });
    pb.brush.emis = 0;
    pb.put(lx - 1, ly - 1, STONE[3]);
    pb.put(lx, ly - 2, STONE[4]);
    pb.put(lx + 1, ly - 1, STONE[3]);
    pb.brush.ztest = true;
}

/// Paints exquisite Jiangnan flora (Peach Blossom Tree / Weeping Willow / Emerald Bamboo).
pub fn paint_iso_tree(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, kind: TreeKind, seed: u32) {
    let (cx, cy) = proj.iso(u, v, h_base);
    let z = iso_depth(u, v, h_base + 20.0, -0.006);

    if matches!(kind, TreeKind::Bamboo) {
        let stalks = [(-6, 0, 26), (-2, 2, 30), (2, -1, 28), (5, 2, 23), (8, 4, 20)];
        pb.brush.occ = 0;
        pb.brush.emis = 0;
        pb.brush.mat = MAT_FOLIAGE;
        pb.set_normal([-0.4, -0.4]);
        for (s, &(ox, oy, sh)) in stalks.iter().enumerate() {
            pb.brush.depth = z.saturating_sub(10);
            for j in 0..sh {
                let lean = ((j * j) as f32 * 0.0035 * if s & 1 == 0 { -1.0 } else { 1.0 }).round() as i32;
                let node = j % 6 == 0;
                pb.put(cx + ox + lean, cy + oy - j, BAMBOO[if node { 1 } else { 2 }]);
                pb.put(cx + ox + lean + 1, cy + oy - j, BAMBOO[if node { 2 } else { 3 }]);
            }
            let tx = cx + ox + ((sh * sh) as f32 * 0.0035 * if s & 1 == 0 { -1.0 } else { 1.0 }).round() as i32;
            let ty = cy + oy - sh;
            for k in -5..=5_i32 {
                let ly = ty + k.abs() - 1;
                pb.put(tx + k, ly, BAMBOO[if k < 0 { 4 } else { 3 }]);
                if k.abs() < 4 {
                    pb.put(tx + k, ly + 2, BAMBOO[2]);
                }
            }
        }
        return;
    }

    pb.brush.depth = z.saturating_add(40);
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal(N_TOP);
    for dy in -3..=3_i32 {
        for dx in -9..=9_i32 {
            if (dx * dx) as f32 / 81.0 + (dy * dy) as f32 / 9.0 <= 1.0 {
                pb.put(cx + dx + 2, cy + 1 + dy, 0x1a3022);
            }
        }
    }

    let trunk_h = if matches!(kind, TreeKind::Willow) { 18 } else { 16 };
    pb.brush.depth = z.saturating_add(20);
    pb.brush.occ = 176;
    pb.set_normal([-0.45, 0.0]);
    for j in 0..trunk_h {
        let w = if j < 4 { 2 } else { 1 };
        let lean = if matches!(kind, TreeKind::Willow) {
            (j as f32 * 0.3).round() as i32
        } else {
            ((j as f32 * 0.22).sin()).round() as i32
        };
        for dx in -w..=w {
            pb.put(cx + lean + dx, cy - j, TIMBER[if dx < 0 { 2 } else { 1 }]);
        }
    }

    let ramp = if matches!(kind, TreeKind::Blossom) { &BLOSSOM } else { &LEAF };
    let puffs: [(i32, i32, i32, i32); 5] = if matches!(kind, TreeKind::Willow) {
        [(3, -20, 13, 8), (11, -18, 10, 7), (-6, -17, 10, 7), (5, -26, 11, 6), (15, -13, 8, 6)]
    } else {
        [(-7, -18, 10, 7), (7, -18, 10, 7), (0, -25, 11, 8), (-2, -15, 9, 6), (5, -22, 8, 6)]
    };

    pb.brush.mat = MAT_FOLIAGE;
    for (pi, &(ox, oy, rx, ry)) in puffs.iter().enumerate() {
        pb.brush.depth = z.saturating_sub(20 + pi as u16 * 5);
        for dy in -ry..=ry {
            for dx in -rx..=rx {
                let nx = dx as f32 / rx as f32;
                let ny = dy as f32 / ry as f32;
                let d = nx * nx + ny * ny;
                if d > 1.0 || (d > 0.78 && hash2(dx + pi as i32 * 7, dy, seed) < 0.40) {
                    continue;
                }
                let shade = nx * -0.55 + ny * -0.82;
                let mut step = if shade > 0.34 {
                    4
                } else if shade > 0.02 {
                    3
                } else if shade > -0.36 {
                    2
                } else {
                    1
                };
                if hash2((dx + 20) >> 1, (dy + 20) >> 1, seed + pi as u32) > 0.84 {
                    step = (step + 1).min(4);
                }
                pb.set_normal([nx * 0.7, (ny * 0.7 - 0.35).clamp(-1.0, 1.0)]);
                pb.put(cx + ox + dx, cy + oy + dy, ramp[step]);
            }
        }
    }

    if matches!(kind, TreeKind::Willow) {
        pb.brush.depth = z.saturating_sub(70);
        pb.brush.occ = 0;
        pb.set_normal([0.0, -0.3]);
        for i in (-9..=18_i32).step_by(3) {
            let len = 9 + (hash2(i + 20, 3, seed) * 10.0) as i32;
            for j in 0..len {
                pb.put(cx + i + i32::from(j > len - 3), cy - 13 + j, ramp[if j % 3 == 0 { 3 } else { 2 }]);
            }
        }
    }
}

/// Paints a carved Jiangnan Stone Garden Lantern (石灯笼).
pub fn paint_iso_lantern(pb: &mut PixelBuf, proj: &IsoProj, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let (cx, cy) = proj.iso(u, v, h_base);
    let z = iso_depth(u, v, h_base + 12.0, -0.005);
    pb.brush.depth = z;
    pb.brush.occ = 176;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal([-0.3, -0.5]);
    for dx in -2..=2 {
        pb.put(cx + dx, cy, STONE[1]);
    }
    for j in 1..=6 {
        pb.put(cx - 1, cy - j, STONE[2]);
        pb.put(cx, cy - j, STONE[3]);
    }
    pb.brush.depth = z.saturating_sub(10);
    pb.brush.occ = 0;
    pb.brush.emis = if lamps_on { 145 } else { 0 };
    pb.brush.ztest = false;
    for j in 7..=9 {
        pb.put(cx - 1, cy - j, if lamps_on { 0xffd268 } else { STONE[1] });
        pb.put(cx, cy - j, if lamps_on { 0xfff8d4 } else { STONE[2] });
        pb.put(cx + 1, cy - j, if lamps_on { 0xffc454 } else { STONE[1] });
    }
    pb.brush.emis = 0;
    pb.set_normal([0.0, -0.8]);
    for dx in -3..=3 {
        pb.put(cx + dx, cy - 10, STONE[2]);
    }
    for dx in -2..=2 {
        pb.put(cx + dx, cy - 11, STONE[3]);
    }
    pb.put(cx, cy - 12, STONE[4]);
    pb.brush.ztest = true;
}
