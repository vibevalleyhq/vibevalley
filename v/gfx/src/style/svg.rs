use std::f64::consts::PI;

/// `PathVerb` raw values matching `Sources/DollyGraphics/Draw/Protocol.generated.swift`.
pub const PATH_VERB_MOVE: f64 = 1.0;
pub const PATH_VERB_LINE: f64 = 2.0;
pub const PATH_VERB_QUAD: f64 = 3.0;
pub const PATH_VERB_CUBIC: f64 = 4.0;
pub const PATH_VERB_CLOSE: f64 = 5.0;

/// Extracts numbers from a list attribute (`0 0 34 43`, `1,2 3,4`).
pub fn numbers(s: &str) -> Vec<f64> {
    let mut out = Vec::new();
    let mut cur = String::new();
    let push = |out: &mut Vec<f64>, cur: &mut String| {
        if let Ok(v) = cur.parse::<f64>() {
            out.push(v);
        }
        cur.clear();
    };
    for ch in s.chars() {
        if ch.is_numeric() || ch == '.' || ((ch == 'e' || ch == 'E') && !cur.is_empty()) {
            if ch == '.' && cur.contains('.') && !cur.contains('e') {
                push(&mut out, &mut cur);
            }
            cur.push(ch);
        } else if ch == '-' || ch == '+' {
            if cur.ends_with('e') || cur.ends_with('E') {
                cur.push(ch);
            } else {
                push(&mut out, &mut cur);
                cur.push(ch);
            }
        } else {
            push(&mut out, &mut cur);
        }
    }
    push(&mut out, &mut cur);
    out
}

/// Matches Swift `Character.isNewline` (LF, VT, FF, CR, NEL, LS, PS).
fn is_swift_newline(c: char) -> bool {
    matches!(c, '\n' | '\r' | '\u{000B}' | '\u{000C}' | '\u{0085}' | '\u{2028}' | '\u{2029}')
}

/// Parses an SVG arc command's numbers (`rx ry rotation large-arc sweep x y`),
/// reading each flag as one character (`0` or `1`).
pub fn arc_numbers(s: &str) -> Vec<f64> {
    let mut out = Vec::new();
    let chars: Vec<char> = s.chars().collect();
    let mut i = 0;
    let skip = |i: &mut usize| {
        while *i < chars.len() && (chars[*i] == ' ' || chars[*i] == ',' || is_swift_newline(chars[*i]) || chars[*i] == '\t') {
            *i += 1;
        }
    };
    let number = |i: &mut usize| -> Option<f64> {
        skip(i);
        let mut t = String::new();
        let mut seen_dot = false;
        let mut seen_e = false;
        while *i < chars.len() {
            let c = chars[*i];
            if c.is_numeric() {
                t.push(c);
            } else if c == '.' && !seen_dot && !seen_e {
                seen_dot = true;
                t.push(c);
            } else if (c == 'e' || c == 'E') && !seen_e && !t.is_empty() {
                seen_e = true;
                t.push(c);
            } else if (c == '-' || c == '+') && (t.is_empty() || t.ends_with('e') || t.ends_with('E')) {
                t.push(c);
            } else {
                break;
            }
            *i += 1;
        }
        t.parse::<f64>().ok()
    };
    let flag = |i: &mut usize| -> Option<f64> {
        skip(i);
        if *i < chars.len() && (chars[*i] == '0' || chars[*i] == '1') {
            let v = if chars[*i] == '1' { 1.0 } else { 0.0 };
            *i += 1;
            Some(v)
        } else {
            None
        }
    };
    while let (Some(rx), Some(ry), Some(rot), Some(large), Some(sweep), Some(x), Some(y)) = (
        number(&mut i),
        number(&mut i),
        number(&mut i),
        flag(&mut i),
        flag(&mut i),
        number(&mut i),
        number(&mut i),
    ) {
        out.extend_from_slice(&[rx, ry, rot, large, sweep, x, y]);
    }
    out
}

