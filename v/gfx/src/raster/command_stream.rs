//! Command stream queue, per-canvas Slot state buffers, filter/mask orchestration, and opcode dispatch.
//!
//! Owns the `1 << 20` `f64` queue exposed directly to QuickJS as a `Float64Array`, per-canvas `Slot` state
//! buffers, `stacks`, `roots`, `effectsPending`, `maskStacks`, `activeTarget`, and bounds helpers.
//! Arithmetic avoids `.mul_add()` so FMA contraction never diverges from Swift IEEE-754 operations.

use std::collections::{HashMap, HashSet};
use std::ffi::c_void;
use std::ptr;

use crate::marks::specks::{GRANULE_PATH_STRIDE, generate_grain_specks, generate_granules};

use crate::raster::lines::{MAX_CAPSULE_DOUBLES, prepare_line_capsule, transform_scale};
use crate::raster::protocol::{
    BlendMode, FillRule, GroupFlag, ImageKind, LineJoin, MaskKind, MaskMode, Op, PaintKind, PathVerb, RectKind, RibbonCap, at, run_size, slot,
};
use crate::raster::replay::{CgRect, FilterStep, FilterStepKey, ReplayScratch, ShadowSpec, filter_margin, filter_sigma, filter_spread};

pub const QUEUE_CAPACITY: usize = 1 << 20;
pub const MAX_STRING_INDEX: usize = 1 << 20;

/// Callbacks into Swift `GPUPainter` / `CommandStream` for Metal, CoreText, and batch handles.
#[repr(C)]
#[derive(Clone, Copy)]
pub struct StreamCallbacks {
    pub ctx: *mut c_void,
    pub canvas_count: extern "C" fn(*mut c_void) -> usize,
    pub canvas_size: extern "C" fn(*mut c_void, usize, *mut i32, *mut i32) -> bool,
    pub canvas_add: extern "C" fn(*mut c_void, i32, i32) -> usize,
    pub canvas_release: extern "C" fn(*mut c_void, usize),
    pub save: extern "C" fn(*mut c_void, usize),
    pub restore: extern "C" fn(*mut c_void, usize),
    pub gradient: extern "C" fn(*mut c_void, usize, i32, *const f64, *const f64, usize),
    pub fill: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
    pub stroke: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
    pub clip: extern "C" fn(*mut c_void, usize, *const f64, usize, bool),
    pub rect: extern "C" fn(*mut c_void, usize, f64, f64, f64, f64, i32),
    pub draw_image: extern "C" fn(*mut c_void, usize, i32, usize, f64, f64, f64, f64, f64, f64, f64, f64),
    pub ribbon: extern "C" fn(*mut c_void, usize, *const f64, usize, i32),
    pub draw_text: extern "C" fn(*mut c_void, usize, usize, f64, f64, f64, bool),
    pub text_bounds: extern "C" fn(*mut c_void, usize, usize, f64, f64, bool, *mut CgRect) -> bool,
    pub draw_cel: extern "C" fn(*mut c_void, usize, *const f64),
    pub draw_wob: extern "C" fn(*mut c_void, usize, *const f64),
    pub line_batch: extern "C" fn(*mut c_void, usize, *mut *const f32, *mut usize) -> bool,
    pub disc_batch: extern "C" fn(*mut c_void, usize, *mut *const f32, *mut usize) -> bool,
    pub draw_discs: extern "C" fn(*mut c_void, usize, usize, usize, usize),
    pub blur: extern "C" fn(*mut c_void, usize, f64, bool, f64, f64, f64, f64),
    pub color_filter: extern "C" fn(*mut c_void, usize, *const f64, usize),
    pub apply_mask: extern "C" fn(*mut c_void, usize, usize, *const f64, f64, f64, i32),
}

#[derive(Clone, Copy, Debug)]
struct MaskFrame {
    dst_id: usize,
    off_id: usize,
    w: i32,
    h: i32,
    kind: MaskKind,
    mask_id: usize,
    mode: MaskMode,
    mask_w: f64,
    mask_h: f64,
    transform: [f64; 6],
}

#[derive(Clone, Copy, Debug)]
struct ScratchCanvas {
    id: usize,
    w: i32,
    h: i32,
}

/// Rust-owned execution state for `@dolly/graphics/draw`'s command stream.
pub struct CommandStream {
    pub queue: Box<[f64]>,
    pub paint_st: *mut f64,
    pub states: Vec<Option<Box<[f64; slot::STATE_SIZE]>>>,
    pub stacks: HashMap<usize, Vec<f64>>,
    pub roots: HashMap<usize, [f64; 6]>,
    pub effects_pending: HashSet<usize>,
    pub loaded: isize,
    pub dirty: bool,
    pub pending: bool,
    pub filter_chains: Vec<Vec<FilterStep>>,
    pub filter_ids: HashMap<Vec<FilterStepKey>, usize>,
    scratches: [Option<ScratchCanvas>; 2],
    mask_stacks: HashMap<usize, Vec<MaskFrame>>,
    active_target: HashMap<usize, usize>,
    mask_pool: Vec<(usize, i32, i32)>,
    scratch_wob: Vec<f64>,
    scratch_specks: Vec<f64>,
    scratch_color_matrices: Vec<f64>,
    pub replay_scratch: ReplayScratch,
}

/// Safe `Double -> Int` conversion matching Swift `CommandStream.safeInt`.
#[inline(always)]
pub fn safe_int(x: f64) -> Option<i64> {
    const LIMIT: f64 = (1i64 << 52) as f64;
    if x.is_finite() && x >= -LIMIT && x <= LIMIT { Some(x as i64) } else { None }
}

#[inline(always)]
fn safe_usize(x: f64) -> Option<usize> {
    safe_int(x).and_then(|v| usize::try_from(v).ok())
}

/// Conservative bounding box of a path's points and control points.
pub fn path_bounds(b: &[f64]) -> Option<CgRect> {
    let mut x0 = f64::INFINITY;
    let mut y0 = f64::INFINITY;
    let mut x1 = f64::NEG_INFINITY;
    let mut y1 = f64::NEG_INFINITY;
    let mut i = 0;
    let mut add = |k: usize| {
        x0 = x0.min(b[k]);
        y0 = y0.min(b[k + 1]);
        x1 = x1.max(b[k]);
        y1 = y1.max(b[k + 1]);
    };
    while i < b.len() {
        let Some(verb) = PathVerb::from_i32(b[i] as i32) else {
            return None;
        };
        match verb {
            PathVerb::Move | PathVerb::Line => {
                if i + 2 >= b.len() {
                    return None;
                }
                add(i + 1);
                i += 3;
            }
            PathVerb::Quad => {
                if i + 4 >= b.len() {
                    return None;
                }
                add(i + 1);
                add(i + 3);
                i += 5;
            }
            PathVerb::Cubic => {
                if i + 6 >= b.len() {
                    return None;
                }
                add(i + 1);
                add(i + 3);
                add(i + 5);
                i += 7;
            }
            PathVerb::Close => i += 1,
        }
    }
    if x0 <= x1 && y0 <= y1 {
        Some(CgRect::new(x0, y0, x1 - x0, y1 - y0))
    } else {
        None
    }
}

/// Grows a bounding box by what a stroke adds to it.
#[inline(always)]
pub fn stroked_bounds(r: Option<CgRect>, s: &[f64; slot::STATE_SIZE]) -> Option<CgRect> {
    let r = r?;
    let half = s[slot::LINE_WIDTH] / 2.0;
    let join = if s[slot::LINE_JOIN] == LineJoin::Miter.value() {
        s[slot::MITER_LIMIT].max(1.5)
    } else {
        1.5
    };
    let grow = half * join + 1.0;
    Some(r.inset_by(-grow, -grow))
}

