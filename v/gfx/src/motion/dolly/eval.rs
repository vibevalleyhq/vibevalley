//! Animation curve evaluation, theme palette resolution, SVG defs builder, and flex layout.

use std::fmt::Write as _;

use super::render::{escape_xml_attr, parse_svg_viewbox_or_size, sanitize_id};
use super::spec::{
    AnimNumber, DollyGradient, DollyGradientStop, DollyNode, DollyPadding, DollyPaint, DollyShadow, DollyTrack, EaseKind, FlexAlign, FlexDirection,
    FlexJustify, Keyframe, SpringConfig,
};

/// Pure deterministic evaluation of `t` clamping negative/non-finite inputs to `0.0`.
pub fn use_time(t_secs: f64) -> f64 {
    if t_secs.is_finite() { t_secs.max(0.0) } else { 0.0 }
}

/// Evaluates an easing curve at normalized progress `u` in `[0.0, 1.0]`.
pub fn eval_easing(ease: EaseKind, u: f64) -> f64 {
    let u = if u.is_finite() { u.clamp(0.0, 1.0) } else { 0.0 };
    match ease {
        EaseKind::Linear => u,
        EaseKind::EaseInOutCubic => {
            if u < 0.5 {
                4.0 * u * u * u
            } else {
                1.0 - (-2.0 * u + 2.0).powi(3) / 2.0
            }
        }
        EaseKind::EaseOutBack => {
            let c1 = 1.70158;
            let c3 = c1 + 1.0;
            1.0 + c3 * (u - 1.0).powi(3) + c1 * (u - 1.0).powi(2)
        }
    }
}

/// Analytical damped harmonic spring curve evaluated purely as a function of time `t`.
pub fn eval_spring(spring: &SpringConfig, t_secs: f64) -> f64 {
    let from = if spring.from.is_finite() { spring.from } else { 0.0 };
    let to = if spring.to.is_finite() { spring.to } else { from };
    let t = use_time(t_secs);
    let delay = spring.delay.filter(|d| d.is_finite()).unwrap_or(0.0).max(0.0);
    if t <= delay {
        return from;
    }
    let dt = t - delay;
    let m = if spring.mass.is_finite() { spring.mass.max(0.001) } else { 1.0 };
    let k = if spring.stiffness.is_finite() { spring.stiffness.max(0.001) } else { 180.0 };
    let c = if spring.damping.is_finite() { spring.damping.max(0.0) } else { 18.0 };
    let x0 = from - to;
    if x0.abs() <= 1e-12 {
        return to;
    }
    let omega0 = (k / m).sqrt();
    let zeta = (c / (2.0 * (k * m).sqrt())).min(1e6);
    let displacement = if zeta < 1.0 - 1e-6 {
        let omega_d = omega0 * (1.0 - zeta * zeta).sqrt();
        (-zeta * omega0 * dt).exp() * x0 * ((omega_d * dt).cos() + (zeta * omega0 / omega_d) * (omega_d * dt).sin())
    } else if (zeta - 1.0).abs() <= 1e-6 {
        (-omega0 * dt).exp() * x0 * (1.0 + omega0 * dt)
    } else {
        let s = omega0 * (zeta * zeta - 1.0).sqrt();
        let r1 = -omega0 * zeta + s;
        let r2 = -omega0 * zeta - s;
        let denom = r2 - r1;
        if denom.abs() <= 1e-12 {
            0.0
        } else {
            let c1 = (r2 * x0) / denom;
            let c2 = (-r1 * x0) / denom;
            c1 * (r1 * dt).exp() + c2 * (r2 * dt).exp()
        }
    };
    let out = to + displacement;
    if out.is_finite() { out } else { to }
}

