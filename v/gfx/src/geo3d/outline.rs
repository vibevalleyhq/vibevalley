//! SVG path outline sampler matching Three.js r180's `SVGLoader` and `Path.getPoints`.

use std::f64::consts::PI;

use crate::geo3d::extrude::Vec2;

#[derive(Clone, Debug, PartialEq)]
pub struct OutlineError {
    pub message: String,
}

impl std::fmt::Display for OutlineError {
    fn fmt(&self, f: &mut std::fmt::Formatter<'_>) -> std::fmt::Result {
        f.write_str(&self.message)
    }
}

impl std::error::Error for OutlineError {}

enum Curve2 {
    Line(Vec2, Vec2),
    Quadratic(Vec2, Vec2, Vec2),
    Cubic(Vec2, Vec2, Vec2, Vec2),
    Ellipse {
        center: Vec2,
        radii: Vec2,
        start: f64,
        end: f64,
        clockwise: bool,
        rotation: f64,
    },
}

impl Curve2 {
    fn point(&self, t: f64) -> Vec2 {
        match *self {
            Self::Line(a, b) => {
                if t == 1.0 {
                    return b;
                }
                (b - a) * t + a
            }
            Self::Quadratic(p0, p1, p2) => {
                let q = |a: f64, b: f64, c: f64| -> f64 {
                    let k = 1.0 - t;
                    k * k * a + 2.0 * (1.0 - t) * t * b + t * t * c
                };
                Vec2::new(q(p0.x, p1.x, p2.x), q(p0.y, p1.y, p2.y))
            }
            Self::Cubic(p0, p1, p2, p3) => {
                let c = |a: f64, b: f64, c: f64, d: f64| -> f64 {
                    let k = 1.0 - t;
                    k * k * k * a + 3.0 * k * k * t * b + 3.0 * (1.0 - t) * t * t * c + t * t * t * d
                };
                Vec2::new(c(p0.x, p1.x, p2.x, p3.x), c(p0.y, p1.y, p2.y, p3.y))
            }
            Self::Ellipse {
                center,
                radii,
                start,
                end,
                clockwise,
                rotation,
            } => {
                let two_pi = PI * 2.0;
                let mut delta = end - start;
                let same = delta.abs() < f64::EPSILON;
                while delta < 0.0 {
                    delta += two_pi;
                }
                while delta > two_pi {
                    delta -= two_pi;
                }
                if delta < f64::EPSILON {
                    delta = if same { 0.0 } else { two_pi };
                }
                if clockwise && !same {
                    delta = if delta == two_pi { -two_pi } else { delta - two_pi };
                }
                let angle = start + t * delta;
                let mut x = center.x + radii.x * angle.cos();
                let mut y = center.y + radii.y * angle.sin();
                if rotation != 0.0 {
                    let c = rotation.cos();
                    let s = rotation.sin();
                    let tx = x - center.x;
                    let ty = y - center.y;
                    x = tx * c - ty * s + center.x;
                    y = tx * s + ty * c + center.y;
                }
                Vec2::new(x, y)
            }
        }
    }
}

/// First subpath of `svg` sampled as `Path.getPoints(divisions)`.
pub fn points(svg: &str, divisions: usize) -> Result<Vec<Vec2>, OutlineError> {
    let curves = parse(svg)?;
    let mut out: Vec<Vec2> = Vec::new();
    for c in &curves {
        let resolution = match c {
            Curve2::Ellipse { .. } => divisions * 2,
            Curve2::Line(_, _) => 1,
            Curve2::Quadratic(_, _, _) | Curve2::Cubic(_, _, _, _) => divisions,
        };
        for k in 0..=resolution {
            let p = c.point((k as f64) / (resolution as f64));
            if let Some(&last) = out.last()
                && last == p
            {
                continue;
            }
            out.push(p);
        }
    }
    Ok(out)
}

