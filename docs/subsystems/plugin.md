# 插件与两工具渐进网关（`plugin`）

`pkg/agent/extensions/vivianplugin` 与 `internal/server/mcp_gateway.go` 提供跨 Agent 统一的渐进式工具网关（`vv_list_tools` + `vv_call_tool`）与纯 Go `moejs`（`CGO_ENABLED=0`）JS/TS 能力插件运行时，让内置自研 Vivian 与所有经 `/mcp` 接入的外部环境（Claude Code、Codex、Pi、Antigravity 等）共享同一套原生域能力、浏览器/桌面驱动与热加载插件，而不撑爆上下文或击穿大模型前缀缓存（Prompt Cache）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 两工具渐进发现、按会话 Schema 披露门禁、批量查 Schema、必填参数预校验、32 KB 输出截断与 Teach-via-Error | 高频代码编辑原语 `read`/`edit`/`write`/`bash` 直出与 Durable 六阶段循环（[自研 Vivian](vivian.md)） |
| 零构建 `.ts`/`.js` 插件发现（全局 `<home>/plugins` + 工作区 `<workRoot>/.vibevalley/plugins`）、内置 `vivian:sdk`、单协程 Actor 沙箱与能力白名单 | 底层 `moejs` 虚拟机封装（[地基](foundation.md) `pkg/js`）、浏览器与桌面底层系统驱动（[浏览器操控](browser.md)、[桌面操控](computer.md)） |
| 进程内 `GatewayExtension`（名册、`/plugins list|reload|init`、插件斜杠命令与生命周期钩子）与对外唯一 `/mcp` 两工具入口、解包 RBAC | 网关鉴权原语与端点权限表定义（[核心状态](core.md) `internal/protocol`） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/agent/extensions/vivianplugin/` | 插件清单与能力集（`Manifest`）、内嵌类型声明 `vivian:sdk` 与脚手架、宿主绑定（`vivian.fs`/`kv`/`ui`/`browser`/`computer`）、单协程 `moejs` Actor、热重载 `Manager` 与 `Gateway` 核心 |
| `pkg/agent/core/`、`pkg/agent/harness/`、`pkg/agent/runtime/` | `Extension` 斜杠命令与声明式 `PluginUI` 契约、`Harness.RunCommand`、工具事件与权限请求的网关身份解包 |
| `pkg/oar/mcp/`、`internal/server/{mcp_gateway,plugin_kv}.go` | MCP `initialize.instructions` 名册下发、唯一两工具 `/mcp` 服务、`vivian.kv` SQLite 命名空间持久化、解包 RBAC 与外部 OAR 会话注入 |

## 发现与解包执行流

```mermaid
flowchart LR
  Ext["外部 OAR 环境 (/mcp)"] -->|"initialize (instructions 名册)"| MCP["McpService"]
  Vivian["内置 Vivian (GatewayExtension)"] -->|"vivian.roster + Hooks/Commands"| GW["vivianplugin.Gateway"]
  MCP -->|"解包 RBAC + 会话隔离"| GW
  GW -->|"1. vv_list_tools (按需/批量披露 Schema)"| Src["动态 GatewaySource"]
  GW -->|"2. vv_call_tool (Fail-Closed + 必填预检 + 32KB 截断)"| Src
  Src --> Domains["原生域 (issue/note/channel/agent/resource)"]
  Src --> BC["browser / computer 原生引擎"]
  Src --> Moe["moejs TS/JS 插件 Actor"]
```

## 模型和不变量

- **单一两工具表面与缓存稳定**：`/mcp` 与 `GatewayExtension` 对模型暴露的工具列表恒定为 `vv_list_tools` 与 `vv_call_tool` 两个不可变 Schema，彻底消除多模式兼容开关；插件热增删与外部能力挂载永不改变 `tools[]` 前缀。
- **两步披露门禁与压缩联动**：浏览态（`vv_list_tools({})`）严禁返回 `inputSchema`；未在当前会话通过 `tool` 或 `tools[]` 显式检视 Schema 的 `vv_call_tool` 调用必须在执行前 Fail-Closed 拒绝；会话触发上下文压缩（`OnBeforeCompact`）或执行 `/plugins reload` 时同步清空披露集，防止模型凭残缺摘要盲猜参数。
- **永远解包审查真实目标**：RBAC（`authorizeMcpTool`）、生命周期钩子（`before_tool`/`after_tool` 的 `resolvedName`/`resolvedArgs`）、轨迹事件（`EventToolCallStarted`）与权限审批弹窗（`EventPermissionRequested`）必须先经 `ResolveCallIdentity` 解包出真实 `namespace/tool` 与内层参数，绝不针对外壳 `vv_call_tool` 授权或记账。
- **单协程 Actor 隔离、持久化 KV 与零构建 SDK**：每个插件独占一个由 `TaskGroup` 托管的 `pkg/js.Sandbox` 协程串行执行，受字节码步数/超时抢占与堆内存上限双重约束；无 `plugin.json` 的单文件插件仅获默认非危险能力（`tools`/`hooks`/`commands`/`sections`/`kv`/`ui`），其中 `vivian.kv` 在服务端按 `vivian.plugin.<name>` 命名空间隔离落盘至 SQLite（`internal/store`），文件读写与浏览器/桌面能力须由清单与宿主双向显式授权；模块链接内置虚拟模块 `vivian:sdk`（内嵌 `vivian.d.ts`）且支持 `/plugins init <name>` 一键生成类型化 TS 插件并热加载，相对 ESM `import` 严禁越出插件目录。
- **能力统一、深度分层**：外部环境通过 `/mcp` 共享全部原生域、浏览器/桌面与插件工具；内置 Vivian 经进程内直挂额外获得生命周期拦截钩子、斜杠命令与原生 `PluginUI` 交互，零本地 HTTP 往返。

## 为什么这样

- **两工具渐进网关替代全量平铺 MCP**：34+ 原生工具叠加浏览器、桌面与用户插件后平铺 Schema 动辄上万 Token 且每次重载击穿缓存；统一收口到两工具并辅以 `initialize.instructions` 轻量名册与批量 `tools[]` 检视，在仅增加 1 轮按需检视的代价下换取恒定低开销与跨全部 Agent 的100% 协议兼容。
- **纯 Go `moejs` 沙箱 + Go 原生重能力桥接**：坚守 `CGO_ENABLED=0` 单二进制分发，不捆绑 Node/Deno 运行时；系统级 I/O（CDP、系统无障碍与键鼠、SQLite）留在类型安全的 Go 宿主层，JS/TS 专注轻量胶水编排与团队规则定制。

## 怎么验证

- `go test -race ./pkg/agent/extensions/vivianplugin/... ./pkg/agent/runtime/... ./internal/server/...`
- `go run ./cmd/ward all --strict`
