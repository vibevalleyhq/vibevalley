# 执行层与运行机器

执行层（Execution Plane）将编码引擎的运行位置从控制面解耦：每台机器实现 `Machine` 并注册到无锁 `MachineRegistry`，支持零开销本机执行（`LocalMachine`）、受认证出站 WS 远程宿主机（`RemoteMachine` / `vibevalley-cli machine up`）与一次性容器沙箱（`SandboxMachine`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Machine`/`MachineRegistry`、`/api/v1/machine/ws`、`vibevalley-cli machine up`（探活/续传/本地 `/mcp` 代理）与容器沙箱 | 引擎协议（[帮工](session.md)）、工单派活（[工单](issue.md)）、档案预设（[档案和农机](agent.md)） |

## 在哪

`internal/agent/machine/service.go`（`Machine` 与 `MachineRegistry`）、`internal/server/gateway/http.go`（WS 门）、`internal/cli/`（`vibevalley-cli machine up` 与本地 `/mcp` 代理）。

## 机器拓扑

```mermaid
flowchart LR
  Session["SessionEngine"] --> Reg["MachineRegistry (atomic)"]
  Reg -->|"id = local"| Local["LocalMachine (in-process kit/oar)"]
  Reg -->|"outbound WS (SCOPE_REMOTE_MACHINE)"| Remote["RemoteMachine (vibevalley-cli machine up + LocalMcpProxy)"]
  Reg -->|"sandbox + Teardown"| Box["SandboxMachine (Docker / Apple Containers)"]
```

## 模型和不变量

- **本机零开销 + 严格作用域墙**：启动自动注册 `LocalMachine`（`"local"`）；`/api/v1/machine/ws` 永不回落本机权限，无/吊销令牌返 `401`，非 `SCOPE_REMOTE_MACHINE` 返 `403`；非临时令牌 `0o600` 落盘 `machine-auth.json`（`--ephemeral` 不落盘且退出清 worktree）。
- **断线续传与 `/mcp` 隧道**：远端按单调 `seq` 缓冲事件，重连经 `afterSeq` 补放，唤醒发探活帧；仅在 `127.0.0.1:0` 启本地代理隧道回传 `/mcp`；`SandboxMachine` 传一次性令牌并在退出时自动销毁。

## 为什么这样

- **出站 WS + 原子注册表**：远端节点无需公网入站端口，热路径无锁查机器。

## 怎么验证

- `go test ./internal/agent/machine/... ./internal/cli/...`
