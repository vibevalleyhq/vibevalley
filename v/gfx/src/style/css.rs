use std::f64::consts::PI;
use std::fmt;

use crate::style::named_colors::NAMED_COLOR_VALUES;
use crate::style::paint::Shadow;

/// An sRGB colour with straight alpha, each channel in `0.0..=1.0`.
#[derive(Clone, Copy, Debug, PartialEq)]
pub struct Color {
    pub r: f64,
    pub g: f64,
    pub b: f64,
    pub a: f64,
}

impl Color {
    pub const TRANSPARENT: Self = Self {
        r: 0.0,
        g: 0.0,
        b: 0.0,
        a: 0.0,
    };

    pub const BLACK: Self = Self {
        r: 0.0,
        g: 0.0,
        b: 0.0,
        a: 1.0,
    };

    pub const fn new(r: f64, g: f64, b: f64, a: f64) -> Self {
        Self { r, g, b, a }
    }

    pub fn with_alpha(self, k: f64) -> Self {
        Self {
            r: self.r,
            g: self.g,
            b: self.b,
            a: self.a * k,
        }
    }

    /// Formats as `rgba(r, g, b, a)` with 8-bit RGB channels and alpha rounded to thousandths.
    pub fn css_text(self) -> String {
        let byte = |x: f64| -> i64 { (x * 255.0).round() as i64 };
        let a_q = (self.a * 1000.0).round() / 1000.0;
        let a_str = if a_q.is_finite() && a_q.fract() == 0.0 {
            format!("{a_q:.1}")
        } else {
            format!("{a_q}")
        };
        format!("rgba({}, {}, {}, {})", byte(self.r), byte(self.g), byte(self.b), a_str)
    }
}

/// A CSS length as written.
#[derive(Clone, Copy, Debug, PartialEq)]
pub enum Length {
    Px(f64),
    Percent(f64),
    Em(f64),
    Rem(f64),
    Auto,
}

impl Length {
    pub fn is_finite(self) -> bool {
        match self {
            Self::Px(x) | Self::Percent(x) | Self::Em(x) | Self::Rem(x) => x.is_finite(),
            Self::Auto => true,
        }
    }

    pub fn resolve(self, font_size: f64, base: Option<f64>) -> Option<f64> {
        match self {
            Self::Px(v) => Some(v),
            Self::Em(v) => Some(v * font_size),
            Self::Rem(v) => Some(v * 16.0),
            Self::Percent(v) => base.map(|b| b * v / 100.0),
            Self::Auto => None,
        }
    }
}

/// A CSS value error, preserving `"{property}: {value}: {reason}"`.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct StyleError {
    pub property: String,
    pub value: String,
    pub reason: String,
}

impl fmt::Display for StyleError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{}: {}: {}", self.property, self.value, self.reason)
    }
}

impl std::error::Error for StyleError {}

/// A token of a CSS value.
#[derive(Clone, Debug, PartialEq)]
pub enum Token {
    Ident(String),
    Number(f64, String),
    Percent(f64),
    Hash(String),
    String(String),
    Function(String, Vec<Vec<Token>>),
    Comma,
    Slash,
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub struct ScanError {
    pub reason: String,
}

/// Splits a CSS value into tokens. Functions nest; their arguments are split at their own commas.
pub struct Scanner {
    chars: Vec<char>,
    i: usize,
}

impl Scanner {
    pub fn tokens(text: &str) -> Result<Vec<Token>, ScanError> {
        let mut s = Self {
            chars: text.chars().collect(),
            i: 0,
        };
        let list = s.list(None)?;
        let mut out = Vec::new();
        for (idx, g) in list.into_iter().enumerate() {
            if idx > 0 {
                out.push(Token::Comma);
            }
            out.extend(g);
        }
        Ok(out)
    }

