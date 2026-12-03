# Upstream `nsh` (0.7.1) Memory & Allocation Issues

Tracked by VibeValley issue `#242`. VibeValley works around these in-repo, but the root causes live in the upstream `nsh` crate (`0.7.1`). Each section is formatted for direct submission to the upstream `nsh` repository.

## 1. JS NodeView Reference Cycle Prevents `RichEditor` Drop

- **Symptom**: Mounting and unmounting a `<RichEditor>` that registers `addNodeView` leaks the editor session. `nsh_core` node tables and layout trees grow on every mount/unmount cycle.
- **Minimal Repro**: Mount a `<RichEditor>` with one `addNodeView` registration, unmount it, and repeat 20 times while sampling `footprint` (`MALLOC_SMALL` + `MALLOC_LARGE`).
- **Root Cause**: In upstream crate `nsh-base` (`rich_editor::js::node_views`), `Shared` holds strong references to `session: EditorSession` and `editor: Instance<RichEditorSession>`, while the editor session retains the node view registry.
- **Suggested Upstream Fix**: Downgrade the back-reference inside `Shared` to `Weak<...>` (or explicitly clear node views inside `RichEditorSession::dispose()` on unmount).

## 2. Thread-Local `HOOKS` / `EVENT_HOOKS` Retain Component Closures

- **Symptom**: Registering plugin or event callbacks on `RichEditor` leaks the JS component scope after unmount if the closure captures component signals or refs.
- **Minimal Repro**: Mount a `<RichEditor>` with plugin/event hooks that capture a large `Uint8Array`, unmount it, trigger GC, and observe retained heap growth.
- **Root Cause**: Upstream crate `nsh-base` (`rich_editor::js::plugins::HOOKS` and `rich_editor::js::EVENT_HOOKS`) stores strong JS callback handles in thread-local tables without automatic cleanup when the editor unmounts.
- **VibeValley Workaround**: `apps/mac/ui/features/note/doc/editorCallbacks.ts` indirection table clears forwarded references on component cleanup.
- **Suggested Upstream Fix**: Scope `HOOKS` and `EVENT_HOOKS` to the editor instance lifetime and release their handles during editor teardown.

## 3. `canvas` Text Drawing Clones Full Font Data (~78 MB for PingFang)

- **Symptom**: Drawing CJK text on `<Canvas>` spikes resident memory by ~78 MB per uncached font lookup on macOS.
- **Minimal Repro**: Render a `<Canvas>` drawing a CJK string using the system PingFang font and inspect `footprint` before and after paint.
- **Root Cause**: Upstream crate `nsh-platform-gpui` (`canvas::find_font_file`) wraps `fontdb` font bytes with `Arc::from(data)`, copying the entire TTC/OTF buffer instead of sharing a memory-mapped or cached `Arc<[u8]>`.
- **Suggested Upstream Fix**: Cache loaded font faces by `fontdb::ID` (or share the `fontdb` backing slice via `Arc` / mmap) so repeated canvas paints never duplicate font buffers.

## 4. Per-Editor `Regex::new` Recompilation in Extensions Kit

- **Symptom**: Mounting many inline editors (such as a multi-block document) spends significant CPU and heap compiling identical paste-rule regexes once per editor instance.
- **Minimal Repro**: Mount 50 `<RichEditor>` instances sequentially and profile allocations inside `create_rich_editor`.
- **Root Cause**: Upstream crate `nsh-base` (`rich_editor::extensions::kit::mark_paste_rules` and sibling helpers) calls `Regex::new(...)` on every `create_rich_editor` invocation.
- **Suggested Upstream Fix**: Compile static paste-rule regexes once via `std::sync::LazyLock<Regex>` and clone or borrow the compiled automata across editor instances.
