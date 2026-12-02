# 帮工

帮工是「一个档案（`Agent`）干一件活」：会话（`Session`）和它的每一轮（`Run`）、工作目录、农机的执行和轨迹。Rust 版里这些在服务端的 `runtime/session`：`Sessions` 雇帮工、跑每一轮、私聊、带话和叫停，另有 `session.*` 端点、轨迹和工单观察流；它由工单板（`issue` 的 `Board`）叫来，一轮的汇报经 `Ledger` 写回工单，起草的一轮和每轮之后的排队交回工单板（`Rounds`）。
- 处理工单时画成地里的小动物，处理私聊时关联频道，工作区直连对话可挂在本地目录或无目录自由启动（`cwd: Option<PathBuf>`）；外部农机经 `vibevalley_oar` 驱动（Claude Code、Codex、Antigravity、OpenCode、Grok、Kimi、CodeBuddy、Qwen Code、Qoder 等），VibeValley 自己的 agent 是 oar 里的 `vibevalley` 农机。
- 一次触发到一次汇报是一轮 `Run`；一个 `Session` 可跨越多次 `Run` 与重启。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| `Session` 的创建、带话（插话或开下一轮）、叫停、交接与离场；席位与删频道守卫、私聊异步拉起；无目录与可选目录启动 | 谁听见一句话、两道环路刹车（[频道](docs/subsystems/channel.md)）；Git 分支与 `git worktree`（由 Agent 自治） |
| 每一轮：触发来源、结局、汇报（`issue_report`）、问题；静默检测 | 工单状态机、验收、合并、拆单（[工单](docs/subsystems/issue.md)） |
| 并发上限（全农场、每个仓库）、排队 | 农机安装探测、档案校验（[档案和农机](docs/subsystems/agent.md)） |
| 轨迹（`SessionEvent`）的记录、推送与读回；`/mcp` 帮工门的令牌 | 记忆的存储与检索（[记性](docs/subsystems/memory.md)）；助手的编排（[助手](docs/subsystems/orchestrator.md)） |

## 一次农机执行怎样复核

| 运行时 | 进程协议 | 恢复时怎样算用量 |
| --- | --- | --- |
| Claude Code | 双向 stream-json，工具调用 ID 串起子 agent 路径。MCP 配置放在权限为 `0600` 的临时文件里。始终带 `--allow-dangerously-skip-permissions` 启动，换权限模式（`set_permission_mode`）、换模型（`set_model`）和思考强度（`apply_flag_settings` 的 `effortLevel`）都是对运行中进程的控制请求。 | 开轮前通过 `get_usage` 读取基线，对照模型累计量计算本次增量。读不到基线则记录未知原因。 |
| Codex | app-server 的 `thread/start`、`turn/start`、`turn/steer` 和 `thread/compact/start`；通知标出线程、工具、轮次，并捕获根线程标题（`thread/started`、`thread/name/updated`）。 | 从恢复响应或开轮前的 token 通知取基线；子线程用量独立归属。 |
| Antigravity（`agy >= 1.5.0`） | ACP v1+v2 握手（关闭 `fs.readTextFile` / `fs.writeTextFile` / `terminal`），前置过滤 stdout 认证链接，`session/new` 与 `session/resume` 均透传 `_meta.antigravity.systemPrompt.append`；从 `session/{new,resume,load}` 与 `session_info_update` 捕获真实会话标题；永不发 `yolo`/`auto_edit`，客户端按权限模式裁决并将 `interaction_*` 分流为独立提问；轮中直接发 `session/prompt` 引导，跟踪后台命令/定时脱离尾流；轮末只读查本地 `conversations/<sessionId>.db` 的 `step_type = 17` 升级静默错误，并经 [antigravity_swarm.rs](crates/oar/src/acp/antigravity_swarm.rs) 只读观测 Swarm 旁路状态（总览/成员/黑板）及 `step_type = 127` 子代理的有界 `session.childTranscript` 下钻。 | 按轮上报，采用 Gemini 加法语义（`input + cachedRead`、`output + thought`）并上报 `cacheRead`/`cacheWrite`/`reasoning` 及上下文窗口占用；恢复会话同样保留每轮用量。 |
| OpenCode、Grok、Kimi、CodeBuddy | ACP 协商会话、模型、推理强度和工具。OpenCode（实测 `1.19.5`，`opencode acp`）广告 `loadSession`/`close`/`fork`/`list`/`resume` 与 45 个 `configOptions.model`，不广告 `modes` 与 `systemPrompt`；Grok（实测 `1.0.92`，`grok agent stdio`）支持 `list`/`resume`/`close` 与 `reasoning_effort`（`xhigh/high/medium/low`），ACP 无 `modes` 数组且 `grok usage --json` 返回不支持命令行展示；Kimi（实测 `2.3.2`，`kimi acp`）支持 `list`/`resume`/`close`/`delete`/`fork`/`additionalDirectories`、`modes`（`default/plan/auto/yolo`）及 `thinking`（`low/high/max`），且首条输入携带工作规则；CodeBuddy 本机未安装（由离线回放覆盖）。 | 新会话累计已报告用量；恢复会话缺少可查的历史基线，标记未知。 |
| Qwen Code、Qoder | SDK stream-json（两者本机均未安装，当前由离线回放覆盖）。Qwen 首个输入帧是 `initialize`，Qoder 的提示和 MCP 配置经私有文件传入；Qoder 另在 OAR 层支持 `ControlAction::Compact`。厂商 ID 到达后写回业务会话，供下一轮续接。 | 平面用量按轮累加；Qoder 缺少用量字段时保留未知。 |

