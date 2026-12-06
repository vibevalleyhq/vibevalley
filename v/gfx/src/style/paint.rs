use std::f64::consts::PI;

use crate::style::css::{Color, Length, StyleError, Token, ValueReader, named_color};

/// A gradient stop as written: a colour and an optional position along the gradient line.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct StopSpec {
    pub color: Color,
    pub position: Option<Length>,
}

/// The size of a radial gradient's ending shape.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum RadialSize {
    FarthestCorner,
    FarthestSide,
    ClosestCorner,
    ClosestSide,
    Explicit(Length, Option<Length>),
}

/// A CSS gradient as written.
#[derive(Clone, Debug, PartialEq)]
pub enum GradientSpec {
    Linear {
        angle: f64,
        stops: Vec<StopSpec>,
    },
    Radial {
        circle: bool,
        size: RadialSize,
        center: [Length; 2],
        stops: Vec<StopSpec>,
    },
}

/// A resolved stop: its offset `0.0..=1.0` on the gradient line and its colour.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Stop {
    pub offset: f64,
    pub color: Color,
}

/// A gradient or solid paint resolved over a box.
#[derive(Clone, Debug, PartialEq)]
pub enum Paint {
    Color(Color),
    Linear { start: (f64, f64), end: (f64, f64), stops: Vec<Stop> },
    Radial { center: (f64, f64), radius: (f64, f64), stops: Vec<Stop> },
}

/// A box shadow, or the shadow of a `drop-shadow()` filter.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Shadow {
    pub x: f64,
    pub y: f64,
    pub blur: f64,
    pub spread: f64,
    pub color: Color,
    pub inset: bool,
}

impl<'a> ValueReader<'a> {
    pub fn gradient(&self, t: &Token) -> Result<GradientSpec, StyleError> {
        let Token::Function(name, groups) = t else {
            return Err(self.fail("expected a gradient"));
        };
        match name.as_str() {
            "linear-gradient" => {
                let mut slice = groups.as_slice();
                let mut angle = PI; // to bottom
                if let Some(first) = slice.first() {
                    if first.len() == 1 && matches!(first[0], Token::Number(_, _)) {
                        angle = self.angle(&first[0])?;
                        slice = &slice[1..];
                    } else if matches!(first.first(), Some(Token::Ident(s)) if s == "to") {
                        let mut sides: Vec<&str> = first[1..]
                            .iter()
                            .filter_map(|tok| match tok {
                                Token::Ident(s) => Some(s.as_str()),
                                _ => None,
                            })
                            .collect();
                        sides.sort_unstable();
                        sides.dedup();
                        angle = match sides.as_slice() {
                            ["top"] => 0.0,
                            ["right"] => PI / 2.0,
                            ["bottom"] => PI,
                            ["left"] => 3.0 * PI / 2.0,
                            _ => return Err(self.fail("corner gradients are not supported")),
                        };
                        slice = &slice[1..];
                    }
                }
                Ok(GradientSpec::Linear {
                    angle,
                    stops: self.stops(slice)?,
                })
            }
            "radial-gradient" => {
                let mut slice = groups.as_slice();
                let mut circle = false;
                let mut size = RadialSize::FarthestCorner;
                let mut center = [Length::Percent(50.0), Length::Percent(50.0)];
                if let Some(first) = slice.first()
                    && !first.is_empty()
                    && !is_stop(first)
                {
                    let mut rest = first.as_slice();
                    let mut lengths = Vec::new();
                    while let Some(tok) = rest.first() {
                        if matches!(tok, Token::Ident(s) if s == "at") {
                            break;
                        }
                        match tok {
                            Token::Ident(s) if s == "circle" => circle = true,
                            Token::Ident(s) if s == "ellipse" => circle = false,
                            Token::Ident(s) if s == "farthest-corner" => {
                                size = RadialSize::FarthestCorner;
                            }
                            Token::Ident(s) if s == "farthest-side" => {
                                size = RadialSize::FarthestSide;
                            }
                            Token::Ident(s) if s == "closest-corner" => {
                                size = RadialSize::ClosestCorner;
                            }
                            Token::Ident(s) if s == "closest-side" => {
                                size = RadialSize::ClosestSide;
                            }
                            _ => lengths.push(self.length(tok, false, true)?),
                        }
                        rest = &rest[1..];
                    }
                    if !lengths.is_empty() {
                        size = RadialSize::Explicit(lengths[0], lengths.get(1).copied());
                    }
                    if matches!(rest.first(), Some(Token::Ident(s)) if s == "at") {
                        center = self.position(&rest[1..])?;
                    }
                    slice = &slice[1..];
                }
                Ok(GradientSpec::Radial {
                    circle,
                    size,
                    center,
                    stops: self.stops(slice)?,
                })
            }
            _ => Err(self.fail(format!("{name}() is not supported"))),
        }
    }

