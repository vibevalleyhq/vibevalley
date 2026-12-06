//! Typed property values, paints, filters, shadows, and error types for the 2D scene tree.

use std::fmt;

use v_gfx::style::css::{Color as StyleColor, Length as StyleLength};
use v_gfx::style::paint::{GradientSpec as StyleGradientSpec, Paint as StylePaint, RadialSize as StyleRadialSize, StopSpec as StyleStopSpec};

use crate::scene::nodes_generated::{HandKind, LengthUnit, PaintTag, SceneFilterKind};

/// Error raised by boundary or scene-graph validation failures.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SceneError(pub String);

impl fmt::Display for SceneError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        f.write_str(&self.0)
    }
}

impl std::error::Error for SceneError {}

/// An sRGB colour with straight alpha, each channel in `0.0..=1.0`.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct UIColor {
    pub r: f64,
    pub g: f64,
    pub b: f64,
    pub a: f64,
}

impl UIColor {
    pub const TRANSPARENT: Self = Self::new(0.0, 0.0, 0.0, 0.0);
    pub const BLACK: Self = Self::new(0.0, 0.0, 0.0, 1.0);

    #[inline]
    pub const fn new(r: f64, g: f64, b: f64, a: f64) -> Self {
        Self { r, g, b, a }
    }

    #[inline]
    pub fn with_alpha(self, k: f64) -> Self {
        Self {
            r: self.r,
            g: self.g,
            b: self.b,
            a: self.a * k,
        }
    }

    pub fn css_text(self) -> String {
        StyleColor::new(self.r, self.g, self.b, self.a).css_text()
    }
}

/// A CSS length — reuses `v_gfx::style::css::Length` directly (zero mirror type).
pub type UILength = StyleLength;

/// A gradient stop specification.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct UIStopSpec {
    pub color: UIColor,
    pub position: Option<UILength>,
}

/// Ending shape size for a radial gradient — reuses `v_gfx::style::paint::RadialSize` directly.
pub type UIRadialSize = StyleRadialSize;

/// A CSS gradient as authored.
#[derive(Debug, Clone, PartialEq)]
pub enum UIGradientSpec {
    Linear {
        angle: f64,
        stops: Vec<UIStopSpec>,
    },
    Radial {
        circle: bool,
        size: UIRadialSize,
        center: [UILength; 2],
        stops: Vec<UIStopSpec>,
    },
}

impl UIGradientSpec {
    pub fn to_style(&self) -> StyleGradientSpec {
        match self {
            Self::Linear { angle, stops } => StyleGradientSpec::Linear {
                angle: *angle,
                stops: stops
                    .iter()
                    .map(|s| StyleStopSpec {
                        color: StyleColor::new(s.color.r, s.color.g, s.color.b, s.color.a),
                        position: s.position,
                    })
                    .collect(),
            },
            Self::Radial { circle, size, center, stops } => StyleGradientSpec::Radial {
                circle: *circle,
                size: *size,
                center: *center,
                stops: stops
                    .iter()
                    .map(|s| StyleStopSpec {
                        color: StyleColor::new(s.color.r, s.color.g, s.color.b, s.color.a),
                        position: s.position,
                    })
                    .collect(),
            },
        }
    }

    pub fn resolve_paint(&self, width: f64, height: f64, font_size: f64) -> StylePaint {
        self.to_style().paint(width, height, font_size)
    }
}

/// A box shadow or drop-shadow filter.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct UIShadow {
    pub x: f64,
    pub y: f64,
    pub blur: f64,
    pub spread: f64,
    pub color: UIColor,
    pub inset: bool,
}

/// A hand-drawn fill over a node's shape.
#[derive(Debug, Clone, Copy, PartialEq)]
pub enum HandPaint {
    Hatch {
        color: UIColor,
        spacing: f64,
        length: f64,
        width: f64,
        direction: f64,
        tone: f64,
        opacity: f64,
        seed: f64,
    },
    Wash {
        color: UIColor,
        opacity: f64,
        granulation: f64,
        edge: f64,
        seed: f64,
    },
    Grained {
        color: UIColor,
        grain: UIColor,
        alpha: f64,
        density: f64,
        size: f64,
        seed: f64,
    },
}

impl HandPaint {
    pub fn color(self) -> UIColor {
        match self {
            Self::Hatch { color, .. } | Self::Wash { color, .. } | Self::Grained { color, .. } => color,
        }
    }

