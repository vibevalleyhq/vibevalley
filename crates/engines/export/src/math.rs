//! LaTeX formulas typeset by `ratex` and drawn as SVG paths from the KaTeX fonts, so a printed page needs no math
//! font or script of its own.

use std::collections::HashMap;
use std::fmt::Write as _;
use std::sync::OnceLock;

use ratex_font::FontId;
use ratex_layout::{LayoutOptions, layout, to_display_list, validate_layout};
use ratex_types::{Color as TexColor, DisplayItem, DisplayList, MathStyle, PathCommand};

/// Padding above and below glyph boxes in ems so round glyph overshoots are never clipped.
const OVERSHOOT_EM: f64 = 0.05;

/// The KaTeX fonts, each as its length in 4 little-endian bytes and then its bytes, in [`KATEX_FONTS`] order.
static KATEX_PACK: &[u8] = include_bytes!("../fonts/katex.pack");

const KATEX_FONTS: [FontId; 19] = [
    FontId::AmsRegular,
    FontId::CaligraphicRegular,
    FontId::FrakturRegular,
    FontId::FrakturBold,
    FontId::MainBold,
    FontId::MainBoldItalic,
    FontId::MainItalic,
    FontId::MainRegular,
    FontId::MathBoldItalic,
    FontId::MathItalic,
    FontId::SansSerifBold,
    FontId::SansSerifItalic,
    FontId::SansSerifRegular,
    FontId::ScriptRegular,
    FontId::Size1Regular,
    FontId::Size2Regular,
    FontId::Size3Regular,
    FontId::Size4Regular,
    FontId::TypewriterRegular,
];

fn katex_face(font: &str) -> Option<&'static ttf_parser::Face<'static>> {
    static FACES: OnceLock<HashMap<FontId, ttf_parser::Face<'static>>> = OnceLock::new();
    let faces = FACES.get_or_init(|| {
        let mut rest = KATEX_PACK;
        let mut out = HashMap::with_capacity(KATEX_FONTS.len());
        for id in KATEX_FONTS {
            let Some((len, tail)) = rest.split_first_chunk::<4>() else { break };
            let len = u32::from_le_bytes(*len) as usize;
            let Some((bytes, tail)) = (len <= tail.len()).then(|| tail.split_at(len)) else {
                break;
            };
            rest = tail;
            if let Ok(face) = ttf_parser::Face::parse(bytes, 0) {
                out.insert(id, face);
            }
        }
        out
    });
    faces.get(&FontId::parse(font)?)
}

fn typeset(tex: &str, display: bool) -> Option<DisplayList> {
    let nodes = ratex_parser::parse(tex).ok()?;
    let options = LayoutOptions {
        style: if display { MathStyle::Display } else { MathStyle::Text },
        color: TexColor::BLACK,
        ..LayoutOptions::default()
    };
    let root = layout(&nodes, &options);
    validate_layout(&root).ok()?;
    let list = to_display_list(&root);
    (list.width.is_finite() && list.height.is_finite() && list.depth.is_finite()).then_some(list)
}

struct SvgOutline<'a> {
    d: &'a mut String,
    x: f32,
    y: f32,
    scale: f32,
}

impl SvgOutline<'_> {
    fn at(&self, x: f32, y: f32) -> (f32, f32) {
        (self.x + x * self.scale, self.y - y * self.scale)
    }
}

impl ttf_parser::OutlineBuilder for SvgOutline<'_> {
    fn move_to(&mut self, x: f32, y: f32) {
        let (x, y) = self.at(x, y);
        let _ = write!(self.d, "M{x:.2} {y:.2}");
    }

    fn line_to(&mut self, x: f32, y: f32) {
        let (x, y) = self.at(x, y);
        let _ = write!(self.d, "L{x:.2} {y:.2}");
    }

    fn quad_to(&mut self, x1: f32, y1: f32, x: f32, y: f32) {
        let ((x1, y1), (x, y)) = (self.at(x1, y1), self.at(x, y));
        let _ = write!(self.d, "Q{x1:.2} {y1:.2} {x:.2} {y:.2}");
    }

    fn curve_to(&mut self, x1: f32, y1: f32, x2: f32, y2: f32, x: f32, y: f32) {
        let ((x1, y1), (x2, y2), (x, y)) = (self.at(x1, y1), self.at(x2, y2), self.at(x, y));
        let _ = write!(self.d, "C{x1:.2} {y1:.2} {x2:.2} {y2:.2} {x:.2} {y:.2}");
    }

    fn close(&mut self) {
        self.d.push('Z');
    }
}

fn fill_of(color: &TexColor) -> String {
    if *color == TexColor::BLACK {
        "currentColor".to_owned()
    } else {
        let byte = |v: f32| (v.clamp(0.0, 1.0) * 255.0).round() as u8;
        format!("#{:02x}{:02x}{:02x}", byte(color.r), byte(color.g), byte(color.b))
    }
}

