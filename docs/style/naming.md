# 命名

文件、目录、类型、函数、接口、表、词典键与测试标记均照本文命名。业务用词见 [用语表](../README.md#用语) 与 [code.md](code.md#叫法)。

## 三条原则

1. **能区分**：把文件名换到另一模块仍成立即为坏名字（如 `rules.go`/`utils.go`）；好名字只在一处成立（`live_sessions.go`、`unfurl.go`、`remote.go`）。
2. **调用处正好够用**：不重复包名前缀（Go 惯例：`store.NoteService` 而非 `store.StoreSQLNoteService`）。
3. **一词一义**：全仓一词只指一物、一物只用一词。起不出名字说明职责过宽，应先拆再命名。

## 架构词汇表（一词一义）

全仓核心代码目录与组件只讲 7 个互不重名的词：

| 词 | 唯一含义 | 落点 |
|---|---|---|
| **Pkg** | 零业务、零 `internal/` 依赖的通用基础库 | `pkg/*`（`core`、`db`、`net`、`oar`、`agent`、`crdt` 等） |
| **Protocol** | 跨端与落盘的强类型数据结构、端点与错误契约（零 IO） | `internal/protocol` |
| **Rule** | 零 DB、零 IO、纯确定性业务规则与投影算法（只写纯函数，不建 `*Service`） | `internal/core` · `internal/game` |
| **Store** | 42 张 SQLite 表的原子读写、迁移与事务（唯一持久化真源，域仓储统一叫 `*Repo`） | `internal/store`（含 `sqlite/` 生成代码） |
| **Engine** | 封装文件、媒体、连接器、设置或运行机能力的横向隔离深域引擎（同层零互导、零导 `internal/server`） | `internal/{agent,note/engine,media,connector,setting}` |
| **Projector / App / Gateway** | 唯一的 L4 扇入层：6 路只读投影、组合根 `app.go`、扁平 CRUD 处理器 `domain_*.go`、跨域编排与 HTTP/SSE/MCP 门 | `internal/server/` + `gateway/` |

## 选词、Uber Go 命名与禁用空词

业务用业务词（`Issue`、`Session`、`Note`、`Channel`），技术机制用直白工程词（`App`、`Router`、`Projector`、`TaskGroup`、`Outbox`、`StateFeed`、`Storage`、`Bridge`、`Gate`）；跨层纯无状态工具统一放入 `pkg/x/<name>`（如 `pkg/x/date`）。参考 Uber Go Style Guide，全仓由 `cse`（`[no-shard-filename]`、`[uber-naming]`、`[doc-go-purity]`）静态执纪以下规则：

- **深模块三件套**：`doc.go`（纯 `// Package <name> ...` 包文档，零 `import` 与代码声明）、`api.go`（深模块唯一顶层公开契约入口）、`export_test.go`（仅 `go test` 编译的白盒测试桥）。
- **无包名口吃与一致缩略词**：导出符号不重复包名前缀（`pele.Error` 而非 `pele.PeleError`，`note.Manifest` 而非 `note.NoteManifest`）；缩略词全大写/全小写一致（`ID`、`API`、`MCP`、`URL`、`HTTP`、`JSON`、`SQL`、`SSE`、`WS`、`UI`、`AI`、`RPC`、`HTML`）。
- **错误与类型净空**：自定义错误类型叫 `Error` 或 `<Kind>Error`，导出哨兵错误变量必须 `Err*` 前缀；零容忍禁止 `*Impl` 实现后缀、`I*` 匈牙利接口前缀、新增 `*Manager` 空洞类型以及 `*2.go` / `*_extra.go` / `helpers.go` / `ux_polish.go` 等伪分片文件名。

## 单数和复数

单个服务、包、目录与依赖字段一律用单数；复数仅用于集合、切片、多项选项或目录本身代表多类同级实现（如 `pages/`、`components/`）：

- **应单数**：`agent.Service`、`Storage`、`Repo`、`internal/note/`、`internal/server/domain_issue.go`、`internal/store/note.go`。
- **用复数**：`issues []protocol.Issue`、`issue.list`、`maxSessions`、`pages/`、`components/`。

## 查询、命令与构造

| 意图 | 形状 | 例子 |
|---|---|---|
| 构造（纯内存 vs 外部状态） | 零 IO 纯构造用 `New(deps)`；触盘/读库/种子化用 `Open(ctx, deps)` | `cron.New`、`media.New` vs `issue.Open`、`project.Open` |
| 查询 / 判定 / 解析 / 校验 / 预览 | 内存字段 Getter 直呼名词（不加 `Get`）；I/O 或可失败查询用 `Load*`/`Find*`/`Lookup*`/`List*`，判定用 `Is/Has/Can*`，解析校验用 `Parse*`/`Validate*` | `p.ActiveTab()`、`IsClosed`、`ParsePairURL`、`LookupChannel` |
| 变更 / 建删 / 持久化提交 | 动词、`Create`/`Delete`（与协议一致） | `issue.edit`、`channel.create`、`agent.delete` |

- 时长优先使用 `time.Duration`，跨线 JSON 字段带单位后缀（如 `TimeoutMs`）；时间戳字段用 `At` 后缀（如 `CreatedAt`）。

## 代码、线上与存盘形状

| 对象 | 规则 | 例子 |
|---|---|---|
| Go 包与文件 | 小写包名、蛇形 `.go` 文件、测试紧邻 `*_test.go` | `internal/agent/service.go`、`internal/server/domain_issue.go` |
| 协议类型与接口 | `internal/protocol/` 单源声明；接口名 `<模块>[.<名词>].<动词>`（`POST /api/v1/...`） | `channel.message.send`、`issue.update` |
| 数据库表 | `<模块>[_<概念>]` 单数蛇形（`internal/store/sqlite/migrations/`） | `bot`、`inbox`、`outbox`、`channel_message`、`note_change` |
| 词典与分支 | 词典位于 `locales/{en,zh-Hans}.json`；分支 `<类>/<主题>` | `chore/repo-health`、`fix/cli-doctor` |

## 现有的双关与改名

仅在不能区分、调用处不够用或成双关时改名；遵循 `AGENTS.md`「先做减法，内部不留兼容」，改名后直接全仓替换并跑 `make check`。
