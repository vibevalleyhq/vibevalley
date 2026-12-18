package widget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"vibevalley.dev/vibevalley/pkg/js"
)

const (
	// DefaultMaxMemoryBytes is the hard memory ceiling per isolated widget realm (16 MiB).
	DefaultMaxMemoryBytes = 16 * 1024 * 1024
	// DefaultMaxCallStack is the maximum JS call-stack depth per isolated widget realm.
	DefaultMaxCallStack = 256
	// DefaultTimeout is the default wall-clock budget per render or event handler (25 ms).
	DefaultTimeout = 25 * time.Millisecond
	// DefaultTaskTimeout is the opt-in task-mode execution budget (500 ms).
	DefaultTaskTimeout = 500 * time.Millisecond
	// DefaultMaxSourceBytes is the maximum source size accepted into the sandbox (512 KiB).
	DefaultMaxSourceBytes = 512 * 1024
)

// Limits configures CPU, memory, call-stack, and determinism limits for one sandbox turn.
type Limits struct {
	MaxMemoryBytes int
	MaxCallStack   int
	Timeout        time.Duration
	TaskMode       bool
	Deterministic  *js.DeterministicConfig
}

// DefaultLimits returns the standard interactive widget sandbox limits.
func DefaultLimits() Limits {
	return Limits{
		MaxMemoryBytes: DefaultMaxMemoryBytes,
		MaxCallStack:   DefaultMaxCallStack,
		Timeout:        DefaultTimeout,
		TaskMode:       false,
	}
}

// TaskModeLimits returns the opt-in 500ms task-mode limits.
func TaskModeLimits() Limits {
	l := DefaultLimits()
	l.Timeout = DefaultTaskTimeout
	l.TaskMode = true
	return l
}

// EffectiveTimeout clamps Timeout into the valid budget for normal or task mode.
func (l Limits) EffectiveTimeout() time.Duration {
	t := l.Timeout
	if t <= 0 {
		if l.TaskMode {
			return DefaultTaskTimeout
		}
		return DefaultTimeout
	}
	if l.TaskMode {
		if t < DefaultTimeout {
			return DefaultTimeout
		}
		if t > DefaultTaskTimeout {
			return DefaultTaskTimeout
		}
		return t
	}
	if t < time.Millisecond {
		return time.Millisecond
	}
	if t > DefaultTimeout {
		return DefaultTimeout
	}
	return t
}

// EvalOutcome holds the typed result of evaluating a sandboxed widget turn.
type EvalOutcome struct {
	Tree     Node                       `json:"tree"`
	State    map[string]json.RawMessage `json:"state"`
	StateOps []StateOp                  `json:"ops"`
	Actions  []Action                   `json:"actions"`
}

type rawSandboxOutput struct {
	Tree    json.RawMessage            `json:"tree"`
	State   map[string]json.RawMessage `json:"state"`
	Ops     []StateOp                  `json:"ops"`
	Actions []Action                   `json:"actions"`
}

