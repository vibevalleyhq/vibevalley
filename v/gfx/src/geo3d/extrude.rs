//! ExtrudeGeometry (Three.js r180) and earcut 3.0 polygon triangulation in `f64`.

use std::f64::consts::PI;
use std::ops::{Add, Mul, Sub};

use crate::geo3d::geometry::{GeometryData, face_normals};

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Vec2 {
    pub x: f64,
    pub y: f64,
}

impl Vec2 {
    #[inline(always)]
    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }
}

impl Add for Vec2 {
    type Output = Self;
    #[inline(always)]
    fn add(self, rhs: Self) -> Self {
        Self::new(self.x + rhs.x, self.y + rhs.y)
    }
}

impl Sub for Vec2 {
    type Output = Self;
    #[inline(always)]
    fn sub(self, rhs: Self) -> Self {
        Self::new(self.x - rhs.x, self.y - rhs.y)
    }
}

impl Mul<f64> for Vec2 {
    type Output = Self;
    #[inline(always)]
    fn mul(self, rhs: f64) -> Self {
        Self::new(self.x * rhs, self.y * rhs)
    }
}

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct ExtrudeOptions {
    pub depth: f64,
    pub bevel_thickness: f64,
    pub bevel_size: f64,
    pub bevel_segments: usize,
}

