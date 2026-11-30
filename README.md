<h1 align="center">VibeValley · 码农场物语</h1>

> **写代码，如收菜 · Coding, like harvest time.**
>
> **给本地 AI 编码小队配上共同大脑与 3 分钟可视化收成台 —— 别的工具帮你生成得更快，VibeValley 帮你在 AI 狂飙时不把项目改烂。**
>
> *A shared brain and a 3-minute visual harvest bench for your local AI coding squad — other tools help you generate faster; VibeValley keeps AI from breaking your codebase at full speed.*

用 `Cursor` + `Obsidian` + `Linear`，或是普通的多终端 CLI 并发器时，总会撞上同一道裂缝：要么**没有共享长期大脑**（切换 `Claude Code`、`Codex`、`Antigravity` 就得重新复制背景），要么干完活只甩给你一坨几千行的裸 Diff。**VibeValley** 把**共同大脑**、**3 分钟可视化收成台**与**渐进不改烂的秩序**收进一个原生 Rust + GPUI macOS 工作台，并在 3D Papertrails 江南农场与刘海灵动岛上以平静的环境感知呈现真实进度（[概念](docs/concepts.md)）。

![纸雕农场：仓库化作江南院落，真实执行进度长成庄稼](docs/images/farm.png)

## 核心卖点 · 三大支柱（3-Minute Wedge）

| 支柱 | 在 VibeValley 里 |
|---|---|
| **1. 共同大脑（Living Context）** | **3+1 规范原语 `Note`**（24 块结构化文档 `doc`、四视图多维表 `base`、原生白板画布 `canvas`、多媒体工程 `media`）按目录持久化，基于 Loro CRDT 支持多人多 Agent 实时共编、按 `origin` 审计历史与双向图谱；经本机 **Streamable HTTP `/mcp`** 直接连通已登录的 `Claude Code`、`Codex`、`Antigravity`（`agy` / ACP）与内置 `DeepSeek` 运行时——**中途无损换环境也不丢上下文**。 |
| **2. 3 分钟可视化收成台（Visual Harvest）** | 每个并发分支完成时不再甩回几千行裸 Diff，而是自动回写图文并茂的**可视化收成单**（`DeliveryReceipt`）：**KPI 指标卡**、**Before/After 对比滑杆**、**SVG 架构/流程图**与**干净提交链**（分支、Diff 与冲突预检）。让你在 **3 分钟内看清改了什么、靠什么证伪**，敢拍板合入 `main` 或提 PR。 |
| **3. 渐进不改烂（Progressive Control）** | **BYO 零抽成 · 分田隔离 · 秩序守门**：全原生 Rust + GPUI、本机 `127.0.0.1` 数据主权，零云端加价直接驱使你本机已有订阅；每个任务独占分支与 `git worktree`（最多 6 路并发，每仓默认 3 路），配合环境额度与每日预算护栏、窄切片验收标准与随时打回机制，在 AI 狂飙时不把项目改烂。 |

在这三根支柱之外，配套表面保持极简克制：`apps/mac` 内建 `alacritty_terminal` 原生终端、频道话题、持久记忆与 `wgpu` 3D 纸雕农场；支持接入微信、飞书、QQ 远程派活；`vibevalley-server` 与客户端天然解耦，可按需开启受 Bearer 令牌保护的 Tailscale / 局域网远程门，配对原生移动端 `apps/mobile`（iOS / Android）与纯 HTTP 命令行 `vibevalley`（[目标架构与部署拓扑](docs/architecture-topology.md)）。

> [!WARNING]
> **版本稳定性与风险提示（Use at your own risk）**：
> - **`0.1`–`0.4` 为高频破坏性迭代版本**：接口、数据库表结构与落盘格式都会持续调整，且内部不留兼容垫片；升级前请先备份 `$VIBEVALLEY_HOME`。**`0.5+` 版本起进入稳定期**，不再做频繁破坏性变更。
> - **无沙箱、无逐条权限确认**：编码 Agent 会话在本机直接执行命令与修改文件；请仅挂载信任的代码仓库。本机 HTTP 门仅监听 `127.0.0.1`，切勿直接暴露到公网；如需跨设备访问，请使用内置的受认证远程访问门并配合 Tailscale。

![全局地图：每个仓库一座岛，清晰呈现并发上限与在办任务](docs/images/map.png)

## 架构一眼看懂

