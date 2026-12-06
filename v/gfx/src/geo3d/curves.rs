//! Centripetal Catmull-Rom curve parameterized by arc length and Frenet frames, matching
//! Three.js r180's `Curve`, `CatmullRomCurve3`, and `computeFrenetFrames`.

use std::ops::{Add, Div, Mul, Sub};

#[derive(Clone, Copy, Debug, Default, PartialEq)]
pub struct Vec3 {
    pub x: f64,
    pub y: f64,
    pub z: f64,
}

impl Vec3 {
    #[inline(always)]
    pub const fn new(x: f64, y: f64, z: f64) -> Self {
        Self { x, y, z }
    }
}

impl Add for Vec3 {
    type Output = Self;
    #[inline(always)]
    fn add(self, rhs: Self) -> Self {
        Self::new(self.x + rhs.x, self.y + rhs.y, self.z + rhs.z)
    }
}

impl Sub for Vec3 {
    type Output = Self;
    #[inline(always)]
    fn sub(self, rhs: Self) -> Self {
        Self::new(self.x - rhs.x, self.y - rhs.y, self.z - rhs.z)
    }
}

impl Mul<f64> for Vec3 {
    type Output = Self;
    #[inline(always)]
    fn mul(self, rhs: f64) -> Self {
        Self::new(self.x * rhs, self.y * rhs, self.z * rhs)
    }
}

impl Mul<Vec3> for f64 {
    type Output = Vec3;
    #[inline(always)]
    fn mul(self, rhs: Vec3) -> Vec3 {
        Vec3::new(self * rhs.x, self * rhs.y, self * rhs.z)
    }
}

impl Div<f64> for Vec3 {
    type Output = Self;
    #[inline(always)]
    fn div(self, rhs: f64) -> Self {
        Self::new(self.x / rhs, self.y / rhs, self.z / rhs)
    }
}

#[inline(always)]
pub fn dot(a: Vec3, b: Vec3) -> f64 {
    a.x * b.x + a.y * b.y + a.z * b.z
}

#[inline(always)]
pub fn cross(a: Vec3, b: Vec3) -> Vec3 {
    Vec3::new(a.y * b.z - a.z * b.y, a.z * b.x - a.x * b.z, a.x * b.y - a.y * b.x)
}

#[inline(always)]
pub fn length(a: Vec3) -> f64 {
    (a.x * a.x + a.y * a.y + a.z * a.z).sqrt()
}

#[inline(always)]
pub fn normalized(a: Vec3) -> Vec3 {
    let l = length(a);
    if l == 0.0 { a } else { a / l }
}

#[inline(always)]
pub fn distance(a: Vec3, b: Vec3) -> f64 {
    length(a - b)
}

#[inline(always)]
pub fn squared_distance(a: Vec3, b: Vec3) -> f64 {
    let d = a - b;
    dot(d, d)
}

/// `Matrix4.makeRotationAxis(axis, angle)` applied to `v` (`applyMatrix4`).
#[inline]
pub fn rotate(v: Vec3, axis: Vec3, angle: f64) -> Vec3 {
    let c = angle.cos();
    let s = angle.sin();
    let t = 1.0 - c;
    let x = axis.x;
    let y = axis.y;
    let z = axis.z;
    let tx = t * x;
    let ty = t * y;
    let m00 = tx * x + c;
    let m01 = tx * y - s * z;
    let m02 = tx * z + s * y;
    let m10 = tx * y + s * z;
    let m11 = ty * y + c;
    let m12 = ty * z - s * x;
    let m20 = tx * z - s * y;
    let m21 = ty * z + s * x;
    let m22 = t * z * z + c;
    Vec3::new(
        m00 * v.x + m01 * v.y + m02 * v.z,
        m10 * v.x + m11 * v.y + m12 * v.z,
        m20 * v.x + m21 * v.y + m22 * v.z,
    )
}

pub struct FrenetFrames {
    pub tangents: Vec<Vec3>,
    pub normals: Vec<Vec3>,
    pub binormals: Vec<Vec3>,
}

pub struct CatmullRomCurve {
    pub points: Vec<Vec3>,
    pub closed: bool,
    lengths: Vec<f64>,
}

impl CatmullRomCurve {
    pub fn new(points: Vec<Vec3>, closed: bool) -> Self {
        let mut cache = Vec::with_capacity(201);
        cache.push(0.0);
        let mut last = Self::point_static(&points, closed, 0.0);
        let mut sum = 0.0;
        for p in 1..=200 {
            let current = Self::point_static(&points, closed, (p as f64) / 200.0);
            sum += distance(current, last);
            cache.push(sum);
            last = current;
        }
        Self {
            points,
            closed,
            lengths: cache,
        }
    }

