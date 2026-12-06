//! Deterministic SVG frame and poster rendering for Dolly 2D scenes.

use std::fmt::Write as _;

use super::eval::{EvalCtx, FlexLayoutInput, ThemeColors, compute_flex_children, measure_node, use_time};
use super::spec::{
    DollyClip, DollyError, DollyNode, DollyPadding, DollySceneSpec, DollySourceKind, ShapePaint, StrokeStyle, TransformCommon, validate_dolly_source,
};

const DEFAULT_WIDTH: f64 = 640.0;
const DEFAULT_HEIGHT: f64 = 240.0;
const SYSTEM_FONT_STACK: &str = "PingFang SC, SF Pro Text, sans-serif";

/// Evaluates a `DollySceneSpec` at `t_secs` deterministically and renders an SVG frame string.
pub fn evaluate_dolly_frame(spec: &DollySceneSpec, t_secs: f64, dark: bool) -> Result<String, DollyError> {
    let t = use_time(t_secs);
    let width = spec.width.unwrap_or(DEFAULT_WIDTH).max(1.0);
    let height = spec.height.unwrap_or(DEFAULT_HEIGHT).max(1.0);
    let theme = ThemeColors::new(dark);
    let bg = spec.background.as_deref().unwrap_or(theme.bg).to_owned();
    let tracks = spec.tracks.as_deref().unwrap_or(&[]);

    let mut ctx = EvalCtx {
        t,
        theme,
        tracks,
        defs_out: String::new(),
        def_seq: 0,
        sub_seq: 0,
    };

    if let Some(gradients) = &spec.gradients {
        for grad in gradients {
            ctx.emit_gradient(grad);
        }
    }
    if let Some(masks) = &spec.masks {
        for mask in masks {
            let mid = sanitize_id(&mask.id);
            let mut inner = String::new();
            for child in &mask.children {
                render_node(child, &mut ctx, (width, height), (0.0, 0.0), None, &mut inner)?;
            }
            let _ = write!(ctx.defs_out, "<mask id=\"{mid}\">{inner}</mask>");
        }
    }

    let mut body = String::new();
    render_node(&spec.root, &mut ctx, (width, height), (0.0, 0.0), None, &mut body)?;

    let defs_block = if ctx.defs_out.is_empty() {
        String::new()
    } else {
        format!("<defs>{}</defs>", ctx.defs_out)
    };

    Ok(format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"{width:.0}\" height=\"{height:.0}\" viewBox=\"0 0 {width:.2} {height:.2}\">\
         {defs_block}\
         <rect x=\"0\" y=\"0\" width=\"{width:.2}\" height=\"{height:.2}\" fill=\"{}\"/>\
         {body}\
         </svg>",
        escape_xml_attr(&bg),
    ))
}