工单只按根轮已报告的输入与输出 token 之和结算。轮次、最后一次汇报和工单时间线共用该结果。输入或输出缺失时省略 `spent`。子线程单独归属，USD 成本留在驱动记录。累计数缺少上一轮边界时，服务等到下一对完整读数再算增量。[用量归约](crates/oar/src/accounting.rs) · [工单结算](crates/execution/src/runtime/session/engine.rs)

每个 `oar-voyage/3` JSONL 文件先写头，再写带序号、厂商会话 ID、轮次跨度和子 agent 路径的记录。原生进程帧、控制回执和生命周期标记分开存放。消费者可从已有序号订阅后续记录；同一路径重开时续写文件序号。[运行时接口](crates/oar/src/lib.rs) · [记录格式](crates/oar/src/voyage.rs)

`cargo test -p vibevalley-oar` 使用真实子进程离线回放三类协议。样本中的响应和有序事件由 Go 基线 `a2c1851ab` 的 `pkg/oar/replaytest` 与实际驱动生成。验收逐条核对八种农机的帧类型、子 agent 路径和事件内容，另测恢复缺少用量基线、压缩期间排队、撤回、子会话限额和记录读回。[跨实现对照](crates/oar/tests/oar/go_drivers.rs) · [生命周期](crates/oar/tests/oar/lifecycle.rs)

## 工作区对话里驱动 Claude Code

工作区直连对话把 Claude Code 需要人决定的几件事变成类型化事件，页面只渲染。[驱动](crates/oar/src/claude.rs) · [映射](crates/execution/src/runtime/session/workspace.rs)

