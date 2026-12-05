//! CPU scene encoding (draw records, gradient ramps, and tile counting sort with `opaqueKill`
//! occluded-command elimination).

use crate::raster::strip_scene::{OPAQUE_KILL_FLAG, StripScene, TILE_INDEX_MASK};
use crate::raster::{BLEND_MODE_CLEAR_OP, Cmd8, GRADIENT_KIND_BOX_SHADOW};

/// Pass-1 plan returned by `prepare_encode` for sizing Metal shared buffers.
#[derive(Clone, Copy, Debug, Default)]
pub struct EncodePlan {
    pub used: usize,
    pub ncmd_kept: usize,
}

/// Reusable scratch buffers for two-step tile counting sort.
pub struct EncodeScratch {
    counts: Vec<i32>,
    tile_meta: Vec<[i32; 2]>,
    t0: usize,
    span: usize,
    cols: usize,
    used: usize,
    ncmd_kept: usize,
    any_opaque_kill: bool,
    killed: usize,
}

impl Default for EncodeScratch {
    fn default() -> Self {
        Self {
            counts: Vec::with_capacity(1024),
            tile_meta: Vec::with_capacity(1024),
            t0: 0,
            span: 0,
            cols: 0,
            used: 0,
            ncmd_kept: 0,
            any_opaque_kill: false,
            killed: 0,
        }
    }
}

/// Records a solid-colour draw record into `scene.draws`.
#[allow(clippy::too_many_arguments)]
#[inline(always)]
pub fn record_solid(s: &mut StripScene, blend: i32, alpha: f32, cr: f32, cg: f32, cb: f32, ca: f32, factor: f32, rule: i32) -> i32 {
    let i = s.draw_count();
    let base = s.draws.len();
    s.draws.resize(base + 32, 0.0);
    let r = &mut s.draws[base..base + 32];
    let pa = ca * alpha;
    r[0] = 0.0;
    r[1] = blend as f32;
    r[2] = rule as f32;
    r[3] = alpha;
    r[4] = cr * pa;
    r[5] = cg * pa;
    r[6] = cb * pa;
    r[7] = pa;
    r[29] = factor;
    r[30] = 0.0;
    r[31] = 0.0;
    if blend != 0 && blend != BLEND_MODE_CLEAR_OP {
        s.scalars.features |= 4;
    }
    if factor == 1.0 && (blend == BLEND_MODE_CLEAR_OP || (pa == 1.0 && (blend == 0 || blend == 9))) {
        s.opaque_draw.push(if rule == 1 { 2 } else { 1 });
        s.scalars.any_opaque = 1;
    } else {
        s.opaque_draw.push(0);
    }
    i
}

/// Builds (or retrieves cached) 256-entry premultiplied RGBA gradient ramp in `scene.ramps`.
pub fn ramp(s: &mut StripScene, id: isize, stops: &[[f32; 5]]) -> usize {
    if let Some(&k) = s.ramp_slot.get(&id) {
        return k;
    }
    let k = s.ramps.len() / 1024;
    s.ramp_slot.insert(id, k);
    let base = s.ramps.len();
    s.ramps.resize(base + 1024, 0.0);
    let out = &mut s.ramps[base..base + 1024];
    let first = stops.first().map_or([0.0, 0.0, 0.0, 0.0], |s0| [s0[1], s0[2], s0[3], s0[4]]);
    let last = stops.last().copied();
    for i in 0..256 {
        let t = (i as f32) / 255.0;
        let mut c = first;
        if let Some(lst) = last
            && t >= lst[0]
        {
            c = [lst[1], lst[2], lst[3], lst[4]];
        } else {
            for j in 0..stops.len().saturating_sub(1) {
                let a = stops[j];
                let b = stops[j + 1];
                if t >= a[0] && t <= b[0] {
                    let u = if b[0] > a[0] { (t - a[0]) / (b[0] - a[0]) } else { 1.0 };
                    c = [
                        a[1] + (b[1] - a[1]) * u,
                        a[2] + (b[2] - a[2]) * u,
                        a[3] + (b[3] - a[3]) * u,
                        a[4] + (b[4] - a[4]) * u,
                    ];
                    break;
                }
            }
        }
        out[4 * i] = c[0] * c[3];
        out[4 * i + 1] = c[1] * c[3];
        out[4 * i + 2] = c[2] * c[3];
        out[4 * i + 3] = c[3];
    }
    k
}

