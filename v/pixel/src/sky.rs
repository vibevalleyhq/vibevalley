//! Live immersive Bayer-dithered pixel-art sky gradient, twinkling stars, arcing sun/crescent-moon
//! disc, drifting cloud sea, and smooth overcast weather transitions.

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

#[inline]
fn smoothstep(t: f32) -> f32 {
    let x = t.clamp(0.0, 1.0);
    x * x * (3.0 - 2.0 * x)
}

#[inline]
fn lerp_rgb(a: u32, b: u32, t: f32) -> u32 {
    let u = t.clamp(0.0, 1.0);
    let ar = ((a >> 16) & 255) as f32;
    let ag = ((a >> 8) & 255) as f32;
    let ab = (a & 255) as f32;
    let br = ((b >> 16) & 255) as f32;
    let bg = ((b >> 8) & 255) as f32;
    let bb = (b & 255) as f32;
    let r = (ar + (br - ar) * u).round().clamp(0.0, 255.0) as u32;
    let g = (ag + (bg - ag) * u).round().clamp(0.0, 255.0) as u32;
    let bl = (ab + (bb - ab) * u).round().clamp(0.0, 255.0) as u32;
    (r << 16) | (g << 8) | bl
}

#[inline]
fn sample_sky_band(tones: &[u32], v_norm: f32) -> u32 {
    if tones.is_empty() {
        return 0x588ec0;
    }
    let scaled = v_norm.clamp(0.0, 1.0) * (tones.len() - 1) as f32;
    let i0 = scaled.floor() as usize;
    let i1 = (i0 + 1).min(tones.len() - 1);
    lerp_rgb(tones[i0], tones[i1], scaled - i0 as f32)
}

