//! Sorted-key JSON serialization and SVG `pathData` formatting for `SvgDocument`.

use std::collections::BTreeMap;
use std::fmt::Write;

use crate::style::svg::{PATH_VERB_CLOSE, PATH_VERB_CUBIC, PATH_VERB_LINE, PATH_VERB_MOVE, PATH_VERB_QUAD, numbers};
use crate::style::svg_doc::{ElementKind, GradientKind, SvgDocument, SvgElement, SvgGradient, SvgPaint, invert_affine, path_bounds, transform_ops};
use crate::style::svg_source::SvgError;

/// Callback for CoreGraphics `CGPath` boolean operations (`normalized` and `intersection`),
/// invoked only when an element has `evenOdd` fill or a `clipPath`.
pub trait PathBooleanOps {
    fn normalize(&mut self, ops: &[f64], even_odd: bool) -> Vec<f64>;
    fn intersect(&mut self, a: &[f64], b: &[f64]) -> Vec<f64>;
}

/// Formats a `PATH_VERB_*` op list as SVG path data (`M`, `L`, `Q`, `C`, `Z`), rounding each
/// coordinate to `1/10000`.
pub fn format_path_data(ops: &[f64]) -> String {
    let mut out = String::new();
    let mut i = 0;
    while i < ops.len() {
        let verb = ops[i];
        if verb == PATH_VERB_MOVE && i + 2 < ops.len() {
            out.push('M');
            push_pt(&mut out, ops[i + 1], ops[i + 2]);
            i += 3;
        } else if verb == PATH_VERB_LINE && i + 2 < ops.len() {
            out.push('L');
            push_pt(&mut out, ops[i + 1], ops[i + 2]);
            i += 3;
        } else if verb == PATH_VERB_QUAD && i + 4 < ops.len() {
            out.push('Q');
            push_pt(&mut out, ops[i + 1], ops[i + 2]);
            out.push(' ');
            push_pt(&mut out, ops[i + 3], ops[i + 4]);
            i += 5;
        } else if verb == PATH_VERB_CUBIC && i + 6 < ops.len() {
            out.push('C');
            push_pt(&mut out, ops[i + 1], ops[i + 2]);
            out.push(' ');
            push_pt(&mut out, ops[i + 3], ops[i + 4]);
            out.push(' ');
            push_pt(&mut out, ops[i + 5], ops[i + 6]);
            i += 7;
        } else if verb == PATH_VERB_CLOSE {
            out.push('Z');
            i += 1;
        } else {
            break;
        }
    }
    out
}

fn push_coord(out: &mut String, v: f64) {
    let r = (v * 10000.0).round() / 10000.0;
    if r == r.round() && r.is_finite() && r >= (i64::MIN as f64) && r <= (i64::MAX as f64) {
        let _ = write!(out, "{}", r as i64);
    } else {
        let _ = write!(out, "{r}");
    }
}

fn push_pt(out: &mut String, x: f64, y: f64) {
    push_coord(out, x);
    out.push(' ');
    push_coord(out, y);
}

/// Serializes `doc` into sorted-key JSON matching `SVGJSON.swift`, appending any clip/stroke
/// warnings emitted while resolving nodes.
pub fn to_json(doc: &mut SvgDocument, bool_ops: &mut dyn PathBooleanOps) -> Result<String, SvgError> {
    let mut children = Vec::with_capacity(doc.root.children.len());
    let mut warnings = doc.warnings.clone();
    for ch in &doc.root.children {
        children.push(element_json(ch, None, &mut warnings, bool_ops));
    }
    doc.warnings = warnings.clone();

    let mut root = BTreeMap::new();
    root.insert("children".to_string(), Json::Array(children.into_iter().map(Json::Object).collect()));
    root.insert("height".to_string(), Json::Number(doc.height));
    root.insert("viewBox".to_string(), Json::Array(doc.view_box.iter().copied().map(Json::Number).collect()));
    root.insert(
        "viewTransform".to_string(),
        Json::Array(doc.view_transform.iter().copied().map(Json::Number).collect()),
    );
    root.insert("warnings".to_string(), Json::Array(warnings.into_iter().map(Json::String).collect()));
    root.insert("width".to_string(), Json::Number(doc.width));

    let mut buf = String::new();
    write_json(&Json::Object(root), &mut buf)?;
    Ok(buf)
}

