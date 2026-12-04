//! CPU scene encoding (draw records, gradient ramps, tile counting sort with `opaqueKill`
//! occluded-command elimination, and clip mask job/gen sorting + contour classification),
//! matching `GPUPainter+Encode.swift` and `GPUPainter+Masks.swift`.

use std::ffi::c_void;

use crate::binner::{Binner, pts_bounds};
use crate::strip_scene::{OPAQUE_KILL_FLAG, StripScene, TILE_INDEX_MASK};
use crate::{BLEND_MODE_CLEAR_OP, Cmd8, GRADIENT_KIND_BOX_SHADOW, P2, PodVec, slot};

/// Pass-1 plan returned by `prepare_encode` so Swift can `arena.alloc` Metal shared buffers.
#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct EncodePlan {
    pub used: usize,
    pub ncmd_kept: usize,
}

/// Pass-1 plan returned by `prepare_masks` so Swift can `arena.alloc` Metal shared buffers.
#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct MaskPlan {
    pub ncmd: usize,
    pub nj: usize,
    pub starts_ptr: *const i32,
    pub starts_len: usize,
}

/// GPU work breakdown for `MP_GPUWORK`.
#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct GpuWorkCounts {
    pub cmd_px: f64,
    pub piece_px: f64,
    pub solid_px: f64,
    pub cross_px: f64,
}

