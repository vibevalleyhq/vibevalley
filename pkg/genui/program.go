package genui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/MoeForge/moejs/engine"
	"vibevalley.dev/vibevalley/pkg/js"
)

const (
	defaultMaxMemoryBytes = 16 * 1024 * 1024
	defaultMaxCallStack   = 256
	defaultTimeout        = 25 * time.Millisecond
	defaultTaskTimeout    = 500 * time.Millisecond
	defaultMaxSourceBytes = 256 * 1024
)

const vvUIModuleTS = `
const host = () => (globalThis as any).__vv_host;

export const __Fragment = Symbol.for("vv.ui.fragment");

function flattenChildren(raw: any, out: any[]): void {
  if (raw == null || typeof raw === "boolean") return;
  if (Array.isArray(raw)) {
    for (const item of raw) flattenChildren(item, out);
    return;
  }
  if (typeof raw === "object") {
    if (raw.kind === "__fragment" && Array.isArray(raw.children)) {
      for (const child of raw.children) flattenChildren(child, out);
    } else if (typeof raw.kind === "string") {
      out.push(raw);
    }
    return;
  }
  out.push({ kind: "text", text: String(raw) });
}

function collectText(children: any[]): string {
  return children
    .filter((c) => c && c.kind === "text" && c.text != null)
    .map((c) => String(c.text))
    .join("");
}

function normOptions(raw: any): Array<{ value: string; label: string }> {
  if (!Array.isArray(raw)) return [];
  return raw.map((opt) => {
    if (opt && typeof opt === "object") {
      const value = String(opt.value ?? opt.id ?? opt.label ?? "");
      const label = String(opt.label ?? value);
      return { value, label };
    }
    const s = String(opt);
    return { value: s, label: s };
  });
}

function makeContainer(kind: string, props: any, children: any[]) {
  const p = props ?? {};
  return {
    kind,
    key: p.key !== undefined ? String(p.key) : undefined,
    title: p.title !== undefined ? String(p.title) : undefined,
    subtitle: p.subtitle !== undefined ? String(p.subtitle) : undefined,
    align: p.align !== undefined ? String(p.align) : undefined,
    justify: p.justify !== undefined ? String(p.justify) : undefined,
    columns: p.columns !== undefined ? Number(p.columns) || 2 : undefined,
    gap: p.gap !== undefined ? Number(p.gap) : undefined,
    wrap: p.wrap !== undefined ? Boolean(p.wrap) : undefined,
    children,
  };
}

export function Card(p: any, c: any[] = []) { return makeContainer("card", p, c); }
export function Row(p: any, c: any[] = []) { return makeContainer("row", p, c); }
export function Col(p: any, c: any[] = []) { return makeContainer("col", p, c); }
export function Grid(p: any, c: any[] = []) { return makeContainer("grid", p, c); }

export function Tab(p: any, c: any[] = []) {
  return {
    kind: "__tab",
    id: String(p?.id ?? p?.label ?? ""),
    label: String(p?.label ?? p?.id ?? ""),
    onSelect: host().register(p?.onSelect),
    children: c,
  };
}

export function Tabs(p: any, c: any[] = []) {
  const tabs: any[] = [];
  if (Array.isArray(p?.tabs)) {
    for (let i = 0; i < p.tabs.length; i++) {
      const t = p.tabs[i] ?? {};
      const tc: any[] = [];
      flattenChildren(t.children, tc);
      tabs.push({
        id: String(t.id ?? t.label ?? i),
        label: String(t.label ?? t.id ?? ""),
        onSelect: host().register(t.onSelect),
        children: tc,
      });
    }
  }
  for (const kid of c) {
    if (kid?.kind === "__tab") {
      tabs.push({ id: kid.id, label: kid.label, onSelect: kid.onSelect, children: kid.children });
    }
  }
  return {
    kind: "tabs",
    key: p?.key !== undefined ? String(p.key) : undefined,
    active: p?.active !== undefined ? String(p.active) : (p?.value !== undefined ? String(p.value) : undefined),
    onChange: host().register(p?.onChange),
    tabs,
  };
}

export function Button(p: any, c: any[] = []) {
  return {
    kind: "button",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: p?.label !== undefined ? String(p.label) : collectText(c),
    tone: p?.tone ? String(p.tone) : undefined,
    selected: Boolean(p?.selected || p?.active),
    disabled: Boolean(p?.disabled),
    onPress: host().register(p?.onPress ?? p?.onClick),
  };
}

export function Slider(p: any) {
  return {
    kind: "slider",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    value: p?.value ?? p?.min ?? 0,
    min: Number(p?.min ?? 0),
    max: Number(p?.max ?? 100),
    step: Number(p?.step ?? 1),
    unit: p?.unit !== undefined ? String(p.unit) : undefined,
    onChange: host().register(p?.onChange),
  };
}

export function Switch(p: any) {
  return {
    kind: "switch",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    checked: Boolean(p?.checked ?? p?.value),
    onChange: host().register(p?.onChange),
  };
}

export function Diff(p: any) {
  return {
    kind: "diff",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    before: String(p?.before ?? ""),
    after: String(p?.after ?? ""),
    checked: Boolean(p?.checked ?? p?.value),
    onChange: host().register(p?.onChange),
  };
}

export function Select(p: any) {
  return {
    kind: "select",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    options: normOptions(p?.options),
    selectedValue: String(p?.value ?? p?.selected ?? ""),
    onChange: host().register(p?.onChange),
  };
}

export function Segmented(p: any) {
  return {
    kind: "segmented",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    options: normOptions(p?.options),
    selectedValue: String(p?.value ?? p?.selected ?? ""),
    onChange: host().register(p?.onChange),
  };
}

export function Input(p: any) {
  return {
    kind: "input",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    value: String(p?.value ?? ""),
    placeholder: String(p?.placeholder ?? ""),
    onChange: host().register(p?.onChange),
    onSubmit: host().register(p?.onSubmit),
  };
}

export function Table(p: any) {
  const cols = Array.isArray(p?.columns)
    ? p.columns.map((col: any) => typeof col === "string" ? { label: col } : { label: String(col?.label ?? ""), align: col?.align })
    : [];
  const rows = Array.isArray(p?.rows)
    ? p.rows.map((r: any) => Array.isArray(r) ? r.map((cell: any) => String(cell ?? "")) : [])
    : [];
  return {
    kind: "table",
    key: p?.key !== undefined ? String(p.key) : undefined,
    tableColumns: cols,
    rows,
    selectedRow: typeof p?.selectedRow === "number" ? p.selectedRow : undefined,
    onSelect: host().register(p?.onSelect ?? p?.onRowSelect),
  };
}

export function Chart(p: any) {
  let spec = p?.spec;
  if (!spec && p?.type) {
    spec = {
      type: p.type,
      categories: p.categories ?? p.x,
      series: p.series,
      bars: p.bars,
      lines: p.lines,
      slices: p.slices,
      interpolation: p.interpolation ?? (p.smooth ? "smooth" : undefined),
      showPoints: p.showPoints ?? true,
      showValues: p.showValues,
      fillOpacity: p.fillOpacity,
      legend: p.legend,
      xAxis: p.xAxis,
      yAxis: p.yAxis,
      y2Axis: p.y2Axis,
      annotations: p.annotations,
    };
  }
  return {
    kind: "chart",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: p?.label !== undefined ? String(p.label) : undefined,
    selectedValue: p?.selectedValue !== undefined ? String(p.selectedValue) : undefined,
    title: String(p?.title ?? ""),
    subtitle: String(p?.subtitle ?? ""),
    value: p?.value !== undefined ? String(p.value) : undefined,
    delta: String(p?.delta ?? ""),
    deltaTone: p?.deltaTone ? String(p.deltaTone) : undefined,
    height: typeof p?.height === "number" ? p.height : 220,
    selectedIndex: typeof p?.selectedIndex === "number" ? p.selectedIndex : undefined,
    ranges: Array.isArray(p?.ranges) ? p.ranges.map(String) : undefined,
    activeRange: p?.activeRange !== undefined ? String(p.activeRange) : undefined,
    onRange: host().register(p?.onRange),
    onSelect: host().register(p?.onSelect),
    spec: spec ?? {},
  };
}

export function Metric(p: any) {
  return {
    kind: "metric",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    value: p?.value ?? "",
    delta: String(p?.delta ?? ""),
    tone: p?.tone ? String(p.tone) : undefined,
  };
}

export function Badge(p: any, c: any[] = []) {
  return {
    kind: "badge",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: p?.label !== undefined ? String(p.label) : collectText(c),
    tone: p?.tone ? String(p.tone) : undefined,
  };
}

export function Text(p: any, c: any[] = []) {
  return {
    kind: "text",
    key: p?.key !== undefined ? String(p.key) : undefined,
    text: p?.text !== undefined ? String(p.text) : (p?.value !== undefined ? String(p.value) : collectText(c)),
    size: p?.size ? String(p.size) : undefined,
    tone: p?.tone ? String(p.tone) : undefined,
    mono: Boolean(p?.mono),
    bold: Boolean(p?.bold),
  };
}

export function Divider(p: any) {
  return { kind: "divider", label: String(p?.label ?? "") };
}

export function Progress(p: any) {
  const maxVal = Number(p?.max ?? 1) > 0 ? Number(p?.max ?? 1) : 1;
  const rawVal = Number(p?.value ?? 0);
  const ratio = maxVal !== 1 ? Math.max(0, Math.min(1, rawVal / maxVal)) : rawVal;
  return {
    kind: "progress",
    key: p?.key !== undefined ? String(p.key) : undefined,
    label: String(p?.label ?? ""),
    value: ratio,
  };
}

export function Callout(p: any, c: any[] = []) {
  return {
    kind: "callout",
    title: String(p?.title ?? ""),
    text: p?.text !== undefined ? String(p.text) : collectText(c),
    tone: p?.tone ? String(p.tone) : undefined,
  };
}

export function Code(p: any, c: any[] = []) {
  return {
    kind: "code",
    language: String(p?.language ?? ""),
    code: p?.code !== undefined ? String(p.code) : collectText(c),
  };
}

export function Diagram(p: any, c: any[] = []) {
  return {
    kind: "diagram",
    source: p?.source !== undefined ? String(p.source) : collectText(c),
    maxWidth: typeof p?.maxWidth === "number" ? p.maxWidth : undefined,
  };
}

export function Markdown(p: any, c: any[] = []) {
  return {
    kind: "markdown",
    text: p?.text !== undefined ? String(p.text) : collectText(c),
  };
}

export function Canvas2D(p: any) {
  return {
    kind: "canvas2D",
    width: typeof p?.width === "number" ? p.width : 320,
    height: typeof p?.height === "number" ? p.height : 140,
    commands: Array.isArray(p?.commands) ? p.commands : [],
    markup: p?.markup !== undefined ? String(p.markup) : undefined,
  };
}

export function Svg(p: any) {
  return {
    kind: "svg",
    width: typeof p?.width === "number" ? p.width : 320,
    height: typeof p?.height === "number" ? p.height : 140,
    markup: String(p?.markup ?? ""),
  };
}

const builtins: Record<string, any> = {
  Card, Row, Col, Grid, Tab, Tabs, Button, Slider, Switch, Diff, Select, Segmented,
  Input, Table, Chart, Metric, Badge, Text, Divider, Progress, Callout, Code, Diagram, Markdown, Canvas2D, Svg,
};
for (const fn of Object.values(builtins)) {
  fn.__vvBuiltin = true;
}

const htmlFallbacks: Record<string, any> = {
  div: Col,
  section: Card,
  span: Text,
  p: Text,
  strong: (p: any, c: any[]) => Text({ ...p, bold: true }, c),
  code: (p: any, c: any[]) => Text({ ...p, mono: true }, c),
  hr: Divider,
  button: Button,
};

export function __jsx(type: any, props: any, ...rawKids: any[]) {
  const children: any[] = [];
  flattenChildren(rawKids, children);
  if (type === __Fragment) return { kind: "__fragment", children };
  if (typeof type === "function") {
    if (type.__vvBuiltin) return type(props ?? {}, children);
    return type({ ...(props ?? {}), children });
  }
  if (typeof type === "string") {
    const target = htmlFallbacks[type] ?? builtins[type];
    if (target) return target(props ?? {}, children);
  }
  return Col(props ?? {}, children);
}

export function useState<T>(initial: T | (() => T)): [T, (next: T | ((prev: T) => T)) => T] {
  return host().useState(initial);
}

export function useMemo<T>(factory: () => T, _deps?: unknown[]): T {
  return factory();
}

export function useTheme(): { dark: boolean; reduceMotion: boolean; locale?: string } {
  return host().context;
}

export function useProps<T = Record<string, unknown>>(): T {
  return (host().context?.props ?? {}) as T;
}

export function useContext(): {
  dark: boolean;
  reduceMotion: boolean;
  locale?: string;
  props: Record<string, unknown>;
  note?: Record<string, unknown>;
  base?: Record<string, unknown>;
  issue?: Record<string, unknown>;
} {
  return host().context;
}

export const actions = Object.freeze({
  copy: (text: string) => host().emit("copy", { text: String(text ?? "") }),
  navigate: (path: string) => host().emit("navigate", { path: String(path ?? "") }),
  suggest: (payload: Record<string, unknown>) => host().emit("suggest", payload ?? {}),
  askAgentFix: (reason: string) => host().emit("askAgentFix", { reason: String(reason ?? "") }),
  resetState: () => host().resetState(),
  emit: (name: string, payload?: Record<string, unknown>) => host().emit(String(name), payload ?? {}),
});

const g = globalThis as any;
for (const [k, v] of Object.entries(builtins)) g[k] = v;
g.useState = useState;
g.useMemo = useMemo;
g.useTheme = useTheme;
g.useProps = useProps;
g.useContext = useContext;
g.actions = actions;
g.__jsx = __jsx;
g.__Fragment = __Fragment;
`