    fn list(&mut self, until: Option<char>) -> Result<Vec<Vec<Token>>, ScanError> {
        let mut groups: Vec<Vec<Token>> = vec![Vec::new()];
        loop {
            self.skip_space();
            if self.i >= self.chars.len() {
                if until.is_some() {
                    return Err(ScanError {
                        reason: "missing )".to_string(),
                    });
                }
                return Ok(groups);
            }
            let c = self.chars[self.i];
            if Some(c) == until {
                self.i += 1;
                return Ok(groups);
            }
            match c {
                ',' => {
                    self.i += 1;
                    groups.push(Vec::new());
                }
                '/' => {
                    self.i += 1;
                    groups.last_mut().unwrap().push(Token::Slash);
                }
                '#' => {
                    self.i += 1;
                    let h = self.take(|ch| ch.is_alphabetic() || ch.is_numeric());
                    groups.last_mut().unwrap().push(Token::Hash(h));
                }
                '"' | '\'' => {
                    self.i += 1;
                    let text = self.take(|ch| ch != c);
                    if self.i < self.chars.len() {
                        self.i += 1;
                    }
                    groups.last_mut().unwrap().push(Token::String(text));
                }
                _ if c.is_numeric() || c == '.' || ((c == '-' || c == '+') && self.next().is_some_and(|n| n.is_numeric() || n == '.')) => {
                    let num = self.number()?;
                    groups.last_mut().unwrap().push(num);
                }
                _ if c.is_alphabetic() || c == '-' || c == '_' => {
                    let name = self.take(|ch| ch.is_alphabetic() || ch.is_numeric() || ch == '-' || ch == '_');
                    if self.i < self.chars.len() && self.chars[self.i] == '(' {
                        self.i += 1;
                        let args = self.list(Some(')'))?;
                        groups.last_mut().unwrap().push(Token::Function(name.to_lowercase(), args));
                    } else {
                        groups.last_mut().unwrap().push(Token::Ident(name.to_lowercase()));
                    }
                }
                _ => {
                    return Err(ScanError {
                        reason: format!("unexpected {c}"),
                    });
                }
            }
        }
    }

    fn next(&self) -> Option<char> {
        self.chars.get(self.i + 1).copied()
    }

    fn skip_space(&mut self) {
        while self.i < self.chars.len() && self.chars[self.i].is_whitespace() {
            self.i += 1;
        }
    }

    fn take<F>(&mut self, keep: F) -> String
    where
        F: Fn(char) -> bool,
    {
        let start = self.i;
        while self.i < self.chars.len() && keep(self.chars[self.i]) {
            self.i += 1;
        }
        self.chars[start..self.i].iter().collect()
    }

    fn number(&mut self) -> Result<Token, ScanError> {
        let start = self.i;
        if self.chars[self.i] == '-' || self.chars[self.i] == '+' {
            self.i += 1;
        }
        while self.i < self.chars.len() && (self.chars[self.i].is_numeric() || self.chars[self.i] == '.') {
            self.i += 1;
        }
        if self.i < self.chars.len()
            && (self.chars[self.i] == 'e' || self.chars[self.i] == 'E')
            && self.i + 1 < self.chars.len()
            && (self.chars[self.i + 1].is_numeric()
                || ((self.chars[self.i + 1] == '-' || self.chars[self.i + 1] == '+') && self.i + 2 < self.chars.len() && self.chars[self.i + 2].is_numeric()))
        {
            self.i += 2;
            while self.i < self.chars.len() && self.chars[self.i].is_numeric() {
                self.i += 1;
            }
        }
        let s: String = self.chars[start..self.i].iter().collect();
        let value: f64 = s.parse().map_err(|_| ScanError {
            reason: "bad number".to_string(),
        })?;
        if self.i < self.chars.len() && self.chars[self.i] == '%' {
            self.i += 1;
            return Ok(Token::Percent(value));
        }
        let unit = self.take(|ch| ch.is_alphabetic()).to_lowercase();
        Ok(Token::Number(value, unit))
    }
}

/// Reads one value of a property; errors carry `property` and `text`.
pub struct ValueReader<'a> {
    pub property: &'a str,
    pub text: &'a str,
}

impl<'a> ValueReader<'a> {
    pub fn fail(&self, reason: impl Into<String>) -> StyleError {
        StyleError {
            property: self.property.to_string(),
            value: self.text.to_string(),
            reason: reason.into(),
        }
    }

    pub fn tokens(&self) -> Result<Vec<Token>, StyleError> {
        Scanner::tokens(self.text).map_err(|e| self.fail(e.reason))
    }