/// Records a gradient or box-shadow draw record into `scene.draws`.
#[allow(clippy::too_many_arguments)]
pub fn record_gradient(
    s: &mut StripScene,
    alpha: f32,
    blend: i32,
    rule: i32,
    factor: f32,
    grad_id: isize,
    grad_kind: i32,
    inv: &[f64; 6],
    c: &[f64],
    stops: &[[f32; 5]],
) -> i32 {
    let i = s.draw_count();
    let base = s.draws.len();
    s.draws.resize(base + 32, 0.0);
    let r = &mut s.draws[base..base + 32];
    r[1] = blend as f32;
    r[2] = rule as f32;
    r[3] = alpha;
    r[29] = factor;
    r[8] = inv[0] as f32;
    r[9] = inv[1] as f32;
    r[10] = inv[2] as f32;
    r[11] = inv[3] as f32;
    r[12] = inv[4] as f32;
    r[13] = inv[5] as f32;
    if grad_kind == GRADIENT_KIND_BOX_SHADOW && c.len() >= 14 {
        let s0 = stops.first().copied().unwrap_or([0.0; 5]);
        let a = s0[4] * alpha;
        r[0] = 4.0;
        r[4] = s0[1] * a;
        r[5] = s0[2] * a;
        r[6] = s0[3] * a;
        r[7] = a;
        for j in 0..14 {
            r[14 + j] = c[j] as f32;
        }
    } else {
        r[0] = if grad_kind == 0 { 1.0 } else { 2.0 };
        for j in 0..6 {
            r[14 + j] = c[j] as f32;
        }
        let slot_idx = ramp(s, grad_id, stops);
        s.draws[(i as usize) * 32 + 20] = slot_idx as f32;
    }
    s.scalars.features |= 1;
    if blend != 0 {
        s.scalars.features |= 4;
    }
    s.opaque_draw.push(0);
    i
}

/// Pass 1 of tile counting sort: computes tile span, active tile count `used`, and `ncmd_kept`.
pub fn prepare_encode(scratch: &mut EncodeScratch, s: &StripScene, cols: usize) -> EncodePlan {
    let ncmd = s.cmd_tile.len();
    if ncmd == 0 || cols == 0 {
        scratch.used = 0;
        scratch.ncmd_kept = 0;
        scratch.cols = cols;
        return EncodePlan::default();
    }
    let ct = &s.cmd_tile;
    let mut t0 = (ct[0] & TILE_INDEX_MASK) as usize;
    let mut t1 = t0;
    for &raw in &ct[1..] {
        let t = (raw & TILE_INDEX_MASK) as usize;
        if t < t0 {
            t0 = t;
        }
        if t > t1 {
            t1 = t;
        }
    }
    let span = t1 - t0 + 1;
    let mut used = 0usize;
    let any_kill = s.scalars.any_opaque_kill != 0;
    let mut killed = 0usize;
    if any_kill {
        scratch.tile_meta.clear();
        scratch.tile_meta.resize(span, [0, -1]);
        let m0 = &mut scratch.tile_meta;
        for &raw in ct {
            let t = (raw & TILE_INDEX_MASK) as usize;
            let entry = &mut m0[t - t0];
            let cnt = entry[0];
            if cnt == 0 {
                used += 1;
            }
            if (raw & OPAQUE_KILL_FLAG) != 0 {
                let prev_k = entry[1];
                killed += (cnt - if prev_k > 0 { prev_k } else { 0 }) as usize;
                entry[1] = cnt;
            }
            entry[0] = cnt + 1;
        }
    } else {
        scratch.counts.clear();
        scratch.counts.resize(span, 0);
        let c0 = &mut scratch.counts;
        for &raw in ct {
            let t = (raw & TILE_INDEX_MASK) as usize;
            let entry = &mut c0[t - t0];
            if *entry == 0 {
                used += 1;
            }
            *entry += 1;
        }
    }
    let ncmd_kept = ncmd - killed;
    scratch.t0 = t0;
    scratch.span = span;
    scratch.cols = cols;
    scratch.used = used;
    scratch.ncmd_kept = ncmd_kept;
    scratch.any_opaque_kill = any_kill;
    scratch.killed = killed;
    EncodePlan { used, ncmd_kept }
}