/// `ExtrudeGeometry(new Shape(points), { depth, bevelEnabled, bevelThickness, bevelSize, bevelSegments }), steps = 1`.
pub fn extrude(outline: &[Vec2], opts: ExtrudeOptions) -> GeometryData {
    let bevel = opts.bevel_segments > 0;
    let bevel_segments = if bevel { opts.bevel_segments } else { 0 };
    let bevel_thickness = if bevel { opts.bevel_thickness } else { 0.0 };
    let bevel_size = if bevel { opts.bevel_size } else { 0.0 };
    let depth = opts.depth;
    let steps = 1usize;

    let mut vertices: Vec<Vec2> = Vec::with_capacity(outline.len());
    for &p in outline {
        if vertices.last() != Some(&p) {
            vertices.push(p);
        }
    }
    if area(&vertices) >= 0.0 {
        vertices.reverse();
    }
    merge_overlapping(&mut vertices);
    if vertices.is_empty() {
        return GeometryData::from_f64(Vec::new(), Vec::new(), Vec::new(), None);
    }

    let contour = &vertices;
    let vlen = contour.len();

    let bevel_vec = |p: Vec2, prev: Vec2, next: Vec2| -> Vec2 {
        let tx: f64;
        let ty: f64;
        let shrink: f64;
        let pvx = p.x - prev.x;
        let pvy = p.y - prev.y;
        let nvx = next.x - p.x;
        let nvy = next.y - p.y;
        let pv_len_sq = pvx * pvx + pvy * pvy;
        let collinear = pvx * nvy - pvy * nvx;
        if collinear.abs() > f64::EPSILON {
            let pv_len = pv_len_sq.sqrt();
            let nv_len = (nvx * nvx + nvy * nvy).sqrt();
            let psx = prev.x - pvy / pv_len;
            let psy = prev.y + pvx / pv_len;
            let nsx = next.x - nvy / nv_len;
            let nsy = next.y + nvx / nv_len;
            let sf = ((nsx - psx) * nvy - (nsy - psy) * nvx) / (pvx * nvy - pvy * nvx);
            tx = psx + pvx * sf - p.x;
            ty = psy + pvy * sf - p.y;
            let len_sq = tx * tx + ty * ty;
            if len_sq <= 2.0 {
                return Vec2::new(tx, ty);
            }
            shrink = (len_sq / 2.0).sqrt();
        } else {
            let mut same = false;
            if pvx > f64::EPSILON {
                if nvx > f64::EPSILON {
                    same = true;
                }
            } else if pvx < -f64::EPSILON {
                if nvx < -f64::EPSILON {
                    same = true;
                }
            } else if sign(pvy) == sign(nvy) {
                same = true;
            }
            if same {
                tx = -pvy;
                ty = pvx;
                shrink = pv_len_sq.sqrt();
            } else {
                tx = pvx;
                ty = pvy;
                shrink = (pv_len_sq / 2.0).sqrt();
            }
        }
        Vec2::new(tx / shrink, ty / shrink)
    };

    let moves: Vec<Vec2> = (0..vlen)
        .map(|i| bevel_vec(contour[i], contour[(i + vlen - 1) % vlen], contour[(i + 1) % vlen]))
        .collect();

    let mut placeholder = Vec::new();
    let scaled = |i: usize, s: f64| -> Vec2 { contour[i] + moves[i] * s };

    let faces: Vec<usize>;
    if bevel_segments == 0 {
        faces = Earcut::triangulate(contour);
    } else {
        let mut contracted = Vec::with_capacity(vlen);
        for b in 0..bevel_segments {
            let t = (b as f64) / (bevel_segments as f64);
            let z = bevel_thickness * (t * PI / 2.0).cos();
            let bs = bevel_size * (t * PI / 2.0).sin();
            for i in 0..vlen {
                let p = scaled(i, bs);
                placeholder.extend_from_slice(&[p.x, p.y, -z]);
                if t == 0.0 {
                    contracted.push(p);
                }
            }
        }
        faces = Earcut::triangulate(&contracted);
    }

    for i in 0..vlen {
        let p = if bevel { scaled(i, bevel_size) } else { contour[i] };
        placeholder.extend_from_slice(&[p.x, p.y, 0.0]);
    }
    for s in 1..=steps {
        for i in 0..vlen {
            let p = if bevel { scaled(i, bevel_size) } else { contour[i] };
            placeholder.extend_from_slice(&[p.x, p.y, depth / (steps as f64) * (s as f64)]);
        }
    }
    for b in (0..bevel_segments).rev() {
        let t = (b as f64) / (bevel_segments as f64);
        let z = bevel_thickness * (t * PI / 2.0).cos();
        let bs = bevel_size * (t * PI / 2.0).sin();
        for i in 0..vlen {
            let p = scaled(i, bs);
            placeholder.extend_from_slice(&[p.x, p.y, depth + z]);
        }
    }

    let mut out = Vec::new();
    let add = |index: usize, out: &mut Vec<f64>| {
        let start = index * 3;
        out.extend_from_slice(&placeholder[start..start + 3]);
    };

    if bevel {
        for f in (0..faces.len()).step_by(3) {
            add(faces[f + 2], &mut out);
            add(faces[f + 1], &mut out);
            add(faces[f], &mut out);
        }
        let offset = vlen * (steps + bevel_segments * 2);
        for f in (0..faces.len()).step_by(3) {
            add(faces[f] + offset, &mut out);
            add(faces[f + 1] + offset, &mut out);
            add(faces[f + 2] + offset, &mut out);
        }
    } else {
        for f in (0..faces.len()).step_by(3) {
            add(faces[f + 2], &mut out);
            add(faces[f + 1], &mut out);
            add(faces[f], &mut out);
        }
        for f in (0..faces.len()).step_by(3) {
            add(faces[f] + vlen * steps, &mut out);
            add(faces[f + 1] + vlen * steps, &mut out);
            add(faces[f + 2] + vlen * steps, &mut out);
        }
    }

    let mut i = vlen;
    while i > 0 {
        i -= 1;
        let j = i;
        let k = if i == 0 { vlen - 1 } else { i - 1 };
        for s in 0..(steps + bevel_segments * 2) {
            let a = j + vlen * s;
            let b = k + vlen * s;
            let c = k + vlen * (s + 1);
            let d = j + vlen * (s + 1);
            add(a, &mut out);
            add(b, &mut out);
            add(d, &mut out);
            add(b, &mut out);
            add(c, &mut out);
            add(d, &mut out);
        }
    }

    let stored: Vec<f64> = out.iter().map(|&v| (v as f32) as f64).collect();
    let normals = face_normals(&stored);
    let uvs = vec![0.0; out.len() / 3 * 2];
    GeometryData::from_f64(out, normals, uvs, None)
}

/// `ShapeUtils.area`: positive when counter-clockwise.
pub fn area(c: &[Vec2]) -> f64 {
    if c.is_empty() {
        return 0.0;
    }
    let mut a = 0.0;
    let mut p = c.len() - 1;
    for q in 0..c.len() {
        a += c[p].x * c[q].y - c[q].x * c[p].y;
        p = q;
    }
    a * 0.5
}

