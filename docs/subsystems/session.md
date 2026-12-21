# 会话、队友与运行机

管理队友与角色模板、主助手 `orchestrator`（默认 `vivian`）、执行会话 `Session`/`Run`、`MachineRegistry` 与 `Memory`。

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
| `internal/server/svc/agent/`、`internal/server/runtimebridge/` | 队友/模板/技能/记忆/会话服务，`LiveRuntimePort` 桥 |
| `internal/server/mcp_gateway.go`、`internal/server/orchestration.go` | `/mcp` 网关与现状拼装 |
| `internal/agent/profile/`、`internal/agent/machine/`、`internal/agent/memory/` | 运行环境预设/额度规则、无锁 `pool` 与 `gse` 分词/脱敏纯函数 |
| `pkg/oar/`（`pkg/oar/acp`、`pkg/oar/mcp`） | 多环境驱动（`vivian`、Claude Code、Codex、Antigravity ACP、DeepSeek Harness ACP、Pi、OpenCode v2 `>= 2.3.0`、Kimi KAP `>= 2.7.3`、MiniMax Code、Grok/Qwen/Qoder/CodeBuddy、`scripted`）、`Crew` 子编队信箱与 `vibevalley runtime mcp`、智能投递 `Deliver`、错误分类 `FailureClass`、四大原生资产盘点 `Inventories`、本机安装/登录生命周期与 `forms`/`brands` |
| `internal/store/{session,memory}.go`、`internal/core/` | 落盘与 `ChatWatch` 轨迹折叠、预览 |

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

- 模型菜单按运行时刷新目录，一分钟内复用成功结果，手动刷新可提前重查。按所选模型取思考档位。

- **配置可用性**　引导根据凭据和运行环境决定入口。保存与校验分别回显，密钥或端点变化使旧验证失效。本地配置检查不能证明厂商已接受密钥。环境开关持久化失败时回滚。模型切换成功后可撤销，队友删除前展示影响和恢复时限。
- **授权边界**　ACP 请求只允许一次时不得选择持续授权。助手不支持所选范围或响应失败时保留待审批状态。限流按服务返回的等待时间控制重试。