const sdkBootstrapJS = `
(function(global, initialState, ctxInfo) {
  const blockedNames = ["fs", "fetch", "XMLHttpRequest", "WebSocket", "process", "env", "require", "window", "document", "os", "std"];
  for (let i = 0; i < blockedNames.length; i++) {
    try { delete global[blockedNames[i]]; } catch (_) {}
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
    for (let i = 0; i < children.length; i++) {
      const c = children[i];
      if (c && typeof c === "object" && typeof c.kind === "string") {
        out.push(c);
      }
    }
    return out;
  }

  function uiNode(kind, props, handlerFields, hasChildren) {
    const p = props && typeof props === "object" ? props : {};
    const out = { kind: kind };
    const keys = Object.keys(p);
    for (let i = 0; i < keys.length; i++) {
      const k = keys[i];
      if (handlerFields && handlerFields.indexOf(k) >= 0) {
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
      const tabs = rawTabs.map((t) => {
        const tab = {
          id: String(t && t.id !== undefined ? t.id : ""),
          label: String(t && t.label !== undefined ? t.label : ""),
          children: normChildren(t && t.children),
        };
        if (t && t.onSelect !== undefined) {
          const hid = registerHandler(t.onSelect);
          if (hid !== undefined) tab.onSelect = hid;
        }
        return tab;
      });
      return { kind: "tabs", active: p && p.active !== undefined ? String(p.active) : undefined, tabs: tabs };
    },
    Button: (p) => uiNode("button", p, ["onPress"], false),
    Slider: (p) => uiNode("slider", p, ["onChange"], false),
    Switch: (p) => uiNode("switch", p, ["onChange"], false),
    Select: (p) => uiNode("select", p, ["onChange"], false),
    Input: (p) => uiNode("input", p, ["onChange", "onSubmit"], false),
    Table: (p) => {
      const cols = Array.isArray(p && p.columns) ? p.columns.map((c) => typeof c === "string" ? { label: c } : c) : [];
      const rows = Array.isArray(p && p.rows) ? p.rows.map((r) => Array.isArray(r) ? r.map((v) => String(v)) : []) : [];
      return { kind: "table", columns: cols, rows: rows };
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
    copy: (text) => actions.push({ action: "copy", payload: { text: String(text == null ? "" : text) } }),
    navigate: (path) => actions.push({ action: "navigate", payload: { path: String(path == null ? "" : path) } }),
    suggest: (payload) => actions.push({ action: "suggest", payload: payload == null ? {} : payload }),
    askAgentFix: (reason) => actions.push({ action: "askAgentFix", payload: { reason: String(reason == null ? "" : reason) } }),
    resetState: () => {
      const keys = Object.keys(stateMap);
      for (let i = 0; i < keys.length; i++) {
        delete stateMap[keys[i]];
        ops.push({ op: "delete", key: keys[i] });
      }
      actions.push({ action: "resetState", payload: {} });
    },
    emit: (name, payload) => actions.push({ action: String(name), payload: payload == null ? {} : payload }),
  });

  const context = Object.freeze(ctxInfo || {});
  const vv = Object.freeze({ ui: ui, state: state, context: context, action: action });
  global.vv = vv;

  return {
    vv: vv,
    resetHandlers: () => { seq = 0; handlers.clear(); },
    invokeHandler: (id, value) => {
      const fn = handlers.get(id);
      if (typeof fn === "function") {
        return { invoked: true, value: fn(value, state, context) };
      }
      return { invoked: false };
    },
    finish: (tree) => JSON.stringify({ tree: tree, state: Object.assign({}, stateMap), ops: ops, actions: actions }),
  };
})
`

var (
	reImportStmt    = regexp.MustCompile(`(?m)^\s*import\s+`)
	reExportDefault = regexp.MustCompile(`(?m)^\s*export\s+default\s+`)
	reExportDecl    = regexp.MustCompile(`(?m)^\s*export\s+(function|const|let|var)\s+`)
)

// EvalRender evaluates a widget's render(state, ctx) (or direct vv.ui node expression)
// inside a fresh isolated pkg/js goja sandbox realm.
func EvalRender(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo ContextInfo,
	limits Limits,
) (*EvalOutcome, *Fault) {
	return runSandbox(ctx, source, state, contextInfo, "", nil, false, limits)
}

// EvalWithEvent invokes handlerID with optional eventValue and runs a fresh render(state, ctx) pass.
func EvalWithEvent(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo ContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	limits Limits,
) (*EvalOutcome, *Fault) {
	return runSandbox(ctx, source, state, contextInfo, handlerID, eventValue, true, limits)
}

type widgetHarness struct {
	globalVal  moejs.Value
	harnessVal moejs.Value
	vvState    moejs.Value
	vvContext  moejs.Value
}

func runSandbox(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo ContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	hasEvent bool,
	limits Limits,
) (*EvalOutcome, *Fault) {
	trimmed := strings.TrimSpace(source)
	if fault := validateSandboxSource(trimmed); fault != nil {
		return nil, fault
	}

	sb, err := js.New(js.Options{
		Limits:        buildSandboxJSLimits(limits),
		Deterministic: limits.Deterministic,
	})
	if err != nil {
		return nil, mapJSErrorToFault(err)
	}

	stateBytes := marshalStateMap(state)
	ctxBytes, err := json.Marshal(contextInfo)
	if err != nil {
		ctxBytes = []byte("{}")
	}
	normalizedSource := normalizeESMSource(trimmed)

	resVal, err := sb.Run(ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
		return execWidgetInRuntime(rt, normalizedSource, stateBytes, ctxBytes, handlerID, eventValue, hasEvent)
	})
	if err != nil {
		if inv, ok := errors.AsType[*invalidOutputErr](err); ok {
			return nil, NewFault(FaultInvalidOutput, inv.msg)
		}
		return nil, mapJSErrorToFault(err)
	}
	return decodeSandboxOutcome(resVal)
}

