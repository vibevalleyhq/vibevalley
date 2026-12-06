# v

Domain-agnostic full-stack native & AI application framework in Rust (`v-*` crates). Zero VibeValley product dependencies, zero ORM entities, reusable standalone across projects.

Architecture, invariants, and design rationale live in [docs/subsystems/kit.md](docs/subsystems/kit.md).

## Crates

| Crate | Path | Responsibility |
|---|---|---|
| `v-geom` | `v/geom` | Minimal 2D Euclidean geometry primitives (`Point2`, `Vec2`, `Rect2`, rotation, bounding boxes; `serde`-only, zero `v-core`) |
| `v-audio` | `v/audio` | Zero-dependency pure-Rust PCM16 WAV encoding & full WebAudio-grade DSP engine (`v_audio::dsp`: graph, oscillator, biquad, convolver, compressor, FFT, panner, stem mixing, loudness/limiter) |
| `v-cache` | `v/cache` | Pure-sync bounded `LruCache`, `ShardedLruCache`, and `ByteWeightedLruCache` (`define_byte_cache!`, SHA-256 digests; zero `v-core`/Tokio) |
| `v-core` | `v/core` | Application lifecycle, events, broadcast, queues, schedules, clock-aware/async caches, concurrency (`loom`), `fs`, `git`, `process`, local/memory storage, virtual `Clock` |
| `v-net` | `v/net` | HTTP client (`reqwest` + SSE), `axum` web facade & `TestServer`, WebSockets (`tokio-tungstenite`), gateway RPC/`FeedHub`/bridge/remote pairing, S3 SigV4 storage |
| `v-db` | `v/db` | SQLite WAL split pools & optional `postgres` pool, `QuerySpec`/`SqlQueryBuilder`, CAS transactions (`TxContext`, `PostCommitHooks`), `SqlOutbox`, `SeqAllocator`, schema verifier |
| `v-vfs` | `v/vfs` | `.gitignore`-aware directory walker, parallel `grep-*` content search, `nucleo` fuzzy file index, debounced filesystem watcher, multi-language LOC counter |
| `v-term` | `v/term` | PTY process lifecycle, `alacritty_terminal` VT state machine & grid, shell OSC hooks, terminal file/line/URL link detection |
| `v-oar` | `v/oar` | External coding agent runtime drivers (Claude Code, Codex, ACP, scripted) and pure MCP protocol stack (`v_oar::mcp`: JSON-RPC, SEP-2575, SEP-2243, SEP-2640 Skills) |
| `v-agent` | `v/agent` | Built-in agent framework building blocks: streaming LLM providers, standard workspace/web tools, extensions (`subagent`, `codemode`, `todo`, `budget`), compaction, durable store, offline evals |
| `v-shiki` | `v/shiki` | Pure-Rust TextMate grammar & Shiki syntax highlighting engine with embedded Oniguruma regex scanner (`v_shiki::onig`) |
| `v-pele` | `v/pele` | Pure-Rust Mermaid diagram parser, compound layout engine, streaming prefix repairer, and `resvg`-safe SVG renderer |
| `v-chart` | `v/chart` | Pure-Rust ECharts-grade interactive chart engine: JSONC specs, validation, scales, layout, hit-maps, and `resvg`-safe SVG rendering |
| `v-canvas` | `v/canvas` | Pure-Rust JSON Canvas 1.0 codec, validator, layout geometry, and `resvg`-safe SVG renderer |
| `v-genui` | `v/genui` | Pure-Rust declarative JSONL GenUI runtime, expression evaluator, reactive dependency graph, and validation engine |
| `v-markdown` | `v/markdown` | Pure-Rust `O(n)` streaming Markdown boundary scanner, adaptive burst pacer, partial-JSON repairer, inline span parser, and prefix-image segmenter |
| `v-component` | `v/component` | Domain-agnostic GPUI/`nsh` rich UI component library: code blocks, Mermaid diagrams, interactive charts, JSON Canvas, Dolly motion stages (`VvMotionStage`), SVG stages, math formulas, virtualized data grids, timelines, trajectories, and icons |
| `v-whiteboard` | `v/whiteboard` | Domain-agnostic collaborative infinite whiteboard IR (`default-features = false` zero-UI), wire codec, interaction engine, SVG/JSON Canvas export, and GPUI/`nsh` + `v-gfx` painter |
| `v-gfx` | `v/gfx` | Unified 2D/3D vector graphics engine: sparse-strip Metal rasterizer & post/MSL stdlib (`v_gfx::raster`), hand-drawn marks & rough/cel/hatch/wob (`v_gfx::marks`), CSS/SVG style parser (`v_gfx::style`), 3D scene graph & outlines (`v_gfx::geo3d`) |
| `v-dolly` | `v/dolly` | Unified pure-Rust Dolly motion engine: clock/easing/tracks/diff (`core`), Taffy 2D scene graph & display lists (`scene`), video decode broker (`video`), sandboxed QuickJS-JIT evaluator (`runtime`), deterministic poster SVG renderer (`poster`) |
| `v-pixel` | `v/pixel` | Zero-dependency pure-Rust 2:1 isometric deferred-2D pixel-art engine: multi-channel G-buffer (`PixelBuf`), contact-AO & directional cast-shadow baking, prism/roof rasterizers, live Bayer-dithered sky/clouds, wind field, `FxSystem` (particles/emotes/ripples/camera trauma), `WeatherKind` (Clear/Blossom/Rain), and allocation-free lighting/bloom/ACES upscaler |
| `v-diorama` | `v/diorama` | Jiangnan courtyard world simulation, nav/camera, Papertrails animal sprites & procedural foley audio synthesizer built on `v-pixel` and `v-audio` |

## Verification

```bash
cargo test -p v-geom -p v-audio -p v-cache -p v-core -p v-net -p v-db -p v-vfs -p v-term -p v-oar -p v-agent -p v-shiki -p v-pele -p v-chart -p v-canvas -p v-genui -p v-markdown -p v-component -p v-whiteboard -p v-gfx -p v-dolly -p v-pixel -p v-diorama
just rust-loom v-core
just rust-loom v-oar
```
