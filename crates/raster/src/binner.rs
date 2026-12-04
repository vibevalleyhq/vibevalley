//! CPU half of the GPU rasterizer: segment binning into 16x16 tiles, left-edge crossings,
//! top-left winding backdrop, clip culling, dirty-tile tracking, and `MP_PROF`/`MP_DEBUG_TILE` diagnostics.

use std::time::Instant;

use crate::encode::{EncodeScratch, MaskScratch};
use crate::strip_scene::{FULL_TILE, OPAQUE_KILL_FLAG, SOLID_TILE_FLAG, StripScene, TILE_INDEX_MASK, pixel_box};
use crate::{Cmd8, P2, PodVec, Seg4};

const EPS: f32 = 1.0 / 1024.0;

/// Per-tile non-transparent tracking (16x16 tiles): 0 = known transparent, 1 = may be non-transparent.
#[repr(C)]
pub struct DirtyMask {
    pub bits: PodVec<u64>,
    pub count: usize,
    pub total_tiles: usize,
    pub all: u8,
}

impl DirtyMask {
    pub fn new(w: usize, h: usize) -> Self {
        let cols = (w + 15) >> 4;
        let rows = (h + 15) >> 4;
        Self {
            bits: PodVec::with_capacity(16),
            count: 0,
            total_tiles: cols * rows,
            all: 0,
        }
    }

    #[inline(always)]
    pub fn set_size(&mut self, w: usize, h: usize) {
        let cols = (w + 15) >> 4;
        let rows = (h + 15) >> 4;
        self.total_tiles = cols * rows;
    }

    #[inline(always)]
    pub fn mark_all_dirty(&mut self) {
        self.all = 1;
        self.count = 0;
        self.bits.clear();
    }

    #[inline(always)]
    pub fn mark_all_clean(&mut self) {
        let was_dirty_all = self.all != 0;
        self.all = 0;
        if (was_dirty_all || self.count > 0) && !self.bits.is_empty() {
            let n = self.bits.len();
            unsafe {
                std::ptr::write_bytes(self.bits.as_mut_ptr(), 0, n);
            }
        }
        self.count = 0;
    }

    #[inline(always)]
    pub fn ensure_bits(&mut self) {
        let words = (self.total_tiles + 63) >> 6;
        if self.all != 0 {
            let p = self.bits.scratch(words);
            if words > 0 {
                unsafe {
                    std::ptr::write_bytes(p.as_mut_ptr(), 0xFF, words);
                }
            }
            let rem = self.total_tiles & 63;
            if rem != 0 && words > 0 {
                p[words - 1] = (1_u64 << rem) - 1;
            }
            self.all = 0;
            self.count = self.total_tiles;
        } else if self.bits.len() < words {
            let extra = words - self.bits.len();
            let p = self.bits.extend(extra);
            unsafe {
                std::ptr::write_bytes(p.as_mut_ptr(), 0, extra);
            }
        }
    }

    #[inline(always)]
    pub fn is_tile_dirty(&self, tile: usize) -> bool {
        if self.all != 0 {
            return true;
        }
        if self.count == 0 {
            return false;
        }
        let wi = tile >> 6;
        wi < self.bits.len() && (self.bits[wi] & (1_u64 << (tile & 63))) != 0
    }

    #[inline(always)]
    pub fn mark_tile_dirty(&mut self, tile: usize) {
        if self.all != 0 {
            return;
        }
        let wi = tile >> 6;
        if self.bits.len() <= wi {
            let words = (self.total_tiles + 63) >> 6;
            if words > self.bits.len() {
                let extra = words - self.bits.len();
                let p = self.bits.extend(extra);
                unsafe {
                    std::ptr::write_bytes(p.as_mut_ptr(), 0, extra);
                }
            }
        }
        if wi >= self.bits.len() {
            return;
        }
        let mask = 1_u64 << (tile & 63);
        if (self.bits[wi] & mask) == 0 {
            self.bits[wi] |= mask;
            self.count += 1;
        }
    }

    #[inline(always)]
    pub fn mark_tile_clean(&mut self, tile: usize) {
        if self.all != 0 {
            self.ensure_bits();
        }
        if self.count == 0 {
            return;
        }
        let wi = tile >> 6;
        if wi >= self.bits.len() {
            return;
        }
        let mask = 1_u64 << (tile & 63);
        if (self.bits[wi] & mask) != 0 {
            self.bits[wi] &= !mask;
            self.count -= 1;
        }
    }
}

/// ABI-stable prefix of `Binner` exposed to Swift for `segs`, `contours`, `vis`, and `vbox`.
#[repr(C)]
pub struct BinnerHeader {
    pub segs: PodVec<Seg4>,
    pub contours: PodVec<i32>,
    pub vis: *const i32,
    pub vbox: [isize; 4],
}

pub struct Binner {
    pub header: BinnerHeader,
    pk: PodVec<i32>,
    pv: PodVec<Seg4>,
    ck: PodVec<i32>,
    cv: PodVec<P2>,
    delta: PodVec<i32>,
    p_off: PodVec<i32>,
    c_off: PodVec<i32>,
    touched: PodVec<u8>,
    vcols: isize,
    vrows: isize,
    pub direct_tiles: isize,
    pub direct_work: isize,
    pub prof: bool,
    pub debug_tile: Option<(i32, i32, i32)>,
    stats: [f64; 10],
    hist: [f64; 15],
    last_tiles: isize,
    pub encode_scratch: EncodeScratch,
    pub mask_scratch: MaskScratch,
}

impl Binner {
    pub fn new(direct_tiles: isize, direct_work: isize, prof: bool, debug_tile: Option<(i32, i32, i32)>) -> Self {
        Self {
            header: BinnerHeader {
                segs: PodVec::with_capacity(1024),
                contours: PodVec::with_capacity(256),
                vis: std::ptr::null(),
                vbox: [0, 0, -1, -1],
            },
            pk: PodVec::with_capacity(1024),
            pv: PodVec::with_capacity(1024),
            ck: PodVec::with_capacity(256),
            cv: PodVec::with_capacity(256),
            delta: PodVec::with_capacity(1024),
            p_off: PodVec::with_capacity(1024),
            c_off: PodVec::with_capacity(1024),
            touched: PodVec::with_capacity(1024),
            vcols: 0,
            vrows: 0,
            direct_tiles,
            direct_work,
            prof,
            debug_tile,
            stats: [0.0; 10],
            hist: [0.0; 15],
            last_tiles: 0,
            encode_scratch: EncodeScratch::default(),
            mask_scratch: MaskScratch::default(),
        }
    }

    #[inline(always)]
    pub fn begin_contour(&mut self) {
        self.header.contours.push(self.header.segs.len() as i32);
    }

    #[inline(always)]
    pub fn add(&mut self, x0: f32, y0: f32, x1: f32, y1: f32) {
        if x0.is_finite() && y0.is_finite() && x1.is_finite() && y1.is_finite() {
            self.header.segs.push(Seg4::new(x0, y0, x1, y1));
        }
    }

    #[inline(always)]
    pub fn add_p2(&mut self, a: P2, b: P2) {
        self.add(a.x, a.y, b.x, b.y);
    }

    #[inline(always)]
    pub fn tile_floor(v: f32, lo: isize, hi: isize) -> isize {
        let t = (v * 0.0625).floor();
        if t <= (lo as f32) {
            return lo;
        }
        if t >= (hi as f32) {
            return hi;
        }
        if t.is_finite() { t as isize } else { lo }
    }

    #[inline(always)]
    fn tile_ceil(v: f32, lo: isize, hi: isize) -> isize {
        let t = (v * 0.0625).ceil();
        if t <= (lo as f32) {
            return lo;
        }
        if t >= (hi as f32) {
            return hi;
        }
        if t.is_finite() { t as isize } else { lo }
    }

    pub fn cull(&mut self, cols: isize, rows: isize, vis: *const i32, box_opt: Option<[isize; 4]>) {
        self.header.vis = vis;
        self.vcols = cols;
        self.vrows = rows;
        self.header.vbox = box_opt.unwrap_or([0, 0, cols - 1, rows - 1]);
    }

    #[inline(always)]
    pub fn visible(&self, x0: f32, y0: f32, x1: f32, y1: f32) -> bool {
        let v = self.header.vis;
        if v.is_null() {
            return true;
        }
        let vbox = self.header.vbox;
        if vbox[0] > vbox[2] || vbox[1] > vbox[3] {
            return false;
        }
        if !(x1 >= 0.0
            && y1 >= 0.0
            && x0 < ((self.vcols * 16) as f32)
            && y0 < ((self.vrows * 16) as f32)
            && x0.is_finite()
            && y0.is_finite()
            && x1.is_finite()
            && y1.is_finite())
        {
            return false;
        }
        let c0 = if x0 <= ((vbox[0] * 16) as f32) {
            vbox[0]
        } else if x0 >= (((vbox[2] + 1) * 16) as f32) {
            vbox[2] + 1
        } else {
            (x0 * 0.0625) as isize
        };
        let c1 = if x1 >= ((vbox[2] * 16) as f32) {
            vbox[2]
        } else if x1 < ((vbox[0] * 16) as f32) {
            vbox[0] - 1
        } else {
            (x1 * 0.0625) as isize
        };
        let r0 = if y0 <= ((vbox[1] * 16) as f32) {
            vbox[1]
        } else if y0 >= (((vbox[3] + 1) * 16) as f32) {
            vbox[3] + 1
        } else {
            (y0 * 0.0625) as isize
        };
        let r1 = if y1 >= ((vbox[3] * 16) as f32) {
            vbox[3]
        } else if y1 < ((vbox[1] * 16) as f32) {
            vbox[1] - 1
        } else {
            (y1 * 0.0625) as isize
        };
        if c0 > c1 || r0 > r1 {
            return false;
        }
        for r in r0..=r1 {
            let row = unsafe { v.add((r * self.vcols) as usize) };
            for c in c0..=c1 {
                if unsafe { *row.add(c as usize) } != 0 {
                    return true;
                }
            }
        }
        false
    }

    pub fn closed_polylines(&mut self, pts: &[P2], starts: &[i32]) {
        let has_vis = !self.header.vis.is_null();
        let nc = starts.len();
        for i in 0..nc {
            let r_lo = starts[i] as usize;
            let r_hi = if i + 1 < nc { starts[i + 1] as usize } else { pts.len() };
            if r_hi <= r_lo {
                continue;
            }
            let rc = r_hi - r_lo;
            if rc < 2 {
                continue;
            }
            if has_vis {
                let (lo, hi) = pts_bounds(&pts[r_lo..r_hi]);
                if !self.visible(lo.x, lo.y, hi.x, hi.y) {
                    continue;
                }
            }
            self.begin_contour();
            self.header.segs.reserve(rc);
            let mut out_count = self.header.segs.len();
            let dst = self.header.segs.as_mut_ptr();
            let first = pts[r_lo];
            let first_finite = first.is_finite();
            let mut prev = first;
            let mut prev_finite = first_finite;
            for &cur in &pts[(r_lo + 1)..r_hi] {
                let cur_finite = cur.is_finite();
                if prev_finite && cur_finite {
                    unsafe {
                        dst.add(out_count).write(Seg4::new(prev.x, prev.y, cur.x, cur.y));
                    }
                    out_count += 1;
                }
                prev = cur;
                prev_finite = cur_finite;
            }
            if prev_finite && first_finite {
                unsafe {
                    dst.add(out_count).write(Seg4::new(prev.x, prev.y, first.x, first.y));
                }
                out_count += 1;
            }
            self.header.segs.set_len(out_count);
        }
    }