func validateSandboxSource(trimmed string) *Fault {
	if trimmed == "" {
		return NewFault(FaultEmptySource, "Widget source is empty")
	}
	if len(trimmed) > DefaultMaxSourceBytes {
		return NewFault(FaultOutOfMemory, fmt.Sprintf("Widget source exceeds %d byte limit", DefaultMaxSourceBytes))
	}
	if reImportStmt.MatchString(trimmed) {
		return NewFault(FaultSecurity, "Module imports are disabled in the widget sandbox")
	}
	return nil
}

func buildSandboxJSLimits(limits Limits) js.Limits {
	jsLim := js.WidgetLimits(limits.TaskMode)
	jsLim.Timeout = limits.EffectiveTimeout()
	if limits.MaxMemoryBytes > 0 {
		jsLim.MaxMemoryBytes = limits.MaxMemoryBytes
	}
	if limits.MaxCallStack > 0 {
		jsLim.MaxCallStackSize = limits.MaxCallStack
	}
	return jsLim
}

func execWidgetInRuntime(
	rt *moejs.Runtime,
	normalizedSource string,
	stateBytes, ctxBytes []byte,
	handlerID string,
	eventValue json.RawMessage,
	hasEvent bool,
) (moejs.Value, error) {
	h, err := bootstrapWidgetHarness(rt, stateBytes, ctxBytes)
	if err != nil {
		return moejs.Undefined(), err
	}
	widgetScript, err := moejs.CompileScript("widget.js", normalizedSource)
	if err != nil {
		return moejs.Undefined(), err
	}
	evalVal, err := rt.RunScript(widgetScript)
	if err != nil {
		return moejs.Undefined(), err
	}
	treeVal, err := evaluateWidgetTree(rt, h, evalVal, handlerID, eventValue, hasEvent)
	if err != nil {
		return moejs.Undefined(), err
	}
	finishVal, err := rt.Get(h.harnessVal, "finish")
	if err != nil || !isJSCallable(finishVal) {
		return moejs.Undefined(), errors.New("widget harness finish missing")
	}
	return rt.CallFunction(finishVal, moejs.Undefined(), treeVal)
}

func bootstrapWidgetHarness(rt *moejs.Runtime, stateBytes, ctxBytes []byte) (widgetHarness, error) {
	bootScript, err := moejs.CompileScript("vv_sdk_bootstrap.js", sdkBootstrapJS)
	if err != nil {
		return widgetHarness{}, err
	}
	initVal, err := rt.RunScript(bootScript)
	if err != nil {
		return widgetHarness{}, err
	}
	initStateJS, err := rt.ParseJSON(stateBytes)
	if err != nil {
		return widgetHarness{}, err
	}
	ctxInfoJS, err := rt.ParseJSON(ctxBytes)
	if err != nil {
		return widgetHarness{}, err
	}
	globalVal := engine.ObjectValue(rt.Realm().Global)
	harnessVal, err := rt.CallFunction(initVal, moejs.Undefined(), globalVal, initStateJS, ctxInfoJS)
	if err != nil {
		return widgetHarness{}, err
	}
	vvVal, err := rt.Get(harnessVal, "vv")
	if err != nil {
		return widgetHarness{}, err
	}
	vvState, err := rt.Get(vvVal, "state")
	if err != nil {
		return widgetHarness{}, err
	}
	vvContext, err := rt.Get(vvVal, "context")
	if err != nil {
		return widgetHarness{}, err
	}
	return widgetHarness{
		globalVal:  globalVal,
		harnessVal: harnessVal,
		vvState:    vvState,
		vvContext:  vvContext,
	}, nil
}

func evaluateWidgetTree(
	rt *moejs.Runtime,
	h widgetHarness,
	evalVal moejs.Value,
	handlerID string,
	eventValue json.RawMessage,
	hasEvent bool,
) (moejs.Value, error) {
	renderVal, _ := rt.Get(h.globalVal, "render")
	if !isJSCallable(renderVal) {
		renderVal, _ = rt.Get(h.globalVal, "__vv_default")
	}
	if isJSCallable(renderVal) {
		firstTree, err := rt.CallFunction(renderVal, moejs.Undefined(), h.vvState, h.vvContext)
		if err != nil {
			return moejs.Undefined(), err
		}
		if !hasEvent {
			return firstTree, nil
		}
		actionVal, _ := rt.Get(h.globalVal, "onAction")
		return dispatchWidgetEvent(rt, h, renderVal, actionVal, handlerID, eventValue)
	}
	if !evalVal.IsUndefined() && !evalVal.IsNull() {
		return evalVal, nil
	}
	return moejs.Undefined(), &invalidOutputErr{msg: "Widget must export render(state, ctx) or evaluate to a vv.ui node"}
}