/// Evaluates a keyframe list deterministically at `t_secs`.
pub fn eval_keyframes(keyframes: &[Keyframe], t_secs: f64) -> f64 {
    let mut sorted: Vec<Keyframe> = keyframes.iter().filter(|k| k.t.is_finite() && k.value.is_finite()).cloned().collect();
    if sorted.is_empty() {
        return 0.0;
    }
    sorted.sort_by(|a, b| a.t.total_cmp(&b.t));
    let t = use_time(t_secs);
    if t <= sorted[0].t {
        return sorted[0].value;
    }
    if t >= sorted[sorted.len() - 1].t {
        return sorted[sorted.len() - 1].value;
    }
    for pair in sorted.windows(2) {
        let a = &pair[0];
        let b = &pair[1];
        if t >= a.t && t <= b.t {
            let span = b.t - a.t;
            if span <= 1e-12 {
                return b.value;
            }
            let u = eval_easing(a.ease, (t - a.t) / span);
            return a.value + (b.value - a.value) * u;
        }
    }
    sorted[sorted.len() - 1].value
}

pub(super) fn eval_anim_number(val: &AnimNumber, t_secs: f64) -> f64 {
    match val {
        AnimNumber::Static(v) => *v,
        AnimNumber::SpringWrapper { spring } => eval_spring(spring, t_secs),
        AnimNumber::KeyframesWrapper { keyframes } | AnimNumber::Timeline(keyframes) => eval_keyframes(keyframes, t_secs),
    }
}

pub(super) struct ThemeColors {
    pub dark: bool,
    pub bg: &'static str,
    pub ink: &'static str,
    pub surface: &'static str,
    pub line: &'static str,
    pub accent: &'static str,
}

impl ThemeColors {
    pub(super) fn new(dark: bool) -> Self {
        if dark {
            Self {
                dark: true,
                bg: "#191816",
                ink: "#ECEBE8",
                surface: "#22201D",
                line: "#3E3A35",
                accent: "#7FAE4F",
            }
        } else {
            Self {
                dark: false,
                bg: "#FCFCFB",
                ink: "#1F1914",
                surface: "#FAF4E6",
                line: "#7C6447",
                accent: "#4D7A2A",
            }
        }
    }

    pub(super) fn resolve_css_var(&self, raw: &str) -> String {
        if !raw.contains("var(--vv-") {
            return raw.to_owned();
        }
        let vars: &[(&str, &str)] = if self.dark {
            &[
                ("var(--vv-page)", "#191816"),
                ("var(--vv-side)", "#151412"),
                ("var(--vv-surface)", "#22201D"),
                ("var(--vv-ink)", "#ECEBE8"),
                ("var(--vv-line)", "#675E54"),
                ("var(--vv-accent)", "#7FAE4F"),
                ("var(--vv-leaf)", "#8DBB5C"),
                ("var(--vv-wheat)", "#E5A93C"),
                ("var(--vv-berry)", "#E88272"),
                ("var(--vv-water)", "#6AA6DC"),
                ("var(--vv-ok-soft)", "#253819"),
                ("var(--vv-warn-soft)", "#382B16"),
                ("var(--vv-bad-soft)", "#3D211C"),
            ]
        } else {
            &[
                ("var(--vv-page)", "#FCFCFB"),
                ("var(--vv-side)", "#F6F5F3"),
                ("var(--vv-surface)", "#FAF4E6"),
                ("var(--vv-ink)", "#1F1914"),
                ("var(--vv-line)", "#7C6447"),
                ("var(--vv-accent)", "#4D7A2A"),
                ("var(--vv-leaf)", "#74A046"),
                ("var(--vv-wheat)", "#E5A93C"),
                ("var(--vv-berry)", "#A83A2C"),
                ("var(--vv-water)", "#2C6AA3"),
                ("var(--vv-ok-soft)", "#E8F0DE"),
                ("var(--vv-warn-soft)", "#FBF0D9"),
                ("var(--vv-bad-soft)", "#F8E4E0"),
            ]
        };
        let mut out = raw.to_owned();
        for (pat, concrete) in vars {
            out = out.replace(pat, concrete);
        }
        out
    }
}

pub(super) struct EvalCtx<'a> {
    pub t: f64,
    pub theme: ThemeColors,
    pub tracks: &'a [DollyTrack],
    pub defs_out: String,
    pub def_seq: usize,
    pub sub_seq: usize,
}

