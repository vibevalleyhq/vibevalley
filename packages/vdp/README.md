# @vibevalley/vdp

Node/TypeScript toolkit for VibeValley DevTools Protocol (VDP 2.0):

- WebSocket JSON-RPC client, isolated sandbox launcher, and UI source-digest incremental bundler.
- Full-tree `UI.dumpLayout` flattening, geometric diffing, and non-wrapping inline layout stability assertions.
- Frame recorder with optional `ffmpeg` H.264 `.mp4` export and HTML contact-sheet / playback gallery renderer.
- Scenario DSL and deterministic Agent `Play` helpers for Block Doc and Canvas co-editing verification.
- Optional memory probe on the scenario context (`VdpMemoryProbe`): per-scenario end footprint, leak records and a per-step memory trace in the manifest. The probe is passed in by `scripts/vdp`; this package starts no measuring process.
