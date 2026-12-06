//! CPU half of the GPU rasterizer: segment binning into 16x16 tiles, left-edge crossings,
//! and top-left winding backdrop.

use crate::raster::strip_scene::{FULL_TILE, OPAQUE_KILL_FLAG, SOLID_TILE_FLAG, StripScene, pixel_box};
use crate::raster::{Cmd8, P2, Seg4};

const EPS: f32 = 1.0 / 1024.0;

/// Reusable 16x16 tile binner for closed contours and axis-aligned rectangles.
pub struct Binner {
    segs: Vec<Seg4>,
    contours: Vec<i32>,
    pk: Vec<i32>,
    pv: Vec<Seg4>,
    ck: Vec<i32>,
    cv: Vec<P2>,
    delta: Vec<i32>,
    p_off: Vec<i32>,
    c_off: Vec<i32>,
    pub direct_tiles: isize,
    pub direct_work: isize,
}

impl Binner {
    pub fn new(direct_tiles: isize, direct_work: isize) -> Self {
        Self {
            segs: Vec::with_capacity(1024),
            contours: Vec::with_capacity(256),
            pk: Vec::with_capacity(1024),
            pv: Vec::with_capacity(1024),
            ck: Vec::with_capacity(256),
            cv: Vec::with_capacity(256),
            delta: Vec::with_capacity(1024),
            p_off: Vec::with_capacity(1024),
            c_off: Vec::with_capacity(1024),
            direct_tiles,
            direct_work,
        }
    }

    #[inline(always)]
    pub fn begin_contour(&mut self) {
        self.contours.push(self.segs.len() as i32);
    }

    #[inline(always)]
    pub fn segs(&self) -> &[Seg4] {
        &self.segs
    }

    pub fn add_p2(&mut self, a: P2, b: P2) {
        self.add(a.x, a.y, b.x, b.y);
    }