- **计划模式**：输入框切换权限模式（全自动 `bypass` 为默认、先问我 `ask`、计划模式 `plan`），`session.setConfig` 对运行中进程生效。计划模式下 `ExitPlanMode` 的 `can_use_tool` 成为 `EventKind::PlanProposed`，在 StatusFold 里像权限请求一样挂起；服务端记成带 `plan`（Markdown）的 `SessionPermissionRequest`，任何模式下都不自动批准。批准以 `setMode` 回到进入计划前的模式（从计划模式启动则回到 `bypass`），claude 随后报出的 `system/status.permissionMode` 成为 `PermissionModeChanged`，工作区的模式跟着变；「继续修改」以 `deny` 带上用户的话。
- **选项提问**：`AskUserQuestion` 每个问题成为一条 `InteractionRequested`（`header`、`multi_select`，选项 ID 为 `o0`、`o1`…，请求 ID 为 `<工具请求>#<序号>`），始终允许自填。全部答完才以 `allow` 和按问题原文为键的 `answers` 回写；多选的标签以 `, ` 连接；拒答任一问题即拒掉整次提问并关闭其余问题。
- **换配置**：农机拒绝的切换以 `RuntimeRefused` 报给页面，不再吞掉；不支持运行中切换的农机在空闲时以同一厂商会话 `resume` 重启，轮中则拒绝。
- **斜杠命令**：`initialize` 回执里的 `commands` 成为 `CommandsAvailable`，经 `session.watch` 的 `state.commands` 下发；`system/compact_boundary` 成为 `ContextCompacted`，在轨迹里记成 `context/compacted` 步骤（`text` 为 `manual`/`auto`，`tokens.contextUsed` 为压缩后剩余）。

- **看懂一轮**：计划在批准或继续修改后仍留在历史里，`ExitPlanMode` 工具行的 `ToolPreview::Plan` 记下结局（等批准、已批准、继续修改及用户的话）；`WebFetch`/`WebSearch` 是 `ToolPreview::Web`（地址或查询词与返回开头），`mcp__<服务>__<工具>` 是 `ToolPreview::Mcp`（服务 · 工具与入参字段）。工具结果里的 base64 图片成为 `ToolImages`，服务端存成附件挂在结果步骤的 `attachments` 上；输入框粘贴的图片先存附件，随消息以 `ContentBlock::Image` 发出，用户消息步骤同样带 `attachments`。以 `--include-hook-events` 启动，钩子拦下（退出码 2）或出错成为 `HookNotice`，记成 `hook/notice` 步骤（`tool` 为钩子名，拦下时 `ok: false`），通过的钩子不记。每轮 `Usage.cost_usd` 记进 `EventTokens.costMicros`（百万分之一美元），`ChatTelemetry` 汇总本会话与最近一轮。

回放样本是真实 `claude 2.1.322` 的 stream-json 录制（去掉账户、路径和本机插件）：[提问](crates/oar/tests/fixtures/claude-ask.jsonl)、[计划](crates/oar/tests/fixtures/claude-plan.jsonl)、[换配置与压缩](crates/oar/tests/fixtures/claude-config.jsonl)、[工具图片与钩子](crates/oar/tests/fixtures/claude-hook-image.jsonl)。驱动层用它们测解析与回写（含一个按样本应答的假 `claude` 进程），服务端用模拟农机测到 `session.watch` 的全链路，页面用 nsh `Transport` 测卡片与菜单。[驱动测试](crates/oar/src/tests.rs) · [服务端测试](crates/server/tests/session/workspace.rs) · [页面测试](apps/mac/ui/workspace/workspace.test.tsx)

## Codex 子线程的进度

服务端按业务轮次和厂商线程保存摘要。`session.get` 和核心帧返回当前摘要，`issue.run.list` 返回各轮的摘要。工作日志保留最近 240 步。用户重开工单后仍可查看已移出日志的子任务。[服务端归约](crates/execution/src/runtime/session/subagent.rs) · [重启回归](crates/server/tests/session/subagent_progress.rs)

创建者取自派出事件或线程元数据。等待记录以等待者和调用标识区分。Codex 等待协作邮箱时可以省略目标。此时工作台显示「等待协作消息」。厂商只提供路径时，工作台显示路径。计划步骤和终态取自厂商事件。[真实 CLI 通知样本](crates/oar/tests/fixtures/codex-0.170.0-collaboration.json)

