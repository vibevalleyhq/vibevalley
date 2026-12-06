# v

Domain-agnostic full-stack native & AI application framework in Rust (`v-*` crates). Zero VibeValley product dependencies, zero ORM entities, reusable standalone across projects.

Architecture, invariants, and design rationale live in [docs/subsystems/kit.md](docs/subsystems/kit.md).

## Crates

| Crate | Path | Responsibility |
|---|---|---|
| `v-geom` | `v/geom` | Minimal 2D Euclidean geometry primitives (`Point2`, `Vec2`, `Rect2`, rotation, bounding boxes; `serde`-only, zero `v-core`) |
| `v-audio` | `v/audio` | Zero-dependency pure-Rust PCM16 WAV header and audio encoding primitives |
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
| `v-component` | `v/component` | Domain-agnostic GPUI/`nsh` rich UI component library: code blocks, Mermaid diagrams, interactive charts, JSON Canvas, SVG stages, math formulas, virtualized data grids, timelines, trajectories, and icons |
| `v-whiteboard` | `v/whiteboard` | Domain-agnostic collaborative infinite whiteboard IR (`default-features = false` zero-UI), wire codec, interaction engine, SVG/JSON Canvas export, and GPUI/`nsh` + `v-gfx` painter |
| `v-gfx` | `v/gfx` | 2D vector sparse-strip Metal rasterizer (`v_gfx::raster`), Dolly 2D keyframe/spring camera evaluator & SVG renderer (`v_gfx::motion::dolly`), rough hand-drawn geometry (`v_gfx::motion::marks`) |
| `v-diorama` | `v/diorama` | `wgpu`/Metal 3D papercraft scene renderer, PBR/shadow passes, tilt-shift camera, and procedural foley audio synthesizer |

## Verification

```bash
cargo test -p v-geom -p v-audio -p v-cache -p v-core -p v-net -p v-db -p v-vfs -p v-term -p v-oar -p v-agent -p v-shiki -p v-pele -p v-chart -p v-canvas -p v-genui -p v-markdown -p v-component -p v-whiteboard -p v-gfx -p v-diorama
just rust-loom v-core
just rust-loom v-oar
```
