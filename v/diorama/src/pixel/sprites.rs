//! Hand-crafted 4-directional pixel-art Papertrails animal teammates for the 2:1 isometric Jiangnan farm:
//! Rabbit Lead (主助手 · 提灯玉兔), Fox Coder (程序员 · 机灵赤狐), Bear Architect (架构师 · 斗笠棕熊),
//! Owl Reviewer (审查员 · 眼镜猫头鹰), Shiba Tester (测试员 · 柴犬巡检), Cat Designer (设计师 · 三花画师).
//!
//! Supports true 4-way isometric facing (`Front`, `Back`, `Left`, `Right`) with distinct side-profile
//! scissor strides, back-view wagging tails, forward walk lean, squash-and-stretch, blinking eyes,
//! footstep dust puffs, rainy-day Jiangnan oiled-paper umbrellas, and 5 live [`PuppetAnimState`] poses.

use super::gbuf::{MAT_DEFAULT, MAT_UNLIT, PixelBuf};
use crate::rig::PuppetAnimState;

#[derive(Clone, Copy, PartialEq, Eq)]
pub enum Species {
    Rabbit,
    Fox,
    Bear,
    Owl,
    Shiba,
    Cat,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Facing {
    Front,
    Back,
    Left,
    Right,
}

impl Facing {
    /// Resolves 4-way isometric facing directly from world heading `(dir_x, dir_z)` (`sin(yaw), cos(yaw)`):
    /// East/West bridge crossings (`±X`) use true `Right`/`Left` side profiles, North (`-Z`) shows
    /// the back view with wagging tail, and South (`+Z`) faces toward the viewer.
    pub fn from_world_dir(dir_x: f32, dir_z: f32, anim: PuppetAnimState) -> Self {
        if matches!(anim, PuppetAnimState::Celebrate | PuppetAnimState::WaveAsk) {
            return Facing::Front;
        }
        if dir_x.abs() > dir_z.abs() * 1.05 {
            if dir_x >= 0.0 { Facing::Right } else { Facing::Left }
        } else if dir_z < -0.15 {
            Facing::Back
        } else {
            Facing::Front
        }
    }
}

#[derive(Clone, Copy)]
struct AnimalPalette {
    fur: u32,
    fur_hi: u32,
    fur_muzzle: u32,
    ear_in: u32,
    coat: u32,
    coat_hi: u32,
    sash: u32,
    pants: u32,
    tail: u32,
    tail_tip: u32,
}

pub fn species_for_helper(id: &str, asset: &str) -> Species {
    if asset.contains("rabbit") || id == "orchestrator" {
        Species::Rabbit
    } else if asset.contains("fox") || id == "coder" {
        Species::Fox
    } else if asset.contains("bear") || id == "architect" {
        Species::Bear
    } else if asset.contains("owl") || id == "reviewer" {
        Species::Owl
    } else if asset.contains("shiba") || id == "tester" {
        Species::Shiba
    } else {
        Species::Cat
    }
}

fn palette_for(species: Species) -> AnimalPalette {
    match species {
        Species::Rabbit => AnimalPalette {
            fur: 0xf4eee2,
            fur_hi: 0xfffcf5,
            fur_muzzle: 0xfff8ee,
            ear_in: 0xf2a8b8,
            coat: 0x266c72,
            coat_hi: 0x429aa0,
            sash: 0xf2c65c,
            pants: 0x1d2d36,
            tail: 0xfffcf5,
            tail_tip: 0xf4eee2,
        },
        Species::Fox => AnimalPalette {
            fur: 0xd96832,
            fur_hi: 0xf28d4b,
            fur_muzzle: 0xf8eedb,
            ear_in: 0x3b2420,
            coat: 0x2d487c,
            coat_hi: 0x4b70b0,
            sash: 0xd97a46,
            pants: 0x1e2638,
            tail: 0xd96832,
            tail_tip: 0xfaf3e4,
        },
        Species::Bear => AnimalPalette {
            fur: 0x8e5d3c,
            fur_hi: 0xb07c56,
            fur_muzzle: 0xe6c8a2,
            ear_in: 0x5c3924,
            coat: 0xb24e38,
            coat_hi: 0xd97254,
            sash: 0xe8c474,
            pants: 0x2a2422,
            tail: 0x73492e,
            tail_tip: 0x8e5d3c,
        },
        Species::Owl => AnimalPalette {
            fur: 0x7c6358,
            fur_hi: 0xa28576,
            fur_muzzle: 0xf2e4d0,
            ear_in: 0x4c3a34,
            coat: 0x523c6c,
            coat_hi: 0x765a96,
            sash: 0xe6be5c,
            pants: 0x242030,
            tail: 0x624d44,
            tail_tip: 0x9c8274,
        },
        Species::Shiba => AnimalPalette {
            fur: 0xd99242,
            fur_hi: 0xf2b462,
            fur_muzzle: 0xfaf0dc,
            ear_in: 0x8c5628,
            coat: 0x3a6e42,
            coat_hi: 0x5c9c62,
            sash: 0xe25a48,
            pants: 0x242c2a,
            tail: 0xd99242,
            tail_tip: 0xfaf0dc,
        },
        Species::Cat => AnimalPalette {
            fur: 0xf2e4cc,
            fur_hi: 0xfff8ec,
            fur_muzzle: 0xfffaf2,
            ear_in: 0xf0a6b4,
            coat: 0x8c3f5e,
            coat_hi: 0xba6284,
            sash: 0xf2d07a,
            pants: 0x262434,
            tail: 0xd98442,
            tail_tip: 0x3a2c26,
        },
    }
}

const INK: u32 = 0x1e1822;
const CHEEK: u32 = 0xf29aa6;

fn draw_tail(pb: &mut PixelBuf, tx: i32, ty: i32, dir: i32, wag: i32, species: Species, p: AnimalPalette) {
    match species {
        Species::Fox => {
            pb.fill_rect(tx - 1, ty - 1 + wag, 5, 3, INK);
            pb.fill_rect(tx, ty + wag, 3, 2, p.tail);
            pb.put(tx - dir, ty + wag, p.tail_tip);
            pb.put(tx - dir, ty - 1 + wag, p.tail_tip);
        }
        Species::Shiba => {
            pb.fill_rect(tx - 1, ty - 3 + wag, 4, 4, INK);
            pb.fill_rect(tx, ty - 2 + wag, 2, 2, p.tail);
            pb.put(tx, ty - 3 + wag, p.tail_tip);
        }
        Species::Cat => {
            pb.put(tx, ty + 1, INK);
            pb.put(tx - dir, ty + wag, p.tail);
            pb.put(tx - dir * 2, ty - 2 + wag, p.tail);
            pb.put(tx - dir * 2, ty - 3 + wag, p.tail_tip);
        }
        Species::Rabbit => {
            pb.fill_rect(tx - 1, ty - 1, 4, 4, INK);
            pb.fill_rect(tx, ty, 2, 2, p.tail);
        }
        Species::Bear | Species::Owl => {
            pb.fill_rect(tx - 1, ty, 3, 3, INK);
            pb.fill_rect(tx, ty + 1, 2, 1, p.tail);
        }
    }
}

/// Draws a 4-directional Papertrails animal teammate sprite anchored at foot position `(sx, sy)`.
#[allow(clippy::too_many_arguments)]
pub fn draw_animal_helper(
    pb: &mut PixelBuf,
    sx: i32,
    sy: i32,
    z: u16,
    species: Species,
    anim: PuppetAnimState,
    walk_phase: f32,
    elapsed: f32,
    dir_x: f32,
    dir_z: f32,
    lamps_on: bool,
    is_raining: bool,
) {
    let p = palette_for(species);
    let facing = Facing::from_world_dir(dir_x, dir_z, anim);
    let f = match facing {
        Facing::Left => -1,
        Facing::Right => 1,
        _ => {
            if dir_x - dir_z >= 0.0 {
                1
            } else {
                -1
            }
        }
    };
    let seed = (species as i32) as f32 * 1.73;

    // 4-phase natural walk stride: legs scissor at sin=±1, body peaks at passing phase (cos=±1)
    let walking = matches!(anim, PuppetAnimState::Walk);
    let raw_stride = (walk_phase * std::f32::consts::TAU).sin();
    let stride_px = if walking { (raw_stride * 2.5).round() as i32 } else { 0 };
    let step_sign = if walking { raw_stride.round() as i32 } else { 0 };
    let walk_bob = if walking {
        ((walk_phase * std::f32::consts::TAU * 2.0).cos().max(0.0) * 1.6).round() as i32
    } else {
        0
    };
    let jump = match anim {
        PuppetAnimState::Walk => walk_bob,
        PuppetAnimState::Celebrate => ((elapsed * 8.5 + seed).sin().abs() * 3.2).round() as i32,
        PuppetAnimState::WaveAsk => ((elapsed * 6.0 + seed).sin().abs() * 1.6).round() as i32,
        PuppetAnimState::TendCrop => i32::from((elapsed * 5.2 + seed).sin() > 0.35),
        PuppetAnimState::Idle => i32::from((elapsed * 2.1 + seed).sin() > 0.65),
    };
    let squash_x = i32::from(jump == 0 && matches!(anim, PuppetAnimState::Walk | PuppetAnimState::Celebrate | PuppetAnimState::TendCrop));
    let stretch_y = i32::from(jump >= 2);
    let lean = if walking && matches!(facing, Facing::Left | Facing::Right) { f } else { 0 };
    let by = sy - jump;
    let blink = ((elapsed * 0.42 + seed * 0.37).fract()) > 0.94;
    let wag = ((elapsed * if matches!(anim, PuppetAnimState::Celebrate) { 11.0 } else { 5.2 } + seed).sin() * 1.4).round() as i32;

    pb.brush.depth = z;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal([0.0, -0.5]);

    // 1. Grounded elliptical contact shadow
    let sh_w = (11 - jump.min(2) * 2).max(7);
    pb.fill_rect(sx - sh_w / 2, sy, sh_w, 2, 0x16221c);
    pb.fill_rect(sx - (sh_w - 2) / 2, sy - 1, sh_w - 2, 1, 0x1d2c24);

    // 1b. Footstep dust puffs kicked behind the trailing heel!
    if walking && raw_stride.abs() > 0.70 {
        let (dust_dx, dust_dy) = match facing {
            Facing::Left | Facing::Right => (-f * 6, -1),
            Facing::Back => (step_sign * 2, 1),
            Facing::Front => (step_sign * 2, -2),
        };
        pb.fill_rect(sx + dust_dx, sy + dust_dy, 2, 1, 0xd8c8a8);
        pb.put(sx + dust_dx - f, sy + dust_dy - 1, 0xc2b090);
    }

    match facing {
        Facing::Left | Facing::Right => {
            // === TRUE 3/4 SIDE-PROFILE WALKING POSE ===
            // Trailing tail clearly visible behind back
            draw_tail(pb, sx - f * 5, by - 6, f, wag, species, p);

            // Far arm swinging opposite to front leg
            let far_arm_x = sx + f * (-1 - stride_px / 2);
            pb.fill_rect(far_arm_x - 1, by - 9, 2, 4, INK);
            pb.put(far_arm_x, by - 7, p.coat);

            // True side-profile scissor stride legs!
            let back_leg_x = sx - stride_px;
            let front_leg_x = sx + stride_px;
            let back_lift = i32::from(walking && (stride_px * f) > 0);
            let front_lift = i32::from(walking && (stride_px * f) < 0);
            pb.fill_rect(back_leg_x - 1, by - 4 - back_lift, 3, 4, INK);
            pb.fill_rect(back_leg_x, by - 3 - back_lift, 2, 2, p.pants);
            pb.fill_rect(front_leg_x - 1, by - 4 - front_lift, 3, 4, INK);
            pb.fill_rect(front_leg_x, by - 3 - front_lift, 2, 2, p.pants);

            // Narrower side-profile Jiangnan tunic leaning slightly into stride
            let tx = sx + lean;
            pb.fill_rect(tx - 4, by - 11 - stretch_y, 9, 8 + stretch_y, INK);
            pb.fill_rect(tx - 3, by - 10 - stretch_y, 7, 6 + stretch_y, p.coat);
            pb.fill_rect(tx + if f > 0 { 0 } else { -3 }, by - 10 - stretch_y, 3, 5 + stretch_y, p.coat_hi);
            pb.fill_rect(tx - 3, by - 6, 7, 1, p.sash);
            pb.put(tx + f * 2, by - 10 - stretch_y, 0xf8f0df);

            // Near swinging arm (counter-swings with legs!) + held lantern/tool out front
            let work_dip = if matches!(anim, PuppetAnimState::TendCrop) {
                ((elapsed * 6.5 + seed).sin() * 2.0).round() as i32
            } else {
                0
            };
            let near_arm_x = tx + f * (1 - stride_px / 2);
            let near_arm_y = by - 9 + work_dip;
            pb.fill_rect(near_arm_x - 1, near_arm_y, 3, 4, INK);
            pb.fill_rect(near_arm_x, near_arm_y + 1, 1, 2, p.coat_hi);
            pb.put(near_arm_x, near_arm_y + 3, p.fur_hi);

            draw_held_prop(pb, tx + f * 6, by - 8 + work_dip, f, species, anim, elapsed, seed, lamps_on);

            // Side-profile animal head with jutting muzzle/beak & single expressive eye!
            let hx = sx + lean;
            pb.fill_rect(hx - 4, by - 19, 9, 9, INK);
            pb.fill_rect(hx - 3, by - 20, 7, 1, INK);
            pb.fill_rect(hx - 3, by - 19, 7, 8, p.fur);
            pb.fill_rect(hx + if f > 0 { -1 } else { -3 }, by - 19, 4, 3, p.fur_hi);

            // Jutting muzzle / snout on leading edge (`hx + f * 4`)
            match species {
                Species::Fox | Species::Shiba | Species::Bear => {
                    let mx = hx + if f > 0 { 3 } else { -5 };
                    pb.fill_rect(mx, by - 15, 3, 4, INK);
                    pb.fill_rect(mx + i32::from(f < 0), by - 14, 2, 2, p.fur_muzzle);
                    pb.put(hx + f * 5, by - 14, 0x261a18);
                }
                Species::Owl => {
                    pb.fill_rect(hx + if f > 0 { 0 } else { -3 }, by - 17, 4, 5, p.fur_muzzle);
                    pb.fill_rect(hx + if f > 0 { 1 } else { -3 }, by - 16, 3, 3, 0xdcb454);
                    pb.put(hx + f * 4, by - 14, 0xe69838);
                }
                Species::Cat => {
                    pb.fill_rect(hx - 3, by - 19, 3, 3, 0xd98442);
                    pb.put(hx + f * 4, by - 13, 0xe88ca0);
                }
                Species::Rabbit => {
                    pb.put(hx + f * 4, by - 13, 0xf29aa6);
                }
            }

            // Single side-profile eye + rosy cheek
            let ex = hx + f * 2;
            if blink {
                pb.fill_rect(ex, by - 15, 2, 1, INK);
            } else {
                pb.fill_rect(ex, by - 16, 1, 2, INK);
                pb.put(ex, by - 16, 0x3b2c44);
            }
            pb.put(hx + f, by - 14, CHEEK);

            // Side-profile ears & headwear (slightly swept back in direction of travel!)
            draw_ears_and_hat(pb, hx, by, f, jump, species, p, facing, ex, ex);
        }
        Facing::Back => {
            // === TRUE BACK VIEW (WALKING AWAY NORTH) ===
            // Alternating heel-lift boots with bright sole peek on lifted foot
            let leg_l = if step_sign > 0 { -2 } else { 0 };
            let leg_r = if step_sign < 0 { -2 } else { 0 };
            pb.fill_rect(sx - 3, by - 4 + leg_l, 3, 4, INK);
            pb.fill_rect(sx + 1, by - 4 + leg_r, 3, 4, INK);
            pb.fill_rect(sx - 2, by - 3 + leg_l, 2, 2, p.pants);
            pb.fill_rect(sx + 1, by - 3 + leg_r, 2, 2, p.pants);
            if leg_l < 0 {
                pb.fill_rect(sx - 2, by - 1 + leg_l, 2, 1, 0x6b4c38);
            }
            if leg_r < 0 {
                pb.fill_rect(sx + 1, by - 1 + leg_r, 2, 1, 0x6b4c38);
            }

            // Back of Jiangnan artisan tunic (clean back yoke + tied sash bow, no front collar)
            pb.fill_rect(sx - 5 - squash_x, by - 11 - stretch_y, 11 + squash_x * 2, 8 + stretch_y, INK);
            pb.fill_rect(sx - 4 - squash_x, by - 10 - stretch_y, 9 + squash_x * 2, 6 + stretch_y, p.coat);
            pb.fill_rect(sx - 3, by - 10 - stretch_y, 7, 2, p.coat_hi);
            pb.fill_rect(sx - 4 - squash_x, by - 6, 9 + squash_x * 2, 1, p.sash);
            pb.fill_rect(sx - 1, by - 6, 3, 2, p.sash);

            // Swinging arms on sides
            let ly = by - 9 + step_sign;
            let ry = by - 9 - step_sign;
            pb.fill_rect(sx - 6, ly, 2, 4, INK);
            pb.fill_rect(sx + 5, ry, 2, 4, INK);
            pb.fill_rect(sx - 5, ly + 1, 1, 2, p.coat);
            pb.fill_rect(sx + 5, ry + 1, 1, 2, p.coat);

            if matches!(species, Species::Rabbit) {
                draw_held_prop(pb, sx + 7, by - 8, 1, species, anim, elapsed, seed, lamps_on);
            }

            // Prominent wagging tail centered ON TOP of the back of the coat!
            draw_tail(pb, sx + wag, by - 5, 1, 0, species, p);

            // Back of head (warm shaded fur, NO face/eyes/cheeks!)
            pb.fill_rect(sx - 5, by - 19, 11, 9, INK);
            pb.fill_rect(sx - 4, by - 20, 9, 1, INK);
            pb.fill_rect(sx - 4, by - 19, 9, 8, p.fur);
            pb.fill_rect(sx - 3, by - 19, 7, 3, p.fur_hi);
            if matches!(species, Species::Cat) {
                pb.fill_rect(sx - 4, by - 18, 4, 4, 0xd98442);
                pb.fill_rect(sx + 1, by - 17, 4, 3, 0x45342c);
            }
            draw_ears_and_hat(pb, sx, by, f, jump, species, p, facing, sx - 2, sx + 2);
        }
        Facing::Front => {
            // === EXPRESSIVE FRONT VIEW (WALKING TOWARD VIEWER / GREETING) ===
            draw_tail(pb, sx - f * 5, by - 6, f, wag, species, p);

            let leg_l = if step_sign > 0 { -2 } else { 0 };
            let leg_r = if step_sign < 0 { -2 } else { 0 };
            pb.fill_rect(sx - 3, by - 4 + leg_l, 3, 4, INK);
            pb.fill_rect(sx + 1, by - 4 + leg_r, 3, 4, INK);
            pb.fill_rect(sx - 2, by - 3 + leg_l, 2, 2, p.pants);
            pb.fill_rect(sx + 1, by - 3 + leg_r, 2, 2, p.pants);

            pb.fill_rect(sx - 5 - squash_x, by - 11 - stretch_y, 11 + squash_x * 2, 8 + stretch_y, INK);
            pb.fill_rect(sx - 4 - squash_x, by - 10 - stretch_y, 9 + squash_x * 2, 6 + stretch_y, p.coat);
            pb.fill_rect(sx - 3, by - 10 - stretch_y, 4, 5 + stretch_y, p.coat_hi);
            pb.fill_rect(sx - 1, by - 10 - stretch_y, 3, 2, 0xf8f0df);
            pb.fill_rect(sx - 4 - squash_x, by - 6, 9 + squash_x * 2, 1, p.sash);
            pb.put(sx + f, by - 5, p.sash);

            let left_up = matches!(anim, PuppetAnimState::Celebrate);
            let right_up = matches!(anim, PuppetAnimState::Celebrate | PuppetAnimState::WaveAsk);
            let work_dip = if matches!(anim, PuppetAnimState::TendCrop) {
                ((elapsed * 6.5 + seed).sin() * 2.0).round() as i32
            } else {
                0
            };
            let ly = by - 9 + if left_up { -3 } else { step_sign };
            let ry = by - 9 + if right_up { -3 } else { -step_sign + work_dip };
            pb.fill_rect(sx - 6, ly, 2, 4, INK);
            pb.fill_rect(sx + 5, ry, 2, 4, INK);
            pb.fill_rect(sx - 5, ly + 1, 1, 2, p.coat);
            pb.fill_rect(sx + 5, ry + 1, 1, 2, p.coat_hi);
            pb.put(sx - 5, ly + 3, p.fur_hi);
            pb.put(sx + 5, ry + 3, p.fur_hi);

            draw_held_prop(pb, sx + f * 7, by - 8 + work_dip, f, species, anim, elapsed, seed, lamps_on);

            pb.fill_rect(sx - 5, by - 19, 11, 9, INK);
            pb.fill_rect(sx - 4, by - 20, 9, 1, INK);
            pb.fill_rect(sx - 4, by - 19, 9, 8, p.fur);
            pb.fill_rect(sx - 3, by - 19, 5, 3, p.fur_hi);

            match species {
                Species::Fox | Species::Shiba | Species::Bear => {
                    pb.fill_rect(sx - 2, by - 14, 5, 3, p.fur_muzzle);
                    pb.put(sx, by - 14, 0x261a18);
                }
                Species::Cat => {
                    pb.fill_rect(sx - 4, by - 19, 3, 3, 0xd98442);
                    pb.fill_rect(sx + 2, by - 19, 3, 2, 0x45342c);
                    pb.put(sx, by - 13, 0xe88ca0);
                }
                Species::Owl => {
                    pb.fill_rect(sx - 3, by - 17, 7, 5, p.fur_muzzle);
                    pb.fill_rect(sx - 3, by - 16, 3, 3, 0xdcb454);
                    pb.fill_rect(sx + 1, by - 16, 3, 3, 0xdcb454);
                    pb.put(sx, by - 14, 0xe69838);
                }
                Species::Rabbit => {
                    pb.put(sx, by - 13, 0xf29aa6);
                }
            }

            let ex_l = sx - 2;
            let ex_r = sx + 2;
            if blink {
                pb.fill_rect(ex_l, by - 15, 2, 1, INK);
                pb.fill_rect(ex_r, by - 15, 2, 1, INK);
            } else {
                pb.fill_rect(ex_l, by - 16, 1, 2, INK);
                pb.fill_rect(ex_r, by - 16, 1, 2, INK);
                pb.put(ex_l, by - 16, 0x3b2c44);
                pb.put(ex_r, by - 16, 0x3b2c44);
            }
            pb.put(ex_l - 1, by - 14, CHEEK);
            pb.put(ex_r + 1, by - 14, CHEEK);

            draw_ears_and_hat(pb, sx, by, f, jump, species, p, facing, ex_l, ex_r);
        }
    }

    // Charming Jiangnan Oiled-Paper Umbrella (油纸伞) held overhead when it rains!
    if is_raining {
        let (umb_main, umb_hi, umb_rim) = match species {
            Species::Rabbit => (0xc43c44_u32, 0xe86862_u32, 0xf6c878_u32),
            Species::Fox => (0x2f5494, 0x5282c8, 0xe8e2d0),
            Species::Bear => (0xc4943c, 0xe6be68, 0x5c3924),
            Species::Owl => (0x6c488c, 0x9670ba, 0xf2d07a),
            Species::Shiba => (0x347c54, 0x58a878, 0xf6e6b8),
            Species::Cat => (0xd97490, 0xf4a8bc, 0xfff4e0),
        };
        let ux = sx + lean;
        let uy = if matches!(species, Species::Rabbit | Species::Fox) {
            by - 27
        } else {
            by - 24
        };
        pb.brush.depth = z.saturating_sub(15);
        pb.fill_rect(ux + f * 4, uy + 1, 1, (by - 9 - uy).max(8), 0x8f5d38);
        pb.fill_rect(ux - 9, uy, 19, 2, INK);
        pb.fill_rect(ux - 7, uy - 2, 15, 2, INK);
        pb.fill_rect(ux - 4, uy - 3, 9, 1, INK);
        pb.fill_rect(ux - 2, uy - 4, 5, 1, INK);
        pb.fill_rect(ux - 8, uy, 17, 1, umb_rim);
        pb.fill_rect(ux - 6, uy - 1, 13, 1, umb_main);
        pb.fill_rect(ux - 5, uy - 2, 11, 1, umb_main);
        pb.fill_rect(ux - 3, uy - 3, 7, 1, umb_hi);
        pb.put(ux - 3, uy - 1, umb_hi);
        pb.put(ux + 3, uy - 1, umb_hi);
        pb.put(ux, uy - 4, 0xf6ce68);
    }

    // Expressive floating pixel emote for Celebrate (★) or WaveAsk (?)
    if matches!(anim, PuppetAnimState::Celebrate | PuppetAnimState::WaveAsk) {
        let em_y = by - 28 - i32::from((elapsed * 5.0 + seed).sin() > 0.0);
        pb.brush.depth = z.saturating_sub(30);
        pb.brush.emis = 160;
        pb.brush.mat = MAT_UNLIT;
        pb.brush.ztest = false;
        if matches!(anim, PuppetAnimState::Celebrate) {
            pb.put(sx, em_y - 1, 0xfff6b8);
            pb.fill_rect(sx - 1, em_y, 3, 1, 0xffd258);
            pb.put(sx, em_y + 1, 0xfff6b8);
        } else {
            pb.fill_rect(sx - 3, em_y - 2, 7, 6, INK);
            pb.fill_rect(sx - 2, em_y - 1, 5, 4, 0xf29442);
            pb.put(sx, em_y, 0xfff6dc);
            pb.put(sx, em_y + 2, 0xfff6dc);
        }
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.brush.ztest = true;
    }
}

#[allow(clippy::too_many_arguments)]
fn draw_held_prop(pb: &mut PixelBuf, lx: i32, ly: i32, f: i32, species: Species, anim: PuppetAnimState, elapsed: f32, seed: f32, lamps_on: bool) {
    if matches!(species, Species::Rabbit) {
        pb.put(lx - f, ly - 2, 0x6b4326);
        pb.put(lx, ly - 2, 0x6b4326);
        pb.brush.emis = if lamps_on { 185 } else { 30 };
        pb.brush.mat = if lamps_on { MAT_UNLIT } else { MAT_DEFAULT };
        pb.fill_rect(lx - 1, ly - 1, 3, 3, if lamps_on { 0xffd268 } else { 0xe87c54 });
        pb.put(lx, ly, if lamps_on { 0xfff8dc } else { 0xffb874 });
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
    } else if matches!(anim, PuppetAnimState::TendCrop) {
        pb.fill_rect(lx, ly, 1, 5, 0x8f5d38);
        pb.fill_rect(lx + f, ly + 3, 2, 2, 0x9aa6b4);
        if (elapsed * 7.0 + seed).sin() > 0.2 {
            pb.put(lx + f * 2, ly + 1, 0x86dcf8);
            pb.put(lx + f, ly + 5, 0x9ce278);
        }
    }
}

#[allow(clippy::too_many_arguments)]
fn draw_ears_and_hat(pb: &mut PixelBuf, hx: i32, by: i32, f: i32, jump: i32, species: Species, p: AnimalPalette, facing: Facing, ex_l: i32, ex_r: i32) {
    let is_back = matches!(facing, Facing::Back);
    let is_side = matches!(facing, Facing::Left | Facing::Right);
    let ear_tilt = i32::from(jump > 0);
    match species {
        Species::Rabbit => {
            if is_side {
                // Layered side-profile rabbit ears trailing slightly backward!
                let rear = hx - f * 2;
                let near = hx - f;
                pb.fill_rect(rear - 1, by - 25 + ear_tilt, 3, 6, INK);
                pb.fill_rect(rear, by - 24 + ear_tilt, 1, 5, p.fur);
                pb.fill_rect(near - 1, by - 26, 3, 7, INK);
                pb.fill_rect(near, by - 25, 1, 6, p.fur_hi);
                pb.fill_rect(near, by - 23, 1, 3, p.ear_in);
            } else {
                pb.fill_rect(hx - 4, by - 25 + ear_tilt, 3, 6, INK);
                pb.fill_rect(hx + 2, by - 25, 3, 6, INK);
                pb.fill_rect(hx - 3, by - 24 + ear_tilt, 1, 5, if is_back { p.fur } else { p.fur_hi });
                pb.fill_rect(hx + 3, by - 24, 1, 5, if is_back { p.fur } else { p.fur_hi });
                if !is_back {
                    pb.fill_rect(hx - 3, by - 23 + ear_tilt, 1, 3, p.ear_in);
                    pb.fill_rect(hx + 3, by - 23, 1, 3, p.ear_in);
                }
            }
        }
        Species::Fox => {
            if is_side {
                let ea = hx - f * 2;
                pb.fill_rect(ea - 1, by - 23, 3, 4, INK);
                pb.fill_rect(ea, by - 22, 2, 3, p.fur_hi);
                pb.put(ea, by - 22, p.ear_in);
            } else {
                pb.fill_rect(hx - 5, by - 23, 3, 4, INK);
                pb.fill_rect(hx + 3, by - 23, 3, 4, INK);
                pb.fill_rect(hx - 4, by - 22, 2, 3, p.fur_hi);
                pb.fill_rect(hx + 3, by - 22, 2, 3, p.fur_hi);
                if !is_back {
                    pb.put(hx - 4, by - 22, p.ear_in);
                    pb.put(hx + 4, by - 22, p.ear_in);
                }
            }
        }
        Species::Shiba => {
            if is_side {
                let ea = hx - f * 2;
                pb.fill_rect(ea - 1, by - 22, 3, 3, INK);
                pb.fill_rect(ea, by - 21, 2, 2, p.fur_hi);
                pb.put(ex_l, by - 17, p.fur_muzzle);
            } else {
                pb.fill_rect(hx - 5, by - 22, 3, 3, INK);
                pb.fill_rect(hx + 3, by - 22, 3, 3, INK);
                pb.fill_rect(hx - 4, by - 21, 2, 2, p.fur_hi);
                pb.fill_rect(hx + 3, by - 21, 2, 2, p.fur_hi);
                if !is_back {
                    pb.put(ex_l, by - 17, p.fur_muzzle);
                    pb.put(ex_r, by - 17, p.fur_muzzle);
                }
            }
        }
        Species::Bear => {
            if !is_side {
                pb.fill_rect(hx - 5, by - 21, 3, 3, INK);
                pb.fill_rect(hx + 3, by - 21, 3, 3, INK);
                pb.put(hx - 4, by - 20, p.fur);
                pb.put(hx + 4, by - 20, p.fur);
            }
            // Iconic woven Jiangnan bamboo straw hat (斗笠)
            let w_brim = if is_side { 13 } else { 15 };
            pb.fill_rect(hx - w_brim / 2, by - 20, w_brim, 2, 0x9c7238);
            pb.fill_rect(hx - 5, by - 22, 11, 2, 0xd4a85a);
            pb.fill_rect(hx - 2, by - 23, 5, 1, 0xf2d288);
        }
        Species::Owl => {
            if is_side {
                pb.fill_rect(hx - f * 2, by - 22, 2, 3, INK);
                pb.put(hx - f * 2, by - 21, p.fur_hi);
            } else {
                pb.fill_rect(hx - 5, by - 22, 2, 3, INK);
                pb.fill_rect(hx + 4, by - 22, 2, 3, INK);
                pb.put(hx - 4, by - 21, p.fur_hi);
                pb.put(hx + 4, by - 21, p.fur_hi);
            }
        }
        Species::Cat => {
            if is_side {
                let ea = hx - f * 2;
                pb.fill_rect(ea - 1, by - 22, 3, 3, INK);
                pb.put(ea, by - 21, 0xd98442);
                pb.fill_rect(hx - 3, by - 22, 6, 2, p.coat_hi);
                pb.put(hx - f, by - 23, p.coat);
            } else {
                pb.fill_rect(hx - 5, by - 22, 3, 3, INK);
                pb.fill_rect(hx + 3, by - 22, 3, 3, INK);
                pb.put(hx - 4, by - 21, 0xd98442);
                pb.put(hx + 4, by - 21, p.fur_hi);
                if !is_back {
                    pb.put(hx - 3, by - 20, p.ear_in);
                    pb.put(hx + 3, by - 20, p.ear_in);
                }
                pb.fill_rect(hx - 3, by - 22, 7, 2, p.coat_hi);
                pb.put(hx, by - 23, p.coat);
            }
        }
    }
}