/// Parses SVG path `d` into compact path ops using `PATH_VERB_*` codes.
pub fn parse_path_data(d: &str) -> Vec<f64> {
    let mut tokens: Vec<char> = Vec::new();
    let mut values: Vec<Vec<f64>> = Vec::new();
    let mut cur = String::new();
    let flush = |tokens: &[char], values: &mut [Vec<f64>], cur: &mut String| {
        if cur.is_empty() {
            return;
        }
        let arc = matches!(tokens.last(), Some('A' | 'a'));
        let parsed = if arc { arc_numbers(cur) } else { numbers(cur) };
        values.last_mut().unwrap().extend(parsed);
        cur.clear();
    };
    for ch in d.chars() {
        if "MmLlHhVvCcSsQqTtAaZz".contains(ch) {
            flush(&tokens, &mut values, &mut cur);
            tokens.push(ch);
            values.push(Vec::new());
        } else if !tokens.is_empty() {
            cur.push(ch);
        }
    }
    flush(&tokens, &mut values, &mut cur);

    let mut out = Vec::new();
    let mut pos = (0.0_f64, 0.0_f64);
    let mut start = (0.0_f64, 0.0_f64);
    let mut last_control: Option<(f64, f64)> = None;
    let mut last_quad: Option<(f64, f64)> = None;

    for (cmd, v) in tokens.into_iter().zip(values) {
        let rel = cmd.is_ascii_lowercase();
        let c = cmd.to_ascii_uppercase();
        let pt = |pos: (f64, f64), x: f64, y: f64| -> (f64, f64) { if rel { (pos.0 + x, pos.1 + y) } else { (x, y) } };
        let mut i = 0;
        loop {
            match c {
                'M' if i + 1 < v.len() => {
                    pos = pt(pos, v[i], v[i + 1]);
                    if i == 0 {
                        out.extend_from_slice(&[PATH_VERB_MOVE, pos.0, pos.1]);
                        start = pos;
                    } else {
                        out.extend_from_slice(&[PATH_VERB_LINE, pos.0, pos.1]);
                    }
                    i += 2;
                    last_control = None;
                    last_quad = None;
                }
                'L' if i + 1 < v.len() => {
                    pos = pt(pos, v[i], v[i + 1]);
                    out.extend_from_slice(&[PATH_VERB_LINE, pos.0, pos.1]);
                    i += 2;
                    last_control = None;
                    last_quad = None;
                }
                'H' if i < v.len() => {
                    pos = (if rel { pos.0 + v[i] } else { v[i] }, pos.1);
                    out.extend_from_slice(&[PATH_VERB_LINE, pos.0, pos.1]);
                    i += 1;
                    last_control = None;
                    last_quad = None;
                }
                'V' if i < v.len() => {
                    pos = (pos.0, if rel { pos.1 + v[i] } else { v[i] });
                    out.extend_from_slice(&[PATH_VERB_LINE, pos.0, pos.1]);
                    i += 1;
                    last_control = None;
                    last_quad = None;
                }
                'C' if i + 5 < v.len() => {
                    let c1 = pt(pos, v[i], v[i + 1]);
                    let c2 = pt(pos, v[i + 2], v[i + 3]);
                    let e = pt(pos, v[i + 4], v[i + 5]);
                    out.extend_from_slice(&[PATH_VERB_CUBIC, c1.0, c1.1, c2.0, c2.1, e.0, e.1]);
                    pos = e;
                    last_control = Some(c2);
                    last_quad = None;
                    i += 6;
                }
                'S' if i + 3 < v.len() => {
                    let c1 = last_control.map(|lc| (2.0 * pos.0 - lc.0, 2.0 * pos.1 - lc.1)).unwrap_or(pos);
                    let c2 = pt(pos, v[i], v[i + 1]);
                    let e = pt(pos, v[i + 2], v[i + 3]);
                    out.extend_from_slice(&[PATH_VERB_CUBIC, c1.0, c1.1, c2.0, c2.1, e.0, e.1]);
                    pos = e;
                    last_control = Some(c2);
                    last_quad = None;
                    i += 4;
                }
                'Q' if i + 3 < v.len() => {
                    let q = pt(pos, v[i], v[i + 1]);
                    let e = pt(pos, v[i + 2], v[i + 3]);
                    out.extend_from_slice(&[PATH_VERB_QUAD, q.0, q.1, e.0, e.1]);
                    pos = e;
                    last_quad = Some(q);
                    last_control = None;
                    i += 4;
                }
                'T' if i + 1 < v.len() => {
                    let q = last_quad.map(|lq| (2.0 * pos.0 - lq.0, 2.0 * pos.1 - lq.1)).unwrap_or(pos);
                    let e = pt(pos, v[i], v[i + 1]);
                    out.extend_from_slice(&[PATH_VERB_QUAD, q.0, q.1, e.0, e.1]);
                    pos = e;
                    last_quad = Some(q);
                    last_control = None;
                    i += 2;
                }
                'A' if i + 6 < v.len() => {
                    let e = pt(pos, v[i + 5], v[i + 6]);
                    arc_to_cubics(&mut out, pos, e, v[i], v[i + 1], v[i + 2] * PI / 180.0, v[i + 3] != 0.0, v[i + 4] != 0.0);
                    pos = e;
                    last_control = None;
                    last_quad = None;
                    i += 7;
                }
                'Z' => {
                    out.push(PATH_VERB_CLOSE);
                    pos = start;
                    last_control = None;
                    last_quad = None;
                }
                _ => i = v.len(),
            }
            if i >= v.len() || c == 'Z' {
                break;
            }
        }
    }
    out
}

