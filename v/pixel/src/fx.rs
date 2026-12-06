//! Zero-allocation pixel-art game-feel VFX engine:
//! fixed-capacity [`ParticlePool`], world-space floating pixel emotes (`Heart`, `Star`, `WaterDrop`,
//! `Note`, `Sparkle`), expanding isometric ripples, and quadratic-damped [`CameraTrauma`].

use crate::gbuf::{MAT_DEFAULT, MAT_UNLIT, N_TOP, PixelBuf, hash2};
use crate::iso::{IsoProj, iso_depth};

const MAX_PARTICLES: usize = 128;
const MAX_EMOTES: usize = 24;
const MAX_RIPPLES: usize = 24;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum EmoteKind {
    Heart,
    Star,
    WaterDrop,
    Note,
    Sparkle,
}

#[derive(Clone, Copy, Debug)]
struct Particle {
    active: bool,
    u: f32,
    v: f32,
    h: f32,
    vu: f32,
    vv: f32,
    vh: f32,
    gravity: f32,
    floor_h: f32,
    age: f32,
    max_age: f32,
    color: u32,
    size: i32,
    emissive: bool,
}

impl Default for Particle {
    fn default() -> Self {
        Self {
            active: false,
            u: 0.0,
            v: 0.0,
            h: 0.0,
            vu: 0.0,
            vv: 0.0,
            vh: 0.0,
            gravity: 48.0,
            floor_h: 4.0,
            age: 0.0,
            max_age: 1.0,
            color: 0xffffff,
            size: 1,
            emissive: false,
        }
    }
}

#[derive(Clone, Copy, Debug, Default)]
struct FloatingEmote {
    active: bool,
    u: f32,
    v: f32,
    h: f32,
    age: f32,
    max_age: f32,
    kind: Option<EmoteKind>,
}

#[derive(Clone, Copy, Debug, Default)]
struct IsoRipple {
    active: bool,
    u: f32,
    v: f32,
    h: f32,
    age: f32,
    max_age: f32,
    max_radius_px: f32,
    color: u32,
}

/// Quadratic-damped tactile camera micro-shake (e.g. crisp 1–2px thump on harvest or roof cutaway).
#[derive(Clone, Copy, Debug, Default)]
pub struct CameraTrauma {
    trauma: f32,
}

impl CameraTrauma {
    pub fn add(&mut self, amount: f32) {
        self.trauma = (self.trauma + amount).clamp(0.0, 1.0);
    }

    pub fn step(&mut self, dt: f32) {
        self.trauma = (self.trauma - dt * 2.8).max(0.0);
    }

    pub fn is_active(&self) -> bool {
        self.trauma > 0.01
    }

    pub fn settle(&mut self) {
        self.trauma = 0.0;
    }

    /// Returns subtle `(dx_art_px, dy_art_px)` micro-shake scaled quadratically by `trauma^2`.
    pub fn offset(&self, elapsed: f32) -> (f32, f32) {
        if self.trauma <= 0.01 {
            return (0.0, 0.0);
        }
        let mag = self.trauma * self.trauma * 2.4;
        ((elapsed * 47.0).sin() * mag, (elapsed * 61.0 + 1.3).cos() * mag)
    }
}

/// Fixed-capacity, zero-allocation world-space VFX pool for particles, floating emotes, and ripples.
#[derive(Clone, Debug)]
pub struct FxSystem {
    particles: [Particle; MAX_PARTICLES],
    particle_cursor: usize,
    emotes: [FloatingEmote; MAX_EMOTES],
    emote_cursor: usize,
    ripples: [IsoRipple; MAX_RIPPLES],
    ripple_cursor: usize,
    pub trauma: CameraTrauma,
}

impl Default for FxSystem {
    fn default() -> Self {
        Self::new()
    }
}

impl FxSystem {
    pub fn new() -> Self {
        Self {
            particles: [Particle::default(); MAX_PARTICLES],
            particle_cursor: 0,
            emotes: [FloatingEmote::default(); MAX_EMOTES],
            emote_cursor: 0,
            ripples: [IsoRipple::default(); MAX_RIPPLES],
            ripple_cursor: 0,
            trauma: CameraTrauma::default(),
        }
    }

    pub fn is_active(&self) -> bool {
        self.trauma.is_active() || self.particles.iter().any(|p| p.active) || self.emotes.iter().any(|e| e.active) || self.ripples.iter().any(|r| r.active)
    }