    /// Point at `t` in `0..=1` (`CatmullRomCurve3.getPoint`, `curveType = 'centripetal'`).
    pub fn point_static(pts: &[Vec3], closed: bool, t: f64) -> Vec3 {
        let l = pts.len() as isize;
        let p = ((l - if closed { 0 } else { 1 }) as f64) * t;
        let mut int_point = p.floor() as isize;
        let mut weight = p - (int_point as f64);
        if closed {
            if int_point <= 0 {
                int_point += (int_point.abs() / l + 1) * l;
            }
        } else if weight == 0.0 && int_point == l - 1 {
            int_point = l - 2;
            weight = 1.0;
        }
        let lu = pts.len();
        let ip = int_point as usize;
        let p0 = if closed || int_point > 0 {
            pts[(ip - 1) % lu]
        } else {
            pts[0] - pts[1] + pts[0]
        };
        let p1 = pts[ip % lu];
        let p2 = pts[(ip + 1) % lu];
        let p3 = if closed || int_point + 2 < l {
            pts[(ip + 2) % lu]
        } else {
            pts[lu - 1] - pts[lu - 2] + pts[lu - 1]
        };
        let mut dt0 = squared_distance(p0, p1).powf(0.25);
        let mut dt1 = squared_distance(p1, p2).powf(0.25);
        let mut dt2 = squared_distance(p2, p3).powf(0.25);
        if dt1 < 1e-4 {
            dt1 = 1.0;
        }
        if dt0 < 1e-4 {
            dt0 = dt1;
        }
        if dt2 < 1e-4 {
            dt2 = dt1;
        }
        let axis = |x0: f64, x1: f64, x2: f64, x3: f64| -> f64 {
            let mut t1 = (x1 - x0) / dt0 - (x2 - x0) / (dt0 + dt1) + (x2 - x1) / dt1;
            let mut t2 = (x2 - x1) / dt1 - (x3 - x1) / (dt1 + dt2) + (x3 - x2) / dt2;
            t1 *= dt1;
            t2 *= dt1;
            let c0 = x1;
            let c1 = t1;
            let c2 = -3.0 * x1 + 3.0 * x2 - 2.0 * t1 - t2;
            let c3 = 2.0 * x1 - 2.0 * x2 + t1 + t2;
            let w2 = weight * weight;
            let w3 = w2 * weight;
            c0 + c1 * weight + c2 * w2 + c3 * w3
        };
        Vec3::new(axis(p0.x, p1.x, p2.x, p3.x), axis(p0.y, p1.y, p2.y, p3.y), axis(p0.z, p1.z, p2.z, p3.z))
    }

    pub fn point(&self, t: f64) -> Vec3 {
        Self::point_static(&self.points, self.closed, t)
    }

    /// `Curve.getUtoTmapping`: the `t` whose arc length is `u` of the whole.
    pub fn u_to_t(&self, u: f64) -> f64 {
        let il = self.lengths.len();
        let target = u * self.lengths[il - 1];
        let mut low: isize = 0;
        let mut high: isize = (il - 1) as isize;
        while low <= high {
            let i = low + (high - low) / 2;
            let comparison = self.lengths[i as usize] - target;
            if comparison < 0.0 {
                low = i + 1;
            } else if comparison > 0.0 {
                high = i - 1;
            } else {
                high = i;
                break;
            }
        }
        let i = high.max(0) as usize;
        if self.lengths[i] == target {
            return (i as f64) / ((il - 1) as f64);
        }
        let before = self.lengths[i];
        let after = self.lengths[i + 1];
        ((i as f64) + (target - before) / (after - before)) / ((il - 1) as f64)
    }

    pub fn point_at(&self, u: f64) -> Vec3 {
        self.point(self.u_to_t(u))
    }

    /// `Curve.getTangentAt`: the direction at arc-length parameter `u`.
    pub fn tangent_at(&self, u: f64) -> Vec3 {
        let t = self.u_to_t(u);
        let a = self.point((t - 0.0001).max(0.0));
        let b = self.point((t + 0.0001).min(1.0));
        normalized(b - a)
    }

    /// `Curve.computeFrenetFrames(segments, closed)`.
    pub fn frenet_frames(&self, segments: usize, closed: bool) -> FrenetFrames {
        let tangents: Vec<Vec3> = (0..=segments).map(|i| self.tangent_at((i as f64) / (segments as f64))).collect();
        let mut normals = vec![Vec3::default(); segments + 1];
        let mut binormals = vec![Vec3::default(); segments + 1];
        let mut normal = Vec3::default();
        let mut min_val = f64::MAX;
        let tx = tangents[0].x.abs();
        let ty = tangents[0].y.abs();
        let tz = tangents[0].z.abs();
        if tx <= min_val {
            min_val = tx;
            normal = Vec3::new(1.0, 0.0, 0.0);
        }
        if ty <= min_val {
            min_val = ty;
            normal = Vec3::new(0.0, 1.0, 0.0);
        }
        if tz <= min_val {
            normal = Vec3::new(0.0, 0.0, 1.0);
        }
        let mut vec = normalized(cross(tangents[0], normal));
        normals[0] = cross(tangents[0], vec);
        binormals[0] = cross(tangents[0], normals[0]);
        for i in 1..=segments {
            normals[i] = normals[i - 1];
            vec = cross(tangents[i - 1], tangents[i]);
            if length(vec) > f64::EPSILON {
                vec = normalized(vec);
                let theta = dot(tangents[i - 1], tangents[i]).max(-1.0).min(1.0).acos();
                normals[i] = rotate(normals[i], vec, theta);
            }
            binormals[i] = cross(tangents[i], normals[i]);
        }
        if closed {
            let mut theta = dot(normals[0], normals[segments]).max(-1.0).min(1.0).acos() / (segments as f64);
            if dot(tangents[0], cross(normals[0], normals[segments])) > 0.0 {
                theta = -theta;
            }
            for i in 1..=segments {
                normals[i] = rotate(normals[i], tangents[i], theta * (i as f64));
                binormals[i] = cross(tangents[i], normals[i]);
            }
        }
        FrenetFrames { tangents, normals, binormals }
    }
}
