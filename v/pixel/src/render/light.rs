//! Deferred 2D Pixelcore lighting, screen-space cast shadows, soft point lights, emissive bloom,
//! atmospheric color grading, and Oklab Bayer-4×4 palette quantization.

use super::gbuf::{ART_H, ART_LEN, ART_W, GBuffer, MaterialKind, OCC_CAST};
use super::mood::MoodConfig;
use super::palette::{PaletteLut, hex_to_linear, linear_to_srgb_byte};

/// Soft local 2D point light (lanterns, glowing windows, radio beacon, ripe harvest glow).
#[derive(Debug, Clone, Copy)]
pub struct PointLight {
    pub x: f32,
    pub y: f32,
    pub radius: f32,
    pub intensity: f32,
    pub color: [f32; 3],
}

/// Reusable scratch buffers for zero-allocation 60 FPS deferred lighting + bloom.
pub struct LightScratch {
    /// Linear RGB lit HDR buffer (`ART_W * ART_H`).
    hdr: Vec<[f32; 3]>,
    /// Bloom ping-pong buffers (quarter-res `120 × 68`).
    bloom_a: Vec<[f32; 3]>,
    bloom_b: Vec<[f32; 3]>,
}

const BLOOM_W: usize = ART_W / 2;
const BLOOM_H: usize = ART_H / 2;

impl Default for LightScratch {
    fn default() -> Self {
        Self {
            hdr: vec![[0.0; 3]; ART_LEN],
            bloom_a: vec![[0.0; 3]; BLOOM_W * BLOOM_H],
            bloom_b: vec![[0.0; 3]; BLOOM_W * BLOOM_H],
        }
    }
}