#[allow(clippy::too_many_arguments)]
fn arc_to_cubics(out: &mut Vec<f64>, a: (f64, f64), b: (f64, f64), rx0: f64, ry0: f64, phi: f64, large: bool, sweep: bool) {
    let mut rx = rx0.abs();
    let mut ry = ry0.abs();
    if !(rx.is_finite() && ry.is_finite() && rx > 0.0 && ry > 0.0 && phi.is_finite() && a != b) {
        out.extend_from_slice(&[PATH_VERB_LINE, b.0, b.1]);
        return;
    }
    let cp = phi.cos();
    let sp = phi.sin();
    let dx = (a.0 - b.0) / 2.0;
    let dy = (a.1 - b.1) / 2.0;
    let x1 = cp * dx + sp * dy;
    let y1 = -sp * dx + cp * dy;
    let lambda = (x1 * x1) / (rx * rx) + (y1 * y1) / (ry * ry);
    if lambda > 1.0 {
        rx *= lambda.sqrt();
        ry *= lambda.sqrt();
    }
    let num = rx * rx * ry * ry - rx * rx * y1 * y1 - ry * ry * x1 * x1;
    let den = rx * rx * y1 * y1 + ry * ry * x1 * x1;
    let k = (if large == sweep { -1.0 } else { 1.0 }) * (num / den).max(0.0).sqrt();
    let cx1 = k * rx * y1 / ry;
    let cy1 = -k * ry * x1 / rx;
    let cx = cp * cx1 - sp * cy1 + (a.0 + b.0) / 2.0;
    let cy = sp * cx1 + cp * cy1 + (a.1 + b.1) / 2.0;
    let angle = |ux: f64, uy: f64, vx: f64, vy: f64| -> f64 {
        let s = if ux * vy - uy * vx < 0.0 { -1.0 } else { 1.0 };
        s * ((ux * vx + uy * vy) / (ux.hypot(uy) * vx.hypot(vy))).min(1.0).max(-1.0).acos()
    };
    let t1 = angle(1.0, 0.0, (x1 - cx1) / rx, (y1 - cy1) / ry);
    let mut dt = angle((x1 - cx1) / rx, (y1 - cy1) / ry, (-x1 - cx1) / rx, (-y1 - cy1) / ry);
    if !sweep && dt > 0.0 {
        dt -= 2.0 * PI;
    } else if sweep && dt < 0.0 {
        dt += 2.0 * PI;
    }
    if !(t1.is_finite() && dt.is_finite() && cx.is_finite() && cy.is_finite()) {
        out.extend_from_slice(&[PATH_VERB_LINE, b.0, b.1]);
        return;
    }
    let segments = 1_usize.max((dt.abs() / (PI / 2.0)).ceil() as usize);
    let step = dt / (segments as f64);
    let kappa = 4.0 / 3.0 * (step / 4.0).tan();
    let point = |t: f64| -> (f64, f64) { (cx + rx * t.cos() * cp - ry * t.sin() * sp, cy + rx * t.cos() * sp + ry * t.sin() * cp) };
    let derivative = |t: f64| -> (f64, f64) { (-rx * t.sin() * cp - ry * t.cos() * sp, -rx * t.sin() * sp + ry * t.cos() * cp) };
    let mut t = t1;
    for _ in 0..segments {
        let p0 = point(t);
        let p1 = point(t + step);
        let d0 = derivative(t);
        let d1 = derivative(t + step);
        out.extend_from_slice(&[
            PATH_VERB_CUBIC,
            p0.0 + kappa * d0.0,
            p0.1 + kappa * d0.1,
            p1.0 - kappa * d1.0,
            p1.1 - kappa * d1.1,
            p1.0,
            p1.1,
        ]);
        t += step;
    }
}
