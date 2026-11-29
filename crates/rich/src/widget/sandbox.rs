//! Isolated QuickJS VM per widget evaluation with OOM, stack, and interrupt watchdogs.

use std::collections::BTreeMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::time::{Duration, Instant};

use rquickjs::{CatchResultExt, CaughtError, Context, Ctx, Function, Module, Object, Runtime, Value as JsValue};
use serde::Deserialize;
use serde_json::Value;

use crate::widget::sdk::{WidgetAction, WidgetCanvasCmd, WidgetContextInfo, WidgetFault, WidgetFaultKind, WidgetNode, WidgetStateOp, state_map_to_json};

/// Hard memory ceiling per isolated widget realm (16 MiB).
pub const DEFAULT_MAX_MEMORY_BYTES: usize = 16 * 1024 * 1024;
/// Maximum JS call-stack depth per isolated widget realm (256 KiB).
pub const DEFAULT_MAX_STACK_BYTES: usize = 256 * 1024;
/// Default wall-clock budget per `render(state, ctx)` or UI event handler (25 ms).
pub const DEFAULT_TIMEOUT_MS: u64 = 25;
/// Opt-in task-mode execution budget (500 ms).
pub const DEFAULT_TASK_TIMEOUT_MS: u64 = 500;
/// Maximum interrupt ticks per evaluation (~250M bytecode ops ceiling).
const MAX_INTERRUPT_TICKS: u64 = 25_000;
/// Maximum source size accepted into the sandbox (512 KiB).
const MAX_SOURCE_BYTES: usize = 512 * 1024;

/// Configurable resource limits for a single widget sandbox evaluation.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct WidgetLimits {
    pub max_memory_bytes: usize,
    pub max_stack_bytes: usize,
    pub timeout_ms: u64,
    pub task_mode: bool,
}

impl Default for WidgetLimits {
    fn default() -> Self {
        Self {
            max_memory_bytes: DEFAULT_MAX_MEMORY_BYTES,
            max_stack_bytes: DEFAULT_MAX_STACK_BYTES,
            timeout_ms: DEFAULT_TIMEOUT_MS,
            task_mode: false,
        }
    }
}

impl WidgetLimits {
    pub fn for_task_mode() -> Self {
        Self {
            timeout_ms: DEFAULT_TASK_TIMEOUT_MS,
            task_mode: true,
            ..Self::default()
        }
    }

    pub fn effective_timeout(self) -> Duration {
        let ms = if self.task_mode {
            self.timeout_ms.clamp(DEFAULT_TIMEOUT_MS, DEFAULT_TASK_TIMEOUT_MS)
        } else {
            self.timeout_ms.clamp(1, DEFAULT_TIMEOUT_MS)
        };
        Duration::from_millis(ms)
    }
}

/// Successful evaluation result from a widget sandbox turn.
#[derive(Debug, Clone, PartialEq)]
pub struct WidgetEvalOutcome {
    pub tree: WidgetNode,
    pub state: BTreeMap<String, Value>,
    pub state_ops: Vec<WidgetStateOp>,
    pub actions: Vec<WidgetAction>,
}

#[derive(Debug, Deserialize)]
#[serde(rename_all = "camelCase")]
struct RawSandboxOutput {
    tree: Value,
    state: BTreeMap<String, Value>,
    ops: Vec<WidgetStateOp>,
    actions: Vec<WidgetAction>,
}