func dispatchWidgetEvent(
	rt *moejs.Runtime,
	h widgetHarness,
	renderVal, actionVal moejs.Value,
	handlerID string,
	eventValue json.RawMessage,
) (moejs.Value, error) {
	invokeVal, _ := rt.Get(h.harnessVal, "invokeHandler")
	argJS := moejs.Undefined()
	if len(eventValue) > 0 {
		parsedArg, err := rt.ParseJSON(eventValue)
		if err != nil {
			return moejs.Undefined(), err
		}
		argJS = parsedArg
	}
	invokedVal, err := rt.CallFunction(invokeVal, moejs.Undefined(), moejs.String(handlerID), argJS)
	if err != nil {
		return moejs.Undefined(), err
	}
	if !wasHandlerInvoked(rt, invokedVal) && isJSCallable(actionVal) {
		if _, err := rt.CallFunction(actionVal, moejs.Undefined(), moejs.String(handlerID), argJS, h.vvState, h.vvContext); err != nil {
			return moejs.Undefined(), err
		}
	}
	if resetVal, err := rt.Get(h.harnessVal, "resetHandlers"); err == nil && isJSCallable(resetVal) {
		if _, err := rt.CallFunction(resetVal, moejs.Undefined()); err != nil {
			return moejs.Undefined(), err
		}
	}
	return rt.CallFunction(renderVal, moejs.Undefined(), h.vvState, h.vvContext)
}

func wasHandlerInvoked(rt *moejs.Runtime, invokedVal moejs.Value) bool {
	if !invokedVal.IsObject() {
		return false
	}
	invFlag, err := rt.Get(invokedVal, "invoked")
	return err == nil && invFlag.AsBool()
}

func isJSCallable(v moejs.Value) bool {
	return v.IsObject() && v.AsObject().FunctionData() != nil
}

func decodeSandboxOutcome(resVal moejs.Value) (*EvalOutcome, *Fault) {
	if resVal.IsUndefined() || resVal.IsNull() {
		return nil, NewFault(FaultInvalidOutput, "Widget returned empty output")
	}
	var raw rawSandboxOutput
	if err := json.Unmarshal([]byte(resVal.String()), &raw); err != nil {
		return nil, NewFault(FaultInvalidOutput, fmt.Sprintf("Invalid sandbox envelope: %v", err))
	}
	if len(raw.Tree) == 0 || string(raw.Tree) == "null" {
		return nil, NewFault(FaultInvalidOutput, "render() must return a vv.ui node")
	}
	var tree Node
	if err := json.Unmarshal(raw.Tree, &tree); err != nil {
		return nil, NewFault(FaultInvalidOutput, fmt.Sprintf("render() must return a vv.ui node: %v", err))
	}
	if raw.State == nil {
		raw.State = make(map[string]json.RawMessage)
	}
	return &EvalOutcome{
		Tree:     tree,
		State:    raw.State,
		StateOps: raw.Ops,
		Actions:  raw.Actions,
	}, nil
}

type invalidOutputErr struct {
	msg string
}

func (e *invalidOutputErr) Error() string { return e.msg }

func normalizeESMSource(source string) string {
	s := reExportDefault.ReplaceAllString(source, "var __vv_default = ")
	s = reExportDecl.ReplaceAllString(s, "$1 ")
	return s
}

func marshalStateMap(state map[string]json.RawMessage) []byte {
	if len(state) == 0 {
		return []byte("{}")
	}
	b, err := json.Marshal(state)
	if err != nil {
		return []byte("{}")
	}
	return b
}

func mapJSErrorToFault(err error) *Fault {
	if je, ok := errors.AsType[*js.Error](err); ok {
		var kind FaultKind
		switch je.Kind {
		case js.ErrSyntax:
			kind = FaultSyntax
		case js.ErrTimeout, js.ErrCancelled, js.ErrStepQuota:
			kind = FaultTimeout
		case js.ErrMemoryLimit, js.ErrStackOverflow, js.ErrQuotaExceeded, js.ErrVariableQuota:
			kind = FaultOutOfMemory
		case js.ErrSecurity:
			kind = FaultSecurity
		default:
			kind = FaultRuntime
		}
		return NewFault(kind, je.Message).WithLocation(je.Line, je.Col)
	}
	return NewFault(FaultRuntime, err.Error())
}