    fn stops(&self, groups: &[Vec<Token>]) -> Result<Vec<StopSpec>, StyleError> {
        let mut out = Vec::new();
        for g in groups {
            let Some(first) = g.first() else {
                continue;
            };
            let color = self.color(first)?;
            if g.len() == 1 {
                out.push(StopSpec { color, position: None });
            }
            for t in &g[1..] {
                out.push(StopSpec {
                    color,
                    position: Some(self.length(t, false, true)?),
                });
            }
        }
        if out.len() < 2 {
            return Err(self.fail("a gradient needs two stops"));
        }
        Ok(out)
    }

    /// Parses a position `x y` with keywords (`center`, `left`, `right`, `top`, `bottom`).
    pub fn position(&self, tokens: &[Token]) -> Result<[Length; 2], StyleError> {
        let mut x: Option<Length> = None;
        let mut y: Option<Length> = None;
        for t in tokens {
            match t {
                Token::Ident(s) if s == "left" => x = Some(Length::Percent(0.0)),
                Token::Ident(s) if s == "right" => x = Some(Length::Percent(100.0)),
                Token::Ident(s) if s == "top" => y = Some(Length::Percent(0.0)),
                Token::Ident(s) if s == "bottom" => y = Some(Length::Percent(100.0)),
                Token::Ident(s) if s == "center" => {
                    if x.is_none() {
                        x = Some(Length::Percent(50.0));
                    } else {
                        y = Some(Length::Percent(50.0));
                    }
                }
                _ => {
                    if x.is_none() {
                        x = Some(self.length(t, false, true)?);
                    } else {
                        y = Some(self.length(t, false, true)?);
                    }
                }
            }
        }
        Ok([x.unwrap_or(Length::Percent(50.0)), y.unwrap_or(Length::Percent(50.0))])
    }

    /// One shadow of a list: `[inset] x y [blur [spread]] color`.
    pub fn shadow(&self, group: &[Token]) -> Result<Shadow, StyleError> {
        let mut lengths = Vec::new();
        let mut color = Color::BLACK;
        let mut inset = false;
        for t in group {
            match t {
                Token::Ident(s) if s == "inset" => inset = true,
                Token::Number(_, _) => {
                    let Length::Px(v) = self.length(t, false, false)? else {
                        return Err(self.fail("shadow lengths must be px"));
                    };
                    lengths.push(v);
                }
                _ => color = self.color(t)?,
            }
        }
        if !(2..=4).contains(&lengths.len()) {
            return Err(self.fail("a shadow needs 2 to 4 lengths"));
        }
        Ok(Shadow {
            x: lengths[0],
            y: lengths[1],
            blur: if lengths.len() > 2 { lengths[2].max(0.0) } else { 0.0 },
            spread: if lengths.len() > 3 { lengths[3] } else { 0.0 },
            color,
            inset,
        })
    }
}

fn is_stop(group: &[Token]) -> bool {
    let Some(t) = group.first() else {
        return false;
    };
    match t {
        Token::Hash(_) => true,
        Token::Function(name, _) if matches!(name.as_str(), "rgb" | "rgba" | "hsl" | "hsla") => true,
        Token::Ident(name) => named_color(name).is_some(),
        _ => false,
    }
}

