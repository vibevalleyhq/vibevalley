# VibeValley 文档

VibeValley 是纯 Go 1.27 + MyGo 原生 AI 编码工作台，外层穿着像素江南农场的皮（[概念](concepts.md)）。这里写现在怎么用、怎么开发、系统怎么工作；未上线的规划与待办见 VibeValley Issue 看板，已沉淀的设计与取舍在各篇子系统文档，文档规范与预算见 [docs/AGENTS.md](AGENTS.md)。

先读：

| 文档 | 讲什么 |
|---|---|
| [guide.md](guide.md) | 教程：派第一张工单，看着它干，完成它，处理冲突和失败，管住花费 |
| [development.md](development.md) | 教程：本机跑起来（MyGo 桌面端、独立服务端、CLI、灵动岛），检查和测试，改契约与表，发版 |
| [concepts.md](concepts.md) | 概念：实际是什么，农场怎么画它们 |
| [architecture.md](architecture.md) | 架构：分层、核心状态、事件流、接口和存储。改 `cmd/`、`internal/`、`kit/` 之前读 |

子系统（`subsystems/`，从架构的角度写一个子系统沉淀下来的样子，[怎么写](subsystems/README.md)）：

| 文档 | 内容 |
|---|---|
| [issue.md](subsystems/issue.md) | 工单：模型、状态流转和派活、验收、完成与交付、定时任务 |
| [pull.md](subsystems/pull.md) | PR 与分支发布：分支预检与推送、GitHub PR / GitLab MR、状态轮询与快照 |
| [session.md](subsystems/session.md) | 执行会话：Session 和 Run、工作区、经 `kit/oar` 开会话、`/mcp`、轨迹、额度和上限 |
| [runtime.md](subsystems/runtime.md) | 执行层与运行机器：`Machine`、`LocalMachine`、`RemoteMachine`、`MachineRegistry` 与 `/api/v1/machine/ws` |
| [repo.md](subsystems/repo.md) | 仓库：工作目录、worktree、检查、本地合并、GitHub 检测、提交统计 |
| [note.md](subsystems/note.md) | Note：3+1 原语（`doc`、`base`、`canvas`、`media`）、目录化存储、`PageTree`、多维表 `Base`、双向图谱与 `kit/crdt` 协同 |
| [channel.md](subsystems/channel.md) | 频道：默认频道、私聊、消息和事件、工单串、纯受众与环路刹车、持久投递 |
| [brain.md](subsystems/brain.md) | 自研 Agent（`pkg/agent`）：模型请求、循环、对话、压缩、工具、技能、记忆与持久任务 |
| [plugin.md](subsystems/plugin.md) | 插件与两工具渐进网关：`vv_list_tools` + `vv_call_tool`、`moejs` TS/JS 能力沙箱、热重载与全 Agent `/mcp` 暴露 |
| [browser.md](subsystems/browser.md) | 浏览器操控（`pkg/browser`）：纯 Go CDP 驱动、AX 短引用快照、代数防误点与防自打穿 SSRF 围栏 |
| [computer.md](subsystems/computer.md) | 桌面操控（`pkg/computer`）：纯 Go `purego` 键鼠/截图驱动、`[0..1000]` 归一化坐标、应用围栏、密码熔断与急停开关 |
| [orchestrator.md](subsystems/orchestrator.md) | 主助手：收什么话、现状、工具与资源读取、巡查与评测 |
| [memory.md](subsystems/memory.md) | 记忆：想起、记下、主动查与外部来源 |
| [voice.md](subsystems/voice.md) | 语音：实时语音通话与人设设置 |
| [attachment.md](subsystems/attachment.md) | 附件：按 SHA-256 内容寻址落盘存一次；消息、媒体结果和媒体库共用 |
| [setting.md](subsystems/setting.md) | 设置：`settings.json`、配置和环境变量、密钥与脱敏 |
| [provider.md](subsystems/provider.md) | AI 服务：供应商连接、模型目录、默认用途、凭据与配置版本 |
| [media.md](subsystems/media.md) | 媒体和媒体库：生图与语音任务、本机输入、独立下载与安全校验 |
| [game.md](subsystems/game.md) | 游戏：账本、金币和成就、等级、空地和特效 |
| [core.md](subsystems/core.md) | 核心状态：单一存储与 6 路不可变切片、`StateFeed`、收件箱、SSE 流和接口权限 |
| [kit.md](subsystems/kit.md) | 基础组件包（`kit/*`）：零业务依赖的通用原语（`core`、`db`、`cache`、`net`、`ui`、`pixel`、`motion`、`oar` 等） |
| [foundation.md](subsystems/foundation.md) | 地基：Go 1.27 模块边界、零 CGO、边界一次解码、强类型协议、SQLite/PG 存储与测试分层 |
| [app.md](subsystems/app.md) | 客户端：MyGo 原生桌面端/移动端（`cmd/vibevalley`、`cmd/vibevalley-mobile` + `gui/`）、内嵌服务端、VDP 与 `apps/island` 灵动岛 |
| [farm.md](subsystems/farm.md) | 农场的皮：纯 Go `gui/engine` 3D Low-Poly 赛博江南机房院落、地块状态与小人过桥寻路 |
| [agent.md](subsystems/agent.md) | 队友档案与环境：角色模板、环境探测与清单、技能书 |
| [process.md](subsystems/process.md) | 工程流程：双层 SSOT、`cmd/ward` 治理门禁（`guard`/`modernize`/`doctor`/`docs`）、Skills、写作规范与素材同步 |

