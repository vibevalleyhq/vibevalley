//! GPU strip-scene buffers and command flags, matching `StripScene.swift`.

use std::collections::HashMap;

use crate::{Cmd8, P2, PodVec, Seg4};

/// Packed pixel box `x0=0, y0=0, x1=16, y1=16` (5 bits per coordinate).
pub const FULL_TILE: i32 = (16 << 10) | (16 << 15);

/// Bit 30 of `cmd_tile[i]` marks a solid unclipped full-tile command (`pn == 0, cn == 0, cs >= 0, box == fullTile, mt < 0`).
pub const SOLID_TILE_FLAG: i32 = 1 << 30;

/// Bit 29 marks a solid unclipped full-tile command whose draw is opaque and active on the tile.
pub const OPAQUE_KILL_FLAG: i32 = 1 << 29;

/// Mask extracting the tile index from a `cmd_tile[i]` entry.
pub const TILE_INDEX_MASK: i32 = OPAQUE_KILL_FLAG - 1;

/// Packs tile-local bounds into 5-bit fields `(x0 | y0 << 5 | x1 << 10 | y1 << 15)`.
#[inline(always)]
pub fn pixel_box(x0: f32, y0: f32, x1: f32, y1: f32) -> i32 {
    let a = 0.0_f32.max(16.0_f32.min(x0.floor())) as i32;
    let b = 0.0_f32.max(16.0_f32.min(y0.floor())) as i32;
    let c = 0.0_f32.max(16.0_f32.min(x1.ceil())) as i32;
    let d = 0.0_f32.max(16.0_f32.min(y1.ceil())) as i32;
    a | (b << 5) | (c << 10) | (d << 15)
}

/// Scalar fields of `StripScene` exposed directly to Swift without per-field FFI calls.
#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct SceneScalars {
    pub clear_color: Seg4,
    pub features: i32,
    pub any_opaque: u8,
    pub any_opaque_kill: u8,
    pub has_clear_color: u8,
}

/// CPU-side scene buffers flushed to Metal per canvas.
pub struct StripScene {
    pub draws: PodVec<f32>,
    pub opaque_draw: PodVec<u8>,
    pub cmds: PodVec<Cmd8>,
    pub cmd_tile: PodVec<i32>,
    pub pieces: PodVec<Seg4>,
    pub cross: PodVec<P2>,
    pub ramps: PodVec<f32>,
    pub scalars: SceneScalars,
    pub ramp_slot: HashMap<isize, usize>,
}

impl Default for StripScene {
    fn default() -> Self {
        Self::new()
    }
}

impl StripScene {
    pub fn new() -> Self {
        Self {
            draws: PodVec::with_capacity(32 * 16),
            opaque_draw: PodVec::with_capacity(16),
            cmds: PodVec::with_capacity(64),
            cmd_tile: PodVec::with_capacity(64),
            pieces: PodVec::with_capacity(256),
            cross: PodVec::with_capacity(64),
            ramps: PodVec::with_capacity(16),
            scalars: SceneScalars::default(),
            ramp_slot: HashMap::new(),
        }
    }

    #[inline(always)]
    pub fn draw_count(&self) -> i32 {
        (self.draws.len() / 32) as i32
    }

    #[inline(always)]
    pub fn is_empty(&self) -> bool {
        self.cmd_tile.is_empty() && self.scalars.has_clear_color == 0
    }

    pub fn set_clear_color(&mut self, color: Seg4) {
        self.reset();
        self.scalars.has_clear_color = 1;
        self.scalars.clear_color = color;
    }

    pub fn reset(&mut self) {
        self.draws.clear();
        self.opaque_draw.clear();
        self.scalars = SceneScalars::default();
        self.cmds.clear();
        self.cmd_tile.clear();
        self.pieces.clear();
        self.cross.clear();
        self.ramps.clear();
        if !self.ramp_slot.is_empty() {
            self.ramp_slot.clear();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn pixel_box_clamps_and_handles_nan() {
        assert_eq!(pixel_box(0.0, 0.0, 16.0, 16.0), FULL_TILE);
        assert_eq!(pixel_box(-4.5, 1.2, 15.1, 20.0), 0 | (1 << 5) | (16 << 10) | (16 << 15));
        assert_eq!(
            pixel_box(f32::NAN, f32::NEG_INFINITY, f32::INFINITY, f32::NAN),
            16 | (0 << 5) | (16 << 10) | (16 << 15)
        );
    }

    #[test]
    fn clear_color_resets_scene_and_flags() {
        let mut s = StripScene::new();
        s.cmds.push(Cmd8::default());
        s.cmd_tile.push(1);
        s.scalars.features = 7;
        s.scalars.any_opaque = 1;
        assert!(!s.is_empty());

        s.set_clear_color(Seg4::new(0.25, 0.5, 0.75, 1.0));
        assert_eq!(s.cmd_tile.len(), 0);
        assert_eq!(s.scalars.features, 0);
        assert_eq!(s.scalars.any_opaque, 0);
        assert_eq!(s.scalars.has_clear_color, 1);
        assert!(!s.is_empty());

        s.reset();
        assert!(s.is_empty());
    }
}