const realmHostInitJS = `
(function(global, initialState, ctxInfo) {
  const blocked = ["fs", "fetch", "XMLHttpRequest", "WebSocket", "process", "env", "require", "window", "document", "os", "std"];
  for (const name of blocked) {
    try { delete global[name]; } catch (_) {}
  }

  let handlerSeq = 0;
  let hookSeq = 0;
  const handlers = new Map();
  const stateMap = Object.assign(Object.create(null), initialState || {});
  const emittedActions = [];
  const rawCtx = ctxInfo || {};
  const context = Object.freeze({
    dark: Boolean(rawCtx.dark),
    reduceMotion: Boolean(rawCtx.reduceMotion),
    locale: rawCtx.locale,
    props: Object.freeze(rawCtx.props || {}),
    note: rawCtx.note ? Object.freeze(rawCtx.note) : undefined,
    base: rawCtx.base ? Object.freeze(rawCtx.base) : undefined,
    issue: rawCtx.issue ? Object.freeze(rawCtx.issue) : undefined,
  });

  const host = {
    context,
    register(fn) {
      if (typeof fn === "string") return fn;
      if (typeof fn !== "function") return undefined;
      const id = "__h_" + (handlerSeq++);
      handlers.set(id, fn);
      return id;
    },
    emit(action, payload) {
      emittedActions.push({ action: String(action), payload: payload && typeof payload === "object" ? payload : {} });
    },
    resetState() {
      for (const k of Object.keys(stateMap)) delete stateMap[k];
      emittedActions.push({ action: "resetState", payload: {} });
    },
    useState(initial) {
      const key = "h" + (hookSeq++);
      if (!Object.prototype.hasOwnProperty.call(stateMap, key) && initial !== undefined) {
        stateMap[key] = typeof initial === "function" ? initial() : initial;
      }
      const cur = stateMap[key];
      const setter = (next) => {
        const prev = stateMap[key];
        stateMap[key] = typeof next === "function" ? next(prev) : next;
        return stateMap[key];
      };
      return [cur, setter];
    },
    beginRender() {
      handlerSeq = 0;
      hookSeq = 0;
      handlers.clear();
    },
    invoke(id, payload) {
      const fn = handlers.get(id);
      if (typeof fn === "function") {
        fn(payload);
        return true;
      }
      return false;
    },
    finish(tree) {
      let root = tree;
      if (root && root.kind === "__fragment") {
        root = { kind: "col", children: root.children || [] };
      }
      return JSON.stringify({ tree: root, state: Object.assign({}, stateMap), actions: emittedActions });
    },
  };

  Object.defineProperty(global, "__vv_host", { value: host, configurable: false, enumerable: false, writable: false });
  return host;
})
`