查的东西（`reference/`）：

| 文档 | 讲什么 |
|---|---|
| [concept-map.md](reference/concept-map.md) | 概念在各层的名字：农场里、界面、协议、HTTP、服务端、存储、`kit/oar` |
| [capabilities.md](reference/capabilities.md) | 服务端接口能力与调用权限参考 |

设计系统与界面架构（`design/`）：

| 文档 | 讲什么 |
|---|---|
| [design/README.md](design/README.md) | 设计系统全景：工作台与像素农场双皮职责、渲染载体与分篇索引 |
| [01-philosophy-and-tokens.md](design/01-philosophy-and-tokens.md) | 设计哲学与令牌体系：判断准绳、色阶与语义四色、圆角边框阴影、字体图标梯级与动效曲线 |
| [02-atomic-components.md](design/02-atomic-components.md) | 基础原子组件与交互控件：按钮、表单、开关、状态标签、弹窗表格分栏与外壳组件 |
| [03-conversation-and-work-streams.md](design/03-conversation-and-work-streams.md) | 会话核心流、工单板与运行轨迹：频道排版、Composer 斜杠与提及、看板与额度 |
| [04-motion-and-pixel-rendering.md](design/04-motion-and-pixel-rendering.md) | 动效物理学、3D Low-Poly 农场渲染与光影系统：`gui/engine` Flat Shading、昼夜光照与寻路 |
| [05-audiovisual-and-artifacts.md](design/05-audiovisual-and-artifacts.md) | 视听多媒体、Note 笔记与终端交互：独占音频、媒体库灯箱、分栏与 Diff/终端链接 |
| [06-desktop-architecture-and-topology.md](design/06-desktop-architecture-and-topology.md) | 桌面架构、全页面清单与状态机拓扑：MyGo 宿主、路由清单、显式 FSM、快捷键与容灾 |
| [07-engineering-config-and-assets.md](design/07-engineering-config-and-assets.md) | 工程配置、跨平台接口与资产管线：MyGo 桌面桥接、素材同步管线与验收基线 |
| [08-agent-ui-guide.md](design/08-agent-ui-guide.md) | AI Agent UI 开发与审查指南：组件选型、样式与状态约束及提交前核对清单 |

怎么写（`style/`）：

| 文档 | 讲什么 |
|---|---|
| [module-design.md](style/module-design.md) | 架构、模块边界与测试设计：责任和边界、类型驱动与进门解码、显式状态、错误契约与测试证据 |
| [go-concurrency.md](style/go-concurrency.md) | Go 并发、零 CGO 与 MyGo 线程规范：`TaskGroup`、锁边界、`StateFeed` 不可变发布与 UI 主线程纪律 |
| [code.md](style/code.md) | 代码：格式、叫法、注释写什么不写什么 |
| [naming.md](style/naming.md) | 命名：名字站在领域的视角，不用的名字，文件、代码、接口、表与词典键的形状 |
| [writing.md](style/writing.md) | 文字：写什么、删什么，词和格式怎么写；文档、Issue、skill、提交说明、注释和回复都用 |

## 用语