const SDK_BOOTSTRAP_JS: &str = r#"
(function(global, initialState, ctxInfo) {
  const blockedNames = ["fs", "fetch", "XMLHttpRequest", "WebSocket", "process", "env", "require", "window", "document", "os", "std"];
  for (const name of blockedNames) {
    try { delete global[name]; } catch (_) {}
  }

  let seq = 0;
  const handlers = new Map();
  const stateMap = Object.assign(Object.create(null), initialState || {});
  const ops = [];
  const actions = [];

  function registerHandler(fn) {
    if (typeof fn === "string") return fn;
    if (typeof fn !== "function") return undefined;
    const id = "__h_" + (seq++);
    handlers.set(id, fn);
    return id;
  }

  function normChildren(children) {
    if (!Array.isArray(children)) return [];
    const out = [];
    for (const c of children) {
      if (c && typeof c === "object" && typeof c.kind === "string") {
        out.push(c);
      }
    }
    return out;
  }

  function uiNode(kind, props, handlerFields, hasChildren) {
    const p = props && typeof props === "object" ? props : {};
    const out = { kind };
    for (const k of Object.keys(p)) {
      if (handlerFields && handlerFields.includes(k)) {
        const hid = registerHandler(p[k]);
        if (hid !== undefined) out[k] = hid;
      } else if (hasChildren && k === "children") {
        out.children = normChildren(p.children);
      } else if (p[k] !== undefined && typeof p[k] !== "function") {
        out[k] = p[k];
      }
    }
    if (hasChildren && !Array.isArray(out.children)) {
      out.children = [];
    }
    return out;
  }

  function containerNode(kind, p, c) {
    const props = Array.isArray(c)
      ? Object.assign({}, p && typeof p === "object" ? p : {}, { children: c })
      : Array.isArray(p)
        ? { children: p }
        : p;
    return uiNode(kind, props, [], true);
  }

  const ui = Object.freeze({
    Row: (p, c) => containerNode("row", p, c),
    Col: (p, c) => containerNode("col", p, c),
    Grid: (p, c) => containerNode("grid", p, c),
    Card: (p, c) => containerNode("card", p, c),
    Tabs: (p) => {
      const rawTabs = Array.isArray(p && p.tabs) ? p.tabs : [];
      const tabs = rawTabs.map((t) => ({
        id: String(t && t.id !== undefined ? t.id : ""),
        label: String(t && t.label !== undefined ? t.label : ""),
        ...(t && t.onSelect !== undefined ? { onSelect: registerHandler(t.onSelect) } : {}),
        children: normChildren(t && t.children),
      }));
      return { kind: "tabs", active: p && p.active !== undefined ? String(p.active) : undefined, tabs };
    },
    Button: (p) => uiNode("button", p, ["onPress"], false),
    Slider: (p) => uiNode("slider", p, ["onChange"], false),
    Switch: (p) => uiNode("switch", p, ["onChange"], false),
    Select: (p) => uiNode("select", p, ["onChange"], false),
    Input: (p) => uiNode("input", p, ["onChange", "onSubmit"], false),
    Table: (p) => {
      const cols = Array.isArray(p && p.columns) ? p.columns.map((c) => typeof c === "string" ? { label: c } : c) : [];
      const rows = Array.isArray(p && p.rows) ? p.rows.map((r) => Array.isArray(r) ? r.map((v) => String(v)) : []) : [];
      return { kind: "table", columns: cols, rows };
    },
    Canvas2D: (p) => uiNode("canvas2D", p, [], false),
    Svg: (p) => uiNode("svg", p, [], false),
    Markdown: (p) => uiNode("markdown", p, [], false),
    Chart: (p) => uiNode("chart", p, [], false),
    Diagram: (p) => uiNode("diagram", p, [], false),
    Code: (p) => uiNode("code", p, [], false),
    Metric: (p) => uiNode("metric", p, [], false),
    Badge: (p) => uiNode("badge", p, [], false),
    Text: (p) => uiNode("text", p, [], false),
    Divider: (p) => uiNode("divider", p, [], false),
    Progress: (p) => uiNode("progress", p, [], false),
  });

  const state = Object.freeze({
    get: (key, fallback) => {
      const k = String(key);
      return Object.prototype.hasOwnProperty.call(stateMap, k) ? stateMap[k] : fallback;
    },
    set: (key, val) => {
      const k = String(key);
      if (val === undefined) {
        delete stateMap[k];
        ops.push({ op: "delete", key: k });
        return undefined;
      }
      stateMap[k] = val;
      ops.push({ op: "set", key: k, value: val });
      return val;
    },
    update: (key, fn) => {
      const k = String(key);
      const cur = Object.prototype.hasOwnProperty.call(stateMap, k) ? stateMap[k] : undefined;
      const next = typeof fn === "function" ? fn(cur) : fn;
      return state.set(k, next);
    },
    delete: (key) => {
      const k = String(key);
      delete stateMap[k];
      ops.push({ op: "delete", key: k });
    },
    entries: () => Object.assign({}, stateMap),
  });

  const action = Object.freeze({
    copy: (text) => actions.push({ action: "copy", payload: { text: String(text ?? "") } }),
    navigate: (path) => actions.push({ action: "navigate", payload: { path: String(path ?? "") } }),
    suggest: (payload) => actions.push({ action: "suggest", payload: payload ?? {} }),
    askAgentFix: (reason) => actions.push({ action: "askAgentFix", payload: { reason: String(reason ?? "") } }),
    resetState: () => {
      for (const k of Object.keys(stateMap)) {
        delete stateMap[k];
        ops.push({ op: "delete", key: k });
      }
      actions.push({ action: "resetState", payload: {} });
    },
    emit: (name, payload) => actions.push({ action: String(name), payload: payload ?? {} }),
  });

  const context = Object.freeze(ctxInfo || {});
  const vv = Object.freeze({ ui, state, context, action });
  global.vv = vv;

  return {
    vv,
    resetHandlers: () => { seq = 0; handlers.clear(); },
    invokeHandler: (id, value) => {
      const fn = handlers.get(id);
      if (typeof fn === "function") {
        return { invoked: true, value: fn(value, state, context) };
      }
      return { invoked: false };
    },
    finish: (tree) => JSON.stringify({ tree, state: Object.assign({}, stateMap), ops, actions }),
  };
})
"#;