    pub fn length(&self, t: &Token, allow_auto: bool, allow_percent: bool) -> Result<Length, StyleError> {
        match t {
            Token::Number(v, unit) => match unit.as_str() {
                "px" => Ok(Length::Px(*v)),
                "" if *v == 0.0 => Ok(Length::Px(0.0)),
                "em" => Ok(Length::Em(*v)),
                "rem" => Ok(Length::Rem(*v)),
                "pt" => Ok(Length::Px(*v * 4.0 / 3.0)),
                _ => Err(self.fail(format!("unit {unit} is not supported"))),
            },
            Token::Percent(v) if allow_percent => Ok(Length::Percent(*v)),
            Token::Ident(s) if allow_auto && s == "auto" => Ok(Length::Auto),
            _ => Err(self.fail("expected a length")),
        }
    }

    pub fn number(&self, t: &Token) -> Result<f64, StyleError> {
        match t {
            Token::Number(v, unit) if unit.is_empty() => Ok(*v),
            _ => Err(self.fail("expected a number")),
        }
    }

    /// An angle in radians.
    pub fn angle(&self, t: &Token) -> Result<f64, StyleError> {
        let Token::Number(v, unit) = t else {
            return Err(self.fail("expected an angle"));
        };
        match unit.as_str() {
            "deg" => Ok(*v * PI / 180.0),
            "rad" => Ok(*v),
            "turn" => Ok(*v * 2.0 * PI),
            "grad" => Ok(*v * PI / 200.0),
            "" if *v == 0.0 => Ok(0.0),
            _ => Err(self.fail(format!("unit {unit} is not an angle"))),
        }
    }

    pub fn color(&self, t: &Token) -> Result<Color, StyleError> {
        match t {
            Token::Hash(h) => self.hex_color(h),
            Token::Ident(name) => named_color(name).ok_or_else(|| self.fail(format!("unknown colour {name}"))),
            Token::Function(name, args) if matches!(name.as_str(), "rgb" | "rgba" | "hsl" | "hsla") => {
                let mut parts: Vec<&Token> = args.iter().flat_map(|g| g.iter()).filter(|tok| !matches!(tok, Token::Slash)).collect();
                let one = Token::Number(1.0, String::new());
                if parts.len() == 3 {
                    parts.push(&one);
                }
                if parts.len() != 4 {
                    return Err(self.fail(format!("{name}() needs 3 or 4 values")));
                }
                let alpha = match parts[3] {
                    Token::Percent(v) => *v / 100.0,
                    Token::Number(v, u) if u.is_empty() => *v,
                    _ => return Err(self.fail("bad alpha")),
                };
                if name.starts_with("rgb") {
                    let mut ch = [0.0_f64; 3];
                    for (idx, p) in parts[0..3].iter().enumerate() {
                        ch[idx] = match p {
                            Token::Number(v, u) if u.is_empty() => *v / 255.0,
                            Token::Percent(v) => *v / 100.0,
                            _ => return Err(self.fail("bad rgb() channel")),
                        };
                    }
                    return Ok(Color::new(clamp01(ch[0]), clamp01(ch[1]), clamp01(ch[2]), clamp01(alpha)));
                }
                let hue = match parts[0] {
                    Token::Number(v, u) if u.is_empty() => *v,
                    other => self.angle(other)? * 180.0 / PI,
                };
                let (Token::Percent(s), Token::Percent(l)) = (parts[1], parts[2]) else {
                    return Err(self.fail("hsl() needs % saturation and lightness"));
                };
                Ok(hsl(hue, *s / 100.0, *l / 100.0, clamp01(alpha)))
            }
            _ => Err(self.fail("expected a colour")),
        }
    }

    fn hex_color(&self, h: &str) -> Result<Color, StyleError> {
        let mut digits = Vec::with_capacity(h.len());
        for c in h.chars() {
            let Some(d) = c.to_digit(16) else {
                return Err(self.fail("bad hex colour"));
            };
            digits.push(d);
        }
        match digits.len() {
            3 | 4 => {
                let r = (digits[0] * 17) as f64 / 255.0;
                let g = (digits[1] * 17) as f64 / 255.0;
                let b = (digits[2] * 17) as f64 / 255.0;
                let a = if digits.len() == 4 { (digits[3] * 17) as f64 / 255.0 } else { 1.0 };
                Ok(Color::new(r, g, b, a))
            }
            6 | 8 => {
                let r = (digits[0] * 16 + digits[1]) as f64 / 255.0;
                let g = (digits[2] * 16 + digits[3]) as f64 / 255.0;
                let b = (digits[4] * 16 + digits[5]) as f64 / 255.0;
                let a = if digits.len() == 8 {
                    (digits[6] * 16 + digits[7]) as f64 / 255.0
                } else {
                    1.0
                };
                Ok(Color::new(r, g, b, a))
            }
            _ => Err(self.fail("bad hex colour")),
        }
    }
}