/// `ExtrudeGeometry`'s `mergeOverlappingPoints`.
pub fn merge_overlapping(points: &mut Vec<Vec2>) {
    if points.is_empty() {
        return;
    }
    let threshold_sq = 1e-10 * 1e-10;
    let mut prev = points[0];
    let mut i = 1usize;
    while !points.is_empty() && i <= points.len() {
        let ci = i % points.len();
        let cur = points[ci];
        let dx = cur.x - prev.x;
        let dy = cur.y - prev.y;
        let s = cur.x.abs().max(cur.y.abs()).max(prev.x.abs()).max(prev.y.abs());
        if dx * dx + dy * dy <= threshold_sq * s * s {
            points.remove(ci);
            continue;
        }
        prev = cur;
        i += 1;
    }
}

#[inline(always)]
fn sign(v: f64) -> f64 {
    if v > 0.0 {
        1.0
    } else if v < 0.0 {
        -1.0
    } else {
        v
    }
}

const NONE: usize = usize::MAX;

struct Node {
    i: usize,
    x: f64,
    y: f64,
    prev: usize,
    next: usize,
    z: i32,
    prev_z: usize,
    next_z: usize,
    steiner: bool,
}

/// `earcut 3.0` (mapbox, ISC), arena-backed for safe cyclic linked lists.
struct Earcut {
    nodes: Vec<Node>,
}

impl Earcut {
    fn triangulate(contour: &[Vec2]) -> Vec<usize> {
        let mut len = contour.len();
        if len > 2 && contour[len - 1] == contour[0] {
            len -= 1;
        }
        let mut data = Vec::with_capacity(len * 2);
        for p in &contour[..len] {
            data.push(p.x);
            data.push(p.y);
        }
        let mut ec = Self {
            nodes: Vec::with_capacity(len + 16),
        };
        let mut triangles = Vec::new();
        let outer = ec.linked_list(&data, 0, data.len(), true);
        if outer == NONE || ec.nodes[outer].next == ec.nodes[outer].prev {
            return triangles;
        }
        let mut min_x = 0.0;
        let mut min_y = 0.0;
        let mut inv_size = 0.0;
        if data.len() > 80 * 2 {
            min_x = f64::INFINITY;
            min_y = f64::INFINITY;
            let mut max_x = f64::NEG_INFINITY;
            let mut max_y = f64::NEG_INFINITY;
            for i in (2..data.len()).step_by(2) {
                let x = data[i];
                let y = data[i + 1];
                if x < min_x {
                    min_x = x;
                }
                if y < min_y {
                    min_y = y;
                }
                if x > max_x {
                    max_x = x;
                }
                if y > max_y {
                    max_y = y;
                }
            }
            inv_size = (max_x - min_x).max(max_y - min_y);
            inv_size = if inv_size != 0.0 { 32767.0 / inv_size } else { 0.0 };
        }
        ec.earcut_linked(outer, &mut triangles, min_x, min_y, inv_size, 0);
        triangles
    }

    fn linked_list(&mut self, data: &[f64], start: usize, end: usize, clockwise: bool) -> usize {
        let mut last = NONE;
        if clockwise == (signed_area(data, start, end) > 0.0) {
            for i in (start..end).step_by(2) {
                last = self.insert(i / 2, data[i], data[i + 1], last);
            }
        } else {
            let mut i = end;
            while i > start {
                i -= 2;
                last = self.insert(i / 2, data[i], data[i + 1], last);
            }
        }
        if last != NONE && self.equals(last, self.nodes[last].next) {
            self.remove(last);
            last = self.nodes[last].next;
        }
        last
    }

    fn filter_points(&mut self, start: usize, end0: usize) -> usize {
        if start == NONE {
            return NONE;
        }
        let mut end = if end0 == NONE { start } else { end0 };
        let mut p = start;
        loop {
            let mut again = false;
            let next = self.nodes[p].next;
            let prev = self.nodes[p].prev;
            if !self.nodes[p].steiner && (self.equals(p, next) || self.area(prev, p, next) == 0.0) {
                self.remove(p);
                p = prev;
                end = p;
                if p == self.nodes[p].next {
                    break;
                }
                again = true;
            } else {
                p = next;
            }
            if !again && p == end {
                break;
            }
        }
        end
    }