/// A formula as a standalone SVG in `currentColor`, sized in pt for body text of `body_pt`, and the offset (pt) of
/// its bottom below the text baseline, for `vertical-align` on an inline formula. `None` when it does not typeset;
/// the caller shows the source instead.
pub(crate) fn math_svg(tex: &str, display: bool, body_pt: f32) -> Option<(String, f32)> {
    let list = typeset(tex, display)?;
    let size_pt = if display { body_pt * 1.15 } else { body_pt };
    let top_pt = OVERSHOOT_EM as f32 * size_pt;
    let width = (list.width as f32 * size_pt).max(1.0);
    let height = ((list.height + list.depth + 2.0 * OVERSHOOT_EM) as f32 * size_pt).max(1.0);
    let pt = |v: f64| v as f32 * size_pt;
    let mut body = String::new();
    for item in &list.items {
        match item {
            DisplayItem::GlyphPath {
                x,
                y,
                scale,
                font,
                char_code,
                color,
            } => {
                let Some(face) = katex_face(font) else { continue };
                let id = FontId::parse(font).unwrap_or(FontId::MainRegular);
                let Some(glyph) = face.glyph_index(ratex_font::katex_ttf_glyph_char(id, *char_code)) else {
                    continue;
                };
                let mut d = String::new();
                let mut outline = SvgOutline {
                    d: &mut d,
                    x: pt(*x),
                    y: top_pt + pt(*y),
                    scale: size_pt * (*scale as f32) / f32::from(face.units_per_em()),
                };
                face.outline_glyph(glyph, &mut outline);
                let _ = write!(body, r#"<path d="{d}" fill="{}"/>"#, fill_of(color));
            }
            DisplayItem::Line {
                x, y, width, thickness, color, ..
            } => {
                let t = pt(*thickness).max(0.5);
                let _ = write!(
                    body,
                    r#"<rect x="{:.2}" y="{:.2}" width="{:.2}" height="{t:.2}" fill="{}"/>"#,
                    pt(*x),
                    top_pt + pt(*y) - t / 2.0,
                    pt(*width),
                    fill_of(color)
                );
            }
            DisplayItem::Rect { x, y, width, height, color } => {
                let _ = write!(
                    body,
                    r#"<rect x="{:.2}" y="{:.2}" width="{:.2}" height="{:.2}" fill="{}"/>"#,
                    pt(*x),
                    top_pt + pt(*y),
                    pt(*width),
                    pt(*height),
                    fill_of(color)
                );
            }
            DisplayItem::Path { x, y, commands, fill, color } => {
                let (ox, oy) = (pt(*x), top_pt + pt(*y));
                let at = |cx: f64, cy: f64| (ox + pt(cx), oy + pt(cy));
                let mut d = String::new();
                for cmd in commands {
                    match *cmd {
                        PathCommand::MoveTo { x, y } => {
                            let (x, y) = at(x, y);
                            let _ = write!(d, "M{x:.2} {y:.2}");
                        }
                        PathCommand::LineTo { x, y } => {
                            let (x, y) = at(x, y);
                            let _ = write!(d, "L{x:.2} {y:.2}");
                        }
                        PathCommand::QuadTo { x1, y1, x, y } => {
                            let ((x1, y1), (x, y)) = (at(x1, y1), at(x, y));
                            let _ = write!(d, "Q{x1:.2} {y1:.2} {x:.2} {y:.2}");
                        }
                        PathCommand::CubicTo { x1, y1, x2, y2, x, y } => {
                            let ((x1, y1), (x2, y2), (x, y)) = (at(x1, y1), at(x2, y2), at(x, y));
                            let _ = write!(d, "C{x1:.2} {y1:.2} {x2:.2} {y2:.2} {x:.2} {y:.2}");
                        }
                        PathCommand::Close => d.push('Z'),
                    }
                }
                let paint = fill_of(color);
                if *fill {
                    let _ = write!(body, r#"<path d="{d}" fill="{paint}"/>"#);
                } else {
                    let _ = write!(
                        body,
                        r#"<path d="{d}" fill="none" stroke="{paint}" stroke-width="{:.2}"/>"#,
                        (size_pt * 0.04).max(0.5)
                    );
                }
            }
        }
    }
    let svg =
        format!(r#"<svg xmlns="http://www.w3.org/2000/svg" width="{width:.2}pt" height="{height:.2}pt" viewBox="0 0 {width:.2} {height:.2}">{body}</svg>"#);
    Some((svg, -((list.depth + OVERSHOOT_EM) as f32) * size_pt))
}

#[cfg(test)]
mod tests {
    use super::math_svg;

    #[test]
    fn a_formula_is_drawn_from_the_bundled_fonts() {
        let (svg, baseline) = math_svg(r"\sum_{k=1}^n k = \frac{n(n+1)}{2}", true, 10.5).expect("typesets");
        assert!(svg.starts_with("<svg"));
        assert!(svg.matches("<path").count() > 5, "glyph outlines come from the KaTeX pack");
        assert!(baseline < 0.0);
    }

    #[test]
    fn unbalanced_input_does_not_typeset() {
        assert_eq!(math_svg(r"\frac{1}{", true, 10.5), None);
    }
}
