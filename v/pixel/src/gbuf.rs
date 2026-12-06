//! Pure-Rust multi-channel deferred 2D pixel-art G-buffer (`PixelBuf`),
//! deterministic 2D noise, face-normal constants, and contact/crevice AO baking.

pub const N_TOP: [f32; 2] = [0.0, -0.84];
pub const N_LEFT: [f32; 2] = [-0.76, 0.24];
pub const N_RIGHT: [f32; 2] = [0.76, 0.24];
pub const N_ROOF_L: [f32; 2] = [-0.54, -0.74];
pub const N_ROOF_R: [f32; 2] = [0.54, -0.74];

pub const MAT_DEFAULT: u8 = 0;
pub const MAT_ROOF: u8 = 1;
pub const MAT_FOLIAGE: u8 = 2;
pub const MAT_WATER: u8 = 3;
pub const MAT_UNLIT: u8 = 4;

/// Deterministic 2D hash in `[0.0, 1.0)`.
#[inline]
pub fn hash2(x: i32, y: i32, seed: u32) -> f32 {
    let mut h = (x.wrapping_mul(374_761_393) as u32)
        .wrapping_add((y.wrapping_mul(668_265_263)) as u32)
        .wrapping_add(seed.wrapping_mul(1_442_695_041));
    h = (h ^ (h >> 13)).wrapping_mul(1_274_126_177);
    h ^= h >> 16;
    (h & 0x00ff_ffff) as f32 / 16_777_216.0
}

/// Smooth 2D value noise in `[0.0, 1.0]`.
pub fn value_noise(x: f32, y: f32, seed: u32) -> f32 {
    let xi = x.floor() as i32;
    let yi = y.floor() as i32;
    let fx = x - xi as f32;
    let fy = y - yi as f32;
    let ux = fx * fx * (3.0 - 2.0 * fx);
    let uy = fy * fy * (3.0 - 2.0 * fy);
    let a = hash2(xi, yi, seed);
    let b = hash2(xi + 1, yi, seed);
    let c = hash2(xi, yi + 1, seed);
    let d = hash2(xi + 1, yi + 1, seed);
    let ab = a + (b - a) * ux;
    let cd = c + (d - c) * ux;
    ab + (cd - ab) * uy
}

/// Brush state for writing pixels into [`PixelBuf`].
#[derive(Clone, Copy, Debug)]
pub struct Brush {
    pub depth: u16,
    pub nx: i8,
    pub ny: i8,
    pub emis: u8,
    pub occ: u8,
    pub mat: u8,
    pub ztest: bool,
}

impl Default for Brush {
    fn default() -> Self {
        Self {
            depth: 32_000,
            nx: 0,
            ny: -106,
            emis: 0,
            occ: 0,
            mat: MAT_DEFAULT,
            ztest: true,
        }
    }
}

/// Multi-channel deferred 2D pixel-art G-buffer (albedo, depth, 2D normal, emissive, occluder, AO, material).
#[derive(Clone)]
pub struct PixelBuf {
    pub w: usize,
    pub h: usize,
    pub albedo: Vec<u32>,
    pub depth: Vec<u16>,
    pub nx: Vec<i8>,
    pub ny: Vec<i8>,
    pub emis: Vec<u8>,
    pub occ: Vec<u8>,
    pub ao: Vec<u8>,
    pub mat: Vec<u8>,
    pub brush: Brush,
}

impl PixelBuf {
    pub fn new(w: usize, h: usize) -> Self {
        let len = w * h;
        Self {
            w,
            h,
            albedo: vec![0; len],
            depth: vec![u16::MAX; len],
            nx: vec![0; len],
            ny: vec![0; len],
            emis: vec![0; len],
            occ: vec![0; len],
            ao: vec![0; len],
            mat: vec![MAT_UNLIT; len],
            brush: Brush::default(),
        }
    }

    pub fn copy_from(&mut self, src: &PixelBuf) {
        self.w = src.w;
        self.h = src.h;
        self.albedo.clear();
        self.albedo.extend_from_slice(&src.albedo);
        self.depth.clear();
        self.depth.extend_from_slice(&src.depth);
        self.nx.clear();
        self.nx.extend_from_slice(&src.nx);
        self.ny.clear();
        self.ny.extend_from_slice(&src.ny);
        self.emis.clear();
        self.emis.extend_from_slice(&src.emis);
        self.occ.clear();
        self.occ.extend_from_slice(&src.occ);
        self.ao.clear();
        self.ao.extend_from_slice(&src.ao);
        self.mat.clear();
        self.mat.extend_from_slice(&src.mat);
        self.brush = src.brush;
    }

