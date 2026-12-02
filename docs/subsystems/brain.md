# VibeValley 自研 Agent

主助手与 `vibevalley` 环境的执行会话运行在 `crates/agent/src`。该 crate 单向分层收拢三协议族模型路由（`OpenAICompat` / `Anthropic` / `Gemini`）、Durable SQLite 持久引擎、类型化工具（含三层联网 Deep Search）、上下文压缩、扩展与内置 OAR 环境；终端经 `vibevalley chat` 对话。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 单对话与子任务树：模型路由、编码与联网工具、SQLite 转写、六阶段状态机、断点续跑、插话/排队、压缩 | 供应商连接、场景策略与搜索引擎配置（[AI 服务](docs/subsystems/provider.md)、[档案和农机](docs/subsystems/agent.md)、[设置和配置](docs/subsystems/setting.md)） |
| `TypedTool` / `Tool`（`ReplayPolicy::Safe \| Unsafe`）、技能按需加载、MCP 客户端、任务图、扩展与 OAR 双向调度 | 业务工具（`crates/server/src/agent/tool/`）、数据库记忆（[记性](docs/subsystems/memory.md)）、输入投递与工单归属（[助手](docs/subsystems/orchestrator.md)、[帮工](docs/subsystems/session.md)） |

## 在哪

`crates/agent/src/` 按单向依赖分为 12 个模块（下层不应回引上层，`vibevalley_oar` 零依赖本 crate）：

| 位置 | 职责 |
|---|---|
| `crates/agent/src/ai/` | `ModelClient`、`OpenAiCompat`（11 种 `OpenAiDialect`）、`Anthropic`、`Gemini`、`RoutedModelClient`（多目标故障转移/熔断、`reasoning_content`/`reasoning_effort`、429/5xx 退避、`CancelToken`）、`models.rs` 动态价目表 |
| `crates/agent/src/durable/` | [`StorageBackend`](crates/agent/src/durable/storage/mod.rs)（`SeaOrmStorage` SQLite/PG、`MemoryStorage`、`JsonlStorage`）、[`conformance`](crates/agent/src/durable/conformance.rs)、[`telemetry.rs`](crates/agent/src/durable/telemetry.rs)（`pi.durable.*`）、[`graph.rs`](crates/agent/src/durable/graph.rs)（`TaskGraph`）、[`export.rs`](crates/agent/src/durable/export.rs)（JSONL/`at_seq` 导出）、`Scheduler`（恢复、`abort_tree`、`restart_limit`）、`fork_conversation`、`tx.compact` |
| `crates/agent/src/core/` | `engine.rs` 六阶段状态机与 Effect Sandwich；`doc.rs`；`inbox.rs`（`WhenBusy::{Steer, Queue, Reject}`）；`pipeline.rs`（`tool_call_id` 配对）；`extension.rs` |
| `crates/agent/src/tools/` | `TypedTool` / `TypedToolAdapter` / `ToolOutput`；`coding_tools`（`read`/`write`/`edit`/`bash`/`grep`/`find`/`ls`）；`read_only_tools`；`web_tools`（`web_search`、SSRF 防护 `web_fetch`、`deep_search`） |
| `crates/agent/src/compaction/` | `LlmSummarizer`、`Engine::compact_manual`（`session.compact` / `RunsPage`）、CJK token 估算、`FileOpsDoc`（`pi.file_ops`）与过期 `base_head` 丢弃 |
| `crates/agent/src/resources/` | 技能（`skills.rs`：`default_skill_dirs`/`scan_skills`/`LoadSkill`）、上下文文件（`prompts.rs`：`AGENTS.md`/`CLAUDE.md`）、[MCP 客户端](crates/agent/src/resources/mcp/client.rs) |
| `crates/agent/src/codemode/` | QuickJS 确定性沙箱（步数/内存/输出限额、虚拟时钟、`memo` 重放）；`Engine::run_codemode_script` 暴露 `session.runCode` |
| `crates/agent/src/extensions/` | `governance.rs`（权限门禁）、`budget.rs`（`tree_spend`）、`grader.rs`（独立只读验收）、`memory.rs`（`MemoryPort`）、`todo.rs`（`TodoDoc`）、`subagent.rs`（`SpawnAgent`）、`oar.rs`（`oar_*`）、`codemode.rs`（`RunCode`） |
| `crates/agent/src/experiments/`、`harness/`、`runtime/` | `ExperimentFlags { codemode, tree_branch, oar_delegate }`（默认全关）；`Harness`/`SharedExecution`/`Workers`/`StandIn`；`vibevalley` 环境（`worker:<session>` 跑在 `execution.db`） |
| `crates/agent/src/eval/` | [`trace.rs`](crates/agent/src/eval/trace.rs)（轨迹/HTML）、[`profile.rs`](crates/agent/src/eval/profile.rs)、[`grader.rs`](crates/agent/src/eval/grader.rs)、[`replay.rs`](crates/agent/src/eval/replay.rs)（L2 重放）、[`suite.rs`](crates/agent/src/eval/suite.rs)（L3 `EvalRunner`）、[`stats.rs`](crates/agent/src/eval/stats.rs)（`pass@k`/`pass^k`） |
| `crates/server/src/agent/orchestrator/{mod.rs,mcp.rs}`、`crates/cli/src/domains/collab/chat.rs`、[`vibevalley_eval.rs`](crates/cli/src/bin/vibevalley_eval.rs) | 主助手（共享 `execution.db`，按档案复用 MCP 连接）；`vibevalley chat`；可选 `vibevalley-eval`（`--features eval`） |