fn parse(d: &str) -> Result<Vec<Curve2>, OutlineError> {
    let mut curves: Vec<Curve2> = Vec::new();
    let mut current = Vec2::new(0.0, 0.0);
    let mut point = Vec2::new(0.0, 0.0);
    let mut control = Vec2::new(0.0, 0.0);
    let mut first = Vec2::new(0.0, 0.0);
    let mut started = false;

    for (cmd_type, data) in commands(d) {
        let upper = cmd_type.to_ascii_uppercase();
        if upper == "M" && started {
            break;
        }
        let relative = cmd_type != upper;
        let numbers = floats(data, upper == "A")?;
        let v = |j: usize| -> f64 { numbers.get(j).copied().unwrap_or(0.0) };
        match upper.as_str() {
            "M" => {
                for j in (0..numbers.len()).step_by(2) {
                    point = if relative {
                        point + Vec2::new(v(j), v(j + 1))
                    } else {
                        Vec2::new(v(j), v(j + 1))
                    };
                    control = point;
                    if j == 0 {
                        current = point;
                        first = point;
                    } else {
                        curves.push(Curve2::Line(current, point));
                        current = point;
                    }
                }
                started = true;
            }
            "H" => {
                for j in 0..numbers.len() {
                    point.x = if relative { point.x + v(j) } else { v(j) };
                    control = point;
                    curves.push(Curve2::Line(current, point));
                    current = point;
                }
            }
            "V" => {
                for j in 0..numbers.len() {
                    point.y = if relative { point.y + v(j) } else { v(j) };
                    control = point;
                    curves.push(Curve2::Line(current, point));
                    current = point;
                }
            }
            "L" => {
                for j in (0..numbers.len()).step_by(2) {
                    point = if relative {
                        point + Vec2::new(v(j), v(j + 1))
                    } else {
                        Vec2::new(v(j), v(j + 1))
                    };
                    control = point;
                    curves.push(Curve2::Line(current, point));
                    current = point;
                }
            }
            "C" => {
                for j in (0..numbers.len()).step_by(6) {
                    let base = if relative { point } else { Vec2::new(0.0, 0.0) };
                    let c1 = base + Vec2::new(v(j), v(j + 1));
                    let c2 = base + Vec2::new(v(j + 2), v(j + 3));
                    let e = base + Vec2::new(v(j + 4), v(j + 5));
                    curves.push(Curve2::Cubic(current, c1, c2, e));
                    current = e;
                    control = c2;
                    point = e;
                }
            }
            "S" => {
                for j in (0..numbers.len()).step_by(4) {
                    let base = if relative { point } else { Vec2::new(0.0, 0.0) };
                    let c1 = Vec2::new(2.0 * point.x - control.x, 2.0 * point.y - control.y);
                    let c2 = base + Vec2::new(v(j), v(j + 1));
                    let e = base + Vec2::new(v(j + 2), v(j + 3));
                    curves.push(Curve2::Cubic(current, c1, c2, e));
                    current = e;
                    control = c2;
                    point = e;
                }
            }
            "Q" => {
                for j in (0..numbers.len()).step_by(4) {
                    let base = if relative { point } else { Vec2::new(0.0, 0.0) };
                    let c = base + Vec2::new(v(j), v(j + 1));
                    let e = base + Vec2::new(v(j + 2), v(j + 3));
                    curves.push(Curve2::Quadratic(current, c, e));
                    current = e;
                    control = c;
                    point = e;
                }
            }
            "T" => {
                for j in (0..numbers.len()).step_by(2) {
                    let c = Vec2::new(2.0 * point.x - control.x, 2.0 * point.y - control.y);
                    let e = if relative {
                        point + Vec2::new(v(j), v(j + 1))
                    } else {
                        Vec2::new(v(j), v(j + 1))
                    };
                    curves.push(Curve2::Quadratic(current, c, e));
                    current = e;
                    control = c;
                    point = e;
                }
            }
            "A" => {
                for j in (0..numbers.len()).step_by(7) {
                    let end = if relative {
                        point + Vec2::new(v(j + 5), v(j + 6))
                    } else {
                        Vec2::new(v(j + 5), v(j + 6))
                    };
                    if if relative { v(j + 5) == 0.0 && v(j + 6) == 0.0 } else { end == point } {
                        continue;
                    }
                    let start = point;
                    point = end;
                    control = point;
                    arc(&mut curves, &mut current, v(j), v(j + 1), v(j + 2), v(j + 3), v(j + 4), start, end);
                }
            }
            "Z" => {
                point = first;
                current = first;
            }
            _ => {
                return Err(OutlineError {
                    message: format!("svg path: command {cmd_type} is not one this reads"),
                });
            }
        }
    }
    Ok(curves)
}

