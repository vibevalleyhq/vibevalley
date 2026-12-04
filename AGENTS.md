# AGENTS.md

VibeValley 是 AI 版的 Linear，在本机管理编码 agent 的全原生工作台（Rust 服务端与命令行 + macOS GPUI/`nsh` 桌面端 + `nsh` 移动端），外层另有 Papertrails 纸雕农场皮肤（[概念](docs/concepts.md)）。契约、词典、工具说明与领域计算以 Rust 为真源，TS 由它生成。改代码前读 [architecture.md](docs/architecture.md)，写文档照 [docs/AGENTS.md](docs/AGENTS.md) 与 [writing.md](docs/style/writing.md)。

## 目录

```
crates/kit/                Ring 0 全栈基础原语（零工作区依赖）
crates/protocol/           契约与环境约定（生成 packages/protocol）
crates/i18n/               中英双语词典（Rust t("key")）
crates/note/               笔记目录原语、Doc/Base 与 Loro 协同
crates/core/               纯领域规则与 6 路切片投影内核
crates/farm/               Papertrails 农场账本与瞬态工位
crates/media/              媒体任务机、校验与素材库领域包
crates/work/               仓库/PR、定时任务、连接器与频道领域包
crates/execution/          Agent 档案、记忆、机器节点与会话执行域
crates/store-sql/          双后端 SQL 持久化与类型化数据服务
crates/git/ · files/       Git 封装与工作区文件搜索监听
crates/oar/                编码引擎驱动（Claude Code / Codex / ACP）
crates/agent/              自研 Agent 内核（多协议路由与工具循环）
crates/machine/            本机、远端与容器沙箱机器节点抽象
crates/mcp/                无状态 MCP 客户端与本地服务注册
crates/realtime/           MOSS Live 语音客户端
crates/engines/            底层引擎（正则、语法高亮、图谱、导出）
crates/motion/             纯 Rust 2D 动效场景与手绘笔触引擎
crates/raster/             纯 Rust 16×16 稀疏条带 2D 矢量光栅化与 Metal 计算后端
crates/rich/               原生富内容组件与引擎
crates/whiteboard/         交互式白板引擎与原生组件
crates/server/             服务端（二进制 vibevalley-server）
crates/cli/                命令行客户端（二进制 vibevalley）
apps/mac/                  macOS 原生桌面应用（GPUI + nsh TSX + wgpu）
apps/mobile/               独立原生移动应用（nsh/mobile）
apps/island/               macOS 灵动岛（Swift）
apps/shim/                 macOS Applet WebView 宿主（Swift）
apps/site/                 官网 vibevalley.dev（Vite + Solid 2）
assets/                    从 vibevalley-assets 同步的轻量纸雕产物
packages/protocol/         TS 契约生成物、Zod 校验与传输层
packages/i18n/             TS 双语词典（由 just gen-i18n 生成）
packages/vdp/              VDP 视觉与布局几何验收套件
design/                    设计令牌与素材同步脚本
docs/                      现行架构、子系统、设计与规范文档
.agents/skills/            仓库 skills（.claude/skills 软链至此）
rules/ast-grep/            结构化 AST 静态门禁规则包
scripts/                   生成器、审计、文档检查与发版脚本
xtask/                     Rust 工作区门禁编排、边界与棘轮分析
```

## 命令

```bash
vp install                                 # 装 TS 依赖并打出各包声明
just check                                 # 日常快门禁（按改动裁剪、缓存复用，不含 rust-tests）
just pr                                    # 提 PR 前门禁（check + deadcode）
just gen                                   # 改契约、词典、图标、令牌或 golden 后统一生成
cargo test -p <crate>                      # 单跑受影响 crate 的测试
just vdp <场景...> --ui-only               # UI 改动实机 VDP 验收（跳过 Cargo 重编）
just release-check                         # 发版或 S0 契约大改前全量终检
cargo run -p vibevalley-mac                # 启动原生应用（内置服务端）
cargo run -p vibevalley-server             # 单独启动服务端
cargo run -p vibevalley-cli -- issue list  # 命令行调用
just --list --unsorted                     # 查看全部视图与原子命令
```

完整开发、运行与发版命令见 [开发指南](docs/development.md)；改完先跑最窄检查，修完用 `just resume`。

## 怎么让 agent 做对

