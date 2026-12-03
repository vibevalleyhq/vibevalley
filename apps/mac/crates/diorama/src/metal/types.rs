use super::buffers::fnv1a_u64;
use crate::asset::{AssetBundle, LightPreset, TiltShiftSpec};
use crate::camera::CameraMatrices;
use crate::world::{DioramaWorld, RenderInstance};
use std::sync::Arc;

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum RenderQuality {
    Ultra,
    Interactive,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Default)]
pub enum DofMode {
    Crisp,
    #[default]
    Miniature,
    Off,
}

#[derive(Clone, Debug)]
pub struct RenderSceneInput {
    pub cam: CameraMatrices,
    pub light: LightPreset,
    pub tilt_shift: TiltShiftSpec,
    pub dof_mode: DofMode,
    pub slab_half: f32,
    pub elapsed: f32,
    pub lamp_pools: [[f32; 4]; 32],
    pub lamp_count: usize,
    pub light_grid_bounds: [f32; 4],
    pub light_grid: [[u32; 4]; 16],
    pub instances: Vec<RenderInstance>,
    pub bone_mats: Vec<[[f32; 4]; 4]>,
}

fn hash_f32(hash: &mut u64, value: f32) {
    let normalized = if value == 0.0 { 0.0f32 } else { value };
    fnv1a_u64(hash, normalized.to_bits() as u64);
}

fn hash_str(hash: &mut u64, value: &str) {
    fnv1a_u64(hash, value.len() as u64);
    for b in value.as_bytes() {
        *hash ^= u64::from(*b);
        *hash = hash.wrapping_mul(0x0000_0100_0000_01B3);
    }
}

impl RenderSceneInput {
    /// Computes a deterministic 64-bit fingerprint over every parameter that affects
    /// rendered pixels so identical static frames can skip GPU encoding and `MAP_READ`.
    pub fn frame_fingerprint(&self, width: u32, height: u32, quality: RenderQuality) -> u64 {
        let mut h: u64 = 0xcbf2_9ce4_8422_2325;
        fnv1a_u64(&mut h, u64::from(width.max(16)));
        fnv1a_u64(&mut h, u64::from(height.max(16)));
        fnv1a_u64(
            &mut h,
            match quality {
                RenderQuality::Ultra => 1,
                RenderQuality::Interactive => 2,
            },
        );
        fnv1a_u64(
            &mut h,
            match self.dof_mode {
                DofMode::Crisp => 1,
                DofMode::Miniature => 2,
                DofMode::Off => 3,
            },
        );
        hash_f32(&mut h, self.slab_half);
        hash_f32(&mut h, self.elapsed);

        for col in &self.cam.view_proj.0 {
            for &v in col {
                hash_f32(&mut h, v);
            }
        }
        for v in [
            self.cam.eye.x,
            self.cam.eye.y,
            self.cam.eye.z,
            self.cam.target.x,
            self.cam.target.y,
            self.cam.target.z,
            self.cam.aspect,
            self.cam.focus_depth,
            self.cam.fov_rad,
        ] {
            hash_f32(&mut h, v);
        }

        let l = &self.light;
        for v in [
            l.azimuth_deg,
            l.elevation_deg,
            l.key_color[0],
            l.key_color[1],
            l.key_color[2],
            l.key_intensity,
            l.sky_color[0],
            l.sky_color[1],
            l.sky_color[2],
            l.ground_color[0],
            l.ground_color[1],
            l.ground_color[2],
            l.hemi_intensity,
            l.shadow_leak[0],
            l.shadow_leak[1],
            l.shadow_leak[2],
            l.shadow_strength,
            l.table_bg[0],
            l.table_bg[1],
            l.table_bg[2],
            l.fog_color[0],
            l.fog_color[1],
            l.fog_color[2],
            l.lamp_intensity,
            l.lamp_color[0],
            l.lamp_color[1],
            l.lamp_color[2],
            l.exposure,
        ] {
            hash_f32(&mut h, v);
        }

        let ts = &self.tilt_shift;
        for v in [
            ts.focus_screen_y,
            ts.half_band,
            ts.ramp,
            ts.max_blur_px,
            ts.depth_weight,
            ts.ao_radius,
            ts.ao_intensity,
            ts.vignette,
        ] {
            hash_f32(&mut h, v);
        }

        fnv1a_u64(&mut h, self.lamp_count as u64);
        for pool in self.lamp_pools.iter().take(self.lamp_count.min(self.lamp_pools.len())) {
            for &v in pool {
                hash_f32(&mut h, v);
            }
        }
        for &v in &self.light_grid_bounds {
            hash_f32(&mut h, v);
        }
        for row in &self.light_grid {
            for &mask in row {
                fnv1a_u64(&mut h, u64::from(mask));
            }
        }

        fnv1a_u64(&mut h, self.instances.len() as u64);
        for inst in &self.instances {
            hash_str(&mut h, &inst.mesh_id);
            for col in &inst.model.0 {
                for &v in col {
                    hash_f32(&mut h, v);
                }
            }
            hash_f32(&mut h, inst.highlight);
            fnv1a_u64(&mut h, u64::from(inst.bone_base));
        }

        fnv1a_u64(&mut h, self.bone_mats.len() as u64);
        for mat in &self.bone_mats {
            for col in mat {
                for &v in col {
                    hash_f32(&mut h, v);
                }
            }
        }
        h
    }
}