/// Reusable scratch buffers for two-step tile counting sort.
pub struct EncodeScratch {
    counts: PodVec<i32>,
    tile_meta: PodVec<[i32; 2]>,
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
            counts: PodVec::with_capacity(1024),
            tile_meta: PodVec::with_capacity(1024),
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

/// Reusable scratch buffers for two-step clip mask job/gen counting sort.
pub struct MaskScratch {
    first: PodVec<i32>,
    fill: PodVec<i32>,
    at: PodVec<i32>,
    starts: PodVec<i32>,
}

impl Default for MaskScratch {
    fn default() -> Self {
        Self {
            first: PodVec::with_capacity(1024),
            fill: PodVec::with_capacity(1024),
            at: PodVec::with_capacity(64),
            starts: PodVec::with_capacity(64),
        }
    }
}

/// Records a solid-colour or `clearOp` draw record from `st` slots into `scene.draws`.
#[allow(clippy::too_many_arguments)]
pub fn record_color(s: &mut StripScene, st: &[f64], stroke: bool, blend: i32, rule: i32, factor: f32, clip: i32) -> i32 {
    let i = s.draw_count();
    let r = s.draws.extend(32);
    let alpha = st[slot::GLOBAL_ALPHA] as f32;
    let color = if stroke { slot::STROKE_COLOR } else { slot::FILL_COLOR };
    r[0] = 0.0;
    r[1] = blend as f32;
    r[2] = rule as f32;
    r[3] = alpha;
    let a: f32;
    if blend != BLEND_MODE_CLEAR_OP {
        a = (st[color + 3] as f32) * alpha;
        r[4] = (st[color] as f32) * a;
        r[5] = (st[color + 1] as f32) * a;
        r[6] = (st[color + 2] as f32) * a;
        r[7] = a;
    } else {
        a = 0.0;
        r[4] = 0.0;
        r[5] = 0.0;
        r[6] = 0.0;
        r[7] = 0.0;
    }
    r[29] = factor;
    r[30] = clip as f32;
    r[31] = 0.0;
    if blend != 0 && blend != BLEND_MODE_CLEAR_OP {
        s.scalars.features |= 4;
    }
    if clip != 0 {
        s.scalars.features |= 8;
    }
    if factor == 1.0 && (blend == BLEND_MODE_CLEAR_OP || (a == 1.0 && (blend == 0 || blend == 9))) {
        s.opaque_draw.push(if rule == 1 { 2 } else { 1 });
        s.scalars.any_opaque = 1;
    } else {
        s.opaque_draw.push(0);
    }
    i
}

/// Records a solid-colour draw record from pre-unpacked values (used by fast mark runs).
#[allow(clippy::too_many_arguments)]
#[inline(always)]
pub fn record_solid(s: &mut StripScene, blend: i32, alpha: f32, cr: f32, cg: f32, cb: f32, ca: f32, factor: f32, clip: i32) -> i32 {
    let i = s.draw_count();
    let r = s.draws.extend(32);
    let pa = ca * alpha;
    r[0] = 0.0;
    r[1] = blend as f32;
    r[2] = 0.0;
    r[3] = alpha;
    r[4] = cr * pa;
    r[5] = cg * pa;
    r[6] = cb * pa;
    r[7] = pa;
    r[29] = factor;
    r[30] = clip as f32;
    r[31] = 0.0;
    if blend != 0 && blend != BLEND_MODE_CLEAR_OP {
        s.scalars.features |= 4;
    }
    if clip != 0 {
        s.scalars.features |= 8;
    }
    if factor == 1.0 && (blend == BLEND_MODE_CLEAR_OP || (pa == 1.0 && (blend == 0 || blend == 9))) {
        s.opaque_draw.push(1);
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
    let out = s.ramps.extend(1024);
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
    clip: i32,
    grad_id: isize,
    grad_kind: i32,
    inv: &[f64; 6],
    c: &[f64],
    stops: &[[f32; 5]],
) -> i32 {
    let i = s.draw_count();
    let r = s.draws.extend(32);
    r.fill(0.0);
    r[1] = blend as f32;
    r[2] = rule as f32;
    r[3] = alpha;
    r[29] = factor;
    r[30] = clip as f32;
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
    if clip != 0 {
        s.scalars.features |= 8;
    }
    s.opaque_draw.push(0);
    i
}

/// Pass 1 of tile counting sort: computes tile span, active tile count `used`, and `ncmd_kept`.
pub fn prepare_encode(scratch: &mut EncodeScratch, s: &StripScene, cols: usize) -> EncodePlan {
    let ncmd = s.cmd_tile.len();
    if ncmd == 0 {
        scratch.used = 0;
        scratch.ncmd_kept = 0;
        return EncodePlan::default();
    }
    let ct = &*s.cmd_tile;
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
        let m0 = scratch.tile_meta.scratch(span);
        m0.fill([0, -1]);
        let m0_ptr = m0.as_mut_ptr();
        for &raw in ct {
            let t = (raw & TILE_INDEX_MASK) as usize;
            let entry = unsafe { &mut *m0_ptr.add(t - t0) };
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
        let c0 = scratch.counts.zeroed(span);
        let c0_ptr = c0.as_mut_ptr();
        for &raw in ct {
            let t = (raw & TILE_INDEX_MASK) as usize;
            let entry = unsafe { &mut *c0_ptr.add(t - t0) };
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
pub unsafe fn write_encode(scratch: &mut EncodeScratch, s: &StripScene, tp: *mut [i32; 4], sp: *mut Cmd8, collect_work: bool) -> GpuWorkCounts {
    let ncmd = s.cmd_tile.len();
    if ncmd == 0 {
        return GpuWorkCounts::default();
    }
    let t0 = scratch.t0;
    let span = scratch.span;
    let cols = scratch.cols;
    let ncmd_kept = scratch.ncmd_kept;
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

    if !collect_work {
        return GpuWorkCounts::default();
    }
    let mut work = GpuWorkCounts::default();
    for i in 0..ncmd_kept {
        let c = unsafe { (*sp.add(i)).0 };
        let bb = c[6];
        let area = ((((bb >> 10) & 31) - (bb & 31)) as f64) * ((((bb >> 15) & 31) - ((bb >> 5) & 31)) as f64);
        work.cmd_px += area;
        work.piece_px += area * (c[2] as f64);
        if c[3] >= 0 {
            work.cross_px += area * (c[4] as f64);
        }
        if c[2] == 0 && c[4] == 0 && c[3] >= 0 {
            work.solid_px += area;
        }
    }
    work
}

/// Pass 1 of mask job/generation counting sort.
pub fn prepare_masks(scratch: &mut MaskScratch, s: &StripScene, jobs: &[i32], nj: usize, mask_gens: usize) -> MaskPlan {
    let ncmd = s.cmd_tile.len();
    let cm = &*s.cmds;
    let first = scratch.first.zeroed(nj + 1);
    let fill = scratch.fill.scratch(nj);
    for c in cm.iter().take(ncmd) {
        first[(c.0[7] as usize) + 1] += 1;
    }
    for j in 0..nj {
        first[j + 1] += first[j];
        fill[j] = first[j];
    }
    let at = scratch.at.zeroed(mask_gens + 2);
    for j in 0..nj {
        at[(jobs[j * 8 + 7] as usize) + 1] += 1;
    }
    for g in 0..=mask_gens {
        at[g + 1] += at[g];
    }
    let starts = scratch.starts.scratch(mask_gens + 2);
    starts.copy_from_slice(&scratch.at[..(mask_gens + 2)]);
    MaskPlan {
        ncmd,
        nj,
        starts_ptr: scratch.starts.as_ptr(),
        starts_len: mask_gens + 2,
    }
}

/// Pass 2 of mask job/generation counting sort: writes sorted mask commands to `sp` and sorted
/// mask jobs to `jp` inside Metal shared `MTLBuffer` memory.
///
/// # Safety
/// `sp` must be valid for `s.cmd_tile.len()` `Cmd8` elements and `jp` for `nj` `[i32; 8]` elements.
pub unsafe fn write_masks(
    scratch: &mut MaskScratch,
    s: &StripScene,
    jobs: &[i32],
    nj: usize,
    sp: *mut Cmd8,
    jp: *mut [i32; 8],
    collect_work: bool,
) -> GpuWorkCounts {
    let ncmd = s.cmd_tile.len();
    let cm = s.cmds.as_ptr();
    let fill = scratch.fill.as_mut_ptr();
    for i in 0..ncmd {
        unsafe {
            let cmd = *cm.add(i);
            let j = cmd.0[7] as usize;
            let o = *fill.add(j) as usize;
            *fill.add(j) += 1;
            sp.add(o).write(cmd);
        }
    }
    let at = scratch.at.as_mut_ptr();
    let first = scratch.first.as_ptr();
    for j in 0..nj {
        unsafe {
            let q = jobs.as_ptr().add(j * 8);
            let g = *q.add(7) as usize;
            let o = *at.add(g) as usize;
            *at.add(g) += 1;
            let f0 = *first.add(j);
            let f1 = *first.add(j + 1);
            jp.add(o).write([*q, *q.add(1), f0, f1 - f0, *q.add(4), *q.add(5), *q.add(6), 0]);
        }
    }
    if !collect_work {
        return GpuWorkCounts::default();
    }
    let mut work = GpuWorkCounts::default();
    for i in 0..ncmd {
        let c = unsafe { (*sp.add(i)).0 };
        let bb = c[6];
        let area = ((((bb >> 10) & 31) - (bb & 31)) as f64) * ((((bb >> 15) & 31) - ((bb >> 5) & 31)) as f64);
        work.cmd_px += area;
        work.piece_px += area * (c[2] as f64);
        if c[3] >= 0 {
            work.cross_px += area * (c[4] as f64);
        }
    }
    work
}

/// Result of acquiring a clip atlas tile from Swift's `ClipAtlas` (growing if full).
#[repr(C)]
pub struct AtlasTileAcquire {
    pub tile: i32,
    pub owner_ptr: *mut isize,
    pub job_ptr: *mut i32,
}

/// Bins closed contours from a `FlatPath` into `mask_scene`, computes the clamped tile bbox,
/// classifies tile visibility `V` (`0` hidden, `1` open, `2 + atlas_tile`), and emits mask jobs.
#[allow(clippy::too_many_arguments)]
pub fn clip_bin_and_classify(
    binner: &mut Binner,
    mask_scene: &mut StripScene,
    pts: &[P2],
    starts: &[i32],
    w: isize,
    h: isize,
    fill_rule: f32,
    even_odd: bool,
    vis: *mut i32,
    prev_vis: *const i32,
    prev_box: Option<[isize; 4]>,
    serial: isize,
    mut owner_ptr: *mut isize,
    mut job_ptr: *mut i32,
    take_tile_ctx: *mut c_void,
    take_tile_cb: unsafe extern "C" fn(*mut c_void, usize, i32) -> AtlasTileAcquire,
) -> [isize; 4] {
    let cols = (w + 15) >> 4;
    let rows = (h + 15) >> 4;
    binner.closed_polylines(pts, starts);
    let before = mask_scene.cmd_tile.len();
    let di = mask_scene.draw_count();
    let r = mask_scene.draws.extend(32);
    r.fill(0.0);
    r[2] = fill_rule;
    r[29] = 1.0;
    mask_scene.opaque_draw.push(0);
    binner.bin(mask_scene, di, w, h, even_odd, false, None, false, false);

    let mut out_box = [0isize, 0, -1, -1];
    if !pts.is_empty() {
        let (lo, hi) = pts_bounds(pts);
        if lo.x <= hi.x
            && lo.y <= hi.y
            && lo.x.is_finite()
            && lo.y.is_finite()
            && hi.x.is_finite()
            && hi.y.is_finite()
            && hi.x >= 0.0
            && hi.y >= 0.0
            && lo.x < (w as f32)
            && lo.y < (h as f32)
        {
            let mut bc0 = 0isize.max((cols - 1).min((lo.x / 16.0).floor() as isize));
            let mut br0 = 0isize.max((rows - 1).min((lo.y / 16.0).floor() as isize));
            let mut bc1 = 0isize.max((cols - 1).min((hi.x / 16.0).floor() as isize));
            let mut br1 = 0isize.max((rows - 1).min((hi.y / 16.0).floor() as isize));
            if let Some(pb) = prev_box {
                bc0 = bc0.max(pb[0]);
                br0 = br0.max(pb[1]);
                bc1 = bc1.min(pb[2]);
                br1 = br1.min(pb[3]);
            }
            if bc0 <= bc1 && br0 <= br1 {
                out_box = [bc0, br0, bc1, br1];
            }
        }
    }

    let n = mask_scene.cmd_tile.len();
    let ct = mask_scene.cmd_tile.as_mut_ptr();
    let cm = mask_scene.cmds.as_mut_ptr();
    for i in before..n {
        unsafe {
            let t = ((*ct.add(i)) & TILE_INDEX_MASK) as usize;
            let q = (*cm.add(i)).0;
            let whole = q[2] == 0 && q[3] >= 0 && q[4] == 0 && if even_odd { (q[5] & 1) != 0 } else { q[5] != 0 };
            let vt = vis.add(t);
            *vt = if *vt == 0 && whole { -1 } else { -2 };
        }
    }

    let mut kept = before;
    for i in before..n {
        unsafe {
            let t = ((*ct.add(i)) & TILE_INDEX_MASK) as usize;
            let vt = vis.add(t);
            let mut val = *vt;
            if val < 0 {
                let p = if prev_vis.is_null() { 1 } else { *prev_vis.add(t) };
                if p == 0 {
                    val = 0;
                } else if val == -1 {
                    val = p;
                } else {
                    let acq = take_tile_cb(take_tile_ctx, t, p);
                    owner_ptr = acq.owner_ptr;
                    job_ptr = acq.job_ptr;
                    val = acq.tile + 2;
                }
                *vt = val;
            }
            if val < 2 || *owner_ptr.add((val - 2) as usize) != serial {
                continue;
            }
            let mut cmd = *cm.add(i);
            cmd.0[7] = *job_ptr.add((val - 2) as usize);
            cm.add(kept).write(cmd);
            ct.add(kept).write(t as i32);
            kept += 1;
        }
    }
    mask_scene.cmds.set_len(kept);
    mask_scene.cmd_tile.set_len(kept);
    out_box
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::strip_scene::{FULL_TILE, SOLID_TILE_FLAG};

    #[test]
    fn encode_opaque_kill_culls_occluded_commands() {
        let mut s = StripScene::new();
        let mut scratch = EncodeScratch::default();
        // Draw 0: opaque solid, Draw 1: opaque solid (overwrites tile 0)
        s.opaque_draw.push(1);
        s.opaque_draw.push(1);
        s.scalars.any_opaque_kill = 1;

        // Tile 0: non-opaque edge cmd (draw 0), then opaque kill (draw 1), then top overlay (draw 0)
        s.cmds.push(Cmd8::new(0, 0, 2, 0, 0, 0, FULL_TILE, -1));
        s.cmd_tile.push(0);
        s.cmds.push(Cmd8::new(1, 0, 0, 0, 0, -1, FULL_TILE, -1));
        s.cmd_tile.push(0 | SOLID_TILE_FLAG | OPAQUE_KILL_FLAG);
        s.cmds.push(Cmd8::new(0, 2, 1, 0, 0, 0, FULL_TILE, -1));
        s.cmd_tile.push(0);

        let plan = prepare_encode(&mut scratch, &s, 4);
        assert_eq!(plan.used, 1);
        assert_eq!(plan.ncmd_kept, 2);

        let mut tp = [[0i32; 4]; 1];
        let mut sp = [Cmd8::default(); 2];
        let work = unsafe { write_encode(&mut scratch, &s, tp.as_mut_ptr(), sp.as_mut_ptr(), true) };
        assert_eq!(tp[0], [0 | (1 << 24), 0, 0, 2]);
        assert_eq!(sp[0].0[0], 1);
        assert_eq!(sp[1].0[0], 0);
        assert!(work.cmd_px > 0.0);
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
        // Last stop: RGB=(0,0,1), A=0.5 -> premul (0, 0, 0.5, 0.5)
        assert_eq!(s.ramps[4 * 255 + 2], 0.5);
        assert_eq!(s.ramps[4 * 255 + 3], 0.5);
    }
}