impl GradientSpec {
    /// Resolves this gradient over a box of `(width, height)`, with `font_size` for `em` lengths.
    pub fn paint(&self, width: f64, height: f64, font_size: f64) -> Paint {
        match self {
            Self::Linear { angle, stops } => {
                let dx = angle.sin();
                let dy = -angle.cos();
                let length = (width * dx).abs() + (height * dy).abs();
                let cx = width / 2.0;
                let cy = height / 2.0;
                let start = (cx - dx * length / 2.0, cy - dy * length / 2.0);
                let end = (cx + dx * length / 2.0, cy + dy * length / 2.0);
                Paint::Linear {
                    start,
                    end,
                    stops: resolve_stops(stops, length, font_size),
                }
            }
            Self::Radial { circle, size, center, stops } => {
                let cx = center[0].resolve(font_size, Some(width)).unwrap_or(0.0);
                let cy = center[1].resolve(font_size, Some(height)).unwrap_or(0.0);
                let left = cx;
                let right = width - cx;
                let top = cy;
                let bottom = height - cy;
                let near_x = left.abs().min(right.abs());
                let far_x = left.abs().max(right.abs());
                let near_y = top.abs().min(bottom.abs());
                let far_y = top.abs().max(bottom.abs());
                let (mut rw, mut rh) = match *size {
                    RadialSize::Explicit(a, b) => {
                        let rx = a.resolve(font_size, Some(width)).unwrap_or(0.0);
                        let ry = if *circle {
                            rx
                        } else {
                            b.and_then(|l| l.resolve(font_size, Some(height))).unwrap_or(rx)
                        };
                        (rx, ry)
                    }
                    RadialSize::FarthestSide => {
                        if *circle {
                            let m = far_x.max(far_y);
                            (m, m)
                        } else {
                            (far_x, far_y)
                        }
                    }
                    RadialSize::ClosestSide => {
                        if *circle {
                            let m = near_x.min(near_y);
                            (m, m)
                        } else {
                            (near_x, near_y)
                        }
                    }
                    RadialSize::FarthestCorner | RadialSize::ClosestCorner => {
                        let (x, y) = if matches!(size, RadialSize::FarthestCorner) {
                            (far_x, far_y)
                        } else {
                            (near_x, near_y)
                        };
                        if *circle {
                            let h = x.hypot(y);
                            (h, h)
                        } else {
                            (x * 2.0_f64.sqrt(), y * 2.0_f64.sqrt())
                        }
                    }
                };
                rw = rw.max(1e-3);
                rh = rh.max(1e-3);
                Paint::Radial {
                    center: (cx, cy),
                    radius: (rw, rh),
                    stops: resolve_stops(stops, rw, font_size),
                }
            }
        }
    }
}

fn resolve_stops(specs: &[StopSpec], length: f64, font_size: f64) -> Vec<Stop> {
    let mut offsets: Vec<Option<f64>> = specs
        .iter()
        .map(|s| {
            s.position
                .and_then(|p| p.resolve(font_size, Some(length)))
                .map(|px| if length > 0.0 { px / length } else { 0.0 })
        })
        .collect();
    if offsets[0].is_none() {
        offsets[0] = Some(0.0);
    }
    let last_idx = offsets.len() - 1;
    if offsets[last_idx].is_none() {
        offsets[last_idx] = Some(1.0);
    }
    let mut last = offsets[0].unwrap();
    for slot in &mut offsets {
        if let Some(o) = *slot {
            last = last.max(o);
            *slot = Some(last);
        }
    }
    let mut i = 0;
    while i < offsets.len() {
        if offsets[i].is_none() {
            let a = i - 1;
            let mut b = i;
            while offsets[b].is_none() {
                b += 1;
            }
            let oa = offsets[a].unwrap();
            let ob = offsets[b].unwrap();
            for (k, slot) in offsets.iter_mut().enumerate().take(b).skip(i) {
                *slot = Some(oa + (ob - oa) * ((k - a) as f64) / ((b - a) as f64));
            }
            i = b;
        }
        i += 1;
    }
    let resolved: Vec<Stop> = specs
        .iter()
        .zip(offsets)
        .map(|(spec, off)| Stop {
            offset: off.unwrap(),
            color: spec.color,
        })
        .collect();
    premultiplied(&resolved)
}

fn premultiplied(stops: &[Stop]) -> Vec<Stop> {
    if stops.len() <= 1 {
        return stops.to_vec();
    }
    let mut out = vec![stops[0]];
    for pair in stops.windows(2) {
        let a = pair[0];
        let b = pair[1];
        if a.color.a != b.color.a && b.offset > a.offset {
            for k in 1..8 {
                let u = (k as f64) / 8.0;
                let alpha = a.color.a + (b.color.a - a.color.a) * u;
                let channel = |x: f64, y: f64| -> f64 {
                    if alpha > 0.0 {
                        (x * a.color.a + (y * b.color.a - x * a.color.a) * u) / alpha
                    } else {
                        0.0
                    }
                };
                let c = Color::new(
                    channel(a.color.r, b.color.r),
                    channel(a.color.g, b.color.g),
                    channel(a.color.b, b.color.b),
                    alpha,
                );
                out.push(Stop {
                    offset: a.offset + (b.offset - a.offset) * u,
                    color: c,
                });
            }
        }
        out.push(b);
    }
    for i in 0..out.len() {
        if out[i].color.a == 0.0 {
            let n = if i > 0 { out[i - 1].color } else { out[(out.len() - 1).min(i + 1)].color };
            out[i].color = Color::new(n.r, n.g, n.b, 0.0);
        }
    }
    out
}
