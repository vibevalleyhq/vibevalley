---
name: mygo-maintenance
description: Maintain Go applications using github.com/egoist/mygo, including UI changes, crash fixes, and dependency upgrades. Apply MyGo-specific signal, lifetime, threading, and testing practices.
---

# MyGo app maintenance

Check the pinned MyGo version before changing APIs: locate its source with `go list -m -f '{{.Dir}}' github.com/egoist/mygo` and read `ui/doc.go`. Read `docs/ui/migration.md` only for major upgrades (or minor bumps on `0.x`). Confirm API availability against the pinned source.

## Views, signals, and identity

- A view (`func()`) and component function run once when elements are created. Elements attach to the current parent (`Children`, `Show`, `For`, `Dynamic`). Creating elements in handlers, goroutines, `init`, or package vars panics; update a signal and let `Show`/`For`/`Dynamic` create them.
- Store state in `ui.NewSignal` (comparable), `ui.NewSignalFunc(v, equal)` (slices/maps/structs; always `Set` a copy, never mutate in place), and `ui.NewMemo` (derived values). Keep local state in the component and shared state on the model.
- Reading a signal in a component body outside a binding reads once and never updates. Pass the signal, memo, or closure to reactive props (`ui.Text(title)`, `ui.Textf`, `.Style(s.Width(w))`, `.Style(s.Dynamic(...))`, `.Disabled(...)`), or read inside `Show`, `For`, `Dynamic`, `ui.Effect`, or `ui.Watch`. Use `Peek` only for intentional one-shot reads (e.g. inside handlers).
- Use `ui.Show`, `ui.For`, and `ui.Dynamic` (keep `Dynamic` scopes small) for changing structure. Key `For` by stable item ID (never constant or pointer); put mutable row fields in per-row signals. Use `ui.List`, `ui.Table`, `ui.Tree`, or `ui.GridView` for long collections.
- Keep `ui.Element` refs (`.Ref(&el)`) for `Focus`, `Bounds`, or `Repaint`; check `Valid()` once elements may be unmounted.
- Obtain window services via `c := ui.Current()` inside a view, handler, effect, or timer—never in a goroutine or `init`.

## Input and actions

- Handlers (`OnClick`, `OnSubmit`, `OnKey`, `OnHover`, `OnFocus`, `OnPointer`, `ui.Shortcut`) run on the main thread between frames and batch signal updates.
- Input widgets (`ui.TextInput`, `ui.Checkbox`, `ui.Slider`) bind directly to signals; react with bindings, memos, `ui.Effect`, or `ui.Watch`.
- Express interactive styling via state attributes (`s.Hover`, `s.Pressed`, `s.Focused`, `s.Disabled`, `s.Checked`, `s.GroupHover`) rather than reactive rebuilds.

## State, work, and rendering

- Write signals in handlers, never inside bindings/memos (causes loops/glitches). Use `ui.NewMemo` for derived values, `ui.Effect` for side effects, `ui.OnCleanup` to cancel work on unmount, and `ui.Untrack` for non-reactive reads.
- Keep slow I/O and heavy compute off the main thread. Capture `c := ui.Current()` before spawning a goroutine and update signals via `c.Post(func() { ... })` (or `Window.Update` / `Shell.WakeFromBackground()`); never mutate signals from a goroutine. Cancel obsolete jobs in `ui.OnCleanup`.
- `Draw` callbacks only paint and track no signals: read with `Peek` and trigger `el.Repaint()` from an `Effect`/`Watch`.
- Style with `style` (`s`): `.Style(s.Padding(8), s.Gap(4))`, reusable `s.Of(...)` bundles, and `s.Palette` theme tokens. Zero means zero (`s.Width(0)`).

## Verification

- Reproduce UI bugs with `ui.NewTester`: simulate clicks/keys/shortcuts, advance virtual time with `Advance` (never `time.Sleep`), test mount/unmount cycles, and assert `tt.Untracked()` and `tt.StaticEffects()` are empty.
- Run targeted tests plus `make mygo-vet`, `make i18n-check`, and `CGO_ENABLED=0 go test ./...` (and `CGO_ENABLED=1 go test -race` when touching shared state).
- For upgrades, preview with `mygo migrate-ui .`, apply with `-write`, resolve `// TODO(mygo 1.0)` markers, and rerun `make mygo-vet` and UI tests.
