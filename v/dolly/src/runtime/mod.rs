//! Sandboxed QuickJS-JIT (`rquickjs`) runtime for evaluating Dolly motion scripts and inspecting
//! scene sources without compiling a second C QuickJS engine.

use std::time::{Duration, Instant};

use rquickjs::{CatchResultExt, Context, Function, Runtime};
use serde::{Deserialize, Serialize};

use crate::core::easing::{Easing, ease};
use crate::poster::{DollyNode, DollySceneSpec, DollySourceKind, evaluate_dolly_frame, validate_dolly_source};

const DEFAULT_WIDTH: f64 = 640.0;
const DEFAULT_HEIGHT: f64 = 240.0;

/// Resource limits for an isolated Dolly QuickJS-JIT evaluation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct DollyRuntimeLimits {
    pub memory_limit_bytes: usize,
    pub max_stack_size_bytes: usize,
    pub timeout_ms: u64,
}

impl Default for DollyRuntimeLimits {
    fn default() -> Self {
        Self {
            memory_limit_bytes: 16 * 1024 * 1024,
            max_stack_size_bytes: 256 * 1024,
            timeout_ms: 1500,
        }
    }
}

/// Result of evaluating a Dolly JS/JSON scene at a specific timestamp `t_secs`.
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollyScriptEval {
    pub width: f64,
    pub height: f64,
    pub duration_secs: f64,
    pub time_secs: f64,
    pub node_count: usize,
    pub svg: String,
    pub sha256: String,
}

/// Structured inspection summary for any Dolly scene source (JSON spec or `@dolly/2d` script).
#[derive(Debug, Clone, Serialize, Deserialize)]
#[serde(rename_all = "camelCase")]
pub struct DollySourceInspection {
    pub source_kind: String,
    pub width: f64,
    pub height: f64,
    pub duration_secs: f64,
    pub node_count: usize,
    pub has_3d: bool,
    pub poster_sha256: String,
}

fn sha256_hex(bytes: &[u8]) -> String {
    v_gfx::raster::image_io::sha256_hex(bytes)
}

fn count_nodes(node: &DollyNode) -> usize {
    match node {
        DollyNode::Node { children, .. } | DollyNode::Layout { children, .. } => 1 + children.iter().map(count_nodes).sum::<usize>(),
        _ => 1,
    }
}

fn eval_spec(spec: &DollySceneSpec, t_secs: f64, dark: bool) -> Result<DollyScriptEval, String> {
    let svg = evaluate_dolly_frame(spec, t_secs, dark).map_err(|e| e.to_string())?;
    let sha256 = sha256_hex(svg.as_bytes());
    Ok(DollyScriptEval {
        width: spec.width.unwrap_or(DEFAULT_WIDTH),
        height: spec.height.unwrap_or(DEFAULT_HEIGHT),
        duration_secs: spec.duration.unwrap_or(4.0),
        time_secs: t_secs,
        node_count: count_nodes(&spec.root),
        svg,
        sha256,
    })
}