叫法分两张表。下面这张是活本身的叫法：工作台、命令行、主助手、工具和提醒都用它，中文界面用左边一列，英文界面用 English 一列。「不用」一列只管对用户说的话：中文界面不用其中的词，英文界面不用其中的英文词，English 一列里有的照用；代码和讲服务端的文档照「代码里」一列和实际的概念来（[concepts.md](concepts.md)），代码里碰到「不用」里的词，只有指的是这一行的东西才算错。带括号说明的词只在那个意思上不用，「（中文界面）」的只在中文界面不用。界面上的字写在词典里（`locales/zh-Hans.json`、`locales/en.json`），经 `make i18n-gen` 生成 `locales/catalog_gen.go` 并由 `make i18n-check` 校验。农场把这些画成种地，种地的词在[第二张表](#农场的皮)，只在农场的画面和游戏里用。

| 叫法 | English | 代码里 | 不用 |
|---|---|---|---|
| 主助手 | assistant | orchestrator（角色是 `orchestrator` 的档案） | 管家（指这个角色时）、manager、工头（指主助手时）、主 agent |
| 执行会话 | helper | `Session`（[concepts](concepts.md)） | 工人、子 agent、worker、执行（指执行会话时）、帮工（中文界面） |
| 在场 | here | `Session.hired`（核心状态里雇来的会话） | 地里 |
| 一轮 | a round of work | `Run` | 一次干活、turn（指一轮时） |
| 队友 | teammate | agent（`Agent`） | 专家、帮工档案、档案（中文界面） |
| 环境 | environment | runtime（`RuntimeInfo`） | 引擎、harness、runtime（中文界面）、农机（中文界面） |
| 工单 | ticket | issue（`Issue`） | job、ticket（中文界面）、任务（中文界面，指工单时） |
| 笔记 | note | note（`Note`，原语 `doc`、`base`、`canvas`、`media`） | 作品、稿子、草稿（指笔记时）、产出、Artifact（中文界面） |
| 项目 | project | repo（`RepoSummary`） | 一块地（指农场皮肤外）、工作区（指项目导航时） |
| 空间 | space | `SpaceState`；目录是 `work_root`（`VIBEVALLEY_WORK_ROOT`） | 世界、全图 |
| 宿主 | host | `Config.home`（`$VIBEVALLEY_HOME`） |  |
| 并发上限 | spot | `Config`（配置 `repo.max_sessions`）、`Session.room`；每个环境另有 `maxWorking` | 并发位、空地、空位（中文界面） |
| 角色模板 | profile template | `AgentTemplate`（`agent.template.*`） | 种子、预设 |
| 工单模板 | ticket template | issue template（`IssueTemplate`、`repo.template.list`） | seed |
| 阶段 | what it is doing | phase（`Session.phase`） | 状态（指阶段时） |
| 核心状态 | core state | `SpaceState` |  |
| VibeValley | VibeValley | 服务端、整个系统 | 农场（指系统时） |
| 事实 | fact | `Fact` | patch |
| 改动 | changes | `Changes`（`issue.diff.get`） | 差异、PR 详情、收成清单 |
| 完成 | complete | 动作 `complete`；任务挪到 `done`（已完成） | 收获、合并（指完成时：合并只是交付的一种） |
| 取消 | cancel | 动作 `close`；任务挪到 `canceled`（已取消） | 收工（指取消时：那是执行会话离开） |
| 关上 | closed | `is_closed`：`done` 或 `canceled` |  |
| 聊清楚、安排活、完成 | talk it through, get it worked, finish | 任务的 `backlog`；`todo`、`in_progress`；`in_review` 到 `done` |  |
| 验收 | review; pass, send back | `Issue.review`（`issue.review`；打回是带话挪回待办，`reject`） | 审核 |
| 验收意见 | review note | finding（`Issue.findings`） | 草（农场的皮里用） |
| 验收标准、验收表 | acceptance standards, acceptance table | 验收表的行（`Issue.acceptanceNoteId` 指向的 Base；`AcceptanceCheck`、`AcceptanceResult`、`AcceptanceProgress`） |  |
| 问题 | question | questions（`Issue.questions`、`Question`） | 缺肥 |
| 轨迹 | trajectory | `SessionEvent`（服务端由 `Journal` 记，界面由 `Trajectory` 画） | 干活过程、日志（指轨迹时）、trace |
| 记忆 | memory | memory（`Memory`） | 记忆库、记性（中文界面） |
| 技能 | skill | skill（`Skill`） | 插件（指技能时） |
| 人设 | persona | `persona.md`、`PersonaMode` |  |
| 子代理 | subagent | subagent | 帮手（中文界面，指子代理时） |
| 待办清单 | todo | `Todo`（工具 `todo_add`、`todo_update`、`todo_list`） | 自己的任务（中文界面） |
| 父工单 | parent issue | `Issue`（有子工单） | 计划图、TaskGraph、父任务（中文界面） |
| 子工单 | child issue | `Issue`（带 `parent`、`blockedBy`；拆单输入为 `IssueChildDraft`） | Task、步骤状态机、子任务（中文界面） |
| 派活 | dispatch | hire（`Issue.hire`、事实 `FactSessionChanged`） |  |
| 派工关联 | assignment | `Assignment`（`Issue.assignments`） |  |
| 执行器 | executor | `RuntimeDriver`（角色经 `kit/oar` 开会话） |  |
| 起草 | refine | refine（`refine`、`refinement_brief`） |  |
| 用户 | user | user（`User`、`ParticipantId`） | 主人、owner |
| 默认频道 | the farm chat | 默认频道（`default_channel`） | 群（指默认频道时）、田头（中文界面） |
| 私聊 | direct message | direct | 私信 |
| 和执行会话私聊 | talk | `Channel.direct`、`Session.channel` |  |
| 频道 | channel | channel（`Channel`） | 对话（指频道导航时）、群（指频道时）、群聊 |
| 话题 | thread | thread | 子频道、串（指话题时） |
| 附件 | attachment | `Attachment`（`attachment` 表） |  |
| 媒体库 | library | `Library`（`media_library_item` 表） | 媒体（指这一页时）、素材库（中文界面） |
| 工作区 | working folder | `Worktree`（`workdir`） | 工作目录（中文界面） |
| 定时任务 | scheduled task | cron（`Cron`） | 定时（指定时任务时）、schedule（指定时任务时）、recurrence |
| 收件箱 | inbox | `InboxItem`（`InboxSlice.items`，服务是 `Inbox`） | 通知（指收件箱时）、来电（农场的皮里用）、Inbox（中文界面，指收件箱时） |
| 提醒 | notice | `Core.notice`、`NoticeLevel`（事件流里是 `LiveEventNotice`） |  |
| 通话 | call | `VoiceCall`（`voice.call.*`） |  |
| 花费 | spending | `Spent`、`RuntimeQuota` |  |

### 农场的皮

农场把上面的东西画成种地。这些词只在农场的画面（`gui/pages/farm/farm.go`、`gui/engine/`）和游戏（`internal/server/domains/game.go`、账本、成就）里用，任务的状态、动作、拒绝、提醒、工具和主助手的话都不用。地长什么样见 [农场的皮](subsystems/farm.md)。

| 农场里 | English | 实际是 | 代码里 |
|---|---|---|---|
| 地 | plot | 一个任务（开 worktree 的代码任务带一个 worktree）；院里的空位是这个仓库的并发上限 | `FarmView.plots` 按任务的 id 做键 |
| 种子袋 | seed bag | 待办（排队等并发上限的任务） | `todo`、`queued_at` |
| 播种袋里的种子 | seeds | 任务模板 | `IssueTemplate` |
| 播种、发芽、长叶 | sow, sprout, leafy | 处理中 | `in_progress`，执行会话 `working` |
| 开花 | flowering | 等你看 | `in_review`，执行会话 `done` |
| 缺肥（地干裂）、施肥 | dry, water | 等你回答、回答 | `questions` |
| 草、除草中 | weeds, weeding | 验收意见、带着意见再修一轮 | `findings` |
| 收获 | harvest | 完成（收之前看改动） | 动作 `complete`、`Changes` |
| 麦茬 | stubble | 已完成 | `done` |
| 仓库 | warehouse | 合进主分支或 PR 合了的任务 | `delivered`：`merged`、`pull_request` |
| 图纸桌 | issue board | 工单 | `Issue` |
| 一季庄稼 | a crop | 一轮 | `Run` |
| 地里 | in the field | 在场的执行会话 | `Session.hired` |
| 帮工 | helper | 在农场地里干活的执行会话 | `Session.hired` |
| 来电 | call | 收件箱里的一件 | `InboxItem` |
| 农机、农具 | machine, tools | 环境 | `RuntimeInfo` |
| 田头 | the farm chat | 默认频道 | `default_channel` |
| 记性 | memory | 记忆 | `Memory` |
| 空位 | spot | 并发上限 | `Config`（`repo.max_sessions`）、`maxWorking` |
| 技能书 | skill book | 技能 | `Skill` |
| 账本 | ledger | 值得记的事；金币、连胜、成就由它折出来 | `LedgerEntry`（家目录的 `ledger.jsonl`） |
| 成就 | achievement | 从账本折出来的里程碑 | `Achievement` |
| 等级 | level | 一共提交了多少次 | `CommitCount`、`FarmView.level` |
| 农场 | the farm | 这张皮本身（`/farm` 的像素农场）；说系统时是 VibeValley | |