fn element_json(e: &SvgElement, inherited: Option<&[f64]>, warnings: &mut Vec<String>, bool_ops: &mut dyn PathBooleanOps) -> BTreeMap<String, Json> {
    let mut clip_owned: Option<Vec<f64>> = inherited.map(|c| c.to_vec());
    if let Some(own) = &e.clip {
        let c = bool_ops.normalize(&own.path_ops, own.even_odd);
        clip_owned = Some(match clip_owned {
            Some(prev) => bool_ops.intersect(&prev, &c),
            None => c,
        });
    }

    if e.clip.is_some() && e.kind != ElementKind::Group && e.style.stroke_text.is_some() {
        let id_part = if e.id.is_empty() { String::new() } else { format!(" #{}", e.id) };
        warnings.push(format!("svg: {}{id_part}'s stroke is cut with its fill in its nodes", e.tag));
    }

    let mut o = BTreeMap::new();
    o.insert("attributes".to_string(), attrs_json(&e.attributes));
    o.insert("bounds".to_string(), rect_json(e.bounds));
    o.insert("dash".to_string(), Json::Array(e.style.dashes.iter().copied().map(Json::Number).collect()));
    o.insert("dashOffset".to_string(), Json::Number(e.style.dash_offset));
    o.insert("evenOdd".to_string(), Json::Bool(e.style.even_odd));
    o.insert("fill".to_string(), paint_json(&e.style.fill, e.style.fill_text.as_deref()));
    o.insert("fillOpacity".to_string(), Json::Number(e.style.fill_opacity));
    o.insert("id".to_string(), Json::String(e.id.clone()));
    o.insert("kind".to_string(), Json::String(e.kind.as_str().to_string()));
    o.insert("lineCap".to_string(), Json::String(e.style.line_cap.as_str().to_string()));
    o.insert("lineJoin".to_string(), Json::String(e.style.line_join.as_str().to_string()));
    o.insert("lineWidth".to_string(), Json::Number(e.style.stroke_width));
    o.insert("matrix".to_string(), matrix_json(e.ctm));
    o.insert("opacity".to_string(), Json::Number(e.style.opacity));
    o.insert("stroke".to_string(), paint_json(&e.style.stroke, e.style.stroke_text.as_deref()));
    o.insert("strokeOpacity".to_string(), Json::Number(e.style.stroke_opacity));
    o.insert("tag".to_string(), Json::String(e.tag.clone()));
    o.insert("transform".to_string(), matrix_json(e.transform));
    o.insert("visible".to_string(), Json::Bool(e.style.visible && e.style.display));

    let cut = |g0: &[f64], bool_ops: &mut dyn PathBooleanOps| -> Vec<f64> {
        let g = if e.style.even_odd { bool_ops.normalize(g0, true) } else { g0.to_vec() };
        if let Some(clip) = clip_owned.as_deref() {
            let inv = invert_affine(e.ctm);
            let local_clip = transform_ops(clip, inv);
            bool_ops.intersect(&g, &local_clip)
        } else {
            g
        }
    };

    let mut insert_drawn = |ops_opt: Option<&Vec<f64>>| {
        if let Some(g0) = ops_opt {
            let g = cut(g0, bool_ops);
            o.insert("data".to_string(), Json::String(format_path_data(&g)));
            o.insert("dataBounds".to_string(), rect_json(path_bounds(&g)));
            let outlined = transform_ops(&g, e.ctm);
            o.insert("outline".to_string(), Json::String(format_path_data(&outlined)));
        }
        o.insert("fillColor".to_string(), color_json(&e.style.fill, e.style.fill_opacity));
        o.insert("strokeColor".to_string(), color_json(&e.style.stroke, e.style.stroke_opacity));
    };

    match e.kind {
        ElementKind::Group => {
            let kids: Vec<Json> = e
                .children
                .iter()
                .map(|c| Json::Object(element_json(c, clip_owned.as_deref(), warnings, bool_ops)))
                .collect();
            o.insert("children".to_string(), Json::Array(kids));
        }
        ElementKind::Text => {
            insert_drawn(e.geometry_ops.as_ref());
            o.insert("anchor".to_string(), Json::String(e.style.text_anchor.clone()));
            o.insert("fontFamily".to_string(), Json::String(e.style.font_family.clone()));
            o.insert("fontSize".to_string(), Json::Number(e.style.font_size));
            o.insert("fontWeight".to_string(), Json::Number(e.style.font_weight as f64));
            o.insert("text".to_string(), Json::String(e.text.clone()));
            let x = e.attributes.get("x").and_then(|s| numbers(s).into_iter().next()).unwrap_or(0.0);
            let y = e.attributes.get("y").and_then(|s| numbers(s).into_iter().next()).unwrap_or(0.0);
            o.insert("x".to_string(), Json::Number(x));
            o.insert("y".to_string(), Json::Number(y));
        }
        ElementKind::Path
        | ElementKind::Rect
        | ElementKind::Circle
        | ElementKind::Ellipse
        | ElementKind::Line
        | ElementKind::Polyline
        | ElementKind::Polygon => {
            insert_drawn(e.geometry_ops.as_ref());
            for k in ["x", "y", "width", "height", "rx", "ry", "cx", "cy", "r", "x1", "y1", "x2", "y2"] {
                if let Some(v) = e.attributes.get(k).and_then(|s| numbers(s).into_iter().next()) {
                    o.insert(k.to_string(), Json::Number(v));
                }
            }
            if e.kind == ElementKind::Path {
                o.insert("d".to_string(), Json::String(e.attributes.get("d").cloned().unwrap_or_default()));
            }
            if e.kind == ElementKind::Polyline || e.kind == ElementKind::Polygon {
                let v = numbers(e.attributes.get("points").map(String::as_str).unwrap_or(""));
                let mut pts = Vec::new();
                let mut i = 0;
                while i + 1 < v.len() {
                    pts.push(Json::Array(vec![Json::Number(v[i]), Json::Number(v[i + 1])]));
                    i += 2;
                }
                o.insert("points".to_string(), Json::Array(pts));
            }
        }
    }
    o
}