    #[inline(always)]
    pub fn add(&mut self, x0: f32, y0: f32, x1: f32, y1: f32) {
        if x0.is_finite() && y0.is_finite() && x1.is_finite() && y1.is_finite() {
            self.segs.push(Seg4::new(x0, y0, x1, y1));
        }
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

    pub fn closed_polylines(&mut self, pts: &[P2], starts: &[i32]) {
        let nc = starts.len();
        for i in 0..nc {
            let r_lo = starts[i] as usize;
            let r_hi = if i + 1 < nc { starts[i + 1] as usize } else { pts.len() };
            if r_hi <= r_lo || r_hi - r_lo < 2 {
                continue;
            }
            self.begin_contour();
            self.segs.reserve(r_hi - r_lo);
            let first = pts[r_lo];
            let first_finite = first.is_finite();
            let mut prev = first;
            let mut prev_finite = first_finite;
            for &cur in &pts[(r_lo + 1)..r_hi] {
                let cur_finite = cur.is_finite();
                if prev_finite && cur_finite {
                    self.segs.push(Seg4::new(prev.x, prev.y, cur.x, cur.y));
                }
                prev = cur;
                prev_finite = cur_finite;
            }
            if prev_finite && first_finite {
                self.segs.push(Seg4::new(prev.x, prev.y, first.x, first.y));
            }
        }
    }

    pub fn bin(&mut self, s: &mut StripScene, draw: i32, w: isize, h: isize, even_odd: bool) {
        self.bin0(s, draw, w, h, even_odd);
        self.segs.clear();
        self.contours.clear();
    }

    #[allow(clippy::too_many_arguments)]
    fn emit_direct(s: &mut StripScene, draw: i32, segs: &[Seg4], x0: f32, y0: f32, x1: f32, y1: f32, cols: isize, rows: isize) -> bool {
        let dc0 = Self::tile_floor(x0, 0, cols);
        let dr0 = Self::tile_floor(y0, 0, rows);
        let dc1 = Self::tile_floor(x1, -1, cols - 1);
        let dr1 = Self::tile_floor(y1, -1, rows - 1);
        if dc0 > dc1 || dr0 > dr1 {
            return false;
        }
        let ox = (dc0 * 16) as f32;
        let oy = (dr0 * 16) as f32;
        let ps = s.pieces.len();
        let origin = ((dc0 as u32) | ((dr0 as u32) << 16)) as i32;
        s.pieces.reserve(segs.len());
        let mut out_n = 0usize;
        for &seg in segs {
            let vy0 = seg.y0 - oy;
            let vy1 = seg.y1 - oy;
            if vy0 != vy1 {
                s.pieces.push(Seg4::new(seg.x0 - ox, vy0, seg.x1 - ox, vy1));
                out_n += 1;
            }
        }
        if out_n == 0 {
            return false;
        }
        let max_cmds = ((dr1 - dr0 + 1) * (dc1 - dc0 + 1)) as usize;
        let n32 = out_n as i32;
        let ps32 = ps as i32;
        s.cmds.reserve(max_cmds);
        s.cmd_tile.reserve(max_cmds);
        for r in dr0..=dr1 {
            let ty = (r * 16) as f32;
            let row_base = r * cols;
            let by0 = y0 - ty;
            let by1 = y1 - ty;
            for c in dc0..=dc1 {
                let tx = (c * 16) as f32;
                s.cmds
                    .push(Cmd8::new(draw, ps32, n32, -1, origin, 0, pixel_box(x0 - tx, by0, x1 - tx, by1), -1));
                s.cmd_tile.push((row_base + c) as i32);
            }
        }
        true
    }

    #[allow(clippy::too_many_arguments)]
    #[inline(always)]
    fn emit_command(s: &mut StripScene, draw: i32, tile: isize, ps: usize, pn: usize, cs: usize, cn: usize, back: i32, box_val: i32) {
        s.cmds.push(Cmd8::new(draw, ps as i32, pn as i32, cs as i32, cn as i32, back, box_val, -1));
        if pn == 0 && cn == 0 && box_val == FULL_TILE {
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
    }

    #[allow(clippy::too_many_arguments)]
    pub fn bin_rect(&mut self, s: &mut StripScene, draw: i32, x0: f32, y0: f32, x1: f32, y1: f32, w: isize, h: isize) {
        if w <= 0 || h <= 0 {
            return;
        }
        let rx0 = x0.min(x1);
        let rx1 = x0.max(x1);
        let ry0 = y0.min(y1);
        let ry1 = y0.max(y1);
        if !(rx0 < rx1 && ry0 < ry1 && rx0.is_finite() && rx1.is_finite() && ry0.is_finite() && ry1.is_finite()) {
            return;
        }
        if !(rx1 > 0.0 && ry1 > 0.0 && rx0 < (w as f32) && ry0 < (h as f32)) {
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
            let dc0 = Self::tile_floor(rx0, 0, cols);
            let dr0 = Self::tile_floor(ry0, 0, rows);
            let dc1 = Self::tile_floor(rx1, -1, cols - 1);
            let dr1 = Self::tile_floor(ry1, -1, rows - 1);
            if dc0 > dc1 || dr0 > dr1 {
                return;
            }
            let ox = (dc0 * 16) as f32;
            let oy = (dr0 * 16) as f32;
            let ps = s.pieces.len() as i32;
            let origin = ((dc0 as u32) | ((dr0 as u32) << 16)) as i32;
            let lx0 = rx0 - ox;
            let ly0 = ry0 - oy;
            let lx1 = rx1 - ox;
            let ly1 = ry1 - oy;
            s.pieces.push(Seg4::new(lx1, ly0, lx1, ly1));
            s.pieces.push(Seg4::new(lx0, ly1, lx0, ly0));
            let max_cmds = ((dr1 - dr0 + 1) * (dc1 - dc0 + 1)) as usize;
            s.cmds.reserve(max_cmds);
            s.cmd_tile.reserve(max_cmds);
            for r in dr0..=dr1 {
                let ty = (r * 16) as f32;
                let row_base = r * cols;
                let by0 = ry0 - ty;
                let by1 = ry1 - ty;
                for c in dc0..=dc1 {
                    let tx = (c * 16) as f32;
                    s.cmds.push(Cmd8::new(draw, ps, 2, -1, origin, 0, pixel_box(rx0 - tx, by0, rx1 - tx, by1), -1));
                    s.cmd_tile.push((row_base + c) as i32);
                }
            }
            return;
        }
        let c0 = raw_c0;
        let c1 = raw_c1.min(Self::tile_ceil(rx1, 0, cols) - 1);
        let r0 = raw_r0;
        let r1 = raw_r1.min(Self::tile_ceil(ry1, 0, rows) - 1);
        if c0 > c1 || r0 > r1 {
            return;
        }
        let nt = ((c1 - c0 + 1) * (r1 - r0 + 1)) as usize;
        let ic0 = c0.max(Self::tile_ceil(rx0, 0, cols));
        let ic1 = c1.min(Self::tile_floor(rx1, -1, cols) - 1);
        let ir0 = r0.max(Self::tile_ceil(ry0, 0, rows));
        let ir1 = r1.min(Self::tile_floor(ry1, -1, rows) - 1);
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
            for c in c0..=c1 {
                let tile = row_base + c;
                if row_full && c >= ic0 && c <= ic1 {
                    s.cmds.push(solid_cmd);
                    s.cmd_tile.push((tile as i32) | solid_flag);
                    if is_opaque_draw {
                        emitted_opaque_kill = true;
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

    fn bin0(&mut self, s: &mut StripScene, draw: i32, w: isize, h: isize, even_odd: bool) {
        if w <= 0 || h <= 0 {
            return;
        }
        let cols = (w + 15) >> 4;
        let rows = (h + 15) >> 4;
        let mut nseg = self.segs.len();
        let (mut min_x, mut min_y, mut max_x, mut max_y) = seg_bounds(&self.segs, 0, nseg);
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
            return;
        }
        let mut c0 = Self::tile_floor(min_x, 0, cols - 1);
        let mut c1 = Self::tile_floor(max_x, 0, cols - 1);
        let mut r0 = Self::tile_floor(min_y, 0, rows - 1);
        let mut r1 = Self::tile_floor(max_y, 0, rows - 1);
        let raw_nt = (c1 - c0 + 1) * (r1 - r0 + 1);
        let mut bw = c1 - c0 + 1;
        let mut bh = r1 - r0 + 1;
        let mut nt = bw * bh;
        if raw_nt <= self.direct_tiles && (nseg as isize) * raw_nt <= self.direct_work && cols < 65536 && rows < 65536 {
            let _ = Self::emit_direct(s, draw, &self.segs[0..nseg], min_x, min_y, max_x, max_y, cols, rows);
            return;
        }
        if self.contours.len() > 1 && cols < 65536 && rows < 65536 {
            let nc = self.contours.len();
            let mut kept = 0usize;
            let mut split = false;
            let mut k_min_x = f32::INFINITY;
            let mut k_min_y = f32::INFINITY;
            let mut k_max_x = f32::NEG_INFINITY;
            let mut k_max_y = f32::NEG_INFINITY;
            for k in 0..nc {
                let a = self.contours[k] as usize;
                let b = if k + 1 < nc { self.contours[k + 1] as usize } else { nseg };
                if b <= a {
                    continue;
                }
                let (x0, y0, x1, y1) = seg_bounds(&self.segs, a, b);
                let ct0 = Self::tile_floor(x0, -1_000_000, 1_000_000);
                let ct1 = Self::tile_floor(x1, -1_000_000, 1_000_000);
                let rt0 = Self::tile_floor(y0, -1_000_000, 1_000_000);
                let rt1 = Self::tile_floor(y1, -1_000_000, 1_000_000);
                let tiles = (ct1 - ct0 + 1) * (rt1 - rt0 + 1);
                if tiles <= self.direct_tiles && ((b - a) as isize) * tiles <= self.direct_work {
                    if x1 >= 0.0 && y1 >= 0.0 && x0 < (w as f32) && y0 < (h as f32) {
                        let _ = Self::emit_direct(s, draw, &self.segs[a..b], x0, y0, x1, y1, cols, rows);
                    }
                    split = true;
                } else {
                    if kept != a {
                        self.segs.copy_within(a..b, kept);
                    }
                    kept += b - a;
                    k_min_x = k_min_x.min(x0);
                    k_min_y = k_min_y.min(y0);
                    k_max_x = k_max_x.max(x1);
                    k_max_y = k_max_y.max(y1);
                }
            }
            if split {
                s.draws[(draw as usize) * 32 + 31] = 1.0;
                s.opaque_draw[draw as usize] = 0;
                self.segs.truncate(kept);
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
                bw = c1 - c0 + 1;
                bh = r1 - r0 + 1;
                nt = bw * bh;
            }
        }
        let stride_d = bw + 1;
        self.delta.clear();
        self.delta.resize((bh * stride_d) as usize, 0);
        let d_ptr = self.delta.as_mut_ptr();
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
        for k in 0..nseg {
            let seg = self.segs[k];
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
                    if tx0 >= c0 && tx0 <= c1 && ty0 >= r0 && ty0 <= r1 {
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
                    if tx0 >= c0 && tx0 <= c1 {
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
                d_ptr,
                &mut self.pk,
                &mut self.pv,
                &mut self.ck,
                &mut self.cv,
            );
        }
        let np = self.pk.len();
        let nc = self.ck.len();
        if nt == 1 {
            let back = self.delta[0];
            let tile = r0 * cols + c0;
            if np > 0 || nc > 0 {
                let ps = s.pieces.len();
                let cs = s.cross.len();
                let tx = (c0 * 16) as f32;
                let ty = (r0 * 16) as f32;
                s.pieces.extend_from_slice(&self.pv);
                s.cross.extend_from_slice(&self.cv);
                let box_val = if back == 0 && nc == 0 {
                    pixel_box(min_x - tx, min_y - ty, max_x - tx, max_y - ty)
                } else {
                    FULL_TILE
                };
                Self::emit_command(s, draw, tile, ps, np, cs, nc, back, box_val);
            } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                Self::emit_command(s, draw, tile, 0, 0, 0, 0, back, FULL_TILE);
            }
            return;
        }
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
                    back += self.delta[(d_row + c) as usize];
                    let key = (k_row + c) as i32;
                    let tile = t_row + c;
                    let ps = s.pieces.len();
                    let cs = s.cross.len();
                    for j in 0..np {
                        if self.pk[j] == key {
                            s.pieces.push(self.pv[j]);
                        }
                    }
                    for j in 0..nc {
                        if self.ck[j] == key {
                            s.cross.push(self.cv[j]);
                        }
                    }
                    let pn = s.pieces.len() - ps;
                    let cn = s.cross.len() - cs;
                    if pn > 0 || cn > 0 {
                        let b_val = if back == 0 && cn == 0 {
                            pieces_box(&s.pieces[ps..(ps + pn)])
                        } else {
                            FULL_TILE
                        };
                        Self::emit_command(s, draw, tile, ps, pn, cs, cn, back, b_val);
                    } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                        Self::emit_command(s, draw, tile, 0, 0, 0, 0, back, FULL_TILE);
                    }
                }
            }
            return;
        }
        let p_base = s.pieces.len();
        let c_base = s.cross.len();
        let nt_u = nt as usize;
        if np > 0 {
            self.p_off.clear();
            self.p_off.resize(nt_u, 0);
            for &k in &self.pk {
                self.p_off[k as usize] += 1;
            }
            let mut acc_p = 0i32;
            for slot in &mut self.p_off {
                let cp = *slot;
                *slot = acc_p;
                acc_p += cp;
            }
            s.pieces.resize(p_base + np, Seg4::default());
            let sp = &mut s.pieces[p_base..p_base + np];
            for j in 0..np {
                let k = self.pk[j] as usize;
                let o = self.p_off[k];
                self.p_off[k] = o + 1;
                sp[o as usize] = self.pv[j];
            }
        }
        if nc > 0 {
            self.c_off.clear();
            self.c_off.resize(nt_u, 0);
            for &k in &self.ck {
                self.c_off[k as usize] += 1;
            }
            let mut acc_c = 0i32;
            for slot in &mut self.c_off {
                let cc = *slot;
                *slot = acc_c;
                acc_c += cc;
            }
            s.cross.resize(c_base + nc, P2::default());
            let sc = &mut s.cross[c_base..c_base + nc];
            for j in 0..nc {
                let k = self.ck[j] as usize;
                let o = self.c_off[k];
                self.c_off[k] = o + 1;
                sc[o as usize] = self.cv[j];
            }
        }
        s.cmds.reserve(nt_u);
        s.cmd_tile.reserve(nt_u);
        let mut prev_p = 0usize;
        let mut prev_c = 0usize;
        let mut key = 0usize;
        for r in 0..bh {
            let mut back = 0i32;
            let d_row = r * stride_d;
            let t_row = (r0 + r) * cols + c0;
            for c in 0..bw {
                back += self.delta[(d_row + c) as usize];
                let p0 = prev_p;
                let p1 = if np > 0 { self.p_off[key] as usize } else { 0 };
                prev_p = p1;
                let q0 = prev_c;
                let q1 = if nc > 0 { self.c_off[key] as usize } else { 0 };
                prev_c = q1;
                key += 1;
                let pn = p1 - p0;
                let cn = q1 - q0;
                if pn > 0 || cn > 0 {
                    let b_val = if back == 0 && cn == 0 {
                        pieces_box(&s.pieces[(p_base + p0)..(p_base + p1)])
                    } else {
                        FULL_TILE
                    };
                    Self::emit_command(s, draw, t_row + c, p_base + p0, pn, c_base + q0, cn, back, b_val);
                } else if if even_odd { (back & 1) != 0 } else { back != 0 } {
                    Self::emit_command(s, draw, t_row + c, 0, 0, 0, 0, back, FULL_TILE);
                }
            }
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
    solid_flag: i32,
    is_opaque_draw: bool,
) {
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
    s.cmds.push(Cmd8::new(draw, ps as i32, pn as i32, cs as i32, cn as i32, back, box_val, -1));
    if pn == 0 && cn == 0 && box_val == FULL_TILE {
        s.cmd_tile.push((tile as i32) | solid_flag);
        if is_opaque_draw {
            s.scalars.any_opaque_kill = 1;
        }
    } else {
        s.cmd_tile.push(tile as i32);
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
    d_ptr: *mut i32,
    pk: &mut Vec<i32>,
    pv: &mut Vec<Seg4>,
    ck: &mut Vec<i32>,
    cv: &mut Vec<P2>,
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
                if r >= r0 && r <= r1 {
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
            if u1 <= u0 {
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
            if tb <= ta {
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
        if k0 == k1 {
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
            if u1 <= u0 {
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

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn binner_ignores_non_finite_and_bins_triangle() {
        let mut b = Binner::new(16, 512);
        let mut s = StripScene::new();
        b.begin_contour();
        b.add(f32::NAN, 0.0, 10.0, 10.0);
        b.add(0.0, f32::INFINITY, 10.0, 10.0);
        b.add(-1e30, -1e30, 1e30, 1e30);
        b.add(10.0, 10.0, 20.0, 20.0);
        s.opaque_draw.push(0);
        b.bin(&mut s, 0, 64, 64, false);
        assert!(!s.cmd_tile.is_empty());
    }

    #[test]
    fn binner_zero_dimension_canvas_emits_nothing() {
        let mut b = Binner::new(16, 512);
        let mut s = StripScene::new();
        s.opaque_draw.push(0);
        b.begin_contour();
        b.add(-10.0, 0.0, 10.0, 50.0);
        b.bin(&mut s, 0, 0, 64, false);
        assert!(s.cmd_tile.is_empty());

        b.bin_rect(&mut s, 0, -10.0, 0.0, 10.0, 50.0, 0, 64);
        assert!(s.cmd_tile.is_empty());
    }
}
