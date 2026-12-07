//! MSL stdlib modules (`sdf`, `noise`, `color`, `camera`), `// @dolly:include` parsing,
//! `#line 1 "shader.msl"` injection, compile-error snippet annotation, and `GPUPass` /
//! `ShaderLayer` / Paper Shaders library assembly.

use std::fmt::{self, Write as _};

/// Errors returned when resolving MSL stdlib include directives.
#[derive(Clone, Debug, PartialEq, Eq)]
pub enum MslStdlibError {
    /// An unknown module name was passed to `@dolly:include` or `resolve`.
    UnknownInclude(String),
}

impl fmt::Display for MslStdlibError {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::UnknownInclude(name) => {
                write!(f, "unknown shader include '{name}' (expected one of: sdf, noise, color, camera)")
            }
        }
    }
}

impl std::error::Error for MslStdlibError {}

pub const FILE_NAME: &str = "shader.msl";
pub const LINE_DIRECTIVE: &str = "#line 1 \"shader.msl\"\n";
pub const INCLUDE_PREFIX: &str = "// @dolly:include ";

pub const SIZING_METAL: &str = include_str!("shaders/Sizing.metal");
pub const PAPER_METAL: &str = include_str!("shaders/Paper.metal");
pub const GRAIN_METAL: &str = include_str!("shaders/Grain.metal");
pub const PAPER_NOISE_PNG: &[u8] = include_bytes!("shaders/PaperNoise.png");

#[derive(Clone, Copy, Debug, PartialEq, Eq)]
#[repr(usize)]
pub enum Module {
    Sdf = 0,
    Noise = 1,
    Color = 2,
    Camera = 3,
}

impl Module {
    pub const ALL: [Module; 4] = [Module::Sdf, Module::Noise, Module::Color, Module::Camera];

    pub fn as_str(self) -> &'static str {
        match self {
            Module::Sdf => "sdf",
            Module::Noise => "noise",
            Module::Color => "color",
            Module::Camera => "camera",
        }
    }

    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "sdf" => Some(Module::Sdf),
            "noise" => Some(Module::Noise),
            "color" => Some(Module::Color),
            "camera" => Some(Module::Camera),
            _ => None,
        }
    }

    pub fn source(self) -> &'static str {
        match self {
            Module::Sdf => SDF_SOURCE,
            Module::Noise => NOISE_SOURCE,
            Module::Color => COLOR_SOURCE,
            Module::Camera => CAMERA_SOURCE,
        }
    }
}

/// Resolves `names` to concatenated MSL helper definitions, deduplicating in order.
pub fn resolve(names: &[&str]) -> Result<String, MslStdlibError> {
    let mut seen = [false; 4];
    let mut out = String::new();
    for raw in names {
        let trimmed = raw.trim();
        if trimmed.is_empty() {
            continue;
        }
        let Some(mod_) = Module::parse(trimmed) else {
            return Err(MslStdlibError::UnknownInclude(trimmed.to_owned()));
        };
        let idx = mod_ as usize;
        if !seen[idx] {
            seen[idx] = true;
            let _ = writeln!(out, "#line 1 \"stdlib/{}.msl\"", mod_.as_str());
            out.push_str(mod_.source());
            out.push('\n');
        }
    }
    Ok(out)
}

/// Strips leading `// @dolly:include a,b` directives from `code`, merges with `extra`, and returns
/// the resolved stdlib MSL plus the remaining shader body.
pub fn extract(code: &str, extra: &[&str]) -> Result<(String, String), MslStdlibError> {
    let mut names: Vec<&str> = Vec::new();
    let mut rest = code;
    while rest.starts_with(INCLUDE_PREFIX) {
        let line_end = rest.find('\n').unwrap_or(rest.len());
        let payload = &rest[INCLUDE_PREFIX.len()..line_end];
        for part in payload.split(',') {
            let trimmed = part.trim();
            if !trimmed.is_empty() {
                names.push(trimmed);
            }
        }
        rest = if line_end < rest.len() { &rest[line_end + 1..] } else { "" };
    }
    names.extend_from_slice(extra);
    let stdlib = resolve(&names)?;
    Ok((stdlib, rest.to_string()))
}