fn attrs_json(attrs: &BTreeMap<String, String>) -> Json {
    let mut m = BTreeMap::new();
    for (k, v) in attrs {
        m.insert(k.clone(), Json::String(v.clone()));
    }
    Json::Object(m)
}

fn matrix_json(m: [f64; 6]) -> Json {
    Json::Array(m.iter().copied().map(Json::Number).collect())
}

fn rect_json(r: Option<[f64; 4]>) -> Json {
    let [x, y, width, height] = r.unwrap_or([0.0, 0.0, 0.0, 0.0]);
    let mut m = BTreeMap::new();
    m.insert("height".to_string(), Json::Number(height));
    m.insert("width".to_string(), Json::Number(width));
    m.insert("x".to_string(), Json::Number(x));
    m.insert("y".to_string(), Json::Number(y));
    Json::Object(m)
}

fn color_json(p: &SvgPaint, opacity: f64) -> Json {
    match p {
        SvgPaint::Color(c) => Json::Array(vec![Json::Number(c.r), Json::Number(c.g), Json::Number(c.b), Json::Number(c.a * opacity)]),
        _ => Json::Null,
    }
}

fn paint_json(p: &SvgPaint, text: Option<&str>) -> Json {
    let Some(t) = text else {
        return Json::Null;
    };
    if let SvgPaint::Gradient(g) = p {
        return Json::Object(gradient_json(g));
    }
    Json::String(t.to_string())
}

fn gradient_json(g: &SvgGradient) -> BTreeMap<String, Json> {
    let mut o = BTreeMap::new();
    o.insert("id".to_string(), Json::String(g.id.clone()));
    o.insert(
        "kind".to_string(),
        Json::String(
            match g.kind {
                GradientKind::Linear => "linear",
                GradientKind::Radial => "radial",
            }
            .to_string(),
        ),
    );
    let stops = g
        .stops
        .iter()
        .map(|s| {
            let mut sm = BTreeMap::new();
            sm.insert(
                "color".to_string(),
                Json::Array(vec![
                    Json::Number(s.color.r),
                    Json::Number(s.color.g),
                    Json::Number(s.color.b),
                    Json::Number(s.color.a),
                ]),
            );
            sm.insert("offset".to_string(), Json::Number(s.offset));
            Json::Object(sm)
        })
        .collect();
    o.insert("stops".to_string(), Json::Array(stops));
    o.insert("transform".to_string(), matrix_json(g.transform));
    o.insert(
        "units".to_string(),
        Json::String(if g.bounding_box { "objectBoundingBox" } else { "userSpaceOnUse" }.to_string()),
    );
    if g.kind == GradientKind::Linear {
        o.insert("x1".to_string(), Json::Number(g.x1));
        o.insert("x2".to_string(), Json::Number(g.x2));
        o.insert("y1".to_string(), Json::Number(g.y1));
        o.insert("y2".to_string(), Json::Number(g.y2));
    } else {
        o.insert("cx".to_string(), Json::Number(g.cx));
        o.insert("cy".to_string(), Json::Number(g.cy));
        o.insert("fx".to_string(), Json::Number(g.fx.unwrap_or(g.cx)));
        o.insert("fy".to_string(), Json::Number(g.fy.unwrap_or(g.cy)));
        o.insert("r".to_string(), Json::Number(g.r));
    }
    o
}

enum Json {
    Null,
    Bool(bool),
    Number(f64),
    String(String),
    Array(Vec<Json>),
    Object(BTreeMap<String, Json>),
}