    pub fn numbers(self) -> Vec<f64> {
        match self {
            Self::Hatch {
                color: c,
                spacing,
                length,
                width,
                direction,
                tone,
                opacity,
                seed,
            } => vec![c.r, c.g, c.b, c.a, spacing, length, width, direction, tone, opacity, seed],
            Self::Wash {
                color: c,
                opacity,
                granulation,
                edge,
                seed,
            } => vec![c.r, c.g, c.b, c.a, opacity, granulation, edge, seed],
            Self::Grained {
                color: c,
                grain: g,
                alpha,
                density,
                size,
                seed,
            } => vec![c.r, c.g, c.b, c.a, g.r, g.g, g.b, g.a, alpha, density, size, seed],
        }
    }

    pub const fn kind(self) -> HandKind {
        match self {
            Self::Hatch { .. } => HandKind::Hatch,
            Self::Wash { .. } => HandKind::Wash,
            Self::Grained { .. } => HandKind::Grained,
        }
    }

    pub const fn count(kind: HandKind) -> usize {
        match kind {
            HandKind::Hatch => 11,
            HandKind::Wash => 8,
            HandKind::Grained => 12,
        }
    }

    pub fn make(kind: HandKind, v: &[f64]) -> Option<Self> {
        if v.len() < Self::count(kind) {
            return None;
        }
        let col = |i: usize| UIColor::new(v[i], v[i + 1], v[i + 2], v[i + 3]);
        Some(match kind {
            HandKind::Hatch => Self::Hatch {
                color: col(0),
                spacing: v[4],
                length: v[5],
                width: v[6],
                direction: v[7],
                tone: v[8],
                opacity: v[9],
                seed: v[10],
            },
            HandKind::Wash => Self::Wash {
                color: col(0),
                opacity: v[4],
                granulation: v[5],
                edge: v[6],
                seed: v[7],
            },
            HandKind::Grained => Self::Grained {
                color: col(0),
                grain: col(4),
                alpha: v[8],
                density: v[9],
                size: v[10],
                seed: v[11],
            },
        })
    }
}

/// A look-keyed paint inside `ScenePaint::ByLook`.
#[derive(Debug, Clone, PartialEq)]
pub struct LookPaint {
    pub look: String,
    pub paint: ScenePaint,
}

/// How a shape or text is filled.
#[derive(Debug, Clone, PartialEq)]
pub enum ScenePaint {
    Color(UIColor),
    Gradient(UIGradientSpec),
    Tile((f64, f64), Box<ScenePaint>),
    Layers(Vec<ScenePaint>),
    Hand(HandPaint),
    ByLook(Vec<LookPaint>),
}

impl ScenePaint {
    pub fn is_clear(&self) -> bool {
        match self {
            Self::Color(c) => c.a <= 0.0,
            Self::Gradient(UIGradientSpec::Linear { stops, .. }) | Self::Gradient(UIGradientSpec::Radial { stops, .. }) => {
                stops.iter().all(|s| s.color.a <= 0.0)
            }
            Self::Tile((w, h), p) => *w <= 0.0 || *h <= 0.0 || p.is_clear(),
            Self::Layers(ps) => ps.iter().all(Self::is_clear),
            Self::Hand(h) => h.color().a <= 0.0,
            Self::ByLook(ps) => ps.iter().all(|lp| lp.paint.is_clear()),
        }
    }

    pub fn is_finite(&self) -> bool {
        let ok = |l: Option<UILength>| l.map_or(true, UILength::is_finite);
        match self {
            Self::Color(c) => c.r.is_finite() && c.g.is_finite() && c.b.is_finite() && c.a.is_finite(),
            Self::Gradient(UIGradientSpec::Linear { angle, stops }) => angle.is_finite() && stops.iter().all(|s| ok(s.position)),
            Self::Gradient(UIGradientSpec::Radial { size, center, stops, .. }) => {
                if let UIRadialSize::Explicit(a, b) = size
                    && (!a.is_finite() || !ok(*b))
                {
                    return false;
                }
                center.iter().all(|c| c.is_finite()) && stops.iter().all(|s| ok(s.position))
            }
            Self::Tile((w, h), p) => w.is_finite() && h.is_finite() && p.is_finite(),
            Self::Layers(ps) => ps.iter().all(Self::is_finite),
            Self::Hand(h) => h.numbers().into_iter().all(f64::is_finite),
            Self::ByLook(ps) => ps.iter().all(|lp| lp.paint.is_finite()),
        }
    }