fn build_group_attrs(common: &TransformCommon, ctx: &mut EvalCtx<'_>, pos_override: Option<(f64, f64)>, box_size: (f64, f64)) -> String {
    let id = common.id.as_deref();
    let tx = pos_override.map_or(0.0, |(px, _)| px) + ctx.resolve_prop(id, "x", common.x.as_ref(), 0.0);
    let ty = pos_override.map_or(0.0, |(_, py)| py) + ctx.resolve_prop(id, "y", common.y.as_ref(), 0.0);
    let s = ctx.resolve_prop(id, "scale", common.scale.as_ref(), 1.0);
    let sx = ctx.resolve_prop(id, "scaleX", common.scale_x.as_ref(), s);
    let sy = ctx.resolve_prop(id, "scaleY", common.scale_y.as_ref(), s);
    let rot = ctx.resolve_prop(id, "rotation", common.rotation.as_ref(), 0.0);
    let opacity = ctx.resolve_prop(id, "opacity", common.opacity.as_ref(), 1.0).clamp(0.0, 1.0);

    let mut transforms = Vec::new();
    if tx.abs() > 1e-6 || ty.abs() > 1e-6 {
        transforms.push(format!("translate({tx:.2}, {ty:.2})"));
    }
    if rot.abs() > 1e-6 {
        transforms.push(format!("rotate({rot:.2}, {:.2}, {:.2})", box_size.0 * 0.5, box_size.1 * 0.5));
    }
    if (sx - 1.0).abs() > 1e-6 || (sy - 1.0).abs() > 1e-6 {
        transforms.push(format!("scale({sx:.4}, {sy:.4})"));
    }

    let mut attrs = String::new();
    if let Some(nid) = id {
        let _ = write!(attrs, " data-dolly-id=\"{}\"", escape_xml_attr(nid));
    }
    if !transforms.is_empty() {
        let _ = write!(attrs, " transform=\"{}\"", transforms.join(" "));
    }
    if (opacity - 1.0).abs() > 1e-6 {
        let _ = write!(attrs, " opacity=\"{opacity:.3}\"");
    }
    if let Some(shadows) = &common.shadows
        && !shadows.is_empty()
    {
        let fid = ctx.emit_shadow_filter(shadows);
        let _ = write!(attrs, " filter=\"url(#{fid})\"");
    }
    if let Some(mask_id) = &common.mask {
        let _ = write!(attrs, " mask=\"url(#{})\"", sanitize_id(mask_id));
    }
    match &common.clip {
        Some(DollyClip::Flag(true)) => {
            let cid = ctx.emit_clip_rect(0.0, 0.0, box_size.0, box_size.1, 0.0);
            let _ = write!(attrs, " clip-path=\"url(#{cid})\"");
        }
        Some(DollyClip::Rect { x, y, width, height, radius }) => {
            let cid = ctx.emit_clip_rect(*x, *y, *width, *height, radius.unwrap_or(0.0));
            let _ = write!(attrs, " clip-path=\"url(#{cid})\"");
        }
        _ => {}
    }
    attrs
}

fn stroke_progress_attrs(start: f64, end: f64, line_dash: Option<&[f64]>) -> String {
    let s = start.clamp(0.0, 1.0);
    let e = end.clamp(s, 1.0);
    if (s - 0.0).abs() <= 1e-6 && (e - 1.0).abs() <= 1e-6 {
        if let Some(dash) = line_dash
            && !dash.is_empty()
        {
            let parts: Vec<String> = dash.iter().map(|d| format!("{d:.2}")).collect();
            return format!(" stroke-dasharray=\"{}\"", parts.join(" "));
        }
        return String::new();
    }
    let len = ((e - s) * 1000.0).max(0.0);
    if s <= 1e-6 {
        let offset = (1.0 - e) * 1000.0;
        format!(" pathLength=\"1000\" stroke-dasharray=\"1000 1000\" stroke-dashoffset=\"{offset:.2}\"")
    } else {
        let offset = -s * 1000.0;
        format!(" pathLength=\"1000\" stroke-dasharray=\"{len:.2} 1000\" stroke-dashoffset=\"{offset:.2}\"")
    }
}

fn resolve_shape_paint(ctx: &mut EvalCtx<'_>, id: Option<&str>, paint: &ShapePaint) -> (String, String, f64) {
    let fill = ctx.resolve_paint(paint.fill.as_ref(), ctx.theme.surface);
    let stroke = ctx.resolve_paint(paint.stroke.as_ref(), ctx.theme.line);
    let sw = ctx.resolve_prop(id, "strokeWidth", paint.stroke_width.as_ref(), 1.5);
    (fill, stroke, sw)
}

fn resolve_stroke_attrs(ctx: &mut EvalCtx<'_>, id: Option<&str>, style: &StrokeStyle) -> (String, f64, String) {
    let stroke_str = ctx.resolve_paint(style.stroke.as_ref(), ctx.theme.accent);
    let sw = ctx.resolve_prop(id, "strokeWidth", style.stroke_width.as_ref(), 2.0);
    let s = ctx.resolve_prop(id, "start", style.start.as_ref(), 0.0);
    let e = ctx.resolve_prop(id, "end", style.end.as_ref(), 1.0);
    (stroke_str, sw, stroke_progress_attrs(s, e, style.line_dash.as_deref()))
}