/// Evaluates a Dolly JavaScript scene script in an isolated `rquickjs` QuickJS-JIT realm.
///
/// A script may export `scene(t)` / `render(t)` or evaluate to a `DollySceneSpec` JSON object;
/// the built-in `dolly` global exposes deterministic easing (`dolly.ease(name, t)`) and math helpers.
pub fn evaluate_dolly_script(source: &str, t_secs: f64, dark: bool, limits: DollyRuntimeLimits) -> Result<DollyScriptEval, String> {
    let trimmed = source.trim();
    if trimmed.is_empty() {
        return Err("dolly scene source is empty".to_owned());
    }

    // Fast path: direct JSON `DollySceneSpec` needs no JS VM spin-up.
    if trimmed.starts_with('{') {
        let spec: DollySceneSpec = serde_json::from_str(trimmed).map_err(|e| format!("invalid dolly JSON spec: {e}"))?;
        return eval_spec(&spec, t_secs, dark);
    }

    let rt = Runtime::new().map_err(|e| format!("failed to initialize QuickJS-JIT runtime: {e}"))?;
    rt.set_memory_limit(limits.memory_limit_bytes);
    rt.set_max_stack_size(limits.max_stack_size_bytes);
    let deadline = Instant::now() + Duration::from_millis(limits.timeout_ms.max(50));
    rt.set_interrupt_handler(Some(Box::new(move || Instant::now() >= deadline)));

    let ctx = Context::full(&rt).map_err(|e| format!("failed to create QuickJS-JIT context: {e}"))?;
    let spec_json: String = ctx.with(|ctx| -> Result<String, String> {
        let globals = ctx.globals();
        let dolly_obj = rquickjs::Object::new(ctx.clone()).map_err(|e| e.to_string())?;
        let ease_fn = Function::new(ctx.clone(), |name: String, x: f64| -> f64 {
            let kind = match name.as_str() {
                "linear" => Easing::Linear,
                "easeIn" | "quadIn" | "inQuad" => Easing::InQuad,
                "easeOut" | "quadOut" | "outQuad" => Easing::OutQuad,
                "easeInOut" | "quadInOut" | "inOutQuad" => Easing::InOutQuad,
                "cubicIn" | "inCubic" => Easing::InCubic,
                "cubicOut" | "outCubic" => Easing::OutCubic,
                "cubicInOut" | "inOutCubic" => Easing::InOutCubic,
                "sineInOut" | "inOutSine" => Easing::InOutSine,
                "expoOut" | "outExpo" => Easing::OutExpo,
                "outBack" => Easing::OutBack,
                "outBounce" => Easing::OutBounce,
                "smooth" => Easing::Smooth,
                _ => Easing::InOutCubic,
            };
            ease(kind, x)
        })
        .map_err(|e| e.to_string())?;
        dolly_obj.set("ease", ease_fn).map_err(|e| e.to_string())?;
        dolly_obj.set("time", t_secs).map_err(|e| e.to_string())?;
        dolly_obj.set("dark", dark).map_err(|e| e.to_string())?;
        globals.set("dolly", dolly_obj).map_err(|e| e.to_string())?;
        globals.set("__t", t_secs).map_err(|e| e.to_string())?;

        let wrapped = format!(
            r#"(function(t) {{
                const useTime = () => t;
                const exports = {{}};
                const module = {{ exports }};
                {trimmed}
                const out = typeof scene === "function" ? scene(t)
                    : typeof render === "function" ? render(t)
                    : typeof module.exports === "function" ? module.exports(t)
                    : module.exports;
                return JSON.stringify(out);
            }})(__t)"#
        );

        let result: rquickjs::Value<'_> = ctx.eval(wrapped).catch(&ctx).map_err(|e| format!("dolly script error: {e}"))?;
        result
            .as_string()
            .and_then(|s| s.to_string().ok())
            .ok_or_else(|| "dolly script must return a DollySceneSpec JSON object".to_owned())
    })?;

    let spec: DollySceneSpec = serde_json::from_str(&spec_json).map_err(|e| format!("dolly script returned invalid spec: {e}"))?;
    eval_spec(&spec, t_secs, dark)
}

