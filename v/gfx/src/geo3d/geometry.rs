//! Three.js r180 mesh geometry generators in `f64`, outputting `f32` vertex buffers and optional `u32` indices.

use std::f64::consts::PI;

use crate::geo3d::curves::{CatmullRomCurve, Vec3};

#[derive(Clone, Debug, PartialEq)]
pub struct GeometryData {
    pub positions: Vec<f32>,
    pub normals: Vec<f32>,
    pub uvs: Vec<f32>,
    pub indices: Option<Vec<u32>>,
}

impl GeometryData {
    pub fn from_f64(p: Vec<f64>, n: Vec<f64>, uv: Vec<f64>, indices: Option<Vec<usize>>) -> Self {
        Self {
            positions: p.into_iter().map(|v| v as f32).collect(),
            normals: n.into_iter().map(|v| v as f32).collect(),
            uvs: uv.into_iter().map(|v| v as f32).collect(),
            indices: indices.map(|idx| idx.into_iter().map(|i| i as u32).collect()),
        }
    }

    pub fn translated(mut self, x: f64, y: f64, z: f64) -> Self {
        for chunk in self.positions.chunks_exact_mut(3) {
            chunk[0] = ((chunk[0] as f64) + x) as f32;
            chunk[1] = ((chunk[1] as f64) + y) as f32;
            chunk[2] = ((chunk[2] as f64) + z) as f32;
        }
        self
    }
}

/// `PlaneGeometry(width, height, 1, 1)`: in the xy plane, facing +z.
pub fn plane(width: f64, height: f64) -> GeometryData {
    let hw = width / 2.0;
    let hh = height / 2.0;
    let mut p = Vec::with_capacity(12);
    let mut n = Vec::with_capacity(12);
    let mut uv = Vec::with_capacity(8);
    for iy in 0..=1 {
        let y = (iy as f64) * height - hh;
        for ix in 0..=1 {
            let x = (ix as f64) * width - hw;
            p.extend_from_slice(&[x, -y, 0.0]);
            n.extend_from_slice(&[0.0, 0.0, 1.0]);
            uv.extend_from_slice(&[ix as f64, 1.0 - (iy as f64)]);
        }
    }
    GeometryData::from_f64(p, n, uv, Some(vec![0, 2, 1, 2, 3, 1]))
}

