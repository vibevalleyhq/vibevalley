//! Vello-style 16x16 sparse-strip 2D vector rasterizer (ported from Dolly's `dolly-raster`)
//! with an `objc2-metal` compute backend running `Raster.metal`.

#![allow(
    clippy::manual_clamp,
    clippy::manual_memcpy,
    clippy::manual_range_contains,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::not_unsafe_ptr_arg_deref,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    reason = "ported verbatim from dolly-raster hot-path kernels"
)]

use std::alloc::{Layout, alloc, dealloc, handle_alloc_error, realloc};
use std::marker::PhantomData;
use std::ops::{Deref, DerefMut};

pub mod binner;
pub mod encode;
pub mod flatten;
pub mod lines;
#[cfg(target_os = "macos")]
pub mod metal;
pub mod ribbon;
pub mod strip_scene;
pub mod stroker;

/// Device-space flattening tolerance in pixels.
pub const FLAT_TOLERANCE: f32 = 0.2;

/// `PathVerb` raw values matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const PATH_VERB_MOVE: f64 = 1.0;
pub const PATH_VERB_LINE: f64 = 2.0;
pub const PATH_VERB_QUAD: f64 = 3.0;
pub const PATH_VERB_CUBIC: f64 = 4.0;
pub const PATH_VERB_CLOSE: f64 = 5.0;

/// `LineCap` raw values matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const LINE_CAP_BUTT: i32 = 0;
pub const LINE_CAP_ROUND: i32 = 1;
pub const LINE_CAP_SQUARE: i32 = 2;

/// `LineJoin` raw values matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const LINE_JOIN_MITER: i32 = 0;
pub const LINE_JOIN_ROUND: i32 = 1;
pub const LINE_JOIN_BEVEL: i32 = 2;

/// `BlendMode.clearOp` matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const BLEND_MODE_CLEAR_OP: i32 = 26;

/// `PaintKind.gradient` raw value matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const PAINT_KIND_GRADIENT: f64 = 1.0;

/// `GradientKind.boxShadow` raw value matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const GRADIENT_KIND_BOX_SHADOW: i32 = 2;

/// `RibbonCap` raw values matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const RIBBON_CAP_BUTT: i32 = 0;
pub const RIBBON_CAP_ROUND: i32 = 1;

/// `Slot` offsets matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub mod slot {
    pub const GLOBAL_ALPHA: usize = 7;
    pub const FILL_KIND: usize = 12;
    pub const FILL_COLOR: usize = 13;
    pub const FILL_GRADIENT: usize = 17;
    pub const STROKE_KIND: usize = 18;
    pub const STROKE_COLOR: usize = 19;
    pub const STROKE_GRADIENT: usize = 23;
}

/// 2D point laid out identically to Swift `SIMD2<Float>` (size 8, align 8).
#[repr(C, align(8))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct P2 {
    pub x: f32,
    pub y: f32,
}

impl P2 {
    #[inline(always)]
    pub const fn new(x: f32, y: f32) -> Self {
        Self { x, y }
    }

    #[inline(always)]
    pub fn add(self, rhs: Self) -> Self {
        Self::new(self.x + rhs.x, self.y + rhs.y)
    }

    #[inline(always)]
    pub fn sub(self, rhs: Self) -> Self {
        Self::new(self.x - rhs.x, self.y - rhs.y)
    }

    #[inline(always)]
    pub fn scale(self, s: f32) -> Self {
        Self::new(self.x * s, self.y * s)
    }

    #[inline(always)]
    pub fn div(self, s: f32) -> Self {
        Self::new(self.x / s, self.y / s)
    }

    #[inline(always)]
    pub fn neg(self) -> Self {
        Self::new(-self.x, -self.y)
    }

    #[inline(always)]
    pub fn dot(self, rhs: Self) -> f32 {
        self.x * rhs.x + self.y * rhs.y
    }

    #[inline(always)]
    pub fn length(self) -> f32 {
        (self.x * self.x + self.y * self.y).sqrt()
    }

    #[inline(always)]
    pub fn dist_sq(self, rhs: Self) -> f32 {
        let dx = self.x - rhs.x;
        let dy = self.y - rhs.y;
        dx * dx + dy * dy
    }