    pub fn given(&self, look: &str) -> Self {
        match self {
            Self::ByLook(ps) => {
                let picked = ps
                    .iter()
                    .find(|p| p.look == look)
                    .or_else(|| ps.iter().find(|p| p.look == "default"))
                    .or_else(|| ps.first());
                picked.map(|p| p.paint.given(look)).unwrap_or(Self::Color(UIColor::TRANSPARENT))
            }
            Self::Layers(ps) => Self::Layers(ps.iter().map(|p| p.given(look)).collect()),
            Self::Tile(sz, p) => Self::Tile(*sz, Box::new(p.given(look))),
            Self::Color(_) | Self::Gradient(_) | Self::Hand(_) => self.clone(),
        }
    }

    pub fn bottom_up(&self) -> Vec<ScenePaint> {
        match self {
            Self::Layers(ps) => ps.iter().rev().flat_map(Self::bottom_up).collect(),
            _ => vec![self.clone()],
        }
    }

    pub fn resolved(&self, box_rect: crate::scene::paint::RectF64) -> StylePaint {
        match self {
            Self::Color(c) => StylePaint::Color(StyleColor::new(c.r, c.g, c.b, c.a)),
            Self::Gradient(g) => {
                let p = g.resolve_paint(box_rect.w, box_rect.h, 16.0);
                match p {
                    StylePaint::Color(c) => StylePaint::Color(c),
                    StylePaint::Linear { start, end, stops } => StylePaint::Linear {
                        start: (start.0 + box_rect.x, start.1 + box_rect.y),
                        end: (end.0 + box_rect.x, end.1 + box_rect.y),
                        stops,
                    },
                    StylePaint::Radial { center, radius, stops } => StylePaint::Radial {
                        center: (center.0 + box_rect.x, center.1 + box_rect.y),
                        radius,
                        stops,
                    },
                }
            }
            Self::Tile((w, h), inner) => inner.resolved(crate::scene::paint::RectF64::new(box_rect.x, box_rect.y, *w, *h)),
            Self::Layers(ps) => ps
                .first()
                .map(|p| p.resolved(box_rect))
                .unwrap_or(StylePaint::Color(StyleColor::new(0.0, 0.0, 0.0, 0.0))),
            Self::Hand(h) => {
                let c = h.color();
                StylePaint::Color(StyleColor::new(c.r, c.g, c.b, c.a))
            }
            Self::ByLook(ps) => ps
                .first()
                .map(|lp| lp.paint.resolved(box_rect))
                .unwrap_or(StylePaint::Color(StyleColor::new(0.0, 0.0, 0.0, 0.0))),
        }
    }

    /// Decodes a binary paint encoding written by `@dolly/graphics/2d`'s `paint.ts`.
    pub fn decoded(v: &[f64]) -> Self {
        let mut at = 0usize;
        Self::read(v, &mut at).unwrap_or(Self::Color(UIColor::TRANSPARENT))
    }

    pub fn encoded(&self) -> Vec<f64> {
        let mut out = Vec::new();
        self.write_encoded(&mut out);
        out
    }