    #[allow(clippy::too_many_arguments)]
    pub fn bin(
        &mut self,
        s: &mut StripScene,
        draw: i32,
        w: isize,
        h: isize,
        even_odd: bool,
        unbounded: bool,
        canvas: Option<&mut DirtyMask>,
        preserves_zero: bool,
        is_clear: bool,
    ) {
        if !self.prof && self.debug_tile.is_none() {
            self.bin0(s, draw, w, h, even_odd, unbounded, canvas, preserves_zero, is_clear);
            self.header.segs.clear();
            self.header.contours.clear();
            return;
        }
        let before = s.cmd_tile.len();
        let n = self.header.segs.len();
        let t0 = if self.prof { Some(Instant::now()) } else { None };
        self.bin0(s, draw, w, h, even_odd, unbounded, canvas, preserves_zero, is_clear);
        if let Some((tx, ty, tw)) = self.debug_tile
            && (tw as isize) == w
        {
            self.dump_debug_tile(s, draw, before, tx, ty, w, even_odd);
        }
        self.header.segs.clear();
        self.header.contours.clear();
        if let Some(t0) = t0 {
            let dt = t0.elapsed().as_secs_f64();
            self.stats[0] += 1.0;
            self.stats[1] += n as f64;
            self.stats[5] += (s.cmd_tile.len() - before) as f64;
            if unbounded {
                self.stats[4] += 1.0;
                self.stats[7] += dt;
            } else if self.last_tiles == 1 {
                self.stats[3] += 1.0;
                self.stats[8] += dt;
            } else {
                self.stats[9] += dt;
            }
            self.stats[2] += self.last_tiles as f64;
            self.stats[6] += dt;
            if !unbounded && self.last_tiles > 1 {
                let lt = self.last_tiles;
                let b = if lt <= 4 {
                    0
                } else if lt <= 16 {
                    1
                } else if lt <= 64 {
                    2
                } else if lt <= 1024 {
                    3
                } else {
                    4
                };
                self.hist[b * 3] += 1.0;
                self.hist[b * 3 + 1] += n as f64;
                self.hist[b * 3 + 2] += dt * 1000.0;
            }
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn dump_debug_tile(&self, s: &StripScene, draw: i32, before: usize, tx: i32, ty: i32, w: isize, even_odd: bool) {
        let target = ty * (((w + 15) >> 4) as i32) + tx;
        let segs_len = self.header.segs.len();
        for i in before..s.cmd_tile.len() {
            if (s.cmd_tile[i] & TILE_INDEX_MASK) != target {
                continue;
            }
            let c = s.cmds[i].0;
            println!(
                "  [tile] draw {} cmd pieces {}+{} cross {}+{} backdrop {} evenOdd {} segs {}",
                draw, c[1], c[2], c[3], c[4], c[5], even_odd, segs_len
            );
            if c[3] >= 0 {
                for j in 0..(c[4] as usize) {
                    let cr = s.cross[(c[3] as usize) + j];
                    println!("    cross y {} v {}", cr.x, cr.y);
                }
            }
            let pn = (c[2] as usize).min(40);
            for j in 0..pn {
                let p = s.pieces[(c[1] as usize) + j];
                println!("    piece {} {} -> {} {}", p.x0, p.y0, p.x1, p.y1);
            }
            let sn = segs_len.min(60);
            for k in 0..sn {
                let seg = self.header.segs[k];
                println!("    seg {} {} -> {} {}", seg.x0, seg.y0, seg.x1, seg.y1);
            }
        }
    }

    pub fn report(&mut self) -> String {
        let v = self.stats;
        self.stats = [0.0; 10];
        let h = self.hist;
        self.hist = [0.0; 15];
        let names = ["2-4", "5-16", "17-64", "65-1024", ">1024"];
        let hs: Vec<String> = (0..5)
            .map(|i| format!("{} tiles: {:.0} draws {:.0} segs {:.1} ms", names[i], h[i * 3], h[i * 3 + 1], h[i * 3 + 2]))
            .collect();
        format!(
            "{}\n  [prof] bin: {:.0} calls ({:.0} one-tile {:.1} ms, {:.0} unbounded {:.1} ms, rest {:.1} ms), {:.0} segments, {:.0} bbox tiles, {:.0} commands, total {:.1} ms",
            hs.join(" | "),
            v[0],
            v[3],
            v[8] * 1000.0,
            v[4],
            v[7] * 1000.0,
            v[9] * 1000.0,
            v[1],
            v[2],
            v[5],
            v[6] * 1000.0
        )
    }

    #[inline(always)]
    fn mask_tile(v: *const i32, tile: isize) -> i32 {
        if v.is_null() {
            return -1;
        }
        let val = unsafe { *v.add(tile as usize) };
        if val >= 2 { val - 2 } else { -1 }
    }

    #[allow(clippy::too_many_arguments)]
    pub fn emit_direct(
        &self,
        s: &mut StripScene,
        draw: i32,
        segs_ptr: *const Seg4,
        a: usize,
        n: usize,
        x0: f32,
        y0: f32,
        x1: f32,
        y1: f32,
        cols: isize,
        rows: isize,
        v: *const i32,
        mut canvas: Option<&mut DirtyMask>,
        preserves_zero: bool,
    ) -> bool {
        let base_dc0 = Self::tile_floor(x0, 0, cols);
        let base_dr0 = Self::tile_floor(y0, 0, rows);
        let mut dc0 = base_dc0;
        let mut dc1 = Self::tile_floor(x1, -1, cols - 1);
        let mut dr0 = base_dr0;
        let mut dr1 = Self::tile_floor(y1, -1, rows - 1);
        if !v.is_null() {
            dc0 = dc0.max(self.header.vbox[0]);
            dc1 = dc1.min(self.header.vbox[2]);
            dr0 = dr0.max(self.header.vbox[1]);
            dr1 = dr1.min(self.header.vbox[3]);
        }
        if dc0 > dc1 || dr0 > dr1 {
            return false;
        }
        let ox = (base_dc0 * 16) as f32;
        let oy = (base_dr0 * 16) as f32;
        let ps = s.pieces.len();
        let origin = ((base_dc0 as u32) | ((base_dr0 as u32) << 16)) as i32;
        let p = s.pieces.extend(n);
        let q = unsafe { segs_ptr.add(a) };
        let mut out_n = 0usize;
        for k in 0..n {
            let seg = unsafe { *q.add(k) };
            let vx0 = seg.x0 - ox;
            let vy0 = seg.y0 - oy;
            let vx1 = seg.x1 - ox;
            let vy1 = seg.y1 - oy;
            if vy0 != vy1 {
                p[out_n] = Seg4::new(vx0, vy0, vx1, vy1);
                out_n += 1;
            }
        }
        if out_n == 0 {
            s.pieces.set_len(ps);
            return false;
        }
        s.pieces.set_len(ps + out_n);
        let max_cmds = ((dr1 - dr0 + 1) * (dc1 - dc0 + 1)) as usize;
        let track_dirty = !preserves_zero && matches!(canvas.as_deref(), Some(c) if c.all == 0);
        if track_dirty && let Some(ref mut c) = canvas {
            c.ensure_bits();
        }
        let n32 = out_n as i32;
        let ps32 = ps as i32;
        if max_cmds == 1 {
            let t = dr0 * cols + dc0;
            let mt = if !v.is_null() {
                let val = unsafe { *v.add(t as usize) };
                if val == 0 {
                    s.pieces.set_len(ps);
                    return false;
                }
                if val >= 2 { val - 2 } else { -1 }
            } else {
                -1
            };
            if preserves_zero
                && let Some(ref c) = canvas
                && !c.is_tile_dirty(t as usize)
            {
                s.pieces.set_len(ps);
                return false;
            }
            let tx = (dc0 * 16) as f32;
            let ty = (dr0 * 16) as f32;
            s.cmds
                .push(Cmd8::new(draw, ps32, n32, -1, origin, 0, pixel_box(x0 - tx, y0 - ty, x1 - tx, y1 - ty), mt));
            s.cmd_tile.push(t as i32);
            if track_dirty && let Some(ref mut c) = canvas {
                let tu = t as usize;
                let wi = tu >> 6;
                let mask = 1_u64 << (tu & 63);
                if (c.bits[wi] & mask) == 0 {
                    c.bits[wi] |= mask;
                    c.count += 1;
                }
            }
            return true;
        }
        s.cmds.reserve(max_cmds);
        s.cmd_tile.reserve(max_cmds);
        let mut cmd_idx = s.cmds.len();
        let cm = s.cmds.as_mut_ptr();
        let ct = s.cmd_tile.as_mut_ptr();
        if v.is_null() && !preserves_zero {
            if track_dirty && let Some(ref mut c_dirty) = canvas {
                let dp = c_dirty.bits.as_mut_ptr();
                for r in dr0..=dr1 {
                    let ty = (r * 16) as f32;
                    let row_base = r * cols;
                    let by0 = y0 - ty;
                    let by1 = y1 - ty;
                    for c in dc0..=dc1 {
                        let t = row_base + c;
                        let tx = (c * 16) as f32;
                        unsafe {
                            cm.add(cmd_idx)
                                .write(Cmd8::new(draw, ps32, n32, -1, origin, 0, pixel_box(x0 - tx, by0, x1 - tx, by1), -1));
                            ct.add(cmd_idx).write(t as i32);
                        }
                        cmd_idx += 1;
                        let tu = t as usize;
                        let wi = tu >> 6;
                        let mask = 1_u64 << (tu & 63);
                        unsafe {
                            let word = dp.add(wi);
                            if (*word & mask) == 0 {
                                *word |= mask;
                                c_dirty.count += 1;
                            }
                        }
                    }
                }
            } else {
                for r in dr0..=dr1 {
                    let ty = (r * 16) as f32;
                    let row_base = r * cols;
                    let by0 = y0 - ty;
                    let by1 = y1 - ty;
                    for c in dc0..=dc1 {
                        let tx = (c * 16) as f32;
                        unsafe {
                            cm.add(cmd_idx)
                                .write(Cmd8::new(draw, ps32, n32, -1, origin, 0, pixel_box(x0 - tx, by0, x1 - tx, by1), -1));
                            ct.add(cmd_idx).write((row_base + c) as i32);
                        }
                        cmd_idx += 1;
                    }
                }
            }
            s.cmds.set_len(cmd_idx);
            s.cmd_tile.set_len(cmd_idx);
            return true;
        }
        let mut any = false;
        for r in dr0..=dr1 {
            let ty = (r * 16) as f32;
            let row_base = r * cols;
            let by0 = y0 - ty;
            let by1 = y1 - ty;
            for c in dc0..=dc1 {
                let t = row_base + c;
                let mt = if !v.is_null() {
                    let val = unsafe { *v.add(t as usize) };
                    if val == 0 {
                        continue;
                    }
                    if val >= 2 { val - 2 } else { -1 }
                } else {
                    -1
                };
                if preserves_zero
                    && let Some(ref c_dirty) = canvas
                    && !c_dirty.is_tile_dirty(t as usize)
                {
                    continue;
                }
                let tx = (c * 16) as f32;
                unsafe {
                    cm.add(cmd_idx)
                        .write(Cmd8::new(draw, ps32, n32, -1, origin, 0, pixel_box(x0 - tx, by0, x1 - tx, by1), mt));
                    ct.add(cmd_idx).write(t as i32);
                }
                cmd_idx += 1;
                if track_dirty && let Some(ref mut c_dirty) = canvas {
                    let tu = t as usize;
                    let wi = tu >> 6;
                    let mask = 1_u64 << (tu & 63);
                    if (c_dirty.bits[wi] & mask) == 0 {
                        c_dirty.bits[wi] |= mask;
                        c_dirty.count += 1;
                    }
                }
                any = true;
            }
        }
        s.cmds.set_len(cmd_idx);
        s.cmd_tile.set_len(cmd_idx);
        if !any {
            s.pieces.set_len(ps);
        }
        any
    }

    #[allow(clippy::too_many_arguments)]
    fn finish_unbounded(
        &self,
        s: &mut StripScene,
        draw: i32,
        cols: isize,
        rows: isize,
        tc0: isize,
        tc1: isize,
        tr0: isize,
        tr1: isize,
        tbw: isize,
        t_buf: *const u8,
        v: *const i32,
        canvas: Option<&mut DirtyMask>,
    ) {
        if let Some(c_dirty) = canvas {
            if c_dirty.all != 0 {
                c_dirty.ensure_bits();
            }
            if c_dirty.count > 0 {
                let words = c_dirty.bits.len();
                let bits = c_dirty.bits.as_mut_ptr();
                for wi in 0..words {
                    let mut w = unsafe { *bits.add(wi) };
                    while w != 0 {
                        let bit = w.trailing_zeros() as usize;
                        w &= w - 1;
                        let t = ((wi << 6) | bit) as isize;
                        let tr = t / cols;
                        let tc = t - tr * cols;
                        if tc >= tc0 && tc <= tc1 && tr >= tr0 && tr <= tr1 && unsafe { *t_buf.add(((tr - tr0) * tbw + (tc - tc0)) as usize) } != 0 {
                            continue;
                        }
                        if !v.is_null() && unsafe { *v.add(t as usize) } == 0 {
                            continue;
                        }
                        let mt = Self::mask_tile(v, t);
                        s.cmds.push(Cmd8::new(draw, 0, 0, 0, 0, 0, FULL_TILE, mt));
                        s.cmd_tile.push(t as i32);
                        if mt < 0 {
                            unsafe {
                                *bits.add(wi) &= !(1_u64 << bit);
                            }
                            c_dirty.count -= 1;
                        }
                    }
                }
            }
        } else {
            let r_lo = if !v.is_null() { self.header.vbox[1] } else { 0 };
            let r_hi = if !v.is_null() { self.header.vbox[3] } else { rows - 1 };
            let c_lo = if !v.is_null() { self.header.vbox[0] } else { 0 };
            let c_hi = if !v.is_null() { self.header.vbox[2] } else { cols - 1 };
            if c_lo <= c_hi && r_lo <= r_hi {
                for r in r_lo..=r_hi {
                    let row_base = r * cols;
                    for c in c_lo..=c_hi {
                        if c >= tc0 && c <= tc1 && r >= tr0 && r <= tr1 && unsafe { *t_buf.add(((r - tr0) * tbw + (c - tc0)) as usize) } != 0 {
                            continue;
                        }
                        let t = row_base + c;
                        if !v.is_null() && unsafe { *v.add(t as usize) } == 0 {
                            continue;
                        }
                        let mt = Self::mask_tile(v, t);
                        s.cmds.push(Cmd8::new(draw, 0, 0, 0, 0, 0, FULL_TILE, mt));
                        s.cmd_tile.push(t as i32);
                    }
                }
            }
        }
    }

    #[allow(clippy::too_many_arguments)]
    #[inline(always)]
    fn emit_command_general(
        s: &mut StripScene,
        draw: i32,
        tile: isize,
        ps: usize,
        pn: usize,
        cs: usize,
        cn: usize,
        back: i32,
        box_val: i32,
        cols: isize,
        tc0: isize,
        tc1: isize,
        tr0: isize,
        tr1: isize,
        tbw: isize,
        t_buf: *mut u8,
        v: *const i32,
        canvas: Option<&mut DirtyMask>,
        even_odd: bool,
        unbounded: bool,
        preserves_zero: bool,
        is_clear: bool,
    ) {
        let mt = if !v.is_null() {
            let val = unsafe { *v.add(tile as usize) };
            if val == 0 {
                return;
            }
            if val >= 2 { val - 2 } else { -1 }
        } else {
            -1
        };
        if preserves_zero
            && let Some(ref c_dirty) = canvas
            && !c_dirty.is_tile_dirty(tile as usize)
        {
            return;
        }
        let eff_box = if unbounded { FULL_TILE } else { box_val };
        s.cmds.push(Cmd8::new(draw, ps as i32, pn as i32, cs as i32, cn as i32, back, eff_box, mt));
        let is_solid = pn == 0 && cn == 0 && eff_box == FULL_TILE && mt < 0;
        if is_solid {
            let rule = s.opaque_draw[draw as usize];
            if rule != 0 && if rule == 2 { (back & 1) != 0 } else { back != 0 } {
                s.cmd_tile.push((tile as i32) | SOLID_TILE_FLAG | OPAQUE_KILL_FLAG);
                s.scalars.any_opaque_kill = 1;
            } else {
                s.cmd_tile.push((tile as i32) | SOLID_TILE_FLAG);
            }
        } else {
            s.cmd_tile.push(tile as i32);
        }
        if unbounded {
            let tr = tile / cols;
            let tc = tile - tr * cols;
            if tc >= tc0 && tc <= tc1 && tr >= tr0 && tr <= tr1 {
                unsafe {
                    *t_buf.add(((tr - tr0) * tbw + (tc - tc0)) as usize) = 1;
                }
            }
        }
        if let Some(c_dirty) = canvas {
            if !preserves_zero {
                let non_zero_back = if even_odd { (back & 1) != 0 } else { back != 0 };
                if pn > 0 || cn > 0 || non_zero_back {
                    c_dirty.mark_tile_dirty(tile as usize);
                }
            } else if is_clear && pn == 0 && cn == 0 && back != 0 && mt < 0 {
                c_dirty.mark_tile_clean(tile as usize);
            }
        }
    }

    #[allow(clippy::too_many_arguments)]
    pub fn bin_rect(
        &mut self,
        s: &mut StripScene,
        draw: i32,
        x0: f32,
        y0: f32,
        x1: f32,
        y1: f32,
        w: isize,
        h: isize,
        mut canvas: Option<&mut DirtyMask>,
        preserves_zero: bool,
        is_clear: bool,
    ) {
        let rx0 = if x0 < x1 { x0 } else { x1 };
        let rx1 = if x0 > x1 { x0 } else { x1 };
        let ry0 = if y0 < y1 { y0 } else { y1 };
        let ry1 = if y0 > y1 { y0 } else { y1 };
        if !(rx0 < rx1 && ry0 < ry1 && rx0.is_finite() && rx1.is_finite() && ry0.is_finite() && ry1.is_finite()) {
            return;
        }
        if !(rx1 > 0.0 && ry1 > 0.0 && rx0 < (w as f32) && ry0 < (h as f32)) {
            return;
        }
        let v = self.header.vis;
        if !v.is_null() && (self.header.vbox[0] > self.header.vbox[2] || self.header.vbox[1] > self.header.vbox[3]) {
            return;
        }
        let cols = (w + 15) >> 4;
        let rows = (h + 15) >> 4;
        let raw_c0 = Self::tile_floor(rx0, 0, cols - 1);
        let raw_c1 = Self::tile_floor(rx1, 0, cols - 1);
        let raw_r0 = Self::tile_floor(ry0, 0, rows - 1);
        let raw_r1 = Self::tile_floor(ry1, 0, rows - 1);
        let raw_nt = (raw_c1 - raw_c0 + 1) * (raw_r1 - raw_r0 + 1);
        if raw_nt <= self.direct_tiles && 4 * raw_nt <= self.direct_work && cols < 65536 && rows < 65536 {
            let base_dc0 = Self::tile_floor(rx0, 0, cols);
            let base_dr0 = Self::tile_floor(ry0, 0, rows);
            let mut dc0 = base_dc0;
            let mut dc1 = Self::tile_floor(rx1, -1, cols - 1);
            let mut dr0 = base_dr0;
            let mut dr1 = Self::tile_floor(ry1, -1, rows - 1);
            if !v.is_null() {
                dc0 = dc0.max(self.header.vbox[0]);
                dc1 = dc1.min(self.header.vbox[2]);
                dr0 = dr0.max(self.header.vbox[1]);
                dr1 = dr1.min(self.header.vbox[3]);
            }
            if dc0 > dc1 || dr0 > dr1 {
                return;
            }
            let ox = (base_dc0 * 16) as f32;
            let oy = (base_dr0 * 16) as f32;
            let ps = s.pieces.len();
            let origin = ((base_dc0 as u32) | ((base_dr0 as u32) << 16)) as i32;
            let p = s.pieces.extend(2);
            let lx0 = rx0 - ox;
            let ly0 = ry0 - oy;
            let lx1 = rx1 - ox;
            let ly1 = ry1 - oy;
            p[0] = Seg4::new(lx1, ly0, lx1, ly1);
            p[1] = Seg4::new(lx0, ly1, lx0, ly0);
            let max_cmds = ((dr1 - dr0 + 1) * (dc1 - dc0 + 1)) as usize;
            let track_dirty = !preserves_zero && matches!(canvas.as_deref(), Some(c) if c.all == 0);
            if track_dirty && let Some(ref mut c) = canvas {
                c.ensure_bits();
            }
            s.cmds.reserve(max_cmds);
            s.cmd_tile.reserve(max_cmds);
            let mut cmd_idx = s.cmds.len();
            let cm = s.cmds.as_mut_ptr();
            let ct = s.cmd_tile.as_mut_ptr();
            let ps32 = ps as i32;
            let mut any = false;
            for r in dr0..=dr1 {
                let ty = (r * 16) as f32;
                let row_base = r * cols;
                let by0 = ry0 - ty;
                let by1 = ry1 - ty;
                for c in dc0..=dc1 {
                    let t = row_base + c;
                    let mt = if !v.is_null() {
                        let val = unsafe { *v.add(t as usize) };
                        if val == 0 {
                            continue;
                        }
                        if val >= 2 { val - 2 } else { -1 }
                    } else {
                        -1
                    };
                    if preserves_zero
                        && let Some(ref c_dirty) = canvas
                        && !c_dirty.is_tile_dirty(t as usize)
                    {
                        continue;
                    }
                    let tx = (c * 16) as f32;
                    unsafe {
                        cm.add(cmd_idx)
                            .write(Cmd8::new(draw, ps32, 2, -1, origin, 0, pixel_box(rx0 - tx, by0, rx1 - tx, by1), mt));
                        ct.add(cmd_idx).write(t as i32);
                    }
                    cmd_idx += 1;
                    if track_dirty && let Some(ref mut c_dirty) = canvas {
                        let tu = t as usize;
                        let wi = tu >> 6;
                        let mask = 1_u64 << (tu & 63);
                        if (c_dirty.bits[wi] & mask) == 0 {
                            c_dirty.bits[wi] |= mask;
                            c_dirty.count += 1;
                        }
                    }
                    any = true;
                }
            }
            s.cmds.set_len(cmd_idx);
            s.cmd_tile.set_len(cmd_idx);
            if !any {
                s.pieces.set_len(ps);
            }
            return;
        }
        let mut c0 = raw_c0;
        let mut c1 = raw_c1.min(Self::tile_ceil(rx1, 0, cols) - 1);
        let mut r0 = raw_r0;
        let mut r1 = raw_r1.min(Self::tile_ceil(ry1, 0, rows) - 1);
        if !v.is_null() {
            c0 = c0.max(self.header.vbox[0]);
            c1 = c1.min(self.header.vbox[2]);
            r0 = r0.max(self.header.vbox[1]);
            r1 = r1.min(self.header.vbox[3]);
        }
        if c0 > c1 || r0 > r1 {
            return;
        }
        let bw = c1 - c0 + 1;
        let bh = r1 - r0 + 1;
        let nt = (bw * bh) as usize;
        let ic0 = c0.max(Self::tile_ceil(rx0, 0, cols));
        let ic1 = c1.min(Self::tile_floor(rx1, -1, cols) - 1);
        let ir0 = r0.max(Self::tile_ceil(ry0, 0, rows));
        let ir1 = r1.min(Self::tile_floor(ry1, -1, rows) - 1);
        if !preserves_zero
            && v.is_null()
            && c0 == 0
            && c1 == cols - 1
            && r0 == 0
            && r1 == rows - 1
            && let Some(ref mut c_dirty) = canvas
            && c_dirty.all == 0
        {
            c_dirty.mark_all_dirty();
        }
        let track_dirty = !preserves_zero && matches!(canvas.as_deref(), Some(c) if c.all == 0);
        if track_dirty && let Some(ref mut c_dirty) = canvas {
            c_dirty.ensure_bits();
        }
        s.cmds.reserve(nt);
        s.cmd_tile.reserve(nt);
        s.pieces.reserve(nt * 2);
        s.cross.reserve(nt * 2);
        let solid_cmd = Cmd8::new(draw, 0, 0, 0, 0, -1, FULL_TILE, -1);
        let is_opaque_draw = s.opaque_draw[draw as usize] != 0;
        let solid_flag = if is_opaque_draw {
            SOLID_TILE_FLAG | OPAQUE_KILL_FLAG
        } else {
            SOLID_TILE_FLAG
        };
        let mut emitted_opaque_kill = false;
        for r in r0..=r1 {
            let ty = (r * 16) as f32;
            let ty1 = ty + 16.0;
            let ya = 0.0_f32.max(ry0 - ty);
            let yb = 16.0_f32.min(ry1 - ty);
            if yb <= ya {
                continue;
            }
            let row_full = r >= ir0 && r <= ir1;
            let y_b = ty + EPS;
            let row_back: i32 = if ry0 <= y_b && ry1 > y_b { -1 } else { 0 };
            let top_cross = ry0 > y_b && ry0 <= ty1 + EPS;
            let bot_cross = ry1 > y_b && ry1 <= ty1 + EPS;
            let row_base = r * cols;
            if row_full && !preserves_zero && ic0 <= ic1 {
                if c0 < ic0 {
                    for c in c0..ic0 {
                        emit_rect_boundary_tile(
                            s,
                            draw,
                            row_base + c,
                            (c * 16) as f32,
                            rx0,
                            rx1,
                            ry0,
                            ry1,
                            ty,
                            ya,
                            yb,
                            row_back,
                            top_cross,
                            bot_cross,
                            v,
                            canvas.as_deref_mut(),
                            track_dirty,
                            false,
                            false,
                            solid_flag,
                            is_opaque_draw,
                        );
                    }
                }
                let mut cmd_idx = s.cmds.len();
                let cm = s.cmds.as_mut_ptr();
                let ct = s.cmd_tile.as_mut_ptr();
                if !v.is_null() {
                    if track_dirty && let Some(ref mut c_dirty) = canvas {
                        let dp = c_dirty.bits.as_mut_ptr();
                        for c in ic0..=ic1 {
                            let tile = row_base + c;
                            let val = unsafe { *v.add(tile as usize) };
                            if val == 0 {
                                continue;
                            }
                            let mt = if val >= 2 { val - 2 } else { -1 };
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(draw, 0, 0, 0, 0, -1, FULL_TILE, mt));
                                if mt < 0 {
                                    ct.add(cmd_idx).write((tile as i32) | solid_flag);
                                    if is_opaque_draw {
                                        emitted_opaque_kill = true;
                                    }
                                } else {
                                    ct.add(cmd_idx).write(tile as i32);
                                }
                            }
                            cmd_idx += 1;
                            let tu = tile as usize;
                            let wi = tu >> 6;
                            let mask = 1_u64 << (tu & 63);
                            unsafe {
                                let word = dp.add(wi);
                                if (*word & mask) == 0 {
                                    *word |= mask;
                                    c_dirty.count += 1;
                                }
                            }
                        }
                    } else {
                        for c in ic0..=ic1 {
                            let tile = row_base + c;
                            let val = unsafe { *v.add(tile as usize) };
                            if val == 0 {
                                continue;
                            }
                            let mt = if val >= 2 { val - 2 } else { -1 };
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(draw, 0, 0, 0, 0, -1, FULL_TILE, mt));
                                if mt < 0 {
                                    ct.add(cmd_idx).write((tile as i32) | solid_flag);
                                    if is_opaque_draw {
                                        emitted_opaque_kill = true;
                                    }
                                } else {
                                    ct.add(cmd_idx).write(tile as i32);
                                }
                            }
                            cmd_idx += 1;
                        }
                    }
                } else if track_dirty && let Some(ref mut c_dirty) = canvas {
                    let dp = c_dirty.bits.as_mut_ptr();
                    for c in ic0..=ic1 {
                        let tile = row_base + c;
                        unsafe {
                            cm.add(cmd_idx).write(solid_cmd);
                            ct.add(cmd_idx).write((tile as i32) | solid_flag);
                        }
                        cmd_idx += 1;
                        let tu = tile as usize;
                        let wi = tu >> 6;
                        let mask = 1_u64 << (tu & 63);
                        unsafe {
                            let word = dp.add(wi);
                            if (*word & mask) == 0 {
                                *word |= mask;
                                c_dirty.count += 1;
                            }
                        }
                    }
                    if is_opaque_draw {
                        emitted_opaque_kill = true;
                    }
                } else {
                    for c in ic0..=ic1 {
                        unsafe {
                            cm.add(cmd_idx).write(solid_cmd);
                            ct.add(cmd_idx).write(((row_base + c) as i32) | solid_flag);
                        }
                        cmd_idx += 1;
                    }
                    if is_opaque_draw {
                        emitted_opaque_kill = true;
                    }
                }
                s.cmds.set_len(cmd_idx);
                s.cmd_tile.set_len(cmd_idx);
                if ic1 < c1 {
                    for c in (ic1 + 1)..=c1 {
                        emit_rect_boundary_tile(
                            s,
                            draw,
                            row_base + c,
                            (c * 16) as f32,
                            rx0,
                            rx1,
                            ry0,
                            ry1,
                            ty,
                            ya,
                            yb,
                            row_back,
                            top_cross,
                            bot_cross,
                            v,
                            canvas.as_deref_mut(),
                            track_dirty,
                            false,
                            false,
                            solid_flag,
                            is_opaque_draw,
                        );
                    }
                }
                continue;
            }
            for c in c0..=c1 {
                let tile = row_base + c;
                if row_full && c >= ic0 && c <= ic1 {
                    let mt = if !v.is_null() {
                        let val = unsafe { *v.add(tile as usize) };
                        if val == 0 {
                            continue;
                        }
                        if val >= 2 { val - 2 } else { -1 }
                    } else {
                        -1
                    };
                    if preserves_zero
                        && let Some(ref c_dirty) = canvas
                        && !c_dirty.is_tile_dirty(tile as usize)
                    {
                        continue;
                    }
                    let cmd_idx = s.cmds.len();
                    unsafe {
                        s.cmds.as_mut_ptr().add(cmd_idx).write(Cmd8::new(draw, 0, 0, 0, 0, -1, FULL_TILE, mt));
                        if mt < 0 {
                            s.cmd_tile.as_mut_ptr().add(cmd_idx).write((tile as i32) | solid_flag);
                            if is_opaque_draw {
                                emitted_opaque_kill = true;
                            }
                        } else {
                            s.cmd_tile.as_mut_ptr().add(cmd_idx).write(tile as i32);
                        }
                    }
                    s.cmds.set_len(cmd_idx + 1);
                    s.cmd_tile.set_len(cmd_idx + 1);
                    if track_dirty && let Some(ref mut c_dirty) = canvas {
                        let tu = tile as usize;
                        let wi = tu >> 6;
                        let mask = 1_u64 << (tu & 63);
                        if (c_dirty.bits[wi] & mask) == 0 {
                            c_dirty.bits[wi] |= mask;
                            c_dirty.count += 1;
                        }
                    } else if preserves_zero
                        && is_clear
                        && mt < 0
                        && let Some(ref mut c_dirty) = canvas
                    {
                        c_dirty.mark_tile_clean(tile as usize);
                    }
                } else {
                    emit_rect_boundary_tile(
                        s,
                        draw,
                        tile,
                        (c * 16) as f32,
                        rx0,
                        rx1,
                        ry0,
                        ry1,
                        ty,
                        ya,
                        yb,
                        row_back,
                        top_cross,
                        bot_cross,
                        v,
                        canvas.as_deref_mut(),
                        track_dirty,
                        preserves_zero,
                        is_clear,
                        solid_flag,
                        is_opaque_draw,
                    );
                }
            }
        }
        if emitted_opaque_kill {
            s.scalars.any_opaque_kill = 1;
        }
    }

    #[allow(clippy::too_many_arguments)]
    fn bin0(
        &mut self,
        s: &mut StripScene,
        draw: i32,
        w: isize,
        h: isize,
        even_odd: bool,
        unbounded: bool,
        mut canvas: Option<&mut DirtyMask>,
        preserves_zero: bool,
        is_clear: bool,
    ) {
        self.last_tiles = 0;
        let cols = (w + 15) >> 4;
        let rows = (h + 15) >> 4;
        let mut nseg = self.header.segs.len();
        let v = self.header.vis;
        if !v.is_null() && (self.header.vbox[0] > self.header.vbox[2] || self.header.vbox[1] > self.header.vbox[3]) {
            return;
        }
        let (mut min_x, mut min_y, mut max_x, mut max_y) = seg_bounds(&self.header.segs, 0, nseg);
        if !(nseg > 0
            && max_x >= 0.0
            && max_y >= 0.0
            && min_x < (w as f32)
            && min_y < (h as f32)
            && min_x.is_finite()
            && max_x.is_finite()
            && min_y.is_finite()
            && max_y.is_finite())
        {
            if unbounded {
                self.finish_unbounded(s, draw, cols, rows, 0, -1, 0, -1, 0, self.touched.as_ptr(), v, canvas);
            }
            return;
        }
        let mut c0 = Self::tile_floor(min_x, 0, cols - 1);
        let mut c1 = Self::tile_floor(max_x, 0, cols - 1);
        let mut r0 = Self::tile_floor(min_y, 0, rows - 1);
        let mut r1 = Self::tile_floor(max_y, 0, rows - 1);
        let raw_nt = (c1 - c0 + 1) * (r1 - r0 + 1);
        if !v.is_null() {
            c0 = c0.max(self.header.vbox[0]);
            c1 = c1.min(self.header.vbox[2]);
            r0 = r0.max(self.header.vbox[1]);
            r1 = r1.min(self.header.vbox[3]);
            if c0 > c1 || r0 > r1 {
                if unbounded {
                    self.finish_unbounded(s, draw, cols, rows, 0, -1, 0, -1, 0, self.touched.as_ptr(), v, canvas);
                }
                return;
            }
        }
        let mut bw = c1 - c0 + 1;
        let mut bh = r1 - r0 + 1;
        let mut nt = bw * bh;
        self.last_tiles = nt;
        if !unbounded && raw_nt <= self.direct_tiles && (nseg as isize) * raw_nt <= self.direct_work && cols < 65536 && rows < 65536 {
            let seg_ptr = self.header.segs.as_ptr();
            let _ = self.emit_direct(s, draw, seg_ptr, 0, nseg, min_x, min_y, max_x, max_y, cols, rows, v, canvas, preserves_zero);
            return;
        }
        if !unbounded && self.header.contours.len() > 1 && cols < 65536 && rows < 65536 {
            let nc = self.header.contours.len();
            let mut kept = 0usize;
            let mut split = false;
            let mut k_min_x = f32::INFINITY;
            let mut k_min_y = f32::INFINITY;
            let mut k_max_x = f32::NEG_INFINITY;
            let mut k_max_y = f32::NEG_INFINITY;
            for k in 0..nc {
                let a = self.header.contours[k] as usize;
                let b = if k + 1 < nc { self.header.contours[k + 1] as usize } else { nseg };
                if b <= a {
                    continue;
                }
                let (x0, y0, x1, y1) = seg_bounds(&self.header.segs, a, b);
                let ct0 = Self::tile_floor(x0, -1_000_000, 1_000_000);
                let ct1 = Self::tile_floor(x1, -1_000_000, 1_000_000);
                let rt0 = Self::tile_floor(y0, -1_000_000, 1_000_000);
                let rt1 = Self::tile_floor(y1, -1_000_000, 1_000_000);
                let tiles = (ct1 - ct0 + 1) * (rt1 - rt0 + 1);
                if tiles <= self.direct_tiles && ((b - a) as isize) * tiles <= self.direct_work {
                    if x1 >= 0.0 && y1 >= 0.0 && x0 < (w as f32) && y0 < (h as f32) {
                        let seg_ptr = self.header.segs.as_ptr();
                        let _ = self.emit_direct(s, draw, seg_ptr, a, b - a, x0, y0, x1, y1, cols, rows, v, canvas.as_deref_mut(), preserves_zero);
                    }
                    split = true;
                } else {
                    if kept != a {
                        self.header.segs.copy_within(a..b, kept);
                    }
                    kept += b - a;
                    if x0 < k_min_x {
                        k_min_x = x0;
                    }
                    if y0 < k_min_y {
                        k_min_y = y0;
                    }
                    if x1 > k_max_x {
                        k_max_x = x1;
                    }
                    if y1 > k_max_y {
                        k_max_y = y1;
                    }
                }
            }
            if split {
                s.draws[(draw as usize) * 32 + 31] = 1.0;
                s.opaque_draw[draw as usize] = 0;
                self.header.segs.set_len(kept);
                nseg = kept;
                if nseg == 0 {
                    return;
                }
                min_x = k_min_x;
                min_y = k_min_y;
                max_x = k_max_x;
                max_y = k_max_y;
                if !(max_x >= 0.0
                    && max_y >= 0.0
                    && min_x < (w as f32)
                    && min_y < (h as f32)
                    && min_x.is_finite()
                    && max_x.is_finite()
                    && min_y.is_finite()
                    && max_y.is_finite())
                {
                    return;
                }
                c0 = Self::tile_floor(min_x, 0, cols - 1);
                c1 = Self::tile_floor(max_x, 0, cols - 1);
                r0 = Self::tile_floor(min_y, 0, rows - 1);
                r1 = Self::tile_floor(max_y, 0, rows - 1);
                if !v.is_null() {
                    c0 = c0.max(self.header.vbox[0]);
                    c1 = c1.min(self.header.vbox[2]);
                    r0 = r0.max(self.header.vbox[1]);
                    r1 = r1.min(self.header.vbox[3]);
                    if c0 > c1 || r0 > r1 {
                        return;
                    }
                }
                bw = c1 - c0 + 1;
                bh = r1 - r0 + 1;
                nt = bw * bh;
            }
        }
        let mut tc0 = 0isize;
        let mut tc1 = -1isize;
        let mut tr0 = 0isize;
        let mut tr1 = -1isize;
        let mut tbw = 0isize;
        if unbounded {
            tc0 = c0;
            tc1 = c1;
            tr0 = r0;
            tr1 = r1;
            tbw = bw;
            self.touched.zeroed(nt as usize);
        }
        let t_buf = self.touched.as_mut_ptr();
        let stride_d = bw + 1;
        let d_slice = self.delta.zeroed((bh * stride_d) as usize);
        let d_ptr = d_slice.as_mut_ptr();
        self.pk.clear();
        self.pv.clear();
        self.ck.clear();
        self.cv.clear();
        self.pk.reserve(nseg);
        self.pv.reserve(nseg);
        let lo_x = (c0 - 1) as f32;
        let lo_y = (r0 - 1) as f32;
        let hi_x = (c1 + 1) as f32;
        let hi_y = (r1 + 1) as f32;
        let segs_ptr = self.header.segs.as_ptr();
        for k in 0..nseg {
            let seg = unsafe { *segs_ptr.add(k) };
            let x0 = seg.x0;
            let y0 = seg.y0;
            let x1 = seg.x1;
            let y1 = seg.y1;
            let dx = x1 - x0;
            let dy = y1 - y0;
            if (dx == 0.0 && dy == 0.0) || !dx.is_finite() || !dy.is_finite() {
                continue;
            }
            let xlo = if x0 < x1 { x0 } else { x1 };
            let xhi = if x0 > x1 { x0 } else { x1 };
            let ylo = if y0 < y1 { y0 } else { y1 };
            let yhi = if y0 > y1 { y0 } else { y1 };
            let tx0 = (xlo * 0.0625).floor().max(lo_x).min(hi_x) as isize;
            let ty0 = (ylo * 0.0625).floor().max(lo_y).min(hi_y) as isize;
            let tx1 = (xhi * 0.0625).floor().max(lo_x).min(hi_x) as isize;
            let ty1 = (yhi * 0.0625).floor().max(lo_y).min(hi_y) as isize;
            if tx0 == tx1 && ty0 == ty1 {
                if dy == 0.0 {
                    continue;
                }
                let by0 = (ty0 * 16) as f32;
                let y_b = by0 + EPS;
                if ylo > y_b || yhi <= y_b {
                    if tx0 >= c0 && tx0 <= c1 && ty0 >= r0 && ty0 <= r1 && (v.is_null() || unsafe { *v.add((ty0 * cols + tx0) as usize) } != 0) {
                        let cx0 = (tx0 * 16) as f32;
                        self.pk.push(((ty0 - r0) * bw + (tx0 - c0)) as i32);
                        self.pv.push(Seg4::new(x0 - cx0, y0 - by0, x0 + dx - cx0, y0 + dy - by0));
                    }
                    continue;
                }
                if ty0 >= r0 && ty0 <= r1 {
                    let x = x0 + (y_b - y0) * dx / dy;
                    if x.is_finite() {
                        let col = Self::tile_floor(x, c0 - 3, c1 + 2) + 1;
                        let cc = col.max(c0) - c0;
                        if cc < bw {
                            unsafe {
                                *d_ptr.add(((ty0 - r0) * stride_d + cc) as usize) += if dy > 0.0 { 1 } else { -1 };
                            }
                        }
                    }
                    if tx0 >= c0 && tx0 <= c1 && (v.is_null() || unsafe { *v.add((ty0 * cols + tx0) as usize) } != 0) {
                        let cx0 = (tx0 * 16) as f32;
                        self.pk.push(((ty0 - r0) * bw + (tx0 - c0)) as i32);
                        self.pv.push(Seg4::new(x0 - cx0, y0 - by0, x0 + dx - cx0, y0 + dy - by0));
                    }
                }
                continue;
            }
            segment(
                x0,
                y0,
                dx,
                dy,
                xlo,
                xhi,
                ylo,
                yhi,
                tx0,
                ty0,
                tx1,
                ty1,
                c0,
                c1,
                r0,
                r1,
                bw,
                cols,
                d_ptr,
                v,
                &mut self.pk,
                &mut self.pv,
                &mut self.ck,
                &mut self.cv,
            );
        }
        let np = self.pk.len();
        let nc = self.ck.len();
        if nt == 1 {
            let back = unsafe { *d_ptr };
            let tile = r0 * cols + c0;
            if np > 0 || nc > 0 {
                let ps = s.pieces.len();
                let cs = s.cross.len();
                let tx = (c0 * 16) as f32;
                let ty = (r0 * 16) as f32;
                s.pieces.append(&self.pv);
                s.cross.append(&self.cv);
                Self::emit_command_general(
                    s,
                    draw,
                    tile,
                    ps,
                    np,
                    cs,
                    nc,
                    back,
                    if back == 0 && nc == 0 {
                        pixel_box(min_x - tx, min_y - ty, max_x - tx, max_y - ty)
                    } else {
                        FULL_TILE
                    },
                    cols,
                    tc0,
                    tc1,
                    tr0,
                    tr1,
                    tbw,
                    t_buf,
                    v,
                    canvas.as_deref_mut(),
                    even_odd,
                    unbounded,
                    preserves_zero,
                    is_clear,
                );
            } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                Self::emit_command_general(
                    s,
                    draw,
                    tile,
                    0,
                    0,
                    0,
                    0,
                    back,
                    FULL_TILE,
                    cols,
                    tc0,
                    tc1,
                    tr0,
                    tr1,
                    tbw,
                    t_buf,
                    v,
                    canvas.as_deref_mut(),
                    even_odd,
                    unbounded,
                    preserves_zero,
                    is_clear,
                );
            }
            if unbounded {
                self.finish_unbounded(s, draw, cols, rows, tc0, tc1, tr0, tr1, tbw, t_buf, v, canvas);
            }
            return;
        }
        let pk_ptr = self.pk.as_ptr();
        let ck_ptr = self.ck.as_ptr();
        let pv_ptr = self.pv.as_ptr();
        let cv_ptr = self.cv.as_ptr();
        if nt <= 16 && (nt as usize) * (np + nc) <= 256 {
            s.pieces.reserve(np);
            s.cross.reserve(nc);
            s.cmds.reserve(nt as usize);
            s.cmd_tile.reserve(nt as usize);
            for r in 0..bh {
                let mut back = 0i32;
                let d_row = r * stride_d;
                let t_row = (r0 + r) * cols + c0;
                let k_row = r * bw;
                for c in 0..bw {
                    back += unsafe { *d_ptr.add((d_row + c) as usize) };
                    let key = (k_row + c) as i32;
                    let tile = t_row + c;
                    let ps = s.pieces.len();
                    let cs = s.cross.len();
                    let mut pn = 0usize;
                    let mut cn = 0usize;
                    for j in 0..np {
                        if unsafe { *pk_ptr.add(j) } == key {
                            s.pieces.unsafe_push(unsafe { *pv_ptr.add(j) });
                            pn += 1;
                        }
                    }
                    if nc > 0 {
                        for j in 0..nc {
                            if unsafe { *ck_ptr.add(j) } == key {
                                s.cross.unsafe_push(unsafe { *cv_ptr.add(j) });
                                cn += 1;
                            }
                        }
                    }
                    if pn > 0 || cn > 0 {
                        let b_val = if back == 0 && cn == 0 {
                            pieces_box(&s.pieces[ps..(ps + pn)])
                        } else {
                            FULL_TILE
                        };
                        Self::emit_command_general(
                            s,
                            draw,
                            tile,
                            ps,
                            pn,
                            cs,
                            cn,
                            back,
                            b_val,
                            cols,
                            tc0,
                            tc1,
                            tr0,
                            tr1,
                            tbw,
                            t_buf,
                            v,
                            canvas.as_deref_mut(),
                            even_odd,
                            unbounded,
                            preserves_zero,
                            is_clear,
                        );
                    } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                        Self::emit_command_general(
                            s,
                            draw,
                            tile,
                            0,
                            0,
                            0,
                            0,
                            back,
                            FULL_TILE,
                            cols,
                            tc0,
                            tc1,
                            tr0,
                            tr1,
                            tbw,
                            t_buf,
                            v,
                            canvas.as_deref_mut(),
                            even_odd,
                            unbounded,
                            preserves_zero,
                            is_clear,
                        );
                    }
                }
            }
            if unbounded {
                self.finish_unbounded(s, draw, cols, rows, tc0, tc1, tr0, tr1, tbw, t_buf, v, canvas);
            }
            return;
        }
        let p_base = s.pieces.len();
        let c_base = s.cross.len();
        let nt_u = nt as usize;
        let po = if np > 0 {
            self.p_off.zeroed(nt_u).as_mut_ptr()
        } else {
            self.p_off.as_mut_ptr()
        };
        let co = if nc > 0 {
            self.c_off.zeroed(nt_u).as_mut_ptr()
        } else {
            self.c_off.as_mut_ptr()
        };
        let sp: *mut Seg4;
        if np > 0 && nc > 0 {
            for j in 0..np {
                unsafe {
                    let k = *pk_ptr.add(j) as usize;
                    *po.add(k) += 1;
                }
            }
            for j in 0..nc {
                unsafe {
                    let k = *ck_ptr.add(j) as usize;
                    *co.add(k) += 1;
                }
            }
            let mut acc_p = 0i32;
            let mut acc_c = 0i32;
            for i in 0..nt_u {
                unsafe {
                    let cp = *po.add(i);
                    *po.add(i) = acc_p;
                    acc_p += cp;
                    let cc = *co.add(i);
                    *co.add(i) = acc_c;
                    acc_c += cc;
                }
            }
            sp = s.pieces.extend(np).as_mut_ptr();
            for j in 0..np {
                unsafe {
                    let k = *pk_ptr.add(j) as usize;
                    let o = *po.add(k);
                    *po.add(k) = o + 1;
                    sp.add(o as usize).write(*pv_ptr.add(j));
                }
            }
            let sc = s.cross.extend(nc).as_mut_ptr();
            for j in 0..nc {
                unsafe {
                    let k = *ck_ptr.add(j) as usize;
                    let o = *co.add(k);
                    *co.add(k) = o + 1;
                    sc.add(o as usize).write(*cv_ptr.add(j));
                }
            }
        } else if np > 0 {
            for j in 0..np {
                unsafe {
                    let k = *pk_ptr.add(j) as usize;
                    *po.add(k) += 1;
                }
            }
            let mut acc_p = 0i32;
            for i in 0..nt_u {
                unsafe {
                    let cp = *po.add(i);
                    *po.add(i) = acc_p;
                    acc_p += cp;
                }
            }
            sp = s.pieces.extend(np).as_mut_ptr();
            for j in 0..np {
                unsafe {
                    let k = *pk_ptr.add(j) as usize;
                    let o = *po.add(k);
                    *po.add(k) = o + 1;
                    sp.add(o as usize).write(*pv_ptr.add(j));
                }
            }
        } else {
            sp = s.pieces.as_mut_ptr();
            if nc > 0 {
                for j in 0..nc {
                    unsafe {
                        let k = *ck_ptr.add(j) as usize;
                        *co.add(k) += 1;
                    }
                }
                let mut acc_c = 0i32;
                for i in 0..nt_u {
                    unsafe {
                        let cc = *co.add(i);
                        *co.add(i) = acc_c;
                        acc_c += cc;
                    }
                }
                let sc = s.cross.extend(nc).as_mut_ptr();
                for j in 0..nc {
                    unsafe {
                        let k = *ck_ptr.add(j) as usize;
                        let o = *co.add(k);
                        *co.add(k) = o + 1;
                        sc.add(o as usize).write(*cv_ptr.add(j));
                    }
                }
            }
        }
        s.cmds.reserve(nt_u);
        s.cmd_tile.reserve(nt_u);
        if !unbounded && !preserves_zero {
            let track_dirty = matches!(canvas.as_deref(), Some(c) if c.all == 0);
            if track_dirty && let Some(ref mut c_dirty) = canvas {
                c_dirty.ensure_bits();
            }
            let mut cmd_idx = s.cmds.len();
            let cm = s.cmds.as_mut_ptr();
            let ct = s.cmd_tile.as_mut_ptr();
            let mut prev_p = 0usize;
            let mut prev_c = 0usize;
            let mut key = 0usize;
            let is_opaque_draw = s.opaque_draw[draw as usize] != 0;
            let solid_flag = if is_opaque_draw {
                SOLID_TILE_FLAG | OPAQUE_KILL_FLAG
            } else {
                SOLID_TILE_FLAG
            };
            let mut emitted_opaque_kill = false;
            if v.is_null() && !track_dirty {
                for r in 0..bh {
                    let mut back = 0i32;
                    let d_row = r * stride_d;
                    let t_row = (r0 + r) * cols + c0;
                    for c in 0..bw {
                        back += unsafe { *d_ptr.add((d_row + c) as usize) };
                        let p0 = prev_p;
                        let p1 = if np > 0 { unsafe { *po.add(key) as usize } } else { 0 };
                        prev_p = p1;
                        let q0 = prev_c;
                        let q1 = if nc > 0 { unsafe { *co.add(key) as usize } } else { 0 };
                        prev_c = q1;
                        key += 1;
                        let pn = p1 - p0;
                        let cn = q1 - q0;
                        if pn > 0 || cn > 0 {
                            let b_val = if back == 0 && cn == 0 {
                                pieces_box(unsafe { std::slice::from_raw_parts(sp.add(p0), pn) })
                            } else {
                                FULL_TILE
                            };
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(
                                    draw,
                                    (p_base + p0) as i32,
                                    pn as i32,
                                    (c_base + q0) as i32,
                                    cn as i32,
                                    back,
                                    b_val,
                                    -1,
                                ));
                                ct.add(cmd_idx).write((t_row + c) as i32);
                            }
                            cmd_idx += 1;
                        } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(draw, 0, 0, 0, 0, back, FULL_TILE, -1));
                                ct.add(cmd_idx).write(((t_row + c) as i32) | solid_flag);
                            }
                            if is_opaque_draw {
                                emitted_opaque_kill = true;
                            }
                            cmd_idx += 1;
                        }
                    }
                }
            } else {
                for r in 0..bh {
                    let mut back = 0i32;
                    let d_row = r * stride_d;
                    let t_row = (r0 + r) * cols + c0;
                    for c in 0..bw {
                        back += unsafe { *d_ptr.add((d_row + c) as usize) };
                        let p0 = prev_p;
                        let p1 = if np > 0 { unsafe { *po.add(key) as usize } } else { 0 };
                        prev_p = p1;
                        let q0 = prev_c;
                        let q1 = if nc > 0 { unsafe { *co.add(key) as usize } } else { 0 };
                        prev_c = q1;
                        key += 1;
                        let pn = p1 - p0;
                        let cn = q1 - q0;
                        let is_edge = pn > 0 || cn > 0;
                        if !is_edge && !if even_odd { (back & 1) != 0 } else { back != 0 } {
                            continue;
                        }
                        let tile = t_row + c;
                        let mt = if !v.is_null() {
                            let val = unsafe { *v.add(tile as usize) };
                            if val == 0 {
                                continue;
                            }
                            if val >= 2 { val - 2 } else { -1 }
                        } else {
                            -1
                        };
                        if is_edge {
                            let b_val = if back == 0 && cn == 0 {
                                pieces_box(unsafe { std::slice::from_raw_parts(sp.add(p0), pn) })
                            } else {
                                FULL_TILE
                            };
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(
                                    draw,
                                    (p_base + p0) as i32,
                                    pn as i32,
                                    (c_base + q0) as i32,
                                    cn as i32,
                                    back,
                                    b_val,
                                    mt,
                                ));
                                ct.add(cmd_idx).write(tile as i32);
                            }
                        } else {
                            unsafe {
                                cm.add(cmd_idx).write(Cmd8::new(draw, 0, 0, 0, 0, back, FULL_TILE, mt));
                                if mt < 0 {
                                    ct.add(cmd_idx).write((tile as i32) | solid_flag);
                                    if is_opaque_draw {
                                        emitted_opaque_kill = true;
                                    }
                                } else {
                                    ct.add(cmd_idx).write(tile as i32);
                                }
                            }
                        }
                        cmd_idx += 1;
                        if track_dirty && let Some(ref mut c_dirty) = canvas {
                            let tu = tile as usize;
                            let wi = tu >> 6;
                            let mask = 1_u64 << (tu & 63);
                            if (c_dirty.bits[wi] & mask) == 0 {
                                c_dirty.bits[wi] |= mask;
                                c_dirty.count += 1;
                            }
                        }
                    }
                }
            }
            if emitted_opaque_kill {
                s.scalars.any_opaque_kill = 1;
            }
            s.cmds.set_len(cmd_idx);
            s.cmd_tile.set_len(cmd_idx);
            return;
        }
        let mut prev_p = 0usize;
        let mut prev_c = 0usize;
        let mut key = 0usize;
        for r in 0..bh {
            let mut back = 0i32;
            let d_row = r * stride_d;
            let t_row = (r0 + r) * cols + c0;
            for c in 0..bw {
                back += unsafe { *d_ptr.add((d_row + c) as usize) };
                let p0 = prev_p;
                let p1 = if np > 0 { unsafe { *po.add(key) as usize } } else { 0 };
                prev_p = p1;
                let q0 = prev_c;
                let q1 = if nc > 0 { unsafe { *co.add(key) as usize } } else { 0 };
                prev_c = q1;
                key += 1;
                let pn = p1 - p0;
                let cn = q1 - q0;
                if pn > 0 || cn > 0 {
                    let b_val = if back == 0 && cn == 0 {
                        pieces_box(unsafe { std::slice::from_raw_parts(sp.add(p0), pn) })
                    } else {
                        FULL_TILE
                    };
                    Self::emit_command_general(
                        s,
                        draw,
                        t_row + c,
                        p_base + p0,
                        pn,
                        c_base + q0,
                        cn,
                        back,
                        b_val,
                        cols,
                        tc0,
                        tc1,
                        tr0,
                        tr1,
                        tbw,
                        t_buf,
                        v,
                        canvas.as_deref_mut(),
                        even_odd,
                        unbounded,
                        preserves_zero,
                        is_clear,
                    );
                } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                    Self::emit_command_general(
                        s,
                        draw,
                        t_row + c,
                        0,
                        0,
                        0,
                        0,
                        back,
                        FULL_TILE,
                        cols,
                        tc0,
                        tc1,
                        tr0,
                        tr1,
                        tbw,
                        t_buf,
                        v,
                        canvas.as_deref_mut(),
                        even_odd,
                        unbounded,
                        preserves_zero,
                        is_clear,
                    );
                }
            }
        }
        if unbounded {
            self.finish_unbounded(s, draw, cols, rows, tc0, tc1, tr0, tr1, tbw, t_buf, v, canvas);
        }
    }
}

