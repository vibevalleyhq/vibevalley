# 命名

文件、目录、类型、函数、接口、表、词典键与测试标记均照本文命名。业务用词见 [用语表](../README.md#用语) 与 [code.md](code.md#叫法)。

## 三条原则

1. **能区分**：把文件名换到另一模块仍成立即为坏名字（如 `rules.go`/`utils.go`）；好名字只在一处成立（`live_sessions.go`、`unfurl.go`、`remote.go`）。
2. **调用处正好够用**：不重复包名前缀（Go 惯例：`storesql.NoteService` 而非 `storesql.StoreSQLNoteService`）。
3. **一词一义**：全仓一词只指一物、一物只用一词。起不出名字说明职责过宽，应先拆再命名。

## 选词与禁用空词

业务用业务词（`Issue`、`Session`、`Note`、`Channel`），技术机制用直白工程词（`App`、`Router`、`TaskGroup`、`Outbox`、`StateFeed`、`Storage`、`Bridge`、`Gate`）。避免 `utils.go`、`helpers.go`、`common.go`、`misc.go`、`XManager` 等空洞命名，按所管对象或职责直接命名。

## 单数和复数

单个服务、包、目录与依赖字段一律用单数；复数仅用于集合、切片、多项选项或目录本身代表多类同级实现（如 `domains/`、`views/`）：

- **应单数**：`IssueService`、`Storage`、`Repo`、`internal/note/`、`internal/server/domains/issue.go`、`internal/storesql/note.go`。
- **用复数**：`issues []protocol.Issue`、`issue.list`、`maxSessions`、`views/`、`domains/`。

## 查询、命令与单位

| 意图 | 形状 | 例子 |
|---|---|---|
| 查询 / 判定 / 解析 / 校验 / 预览 | `Get*`、`List*`、`Is/Has/Can*`、`Parse*`、`Validate*`、`Preview*` | `GetChannel`、`IsClosed`、`ParsePairURL`、`PreviewDelete` |
| 变更 / 建删 / 持久化提交 | 动词、`Create`/`Delete`（与协议一致） | `issue.edit`、`channel.create`、`agent.delete` |

- 时长优先使用 `time.Duration`，跨线 JSON 字段带单位后缀（如 `TimeoutMs`）；时间戳字段用 `At` 后缀（如 `CreatedAt`）。

## 代码、线上与存盘形状

| 对象 | 规则 | 例子 |
|---|---|---|
| Go 包与文件 | 小写包名、蛇形 `.go` 文件、测试紧邻 `*_test.go` | `internal/server/domains/issue.go`、`issue_test.go` |
| 协议类型与接口 | `internal/protocol/` 单源声明；接口名 `<模块>[.<名词>].<动词>`（`POST /api/v1/...`） | `channel.message.send`、`issue.refine` |
| 数据库表 | `<模块>[_<概念>]` 单数蛇形（`internal/storesql/migrations.go`） | `channel_message`、`note_change`、`session_inbox` |
| 词典与分支 | 词典位于 `locales/{en,zh-Hans}.json`；分支 `<类>/<主题>` | `chore/repo-health`、`fix/cli-doctor` |

## 现有的双关与改名

仅在不能区分、调用处不够用或成双关时改名；遵循 `AGENTS.md`「先做减法，内部不留兼容」，改名后直接全仓替换并跑 `just check`。