#[inline]
pub fn clamp(x: f64, lo: f64, hi: f64) -> f64 {
    x.max(lo).min(hi)
}

#[inline]
fn clamp01(x: f64) -> f64 {
    clamp(x, 0.0, 1.0)
}

fn hsl(h: f64, s: f64, l: f64, a: f64) -> Color {
    let hue = ((h % 360.0) + 360.0) % 360.0 / 360.0;
    let q = if l < 0.5 { l * (1.0 + s) } else { l + s - l * s };
    let p = 2.0 * l - q;
    let channel = |t0: f64| -> f64 {
        let t = if t0 < 0.0 {
            t0 + 1.0
        } else if t0 > 1.0 {
            t0 - 1.0
        } else {
            t0
        };
        if t < 1.0 / 6.0 {
            p + (q - p) * 6.0 * t
        } else if t < 0.5 {
            q
        } else if t < 2.0 / 3.0 {
            p + (q - p) * (2.0 / 3.0 - t) * 6.0
        } else {
            p
        }
    };
    Color::new(channel(hue + 1.0 / 3.0), channel(hue), channel(hue - 1.0 / 3.0), a)
}

/// Looks up a CSS Color 4 named colour or `transparent`.
pub fn named_color(name: &str) -> Option<Color> {
    if name == "transparent" {
        return Some(Color::TRANSPARENT);
    }
    let idx = NAMED_COLOR_VALUES.binary_search_by_key(&name, |&(k, _)| k).ok()?;
    let rgb = NAMED_COLOR_VALUES[idx].1;
    Some(Color::new(
        ((rgb >> 16) & 255) as f64 / 255.0,
        ((rgb >> 8) & 255) as f64 / 255.0,
        (rgb & 255) as f64 / 255.0,
        1.0,
    ))
}

/// Matches Foundation `CharacterSet.whitespaces` (horizontal spaces / Unicode Zs).
pub fn is_swift_whitespace(c: char) -> bool {
    c == ' '
        || c == '\t'
        || c == '\u{00A0}'
        || c == '\u{1680}'
        || ('\u{2000}'..='\u{200A}').contains(&c)
        || c == '\u{202F}'
        || c == '\u{205F}'
        || c == '\u{3000}'
}

pub fn trim_swift_whitespaces(s: &str) -> &str {
    s.trim_matches(is_swift_whitespace)
}

/// Parses a CSS colour in any case; returns `StyleError` with `"color"` property on failure.
pub fn read_color(text: &str) -> Result<Color, StyleError> {
    let lowered = trim_swift_whitespaces(text).to_lowercase();
    let r = ValueReader {
        property: "color",
        text: &lowered,
    };
    let tokens = r.tokens()?;
    if tokens.len() != 1 {
        return Err(r.fail("expected one colour"));
    }
    r.color(&tokens[0])
}

/// A parsed CSS `font` shorthand.
#[derive(Clone, Debug, PartialEq)]
pub struct Font {
    pub families: String,
    pub size: f64,
    pub weight: i32,
    pub italic: bool,
}

fn font_weight_value(t: &Token, r: &ValueReader<'_>) -> Result<i32, StyleError> {
    match t {
        Token::Ident(s) if s == "normal" => Ok(400),
        Token::Ident(s) if s == "bold" => Ok(700),
        Token::Number(v, u) if u.is_empty() => Ok(clamp(*v, 1.0, 1000.0) as i32),
        _ => Err(r.fail("expected a font weight")),
    }
}

fn font_family_start(rest: &[Token]) -> String {
    match rest.first() {
        Some(Token::String(s)) => format!("\"{s}\""),
        Some(Token::Ident(s)) => s.clone(),
        _ => "\0".to_string(),
    }
}

