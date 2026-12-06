//! Shared width-fitting, text-wrapping, and diagram layout helpers.

use crate::measure::{TextMeasurer, TextStyle};
use crate::svg::builder::{esc_text, rect_box};
use crate::text::label::{Label, layout_label};
use crate::{IconResolver, RenderOptions, Rendered};

const BREAKPOINT: f64 = 640.0;

/// Draws a chart whose plot can be any width so the whole diagram fits `max_width`.
pub fn fit_width<F>(options: &RenderOptions<'_>, natural: f64, least: f64, mut draw: F) -> Rendered
where
    F: FnMut(f64, bool) -> Rendered,
{
    let mut result = draw(natural, false);
    let Some(available) = options.max_width else {
        return result;
    };
    if available.is_nan() || available <= 0.0 || result.width <= available {
        return result;
    }
    let floor = least.min(natural);
    let mut plot = natural;
    result = draw(plot, true);
    for _round in 0..3 {
        if result.width <= available || plot <= floor {
            break;
        }
        plot = floor.max(plot - (result.width - available));
        result = draw(plot, true);
    }
    result
}

/// The width a title may take before wrapping.
pub fn title_room(options: &RenderOptions<'_>) -> f64 {
    match options.max_width {
        Some(available) if available > 0.0 => 80.0f64.max(available - 2.0 * options.padding.unwrap_or(8.0)),
        _ => 4000.0,
    }
}

pub fn cap_width(options: &RenderOptions<'_>, natural: f64, least: f64, around: f64) -> f64 {
    match options.max_width {
        Some(available) if available > 0.0 => least.min(natural).max(natural.min(available - around)),
        _ => natural,
    }
}

pub fn turn_to_fit<F>(options: &RenderOptions<'_>, mut draw: F) -> Rendered
where
    F: FnMut(bool) -> Rendered,
{
    let across = draw(false);
    let Some(available) = options.max_width else {
        return across;
    };
    if options.auto_direction == Some(false) || available.is_nan() || available <= 0.0 || across.width <= available {
        return across;
    }
    let breakpoint = match options.direction_breakpoint {
        Some(bp) if bp > 0.0 => bp,
        _ => BREAKPOINT,
    };
    if available >= breakpoint {
        return across;
    }
    let down = draw(true);
    if down.width < across.width { down } else { across }
}

pub fn runs_across(dir: Option<&str>) -> bool {
    matches!(dir, Some("LR" | "RL"))
}

pub fn tighten<F>(options: &RenderOptions<'_>, mut draw: F) -> Rendered
where
    F: FnMut(bool) -> Rendered,
{
    let loose = draw(false);
    let Some(available) = options.max_width else {
        return loose;
    };
    if available.is_nan() || available <= 0.0 || loose.width <= available {
        return loose;
    }
    let tight = draw(true);
    if tight.width < loose.width { tight } else { loose }
}

#[derive(Debug, Clone)]
pub struct Fitted {
    pub text: String,
    pub size: f64,
    pub width: f64,
}

/// Fits one line of text into `max` width by shrinking down to `min`, then truncating with `…`.
pub fn fit_text(text: &str, max: f64, size: f64, min: f64, measurer: &dyn TextMeasurer, style: TextStyle) -> Option<Fitted> {
    if text.is_empty() || max <= 0.0 {
        return None;
    }
    let mut width = measurer.width(text, size, style);
    if width <= max {
        return Some(Fitted {
            text: text.to_string(),
            size,
            width,
        });
    }
    let mut fitted = min.max(((size * max) / width).floor());
    while fitted >= min {
        width = measurer.width(text, fitted, style);
        if width <= max {
            return Some(Fitted {
                text: text.to_string(),
                size: fitted,
                width,
            });
        }
        fitted -= 1.0;
    }

    let chars: Vec<char> = text.chars().collect();
    let mut low = 0usize;
    let mut high = chars.len().saturating_sub(1);
    while low < high {
        let mid = (low + high + 1) >> 1;
        let prefix: String = chars[..mid].iter().collect();
        let cand = format!("{}…", prefix.trim_end());
        if measurer.width(&cand, min, style) <= max {
            low = mid;
        } else {
            high = mid - 1;
        }
    }
    if low == 0 {
        return None;
    }
    let prefix: String = chars[..low].iter().collect();
    let cut = format!("{}…", prefix.trim_end());
    width = measurer.width(&cut, min, style);
    if width <= max { Some(Fitted { text: cut, size: min, width }) } else { None }
}

fn is_br_tag_at(s: &str, at: usize) -> Option<usize> {
    let rest = &s[at..];
    if rest.len() < 4 || !rest.as_bytes()[0..3].eq_ignore_ascii_case(b"<br") {
        return None;
    }
    let bytes = rest.as_bytes();
    let mut i = 3;
    while i < bytes.len() && bytes[i].is_ascii_whitespace() {
        i += 1;
    }
    if i < bytes.len() && bytes[i] == b'/' {
        i += 1;
    }
    if i < bytes.len() && bytes[i] == b'>' { Some(at + i + 1) } else { None }
}

/// Lays out text where only `<br>` is markup; other tags and `:fa-` icon names render literally.
pub fn plain_label(raw: Option<&str>, measurer: &dyn TextMeasurer, size: f64, max: f64, base: TextStyle) -> Label {
    let Some(raw) = raw else {
        return layout_label(None, false, measurer, size, max, base, None, None);
    };
    let mut owned;
    let text = if raw.contains('<') || raw.contains(":fa-") {
        owned = String::with_capacity(raw.len() + 16);
        let mut i = 0;
        while i < raw.len() {
            if raw.as_bytes()[i] == b'<' {
                if let Some(end) = is_br_tag_at(raw, i) {
                    owned.push_str(&raw[i..end]);
                    i = end;
                    continue;
                }
                owned.push_str("&lt;");
                i += 1;
            } else if raw[i..].starts_with(":fa-") {
                owned.push_str("&colon;fa-");
                i += 4;
            } else {
                let ch = raw[i..].chars().next().unwrap();
                owned.push(ch);
                i += ch.len_utf8();
            }
        }
        owned.as_str()
    } else {
        raw
    };
    layout_label(Some(text), false, measurer, size, max, base, None, None)
}

/// Like `plain_label`, also cutting any single word wider than `max`.
pub fn fit_label(raw: Option<&str>, measurer: &dyn TextMeasurer, size: f64, max: f64, base: TextStyle) -> Label {
    let label = plain_label(raw, measurer, size, max, base);
    let Some(raw) = raw else {
        return label;
    };
    if label.width <= max {
        return label;
    }
    let mut out = String::with_capacity(raw.len() + 16);
    let mut width = 0.0f64;
    let mut i = 0;
    while i < raw.len() {
        let unit_end = if let Some(end) = is_br_tag_at(raw, i) {
            end
        } else if let Some(end) = encoded_placeholder_end(raw, i) {
            end
        } else if let Some(end) = html_entity_end(raw, i) {
            end
        } else {
            let ch = raw[i..].chars().next().unwrap();
            i + ch.len_utf8()
        };
        let unit = &raw[i..unit_end];
        if unit.trim().is_empty() || (unit.len() > 2 && unit.starts_with('<')) {
            width = 0.0;
        } else {
            let sample = if unit.len() > 2 && unit.chars().count() > 1 { "x" } else { unit };
            let w = measurer.width(sample, size, base);
            if width > 0.0 && width + w > max {
                out.push('\n');
                width = 0.0;
            }
            width += w;
        }
        out.push_str(unit);
        i = unit_end;
    }
    plain_label(Some(&out), measurer, size, max, base)
}

fn encoded_placeholder_end(s: &str, at: usize) -> Option<usize> {
    let rest = s[at..].strip_prefix("ﬂ°")?;
    let rest = rest.strip_prefix('°').unwrap_or(rest);
    let word_len = rest.bytes().take_while(|b| b.is_ascii_alphanumeric() || *b == b'_').count();
    if word_len == 0 {
        return None;
    }
    let after = &rest[word_len..];
    if after.starts_with("¶ß") {
        let consumed = s[at..].len() - after.len() + "¶ß".len();
        Some(at + consumed)
    } else {
        None
    }
}

fn html_entity_end(s: &str, at: usize) -> Option<usize> {
    let rest = s[at..].strip_prefix('&')?;
    let rest = rest.strip_prefix('#').unwrap_or(rest);
    let word_len = rest.bytes().take_while(|b| b.is_ascii_alphanumeric() || *b == b'_').count();
    if word_len == 0 {
        return None;
    }
    if rest.as_bytes().get(word_len) == Some(&b';') {
        let consumed = s[at..].len() - rest.len() + word_len + 1;
        Some(at + consumed)
    } else {
        None
    }
}

/// Whether `word` (lowercase ASCII) appears at byte index `at`, matching ASCII letters case-insensitively.
pub fn word_at(src: &str, at: usize, word: &str) -> bool {
    let bytes = src.as_bytes();
    let wbytes = word.as_bytes();
    if at + wbytes.len() > bytes.len() {
        return false;
    }
    for k in 0..wbytes.len() {
        let c = bytes[at + k];
        let w = wbytes[k];
        if c != w && !(w.is_ascii_lowercase() && c == w - 32) {
            return false;
        }
    }
    true
}

fn count_tildes(text: &str) -> usize {
    text.bytes().filter(|&b| b == b'~').count()
}

fn pair_tildes(text: &str) -> String {
    let count = count_tildes(text);
    if count <= 1 {
        return text.to_string();
    }
    let lead = !count.is_multiple_of(2) && text.starts_with('~');
    let mut chars: Vec<char> = text.chars().collect();
    let mut at: Vec<usize> = Vec::new();
    for (i, &c) in chars.iter().enumerate().skip(usize::from(lead)) {
        if c == '~' {
            at.push(i);
        }
    }
    let mut lo = 0;
    let mut hi = at.len().saturating_sub(1);
    while lo < hi {
        chars[at[lo]] = '<';
        chars[at[hi]] = '>';
        lo += 1;
        hi -= 1;
    }
    chars.into_iter().collect()
}

/// Turns `List~int~` into `List<int>`, preserving Mermaid's comma pairing rules.
pub fn parse_generic_types(input: &str) -> String {
    if !input.contains('~') {
        return input.to_string();
    }
    let mut sets: Vec<&str> = Vec::new();
    let mut start = 0;
    for (idx, _) in input.match_indices(',') {
        sets.push(&input[start..idx]);
        sets.push(",");
        start = idx + 1;
    }
    sets.push(&input[start..]);

    let mut output: Vec<String> = Vec::with_capacity(sets.len());
    let mut i = 0;
    while i < sets.len() {
        let set = sets[i];
        if set == "," && i > 0 && i + 1 < sets.len() && count_tildes(sets[i - 1]) == 1 && count_tildes(sets[i + 1]) == 1 {
            let combined = format!("{},{}", sets[i - 1], sets[i + 1]);
            output.pop();
            output.push(pair_tildes(&combined));
            i += 2;
            continue;
        }
        output.push(pair_tildes(set));
        i += 1;
    }
    output.concat()
}

pub fn icon_svg(name: &str, x: f64, y: f64, side: f64, icons: Option<&IconResolver<'_>>) -> String {
    let inner = icons.and_then(|f| f(name)).unwrap_or_default();
    format!(
        r#"<svg class="pele-icon" data-icon="{}" {} viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">{inner}</svg>"#,
        esc_text(name),
        rect_box(x, y, side, side)
    )
}