#[allow(clippy::too_many_arguments)]
fn arc(curves: &mut Vec<Curve2>, current: &mut Vec2, rx0: f64, ry0: f64, rotation_deg: f64, large: f64, sweep: f64, start: Vec2, end: Vec2) {
    if rx0 == 0.0 || ry0 == 0.0 {
        curves.push(Curve2::Line(*current, end));
        *current = end;
        return;
    }
    let rot = rotation_deg * PI / 180.0;
    let mut rx = rx0.abs();
    let mut ry = ry0.abs();
    let dx2 = (start.x - end.x) / 2.0;
    let dy2 = (start.y - end.y) / 2.0;
    let x1p = rot.cos() * dx2 + rot.sin() * dy2;
    let y1p = -rot.sin() * dx2 + rot.cos() * dy2;
    let mut rxs = rx * rx;
    let mut rys = ry * ry;
    let x1ps = x1p * x1p;
    let y1ps = y1p * y1p;
    let cr = x1ps / rxs + y1ps / rys;
    if cr > 1.0 {
        let s = cr.sqrt();
        rx = s * rx;
        ry = s * ry;
        rxs = rx * rx;
        rys = ry * ry;
    }
    let dq = rxs * y1ps + rys * x1ps;
    let pq = (rxs * rys - dq) / dq;
    let mut q = pq.max(0.0).sqrt();
    if large == sweep {
        q = -q;
    }
    let cxp = q * rx * y1p / ry;
    let cyp = -q * ry * x1p / rx;
    let cx = rot.cos() * cxp - rot.sin() * cyp + (start.x + end.x) / 2.0;
    let cy = rot.sin() * cxp + rot.cos() * cyp + (start.y + end.y) / 2.0;
    let theta = angle(1.0, 0.0, (x1p - cxp) / rx, (y1p - cyp) / ry);
    let delta = angle((x1p - cxp) / rx, (y1p - cyp) / ry, (-x1p - cxp) / rx, (-y1p - cyp) / ry) % (PI * 2.0);
    let e = Curve2::Ellipse {
        center: Vec2::new(cx, cy),
        radii: Vec2::new(rx, ry),
        start: theta,
        end: theta + delta,
        clockwise: sweep == 0.0,
        rotation: rot,
    };
    if !curves.is_empty() {
        let p = e.point(0.0);
        if p != *current {
            curves.push(Curve2::Line(*current, p));
            *current = p;
        }
    }
    *current = e.point(1.0);
    curves.push(e);
}

fn angle(ux: f64, uy: f64, vx: f64, vy: f64) -> f64 {
    let d = ux * vx + uy * vy;
    let len = (ux * ux + uy * uy).sqrt() * (vx * vx + vy * vy).sqrt();
    let mut a = (d / len).min(1.0).max(-1.0).acos();
    if ux * vy - uy * vx < 0.0 {
        a = -a;
    }
    a
}

fn commands(d: &str) -> Vec<(String, &str)> {
    let mut out = Vec::new();
    let mut start: Option<(usize, usize)> = None;
    let mut letter = String::new();
    for (idx, c) in d.char_indices() {
        if c.is_alphabetic() && c != 'e' && c != 'E' {
            if let Some((_, after)) = start {
                out.push((std::mem::take(&mut letter), &d[after..idx]));
            }
            start = Some((idx, idx + c.len_utf8()));
            letter = c.to_string();
        }
    }
    if let Some((_, after)) = start {
        out.push((letter, &d[after..]));
    }
    out
}

fn floats(s: &str, arc: bool) -> Result<Vec<f64>, OutlineError> {
    let mut out = Vec::new();
    let chars = s.as_bytes();
    let mut i = 0usize;
    while i < chars.len() {
        let c = chars[i];
        if c == b' ' || c == b'\t' || c == b'\n' || c == b'\r' || c == b',' {
            i += 1;
            continue;
        }
        if arc && (out.len() % 7 == 3 || out.len() % 7 == 4) && (c == b'0' || c == b'1') {
            out.push(if c == b'1' { 1.0 } else { 0.0 });
            i += 1;
            continue;
        }
        let mut j = i;
        if chars[j] == b'+' || chars[j] == b'-' {
            j += 1;
        }
        let mut digits = false;
        let mut dot = false;
        while j < chars.len() {
            let d = chars[j];
            if d.is_ascii_digit() {
                digits = true;
            } else if d == b'.' && !dot {
                dot = true;
            } else {
                break;
            }
            j += 1;
        }
        if j < chars.len() && (chars[j] == b'e' || chars[j] == b'E') && digits {
            let mut k = j + 1;
            if k < chars.len() && (chars[k] == b'+' || chars[k] == b'-') {
                k += 1;
            }
            if k < chars.len() && chars[k].is_ascii_digit() {
                j = k;
                while j < chars.len() && chars[j].is_ascii_digit() {
                    j += 1;
                }
            }
        }
        let parsed = if digits {
            std::str::from_utf8(&chars[i..j]).ok().and_then(|num| num.parse::<f64>().ok())
        } else {
            None
        };
        let Some(v) = parsed else {
            return Err(OutlineError {
                message: format!("svg path: {s} is not a list of numbers"),
            });
        };
        out.push(v);
        i = j;
    }
    Ok(out)
}