    fn write_encoded(&self, out: &mut Vec<f64>) {
        let write_length = |l: Option<UILength>, out: &mut Vec<f64>| match l {
            None => {
                out.push(LengthUnit::None as i32 as f64);
                out.push(0.0);
            }
            Some(UILength::Px(x)) => {
                out.push(LengthUnit::Px as i32 as f64);
                out.push(x);
            }
            Some(UILength::Percent(x)) => {
                out.push(LengthUnit::Percent as i32 as f64);
                out.push(x);
            }
            Some(UILength::Em(x)) | Some(UILength::Rem(x)) => {
                out.push(LengthUnit::Px as i32 as f64);
                out.push(x);
            }
            Some(UILength::Auto) => {
                out.push(LengthUnit::None as i32 as f64);
                out.push(0.0);
            }
        };
        let write_stops = |stops: &[UIStopSpec], out: &mut Vec<f64>| {
            out.push(stops.len() as f64);
            for s in stops {
                out.push(s.color.r);
                out.push(s.color.g);
                out.push(s.color.b);
                out.push(s.color.a);
                write_length(s.position, out);
            }
        };
        match self {
            Self::Color(c) => {
                out.push(PaintTag::Color as i32 as f64);
                out.push(c.r);
                out.push(c.g);
                out.push(c.b);
                out.push(c.a);
            }
            Self::Gradient(UIGradientSpec::Linear { angle, stops }) => {
                out.push(PaintTag::Linear as i32 as f64);
                out.push(*angle * 180.0 / std::f64::consts::PI);
                write_stops(stops, out);
            }
            Self::Gradient(UIGradientSpec::Radial { circle, size, center, stops }) => {
                out.push(PaintTag::Radial as i32 as f64);
                out.push(if *circle { 1.0 } else { 0.0 });
                match size {
                    UIRadialSize::Explicit(rx, ry) => {
                        out.push(1.0);
                        write_length(Some(*rx), out);
                        write_length(*ry, out);
                    }
                    _ => {
                        out.push(0.0);
                        write_length(None, out);
                        write_length(None, out);
                    }
                }
                write_length(Some(center[0]), out);
                write_length(Some(center[1]), out);
                write_stops(stops, out);
            }
            Self::Tile((w, h), inner) => {
                out.push(PaintTag::Tile as i32 as f64);
                out.push(*w);
                out.push(*h);
                inner.write_encoded(out);
            }
            Self::Layers(ps) => {
                out.push(PaintTag::Layers as i32 as f64);
                out.push(ps.len() as f64);
                for p in ps {
                    p.write_encoded(out);
                }
            }
            Self::Hand(h) => {
                out.push(PaintTag::Hand as i32 as f64);
                out.push(h.kind() as i32 as f64);
                out.extend(h.numbers());
            }
            Self::ByLook(ps) => {
                out.push(PaintTag::ByLook as i32 as f64);
                out.push(ps.len() as f64);
                for lp in ps {
                    let units: Vec<u16> = lp.look.encode_utf16().collect();
                    out.push(units.len() as f64);
                    for u in units {
                        out.push(u as f64);
                    }
                    lp.paint.write_encoded(out);
                }
            }
        }
    }

    fn read(v: &[f64], at: &mut usize) -> Option<Self> {
        let next = |at: &mut usize| -> Option<f64> {
            let val = *v.get(*at)?;
            *at += 1;
            Some(val)
        };
        let exact_i32 = |x: f64| -> Option<i32> {
            if x.is_finite() && x.fract() == 0.0 && x >= i32::MIN as f64 && x <= i32::MAX as f64 {
                Some(x as i32)
            } else {
                None
            }
        };
        let read_length = |at: &mut usize| -> Option<Option<UILength>> {
            let code = next(at)?;
            let unit = LengthUnit::from_i32(exact_i32(code)?)?;
            let x = next(at)?;
            Some(match unit {
                LengthUnit::None => None,
                LengthUnit::Px => Some(UILength::Px(x)),
                LengthUnit::Percent => Some(UILength::Percent(x)),
            })
        };
        let read_stops = |at: &mut usize| -> Option<Vec<UIStopSpec>> {
            let count = next(at)?;
            if !(count >= 1.0 && count.is_finite()) {
                return None;
            }
            let n = count as usize;
            let mut out = Vec::with_capacity(n.min(1024));
            for _ in 0..n {
                let r = next(at)?;
                let g = next(at)?;
                let b = next(at)?;
                let a = next(at)?;
                let pos = read_length(at)?;
                out.push(UIStopSpec {
                    color: UIColor::new(r, g, b, a),
                    position: pos,
                });
            }
            Some(out)
        };

        let code = next(at)?;
        let tag = PaintTag::from_i32(exact_i32(code)?)?;
        match tag {
            PaintTag::Color => {
                let r = next(at)?;
                let g = next(at)?;
                let b = next(at)?;
                let a = next(at)?;
                Some(Self::Color(UIColor::new(r, g, b, a)))
            }
            PaintTag::Linear => {
                let angle = next(at)?;
                let stops = read_stops(at)?;
                Some(Self::Gradient(UIGradientSpec::Linear {
                    angle: angle * std::f64::consts::PI / 180.0,
                    stops,
                }))
            }
            PaintTag::Radial => {
                let circle = next(at)?;
                let mode = next(at)?;
                let rx = read_length(at)?;
                let ry = read_length(at)?;
                let cx = read_length(at)?;
                let cy = read_length(at)?;
                let stops = read_stops(at)?;
                let size = if mode == 1.0 {
                    UIRadialSize::Explicit(rx.unwrap_or(UILength::Px(0.0)), if circle == 1.0 { None } else { ry })
                } else {
                    UIRadialSize::FarthestCorner
                };
                Some(Self::Gradient(UIGradientSpec::Radial {
                    circle: circle == 1.0,
                    size,
                    center: [cx.unwrap_or(UILength::Percent(50.0)), cy.unwrap_or(UILength::Percent(50.0))],
                    stops,
                }))
            }
            PaintTag::Tile => {
                let w = next(at)?;
                let h = next(at)?;
                let p = Self::read(v, at)?;
                Some(Self::Tile((w, h), Box::new(p)))
            }
            PaintTag::Layers => {
                let count = next(at)?;
                if !(count >= 0.0 && count.is_finite()) {
                    return None;
                }
                let n = count as usize;
                let mut layers = Vec::with_capacity(n.min(1024));
                for _ in 0..n {
                    layers.push(Self::read(v, at)?);
                }
                Some(Self::Layers(layers))
            }
            PaintTag::Hand => {
                let code = next(at)?;
                let kind = HandKind::from_i32(exact_i32(code)?)?;
                let count = HandPaint::count(kind);
                let mut xs = Vec::with_capacity(count);
                for _ in 0..count {
                    xs.push(next(at)?);
                }
                HandPaint::make(kind, &xs).map(Self::Hand)
            }
            PaintTag::ByLook => {
                let count = next(at)?;
                if !(count >= 0.0 && count.is_finite()) {
                    return None;
                }
                let n = count as usize;
                let mut out = Vec::with_capacity(n.min(1024));
                for _ in 0..n {
                    let len = next(at)?;
                    if !(len >= 0.0 && len.is_finite()) {
                        return None;
                    }
                    let ulen = len as usize;
                    let mut units = Vec::with_capacity(ulen.min(4096));
                    for _ in 0..ulen {
                        let u = next(at)?;
                        units.push(u.clamp(0.0, u16::MAX as f64) as u16);
                    }
                    let look = String::from_utf16_lossy(&units);
                    let paint = Self::read(v, at)?;
                    out.push(LookPaint { look, paint });
                }
                Some(Self::ByLook(out))
            }
        }
    }