    fn earcut_linked(&mut self, start: usize, triangles: &mut Vec<usize>, min_x: f64, min_y: f64, inv_size: f64, pass: usize) {
        let mut ear = start;
        if pass == 0 && inv_size != 0.0 {
            self.index_curve(ear, min_x, min_y, inv_size);
        }
        let mut stop = ear;
        while self.nodes[ear].prev != self.nodes[ear].next {
            let prev = self.nodes[ear].prev;
            let next = self.nodes[ear].next;
            let is_ear = if inv_size != 0.0 {
                self.is_ear_hashed(ear, min_x, min_y, inv_size)
            } else {
                self.is_ear(ear)
            };
            if is_ear {
                triangles.extend_from_slice(&[self.nodes[prev].i, self.nodes[ear].i, self.nodes[next].i]);
                self.remove(ear);
                ear = self.nodes[next].next;
                stop = ear;
                continue;
            }
            ear = next;
            if ear == stop {
                if pass == 0 {
                    let e = self.filter_points(ear, NONE);
                    if e != NONE {
                        self.earcut_linked(e, triangles, min_x, min_y, inv_size, 1);
                    }
                } else if pass == 1 {
                    let filtered = self.filter_points(ear, NONE);
                    if filtered != NONE {
                        let e = self.cure_local_intersections(filtered, triangles);
                        if e != NONE {
                            self.earcut_linked(e, triangles, min_x, min_y, inv_size, 2);
                        }
                    }
                } else if pass == 2 {
                    self.split_earcut(ear, triangles, min_x, min_y, inv_size);
                }
                break;
            }
        }
    }

    fn is_ear(&self, ear: usize) -> bool {
        let a = self.nodes[ear].prev;
        let b = ear;
        let c = self.nodes[ear].next;
        if self.area(a, b, c) >= 0.0 {
            return false;
        }
        let ax = self.nodes[a].x;
        let ay = self.nodes[a].y;
        let bx = self.nodes[b].x;
        let by = self.nodes[b].y;
        let cx = self.nodes[c].x;
        let cy = self.nodes[c].y;
        let x0 = ax.min(bx).min(cx);
        let y0 = ay.min(by).min(cy);
        let x1 = ax.max(bx).max(cx);
        let y1 = ay.max(by).max(cy);
        let mut p = self.nodes[c].next;
        while p != a {
            let px = self.nodes[p].x;
            let py = self.nodes[p].y;
            if px >= x0
                && px <= x1
                && py >= y0
                && py <= y1
                && point_in_triangle_except_first(ax, ay, bx, by, cx, cy, px, py)
                && self.area(self.nodes[p].prev, p, self.nodes[p].next) >= 0.0
            {
                return false;
            }
            p = self.nodes[p].next;
        }
        true
    }

    fn is_ear_hashed(&self, ear: usize, min_x: f64, min_y: f64, inv_size: f64) -> bool {
        let a = self.nodes[ear].prev;
        let b = ear;
        let c = self.nodes[ear].next;
        if self.area(a, b, c) >= 0.0 {
            return false;
        }
        let ax = self.nodes[a].x;
        let ay = self.nodes[a].y;
        let bx = self.nodes[b].x;
        let by = self.nodes[b].y;
        let cx = self.nodes[c].x;
        let cy = self.nodes[c].y;
        let x0 = ax.min(bx).min(cx);
        let y0 = ay.min(by).min(cy);
        let x1 = ax.max(bx).max(cx);
        let y1 = ay.max(by).max(cy);
        let min_z = z_order(x0, y0, min_x, min_y, inv_size);
        let max_z = z_order(x1, y1, min_x, min_y, inv_size);
        let mut p = self.nodes[ear].prev_z;
        let mut n = self.nodes[ear].next_z;
        let blocks = |q: usize| -> bool {
            let qx = self.nodes[q].x;
            let qy = self.nodes[q].y;
            qx >= x0
                && qx <= x1
                && qy >= y0
                && qy <= y1
                && q != a
                && q != c
                && point_in_triangle_except_first(ax, ay, bx, by, cx, cy, qx, qy)
                && self.area(self.nodes[q].prev, q, self.nodes[q].next) >= 0.0
        };
        while p != NONE && self.nodes[p].z >= min_z && n != NONE && self.nodes[n].z <= max_z {
            if blocks(p) {
                return false;
            }
            p = self.nodes[p].prev_z;
            if blocks(n) {
                return false;
            }
            n = self.nodes[n].next_z;
        }
        while p != NONE && self.nodes[p].z >= min_z {
            if blocks(p) {
                return false;
            }
            p = self.nodes[p].prev_z;
        }
        while n != NONE && self.nodes[n].z <= max_z {
            if blocks(n) {
                return false;
            }
            n = self.nodes[n].next_z;
        }
        true
    }