## 模型和不变量

- **三协议族路由与联网检索**：`Setting::resolve_routed_plan` 将 13 家供应商映射为 `OpenAiCompat`/`Anthropic`/`Gemini`，允许同适配器多连接。`RoutedModelClient` 按 ① 档案显式 `<连接>/<模型>` → ② 场景主选覆盖模型 → ③ 场景主选 + `scene_policies.fallbacks` + DeepSeek 兜底顺序尝试，原样转发 `effort` 并保留 `reasoning_content`。连接验证即时调用 `register_dynamic_price` 更新动态价目。`web_search`/`web_fetch`/`deep_search` 经 `SearchResolver` 读取 `SearchSettings`（`auto`/`tavily`/`exa`/`brave`/`bocha`/`searxng`）并校验 SSRF。
- **六阶段状态机与崩溃恢复**：按 `prepare` → `generate` → `tool_dispatch` → `tool_join` → `yield_check` → `follow_up_check` 推进。`generate` 落盘 `nextPhase` 后跳过重复请求；`Safe` 工具重跑受 `restart_limit`（默认 5）保护，已写 `memo["output"]` 直接复用；`Unsafe` 工具写 `memo["started"]` 后不重放，附 `git status --short` 交模型检查；`steer` 在 `tool_join` 为未执行工具补 `skipped due to user steering` 后回 `prepare`，`follow_up` 在 `follow_up_check` 升为下一轮；`spawn_agent` 恢复沿用 `subagent:*` 与 `owner_task_id`，取消先子后父；`oar_run` 写 `memo["turnStarted"]` 后不重发 prompt；`pi.codemode` 跳过已 `memo` 调用；`compaction` 丢弃过期 `base_head`，支持手动压缩的环境由 `RuntimeSpec::manual_compaction` 单源定义（经 `RuntimeCapability::Compact`/`CodeMode` 暴露）；`yield_check` 写 `pi.verdict` 后复用判定；`StandIn` 在扩展未重连时保留签名并返回明确错误。
- **MCP 连接与权限**：连接与请求限时 120 秒，取消单次调用不影响同连接其余工具，最后持有者释放后关闭标准输入并回收子进程；主助手按档案复用连接，`disallowedTools` 不进入工具列表。
- **OAR 双向对称与宿主能力**：人经 `vibevalley-oar::Registry` 驱动环境；开启 `OarExtension` 后 Agent 可经 `oar_list`/`oar_run`/`oar_steer`/`oar_stop` 派生外部环境，外部 `Usage.cost_usd` 计入父树预算，受 `allowed_runtimes`/`allowed_workdirs`/`max_concurrent`/`max_depth` 与同目录写互斥约束。主助手与 `vibevalley` 默认挂载 `CodeModeExtension`。能力分工：主助手具业务与联网工具、技能在 `<home>/agent/<id>/skills`；执行会话具 `/mcp` 业务、编码（Plan 模式仅只读）、联网、任务图与 `spawn_agent`，技能在 `~/.agents/skills`/`~/.claude/skills`/`<工作区>/.agents/skills`；子代理仅具编码与任务图，不嵌套。技能提示仅列名字与 ≤ 160 字简介，`load_skill` 才读正文；`todo_add|update|list` 在 `vibevalley.todo` 原子维护 DAG。
- **内置执行会话验收**：带验收条件的工单轮次结束时，服务端核对归属并拼装工单、汇报、Git 改动与 Artifact（上限 16,000 字符，超限截断），交无工具独立会话以 `ResponseFormat::JsonObject` 评审（[输入边界](crates/server/src/agent/orchestrator/execution.rs) · [评审扩展](crates/agent/src/extensions/grader.rs)）。未通过则缺项回同轮（默认最多 3 次），仍有缺项记轮次失败；执行会话提问或阻塞时先等用户回答。评审受预算约束：先存证据，超额暂停，上调额度后沿用原证据续评，已落盘回复重启直接复用（[服务端回归](crates/server/tests/orchestrator/grading.rs)）。

## 为什么这样

- **Durable SQLite + 单向分层**：替代平铺 `conversation.jsonl` 与耦合循环，扩展经 `Extension`/`DocSpec` 接入且不污染边界。
- **反转 OAR 依赖与三协议族收拢**：`vibevalley_oar` 不依赖 `vibevalley_agent`，实验能力由 `ExperimentFlags` 按需挂载；13 家模型共用三套协议驱动与重试逻辑。
- **联网检索独立于模型供应商**：`SearchResolver` 允许任意对话模型复用同一套 Deep Search 工具。

## 还没做的

- 按档案 `toolsets` 分配工具、主助手加载技能：`#52`。
- 真 DeepSeek 模型在 `soft_tokens`/`hard_tokens`/`ContextOverflow` 阈值下的实网压缩验收。

## 怎么验证

- `crates/agent/src/tests.rs`、`tests/crash_recovery.rs`、`tests/oar_codemode.rs`、`tests/runtime.rs`、`tests/mcp.rs`、`tests/codemode_parity.rs`、`tests/durable_parity.rs`、`tests/storage_conformance.rs`、`tests/eval_harness.rs`：单测、九类崩溃恢复、OAR/CodeMode、内置环境与评测回归。
- `crates/cli/tests/cli.rs`、`crates/server/tests/orchestrator.rs`：CLI 评测导出重放与脚本主助手回归。