/// Conservative user-space bounds of a variable-width ribbon `(x, y, w) * n`.
pub fn ribbon_bounds(pts: &[f64], n: usize) -> Option<CgRect> {
    if n == 0 || pts.len() < n * 3 {
        return None;
    }
    let mut x0 = f64::INFINITY;
    let mut y0 = f64::INFINITY;
    let mut x1 = f64::NEG_INFINITY;
    let mut y1 = f64::NEG_INFINITY;
    for k in 0..n {
        let base = k * 3;
        let x = pts[base];
        let y = pts[base + 1];
        let r = pts[base + 2].max(0.0);
        x0 = x0.min(x - r);
        y0 = y0.min(y - r);
        x1 = x1.max(x + r);
        y1 = y1.max(y + r);
    }
    if x0 <= x1 && y0 <= y1 {
        Some(CgRect::new(x0, y0, x1 - x0, y1 - y0))
    } else {
        None
    }
}

/// User-space bounds of `count` discs from `first`.
pub unsafe fn discs_bounds(data: *const f32, first: usize, count: usize) -> Option<CgRect> {
    if data.is_null() || count == 0 {
        return None;
    }
    let mut x0 = f64::INFINITY;
    let mut y0 = f64::INFINITY;
    let mut x1 = f64::NEG_INFINITY;
    let mut y1 = f64::NEG_INFINITY;
    for k in first..(first + count) {
        let p = unsafe { data.add(k * 8) };
        let x = unsafe { *p } as f64;
        let y = unsafe { *p.add(1) } as f64;
        let r = unsafe { *p.add(2) } as f64;
        let a = unsafe { *p.add(7) } as f64;
        if !(r > 0.0 && a > 0.0 && x.is_finite() && y.is_finite() && r.is_finite()) {
            continue;
        }
        x0 = x0.min(x - r);
        y0 = y0.min(y - r);
        x1 = x1.max(x + r);
        y1 = y1.max(y + r);
    }
    if x0 <= x1 && y0 <= y1 {
        Some(CgRect::new(x0, y0, x1 - x0, y1 - y0))
    } else {
        None
    }
}

impl CommandStream {
    pub fn new(paint_st: *mut f64) -> Self {
        let mut filter_ids = HashMap::new();
        filter_ids.insert(Vec::new(), 0);
        Self {
            queue: vec![0.0; QUEUE_CAPACITY].into_boxed_slice(),
            paint_st,
            states: Vec::new(),
            stacks: HashMap::new(),
            roots: HashMap::new(),
            effects_pending: HashSet::new(),
            loaded: -1,
            dirty: false,
            pending: false,
            filter_chains: vec![Vec::new()],
            filter_ids,
            scratches: [None, None],
            mask_stacks: HashMap::new(),
            active_target: HashMap::new(),
            mask_pool: Vec::new(),
            scratch_wob: Vec::with_capacity(256),
            scratch_specks: Vec::with_capacity(256),
            scratch_color_matrices: Vec::with_capacity(64),
            replay_scratch: ReplayScratch::default(),
        }
    }

    #[inline(always)]
    pub fn queue_ptr(&mut self) -> *mut f64 {
        self.queue.as_mut_ptr()
    }

    #[inline(always)]
    pub fn state_mut(&mut self, id: usize) -> &mut [f64; slot::STATE_SIZE] {
        if id >= self.states.len() {
            self.states.resize_with(id + 1, || None);
        }
        self.states[id].get_or_insert_with(|| Box::new(slot::INITIAL)).as_mut()
    }

    #[inline(always)]
    pub fn state_ptr(&mut self, id: usize) -> *mut f64 {
        self.state_mut(id).as_mut_ptr()
    }

    #[inline(always)]
    pub fn resolve_target(&self, id: usize) -> usize {
        self.active_target.get(&id).copied().unwrap_or(id)
    }

    #[inline(always)]
    pub fn filter_at(&mut self, id: usize) -> usize {
        let f = safe_int(self.state_mut(id)[slot::FILTER]).unwrap_or(0);
        if f > 0 && (f as usize) < self.filter_chains.len() { f as usize } else { 0 }
    }

    pub fn register_filter(&mut self, steps: Vec<FilterStep>) -> usize {
        let key: Vec<FilterStepKey> = steps.iter().map(FilterStep::key).collect();
        if let Some(&id) = self.filter_ids.get(&key) {
            return id;
        }
        let id = self.filter_chains.len();
        self.filter_chains.push(steps);
        self.filter_ids.insert(key, id);
        id
    }

    #[inline(always)]
    pub fn load(&mut self, id: usize) {
        let src = self.state_mut(id).as_ptr();
        if !self.paint_st.is_null() {
            unsafe {
                ptr::copy_nonoverlapping(src, self.paint_st, slot::STATE_SIZE);
            }
        }
        self.loaded = id as isize;
        self.dirty = false;
    }

    #[inline(always)]
    pub fn use_canvas(&mut self, id: usize) {
        if (id as isize) != self.loaded || self.dirty {
            self.load(id);
        }
    }

    pub fn push(&mut self, id: usize) {
        let snapshot = *self.state_mut(id);
        self.stacks.entry(id).or_default().extend_from_slice(&snapshot);
    }

    pub fn pop(&mut self, id: usize) {
        let Some(stack) = self.stacks.get_mut(&id) else {
            return;
        };
        if stack.len() < slot::STATE_SIZE {
            return;
        }
        let start = stack.len() - slot::STATE_SIZE;
        let mut restored = [0.0; slot::STATE_SIZE];
        restored.copy_from_slice(&stack[start..]);
        stack.truncate(start);
        *self.state_mut(id) = restored;
    }

    pub fn free_state(&mut self, id: usize, cb: Option<&StreamCallbacks>) {
        if let Some(cb) = cb {
            self.drop_masks(id, cb);
        } else {
            self.mask_stacks.remove(&id);
            self.active_target.remove(&id);
        }
        if id < self.states.len() {
            self.states[id] = None;
        }
        self.stacks.remove(&id);
        self.roots.remove(&id);
        self.effects_pending.remove(&id);
        if self.loaded == id as isize {
            self.loaded = -1;
        }
    }

    fn take_mask_canvas(&mut self, w: i32, h: i32, cb: &StreamCallbacks) -> usize {
        let id = if let Some(idx) = self.mask_pool.iter().position(|&(_, cw, ch)| cw == w && ch == h) {
            self.mask_pool.remove(idx).0
        } else {
            (cb.canvas_add)(cb.ctx, w, h)
        };
        *self.state_mut(id) = slot::INITIAL;
        self.load(id);
        (cb.rect)(cb.ctx, id, 0.0, 0.0, w as f64, h as f64, RectKind::Clear as i32);
        id
    }

    fn return_mask_canvas(&mut self, id: usize, w: i32, h: i32, cb: &StreamCallbacks) {
        while self.stacks.get(&id).is_some_and(|st| st.len() >= slot::STATE_SIZE) {
            self.pop(id);
            (cb.restore)(cb.ctx, id);
        }
        self.stacks.remove(&id);
        self.roots.remove(&id);
        self.effects_pending.remove(&id);
        if self.mask_pool.len() < 8 {
            self.mask_pool.push((id, w, h));
        } else {
            (cb.canvas_release)(cb.ctx, id);
            self.free_state(id, Some(cb));
        }
    }

    fn drop_masks(&mut self, raw_id: usize, cb: &StreamCallbacks) {
        if let Some(mut frames) = self.mask_stacks.remove(&raw_id) {
            while let Some(frame) = frames.pop() {
                self.return_mask_canvas(frame.off_id, frame.w, frame.h, cb);
            }
        }
        self.active_target.remove(&raw_id);
    }

    #[inline(always)]
    pub fn composite_state(&mut self, id: usize, alpha: f64, blend: f64) {
        let mut pending = self.pending;
        let s = self.state_mut(id);
        let ga = s[slot::GROUP_ALPHA] * alpha;
        put_slot(s, slot::GLOBAL_ALPHA, ga, &mut pending);
        let b = if blend < 0.0 { s[slot::GROUP_BLEND] } else { blend };
        put_slot(s, slot::COMPOSITE, b, &mut pending);
        self.pending = pending;
    }

