//! Curated 16-bit Jiangnan material ramps, Oklab color space math, and 32³ Bayer-4×4 palette-snap LUT.

/// Curated 5-step Jiangnan pixel-art material ramps (unlit mid-tone, dark -> light).
pub const MEADOW: [u32; 5] = [0x21442c, 0x356b3a, 0x529047, 0x7cb458, 0xaed474];
pub const LEAF: [u32; 5] = [0x163226, 0x26543b, 0x3d7d4e, 0x62a861, 0x94cf7a];
pub const BAMBOO: [u32; 5] = [0x173a2b, 0x2a6642, 0x459254, 0x72bc68, 0xa8de84];
pub const BLOSSOM: [u32; 5] = [0x5e293d, 0x9e4c64, 0xd47d92, 0xf2b0be, 0xffdce4];
pub const STONE: [u32; 5] = [0x313640, 0x555d6a, 0x7f8894, 0xaab1ba, 0xd4d8dc];
pub const CLIFF: [u32; 5] = [0x1d1c22, 0x36343c, 0x545058, 0x787175, 0x9d9490];
pub const PATH: [u32; 5] = [0x4d3f30, 0x7b654b, 0xa88d6b, 0xcfb48e, 0xead6b6];
pub const SOIL: [u32; 5] = [0x26170e, 0x42291a, 0x613d26, 0x825537, 0xa4714d];
pub const SOIL_DR: [u32; 5] = [0x44311e, 0x705334, 0x9c774d, 0xc49d6b, 0xe4c493];
pub const PLASTER: [u32; 5] = [0x5a554e, 0x8f887d, 0xc2bab0, 0xe2dcd0, 0xf6f2e8];
pub const SLATE: [u32; 5] = [0x181e2c, 0x2c374e, 0x475774, 0x6c809e, 0x98acc6];
pub const TIMBER: [u32; 5] = [0x2c1a10, 0x54331e, 0x7f4f2f, 0xab7147, 0xd49a6b];
pub const WATER: [u32; 5] = [0x113242, 0x1e566b, 0x328094, 0x56adb8, 0x92dad8];
pub const CROP_G: [u32; 5] = [0x1e4422, 0x387832, 0x5ea641, 0x8ecf54, 0xc4ea78];
pub const CROP_AU: [u32; 5] = [0x543510, 0x8e611c, 0xc6902c, 0xecba44, 0xffe284];
pub const CRIMSON: [u32; 4] = [0x581820, 0x982d35, 0xd24c4a, 0xf28474];
pub const IRON: [u32; 4] = [0x1c212a, 0x374050, 0x5d6a80, 0x8b99b0];
pub const WARM: [u32; 5] = [0x883f14, 0xd47626, 0xf8b448, 0xffe696, 0xfff9db];
pub const MIST_MT: [u32; 5] = [0x2a394e, 0x435b73, 0x668398, 0x92aebc, 0xc4d8de];

/// Chibi teammate accent colors included in every mood palette.
pub const CHIBI_ACCENTS: &[u32] = &[
    0x2c4278, 0x4868ad, 0xb25138, 0xd97a5a, 0x25686d, 0x44969a, 0xc29332, 0xe6be5c, 0xeeb996, 0xfad8bc, 0x18151d, 0x6fd38a, 0xf28749, 0xffe68a, 0xff5a48,
];

#[inline]
pub fn srgb_byte_to_linear(c: u8) -> f32 {
    let v = c as f32 / 255.0;
    if v <= 0.04045 { v / 12.92 } else { ((v + 0.055) / 1.055).powf(2.4) }
}

#[inline]
pub fn linear_to_srgb_byte(v: f32) -> u8 {
    let v = v.clamp(0.0, 1.0);
    let s = if v <= 0.0031308 { v * 12.92 } else { 1.055 * v.powf(1.0 / 2.4) - 0.055 };
    (s * 255.0 + 0.5).clamp(0.0, 255.0) as u8
}

#[inline]
pub fn hex_to_linear(hex: u32) -> [f32; 3] {
    [
        srgb_byte_to_linear(((hex >> 16) & 255) as u8),
        srgb_byte_to_linear(((hex >> 8) & 255) as u8),
        srgb_byte_to_linear((hex & 255) as u8),
    ]
}

#[inline]
pub fn linear_to_hex(rgb: [f32; 3]) -> u32 {
    let r = linear_to_srgb_byte(rgb[0]) as u32;
    let g = linear_to_srgb_byte(rgb[1]) as u32;
    let b = linear_to_srgb_byte(rgb[2]) as u32;
    (r << 16) | (g << 8) | b
}

#[inline]
pub fn hex_to_srgb_bytes(hex: u32) -> [u8; 3] {
    [((hex >> 16) & 255) as u8, ((hex >> 8) & 255) as u8, (hex & 255) as u8]
}