var (
	compiledVVUIMod = sync.OnceValues(func() (*moejs.Module, error) {
		return moejs.CompileTS("vv:ui", vvUIModuleTS)
	})
	compiledHostInit = sync.OnceValues(func() (*moejs.Script, error) {
		return moejs.CompileScript("vv_ui_host.js", realmHostInitJS)
	})
)

type securityImportError struct{ spec string }

func (e *securityImportError) Error() string {
	return fmt.Sprintf("import %q is disallowed in Intelligent UI sandbox (only \"vv:ui\" is permitted)", e.spec)
}

type outputFaultError struct{ msg string }

func (e *outputFaultError) Error() string { return e.msg }

func linkUIModule(entry *moejs.Module) (*moejs.Module, error) {
	sdkMod, err := compiledVVUIMod()
	if err != nil {
		return nil, err
	}
	return moejs.Link(entry, func(_ moejs.Referrer, spec string) (*moejs.Module, error) {
		if spec == "vv:ui" {
			return sdkMod, nil
		}
		return nil, &securityImportError{spec: spec}
	})
}

func evalImpl(
	ctx context.Context,
	source string,
	state map[string]json.RawMessage,
	ctxInfo Context,
	limits Limits,
) (*Outcome, *FaultError) {
	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		return nil, &FaultError{Kind: FaultEmpty, Message: "Intelligent UI source is empty"}
	}
	if len(trimmed) > defaultMaxSourceBytes {
		return nil, &FaultError{Kind: FaultMemory, Message: "Intelligent UI source exceeds size budget"}
	}
	linked, err := compileLinkedTSXModule(trimmed)
	if err != nil {
		return nil, mapFaultError(err)
	}
	return execLinkedModule(ctx, linked, state, ctxInfo, "", nil, false, limits)
}

