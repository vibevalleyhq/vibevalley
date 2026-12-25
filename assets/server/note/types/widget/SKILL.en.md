---
name: widget
description: Unified pure-Go `moejs` TypeScript/TSX Intelligent UI & interactive blocks (ChatUI ```` ```ui ```` and Note `BlockWidget`) compiled, auto-closed, and evaluated via `pkg/genui` (`"vv:ui"`).
tags: [note, widget, genui, moejs, tsx]
---

# widget: Unified `pkg/genui` TypeScript/TSX Intelligent UI

All interactive applets, charts, calculators, and mini-apps across VibeValley (ChatUI ```` ```ui ```` fences, Notes `BlockWidget`, Issues, and Channels) converge on `pkg/genui` (`moejs.CompileTS` + `"vv:ui"` virtual ES module) and `gui/components/rich.Render` native MyGo GPU widgets (zero WebView).

## Four Sandbox Guardrails

1. **Isolated Realm & 16 MiB OOM Cap**: Every evaluation and event runs in an isolated `pkg/js` (`moejs`) realm capped at `16 MiB` RAM and `256` call-stack frames.
2. **25 ms Preemptive Watchdog**: Default execution budget is `<= 25 ms` per render or event handler (`<= 500 ms` in `TaskLimits`).
3. **Zero Ambient Authority**: `fs`, `fetch`, `process`, `WebSocket`, `require`, `window`, and `document` are stripped; `moejs.Link` resolves only `"vv:ui"`.
4. **Papertrails Fault Boundary**: Syntax, security, runtime, timeout, or OOM faults render a diagnostic card with "Reset State" and "Ask Agent to Fix".

## Entry Contract

Write modern TypeScript/TSX exporting a default component function (`export default function ...`):

- **Hooks**: `useState<T>(initial)`, `useMemo<T>(fn, deps)`, `useTheme()`, `useProps<T>()`, `useContext()`.
- **Components**: `Card`, `Row`, `Col`, `Grid`, `Tabs`, `Tab`, `Metric`, `Badge`, `Chart` (with GPU hover crosshairs and `onSelect={(hit) => ...}`), `Segmented`, `Select`, `Slider`, `Switch`, `Diff`, `Button`, `Input`, `Table`, `Progress`, `Callout`, `Text`, `Divider`, `Code`, `Diagram`, `Markdown`, `Canvas2D`, `Svg`.
- **Host Actions (`actions`)**: `copy(text)`, `navigate(path)`, `suggest(payload)`, `askAgentFix(reason)`, `resetState()`, `emit(name, payload)`.

See `references/vv-widget.d.ts` for full `"vv:ui"` TypeScript signatures.