    #[inline(always)]
    fn paint_slot(&mut self, id: usize, k: usize, p: &[f64]) {
        let mut pending = self.pending;
        let s = self.state_mut(id);
        put_slot(s, k, p[0], &mut pending);
        if p[0] == PaintKind::Color.value() {
            put_slot(s, k + 1, p[1], &mut pending);
            put_slot(s, k + 2, p[2], &mut pending);
            put_slot(s, k + 3, p[3], &mut pending);
            put_slot(s, k + 4, p[4], &mut pending);
        } else {
            put_slot(s, k + 5, p[1], &mut pending);
        }
        self.pending = pending;
    }

    #[inline(always)]
    fn line_slot(&mut self, id: usize, width: f64, cap: f64, join: f64, miter: f64) {
        let mut pending = self.pending;
        let s = self.state_mut(id);
        put_slot(s, slot::LINE_WIDTH, width, &mut pending);
        put_slot(s, slot::LINE_CAP, cap, &mut pending);
        put_slot(s, slot::LINE_JOIN, join, &mut pending);
        put_slot(s, slot::MITER_LIMIT, miter, &mut pending);
        self.pending = pending;
    }

    #[inline(always)]
    fn dash_slot(&mut self, id: usize, offset: f64, d: &[f64]) {
        let mut pending = self.pending;
        let s = self.state_mut(id);
        put_slot(s, slot::LINE_DASH_OFFSET, offset, &mut pending);
        put_slot(s, slot::DASH_COUNT, d.len() as f64, &mut pending);
        for (j, &val) in d.iter().enumerate() {
            if slot::DASHES + j < slot::STATE_SIZE {
                put_slot(s, slot::DASHES + j, val, &mut pending);
            }
        }
        self.pending = pending;
    }

    #[inline(always)]
    fn touched(&mut self, id: usize) {
        self.pending = false;
        if (id as isize) == self.loaded {
            self.dirty = true;
        }
    }

    #[inline(always)]
    pub fn changed(&mut self, id: usize) {
        if self.pending {
            self.pending = false;
            if (id as isize) == self.loaded {
                self.dirty = true;
            }
        }
    }

    #[inline(always)]
    pub fn end_drawing(&mut self, id: usize) {
        if self.effects_pending.remove(&id) {
            self.state_mut(id)[slot::FILTER] = 0.0;
            self.touched(id);
        }
    }

    fn scratch(&mut self, w: i32, h: i32, slot_idx: usize, clearing: Option<CgRect>, cb: &StreamCallbacks) -> usize {
        let id = if let Some(c) = self.scratches[slot_idx]
            && c.w == w
            && c.h == h
        {
            c.id
        } else {
            if let Some(old) = self.scratches[slot_idx] {
                (cb.canvas_release)(cb.ctx, old.id);
                self.free_state(old.id, Some(cb));
            }
            let new_id = (cb.canvas_add)(cb.ctx, w, h);
            self.scratches[slot_idx] = Some(ScratchCanvas { id: new_id, w, h });
            new_id
        };
        *self.state_mut(id) = slot::INITIAL;
        self.load(id);
        let r = clearing.unwrap_or_else(|| CgRect::new(0.0, 0.0, w as f64, h as f64));
        (cb.rect)(cb.ctx, id, r.x, r.y, r.w, r.h, RectKind::Clear as i32);
        id
    }

    pub fn prepare_filtered_layer(
        &mut self,
        id: usize,
        filter_idx: usize,
        bounds: Option<CgRect>,
        cb: &StreamCallbacks,
    ) -> Option<(usize, i32, i32, CgRect, CgRect)> {
        let mut w = 0_i32;
        let mut h = 0_i32;
        if !(cb.canvas_size)(cb.ctx, id, &mut w, &mut h) {
            return None;
        }
        let whole = CgRect::new(0.0, 0.0, w as f64, h as f64);
        let mat = {
            let t = self.state_mut(id);
            [t[0], t[1], t[2], t[3], t[4], t[5]]
        };
        let chain = &self.filter_chains[filter_idx];
        let mut region = whole;
        if let Some(b) = bounds
            && !b.is_null()
            && b.x.is_finite()
            && b.y.is_finite()
            && b.w.is_finite()
            && b.h.is_finite()
        {
            let r = filter_spread(chain, b.applying(&mat)).inset_by(-2.0, -2.0).integral().intersection(whole);
            if r.is_null() || r.is_empty() {
                return None;
            }
            region = r;
        }
        let margin = filter_margin(chain);
        let cleared = region.inset_by(-margin, -margin).integral().intersection(whole);
        let layer = self.scratch(w, h, 0, Some(cleared), cb);
        let src_state = *self.state_mut(id);
        let dst_state = self.state_mut(layer);
        *dst_state = src_state;
        dst_state[slot::GLOBAL_ALPHA] = 1.0;
        dst_state[slot::COMPOSITE] = 0.0;
        dst_state[slot::FILTER] = 0.0;
        dst_state[slot::SHADOW_BLUR] = 0.0;
        dst_state[slot::SHADOW_COLOR + 3] = 0.0;
        dst_state[slot::SHADOW_OFFSET_X] = 0.0;
        dst_state[slot::SHADOW_OFFSET_Y] = 0.0;
        self.load(layer);
        Some((layer, w, h, region, cleared))
    }

    #[allow(clippy::too_many_arguments)]
    pub fn finish_filtered_layer(&mut self, id: usize, filter_idx: usize, layer: usize, w: i32, h: i32, region: CgRect, cleared: CgRect, cb: &StreamCallbacks) {
        let whole = CgRect::new(0.0, 0.0, w as f64, h as f64);
        let has_part = region != whole;
        let chain_len = self.filter_chains[filter_idx].len();
        let mut canvas = layer;
        let mut k = 0;
        while k < chain_len {
            let step = self.filter_chains[filter_idx][k].clone();
            match step {
                FilterStep::Blur(sigma) => {
                    (cb.blur)(cb.ctx, canvas, sigma, has_part, region.x, region.y, region.w, region.h);
                    k += 1;
                }
                FilterStep::Color(_) => {
                    self.scratch_color_matrices.clear();
                    let mut count = 0usize;
                    while k < chain_len {
                        if let FilterStep::Color(m) = &self.filter_chains[filter_idx][k] {
                            self.scratch_color_matrices.extend_from_slice(m);
                            count += 1;
                            k += 1;
                        } else {
                            break;
                        }
                    }
                    (cb.color_filter)(cb.ctx, canvas, self.scratch_color_matrices.as_ptr(), count);
                }
                FilterStep::DropShadow(d) => {
                    canvas = self.drop_shadow(canvas, d, w, h, region, cleared, cb);
                    k += 1;
                }
            }
        }
        self.load(id);
        if !self.paint_st.is_null() {
            unsafe {
                let st = std::slice::from_raw_parts_mut(self.paint_st, 6);
                st.copy_from_slice(&[1.0, 0.0, 0.0, 1.0, 0.0, 0.0]);
            }
        }
        self.dirty = true;
        (cb.draw_image)(
            cb.ctx,
            id,
            ImageKind::Canvas as i32,
            canvas,
            region.x,
            region.y,
            region.w,
            region.h,
            region.x,
            region.y,
            region.w,
            region.h,
        );
    }