func execLinkedModule(
	ctx context.Context,
	linked *moejs.Module,
	state map[string]json.RawMessage,
	ctxInfo Context,
	handlerID string,
	payloadJSON json.RawMessage,
	hasEvent bool,
	limits Limits,
) (*Outcome, *FaultError) {
	jsLim := js.WidgetLimits(limits.TaskMode)
	if limits.Timeout > 0 {
		jsLim.Timeout = limits.Timeout
	}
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
		return nil, mapFaultError(err)
	}

	stateBytes := []byte("{}")
	if len(state) > 0 {
		if b, merr := json.Marshal(state); merr == nil {
			stateBytes = b
		}
	}
	ctxBytes, err := json.Marshal(ctxInfo)
	if err != nil {
		ctxBytes = []byte("{}")
	}

	resVal, err := sb.Run(ctx, func(rt *moejs.Runtime) (moejs.Value, error) {
		return runLinkedModuleInRealm(rt, linked, stateBytes, ctxBytes, handlerID, payloadJSON, hasEvent)
	})
	if err != nil {
		return nil, mapFaultError(err)
	}
	return decodeOutcome(resVal)
}

func runLinkedModuleInRealm(
	rt *moejs.Runtime,
	linked *moejs.Module,
	stateBytes, ctxBytes []byte,
	handlerID string,
	payloadJSON json.RawMessage,
	hasEvent bool,
) (moejs.Value, error) {
	hostScript, err := compiledHostInit()
	if err != nil {
		return moejs.Undefined(), err
	}
	initFn, err := rt.RunScript(hostScript)
	if err != nil {
		return moejs.Undefined(), err
	}
	stateJS, err := rt.ParseJSON(stateBytes)
	if err != nil {
		return moejs.Undefined(), err
	}
	ctxJS, err := rt.ParseJSON(ctxBytes)
	if err != nil {
		return moejs.Undefined(), err
	}

	globalVal := engine.ObjectValue(rt.Realm().Global)
	hostVal, err := rt.CallFunction(initFn, moejs.Undefined(), globalVal, stateJS, ctxJS)
	if err != nil {
		return moejs.Undefined(), err
	}

	if err := rt.Load(linked); err != nil {
		return moejs.Undefined(), err
	}

	hook, err := resolveRenderHook(linked)
	if err != nil {
		return moejs.Undefined(), err
	}

	beginFn, _ := rt.Get(hostVal, "beginRender")
	_, _ = rt.CallFunction(beginFn, moejs.Undefined())
	treeVal, err := rt.Call(hook)
	if err != nil {
		return moejs.Undefined(), err
	}

	if hasEvent {
		if err := dispatchModuleEvent(rt, hostVal, beginFn, hook, handlerID, payloadJSON, &treeVal); err != nil {
			return moejs.Undefined(), err
		}
	}

	finishFn, _ := rt.Get(hostVal, "finish")
	return rt.CallFunction(finishFn, moejs.Undefined(), treeVal)
}

