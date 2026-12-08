package rich

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/dop251/goja"
	"vibevalley.dev/vibevalley/kit/js"
)

const (
	// DefaultWidgetMaxMemoryBytes is the hard memory ceiling per isolated widget realm (16 MiB).
	DefaultWidgetMaxMemoryBytes = 16 * 1024 * 1024
	// DefaultWidgetMaxCallStack is the maximum JS call-stack depth per isolated widget realm.
	DefaultWidgetMaxCallStack = 256
	// DefaultWidgetTimeout is the default wall-clock budget per render or event handler (25 ms).
	DefaultWidgetTimeout = 25 * time.Millisecond
	// DefaultWidgetTaskTimeout is the opt-in task-mode execution budget (500 ms).
	DefaultWidgetTaskTimeout = 500 * time.Millisecond
	// DefaultWidgetMaxSourceBytes is the maximum source size accepted into the sandbox (512 KiB).
	DefaultWidgetMaxSourceBytes = 512 * 1024
)

// WidgetLimits configures CPU, memory, call-stack, and determinism limits for one sandbox turn.
type WidgetLimits struct {
	MaxMemoryBytes int
	MaxCallStack   int
	Timeout        time.Duration
	TaskMode       bool
	Deterministic  *js.DeterministicConfig
}

// DefaultWidgetLimits returns the standard interactive widget sandbox limits.
func DefaultWidgetLimits() WidgetLimits {
	return WidgetLimits{
		MaxMemoryBytes: DefaultWidgetMaxMemoryBytes,
		MaxCallStack:   DefaultWidgetMaxCallStack,
		Timeout:        DefaultWidgetTimeout,
		TaskMode:       false,
	}
}

// TaskModeWidgetLimits returns the opt-in 500ms task-mode limits.
func TaskModeWidgetLimits() WidgetLimits {
	l := DefaultWidgetLimits()
	l.Timeout = DefaultWidgetTaskTimeout
	l.TaskMode = true
	return l
}

// EffectiveTimeout clamps Timeout into the valid budget for normal or task mode.
func (l WidgetLimits) EffectiveTimeout() time.Duration {
	t := l.Timeout
	if t <= 0 {
		if l.TaskMode {
			return DefaultWidgetTaskTimeout
		}
		return DefaultWidgetTimeout
	}
	if l.TaskMode {
		if t < DefaultWidgetTimeout {
			return DefaultWidgetTimeout
		}
		if t > DefaultWidgetTaskTimeout {
			return DefaultWidgetTaskTimeout
		}
		return t
	}
	if t < time.Millisecond {
		return time.Millisecond
	}
	if t > DefaultWidgetTimeout {
		return DefaultWidgetTimeout
	}
	return t
}

// WidgetEvalOutcome holds the typed result of evaluating a sandboxed widget turn.
type WidgetEvalOutcome struct {
	Tree     WidgetNode                 `json:"tree"`
	State    map[string]json.RawMessage `json:"state"`
	StateOps []WidgetStateOp            `json:"ops"`
	Actions  []WidgetAction             `json:"actions"`
}

type rawSandboxOutput struct {
	Tree    json.RawMessage            `json:"tree"`
	State   map[string]json.RawMessage `json:"state"`
	Ops     []WidgetStateOp            `json:"ops"`
	Actions []WidgetAction             `json:"actions"`
}