#[allow(clippy::too_many_arguments)]
#[inline(always)]
fn emit_rect_boundary_tile(
    s: &mut StripScene,
    draw: i32,
    tile: isize,
    tx: f32,
    rx0: f32,
    rx1: f32,
    ry0: f32,
    ry1: f32,
    ty: f32,
    ya: f32,
    yb: f32,
    row_back: i32,
    top_cross: bool,
    bot_cross: bool,
    v: *const i32,
    canvas: Option<&mut DirtyMask>,
    track_dirty: bool,
    preserves_zero: bool,
    is_clear: bool,
    solid_flag: i32,
    is_opaque_draw: bool,
) {
    let mt = if !v.is_null() {
        let val = unsafe { *v.add(tile as usize) };
        if val == 0 {
            return;
        }
        if val >= 2 { val - 2 } else { -1 }
    } else {
        -1
    };
    if preserves_zero
        && let Some(ref c_dirty) = canvas
        && !c_dirty.is_tile_dirty(tile as usize)
    {
        return;
    }
    let tx1 = tx + 16.0;
    let ps = s.pieces.len();
    let mut pn = 0usize;
    if rx0 >= tx && rx0 < tx1 {
        let lx = rx0 - tx;
        s.pieces.push(Seg4::new(lx, yb, lx, ya));
        pn += 1;
    }
    if rx1 >= tx && rx1 < tx1 {
        let lx = rx1 - tx;
        s.pieces.push(Seg4::new(lx, ya, lx, yb));
        pn += 1;
    }
    let cs = s.cross.len();
    let mut cn = 0usize;
    let mut back = 0i32;
    if rx0 < tx && rx1 > tx {
        back = row_back;
        if top_cross {
            s.cross.push(P2::new(ry0 - ty, -1.0));
            cn += 1;
        }
        if bot_cross {
            s.cross.push(P2::new(ry1 - ty, 1.0));
            cn += 1;
        }
    }
    if pn == 0 && cn == 0 && back == 0 {
        return;
    }
    let box_val = if back == 0 && cn == 0 {
        pixel_box(0.0_f32.max(rx0 - tx), ya, 16.0_f32.min(rx1 - tx), yb)
    } else {
        FULL_TILE
    };
    let cmd_idx = s.cmds.len();
    unsafe {
        s.cmds
            .as_mut_ptr()
            .add(cmd_idx)
            .write(Cmd8::new(draw, ps as i32, pn as i32, cs as i32, cn as i32, back, box_val, mt));
    }
    s.cmds.set_len(cmd_idx + 1);
    let is_solid = pn == 0 && cn == 0 && box_val == FULL_TILE && mt < 0;
    if is_solid {
        s.cmd_tile.unsafe_push((tile as i32) | solid_flag);
        if is_opaque_draw {
            s.scalars.any_opaque_kill = 1;
        }
    } else {
        s.cmd_tile.unsafe_push(tile as i32);
    }
    if track_dirty && let Some(c_dirty) = canvas {
        let tu = tile as usize;
        let wi = tu >> 6;
        let mask = 1_u64 << (tu & 63);
        if (c_dirty.bits[wi] & mask) == 0 {
            c_dirty.bits[wi] |= mask;
            c_dirty.count += 1;
        }
    } else if preserves_zero
        && is_clear
        && pn == 0
        && cn == 0
        && back != 0
        && mt < 0
        && let Some(c_dirty) = canvas
    {
        c_dirty.mark_tile_clean(tile as usize);
    }
}

