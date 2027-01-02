# 插件与两工具渐进网关（`plugin`）

`pkg/agent/plugin` 与 `internal/server/mcp_gateway.go` 提供两工具网关（`vv_list_tools` + `vv_call_tool`）与纯 Go `moejs`（`CGO_ENABLED=0`）插件沙箱。内置 Vivian 与 `/mcp` 外部环境（Claude Code、Codex、Pi、Antigravity）共用域能力、浏览器/桌面驱动与热重载插件，不击穿 Prompt Cache。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 两工具发现、会话 Schema 披露门禁、批量检视、必填预检、32 KB 截断与 Teach-via-Error | 直出原语 `read`/`edit`/`write`/`bash` 与六阶段循环（[Vivian](vivian.md)） |
| `.ts`/`.js` 插件发现（`<home>/plugins` + `<workRoot>/.vibevalley/plugins`）、`vivian:sdk`、沙箱与白名单 | `moejs` 引擎（[地基](foundation.md) `pkg/js`）、底层驱动（[浏览器](browser.md)、[桌面](computer.md)） |
| `GatewayExtension`（名册、`/plugins list|reload|init`、命令与钩子）、`/mcp` 入口与解包 RBAC | 鉴权原语与权限表（[核心状态](core.md) `internal/protocol`） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/agent/plugin/` | 清单（`Manifest`）、`vivian:sdk`、绑定（`vivian.fs`/`kv`/`ui`/`browser`/`computer`）、Actor、`Manager` 与 `Gateway` |
| `pkg/agent/` | `Extension` 命令、`PluginUI`、`Harness.RunCommand` 与身份解包 |
| `pkg/oar/mcp/`、`internal/server/{mcp_gateway,plugin_kv}.go` | `initialize.instructions` 名册、`/mcp`、`vivian.kv` SQLite、解包 RBAC 与 OAR 注入 |

## 发现与解包执行流

```mermaid
flowchart LR
  Ext["外部 OAR 环境 (/mcp)"] -->|"initialize (instructions 名册)"| MCP["McpService"]
  Vivian["内置 Vivian (GatewayExtension)"] -->|"vivian.roster + Hooks/Commands"| GW["plugin.Gateway"]
  MCP -->|"解包 RBAC + 会话隔离"| GW
  GW -->|"1. vv_list_tools (按需/批量披露 Schema)"| Src["动态 GatewaySource"]
  GW -->|"2. vv_call_tool (Fail-Closed + 必填预检 + 32KB 截断)"| Src
  Src --> Domains["原生域 (issue/note/channel/agent/resource)"]
  Src --> BC["browser / computer 原生引擎"]
  Src --> Moe["moejs TS/JS 插件 Actor"]
```

## 模型和不变量

- **固定两工具表面**：`/mcp` 与 `GatewayExtension` 恒定暴露 `vv_list_tools` 与 `vv_call_tool` 不可变 Schema；插件热增删不改 `tools[]` 前缀。
- **两步披露与压缩联动**：浏览态 `vv_list_tools({})` 不应返 `inputSchema`；会话未用 `tool` 或 `tools[]` 查 Schema 就调 `vv_call_tool` 时，网关应 Fail-Closed 拒绝。触发 `OnBeforeCompact` 或 `/plugins reload` 时同步清空披露集。
- **解包审查真实目标**：`ResolveCallIdentity` 先解包出真实 `namespace/tool` 与内层参数。RBAC（`authorizeMcpTool`）、钩子（`before_tool`/`after_tool` 的 `resolvedName`/`resolvedArgs`）、轨迹（`EventToolCallStarted`）与审批（`EventPermissionRequested`）均按内层目标执行，不对外壳 `vv_call_tool` 记账。
- **Actor 隔离、KV 与 SDK**：插件独占 `TaskGroup` 托管的 `pkg/js.Sandbox` 协程串行运行，受步数/超时与堆上限约束。无 `plugin.json` 单文件仅获默认能力（`tools`/`hooks`/`commands`/`sections`/`kv`/`ui`）；`vivian.kv` 按 `vivian.plugin.<name>` 写入 SQLite（`internal/store`），文件与浏览器/桌面能力应双向授权。沙箱内嵌 `vivian:sdk`（`vivian.d.ts`）并可由 `/plugins init <name>` 生成 TS 插件热加载，相对 `import` 不应越出插件目录。
- **能力统一、深度分层**：外部环境经 `/mcp` 共用全部工具（双协议协商：`SEP-2575` `server/discover` `2026-07-28` + 标准 `initialize` `2024-11-05`..`2025-11-25`，客户端配置不注入静态 `MCP-Protocol-Version` 头，`Pi` 经 `--extension` 注册，并透传 `Bot.McpServers`）；内置 Vivian 进程内直挂，额外获得拦截钩子、斜杠命令与 `PluginUI`。

## 为什么这样

- **两工具替平铺 MCP**：34+ 原生工具加浏览器、桌面与插件若平铺耗上万 Token 且重载击穿缓存；收口两工具配 `initialize.instructions` 名册与 `tools[]` 批检，仅加 1 轮检视即获恒定低开销与跨 Agent 100% 兼容。
- **纯 Go `moejs` 加原生桥接**：守住 `CGO_ENABLED=0` 单二进制，不绑 Node/Deno；重 I/O 留 Go 宿主层，JS/TS 写胶水与规则。

## 怎么验证

- `go test -race ./pkg/agent/plugin/... ./pkg/agent/... ./internal/server/...`
- `go run ./cmd/cse all --strict`
