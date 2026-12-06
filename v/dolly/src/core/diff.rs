//! Pixel diff metrics (differing count, max channel difference, RMSE, PSNR),
//! connected-component bounding boxes, and RGBA heatmap generation.

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct DiffRect {
    pub x: usize,
    pub y: usize,
    pub width: usize,
    pub height: usize,
}

#[derive(Clone, Debug, PartialEq)]
pub struct DiffOutcome {
    pub differing: usize,
    pub max_difference: usize,
    pub rmse: f64,
    pub psnr: f64,
    pub regions: Vec<DiffRect>,
    pub total_regions: usize,
    pub heat: Vec<u8>,
}

/// Compares two tightly packed `width * height * 4` RGBA8 buffers.
pub fn diff_rgba(a: &[u8], b: &[u8], width: usize, height: usize, threshold: isize) -> Option<DiffOutcome> {
    let expected_len = width.checked_mul(height)?.checked_mul(4)?;
    if a.len() < expected_len || b.len() < expected_len {
        return None;
    }
    let cell = 16usize;
    let gw = width.div_ceil(cell);
    let gh = height.div_ceil(cell);
    let mut changed = vec![false; gw * gh];
    let mut heat = vec![255u8; expected_len];
    let mut differing = 0usize;
    let mut max_difference = 0usize;
    let mut squares = 0.0f64;

    for y in 0..height {
        for x in 0..width {
            let i = (y * width + x) * 4;
            let mut d = 0usize;
            for c in 0..3 {
                let v = (a[i + c] as i32 - b[i + c] as i32).unsigned_abs() as usize;
                d = d.max(v);
                squares += (v * v) as f64;
            }
            let alpha_d = (a[i + 3] as i32 - b[i + 3] as i32).unsigned_abs() as usize;
            d = d.max(alpha_d);

            let luma = (a[i] as usize * 3 + a[i + 1] as usize * 6 + a[i + 2] as usize) / 10;
            let grey = (170 + luma * 85 / 255) as u8;
            if (d as isize) > threshold {
                differing += 1;
                max_difference = max_difference.max(d);
                changed[(y / cell) * gw + x / cell] = true;
                let s = (80 + d * 2).min(255) as u8;
                heat[i] = 255;
                heat[i + 1] = 255 - s;
                heat[i + 2] = 255 - s;
            } else {
                heat[i] = grey;
                heat[i + 1] = grey;
                heat[i + 2] = grey;
            }
        }
    }

    let channel_samples = width * height * 3;
    let mse = if channel_samples == 0 { 0.0 } else { squares / (channel_samples as f64) };
    let rmse = mse.sqrt();
    let psnr = if mse == 0.0 { f64::INFINITY } else { 10.0 * (255.0 * 255.0 / mse).log10() };

    let mut seen = vec![false; gw * gh];
    let mut boxes = Vec::new();
    let mut stack = Vec::new();
    for start in 0..(gw * gh) {
        if !changed[start] || seen[start] {
            continue;
        }
        stack.push(start);
        seen[start] = true;
        let (mut x0, mut y0, mut x1, mut y1) = (gw, gh, 0usize, 0usize);
        while let Some(k) = stack.pop() {
            let cx = k % gw;
            let cy = k / gw;
            x0 = x0.min(cx);
            y0 = y0.min(cy);
            x1 = x1.max(cx);
            y1 = y1.max(cy);
            let neighbors = [
                (cx.wrapping_sub(1), cy, cx > 0),
                (cx + 1, cy, cx + 1 < gw),
                (cx, cy.wrapping_sub(1), cy > 0),
                (cx, cy + 1, cy + 1 < gh),
            ];
            for (nx, ny, valid) in neighbors {
                if valid {
                    let idx = ny * gw + nx;
                    if changed[idx] && !seen[idx] {
                        seen[idx] = true;
                        stack.push(idx);
                    }
                }
            }
        }
        boxes.push(DiffRect {
            x: x0 * cell,
            y: y0 * cell,
            width: width.min((x1 + 1) * cell) - x0 * cell,
            height: height.min((y1 + 1) * cell) - y0 * cell,
        });
    }

    let total_regions = boxes.len();
    boxes.sort_by(|lhs, rhs| (rhs.width * rhs.height).cmp(&(lhs.width * lhs.height)));
    boxes.truncate(12);

    for r in &boxes {
        outline(&mut heat, width, height, *r);
    }

    Some(DiffOutcome {
        differing,
        max_difference,
        rmse,
        psnr,
        regions: boxes,
        total_regions,
        heat,
    })
}

fn outline(heat: &mut [u8], width: usize, height: usize, r: DiffRect) {
    let x_end = r.x + r.width;
    let y_end = r.y + r.height;
    for y in r.y..y_end {
        for x in r.x..x_end {
            let edge = x - r.x < 2 || x_end - x <= 2 || y - r.y < 2 || y_end - y <= 2;
            if !edge || x >= width || y >= height {
                continue;
            }
            let i = (y * width + x) * 4;
            heat[i] = 40;
            heat[i + 1] = 110;
            heat[i + 2] = 255;
        }
    }
}