#[allow(clippy::too_many_arguments)]
fn segment(
    x0: f32,
    y0: f32,
    dx: f32,
    dy: f32,
    xlo: f32,
    xhi: f32,
    ylo: f32,
    yhi: f32,
    tx0: isize,
    ty0: isize,
    tx1: isize,
    ty1: isize,
    c0: isize,
    c1: isize,
    r0: isize,
    r1: isize,
    bw: isize,
    cols: isize,
    d_ptr: *mut i32,
    v: *const i32,
    pk: &mut PodVec<i32>,
    pv: &mut PodVec<Seg4>,
    ck: &mut PodVec<i32>,
    cv: &mut PodVec<P2>,
) {
    let same = (dx > 0.0) == (dy > 0.0);
    // 1. left-edge crossings
    if tx0 < tx1 && dx != 0.0 {
        let mut c = tx0 + 1;
        let sign_c: f32 = if dx > 0.0 { -1.0 } else { 1.0 };
        while c <= c1 {
            let x_edge = (c * 16) as f32;
            if x_edge > xhi {
                break;
            }
            let t = if dy == 0.0 { 0.0 } else { (x_edge - x0) / dx };
            let yc = if dy == 0.0 { y0 } else { y0 + t * dy };
            if yc.is_finite() {
                let mut r = Binner::tile_ceil(yc - EPS, r0 - 1, r1 + 3) - 1;
                if dy != 0.0 {
                    let y_b_next = ((r + 1) * 16) as f32 + EPS;
                    if y_b_next >= ylo && y_b_next < yhi {
                        let b = (y_b_next - y0) / dy;
                        if if dy > 0.0 { t > b } else { t < b } {
                            r += 1;
                        }
                    } else {
                        let y_b_cur = (r * 16) as f32 + EPS;
                        if y_b_cur >= ylo && y_b_cur < yhi {
                            let b = (y_b_cur - y0) / dy;
                            if !if dy > 0.0 { t > b } else { t < b } {
                                r -= 1;
                            }
                        }
                    }
                }
                if r >= r0 && r <= r1 && (v.is_null() || unsafe { *v.add((r * cols + c) as usize) } != 0) {
                    ck.push(((r - r0) * bw + (c - c0)) as i32);
                    cv.push(P2::new(yc - ((r * 16) as f32), sign_c));
                }
            }
            c += 1;
        }
    }
    if dy == 0.0 {
        return;
    }
    let s: i32 = if dy > 0.0 { 1 } else { -1 };
    let stride_d = bw + 1;
    // 2. top-left winding backdrop
    let mut r = if ty0 == ty1 { r0.max(ty0) } else { Binner::tile_ceil(ylo - EPS, r0, r1 + 1) };
    let r_end_back = if ty0 == ty1 { r1.min(ty0) } else { r1 };
    while r <= r_end_back {
        let y_b = (r * 16) as f32 + EPS;
        if y_b >= yhi {
            break;
        }
        if y_b >= ylo {
            let x = x0 + (y_b - y0) * dx / dy;
            if x.is_finite() {
                let mut col = Binner::tile_floor(x, c0 - 3, c1 + 2) + 1;
                if dx != 0.0 && tx0 < tx1 {
                    let x_prev = ((col - 1) * 16) as f32;
                    if x_prev > xlo && x_prev <= xhi {
                        let tx = (x_prev - x0) / dx;
                        let b = (y_b - y0) / dy;
                        if (if dy > 0.0 { tx > b } else { tx < b }) == same {
                            col -= 1;
                        }
                    } else {
                        let x_cur = (col * 16) as f32;
                        if x_cur > xlo && x_cur <= xhi {
                            let tx = (x_cur - x0) / dx;
                            let b = (y_b - y0) / dy;
                            if (if dy > 0.0 { tx > b } else { tx < b }) != same {
                                col += 1;
                            }
                        }
                    }
                }
                let cc = col.max(c0) - c0;
                if cc < bw {
                    unsafe {
                        *d_ptr.add(((r - r0) * stride_d + cc) as usize) += s;
                    }
                }
            }
        }
        r += 1;
    }
    // 3. pieces inside each tile
    let rs = r0.max(ty0);
    let re = r1.min(ty1);
    if rs > re || tx1 < c0 || tx0 > c1 {
        return;
    }
    if ty0 == ty1 {
        let by0 = (rs * 16) as f32;
        let cs0 = c0.max(tx0);
        let cs1 = c1.min(tx1);
        let r_off = (rs - r0) * bw;
        let v_row = rs * cols;
        let mut u_cur = ((cs0 * 16) as f32 - x0) / dx;
        for c in cs0..=cs1 {
            let cx0 = (c * 16) as f32;
            let u_next = (cx0 + 16.0 - x0) / dx;
            let mut ua = u_cur;
            let mut ub = u_next;
            u_cur = u_next;
            if ua > ub {
                std::mem::swap(&mut ua, &mut ub);
            }
            let u0 = if ua > 0.0 { ua } else { 0.0 };
            let u1 = if ub < 1.0 { ub } else { 1.0 };
            if u1 <= u0 || (!v.is_null() && unsafe { *v.add((v_row + c) as usize) } == 0) {
                continue;
            }
            pk.push((r_off + (c - c0)) as i32);
            pv.push(Seg4::new(x0 + u0 * dx - cx0, y0 + u0 * dy - by0, x0 + u1 * dx - cx0, y0 + u1 * dy - by0));
        }
        return;
    }
    if tx0 == tx1 {
        let cx0 = (tx0 * 16) as f32;
        let c_off_tile = tx0 - c0;
        let mut t_cur = ((rs * 16) as f32 - y0) / dy;
        for row in rs..=re {
            let by0 = (row * 16) as f32;
            let t_next = (by0 + 16.0 - y0) / dy;
            let mut ta = t_cur;
            let mut tb = t_next;
            t_cur = t_next;
            if ta > tb {
                std::mem::swap(&mut ta, &mut tb);
            }
            if ta < 0.0 {
                ta = 0.0;
            }
            if tb > 1.0 {
                tb = 1.0;
            }
            if tb <= ta || (!v.is_null() && unsafe { *v.add((row * cols + tx0) as usize) } == 0) {
                continue;
            }
            pk.push(((row - r0) * bw + c_off_tile) as i32);
            pv.push(Seg4::new(x0 + ta * dx - cx0, y0 + ta * dy - by0, x0 + tb * dx - cx0, y0 + tb * dy - by0));
        }
        return;
    }
    let mut t_cur = ((rs * 16) as f32 - y0) / dy;
    for row in rs..=re {
        let by0 = (row * 16) as f32;
        let t_next = (by0 + 16.0 - y0) / dy;
        let mut ta = t_cur;
        let mut tb = t_next;
        t_cur = t_next;
        if ta > tb {
            std::mem::swap(&mut ta, &mut tb);
        }
        if ta < 0.0 {
            ta = 0.0;
        }
        if tb > 1.0 {
            tb = 1.0;
        }
        if tb <= ta {
            continue;
        }
        let xa = x0 + ta * dx;
        let xb = x0 + tb * dx;
        let pxmin = if xa < xb { xa } else { xb };
        let pxmax = if xa > xb { xa } else { xb };
        let k0 = Binner::tile_floor(pxmin, c0 - 1, c1 + 1);
        let k1 = Binner::tile_floor(pxmax, c0 - 1, c1 + 1);
        let cs0 = c0.max(k0);
        let cs1 = c1.min(k1);
        if cs0 > cs1 {
            continue;
        }
        let r_off = (row - r0) * bw;
        let v_row = row * cols;
        if k0 == k1 {
            if !v.is_null() && unsafe { *v.add((v_row + cs0) as usize) } == 0 {
                continue;
            }
            let cx0 = (cs0 * 16) as f32;
            pk.push((r_off + (cs0 - c0)) as i32);
            pv.push(Seg4::new(xa - cx0, y0 + ta * dy - by0, xb - cx0, y0 + tb * dy - by0));
            continue;
        }
        let mut u_cur = ((cs0 * 16) as f32 - x0) / dx;
        for c in cs0..=cs1 {
            let cx0 = (c * 16) as f32;
            let u_next = (cx0 + 16.0 - x0) / dx;
            let mut ua = u_cur;
            let mut ub = u_next;
            u_cur = u_next;
            if ua > ub {
                std::mem::swap(&mut ua, &mut ub);
            }
            let u0 = if ta > ua { ta } else { ua };
            let u1 = if tb < ub { tb } else { ub };
            if u1 <= u0 || (!v.is_null() && unsafe { *v.add((v_row + c) as usize) } == 0) {
                continue;
            }
            pk.push((r_off + (c - c0)) as i32);
            pv.push(Seg4::new(x0 + u0 * dx - cx0, y0 + u0 * dy - by0, x0 + u1 * dx - cx0, y0 + u1 * dy - by0));
        }
    }
}

