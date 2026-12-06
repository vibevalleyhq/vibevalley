//! Banded Bayer-dithered pixel-art sky gradient, stars, sun/crescent-moon disc, and cloud sea.

use crate::gbuf::{MAT_UNLIT, PixelBuf, hash2, value_noise};

#[derive(Clone, Copy)]
pub struct SkyPalette<'a> {
    pub sky_tones: &'a [u32],
    pub cloud_tones: [u32; 4],
    pub disc_fx: f32,
    pub disc_fy: f32,
    pub disc_r: i32,
    pub disc_col: u32,
    pub crescent_moon: bool,
    pub star_density: f32,
}

/// Paints a banded atmospheric sky gradient, optional stars, sun/moon disc, and drifting cloud sea.
pub fn paint_sky_backdrop(pb: &mut PixelBuf, pal: &SkyPalette<'_>) {
    let dx_c = (pb.w as f32 * pal.disc_fx) as i32;
    let dy_c = (pb.h as f32 * pal.disc_fy) as i32;

    pb.brush.depth = 65_000;
    pb.brush.emis = 0;
    pb.brush.occ = 0;
    pb.brush.mat = MAT_UNLIT;
    pb.brush.ztest = false;

    const BAYER4: [f32; 16] = [0.0, 8.0, 2.0, 10.0, 12.0, 4.0, 14.0, 6.0, 3.0, 11.0, 1.0, 9.0, 15.0, 7.0, 13.0, 5.0];
    let sky_tones = pal.sky_tones;
    let n = sky_tones.len().max(1) as f32;
    for y in 0..pb.h {
        for x in 0..pb.w {
            let warp = (value_noise(x as f32 * 0.012, 0.5, 19) - 0.5) * 6.0;
            let t = ((y as f32 + warp) / pb.h.max(1) as f32).clamp(0.0, 1.0).powf(1.08);
            let mut v = t * (n - 1.0);
            let dist = (((x as i32 - dx_c) as f32) / 86.0).hypot(((y as i32 - dy_c) as f32) / 62.0);
            if dist < 1.0 {
                let g = (1.0 - dist) * (1.0 - dist);
                v = (v + g * 1.9).min(n - 1.0);
            }
            let base = v.floor() as usize;
            let frac = v - base as f32;
            let bayer = BAYER4[((y & 3) << 2) | (x & 3)] / 16.0;
            let idx = if frac > 0.72 && (frac - 0.72) / 0.28 > bayer {
                (base + 1).min(sky_tones.len() - 1)
            } else {
                base.min(sky_tones.len() - 1)
            };
            pb.put(x as i32, y as i32, sky_tones[idx]);
        }
    }

    if pal.star_density > 0.0 {
        for y in 4..(pb.h / 2) {
            for x in 4..(pb.w.saturating_sub(4)) {
                let h = hash2(x as i32, y as i32, 51);
                if h < pal.star_density {
                    let bright = h < pal.star_density * 0.25;
                    pb.brush.emis = if bright { 110 } else { 40 };
                    pb.put(x as i32, y as i32, if bright { 0xfff0c4 } else { 0xc8dcf6 });
                }
            }
        }
        pb.brush.emis = 0;
    }

    pb.brush.emis = if pal.crescent_moon { 90 } else { 105 };
    let disc_r = pal.disc_r;
    for dy in -disc_r..=disc_r {
        for dx in -disc_r..=disc_r {
            if dx * dx + dy * dy <= disc_r * disc_r {
                if pal.crescent_moon && (dx - 3) * (dx - 3) + (dy - 2) * (dy - 2) < (disc_r - 2) * (disc_r - 2) {
                    continue;
                }
                let rim = dx * dx + dy * dy > (disc_r - 2) * (disc_r - 2);
                pb.put(dx_c + dx, dy_c + dy, if rim { pal.disc_col } else { 0xfffef4 });
            }
        }
    }
    pb.brush.emis = 0;

    let bands = [
        (14, (pb.h * 34) / 100, 0.62_f32, 37_u32),
        ((pb.h * 64) / 100, pb.h.saturating_sub(4), 0.56_f32, 91_u32),
    ];
    for (y0, y1, thresh, seed) in bands {
        let span = y1.saturating_sub(y0).max(1) as f32;
        for y in y0..y1 {
            let ey = (y - y0) as f32 / span;
            let env = (ey * std::f32::consts::PI).sin().powf(0.65);
            for x in 0..pb.w {
                let d = (value_noise(x as f32 * 0.022, y as f32 * 0.065, seed) * 0.65 + value_noise(x as f32 * 0.055 + 4.0, y as f32 * 0.14, seed + 2) * 0.35)
                    * env;
                if d > thresh {
                    let top_d = (value_noise(x as f32 * 0.022, (y as f32 - 3.0) * 0.065, seed) * 0.65
                        + value_noise(x as f32 * 0.055 + 4.0, (y as f32 - 3.0) * 0.14, seed + 2) * 0.35)
                        * env;
                    let idx = if top_d <= thresh {
                        3
                    } else if d > thresh + 0.14 {
                        2
                    } else if ey > 0.68 {
                        0
                    } else {
                        1
                    };
                    pb.put(x as i32, y as i32, pal.cloud_tones[idx]);
                }
            }
        }
    }
    pb.brush.ztest = true;
}
