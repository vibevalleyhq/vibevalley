<h1 align="center">VibeValley · 码农场物语</h1>

> Personal Context & Coding Agent Hub for macOS — keep your notes, issues, channels, memory, and local Git workspaces in one native hub while your coding agents work on a 3D Papertrails farm.

现代编码模型与 CLI 执行手（`Claude Code`、`Codex`、`Antigravity` / ACP 与内置 `DeepSeek` 运行时）已经足够擅长推理与改代码，因此 **VibeValley** 不再堆叠复杂的重型编排，而是专注于把你的**个人上下文**收敛在同一处：可协同编辑的 3+1 `Note`（`doc`、`base`、`canvas`、`media`，基于 Loro CRDT）、内嵌协同笔记正文的工单（`Issue`）、频道（`Channel`）、持久记忆（`Memory`）、原生 GPUI 终端与 Git 工作区，以及实时映射执行进度的 3D Papertrails 江南农场（[概念](docs/concepts.md)）。

![纸雕农场：仓库化作江南院落，真实执行进度长成庄稼](docs/images/farm.png)

## 个人上下文中枢与 C/S 架构

| 维度 | 在 VibeValley 里 |
|---|---|
| **统一个人上下文** | **3+1 规范原语 `Note`**（24 块结构化文档 `doc`、四视图多维表 `base`、原生白板画布 `canvas`、多媒体工程 `media`）按目录持久化并支持多人多 Agent Loro 实时共编；工单直接携带协同笔记正文，配合频道话题与跨会话记忆形成完整工作流。 |
| **轻量驱使编码手** | 经 [oar](https://github.com/botiverse/oar) 统一驱动本机已登录的 `Claude Code`、`Codex`、`Antigravity`（`agy` / ACP）等编码环境及内置 `DeepSeek` 运行时；按额度与每日预算控制派发，避免冗余编排心智负担。 |
| **原生工作台 + 纸雕农场** | `apps/mac` 由 Rust GPUI 承载窗口外壳、内置 `libghostty-vt` 终端、文件／Diff 查看与 `wgpu` 3D 纸雕农场（每个仓库一座院落，9 块田地呈现并发状态）；工作台页面由 `nsh` 跑 TSX。 |
| **C/S 就绪、多端协同** | 服务端 `vibevalley-server` 与客户端完全解耦，可内嵌于桌面应用，也可独立运行为个人中枢服务器：默认监听 `127.0.0.1`，并可按需开启受 Bearer 令牌与一次性配对码保护的 Tailscale / 局域网远程门，接入原生移动端 `apps/mobile`（`nsh/mobile`，iOS / Android）与纯 HTTP 命令行 `vibevalley`（[目标架构与部署拓扑](docs/architecture-topology.md)）。 |
| **频道与外部连接器** | 默认频道与工单话题按 Discord 结构组织；配置微信、飞书或 QQ 连接器后，可在聊天会话中向主助手派单并接收进展汇报；自带定时任务与零模型巡查。 |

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
  domains -- "oar 会话" --> engines["本机编码环境<br/>Claude Code · Codex · Antigravity / ACP · 内置 DeepSeek"]
  engines -- "/mcp" --> gateway
  engines --> repos[("你的仓库<br/>工作区或任务 worktree")]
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
vp run nsh:install                  # 安装打包工作台所需的 nsh 命令行
vp run mac:check                    # 校验并构建工作台页面包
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
4. 在「频道」向主助手布置第一张工单，在「内容」创建协同笔记，或在「工作区」直接开终端／直连对话标签开工。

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