/// Captures a self-contained, thread-safe snapshot of the current scene state for off-thread rendering.
pub fn prepare_scene_input(world: &DioramaWorld, bundle: &AssetBundle, aspect: f32) -> RenderSceneInput {
    let cam = world.camera.view_params(aspect);
    let light = world.blended_light(bundle);
    let slab_half = (bundle.manifest.ground_size * 0.5).max(6.0);

    let mut lamp_pools = [[0.0f32; 4]; 32];
    let mut lamp_count = 0usize;
    if let Some(lp) = world.rabbit_lantern_pos() {
        lamp_pools[lamp_count] = [lp.x, lp.y, lp.z, 2.45];
        lamp_count += 1;
    }
    for prop in &world.props {
        if prop.is_lamp && lamp_count < 32 {
            lamp_pools[lamp_count] = [prop.pos.x, prop.pos.y + 0.62, prop.pos.z, 3.25];
            lamp_count += 1;
        }
    }
    for prop in &world.props {
        if prop.asset.contains("bridge") && lamp_count < 32 {
            let (sy, cy) = prop.yaw_rad.sin_cos();
            for sgn in [-0.56f32, 0.0f32, 0.56f32] {
                if lamp_count < 32 {
                    lamp_pools[lamp_count] = [prop.pos.x + cy * sgn * prop.scale, prop.pos.y + 0.64, prop.pos.z - sy * sgn * prop.scale, 2.45];
                    lamp_count += 1;
                }
            }
        }
    }
    for prop in &world.props {
        if prop.asset == "p_boat" && lamp_count < 32 {
            let (sy, cy) = prop.yaw_rad.sin_cos();
            lamp_pools[lamp_count] = [
                prop.pos.x + cy * 0.62 * prop.scale,
                prop.pos.y + 0.36,
                prop.pos.z - sy * 0.62 * prop.scale,
                2.05,
            ];
            lamp_count += 1;
        }
    }
    for bldg in &world.buildings {
        if lamp_count < 32 {
            lamp_pools[lamp_count] = [bldg.pos.x, bldg.pos.y + 0.85, bldg.pos.z + 0.35, -3.15];
            lamp_count += 1;
        }
    }

    // Bin active lamps into a world-space 8x8 bitmask tiled light grid (covering diorama + desk spill)
    let grid_half = (slab_half + 4.0).max(12.0);
    let min_x = -grid_half;
    let min_z = -grid_half;
    let inv_span = 1.0 / (2.0 * grid_half);
    let light_grid_bounds = [min_x, min_z, inv_span, inv_span];
    let mut light_grid = [[0u32; 4]; 16];
    for (i, lp) in lamp_pools.iter().enumerate().take(lamp_count) {
        let r_bin = (lp[3].abs() * 2.35).max(3.6);
        let gx0 = (((lp[0] - r_bin - min_x) * inv_span * 8.0).floor() as i32).clamp(0, 7);
        let gx1 = (((lp[0] + r_bin - min_x) * inv_span * 8.0).floor() as i32).clamp(0, 7);
        let gz0 = (((lp[2] - r_bin - min_z) * inv_span * 8.0).floor() as i32).clamp(0, 7);
        let gz1 = (((lp[2] + r_bin - min_z) * inv_span * 8.0).floor() as i32).clamp(0, 7);
        let bit = 1u32 << i;
        for gz in gz0..=gz1 {
            for gx in gx0..=gx1 {
                let cell = (gz * 8 + gx) as usize;
                light_grid[cell >> 2][cell & 3] |= bit;
            }
        }
    }

    let (instances, bone_mats) = world.collect_render_batch(bundle);

    RenderSceneInput {
        cam,
        light,
        tilt_shift: bundle.lights.tilt_shift,
        dof_mode: DofMode::Miniature,
        slab_half,
        elapsed: world.elapsed,
        lamp_pools,
        lamp_count,
        light_grid_bounds,
        light_grid,
        instances,
        bone_mats,
    }
}

#[derive(Clone, Copy, Debug)]
pub struct FrameStats {
    pub width: u32,
    pub height: u32,
    pub gpu_ms: f32,
    pub readback_ms: f32,
    pub draw_calls: u32,
    pub static_shadow_cached: bool,
}

pub struct FrameOutput {
    pub width: u32,
    pub height: u32,
    /// Straight RGBA8 pixels top-to-bottom (`width * height * 4` bytes).
    pub rgba: Arc<[u8]>,
    pub gpu_ms: f32,
    pub readback_ms: f32,
    pub draw_calls: u32,
    pub static_shadow_cached: bool,
}
