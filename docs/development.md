# 开发

本机运行、检查、改契约与发版指南。命令总表见 [AGENTS.md](AGENTS.md)，分层见 [architecture.md](docs/architecture.md)。

## 跑起来

前置：macOS、Rust（`rust-toolchain.toml`）、Vite+（`vp`，按 `.node-version` 装 Node 24 与 pnpm）。执行会话使用本机已登录的环境（Claude Code、codex、ACP），内置环境与主助手只需 DeepSeek 密钥。

```bash
vp install                                   # 安装 TS 依赖并生成各包声明
just nsh-install                             # 安装 nsh CLI 到 .tools/bin
cargo run -p vibevalley-mac                  # 原生应用（内置服务端，dev 默认 127.0.0.1:8790）
cargo run -p vibevalley-server               # 独立服务端（dev 8790 / release 8787）
cargo run -p vibevalley-cli -- doctor        # 命令行检查服务端
```

- **通道与目录**：端口、宿主目录与外壳库按通道隔离：`release`（`8787` / `~/.vibevalley` / `VibeValley`）、`beta`（`8788` / `~/.vibevalley-beta` / `VibeValley-beta`）、`alpha`（`8789` / `~/.vibevalley-alpha` / `VibeValley-alpha`）、`dev`（`8790` / `~/.vibevalley-dev` / `VibeValley-dev`），可用 `VIBEVALLEY_CHANNEL`/`PORT`/`HOME`/`STORE` 覆盖。空间默认 `~/vibevalley-dev`（`VIBEVALLEY_WORK_ROOT`，含 `repos/` 与 `worktrees/`）（[客户端](docs/subsystems/app.md#进程和服务端)、[设置和配置](docs/subsystems/setting.md#发布通道默认端口与数据目录)）。
- **重载**：修改 `crates/` 需重编重启服务端；修改 TSX 跑 `just mac-build-app`（工作台 `apps/mac/ui/build/`）或 `just mac-build-shell`（壳窗格 `apps/mac/ui/build-shell/`）后重开应用，不必重编 Rust。
- **无头调试**：传 `VIBEVALLEY_DEBUG_PORT=0`（或 `--remote-debugging-port=0`）启动 VDP 回环门，用 `vibevalley debug`（`state`/`navigate`/`ui-tree`/`screenshot`/`server-rpc`）驱动校验；`--features shot` 支持截取 GPUI Metal 帧（[应用验收](.agents/skills/vv-acceptance/references/app.md)）。

## 发版与本地构建

版本号采用三位 SemVer（`X.Y.Z-alpha.N` / `X.Y.Z-beta.N` / `X.Y.Z`），记在根目录 `package.json` 的 `"version"`，先 bump 再打包。

```bash
vp run bump -- alpha|beta|release            # 升级版本（支持 --patch/--minor/--major；--commit/--tag/--dry-run 可选）
just alpha                                   # 本地一键 alpha：复用 ~/.vibevalley-alpha/updates 共享更新源并按上次包递增（不改 package.json），首次未装源时安装至 /Applications
vp run build:alpha|beta|release -- --bump    # bump 并产出 .app、.dmg、.zip 与 release.json（alpha 支持 --install / --no-zip / --no-local-feed / --shot）
```

| 通道 | Cargo Profile | 校验与产物 | 更新源与签名 |
|---|---|---|---|
| `alpha` | `[profile.alpha]`（`opt-level=2`、`line-tables-only`、`unpacked`、`codegen-units=16`、增量、无 LTO）+ `VIBEVALLEY_EMBED_UI=1` + `--fast` | 默认跳过 `just pr`，`shot` 仅 `--shot` 开启；产出 `.app`/`.dmg`/`.zip`/`release.json` | 写入本地 `file://.../release.json` 到 `Info.plist`（`VibeValleyUpdateFeed`），装入 `/Applications/VibeValley-Alpha.app` 后支持应用内 SHA-512 校验原地更新 |
| `beta` / `release` | `[profile.release]`（`strip="symbols"`、`lto="thin"`、`codegen-units=1`） | 默认先跑 `just pr`（可 `--skip-verify`）；产出全量四件套 | 不读写本地 `file://` 更新源；仅当 HEAD 有同名 `v*` 标签时更新清单给出 GitHub 发布页 |

- **打包细节**：`scripts/release/package.ts` 按 `--version > HEAD 精确 v* 标签 > package.json > "0.0.0"` 定版本与通道，`package-assets.ts` 过滤官网图，`dmg-layout.ts` 用 Apple `ULFO` 压缩与 `apps/mac/resources/dmg-background.png`。默认 ad-hoc 签名；`--sign <Developer ID>` 签名，`--notary-profile <名>` 公证装订。远端发版用 `vp run release alpha|beta|final`。更新验收见 [打包和更新](.agents/skills/vv-acceptance/references/app.md#打包和更新)。
- **公开发布**：Apple 芯片 runner 构建，检查应用、CLI 与灵动岛的 Mach-O 架构及最低版本 macOS 14.0（`Info.plist`）；Developer ID 打包需证书与私钥，公证需 runner 钥匙串的 notarytool profile。

## 检查和测试

优先跑最窄检查（命令表见 [AGENTS.md](AGENTS.md#命令)，使用 `sccache` 宜设 `SCCACHE_CACHE_SIZE=40G`）。日常跑 `just check`，提 PR 前跑一次 `just pr`。

### 原子命令和视图

`justfile` 定义原子命令（`just --list --unsorted`），统一委托给预编译四角色治理引擎 [scripts/ward.sh](scripts/ward.sh)（按 `v/ward/` 指纹自动引导 `[profile.ward]` 二进制 `.tools/bin/ward`，零 Cargo 锁开销）下的 [v/ward](v/ward/src/lib.rs)（配置声明于 [ward.toml](ward.toml)，棘轮水位锁定于 [ward.lock](ward.lock)）：

| 视图 / 角色 | 范围 |
|---|---|
| `just guard` / `just doctor` / `just clean` | **保安**（分层无环、声明式模式禁令、SSOT、并发棘轮、TS/UI 护栏）· **医生**（数目字管理账本、单文件上限、`syn` 认知复杂度、`LCOM4` 内聚、Git 热点）· **保洁**（AST 归一化 shingle 结构克隆雷达、废弃遗迹、临时缓存清理） |
| `just check` / `just pr` / `just ci` | **保姆**（`ward tend`）：`check` 相对 `--base`（默认 `origin/main`）增量裁剪静态门禁、`rust-fmt`、`rust-clippy`、桌面与移动 TS、生成物与文档；`pr` 为 `check` + `deadcode`；`ci` 为 Linux CI 非 Rust 集 |
| `just gen` / `just gen-check` / `just fix` / `just tighten` | 写全量生成物；校验生成物最新；`cargo fmt` + `vp check --fix`；单向收紧 [ward.lock](ward.lock) 水位 |

- **调度与裁剪**：分 `static → lanes → slow` 三段并行（`--jobs N`，默认 6）；`--keep-going` 遇错继续；`just rust-loom` 不进视图单跑。`check`/`pr` 按 [tend.rs](v/ward/src/tend.rs)（单次 `RepoSnapshot` 指纹）与 [scan.rs](v/ward/src/scan.rs)（`.rmeta` 公开签名未变时截断反向依赖 `clippy` 级联）裁剪，并仅对改动文件增量执行 `rustfmt` 与页面 `oxlint`；支持 `--all`、`--only`/`--skip <lane|atom>`。
- **增量索引与账本**：源码事实与 AST 指标持久化于 `.ward/index.v1`（按 `(path, len, sha256)` 增量复用，`just index`），任务哈希复用账本与日志存于 `.ward/ledger.json` 与 `.ward/runs/`（`--fresh` 关闭缓存，修完跑 `just resume`；查看用 `just plan [view]`、`just status`、`just explain`、`just log <atom>`）。

### 各道查什么

| 道 / 工具 | 检查内容 |
|---|---|
| `rust` | `fmt`、`clippy -D warnings`、`cargo test` 与 doctest；`vibevalley-core` 含 golden 与场景校验（改投影后跑 `just gen-goldens`、`just gen-scenarios`）；单 crate 用 `just rust-tests <crate>` |
| `audit` | 全仓规则声明于 [ward.toml](ward.toml)、数目字棘轮锁定于 [ward.lock](ward.lock)（改配置免重编）：单进程毫秒级并行执行 `ward guard`、`ward doctor --strict`、`ward clean --strict` 与 `deadcode`（[deadcode.ts](scripts/audit/deadcode.ts)） |
| `gen` | `gen-protocol-check` 及工作台样例、capabilities、primitives、图标、rich、令牌、词典校验 |
| `mac` / `mobile` | nsh 类型检查、打包（`mac-build-app`/`shell`）、虚拟时钟测试（[scenarios](apps/mac/ui/app/scenarios.test.tsx)、[interactions](apps/mac/ui/app/interactions.test.tsx)、[theme](apps/mac/ui/app/theme.test.tsx)、[workspace](apps/mac/ui/workspace/workspace.test.tsx)）、令牌与 lint；`vp run ui:gallery` 跑隔离截图画廊 |
| `ts` / `docs` / `site` | `vp check --deny-warnings`、包声明与测试、`scripts-test`、`verify-server-test`；`docs-skills`/`links`/`stale-names`/`glossary`；`just site-check`/`site-build`（不进 `check`/`pr`） |

- **离线测试与 CI**：测试不连真实模型（服务端用替身模型与 [fake/runtime.rs](crates/server/src/fake/runtime.rs) scripted 环境，页面用 `nsh/test` 假 `Transport`，纸雕测于 `apps/mac/src/diorama/` 与 `v/diorama/`）。工单交付前服务端跑 [仓库检查](.vibevalley/check)（清环境、锁依赖、以分叉点为基线跑 `just check`），新 worktree 跑 `.vibevalley/setup`。Linux CI（[ci.yml](.github/workflows/ci.yml)）不编 Rust 与原生页面，合并前应在本机跑 `just pr`。

## 分支、提交和 PR

`main` 仅经 PR squash 合并，需全部 CI job 通过。流程见 [vv-pr](.agents/skills/vv-pr/SKILL.md)。

- **分支与提交**：分支 `<feat|fix|docs|chore|refactor|test>/<kebab-case>`。提交为英文单句陈述改后行为（≤100 码点、无句号、无 AI 署名，中文词用「」，代码用反引号），`scripts/docs/commit-msg.ts` 校验。`vp install` 配置 `.vite-hooks/` pre-commit 跑 `vp check --fix`（编辑器 tsrs 见 [scripts/tsrs](scripts/tsrs/README.md)）。
- **PR 正文**：按 [writing.md](docs/style/writing.md) 英文写 `## What changed`、`## Changelog`（`Added`/`Changed`/`Fixed`/`Removed`）、`## Checks`（附 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 证据）与 `## Not verified`，由 `commit-msg.ts --body` 校验。
- **回归与死代码**：缺陷修复测试以 `regression: `（Rust `regression_*`）开头，`scripts/release/regression.ts` 拦截删测、加 skip/`#[ignore]` 或减少断言（应在 `## Regression` 说明；`fix/` 分支应新增回归测试或说明）。`just deadcode`（`knip.ts`、`scripts/audit/deadcode.ts`）查未用导出与依赖，`nsh check` 查未用局部变量。

## 改形状、规则和表

- **形状**：改 `crates/protocol/src/contract/<概念>.rs`（端点改 `endpoints/`），跑 `just gen-protocol`；改接口后跑 `just gen-capabilities`。
- **规则**：纯函数放 `crates/core` 或所属模块，在旁边单测覆盖新行为。
- **表与旧名**：服务端双后端表与迁移在 `crates/store-sql/src/db/{entity,migration}/`（表名 `<模块>_<概念>`）；宿主 `state.db` 在 [store/mod.rs](crates/workspace/src/store/mod.rs) 与 [schema.rs](crates/workspace/src/store/schema.rs)（`cargo test -p vibevalley-workspace`）。重命名后将旧名记入 `scripts/docs/stale-names.ts` 并跑 `just docs-stale-names`。

## 只用命令行派一个活

`crates/cli`（`vibevalley`，纯 HTTP + `clap`，不含 `vibevalley-agent`；评测二进制用 `--features eval --bin vibevalley-eval`）按 `--server`/`VIBEVALLEY_SERVER` > `auth.json`（`0600`）> 通道 `server.json` > 通道默认端口（`dev` `8790`/`release` `8787`）解析地址，按 `--token`/`VIBEVALLEY_REMOTE_TOKEN` > 匹配 `auth.json` 附带 Bearer。

- **命令域**（`crates/cli/src/domains/`，`<资源> [<子资源>] <动词>`）：`issue`（`list|show|watch|create|edit|status|comment|review|diff|timeline|delete`）、`work`（`session`、`repo` 含 `pr submit`、`cron`）、`team`（`agent`、`orchestrator`、`runtime`、`memory`）、`collab`（`channel`、`chat`）、`content`（`note`、`library`、`media`、`attachment`）、`infra`（`auth`、`remote`、`state`、`setting`、`doctor`）。
- **输出、试跑与错误**：默认首词为 ID/编号的短行，`--json` 输出原始 JSON；`--dry-run` 由协议 `ENDPOINTS.dry_run` 驱动（不支持返 `NoDryRun` 退出码 `2`）。失败时 stdout 为空、stderr 末行为 JSON、退出码见 `crates/cli/src/client.rs`；集成测试在 `crates/cli/tests/cli.rs`。

```bash
vibevalley issue create … --repo … --agent codex --criterion '…'
vibevalley issue status <号> todo
vibevalley issue show <号> --watch                               # 等待提问或交回；若提问则 issue comment 后再 watch
vibevalley issue diff <号>
vibevalley issue review <号> --fail --finding …                  # 打回时 issue status <号> todo --comment …
vibevalley issue review <号> --pass && vibevalley issue status <号> done --dry-run && vibevalley issue status <号> done
```

状态流转见 [工单](docs/subsystems/issue.md#怎么走)，沙箱脚本验收见 [server.md](.agents/skills/vv-acceptance/references/server.md)。

## 素材、音效和官网

原始 Papertrails 素材与 3D 纸雕源文件在独立仓库 `vibevalley-assets`（同级目录或 `VIBEVALLEY_ASSETS_REPO`），用 `design/sync-assets.sh`（`--all` / `--with-avatars`）或 `design/diorama.sh` 同步轻量成品到 `assets/` 与 `apps/mac/resources/`（流程见 [工程流程](docs/subsystems/process.md#怎么走)）。应用图标在 `assets/icons/` 与 `apps/mac/resources/icon*.icns`；音效触发在 `apps/mac/ui/infra/sound.ts`，合成器在 `apps/mac/src/audio/`（[农场的皮](docs/subsystems/farm.md#模型和不变量)）；官网见 [apps/site/README.md](apps/site/README.md)（`vp run site:deploy` 部署）。