/// Evaluates `render(state, ctx)` inside a fresh isolated QuickJS realm.
pub fn eval_widget_render(
    source: &str,
    state: &BTreeMap<String, Value>,
    context_info: &WidgetContextInfo,
    limits: WidgetLimits,
) -> Result<WidgetEvalOutcome, WidgetFault> {
    run_sandbox(source, state, context_info, None, limits)
}

/// Evaluates a UI event (`handler_id`, `event_value`) followed by a fresh `render(state, ctx)` pass.
pub fn eval_widget_with_event(
    source: &str,
    state: &BTreeMap<String, Value>,
    context_info: &WidgetContextInfo,
    handler_id: &str,
    event_value: Option<Value>,
    limits: WidgetLimits,
) -> Result<WidgetEvalOutcome, WidgetFault> {
    run_sandbox(source, state, context_info, Some((handler_id, event_value)), limits)
}

fn run_sandbox(
    source: &str,
    state: &BTreeMap<String, Value>,
    context_info: &WidgetContextInfo,
    event: Option<(&str, Option<Value>)>,
    limits: WidgetLimits,
) -> Result<WidgetEvalOutcome, WidgetFault> {
    let trimmed = source.trim();
    if trimmed.is_empty() {
        return Err(WidgetFault::new(WidgetFaultKind::EmptySource, "Widget source is empty"));
    }
    if trimmed.len() > MAX_SOURCE_BYTES {
        return Err(WidgetFault::new(
            WidgetFaultKind::OutOfMemory,
            format!("Widget source exceeds {MAX_SOURCE_BYTES} byte limit"),
        ));
    }

    let rt = Runtime::new().map_err(|e| WidgetFault::new(WidgetFaultKind::Runtime, e.to_string()))?;
    rt.set_max_stack_size(limits.max_stack_bytes);
    let context = Context::full(&rt).map_err(|e| WidgetFault::new(WidgetFaultKind::Runtime, e.to_string()))?;

    let baseline = rt.memory_usage().malloc_size.max(0) as usize;
    let mem_limit = if limits.max_memory_bytes > baseline.saturating_add(128 * 1024) {
        limits.max_memory_bytes
    } else {
        baseline.saturating_add(limits.max_memory_bytes)
    };
    rt.set_memory_limit(mem_limit);
    rt.set_gc_threshold(256 * 1024);

    let started = Instant::now();
    let deadline = limits.effective_timeout();
    let timed_out = Arc::new(AtomicBool::new(false));
    let timed_out_flag = Arc::clone(&timed_out);
    let ticks = Arc::new(AtomicU64::new(0));
    let ticks_flag = Arc::clone(&ticks);

    rt.set_interrupt_handler(Some(Box::new(move || {
        let count = ticks_flag.fetch_add(1, Ordering::Relaxed) + 1;
        if started.elapsed() >= deadline || count > MAX_INTERRUPT_TICKS {
            timed_out_flag.store(true, Ordering::Release);
            true
        } else {
            false
        }
    })));

    let result = context.with(|ctx| eval_in_ctx(&ctx, trimmed, state, context_info, event, &timed_out));
    rt.set_interrupt_handler(None);
    result
}

