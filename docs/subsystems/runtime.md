# 执行层与运行机器

执行层（Execution Plane）将编码引擎的运行位置从控制面解耦：每台机器实现 `Machine` 并注册到无锁 `MachineRegistry`，支持零开销本机执行（`LocalMachine`）、受认证出站 WS 远程宿主机（`RemoteMachine` / `vibevalley machine up`）与一次性容器沙箱（`SandboxMachine`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Machine`/`MachineRegistry`、`MachineManager`、`/api/v1/machine/ws`、`vibevalley machine up`（探活/续传/本地 `/mcp` 代理）与 `SandboxProvider` | 引擎协议（[帮工](docs/subsystems/session.md)）、工单派活（[工单](docs/subsystems/issue.md)）、档案预设（[档案和农机](docs/subsystems/agent.md)） |

## 在哪

`crates/agent/machine/src/`（`Machine` 与无锁 `MachineRegistry`）、`crates/agent/runtime/src/machine/mod.rs`（`MachineManager`）、`crates/server/src/gateway/http/machine_ws.rs`（WS 门）、`crates/cli/src/machine_agent/`（`vibevalley machine up` 与 `LocalMcpProxy`）。

## 机器拓扑

```mermaid
flowchart LR
  Session["SessionEngine"] --> Reg["MachineRegistry (ArcSwap)"]
  Reg -->|"id = local"| Local["LocalMachine (in-process oar)"]
  Reg -->|"outbound WS (SCOPE_REMOTE_MACHINE)"| Remote["RemoteMachine (vibevalley machine up + LocalMcpProxy)"]
  Reg -->|"sandbox feature + TeardownGate"| Box["SandboxMachine (Docker / Apple Containers)"]
```

## 模型和不变量

- **本机零开销 + 严格作用域墙**：启动自动注册 `LocalMachine`（`"local"`）；`/api/v1/machine/ws` 永不回落 `LocalOwner`，无/吊销令牌返 `401`，非 `SCOPE_REMOTE_MACHINE` 返 `403`；非临时令牌 `0o600` 落盘 `machine-auth.json`（`--ephemeral` 不落盘且退出清 worktree）。
- **断线续传与 `/mcp` 隧道**：远端按单调 `seq` 缓冲事件，重连经 `afterSeq` 补放，唤醒发 `MachinePing` 探活；仅在 `127.0.0.1:0` 启 `LocalMcpProxy` 隧道回传 `/mcp`；`SandboxMachine` 传一次性令牌并经 `TeardownGate` RAII 销毁。

## 为什么这样

- **出站 WS + `ArcSwap` 注册表**：远端节点无需公网入站端口，热路径零锁查机器。

## 怎么验证

- `cargo test -p vibevalley-machine -p vibevalley-cli --test machine_agent`、`just check --only mac`。