fn render_node(
    node: &DollyNode,
    ctx: &mut EvalCtx<'_>,
    avail: (f64, f64),
    pos_override: (f64, f64),
    size_override: Option<(f64, f64)>,
    out: &mut String,
) -> Result<(), DollyError> {
    let common = node.common();
    let measured = size_override.unwrap_or_else(|| measure_node(node, ctx));
    let pos_opt = (pos_override.0.abs() > 1e-6 || pos_override.1.abs() > 1e-6).then_some(pos_override);
    let g_attrs = build_group_attrs(common, ctx, pos_opt, measured);
    let id = common.id.as_deref();

    let _ = write!(out, "<g{g_attrs}>");
    match node {
        DollyNode::Node { children, .. } => {
            for child in children {
                render_node(child, ctx, measured, (0.0, 0.0), None, out)?;
            }
        }
        DollyNode::Layout {
            width,
            height,
            direction,
            gap,
            padding,
            align,
            justify,
            children,
            ..
        } => {
            let cw = width.unwrap_or(avail.0);
            let ch = height.unwrap_or(avail.1);
            let pad = padding.as_ref().map_or((0.0, 0.0, 0.0, 0.0), DollyPadding::resolve);
            let boxes = compute_flex_children(
                &FlexLayoutInput {
                    container_w: cw,
                    container_h: ch,
                    direction: *direction,
                    gap: gap.unwrap_or(0.0),
                    padding: pad,
                    align: *align,
                    justify: *justify,
                    children,
                },
                ctx,
            );
            for (child, b) in children.iter().zip(boxes.iter()) {
                render_node(child, ctx, (b.w, b.h), (b.x, b.y), Some((b.w, b.h)), out)?;
            }
        }
        DollyNode::Rect {
            width,
            height,
            radius,
            paint,
            label,
            ..
        } => {
            let w = size_override.map_or(*width, |(sw, _)| sw);
            let h = size_override.map_or(*height, |(_, sh)| sh);
            let rx = ctx.resolve_prop(id, "radius", radius.as_ref(), 0.0).max(0.0);
            let (fill_str, stroke_str, sw) = resolve_shape_paint(ctx, id, paint);
            let _ = write!(
                out,
                "<rect x=\"0\" y=\"0\" width=\"{w:.2}\" height=\"{h:.2}\" rx=\"{rx:.2}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\"/>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
            if let Some(lbl) = label.as_deref().map(str::trim).filter(|s| !s.is_empty()) {
                let ink = ctx.theme.ink;
                let _ = write!(
                    out,
                    "<text x=\"{:.2}\" y=\"{:.2}\" text-anchor=\"middle\" dominant-baseline=\"central\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"13\" font-weight=\"600\" fill=\"{ink}\">{}</text>",
                    w * 0.5,
                    h * 0.5,
                    escape_xml_text(lbl),
                );
            }
        }
        DollyNode::Circle { cx, cy, radius, paint, .. } => {
            let r = ctx.resolve_prop(id, "radius", Some(radius), 24.0).max(0.0);
            let center_x = ctx.resolve_prop(id, "cx", cx.as_ref(), r);
            let center_y = ctx.resolve_prop(id, "cy", cy.as_ref(), r);
            let (fill_str, stroke_str, sw) = resolve_shape_paint(ctx, id, paint);
            let _ = write!(
                out,
                "<circle cx=\"{center_x:.2}\" cy=\"{center_y:.2}\" r=\"{r:.2}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\"/>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Line {
            x1, y1, x2, y2, stroke_style, ..
        } => {
            let vx1 = ctx.resolve_prop(id, "x1", Some(&x1.0), 0.0);
            let vy1 = ctx.resolve_prop(id, "y1", Some(&y1.0), 0.0);
            let vx2 = ctx.resolve_prop(id, "x2", Some(&x2.0), 120.0);
            let vy2 = ctx.resolve_prop(id, "y2", Some(&y2.0), 0.0);
            let (stroke_str, sw, prog) = resolve_stroke_attrs(ctx, id, stroke_style);
            let _ = write!(
                out,
                "<line x1=\"{vx1:.2}\" y1=\"{vy1:.2}\" x2=\"{vx2:.2}\" y2=\"{vy2:.2}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\"{prog}/>",
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Path { d, fill, stroke_style, .. } => {
            let fill_str = ctx.resolve_paint(fill.as_ref(), "none");
            let (stroke_str, sw, prog) = resolve_stroke_attrs(ctx, id, stroke_style);
            let _ = write!(
                out,
                "<path d=\"{}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\" stroke-linejoin=\"round\"{prog}/>",
                escape_xml_attr(d),
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::CubicBezier {
            p0,
            p1,
            p2,
            p3,
            fill,
            stroke_style,
            ..
        } => {
            let ((x0, y0), (x1, y1), (x2, y2), (x3, y3)) = (p0.xy(), p1.xy(), p2.xy(), p3.xy());
            let d = format!("M {x0:.2} {y0:.2} C {x1:.2} {y1:.2}, {x2:.2} {y2:.2}, {x3:.2} {y3:.2}");
            let fill_str = ctx.resolve_paint(fill.as_ref(), "none");
            let (stroke_str, sw, prog) = resolve_stroke_attrs(ctx, id, stroke_style);
            let _ = write!(
                out,
                "<path d=\"{d}\" fill=\"{}\" stroke=\"{}\" stroke-width=\"{sw:.2}\" stroke-linecap=\"round\"{prog}/>",
                escape_xml_attr(&fill_str),
                escape_xml_attr(&stroke_str),
            );
        }
        DollyNode::Txt {
            text,
            font_size,
            font_weight,
            fill,
            align,
            ..
        } => {
            let fs = ctx.resolve_prop(id, "fontSize", font_size.as_ref(), 14.0);
            let fw = font_weight.as_deref().unwrap_or("500");
            let fill_str = ctx.resolve_paint(fill.as_ref(), ctx.theme.ink);
            let anchor = match align.as_deref().unwrap_or("start") {
                "center" | "middle" => "middle",
                "right" | "end" => "end",
                _ => "start",
            };
            let _ = write!(
                out,
                "<text x=\"0\" y=\"{fs:.2}\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"{fs:.2}\" font-weight=\"{}\" text-anchor=\"{anchor}\" fill=\"{}\">{}</text>",
                escape_xml_attr(fw),
                escape_xml_attr(&fill_str),
                escape_xml_text(text),
            );
        }
        DollyNode::Img {
            src,
            width,
            height,
            radius,
            fit,
            ..
        } => {
            let w = size_override.map_or(*width, |(sw, _)| sw);
            let h = size_override.map_or(*height, |(_, sh)| sh);
            let par = match fit.as_deref().unwrap_or("contain") {
                "cover" => "xMidYMid slice",
                "fill" => "none",
                _ => "xMidYMid meet",
            };
            let clip_attr = radius.filter(|&r| r > 0.0).map_or_else(String::new, |r| {
                let cid = ctx.emit_clip_rect(0.0, 0.0, w, h, r);
                format!(" clip-path=\"url(#{cid})\"")
            });
            let _ = write!(
                out,
                "<image href=\"{}\" x=\"0\" y=\"0\" width=\"{w:.2}\" height=\"{h:.2}\" preserveAspectRatio=\"{par}\"{clip_attr}/>",
                escape_xml_attr(src),
            );
        }
        DollyNode::Svg {
            markup,
            width,
            height,
            start,
            end,
            ..
        } => {
            let doc = roxmltree::Document::parse(markup).map_err(|e| DollyError::InvalidSvg(e.to_string()))?;
            let root_el = doc.root_element();
            let (vb_x, vb_y, vb_w, vb_h) = parse_svg_viewbox_or_size(root_el).unwrap_or((0.0, 0.0, 160.0, 100.0));
            let target_w = width.unwrap_or(vb_w).max(1.0);
            let target_h = height.unwrap_or(vb_h).max(1.0);
            let sx = target_w / vb_w.max(1.0);
            let sy = target_h / vb_h.max(1.0);
            let default_start = ctx.resolve_prop(id, "start", start.as_ref(), 0.0);
            let default_end = ctx.resolve_prop(id, "end", end.as_ref(), 1.0);

            let mut decomposed = String::new();
            decompose_svg_element(root_el, ctx, default_start, default_end, &mut decomposed);

            let scale_attr = if (sx - 1.0).abs() > 1e-4 || (sy - 1.0).abs() > 1e-4 || vb_x.abs() > 1e-4 || vb_y.abs() > 1e-4 {
                format!(" transform=\"scale({sx:.4}, {sy:.4}) translate({:.2}, {:.2})\"", -vb_x, -vb_y)
            } else {
                String::new()
            };
            let _ = write!(out, "<g{scale_attr}>{decomposed}</g>");
        }
    }
    out.push_str("</g>");
    Ok(())
}

fn decompose_svg_element(el: roxmltree::Node<'_, '_>, ctx: &mut EvalCtx<'_>, default_start: f64, default_end: f64, out: &mut String) {
    if !el.is_element() {
        return;
    }
    let tag = el.tag_name().name();
    let sub_id = el.attribute("id").or_else(|| el.attribute("data-node")).map(str::to_owned).unwrap_or_else(|| {
        ctx.sub_seq += 1;
        format!("sub_{}", ctx.sub_seq)
    });

    if matches!(tag, "svg" | "g") {
        let tf = el
            .attribute("transform")
            .map(|t| format!(" transform=\"{}\"", escape_xml_attr(t)))
            .unwrap_or_default();
        if tag == "g" && !tf.is_empty() {
            let _ = write!(out, "<g data-dolly-sub=\"{}\"{tf}>", escape_xml_attr(&sub_id));
        }
        for child in el.children() {
            decompose_svg_element(child, ctx, default_start, default_end, out);
        }
        if tag == "g" && !tf.is_empty() {
            out.push_str("</g>");
        }
        return;
    }

    if !matches!(tag, "path" | "rect" | "circle" | "line") {
        return;
    }

    let sub_start = ctx.resolve_prop(Some(&sub_id), "start", None, default_start);
    let sub_end = ctx.resolve_prop(Some(&sub_id), "end", None, default_end);
    let sub_opacity = ctx.resolve_prop(Some(&sub_id), "opacity", None, 1.0).clamp(0.0, 1.0);
    let prog = stroke_progress_attrs(sub_start, sub_end, None);

    let _ = write!(out, "<{tag} data-dolly-sub=\"{}\"", escape_xml_attr(&sub_id));
    for attr in el.attributes() {
        let name = attr.name();
        if matches!(name, "data-dolly-sub" | "pathLength" | "stroke-dasharray" | "stroke-dashoffset") && !prog.is_empty() {
            continue;
        }
        if name == "opacity" && (sub_opacity - 1.0).abs() > 1e-6 {
            continue;
        }
        let resolved_val = ctx.theme.resolve_css_var(attr.value());
        let _ = write!(out, " {name}=\"{}\"", escape_xml_attr(&resolved_val));
    }
    if (sub_opacity - 1.0).abs() > 1e-6 {
        let _ = write!(out, " opacity=\"{sub_opacity:.3}\"");
    }
    out.push_str(&prog);
    out.push_str("/>");
}

pub(super) fn parse_svg_viewbox_or_size(el: roxmltree::Node<'_, '_>) -> Option<(f64, f64, f64, f64)> {
    if let Some(vb) = el.attribute("viewBox") {
        let nums: Vec<f64> = vb
            .split(|c: char| c.is_ascii_whitespace() || c == ',')
            .filter(|s| !s.is_empty())
            .filter_map(|s| s.parse::<f64>().ok())
            .collect();
        if nums.len() == 4 {
            return Some((nums[0], nums[1], nums[2], nums[3]));
        }
    }
    let w = el.attribute("width").and_then(|s| s.trim_end_matches("px").parse::<f64>().ok())?;
    let h = el.attribute("height").and_then(|s| s.trim_end_matches("px").parse::<f64>().ok())?;
    Some((0.0, 0.0, w, h))
}

/// Renders a single deterministic SVG poster frame for a Dolly 2D scene spec or `@dolly/2d` script.
pub fn render_dolly_poster_svg(source: &str, poster_time_secs: Option<f64>, dark: bool) -> Result<String, String> {
    let kind = validate_dolly_source(source).map_err(|e| e.to_string())?;
    let t = poster_time_secs.unwrap_or(0.0);
    match kind {
        DollySourceKind::Json(spec) => evaluate_dolly_frame(&spec, t, dark).map_err(|e| e.to_string()),
        DollySourceKind::Script2d { source: script } => {
            if let Ok(eval) = crate::runtime::evaluate_dolly_script(&script, t, dark, crate::runtime::DollyRuntimeLimits::default()) {
                return Ok(eval.svg);
            }
            Ok(render_script_poster_svg(&script, t, dark))
        }
    }
}

fn render_script_poster_svg(script: &str, t_secs: f64, dark: bool) -> String {
    let theme = ThemeColors::new(dark);
    let mut labels = Vec::new();
    for needle in ["label:", "text:"] {
        let mut idx = 0;
        while let Some(pos) = script[idx..].find(needle) {
            let after = &script[idx + pos + needle.len()..];
            if let Some(q) = extract_quoted_string(after) {
                labels.push(q);
            }
            idx += pos + needle.len();
            if labels.len() >= 4 {
                break;
            }
        }
    }
    let summary = if labels.is_empty() {
        format!("@dolly/2d Scene · {:.1}s", use_time(t_secs))
    } else {
        labels.join(" → ")
    };
    format!(
        "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"640\" height=\"220\" viewBox=\"0 0 640 220\">\
         <rect x=\"1\" y=\"1\" width=\"638\" height=\"218\" rx=\"10\" fill=\"{}\" stroke=\"{}\" stroke-width=\"1.5\"/>\
         <rect x=\"24\" y=\"24\" width=\"112\" height=\"26\" rx=\"13\" fill=\"{}\" opacity=\"0.16\"/>\
         <text x=\"80\" y=\"41\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"11\" font-weight=\"600\" fill=\"{}\">DOLLY 2D</text>\
         <text x=\"320\" y=\"118\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"15\" font-weight=\"600\" fill=\"{}\">{}</text>\
         <text x=\"320\" y=\"146\" text-anchor=\"middle\" font-family=\"{SYSTEM_FONT_STACK}\" font-size=\"11\" fill=\"{}\">Poster frame at t = {:.2}s</text>\
         </svg>",
        theme.surface,
        theme.line,
        theme.accent,
        theme.accent,
        theme.ink,
        escape_xml_text(&summary),
        theme.line,
        use_time(t_secs),
    )
}

fn extract_quoted_string(s: &str) -> Option<String> {
    let trimmed = s.trim_start();
    let quote = trimmed.chars().next()?;
    if quote != '"' && quote != '\'' {
        return None;
    }
    let rest = &trimmed[1..];
    let end = rest.find(quote)?;
    let inner = rest[..end].trim();
    (!inner.is_empty()).then(|| inner.to_owned())
}

pub(super) fn sanitize_id(raw: &str) -> String {
    let cleaned: String = raw
        .chars()
        .map(|c| if c.is_ascii_alphanumeric() || c == '_' || c == '-' { c } else { '_' })
        .collect();
    if cleaned.is_empty() { "id".to_owned() } else { cleaned }
}

pub(super) fn escape_xml_attr(raw: &str) -> String {
    raw.replace('&', "&amp;").replace('"', "&quot;").replace('<', "&lt;").replace('>', "&gt;")
}

fn escape_xml_text(raw: &str) -> String {
    raw.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;")
}

#[cfg(test)]
mod tests {
    use super::super::*;

    #[test]
    fn rejects_3d_and_metal_constructs() {
        for bad in [
            r#"{"root":{"kind":"node3d","children":[]}}"#,
            r#"{"root":{"kind":"camera3d"}}"#,
            r#"{"root":{"kind":"mesh","children":[]}}"#,
            r#"{"metalShader":"blur.metal","root":{"kind":"node","children":[]}}"#,
            r#"{"postProcess":true,"root":{"kind":"node","children":[]}}"#,
            r#"{"videoToolbox":true,"root":{"kind":"node","children":[]}}"#,
            "scene(({ node3d }) => node3d())",
            "scene(({ Rect }) => Rect({ renderer: 'metal', shader: 'foo.metal' }))",
            "scene(({ camera3d }) => camera3d())",
        ] {
            let err = validate_dolly_source(bad).expect_err(&format!("expected 3D/Metal rejection for: {bad}"));
            assert!(matches!(err, DollyError::Unsupported3dOrMetal(_)), "unexpected error: {err:?}");
        }

        // Valid 2D scenes containing '2d' or '#3d5a2a' hex colors must NOT be rejected.
        let valid_2d = r##"{"root":{"kind":"rect","width":120,"height":40,"fill":"#3d5a2a","label":"Dolly 2D"}}"##;
        assert!(matches!(validate_dolly_source(valid_2d), Ok(DollySourceKind::Json(_))));
    }

    #[test]
    fn computes_row_and_column_flex_layout_coordinates() {
        let spec_json = r##"{
            "width": 500,
            "height": 200,
            "root": {
                "kind": "layout",
                "direction": "row",
                "gap": 20,
                "padding": 10,
                "align": "center",
                "justify": "start",
                "children": [
                    { "id": "a", "kind": "rect", "width": 100, "height": 40 },
                    {
                        "id": "col",
                        "kind": "layout",
                        "direction": "column",
                        "gap": 8,
                        "children": [
                            { "id": "b1", "kind": "rect", "width": 80, "height": 20 },
                            { "id": "b2", "kind": "rect", "width": 80, "height": 20 }
                        ]
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid flex spec") else {
            panic!("expected json");
        };
        let svg = evaluate_dolly_frame(&spec, 0.0, false).expect("render flex frame");
        assert!(svg.contains("data-dolly-id=\"a\" transform=\"translate(10.00, 80.00)\""), "svg: {svg}");
        assert!(svg.contains("data-dolly-id=\"col\" transform=\"translate(130.00, 76.00)\""), "svg: {svg}");
        assert!(svg.contains("data-dolly-id=\"b2\" transform=\"translate(0.00, 28.00)\""), "svg: {svg}");
    }

    #[test]
    fn use_time_is_order_independent_and_spring_converges() {
        let spec_json = r##"{
            "width": 400,
            "height": 120,
            "duration": 3,
            "root": {
                "kind": "node",
                "children": [
                    {
                        "id": "box",
                        "kind": "rect",
                        "x": { "spring": { "mass": 1.0, "stiffness": 180.0, "damping": 18.0, "from": 0.0, "to": 200.0, "delay": 0.2 } },
                        "y": { "keyframes": [
                            { "t": 0.0, "value": 10.0, "ease": "easeInOutCubic" },
                            { "t": 2.0, "value": 50.0, "ease": "linear" }
                        ] },
                        "width": 40,
                        "height": 40
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid spec") else {
            panic!("expected json");
        };

        let first_15 = evaluate_dolly_frame(&spec, 1.5, false).unwrap();
        let _jump_02 = evaluate_dolly_frame(&spec, 0.2, false).unwrap();
        let _jump_30 = evaluate_dolly_frame(&spec, 3.0, false).unwrap();
        let second_15 = evaluate_dolly_frame(&spec, 1.5, false).unwrap();
        assert_eq!(first_15, second_15, "useTime(t) must be strictly order-independent");

        let spring = SpringConfig {
            mass: 1.0,
            stiffness: 180.0,
            damping: 18.0,
            from: 0.0,
            to: 200.0,
            delay: Some(0.2),
        };
        assert!((eval_spring(&spring, 0.1) - 0.0).abs() < 1e-6);
        assert!((eval_spring(&spring, 0.2) - 0.0).abs() < 1e-6);
        assert!((eval_spring(&spring, 3.0) - 200.0).abs() < 1e-3);
        assert!((eval_easing(EaseKind::EaseOutBack, 1.0) - 1.0).abs() < 1e-6);
    }

    #[test]
    fn decomposes_svg_elements_and_renders_stroke_growth() {
        let spec_json = r##"{
            "width": 320,
            "height": 180,
            "root": {
                "kind": "node",
                "children": [
                    {
                        "id": "arch",
                        "kind": "svg",
                        "width": 200,
                        "height": 100,
                        "start": 0.0,
                        "end": { "keyframes": [ { "t": 0.0, "value": 0.0 }, { "t": 1.0, "value": 1.0 } ] },
                        "markup": "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 200 100\"><g><rect id=\"box1\" x=\"10\" y=\"10\" width=\"50\" height=\"30\"/><circle id=\"dot1\" cx=\"100\" cy=\"25\" r=\"10\"/><line id=\"wire1\" x1=\"60\" y1=\"25\" x2=\"90\" y2=\"25\"/><path id=\"arc1\" d=\"M 110 25 Q 140 5 170 25\"/></g></svg>"
                    },
                    {
                        "id": "curve",
                        "kind": "cubicBezier",
                        "p0": [10, 120],
                        "p1": [80, 90],
                        "p2": [140, 150],
                        "p3": [220, 120],
                        "start": 0.25,
                        "end": 0.75
                    }
                ]
            }
        }"##;
        let DollySourceKind::Json(spec) = validate_dolly_source(spec_json).expect("valid svg spec") else {
            panic!("expected json");
        };
        let frame_half = evaluate_dolly_frame(&spec, 0.5, false).expect("render half");
        for sub_id in ["box1", "dot1", "wire1", "arc1"] {
            assert!(frame_half.contains(&format!("data-dolly-sub=\"{sub_id}\"")), "missing {sub_id}");
        }
        assert!(frame_half.contains("pathLength=\"1000\""));
        assert!(frame_half.contains("stroke-dashoffset=\"500.00\""));
        assert!(frame_half.contains("stroke-dasharray=\"500.00 1000\" stroke-dashoffset=\"-250.00\""));
    }

    #[test]
    fn renders_gradients_masks_shadows_and_zero_external_fonts() {
        let spec_json = r##"{
            "width": 320,
            "height": 160,
            "masks": [
                { "id": "m1", "children": [ { "kind": "circle", "cx": 80, "cy": 60, "r": 50, "fill": "#FFFFFF" } ] }
            ],
            "root": {
                "kind": "node",
                "children": [
                    {
                        "kind": "rect",
                        "x": 20,
                        "y": 20,
                        "width": 140,
                        "height": 80,
                        "radius": 12,
                        "mask": "m1",
                        "shadows": [ { "dx": 0, "dy": 4, "blur": 10, "color": "#1F1914", "opacity": 0.2 } ],
                        "fill": {
                            "kind": "linearGradient",
                            "id": "g1",
                            "stops": [
                                { "offset": 0.0, "color": "#FAF4E6" },
                                { "offset": 1.0, "color": "#E3ECE1" }
                            ]
                        },
                        "label": "Masked Card"
                    },
                    {
                        "kind": "txt",
                        "x": 20,
                        "y": 130,
                        "text": "Hello",
                        "fill": {
                            "kind": "radialGradient",
                            "id": "rg1",
                            "stops": [ { "offset": 0.0, "color": "#4D7A2A" }, { "offset": 1.0, "color": "#1F1914" } ]
                        }
                    }
                ]
            }
        }"##;
        let svg = render_dolly_poster_svg(spec_json, Some(0.5), false).expect("render gradients/masks/shadows");
        assert!(svg.contains("<linearGradient id=\"g1\""));
        assert!(svg.contains("<radialGradient id=\"rg1\""));
        assert!(svg.contains("<mask id=\"m1\""));
        assert!(svg.contains("<filter id=\"dolly_shadow_"));
        assert!(svg.contains("font-family=\"PingFang SC, SF Pro Text, sans-serif\""));
        assert!(!svg.contains("@font-face"));
        assert!(!svg.contains("https://"));
    }

    #[test]
    fn spring_easing_and_keyframes_stay_finite_on_degenerate_inputs() {
        assert_eq!(eval_easing(EaseKind::Linear, f64::NAN), 0.0);
        let extreme = SpringConfig {
            mass: 1.0,
            stiffness: 1.0,
            damping: 1e200,
            from: 0.0,
            to: 100.0,
            delay: None,
        };
        assert!(eval_spring(&extreme, 1.0).is_finite());
        let inf_k = SpringConfig {
            stiffness: f64::INFINITY,
            ..extreme
        };
        assert!(eval_spring(&inf_k, 1.0).is_finite());

        let kfs = [
            Keyframe {
                t: 0.0,
                value: 10.0,
                ease: EaseKind::Linear,
            },
            Keyframe {
                t: f64::NAN,
                value: 999.0,
                ease: EaseKind::Linear,
            },
            Keyframe {
                t: 1.0,
                value: 20.0,
                ease: EaseKind::Linear,
            },
        ];
        assert!((eval_keyframes(&kfs, 0.5) - 15.0).abs() < 1e-6);
    }
}