    #[allow(clippy::too_many_arguments)]
    fn drop_shadow(&mut self, layer: usize, d: ShadowSpec, w: i32, h: i32, region: CgRect, cleared: CgRect, cb: &StreamCallbacks) -> usize {
        let slot_idx = if self.scratches[0].is_some_and(|c| c.id == layer) { 1 } else { 0 };
        let out = self.scratch(w, h, slot_idx, Some(cleared), cb);
        let (x, y, rw, rh) = (region.x, region.y, region.w, region.h);
        {
            let s = self.state_mut(out);
            *s = slot::INITIAL;
            s[4] = d.x;
            s[5] = d.y;
        }
        self.load(out);
        (cb.draw_image)(cb.ctx, out, ImageKind::Canvas as i32, layer, x - d.x, y - d.y, rw, rh, x - d.x, y - d.y, rw, rh);
        *self.state_mut(out) = slot::INITIAL;
        // FilterChain.silhouette(out, paint, d.color, over: cleared)
        if !self.paint_st.is_null() {
            unsafe {
                let st = std::slice::from_raw_parts_mut(self.paint_st, slot::STATE_SIZE);
                st[..6].copy_from_slice(&[1.0, 0.0, 0.0, 1.0, 0.0, 0.0]);
                st[slot::GLOBAL_ALPHA] = 1.0;
                st[slot::COMPOSITE] = BlendMode::SourceIn as i32 as f64;
                st[slot::FILL_RULE] = FillRule::Nonzero.value();
                st[slot::FILL_KIND] = PaintKind::Color.value();
                st[slot::FILL_COLOR..slot::FILL_COLOR + 4].copy_from_slice(&d.color);
            }
        }
        (cb.rect)(cb.ctx, out, cleared.x, cleared.y, cleared.w, cleared.h, RectKind::Fill as i32);
        if d.blur > 0.0 {
            let has_part = region != CgRect::new(0.0, 0.0, w as f64, h as f64);
            (cb.blur)(cb.ctx, out, filter_sigma(d.blur), has_part, region.x, region.y, region.w, region.h);
        }
        self.load(out);
        (cb.draw_image)(cb.ctx, out, ImageKind::Canvas as i32, layer, x, y, rw, rh, x, y, rw, rh);
        out
    }

    fn draw_with<F>(&mut self, id: usize, bounds: Option<CgRect>, cb: &StreamCallbacks, body: F)
    where
        F: FnOnce(&mut Self, usize, &StreamCallbacks),
    {
        let f = self.filter_at(id);
        if f == 0 {
            self.use_canvas(id);
            body(self, id, cb);
            return;
        }
        if let Some((layer, w, h, region, cleared)) = self.prepare_filtered_layer(id, f, bounds, cb) {
            body(self, layer, cb);
            self.finish_filtered_layer(id, f, layer, w, h, region, cleared, cb);
        }
    }

    /// Executes `count` values from `self.queue`.
    pub fn run(&mut self, count: usize, cb: &StreamCallbacks) {
        if count > QUEUE_CAPACITY {
            return;
        }
        let q_ptr = self.queue.as_ptr();
        let q = unsafe { std::slice::from_raw_parts(q_ptr, count) };
        let mut i = 0usize;
        while i < count {
            let Some(code) = safe_int(q[i]).and_then(|v| i32::try_from(v).ok()) else {
                return;
            };
            let Some(op) = Op::from_i32(code) else {
                return;
            };
            if i + op.size() > count {
                return;
            }
            let Some(id) = safe_usize(q[i + Op::TARGET]) else {
                return;
            };
            match op {
                Op::Gradient => {
                    let Some(kind) = safe_int(q[i + at::gradient::KIND]).and_then(|v| i32::try_from(v).ok()) else {
                        return;
                    };
                    let Some(m) = safe_usize(q[i + at::gradient::COUNT]) else {
                        return;
                    };
                    if m > (count - i - op.size()) / run_size::GRADIENT_STOPS {
                        return;
                    }
                    (cb.gradient)(
                        cb.ctx,
                        id,
                        kind,
                        unsafe { q.as_ptr().add(i + at::gradient::X0) },
                        unsafe { q.as_ptr().add(i + at::gradient::STOPS) },
                        m,
                    );
                    i += op.size() + run_size::GRADIENT_STOPS * m;
                }
                _ => {
                    if id >= (cb.canvas_count)(cb.ctx) {
                        return;
                    }
                    let next = self.run_draw(op, q, i, cb);
                    if next <= i {
                        return;
                    }
                    i = next;
                }
            }
        }
    }

