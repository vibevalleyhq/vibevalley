//! Line batch capsule preparation and linear-to-sRGB conversion, matching `Lines.swift`.

use crate::raster::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE};

/// Maximum `f64` slots written by `capsule` (round capsule = 3 + 3 + 14 + 3 + 14 + 1 = 38).
pub const MAX_CAPSULE_DOUBLES: usize = 38;

/// Computes device-pixel scale from a 2x2 affine prefix `[a, b, c, d]`, clamped to `>= 1e-9`.
#[inline(always)]
pub fn transform_scale(a: f64, b: f64, c: f64, d: f64) -> f64 {
    (a * d - b * c).abs().sqrt().max(1e-9)
}

/// Linear light to sRGB in `0...1`.
#[inline(always)]
pub fn srgb(v: f64) -> f64 {
    let x = v.max(0.0).min(1.0);
    if x <= 0.0031308 { 12.92 * x } else { 1.055 * x.powf(1.0 / 2.4) - 0.055 }
}

/// Encodes one segment as a closed capsule path of half-width `h`; returns how many `f64` values were written.
pub fn capsule(x0: f64, y0: f64, x1: f64, y1: f64, h: f64, round: bool, out: &mut [f64]) -> usize {
    let len = ((x1 - x0) * (x1 - x0) + (y1 - y0) * (y1 - y0)).sqrt();
    let (ux, uy) = if len > 1e-9 { ((x1 - x0) / len, (y1 - y0) / len) } else { (1.0, 0.0) };
    let (nx, ny) = (-uy * h, ux * h);
    let (ex, ey) = (ux * h, uy * h);
    let mut n = 0usize;

    if !round {
        out[n..n + 13].copy_from_slice(&[
            PATH_VERB_MOVE,
            x0 - ex + nx,
            y0 - ey + ny,
            PATH_VERB_LINE,
            x1 + ex + nx,
            y1 + ey + ny,
            PATH_VERB_LINE,
            x1 + ex - nx,
            y1 + ey - ny,
            PATH_VERB_LINE,
            x0 - ex - nx,
            y0 - ey - ny,
            PATH_VERB_CLOSE,
        ]);
        return 13;
    }

    #[inline(always)]
    fn put_half(out: &mut [f64], n: &mut usize, cx: f64, cy: f64, sx: f64, sy: f64, dx: f64, dy: f64) {
        const K: f64 = 0.5522847498;
        let idx = *n;
        out[idx..idx + 14].copy_from_slice(&[
            PATH_VERB_CUBIC,
            cx + sx + dx * K,
            cy + sy + dy * K,
            cx + dx + sx * K,
            cy + dy + sy * K,
            cx + dx,
            cy + dy,
            PATH_VERB_CUBIC,
            cx + dx - sx * K,
            cy + dy - sy * K,
            cx - sx + dx * K,
            cy - sy + dy * K,
            cx - sx,
            cy - sy,
        ]);
        *n = idx + 14;
    }

    out[n..n + 6].copy_from_slice(&[PATH_VERB_MOVE, x0 + nx, y0 + ny, PATH_VERB_LINE, x1 + nx, y1 + ny]);
    n += 6;
    put_half(out, &mut n, x1, y1, nx, ny, ex, ey);
    out[n..n + 3].copy_from_slice(&[PATH_VERB_LINE, x0 - nx, y0 - ny]);
    n += 3;
    put_half(out, &mut n, x0, y0, -nx, -ny, -ex, -ey);
    out[n] = PATH_VERB_CLOSE;
    n += 1;
    n
}

/// Prepared fill parameters for one `LineBatch` segment.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct PreparedLine {
    pub alpha: f64,
    pub rgb: [f64; 3],
    pub path_len: usize,
}