    pub fn to_json(&self) -> String {
        fn color_json(c: UIColor) -> String {
            format!("\"{}\"", c.css_text())
        }
        fn length_json(l: Option<UILength>) -> String {
            match l {
                Some(UILength::Px(x)) => format!("{x:?}"),
                Some(UILength::Percent(x)) => format!("\"{x:?}%\""),
                _ => "null".to_string(),
            }
        }
        fn stops_json(stops: &[UIStopSpec]) -> String {
            let items: Vec<String> = stops
                .iter()
                .map(|s| match s.position {
                    None => color_json(s.color),
                    Some(pos) => format!("[{},{}]", color_json(s.color), length_json(Some(pos))),
                })
                .collect();
            format!("[{}]", items.join(","))
        }
        match self {
            Self::Color(c) => color_json(*c),
            Self::Gradient(UIGradientSpec::Linear { angle, stops }) => {
                let deg = *angle * 180.0 / std::f64::consts::PI;
                format!("{{\"kind\":\"linear\",\"angle\":{deg:?},\"stops\":{}}}", stops_json(stops))
            }
            Self::Gradient(UIGradientSpec::Radial { circle, size, center, stops }) => {
                let radius = match size {
                    UIRadialSize::Explicit(a, None) => length_json(Some(*a)),
                    UIRadialSize::Explicit(a, Some(b)) => {
                        format!("[{},{}]", length_json(Some(*a)), length_json(Some(*b)))
                    }
                    _ => "null".to_string(),
                };
                let c0 = length_json(Some(center[0]));
                let c1 = length_json(Some(center[1]));
                format!(
                    "{{\"kind\":\"radial\",\"circle\":{circle},\"radius\":{radius},\"center\":[{c0},{c1}],\"stops\":{}}}",
                    stops_json(stops)
                )
            }
            Self::Tile((w, h), p) => {
                format!("{{\"kind\":\"tile\",\"size\":[{w:?},{h:?}],\"paint\":{}}}", p.to_json())
            }
            Self::Layers(ps) => {
                let items: Vec<String> = ps.iter().map(Self::to_json).collect();
                format!("[{}]", items.join(","))
            }
            Self::ByLook(ps) => {
                let items: Vec<String> = ps.iter().map(|p| format!("{}:{}", json_escape_string(&p.look), p.paint.to_json())).collect();
                format!("{{\"kind\":\"byLook\",\"looks\":{{{}}}}}", items.join(","))
            }
            Self::Hand(h) => {
                let n = h.numbers();
                let c = color_json(h.color());
                match h {
                    HandPaint::Hatch { .. } => format!(
                        "{{\"kind\":\"hatch\",\"color\":{c},\"spacing\":{:?},\"length\":{:?},\"width\":{:?},\"direction\":{:?},\"tone\":{:?},\"opacity\":{:?},\"seed\":{:?}}}",
                        n[4], n[5], n[6], n[7], n[8], n[9], n[10]
                    ),
                    HandPaint::Wash { .. } => format!(
                        "{{\"kind\":\"wash\",\"color\":{c},\"opacity\":{:?},\"granulation\":{:?},\"edge\":{:?},\"seed\":{:?}}}",
                        n[4], n[5], n[6], n[7]
                    ),
                    HandPaint::Grained { grain, .. } => format!(
                        "{{\"kind\":\"grained\",\"color\":{c},\"grain\":{},\"alpha\":{:?},\"density\":{:?},\"size\":{:?},\"seed\":{:?}}}",
                        color_json(*grain),
                        n[8],
                        n[9],
                        n[10],
                        n[11]
                    ),
                }
            }
        }
    }
}

