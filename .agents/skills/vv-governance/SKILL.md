---
name: vv-governance
description: 在 VibeValley 加防线、查代码退化、做复盘防复发与路由高危专项审查（rust-concurrency、ui-responsiveness、interrogate、blast-radius、benchmark-checklist、formal-verification）。
---

# 工程防线与高危审查

日常改动默认 3 步：**改前对齐边界 → 改后跑最窄检查与 `just check` → 顺手删死代码和过时文字**。常驻规矩在 [AGENTS.md](AGENTS.md)、[crates/AGENTS.md](crates/AGENTS.md)、[apps/AGENTS.md](apps/AGENTS.md)；瘦身/大重构/巡检分别用 [vv-simplify](.agents/skills/vv-simplify/SKILL.md)、[vv-arch-loop](.agents/skills/vv-arch-loop/SKILL.md)、[vv-patrol](.agents/skills/vv-patrol/SKILL.md)。

## 1. 加防线（按成本从低到高）

1. **类型与模块边界**：Rust 强类型、带数据 `enum`、窄接口与包边界。
2. **确定性机检**：`clippy -D warnings`、`xtask/src/boundaries.rs`、`xtask/src/ratchets.rs`、`xtask/src/arch_audit.rs`、`rules/ast-grep/`（`just audit-ast`）、`scripts/audit/oxlint-plugin.ts`、`scripts/docs/doc-links.ts`（含根 `AGENTS.md` 10 KB 上限）、`regression:` 单测与 `hooks.json`。
3. **局部文字与 Skill**：机检写不成的取舍放子目录 `AGENTS.md`、子系统「为什么这样」或按需 Skill。
4. **人工审查**：最后兜底。

新增防线 4 条铁则：**同类错 ≥ 2 次才立**；**报错带原因 + `Fix:` + `See` 文件**（[代码风格](docs/style/code.md)）；**必须有挂掉证明**且只棘轮不可刷计数；**机检上线同批删掉 `AGENTS.md` 旧文字**。

## 2. 查代码有没有变坏

| 反模式 | 查什么 | 现行工具 |
|---|---|---|
| 局部缝合 | 超时、重试、解析、清理是否抄了第二份 | `cargo xtask ssot --dupes --json`、`cargo xtask dry` |
| 只加不删 | 旧路径、旧导出或内部兼容兜底是否删净 | `just deadcode`、`git grep` |
| 绕开约束 | `as`、`!`、空 `catch`、关 lint、改松断言或动 `regression:` | `clippy`、`vp check`、`scripts/release/regression.ts` |
| 温室假设 | 循环里逐个查库/起 git、流假设整行、高频碎写盘 | 读热路径循环与 [地基](docs/subsystems/foundation.md) |
| 架构漂移 | 新引依赖、越界导入或绕过窄接口 | `just check --only audit`、`Cargo.toml` / `pnpm-workspace.yaml` diff |
| 审查过载 | 契约、表结构与对外接口改动被噪声淹没 | PR 正文前置契约 diff，照 [vv-pr](.agents/skills/vv-pr/SKILL.md) |

查出问题按 [vv-simplify](.agents/skills/vv-simplify/SKILL.md) 格式带证据列出，用户确认后再改。

## 3. 复盘防复发与停手纪律

1. **归类防复发**：从 commits、reverts 与评审意见归类，同类错 ≥ 2 次优先补静态防线或 `regression:` 测试，不往根 `AGENTS.md` 堆细则。
2. **先减后加**：改前先删死代码与单调用方包装层。
3. **两败验前提**：同一门禁基于同一前提连败 2 次强制停手，写明前提并用最小观测证伪，禁打第 3 个盲猜补丁。

## 4. 高危按需分册

仅在命中对应高危场景时读取，日常改动不套用重型检查表：

| 场景 | 分册 |
|---|---|
| Rust 异步、Tokio、`Hub::on_async`、Axum/SSE、虚拟时钟、`crates/rich` 离线程 | [rust-concurrency-checklist.md](.agents/skills/vv-governance/references/rust-concurrency-checklist.md) |
| 桌面/移动端输入延迟、`computed()` 扇出、快捷键、乐观发送与宿主帧去重 | [ui-responsiveness-checklist.md](.agents/skills/vv-governance/references/ui-responsiveness-checklist.md) |
| 隔离 worktree + 异构模型可运行证伪对抗审查 | [interrogate.md](.agents/skills/vv-governance/references/interrogate.md) |
| 跨 `crates/protocol`、`service/`、迁移或 Rust ↔ TS 桥高危改动 | [blast-radius.md](.agents/skills/vv-governance/references/blast-radius.md) |
| 性能优化与 A/B 基准验证 | [benchmark-checklist.md](.agents/skills/vv-governance/references/benchmark-checklist.md) |
| 高危并发、幂等或无锁状态机 `loom` 形式化验证 | [formal-verification.md](.agents/skills/vv-governance/references/formal-verification.md) |