impl<'a> EvalCtx<'a> {
    pub(super) fn resolve_prop(&self, id: Option<&str>, prop: &str, inline: Option<&AnimNumber>, default_val: f64) -> f64 {
        if let Some(target_id) = id
            && let Some(track) = self.tracks.iter().find(|tr| tr.target == target_id && tr.property == prop)
        {
            if let Some(spring) = &track.spring {
                return eval_spring(spring, self.t);
            }
            if let Some(kfs) = &track.keyframes {
                return eval_keyframes(kfs, self.t);
            }
        }
        inline.map_or(default_val, |v| eval_anim_number(v, self.t))
    }

    pub(super) fn resolve_paint(&mut self, paint: Option<&DollyPaint>, fallback: &str) -> String {
        match paint {
            None => fallback.to_owned(),
            Some(DollyPaint::Color(c)) => self.theme.resolve_css_var(c),
            Some(DollyPaint::Gradient(grad)) => {
                let id = self.emit_gradient(grad);
                format!("url(#{id})")
            }
        }
    }

    fn emit_gradient_stops(&mut self, stops: &[DollyGradientStop]) {
        for stop in stops {
            let op = stop.opacity.map(|o| format!(" stop-opacity=\"{o:.3}\"")).unwrap_or_default();
            let _ = write!(
                self.defs_out,
                "<stop offset=\"{}\" stop-color=\"{}\"{op}/>",
                pct_attr(stop.offset),
                escape_xml_attr(&stop.color),
            );
        }
    }

    pub(super) fn emit_gradient(&mut self, grad: &DollyGradient) -> String {
        match grad {
            DollyGradient::LinearGradient { id, x1, y1, x2, y2, stops } => {
                let gid = sanitize_id(id);
                let _ = write!(
                    self.defs_out,
                    "<linearGradient id=\"{gid}\" x1=\"{}\" y1=\"{}\" x2=\"{}\" y2=\"{}\">",
                    pct_attr(x1.unwrap_or(0.0)),
                    pct_attr(y1.unwrap_or(0.0)),
                    pct_attr(x2.unwrap_or(1.0)),
                    pct_attr(y2.unwrap_or(0.0)),
                );
                self.emit_gradient_stops(stops);
                self.defs_out.push_str("</linearGradient>");
                gid
            }
            DollyGradient::RadialGradient { id, cx, cy, r, fx, fy, stops } => {
                let gid = sanitize_id(id);
                let fx_attr = fx.map(|v| format!(" fx=\"{}\"", pct_attr(v))).unwrap_or_default();
                let fy_attr = fy.map(|v| format!(" fy=\"{}\"", pct_attr(v))).unwrap_or_default();
                let _ = write!(
                    self.defs_out,
                    "<radialGradient id=\"{gid}\" cx=\"{}\" cy=\"{}\" r=\"{}\"{fx_attr}{fy_attr}>",
                    pct_attr(cx.unwrap_or(0.5)),
                    pct_attr(cy.unwrap_or(0.5)),
                    pct_attr(r.unwrap_or(0.5)),
                );
                self.emit_gradient_stops(stops);
                self.defs_out.push_str("</radialGradient>");
                gid
            }
        }
    }

    pub(super) fn emit_shadow_filter(&mut self, shadows: &[DollyShadow]) -> String {
        self.def_seq += 1;
        let fid = format!("dolly_shadow_{}", self.def_seq);
        let _ = write!(self.defs_out, "<filter id=\"{fid}\" x=\"-35%\" y=\"-35%\" width=\"170%\" height=\"170%\">");
        for (i, s) in shadows.iter().enumerate() {
            let std_dev = (s.blur * 0.5).max(0.0);
            let op = s.opacity.unwrap_or(1.0).clamp(0.0, 1.0);
            let _ = write!(
                self.defs_out,
                "<feGaussianBlur in=\"SourceAlpha\" stdDeviation=\"{std_dev:.2}\" result=\"b_{i}\"/>\
                 <feOffset in=\"b_{i}\" dx=\"{:.2}\" dy=\"{:.2}\" result=\"o_{i}\"/>\
                 <feFlood flood-color=\"{}\" flood-opacity=\"{op:.3}\" result=\"f_{i}\"/>\
                 <feComposite in=\"f_{i}\" in2=\"o_{i}\" operator=\"in\" result=\"c_{i}\"/>",
                s.dx,
                s.dy,
                escape_xml_attr(&s.color),
            );
        }
        self.defs_out.push_str("<feMerge>");
        for i in 0..shadows.len() {
            let _ = write!(self.defs_out, "<feMergeNode in=\"c_{i}\"/>");
        }
        self.defs_out.push_str("<feMergeNode in=\"SourceGraphic\"/></feMerge></filter>");
        fid
    }