fn eval_in_ctx<'js>(
    ctx: &Ctx<'js>,
    source: &str,
    state: &BTreeMap<String, Value>,
    context_info: &WidgetContextInfo,
    event: Option<(&str, Option<Value>)>,
    timed_out: &AtomicBool,
) -> Result<WidgetEvalOutcome, WidgetFault> {
    let run = || -> rquickjs::Result<Result<String, WidgetFault>> {
        let init: Function = ctx.eval(SDK_BOOTSTRAP_JS)?;
        let initial_state_js = ctx.json_parse(state_map_to_json(state).to_string())?;
        let ctx_info_js = ctx.json_parse(serde_json::to_string(context_info).unwrap_or_else(|_| "{}".to_owned()))?;
        let harness: Object = init.call((ctx.globals(), initial_state_js, ctx_info_js))?;
        let vv: Object = harness.get("vv")?;
        let vv_state: JsValue = vv.get("state")?;
        let vv_context: JsValue = vv.get("context")?;

        let (render_fn, action_fn, direct_val) = evaluate_user_source(ctx, source)?;

        let tree_val = if let Some(render) = render_fn {
            let first_tree: JsValue = render.call((vv_state.clone(), vv_context.clone()))?;
            if let Some((handler_id, event_val)) = event {
                let invoke_fn: Function = harness.get("invokeHandler")?;
                let arg_js = match event_val {
                    Some(v) => ctx.json_parse(v.to_string())?,
                    None => JsValue::new_undefined(ctx.clone()),
                };
                let invoked_res: Object = invoke_fn.call((handler_id, arg_js.clone()))?;
                let was_invoked: bool = invoked_res.get("invoked").unwrap_or(false);
                if !was_invoked && let Some(on_action) = action_fn {
                    let _: JsValue = on_action.call((handler_id, arg_js, vv_state.clone(), vv_context.clone()))?;
                }
                let reset_fn: Function = harness.get("resetHandlers")?;
                reset_fn.call::<_, ()>(())?;
                render.call((vv_state, vv_context))?
            } else {
                first_tree
            }
        } else if let Some(val) = direct_val {
            val
        } else {
            return Ok(Err(WidgetFault::new(
                WidgetFaultKind::InvalidOutput,
                "Widget must export render(state, ctx) or evaluate to a vv.ui node",
            )));
        };

        let finish_fn: Function = harness.get("finish")?;
        let encoded: String = finish_fn.call((tree_val,))?;
        Ok(Ok(encoded))
    };

    let json_text = match run().catch(ctx) {
        Ok(Ok(s)) => s,
        Ok(Err(fault)) => return Err(fault),
        Err(err) => return Err(classify_caught_error(&err, timed_out.load(Ordering::Acquire))),
    };

    let raw: RawSandboxOutput =
        serde_json::from_str(&json_text).map_err(|e| WidgetFault::new(WidgetFaultKind::InvalidOutput, format!("Invalid sandbox envelope: {e}")))?;
    let tree: WidgetNode =
        serde_json::from_value(raw.tree).map_err(|e| WidgetFault::new(WidgetFaultKind::InvalidOutput, format!("render() must return a vv.ui node: {e}")))?;

    Ok(WidgetEvalOutcome {
        tree,
        state: raw.state,
        state_ops: raw.ops,
        actions: raw.actions,
    })
}