- **会话投递与拖入分流**　项目发送为每次新意图分配 `sendKey`，服务端在单写事务内按会话与键查重落盘。会话舞台与输入框支持外部文件/目录（`OnFileDrop`）及工作区树/变更项（`design.PathDrag`）拖入：`≤ 10 MiB` 的栅格图/文档异步上传为附件（矢量图降级文件块），目录（`@dir/`）、代码文件及 `> 10 MiB` 大文件零字节读取直写草稿 `@path`（空格路径自动引号包裹）。
- **统一 `Session`、并发上限与强类型事件**：工单 `Board`、项目 `Project`、私聊 `Direct`、工作区 `User` 与主助手 `Daemon` 共用 `session*` 四表与单调序号；仅工单写会话占额（空间 6、单库 3、静默 240 秒），重启标在途 `Run` 为 `interrupted`。工具调用在运行时入口一次提取强类型 `ToolMeta`（文件动作/行号/增删行数、命令/退出码、检索/网页/MCP/子代理元数据），原生子代理生命周期直发强类型 `subagent/activity`（`SubagentActivity`），与子轨迹强类型 `ChildStepSource`/`ChildStepKind`/`ChildStepStatus` 枚举一同落盘，`0014` 迁移前向回填历史事件。
- **统一持久化与挑人**：队友档案、自定义模板、技能与环境配置经 `svc/agent` 落盘 `server.db`（KV 与 `memory`/`session*` 表）；内置技能只读，`agent.template.update` 仅改职责、标签与人设，留名、外观与模型。派活按「点名 → 指定环境首个可用 → 界面选定 → `tags` 最高分」挑人。
- **主助手门禁**：拒绝删改默认 `orchestrator`；首轮或压缩后发全量现状，其余发增量（非用户频道超 800 字截断，用户原话不截）。仅含用户原话时放行生图音频并启用 `cron`（否则置 `pending`）；高危调用挂起至 `session.approval.{list,resolve}` 单事务唤醒。
- **双工具 `/mcp` 与官方 `crew` 异构混编**：仅暴露 `vv_list_tools` 与 `vv_call_tool`，按 `x-vibevalley-caller`（`user`/`orchestrator`/`session`/`remote`）裁权（`remote` 禁 `browser`/`computer`/`crew`），按 `x-vibevalley-session-id` 先查 `inputSchema` 再调；`session` 的 `resource_read` 限自身、父工单、`blockedBy` 与频道。`crew` 命名空间直接挂载官方 `OarMcpHandler` 8 标准工具（`runtimes`/`run`/`spawn`/`send`/`wait`/`list`/`interrupt`/`close`，默认 `maxDepth=1`、`maxRunning=4`、无人值守 `Bypass`），子会话轮次在父会话空闲时写入强类型 `subagent/report` 事件并唤醒父会话；`session.crew_state` 落盘异构名册，`session.event.list` 与 `session.crew` 实时/跨重启提供快照供桌面 `SubagentCrewCard` 展示成员、展开子轨迹（`session.childTranscript`）、强类型定向投递（`session.crew.send`）与单点打断（`session.crew.stop`），会话关闭连带回收全部子进程。
- **OAR 四态权限与结构化多题提问**：会话权限严格收敛为四态枚举（`bypass` 默认全放行、`acceptEdits` 仅自动读写工作区文件、`ask` 逐次确认、`plan` 只读规划方案），权限与提问开关按会话持久化并在 `0013` 迁移中自动升级历史 `readOnly`/`inherit` 数据。交互提问统一走 `Questions []QuestionItem` 与 `Answers map[string]QuestionItemAnswer`（支持单次 `1..N` 多题、单选/多选、`allowOther` 自定义文本与无人值守自动跳过），标记 `secret: true` 的敏感回答直传运行时并在事件流与落盘轨迹中自动脱敏为 `[REDACTED]`。
- **探测、同会话跨引擎交接与运行机墙**：`RuntimeFleet` 单调代数防倒退；`probe_cache_v1` 同时校验 TTL、二进制 `mtime/size` 与环境配置文件指纹（如 `$CODEX_HOME/{config.toml,models_cache.json}`），失效即同步清空内存模型缓存；在线会话 `session.setConfig` 支持实时下发模型/思考档位/权限（仅启动期生效的驱动在空闲时自动回收重建），并支持在空闲会话中**原地切换 `runtime` 或 `machineId`**（在途 `Run` 运行中返 `409 SessionRefused`）：切换时原子回收旧驻留进程、清空原生 `agent_session` 指针、自动关闭未决审批/提问卡片并写入时间线通知，下一轮开启目标引擎新进程时从 `session_event` 折叠有界 `<session_handoff>`（以最近 `context/compacted` 为基线保留对话与写文件/跑命令副作用轨迹，剥离只读输出与厂商异构 `thinking`）注入首轮上下文（原生会话过期回退冷启动亦共用同一恢复链路）。Codex 通过 `config/read` 对齐默认模型并在 `turn/start` 透传模型与权限。启动注册 `LocalMachine`（`"local"`）；`/api/v1/machine/ws` 无或吊销令牌返 `401`，非 `SCOPE_REMOTE_MACHINE` 返 `403`。`vibevalley-cli machine up` 出站连入服务端注册远端机并承载 OAR 会话与 `machine.exec` 直接 bash 执行（默认超时 `60s`、上限 `300s`、单流输出上限 `256 KiB`，超时返回退出码 `124` 与 `timedOut: true`）；`session.openWorkspace` 指定远端 `machineId` 时不透传本机仓库路径，项目 ChatUI 工具栏提供机器选择器并支持 `!cmd` / `/bash cmd` 零 Token 直跑 bash 落入会话流。`SandboxMachine` 退出毁容器。
- **记忆与召回**：同队友共享 `memory` 表（≤ 300 字/条、上限 300 条，超限同事务汰最久未召回）；跳过相似度 ≥ 0.8，出站经 `rules.go` 脱敏，Agent 不改 `author: "user"`。开工前 `gse` 做 FTS 纯函数召回（排自写与已召回，≤ 8 条、≤ 1,600 字）。

## 为什么这样

- **按队友派活加 `pkg/oar`**：同环境并发多工种，轨迹在 Go 折一次即可帧级回放。
- **双工具 `/mcp`**：免多工具 schema 挤首轮前缀缓存。
- **出站 WS 机器池加纯函数召回**：远端机零入站端口，换轮零总结延迟。

## 还没做的

- `#48`、`#51`、`#52`、`#53`。

## 怎么验证

- `go test ./pkg/oar/... ./internal/agent/... ./internal/server/svc/agent/... ./internal/server/runtimebridge/... ./internal/server/...`