pub fn shadows_json(ss: &[UIShadow]) -> String {
    let items: Vec<String> = ss
        .iter()
        .map(|s| {
            let c = ScenePaint::Color(s.color).to_json();
            format!(
                "{{\"color\":{c},\"blur\":{:?},\"offset\":[{:?},{:?}],\"spread\":{:?},\"inset\":{}}}",
                s.blur, s.x, s.y, s.spread, s.inset
            )
        })
        .collect();
    format!("[{}]", items.join(","))
}

pub fn json_escape_string(s: &str) -> String {
    let mut out = String::with_capacity(s.len() + 2);
    out.push('"');
    for ch in s.chars() {
        match ch {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                use std::fmt::Write;
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out.push('"');
    out
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct SceneFilter {
    pub kind: SceneFilterKind,
    pub value: f64,
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum SceneLength {
    Px(f64),
    Percent(f64),
    Auto,
}

impl SceneLength {
    #[inline]
    pub fn resolve(self, base: Option<f64>) -> Option<f64> {
        match self {
            Self::Px(v) => Some(v),
            Self::Percent(v) => base.map(|b| b * v / 100.0),
            Self::Auto => None,
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum PropKind {
    Number { min: Option<f64>, max: Option<f64> },
    Length,
    Edges,
    Vec2,
    Color,
    String,
    Bool,
    OptionalBool,
    Choice(&'static [&'static str]),
    CustomChoice(Vec<String>),
    TextWrap,
    Filters,
    Numbers,
    Points,
    Paint,
    Shadows,
}

impl PropKind {
    pub fn choice_len(&self) -> Option<usize> {
        match self {
            Self::Choice(v) => Some(v.len()),
            Self::CustomChoice(v) => Some(v.len()),
            _ => None,
        }
    }

    pub fn choice_str(&self, idx: i32) -> Option<&str> {
        if idx < 0 {
            return None;
        }
        let i = idx as usize;
        match self {
            Self::Choice(v) => v.get(i).copied(),
            Self::CustomChoice(v) => v.get(i).map(String::as_str),
            _ => None,
        }
    }

    pub fn accepts(&self, v: &SceneValue) -> bool {
        match (self, v) {
            (Self::Number { min, max }, SceneValue::Number(x)) => x.is_finite() && min.map_or(true, |lo| *x >= lo) && max.map_or(true, |hi| *x <= hi),
            (Self::Length, SceneValue::Length(l)) => match l {
                SceneLength::Px(x) | SceneLength::Percent(x) => x.is_finite(),
                SceneLength::Auto => true,
            },
            (Self::Edges, SceneValue::Edges(e)) => e.iter().all(|x| x.is_finite()),
            (Self::Vec2, SceneValue::Vec2(x, y)) => x.is_finite() && y.is_finite(),
            (Self::Color, SceneValue::Color(c)) => c.r.is_finite() && c.g.is_finite() && c.b.is_finite() && c.a.is_finite(),
            (Self::String, SceneValue::String(_)) | (Self::Bool, SceneValue::Bool(_)) | (Self::OptionalBool, SceneValue::OptionalBool(_)) => true,
            (Self::Choice(values), SceneValue::Choice(i)) => *i >= 0 && (*i as usize) < values.len(),
            (Self::CustomChoice(values), SceneValue::Choice(i)) => *i >= 0 && (*i as usize) < values.len(),
            (Self::TextWrap, SceneValue::Choice(mode)) => (0..=2).contains(mode),
            (Self::Filters, SceneValue::Filters(values)) => values.iter().all(|f| f.value.is_finite() && (f.kind == SceneFilterKind::Hue || f.value >= 0.0)),
            (Self::Numbers, SceneValue::Numbers(a)) => a.iter().all(|x| x.is_finite()),
            (Self::Points, SceneValue::Points(a)) => a.iter().all(|(x, y)| x.is_finite() && y.is_finite()),
            (Self::Paint, SceneValue::Paint(p)) => p.is_finite(),
            (Self::Shadows, SceneValue::Shadows(ss)) => ss
                .iter()
                .all(|s| s.x.is_finite() && s.y.is_finite() && s.blur.is_finite() && s.spread.is_finite() && s.blur >= 0.0),
            _ => false,
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub enum SceneValue {
    Number(f64),
    Length(SceneLength),
    Edges([f64; 4]),
    Vec2(f64, f64),
    Color(UIColor),
    String(String),
    Bool(bool),
    OptionalBool(Option<bool>),
    Choice(i32),
    Filters(Vec<SceneFilter>),
    Numbers(Vec<f64>),
    Points(Vec<(f64, f64)>),
    Paint(ScenePaint),
    Shadows(Vec<UIShadow>),
}

impl SceneValue {
    #[inline]
    pub fn as_number(&self) -> f64 {
        match self {
            Self::Number(v) => *v,
            _ => 0.0,
        }
    }

    #[inline]
    pub fn as_length(&self) -> SceneLength {
        match self {
            Self::Length(v) => *v,
            _ => SceneLength::Auto,
        }
    }

    #[inline]
    pub fn as_edges(&self) -> [f64; 4] {
        match self {
            Self::Edges(v) => *v,
            _ => [0.0, 0.0, 0.0, 0.0],
        }
    }

    #[inline]
    pub fn as_vec2(&self) -> (f64, f64) {
        match self {
            Self::Vec2(x, y) => (*x, *y),
            _ => (0.0, 0.0),
        }
    }

    #[inline]
    pub fn as_color(&self) -> UIColor {
        match self {
            Self::Color(v) => *v,
            _ => UIColor::TRANSPARENT,
        }
    }

    #[inline]
    pub fn as_str(&self) -> &str {
        match self {
            Self::String(v) => v.as_str(),
            _ => "",
        }
    }

    #[inline]
    pub fn as_bool(&self) -> bool {
        match self {
            Self::Bool(v) => *v,
            _ => false,
        }
    }

    #[inline]
    pub fn as_optional_bool(&self) -> Option<bool> {
        match self {
            Self::OptionalBool(v) => *v,
            _ => None,
        }
    }

    #[inline]
    pub fn as_choice(&self) -> i32 {
        match self {
            Self::Choice(v) => *v,
            _ => 0,
        }
    }

    #[inline]
    pub fn as_filters(&self) -> &[SceneFilter] {
        match self {
            Self::Filters(v) => v.as_slice(),
            _ => &[],
        }
    }

    #[inline]
    pub fn as_numbers(&self) -> &[f64] {
        match self {
            Self::Numbers(v) => v.as_slice(),
            _ => &[],
        }
    }

    #[inline]
    pub fn as_points(&self) -> &[(f64, f64)] {
        match self {
            Self::Points(v) => v.as_slice(),
            _ => &[],
        }
    }

    #[inline]
    pub fn as_shadows(&self) -> &[UIShadow] {
        match self {
            Self::Shadows(v) => v.as_slice(),
            _ => &[],
        }
    }

    #[inline]
    pub fn as_paint(&self) -> ScenePaint {
        match self {
            Self::Paint(v) => v.clone(),
            Self::Color(c) => ScenePaint::Color(*c),
            _ => ScenePaint::Color(UIColor::TRANSPARENT),
        }
    }
}
