//! Hand-crafted pixel-art Papertrails animal teammates for the 2:1 isometric Jiangnan farm:
//! Rabbit Lead (主助手 · 提灯玉兔), Fox Coder (程序员 · 机灵赤狐), Bear Architect (架构师 · 斗笠棕熊),
//! Owl Reviewer (审查员 · 眼镜猫头鹰), Shiba Tester (测试员 · 柴犬巡检), Cat Designer (设计师 · 三花画师).
//!
//! Each sprite features a crisp warm-ink outline, rosy cheeks, periodic eye blink, species ears &
//! wagging tail, distinct Jiangnan artisan attire, and 5 expressive live [`PuppetAnimState`] poses.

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

/// Draws a detailed, expressive Papertrails animal teammate sprite anchored at foot position `(sx, sy)`.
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
    lamps_on: bool,
    is_raining: bool,
) {
    let p = palette_for(species);
    let f = if dir_x >= 0.0 { 1 } else { -1 };
    let seed = (species as i32) as f32 * 1.73;

    let raw_stride = (walk_phase * std::f32::consts::TAU).sin();
    let step = if matches!(anim, PuppetAnimState::Walk) {
        raw_stride.round() as i32
    } else {
        0
    };
    let jump = match anim {
        PuppetAnimState::Walk => step.abs(),
        PuppetAnimState::Celebrate => ((elapsed * 8.5 + seed).sin().abs() * 3.2).round() as i32,
        PuppetAnimState::WaveAsk => ((elapsed * 6.0 + seed).sin().abs() * 1.6).round() as i32,
        PuppetAnimState::TendCrop => i32::from((elapsed * 5.2 + seed).sin() > 0.35),
        PuppetAnimState::Idle => i32::from((elapsed * 2.1 + seed).sin() > 0.65),
    };
    // True Squash & Stretch + Anticipation / Follow-through!
    // Landing / push-off squashes 1px wider & 1px shorter; jump apex stretches 1px taller.
    let squash_x = i32::from(jump == 0 && matches!(anim, PuppetAnimState::Walk | PuppetAnimState::Celebrate | PuppetAnimState::TendCrop));
    let stretch_y = i32::from(jump >= 2);
    let by = sy - jump;
    let blink = ((elapsed * 0.42 + seed * 0.37).fract()) > 0.94;
    let wag = ((elapsed * if matches!(anim, PuppetAnimState::Celebrate) { 11.0 } else { 4.8 } + seed).sin() * 1.4).round() as i32;

    pb.brush.depth = z;
    pb.brush.occ = 0;
    pb.brush.emis = 0;
    pb.brush.mat = MAT_DEFAULT;
    pb.set_normal([0.0, -0.5]);

    // 1. Grounded elliptical contact shadow (shrinks slightly at jump apex for genuine height feel!)
    let sh_w = (11 - jump.min(2) * 2).max(7);
    pb.fill_rect(sx - sh_w / 2, sy, sh_w, 2, 0x16221c);
    pb.fill_rect(sx - (sh_w - 2) / 2, sy - 1, sh_w - 2, 1, 0x1d2c24);

    // 1b. Footstep dust puffs trailing behind walking paws!
    if matches!(anim, PuppetAnimState::Walk) && raw_stride.abs() > 0.72 {
        let dust_x = sx - f * (5 + ((elapsed * 9.0 + seed).sin().abs() * 3.0) as i32);
        let dust_y = sy - 1 - i32::from(raw_stride > 0.0);
        pb.fill_rect(dust_x, dust_y, 2, 1, 0xd8c8a8);
        pb.put(dust_x - f * 2, dust_y - 1, 0xc2b090);
    }

    // 2. Species wagging tail behind torso
    let tx = sx - f * 5;
    match species {
        Species::Fox => {
            pb.fill_rect(tx - 1, by - 7 + wag, 4, 3, INK);
            pb.fill_rect(tx, by - 6 + wag, 3, 2, p.tail);
            pb.put(tx - f, by - 6 + wag, p.tail_tip);
            pb.put(tx - f, by - 7 + wag, p.tail_tip);
        }
        Species::Shiba => {
            pb.fill_rect(tx, by - 9 + wag, 3, 4, INK);
            pb.fill_rect(tx + i32::from(f < 0), by - 8 + wag, 2, 2, p.tail);
            pb.put(tx + i32::from(f < 0), by - 9 + wag, p.tail_tip);
        }
        Species::Cat => {
            pb.put(tx, by - 5, INK);
            pb.put(tx - f, by - 6 + wag, p.tail);
            pb.put(tx - f * 2, by - 8 + wag, p.tail);
            pb.put(tx - f * 2, by - 9 + wag, p.tail_tip);
        }
        Species::Rabbit => {
            pb.fill_rect(tx, by - 6, 3, 3, INK);
            pb.fill_rect(tx + 1 - i32::from(f > 0), by - 5, 2, 2, p.tail);
        }
        Species::Bear | Species::Owl => {
            pb.fill_rect(tx, by - 6, 2, 2, p.tail);
        }
    }

    // 3. Stride-animated paws/boots with dark outline
    let leg_l = if step > 0 { -1 } else { 0 };
    let leg_r = if step < 0 { -1 } else { 0 };
    pb.fill_rect(sx - 3, by - 4 + leg_l, 3, 4, INK);
    pb.fill_rect(sx + 1, by - 4 + leg_r, 3, 4, INK);
    pb.fill_rect(sx - 2, by - 3 + leg_l, 2, 2, p.pants);
    pb.fill_rect(sx + 1, by - 3 + leg_r, 2, 2, p.pants);

    // 4. Jiangnan artisan tunic/robe with outline, collar, sash, highlight & squash-stretch!
    pb.fill_rect(sx - 5 - squash_x, by - 11 - stretch_y, 11 + squash_x * 2, 8 + stretch_y, INK);
    pb.fill_rect(sx - 4 - squash_x, by - 10 - stretch_y, 9 + squash_x * 2, 6 + stretch_y, p.coat);
    pb.fill_rect(sx - 3, by - 10 - stretch_y, 4, 5 + stretch_y, p.coat_hi);
    // Warm Jiangnan cross-collar & waist sash
    pb.fill_rect(sx - 1, by - 10 - stretch_y, 3, 2, 0xf8f0df);
    pb.fill_rect(sx - 4 - squash_x, by - 6, 9 + squash_x * 2, 1, p.sash);
    pb.put(sx + f, by - 5, p.sash);

    // 5. Expressive arms & held artisan props/tools
    let left_up = matches!(anim, PuppetAnimState::Celebrate);
    let right_up = matches!(anim, PuppetAnimState::Celebrate | PuppetAnimState::WaveAsk);
    let work_dip = if matches!(anim, PuppetAnimState::TendCrop) {
        ((elapsed * 6.5 + seed).sin() * 2.0).round() as i32
    } else {
        0
    };
    let ly = by - 9 + if left_up { -3 } else { step };
    let ry = by - 9 + if right_up { -3 } else { -step + work_dip };
    pb.fill_rect(sx - 6, ly, 2, 4, INK);
    pb.fill_rect(sx + 5, ry, 2, 4, INK);
    pb.fill_rect(sx - 5, ly + 1, 1, 2, p.coat);
    pb.fill_rect(sx + 5, ry + 1, 1, 2, p.coat_hi);
    pb.put(sx - 5, ly + 3, p.fur_hi);
    pb.put(sx + 5, ry + 3, p.fur_hi);

    // Rabbit Lead's signature handheld glowing paper lantern!
    if matches!(species, Species::Rabbit) {
        let lx = sx + f * 7;
        let ly_l = by - 8;
        pb.put(lx - f, ly_l - 2, 0x6b4326);
        pb.put(lx, ly_l - 2, 0x6b4326);
        pb.brush.emis = if lamps_on { 185 } else { 30 };
        pb.brush.mat = if lamps_on { MAT_UNLIT } else { MAT_DEFAULT };
        pb.fill_rect(lx - 1, ly_l - 1, 3, 3, if lamps_on { 0xffd268 } else { 0xe87c54 });
        pb.put(lx, ly_l, if lamps_on { 0xfff8dc } else { 0xffb874 });
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
    } else if matches!(anim, PuppetAnimState::TendCrop) {
        // Handheld craft tool + tiny water/leaf work sparkle
        let tx_tool = sx + f * 7;
        pb.fill_rect(tx_tool, ry + 1, 1, 5, 0x8f5d38);
        pb.fill_rect(tx_tool + f, ry + 4, 2, 2, 0x9aa6b4);
        if (elapsed * 7.0 + seed).sin() > 0.2 {
            pb.put(tx_tool + f * 2, ry + 2, 0x86dcf8);
            pb.put(tx_tool + f, ry + 6, 0x9ce278);
        }
    }

    // 6. Rounded 10×8 pixel animal head with crisp warm-ink outline & fur shading
    pb.fill_rect(sx - 5, by - 19, 11, 9, INK);
    pb.fill_rect(sx - 4, by - 20, 9, 1, INK);
    pb.fill_rect(sx - 4, by - 19, 9, 8, p.fur);
    pb.fill_rect(sx - 3, by - 19, 5, 3, p.fur_hi);

    // Species facial markings (muzzle, calico patch, owl disc, glasses)
    match species {
        Species::Fox | Species::Shiba | Species::Bear => {
            pb.fill_rect(sx - 2, by - 14, 5, 3, p.fur_muzzle);
            pb.put(sx, by - 14, 0x261a18); // cute nose
        }
        Species::Cat => {
            // Ginger & dark-brown calico forehead patches!
            pb.fill_rect(sx - 4, by - 19, 3, 3, 0xd98442);
            pb.fill_rect(sx + 2, by - 19, 3, 2, 0x45342c);
            pb.put(sx, by - 13, 0xe88ca0);
        }
        Species::Owl => {
            pb.fill_rect(sx - 3, by - 17, 7, 5, p.fur_muzzle);
            // Round gold-rimmed spectacles + golden beak!
            pb.fill_rect(sx - 3, by - 16, 3, 3, 0xdcb454);
            pb.fill_rect(sx + 1, by - 16, 3, 3, 0xdcb454);
            pb.put(sx, by - 14, 0xe69838);
        }
        Species::Rabbit => {
            pb.put(sx, by - 13, 0xf29aa6);
        }
    }

    // Expressive eyes (with periodic blink) & rosy pixel cheeks
    let ex_l = sx + if f > 0 { -2 } else { -3 };
    let ex_r = sx + if f > 0 { 2 } else { 1 };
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

    // 7. Species ears & signature headwear (Rabbit long ears / Fox & Shiba ears / Bear bamboo hat / Owl tufts / Cat beret)
    match species {
        Species::Rabbit => {
            let ear_tilt = i32::from(jump > 0);
            pb.fill_rect(sx - 4, by - 25 + ear_tilt, 3, 6, INK);
            pb.fill_rect(sx + 2, by - 25, 3, 6, INK);
            pb.fill_rect(sx - 3, by - 24 + ear_tilt, 1, 5, p.fur_hi);
            pb.fill_rect(sx + 3, by - 24, 1, 5, p.fur_hi);
            pb.fill_rect(sx - 3, by - 23 + ear_tilt, 1, 3, p.ear_in);
            pb.fill_rect(sx + 3, by - 23, 1, 3, p.ear_in);
        }
        Species::Fox => {
            pb.fill_rect(sx - 5, by - 23, 3, 4, INK);
            pb.fill_rect(sx + 3, by - 23, 3, 4, INK);
            pb.fill_rect(sx - 4, by - 22, 2, 3, p.fur_hi);
            pb.fill_rect(sx + 3, by - 22, 2, 3, p.fur_hi);
            pb.put(sx - 4, by - 22, p.ear_in);
            pb.put(sx + 4, by - 22, p.ear_in);
        }
        Species::Shiba => {
            pb.fill_rect(sx - 5, by - 22, 3, 3, INK);
            pb.fill_rect(sx + 3, by - 22, 3, 3, INK);
            pb.fill_rect(sx - 4, by - 21, 2, 2, p.fur_hi);
            pb.fill_rect(sx + 3, by - 21, 2, 2, p.fur_hi);
            // Cute Shiba white eyebrow dots!
            pb.put(ex_l, by - 17, p.fur_muzzle);
            pb.put(ex_r, by - 17, p.fur_muzzle);
        }
        Species::Bear => {
            // Round bear ears + iconic woven Jiangnan bamboo straw hat (斗笠)!
            pb.fill_rect(sx - 5, by - 21, 3, 3, INK);
            pb.fill_rect(sx + 3, by - 21, 3, 3, INK);
            pb.put(sx - 4, by - 20, p.fur);
            pb.put(sx + 4, by - 20, p.fur);
            pb.fill_rect(sx - 7, by - 20, 15, 2, 0x9c7238);
            pb.fill_rect(sx - 5, by - 22, 11, 2, 0xd4a85a);
            pb.fill_rect(sx - 2, by - 23, 5, 1, 0xf2d288);
        }
        Species::Owl => {
            pb.fill_rect(sx - 5, by - 22, 2, 3, INK);
            pb.fill_rect(sx + 4, by - 22, 2, 3, INK);
            pb.put(sx - 4, by - 21, p.fur_hi);
            pb.put(sx + 4, by - 21, p.fur_hi);
        }
        Species::Cat => {
            pb.fill_rect(sx - 5, by - 22, 3, 3, INK);
            pb.fill_rect(sx + 3, by - 22, 3, 3, INK);
            pb.put(sx - 4, by - 21, 0xd98442);
            pb.put(sx + 4, by - 21, p.fur_hi);
            pb.put(sx - 3, by - 20, p.ear_in);
            pb.put(sx + 3, by - 20, p.ear_in);
            // Artist rose beret tilted slightly!
            pb.fill_rect(sx - 3, by - 22, 7, 2, p.coat_hi);
            pb.put(sx, by - 23, p.coat);
        }
    }

    // 7b. Charming Jiangnan Oiled-Paper Umbrella (油纸伞) held overhead when it rains!
    if is_raining {
        let (umb_main, umb_hi, umb_rim) = match species {
            Species::Rabbit => (0xc43c44_u32, 0xe86862_u32, 0xf6c878_u32),
            Species::Fox => (0x2f5494, 0x5282c8, 0xe8e2d0),
            Species::Bear => (0xc4943c, 0xe6be68, 0x5c3924),
            Species::Owl => (0x6c488c, 0x9670ba, 0xf2d07a),
            Species::Shiba => (0x347c54, 0x58a878, 0xf6e6b8),
            Species::Cat => (0xd97490, 0xf4a8bc, 0xfff4e0),
        };
        let uy = if matches!(species, Species::Rabbit | Species::Fox) {
            by - 27
        } else {
            by - 24
        };
        // Bamboo handle shaft held in paw
        pb.brush.depth = z.saturating_sub(15);
        pb.fill_rect(sx + f * 4, uy + 1, 1, (by - 9 - uy).max(8), 0x8f5d38);
        // Classic domed Jiangnan oiled-paper canopy (油纸伞) with ink rim, bamboo ribs & gilded finial
        pb.fill_rect(sx - 9, uy, 19, 2, INK);
        pb.fill_rect(sx - 7, uy - 2, 15, 2, INK);
        pb.fill_rect(sx - 4, uy - 3, 9, 1, INK);
        pb.fill_rect(sx - 2, uy - 4, 5, 1, INK);
        pb.fill_rect(sx - 8, uy, 17, 1, umb_rim);
        pb.fill_rect(sx - 6, uy - 1, 13, 1, umb_main);
        pb.fill_rect(sx - 5, uy - 2, 11, 1, umb_main);
        pb.fill_rect(sx - 3, uy - 3, 7, 1, umb_hi);
        pb.put(sx - 3, uy - 1, umb_hi);
        pb.put(sx + 3, uy - 1, umb_hi);
        pb.put(sx, uy - 4, 0xf6ce68);
    }

    // 8. Expressive floating pixel emote for Celebrate (★) or WaveAsk (?)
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
