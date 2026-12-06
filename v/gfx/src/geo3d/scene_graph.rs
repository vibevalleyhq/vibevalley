//! Exact IEEE-754 Rust port of `Sources/DollyGraphics/3D/SceneGraph.swift` and `Frame.swift` types.
//!
//! Arithmetic avoids `.mul_add()` so FMA contraction never diverges from separate IEEE-754 `f64`
//! multiply and add operations.

use std::collections::HashMap;

use crate::geo3d::protocol::{NodeKind3D, Op3D, field};

pub const OPS_CAPACITY: usize = 8192;
pub const OUT_CAPACITY: usize = 16;

/// Column-major 4x4 matrix (`m[col][row]`), matching `simd_double4x4` and Three.js `Matrix4`.
pub type Mat4 = [[f64; 4]; 4];

pub const MAT4_IDENTITY: Mat4 = [[1.0, 0.0, 0.0, 0.0], [0.0, 1.0, 0.0, 0.0], [0.0, 0.0, 1.0, 0.0], [0.0, 0.0, 0.0, 1.0]];

pub const MAT4_ZERO: Mat4 = [[0.0; 4]; 4];

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum MaterialKind {
    Physical = 0,
    #[default]
    Basic = 1,
    Sprite = 2,
    Shadow = 3,
}

