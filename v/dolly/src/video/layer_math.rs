//! `VideoLayer` geometry (`VideoFit` cover/contain/fill crop & placement) and YCbCr->RGB 3x4 color-matrix math.
//!
//! Arithmetic avoids `.mul_add()` so FMA contraction never diverges from separate IEEE-754 `f32`/`f64` operations.

/// Matches `Sources/DollyGraphics/Draw/Protocol.generated.swift`'s `VideoFit` raw values.
#[repr(i32)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum VideoFit {
    Cover = 0,
    Contain = 1,
    Fill = 2,
}

impl VideoFit {
    pub fn from_raw(raw: i32) -> Option<Self> {
        match raw {
            0 => Some(Self::Cover),
            1 => Some(Self::Contain),
            2 => Some(Self::Fill),
            _ => None,
        }
    }
}

/// YCbCr matrix standard matching CoreVideo attachments.
#[repr(i32)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum YCbCrMatrixKind {
    Bt709 = 0,
    Bt601 = 1,
    Bt2020 = 2,
}

impl YCbCrMatrixKind {
    pub fn from_raw(raw: i32) -> Self {
        match raw {
            1 => Self::Bt601,
            2 => Self::Bt2020,
            _ => Self::Bt709,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DollyVideoFitLayout {
    pub source: [f32; 4],
    pub place: [f32; 4],
    pub taps: [f32; 2],
    pub planes: [f32; 2],
    pub clear_background: bool,
}

#[repr(C)]
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct DollyVideoColorMatrix {
    pub r: [f32; 4],
    pub g: [f32; 4],
    pub b: [f32; 4],
}

/// Computes the source crop rectangle, destination viewport rectangle, box-filter taps, and plane dimensions for
/// `dst_width` x `dst_height` fitted from `src_width` x `src_height` via `fit`.
pub fn fit_layout(dst_width: i64, dst_height: i64, src_width: i64, src_height: i64, fit: VideoFit) -> DollyVideoFitLayout {
    let dst_w = dst_width as f64;
    let dst_h = dst_height as f64;
    let src_w = src_width as f64;
    let src_h = src_height as f64;
    let mut source = [0.0_f32, 0.0_f32, src_w as f32, src_h as f32];
    let mut place = [0.0_f32, 0.0_f32, dst_w as f32, dst_h as f32];

    match fit {
        VideoFit::Fill => {}
        VideoFit::Cover => {
            let s = (dst_w / src_w).max(dst_h / src_h);
            let sw = dst_w / s;
            let sh = dst_h / s;
            source = [((src_w - sw) / 2.0) as f32, ((src_h - sh) / 2.0) as f32, sw as f32, sh as f32];
        }
        VideoFit::Contain => {
            let s = (dst_w / src_w).min(dst_h / src_h);
            let pw = src_w * s;
            let ph = src_h * s;
            place = [((dst_w - pw) / 2.0) as f32, ((dst_h - ph) / 2.0) as f32, pw as f32, ph as f32];
        }
    }

    let taps = [
        ((source[2] as f64 / place[2] as f64).ceil()).clamp(1.0, 4.0) as f32,
        ((source[3] as f64 / place[3] as f64).ceil()).clamp(1.0, 4.0) as f32,
    ];

    DollyVideoFitLayout {
        source,
        place,
        taps,
        planes: [src_w as f32, src_h as f32],
        clear_background: fit == VideoFit::Contain,
    }
}

/// Computes the 3x4 YCbCr (0..1 plane values) -> RGB matrix rows (`xyz` = weights of Y, Cb, Cr; `w` = offset).
pub fn ycbcr_matrix(kind: YCbCrMatrixKind, full_range: bool) -> DollyVideoColorMatrix {
    let (kr, kb) = match kind {
        YCbCrMatrixKind::Bt601 => (0.299_f64, 0.114_f64),
        YCbCrMatrixKind::Bt2020 => (0.2627_f64, 0.0593_f64),
        YCbCrMatrixKind::Bt709 => (0.2126_f64, 0.0722_f64),
    };
    let kg = 1.0 - kr - kb;
    let ys = if full_range { 1.0 } else { 255.0 / 219.0 };
    let cs = if full_range { 1.0 } else { 255.0 / 224.0 };
    let y0 = if full_range { 0.0 } else { 16.0 / 255.0 };
    let c0 = 128.0 / 255.0;

    let r_cr = 2.0 * (1.0 - kr) * cs;
    let b_cb = 2.0 * (1.0 - kb) * cs;
    let g_cb = -2.0 * kb * (1.0 - kb) / kg * cs;
    let g_cr = -2.0 * kr * (1.0 - kr) / kg * cs;

    let row = |cb: f64, cr: f64| -> [f32; 4] { [ys as f32, cb as f32, cr as f32, (-ys * y0 - (cb + cr) * c0) as f32] };

    DollyVideoColorMatrix {
        r: row(0.0, r_cr),
        g: row(g_cb, g_cr),
        b: row(b_cb, 0.0),
    }
}