```mermaid
flowchart LR
  you(["你"]) --> mac["原生桌面端 apps/mac<br/>GPUI · nsh TSX · 3D Papertrails · VvWhiteboard"]
  mob["原生移动端 apps/mobile<br/>nsh/mobile · iOS / Android"] -- "Bearer / SSE" --> gateway
  cli["命令行 vibevalley<br/>纯 HTTP · --json / --dry-run"] -- "127.0.0.1 / 远程门" --> gateway
  mac -- "进程内桥" --> gateway
  subgraph server["Rust 服务端 vibevalley-server（可内嵌，也可独立部署）"]
    gateway["gateway/<br/>bridge · http · remote"] --> router["crates/server/src/router.rs<br/>EndpointId / NativeEndpointId 穷尽分发"]
    router --> domains["扁平业务域<br/>issue · note · channel · agent · runtime · cron · voice"]
    domains -- "ctx.service 事务写入 + Outbox" --> db[("service/ + db/<br/>SQLite / PostgreSQL")]
    db -- "SliceMask" --> feed["StateFeed + crates/core/src/projection.rs<br/>6 路切片：board · sessions · collab · inbox · ops · farm"]
  end
  feed -- "frame:slice:* / SSE" --> mac & mob & cli
  domains -- "oar 会话" --> env["本机编码环境<br/>Claude Code · Codex · Antigravity / ACP · 内置 DeepSeek"]
  env -- "Streamable HTTP /mcp" --> gateway
  env --> repos[("你的仓库<br/>工作区或任务 worktree")]
```

- **单一 Rust 服务端**（`crates/server`）：采用 `gateway/` → `router.rs` → 业务域 → `ctx.service`（`service/` + `db/`，支持 SQLite 与 PostgreSQL）+ `Outbox` → `StateFeed` 架构；持久化状态以数据库为唯一真源。
- **纯规则、投影与协同内核**（`crates/core`）：统一承担任务状态机、轨迹折叠、定时任务计算、Loro CRDT 内容协同内核，以及 6 路域切片（`board`、`sessions`、`collab`、`inbox`、`ops`、`farm`）纯投影。
- **契约单源**（`crates/protocol` → `packages/protocol`）：Rust 声明数据结构与接口表，自动生成 TS 类型与客户端；页面在边界用 Zod 解码。详见 [docs/architecture.md](docs/architecture.md)。
- **原生客户端**（`apps/mac`、`apps/mobile`、`crates/cli`）：桌面端、移动端与命令行共用同一套服务端契约与切片流，从单机桌面快速切换为独立 C/S 部署只需启用远程监听或配置远端控制面地址。

## 快速开始

### 环境要求

