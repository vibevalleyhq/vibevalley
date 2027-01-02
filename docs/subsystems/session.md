# 会话、队友与运行机

管理扁平 **Bot** 档案（10 列 `bot` 表）、执行会话 `Session`、`pending_action` 审批恢复、`MachineRegistry`、令牌绑定 `/mcp` 与 `Memory`。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| Bot 档案、只读技能发现、`RuntimeFleet` 与单日花费 | 推理（[vivian.md](vivian.md)）；插件（[plugin.md](plugin.md)） |
| `Session`（`owner_type`: `project` / `issue` / `channel`）、`pending_action` 与 `session.approval.*` | 浏览器（[browser.md](browser.md)）；桌面（[computer.md](computer.md)） |
| 统一 `inbox`（`recipient_kind = 'bot'`）、`session_event`、并发上限 | 工单（[issue.md](issue.md)）；频道（[channel.md](channel.md)） |
| `MachineRegistry`、令牌绑定 `/mcp` 与内置 SQLite `Memory` | 仓库（[repo.md](repo.md)）；6 路切片（[core.md](core.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `internal/agent/`、`internal/agent/pool/` | Bot/只读技能/记忆/会话/运行机引擎、`RuntimePort`、预设/额度、无锁 `pool` 与 `gse` 分词/脱敏 |
| `internal/server/mcp_gateway.go`、`internal/server/orchestration.go` | 令牌绑定 `/mcp` 网关（`ActorFrom(ctx)` 溯源）与跨域协调 |
| `pkg/oar/`（`pkg/oar/acp`、`pkg/oar/mcp`） | 多环境驱动（`vivian`、Claude、Codex、Antigravity/DeepSeek ACP、Pi、OpenCode v2 `>= 2.3.0`、Kimi KAP `>= 2.7.3`、MiniMax、Grok/Qwen/Qoder/CodeBuddy、`scripted`）、`Crew`、智能投递、`FailureClass`、资产盘点与安装登录 |
| `internal/store/{session,memory}.go`、`internal/core/` | 落盘与 `ChatWatch` 轨迹折叠、预览 |

## 执行与网关主线

```mermaid
flowchart LR
  In["Issue / Channel / Direct / Workspace"] --> Box["inbox (recipient_kind='bot', idempotent)"]
  Prof["bot (10 cols) + FTS Memory (gse pick)"] --> Eng["internal/agent"]
  Box --> Eng
  Eng --> Pool["MachineRegistry (Local / Remote WS / Sandbox)"]
  Pool --> Oar["pkg/oar Driver (vivian / claude / codex / acp)"]
  Oar <-->|"Session-bound Bearer Token (CallerBot)"| MCP["/mcp (vv_list_tools + vv_call_tool)"]
  Oar -->|"events + usage"| Ev["session_event -> Go ChatWatch"]
```

## 模型和不变量

- **配置与授权**：模型菜单按运行时刷新（1 分钟缓存，支持手动刷新）并按模型取思考档位。引导依凭据与运行环境定入口；保存与校验分离，变更密钥/端点使旧校验失效；开关落盘失败回滚；切换可撤销；删队友展示影响与恢复时限。ACP 仅允一次时禁持续授权（显式 `AllowAlways` 降级 `AllowOnce` 并在 `CoreSession` + `session.policy.allowedRules` 记录会话规则），失败或不支持保待审批；限流按返回等待重试。
- **投递与拖入**：新意图分配 `sendKey`，单写事务查重落盘。舞台/输入框支持外部文件（`OnFileDrop`）及工作区树（`design.PathDrag`）拖入：`≤ 10 MiB` 栅格图/文档异步上传附件，目录、代码及 `> 10 MiB` 文件直写 `@path`。
- **统一 `Session`、`owner_type` 与 `pending_action`**：已移除旧 `session_run`、`session_inbox`、`pull` 表与 `SessionExtra.Run`。`Session`（`sess_*`）是跨 Runtime 的唯一事实源，`agent_session` 仅作可替换租约（SQLite `Put` 改 `runtime`/`machine` 时原子清空并同步 `permission_mode`）。所有会话归属 `owner_type IN ('project', 'issue', 'channel')`，`channel`/`issue` 统一经 `EnsureBotSession` 原地复用与切换租约（Bot `Update` 即时重绑空闲会话，`Delete` 解绑 `profile`）。待处理权限/提问写入 `pending_action` 供桌面、移动与灵动岛统一恢复和告警。仅工单写会话占额（空间 6、单库 3、静默 240s），入口一次提取强类型 `ToolMeta`，原生子代理直发 `subagent/activity`。
- **精简 `bot` 表与只读技能**：`bot` 表收敛为 10 列（`id, name, avatar, runtime, model, effort, prompt, skills_json, enabled, updated_at`）；已删除 `AgentTemplate` 两步安装与 `<home>/skills/` CRUD，内置技能只读发现，首次启动为已安装运行机自动种子化默认 Bot（`EnsureDefaultRuntimeBots`）。
- **令牌绑定双工具 `/mcp` 与 `crew`**：仅暴露 `vv_list_tools`/`vv_call_tool`。每个 Bot 会话获发独立会话令牌，网关解析 `ActorFrom(ctx)` 自动加盖真实 `SessionID`/`AgentID` 与 `CallerBot` 权限（不信任调用方自报头），`remote` 禁 `browser`/`computer`/`crew`。`crew` 挂 `bots` 与 `OarMcpHandler` 8 工具（`maxDepth=1`、`maxRunning=4`、仅允 `bypass`/`plan`，禁 `crew:` 子令牌嵌套调用 `crew`）；`crew/spawn` 与 `crew/run` 支持按 `bot` 专长委派，自动注入人设、挂载技能（含 `reviewer` 与 `e2e-verifier`）和 `gse` 召回记忆，在工单会话下同步落户为 `owner_type='issue'` 一等会话（落盘并复用原生 `agent_session`）并透传 `issueId`，为非进程内子会话签发绑定 `BotID` 的独立 `crew:<sid>:<subid>` 令牌（关闭父会话连带回收）。
- **四态权限与多题提问**：权限为 `bypass`/`acceptEdits`/`ask`/`plan` 四态并按会话持久化（`protocol.DefaultSessionPermissionMode` 统一默认 `bypass`；`SessionRepo.CommitStreamEvents`/`AppendEvents` 事务定序，流内消费 `CoreSession` 关单事件；`0013` 升级旧值）。提问走 `Questions []QuestionItem` 与 `Answers map[string]QuestionItemAnswer`（多题、单/多选、`allowOther`、无人值守跳过），`secret: true` 回答落盘脱敏 `[REDACTED]`。
- **探测、跨引擎交接与运行机墙**：`RuntimeFleet` 单调代数防倒退；`probe_cache_v1` 校验 TTL、二进制 `mtime/size` 与配置指纹，失效清模型缓存。`session.setConfig` 实时改模型/思考/权限（启动期驱动空闲重建），空闲支持**原地切换 `runtime`/`machineId`**（在途返 `409 SessionRefused`）：回收旧进程、清 `agent_session`、关未决卡并写通知，下轮从 `session_event` 折 `<session_handoff>`（以最近 `context/compacted` 为基线保留对话与写/命令轨迹，剥只读与 `thinking`）注入首轮。启动注册 `LocalMachine`（`"local"`）；`/api/v1/machine/ws` 无/吊销返 `401`，缺 `SCOPE_REMOTE_MACHINE` 返 `403`。`vibevalley-cli machine up` 承载会话与 `machine.exec`（超时 `60s`/上限 `300s`/输出 `256 KiB`，超时返 `124`）；远端不透传本机路径，支持 `!cmd`/`/bash cmd` 直跑。`SandboxMachine` 退出毁容器。
- **记忆与召回**：同队友共享 `memory` 表（≤ 300 字/条、300 条，超限汰最久未召回）；跳过相似度 ≥ 0.8，出站经 `rules.go` 脱敏，禁改 `author: "user"`。`gse` 纯函数 FTS 召回（≤ 8 条、≤ 1,600 字）。

## 为什么这样

- **按队友派活加 `pkg/oar`**：并发多工种，轨迹 Go 折一次帧级回放。
- **双工具 `/mcp`**：免多工具 schema 挤首轮前缀缓存。
- **出站 WS 机器池加纯函数召回**：远端零入站端口，换轮零总结延迟。

## 怎么验证

- `go test ./pkg/oar/... ./internal/agent/... ./internal/server/...`