/// Paints a live, smoothly interpolated sky backdrop into every sky pixel (`depth >= 65_000`) so
/// time-of-day shifts, continuous timelapse cycles, and incoming rainclouds animate immersively
/// behind the cached static island geometry.
pub fn paint_dynamic_sky(pb: &mut PixelBuf, from: &SkyPalette<'_>, to: &SkyPalette<'_>, blend: f32, rain_overcast: f32, elapsed: f32) {
    let e = smoothstep(blend);
    let rain = smoothstep(rain_overcast);

    // Curved parabolic celestial arc during transitions so sun/moon glides smoothly overhead
    let arc_lift = (e * std::f32::consts::PI).sin() * 0.065;
    let disc_fx = from.disc_fx + (to.disc_fx - from.disc_fx) * e;
    let disc_fy = (from.disc_fy + (to.disc_fy - from.disc_fy) * e - arc_lift).clamp(0.08, 0.36);
    let dx_c = (pb.w as f32 * disc_fx) as i32;
    let dy_c = (pb.h as f32 * disc_fy) as i32;
    let disc_r = ((from.disc_r as f32) + ((to.disc_r - from.disc_r) as f32) * e).round() as i32;
    let disc_col = lerp_rgb(from.disc_col, to.disc_col, e);
    let night_fac = (if from.crescent_moon { 1.0 - e } else { 0.0 }) + (if to.crescent_moon { e } else { 0.0 });
    let crescent_moon = night_fac > 0.5;

    // Pre-bake a 7-band blended sky ramp + storm overcast veil so every pixel stays banded & crisp!
    let storm_day: [u32; 7] = [0x2a384a, 0x3b4c60, 0x4f6276, 0x677a8c, 0x7f91a0, 0x97a8b4, 0xadbcc4];
    let storm_night: [u32; 7] = [0x090f1d, 0x101a2e, 0x17253e, 0x20314e, 0x2a3f5e, 0x354d6c, 0x415b7a];
    let mut blended_sky = [0u32; 7];
    for (i, slot) in blended_sky.iter_mut().enumerate() {
        let vn = i as f32 / 6.0;
        let base_col = lerp_rgb(sample_sky_band(from.sky_tones, vn), sample_sky_band(to.sky_tones, vn), e);
        let storm_col = lerp_rgb(storm_day[i], storm_night[i], night_fac);
        *slot = lerp_rgb(base_col, storm_col, rain * 0.78);
    }

    let storm_cloud_day: [u32; 4] = [0x3c4b5c, 0x526374, 0x6f8192, 0x94a6b4];
    let storm_cloud_night: [u32; 4] = [0x142034, 0x1e2e46, 0x2c405c, 0x425a78];
    let mut blended_clouds = [0u32; 4];
    for i in 0..4 {
        let base_c = lerp_rgb(from.cloud_tones[i], to.cloud_tones[i], e);
        let storm_c = lerp_rgb(storm_cloud_day[i], storm_cloud_night[i], night_fac);
        blended_clouds[i] = lerp_rgb(base_c, storm_c, rain * 0.82);
    }

    const BAYER4: [f32; 16] = [0.0, 8.0, 2.0, 10.0, 12.0, 4.0, 14.0, 6.0, 3.0, 11.0, 1.0, 9.0, 15.0, 7.0, 13.0, 5.0];
    let n = blended_sky.len() as f32;
    let glow_scale = (1.0 - rain * 0.72).max(0.18);

    for y in 0..pb.h {
        let row = y * pb.w;
        for x in 0..pb.w {
            let idx_px = row + x;
            if pb.depth[idx_px] < 65_000 {
                continue;
            }
            let warp = (value_noise(x as f32 * 0.012, 0.5, 19) - 0.5) * 6.0;
            let t = ((y as f32 + warp) / pb.h.max(1) as f32).clamp(0.0, 1.0).powf(1.08);
            let mut v = t * (n - 1.0);
            let dist = (((x as i32 - dx_c) as f32) / 86.0).hypot(((y as i32 - dy_c) as f32) / 62.0);
            if dist < 1.0 {
                let g = (1.0 - dist) * (1.0 - dist) * glow_scale;
                v = (v + g * 1.9).min(n - 1.0);
            }
            let base = v.floor() as usize;
            let frac = v - base as f32;
            let bayer = BAYER4[((y & 3) << 2) | (x & 3)] / 16.0;
            let ci = if frac > 0.72 && (frac - 0.72) / 0.28 > bayer {
                (base + 1).min(blended_sky.len() - 1)
            } else {
                base.min(blended_sky.len() - 1)
            };
            pb.albedo[idx_px] = blended_sky[ci];
            pb.depth[idx_px] = 65_000;
            pb.emis[idx_px] = 0;
            pb.occ[idx_px] = 0;
            pb.mat[idx_px] = MAT_UNLIT;
        }
    }

    // Twinkling stars fading smoothly with dusk/dawn and hiding behind incoming rain clouds
    let star_density = (from.star_density + (to.star_density - from.star_density) * e) * (1.0 - rain * 0.82);
    if star_density > 0.0001 {
        for y in 4..(pb.h / 2) {
            let row = y * pb.w;
            for x in 4..(pb.w.saturating_sub(4)) {
                let idx_px = row + x;
                if pb.depth[idx_px] < 65_000 {
                    continue;
                }
                let h = hash2(x as i32, y as i32, 51);
                if h < star_density {
                    let twinkle = 0.65 + 0.35 * (elapsed * (2.2 + h * 400.0) + x as f32 * 0.3).sin();
                    let bright = h < star_density * 0.28;
                    pb.albedo[idx_px] = if bright { 0xfff0c4 } else { 0xc8dcf6 };
                    pb.emis[idx_px] = ((if bright { 110.0 } else { 42.0 }) * twinkle) as u8;
                }
            }
        }
    }

    // Glowing sun or crescent moon (veiled gently during heavy rain)
    let disc_vis = (1.0 - rain * 0.78).max(0.0);
    if disc_vis > 0.12 && disc_r > 0 {
        let disc_emis = ((if crescent_moon { 90.0 } else { 105.0 }) * disc_vis) as u8;
        for dy in -disc_r..=disc_r {
            let py = dy_c + dy;
            if py < 0 || py >= pb.h as i32 {
                continue;
            }
            for dx in -disc_r..=disc_r {
                let px = dx_c + dx;
                if px < 0 || px >= pb.w as i32 {
                    continue;
                }
                if dx * dx + dy * dy <= disc_r * disc_r {
                    if crescent_moon && (dx - 3) * (dx - 3) + (dy - 2) * (dy - 2) < (disc_r - 2) * (disc_r - 2) {
                        continue;
                    }
                    let idx_px = (py as usize) * pb.w + (px as usize);
                    if pb.depth[idx_px] < 65_000 {
                        continue;
                    }
                    let rim = dx * dx + dy * dy > (disc_r - 2) * (disc_r - 2);
                    let raw = if rim { disc_col } else { 0xfffef4 };
                    pb.albedo[idx_px] = lerp_rgb(pb.albedo[idx_px], raw, disc_vis);
                    pb.emis[idx_px] = disc_emis;
                }
            }
        }
    }

    // Drifting pixel cloud sea that gently scrolls and thickens into storm banks as rain rolls in!
    let drift_hi = elapsed * (3.6 + rain * 6.5);
    let drift_lo = elapsed * (2.2 + rain * 4.0);
    let bands = [
        (12, (pb.h * 36) / 100, (0.62 - rain * 0.17).max(0.42), 37_u32, drift_hi),
        ((pb.h * 64) / 100, pb.h.saturating_sub(4), (0.56 - rain * 0.12).max(0.40), 91_u32, drift_lo),
    ];
    for (y0, y1, thresh, seed, drift) in bands {
        let span = y1.saturating_sub(y0).max(1) as f32;
        for y in y0..y1 {
            let ey = (y - y0) as f32 / span;
            let env = (ey * std::f32::consts::PI).sin().powf(0.65);
            let row = y * pb.w;
            for x in 0..pb.w {
                let idx_px = row + x;
                if pb.depth[idx_px] < 65_000 {
                    continue;
                }
                let sx = x as f32 + drift;
                let d = (value_noise(sx * 0.022, y as f32 * 0.065, seed) * 0.65 + value_noise(sx * 0.055 + 4.0, y as f32 * 0.14, seed + 2) * 0.35) * env;
                if d > thresh {
                    let top_d = (value_noise(sx * 0.022, (y as f32 - 3.0) * 0.065, seed) * 0.65
                        + value_noise(sx * 0.055 + 4.0, (y as f32 - 3.0) * 0.14, seed + 2) * 0.35)
                        * env;
                    let ci = if top_d <= thresh {
                        3
                    } else if d > thresh + 0.14 {
                        2
                    } else if ey > 0.68 {
                        0
                    } else {
                        1
                    };
                    pb.albedo[idx_px] = blended_clouds[ci];
                    pb.emis[idx_px] = 0;
                }
            }
        }
    }
}

/// Paints a static single-palette sky backdrop (convenience wrapper over [`paint_dynamic_sky`]).
pub fn paint_sky_backdrop(pb: &mut PixelBuf, pal: &SkyPalette<'_>) {
    paint_dynamic_sky(pb, pal, pal, 1.0, 0.0, 0.0);
}
