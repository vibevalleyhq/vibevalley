//! CPU camera projection, WebGLRenderer render-list sorting, and Metal GPU uniform packing.
//!
//! Arithmetic avoids `.mul_add()` so FMA contraction never diverges from separate IEEE-754 `f64`
//! multiply and add operations.

use std::cmp::Ordering;

use crate::geo3d::scene_graph::{
    Dolly3DDrawData, Dolly3DFrameHeader, Dolly3DLightData, DrawKind, LightKind, Mat4, MaterialBlending, MaterialKind, MaterialSide, mat4_apply_vec4,
    mat4_determinant, mat4_invert, mat4_multiply, vec3_cross, vec3_dot,
};

pub const SHADOW_MAP_SIZE: usize = 2048;

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Float4(pub [f32; 4]);

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Float4x4(pub [Float4; 4]);

impl Float4x4 {
    #[inline(always)]
    pub fn identity() -> Self {
        Self([
            Float4([1.0, 0.0, 0.0, 0.0]),
            Float4([0.0, 1.0, 0.0, 0.0]),
            Float4([0.0, 0.0, 1.0, 0.0]),
            Float4([0.0, 0.0, 0.0, 1.0]),
        ])
    }

    #[inline(always)]
    pub fn from_mat4(m: &Mat4) -> Self {
        Self([
            Float4([m[0][0] as f32, m[0][1] as f32, m[0][2] as f32, m[0][3] as f32]),
            Float4([m[1][0] as f32, m[1][1] as f32, m[1][2] as f32, m[1][3] as f32]),
            Float4([m[2][0] as f32, m[2][1] as f32, m[2][2] as f32, m[2][3] as f32]),
            Float4([m[3][0] as f32, m[3][1] as f32, m[3][2] as f32, m[3][3] as f32]),
        ])
    }
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct FrameU {
    pub view: Float4x4,
    pub proj: Float4x4,
    pub lights: Float4,
    pub env: Float4,
    pub time: Float4,
    pub shadow_matrix: Float4x4,
    pub shadow_params: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct LightU {
    pub color: Float4,
    pub vec: Float4,
    pub params: Float4,
    pub ground: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct DrawU {
    pub model: Float4x4,
    pub model_view: Float4x4,
    pub normal_matrix: Float4x4,
    pub flags: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct MaterialU {
    pub color: Float4,
    pub pbr: Float4,
    pub sheen: Float4,
    pub extra: Float4,
    pub features: Float4,
    pub emissive: Float4,
    pub maps: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct ShadowDrawU {
    pub light_view_proj: Float4x4,
    pub model: Float4x4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct SkyU {
    pub top: Float4,
    pub mid: Float4,
    pub bottom: Float4,
    pub glow_dir: Float4,
    pub glow_color: Float4,
    pub params: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct DustU {
    pub color: Float4,
    pub params: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct OutputGradeU {
    pub output: Float4,
    pub a: Float4,
    pub tint: Float4,
    pub fade: Float4,
    pub b: Float4,
}

#[repr(C, align(16))]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct BloomBlurU {
    pub dir_size: Float4,
    pub radius: Float4,
    pub c0: Float4,
    pub c1: Float4,
    pub c2: Float4,
}

#[repr(C)]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct BloomMip {
    pub width: usize,
    pub height: usize,
    pub h_blur: BloomBlurU,
    pub v_blur: BloomBlurU,
}

#[repr(C)]
#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct BloomPlan {
    pub active: bool,
    pub high_pass: Float4,
    pub composite: Float4,
    pub mips: [BloomMip; 5],
}

fn compute_bloom_plan(width: i64, height: i64, strength: f32, radius: f32, threshold: f32) -> BloomPlan {
    let mut plan = BloomPlan {
        active: strength > 0.0,
        high_pass: Float4([threshold, 0.01, 0.0, 0.0]),
        composite: Float4([strength, radius, 0.0, 0.0]),
        mips: [BloomMip::default(); 5],
    };
    if !plan.active {
        return plan;
    }
    const RADII: [usize; 5] = [3, 5, 7, 9, 11];
    let mut rx = ((width.max(1) as f64) / 2.0).round() as usize;
    let mut ry = ((height.max(1) as f64) / 2.0).round() as usize;
    for (i, &rad) in RADII.iter().enumerate() {
        let mut w = [0.0f32; 12];
        let r = rad as f64;
        for (k, slot) in w.iter_mut().enumerate().take(rad) {
            let x = k as f64;
            *slot = (0.39894 * (-0.5 * x * x / (r * r)).exp() / r) as f32;
        }
        let inv_w = 1.0 / (rx as f32);
        let inv_h = 1.0 / (ry as f32);
        let radius_v = Float4([rad as f32, 0.0, 0.0, 0.0]);
        let c0 = Float4([w[0], w[1], w[2], w[3]]);
        let c1 = Float4([w[4], w[5], w[6], w[7]]);
        let c2 = Float4([w[8], w[9], w[10], w[11]]);
        plan.mips[i] = BloomMip {
            width: rx,
            height: ry,
            h_blur: BloomBlurU {
                dir_size: Float4([1.0, 0.0, inv_w, inv_h]),
                radius: radius_v,
                c0,
                c1,
                c2,
            },
            v_blur: BloomBlurU {
                dir_size: Float4([0.0, 1.0, inv_w, inv_h]),
                radius: radius_v,
                c0,
                c1,
                c2,
            },
        };
        rx = ((rx as f64) / 2.0).round() as usize;
        ry = ((ry as f64) / 2.0).round() as usize;
    }
    plan
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Program3D {
    MeshPhysical = 0,
    MeshPhysicalPBR = 1,
    MeshBasic = 2,
    MeshShadowCatcher = 3,
    InstancedPhysical = 4,
    InstancedBasic = 5,
    Sprite = 6,
    Sky = 7,
    Dust = 8,
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Blend3D {
    None = 0,
    Normal = 1,
    Additive = 2,
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum CullMode3D {
    None = 0,
    Back = 1,
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum FrontFacing3D {
    Clockwise = 0,
    CounterClockwise = 1,
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum Primitive3D {
    Triangle = 0,
    Point = 1,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct ShadowDrawItem {
    pub uniform: ShadowDrawU,
    pub geometry_id: i64,
    pub instances_id: i64,
    pub instanced: bool,
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct RenderDrawItem {
    pub draw_u: DrawU,
    pub draw_kind: u8,
    pub program: u8,
    pub blend: u8,
    pub depth_test: bool,
    pub depth_write: bool,
    pub cull_mode: u8,
    pub front_facing: u8,
    pub primitive: u8,
    pub geometry_id: i64,
    pub instances_id: i64,
    pub payload_index: usize,
    pub map_id: i64,
    pub normal_map_id: i64,
    pub roughness_map_id: i64,
    pub metalness_map_id: i64,
    pub emissive_map_id: i64,
}

#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct MeshMeta {
    pub found: bool,
    pub center: [f64; 3],
}

#[repr(C)]
#[derive(Clone, Copy, Debug, Default)]
pub struct InstanceMeta {
    pub found: bool,
    pub has_colors: bool,
}

pub trait ResourceQuery {
    fn mesh_meta(&self, geometry_id: i64) -> MeshMeta;
    fn instance_meta(&self, instances_id: i64) -> InstanceMeta;
    fn has_texture(&self, texture_id: i64, linear: bool) -> bool;
}

/// `PerspectiveCamera.updateProjectionMatrix` (zoom 1, no view offset): `Matrix4.makePerspective`.
pub fn perspective(fov: f64, aspect: f64, near: f64, far: f64) -> Mat4 {
    let top = near * (std::f64::consts::PI / 180.0 * 0.5 * fov).tan();
    let height = 2.0 * top;
    let width = aspect * height;
    let left = -0.5 * width;
    let right = left + width;
    let bottom = top - height;
    let x = 2.0 * near / (right - left);
    let y = 2.0 * near / (top - bottom);
    let a = (right + left) / (right - left);
    let b = (top + bottom) / (top - bottom);
    let c = -(far + near) / (far - near);
    let d = -2.0 * far * near / (far - near);
    [[x, 0.0, 0.0, 0.0], [0.0, y, 0.0, 0.0], [a, b, c, -1.0], [0.0, 0.0, d, 0.0]]
}

/// Projection with depth mapped from GL's `-1...1` to Metal's `0...1`.
pub fn proj_metal(proj_gl: &Mat4) -> Mat4 {
    let map: Mat4 = [[1.0, 0.0, 0.0, 0.0], [0.0, 1.0, 0.0, 0.0], [0.0, 0.0, 0.5, 0.0], [0.0, 0.0, 0.5, 1.0]];
    mat4_multiply(&map, proj_gl)
}

#[inline(always)]
fn vec3_normalize(v: [f64; 3]) -> [f64; 3] {
    let len = (v[0] * v[0] + v[1] * v[1] + v[2] * v[2]).sqrt();
    [v[0] / len, v[1] / len, v[2] / len]
}

#[inline(always)]
fn mat4_from_rows(r0: [f64; 4], r1: [f64; 4], r2: [f64; 4], r3: [f64; 4]) -> Mat4 {
    [
        [r0[0], r1[0], r2[0], r3[0]],
        [r0[1], r1[1], r2[1], r3[1]],
        [r0[2], r1[2], r2[2], r3[2]],
        [r0[3], r1[3], r2[3], r3[3]],
    ]
}

pub fn directional_light_matrix(light: &Dolly3DLightData) -> Float4x4 {
    let raw = light.position;
    let len = (raw[0] * raw[0] + raw[1] * raw[1] + raw[2] * raw[2]).sqrt();
    let dir = if len > 1e-6 {
        [raw[0] / len, raw[1] / len, raw[2] / len]
    } else {
        [0.0, 1.0, 0.0]
    };
    let near = light.shadow_near.max(0.01);
    let far = light.shadow_far.max(near + 0.1);
    let extent = light.shadow_extent.max(0.1);
    let mid = (near + far) * 0.5;
    let eye = [dir[0] * mid, dir[1] * mid, dir[2] * mid];
    let up = if dir[1].abs() > 0.99 { [0.0, 0.0, 1.0] } else { [0.0, 1.0, 0.0] };
    let x = vec3_normalize(vec3_cross(up, dir));
    let y = vec3_cross(dir, x);
    let view = mat4_from_rows(
        [x[0], x[1], x[2], -vec3_dot(x, eye)],
        [y[0], y[1], y[2], -vec3_dot(y, eye)],
        [dir[0], dir[1], dir[2], -vec3_dot(dir, eye)],
        [0.0, 0.0, 0.0, 1.0],
    );
    let inv_e = 1.0 / extent;
    let inv_range = 1.0 / (far - near);
    let proj = mat4_from_rows(
        [inv_e, 0.0, 0.0, 0.0],
        [0.0, inv_e, 0.0, 0.0],
        [0.0, 0.0, -inv_range, -near * inv_range],
        [0.0, 0.0, 0.0, 1.0],
    );
    Float4x4::from_mat4(&mat4_multiply(&proj, &view))
}

#[inline(always)]
fn normal_matrix_from_model_view(mv: &Mat4) -> Float4x4 {
    let c0 = [mv[0][0], mv[0][1], mv[0][2]];
    let c1 = [mv[1][0], mv[1][1], mv[1][2]];
    let c2 = [mv[2][0], mv[2][1], mv[2][2]];
    let cof0 = vec3_cross(c1, c2);
    let cof1 = vec3_cross(c2, c0);
    let cof2 = vec3_cross(c0, c1);
    let det = vec3_dot(c0, cof0);
    let inv = 1.0 / det;
    let n0 = [cof0[0] * inv, cof0[1] * inv, cof0[2] * inv];
    let n1 = [cof1[0] * inv, cof1[1] * inv, cof1[2] * inv];
    let n2 = [cof2[0] * inv, cof2[1] * inv, cof2[2] * inv];
    Float4x4([
        Float4([n0[0] as f32, n0[1] as f32, n0[2] as f32, 0.0]),
        Float4([n1[0] as f32, n1[1] as f32, n1[2] as f32, 0.0]),
        Float4([n2[0] as f32, n2[1] as f32, n2[2] as f32, 0.0]),
        Float4([0.0, 0.0, 0.0, 1.0]),
    ])
}

#[inline(always)]
fn cmp_f64(a: f64, b: f64) -> Ordering {
    if a < b {
        Ordering::Less
    } else if a > b {
        Ordering::Greater
    } else {
        Ordering::Equal
    }
}

struct SortItem {
    draw_idx: usize,
    z: f64,
}

#[derive(Clone, Copy, Debug, Default)]
pub struct ShadowInput {
    pub active: bool,
    pub light_index: isize,
    pub matrix: Float4x4,
    pub bias: f32,
    pub step: f32,
}

#[derive(Default)]
pub struct RenderList {
    pub frame_u: FrameU,
    pub lights_u: Vec<LightU>,
    pub output_grade_u: OutputGradeU,
    pub bloom: BloomPlan,
    pub has_environment: bool,
    pub environment: f64,
    pub environment_preset: u8,
    pub environment_intensity: f32,
    pub aberration: f32,
    pub is_transparent: bool,
    pub shadow_active: bool,
    pub shadow_light_index: isize,
    pub shadow_bias: f32,
    pub shadow_step: f32,
    pub shadow_draws: Vec<ShadowDrawItem>,
    pub draws: Vec<RenderDrawItem>,
    pub materials_u: Vec<MaterialU>,
    pub skies_u: Vec<SkyU>,
    pub dusts_u: Vec<DustU>,
    opaque: Vec<SortItem>,
    transparent: Vec<SortItem>,
}

impl RenderList {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn prepare_scene(&mut self, graph: &mut crate::geo3d::scene_graph::SceneGraph, scene_id: i64, width: i64, height: i64, resources: &dyn ResourceQuery) {
        graph.walk_frame(scene_id, width, height);
        self.prepare_frame(&graph.frame_header, &graph.frame_draws, &graph.frame_lights, resources);
    }

    pub fn prepare_frame(&mut self, header: &Dolly3DFrameHeader, draws: &[Dolly3DDrawData], lights: &[Dolly3DLightData], resources: &dyn ResourceQuery) {
        self.has_environment = header.has_environment;
        self.environment = header.environment;
        self.environment_preset = header.environment_preset;
        self.environment_intensity = header.environment_intensity;
        self.aberration = header.aberration;
        self.is_transparent = header.transparent;
        self.bloom = compute_bloom_plan(header.width, header.height, header.bloom_strength, header.bloom_radius, header.bloom_threshold);
        let w = header.width.max(1) as f64;
        let h = header.height.max(1) as f64;
        let aspect = w / h;
        let cam_view = mat4_invert(&header.camera_world);
        let cam_proj_gl = perspective(header.fov, aspect, header.near, header.far);

        self.shadow_draws.clear();
        let mut shadow = ShadowInput::default();
        if let Some((light_idx, light)) = lights.iter().enumerate().find(|(_, l)| l.kind == LightKind::Directional as u8 && l.cast_shadow) {
            let light_matrix = directional_light_matrix(light);
            for d in draws {
                let is_shadow_catcher = d.material.kind == MaterialKind::Shadow as u8 || d.material.shadow_catcher;
                if d.kind != DrawKind::Mesh as u8 || !d.cast_shadow || is_shadow_catcher {
                    continue;
                }
                if !resources.mesh_meta(d.geometry).found {
                    continue;
                }
                let instanced = d.instances != 0;
                if instanced && !resources.instance_meta(d.instances).found {
                    continue;
                }
                self.shadow_draws.push(ShadowDrawItem {
                    uniform: ShadowDrawU {
                        light_view_proj: light_matrix,
                        model: Float4x4::from_mat4(&d.world),
                    },
                    geometry_id: d.geometry,
                    instances_id: d.instances,
                    instanced,
                });
            }
            shadow = ShadowInput {
                active: true,
                light_index: light_idx as isize,
                matrix: light_matrix,
                bias: light.shadow_bias as f32,
                step: (light.shadow_radius as f32) / (SHADOW_MAP_SIZE as f32),
            };
        }
        self.shadow_active = shadow.active;
        self.shadow_light_index = shadow.light_index;
        self.shadow_bias = shadow.bias;
        self.shadow_step = shadow.step;

        self.output_grade_u = OutputGradeU {
            output: Float4([if header.neutral_tone_mapping { 1.0 } else { 0.0 }, header.exposure, 0.0, 0.0]),
            a: Float4([header.aberration, header.vignette, header.grain, header.fade]),
            tint: Float4([header.tint[0], header.tint[1], header.tint[2], 0.0]),
            fade: Float4([header.fade_color[0], header.fade_color[1], header.fade_color[2], 0.0]),
            b: Float4([aspect as f32, header.time, 0.0, 0.0]),
        };

        self.prepare_encode(
            &cam_view,
            &cam_proj_gl,
            draws,
            lights,
            header.has_environment,
            header.environment_intensity,
            header.time,
            &shadow,
            resources,
        );
    }

    #[allow(clippy::too_many_arguments)]
    pub fn prepare_encode(
        &mut self,
        camera_view: &Mat4,
        camera_proj_gl: &Mat4,
        draws: &[Dolly3DDrawData],
        lights: &[Dolly3DLightData],
        has_env: bool,
        env_intensity: f32,
        time: f32,
        shadow: &ShadowInput,
        resources: &dyn ResourceQuery,
    ) {
        self.opaque.clear();
        self.transparent.clear();
        self.lights_u.clear();
        self.draws.clear();
        self.materials_u.clear();
        self.skies_u.clear();
        self.dusts_u.clear();

        let proj_screen = mat4_multiply(camera_proj_gl, camera_view);
        self.opaque.reserve(draws.len());

        for (idx, d) in draws.iter().enumerate() {
            let kind = DrawKind::from_u8(d.kind).unwrap_or(DrawKind::Mesh);
            let at = match kind {
                DrawKind::Sprite => [0.0, 0.0, 0.0],
                DrawKind::Sky => [0.0, 0.0, 0.0],
                DrawKind::Mesh | DrawKind::Dust => {
                    let meta = resources.mesh_meta(d.geometry);
                    if !meta.found {
                        continue;
                    }
                    meta.center
                }
            };
            let world_at = mat4_apply_vec4(&d.world, [at[0], at[1], at[2], 1.0]);
            let p = mat4_apply_vec4(&proj_screen, world_at);
            let item = SortItem { draw_idx: idx, z: p[2] };
            let is_shadow_catcher = d.material.kind == MaterialKind::Shadow as u8 || d.material.shadow_catcher;
            if d.material.transparent || is_shadow_catcher {
                self.transparent.push(item);
            } else {
                self.opaque.push(item);
            }
        }

        self.opaque.sort_by(|a, b| {
            let da = &draws[a.draw_idx];
            let db = &draws[b.draw_idx];
            cmp_f64(da.group_order, db.group_order)
                .then_with(|| cmp_f64(da.render_order, db.render_order))
                .then_with(|| da.material.id.cmp(&db.material.id))
                .then_with(|| cmp_f64(a.z, b.z))
                .then_with(|| da.id.cmp(&db.id))
        });

        self.transparent.sort_by(|a, b| {
            let da = &draws[a.draw_idx];
            let db = &draws[b.draw_idx];
            cmp_f64(da.group_order, db.group_order)
                .then_with(|| cmp_f64(da.render_order, db.render_order))
                .then_with(|| cmp_f64(b.z, a.z))
                .then_with(|| da.id.cmp(&db.id))
        });

        let v3 = [
            [camera_view[0][0], camera_view[0][1], camera_view[0][2]],
            [camera_view[1][0], camera_view[1][1], camera_view[1][2]],
            [camera_view[2][0], camera_view[2][1], camera_view[2][2]],
        ];
        self.lights_u.reserve(lights.len().max(1));
        for l in lights {
            let kind = LightKind::from_u8(l.kind).unwrap_or(LightKind::Directional);
            let vec = match kind {
                LightKind::Hemisphere | LightKind::Directional => {
                    let lp = l.position;
                    let tx = v3[0][0] * lp[0] + v3[1][0] * lp[1] + v3[2][0] * lp[2];
                    let ty = v3[0][1] * lp[0] + v3[1][1] * lp[1] + v3[2][1] * lp[2];
                    let tz = v3[0][2] * lp[0] + v3[1][2] * lp[1] + v3[2][2] * lp[2];
                    vec3_normalize([tx, ty, tz])
                }
                LightKind::Point => {
                    let p = mat4_apply_vec4(camera_view, [l.position[0], l.position[1], l.position[2], 1.0]);
                    [p[0], p[1], p[2]]
                }
            };
            self.lights_u.push(LightU {
                color: Float4([l.color[0] as f32, l.color[1] as f32, l.color[2] as f32, l.kind as f32]),
                vec: Float4([vec[0] as f32, vec[1] as f32, vec[2] as f32, 0.0]),
                params: Float4([l.distance as f32, l.decay as f32, 0.0, 0.0]),
                ground: Float4([l.ground[0] as f32, l.ground[1] as f32, l.ground[2] as f32, 0.0]),
            });
        }
        if self.lights_u.is_empty() {
            self.lights_u.push(LightU::default());
        }

        let cam_proj_metal = proj_metal(camera_proj_gl);
        self.frame_u = FrameU {
            view: Float4x4::from_mat4(camera_view),
            proj: Float4x4::from_mat4(&cam_proj_metal),
            lights: Float4([lights.len() as f32, if shadow.active { shadow.light_index as f32 } else { -1.0 }, 0.0, 0.0]),
            env: Float4([if has_env { 1.0 } else { 0.0 }, env_intensity, 0.0, 0.0]),
            time: Float4([time, 0.0, 0.0, 0.0]),
            shadow_matrix: if shadow.active { shadow.matrix } else { Float4x4::identity() },
            shadow_params: if shadow.active {
                Float4([1.0, shadow.bias, shadow.step, 0.0])
            } else {
                Float4([0.0, 0.0, 0.0, 0.0])
            },
        };

        self.draws.reserve(self.opaque.len() + self.transparent.len() * 2);
        for i in 0..self.opaque.len() {
            let d = &draws[self.opaque[i].draw_idx];
            let side = MaterialSide::from_i64(d.material.side as i64).unwrap_or(MaterialSide::Front);
            self.emit_draw(d, side, camera_view, shadow.active, resources);
        }
        for i in 0..self.transparent.len() {
            let d = &draws[self.transparent[i].draw_idx];
            let side = MaterialSide::from_i64(d.material.side as i64).unwrap_or(MaterialSide::Front);
            if side == MaterialSide::Double && d.kind == DrawKind::Mesh as u8 {
                self.emit_draw(d, MaterialSide::Back, camera_view, shadow.active, resources);
                self.emit_draw(d, MaterialSide::Front, camera_view, shadow.active, resources);
            } else {
                self.emit_draw(d, side, camera_view, shadow.active, resources);
            }
        }
    }

    fn emit_draw(&mut self, d: &Dolly3DDrawData, side: MaterialSide, camera_view: &Mat4, has_shadow: bool, resources: &dyn ResourceQuery) {
        let m = &d.material;
        let kind = DrawKind::from_u8(d.kind).unwrap_or(DrawKind::Mesh);
        let inst_meta = if d.instances != 0 {
            let meta = resources.instance_meta(d.instances);
            if !meta.found {
                return;
            }
            Some(meta)
        } else {
            None
        };
        let is_shadow_catcher = m.kind == MaterialKind::Shadow as u8 || m.shadow_catcher;
        let blend = if is_shadow_catcher {
            Blend3D::Normal
        } else if !m.transparent && m.blending == MaterialBlending::Normal as u8 {
            Blend3D::None
        } else if m.blending == MaterialBlending::Additive as u8 {
            Blend3D::Additive
        } else {
            Blend3D::Normal
        };
        let program = match kind {
            DrawKind::Mesh => {
                if inst_meta.is_some() {
                    if m.kind == MaterialKind::Physical as u8 {
                        Program3D::InstancedPhysical
                    } else {
                        Program3D::InstancedBasic
                    }
                } else if is_shadow_catcher {
                    Program3D::MeshShadowCatcher
                } else if m.kind == MaterialKind::Physical as u8 {
                    let em_x = m.emissive[0] * m.emissive_intensity;
                    let em_y = m.emissive[1] * m.emissive_intensity;
                    let em_z = m.emissive[2] * m.emissive_intensity;
                    let needs_pbr = m.map != 0
                        || m.normal_map != 0
                        || m.roughness_map != 0
                        || m.metalness_map != 0
                        || m.emissive_map != 0
                        || em_x != 0.0
                        || em_y != 0.0
                        || em_z != 0.0
                        || (has_shadow && d.receive_shadow);
                    if needs_pbr { Program3D::MeshPhysicalPBR } else { Program3D::MeshPhysical }
                } else {
                    Program3D::MeshBasic
                }
            }
            DrawKind::Sprite | DrawKind::Sky | DrawKind::Dust => {
                if kind == DrawKind::Sprite {
                    Program3D::Sprite
                } else if kind == DrawKind::Sky {
                    Program3D::Sky
                } else {
                    Program3D::Dust
                }
            }
        };

        let mut flip = side == MaterialSide::Back;
        if kind == DrawKind::Mesh && mat4_determinant(&d.world) < 0.0 {
            flip = !flip;
        }
        let cull_mode = if side == MaterialSide::Double || kind == DrawKind::Sprite || kind == DrawKind::Dust {
            CullMode3D::None
        } else {
            CullMode3D::Back
        };
        let front_facing = if flip { FrontFacing3D::Clockwise } else { FrontFacing3D::CounterClockwise };
        let mv = mat4_multiply(camera_view, &d.world);
        let draw_u = DrawU {
            model: Float4x4::from_mat4(&d.world),
            model_view: Float4x4::from_mat4(&mv),
            normal_matrix: normal_matrix_from_model_view(&mv),
            flags: Float4([
                if side == MaterialSide::Back { 1.0 } else { 0.0 },
                if side == MaterialSide::Double { 1.0 } else { 0.0 },
                if d.receive_shadow { 1.0 } else { 0.0 },
                if inst_meta.is_some_and(|i| i.has_colors) { 1.0 } else { 0.0 },
            ]),
        };

        let payload_index = match kind {
            DrawKind::Sky => {
                let idx = self.skies_u.len();
                let s = &d.sky;
                self.skies_u.push(SkyU {
                    top: Float4([s.top[0], s.top[1], s.top[2], 0.0]),
                    mid: Float4([s.mid[0], s.mid[1], s.mid[2], 0.0]),
                    bottom: Float4([s.bottom[0], s.bottom[1], s.bottom[2], 0.0]),
                    glow_dir: Float4([s.glow_direction[0], s.glow_direction[1], s.glow_direction[2], 0.0]),
                    glow_color: Float4([s.glow_color[0], s.glow_color[1], s.glow_color[2], 0.0]),
                    params: Float4([s.glow, s.stars, 0.0, 0.0]),
                });
                idx
            }
            DrawKind::Dust => {
                let idx = self.dusts_u.len();
                self.dusts_u.push(DustU {
                    color: Float4([d.dust.color[0], d.dust.color[1], d.dust.color[2], d.dust.alpha]),
                    params: Float4([d.dust.pixel_ratio, 0.0, 0.0, 0.0]),
                });
                idx
            }
            DrawKind::Mesh | DrawKind::Sprite => {
                let idx = self.materials_u.len();
                let has_map = m.map != 0 && resources.has_texture(m.map, false);
                let has_normal = m.normal_map != 0 && resources.has_texture(m.normal_map, true);
                let has_roughness = m.roughness_map != 0 && resources.has_texture(m.roughness_map, true);
                let has_metalness = m.metalness_map != 0 && resources.has_texture(m.metalness_map, true);
                let has_emissive_map = m.emissive_map != 0 && resources.has_texture(m.emissive_map, false);
                let em = [
                    m.emissive[0] * m.emissive_intensity,
                    m.emissive[1] * m.emissive_intensity,
                    m.emissive[2] * m.emissive_intensity,
                ];
                let has_emissive = em[0] != 0.0 || em[1] != 0.0 || em[2] != 0.0;
                self.materials_u.push(MaterialU {
                    color: Float4([m.color[0], m.color[1], m.color[2], m.opacity]),
                    pbr: Float4([m.roughness, m.metalness, m.clearcoat, m.clearcoat_roughness]),
                    sheen: Float4([
                        m.sheen_color[0] * m.sheen,
                        m.sheen_color[1] * m.sheen,
                        m.sheen_color[2] * m.sheen,
                        m.sheen_roughness,
                    ]),
                    extra: Float4([
                        m.anisotropy,
                        m.alpha_test,
                        if has_map { 1.0 } else { 0.0 },
                        if blend == Blend3D::None && !m.transparent { 1.0 } else { 0.0 },
                    ]),
                    features: Float4([
                        if m.clearcoat > 0.0 { 1.0 } else { 0.0 },
                        if m.sheen > 0.0 { 1.0 } else { 0.0 },
                        if m.anisotropy > 0.0 { 1.0 } else { 0.0 },
                        0.0,
                    ]),
                    emissive: Float4([em[0], em[1], em[2], if has_emissive { 1.0 } else { 0.0 }]),
                    maps: Float4([
                        if has_normal { 1.0 } else { 0.0 },
                        if has_roughness { 1.0 } else { 0.0 },
                        if has_metalness { 1.0 } else { 0.0 },
                        if has_emissive_map { 1.0 } else { 0.0 },
                    ]),
                });
                idx
            }
        };

        self.draws.push(RenderDrawItem {
            draw_u,
            draw_kind: d.kind,
            program: program as u8,
            blend: blend as u8,
            depth_test: m.depth_test,
            depth_write: if is_shadow_catcher { false } else { m.depth_write },
            cull_mode: cull_mode as u8,
            front_facing: front_facing as u8,
            primitive: if kind == DrawKind::Dust {
                Primitive3D::Point as u8
            } else {
                Primitive3D::Triangle as u8
            },
            geometry_id: d.geometry,
            instances_id: d.instances,
            payload_index,
            map_id: m.map,
            normal_map_id: m.normal_map,
            roughness_map_id: m.roughness_map,
            metalness_map_id: m.metalness_map,
            emissive_map_id: m.emissive_map,
        });
    }
}