/// Björn Ottosson's Oklab transform from linear RGB.
#[inline]
pub fn linear_to_oklab(rgb: [f32; 3]) -> [f32; 3] {
    let l = (0.412_221_46 * rgb[0] + 0.536_332_55 * rgb[1] + 0.051_445_995 * rgb[2]).max(0.0).cbrt();
    let m = (0.211_903_5 * rgb[0] + 0.680_699_5 * rgb[1] + 0.107_396_96 * rgb[2]).max(0.0).cbrt();
    let s = (0.088_302_46 * rgb[0] + 0.281_718_85 * rgb[1] + 0.629_978_7 * rgb[2]).max(0.0).cbrt();
    [
        0.210_454_26 * l + 0.793_617_8 * m - 0.004_072_047 * s,
        1.977_998_5 * l - 2.428_592_2 * m + 0.450_593_7 * s,
        0.025_904_037 * l + 0.782_771_77 * m - 0.808_675_77 * s,
    ]
}

/// 4×4 Bayer ordered dithering thresholds normalized to `[0.0, 1.0)`.
pub const BAYER_4X4: [f32; 16] = [
    0.0 / 16.0,
    8.0 / 16.0,
    2.0 / 16.0,
    10.0 / 16.0,
    12.0 / 16.0,
    4.0 / 16.0,
    14.0 / 16.0,
    6.0 / 16.0,
    3.0 / 16.0,
    11.0 / 16.0,
    1.0 / 16.0,
    9.0 / 16.0,
    15.0 / 16.0,
    7.0 / 16.0,
    13.0 / 16.0,
    5.0 / 16.0,
];

/// Precomputed 32³ Oklab palette-snap LUT with ordered dither partner.
/// Each cell stores `(nearest_idx, partner_idx, blend_u8)` where `blend_u8 = (t * 510).clamp(0, 255)`.
const LUT_N: usize = 32;
const MAX_DITHER_DIST_SQ: f32 = 0.24 * 0.24;
const CHROMA_W: f32 = 3.2;

#[derive(Clone)]
pub struct PaletteLut {
    palette: Vec<[u8; 3]>,
    cells: Vec<[u8; 3]>,
}

impl PaletteLut {
    pub fn build(raw_colors: &[u32]) -> Self {
        let mut unique: Vec<u32> = Vec::with_capacity(256);
        for &c in raw_colors {
            let c = c & 0x00ff_ffff;
            if !unique.contains(&c) && unique.len() < 256 {
                unique.push(c);
            }
        }
        if unique.is_empty() {
            unique.push(0x000000);
        }
        let palette: Vec<[u8; 3]> = unique.iter().map(|&c| hex_to_srgb_bytes(c)).collect();
        let pal_lab: Vec<[f32; 3]> = unique.iter().map(|&c| linear_to_oklab(hex_to_linear(c))).collect();
        let p_len = palette.len();

        // Precompute each palette entry's nearby dither partners (within MAX_DITHER_DIST_SQ).
        let mut partners: Vec<Vec<(u8, [f32; 3], f32)>> = vec![Vec::new(); p_len];
        for (i, &a) in pal_lab.iter().enumerate() {
            for (j, &b) in pal_lab.iter().enumerate() {
                if i == j {
                    continue;
                }
                let dl = b[0] - a[0];
                let da = b[1] - a[1];
                let db = b[2] - a[2];
                let weighted_sq = dl * dl + (da * da + db * db) * (CHROMA_W * CHROMA_W);
                if weighted_sq <= MAX_DITHER_DIST_SQ {
                    let e = [dl, da, db];
                    let e_len_sq = dl * dl + da * da + db * db;
                    if e_len_sq > 1e-6 {
                        partners[i].push((j as u8, e, e_len_sq));
                    }
                }
            }
        }

        let mut cells = vec![[0u8; 3]; LUT_N * LUT_N * LUT_N];
        let step_scale = 255.0 / (LUT_N - 1) as f32;
        for bi in 0..LUT_N {
            let b_lin = srgb_byte_to_linear((bi as f32 * step_scale).round() as u8);
            for gi in 0..LUT_N {
                let g_lin = srgb_byte_to_linear((gi as f32 * step_scale).round() as u8);
                for ri in 0..LUT_N {
                    let r_lin = srgb_byte_to_linear((ri as f32 * step_scale).round() as u8);
                    let target = linear_to_oklab([r_lin, g_lin, b_lin]);

                    let mut best_idx = 0usize;
                    let mut best_d2 = f32::MAX;
                    for (i, &pl) in pal_lab.iter().enumerate() {
                        let dl = target[0] - pl[0];
                        let da = target[1] - pl[1];
                        let db = target[2] - pl[2];
                        let d2 = dl * dl + (da * da + db * db) * 2.2;
                        if d2 < best_d2 {
                            best_d2 = d2;
                            best_idx = i;
                        }
                    }

                    let a = pal_lab[best_idx];
                    let diff = [target[0] - a[0], target[1] - a[1], target[2] - a[2]];
                    let mut partner_idx = best_idx as u8;
                    let mut best_t = 0.0f32;
                    let mut best_proj_d2 = best_d2;
                    for &(pj, e, e_len_sq) in &partners[best_idx] {
                        let t = ((diff[0] * e[0] + diff[1] * e[1] + diff[2] * e[2]) / e_len_sq).clamp(0.0, 0.5);
                        if t < 0.06 {
                            continue;
                        }
                        let rx = diff[0] - e[0] * t;
                        let ry = diff[1] - e[1] * t;
                        let rz = diff[2] - e[2] * t;
                        let pd2 = rx * rx + (ry * ry + rz * rz) * 2.2;
                        if pd2 < best_proj_d2 {
                            best_proj_d2 = pd2;
                            partner_idx = pj;
                            best_t = t;
                        }
                    }

                    let blend = ((best_t * 510.0).round()).clamp(0.0, 255.0) as u8;
                    let cell_idx = (bi * LUT_N + gi) * LUT_N + ri;
                    cells[cell_idx] = [best_idx as u8, partner_idx, blend];
                }
            }
        }

        Self { palette, cells }
    }