    pub(super) fn emit_clip_rect(&mut self, x: f64, y: f64, w: f64, h: f64, radius: f64) -> String {
        self.def_seq += 1;
        let cid = format!("dolly_clip_{}", self.def_seq);
        let rx_attr = if radius > 0.0 { format!(" rx=\"{radius:.2}\"") } else { String::new() };
        let _ = write!(
            self.defs_out,
            "<clipPath id=\"{cid}\"><rect x=\"{x:.2}\" y=\"{y:.2}\" width=\"{w:.2}\" height=\"{h:.2}\"{rx_attr}/></clipPath>"
        );
        cid
    }
}

fn pct_attr(v: f64) -> String {
    if (0.0..=1.0).contains(&v) {
        format!("{:.1}%", v * 100.0)
    } else {
        format!("{v:.2}")
    }
}

pub(super) fn measure_node(node: &DollyNode, ctx: &EvalCtx<'_>) -> (f64, f64) {
    match node {
        DollyNode::Rect { width, height, .. } | DollyNode::Img { width, height, .. } => (*width, *height),
        DollyNode::Circle { radius, .. } => {
            let r = eval_anim_number(radius, ctx.t).max(0.0);
            (r * 2.0, r * 2.0)
        }
        DollyNode::Line { x1, y1, x2, y2, .. } => {
            let vx1 = eval_anim_number(&x1.0, ctx.t);
            let vy1 = eval_anim_number(&y1.0, ctx.t);
            let vx2 = eval_anim_number(&x2.0, ctx.t);
            let vy2 = eval_anim_number(&y2.0, ctx.t);
            ((vx2 - vx1).abs().max(1.0), (vy2 - vy1).abs().max(1.0))
        }
        DollyNode::CubicBezier { p0, p1, p2, p3, .. } => {
            let pts = [p0.xy(), p1.xy(), p2.xy(), p3.xy()];
            let min_x = pts.iter().map(|p| p.0).fold(f64::INFINITY, f64::min);
            let max_x = pts.iter().map(|p| p.0).fold(f64::NEG_INFINITY, f64::max);
            let min_y = pts.iter().map(|p| p.1).fold(f64::INFINITY, f64::min);
            let max_y = pts.iter().map(|p| p.1).fold(f64::NEG_INFINITY, f64::max);
            ((max_x - min_x).max(1.0), (max_y - min_y).max(1.0))
        }
        DollyNode::Path { .. } => (120.0, 64.0),
        DollyNode::Txt { text, font_size, common, .. } => {
            let fs = ctx.resolve_prop(common.id.as_deref(), "fontSize", font_size.as_ref(), 14.0);
            ((text.chars().count() as f64 * fs * 0.62).max(fs), fs * 1.35)
        }
        DollyNode::Svg { markup, width, height, .. } => {
            if let (Some(w), Some(h)) = (*width, *height) {
                return (w, h);
            }
            let vb = roxmltree::Document::parse(markup)
                .ok()
                .and_then(|doc| parse_svg_viewbox_or_size(doc.root_element()));
            let (vw, vh) = vb.map_or((160.0, 100.0), |(_, _, w, h)| (w, h));
            (width.unwrap_or(vw), height.unwrap_or(vh))
        }
        DollyNode::Node { width, height, children, .. } => {
            if let (Some(w), Some(h)) = (*width, *height) {
                return (w, h);
            }
            let (mut max_w, mut max_h) = (0.0_f64, 0.0_f64);
            for c in children {
                let (cw, ch) = measure_node(c, ctx);
                max_w = max_w.max(cw);
                max_h = max_h.max(ch);
            }
            (width.unwrap_or(max_w), height.unwrap_or(max_h))
        }
        DollyNode::Layout {
            width,
            height,
            direction,
            gap,
            padding,
            children,
            ..
        } => {
            let (pt, pr, pb, pl) = padding.as_ref().map_or((0.0, 0.0, 0.0, 0.0), DollyPadding::resolve);
            let gap_val = gap.unwrap_or(0.0);
            let (mut sum_main, mut max_cross) = (0.0, 0.0_f64);
            for (idx, child) in children.iter().enumerate() {
                let (cw, ch) = measure_node(child, ctx);
                let (main, cross) = match direction {
                    FlexDirection::Row => (cw, ch),
                    FlexDirection::Column => (ch, cw),
                };
                sum_main += main + if idx > 0 { gap_val } else { 0.0 };
                max_cross = max_cross.max(cross);
            }
            match direction {
                FlexDirection::Row => (width.unwrap_or(sum_main + pl + pr), height.unwrap_or(max_cross + pt + pb)),
                FlexDirection::Column => (width.unwrap_or(max_cross + pl + pr), height.unwrap_or(sum_main + pt + pb)),
            }
        }
    }
}

