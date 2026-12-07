//! Pixelcore 2D G-buffer (`480×270`), deterministic noise/hash primitives, and contact/crevice AO bake.

/// Canonical art-pixel width of the 16:9 isometric pixel courtyard.
pub const ART_W: usize = 480;
/// Canonical art-pixel height of the 16:9 isometric pixel courtyard.
pub const ART_H: usize = 270;
/// Total art pixels per frame (`480 * 270 = 129,600`).
pub const ART_LEN: usize = ART_W * ART_H;

/// Occlusion flag indicating this surface casts directional shadows.
pub const OCC_CAST: u8 = 1;

/// Material response class evaluated by the deferred 2D lighting pass.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
#[repr(u8)]
pub enum MaterialKind {
    #[default]
    Matte = 0,
    Roof = 1,
    Foliage = 2,
    Water = 3,
    Unlit = 4,
}

/// Current painting state applied to each pixel written into [`GBuffer`].
#[derive(Debug, Clone, Copy)]
pub struct Brush {
    pub z: f32,
    pub nx: f32,
    pub ny: f32,
    pub occ: u8,
    pub emis: u8,
    pub mat: MaterialKind,
    pub ztest: bool,
}

impl Default for Brush {
    fn default() -> Self {
        Self {
            z: 0.5,
            nx: 0.0,
            ny: -0.84,
            occ: 0,
            emis: 0,
            mat: MaterialKind::Matte,
            ztest: true,
        }
    }
}

/// Structure-of-arrays deferred 2D G-buffer at `480×270`.
#[derive(Clone)]
pub struct GBuffer {
    pub w: usize,
    pub h: usize,
    /// Unlit sRGB albedo (`0xRRGGBB` packed into `u32`).
    pub albedo: Vec<u32>,
    /// Per-pixel isometric depth (`0.0` nearest .. `1.0` sky).
    pub depth: Vec<f32>,
    /// Encoded 2D surface normal X in `[-1.0, 1.0]`.
    pub nx: Vec<f32>,
    /// Encoded 2D surface normal Y in `[-1.0, 1.0]`.
    pub ny: Vec<f32>,
    /// Shadow-caster mask (`0` = none, `OCC_CAST` = casts directional shadow).
    pub occ: Vec<u8>,
    /// Emissive intensity (`0..=255`).
    pub emis: Vec<u8>,
    /// Material light-response class.
    pub mat: Vec<MaterialKind>,
    /// Baked ambient occlusion factor (`0..=255`, where `255` = unoccluded).
    pub ao: Vec<u8>,
    pub brush: Brush,
}

impl GBuffer {
    pub fn new(w: usize, h: usize) -> Self {
        let len = w * h;
        Self {
            w,
            h,
            albedo: vec![0; len],
            depth: vec![1.0; len],
            nx: vec![0.0; len],
            ny: vec![0.0; len],
            occ: vec![0; len],
            emis: vec![0; len],
            mat: vec![MaterialKind::Unlit; len],
            ao: vec![255; len],
            brush: Brush::default(),
        }
    }

    pub fn clear(&mut self) {
        self.albedo.fill(0);
        self.depth.fill(1.0);
        self.nx.fill(0.0);
        self.ny.fill(0.0);
        self.occ.fill(0);
        self.emis.fill(0);
        self.mat.fill(MaterialKind::Unlit);
        self.ao.fill(255);
        self.brush = Brush::default();
    }

    pub fn copy_from(&mut self, src: &Self) {
        self.albedo.copy_from_slice(&src.albedo);
        self.depth.copy_from_slice(&src.depth);
        self.nx.copy_from_slice(&src.nx);
        self.ny.copy_from_slice(&src.ny);
        self.occ.copy_from_slice(&src.occ);
        self.emis.copy_from_slice(&src.emis);
        self.mat.copy_from_slice(&src.mat);
        self.ao.copy_from_slice(&src.ao);
        self.brush = src.brush;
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
        if self.brush.ztest && self.brush.z > self.depth[idx] {
            return;
        }
        self.albedo[idx] = color & 0x00ff_ffff;
        self.depth[idx] = self.brush.z;
        self.nx[idx] = self.brush.nx;
        self.ny[idx] = self.brush.ny;
        self.occ[idx] = self.brush.occ;
        self.emis[idx] = self.brush.emis;
        self.mat[idx] = self.brush.mat;
    }