fn write_json(val: &Json, out: &mut String) -> Result<(), SvgError> {
    match val {
        Json::Null => out.push_str("null"),
        Json::Bool(b) => out.push_str(if *b { "true" } else { "false" }),
        Json::Number(v) => {
            if !v.is_finite() {
                return Err(SvgError::NonFiniteNumber);
            }
            if *v == 0.0 {
                out.push('0');
            } else if v.fract() == 0.0 && *v >= (i64::MIN as f64) && *v <= (i64::MAX as f64) {
                let _ = write!(out, "{}", *v as i64);
            } else {
                let _ = write!(out, "{v}");
            }
        }
        Json::String(s) => write_json_str(s, out),
        Json::Array(arr) => {
            out.push('[');
            for (i, item) in arr.iter().enumerate() {
                if i > 0 {
                    out.push(',');
                }
                write_json(item, out)?;
            }
            out.push(']');
        }
        Json::Object(map) => {
            out.push('{');
            for (i, (k, v)) in map.iter().enumerate() {
                if i > 0 {
                    out.push(',');
                }
                write_json_str(k, out);
                out.push(':');
                write_json(v, out)?;
            }
            out.push('}');
        }
    }
    Ok(())
}

fn write_json_str(s: &str, out: &mut String) {
    out.push('"');
    for c in s.chars() {
        match c {
            '"' => out.push_str("\\\""),
            '\\' => out.push_str("\\\\"),
            '\u{08}' => out.push_str("\\b"),
            '\u{0C}' => out.push_str("\\f"),
            '\n' => out.push_str("\\n"),
            '\r' => out.push_str("\\r"),
            '\t' => out.push_str("\\t"),
            c if (c as u32) < 0x20 => {
                let _ = write!(out, "\\u{:04x}", c as u32);
            }
            c => out.push(c),
        }
    }
    out.push('"');
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::style::svg::parse_path_data;

    struct NoopBool;
    impl PathBooleanOps for NoopBool {
        fn normalize(&mut self, ops: &[f64], _even_odd: bool) -> Vec<f64> {
            ops.to_vec()
        }
        fn intersect(&mut self, a: &[f64], _b: &[f64]) -> Vec<f64> {
            a.to_vec()
        }
    }

    #[test]
    fn path_data_rounds_to_ten_thousandths() {
        let ops = vec![
            PATH_VERB_MOVE,
            1.23456,
            -0.00001,
            PATH_VERB_LINE,
            10.0,
            20.5,
            PATH_VERB_QUAD,
            1.0,
            2.0,
            3.0,
            4.0,
            PATH_VERB_CUBIC,
            5.0,
            6.0,
            7.0,
            8.0,
            9.0,
            10.0,
            PATH_VERB_CLOSE,
        ];
        assert_eq!(format_path_data(&ops), "M1.2346 0L10 20.5Q1 2 3 4C5 6 7 8 9 10Z");
    }

    #[test]
    fn json_has_sorted_keys_and_stroke_clip_warning() {
        let xml = br##"<svg xmlns="http://www.w3.org/2000/svg" width="100" height="50">
          <defs>
            <clipPath id="c"><rect x="0" y="0" width="10" height="10"/></clipPath>
            <linearGradient id="g"><stop offset="0" stop-color="#000"/><stop offset="1" stop-color="#fff"/></linearGradient>
          </defs>
          <polyline id="p" points="0,0 10,10" stroke="url(#g)" clip-path="url(#c)"/>
        </svg>"##;
        let mut doc = SvgDocument::parse(xml, |_| None).unwrap();
        let json = to_json(&mut doc, &mut NoopBool).unwrap();
        // Top-level keys must be sorted: children, height, viewBox, viewTransform, warnings, width.
        let c_pos = json.find("\"children\":").unwrap();
        let h_pos = json.find("\"height\":50").unwrap();
        let vb_pos = json.find("\"viewBox\":").unwrap();
        let vt_pos = json.find("\"viewTransform\":").unwrap();
        let w_pos = json.find("\"warnings\":").unwrap();
        let wi_pos = json.find("\"width\":100").unwrap();
        assert!(c_pos < h_pos && h_pos < vb_pos && vb_pos < vt_pos && vt_pos < w_pos && w_pos < wi_pos);
        assert!(json.contains("polyline #p's stroke is cut with its fill in its nodes"));
        assert!(json.contains("\"points\":[[0,0],[10,10]]"));

        // Ensure path round-trip via parse_path_data still works.
        assert!(!parse_path_data("M0 0L10 10").is_empty());
    }
}
