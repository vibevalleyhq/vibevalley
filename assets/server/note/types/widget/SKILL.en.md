---
name: widget
description: Sandboxed QuickJS interactive blocks and cross-carrier mini-apps (`BlockKind::Widget` and ```` ```widget ```` fences) with declarative `vv.ui`, Loro CRDT `vv.state`, read-only `vv.context`, and explicit `vv.action`.
tags: [note, widget, quickjs, miniapp]
---

# widget: Sandboxed QuickJS Interactive Mini-Apps

`widget` powers interactive calculators, diagnostics, dashboards, and mini-apps across Notes (`BlockKind::Widget`), Issues, and Channels (```` ```widget ```` fenced code blocks), compiled natively in `vibevalley-rich` (`VvWidget`) with zero `WKWebView`.

## Four Sandbox Guardrails

1. **Isolated Realm & 16 MiB OOM Cap**: Every evaluation/event runs in a fresh `rquickjs::Runtime` + `Context` capped at `16 MiB` heap and `256 KiB` call stack.
2. **25 ms Interrupt Watchdog**: Default execution budget is `<= 25 ms` per `render(state, ctx)` or UI handler (`<= 500 ms` opt-in `taskMode`), immediately aborting infinite loops or backtracking.
3. **Zero Ambient Authority**: No `fs`, `fetch`, `process`, `require`, `window`, `document`, or module loader; only the frozen `vv.{ui,state,context,action}` SDK is injected.
4. **Widget Fault Boundary**: Syntax, runtime, timeout, or OOM faults render a warm Papertrails diagnostic fault card with "Reset State" and "Ask Agent to Fix" actions.

## Entry Contract

Export `render(state, ctx)` returning a declarative `vv.ui.*` node tree:

- **`vv.ui`**: `Row`, `Col`, `Grid`, `Card`, `Tabs`, `Button`, `Slider`, `Switch`, `Select`, `Input`, `Table`, `Canvas2D`, `Svg`, `Markdown`, `Chart`, `Diagram`, `Code`, `Metric`, `Badge`, `Text`, `Divider`, `Progress`.
- **`vv.state`**: `get(key, fallback)`, `set(key, val)`, `update(key, fn)`, `delete(key)` synced with `CollabDoc` `"entries"` (`widget:<state_key>`).
- **`vv.context`**: read-only `theme` (`dark`, `reduceMotion`, `tokens`), `note`, `base`, `issue`, `props`.
- **`vv.action`**: `copy(text)`, `navigate(path)`, `suggest(payload)`, `askAgentFix(reason)`, `resetState()`, `emit(name, payload)`.

See `references/vv-widget.d.ts` for full TypeScript signatures.