    #[inline(always)]
    pub fn dist(self, rhs: Self) -> f32 {
        self.dist_sq(rhs).sqrt()
    }

    #[inline(always)]
    pub fn is_finite(self) -> bool {
        self.x.is_finite() && self.y.is_finite()
    }
}

/// Device-space segment laid out identically to Swift `SIMD4<Float>` (size 16, align 16).
#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Seg4 {
    pub x0: f32,
    pub y0: f32,
    pub x1: f32,
    pub y1: f32,
}

impl Seg4 {
    #[inline(always)]
    pub const fn new(x0: f32, y0: f32, x1: f32, y1: f32) -> Self {
        Self { x0, y0, x1, y1 }
    }
}

/// Strip command laid out identically to Swift `SIMD8<Int32>` (size 32, align 32).
#[repr(C, align(32))]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub struct Cmd8(pub [i32; 8]);

impl Cmd8 {
    #[inline(always)]
    #[allow(clippy::too_many_arguments)]
    pub const fn new(c0: i32, c1: i32, c2: i32, c3: i32, c4: i32, c5: i32, c6: i32, c7: i32) -> Self {
        Self([c0, c1, c2, c3, c4, c5, c6, c7])
    }
}

/// ABI-stable header matching `PodVec<T>` for direct Swift `RustVec<T>` reads/writes.
#[repr(C)]
pub struct RawBufHeader {
    pub ptr: *mut u8,
    pub len: usize,
    pub cap: usize,
}

/// Growable POD buffer with `#[repr(C)]` layout matching `RawBufHeader` so Swift `RustVec<T>` can
/// read/write elements directly without FFI overhead on the fast path.
#[repr(C)]
pub struct PodVec<T: Copy> {
    pub ptr: *mut T,
    pub len: usize,
    pub cap: usize,
    _marker: PhantomData<T>,
}

unsafe impl<T: Copy + Send> Send for PodVec<T> {}
unsafe impl<T: Copy + Sync> Sync for PodVec<T> {}

impl<T: Copy> PodVec<T> {
    pub fn with_capacity(cap: usize) -> Self {
        assert!(size_of::<T>() > 0);
        let cap = cap.max(16);
        let layout = Layout::array::<T>(cap).expect("PodVec capacity overflow");
        let ptr = unsafe { alloc(layout) as *mut T };
        if ptr.is_null() {
            handle_alloc_error(layout);
        }
        Self {
            ptr,
            len: 0,
            cap,
            _marker: PhantomData,
        }
    }

    #[inline(always)]
    pub fn len(&self) -> usize {
        self.len
    }

    #[inline(always)]
    pub fn is_empty(&self) -> bool {
        self.len == 0
    }

    #[inline(always)]
    pub fn capacity(&self) -> usize {
        self.cap
    }

    #[inline(always)]
    pub fn clear(&mut self) {
        self.len = 0;
    }

    #[inline(always)]
    pub fn set_len(&mut self, len: usize) {
        debug_assert!(len <= self.cap);
        self.len = len;
    }

    #[inline(always)]
    pub fn as_ptr(&self) -> *const T {
        self.ptr
    }

    #[inline(always)]
    pub fn as_mut_ptr(&mut self) -> *mut T {
        self.ptr
    }

    #[inline(always)]
    pub fn header_mut(&mut self) -> *mut RawBufHeader {
        (self as *mut Self) as *mut RawBufHeader
    }

    #[inline(always)]
    pub fn reserve(&mut self, extra: usize) {
        let need = self.len + extra;
        if need > self.cap {
            self.grow(need);
        }
    }

    #[inline(never)]
    pub fn grow(&mut self, min_cap: usize) {
        let mut new_cap = if self.cap == 0 { 16 } else { self.cap * 2 };
        while new_cap < min_cap {
            new_cap *= 2;
        }
        let new_layout = Layout::array::<T>(new_cap).expect("PodVec capacity overflow");
        let new_ptr = if self.cap == 0 || self.ptr.is_null() {
            unsafe { alloc(new_layout) as *mut T }
        } else {
            let old_layout = Layout::array::<T>(self.cap).expect("PodVec old layout");
            unsafe { realloc(self.ptr as *mut u8, old_layout, new_layout.size()) as *mut T }
        };
        if new_ptr.is_null() {
            handle_alloc_error(new_layout);
        }
        self.ptr = new_ptr;
        self.cap = new_cap;
    }