impl MaterialKind {
    #[inline]
    pub const fn from_i64(raw: i64) -> Option<Self> {
        match raw {
            0 => Some(Self::Physical),
            1 => Some(Self::Basic),
            2 => Some(Self::Sprite),
            3 => Some(Self::Shadow),
            _ => None,
        }
    }
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum MaterialSide {
    #[default]
    Front = 0,
    Back = 1,
    Double = 2,
}

impl MaterialSide {
    #[inline]
    pub const fn from_i64(raw: i64) -> Option<Self> {
        match raw {
            0 => Some(Self::Front),
            1 => Some(Self::Back),
            2 => Some(Self::Double),
            _ => None,
        }
    }
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum MaterialBlending {
    #[default]
    Normal = 0,
    Additive = 1,
}

impl MaterialBlending {
    #[inline]
    pub const fn from_i64(raw: i64) -> Option<Self> {
        match raw {
            0 => Some(Self::Normal),
            1 => Some(Self::Additive),
            _ => None,
        }
    }
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum DrawKind {
    #[default]
    Mesh = 0,
    Sprite = 1,
    Sky = 2,
    Dust = 3,
}

impl DrawKind {
    #[inline]
    pub const fn from_u8(raw: u8) -> Option<Self> {
        match raw {
            0 => Some(Self::Mesh),
            1 => Some(Self::Sprite),
            2 => Some(Self::Sky),
            3 => Some(Self::Dust),
            _ => None,
        }
    }
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum LightKind {
    Hemisphere = 0,
    #[default]
    Directional = 1,
    Point = 2,
}

impl LightKind {
    #[inline]
    pub const fn from_u8(raw: u8) -> Option<Self> {
        match raw {
            0 => Some(Self::Hemisphere),
            1 => Some(Self::Directional),
            2 => Some(Self::Point),
            _ => None,
        }
    }
}

#[repr(u8)]
#[derive(Clone, Copy, Debug, Default, PartialEq, Eq)]
pub enum EnvironmentPreset {
    #[default]
    Room = 0,
    Studio = 1,
    Obsidian = 2,
    Sunset = 3,
}

impl EnvironmentPreset {
    #[inline]
    pub const fn from_i64(raw: i64) -> Option<Self> {
        match raw {
            0 => Some(Self::Room),
            1 => Some(Self::Studio),
            2 => Some(Self::Obsidian),
            3 => Some(Self::Sunset),
            _ => None,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DMaterialData {
    pub id: i64,
    pub kind: u8,
    pub transparent: bool,
    pub side: u8,
    pub blending: u8,
    pub depth_write: bool,
    pub depth_test: bool,
    pub shadow_catcher: bool,
    pub color: [f32; 3],
    pub opacity: f32,
    pub alpha_test: f32,
    pub map: i64,
    pub normal_map: i64,
    pub roughness_map: i64,
    pub metalness_map: i64,
    pub emissive_map: i64,
    pub emissive: [f32; 3],
    pub emissive_intensity: f32,
    pub roughness: f32,
    pub metalness: f32,
    pub clearcoat: f32,
    pub clearcoat_roughness: f32,
    pub sheen: f32,
    pub sheen_color: [f32; 3],
    pub sheen_roughness: f32,
    pub anisotropy: f32,
}

impl Default for Dolly3DMaterialData {
    fn default() -> Self {
        Self {
            id: 0,
            kind: MaterialKind::Basic as u8,
            transparent: false,
            side: MaterialSide::Front as u8,
            blending: MaterialBlending::Normal as u8,
            depth_write: true,
            depth_test: true,
            shadow_catcher: false,
            color: [1.0, 1.0, 1.0],
            opacity: 1.0,
            alpha_test: 0.0,
            map: 0,
            normal_map: 0,
            roughness_map: 0,
            metalness_map: 0,
            emissive_map: 0,
            emissive: [0.0, 0.0, 0.0],
            emissive_intensity: 1.0,
            roughness: 1.0,
            metalness: 0.0,
            clearcoat: 0.0,
            clearcoat_roughness: 0.0,
            sheen: 0.0,
            sheen_color: [0.0, 0.0, 0.0],
            sheen_roughness: 1.0,
            anisotropy: 0.0,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DSkyData {
    pub top: [f32; 3],
    pub mid: [f32; 3],
    pub bottom: [f32; 3],
    pub glow_direction: [f32; 3],
    pub glow_color: [f32; 3],
    pub glow: f32,
    pub stars: f32,
}

impl Default for Dolly3DSkyData {
    fn default() -> Self {
        Self {
            top: [0.0, 0.0, 0.0],
            mid: [0.0, 0.0, 0.0],
            bottom: [0.0, 0.0, 0.0],
            glow_direction: [0.0, 0.0, -1.0],
            glow_color: [0.0, 0.0, 0.0],
            glow: 0.0,
            stars: 0.0,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DDustData {
    pub color: [f32; 3],
    pub alpha: f32,
    pub pixel_ratio: f32,
}

impl Default for Dolly3DDustData {
    fn default() -> Self {
        Self {
            color: [1.0, 1.0, 1.0],
            alpha: 0.0,
            pixel_ratio: 1.0,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DDrawData {
    pub kind: u8,
    pub cast_shadow: bool,
    pub receive_shadow: bool,
    pub geometry: i64,
    pub instances: i64,
    pub id: i64,
    pub render_order: f64,
    pub group_order: f64,
    pub world: Mat4,
    pub material: Dolly3DMaterialData,
    pub sky: Dolly3DSkyData,
    pub dust: Dolly3DDustData,
}

impl Default for Dolly3DDrawData {
    fn default() -> Self {
        Self {
            kind: DrawKind::Mesh as u8,
            cast_shadow: false,
            receive_shadow: false,
            geometry: 0,
            instances: 0,
            id: 0,
            render_order: 0.0,
            group_order: 0.0,
            world: MAT4_IDENTITY,
            material: Dolly3DMaterialData::default(),
            sky: Dolly3DSkyData::default(),
            dust: Dolly3DDustData::default(),
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DLightData {
    pub kind: u8,
    pub cast_shadow: bool,
    pub color: [f64; 3],
    pub ground: [f64; 3],
    pub position: [f64; 3],
    pub distance: f64,
    pub decay: f64,
    pub shadow_extent: f64,
    pub shadow_near: f64,
    pub shadow_far: f64,
    pub shadow_bias: f64,
    pub shadow_radius: f64,
}

impl Default for Dolly3DLightData {
    fn default() -> Self {
        Self {
            kind: LightKind::Directional as u8,
            cast_shadow: false,
            color: [1.0, 1.0, 1.0],
            ground: [0.0, 0.0, 0.0],
            position: [0.0, 1.0, 0.0],
            distance: 0.0,
            decay: 2.0,
            shadow_extent: 10.0,
            shadow_near: 0.5,
            shadow_far: 50.0,
            shadow_bias: 0.0015,
            shadow_radius: 2.0,
        }
    }
}

#[repr(C)]
#[derive(Clone, Copy, Debug)]
pub struct Dolly3DFrameHeader {
    pub width: i64,
    pub height: i64,
    pub camera_world: Mat4,
    pub fov: f64,
    pub near: f64,
    pub far: f64,
    pub has_environment: bool,
    pub environment: f64,
    pub environment_preset: u8,
    pub environment_intensity: f32,
    pub neutral_tone_mapping: bool,
    pub exposure: f32,
    pub bloom_strength: f32,
    pub bloom_radius: f32,
    pub bloom_threshold: f32,
    pub aberration: f32,
    pub vignette: f32,
    pub grain: f32,
    pub fade: f32,
    pub fade_color: [f32; 3],
    pub tint: [f32; 3],
    pub time: f32,
    pub transparent: bool,
}

impl Default for Dolly3DFrameHeader {
    fn default() -> Self {
        Self {
            width: 1,
            height: 1,
            camera_world: MAT4_IDENTITY,
            fov: 50.0,
            near: 0.1,
            far: 2000.0,
            has_environment: false,
            environment: 0.0,
            environment_preset: EnvironmentPreset::Room as u8,
            environment_intensity: 1.0,
            neutral_tone_mapping: true,
            exposure: 1.0,
            bloom_strength: 0.0,
            bloom_radius: 0.0,
            bloom_threshold: 0.0,
            aberration: 0.0,
            vignette: 0.0,
            grain: 0.0,
            fade: 0.0,
            fade_color: [0.0, 0.0, 0.0],
            tint: [1.0, 1.0, 1.0],
            time: 0.0,
            transparent: false,
        }
    }
}

#[derive(Clone, Debug)]
struct Node {
    kind: NodeKind3D,
    parent: i64,
    children: Vec<i64>,
    position: [f64; 3],
    rotation: [f64; 3],
    scale: [f64; 3],
    visible: bool,
    render_order: f64,
    cast_shadow: bool,
    receive_shadow: bool,
    shadow_extent: f64,
    shadow_near: f64,
    shadow_far: f64,
    shadow_bias: f64,
    shadow_radius: f64,
    geometry: i64,
    material: i64,
    instances: i64,
    fields: Vec<f64>,
    sky: Vec<f64>,
    dust: Vec<f64>,
    settings: Vec<f64>,
}

impl Node {
    fn new(kind: NodeKind3D) -> Self {
        Self {
            kind,
            parent: 0,
            children: Vec::new(),
            position: [0.0, 0.0, 0.0],
            rotation: [0.0, 0.0, 0.0],
            scale: [1.0, 1.0, 1.0],
            visible: true,
            render_order: 0.0,
            cast_shadow: false,
            receive_shadow: false,
            shadow_extent: 10.0,
            shadow_near: 0.5,
            shadow_far: 50.0,
            shadow_bias: 0.0015,
            shadow_radius: 2.0,
            geometry: 0,
            material: 0,
            instances: 0,
            fields: if kind == NodeKind3D::Camera {
                vec![50.0, 0.1, 2000.0, 1.0]
            } else {
                Vec::new()
            },
            sky: Vec::new(),
            dust: Vec::new(),
            settings: Vec::new(),
        }
    }
}

const DEFAULT_CAMERA_FIELDS: [f64; 4] = [50.0, 0.1, 2000.0, 1.0];
const DEFAULT_LIGHT_FIELDS: [f64; 9] = [1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 1.0, 0.0, 2.0];
const DEFAULT_SETTINGS_FIELDS: [f64; Op3D::Settings.size() - 2] = [0.0; Op3D::Settings.size() - 2];
const DEFAULT_SKY_FIELDS: [f64; Op3D::Sky.size() - 2] = [0.0; Op3D::Sky.size() - 2];

const BUILT_IN_MATERIAL: Dolly3DMaterialData = Dolly3DMaterialData {
    id: 0,
    kind: MaterialKind::Basic as u8,
    transparent: false,
    side: MaterialSide::Front as u8,
    blending: MaterialBlending::Normal as u8,
    depth_write: false,
    depth_test: true,
    shadow_catcher: false,
    color: [0.0, 0.0, 0.0],
    opacity: 1.0,
    alpha_test: 0.0,
    map: 0,
    normal_map: 0,
    roughness_map: 0,
    metalness_map: 0,
    emissive_map: 0,
    emissive: [0.0, 0.0, 0.0],
    emissive_intensity: 1.0,
    roughness: 0.0,
    metalness: 0.0,
    clearcoat: 0.0,
    clearcoat_roughness: 0.0,
    sheen: 0.0,
    sheen_color: [0.0, 0.0, 0.0],
    sheen_roughness: 0.0,
    anisotropy: 0.0,
};

#[inline(always)]
pub fn safe_int(x: f64) -> Option<i64> {
    if x.is_finite() && x >= -((1_i64 << 52) as f64) && x <= ((1_i64 << 52) as f64) {
        Some(x as i64)
    } else {
        None
    }
}

#[inline(always)]
fn vec3_length_sq(v: [f64; 3]) -> f64 {
    v[0] * v[0] + v[1] * v[1] + v[2] * v[2]
}

#[inline(always)]
fn vec3_normalize_threejs(v: [f64; 3]) -> [f64; 3] {
    let l = vec3_length_sq(v).sqrt();
    let s = 1.0 / if l == 0.0 { 1.0 } else { l };
    [v[0] * s, v[1] * s, v[2] * s]
}

#[inline(always)]
pub fn vec3_cross(a: [f64; 3], b: [f64; 3]) -> [f64; 3] {
    [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]]
}

#[inline(always)]
pub fn vec3_dot(a: [f64; 3], b: [f64; 3]) -> f64 {
    a[0] * b[0] + a[1] * b[1] + a[2] * b[2]
}

#[inline(always)]
fn mul_col(a: &Mat4, bc: &[f64; 4]) -> [f64; 4] {
    let a0 = a[0];
    let a1 = a[1];
    let a2 = a[2];
    let a3 = a[3];
    [
        a0[0] * bc[0] + a1[0] * bc[1] + a2[0] * bc[2] + a3[0] * bc[3],
        a0[1] * bc[0] + a1[1] * bc[1] + a2[1] * bc[2] + a3[1] * bc[3],
        a0[2] * bc[0] + a1[2] * bc[1] + a2[2] * bc[2] + a3[2] * bc[3],
        a0[3] * bc[0] + a1[3] * bc[1] + a2[3] * bc[2] + a3[3] * bc[3],
    ]
}

/// `Matrix4.multiplyMatrices`: keeps exact IEEE-754 left-to-right addition order (no FMA).
#[inline(always)]
pub fn mat4_multiply(a: &Mat4, b: &Mat4) -> Mat4 {
    [mul_col(a, &b[0]), mul_col(a, &b[1]), mul_col(a, &b[2]), mul_col(a, &b[3])]
}

#[inline(always)]
pub fn mat4_apply_vec4(m: &Mat4, v: [f64; 4]) -> [f64; 4] {
    mul_col(m, &v)
}

#[inline(always)]
pub fn mat4_determinant(m: &Mat4) -> f64 {
    let n11 = m[0][0];
    let n21 = m[0][1];
    let n31 = m[0][2];
    let n41 = m[0][3];
    let n12 = m[1][0];
    let n22 = m[1][1];
    let n32 = m[1][2];
    let n42 = m[1][3];
    let n13 = m[2][0];
    let n23 = m[2][1];
    let n33 = m[2][2];
    let n43 = m[2][3];
    let n14 = m[3][0];
    let n24 = m[3][1];
    let n34 = m[3][2];
    let n44 = m[3][3];
    let t11 = n23 * n34 * n42 - n24 * n33 * n42 + n24 * n32 * n43 - n22 * n34 * n43 - n23 * n32 * n44 + n22 * n33 * n44;
    let t12 = n14 * n33 * n42 - n13 * n34 * n42 - n14 * n32 * n43 + n12 * n34 * n43 + n13 * n32 * n44 - n12 * n33 * n44;
    let t13 = n13 * n24 * n42 - n14 * n23 * n42 + n14 * n22 * n43 - n12 * n24 * n43 - n13 * n22 * n44 + n12 * n23 * n44;
    let t14 = n14 * n23 * n32 - n13 * n24 * n32 - n14 * n22 * n33 + n12 * n24 * n33 + n13 * n22 * n34 - n12 * n23 * n34;
    n11 * t11 + n21 * t12 + n31 * t13 + n41 * t14
}

/// `Matrix4.invert`.
pub fn mat4_invert(m: &Mat4) -> Mat4 {
    let n11 = m[0][0];
    let n21 = m[0][1];
    let n31 = m[0][2];
    let n41 = m[0][3];
    let n12 = m[1][0];
    let n22 = m[1][1];
    let n32 = m[1][2];
    let n42 = m[1][3];
    let n13 = m[2][0];
    let n23 = m[2][1];
    let n33 = m[2][2];
    let n43 = m[2][3];
    let n14 = m[3][0];
    let n24 = m[3][1];
    let n34 = m[3][2];
    let n44 = m[3][3];
    let t11 = n23 * n34 * n42 - n24 * n33 * n42 + n24 * n32 * n43 - n22 * n34 * n43 - n23 * n32 * n44 + n22 * n33 * n44;
    let t12 = n14 * n33 * n42 - n13 * n34 * n42 - n14 * n32 * n43 + n12 * n34 * n43 + n13 * n32 * n44 - n12 * n33 * n44;
    let t13 = n13 * n24 * n42 - n14 * n23 * n42 + n14 * n22 * n43 - n12 * n24 * n43 - n13 * n22 * n44 + n12 * n23 * n44;
    let t14 = n14 * n23 * n32 - n13 * n24 * n32 - n14 * n22 * n33 + n12 * n24 * n33 + n13 * n22 * n34 - n12 * n23 * n34;
    let det = n11 * t11 + n21 * t12 + n31 * t13 + n41 * t14;
    if det == 0.0 {
        return MAT4_ZERO;
    }
    let d = 1.0 / det;
    let c0 = [
        t11 * d,
        (n24 * n33 * n41 - n23 * n34 * n41 - n24 * n31 * n43 + n21 * n34 * n43 + n23 * n31 * n44 - n21 * n33 * n44) * d,
        (n22 * n34 * n41 - n24 * n32 * n41 + n24 * n31 * n42 - n21 * n34 * n42 - n22 * n31 * n44 + n21 * n32 * n44) * d,
        (n23 * n32 * n41 - n22 * n33 * n41 - n23 * n31 * n42 + n21 * n33 * n42 + n22 * n31 * n43 - n21 * n32 * n43) * d,
    ];
    let c1 = [
        t12 * d,
        (n13 * n34 * n41 - n14 * n33 * n41 + n14 * n31 * n43 - n11 * n34 * n43 - n13 * n31 * n44 + n11 * n33 * n44) * d,
        (n14 * n32 * n41 - n12 * n34 * n41 - n14 * n31 * n42 + n11 * n34 * n42 + n12 * n31 * n44 - n11 * n32 * n44) * d,
        (n12 * n33 * n41 - n13 * n32 * n41 + n13 * n31 * n42 - n11 * n33 * n42 - n12 * n31 * n43 + n11 * n32 * n43) * d,
    ];
    let c2 = [
        t13 * d,
        (n14 * n23 * n41 - n13 * n24 * n41 - n14 * n21 * n43 + n11 * n24 * n43 + n13 * n21 * n44 - n11 * n23 * n44) * d,
        (n12 * n24 * n41 - n14 * n22 * n41 + n14 * n21 * n42 - n11 * n24 * n42 - n12 * n21 * n44 + n11 * n22 * n44) * d,
        (n13 * n22 * n41 - n12 * n23 * n41 - n13 * n21 * n42 + n11 * n23 * n42 + n12 * n21 * n43 - n11 * n22 * n43) * d,
    ];
    let c3 = [
        t14 * d,
        (n13 * n24 * n31 - n14 * n23 * n31 + n14 * n21 * n33 - n11 * n24 * n33 - n13 * n21 * n34 + n11 * n23 * n34) * d,
        (n14 * n22 * n31 - n12 * n24 * n31 - n14 * n21 * n32 + n11 * n24 * n32 + n12 * n21 * n34 - n11 * n22 * n34) * d,
        (n12 * n23 * n31 - n13 * n22 * n31 + n13 * n21 * n32 - n11 * n23 * n32 - n12 * n21 * n33 + n11 * n22 * n33) * d,
    ];
    [c0, c1, c2, c3]
}

/// `Vector3.applyMatrix4`: divided by `w`.
#[inline(always)]
pub fn mat4_apply_point(m: &Mat4, v: [f64; 3]) -> [f64; 3] {
    let c0 = m[0];
    let c1 = m[1];
    let c2 = m[2];
    let c3 = m[3];
    let w = 1.0 / (c0[3] * v[0] + c1[3] * v[1] + c2[3] * v[2] + c3[3]);
    [
        (c0[0] * v[0] + c1[0] * v[1] + c2[0] * v[2] + c3[0]) * w,
        (c0[1] * v[0] + c1[1] * v[1] + c2[1] * v[2] + c3[1]) * w,
        (c0[2] * v[0] + c1[2] * v[1] + c2[2] * v[2] + c3[2]) * w,
    ]
}

/// `Matrix4.compose(position, Quaternion.setFromEuler(rotation, 'XYZ'), scale)`.
#[inline(always)]
fn local_matrix(n: &Node) -> Mat4 {
    let r = n.rotation;
    let c1 = (r[0] / 2.0).cos();
    let c2 = (r[1] / 2.0).cos();
    let c3 = (r[2] / 2.0).cos();
    let s1 = (r[0] / 2.0).sin();
    let s2 = (r[1] / 2.0).sin();
    let s3 = (r[2] / 2.0).sin();
    let x = s1 * c2 * c3 + c1 * s2 * s3;
    let y = c1 * s2 * c3 - s1 * c2 * s3;
    let z = c1 * c2 * s3 + s1 * s2 * c3;
    let w = c1 * c2 * c3 - s1 * s2 * s3;
    let x2 = x + x;
    let y2 = y + y;
    let z2 = z + z;
    let xx = x * x2;
    let xy = x * y2;
    let xz = x * z2;
    let yy = y * y2;
    let yz = y * z2;
    let zz = z * z2;
    let wx = w * x2;
    let wy = w * y2;
    let wz = w * z2;
    let s = n.scale;
    let p = n.position;
    [
        [(1.0 - (yy + zz)) * s[0], (xy + wz) * s[0], (xz - wy) * s[0], 0.0],
        [(xy - wz) * s[1], (1.0 - (xx + zz)) * s[1], (yz + wx) * s[1], 0.0],
        [(xz + wy) * s[2], (yz - wx) * s[2], (1.0 - (xx + yy)) * s[2], 0.0],
        [p[0], p[1], p[2], 1.0],
    ]
}

pub struct SceneGraph {
    ops: Box<[f64; OPS_CAPACITY]>,
    out: Box<[f64; OUT_CAPACITY]>,
    nodes: HashMap<i64, Node>,
    materials: HashMap<i64, Dolly3DMaterialData>,
    next: i64,
    next_material: i64,
    pub frame_header: Dolly3DFrameHeader,
    pub frame_lights: Vec<Dolly3DLightData>,
    pub frame_draws: Vec<Dolly3DDrawData>,
}

impl Default for SceneGraph {
    fn default() -> Self {
        Self::new()
    }
}

impl SceneGraph {
    pub fn new() -> Self {
        Self {
            ops: Box::new([0.0; OPS_CAPACITY]),
            out: Box::new([0.0; OUT_CAPACITY]),
            nodes: HashMap::new(),
            materials: HashMap::new(),
            next: 1,
            next_material: 1,
            frame_header: Dolly3DFrameHeader::default(),
            frame_lights: Vec::new(),
            frame_draws: Vec::new(),
        }
    }

    #[inline]
    pub fn ops_ptr(&mut self) -> *mut f64 {
        self.ops.as_mut_ptr()
    }

    #[inline]
    pub fn out_ptr(&mut self) -> *mut f64 {
        self.out.as_mut_ptr()
    }

    #[inline]
    pub fn out(&self) -> &[f64; OUT_CAPACITY] {
        &self.out
    }

    pub fn create(&mut self, kind: NodeKind3D) -> i64 {
        let id = self.next;
        self.next += 1;
        self.nodes.insert(id, Node::new(kind));
        id
    }

    pub fn remove(&mut self, id: i64) {
        let Some(n) = self.nodes.get(&id) else {
            return;
        };
        let children = n.children.clone();
        self.detach(id);
        for c in children {
            if let Some(child) = self.nodes.get_mut(&c) {
                child.parent = 0;
            }
        }
        self.nodes.remove(&id);
    }

    pub fn create_material(&mut self) -> i64 {
        let id = self.next_material;
        self.next_material += 1;
        id
    }

    pub fn remove_material(&mut self, id: i64) {
        self.materials.remove(&id);
    }

    fn detach(&mut self, id: i64) {
        let p = self.nodes.get(&id).map_or(0, |n| n.parent);
        if p == 0 {
            return;
        }
        if let Some(parent) = self.nodes.get_mut(&p) {
            parent.children.retain(|&c| c != id);
        }
        if let Some(node) = self.nodes.get_mut(&id) {
            node.parent = 0;
        }
    }

    fn would_cycle(&self, child_id: i64, parent_id: i64) -> bool {
        let mut cur = parent_id;
        let mut steps = 0usize;
        let limit = self.nodes.len();
        while cur != 0 {
            if cur == child_id {
                return true;
            }
            steps += 1;
            if steps > limit {
                return true;
            }
            cur = self.nodes.get(&cur).map_or(0, |n| n.parent);
        }
        false
    }

    #[inline]
    fn copy_fields(src: &[f64], dst: &mut Vec<f64>) {
        dst.clear();
        dst.extend_from_slice(src);
    }

    pub fn sync(&mut self, count: usize) {
        if count == 0 {
            return;
        }
        let n = count.min(OPS_CAPACITY);
        let ops = self.ops.as_ptr();
        // Safety: `ops` points to `OPS_CAPACITY` valid `f64` elements and `n <= OPS_CAPACITY`;
        // `apply` reads from `slice` while mutating `nodes`/`materials`, never `self.ops`.
        let slice = unsafe { std::slice::from_raw_parts(ops, n) };
        self.apply(slice);
    }

    pub fn apply(&mut self, f: &[f64]) {
        let count = f.len();
        let mut at = 0usize;
        while at + 2 <= count {
            let Some(raw_op) = safe_int(f[at]).and_then(|v| i32::try_from(v).ok()) else {
                return;
            };
            let Some(op) = Op3D::from_i32(raw_op) else {
                return;
            };
            let size = op.size();
            if at + size > count {
                return;
            }
            let Some(id) = safe_int(f[at + 1]) else {
                return;
            };
            let v = &f[at + 2..at + size];
            at += size;
            if op == Op3D::Material {
                self.materials.insert(id, Self::decode_material(id, v));
                continue;
            }
            if !self.nodes.contains_key(&id) {
                continue;
            }
            match op {
                Op3D::Parent => {
                    let Some(p) = safe_int(v[field::parent::PARENT]) else {
                        continue;
                    };
                    if p != 0 && self.nodes.contains_key(&p) && self.would_cycle(id, p) {
                        continue;
                    }
                    self.detach(id);
                    if p != 0 && self.nodes.contains_key(&p) {
                        self.nodes.get_mut(&p).unwrap().children.push(id);
                        self.nodes.get_mut(&id).unwrap().parent = p;
                    }
                }
                Op3D::Transform => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    n.position = [v[0], v[1], v[2]];
                    n.rotation = [v[3], v[4], v[5]];
                    n.scale = [v[6], v[7], v[8]];
                }
                Op3D::Flags => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    n.visible = v[field::flags::VISIBLE] != 0.0;
                    n.render_order = v[field::flags::RENDER_ORDER];
                }
                Op3D::Mesh => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    n.geometry = safe_int(v[field::mesh::GEOMETRY]).unwrap_or(0);
                    n.material = safe_int(v[field::mesh::MATERIAL]).unwrap_or(0);
                }
                Op3D::InstancedMesh => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    n.geometry = safe_int(v[field::instanced_mesh::GEOMETRY]).unwrap_or(0);
                    n.material = safe_int(v[field::instanced_mesh::MATERIAL]).unwrap_or(0);
                    n.instances = safe_int(v[field::instanced_mesh::INSTANCES]).unwrap_or(0);
                }
                Op3D::Light => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    Self::copy_fields(v, &mut n.fields);
                }
                Op3D::Camera => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    Self::copy_fields(v, &mut n.fields);
                }
                Op3D::Sky => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    Self::copy_fields(v, &mut n.sky);
                }
                Op3D::Dust => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    Self::copy_fields(v, &mut n.dust);
                }
                Op3D::Settings => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    Self::copy_fields(v, &mut n.settings);
                }
                Op3D::Shadow => {
                    let n = self.nodes.get_mut(&id).unwrap();
                    n.cast_shadow = v[field::shadow::CAST] != 0.0;
                    n.receive_shadow = v[field::shadow::RECEIVE] != 0.0;
                    if v[field::shadow::EXTENT] > 0.0 {
                        n.shadow_extent = v[field::shadow::EXTENT];
                    }
                    if v[field::shadow::NEAR] > 0.0 {
                        n.shadow_near = v[field::shadow::NEAR];
                    }
                    if v[field::shadow::FAR] > 0.0 {
                        n.shadow_far = v[field::shadow::FAR];
                    }
                    if v[field::shadow::BIAS] >= 0.0 {
                        n.shadow_bias = v[field::shadow::BIAS];
                    }
                    if v[field::shadow::RADIUS] >= 0.0 {
                        n.shadow_radius = v[field::shadow::RADIUS];
                    }
                }
                Op3D::Material => {}
            }
        }
    }

    fn decode_material(id: i64, v: &[f64]) -> Dolly3DMaterialData {
        use field::material as f;
        Dolly3DMaterialData {
            id,
            kind: safe_int(v[f::KIND]).and_then(MaterialKind::from_i64).unwrap_or(MaterialKind::Basic) as u8,
            color: [v[f::R] as f32, v[f::G] as f32, v[f::B] as f32],
            opacity: v[f::OPACITY] as f32,
            transparent: v[f::TRANSPARENT] != 0.0,
            side: safe_int(v[f::SIDE]).and_then(MaterialSide::from_i64).unwrap_or(MaterialSide::Front) as u8,
            blending: safe_int(v[f::BLENDING])
                .and_then(MaterialBlending::from_i64)
                .unwrap_or(MaterialBlending::Normal) as u8,
            depth_write: v[f::DEPTH_WRITE] != 0.0,
            depth_test: v[f::DEPTH_TEST] != 0.0,
            alpha_test: v[f::ALPHA_TEST] as f32,
            map: safe_int(v[f::MAP]).unwrap_or(0),
            roughness: v[f::ROUGHNESS] as f32,
            metalness: v[f::METALNESS] as f32,
            clearcoat: v[f::CLEARCOAT] as f32,
            clearcoat_roughness: v[f::CLEARCOAT_ROUGHNESS] as f32,
            sheen: v[f::SHEEN] as f32,
            sheen_color: [v[f::SHEEN_R] as f32, v[f::SHEEN_G] as f32, v[f::SHEEN_B] as f32],
            sheen_roughness: v[f::SHEEN_ROUGHNESS] as f32,
            anisotropy: v[f::ANISOTROPY] as f32,
            normal_map: safe_int(v[f::NORMAL_MAP]).unwrap_or(0),
            roughness_map: safe_int(v[f::ROUGHNESS_MAP]).unwrap_or(0),
            metalness_map: safe_int(v[f::METALNESS_MAP]).unwrap_or(0),
            emissive_map: safe_int(v[f::EMISSIVE_MAP]).unwrap_or(0),
            emissive: [v[f::EMISSIVE_R] as f32, v[f::EMISSIVE_G] as f32, v[f::EMISSIVE_B] as f32],
            emissive_intensity: v[f::EMISSIVE_INTENSITY] as f32,
            shadow_catcher: v[f::SHADOW_CATCHER] != 0.0,
        }
    }

    pub fn world_matrix(&self, id: i64) -> Mat4 {
        self.world_matrix_bounded(id, 0)
    }

    fn world_matrix_bounded(&self, id: i64, depth: usize) -> Mat4 {
        let Some(n) = self.nodes.get(&id) else {
            return MAT4_IDENTITY;
        };
        let l = local_matrix(n);
        if n.parent != 0 && depth < self.nodes.len() {
            let p = self.world_matrix_bounded(n.parent, depth + 1);
            mat4_multiply(&p, &l)
        } else {
            l
        }
    }

    pub fn world_to_out(&mut self, id: i64) -> [f64; 16] {
        let m = self.world_matrix(id);
        let flat = [
            m[0][0], m[0][1], m[0][2], m[0][3], m[1][0], m[1][1], m[1][2], m[1][3], m[2][0], m[2][1], m[2][2], m[2][3], m[3][0], m[3][1], m[3][2], m[3][3],
        ];
        self.out.copy_from_slice(&flat);
        flat
    }

    /// A camera's projection matrix (`PerspectiveCamera.updateProjectionMatrix`, zoom 1, no view offset).
    pub fn projection(&self, id: i64) -> Mat4 {
        let f = self
            .nodes
            .get(&id)
            .filter(|n| n.fields.len() == Op3D::Camera.size() - 2)
            .map_or(DEFAULT_CAMERA_FIELDS.as_slice(), |n| n.fields.as_slice());
        let fov = f[field::camera::FOV];
        let n = f[field::camera::NEAR];
        let far = f[field::camera::FAR];
        let aspect = f[field::camera::ASPECT];
        let top = n * (std::f64::consts::PI / 180.0 * 0.5 * fov).tan();
        let height = 2.0 * top;
        let width = aspect * height;
        let left = -0.5 * width;
        let r = left + width;
        let b = top - height;
        [
            [2.0 * n / (r - left), 0.0, 0.0, 0.0],
            [0.0, 2.0 * n / (top - b), 0.0, 0.0],
            [(r + left) / (r - left), (top + b) / (top - b), -(far + n) / (far - n), -1.0],
            [0.0, 0.0, -2.0 * far * n / (far - n), 0.0],
        ]
    }

    /// A world point in a camera's normalized device coordinates (`Vector3.project`).
    pub fn project(&self, camera: i64, p: [f64; 3]) -> [f64; 3] {
        let cam_inv = mat4_invert(&self.world_matrix(camera));
        let in_cam = mat4_apply_point(&cam_inv, p);
        mat4_apply_point(&self.projection(camera), in_cam)
    }

    pub fn project_to_out(&mut self, camera: i64, x: f64, y: f64, z: f64) -> [f64; 3] {
        let p = self.project(camera, [x, y, z]);
        self.out[0] = p[0];
        self.out[1] = p[1];
        self.out[2] = p[2];
        p
    }

    /// Turns a camera to look at a world point with +y up (`Matrix4.lookAt`, XYZ Euler).
    pub fn look_at(&mut self, id: i64, target: [f64; 3]) -> [f64; 3] {
        if !self.nodes.contains_key(&id) {
            return [0.0, 0.0, 0.0];
        }
        let w = self.world_matrix(id);
        let mut z = [w[3][0] - target[0], w[3][1] - target[1], w[3][2] - target[2]];
        if vec3_length_sq(z) == 0.0 {
            z[2] = 1.0;
        }
        z = vec3_normalize_threejs(z);
        let up = [0.0, 1.0, 0.0];
        let mut x = vec3_cross(up, z);
        if vec3_length_sq(x) == 0.0 {
            z[2] += 0.0001;
            z = vec3_normalize_threejs(z);
            x = vec3_cross(up, z);
        }
        x = vec3_normalize_threejs(x);
        let y = vec3_cross(z, x);
        let m13 = z[0];
        let ry = m13.max(-1.0).min(1.0).asin();
        let r = if m13.abs() < 0.9999999 {
            [(-z[1]).atan2(z[2]), ry, (-y[0]).atan2(x[0])]
        } else {
            [y[2].atan2(y[1]), ry, 0.0]
        };
        if let Some(node) = self.nodes.get_mut(&id) {
            node.rotation = r;
        }
        r
    }

    pub fn look_at_to_out(&mut self, id: i64, x: f64, y: f64, z: f64) -> [f64; 3] {
        let r = self.look_at(id, [x, y, z]);
        self.out[0] = r[0];
        self.out[1] = r[1];
        self.out[2] = r[2];
        r
    }

    pub fn walk_frame(&mut self, id: i64, width: i64, height: i64) {
        self.frame_lights.clear();
        self.frame_draws.clear();
        let mut h = Dolly3DFrameHeader {
            width,
            height,
            ..Dolly3DFrameHeader::default()
        };
        let Some(scene) = self.nodes.get(&id) else {
            self.frame_header = h;
            return;
        };
        use field::settings as s_field;
        let s = if scene.settings.len() == Op3D::Settings.size() - 2 {
            scene.settings.as_slice()
        } else {
            DEFAULT_SETTINGS_FIELDS.as_slice()
        };
        let camera = safe_int(s[s_field::CAMERA]).unwrap_or(0);
        h.camera_world = self.world_matrix(camera);
        let lens = self
            .nodes
            .get(&camera)
            .filter(|n| n.fields.len() == Op3D::Camera.size() - 2)
            .map_or(DEFAULT_CAMERA_FIELDS.as_slice(), |n| n.fields.as_slice());
        h.fov = lens[field::camera::FOV];
        h.near = lens[field::camera::NEAR];
        h.far = lens[field::camera::FAR];
        h.has_environment = s[s_field::ENVIRONMENT] >= 0.0;
        h.environment = if h.has_environment { s[s_field::ENVIRONMENT] } else { 0.0 };
        h.environment_preset = safe_int(s[s_field::ENVIRONMENT_PRESET])
            .and_then(EnvironmentPreset::from_i64)
            .unwrap_or(EnvironmentPreset::Room) as u8;
        h.environment_intensity = s[s_field::ENVIRONMENT_INTENSITY] as f32;
        h.neutral_tone_mapping = s[s_field::NEUTRAL] != 0.0;
        h.exposure = s[s_field::EXPOSURE] as f32;
        h.bloom_strength = s[s_field::BLOOM_STRENGTH] as f32;
        h.bloom_radius = s[s_field::BLOOM_RADIUS] as f32;
        h.bloom_threshold = s[s_field::BLOOM_THRESHOLD] as f32;
        h.aberration = s[s_field::ABERRATION] as f32;
        h.vignette = s[s_field::VIGNETTE] as f32;
        h.grain = s[s_field::GRAIN] as f32;
        h.fade = s[s_field::FADE] as f32;
        h.fade_color = [s[s_field::FADE_R] as f32, s[s_field::FADE_G] as f32, s[s_field::FADE_B] as f32];
        h.tint = [s[s_field::TINT_R] as f32, s[s_field::TINT_G] as f32, s[s_field::TINT_B] as f32];
        h.time = s[s_field::TIME] as f32;
        h.transparent = s[s_field::TRANSPARENT] != 0.0;
        self.frame_header = h;

        let scene_world = local_matrix(scene);
        let children = scene.children.clone();
        for c in children {
            self.walk_node(c, &scene_world, 0.0, 0);
        }
    }

    fn walk_node(&mut self, nid: i64, parent_world: &Mat4, group_order: f64, depth: usize) {
        if depth > self.nodes.len() {
            return;
        }
        let Some(n) = self.nodes.get(&nid) else {
            return;
        };
        if !n.visible {
            return;
        }
        let l = local_matrix(n);
        let w = mat4_multiply(parent_world, &l);
        let mut order = group_order;
        match n.kind {
            NodeKind3D::Group => {
                order = n.render_order;
            }
            NodeKind3D::HemisphereLight | NodeKind3D::DirectionalLight | NodeKind3D::PointLight => {
                self.frame_lights.push(Self::build_light(n, &w));
            }
            NodeKind3D::Mesh | NodeKind3D::InstancedMesh | NodeKind3D::Sprite | NodeKind3D::Sky | NodeKind3D::Dust => {
                if let Some(d) = self.build_draw(nid, n, &w, order) {
                    self.frame_draws.push(d);
                }
            }
            NodeKind3D::Node | NodeKind3D::Camera | NodeKind3D::Scene => {}
        }
        let children = n.children.clone();
        for c in children {
            self.walk_node(c, &w, order, depth + 1);
        }
    }

    fn build_light(n: &Node, w: &Mat4) -> Dolly3DLightData {
        use field::light as l_field;
        let v = if n.fields.len() == Op3D::Light.size() - 2 {
            n.fields.as_slice()
        } else {
            DEFAULT_LIGHT_FIELDS.as_slice()
        };
        let i = v[l_field::INTENSITY];
        let kind = match n.kind {
            NodeKind3D::HemisphereLight => LightKind::Hemisphere,
            NodeKind3D::DirectionalLight => LightKind::Directional,
            _ => LightKind::Point,
        };
        let ground = if n.kind == NodeKind3D::HemisphereLight {
            [v[l_field::GROUND_R] * i, v[l_field::GROUND_G] * i, v[l_field::GROUND_B] * i]
        } else {
            [0.0, 0.0, 0.0]
        };
        Dolly3DLightData {
            kind: kind as u8,
            color: [v[l_field::R] * i, v[l_field::G] * i, v[l_field::B] * i],
            ground,
            distance: v[l_field::DISTANCE],
            decay: v[l_field::DECAY],
            position: [w[3][0], w[3][1], w[3][2]],
            cast_shadow: n.cast_shadow,
            shadow_extent: n.shadow_extent,
            shadow_near: n.shadow_near,
            shadow_far: n.shadow_far,
            shadow_bias: n.shadow_bias,
            shadow_radius: n.shadow_radius,
        }
    }

    fn build_draw(&self, id: i64, n: &Node, w: &Mat4, group_order: f64) -> Option<Dolly3DDrawData> {
        let mut d = Dolly3DDrawData {
            id,
            render_order: n.render_order,
            group_order,
            world: *w,
            cast_shadow: n.cast_shadow,
            receive_shadow: n.receive_shadow,
            ..Dolly3DDrawData::default()
        };
        match n.kind {
            NodeKind3D::Sky => {
                d.kind = DrawKind::Sky as u8;
                let mut m = BUILT_IN_MATERIAL;
                m.side = MaterialSide::Back as u8;
                d.material = m;
                let v = if n.sky.len() == Op3D::Sky.size() - 2 {
                    n.sky.as_slice()
                } else {
                    DEFAULT_SKY_FIELDS.as_slice()
                };
                let c = |idx: usize| [v[idx] as f32, v[idx + 1] as f32, v[idx + 2] as f32];
                use field::sky as k;
                d.sky = Dolly3DSkyData {
                    top: c(k::TOP_R),
                    mid: c(k::MID_R),
                    bottom: c(k::BOTTOM_R),
                    glow_direction: c(k::GLOW_X),
                    glow_color: c(k::GLOW_R),
                    glow: v[k::GLOW] as f32,
                    stars: v[k::STARS] as f32,
                };
            }
            NodeKind3D::Dust => {
                if n.dust.len() != Op3D::Dust.size() - 2 {
                    return None;
                }
                d.kind = DrawKind::Dust as u8;
                use field::dust as k;
                let v = n.dust.as_slice();
                d.geometry = safe_int(v[k::GEOMETRY]).unwrap_or(0);
                let mut m = BUILT_IN_MATERIAL;
                m.transparent = true;
                m.blending = MaterialBlending::Additive as u8;
                d.material = m;
                d.dust = Dolly3DDustData {
                    color: [v[k::R] as f32, v[k::G] as f32, v[k::B] as f32],
                    alpha: v[k::ALPHA] as f32,
                    pixel_ratio: v[k::PIXEL_RATIO] as f32,
                };
            }
            NodeKind3D::Mesh | NodeKind3D::InstancedMesh | NodeKind3D::Sprite => {
                d.kind = if n.kind == NodeKind3D::Sprite {
                    DrawKind::Sprite as u8
                } else {
                    DrawKind::Mesh as u8
                };
                d.geometry = if n.kind == NodeKind3D::Sprite { 0 } else { n.geometry };
                d.instances = if n.kind == NodeKind3D::InstancedMesh { n.instances } else { 0 };
                d.material = *self.materials.get(&n.material)?;
            }
            NodeKind3D::Node
            | NodeKind3D::Group
            | NodeKind3D::HemisphereLight
            | NodeKind3D::DirectionalLight
            | NodeKind3D::PointLight
            | NodeKind3D::Camera
            | NodeKind3D::Scene => return None,
        }
        Some(d)
    }
}