pub mod ffi {
    use std::ffi::c_void;
    use std::ptr;
    use std::slice;

    use super::{DiffOutcome, DiffRect, diff_rgba};

    #[repr(C)]
    #[derive(Clone, Copy)]
    pub struct DollyDiffRect {
        pub x: usize,
        pub y: usize,
        pub width: usize,
        pub height: usize,
    }

    struct OwnedDiff {
        regions: Vec<DollyDiffRect>,
        heat: Vec<u8>,
    }

    #[repr(C)]
    pub struct DollyDiffResult {
        pub ok: bool,
        pub differing: usize,
        pub max_difference: usize,
        pub rmse: f64,
        pub psnr: f64,
        pub regions_ptr: *const DollyDiffRect,
        pub regions_len: usize,
        pub total_regions: usize,
        pub heat_ptr: *const u8,
        pub heat_len: usize,
        pub owner: *mut c_void,
    }

    /// # Safety
    /// `a_ptr` and `b_ptr` must be valid for `a_len` and `b_len` bytes respectively.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_diff_rgba(
        a_ptr: *const u8,
        a_len: usize,
        b_ptr: *const u8,
        b_len: usize,
        width: usize,
        height: usize,
        threshold: isize,
    ) -> DollyDiffResult {
        let a = if a_len == 0 || a_ptr.is_null() {
            &[]
        } else {
            unsafe { slice::from_raw_parts(a_ptr, a_len) }
        };
        let b = if b_len == 0 || b_ptr.is_null() {
            &[]
        } else {
            unsafe { slice::from_raw_parts(b_ptr, b_len) }
        };
        let Some(DiffOutcome {
            differing,
            max_difference,
            rmse,
            psnr,
            regions,
            total_regions,
            heat,
        }) = diff_rgba(a, b, width, height, threshold)
        else {
            return DollyDiffResult {
                ok: false,
                differing: 0,
                max_difference: 0,
                rmse: 0.0,
                psnr: 0.0,
                regions_ptr: ptr::null(),
                regions_len: 0,
                total_regions: 0,
                heat_ptr: ptr::null(),
                heat_len: 0,
                owner: ptr::null_mut(),
            };
        };

        let ffi_regions: Vec<DollyDiffRect> = regions
            .into_iter()
            .map(|DiffRect { x, y, width, height }| DollyDiffRect { x, y, width, height })
            .collect();
        let owned = Box::new(OwnedDiff { regions: ffi_regions, heat });
        let regions_ptr = owned.regions.as_ptr();
        let regions_len = owned.regions.len();
        let heat_ptr = owned.heat.as_ptr();
        let heat_len = owned.heat.len();
        let owner = Box::into_raw(owned) as *mut c_void;
        DollyDiffResult {
            ok: true,
            differing,
            max_difference,
            rmse,
            psnr,
            regions_ptr,
            regions_len,
            total_regions,
            heat_ptr,
            heat_len,
            owner,
        }
    }

    /// # Safety
    /// `res.owner` must be null or a pointer returned by `dolly_diff_rgba`, freed at most once.
    #[unsafe(no_mangle)]
    pub unsafe extern "C" fn dolly_diff_free(res: DollyDiffResult) {
        if !res.owner.is_null() {
            unsafe {
                drop(Box::from_raw(res.owner as *mut OwnedDiff));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn identical_images_have_infinite_psnr_and_zero_rmse() {
        let a = vec![128u8; 32 * 32 * 4];
        let res = diff_rgba(&a, &a, 32, 32, 0).unwrap();
        assert_eq!(res.differing, 0);
        assert_eq!(res.max_difference, 0);
        assert_eq!(res.rmse, 0.0);
        assert!(res.psnr.is_infinite());
        assert!(res.regions.is_empty());
        assert_eq!(res.total_regions, 0);
        assert_eq!(res.heat.len(), a.len());
    }

    #[test]
    fn counts_changed_pixels_boxes_regions_and_applies_threshold() {
        let (w, h) = (100, 60);
        let a = vec![255u8; w * h * 4];
        let mut b = a.clone();
        for y in 20..30 {
            for x in 40..50 {
                for c in 0..3 {
                    b[(y * w + x) * 4 + c] = 0;
                }
            }
        }
        b[(55 * w + 95) * 4] = 250;

        let d = diff_rgba(&a, &b, w, h, 0).unwrap();
        assert_eq!(d.differing, 101);
        assert_eq!(d.max_difference, 255);
        assert_eq!(d.regions.len(), 2);
        assert_eq!(
            d.regions[0],
            DiffRect {
                x: 32,
                y: 16,
                width: 32,
                height: 16
            }
        );
        assert!(d.rmse > 0.0 && d.psnr.is_finite());

        // Top-left corner of region 0 gets the 2px blue outline.
        let i = (16 * w + 32) * 4;
        assert_eq!(&d.heat[i..i + 4], &[40, 110, 255, 255]);

        let filtered = diff_rgba(&a, &b, w, h, 5).unwrap();
        assert_eq!(filtered.differing, 100);
    }
}
