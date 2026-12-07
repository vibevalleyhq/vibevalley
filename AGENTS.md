# AGENTS.md

VibeValley 是本机原生 AI 编码 agent 工作台（Rust 服务端与 CLI + macOS GPUI/`nsh` 桌面端 + `nsh` 移动端），外层另有纯 Rust Pixelcore 像素江南农场皮肤（[概念](docs/concepts.md)）。契约、词典、工具说明与领域计算以 Rust 为真源，TS 由它生成。改代码前按需看 [architecture.md](docs/architecture.md)。

## 目录

```
v/geom/ · audio/ · cache/ · core/ · telemetry/ · net/ · db/ · vfs/ · pty/ · term-vt/ · term/ · oar/ · agent/ · shiki/ · pele/ · chart/ · canvas/ · genui/ · markdown/ · component/ · whiteboard/ · gfx/ · dolly/ · pixel/ · gpui/ · ward/
crates/env/ · protocol/ · core/ · note/ · agent/ · media/ · store-sql/ · rich/ · workspace/ · server/ · cli/
apps/mac/ · mobile/ · island/ · shim/ · site/
packages/protocol/ · ui/ · i18n/ · vdp/
assets/ · design/ · docs/ · .agents/skills/ · scripts/
```

## 命令

```bash
vp install                                 # 装 TS 依赖并打出各包声明
just check                                 # 日常快门禁（按改动裁剪、不含 rust-tests）
just pr                                    # 提 PR 前门禁（check + deadcode）
just gen                                   # 改契约、词典、图标、令牌或 golden 后统一生成
cargo test -p <crate>                      # 单跑受影响 crate 的测试
just vdp <场景...> --ui-only               # UI 改动实机 VDP 验收
just release-check                         # 发版或 S0 契约大改前全量终检
just --list --unsorted                     # 查看全部命令
```

## 红线（仅留机检拦不住的约束）

- **先做减法，内部不留兼容**：改名、改形状、改落盘格式直接改，不写兼容层或旧数据兜底（对外 HTTP `v1` 与首次公开发布后的前向数据库迁移除外）。
- **Rust 为真源，单一存储与切片投影**：持久化只经 `crates/store-sql`，不维护内存影子库；前端只读 `StateFeed` 6 路切片，不折业务状态（[核心状态](docs/subsystems/core.md)）。
- **进门解码一次，深模块窄接口**：外部输入在边界用 serde / Zod 一次解码为强类型，门内不传 `serde_json::Value`、不做未解码 `as` 强转、不为单实现抽 trait。
- **先有概念，再有皮**：代码和接口用真实业务概念，种地隐喻只留在农场皮肤与游戏模块（[用语表](docs/README.md#用语)）。
- **本地安全与密钥**：服务端默认仅听 `127.0.0.1`，执行会话只在工作区开工；`settings.json` 与真实密钥不进仓库、日志或文档。
- **两败验前提，先问边界再开工**：同一门禁基于同一前提连败 2 次强制停手证伪前提；失败策略、并发重复或规模上限不清时先问用户。
- **分层验收与双层 SSOT**：先跑最窄测试与 `just check`；改接口/服务/页面照 [vv-acceptance](.agents/skills/vv-acceptance/SKILL.md) 实机取证；分支与 PR 照 [vv-pr](.agents/skills/vv-pr/SKILL.md)。未上线规划放 Issue 看板，改行为同改 `docs/subsystems/`。
- **重构与整理交付硬证据**：架构收口、删双轨或逻辑重构完工时，须附 4 项证据——Before/After Mermaid 拓扑图（标真实模块）、静态归零与量化对比（旧引用归零/行数/依赖边/棘轮前→后）、防回退门禁收紧（`ward.toml` 或 `ward.lock` 棘轮）、关键行为测试与 `just check` 结果。

## 路由

- Rust / 服务端：[crates/AGENTS.md](crates/AGENTS.md) · 桌面 / 移动 / 官网：[apps/AGENTS.md](apps/AGENTS.md) · 文档与预算：[docs/AGENTS.md](docs/AGENTS.md) · Skills：[.agents/skills/README.md](.agents/skills/README.md)。