impl LightScratch {
    /// Evaluates full Pixelcore deferred 2D lighting + bloom + palette snap into `out_art_rgb` (`ART_W * ART_H * 3`).
    pub fn shade_frame(&mut self, gbuf: &GBuffer, mood: &MoodConfig, lut: &PaletteLut, lights: &[PointLight], out_art_rgb: &mut Vec<u8>) {
        let w = gbuf.w;
        let h = gbuf.h;
        out_art_rgb.resize(w * h * 3, 0);

        // Compute directional sun vector in 2D screen space + elevation.
        let az = mood.sun_azimuth_deg.to_radians();
        let el = mood.sun_elevation_deg.to_radians();
        let lx = az.cos() * el.cos();
        let ly = -el.sin();
        // 2D shadow march direction toward the sun.
        let march_dx = az.cos();
        let march_dy = -0.58 - 0.25 * el.sin();
        let march_len = (march_dx * march_dx + march_dy * march_dy).sqrt().max(1e-4);
        let sdx = march_dx / march_len;
        let sdy = march_dy / march_len;

        // Pass 1: Base deferred lighting (ambient + AO + directional key + cast shadow + point lights + emissive).
        for y in 0..h {
            let row = y * w;
            let yf = y as f32;
            for x in 0..w {
                let idx = row + x;
                let mat = gbuf.mat[idx];
                let albedo = hex_to_linear(gbuf.albedo[idx]);
                let emis = gbuf.emis[idx] as f32 / 255.0;

                if mat == MaterialKind::Unlit {
                    let boost = 1.0 + emis * 1.35;
                    self.hdr[idx] = [albedo[0] * boost, albedo[1] * boost, albedo[2] * boost];
                    continue;
                }

                let ao = gbuf.ao[idx] as f32 / 255.0;
                let nx = gbuf.nx[idx];
                let ny = gbuf.ny[idx];
                let z = gbuf.depth[idx];

                // Directional wrapped diffuse term from per-face isometric normal.
                let ndotl = (nx * lx + ny * ly).clamp(-1.0, 1.0);
                let wrap = match mat {
                    MaterialKind::Foliage => 0.42,
                    MaterialKind::Water => 0.35,
                    _ => 0.28,
                };
                let diff = ((ndotl + wrap) / (1.0 + wrap)).clamp(0.0, 1.0);

                // Subtle specular sheen on slate roofs & jade canal water.
                let spec = match mat {
                    MaterialKind::Roof => (ndotl.max(0.0)).powf(6.0) * 0.16,
                    MaterialKind::Water => (ndotl.max(0.0)).powf(8.0) * 0.26,
                    _ => 0.0,
                };

                // Screen-space cast shadow march along key light direction (fast 10-step march).
                let mut shadow = 1.0f32;
                if diff > 0.05 && z < 0.72 {
                    let mut hit = false;
                    let xf = x as f32;
                    for step in 2..=14 {
                        let dist = step as f32 * 1.4;
                        let sx = (xf + sdx * dist) as i32;
                        let sy = (yf + sdy * dist) as i32;
                        if sx < 0 || sy < 0 || sx >= w as i32 || sy >= h as i32 {
                            break;
                        }
                        let sidx = (sy as usize) * w + (sx as usize);
                        if gbuf.occ[sidx] == OCC_CAST && gbuf.depth[sidx] + 0.008 < z {
                            hit = true;
                            break;
                        }
                    }
                    if hit {
                        shadow = 0.48;
                    }
                }

                // Ambient sky bounce + directional key light.
                let up_factor = ((-ny) * 0.5 + 0.5).clamp(0.0, 1.0);
                let mut lr = mood.ambient_near[0] * (0.65 + 0.35 * up_factor) * ao + mood.sun_color[0] * mood.sun_intensity * (diff * shadow + spec);
                let mut lg = mood.ambient_near[1] * (0.65 + 0.35 * up_factor) * ao + mood.sun_color[1] * mood.sun_intensity * (diff * shadow + spec);
                let mut lb = mood.ambient_near[2] * (0.65 + 0.35 * up_factor) * ao + mood.sun_color[2] * mood.sun_intensity * (diff * shadow + spec);

                // Accumulate soft point lights (warm lantern pools, forge glow, radio beacon).
                let xf = x as f32;
                for light in lights {
                    let dx = xf - light.x;
                    let dy = yf - light.y;
                    let r2 = light.radius * light.radius;
                    let d2 = dx * dx + dy * dy;
                    if d2 >= r2 {
                        continue;
                    }
                    let dist = d2.sqrt();
                    let u = 1.0 - dist / light.radius;
                    // Smooth cubic falloff avoids harsh circular bands on plaster walls.
                    let atten = u * u * (3.0 - 2.0 * u) * light.intensity;
                    let facing = if dist > 1.0 {
                        let dir_dot = ((-dx / dist) * nx + (-dy / dist) * ny).clamp(-0.3, 1.0);
                        0.68 + 0.32 * dir_dot.max(0.0)
                    } else {
                        1.0
                    };
                    let gain = atten * facing;
                    lr += light.color[0] * gain;
                    lg += light.color[1] * gain;
                    lb += light.color[2] * gain;
                }

                // Combine albedo * light + self-emissive radiance.
                let mut r = (albedo[0] * lr).min(mood.lit_clamp) + albedo[0] * emis * 1.95;
                let mut g = (albedo[1] * lg).min(mood.lit_clamp) + albedo[1] * emis * 1.95;
                let mut b = (albedo[2] * lb).min(mood.lit_clamp) + albedo[2] * emis * 1.95;

                // Subtle rim light on silhouettes for crisp collectible island readability.
                if x > 0 && y > 0 {
                    let top_z = gbuf.depth[(y - 1) * w + x];
                    if top_z > 0.78 && z < 0.70 {
                        r += mood.sun_color[0] * 0.08 * mood.sun_intensity;
                        g += mood.sun_color[1] * 0.08 * mood.sun_intensity;
                        b += mood.sun_color[2] * 0.08 * mood.sun_intensity;
                    }
                }

                self.hdr[idx] = [r, g, b];
            }
        }

        // Pass 2: Half-res separable emissive bloom (warm lantern glow landing on nearby surfaces).
        self.bloom_a.fill([0.0; 3]);
        for by in 0..BLOOM_H {
            let y0 = by * 2;
            for bx in 0..BLOOM_W {
                let x0 = bx * 2;
                let mut acc = [0.0f32; 3];
                for dy in 0..2 {
                    let row = (y0 + dy) * w;
                    for dx in 0..2 {
                        let idx = row + x0 + dx;
                        let e = gbuf.emis[idx] as f32 / 255.0;
                        let c = self.hdr[idx];
                        let luma = c[0] * 0.2126 + c[1] * 0.7152 + c[2] * 0.0722;
                        if e > 0.15 || luma > 0.88 {
                            let weight = (e * 1.35 + (luma - 0.88).max(0.0)).min(2.0);
                            acc[0] += c[0] * weight;
                            acc[1] += c[1] * weight;
                            acc[2] += c[2] * weight;
                        }
                    }
                }
                self.bloom_a[by * BLOOM_W + bx] = [acc[0] * 0.25, acc[1] * 0.25, acc[2] * 0.25];
            }
        }

        // Horizontal + vertical 7-tap separable gaussian blur (2 passes for creamy warm glow).
        const KERNEL: [f32; 4] = [0.26, 0.21, 0.11, 0.05];
        for _ in 0..2 {
            for by in 0..BLOOM_H {
                let row = by * BLOOM_W;
                for bx in 0..BLOOM_W {
                    let mut sum = [
                        self.bloom_a[row + bx][0] * KERNEL[0],
                        self.bloom_a[row + bx][1] * KERNEL[0],
                        self.bloom_a[row + bx][2] * KERNEL[0],
                    ];
                    for (k, &wk) in KERNEL.iter().enumerate().skip(1) {
                        let xl = bx.saturating_sub(k);
                        let xr = (bx + k).min(BLOOM_W - 1);
                        let cl = self.bloom_a[row + xl];
                        let cr = self.bloom_a[row + xr];
                        sum[0] += (cl[0] + cr[0]) * wk;
                        sum[1] += (cl[1] + cr[1]) * wk;
                        sum[2] += (cl[2] + cr[2]) * wk;
                    }
                    self.bloom_b[row + bx] = sum;
                }
            }
            for by in 0..BLOOM_H {
                let row = by * BLOOM_W;
                for bx in 0..BLOOM_W {
                    let mut sum = [
                        self.bloom_b[row + bx][0] * KERNEL[0],
                        self.bloom_b[row + bx][1] * KERNEL[0],
                        self.bloom_b[row + bx][2] * KERNEL[0],
                    ];
                    for (k, &wk) in KERNEL.iter().enumerate().skip(1) {
                        let yt = by.saturating_sub(k) * BLOOM_W;
                        let yb = (by + k).min(BLOOM_H - 1) * BLOOM_W;
                        let ct = self.bloom_b[yt + bx];
                        let cb = self.bloom_b[yb + bx];
                        sum[0] += (ct[0] + cb[0]) * wk;
                        sum[1] += (ct[1] + cb[1]) * wk;
                        sum[2] += (ct[2] + cb[2]) * wk;
                    }
                    self.bloom_a[row + bx] = sum;
                }
            }
        }

        // Pass 3: Composite bloom + filmic shoulder + contrast/saturation grade + Oklab Bayer-4×4 palette snap!
        let bloom_gain = mood.bloom_intensity * 0.42;
        for y in 0..h {
            let row = y * w;
            let brow = (y >> 1) * BLOOM_W;
            for x in 0..w {
                let idx = row + x;
                let base = self.hdr[idx];
                let bl = self.bloom_a[brow + (x >> 1)];
                if gbuf.mat[idx] == MaterialKind::Unlit {
                    // Preserve curated sky/cloud/badge palette tones cleanly without exposure drift or checkerboard dither.
                    let halo = bloom_gain * 0.18;
                    let sr = linear_to_srgb_byte((base[0] + bl[0] * halo).clamp(0.0, 1.0));
                    let sg = linear_to_srgb_byte((base[1] + bl[1] * halo).clamp(0.0, 1.0));
                    let sb = linear_to_srgb_byte((base[2] + bl[2] * halo).clamp(0.0, 1.0));
                    let out_i = idx * 3;
                    out_art_rgb[out_i] = sr;
                    out_art_rgb[out_i + 1] = sg;
                    out_art_rgb[out_i + 2] = sb;
                    continue;
                }
                let mut r = (base[0] + bl[0] * bloom_gain * 0.85) * mood.exposure;
                let mut g = (base[1] + bl[1] * bloom_gain * 0.85) * mood.exposure;
                let mut b = (base[2] + bl[2] * bloom_gain * 0.85) * mood.exposure;

                // Soft filmic shoulder compression above 0.72 so sunlit highlights stay creamy, never clipped.
                r = soft_shoulder(r);
                g = soft_shoulder(g);
                b = soft_shoulder(b);

                // Mild saturation & contrast lift.
                let luma = r * 0.2126 + g * 0.7152 + b * 0.0722;
                let sat = 1.06;
                r = (luma + (r - luma) * sat).clamp(0.0, 1.0);
                g = (luma + (g - luma) * sat).clamp(0.0, 1.0);
                b = (luma + (b - luma) * sat).clamp(0.0, 1.0);

                let sr = linear_to_srgb_byte(r);
                let sg = linear_to_srgb_byte(g);
                let sb = linear_to_srgb_byte(b);
                let snapped = lut.snap(sr, sg, sb, x, y);

                let out_i = idx * 3;
                out_art_rgb[out_i] = snapped[0];
                out_art_rgb[out_i + 1] = snapped[1];
                out_art_rgb[out_i + 2] = snapped[2];
            }
        }
    }
}

#[inline]
fn soft_shoulder(x: f32) -> f32 {
    if x <= 0.72 {
        x.max(0.0)
    } else {
        let excess = x - 0.72;
        0.72 + (excess / (1.0 + excess * 2.4)) * 0.28
    }
}