    pub fn estimated_bytes(&self) -> usize {
        self.albedo.capacity() * 4
            + self.depth.capacity() * 2
            + (self.nx.capacity() + self.ny.capacity() + self.emis.capacity() + self.occ.capacity() + self.ao.capacity() + self.mat.capacity())
    }

    #[inline]
    pub fn set_normal(&mut self, n: [f32; 2]) {
        self.brush.nx = (n[0].clamp(-1.0, 1.0) * 127.0).round() as i8;
        self.brush.ny = (n[1].clamp(-1.0, 1.0) * 127.0).round() as i8;
    }

    #[inline]
    pub fn put(&mut self, x: i32, y: i32, color: u32) {
        if x < 0 || y < 0 {
            return;
        }
        let ux = x as usize;
        let uy = y as usize;
        if ux >= self.w || uy >= self.h {
            return;
        }
        let idx = uy * self.w + ux;
        if self.brush.ztest && self.brush.depth > self.depth[idx] {
            return;
        }
        self.albedo[idx] = color;
        self.depth[idx] = self.brush.depth;
        self.nx[idx] = self.brush.nx;
        self.ny[idx] = self.brush.ny;
        self.emis[idx] = self.brush.emis;
        self.occ[idx] = self.brush.occ;
        self.mat[idx] = self.brush.mat;
    }

    pub fn fill_rect(&mut self, x: i32, y: i32, w: i32, h: i32, color: u32) {
        for j in 0..h {
            for i in 0..w {
                self.put(x + i, y + j, color);
            }
        }
    }

    /// Fast contact & crevice ambient occlusion baked from depth discontinuities (3-pixel reach).
    pub fn bake_occlusion(&mut self) {
        const DIRS: [(i32, i32); 8] = [(1, 0), (-1, 0), (0, 1), (0, -1), (1, 1), (-1, 1), (1, -1), (-1, -1)];
        let w = self.w as i32;
        let h = self.h as i32;
        for y in 0..h {
            for x in 0..w {
                let idx = (y as usize) * self.w + (x as usize);
                let z = self.depth[idx];
                if z >= 62_500 || self.emis[idx] > 0 || self.mat[idx] == MAT_UNLIT {
                    continue;
                }
                let mut closer_dirs = 0u32;
                let mut min_dist = 5i32;
                for &(dx, dy) in &DIRS {
                    for dist in 1..=3 {
                        let nx = x + dx * dist;
                        let ny = y + dy * dist;
                        if nx < 0 || ny < 0 || nx >= w || ny >= h {
                            break;
                        }
                        let nz = self.depth[(ny as usize) * self.w + (nx as usize)];
                        if nz.saturating_add(650) < z {
                            closer_dirs += 1;
                            if dist < min_dist {
                                min_dist = dist;
                            }
                            break;
                        }
                    }
                }
                if closer_dirs >= 2 {
                    let level = if min_dist == 1 && closer_dirs >= 4 {
                        160
                    } else if min_dist <= 2 {
                        105
                    } else {
                        55
                    };
                    self.ao[idx] = self.ao[idx].max(level);
                }
            }
        }
    }

    /// Screen-space directional cast shadows marched from ground/terrace pixels toward `(sun_dx, sun_dy)`
    /// against tall architectural & foliage occluders (`occ >= 120`), baked into the static AO channel
    /// at zero per-frame runtime cost.
    pub fn bake_cast_shadows(&mut self, sun_dx: f32, sun_dy: f32, max_steps: i32, strength: u8) {
        if strength == 0 || max_steps <= 0 {
            return;
        }
        let len = sun_dx.hypot(sun_dy).max(1e-4);
        let step_x = sun_dx / len;
        let step_y = sun_dy / len;
        let w = self.w as i32;
        let h = self.h as i32;
        for y in 0..h {
            for x in 0..w {
                let idx = (y as usize) * self.w + (x as usize);
                let z = self.depth[idx];
                // Only cast shadows onto mostly-horizontal surfaces (ground/terraces/decks/roofs)
                if z >= 62_500 || self.emis[idx] > 0 || self.mat[idx] == MAT_UNLIT || self.ny[idx] > -48 {
                    continue;
                }
                for step in 2..=max_steps {
                    let sx = (x as f32 + step_x * step as f32).round() as i32;
                    let sy = (y as f32 + step_y * step as f32).round() as i32;
                    if sx < 0 || sy < 0 || sx >= w || sy >= h {
                        break;
                    }
                    let s_idx = (sy as usize) * self.w + (sx as usize);
                    if self.occ[s_idx] >= 120 && self.depth[s_idx].saturating_add(750) < z {
                        let fade = 1.0 - (step as f32 / (max_steps as f32 + 2.0)) * 0.45;
                        let level = (strength as f32 * fade).round() as u8;
                        self.ao[idx] = self.ao[idx].max(level);
                        break;
                    }
                }
            }
        }
    }
}