    fn cure_local_intersections(&mut self, start0: usize, triangles: &mut Vec<usize>) -> usize {
        let mut start = start0;
        let mut p = start;
        loop {
            let a = self.nodes[p].prev;
            let p_next = self.nodes[p].next;
            let b = self.nodes[p_next].next;
            if !self.equals(a, b) && self.intersects(a, p, p_next, b) && self.locally_inside(a, b) && self.locally_inside(b, a) {
                triangles.extend_from_slice(&[self.nodes[a].i, self.nodes[p].i, self.nodes[b].i]);
                self.remove(p);
                self.remove(p_next);
                p = b;
                start = b;
            }
            p = self.nodes[p].next;
            if p == start {
                break;
            }
        }
        self.filter_points(p, NONE)
    }

    fn split_earcut(&mut self, start: usize, triangles: &mut Vec<usize>, min_x: f64, min_y: f64, inv_size: f64) {
        let mut a = start;
        loop {
            let mut b = self.nodes[self.nodes[a].next].next;
            while b != self.nodes[a].prev {
                if self.nodes[a].i != self.nodes[b].i && self.is_valid_diagonal(a, b) {
                    let c = self.split_polygon(a, b);
                    let a2 = self.filter_points(a, self.nodes[a].next);
                    let c2 = self.filter_points(c, self.nodes[c].next);
                    if a2 != NONE {
                        self.earcut_linked(a2, triangles, min_x, min_y, inv_size, 0);
                    }
                    if c2 != NONE {
                        self.earcut_linked(c2, triangles, min_x, min_y, inv_size, 0);
                    }
                    return;
                }
                b = self.nodes[b].next;
            }
            a = self.nodes[a].next;
            if a == start {
                break;
            }
        }
    }

    fn index_curve(&mut self, start: usize, min_x: f64, min_y: f64, inv_size: f64) {
        let mut p = start;
        loop {
            if self.nodes[p].z == 0 {
                self.nodes[p].z = z_order(self.nodes[p].x, self.nodes[p].y, min_x, min_y, inv_size);
            }
            let prev = self.nodes[p].prev;
            let next = self.nodes[p].next;
            self.nodes[p].prev_z = prev;
            self.nodes[p].next_z = next;
            p = next;
            if p == start {
                break;
            }
        }
        let pz = self.nodes[p].prev_z;
        if pz != NONE {
            self.nodes[pz].next_z = NONE;
        }
        self.nodes[p].prev_z = NONE;
        self.sort_linked(p);
    }

    fn sort_linked(&mut self, list0: usize) -> usize {
        let mut list = list0;
        let mut in_size = 1usize;
        loop {
            let mut p = list;
            list = NONE;
            let mut tail = NONE;
            let mut num_merges = 0usize;
            while p != NONE {
                num_merges += 1;
                let mut q = p;
                let mut p_size = 0usize;
                for _ in 0..in_size {
                    p_size += 1;
                    q = self.nodes[q].next_z;
                    if q == NONE {
                        break;
                    }
                }
                let mut q_size = in_size;
                while p_size > 0 || (q_size > 0 && q != NONE) {
                    let e;
                    if p_size != 0 && (q_size == 0 || q == NONE || self.nodes[p].z <= self.nodes[q].z) {
                        e = p;
                        p = self.nodes[p].next_z;
                        p_size -= 1;
                    } else {
                        e = q;
                        q = self.nodes[q].next_z;
                        q_size -= 1;
                    }
                    if tail != NONE {
                        self.nodes[tail].next_z = e;
                    } else {
                        list = e;
                    }
                    self.nodes[e].prev_z = tail;
                    tail = e;
                }
                p = q;
            }
            if tail != NONE {
                self.nodes[tail].next_z = NONE;
            }
            in_size *= 2;
            if num_merges <= 1 {
                break;
            }
        }
        list
    }