/// Ensures `#line 1 "shader.msl"\n` precedes user code so Metal reports 1-based user line numbers.
pub fn ensure_line_directive(code: &str) -> String {
    if code.contains(LINE_DIRECTIVE) {
        code.to_string()
    } else {
        format!("{LINE_DIRECTIVE}{code}")
    }
}

/// Extracts the user-authored portion of `code` (everything after the last `#line 1 "shader.msl"\n`).
pub fn user_source(code: &str) -> &str {
    if let Some(idx) = code.rfind(LINE_DIRECTIVE) {
        &code[idx + LINE_DIRECTIVE.len()..]
    } else {
        code
    }
}

/// Finds the first line number reported for `shader.msl` (preferring `: error:` diagnostics).
pub fn parse_error_line(message: &str) -> Option<usize> {
    const NEEDLE: &str = "shader.msl:";
    for require_error in [true, false] {
        let mut offset = 0;
        while let Some(pos) = message[offset..].find(NEEDLE) {
            let start = offset + pos + NEEDLE.len();
            offset = start;
            let after = &message[start..];
            let digit_len = after.bytes().take_while(|b| b.is_ascii_digit()).count();
            if digit_len == 0 {
                continue;
            }
            let Ok(line_num) = after[..digit_len].parse::<usize>() else {
                continue;
            };
            let mut rem = &after[digit_len..];
            if let Some(after_col_colon) = rem.strip_prefix(':') {
                let col_digits = after_col_colon.bytes().take_while(|b| b.is_ascii_digit()).count();
                if col_digits > 0 {
                    rem = &after_col_colon[col_digits..];
                }
            }
            let Some(after_colon) = rem.strip_prefix(':') else {
                continue;
            };
            if !require_error || after_colon.trim_start().starts_with("error:") {
                return Some(line_num);
            }
        }
    }
    None
}

/// Parses the reported user line number from a Metal compiler error and appends a ±2 line source snippet.
pub fn annotate_compile_error(message: &str, user_src: &str) -> String {
    let Some(line_number) = parse_error_line(message) else {
        return message.to_string();
    };
    let lines: Vec<&str> = user_src.split('\n').collect();
    if line_number < 1 || line_number > lines.len() {
        return message.to_string();
    }
    let start = line_number.saturating_sub(2).max(1);
    let end = (line_number + 2).min(lines.len());
    let width = end.to_string().len();
    let mut snippet = format!("{FILE_NAME}:\n");
    for n in start..=end {
        let marker = if n == line_number { '>' } else { ' ' };
        let _ = writeln!(snippet, "{marker} {n:>width$} | {}", lines[n - 1]);
    }
    format!("{message}\n\n{snippet}")
}

/// `GPUPass.prelude` with `passSamplers` inserted verbatim.
pub fn gpu_pass_prelude(pass_samplers: &str) -> String {
    format!(
        r#"#include <metal_stdlib>
using namespace metal;
/// Where a fragment is: uv 0...1 from the top left (at pixel centres), the pixel (its centre), the target's size
/// in pixels and one pixel in uv, the position in logical units from the top left and pixels per logical unit.
struct PassIn {{ float2 uv; float2 pixel; float2 size; float2 texel; float2 position; float scale; }};
{pass_samplers}
struct DollyPassQuad {{ float4 position [[position]]; }};
struct DollyPassInfo {{ float2 size; float2 pixels; }};
vertex DollyPassQuad dollyPassVertex(uint vid [[vertex_id]]) {{
  float2 p = float2((vid << 1) & 2, vid & 2);
  DollyPassQuad q;
  q.position = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  return q;
}}
static PassIn dollyPassIn(float4 at, constant DollyPassInfo& info) {{
  PassIn in;
  in.pixel = at.xy;
  in.size = info.pixels;
  in.texel = 1.0 / info.pixels;
  in.uv = at.xy / info.pixels;
  in.position = in.uv * info.size;
  in.scale = info.pixels.x / info.size.x;
  return in;
}}
"#
    )
}