/// Inspects any Dolly source (JSON spec or JS script) and renders a deterministic poster digest.
pub fn inspect_dolly_source(source: &str, t_secs: Option<f64>, dark: bool) -> Result<DollySourceInspection, String> {
    let t = t_secs.unwrap_or(0.0);
    if let Ok(eval) = evaluate_dolly_script(source, t, dark, DollyRuntimeLimits::default()) {
        let kind = if source.trim().starts_with('{') { "json" } else { "script" };
        return Ok(DollySourceInspection {
            source_kind: kind.to_owned(),
            width: eval.width,
            height: eval.height,
            duration_secs: eval.duration_secs,
            node_count: eval.node_count,
            has_3d: false,
            poster_sha256: eval.sha256,
        });
    }
    let kind = validate_dolly_source(source).map_err(|e| e.to_string())?;
    match kind {
        DollySourceKind::Json(spec) => {
            let eval = eval_spec(&spec, t, dark)?;
            Ok(DollySourceInspection {
                source_kind: "json".to_owned(),
                width: eval.width,
                height: eval.height,
                duration_secs: eval.duration_secs,
                node_count: eval.node_count,
                has_3d: false,
                poster_sha256: eval.sha256,
            })
        }
        DollySourceKind::Script2d { .. } => {
            let svg = crate::poster::render_dolly_poster_svg(source, Some(t), dark)?;
            Ok(DollySourceInspection {
                source_kind: "script".to_owned(),
                width: DEFAULT_WIDTH,
                height: 220.0,
                duration_secs: 4.0,
                node_count: 0,
                has_3d: false,
                poster_sha256: sha256_hex(svg.as_bytes()),
            })
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn quickjs_jit_evaluates_dolly_script_deterministically() {
        let script = r##"
            function scene(t) {
                const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
                return {
                    width: 640,
                    height: 360,
                    duration: 2.0,
                    background: "#faf9f5",
                    root: {
                        kind: "node",
                        children: [
                            {
                                kind: "rect",
                                id: "card",
                                x: 40 + p * 200,
                                y: 80,
                                width: 180,
                                height: 100,
                                radius: 16,
                                fill: "#c96442"
                            }
                        ]
                    }
                };
            }
        "##;
        let a = evaluate_dolly_script(script, 1.0, false, DollyRuntimeLimits::default()).expect("eval script at t=1.0");
        let b = evaluate_dolly_script(script, 1.0, false, DollyRuntimeLimits::default()).expect("repeat eval at t=1.0");
        assert_eq!(a.sha256, b.sha256, "deterministic poster hash");
        assert_eq!(a.node_count, 2);
        assert!(a.svg.contains("data-dolly-id=\"card\""));
    }

    #[test]
    fn quickjs_jit_enforces_timeout_on_infinite_loop() {
        let bad = "while (true) {}";
        let err = evaluate_dolly_script(
            bad,
            0.0,
            false,
            DollyRuntimeLimits {
                timeout_ms: 80,
                ..Default::default()
            },
        )
        .expect_err("infinite loop must be interrupted");
        assert!(err.contains("dolly script error"), "unexpected error: {err}");
    }

    #[test]
    fn unified_stack_end_to_end_golden_determinism() {
        // 1. Audio DSP (`v-audio`)
        let mut graph = v_audio::dsp::graph::AudioGraph::new(1, 256, 48_000.0);
        let osc = graph.create_node(v_audio::dsp::codes::NodeKind::Oscillator);
        graph.connect(osc, 0).expect("connect osc -> dest");
        graph.schedule_start(osc, 0.0, 0.0).expect("start osc");
        let rendered = graph.render();
        let peak = rendered[0].iter().map(|v| v.abs()).fold(0.0f32, f32::max);
        assert!(peak > 0.5, "audio graph must synthesize signal, peak={peak}");

        // 2. Marks + Style + Raster (`v-gfx`)
        let parsed = v_gfx::style::css::read_color("#c96442").expect("parse css color");
        assert!(parsed.r > 0.7 && parsed.a > 0.99);
        let mut rng = v_gfx::marks::rough::RoughRng::new(42);
        let rough = v_gfx::marks::rough::rough_polygon(
            &[
                v_geom::Point2::new(10.0, 10.0),
                v_geom::Point2::new(110.0, 10.0),
                v_geom::Point2::new(110.0, 70.0),
                v_geom::Point2::new(10.0, 70.0),
            ],
            true,
            &v_gfx::marks::rough::RoughOptions::light(),
            &mut rng,
        );
        assert!(!rough.is_empty());

        // 3. Dolly Core + Scene + Runtime (`v-dolly`)
        let eased = crate::core::easing::ease(crate::core::easing::Easing::OutCubic, 0.5);
        assert!((eased - 0.875).abs() < 1e-9);
        let spec_json = r##"{"width":320,"height":180,"duration":2.0,"root":{"kind":"rect","id":"hero","width":120,"height":60,"fill":"#c96442"}}"##;
        let inspection = inspect_dolly_source(spec_json, Some(0.5), false).expect("inspect json");
        assert_eq!(inspection.source_kind, "json");
        assert_eq!(inspection.node_count, 1);
        assert_eq!(inspection.poster_sha256.len(), 64);

        // 4. Deterministic Metal raster smoke (macOS only)
        #[cfg(target_os = "macos")]
        {
            if let Ok(mut raster) = v_gfx::raster::metal::MetalRasterizer::new() {
                let mut scene = v_gfx::raster::strip_scene::StripScene::new();
                scene.scalars.clear_color = v_gfx::raster::Seg4::new(0.98, 0.976, 0.96, 1.0);
                let mut bgra_a = Vec::new();
                let mut bgra_b = Vec::new();
                raster.rasterize_bgra(&scene, 64, 64, &mut bgra_a).expect("rasterize a");
                raster.rasterize_bgra(&scene, 64, 64, &mut bgra_b).expect("rasterize b");
                assert_eq!(bgra_a.len(), 64 * 64 * 4);
                assert_eq!(sha256_hex(&bgra_a), sha256_hex(&bgra_b), "bit-exact deterministic raster hash");
            }
        }
    }
}
