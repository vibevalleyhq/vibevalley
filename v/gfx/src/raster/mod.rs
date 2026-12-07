//! Vello-style 16x16 sparse-strip 2D vector rasterizer
//! with an `objc2-metal` compute backend running `Raster.metal`.

#![allow(
    clippy::assign_op_pattern,
    clippy::chunks_exact_to_as_chunks,
    clippy::excessive_precision,
    clippy::explicit_counter_loop,
    clippy::if_same_then_else,
    clippy::len_without_is_empty,
    clippy::manual_clamp,
    clippy::manual_div_ceil,
    clippy::manual_memcpy,
    clippy::manual_range_contains,
    clippy::missing_safety_doc,
    clippy::needless_late_init,
    clippy::needless_range_loop,
    clippy::neg_cmp_op_on_partial_ord,
    clippy::new_without_default,
    clippy::not_unsafe_ptr_arg_deref,
    clippy::question_mark,
    clippy::should_implement_trait,
    clippy::too_many_arguments,
    clippy::type_complexity,
    clippy::unnecessary_unwrap,
    reason = "hot-path rasterizer kernels preserving IEEE-754 parity"
)]

pub mod adaptive;
pub mod binner;
pub mod command_stream;
pub mod encode;
pub mod flatten;
pub mod image_io;
pub mod lines;
#[cfg(target_os = "macos")]
pub mod metal;
pub mod msl_stdlib;
pub mod post;
#[path = "protocol.generated.rs"]
pub mod protocol;
pub mod replay;
pub mod ribbon;
pub mod strip_scene;
pub mod stroker;

pub use adaptive::AdaptiveError;
pub use image_io::ImageIoError;
#[cfg(target_os = "macos")]
pub use metal::MetalError;
pub use msl_stdlib::MslStdlibError;
pub use post::PostError;

/// Device-space flattening tolerance in pixels.
pub const FLAT_TOLERANCE: f32 = 0.2;

/// Path verb opcodes for `flatten`.
pub const PATH_VERB_MOVE: f64 = 1.0;
pub const PATH_VERB_LINE: f64 = 2.0;
pub const PATH_VERB_QUAD: f64 = 3.0;
pub const PATH_VERB_CUBIC: f64 = 4.0;
pub const PATH_VERB_CLOSE: f64 = 5.0;

/// Line cap codes for `Stroker`.
pub const LINE_CAP_BUTT: i32 = 0;
pub const LINE_CAP_ROUND: i32 = 1;
pub const LINE_CAP_SQUARE: i32 = 2;

/// Line join codes for `Stroker`.
pub const LINE_JOIN_MITER: i32 = 0;
pub const LINE_JOIN_ROUND: i32 = 1;
pub const LINE_JOIN_BEVEL: i32 = 2;

/// `BlendMode.clearOp` opcode in `Raster.metal`.
pub const BLEND_MODE_CLEAR_OP: i32 = 26;

/// `GradientKind.boxShadow` opcode in `Raster.metal`.
pub const GRADIENT_KIND_BOX_SHADOW: i32 = 2;

/// `PaintKind.gradient` raw value.
pub const PAINT_KIND_GRADIENT: f64 = 1.0;

/// `RibbonCap` raw values.
pub const RIBBON_CAP_BUTT: i32 = 0;
pub const RIBBON_CAP_ROUND: i32 = 1;

/// `Slot` offsets for command stream replay.
pub mod slot {
    pub const GLOBAL_ALPHA: usize = 7;
    pub const FILL_KIND: usize = 12;
    pub const FILL_COLOR: usize = 13;
    pub const FILL_GRADIENT: usize = 17;
    pub const STROKE_KIND: usize = 18;
    pub const STROKE_COLOR: usize = 19;
    pub const STROKE_GRADIENT: usize = 23;
}

/// 2D point matching Metal `float2` (size 8, align 8).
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

/// Device-space segment matching Metal `float4` (size 16, align 16).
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

/// Strip command matching two Metal `int4` words (size 32, align 32).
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
