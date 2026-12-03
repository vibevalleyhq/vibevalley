# 命名

文件、目录、类型、函数、接口、表、词典键与测试标记均照本文命名。业务用词见 [用语表](docs/README.md#用语) 与 [code.md](docs/style/code.md#叫法)。

## 三条原则

1. **能区分**：把文件名换到另一模块仍成立即为坏名字（如 `rules.ts`/`utils.ts`）；好名字只在一处成立（`moves.ts`、`recall.ts`、`lease.ts`）。
2. **调用处正好够用**：不重复调用方前缀，缺上下文时补齐（具名导出写 `issueTitle`，服务方法写 `issue.edit`）。
3. **一词一义**：全仓一词只指一物、一物只用一词。起不出名字说明职责过宽，应先拆再命名。

## 选词与禁用空词

业务用业务词（`Issue`、`Session`、`moves`、`recall`），技术机制用直白工程词（`App`、`Router`、`Context`、`TaskGroup`、`LiveState`、`Outbox`、`StateFeed`、`Service`、`Storage`、`GatewayPorts`、`lease`、`breaker`、`cursor`、`relay`、`queue`）。以下空词由 `scripts/audit/file-names.test.ts` 拦截：

| 不用 | 换成 |
|---|---|
| `rules.ts`、`state.ts`、`data.ts`、`hooks.ts` | 按决策或所管对象命名：`due.ts`、`patrol.ts`、`report.ts`、`groups.ts`、`calendar.ts`、`lanes.ts`（概念解析合入概念文件如 `crates/core/src/refine.rs`） |
| `utils`、`helpers`、`common`、`misc`、`lib`、`text.ts` | 归属概念名，或下沉到共同依赖层；文本按用途命名（`digest.ts`、`mentions.ts`） |
| `XManager`、`XHandler`、`XUtil`、自造黑话 | 数据服务放 `crates/store-sql/src/service/`（`Service` / `<Domain>Service`）；深业务域用 `<domain>::Service`；基础模块用朴素单数名（`Storage`、`Setting`、`Provider`、`Repo`、`Game`）；组合根 `App`、路由门 `Router`、上下文 `Context`、工作树 `worktree` |

代码技术性质不进名字，由静态检查守住：`scripts/audit/ssot.ts`（`protocol-rules-import: 0`、`rust-mirror-fn: 0`）与 `vibevalley/page-layers`。仅有检查守住的约定位置例外：`prompts.ts`、`index.ts`、`packages/protocol/src/ui`（[契约](docs/subsystems/foundation.md#契约规则和数据库)）、`testing/` 与 `testing.ts`。

## 单数和复数

单个服务、模块、目录与依赖字段一律用单数；复数仅用于集合、计数、多项选项/配置（`HireOptions`、`BoardProps`、`VoiceSettings`、`Changes`）或返回列表的函数：

- **应单数**：`issue::Service`、`Storage`、`Repo`、`app.issue`、`ctx.service`、`crates/server/src/issue/`、`crates/store-sql/src/db/entity/<table_name>.rs`、`crates/server/src/fake/`（不用 `Issues`、`entities/`、`services/`、`fakes/`）。
- **用复数**：`issues: Vec<Issue>`、`issue.list`、`runsOf(session)`、`maxTasks`、内存容器 `Assignments`/`Deliveries`/`Trajectories`。

## 查询、命令与单位

| 意图 | 形状 | 例子 |
|---|---|---|
| 查询 / 判定 / 解析 / 校验 / 文案 / 预览 | `xOf`、`is/has/canX`、`parseX`、`xProblem`（无错 `""`）、`xText`、`previewX` | `channelOf`、`isClosed`、`parseSplit`、`cronProblem`、`quotaText`、`previewDelete` |
| 变更 / 建删 / 持久化提交 | 动词、`create`/`delete`（不用 `open`/`remove`）、`ctx.service` 返 `SliceMask` + `Outbox` + `ctx.mark_dirty` | `issue.edit`、`channel.create`、`agent.delete`、`SliceMask::BOARD` |

- 一个名字只答一个问题，不同行为不靠标签参数并成一处；命令不只返 `boolean`，应返结果或带原因的错误。
- 时长带单位（`stalePauseMs`，Rust 用 `Duration`）；时刻用 `At`（`createdAt`，`since`/`until` 不另加）。短回调可用单字母，导出与模块级写全。

## 代码、线上与存盘形状

| 对象 | 规则 | 例子 |
|---|---|---|
| 模块 / feature / 包 | 服务端顶层单数模块，前端 feature 同名，包名 `@vibevalley/<dir>`（`scripts/audit/catalog.test.ts`） | `crates/server/src/issue/`、`apps/mac/ui/features/issue`、`@vibevalley/protocol` |
| 文件 / 实体 / 组件 / 测试 | Rust 蛇形、TS 小驼峰、组件大驼峰、表实体 `db/entity/<table_name>.rs`、测试挨着被测文件 | `moves.ts`、`Board.tsx`、`artifact_version.rs`、`outline.test.ts` |
| 类型与撞名消歧 | 契约保留原名，业务主结构体 `<domain>::Service`，页面品牌 id `XId`，值集 `XValues` | `issue::Service`、`IssueId`、`IssueStatusValues` |
| 接口 / 动词 | `<模块>[.<名词>].<动词>`（`POST /api/v1/...`）；优先 `list`/`get`/`create`/`update`/`delete`/`previewDelete`/`set`/`toggle`/`start`/`stop` | `channel.message.send`、`issue.refine` |
| 表 / 词典 / testID / 分支 | 表 `<模块>[_<概念>]` 单数；词典 `<宿主>.<模块>.*`（共用放 `shared`）；`testID` 小写连字符；分支 `<类>/<主题>` | `channel_message`、`web.issue.boardLabels.lane.todo`、`route-missing`、`chore/repo-health` |

## 现有的双关与改名

新代码只用下表左列含义，右列改用独立名字并把旧名记入 `scripts/docs/stale-names.ts`（[地基](docs/subsystems/foundation.md#为什么这样)）：

| 词 | 保留含义 | 拆出改名 |
|---|---|---|
| `rules` | 测试金字塔规则层 | 业务纯函数按决策命名；lint 规则在 `oxlint-plugin.ts`；给 agent 的叫「规矩」 |
| `open` | 未了结形容词（`openQuestions`） | 新建改 `create`；上线改 `goLive`；会话投递改 `deliveriesOf` |
| `input` | 媒体输入（`media.input.*`） | 信封改 `envelope`/`EnvelopeContext`；提示改 `prompt` |
| `orchestrator` | 主助手职务（`AgentRole`、`isOrchestrator`） | 常驻 `isOnDuty`、雇来 `isHired`、位置 `isHosted`、频道成员 `orchestratorIn`（[角色](docs/subsystems/agent.md#模型和不变量)） |

已拆清：`voice.grant.*`/`voice.call.*`、`validate`（输入校验）、`voice.moss.verify`（试钥匙）、`check`（跑检查）。仅在不能区分、调用处不够用或成双关时改名；标识符用重构工具改，字符串/SQL/Markdown 逐处改。
