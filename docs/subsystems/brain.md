# VibeValley 自研 Agent

主助手与 `vibevalley` 环境的执行会话运行在 `crates/agent`：单向分层收拢三协议族模型路由（`OpenAICompat` / `Anthropic` / `Gemini`）、Durable SQL 持久引擎、类型化工具（含三层联网 Deep Search）、上下文压缩、QuickJS `codemode` 与 OAR 双向调度。

## 管什么，不管什么

| 管 | 不管（谁管） |
|---|---|
| 单对话与子任务树：三协议族路由/故障转移、六阶段状态机、崩溃恢复、插话/排队、压缩 | 供应商连接、场景策略与搜索配置（[AI 服务](docs/subsystems/provider.md)、[设置](docs/subsystems/setting.md)） |
| `TypedTool`（`Safe`/`Unsafe` 重放策略）、技能按需加载、MCP 客户端、任务图、内置验收与 OAR 委托 | 业务工具装配（`crates/server/src/agent/tool/`）、数据库记忆（[记性](docs/subsystems/memory.md)）、工单归属（[帮工](docs/subsystems/session.md)） |

## 在哪

| 位置 | 职责 |
|---|---|
| `crates/agent/brain/src/ai/`、`crates/agent/brain/src/core/` | 三协议族模型路由（`RoutedModelClient`）与六阶段状态机（`engine.rs`、`inbox.rs`） |
| `crates/agent/brain/src/durable/`、`crates/agent/brain/src/compaction/` | `SqlStorage` 持久引擎、任务图恢复与上下文压缩 |
| `crates/agent/brain/src/tools/`、`crates/agent/brain/src/extensions/`、`crates/agent/brain/src/codemode/` | 编码/只读/联网工具、权限/预算/验收/子代理/OAR 扩展与 QuickJS 沙箱 |
| `crates/agent/brain/src/resources/`、`crates/agent/brain/src/eval/` | 技能扫描、上下文文件、`MCP` 客户端与 L2/L3 评测套件 |

## 六阶段状态机与路由

```mermaid
flowchart LR
  Input["User / Steer / FollowUp"] --> Prep["1. prepare"]
  Prep --> Gen["2. generate (RoutedModelClient)"]
  Gen --> Disp["3. tool_dispatch (Safe / Unsafe memo)"]
  Disp --> Join["4. tool_join"]
  Join -->|"steer pending"| Prep
  Join --> Yield["5. yield_check (Grader / Budget)"]
  Yield --> Follow["6. follow_up_check"]
  Follow -->|"queued"| Prep
  Follow -->|"done"| End["Turn Settled"]
```

## 模型和不变量

- **单向分层与零回引**：`crates/agent` 内部严格单向依赖，且 `vibevalley_oar` 零依赖 `crates/agent`；实验特性（`codemode`/`tree_branch`/`oar_delegate`）受 `ExperimentFlags` 门控。
- **三协议族故障转移**：`RoutedModelClient` 按「档案显式模型 → 场景覆盖 → 场景主选 + fallback 链 + DeepSeek 兜底」尝试，保留 `reasoning_content`；联网工具（`web_search`/`web_fetch`/`deep_search`）经 `SearchResolver` 校验 SSRF。
- **确定性崩溃恢复**：`generate` 落盘 `nextPhase` 避免重复外呼；`Safe` 工具受 `restart_limit` 保护并复用 `memo["output"]`；`Unsafe` 工具写 `memo["started"]` 后不重放，附 `git status --short` 交模型决策；取消按先子后父传播。
- **OAR 对称委托与能力隔离**：Agent 可经 `OarExtension` 派生外部环境，费用计入父树预算并受目录写互斥约束；`phase_run` 按中断恢复/会话复用/取消/失败/轮次收尾拆分阶段，异步错误显式记录日志不静默吞错（风险分 `360 -> 141`，吞错 `13 -> 0`）；底层 `crates/agent/oar` `CoreState` 按 `CompactionState` 枚举与生命周期/录制/计费/追踪正交子结构拆分，编译期消除非法压缩组合（状态位宽 `15 -> 0`，LCOM4 `2 -> 1`）。主助手管业务与联网，执行会话管编码与 `/mcp`，子代理不嵌套。
- **内置无工具验收（Grader）**：带验收条件的工单轮末以独立无工具会话 JSON 评审，缺项回同轮（默认最多 3 次），超预算先存证据暂停、上调额度后复用证据续评。

## 为什么这样

- **Durable SQL 替代平铺 JSONL**：崩溃恢复、子任务树与压缩事务可一致落盘，扩展经统一 `Extension` 挂载。
- **三协议族收拢 + 联网独立于模型**：13 家供应商共用三套驱动，任意对话模型复用同一套 Deep Search。

## 还没做的

- 按档案 `toolsets` 分配工具、主助手加载技能：`#52`。
- 真 DeepSeek 模型在 `soft_tokens`/`hard_tokens`/`ContextOverflow` 下的实网压缩验收。

## 怎么验证

- `cargo test -p vibevalley-agent`、`cargo test -p vibevalley-oar`、`just rust-health --crate agent`、`just rust-health --crate oar`。
