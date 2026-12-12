# 自研 Agent 运行时（`vivian`）

内置主助手与 `vivian` 执行会话运行在 `pkg/agent` 与 `internal/agent` 之上：以单向分层架构收拢三协议族模型路由（`RoutedModelClient`）、六阶段 Durable SQL 状态机、上下文压缩、`pkg/js` 驱动的 `codemode` 批编排与内置无工具验收器（`Grader`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 三协议族模型路由（`OpenAICompat`/`Anthropic`/`Gemini`）、故障转移链与联网 Deep Search | 供应商连接池、`settings.json` 密钥存储与场景模型配置（[核心状态](core.md)） |
| 六阶段 Durable SQL 循环、确定性崩溃恢复、插话（Steer）/排队（FollowUp）与父子取消传播 | 多运行时会话托管、队友档案、工作区隔离与外部 OAR 会话编排（[会话与队友](session.md)） |
| 软硬阈值上下文压缩、`codemode` JS 沙箱批调用、高频直出编码原语（`read`/`edit`/`write`/`bash`）与内置 `Grader` | 两工具渐进网关（`vv_list_tools`/`vv_call_tool`）、`/mcp` 与 `moejs` 插件运行时（[插件与网关](plugin.md)） |
| `core.Extension` 生命周期钩子、预算/权限门控与技能/上下文资源装载 | 浏览器 CDP 与原生桌面键鼠驱动（[浏览器操控](browser.md)、[桌面操控](computer.md)）、工单流转（[工单与看板](issue.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `pkg/agent/ai/`、`pkg/agent/core/` | 三协议族客户端适配、`RoutedModelClient` 故障转移路由、六阶段引擎与 `Extension`/`TypedTool` 契约 |
| `pkg/agent/durable/`、`pkg/agent/compaction/` | SQL 持久化状态机、崩溃重放备忘（Memo）、子任务树恢复与多级 Token 上下文压缩 |
| `pkg/agent/tools/`、`pkg/agent/codemode/` | 高频本地编码/只读原语、SSRF 防护三层联网检索（`web_search`/`web_fetch`/`deep_search`）与轻量 JS 批编排沙箱 |
| `pkg/agent/extensions/`、`pkg/agent/resources/`、`pkg/agent/harness/` | 权限/预算/待办/子代理/OAR 委托、内置 `Grader`、渐进插件网关扩展、技能扫描与会话装配器 |
| `internal/agent/` | 业务侧 `vivian` 档案提示词、长期记忆提取与服务端执行环境桥接 |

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

- **Ring 0 单向内聚与零回引**：`pkg/agent` 严格位居 Ring 0（零 `internal/*` 依赖），且 `pkg/oar` 零反向依赖 `pkg/agent`；所有平台域能力与插件一律通过 `core.Extension`（如 `GatewayExtension`）正交挂载，不侵入核心六阶段循环。
- **三协议族统一路由与联网解耦**：`RoutedModelClient` 按「档案显式模型 → 场景覆盖 → 场景主选 + fallback 链 + DeepSeek 兜底」顺序故障转移，完整保留推理链 `reasoning_content`；联网检索经 `pkg/net` SSRF 私网拦截，独立于底层对话模型厂商。
- **确定性崩溃恢复与重放分级**：进入外呼前先落盘 `nextPhase` 杜绝进程重启后重复扣费生成；`Safe` 只读工具受重启次数保护并直接复用落盘 `memo["output"]`；`Unsafe` 副作用工具一旦写入 `memo["started"]` 绝不自动重放，恢复时附带当前工作区 `git status --short` 交由模型显式决策；取消信号严格按先子任务后父任务收敛。
- **核心直出 + 网关渐进分层**：高频低开销编码原语（`read`/`edit`/`write`/`bash`）对 `vivian` 直接暴露以保持极致编码吞吐；低频平台域、浏览器、桌面操控与用户插件统一收口至两工具渐进网关（详见 [插件与网关](plugin.md)），维持前缀缓存稳定。
- **事务性压缩与扩展联动**：当上下文触及 `soft_tokens`/`hard_tokens` 或遭遇 `ContextOverflow` 时，`compaction` 在单一 SQL 事务内归档历史并生成结构化摘要，同时触发 `OnBeforeCompact` 清空会话级动态工具 Schema 披露缓存；`codemode` 基于 `pkg/js`（[地基](foundation.md)）在受限步数与内存内合并多步工具编排。
- **无工具独立验收（`Grader`）**：绑定验收条件的工单在轮末启动无工具只读评审会话输出结构化 JSON 判定；未达标项自动打回当前轮续做（默认最多 3 次），若触及预算上限则先落盘既有证据暂停，待人工提额后无缝续评。

## 为什么这样

- **Durable SQL 状态机替代追加式 JSONL**：把阶段游标、工具重放备忘、子任务树与压缩摘要放进同一事务底座，彻底解决进程崩溃后半截工具调用不可恢复的痛点。
- **三协议族收拢 + 无工具 `Grader`**：用三套协议驱动覆盖主流云端与本地模型；将轮末验收隔离到无工具独立上下文，防止执行代理既当运动员又当裁判自我放水。

## 还没做的

- 按档案 `toolsets` 精细化裁剪工具集与主助手技能装载：`#52`。

## 怎么验证

- `go test -race ./pkg/agent/... ./internal/agent/...`
- `go run ./cmd/ward all --strict`
