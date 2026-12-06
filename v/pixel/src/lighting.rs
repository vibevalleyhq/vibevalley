//! Allocation-free deferred 2D lighting, diagonal god rays, cloud-shadow modulation,
//! tight 2-pass emissive bloom, ACES filmic grading, optical vignette, 4×4 Bayer dither,
//! and crisp nearest-neighbor `BGRA8` upscaling.

use crate::gbuf::{MAT_UNLIT, PixelBuf};

#[derive(Clone, Copy, Debug)]
pub struct PointLight {
    pub x: f32,
    pub y: f32,
    pub radius: f32,
    pub intensity: f32,
    pub color: [f32; 3],
}

#[derive(Clone, Copy, Debug)]
pub struct MoodLight {
    pub sun_dir: [f32; 2],
    pub sun_color: [f32; 3],
    pub sun_intensity: f32,
    pub ambient: [f32; 3],
    pub lamp_mul: f32,
    pub exposure: f32,
    pub lit_clamp: f32,
}

impl MoodLight {
    pub fn daylight() -> Self {
        Self {
            sun_dir: [-0.62, -0.78],
            sun_color: [1.0, 0.96, 0.85],
            sun_intensity: 0.98,
            ambient: [0.42, 0.45, 0.49],
            lamp_mul: 0.0,
            exposure: 1.02,
            lit_clamp: 1.12,
        }
    }

    pub fn lerp(a: Self, b: Self, t: f32) -> Self {
        let t = t.clamp(0.0, 1.0);
        let e = t * t * (3.0 - 2.0 * t);
        let l1 = |x: f32, y: f32| x + (y - x) * e;
        let l3 = |x: [f32; 3], y: [f32; 3]| [l1(x[0], y[0]), l1(x[1], y[1]), l1(x[2], y[2])];
        Self {
            sun_dir: [l1(a.sun_dir[0], b.sun_dir[0]), l1(a.sun_dir[1], b.sun_dir[1])],
            sun_color: l3(a.sun_color, b.sun_color),
            sun_intensity: l1(a.sun_intensity, b.sun_intensity),
            ambient: l3(a.ambient, b.ambient),
            lamp_mul: l1(a.lamp_mul, b.lamp_mul),
            exposure: l1(a.exposure, b.exposure),
            lit_clamp: l1(a.lit_clamp, b.lit_clamp),
        }
    }
}

#[derive(Clone, Copy, Debug)]
pub struct AtmosphereConfig {
    pub mood: MoodLight,
    pub god_ray_strength: f32,
    pub god_ray_color: [f32; 3],
    pub god_ray_from_left: bool,
    pub cloud_shadow_strength: f32,
    pub rain_wetness: f32,
    pub elapsed: f32,
}

/// Persistent zero-allocation post-process scratch buffers for hot render loops.
#[derive(Default)]
pub struct LightingScratch {
    pub art_rgb: Vec<[f32; 3]>,
    pub bloom_tmp: Vec<[f32; 3]>,
    pub bloom_h: Vec<[f32; 3]>,
    pub art_bgra: Vec<u32>,
}

impl LightingScratch {
    pub fn estimated_bytes(&self) -> usize {
        (self.art_rgb.capacity() + self.bloom_tmp.capacity() + self.bloom_h.capacity()) * std::mem::size_of::<[f32; 3]>()
            + self.art_bgra.capacity() * std::mem::size_of::<u32>()
    }

    pub fn release(&mut self) {
        self.art_rgb = Vec::new();
        self.bloom_tmp = Vec::new();
        self.bloom_h = Vec::new();
        self.art_bgra = Vec::new();
    }
}

/// 4×4 Bayer ordered dither matrix normalized to `[-0.5, 0.5]` for banding-free gradients.
pub const BAYER_4X4: [f32; 16] = [
    -0.46875, 0.03125, -0.34375, 0.15625, 0.28125, -0.21875, 0.40625, -0.09375, -0.28125, 0.21875, -0.40625, 0.09375, 0.46875, -0.03125, 0.34375, -0.15625,
];

/// Smooth ACES-inspired filmic highlight roll-off (preserves luminous golden warmth without harsh clipping).
#[inline]
pub fn filmic_tonemap(x: f32) -> f32 {
    let v = x.max(0.0);
    let a = 2.51;
    let b = 0.03;
    let c = 2.43;
    let d = 0.59;
    let e = 0.14;
    let aces = ((v * (a * v + b)) / (v * (c * v + d) + e)).clamp(0.0, 1.0);
    let crisp = (v / (1.0 + (v - 0.85).max(0.0) * 0.72)).clamp(0.0, 1.0);
    crisp * 0.45 + aces * 0.55
}

