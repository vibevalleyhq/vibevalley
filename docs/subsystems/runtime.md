# 执行层与运行机器

执行层（Execution Plane）将编码引擎的运行位置从控制面解耦：每台机器实现 `Machine` 并注册到无锁 `MachineRegistry`，支持零开销本机执行（`LocalMachine`）、受认证出站 WebSocket 远程宿主机（`RemoteMachine` / `vibevalley machine up`）与一次性容器沙箱（`SandboxMachine`）。整体分层见[架构](docs/architecture.md)。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Machine`/`LocalMachine`/`MachineRegistry`/`RuntimeRef`、`MachineManager`、`/api/v1/machine/ws`、`vibevalley machine up`（探活/续传/本地 `/mcp` 代理/worktree）与 `SandboxProvider` | 引擎协议（[帮工](docs/subsystems/session.md)）、工单派活（[工单](docs/subsystems/issue.md)）、档案预设（[档案和农机](docs/subsystems/agent.md)）、客户端外壳（[客户端](docs/subsystems/app.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/protocol/src/contract/machine.rs`、`crates/machine/src/{lib.rs,remote.rs}`、`crates/execution/src/machine/mod.rs` | `LOCAL_MACHINE_ID`（`"local"`）、`MachineWireFrame`、`machine.list`；`Machine`/`ArcSwap` `MachineRegistry`/`RuntimeRef` 与 `oar::SessionOptions::remote_dispatch`；`MachineManager`（投影 `Fact::Machine*`、唤醒探活、附件拉取） |
| `crates/server/src/gateway/http/machine_ws.rs`、`crates/cli/src/{domains/infra/machine.rs,machine_agent/}`、`apps/mac/ui/features/runtime/RuntimesPage.tsx` | `/api/v1/machine/ws`（`SCOPE_REMOTE_MACHINE` + `/mcp` 隧道）；`vibevalley machine list|up`、`machine-auth.json`（`0o600`）、续传环、本地 Axum `/mcp` 代理（[mcp_proxy.rs](crates/cli/src/machine_agent/mcp_proxy.rs)）、worktree 与工作台机器条 |

## 模型和不变量

- **本机零开销 + 严格作用域安全墙**：启动自动注册 `LocalMachine`（`"local"`），无远程机器时进程内直解 `oar::Registry`。`/api/v1/machine/ws` 永不回落 `LocalOwner`，无/吊销令牌返 `401`，非 `SCOPE_REMOTE_MACHINE`（`"remote:runtime"`）返 `403`，进门一次解码 `MachineWireFrame`；非临时令牌 `0o600` 落盘 `machine-auth.json`（`--ephemeral` 不落盘且退出清 worktree），内存中以 `Secret` 脱敏。
- **断线续传、`/mcp` 隧道与容器沙箱**：远端按单调 `seq` 缓冲事件，重连经 `MachineSessionAttach(afterSeq)` 补放，休眠唤醒发 `MachinePing` 探活；仅在 `127.0.0.1:0` 起 `LocalMcpProxy` 隧道回传 `/mcp`，附件按 `MachineAttachmentFetch` 拉取。`SandboxMachine::launch`（`sandbox` feature，Docker / Apple Containers）以环境变量传一次性令牌并经 `TeardownGate` RAII 销毁。配对上线后用户在 [AgentConfig.tsx](apps/mac/ui/features/agent/AgentConfig.tsx) 或 [NewIssue.tsx](apps/mac/ui/features/issue/views/NewIssue.tsx) 选 `machineId` 派活。
- **验证**：`cargo test -p vibevalley-machine -p vibevalley-server -p vibevalley-cli`（[machine_agent.rs](crates/cli/tests/machine_agent.rs)）与 `just check --only mac`（[RuntimesPage.test.tsx](apps/mac/ui/features/runtime/RuntimesPage.test.tsx)）。
