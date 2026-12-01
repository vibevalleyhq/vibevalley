# vibevalley-execution

VibeValley's L1 execution domain crate:

- `profile`: Agent profiles, skills, presets, templates, and runtime fleet probing.
- `memory`: Agent memory recall, BM25/gse tokenization, and structured memory persistence via `MemoryHost`.
- `machine`: Local and remote/sandbox execution machine registry and WebSocket lifecycle via `MachineHost`.
- `runtime`: Session runtime, workspaces, trajectories, mailboxes, and MCP host configuration via `RuntimeHost` and `WorkspaceRepoResolver`.

Zero `SeaORM`, `&Tx`, `Context`, or sibling L1 domain crate dependencies.