/// Shades `gbuf` with deferred 2D lighting, diagonal god rays, cloud shadows, tight emissive bloom,
/// ACES filmic grading, optical vignette, and 4×4 Bayer dither, then upscales crisp nearest-neighbor
/// into `out_bgra` (`dst_w × dst_h × 4`) with zero per-frame heap allocations.
pub fn shade_and_upscale_bgra(
    gbuf: &PixelBuf,
    atmo: &AtmosphereConfig,
    lights: &[PointLight],
    scratch: &mut LightingScratch,
    dst_w: u32,
    dst_h: u32,
    out_bgra: &mut Vec<u8>,
) {
    let w = gbuf.w;
    let h = gbuf.h;
    let len = w * h;
    scratch.art_rgb.resize(len, [0.0; 3]);
    scratch.bloom_tmp.resize(len, [0.0; 3]);
    scratch.bloom_h.resize(len, [0.0; 3]);
    scratch.art_bgra.resize(len, 0);

    let ml = atmo.mood;
    let dl = (ml.sun_dir[0] * ml.sun_dir[0] + ml.sun_dir[1] * ml.sun_dir[1]).sqrt().max(1e-4);
    let sx_d = ml.sun_dir[0] / dl;
    let sy_d = ml.sun_dir[1] / dl;

    let inv_w = 1.0 / (w.max(1) as f32);
    let inv_h = 1.0 / (h.max(1) as f32);

    for y in 0..h {
        let fy = y as f32;
        let ny_scr = fy * inv_h;
        let row = y * w;
        for x in 0..w {
            let idx = row + x;
            let col = gbuf.albedo[idx];
            let ar = ((col >> 16) & 0xff) as f32 / 255.0;
            let ag = ((col >> 8) & 0xff) as f32 / 255.0;
            let ab = (col & 0xff) as f32 / 255.0;

            let is_sky = gbuf.depth[idx] >= 64_500;
            if gbuf.mat[idx] == MAT_UNLIT || is_sky {
                let emis = gbuf.emis[idx] as f32 / 255.0;
                let boost = 1.0 + emis * 0.45;
                let mut rr = ar * boost;
                let mut rg = ag * boost;
                let mut rb = ab * boost;
                if is_sky && atmo.god_ray_strength > 0.0 {
                    let fx = x as f32;
                    let diag = if atmo.god_ray_from_left {
                        fx * 0.018 - fy * 0.026
                    } else {
                        fx * 0.018 + fy * 0.026
                    };
                    let shaft = ((diag + atmo.elapsed * 0.08).sin() * 0.5 + 0.5).powi(3) * (1.0 - ny_scr).max(0.0);
                    let g = shaft * atmo.god_ray_strength * 0.85;
                    rr += atmo.god_ray_color[0] * g;
                    rg += atmo.god_ray_color[1] * g;
                    rb += atmo.god_ray_color[2] * g;
                }
                scratch.art_rgb[idx] = [rr, rg, rb];
                scratch.bloom_tmp[idx] = if emis > 0.25 {
                    [ar * emis * 0.85, ag * emis * 0.85, ab * emis * 0.85]
                } else {
                    [0.0; 3]
                };
                continue;
            }

            let nx = gbuf.nx[idx] as f32 / 127.0;
            let ny = gbuf.ny[idx] as f32 / 127.0;
            let ao = 1.0 - (gbuf.ao[idx] as f32 / 255.0) * 0.48;

            let fx = x as f32;
            let cloud_mod = if atmo.cloud_shadow_strength > 0.0 {
                let cw = ((fx * 0.012 + fy * 0.008 - atmo.elapsed * 0.16).sin() * (fx * 0.007 - fy * 0.011 - atmo.elapsed * 0.10).cos()).max(0.0);
                1.0 - cw * atmo.cloud_shadow_strength
            } else {
                1.0
            };
            let ndl = (nx * sx_d + ny * sy_d + 0.55).clamp(0.0, 1.35) / 1.35;
            let key = ndl * ml.sun_intensity * cloud_mod;
            let hemi = 0.85 + (-ny * 0.18);

            let mut lr = (ml.ambient[0] * hemi + ml.sun_color[0] * key) * ao;
            let mut lg = (ml.ambient[1] * hemi + ml.sun_color[1] * key) * ao;
            let mut lb = (ml.ambient[2] * hemi + ml.sun_color[2] * key) * ao;

            for l in lights {
                let dx = fx - l.x;
                let dy = fy - l.y;
                let r2 = l.radius * l.radius;
                let d2 = dx * dx + dy * dy;
                if d2 < r2 {
                    let u = 1.0 - (d2 / r2).sqrt();
                    let fall = u * u * l.intensity;
                    lr += l.color[0] * fall;
                    lg += l.color[1] * fall;
                    lb += l.color[2] * fall;
                }
            }

            // Wetness darkening & cool mist tint during rain (烟雨江南)
            let wet = atmo.rain_wetness.clamp(0.0, 1.0);
            if wet > 0.01 {
                let wet_darken = 1.0 - wet * 0.14;
                lr = lr * wet_darken + wet * 0.03;
                lg = lg * wet_darken + wet * 0.05;
                lb = lb * (1.0 - wet * 0.06) + wet * 0.09;
            }

            let max_c = lr.max(lg).max(lb);
            if max_c > ml.lit_clamp {
                let s = ml.lit_clamp / max_c;
                lr *= s;
                lg *= s;
                lb *= s;
            }

            let emis = gbuf.emis[idx] as f32 / 255.0;
            let mut rr = ar * lr * ml.exposure + ar * emis * 1.18;
            let mut rg = ag * lg * ml.exposure + ag * emis * 1.18;
            let mut rb = ab * lb * ml.exposure + ab * emis * 1.18;

            if atmo.god_ray_strength > 0.0 {
                let diag = if atmo.god_ray_from_left {
                    fx * 0.018 - fy * 0.026
                } else {
                    fx * 0.018 + fy * 0.026
                };
                let shaft = ((diag + atmo.elapsed * 0.08).sin() * 0.5 + 0.5).powi(3) * (1.0 - ny_scr * 0.7).max(0.0);
                let g = shaft * atmo.god_ray_strength * 0.55;
                rr += atmo.god_ray_color[0] * g;
                rg += atmo.god_ray_color[1] * g;
                rb += atmo.god_ray_color[2] * g;
            }

            scratch.art_rgb[idx] = [filmic_tonemap(rr), filmic_tonemap(rg), filmic_tonemap(rb)];
            scratch.bloom_tmp[idx] = if emis > 0.30 {
                [ar * emis * 0.74, ag * emis * 0.74, ab * emis * 0.74]
            } else {
                [0.0; 3]
            };
        }
    }

    for y in 0..h {
        let row = y * w;
        for x in 0..w {
            let mut acc = [0.0_f32; 3];
            let x0 = x.saturating_sub(2);
            let x1 = (x + 2).min(w - 1);
            let inv = 1.0 / (x1 - x0 + 1) as f32;
            for ix in x0..=x1 {
                let c = scratch.bloom_tmp[row + ix];
                acc[0] += c[0];
                acc[1] += c[1];
                acc[2] += c[2];
            }
            scratch.bloom_h[row + x] = [acc[0] * inv, acc[1] * inv, acc[2] * inv];
        }
    }
    for y in 0..h {
        let y0 = y.saturating_sub(2);
        let y1 = (y + 2).min(h - 1);
        let inv = 1.0 / (y1 - y0 + 1) as f32;
        let vy = (y as f32 * inv_h - 0.5) * 2.0;
        let vy2 = vy * vy;
        for x in 0..w {
            let mut acc = [0.0_f32; 3];
            for iy in y0..=y1 {
                let c = scratch.bloom_h[iy * w + x];
                acc[0] += c[0];
                acc[1] += c[1];
                acc[2] += c[2];
            }
            let idx = y * w + x;
            let vx = (x as f32 * inv_w - 0.5) * 2.0;
            let vig = (1.0 - (vx * vx + vy2) * 0.085).clamp(0.82, 1.0);
            let dither = BAYER_4X4[((y & 3) << 2) | (x & 3)] * (1.2 / 255.0);
            let r = ((scratch.art_rgb[idx][0] + acc[0] * inv * 0.78) * vig + dither).clamp(0.0, 1.0);
            let g = ((scratch.art_rgb[idx][1] + acc[1] * inv * 0.78) * vig + dither).clamp(0.0, 1.0);
            let b = ((scratch.art_rgb[idx][2] + acc[2] * inv * 0.78) * vig + dither).clamp(0.0, 1.0);
            let rb = (r * 255.0).round() as u32;
            let gb = (g * 255.0).round() as u32;
            let bb = (b * 255.0).round() as u32;
            scratch.art_bgra[idx] = 0xff00_0000 | (rb << 16) | (gb << 8) | bb;
        }
    }

    let art_bgra = &scratch.art_bgra;
    let dw = dst_w.max(1) as usize;
    let dh = dst_h.max(1) as usize;
    let needed = dw * dh * 4;
    out_bgra.resize(needed, 0xff);
    for dy in 0..dh {
        let sy = (dy * h / dh).min(h - 1);
        let src_row = sy * w;
        let dst_row = dy * dw * 4;
        for dx in 0..dw {
            let sx = (dx * w / dw).min(w - 1);
            let px = art_bgra[src_row + sx].to_le_bytes();
            let o = dst_row + dx * 4;
            out_bgra[o..o + 4].copy_from_slice(&px);
        }
    }
}