#[derive(Clone, Copy)]
pub(super) struct ComputedBox {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

pub(super) struct FlexLayoutInput<'a> {
    pub container_w: f64,
    pub container_h: f64,
    pub direction: FlexDirection,
    pub gap: f64,
    pub padding: (f64, f64, f64, f64),
    pub align: FlexAlign,
    pub justify: FlexJustify,
    pub children: &'a [DollyNode],
}

pub(super) fn compute_flex_children(input: &FlexLayoutInput<'_>, ctx: &EvalCtx<'_>) -> Vec<ComputedBox> {
    let &FlexLayoutInput {
        container_w,
        container_h,
        direction,
        gap,
        padding: (pt, pr, pb, pl),
        align,
        justify,
        children,
    } = input;
    let inner_w = (container_w - pl - pr).max(0.0);
    let inner_h = (container_h - pt - pb).max(0.0);
    let n = children.len();
    if n == 0 {
        return Vec::new();
    }

    let sizes: Vec<(f64, f64)> = children.iter().map(|c| measure_node(c, ctx)).collect();
    let (main_avail, cross_avail) = match direction {
        FlexDirection::Row => (inner_w, inner_h),
        FlexDirection::Column => (inner_h, inner_w),
    };
    let content_main: f64 = sizes
        .iter()
        .map(|&(w, h)| match direction {
            FlexDirection::Row => w,
            FlexDirection::Column => h,
        })
        .sum::<f64>()
        + gap * (n.saturating_sub(1) as f64);

    let extra_main = (main_avail - content_main).max(0.0);
    let (mut cursor, step_extra) = match justify {
        FlexJustify::Start => (0.0, gap),
        FlexJustify::Center => (extra_main * 0.5, gap),
        FlexJustify::End => (extra_main, gap),
        FlexJustify::SpaceBetween => (0.0, if n > 1 { gap + extra_main / ((n - 1) as f64) } else { gap }),
        FlexJustify::SpaceAround => {
            let slot = extra_main / (n as f64);
            (slot * 0.5, gap + slot)
        }
    };

    let mut out = Vec::with_capacity(n);
    for &(cw, ch) in &sizes {
        let (main_sz, cross_sz) = match direction {
            FlexDirection::Row => (cw, ch),
            FlexDirection::Column => (ch, cw),
        };
        let final_cross = match align {
            FlexAlign::Stretch => cross_avail.max(cross_sz),
            _ => cross_sz,
        };
        let cross_pos = match align {
            FlexAlign::Start | FlexAlign::Stretch => 0.0,
            FlexAlign::Center => (cross_avail - final_cross) * 0.5,
            FlexAlign::End => cross_avail - final_cross,
        };
        let box_item = match direction {
            FlexDirection::Row => ComputedBox {
                x: pl + cursor,
                y: pt + cross_pos,
                w: main_sz,
                h: final_cross,
            },
            FlexDirection::Column => ComputedBox {
                x: pl + cross_pos,
                y: pt + cursor,
                w: final_cross,
                h: main_sz,
            },
        };
        out.push(box_item);
        cursor += main_sz + step_extra;
    }
    out
}