const widgetSDKBootstrapJS = `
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

// EvalWidgetRender evaluates a widget's render(state, ctx) (or direct vv.ui node expression)
// inside a fresh isolated kit/js goja sandbox realm.
func EvalWidgetRender(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo WidgetContextInfo,
	limits WidgetLimits,
) (*WidgetEvalOutcome, *WidgetFault) {
	return runWidgetSandbox(ctx, source, state, contextInfo, "", nil, false, limits)
}

// EvalWidgetWithEvent invokes handlerID with optional eventValue and runs a fresh render(state, ctx) pass.
func EvalWidgetWithEvent(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo WidgetContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	limits WidgetLimits,
) (*WidgetEvalOutcome, *WidgetFault) {
	return runWidgetSandbox(ctx, source, state, contextInfo, handlerID, eventValue, true, limits)
}

func runWidgetSandbox(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	contextInfo WidgetContextInfo,
	handlerID string,
	eventValue json.RawMessage,
	hasEvent bool,
	limits WidgetLimits,
) (*WidgetEvalOutcome, *WidgetFault) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return nil, NewWidgetFault(FaultEmptySource, "Widget source is empty")
	}
	if len(trimmed) > DefaultWidgetMaxSourceBytes {
		return nil, NewWidgetFault(FaultOutOfMemory, fmt.Sprintf("Widget source exceeds %d byte limit", DefaultWidgetMaxSourceBytes))
	}
	if reImportStmt.MatchString(trimmed) {
		return nil, NewWidgetFault(FaultSecurity, "Module imports are disabled in the widget sandbox")
	}

	jsLim := js.WidgetLimits(limits.TaskMode)
	jsLim.Timeout = limits.EffectiveTimeout()
	if limits.MaxMemoryBytes > 0 {
		jsLim.MaxMemoryBytes = limits.MaxMemoryBytes
	}
	if limits.MaxCallStack > 0 {
		jsLim.MaxCallStackSize = limits.MaxCallStack
	}

	sb, err := js.New(js.Options{
		Limits:        jsLim,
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

	normalizedSource := normalizeWidgetESMSource(trimmed)

	resVal, err := sb.Run(ctx, func(vm *goja.Runtime) (goja.Value, error) {
		initVal, err := vm.RunScript("vv_sdk_bootstrap.js", widgetSDKBootstrapJS)
		if err != nil {
			return nil, err
		}
		initFn, ok := goja.AssertFunction(initVal)
		if !ok {
			return nil, fmt.Errorf("widget SDK bootstrap did not return function")
		}

		jsonObj := vm.Get("JSON").ToObject(vm)
		parseFn, ok := goja.AssertFunction(jsonObj.Get("parse"))
		if !ok {
			return nil, fmt.Errorf("JSON.parse unavailable")
		}

		initStateJS, err := parseFn(jsonObj, vm.ToValue(string(stateBytes)))
		if err != nil {
			return nil, err
		}
		ctxInfoJS, err := parseFn(jsonObj, vm.ToValue(string(ctxBytes)))
		if err != nil {
			return nil, err
		}

		harnessVal, err := initFn(goja.Undefined(), vm.GlobalObject(), initStateJS, ctxInfoJS)
		if err != nil {
			return nil, err
		}
		harness := harnessVal.ToObject(vm)
		vvObj := harness.Get("vv").ToObject(vm)
		vvState := vvObj.Get("state")
		vvContext := vvObj.Get("context")

		evalVal, err := vm.RunScript("widget.js", normalizedSource)
		if err != nil {
			return nil, err
		}

		var renderFn goja.Callable
		if fn, ok := goja.AssertFunction(vm.Get("render")); ok {
			renderFn = fn
		} else if fn, ok := goja.AssertFunction(vm.Get("__vv_default")); ok {
			renderFn = fn
		}
		var actionFn goja.Callable
		if fn, ok := goja.AssertFunction(vm.Get("onAction")); ok {
			actionFn = fn
		}

		var treeVal goja.Value
		if renderFn != nil {
			firstTree, err := renderFn(goja.Undefined(), vvState, vvContext)
			if err != nil {
				return nil, err
			}
			if hasEvent {
				invokeFn, _ := goja.AssertFunction(harness.Get("invokeHandler"))
				var argJS goja.Value = goja.Undefined()
				if len(eventValue) > 0 {
					parsedArg, err := parseFn(jsonObj, vm.ToValue(string(eventValue)))
					if err != nil {
						return nil, err
					}
					argJS = parsedArg
				}
				invokedVal, err := invokeFn(goja.Undefined(), vm.ToValue(handlerID), argJS)
				if err != nil {
					return nil, err
				}
				wasInvoked := false
				if invObj := invokedVal.ToObject(vm); invObj != nil {
					wasInvoked = invObj.Get("invoked").ToBoolean()
				}
				if !wasInvoked && actionFn != nil {
					if _, err := actionFn(goja.Undefined(), vm.ToValue(handlerID), argJS, vvState, vvContext); err != nil {
						return nil, err
					}
				}
				if resetFn, ok := goja.AssertFunction(harness.Get("resetHandlers")); ok {
					if _, err := resetFn(goja.Undefined()); err != nil {
						return nil, err
					}
				}
				treeVal, err = renderFn(goja.Undefined(), vvState, vvContext)
				if err != nil {
					return nil, err
				}
			} else {
				treeVal = firstTree
			}
		} else if evalVal != nil && !goja.IsUndefined(evalVal) && !goja.IsNull(evalVal) {
			treeVal = evalVal
		} else {
			return nil, &widgetInvalidOutputErr{msg: "Widget must export render(state, ctx) or evaluate to a vv.ui node"}
		}

		finishFn, ok := goja.AssertFunction(harness.Get("finish"))
		if !ok {
			return nil, fmt.Errorf("widget harness finish missing")
		}
		return finishFn(goja.Undefined(), treeVal)
	})
	if err != nil {
		if inv, ok := errors.AsType[*widgetInvalidOutputErr](err); ok {
			return nil, NewWidgetFault(FaultInvalidOutput, inv.msg)
		}
		return nil, mapJSErrorToFault(err)
	}

	if resVal == nil || goja.IsUndefined(resVal) || goja.IsNull(resVal) {
		return nil, NewWidgetFault(FaultInvalidOutput, "Widget returned empty output")
	}

	var raw rawSandboxOutput
	if err := json.Unmarshal([]byte(resVal.String()), &raw); err != nil {
		return nil, NewWidgetFault(FaultInvalidOutput, fmt.Sprintf("Invalid sandbox envelope: %v", err))
	}
	if len(raw.Tree) == 0 || string(raw.Tree) == "null" {
		return nil, NewWidgetFault(FaultInvalidOutput, "render() must return a vv.ui node")
	}
	var tree WidgetNode
	if err := json.Unmarshal(raw.Tree, &tree); err != nil {
		return nil, NewWidgetFault(FaultInvalidOutput, fmt.Sprintf("render() must return a vv.ui node: %v", err))
	}
	if raw.State == nil {
		raw.State = make(map[string]json.RawMessage)
	}
	return &WidgetEvalOutcome{
		Tree:     tree,
		State:    raw.State,
		StateOps: raw.Ops,
		Actions:  raw.Actions,
	}, nil
}

type widgetInvalidOutputErr struct {
	msg string
}

func (e *widgetInvalidOutputErr) Error() string { return e.msg }

func normalizeWidgetESMSource(source string) string {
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

func mapJSErrorToFault(err error) *WidgetFault {
	if je, ok := errors.AsType[*js.Error](err); ok {
		var kind WidgetFaultKind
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
		return NewWidgetFault(kind, je.Message).WithLocation(je.Line, je.Col)
	}
	return NewWidgetFault(FaultRuntime, err.Error())
}