fn find_case_insensitive(haystack: &str, needle: &str) -> Option<usize> {
    if needle.is_empty() {
        return Some(0);
    }
    let needle_lower: Vec<char> = needle.chars().flat_map(|c| c.to_lowercase()).collect();
    for (byte_idx, _) in haystack.char_indices() {
        let mut hay_iter = haystack[byte_idx..].chars().flat_map(|c| c.to_lowercase());
        let mut matched = true;
        for &nc in &needle_lower {
            if hay_iter.next() != Some(nc) {
                matched = false;
                break;
            }
        }
        if matched {
            return Some(byte_idx);
        }
    }
    None
}

/// Parses the CSS `font` shorthand: `[style] [weight] size[/line-height] families`.
pub fn parse_font(text: &str) -> Result<Font, StyleError> {
    let trimmed = trim_swift_whitespaces(text);
    let r = ValueReader {
        property: "font",
        text: trimmed,
    };
    let tokens = r.tokens()?;
    let mut rest = tokens.as_slice();
    let mut italic = false;
    let mut weight = 400;
    let stop = |t: &Token| matches!(t, Token::Number(_, u) if !u.is_empty());
    while let Some(t) = rest.first() {
        if stop(t) {
            break;
        }
        match t {
            Token::Ident(s) if s == "normal" => {}
            Token::Ident(s) if s == "italic" || s == "oblique" => italic = true,
            _ => weight = font_weight_value(t, &r)?,
        }
        rest = &rest[1..];
    }
    let Some(first) = rest.first() else {
        return Err(r.fail("expected a size"));
    };
    let Some(size) = r.length(first, false, true)?.resolve(16.0, Some(16.0)) else {
        return Err(r.fail("expected a size in px"));
    };
    rest = &rest[1..];
    if matches!(rest.first(), Some(Token::Slash)) {
        rest = &rest[rest.len().min(2)..];
    }
    let start_needle = font_family_start(rest);
    let Some(pos) = find_case_insensitive(r.text, &start_needle) else {
        return Err(r.fail("expected a font family after the size"));
    };
    Ok(Font {
        families: r.text[pos..].to_string(),
        size,
        weight,
        italic,
    })
}

/// Colour filter functions in a CSS `filter` list.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum ColorFilterFunction {
    Brightness,
    Contrast,
    Saturate,
    Grayscale,
    Sepia,
    Invert,
    Opacity,
}

impl ColorFilterFunction {
    pub fn parse(name: &str) -> Option<Self> {
        match name {
            "brightness" => Some(Self::Brightness),
            "contrast" => Some(Self::Contrast),
            "saturate" => Some(Self::Saturate),
            "grayscale" => Some(Self::Grayscale),
            "sepia" => Some(Self::Sepia),
            "invert" => Some(Self::Invert),
            "opacity" => Some(Self::Opacity),
            _ => None,
        }
    }
}

/// One step of a CSS `filter` list.
#[derive(Clone, Debug, PartialEq)]
pub enum FilterStep {
    Blur(f64),
    Color([f64; 20]),
    DropShadow(Shadow),
}