fn evaluate_user_source<'js>(ctx: &Ctx<'js>, source: &str) -> rquickjs::Result<(Option<Function<'js>>, Option<Function<'js>>, Option<JsValue<'js>>)> {
    let uses_esm = source.contains("export ") || source.contains("export{") || source.contains("import ");
    if uses_esm {
        let declared = Module::declare(ctx.clone(), "widget.js", source)?;
        let (evaluated, promise) = declared.eval()?;
        let _: JsValue = promise.finish()?;
        let ns = evaluated.namespace()?;
        let render_fn = ns.get::<_, Function>("render").ok().or_else(|| ns.get::<_, Function>("default").ok());
        let action_fn = ns.get::<_, Function>("onAction").ok();
        return Ok((render_fn, action_fn, None));
    }

    let val: JsValue = ctx.eval(source)?;
    let globals = ctx.globals();
    let render_fn = globals.get::<_, Function>("render").ok();
    let action_fn = globals.get::<_, Function>("onAction").ok();
    let direct_val = if render_fn.is_none() && val.is_object() { Some(val) } else { None };
    Ok((render_fn, action_fn, direct_val))
}

fn classify_caught_error(err: &CaughtError<'_>, timed_out: bool) -> WidgetFault {
    if timed_out {
        return WidgetFault::new(WidgetFaultKind::Timeout, "Execution timed out (exceeded CPU budget)");
    }
    match err {
        CaughtError::Exception(ex) => {
            let msg = ex.message().unwrap_or_else(|| ex.to_string());
            let stack = ex.stack().unwrap_or_default();
            let full = format!("{msg}\n{stack}");
            let lower = full.to_ascii_lowercase();
            let (line, col) = match extract_line_col(&stack) {
                (Some(ln), c) => (Some(ln), c),
                (None, _) => extract_line_col(&msg),
            };

            if lower.contains("interrupted") {
                return WidgetFault::new(WidgetFaultKind::Timeout, "Execution timed out (exceeded CPU budget)");
            }
            if lower.contains("out of memory") || lower.contains("memory limit") || lower.contains("allocation") {
                return WidgetFault::new(WidgetFaultKind::OutOfMemory, "Memory limit exceeded (16 MiB sandbox cap)");
            }
            if lower.contains("stack overflow") || lower.contains("maximum call stack") {
                return WidgetFault::new(WidgetFaultKind::OutOfMemory, "Call stack limit exceeded (256 KiB cap)");
            }
            if lower.contains("syntaxerror") || lower.contains("unexpected token") || lower.contains("expecting") {
                return WidgetFault::new(WidgetFaultKind::Syntax, msg).with_location(line, col);
            }
            if lower.contains("module") && (lower.contains("import") || lower.contains("loader")) {
                return WidgetFault::new(WidgetFaultKind::Security, "Module imports are disabled in the widget sandbox").with_location(line, col);
            }
            WidgetFault::new(WidgetFaultKind::Runtime, msg).with_location(line, col)
        }
        CaughtError::Error(e) => {
            let msg = e.to_string();
            let lower = msg.to_ascii_lowercase();
            if lower.contains("interrupted") {
                WidgetFault::new(WidgetFaultKind::Timeout, "Execution timed out (exceeded CPU budget)")
            } else if lower.contains("out of memory") || lower.contains("allocation") {
                WidgetFault::new(WidgetFaultKind::OutOfMemory, "Memory limit exceeded (16 MiB sandbox cap)")
            } else {
                WidgetFault::new(WidgetFaultKind::Runtime, msg)
            }
        }
        CaughtError::Value(v) => WidgetFault::new(WidgetFaultKind::Runtime, format!("Thrown value: {v:?}")),
    }
}