- **系统**：macOS（Apple Silicon，macOS 14 或更高版本）；独立服务端与命令行可跨平台运行 Rust 二进制。
- **编码环境与密钥**：至少一个已登录本机环境——[Claude Code](https://docs.anthropic.com/en/docs/claude-code)、[Codex](https://github.com/openai/codex)、Antigravity（`agy`）或其他 ACP 环境（或仅用内置运行时）；另需一把 [DeepSeek](https://platform.deepseek.com/) API 密钥供主助手与内置运行时使用。
- **源码构建**：Rust（照 `rust-toolchain.toml`）、Zig、Xcode（含 Swift 6，用于 `apps/island` 与 `apps/shim`）与 [Vite+](https://viteplus.dev)（`vp`，照 `.node-version` 管理 Node 24 与 pnpm）。

### 从源码运行

```bash
git clone https://github.com/vibevalleyhq/vibevalley.git && cd vibevalley
vp install
just nsh-install                    # 安装打包工作台所需的 nsh 命令行（需 brew install just）
just check --only mac               # 校验并构建工作台页面包
cargo run -p vibevalley-mac         # 启动原生 macOS 应用（内嵌服务端）
```

> [!NOTE]
> 端口与数据目录按发布通道隔离：`dev` 默认 `127.0.0.1:8790` / `~/.vibevalley-dev`，`release` 默认 `127.0.0.1:8787` / `~/.vibevalley`（`alpha 8789`、`beta 8788`，均可用 `VIBEVALLEY_HOME` / `VIBEVALLEY_PORT` / `VIBEVALLEY_CHANNEL` / `VIBEVALLEY_DATABASE_URL` 覆盖，见 [设置和配置](docs/subsystems/setting.md)）。

独立运行服务端与纯 HTTP 命令行（适合服务端独立部署、远程配对或无头自动化）：

```bash
cargo run -p vibevalley-server                        # 默认 dev 通道：127.0.0.1:8790
cargo run -p vibevalley-cli -- doctor                 # 检查服务端、切片流、环境与密钥
cargo run -p vibevalley-cli -- --json issue list      # 以原始 JSON 列出工单
```

### 首次启动

1. 在「设置」填入 DeepSeek API 密钥（保存于 `$VIBEVALLEY_HOME/settings.json`）。
2. 在「环境」启用本机已安装的编码环境（Claude Code、Codex、Antigravity 等）。
3. 在「工作区」添加、克隆或新建本地仓库。
4. 在「内容」写下第一份需求笔记作为共同大脑，或直接在「频道」向主助手布置工单，验收带对比图与提交链的收成单。

更多日常用法见 [使用指南](docs/guide.md)。

## 如何贡献

VibeValley 采用 **Idea-first** 的开源协作方式：

- **不需要自己写代码 PR，直接提 Idea Issue**：如果你有明确的想法、工作流痛点或产品建议，直接在 GitHub 提交 **Issue** 说明场景与期望行为即可。与 VibeValley 方向一致的点子，会由作者自费消耗 token 亲自实现并合入主线，同时把你的名字与建议记入下方的 **Idea Contributors（点子贡献榜）**。
- **需求不同或跨平台，欢迎直接 Fork**：如果你想要不同方向的功能取舍，或者希望基于跨平台的 Rust 服务端（`vibevalley-server`）与 `@vibevalley/protocol` 协议层自行替换客户端（例如开发 **Windows** 或 **Linux** 桌面前端来替代 `apps/mac`），欢迎在 Apache 2.0 许可下直接 Fork 仓库独立演进。

### Idea Contributors（点子贡献榜）

> 欢迎提交你的第一个 Idea Issue，采纳实现后的贡献者名单将持续更新于此。

- 虚位以待 — [提交一个 Idea Issue](https://github.com/vibevalleyhq/vibevalley/issues)

## 目录与文档

```
crates/            Rust 核心：kit（Ring 0 基础设施）、protocol、i18n、core、runtime（oar 与自研运行时）、rich、engines、git、files、server、cli
apps/mac/          原生 macOS 应用：GPUI 外壳、PTY 终端与 3D 纸雕农场（Rust），工作台与工作区页面（nsh TSX）
apps/mobile/       原生移动应用（nsh/mobile，iOS / Android），经受认证远程门接入服务端
apps/island/       刘海灵动岛小程序（Swift）
apps/site/         官网 vibevalley.dev（Vite + Solid 2 静态生成）
packages/          页面共享 TS 包：@vibevalley/protocol（生成的契约、Zod 校验与远程传输层）、@vibevalley/i18n
assets/ · design/  Papertrails 纸雕场景、头像、环境标识、品牌图标与设计令牌（design/tokens.json）
docs/ · .agents/   文档（docs/README.md）、仓库 skills（.agents/skills/）与校验脚本（scripts/）
```

- [docs/guide.md](docs/guide.md)（使用指南）· [docs/development.md](docs/development.md)（开发与发版）· [AGENTS.md](AGENTS.md)（规矩与命令）· [docs/README.md](docs/README.md)（文档地图与用语表）· [docs/subsystems/README.md](docs/subsystems/README.md)（子系统架构）

## 致谢

- **核心技术**：[oar](https://github.com/botiverse/oar)（Apache-2.0，多环境运行时模型）· [pi](https://github.com/earendil-works/pi)（持久执行参考）· [GPUI](https://www.gpui.rs/)（Zed / [gpui-fast](https://github.com/longbridge/gpui-fast)）· [nsh](https://github.com/longbridge/nsh)（原生 TSX 视图运行时）· [Ghostty](https://ghostty.org/)（[libghostty-vt](https://github.com/uzaaft/libghostty-rs) 终端仿真）· [Loro](https://loro.dev/)（CRDT 协同内容内核）
- **图标与素材**：[reicon](https://reicon.dev/)（MIT）· [LobeHub Icons](https://github.com/lobehub/lobe-icons)（MIT）

## 许可证

[Apache License 2.0](LICENSE)，第三方声明见 [NOTICE](NOTICE)，安全漏洞请见 [SECURITY.md](SECURITY.md)。

Claude、Codex、Antigravity、OpenCode、DeepSeek、微信、飞书、QQ 等名称与标识归各自所有者所有，VibeValley 仅用于说明集成对象，与上述各方无隶属或背书关系。