    pub fn clear(&mut self) {
        for p in &mut self.particles {
            p.active = false;
        }
        for e in &mut self.emotes {
            e.active = false;
        }
        for r in &mut self.ripples {
            r.active = false;
        }
        self.trauma.settle();
    }

    /// Emits a deterministic burst of physics-driven pixel particles (soil, gold stars, water drops, roof dust).
    #[allow(clippy::too_many_arguments)]
    pub fn spawn_burst(&mut self, u: f32, v: f32, h: f32, floor_h: f32, count: usize, palette: &[u32], spread: f32, upward: f32, emissive: bool, seed: u32) {
        if palette.is_empty() {
            return;
        }
        for i in 0..count.min(32) {
            let slot = self.particle_cursor;
            self.particle_cursor = (self.particle_cursor + 1) % MAX_PARTICLES;
            let a = hash2(i as i32, 3, seed) * std::f32::consts::TAU;
            let spd = spread * (0.4 + hash2(i as i32, 7, seed) * 0.8);
            let vh = upward * (0.65 + hash2(i as i32, 13, seed) * 0.7);
            let max_age = 0.45 + hash2(i as i32, 19, seed) * 0.50;
            self.particles[slot] = Particle {
                active: true,
                u,
                v,
                h: h + 2.0,
                vu: a.cos() * spd,
                vv: a.sin() * spd,
                vh,
                gravity: 64.0,
                floor_h,
                age: 0.0,
                max_age,
                color: palette[i % palette.len()],
                size: if i % 3 == 0 { 2 } else { 1 },
                emissive,
            };
        }
    }

    /// Spawns a world-space floating pixel icon (`Heart`, `Star`, `WaterDrop`, `Note`, `Sparkle`).
    pub fn spawn_emote(&mut self, u: f32, v: f32, h: f32, kind: EmoteKind) {
        let slot = self.emote_cursor;
        self.emote_cursor = (self.emote_cursor + 1) % MAX_EMOTES;
        self.emotes[slot] = FloatingEmote {
            active: true,
            u,
            v,
            h,
            age: 0.0,
            max_age: 1.15,
            kind: Some(kind),
        };
    }

    /// Spawns an expanding 2:1 isometric surface ripple ring (canal clicks, rain splashes, koi).
    pub fn spawn_ripple(&mut self, u: f32, v: f32, h: f32, max_radius_px: f32, color: u32) {
        let slot = self.ripple_cursor;
        self.ripple_cursor = (self.ripple_cursor + 1) % MAX_RIPPLES;
        self.ripples[slot] = IsoRipple {
            active: true,
            u,
            v,
            h,
            age: 0.0,
            max_age: 0.75,
            max_radius_px,
            color,
        };
    }

    /// Advances all active particles, emotes, ripples, and camera trauma by `dt` seconds.
    pub fn step(&mut self, dt: f32) {
        let dt = dt.clamp(0.0, 0.05);
        self.trauma.step(dt);

        for p in &mut self.particles {
            if !p.active {
                continue;
            }
            p.age += dt;
            if p.age >= p.max_age {
                p.active = false;
                continue;
            }
            p.u += p.vu * dt;
            p.v += p.vv * dt;
            p.vh -= p.gravity * dt;
            p.h += p.vh * dt;
            let drag = (1.0 - dt * 2.2).max(0.5);
            p.vu *= drag;
            p.vv *= drag;
            if p.h < p.floor_h {
                p.h = p.floor_h;
                p.vh = (-p.vh * 0.35).max(0.0);
                p.vu *= 0.6;
                p.vv *= 0.6;
            }
        }

        for e in &mut self.emotes {
            if !e.active {
                continue;
            }
            e.age += dt;
            if e.age >= e.max_age {
                e.active = false;
            }
        }

        for r in &mut self.ripples {
            if !r.active {
                continue;
            }
            r.age += dt;
            if r.age >= r.max_age {
                r.active = false;
            }
        }
    }