    /// Executes one draw opcode at `i` in slice `q`; returns the index after the op.
    pub fn run_draw(&mut self, op: Op, q: &[f64], i: usize, cb: &StreamCallbacks) -> usize {
        let Some(raw_id) = safe_usize(q[i + Op::TARGET]) else {
            return i;
        };
        let id = self.resolve_target(raw_id);
        match op {
            Op::Begin => {
                self.drop_masks(raw_id, cb);
                while self.stacks.get(&raw_id).is_some_and(|st| st.len() >= slot::STATE_SIZE) {
                    self.pop(raw_id);
                    (cb.restore)(cb.ctx, raw_id);
                }
                let root = [
                    q[i + at::begin::A],
                    q[i + at::begin::B],
                    q[i + at::begin::C],
                    q[i + at::begin::D],
                    q[i + at::begin::E],
                    q[i + at::begin::F],
                ];
                {
                    let s = self.state_mut(raw_id);
                    *s = slot::INITIAL;
                    s[..6].copy_from_slice(&root);
                }
                self.stacks.remove(&raw_id);
                self.roots.insert(raw_id, root);
                self.touched(raw_id);
                i + op.size()
            }
            Op::Clear => {
                let mut w = 0_i32;
                let mut h = 0_i32;
                if !(cb.canvas_size)(cb.ctx, id, &mut w, &mut h) {
                    return i + op.size();
                }
                self.load(id);
                if !self.paint_st.is_null() {
                    unsafe {
                        ptr::copy_nonoverlapping(slot::INITIAL.as_ptr(), self.paint_st, 6);
                    }
                }
                self.dirty = true;
                (cb.rect)(cb.ctx, id, 0.0, 0.0, w as f64, h as f64, RectKind::Clear as i32);
                i + op.size()
            }
            Op::Push => {
                self.push(id);
                (cb.save)(cb.ctx, id);
                let flags = safe_int(q[i + at::push::FLAGS]).unwrap_or(0);
                let on = |f: GroupFlag| -> bool { (flags & (1_i64 << (f as i32))) != 0 };
                let root = self.roots.get(&id).copied();
                let s = self.state_mut(id);
                if on(GroupFlag::Reset)
                    && let Some(r) = root
                {
                    s[..6].copy_from_slice(&r);
                }
                if on(GroupFlag::Translate) {
                    transform_state(s, 1.0, 0.0, 0.0, 1.0, q[i + at::push::X], q[i + at::push::Y]);
                }
                if on(GroupFlag::Origin) {
                    transform_state(s, 1.0, 0.0, 0.0, 1.0, q[i + at::push::OX], q[i + at::push::OY]);
                }
                if on(GroupFlag::Rotate) {
                    let c = q[i + at::push::COS];
                    let n = q[i + at::push::SIN];
                    transform_state(s, c, n, -n, c, 0.0, 0.0);
                }
                if on(GroupFlag::Scale) {
                    transform_state(s, q[i + at::push::SX], 0.0, 0.0, q[i + at::push::SY], 0.0, 0.0);
                }
                if on(GroupFlag::Matrix) {
                    transform_state(
                        s,
                        q[i + at::push::A],
                        q[i + at::push::B],
                        q[i + at::push::C],
                        q[i + at::push::D],
                        q[i + at::push::E],
                        q[i + at::push::F],
                    );
                }
                if on(GroupFlag::Origin) {
                    transform_state(s, 1.0, 0.0, 0.0, 1.0, -q[i + at::push::OX], -q[i + at::push::OY]);
                }
                s[slot::GROUP_ALPHA] *= q[i + at::push::ALPHA];
                if q[i + at::push::BLEND] >= 0.0 {
                    s[slot::GROUP_BLEND] = q[i + at::push::BLEND];
                }
                self.touched(id);
                i + op.size()
            }
            Op::Pop => {
                self.pop(id);
                (cb.restore)(cb.ctx, id);
                self.touched(id);
                i + op.size()
            }
            Op::ClipPath => {
                let Some(m) = safe_usize(q[i + at::clip_path::COUNT]) else {
                    return i;
                };
                if i + op.size() + m > q.len() {
                    return i;
                }
                self.use_canvas(id);
                if !self.paint_st.is_null() {
                    unsafe {
                        *self.paint_st.add(slot::FILL_RULE) = q[i + at::clip_path::RULE];
                    }
                }
                self.dirty = true;
                (cb.clip)(cb.ctx, id, unsafe { q.as_ptr().add(i + at::clip_path::PATH) }, m, true);
                i + op.size() + m
            }
            Op::FillPath => {
                let Some(m) = safe_usize(q[i + at::fill_path::COUNT]) else {
                    return i;
                };
                if i + op.size() + m > q.len() {
                    return i;
                }
                self.composite_state(id, q[i + at::fill_path::ALPHA], q[i + at::fill_path::BLEND]);
                self.paint_slot(id, slot::FILL_KIND, &q[i + at::fill_path::KIND..]);
                let mut pending = self.pending;
                put_slot(self.state_mut(id), slot::FILL_RULE, q[i + at::fill_path::RULE], &mut pending);
                self.pending = pending;
                self.changed(id);
                let path_start = i + at::fill_path::PATH;
                let bounds = if self.filter_at(id) > 0 {
                    path_bounds(&q[path_start..path_start + m])
                } else {
                    None
                };
                let path_ptr = unsafe { q.as_ptr().add(path_start) };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.fill)(cb.ctx, target, path_ptr, m, true);
                });
                self.end_drawing(id);
                i + op.size() + m
            }
            Op::StrokePath => {
                let Some(dashes) = safe_usize(q[i + at::stroke_path::DASH_COUNT]) else {
                    return i;
                };
                let at_idx = i + at::stroke_path::DASHES + dashes;
                if at_idx + at::stroke_path_after_dashes::PATH > q.len() {
                    return i;
                }
                let Some(m) = safe_usize(q[at_idx + at::stroke_path_after_dashes::COUNT]) else {
                    return i;
                };
                if i + op.size() + dashes + m > q.len() {
                    return i;
                }
                self.composite_state(id, q[i + at::stroke_path::ALPHA], q[i + at::stroke_path::BLEND]);
                self.paint_slot(id, slot::STROKE_KIND, &q[i + at::stroke_path::KIND..]);
                self.line_slot(
                    id,
                    q[i + at::stroke_path::WIDTH],
                    q[i + at::stroke_path::CAP],
                    q[i + at::stroke_path::JOIN],
                    q[i + at::stroke_path::MITER],
                );
                self.dash_slot(
                    id,
                    q[i + at::stroke_path::DASH_OFFSET],
                    &q[i + at::stroke_path::DASHES..i + at::stroke_path::DASHES + dashes],
                );
                self.changed(id);
                let path_start = at_idx + at::stroke_path_after_dashes::PATH;
                let bounds = if self.filter_at(id) > 0 {
                    let pb = path_bounds(&q[path_start..path_start + m]);
                    stroked_bounds(pb, self.state_mut(id))
                } else {
                    None
                };
                let path_ptr = unsafe { q.as_ptr().add(path_start) };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.stroke)(cb.ctx, target, path_ptr, m, true);
                });
                self.end_drawing(id);
                i + op.size() + dashes + m
            }
            Op::FillRect => {
                self.composite_state(id, q[i + at::fill_rect::ALPHA], q[i + at::fill_rect::BLEND]);
                self.paint_slot(id, slot::FILL_KIND, &q[i + at::fill_rect::KIND..]);
                self.changed(id);
                let (x, y, w, h) = (
                    q[i + at::fill_rect::X],
                    q[i + at::fill_rect::Y],
                    q[i + at::fill_rect::WIDTH],
                    q[i + at::fill_rect::HEIGHT],
                );
                let bounds = if self.filter_at(id) > 0 {
                    Some(CgRect::new(x, y, w, h).standardized())
                } else {
                    None
                };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.rect)(cb.ctx, target, x, y, w, h, RectKind::Fill as i32);
                });
                self.end_drawing(id);
                i + op.size()
            }
            Op::StrokeRect => {
                let Some(dashes) = safe_usize(q[i + at::stroke_rect::DASH_COUNT]) else {
                    return i;
                };
                let at_idx = i + at::stroke_rect::DASHES + dashes;
                if i + op.size() + dashes > q.len() {
                    return i;
                }
                self.composite_state(id, q[i + at::stroke_rect::ALPHA], q[i + at::stroke_rect::BLEND]);
                self.paint_slot(id, slot::STROKE_KIND, &q[i + at::stroke_rect::KIND..]);
                self.line_slot(
                    id,
                    q[i + at::stroke_rect::WIDTH],
                    q[i + at::stroke_rect::CAP],
                    q[i + at::stroke_rect::JOIN],
                    q[i + at::stroke_rect::MITER],
                );
                self.dash_slot(
                    id,
                    q[i + at::stroke_rect::DASH_OFFSET],
                    &q[i + at::stroke_rect::DASHES..i + at::stroke_rect::DASHES + dashes],
                );
                self.changed(id);
                let (x, y, w, h) = (
                    q[at_idx + at::stroke_rect_after_dashes::X],
                    q[at_idx + at::stroke_rect_after_dashes::Y],
                    q[at_idx + at::stroke_rect_after_dashes::W],
                    q[at_idx + at::stroke_rect_after_dashes::H],
                );
                let bounds = if self.filter_at(id) > 0 {
                    stroked_bounds(Some(CgRect::new(x, y, w, h).standardized()), self.state_mut(id))
                } else {
                    None
                };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.rect)(cb.ctx, target, x, y, w, h, RectKind::Stroke as i32);
                });
                self.end_drawing(id);
                i + op.size() + dashes
            }
            Op::DrawText => {
                let k = safe_usize(q[i + at::draw_text::STRING]).unwrap_or(0);
                let stroke_width = q[i + at::draw_text::STROKE_WIDTH];
                let stroke = stroke_width > 0.0;
                {
                    let mut pending = self.pending;
                    let s = self.state_mut(id);
                    put_slot(s, slot::FONT, q[i + at::draw_text::FONT], &mut pending);
                    put_slot(s, slot::TEXT_ALIGN, q[i + at::draw_text::ALIGN], &mut pending);
                    put_slot(s, slot::TEXT_BASELINE, q[i + at::draw_text::BASELINE], &mut pending);
                    self.pending = pending;
                }
                self.composite_state(id, q[i + at::draw_text::ALPHA], q[i + at::draw_text::BLEND]);
                let slot_kind = if stroke { slot::STROKE_KIND } else { slot::FILL_KIND };
                self.paint_slot(id, slot_kind, &q[i + at::draw_text::KIND..]);
                if stroke {
                    self.line_slot(id, stroke_width, q[i + at::draw_text::CAP], q[i + at::draw_text::JOIN], 10.0);
                    let mut pending = self.pending;
                    put_slot(self.state_mut(id), slot::DASH_COUNT, 0.0, &mut pending);
                    self.pending = pending;
                }
                self.changed(id);
                let (x, y, max_w) = (q[i + at::draw_text::X], q[i + at::draw_text::Y], q[i + at::draw_text::MAX_WIDTH]);
                let bounds = if self.filter_at(id) > 0 {
                    let mut rect = CgRect::NULL;
                    if (cb.text_bounds)(cb.ctx, id, k, x, y, stroke, &mut rect) {
                        Some(rect)
                    } else {
                        None
                    }
                } else {
                    None
                };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.draw_text)(cb.ctx, target, k, x, y, max_w, stroke);
                });
                self.end_drawing(id);
                i + op.size()
            }
            Op::DrawImage => {
                self.composite_state(id, q[i + at::draw_image::ALPHA], q[i + at::draw_image::BLEND]);
                {
                    let mut pending = self.pending;
                    let s = self.state_mut(id);
                    put_slot(s, slot::IMAGE_SMOOTHING, q[i + at::draw_image::SMOOTHING], &mut pending);
                    put_slot(s, slot::IMAGE_SMOOTHING_QUALITY, q[i + at::draw_image::QUALITY], &mut pending);
                    self.pending = pending;
                }
                self.changed(id);
                let (dx, dy, dw, dh) = (
                    q[i + at::draw_image::DX],
                    q[i + at::draw_image::DY],
                    q[i + at::draw_image::DW],
                    q[i + at::draw_image::DH],
                );
                let bounds = if self.filter_at(id) > 0 {
                    Some(CgRect::new(dx, dy, dw, dh).standardized())
                } else {
                    None
                };
                let kind = q[i + at::draw_image::KIND] as i32;
                let src = q[i + at::draw_image::SOURCE] as usize;
                let (sx, sy, sw, sh) = (
                    q[i + at::draw_image::SX],
                    q[i + at::draw_image::SY],
                    q[i + at::draw_image::SW],
                    q[i + at::draw_image::SH],
                );
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.draw_image)(cb.ctx, target, kind, src, sx, sy, sw, sh, dx, dy, dw, dh);
                });
                self.end_drawing(id);
                i + op.size()
            }
            Op::Effects => {
                self.state_mut(id)[slot::FILTER] = q[i + at::effects::FILTER];
                self.effects_pending.insert(id);
                self.touched(id);
                i + op.size()
            }
            Op::DrawCel => {
                let Some(count) = safe_usize(q[i + at::draw_cel::COUNT]) else {
                    return i;
                };
                if i + op.size() + count > q.len() {
                    return i;
                }
                self.composite_state(id, q[i + at::draw_cel::ALPHA], q[i + at::draw_cel::BLEND]);
                self.changed(id);
                let pencil_ptr = unsafe { q.as_ptr().add(i + at::draw_cel::PENCIL) };
                self.draw_with(id, None, cb, |_, target, cb| {
                    (cb.draw_cel)(cb.ctx, target, pencil_ptr);
                });
                self.end_drawing(id);
                i + op.size() + count
            }
            Op::DrawSpecks => self.draw_specks(q, i, cb),
            Op::DrawLines => self.draw_lines(q, i, cb),
            Op::DrawDiscs => self.draw_discs(q, i, cb),
            Op::PushMask => {
                let dst_id = id;
                let mut w = 0_i32;
                let mut h = 0_i32;
                let kind = safe_int(q[i + at::push_mask::MASK_KIND])
                    .and_then(|v| i32::try_from(v).ok())
                    .and_then(MaskKind::from_i32);
                let mode = safe_int(q[i + at::push_mask::MASK_MODE])
                    .and_then(|v| i32::try_from(v).ok())
                    .and_then(MaskMode::from_i32);
                let (Some(kind), Some(mode)) = (kind, mode) else {
                    return i + op.size();
                };
                if !(cb.canvas_size)(cb.ctx, dst_id, &mut w, &mut h) {
                    return i + op.size();
                }
                let off_id = self.take_mask_canvas(w, h, cb);
                let mut dst_t = [0.0; 6];
                dst_t.copy_from_slice(&self.state_mut(dst_id)[..6]);
                {
                    let off_s = self.state_mut(off_id);
                    *off_s = slot::INITIAL;
                    off_s[..6].copy_from_slice(&dst_t);
                }
                if let Some(root) = self.roots.get(&dst_id).copied() {
                    self.roots.insert(off_id, root);
                } else {
                    self.roots.remove(&off_id);
                }
                self.touched(off_id);
                let frame = MaskFrame {
                    dst_id,
                    off_id,
                    w,
                    h,
                    kind,
                    mask_id: safe_usize(q[i + at::push_mask::MASK_ID]).unwrap_or(0),
                    mode,
                    mask_w: q[i + at::push_mask::MASK_W],
                    mask_h: q[i + at::push_mask::MASK_H],
                    transform: dst_t,
                };
                self.mask_stacks.entry(raw_id).or_default().push(frame);
                self.active_target.insert(raw_id, off_id);
                i + op.size()
            }
            Op::PopMask => {
                let frame = {
                    let Some(frames) = self.mask_stacks.get_mut(&raw_id) else {
                        return i + op.size();
                    };
                    let Some(frame) = frames.pop() else {
                        return i + op.size();
                    };
                    if frames.is_empty() {
                        self.mask_stacks.remove(&raw_id);
                        self.active_target.remove(&raw_id);
                    } else if let Some(last) = frames.last() {
                        self.active_target.insert(raw_id, last.off_id);
                    }
                    frame
                };
                self.apply_group_mask(&frame, cb);
                {
                    let dst_s = self.state_mut(frame.dst_id);
                    dst_s[slot::GLOBAL_ALPHA] = dst_s[slot::GROUP_ALPHA];
                    dst_s[slot::COMPOSITE] = dst_s[slot::GROUP_BLEND];
                    dst_s[slot::IMAGE_SMOOTHING] = 0.0;
                }
                self.load(frame.dst_id);
                if !self.paint_st.is_null() {
                    unsafe {
                        let st = std::slice::from_raw_parts_mut(self.paint_st, 6);
                        st.copy_from_slice(&[1.0, 0.0, 0.0, 1.0, 0.0, 0.0]);
                    }
                }
                self.dirty = true;
                (cb.draw_image)(
                    cb.ctx,
                    frame.dst_id,
                    ImageKind::Canvas as i32,
                    frame.off_id,
                    0.0,
                    0.0,
                    frame.w as f64,
                    frame.h as f64,
                    0.0,
                    0.0,
                    frame.w as f64,
                    frame.h as f64,
                );
                self.return_mask_canvas(frame.off_id, frame.w, frame.h, cb);
                i + op.size()
            }
            Op::DrawRibbon => {
                let Some(n) = safe_usize(q[i + at::draw_ribbon::COUNT]) else {
                    return i;
                };
                if i + op.size() + run_size::DRAW_RIBBON_POINTS * n > q.len() {
                    return i;
                }
                let pts_start = i + at::draw_ribbon::POINTS;
                let cap = safe_int(q[i + at::draw_ribbon::CAP])
                    .and_then(|v| i32::try_from(v).ok())
                    .and_then(RibbonCap::from_i32)
                    .unwrap_or(RibbonCap::Round);
                self.composite_state(id, q[i + at::draw_ribbon::ALPHA], q[i + at::draw_ribbon::BLEND]);
                self.paint_slot(id, slot::FILL_KIND, &q[i + at::draw_ribbon::KIND..]);
                self.changed(id);
                let bounds = if self.filter_at(id) > 0 {
                    ribbon_bounds(&q[pts_start..pts_start + n * 3], n)
                } else {
                    None
                };
                let pts_ptr = unsafe { q.as_ptr().add(pts_start) };
                self.draw_with(id, bounds, cb, |_, target, cb| {
                    (cb.ribbon)(cb.ctx, target, pts_ptr, n, cap as i32);
                });
                self.end_drawing(id);
                i + op.size() + run_size::DRAW_RIBBON_POINTS * n
            }
            Op::DrawWob => {
                let Some(dashes) = safe_usize(q[i + at::draw_wob::DASH_COUNT]) else {
                    return i;
                };
                let at_idx = i + at::draw_wob::DASHES + dashes;
                if at_idx + at::draw_wob_after_dashes::POINTS > q.len() {
                    return i;
                }
                let Some(n) = safe_usize(q[at_idx + at::draw_wob_after_dashes::COUNT]) else {
                    return i;
                };
                if i + op.size() + dashes + run_size::DRAW_WOB_POINTS * n > q.len() {
                    return i;
                }
                self.composite_state(id, q[i + at::draw_wob::ALPHA], q[i + at::draw_wob::BLEND]);
                self.paint_slot(id, slot::STROKE_KIND, &q[i + at::draw_wob::KIND..]);
                self.line_slot(
                    id,
                    q[i + at::draw_wob::WIDTH],
                    q[i + at::draw_wob::CAP],
                    q[i + at::draw_wob::JOIN],
                    q[i + at::draw_wob::MITER],
                );
                self.dash_slot(
                    id,
                    q[i + at::draw_wob::DASH_OFFSET],
                    &q[i + at::draw_wob::DASHES..i + at::draw_wob::DASHES + dashes],
                );
                self.changed(id);
                let block = at::draw_wob::WIDTH - at::draw_wob::PRESSURE + 1;
                let total = block + 1 + run_size::DRAW_WOB_POINTS * n;
                self.scratch_wob.clear();
                self.scratch_wob
                    .extend_from_slice(&q[i + at::draw_wob::PRESSURE..i + at::draw_wob::PRESSURE + block]);
                self.scratch_wob.push(n as f64);
                let pts_start = at_idx + at::draw_wob_after_dashes::POINTS;
                self.scratch_wob.extend_from_slice(&q[pts_start..pts_start + run_size::DRAW_WOB_POINTS * n]);
                debug_assert_eq!(self.scratch_wob.len(), total);
                let o_ptr = self.scratch_wob.as_ptr();
                self.draw_with(id, None, cb, |_, target, cb| {
                    (cb.draw_wob)(cb.ctx, target, o_ptr);
                });
                self.end_drawing(id);
                i + op.size() + dashes + run_size::DRAW_WOB_POINTS * n
            }
            Op::Gradient => i,
        }
    }

    fn draw_specks(&mut self, q: &[f64], i: usize, cb: &StreamCallbacks) -> usize {
        let Some(raw_id) = safe_usize(q[i + at::draw_specks::CANVAS]) else {
            return i;
        };
        let id = self.resolve_target(raw_id);
        let mode = q[i + at::draw_specks::MODE] as i32;
        let alpha = q[i + at::draw_specks::ALPHA];
        let blend = q[i + at::draw_specks::BLEND];
        let paint_vals = [
            q[i + at::draw_specks::KIND],
            q[i + at::draw_specks::P0],
            q[i + at::draw_specks::P1],
            q[i + at::draw_specks::P2],
            q[i + at::draw_specks::P3],
        ];
        let seed = q[i + at::draw_specks::SEED];
        let count = safe_int(q[i + at::draw_specks::COUNT]).unwrap_or(0).max(0) as usize;
        if count == 0 {
            return i + Op::DrawSpecks.size();
        }
        let (x, y, w, h, size) = (
            q[i + at::draw_specks::X],
            q[i + at::draw_specks::Y],
            q[i + at::draw_specks::W],
            q[i + at::draw_specks::H],
            q[i + at::draw_specks::SIZE],
        );
        if mode == 0 {
            generate_grain_specks(seed, count, x, y, w, h, size, &mut self.scratch_specks);
        } else {
            generate_granules(seed, count, x, y, w, h, &mut self.scratch_specks);
        }
        let mut start_index = 0usize;
        if self.filter_at(id) > 0 {
            let mut op_buf = [0.0_f64; Op::FillPath.size() + GRANULE_PATH_STRIDE];
            if mode == 0 {
                op_buf[0] = Op::FillRect as i32 as f64;
                op_buf[at::fill_rect::CANVAS] = q[i + at::draw_specks::CANVAS];
                op_buf[at::fill_rect::ALPHA] = alpha;
                op_buf[at::fill_rect::BLEND] = blend;
                op_buf[at::fill_rect::KIND..at::fill_rect::KIND + 5].copy_from_slice(&paint_vals);
                op_buf[at::fill_rect::X] = self.scratch_specks[0];
                op_buf[at::fill_rect::Y] = self.scratch_specks[1];
                op_buf[at::fill_rect::WIDTH] = self.scratch_specks[2];
                op_buf[at::fill_rect::HEIGHT] = self.scratch_specks[3];
                self.run_draw(Op::FillRect, &op_buf[..Op::FillRect.size()], 0, cb);
            } else {
                op_buf[0] = Op::FillPath as i32 as f64;
                op_buf[at::fill_path::CANVAS] = q[i + at::draw_specks::CANVAS];
                op_buf[at::fill_path::RULE] = FillRule::Nonzero.value();
                op_buf[at::fill_path::ALPHA] = alpha;
                op_buf[at::fill_path::BLEND] = blend;
                op_buf[at::fill_path::KIND..at::fill_path::KIND + 5].copy_from_slice(&paint_vals);
                op_buf[at::fill_path::COUNT] = GRANULE_PATH_STRIDE as f64;
                op_buf[at::fill_path::PATH..at::fill_path::PATH + GRANULE_PATH_STRIDE].copy_from_slice(&self.scratch_specks[..GRANULE_PATH_STRIDE]);
                self.run_draw(Op::FillPath, &op_buf[..Op::FillPath.size() + GRANULE_PATH_STRIDE], 0, cb);
            }
            start_index = 1;
            if start_index >= count {
                return i + Op::DrawSpecks.size();
            }
        }
        self.composite_state(id, alpha, blend);
        {
            let s = self.state_mut(id);
            s[slot::FILL_KIND] = paint_vals[0];
            if paint_vals[0] == PaintKind::Color.value() {
                s[slot::FILL_COLOR..slot::FILL_COLOR + 4].copy_from_slice(&paint_vals[1..5]);
            } else {
                s[slot::FILL_GRADIENT] = paint_vals[1];
            }
            if mode != 0 {
                s[slot::FILL_RULE] = FillRule::Nonzero.value();
            }
        }
        self.pending = false;
        if (id as isize) == self.loaded {
            self.dirty = true;
        }
        self.use_canvas(id);
        let data = self.scratch_specks.as_ptr();
        if mode == 0 {
            let fill_kind = RectKind::Fill as i32;
            for idx in start_index..count {
                let base = idx * 4;
                unsafe {
                    (cb.rect)(
                        cb.ctx,
                        id,
                        *data.add(base),
                        *data.add(base + 1),
                        *data.add(base + 2),
                        *data.add(base + 3),
                        fill_kind,
                    );
                }
            }
        } else {
            for idx in start_index..count {
                unsafe {
                    (cb.fill)(cb.ctx, id, data.add(idx * GRANULE_PATH_STRIDE), GRANULE_PATH_STRIDE, true);
                }
            }
        }
        self.end_drawing(id);
        i + Op::DrawSpecks.size()
    }

    fn draw_lines(&mut self, q: &[f64], i: usize, cb: &StreamCallbacks) -> usize {
        let Some(raw_id) = safe_usize(q[i + at::draw_lines::CANVAS]) else {
            return i;
        };
        let id = self.resolve_target(raw_id);
        let Some(batch) = safe_usize(q[i + at::draw_lines::BATCH]) else {
            return i + Op::DrawLines.size();
        };
        let alpha = q[i + at::draw_lines::ALPHA];
        let blend = q[i + at::draw_lines::BLEND];
        let mut data_ptr: *const f32 = ptr::null();
        let mut cap = 0usize;
        if !(cb.line_batch)(cb.ctx, batch, &mut data_ptr, &mut cap) || data_ptr.is_null() {
            return i + Op::DrawLines.size();
        }
        let first = safe_int(q[i + at::draw_lines::FIRST]).unwrap_or(0).max(0) as usize;
        let count_raw = safe_int(q[i + at::draw_lines::COUNT]).unwrap_or(0).max(0) as usize;
        let count = count_raw.min(cap.saturating_sub(first));
        let scale = {
            let s = self.state_mut(id);
            transform_scale(s[0], s[1], s[2], s[3])
        };
        let mut op_buf = [0.0_f64; Op::FillPath.size() + MAX_CAPSULE_DOUBLES + 8];
        op_buf[0] = Op::FillPath as i32 as f64;
        op_buf[at::fill_path::CANVAS] = id as f64;
        op_buf[at::fill_path::RULE] = FillRule::Nonzero.value();
        op_buf[at::fill_path::BLEND] = blend;
        op_buf[at::fill_path::KIND] = PaintKind::Color.value();
        for k in first..(first + count) {
            let seg = unsafe { &*(data_ptr.add(k * 9) as *const [f32; 9]) };
            if let Some(res) = prepare_line_capsule(seg, alpha, scale, &mut op_buf[at::fill_path::PATH..]) {
                op_buf[at::fill_path::ALPHA] = res.alpha;
                op_buf[at::fill_path::P0] = res.rgb[0];
                op_buf[at::fill_path::P1] = res.rgb[1];
                op_buf[at::fill_path::P2] = res.rgb[2];
                op_buf[at::fill_path::P3] = 1.0;
                op_buf[at::fill_path::COUNT] = res.path_len as f64;
                self.run_draw(Op::FillPath, &op_buf[..Op::FillPath.size() + res.path_len], 0, cb);
            }
        }
        i + Op::DrawLines.size()
    }

    fn draw_discs(&mut self, q: &[f64], i: usize, cb: &StreamCallbacks) -> usize {
        let Some(raw_id) = safe_usize(q[i + at::draw_discs::CANVAS]) else {
            return i;
        };
        let id = self.resolve_target(raw_id);
        let Some(batch) = safe_usize(q[i + at::draw_discs::BATCH]) else {
            return i + Op::DrawDiscs.size();
        };
        let alpha = q[i + at::draw_discs::ALPHA];
        let blend = q[i + at::draw_discs::BLEND];
        let mut data_ptr: *const f32 = ptr::null();
        let mut cap = 0usize;
        if !(cb.disc_batch)(cb.ctx, batch, &mut data_ptr, &mut cap) || data_ptr.is_null() {
            return i + Op::DrawDiscs.size();
        }
        let first = safe_int(q[i + at::draw_discs::FIRST]).unwrap_or(0).max(0) as usize;
        let count_raw = safe_int(q[i + at::draw_discs::COUNT]).unwrap_or(0).max(0) as usize;
        let count = count_raw.min(cap.saturating_sub(first));
        if count == 0 {
            return i + Op::DrawDiscs.size();
        }
        self.composite_state(id, alpha, blend);
        self.changed(id);
        let bounds = if self.filter_at(id) > 0 {
            unsafe { discs_bounds(data_ptr, first, count) }
        } else {
            None
        };
        self.draw_with(id, bounds, cb, |_, target, cb| {
            (cb.draw_discs)(cb.ctx, target, batch, first, count);
        });
        self.end_drawing(id);
        i + Op::DrawDiscs.size()
    }

    fn apply_group_mask(&mut self, frame: &MaskFrame, cb: &StreamCallbacks) {
        let m = frame.transform;
        let det = m[0] * m[3] - m[1] * m[2];
        if det == 0.0 || !det.is_finite() {
            *self.state_mut(frame.off_id) = slot::INITIAL;
            self.load(frame.off_id);
            (cb.rect)(cb.ctx, frame.off_id, 0.0, 0.0, frame.w as f64, frame.h as f64, RectKind::Clear as i32);
            return;
        }
        let inv = [
            m[3] / det,
            -m[1] / det,
            -m[2] / det,
            m[0] / det,
            (m[2] * m[5] - m[3] * m[4]) / det,
            (m[1] * m[4] - m[0] * m[5]) / det,
        ];
        match frame.kind {
            MaskKind::Layer => {
                (cb.apply_mask)(cb.ctx, frame.off_id, frame.mask_id, inv.as_ptr(), frame.mask_w, frame.mask_h, frame.mode as i32);
            }
            MaskKind::Gradient => {
                let w = frame.w as f64;
                let h = frame.h as f64;
                let map = |x: f64, y: f64| -> (f64, f64) { (inv[0] * x + inv[2] * y + inv[4], inv[1] * x + inv[3] * y + inv[5]) };
                let p0 = map(0.0, 0.0);
                let p1 = map(w, 0.0);
                let p2 = map(w, h);
                let p3 = map(0.0, h);
                let quad = [
                    PathVerb::Move.value(),
                    p0.0,
                    p0.1,
                    PathVerb::Line.value(),
                    p1.0,
                    p1.1,
                    PathVerb::Line.value(),
                    p2.0,
                    p2.1,
                    PathVerb::Line.value(),
                    p3.0,
                    p3.1,
                    PathVerb::Close.value(),
                ];
                match frame.mode {
                    MaskMode::Alpha => {
                        {
                            let s = self.state_mut(frame.off_id);
                            *s = slot::INITIAL;
                            s[..6].copy_from_slice(&m);
                            s[slot::FILL_KIND] = PaintKind::Gradient.value();
                            s[slot::FILL_GRADIENT] = frame.mask_id as f64;
                            s[slot::GLOBAL_ALPHA] = 1.0;
                            s[slot::COMPOSITE] = BlendMode::DestinationIn as i32 as f64;
                        }
                        self.load(frame.off_id);
                        (cb.fill)(cb.ctx, frame.off_id, quad.as_ptr(), quad.len(), true);
                    }
                    MaskMode::Luma => {
                        let tmp_id = self.take_mask_canvas(frame.w, frame.h, cb);
                        {
                            let s = self.state_mut(tmp_id);
                            *s = slot::INITIAL;
                            s[..6].copy_from_slice(&m);
                            s[slot::FILL_KIND] = PaintKind::Gradient.value();
                            s[slot::FILL_GRADIENT] = frame.mask_id as f64;
                            s[slot::GLOBAL_ALPHA] = 1.0;
                            s[slot::COMPOSITE] = BlendMode::SourceOver as i32 as f64;
                        }
                        self.load(tmp_id);
                        (cb.fill)(cb.ctx, tmp_id, quad.as_ptr(), quad.len(), true);
                        let id_mat = [1.0, 0.0, 0.0, 1.0, 0.0, 0.0];
                        (cb.apply_mask)(cb.ctx, frame.off_id, tmp_id, id_mat.as_ptr(), w, h, MaskMode::Luma as i32);
                        self.return_mask_canvas(tmp_id, frame.w, frame.h, cb);
                    }
                }
            }
        }
    }
}