pub fn color_filter_matrix(function: ColorFilterFunction, amount: f64) -> [f64; 20] {
    let a = amount;
    let rgb = |m: [f64; 9], offset: f64| -> [f64; 20] {
        [
            m[0], m[1], m[2], 0.0, offset, m[3], m[4], m[5], 0.0, offset, m[6], m[7], m[8], 0.0, offset, 0.0, 0.0, 0.0, 1.0, 0.0,
        ]
    };
    match function {
        ColorFilterFunction::Brightness => rgb([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.0),
        ColorFilterFunction::Contrast => rgb([a, 0.0, 0.0, 0.0, a, 0.0, 0.0, 0.0, a], 0.5 - 0.5 * a),
        ColorFilterFunction::Saturate => rgb(
            [
                0.213 + 0.787 * a,
                0.715 - 0.715 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 + 0.285 * a,
                0.072 - 0.072 * a,
                0.213 - 0.213 * a,
                0.715 - 0.715 * a,
                0.072 + 0.928 * a,
            ],
            0.0,
        ),
        ColorFilterFunction::Grayscale => {
            let g = 1.0 - 1.0_f64.min(a);
            rgb(
                [
                    0.2126 + 0.7874 * g,
                    0.7152 - 0.7152 * g,
                    0.0722 - 0.0722 * g,
                    0.2126 - 0.2126 * g,
                    0.7152 + 0.2848 * g,
                    0.0722 - 0.0722 * g,
                    0.2126 - 0.2126 * g,
                    0.7152 - 0.7152 * g,
                    0.0722 + 0.9278 * g,
                ],
                0.0,
            )
        }
        ColorFilterFunction::Sepia => {
            let s = 1.0 - 1.0_f64.min(a);
            rgb(
                [
                    0.393 + 0.607 * s,
                    0.769 - 0.769 * s,
                    0.189 - 0.189 * s,
                    0.349 - 0.349 * s,
                    0.686 + 0.314 * s,
                    0.168 - 0.168 * s,
                    0.272 - 0.272 * s,
                    0.534 - 0.534 * s,
                    0.131 + 0.869 * s,
                ],
                0.0,
            )
        }
        ColorFilterFunction::Invert => {
            let i = 1.0_f64.min(a);
            rgb([1.0 - 2.0 * i, 0.0, 0.0, 0.0, 1.0 - 2.0 * i, 0.0, 0.0, 0.0, 1.0 - 2.0 * i], i)
        }
        ColorFilterFunction::Opacity => [
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            1.0,
            0.0,
            0.0,
            0.0,
            0.0,
            0.0,
            1.0_f64.min(a),
            0.0,
        ],
    }
}

pub fn hue_rotate(angle: f64) -> [f64; 20] {
    let c = angle.cos();
    let s = angle.sin();
    [
        0.213 + c * 0.787 - s * 0.213,
        0.715 - c * 0.715 - s * 0.715,
        0.072 - c * 0.072 + s * 0.928,
        0.0,
        0.0,
        0.213 - c * 0.213 + s * 0.143,
        0.715 + c * 0.285 + s * 0.140,
        0.072 - c * 0.072 - s * 0.283,
        0.0,
        0.0,
        0.213 - c * 0.213 - s * 0.787,
        0.715 - c * 0.715 + s * 0.715,
        0.072 + c * 0.928 + s * 0.072,
        0.0,
        0.0,
        0.0,
        0.0,
        0.0,
        1.0,
        0.0,
    ]
}

/// Parses a CSS `filter` list, returning empty for `""` or `"none"`.
pub fn parse_filter(text: &str) -> Result<Vec<FilterStep>, StyleError> {
    let t = trim_swift_whitespaces(text);
    if t.is_empty() || t.to_lowercase() == "none" {
        return Ok(Vec::new());
    }
    let r = ValueReader { property: "filter", text: t };
    let tokens = r.tokens()?;
    filter_list(&tokens, &r)
}

fn filter_list(tokens: &[Token], r: &ValueReader<'_>) -> Result<Vec<FilterStep>, StyleError> {
    let mut list = Vec::new();
    for t in tokens {
        let Token::Function(f, args) = t else {
            return Err(r.fail("expected filter functions"));
        };
        if let Some(function) = ColorFilterFunction::parse(f) {
            let mut amount = 1.0;
            if let Some(tok) = args.first().and_then(|g| g.first()) {
                amount = match tok {
                    Token::Percent(v) => *v / 100.0,
                    _ => r.number(tok)?,
                };
            }
            if !(amount >= 0.0) {
                return Err(r.fail(format!("{f}() takes an amount of 0 or more")));
            }
            list.push(FilterStep::Color(color_filter_matrix(function, amount)));
            continue;
        }
        match f.as_str() {
            "blur" => {
                if args.len() != 1 || args[0].len() != 1 {
                    return Err(r.fail("blur() needs a length in px"));
                }
                let Length::Px(v) = r.length(&args[0][0], false, false)? else {
                    return Err(r.fail("blur() needs a length in px"));
                };
                list.push(FilterStep::Blur(v));
            }
            "drop-shadow" => {
                let flat: Vec<Token> = args.iter().flat_map(|g| g.iter().cloned()).collect();
                list.push(FilterStep::DropShadow(r.shadow(&flat)?));
            }
            "hue-rotate" => {
                let mut angle = 0.0;
                if let Some(tok) = args.first().and_then(|g| g.first()) {
                    angle = r.angle(tok)?;
                }
                list.push(FilterStep::Color(hue_rotate(angle)));
            }
            _ => return Err(r.fail(format!("{f}() is not supported"))),
        }
    }
    Ok(list)
}