#[inline(always)]
pub fn seg_bounds(s: &[Seg4], a: usize, b: usize) -> (f32, f32, f32, f32) {
    #[cfg(target_arch = "aarch64")]
    unsafe {
        use std::arch::aarch64::*;
        let mut lo = vdupq_n_f32(f32::INFINITY);
        let mut hi = vdupq_n_f32(f32::NEG_INFINITY);
        let mut k = a;
        let ptr = s.as_ptr() as *const f32;
        while k + 1 < b {
            let v0 = vld1q_f32(ptr.add(k * 4));
            let v1 = vld1q_f32(ptr.add((k + 1) * 4));
            lo = vminq_f32(lo, vminq_f32(v0, v1));
            hi = vmaxq_f32(hi, vmaxq_f32(v0, v1));
            k += 2;
        }
        if k < b {
            let v = vld1q_f32(ptr.add(k * 4));
            lo = vminq_f32(lo, v);
            hi = vmaxq_f32(hi, v);
        }
        let lo_arr: [f32; 4] = std::mem::transmute(lo);
        let hi_arr: [f32; 4] = std::mem::transmute(hi);
        let x0 = if lo_arr[0] < lo_arr[2] { lo_arr[0] } else { lo_arr[2] };
        let y0 = if lo_arr[1] < lo_arr[3] { lo_arr[1] } else { lo_arr[3] };
        let x1 = if hi_arr[0] > hi_arr[2] { hi_arr[0] } else { hi_arr[2] };
        let y1 = if hi_arr[1] > hi_arr[3] { hi_arr[1] } else { hi_arr[3] };
        (x0, y0, x1, y1)
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let mut lo_x0 = f32::INFINITY;
        let mut lo_y0 = f32::INFINITY;
        let mut lo_x1 = f32::INFINITY;
        let mut lo_y1 = f32::INFINITY;
        let mut hi_x0 = f32::NEG_INFINITY;
        let mut hi_y0 = f32::NEG_INFINITY;
        let mut hi_x1 = f32::NEG_INFINITY;
        let mut hi_y1 = f32::NEG_INFINITY;
        for v in &s[a..b] {
            lo_x0 = lo_x0.min(v.x0);
            lo_y0 = lo_y0.min(v.y0);
            lo_x1 = lo_x1.min(v.x1);
            lo_y1 = lo_y1.min(v.y1);
            hi_x0 = hi_x0.max(v.x0);
            hi_y0 = hi_y0.max(v.y0);
            hi_x1 = hi_x1.max(v.x1);
            hi_y1 = hi_y1.max(v.y1);
        }
        (
            if lo_x0 < lo_x1 { lo_x0 } else { lo_x1 },
            if lo_y0 < lo_y1 { lo_y0 } else { lo_y1 },
            if hi_x0 > hi_x1 { hi_x0 } else { hi_x1 },
            if hi_y0 > hi_y1 { hi_y0 } else { hi_y1 },
        )
    }
}