/// `CircleGeometry(radius, segments)`: a disc in the xy plane, facing +z.
pub fn circle(radius: f64, segments: usize) -> GeometryData {
    let segments = segments.max(3);
    let mut p = vec![0.0, 0.0, 0.0];
    let mut n = vec![0.0, 0.0, 1.0];
    let mut uv = vec![0.5, 0.5];
    let mut idx = Vec::with_capacity(segments * 3);
    for s in 0..=segments {
        let a = (s as f64) / (segments as f64) * PI * 2.0;
        let x = radius * a.cos();
        let y = radius * a.sin();
        p.extend_from_slice(&[x, y, 0.0]);
        n.extend_from_slice(&[0.0, 0.0, 1.0]);
        uv.extend_from_slice(&[(x / radius + 1.0) / 2.0, (y / radius + 1.0) / 2.0]);
    }
    for i in 1..=segments {
        idx.extend_from_slice(&[i, i + 1, 0]);
    }
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `BoxGeometry(width, height, depth)`: six faces, four vertices each.
pub fn box_geometry(width: f64, height: f64, depth: f64) -> GeometryData {
    let mut p = Vec::with_capacity(72);
    let mut n = Vec::with_capacity(72);
    let mut uv = Vec::with_capacity(48);
    let mut idx = Vec::with_capacity(36);

    #[allow(clippy::too_many_arguments)]
    fn face(
        u: usize,
        v: usize,
        w: usize,
        udir: f64,
        vdir: f64,
        fw: f64,
        fh: f64,
        fd: f64,
        p: &mut Vec<f64>,
        n: &mut Vec<f64>,
        uv: &mut Vec<f64>,
        idx: &mut Vec<usize>,
    ) {
        let base = p.len() / 3;
        for iy in 0..=1 {
            let y = (iy as f64) * fh - fh / 2.0;
            for ix in 0..=1 {
                let x = (ix as f64) * fw - fw / 2.0;
                let mut vec = [0.0, 0.0, 0.0];
                let mut nor = [0.0, 0.0, 0.0];
                vec[u] = x * udir;
                vec[v] = y * vdir;
                vec[w] = fd / 2.0;
                nor[w] = if fd > 0.0 { 1.0 } else { -1.0 };
                p.extend_from_slice(&vec);
                n.extend_from_slice(&nor);
                uv.extend_from_slice(&[ix as f64, 1.0 - (iy as f64)]);
            }
        }
        let a = base;
        let b = base + 2;
        let c = base + 3;
        let d = base + 1;
        idx.extend_from_slice(&[a, b, d, b, c, d]);
    }

    face(2, 1, 0, -1.0, -1.0, depth, height, width, &mut p, &mut n, &mut uv, &mut idx);
    face(2, 1, 0, 1.0, -1.0, depth, height, -width, &mut p, &mut n, &mut uv, &mut idx);
    face(0, 2, 1, 1.0, 1.0, width, depth, height, &mut p, &mut n, &mut uv, &mut idx);
    face(0, 2, 1, 1.0, -1.0, width, depth, -height, &mut p, &mut n, &mut uv, &mut idx);
    face(0, 1, 2, 1.0, -1.0, width, height, depth, &mut p, &mut n, &mut uv, &mut idx);
    face(0, 1, 2, -1.0, -1.0, width, height, -depth, &mut p, &mut n, &mut uv, &mut idx);
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `CylinderGeometry(radiusTop, radiusBottom, height, radialSegments)`: along y, capped at both ends.
pub fn cylinder(radius_top: f64, radius_bottom: f64, height: f64, radial_segments: usize) -> GeometryData {
    let mut p = Vec::new();
    let mut n = Vec::new();
    let mut uv = Vec::new();
    let mut idx = Vec::new();
    let mut index = 0usize;
    let mut rows = Vec::with_capacity(2);
    let half = height / 2.0;
    let slope = (radius_bottom - radius_top) / height;

    for y in 0..=1 {
        let mut row = Vec::with_capacity(radial_segments + 1);
        let v = y as f64;
        let radius = v * (radius_bottom - radius_top) + radius_top;
        for x in 0..=radial_segments {
            let u = (x as f64) / (radial_segments as f64);
            let theta = u * PI * 2.0;
            let s = theta.sin();
            let c = theta.cos();
            p.extend_from_slice(&[radius * s, -v * height + half, radius * c]);
            let l = (s * s + slope * slope + c * c).sqrt();
            n.extend_from_slice(&[s / l, slope / l, c / l]);
            uv.extend_from_slice(&[u, 1.0 - v]);
            row.push(index);
            index += 1;
        }
        rows.push(row);
    }

    for x in 0..radial_segments {
        let a = rows[0][x];
        let b = rows[1][x];
        let c = rows[1][x + 1];
        let d = rows[0][x + 1];
        if radius_top > 0.0 {
            idx.extend_from_slice(&[a, b, d]);
        }
        if radius_bottom > 0.0 {
            idx.extend_from_slice(&[b, c, d]);
        }
    }

    let mut cap = |top: bool| {
        let center_start = index;
        let radius = if top { radius_top } else { radius_bottom };
        let sign = if top { 1.0 } else { -1.0 };
        for _ in 1..=radial_segments {
            p.extend_from_slice(&[0.0, half * sign, 0.0]);
            n.extend_from_slice(&[0.0, sign, 0.0]);
            uv.extend_from_slice(&[0.5, 0.5]);
            index += 1;
        }
        let center_end = index;
        for x in 0..=radial_segments {
            let theta = (x as f64) / (radial_segments as f64) * PI * 2.0;
            let c = theta.cos();
            let s = theta.sin();
            p.extend_from_slice(&[radius * s, half * sign, radius * c]);
            n.extend_from_slice(&[0.0, sign, 0.0]);
            uv.extend_from_slice(&[c * 0.5 + 0.5, s * 0.5 * sign + 0.5]);
            index += 1;
        }
        for x in 0..radial_segments {
            let c = center_start + x;
            let i = center_end + x;
            if top {
                idx.extend_from_slice(&[i, i + 1, c]);
            } else {
                idx.extend_from_slice(&[i + 1, i, c]);
            }
        }
    };

    if radius_top > 0.0 {
        cap(true);
    }
    if radius_bottom > 0.0 {
        cap(false);
    }
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `SphereGeometry(radius, widthSegments, heightSegments)`.
pub fn sphere(radius: f64, width_segments: usize, height_segments: usize) -> GeometryData {
    let ws = width_segments.max(3);
    let hs = height_segments.max(2);
    let mut p = Vec::new();
    let mut n = Vec::new();
    let mut uv = Vec::new();
    let mut idx = Vec::new();
    let mut grid = Vec::with_capacity(hs + 1);
    let mut index = 0usize;

    for iy in 0..=hs {
        let mut row = Vec::with_capacity(ws + 1);
        let v = (iy as f64) / (hs as f64);
        let u_offset = if iy == 0 {
            0.5 / (ws as f64)
        } else if iy == hs {
            -0.5 / (ws as f64)
        } else {
            0.0
        };
        for ix in 0..=ws {
            let u = (ix as f64) / (ws as f64);
            let x = -radius * (u * PI * 2.0).cos() * (v * PI).sin();
            let y = radius * (v * PI).cos();
            let z = radius * (u * PI * 2.0).sin() * (v * PI).sin();
            p.extend_from_slice(&[x, y, z]);
            let l = (x * x + y * y + z * z).sqrt();
            if l > 0.0 {
                n.extend_from_slice(&[x / l, y / l, z / l]);
            } else {
                n.extend_from_slice(&[0.0, 0.0, 0.0]);
            }
            uv.extend_from_slice(&[u + u_offset, 1.0 - v]);
            row.push(index);
            index += 1;
        }
        grid.push(row);
    }

    for iy in 0..hs {
        for ix in 0..ws {
            let a = grid[iy][ix + 1];
            let b = grid[iy][ix];
            let c = grid[iy + 1][ix];
            let d = grid[iy + 1][ix + 1];
            if iy != 0 {
                idx.extend_from_slice(&[a, b, d]);
            }
            if iy != hs - 1 {
                idx.extend_from_slice(&[b, c, d]);
            }
        }
    }
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `TorusGeometry(radius, tube, radialSegments, tubularSegments)`: round the z axis.
pub fn torus(radius: f64, tube: f64, radial_segments: usize, tubular_segments: usize) -> GeometryData {
    let mut p = Vec::new();
    let mut n = Vec::new();
    let mut uv = Vec::new();
    let mut idx = Vec::new();

    for j in 0..=radial_segments {
        for i in 0..=tubular_segments {
            let u = (i as f64) / (tubular_segments as f64) * PI * 2.0;
            let v = (j as f64) / (radial_segments as f64) * PI * 2.0;
            let x = (radius + tube * v.cos()) * u.cos();
            let y = (radius + tube * v.cos()) * u.sin();
            let z = tube * v.sin();
            p.extend_from_slice(&[x, y, z]);
            let nx = x - radius * u.cos();
            let ny = y - radius * u.sin();
            let nz = z;
            let l = (nx * nx + ny * ny + nz * nz).sqrt();
            n.extend_from_slice(&[nx / l, ny / l, nz / l]);
            uv.extend_from_slice(&[(i as f64) / (tubular_segments as f64), (j as f64) / (radial_segments as f64)]);
        }
    }

    for j in 1..=radial_segments {
        for i in 1..=tubular_segments {
            let a = (tubular_segments + 1) * j + i - 1;
            let b = (tubular_segments + 1) * (j - 1) + i - 1;
            let c = (tubular_segments + 1) * (j - 1) + i;
            let d = (tubular_segments + 1) * j + i;
            idx.extend_from_slice(&[a, b, d, b, c, d]);
        }
    }
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `TubeGeometry(new CatmullRomCurve3(points, closed), tubularSegments, radius, radialSegments, closed)`.
pub fn tube(points: Vec<Vec3>, closed: bool, tubular_segments: usize, radius: f64, radial_segments: usize) -> GeometryData {
    let curve = CatmullRomCurve::new(points, closed);
    let frames = curve.frenet_frames(tubular_segments, closed);
    let mut p = Vec::new();
    let mut n = Vec::new();
    let mut uv = Vec::new();
    let mut idx = Vec::new();

    let mut segment = |i: usize| {
        let center = curve.point_at((i as f64) / (tubular_segments as f64));
        let normal = frames.normals[i];
        let binormal = frames.binormals[i];
        for j in 0..=radial_segments {
            let v = (j as f64) / (radial_segments as f64) * PI * 2.0;
            let s = v.sin();
            let c = -v.cos();
            let mut nn = c * normal + s * binormal;
            let l = (nn.x * nn.x + nn.y * nn.y + nn.z * nn.z).sqrt();
            if l > 0.0 {
                nn = nn / l;
            }
            n.extend_from_slice(&[nn.x, nn.y, nn.z]);
            p.extend_from_slice(&[center.x + radius * nn.x, center.y + radius * nn.y, center.z + radius * nn.z]);
        }
    };

    for i in 0..tubular_segments {
        segment(i);
    }
    segment(if closed { 0 } else { tubular_segments });

    for i in 0..=tubular_segments {
        for j in 0..=radial_segments {
            uv.extend_from_slice(&[(i as f64) / (tubular_segments as f64), (j as f64) / (radial_segments as f64)]);
        }
    }

    for j in 1..=tubular_segments {
        for i in 1..=radial_segments {
            let a = (radial_segments + 1) * (j - 1) + (i - 1);
            let b = (radial_segments + 1) * j + (i - 1);
            let c = (radial_segments + 1) * j + i;
            let d = (radial_segments + 1) * (j - 1) + i;
            idx.extend_from_slice(&[a, b, d, b, c, d]);
        }
    }
    GeometryData::from_f64(p, n, uv, Some(idx))
}

/// `BufferGeometry.computeVertexNormals` of a non-indexed geometry.
pub fn face_normals(p: &[f64]) -> Vec<f64> {
    let mut n = vec![0.0; p.len()];
    for t in (0..p.len()).step_by(9) {
        if t + 8 >= p.len() {
            break;
        }
        let a = Vec3::new(p[t], p[t + 1], p[t + 2]);
        let b = Vec3::new(p[t + 3], p[t + 4], p[t + 5]);
        let c = Vec3::new(p[t + 6], p[t + 7], p[t + 8]);
        let cb = c - b;
        let ab = a - b;
        let mut f = Vec3::new(cb.y * ab.z - cb.z * ab.y, cb.z * ab.x - cb.x * ab.z, cb.x * ab.y - cb.y * ab.x);
        let l = (f.x * f.x + f.y * f.y + f.z * f.z).sqrt();
        if l > 0.0 {
            f = f / l;
        }
        for k in 0..3 {
            n[t + 3 * k] = f.x;
            n[t + 3 * k + 1] = f.y;
            n[t + 3 * k + 2] = f.z;
        }
    }
    n
}
