//! Hand-pixelled isometric flora, stone garden lanterns, chibi agents, 乌篷船, and calico cat sprites.

use super::gbuf::{Brush, GBuffer, MaterialKind, OCC_CAST, hash2};
use super::iso::{N_TOP, iso, iso_z};
use super::palette::{BAMBOO, BLOSSOM, LEAF, STONE, TIMBER};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum TreeKind {
    Blossom,
    Willow,
    Bamboo,
}

/// Paints hand-pixelled isometric Jiangnan flora (blooming peach, weeping willow, or emerald bamboo).
pub fn paint_iso_tree(pb: &mut GBuffer, u: f32, v: f32, h_base: f32, kind: TreeKind, seed: u32) {
    let (cx, cy) = iso(u, v, h_base);
    let z = iso_z(u, v, h_base + 20.0, -0.006);

    if kind == TreeKind::Bamboo {
        let stalks: [(i32, i32, i32); 5] = [(-6, 0, 26), (-2, 2, 30), (2, -1, 28), (5, 2, 23), (8, 4, 20)];
        for (s, &(ox, oy, sh)) in stalks.iter().enumerate() {
            let sign = if s % 2 == 0 { -1.0f32 } else { 1.0f32 };
            pb.brush = Brush {
                z: z - 0.001,
                nx: -0.4,
                ny: -0.4,
                occ: 0,
                emis: 0,
                mat: MaterialKind::Foliage,
                ztest: true,
            };
            for j in 0..sh {
                let lean = ((j * j) as f32 * 0.0035 * sign).round() as i32;
                let node = j % 6 == 0;
                pb.put(cx + ox + lean, cy + oy - j, BAMBOO[if node { 1 } else { 2 }]);
                pb.put(cx + ox + lean + 1, cy + oy - j, BAMBOO[if node { 2 } else { 3 }]);
            }
            let tx = cx + ox + ((sh * sh) as f32 * 0.0035 * sign).round() as i32;
            let ty = cy + oy - sh;
            for k in -5i32..=5 {
                let ly = ty + k.abs() - 1;
                pb.put(tx + k, ly, BAMBOO[if k < 0 { 4 } else { 3 }]);
                if k.abs() < 4 {
                    pb.put(tx + k, ly + 2, BAMBOO[2]);
                }
            }
        }
        return;
    }

    pb.brush = Brush {
        z: iso_z(u, v, h_base, -0.001),
        nx: N_TOP[0],
        ny: N_TOP[1],
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    for dy in -3..=3 {
        for dx in -9..=9 {
            if (dx * dx) as f32 / 81.0 + (dy * dy) as f32 / 9.0 <= 1.0 {
                pb.put(cx + dx + 2, cy + 1 + dy, 0x1a3022);
            }
        }
    }

    let trunk_h = if kind == TreeKind::Willow { 18 } else { 16 };
    pb.brush = Brush {
        z: z + 0.002,
        nx: -0.45,
        ny: 0.0,
        occ: OCC_CAST,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    for j in 0..trunk_h {
        let w = if j < 4 { 2 } else { 1 };
        let lean = if kind == TreeKind::Willow {
            (j as f32 * 0.3).round() as i32
        } else {
            (j as f32 * 0.22).sin().round() as i32
        };
        for dx in -w..=w {
            pb.put(cx + lean + dx, cy - j, TIMBER[if dx < 0 { 2 } else { 1 }]);
        }
    }

    let ramp = if kind == TreeKind::Blossom { &BLOSSOM } else { &LEAF };
    let puffs: [(i32, i32, i32, i32); 5] = if kind == TreeKind::Willow {
        [(3, -20, 13, 8), (11, -18, 10, 7), (-6, -17, 10, 7), (5, -26, 11, 6), (15, -13, 8, 6)]
    } else {
        [(-7, -18, 10, 7), (7, -18, 10, 7), (0, -25, 11, 8), (-2, -15, 9, 6), (5, -22, 8, 6)]
    };

    for (pi, &(ox, oy, rx, ry)) in puffs.iter().enumerate() {
        for dy in -ry..=ry {
            for dx in -rx..=rx {
                let nx = dx as f32 / rx as f32;
                let ny = dy as f32 / ry as f32;
                let d = nx * nx + ny * ny;
                if d > 1.0 {
                    continue;
                }
                if d > 0.78 && hash2(dx + (pi as i32) * 7, dy, seed) < 0.40 {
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
                pb.brush = Brush {
                    z: z - 0.002 - pi as f32 * 0.0005,
                    nx: nx * 0.7,
                    ny: ny * 0.7 - 0.35,
                    occ: OCC_CAST,
                    emis: 0,
                    mat: MaterialKind::Foliage,
                    ztest: true,
                };
                pb.put(cx + ox + dx, cy + oy + dy, ramp[step]);
            }
        }
    }

    if kind == TreeKind::Willow {
        pb.brush = Brush {
            z: z - 0.007,
            nx: 0.0,
            ny: -0.3,
            occ: 0,
            emis: 0,
            mat: MaterialKind::Foliage,
            ztest: true,
        };
        let mut i = -9;
        while i <= 18 {
            let len = 9 + (hash2(i + 20, 3, seed) * 10.0) as i32;
            for j in 0..len {
                pb.put(cx + i + i32::from(j > len - 3), cy - 13 + j, ramp[if j % 3 == 0 { 3 } else { 2 }]);
            }
            i += 3;
        }
    }
}

/// Paints a carved Jiangnan stone garden lantern (石灯笼).
pub fn paint_iso_lantern(pb: &mut GBuffer, u: f32, v: f32, h_base: f32, lamps_on: bool) {
    let (cx, cy) = iso(u, v, h_base);
    let z = iso_z(u, v, h_base + 12.0, -0.005);
    pb.brush = Brush {
        z,
        nx: -0.3,
        ny: -0.5,
        occ: OCC_CAST,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    for dx in -2..=2 {
        pb.put(cx + dx, cy, STONE[1]);
    }
    for j in 1..=6 {
        pb.put(cx - 1, cy - j, STONE[2]);
        pb.put(cx, cy - j, STONE[3]);
    }
    pb.brush.z = z - 0.001;
    pb.brush.occ = 0;
    pb.brush.emis = if lamps_on { 155 } else { 0 };
    pb.brush.ztest = false;
    for j in 7..=9 {
        pb.put(cx - 1, cy - j, if lamps_on { 0xffd268 } else { STONE[1] });
        pb.put(cx, cy - j, if lamps_on { 0xfff8d4 } else { STONE[2] });
        pb.put(cx + 1, cy - j, if lamps_on { 0xffc454 } else { STONE[1] });
    }
    pb.brush.z = z - 0.002;
    pb.brush.occ = OCC_CAST;
    pb.brush.emis = 0;
    pb.brush.nx = 0.0;
    pb.brush.ny = -0.8;
    for dx in -3..=3 {
        pb.put(cx + dx, cy - 10, STONE[2]);
    }
    for dx in -2..=2 {
        pb.put(cx + dx, cy - 11, STONE[3]);
    }
    pb.put(cx, cy - 12, STONE[4]);
    pb.brush.ztest = true;
}

/// Palette swatch for a 14×20 hand-pixelled chibi isometric teammate.
#[derive(Debug, Clone, Copy)]
pub struct ChibiColors {
    pub coat: u32,
    pub coat_hi: u32,
    pub accent: u32,
    pub pants: u32,
    pub skin: u32,
    pub skin_hi: u32,
    pub hair: u32,
    pub hair_hi: u32,
}

/// Draws a 14×20 chibi isometric teammate with walking bob, arm swing, and optional straw hat.
#[allow(clippy::too_many_arguments)]
pub fn draw_chibi_agent(pb: &mut GBuffer, x: i32, y: i32, z: f32, colors: ChibiColors, phase: f32, working: bool, dir_x: i32, has_hat: bool) {
    let step = (phase * std::f32::consts::TAU).sin().round() as i32;
    let bob = step.abs();
    let f = if dir_x >= 0 { 1 } else { -1 };

    pb.brush = Brush {
        z,
        nx: 0.0,
        ny: -0.5,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    pb.rect(x - 4, y, 9, 2, 0x16221c);
    pb.rect(x - 3, y - 1, 7, 1, 0x1e2e26);

    let by = y - bob;
    pb.rect(x - 2, by - 3 + if step > 0 { -1 } else { 0 }, 2, 3, colors.pants);
    pb.rect(x + 1, by - 3 + if step < 0 { -1 } else { 0 }, 2, 3, colors.pants);

    pb.rect(x - 3, by - 9, 7, 6, colors.coat);
    pb.rect(x - 2, by - 9, 3, 5, colors.coat_hi);
    pb.rect(x - 3, by - 5, 7, 1, colors.accent);

    let arm_lift = if working { ((phase * 14.0).sin() * 2.0).round() as i32 } else { step };
    pb.rect(x - 4, by - 8 + if arm_lift > 0 { -1 } else { 0 }, 1, 4, colors.coat);
    pb.rect(x + 4, by - 8 - if arm_lift > 0 { 1 } else { 0 }, 1, 4, colors.coat_hi);
    pb.rect(x + if f > 0 { 4 } else { -4 }, by - 5 - i32::from(working), 1, 1, colors.skin);

    pb.rect(x - 3, by - 15, 7, 6, colors.skin);
    pb.rect(x - 2, by - 15, 4, 2, colors.skin_hi);
    pb.rect(x + if f > 0 { 0 } else { -2 }, by - 12, 1, 2, 0x16141a);
    pb.rect(x + if f > 0 { 2 } else { 0 }, by - 12, 1, 2, 0x16141a);

    if has_hat {
        pb.rect(x - 6, by - 15, 13, 2, 0xb88a44);
        pb.rect(x - 4, by - 17, 9, 2, 0xdcb264);
        pb.rect(x - 2, by - 18, 5, 1, 0xf2d28a);
    } else {
        pb.rect(x - 4, by - 16, 9, 3, colors.hair);
        pb.rect(x - 3, by - 17, 7, 2, colors.hair);
        pb.rect(x - 2, by - 16, 3, 1, colors.hair_hi);
        pb.rect(x + if f > 0 { -4 } else { 4 }, by - 14, 1, 3, colors.hair);
    }
}

/// Draws a moored Jiangnan 乌篷船 gently bobbing on the canal.
pub fn draw_wupeng_boat(pb: &mut GBuffer, x: i32, y: i32, bob: i32, z: f32, lamps_on: bool) {
    let sy = y + bob;
    pb.brush = Brush {
        z,
        nx: 0.0,
        ny: -0.6,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    pb.rect(x - 12, sy + 5, 26, 2, 0x102834);
    for i in -11..=12 {
        let dy = (i as f32 * 0.5).round() as i32;
        pb.rect(x + i, sy + dy, 2, 3, if i % 3 == 0 { 0x5c361e } else { 0x7c4c2c });
        pb.rect(x + i, sy + dy - 1, 2, 1, 0xa86f44);
    }
    for i in -4..=5 {
        let dy = (i as f32 * 0.5).round() as i32;
        pb.rect(x + i, sy + dy - 6, 2, 5, if i < 1 { 0x2a3140 } else { 0x1c222e });
        pb.rect(x + i, sy + dy - 7, 2, 1, 0x455066);
    }
    if lamps_on {
        pb.brush.emis = 155;
        pb.rect(x + 12, sy + 3, 2, 2, 0xffe284);
        pb.brush.emis = 0;
    }
}

/// Draws a curled calico cat napping on the sunny Study porch.
pub fn draw_calico_cat(pb: &mut GBuffer, x: i32, y: i32, breathe: i32, z: f32) {
    pb.brush = Brush {
        z,
        nx: 0.0,
        ny: -0.6,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Matte,
        ztest: true,
    };
    pb.rect(x - 4, y + 1, 9, 2, 0x20262c);
    pb.rect(x - 4, y - 2 - breathe, 8, 4 + breathe, 0xf2e8d4);
    pb.rect(x - 2, y - 2 - breathe, 4, 3, 0xd8823c);
    pb.rect(x + 2, y - 1, 2, 2, 0x3a2c24);
    pb.rect(x - 4, y - 3, 1, 2, 0xd8823c);
    pb.rect(x - 2, y - 3, 1, 2, 0x3a2c24);
    pb.rect(x - 3, y - 1, 1, 1, 0x241a16);
    pb.rect(x + 3, y, 2, 1, 0xd8823c);
}