func resolveRenderHook(linked *moejs.Module) (moejs.Hook, error) {
	for _, name := range []string{"default", "App", "View", "Widget", "render"} {
		if h, err := linked.Hook(name); err == nil {
			return h, nil
		}
	}
	return moejs.Hook{}, &outputFaultError{msg: "ui module must export default a component function"}
}

func dispatchModuleEvent(
	rt *moejs.Runtime,
	hostVal, beginFn moejs.Value,
	hook moejs.Hook,
	handlerID string,
	payloadJSON json.RawMessage,
	treeVal *moejs.Value,
) error {
	invokeFn, _ := rt.Get(hostVal, "invoke")
	argJS := moejs.Undefined()
	if len(payloadJSON) > 0 {
		parsed, err := rt.ParseJSON(payloadJSON)
		if err != nil {
			return err
		}
		argJS = parsed
	}
	if _, err := rt.CallFunction(invokeFn, moejs.Undefined(), moejs.String(handlerID), argJS); err != nil {
		return err
	}
	_, _ = rt.CallFunction(beginFn, moejs.Undefined())
	nextTree, err := rt.Call(hook)
	if err != nil {
		return err
	}
	*treeVal = nextTree
	return nil
}

func decodeOutcome(resVal moejs.Value) (*Outcome, *FaultError) {
	if resVal.IsUndefined() || resVal.IsNull() {
		return nil, &FaultError{Kind: FaultOutput, Message: "Intelligent UI returned empty output"}
	}
	var raw struct {
		Tree    json.RawMessage            `json:"tree"`
		State   map[string]json.RawMessage `json:"state"`
		Actions []Action                   `json:"actions"`
	}
	if err := json.Unmarshal([]byte(resVal.String()), &raw); err != nil {
		return nil, &FaultError{Kind: FaultOutput, Message: fmt.Sprintf("Invalid sandbox payload: %v", err)}
	}
	if len(raw.Tree) == 0 || string(raw.Tree) == "null" {
		return nil, &FaultError{Kind: FaultOutput, Message: "Component returned null UI tree"}
	}
	var node Node
	if err := json.Unmarshal(raw.Tree, &node); err != nil {
		return nil, &FaultError{Kind: FaultOutput, Message: fmt.Sprintf("Invalid UI node: %v", err)}
	}
	if raw.State == nil {
		raw.State = make(map[string]json.RawMessage)
	}
	return &Outcome{Tree: node, State: raw.State, Actions: raw.Actions}, nil
}