pub fn gpu_pass_epilogue(inputs: &[&str], buffers: &[&str], outputs: usize) -> String {
    let mut params = String::new();
    for (i, name) in inputs.iter().enumerate() {
        let _ = write!(params, ", texture2d<float> {name} [[texture({i})]]");
    }
    for (i, name) in buffers.iter().enumerate() {
        let _ = write!(params, ", const device float* {name} [[buffer({})]]", 2 + i);
    }
    let mut args = String::new();
    for name in inputs.iter().chain(buffers.iter()) {
        let _ = write!(args, ", {name}");
    }
    let head = |name: &str, result: &str| -> String {
        format!(
            "fragment {result} {name}(DollyPassQuad q [[stage_in]], constant Uniforms& u [[buffer(0)]], constant DollyPassInfo& info [[buffer(1)]]{params})"
        )
    };
    if outputs == 2 {
        let mut blocks = Vec::with_capacity(4);
        for mask in 0..4 {
            let name = format!("dollyPassMRT{mask}");
            let first = if mask & 1 != 0 { "o.c0 = clamp(o.c0, 0.0, 1.0).bgra;" } else { "" };
            let second = if mask & 2 != 0 { "o.c1 = clamp(o.c1, 0.0, 1.0).bgra;" } else { "" };
            let h = head(&name, "ShadeOut");
            blocks.push(format!(
                "\n{h} {{\n  ShadeOut o = shade(dollyPassIn(q.position, info), u{args});\n  {first}\n  {second}\n  return o;\n}}\n"
            ));
        }
        return blocks.join("\n");
    }
    let h1 = head("dollyPass", "float4");
    let h2 = head("dollyPassDisplay", "float4");
    format!(
        "\n{h1} {{\n  return shade(dollyPassIn(q.position, info), u{args});\n}}\n{h2} {{\n  return clamp(shade(dollyPassIn(q.position, info), u{args}), 0.0, 1.0).bgra;\n}}\n"
    )
}

pub fn gpu_pass_library(
    source: &str,
    inputs: &[&str],
    buffers: &[&str],
    outputs: usize,
    includes: &[&str],
    pass_samplers: &str,
) -> Result<(String, String), MslStdlibError> {
    let (stdlib, body) = extract(source, includes)?;
    let prelude = gpu_pass_prelude(pass_samplers);
    let mrt_struct = if outputs == 2 {
        "struct ShadeOut { float4 c0 [[color(0)]]; float4 c1 [[color(1)]]; };\n"
    } else {
        ""
    };
    let lined = ensure_line_directive(&body);
    let epilogue = gpu_pass_epilogue(inputs, buffers, outputs);
    let library = format!("{prelude}{mrt_struct}{stdlib}{lined}\n#line 1 \"epilogue.msl\"\n{epilogue}");
    let u_src = user_source(&body).to_string();
    Ok((library, u_src))
}

pub fn gpu_pass_loader_library(pass_samplers: &str) -> String {
    let prelude = gpu_pass_prelude(pass_samplers);
    format!(
        r#"{prelude}struct Uniforms {{ float decode; float opacity; }};
fragment float4 dollyPass(DollyPassQuad q [[stage_in]], constant Uniforms& u [[buffer(0)]],
                          constant DollyPassInfo& info [[buffer(1)]], texture2d<float> t [[texture(0)]]) {{
  PassIn in = dollyPassIn(q.position, info);
  bool same = t.get_width() == uint(info.pixels.x) && t.get_height() == uint(info.pixels.y);
  float4 c = same ? t.read(uint2(in.pixel)) : t.sample(linearClamp, in.uv);
  c = c.bgra;
  float3 rgb = c.a > 0.0 ? c.rgb / c.a : float3(0.0);
  if (u.decode > 0.5) rgb = select(pow((rgb + 0.055) / 1.055, 2.4), rgb / 12.92, rgb <= 0.04045);
  return float4(rgb * c.a, c.a) * u.opacity;
}}
fragment float4 dollyPassDisplay(DollyPassQuad q [[stage_in]], constant Uniforms& u [[buffer(0)]],
                                 constant DollyPassInfo& info [[buffer(1)]], texture2d<float> t [[texture(0)]]) {{
  PassIn in = dollyPassIn(q.position, info);
  bool same = t.get_width() == uint(info.pixels.x) && t.get_height() == uint(info.pixels.y);
  float4 c = same ? t.read(uint2(in.pixel)) : t.sample(linearClamp, in.uv);
  c = c.bgra;
  return clamp(c * u.opacity, 0.0, 1.0).bgra;
}}"#
    )
}

