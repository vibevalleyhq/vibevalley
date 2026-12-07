//! Atmospheric sky gradient, stars, Bayer-4×4 sun/moon halo, layered clouds, and cloud-sea backdrop.

use crate::world::TimeOfDay;

use super::gbuf::{Brush, GBuffer, MaterialKind, hash2, value_noise};
use super::mood::MoodConfig;
use super::palette::BAYER_4X4;

pub fn paint_sky_backdrop(pb: &mut GBuffer, tod: TimeOfDay, mood: &MoodConfig) {
    let w = pb.w as i32;
    let h = pb.h as i32;
    let (dx, dy, dr, dcol) = mood.disc;
    let bands = mood.sky.len().max(1);

    pb.brush = Brush {
        z: 1.0,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Unlit,
        ztest: false,
    };

    for y in 0..h {
        let yf = y as f32 / h as f32;
        for x in 0..w {
            let warp = (value_noise(x as f32 * 0.015, y as f32 * 0.025, 19) - 0.5) * 0.045;
            let t = (yf.powf(1.08) + warp).clamp(0.0, 0.999);
            let mut band = (t * bands as f32) as usize;
            let gdx = (x - dx) as f32 / 56.0;
            let gdy = (y - dy) as f32 / 46.0;
            let gd = gdx * gdx + gdy * gdy;
            if gd < 1.0 {
                let bayer = BAYER_4X4[((y as usize & 3) << 2) | (x as usize & 3)];
                if gd < 0.55 || ((1.0 - gd) / 0.45) > bayer {
                    band = (band + 1).min(bands - 1);
                }
            }
            pb.put(x, y, mood.sky[band.min(bands - 1)]);
        }
    }

    if mood.stars > 0.0 {
        let star_cols = [0xc8dcf6, 0xf4f8ff, 0xffe8b2];
        for y in 4..132 {
            for x in 4..(w - 4) {
                let hval = hash2(x, y, 51);
                if hval < 0.0020 * mood.stars {
                    let col = star_cols[((x as u32 + y as u32) as usize) % star_cols.len()];
                    pb.brush.emis = if hval < 0.0006 * mood.stars { 90 } else { 30 };
                    pb.put(x, y, col);
                }
            }
        }
        pb.brush.emis = 0;
    }

    paint_cloud_band(
        pb,
        16,
        96,
        if tod == TimeOfDay::Night { 0.64 } else { 0.56 },
        &mood.cloud_tones,
        mood.cloud_light_dir,
        37,
        0.96,
    );

    pb.brush = Brush {
        z: 0.95,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: if tod == TimeOfDay::Night { 85 } else { 95 },
        mat: MaterialKind::Unlit,
        ztest: false,
    };
    for y in (dy - dr - 1)..=(dy + dr + 1) {
        for x in (dx - dr - 1)..=(dx + dr + 1) {
            let rx = (x - dx) as f32;
            let ry = (y - dy) as f32;
            let d2 = rx * rx + ry * ry;
            let r2 = (dr * dr) as f32;
            if d2 > r2 {
                continue;
            }
            if mood.crescent_moon {
                let cx = rx - dr as f32 * 0.42;
                let cy = ry + dr as f32 * 0.20;
                if cx * cx + cy * cy < r2 * 0.72 {
                    continue;
                }
            }
            let col = if d2 < r2 * 0.55 { 0xfffef4 } else { dcol };
            pb.put(x, y, col);
        }
    }
    pb.brush.emis = 0;
    pb.brush.ztest = true;
}

pub fn paint_cloud_sea(pb: &mut GBuffer, mood: &MoodConfig) {
    paint_cloud_band(pb, 174, 266, 0.56, &mood.sea_tones, mood.cloud_light_dir, 91, 0.84);
}

#[allow(clippy::too_many_arguments)]
fn paint_cloud_band(pb: &mut GBuffer, top: i32, bottom: i32, threshold: f32, tones: &[u32; 4], light_dir: f32, seed: u32, z: f32) {
    let w = pb.w as i32;
    let span = (bottom - top).max(1) as f32;
    pb.brush = Brush {
        z,
        nx: 0.0,
        ny: 0.0,
        occ: 0,
        emis: 0,
        mat: MaterialKind::Unlit,
        ztest: false,
    };
    for y in top..bottom.min(pb.h as i32) {
        let v_frac = (y - top) as f32 / span;
        let v_env = (v_frac * std::f32::consts::PI).sin();
        for x in 0..w {
            let n1 = value_noise(x as f32 * 0.012, y as f32 * 0.075, seed);
            let n2 = value_noise(x as f32 * 0.028, y as f32 * 0.14, seed + 17) * 0.40;
            let density = (n1 * 0.74 + n2 * 0.46) * (0.48 + 0.52 * v_env);
            if density < threshold {
                continue;
            }
            let above = value_noise((x as f32 - light_dir * 3.0) * 0.012, (y as f32 - 3.0) * 0.075, seed);
            let below = value_noise(x as f32 * 0.012, (y as f32 + 3.0) * 0.075, seed);
            let tier = if density > threshold + 0.14 && above < n1 {
                3
            } else if density > threshold + 0.08 {
                2
            } else if below > n1 + 0.04 {
                0
            } else {
                1
            };
            pb.put(x, y, tones[tier]);
        }
    }
    pb.brush.ztest = true;
}