#[inline(always)]
fn transform_state(s: &mut [f64; slot::STATE_SIZE], a: f64, b: f64, c: f64, d: f64, e: f64, f: f64) {
    let sa = s[0];
    let sb = s[1];
    let sc = s[2];
    let sd = s[3];
    let se = s[4];
    let sf = s[5];
    s[0] = sa * a + sc * b;
    s[1] = sb * a + sd * b;
    s[2] = sa * c + sc * d;
    s[3] = sb * c + sd * d;
    s[4] = sa * e + sc * f + se;
    s[5] = sb * e + sd * f + sf;
}

#[inline(always)]
fn put_slot(s: &mut [f64; slot::STATE_SIZE], k: usize, v: f64, pending: &mut bool) {
    if s[k] != v || v.is_nan() {
        s[k] = v;
        *pending = true;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn path_and_ribbon_bounds_work() {
        let path = [
            PathVerb::Move.value(),
            10.0,
            20.0,
            PathVerb::Cubic.value(),
            30.0,
            5.0,
            50.0,
            40.0,
            60.0,
            25.0,
            PathVerb::Close.value(),
        ];
        assert_eq!(path_bounds(&path), Some(CgRect::new(10.0, 5.0, 50.0, 35.0)));

        let mut s = slot::INITIAL;
        s[slot::LINE_WIDTH] = 4.0;
        s[slot::LINE_JOIN] = LineJoin::Miter.value();
        s[slot::MITER_LIMIT] = 10.0;
        let sb = stroked_bounds(path_bounds(&path), &s).unwrap();
        assert_eq!(sb, CgRect::new(-11.0, -16.0, 92.0, 77.0));

        let pts = [10.0, 20.0, 5.0, 40.0, 50.0, 10.0];
        assert_eq!(ribbon_bounds(&pts, 2), Some(CgRect::new(5.0, 15.0, 45.0, 45.0)));
    }

    #[test]
    fn stream_state_push_pop_and_safe_int() {
        assert_eq!(safe_int(f64::NAN), None);
        assert_eq!(safe_int(f64::INFINITY), None);
        assert_eq!(safe_int(1e20), None);
        assert_eq!(safe_int(42.0), Some(42));

        let mut st = [0.0_f64; slot::STATE_SIZE];
        let mut cs = CommandStream::new(st.as_mut_ptr());
        cs.state_mut(1)[slot::GLOBAL_ALPHA] = 0.5;
        cs.push(1);
        cs.state_mut(1)[slot::GLOBAL_ALPHA] = 0.25;
        cs.pop(1);
        assert_eq!(cs.state_mut(1)[slot::GLOBAL_ALPHA], 0.5);
        cs.load(1);
        assert_eq!(st[slot::GLOBAL_ALPHA], 0.5);
    }
}