pub fn gpu_pass_lines_library(pass_samplers: &str) -> String {
    let prelude = gpu_pass_prelude(pass_samplers);
    format!(
        r#"{prelude}struct DollyLine {{ float4 position [[position]]; float2 local; float len; float halfW; float4 color; }};
struct DollyLineInfo {{ float2 res; float pxScale; float alpha; }};
vertex DollyLine dollyLineVertex(uint vid [[vertex_id]], uint iid [[instance_id]],
                                 device const float* segs [[buffer(0)]], constant DollyLineInfo& info [[buffer(1)]]) {{
  const uint corner[6] = {{0, 1, 2, 0, 2, 3}};
  const float2 quad[4] = {{float2(0, -1), float2(1, -1), float2(1, 1), float2(0, 1)}};
  float2 c = quad[corner[vid]];
  device const float* p = segs + iid * 9;
  DollyLine o;
  float2 sa = float2(p[0], p[1]) * info.pxScale, sb = float2(p[2], p[3]) * info.pxScale;
  float w = p[4] * info.pxScale;
  float4 col = float4(p[5], p[6], p[7], p[8] * info.alpha);
  if (!(w > 0.0) || !all(isfinite(float4(sa, sb))) || !(col.a > 0.0)) {{
    o.position = float4(2.0, 2.0, 2.0, 1.0);
    return o;
  }}
  float hw = max(w * 0.5, 0.35) + 1.0;
  float2 d = sb - sa;
  float len = length(d);
  float2 dir = len > 1e-4 ? d / len : float2(1.0, 0.0);
  float2 nrm = float2(-dir.y, dir.x);
  float along = mix(-hw, len + hw, c.x);
  float2 at = sa + dir * along + nrm * c.y * hw;
  float2 size = info.res * info.pxScale;
  o.position = float4(at.x / size.x * 2.0 - 1.0, 1.0 - at.y / size.y * 2.0, 0.0, 1.0);
  o.local = float2(along, c.y * hw);
  o.len = len;
  o.halfW = max(w * 0.5, 0.35);
  o.color = col * float4(1.0, 1.0, 1.0, min(1.0, w / 0.7));
  return o;
}}
static float4 dollyLineColor(DollyLine l) {{
  float x = clamp(l.local.x, 0.0, l.len);
  float d = length(float2(l.local.x - x, l.local.y)) - l.halfW;
  float a = clamp(0.5 - d, 0.0, 1.0) * l.color.a;
  if (a <= 0.0) discard_fragment();
  return float4(l.color.rgb * a, a);
}}
fragment float4 dollyPass(DollyLine l [[stage_in]]) {{ return dollyLineColor(l); }}
fragment float4 dollyPassDisplay(DollyLine l [[stage_in]]) {{ return clamp(dollyLineColor(l), 0.0, 1.0).bgra; }}"#
    )
}

