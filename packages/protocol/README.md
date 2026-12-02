# @vibevalley/protocol

The contracts between the server and the views (the shapes on the wire, their Schemas, the endpoints, the subscriptions,
and how both apps resolve media sources), and between the page and the program around it (the host). The shapes and the
endpoint table are Rust's: `crates/protocol/src/contract/` is the source, and `src/<concept>/shapes.gen.ts`
and `src/endpoints.gen.ts` are written from it (`just gen-protocol`; `cargo test` fails when they are stale). The zod
Types, Schemas, the endpoint table and the client's methods are generated here from `crates/protocol`; the rules, the call runtime and the remote transport are hand-written. No files, no network.

| Entry | What |
|---|---|
| `@vibevalley/protocol` | `src/<concept>/` (generated `shapes.gen.ts`, plus `shapes.ts` where hand-written helpers/constants live), gathered by `src/shapes.ts`, and `src/client.ts` (`VibeValleyApi`: the call runtime, extending the method tree generated into `src/client.gen.ts`) |
| `@vibevalley/protocol/schema` | a Schema for every contract type, generated from Rust into `src/schema.gen.ts`, each `satisfies Codec<T.X>` (`z.ZodType<T.X, Wire<T.X>>` in `src/codec.ts`, the wire side without the ids' brands): it fails to compile when the two differ; `src/schemaHelpers.ts` holds the few pieces that are not a shape |
| `@vibevalley/protocol/api` | `endpoints` (method, path, parameters, request and answer Schemas, who may call), `Handlers`, `subscriptions` and `SubscriptionName` (SSE channels, reports, notes, sessions), generated from the served table into `src/endpoints.gen.ts`; `BizCode`, `BIZ_CODE_META`, `ApiError`, `ApiErrorEnvelope`, `ApiVoidEnvelope`, `apiSuccessEnvelope`, `Endpoint` and `input` from `src/endpoint.ts` |
| `@vibevalley/protocol/host` | `Host`: what the page may ask of the native macOS shell around it (below), with the Schemas of what crosses (`UpdateState`, `CommandLineState`, `ThemeChoice`) |
| `@vibevalley/protocol/ui` | shared client UI helpers used by both desktop and mobile (`media.ts` URI resolution, motion durations, color tinting, icon color lookup). Values that must agree across desktop, phone, CLI and agents are not written here: they arrive as contract fields (`Issue.assignedAgent`, `Issue.sessions`, `SessionView.issue`/`channel`/`repo`/`orchestrator`/`freeUser`), generated helpers (`isClosedIssueStatus`, `ISSUE_STAGE_WANTS_USER`) or `vibevalley/rich` bindings |


## The host

A capability a host lacks is absent, and the page draws by that, never by asking which host it is in. The page finds its
host in `apps/mac/ui/infra/host.ts` (`currentHost()`): inside the native app each member is a `host.<name>` call
over the bridge, answered by the shell (`apps/mac/src/shell/host_bridge/mod.rs`, `host_call`; `host.info` lists what it answers);
headless tests and stories get a host with a name and nothing else ([the client](docs/subsystems/app.md#宿主)).

```bash
vp run test     # vitest: the rules, the Schemas and the endpoint table against the generated ones (types: vp check at the root)
```