    fn is_valid_diagonal(&self, a: usize, b: usize) -> bool {
        let a_next = self.nodes[a].next;
        let a_prev = self.nodes[a].prev;
        let b_next = self.nodes[b].next;
        let b_prev = self.nodes[b].prev;
        self.nodes[a_next].i != self.nodes[b].i
            && self.nodes[a_prev].i != self.nodes[b].i
            && !self.intersects_polygon(a, b)
            && (self.locally_inside(a, b)
                && self.locally_inside(b, a)
                && self.middle_inside(a, b)
                && (self.area(a_prev, a, b_prev) != 0.0 || self.area(a, b_prev, b) != 0.0)
                || self.equals(a, b) && self.area(a_prev, a, a_next) > 0.0 && self.area(b_prev, b, b_next) > 0.0)
    }

    #[inline(always)]
    fn area(&self, p: usize, q: usize, r: usize) -> f64 {
        let pn = &self.nodes[p];
        let qn = &self.nodes[q];
        let rn = &self.nodes[r];
        (qn.y - pn.y) * (rn.x - qn.x) - (qn.x - pn.x) * (rn.y - qn.y)
    }

    #[inline(always)]
    fn equals(&self, a: usize, b: usize) -> bool {
        self.nodes[a].x == self.nodes[b].x && self.nodes[a].y == self.nodes[b].y
    }

    fn intersects(&self, p1: usize, q1: usize, p2: usize, q2: usize) -> bool {
        let o1 = sgn(self.area(p1, q1, p2));
        let o2 = sgn(self.area(p1, q1, q2));
        let o3 = sgn(self.area(p2, q2, p1));
        let o4 = sgn(self.area(p2, q2, q1));
        if o1 != o2 && o3 != o4 {
            return true;
        }
        if o1 == 0 && self.on_segment(p1, p2, q1) {
            return true;
        }
        if o2 == 0 && self.on_segment(p1, q2, q1) {
            return true;
        }
        if o3 == 0 && self.on_segment(p2, p1, q2) {
            return true;
        }
        if o4 == 0 && self.on_segment(p2, q1, q2) {
            return true;
        }
        false
    }

    fn on_segment(&self, p: usize, q: usize, r: usize) -> bool {
        let pn = &self.nodes[p];
        let qn = &self.nodes[q];
        let rn = &self.nodes[r];
        qn.x <= pn.x.max(rn.x) && qn.x >= pn.x.min(rn.x) && qn.y <= pn.y.max(rn.y) && qn.y >= pn.y.min(rn.y)
    }

    fn intersects_polygon(&self, a: usize, b: usize) -> bool {
        let mut p = a;
        loop {
            let p_next = self.nodes[p].next;
            if self.nodes[p].i != self.nodes[a].i
                && self.nodes[p_next].i != self.nodes[a].i
                && self.nodes[p].i != self.nodes[b].i
                && self.nodes[p_next].i != self.nodes[b].i
                && self.intersects(p, p_next, a, b)
            {
                return true;
            }
            p = p_next;
            if p == a {
                break;
            }
        }
        false
    }

    fn locally_inside(&self, a: usize, b: usize) -> bool {
        let prev = self.nodes[a].prev;
        let next = self.nodes[a].next;
        if self.area(prev, a, next) < 0.0 {
            self.area(a, b, next) >= 0.0 && self.area(a, prev, b) >= 0.0
        } else {
            self.area(a, b, prev) < 0.0 || self.area(a, next, b) < 0.0
        }
    }

    fn middle_inside(&self, a: usize, b: usize) -> bool {
        let mut p = a;
        let mut inside = false;
        let px = (self.nodes[a].x + self.nodes[b].x) / 2.0;
        let py = (self.nodes[a].y + self.nodes[b].y) / 2.0;
        loop {
            let next = self.nodes[p].next;
            let p_x = self.nodes[p].x;
            let p_y = self.nodes[p].y;
            let n_x = self.nodes[next].x;
            let n_y = self.nodes[next].y;
            if (p_y > py) != (n_y > py) && n_y != p_y && px < (n_x - p_x) * (py - p_y) / (n_y - p_y) + p_x {
                inside = !inside;
            }
            p = next;
            if p == a {
                break;
            }
        }
        inside
    }