    /// Renders all active ripples, particles, and floating pixel emotes into `pb`.
    pub fn render(&self, pb: &mut PixelBuf, proj: &IsoProj) {
        pb.brush.occ = 0;
        pb.set_normal(N_TOP);

        // 1. Expanding isometric surface ripples
        pb.brush.emis = 25;
        pb.brush.mat = MAT_DEFAULT;
        for r in &self.ripples {
            if !r.active {
                continue;
            }
            let t = (r.age / r.max_age).clamp(0.0, 1.0);
            let ease = 1.0 - (1.0 - t) * (1.0 - t);
            let rx = (r.max_radius_px * ease).round() as i32;
            let ry = (rx / 2).max(1);
            if rx < 2 {
                continue;
            }
            let (cx, cy) = proj.iso(r.u, r.v, r.h);
            pb.brush.depth = iso_depth(r.u, r.v, r.h + 1.0, -0.005);
            let steps = (rx * 4).clamp(12, 36);
            for s in 0..steps {
                let a = (s as f32 / steps as f32) * std::f32::consts::TAU;
                let px = cx + (a.cos() * rx as f32).round() as i32;
                let py = cy + (a.sin() * ry as f32).round() as i32;
                pb.put(px, py, r.color);
            }
        }

        // 2. Physics particles
        for p in &self.particles {
            if !p.active {
                continue;
            }
            let (sx, sy) = proj.iso(p.u, p.v, p.h);
            pb.brush.depth = iso_depth(p.u, p.v, p.h + 4.0, -0.010);
            pb.brush.emis = if p.emissive { 170 } else { 0 };
            pb.brush.mat = if p.emissive { MAT_UNLIT } else { MAT_DEFAULT };
            pb.fill_rect(sx, sy, p.size, p.size, p.color);
        }

        // 3. World-space floating pixel emotes (ease-out rise)
        pb.brush.depth = 1_300;
        pb.brush.emis = 165;
        pb.brush.mat = MAT_UNLIT;
        pb.brush.ztest = false;
        for e in &self.emotes {
            let (true, Some(kind)) = (e.active, e.kind) else { continue };
            let t = (e.age / e.max_age).clamp(0.0, 1.0);
            let ease = 1.0 - (1.0 - t) * (1.0 - t) * (1.0 - t);
            let sway = (t * 8.0).sin() * 1.5;
            let (sx, sy) = proj.iso(e.u, e.v, e.h + 14.0 + ease * 18.0);
            draw_pixel_emote(pb, sx + sway.round() as i32, sy, kind);
        }
        pb.brush.emis = 0;
        pb.brush.mat = MAT_DEFAULT;
        pb.brush.ztest = true;
    }
}

fn draw_pixel_emote(pb: &mut PixelBuf, x: i32, y: i32, kind: EmoteKind) {
    const INK: u32 = 0x1e1620;
    match kind {
        EmoteKind::Heart => {
            pb.fill_rect(x - 3, y - 2, 7, 4, INK);
            pb.fill_rect(x - 2, y + 2, 5, 1, INK);
            pb.put(x, y + 3, INK);
            pb.fill_rect(x - 2, y - 2, 2, 2, 0xf25c78);
            pb.fill_rect(x + 1, y - 2, 2, 2, 0xf25c78);
            pb.fill_rect(x - 2, y, 5, 1, 0xf25c78);
            pb.fill_rect(x - 1, y + 1, 3, 1, 0xd93c5c);
            pb.put(x, y + 2, 0xd93c5c);
            pb.put(x - 2, y - 2, 0xffb8c6);
        }
        EmoteKind::Star => {
            pb.fill_rect(x - 1, y - 3, 3, 7, 0xffd252);
            pb.fill_rect(x - 3, y - 1, 7, 3, 0xffd252);
            pb.fill_rect(x, y - 1, 1, 3, 0xfffce4);
            pb.fill_rect(x - 1, y, 3, 1, 0xfffce4);
        }
        EmoteKind::WaterDrop => {
            pb.put(x, y - 3, 0xa8ecff);
            pb.fill_rect(x - 1, y - 2, 3, 2, 0x64c8f2);
            pb.fill_rect(x - 2, y, 5, 2, 0x42a6de);
            pb.fill_rect(x - 1, y + 2, 3, 1, 0x2a7cb4);
            pb.put(x - 1, y, 0xdcf8ff);
        }
        EmoteKind::Note => {
            pb.fill_rect(x - 1, y - 3, 5, 2, 0xffe484);
            pb.fill_rect(x - 1, y - 1, 1, 4, 0xffe484);
            pb.fill_rect(x + 3, y - 1, 1, 3, 0xffe484);
            pb.fill_rect(x - 2, y + 2, 2, 2, 0xffb84c);
            pb.fill_rect(x + 2, y + 1, 2, 2, 0xffb84c);
        }
        EmoteKind::Sparkle => {
            pb.put(x, y - 2, 0xfff8d0);
            pb.put(x, y + 2, 0xfff8d0);
            pb.put(x - 2, y, 0xfff8d0);
            pb.put(x + 2, y, 0xfff8d0);
            pb.put(x, y, 0xffd268);
        }
    }
}
