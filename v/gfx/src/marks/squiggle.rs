//! `hand/marks.ts squiggleText`: illegible handwriting as rows of little arches.

use crate::marks::js_math::Mulberry32;
use crate::marks::{PATH_VERB_LINE, PATH_VERB_MOVE};

/// Generates path commands (`[PathVerb, x, y, ...]`) for `squiggleText`.
#[allow(clippy::too_many_arguments)]
pub fn squiggle_text_path(x: f64, y: f64, w: f64, lines: f64, seed: f64, line_h: f64, amp: f64, gap: f64, out: &mut Vec<f64>) {
    out.clear();
    if !(x.is_finite() && y.is_finite() && w.is_finite() && lines.is_finite() && seed.is_finite() && line_h.is_finite() && amp.is_finite() && gap.is_finite()) {
        return;
    }
    let mut r = Mulberry32::new(seed);
    let mut l = 0.0;
    while l < lines {
        let mut px = x;
        let py = y + l * line_h;
        let is_last = l == lines - 1.0;
        let end = x + w * if is_last { 0.35 + r.next() * 0.5 } else { 0.9 + r.next() * 0.1 };
        while px < end {
            let wl = 14.0 + r.next() * 40.0;
            let f = 0.6 + r.next() * 0.6;
            out.push(PATH_VERB_MOVE);
            out.push(px);
            out.push(py);
            let mut u = 2.0;
            while u <= wl {
                let r1 = r.next();
                let r2 = r.next();
                let arch = (u * f + r1 * 0.3).sin().abs() * amp * (0.5 + r2 * 0.8);
                out.push(PATH_VERB_LINE);
                out.push(px + u);
                out.push(py - arch);
                u += 2.0;
            }
            let next_px = px + wl + amp * 2.0 * gap + r.next() * 8.0;
            if !(next_px > px) {
                break;
            }
            px = next_px;
        }
        l += 1.0;
    }
}