agent 照已有代码抄、走最短的路，挡住一类问题按成本从低到高选手段，能用前面的不用后面的（[工程流程](docs/subsystems/process.md)）：

1. **代码（类型与静态结构）**：模块边界、结构体和 enum 表达不变量、进门一次解码（[模块设计](docs/style/module-design.md)）。
2. **静态检查**：Rust 类型、`clippy -D warnings`、`tsrs`、`oxlint`、`xtask` 边界/棘轮；报错写清原因、`Fix:` 与 `See`（[代码风格](docs/style/code.md)）。
3. **文字**：规矩、子系统文档与 skill 只写机检拦不住的取舍；实机验证写成 skill（[.agents/skills](.agents/skills/README.md)）。已机检的条文应从本文删掉。
4. **人看**：最难扩展；精力用于建设让 agent 默认做对的环境。

## 规矩

- **先做减法，内部不留兼容**：改名、改形状、改落盘格式直接改，不写兼容层或旧数据兜底；对外 HTTP `v1` 与首次公开发布后的前向数据库迁移是唯二例外（[数据库迁移策略](docs/subsystems/core.md#数据库迁移策略)）。
- **Rust 为真源，速度优先**：契约、领域规则、切片投影与重计算统一放在 Rust；成本高、价值低的路径直接裁剪并沉淀在对应子系统文档。
- **单一真源与切片投影**：持久化只经 `crates/store-sql`，不维护内存影子库；前端只读 `StateFeed` 按 `SliceMask` 投影的 6 路切片，不折业务状态（[核心状态](docs/subsystems/core.md)）。
- **进门解码一次，深模块窄接口**：外部输入在边界用 serde / Zod 一次解码为强类型，门内不传 `serde_json::Value`、不按字符串分支、不为单实现抽 trait（[模块设计](docs/style/module-design.md)）。
- **先有概念，再有皮**：代码和接口用真实业务概念，种地隐喻只留在农场皮肤与游戏模块（[概念](docs/concepts.md)、[用语表](docs/README.md#用语)）。
- **执行会话无权限确认，密钥不入仓**：服务端默认仅听 `127.0.0.1`，执行会话只在工作区开工（[执行会话](docs/subsystems/session.md)）；`settings.json` 与真实密钥不进仓库、日志或文档。
- **两败验前提，先问边界再开工**：同一门禁基于同一前提连败 2 次强制停手证伪前提；失败策略、并发重复、规模上限不清时先用选择题问用户，不靠猜堆防御代码。
- **分层验收与最小检查**：先跑最窄测试与 `just check`，提 PR 前跑 `just pr`，发版或 S0 契约大改前跑 `just release-check`；改了接口、服务、页面或场景，照 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 拿实机证据。
- **分支与 PR**：同批改动合一个 PR、只经 squash 合入 `main`；分支 `<类>/<主题>`，提交与 PR 用英文写改完后的行为（标题 ≤ 100 字符、不带 agent 署名），照 [vv-pr](.agents/skills/vv-pr/SKILL.md) 执行。
- **双层 SSOT**：未上线规划放 VibeValley Issue 看板，改行为同改对应 `docs/subsystems/`（[文档规矩](docs/AGENTS.md)）。

## 按目录与场景跳转

- 改 Rust 服务端、契约或核心包：读 [crates/AGENTS.md](crates/AGENTS.md) 与 [architecture.md](docs/architecture.md)。
- 改桌面、移动或官网界面：读 [apps/AGENTS.md](apps/AGENTS.md) 与 [Agent UI 指南](docs/design/08-agent-ui-guide.md)。
- 写文档或改 Skill：读 [docs/AGENTS.md](docs/AGENTS.md)、[docs/README.md](docs/README.md) 并照 [vv-docs](.agents/skills/vv-docs/SKILL.md) 核对预算与减法。
- 改完代码交卷前：照 [vv-comments](.agents/skills/vv-comments/SKILL.md) 扫本次 diff 新增注释，大改动/高危变动照 [vv-review](.agents/skills/vv-review/SKILL.md) 分层核查；其余按需加载 [.agents/skills/README.md](.agents/skills/README.md)。

## 编辑本文

`CLAUDE.md` 只有一行 `@AGENTS.md`，引用本文。本文受 `scripts/docs/doc-links.ts` 的 **10 KB L1 上下文上限**守卫：新增一条常驻规矩，须删掉已机检的旧条文或下沉到子目录 `AGENTS.md` / `docs/`。
