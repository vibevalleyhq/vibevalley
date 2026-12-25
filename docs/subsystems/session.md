# 会话、队友与运行机

管理队友、模板、主助手 `orchestrator`（默认 `vivian`）、执行会话 `Session`/`Run`、`MachineRegistry` 与 `Memory`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 队友、技能、模板、`RuntimeFleet` 与单日花费 | 推理（[vivian.md](vivian.md)）；插件（[plugin.md](plugin.md)） |
| 主助手 `orchestrator` 与 `session.approval.*` | 浏览器（[browser.md](browser.md)）；桌面（[computer.md](computer.md)） |
| `Session`/`Run`、`session_inbox`、`session_event`、并发上限 | 工单（[issue.md](issue.md)）；频道（[channel.md](channel.md)） |
| `MachineRegistry`、`/mcp` 与 `Memory` | 仓库（[repo.md](repo.md)）；6 路切片（[core.md](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/agent/`、`internal/agent/pool/` | 队友/模板/技能/记忆/会话/运行机引擎、`RuntimePort`、预设/额度、无锁 `pool` 与 `gse` 分词/脱敏 |
| `internal/server/mcp_gateway.go`、`internal/server/orchestration.go` | `/mcp` 网关与现状拼装 |
| `pkg/oar/`（`pkg/oar/acp`、`pkg/oar/mcp`） | 多环境驱动（`vivian`、Claude、Codex、Antigravity/DeepSeek ACP、Pi、OpenCode v2 `>= 2.3.0`、Kimi KAP `>= 2.7.3`、MiniMax、Grok/Qwen/Qoder/CodeBuddy、`scripted`）、`Crew`、智能投递、`FailureClass`、资产盘点与安装登录 |
| `internal/store/{session,memory}.go`、`internal/core/` | 落盘与 `ChatWatch` 轨迹折叠、预览 |

## 执行与网关主线

```mermaid
flowchart LR
  In["Issue / Channel / Direct / Workspace"] --> Box["session_inbox (idempotent)"]
  Prof["Profile + FTS Memory (gse pick)"] --> Eng["internal/agent + Orchestrator Gate"]
  Box --> Eng
  Eng --> Pool["MachineRegistry (Local / Remote WS / Sandbox)"]
  Pool --> Oar["pkg/oar Driver (vivian / claude / codex / acp)"]
  Oar <-->|"Bearer + Caller RBAC"| MCP["/mcp (vv_list_tools + vv_call_tool)"]
  Oar -->|"events + usage"| Ev["session_event -> Go ChatWatch"]
```

## 模型和不变量

- **配置与授权**：模型菜单按运行时刷新（1 分钟缓存，支持手动刷新）并按模型取思考档位。引导依凭据与运行环境定入口；保存与校验分离，变更密钥/端点使旧校验失效；开关落盘失败回滚；切换可撤销；删队友展示影响与恢复时限。ACP 仅允一次时禁持续授权，失败或不支持保待审批；限流按返回等待重试。
- **投递与拖入**：新意图分配 `sendKey`，单写事务查重落盘。舞台/输入框支持外部文件（`OnFileDrop`）及工作区树（`design.PathDrag`）拖入：`≤ 10 MiB` 栅格图/文档异步上传附件，目录、代码及 `> 10 MiB` 文件直写 `@path`。
- **统一 `Session` 与强类型事件**：`Board`/`Project`/`Direct`/`User`/`Daemon` 共用 `session*` 四表与单调序号；仅工单写会话占额（空间 6、单库 3、静默 240s），重启标在途 `Run` 为 `interrupted`。入口一次提取强类型 `ToolMeta`，原生子代理直发 `subagent/activity`（`SubagentActivity`），与 `ChildStepSource`/`Kind`/`Status` 一同落盘（`0014` 回填）。
- **持久化与挑人**：档案、模板、技能、环境经 `internal/agent` 落盘 `server.db`；内置技能只读，`agent.template.update` 仅改职责/标签/人设。派活序：点名 → 指定环境可用 → 选定 → `tags` 最高分。
- **主助手门禁**：禁删改默认 `orchestrator`；首轮/压缩后发全量现状，余发增量（非用户频道截 800 字）。仅用户原话放行生图音频与 `cron`（否则置 `pending`）；高危调用挂起至 `session.approval.{list,resolve}` 单事务唤醒。
- **双工具 `/mcp` 与 `crew`**：仅暴露 `vv_list_tools`/`vv_call_tool`，按 `x-vibevalley-caller`（`remote` 禁 `browser`/`computer`/`crew`）与 `x-vibevalley-session-id` 裁权，`resource_read` 限自身/父工单/`blockedBy`/频道。`crew` 挂 `OarMcpHandler` 8 工具（`maxDepth=1`、`maxRunning=4`、`Bypass`），子轮空闲时发 `subagent/report` 唤醒父会话；`session.crew_state` 落盘，`session.event.list`/`session.crew`/`childTranscript`/`crew.send`/`crew.stop` 供 `SubagentCrewCard` 操作，关闭会话连带回收子进程。
- **四态权限与多题提问**：权限为 `bypass`/`acceptEdits`/`ask`/`plan` 四态并按会话持久化（`0013` 升级旧值）。提问走 `Questions []QuestionItem` 与 `Answers map[string]QuestionItemAnswer`（多题、单/多选、`allowOther`、无人值守跳过），`secret: true` 回答落盘脱敏 `[REDACTED]`。
- **探测、跨引擎交接与运行机墙**：`RuntimeFleet` 单调代数防倒退；`probe_cache_v1` 校验 TTL、二进制 `mtime/size` 与配置指纹，失效清模型缓存。`session.setConfig` 实时改模型/思考/权限（启动期驱动空闲重建），空闲支持**原地切换 `runtime`/`machineId`**（在途返 `409 SessionRefused`）：回收旧进程、清 `agent_session`、关未决卡并写通知，下轮从 `session_event` 折 `<session_handoff>`（以最近 `context/compacted` 为基线保留对话与写/命令轨迹，剥只读与 `thinking`）注入首轮。启动注册 `LocalMachine`（`"local"`）；`/api/v1/machine/ws` 无/吊销返 `401`，缺 `SCOPE_REMOTE_MACHINE` 返 `403`。`vibevalley-cli machine up` 承载会话与 `machine.exec`（超时 `60s`/上限 `300s`/输出 `256 KiB`，超时返 `124`）；远端不透传本机路径，支持 `!cmd`/`/bash cmd` 直跑。`SandboxMachine` 退出毁容器。
- **记忆与召回**：同队友共享 `memory` 表（≤ 300 字/条、300 条，超限汰最久未召回）；跳过相似度 ≥ 0.8，出站经 `rules.go` 脱敏，禁改 `author: "user"`。`gse` 纯函数 FTS 召回（≤ 8 条、≤ 1,600 字）。

## 为什么这样

- **按队友派活加 `pkg/oar`**：并发多工种，轨迹 Go 折一次帧级回放。
- **双工具 `/mcp`**：免多工具 schema 挤首轮前缀缓存。
- **出站 WS 机器池加纯函数召回**：远端零入站端口，换轮零总结延迟。

## 还没做的

- `#48`、`#51`、`#52`、`#53`。

## 怎么验证

- `go test ./pkg/oar/... ./internal/agent/... ./internal/server/...`