    /// Snaps an sRGB triple to the palette using world-anchored 4×4 Bayer dithering.
    #[inline]
    pub fn snap(&self, r: u8, g: u8, b: u8, x: usize, y: usize) -> [u8; 3] {
        let ri = ((r as usize) * (LUT_N - 1) + 127) / 255;
        let gi = ((g as usize) * (LUT_N - 1) + 127) / 255;
        let bi = ((b as usize) * (LUT_N - 1) + 127) / 255;
        let cell = self.cells[(bi * LUT_N + gi) * LUT_N + ri];
        let blend = cell[2];
        let idx = if blend > 18 {
            let threshold = BAYER_4X4[((y & 3) << 2) | (x & 3)];
            if (blend as f32 / 255.0) * 0.5 > threshold {
                cell[1] as usize
            } else {
                cell[0] as usize
            }
        } else {
            cell[0] as usize
        };
        self.palette[idx]
    }
}

/// Mixes base colors against directional key and warm lamp colors to build palette-safe lit tones.
pub fn build_mood_palette_colors(mood: &super::mood::MoodConfig, sun_color: u32) -> Vec<u32> {
    let sky = &mood.sky;
    let cloud_tones = &mood.cloud_tones;
    let sea_tones = &mood.sea_tones;
    let sun_intensity = mood.sun_intensity;
    let ambient_near = mood.ambient_near;
    let lamps_on = mood.lamps_on;
    let lit_clamp = mood.lit_clamp;
    let mut colors = Vec::with_capacity(256);
    for slice in [
        sky,
        &cloud_tones[..],
        &sea_tones[..],
        &MIST_MT[..],
        &MEADOW[..],
        &LEAF[..],
        &BAMBOO[..],
        &BLOSSOM[..],
        &STONE[..],
        &CLIFF[..],
        &PATH[..],
        &SOIL[..],
        &SOIL_DR[..],
        &PLASTER[..],
        &SLATE[..],
        &TIMBER[..],
        &WATER[..],
        &CROP_G[..],
        &CROP_AU[..],
        &CRIMSON[..],
        &IRON[..],
        &WARM[..],
        CHIBI_ACCENTS,
    ] {
        colors.extend_from_slice(slice);
    }

    let sun_lin = hex_to_linear(sun_color);
    let lamp_lin = hex_to_linear(0xffbc68);
    let lamp_mul = if lamps_on { 1.55 } else { 0.45 };
    let lit_bases: [&[u32]; 7] = [
        &PLASTER[1..4],
        &SLATE[1..4],
        &TIMBER[1..4],
        &STONE[1..4],
        &MEADOW[1..4],
        &PATH[1..4],
        &SOIL[1..4],
    ];

    for base_slice in lit_bases {
        for &hex in base_slice {
            let b = hex_to_linear(hex);
            for step in 0..3 {
                let f = (step as f32 + 1.0) / 3.0;
                let sun_lit = [
                    (b[0] * (ambient_near[0] + sun_lin[0] * sun_intensity * 1.15 * f)).min(lit_clamp),
                    (b[1] * (ambient_near[1] + sun_lin[1] * sun_intensity * 1.15 * f)).min(lit_clamp),
                    (b[2] * (ambient_near[2] + sun_lin[2] * sun_intensity * 1.15 * f)).min(lit_clamp),
                ];
                colors.push(linear_to_hex(sun_lit));
                if lamps_on && step < 2 {
                    let lf = (step as f32 + 1.0) / 2.0;
                    let lamp_lit = [
                        (b[0] * (ambient_near[0] + lamp_lin[0] * lamp_mul * lf)).min(lit_clamp),
                        (b[1] * (ambient_near[1] + lamp_lin[1] * lamp_mul * lf)).min(lit_clamp),
                        (b[2] * (ambient_near[2] + lamp_lin[2] * lamp_mul * lf)).min(lit_clamp),
                    ];
                    colors.push(linear_to_hex(lamp_lit));
                }
            }
        }
    }
    colors
}