服务意外退出后，摘要保留最后观测时间和服务发现连接中断的时间。续接同一厂商根线程后，服务按子线程标识和原轮次标识补读。未匹配的子轮继续显示原记录。补读的终态不会补出缺失的中间活动。

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/execution/src/runtime/session/engine.rs`、`gen_table.rs`、`mailbox.rs`、`db.rs` | `SessionEngine`：领域无关 `AgentSession` 核心，管创建/雇佣（`hire`，支持 `cwd: Option<PathBuf>` 无目录启动）、下一轮（`next_round`）、插话（`steer`）、叫停（`stop`）、放走（`dismiss`）、把农机事件读成事实、结算一轮、静默检测、帮工 `/mcp` 钥匙、受 `loom` 验证的代次表 `SessionGenerationTable<V>`（[gen_table.rs](crates/execution/src/runtime/session/gen_table.rs)）与持久信箱 `session_mailbox`（`mailbox.rs`，按 `idempotency_key` 去重并支持消费前撤回）；重启时把在干活的会话记成打断；并发上限在 `RuntimeConfig`（`space_limit` 6、`per_repo` 3、`quiet_after` 240 秒），仅对工单受控会话计槽位 |
| `crates/execution/src/runtime/session/report.rs`、`runs.rs` | 一轮末尾的结构化汇报；每张工单的各轮 |
| `crates/execution/src/runtime/session/talk.rs` | 私聊会话：绑定频道的 `AgentSession`，在独立目录里一轮一轮答，答的话经 `SessionChat` 贴进私聊 |
| `crates/execution/src/runtime/session/workspace.rs` | 工作区直连对话会话（`open_workspace`、`close_workspace`、`send_workspace`、`respond_permission`、`respond_interaction`、`set_workspace_config`、`swarm_snapshot`、`read_child_transcript`、`session_title`）：作为 `controller: User` 的 `AgentSession` 统一落盘 `server.db` 的 `session` / `session_mailbox` / `session_event` 表，不占工单板并发上限、不进收件箱与像素农场 |
| `crates/execution/src/runtime/session/driver.rs`、`crates/server/src/agent/drive.rs` | 把工单指派的档案变成农机和启动参数（规矩、人设、记性、MCP） |
| `crates/execution/src/runtime/session/journal.rs` | 游标分页轨迹：每个会话的步骤落盘 `session_event` 表（按 `(session_id, seq)` 索引，实体位于 `crates/store-sql/src/db/entity/session.rs`），变化时每 300 毫秒推一次、每 1.5 秒刷盘；权限、交互提问与用量步骤立即刷盘 |
| `crates/execution/src/runtime/session/mod.rs` | 全部 `session.*` 端点（含 `list`、`get`、`event.list`、`stop`、`openWorkspace`、`closeWorkspace`、`send`、`respondPermission`、`respondInteraction`、`setConfig`、`childTranscript`、`compact`、`runCode`、`eval.create`、`approval.list`、`approval.resolve`），并提供 `issue.watch` / `session.watch` 订阅流（按 `SessionsSlice` 与事件驱动同步 `title` 与 `swarm` 增量）；不再保留平行的 `orchestrator.*` 端点与流式栈 |
| `crates/server/src/agent/mcp/mod.rs` | 帮工的 `/mcp` 门：JSON-RPC，令牌由工单板开帮工时签发（`Board::who` 认人），工具是农场的帮工工具（[工具](docs/subsystems/orchestrator.md)） |
| `crates/oar/src/` | 驱动各家农机：`claude.rs`、`codex.rs`、`acp/`（`mod.rs`、`turn_state.rs` 位打包原子状态机 `AcpTurnMachine`、`antigravity.rs`、`antigravity_db.rs`、`antigravity_swarm.rs`）、`sdk.rs`、`scripted.rs`；`record.rs`、`voyage.rs` 是 `oar-voyage/3` JSONL 记录流（内置农机在 `crates/agent/src/runtime/mod.rs`），`core.rs` 预留关闭态零开销的全局 `OarObserver` 钩子并支持 `TurnOptions { trace_id }` 透传（写入 `traceId`） |

## 模型和不变量

- **领域无关的 `AgentSession` 执行核（含常驻助手）**：所有受管会话（工单执行 `Board`、私聊对话 `Direct`、工作区直连对话 `User`、常驻助手 `Daemon`）统一建模为领域无关的 `Session`（`controller: SessionController`、`role: Option<AgentRole>`、`profile: Option<String>`、`cwd: Option<String>`、`policy: ExecutionPolicy`、`bindings: Vec<ContextRef>`）。常驻主助手作为 `SessionController::Daemon` 且 `cwd: None`（零目录约束）的内置 `vibevalley` `AgentSession` 在服务端启动时自动常驻，共用同一套 `session.*` 端点、轨迹与 `session.watch` 订阅流，零平行 `OrchestratorHost` / `orchestrator.*` 栈。执行核不要求必须绑定工单或频道，可 0 绑定自由启动；只有工单受控会话进入并发槽位、收件箱、像素农场与进度统计。
- **`Session` 与 `Run` 分开**：`Session` 是档案或工作区的持续执行现场，编号单调递增；`Run` 是一次触发到一次结束汇报；底层 oar 会话可在同一 `Session` 下更换。
- **在场阶段（`Session.phase`）**：`working`（可带 `quiet_since`）、`done`、`failed`、`resting`、`closed`。显式交回且没有待答问题才 `done`。
- **结构化交接（`issue_report`）**：帮工经 `/mcp` 的 `issue_report` 交状态、问题、`checks` 与 `answer`（`Board::report`）；一轮没交汇报就从它说的话里读问题。
- **统一持久信箱 `session_mailbox` 与被动上下文（`wakes: false`）**：工作区输入、私聊消息、工单评论与常驻助手频道投递（唤醒项 `MailboxSource::ChannelOrchestrator` 与非唤醒旁听项 `MailboxSource::PassiveContext`）均经 `session_mailbox`（按 `idempotency_key` 幂等去重，并记录 `source_message_id` 与部分索引，`pending` / `claimed` / `done` / `failed` / `withdrawn`）入队；`wakes: false` 的频道消息不再留在内存旁听队列，而是持久追加至 `MailboxSource::PassiveContext` 并在下一次 `wakes: true` 回合消费排空。频道消息删除时按 `source_message_id` 通过 `withdraw_mailbox_by_message` 统一撤回未领用的投递，重启可恢复。会话在干活时插进当前一轮，歇着时开下一轮，排队工单的话随派工一并交给帮工。
- **只读协作模式（`ReadOnlyReview` / `ReadOnlyCollaborator`）**：`RunMode` 区分 `Execution`、`Drafting`、`ReadOnlyAnswer`、`ReadOnlyReview` 与 `ReadOnlyCollaborator`。只读审查与只读协同会话以 `ExecutionPolicy::DirectCwd(ReadOnly)`、`PermissionMode::Plan` 及禁用写工具运行，不占用工单并发槽位、不推入 `Issue.assignments`、不覆盖主会话汇报结果，MCP 仅按模式放行读接口及对应裁决（`issue_review`）/发言（`channel_message_send`）工具。
- **并发上限**：全农场最多 6 个在干活的工单受控会话，单仓库默认 3 个；满了工单留在 `todo`（`stage: queued`），空出来按看板顺序补派；工作区直连会话（`controller: User`）与只读协作会话不占工单并发槽位。
- **无沙箱与各引擎默认权限的实际范围（本地工单帮工）**：本地工单帮工默认权限为 `PermissionMode::Bypass`，安全边界是主回环门只听 `127.0.0.1`：
  - **Claude Code**：以 `--allow-dangerously-skip-permissions` / `bypassPermissions` 运行，可在本机 cwd 与权限允许的任意路径执行工具与命令；
  - **Codex**：默认使用 `danger-full-access` 沙箱策略；
  - **ACP / Antigravity**：客户端按会话 `PermissionMode` 裁决工具权限，且 `InteractionRequested` 即使在 `Bypass` 模式下也绝不自动放行；
  - **自研 `vibevalley` 引擎**：文件工具（`read`/`write`/`edit`/`ls`/`find`/`grep`）默认经 `RootedPath` 限制在工作区 `cwd` 内（`Workspace::allow_outside = false`），`bash` 仍在工作区 `cwd` 启动 `/bin/bash -c`；服务端外部 MCP 工具 `exportToPath` 统一经 `RootedPath` 限制在 `<home>/exports/` 目录内。
  - 需要强隔离或远端算力时，可将角色或任务路由到经 `/api/v1/machine/ws` 接入的远程宿主机或一次性容器沙箱（`SandboxMachine`，见[执行层与运行机器](docs/subsystems/runtime.md)）。
- **多机器路由、无目录远端执行与断线续传**：角色（`Agent.machineId`）与任务（`Issue.machineId`）均可指定目标执行机器（省略时默认由控制面路由到本地 `local`）。控制面通过无锁 `MachineRegistry` 解析 `RuntimeRef`（`(machineId, runtimeId)`）：命中 `LocalMachine` 时沿进程内路径零开销执行；命中 `RemoteMachine` 时由远端 `vibevalley machine up` 在可选 `workdir` 或中性会话目录拉起引擎（不再维护服务端 worktree 协议）、通过本地回环代理将 `/mcp` 隧道回传控制面，并在 WebSocket 闪断重连后借带 `afterSeq` 的 `MachineSessionAttach` 无损补放事件而不中断正在运行的引擎进程。
- **工作区直连对话、Swarm 旁路与独立交互提问通道**：工作区直连会话（`controller: User`、`policy: DirectCwd` 或无目录 `SandboxDir`、0 绑定启动）复用同一套 `AgentSession`、`oar::Session`、`session_mailbox`、`session_event` 与 `oar-voyage/3` 记录流，不占工单板 `space_limit` / `per_repo` 并发配额，也不进收件箱与像素农场；关闭标签页时由原生壳直接调 `session.closeWorkspace` 确定性停机回收；会话内可切换模型、思考深度与权限模式（`Ask` / `AcceptEdits` / `Bypass` / `ReadOnly`），真实会话标题经 `Session.title` 与 `SessionsSlice` 实时同步，Antigravity Swarm 与子代理通过只读旁路（mtime 缓存 + `256 KiB` 尾部裁剪 + 防符号链接/路径穿越）按需暴露 `swarm` 状态与 `session.childTranscript`；其中 `InteractionRequested`（如 Antigravity 的 `interaction_*` 提问）进入 `WaitingReply`，**即使在 `Bypass` 模式下也绝不自动放行**。
- **会话向外发消息**：`Sessions::on_news` 订阅步骤与汇报中的记性；启动时在恢复中断轮之前挂上订阅，轨迹写入与记性落盘各自接收，会话不调用轨迹或记性服务。订阅同步完成，保持同一会话的步骤顺序。
- **会话、信箱与轨迹统一落库（4 表 + 共享序号）**：`work_session` 收拢为 4 张表——`session`（含内嵌的 `agent_session`、`base`、`run` 列）、`session_run`（含内嵌 `subagent_summary` 列）、`session_mailbox`（含 `source_message_id`）与 `session_event`，单调编号统一走共享 `seq_counter`（`crates/store-sql/src/db/entities/{work_session,shared}.rs`）；枚举和嵌套字段在读库边界解码，坏值使读取失败。流式草稿按 `(session_id, seq)` 与 `revision` 原地增长，不进 `SpaceState`。
- **异步调度与并发核约束**：全部 `session.*` 控制端点走 `Hub::on_async` 异步执行，避免阻塞响应线程；`SessionGenerationTable<V>` 在同一锁内分配单调代次号，防止旧代次会话泵误逐出新会话；ACP 驱动的 `AcpTurnMachine` 将 `replaying`、`abort_wanted`、`detached_continuation` 与 `in_flight_prompts` 收敛入单一 `AtomicU64` CAS，杜绝重复发射 `TurnFinished` 或后台尾流卡死（两处内核均通过 `just rust-loom` 穷举交错验证）。
- **重启**：开机时还在干活的会话那一轮记 `interrupted`，会话停在 `resting`，工单进 `stuck: interrupted`，用户点「继续」或再说话时接着做。

## 和谁打交道

- **工单**：同在 `Board` 里。
- **频道与投递路由（`channel`、`DeliveryRouter`）**：频道纯路由产出基于 `ParticipantId` 的 `channel_delivery`，提交后经 `PostCommitHooks` 推送 `Chat::subscribe_dispatches()`，由 `orchestration/delivery.rs` 的 `DeliveryRouter`（`KeyedLane<ParticipantId, _>`）经 `AgentAdapter` 统一投递给常驻助手、`IssueChat`（`Board::tell_message`）与 `SessionChat`（私聊拉起与席位清理）；会话动静经 `Outbox` 与 `ChannelEvent` 通知下游模块开串、贴汇报。
- **档案和农机、记性（`agent`、`memory`）**：开会话前经 `Drivers` 选农机、拼说明、召回记忆。

## 为什么这样

- **用 oar 驱动农机，不自己写各家协议的循环**：Claude Code、Codex、ACP 各有各的协议，oar 收成一个会话接口（事件、插话、关闭）。Antigravity 仅支持 `agy >= 1.5.0` 并收在 `oar/acp/` 枚举分支里，避免旧版 PyInstaller 与客户端白名单包袱，任务会话、私聊与工作区直连共享同一实现。
- **对话视图只在 Rust 折叠一次**：`session.watch` 先发 `History`（服务端对这段事件的 `ChatSessionProjection` 快照），之后每个轨迹事件发一个 `Event { event, delta }`；`delta`（`ChatProjectionDelta`）是可见步骤、信息流条目与工具条目三张表各自"从 `from` 起换成这些"的拼接，外加待办与遥测。服务端的 `ChatWatch`（[chat_watch.rs](crates/core/src/chat_watch.rs)）只从第一处变动的条目重组，不再每个事件全量重投影；桌面与移动端用同一个 `applySessionWatchEvent`（`@vibevalley/protocol/store`）摆放拼接，页面不折叠事件。随机事件序列的属性测试与共享金样 `crates/protocol/golden/chat_watch.json`（Rust 写、TS 读）守住"快照加逐个增量 = 同一批事件的整体投影"。轨迹页同理：实时事件只触发合批重读 `session.event.list`，`trajectory` 一律由服务端投影。模型和工具用时只在 [trajectory.rs](crates/core/src/trajectory.rs) 的 `waterfall_of` 里算：新的 `user/message` 在上一步的时刻收住模型段，模型在被问后 30 分钟以上才开口时从开口算起，轮与轮之间的空闲不计入。`summary` 是整段的合计，每个 `TrajectoryRunView.summary` 是这一轮自己的，瀑布图的每一轮带 `share`（占轨道宽度的比例，悬殊时开方压缩、短轮保底）。页面照搬这些值，只把 `share` 乘以自己的宽度；只有正在跑的一轮，工作日志按首步时刻走秒。
- **工具调用按它做的事呈现**：每个工具条目带 `preview`（`ToolPreview`，[tool_preview.rs](crates/core/src/tool_preview.rs)）：`Edit` / `MultiEdit` / `Write` / `NotebookEdit` 用调用自带的 old/new/content 拼成只含这一次改动的统一补丁并给出 ±行数与视图行数；`Bash` 一类命令读出 ANSI 颜色（SGR 前景、粗细，丢弃其他转义，裸 `\r` 重写本行）、`Exit code N` 退出码与后台 shell id，只保留最后 400 行；`Task` / `Agent` 给出任务简述。子 agent 的步骤经 `under` 链折进它的调用，成为一个 `ChatFeedItem::Subagent`（任务、默认折叠的步骤与计数、结果）；`ChatWatch` 从被改步骤所属的子 agent 组起重组，属性测试同时覆盖带子 agent 的随机序列。页面只渲染：工具调用默认一行（图标、动作、目标、±行数或退出码、时长），失败或正在输出的命令自动展开，补丁交给原生 `DiffView`，工作区整体 diff 退为次要按钮；权限卡经原生 `VvCore.permissionPreview` 显示命令行、补丁、路径或键值，不露原始 JSON。
- **会话遥测只有一份**：`SessionsSlice`、`session.list` 与 `session.get` 里的 `telemetry` 都是 `settled_session_telemetry` 的结果（整段轨迹的折叠，再按阶段补足：重试中至少计 `max(1, attempt)` 次重试，失败至少计 1 次错误）；不限轮次的 `session.event.list` 页的 `trajectory.telemetry` 也是整段日志的折叠，而不是这一页的。页面有会话就用会话的，没有（如空闲助手）才用页上的，不取两者的较大值。
- **工作区直连对话、私聊与工单统一复用领域无关 `AgentSession`**：不按场景拆平行进程管理器，也不用 `AgentRole::Worker` 伪装直连会话；所有会话共享 `Sessions`、`session_mailbox`、`session_event` 与 `session.watch`，通过 `controller`、`policy` 与 `bindings` 严格隔离上层消费者。
- **不做命令级权限确认，靠工作目录与回环监听划边界**：逐条批准会让帮工停在命令上等人，与无人值守冲突。
- **外部执行中断**。服务重启时，未结算的外部帮工轮次记为 `interrupted`。账本在同一笔事务中写入轮次的工作目录核对标记和会话的 `lastRun.needsReconciliation`。总览读取会话摘要。历史记录从 `issue.run.list` 读取该轮的 `needsReconciliation`。用户可核对工作目录和 Git 提交。重送同一条回复沿用原轮次。用户主动叫停的轮次保留普通中断状态。
- **工单串汇报**。服务在同一笔事务中结算输入、保存轮次和登记待发汇报。启动时 `IssueChat` 补投待发汇报。工单串按帮工标识和轮次标识去重。

## 还没做的

- MCP 连接观察：Rust 版从简，当前不在计划内。
- 实机已核验 `opencode 1.19.5`、`grok 1.0.92`、`kimi 2.3.2` 的零花费 ACP 握手与模型/模式协商（`claude 2.1.322`、`codex-cli 0.170.0` 同在宿主机可用）；`codebuddy`、`qwen`、`qoder` 本机未安装（仅覆盖离线回放），外部 CLI 的真实付费对话计费、配额扣减与跨版本恢复尚未在实网账户下完成。

## 怎么验证

- `crates/server/tests/issue_board.rs`、`crates/server/tests/issue_family.rs`、`crates/server/tests/multi_helper.rs`：开工、提问、失败、打断与续上、排队与上限、重启、静默、权限放行、自动只读审查、`@<agent>` 协同与单写锁交接，并通过 `TurnGate`（[support/mod.rs](crates/server/tests/support/mod.rs)）确定性卡住并放行帮工轮次。
- `crates/server/tests/session.rs`、`crates/server/tests/session/workspace.rs`：轨迹的流式步骤、子 agent 的步骤、落盘读回、`issue.watch` / `session.watch` 与工作区直连会话全链路（权限、交互提问、在线改配、重启续接、与工单板并发隔离）。
- `crates/server/tests/mcp.rs`：`/mcp` 帮工门。
- `crates/oar/src/tests.rs`、`crates/oar/tests/antigravity_acp.rs`、`crates/oar/tests/antigravity_swarm.rs`、`crates/oar/tests/live.rs`：各家农机、Antigravity ACP 与 Swarm 旁路（离线单元、模拟 stdio 协议测试、只读旁路边界测试及 `#[ignore]` 实机冒烟）。