func mapFaultError(err error) *FaultError {
	if secErr, ok := errors.AsType[*securityImportError](err); ok {
		return &FaultError{Kind: FaultSecurity, Message: secErr.Error()}
	}
	if outErr, ok := errors.AsType[*outputFaultError](err); ok {
		return &FaultError{Kind: FaultOutput, Message: outErr.msg}
	}
	if synErr, ok := errors.AsType[*moejs.SyntaxError](err); ok {
		return &FaultError{Kind: FaultSyntax, Message: synErr.Error()}
	}
	if je, ok := errors.AsType[*js.Error](err); ok {
		kind := FaultRuntime
		switch je.Kind {
		case js.ErrSyntax:
			kind = FaultSyntax
		case js.ErrTimeout, js.ErrCancelled, js.ErrStepQuota:
			kind = FaultTimeout
		case js.ErrMemoryLimit, js.ErrStackOverflow, js.ErrQuotaExceeded, js.ErrVariableQuota:
			kind = FaultMemory
		case js.ErrSecurity:
			kind = FaultSecurity
		}
		return &FaultError{Kind: kind, Message: je.Message, Line: je.Line, Column: je.Col}
	}
	return &FaultError{Kind: FaultRuntime, Message: err.Error()}
}

func (s *Session) syncImpl(ctx context.Context, source string, streaming bool, ctxInfo Context) bool {
	if source == s.source && streaming == s.streaming && (s.lastTree != nil || s.fault != nil) {
		return false
	}
	s.source = source
	s.streaming = streaming

	trimmed := strings.TrimSpace(source)
	if trimmed == "" {
		if !streaming {
			s.fault = &FaultError{Kind: FaultEmpty, Message: "Intelligent UI source is empty"}
			s.generation++
			return true
		}
		return false
	}

	if streaming {
		linked, ok := healStreamingTSXImpl(source)
		if !ok {
			return false
		}
		outcome, fault := execLinkedModule(ctx, linked, s.state, ctxInfo, "", nil, false, s.limits)
		if fault != nil {
			return false
		}
		s.activeModule = linked
		s.mergeInitialState(outcome.State)
		s.lastTree = &outcome.Tree
		s.fault = nil
		s.generation++
		return true
	}

	linked, err := compileLinkedTSXModule(trimmed)
	if err != nil {
		s.fault = mapFaultError(err)
		s.generation++
		return true
	}
	outcome, fault := execLinkedModule(ctx, linked, s.state, ctxInfo, "", nil, false, s.limits)
	if fault != nil {
		s.fault = fault
		s.generation++
		return true
	}
	s.activeModule = linked
	s.mergeInitialState(outcome.State)
	s.lastTree = &outcome.Tree
	s.lastActions = append(s.lastActions, outcome.Actions...)
	s.fault = nil
	s.generation++
	return true
}