pub const SHADER_LAYER_PRELUDE: &str = r#"#include <metal_stdlib>
using namespace metal;
/// Where a fragment is: uv 0...1 from the top left, position in logical units from the top left, the size in
/// logical units, the pixel it is and pixels per logical unit.
struct ShaderIn { float2 uv; float2 position; float2 size; float2 pixel; float scale; };
struct DollyQuad { float4 position [[position]]; float2 uv; };
struct DollyInfo { float2 size; float2 pixels; };
vertex DollyQuad dollyVertex(uint vid [[vertex_id]]) {
  float2 p = float2((vid << 1) & 2, vid & 2);
  DollyQuad q;
  q.position = float4(p.x * 2.0 - 1.0, 1.0 - p.y * 2.0, 0.0, 1.0);
  q.uv = p;
  return q;
}
"#;

pub fn shader_layer_epilogue(inputs: &[&str], is_float: bool) -> String {
    let mut params = String::new();
    let mut args = String::new();
    for (i, name) in inputs.iter().enumerate() {
        let _ = write!(params, ", texture2d<float> {name} [[texture({})]]", 1 + i);
        let _ = write!(args, ", {name}");
    }
    let out = if is_float {
        "return c;"
    } else {
        "c = clamp(c, 0.0, 1.0);\n  return float4(c.rgb * c.a, c.a);"
    };
    format!(
        r#"
fragment float4 dollyFragment(DollyQuad q [[stage_in]], constant Uniforms& u [[buffer(0)]],
                              constant DollyInfo& info [[buffer(1)]], texture2d<float> source [[texture(0)]],
                              sampler s [[sampler(0)]]{params}) {{
  ShaderIn in;
  in.uv = q.uv;
  in.size = info.size;
  in.position = q.uv * info.size;
  in.pixel = q.position.xy;
  in.scale = info.pixels.x / info.size.x;
  float4 c = shade(in, u, source, s{args});
  {out}
}}
"#
    )
}

pub fn shader_layer_library(source: &str, inputs: &[&str], is_float: bool, includes: &[&str]) -> Result<(String, String), MslStdlibError> {
    let (stdlib, body) = extract(source, includes)?;
    let lined = ensure_line_directive(&body);
    let epilogue = shader_layer_epilogue(inputs, is_float);
    let library = format!("{SHADER_LAYER_PRELUDE}{stdlib}{lined}\n#line 1 \"epilogue.msl\"\n{epilogue}");
    let u_src = user_source(&body).to_string();
    Ok((library, u_src))
}

/// Returns the combined `ShaderLayer` Metal library source for builtin `"paper"` or `"grain"`.
pub fn paper_builtin_library(name: &str, uniforms: &str) -> Option<(String, bool)> {
    let (code, mipmaps) = match name {
        "paper" => (format!("{SIZING_METAL}\n{PAPER_METAL}"), true),
        "grain" => (format!("{SIZING_METAL}\n{GRAIN_METAL}"), false),
        _ => return None,
    };
    Some((format!("{SHADER_LAYER_PRELUDE}{uniforms}{code}"), mipmaps))
}

const SDF_SOURCE: &str = r#"static inline float sdCircle(float2 p, float r) {
  return length(p) - r;
}
static inline float sdBox(float2 p, float2 b) {
  float2 d = abs(p) - b;
  return length(max(d, 0.0)) + min(max(d.x, d.y), 0.0);
}
static inline float sdRoundBox(float2 p, float2 b, float r) {
  float2 q = abs(p) - b + r;
  return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}
static inline float sdSphere(float3 p, float r) {
  return length(p) - r;
}
static inline float sdCapsule(float3 p, float3 a, float3 b, float r) {
  float3 pa = p - a;
  float3 ba = b - a;
  float h = clamp(dot(pa, ba) / max(dot(ba, ba), 1e-8), 0.0, 1.0);
  return length(pa - ba * h) - r;
}
static inline float sdCapsule(float2 p, float2 a, float2 b, float r) {
  float2 pa = p - a;
  float2 ba = b - a;
  float h = clamp(dot(pa, ba) / max(dot(ba, ba), 1e-8), 0.0, 1.0);
  return length(pa - ba * h) - r;
}
static inline float smin(float a, float b, float k) {
  float h = max(k - abs(a - b), 0.0) / max(k, 1e-6);
  return min(a, b) - h * h * k * 0.25;
}
static inline float smax(float a, float b, float k) {
  return -smin(-a, -b, k);
}
static inline float2 sminBlend(float a, float b, float k) {
  float h = max(k - abs(a - b), 0.0) / max(k, 1e-6);
  float m = h * h * 0.5;
  float s = m * k * 0.5;
  return (a < b) ? float2(a - s, m) : float2(b - s, 1.0 - m);
}"#;

