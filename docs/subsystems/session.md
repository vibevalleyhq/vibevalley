# 会话、队友与运行机

会话与队友子系统统一管理队友档案与模板（`internal/agent/profile`）、常驻主助手（`orchestrator`，默认 `vivian` 运行时）、实时执行会话 `Session`/`Run`（`pkg/oar`、`internal/server/svc/agent` 与 `internal/server/runtimebridge`）、执行机池 `MachineRegistry`（`internal/agent/machine`）及角色记忆 `Memory`（`internal/agent/memory`）。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 档案、技能与内置模板 `config.json` 原子持久化、`RuntimeFleet` 探测与单日花费 | Vivian 自研推理循环、压缩与模型路由（[Vivian 自研引擎](vivian.md)） |
| 常驻主助手 `orchestrator`（`Daemon` 模式、现状增量、权限硬拦与 `session.approval.*`） | JS/TS 插件宿主与网关动态源（[插件与网关](plugin.md)） |
| `Session`/`Run` 生命周期、幂等 `session_inbox`、游标 `session_event`、并发槽与 `pkg/oar` 驱动 | 纯 Go 浏览器与桌面控制原语（[浏览器引擎](browser.md)、[桌面控制](computer.md)） |
| `MachineRegistry`（本机、`/api/v1/machine/ws` 远端机、容器沙箱）与双工具 `/mcp` 接入 | 工单状态机与验收（[工单、定时与 PR 交付](issue.md)）、受众与环路刹车（[频道与外部连接器](channel.md)） |
| 角色 `Memory`（`gse` 中文分词与 FTS 召回、去重、300 条淘汰与脱敏） | 逻辑项目与 Git 挂载（[项目与代码仓库](repo.md)）、6 路切片推送（[核心状态](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/server/svc/agent/`、`internal/server/runtimebridge/` | 档案/模板/技能/记忆/会话隔离服务，`LiveRuntimePort` 实时会话与环境探测桥接 |
| `internal/server/mcp_gateway.go`、`internal/server/orchestration.go` | 双工具渐进式 `/mcp` 网关（`vv_list_tools` + `vv_call_tool`）、跨层现状拼装与清理 |
| `internal/agent/profile/`、`internal/agent/machine/`、`internal/agent/memory/` | 档案存储与 `RuntimeFleet`、无锁 `MachineRegistry`（`pool`）、`gse` 分词与纯函数记忆召回 |
| `pkg/oar/`（含 `pkg/oar/acp`、`pkg/oar/mcp`） | 多运行时驱动（`vivian`、Claude Code、Codex、Antigravity ACP、OpenCode/Cursor/Kimi/Grok/Qwen/Qoder/CodeBuddy、`scripted`） |
| `internal/store/{session,memory}.go`、`internal/core/` | 会话/轮次/事件/记忆持久化，Go 侧 `ChatWatch` 轨迹折叠与工具预览 |

## 执行与网关主线

```mermaid
flowchart LR
  In["Issue / Channel / Direct / Workspace"] --> Box["session_inbox (idempotent)"]
  Prof["Profile + FTS Memory (gse pick)"] --> Eng["svc/agent + Orchestrator Gate"]
  Box --> Eng
  Eng --> Pool["MachineRegistry (Local / Remote WS / Sandbox)"]
  Pool --> Oar["pkg/oar Driver (vivian / claude / codex / acp)"]
  Oar <-->|"Bearer + Caller RBAC"| MCP["/mcp (vv_list_tools + vv_call_tool)"]
  Oar -->|"events + usage"| Ev["session_event -> Go ChatWatch"]
```

## 模型和不变量

- **统一 `Session` 与并发槽位**：工单（`Board`）、逻辑项目（`Project`）、私聊（`Direct`）、工作区直连（`User`）与常驻主助手（`Daemon`，无目录，默认 `vivian`）共用 `session*` 四表与单调序号；仅工单写会话占并发槽（全空间 6、单库 3、静默 240s），只读审查/协作者以 `Plan` 禁写模式运行不占槽；重启将外部在途轮次记 `interrupted` 并标 `needsReconciliation`。
- **档案副本事务与挑人顺序**：档案、技能与环境设置共用 `config.json` 原子 `rename`（损坏先备份 `.unreadable-<ms>`，失败拒启动）；内置技能只读，`agent.template.update` 仅刷新职责/标签/人设并保留名称、外观与模型；挑人按「点名档案 → 指定运行时首个可用 → 界面选定 → 命中 `tags` 最高分」收敛。
- **主助手现状增量与硬门禁**：默认 `orchestrator` 不可删改，首轮或压缩后发完整现状，其余仅发增量（非用户群聊超 800 字截断，用户原话不截断）；仅批次含用户原话时代码放行媒体生成与直接启用 `cron`（否则置 `pending`），高敏操作挂起至 `session.approval.{list,resolve}` 单事务唤醒。
- **双工具渐进式 `/mcp` 与裁剪**：`/mcp` 仅暴露 `vv_list_tools` 与 `vv_call_tool`，按 `x-vibevalley-caller`（`user`/`orchestrator`/`session`/`remote`）过滤权限（`remote` 屏蔽 `browser`/`computer`），按 `x-vibevalley-session-id` 强制先查 `inputSchema` 再调用；执行会话 `resource_read` 仅限自身、父单、`blockedBy` 与所在频道。
- **探测防倒退与运行机作用域墙**：`RuntimeFleet` 按单调代数防旧结果覆盖；启动注册 `LocalMachine`（`"local"`），`/api/v1/machine/ws` 无/吊销令牌返 `401`、非 `SCOPE_REMOTE_MACHINE` 返 `403`；`vibevalley-cli machine up` 按 `seq`/`afterSeq` 续传并在 `127.0.0.1:0` 代理 `/mcp`（`--ephemeral` 不落盘且退出清 worktree）；`SandboxMachine` 退出自动销毁容器。
- **记忆主权与纯函数召回**：同档案共享 `memory` 表（单条 ≤ 300 字、上限 300 条，超限同事务淘汰最久未召回项，同库相似度 ≥ 0.8 跳过，出站经 `rules.go` 脱敏）；`author: "user"` 条目永不被 Agent 覆盖；开工前经预编译 `gse` 分词纯函数召回（排除自写与已召回项，≤ 8 条 / ≤ 1,600 字）。

## 为什么这样

- **按档案派活 + `pkg/oar` 收口多协议**：同引擎可并发扮演多工种，轨迹只在 Go 折叠一次并支持帧级离线回放。
- **双工具渐进式 `/mcp`**：免除几十把工具 schema 挤占首轮上下文前缀缓存。
- **出站 WS 机器池 + 纯函数记忆召回**：远端宿主机零公网入站端口；回合切换零 LLM 总结延迟。

## 还没做的

- `#48`、`#51`、`#52`、`#53`。

## 怎么验证

- `go test ./pkg/oar/... ./internal/agent/... ./internal/server/svc/agent/... ./internal/server/runtimebridge/... ./internal/server/...`