fn extract_line_col(text: &str) -> (Option<u32>, Option<u32>) {
    for part in text.split(&['(', ')', ' ', '\n'][..]) {
        if let Some(rest) = part.strip_prefix("widget.js:") {
            let mut nums = rest.split(':');
            let line = nums.next().and_then(|s| s.parse::<u32>().ok());
            let col = nums.next().and_then(|s| s.parse::<u32>().ok());
            if line.is_some() {
                return (line, col);
            }
        }
    }
    (None, None)
}

pub(crate) fn parse_state_map(raw: Option<&str>) -> BTreeMap<String, Value> {
    let Some(trimmed) = raw.map(str::trim).filter(|s| !s.is_empty()) else {
        return BTreeMap::new();
    };
    match serde_json::from_str::<Value>(trimmed) {
        Ok(Value::Object(map)) => map.into_iter().collect(),
        _ => BTreeMap::new(),
    }
}

pub(crate) fn compile_canvas2d_svg(width: f32, height: f32, commands: &[WidgetCanvasCmd], font_family: &str) -> String {
    let (w, h) = (width.max(1.0), height.max(1.0));
    let mut out = format!(r#"<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 {w} {h}" width="{w}" height="{h}">"#);
    for cmd in commands {
        match cmd {
            WidgetCanvasCmd::Rect {
                x,
                y,
                w: rw,
                h: rh,
                rx,
                fill,
                stroke,
            } => out.push_str(&format!(
                r#"<rect x="{x}" y="{y}" width="{rw}" height="{rh}" rx="{}" fill="{}" stroke="{}"/>"#,
                rx.unwrap_or(0.0),
                esc_attr(fill.as_deref().unwrap_or("#4d7a2a")),
                esc_attr(stroke.as_deref().unwrap_or("none"))
            )),
            WidgetCanvasCmd::Circle { cx, cy, r, fill, stroke } => out.push_str(&format!(
                r#"<circle cx="{cx}" cy="{cy}" r="{r}" fill="{}" stroke="{}"/>"#,
                esc_attr(fill.as_deref().unwrap_or("#4d7a2a")),
                esc_attr(stroke.as_deref().unwrap_or("none"))
            )),
            WidgetCanvasCmd::Line {
                x1,
                y1,
                x2,
                y2,
                stroke,
                stroke_width,
            } => out.push_str(&format!(
                r#"<line x1="{x1}" y1="{y1}" x2="{x2}" y2="{y2}" stroke="{}" stroke-width="{}"/>"#,
                esc_attr(stroke.as_deref().unwrap_or("#5e5852")),
                stroke_width.unwrap_or(1.5)
            )),
            WidgetCanvasCmd::Text { x, y, text: txt, fill, size } => out.push_str(&format!(
                r#"<text x="{x}" y="{y}" fill="{}" font-family="{font_family}" font-size="{}">{}</text>"#,
                esc_attr(fill.as_deref().unwrap_or("#1c1917")),
                size.unwrap_or(12.0),
                esc_xml(txt)
            )),
            WidgetCanvasCmd::Path { d, fill, stroke, stroke_width } => out.push_str(&format!(
                r#"<path d="{}" fill="{}" stroke="{}" stroke-width="{}"/>"#,
                esc_attr(d),
                esc_attr(fill.as_deref().unwrap_or("none")),
                esc_attr(stroke.as_deref().unwrap_or("#4d7a2a")),
                stroke_width.unwrap_or(1.5)
            )),
        }
    }
    out.push_str("</svg>");
    out
}

fn esc_xml(raw: &str) -> String {
    raw.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;")
}

fn esc_attr(raw: &str) -> String {
    esc_xml(raw).replace('"', "&quot;")
}

pub(crate) fn format_num(n: f64) -> String {
    if (n - n.round()).abs() < 1e-6 {
        format!("{}", n.round() as i64)
    } else {
        format!("{n:.2}").trim_end_matches('0').trim_end_matches('.').to_owned()
    }
}

pub(crate) fn slug_id(raw: &str) -> String {
    let out: String = raw.chars().filter(|c| c.is_ascii_alphanumeric() || *c == '-' || *c == '_').collect();
    if out.is_empty() { "action".to_owned() } else { out }
}