const NOISE_SOURCE: &str = r#"static inline float hash11(float p) {
  p = fract(p * 0.1031);
  p *= p + 33.33;
  p *= p + p;
  return fract(p);
}
static inline float hash12(float2 p) {
  float3 p3 = fract(float3(p.xyx) * 0.1031);
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.x + p3.y) * p3.z);
}
static inline float2 hash22(float2 p) {
  float3 p3 = fract(float3(p.xyx) * float3(0.1031, 0.1030, 0.0973));
  p3 += dot(p3, p3.yzx + 33.33);
  return fract((p3.xx + p3.yz) * p3.zy);
}
static inline float3 hash33(float3 p3) {
  p3 = fract(p3 * float3(0.1031, 0.1030, 0.0973));
  p3 += dot(p3, p3.yxz + 33.33);
  return fract((p3.xxy + p3.yxx) * p3.zyx);
}
static inline float valueNoise2(float2 p) {
  float2 i = floor(p);
  float2 f = fract(p);
  float2 u = f * f * (3.0 - 2.0 * f);
  float a = hash12(i + float2(0.0, 0.0));
  float b = hash12(i + float2(1.0, 0.0));
  float c = hash12(i + float2(0.0, 1.0));
  float d = hash12(i + float2(1.0, 1.0));
  return mix(mix(a, b, u.x), mix(c, d, u.x), u.y);
}
static inline float fbm2(float2 p, int octaves = 5, float lacunarity = 2.0, float gain = 0.5) {
  float value = 0.0;
  float amp = 0.5;
  float2x2 rot = float2x2(0.8, 0.6, -0.6, 0.8);
  for (int i = 0; i < octaves; i++) {
    value += amp * valueNoise2(p);
    p = rot * p * lacunarity + float2(17.1, 31.7);
    amp *= gain;
  }
  return value;
}
static inline float2 curl2(float2 p, float eps = 0.01) {
  float n1 = valueNoise2(p + float2(0.0, eps));
  float n2 = valueNoise2(p - float2(0.0, eps));
  float n3 = valueNoise2(p + float2(eps, 0.0));
  float n4 = valueNoise2(p - float2(eps, 0.0));
  float inv2e = 0.5 / max(eps, 1e-5);
  return float2((n1 - n2) * inv2e, -(n3 - n4) * inv2e);
}"#;

const COLOR_SOURCE: &str = r#"static inline float luma(float3 c) {
  return dot(c, float3(0.2126, 0.7152, 0.0722));
}
static inline float3 acesTonemap(float3 x) {
  float3 a = x * (2.51 * x + 0.03);
  float3 b = x * (2.43 * x + 0.59) + 0.14;
  return clamp(a / b, 0.0, 1.0);
}
static inline float3 linearToSrgb(float3 c) {
  float3 v = max(c, 0.0);
  return select(1.055 * pow(v, 1.0 / 2.4) - 0.055, v * 12.92, v <= 0.0031308);
}
static inline float3 srgbToLinear(float3 c) {
  float3 v = max(c, 0.0);
  return select(pow((v + 0.055) / 1.055, 2.4), v / 12.92, v <= 0.04045);
}
static inline float3 hueShift(float3 c, float angle) {
  const float3 k = float3(0.57735027);
  float cosA = cos(angle);
  return c * cosA + cross(k, c) * sin(angle) + k * dot(k, c) * (1.0 - cosA);
}
static inline float3 turboRamp(float t) {
  float x = clamp(t, 0.0, 1.0);
  float4 v4 = float4(1.0, x, x * x, x * x * x);
  float2 v2 = v4.zw * v4.z;
  return clamp(float3(
    dot(v4, float4(0.13572138, 4.61539260, -42.66032258, 132.13108234)) + dot(v2, float2(-152.94239396, 59.28637943)),
    dot(v4, float4(0.09140261, 2.19418839, 4.84296658, -14.18503333)) + dot(v2, float2(4.27729857, 2.82956604)),
    dot(v4, float4(0.10667330, 12.64194608, -60.58204836, 110.36276771)) + dot(v2, float2(-89.90310912, 27.34824973))
  ), 0.0, 1.0);
}"#;