    #[inline(always)]
    pub fn push(&mut self, v: T) {
        if self.len == self.cap {
            self.grow(self.len + 1);
        }
        unsafe {
            self.ptr.add(self.len).write(v);
        }
        self.len += 1;
    }

    #[inline(always)]
    pub fn unsafe_push(&mut self, v: T) {
        debug_assert!(self.len < self.cap);
        unsafe {
            self.ptr.add(self.len).write(v);
        }
        self.len += 1;
    }

    #[inline(always)]
    pub fn extend(&mut self, n: usize) -> &mut [T] {
        let cur = self.len;
        let need = cur + n;
        if need > self.cap {
            self.grow(need);
        }
        self.len = need;
        unsafe { std::slice::from_raw_parts_mut(self.ptr.add(cur), n) }
    }

    #[inline(always)]
    pub fn append(&mut self, src: &[T]) {
        if !src.is_empty() {
            let dst = self.extend(src.len());
            dst.copy_from_slice(src);
        }
    }

    #[inline(always)]
    pub fn zeroed(&mut self, n: usize) -> &mut [T] {
        self.len = 0;
        if n > self.cap {
            self.grow(n);
        }
        self.len = n;
        if n > 0 {
            unsafe {
                std::ptr::write_bytes(self.ptr, 0, n);
            }
        }
        unsafe { std::slice::from_raw_parts_mut(self.ptr, n) }
    }

    #[inline(always)]
    pub fn scratch(&mut self, n: usize) -> &mut [T] {
        self.len = 0;
        if n > self.cap {
            self.grow(n);
        }
        self.len = n;
        unsafe { std::slice::from_raw_parts_mut(self.ptr, n) }
    }

    #[inline(always)]
    pub fn byte_count(&self) -> usize {
        self.len * size_of::<T>()
    }
}

impl<T: Copy> Drop for PodVec<T> {
    fn drop(&mut self) {
        if self.cap > 0 && !self.ptr.is_null() {
            let layout = Layout::array::<T>(self.cap).expect("PodVec drop layout");
            unsafe {
                dealloc(self.ptr as *mut u8, layout);
            }
            self.ptr = std::ptr::null_mut();
            self.cap = 0;
            self.len = 0;
        }
    }
}

impl<T: Copy> Deref for PodVec<T> {
    type Target = [T];

    #[inline(always)]
    fn deref(&self) -> &[T] {
        if self.len == 0 {
            &[]
        } else {
            unsafe { std::slice::from_raw_parts(self.ptr, self.len) }
        }
    }
}

impl<T: Copy> DerefMut for PodVec<T> {
    #[inline(always)]
    fn deref_mut(&mut self) -> &mut [T] {
        if self.len == 0 {
            &mut []
        } else {
            unsafe { std::slice::from_raw_parts_mut(self.ptr, self.len) }
        }
    }
}

/// Grows any `PodVec<T>` via its `RawBufHeader`.
///
/// # Safety
/// `buf` must point to a valid `PodVec<T>` allocated with `elem_size == size_of::<T>()` and
/// `elem_align == align_of::<T>()`.
pub unsafe fn raw_buf_grow(buf: *mut RawBufHeader, min_cap: usize, elem_size: usize, elem_align: usize) {
    if buf.is_null() || elem_size == 0 || !elem_align.is_power_of_two() {
        return;
    }
    let h = unsafe { &mut *buf };
    let mut new_cap = if h.cap == 0 { 16 } else { h.cap * 2 };
    while new_cap < min_cap {
        new_cap *= 2;
    }
    let new_size = new_cap.checked_mul(elem_size).expect("RawBufHeader capacity overflow");
    let new_layout = Layout::from_size_align(new_size, elem_align).expect("RawBufHeader layout");
    let new_ptr = if h.cap == 0 || h.ptr.is_null() {
        unsafe { alloc(new_layout) }
    } else {
        let old_layout = Layout::from_size_align(h.cap * elem_size, elem_align).expect("RawBufHeader old layout");
        unsafe { realloc(h.ptr, old_layout, new_size) }
    };
    if new_ptr.is_null() {
        handle_alloc_error(new_layout);
    }
    h.ptr = new_ptr;
    h.cap = new_cap;
}