func (s *Session) mergeInitialState(next map[string]json.RawMessage) {
	for k, v := range next {
		if !s.userKeys[k] {
			s.state[k] = v
		}
	}
}

func (s *Session) dispatchImpl(ctx context.Context, handlerID string, payloadJSON json.RawMessage, ctxInfo Context) (*Node, *FaultError) {
	if s.activeModule == nil {
		return s.lastTree, nil
	}
	prevState := maps.Clone(s.state)
	outcome, fault := execLinkedModule(ctx, s.activeModule, s.state, ctxInfo, handlerID, payloadJSON, true, s.limits)
	if fault != nil {
		if !s.streaming {
			s.fault = fault
		}
		return s.lastTree, fault
	}
	for k, v := range outcome.State {
		old, existed := prevState[k]
		if !existed || string(old) != string(v) {
			s.userKeys[k] = true
		}
	}
	s.state = outcome.State
	s.lastTree = &outcome.Tree
	s.lastActions = append(s.lastActions, outcome.Actions...)
	s.fault = nil
	s.stateRev++
	s.generation++
	return s.lastTree, nil
}

func buildHostContext(propsJSON, contextJSON string, dark, reduceMotion bool) Context {
	info := Context{
		Dark:         dark,
		ReduceMotion: reduceMotion,
		Props:        json.RawMessage("{}"),
	}
	if trimmed := strings.TrimSpace(propsJSON); trimmed != "" && json.Valid([]byte(trimmed)) {
		info.Props = json.RawMessage(trimmed)
	}
	if trimmed := strings.TrimSpace(contextJSON); trimmed != "" {
		var raw struct {
			Note  json.RawMessage `json:"note"`
			Base  json.RawMessage `json:"base"`
			Issue json.RawMessage `json:"issue"`
		}
		if err := json.Unmarshal([]byte(trimmed), &raw); err == nil {
			info.Note, info.Base, info.Issue = raw.Note, raw.Base, raw.Issue
		}
	}
	return info
}