#[inline(always)]
pub fn pieces_box(p: &[Seg4]) -> i32 {
    #[cfg(target_arch = "aarch64")]
    unsafe {
        use std::arch::aarch64::*;
        let mut lo = vdupq_n_f32(16.0);
        let mut hi = vdupq_n_f32(0.0);
        let ptr = p.as_ptr() as *const f32;
        let n = p.len();
        let mut j = 0usize;
        while j + 1 < n {
            let v0 = vld1q_f32(ptr.add(j * 4));
            let v1 = vld1q_f32(ptr.add((j + 1) * 4));
            lo = vminq_f32(lo, vminq_f32(v0, v1));
            hi = vmaxq_f32(hi, vmaxq_f32(v0, v1));
            j += 2;
        }
        if j < n {
            let v = vld1q_f32(ptr.add(j * 4));
            lo = vminq_f32(lo, v);
            hi = vmaxq_f32(hi, v);
        }
        let lo_arr: [f32; 4] = std::mem::transmute(lo);
        let hi_arr: [f32; 4] = std::mem::transmute(hi);
        let x0 = if lo_arr[0] < lo_arr[2] { lo_arr[0] } else { lo_arr[2] };
        let y0 = if lo_arr[1] < lo_arr[3] { lo_arr[1] } else { lo_arr[3] };
        let y1 = if hi_arr[1] > hi_arr[3] { hi_arr[1] } else { hi_arr[3] };
        pixel_box(x0, y0, 16.0, y1)
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let mut lo_x0 = 16.0_f32;
        let mut lo_y0 = 16.0_f32;
        let mut lo_x1 = 16.0_f32;
        let mut lo_y1 = 16.0_f32;
        let mut hi_y0 = 0.0_f32;
        let mut hi_y1 = 0.0_f32;
        for v in p {
            lo_x0 = lo_x0.min(v.x0);
            lo_y0 = lo_y0.min(v.y0);
            lo_x1 = lo_x1.min(v.x1);
            lo_y1 = lo_y1.min(v.y1);
            hi_y0 = hi_y0.max(v.y0);
            hi_y1 = hi_y1.max(v.y1);
        }
        let x0 = if lo_x0 < lo_x1 { lo_x0 } else { lo_x1 };
        let y0 = if lo_y0 < lo_y1 { lo_y0 } else { lo_y1 };
        let y1 = if hi_y0 > hi_y1 { hi_y0 } else { hi_y1 };
        pixel_box(x0, y0, 16.0, y1)
    }
}

