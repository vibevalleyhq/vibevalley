# 自研 Agent 运行时（`vivian`）

内置 `vivian` 运行时（`runtime = "vivian"`，任意 Bot 均可选用，无特权 `orchestrator` 角色）基于 `pkg/agent` 与 `internal/agent` 运行，收拢三协议族路由 `RoutedModelClient`、六阶段 Durable SQL 状态机、上下文压缩、`codemode`、SQLite 内置记忆与无工具验收器 `Grader`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 三协议族路由（`OpenAICompat`/`Anthropic`/`Gemini`）、故障转移与 Deep Search | 供应商连接、`settings.json` 密钥与场景配置（[核心状态](core.md)） |
| 六阶段 Durable SQL 循环、崩溃恢复、插话（Steer）/排队（FollowUp）与取消传播 | 多环境托管、队友档案、工作区隔离与 OAR 编排（[会话](session.md)） |
| 上下文压缩、`codemode` JS 批调用、直出原语（`read`/`edit`/`write`/`bash`）与 `Grader` | 两工具网关（`vv_list_tools`/`vv_call_tool`）、`/mcp` 与 `moejs` 插件（[插件](plugin.md)） |
| `Extension` 钩子、预算/权限门控与技能/资源装载 | 浏览器与桌面驱动（[浏览器](browser.md)、[桌面](computer.md)）、工单流转（[工单](issue.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/agent/ai/`、`pkg/agent/durable/` | 三协议族适配、`RoutedModelClient`、SQL 状态机、重放备忘（Memo）与子任务树恢复 |
| `pkg/agent/tools/` | `Tool`/`TypedTool` 契约、本地编码/只读原语与 SSRF 防护检索（`web_search`/`web_fetch`/`deep_search`） |
| `pkg/agent/` | 六阶段引擎、上下文压缩、`codemode` JS 批编排、权限/预算/待办/子代理/OAR/`Grader` 扩展、技能/MCP 资源、会话装配与 `vivian` OAR 运行时 |
| `pkg/agent/plugin/` | JS/TS 插件沙箱与两工具渐进网关（[插件](plugin.md)） |
| `internal/agent/` | Bot 提示词、内置 SQLite 记忆提取、默认关闭的巡检 `cron_patrol` 与服务端环境桥接 |

## 六阶段 Durable 状态机

```mermaid
flowchart LR
  In["User / Steer / FollowUp"] --> P1["1. prepare (Context + Compaction + Sections)"]
  P1 --> P2["2. generate (RoutedModelClient 3-Family)"]
  P2 --> P3["3. tool_dispatch (Safe Replay / Unsafe Memo)"]
  P3 --> P4["4. tool_join"]
  P4 -->|"steer pending"| P1
  P4 --> P5["5. yield_check (Grader / Budget)"]
  P5 -->|"criteria missing"| P1
  P5 --> P6["6. follow_up_check"]
  P6 -->|"queued"| P1
  P6 -->|"settled"| Done["Turn Settled"]
```

## 模型和不变量

- **Ring 0 单向内聚**：`pkg/agent` 零 `internal/*` 依赖，`pkg/oar` 零反向依赖 `pkg/agent`。域能力与插件经 `agent.Extension`（如 `plugin.GatewayExtension`）正交挂载，不改六阶段循环。
- **三协议族与联网解耦**：`RoutedModelClient` 按「档案显式模型 → 场景覆盖 → 场景主选 + fallback 链 + DeepSeek 兜底」故障转移，保留 `reasoning_content`。联网检索经 `pkg/net` 拦私网 SSRF，独立于对话模型厂商。
- **确定性恢复**：外呼前先落盘 `nextPhase` 防重启重复扣费生成。`Safe` 工具受重启次数保护并复用 `memo["output"]`；`Unsafe` 工具写 `memo["started"]` 后不自动重放，恢复时附 `git status --short` 交模型决策。取消按先子任务、后父任务收敛。
- **直出加网关渐进**：高频原语（`read`/`edit`/`write`/`bash`）直出保编码吞吐；低频域、浏览器、桌面操控与插件收口至两工具网关（[插件](plugin.md)）稳住前缀缓存。
- **事务压缩与批编排**：触及 `soft_tokens`/`hard_tokens` 或 `ContextOverflow` 时，`compaction` 单事务归档历史、生成摘要并调 `OnBeforeCompact` 清空动态 Schema 披露缓存。`codemode` 基于 `pkg/js`（[地基](foundation.md)）在限步限内存内合并多步调用。
- **独立验收（`Grader`）**：带验收条件的工单在轮末开无工具只读会话输出 JSON 判定。未达标自动打回续做（默认 ≤ 3 次）；触及预算上限则落盘证据暂停，提额后续评。

- **内置记忆与按需巡检**：记忆统一落盘 SQLite `memory` 表（FTS5 检索，已移除 EverOS / Nowledge Mem 外部桩）；主动巡检实现为默认关闭的内置定时任务 `cron_patrol`，返回 `HEARTBEAT_OK` 时静默结算 `inbox`（零聊天刷屏），发现异常时向用户 `inbox` 写入 `suggestion` 条目。

## 为什么这样

- **Durable SQL 替 JSONL**：单事务提交游标、备忘、子任务树与摘要，避免崩溃后半截工具调用无法恢复。
- **三协议族加独立 `Grader`**：三套驱动覆盖主流模型；轮末验收隔离到无工具上下文，防执行会话自我放水。

## 怎么验证

- `go test -race ./pkg/agent/... ./internal/agent/...`
- `go run ./cmd/cse all --strict`