func faultBadgeLabel(k FaultKind) string {
	switch k {
	case FaultEmpty:
		return "EmptySource"
	case FaultSyntax:
		return "SyntaxError"
	case FaultTimeout:
		return "Timeout"
	case FaultMemory:
		return "OutOfMemory"
	case FaultSecurity:
		return "SecurityError"
	case FaultOutput:
		return "InvalidOutput"
	default:
		return "RuntimeError"
	}
}

func formatFaultError(f *FaultError) string {
	if f == nil {
		return ""
	}
	if loc := formatFaultLocation(f); loc != "" {
		return fmt.Sprintf("%s (%s): %s", faultBadgeLabel(f.Kind), loc, f.Message)
	}
	return fmt.Sprintf("%s: %s", faultBadgeLabel(f.Kind), f.Message)
}

func formatFaultLocation(f *FaultError) string {
	if f == nil || f.Line <= 0 {
		return ""
	}
	if f.Column > 0 {
		return fmt.Sprintf("line %d, col %d", f.Line, f.Column)
	}
	return fmt.Sprintf("line %d", f.Line)
}

func resolveTextSizePt(s TextSize) float32 {
	switch s {
	case TextXS:
		return 11.0
	case TextSM:
		return 12.5
	case TextLG:
		return 16.0
	case TextXL:
		return 20.0
	default:
		return 13.5
	}
}

func decodeNodeString(n Node) string {
	if n.Text != "" && len(n.Value) == 0 {
		return n.Text
	}
	if len(n.Value) == 0 || string(n.Value) == "null" {
		return n.Text
	}
	var s string
	if err := json.Unmarshal(n.Value, &s); err == nil {
		return s
	}
	var num float64
	if err := json.Unmarshal(n.Value, &num); err == nil {
		return strconv.FormatFloat(num, 'f', -1, 64)
	}
	var b bool
	if err := json.Unmarshal(n.Value, &b); err == nil {
		return strconv.FormatBool(b)
	}
	return string(n.Value)
}

func decodeNodeFloat64(n Node) float64 {
	if len(n.Value) == 0 {
		return 0
	}
	var num float64
	if err := json.Unmarshal(n.Value, &num); err == nil && !math.IsNaN(num) && !math.IsInf(num, 0) {
		return num
	}
	var s string
	if err := json.Unmarshal(n.Value, &s); err == nil {
		if parsed, perr := strconv.ParseFloat(strings.TrimSpace(s), 64); perr == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) {
			return parsed
		}
	}
	return 0
}

func newSessionFromState(initial map[string]json.RawMessage) *Session {
	st := make(map[string]json.RawMessage, len(initial))
	userKeys := make(map[string]bool, len(initial))
	for k, v := range initial {
		st[k], userKeys[k] = v, true
	}
	return &Session{state: st, userKeys: userKeys, limits: DefaultLimits()}
}

func (s *Session) encodeStateJSON() string {
	if len(s.state) == 0 {
		return "{}"
	}
	b, err := json.Marshal(s.state)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (s *Session) resetSessionState() {
	s.state = make(map[string]json.RawMessage)
	s.userKeys = make(map[string]bool)
	s.fault, s.lastTree, s.lastActions, s.source = nil, nil, nil, ""
	s.stateRev++
	s.generation++
}

func (s *Session) drainSessionActions() []Action {
	out := s.lastActions
	s.lastActions = nil
	return out
}

func transpileTSXSource(src string) (string, bool) {
	tr := &tsxTranspiler{src: src, n: len(src)}
	return tr.scanCode(0, false), tr.usedJSX
}

func formatCollabKey(stateKey string) string {
	trimmed := strings.TrimSpace(stateKey)
	if strings.HasPrefix(trimmed, "widget:") {
		return trimmed
	}
	return "widget:" + trimmed
}
