---
name: vv-review
description: 按改动幅度与路径风险分层审查 VibeValley 代码 diff（T0/T1/T2 门禁路由、6 类退化反模式核查与 6 份高危分册按需加载）。只做减法与可证伪缺陷审查，不提加法建议；加静态防线用 vv-governance。
---

# 代码变动分层审查与高危核查

只做**减法审查与可证伪缺陷定位**，禁止提出「补充扩展层、增加兜底、提前抽象」等加法建议。

## 1. 按变动幅度分档（T0 / T1 / T2）

用 `git diff --numstat origin/main...HEAD` 与命中路径确定档位，小改零仪式，大改自动升档：

| 档位 | 触发条件 | 必跑门禁与审查 |
|---|---|---|
| **T0 微改** | ≤ 3 文件且 ≤ 80 净增行，未命中高危路径 | 最窄单测 + `just check` + 新增注释快查（[vv-comments](.agents/skills/vv-comments/SKILL.md) 零 API） |
| **T1 常规** | 4–15 文件或 80–400 净增行 | T0 全部 + `just deadcode` + 下表 6 类退化自查 + 实机验收（[vv-acceptance](.agents/skills/vv-acceptance/SKILL.md)） |
| **T2 大改 / 高危** | > 15 文件、> 400 净增行，或触碰 `crates/protocol/`、`crates/store-sql/src/db/`、`crates/server/src/gateway/`、并发原语、`Cargo.toml` | T1 全部 + [vv-simplify](.agents/skills/vv-simplify/SKILL.md) 减法评审 + 按命中路径加载第 3 节高危分册 + `just pr`（发版或 S0 契约大改跑 `just release-check`） |

## 2. 查代码退化（6 类反模式）

| 反模式 | 查什么 | 现行工具 |
|---|---|---|
| 局部缝合 | 超时、重试、解析、清理是否抄了第二份 | `cargo xtask ssot --dupes --json`、`cargo xtask dry` |
| 只加不删 | 旧路径、旧导出或内部兼容兜底是否删净 | `just deadcode`、`git grep` |
| 绕开约束 | `as`、`!`、空 `catch`、关 lint、改松断言或动 `regression:` | `clippy`、`vp check`、`scripts/release/regression.ts` |
| 温室假设 | 循环里逐个查库/起 git、流假设整行、高频碎写盘 | 读热路径循环与 [地基](docs/subsystems/foundation.md) |
| 架构漂移 | 新引依赖、越界导入或绕过窄接口 | `just check --only audit`、`Cargo.toml` / `pnpm-workspace.yaml` diff |
| 审查过载 | 契约、表结构与对外接口改动被噪声淹没 | PR 正文前置契约 diff，照 [vv-pr](.agents/skills/vv-pr/SKILL.md) |

查出问题按 [vv-simplify](.agents/skills/vv-simplify/SKILL.md) 格式带证据列出，用户确认后再改。

## 3. 高危按需分册

仅命中对应高危场景时读取，日常改动不套用重型检查表：

| 场景 | 分册 |
|---|---|
| Rust 异步、Tokio、`Hub::on_async`、Axum/SSE、虚拟时钟、`crates/rich` 离线程 | [rust-concurrency-checklist.md](.agents/skills/vv-review/references/rust-concurrency-checklist.md) |
| 桌面/移动端输入延迟、`computed()` 扇出、快捷键、乐观发送与宿主帧去重 | [ui-responsiveness-checklist.md](.agents/skills/vv-review/references/ui-responsiveness-checklist.md) |
| 隔离 worktree + 异构模型可运行证伪对抗审查 | [interrogate.md](.agents/skills/vv-review/references/interrogate.md) |
| 跨 `crates/protocol`、`service/`、迁移或 Rust ↔ TS 桥高危改动 | [blast-radius.md](.agents/skills/vv-review/references/blast-radius.md) |
| 性能优化与 A/B 基准验证 | [benchmark-checklist.md](.agents/skills/vv-review/references/benchmark-checklist.md) |
| 高危并发、幂等或无锁状态机 `loom` 形式化验证 | [formal-verification.md](.agents/skills/vv-review/references/formal-verification.md) |
