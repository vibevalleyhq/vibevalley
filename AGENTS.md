# AGENTS.md

VibeValley 是 AI 版的 Linear，一个在本机管编码 agent 的工作台，和 Multica 是一类东西：任务派给角色（Agent），服务端为它派一个执行会话（Session，经 Rust 的 oar 驱动本机的编码引擎；支持带可选仓库提示的目录会话及零目录约束的无目录会话），由 Agent 自主管理 Git 分支/`git worktree`、验证与 PR 交付并向工单回写结构化多态交付凭据（`DeliveryReceipt`）；用户、主助手（替用户派活的 agent）和执行会话在频道里说话。外面另有一层 Papertrails 纸雕农场皮肤：仓库是院，在做的任务是一块地，帮工在地上干活，默认频道画成田头（[概念](docs/concepts.md)）。它是全原生的，桌面宿主运行于 macOS：服务端和命令行是 Rust（`crates/`），桌面应用是 `apps/mac`（GPUI 窗口，里面带着服务端；工作台是 nsh 跑的 TSX 页面，3D 纸雕农场由 Rust `wgpu` 画），另提供独立原生移动端 `apps/mobile`（`nsh/mobile`，iOS 优先、Android 就绪，经默认关闭的 Tailscale / 回环受认证远程门接入 Mac，见[移动端与远程访问](docs/subsystems/app.md#移动端与远程访问)）；契约、词典、工具说明和提示以 Rust 为源，TS 由它生成。改 `crates/`、`apps/`、`packages/` 之前读 [docs/architecture.md](docs/architecture.md)；写文档照 [docs/AGENTS.md](docs/AGENTS.md) 和 [docs/style/writing.md](docs/style/writing.md)；长期现状沉淀在 [docs/subsystems](docs/subsystems/README.md)，未上线规划与提案放在 VibeValley Issue 看板。

## 目录

```
crates/kit/                Ring 0 全栈基础组件包（vibevalley-kit，零工作区依赖、零 ORM 实体、`default = []`，见 docs/subsystems/kit.md）：对照 Laravel 原语分层提供 prelude、app（Application/Lifecycle）、events（EventBus）、broadcast、queue（Job/QueueWorker/outbox）、schedule（Schedule/CronExpr/Ticker）、cache、crypt（sha256/sha512/hex/ct_eq）、fs、process、stream（futures/tokio-util I/O 适配）、time（Clock/ManualClock/Instant/now_ms）、testing、rt/core/sync（Snapshot/Mutex/RwLock/CancellationToken/KeyLock/FlightGroup）/trace 与可选 storage、db（SQLite+PG、CAS 事务钩子）、http（含 blocking 与 SseDecoder）、ws（客户端/服务端 WebSocket 门面）、web（axum/ws/sse 门面与 TestServer）、net（含 install_default_tls）
crates/protocol/           契约与环境约定（vibevalley-protocol）：src/contract/ 一个概念一个文件（含 EndpointId 与 SUBSCRIPTIONS），native.rs 为 NativeEndpointId，typescript.rs 写出 packages/protocol 的 shapes.gen.ts 和 endpoints.gen.ts；home.rs 为家目录与 server.json 约定
crates/i18n/               对用户说的话（vibevalley-i18n）：locales/<语言>/<宿主.模块>.json 的词典，Rust 里 t("key")
crates/note/               笔记与内容协同领域包（vibevalley-note，L1，零 ORM/Context）：目录化 3+1 笔记原语、30 块 Doc、Base 公式与多维投影、验收表规则与 Loro 内容平面协同内核（collab/）；双向链接解析统一收敛于 vibevalley-core::links
crates/core/               纯领域规则与切片投影内核（vibevalley-core，L0）：projection.rs 6 路切片投影（board/sessions/collab/inbox/ops/farm）、任务状态和阶段、收件箱、巡查、农场画面计算、简报起草、双向链接解析（links.rs）与定时任务（cron/）
crates/farm/               Papertrails 农场领域包（vibevalley-farm，L1，经窄端口 FarmHost 解耦）：账本（ledger.jsonl）落盘与折叠、田头小摊、每日任务自动结算与瞬态工位管理（Game）
crates/media/              媒体与素材库领域包（vibevalley-media，L1，经窄端口 MediaHost 解耦）：symphonia 音频与容器校验（validate）、PNG 校验、MOSS 多模态客户端（vendor）、11 状态媒体任务引擎（Media）与素材库（Library）
crates/work/               工作协作领域包（vibevalley-work，L1，经 CronHost/ConnectorStore/ChannelHost 解耦）：仓库管理与 GitHub PR 发布（repo/）、定时任务调度（cron/）、外部 IM 连接器（connector/）与频道/消息/提及（channel/）
crates/execution/          Agent 执行域包（vibevalley-execution，L1，经 ProfileHost/MemoryHost/MachineHost/RuntimeHost 解耦）：Agent 档案与配额探测（profile/）、记忆召回与写回（memory/）、本机/远端机器节点（machine/）与会话执行引擎/轨迹/邮箱（runtime/）
crates/store-sql/          双后端 SQL 持久化适配包（vibevalley-store-sql，L2）：严格一表一文件 31 张 SeaORM 实体（db/entity/，包内 pub(crate) 隔离）、前向迁移（db/migration/）、Database/Tx 与类型化数据服务 Service（service/）
crates/git/ · files/       仓库 Git 封装（vibevalley-git）与工作区文件搜索和监听（vibevalley-files）
crates/oar/                编码引擎驱动（vibevalley-oar）：Claude Code、Codex、ACP、scripted；含基于 arc-swap 的零开销 OarObserver、oar-voyage/3 记录与项目 MCP 安装
crates/agent/              自研 Agent 内核（vibevalley-agent）：三协议族（OpenAICompat / Anthropic / Gemini）模型路由、持久执行引擎、扩展（Grader/Budget/Todo/Subagent/CodeMode）与工具循环
crates/machine/            本机与受认证远程节点抽象（vibevalley-machine）：local、remote、sandbox、registry 与 teardown_gate
crates/mcp/                无状态 MCP 客户端与本地服务注册（vibevalley-mcp）：Streamable HTTP 协议、脱敏、技能读取与配置
crates/realtime/           厂商语音客户端（vibevalley-realtime）：对外仅暴露 `moss` 门面（`Moss`、`Setup`/`Session`/`Effect`/`LiveFrame`、`connect_async`、`pcm16_to_wav` 等音频工具与 `moss::http` 类型；内部线协议与分帧保持私有），已接入服务端 voice 与桌面端通话/听写（#260）
crates/engines/            底层引擎：纯 Rust 正则（onig）、语法高亮（shiki）与图谱渲染（pele），供 crates/rich 使用；export 把 doc 笔记画成自包含可打印 HTML（PDF 由浏览器打印），供服务端使用
crates/rich/               原生富内容组件与辅助（vibevalley-rich）：Markdown、代码块、图谱、画布、图表、GenUI 与拼音匹配（engine/ 含 canvas、chart、genui、pinyin、whiteboard）
crates/server/             服务端（二进制 vibevalley-server）：扁平单数目录、浅层顶层装配：
                           入口与路由：main.rs → log::init → create_app(config)（app.rs：App、create_app、App::close）→ gateway::serve；router.rs 为 ~330 行薄入口门（check_can、trace_id span、FaultGate、InvokeObserver、订阅表与全部 EndpointId / NativeEndpointId 编译期穷尽分发，非 RPC 流拆出为 GatewayPorts）；
                           共享地基与数据服务：log/、db/（双后端 SQLite/PostgreSQL Database、migration/ 与 31 张业务表实体）、独立顶层 service/（挂载于 Context::service；crates/store-sql/src/{db,service}/ 之外零 sea_orm:: 与 db::entity 导入）、context/（共享 Context）、storage/，以及顶层基础文件 setting.rs、provider.rs、repo.rs；
                           外部接入：gateway/（api/、bridge/、http/、remote/，收拢进程内桥、Axum HTTP/SSE 门与受认证远程监听门，不导入业务域）；
                           扁平深业务域（全单数）：runtime/（session/）、agent/（profile/、memory/、tool/、mcp/、orchestrator/）、issue/、note/（manager.rs + 24 块 doc + base + collab + 3+1 NoteType + library + media/），以及 channel/、connector/、cron/、voice/、machine/、debug/、game.rs、fake/；assets/ 是工具说明（tools/）、3+1 笔记原语技能指南（note/types/）、主助手和执行会话的提示
crates/cli/                命令行（二进制 vibevalley，clap）：按业务域组织的纯 HTTP 客户端；评测另拆为可选二进制 vibevalley-eval（--features eval）
apps/mac/                  原生应用（二进制 vibevalley-mac）：src/ 是窗口外壳（src/shell/*）、终端、宿主能力和 Papertrails 场景（src/diorama：3D 纸雕农场与开场）；
                           crates/ 是桌面独占支撑 crate（diorama、terminal、workspace）；
                           ui/ 是 nsh 跑的 TSX：app（含 6 项主导航，详见 docs/subsystems/app.md）、workspace（侧栏/Git/文件/命令面板）、design（共享令牌与组件）、features/<概念>、farm、infra
apps/mobile/               独立原生移动应用（nsh/mobile，iOS 优先、Android 就绪）：经 @vibevalley/protocol/remote 连接 Mac 远程门，4 标签页（收件箱、频道、会话、任务）与 97 枚 reicons 矢量回退
apps/island/               刘海上的灵动岛（Swift）：单独的小程序（apps/island/README.md）
apps/shim/                 Swift macOS Applet WebView 宿主（apps/shim/README.md）
apps/site/                 官网 vibevalley.dev（Vite + Solid 2 静态生成），Papertrails 图用根目录 assets/ 的
assets/                    从 vibevalley-assets 同步的轻量 Papertrails 产物：diorama/、brand/、icons/、avatars/、engines/、providers/、site/
packages/protocol/         页面用的契约：src/<概念>/shapes.gen.ts、schema.gen.ts（全部类型的 Zod）、endpoints.gen.ts（Handlers、端点表、订阅）与 client.gen.ts 由 Rust 生成；
                           手写的只有不是形状的部分：schemaHelpers.ts、两个应用共用的纯界面辅助与媒体源解析（ui/media.ts）、远程传输层（remote/transport.ts）、client.ts 的调用运行时与宿主接口（host.ts）
packages/i18n/             页面里 t("key")：src/catalogs.ts 由 just gen-i18n 从 crates/i18n/locales 写出
packages/vdp/              VDP（VibeValley DevTools Protocol）测试驱动与自动视觉/布局几何验收套件（DSL、layout assertions、WS client）
design/                    设计令牌（tokens.json）与素材同步脚本（sync-assets.sh、diorama.sh）；所有原始素材与生成脚本在同级仓库 vibevalley-assets
docs/                      当前的行为和约定；subsystems/ 是各子系统从架构角度沉淀下来的样子（docs/AGENTS.md）
.agents/skills/            仓库自己的 skill：验收（vv-acceptance）等；.claude/skills 链接到这里
rules/ast-grep/            结构化 AST 静态门禁规则包（配置在 sgconfig.yml，rules/ 与 tests/ 分离，由 just audit-ast 执行，纳入 check/pr/release 的 audit 道）
scripts/                   gen/（生成物写出）、audit/（lint 插件、死代码、注释审查）、docs/（链接、术语与旧名检查）、release/（发版、回归与验收沙箱 verify-server.ts）、tsrs/（vp check 用的 TypeScript）
xtask/                     Rust 工作区校验与重构器：flow（把 justfile 的原子命令编排成视图）、boundaries / ratchets / protocol / loom 与分析工具（diagnose、ssot、changed 等，经 just xtask 调）
```

每个包的约定在它的 README。

## 命令

```bash
vp install                                                      # 根目录：装 TS 依赖（Vite+ 带的 pnpm 12），打出各包的声明
just nsh-install                                                # 把 nsh 的命令行装到 .tools/bin：mac、mobile 与工作台样例的步骤要它
just --list --unsorted                                          # 全部视图与原子命令，按组列出；每个原子都能单跑（just rust-clippy）
cargo run -p vibevalley-mac                                     # 原生应用，里面带着服务端；dev 通道默认 127.0.0.1:8790 与 ~/.vibevalley-dev，VIBEVALLEY_HOME、VIBEVALLEY_STORE 改位置
cargo run -p vibevalley-server                                  # 只跑服务端；按发布通道默认端口（dev 8790 / alpha 8789 / beta 8788 / release 8787），VIBEVALLEY_CHANNEL、VIBEVALLEY_HOME、VIBEVALLEY_WORK_ROOT、VIBEVALLEY_PORT、VIBEVALLEY_DATABASE_URL（--database-url）改位置与数据库后端
just db-reset [channel]                                         # 备份并删除本机开发库 server.db（默认 ~/.vibevalley-dev 或 $VIBEVALLEY_HOME），下次启动从基线迁移干净重建
cargo run -p vibevalley-cli -- issue list                       # 命令行：issue、session、repo、cron、agent、orchestrator、runtime、memory、channel、chat、note、library、media、attachment、state、setting、doctor（--json 输出原始 JSON）
just check                                                      # 日常门禁（小门禁）：只跑相对 --base origin/main 的改动够得着的快门禁步骤（含 mobile、rust-fmt 与按 crate 裁剪 clippy，不含 rust-tests），输入没变且上次通过的直接复用；--all 全跑，--fresh 不复用，--only/--skip <lane|atom>
just check --only rust                                          # 只跑一条道（rust、audit、gen、ts、mac、mobile、docs）；mac 是页面的 nsh 检查、打包、测试与 lint，audit 是模块边界、ast-grep（just audit-ast）与异步并发棘轮
just pr                                                         # 提 PR 前（小门禁）：按改动裁剪的 check 加上 deadcode（改动 TS/页面时触发）
just release-check                                              # 发版/重型终检（大门禁）：不限范围跑满全部门禁步骤、全量 cargo test（rust-tests）、doctest、sandbox 与全套审计/stale-names
just resume                                                     # 修完后重跑上一次的视图，输入没变的步骤复用；just status、just explain、just log <atom> 看结果
just plan [view]                                                # 看某个视图会跑什么、在哪一阶段哪条道、通常多久；什么都不跑
just fix                                                        # 格式化 Rust + TS（cargo fmt、vp check --fix --deny-warnings）
just gen                                                        # 改完契约、词典、图标、令牌或 golden 后，全部生成器一起写；just gen-check 只查是不是最新
just gen-protocol                                               # 单写一项：改了 crates/protocol/src/contract 重写 TS 契约；gen-i18n、gen-icons、gen-tokens、gen-goldens、gen-workbench 同理
cargo test -p <crate>                                           # 单跑一个 crate 的测试（core 测试里含 golden 检查）
just rust-loom [package]                                        # 对并发状态机内核跑 loom 穷举模型检验，不进任何视图
just vdp <场景...> [--ui-only] [--out /tmp/vv-vdp]              # 用单条 WebSocket 跑固定 VDP 场景（note/issues/chat/library/dashboard/settings/all）；--ui-only 跳过 Cargo 重编，--skip-build 复用已有包
just site-check && just site-build                              # 改完 apps/site/：素材和静态生成测试，再构建
just deadcode                                                   # knip 查 TS 里没人用的文件、导出和依赖
just patrol scan                                                # 串行跑确定性传感器选靶与巡检账本管理（vv-patrol）
just comment-review                                             # 提 PR 前：模型审这个分支新加的注释（vv-comments）
just package-alpha-dmg                                          # 打出本地 Alpha .app + .dmg 安装包
just release alpha|beta|final                                   # beta/final 先跑 just release-check；确认后推 tag，每个标签通过 CI 才打包
```

Rust 照 `rust-toolchain.toml`，Node 24（`.node-version`），Vite+（`vp`：pnpm 12、格式、lint、类型、测试、任务）。先跑和改动有关的最窄的检查。服务端不自动重载：改了 `crates/` 要重新构建、重启它。

一件事的主线：oar 的会话事件或外部请求 → 经 `gateway/` 与 `router.rs` 分发至目标域处理器 → 经独立顶层 `service/`（`ctx.service`）事务落库（外部投递同事务写入 `Outbox`）并返回脏掩码 `SliceMask`（实时运行流与农场特效进 `LiveState`）→ `StateFeed` 调 `vibevalley-core` 纯投影函数更新 6 路域切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）并经 `gateway/bridge/` 或 HTTP `GET /api/v1/slice/{name}` 推给客户端；执行会话和主助手的每一步记成轨迹（[architecture.md](docs/architecture.md)、[子系统](docs/subsystems/README.md)）。

## 怎么让 agent 做对

agent 照着已有的代码抄，走最短的路，所以要让容易的写法就是对的写法。挡住一类问题，按下面的顺序选手段，能用前面的就不用后面的（[理由](docs/subsystems/process.md)）：

1. **代码（类型与静态结构）**：清楚的模块边界、结构体和 enum 表达的不变量、进门一次解码；让非法状态不可编译，把一类问题整个消掉（[静态化、类型化与可分析化](docs/style/module-design.md)）。
2. **静态检查**：Rust 的类型、clippy（`-D warnings`）和测试；TS 一侧是严格的 TypeScript（tsrs）、带类型的 oxlint 和 nsh 的类型检查；失败时写清错在哪、怎么改、看哪个文件（[写法](docs/style/code.md)）。
3. **文字**：注释、规矩、本文、skill，只写没法强制、要 agent 自己判断的；只有跑起来才看得出对不对的，写成验证 skill（[.agents/skills](.agents/skills/README.md)，照 [create-verification-skill](.agents/skills/create-verification-skill/SKILL.md) 写）。
4. **人看**：最难扩展；人的精力花在设计让 agent 默认就做对的环境上。

一条新规矩，先问能不能写成类型、clippy 规则或测试；只有写不成的，才进下面的列表。

## 规矩

- **Rust 为准，速度优先**：服务端的行为以 Rust 为准；自研 agent（`crates/agent`）采用三协议族（`OpenAICompat` / `Anthropic` / `Gemini`）多模型路由与故障转移及三层联网 Deep Search（`web_search` / `web_fetch` / `deep_search`）、语音直连 MOSS Live 不接声网 SDK、不支持 `cursor`/`dsh` 驱动，成本高、价值低的路径直接裁剪并沉淀在对应子系统文档。
- **先有概念，再有皮**：服务端按实际概念平铺单数模块（[概念](docs/concepts.md)）；农场只画它们，游戏规则只读事件算画面，业务不调它（[农场的皮](docs/subsystems/farm.md)）。
- **单一持久化真源与切片投影**：持久化状态只经 `crates/store-sql/src/service/`（`Context::service`）落库，不维护内存影子库；外部投递同事务写入 `Outbox`，运行中流与农场特效留在 `LiveState`，前端 6 路切片由 `StateFeed` 按 `SliceMask` 调用 `vibevalley-core` 纯投影函数生成（[核心状态](docs/subsystems/core.md)）。
- **数据库与持久化边界收口在 `crates/store-sql`**：`crates/store-sql/src/db/entity/` 严格一表一文件（`<table_name>.rs`，共 31 张业务表，包内 `pub(crate)` 私有；`outbox_item` 与 `seq_counter` 由 `vibevalley-kit` 参数化 SQL 承接），全部业务视角 SeaORM 查询收拢在 `crates/store-sql/src/service/`（`Service` 挂载于 `Context::service`），`crates/store-sql` 之外禁止出现任何 `sea_orm::` 或 `db::entity` 导入，且 `service/` 禁止直接引用 `durable::entities`。
- **笔记目录化存储 + 全类型多人/多 Agent 实时协同**：每篇笔记为 `storage/` 托管的目录 `<storage>/note/<note_id>/{manifest.json,structure/,asset/}`，数据库保留 5 张笔记表（`note`、`note_version`、`note_collab`、`note_change`、`note_suggestion`）与独立全局单向关联层 `entity_link`（规范方向单次写入，`parsed` / `explicit` / `agent` 三通道发现治理），全链路采用 3+1 `NoteType` 原语（`doc`、`base`、`canvas`、`media`，各配渐进披露技能），全类型支持多人 + 多 Agent Loro CRDT 实时协同、在线在场、按 `origin` 历史、评审建议与双向链接图谱（[Note](docs/subsystems/note.md)）。
- **边界解码一次，门内全是类型**：HTTP、文件、厂商响应、模型给的工具参数，各在进门处用 serde 解码成结构体和 enum；门内不传 `serde_json::Value`、不按字符串分支；钥匙包进 `Secret`（打印只出提示）；页面在边界用 Zod 解码（`satisfies Codec<T.X>`）（[类型驱动与进门解码](docs/style/module-design.md)）。
- **深模块**：每个模块对外一个窄接口；不靠一个带 `kind` 的入口复用多种操作（[模块设计](docs/style/module-design.md)）。
- **Rust 异步与并发**：共用单一 `vibevalley_kit::rt`，异步函数与 `Drop` 禁 `rt::block_on`（用 `close_async`），测试用 `start_paused` + `ManualClock` 及 `--features loom` 内核，`crates/rich` 重计算离线程卸载，按需复用 `vibevalley_kit::{sync::KeyLock, cache::{LruCache, TtlCache}, task::Ticker, queue::{KeyedLane, BoundedSink}}`（[Rust 异步并发规范](docs/style/rust-async-concurrency.md)，`just audit-ratchets`）。
- **封闭的联合穷尽处理**：Rust 的 `match` 不写吞掉新成员的 `_`（`router.rs` 对全部 `EndpointId` 与 `NativeEndpointId` 穷尽分发）；TS 按 `_tag`、`kind`、`type` 分支时 `switch` 覆盖全部成员（`switch-exhaustiveness-check` 查）。
- **契约改在 Rust，TS 不写镜像**：形状、端点和订阅改 `crates/protocol/src/contract`，类型、Zod、`Handlers`、端点表与客户端方法全部由它生成；TS 侧要么不写，要么是生成物，不手抄任何形状（[契约](docs/subsystems/foundation.md#契约规则和数据库)）。
- **生成的不手改**：`packages/protocol` 的 `shapes.gen.ts`、`schema.gen.ts`、`endpoints.gen.ts` 与 `client.gen.ts`（`just gen-protocol`）、`packages/i18n/src/catalogs.ts`（`just gen-i18n`）、`iconPaths.gen.ts`（`just gen-icons`）、`vibevalley-core` 的 golden（`just gen-goldens`）和生成的参考表由脚本写出（`just gen` 一起写），`just gen-check` 和 `just check` 查是不是最新（golden 在 `vibevalley-core` 的测试里查）。宿主 `state.db` 与服务端、持久执行统一使用 `SeaORM` + `SeaQuery`（服务端与持久执行同时支持 SQLite 与 PostgreSQL，由 `seaql_server_migrations` / `seaql_migrations` 跟踪并在启动时校验表结构；首次公开发布前压扁为单一基线迁移并用 `just db-reset` 重置开发库，首次公开发布后改走严格前向增量迁移，见[数据库迁移策略](docs/subsystems/core.md#数据库迁移策略)）。
- **内部不留兼容**：改名、改形状、改落盘格式直接改，不写兼容层或旧数据兜底；首次公开发布前数据库同样压扁进单一基线、不保留历史增量迁移脚本；对外 HTTP `v1` 与首次公开发布后的前向数据库迁移是唯二例外（[数据库迁移策略](docs/subsystems/core.md#数据库迁移策略)）。
- **页面不折状态，计算下沉 Rust**：领域计算、Markdown/载荷解析、事件流折叠、汇总聚合与切片投影统一放在 Rust（`crates/core` 与 `crates/rich`），经契约切片/接口或 `vibevalley/rich` 原生模块单源输出给桌面、移动端与命令行；TS 只做薄类型绑定、视图呈现、文案本地化与本地 UI 交互态（筛选、折叠、选中、草稿、拖拽预览），缺数据就补进契约与纯投影或调接口问服务端（[架构](docs/architecture.md#分层)、[客户端](docs/subsystems/app.md)）。
- **页面守 `nsh` 响应式**：动态 JSX 分支用 `<If>`、列表用带稳定 `key` 的 `<Each>` 或 `<List>`，不解构 `props`、不提前求值访问器、多处派生用 `computed()`（[NSH TSX 规范](docs/style/nsh-tsx.md)）。
- **处理函数要薄**：`gateway/` 的 HTTP 门、进程内桥、`router.rs` 和页面组件只做鉴权、转发与展示，规则留在所属模块或纯函数里（[架构](docs/architecture.md)）。
- **执行会话没有权限确认**：服务端只听 `127.0.0.1`，执行会话只在工作区开工（[执行会话](docs/subsystems/session.md)）。
- **包之间只经包名**：TS 跨包只经 `package.json` 的 `exports` 写 `@vibevalley/*`（`no-cross-package-path` 查）；Rust 跨 crate 只经 `Cargo.toml` 的依赖。
- **图标分两套**：工作台用 `crates/rich/src/icon.rs` 原生 `VvIcon` 渲染的 97 枚 reicon 线条图标（TS 侧由 `apps/mac/ui/design/icons.ts` 声明 `IconName`，经 `<Icon name>` 使用；无原生 `VvIcon` 的载体及 `apps/mobile` 使用 `scripts/gen/icons.ts` 单源生成的 `iconPaths.gen.ts` 与 `<Canvas>` + `Path2D` 矢量回退），角色头像、引擎与供应商标识及品牌图标使用从 `vibevalley-assets` 经 `design/sync-assets.sh` 同步到 `assets/{avatars,engines,providers,brand,icons}/` 的 Papertrails 纸雕产物，都不用字符符号代替（[图标与令牌](docs/design/01-philosophy-and-tokens.md)）。
- **界面照田间工作台**：工作台、工作区外壳、移动端和原生壳面的颜色、圆角、字号、阴影和缓动一律走 `design/tokens.json`（由 `just gen-tokens` 同步写出 `apps/mac/ui/design/theme.json`、`apps/mac/ui/nsh.json`、`apps/mac/src/theme_tokens.rs` 及 `apps/mobile` 令牌）；照 [设计系统](docs/design/README.md) 与 [Agent UI 指南](docs/design/08-agent-ui-guide.md)，class 写法照 [vv-tailwind](.agents/skills/vv-tailwind/SKILL.md)。
- **UI 迭代克制与两层 VDP 验收**：页面与编辑器遵循「克制、无冗余框线」原则（不画盒套盒与常驻装饰框、编辑/切换控件 hover 或激活才浮现、浮层不遮挡前序内容、`<Scroll horizontal>` 的 `contentClass` 显式带 `flex-row`、双主题下原生画布适配深色表面、表格密排单元格避免双控件重叠截断）；高频页面与交互节点通过零开销 `useVdpNode` / `<VdpAnchor>` 暴露 `testID` 供 VDP 探针定位。做页面验收默认复用 `scripts/vdp/` 固定 TS 场景（`just vdp <场景...> --ui-only`），纯改 UI 时跳过 Cargo 重编，只靠看 `manifest.json`、`index.html` 与截图 pick 问题，禁止每轮从零手搓一次性采图脚本。
- **密钥**：家目录的 `settings.json` 不进仓库；日志、快照和文档里不出现真实密钥。
- **话放在哪**：对用户的话进 `crates/i18n/locales/{zh,en}/<宿主.模块>.json`，Rust 调 `vibevalley_i18n::t`，TS 调 `t("key")`（`just gen-i18n-check` 查漏翻）；对模型的话用中文写进 `crates/server/assets`（[话放在哪](docs/subsystems/foundation.md)）。
- **代码风格**：代码和接口用实际业务概念，种地双关只留在农场的皮里（`stale-names.ts` 查，[用语表](docs/README.md#用语)）；命名站在领域视角说管什么事，不用 `utils`、`state` 一类泛词和自造架构黑话，服务端顶层业务域与结构体一律用单数（顶层持久化服务层为 `service::Service`，深业务域为 `<domain>::Service`，基础模块为 `Storage`/`Setting`/`Provider`/`Repo`/`Game`，依赖字段为 `app.issue`/`ctx.service`），复数只用于集合、计数与列表接口（[命名](docs/style/naming.md)）；英文注释只写不看就会改错的约束与原因（[代码风格](docs/style/code.md)）。
- **测试**：行为在能发现出错的最低层测；服务端的测试在 `crates/*/tests`，用 scripted 引擎与真 git 离线跑；页面的测试用 `nsh/test` 喂样例的 `Transport`，纸雕场景与开场逻辑在 `apps/mac/src/diorama/` 单元测试中核验；不写硬编码睡眠等待（TS 由 `no-test-sleep` 查）；修缺陷补 `regression` 测试。
- **改完要验证与编译/测试提速（两级门禁 + 分层 Fast-Fail）**：先跑最窄的静态与单元检查（`just rust-tests <crate>` / `cargo test -p <crate>`），迭代与合批验证统一跑 `just check [--base <基线>]`（分阶段：`rust-fmt` 等静态检查先失败，再按道并行跑轻量审计与按 crate 裁剪的 `rust-clippy`，不跑 `rust-tests`，只选改动够得着的步骤，输入没变且通过过的复用），修完用 `just resume`；提 PR 前跑快速按改动裁剪的 `just pr`（`check` 加 `deadcode`），把全量无裁剪的 `just release-check`（含 `rust-tests`、`doctest`、release 沙箱与全套审计）留到发版或 S0 高危终检前跑一次，禁止修几行就加 `--all`/`--fresh` 重跑全仓测试。保持本机 Cargo wrapper 一致（启用 `sccache` 时建议配置 `SCCACHE_CACHE_SIZE=40G`，不要反复用 `RUSTC_WRAPPER=""` 切换导致指纹重建；`.vibevalley/check` 在关联 git worktree 中自动注入 `SCCACHE_BASEDIRS` 与 `CARGO_INCREMENTAL=0` 共享跨树缓存），禁止并发多个 Cargo 进程竞争锁；`[profile.dev]` 与 `[profile.test]` 统一本仓 crate `opt-level` 以复用编译产物；多 Agent 并行时 `workspace:"share"` 工兵阶段（Stage A）严禁跑 `cargo`（仅跑快速 TS/lint/文档校验），由单集成者合并后统一编译（Stage B）；改了接口、服务、页面或纸雕场景，照 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 跑 `just vdp` 在真实程序上验收并附上证据（纯 UI 改动加 `--ui-only`）。
- **两败验前提、实证审查与结构化复盘**：同一门禁基于同一前提连败 2 次强制停手证伪前提、改动前先减后加并按可验证单元排序提交；高危审查与性能优化按 [vv-governance](.agents/skills/vv-governance/SKILL.md)（`interrogate` / `blast-radius` / `benchmark-checklist`）与 [vv-patrol](.agents/skills/vv-patrol/SKILL.md) 传感器闭环留存可执行实证，复盘教训能机检的一律补静态防线、不堆砌进本文（[工程流程](docs/subsystems/process.md)）。
- **分支、提交和 PR**：同批改动默认合一个 PR，只经 squash 合入 `main`；分支 `<类>/<主题>`，提交与 PR 用英文写改完后的行为（标题不超过 100 字符、不带 agent 署名，commit-msg hook 与 CI 查），操作照 [vv-pr](.agents/skills/vv-pr/SKILL.md)（[分支、提交和 PR](docs/development.md)）。
- **双层 SSOT（Issue + 子系统文档）**：改行为同改对应文档（优先改 `docs/subsystems/`，见 [文档规矩](docs/AGENTS.md)）；未上线的非平凡改动先在 VibeValley Issue 看板建单（标明 `Category`: `feature | bug-fix | architecture | simplification | process | testing`、`Domain Tags`、`priority`、`criteria`，`architecture` 类 Issue 须写清 `Alternatives considered`），上线后把长期成立的模型与取舍沉淀进子系统文档并关闭 Issue。

## 编辑本文

`CLAUDE.md` 只有一行 `@AGENTS.md`，引用本文；规矩都改在本文。每条规矩自成一句，细节链接到它的家。