#[inline(always)]
pub fn pts_bounds(pts: &[P2]) -> (P2, P2) {
    #[cfg(target_arch = "aarch64")]
    unsafe {
        use std::arch::aarch64::*;
        let mut lo = vdupq_n_f32(f32::INFINITY);
        let mut hi = vdupq_n_f32(f32::NEG_INFINITY);
        let ptr = pts.as_ptr() as *const f32;
        let n = pts.len();
        let mut i = 0usize;
        while i + 1 < n {
            let v = vld1q_f32(ptr.add(i * 2));
            lo = vminq_f32(lo, v);
            hi = vmaxq_f32(hi, v);
            i += 2;
        }
        let lo_arr: [f32; 4] = std::mem::transmute(lo);
        let hi_arr: [f32; 4] = std::mem::transmute(hi);
        let mut min_x = lo_arr[0].min(lo_arr[2]);
        let mut min_y = lo_arr[1].min(lo_arr[3]);
        let mut max_x = hi_arr[0].max(hi_arr[2]);
        let mut max_y = hi_arr[1].max(hi_arr[3]);
        if i < n {
            let p = pts[i];
            min_x = min_x.min(p.x);
            min_y = min_y.min(p.y);
            max_x = max_x.max(p.x);
            max_y = max_y.max(p.y);
        }
        (P2::new(min_x, min_y), P2::new(max_x, max_y))
    }
    #[cfg(not(target_arch = "aarch64"))]
    {
        let mut min_x = f32::INFINITY;
        let mut min_y = f32::INFINITY;
        let mut max_x = f32::NEG_INFINITY;
        let mut max_y = f32::NEG_INFINITY;
        for p in pts {
            min_x = min_x.min(p.x);
            min_y = min_y.min(p.y);
            max_x = max_x.max(p.x);
            max_y = max_y.max(p.y);
        }
        (P2::new(min_x, min_y), P2::new(max_x, max_y))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dirty_mask_invariants_match_popcount() {
        let mut g = DirtyMask::new(160, 104);
        let cols = (160 + 15) >> 4;
        let rows = (104 + 15) >> 4;
        let bottom_tile = (rows - 1) * cols + 2;
        g.mark_tile_dirty(bottom_tile);
        g.mark_all_dirty();
        g.mark_all_clean();
        g.mark_tile_dirty(1);
        g.mark_tile_dirty(2);
        g.mark_tile_dirty(bottom_tile);
        let pop: usize = g.bits.iter().map(|w| w.count_ones() as usize).sum();
        assert_eq!(g.all, 0);
        assert_eq!(g.count, 3);
        assert_eq!(g.count, pop);
    }

    #[test]
    fn binner_ignores_non_finite_and_bins_triangle() {
        let mut b = Binner::new(16, 512, false, None);
        let mut s = StripScene::new();
        b.begin_contour();
        b.add(f32::NAN, 0.0, 10.0, 10.0);
        b.add(0.0, f32::INFINITY, 10.0, 10.0);
        b.add(-1e30, -1e30, 1e30, 1e30);
        b.add(10.0, 10.0, 20.0, 20.0);
        s.opaque_draw.push(0);
        b.bin(&mut s, 0, 64, 64, false, false, None, false, false);
        assert!(!s.cmd_tile.is_empty());

        let vis = [1_i32; 16];
        b.cull(4, 4, vis.as_ptr(), None);
        assert!(!b.visible(f32::NAN, 0.0, 10.0, 10.0));
        assert!(b.visible(-1e30, -1e30, 1e30, 1e30));
    }
}