/// Applies hairline clamping, HDR alpha overflow, sRGB conversion, and capsule path generation for one 9-float segment.
pub fn prepare_line_capsule(seg: &[f32; 9], alpha: f64, scale: f64, out_path: &mut [f64]) -> Option<PreparedLine> {
    if out_path.len() < MAX_CAPSULE_DOUBLES {
        return None;
    }
    let x0 = seg[0] as f64;
    let y0 = seg[1] as f64;
    let x1 = seg[2] as f64;
    let y1 = seg[3] as f64;
    let mut w = seg[4] as f64;
    let mut r = seg[5] as f64;
    let mut g = seg[6] as f64;
    let mut bl = seg[7] as f64;
    let mut a = (seg[8] as f64) * alpha;
    if !(w > 0.0 && a > 0.0 && x0.is_finite() && y0.is_finite() && x1.is_finite() && y1.is_finite()) {
        return None;
    }
    let px = w * scale;
    if px < 0.7 {
        a *= px / 0.7;
        w = 0.7 / scale;
    }
    let m = if r.is_nan() || g.is_nan() || bl.is_nan() {
        f64::NAN
    } else {
        r.max(g).max(bl)
    };
    if m > 1.0 {
        r /= m;
        g /= m;
        bl /= m;
        a *= m;
    }
    a = a.min(1.0);
    if !(a >= 1.0 / 512.0) {
        return None;
    }
    let rgb = [srgb(r), srgb(g), srgb(bl)];
    let path_len = capsule(x0, y0, x1, y1, w / 2.0, w * scale >= 3.0, out_path);
    Some(PreparedLine { alpha: a, rgb, path_len })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn scale_and_srgb_values() {
        assert_eq!(transform_scale(0.0, 0.0, 0.0, 0.0), 1e-9);
        assert!((transform_scale(2.0, 0.0, 0.0, 2.0) - 2.0).abs() < 1e-12);
        assert_eq!(srgb(-0.5), 0.0);
        assert_eq!(srgb(2.0), 1.055 - 0.055);
        assert!((srgb(2.0) - 1.0).abs() < 1e-15);
        assert!((srgb(0.001) - 0.01292).abs() < 1e-12);
        assert!((srgb(0.5) - (1.055 * 0.5_f64.powf(1.0 / 2.4) - 0.055)).abs() < 1e-12);
    }

    #[test]
    fn line_capsule_thin_round_hdr_and_hairline() {
        let mut path = [0.0; MAX_CAPSULE_DOUBLES];

        // Thick line (w*scale >= 3) uses round capsule (38 doubles)
        let thick = [0.0_f32, 32.0, 64.0, 32.0, 8.0, 1.0, 1.0, 1.0, 1.0];
        let res = prepare_line_capsule(&thick, 1.0, 1.0, &mut path).unwrap();
        assert_eq!(res.path_len, 38);
        assert_eq!(res.alpha, 1.0);
        assert_eq!(res.rgb, [1.055 - 0.055; 3]);

        // Thin line (w*scale < 3) uses rectangular capsule (13 doubles) and hairline dims alpha
        let hairline = [0.0_f32, 0.0, 10.0, 0.0, 0.35, 1.0, 0.0, 0.0, 1.0];
        let res = prepare_line_capsule(&hairline, 1.0, 1.0, &mut path).unwrap();
        assert_eq!(res.path_len, 13);
        assert!((res.alpha - 0.5).abs() < 1e-6);

        // HDR color (> 1) scales rgb down and boosts alpha (clamped at 1.0)
        let hdr = [0.0_f32, 0.0, 10.0, 0.0, 2.0, 4.0, 2.0, 0.0, 0.2];
        let res = prepare_line_capsule(&hdr, 1.0, 1.0, &mut path).unwrap();
        assert!((res.alpha - 0.8).abs() < 1e-6);
        assert_eq!(res.rgb[0], 1.055 - 0.055);
        assert!(res.rgb[1] > 0.7 && res.rgb[1] < 0.75);
    }

    #[test]
    fn line_capsule_rejects_degenerate_and_non_finite() {
        let mut path = [0.0; MAX_CAPSULE_DOUBLES];
        let cases: &[[f32; 9]] = &[
            [f32::NAN, 0.0, 10.0, 0.0, 2.0, 1.0, 1.0, 1.0, 1.0],
            [0.0, 0.0, 10.0, f32::INFINITY, 2.0, 1.0, 1.0, 1.0, 1.0],
            [0.0, 0.0, 10.0, 0.0, 0.0, 1.0, 1.0, 1.0, 1.0],
            [0.0, 0.0, 10.0, 0.0, 2.0, 1.0, 1.0, 1.0, 0.0],
            [0.0, 0.0, 10.0, 0.0, 2.0, 1.0, 1.0, 1.0, 1e-4],
        ];
        for seg in cases {
            assert!(prepare_line_capsule(seg, 1.0, 1.0, &mut path).is_none());
        }

        // Zero-length finite segment with valid width/alpha falls back to unit direction (1, 0)
        let dot = [5.0_f32, 5.0, 5.0, 5.0, 4.0, 1.0, 1.0, 1.0, 1.0];
        let res = prepare_line_capsule(&dot, 1.0, 1.0, &mut path).unwrap();
        assert_eq!(res.path_len, 38);
    }
}