/// Pass 2 of tile counting sort: writes tile headers directly to `tp` and sorted commands to `sp`
/// inside Metal shared `MTLBuffer` memory.
///
/// # Safety
/// `tp` must be valid for `scratch.used` `[i32; 4]` elements and `sp` for `scratch.ncmd_kept`
/// `Cmd8` elements.
pub unsafe fn write_encode(scratch: &mut EncodeScratch, s: &StripScene, tp: *mut [i32; 4], sp: *mut Cmd8) {
    let ncmd = s.cmd_tile.len();
    if ncmd == 0 || scratch.cols == 0 || scratch.used == 0 {
        return;
    }
    let t0 = scratch.t0;
    let span = scratch.span;
    let cols = scratch.cols;
    let ct = s.cmd_tile.as_ptr();
    let cm = s.cmds.as_ptr();

    let mut acc = 0i32;
    let mut k = 0usize;
    let mut tr = t0 / cols;
    let mut tc = t0 - tr * cols;

    if scratch.any_opaque_kill {
        let m0 = scratch.tile_meta.as_mut_ptr();
        for i in 0..span {
            let m = unsafe { *m0.add(i) };
            let n = m[0];
            if n > 0 {
                let kill = m[1];
                let kept = if kill > 0 { n - kill } else { n };
                let fresh_bit = if kill >= 0 { 1 << 24 } else { 0 };
                unsafe {
                    tp.add(k).write([(tc as i32) | fresh_bit, tr as i32, acc, kept]);
                    (*m0.add(i))[0] = acc;
                }
                acc += kept;
                k += 1;
            }
            tc += 1;
            if tc == cols {
                tc = 0;
                tr += 1;
            }
        }
        if scratch.killed == 0 {
            for i in 0..ncmd {
                unsafe {
                    let t = ((*ct.add(i)) & TILE_INDEX_MASK) as usize;
                    let entry = &mut *m0.add(t - t0);
                    let out_pos = entry[0];
                    entry[0] = out_pos + 1;
                    sp.add(out_pos as usize).write(*cm.add(i));
                }
            }
        } else {
            for i in 0..ncmd {
                unsafe {
                    let t = ((*ct.add(i)) & TILE_INDEX_MASK) as usize;
                    let entry = &mut *m0.add(t - t0);
                    let kt = entry[1];
                    if kt > 0 {
                        entry[1] = kt - 1;
                        continue;
                    }
                    if kt == 0 {
                        entry[1] = -2;
                    }
                    let out_pos = entry[0];
                    entry[0] = out_pos + 1;
                    sp.add(out_pos as usize).write(*cm.add(i));
                }
            }
        }
    } else {
        let c0 = scratch.counts.as_mut_ptr();
        for i in 0..span {
            let n = unsafe { *c0.add(i) };
            if n > 0 {
                unsafe {
                    tp.add(k).write([tc as i32, tr as i32, acc, n]);
                    *c0.add(i) = acc;
                }
                acc += n;
                k += 1;
            }
            tc += 1;
            if tc == cols {
                tc = 0;
                tr += 1;
            }
        }
        for i in 0..ncmd {
            unsafe {
                let t = ((*ct.add(i)) & TILE_INDEX_MASK) as usize;
                let entry = &mut *c0.add(t - t0);
                let out_pos = *entry;
                *entry = out_pos + 1;
                sp.add(out_pos as usize).write(*cm.add(i));
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::raster::strip_scene::{FULL_TILE, SOLID_TILE_FLAG};

    #[test]
    fn encode_opaque_kill_culls_occluded_commands() {
        let mut s = StripScene::new();
        let mut scratch = EncodeScratch::default();
        s.opaque_draw.push(1);
        s.opaque_draw.push(1);
        s.scalars.any_opaque_kill = 1;

        s.cmds.push(Cmd8::new(0, 0, 2, 0, 0, 0, FULL_TILE, -1));
        s.cmd_tile.push(0);
        s.cmds.push(Cmd8::new(1, 0, 0, 0, 0, -1, FULL_TILE, -1));
        s.cmd_tile.push(SOLID_TILE_FLAG | OPAQUE_KILL_FLAG);
        s.cmds.push(Cmd8::new(0, 2, 1, 0, 0, 0, FULL_TILE, -1));
        s.cmd_tile.push(0);

        let plan = prepare_encode(&mut scratch, &s, 4);
        assert_eq!(plan.used, 1);
        assert_eq!(plan.ncmd_kept, 2);

        let mut tp = [[0i32; 4]; 1];
        let mut sp = [Cmd8::default(); 2];
        unsafe { write_encode(&mut scratch, &s, tp.as_mut_ptr(), sp.as_mut_ptr()) };
        assert_eq!(tp[0], [1 << 24, 0, 0, 2]);
        assert_eq!(sp[0].0[0], 1);
        assert_eq!(sp[1].0[0], 0);
    }

    #[test]
    fn record_solid_preserves_even_odd_rule_without_enabling_clip() {
        let mut s = StripScene::new();
        let draw = record_solid(&mut s, 0, 1.0, 1.0, 0.0, 0.0, 1.0, 1.0, 1);
        assert_eq!(draw, 0);
        assert_eq!(s.draws[2], 1.0); // EvenOdd rule
        assert_eq!(s.draws[30], 0.0); // Not clipped
        assert_eq!(s.scalars.features & 8, 0); // Clip feature bit clear
        assert_eq!(s.opaque_draw[0], 2); // EvenOdd opaque marker
    }

    #[test]
    fn encode_zero_cols_returns_empty_plan_without_panicking() {
        let mut s = StripScene::new();
        let mut scratch = EncodeScratch::default();
        s.cmds.push(Cmd8::new(0, 0, 0, 0, 0, 1, FULL_TILE, -1));
        s.cmd_tile.push(0);
        let plan = prepare_encode(&mut scratch, &s, 0);
        assert_eq!(plan.used, 0);
        assert_eq!(plan.ncmd_kept, 0);
        unsafe { write_encode(&mut scratch, &s, std::ptr::null_mut(), std::ptr::null_mut()) };
    }

    #[test]
    fn ramp_interpolates_and_caches_slot() {
        let mut s = StripScene::new();
        let stops = [[0.0_f32, 1.0, 0.0, 0.0, 1.0], [1.0, 0.0, 0.0, 1.0, 0.5]];
        let slot0 = ramp(&mut s, 42, &stops);
        let slot1 = ramp(&mut s, 42, &stops);
        assert_eq!(slot0, 0);
        assert_eq!(slot1, 0);
        assert_eq!(s.ramps.len(), 1024);
        assert_eq!(s.ramps[0], 1.0);
        assert_eq!(s.ramps[3], 1.0);
        assert_eq!(s.ramps[4 * 255 + 2], 0.5);
        assert_eq!(s.ramps[4 * 255 + 3], 0.5);
    }
}