    #[inline]
    pub fn rect(&mut self, x: i32, y: i32, w: i32, h: i32, color: u32) {
        for dy in 0..h {
            for dx in 0..w {
                self.put(x + dx, y + dy, color);
            }
        }
    }
}

/// Deterministic 2D integer hash returning `[0.0, 1.0)`.
#[inline]
pub fn hash2(x: i32, y: i32, seed: u32) -> f32 {
    let mut h = (x as u32).wrapping_mul(374_761_393) ^ (y as u32).wrapping_mul(668_265_263) ^ seed.wrapping_mul(1_442_695_041);
    h = (h ^ (h >> 13)).wrapping_mul(1_274_126_177);
    h ^= h >> 16;
    (h & 0x00ff_ffff) as f32 / 16_777_216.0
}

/// Smooth 2D value noise returning `[0.0, 1.0]`.
#[inline]
pub fn value_noise(x: f32, y: f32, seed: u32) -> f32 {
    let xi = x.floor() as i32;
    let yi = y.floor() as i32;
    let fx = x - xi as f32;
    let fy = y - yi as f32;
    let u = fx * fx * (3.0 - 2.0 * fx);
    let v = fy * fy * (3.0 - 2.0 * fy);
    let a = hash2(xi, yi, seed);
    let b = hash2(xi + 1, yi, seed);
    let c = hash2(xi, yi + 1, seed);
    let d = hash2(xi + 1, yi + 1, seed);
    let top = a + (b - a) * u;
    let bot = c + (d - c) * u;
    top + (bot - top) * v
}

/// Bakes contact and crevice ambient occlusion into `gbuf.ao` from depth steps and normal breaks.
pub fn bake_occlusion(gbuf: &mut GBuffer, reach: i32, contact: f32, crevice: f32) {
    let w = gbuf.w as i32;
    let h = gbuf.h as i32;
    let mut out = vec![255u8; gbuf.w * gbuf.h];
    for y in 0..h {
        let row = (y as usize) * gbuf.w;
        for x in 0..w {
            let idx = row + (x as usize);
            let z = gbuf.depth[idx];
            if z >= 0.80 || gbuf.mat[idx] == MaterialKind::Unlit {
                continue;
            }
            let nx0 = gbuf.nx[idx];
            let ny0 = gbuf.ny[idx];
            let mut occ_sum = 0.0f32;
            let mut samples = 0.0f32;
            for &(dx, dy) in &[(-1, 0), (1, 0), (0, -1), (0, 1), (-1, -1), (1, -1), (-2, -1), (2, -1)] {
                let sx = x + dx * (reach.max(1) / 2).max(1);
                let sy = y + dy * (reach.max(1) / 2).max(1);
                if sx < 0 || sy < 0 || sx >= w || sy >= h {
                    continue;
                }
                let nidx = (sy as usize) * gbuf.w + (sx as usize);
                let nz = gbuf.depth[nidx];
                samples += 1.0;
                let dz = z - nz;
                if dz > 0.002 && dz < 0.06 {
                    occ_sum += (dz * 36.0).min(1.0) * contact;
                } else if dz.abs() < 0.004 {
                    let dot = nx0 * gbuf.nx[nidx] + ny0 * gbuf.ny[nidx];
                    if dot < 0.45 {
                        occ_sum += (0.45 - dot) * crevice;
                    }
                }
            }
            let factor = if samples > 0.0 {
                (1.0 - (occ_sum / samples).clamp(0.0, 0.55)).clamp(0.45, 1.0)
            } else {
                1.0
            };
            out[idx] = (factor * 255.0).round() as u8;
        }
    }
    gbuf.ao = out;
}