const CAMERA_SOURCE: &str = r#"struct RayCamera {
  float3 ro;
  float3 rd;
  float3 right;
  float3 up;
  float3 forward;
};
static inline RayCamera rayCamera(
  float3 ro, float3 ta, float2 uv, float fov, float3 worldUp = float3(0.0, 1.0, 0.0)
) {
  float3 forward = normalize(ta - ro);
  float3 refUp = abs(dot(forward, normalize(worldUp))) > 0.999 ? float3(0.0, 0.0, 1.0) : worldUp;
  float3 right = normalize(cross(forward, refUp));
  float3 up = cross(right, forward);
  float focal = 0.5 / tan(max(fov, 1e-4) * 0.5);
  RayCamera cam;
  cam.ro = ro;
  cam.rd = normalize(right * uv.x + up * uv.y + forward * focal);
  cam.right = right;
  cam.up = up;
  cam.forward = forward;
  return cam;
}"#;

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn extract_deduplicates_and_rejects_unknown() {
        let code = "// @dolly:include color, noise\n// @dolly:include sdf, color\nfloat4 shade() {}";
        let (stdlib, body) = extract(code, &["camera"]).unwrap();
        assert_eq!(body, "float4 shade() {}");
        assert!(stdlib.contains("#line 1 \"stdlib/color.msl\""));
        assert!(stdlib.contains("#line 1 \"stdlib/noise.msl\""));
        assert!(stdlib.contains("#line 1 \"stdlib/sdf.msl\""));
        assert!(stdlib.contains("#line 1 \"stdlib/camera.msl\""));
        assert_eq!(stdlib.matches("#line 1 \"stdlib/color.msl\"").count(), 1);

        let err = extract("// @dolly:include nope\n", &[]).unwrap_err();
        assert!(err.to_string().contains("unknown shader include 'nope'"));
    }

    #[test]
    fn parse_error_and_snippet_matches_swift() {
        let src = "struct Uniforms { float t; };\nfloat4 shade(PassIn in, constant Uniforms& u) {\n  float a = 1.0;\n  float b = undefined_symbol_here;\n  float c = a + b;\n  return float4(c, 0.0, 0.0, 1.0);\n}\n";
        let msg = "program_source:1:1: warning: unused\nshader.msl:4:13: error: use of undeclared identifier 'undefined_symbol_here'";
        let annotated = annotate_compile_error(msg, src);
        assert!(annotated.contains("  2 | float4 shade(PassIn in, constant Uniforms& u) {\n"));
        assert!(annotated.contains("> 4 |   float b = undefined_symbol_here;\n"));
        assert!(annotated.contains("  6 |   return float4(c, 0.0, 0.0, 1.0);\n"));
    }

    #[test]
    fn user_source_after_last_line_directive() {
        let body = "#line 1 \"uniforms.msl\"\nstruct Uniforms {};\n#line 1 \"shader.msl\"\nfloat4 shade() {}";
        assert_eq!(user_source(body), "float4 shade() {}");
    }

    #[test]
    fn paper_builtins_assemble() {
        assert!(paper_builtin_library("paper", "struct Uniforms {};\n").is_some());
        assert!(paper_builtin_library("grain", "struct Uniforms {};\n").is_some());
        assert!(paper_builtin_library("other", "").is_none());
    }
}