    fn split_polygon(&mut self, a: usize, b: usize) -> usize {
        let a2 = self.nodes.len();
        self.nodes.push(Node {
            i: self.nodes[a].i,
            x: self.nodes[a].x,
            y: self.nodes[a].y,
            prev: NONE,
            next: NONE,
            z: 0,
            prev_z: NONE,
            next_z: NONE,
            steiner: false,
        });
        let b2 = self.nodes.len();
        self.nodes.push(Node {
            i: self.nodes[b].i,
            x: self.nodes[b].x,
            y: self.nodes[b].y,
            prev: NONE,
            next: NONE,
            z: 0,
            prev_z: NONE,
            next_z: NONE,
            steiner: false,
        });
        let an = self.nodes[a].next;
        let bp = self.nodes[b].prev;
        self.nodes[a].next = b;
        self.nodes[b].prev = a;
        self.nodes[a2].next = an;
        self.nodes[an].prev = a2;
        self.nodes[b2].next = a2;
        self.nodes[a2].prev = b2;
        self.nodes[bp].next = b2;
        self.nodes[b2].prev = bp;
        b2
    }

    fn insert(&mut self, i: usize, x: f64, y: f64, last: usize) -> usize {
        let p = self.nodes.len();
        self.nodes.push(Node {
            i,
            x,
            y,
            prev: p,
            next: p,
            z: 0,
            prev_z: NONE,
            next_z: NONE,
            steiner: false,
        });
        if last != NONE {
            let ln = self.nodes[last].next;
            self.nodes[p].next = ln;
            self.nodes[p].prev = last;
            self.nodes[ln].prev = p;
            self.nodes[last].next = p;
        }
        p
    }

    fn remove(&mut self, p: usize) {
        let next = self.nodes[p].next;
        let prev = self.nodes[p].prev;
        self.nodes[next].prev = prev;
        self.nodes[prev].next = next;
        let prev_z = self.nodes[p].prev_z;
        let next_z = self.nodes[p].next_z;
        if prev_z != NONE {
            self.nodes[prev_z].next_z = next_z;
        }
        if next_z != NONE {
            self.nodes[next_z].prev_z = prev_z;
        }
    }
}

#[inline(always)]
fn z_order(x0: f64, y0: f64, min_x: f64, min_y: f64, inv_size: f64) -> i32 {
    let mut x = ((x0 - min_x) * inv_size) as i64 as i32;
    let mut y = ((y0 - min_y) * inv_size) as i64 as i32;
    x = (x | (x << 8)) & 0x00FF_00FF;
    x = (x | (x << 4)) & 0x0F0F_0F0F;
    x = (x | (x << 2)) & 0x3333_3333;
    x = (x | (x << 1)) & 0x5555_5555;
    y = (y | (y << 8)) & 0x00FF_00FF;
    y = (y | (y << 4)) & 0x0F0F_0F0F;
    y = (y | (y << 2)) & 0x3333_3333;
    y = (y | (y << 1)) & 0x5555_5555;
    x | (y << 1)
}

#[inline(always)]
#[allow(clippy::too_many_arguments)]
fn point_in_triangle(ax: f64, ay: f64, bx: f64, by: f64, cx: f64, cy: f64, px: f64, py: f64) -> bool {
    (cx - px) * (ay - py) >= (ax - px) * (cy - py) && (ax - px) * (by - py) >= (bx - px) * (ay - py) && (bx - px) * (cy - py) >= (cx - px) * (by - py)
}

#[inline(always)]
#[allow(clippy::too_many_arguments)]
fn point_in_triangle_except_first(ax: f64, ay: f64, bx: f64, by: f64, cx: f64, cy: f64, px: f64, py: f64) -> bool {
    !(ax == px && ay == py) && point_in_triangle(ax, ay, bx, by, cx, cy, px, py)
}

#[inline(always)]
fn sgn(v: f64) -> i32 {
    if v > 0.0 {
        1
    } else if v < 0.0 {
        -1
    } else {
        0
    }
}

fn signed_area(data: &[f64], start: usize, end: usize) -> f64 {
    let mut sum = 0.0;
    let mut j = end - 2;
    for i in (start..end).step_by(2) {
        sum += (data[j] - data[i]) * (data[i + 1] + data[j + 1]);
        j = i;
    }
    sum
}
